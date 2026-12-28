package optimize

import (
	"testing"

	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

// recoverySinglet is a one-element system whose 30-degree chief ray is lost at
// the initial strongly curved back surface. The soft-margin recovery can
// restore it by moving the back curvature locally toward a passing geometry.
func recoverySinglet(c2 float64, minC, maxC float64) (*Optimizer, []types.Surface) {
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-BK7", ND: 1.5168, VD: 64.17})
	surfaces := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0, Thickness: 5.0, Material: types.Material{Key: "N-BK7"}, Diameter: 20.0, Role: "stop"},
		{ID: 2, Type: types.Sphere, Curvature: c2, Thickness: 30.0, Material: types.Material{}, Diameter: 30.0},
		{ID: 3, Type: types.Sphere, Curvature: 0, Thickness: 0, Material: types.Material{}, Diameter: 100.0},
		{ID: 4, Type: types.Sphere, Curvature: 0, Thickness: 0, Material: types.Material{}, Diameter: 100.0},
	}
	surface.Precompute(surfaces)
	opt := NewOptimizer(Config{
		Surfaces:     surfaces,
		GlassCatalog: gc,
		Variables: []Variable{{
			Name: "s2_curvature", SurfaceID: 2, Param: "curvature", Min: minC, Max: maxC,
		}},
		Fields: []types.FieldItem{{ID: 0, AngleDeg: 0, Weight: 1}, {ID: 1, AngleDeg: 30, Weight: 1}},
		MeritTerms: []MeritTerm{
			{Kind: MeritSpotRMS, FieldAngle: 0, FieldIndex: 0, FieldWeight: 1, Wavelength: 0.0005876, WavWeight: 1, Weight: 1},
			{Kind: MeritSpotRMS, FieldAngle: 30, FieldIndex: 1, FieldWeight: 1, Wavelength: 0.0005876, WavWeight: 1, Weight: 1},
		},
		StopSurface: 1,
		RefSurface:  4,
		NumRays:     32,
		GridMargin:  1.0,
		MaxIter:     40,
		Mu:          0.01,
	})
	return opt, surfaces
}

func TestSoftMarginRecoveryRestoresLostRay(t *testing.T) {
	opt, _ := recoverySinglet(0.3, -0.3, 0.3)
	x0 := opt.InitialState()
	if opt.maxFieldPasses(x0) {
		t.Fatal("initial 30-degree chief ray unexpectedly passes")
	}
	score0, feasible0, valid0 := opt.softMarginScore(x0)
	if !valid0 || feasible0 || !(score0 < 0) {
		t.Fatalf("initial soft margin = (%v, feasible=%v, valid=%v), want a valid negative violation", score0, feasible0, valid0)
	}
	// Recovery is opt-in: the default optimiser must leave x unchanged.
	if _, changed := opt.RepairFeasibility(x0); changed {
		t.Fatal("default (opt-in) recovery changed x")
	}
	if stats := opt.MaxFieldRecoveryStats(); stats != nil {
		t.Errorf("default recovery stats = %+v, want nil", stats)
	}
	enabled := true
	opt.SetMaxFieldRecovery(&types.MaxFieldRecoveryConfig{Enabled: &enabled})
	rx, changed := opt.RepairFeasibility(x0)
	if !changed {
		t.Fatal("RepairFeasibility did not repair a failing max-field ray")
	}
	if !opt.maxFieldPasses(rx) {
		t.Errorf("repaired x = %v still fails the 30-degree chief ray", rx)
	}
	if rx[0] < -0.3 || rx[0] > 0.3 {
		t.Errorf("repaired curvature = %v is outside the variable bounds", rx[0])
	}
	if rx[0] == x0[0] {
		t.Errorf("repaired curvature did not move from %v", x0[0])
	}
	stats := opt.MaxFieldRecoveryStats()
	if stats == nil || stats.Attempts != 1 || stats.Repairs != 1 || stats.Steps == 0 {
		t.Errorf("recovery stats = %+v, want one attempt/repair with steps", stats)
	}

	disabled := false
	opt.SetMaxFieldRecovery(&types.MaxFieldRecoveryConfig{Enabled: &disabled})
	if _, changed := opt.RepairFeasibility(x0); changed {
		t.Error("disabled recovery still changed x")
	}
}

