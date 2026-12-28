package optimize

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/constraint"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

func crossingGapOptimizer(s1Min, s1Max, s2Min, s2Max float64, vars bool) *Optimizer {
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-BK7", ND: 1.5168, VD: 64.17})
	surfaces := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0.1, Thickness: 5.0, Material: types.Material{Key: "N-BK7"}, Diameter: 20.0, Role: "stop"},
		{ID: 2, Type: types.Sphere, Curvature: 0.01, Thickness: 25.0, Material: types.Material{}, Diameter: 20.0},
		{ID: 3, Type: types.Sphere, Curvature: 0, Thickness: 0, Material: types.Material{}, Diameter: 100.0},
	}
	surface.Precompute(surfaces)
	var variables []Variable
	if vars {
		variables = []Variable{
			{Name: "s1_curvature", SurfaceID: 1, Param: "curvature", Min: s1Min, Max: s1Max},
			{Name: "s2_curvature", SurfaceID: 2, Param: "curvature", Min: s2Min, Max: s2Max},
		}
	}
	return NewOptimizer(Config{
		Surfaces:     surfaces,
		Variables:    variables,
		GlassCatalog: gc,
		StopSurface:  1,
		RefSurface:   3,
		Fields:       []types.FieldItem{{ID: 0, AngleDeg: 0, Weight: 1}},
		MeritTerms: []MeritTerm{{
			Kind: MeritSpotRMS, FieldAngle: 0, FieldIndex: 0, FieldWeight: 1,
			Wavelength: 0.00058756, WavWeight: 1, Weight: 1,
		}},
		NumRays:    32,
		GridMargin: 1.0,
		MaxIter:    40,
		Mu:         0.01,
	})
}

func sumResidualSquares(rs []float64) float64 {
	s := 0.0
	for _, r := range rs {
		s += r * r
	}
	return s
}

func TestSurfaceGapBarrierPenalizesCrossedGeometry(t *testing.T) {
	opt := crossingGapOptimizer(0.05, 0.2, 0.0, 0.08, true)
	x := opt.InitialState()

	if vs := opt.SurfaceGapViolations(x); len(vs) == 0 {
		t.Fatal("initial crossing singlet reported no surface-gap violation")
	}
	merit := opt.EvaluateMerit(x)
	bd := opt.MeritBreakdown(x)
	penalty, ok := bd["surface_gap"]
	if !ok || !(penalty > 0) {
		t.Fatalf("MeritBreakdown surface_gap = %v (present=%v), want a positive barrier penalty", penalty, ok)
	}
	if got := sumResidualSquares(opt.ComputeResiduals(x)); math.Abs(got-merit) > 1e-6*math.Max(1, merit) {
		t.Errorf("Σ residual² = %v, EvaluateMerit = %v (barrier not in residual path)", got, merit)
	}

	// Move the two curvatures to a separated trial: the barrier vanishes and
	// the audit passes, so a valid design's merit is unchanged by the guard.
	xSep := append([]float64(nil), x...)
	xSep[0], xSep[1] = 0.07, 0.01
	if vs := opt.SurfaceGapViolations(xSep); len(vs) != 0 {
		t.Fatalf("separated trial still violates: %+v", vs)
	}
	bdSep := opt.MeritBreakdown(xSep)
	if got := bdSep["surface_gap"]; got != 0 {
		t.Errorf("separated trial surface_gap = %v, want 0", got)
	}
	sepMerit := opt.EvaluateMerit(xSep)
	if sum := sumResidualSquares(opt.ComputeResiduals(xSep)); math.Abs(sum-sepMerit) > 1e-9*math.Max(1, sepMerit) {
		t.Errorf("separated Σ residual² = %v, EvaluateMerit = %v", sum, sepMerit)
	}
}

