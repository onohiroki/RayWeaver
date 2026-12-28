package optimize

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

func autoWeightConfig(terms ...types.MeritTerm) []ConfigInput {
	s := tripletModesSurfaces(false)
	surface.Precompute(s)
	return []ConfigInput{{
		ID:          "cfg1",
		Weight:      1.0,
		Surfaces:    s,
		Fields:      []types.FieldItem{{ID: 0, AngleDeg: 0, Weight: 1}, {ID: 1, AngleDeg: 16, Weight: 1}},
		Wavelengths: []types.WavelengthItem{{ID: 0, Value: 0.00058756, Weight: 1}},
		MeritTerms:  terms,
	}}
}

func autoWeightOptimizer(terms ...types.MeritTerm) *Optimizer {
	return NewMultiOptimizer(autoWeightConfig(terms...), nil, nil, nil, tripletGC(), 1, 0.01, 1e-6, 1e-6, 1.0, 32, 0, 0, nil, nil, 0, 0, false, false, nil, nil)
}

func autoWeightDefaultTerms() []types.MeritTerm {
	return []types.MeritTerm{
		{Kind: MeritLateralColor, Field: 0, Wavelength: 0.0004358, ComparisonWavelength: 0.0006563, Weight: 1.0},
		{Kind: MeritLongitudinalColor, Wavelength: 0.0004358, ComparisonWavelength: 0.0006563, Weight: 2.0},
		{Kind: MeritGlassRole, SurfaceSet: []int{3}, Weight: 3.0},
	}
}

func boolPtr(v bool) *bool { return &v }

func activeAutoTerms(res *types.MeritAutoWeightingResult) []types.MeritAutoWeightTermResult {
	var out []types.MeritAutoWeightTermResult
	for _, tr := range res.Terms {
		if tr.Fixed || tr.SkipReason != "" || tr.BaseWeight <= 0 || tr.Contribution <= 0 {
			continue
		}
		out = append(out, tr)
	}
	return out
}

func TestMeritAutoWeightingInitialBalancesTerms(t *testing.T) {
	opt := autoWeightOptimizer(autoWeightDefaultTerms()...)
	baseMerit := opt.EvaluateMerit(nil)
	if err := opt.SetMeritAutoWeighting(&types.MeritAutoWeightingConfig{Mode: MeritAutoWeightingInitial}); err != nil {
		t.Fatalf("SetMeritAutoWeighting: %v", err)
	}
	res := opt.MeritAutoWeightingResult(nil)
	if res == nil || res.Mode != MeritAutoWeightingInitial || res.Share != MeritAutoWeightingShareWeight {
		t.Fatalf("unexpected result header: %+v", res)
	}
	if len(res.Terms) != len(autoWeightDefaultTerms()) {
		t.Fatalf("result terms = %d, want %d", len(res.Terms), len(autoWeightDefaultTerms()))
	}
	active := activeAutoTerms(res)
	if len(active) < 2 {
		t.Fatalf("expected at least two balanced terms, got %d: %+v", len(active), res.Terms)
	}
	// Under share: weight the contribution per unit base weight must be the
	// same across every participating adjustable term.
	ratio := active[0].Contribution / active[0].BaseWeight
	for _, tr := range active[1:] {
		r := tr.Contribution / tr.BaseWeight
		if math.Abs(r-ratio) > 1e-9*math.Max(1, math.Abs(ratio)) {
			t.Errorf("term %s contribution/base_weight = %v, want %v (all equal)", tr.Kind, r, ratio)
		}
	}
	merit := opt.EvaluateMerit(nil)
	// The ideal initial balance redistributes the pool total rather than
	// changing it.
	if math.Abs(merit-baseMerit) > 1e-9*math.Max(1, baseMerit) {
		t.Errorf("initial balancing changed the pool total: before=%v after=%v", baseMerit, merit)
	}
	changed := false
	for _, tr := range active {
		if tr.AutoFactor != 1 {
			changed = true
		}
	}
	if !changed {
		t.Errorf("initial balancing left every factor at 1")
	}
	var sumR, sumContrib float64
	for _, r := range opt.ComputeResiduals(nil) {
		sumR += r * r
	}
	for _, tr := range res.Terms {
		sumContrib += tr.Contribution
	}
	if math.Abs(sumR-merit) > 1e-9*math.Max(1, merit) {
		t.Errorf("Σ residual² = %v, EvaluateMerit = %v", sumR, merit)
	}
	if math.Abs(sumContrib-merit) > 1e-9*math.Max(1, merit) {
		t.Errorf("Σ contribution = %v, EvaluateMerit = %v", sumContrib, merit)
	}
	bd := opt.MeritBreakdown(nil)
	if math.Abs(bd["objective_total"]-merit) > 1e-9*math.Max(1, merit) {
		t.Errorf("breakdown total = %v, EvaluateMerit = %v", bd["objective_total"], merit)
	}
}

