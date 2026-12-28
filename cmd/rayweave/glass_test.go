package main

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/onohiroki/rayweaver/internal/paraxial"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

const glassTestYAML = `glass_catalog:
  entries:
    - {type: catalog, name: G1, dispersion_formula: sellmeier_1,
       coefficients: [1.265385420, 0.008131040780, 0.01441910730, 0.05433032260, 1.003230280, 102.8211660]}
    - {type: catalog, name: G2, dispersion_formula: sellmeier_1,
       coefficients: [1.581500000, 0.008131040780, 0.01441910730, 0.05433032260, 1.003230280, 102.8211660]}
    - {type: catalog, name: G3, dispersion_formula: sellmeier_1,
       coefficients: [1.364900000, 0.008131040780, 0.01441910730, 0.05433032260, 1.003230280, 102.8211660]}
chief:
  reference_wavelength: 0.00058756
  reference_surface: 3
  num_rays: 8
  grid_type: polar
  pupil: {mode: aperture_stop, stop_surface: 1}
  fields:
    - {angle: 0, weight: 1}
configs:
  - id: wide
    active: true
    weight: 1
    fields:
      - {id: 0, angle_deg: 0, weight: 1}
    wavelengths:
      - {id: 0, value: 0.00048613, weight: 1}
      - {id: 1, value: 0.00058756, weight: 1}
      - {id: 2, value: 0.00065627, weight: 1}
    surfaces:
      - {id: 1, type: sphere, radius: 60, thickness: 5, material: {nd: 1.5168, vd: 64.17}, diameter: 20}
      - {id: 2, type: sphere, radius: -200, thickness: 40, material: AIR, diameter: 20}
      - {id: 3, type: sphere, radius: 0, thickness: 0, material: AIR}
optimization:
  shared_variables:
    - name: s1_nd
      min: 1.4
      max: 1.9
      active: true
      bindings:
        - {config: wide, id: 1, param: nd}
    - name: s1_vd
      min: 20
      max: 80
      active: true
      bindings:
        - {config: wide, id: 1, param: vd}
    - name: s1_curvature
      min: 0.005
      max: 0.02
      active: true
      bindings:
        - {config: wide, id: 1, param: curvature}
`

// runGlassForTest runs one of the glass sub-commands with the given flags
// and returns stdout as a parsed pipeline document.
func runGlassForTest(t *testing.T, input string, args ...string) types.Output {
	t.Helper()
	if len(args) == 0 {
		t.Fatal("runGlassForTest needs a sub-command")
	}
	argv := append([]string{"rayweave", "glass"}, args...)
	out := runSeedDocumentForTest(t, argv, func() {
		switch args[0] {
		case "rank":
			runGlassRank([]byte(input), args[1:])
		case "sweep":
			runGlassSweep([]byte(input), args[1:])
		case "select":
			runGlassSelect([]byte(input), args[1:])
		case "assign":
			runGlassAssign([]byte(input), args[1:])
		case "merge":
			runGlassMerge([]byte(input), args[1:])
		default:
			t.Fatalf("unknown glass sub-command %q", args[0])
		}
	})
	var parsed types.Output
	if err := yaml.Unmarshal(out, &parsed); err != nil {
		t.Fatalf("output yaml.Unmarshal: %v\n%s", err, out)
	}
	return parsed
}

