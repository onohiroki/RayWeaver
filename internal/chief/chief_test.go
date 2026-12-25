package chief

import (
	"math"
	"strings"
	"testing"

	"github.com/hiroki/rayweaver/internal/dls"
	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/paraxial"
	"github.com/hiroki/rayweaver/internal/ray"
	"github.com/hiroki/rayweaver/internal/raymath"
	"github.com/hiroki/rayweaver/internal/surface"
	"github.com/hiroki/rayweaver/internal/types"
)

func singletSystem() (types.System, *glass.Catalog) {
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-BK7", ND: 1.5168, VD: 64.17})
	surfaces := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0.01, Thickness: 10.0, Material: types.Material{Key: "N-BK7"}, Diameter: 50.0},
		{ID: 2, Type: types.Sphere, Curvature: -0.01, Thickness: 100.0, Material: types.Material{}, Diameter: 50.0},
	}
	surface.Precompute(surfaces)
	return types.System{Surfaces: surfaces}, gc
}

// vignettedSingletSystem is a singlet whose rear surface has a small clear
// aperture, so fan rays scanned beyond the beam's physical extent are
// vignetted (aperture_stop) and must be dropped from the fan.
func vignettedSingletSystem() (types.System, *glass.Catalog) {
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-BK7", ND: 1.5168, VD: 64.17})
	surfaces := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0.01, Thickness: 10.0, Material: types.Material{Key: "N-BK7"}, Diameter: 50.0},
		{ID: 2, Type: types.Sphere, Curvature: -0.01, Thickness: 100.0, Material: types.Material{}, Diameter: 8.0},
	}
	surface.Precompute(surfaces)
	return types.System{Surfaces: surfaces}, gc
}

func TestGenerateGridPointsPolar(t *testing.T) {
	pts := GenerateGridPoints(7, 10.0, types.GridPolar, 0, 0)
	if len(pts) == 0 {
		t.Error("GenerateGridPoints returned empty slice")
	}
}

func TestGenerateGridPointsSquare(t *testing.T) {
	// numRays=5 → n=2 → 2x2=4 points (all within unit circle)
	pts := GenerateGridPoints(5, 10.0, types.GridSquare, 0, 0)
	if len(pts) != 4 {
		t.Errorf("Square grid (n=5->n=2): got %d points, want 4", len(pts))
	}
	// numRays=20 → n=4 → 4x4=16 points with circle clipping
	pts2 := GenerateGridPoints(20, 10.0, types.GridSquare, 0, 0)
	if len(pts2) == 0 || len(pts2) > 16 {
		t.Errorf("Square grid (n=20->n=4): got %d, want <=16", len(pts2))
	}
}

func TestGenerateGridPointsHex(t *testing.T) {
	pts := GenerateGridPoints(7, 10.0, types.GridHex, 0, 0)
	if len(pts) == 0 {
		t.Error("Hex grid returned empty")
	}
}

func TestComputeSpotStats(t *testing.T) {
	pts := []types.GridPoint{
		{ImageX: float64ptr(1.0), ImageY: float64ptr(0.0), Intensity: 1.0},
		{ImageX: float64ptr(-1.0), ImageY: float64ptr(0.0), Intensity: 1.0},
		{ImageX: float64ptr(0.0), ImageY: float64ptr(1.0), Intensity: 1.0},
		{ImageX: float64ptr(0.0), ImageY: float64ptr(-1.0), Intensity: 1.0},
	}
	stats := computeSpotStats(pts)
	if stats.Centroid.X != 0.0 || stats.Centroid.Y != 0.0 {
		t.Errorf("Centroid = %v, want (0,0)", stats.Centroid)
	}
	if math.Abs(stats.RMS_R-1.0) > 1e-6 {
		t.Errorf("RMS_R = %v, want 1.0", stats.RMS_R)
	}
}

func float64ptr(v float64) *float64 {
	return &v
}

func TestDetermineChiefRaysAngle(t *testing.T) {
	sys, gc := singletSystem()
	pol := types.JonesVector{Ex: complex(1, 0), Ey: complex(0, 1)}
	fields := []types.FieldDef{
		{Angle: 0.0, Direction: []float64{0, 1}},
	}
	results := DetermineChiefRaysGrid(sys, fields, 2, 16, gc, pol, 0.00058756, false, types.GridPolar, nil, nil, nil, nil, 0, 0)
	if len(results) != 1 {
		t.Fatalf("Expected 1 result, got %d", len(results))
	}
	if results[0].FieldAngle != 0.0 {
		t.Errorf("FieldAngle = %v, want 0", results[0].FieldAngle)
	}
}

func TestDetermineChiefRaysImageHeight(t *testing.T) {
	sys, gc := singletSystem()
	pol := types.JonesVector{Ex: complex(1, 0), Ey: complex(0, 1)}
	fields := []types.FieldDef{
		{ImageHeight: 5.0, Direction: []float64{0, 1}},
	}
	results := DetermineChiefRaysGrid(sys, fields, 2, 16, gc, pol, 0.00058756, false, types.GridPolar, nil, nil, nil, nil, 0, 0)
	if len(results) != 1 {
		t.Fatalf("Expected 1 result, got %d", len(results))
	}
	imgY := results[0].ImageHeight.Y
	if imgY < 4.0 || imgY > 6.0 {
		t.Errorf("ImageHeight.Y = %v, want ~5.0", imgY)
	}
}

func TestFindMinApertureRadius(t *testing.T) {
	surfaces := []types.Surface{
		{Diameter: 50.0},
		{Diameter: 0.0},
		{Diameter: 20.0},
	}
	r := surface.MinApertureRadius(surfaces)
	if r != 10.0 {
		t.Errorf("MinApertureRadius = %v, want 10", r)
	}
}

// Test that searchOriginForTarget recovers when an asphere intersection
// fails (returns "ray missed surface" due to NaN sag). The sag function
// for a polynomial asphere with conic=0 returns NaN for h > |R|, which
// causes IntersectAsphere to fail. The walking loop should treat this
// as a clipped signal and continue the search instead of aborting.
func TestSearchOriginForTargetAsphereRecovery(t *testing.T) {
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-BK7", ND: 1.5168, VD: 64.17})
	// Surface 1 is an even asphere (polynomial) with conic=0 and R=50mm.
	// When h > 50mm the sag function returns NaN, causing IntersectAsphere
	// to fail with "ray missed surface". The next surfaces are routine.
	surfaces := []types.Surface{
		{ID: 1, Type: types.AspherePolynomial, Curvature: 0.02, Conic: 0,
			Thickness: 10.0, Material: types.Material{Key: "N-BK7"}, Diameter: 200.0},
		{ID: 2, Type: types.Sphere, Curvature: 0, Thickness: 90.0, Material: types.Material{}, Diameter: 100.0},
		{ID: 3, Type: types.Sphere, Curvature: 0, Thickness: 0, Material: types.Material{}, Diameter: 100.0},
	}
	surface.Precompute(surfaces)
	engine := ray.NewEngine(gc, nil)

	// At 30° field angle, geoEst = -(stopZ - zStart) * tan(30°).
	// stopZ = 10 (surface 2, the smallest diameter), zStart = -100.
	// geoEst = -110 * 0.57735 ≈ -63.5mm, well beyond R=50mm.
	thetaDeg := 30.0
	thetaRad := thetaDeg * math.Pi / 180.0
	rayDir := types.Vec3{X: 0, Y: math.Sin(thetaRad), Z: math.Cos(thetaRad)}.Normalize()

	path := dls.BuildPath(surfaces)
	result := searchOriginForTarget(
		rayDir.Y, rayDir, types.Vec3{Z: -100}, -100.0, 3, 0,
		path, 0.00058756,
		types.JonesVector{Ex: complex(1, 0), Ey: complex(0, 1)},
		engine, surfaces, computeStopZ(surfaces, 3), false,
		func(sr types.SurfaceResult) float64 { return sr.Position.Y },
	)

	// Should find a non-zero origin (the ray must be off-axis)
	geoEst := -(computeStopZ(surfaces, 3) - (-100.0)) * (rayDir.Y / math.Sqrt(1-rayDir.Y*rayDir.Y))
	if math.Abs(result) < 1e-12 || math.Abs(result-geoEst) < 1e-6 {
		t.Errorf("searchOriginForTarget returned %v (geoEst=%v), want a valid recovered origin", result, geoEst)
	}
	// The result should be near the valid sag region boundary (R=50mm)
	// and far from the unverifiable geoEst (≈-63.5mm)
	if math.Abs(result) > 55 || math.Abs(result) < 45 {
		t.Errorf("searchOriginForTarget returned origin=%.1f, expect near R=50mm", result)
	}
}

