package seedgpu

import (
	"math"
	"testing"

	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/ray"
	"github.com/hiroki/rayweaver/internal/surface"
	"github.com/hiroki/rayweaver/internal/types"
)

// TestTraceKernelMatchesTheRayEngine is the cross-check the float64 twin cannot
// give: the same rays, traced by internal/ray, must land in the same place. The
// twin mirrors the kernel's arithmetic, so a convention error (a normal sign, a
// sphere centre) would pass it; the engine is the reference.
func TestTraceKernelMatchesTheRayEngine(t *testing.T) {
	dev, err := Open(ModeGPU, false)
	if err != nil {
		t.Skipf("no GPU: %v", err)
	}
	defer dev.Close()

	surfaces := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 1.0 / 50, Thickness: 5, Material: types.Material{ND: 1.5, VD: 60}, Diameter: 200},
		{ID: 2, Type: types.Sphere, Curvature: -1.0 / 100, Thickness: 95, Material: types.Material{}, Diameter: 200},
		{ID: 3, Type: types.Sphere, Thickness: 0, Material: types.Material{}, Diameter: 200},
	}
	surface.Precompute(surfaces)
	sys := TraceSystem{Surfaces: make([]TraceSurface, len(surfaces))}
	for i := range surfaces {
		n := 1.0
		if surfaces[i].Material.ND > 0 {
			n = surfaces[i].Material.ND
		}
		sys.Surfaces[i] = TraceSurface{Radius: surfaces[i].Radius(), Thickness: surfaces[i].Thickness, Index: n}
	}

	const wl = 0.00058756
	const deg = math.Pi / 180
	pupil := TracePupil{Radius: 12}
	sys.Dir = [3]float64{0, math.Sin(7 * deg), math.Cos(7 * deg)}
	sys.PupilZ = -30
	opts := TraceOptions{Pupil: pupil, Rings: 2, Spokes: 8}
	got, err := dev.Trace([]TraceSystem{sys}, opts)
	if err != nil {
		t.Fatalf("Trace: %v", err)
	}

	engine := ray.NewEngine(glass.NewCatalog(), nil)
	idx := map[types.Material]float64{}
	path := []int{0, 1, 2, 3}
	var xs, ys []float64
	heights := make([]float64, len(surfaces))
	for _, off := range gridRayOffsets(opts.Rings, opts.Spokes, pupil) {
		start := types.Ray{
			Wavelength: wl,
			Initial: types.RayState{
				Origin:    types.Vec3{X: off[0], Y: off[1], Z: sys.PupilZ},
				Direction: types.Vec3{X: sys.Dir[0], Y: sys.Dir[1], Z: sys.Dir[2]},
			},
			Path:            path,
			IndexByMaterial: idx,
		}
		tr := engine.TraceRay(start, surfaces, false)
		if tr.Error != "" {
			continue
		}
		for k := 1; k < len(tr.Surfaces); k++ {
			sr := tr.Surfaces[k]
			if sr.SurfaceID < 1 || sr.SurfaceID > len(surfaces) {
				continue
			}
			if h := math.Hypot(sr.Position.X, sr.Position.Y); h > heights[sr.SurfaceID-1] {
				heights[sr.SurfaceID-1] = h
			}
		}
		last := tr.Surfaces[len(tr.Surfaces)-1]
		xs = append(xs, last.Position.X)
		ys = append(ys, last.Position.Y)
	}
	if len(xs) != got[0].Surviving {
		t.Fatalf("surviving: engine %d, gpu %d", len(xs), got[0].Surviving)
	}
	var sx, sy float64
	for i := range xs {
		sx += xs[i]
		sy += ys[i]
	}
	cx, cy := sx/float64(len(xs)), sy/float64(len(ys))
	var sum float64
	for i := range xs {
		sum += (xs[i]-cx)*(xs[i]-cx) + (ys[i]-cy)*(ys[i]-cy)
	}
	wantRMS := math.Sqrt(sum / float64(len(xs)))
	t.Logf("engine rms %.6f heights %v\n gpu  rms %.6f heights %v", wantRMS, heights, got[0].RMS, got[0].Heights)
	if rel := math.Abs(got[0].RMS-wantRMS) / math.Max(wantRMS, 1e-9); rel > 5e-3 {
		t.Fatalf("spot RMS: gpu %.6f, engine %.6f (%.1e relative)", got[0].RMS, wantRMS, rel)
	}
	for k := range heights {
		if math.Abs(got[0].Heights[k]-heights[k]) > 1e-3 {
			t.Fatalf("height at surface %d: gpu %.5f, engine %.5f", k+1, got[0].Heights[k], heights[k])
		}
	}
}
