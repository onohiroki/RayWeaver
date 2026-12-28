package paraxial

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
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

func TestComputeSingletEFL(t *testing.T) {
	sys, gc := singletSystem()
	result := Compute(sys, 0.00058756, gc, 0, nil)
	// Singlet R=100, n=1.5168, t=10, thick lens EFL should be positive (converging)
	if result.FocalLength <= 0 {
		t.Errorf("FocalLength = %v, want positive (converging)", result.FocalLength)
	}
}

// TestMarginalRayStates pins the total first-order accessor: the height at the
// first surface is the unit input, the first angle is the power deflection, and
// the heights agree with MarginalRayHeights.
func TestMarginalRayStates(t *testing.T) {
	sys, gc := singletSystem()
	states := MarginalRayStates(sys.Surfaces, 0.00058756, gc)
	heights := MarginalRayHeights(sys.Surfaces, 0.00058756, gc)

	if len(states) != len(sys.Surfaces) || len(states) != len(heights) {
		t.Fatalf("states = %d, heights = %d, surfaces = %d", len(states), len(heights), len(sys.Surfaces))
	}
	for i := range states {
		if states[i].Height != heights[i] {
			t.Errorf("surface %d height %v != MarginalRayHeights %v", i, states[i].Height, heights[i])
		}
	}
	if math.Abs(states[0].Height-1) > 1e-12 {
		t.Errorf("first-surface height = %v, want 1", states[0].Height)
	}
	// u = (n_before*u_before - y*phi) / n_after at the first surface, with
	// u_before = 0, y = 1 and phi = (n-1)*curvature.
	n, err := gc.RefractiveIndex(types.Material{Key: "N-BK7"}, 0.00058756)
	if err != nil {
		t.Fatalf("glass index: %v", err)
	}
	want := -(n - 1) * 0.01 / n
	if math.Abs(states[0].Angle-want) > 1e-12 {
		t.Errorf("first-surface angle = %v, want %v", states[0].Angle, want)
	}
}

// TestComputeElementRoles verifies that Compute populates the element_roles
// classification (mapped from GlassRoles) with the Cooke-triplet grouping and
// a flint-side middle element.
func TestComputeElementRoles(t *testing.T) {
	gc := cookeGC()
	s := cookeTripletSurfaces()
	surface.Precompute(s)

	result := Compute(types.System{Surfaces: s}, 0.00058756, gc, 0, nil)
	if len(result.ElementRoles) != 3 {
		t.Fatalf("expected 3 element roles, got %d", len(result.ElementRoles))
	}
	ids := result.ElementRoles[1].SurfaceIDs
	if len(ids) != 2 || ids[0] != 3 || ids[1] != 4 {
		t.Errorf("middle element surface_ids = %v, want [3 4]", ids)
	}
	if result.ElementRoles[1].VTarget >= 45 {
		t.Errorf("middle vd_target = %v, want flint-side (< 45)", result.ElementRoles[1].VTarget)
	}
	if result.ElementRoles[1].VTarget >= result.ElementRoles[0].VTarget {
		t.Errorf("middle vd_target %v not below front %v", result.ElementRoles[1].VTarget, result.ElementRoles[0].VTarget)
	}
	if result.ElementRoles[0].SurfaceIDs[0] != 1 {
		t.Errorf("front element surface_ids = %v, want first surface 1", result.ElementRoles[0].SurfaceIDs)
	}
	// Verify actual nd/vd are populated from the catalog.
	for i, r := range result.ElementRoles {
		if r.NDActual == 0 || r.VActual == 0 {
			t.Errorf("element %d: nd_actual=%v vd_actual=%v, want non-zero", i, r.NDActual, r.VActual)
		}
	}
}
func TestComputeWithObjectHeight(t *testing.T) {
	sys, gc := singletSystem()
	result := Compute(sys, 0.00058756, gc, 10.0, nil)
	if result.Magnification == 0 {
		t.Error("Magnification should be non-zero for finite conjugate")
	}
}

