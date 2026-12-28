package constraint

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

func testGlassCatalog() *glass.Catalog {
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-BK7", ND: 1.5168, VD: 64.17})
	return gc
}

// Flat all-AIR system: stop is surface 3 (dia 8). At an oblique field the
// pupil grid is shifted off-axis and clips the top edge of surfaces 1 and 2.
func clippedSystem() []types.Surface {
	return []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0, Thickness: 10.0, Material: types.Material{}, Diameter: 20.0},
		{ID: 2, Type: types.Sphere, Curvature: 0, Thickness: 10.0, Material: types.Material{}, Diameter: 10.0},
		{ID: 3, Type: types.Sphere, Curvature: 0, Thickness: 100.0, Material: types.Material{}, Diameter: 8.0},
	}
}

func surfaceDiameter(surfaces []types.Surface, id int) float64 {
	for _, s := range surfaces {
		if s.ID == id {
			return s.Diameter
		}
	}
	return 0
}

func TestBeamMeasuresOnAxis(t *testing.T) {
	gc := testGlassCatalog()
	surfaces := clippedSystem()
	surface.Precompute(surfaces)

	for _, id := range []int{1, 2, 3} {
		clearance := Evaluate(types.ConstraintOperand{Measure: types.MeasureBeamClearance, Surface: id, Active: true}, surfaces, 0, gc, 16, 1.0, 0, 0, 0)
		if clearance <= 0 {
			t.Errorf("field 0 surface %d beam_clearance = %v, want > 0", id, clearance)
		}
		diameter := Evaluate(types.ConstraintOperand{Measure: types.MeasureBeamDiameter, Surface: id, Active: true}, surfaces, 0, gc, 16, 1.0, 0, 0, 0)
		if diameter <= 0 {
			t.Errorf("field 0 surface %d beam_diameter = %v, want > 0", id, diameter)
		}
	}

	if vf := Evaluate(types.ConstraintOperand{Measure: types.MeasureVignettingFactor, Active: true}, surfaces, 0, gc, 16, 1.0, 0, 0, 0); vf != 1.0 {
		t.Errorf("field 0 vignetting_factor = %v, want 1.0", vf)
	}
}

func TestBeamMeasuresClipped(t *testing.T) {
	gc := testGlassCatalog()
	surfaces := clippedSystem()
	surface.Precompute(surfaces)

	clearance := Evaluate(types.ConstraintOperand{Measure: types.MeasureBeamClearance, Surface: 2, Active: true}, surfaces, 20, gc, 16, 1.0, 0, 0, 0)
	if clearance >= 0 {
		t.Errorf("field 20 surface 2 beam_clearance = %v, want < 0", clearance)
	}

	diameter := Evaluate(types.ConstraintOperand{Measure: types.MeasureBeamDiameter, Surface: 2, Active: true}, surfaces, 20, gc, 16, 1.0, 0, 0, 0)
	if diameter <= surfaceDiameter(surfaces, 2) {
		t.Errorf("field 20 surface 2 beam_diameter = %v, want > %v (surface aperture)", diameter, surfaceDiameter(surfaces, 2))
	}

	if vf := Evaluate(types.ConstraintOperand{Measure: types.MeasureVignettingFactor, Active: true}, surfaces, 20, gc, 16, 1.0, 0, 0, 0); vf >= 1.0 {
		t.Errorf("field 20 vignetting_factor = %v, want < 1.0", vf)
	}
}

