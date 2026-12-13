package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/paraxial"
	"github.com/hiroki/rayweaver/internal/surface"
	"github.com/hiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

// seedGlassAssignYAML is two model-glass singlets with free nd/vd on both
// elements, so assign can replace one slot and leave the other as model glass.
const seedGlassAssignYAML = `glass_catalog:
  entries:
    - {type: catalog, name: G1, dispersion_formula: sellmeier_1,
       coefficients: [1.265385420, 0.008131040780, 0.01441910730, 0.05433032260, 1.003230280, 102.8211660]}
    - {type: catalog, name: G2, dispersion_formula: sellmeier_1,
       coefficients: [1.581500000, 0.008131040780, 0.01441910730, 0.05433032260, 1.003230280, 102.8211660]}
    - {type: catalog, name: G3, dispersion_formula: sellmeier_1,
       coefficients: [1.364900000, 0.008131040780, 0.01441910730, 0.05433032260, 1.003230280, 102.8211660]}
chief:
  reference_wavelength: 0.00058756
  reference_surface: 5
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
      - {id: 2, type: sphere, radius: -200, thickness: 2, material: AIR, diameter: 20}
      - {id: 3, type: sphere, radius: 40, thickness: 4, material: {nd: 1.62, vd: 36.0}, diameter: 16}
      - {id: 4, type: sphere, radius: -100, thickness: 40, material: AIR, diameter: 16}
      - {id: 5, type: sphere, radius: 0, thickness: 0, material: AIR, diameter: 16}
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
      max: 0.05
      active: true
      bindings:
        - {config: wide, id: 1, param: curvature}
    - name: s3_nd
      min: 1.4
      max: 1.9
      active: true
      bindings:
        - {config: wide, id: 3, param: nd}
    - name: s3_vd
      min: 20
      max: 80
      active: true
      bindings:
        - {config: wide, id: 3, param: vd}
    - name: s3_curvature
      min: 0.005
      max: 0.05
      active: true
      bindings:
        - {config: wide, id: 3, param: curvature}
`

// TestSeedGlassAssignPartial replaces one of two slots: the named element gets
// the catalog glass and loses its nd/vd variables, the other keeps its model
// glass and its variables, and the EFL repair leaves the design focal length.
func TestSeedGlassAssignPartial(t *testing.T) {
	ranked := runSeedGlassForTest(t, seedGlassAssignYAML, "glass", "rank", "--count", "2")
	if ranked.Optimization == nil || ranked.Optimization.Seed == nil || ranked.Optimization.Seed.Glass == nil {
		t.Fatal("rank wrote no optimization.seed.glass section")
	}
	if got := len(ranked.Optimization.Seed.Glass.Candidates); got != 2 {
		t.Fatalf("rank found %d slots, want 2", got)
	}
	rankedBytes := yamlBytes(t, ranked)

	gc, _ := openGlass(&ranked.Input, "")
	if gc == nil {
		t.Fatal("ranked document has no catalog")
	}
	wl := 0.00058756
	before := seedGlassEFL(t, ranked.Configs[0].Surfaces, wl, gc)

	out := runSeedGlassForTest(t, string(rankedBytes), "glass", "assign", "--set", "s3=G2")
	res := out.SeedGlassAssign
	if res == nil {
		t.Fatal("assign wrote no seed_glass_assign_result")
	}
	if len(res.Applied) != 1 || res.Applied[0].Slot != "s3" || res.Applied[0].Glass != "G2" {
		t.Fatalf("applied = %+v, want s3=G2", res.Applied)
	}
	if res.Applied[0].Surface != 3 || len(res.Applied[0].Bindings) != 1 ||
		res.Applied[0].Bindings[0].Config != "wide" || res.Applied[0].Bindings[0].Surface != 3 {
		t.Errorf("applied binding = %+v, want wide/3", res.Applied[0])
	}
	if len(res.ModelSlots) != 1 || res.ModelSlots[0] != "s1" {
		t.Errorf("model slots = %v, want [s1]", res.ModelSlots)
	}

	// S3 is the catalog key; S1 is untouched model glass.
	surfaces := out.Configs[0].Surfaces
	if m := materialAt(surfaces, 3); m.Key != "G2" {
		t.Errorf("S3 material = %+v, want key G2", m)
	}
	if m := materialAt(surfaces, 1); m.Key != "" || m.ND != 1.5168 || m.VD != 64.17 {
		t.Errorf("S1 material = %+v, want the untouched model glass", m)
	}

	// Only the replaced slot loses its nd/vd variables.
	var names []string
	for _, sv := range out.Optimization.SharedVariables {
		names = append(names, sv.Name)
	}
	joined := strings.Join(names, ",")
	if strings.Contains(joined, "s3_nd") || strings.Contains(joined, "s3_vd") {
		t.Errorf("S3 nd/vd variables survived: %v", names)
	}
	for _, want := range []string{"s1_nd", "s1_vd", "s1_curvature", "s3_curvature"} {
		if !strings.Contains(joined, want) {
			t.Errorf("assign dropped %s: %v", want, names)
		}
	}

	after := seedGlassEFL(t, surfaces, wl, gc)
	if before <= 0 || after <= 0 || absFloat(after-before)/before > 1e-3 {
		t.Errorf("EFL %.6f -> %.6f, want the design value restored", before, after)
	}

	// list seed renders the assignment next to the other seed sections.
	listed := string(runCommand(t, []string{"rayweave", "list", "seed"}, func() {
		runList(yamlBytes(t, out))
	}))
	for _, want := range []string{"Seed glass assignment (1 applied, 1 model):", "s3", "G2", "model slots: s1"} {
		if !strings.Contains(listed, want) {
			t.Errorf("list seed missing %q:\n%s", want, listed)
		}
	}
}

