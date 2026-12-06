package optimize

import (
	"math"
	"os"
	"testing"

	"github.com/hiroki/rayweaver/internal/dls"
	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/seedgpu"
	"github.com/hiroki/rayweaver/internal/surface"
	"github.com/hiroki/rayweaver/internal/types"
)

// openTestGPU opens the best available WebGPU device, or skips when the host
// has no adapter (CI, headless boxes). The comparison tests are skipped rather
// than failed there: the CPU path is the reference and is always testable.
func openTestGPU(t *testing.T) *seedgpu.Device {
	t.Helper()
	// The comparison tests need a working WebGPU adapter and a healthy platform
	// compiler (Metal's is a separate XPC service that can be unavailable on a
	// headless or restricted host). Keep the default test run free of that
	// dependency; opt in explicitly.
	if os.Getenv("RAYWEAVE_GPU_TESTS") != "1" {
		t.Skip("set RAYWEAVE_GPU_TESTS=1 to run the CPU/GPU comparison tests")
	}
	dev, err := seedgpu.OpenWith(seedgpu.Options{Mode: "auto", AllowSoftware: true})
	if err != nil {
		t.Skipf("no WebGPU device: %v", err)
	}
	if dev.CPU() {
		t.Skip("no GPU adapter")
	}
	t.Cleanup(func() { dev.Close() })
	return dev
}

// compareGridPoints checks the GPU grid against the CPU reference. The GPU
// runs in float32 for exploration only, so the tolerances are loose: a
// mixture of optical scales (millimetres) and a 32-bit mantissa.
func compareGridPoints(t *testing.T, cpu, gpu []dls.IPoint, tolXY, tolOPL float64) {
	t.Helper()
	if len(cpu) != len(gpu) {
		t.Fatalf("point count cpu=%d gpu=%d", len(cpu), len(gpu))
	}
	var nOK, nBad int
	for i := range cpu {
		c, g := cpu[i], gpu[i]
		if c.OK != g.OK {
			if nBad < 5 {
				t.Logf("ray %d ok mismatch cpu=%v gpu=%v cpu=(%.6g,%.6g) gpu=(%.6g,%.6g)", i, c.OK, g.OK, c.X, c.Y, g.X, g.Y)
			}
			nBad++
			continue
		}
		if !c.OK {
			continue
		}
		nOK++
		if math.Abs(c.X-g.X) > tolXY || math.Abs(c.Y-g.Y) > tolXY {
			t.Fatalf("ray %d xy mismatch cpu=(%.9g,%.9g) gpu=(%.9g,%.9g)", i, c.X, c.Y, g.X, g.Y)
		}
		if math.Abs(c.OPL-g.OPL) > tolOPL {
			t.Fatalf("ray %d opl mismatch cpu=%.9g gpu=%.9g diff=%.3g", i, c.OPL, g.OPL, c.OPL-g.OPL)
		}
	}
	if nBad > 0 {
		t.Fatalf("%d/%d rays disagree on OK", nBad, len(cpu))
	}
	if nOK == 0 {
		t.Fatalf("no successful rays compared")
	}
	t.Logf("compared %d successful rays", nOK)
}

const testWavelength = 0.0005875618

func traceBoth(t *testing.T, dev *seedgpu.Device, surfs []types.Surface, stop int, angle float64) (cpu, gpu []dls.IPoint, ok bool) {
	t.Helper()
	surface.Precompute(surfs)
	gc := glass.NewCatalog()
	cfg := config{
		id: "test", surfaces: surfs, stopSurface: stop,
		pupilResolved: true, pupilZ: 0,
		pupilZs: map[float64]float64{angle: 0},
		fields:  []types.FieldItem{{AngleDeg: angle}},
	}
	o := &Optimizer{configs: []config{cfg}, gpuDevice: dev, numRays: 64, apertureMargin: 1.0}
	pupilZ := o.gridCentring(&cfg, appliedPupil{}, angle)
	cpu, _ = dls.TraceFieldGrid(gc, surfs, stop, pupilZ, angle, []float64{0, 1}, testWavelength, 1.0, 64, 0, 1, 0, nil)
	gpu, _, ok = o.gpuTraceFieldGrid(gc, surfs, &cfg, angle, testWavelength, 1.0, 64, 0, 0, nil, types.GridPolar, appliedPupil{})
	return cpu, gpu, ok
}

func TestGPUTraceFieldGridSphereMatchesCPU(t *testing.T) {
	dev := openTestGPU(t)
	surfs := []types.Surface{
		{ID: 1, Type: "sphere", Curvature: 0.02, Thickness: 5, Material: types.Material{ND: 1.5168, VD: 64.17}, Diameter: 50},
		{ID: 2, Type: "sphere", Curvature: -0.01, Thickness: 100, Material: types.Material{}, Diameter: 50},
		{ID: 3, Type: "image", Diameter: 50},
	}
	cpu, gpu, ok := traceBoth(t, dev, surfs, 1, 0)
	if !ok {
		t.Fatalf("gpu trace not used")
	}
	compareGridPoints(t, cpu, gpu, 5e-4, 5e-3)
}

func TestGPUTraceFieldGridOffAxisMatchesCPU(t *testing.T) {
	dev := openTestGPU(t)
	surfs := []types.Surface{
		{ID: 1, Type: "sphere", Curvature: 0.02, Thickness: 5, Material: types.Material{ND: 1.5168, VD: 64.17}, Diameter: 50},
		{ID: 2, Type: "sphere", Curvature: -0.01, Thickness: 100, Material: types.Material{}, Diameter: 50},
		{ID: 3, Type: "image", Diameter: 50},
	}
	cpu, gpu, ok := traceBoth(t, dev, surfs, 1, 10)
	if !ok {
		t.Fatalf("gpu trace not used")
	}
	compareGridPoints(t, cpu, gpu, 2e-3, 2e-2)
}

func TestGPUTraceFieldGridConicAsphereMatchesCPU(t *testing.T) {
	dev := openTestGPU(t)
	surfs := []types.Surface{
		{ID: 1, Type: "asphere_polynomial", Curvature: 0.02, Conic: -0.5, Coefficients: []float64{1e-6, -2e-9}, Thickness: 5, Material: types.Material{ND: 1.5168, VD: 64.17}, Diameter: 50},
		{ID: 2, Type: "sphere", Curvature: -0.01, Thickness: 100, Material: types.Material{}, Diameter: 50},
		{ID: 3, Type: "image", Diameter: 50},
	}
	cpu, gpu, ok := traceBoth(t, dev, surfs, 1, 10)
	if !ok {
		t.Fatalf("gpu trace not used")
	}
	compareGridPoints(t, cpu, gpu, 3e-3, 3e-2)
}
