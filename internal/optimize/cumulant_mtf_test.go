package optimize

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

func TestCumulantMTFKindRouting(t *testing.T) {
	for _, k := range []string{MeritCumulantMTFSag, MeritCumulantMTFTan} {
		if isGridKind(k) {
			t.Errorf("isGridKind(%q) = true; it would be evaluated as spot_rms", k)
		}
		if !isGridTraceKind(k) {
			t.Errorf("isGridTraceKind(%q) = false; the grid would not be precomputed", k)
		}
		if !isTraceKind(k) {
			t.Errorf("isTraceKind(%q) = false", k)
		}
		if isDiffractionKind(k) {
			t.Errorf("isDiffractionKind(%q) = true", k)
		}
		term := &meritTerm{kind: k, target: 0.4}
		if got := term.residualTarget(); got != 1 {
			t.Errorf("residualTarget(%q) = %v, want 1", k, got)
		}
	}
	// Existing geometric MTF kinds keep their MTF-valued residual target.
	if got := (&meritTerm{kind: MeritGeometricMTFSag, target: 0.4}).residualTarget(); got != 0.4 {
		t.Errorf("geometric_mtf_sag residualTarget = %v, want 0.4", got)
	}
}

func TestCumulantMTFValueHingeAndBounds(t *testing.T) {
	const target = 0.5
	need := -math.Log(target)

	if got := cumulantMTFValue(0, target); got != 1 {
		t.Errorf("zero loss: value = %v, want 1", got)
	}
	if got := cumulantMTFValue(need*0.5, target); got != 1 {
		t.Errorf("good side: value = %v, want 1 (hinge clamps)", got)
	}
	if got := cumulantMTFValue(need, target); got != 1 {
		t.Errorf("at target: value = %v, want 1", got)
	}
	if got := cumulantMTFValue(need*2, target); math.Abs(got-2) > 1e-12 {
		t.Errorf("2x target variance: value = %v, want 2", got)
	}
	if got := cumulantMTFValue(need*1e9, target); got != 1+cumulantMTFResidualCap {
		t.Errorf("huge loss: value = %v, want %v", got, 1+cumulantMTFResidualCap)
	}
	// target = 1 asks for zero variance: the residual is L itself.
	if got := cumulantMTFValue(0.25, 1); got != 1.25 {
		t.Errorf("target 1: value = %v, want 1.25", got)
	}
	// target <= 0 disables the term.
	if got := cumulantMTFValue(100, 0); got != 1 {
		t.Errorf("target 0: value = %v, want 1 (inactive)", got)
	}
	if got := cumulantMTFValue(100, -1); got != 1 {
		t.Errorf("negative target: value = %v, want 1 (inactive)", got)
	}
	// Degenerate penalty is strictly worse than the capped live residual.
	if cumulantMTFDegenerateResidual <= cumulantMTFResidualCap {
		t.Errorf("degenerate residual %v must exceed cap %v", cumulantMTFDegenerateResidual, cumulantMTFResidualCap)
	}
}

func TestCumulantMTFEvaluationMatchesGridAndSharesCache(t *testing.T) {
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-BK7", ND: 1.5168, VD: 64.17})
	surfaces := singletSurfaces()
	surface.Precompute(surfaces)

	const wl = 0.00058756
	freq := 20.0
	cfg := Config{
		Surfaces:     surfaces,
		Variables:    []Variable{},
		MeritTerms:   []MeritTerm{{Kind: MeritCumulantMTFSag, FieldAngle: 10, FieldWeight: 1, Wavelength: wl, WavWeight: 1, Weight: 1, Frequency: freq, Target: 0.5}},
		GlassCatalog: gc,
		NumRays:      32,
	}
	opt := NewOptimizer(cfg)
	ccfg := opt.primaryConfig()
	cache := newEvalGridCache()

	sagTerm := &meritTerm{kind: MeritCumulantMTFSag, fieldAngle: 10, fieldIndex: -1, wavelength: wl, frequency: freq, target: 0.5}
	tanTerm := &meritTerm{kind: MeritCumulantMTFTan, fieldAngle: 10, fieldIndex: -1, wavelength: wl, frequency: freq, target: 0.5}

	points := opt.gridForTerm(cache, gc, surfaces, ccfg, sagTerm, appliedPupil{})
	// Pick a frequency where the grid's loss is O(1), so the target exercises
	// both the hinge's active and clamped sides without underflowing exp(-L).
	loss1, _, ok := dls.ComputeCumulantMTF(points, 1)
	if !ok || loss1 <= 0 {
		t.Fatalf("grid cumulant loss at 1 lp/mm = (%v, %v), want positive", loss1, ok)
	}
	freq = math.Sqrt(1 / loss1)
	sagTerm.frequency = freq
	tanTerm.frequency = freq
	sagLoss, tanLoss, ok := dls.ComputeCumulantMTF(points, freq)
	if !ok || math.Abs(sagLoss-1) > 1e-9 {
		t.Fatalf("scaled grid cumulant loss = (%v,%v, %v), want sagittal 1", sagLoss, tanLoss, ok)
	}

	sagVal := opt.evaluateKindTerm(ccfg, sagTerm, surfaces, gc, cache, appliedPupil{})
	tanVal := opt.evaluateKindTerm(ccfg, tanTerm, surfaces, gc, cache, appliedPupil{})
	if len(cache.spots) != 1 {
		t.Errorf("sag+tan pair traced %d grids, want 1 shared cached grid", len(cache.spots))
	}
	wantSag := cumulantMTFValue(sagLoss, 0.5)
	wantTan := cumulantMTFValue(tanLoss, 0.5)
	if math.Abs(sagVal-wantSag) > 1e-12 || math.Abs(tanVal-wantTan) > 1e-12 {
		t.Errorf("values = (%v, %v), want (%v, %v)", sagVal, tanVal, wantSag, wantTan)
	}

	// A target below the achieved surrogate MTF: exp(-loss) > target means the
	// residual is zero and the value is exactly 1.
	goodTarget := math.Exp(-sagLoss) * 0.5
	sagTerm.target = goodTarget
	if got := opt.evaluateKindTerm(ccfg, sagTerm, surfaces, gc, cache, appliedPupil{}); got != 1 {
		t.Errorf("satisfied target: value = %v, want 1 (zero residual)", got)
	}

	// Invalid frequency must return the degenerate penalty, not the best value 1.
	sagTerm.frequency = 0
	got := opt.evaluateKindTerm(ccfg, sagTerm, surfaces, gc, cache, appliedPupil{})
	if got < 1+cumulantMTFDegenerateResidual {
		t.Errorf("zero frequency: value = %v, want degenerate penalty >= %v", got, 1+cumulantMTFDegenerateResidual)
	}
}
