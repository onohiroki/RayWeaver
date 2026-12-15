package main

import (
	"math"
	"os"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/hiroki/rayweaver/internal/seedgpu"
	"github.com/hiroki/rayweaver/internal/types"
)

// TestGlassSweepFreezeFields runs the fixed-field CPU path and checks that
// the policy is recorded and the candidates are scored.
func TestGlassSweepFreezeFields(t *testing.T) {
	ranked := runGlassForTest(t, glassTestYAML, "rank", "--count", "2")
	doc := ranked.Input
	doc.Optimization.Glass.Candidates[0].Glasses = []string{"G1", "G2"}
	body, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	out := runGlassForTest(t, string(body), "sweep",
		"--draws", "2", "--keep", "2", "--freeze-fields", "true", "--device", "cpu")
	if out.Optimization == nil || out.Optimization.Glass == nil ||
		out.Optimization.Glass.Sweep == nil || out.Optimization.Glass.Sweep.FreezeFields == nil ||
		!*out.Optimization.Glass.Sweep.FreezeFields {
		t.Errorf("freeze_fields was not written back: %+v", out.Optimization)
	}
	res := out.GlassSweepResult
	if res == nil || len(res.Candidates) == 0 {
		t.Fatalf("no candidates: %+v", res)
	}
	if res.Candidates[0].Score <= 0 {
		t.Errorf("score = %v, want > 0", res.Candidates[0].Score)
	}
}

// TestGlassSweepFanRays runs the fixed-angle CPU path with a 5-ray meridional
// fan: the setting is written back, recorded in the result, and still scores
// the combinations.
func TestGlassSweepFanRays(t *testing.T) {
	ranked := runGlassForTest(t, glassTestYAML, "rank", "--count", "2")
	doc := ranked.Input
	doc.Optimization.Glass.Candidates[0].Glasses = []string{"G1", "G2"}
	body, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	out := runGlassForTest(t, string(body), "sweep",
		"--draws", "2", "--keep", "2", "--freeze-fields", "true",
		"--fan-rays", "5", "--device", "cpu")
	if out.Optimization == nil || out.Optimization.Glass == nil ||
		out.Optimization.Glass.Sweep == nil || out.Optimization.Glass.Sweep.FanRays != 5 {
		t.Errorf("fan_rays was not written back: %+v", out.Optimization)
	}
	res := out.GlassSweepResult
	if res == nil || len(res.Candidates) == 0 {
		t.Fatalf("no candidates: %+v", res)
	}
	if res.FanRays != 5 {
		t.Errorf("result fan_rays = %d, want 5", res.FanRays)
	}
	if res.Candidates[0].Score <= 0 || res.Candidates[0].MaxSpotRMS <= 0 {
		t.Errorf("candidate score/max RMS = %v/%v, want > 0",
			res.Candidates[0].Score, res.Candidates[0].MaxSpotRMS)
	}
}

// TestGlassSweepGridRingsSpokes runs the fixed-angle CPU path with an explicit
// 3×4 (12-ray) mid-ring polar grid: the settings are written back and
// recorded, and the combinations are still scored.
func TestGlassSweepGridRingsSpokes(t *testing.T) {
	ranked := runGlassForTest(t, glassTestYAML, "rank", "--count", "2")
	doc := ranked.Input
	doc.Optimization.Glass.Candidates[0].Glasses = []string{"G1", "G2"}
	body, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	out := runGlassForTest(t, string(body), "sweep",
		"--draws", "2", "--keep", "2", "--freeze-fields", "true",
		"--grid-rings", "3", "--grid-spokes", "4", "--device", "cpu")
	if out.Optimization == nil || out.Optimization.Glass == nil ||
		out.Optimization.Glass.Sweep == nil ||
		out.Optimization.Glass.Sweep.GridRings != 3 ||
		out.Optimization.Glass.Sweep.GridSpokes != 4 {
		t.Errorf("grid_rings/grid_spokes were not written back: %+v", out.Optimization)
	}
	res := out.GlassSweepResult
	if res == nil || len(res.Candidates) == 0 {
		t.Fatalf("no candidates: %+v", res)
	}
	if res.GridRings != 3 || res.GridSpokes != 4 {
		t.Errorf("result grid = %d×%d, want 3×4", res.GridRings, res.GridSpokes)
	}
	if res.Candidates[0].Score <= 0 || res.Candidates[0].MaxSpotRMS <= 0 {
		t.Errorf("candidate score/max RMS = %v/%v, want > 0",
			res.Candidates[0].Score, res.Candidates[0].MaxSpotRMS)
	}
}

