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

	// Target configs: --config selects one; otherwise every config is analysed so
	// the sized diameters cover all zoom positions and the report covers each
	// config and each field angle.
	var targetIdx []int
	if configFlag != "" {
		idx, err := resolveConfig(input.Configs, configFlag)
		if idx < 0 {
			errExitf("Error: %s", err)
		}
		targetIdx = []int{idx}
	} else {
		for i := range input.Configs {
			targetIdx = append(targetIdx, i)
		}
	}
	if len(targetIdx) == 0 {
		errExitf("Error: no configs to process (define configs[].surfaces)")
	}

	// Snapshot the input computed diameters for the before/after report.
	beforeByID := make(map[int]float64)
	for _, ci := range targetIdx {
		for _, s := range input.Configs[ci].Surfaces {
			if _, ok := beforeByID[s.ID]; !ok {
				beforeByID[s.ID] = s.ComputedDiameter
			}
		}
	}

	pol := types.NewCircularJones(true)
	if input.Rays != nil {
		pol = input.Rays.Polarization
	}

	// Union of settled diameters across configs (max per surface ID).
	unionDiam := make(map[int]float64)
	unionMinGlass := make(map[int]float64)

	var allFields []types.VignettingField
	var stopSurface int
	minGlassPathReported := minGlassPathEff
	lastIterations := 0

	for _, ci := range targetIdx {
		cfg := &input.Configs[ci]
		if len(cfg.Surfaces) == 0 {
			errExitf("Error: no surfaces to process (define configs[].surfaces)")
		}

		// Resolve field definitions like `chief`: the config's own fields win.
		cfgFlag := cfg.ID
		fields := resolveConfigFieldDefs(input, &cfgFlag)
		if len(fields) == 0 {
			errExitf("Error: 'fields' or 'field_angles' is required")
		}

		// Diameter sizing envelopes every declared/evaluated wavelength.
		sizingWavelengths := []float64{wlEff}
		seenWL := map[float64]bool{wlEff: true}
		addWL := func(wl float64) {
			if wl > 0 && !seenWL[wl] {
				seenWL[wl] = true
				sizingWavelengths = append(sizingWavelengths, wl)
			}
		}
		for _, w := range cfg.Wavelengths {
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

		pupil := prepareConfigPupil(&input, cfg, fields, wlEff, gc)
		res := vignette.Run(cfg.Surfaces, vignette.Options{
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

		for _, w := range res.Warnings {
			fmt.Fprintf(os.Stderr, "rayweave[vignette]: warning: config %q: %s\n", cfg.ID, w)
		}
		warnFieldSkips(cfg.ID, res.FieldSolutions)

		for _, s := range res.Surfaces {
			if s.ComputedDiameter > unionDiam[s.ID] {
				unionDiam[s.ID] = s.ComputedDiameter
			}
			if s.MinGlassPath > unionMinGlass[s.ID] {
				unionMinGlass[s.ID] = s.MinGlassPath
			}
		}
		if res.StopSurface > 0 {
			stopSurface = res.StopSurface
		}
		if res.MinGlassPath > 0 {
			minGlassPathReported = res.MinGlassPath
		}
		lastIterations = res.Iterations

		// Each config keeps its own marginal rays and chief rays, so a
		// multi-config plot draws each panel from its own position (the
		// convention chief --all-configs uses; trace then writes per-config
		// results). The top-level sections below carry the first config's rays.
		cfgChiefRays := make([]types.ChiefRayResult, 0, len(res.ChiefRays))
		for _, r := range res.ChiefRays {
			cr := types.ChiefRayResult{
				FieldAngle:          r.FieldAngle,
				ChiefRay:            r.ChiefRay,
				ImageHeight:         r.ImageHeight,
				EntrancePupil:       r.EntrancePupil,
				ExitPupil:           r.ExitPupil,
				SpotStats:           r.SpotStats,
				PupilProbe:          r.ProbeOK,
				PupilProbeZ:         r.ProbeZ,
				EffectiveVignetting: r.EffectiveVignetting,
			}
			if input.Chief.DumpMap && len(r.GridPoints) > 0 {
				cr.GridPoints = r.GridPoints
			}
			cfgChiefRays = append(cfgChiefRays, cr)
		}
		cfgRays := make([]types.Ray, 0, 2*len(res.Fields))
		for _, f := range res.Fields {
			if f.MarginalUpper != nil {
				cfgRays = append(cfgRays, *f.MarginalUpper)
			}
			if f.MarginalLower != nil {
				cfgRays = append(cfgRays, *f.MarginalLower)
			}
			vf := f.VignettingField
			if len(targetIdx) > 1 {
				vf.Config = cfg.ID
			}
			allFields = append(allFields, vf)
		}
		cfg.ChiefRays = cfgChiefRays
		cfg.Rays = &types.RayInput{Polarization: pol, Rays: cfgRays}
	}

	// Write the union diameters back to every target config.
	for _, ci := range targetIdx {
		cfg := &input.Configs[ci]
		for i := range cfg.Surfaces {
			if d, ok := unionDiam[cfg.Surfaces[i].ID]; ok && d > 0 {
				// Only fit-managed surfaces take the computed diameter; fixed
				// surfaces keep their diameter (the report is capped in Run).
				if cfg.Surfaces[i].Diameter <= 0 {
					cfg.Surfaces[i].ComputedDiameter = d
				} else {
					cfg.Surfaces[i].ComputedDiameter = math.Min(d, cfg.Surfaces[i].Diameter)
				}
			}
			if mg, ok := unionMinGlass[cfg.Surfaces[i].ID]; ok && mg > 0 && cfg.Surfaces[i].MinGlassPath <= 0 {
				cfg.Surfaces[i].MinGlassPath = mg
			}
		}
		if opts.Bool("freeze") {
			freezeComputedApertures(cfg.Surfaces)
		}
	}

	vr := &types.VignettingResult{
		Iterations:   lastIterations,
		MinGlassPath: minGlassPathReported,
		StopSurface:  stopSurface,
		Fields:       allFields,
	}
	// Report fit-managed surfaces whose effective clear aperture changed.
	// Diameters were unioned across configs, so report once from the first.
	{
		ci := targetIdx[0]
		for _, s := range input.Configs[ci].Surfaces {
			before := beforeByID[s.ID]
			after := s.ComputedDiameter
			if s.Diameter <= 0 && after > 0 && math.Abs(after-before) > 1e-9 {
				vr.Diameters = append(vr.Diameters, types.DiameterState{SurfaceID: s.ID, Before: before, After: after})
			}
		}
	}

	// Top-level rays keep their single-config meaning: the selected config, or
	// the first one. The per-config copies above are what a multi-config plot
	// and trace read.
	first := &input.Configs[targetIdx[0]]
	input.Rays = first.Rays

	output := types.Output{
		Input:      input,
		ChiefRays:  first.ChiefRays,
		Vignetting: vr,
	}
	withOutputMetadata(&output.Input, "vignette", subcmdArgs())

	writeYAML(&output)
}
