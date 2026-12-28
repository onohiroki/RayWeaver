package main

import (
	"testing"

	"github.com/onohiroki/rayweaver/internal/types"
)

// TestResolveGlobalSettingsFillsDefaults pins the fallback a piped seed
// handover relies on: a document without the method section runs with the
// bounded built-in setting instead of failing, and the section is recorded in
// the document so the output says what the run used.
func TestResolveGlobalSettingsFillsDefaults(t *testing.T) {
	for _, command := range []string{"escape", "pso"} {
		in := types.Input{Optimization: &types.OptimizationConfig{}}
		settings, filled := resolveGlobalSettings(&in, command)
		if !filled {
			t.Fatalf("%s: a missing section was not filled", command)
		}
		if settings.config.GlobalWorkers != 4 || settings.config.MaxCycles != 10 || settings.config.MaxSeconds != 3600 {
			t.Fatalf("%s: filled %+v, want 4 workers, 10 cycles, 3600 s", command, *settings.config)
		}
		if command == "escape" && in.Optimization.Escape == nil {
			t.Fatal("escape: the filled section was not written into the document")
		}
		if command == "pso" && in.Optimization.PSO == nil {
			t.Fatal("pso: the filled section was not written into the document")
		}
		// A second resolve must not re-fill (the section is there now).
		if _, again := resolveGlobalSettings(&in, command); again {
			t.Fatalf("%s: the filled section was filled again", command)
		}
	}
}

// TestResolveGlobalSettingsKeepsDocumentValues checks that a document that
// states its own section is never overwritten by the fallback.
func TestResolveGlobalSettingsKeepsDocumentValues(t *testing.T) {
	in := types.Input{Optimization: &types.OptimizationConfig{Escape: &types.EscapeConfig{
		GlobalConfig: types.GlobalConfig{GlobalWorkers: 7, MaxCycles: 3, MaxSeconds: 60},
	}}}
	settings, filled := resolveGlobalSettings(&in, "escape")
	if filled {
		t.Fatal("a stated section was reported as filled")
	}
	if settings.config.GlobalWorkers != 7 || settings.config.MaxCycles != 3 || settings.config.MaxSeconds != 60 {
		t.Fatalf("resolved %+v, want the document values", *settings.config)
	}
}
