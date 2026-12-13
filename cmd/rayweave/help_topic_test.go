package main

import (
	"strings"
	"testing"

	"github.com/hiroki/rayweaver/internal/seedgpu"
	"github.com/hiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

func TestHelpTopic(t *testing.T) {
	cases := []struct {
		words []string
		want  string
	}{
		{nil, ""},
		{[]string{"seed"}, "seed"},
		{[]string{"seed", "sweep"}, "seed sweep"},
		{[]string{"seed", "run", "--draws", "10"}, "seed run"},
		{[]string{"seed", "sweep", "--help"}, "seed sweep"},
		{[]string{"seed", "bogus"}, "seed"},
		{[]string{"seed", "glass", "rank"}, "seed glass rank"},
		{[]string{"seed", "glass", "sweep", "--help"}, "seed glass sweep"},
		{[]string{"seed", "glass", "select"}, "seed glass select"},
		{[]string{"seed", "glass", "assign"}, "seed glass assign"},
		{[]string{"seed", "glass", "merge", "--help"}, "seed glass merge"},
		{[]string{"seed", "glass", "bogus"}, "seed"},
		{[]string{"trace", "single"}, "trace single"},
		{[]string{"trace", "--help"}, "trace"},
		{[]string{"escape", "extract"}, "escape extract"},
		{[]string{"stop"}, "stop"},
		{[]string{"stop", "insert"}, "stop insert"},
		{[]string{"stop", "remove", "--help"}, "stop remove"},
		{[]string{"stop", "bogus"}, "stop"},
		{[]string{"cam", "prune", "--drop-one"}, "cam prune"},
	}
	for _, c := range cases {
		if got := helpTopic(c.words); got != c.want {
			t.Errorf("helpTopic(%q) = %q, want %q", c.words, got, c.want)
		}
	}
}

func TestRemoveComputedResultsStripsSeedSections(t *testing.T) {
	out := types.Output{
		SeedResult:          &types.SeedResult{},
		SeedSweepResult:     &types.SeedSweepResult{},
		SeedSelection:       &types.SeedSelectionResult{},
		SeedGlassResult:     &types.SeedGlassResult{},
		SeedGlassRankResult: &types.SeedGlassRankResult{},
		SeedGlassAssign:     &types.SeedGlassAssignResult{},
		SeedGlassSelection:  &types.SeedGlassSelectionResult{},
	}
	out.Optimization = &types.OptimizationConfig{Seed: &types.SeedConfig{
		Glass: &types.SeedGlassConfig{Candidates: []types.SeedGlassSlot{{Slot: "s1"}}},
	}}
	removed := removeComputedResults(&out)
	if out.SeedResult != nil || out.SeedSweepResult != nil || out.SeedSelection != nil ||
		out.SeedGlassResult != nil || out.SeedGlassRankResult != nil || out.SeedGlassAssign != nil ||
		out.SeedGlassSelection != nil {
		t.Fatalf("seed result sections survived clean: %+v", out)
	}
	if len(out.Optimization.Seed.Glass.Candidates) != 0 {
		t.Errorf("rank candidates survived clean: %+v", out.Optimization.Seed.Glass.Candidates)
	}
	got := map[string]bool{}
	for _, r := range removed {
		got[r.Field] = true
	}
	for _, field := range []string{
		"seed_result", "seed_sweep_result", "seed_selection_result",
		"seed_glass_result", "seed_glass_rank_result", "seed_glass_assign_result",
		"seed_glass_selection_result", "optimization.seed.glass.candidates",
	} {
		if !got[field] {
			t.Errorf("clean did not report %q: %+v", field, removed)
		}
	}
}

func TestSeedSweepResultHasNoFilesField(t *testing.T) {
	b, err := yaml.Marshal(types.SeedSweepResult{Chunks: 1, OutDir: "out"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "files:") {
		t.Fatalf("seed_sweep_result still carries files: %s", b)
	}
}

func TestSeedGPUAdaptersMapsSummary(t *testing.T) {
	got := seedGPUAdapters([]seedgpu.AdapterSummary{{
		Index: 1, Name: "RTX", Vendor: "NVIDIA", Type: "discrete", Backend: "vulkan",
	}})
	if len(got) != 1 || got[0].Index != 1 || got[0].Name != "RTX" || got[0].Backend != "vulkan" {
		t.Fatalf("seedGPUAdapters = %+v", got)
	}
}
