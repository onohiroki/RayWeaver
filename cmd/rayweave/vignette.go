package main

import (
	"flag"
	"fmt"
	"math"
	"os"

	"github.com/hiroki/rayweaver/internal/clispec"
	"github.com/hiroki/rayweaver/internal/spectral"
	"github.com/hiroki/rayweaver/internal/types"
	"github.com/hiroki/rayweaver/internal/vignette"
)

func runVignette(data []byte) {
	fs := flag.NewFlagSet("vignette", flag.ExitOnError)
	opts := clispec.Bind(clispec.Vignette, fs)
	if err := opts.Parse(os.Args[2:]); err != nil {
		errExitf("Error: %v", err)
	}
	configFlag := opts.String("config")

	input := parseYAML[types.Input](data)

	if input.Chief == nil {
		errExitf("Error: 'chief' section is required")
	}

	// Resolve effective settings. The reference wavelength is system-wide and is
	// shared with chief and paraxial.
	vcfg := input.Vignette
	if vcfg == nil {
		vcfg = &types.VignetteConfig{}
	}
	iterationsEff := opts.Int("iterations")
	if !opts.Set("iterations") && vcfg.Iterations > 0 {
		iterationsEff = vcfg.Iterations
	}
	minGlassPathEff := opts.Float("min-glass-path")
	if !opts.Set("min-glass-path") && vcfg.MinGlassPath > 0 {
		minGlassPathEff = vcfg.MinGlassPath
	}
	clearanceMMEff := opts.Float("clearance-mm")
	if !opts.Set("clearance-mm") && vcfg.ClearanceMM > 0 {
		clearanceMMEff = vcfg.ClearanceMM
	}
	wlEff := effectiveReferenceWavelength(input.Chief)
	if opts.Set("wl") && opts.Float("wl") > 0 {
		wlEff = opts.Float("wl")
	}
	input.Chief.ReferenceWavelength = wlEff
	// Principle 3: the table writes the given settings back into vignette:; the
	// reference wavelength is shared with chief/paraxial and is always written.
	opts.WriteBack(&input)
	if opts.Set("wl") {
		input.Chief.ReferenceWavelength = wlEff
		// Preserve the pre-table output shape: any of these flags used to
		// materialise the (possibly empty) vignette section.
		if input.Vignette == nil {
			input.Vignette = &types.VignetteConfig{}
		}
	}

	gc, _ := openGlass(&input, opts.String("glass-dir"))

	surfaces := surfacesFor(input.Configs, &configFlag)

	// Snapshot the input computed diameters for the before/after report.
	beforeByID := make(map[int]float64, len(surfaces))
	for _, s := range surfaces {
		beforeByID[s.ID] = s.ComputedDiameter
	}

	// Resolve field definitions like `chief`: the selected config's own fields
	// win (see resolveConfigFieldDefs).
	fields := resolveConfigFieldDefs(input, &configFlag)
	if len(fields) == 0 {
		errExitf("Error: 'fields' or 'field_angles' is required")
	}

	pol := types.NewCircularJones(true)
	if input.Rays != nil {
		pol = input.Rays.Polarization
	}

	// Diameter sizing envelopes every declared/evaluated wavelength, not only
	// the reference: F/C/g (or a continuous spectrum) can shift the footprint
	// enough that a d-line aperture clips them.
	sizingWavelengths := []float64{wlEff}
	seenWL := map[float64]bool{wlEff: true}
	addWL := func(wl float64) {
		if wl > 0 && !seenWL[wl] {
			seenWL[wl] = true
			sizingWavelengths = append(sizingWavelengths, wl)
		}
	}
	for _, w := range selectedConfigWavelengths(input.Configs, configFlag) {
		addWL(w.Value)
	}
	if input.Spectrum != nil {
		samples, err := spectral.SpectralSamples(input.Spectrum, 10)
		if err != nil {
			errExitf("Error: %v", err)
		}
		for _, s := range samples {
			addWL(s.Value)
		}
	}

	pupil, surfaces := prepareSelectedSurfaces(&input, configFlag, fields, wlEff, gc)
	res := vignette.Run(surfaces, vignette.Options{
		Fields:        fields,
		RefSurface:    input.Chief.ReferenceSurface,
		StopSurface:   pupil.StopSurface,
		Pupil:         &pupil,
		NumRays:       input.Chief.NumRays,
		GridType:      input.Chief.GridType,
		Wavelength:    wlEff,
		Wavelengths:   sizingWavelengths,
		MinGlassPath:  minGlassPathEff,
		ClearanceMM:   clearanceMMEff,
		Iterations:    iterationsEff,
		RayDefinition: chiefRayDefinition(input),
	}, gc)

	// Write back the settled diameters and applied min_glass_path values.
	resByID := make(map[int]types.Surface, len(res.Surfaces))
	for _, s := range res.Surfaces {
		resByID[s.ID] = s
	}
	for i := range surfaces {
		if s, ok := resByID[surfaces[i].ID]; ok {
			surfaces[i].Diameter = s.Diameter
			surfaces[i].ComputedDiameter = s.ComputedDiameter
			surfaces[i].MaxDiameter = s.MaxDiameter
			surfaces[i].MinGlassPath = s.MinGlassPath
		}
	}
	if opts.Bool("freeze") {
		freezeComputedApertures(surfaces)
	}

	// A field the solve dropped (its declared image_height is not the one the
	// system forms) is reported, not silently missing from chief_rays and
	// vignetting_result.fields.
	for _, w := range res.Warnings {
		fmt.Fprintf(os.Stderr, "rayweave[vignette]: warning: %s\n", w)
	}
	warnFieldSkips("", res.FieldSolutions)

	chiefRays := make([]types.ChiefRayResult, len(res.ChiefRays))
	rayList := make([]types.Ray, 0, 2*len(res.Fields))
	for i, r := range res.ChiefRays {
		cr := types.ChiefRayResult{
			FieldAngle:    r.FieldAngle,
			ChiefRay:      r.ChiefRay,
			ImageHeight:   r.ImageHeight,
			EntrancePupil: r.EntrancePupil,
			ExitPupil:     r.ExitPupil,
			SpotStats:     r.SpotStats,
			PupilProbe:    r.ProbeOK,
			PupilProbeZ:   r.ProbeZ,
			// Nil for a field that was not clipped below the grid's survival
			// threshold; `omitempty` then leaves it out of the pipeline YAML.
			EffectiveVignetting: r.EffectiveVignetting,
		}
		if input.Chief.DumpMap && len(r.GridPoints) > 0 {
			cr.GridPoints = r.GridPoints
		}
		chiefRays[i] = cr
	}

	// Chief rays live in chief_rays[].chief_ray (single source); the rays
	// section carries only the marginal rays (plus polarization) so the output
	// stays pipe-compatible without duplicating every chief ray.
	for _, f := range res.Fields {
		if f.MarginalUpper != nil {
			rayList = append(rayList, *f.MarginalUpper)
		}
		if f.MarginalLower != nil {
			rayList = append(rayList, *f.MarginalLower)
		}
	}

	input.Rays = &types.RayInput{
		Polarization: pol,
		Rays:         rayList,
	}

	vr := &types.VignettingResult{
		Iterations:   res.Iterations,
		MinGlassPath: res.MinGlassPath,
		StopSurface:  res.StopSurface,
		Fields:       make([]types.VignettingField, len(res.Fields)),
	}
	for i, f := range res.Fields {
		vr.Fields[i] = f.VignettingField
	}
	for _, s := range res.Surfaces {
		// Only a fit-managed surface (no declared diameter) changes its
		// effective clear aperture here; a fixed surface's computed value is
		// a report, not a new hardware size.
		if s.Diameter <= 0 && s.ComputedDiameter > 0 && math.Abs(s.ComputedDiameter-beforeByID[s.ID]) > 1e-9 {
			vr.Diameters = append(vr.Diameters, types.DiameterState{
				SurfaceID: s.ID,
				Before:    beforeByID[s.ID],
				After:     s.ComputedDiameter,
			})
		}
	}

	output := types.Output{
		Input:      input,
		ChiefRays:  chiefRays,
		Vignetting: vr,
	}
	withOutputMetadata(&output.Input, "vignette", subcmdArgs())

	writeYAML(&output)
}
