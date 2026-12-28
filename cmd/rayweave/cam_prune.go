package main

import (
	"flag"
	"fmt"
	"math"
	"os"

	"github.com/onohiroki/rayweaver/internal/cam"
	"github.com/onohiroki/rayweaver/internal/clispec"
	"github.com/onohiroki/rayweaver/internal/types"
)

// runCamPrune reduces a document's cam surface set: it chooses which of the
// declared airspaces must stay variables, fixes the rest, and solves the
// reduced cam. The choice is made by re-solving candidate subsets, not by the
// distance each airspace moved in the full solve — the minimum-norm cam moves
// an effective airspace least, so "it barely moved" is a reason to keep it.
//
// Nothing is written to the input file: like every pipeline stage, the command
// prints the augmented document on stdout. When no candidate is feasible the
// document's cam.surfaces and thicknesses are left untouched, a minimal
// cam_prune: {applied: false} section is added and the reason goes to stderr;
// the exit status is still 0 so a pipeline can keep going.
func runCamPrune(data []byte) {
	fs := flag.NewFlagSet("cam prune", flag.ExitOnError)
	flags := clispec.Bind(clispec.CamPrune, fs)
	if err := flags.Parse(os.Args[3:]); err != nil {
		errExitf("Error: %v", err)
	}

	input := parseYAML[types.Input](data)
	hadCam := input.Cam != nil
	prepareCamInput(&input)
	flags.WriteBack(&input)
	// A failed prune leaves the declaration as it was, including an
	// --infer result: the inferred candidates then appear only in the report.
	var camSnapshot *types.CamConfig
	if hadCam {
		cp := *input.Cam
		cp.Surfaces = append([]int{}, input.Cam.Surfaces...)
		cp.Targets = append([]types.CamTarget{}, input.Cam.Targets...)
		camSnapshot = &cp
	}

	gc, _ := openGlass(&input, flags.String("glass-dir"), flags.Strings("glass-file")...)
	setup := resolveCamSetup(&input, flags, gc)

	mode, count := resolvePruneMode(flags)
	fix := resolvePruneFix(flags)
	variables := resolveCamVariables(flags)
	maxTravel := 0.0
	if flags.Set("max-travel") {
		maxTravel = flags.Float("max-travel")
		if maxTravel <= 0 {
			errExitf("Error: --max-travel must be positive (got %g)", maxTravel)
		}
	}

	opts := cam.PruneOptions{
		Solve: cam.Options{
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
		},
		Mode:      mode,
		Count:     count,
		Keep:      flags.Ints("keep"),
		Freeze:    flags.Ints("freeze"),
		MaxTravel: maxTravel,
		Fix:       fix,
	}

	res, err := cam.Prune(camSolveConfigs(input, setup), gc, opts)
	if err != nil {
		errExitf("Error: %v", err)
	}

	verbose := flags.Bool("verbose")
	reportCamPrune(res, setup, fix, verbose)

	if !res.Applied {
		switch {
		case hadCam:
			input.Cam = camSnapshot
		default:
			input.Cam = nil
		}
	}

	prune := &types.CamPruneResult{
		Applied:  res.Applied,
		Mode:     res.Mode.String(),
		Reason:   res.Reason,
		Surfaces: append([]int{}, res.Surfaces...),
	}
	if res.Applied {
		prune.Dropped = pruneDroppedTypes(res.Dropped)
		input.Cam.Surfaces = res.Surfaces
		input.Cam.ImagePlane = setup.imagePlane
		input.Cam.ImagePlaneZ = setup.imagePlaneZ
		hold := setup.hold
		input.Cam.HoldImagePlane = &hold
		applyCamSurfaces(&input, res.Chosen.Result)
		warnUnfrozen(input, res, fix)
		repairCamVariables(&input, res.Dropped, variables, fix)
		warnCamVariableOverlap(&input)
		warnCamStopMotion(&input, setup, res.Surfaces)
	}

	output := types.Output{Input: input, CamPruneResult: prune}
	if res.Applied {
		output.CamResult = buildCamResult(res.Chosen.Result, res.Surfaces, setup.imagePlaneZ, setup.wavelength)
	}
	withOutputMetadata(&output.Input, "cam prune", subcmdArgs())
	writeYAML(&output)
}

// resolvePruneMode reads the mutually exclusive mode flags. --drop-one is the
// default, so an explicit --drop-one is accepted but not required.
func resolvePruneMode(flags *clispec.Options) (cam.PruneMode, int) {
	n := 0
	if flags.Set("count") {
		n++
	}
	if flags.Set("min-count") {
		n++
	}
	if flags.Set("drop-one") {
		n++
	}
	if n > 1 {
		errExitf("Error: --count, --min-count and --drop-one are mutually exclusive")
	}
	if flags.Set("count") {
		if flags.Int("count") <= 0 {
			errExitf("Error: --count must be positive (got %d)", flags.Int("count"))
		}
		return cam.PruneCount, flags.Int("count")
	}
	if flags.Set("min-count") {
		return cam.PruneMinCount, 0
	}
	return cam.PruneDropOne, 0
}

