package main

import (
	"os"
	"testing"

	"github.com/onohiroki/rayweaver/internal/seedgpu"
)

// TestDeviceFeasibleIsSubsetOfCPU pins Phase A on a real adapter: the screen's
// "feasible" is a filter, not a verdict, so the device path can never report a
// sample the CPU path would not also find feasible on the same draw stream.
//
// Equal counts are deliberately *not* the contract. The screen also rejects
// samples the CPU accepts (its ray grid is coarser and its height allowance is
// three times the CPU's), and that false-negative band is what Phase B2 closes;
// here only the false-positive direction is asserted.
func TestDeviceFeasibleIsSubsetOfCPU(t *testing.T) {
	if dev, err := seedgpu.Open(seedgpu.ModeGPU, false); err != nil {
		t.Skipf("no GPU: %v", err)
	} else {
		dev.Close()
	}
	data, err := os.ReadFile("testdata/seed_zoom_smoke.yaml")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(data)
	flags := []string{"--draws", "32", "--keep", "16", "--grid-rays", "8", "--cluster", "false"}
	cpu := runSeedForTest(t, doc, append(append([]string{}, flags...), "--device", "cpu")...)
	dev := runSeedForTest(t, doc, append(append([]string{}, flags...), "--device", "gpu")...)
	if cpu.SeedResult == nil || dev.SeedResult == nil {
		t.Fatal("missing seed_result")
	}
	if dev.SeedResult.Params.Device == "cpu" {
		t.Skip("the gpu device fell back to the cpu path")
	}
	if dev.SeedResult.Feasible > cpu.SeedResult.Feasible {
		t.Fatalf("the device reports %d feasible, the CPU path %d on the same draws: "+
			"a screen verdict reached the pool", dev.SeedResult.Feasible, cpu.SeedResult.Feasible)
	}
	// A candidate the device kept must carry the CPU's score, not the screen's:
	// the screen scores on its own 25-ray grid, so a leaked f32 value shows up.
	cpuScores := make(map[int]float64, len(cpu.SeedResult.Candidates))
	for _, c := range cpu.SeedResult.Candidates {
		cpuScores[c.Index] = c.Score
	}
	for _, c := range dev.SeedResult.Candidates {
		if want, ok := cpuScores[c.Index]; ok && want != c.Score {
			t.Fatalf("candidate %d: device score %v, cpu score %v", c.Index, c.Score, want)
		}
	}
}
