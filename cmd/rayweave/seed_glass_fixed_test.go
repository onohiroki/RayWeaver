package main

import (
	"math"
	"os"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/hiroki/rayweaver/internal/seedgpu"
	"github.com/hiroki/rayweaver/internal/types"
)

// TestSeedGlassSweepFreezeFields runs the fixed-field CPU path and checks that
// the policy is recorded and the candidates are scored.
func TestSeedGlassSweepFreezeFields(t *testing.T) {
	ranked := runSeedGlassForTest(t, seedGlassTestYAML, "glass", "rank", "--count", "2")
	doc := ranked.Input
	doc.Optimization.Seed.Glass.Candidates[0].Glasses = []string{"G1", "G2"}
	body, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	out := runSeedGlassForTest(t, string(body), "glass", "sweep",
		"--draws", "2", "--keep", "2", "--freeze-fields", "true", "--device", "cpu")
	if out.Optimization == nil || out.Optimization.Seed == nil || out.Optimization.Seed.Glass == nil ||
		out.Optimization.Seed.Glass.Sweep == nil || out.Optimization.Seed.Glass.Sweep.FreezeFields == nil ||
		!*out.Optimization.Seed.Glass.Sweep.FreezeFields {
		t.Errorf("freeze_fields was not written back: %+v", out.Optimization)
	}
	res := out.SeedGlassResult
	if res == nil || len(res.Candidates) == 0 {
		t.Fatalf("no candidates: %+v", res)
	}
	if res.Candidates[0].Score <= 0 {
		t.Errorf("score = %v, want > 0", res.Candidates[0].Score)
	}
}

// TestSeedGlassSweepFreezeFieldsGPU compares the fixed-angle CPU and GPU paths:
// the grids are the same, so only f32 rounding separates the scores.
func TestSeedGlassSweepFreezeFieldsGPU(t *testing.T) {
	if os.Getenv("RAYWEAVE_GPU_TESTS") != "1" {
		t.Skip("set RAYWEAVE_GPU_TESTS=1")
	}
	dev, err := seedgpu.OpenWith(seedgpu.Options{Mode: "auto", AllowSoftware: true})
	if err != nil || dev.CPU() {
		t.Skipf("no GPU: %v", err)
	}
	dev.Close()

	ranked := runSeedGlassForTest(t, seedGlassTestYAML, "glass", "rank", "--count", "2")
	doc := ranked.Input
	doc.Optimization.Seed.Glass.Candidates[0].Glasses = []string{"G1", "G2"}
	body, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	cpu := runSeedGlassForTest(t, string(body), "glass", "sweep",
		"--draws", "2", "--keep", "2", "--freeze-fields", "true", "--device", "cpu")
	gpu := runSeedGlassForTest(t, string(body), "glass", "sweep",
		"--draws", "2", "--keep", "2", "--freeze-fields", "true", "--device", "gpu")
	if cpu.SeedGlassResult == nil || gpu.SeedGlassResult == nil {
		t.Fatal("missing results")
	}
	if gpu.SeedGlassResult.GPUSystems == 0 {
		t.Fatalf("GPU path did not run: %+v", gpu.SeedGlassResult)
	}
	cpuBy := map[int]float64{}
	for _, c := range cpu.SeedGlassResult.Candidates {
		cpuBy[c.Index] = c.Score
	}
	for _, g := range gpu.SeedGlassResult.Candidates {
		want, ok := cpuBy[g.Index]
		if !ok {
			t.Errorf("GPU candidate %d not in the CPU result", g.Index)
			continue
		}
		if rel := math.Abs(g.Score-want) / math.Max(want, 1e-12); rel > 1e-3 {
			t.Errorf("candidate %d score %v vs CPU %v (rel %.3g)", g.Index, g.Score, want, rel)
		}
	}
	if cpu.SeedGlassResult.BestIndex != gpu.SeedGlassResult.BestIndex {
		t.Errorf("best index CPU %d GPU %d", cpu.SeedGlassResult.BestIndex, gpu.SeedGlassResult.BestIndex)
	}
}

// TestCanTraceMeritSweep checks the glass-path relaxation used by the fixed
// sweep path.
func TestCanTraceMeritSweep(t *testing.T) {
	surfaces := []types.Surface{
		{ID: 1, Type: "sphere", Curvature: 0.02, Thickness: 5, Material: types.Material{ND: 1.5}, MinGlassPath: 0.5},
		{ID: 2, Type: "sphere", Curvature: -0.01, Thickness: 10, Material: types.Material{}},
	}
	if seedgpu.CanTraceMerit(surfaces) {
		t.Error("CanTraceMerit accepted a min_glass_path surface")
	}
	if !seedgpu.CanTraceMeritSweep(surfaces) {
		t.Error("CanTraceMeritSweep rejected a min_glass_path surface")
	}
}