// Test searchOriginForTarget when the paraxial geoEst estimate causes
// vignetting at a front surface with limited aperture. The old code
// would return geoEst without verifying it works; the new code walks
// outward from geoEst to find a valid anchor, then bisects to the target.
func TestSearchOriginForTargetVignettingRecovery(t *testing.T) {
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-BK7", ND: 1.5168, VD: 64.17})
	// Front surface with moderate curvature and limited aperture that causes
	// the paraxial geoEst to clip, while a nearby origin works.
	surfaces := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0.02, Thickness: 10.0, Material: types.Material{Key: "N-BK7"}, Diameter: 30.0},
		{ID: 2, Type: types.Sphere, Curvature: 0, Thickness: 40.0, Material: types.Material{}, Diameter: 30.0},
		{ID: 3, Type: types.Sphere, Curvature: 0, Thickness: 0, Material: types.Material{}, Diameter: 20.0},
	}
	surface.Precompute(surfaces)
	engine := ray.NewEngine(gc, nil)

	thetaDeg := 8.0
	thetaRad := thetaDeg * math.Pi / 180.0
	rayDir := types.Vec3{X: 0, Y: math.Sin(thetaRad), Z: math.Cos(thetaRad)}.Normalize()

	// For this system: stopZ = z of surface 3 (semi=10, the smallest)
	stopZ := computeStopZ(surfaces, 3)
	tanComp := rayDir.Y / math.Sqrt(1-rayDir.Y*rayDir.Y)
	geoEst := -(stopZ - (-100.0)) * tanComp

	// At 8° with stopZ=50, geoEst = -150*0.1405 = -21.08
	// At surface 1 (z=0): Y = -21.08 + 100*0.1405 = -7.03mm
	// Semi of surface 1 = 15mm → OK.

	// But we need the search to find an origin that gives Y=0 at the stop (surface 3).
	// Test the function and verify the result is reasonable.
	result := searchOriginForTarget(rayDir.Y, rayDir, types.Vec3{Z: -100}, -100.0, 3, 0,
		dls.BuildPath(surfaces), 0.00058756,
		types.JonesVector{Ex: complex(1, 0), Ey: complex(0, 1)},
		engine, surfaces, computeStopZ(surfaces, 3), false,
		func(sr types.SurfaceResult) float64 { return sr.Position.Y })

	// The result should be non-zero (since the ray has a non-zero field angle)
	if math.Abs(result) < 1e-12 {
		t.Errorf("searchOriginForTarget returned 0, want non-zero (geoEst=%v)", geoEst)
	}

	// Verify the result actually works: trace the ray and check Y at surface 3 ≈ 0
	orig := types.Vec3{X: 0, Y: result, Z: -100.0}
	r := types.Ray{
		Wavelength: 0.00058756,
		Initial:    types.RayState{Origin: orig, Direction: rayDir},
		Path:       dls.BuildPath(surfaces),
		Jones:      types.JonesVector{Ex: complex(1, 0), Ey: complex(0, 1)},
	}
	traceResult := engine.TraceRay(r, surfaces, false)
	if traceResult.Error != "" {
		t.Errorf("Ray from search result failed: %s", traceResult.Error)
	} else {
		found := false
		for _, sr := range traceResult.Surfaces {
			if sr.SurfaceID == 3 {
				if math.Abs(sr.Position.Y) > 0.5 {
					t.Errorf("Y at target from result origin = %v, want ≈ 0", sr.Position.Y)
				}
				found = true
				break
			}
		}
		if !found {
			t.Error("Target surface not found in trace result")
		}
	}
}

// Test that DetermineChiefRaysGrid with image_height + pass_through
// produces non-zero field_angle values for off-axis fields, and that
// field_angles are monotonically increasing with image height.
func TestDetermineChiefRaysImageHeightWithPassThrough(t *testing.T) {
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-BK7", ND: 1.5168, VD: 64.17})
	surfaces := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0.01, Thickness: 10.0, Material: types.Material{Key: "N-BK7"}, Diameter: 50.0},
		{ID: 2, Type: types.Sphere, Curvature: -0.01, Thickness: 50.0, Material: types.Material{}, Diameter: 50.0},
		{ID: 3, Type: types.Sphere, Curvature: 0, Thickness: 0, Material: types.Material{}, Diameter: 20.0},
	}
	surface.Precompute(surfaces)
	sys := types.System{Surfaces: surfaces}
	pol := types.JonesVector{Ex: complex(1, 0), Ey: complex(0, 1)}
	pt := &types.PassThroughTarget{
		Surface:    3,
		Coordinate: types.Vec3{Y: 0},
		Variable:   "origin",
	}
	fields := []types.FieldDef{
		{ImageHeight: 0.0, Direction: []float64{0, 1}},
		{ImageHeight: 5.0, Direction: []float64{0, 1}},
	}
	results := DetermineChiefRaysGrid(sys, fields, 3, 16, gc, pol, 0.00058756,
		false, types.GridPolar, pt, nil, nil, nil, 0, 0)
	if len(results) != 2 {
		t.Fatalf("Expected 2 results, got %d", len(results))
	}
	if results[0].FieldAngle != 0.0 {
		t.Errorf("On-axis field_angle = %v, want 0", results[0].FieldAngle)
	}
	if results[1].FieldAngle <= 0 {
		t.Errorf("Off-axis field_angle = %v, want > 0", results[1].FieldAngle)
	}
}

// TestFieldExplicitPath verifies that a field's `path` is honored: a valid
// fold path is prepended with the implicit object plane and traces to the
// image, while a path that stops at the mirror (no reflection back to the
// image) leaves the grid points un-traced.
func TestFieldExplicitPath(t *testing.T) {
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-BK7", ND: 1.5168, VD: 64.17})
	surfaces := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0, Thickness: 1000.0, Material: types.Material{}, Diameter: 200.0},
		{ID: 2, Type: types.Sphere, Curvature: 1.0 / 1000.0, Thickness: 480.0, Material: types.Material{}, Diameter: 300.0, Reflect: true,
			Decenter: []types.DecenterStep{{Tilt: types.Vec3{Y: 180}, Scope: types.ScopeBoth}}},
		{ID: 3, Type: types.Sphere, Curvature: 0, Thickness: 20.0, Material: types.Material{}, Diameter: 60.0},
		{ID: 4, Type: types.Sphere, Curvature: 0, Thickness: 0, Material: types.Material{}, Diameter: 50.0},
	}
	surface.Precompute(surfaces)
	sys := types.System{Surfaces: surfaces}
	pol := types.JonesVector{Ex: complex(1, 0), Ey: complex(0, 1)}

	// Valid explicit path (no leading object-plane 0; the code prepends it).
	fields := []types.FieldDef{
		{Angle: 0, Direction: []float64{0, 1}, Path: []int{1, 2, 3, 4}},
	}
	results := DetermineChiefRaysGrid(sys, fields, 4, 16, gc, pol, 0.00058756, false, types.GridPolar, nil, nil, nil, nil, 0, 0)
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}
	gotPath := results[0].ChiefRay.Path
	wantPath := []int{0, 1, 2, 3, 4}
	if len(gotPath) != len(wantPath) {
		t.Fatalf("chief ray path = %v, want %v", gotPath, wantPath)
	}
	for i := range wantPath {
		if gotPath[i] != wantPath[i] {
			t.Fatalf("chief ray path = %v, want %v", gotPath, wantPath)
		}
	}
	// All on-axis grid points must reach the image plane.
	for _, gp := range results[0].GridPoints {
		if gp.ImageX == nil || gp.ImageY == nil {
			t.Errorf("on-axis grid point not traced: pupil=(%.1f,%.1f)", gp.PupilX, gp.PupilY)
		}
	}

	// A path that stops at the mirror cannot return to the image: the grid
	// points must fail to trace.
	badFields := []types.FieldDef{
		{Angle: 0, Direction: []float64{0, 1}, Path: []int{0, 1, 2}},
	}
	bad := DetermineChiefRaysGrid(sys, badFields, 4, 16, gc, pol, 0.00058756, false, types.GridPolar, nil, nil, nil, nil, 0, 0)
	if len(bad) != 1 {
		t.Fatalf("expected 1 bad result, got %d", len(bad))
	}
	traced := 0
	for _, gp := range bad[0].GridPoints {
		if gp.ImageX != nil && gp.ImageY != nil {
			traced++
		}
	}
	if traced != 0 {
		t.Errorf("bad path traced %d/%d grid points, want 0 (image unreachable)", traced, len(bad[0].GridPoints))
	}
}

func TestComputeRayFanAngleMapping(t *testing.T) {
	sys, gc := singletSystem()
	engine := ray.NewEngine(gc, nil)
	pol := types.JonesVector{Ex: complex(1, 0), Ey: complex(0, 1)}
	origin := types.Vec3{X: 0, Y: 0, Z: -100}
	dir := types.Vec3{X: 0, Y: 0, Z: 1}

	fan := computeRayFan(engine, sys, dls.BuildPath(sys.Surfaces), origin, dir, 2, pol, 0.00058756, 10.0, 0.0, []float64{0, 90, 45}, 8)
	if fan == nil {
		t.Fatal("computeRayFan returned nil")
	}
	if len(fan.Meridional) == 0 {
		t.Error("expected meridional (90deg) fan points")
	}
	if len(fan.Sagittal) == 0 {
		t.Error("expected sagittal (0deg) fan points")
	}
	if len(fan.Rotated) != 1 {
		t.Fatalf("expected 1 rotated fan, got %d", len(fan.Rotated))
	}
	if math.Abs(fan.Rotated[0].AngleDeg-45) > 1e-9 {
		t.Errorf("rotated angle = %v, want 45", fan.Rotated[0].AngleDeg)
	}
	if len(fan.Rotated[0].Points) == 0 {
		t.Error("expected rotated fan points")
	}
	// Each point must carry a full traced path for lens rendering.
	for _, fp := range fan.Meridional {
		if len(fp.Path) < 2 {
			t.Errorf("meridional fan point has no traced path (surfaces=%d)", len(fp.Path))
		}
	}
}

