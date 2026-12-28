package main

import (
	"os"
	"testing"

	"github.com/onohiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

// TestSeedConfirmFields pins the check that keeps an unoptimisable rank-1 out
// of the handover: the optimiser freezes every image-height field on a strict
// trace, so a document declaring a field the lens cannot form must be reported
// (the chief command resolves fields leniently).
func TestSeedConfirmFields(t *testing.T) {
	raw, err := os.ReadFile("testdata/seed_zoom_smoke.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var input types.Input
	if err := yaml.Unmarshal(raw, &input); err != nil {
		t.Fatal(err)
	}
	gc, _ := openGlass(&input, "")
	if err := seedConfirmFields(&input, gc); err != nil {
		t.Fatalf("the document's own fields do not resolve: %v", err)
	}

	// Declare a field far beyond what the lens can form: the check must say so.
	bad := input
	bad.Configs = append([]types.Config{}, input.Configs...)
	bad.Configs[0].Fields = append([]types.FieldItem{}, input.Configs[0].Fields...)
	if len(bad.Configs[0].Fields) == 0 {
		t.Fatal("the smoke document has no fields to move")
	}
	last := len(bad.Configs[0].Fields) - 1
	bad.Configs[0].Fields[last].ImageHeight = 500
	if err := seedConfirmFields(&bad, gc); err == nil {
		t.Fatal("a field the lens cannot form passed the field check")
	}
}