// TestGlassSweepFreezeFieldsGPU compares the fixed-angle CPU and GPU paths:
// the grids are the same, so only f32 rounding separates the scores.
func TestGlassSweepFreezeFieldsGPU(t *testing.T) {
	if os.Getenv("RAYWEAVE_GPU_TESTS") != "1" {
		t.Skip("set RAYWEAVE_GPU_TESTS=1")
	}
	dev, err := seedgpu.OpenWith(seedgpu.Options{Mode: "auto", AllowSoftware: true})
	if err != nil || dev.CPU() {
		t.Skipf("no GPU: %v", err)
	}
	dev.Close()

	ranked := runGlassForTest(t, glassTestYAML, "rank", "--count", "2")
	doc := ranked.Input
	doc.Optimization.Glass.Candidates[0].Glasses = []string{"G1", "G2"}
	body, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	cpu := runGlassForTest(t, string(body), "sweep",
		"--draws", "2", "--keep", "2", "--freeze-fields", "true", "--device", "cpu")
	gpu := runGlassForTest(t, string(body), "sweep",
		"--draws", "2", "--keep", "2", "--freeze-fields", "true", "--device", "gpu")
	if cpu.GlassSweepResult == nil || gpu.GlassSweepResult == nil {
		t.Fatal("missing results")
	}
	if gpu.GlassSweepResult.GPUSystems == 0 {
		t.Fatalf("GPU path did not run: %+v", gpu.GlassSweepResult)
	}
	cpuBy := map[int]float64{}
	for _, c := range cpu.GlassSweepResult.Candidates {
		cpuBy[c.Index] = c.Score
	}
	for _, g := range gpu.GlassSweepResult.Candidates {
		want, ok := cpuBy[g.Index]
		if !ok {
			t.Errorf("GPU candidate %d not in the CPU result", g.Index)
			continue
		}
		if rel := math.Abs(g.Score-want) / math.Max(want, 1e-12); rel > 1e-3 {
			t.Errorf("candidate %d score %v vs CPU %v (rel %.3g)", g.Index, g.Score, want, rel)
		}
	}
	if cpu.GlassSweepResult.BestIndex != gpu.GlassSweepResult.BestIndex {
		t.Errorf("best index CPU %d GPU %d", cpu.GlassSweepResult.BestIndex, gpu.GlassSweepResult.BestIndex)
	}

	fanCPU := runGlassForTest(t, string(body), "sweep",
		"--draws", "2", "--keep", "2", "--freeze-fields", "true",
		"--fan-rays", "5", "--device", "cpu")
	fanGPU := runGlassForTest(t, string(body), "sweep",
		"--draws", "2", "--keep", "2", "--freeze-fields", "true",
		"--fan-rays", "5", "--device", "gpu")
	if fanCPU.GlassSweepResult == nil || fanGPU.GlassSweepResult == nil {
		t.Fatal("missing fan results")
	}
	if fanGPU.GlassSweepResult.GPUSystems == 0 {
		t.Fatalf("GPU fan path did not run: %+v", fanGPU.GlassSweepResult)
	}
	fanBy := map[int]float64{}
	for _, c := range fanCPU.GlassSweepResult.Candidates {
		fanBy[c.Index] = c.Score
	}
	for _, g := range fanGPU.GlassSweepResult.Candidates {
		want, ok := fanBy[g.Index]
		if !ok {
			t.Errorf("GPU fan candidate %d not in the CPU result", g.Index)
			continue
		}
		if rel := math.Abs(g.Score-want) / math.Max(want, 1e-12); rel > 1e-3 {
			t.Errorf("fan candidate %d score %v vs CPU %v (rel %.3g)", g.Index, g.Score, want, rel)
		}
	}
	if fanCPU.GlassSweepResult.BestIndex != fanGPU.GlassSweepResult.BestIndex {
		t.Errorf("fan best index CPU %d GPU %d", fanCPU.GlassSweepResult.BestIndex, fanGPU.GlassSweepResult.BestIndex)
	}

	gridCPU := runGlassForTest(t, string(body), "sweep",
		"--draws", "2", "--keep", "2", "--freeze-fields", "true",
		"--grid-rings", "3", "--grid-spokes", "4", "--device", "cpu")
	gridGPU := runGlassForTest(t, string(body), "sweep",
		"--draws", "2", "--keep", "2", "--freeze-fields", "true",
		"--grid-rings", "3", "--grid-spokes", "4", "--device", "gpu")
	if gridCPU.GlassSweepResult == nil || gridGPU.GlassSweepResult == nil {
		t.Fatal("missing explicit-grid results")
	}
	if gridGPU.GlassSweepResult.GPUSystems == 0 {
		t.Fatalf("GPU explicit-grid path did not run: %+v", gridGPU.GlassSweepResult)
	}
	gridBy := map[int]float64{}
	for _, c := range gridCPU.GlassSweepResult.Candidates {
		gridBy[c.Index] = c.Score
	}
	for _, g := range gridGPU.GlassSweepResult.Candidates {
		want, ok := gridBy[g.Index]
		if !ok {
			t.Errorf("GPU grid candidate %d not in the CPU result", g.Index)
			continue
		}
		if rel := math.Abs(g.Score-want) / math.Max(want, 1e-12); rel > 1e-3 {
			t.Errorf("grid candidate %d score %v vs CPU %v (rel %.3g)", g.Index, g.Score, want, rel)
		}
	}
	if gridCPU.GlassSweepResult.BestIndex != gridGPU.GlassSweepResult.BestIndex {
		t.Errorf("grid best index CPU %d GPU %d", gridCPU.GlassSweepResult.BestIndex, gridGPU.GlassSweepResult.BestIndex)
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