func TestChiefMultiWavelengthRayFan(t *testing.T) {
	sys, gc := singletSystem()
	pol := types.JonesVector{Ex: complex(1, 0), Ey: complex(0, 1)}
	fields := []types.FieldDef{{Angle: 0, Direction: []float64{0, 1}}}
	fanCfg := &types.RayFanConfig{Angles: []float64{0, 90}, NumRays: 8}
	wavelengths := []float64{0.00065627, 0.00048613, 0.00058756}
	results := DetermineChiefRaysGrid(sys, fields, 2, 16, gc, pol, 0.00058756, false, types.GridPolar, nil, fanCfg, wavelengths, nil, 0, 0)
	if len(results) != 1 || results[0].RayFan == nil {
		t.Fatalf("multi-wavelength chief returned no fan: %+v", results)
	}
	rf := results[0].RayFan
	if len(rf.Meridional) == 0 || len(rf.Sagittal) == 0 {
		t.Fatal("reference fan is empty")
	}
	if len(rf.Wavelengths) != 3 {
		t.Fatalf("ray_fan.wavelengths = %d, want 3", len(rf.Wavelengths))
	}
	want := []float64{0.00048613, 0.00058756, 0.00065627}
	for i, wl := range want {
		w := rf.Wavelengths[i]
		if math.Abs(w.Value-wl) > 1e-12 {
			t.Errorf("wavelength %d = %v, want %v", i, w.Value, wl)
		}
		if len(w.Meridional) == 0 || len(w.Sagittal) == 0 {
			t.Errorf("wavelength %v has no fan data", w.Value)
		}
	}
}

func TestComputeRayFanDefaultBothPlanes(t *testing.T) {
	sys, gc := singletSystem()
	engine := ray.NewEngine(gc, nil)
	pol := types.JonesVector{Ex: complex(1, 0), Ey: complex(0, 1)}
	origin := types.Vec3{X: 0, Y: 0, Z: -100}
	dir := types.Vec3{X: 0, Y: 0, Z: 1}

	// On-axis field still produces both planes under the default config.
	fan := computeRayFan(engine, sys, dls.BuildPath(sys.Surfaces), origin, dir, 2, pol, 0.00058756, 10.0, 0.0, []float64{0, 90}, 8)
	if len(fan.Meridional) == 0 || len(fan.Sagittal) == 0 {
		t.Error("default config must produce both meridional and sagittal for all fields")
	}
}

func TestComputeRayFanDropsVignettedRays(t *testing.T) {
	sys, gc := vignettedSingletSystem()
	engine := ray.NewEngine(gc, nil)
	pol := types.JonesVector{Ex: complex(1, 0), Ey: complex(0, 1)}
	origin := types.Vec3{X: 0, Y: 0, Z: -100}
	dir := types.Vec3{X: 0, Y: 0, Z: 1}

	// The fan scans ±apertureRadius (10 mm) but the rear surface's clear
	// aperture is only 8 mm: outer samples are vignetted and must be dropped.
	fan := computeRayFan(engine, sys, dls.BuildPath(sys.Surfaces), origin, dir, 2, pol, 0.00058756, 10.0, -100.0, []float64{0, 90}, 16)
	if fan == nil {
		t.Fatal("computeRayFan returned nil")
	}
	if len(fan.Meridional) == 0 {
		t.Fatal("expected some meridional fan points to survive")
	}
	if len(fan.Meridional) >= 16 || len(fan.Sagittal) >= 16 {
		t.Errorf("vignetted fan rays were not dropped: meridional=%d, sagittal=%d (want < 16)",
			len(fan.Meridional), len(fan.Sagittal))
	}
	// Every surviving point must have traced cleanly through the system.
	for _, fp := range fan.Meridional {
		if len(fp.Path) < 2 {
			t.Errorf("meridional fan point has no traced path (surfaces=%d)", len(fp.Path))
		}
		for _, sr := range fp.Path {
			if sr.ErrorCode != "" {
				t.Errorf("vignetted meridional fan point kept with error %q at surface %d (py=%v)",
					sr.ErrorCode, sr.SurfaceID, fp.PupilY)
			}
		}
	}
	for _, fp := range fan.Sagittal {
		for _, sr := range fp.Path {
			if sr.ErrorCode != "" {
				t.Errorf("vignetted sagittal fan point kept with error %q at surface %d (px=%v)",
					sr.ErrorCode, sr.SurfaceID, fp.PupilX)
			}
		}
	}
}

func TestLongitudinalAberration(t *testing.T) {
	cases := []struct {
		name string
		sr   types.SurfaceResult
		cosA float64
		sinA float64
		want float64
	}{
		{
			name: "meridional Y crossing",
			sr:   types.SurfaceResult{Position: types.Vec3{X: 0, Y: 1, Z: 100}, Direction: types.Vec3{X: 0, Y: -0.5, Z: 0.866}},
			cosA: 0, sinA: 1,
			want: 100 + (1/0.5)*0.866 - 100, // t = -1/-0.5 = 2; z = 100+2*0.866
		},
		{
			name: "sagittal X crossing",
			sr:   types.SurfaceResult{Position: types.Vec3{X: -2, Y: 0, Z: 50}, Direction: types.Vec3{X: 0.3, Y: 0, Z: 0.954}},
			cosA: 1, sinA: 0,
			want: 50 + (2/0.3)*0.954 - 50, // t = 2/0.3; z = 50 + t*0.954
		},
		{
			name: "degenerate parallel direction",
			sr:   types.SurfaceResult{Position: types.Vec3{X: 0, Y: 1, Z: 100}, Direction: types.Vec3{X: 0, Y: 0, Z: 1}},
			cosA: 0, sinA: 1,
			want: 0,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := longitudinalAberration(c.sr, c.cosA, c.sinA)
			if math.Abs(got-c.want) > 1e-9 {
				t.Errorf("longitudinalAberration = %v, want %v", got, c.want)
			}
		})
	}
}

// TestBackwardChiefObjectPoint verifies the finite-conjugate (object-height)
// backward construction: the forward chief ray from the object point must pass
// through the stop centre.
func TestBackwardChiefObjectPoint(t *testing.T) {
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-BK7", ND: 1.5168, VD: 64.17})
	surfaces := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0.02, Thickness: 5.0, Material: types.Material{Key: "N-BK7"}, Diameter: 50.0},
		{ID: 2, Type: types.Sphere, Curvature: 0, Thickness: 20.0, Material: types.Material{}, Diameter: 50.0},
		{ID: 3, Type: types.Sphere, Curvature: 0, Thickness: 0, Material: types.Material{}, Diameter: 10.0},
	}
	surface.Precompute(surfaces)
	e := ray.NewEngine(gc, nil)
	path := []int{0, 1, 2, 3}
	const wl = 0.00058756
	const objectZ = -100.0

	for _, h := range []float64{3.0, 5.0, -4.0} {
		op, dir, ok := backwardChiefObjectPoint(e, surfaces, path, 3, types.Vec3{}, h, 0, 1, objectZ, wl)
		if !ok {
			t.Fatalf("h=%v: backwardChiefObjectPoint failed", h)
		}
		if math.Abs(op.Y-h) > 1e-9 || op.Z != objectZ {
			t.Errorf("h=%v: object point = (%v,%v,%v), want Y=%v Z=%v", h, op.X, op.Y, op.Z, h, objectZ)
		}
		fwd := types.Ray{
			Wavelength: wl,
			Initial:    types.RayState{Origin: op, Direction: dir},
			Path:       path,
			Jones:      types.NewCircularJones(true),
		}
		res := e.TraceRay(fwd, surfaces, false)
		if res.Error != "" {
			t.Fatalf("h=%v: forward ray failed: %v", h, res.Error)
		}
		var stopHit *types.SurfaceResult
		for i := range res.Surfaces {
			if res.Surfaces[i].SurfaceID == 3 {
				stopHit = &res.Surfaces[i]
			}
		}
		if stopHit == nil {
			t.Fatalf("h=%v: no stop hit", h)
		}
		if dist := math.Hypot(stopHit.Position.X, stopHit.Position.Y); dist > 1e-3 {
			t.Errorf("h=%v: stop miss %v mm", h, dist)
		}
	}
}

