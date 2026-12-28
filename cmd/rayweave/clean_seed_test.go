package main

import (
	"os"
	"testing"

	"github.com/onohiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

// TestCleanRemovesSeedCandidates: the usable-seed records are computed output
// (the geometry, measurements and variable vectors a selection reads), so
// clean strips them with the other result sections.
func TestCleanRemovesSeedCandidates(t *testing.T) {
	data, err := os.ReadFile("testdata/seed_zoom_smoke.yaml")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	sweep := runSeedSweepForTest(t, string(data), "--chunks", "1", "--out", dir)
	if len(sweep.SeedCandidates) == 0 {
		t.Fatal("the sweep recorded no usable seeds")
	}
	cleaned := runCommand(t, []string{"rayweave", "clean"}, func() { runClean(yamlBytes(t, sweep)) })
	var res types.Output
	if err := yaml.Unmarshal(cleaned, &res); err != nil {
		t.Fatalf("unmarshal cleaned output: %v", err)
	}
	if len(res.SeedCandidates) != 0 {
		t.Fatalf("clean left %d seed candidates", len(res.SeedCandidates))
	}
	if res.SeedSweepResult != nil {
		t.Fatal("clean left the campaign summary")
	}
}