func TestBeamMeasuresConsistent(t *testing.T) {
	gc := testGlassCatalog()
	surfaces := clippedSystem()
	surface.Precompute(surfaces)

	for _, field := range []float64{0, 10, 20} {
		for _, id := range []int{1, 2, 3} {
			clearance := Evaluate(types.ConstraintOperand{Measure: types.MeasureBeamClearance, Surface: id, Active: true}, surfaces, field, gc, 16, 1.0, 0, 0, 0)
			diameter := Evaluate(types.ConstraintOperand{Measure: types.MeasureBeamDiameter, Surface: id, Active: true}, surfaces, field, gc, 16, 1.0, 0, 0, 0)
			want := surfaceDiameter(surfaces, id)/2 - diameter/2
			if math.Abs(clearance-want) > 1e-9 {
				t.Errorf("field %.0f surface %d: clearance %.6f != dia/2 - beam/2 = %.6f", field, id, clearance, want)
			}
		}
	}
}

func TestBeamMeasuresWideningAperture(t *testing.T) {
	gc := testGlassCatalog()
	base := clippedSystem()
	surface.Precompute(base)

	wide := make([]types.Surface, len(base))
	copy(wide, base)
	wide[1].Diameter = 14.0
	surface.Precompute(wide)

	cBase := Evaluate(types.ConstraintOperand{Measure: types.MeasureBeamClearance, Surface: 2, Active: true}, base, 10, gc, 16, 1.0, 0, 0, 0)
	cWide := Evaluate(types.ConstraintOperand{Measure: types.MeasureBeamClearance, Surface: 2, Active: true}, wide, 10, gc, 16, 1.0, 0, 0, 0)
	if math.Abs((cWide-cBase)-2.0) > 1e-6 {
		t.Errorf("clearance increase on widening aperture = %v, want 2.0", cWide-cBase)
	}

	vBase := Evaluate(types.ConstraintOperand{Measure: types.MeasureVignettingFactor, Active: true}, base, 20, gc, 16, 1.0, 0, 0, 0)
	vWide := Evaluate(types.ConstraintOperand{Measure: types.MeasureVignettingFactor, Active: true}, wide, 20, gc, 16, 1.0, 0, 0, 0)
	if vWide < vBase {
		t.Errorf("vignetting_factor decreased after widening aperture: %v -> %v", vBase, vWide)
	}
}

func TestNewMeasuresInactive(t *testing.T) {
	gc := testGlassCatalog()
	surfaces := clippedSystem()
	surface.Precompute(surfaces)

	for _, op := range []types.ConstraintOperand{
		{Measure: types.MeasureBeamClearance, Surface: 2, Active: false},
		{Measure: types.MeasureVignettingFactor, Active: false},
		{Measure: types.MeasureBeamDiameter, Surface: 2, Active: false},
	} {
		if v := Evaluate(op, surfaces, 10.0, gc, 16, 1.0, 0, 0, 0); v != 0 {
			t.Errorf("inactive %s returned %v, want 0", op.Measure, v)
		}
	}
}

// TestEdgeThicknessBackSurface is a regression test for the improvement report
// (3.4): the edge_thickness constraint previously reused `target` as the back
// surface ID. It now takes it via the explicit `back_surface` field.
func TestEdgeThicknessBackSurface(t *testing.T) {
	surfaces := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0.01, Thickness: 5.0, Material: types.Material{Key: "N-BK7"}, Diameter: 20.0},
		{ID: 2, Type: types.Sphere, Curvature: -0.01, Thickness: 100.0, Material: types.Material{}, Diameter: 20.0},
	}
	surface.Precompute(surfaces)

	// edge = front.Thickness + sag(back) - sag(front) at h = min(diam)/2 = 10.
	sag := func(c, h float64) float64 {
		if c == 0 {
			return 0
		}
		R := 1 / c
		return h * h / (R * (1 + math.Sqrt(1-h*h/(R*R))))
	}
	want := 5.0 + sag(-0.01, 10.0) - sag(0.01, 10.0)

	op := types.ConstraintOperand{
		Kind:        types.ConstraintInequalityLower,
		Measure:     types.MeasureEdgeThickness,
		Surface:     1,
		BackSurface: 2,
		Lower:       1.0,
		Weight:      1.0,
		Active:      true,
	}
	got := evaluateEdgeThickness(surfaces, op.Surface, op.BackSurface, nil, 0, 0)
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("evaluateEdgeThickness(s1,s2) = %v, want %v", got, want)
	}

	// A prescribed entrance pupil wider than the physical rim floors the
	// measurement height, so shrinking a fixed diameter below the beam can no
	// longer shrink the sagitta the band is tested against.
	epd := 24.0
	floored := 5.0 + sag(-0.01, epd/2) - sag(0.01, epd/2)
	if got := evaluateEdgeThickness(surfaces, op.Surface, op.BackSurface, nil, 0, epd); math.Abs(got-floored) > 1e-9 {
		t.Errorf("evaluateEdgeThickness(s1,s2) with epd %v = %v, want %v", epd, got, floored)
	}
	if floored >= want {
		t.Errorf("the pupil floor must lower the measured edge: %v (floored) vs %v (rim)", floored, want)
	}
}