// TestAngleGridOriginsOnWavefront verifies that an off-axis angle field's pupil
// grid rays launch from a common wavefront plane (perpendicular to the ray
// direction), so the OPL carries no launch-geometry tilt. Every grid origin
// must satisfy (origin - gridCentre)·rayDir == 0 within tolerance, and the
// chief ray (through the grid centre) must pass through the entrance-pupil
// centre.
func TestAngleGridOriginsOnWavefront(t *testing.T) {
	sys, gc := singletSystem()
	pol := types.JonesVector{Ex: complex(1, 0), Ey: complex(0, 1)}
	fields := []types.FieldDef{
		{Angle: 20.0, Direction: []float64{0, 1}},
	}
	results := DetermineChiefRaysGrid(sys, fields, 2, 64, gc, pol, 0.00058756, false, types.GridPolar, nil, nil, nil, nil, 0, 0)
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}
	grid := results[0].GridPoints
	if len(grid) == 0 {
		t.Fatal("no grid points")
	}

	// The grid centre is where the chief ray starts; recompute it via the same
	// geometry used at trace time: the entrance-pupil centre on the optical
	// axis and the field direction.
	rayDir := results[0].ChiefRay.Initial.Direction
	pupilZ := results[0].EntrancePupil.Center.Z
	zStart := -100.0
	gcpt := raymath.WavefrontGridCenter(types.Vec3{Z: pupilZ}, rayDir, zStart)

	// All origins must lie on the wavefront plane through the grid centre.
	// Origins that failed to trace (ImageX == nil) carry an ErrorCode and may
	// have a zeroed Origin, so only check rays that actually traced.
	traced := 0
	for _, gp := range grid {
		if gp.ImageX == nil {
			continue
		}
		traced++
		d := gp.Origin.Subtract(gcpt).Dot(rayDir)
		if math.Abs(d) > 1e-6 {
			t.Fatalf("origin %v not on wavefront through %v: (origin-c)·dir = %v",
				gp.Origin, gcpt, d)
		}
	}
	if traced == 0 {
		t.Fatal("no rays traced")
	}

	// The chief ray (from the grid centre) must reach the reference surface
	// (image plane, surface 2 in the singlet) — i.e. the grid is correctly
	// centred on the entrance pupil.
	if results[0].ImageHeight.Y == 0 {
		t.Error("chief ray image height is zero; grid not centred on pupil")
	}
}

// TestVignettingClipsGrid verifies that a field's vignetting ellipse drops
// pupil samples outside it, shrinking the traced grid and shifting the chief
// ray to the vignetted-pupil centroid.
func TestVignettingClipsGrid(t *testing.T) {
	sys, gc := singletSystem()
	pol := types.JonesVector{Ex: complex(1, 0), Ey: complex(0, 1)}

	full := []types.FieldDef{
		{Angle: 0.0, Direction: []float64{0, 1}},
	}
	fullRes := DetermineChiefRaysGrid(sys, full, 2, 64, gc, pol, 0.00058756, false, types.GridPolar, nil, nil, nil, nil, 0, 0)

	// Clip the pupil to a small central disk: heavy Y compression.
	clip := &types.VignettingDef{CompressionX: 0.7, CompressionY: 0.7}
	vig := []types.FieldDef{
		{Angle: 0.0, Direction: []float64{0, 1}, Vignetting: clip},
	}
	vigRes := DetermineChiefRaysGrid(sys, vig, 2, 64, gc, pol, 0.00058756, false, types.GridPolar, nil, nil, nil, nil, 0, 0)

	if len(fullRes) != 1 || len(vigRes) != 1 {
		t.Fatalf("expected 1 result each, got %d/%d", len(fullRes), len(vigRes))
	}
	nFull := countTraced(fullRes[0].GridPoints)
	nVig := countTraced(vigRes[0].GridPoints)
	if nVig >= nFull {
		t.Errorf("vignetted grid (%d traced) not smaller than full grid (%d)", nVig, nFull)
	}
	if nVig == 0 {
		t.Fatal("vignetted grid traced nothing")
	}

	// Every vignetted sample must lie inside the clip ellipse.
	ep := vigRes[0].EntrancePupil
	if ep == nil || ep.Radius <= 0 {
		t.Fatal("no entrance pupil for vignetted field")
	}
	for _, gp := range vigRes[0].GridPoints {
		if gp.ImageX == nil {
			continue
		}
		dx := gp.PupilX - ep.Center.X
		dy := gp.PupilY - ep.Center.Y
		if !clip.Contains(dx, dy, ep.Radius) {
			t.Errorf("vignetted sample (%g,%g) outside clip ellipse (R=%g)", dx, dy, ep.Radius)
		}
	}
}

func countTraced(pts []types.GridPoint) int {
	n := 0
	for _, gp := range pts {
		if gp.ImageX != nil {
			n++
		}
	}
	return n
}

// passThroughTripletSystem is a weak three-surface singlet (R≈333 on both
// lens surfaces) whose plane surface 3 is the reference surface and surface 2
// the stop. The weakness keeps the through-stop backward construction reachable
// up to ~20° field angle, so the pass-through tests exercise the backward path
// rather than its forward fallback.
func passThroughTripletSystem() (types.System, *glass.Catalog) {
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-BK7", ND: 1.5168, VD: 64.17})
	surfaces := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0.003, Thickness: 10.0, Material: types.Material{Key: "N-BK7"}, Diameter: 100.0},
		{ID: 2, Type: types.Sphere, Curvature: -0.003, Thickness: 80.0, Material: types.Material{}, Diameter: 100.0},
		{ID: 3, Type: types.Sphere, Curvature: 0, Thickness: 0, Material: types.Material{}, Diameter: 40.0},
	}
	surface.Precompute(surfaces)
	return types.System{Surfaces: surfaces}, gc
}

// TestSearchBackwardTangentSigned verifies the signed handling of negative
// field angles in the through-stop backward search. The forward chief ray is
// the negated backward-emergent direction, so u carries the opposite sign of
// the emergent forward field angle: a positive target must be found with
// negative u and a negative target with positive u, and the resulting emergent
// forward angle must equal the (signed) target. Mirror-symmetric targets must
// give mirror-symmetric |u|.
func TestSearchBackwardTangentSigned(t *testing.T) {
	sys, gc := passThroughTripletSystem()
	e := ray.NewEngine(gc, nil)
	const wl = 0.00058756

	stopCenter, frontSeq, ok := backwardFrontSetup(sys.Surfaces, 2, types.Vec3{})
	if !ok {
		t.Fatal("backwardFrontSetup failed for the test system")
	}

	forwardAngle := func(u float64, isX bool) (float64, bool) {
		dir := types.Vec3{X: 0, Y: 0, Z: -1}
		if isX {
			dir.X = u
		} else {
			dir.Y = u
		}
		_, emDir, ok := e.TraceBackward(sys.Surfaces, frontSeq, stopCenter, dir, wl)
		if !ok {
			return 0, false
		}
		if isX {
			return raymath.RadToDeg(math.Atan2(-emDir.X, math.Abs(emDir.Z))), true
		}
		return raymath.RadToDeg(math.Atan2(-emDir.Y, math.Abs(emDir.Z))), true
	}

	cases := []struct {
		isX bool
		deg float64
	}{
		{false, 10}, {false, -10}, {false, 20}, {false, -20},
		{true, 10}, {true, -10},
		{false, 0}, {false, -1e-15},
	}
	for _, tc := range cases {
		u, ok := searchBackwardTangent(e, sys.Surfaces, frontSeq, stopCenter,
			raymath.DegToRad(tc.deg), tc.isX, wl)
		if !ok {
			t.Errorf("isX=%v deg=%v: searchBackwardTangent failed", tc.isX, tc.deg)
			continue
		}
		if math.Abs(tc.deg) < 1e-12 {
			if u != 0 {
				t.Errorf("isX=%v deg=%v: u = %v, want 0", tc.isX, tc.deg, u)
			}
			continue
		}
		if (u > 0) == (tc.deg > 0) {
			t.Errorf("isX=%v deg=%v: u = %v, want the sign opposite to the target", tc.isX, tc.deg, u)
		}
		got, ok := forwardAngle(u, tc.isX)
		if !ok {
			t.Errorf("isX=%v deg=%v: forward trace of u=%v failed", tc.isX, tc.deg, u)
			continue
		}
		if math.Abs(got-tc.deg) > 1e-6 {
			t.Errorf("isX=%v deg=%v: emergent forward angle = %v, want %v", tc.isX, tc.deg, got, tc.deg)
		}
	}

	uPos, _ := searchBackwardTangent(e, sys.Surfaces, frontSeq, stopCenter, raymath.DegToRad(10), false, wl)
	uNeg, _ := searchBackwardTangent(e, sys.Surfaces, frontSeq, stopCenter, raymath.DegToRad(-10), false, wl)
	if math.Abs(uPos+uNeg) > 1e-6 {
		t.Errorf("u(+10)=%v u(-10)=%v, want mirror (±same |u|)", uPos, uNeg)
	}
}

