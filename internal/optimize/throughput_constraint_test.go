package optimize

import (
	"math"
	"strings"
	"testing"

	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

func generatedThroughputConstraints(constraints []types.ConstraintOperand) []types.ConstraintOperand {
	var out []types.ConstraintOperand
	for _, c := range constraints {
		if strings.HasPrefix(c.ID, "min_throughput:") {
			out = append(out, c)
		}
	}
	return out
}

func TestMinThroughputConstraintGeneration(t *testing.T) {
	surfs := vignettingTestSurfaces()
	gc := vignettingTestGC()
	fields := []types.FieldItem{{ID: 0, AngleDeg: 0, Weight: 1}, {ID: 1, AngleDeg: 20, Weight: 1}}
	base := Config{Surfaces: surfs, Fields: fields, GlassCatalog: gc, NumRays: 32}

	off := NewOptimizer(base)
	if got := generatedThroughputConstraints(off.configs[0].constraints); len(got) != 0 {
		t.Fatalf("unset MinThroughputRatio generated %d constraints", len(got))
	}
	if off.HasConstraints() {
		t.Fatal("unset MinThroughputRatio made HasConstraints true")
	}

	cfg := base
	cfg.MinThroughputRatio = 0.9
	opt := NewOptimizer(cfg)
	gen := generatedThroughputConstraints(opt.configs[0].constraints)
	if len(gen) != 2 {
		t.Fatalf("generated %d constraints, want 2: %+v", len(gen), gen)
	}
	for i, c := range gen {
		if c.Kind != types.ConstraintInequalityLower || c.Measure != types.MeasureVignettingFactor {
			t.Errorf("constraint %d = %s/%s, want inequality_lower/vignetting_factor", i, c.Kind, c.Measure)
		}
		if math.Abs(c.Lower-0.9) > 1e-12 {
			t.Errorf("constraint %d lower = %v, want 0.9", i, c.Lower)
		}
		if math.Abs(c.Weight-DefaultMinThroughputWeight) > 1e-12 {
			t.Errorf("constraint %d weight = %v, want default %v", i, c.Weight, DefaultMinThroughputWeight)
		}
		if c.FieldPos != i+1 {
			t.Errorf("constraint %d FieldPos = %d, want %d", i, c.FieldPos, i+1)
		}
		if !c.Active {
			t.Errorf("constraint %d is inactive", i)
		}
	}
	if !opt.HasConstraints() {
		t.Fatal("generated constraints did not make HasConstraints true")
	}

	// Explicit weight overrides the default.
	cfg.MinThroughputWeight = 250
	opt = NewOptimizer(cfg)
	gen = generatedThroughputConstraints(opt.configs[0].constraints)
	if len(gen) != 2 || math.Abs(gen[0].Weight-250) > 1e-12 {
		t.Fatalf("explicit weight not applied: %+v", gen)
	}

	// Duplicate field IDs (the chief-fields fallback gives every field ID 0)
	// still generate one constraint per position and resolve each field angle.
	dup := base
	dup.Fields = []types.FieldItem{{ID: 0, AngleDeg: 0, Weight: 1}, {ID: 0, AngleDeg: 20, Weight: 1}}
	dup.MinThroughputRatio = 0.8
	optDup := NewOptimizer(dup)
	genDup := generatedThroughputConstraints(optDup.configs[0].constraints)
	if len(genDup) != 2 {
		t.Fatalf("duplicate-ID fields generated %d constraints, want 2", len(genDup))
	}
	cfgDup := &optDup.configs[0]
	if a := optDup.constraintFieldAngle(cfgDup, genDup[0], surfs, gc); math.Abs(a-0) > 1e-12 {
		t.Errorf("field position 1 angle = %v, want 0", a)
	}
	if a := optDup.constraintFieldAngle(cfgDup, genDup[1], surfs, gc); math.Abs(a-20) > 1e-12 {
		t.Errorf("field position 2 angle = %v, want 20", a)
	}

	// An existing stronger explicit lower bound is kept without duplication;
	// a weaker one does not suppress the generated floor.
	withConstraint := func(lower float64) []types.ConstraintOperand {
		c := cfg
		c.Constraints = []types.ConstraintOperand{{
			ID: "explicit", Kind: types.ConstraintInequalityLower,
			Measure: types.MeasureVignettingFactor, Field: 1, Lower: lower, Weight: 1, Active: true,
		}}
		o := NewOptimizer(c)
		return generatedThroughputConstraints(o.configs[0].constraints)
	}
	if g := withConstraint(0.95); len(g) != 1 || g[0].FieldPos != 1 {
		t.Errorf("stronger explicit constraint generated %+v, want only field 1", g)
	}
	if g := withConstraint(0.5); len(g) != 2 {
		t.Errorf("weaker explicit constraint generated %d constraints, want 2", len(g))
	}

	// Multi-config generation is independent per config.
	multi := NewMultiOptimizer(
		[]ConfigInput{
			{ID: "a", Surfaces: surfs, Fields: fields, MinThroughputRatio: 0.9, MinThroughputWeight: 123},
			{ID: "b", Surfaces: surfs, Fields: fields[:1], MinThroughputRatio: 0.7},
		},
		nil, nil, nil, gc, 10, 1e-2, 1e-6, 1e-6, 1.0, 32, 100, 1, nil, nil, 0, 0, false, false, nil, nil,
	)
	if g := generatedThroughputConstraints(multi.configs[0].constraints); len(g) != 2 || math.Abs(g[0].Weight-123) > 1e-12 || g[0].ID != "min_throughput:a:0" {
		t.Errorf("multi config a constraints = %+v", g)
	}
	if g := generatedThroughputConstraints(multi.configs[1].constraints); len(g) != 1 || math.Abs(g[0].Lower-0.7) > 1e-12 || g[0].ID != "min_throughput:b:0" {
		t.Errorf("multi config b constraints = %+v", g)
	}
}

// throughputTestSurfaces is an afocal air system whose on-axis field passes
// the 22 mm intermediate aperture while a 30-degree field misses it, before
// the unstopped image surface.
func throughputTestSurfaces() []types.Surface {
	surfs := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0, Thickness: 0, Material: types.Material{}, Diameter: 20, Role: "stop"},
		{ID: 2, Type: types.Sphere, Curvature: 0, Thickness: 50, Material: types.Material{}, Diameter: 100},
		{ID: 3, Type: types.Sphere, Curvature: 0, Thickness: 1, Material: types.Material{}, Diameter: 22},
		{ID: 4, Type: types.Sphere, Curvature: 0, Thickness: 0, Material: types.Material{}, Diameter: 100},
	}
	surface.Precompute(surfs)
	return surfs
}

