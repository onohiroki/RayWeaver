package main

import (
	"os"
	"strings"
	"testing"

	"github.com/onohiroki/rayweaver/internal/chief"
	"github.com/onohiroki/rayweaver/internal/escape"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/optimize"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

// TestBadField pins the field-height verdict the validator uses: a field the
// document declares by image_height that the chief solver could not resolve is
// reported by index; angle-declared fields report Resolved and pass.
// TestEscapeValidatorRejectsCrossedSurface pins the physical surface-gap gate
// in escape/PSO feasibility: a fixed crossed singlet is never accepted as a
// feasible local minimum, matching the optimize final audit.
func TestEscapeValidatorRejectsCrossedSurface(t *testing.T) {
	var input types.Input
	if err := yaml.Unmarshal([]byte(crossingOptimizeYAML), &input); err != nil {
		t.Fatal(err)
	}
	gc, _ := openGlass(&input, "")
	surfaces := input.Configs[0].Surfaces
	surface.Precompute(surfaces)
	variables := buildOptimizeVariables(input.Optimization, gc)
	meritTerms := buildMeritTerms(input)
	gctx := buildGlassPhaseContext(&input)
	cfg := singleEscapeConfig(input, surfaces, variables, meritTerms, gc, gctx, validationNopLogger{})
	cfg.MinThroughputRatio = input.Optimization.MinThroughputRatio
	opt := optimize.NewOptimizer(cfg)
	opt.SetSurfaceGapOptions(optimize.DefaultSurfaceGapMargin, optimize.DefaultSurfaceGapWeight)
	x := opt.InitialState()
	if len(opt.SurfaceGapViolations(x)) == 0 {
		t.Fatal("setup: crossing geometry has no surface-gap violation")
	}

	settings := globalSettings{config: &types.GlobalConfig{}}
	fallback := func([]float64) ([]types.Surface, *glass.Catalog) { return surfaces, gc }
	validate := escapeValidator(input, settings, gc, "config1", fallback)
	st, reason := validate(x, 0, opt)
	if st != escape.MinStatusInfeasibleBasin || reason != escape.ReasonGeometryViolation {
		t.Fatalf("escape validation verdict = (%v, %v), want infeasible/geometry_violation", st, reason)
	}
}

func TestBadField(t *testing.T) {
	if got := badField(nil); got != -1 {
		t.Fatalf("empty results = %d, want -1", got)
	}
	ok := []chief.Result{
		{FieldSolution: chief.FieldSolution{Resolved: true}},
		{FieldSolution: chief.FieldSolution{Resolved: true}},
	}
	if got := badField(ok); got != -1 {
		t.Fatalf("all resolved = %d, want -1", got)
	}
	bad := []chief.Result{
		{FieldSolution: chief.FieldSolution{Resolved: true}},
		{FieldSolution: chief.FieldSolution{Resolved: false}},
	}
	if got := badField(bad); got != 1 {
		t.Fatalf("one unresolved = %d, want 1", got)
	}
}

// TestEscapeValidationAgreesWithSearchThroughputGuard checks the full escape
// boundary on a lens whose reference/image surface clips the off-axis field:
// the generated min_throughput search constraint must see the physical clip,
// and the escape validator rejects the same point with the same physical
// definition (no search-feasible / validation-infeasible mismatch).
func TestEscapeValidationAgreesWithSearchThroughputGuard(t *testing.T) {
	doc := strings.Replace(apertureExemptionDoc("5.0"),
		"  grid_margin: 1.0\n",
		"  grid_margin: 1.0\n  min_throughput_ratio: 0.9\n", 1)
	var input types.Input
	if err := yaml.Unmarshal([]byte(doc), &input); err != nil {
		t.Fatal(err)
	}
	gc, _ := openGlass(&input, "")
	surfaces := input.Configs[0].Surfaces
	surface.Precompute(surfaces)
	variables := buildOptimizeVariables(input.Optimization, gc)
	meritTerms := buildMeritTerms(input)
	gctx := buildGlassPhaseContext(&input)
	cfg := singleEscapeConfig(input, surfaces, variables, meritTerms, gc, gctx, validationNopLogger{})
	cfg.MinThroughputRatio = input.Optimization.MinThroughputRatio
	opt := optimize.NewOptimizer(cfg)
	x := opt.InitialState()

	vals := opt.ComputeConstraints(x)
	if len(vals) != 2 {
		t.Fatalf("ComputeConstraints returned %d values, want 2 generated min_throughput constraints", len(vals))
	}
	if vals[1] == 0 {
		t.Fatalf("min_throughput constraint for the clipped field is 0; the search guard did not see the reference aperture clip")
	}
	if vs := opt.FeasibilityConstraintViolations(x); len(vs) == 0 {
		t.Fatal("FeasibilityConstraintViolations accepted the reference aperture clip")
	}

	settings := globalSettings{config: &types.GlobalConfig{}}
	fallback := func([]float64) ([]types.Surface, *glass.Catalog) { return surfaces, gc }
	validate := escapeValidator(input, settings, gc, "config1", fallback)
	st, reason := validate(x, 0, opt)
	if st != escape.MinStatusInfeasibleBasin || reason != escape.ReasonInsufficientFieldThroughput {
		t.Fatalf("escape validation verdict = (%v, %v), want infeasible / insufficient_field_throughput", st, reason)
	}
}

// TestEscapeValidatorRejectsUnformedField is the gate end to end: the validator
// runs the same chief solve the next stage runs, so a document whose declared
// image height the lens cannot form is an infeasible basin, not a minimum.
func TestEscapeValidatorRejectsUnformedField(t *testing.T) {
	raw, err := os.ReadFile("testdata/seed_zoom_smoke.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var input types.Input
	if err := yaml.Unmarshal(raw, &input); err != nil {
		t.Fatal(err)
	}
	gc, _ := openGlass(&input, "")
	cfgID := input.Configs[0].ID
	fallback := func(x []float64) ([]types.Surface, *glass.Catalog) {
		return input.Configs[0].Surfaces, gc
	}
	settings := globalSettings{config: &types.GlobalConfig{}}

	model, err := seedDocumentModel(&input, gc)
	if err != nil {
		t.Fatal(err)
	}
	validate := escapeValidator(input, settings, gc, cfgID, fallback)
	if st, reason := validate(model.InitialState(), 0, model); st == escape.MinStatusInfeasibleBasin && reason == escape.ReasonFieldHeightMismatch {
		t.Fatal("the document's own fields were reported as unformed")
	}

	// Declare a field the lens cannot form: the gate must reject the same point.
	// Both the chief list and the analysed config's own field list must carry
	// it, because the validator (like every field-based command) resolves the
	// config's fields first.
	bad := input
	bad.Configs = append([]types.Config{}, input.Configs...)
	bad.Configs[0].Fields = append([]types.FieldItem{}, input.Configs[0].Fields...)
	last := len(bad.Configs[0].Fields) - 1
	bad.Configs[0].Fields[last] = types.FieldItem{ID: bad.Configs[0].Fields[last].ID, ImageHeight: 500, Weight: 1}
	bad.Chief = &types.ChiefInput{Fields: append([]types.FieldDef{}, input.Chief.Fields...)}
	bad.Chief.Fields[len(bad.Chief.Fields)-1] = types.FieldDef{ImageHeight: 500}
	badModel, err := seedDocumentModel(&bad, gc)
	if err != nil {
		t.Fatal(err)
	}
	validateBad := escapeValidator(bad, settings, gc, cfgID, fallback)
	st, reason := validateBad(badModel.InitialState(), 0, badModel)
	if st != escape.MinStatusInfeasibleBasin || reason != escape.ReasonFieldHeightMismatch {
		t.Fatalf("unformed field verdict = %v/%v, want infeasible/%v", st, reason, escape.ReasonFieldHeightMismatch)
	}
}
