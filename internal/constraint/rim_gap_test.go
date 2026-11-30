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
