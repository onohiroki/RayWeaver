package main

import (
	"flag"
	"fmt"
	"math"
	"os"
	"strings"

	"github.com/onohiroki/rayweaver/internal/chief"
	"github.com/onohiroki/rayweaver/internal/clispec"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/stop"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

// stopAction selects which direction `rayweave stop` converts.
type stopAction string

const (
	stopInsert stopAction = "insert"
	stopRemove stopAction = "remove"
)

// runStop converts between the stated entrance-pupil plane and a physical stop.
// insert materializes the plane as a real surface; remove deletes that surface,
// restores the plane and repairs every setting that named it.
func runStop(data []byte, action stopAction, argv []string) {
	switch action {
	case stopInsert:
		runStopInsert(data, argv)
	case stopRemove:
		runStopRemove(data, argv)
	default:
		errExitf("Error: stop needs an action: insert | remove. Run 'rayweave help stop'.")
	}
}

// runStopInsert materializes the declared entrance pupil as a real plane stop.
//
// The entrance pupil is an entrance-pupil specification (a plane in object space
// and a diameter), not a stop plane: the surfaces in front of a physical stop
// image it, so a stop placed at the pupil plane with the pupil diameter would
// change the delivered beam. The stop package solves for the plane whose
// paraxial image is the requested pupil and scales the clear diameter by the
// front-group magnification; this command applies that edit, removes the
// declared pupil it replaces, and reports the entrance pupil each config
// actually delivers.
func runStopInsert(data []byte, argv []string) {
	fs := flag.NewFlagSet("stop insert", flag.ExitOnError)
	opts := clispec.Bind(clispec.Stop, fs)
	if err := opts.Parse(argv); err != nil {
		errExitf("Error: %v", err)
	}

	output := parseYAML[types.Output](data)
	input := &output.Input
	if input.Chief == nil {
		errExitf("Error: 'chief' section is required")
	}
	// Principle 3: echo the flag-won settings into the output document.
	opts.WriteBack(input)

	if input.Chief.Pupil != nil && input.Chief.Pupil.Mode == types.PupilModeApertureStop {
		errExitf("Error: chief.pupil is already an aperture_stop (surface %d); run 'rayweave stop remove' to convert back", input.Chief.Pupil.StopSurface)
	}
	if len(input.Configs) == 0 {
		errExitf("Error: no configs to process (define configs[].surfaces)")
	}

	ref := 0
	if s := opts.String("config"); s != "" {
		idx, msg := resolveConfig(input.Configs, s)
		if idx < 0 {
			errExitf("Error: %s", msg)
		}
		ref = idx
	}

	anchor := "rear"
	if input.StopInsert != nil && strings.TrimSpace(input.StopInsert.Anchor) != "" {
		anchor = input.StopInsert.Anchor
	}
	anchor = strings.ToLower(strings.TrimSpace(anchor))
	id := 0
	if input.StopInsert != nil {
		id = input.StopInsert.ID
	}

	wavelength := types.DefaultWavelength
	if input.Chief.ReferenceWavelength > 0 {
		wavelength = input.Chief.ReferenceWavelength
	}

	gc, _ := openGlass(input, opts.String("glass-dir"), opts.Strings("glass-file")...)

	// Resolve the reference config's entrance pupil: the declared
	// entrance_pupil_position, or the preparation pass when chief.pupil is
	// absent. This also gives the diameter when no aperture was stated.
	refCfg := &input.Configs[ref]
	refPupil, ok := preparePupilFor(input, refCfg, configPupilFields(input, refCfg), wavelength, gc)
	if !ok || refPupil.Diameter <= 0 {
		errExitf("Error: cannot resolve the entrance pupil to materialize (declare chief.pupil / chief.aperture, or give the beam a fixed aperture)")
	}

	// Per-config brightness: a zoom position may state its own F-number or
	// diameter; a config without one keeps the reference pupil.
	epds := make([]float64, len(input.Configs))
	for i := range input.Configs {
		if a := input.Configs[i].EffectiveAperture(input.Chief); a != nil {
			epd, err := chief.ApertureDiameter(a, input.Configs[i].Surfaces, wavelength, gc)
			if err != nil {
				errExitf("Error: config %q: %v", input.Configs[i].ID, err)
			}
			epds[i] = epd
		} else {
			epds[i] = refPupil.Diameter
		}
	}

	ids := make([]string, len(input.Configs))
	surfaces := make([][]types.Surface, len(input.Configs))
	for i := range input.Configs {
		ids[i] = input.Configs[i].ID
		surfaces[i] = input.Configs[i].Surfaces
	}

	newSurfaces, report, err := stop.Materialize(stop.Request{
		ConfigIDs:  ids,
		Surfaces:   surfaces,
		Reference:  ref,
		EPZ:        refPupil.AxialPosition,
		EPD:        refPupil.Diameter,
		EPDs:       epds,
		Anchor:     stop.Anchor(anchor),
		ID:         id,
		Wavelength: wavelength,
		Glass:      gc,
	})
	if err != nil {
		errExitf("Error: %v", err)
	}

	res := &types.StopInsertResult{
		EntrancePupil: types.StopPupil{
			Mode:          refPupil.Mode,
			AxialPosition: refPupil.AxialPosition,
			Diameter:      refPupil.Diameter,
		},
		Anchor:          string(report.Anchor),
		ReferenceConfig: report.ReferenceConfig,
		FrameShiftMM:    report.FrameShiftMM,
		DryRun:          opts.Bool("dry-run"),
		Warnings:        append([]string{}, report.Warnings...),
	}
	for _, cr := range report.Configs {
		res.Configs = append(res.Configs, types.StopInsertConfigResult{
			ConfigID:              cr.ConfigID,
			Reference:             cr.Reference,
			StopSurface:           cr.StopSurface,
			StopZ:                 cr.StopZ,
			StopDiameter:          cr.StopDiameter,
			Magnification:         cr.Magnification,
			EntrancePupilZ:        cr.EntrancePupilZ,
			EntrancePupilDiameter: cr.EntrancePupilDiameter,
			EPZErrorMM:            cr.EPZErrorMM,
			EPDErrorMM:            cr.EPDErrorMM,
			PreviousSurface:       cr.PreviousSurface,
			NextSurface:           cr.NextSurface,
			GapFrontMM:            cr.GapFrontMM,
			GapRearMM:             cr.GapRearMM,
		})
	}

	if !opts.Bool("dry-run") {
		for i := range input.Configs {
			input.Configs[i].Surfaces = newSurfaces[i]
		}
		if report.FrameShiftMM != 0 {
			shiftStopFrame(input, report.FrameShiftMM)
		}
		// The entrance pupil is now the stop's image: keep chief.aperture (the
		// brightness specification) so a later run re-solves the realised iris
		// from it, and switch the position to the inserted surface. One physical
		// stop replaces every per-config position declaration.
		input.Chief.Pupil = &types.PupilConfig{
			Mode:        types.PupilModeApertureStop,
			StopSurface: report.StopID,
		}
		clearConfigPupils(input)
		if removed := dropEntrancePupilVariables(input.Optimization); len(removed) > 0 {
			res.Warnings = append(res.Warnings, fmt.Sprintf(
				"removed %d optimisation variable(s) targeting the entrance pupil: %s",
				len(removed), strings.Join(removed, ", ")))
		}
		if warns := spliceStopIntoPaths(input, report.StopID, input.Configs[ref].Surfaces); len(warns) > 0 {
			res.Warnings = append(res.Warnings, warns...)
		}
		// The converted system has a new surface and different ray paths:
		// stored rays/results describe the pre-conversion geometry, so they are
		// stripped like `clean` does.
		removeComputedResults(&output)
	}

	if !opts.Bool("no-verify") {
		before := append([]types.Surface{}, surfaces[ref]...)
		after := append([]types.Surface{}, newSurfaces[ref]...)
		verify, warn := comparePupilSystems(input, ref,
			pupilPass{surfaces: before, pupil: &refPupil, passThrough: input.Chief.PassThrough},
			pupilPass{surfaces: after, stopID: report.StopID, passThrough: input.Chief.PassThrough},
			wavelength, gc)
		if warn != "" {
			res.Warnings = append(res.Warnings, warn)
		}
		res.Verification = verify
	}

	if !opts.Bool("dry-run") {
		work := append([]types.Surface{}, input.Configs[ref].Surfaces...)
		surface.Precompute(work)
		for _, s := range work {
			if s.ID == report.StopID {
				output.Stop = &types.StopInfo{SurfaceID: s.ID, PhysicalZ: s.PhysicalZ, Diameter: s.Diameter}
				break
			}
		}
	}

	output.StopInsertResult = res
	withOutputMetadata(&output.Input, "stop insert", subcmdArgs())
	writeYAML(&output)

	fmt.Fprintf(os.Stderr, "=== Stop materialized ===\n")
	fmt.Fprintf(os.Stderr, "  entrance pupil: Z=%.4f mm, diameter=%.4f mm\n", refPupil.AxialPosition, refPupil.Diameter)
	if report.FrameShiftMM != 0 {
		fmt.Fprintf(os.Stderr, "  frame shift:  +%.4f mm (the stop is the new first surface)\n", report.FrameShiftMM)
	}
	for _, cr := range report.Configs {
		fmt.Fprintf(os.Stderr, "  config %s: surface %d at Z=%.4f mm, diameter %.4f mm, magnification %.5f -> EP Z=%.4f mm / EPD %.4f mm\n",
			cr.ConfigID, cr.StopSurface, cr.StopZ, cr.StopDiameter, cr.Magnification, cr.EntrancePupilZ, cr.EntrancePupilDiameter)
	}
	if v := res.Verification; v != nil && len(v.Fields) > 0 {
		fmt.Fprintf(os.Stderr, "  verification: max spot-RMS delta %.4f mm (%.2f%%)\n", v.MaxRMSDeltaMM, 100*v.MaxRMSDeltaRel)
	}
	for _, w := range res.Warnings {
		errOut("Warning: %s", w)
	}
}

// runStopRemove deletes the physical stop surface, restores a stated
// entrance-pupil plane and repairs every setting that named the surface.
//
// The declared plane is the stop's paraxial image measured before the removal:
// that is exactly the pupil the physical stop delivered, so the beam, the
// F-number and the per-field vignetting definitions are unchanged. Deleting the
// surface is what distinguishes this command from `chief --epz`, which only
// rewrites the declaration and leaves the stop in the beam.
func runStopRemove(data []byte, argv []string) {
	fs := flag.NewFlagSet("stop remove", flag.ExitOnError)
	opts := clispec.Bind(clispec.Stop, fs)
	if err := opts.Parse(argv); err != nil {
		errExitf("Error: %v", err)
	}
	if opts.Given("anchor") || opts.Given("id") {
		errExitf("Error: --anchor and --id only apply to 'stop insert'")
	}

	output := parseYAML[types.Output](data)
	input := &output.Input
	if input.Chief == nil {
		errExitf("Error: 'chief' section is required")
	}
	// Principle 3: echo the flag-won settings into the output document.
	opts.WriteBack(input)

	if len(input.Configs) == 0 {
		errExitf("Error: no configs to process (define configs[].surfaces)")
	}

	ref := 0
	if s := opts.String("config"); s != "" {
		idx, msg := resolveConfig(input.Configs, s)
		if idx < 0 {
			errExitf("Error: %s", msg)
		}
		ref = idx
	}

	// One physical stop is document-wide: every config must resolve to the same
	// declared aperture_stop surface (insert writes exactly that).
	stopID := 0
	for i := range input.Configs {
		p := input.Configs[i].EffectivePupil(input.Chief)
		if p == nil || p.Mode != types.PupilModeApertureStop || p.StopSurface <= 0 {
			errExitf("Error: config %q does not declare an aperture_stop; nothing to remove (use 'rayweave stop insert' to materialize one)", input.Configs[i].ID)
		}
		if stopID == 0 {
			stopID = p.StopSurface
		} else if p.StopSurface != stopID {
			errExitf("Error: config %q declares stop_surface %d but the first config declares %d; remove needs one physical stop everywhere",
				input.Configs[i].ID, p.StopSurface, stopID)
		}
	}
	if input.Chief.ReferenceSurface == stopID {
		errExitf("Error: surface %d is chief.reference_surface; it cannot be removed", stopID)
	}

	wavelength := types.DefaultWavelength
	if input.Chief.ReferenceWavelength > 0 {
		wavelength = input.Chief.ReferenceWavelength
	}
	gc, _ := openGlass(input, opts.String("glass-dir"), opts.Strings("glass-file")...)

	// Resolve the pupil each inserted stop actually delivers: the declared
	// plane and diameter are that image, so the beam survives the removal.
	epz := make([]float64, len(input.Configs))
	epd := make([]float64, len(input.Configs))
	for i := range input.Configs {
		p, ok := preparePupilFor(input, &input.Configs[i], configPupilFields(input, &input.Configs[i]), wavelength, gc)
		if !ok || p.Mode != types.PupilModeApertureStop || p.StopSurface != stopID || p.Diameter <= 0 {
			errExitf("Error: cannot resolve the entrance pupil of config %q (surface %d)", input.Configs[i].ID, stopID)
		}
		epz[i] = p.AxialPosition
		epd[i] = p.Diameter
	}

	ids := make([]string, len(input.Configs))
	surfaces := make([][]types.Surface, len(input.Configs))
	for i := range input.Configs {
		ids[i] = input.Configs[i].ID
		surfaces[i] = input.Configs[i].Surfaces
	}

	newSurfaces, report, err := stop.Remove(stop.RemoveRequest{
		ConfigIDs:   ids,
		Surfaces:    surfaces,
		Reference:   ref,
		StopSurface: stopID,
		EPZ:         epz,
		EPD:         epd,
		Wavelength:  wavelength,
		Glass:       gc,
	})
	if err != nil {
		errExitf("Error: %v", err)
	}

	declared := types.ResolvedPupil{
		Mode:          types.PupilModeEntrancePupilPosition,
		AxialPosition: report.Configs[ref].EntrancePupilZ,
		Diameter:      report.Configs[ref].EntrancePupilDiameter,
	}
	res := &types.StopRemoveResult{
		EntrancePupil: types.StopPupil{
			Mode:          declared.Mode,
			AxialPosition: declared.AxialPosition,
			Diameter:      declared.Diameter,
		},
		ReferenceConfig: report.ReferenceConfig,
		FrameShiftMM:    -report.FrameShiftMM,
		DryRun:          opts.Bool("dry-run"),
		Warnings:        append([]string{}, report.Warnings...),
	}
	for _, cr := range report.Configs {
		res.Configs = append(res.Configs, types.StopRemoveConfigResult{
			ConfigID:              cr.ConfigID,
			Reference:             cr.Reference,
			RemovedSurface:        cr.RemovedSurface,
			RemovedZ:              cr.RemovedZ,
			RemovedDiameter:       cr.RemovedDiameter,
			PreviousSurface:       cr.PreviousSurface,
			NextSurface:           cr.NextSurface,
			MergedThickness:       cr.MergedThickness,
			EntrancePupilZ:        cr.EntrancePupilZ,
			EntrancePupilDiameter: cr.EntrancePupilDiameter,
			Magnification:         cr.Magnification,
		})
	}

	// Verification compares the physical stop with the declared plane while the
	// document is still in its pre-removal shape (the pass-through constraint
	// and fields are the ones the current beams were aimed with).
	if !opts.Bool("no-verify") {
		before := append([]types.Surface{}, surfaces[ref]...)
		after := append([]types.Surface{}, newSurfaces[ref]...)
		if v, warn := comparePupilSystems(input, ref,
			pupilPass{surfaces: before, stopID: stopID, passThrough: input.Chief.PassThrough},
			pupilPass{surfaces: after, pupil: &declared},
			wavelength, gc); v != nil || warn != "" {
			if warn != "" {
				res.Warnings = append(res.Warnings, warn)
			}
			res.Verification = v
		}
	}

	if !opts.Bool("dry-run") {
		for i := range input.Configs {
			input.Configs[i].Surfaces = newSurfaces[i]
		}
		if report.FrameShiftMM != 0 {
			shiftStopFrame(input, -report.FrameShiftMM)
		}

		// The stop is gone: the declared position is its paraxial image. Keep
		// chief.aperture (the brightness specification) as the stop insert left
		// it; state the diameter only when the document did not.
		refZ := report.Configs[ref].EntrancePupilZ
		refD := report.Configs[ref].EntrancePupilDiameter
		input.Chief.Pupil = &types.PupilConfig{
			Mode:          types.PupilModeEntrancePupilPosition,
			AxialPosition: &refZ,
		}
		if input.Chief.Aperture == nil {
			input.Chief.Aperture = &types.ApertureConfig{EntrancePupilDiameter: refD}
		}
		for i := range input.Configs {
			c := &input.Configs[i]
			cz := report.Configs[i].EntrancePupilZ
			if i != ref && math.Abs(cz-refZ) > 1e-9 {
				z := cz
				c.Pupil = &types.PupilConfig{Mode: types.PupilModeEntrancePupilPosition, AxialPosition: &z}
			} else {
				c.Pupil = nil
			}
			if c.Aperture == nil && math.Abs(report.Configs[i].EntrancePupilDiameter-refD) > 1e-9 {
				c.Aperture = &types.ApertureConfig{EntrancePupilDiameter: report.Configs[i].EntrancePupilDiameter}
			}
		}

		// Every setting that named the removed surface is repointed or dropped;
		// explicit ray paths lose the ID. The command reports each change.
		repairWarnings, repairErr := repairSurfaceReferences(input, stopID)
		if repairErr != nil {
			errExitf("Error: %v", repairErr)
		}
		res.Warnings = append(res.Warnings, repairWarnings...)
		if warns := spliceStopOutOfPaths(input, stopID); len(warns) > 0 {
			res.Warnings = append(res.Warnings, warns...)
		}

		// The stop section and every computed result describe the pre-removal
		// geometry (a surface and the ray paths changed).
		output.Stop = nil
		removeComputedResults(&output)
	}

	output.StopRemoveResult = res
	withOutputMetadata(&output.Input, "stop remove", subcmdArgs())
	writeYAML(&output)

	fmt.Fprintf(os.Stderr, "=== Stop removed ===\n")
	fmt.Fprintf(os.Stderr, "  entrance pupil: Z=%.4f mm, diameter=%.4f mm\n", declared.AxialPosition, declared.Diameter)
	if report.FrameShiftMM != 0 {
		fmt.Fprintf(os.Stderr, "  frame shift:  -%.4f mm (the old first surface is the frame origin again)\n", report.FrameShiftMM)
	}
	for _, cr := range report.Configs {
		fmt.Fprintf(os.Stderr, "  config %s: removed surface %d at Z=%.4f mm, diameter %.4f mm -> EP Z=%.4f mm / EPD %.4f mm\n",
			cr.ConfigID, cr.RemovedSurface, cr.RemovedZ, cr.RemovedDiameter, cr.EntrancePupilZ, cr.EntrancePupilDiameter)
	}
	if v := res.Verification; v != nil && len(v.Fields) > 0 {
		fmt.Fprintf(os.Stderr, "  verification: max spot-RMS delta %.4f mm (%.2f%%)\n", v.MaxRMSDeltaMM, 100*v.MaxRMSDeltaRel)
	}
	for _, w := range res.Warnings {
		errOut("Warning: %s", w)
	}
}

// spliceStopOutOfPaths removes the deleted stop from every explicitly declared
// ray path. A forward path that visited the stop keeps its order; nothing else
// shifts because paths list surface IDs.
func spliceStopOutOfPaths(input *types.Input, stopID int) []string {
	var warnings []string
	changed := 0
	drop := func(label string, path []int) []int {
		if len(path) == 0 {
			return path
		}
		out := path[:0]
		removed := false
		for _, id := range path {
			if id == stopID {
				removed = true
				continue
			}
			out = append(out, id)
		}
		if removed {
			changed++
		}
		return out
	}
	if input.Chief != nil {
		for i := range input.Chief.Fields {
			input.Chief.Fields[i].Path = drop(fmt.Sprintf("chief field %d", i), input.Chief.Fields[i].Path)
		}
	}
	if input.Rays != nil {
		for i := range input.Rays.Rays {
			input.Rays.Rays[i].Path = drop(fmt.Sprintf("ray %q", input.Rays.Rays[i].ID), input.Rays.Rays[i].Path)
		}
	}
	for ci := range input.Configs {
		if rays := input.Configs[ci].Rays; rays != nil {
			for i := range rays.Rays {
				rays.Rays[i].Path = drop(fmt.Sprintf("config %s ray %q", input.Configs[ci].ID, rays.Rays[i].ID), rays.Rays[i].Path)
			}
		}
	}
	if input.TraceSingle != nil {
		input.TraceSingle.Path = drop("trace_single", input.TraceSingle.Path)
	}
	if changed > 0 {
		warnings = append(warnings, fmt.Sprintf("removed the deleted stop %d from %d explicit ray path(s)", stopID, changed))
	}
	return warnings
}

// repairSurfaceReferences retargets or drops every setting that named the
// removed surface. Surface references are IDs, so the surviving surfaces keep
// theirs and nothing silently points at the wrong surface: a reference to the
// deleted ID is either removed (with a warning) or, for a reference surface
// that must exist, an error.
func repairSurfaceReferences(input *types.Input, removed int) ([]string, error) {
	var warns []string
	add := func(format string, args ...any) {
		warns = append(warns, fmt.Sprintf(format, args...))
	}

	if ch := input.Chief; ch != nil {
		if ch.PassThrough != nil && ch.PassThrough.Surface == removed {
			ch.PassThrough = nil
			add("removed chief.pass_through (it targeted the removed surface %d)", removed)
		}
	}
	if input.PSF != nil && input.PSF.ReferenceSurface == removed {
		return warns, fmt.Errorf("psf.reference_surface is the removed surface %d; point it at the image plane", removed)
	}
	if input.Wavefront != nil && input.Wavefront.ReferenceSurface == removed {
		return warns, fmt.Errorf("wavefront.reference_surface is the removed surface %d; point it at the image plane", removed)
	}
	if f := input.Focus; f != nil {
		for _, rs := range []struct {
			name  string
			value int
		}{
			{"focus.mtf.reference_surface", focusMTFRef(f)},
			{"focus.psf.reference_surface", focusPSFRef(f)},
			{"focus.spot.reference_surface", focusSpotRef(f)},
		} {
			if rs.value == removed {
				return warns, fmt.Errorf("%s is the removed surface %d; point it at the image plane", rs.name, removed)
			}
		}
	}
	if c := input.Cam; c != nil {
		if c.ImagePlane == removed {
			return warns, fmt.Errorf("cam.image_plane is the removed surface %d; the image plane cannot be the stop", removed)
		}
		if ids, dropped := dropSurfaceID(c.Surfaces, removed); dropped > 0 {
			c.Surfaces = ids
			add("removed cam.surfaces entry for the removed surface %d", removed)
		}
	}
	if a := input.Asphere; a != nil {
		if ids, dropped := dropSurfaceID(a.CandidateSurfaces, removed); dropped > 0 {
			a.CandidateSurfaces = ids
			add("removed asphere_candidate.candidate_surfaces entry for the removed surface %d", removed)
		}
	}

	if opt := input.Optimization; opt != nil {
		removedVars := map[string]bool{}
		kept := opt.Variables[:0]
		for _, v := range opt.Variables {
			if v.Target.ID == removed {
				add("removed optimisation variable %q (target surface %d)", v.Name, removed)
				removedVars[v.Name] = true
				continue
			}
			kept = append(kept, v)
		}
		opt.Variables = kept

		keptLocal := opt.LocalVariables[:0]
		for _, v := range opt.LocalVariables {
			if v.Target.ID == removed {
				add("removed local variable %q (target surface %d)", v.Name, removed)
				removedVars[v.Name] = true
				continue
			}
			keptLocal = append(keptLocal, v)
		}
		opt.LocalVariables = keptLocal

		keptShared := opt.SharedVariables[:0]
		for _, sv := range opt.SharedVariables {
			bindings := sv.Bindings[:0]
			for _, b := range sv.Bindings {
				if b.ID == removed {
					add("removed shared variable %q binding (surface %d)", sv.Name, removed)
					continue
				}
				bindings = append(bindings, b)
			}
			sv.Bindings = bindings
			if len(sv.Bindings) == 0 {
				add("removed shared variable %q (no bindings left)", sv.Name)
				removedVars[sv.Name] = true
				continue
			}
			keptShared = append(keptShared, sv)
		}
		opt.SharedVariables = keptShared

		for {
			changed := false
			keptLinks := opt.VariableLinks[:0]
			for _, lk := range opt.VariableLinks {
				switch {
				case lk.Target.ID == removed:
					add("removed variable link %q (target surface %d)", lk.Name, removed)
					removedVars[lk.Name] = true
					changed = true
				case removedVars[lk.Source]:
					add("removed variable link %q (its source %q was removed)", lk.Name, lk.Source)
					removedVars[lk.Name] = true
					changed = true
				default:
					keptLinks = append(keptLinks, lk)
					continue
				}
			}
			opt.VariableLinks = keptLinks
			if !changed {
				break
			}
		}

		keptCons := opt.Constraints[:0]
		for _, c := range opt.Constraints {
			if c.Surface == removed || c.BackSurface == removed {
				add("removed optimisation constraint %q (surface %d)", c.ID, removed)
				continue
			}
			keptCons = append(keptCons, c)
		}
		opt.Constraints = keptCons

		if opt.PowerSolve != nil {
			if ids, dropped := dropSurfaceID(opt.PowerSolve.Surfaces, removed); dropped > 0 {
				opt.PowerSolve.Surfaces = ids
				add("removed power_solve.surfaces entry for the removed surface %d", removed)
			}
		}
		if opt.BackFocusSolve != nil {
			if opt.BackFocusSolve.ReferenceSurface == removed {
				return warns, fmt.Errorf("optimization.back_focus_solve.reference_surface is the removed surface %d; point it at the image plane", removed)
			}
			if opt.BackFocusSolve.Surface == removed {
				opt.BackFocusSolve.Surface = 0
				add("reset optimization.back_focus_solve.surface to 0 (auto): surface %d was removed", removed)
			}
		}
		if ms := opt.MeritSchedule; ms != nil {
			if ids, dropped := dropSurfaceID(ms.GlassSurfaces, removed); dropped > 0 {
				ms.GlassSurfaces = ids
				add("removed optimization.merit_schedule.glass_surfaces entry for the removed surface %d", removed)
			}
		}
	}

	for ci := range input.Configs {
		cfg := &input.Configs[ci]
		keptCons := cfg.Constraints[:0]
		for _, c := range cfg.Constraints {
			if c.Surface == removed || c.BackSurface == removed {
				add("removed config %s constraint %q (surface %d)", cfg.ID, c.ID, removed)
				continue
			}
			keptCons = append(keptCons, c)
		}
		cfg.Constraints = keptCons
		if cfg.Merit != nil {
			cfg.Merit.Terms = dropTermSurfaceSet(cfg.Merit.Terms, removed, cfg.ID, "merit", add)
		}
		for mi := range cfg.MeritModes {
			cfg.MeritModes[mi].Terms = dropTermSurfaceSet(cfg.MeritModes[mi].Terms, removed, cfg.ID, "merit_modes["+cfg.MeritModes[mi].Name+"]", add)
		}
		for ri := range cfg.RayPaths {
			rp := &cfg.RayPaths[ri]
			if rp.ObjectSurface == removed || rp.ImageSurface == removed {
				return warns, fmt.Errorf("config %s ray_paths[%d] names the removed surface %d as object/image", cfg.ID, ri, removed)
			}
			if rp.StopSurface == removed {
				rp.StopSurface = 0
				add("config %s: cleared ray_paths[%d].stop_surface (surface %d was removed)", cfg.ID, ri, removed)
			}
		}
	}
	return warns, nil
}

// dropSurfaceID filters one surface ID out of a list.
func dropSurfaceID(ids []int, removed int) ([]int, int) {
	out := ids[:0]
	dropped := 0
	for _, id := range ids {
		if id == removed {
			dropped++
			continue
		}
		out = append(out, id)
	}
	return out, dropped
}

// dropTermSurfaceSet removes the deleted surface from every merit term's
// surface_set (the per-side terms of an element list).
func dropTermSurfaceSet(terms []types.MeritTerm, removed int, cfgID, label string, add func(string, ...any)) []types.MeritTerm {
	for ti := range terms {
		n := 0
		out := terms[ti].SurfaceSet[:0]
		for _, id := range terms[ti].SurfaceSet {
			if id == removed {
				n++
				continue
			}
			out = append(out, id)
		}
		if n > 0 {
			terms[ti].SurfaceSet = out
			add("config %s: removed %s term %q surface_set entry for the removed surface %d", cfgID, label, terms[ti].Kind, removed)
		}
	}
	return terms
}

// focusMTFRef / focusPSFRef / focusSpotRef read the optional focus reference
// surfaces without pulling the section apart at every call site.
func focusMTFRef(f *types.FocusConfig) int {
	if f.MTF == nil {
		return 0
	}
	return f.MTF.ReferenceSurface
}

func focusPSFRef(f *types.FocusConfig) int {
	if f.PSF == nil {
		return 0
	}
	return f.PSF.ReferenceSurface
}

func focusSpotRef(f *types.FocusConfig) int {
	if f.Spot == nil {
		return 0
	}
	return f.Spot.ReferenceSurface
}

// spliceStopIntoPaths adds the new stop to every explicitly declared forward
// ray path, so a document that spells out its surfaces keeps visiting the
// aperture. Non-monotonic (ghost) paths are left alone and reported: where the
// stop belongs in a path that deliberately revisits surfaces is ambiguous.
func spliceStopIntoPaths(input *types.Input, stopID int, surfaces []types.Surface) []string {
	var warnings []string
	spliced := 0
	splice := func(label string, path []int) []int {
		if len(path) == 0 {
			return path
		}
		out, changed, ok := splicePath(path, surfaces, stopID)
		if !ok {
			warnings = append(warnings, fmt.Sprintf(
				"%s path is not a forward traversal; the inserted stop %d is not in it", label, stopID))
			return path
		}
		if changed {
			spliced++
		}
		return out
	}
	if input.Chief != nil {
		for i := range input.Chief.Fields {
			input.Chief.Fields[i].Path = splice(fmt.Sprintf("chief field %d", i), input.Chief.Fields[i].Path)
		}
	}
	if input.Rays != nil {
		for i := range input.Rays.Rays {
			input.Rays.Rays[i].Path = splice(fmt.Sprintf("ray %q", input.Rays.Rays[i].ID), input.Rays.Rays[i].Path)
		}
	}
	for ci := range input.Configs {
		if rays := input.Configs[ci].Rays; rays != nil {
			for i := range rays.Rays {
				rays.Rays[i].Path = splice(fmt.Sprintf("config %s ray %q", input.Configs[ci].ID, rays.Rays[i].ID), rays.Rays[i].Path)
			}
		}
	}
	if input.TraceSingle != nil {
		input.TraceSingle.Path = splice("trace_single", input.TraceSingle.Path)
	}
	if spliced > 0 {
		warnings = append(warnings, fmt.Sprintf("added the inserted stop %d to %d explicit ray path(s)", stopID, spliced))
	}
	return warnings
}

// splicePath inserts stopID into a forward path (surface positions strictly
// increasing). spliced reports whether the path changed; ok is false for a
// non-monotonic path, whose traversal order the stop cannot be inferred for.
func splicePath(path []int, surfaces []types.Surface, stopID int) (out []int, spliced bool, ok bool) {
	stopIdx := -1
	for i := range surfaces {
		if surfaces[i].ID == stopID {
			stopIdx = i
			break
		}
	}
	if stopIdx < 0 {
		return path, false, false
	}
	for _, id := range path {
		if id == stopID {
			return path, false, true
		}
	}
	ranks := make([]int, len(path))
	for i, id := range path {
		ranks[i] = -1
		if id == 0 {
			continue
		}
		for si := range surfaces {
			if surfaces[si].ID == id {
				ranks[i] = si
				break
			}
		}
	}
	for i := 1; i < len(ranks); i++ {
		if ranks[i] <= ranks[i-1] {
			return path, false, false
		}
	}
	for i := 1; i < len(ranks); i++ {
		if ranks[i] > stopIdx {
			out = append(out, path[:i]...)
			out = append(out, stopID)
			out = append(out, path[i:]...)
			return out, true, true
		}
	}
	return path, false, true
}

// shiftStopFrame translates every absolute-Z input by dz, so a document whose
// stop became the new first surface keeps the same object distances and ray
// origins. Surface thicknesses are relative and need no change.
func shiftStopFrame(input *types.Input, dz float64) {
	if dz == 0 {
		return
	}
	if input.Chief != nil {
		for i := range input.Chief.Fields {
			shiftObjectZ(&input.Chief.Fields[i].ObjectZ, input.Chief.Fields[i].Height, dz)
		}
		if input.Chief.PassThrough != nil {
			input.Chief.PassThrough.Coordinate.Z += dz
		}
	}
	for ci := range input.Configs {
		for fi := range input.Configs[ci].Fields {
			f := &input.Configs[ci].Fields[fi]
			shiftObjectZ(&f.ObjectZ, f.Height, dz)
		}
		if rays := input.Configs[ci].Rays; rays != nil {
			for ri := range rays.Rays {
				rays.Rays[ri].Initial.Origin.Z += dz
			}
		}
	}
	if input.Rays != nil {
		for ri := range input.Rays.Rays {
			input.Rays.Rays[ri].Initial.Origin.Z += dz
		}
	}
	if ts := input.TraceSingle; ts != nil {
		if len(ts.Origin) >= 3 {
			ts.Origin[2] += dz
		}
		if len(ts.Aim) >= 3 {
			ts.Aim[2] += dz
		}
	}
	if input.Cam != nil && input.Cam.ImagePlaneZ != 0 {
		input.Cam.ImagePlaneZ += dz
	}
}

// shiftObjectZ shifts a field's object plane. A finite-conjugate field with no
// explicit object_z uses the chief pass's implicit -1000 mm plane; materialize
// it so the shifted document keeps the same object distance.
func shiftObjectZ(z *float64, height, dz float64) {
	if math.Abs(height) > 1e-12 && *z == 0 {
		*z = -1000 + dz
		return
	}
	if *z != 0 {
		*z += dz
	}
}

// dropEntrancePupilVariables removes optimisation variables that target the
// entrance pupil (the position is fixed once the stop is physical). Links
// sourced from a removed variable are removed too, so no dangling reference
// survives into a later optimize/escape run.
func dropEntrancePupilVariables(opt *types.OptimizationConfig) []string {
	if opt == nil {
		return nil
	}
	isPupilTarget := func(t types.VariableTarget) bool {
		if t.Type == "entrance_pupil" || t.Type == "pupil_model" {
			return true
		}
		return t.Param == "entrance_pupil_axial_position" || t.Param == "entrance_pupil_diameter" ||
			t.Param == types.PupilVergenceParam ||
			t.Param == "pupil_model_axial_position" || t.Param == "pupil_model_diameter"
	}
	var removed []string
	kept := opt.Variables[:0]
	for _, v := range opt.Variables {
		if isPupilTarget(v.Target) {
			removed = append(removed, v.Name)
			continue
		}
		kept = append(kept, v)
	}
	opt.Variables = kept

	keptLocal := opt.LocalVariables[:0]
	for _, v := range opt.LocalVariables {
		if isPupilTarget(v.Target) {
			removed = append(removed, v.Name)
			continue
		}
		keptLocal = append(keptLocal, v)
	}
	opt.LocalVariables = keptLocal

	gone := make(map[string]bool, len(removed))
	for _, name := range removed {
		gone[name] = true
	}
	for {
		changed := false
		keptLinks := opt.VariableLinks[:0]
		for _, lk := range opt.VariableLinks {
			if isPupilTarget(lk.Target) || gone[lk.Source] {
				removed = append(removed, lk.Name)
				gone[lk.Name] = true
				changed = true
				continue
			}
			keptLinks = append(keptLinks, lk)
		}
		opt.VariableLinks = keptLinks
		if !changed {
			break
		}
	}
	return removed
}

// pupilPass is one side of the stop verification: the surfaces, the pupil the
// grid is launched on, and the physical stop when the pass traces through one.
// A declared-plane pass sets Pupil and leaves StopID zero; a physical-stop pass
// does the opposite.
type pupilPass struct {
	surfaces    []types.Surface
	pupil       *types.ResolvedPupil
	stopID      int
	passThrough *types.PassThroughTarget
}

// comparePupilSystems compares the two sides of a stop conversion: the
// per-field chief-ray spot RMS before and after. A conversion that preserves the
// entrance pupil leaves the rays unchanged, so the RMS delta is a direct check
// of the stop solve and of the reference repair.
func comparePupilSystems(input *types.Input, ref int, before, after pupilPass, wavelength float64, gc *glass.Catalog) (*types.StopInsertVerification, string) {
	fields := fieldDefsFromItems(input.Configs[ref].Fields)
	if len(fields) == 0 {
		fields = chiefFieldDefs(*input)
	}
	if len(fields) == 0 {
		return nil, "verification skipped: the reference config declares no fields"
	}
	if input.Chief == nil || input.Chief.ReferenceSurface <= 0 {
		return nil, "verification skipped: chief.reference_surface is not set"
	}
	refSurface := input.Chief.ReferenceSurface
	numRays := input.Chief.NumRays
	if numRays <= 0 {
		numRays = 256
	}
	grid := input.Chief.GridType
	if grid == "" {
		grid = types.GridPolar
	}
	pol := polarization(*input)
	definition := chiefRayDefinition(*input)

	b := append([]types.Surface{}, before.surfaces...)
	a := append([]types.Surface{}, after.surfaces...)
	surface.Precompute(b)
	surface.Precompute(a)

	beforeRes := chief.DetermineChiefRaysGridMode(
		types.System{Surfaces: b, StopSurface: before.stopID}, fields, refSurface, numRays, gc, pol, wavelength,
		false, grid, before.passThrough, nil, nil, before.pupil, 0, 0, definition)
	afterRes := chief.DetermineChiefRaysGridMode(
		types.System{Surfaces: a, StopSurface: after.stopID}, fields, refSurface, numRays, gc, pol, wavelength,
		false, grid, after.passThrough, nil, nil, after.pupil, 0, 0, definition)
	if err := chief.CheckFieldResolution("stop verify", beforeRes); err != nil {
		return nil, "verification skipped: " + err.Error()
	}
	if err := chief.CheckFieldResolution("stop verify", afterRes); err != nil {
		return nil, "verification skipped: " + err.Error()
	}

	v := &types.StopInsertVerification{}
	for i := range beforeRes {
		if beforeRes[i].SpotStats == nil || afterRes[i].SpotStats == nil {
			continue
		}
		bv := beforeRes[i].SpotStats.RMS_R
		av := afterRes[i].SpotStats.RMS_R
		if math.IsNaN(bv) || math.IsNaN(av) {
			continue
		}
		v.Fields = append(v.Fields, types.StopInsertFieldCheck{Index: i, BeforeMM: bv, AfterMM: av})
		d := math.Abs(av - bv)
		if d > v.MaxRMSDeltaMM {
			v.MaxRMSDeltaMM = d
		}
		if rel := d / math.Max(bv, 1e-12); rel > v.MaxRMSDeltaRel {
			v.MaxRMSDeltaRel = rel
		}
	}
	if len(v.Fields) == 0 {
		return nil, "verification skipped: neither pass produced spot statistics"
	}
	if v.MaxRMSDeltaRel > 0.05 && v.MaxRMSDeltaMM > 0.005 {
		v.Warning = fmt.Sprintf(
			"the converted system's chief spot RMS differs by up to %.4f mm (%.1f%%); check the stop conversion",
			v.MaxRMSDeltaMM, 100*v.MaxRMSDeltaRel)
	}
	return v, ""
}