// TestDetermineChiefRaysGridNegativeAnglePassThrough verifies that negative
// field angles with pass_through are not collapsed to the on-axis ray: the
// +10° and -10° chief rays must be mirror images with the correct signed
// object-space direction and each must close through the stop centre.
func TestDetermineChiefRaysGridNegativeAnglePassThrough(t *testing.T) {
	sys, gc := passThroughTripletSystem()
	e := ray.NewEngine(gc, nil)
	pol := types.JonesVector{Ex: complex(1, 0), Ey: complex(0, 1)}
	pt := &types.PassThroughTarget{Surface: 2, Coordinate: types.Vec3{}}

	fields := []types.FieldDef{
		{Angle: 10, Direction: []float64{0, 1}},
		{Angle: -10, Direction: []float64{0, 1}},
	}
	results := DetermineChiefRaysGrid(sys, fields, 3, 64, gc, pol, 0.00058756,
		false, types.GridPolar, pt, nil, nil, nil, 0, 0)
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}

	want := []float64{math.Sin(raymath.DegToRad(10)), -math.Sin(raymath.DegToRad(10))}
	for i, cr := range []types.Ray{results[0].ChiefRay, results[1].ChiefRay} {
		if math.Abs(cr.Initial.Direction.Y-want[i]) > 1e-6 {
			t.Errorf("field_angle=%v: dirY = %v, want %v", results[i].FieldAngle, cr.Initial.Direction.Y, want[i])
		}
		if cr.Initial.Direction.Y == 0 {
			t.Errorf("field_angle=%v: chief ray collapsed to on-axis", results[i].FieldAngle)
		}
		tr := e.TraceRay(cr, sys.Surfaces, false)
		if tr.Error != "" {
			t.Errorf("field_angle=%v: chief ray failed: %v", results[i].FieldAngle, tr.Error)
			continue
		}
		var stopHit *types.SurfaceResult
		for j := range tr.Surfaces {
			if tr.Surfaces[j].SurfaceID == 2 {
				stopHit = &tr.Surfaces[j]
			}
		}
		if stopHit == nil {
			t.Errorf("field_angle=%v: no stop hit", results[i].FieldAngle)
			continue
		}
		if dist := math.Hypot(stopHit.Position.X, stopHit.Position.Y); dist > 1e-3 {
			t.Errorf("field_angle=%v: stop miss %v mm", results[i].FieldAngle, dist)
		}
	}

	// The two fields must land on mirror-symmetric sides of the reference plane.
	if results[0].SpotStats == nil || results[1].SpotStats == nil {
		t.Fatal("missing spot stats")
	}
	y0, y1 := results[0].SpotStats.Centroid.Y, results[1].SpotStats.Centroid.Y
	if y0*y1 >= 0 {
		t.Errorf("spot centroid Y = %v/%v, want opposite signs", y0, y1)
	}
	if math.Abs(y0+y1) > 1e-6 {
		t.Errorf("spot centroid Y = %v/%v, want mirror", y0, y1)
	}
}

// TestDetermineChiefRaysGridNegativeImageHeight verifies that a negative
// image_height is not collapsed to the on-axis ray: the recovered field angles
// must carry the sign of the requested height and the chief rays must be mirror
// images closing through the stop centre.
func TestDetermineChiefRaysGridNegativeImageHeight(t *testing.T) {
	sys, gc := passThroughTripletSystem()
	e := ray.NewEngine(gc, nil)
	pol := types.JonesVector{Ex: complex(1, 0), Ey: complex(0, 1)}
	pt := &types.PassThroughTarget{Surface: 2, Coordinate: types.Vec3{}}

	fields := []types.FieldDef{
		{ImageHeight: 5, Direction: []float64{0, 1}},
		{ImageHeight: -5, Direction: []float64{0, 1}},
	}
	results := DetermineChiefRaysGrid(sys, fields, 3, 64, gc, pol, 0.00058756,
		false, types.GridPolar, pt, nil, nil, nil, 0, 0)
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}

	a0, a1 := results[0].FieldAngle, results[1].FieldAngle
	if a0 <= 0 || a1 >= 0 {
		t.Errorf("field angles = %v/%v, want opposite signs for +5/-5 image heights", a0, a1)
	}
	if math.Abs(a0+a1) > 0.5 {
		t.Errorf("field angles = %v/%v, want mirror magnitudes", a0, a1)
	}
	if math.Abs(results[0].ChiefRay.Initial.Direction.Y+results[1].ChiefRay.Initial.Direction.Y) > 1e-6 {
		t.Errorf("chief ray dirY = %v/%v, want mirror",
			results[0].ChiefRay.Initial.Direction.Y, results[1].ChiefRay.Initial.Direction.Y)
	}
	for i, cr := range []types.Ray{results[0].ChiefRay, results[1].ChiefRay} {
		tr := e.TraceRay(cr, sys.Surfaces, false)
		if tr.Error != "" {
			t.Errorf("field %v: chief ray failed: %v", results[i].FieldAngle, tr.Error)
			continue
		}
		var ref *types.SurfaceResult
		for j := range tr.Surfaces {
			if tr.Surfaces[j].SurfaceID == 3 {
				ref = &tr.Surfaces[j]
			}
		}
		if ref == nil {
			t.Errorf("field %v: no reference-surface hit", results[i].FieldAngle)
			continue
		}
		wantY := []float64{5, -5}[i]
		if math.Abs(ref.Position.Y-wantY) > 0.05 {
			t.Errorf("field %v: chief ray Y at reference = %v, want %v", results[i].FieldAngle, ref.Position.Y, wantY)
		}
	}
}

// TestProbeAxisCrossing verifies the low-angle probe finds the aperture as the
// Z where its centroid chief ray crosses the optical axis, and that a lone
// field driven through the same geometry reports the same aperture on its
// entrance pupil (integration consistency with the run's own seed).
func TestProbeAxisCrossing(t *testing.T) {
	sys, gc := singletSystem()
	pol := types.NewCircularJones(true)
	const wl = 0.00058756
	engine := ray.NewEngine(gc, nil)
	apertureRadius := dls.ApertureRadiusForGrid(sys.Surfaces, 0, wl, gc, 1.0, 0)
	if apertureRadius <= 0 {
		t.Fatal("no aperture radius for singlet")
	}
	// Use the same seed the dynamic pipeline uses so the probe result and the
	// integrated single-field run agree.
	seedZ := seedPupilZs(sys, []types.FieldDef{{Angle: 1.0, Direction: []float64{0, 1}}}, wl, gc)[0]
	probeZ, ok := probePupilZ(sys, engine, 2, 64, apertureRadius, pol, wl, types.GridPolar, seedZ, 0, 0)
	if !ok {
		t.Fatal("probePupilZ failed for singlet")
	}
	zLo, zHi, _ := surfaceZRange(sys.Surfaces)
	if probeZ < zLo-1 || probeZ > zHi+1 {
		t.Fatalf("probeZ = %v, want within the lens window [%v,%v]", probeZ, zLo, zHi)
	}

	// Integration: a lone 1° field drives the grid through the same axis
	// crossing, so its entrance-pupil Z must match the probe's within tolerance.
	one := DetermineChiefRaysGrid(sys, []types.FieldDef{{Angle: 1.0, Direction: []float64{0, 1}}}, 2, 64, gc, pol, wl, false, types.GridPolar, nil, nil, nil, nil, 0, 0)
	if len(one) != 1 || one[0].EntrancePupil == nil {
		t.Fatal("1° field produced no result / entrance pupil")
	}
	if math.Abs(one[0].EntrancePupil.Center.Z-probeZ) > 1.0 {
		t.Errorf("1° field entrance-pupil Z = %v, probe Z = %v (differ by %v)", one[0].EntrancePupil.Center.Z, probeZ, math.Abs(one[0].EntrancePupil.Center.Z-probeZ))
	}
}

// TestSingleFieldEntrancePupilFromProbe verifies that a stop-free single
// field reports a non-zero entrance-pupil centre. The pupil is no longer left
// to the raw probe as a runtime mode: the preparation pass derives a virtual
// entrance pupil, and the single field uses that plane.
func TestSingleFieldEntrancePupilFromProbe(t *testing.T) {
	sys, gc := singletSystem()
	pol := types.NewCircularJones(true)
	results := DetermineChiefRaysGrid(sys, []types.FieldDef{{Angle: 0.0, Direction: []float64{0, 1}}}, 2, 64, gc, pol, 0.00058756, false, types.GridPolar, nil, nil, nil, nil, 0, 0)
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}
	if results[0].EntrancePupil == nil {
		t.Fatal("no entrance pupil")
	}
	if results[0].EntrancePupil.Radius <= 0 {
		t.Errorf("entrance-pupil radius = %v, want > 0", results[0].EntrancePupil.Radius)
	}
	// The derived virtual pupil must be finite; a front-surface stop is a
	// valid zero-Z entrance pupil.
	if math.IsNaN(results[0].EntrancePupil.Center.Z) || math.IsInf(results[0].EntrancePupil.Center.Z, 0) {
		t.Errorf("single-field entrance-pupil centre Z = %v, want finite", results[0].EntrancePupil.Center.Z)
	}
}