func TestComputeWithChiefRays(t *testing.T) {
	sys, gc := singletSystem()
	chiefRays := []types.ChiefRayResult{
		{
			FieldAngle: 0.0,
			ChiefRay: types.Ray{
				Initial: types.RayState{
					Origin:    types.Vec3{Y: 0},
					Direction: types.Vec3{Z: 1},
				},
			},
		},
	}
	result := Compute(sys, 0.00058756, gc, 0, chiefRays)
	if result.FocalLength <= 0 {
		t.Errorf("FocalLength = %v, want positive", result.FocalLength)
	}
}

func TestComputeDynamicPupilDiameter(t *testing.T) {
	sys, gc := singletSystem()
	// No stop surface and no chief pupil: EPD is inferred from the beam-aware
	// fixed-aperture projection. The singlet has two fixed diameter-50 surfaces
	// with equal marginal-ray heights → EPD = 50.
	r := Compute(sys, 0.00058756, gc, 0, nil)
	if r.EntrancePupilDiameter <= 0 {
		t.Errorf("EntrancePupilDiameter without stop or chief pupil = %v, want > 0 (inferred)", r.EntrancePupilDiameter)
	}
	if want := 50.0; math.Abs(r.EntrancePupilDiameter-want) > 1e-9 {
		t.Errorf("EntrancePupilDiameter = %v, want %v", r.EntrancePupilDiameter, want)
	}
	// A chief dynamic-pupil entrance pupil (radius) overrides the inferred EPD.
	chiefRays := []types.ChiefRayResult{
		{EntrancePupil: &types.Pupil{Center: types.Vec3{Z: 12.5}, Radius: 10.0}},
	}
	r2 := Compute(sys, 0.00058756, gc, 0, chiefRays)
	if want := 20.0; math.Abs(r2.EntrancePupilDiameter-want) > 1e-9 {
		t.Errorf("EntrancePupilDiameter = %v, want %v", r2.EntrancePupilDiameter, want)
	}
	if math.Abs(r2.EntrancePupilLocation-12.5) > 1e-9 {
		t.Errorf("EntrancePupilLocation = %v, want 12.5", r2.EntrancePupilLocation)
	}
}

func TestStopSurfaceID(t *testing.T) {
	surfaces := []types.Surface{
		{ID: 1, Diameter: 50.0},
		{ID: 2, Diameter: 10.0},
		{ID: 3, Diameter: 20.0},
	}
	// Without an explicit stop there is no stop (never inferred).
	if idx := stopSurfaceIndex(surfaces, 0); idx != -1 {
		t.Errorf("Stop index without explicit stop = %d, want -1 (no implicit stop)", idx)
	}
	// An explicit stop is honoured.
	if idx := stopSurfaceIndex(surfaces, 2); idx != 1 {
		t.Errorf("Explicit stop index = %d, want 1", idx)
	}
}

func TestComputeTotalTrack(t *testing.T) {
	sys, gc := singletSystem()
	result := Compute(sys, 0.00058756, gc, 0, nil)
	want := 10.0 + 100.0
	if math.Abs(result.TotalTrack-want) > 1e-10 {
		t.Errorf("TotalTrack = %v, want %v", result.TotalTrack, want)
	}
}

func mirrorSystem() (types.System, *glass.Catalog) {
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-BK7", ND: 1.5168, VD: 64.17})
	surfaces := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0, Thickness: 1000.0, Material: types.Material{}, Diameter: 200.0},
		{ID: 2, Type: types.Sphere, Curvature: 1.0 / 1000.0, Thickness: 480.0, Material: types.Material{}, Diameter: 300.0, Reflect: true,
			Decenter: []types.DecenterStep{{Tilt: types.Vec3{X: 0, Y: 180, Z: 0}, Scope: types.ScopeBoth}}},
		{ID: 3, Type: types.Sphere, Curvature: 0, Thickness: 20.0, Material: types.Material{}, Diameter: 60.0},
		{ID: 4, Type: types.Sphere, Curvature: 0, Thickness: 0, Material: types.Material{}, Diameter: 50.0},
	}
	surface.Precompute(surfaces)
	return types.System{Surfaces: surfaces}, gc
}