// TestEdgeThicknessOpenMatingSurface pins the open-surface case: an open
// (fit-managed) front surface must not collapse min() with a dimensioned rear
// surface to zero and fall back to the small EPD radius. The edge is measured
// at the declared rear rim when the EPD is smaller than that rim.
func TestEdgeThicknessOpenMatingSurface(t *testing.T) {
	surfaces := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0.01, Thickness: 5.0, Material: types.Material{Key: "N-BK7"}},
		{ID: 2, Type: types.Sphere, Curvature: -0.01, Thickness: 100.0, Material: types.Material{}, Diameter: 70.0},
	}
	surface.Precompute(surfaces)
	sag := func(c, h float64) float64 {
		R := 1 / c
		return h * h / (R * (1 + math.Sqrt(1-h*h/(R*R))))
	}
	want := 5.0 + sag(-0.01, 35.0) - sag(0.01, 35.0)
	got := evaluateEdgeThickness(surfaces, 1, 2, nil, 0, 15.56)
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("open front edge = %v, want %v measured at rear rim 35 mm (not at EPD radius)", got, want)
	}
	edges := EdgeThickness(surfaces, nil, 0, 15.56)
	if len(edges) != 1 || math.Abs(edges[0].Thickness-want) > 1e-9 {
		t.Errorf("EdgeThickness = %+v, want one edge %v at the rear rim", edges, want)
	}
}

// TestNextSurfaceID pins the array-order back-surface resolution: the next
// surface in the slice (not ID+1), and 0 for the last / unknown surface.
func TestNextSurfaceID(t *testing.T) {
	surfaces := []types.Surface{{ID: 1}, {ID: 2}, {ID: 4}, {ID: 5}}
	if got := nextSurfaceID(surfaces, 2); got != 4 {
		t.Errorf("nextSurfaceID(2) = %d, want 4", got)
	}
	if got := nextSurfaceID(surfaces, 5); got != 0 {
		t.Errorf("nextSurfaceID(last) = %d, want 0", got)
	}
	if got := nextSurfaceID(surfaces, 99); got != 0 {
		t.Errorf("nextSurfaceID(unknown) = %d, want 0", got)
	}
}

// TestEdgeThicknessAutoDerivesBackSurface checks that an edge_thickness
// constraint with no back_surface uses the next surface in array order even
// when the IDs are non-contiguous (silently returning 0 would be a bug).
func TestEdgeThicknessAutoDerivesBackSurface(t *testing.T) {
	surfaces := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0, Thickness: 5.0, Material: types.Material{}, Diameter: 20.0},
		{ID: 2, Type: types.Sphere, Curvature: 0.01, Thickness: 5.0, Material: types.Material{}, Diameter: 20.0},
		{ID: 4, Type: types.Sphere, Curvature: -0.01, Thickness: 100.0, Material: types.Material{}, Diameter: 20.0},
		{ID: 5, Type: types.Sphere, Curvature: 0, Thickness: 0.0, Material: types.Material{}, Diameter: 20.0},
	}
	want := evaluateEdgeThickness(surfaces, 2, 4, nil, 0, 0)
	op := types.ConstraintOperand{
		Kind:    types.ConstraintInequalityLower,
		Measure: types.MeasureEdgeThickness,
		Surface: 2,
		Lower:   1.0,
		Weight:  1.0,
		Active:  true,
	}
	got := Evaluate(op, surfaces, 0, nil, 0, 0, 0, 0, 0)
	if math.Abs(got-want) > 1e-12 {
		t.Errorf("Evaluate(edge_thickness, surface 2) = %v, want %v (auto back surface 4)", got, want)
	}
}