// TestSeedGlassAssignSave writes the same document to --save and adds the .yaml
// extension for a bare path.
func TestSeedGlassAssignSave(t *testing.T) {
	ranked := runSeedGlassForTest(t, seedGlassAssignYAML, "glass", "rank", "--count", "2")
	rankedBytes := yamlBytes(t, ranked)
	path := filepath.Join(t.TempDir(), "assigned")
	out := runSeedGlassForTest(t, string(rankedBytes), "glass", "assign", "--set", "s1=G1", "--save", path)
	data, err := os.ReadFile(path + ".yaml")
	if err != nil {
		t.Fatalf("--save did not write the document: %v", err)
	}
	var saved types.Output
	if err := yaml.Unmarshal(data, &saved); err != nil {
		t.Fatalf("saved yaml.Unmarshal: %v", err)
	}
	if saved.SeedGlassAssign == nil || len(saved.SeedGlassAssign.Applied) != 1 || saved.SeedGlassAssign.Applied[0].Glass != "G1" {
		t.Errorf("saved assignment = %+v, want s1=G1", saved.SeedGlassAssign)
	}
	if out.SeedGlassAssign == nil {
		t.Error("stdout lost the assignment result")
	}
}

// TestSeedGlassAssignPolicy checks the sweep section supplies the default EFL
// policy and that the flags write back there.
func TestSeedGlassAssignPolicy(t *testing.T) {
	ranked := runSeedGlassForTest(t, seedGlassAssignYAML, "glass", "rank", "--count", "2")
	rankedBytes := yamlBytes(t, ranked)
	off := runSeedGlassForTest(t, string(rankedBytes), "glass", "assign", "--set", "s1=G1", "--adjust-efl", "false")
	if off.Optimization.Seed.Glass.Sweep == nil || off.Optimization.Seed.Glass.Sweep.AdjustEFL == nil ||
		*off.Optimization.Seed.Glass.Sweep.AdjustEFL {
		t.Errorf("--adjust-efl false was not written back: %+v", off.Optimization.Seed.Glass.Sweep)
	}
}

// TestParseSeedGlassAssignmentsRejects pins the input validation: unknown
// slots/glasses, inline model glasses and duplicate slots are errors.
func TestParseSeedGlassAssignmentsRejects(t *testing.T) {
	input := parseYAML[types.Input]([]byte(seedGlassAssignYAML))
	gc, _ := openGlass(&input, "")
	slots := []types.SeedGlassSlot{{Slot: "s1"}, {Slot: "s3"}}
	for _, tc := range []struct {
		name string
		sets []string
		want string
	}{
		{"unknown slot", []string{"s9=G1"}, "unknown slot"},
		{"unknown glass", []string{"s1=NOPE"}, "not in the loaded catalog"},
		{"inline model", []string{"s1=1.52:60"}, "inline model glass"},
		{"duplicate slot", []string{"s1=G1", "s1=G2"}, "assigned twice"},
		{"malformed", []string{"s1"}, "want SLOT=GLASS"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseSeedGlassAssignments(tc.sets, slots, gc)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func seedGlassEFL(t *testing.T, surfaces []types.Surface, wl float64, gc *glass.Catalog) float64 {
	t.Helper()
	surface.Precompute(surfaces)
	nIdx := paraxial.Indices(surfaces, wl, gc)
	efl, ok := firstOrderEFL(surfaces, nIdx)
	if !ok {
		fo := paraxial.FirstOrderWithIndices(surfaces, nIdx)
		t.Fatalf("first-order EFL failed: surfaces %d indices %d fo %+v", len(surfaces), len(nIdx), fo)
	}
	return efl
}

func materialAt(surfaces []types.Surface, id int) types.Material {
	for _, s := range surfaces {
		if s.ID == id {
			return s.Material
		}
	}
	return types.Material{}
}

func absFloat(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
