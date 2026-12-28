package constraint

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/types"
)

// rimSystem is two elements with one air gap: a convex front surface and a
// concave back surface facing it, both with a 20 mm clear aperture.
func rimSystem(frontCurvature, backCurvature, thickness, diameter float64) []types.Surface {
	return []types.Surface{
		{ID: 1, Curvature: 0, Thickness: 5, Diameter: 20},
		{ID: 2, Curvature: frontCurvature, Thickness: thickness, Diameter: diameter},
		{ID: 3, Curvature: backCurvature, Thickness: 5, Diameter: diameter},
		{ID: 4, Curvature: 0, Thickness: 0, Diameter: 20},
	}
}

func TestRimGapFormula(t *testing.T) {
	// Flat surfaces: the rim gap is the vertex gap.
	flat := rimSystem(0, 0, 2, 20)
	if got := evaluateRimGap(flat, 2, 3); math.Abs(got-2) > 1e-12 {
		t.Fatalf("flat rim gap %v, want 2", got)
	}
	// Convex front (R = +50) facing a concave back (R = -50): both surfaces
	// curve into the gap, so the rim closes before the vertex does.
	s := rimSystem(0.02, -0.02, 2, 20)
	r := 10.0
	want := 2 + rimSag(&s[2], r) - rimSag(&s[1], r)
	if got := evaluateRimGap(s, 2, 3); math.Abs(got-want) > 1e-12 {
		t.Fatalf("curved rim gap %v, want %v", got, want)
	}
	if want >= 2 {
		t.Fatalf("the curved pair must close below the vertex gap: %v", want)
	}
	// Widening the aperture lowers the clearance further.
	wide := rimSystem(0.02, -0.02, 2, 30)
	if got, narrow := evaluateRimGap(wide, 2, 3), evaluateRimGap(s, 2, 3); got >= narrow {
		t.Fatalf("wider aperture must lower the rim gap: %v vs %v", got, narrow)
	}
}

func TestRimGapClampsToTheSurfaceEdge(t *testing.T) {
	// A surface whose curvature radius (|R| = 5) is smaller than the rim
	// (r = 10) cannot reach the rim: the hemisphere is its largest sag there.
	s := rimSystem(0.2, 0, 2, 20)
	got := evaluateRimGap(s, 2, 3)
	want := 2 + rimSag(&s[2], 10) - rimSag(&s[1], 10)
	if math.Abs(got-want) > 1e-12 {
		t.Fatalf("clamped rim gap %v, want %v", got, want)
	}
	if math.Abs(rimSag(&s[1], 10)-5) > 1e-9 {
		t.Fatalf("clamped sag %v, want the hemisphere radius 5", rimSag(&s[1], 10))
	}
}

func TestRimGapAutoBackSurface(t *testing.T) {
	s := rimSystem(0.02, -0.02, 2, 20)
	op := types.ConstraintOperand{
		Kind:    types.ConstraintInequalityLower,
		Measure: types.MeasureRimGap,
		Surface: 2,
		Lower:   0.2,
		Weight:  1,
		Active:  true,
	}
	want := evaluateRimGap(s, 2, 3)
	if got := Evaluate(op, s, 0, nil, 0, 0, 0, 0, 0); math.Abs(got-want) > 1e-12 {
		t.Fatalf("Evaluate(rim_gap) = %v, want %v", got, want)
	}
}

