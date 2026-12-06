package optimize

import (
	"os"
	"sync"
	"testing"

	"github.com/hiroki/rayweaver/internal/dls"
	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/seedgpu"
	"github.com/hiroki/rayweaver/internal/surface"
	"github.com/hiroki/rayweaver/internal/types"
)

// benchSurfaces is a 3-element, 7-surface prescription: enough surfaces that
// the merit trace is a real cost, small enough to stay readable.
func benchSurfaces() []types.Surface {
	g := types.Material{ND: 1.5168, VD: 64.17}
	air := types.Material{}
	s := []types.Surface{
		{ID: 1, Type: "sphere", Curvature: 0.020, Thickness: 6, Material: g, Diameter: 40},
		{ID: 2, Type: "sphere", Curvature: -0.020, Thickness: 2, Material: air, Diameter: 40},
		{ID: 3, Type: "sphere", Curvature: 0.015, Thickness: 5, Material: g, Diameter: 36},
		{ID: 4, Type: "sphere", Curvature: -0.012, Thickness: 3, Material: air, Diameter: 36},
		{ID: 5, Type: "sphere", Curvature: 0.010, Thickness: 4, Material: g, Diameter: 32},
		{ID: 6, Type: "sphere", Curvature: -0.018, Thickness: 60, Material: air, Diameter: 32},
		{ID: 7, Type: "image", Diameter: 32},
	}
	surface.Precompute(s)
	return s
}

// BenchmarkMeritTraceCPU is the reference the GPU must beat: one polar grid,
// traced on the CPU.
func BenchmarkMeritTraceCPU(b *testing.B) {
	gc := glass.NewCatalog()
	surfs := benchSurfaces()
	for _, n := range []int{128, 512} {
		n := n
		b.Run(itoa(n), func(b *testing.B) {
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				dls.TraceFieldGrid(gc, surfs, 3, 0, 0, []float64{0, 1}, 0.00058756, 1.0, n, 0, 1, 0, nil)
			}
		})
	}
}

// BenchmarkMeritTraceCPUBatch9 is the fair CPU comparison for a GPU batch:
// precomputeGrids runs one goroutine per grid, each tracing with workers=1, so
// the wall time is roughly one grid when there are at least as many cores as
// grids.
func BenchmarkMeritTraceCPUBatch9(b *testing.B) {
	gc := glass.NewCatalog()
	surfs := benchSurfaces()
	for _, rays := range []int{128, 512} {
		rays := rays
		b.Run(itoa(rays), func(b *testing.B) {
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				var wg sync.WaitGroup
				for k := 0; k < 9; k++ {
					wg.Add(1)
					go func(k int) {
						defer wg.Done()
						dls.TraceFieldGrid(gc, surfs, 3, 0, float64(k*5), []float64{0, 1}, 0.00058756, 1.0, rays, 0, 1, 0, nil)
					}(k)
				}
				wg.Wait()
			}
		})
	}
}