// TestGlassFileFlag ranks from an explicit AGF file: the file joins the
// catalog without a directory of its own and is recorded in
// glass_catalog.files, which the sweep then reads back.
func TestGlassFileFlag(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "HIKARI-test.agf")
	agf := "CC TEST\nNM AGF-TEST 2 520636.252 1.51680 64.17 0 1\n" +
		"CD 1.265385420E+00 8.131040780E-03 1.441910730E-02 5.433032260E-02 1.003230280E+00 1.028211660E+02\nED\n"
	if err := os.WriteFile(path, []byte(agf), 0o644); err != nil {
		t.Fatal(err)
	}
	out := runGlassForTest(t, glassTestYAML, "rank", "--count", "2", "--glass-file", path)
	if out.GlassCatalog == nil || len(out.GlassCatalog.Files) != 1 || out.GlassCatalog.Files[0] != path {
		t.Fatalf("glass_catalog.files = %+v, want [%s]", out.GlassCatalog, path)
	}
	slots := out.Optimization.Glass.Candidates
	if len(slots) != 1 {
		t.Fatalf("slots = %d, want 1", len(slots))
	}
	if len(slots[0].Glasses) == 0 || slots[0].Glasses[0] != "AGF-TEST" {
		t.Errorf("glasses = %v, want the AGF file's glass first (it matches the model nd/vd exactly)", slots[0].Glasses)
	}
	if !glassEntryPresent(out.GlassCatalog.Entries, "AGF-TEST") {
		t.Errorf("glass_catalog.entries does not embed AGF-TEST: %+v", out.GlassCatalog.Entries)
	}
	for i := range out.GlassCatalog.Entries {
		if glassCatalogEntryName(&out.GlassCatalog.Entries[i]) == "AGF-TEST" && out.GlassCatalog.Entries[i].Manufacturer != "HIKARI" {
			t.Errorf("embedded AGF-TEST manufacturer = %q, want HIKARI", out.GlassCatalog.Entries[i].Manufacturer)
		}
	}

	// The text table gains a Mfr column when the candidates have one.
	stderr, _ := runGlassRankWithStderr(t, glassTestYAML,
		"--count", "2", "--glass-file", path, "--verbose", "--verbose-format", "text")
	for _, want := range []string{"Mfr", "HIKARI"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("rank text table missing %q:\n%s", want, stderr)
		}
	}

	// The structured list output carries the manufacturer per candidate, and
	// the CSV header aligns the mfr cell with the candidate names.
	rankBody, err := yaml.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	listed := runCommand(t, []string{"rayweave", "list", "glass", "--format", "yaml"},
		func() { runList(rankBody) })
	var glassDoc glassListOutput
	if err := yaml.Unmarshal(listed, &glassDoc); err != nil {
		t.Fatalf("list glass yaml.Unmarshal: %v\n%s", err, listed)
	}
	if len(glassDoc.Candidates) != 1 || len(glassDoc.Candidates[0].Glasses) == 0 ||
		glassDoc.Candidates[0].Glasses[0].Manufacturer != "HIKARI" {
		t.Errorf("list glass candidates = %+v, want HIKARI", glassDoc.Candidates)
	}
	csvOut := string(runCommand(t, []string{"rayweave", "list", "glass", "--format", "csv"},
		func() { runList(rankBody) }))
	if !strings.Contains(csvOut, "slot,surface,config,mfr,nd,vd") {
		t.Errorf("list glass csv header has no mfr column:\n%s", csvOut)
	}

	// The JSONL rank event keeps top as names and adds the aligned makers.
	jsonl, _ := runGlassRankWithStderr(t, glassTestYAML, "--count", "2", "--glass-file", path, "--verbose")
	var ev struct {
		Top              []string `json:"top"`
		TopManufacturers []string `json:"top_manufacturers"`
	}
	found := false
	for _, line := range strings.Split(strings.TrimSpace(jsonl), "\n") {
		if !strings.Contains(line, `"event":"glass_rank"`) {
			continue
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("rank JSONL: %v\n%s", err, line)
		}
		found = true
	}
	if !found {
		t.Fatalf("no glass_rank event in:\n%s", jsonl)
	}
	if len(ev.TopManufacturers) != len(ev.Top) || len(ev.TopManufacturers) == 0 || ev.TopManufacturers[0] != "HIKARI" {
		t.Errorf("top_manufacturers = %v (top %v), want HIKARI aligned", ev.TopManufacturers, ev.Top)
	}

	// The candidate definition is embedded, so the sweep works even after the
	// AGF file is gone; the recorded path is provenance, not a dependency.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	out.Optimization.Glass.Candidates[0].Glasses = []string{"AGF-TEST"}
	body, err := yaml.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	res := runGlassForTest(t, string(body), "sweep", "--draws", "1", "--keep", "1")
	if res.GlassSweepResult == nil || len(res.GlassSweepResult.Candidates) != 1 {
		t.Fatalf("sweep result = %+v, want one candidate", res.GlassSweepResult)
	}
	if got := res.GlassSweepResult.Candidates[0].Glasses["s1"]; got != "AGF-TEST" {
		t.Errorf("swept glass = %q, want AGF-TEST", got)
	}
}