func TestSoftMarginRecoveryRespectsBounds(t *testing.T) {
	// The local recovery must stay inside the declared variable box even when
	// the start is at its edge.
	opt, _ := recoverySinglet(0.3, 0.0, 0.3)
	x0 := opt.InitialState()
	enabled := true
	opt.SetMaxFieldRecovery(&types.MaxFieldRecoveryConfig{Enabled: &enabled})
	rx, _ := opt.RepairFeasibility(x0)
	if len(rx) != 1 {
		t.Fatalf("repaired x length = %d, want 1", len(rx))
	}
	if rx[0] < 0.0-1e-12 || rx[0] > 0.3+1e-12 {
		t.Errorf("repaired curvature = %v escaped bounds [0, 0.3]", rx[0])
	}
}

func TestSoftMarginRecoveryUsesSurvivalTarget(t *testing.T) {
	opt, _ := recoverySinglet(0.3, -0.3, 0.3)
	threshold := 0.5
	enabled := true
	opt.SetMaxFieldRecovery(&types.MaxFieldRecoveryConfig{Enabled: &enabled, MinSurvival: &threshold})
	x0 := opt.InitialState()
	if opt.maxFieldPasses(x0) {
		t.Fatal("initial 30-degree grid unexpectedly meets the 0.5 survival target")
	}
	rx, changed := opt.RepairFeasibility(x0)
	if !changed {
		t.Fatal("RepairFeasibility did not repair the failing outermost-field grid")
	}
	if !opt.maxFieldPasses(rx) {
		t.Errorf("repaired x = %v does not meet min_survival 0.5", rx)
	}
	status := opt.maxFieldStatus(rx)
	if status.survival < threshold-1e-12 {
		t.Errorf("repaired grid survival = %v, want >= %v", status.survival, threshold)
	}
}

func TestSoftMarginRecoveryTightBoundsFails(t *testing.T) {
	// No point of [0.25, 0.3] passes; the local recovery must leave x unchanged
	// and record the failed attempt instead of clamping to a bogus target.
	opt, _ := recoverySinglet(0.3, 0.25, 0.3)
	enabled := true
	opt.SetMaxFieldRecovery(&types.MaxFieldRecoveryConfig{Enabled: &enabled})
	x0 := opt.InitialState()
	rx, changed := opt.RepairFeasibility(x0)
	if changed {
		t.Fatalf("recovery claimed a repair inside an infeasible box: %v", rx)
	}
	if rx[0] != x0[0] {
		t.Errorf("failed recovery mutated x: got %v, want %v", rx[0], x0[0])
	}
	stats := opt.MaxFieldRecoveryStats()
	if stats == nil || stats.Attempts != 1 || stats.Repairs != 0 || stats.Failed != 1 {
		t.Errorf("recovery stats = %+v, want one failed attempt", stats)
	}
}

func TestMaxFieldRecoveryImprovesSimpleSinglet(t *testing.T) {
	run := func(enabled bool) Result {
		opt, _ := recoverySinglet(0.3, -0.3, 0.3)
		if enabled {
			on := true
			opt.SetMaxFieldRecovery(&types.MaxFieldRecoveryConfig{Enabled: &on})
		}
		return opt.Optimize()
	}
	on := run(true)
	off := run(false)
	if off.MaxFieldRecovery != nil {
		t.Errorf("default run reported recovery stats: %+v", off.MaxFieldRecovery)
	}
	if on.MaxFieldRecovery == nil || on.MaxFieldRecovery.Repairs == 0 {
		t.Fatalf("recovered run has no repair stats: %+v", on.MaxFieldRecovery)
	}
	if !(on.AfterMerit < off.AfterMerit) {
		t.Errorf("recovered AfterMerit = %v, disabled = %v; want the recovered run better", on.AfterMerit, off.AfterMerit)
	}
}
