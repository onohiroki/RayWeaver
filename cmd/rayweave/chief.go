package main

import (
	"flag"
	"fmt"
	"math"
	"os"
	"strings"

	"github.com/hiroki/rayweaver/internal/chief"
	"github.com/hiroki/rayweaver/internal/clispec"
	"github.com/hiroki/rayweaver/internal/dls"
	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/ray"
	"github.com/hiroki/rayweaver/internal/spectral"
	"github.com/hiroki/rayweaver/internal/surface"
	"github.com/hiroki/rayweaver/internal/types"
)

// clearApertureTol is the diameter change (mm) below which two sizing passes
// agree: ten microns is far below any mechanical or optical consequence.
const clearApertureTol = 0.01

// chiefSamples is the per-wavelength stats set a chief run applies. design
// samples come from each config's own wavelength table (so every zoom position
// is measured at its lines); fixed samples are the same for every config
// (--wavelengths, chief.wavelengths or the document spectrum).
type chiefSamples struct {
	fixed  []types.WavelengthSample
	design bool
}

func (s chiefSamples) forConfig(items []types.WavelengthItem) []types.WavelengthSample {
	if s.design {
		return spectral.DesignSamples(items)
	}
	return s.fixed
}

// chiefRun holds the settings shared by every config of a chief invocation;
// runConfig carries out the per-config part with that config's surfaces,
// fields and design wavelengths.
type chiefRun struct {
	input        *types.Input
	opts         *clispec.Options
	gc           *glass.Catalog
	pol          types.JonesVector
	pt           *types.PassThroughTarget
	fanCfg       *types.RayFanConfig
	wavelength   float64
	samples      chiefSamples
	dumpMap      bool
	marginalRays bool
}

// chiefConfigResult is what one config's chief pass produces for the output.
type chiefConfigResult struct {
	chiefRays []types.ChiefRayResult
	marginal  []types.Ray
	stop      *types.StopInfo
}