// TestCrossingFallbackProbe verifies that an off-axis field whose chief-ray
// crossing is ill-conditioned falls back to the probe aperture Z rather than
// staying pinned to a stale seed.
func TestCrossingFallbackProbe(t *testing.T) {
	sys, gc := singletSystem()
	pol := types.NewCircularJones(true)
	// Two results with identical, parallel (non-crossing) chief rays, so the
	// in-lens crossing fails and the probe aperture must take over.
	results := make([]Result, 2)
	for i := range results {
		results[i] = Result{ChiefRay: types.Ray{
			Wavelength: 0.00058756,
			Initial:    types.RayState{Origin: types.Vec3{X: 0, Y: float64(i) * 100, Z: -100}, Direction: types.Vec3{Z: 1}},
			Path:       []int{0, 1, 2},
			Jones:      pol,
		}}
	}
	engine := ray.NewEngine(gc, nil)
	cur := []float64{99.0, 99.0} // stale seeds
	const probeZ = 12.0
	next := recomputeEntrancePupils(results, cur, engine, sys.Surfaces, probeZ, true)
	if math.Abs(next[1]-probeZ) > 1e-9 {
		t.Errorf("fallback: next[1] = %v, want probeZ %v", next[1], probeZ)
	}
	// Without a probe the stale seed is kept.
	nextNoProbe := recomputeEntrancePupils(results, cur, engine, sys.Surfaces, 0, false)
	if math.Abs(nextNoProbe[1]-cur[1]) > 1e-9 {
		t.Errorf("no-probe: next[1] = %v, want stale seed %v", nextNoProbe[1], cur[1])
	}
}

// TestPerFieldPupilIndependence verifies the probe is only a fallback: when an
// off-axis field has a clean in-lens crossing, the crossing value is kept (the
// probe is not used), so each field keeps its own entrance pupil.
func TestPerFieldPupilIndependence(t *testing.T) {
	sys, gc := singletSystem()
	pol := types.NewCircularJones(true)
	engine := ray.NewEngine(gc, nil)
	zLo, zHi, _ := surfaceZRange(sys.Surfaces)
	const probeZ = -0.917 // a deliberately different fallback Z

	// Two chief rays aimed to converge inside the lens give a clean crossing.
	mk := func(y0, zStart float64) types.Ray {
		dir := types.Vec3{X: 0, Y: -y0, Z: zStart}.Normalize()
		return types.Ray{Wavelength: 0.00058756, Initial: types.RayState{Origin: types.Vec3{Y: y0, Z: -100}, Direction: dir}, Path: []int{0, 1, 2}, Jones: pol, Lenient: true}
	}
	results := []Result{{ChiefRay: mk(2.0, 103.0)}, {ChiefRay: mk(-2.0, 103.0)}}
	// Sanity: the two chief-ray crossings are clean and distinct per field.
	p0 := fullChiefPath(engine, results[0].ChiefRay, sys.Surfaces)
	p1 := fullChiefPath(engine, results[1].ChiefRay, sys.Surfaces)
	cross, ok := inLensCrossingZ(p0, p1, zLo, zHi)
	if !ok {
		t.Fatal("test rays do not cross cleanly inside the lens")
	}

	next := recomputeEntrancePupils(results, []float64{probeZ, probeZ}, engine, sys.Surfaces, probeZ, true)
	// The crossing must win over the probe: next[1] is the (distinct) crossing.
	if math.Abs(next[1]-cross) > 1e-6 {
		t.Errorf("off-axis pupil = %v, want its crossing %v (probe %v must not override a clean crossing)", next[1], cross, probeZ)
	}
	if math.Abs(next[1]-probeZ) < 1e-6 {
		t.Errorf("off-axis pupil collapsed to the probe Z %v", probeZ)
	}
}

func TestProbeSkippedForFiniteConjugateAndPassThrough(t *testing.T) {
	sys, gc := singletSystem()
	pol := types.NewCircularJones(true)
	const wl = 0.00058756

	finite := DetermineChiefRaysGrid(sys, []types.FieldDef{{
		Height: 1.0, ObjectZ: -100.0, Direction: []float64{0, 1},
	}}, 2, 64, gc, pol, wl, false, types.GridPolar, nil, nil, nil, nil, 0, 0)
	if len(finite) != 1 {
		t.Fatalf("finite-conjugate run returned %d results, want 1", len(finite))
	}
	if finite[0].ProbeOK {
		t.Error("finite-conjugate-only field unexpectedly ran the angle probe")
	}

	passThrough := &types.PassThroughTarget{Surface: 1, Coordinate: types.Vec3{}}
	constrained := DetermineChiefRaysGrid(sys, []types.FieldDef{{
		Angle: 0.0, Direction: []float64{0, 1},
	}}, 2, 64, gc, pol, wl, false, types.GridPolar, passThrough, nil, nil, nil, 0, 0)
	if len(constrained) != 1 {
		t.Fatalf("pass-through run returned %d results, want 1", len(constrained))
	}
	if constrained[0].ProbeOK {
		t.Error("pass-through run unexpectedly ran the angle probe")
	}
}

// TestStopEntrancePupilIsParaxial guards the entrance-pupil location fix for
// stop-specified systems. chief seeded (and reported) the stop's own vertex Z
// as the entrance pupil, so a piped `chief | paraxial` echoed a wrong location
// and recomputed the entrance-pupil diameter there (-2.3% on the degraded
// US2645157 triplet). The entrance pupil is the stop's *image*: the reported
// centre Z must be the paraxial value paraxial itself computes, which is also
// the plane the object-space chief ray crosses the axis on.
func TestStopEntrancePupilIsParaxial(t *testing.T) {
	sys, gc := passThroughTripletSystem()
	sys.StopSurface = 2
	pol := types.NewCircularJones(true)
	const wl = 0.00058756

	wantZ := paraxial.EntrancePupilLocation(sys.Surfaces, sys.StopSurface, wl, gc)
	if wantZ == 0 {
		t.Fatal("paraxial returned no entrance-pupil location for the stopped system")
	}
	stopZ := 0.0
	for _, s := range sys.Surfaces {
		if s.ID == sys.StopSurface {
			stopZ = s.PhysicalZ
		}
	}
	if math.Abs(wantZ-stopZ) < 1e-9 {
		t.Fatalf("fixture degenerate: paraxial EP location %v equals the stop plane %v", wantZ, stopZ)
	}

	results := DetermineChiefRaysGrid(sys, []types.FieldDef{{Angle: 10.0, Direction: []float64{0, 1}}},
		3, 64, gc, pol, wl, false, types.GridPolar, nil, nil, nil, nil, 0, 0)
	if len(results) != 1 || results[0].EntrancePupil == nil {
		t.Fatal("stopped system produced no result / entrance pupil")
	}
	got := results[0].EntrancePupil.Center.Z
	if math.Abs(got-wantZ) > 1e-6 {
		t.Errorf("entrance-pupil Z = %v, want the paraxial value %v (the stop plane is %v)", got, wantZ, stopZ)
	}

	// The grid aim and the reported pupil are the same value, so the entrance
	// pupil radius must stay the paraxial entrance-pupil radius as well.
	wantR := paraxial.EntrancePupilRadius(sys.Surfaces, sys.StopSurface, wl, gc)
	if r := results[0].EntrancePupil.Radius; math.Abs(r-wantR) > 1e-6 {
		t.Errorf("entrance-pupil radius = %v, want paraxial %v", r, wantR)
	}
}

// chiefRayForDefinition traces one field of the stopped triplet under a given
// chief-ray definition ("" = the per-system default).
func chiefRayForDefinition(t *testing.T, sys types.System, gc *glass.Catalog, fd types.FieldDef, rayDefinition string) Result {
	t.Helper()
	pol := types.NewCircularJones(true)
	res := DetermineChiefRaysGridMode(sys, []types.FieldDef{fd}, 3, 64, gc, pol, 0.00058756, false,
		types.GridPolar, nil, nil, nil, nil, 0, 0, rayDefinition)
	if len(res) != 1 {
		t.Fatalf("definition %q: %d results, want 1", rayDefinition, len(res))
	}
	return res[0]
}

// chiefRayAtSurface returns where the traced chief ray actually crosses the
// given surface. The ray bends inside the lens, so an object-space straight
// line to z is only valid in front of the first surface.
func chiefRayAtSurface(t *testing.T, sys types.System, gc *glass.Catalog, r Result, surfaceID int) types.Vec3 {
	t.Helper()
	tr := ray.NewEngine(gc, nil).TraceRay(r.ChiefRay, sys.Surfaces, false)
	for _, sr := range tr.Surfaces {
		if sr.SurfaceID == surfaceID {
			return sr.Position
		}
	}
	t.Fatalf("chief ray did not reach surface %d", surfaceID)
	return types.Vec3{}
}