// TestGlassRankDocumentModelCatalog ranks entries that the document declares
// as type:model. They are an explicit approximation, not a real catalog glass,
// but rank can still propose and embed them.
func TestGlassRankDocumentModelCatalog(t *testing.T) {
	var input types.Input
	if err := yaml.Unmarshal([]byte(glassTestYAML), &input); err != nil {
		t.Fatal(err)
	}
	input.GlassCatalog.Entries = []types.Glass{
		{Type: types.GlassTypeModel, Name: "M1", ND: 1.55, VD: 45},
		{Type: types.GlassTypeModel, Name: "M2", ND: 1.62, VD: 36},
	}
	body, err := yaml.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	ranked := runGlassForTest(t, string(body), "rank", "--count", "2")
	slots := ranked.Optimization.Glass.Candidates
	if len(slots) != 1 {
		t.Fatalf("slots = %d, want 1", len(slots))
	}
	if got := strings.Join(slots[0].Glasses, ","); !strings.Contains(got, "M1") || !strings.Contains(got, "M2") {
		t.Errorf("candidates = %v, want the document model glasses", slots[0].Glasses)
	}
	for _, name := range []string{"M1", "M2"} {
		if !glassEntryPresent(ranked.GlassCatalog.Entries, name) {
			t.Errorf("glass_catalog.entries does not embed %s: %+v", name, ranked.GlassCatalog.Entries)
		}
	}
	if stderr, _ := runGlassRankWithStderr(t, string(body), "--count", "2", "--verbose", "--verbose-format", "text"); !strings.Contains(stderr, "model candidates 2") {
		t.Errorf("verbose rank does not report the model candidate count:\n%s", stderr)
	}

	// The full rank -> sweep -> select pipeline runs from the document alone.
	sweepBody, err := yaml.Marshal(ranked)
	if err != nil {
		t.Fatal(err)
	}
	swept := runGlassForTest(t, string(sweepBody), "sweep", "--draws", "1", "--keep", "1")
	if swept.GlassSweepResult == nil || len(swept.GlassSweepResult.Candidates) != 1 {
		t.Fatalf("sweep = %+v, want one candidate", swept.GlassSweepResult)
	}
	sweptBody, err := yaml.Marshal(swept)
	if err != nil {
		t.Fatal(err)
	}
	selected := runGlassForTest(t, string(sweptBody), "select")
	if selected.GlassSelection == nil || len(selected.GlassSelection.Selected) != 1 {
		t.Fatalf("select = %+v, want one selection", selected.GlassSelection)
	}
}

// TestGlassAssignDocumentModelCatalog applies a model entry from the document
// catalog; the note on stderr is advisory, not an error.
func TestGlassAssignDocumentModelCatalog(t *testing.T) {
	var input types.Input
	if err := yaml.Unmarshal([]byte(glassTestYAML), &input); err != nil {
		t.Fatal(err)
	}
	input.GlassCatalog.Entries = []types.Glass{
		{Type: types.GlassTypeModel, Name: "M1", ND: 1.55, VD: 45},
		{Type: types.GlassTypeModel, Name: "M2", ND: 1.62, VD: 36},
	}
	body, err := yaml.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	ranked := runGlassForTest(t, string(body), "rank", "--count", "2")
	rankedBody, err := yaml.Marshal(ranked)
	if err != nil {
		t.Fatal(err)
	}
	out := runGlassForTest(t, string(rankedBody), "assign", "--set", "s1=M1")
	if out.GlassAssign == nil || len(out.GlassAssign.Applied) != 1 || out.GlassAssign.Applied[0].Glass != "M1" {
		t.Fatalf("assignment = %+v, want s1=M1", out.GlassAssign)
	}
	for _, s := range out.Configs[0].Surfaces {
		if s.ID == 1 && s.Material.Key != "M1" {
			t.Errorf("S1 material = %+v, want key M1", s.Material)
		}
	}
}

// TestValidateGlassCatalogData pins the document catalog contract: a
// type:catalog entry without dispersion data is rejected unless AGF data
// supplies the same key.
func TestValidateGlassCatalogData(t *testing.T) {
	var input types.Input
	if err := yaml.Unmarshal([]byte(glassTestYAML), &input); err != nil {
		t.Fatal(err)
	}
	partial := types.Glass{Type: types.GlassTypeCatalog, Name: "X1", ND: 1.52, VD: 60}
	input.GlassCatalog.Entries = []types.Glass{partial}
	gc, _ := openGlass(&input, "")
	if err := validateGlassCatalogData(input, gc); err == nil || !strings.Contains(err.Error(), "needs dispersion_formula/coefficients") {
		t.Fatalf("validation = %v, want the catalog-data error", err)
	}

	// A full inline entry with the same name backs the partial override.
	full := types.Glass{
		Type: types.GlassTypeCatalog, Name: "X1", ND: 1.52, VD: 60,
		DispersionFormula: types.Sellmeier1,
		Coefficients:      []float64{1.265385420, 0.008131040780, 0.01441910730, 0.05433032260, 1.003230280, 102.8211660},
	}
	input.GlassCatalog.Entries = []types.Glass{partial, full}
	gc, _ = openGlass(&input, "")
	if err := validateGlassCatalogData(input, gc); err != nil {
		t.Fatalf("validation rejected a partial override backed by full data: %v", err)
	}
}

