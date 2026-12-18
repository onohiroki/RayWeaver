package ray

import (
	"math"
	"testing"

	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/surface"
	"github.com/hiroki/rayweaver/internal/types"
)

func softTraceTestEngine() *Engine {
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-BK7", ND: 1.5, VD: 64.17})
	return NewEngine(gc, nil)
}

// TestSoftTraceApertureMarginRecordsAndContinues pins the soft aperture
// behaviour: an over-aperture ray does not stop, records the signed clearance
// at the clipping surface and still reaches the image surface.
func TestSoftTraceApertureMarginRecordsAndContinues(t *testing.T) {
	surfaces := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0, Thickness: 5.0, Material: types.Material{}, Diameter: 10.0},
		{ID: 2, Type: types.Sphere, Curvature: 0, Thickness: 5.0, Material: types.Material{}, Diameter: 100.0},
	}
	surface.Precompute(surfaces)
	engine := softTraceTestEngine()

	base := types.Ray{
		Wavelength: 0.00058756,
		Path:       []int{0, 1, 2},
		Initial:    types.RayState{Origin: types.Vec3{X: 0, Y: 6.0, Z: -10}, Direction: types.Vec3{X: 0, Y: 0, Z: 1}},
	}
	// Hard trace still clips.
	if res := engine.TraceRay(base, surfaces, false); res.ErrorCode != string(ErrApertureStop) {
		t.Fatalf("hard trace over aperture error = %q, want %q", res.ErrorCode, ErrApertureStop)
	}

	softRay := base
	softRay.SoftTrace = true
	res := engine.TraceRay(softRay, surfaces, false)
	if res.ErrorCode != "" {
		t.Fatalf("soft trace over aperture failed: %q", res.ErrorCode)
	}
	if len(res.Surfaces) != 3 {
		t.Fatalf("soft trace surfaces = %d, want 3 (object + 2 optical surfaces)", len(res.Surfaces))
	}
	sr := res.Surfaces[1]
	if !sr.HasApertureMargin {
		t.Fatal("surface 1 has no aperture margin")
	}
	if math.Abs(sr.ApertureMargin-(5.0-6.0)) > 1e-9 {
		t.Errorf("aperture margin = %v, want -1 (clip radius 5 − hit 6)", sr.ApertureMargin)
	}
	if res.Surfaces[2].SurfaceID != 2 {
		t.Errorf("last reached surface = %d, want 2", res.Surfaces[2].SurfaceID)
	}
	if math.Abs(res.Surfaces[2].Position.Y-6.0) > 1e-9 {
		t.Errorf("image Y = %v, want 6 (ray must continue refracted/straight)", res.Surfaces[2].Position.Y)
	}

	// Moving the ray across the aperture boundary changes the margin and the
	// image coordinate continuously, with no failure jump.
	for _, tc := range []struct {
		y, wantMargin float64
	}{
		{4.999, 0.001},
		{5.001, -0.001},
	} {
		r := base
		r.SoftTrace = true
		r.Initial.Origin.Y = tc.y
		out := engine.TraceRay(r, surfaces, false)
		if out.ErrorCode != "" {
			t.Fatalf("y=%v: soft trace error %q", tc.y, out.ErrorCode)
		}
		if got := out.Surfaces[1].ApertureMargin; math.Abs(got-tc.wantMargin) > 1e-9 {
			t.Errorf("y=%v: aperture margin = %v, want %v", tc.y, got, tc.wantMargin)
		}
		if math.Abs(out.Surfaces[2].Position.Y-tc.y) > 1e-6 {
			t.Errorf("y=%v: image Y = %v, want near %v", tc.y, out.Surfaces[2].Position.Y, tc.y)
		}
	}
}

// TestSoftTraceTIRMarginAndReflection pins the TIR margin sign and the lenient
// reflection continuation: inside the critical angle the margin is positive
// and the ray transmits; beyond it the margin is negative and the soft trace
// reflects instead of failing.
func TestSoftTraceTIRMarginAndReflection(t *testing.T) {
	surfaces := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0, Thickness: 10.0, Material: types.Material{Key: "N-BK7"}},
		{ID: 2, Type: types.Sphere, Curvature: 0, Thickness: 10.0, Material: types.Material{}},
	}
	surface.Precompute(surfaces)
	engine := softTraceTestEngine()

	// The ray starts inside the glass (between surfaces 1 and 2) heading toward
	// surface 2; materialBefore(surface 2) is the glass of surface 1.
	makeRay := func(angleDeg float64) types.Ray {
		a := angleDeg * math.Pi / 180
		return types.Ray{
			Wavelength: 0.00058756,
			Path:       []int{2},
			SoftTrace:  true,
			Initial: types.RayState{
				Origin:    types.Vec3{X: 0, Y: 0, Z: 5},
				Direction: types.Vec3{X: math.Sin(a), Y: 0, Z: math.Cos(a)},
			},
		}
	}
	// n=1.5 → critical angle asin(1/1.5) ≈ 41.81°.
	const crit = 41.810314896 // degrees
	inside := engine.TraceRay(makeRay(30), surfaces, true)
	if len(inside.Surfaces) != 1 {
		t.Fatalf("inside trace surfaces = %d, want 1", len(inside.Surfaces))
	}
	sr := inside.Surfaces[0]
	if !sr.HasTIRMargin || math.Abs(sr.TIRMargin-(crit-30)*math.Pi/180) > 1e-6 {
		t.Errorf("inside TIR margin = %v (has=%v), want ~%v rad", sr.TIRMargin, sr.HasTIRMargin, (crit-30)*math.Pi/180)
	}
	if sr.Interaction != types.Transmit || sr.ErrorCode != "" {
		t.Errorf("inside interaction/error = %v/%q, want transmit/empty", sr.Interaction, sr.ErrorCode)
	}

	beyond := engine.TraceRay(makeRay(50), surfaces, true)
	if len(beyond.Surfaces) != 1 {
		t.Fatalf("beyond trace surfaces = %d, want 1", len(beyond.Surfaces))
	}
	sr = beyond.Surfaces[0]
	if !sr.HasTIRMargin || sr.TIRMargin >= 0 {
		t.Errorf("beyond TIR margin = %v (has=%v), want negative", sr.TIRMargin, sr.HasTIRMargin)
	}
	if sr.Interaction != types.Reflect {
		t.Errorf("beyond interaction = %v, want reflect", sr.Interaction)
	}
	if sr.ErrorCode != string(ErrTIR) {
		t.Errorf("beyond error code = %q, want %q", sr.ErrorCode, ErrTIR)
	}
	// The reflected ray must travel back toward -Z.
	if sr.Direction.Z >= 0 {
		t.Errorf("reflected direction z = %v, want < 0", sr.Direction.Z)
	}
}