func TestComputeMirrorEFL(t *testing.T) {
	sys, gc := mirrorSystem()
	result := Compute(sys, 0.00058756, gc, 0, nil)
	// Folded concave mirror R=+1000 (f=500): physical EFL = 500mm, converging.
	if math.Abs(result.FocalLength-500.0) > 1.0 {
		t.Errorf("FocalLength = %v, want ~500 (folded mirror)", result.FocalLength)
	}
	if result.FocalLength <= 0 {
		t.Errorf("FocalLength = %v, want positive (converging)", result.FocalLength)
	}
	// Physical track: corrector at 0, image at 500.
	if math.Abs(result.TotalTrack-500.0) > 1e-6 {
		t.Errorf("TotalTrack = %v, want ~500", result.TotalTrack)
	}
}

// TestComputeSchmidtFoldEFL locks the folded Schmidt flattener design: the
// spherical primary (R=+800, folded via tilt-180 decenter) plus corrector
// plate and field flattener must reproduce the design EFL ~385.5 mm, F/1.93,
// 200 mm entrance pupil and 400 mm physical track.
func TestComputeSchmidtFoldEFL(t *testing.T) {
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-BK7", ND: 1.5168, VD: 64.17})
	surfaces := []types.Surface{
		{ID: 1, Type: types.AspherePolynomial, Curvature: 0, Thickness: 5.0, Material: types.Material{Key: "N-BK7"}, Diameter: 200.0,
			Coefficients: []float64{-7.012596538707627e-10, -1.8934227166178542e-14}},
		{ID: 2, Type: types.Sphere, Curvature: 0, Thickness: 795.0, Material: types.Material{}, Diameter: 200.0},
		{ID: 3, Type: types.Sphere, Curvature: 1.0 / 800.0, Thickness: 340.0, Material: types.Material{}, Diameter: 300.0, Reflect: true,
			Decenter: []types.DecenterStep{{Tilt: types.Vec3{Y: 180}, Scope: types.ScopeBoth}}},
		{ID: 4, Type: types.Sphere, Curvature: 1.0 / 1097.9971323070158, Thickness: 3.00737900841865, Material: types.Material{Key: "N-BK7"}, Diameter: 72.0},
		{ID: 5, Type: types.Sphere, Curvature: 1.0 / 4527.917674010644, Thickness: 12.0, Material: types.Material{}, Diameter: 72.0},
		{ID: 6, Type: types.Sphere, Curvature: 1.0 / 1208.2550812192317, Thickness: 3.007046907695411, Material: types.Material{Key: "N-BK7"}, Diameter: 72.0},
		{ID: 7, Type: types.Sphere, Curvature: 1.0 / 4873.116517849829, Thickness: 42.0, Material: types.Material{}, Diameter: 72.0},
		{ID: 8, Type: types.Sphere, Curvature: 0, Thickness: 0, Material: types.Material{}},
	}
	surface.Precompute(surfaces)
	sys := types.System{Surfaces: surfaces, StopSurface: 1}
	result := Compute(sys, 0.00058756, gc, 0, nil)

	if math.Abs(result.FocalLength-385.5) > 1.5 {
		t.Errorf("FocalLength = %v, want ~385.5 (Schmidt design)", result.FocalLength)
	}
	if math.Abs(result.InfConjImageSpaceFNumber-1.93) > 0.02 {
		t.Errorf("F/# = %v, want ~1.93", result.InfConjImageSpaceFNumber)
	}
	if math.Abs(result.EntrancePupilDiameter-200.0) > 1.0 {
		t.Errorf("EntrancePupilDiameter = %v, want ~200", result.EntrancePupilDiameter)
	}
	if math.Abs(result.TotalTrack-400.0) > 1.0 {
		t.Errorf("TotalTrack = %v, want ~400 (physical track)", result.TotalTrack)
	}
}

