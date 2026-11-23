package seedgpu

import (
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"testing"

	"github.com/hiroki/rayweaver/internal/cam"
	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/surface"
	"github.com/hiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

// TestCamKernelConvergesLikeCPU puts the device cam next to the CPU solver on
// the same perturbed prescriptions. The device cam only saves work if it finds
// a solution wherever the CPU does; a sample it misses is a sample the seed
// would silently lose.
func TestCamKernelConvergesLikeCPU(t *testing.T) {
	dev, err := Open(ModeGPU, false)
	if err != nil {
		t.Skipf("no GPU: %v", err)
	}
	defer dev.Close()

	raw, err := os.ReadFile(filepath.Join("..", "..", "samples", "seed-zoom-35-70-6e.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var in types.Input
	if err := yaml.Unmarshal(raw, &in); err != nil {
		t.Fatal(err)
	}
	baseTypes := append([]types.Surface{}, in.Configs[0].Surfaces...)
	surface.Precompute(baseTypes)
	gc := glass.NewCatalog()

	camIdx := []int{3, 5, 6, 8, 10, 12}
	cpuOpts := cam.Options{Surfaces: []int{4, 6, 7, 9, 11, 13}, ImagePlane: 14,
		Wavelength: 0.00058756, MinAirspace: 1, MaxAirspace: 25, Tolerance: 1e-4, MaxIterations: 50}
	gpuOpts := CamOptions{MinAirspace: 1, MaxAirspace: 25, Tolerance: 1e-2, MaxIterations: 50}

	rng := rand.New(rand.NewSource(5))
	const count = 100
	var cpuOK, gpuOK, bothOK, gpuOnly, cpuOnly int
	for i := 0; i < count; i++ {
		ts := append([]types.Surface{}, baseTypes...)
		// Perturb the whole prescription the way a draw does: curvatures, glass
		// thicknesses and the cam airspaces.
		for k := range ts {
			if ts[k].Curvature != 0 {
				ts[k].Curvature *= 0.7 + rng.Float64()*0.6
			}
			ts[k].Thickness *= 0.6 + rng.Float64()*0.8
		}
		surface.Precompute(ts)
		flat := make([]ParaxialSurface, len(ts))
		for k := range ts {
			n := 1.0
			if ts[k].Material.ND > 0 {
				n = ts[k].Material.ND
			}
			flat[k] = ParaxialSurface{Radius: ts[k].ParaxialRadius, Thickness: ts[k].Thickness, Index: n}
		}
		res, cerr := cam.Solve([]cam.Config{{ID: "wide", Surfaces: ts, TargetEFL: 35}}, gc, cpuOpts)
		cpuConv := cerr == nil && len(res.Configs) == 1 && res.Configs[0].Converged
		g, gerr := dev.Cam([]CamSystem{{Surfaces: flat, Cam: camIdx, Target: 35}}, gpuOpts)
		gpuConv := gerr == nil && len(g) == 1 && g[0].Converged
		switch {
		case cpuConv && gpuConv:
			bothOK++
		case cpuConv:
			cpuOnly++
			t.Logf("case %d: cpu only (gpu res %g)", i, g[0].ResidualEFL)
		case gpuConv:
			gpuOnly++
		}
		if cpuConv {
			cpuOK++
		}
		if gpuConv {
			gpuOK++
		}
		_ = math.Abs
	}
	t.Logf("cpu %d/%d  gpu %d/%d  both %d  cpuOnly %d  gpuOnly %d", cpuOK, count, gpuOK, count, bothOK, cpuOnly, gpuOnly)
	// The screen must never lose a sample the CPU solver would solve: every
	// cpuOnly case is a design the seed would silently drop on the device.
	if cpuOnly != 0 {
		t.Fatalf("%d layouts converged on the CPU but not on the device", cpuOnly)
	}
}