// TestSoftTraceGlassPathMargin pins the min-glass-path margin and that the soft
// trace continues past the violation while the physical trace still fails.
func TestSoftTraceGlassPathMargin(t *testing.T) {
	surfaces := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0, Thickness: 3.0, Material: types.Material{Key: "N-BK7"}, MinGlassPath: 5.0},
		{ID: 2, Type: types.Sphere, Curvature: 0, Thickness: 10.0, Material: types.Material{}},
		{ID: 3, Type: types.Sphere, Curvature: 0, Thickness: 0, Material: types.Material{}},
	}
	surface.Precompute(surfaces)
	engine := softTraceTestEngine()
	base := types.Ray{
		Wavelength: 0.00058756,
		Path:       []int{0, 1, 2, 3},
		Initial:    types.RayState{Origin: types.Vec3{X: 0, Y: 0, Z: -5}, Direction: types.Vec3{X: 0, Y: 0, Z: 1}},
	}
	if res := engine.TraceRay(base, surfaces, false); res.ErrorCode != string(ErrGlassPathShort) {
		t.Fatalf("hard trace glass path error = %q, want %q", res.ErrorCode, ErrGlassPathShort)
	}
	softRay := base
	softRay.SoftTrace = true
	res := engine.TraceRay(softRay, surfaces, false)
	if res.ErrorCode != "" {
		t.Fatalf("soft trace glass path failed: %q", res.ErrorCode)
	}
	if len(res.Surfaces) != 4 {
		t.Fatalf("soft trace surfaces = %d, want 4", len(res.Surfaces))
	}
	sr := res.Surfaces[2] // result at surface 2 is where the glass path closes
	if !sr.HasGlassPathMargin {
		t.Fatal("surface 2 has no glass-path margin")
	}
	if math.Abs(sr.GlassPathMargin-(3.0-5.0)) > 1e-9 {
		t.Errorf("glass path margin = %v, want -2 (path 3 − min 5)", sr.GlassPathMargin)
	}
}

// TestSoftTraceMissMarginAndVirtualContinuation pins the approximate missed-
// surface margin: a ray that misses a sphere is extended to the vertex tangent
// plane, records a negative margin and still reaches the image surface.
func TestSoftTraceMissMarginAndVirtualContinuation(t *testing.T) {
	surfaces := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0.01, Thickness: 10.0, Material: types.Material{}},
		{ID: 2, Type: types.Sphere, Curvature: 0, Thickness: 10.0, Material: types.Material{}},
		{ID: 3, Type: types.Sphere, Curvature: 0, Thickness: 0, Material: types.Material{}},
	}
	surface.Precompute(surfaces)
	engine := softTraceTestEngine()
	base := types.Ray{
		Wavelength: 0.00058756,
		Path:       []int{0, 1, 2, 3},
		Initial:    types.RayState{Origin: types.Vec3{X: 0, Y: 200, Z: -10}, Direction: types.Vec3{X: 0, Y: 0, Z: 1}},
	}
	if res := engine.TraceRay(base, surfaces, false); res.ErrorCode != string(ErrMissedSurface) {
		t.Fatalf("hard trace miss error = %q, want %q", res.ErrorCode, ErrMissedSurface)
	}
	softRay := base
	softRay.SoftTrace = true
	res := engine.TraceRay(softRay, surfaces, false)
	if res.ErrorCode != "" {
		t.Fatalf("soft trace miss failed: %q", res.ErrorCode)
	}
	if len(res.Surfaces) != 4 {
		t.Fatalf("soft trace surfaces = %d, want 4", len(res.Surfaces))
	}
	sr := res.Surfaces[1]
	if sr.Interaction != types.Virtual {
		t.Errorf("missed surface interaction = %v, want virtual", sr.Interaction)
	}
	if !sr.HasMissMargin {
		t.Fatal("missed surface has no miss margin")
	}
	// Ray line at y=200 is 200 mm from the sphere centre axis? The centre is
	// at (0, 0, R=100); the perpendicular distance from the line y=200 is
	// 200, so the margin is 100 − 200 = −100 mm.
	if math.Abs(sr.MissMargin-(-100)) > 1e-9 {
		t.Errorf("miss margin = %v, want -100", sr.MissMargin)
	}
	if res.Surfaces[3].SurfaceID != 3 {
		t.Errorf("last surface = %d, want 3 (virtual continuation must reach the image)", res.Surfaces[3].SurfaceID)
	}
}
