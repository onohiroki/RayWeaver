package main

import (
	"flag"
	"fmt"
	"math"
	"os"
	"strings"

	"github.com/onohiroki/rayweaver/internal/cam"
	"github.com/onohiroki/rayweaver/internal/clispec"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

// runCam solves the first-order cam of a multi-config (zoom) system: the
// airspaces after cam.surfaces, one set per config, so that every position
// reaches its target EFL while the paraxial focus lands on an image plane
// pinned to one fixed Z. The solve is paraxial only — no ray tracing, no merit
// — so it is fast and deterministic, and it is meant to run before optimize
// gives the zoom its aberrations.
//
// The solved airspaces are written back into configs[].surfaces[].thickness,
// the same way `scale` writes back the scaled surfaces, and the residuals are
// reported in a cam_result section.
func runCam(data []byte) {
	fs := flag.NewFlagSet("cam", flag.ExitOnError)
	flags := clispec.Bind(clispec.Cam, fs)
	if err := flags.Parse(os.Args[2:]); err != nil {
		errExitf("Error: %v", err)
	}

	input := parseYAML[types.Input](data)
	prepareCamInput(&input)
	// Write back the effective settings the table declares (only the given
	// flags: the reference wavelength, solver iterations and tolerance).
	flags.WriteBack(&input)

	gc, _ := openGlass(&input, flags.String("glass-dir"), flags.Strings("glass-file")...)
	setup := resolveCamSetup(&input, flags, gc)

	input.Cam.ImagePlane = setup.imagePlane
	input.Cam.ImagePlaneZ = setup.imagePlaneZ
	hold := setup.hold
	input.Cam.HoldImagePlane = &hold
	warnCamVariableOverlap(&input)
	warnCamStopMotion(&input, setup, input.Cam.Surfaces)

	opts := cam.Options{
		Surfaces:       input.Cam.Surfaces,
		ImagePlane:     setup.imagePlane,
		ImagePlaneZ:    setup.imagePlaneZ,
		HoldImagePlane: setup.hold,
		StopSurface:    setup.stopSurface,
		Wavelength:     setup.wavelength,
		MaxIterations:  setup.maxIterations,
		Tolerance:      setup.tolerance,
		MotionWeight:   input.Cam.MotionWeight,
		MinAirspace:    setup.minAirspace,
		MaxAirspace:    input.Cam.MaxAirspace,
	}
	if flags.Bool("verbose") {
		opts.Logf = func(format string, args ...any) { errOut(format, args...) }
	}

	solveConfigs := camSolveConfigs(input, setup)

	res, err := cam.Solve(solveConfigs, gc, opts)
	if err != nil {
		errExitf("Error: %v", err)
	}

	applyCamSurfaces(&input, res)
	result := buildCamResult(res, input.Cam.Surfaces, setup.imagePlaneZ, setup.wavelength)

	fmt.Fprintf(os.Stderr, "=== Cam solve: %d position(s) ===\n", len(res.Configs))
	reportCamPositions(res, setup)

	output := types.Output{Input: input, CamResult: result}
	withOutputMetadata(&output.Input, "cam", subcmdArgs())
	writeYAML(&output)
}

// prepareCamInput rejects a document that cannot be a cam solve at all and
// gives a missing cam section somewhere to write the inferred declaration.
func prepareCamInput(input *types.Input) {
	if len(input.Configs) == 0 {
		errExitf("Error: 'configs' is required (one config per zoom position)")
	}
	if input.Cam == nil {
		input.Cam = &types.CamConfig{}
	}
}

// camSetup is the document resolution shared by `cam` and `cam prune`: the
// targets, the positions to solve, the held image plane and the solver
// settings. It mutates the document only for --infer (which writes the concrete
// declaration back); a failed prune leaves the geometry and thicknesses alone.
type camSetup struct {
	targets       map[string]float64
	selection     []int
	wavelength    float64
	imagePlane    int
	imagePlaneZ   float64
	hold          bool
	maxIterations int
	tolerance     float64
	minAirspace   float64
	stopSurface   int
}

// resolveCamSetup applies the CLI/YAML rule to the cam settings and validates
// the document. It is called after WriteBack, so a flag that mirrors a YAML
// field is already the effective value.
func resolveCamSetup(input *types.Input, flags *clispec.Options, gc *glass.Catalog) camSetup {
	if flags.Set("max-iter") && flags.Int("max-iter") <= 0 {
		errExitf("Error: --max-iter must be positive (got %d)", flags.Int("max-iter"))
	}
	if flags.Set("tolerance") && flags.Float("tolerance") <= 0 {
		errExitf("Error: --tolerance must be positive (got %g)", flags.Float("tolerance"))
	}
	if flags.Set("wl") && flags.Float("wl") <= 0 {
		errExitf("Error: --wl must be positive (got %g)", flags.Float("wl"))
	}

	var st camSetup

	// Reference wavelength: --wl wins over chief.reference_wavelength, with the
	// built-in default last; a flag-set value was already written back.
	st.wavelength = effectiveReferenceWavelength(input.Chief)
	if flags.Set("wl") {
		st.wavelength = flags.Float("wl")
	}

	// Which positions: the --config selector, else every active one.
	configFlag := flags.String("config")
	if configFlag != "" {
		idx, err := resolveConfig(input.Configs, configFlag)
		if idx < 0 {
			errExitf("Error: %s", err)
		}
		st.selection = []int{idx}
	} else {
		for i := range input.Configs {
			if input.Configs[i].Active {
				st.selection = append(st.selection, i)
			}
		}
	}
	if len(st.selection) == 0 {
		errExitf("Error: no active config to solve")
	}

	// Resolve the image plane before inference: --infer-airspaces excludes it
	// from the candidate pool.
	st.imagePlane = resolveCamImagePlane(input, st.selection)
	if st.imagePlane <= 0 {
		errExitf("Error: cannot determine the image plane (set cam.image_plane or chief.reference_surface)")
	}

	// Minimum airspace: the flag wins over the YAML field; 0 disables it.
	st.minAirspace = input.Cam.MinAirspace
	explicitMin := flags.Set("min-airspace") || input.Cam.MinAirspace > 0
	if st.minAirspace < 0 {
		errExitf("Error: cam.min_airspace must not be negative (got %g)", st.minAirspace)
	}

	// Inference: --infer wins over cam.infer, and --infer-airspaces (cam prune
	// only) is --infer with the candidate pool replaced by every airspace. An
	// inferred field wins over a declared one, with a warning. The effect is the
	// concrete section, so the flag itself is cleared in the output.
	inferAir := flags.Bool("infer-airspaces")
	infer := input.Cam.Infer
	if flags.Set("infer") {
		infer = flags.Bool("infer")
	}
	if inferAir {
		infer = true
	}
	if infer {
		source := "--infer"
		if inferAir {
			source = "--infer-airspaces"
		}
		inf := inferCamInference(input, st.selection, st.wavelength, gc)
		if inferAir {
			inf.Surfaces = allAirspaces(input.Configs, st.selection, st.imagePlane)
			if len(inf.Surfaces) == 0 {
				errExitf("Error: --infer-airspaces found no air space in the solved configs")
			}
		}

		if len(inf.Surfaces) > 0 {
			if len(input.Cam.Surfaces) > 0 && !sameSurfaceSet(input.Cam.Surfaces, inf.Surfaces) {
				errOut("Warning: %s replaces cam.surfaces %v with the inferred %v", source, input.Cam.Surfaces, inf.Surfaces)
				input.Cam.Surfaces = inf.Surfaces
			} else if len(input.Cam.Surfaces) == 0 {
				input.Cam.Surfaces = inf.Surfaces
			}
		} else if len(input.Cam.Surfaces) > 0 {
			errOut("Warning: --infer found no thickness variables; keeping the declared cam.surfaces %v", input.Cam.Surfaces)
		}

		if len(inf.Targets) > 0 {
			declared := make(map[string]float64, len(input.Cam.Targets))
			for _, t := range input.Cam.Targets {
				declared[t.Config] = t.EFL
			}
			fallback := make(map[string]bool, len(inf.TargetFallback))
			for _, id := range inf.TargetFallback {
				fallback[id] = true
			}
			for _, ci := range st.selection {
				id := input.Configs[ci].ID
				v, ok := inf.Targets[id]
				if !ok {
					continue
				}
				old, declaredOK := declared[id]
				if fallback[id] {
					// The current |EFL| is a guess: never overwrite an explicit target.
					if !declaredOK {
						errOut("Warning: %s used the current |EFL| of config %q (no efl constraint and no declared target)", source, id)
					}
					continue
				}
				if declaredOK && math.Abs(old-v) > 1e-9 {
					errOut("Warning: %s replaces the %q EFL target %g with the inferred %g", source, id, old, v)
				}
			}
			merged := make([]types.CamTarget, 0, len(input.Cam.Targets)+len(st.selection))
			seen := make(map[string]bool, len(input.Cam.Targets))
			for _, t := range input.Cam.Targets {
				if v, ok := inf.Targets[t.Config]; ok && !fallback[t.Config] {
					t.EFL = v
				}
				merged = append(merged, t)
				seen[t.Config] = true
			}
			for _, ci := range st.selection {
				id := input.Configs[ci].ID
				if seen[id] {
					continue
				}
				if v, ok := inf.Targets[id]; ok {
					merged = append(merged, types.CamTarget{Config: id, EFL: v})
					seen[id] = true
				}
			}
			input.Cam.Targets = merged
		}

		if !explicitMin {
			switch {
			case inf.MinUniform:
				st.minAirspace = inf.Min
				input.Cam.MinAirspace = inf.Min
				if flags.Bool("verbose") {
					errOut("inferred cam.min_airspace %.6g mm from the thickness variables", inf.Min)
				}
			case inf.MinWarning != "":
				errOut("Warning: %s", inf.MinWarning)
			}
		}
		input.Cam.Infer = false
	}

	if len(input.Cam.Surfaces) == 0 {
		errExitf("Error: 'cam.surfaces' is required (the surface IDs whose following airspace is a cam variable)%s",
			camSurfacesHint(input, st.selection))
	}

	// Targets: every solved position needs one.
	if len(input.Cam.Targets) == 0 {
		errExitf("Error: 'cam.targets' is required (one {config, efl} per solved position)")
	}
	st.targets = make(map[string]float64, len(input.Cam.Targets))
	for _, t := range input.Cam.Targets {
		if t.Config == "" {
			errExitf("Error: cam.targets[] needs a config id")
		}
		if t.EFL <= 0 {
			errExitf("Error: cam.targets[%s].efl must be positive (got %g)", t.Config, t.EFL)
		}
		if _, dup := st.targets[t.Config]; dup {
			errExitf("Error: cam.targets names %q twice", t.Config)
		}
		st.targets[t.Config] = t.EFL
	}

	var missing []string
	for _, i := range st.selection {
		if _, ok := st.targets[input.Configs[i].ID]; !ok {
			missing = append(missing, input.Configs[i].ID)
		}
	}
	if len(missing) > 0 {
		errExitf("Error: cam.targets is missing an EFL for %s (every solved position needs one)", strings.Join(missing, ", "))
	}

	// The image plane is resolved above (before inference). Its Z defaults to
	// the first solved config's current vertex: with several positions solved,
	// the first one is the reference the others are moved to (one detector).
	refIdx := st.selection[0]
	st.imagePlaneZ = input.Cam.ImagePlaneZ
	if st.imagePlaneZ <= 0 {
		refSurfaces := append([]types.Surface{}, input.Configs[refIdx].Surfaces...)
		surface.Precompute(refSurfaces)
		z, ok := camSurfaceZ(refSurfaces, st.imagePlane)
		if !ok {
			errExitf("Error: image plane %d is not in config %q", st.imagePlane, input.Configs[refIdx].ID)
		}
		st.imagePlaneZ = z
	}

	st.hold = true
	if input.Cam.HoldImagePlane != nil {
		st.hold = *input.Cam.HoldImagePlane
	}

	st.maxIterations = input.Cam.MaxIterations
	if st.maxIterations <= 0 {
		st.maxIterations = 50
	}
	if flags.Set("max-iter") {
		st.maxIterations = flags.Int("max-iter")
	}
	st.tolerance = input.Cam.Tolerance
	if st.tolerance <= 0 {
		st.tolerance = 1e-9
	}
	if flags.Set("tolerance") {
		st.tolerance = flags.Float("tolerance")
	}

	if input.Chief != nil {
		st.stopSurface = preparedStopSurface(input)
	}
	return st
}

// camSolveConfigs builds the solver's per-position inputs.
func camSolveConfigs(input types.Input, setup camSetup) []cam.Config {
	out := make([]cam.Config, 0, len(setup.selection))
	for _, i := range setup.selection {
		out = append(out, cam.Config{
			ID:        input.Configs[i].ID,
			Surfaces:  input.Configs[i].Surfaces,
			TargetEFL: setup.targets[input.Configs[i].ID],
		})
	}
	return out
}

// applyCamSurfaces writes the solved surfaces back into the configs.
func applyCamSurfaces(input *types.Input, res cam.Result) {
	byID := make(map[string]int, len(input.Configs))
	for i := range input.Configs {
		byID[input.Configs[i].ID] = i
	}
	for _, cr := range res.Configs {
		if i, ok := byID[cr.ID]; ok {
			input.Configs[i].Surfaces = cr.Surfaces
		}
	}
}

// buildCamResult turns a solve into the cam_result section. surfaces is the cam
// surface list in the order the solve reported, so the stroke table lines up
// with the airspaces.
func buildCamResult(res cam.Result, surfaces []int, imagePlaneZ, wavelength float64) *types.CamResult {
	result := &types.CamResult{
		ImagePlaneZ: imagePlaneZ,
		Wavelength:  wavelength,
		Converged:   res.Converged,
	}
	for _, cr := range res.Configs {
		entry := types.CamConfigResult{
			Config:             cr.ID,
			EFLTarget:          cr.EFLTarget,
			EFL:                cr.EFL,
			ImagePlaneZ:        cr.ImagePlaneZ,
			FocusZ:             cr.FocusZ,
			ResidualEFL:        cr.ResidualEFL,
			ResidualFocus:      cr.ResidualFocus,
			ResidualImagePlane: cr.ResidualImagePlane,
			Iterations:         cr.Iterations,
			Converged:          cr.Converged,
		}
		for _, a := range cr.Airspaces {
			entry.Airspaces = append(entry.Airspaces, types.CamAirspace{
				Surface: a.Surface,
				From:    a.From,
				To:      a.To,
				Delta:   a.Delta,
			})
		}
		result.Configs = append(result.Configs, entry)
	}
	// The cam curve as a table: each variable's solved value across the
	// positions, in config order (no fit — the values are the curve).
	if len(res.Configs) >= 2 {
		for k, id := range surfaces {
			stroke := types.CamStroke{Surface: id}
			for _, cr := range res.Configs {
				stroke.Values = append(stroke.Values, types.CamStrokeValue{
					Config:    cr.ID,
					Thickness: cr.Airspaces[k].To,
				})
			}
			result.Strokes = append(result.Strokes, stroke)
		}
	}
	return result
}

// reportCamPositions prints the resolved plane and one result line per position
// (plus the non-convergence warnings). The caller prints the header.
func reportCamPositions(res cam.Result, setup camSetup) {
	if setup.hold {
		fmt.Fprintf(os.Stderr, "  image plane Z %.6f mm (surface %d), wavelength %.8f mm\n",
			setup.imagePlaneZ, setup.imagePlane, setup.wavelength)
	} else {
		fmt.Fprintf(os.Stderr, "  image plane free, wavelength %.8f mm\n", setup.wavelength)
	}
	for _, cr := range res.Configs {
		note := ""
		if !cr.Converged {
			note = "  NOT CONVERGED"
		}
		fmt.Fprintf(os.Stderr, "  %-12s EFL %10.4f (target %10.4f)  focus %+9.2e  plane %+9.2e  %2d iters%s\n",
			cr.ID, cr.EFL, cr.EFLTarget, cr.ResidualFocus, cr.ResidualImagePlane, cr.Iterations, note)
		if cr.Converged {
			continue
		}
		errOut("Warning: cam did not converge for %s (EFL off %.3g mm, focus off %.3g mm, image plane off %.3g mm)",
			cr.ID, cr.ResidualEFL, cr.ResidualFocus, cr.ResidualImagePlane)
		if cr.HitFloor {
			where := "with a fixed image plane here"
			if !setup.hold {
				where = "from this layout here"
			}
			errOut("Warning: %s: a cam airspace is at its lower bound — the barrels cannot reach this EFL %s", cr.ID, where)
		}
	}
}

// resolveCamImagePlane returns the image-plane surface: cam.image_plane, else
// the chief reference surface, else the last surface of the first solved
// config. 0 means it cannot be determined.
func resolveCamImagePlane(input *types.Input, selection []int) int {
	plane := input.Cam.ImagePlane
	if plane <= 0 && input.Chief != nil && input.Chief.ReferenceSurface > 0 {
		plane = input.Chief.ReferenceSurface
	}
	if plane <= 0 && len(selection) > 0 {
		if n := len(input.Configs[selection[0]].Surfaces); n > 0 {
			plane = input.Configs[selection[0]].Surfaces[n-1].ID
		}
	}
	return plane
}

// camSurfaceZ returns the physical vertex Z of the surface with the given ID.
func camSurfaceZ(surfaces []types.Surface, id int) (float64, bool) {
	for i := range surfaces {
		if surfaces[i].ID == id {
			return surfaces[i].PhysicalZ, true
		}
	}
	return 0, false
}
