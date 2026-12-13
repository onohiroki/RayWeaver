package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/hiroki/rayweaver/internal/types"
)

// TestListGlassesSeedCandidates checks the (c) view requested for `list
// glasses`: the document's optimization.seed.glass.candidates appears in the
// table, yaml and json renderings, with the candidate nd/vd and the distance
// recomputed from the catalog.
func TestListGlassesSeedCandidates(t *testing.T) {
	_, ranked := runSeedGlassRankWithStderr(t, seedGlassTestYAML, "--count", "2")
	body, err := yaml.Marshal(ranked.Input)
	if err != nil {
		t.Fatal(err)
	}

	text := string(runCommand(t, []string{"rayweave", "list", "glasses"},
		func() { runList(body) }))
	for _, want := range []string{
		"\n\nSeed glass candidates (metric ndvd, count 2, include_model false):",
		"slot  surface  bindings",
		"model",
		"wide/1",
		"distance",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("list table missing %q:\n%s", want, text)
		}
	}
	for _, dropped := range []string{"power", "h_chief", "axial"} {
		if strings.Contains(text, dropped) {
			t.Errorf("list table should not carry diagnostics (%q):\n%s", dropped, text)
		}
	}
	for _, g := range ranked.Optimization.Seed.Glass.Candidates[0].Glasses {
		if !strings.Contains(text, g) {
			t.Errorf("list table missing candidate %q:\n%s", g, text)
		}
	}

	for _, format := range []string{"yaml", "json"} {
		t.Run(format, func(t *testing.T) {
			out := runCommand(t, []string{"rayweave", "list", "glasses", "--format", format},
				func() { runList(body) })
			var doc glassesListOutput
			if format == "json" {
				if err := json.Unmarshal(out, &doc); err != nil {
					t.Fatalf("json.Unmarshal: %v\n%s", err, out)
				}
			} else if err := yaml.Unmarshal(out, &doc); err != nil {
				t.Fatalf("yaml.Unmarshal: %v\n%s", err, out)
			}
			if len(doc.SeedGlassCandidates) != 1 {
				t.Fatalf("seed_glass_candidates = %d rows, want 1\n%s", len(doc.SeedGlassCandidates), out)
			}
			slot := doc.SeedGlassCandidates[0]
			if slot.Slot != "s1" || slot.Surface != 1 || slot.Config != "wide" || slot.Metric != "ndvd" {
				t.Errorf("slot = %+v, want s1/1/wide/ndvd", slot)
			}
			if slot.Model == nil || slot.Model.ND <= 0 || slot.Model.VD <= 0 {
				t.Errorf("model = %+v, want the model glass nd/vd", slot.Model)
			}
			if len(slot.Bindings) != 1 || slot.Bindings[0].Config != "wide" || slot.Bindings[0].Surface != 1 {
				t.Errorf("bindings = %+v, want wide/1", slot.Bindings)
			}
			if len(slot.Glasses) != 2 {
				t.Fatalf("glasses = %+v, want 2 candidates", slot.Glasses)
			}
			for _, cand := range slot.Glasses {
				if cand.ND <= 0 || cand.VD <= 0 {
					t.Errorf("candidate %q has no nd/vd: %+v", cand.Name, cand)
				}
				if cand.Distance == nil {
					t.Errorf("candidate %q has no distance: %+v", cand.Name, cand)
				}
			}
		})
	}
}

// TestListGlassesWithoutSeedCandidates keeps the extra section out of documents
// that were never ranked (the common case) in every format.
func TestListGlassesWithoutSeedCandidates(t *testing.T) {
	for _, format := range []string{"table", "yaml", "json", "csv"} {
		t.Run(format, func(t *testing.T) {
			out := runCommand(t, []string{"rayweave", "list", "glasses", "--format", format},
				func() { runList([]byte(seedGlassTestYAML)) })
			if strings.Contains(string(out), "seed_glass_candidates") ||
				strings.Contains(string(out), "Seed glass candidates") {
				t.Errorf("unranked document gained a candidates section:\n%s", out)
			}
		})
	}
}