func glassEntryPresent(entries []types.Glass, name string) bool {
	for i := range entries {
		if glassCatalogEntryName(&entries[i]) == name {
			return true
		}
	}
	return false
}

// TestGlassSweepSingleRun checks that --draws alone bounds the run to one
// chunk (no --chunks needed) and that a bare --save prefix lands beside the
// chunk files instead of in the working directory.
func TestGlassSweepSingleRun(t *testing.T) {
	ranked := runGlassForTest(t, glassTestYAML, "rank", "--count", "3")
	doc := ranked.Input
	doc.Optimization.Glass.Candidates[0].Glasses = []string{"G1", "G2", "G3"}
	body, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	res := runGlassForTest(t, string(body), "sweep",
		"--draws", "2", "--keep", "1", "--out", dir, "--save", "best")
	sr := res.GlassSweepResult
	if sr == nil {
		t.Fatal("no glass_sweep_result section")
	}
	if sr.Chunks != 1 || sr.Evaluated != 2 || sr.Combinations != 3 {
		t.Fatalf("chunks %d evaluated %d combinations %d, want 1/2/3", sr.Chunks, sr.Evaluated, sr.Combinations)
	}
	if sr.PrepareSeconds <= 0 || sr.ScoreSeconds <= 0 {
		t.Errorf("timings = prepare %.4f score %.4f, want both > 0", sr.PrepareSeconds, sr.ScoreSeconds)
	}
	files, err := filepath.Glob(filepath.Join(dir, "best*.yaml"))
	if err != nil || len(files) != 1 {
		t.Fatalf("saved files = %v (err %v), want one beside the chunk", files, err)
	}
}

func TestGlassRank(t *testing.T) {
	out := runGlassForTest(t, glassTestYAML, "rank", "--count", "2")
	if out.Optimization == nil || out.Optimization.Glass == nil {
		t.Fatal("rank wrote no optimization.glass section")
	}
	slots := out.Optimization.Glass.Candidates
	if len(slots) != 1 {
		t.Fatalf("rank found %d slots, want 1", len(slots))
	}
	sl := slots[0]
	if sl.Slot != "s1" || sl.Surface != 1 {
		t.Errorf("slot = %s surface %d, want s1 surface 1", sl.Slot, sl.Surface)
	}
	if len(sl.Bindings) != 1 || sl.Bindings[0].Config != "wide" || sl.Bindings[0].Surface != 1 {
		t.Errorf("bindings = %+v, want one wide/1 binding", sl.Bindings)
	}
	if len(sl.Glasses) != 2 {
		t.Errorf("candidates = %v, want 2", sl.Glasses)
	}
	for _, g := range sl.Glasses {
		if strings.Contains(g, ":") {
			t.Errorf("candidates = %v, want catalog glasses only (the model glass is not one)", sl.Glasses)
		}
	}
	if ic := out.Optimization.Glass.IncludeModel; ic == nil || *ic {
		t.Errorf("include_model = %v, want false written back", ic)
	}
	if sl.Diagnostics.Power == 0 || sl.Diagnostics.HMarginal == 0 {
		t.Errorf("diagnostics = %+v, want a non-zero power and marginal height", sl.Diagnostics)
	}
	if out.Metadata == nil || out.Metadata.Tool.Generator != "glass" {
		t.Errorf("metadata.generator = %v, want glass", out.Metadata)
	}

	// --include-model true keeps the model value as the first candidate.
	withModel := runGlassForTest(t, glassTestYAML, "rank", "--count", "2", "--include-model", "true")
	if got := withModel.Optimization.Glass.Candidates[0].Glasses; len(got) == 0 || got[0] != "1.51680:64.17" {
		t.Errorf("--include-model true candidates = %v, want the model glass first", got)
	}
}