// resolvePruneFix reads the policy for a dropped airspace's fixed thickness.
func resolvePruneFix(flags *clispec.Options) cam.FixPolicy {
	switch flags.String("fix") {
	case "", "reference":
		return cam.FixReference
	case "search":
		return cam.FixSearch
	case "keep":
		return cam.FixKeep
	default:
		errExitf("Error: --fix must be reference, search or keep (got %q)", flags.String("fix"))
		return cam.FixReference
	}
}

// pruneDroppedTypes converts the engine's dropped list for the report.
func pruneDroppedTypes(dropped []cam.DroppedAirspace) []types.CamPruneDrop {
	out := make([]types.CamPruneDrop, 0, len(dropped))
	for _, d := range dropped {
		entry := types.CamPruneDrop{Surface: d.Surface}
		if d.Uniform {
			entry.FixedThickness = d.Fixed
		}
		out = append(out, entry)
	}
	return out
}

// warnUnfrozen reports the ways the reduced document is not the fixed spacer
// the report suggests: a policy that left the per-position values alone, or a
// position that was not solved (--config, inactive) and keeps its own value.
func warnUnfrozen(input types.Input, res cam.PruneResult, fix cam.FixPolicy) {
	if fix == cam.FixKeep && len(res.Dropped) > 0 {
		errOut("Warning: --fix keep leaves the dropped airspaces at each position's own thickness; the cam set is reduced but those gaps still move")
	}
	if fix == cam.FixKeep {
		return
	}
	solved := make(map[string]bool, len(res.Chosen.Result.Configs))
	for _, cr := range res.Chosen.Result.Configs {
		solved[cr.ID] = true
	}
	for _, d := range res.Dropped {
		if !d.Uniform {
			continue
		}
		for _, cfg := range input.Configs {
			if solved[cfg.ID] {
				continue
			}
			if v, ok := camSurfaceThickness(cfg.Surfaces, d.Surface); ok && math.Abs(v-d.Fixed) > 1e-9 {
				errOut("Warning: config %q was not solved; surface %d stays at %.6g mm there while the cam fixes it at %.6g mm",
					cfg.ID, d.Surface, v, d.Fixed)
			}
		}
	}
}

// camSurfaceThickness returns a config's thickness for a surface ID.
func camSurfaceThickness(surfaces []types.Surface, id int) (float64, bool) {
	for i := range surfaces {
		if surfaces[i].ID == id {
			return surfaces[i].Thickness, true
		}
	}
	return 0, false
}

// reportCamPrune writes the stderr summary. --verbose adds the rank analysis
// and the full candidate table, best first.
func reportCamPrune(res cam.PruneResult, setup camSetup, fix cam.FixPolicy, verbose bool) {
	fmt.Fprintf(os.Stderr, "=== Cam prune: %s ===\n", res.Mode)
	if !res.Applied {
		errOut("Warning: %s", res.Reason)
	}
	if verbose {
		for _, rk := range res.Ranks {
			redundant := []int{}
			if rk.Rank < len(rk.Columns) {
				redundant = rk.Columns[rk.Rank:]
			}
			fmt.Fprintf(os.Stderr, "  rank %-12s %d/%d  pivots %v  redundant %v\n",
				rk.Config, rk.Rank, len(rk.Columns), rk.Columns, redundant)
		}
		fmt.Fprintf(os.Stderr, "  %d candidate(s):\n", len(res.Candidates))
		for _, c := range res.Candidates {
			fmt.Fprintf(os.Stderr, "    keep %v drop %v  %s\n", c.Keep, c.Drop, describeCandidate(c, fix))
		}
	}

	if !res.Applied {
		return
	}
	fmt.Fprintf(os.Stderr, "  %d -> %d airspaces", len(res.SurfacesBefore), len(res.Surfaces))
	for _, d := range res.Dropped {
		if d.Uniform {
			fmt.Fprintf(os.Stderr, ", surface %d fixed at %.6f mm", d.Surface, d.Fixed)
		} else {
			fmt.Fprintf(os.Stderr, ", surface %d no longer solved", d.Surface)
		}
	}
	fmt.Fprintln(os.Stderr)
	reportCamPositions(res.Chosen.Result, setup)
}

// describeCandidate renders one verbose candidate line.
func describeCandidate(c *cam.PruneCandidate, fix cam.FixPolicy) string {
	state := "converged"
	if !c.Converged {
		state = "NOT CONVERGED"
	}
	if c.HitFloor {
		state += ", at the floor"
	}
	if !c.Feasible && c.Converged && !c.HitFloor {
		state += ", over the travel limit"
	}
	fixed := ""
	if fix != cam.FixKeep {
		fixed = "  fixed"
		for _, d := range c.Fixed {
			if d.Uniform {
				fixed += fmt.Sprintf(" %d=%.6g", d.Surface, d.Fixed)
			}
		}
	}
	return fmt.Sprintf("%s  maxres %.3g mm  travel max %.3g sum %.3g mm  motion %.3g mm%s",
		state, c.MaxResidual, c.TravelMax, c.TravelSum, c.Motion, fixed)
}