func TestMinThroughputConstraintResidualAndReport(t *testing.T) {
	surfs := throughputTestSurfaces()
	gc := glass.NewCatalog()
	cfg := Config{
		Surfaces:            surfs,
		Fields:              []types.FieldItem{{ID: 0, AngleDeg: 0, Weight: 1}, {ID: 1, AngleDeg: 30, Weight: 1}},
		GlassCatalog:        gc,
		StopSurface:         1,
		NumRays:             32,
		GridMargin:          1.0,
		MinThroughputRatio:  0.5,
		MinThroughputWeight: 100,
		MeritTerms:          []MeritTerm{{Kind: MeritSpotRMS, FieldAngle: 0, FieldIndex: 0, FieldWeight: 1, Wavelength: 0.00058756, WavWeight: 1, Weight: 1}},
	}
	opt := NewOptimizer(cfg)
	x := opt.InitialState()
	res := opt.ComputeConstraints(x)
	if len(res) != 2 {
		t.Fatalf("ComputeConstraints returned %d values, want 2", len(res))
	}
	if math.Abs(res[0]) > 1e-9 {
		t.Errorf("on-axis constraint residual = %v, want 0", res[0])
	}
	if math.Abs(res[1]-math.Sqrt(100)*0.5) > 1e-6 {
		t.Errorf("blocked field constraint residual = %v, want %v", res[1], math.Sqrt(100)*0.5)
	}
	ft := opt.FieldThroughputs(x, 0)
	if len(ft) != 2 {
		t.Fatalf("FieldThroughputs returned %d rows, want 2", len(ft))
	}
	if math.Abs(ft[0].Ratio-1) > 1e-9 || ft[1].Ratio > 1e-9 {
		t.Errorf("field throughputs = [%v, %v], want [1, 0]", ft[0].Ratio, ft[1].Ratio)
	}
	meas := opt.FinalConstraintMeasurements(x)
	genMeas := map[int]types.ConstraintMeasurement{}
	for _, m := range meas {
		if strings.HasPrefix(m.ID, "min_throughput:") {
			genMeas[m.Field] = m
		}
	}
	if len(genMeas) != 2 {
		t.Fatalf("FinalConstraintMeasurements generated = %+v, want 2 entries", genMeas)
	}
	if math.Abs(genMeas[0].Value-ft[0].Ratio) > 1e-9 || math.Abs(genMeas[1].Value-ft[1].Ratio) > 1e-9 {
		t.Errorf("constraint measurements [%v, %v] != FieldThroughputs [%v, %v]",
			genMeas[0].Value, genMeas[1].Value, ft[0].Ratio, ft[1].Ratio)
	}
	if vs := opt.FinalConstraintViolations(x, 1e-6); len(vs) != 1 || !strings.HasPrefix(vs[0].ID, "min_throughput:") {
		t.Errorf("FinalConstraintViolations = %+v, want the blocked field", vs)
	}
	if vs := opt.FeasibilityConstraintViolations(x); len(vs) != 1 || !strings.HasPrefix(vs[0].ID, "min_throughput:") {
		t.Errorf("FeasibilityConstraintViolations = %+v, want the blocked field", vs)
	}
}