func runChief(data []byte) {
	fs := flag.NewFlagSet("chief", flag.ExitOnError)
	opts := clispec.Bind(clispec.Chief, fs)
	if err := opts.Parse(expandFanRotationArgs(os.Args[2:])); err != nil {
		errExitf("Error: %v", err)
	}

	fanPlane := opts.String("fan-plane")
	fanRotation := opts.Floats("fan-rotation")
	if fanPlane != "" && len(fanRotation) > 0 {
		errExitf("Error: --fan-plane and --fan-rotation are mutually exclusive")
	}
	if fanPlane != "" && fanPlane != "yz" && fanPlane != "xz" {
		errExitf("Error: --fan-plane must be 'yz' or 'xz' (got %q)", fanPlane)
	}

	epdSet := opts.Set("epd")
	fnumSet := opts.Set("fnum")
	epzSet := opts.Set("epz")
	if opts.Given("epd") && opts.Given("pupil-model-diameter") {
		errExitf("Error: --epd and --pupil-model-diameter are mutually exclusive")
	}
	if fnumSet && epdSet {
		errExitf("Error: --fnum and --epd/--pupil-model-diameter are mutually exclusive")
	}
	if opts.Given("epz") && opts.Given("pupil-model-axial-position") {
		errExitf("Error: --epz and --pupil-model-axial-position are mutually exclusive")
	}
	if fnumSet && opts.Float("fnum") <= 0 {
		errExitf("Error: --fnum must be positive (got %g)", opts.Float("fnum"))
	}

	input := parseYAML[types.Input](data)

	if input.Chief == nil {
		errExitf("Error: 'chief' section is required")
	}
	// Write back the settings the table declares (only the flags that were
	// given; the reference wavelength below is resolved separately because its
	// effective value depends on the document).
	opts.WriteBack(&input)

	if len(input.Configs) == 0 {
		errExitf("Error: no configs to process (define configs[].surfaces)")
	}

	var configList []string
	if opts.Set("configs") {
		configList = splitConfigList(opts.String("configs"))
		if len(configList) == 0 {
			errExitf("Error: --configs needs at least one config id")
		}
	}
	targets, multi, warnings, err := configTargets(
		input.Configs, opts.String("config"), opts.Bool("all-configs"), configList, 0, "--all-configs or --configs")
	if err != nil {
		errExitf("Error: %v", err)
	}
	for _, w := range warnings {
		errOut("Warning: %s", w)
	}
	if multi && fnumSet {
		errExitf("Error: --fnum cannot be combined with --all-configs/--configs (one EFL per document); use --epd, or declare configs[].aperture.f_number")
	}

	pt := input.Chief.PassThrough
	if opts.Int("pass-through") > 0 {
		if pt == nil {
			pt = &types.PassThroughTarget{Surface: opts.Int("pass-through"), Coordinate: types.Vec3{}}
		} else {
			pt.Surface = opts.Int("pass-through")
		}
	}

	// Reference wavelength: --wl wins over chief.reference_wavelength, with
	// the built-in default as the final fallback. Always write the effective
	// value so every pipeline stage sees the same reference.
	wavelength := opts.Float("wl")
	if !opts.Set("wl") && input.Chief.ReferenceWavelength > 0 {
		wavelength = input.Chief.ReferenceWavelength
	}
	if wavelength <= 0 {
		wavelength = types.DefaultWavelength
	}
	input.Chief.ReferenceWavelength = wavelength

	// Per-wavelength stats set: CLI > chief.wavelength_set > the config table
	// (or no set when the config declares no wavelengths). A `design` set is
	// resolved per config; the explicit/spectral/custom sets are one list for
	// every config.
	wavelengthSet := input.Chief.WavelengthSet
	if opts.Set("wavelength-set") {
		wavelengthSet = opts.String("wavelength-set")
	}
	explicit := opts.Floats("wavelengths")
	samples := chiefSamples{}
	switch {
	case len(explicit) > 0:
		var list []types.WavelengthSample
		for _, wl := range explicit {
			if wl > 0 {
				list = append(list, types.WavelengthSample{Value: wl, RawWeight: 1})
			}
		}
		samples.fixed = spectral.NormalizeSet(list)
		wavelengthSet = spectral.ModeCustom
		input.Chief.WavelengthSet = wavelengthSet
		input.Chief.Wavelengths = append([]types.WavelengthSample(nil), samples.fixed...)
	case strings.EqualFold(wavelengthSet, spectral.ModeDesign):
		samples.design = true
		input.Chief.WavelengthSet = spectral.ModeDesign
	case strings.EqualFold(wavelengthSet, spectral.ModeSpectral):
		list, err := spectral.SpectralSamples(input.Spectrum, 0)
		if err != nil {
			errExitf("Error: %v", err)
		}
		samples.fixed = list
		input.Chief.WavelengthSet = spectral.ModeSpectral
	case strings.EqualFold(wavelengthSet, spectral.ModeCustom):
		list, err := spectral.CustomSamples(input.Chief.Wavelengths)
		if err != nil {
			errExitf("Error: %v", err)
		}
		samples.fixed = list
	case strings.TrimSpace(wavelengthSet) == "":
		// No set declared: use each config's design table when it has one.
		samples.design = true
	default:
		errExitf("Error: unknown chief.wavelength_set %q (design | spectral | custom)", wavelengthSet)
	}

	gc, cc := openGlass(&input, opts.String("glass-dir"), opts.Strings("glass-file")...)

	pol := types.NewCircularJones(true)
	if input.Rays != nil {
		pol = input.Rays.Polarization
	}

	// Brightness and entrance-pupil position are independent settings. --epd
	// and --fnum state the brightness; they leave the pupil mode alone, because
	// an entrance-pupil diameter says nothing about where the pupil is. --epz
	// selects entrance_pupil_position and drops the stop designation (the
	// surface and its clear diameter stay for clipping).
	//
	// The flags are document-wide: they replace the per-config overrides of the
	// property they set, so a config cannot silently keep a value the flag was
	// meant to change.
	if epdSet {
		input.Chief.Aperture = &types.ApertureConfig{EntrancePupilDiameter: opts.Float("epd")}
		clearConfigApertures(&input)
	} else if fnumSet {
		input.Chief.Aperture = &types.ApertureConfig{FNumber: opts.Float("fnum")}
		clearConfigApertures(&input)
	}
	if epzSet {
		oldStop := 0
		if pm := input.Chief.Pupil; pm != nil && pm.Mode == types.PupilModeApertureStop {
			oldStop = pm.StopSurface
		}
		seedCfg := &input.Configs[targets[0]]
		if input.Chief.Aperture == nil && seedCfg.Aperture == nil {
			// No brightness was stated: keep the diameter the document already
			// delivers, so switching the position alone does not change f-number.
			if seed, _, err := chief.PreparePupil(chief.PupilRequest{
				Chief:            input.Chief,
				Pupil:            seedCfg.EffectivePupil(input.Chief),
				Aperture:         nil,
				Surfaces:         seedCfg.Surfaces,
				Fields:           configPupilFields(&input, seedCfg),
				ReferenceSurface: input.Chief.ReferenceSurface,
				NumRays:          input.Chief.NumRays,
				Wavelength:       wavelength,
				Glass:            gc,
			}); err == nil && seed.Diameter > 0 {
				input.Chief.Aperture = &types.ApertureConfig{EntrancePupilDiameter: seed.Diameter}
			}
		}
		pos := opts.Float("epz")
		input.Chief.Pupil = &types.PupilConfig{
			Mode:          types.PupilModeEntrancePupilPosition,
			AxialPosition: &pos,
		}
		clearConfigPupils(&input)
		if oldStop > 0 {
			for ci := range input.Configs {
				for si := range input.Configs[ci].Surfaces {
					s := &input.Configs[ci].Surfaces[si]
					if s.ID == oldStop && s.Role == "stop" {
						s.Role = ""
					}
				}
			}
		}
	}

	// Chief-ray definition: --chief-ray wins over chief.chief_ray_definition
	// (principle 2), and is written back when given (principle 3). An unknown
	// name is an error rather than a silent fallback, so a document never means
	// two different things.
	if err := chief.ValidateRayDefinition(0, nil, input.Chief.ChiefRayDefinition); err != nil {
		errExitf("Error: %v", err)
	}

	fanCfg := resolveRayFanConfig(opts.Bool("ray-fan"), fanPlane, fanRotation)

	marginalRays := opts.Bool("marginal-rays")
	if !opts.Set("marginal-rays") {
		// Smart default: keep marginal rays on for easy plotting, but avoid
		// adding them implicitly when the user explicitly asked for a fan.
		if opts.Bool("ray-fan") || fanPlane != "" || len(fanRotation) > 0 {
			marginalRays = false
		} else {
			marginalRays = true
		}
	}

	// effective dumpMap: --clear-aperture implies grid_points. Marginal-ray
	// extraction does not require dumping grid points.
	dumpMap := input.Chief.DumpMap
	if opts.Bool("clear-aperture") {
		dumpMap = true
	}

	run := &chiefRun{
		input:        &input,
		opts:         opts,
		gc:           gc,
		pol:          pol,
		pt:           pt,
		fanCfg:       fanCfg,
		wavelength:   wavelength,
		samples:      samples,
		dumpMap:      dumpMap,
		marginalRays: marginalRays,
	}

	// Fields every config falls back to when it declares none: configs[0]'s
	// fields, then the top-level chief section (the order every single-config
	// field command uses).
	fallbackFields := resolveConfigFieldDefs(input, nil)

	preserveRays := opts.Bool("preserve-rays")
	results := make([]chiefConfigResult, len(targets))
	for ti, idx := range targets {
		cfg := &input.Configs[idx]
		fields := fieldDefsFromItems(cfg.Fields)
		if len(fields) == 0 {
			fields = fallbackFields
		}
		label := ""
		if multi {
			label = fmt.Sprintf("config %q", configLabel(input.Configs, idx))
		}
		results[ti] = run.runConfig(cfg, fields, samples.forConfig(cfg.Wavelengths), label)
	}

	// The per-config store is what makes a multi-config plot draw each
	// position's own rays; the top-level sections keep their single-config
	// meaning and describe the first target.
	first := results[0]
	if multi {
		for ti, idx := range targets {
			cfg := &input.Configs[idx]
			if !preserveRays {
				cfg.ChiefRays = results[ti].chiefRays
				// Mirror the top-level rule: without --preserve-rays the rays
				// section holds only what this pass produced.
				cfg.Rays = nil
			}
			if len(results[ti].marginal) > 0 {
				if cfg.Rays == nil {
					cfg.Rays = &types.RayInput{Polarization: pol}
				}
				cfg.Rays.Polarization = pol
				cfg.Rays.Rays = append(cfg.Rays.Rays, results[ti].marginal...)
			}
		}
	}

	// The chief rays live in chief_rays[].chief_ray (single source); the rays
	// section carries only the extras needed by `trace` (marginal rays) plus
	// the polarization, so the output stays pipe-compatible without duplicating
	// every chief ray.
	switch {
	case !preserveRays:
		input.Rays = &types.RayInput{Polarization: pol}
	case input.Rays == nil && len(first.marginal) > 0:
		input.Rays = &types.RayInput{Polarization: pol}
	}
	if len(first.marginal) > 0 {
		input.Rays.Rays = append(input.Rays.Rays, first.marginal...)
	}

	// Trace rays so `chief | plot` works without a separate trace step.
	// The trace command remains available for --details/--verbose/--lenient.
	var firstResults []types.RayResult
	if !preserveRays {
		engine := ray.NewEngine(gc, cc)
		lenient := false
		if input.Rays != nil && input.Rays.Lenient {
			lenient = input.Rays.Lenient
		}
		if multi {
			for ti, idx := range targets {
				cfg := &input.Configs[idx]
				rayInput := cfg.Rays
				cfgChiefRays := cfg.ChiefRays
				configPol := pol
				if rayInput != nil && rayInput.Polarization != (types.JonesVector{}) {
					configPol = rayInput.Polarization
				}
				label := configLabel(input.Configs, idx)
				rayList := gatherTraceRays(rayInput, cfgChiefRays, configPol)
				if len(rayList) == 0 {
					continue
				}
				traced := traceRayList(rayList, cfg.Surfaces, engine, false, false, lenient, configPol, label)
				cfg.Results = traced
				if ti == 0 {
					firstResults = traced
				}
			}
		} else {
			rayList := gatherTraceRays(input.Rays, first.chiefRays, pol)
			if len(rayList) > 0 {
				firstResults = traceRayList(rayList, input.Configs[targets[0]].Surfaces, engine, false, false, lenient, pol, "")
			}
		}
	}

	output := types.Output{
		Input:     input,
		ChiefRays: first.chiefRays,
		Results:   firstResults,
		Stop:      first.stop,
	}
	if fanCfg != nil {
		for ti, idx := range targets {
			putAnalysisResult(&output, rayFanAnalysisResult(&output, idx, results[ti].chiefRays, "ray-fan"))
		}
	}
	if preserveRays {
		output.ChiefRays = nil
	}
	withOutputMetadata(&output.Input, "chief", subcmdArgs())

	writeYAML(&output)
}