// TestGlassSweep runs the campaign twice: the first pass evaluates both
// chunks, the second resumes them (no evaluation) and still ranks the same
// combinations. The saved lens must carry the catalog glass and no nd/vd
// variable for the replaced element.
func TestGlassSweep(t *testing.T) {
	ranked := runGlassForTest(t, glassTestYAML, "rank", "--count", "3")
	doc := ranked.Input
	doc.Optimization.Glass.Candidates[0].Glasses = []string{"G1", "G2", "G3"}
	body, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	save := filepath.Join(dir, "best")
	args := []string{"--draws", "2", "--keep", "2", "--chunks", "2", "--out", dir, "--save", save}
	first := runGlassForTest(t, string(body), append([]string{"sweep"}, args...)...)
	sr := first.GlassSweepResult
	if sr == nil {
		t.Fatal("no glass_sweep_result section")
	}
	if sr.Combinations != 3 || sr.Evaluated != 3 || sr.Kept != 2 || sr.Chunks != 2 {
		t.Fatalf("result = combinations %d evaluated %d kept %d chunks %d, want 3/3/2/2",
			sr.Combinations, sr.Evaluated, sr.Kept, sr.Chunks)
	}
	if len(sr.Wavelengths) != 3 {
		t.Errorf("wavelengths = %v, want the 3 design wavelengths", sr.Wavelengths)
	}
	if len(sr.Candidates) != 2 {
		t.Fatalf("candidates = %d, want 2", len(sr.Candidates))
	}
	if sr.Candidates[0].FocalLength == 0 || sr.Candidates[0].MaxSpotRMS == 0 {
		t.Errorf("candidate = %+v, want a focal length and spot RMS", sr.Candidates[0])
	}

	second := runGlassForTest(t, string(body), append([]string{"sweep"}, args...)...)
	if second.GlassSweepResult == nil {
		t.Fatal("no glass_sweep_result on resume")
	}
	if second.GlassSweepResult.Skipped != 2 || second.GlassSweepResult.Chunks != 0 {
		t.Errorf("resume skipped %d chunks and ran %d, want 2 skipped and 0 run",
			second.GlassSweepResult.Skipped, second.GlassSweepResult.Chunks)
	}
	if len(second.GlassSweepResult.Candidates) != 2 {
		t.Errorf("resume candidates = %d, want the 2 loaded ones", len(second.GlassSweepResult.Candidates))
	}

	files, err := filepath.Glob(save + "*.yaml")
	if err != nil || len(files) == 0 {
		t.Fatalf("saved files = %v, err %v", files, err)
	}
	saved, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	var lens types.Input
	if err := yaml.Unmarshal(saved, &lens); err != nil {
		t.Fatal(err)
	}
	mat := lens.Configs[0].Surfaces[0].Material
	if mat.Key == "" {
		t.Errorf("saved material = %+v, want a catalog key", mat)
	}
	for _, v := range lens.Optimization.SharedVariables {
		for _, b := range v.Bindings {
			if b.ID == 1 && (b.Param == "nd" || b.Param == "vd") {
				t.Errorf("saved lens still frees %s on surface 1 (%s)", b.Param, v.Name)
			}
		}
	}
}

// glassDesignEFL is the paraxial EFL of the test document with its own
// model glass: the value the sweep's repair must restore.
func glassDesignEFL(t *testing.T, doc types.Input) float64 {
	t.Helper()
	gc, _ := openGlass(&doc, "")
	wl := effectiveReferenceWavelength(doc.Chief)
	surfaces := doc.Configs[0].Surfaces
	surface.Precompute(surfaces)
	res := paraxial.Compute(types.System{Surfaces: surfaces}, wl, gc, 0, nil)
	return res.FocalLength
}

