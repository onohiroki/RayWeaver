package constraint

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/types"
)

func surfaceGapFixture() []types.Surface {
	return []types.Surface{
		{ID: 1, Material: types.Material{ND: 1.5}, Thickness: 5, Diameter: 20},
		{ID: 2, Thickness: 2, Diameter: 20},
		{ID: 3, Role: "stop", Thickness: 1, Diameter: 8},
		{ID: 4, Material: types.Material{ND: 1.6}, Thickness: 4, Diameter: 20},
		{ID: 5, Thickness: 50, Diameter: 20},
		{ID: 6, Thickness: 0, Diameter: 30},
	}
}

func TestSurfaceGapPairsWalk(t *testing.T) {
	s := surfaceGapFixture()
	pairs := SurfaceGapPairs(s)
	if len(pairs) != 3 {
		t.Fatalf("pairs = %+v, want edge 1->2, rim 2->4, edge 4->5", pairs)
	}
	want := []SurfaceGapPair{
		{Front: 1, Back: 2, Kind: SurfaceGapEdge},
		{Front: 2, Back: 4, Kind: SurfaceGapRim},
		{Front: 4, Back: 5, Kind: SurfaceGapEdge},
	}
	for i := range want {
		if pairs[i] != want[i] {
			t.Errorf("pair[%d] = %+v, want %+v", i, pairs[i], want[i])
		}
	}
	gaps := SurfaceGaps(s, nil, 0, 0)
	if len(gaps) != 3 {
		t.Fatalf("SurfaceGaps = %+v, want 3 rows", gaps)
	}
	// Flat surfaces: gap equals vertex gap; the materialized stop's 1 mm
	// thickness belongs to the rim gap (2 mm air + 1 mm stop).
	if math.Abs(gaps[0].Gap-5) > 1e-12 || math.Abs(gaps[1].Gap-3) > 1e-12 || math.Abs(gaps[2].Gap-4) > 1e-12 {
		t.Errorf("flat gaps = %v/%v/%v, want 5/3/4", gaps[0].Gap, gaps[1].Gap, gaps[2].Gap)
	}
	if gaps[1].Kind != SurfaceGapRim || gaps[1].VertexGap != 3 {
		t.Errorf("rim gap = %+v, want kind rim with vertex gap 3", gaps[1])
	}
}

func TestSurfaceGapDetectsCrossedEdge(t *testing.T) {
	// Front R=10 at rim h=10 reaches sag 10; back R=100 sag ~0.5, so a 5 mm
	// centre thickness leaves ~-4.5 mm at the rim (the two surfaces cross).
	s := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0.1, Thickness: 5, Material: types.Material{ND: 1.5168}, Diameter: 20},
		{ID: 2, Type: types.Sphere, Curvature: 0.01, Thickness: 25, Material: types.Material{}, Diameter: 20},
	}
	g, ok := SurfaceGapBetween(s, 1, 2, SurfaceGapEdge, nil, 0, 0, 0)
	if !ok {
		t.Fatal("SurfaceGapBetween failed")
	}
	if g.HMax != 10 {
		t.Errorf("HMax = %v, want declared rim radius 10", g.HMax)
	}
	// Evaluate the expected rim gap with the real sag formula.
	back := math.Pow(10, 2) / (100 * (1 + math.Sqrt(1-math.Pow(10, 2)/(100*100))))
	front := math.Pow(10, 2) / (10 * (1 + 0))
	want := 5 + back - front
	if math.Abs(g.Gap-want) > 1e-9 {
		t.Errorf("gap = %v, want %v (front sag %v, back sag %v)", g.Gap, want, front, back)
	}
	if !(g.Gap < 0) {
		t.Errorf("crossed edge reported gap %v, want negative", g.Gap)
	}
	if g.Radius != 10 {
		t.Errorf("minimum at radius %v, want rim 10", g.Radius)
	}

	// A prescribed pupil wider than a declared diameter must not enlarge the
	// measured rim past the physical aperture: the fixed diameter clips the
	// beam and a declared rim cannot be evaluated beyond its edge.
	g2, _ := SurfaceGapBetween(s, 1, 2, SurfaceGapEdge, nil, 0, 40, 0)
	if g2.HMax != 10 || math.Abs(g2.Gap-g.Gap) > 1e-12 {
		t.Errorf("wide pupil changed declared rim: %+v vs %+v", g2, g)
	}
}

func TestSurfaceGapUsesPupilWhenApertureUndeclared(t *testing.T) {
	s := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0.1, Thickness: 5, Material: types.Material{ND: 1.5}},
		{ID: 2, Type: types.Sphere, Curvature: 0.01, Thickness: 25},
	}
	g, ok := SurfaceGapBetween(s, 1, 2, SurfaceGapEdge, nil, 0, 20, 0)
	if !ok {
		t.Fatal("SurfaceGapBetween failed")
	}
	if g.HMax != 10 {
		t.Errorf("HMax = %v, want pupil radius 10 when no diameter is declared", g.HMax)
	}
	if !(g.Gap < 0) {
		t.Errorf("gap = %v, want negative at pupil rim 10", g.Gap)
	}
}

func TestSurfaceGapAsphereProfile(t *testing.T) {
	// A flat base with a positive h^4 term bulges the front surface toward
	// the back; the barrier must use the asphere coefficients, not just the
	// base curvature.
	flat := []types.Surface{
		{ID: 1, Thickness: 5, Diameter: 20, Material: types.Material{ND: 1.5}},
		{ID: 2, Thickness: 25, Diameter: 20},
	}
	asphere := append([]types.Surface(nil), flat...)
	asphere[0].Type = types.AspherePolynomial
	asphere[0].Coefficients = []float64{2e-4} // 2e-4 * 10^4 = 2 mm at rim
	flatGap, _ := SurfaceGapBetween(flat, 1, 2, SurfaceGapEdge, nil, 0, 0, 0)
	aspGap, _ := SurfaceGapBetween(asphere, 1, 2, SurfaceGapEdge, nil, 0, 0, 0)
	if math.Abs(flatGap.Gap-5) > 1e-12 {
		t.Fatalf("flat gap = %v, want 5", flatGap.Gap)
	}
	if math.Abs(aspGap.Gap-3) > 1e-9 {
		t.Errorf("asphere gap = %v, want 3 (front sag 2 mm at rim)", aspGap.Gap)
	}
}
