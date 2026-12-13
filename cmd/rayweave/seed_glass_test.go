package main

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/hiroki/rayweaver/internal/paraxial"
	"github.com/hiroki/rayweaver/internal/surface"
	"github.com/hiroki/rayweaver/internal/types"
)

const seedGlassTestYAML = `glass_catalog:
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

// runSeedGlassForTest runs one of the seed glass sub-commands with the given
// flags and returns stdout as a parsed pipeline document.
func runSeedGlassForTest(t *testing.T, input string, args ...string) types.Output {
	t.Helper()
	argv := append([]string{"rayweave", "seed"}, args...)
	out := runSeedDocumentForTest(t, argv, func() {
		if len(args) > 1 && args[0] == "glass" {
			switch args[1] {
			case "rank":
				runSeedGlassRank([]byte(input), args[2:])
			case "sweep":
				runSeedGlassSweep([]byte(input), args[2:])
			case "select":
				runSeedGlassSelect([]byte(input), args[2:])
			case "assign":
				runSeedGlassAssign([]byte(input), args[2:])
			case "merge":
				runSeedGlassMerge([]byte(input), args[2:])
			}
			return
		}
		runSeedGlassSweep([]byte(input), args[2:])
	})
	var parsed types.Output
	if err := yaml.Unmarshal(out, &parsed); err != nil {
		t.Fatalf("output yaml.Unmarshal: %v\n%s", err, out)
	}
	return parsed
}

// TestSeedGlassFileFlag ranks from an explicit AGF file: the file joins the
// catalog without a directory of its own and is recorded in
// glass_catalog.files, which the sweep then reads back.
func TestSeedGlassFileFlag(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.agf")
	agf := "CC TEST\nNM AGF-TEST 2 520636.252 1.51680 64.17 0 1\n" +
		"CD 1.265385420E+00 8.131040780E-03 1.441910730E-02 5.433032260E-02 1.003230280E+00 1.028211660E+02\nED\n"
	if err := os.WriteFile(path, []byte(agf), 0o644); err != nil {
		t.Fatal(err)
	}
	out := runSeedGlassForTest(t, seedGlassTestYAML, "glass", "rank", "--count", "2", "--glass-file", path)
	if out.GlassCatalog == nil || len(out.GlassCatalog.Files) != 1 || out.GlassCatalog.Files[0] != path {
		t.Fatalf("glass_catalog.files = %+v, want [%s]", out.GlassCatalog, path)
	}
	slots := out.Optimization.Seed.Glass.Candidates
	if len(slots) != 1 {
		t.Fatalf("slots = %d, want 1", len(slots))
	}
	if len(slots[0].Glasses) == 0 || slots[0].Glasses[0] != "AGF-TEST" {
		t.Errorf("glasses = %v, want the AGF file's glass first (it matches the model nd/vd exactly)", slots[0].Glasses)
	}

	// The sweep reads the recorded file list, so the same run works without
	// repeating --glass-file.
	out.Optimization.Seed.Glass.Candidates[0].Glasses = []string{"AGF-TEST"}
	body, err := yaml.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	res := runSeedGlassForTest(t, string(body), "glass", "sweep", "--draws", "1", "--keep", "1")
	if res.SeedGlassResult == nil || len(res.SeedGlassResult.Candidates) != 1 {
		t.Fatalf("sweep result = %+v, want one candidate", res.SeedGlassResult)
	}
	if got := res.SeedGlassResult.Candidates[0].Glasses["s1"]; got != "AGF-TEST" {
		t.Errorf("swept glass = %q, want AGF-TEST", got)
	}
}

// TestSeedGlassSweepSingleRun checks that --draws alone bounds the run to one
// chunk (no --chunks needed) and that a bare --save prefix lands beside the
// chunk files instead of in the working directory.
func TestSeedGlassSweepSingleRun(t *testing.T) {
	ranked := runSeedGlassForTest(t, seedGlassTestYAML, "glass", "rank", "--count", "3")
	doc := ranked.Input
	doc.Optimization.Seed.Glass.Candidates[0].Glasses = []string{"G1", "G2", "G3"}
	body, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	res := runSeedGlassForTest(t, string(body), "glass", "sweep",
		"--draws", "2", "--keep", "1", "--out", dir, "--save", "best")
	sr := res.SeedGlassResult
	if sr == nil {
		t.Fatal("no seed_glass_result section")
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

func TestSeedGlassRank(t *testing.T) {
	out := runSeedGlassForTest(t, seedGlassTestYAML, "glass", "rank", "--count", "2")
	if out.Optimization == nil || out.Optimization.Seed == nil || out.Optimization.Seed.Glass == nil {
		t.Fatal("rank wrote no optimization.seed.glass section")
	}
	slots := out.Optimization.Seed.Glass.Candidates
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
	if ic := out.Optimization.Seed.Glass.IncludeModel; ic == nil || *ic {
		t.Errorf("include_model = %v, want false written back", ic)
	}
	if sl.Diagnostics.Power == 0 || sl.Diagnostics.HMarginal == 0 {
		t.Errorf("diagnostics = %+v, want a non-zero power and marginal height", sl.Diagnostics)
	}
	if out.Metadata == nil || out.Metadata.Tool.Generator != "seed" {
		t.Errorf("metadata.generator = %v, want seed", out.Metadata)
	}

	// --include-model true keeps the model value as the first candidate.
	withModel := runSeedGlassForTest(t, seedGlassTestYAML, "glass", "rank", "--count", "2", "--include-model", "true")
	if got := withModel.Optimization.Seed.Glass.Candidates[0].Glasses; len(got) == 0 || got[0] != "1.51680:64.17" {
		t.Errorf("--include-model true candidates = %v, want the model glass first", got)
	}
}

// TestSeedGlassSweep runs the campaign twice: the first pass evaluates both
// chunks, the second resumes them (no evaluation) and still ranks the same
// combinations. The saved lens must carry the catalog glass and no nd/vd
// variable for the replaced element.
func TestSeedGlassSweep(t *testing.T) {
	ranked := runSeedGlassForTest(t, seedGlassTestYAML, "glass", "rank", "--count", "3")
	doc := ranked.Input
	doc.Optimization.Seed.Glass.Candidates[0].Glasses = []string{"G1", "G2", "G3"}
	body, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	save := filepath.Join(dir, "best")
	args := []string{"--draws", "2", "--keep", "2", "--chunks", "2", "--out", dir, "--save", save}
	first := runSeedGlassForTest(t, string(body), append([]string{"glass", "sweep"}, args...)...)
	sr := first.SeedGlassResult
	if sr == nil {
		t.Fatal("no seed_glass_result section")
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

	second := runSeedGlassForTest(t, string(body), append([]string{"glass", "sweep"}, args...)...)
	if second.SeedGlassResult == nil {
		t.Fatal("no seed_glass_result on resume")
	}
	if second.SeedGlassResult.Skipped != 2 || second.SeedGlassResult.Chunks != 0 {
		t.Errorf("resume skipped %d chunks and ran %d, want 2 skipped and 0 run",
			second.SeedGlassResult.Skipped, second.SeedGlassResult.Chunks)
	}
	if len(second.SeedGlassResult.Candidates) != 2 {
		t.Errorf("resume candidates = %d, want the 2 loaded ones", len(second.SeedGlassResult.Candidates))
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

// seedGlassDesignEFL is the paraxial EFL of the test document with its own
// model glass: the value the sweep's repair must restore.
func seedGlassDesignEFL(t *testing.T, doc types.Input) float64 {
	t.Helper()
	gc, _ := openGlass(&doc, "")
	wl := effectiveReferenceWavelength(doc.Chief)
	surfaces := doc.Configs[0].Surfaces
	surface.Precompute(surfaces)
	res := paraxial.Compute(types.System{Surfaces: surfaces}, wl, gc, 0, nil)
	return res.FocalLength
}

// TestSeedGlassSweepRestoresEFL swaps to glasses that shift the focal length,
// then checks that the repair puts it back on the design value, that the saved
// lens carries the repaired layout, and that the image plane sits on the
// paraxial focus.
func TestSeedGlassSweepRestoresEFL(t *testing.T) {
	ranked := runSeedGlassForTest(t, seedGlassTestYAML, "glass", "rank", "--count", "3")
	doc := ranked.Input
	doc.Optimization.Seed.Glass.Candidates[0].Glasses = []string{"G2", "G3"}
	body, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var design types.Input
	if err := yaml.Unmarshal([]byte(seedGlassTestYAML), &design); err != nil {
		t.Fatal(err)
	}
	target := seedGlassDesignEFL(t, design)
	if target <= 0 {
		t.Fatalf("design EFL = %v", target)
	}

	dir := t.TempDir()
	out := runSeedGlassForTest(t, string(body), "glass", "sweep",
		"--draws", "2", "--keep", "1", "--refocus", "true",
		"--save", filepath.Join(dir, "best"))
	sr := out.SeedGlassResult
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
	if got := seedGlassDesignEFL(t, saved); math.Abs(got-target)/target > 1e-4 {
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

// TestSeedGlassSweepAdjustOff checks that --adjust-efl false leaves the glass
// shift in place and records the residual instead of repairing it.
func TestSeedGlassSweepAdjustOff(t *testing.T) {
	ranked := runSeedGlassForTest(t, seedGlassTestYAML, "glass", "rank", "--count", "3")
	doc := ranked.Input
	doc.Optimization.Seed.Glass.Candidates[0].Glasses = []string{"G2", "G3"}
	body, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	out := runSeedGlassForTest(t, string(body), "glass", "sweep",
		"--draws", "2", "--keep", "1", "--adjust-efl", "false", "--refocus", "false")
	sr := out.SeedGlassResult
	if sr == nil || len(sr.Candidates) != 1 {
		t.Fatalf("result = %+v, want one candidate", sr)
	}
	if sr.Candidates[0].EFLError < 1e-3 {
		t.Errorf("efl_error = %v without repair, want the visible shift", sr.Candidates[0].EFLError)
	}
}

// TestSeedGlassSweepPrefilter checks that the prefilter ranks by the paraxial
// colour metric and only the survivors reach the real-ray spot.
func TestSeedGlassSweepPrefilter(t *testing.T) {
	ranked := runSeedGlassForTest(t, seedGlassTestYAML, "glass", "rank", "--count", "3")
	doc := ranked.Input
	doc.Optimization.Seed.Glass.Candidates[0].Glasses = []string{"G1", "G2", "G3"}
	body, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	out := runSeedGlassForTest(t, string(body), "glass", "sweep",
		"--draws", "3", "--keep", "1", "--prefilter", "1")
	sr := out.SeedGlassResult
	if sr == nil {
		t.Fatal("no seed_glass_result")
	}
	if sr.Sampled != 3 || sr.Prefiltered != 3 || sr.Evaluated != 1 {
		t.Errorf("sampled %d prefiltered %d evaluated %d, want 3/3/1", sr.Sampled, sr.Prefiltered, sr.Evaluated)
	}
	if len(sr.Candidates) != 1 || sr.Candidates[0].ColorMetric == 0 {
		t.Errorf("candidates = %+v, want one with a colour metric", sr.Candidates)
	}
}