// runConfig runs the chief pass, aperture sizing and marginal-ray extraction
// for one configuration. label names the config in field-resolution errors
// ("" in single-config mode, which keeps the historical message).
func (r *chiefRun) runConfig(cfg *types.Config, fields []types.FieldDef, samples []types.WavelengthSample, label string) chiefConfigResult {
	input := r.input
	opts := r.opts
	surfaces := cfg.Surfaces
	surface.Precompute(surfaces)

	// One prepared entrance pupil for the whole pass: the grid launch, the
	// reported pupil and every downstream command read the same plane.
	pupil := prepareConfigPupil(input, cfg, fields, r.wavelength, r.gc)
	surfaces = cfg.Surfaces
	sys := input.System
	sys.Surfaces = surfaces
	sys.StopSurface = pupil.StopSurface
	sys.Pupil = &pupil

	configWavelengths := make([]float64, len(samples))
	for i, s := range samples {
		configWavelengths[i] = s.Value
	}
	// Aperture sizing is conservative: cover every declared/evaluated line
	// plus the reference, even a line excluded from the white combination.
	clearWavelengths := append([]float64(nil), r.wavelength)
	seenClear := map[float64]bool{r.wavelength: true}
	addClear := func(wl float64) {
		if wl > 0 && !seenClear[wl] {
			seenClear[wl] = true
			clearWavelengths = append(clearWavelengths, wl)
		}
	}
	for _, w := range cfg.Wavelengths {
		addClear(w.Value)
	}
	for _, s := range samples {
		addClear(s.Value)
	}

	results := chief.DetermineChiefRaysGridMode(
		sys,
		fields,
		input.Chief.ReferenceSurface,
		input.Chief.NumRays,
		r.gc,
		r.pol,
		r.wavelength,
		r.dumpMap,
		input.Chief.GridType,
		r.pt,
		r.fanCfg,
		configWavelengths,
		&pupil,
		input.Chief.NumRings, input.Chief.NumSpokes,
		input.Chief.ChiefRayDefinition,
	)
	requireFieldResolution(label, results)

	// --- --clear-aperture: the explicit fit pass ---
	// The fit writes computed_diameter for every surface except the stop: on a
	// fixed surface it is a report (≤ diameter), on a surface without a fixed
	// diameter it is the realised aperture (≤ max_diameter). Nothing else
	// writes a clear aperture; the optimizer never does.
	if opts.Bool("clear-aperture") && len(results) > 0 {
		clearRays := input.Chief.NumRays
		if opts.Int("clear-aperture-rays") > 0 && opts.Int("clear-aperture-rays") != input.Chief.NumRays {
			// Use a denser grid so the beam footprint is accurate.
			clearRays = opts.Int("clear-aperture-rays")
		}
		stopID := pupil.StopSurface
		margin := opts.Float("clearance-mm")
		refID := input.Chief.ReferenceSurface

		// Size, re-trace, size again. The grid centring follows the surviving
		// bundle (the chief aim is the traced centroid), so a nearly dead field
		// starts centred on the few rays that got through and re-centres once
		// the sized apertures let its own beam pass. One pass would leave those
		// fields slightly under-sized; the sizes settle in two or three.
		apertureWarned := make(map[int]bool)
		for pass := 0; pass < 4; pass++ {
			if pass > 0 || clearRays != input.Chief.NumRays {
				results = chief.DetermineChiefRaysGridMode(
					types.System{Surfaces: surfaces, StopSurface: stopID},
					fields, refID, clearRays, r.gc, r.pol, r.wavelength, r.dumpMap,
					input.Chief.GridType, r.pt, r.fanCfg, configWavelengths,
					&pupil, input.Chief.NumRings, input.Chief.NumSpokes,
					input.Chief.ChiefRayDefinition,
				)
			}
			// BeamEnvelope opens the surfaces being sized (computed and cap)
			// while fixed apertures, the stop and the edge path stay closed.
			surface.Precompute(surfaces)
			path := dls.BuildPath(surfaces)
			envelope := chief.BeamEnvelopeMax(results, ray.NewEngine(r.gc, nil), surfaces, path, clearWavelengths, r.pol)

			changed := false
			for i := range surfaces {
				if surfaces[i].ID == stopID {
					continue
				}
				e := envelope[surfaces[i].ID]
				if e <= 0 {
					if surfaces[i].ComputedDiameter > 0 && !apertureWarned[surfaces[i].ID] {
						apertureWarned[surfaces[i].ID] = true
						fmt.Fprintf(os.Stderr, "rayweave[chief]: warning: surface %d: the beam did not reach it, keeping computed_diameter %g\n",
							surfaces[i].ID, surfaces[i].ComputedDiameter)
					}
					continue
				}
				d := e*2 + 2*margin
				if surfaces[i].Diameter > 0 {
					// Fixed hardware: the measured beam is clipped by it; the
					// report never exceeds the fixed diameter.
					if d > surfaces[i].Diameter {
						d = surfaces[i].Diameter
					}
				} else if surfaces[i].MaxDiameter > 0 && d > surfaces[i].MaxDiameter {
					d = surfaces[i].MaxDiameter
				}
				if math.Abs(d-surfaces[i].ComputedDiameter) > clearApertureTol {
					changed = true
				}
				surfaces[i].ComputedDiameter = d
			}
			if !changed {
				break
			}
		}
		if opts.Bool("freeze") {
			freezeComputedApertures(surfaces)
		}
	}

	// Build ChiefRayResult for YAML output
	chiefRays := make([]types.ChiefRayResult, len(results))
	for i, res := range results {
		white, lateral := chief.SummarizeWavelengths(res.Wavelengths, samples, r.wavelength)
		cr := types.ChiefRayResult{
			WhiteSpotStats: white,
			LateralColor:   lateral,
			FieldAngle:     res.FieldAngle,
			ChiefRay:       res.ChiefRay,
			ImageHeight:    res.ImageHeight,
			EntrancePupil:  res.EntrancePupil,
			SpotStats:      res.SpotStats,
			// The full-aperture survival, i.e. the vignetting number: SpotStats
			// above may be measured on the reduced effective-pupil grid.
			PrescribedTotal:  res.PrescribedTotal,
			PrescribedTraced: res.PrescribedTraced,
			RayFan:           res.RayFan,
			Wavelengths:      res.Wavelengths,
			PupilProbe:       res.ProbeOK,
			PupilProbeZ:      res.ProbeZ,
			// Nil for a field that was not clipped below the grid's survival
			// threshold; `omitempty` then leaves it out of the pipeline YAML.
			EffectiveVignetting: res.EffectiveVignetting,
		}
		if r.dumpMap && len(res.GridPoints) > 0 {
			cr.GridPoints = res.GridPoints
		}
		chiefRays[i] = cr
	}

	var marginal []types.Ray
	if r.marginalRays && len(results) > 0 {
		engine := ray.NewEngine(r.gc, nil)
		marginal = extractMarginalRays(results, pupil.StopSurface, engine, r.wavelength, surfaces, r.pol)
	}

	var stop *types.StopInfo
	stopID := pupil.StopSurface
	if stopID > 0 {
		for _, s := range surfaces {
			if s.ID == stopID {
				stop = &types.StopInfo{
					SurfaceID: s.ID,
					PhysicalZ: s.PhysicalZ,
					Diameter:  s.Diameter,
				}
				break
			}
		}
	}

	return chiefConfigResult{chiefRays: chiefRays, marginal: marginal, stop: stop}
}