// BenchmarkMeritTraceGPUBatch traces 9 grids (3 fields x 3 wavelengths) in one
// dispatch, plus the same grid traced alone, so the benchmark shows what
// batching buys.
func BenchmarkMeritTraceGPUBatch(b *testing.B) {
	if os.Getenv("RAYWEAVE_GPU_TESTS") != "1" {
		b.Skip("set RAYWEAVE_GPU_TESTS=1 to benchmark the GPU merit trace")
	}
	dev, err := seedgpu.OpenWith(seedgpu.Options{Mode: "auto", AllowSoftware: true})
	if err != nil || dev.CPU() {
		b.Skip("no GPU adapter")
	}
	defer dev.Close()

	gc := glass.NewCatalog()
	surfs := benchSurfaces()
	wls := []float64{0.0004861, 0.00058756, 0.0006563}
	angles := []float64{0, 10, 20}

	build := func(angle, wl float64) seedgpu.MeritSystem {
		cfg := config{id: "b", surfaces: surfs, stopSurface: 3, pupilResolved: true, pupilZ: 0,
			pupilZs: map[float64]float64{angle: 0}, fields: []types.FieldItem{{AngleDeg: angle}}}
		o := &Optimizer{configs: []config{cfg}, gpuDevice: dev, numRays: 128, apertureMargin: 1.0}
		sys, ok := o.gpuFieldGridInput(gc, surfs, &cfg, angle, wl, 1.0, 128, 0, 0, nil, types.GridPolar, appliedPupil{})
		if !ok {
			b.Fatalf("prepare %v/%v failed", angle, wl)
		}
		return sys
	}
	systems := make([]seedgpu.MeritSystem, 0, len(wls)*len(angles))
	for _, a := range angles {
		for _, w := range wls {
			systems = append(systems, build(a, w))
		}
	}

	// A broken platform compiler (Metal's is a separate XPC service) is an
	// environment problem, not a benchmark failure: skip instead of failing.
	if _, err := dev.TraceMeritBatch(systems, false, false, false); err != nil {
		b.Skipf("GPU merit trace unavailable: %v", err)
	}

	b.Run("batch9", func(b *testing.B) {
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if _, err := dev.TraceMeritBatch(systems, false, false, false); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("single", func(b *testing.B) {
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if _, err := dev.TraceMerit(systems[0].Surfaces, systems[0].Rays, false, false, true); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// BenchmarkMeritTraceGPUCoalesced submits the work a DLS Jacobian sweep
// generates — cols requests of fields grids each — first one request at a time,
// then all requests concurrently. The concurrent run is what the scheduler
// coalesces into one dispatch.
func BenchmarkMeritTraceGPUCoalesced(b *testing.B) {
	if os.Getenv("RAYWEAVE_GPU_TESTS") != "1" {
		b.Skip("set RAYWEAVE_GPU_TESTS=1 to benchmark the GPU merit trace")
	}
	dev, err := seedgpu.OpenWith(seedgpu.Options{Mode: "auto", AllowSoftware: true})
	if err != nil || dev.CPU() {
		b.Skip("no GPU adapter")
	}
	defer dev.Close()

	gc := glass.NewCatalog()
	surfs := benchSurfaces()
	const fields = 4
	const cols = 10
	wls := []float64{0.0004861, 0.00058756, 0.0006563, 0.00058756}
	angles := []float64{0, 5, 10, 14}

	build := func(angle, wl float64) seedgpu.MeritSystem {
		cfg := config{id: "b", surfaces: surfs, stopSurface: 3, pupilResolved: true, pupilZ: 0,
			pupilZs: map[float64]float64{angle: 0}, fields: []types.FieldItem{{AngleDeg: angle}}}
		o := &Optimizer{configs: []config{cfg}, gpuDevice: dev, numRays: 128, apertureMargin: 1.0}
		sys, ok := o.gpuFieldGridInput(gc, surfs, &cfg, angle, wl, 1.0, 128, 0, 0, nil, types.GridPolar, appliedPupil{})
		if !ok {
			b.Fatalf("prepare %v/%v failed", angle, wl)
		}
		return sys
	}
	reqs := make([][]seedgpu.MeritSystem, cols)
	for c := range reqs {
		for f := 0; f < fields; f++ {
			reqs[c] = append(reqs[c], build(angles[f], wls[f]))
		}
	}
	if _, err := dev.TraceMeritBatch(reqs[0], false, false, false); err != nil {
		b.Skipf("GPU merit trace unavailable: %v", err)
	}

	b.Run("sequential", func(b *testing.B) {
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			for c := 0; c < cols; c++ {
				if _, err := dev.TraceMeritBatch(reqs[c], false, false, false); err != nil {
					b.Fatal(err)
				}
			}
		}
	})
	b.Run("concurrent", func(b *testing.B) {
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			var wg sync.WaitGroup
			for c := 0; c < cols; c++ {
				wg.Add(1)
				go func(c int) {
					defer wg.Done()
					if _, err := dev.TraceMeritBatch(reqs[c], false, false, false); err != nil {
						b.Error(err)
					}
				}(c)
			}
			wg.Wait()
		}
	})
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [8]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
