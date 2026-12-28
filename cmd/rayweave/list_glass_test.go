package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/onohiroki/rayweaver/internal/types"
)

// TestListGlassCandidates checks the (c) view requested for `list
// glasses`: the document's optimization.glass.candidates appears in the
// table, yaml and json renderings, with the candidate nd/vd and the distance
// recomputed from the catalog.
func TestListGlassCandidates(t *testing.T) {
	_, ranked := runGlassRankWithStderr(t, glassTestYAML, "--count", "2")
	body, err := yaml.Marshal(ranked.Input)
	if err != nil {
		t.Fatal(err)
	}

	text := string(runCommand(t, []string{"rayweave", "list", "glass"},
		func() { runList(body) }))
	for _, want := range []string{
		"\n\nGlass candidates (metric ndvd, count 2, include_model false):",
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
	for _, g := range ranked.Optimization.Glass.Candidates[0].Glasses {
		if !strings.Contains(text, g) {
			t.Errorf("list table missing candidate %q:\n%s", g, text)
		}
	}

	for _, format := range []string{"yaml", "json"} {
		t.Run(format, func(t *testing.T) {
			out := runCommand(t, []string{"rayweave", "list", "glass", "--format", format},
				func() { runList(body) })
			var doc glassListOutput
			if format == "json" {
				if err := json.Unmarshal(out, &doc); err != nil {
					t.Fatalf("json.Unmarshal: %v\n%s", err, out)
				}
			} else if err := yaml.Unmarshal(out, &doc); err != nil {
				t.Fatalf("yaml.Unmarshal: %v\n%s", err, out)
			}
			if len(doc.Candidates) != 1 {
				t.Fatalf("candidates = %d rows, want 1\n%s", len(doc.Candidates), out)
			}
			slot := doc.Candidates[0]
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

// TestListGlassResults checks that every glass campaign section the document
// carries is rendered by `list glass` in text, yaml/json and csv, and that
// `list seed` no longer claims them.
func TestListGlassResults(t *testing.T) {
	const doc = `configs: []
glass_sweep_result:
  sampled: 10
  evaluated: 10
  feasible: 10
  kept: 1
  best_index: 3
  combinations: 10
  chunks: 1
  candidates:
    - {index: 3, score: 0.3, glasses: {s1: G1}, max_spot_rms: 0.2, file: /tmp/glass/best3.yaml}
glass_rank_result:
  merit_cost:
    before_merit: 0.002
    after_merit: 0.138
    cost: 0.136
    cost_pct: 6800
    pairs:
      - {surface_id: 3, name: G2, from_nd: 1.56, from_vd: 34.6, to_nd: 1.58, to_vd: 40.8, distance: 0.07}
glass_assign_result:
  applied:
    - {slot: s1, surface: 1, glass: G1}
  model_slots: [s3]
glass_selection_result:
  primary_index: 3
  selected:
    - {rank: 1, index: 3, score: 0.3, primary: true, glasses: {s1: G1}, file: /tmp/glass/selected3.yaml}
`
	text := string(runCommand(t, []string{"rayweave", "list", "glass"},
		func() { runList([]byte(doc)) }))
	for _, want := range []string{
		"Glass sweep (10 combinations, 10 evaluated, 1 kept, best 3):",
		"Glass rank (before 2.000000e-03",
		"Glass assignment (1 applied, 1 model):",
		"Glass selection (1 selected, primary 3):",
		"best3.yaml",
		"selected3.yaml",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("list glass text missing %q:\n%s", want, text)
		}
	}
	for _, format := range []string{"yaml", "json", "csv"} {
		out := string(runCommand(t, []string{"rayweave", "list", "glass", "--format", format},
			func() { runList([]byte(doc)) }))
		for _, want := range []string{"glass_sweep_result", "glass_rank_result", "glass_assign_result", "glass_selection_result"} {
			if format == "csv" {
				continue
			}
			if !strings.Contains(out, want) {
				t.Errorf("list glass %s missing %q:\n%s", format, want, out)
			}
		}
	}
	csv := string(runCommand(t, []string{"rayweave", "list", "glass", "--format", "csv"},
		func() { runList([]byte(doc)) }))
	for _, want := range []string{"Glass sweep:", "Glass sweep candidates:", "Glass rank:", "Glass assignments:", "Glass selection:"} {
		if !strings.Contains(csv, want) {
			t.Errorf("list glass csv missing %q:\n%s", want, csv)
		}
	}

	jsonOut := runCommand(t, []string{"rayweave", "list", "glass", "--format", "json"},
		func() { runList([]byte(doc)) })
	var parsed map[string]any
	if err := json.Unmarshal(jsonOut, &parsed); err != nil {
		t.Fatalf("list glass json: %v\n%s", err, jsonOut)
	}
	sweep, _ := parsed["glass_sweep_result"].(map[string]any)
	if sweep == nil || sweep["sampled"] == nil || sweep["best_index"] == nil {
		t.Errorf("list glass json nested keys are not the yaml names: %v", parsed["glass_sweep_result"])
	}

	seed := string(runCommand(t, []string{"rayweave", "list", "seed"},
		func() { runList([]byte(doc)) }))
	if strings.Contains(seed, "Glass") {
		t.Errorf("list seed still renders glass sections:\n%s", seed)
	}
	if !strings.Contains(seed, "Seed results: (none)") {
		t.Errorf("list seed on a glass-only document = %q, want the empty summary", seed)
	}
}

// TestListGlassWithoutCandidates keeps the candidates section out of
// documents that were never ranked (the common case) in every format.
func TestListGlassWithoutCandidates(t *testing.T) {
	for _, format := range []string{"table", "yaml", "json", "csv"} {
		t.Run(format, func(t *testing.T) {
			out := runCommand(t, []string{"rayweave", "list", "glass", "--format", format},
				func() { runList([]byte(glassTestYAML)) })
			if strings.Contains(string(out), "candidates") ||
				strings.Contains(string(out), "Glass candidates") {
				t.Errorf("unranked document gained a candidates section:\n%s", out)
			}
		})
	}
}

// TestListGlassGlassFileFlag resolves a candidate name supplied only by
// --glass-file: the list targets share the command's catalog sources, so the
// flag must reach the candidate lookup as well as the glass table.
func TestListGlassGlassFileFlag(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.agf")
	agf := "CC TEST\nNM AGF-TEST 2 520636.252 1.51680 64.17 0 1\n" +
		"CD 1.265385420E+00 8.131040780E-03 1.441910730E-02 5.433032260E-02 1.003230280E+00 1.028211660E+02\nED\n"
	if err := os.WriteFile(path, []byte(agf), 0o644); err != nil {
		t.Fatal(err)
	}

	var input types.Input
	if err := yaml.Unmarshal([]byte(glassTestYAML), &input); err != nil {
		t.Fatal(err)
	}
	input.Optimization.Glass = &types.GlassConfig{
		Candidates: []types.GlassSlot{{
			Slot:    "s1",
			Surface: 1,
			Config:  "wide",
			Model:   types.GlassValue{ND: 1.5168, VD: 64.17},
			Glasses: []string{"AGF-TEST"},
		}},
	}
	body, err := yaml.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}

	out := runCommand(t, []string{"rayweave", "list", "glass", "--format", "yaml", "--glass-file", path},
		func() { runList(body) })
	var listed glassListOutput
	if err := yaml.Unmarshal(out, &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Candidates) != 1 || len(listed.Candidates[0].Glasses) != 1 {
		t.Fatalf("candidates = %+v, want one candidate", listed.Candidates)
	}
	cand := listed.Candidates[0].Glasses[0]
	if cand.Name != "AGF-TEST" || cand.ND <= 0 || cand.VD <= 0 || cand.Distance == nil {
		t.Errorf("candidate = %+v, want the AGF glass with nd/vd and a distance", cand)
	}
}

// TestListGlassCandidateUnresolved checks a name the loaded catalog does
// not know: it stays in the list without invented numbers.
func TestListGlassCandidateUnresolved(t *testing.T) {
	var input types.Input
	if err := yaml.Unmarshal([]byte(glassTestYAML), &input); err != nil {
		t.Fatal(err)
	}
	input.Optimization.Glass = &types.GlassConfig{
		Candidates: []types.GlassSlot{{
			Slot:    "s1",
			Surface: 1,
			Config:  "wide",
			Model:   types.GlassValue{ND: 1.5168, VD: 64.17},
			Glasses: []string{"NOT-IN-CATALOG", "1.50000:60.00"},
		}},
	}
	body, err := yaml.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	out := runCommand(t, []string{"rayweave", "list", "glass", "--format", "yaml"},
		func() { runList(body) })
	var listed glassListOutput
	if err := yaml.Unmarshal(out, &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Candidates) != 1 {
		t.Fatalf("candidates = %d rows, want 1", len(listed.Candidates))
	}
	cands := listed.Candidates[0].Glasses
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

// TestListGlassSelected marks the glass the surfaces now carry: from the
// selection result on a select document and from the surface materials on a
// sweep-saved lens.
func TestListGlassSelected(t *testing.T) {
	dir := t.TempDir()
	resultBody, _ := glassSweepForSelect(t, dir, 3)
	selected := runGlassForTest(t, string(resultBody), "select", "--rank", "2")
	selectedBody, err := yaml.Marshal(selected)
	if err != nil {
		t.Fatal(err)
	}
	want := selected.GlassSelection.Selected[0].Glasses["s1"]

	out := runCommand(t, []string{"rayweave", "list", "glass", "--format", "yaml"},
		func() { runList(selectedBody) })
	var doc glassListOutput
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Candidates) != 1 {
		t.Fatalf("candidates = %d rows, want 1", len(doc.Candidates))
	}
	slot := doc.Candidates[0]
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

	text := string(runCommand(t, []string{"rayweave", "list", "glass"},
		func() { runList(selectedBody) }))
	if !strings.Contains(text, "selected") {
		t.Errorf("list table does not show the selected marker:\n%s", text)
	}

	// A rank-only document has no selection yet.
	_, ranked := runGlassRankWithStderr(t, glassTestYAML, "--count", "2")
	rankBody, err := yaml.Marshal(ranked.Input)
	if err != nil {
		t.Fatal(err)
	}
	out = runCommand(t, []string{"rayweave", "list", "glass", "--format", "yaml"},
		func() { runList(rankBody) })
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Candidates) != 1 || doc.Candidates[0].Selected != "" {
		t.Errorf("rank document got a selection: %+v", doc.Candidates)
	}
	for _, cand := range doc.Candidates[0].Glasses {
		if cand.Selected {
			t.Errorf("rank document marked %q", cand.Name)
		}
	}
}

// TestGlassSurfaceLabelMixed checks the binding comparison: differing
// catalog glasses are "mixed", a model-only surface is still unselected.
func TestGlassSurfaceLabelMixed(t *testing.T) {
	input := types.Input{Configs: []types.Config{
		{ID: "wide", Surfaces: []types.Surface{{ID: 1, Material: types.Material{Key: "G1"}}}},
		{ID: "tele", Surfaces: []types.Surface{{ID: 1, Material: types.Material{Key: "G2"}}}},
	}}
	slot := types.GlassSlot{Bindings: []types.GlassBinding{
		{Config: "wide", Surface: 1}, {Config: "tele", Surface: 1},
	}}
	if got := glassSurfaceLabel(input, slot); got != mixedGlassSelection {
		t.Errorf("mixed bindings = %q, want %q", got, mixedGlassSelection)
	}
	input.Configs[1].Surfaces[0].Material = types.Material{ND: 1.5, VD: 60}
	if got := glassSurfaceLabel(input, slot); got != mixedGlassSelection {
		t.Errorf("catalog/model mix = %q, want %q", got, mixedGlassSelection)
	}
	modelOnly := types.Input{Configs: []types.Config{
		{ID: "wide", Surfaces: []types.Surface{{ID: 1, Material: types.Material{ND: 1.5, VD: 60}}}},
	}}
	if got := glassSurfaceLabel(modelOnly, types.GlassSlot{Config: "wide", Surface: 1}); got != "" {
		t.Errorf("model-only surface = %q, want empty (unselected rank state)", got)
	}
}
