package main

import (
	"os"
	"testing"

	"github.com/hiroki/rayweaver/internal/chief"
	"github.com/hiroki/rayweaver/internal/escape"
	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

// TestBadField pins the field-height verdict the validator uses: a field the
// document declares by image_height that the chief solver could not resolve is
// reported by index; angle-declared fields report Resolved and pass.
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
	bad := input
	bad.Configs = append([]types.Config{}, input.Configs...)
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
