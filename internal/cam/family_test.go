package cam

import (
	"github.com/onohiroki/rayweaver/internal/types"
	"math"
	"testing"
)

// TestSolveFamilyIsPathDependent pins the property the seed's wiring rests on:
// the cam's conditions leave a family, so the answer depends on where the
// iteration starts. Two layouts 20 % apart both reach the targets exactly and
// still differ by millimetres — neither is wrong, and the solver reports the
// point it happened to reach. That is why the seed solves the cam with one
// solver (the CPU's prep) instead of letting a second one pick another point
// (docs/methods/cam.md, "The family, measured").
func TestSolveFamilyIsPathDependent(t *testing.T) {
	gc := camGC()
	baseEFL, planeZ := baseState(t, gc)
	opts, _ := testOptions(t, gc)
	opts.HoldImagePlane = false // two conditions against three airspaces: a family

	solve := func(start []types.Surface) ConfigResult {
		t.Helper()
		res, err := Solve([]Config{{ID: "wide", Surfaces: start, TargetEFL: baseEFL}}, gc, opts)
		if err != nil {
			t.Fatal(err)
		}
		return res.Configs[0]
	}
	a := solve(camSurfaces())
	if !a.Converged {
		t.Fatalf("the base layout did not converge: efl %.3g focus %.3g", a.ResidualEFL, a.ResidualFocus)
	}

	// The perturbation the family measurement used: 20 % on every airspace.
	start := camSurfaces()
	for k := range start {
		switch start[k].ID {
		case 2, 4, 6:
			start[k].Thickness *= 1.2
		}
	}
	b := solve(start)
	if !b.Converged {
		t.Fatalf("the perturbed layout did not converge: efl %.3g focus %.3g", b.ResidualEFL, b.ResidualFocus)
	}

	for _, cr := range []ConfigResult{a, b} {
		if math.Abs(cr.ResidualEFL) > 1e-6 || math.Abs(cr.ResidualFocus) > 1e-6 {
			t.Fatalf("a member misses the conditions: efl %.3g focus %.3g", cr.ResidualEFL, cr.ResidualFocus)
		}
	}

	diff := 0.0
	for k := range a.Airspaces {
		if d := math.Abs(a.Airspaces[k].To - b.Airspaces[k].To); d > diff {
			diff = d
		}
	}
	if diff < 1e-3 {
		t.Fatalf("the two starts reached the same point (max difference %.3g mm): the family is not visible", diff)
	}
	if math.Abs(planeZ) <= 0 {
		t.Fatalf("fixture has no image plane")
	}
	t.Logf("two starts, both on target, max airspace difference %.3g mm", diff)
}