// TestChiefRayDefinitionModes verifies the prescribed-pupil definitions on a
// system with a physical stop: the default is the vignetting centre, which
// without a vignetting specification is exactly the stop centre, and both
// definitions launch the chief ray through the stop itself (at the ellipse
// decenter for the vignetting centre). The paraxial entrance-pupil point is
// not the aim: an in-lens stop's image is displaced from the stop by pupil
// aberration, so the chief ray crosses the entrance-pupil plane slightly off
// the axis.
func TestChiefRayDefinitionModes(t *testing.T) {
	sys, gc := passThroughTripletSystem()
	sys.StopSurface = 2
	const wl = 0.00058756
	zEP := paraxial.EntrancePupilLocation(sys.Surfaces, sys.StopSurface, wl, gc)
	rad := paraxial.EntrancePupilRadius(sys.Surfaces, sys.StopSurface, wl, gc)
	if zEP == 0 || rad == 0 {
		t.Fatalf("no paraxial entrance pupil (z=%v, r=%v)", zEP, rad)
	}
	stopR := 0.0
	for _, s := range sys.Surfaces {
		if s.ID == sys.StopSurface {
			stopR = s.Diameter / 2
		}
	}
	if stopR <= 0 {
		t.Fatalf("stop %d has no clear aperture", sys.StopSurface)
	}
	fd := types.FieldDef{Angle: 10.0, Direction: []float64{0, 1}}

	def := chiefRayForDefinition(t, sys, gc, fd, "")
	ep := chiefRayForDefinition(t, sys, gc, fd, RayDefinitionEntrancePupilCentre)
	for i, v := range []struct{ got, want float64 }{
		{def.ChiefRay.Initial.Origin.X, ep.ChiefRay.Initial.Origin.X},
		{def.ChiefRay.Initial.Origin.Y, ep.ChiefRay.Initial.Origin.Y},
	} {
		if math.Abs(v.got-v.want) > 1e-9 {
			t.Errorf("default definition origin component %d = %v, want the entrance-pupil-centre value %v", i, v.got, v.want)
		}
	}
	if at := chiefRayAtSurface(t, sys, gc, ep, sys.StopSurface); math.Abs(at.X) > 1e-3 || math.Abs(at.Y) > 1e-3 {
		t.Errorf("entrance-pupil-centre chief ray crosses the stop plane at (%v,%v), want (0,0)", at.X, at.Y)
	}

	// With a vignetting specification the two prescribed-pupil definitions part
	// ways: vignetting_centre follows the ellipse centre (the stop radius times
	// the decenter fraction), entrance_pupil_centre stays on the stop centre.
	vig := fd
	vig.Vignetting = &types.VignettingDef{
		DecenterX: 0.4, DecenterY: -0.2, CompressionX: 0.5, CompressionY: 0.5,
	}
	vc := chiefRayForDefinition(t, sys, gc, vig, RayDefinitionVignettingCentre)
	if at := chiefRayAtSurface(t, sys, gc, vc, sys.StopSurface); math.Abs(at.X-0.4*stopR) > 0.2 || math.Abs(at.Y+0.2*stopR) > 0.2 {
		t.Errorf("vignetting-centre chief ray crosses the stop plane at (%v,%v), want the ellipse centre (%v,%v)",
			at.X, at.Y, 0.4*stopR, -0.2*stopR)
	}
	epVig := chiefRayForDefinition(t, sys, gc, vig, RayDefinitionEntrancePupilCentre)
	if at := chiefRayAtSurface(t, sys, gc, epVig, sys.StopSurface); math.Abs(at.X) > 1e-3 || math.Abs(at.Y) > 1e-3 {
		t.Errorf("entrance-pupil-centre chief ray (vignetted field) crosses the stop plane at (%v,%v), want (0,0)", at.X, at.Y)
	}
}

// TestParaxialEntrancePupilChiefDefinition verifies the Optiland-compatible
// chief ray passes through the paraxial entrance-pupil centre, not the physical
// stop centre used by the legacy prescribed-pupil definitions.
func TestParaxialEntrancePupilChiefDefinition(t *testing.T) {
	sys, gc := passThroughTripletSystem()
	sys.StopSurface = 2
	const wl = 0.00058756
	zEP := paraxial.EntrancePupilLocation(sys.Surfaces, sys.StopSurface, wl, gc)
	if zEP == 0 {
		t.Fatal("fixture has no paraxial entrance pupil")
	}
	fd := types.FieldDef{Angle: 10.0, Direction: []float64{0, 1}}
	def := chiefRayForDefinition(t, sys, gc, fd, "")
	parax := chiefRayForDefinition(t, sys, gc, fd, RayDefinitionParaxialEntrancePupil)
	if math.Abs(parax.ChiefRay.Initial.Origin.Y-def.ChiefRay.Initial.Origin.Y) < 1e-6 {
		t.Fatal("paraxial entrance-pupil and stop-centre chief rays unexpectedly coincide")
	}
	o, d := parax.ChiefRay.Initial.Origin, parax.ChiefRay.Initial.Direction
	tt := (zEP - o.Z) / d.Z
	yAtEP := o.Y + tt*d.Y
	if math.Abs(yAtEP) > 1e-6 {
		t.Errorf("paraxial chief ray height at zEP = %v, want 0", yAtEP)
	}
	if at := chiefRayAtSurface(t, sys, gc, parax, sys.StopSurface); math.Abs(at.Y) < 1e-6 {
		t.Errorf("paraxial chief ray unexpectedly crosses stop centre (y=%v)", at.Y)
	}
}

// TestImageHeightFollowsDefinition checks that an image_height field is solved
// so that its own chief ray lands on the target height under a prescribed-pupil
// definition (the centroid definition instead targets the bundle centroid).
func TestImageHeightFollowsDefinition(t *testing.T) {
	sys, gc := passThroughTripletSystem()
	sys.StopSurface = 2
	fd := types.FieldDef{ImageHeight: 5.0, Direction: []float64{0, 1}}
	ep := chiefRayForDefinition(t, sys, gc, fd, RayDefinitionEntrancePupilCentre)
	if math.Abs(ep.ImageHeight.Y-5.0) > 1e-3 {
		t.Errorf("entrance-pupil-centre image height = %v, want 5", ep.ImageHeight.Y)
	}
}

// TestValidateRayDefinition covers the definition/pupil contract: every
// definition is accepted once the pupil is prescribed or derivable, unknown
// names are rejected, and the library falls back to the prescribed-pupil
// default for a stop-free document (the preparation pass supplies it).
func TestValidateRayDefinition(t *testing.T) {
	virtual := &types.ResolvedPupil{Mode: "virtual_entrance_pupil", Diameter: 10}
	all := []string{"", RayDefinitionCentroid, RayDefinitionEntrancePupilCentre, RayDefinitionParaxialEntrancePupil, RayDefinitionVignettingCentre}
	for _, def := range all {
		if err := ValidateRayDefinition(2, nil, def); err != nil {
			t.Errorf("stop-specified system rejected %q: %v", def, err)
		}
		if err := ValidateRayDefinition(0, virtual, def); err != nil {
			t.Errorf("virtual-pupil system rejected %q: %v", def, err)
		}
		if err := ValidateRayDefinition(0, nil, def); err != nil {
			t.Errorf("stop-free (prepared) system rejected %q: %v", def, err)
		}
	}
	if err := ValidateRayDefinition(2, nil, "chief_ray"); err == nil {
		t.Error("unknown chief-ray definition accepted, want an error")
	}

	// Library fallbacks: a stop-free document is prepared as a virtual pupil,
	// so its default is the prescribed-pupil definition.
	if got := resolveRayDefinition(0, nil, ""); got != RayDefinitionVignettingCentre {
		t.Errorf("stop-free default = %q, want %q", got, RayDefinitionVignettingCentre)
	}
	if got := resolveRayDefinition(0, nil, RayDefinitionEntrancePupilCentre); got != RayDefinitionEntrancePupilCentre {
		t.Errorf("stop-free explicit definition = %q, want %q", got, RayDefinitionEntrancePupilCentre)
	}
	if got := resolveRayDefinition(2, nil, ""); got != RayDefinitionVignettingCentre {
		t.Errorf("stop default = %q, want %q", got, RayDefinitionVignettingCentre)
	}
	if got := resolveRayDefinition(0, virtual, ""); got != RayDefinitionVignettingCentre {
		t.Errorf("virtual-pupil default = %q, want %q", got, RayDefinitionVignettingCentre)
	}
	if got := resolveRayDefinition(2, nil, RayDefinitionCentroid); got != RayDefinitionCentroid {
		t.Errorf("explicit centroid = %q, want %q", got, RayDefinitionCentroid)
	}
}