// TestSurfaceRange pins the group-span measure: the vertex-to-vertex axial
// distance is the sum of the intervening thicknesses, non-contiguous IDs
// follow array order, and a range that reaches the image plane equals
// system_length.
func TestSurfaceRange(t *testing.T) {
	surfaces := []types.Surface{
		{ID: 1, Thickness: 5.0},
		{ID: 2, Thickness: 6.0},
		{ID: 4, Thickness: 7.0},
		{ID: 5, Thickness: 8.0},
		{ID: 6, Thickness: 0.0},
	}

	op := types.ConstraintOperand{
		Kind:        types.ConstraintEquality,
		Measure:     types.MeasureSurfaceRange,
		Surface:     1,
		BackSurface: 4,
		Weight:      1.0,
		Active:      true,
	}
	if got := Evaluate(op, surfaces, 0, nil, 0, 0, 0, 0, 0); math.Abs(got-11.0) > 1e-12 {
		t.Errorf("surface_range(1,4) = %v, want 11", got)
	}
	if got := evaluateSurfaceRange(surfaces, 1, 6); math.Abs(got-evaluateSystemLength(surfaces)) > 1e-12 {
		t.Errorf("surface_range(first,image) = %v, want system_length %v", got, evaluateSystemLength(surfaces))
	}
	if got := evaluateSurfaceRange(surfaces, 4, 4); got != 0 {
		t.Errorf("surface_range(x,x) = %v, want 0", got)
	}
	if got := evaluateSurfaceRange(surfaces, 4, 1); got != 0 {
		t.Errorf("surface_range(reversed) = %v, want 0", got)
	}
	if got := evaluateSurfaceRange(surfaces, 1, 99); got != 0 {
		t.Errorf("surface_range(unknown) = %v, want 0", got)
	}
}

// TestBeamClearanceUnreachedSurface pins the "absence is not safety" rule: a
// surface no traced ray reached has no extent, and that must read as a
// violated clearance, not as the largest one.
func TestBeamClearanceUnreachedSurface(t *testing.T) {
	surfaces := []types.Surface{{ID: 2, Diameter: 20}}

	if got := beamClearanceFromExtents(nil, surfaces, 2); got >= 0 {
		t.Errorf("nil extents clearance = %v, want a violation (< 0)", got)
	}
	if got := beamClearanceFromExtents(map[int]float64{1: 4}, surfaces, 2); got >= 0 {
		t.Errorf("unreached surface clearance = %v, want a violation (< 0)", got)
	}
	if got := beamClearanceFromExtents(map[int]float64{2: 4}, surfaces, 2); math.Abs(got-6) > 1e-12 {
		t.Errorf("reached surface clearance = %v, want 6", got)
	}
	if got := beamClearanceFromExtents(map[int]float64{2: 4}, surfaces, 99); got >= 0 {
		t.Errorf("unknown surface clearance = %v, want a violation (< 0)", got)
	}
}

