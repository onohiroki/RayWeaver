package main

import (
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/onohiroki/rayweaver/internal/clispec"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/optimize"
	"github.com/onohiroki/rayweaver/internal/psf"
	"github.com/onohiroki/rayweaver/internal/spectral"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

// runFocus implements the `focus` subcommand family: image-plane comparison
// tools layered on the psf engine. Like escape/pso it dispatches a
// sub-subcommand:
//
//	focus mtf   MTF (with Strehl/FWHM) at the requested spatial frequencies,
//	            compared across the file / all-field-best / per-field-best planes
//	focus psf   PSF metrics (Strehl/FWHM/EE50/centroid) across the same planes
//
// The base `psf` command stays the single-plane imaging measurement; `focus` is
// the plane-comparison layer that answers "which image plane meets the target".
func runFocus(data []byte) {
	args := os.Args[2:]
	if len(args) == 0 {
		errExitf("Error: focus requires a sub-subcommand: focus mtf | focus psf | focus spot")
	}
	switch args[0] {
	case "mtf":
		runFocusMTF(data, args[1:])
	case "psf":
		runFocusPSF(data, args[1:])
	case "spot":
		runFocusSpot(data, args[1:])
	default:
		errExitf("Error: unknown focus sub-subcommand %q (expected mtf | psf | spot)", args[0])
	}
}

// focusYAML is the shared subset of the focus.mtf / focus.psf sections.
type focusYAML struct {
	wavelengths      []float64
	wavelengthSet    string
	fields           []int
	planes           []string
	numRays          int
	gridSize         int
	polarization     string
	referenceSurface int
	convergeCheck    *bool
	throughFocus     *types.FocusThroughFocus
}

func focusYAMLFromMTF(c *types.FocusMTFConfig) focusYAML {
	if c == nil {
		return focusYAML{}
	}
	return focusYAML{
		wavelengths: c.Wavelengths, wavelengthSet: c.WavelengthSet, fields: c.Fields, planes: c.Planes,
		numRays: c.NumRays, gridSize: c.GridSize, polarization: c.Polarization,
		referenceSurface: c.ReferenceSurface, convergeCheck: c.ConvergeCheck,
		throughFocus: c.ThroughFocus,
	}
}

func focusYAMLFromPSF(c *types.FocusPSFConfig) focusYAML {
	if c == nil {
		return focusYAML{}
	}
	return focusYAML{
		wavelengths: c.Wavelengths, wavelengthSet: c.WavelengthSet, fields: c.Fields, planes: c.Planes,
		numRays: c.NumRays, gridSize: c.GridSize, polarization: c.Polarization,
		referenceSurface: c.ReferenceSurface, convergeCheck: c.ConvergeCheck,
		throughFocus: c.ThroughFocus,
	}
}

func focusYAMLFromSpot(c *types.FocusSpotConfig) focusYAML {
	if c == nil {
		return focusYAML{}
	}
	return focusYAML{
		wavelengths: c.Wavelengths, wavelengthSet: c.WavelengthSet, fields: c.Fields, planes: c.Planes,
		numRays: c.NumRays, polarization: c.Polarization,
		referenceSurface: c.ReferenceSurface, throughFocus: c.ThroughFocus,
	}
}

// focusRun is the resolved state shared by the focus plane evaluations.
type focusRun struct {
	gc                *glass.Catalog
	baseSurfaces      []types.Surface
	stopSurface       int
	refWavelength     float64
	cfgFields         []types.FieldItem
	cfgWavelengths    []types.WavelengthItem
	wavelengthSet     string
	wavelengthWeights []float64
	spectrum          *types.SpectralConfig
	// bfSolve is the document's optimization.back_focus_solve (nil when the
	// document does not declare one), so the `all` plane is solved the same way
	// a saved escape/optimize minimum was.
	bfSolve     *types.BackFocusSolveConfig
	fields      []types.FieldDef
	selected    []int
	wavelengths []float64
	polLabels   []string
	planes      []string
	psfOpts     psf.Options
}

// backFocusSolveOf returns the document's back-focus solve configuration, or
// nil when it declares none.
func backFocusSolveOf(input *types.Input) *types.BackFocusSolveConfig {
	if input == nil || input.Optimization == nil {
		return nil
	}
	return input.Optimization.BackFocusSolve
}

// allFieldSolve builds the wavefront back-focus configuration behind the `all`
// plane convention. It is seeded from the document's optimization.back_focus_solve
// — target surface, reference surface, wavelength — because that is the solve a
// saved escape/optimize minimum carries, and reporting the `all` plane from a
// different one measures a plane the deliverable never had (the document's own
// num_rays is deliberately not taken: the command's effective --num-rays wins so
// the solve samples the grid the comparison is evaluated at). The weight type
// stays the caller's convention ("uniform" for `all`, "on_axis_only" for the
// on-axis base of a through-focus scan) rather than the document's.
func (run *focusRun) allFieldSolve(weightType string) *types.BackFocusSolveConfig {
	bf := &types.BackFocusSolveConfig{Enabled: true, Type: "wavefront", WeightType: weightType,
		NumRays: effectivePSFNumRays(run.psfOpts.NumRays, false)}
	if src := run.bfSolve; src != nil {
		bf.Surface = src.Surface
		bf.ReferenceSurface = src.ReferenceSurface
		bf.Wavelength = src.Wavelength
	}
	if bf.Wavelength <= 0 {
		bf.Wavelength = run.refWavelength
	}
	return bf
}

// whiteSolve builds the wavelength-weighted white best-focus configuration
// behind the `white` plane convention. It uses the run's resolved wavelength
// set (with weights when the set provided them) and the evaluation objective
// (wavefront).
func (run *focusRun) whiteSolve() *types.BackFocusSolveConfig {
	bf := run.allFieldSolve("uniform")
	bf.Type = "white"
	bf.Objective = "wavefront"
	bf.Spectrum = run.spectrum
	if len(run.wavelengths) > 0 {
		samples := make([]types.WavelengthSample, len(run.wavelengths))
		for i, wl := range run.wavelengths {
			w := 1.0 / float64(len(run.wavelengths))
			if len(run.wavelengthWeights) == len(run.wavelengths) {
				w = run.wavelengthWeights[i]
			}
			samples[i] = types.WavelengthSample{Value: wl, Weight: w}
		}
		bf.WavelengthSet = "custom"
		bf.Wavelengths = samples
	}
	return bf
}

// whiteFocusShift is the image-plane shift the white solve applies, measured
// on a copy so the run's base surfaces stay untouched.
func whiteFocusShift(run *focusRun) float64 {
	surfaces := append([]types.Surface(nil), run.baseSurfaces...)
	before := append([]types.Surface(nil), surfaces...)
	optimize.ApplyBackFocusSolve(surfaces, run.whiteSolve(), "white", run.stopSurface,
		run.refWavelength, run.cfgFields, run.cfgWavelengths, run.gc,
		run.psfOpts.RayDefinition, run.psfOpts.Pupil)
	return maxThicknessDelta(before, surfaces)
}

// focusKey identifies one (field, wavelength, polarization) row.
type focusKey struct {
	fieldIndex int
	wavelength float64
	pol        string
}

// buildFocusRun performs the shared CLI-over-YAML resolution for a focus
// sub-subcommand. y carries the sub-subcommand's YAML section on the common
// shape; fl the parsed flags. planeFn resolves the plane set: the file/all/best
// comparison for a normal run, or the file/all/on_axis base planes for a
// through-focus scan.
func buildFocusRun(input *types.Input, fl *clispec.Options, y focusYAML, planeFn func(flagVal string, yamlPlanes []string) ([]string, error)) *focusRun {
	gc, _ := openGlass(input, fl.String("glass-dir"), fl.Strings("glass-file")...)

	configFlag := fl.String("config")
	baseSurfaces := surfacesFor(input.Configs, &configFlag)

	stopSurface := preparedStopSurface(input)
	refWavelength := effectiveReferenceWavelength(input.Chief)

	// Resolve the entrance pupil once: every focus plane samples the same
	// bundle chief and paraxial report.
	var preparedPupil *types.ResolvedPupil
	if cfg := selectedConfig(input, configFlag); cfg != nil {
		p := prepareConfigPupil(input, cfg, configPupilFields(input, cfg), refWavelength, gc)
		preparedPupil = &p
		baseSurfaces = cfg.Surfaces
		stopSurface = p.StopSurface
	}

	cfgIdx := 0
	if configFlag != "" {
		i, err := resolveConfig(input.Configs, configFlag)
		if i < 0 {
			errExitf("Error: %s", err)
		}
		cfgIdx = i
	}
	// Field definitions: the --config-selected position supplies its own
	// fields, then configs[0], then the top-level chief section — the same
	// resolution order as chief, vignette, asphere and list fields. The
	// back-focus solve below uses this same list.
	fields := resolveConfigFieldDefs(*input, &configFlag)
	var cfgWLs []types.WavelengthItem
	if len(input.Configs) > 0 {
		cfgWLs = input.Configs[cfgIdx].Wavelengths
	}
	cfgFields := fieldItemsFromDefs(fields)
	bfSolve := backFocusSolveOf(input)

	selected := focusFieldIndices(fields, y.fields, fl.IntsString("fields"))
	fields = applySelectedFields(fields, selected)
	if len(fields) == 0 {
		errExitf("Error: no fields to compute")
	}

	// Wavelengths: flag > YAML list/set > config wavelengths > the reference.
	// The focus comparison is per wavelength, so a resolved set only selects
	// the rows; it does not trigger a polychromatic PSF.
	var wavelengths []float64
	var wavelengthWeights []float64
	wavelengthSet := y.wavelengthSet
	if fl.Set("wavelength-set") {
		wavelengthSet = fl.String("wavelength-set")
	}
	explicit := len(fl.Floats("wavelengths")) > 0 || len(y.wavelengths) > 0
	if explicit {
		wavelengthSet = ""
	}
	switch {
	case len(fl.Floats("wavelengths")) > 0:
		wavelengths = fl.Floats("wavelengths")
	case len(y.wavelengths) > 0:
		wavelengths = y.wavelengths
	case wavelengthSet == "design":
		samples := configWavelengthSamples(input.Configs, &configFlag)
		if len(samples) == 0 {
			errExitf("Error: wavelength_set: design has no config wavelengths")
		}
		for _, s := range samples {
			wavelengths = append(wavelengths, s.Value)
			wavelengthWeights = append(wavelengthWeights, s.Weight)
		}
	case wavelengthSet == "spectral":
		samples, err := spectral.SpectralSamples(input.Spectrum, 0)
		if err != nil {
			errExitf("Error: %v", err)
		}
		for _, s := range samples {
			wavelengths = append(wavelengths, s.Value)
			wavelengthWeights = append(wavelengthWeights, s.Weight)
		}
	case wavelengthSet == "custom":
		errExitf("Error: wavelength_set: custom needs --wavelengths or the focus section wavelengths")
	case len(configWavelengthValues(input.Configs, &configFlag)) > 0:
		// The comparison rows stay per-wavelength; the white plane solve uses
		// the design table's weights by default.
		for _, s := range configWavelengthSamples(input.Configs, &configFlag) {
			wavelengths = append(wavelengths, s.Value)
			wavelengthWeights = append(wavelengthWeights, s.Weight)
		}
	default:
		wavelengths = []float64{refWavelength}
	}

	var polLabels []string
	switch {
	case fl.String("polarization") != "":
		polLabels = parsePolLabels(fl.String("polarization"))
	case y.polarization != "":
		polLabels = parsePolLabels(y.polarization)
	default:
		polLabels = []string{string(types.PolRCP)}
	}

	planes, err := planeFn(fl.String("planes"), y.planes)
	if err != nil {
		errExitf("Error: %s", err)
	}

	opts := psf.Options{
		ReferenceSurface: intOrYAML(fl.Int("ref-surface"), y.referenceSurface),
		NumRays:          intOrYAML(fl.Int("num-rays"), y.numRays),
		GridSize:         intOrYAML(fl.Int("psf-grid"), y.gridSize),
		Polarizations:    polLabels,
		Pupil:            preparedPupil,
		RayDefinition:    chiefRayDefinition(*input),
		IntensityOnly:    true,
	}

	// The focus commands default the convergence labelling OFF (the comparison
	// is about the plane, not the sampling); an explicit flag or YAML wins.
	cc, ccSet, ccErr := fl.BoolString("converge-check")
	if ccErr != nil {
		errExitf("Error: %s", ccErr)
	}
	switch {
	case ccSet:
		opts.ConvergeCheck = cc
	case y.convergeCheck != nil:
		opts.ConvergeCheck = *y.convergeCheck
	}

	return &focusRun{
		gc:                gc,
		baseSurfaces:      baseSurfaces,
		stopSurface:       stopSurface,
		refWavelength:     refWavelength,
		cfgFields:         cfgFields,
		cfgWavelengths:    cfgWLs,
		wavelengthSet:     wavelengthSet,
		wavelengthWeights: wavelengthWeights,
		spectrum:          input.Spectrum,
		bfSolve:           bfSolve,
		fields:            fields,
		selected:          selected,
		wavelengths:       wavelengths,
		polLabels:         polLabels,
		planes:            planes,
		psfOpts:           opts,
	}
}

// focusFieldIndices resolves --fields over the section's fields list (flag
// wins), returning the kept global indices.
func focusFieldIndices(fields []types.FieldDef, yamlFields []int, flagVal string) []int {
	spec := flagVal
	if spec == "" && len(yamlFields) > 0 {
		spec = intsToCSV(yamlFields)
	}
	if spec == "" {
		kept := make([]int, len(fields))
		for i := range fields {
			kept[i] = i
		}
		return kept
	}
	seen := make(map[int]bool)
	var kept []int
	for _, tok := range strings.Split(spec, ",") {
		idx, err := strconv.Atoi(strings.TrimSpace(tok))
		if err != nil || idx < 0 || idx >= len(fields) {
			errExitf("Error: invalid field index %q", tok)
		}
		if !seen[idx] {
			kept = append(kept, idx)
			seen[idx] = true
		}
	}
	return kept
}

// parseFocusPlanes resolves the plane selectors (flag wins over YAML),
// returning them in canonical order. An empty spec selects all three.
func parseFocusPlanes(flagVal string, yamlPlanes []string) ([]string, error) {
	spec := flagVal
	if spec == "" {
		spec = strings.Join(yamlPlanes, ",")
	}
	if strings.TrimSpace(spec) == "" {
		return []string{"file", "all", "best"}, nil
	}
	seen := make(map[string]bool)
	for _, tok := range strings.Split(spec, ",") {
		p := strings.ToLower(strings.TrimSpace(tok))
		switch p {
		case "file", "all", "best", "white":
			seen[p] = true
		default:
			return nil, fmt.Errorf("invalid plane %q (want file|all|best|white)", tok)
		}
	}
	if len(seen) == 0 {
		return []string{"file", "all", "best"}, nil
	}
	ordered := make([]string, 0, 4)
	for _, p := range []string{"file", "all", "best", "white"} {
		if seen[p] {
			ordered = append(ordered, p)
		}
	}
	return ordered, nil
}

// parseThroughFocusPlanes resolves the base-plane list for a through-focus
// scan: file (default) | all | on_axis. The per-field `best` plane is not a
// valid scan base and is rejected.
func parseThroughFocusPlanes(flagVal string, yamlPlanes []string) ([]string, error) {
	spec := flagVal
	if spec == "" {
		spec = strings.Join(yamlPlanes, ",")
	}
	if strings.TrimSpace(spec) == "" {
		return []string{"file"}, nil
	}
	seen := make(map[string]bool)
	for _, tok := range strings.Split(spec, ",") {
		p := strings.ToLower(strings.TrimSpace(tok))
		switch p {
		case "file", "all", "on_axis":
			seen[p] = true
		case "best":
			return nil, fmt.Errorf("through-focus does not support the per-field best plane (use file, all or on_axis)")
		default:
			return nil, fmt.Errorf("invalid through-focus base %q (want file|all|on_axis)", tok)
		}
	}
	if len(seen) == 0 {
		return []string{"file"}, nil
	}
	ordered := make([]string, 0, 3)
	for _, p := range []string{"file", "all", "on_axis"} {
		if seen[p] {
			ordered = append(ordered, p)
		}
	}
	return ordered, nil
}

// parseThroughFocus parses a FROM,STEP,COUNT through-focus spec (mm, mm,
// number of planes).
func parseThroughFocus(spec string) (*types.FocusThroughFocus, error) {
	parts := strings.Split(spec, ",")
	if len(parts) != 3 {
		return nil, fmt.Errorf("--through-focus needs FROM,STEP,COUNT (got %q)", spec)
	}
	from, err := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
	if err != nil {
		return nil, fmt.Errorf("invalid --through-focus FROM %q", parts[0])
	}
	step, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
	if err != nil {
		return nil, fmt.Errorf("invalid --through-focus STEP %q", parts[1])
	}
	count, err := strconv.Atoi(strings.TrimSpace(parts[2]))
	if err != nil {
		return nil, fmt.Errorf("invalid --through-focus COUNT %q", parts[2])
	}
	if count < 1 {
		return nil, fmt.Errorf("--through-focus COUNT must be >= 1 (got %d)", count)
	}
	if count > 1 && step <= 0 {
		return nil, fmt.Errorf("--through-focus STEP must be > 0 when COUNT > 1 (got %g)", step)
	}
	return &types.FocusThroughFocus{From: from, Step: step, Count: count}, nil
}

// resolveThroughFocus resolves the through-focus scan: an explicit flag wins
// over the YAML section; nil means a normal plane comparison.
func resolveThroughFocus(fl *clispec.Options, y focusYAML) *types.FocusThroughFocus {
	if strings.TrimSpace(fl.String("through-focus")) != "" {
		tf, err := parseThroughFocus(fl.String("through-focus"))
		if err != nil {
			errExitf("Error: %s", err)
		}
		return tf
	}
	return y.throughFocus
}

// throughFocusBaseShift returns the base plane's image-plane shift from the
// file plane (mm): 0 for file, the all-field best-focus shift for all, the
// on-axis best-focus shift for on_axis. The shift is read from the back-focus
// solve applied to a copy, so the run's surfaces are not modified.
func throughFocusBaseShift(run *focusRun, base string) float64 {
	switch base {
	case "all", "on_axis":
	default:
		return 0
	}
	weight := "uniform"
	if base == "on_axis" {
		weight = "on_axis_only"
	}
	surfaces := append([]types.Surface(nil), run.baseSurfaces...)
	before := append([]types.Surface(nil), surfaces...)
	bf := run.allFieldSolve(weight)
	optimize.ApplyBackFocusSolve(surfaces, bf, "wavefront", run.stopSurface,
		run.refWavelength, run.cfgFields, run.cfgWavelengths, run.gc, run.psfOpts.RayDefinition,
		run.psfOpts.Pupil)
	return maxThicknessDelta(before, surfaces)
}

// tfKeyedPoint is one through-focus point with its (field, wavelength,
// polarization) row key.
type tfKeyedPoint struct {
	key        focusKey
	fieldAngle float64
	point      types.FocusThroughFocusPoint
}

// throughFocusPoints evaluates one image plane (o.PlaneShift) for the metric and
// returns the points keyed by (field, wavelength, polarization). metric is
// "psf" | "mtf" | "spot".
func throughFocusPoints(run *focusRun, system types.System, o psf.Options, metric string, focusMM float64, freqs []float64) []tfKeyedPoint {
	if metric == "spot" {
		spotRes, err := psf.ComputeSpot(system, run.gc, run.fields, run.wavelengths, o)
		if err != nil {
			errExitf("Error: %v", err)
		}
		out := make([]tfKeyedPoint, 0, len(spotRes))
		for _, r := range spotRes {
			out = append(out, tfKeyedPoint{
				key:        focusKey{r.FieldIndex, r.Wavelength, r.Polarization},
				fieldAngle: r.FieldAngle,
				point: types.FocusThroughFocusPoint{
					FocusMM:   focusMM,
					SpotRMS:   r.SpotRMS,
					SpotRMSX:  r.SpotRMSX,
					SpotRMSY:  r.SpotRMSY,
					SpotRMST:  r.SpotRMST,
					SpotRMSS:  r.SpotRMSS,
					CentroidX: r.CentroidX,
					CentroidY: r.CentroidY,
				},
			})
		}
		return out
	}
	results, err := psf.Compute(system, run.gc, run.fields, run.wavelengths, o)
	if err != nil {
		errExitf("Error: %v", err)
	}
	out := make([]tfKeyedPoint, 0, len(results))
	for _, r := range results {
		pt := types.FocusThroughFocusPoint{FocusMM: focusMM, Strehl: r.Strehl}
		if metric == "mtf" {
			pt.Sagittal = mtfAxisValues(r.MTF, true, freqs)
			pt.Tangential = mtfAxisValues(r.MTF, false, freqs)
		} else {
			pt.FWHMX = r.FWHMX
			pt.FWHMY = r.FWHMY
			pt.EncircledEnergy50 = r.Encircled50
			pt.CentroidX = r.CentroidX
			pt.CentroidY = r.CentroidY
		}
		out = append(out, tfKeyedPoint{
			key:        focusKey{r.FieldIndex, r.Wavelength, r.Polarization},
			fieldAngle: r.FieldAngle,
			point:      pt,
		})
	}
	return out
}

// computeThroughFocus runs the through-focus scan: Count planes at
// From + i*Step (mm) around every base plane in run.planes. metric is "psf",
// "mtf" or "spot"; freqs are the MTF frequencies (metric == "mtf").
func computeThroughFocus(run *focusRun, tf *types.FocusThroughFocus, metric string, freqs []float64) *types.FocusThroughFocusComparison {
	opts := run.psfOpts
	if metric == "mtf" {
		opts.MTFCfg = &types.PSFMTFConfig{Frequencies: freqs}
	}
	system := types.System{Surfaces: run.baseSurfaces, StopSurface: run.stopSurface, Pupil: run.psfOpts.Pupil}
	comp := &types.FocusThroughFocusComparison{
		Metric:       metric,
		From:         tf.From,
		Step:         tf.Step,
		Count:        tf.Count,
		Polarization: strings.Join(run.polLabels, ","),
	}
	if metric == "mtf" {
		comp.Frequencies = freqs
	}
	for _, base := range run.planes {
		baseShift := throughFocusBaseShift(run, base)
		scan := types.FocusThroughFocusScan{Base: base, BaseShiftMM: baseShift}
		index := make(map[focusKey]int)
		for i := 0; i < tf.Count; i++ {
			focusMM := tf.From + float64(i)*tf.Step
			o := opts
			o.PlaneShift = baseShift + focusMM
			for _, kp := range throughFocusPoints(run, system, o, metric, focusMM, freqs) {
				idx, ok := index[kp.key]
				if !ok {
					idx = len(scan.Rows)
					index[kp.key] = idx
					scan.Rows = append(scan.Rows, types.FocusThroughFocusRow{
						FieldIndex: kp.key.fieldIndex,
						FieldAngle: kp.fieldAngle,
						Wavelength: kp.key.wavelength,
					})
				}
				scan.Rows[idx].Points = append(scan.Rows[idx].Points, kp.point)
			}
		}
		comp.Scans = append(comp.Scans, scan)
	}
	return comp
}

// focusPlaneLabel maps a plane selector to its output key.
func focusPlaneLabel(p string) string {
	switch p {
	case "all":
		return "focus_plane_all"
	case "best":
		return "best_focus"
	case "white":
		return "focus_plane_white"
	default:
		return "file"
	}
}

// focusPlaneLabels maps the selectors to their output keys.
func focusPlaneLabels(planes []string) []string {
	out := make([]string, len(planes))
	for i, p := range planes {
		out[i] = focusPlaneLabel(p)
	}
	return out
}

// computeFocusPlane runs psf.Compute for one plane convention: the file plane
// as-is, the single all-field best focus (uniform wavefront solve), or each
// field's own best focus. It returns the results and the applied plane shift.
func computeFocusPlane(run *focusRun, plane string) ([]psf.Result, float64, error) {
	surfaces := append([]types.Surface(nil), run.baseSurfaces...)
	opts := run.psfOpts
	shift := 0.0
	switch plane {
	case "all":
		before := append([]types.Surface(nil), surfaces...)
		// Sample the back-focus solve with the same pupil grid the comparison
		// is evaluated at (CLI > YAML > psf default); the solve's coherent-peak
		// objective is sampling-sensitive for aberrated fields. The rest of the
		// configuration (target surface, reference surface, wavelength) comes
		// from the document so `all` is the plane a saved minimum carries.
		bf := run.allFieldSolve("uniform")
		optimize.ApplyBackFocusSolve(surfaces, bf, "wavefront", run.stopSurface,
			run.refWavelength, run.cfgFields, run.cfgWavelengths, run.gc, opts.RayDefinition,
			opts.Pupil)
		// The solve changes a thickness after its internal Precompute, so the
		// image-plane Z would otherwise stay stale and psf.Compute would trace
		// the unsolved plane.
		surface.Precompute(surfaces)
		shift = maxThicknessDelta(before, surfaces)
	case "white":
		before := append([]types.Surface(nil), surfaces...)
		optimize.ApplyBackFocusSolve(surfaces, run.whiteSolve(), "white", run.stopSurface,
			run.refWavelength, run.cfgFields, run.cfgWavelengths, run.gc, opts.RayDefinition,
			opts.Pupil)
		surface.Precompute(surfaces)
		shift = maxThicknessDelta(before, surfaces)
	case "best":
		opts.BestFocus = true
	}
	results, err := psf.Compute(
		types.System{Surfaces: surfaces, StopSurface: run.stopSurface},
		run.gc, run.fields, run.wavelengths, opts)
	return results, shift, err
}

// computeFocusPlanes evaluates every requested plane and indexes the results by
// (field, wavelength, polarization). order is the sorted union of the keys and
// shiftAll the image-plane shift the `all` convention applied.
func computeFocusPlanes(run *focusRun) (map[string]map[focusKey]*psf.Result, []focusKey, float64, float64, error) {
	byPlane := make(map[string]map[focusKey]*psf.Result, len(run.planes))
	seen := make(map[focusKey]bool)
	var order []focusKey
	shiftAll, shiftWhite := 0.0, 0.0
	for _, plane := range run.planes {
		results, shift, err := computeFocusPlane(run, plane)
		if err != nil {
			return nil, nil, 0, 0, err
		}
		switch plane {
		case "all":
			shiftAll = shift
		case "white":
			shiftWhite = shift
		}
		m := make(map[focusKey]*psf.Result, len(results))
		for i := range results {
			r := &results[i]
			k := focusKey{r.FieldIndex, r.Wavelength, r.Polarization}
			m[k] = r
			if !seen[k] {
				seen[k] = true
				order = append(order, k)
			}
		}
		byPlane[plane] = m
	}
	sort.Slice(order, func(i, j int) bool {
		if order[i].fieldIndex != order[j].fieldIndex {
			return order[i].fieldIndex < order[j].fieldIndex
		}
		if order[i].wavelength != order[j].wavelength {
			return order[i].wavelength < order[j].wavelength
		}
		return order[i].pol < order[j].pol
	})
	return byPlane, order, shiftAll, shiftWhite, nil
}

// firstFocusResult returns any plane's result for a key (for row metadata).
func firstFocusResult(byPlane map[string]map[focusKey]*psf.Result, k focusKey) *psf.Result {
	for _, plane := range []string{"file", "all", "white", "best"} {
		if r := byPlane[plane][k]; r != nil {
			return r
		}
	}
	return nil
}

// writeFocusDocument emits the pipeline document for one `focus` comparison.
// The caller writes the effective settings back first (that is what creates a
// missing input.Focus section), optionally records the through-focus request,
// and then hands the comparison over here.
func writeFocusDocument(input types.Input, comp *types.FocusComparison, command string) {
	output := types.Output{Input: input, FocusComparison: comp}
	withOutputMetadata(&output.Input, command, subcmdArgs())
	writeYAML(&output)
}

// runFocusMTF implements `focus mtf`.
func runFocusMTF(data []byte, args []string) {
	fs := flag.NewFlagSet("focus mtf", flag.ExitOnError)
	fl := clispec.Bind(clispec.FocusMTF, fs)
	if err := fl.Parse(args); err != nil {
		errExitf("Error: %v", err)
	}

	input := parseFieldInput(data, "(for fields)")
	var mtfCfg *types.FocusMTFConfig
	if input.Focus != nil {
		mtfCfg = input.Focus.MTF
	}
	y := focusYAMLFromMTF(mtfCfg)
	freqs := focusFrequencies(fl.Floats("frequencies"), mtfCfg)

	if tf := resolveThroughFocus(fl, y); tf != nil {
		run := buildFocusRun(&input, fl, y, parseThroughFocusPlanes)
		comp := computeThroughFocus(run, tf, "mtf", freqs)
		writeBackFocusMTF(&input, run, freqs)
		input.Focus.MTF.ThroughFocus = tf
		writeFocusDocument(input, &types.FocusComparison{ThroughFocus: comp}, "focus mtf")
		return
	}

	run := buildFocusRun(&input, fl, y, parseFocusPlanes)
	run.psfOpts.MTFCfg = &types.PSFMTFConfig{Frequencies: freqs}

	byPlane, order, shiftAll, shiftWhite, err := computeFocusPlanes(run)
	if err != nil {
		errExitf("Error: %v", err)
	}
	seenMTF := map[string]bool{}
	for _, plane := range run.planes {
		for _, k := range order {
			if r := byPlane[plane][k]; r != nil {
				warnMTFFrequencyOutOfRange("focus mtf", r.MTF, freqs, seenMTF)
			}
		}
	}
	rows := buildFocusMTFRows(byPlane, order, freqs)
	if len(rows) == 0 {
		errExitf("Error: no focus comparison rows computed (check fields/wavelengths/planes)")
	}

	comp := &types.FocusMTFComparison{
		Planes:                 focusPlaneLabels(run.planes),
		Frequencies:            freqs,
		FocusPlaneAllShiftMM:   shiftAll,
		FocusPlaneWhiteShiftMM: shiftWhite,
		Polarization:           strings.Join(run.polLabels, ","),
		Rows:                   rows,
	}

	writeBackFocusMTF(&input, run, freqs)
	writeFocusDocument(input, &types.FocusComparison{MTF: comp}, "focus mtf")
}

// runFocusPSF implements `focus psf`.
func runFocusPSF(data []byte, args []string) {
	fs := flag.NewFlagSet("focus psf", flag.ExitOnError)
	fl := clispec.Bind(clispec.Focus, fs)
	if err := fl.Parse(args); err != nil {
		errExitf("Error: %v", err)
	}

	input := parseFieldInput(data, "(for fields)")
	var psfCfg *types.FocusPSFConfig
	if input.Focus != nil {
		psfCfg = input.Focus.PSF
	}
	y := focusYAMLFromPSF(psfCfg)

	if tf := resolveThroughFocus(fl, y); tf != nil {
		run := buildFocusRun(&input, fl, y, parseThroughFocusPlanes)
		comp := computeThroughFocus(run, tf, "psf", nil)
		writeBackFocusPSF(&input, run)
		input.Focus.PSF.ThroughFocus = tf
		writeFocusDocument(input, &types.FocusComparison{ThroughFocus: comp}, "focus psf")
		return
	}

	run := buildFocusRun(&input, fl, y, parseFocusPlanes)

	byPlane, order, shiftAll, shiftWhite, err := computeFocusPlanes(run)
	if err != nil {
		errExitf("Error: %v", err)
	}
	rows := buildFocusPSFRows(byPlane, order)
	if len(rows) == 0 {
		errExitf("Error: no focus comparison rows computed (check fields/wavelengths/planes)")
	}

	comp := &types.FocusPSFComparison{
		Planes:                 focusPlaneLabels(run.planes),
		FocusPlaneAllShiftMM:   shiftAll,
		FocusPlaneWhiteShiftMM: shiftWhite,
		Polarization:           strings.Join(run.polLabels, ","),
		Rows:                   rows,
	}

	writeBackFocusPSF(&input, run)
	writeFocusDocument(input, &types.FocusComparison{PSF: comp}, "focus psf")
}

// runFocusSpot implements `focus spot`: the geometric (ray) spot RMS and its
// x/y and tangential/sagittal decompositions, compared across the plane
// conventions (or a through-focus scan). It needs no Huygens integral.
func runFocusSpot(data []byte, args []string) {
	fs := flag.NewFlagSet("focus spot", flag.ExitOnError)
	fl := clispec.Bind(clispec.Focus, fs)
	if err := fl.Parse(args); err != nil {
		errExitf("Error: %v", err)
	}

	input := parseFieldInput(data, "(for fields)")
	var spotCfg *types.FocusSpotConfig
	if input.Focus != nil {
		spotCfg = input.Focus.Spot
	}
	y := focusYAMLFromSpot(spotCfg)

	if tf := resolveThroughFocus(fl, y); tf != nil {
		run := buildFocusRun(&input, fl, y, parseThroughFocusPlanes)
		comp := computeThroughFocus(run, tf, "spot", nil)
		writeBackFocusSpot(&input, run)
		input.Focus.Spot.ThroughFocus = tf
		writeFocusDocument(input, &types.FocusComparison{ThroughFocus: comp}, "focus spot")
		return
	}

	run := buildFocusRun(&input, fl, y, parseFocusPlanes)

	byPlane, order, shiftAll, shiftWhite, err := computeFocusSpotPlanes(run)
	if err != nil {
		errExitf("Error: %v", err)
	}
	rows := buildFocusSpotRows(byPlane, order)
	if len(rows) == 0 {
		errExitf("Error: no focus comparison rows computed (check fields/wavelengths/planes)")
	}

	comp := &types.FocusSpotComparison{
		Planes:                 focusPlaneLabels(run.planes),
		FocusPlaneAllShiftMM:   shiftAll,
		FocusPlaneWhiteShiftMM: shiftWhite,
		Polarization:           strings.Join(run.polLabels, ","),
		Rows:                   rows,
	}

	writeBackFocusSpot(&input, run)
	writeFocusDocument(input, &types.FocusComparison{Spot: comp}, "focus spot")
}

// computeFocusSpotPlane evaluates one plane convention for the geometric spot:
// file (as-is), all (the single all-field best-focus plane shift), or best
// (each field's own coherent-peak best focus).
func computeFocusSpotPlane(run *focusRun, plane string) ([]psf.SpotResult, float64, error) {
	opts := run.psfOpts
	shift := 0.0
	switch plane {
	case "all":
		shift = throughFocusBaseShift(run, "all")
		opts.PlaneShift = shift
	case "white":
		shift = whiteFocusShift(run)
		opts.PlaneShift = shift
	case "best":
		opts.BestFocus = true
	}
	results, err := psf.ComputeSpot(
		types.System{Surfaces: run.baseSurfaces, StopSurface: run.stopSurface, Pupil: run.psfOpts.Pupil},
		run.gc, run.fields, run.wavelengths, opts)
	return results, shift, err
}

// computeFocusSpotPlanes evaluates every requested plane and indexes the
// results by (field, wavelength, polarization).
func computeFocusSpotPlanes(run *focusRun) (map[string]map[focusKey]*psf.SpotResult, []focusKey, float64, float64, error) {
	byPlane := make(map[string]map[focusKey]*psf.SpotResult, len(run.planes))
	seen := make(map[focusKey]bool)
	var order []focusKey
	shiftAll, shiftWhite := 0.0, 0.0
	for _, plane := range run.planes {
		results, shift, err := computeFocusSpotPlane(run, plane)
		if err != nil {
			return nil, nil, 0, 0, err
		}
		switch plane {
		case "all":
			shiftAll = shift
		case "white":
			shiftWhite = shift
		}
		m := make(map[focusKey]*psf.SpotResult, len(results))
		for i := range results {
			r := &results[i]
			k := focusKey{r.FieldIndex, r.Wavelength, r.Polarization}
			m[k] = r
			if !seen[k] {
				seen[k] = true
				order = append(order, k)
			}
		}
		byPlane[plane] = m
	}
	sort.Slice(order, func(i, j int) bool {
		if order[i].fieldIndex != order[j].fieldIndex {
			return order[i].fieldIndex < order[j].fieldIndex
		}
		if order[i].wavelength != order[j].wavelength {
			return order[i].wavelength < order[j].wavelength
		}
		return order[i].pol < order[j].pol
	})
	return byPlane, order, shiftAll, shiftWhite, nil
}

// buildFocusSpotRows tabulates the per-plane spot metrics for every key.
func buildFocusSpotRows(byPlane map[string]map[focusKey]*psf.SpotResult, order []focusKey) []types.FocusSpotRow {
	rows := make([]types.FocusSpotRow, 0, len(order))
	for _, k := range order {
		var ref *psf.SpotResult
		for _, plane := range []string{"file", "all", "white", "best"} {
			if r := byPlane[plane][k]; r != nil {
				ref = r
				break
			}
		}
		if ref == nil {
			continue
		}
		rows = append(rows, types.FocusSpotRow{
			FieldIndex:      k.fieldIndex,
			FieldAngle:      ref.FieldAngle,
			Wavelength:      k.wavelength,
			File:            focusSpotPlane(byPlane["file"][k]),
			FocusPlaneAll:   focusSpotPlane(byPlane["all"][k]),
			FocusPlaneWhite: focusSpotPlane(byPlane["white"][k]),
			BestFocus:       focusSpotPlane(byPlane["best"][k]),
		})
	}
	return rows
}

func focusSpotPlane(r *psf.SpotResult) *types.FocusSpotPlane {
	if r == nil {
		return nil
	}
	return &types.FocusSpotPlane{
		SpotRMS:          r.SpotRMS,
		SpotRMSX:         r.SpotRMSX,
		SpotRMSY:         r.SpotRMSY,
		SpotRMST:         r.SpotRMST,
		SpotRMSS:         r.SpotRMSS,
		CentroidX:        r.CentroidX,
		CentroidY:        r.CentroidY,
		BestFocusShiftMM: r.BestFocusShift,
	}
}

// focusFrequencies resolves the reported spatial frequencies: the flag, else
// the YAML list, else the 50 lp/mm default.
func focusFrequencies(flagVals []float64, cfg *types.FocusMTFConfig) []float64 {
	if len(flagVals) > 0 {
		return flagVals
	}
	if cfg != nil && len(cfg.Frequencies) > 0 {
		return cfg.Frequencies
	}
	return []float64{50}
}

// buildFocusMTFRows tabulates the per-plane MTF for every key.
func buildFocusMTFRows(byPlane map[string]map[focusKey]*psf.Result, order []focusKey, freqs []float64) []types.FocusMTFRow {
	rows := make([]types.FocusMTFRow, 0, len(order))
	for _, k := range order {
		ref := firstFocusResult(byPlane, k)
		if ref == nil {
			continue
		}
		rows = append(rows, types.FocusMTFRow{
			FieldIndex:      k.fieldIndex,
			FieldAngle:      ref.FieldAngle,
			Wavelength:      k.wavelength,
			File:            focusMTFPlane(byPlane["file"][k], freqs),
			FocusPlaneAll:   focusMTFPlane(byPlane["all"][k], freqs),
			FocusPlaneWhite: focusMTFPlane(byPlane["white"][k], freqs),
			BestFocus:       focusMTFPlane(byPlane["best"][k], freqs),
		})
	}
	return rows
}

func focusMTFPlane(r *psf.Result, freqs []float64) *types.FocusMTFPlane {
	if r == nil {
		return nil
	}
	return &types.FocusMTFPlane{
		Strehl:           r.Strehl,
		BestFocusShiftMM: r.BestFocusShift,
		Sagittal:         mtfAxisValues(r.MTF, true, freqs),
		Tangential:       mtfAxisValues(r.MTF, false, freqs),
	}
}

// mtfAxisValues samples the evaluated MTF of one axis at each frequency.
func mtfAxisValues(m *types.PSFMTFSummary, sagittal bool, freqs []float64) []float64 {
	out := make([]float64, len(freqs))
	if m == nil {
		for i := range out {
			out[i] = math.NaN()
		}
		return out
	}
	axis := m.Tangential
	if sagittal {
		axis = m.Sagittal
	}
	for i, f := range freqs {
		out[i] = mtfAtFrequency(axis, f)
	}
	return out
}

// mtfAtFrequency returns the evaluated MTF at f (NaN when f was not evaluated).
func mtfAtFrequency(axis types.PSFMTFAxis, f float64) float64 {
	tol := 1e-9 * math.Max(1, math.Abs(f))
	for _, p := range axis.Evaluated {
		if math.Abs(p.Frequency-f) <= tol {
			return p.MTF
		}
	}
	return math.NaN()
}

// buildFocusPSFRows tabulates the per-plane PSF metrics for every key.
func buildFocusPSFRows(byPlane map[string]map[focusKey]*psf.Result, order []focusKey) []types.FocusPSFRow {
	rows := make([]types.FocusPSFRow, 0, len(order))
	for _, k := range order {
		ref := firstFocusResult(byPlane, k)
		if ref == nil {
			continue
		}
		rows = append(rows, types.FocusPSFRow{
			FieldIndex:      k.fieldIndex,
			FieldAngle:      ref.FieldAngle,
			Wavelength:      k.wavelength,
			File:            focusPSFPlane(byPlane["file"][k]),
			FocusPlaneAll:   focusPSFPlane(byPlane["all"][k]),
			FocusPlaneWhite: focusPSFPlane(byPlane["white"][k]),
			BestFocus:       focusPSFPlane(byPlane["best"][k]),
		})
	}
	return rows
}

func focusPSFPlane(r *psf.Result) *types.FocusPSFPlane {
	if r == nil {
		return nil
	}
	return &types.FocusPSFPlane{
		Strehl:            r.Strehl,
		FWHMX:             r.FWHMX,
		FWHMY:             r.FWHMY,
		EncircledEnergy50: r.Encircled50,
		CentroidX:         r.CentroidX,
		CentroidY:         r.CentroidY,
		BestFocusShiftMM:  r.BestFocusShift,
	}
}

// writeBackFocusMTF stores the effective `focus mtf` options so the pipeline
// reflects what was actually computed (flags override YAML).
func writeBackFocusMTF(input *types.Input, run *focusRun, freqs []float64) {
	if input.Focus == nil {
		input.Focus = &types.FocusConfig{}
	}
	if input.Focus.MTF == nil {
		input.Focus.MTF = &types.FocusMTFConfig{}
	}
	c := input.Focus.MTF
	c.Wavelengths = run.wavelengths
	c.WavelengthSet = run.wavelengthSet
	c.Frequencies = freqs
	c.Fields = run.selected
	c.Planes = run.planes
	c.Polarization = strings.Join(run.polLabels, ",")
	c.ReferenceSurface = run.psfOpts.ReferenceSurface
	c.NumRays = run.psfOpts.NumRays
	c.GridSize = run.psfOpts.GridSize
	c.ConvergeCheck = &run.psfOpts.ConvergeCheck
}

// writeBackFocusPSF stores the effective `focus psf` options.
func writeBackFocusPSF(input *types.Input, run *focusRun) {
	if input.Focus == nil {
		input.Focus = &types.FocusConfig{}
	}
	if input.Focus.PSF == nil {
		input.Focus.PSF = &types.FocusPSFConfig{}
	}
	c := input.Focus.PSF
	c.Wavelengths = run.wavelengths
	c.WavelengthSet = run.wavelengthSet
	c.Fields = run.selected
	c.Planes = run.planes
	c.Polarization = strings.Join(run.polLabels, ",")
	c.ReferenceSurface = run.psfOpts.ReferenceSurface
	c.NumRays = run.psfOpts.NumRays
	c.GridSize = run.psfOpts.GridSize
	c.ConvergeCheck = &run.psfOpts.ConvergeCheck
}

// writeBackFocusSpot stores the effective `focus spot` options.
func writeBackFocusSpot(input *types.Input, run *focusRun) {
	if input.Focus == nil {
		input.Focus = &types.FocusConfig{}
	}
	if input.Focus.Spot == nil {
		input.Focus.Spot = &types.FocusSpotConfig{}
	}
	c := input.Focus.Spot
	c.Wavelengths = run.wavelengths
	c.WavelengthSet = run.wavelengthSet
	c.Fields = run.selected
	c.Planes = run.planes
	c.Polarization = strings.Join(run.polLabels, ",")
	c.ReferenceSurface = run.psfOpts.ReferenceSurface
	c.NumRays = run.psfOpts.NumRays
}

// focusSpotPlaneEntries lists the present plane blocks of a spot row.
func focusSpotPlaneEntries(row types.FocusSpotRow) []struct {
	name  string
	plane *types.FocusSpotPlane
} {
	return []struct {
		name  string
		plane *types.FocusSpotPlane
	}{
		{"file", row.File},
		{"focus_plane_all", row.FocusPlaneAll},
		{"focus_plane_white", row.FocusPlaneWhite},
		{"best_focus", row.BestFocus},
	}
}

// focusMTFPlaneEntries lists the present plane blocks of a row in canonical
// order, with their output names.
func focusMTFPlaneEntries(row types.FocusMTFRow) []struct {
	name  string
	plane *types.FocusMTFPlane
} {
	return []struct {
		name  string
		plane *types.FocusMTFPlane
	}{
		{"file", row.File},
		{"focus_plane_all", row.FocusPlaneAll},
		{"focus_plane_white", row.FocusPlaneWhite},
		{"best_focus", row.BestFocus},
	}
}

func focusPSFPlaneEntries(row types.FocusPSFRow) []struct {
	name  string
	plane *types.FocusPSFPlane
} {
	return []struct {
		name  string
		plane *types.FocusPSFPlane
	}{
		{"file", row.File},
		{"focus_plane_all", row.FocusPlaneAll},
		{"focus_plane_white", row.FocusPlaneWhite},
		{"best_focus", row.BestFocus},
	}
}

// writeFocusMTFTable writes a human-readable MTF comparison to w. It is used by
// `list focus` (w = stdout); the `focus` command itself no longer prints a
// table (its stdout stays a clean pipeline document).
func writeFocusMTFTable(w io.Writer, c *types.FocusMTFComparison) {
	fmt.Fprintf(w, "focus mtf: MTF comparison (planes: %s, polarization: %s)\n",
		strings.Join(c.Planes, ", "), c.Polarization)
	if c.FocusPlaneAllShiftMM != 0 {
		fmt.Fprintf(w, "  all-field best-focus shift: %.6f mm\n", c.FocusPlaneAllShiftMM)
	}
	if c.FocusPlaneWhiteShiftMM != 0 {
		fmt.Fprintf(w, "  white best-focus shift: %.6f mm\n", c.FocusPlaneWhiteShiftMM)
	}
	header := fmt.Sprintf("  %-4s %-7s %-9s %-16s %-8s", "fld", "angle", "wl(nm)", "plane", "strehl")
	for _, f := range c.Frequencies {
		header += fmt.Sprintf("  %-14s", fmt.Sprintf("MTF%.0f(sag/tan)", f))
	}
	fmt.Fprintln(w, header)
	for _, row := range c.Rows {
		for _, e := range focusMTFPlaneEntries(row) {
			if e.plane == nil {
				continue
			}
			line := fmt.Sprintf("  %-4d %-7.2f %-9.1f %-16s %-8.4f",
				row.FieldIndex, row.FieldAngle, row.Wavelength*1e6, e.name, e.plane.Strehl)
			for i := range c.Frequencies {
				sag, tan := math.NaN(), math.NaN()
				if i < len(e.plane.Sagittal) {
					sag = e.plane.Sagittal[i]
				}
				if i < len(e.plane.Tangential) {
					tan = e.plane.Tangential[i]
				}
				line += fmt.Sprintf("  %-14s", fmt.Sprintf("%.3f/%.3f", sag, tan))
			}
			fmt.Fprintln(w, line)
		}
	}
}

// writeFocusPSFTable writes a human-readable PSF comparison to w (see
// writeFocusMTFTable).
func writeFocusPSFTable(w io.Writer, c *types.FocusPSFComparison) {
	fmt.Fprintf(w, "focus psf: PSF comparison (planes: %s, polarization: %s)\n",
		strings.Join(c.Planes, ", "), c.Polarization)
	if c.FocusPlaneAllShiftMM != 0 {
		fmt.Fprintf(w, "  all-field best-focus shift: %.6f mm\n", c.FocusPlaneAllShiftMM)
	}
	if c.FocusPlaneWhiteShiftMM != 0 {
		fmt.Fprintf(w, "  white best-focus shift: %.6f mm\n", c.FocusPlaneWhiteShiftMM)
	}
	fmt.Fprintf(w, "  %-4s %-7s %-9s %-16s %-8s %-9s %-9s %-10s %-10s %-10s\n",
		"fld", "angle", "wl(nm)", "plane", "strehl", "fwhm_x", "fwhm_y", "ee50", "centroid_x", "centroid_y")
	for _, row := range c.Rows {
		for _, e := range focusPSFPlaneEntries(row) {
			if e.plane == nil {
				continue
			}
			fmt.Fprintf(w, "  %-4d %-7.2f %-9.1f %-16s %-8.4f %-9.5f %-9.5f %-10.5f %-10.4f %-10.4f\n",
				row.FieldIndex, row.FieldAngle, row.Wavelength*1e6, e.name,
				e.plane.Strehl, e.plane.FWHMX, e.plane.FWHMY,
				e.plane.EncircledEnergy50, e.plane.CentroidX, e.plane.CentroidY)
		}
	}
}

// writeFocusSpotTable writes a human-readable geometric-spot comparison to w.
// Six metric columns: the scalar RMS radius, its tangential/sagittal and x/y
// decompositions, and the combined centroid (all mm).
func writeFocusSpotTable(w io.Writer, c *types.FocusSpotComparison) {
	fmt.Fprintf(w, "focus spot: spot RMS comparison (planes: %s, polarization: %s, mm)\n",
		strings.Join(c.Planes, ", "), c.Polarization)
	if c.FocusPlaneAllShiftMM != 0 {
		fmt.Fprintf(w, "  all-field best-focus shift: %.6f mm\n", c.FocusPlaneAllShiftMM)
	}
	if c.FocusPlaneWhiteShiftMM != 0 {
		fmt.Fprintf(w, "  white best-focus shift: %.6f mm\n", c.FocusPlaneWhiteShiftMM)
	}
	fmt.Fprintf(w, "  %-4s %-7s %-9s %-16s %-9s %-9s %-9s %-9s %-9s %-18s\n",
		"fld", "angle", "wl(nm)", "plane", "spot_rms", "rms_t", "rms_s", "rms_x", "rms_y", "centroid")
	for _, row := range c.Rows {
		for _, e := range focusSpotPlaneEntries(row) {
			if e.plane == nil {
				continue
			}
			fmt.Fprintf(w, "  %-4d %-7.2f %-9.1f %-16s %-9.5f %-9.5f %-9.5f %-9.5f %-9.5f %-18s\n",
				row.FieldIndex, row.FieldAngle, row.Wavelength*1e6, e.name,
				e.plane.SpotRMS, e.plane.SpotRMST, e.plane.SpotRMSS,
				e.plane.SpotRMSX, e.plane.SpotRMSY,
				fmt.Sprintf("%.4f,%.4f", e.plane.CentroidX, e.plane.CentroidY))
		}
	}
}

// throughFocusBaseNames lists the scan bases in order (file, all, on_axis).
func throughFocusBaseNames(c *types.FocusThroughFocusComparison) string {
	names := make([]string, len(c.Scans))
	for i, s := range c.Scans {
		names[i] = s.Base
	}
	return strings.Join(names, ", ")
}

// writeFocusThroughFocusTable writes a human-readable through-focus scan to w
// (see writeFocusMTFTable).
func writeFocusThroughFocusTable(w io.Writer, c *types.FocusThroughFocusComparison) {
	fmt.Fprintf(w, "focus %s: through-focus (from %.3f, step %.3f, count %d, bases: %s, polarization: %s)\n",
		c.Metric, c.From, c.Step, c.Count, throughFocusBaseNames(c), c.Polarization)
	if c.Metric == "mtf" {
		header := fmt.Sprintf("  %-8s %-4s %-7s %-9s %-9s %-8s", "base", "fld", "angle", "wl(nm)", "focus_mm", "strehl")
		for _, f := range c.Frequencies {
			header += fmt.Sprintf("  %-14s", fmt.Sprintf("MTF%.0f(sag/tan)", f))
		}
		fmt.Fprintln(w, header)
		for _, s := range c.Scans {
			for _, row := range s.Rows {
				for _, p := range row.Points {
					line := fmt.Sprintf("  %-8s %-4d %-7.2f %-9.1f %-9.3f %-8.4f",
						s.Base, row.FieldIndex, row.FieldAngle, row.Wavelength*1e6, p.FocusMM, p.Strehl)
					for i := range c.Frequencies {
						sag, tan := math.NaN(), math.NaN()
						if i < len(p.Sagittal) {
							sag = p.Sagittal[i]
						}
						if i < len(p.Tangential) {
							tan = p.Tangential[i]
						}
						line += fmt.Sprintf("  %-14s", fmt.Sprintf("%.3f/%.3f", sag, tan))
					}
					fmt.Fprintln(w, line)
				}
			}
		}
		return
	}
	if c.Metric == "spot" {
		fmt.Fprintf(w, "  %-8s %-4s %-7s %-9s %-9s %-9s %-9s %-9s %-9s %-9s %-18s\n",
			"base", "fld", "angle", "wl(nm)", "focus_mm", "spot_rms", "rms_t", "rms_s", "rms_x", "rms_y", "centroid")
		for _, s := range c.Scans {
			for _, row := range s.Rows {
				for _, p := range row.Points {
					fmt.Fprintf(w, "  %-8s %-4d %-7.2f %-9.1f %-9.3f %-9.5f %-9.5f %-9.5f %-9.5f %-9.5f %-18s\n",
						s.Base, row.FieldIndex, row.FieldAngle, row.Wavelength*1e6, p.FocusMM,
						p.SpotRMS, p.SpotRMST, p.SpotRMSS, p.SpotRMSX, p.SpotRMSY,
						fmt.Sprintf("%.4f,%.4f", p.CentroidX, p.CentroidY))
				}
			}
		}
		return
	}
	fmt.Fprintf(w, "  %-8s %-4s %-7s %-9s %-9s %-8s %-9s %-9s %-10s %-10s %-10s\n",
		"base", "fld", "angle", "wl(nm)", "focus_mm", "strehl", "fwhm_x", "fwhm_y", "ee50", "centroid_x", "centroid_y")
	for _, s := range c.Scans {
		for _, row := range s.Rows {
			for _, p := range row.Points {
				fmt.Fprintf(w, "  %-8s %-4d %-7.2f %-9.1f %-9.3f %-8.4f %-9.5f %-9.5f %-10.5f %-10.4f %-10.4f\n",
					s.Base, row.FieldIndex, row.FieldAngle, row.Wavelength*1e6, p.FocusMM, p.Strehl,
					p.FWHMX, p.FWHMY, p.EncircledEnergy50, p.CentroidX, p.CentroidY)
			}
		}
	}
}