func TestMeritAutoWeightingEqualShare(t *testing.T) {
	opt := autoWeightOptimizer(autoWeightDefaultTerms()...)
	if err := opt.SetMeritAutoWeighting(&types.MeritAutoWeightingConfig{
		Mode:  MeritAutoWeightingInitial,
		Share: MeritAutoWeightingShareEqual,
	}); err != nil {
		t.Fatalf("SetMeritAutoWeighting: %v", err)
	}
	active := activeAutoTerms(opt.MeritAutoWeightingResult(nil))
	if len(active) < 2 {
		t.Fatalf("expected at least two equal-share terms, got %d", len(active))
	}
	first := active[0].Contribution
	for _, tr := range active[1:] {
		if math.Abs(tr.Contribution-first) > 1e-9*math.Max(1, first) {
			t.Errorf("equal share contribution %v != %v for %s", tr.Contribution, first, tr.Kind)
		}
	}
}

func TestMeritAutoWeightingOffAndFixedTerms(t *testing.T) {
	terms := autoWeightDefaultTerms()
	terms[0].AutoWeight = boolPtr(false)
	terms = append(terms, types.MeritTerm{Kind: MeritGlassRole, SurfaceSet: []int{6}, Weight: 1.0})
	opt := autoWeightOptimizer(terms...)
	base := opt.EvaluateMerit(nil)
	if err := opt.SetMeritAutoWeighting(&types.MeritAutoWeightingConfig{
		Mode:       MeritAutoWeightingInitial,
		FixedKinds: []string{MeritLongitudinalColor},
	}); err != nil {
		t.Fatalf("SetMeritAutoWeighting: %v", err)
	}
	res := opt.MeritAutoWeightingResult(nil)
	fixed := map[string]bool{}
	for _, tr := range res.Terms {
		if tr.Kind == MeritLateralColor || tr.Kind == MeritLongitudinalColor {
			if !tr.Fixed || tr.AutoFactor != 1 {
				t.Errorf("fixed term %s: fixed=%v factor=%v, want fixed with factor 1", tr.Kind, tr.Fixed, tr.AutoFactor)
			}
			fixed[tr.Kind] = true
		}
	}
	if !fixed[MeritLateralColor] || !fixed[MeritLongitudinalColor] {
		t.Fatalf("expected auto_weight:false and fixed_kinds to fix both colour terms; fixed=%v", fixed)
	}
	var roleAdjusted bool
	for _, tr := range res.Terms {
		if tr.Kind == MeritGlassRole {
			if tr.Fixed {
				t.Errorf("glass_role term should not be fixed: %+v", tr)
			}
			if tr.AutoFactor != 1 {
				roleAdjusted = true
			}
		}
	}
	if !roleAdjusted {
		t.Errorf("expected the adjustable glass_role terms to be re-weighted")
	}
	if opt.EvaluateMerit(nil) != base {
		// Pool total preservation can be exact or affected only by clamping;
		// either way the fixed terms must not be re-weighted (checked above).
		t.Logf("merit moved with adjustable terms: before=%v after=%v", base, opt.EvaluateMerit(nil))
	}

	// mode: off must leave the merit untouched.
	off := autoWeightOptimizer(autoWeightDefaultTerms()...)
	before := off.EvaluateMerit(nil)
	if err := off.SetMeritAutoWeighting(&types.MeritAutoWeightingConfig{Mode: MeritAutoWeightingOff}); err != nil {
		t.Fatalf("off: %v", err)
	}
	if after := off.EvaluateMerit(nil); after != before {
		t.Errorf("mode off changed merit: before=%v after=%v", before, after)
	}
	if res := off.MeritAutoWeightingResult(nil); res != nil {
		t.Errorf("mode off result = %+v, want nil", res)
	}
}

