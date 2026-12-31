package main

import (
	"strings"
	"testing"

	"github.com/onohiroki/rayweaver/internal/escape"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/optimize"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

// TestEscapeValidatorDetailedReportsAllGates pins the diagnostics-enabled
// validator: it returns the same primary classification as the legacy path
// while listing every field's throughput, the failing gates and the violated
// constraint.
func TestEscapeValidatorDetailedReportsAllGates(t *testing.T) {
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
	opt.SetDiagnosticsLevel("summary")
	x := opt.InitialState()

	settings := globalSettings{config: &types.GlobalConfig{}}
	fallback := func([]float64) ([]types.Surface, *glass.Catalog) { return surfaces, gc }
	legacy := escapeValidator(input, settings, gc, "config1", fallback)
	wantStatus, wantReason := legacy(x, 0, opt)

	detailed := escapeValidatorDetailed(input, settings, gc, "config1", fallback)
	rep := detailed(x, 0, opt)
	if rep.Status != wantStatus || rep.Reason != wantReason {
		t.Fatalf("detailed verdict = (%v, %v), legacy = (%v, %v)", rep.Status, rep.Reason, wantStatus, wantReason)
	}
	if len(rep.Throughput) == 0 {
		t.Fatal("detailed validation has no throughput table")
	}
	hasThroughputFailure, hasConstraintFailure := false, false
	for _, f := range rep.Failures {
		if f.Kind == "insufficient_field_throughput" {
			hasThroughputFailure = true
			if f.Threshold != 0.9 || f.Total == 0 {
				t.Errorf("throughput failure missing threshold/total: %+v", f)
			}
		}
		if f.Kind == "constraint_violation" {
			hasConstraintFailure = true
		}
	}
	if !hasThroughputFailure || !hasConstraintFailure {
		t.Errorf("failures = %+v, want throughput and constraint violations", rep.Failures)
	}
	if len(rep.ConstraintViolations) == 0 {
		t.Error("constraint_violations table is empty")
	}
	if rep.Status != escape.MinStatusInfeasibleBasin {
		t.Errorf("status = %v, want infeasible", rep.Status)
	}
}
