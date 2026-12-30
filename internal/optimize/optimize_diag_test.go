package optimize

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

func diagTestOptimizer(t *testing.T) *Optimizer {
	t.Helper()
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-BK7", ND: 1.5168, VD: 64.17})
	surfaces := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0.01, Thickness: 10.0, Material: types.Material{Key: "N-BK7"}, Diameter: 50.0, Role: "stop"},
		{ID: 2, Type: types.Sphere, Curvature: -0.01, Thickness: 100.0, Material: types.Material{}, Diameter: 50.0},
	}
	surface.Precompute(surfaces)
	cfg := Config{
		Surfaces:     surfaces,
		GlassCatalog: gc,
		StopSurface:  1,
		RefSurface:   2,
		NumRays:      64,
		GridMargin:   1.0,
		Fields:       []types.FieldItem{{ID: 0, AngleDeg: 0, Weight: 1}},
		MeritTerms: []MeritTerm{{
			Kind: MeritSpotRMS, FieldAngle: 0, FieldIndex: 0, FieldWeight: 1,
			Wavelength: 0.0005876, WavWeight: 1, Weight: 1,
		}},
		Constraints: []types.ConstraintOperand{{
			ID: "efl", Kind: types.ConstraintEquality, Measure: types.MeasureEFL,
			Target: 50, Weight: 10, Active: true,
		}},
	}
	return NewOptimizer(cfg)
}

func TestDetailedEvaluationConsistent(t *testing.T) {
	opt := diagTestOptimizer(t)
	opt.SetDiagnosticsLevel(DiagnosticsSummary)
	x := opt.InitialState()

	plain := opt.ComputeResiduals(x)
	detailed, ev := opt.EvaluateDetailed(x)
	if len(plain) != len(detailed) {
		t.Fatalf("residual lengths differ: %d vs %d", len(plain), len(detailed))
	}
	for i := range plain {
		if math.Float64bits(plain[i]) != math.Float64bits(detailed[i]) {
			t.Fatalf("residual %d differs: plain=%v detailed=%v", i, plain[i], detailed[i])
		}
	}
	if len(ev.Terms) == 0 || len(ev.Fields) == 0 {
		t.Fatalf("detailed evaluation missing terms/fields: %+v", ev)
	}
	termSum, penSum := 0.0, ev.Penalties.SurfaceGap+ev.Penalties.GlassHull+ev.Penalties.GlassAttraction
	for _, tm := range ev.Terms {
		termSum += tm.Contribution
	}
	resSum := 0.0
	for _, r := range detailed {
		resSum += r * r
	}
	if math.Abs(termSum+penSum-resSum) > 1e-9*math.Max(1, math.Abs(resSum)) {
		t.Errorf("terms+penalties = %v, want residual sum %v", termSum+penSum, resSum)
	}
	f := ev.Fields[0]
	if f.Prescribed == nil || f.Prescribed.Total == 0 {
		t.Fatalf("field prescribed survival missing: %+v", f)
	}
	if len(f.MeritGrid) == 0 {
		t.Errorf("field merit grid survival missing: %+v", f)
	}
	// Prescribed counts must agree with the post-solve FieldThroughputs
	// measurement (same grid, margin and ray count).
	fts := opt.FieldThroughputs(x, 0)
	if len(fts) != 1 || fts[0].Valid != f.Prescribed.Valid || fts[0].Total != f.Prescribed.Total {
		t.Errorf("prescribed = %d/%d, FieldThroughputs = %+v", f.Prescribed.Valid, f.Prescribed.Total, fts)
	}
}

func TestComputeConstraintsDetailedConsistent(t *testing.T) {
	opt := diagTestOptimizer(t)
	opt.SetDiagnosticsLevel(DiagnosticsSummary)
	x := opt.InitialState()
	plain := opt.ComputeConstraints(x)
	given, details := opt.ComputeConstraintsDetailed(x)
	if len(plain) != len(given) || len(details) != len(plain) {
		t.Fatalf("lengths: plain=%d detailed=%d details=%d", len(plain), len(given), len(details))
	}
	for i := range plain {
		if math.Float64bits(plain[i]) != math.Float64bits(given[i]) {
			t.Fatalf("constraint residual %d differs", i)
		}
	}
	c := details[0]
	if c.ID != "efl" || c.Kind != string(types.ConstraintEquality) || c.Bound == nil || c.Bound.Target == nil || *c.Bound.Target != 50 {
		t.Errorf("constraint detail metadata = %+v", c)
	}
	if c.Value == 0 || c.Residual == 0 {
		t.Errorf("constraint detail value/residual not populated: %+v", c)
	}
}

func TestFullDiagnosticsFieldFailureDetail(t *testing.T) {
	opt := diagTestOptimizer(t)
	opt.SetDiagnosticsLevel(DiagnosticsFull)
	x := opt.InitialState()
	_, ev := opt.EvaluateDetailed(x)
	f := ev.Fields[0]
	if f.Prescribed == nil || f.FailureReasons == nil || f.WorstMargin == nil {
		t.Fatalf("full diagnostics missing field detail: %+v", f)
	}
	sum := f.FailureReasons.Aperture + f.FailureReasons.TIR + f.FailureReasons.Missed + f.FailureReasons.Other
	if sum+f.Prescribed.Valid != f.Prescribed.Total {
		t.Errorf("failure counts %+v + valid %d != total %d", f.FailureReasons, f.Prescribed.Valid, f.Prescribed.Total)
	}
}