// TestStopSurfaceExplicit: an explicit system.StopSurface selects the stop,
// and the stop Z is the physical (folded) Z. Without an explicit stop there is
// no stop (the smallest diameter is never inferred).
func TestStopSurfaceExplicit(t *testing.T) {
	surfaces := []types.Surface{
		{ID: 1, Diameter: 200.0},
		{ID: 2, Diameter: 10.0},
		{ID: 3, Diameter: 20.0},
	}
	surface.Precompute(surfaces)
	// Without an explicit stop, no stop is inferred.
	idx := stopSurfaceIndex(surfaces, 0)
	if idx != -1 {
		t.Errorf("stop index without explicit stop = %d, want -1 (no implicit stop)", idx)
	}
	// With an explicit stop_surface, surface 1 wins even though it is larger.
	idx = stopSurfaceIndex(surfaces, 1)
	if idx != 0 {
		t.Errorf("explicit stop index = %d, want 0 (surface 1)", idx)
	}
	z := surface.ComputeStopZ(surfaces, 1)
	if z != 0 {
		t.Errorf("explicit stop Z = %v, want 0 (surface 1 physical Z)", z)
	}
}

// TestComputeFlatRefractiveSurface verifies that a plane-parallel plate between
// two media of different index applies Snell's law paraxially: the ray slope
// changes from u to nBefore*u/nAfter even when the surface curvature is zero.
func TestComputeFlatRefractiveSurface(t *testing.T) {
	// Simple system: a plane-parallel BK7 plate (n=1.5168, t=3mm) followed
	// by a converging lens. The plate is in a converging beam so the ray
	// heights at subsequent surfaces must reflect the index-ratio slope change.
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-BK7", ND: 1.5168, VD: 64.17})
	surfaces := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0.01, Thickness: 10.0, Material: types.Material{Key: "N-BK7"}, Diameter: 50.0},
		{ID: 2, Type: types.Sphere, Curvature: -0.01, Thickness: 20.0, Material: types.Material{}, Diameter: 50.0},
		{ID: 3, Type: types.Sphere, Curvature: 0, Thickness: 3.0, Material: types.Material{Key: "N-BK7"}, Diameter: 50.0},
		{ID: 4, Type: types.Sphere, Curvature: 0, Thickness: 0, Material: types.Material{}},
	}
	surface.Precompute(surfaces)

	sys := types.System{Surfaces: surfaces}
	result := Compute(sys, 0.00058756, gc, 0, nil)

	// The marginal ray (y0=1, u0=0) enters the first curved surface.
	// Without the plate, the ray would converge with a certain slope.
	// The plate changes the slope inside (u_plate = u_air / n_glass),
	// which shifts the image plane. The EFL should be close to the
	// lens-only value because EFL depends on final u (unchanged by plate),
	// but BFL should differ due to the plate's focal shift.
	if result.FocalLength <= 0 {
		t.Errorf("FocalLength = %v, want positive (converging)", result.FocalLength)
	}

	// The total track includes the plate thickness, so it must be > lens-only track.
	if result.TotalTrack < 33.0 {
		t.Errorf("TotalTrack = %v, want > 33 (lens + plate thickness)", result.TotalTrack)
	}

	// Check that the plate's index actually affects the ray trace:
	// compare with a system without the plate (air gap instead).
	surfacesNoPlate := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0.01, Thickness: 10.0, Material: types.Material{}, Diameter: 50.0},
		{ID: 2, Type: types.Sphere, Curvature: -0.01, Thickness: 20.0, Material: types.Material{}, Diameter: 50.0},
		{ID: 3, Type: types.Sphere, Curvature: 0, Thickness: 3.0, Material: types.Material{}, Diameter: 50.0},
		{ID: 4, Type: types.Sphere, Curvature: 0, Thickness: 0, Material: types.Material{}},
	}
	surface.Precompute(surfacesNoPlate)
	resultNoPlate := Compute(types.System{Surfaces: surfacesNoPlate}, 0.00058756, gc, 0, nil)

	// BFL must differ between the plate and no-plate systems because
	// the plate shifts the focus by approximately t*(1-1/n) in a converging beam.
	if result.SecondPrincipalFocus == resultNoPlate.SecondPrincipalFocus {
		t.Errorf("BFL with plate (%v) equals BFL without plate (%v); plate should shift focus",
			result.SecondPrincipalFocus, resultNoPlate.SecondPrincipalFocus)
	}
}

