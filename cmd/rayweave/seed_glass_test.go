package main

import (
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/hiroki/rayweaver/internal/types"
)

const seedGlassTestYAML = `glass_catalog:
  entries:
    - {type: model, name: G1, nd: 1.5168, vd: 64.17}
    - {type: model, name: G2, nd: 1.62, vd: 36.0}
    - {type: model, name: G3, nd: 1.55, vd: 50.0}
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
`

// runSeedGlassForTest runs one of the seed glass sub-commands with the given
// flags and returns stdout as a parsed pipeline document.
func runSeedGlassForTest(t *testing.T, input string, args ...string) types.Output {
	t.Helper()
	argv := append([]string{"rayweave", "seed"}, args...)
	out := runSeedDocumentForTest(t, argv, func() {
		if len(args) > 1 && args[0] == "glass" && args[1] == "rank" {
			runSeedGlassRank([]byte(input), args[2:])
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
	if sl.Diagnostics.Power == 0 || sl.Diagnostics.HMarginal == 0 {
		t.Errorf("diagnostics = %+v, want a non-zero power and marginal height", sl.Diagnostics)
	}
	if out.Metadata == nil || out.Metadata.Tool.Generator != "seed" {
		t.Errorf("metadata.generator = %v, want seed", out.Metadata)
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