// TestGlassSweepRestoresEFL swaps to glasses that shift the focal length,
// then checks that the repair puts it back on the design value, that the saved
// lens carries the repaired layout, and that the image plane sits on the
// paraxial focus.
func TestGlassSweepRestoresEFL(t *testing.T) {
	ranked := runGlassForTest(t, glassTestYAML, "rank", "--count", "3")
	doc := ranked.Input
	doc.Optimization.Glass.Candidates[0].Glasses = []string{"G2", "G3"}
	body, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var design types.Input
	if err := yaml.Unmarshal([]byte(glassTestYAML), &design); err != nil {
		t.Fatal(err)
	}
	target := glassDesignEFL(t, design)
	if target <= 0 {
		t.Fatalf("design EFL = %v", target)
	}

	dir := t.TempDir()
	out := runGlassForTest(t, string(body), "sweep",
		"--draws", "2", "--keep", "1", "--refocus", "true",
		"--save", filepath.Join(dir, "best"))
	sr := out.GlassSweepResult
	if sr == nil || len(sr.Candidates) != 1 {
		t.Fatalf("result = %+v, want one candidate", sr)
	}
	c := sr.Candidates[0]
	if rel := math.Abs(c.FocalLength-target) / target; rel > 1e-4 {
		t.Errorf("focal_length = %v, want the design %v (relative error %v)", c.FocalLength, target, rel)
	}
	if c.EFLError > 1e-4 {
		t.Errorf("efl_error = %v, want < 1e-4", c.EFLError)
	}
	if c.EFLBefore == 0 || math.Abs(c.EFLBefore-target)/target < 1e-3 {
		t.Errorf("efl_before = %v, want a visible shift from %v (the repair must have work to do)", c.EFLBefore, target)
	}
	if c.LayoutChange == 0 {
		t.Errorf("layout_change = 0, want the moved curvature recorded")
	}

	savedBytes, err := os.ReadFile(c.File)
	if err != nil {
		t.Fatal(err)
	}
	var saved types.Input
	if err := yaml.Unmarshal(savedBytes, &saved); err != nil {
		t.Fatal(err)
	}
	if got := glassDesignEFL(t, saved); math.Abs(got-target)/target > 1e-4 {
		t.Errorf("saved EFL = %v, want %v", got, target)
	}
	gc, _ := openGlass(&saved, "")
	wl := effectiveReferenceWavelength(saved.Chief)
	res := paraxial.Compute(types.System{Surfaces: saved.Configs[0].Surfaces}, wl, gc, 0, nil)
	last := len(saved.Configs[0].Surfaces) - 1
	for last > 0 && saved.Configs[0].Surfaces[last].Radius() == 0 && saved.Configs[0].Surfaces[last].Thickness == 0 {
		last--
	}
	if math.Abs(res.SecondPrincipalFocus-saved.Configs[0].Surfaces[last].Thickness) > 1e-6 {
		t.Errorf("image distance = %v, want the paraxial BFD %v (refocus)",
			saved.Configs[0].Surfaces[last].Thickness, res.SecondPrincipalFocus)
	}
}

// TestGlassSweepAdjustOff checks that --adjust-efl false leaves the glass
// shift in place and records the residual instead of repairing it.
func TestGlassSweepAdjustOff(t *testing.T) {
	ranked := runGlassForTest(t, glassTestYAML, "rank", "--count", "3")
	doc := ranked.Input
	doc.Optimization.Glass.Candidates[0].Glasses = []string{"G2", "G3"}
	body, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	out := runGlassForTest(t, string(body), "sweep",
		"--draws", "2", "--keep", "1", "--adjust-efl", "false", "--refocus", "false")
	sr := out.GlassSweepResult
	if sr == nil || len(sr.Candidates) != 1 {
		t.Fatalf("result = %+v, want one candidate", sr)
	}
	if sr.Candidates[0].EFLError < 1e-3 {
		t.Errorf("efl_error = %v without repair, want the visible shift", sr.Candidates[0].EFLError)
	}
}

// TestGlassSweepPrefilter checks that the prefilter ranks by the paraxial
// colour metric and only the survivors reach the real-ray spot.
func TestGlassSweepPrefilter(t *testing.T) {
	ranked := runGlassForTest(t, glassTestYAML, "rank", "--count", "3")
	doc := ranked.Input
	doc.Optimization.Glass.Candidates[0].Glasses = []string{"G1", "G2", "G3"}
	body, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	out := runGlassForTest(t, string(body), "sweep",
		"--draws", "3", "--keep", "1", "--prefilter", "1")
	sr := out.GlassSweepResult
	if sr == nil {
		t.Fatal("no glass_sweep_result")
	}
	if sr.Sampled != 3 || sr.Prefiltered != 3 || sr.Evaluated != 1 {
		t.Errorf("sampled %d prefiltered %d evaluated %d, want 3/3/1", sr.Sampled, sr.Prefiltered, sr.Evaluated)
	}
	if len(sr.Candidates) != 1 || sr.Candidates[0].ColorMetric == 0 {
		t.Errorf("candidates = %+v, want one with a colour metric", sr.Candidates)
	}
}
