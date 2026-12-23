package main

import (
	"encoding/json"
	"flag"
	"os"

	"github.com/hiroki/rayweaver/internal/clispec"
	"github.com/hiroki/rayweaver/internal/types"
)

// removedField is one result section `clean` (and `stop`, which invalidates the
// same sections) removed. The JSON tags are the `clean --verbose` JSONL shape.
type removedField struct {
	Field string `json:"field"`
	Count int    `json:"count"`
}

func runClean(data []byte) {
	fs := flag.NewFlagSet("clean", flag.ExitOnError)
	opts := clispec.Bind(clispec.Clean, fs)
	if err := opts.Parse(os.Args[2:]); err != nil {
		errExitf("Error: %v", err)
	}

	output := parseYAML[types.Output](data)
	removed := removeComputedResults(&output)

	withOutputMetadata(&output.Input, "clean", subcmdArgs())

	if opts.Bool("verbose") {
		for _, r := range removed {
			line, _ := json.Marshal(r)
			os.Stderr.Write(line)
			os.Stderr.Write([]byte{'\n'})
		}
	}

	writeYAML(&output)
}

// removeComputedResults strips every calculated result section from a pipeline
// document, leaving the configuration and its input ray definitions. It is
// shared by `clean` (the explicit inverse of the analysis commands) and `stop`
// (whose inserted surface invalidates stored ray paths and pupil measurements).
// The `stop` configuration block (surface_id / physical_z / diameter) is
// preserved: it is configuration a user may hand-enter.
func removeComputedResults(output *types.Output) []removedField {
	var removed []removedField
	if n := len(output.ChiefRays); n > 0 {
		removed = append(removed, removedField{Field: "chief_rays", Count: n})
		output.ChiefRays = nil
	}
	if n := len(output.Results); n > 0 {
		removed = append(removed, removedField{Field: "results", Count: n})
		output.Results = nil
	}
	if output.ParaxialResult != nil {
		removed = append(removed, removedField{Field: "paraxial_result", Count: 1})
		output.ParaxialResult = nil
	}
	if output.OptResults != nil {
		removed = append(removed, removedField{Field: "opt_results", Count: 1})
		output.OptResults = nil
	}
	if output.GlobalResult != nil {
		removed = append(removed, removedField{Field: "global_result", Count: 1})
		output.GlobalResult = nil
	}
	if output.Input.GlobalMinimum != nil {
		removed = append(removed, removedField{Field: "global_minimum", Count: 1})
		output.Input.GlobalMinimum = nil
	}
	if output.Vignetting != nil {
		removed = append(removed, removedField{Field: "vignetting_result", Count: 1})
		output.Vignetting = nil
	}
	if output.AsphereResult != nil {
		removed = append(removed, removedField{Field: "asphere_candidate_result", Count: 1})
		output.AsphereResult = nil
	}
	if n := len(output.PsfResults); n > 0 {
		removed = append(removed, removedField{Field: "psf_results", Count: n})
		output.PsfResults = nil
	}
	if output.SpotResult != nil {
		removed = append(removed, removedField{Field: "spot_result", Count: 1})
		output.SpotResult = nil
	}
	if output.FocusComparison != nil {
		removed = append(removed, removedField{Field: "focus_comparison", Count: 1})
		output.FocusComparison = nil
	}
	if output.WavefrontResults != nil {
		removed = append(removed, removedField{Field: "wavefront_result", Count: 1})
		output.WavefrontResults = nil
	}
	if n := len(output.AnalysisResults); n > 0 {
		removed = append(removed, removedField{Field: "analysis_results", Count: n})
		output.AnalysisResults = nil
	}
	if output.StopInsertResult != nil {
		removed = append(removed, removedField{Field: "stop_insert_result", Count: 1})
		output.StopInsertResult = nil
	}
	if output.StopRemoveResult != nil {
		removed = append(removed, removedField{Field: "stop_remove_result", Count: 1})
		output.StopRemoveResult = nil
	}
	if output.SeedResult != nil {
		removed = append(removed, removedField{Field: "seed_result", Count: 1})
		output.SeedResult = nil
	}
	if output.SeedSweepResult != nil {
		removed = append(removed, removedField{Field: "seed_sweep_result", Count: 1})
		output.SeedSweepResult = nil
	}
	if n := len(output.SeedCandidates); n > 0 {
		removed = append(removed, removedField{Field: "seed_candidates", Count: n})
		output.SeedCandidates = nil
	}
	if output.SeedSelection != nil {
		removed = append(removed, removedField{Field: "seed_selection_result", Count: 1})
		output.SeedSelection = nil
	}
	if output.GlassSweepResult != nil {
		removed = append(removed, removedField{Field: "glass_sweep_result", Count: 1})
		output.GlassSweepResult = nil
	}
	if output.GlassRankResult != nil {
		removed = append(removed, removedField{Field: "glass_rank_result", Count: 1})
		output.GlassRankResult = nil
	}
	if output.GlassAssign != nil {
		removed = append(removed, removedField{Field: "glass_assign_result", Count: 1})
		output.GlassAssign = nil
	}
	if output.GlassSelection != nil {
		removed = append(removed, removedField{Field: "glass_selection_result", Count: 1})
		output.GlassSelection = nil
	}
	// The ranked candidate list is a result of `glass rank`: a cleaned
	// document keeps the remaining optimization.glass settings but has to
	// be ranked again before a sweep.
	if output.Input.Optimization != nil && output.Input.Optimization.Glass != nil &&
		len(output.Input.Optimization.Glass.Candidates) > 0 {
		removed = append(removed, removedField{
			Field: "optimization.glass.candidates",
			Count: len(output.Input.Optimization.Glass.Candidates),
		})
		output.Input.Optimization.Glass.Candidates = nil
	}
	// Per-config ray results (chief --all-configs and trace) live inside
	// configs[]; their computed sections are removed like the top-level ones.
	// configs[].rays is a ray definition (like the top-level rays section), so
	// it is preserved.
	var cfgChief, cfgResults int
	for i := range output.Configs {
		cfgChief += len(output.Configs[i].ChiefRays)
		output.Configs[i].ChiefRays = nil
		cfgResults += len(output.Configs[i].Results)
		output.Configs[i].Results = nil
	}
	if cfgChief > 0 {
		removed = append(removed, removedField{Field: "configs[].chief_rays", Count: cfgChief})
	}
	if cfgResults > 0 {
		removed = append(removed, removedField{Field: "configs[].results", Count: cfgResults})
	}
	// optimization.field_resolution is a run result (the field angles a solve
	// froze at its start geometry), not a setting: a re-run resolves it again.
	if output.Input.Optimization != nil && len(output.Input.Optimization.FieldResolution) > 0 {
		removed = append(removed, removedField{Field: "optimization.field_resolution", Count: len(output.Input.Optimization.FieldResolution)})
		output.Input.Optimization.FieldResolution = nil
	}
	return removed
}