// stoppedLensSystem is a four-surface lens whose 8 mm stop (surface 3) sits
// behind the glass, so its paraxial entrance pupil (radius 5.266 mm) differs
// from the stop-free beam-aware cap (4 mm). The two radii disagree about the
// beam, which is what makes this the fixture that can tell which pupil a
// measure used.
func stoppedLensSystem() []types.Surface {
	return []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0.04, Thickness: 6.0, Material: types.Material{Key: "N-BK7"}, Diameter: 30.0},
		{ID: 2, Type: types.Sphere, Curvature: -0.04, Thickness: 4.0, Material: types.Material{}, Diameter: 30.0},
		{ID: 3, Type: types.Sphere, Curvature: 0, Thickness: 40.0, Material: types.Material{}, Diameter: 8.0},
		{ID: 4, Type: types.Sphere, Curvature: 0, Thickness: 0, Material: types.Material{}, Diameter: 30.0},
	}
}

// TestVignettingFactorUsesThePrescribedPupil pins the grid a constraint sees:
// the same prescribed pupil `chief` / `zoom` report — the stop's paraxial
// entrance pupil on the hex lattice. The old code passed no stop (falling back
// to the stop-free beam-aware cap) and a polar grid (which under-samples the
// rim), so the constraint and the reported vignetting described different
// pupils on the same design.
func TestVignettingFactorUsesThePrescribedPupil(t *testing.T) {
	gc := testGlassCatalog()
	surfaces := stoppedLensSystem()
	surface.Precompute(surfaces)

	const (
		stop   = 3
		field  = 10.0
		wl     = 0.00058756
		pupilZ = 20.0
	)
	op := types.ConstraintOperand{Measure: types.MeasureVignettingFactor, Active: true}
	prescribed := Evaluate(op, surfaces, field, gc, 64, 1.0, stop, pupilZ, 0)
	stopFree := Evaluate(op, surfaces, field, gc, 64, 1.0, 0, pupilZ, 0)

	points, _ := dls.TraceFieldGridWithType(gc, surfaces, stop, pupilZ, field,
		[]float64{0, 1}, wl, 1.0, 64, 0, 1, 0, nil, types.GridHex)
	pass := 0
	for _, p := range points {
		if p.OK {
			pass++
		}
	}
	want := float64(pass) / float64(len(points))
	if math.Abs(prescribed-want) > 1e-12 {
		t.Errorf("vignetting_factor = %v, want the prescribed hex grid's survival %v", prescribed, want)
	}
	if prescribed >= 1 {
		t.Errorf("prescribed vignetting = %v, want the clipped field below 1", prescribed)
	}
	if stopFree == prescribed {
		t.Errorf("vignetting_factor is %v with and without the stop: the stop does not select the pupil", prescribed)
	}
}

// TestRimGapAcrossStopPlane pins the handover case: a materialized stop is a
// plane inside an air gap, so the elements' clearance is measured across it
// rather than from the split piece on one side.
func TestRimGapAcrossStopPlane(t *testing.T) {
	air := types.Material{}
	glass := types.Material{ND: 1.5168}
	surfaces := []types.Surface{
		{ID: 1, Material: glass, Curvature: 1.0 / 50, Thickness: 4, Diameter: 20},
		{ID: 2, Material: air, Thickness: 0.4, Diameter: 20},
		{ID: 3, Material: air, Thickness: 10.0, Diameter: 8, Role: "stop"},
		{ID: 4, Material: glass, Curvature: -1.0 / 60, Thickness: 3, Diameter: 20},
	}
	op := types.ConstraintOperand{Kind: types.ConstraintInequalityLower, Measure: types.MeasureRimGap, Surface: 2, Lower: 0.2}
	got := Evaluate(op, surfaces, 0, nil, 0, 0, 3, 0, 0)
	noStop := []types.Surface{surfaces[0],
		{ID: 2, Material: air, Thickness: 10.4, Diameter: 20}, surfaces[3]}
	want := Evaluate(op, noStop, 0, nil, 0, 0, 0, 0, 0)
	if math.Abs(got-want) > 1e-9 {
		t.Fatalf("rim gap across the stop = %v, want %v", got, want)
	}
}