// extractMarginalRays finds the grid rays with max/min image Y (and X for
// fields with an X direction component) and returns them as marginal rays.
// With an aperture stop defined (stopSurfaceID > 0) the vignetted stop-edge is
// used instead, which is correct for off-axis fields. engine (may be nil) drives
// the vignetting bisection.
func extractMarginalRays(results []chief.Result, stopSurfaceID int, engine *ray.Engine, wavelength float64, surfaces []types.Surface, pol types.JonesVector) []types.Ray {
	var rays []types.Ray
	path := dls.BuildPath(surfaces)
	for fi, r := range results {
		rays = append(rays, chief.MarginalRays(fi, r, stopSurfaceID, surfaces, engine, wavelength, path, pol)...)
	}
	return rays
}

// expandFanRotationArgs rewrites "--fan-rotation 0 45 90" into
// "--fan-rotation 0 --fan-rotation 45 --fan-rotation 90" so the standard
// flag package can accumulate all values via a repeatable flag.
func expandFanRotationArgs(args []string) []string {
	var out []string
	i := 0
	for i < len(args) {
		a := args[i]
		if a == "--fan-rotation" || a == "-fan-rotation" {
			i++
			for i < len(args) && !strings.HasPrefix(args[i], "-") {
				out = append(out, "--fan-rotation", args[i])
				i++
			}
			continue
		}
		out = append(out, a)
		i++
	}
	return out
}

// resolveRayFanConfig converts --ray-fan / --fan-plane / --fan-rotation
// into a *types.RayFanConfig. Returns nil when no fan is requested.
func resolveRayFanConfig(rayFan bool, fanPlane string, fanRotation []float64) *types.RayFanConfig {
	angles := []float64(nil)
	switch {
	case len(fanRotation) > 0:
		angles = fanRotation
	case fanPlane == "yz":
		angles = []float64{90}
	case fanPlane == "xz":
		angles = []float64{0}
	case rayFan:
		// Default: both YZ and XZ for all fields.
		angles = []float64{0, 90}
	}
	if len(angles) == 0 {
		return nil
	}
	return &types.RayFanConfig{Angles: angles, NumRays: 256}
}