// frontStopSinglet is a system whose aperture stop sits on its first surface
// with a small clear aperture, so the off-axis beam clips as the field angle
// grows and the reachable image height is bounded — the geometry of a wide-angle
// zoom whose stop is in front.
func frontStopSinglet() (types.System, *glass.Catalog) {
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-BK7", ND: 1.5168, VD: 64.17})
	surfaces := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0.02, Thickness: 6.0, Material: types.Material{Key: "N-BK7"}, Diameter: 8.0, Role: "stop"},
		{ID: 2, Type: types.Sphere, Curvature: -0.02, Thickness: 60.0, Material: types.Material{}, Diameter: 40.0},
	}
	surface.Precompute(surfaces)
	return types.System{Surfaces: surfaces, StopSurface: 1}, gc
}

// resolveImageHeightField solves one image_height field and returns its solution.
func resolveImageHeightField(t *testing.T, sys types.System, gc *glass.Catalog, pol types.JonesVector, imageHeight float64) FieldSolution {
	t.Helper()
	res := DetermineChiefRaysGridMode(sys,
		[]types.FieldDef{{ImageHeight: imageHeight, Direction: []float64{0, 1}}},
		2, 16, gc, pol, 0.00058756, false, types.GridPolar, nil, nil, nil, nil, 0, 0, "")
	if len(res) != 1 {
		t.Fatalf("got %d results, want 1", len(res))
	}
	return res[0].FieldSolution
}

// imageHeightAtAngle returns the traced image height of an angle field, so a
// reported clip angle can be checked against what it actually delivers.
func imageHeightAtAngle(t *testing.T, sys types.System, gc *glass.Catalog, pol types.JonesVector, angleDeg float64) float64 {
	t.Helper()
	res := DetermineChiefRaysGridMode(sys,
		[]types.FieldDef{{Angle: angleDeg, Direction: []float64{0, 1}}},
		2, 16, gc, pol, 0.00058756, false, types.GridPolar, nil, nil, nil, nil, 0, 0, "")
	if len(res) != 1 {
		t.Fatalf("got %d results, want 1", len(res))
	}
	return res[0].ImageHeight.Y
}

// TestImageHeightSolutionReportsReachability pins the resolution contract the
// reporting commands and the optimiser both read: a reachable target is solved
// exactly, and an unreachable one reports Resolved=false together with the clip
// angle and the height it delivers — never a silent 0, which would hand the
// caller the on-axis field instead of the declared one.
func TestImageHeightSolutionReportsReachability(t *testing.T) {
	sys, gc := frontStopSinglet()
	pol := types.JonesVector{Ex: complex(1, 0), Ey: complex(0, 1)}

	solved := resolveImageHeightField(t, sys, gc, pol, 2.0)
	if !solved.Resolved {
		t.Fatalf("a 2 mm image height reported unreachable: %+v", solved)
	}
	if solved.Requested != 2.0 || math.Abs(solved.Reached-2.0) > 1e-4 {
		t.Errorf("solution = %+v, want Requested = Reached = 2", solved)
	}
	if got := imageHeightAtAngle(t, sys, gc, pol, solved.AngleDeg); math.Abs(got-2.0) > 1e-3 {
		t.Errorf("the solved angle %v delivers %v mm, want 2", solved.AngleDeg, got)
	}

	// Far beyond any image height this system can deliver.
	unreached := resolveImageHeightField(t, sys, gc, pol, 1e6)
	if unreached.Resolved {
		t.Fatalf("a 1e6 mm image height reported reachable: %+v", unreached)
	}
	if unreached.Requested != 1e6 {
		t.Errorf("Requested = %v, want 1e6", unreached.Requested)
	}
	if unreached.AngleDeg <= 0 {
		t.Fatalf("clip angle = %v, want > 0 (an unreachable field must not fold onto the axis)", unreached.AngleDeg)
	}
	if unreached.Reached <= 0 || unreached.Reached >= unreached.Requested {
		t.Errorf("Reached = %v, want the positive height below the target that the clip angle delivers", unreached.Reached)
	}
	if got := imageHeightAtAngle(t, sys, gc, pol, unreached.AngleDeg); got <= 0 {
		t.Errorf("the reported clip angle %v does not trace (image height %v)", unreached.AngleDeg, got)
	}
}

// TestCheckFieldResolutionReportsUnreachableField checks the reporting side: the
// error names the field and both heights, and a resolved field set is accepted.
func TestCheckFieldResolutionReportsUnreachableField(t *testing.T) {
	ok := []Result{{FieldSolution: FieldSolution{AngleDeg: 12, Resolved: true}}}
	if err := CheckFieldResolution("chief", ok); err != nil {
		t.Errorf("a resolved field set returned %v, want nil", err)
	}
	bad := []Result{
		{FieldSolution: FieldSolution{AngleDeg: 11.5, Resolved: true}},
		{FieldSolution: FieldSolution{AngleDeg: 9.87, Requested: 4.868, Reached: 2.395}},
	}
	err := CheckFieldResolution("config \"wide\"", bad)
	if err == nil {
		t.Fatal("an unresolved field set returned nil, want an error")
	}
	msg := err.Error()
	for _, want := range []string{`config "wide"`, "field 1", "4.868", "9.87", "2.395"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error %q does not name %q", msg, want)
		}
	}
}

// TestStopFreeDerivationMatchesExplicitStop pins the retirement of the dynamic
// pupil as a runtime mode: a stop-free document is prepared by imaging the
// fixed aperture stop through the front group, so its chief-ray grid and
// entrance pupil must match the same system with the stop declared.
func TestStopFreeDerivationMatchesExplicitStop(t *testing.T) {
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-BK7", ND: 1.5168, VD: 64.17})
	surfaces := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0.02, Thickness: 5.0, Material: types.Material{Key: "N-BK7"}, Diameter: 30.0},
		{ID: 2, Type: types.Sphere, Curvature: -0.02, Thickness: 10.0, Material: types.Material{}, Diameter: 30.0},
		{ID: 3, Type: types.Sphere, Curvature: 0.0, Thickness: 50.0, Material: types.Material{}, Diameter: 10.0},
		{ID: 4, Type: types.Sphere, Curvature: 0.0, Thickness: 0.0, Material: types.Material{}, Diameter: 44.0},
	}
	surface.Precompute(surfaces)
	const wl = 0.00058756
	fields := []types.FieldDef{
		{Angle: 0.0, Direction: []float64{0, 1}},
		{Angle: 10.0, Direction: []float64{0, 1}},
	}
	pol := types.NewCircularJones(true)

	explicit := DetermineChiefRaysGrid(types.System{Surfaces: surfaces, StopSurface: 3},
		fields, 4, 64, gc, pol, wl, false, types.GridPolar, nil, nil, nil, nil, 0, 0)
	derived := DetermineChiefRaysGrid(types.System{Surfaces: surfaces},
		fields, 4, 64, gc, pol, wl, false, types.GridPolar, nil, nil, nil, nil, 0, 0)
	if len(explicit) != len(derived) || len(explicit) != 2 {
		t.Fatalf("explicit %d / derived %d results, want 2/2", len(explicit), len(derived))
	}
	for i := range explicit {
		if explicit[i].EntrancePupil == nil || derived[i].EntrancePupil == nil {
			t.Fatalf("field %d: missing entrance pupil (explicit=%v derived=%v)", i, explicit[i].EntrancePupil, derived[i].EntrancePupil)
		}
		if math.Abs(explicit[i].EntrancePupil.Center.Z-derived[i].EntrancePupil.Center.Z) > 1e-9 {
			t.Errorf("field %d entrance-pupil Z: explicit %v, derived %v", i, explicit[i].EntrancePupil.Center.Z, derived[i].EntrancePupil.Center.Z)
		}
		if math.Abs(explicit[i].EntrancePupil.Radius-derived[i].EntrancePupil.Radius) > 1e-9 {
			t.Errorf("field %d entrance-pupil radius: explicit %v, derived %v", i, explicit[i].EntrancePupil.Radius, derived[i].EntrancePupil.Radius)
		}
		if explicit[i].SpotStats == nil || derived[i].SpotStats == nil {
			t.Fatalf("field %d: missing spot stats", i)
		}
		// A physical stop aims the chief ray at the stop itself, while a
		// derived pupil has no stop to aim at; the two bundles are the same to
		// first order but not bit-identical, so the spot is compared loosely.
		if e, d := explicit[i].SpotStats.RMS_R, derived[i].SpotStats.RMS_R; math.Abs(e-d) > 1e-2*math.Max(e, 1e-9) {
			t.Errorf("field %d spot RMS: explicit %v, derived %v", i, e, d)
		}
	}

	model, ok := DeriveEntrancePupil(types.System{Surfaces: surfaces}, fields, 4, 64, gc, wl)
	if !ok {
		t.Fatal("DeriveEntrancePupil returned ok=false")
	}
	loc, rad, ok := paraxial.EntrancePupil(surfaces, 3, wl, gc)
	if !ok {
		t.Fatal("paraxial.EntrancePupil returned ok=false")
	}
	if math.Abs(model.AxialPosition-loc) > 1e-9 || math.Abs(model.Diameter-2*rad) > 1e-9 {
		t.Errorf("derived model = (%v, %v), want (%v, %v)", model.AxialPosition, model.Diameter, loc, 2*rad)
	}
}
