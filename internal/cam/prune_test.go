package cam

import (
	"fmt"
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/paraxial"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

// pruneSurfacesWithPlane splits the fixture's first airspace with a zero-power
// plane, giving four cam airspaces of which 2 and 99 are exactly redundant: a
// cam solver can only see their sum.
func pruneSurfacesWithPlane() []types.Surface {
	src := camSurfaces()
	out := make([]types.Surface, 0, len(src)+1)
	for _, surf := range src {
		if surf.ID == 2 {
			surf.Thickness = 6
			out = append(out, surf)
			out = append(out, types.Surface{
				ID: 99, Type: types.Sphere, Thickness: 6,
				Material: types.Material{}, Diameter: 40,
			})
			continue
		}
		out = append(out, surf)
	}
	return out
}

// pruneState returns the fixture's base EFL and image-plane Z.
func pruneState(t *testing.T) (float64, float64) {
	t.Helper()
	s := pruneSurfacesWithPlane()
	surface.Precompute(s)
	gc := camGC()
	efl := paraxial.Compute(types.System{Surfaces: s}, camWavelength, gc, 0, nil).FocalLength
	if efl == 0 {
		t.Fatal("fixture is afocal; the test needs a focal system")
	}
	return efl, s[len(s)-1].PhysicalZ
}

// pruneFixture returns three positions and the four-airspace solve options.
func pruneFixture(t *testing.T) ([]Config, Options) {
	t.Helper()
	baseEFL, planeZ := pruneState(t)
	targets := []float64{baseEFL * 0.94, baseEFL, baseEFL * 1.06}
	configs := make([]Config, 0, len(targets))
	for i, efl := range targets {
		configs = append(configs, Config{
			ID:        fmt.Sprintf("config%d", i),
			Surfaces:  pruneSurfacesWithPlane(),
			TargetEFL: efl,
		})
	}
	return configs, Options{
		Surfaces:       []int{2, 99, 4, 6},
		ImagePlane:     7,
		ImagePlaneZ:    planeZ,
		HoldImagePlane: true,
		Wavelength:     camWavelength,
		Tolerance:      1e-9,
	}
}

// thicknessOf returns one config's thickness for a surface ID.
func thicknessOf(t *testing.T, c Config, id int) float64 {
	t.Helper()
	for _, s := range c.Surfaces {
		if s.ID == id {
			return s.Thickness
		}
	}
	t.Fatalf("config %q has no surface %d", c.ID, id)
	return 0
}

// TestPruneDropsOneRedundantAirspace is the core case: four airspaces, three
// conditions, one of them exactly redundant. The prune keeps the original
// group gaps (2, 4, 6) and fixes the inserted plane, because the tie on travel
// falls back to the surface order.
func TestPruneDropsOneRedundantAirspace(t *testing.T) {
	configs, opts := pruneFixture(t)
	gc := camGC()

	res, err := Prune(configs, gc, PruneOptions{Solve: opts, Mode: PruneDropOne, Fix: FixReference})
	if err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if !res.Applied {
		t.Fatalf("not applied: %s", res.Reason)
	}
	wantKeep := []int{2, 4, 6}
	if fmt.Sprint(res.Surfaces) != fmt.Sprint(wantKeep) {
		t.Errorf("kept %v, want %v", res.Surfaces, wantKeep)
	}
	if len(res.Dropped) != 1 || res.Dropped[0].Surface != 99 {
		t.Fatalf("dropped %+v, want only surface 99", res.Dropped)
	}
	if !res.Dropped[0].Uniform {
		t.Errorf("dropped surface 99 is not uniform")
	}
	fixed := res.Dropped[0].Fixed
	for _, cr := range res.Chosen.Result.Configs {
		if !cr.Converged {
			t.Errorf("%s did not converge", cr.ID)
		}
		if got := thicknessOf(t, Config{ID: cr.ID, Surfaces: cr.Surfaces}, 99); math.Abs(got-fixed) > 1e-12 {
			t.Errorf("%s: surface 99 = %v, want the fixed %v", cr.ID, got, fixed)
		}
	}
	if !res.Chosen.Result.Converged {
		t.Errorf("the reduced solve reports converged = false")
	}
	// The full solve is still reported alongside for diagnostics.
	if res.Chosen.Keep[0] != 2 || len(res.Chosen.Result.Configs) != 3 {
		t.Errorf("chosen candidate = %+v", res.Chosen)
	}
}

// TestPruneRefusesWhenEveryCandidateFails pins the three-airspace case: the
// three conditions need three independent airspaces, so dropping any of them
// cannot converge and the result is an unapplied report, not an error.
func TestPruneRefusesWhenEveryCandidateFails(t *testing.T) {
	gc := camGC()
	_, planeZ := baseState(t, gc)
	opts, _ := testOptions(t, gc)
	baseEFL := 0.0
	{
		s := camSurfaces()
		surface.Precompute(s)
		baseEFL = paraxial.Compute(types.System{Surfaces: s}, camWavelength, gc, 0, nil).FocalLength
	}
	var configs []Config
	for i, f := range []float64{0.94, 1.0, 1.06} {
		configs = append(configs, Config{
			ID:        fmt.Sprintf("config%d", i),
			Surfaces:  camSurfaces(),
			TargetEFL: baseEFL * f,
		})
	}
	opts.ImagePlaneZ = planeZ

	res, err := Prune(configs, gc, PruneOptions{Solve: opts, Mode: PruneDropOne, Fix: FixReference})
	if err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if res.Applied {
		t.Fatalf("applied a reduction of an already minimal set")
	}
	if fmt.Sprint(res.Surfaces) != fmt.Sprint(opts.Surfaces) {
		t.Errorf("surfaces = %v, want the untouched %v", res.Surfaces, opts.Surfaces)
	}
	if res.Reason == "" {
		t.Errorf("no reason reported for the unapplied result")
	}
	if res.Chosen == nil || res.Chosen.Feasible {
		t.Errorf("best candidate = %+v, want the closest infeasible one", res.Chosen)
	}
}

// TestPruneMinCountFindsTheSmallestSet checks that --min-count walks the sizes
// and settles on three; two cannot hold three conditions.
func TestPruneMinCountFindsTheSmallestSet(t *testing.T) {
	configs, opts := pruneFixture(t)
	gc := camGC()

	res, err := Prune(configs, gc, PruneOptions{Solve: opts, Mode: PruneMinCount, Fix: FixReference})
	if err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if !res.Applied {
		t.Fatalf("not applied: %s", res.Reason)
	}
	if len(res.Surfaces) != 3 {
		t.Errorf("kept %v, want three airspaces", res.Surfaces)
	}
}

// TestPruneRespectsKeepAndFreeze checks the forced membership: a frozen
// redundant airspace is the one dropped, and a kept airspace survives.
func TestPruneRespectsKeepAndFreeze(t *testing.T) {
	configs, opts := pruneFixture(t)
	gc := camGC()

	frozen, err := Prune(configs, gc, PruneOptions{
		Solve: opts, Mode: PruneDropOne, Fix: FixReference, Freeze: []int{99},
	})
	if err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if !frozen.Applied {
		t.Fatalf("freeze 99 not applied: %s", frozen.Reason)
	}
	if len(frozen.Dropped) != 1 || frozen.Dropped[0].Surface != 99 {
		t.Errorf("dropped %+v, want 99", frozen.Dropped)
	}

	kept, err := Prune(configs, gc, PruneOptions{
		Solve: opts, Mode: PruneDropOne, Fix: FixReference, Keep: []int{4},
	})
	if err != nil {
		t.Fatalf("Prune: %v", err)
	}
	found := false
	for _, id := range kept.Surfaces {
		if id == 4 {
			found = true
		}
	}
	if !found {
		t.Errorf("kept %v although surface 4 was required", kept.Surfaces)
	}

	if _, err := Prune(configs, gc, PruneOptions{
		Solve: opts, Mode: PruneDropOne, Keep: []int{4}, Freeze: []int{4},
	}); err == nil {
		t.Errorf("a surface both kept and frozen was accepted")
	}
}

// TestPruneDeterministic pins the choice across runs, fixed thickness
// included.
func TestPruneDeterministic(t *testing.T) {
	configs, opts := pruneFixture(t)
	gc := camGC()

	run := func() PruneResult {
		res, err := Prune(configs, gc, PruneOptions{Solve: opts, Mode: PruneDropOne, Fix: FixSearch})
		if err != nil {
			t.Fatalf("Prune: %v", err)
		}
		return res
	}
	a, b := run(), run()
	if fmt.Sprint(a.Surfaces) != fmt.Sprint(b.Surfaces) {
		t.Errorf("kept %v then %v", a.Surfaces, b.Surfaces)
	}
	if len(a.Dropped) != len(b.Dropped) {
		t.Fatalf("dropped %+v then %+v", a.Dropped, b.Dropped)
	}
	for i := range a.Dropped {
		if a.Dropped[i] != b.Dropped[i] {
			t.Errorf("dropped[%d] %+v then %+v", i, a.Dropped[i], b.Dropped[i])
		}
	}
}

// TestPruneMaxTravelRejectsLongStrokes: a limit the reduced cam cannot meet
// leaves the document alone.
func TestPruneMaxTravelRejectsLongStrokes(t *testing.T) {
	configs, opts := pruneFixture(t)
	gc := camGC()

	res, err := Prune(configs, gc, PruneOptions{
		Solve: opts, Mode: PruneDropOne, Fix: FixReference, MaxTravel: 0.1,
	})
	if err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if res.Applied {
		t.Fatalf("applied with a 0.1 mm travel limit: %+v", res.Dropped)
	}
	if res.Reason == "" {
		t.Errorf("no reason for the travel rejection")
	}
}

// TestPruneRanksReportTheRedundancy checks the diagnostic rank analysis: the
// four columns span three directions and the redundant one is reported last.
func TestPruneRanksReportTheRedundancy(t *testing.T) {
	configs, opts := pruneFixture(t)
	opts.Surfaces = []int{2, 99, 4, 6}
	res, err := Prune(configs, camGC(), PruneOptions{Solve: opts, Mode: PruneDropOne, Fix: FixReference})
	if err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if len(res.Ranks) != len(configs) {
		t.Fatalf("ranks = %d rows, want %d", len(res.Ranks), len(configs))
	}
	for _, rk := range res.Ranks {
		if rk.Rank != 3 {
			t.Errorf("%s: rank %d, want 3", rk.Config, rk.Rank)
		}
		if len(rk.Columns) != 4 {
			t.Errorf("%s: %d columns, want 4", rk.Config, len(rk.Columns))
		}
		last := rk.Columns[len(rk.Columns)-1]
		if last != 2 && last != 99 {
			t.Errorf("%s: redundant column %d, want one of the split pair", rk.Config, last)
		}
	}
}

// TestPruneRespectsTheMinAirspace: when a floor is set, an applied candidate
// keeps every kept airspace at or above it (or the search refuses to apply).
func TestPruneRespectsTheMinAirspace(t *testing.T) {
	configs, opts := pruneFixture(t)
	opts.MinAirspace = 2.0

	res, err := Prune(configs, camGC(), PruneOptions{
		Solve: opts, Mode: PruneDropOne, Fix: FixReference,
	})
	if err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if !res.Applied {
		if res.Reason == "" {
			t.Errorf("unapplied floor search has no reason")
		}
		return
	}
	for _, cr := range res.Chosen.Result.Configs {
		for _, a := range cr.Airspaces {
			if a.To < 2.0-1e-9 {
				t.Errorf("%s: surface %d ended at %v, below the 2 mm floor", cr.ID, a.Surface, a.To)
			}
		}
	}
}

// TestPruneDoesNotMutateTheInputs pins the purity contract.
func TestPruneDoesNotMutateTheInputs(t *testing.T) {
	configs, opts := pruneFixture(t)
	before := fmt.Sprint(configs[0].Surfaces)
	if _, err := Prune(configs, camGC(), PruneOptions{Solve: opts, Mode: PruneDropOne}); err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if after := fmt.Sprint(configs[0].Surfaces); after != before {
		t.Errorf("the input surfaces changed:\n%s\n%s", before, after)
	}
}