func TestRepairFeasibilityClearsCrossedSurface(t *testing.T) {
	opt := crossingGapOptimizer(0.05, 0.2, 0.0, 0.08, true)
	x0 := opt.InitialState()
	if len(opt.SurfaceGapViolations(x0)) == 0 {
		t.Fatal("setup: initial point is not crossed")
	}
	rx, changed := opt.RepairFeasibility(x0)
	if !changed {
		t.Fatal("RepairFeasibility did not clear a repairable crossed surface")
	}
	if vs := opt.SurfaceGapViolations(rx); len(vs) != 0 {
		t.Errorf("repaired point still has surface-gap violations: %+v", vs)
	}
	if rx[0] < 0.05-1e-9 || rx[0] > 0.2+1e-9 || rx[1] < 0 || rx[1] > 0.08+1e-9 {
		t.Errorf("repair escaped variable bounds: %v", rx)
	}
}

func TestOptimizeReturnsSeparatedDesign(t *testing.T) {
	opt := crossingGapOptimizer(0.05, 0.2, 0.0, 0.08, true)
	res := opt.Optimize()
	if res.Status == "infeasible_geometry" {
		t.Fatalf("optimize failed surface separation: %+v", res.SurfaceSeparation)
	}
	if res.SurfaceSeparation == nil {
		t.Fatal("Optimize returned no SurfaceSeparation report")
	}
	if len(res.SurfaceSeparation.Violations) != 0 {
		t.Errorf("final surface separation violations = %+v", res.SurfaceSeparation.Violations)
	}
	if res.SurfaceSeparation.MinGap < res.SurfaceSeparation.Margin-minSurfaceGapTestTol {
		t.Errorf("final min gap = %v, want >= margin %v", res.SurfaceSeparation.MinGap, res.SurfaceSeparation.Margin)
	}
	x := make([]float64, len(res.Variables))
	for i, vs := range res.Variables {
		x[i] = vs.After
	}
	final, _ := opt.FinalConfigs(x)
	for ci := range opt.configs {
		cfg := &opt.configs[ci]
		for _, g := range constraint.SurfaceGaps(final[cfg.id], opt.gc, cfg.stopSurface, 0) {
			if g.Gap < res.SurfaceSeparation.Margin-minSurfaceGapTestTol {
				t.Errorf("final config %q pair %d->%d gap %v below margin %v", cfg.id, g.Front, g.Back, g.Gap, res.SurfaceSeparation.Margin)
			}
		}
	}
}

const minSurfaceGapTestTol = 1e-6

func TestOptimizeFailsUnrepairableCrossedGeometry(t *testing.T) {
	// Both variables are pinned at the crossing geometry: no point inside the
	// box is separated, so the solve must report failure rather than shipping
	// a crossed design as converged.
	opt := crossingGapOptimizer(0.1, 0.1, 0.01, 0.01, true)
	res := opt.Optimize()
	if res.Status != "infeasible_geometry" {
		t.Fatalf("status = %q, want infeasible_geometry (sep=%+v)", res.Status, res.SurfaceSeparation)
	}
	if res.SurfaceSeparation == nil || len(res.SurfaceSeparation.Violations) == 0 {
		t.Fatalf("failed geometry reported no violations: %+v", res.SurfaceSeparation)
	}
	if res.SurfaceSeparation.Violations[0].Kind != string(constraint.SurfaceGapEdge) {
		t.Errorf("violation kind = %q, want edge", res.SurfaceSeparation.Violations[0].Kind)
	}
}

func TestSurfaceGapBarrierCanBeDisabled(t *testing.T) {
	opt := crossingGapOptimizer(0.05, 0.2, 0.0, 0.08, true)
	opt.SetSurfaceGapOptions(0, 0)
	x := opt.InitialState()
	if _, ok := opt.MeritBreakdown(x)["surface_gap"]; ok {
		t.Error("surface_gap penalty present after margin was disabled")
	}
	// The audit honours the disabled margin (no required separation).
	if res := opt.SurfaceSeparation(x); res.Margin != 0 || len(res.Violations) != 0 {
		t.Errorf("disabled audit = %+v, want margin 0 and no violations", res)
	}
}
