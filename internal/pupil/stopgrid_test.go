package pupil

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/ray"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

// TestStopGridLaunchesAtStopAndKeepsPupilScale pins the two contracts of the
// physical-stop launch: every sample is aimed at the stop clear aperture (so it
// passes the stop), and Sample.PupilX/Y are reported on the entrance-pupil
// ApertureRadius scale rather than in raw stop millimetres.
func TestStopGridLaunchesAtStopAndKeepsPupilScale(t *testing.T) {
	surfaces := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0, Thickness: 10, Material: types.Material{}, Diameter: 10, Role: "stop"},
		{ID: 2, Type: types.Sphere, Curvature: 0, Thickness: 0, Material: types.Material{}, Diameter: 40},
	}
	surface.Precompute(surfaces)
	engine := ray.NewEngine(nil, nil)
	const wl = 0.00058756
	const R = 25.0 // entrance-pupil radius differs from the 5 mm stop radius
	base := LaunchSpec{
		NumRays:        64,
		GridType:       types.GridPolar,
		ApertureRadius: R,
		RayDir:         types.Vec3{Z: 1},
		ZStart:         -100,
		OPLMode:        OPLLaunch,
		StopGrid: &StopGridSpec{
			SurfaceID:  1,
			Surfaces:   surfaces,
			Engine:     engine,
			Wavelength: wl,
		},
	}
	stopSamples := Launch(base)
	plainSpec := base
	plainSpec.StopGrid = nil
	plainSpec.ApertureRadius = 5
	// The plain grid over the stop radius holds the unscaled target coordinates;
	// the stop-grid launch reports them scaled to R.
	plainStop := Launch(plainSpec)
	if len(stopSamples) != len(plainStop) {
		t.Fatalf("stop grid has %d samples, plain stop-radius grid has %d", len(stopSamples), len(plainStop))
	}
	scale := R / 5
	path := []int{0, 1, 2}
	for i, s := range stopSamples {
		wantX, wantY := plainStop[i].PupilX*scale, plainStop[i].PupilY*scale
		if math.Abs(s.PupilX-wantX) > 1e-9 || math.Abs(s.PupilY-wantY) > 1e-9 {
			t.Fatalf("sample %d pupil = (%.6f, %.6f), want stop-radius target scaled to R: (%.6f, %.6f)",
				i, s.PupilX, s.PupilY, wantX, wantY)
		}
		if math.Abs(s.Area-plainStop[i].Area) > 1e-12 {
			t.Errorf("sample %d area = %v, want %v", i, s.Area, plainStop[i].Area)
		}
		tr := engine.TraceRay(types.Ray{
			Wavelength: wl,
			Initial:    types.RayState{Origin: s.Origin, Direction: s.Dir},
			Path:       path,
			Jones:      types.NewCircularJones(true),
			Lenient:    true,
		}, surfaces, false)
		if tr.Error != "" {
			t.Fatalf("sample %d trace failed: %s", i, tr.Error)
		}
		var hit *types.SurfaceResult
		for j := range tr.Surfaces {
			if tr.Surfaces[j].SurfaceID == 1 {
				hit = &tr.Surfaces[j]
				break
			}
		}
		if hit == nil {
			t.Fatalf("sample %d never reached the stop", i)
		}
		if hit.ApertureMargin < -1e-9 {
			t.Errorf("sample %d stop margin = %.3g mm (clipped)", i, hit.ApertureMargin)
		}
		// The actual stop-plane target is the unscaled plain grid coordinate.
		if math.Abs(hit.Position.X-plainStop[i].PupilX) > 1e-6 || math.Abs(hit.Position.Y-plainStop[i].PupilY) > 1e-6 {
			t.Errorf("sample %d hits stop at (%.6f, %.6f), want target (%.6f, %.6f)",
				i, hit.Position.X, hit.Position.Y, plainStop[i].PupilX, plainStop[i].PupilY)
		}
	}
}
