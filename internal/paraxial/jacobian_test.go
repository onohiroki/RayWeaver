package paraxial

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

// jacobianTestSystem is a two-element air/glass system with a real back focus:
// a positive front element, a rear one, and a detector plane behind them.
func jacobianTestSystem() []types.Surface {
	mk := func(id int, c, t, nd float64) types.Surface {
		s := types.Surface{ID: id, Type: types.Sphere, Curvature: c, Thickness: t}
		if nd > 1 {
			s.Material = types.Material{ND: nd, VD: 55}
		}
		return s
	}
	surfaces := []types.Surface{
		mk(1, 1.0/60, 6, 1.5168),
		mk(2, -1.0/40, 2, 0),
		mk(3, 1.0/50, 4, 1.6204),
		mk(4, 1.0/120, 38, 0),
		mk(5, 0, 0, 0),
	}
	for i := range surfaces {
		surface.SetCurvature(&surfaces[i], surfaces[i].Curvature)
	}
	return surfaces
}

func TestFirstOrderJacobianMatchesFiniteDifference(t *testing.T) {
	surfaces := jacobianTestSystem()
	gc := glass.NewCatalog()
	idx := resolveIndices(surfaces, 0.00058756, gc)
	var scratch FirstOrderScratch
	dE, dB, ok := scratch.Jacobian(surfaces, idx)
	if !ok {
		t.Fatal("Jacobian reported no first order")
	}

	fd := func(which func(FirstOrder) float64, at int) float64 {
		const h = 1e-7
		plus := append([]types.Surface(nil), surfaces...)
		minus := append([]types.Surface(nil), surfaces...)
		surface.SetCurvature(&plus[at], plus[at].Curvature+h)
		surface.SetCurvature(&minus[at], minus[at].Curvature-h)
		fp := FirstOrderWithIndices(plus, resolveIndices(plus, 0.00058756, gc))
		fm := FirstOrderWithIndices(minus, resolveIndices(minus, 0.00058756, gc))
		if !fp.OK || !fm.OK {
			t.Fatalf("finite difference system failed")
		}
		// Central difference in curvature.
		return (which(fp) - which(fm)) / (2 * h)
	}
	efl := func(f FirstOrder) float64 { return f.FocalLength }
	bfl := func(f FirstOrder) float64 { return f.BackFocalDistance }

	for i := range surfaces {
		want := fd(efl, i)
		got := dE[i]
		if math.Abs(got-want) > 1e-4*math.Max(1, math.Abs(want)) {
			t.Errorf("surface %d: dEFL/dc = %g, finite difference %g", surfaces[i].ID, got, want)
		}
		wantB := fd(bfl, i)
		gotB := dB[i]
		if math.Abs(gotB-wantB) > 1e-4*math.Max(1, math.Abs(wantB)) {
			t.Errorf("surface %d: dBFD/dc = %g, finite difference %g", surfaces[i].ID, gotB, wantB)
		}
	}
}
