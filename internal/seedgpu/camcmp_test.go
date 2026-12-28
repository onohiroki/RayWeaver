package seedgpu

import (
	"math"
	"math/rand"
	"os"
	"testing"

	"github.com/onohiroki/rayweaver/internal/cam"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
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

	raw, err := os.ReadFile(zoomFixture)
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

// TestCamKernelKeepsCPUAnswer pins the wiring the seed depends on: the prep
// solves the cam on the CPU, and the screen's kernel re-solves it from that
// answer. The kernel must leave a converged answer alone — the cam is
// underdetermined (two residuals against n airspaces), so a solver that takes
// even one step lands on another member of that family. From the *raw* layout
// the two solvers disagree by 1.65 mm on average (worst 4.9 mm, measured with
// this fixture's perturbation), which is why the prep is the only solver.
func TestCamKernelKeepsCPUAnswer(t *testing.T) {
	dev, err := Open(ModeGPU, false)
	if err != nil {
		t.Skipf("no GPU: %v", err)
	}
	defer dev.Close()

	raw, err := os.ReadFile(zoomFixture)
	if err != nil {
		t.Fatal(err)
	}
	var in types.Input
	if err := yaml.Unmarshal(raw, &in); err != nil {
		t.Fatal(err)
	}
	base := append([]types.Surface{}, in.Configs[0].Surfaces...)
	surface.Precompute(base)
	gc := glass.NewCatalog()
	camIdx := []int{3, 5, 6, 8, 10, 12}
	cpuOpts := cam.Options{Surfaces: []int{4, 6, 7, 9, 11, 13}, ImagePlane: 14,
		Wavelength: 0.00058756, MinAirspace: 1, MaxAirspace: 25, Tolerance: 1e-9, MaxIterations: 50}
	gpuOpts := CamOptions{MinAirspace: 1, MaxAirspace: 25, MaxIterations: 50}

	rng := rand.New(rand.NewSource(5))
	checked := 0
	for i := 0; i < 40; i++ {
		ts := append([]types.Surface{}, base...)
		for k := range ts {
			if ts[k].Curvature != 0 {
				ts[k].Curvature *= 0.7 + rng.Float64()*0.6
			}
			ts[k].Thickness *= 0.6 + rng.Float64()*0.8
		}
		surface.Precompute(ts)
		res, cerr := cam.Solve([]cam.Config{{ID: "wide", Surfaces: ts, TargetEFL: 35}}, gc, cpuOpts)
		if cerr != nil || len(res.Configs) != 1 || !res.Configs[0].Converged {
			continue
		}
		cr := res.Configs[0]
		flat := make([]ParaxialSurface, len(cr.Surfaces))
		for k := range cr.Surfaces {
			n := 1.0
			if cr.Surfaces[k].Material.ND > 0 {
				n = cr.Surfaces[k].Material.ND
			}
			flat[k] = ParaxialSurface{Radius: cr.Surfaces[k].ParaxialRadius, Thickness: cr.Surfaces[k].Thickness, Index: n}
		}
		g, gerr := dev.Cam([]CamSystem{{Surfaces: flat, Cam: camIdx, Target: 35}}, gpuOpts)
		if gerr != nil || len(g) != 1 || !g[0].Converged {
			t.Fatalf("case %d: the kernel lost a layout the CPU solved (%v)", i, gerr)
		}
		if g[0].Iterations != 0 {
			t.Fatalf("case %d: the kernel moved a solved layout (%d iterations)", i, g[0].Iterations)
		}
		for k := range cr.Airspaces {
			if d := math.Abs(cr.Airspaces[k].To - g[0].Airspaces[k]); d > 1e-4 {
				t.Fatalf("case %d: surface %d moved %.3g mm (cpu %.6f, kernel %.6f)",
					i, cr.Airspaces[k].Surface, d, cr.Airspaces[k].To, g[0].Airspaces[k])
			}
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("no converged case")
	}
	t.Logf("kept %d solved layouts unchanged", checked)
}
