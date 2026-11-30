package main

import (
	"bytes"
	"flag"
	"io"
	"math"
	"os"
	"reflect"
	"testing"

	"github.com/hiroki/rayweaver/internal/clispec"
	"github.com/hiroki/rayweaver/internal/dls"
	"github.com/hiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

const seedSmokeYAML = `glass_catalog:
  entries:
    - {type: model, name: N-BK7, nd: 1.5168, vd: 64.17}
chief:
  reference_surface: 3
  reference_wavelength: 0.00058756
  num_rays: 8
  grid_type: polar
  stop_surface: 2
  fields:
    - {angle: 0, weight: 1}
    - {angle: 4, weight: 1}
configs:
  - id: wide
    active: true
    weight: 1
    fields:
      - {id: 0, angle_deg: 0, weight: 1}
      - {id: 1, angle_deg: 4, weight: 1}
    wavelengths:
      - {id: 0, value: 0.00058756, weight: 1}
    surfaces:
      - {id: 1, type: sphere, radius: 60, thickness: 5, material: N-BK7, diameter: 24}
      - {id: 2, type: sphere, radius: -200, thickness: 4, material: N-BK7, diameter: 22}
      - {id: 3, type: sphere, radius: 0, thickness: 40, material: AIR, diameter: 22}
  - id: tele
    active: true
    weight: 1
    fields:
      - {id: 0, angle_deg: 0, weight: 1}
      - {id: 1, angle_deg: 4, weight: 1}
    wavelengths:
      - {id: 0, value: 0.00058756, weight: 1}
    surfaces:
      - {id: 1, type: sphere, radius: 90, thickness: 5, material: N-BK7, diameter: 24}
      - {id: 2, type: sphere, radius: -260, thickness: 4, material: N-BK7, diameter: 22}
      - {id: 3, type: sphere, radius: 0, thickness: 70, material: AIR, diameter: 22}
optimization:
  shared_variables:
    - name: s1_curvature
      min: 0.008
      max: 0.022
      active: true
      bindings:
        - {config: wide, id: 1, param: curvature}
        - {config: tele, id: 1, param: curvature}
    - name: s2_curvature
      min: -0.012
      max: -0.003
      active: true
      bindings:
        - {config: wide, id: 2, param: curvature}
        - {config: tele, id: 2, param: curvature}
`

// runSeedForTest runs the command with the given extra flags and returns the
// parsed pipeline output.
func runSeedForTest(t *testing.T, input string, extra ...string) types.Output {
	t.Helper()
	oldArgs := os.Args
	oldStdout := os.Stdout
	oldStderr := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	_, ew, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	os.Stderr = ew
	os.Args = append([]string{"rayweave", "seed", "run"}, extra...)
	func() {
		defer func() {
			os.Args = oldArgs
			os.Stdout = oldStdout
			os.Stderr = oldStderr
		}()
		runSeed([]byte(input), extra)
		w.Close()
		ew.Close()
	}()
	var out bytes.Buffer
	if _, err := io.Copy(&out, r); err != nil {
		t.Fatal(err)
	}
	r.Close()
	var parsed types.Output
	if err := yaml.Unmarshal(out.Bytes(), &parsed); err != nil {
		t.Fatalf("output yaml.Unmarshal: %v", err)
	}
	return parsed
}

func TestSeedEndToEnd(t *testing.T) {
	out := runSeedForTest(t, seedSmokeYAML, "--samples", "32", "--top-n", "4", "--min-throughput", "0.5", "--coarse-rays", "8")
	res := out.SeedResult
	if res == nil {
		t.Fatal("no seed_result section")
	}
	if res.Sampled != 32 || res.Evaluated != 32 {
		t.Fatalf("sampled/evaluated = %d/%d, want 32/32", res.Sampled, res.Evaluated)
	}
	if res.Feasible != 32 {
		t.Fatalf("feasible = %d, want 32", res.Feasible)
	}
	if res.Kept != 4 || len(res.Candidates) != 4 {
		t.Fatalf("kept = %d (%d candidates), want 4", res.Kept, len(res.Candidates))
	}
	if len(res.Clusters) != 1 {
		t.Fatalf("clusters = %d, want 1", len(res.Clusters))
	}
	if res.Params.Mode != "sobol" || res.Params.Scramble != 1 {
		t.Fatalf("params mode/scramble = %q/%d, want sobol/1", res.Params.Mode, res.Params.Scramble)
	}
	if res.Params.MinClusterSize < 2 || res.Params.MinSamples < 2 {
		t.Fatalf("resolved cluster sizes not reported: %d/%d", res.Params.MinClusterSize, res.Params.MinSamples)
	}
	if res.FirstFeasibleIndex != 0 {
		t.Fatalf("first_feasible_index = %d, want 0", res.FirstFeasibleIndex)
	}
	if res.BestIndex != 0 || res.Candidates[0].Index != 0 {
		t.Fatalf("best candidate is not first: %+v (best_index %d)", res.Candidates[0], res.BestIndex)
	}
	if res.Candidates[0].Cluster != 0 {
		t.Fatalf("best candidate cluster = %d, want 0", res.Candidates[0].Cluster)
	}
	if len(res.Candidates[0].Variables) != 2 {
		t.Fatalf("candidate variables = %d, want 2", len(res.Candidates[0].Variables))
	}
	// The best candidate's prescription is written back into the document.
	if len(out.Configs) != 2 || len(out.Configs[0].Surfaces) != 3 {
		t.Fatalf("configs were not written back: %+v", out.Configs)
	}
}

// seedPupilSmokeYAML is a single-config document whose pupil plane is a
// variable in `optimization.variables` (the single-config spelling), used to
// check that the sampled plane reaches the output document.
const seedPupilSmokeYAML = `glass_catalog:
  entries:
    - {type: model, name: N-BK7, nd: 1.5168, vd: 64.17}
chief:
  reference_surface: 3
  reference_wavelength: 0.00058756
  num_rays: 8
  grid_type: polar
  stop_surface: 2
  pupil_model: {mode: virtual_entrance_pupil, axial_position: 0, diameter: 8}
  fields:
    - {angle: 0, weight: 1}
    - {angle: 4, weight: 1}
configs:
  - id: nominal
    active: true
    weight: 1
    fields:
      - {id: 0, angle_deg: 0, weight: 1}
      - {id: 1, angle_deg: 4, weight: 1}
    wavelengths:
      - {id: 0, value: 0.00058756, weight: 1}
    surfaces:
      - {id: 1, type: sphere, radius: 60, thickness: 5, material: N-BK7, diameter: 24}
      - {id: 2, type: sphere, radius: -200, thickness: 4, material: N-BK7, diameter: 22}
      - {id: 3, type: sphere, radius: 0, thickness: 40, material: AIR, diameter: 22}
optimization:
  variables:
    - {name: s1_curvature, target: {type: surface, id: 1, param: curvature}, min: 0.008, max: 0.022, active: true}
    - {name: ep, target: {type: pupil_model, param: axial_position}, min: -5, max: 5, active: true}
`

func TestSeedWritesBackTheSampledPupil(t *testing.T) {
	out := runSeedForTest(t, seedPupilSmokeYAML, "--samples", "16", "--top-n", "2", "--coarse-rays", "8")
	res := out.SeedResult
	if res == nil || len(res.Candidates) == 0 {
		t.Fatal("no kept candidate")
	}
	if out.Chief == nil || out.Chief.PupilModel == nil {
		t.Fatal("output lost the pupil model")
	}
	want := math.NaN()
	for _, v := range res.Candidates[0].Variables {
		if v.Name == "ep" {
			want = v.Value
		}
	}
	if math.IsNaN(want) {
		t.Fatal("best candidate does not report the pupil variable")
	}
	if got := out.Chief.PupilModel.AxialPosition; got != want {
		t.Fatalf("written-back pupil = %v, want the sampled %v", got, want)
	}
}

func TestSeedDeterministicAcrossWorkers(t *testing.T) {
	a := runSeedForTest(t, seedSmokeYAML, "--samples", "48", "--top-n", "5", "--min-throughput", "0.5", "--workers", "1")
	b := runSeedForTest(t, seedSmokeYAML, "--samples", "48", "--top-n", "5", "--min-throughput", "0.5", "--workers", "5")
	if a.SeedResult == nil || b.SeedResult == nil {
		t.Fatal("missing seed_result")
	}
	a.SeedResult.Params.Workers = 0
	b.SeedResult.Params.Workers = 0
	if !reflect.DeepEqual(a.SeedResult, b.SeedResult) {
		t.Fatal("seed_result depends on the worker count")
	}
}

func TestSeedUniformMode(t *testing.T) {
	out := runSeedForTest(t, seedSmokeYAML, "--samples", "24", "--top-n", "3", "--min-throughput", "0.5", "--mode", "uniform")
	if out.SeedResult == nil || out.SeedResult.Params.Mode != "uniform" {
		t.Fatalf("uniform mode did not run: %+v", out.SeedResult)
	}
	if out.SeedResult.Feasible != 24 {
		t.Fatalf("feasible = %d, want 24", out.SeedResult.Feasible)
	}
}

func TestSeedFanMode(t *testing.T) {
	out := runSeedForTest(t, seedSmokeYAML, "--samples", "24", "--top-n", "3",
		"--rays", "fan", "--min-throughput", "0.5", "--coarse-rays", "8")
	res := out.SeedResult
	if res == nil {
		t.Fatal("no seed_result section")
	}
	if res.Params.Rays != "fan" {
		t.Fatalf("rays = %q, want fan", res.Params.Rays)
	}
	if res.Feasible != 24 {
		t.Fatalf("feasible = %d, want 24 (the smoke document has no first-order target)", res.Feasible)
	}
	if len(res.Candidates) != 3 {
		t.Fatalf("kept %d candidates, want 3", len(res.Candidates))
	}
}

func TestSeedFanDeterministicAcrossWorkers(t *testing.T) {
	a := runSeedForTest(t, seedSmokeYAML, "--samples", "16", "--top-n", "3",
		"--rays", "fan", "--min-throughput", "0.5", "--coarse-rays", "8", "--workers", "1")
	b := runSeedForTest(t, seedSmokeYAML, "--samples", "16", "--top-n", "3",
		"--rays", "fan", "--min-throughput", "0.5", "--coarse-rays", "8", "--workers", "4")
	if a.SeedResult == nil || b.SeedResult == nil {
		t.Fatal("missing seed_result")
	}
	a.SeedResult.Params.Workers = 0
	b.SeedResult.Params.Workers = 0
	if !reflect.DeepEqual(a.SeedResult, b.SeedResult) {
		t.Fatal("fan mode depends on the worker count")
	}
}

func TestSeedResolveFanBackFocusRepair(t *testing.T) {
	input := types.Input{Optimization: &types.OptimizationConfig{}}
	o := clispec.Bind(clispec.Seed, flag.NewFlagSet("seed", flag.ContinueOnError))
	if err := o.Parse([]string{
		"--rays", "fan",
		"--back-focus", "20",
		"--back-focus-tolerance", "0.1",
		"--paraxial-repair", "true",
		"--repair-gap", "5",
		"--repair-iterations", "4",
	}); err != nil {
		t.Fatal(err)
	}
	sc := resolveSeedConfig(&input, o)
	if sc.Rays != "fan" {
		t.Fatalf("rays = %q, want fan", sc.Rays)
	}
	if sc.BackFocus == nil || sc.BackFocus.Target != 20 || sc.BackFocus.Tolerance != 0.1 {
		t.Fatalf("back focus = %+v, want target 20 tolerance 0.1", sc.BackFocus)
	}
	if sc.ParaxialRepair == nil || !sc.ParaxialRepair.Enabled ||
		sc.ParaxialRepair.GapSurface != 5 || sc.ParaxialRepair.Iterations != 4 {
		t.Fatalf("paraxial repair = %+v, want enabled gap 5 iterations 4", sc.ParaxialRepair)
	}
	if err := validateSeedConfig(sc); err != nil {
		t.Fatalf("validate: %v", err)
	}
}

func TestSeedValidateRejectsUnknownRays(t *testing.T) {
	sc := types.SeedConfig{
		Samples: 1, TopN: 1, Mode: "sobol", Space: "bounds", CoarseRays: 1,
		Rays: "bad", MinThroughput: 0.9, MaxPoints: 1,
		Cluster: &types.SeedClusterConfig{},
	}
	if err := validateSeedConfig(sc); err == nil {
		t.Fatal("unknown --rays was accepted")
	}
}

func TestSeedStopVariableIndicesSingleConfig(t *testing.T) {
	opt := &types.OptimizationConfig{
		Variables: []types.OptimizationVariable{
			{Name: "stop", Active: true,
				Target: types.VariableTarget{Type: "surface", ID: 5, Param: "diameter"}},
			{Name: "c1", Active: true,
				Target: types.VariableTarget{Type: "surface", ID: 1, Param: "curvature"}},
		},
	}
	vars := []dls.VariableInfo{{Name: "stop"}, {Name: "c1"}}
	got := seedStopVariableIndices(opt, vars, 5, "config1")
	if len(got) != 1 {
		t.Fatalf("got %d stop variables, want 1: %+v", len(got), got)
	}
	if sv, ok := got["config1"]; !ok || sv.idx != 0 {
		t.Fatalf("single-config stop = %+v, want idx 0", sv)
	}
}

func TestSeedResolveBackFocusMin(t *testing.T) {
	input := types.Input{Optimization: &types.OptimizationConfig{}}
	o := clispec.Bind(clispec.Seed, flag.NewFlagSet("seed", flag.ContinueOnError))
	if err := o.Parse([]string{"--back-focus", "20", "--back-focus-kind", "min"}); err != nil {
		t.Fatal(err)
	}
	sc := resolveSeedConfig(&input, o)
	if sc.BackFocus == nil || sc.BackFocus.Kind != "min" || sc.BackFocus.Target != 20 {
		t.Fatalf("back focus = %+v, want kind min target 20", sc.BackFocus)
	}
	if err := validateSeedConfig(sc); err != nil {
		t.Fatalf("validate: %v", err)
	}
}

func TestSeedStopVariableIndices(t *testing.T) {
	opt := &types.OptimizationConfig{
		LocalVariables: []types.LocalVariableDef{
			{Name: "wide_stop", Config: "wide", Active: true,
				Target: types.VariableTarget{Type: "surface", ID: 5, Param: "diameter"}},
			{Name: "mid_curvature", Config: "mid", Active: true,
				Target: types.VariableTarget{Type: "surface", ID: 5, Param: "curvature"}},
			{Name: "tele_stop", Config: "tele", Active: true,
				Target: types.VariableTarget{Type: "surface", ID: 5, Param: "diameter"}},
		},
	}
	vars := []dls.VariableInfo{
		{Name: "wide_stop"}, {Name: "mid_curvature"}, {Name: "tele_stop"},
	}
	got := seedStopVariableIndices(opt, vars, 5, "")
	if len(got) != 2 {
		t.Fatalf("got %d stop variables, want 2: %+v", len(got), got)
	}
	if sv, ok := got["wide"]; !ok || sv.idx != 0 {
		t.Fatalf("wide stop = %+v, want idx 0", sv)
	}
	if _, ok := got["mid"]; ok {
		t.Fatal("mid curvature variable was treated as a stop control")
	}
	if sv, ok := got["tele"]; !ok || sv.idx != 2 {
		t.Fatalf("tele stop = %+v, want idx 2", sv)
	}
}

func TestSeedResolveDefaults(t *testing.T) {
	input := types.Input{Optimization: &types.OptimizationConfig{}}
	o := clispec.Bind(clispec.Seed, flag.NewFlagSet("seed", flag.ContinueOnError))
	_ = o.Parse(nil)
	sc := resolveSeedConfig(&input, o)
	if sc.Mode != "sobol" || sc.Space != "bounds" || sc.Samples != 1000 || sc.TopN != 10 {
		t.Fatalf("unexpected defaults: %+v", sc)
	}
	if sc.Scramble == nil || *sc.Scramble != 1 {
		t.Fatalf("scramble default = %v, want 1", sc.Scramble)
	}
	if sc.Cluster == nil || sc.Cluster.Enabled == nil || !*sc.Cluster.Enabled {
		t.Fatal("clustering is not enabled by default")
	}
	if sc.Cluster.AllowSingleCluster == nil || !*sc.Cluster.AllowSingleCluster {
		t.Fatal("allow_single_cluster is not enabled by default")
	}
	if sc.Cluster.Whitening == nil || !*sc.Cluster.Whitening {
		t.Fatal("whitening is not enabled by default")
	}
}

func TestSeedResolveCLIWins(t *testing.T) {
	input := types.Input{Optimization: &types.OptimizationConfig{Seed: &types.SeedConfig{
		Samples: 7, TopN: 2, Mode: "uniform",
	}}}
	o := clispec.Bind(clispec.Seed, flag.NewFlagSet("seed", flag.ContinueOnError))
	if err := o.Parse([]string{"--samples", "99", "--cluster", "false", "--scramble", "0"}); err != nil {
		t.Fatal(err)
	}
	sc := resolveSeedConfig(&input, o)
	if sc.Samples != 99 || sc.Mode != "uniform" || sc.TopN != 2 {
		t.Fatalf("CLI did not win: %+v", sc)
	}
	if sc.Cluster.Enabled == nil || *sc.Cluster.Enabled {
		t.Fatal("--cluster false was not applied")
	}
	if sc.Scramble == nil || *sc.Scramble != 0 {
		t.Fatalf("scramble = %v, want the explicit 0", sc.Scramble)
	}
}

func TestSeedEdgeVarsSharedBinding(t *testing.T) {
	oc := &types.OptimizationConfig{SharedVariables: []types.SharedVariable{{
		Name: "t1",
		Bindings: []types.SharedVariableBinding{
			{Config: "wide", ID: 1, Param: "thickness"},
			{Config: "tele", ID: 1, Param: "thickness"},
		},
	}}}
	vars := []dls.VariableInfo{{Name: "t1", Param: "thickness", Min: 2, Max: 8}}
	got := seedEdgeVars(oc, vars, []int{1}, true)
	if len(got) != 1 || got[0].surface != 1 || got[0].idx != 0 {
		t.Fatalf("edge vars = %+v, want surface 1 idx 0", got)
	}
	if seedEdgeVars(oc, vars, []int{1}, false) != nil {
		t.Fatal("disabled thickness repair still returns edge vars")
	}
}

// TestGateGeometry pins the shared geometry gate: the first surface that misses
// a limit owns the rejection key, and the violation grows with the miss.
func TestGateGeometry(t *testing.T) {
	c := &seedContext{minGap: 0.2, maxGap: 25}
	ok := []types.Surface{{ID: 1, Thickness: 2}, {ID: 2, Thickness: 2}, {ID: 3, Thickness: 0}}
	if g := c.gateGeometry("wide", ok); g.failed() || g.Violation != 0 {
		t.Fatalf("clean surfaces: %+v", g)
	}
	thin := []types.Surface{{ID: 1, Thickness: 2}, {ID: 2, Thickness: 0.1}, {ID: 3, Thickness: 0}}
	g := c.gateGeometry("wide", thin)
	if g.Reason != "gap:wide/2" {
		t.Fatalf("reason = %q, want gap:wide/2", g.Reason)
	}
	if g.Violation <= 1 {
		t.Fatalf("violation = %v, want > 1 (below the gap floor)", g.Violation)
	}
	// The airspace before the image plane is exempt from the ceiling.
	last := []types.Surface{{ID: 1, Thickness: 2}, {ID: 2, Thickness: 40}, {ID: 3, Thickness: 0}}
	if g := c.gateGeometry("wide", last); g.failed() {
		t.Fatalf("back focus was capped: %+v", g)
	}
}

// TestGateParaxial pins the shared first-order gate and the relative-tolerance
// arithmetic the cascade ranks on.
func TestGateParaxial(t *testing.T) {
	c := &seedContext{eflTargets: map[string]float64{"wide": 35}, eflTol: 0.05}
	inside := types.ParaxialResult{FocalLength: 35.5, TotalTrack: 50}
	if g := c.gateParaxial("wide", inside, true); g.failed() || g.Violation != 0 {
		t.Fatalf("inside tolerance: %+v", g)
	}
	outside := types.ParaxialResult{FocalLength: 40, TotalTrack: 50}
	g := c.gateParaxial("wide", outside, true)
	if g.Reason != "efl:wide" {
		t.Fatalf("reason = %q, want efl:wide", g.Reason)
	}
	want := 5.0/(0.05*35) - 1
	if math.Abs(g.Violation-want) > 1e-9 {
		t.Fatalf("violation = %v, want %v", g.Violation, want)
	}
	// A virtual pupil makes the EPD part of the model, so the gate is skipped.
	if g := c.gateParaxial("wide", types.ParaxialResult{FocalLength: 35, EntrancePupilDiameter: 1}, true); g.failed() {
		t.Fatalf("EPD gate ran with a virtual pupil: %+v", g)
	}
}

// TestSolvedCamApply pins the wiring contract: the device's airspaces land on
// the config's own surfaces, and an unknown config is a no-op.
func TestSolvedCamApply(t *testing.T) {
	sc := &solvedCam{
		cam:   map[string][]int{"wide": {3, 5}},
		thick: map[string][]float64{"wide": {1.5, 2.5}},
	}
	surfaces := make([]types.Surface, 7)
	for i := range surfaces {
		surfaces[i] = types.Surface{ID: i + 1, Thickness: 9}
	}
	sc.apply("wide", surfaces)
	if surfaces[3].Thickness != 1.5 || surfaces[5].Thickness != 2.5 {
		t.Fatalf("apply wrote %v / %v, want 1.5 / 2.5", surfaces[3].Thickness, surfaces[5].Thickness)
	}
	if surfaces[0].Thickness != 9 {
		t.Fatalf("apply touched a surface that is not a cam airspace")
	}
	sc.apply("tele", surfaces)
	if surfaces[3].Thickness != 1.5 {
		t.Fatalf("apply for an unknown config changed the surfaces")
	}
}