// TestMinThroughputConstraintPreventsClippingDegeneracy pins the reason the
// constraint exists: a variable lens diameter can shrink the spot RMS by
// clipping its outer rays away, but the generated minimum-throughput
// constraint keeps the same DLS optimisation from selecting that degenerate
// basin.
func TestMinThroughputConstraintPreventsClippingDegeneracy(t *testing.T) {
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-BK7", ND: 1.5168, VD: 64.17})
	build := func(guard bool) *Optimizer {
		surfs := []types.Surface{
			{ID: 1, Type: types.Sphere, Curvature: 0, Thickness: 1, Material: types.Material{}, Diameter: 20, Role: "stop"},
			{ID: 2, Type: types.Sphere, Curvature: 0.04, Thickness: 5, Material: types.Material{Key: "N-BK7"}, Diameter: 20},
			{ID: 3, Type: types.Sphere, Curvature: -0.04, Thickness: 50, Material: types.Material{}, Diameter: 60},
			{ID: 4, Type: types.Sphere, Curvature: 0, Thickness: 0, Material: types.Material{}, Diameter: 100},
		}
		surface.Precompute(surfs)
		cfg := Config{
			Surfaces:     surfs,
			GlassCatalog: gc,
			Variables:    []Variable{{Name: "d2", SurfaceID: 2, Param: "diameter", Min: 4, Max: 22}},
			Fields:       []types.FieldItem{{ID: 0, AngleDeg: 0, Weight: 1}},
			MeritTerms:   []MeritTerm{{Kind: MeritSpotRMS, FieldAngle: 0, FieldIndex: 0, FieldWeight: 1, Wavelength: 0.00058756, WavWeight: 1, Weight: 1}},
			StopSurface:  1,
			NumRays:      64,
			GridMargin:   1.0,
			MaxIter:      30,
			Mu:           0.01,
			Epsilon:      0.08,
			CentralDiff:  true,
		}
		if guard {
			cfg.MinThroughputRatio = 0.9
		}
		return NewOptimizer(cfg)
	}

	unguarded := build(false)
	ured := unguarded.Optimize()
	ux := []float64{ured.Variables[0].After}
	uft := unguarded.FieldThroughputs(ux, 0)
	if uft[0].Ratio >= 0.5 {
		t.Fatalf("unguarded optimisation throughput = %v, want a clipped degenerate basin for this test", uft[0].Ratio)
	}

	guarded := build(true)
	gred := guarded.Optimize()
	gx := []float64{gred.Variables[0].After}
	gft := guarded.FieldThroughputs(gx, 0)
	if gft[0].Ratio < 0.9-1e-9 {
		t.Errorf("guarded optimisation throughput = %v, want >= 0.9 (merit = %v, d = %v)", gft[0].Ratio, gred.AfterMerit, gx[0])
	}
	meas := guarded.FinalConstraintMeasurements(gx)
	found := false
	for _, m := range meas {
		if strings.HasPrefix(m.ID, "min_throughput:") {
			found = true
			if math.Abs(m.Value-gft[0].Ratio) > 1e-9 {
				t.Errorf("reported constraint value = %v, want throughput %v", m.Value, gft[0].Ratio)
			}
		}
	}
	if !found {
		t.Errorf("opt_results constraint measurements lack generated min_throughput constraint: %+v", meas)
	}
}