// TestListGlassesGlassFileFlag resolves a candidate name supplied only by
// --glass-file: the list targets share the command's catalog sources, so the
// flag must reach the candidate lookup as well as the glass table.
func TestListGlassesGlassFileFlag(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.agf")
	agf := "CC TEST\nNM AGF-TEST 2 520636.252 1.51680 64.17 0 1\n" +
		"CD 1.265385420E+00 8.131040780E-03 1.441910730E-02 5.433032260E-02 1.003230280E+00 1.028211660E+02\nED\n"
	if err := os.WriteFile(path, []byte(agf), 0o644); err != nil {
		t.Fatal(err)
	}

	var input types.Input
	if err := yaml.Unmarshal([]byte(seedGlassTestYAML), &input); err != nil {
		t.Fatal(err)
	}
	input.Optimization.Seed = &types.SeedConfig{Glass: &types.SeedGlassConfig{
		Candidates: []types.SeedGlassSlot{{
			Slot:    "s1",
			Surface: 1,
			Config:  "wide",
			Model:   types.SeedGlassValue{ND: 1.5168, VD: 64.17},
			Glasses: []string{"AGF-TEST"},
		}},
	}}
	body, err := yaml.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}

	out := runCommand(t, []string{"rayweave", "list", "glasses", "--format", "yaml", "--glass-file", path},
		func() { runList(body) })
	var listed glassesListOutput
	if err := yaml.Unmarshal(out, &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.SeedGlassCandidates) != 1 || len(listed.SeedGlassCandidates[0].Glasses) != 1 {
		t.Fatalf("seed_glass_candidates = %+v, want one candidate", listed.SeedGlassCandidates)
	}
	cand := listed.SeedGlassCandidates[0].Glasses[0]
	if cand.Name != "AGF-TEST" || cand.ND <= 0 || cand.VD <= 0 || cand.Distance == nil {
		t.Errorf("candidate = %+v, want the AGF glass with nd/vd and a distance", cand)
	}
}

// TestListGlassesSeedCandidateUnresolved checks a name the loaded catalog does
// not know: it stays in the list without invented numbers.
func TestListGlassesSeedCandidateUnresolved(t *testing.T) {
	var input types.Input
	if err := yaml.Unmarshal([]byte(seedGlassTestYAML), &input); err != nil {
		t.Fatal(err)
	}
	input.Optimization.Seed = &types.SeedConfig{Glass: &types.SeedGlassConfig{
		Candidates: []types.SeedGlassSlot{{
			Slot:    "s1",
			Surface: 1,
			Config:  "wide",
			Model:   types.SeedGlassValue{ND: 1.5168, VD: 64.17},
			Glasses: []string{"NOT-IN-CATALOG", "1.50000:60.00"},
		}},
	}}
	body, err := yaml.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	out := runCommand(t, []string{"rayweave", "list", "glasses", "--format", "yaml"},
		func() { runList(body) })
	var listed glassesListOutput
	if err := yaml.Unmarshal(out, &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.SeedGlassCandidates) != 1 {
		t.Fatalf("seed_glass_candidates = %d rows, want 1", len(listed.SeedGlassCandidates))
	}
	cands := listed.SeedGlassCandidates[0].Glasses
	if len(cands) != 2 {
		t.Fatalf("glasses = %+v, want 2", cands)
	}
	if cands[0].Name != "NOT-IN-CATALOG" || cands[0].Distance != nil {
		t.Errorf("unresolved candidate = %+v, want the name with no distance", cands[0])
	}
	if cands[1].Name != "1.50000:60.00" || cands[1].Distance == nil ||
		cands[1].ND != 1.5 || cands[1].VD != 60 {
		t.Errorf("inline nd:vd candidate = %+v, want nd 1.5 / vd 60 with a distance", cands[1])
	}
}