// TestEntrancePupilAtPlaneMatchesInsertedPlane pins the dummy-plane back-trace
// used by the stop-free preparation pass: imaging a plane between two surfaces
// must agree with imaging an explicitly inserted zero-power plane at the same Z.
func TestEntrancePupilAtPlaneMatchesInsertedPlane(t *testing.T) {
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-BK7", ND: 1.5168, VD: 64.17})
	surfaces := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0.02, Thickness: 5.0, Material: types.Material{Key: "N-BK7"}, Diameter: 30.0},
		{ID: 2, Type: types.Sphere, Curvature: -0.02, Thickness: 20.0, Material: types.Material{}, Diameter: 30.0},
		{ID: 3, Type: types.Sphere, Curvature: 0.0, Thickness: 0.0, Material: types.Material{}, Diameter: 44.0},
	}
	surface.Precompute(surfaces)
	const wl = 0.00058756
	z := surfaces[0].PhysicalZ + 2.5
	const radius = 6.0

	gotLoc, gotRad, ok := EntrancePupilAtPlane(surfaces, z, radius, wl, gc)
	if !ok {
		t.Fatal("EntrancePupilAtPlane returned ok=false")
	}

	work := append([]types.Surface{}, surfaces...)
	work[0].Thickness = z - work[0].PhysicalZ
	dummy := types.Surface{
		ID:        99,
		Type:      types.Sphere,
		Curvature: 0.0,
		Thickness: surfaces[1].PhysicalZ - z,
		Material:  work[0].Material,
		Diameter:  2 * radius,
	}
	inserted := []types.Surface{work[0], dummy, work[1], work[2]}
	surface.Precompute(inserted)
	wantLoc, wantRad, ok := EntrancePupil(inserted, dummy.ID, wl, gc)
	if !ok {
		t.Fatal("reference inserted-plane EntrancePupil returned ok=false")
	}
	if math.Abs(gotLoc-wantLoc) > 1e-9 || math.Abs(gotRad-wantRad) > 1e-9 {
		t.Errorf("EntrancePupilAtPlane = (%v, %v), inserted plane = (%v, %v)", gotLoc, gotRad, wantLoc, wantRad)
	}

	if loc, r, ok := EntrancePupilAtPlane(surfaces, surfaces[0].PhysicalZ-5, radius, wl, gc); !ok || loc != surfaces[0].PhysicalZ-5 || r != radius {
		t.Errorf("object-space plane = (%v, %v, %v), want the plane itself", loc, r, ok)
	}
}

// TestChiefImageHeight pins the exported chief trace: the image height is zero
// on axis, linear in the field slope and identical to the internal chief trace
// the Seidel pass uses.
func TestChiefImageHeight(t *testing.T) {
	sys, gc := singletSystem()
	surfaces := append([]types.Surface(nil), sys.Surfaces...)
	surfaces = append(surfaces, types.Surface{ID: 3, Type: types.Sphere, Thickness: 0})
	surface.Precompute(surfaces)
	wl := 0.00058756
	fo := FirstOrderWithIndices(surfaces, Indices(surfaces, wl, gc))
	if !fo.OK {
		t.Fatal("first order failed")
	}
	// Put the image plane on the paraxial focus.
	surfaces[1].Thickness = fo.BackFocalDistance
	surface.Precompute(surfaces)

	slope := math.Tan(3 * math.Pi / 180)
	h, ok := ChiefImageHeight(surfaces, wl, gc, slope)
	if !ok || h == 0 {
		t.Fatalf("chief height = %v (ok %v), want a non-zero value", h, ok)
	}
	if h0, ok := ChiefImageHeight(surfaces, wl, gc, 0); !ok || math.Abs(h0) > 1e-12 {
		t.Errorf("axial chief height = %v, want 0", h0)
	}
	h2, _ := ChiefImageHeight(surfaces, wl, gc, 2*slope)
	if math.Abs(h2-2*h) > 1e-9*math.Abs(h) {
		t.Errorf("chief height 2x slope = %v, want %v (linear)", h2, 2*h)
	}
	verts := traceChiefForward(surfaces, Indices(surfaces, wl, gc), slope)
	if want := verts[len(verts)-1].Y; math.Abs(h-want) > 1e-12 {
		t.Errorf("chief height = %v, want %v from the internal trace", h, want)
	}
}
