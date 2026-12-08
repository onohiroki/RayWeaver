package constraint

import (
	"math"
	"testing"

	"github.com/hiroki/rayweaver/internal/types"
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