// TestListGlassesSeedSelected marks the glass the surfaces now carry: from the
// selection result on a select document and from the surface materials on a
// sweep-saved lens.
func TestListGlassesSeedSelected(t *testing.T) {
	dir := t.TempDir()
	resultBody, _ := seedGlassSweepForSelect(t, dir, 3)
	selected := runSeedGlassForTest(t, string(resultBody), "glass", "select", "--rank", "2")
	selectedBody, err := yaml.Marshal(selected)
	if err != nil {
		t.Fatal(err)
	}
	want := selected.SeedGlassSelection.Selected[0].Glasses["s1"]

	out := runCommand(t, []string{"rayweave", "list", "glasses", "--format", "yaml"},
		func() { runList(selectedBody) })
	var doc glassesListOutput
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.SeedGlassCandidates) != 1 {
		t.Fatalf("seed_glass_candidates = %d rows, want 1", len(doc.SeedGlassCandidates))
	}
	slot := doc.SeedGlassCandidates[0]
	if slot.Selected != want {
		t.Errorf("slot selected = %q, want %q", slot.Selected, want)
	}
	marked := 0
	for _, cand := range slot.Glasses {
		if cand.Selected {
			marked++
			if cand.Name != want {
				t.Errorf("marked candidate = %q, want %q", cand.Name, want)
			}
		}
	}
	if marked != 1 {
		t.Errorf("marked candidates = %d, want 1", marked)
	}

	text := string(runCommand(t, []string{"rayweave", "list", "glasses"},
		func() { runList(selectedBody) }))
	if !strings.Contains(text, "selected") {
		t.Errorf("list table does not show the selected marker:\n%s", text)
	}

	// A rank-only document has no selection yet.
	_, ranked := runSeedGlassRankWithStderr(t, seedGlassTestYAML, "--count", "2")
	rankBody, err := yaml.Marshal(ranked.Input)
	if err != nil {
		t.Fatal(err)
	}
	out = runCommand(t, []string{"rayweave", "list", "glasses", "--format", "yaml"},
		func() { runList(rankBody) })
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.SeedGlassCandidates) != 1 || doc.SeedGlassCandidates[0].Selected != "" {
		t.Errorf("rank document got a selection: %+v", doc.SeedGlassCandidates)
	}
	for _, cand := range doc.SeedGlassCandidates[0].Glasses {
		if cand.Selected {
			t.Errorf("rank document marked %q", cand.Name)
		}
	}
}

// TestSeedGlassSurfaceLabelMixed checks the binding comparison: differing
// catalog glasses are "mixed", a model-only surface is still unselected.
func TestSeedGlassSurfaceLabelMixed(t *testing.T) {
	input := types.Input{Configs: []types.Config{
		{ID: "wide", Surfaces: []types.Surface{{ID: 1, Material: types.Material{Key: "G1"}}}},
		{ID: "tele", Surfaces: []types.Surface{{ID: 1, Material: types.Material{Key: "G2"}}}},
	}}
	slot := types.SeedGlassSlot{Bindings: []types.SeedGlassBinding{
		{Config: "wide", Surface: 1}, {Config: "tele", Surface: 1},
	}}
	if got := seedGlassSurfaceLabel(input, slot); got != mixedSeedGlassSelection {
		t.Errorf("mixed bindings = %q, want %q", got, mixedSeedGlassSelection)
	}
	input.Configs[1].Surfaces[0].Material = types.Material{ND: 1.5, VD: 60}
	if got := seedGlassSurfaceLabel(input, slot); got != mixedSeedGlassSelection {
		t.Errorf("catalog/model mix = %q, want %q", got, mixedSeedGlassSelection)
	}
	modelOnly := types.Input{Configs: []types.Config{
		{ID: "wide", Surfaces: []types.Surface{{ID: 1, Material: types.Material{ND: 1.5, VD: 60}}}},
	}}
	if got := seedGlassSurfaceLabel(modelOnly, types.SeedGlassSlot{Config: "wide", Surface: 1}); got != "" {
		t.Errorf("model-only surface = %q, want empty (unselected rank state)", got)
	}
}