func TestMeritAutoWeightingAdaptiveUpdatesAndInterval(t *testing.T) {
	opt := autoWeightOptimizer(autoWeightDefaultTerms()...)
	one := 1.0
	if err := opt.SetMeritAutoWeighting(&types.MeritAutoWeightingConfig{
		Mode:           MeritAutoWeightingAdaptive,
		Smoothing:      &one,
		UpdateInterval: 2,
	}); err != nil {
		t.Fatalf("SetMeritAutoWeighting: %v", err)
	}
	x := opt.InitialState()
	initial := opt.MeritAutoWeightingResult(x)
	if initial == nil || initial.Mode != MeritAutoWeightingAdaptive {
		t.Fatalf("unexpected adaptive result: %+v", initial)
	}
	// Reset factors to 1: iter 1 is not an update cadence point, iter 2 is and
	// must recreate the balanced factors.
	opt.meritAuto.factors = map[autoWeightKey]float64{}
	opt.UpdateMeritWeights(x, 1)
	atOne := opt.MeritAutoWeightingResult(x)
	for _, tr := range atOne.Terms {
		if tr.Fixed || tr.SkipReason != "" || tr.BaseWeight <= 0 {
			continue
		}
		if tr.AutoFactor != 1 {
			t.Errorf("iter 1 updated factor %s to %v with interval 2", tr.Kind, tr.AutoFactor)
		}
	}
	opt.UpdateMeritWeights(x, 2)
	atTwo := activeAutoTerms(opt.MeritAutoWeightingResult(x))
	if len(atTwo) < 2 {
		t.Fatalf("expected at least two active terms after adaptive update, got %d", len(atTwo))
	}
	ref := atTwo[0].Contribution / atTwo[0].BaseWeight
	for _, tr := range atTwo[1:] {
		r := tr.Contribution / tr.BaseWeight
		if math.Abs(r-ref) > 1e-9*math.Max(1, ref) {
			t.Errorf("adaptive update at iter 2 contribution/base_weight = %v, want %v", r, ref)
		}
	}
}

func TestMeritAutoWeightingSkipsZeroResidualTerm(t *testing.T) {
	terms := append(autoWeightDefaultTerms(), types.MeritTerm{Kind: MeritGlassRole, Weight: 1.0})
	opt := autoWeightOptimizer(terms...)
	if err := opt.SetMeritAutoWeighting(&types.MeritAutoWeightingConfig{Mode: MeritAutoWeightingInitial}); err != nil {
		t.Fatalf("SetMeritAutoWeighting: %v", err)
	}
	res := opt.MeritAutoWeightingResult(nil)
	var found bool
	for _, tr := range res.Terms {
		if tr.TermIndex == 3 && tr.Kind == MeritGlassRole {
			found = true
			if tr.AutoFactor != 1 {
				t.Errorf("zero-residual term factor = %v, want 1", tr.AutoFactor)
			}
			if tr.SkipReason == "" {
				t.Errorf("zero-residual term has no skip reason")
			}
		}
	}
	if !found {
		t.Fatalf("zero-residual term row not reported")
	}
}

func TestMeritAutoWeightingValidation(t *testing.T) {
	if err := ValidateMeritAutoWeighting(nil, true); err != nil {
		t.Errorf("nil config: %v", err)
	}
	if err := ValidateMeritAutoWeighting(&types.MeritAutoWeightingConfig{Mode: "adaptive"}, false); err == nil {
		t.Errorf("adaptive should be rejected for global runs")
	}
	if err := ValidateMeritAutoWeighting(&types.MeritAutoWeightingConfig{Mode: "nope"}, true); err == nil {
		t.Errorf("unknown mode should be rejected")
	}
	if err := ValidateMeritAutoWeighting(&types.MeritAutoWeightingConfig{Mode: "initial", Share: "nope"}, true); err == nil {
		t.Errorf("unknown share should be rejected")
	}
	bad := -0.1
	if err := ValidateMeritAutoWeighting(&types.MeritAutoWeightingConfig{Mode: "initial", Smoothing: &bad}, true); err == nil {
		t.Errorf("negative smoothing should be rejected")
	}
	if err := ValidateMeritAutoWeighting(&types.MeritAutoWeightingConfig{Mode: "initial", MinFactor: 2, MaxFactor: 1}, true); err == nil {
		t.Errorf("max_factor < min_factor should be rejected")
	}
}