// TestRimGapsWalk pins the element-to-element walk behind zoom's min_rim_gap
// and the seed's rim gate: one entry per glass-to-air transition, the tightest
// pair and its air surface, a plane stop crossed, and a pair whose rims the
// document does not declare reported as undeclared.
func TestRimGapsWalk(t *testing.T) {
	// Element, air gap, element, air, element, back focus to the image plane.
	// The middle gap is split by a materialized plane stop.
	surfaces := []types.Surface{
		{ID: 1, Material: types.Material{ND: 1.5}, Thickness: 5, Diameter: 20},
		{ID: 2, Curvature: 0.02, Thickness: 1, Diameter: 20},
		{ID: 3, Material: types.Material{ND: 1.5}, Thickness: 4, Diameter: 20},
		{ID: 4, Thickness: 1, Diameter: 20},
		{ID: 9, Role: "stop", Thickness: 0.6, Diameter: 8},
		{ID: 5, Material: types.Material{ND: 1.5}, Thickness: 4, Diameter: 20},
		{ID: 6, Thickness: 30, Diameter: 20},
	}
	gaps := RimGaps(surfaces, nil)
	if len(gaps) != 2 {
		t.Fatalf("gaps = %+v, want the two element gaps (not the back focus)", gaps)
	}
	if gaps[0].Surface != 2 || gaps[1].Surface != 4 {
		t.Fatalf("gap surfaces = %d, %d, want 2, 4", gaps[0].Surface, gaps[1].Surface)
	}
	// The stop is crossed: the second gap is 1 + 0.6 mm of air, not 1 mm.
	if math.Abs(gaps[1].Gap-1.6) > 1e-9 {
		t.Fatalf("gap across the stop = %v, want 1.6", gaps[1].Gap)
	}
	best, at := MinRimGap(surfaces, nil)
	if at != 2 || math.Abs(best-gaps[0].Gap) > 1e-12 {
		t.Fatalf("MinRimGap = %v at %d, want %v at 2", best, at, gaps[0].Gap)
	}
	if !gaps[0].Declared || !gaps[1].Declared {
		t.Fatalf("declared flags = %+v, want both declared", gaps)
	}

	// A fit-managed pair (no diameters at all) has no rim to measure.
	open := append([]types.Surface(nil), surfaces...)
	for i := range open {
		open[i].Diameter = 0
	}
	for _, g := range RimGaps(open, nil) {
		if g.Declared {
			t.Fatalf("undeclared pair %d reported a rim", g.Surface)
		}
	}
}

// TestEdgeThicknessWalk pins the glass-edge report the seed's save and zoom
// share: one entry per piece of glass, measured at the element's own clear
// aperture rim, with the front surface naming it. A cemented group contributes
// one entry per element (each glass surface carries its own centre thickness).
func TestEdgeThicknessWalk(t *testing.T) {
	surfaces := []types.Surface{
		// Element A: front R=50, rear flat, 4 mm of glass, 20 mm clear.
		{ID: 1, Type: types.Sphere, Curvature: 1.0 / 50, Thickness: 4, Diameter: 20},
		// Element B (cemented): front flat, rear R=-20, 6 mm, 20 mm clear.
		{ID: 2, Type: types.Sphere, Curvature: 0, Thickness: 6, Diameter: 20},
		{ID: 3, Type: types.Sphere, Curvature: -1.0 / 20, Thickness: 0, Diameter: 20},
		// Elements take the material of the surface they start at.
	}
	surfaces[0].Material = types.Material{ND: 1.5168}
	surfaces[1].Material = types.Material{ND: 1.6}
	surfaces[2].Material = types.Material{}
	edges := EdgeThickness(surfaces, nil, 0, 0)
	if len(edges) != 2 {
		t.Fatalf("edges = %+v, want the two pieces of glass", edges)
	}
	if edges[0].Surface != 1 || edges[1].Surface != 2 {
		t.Fatalf("edge surfaces = %d, %d, want 1, 2", edges[0].Surface, edges[1].Surface)
	}
	r := 10.0
	wantA := 4 + Sagitta(surfaces[1].Curvature, r) - Sagitta(surfaces[0].Curvature, r)
	if math.Abs(edges[0].Thickness-wantA) > 1e-12 {
		t.Fatalf("element A edge %v, want %v", edges[0].Thickness, wantA)
	}
	// Element B is plano-convex facing the other way: the rim is thinner than
	// its centre by the rear surface's sag.
	wantB := 6 + Sagitta(surfaces[2].Curvature, r) - Sagitta(surfaces[1].Curvature, r)
	if math.Abs(edges[1].Thickness-wantB) > 1e-12 {
		t.Fatalf("element B edge %v, want %v", edges[1].Thickness, wantB)
	}
	if wantB >= 6 {
		t.Fatalf("fixture does not thin at the rim: %v", wantB)
	}
	// A (a convex front thinning at the rim) is the tightest of the two.
	if wantA >= wantB {
		t.Fatalf("fixture assumption broken: A %v, B %v", wantA, wantB)
	}
	best, at := MinEdgeThickness(surfaces, nil, 0, 0)
	if at != 1 || math.Abs(best-wantA) > 1e-12 {
		t.Fatalf("MinEdgeThickness = %v at %d, want %v at 1", best, at, wantA)
	}
	// The prescribed pupil widens the measurement radius: a wider rim is
	// thinner, so the reported edge can only fall.
	wide, _ := MinEdgeThickness(surfaces, nil, 0, 40)
	if wide > best {
		t.Fatalf("a wider prescribed pupil raised the edge: %v -> %v", best, wide)
	}
}
