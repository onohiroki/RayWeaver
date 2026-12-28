package main

import (
	"bytes"
	"flag"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/onohiroki/rayweaver/internal/clispec"
	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/types"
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
  pupil:
    mode: aperture_stop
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
optimization:
  shared_variables:
    - name: s1_curvature
      min: 0.008
      max: 0.022
      active: true
      bindings:
        - {config: wide, id: 1, param: curvature}
    - name: s2_curvature
      min: -0.012
      max: -0.003
      active: true
      bindings:
        - {config: wide, id: 2, param: curvature}
`

// runSeedDocumentForTest runs a seed sub-command with stdout and stderr
// redirected into pipes that are drained while it runs, and returns stdout.
//
// The reading has to start before the command runs: a seed document is
// routinely larger than the 64 KiB pipe buffer, and a read that begins only
// after the command returns deadlocks the write once that buffer fills (the
// parity test writes ~67 KiB and hung for the full test timeout). stderr is
// drained for the same reason and kept for the test log, so a failure still
// shows the warnings the command printed instead of dropping them.
func runSeedDocumentForTest(t *testing.T, args []string, run func()) []byte {
	t.Helper()
	oldArgs, oldStdout, oldStderr := os.Args, os.Stdout, os.Stderr
	rOut, wOut, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	rErr, wErr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	copied := make(chan error, 2)
	go func() { _, err := io.Copy(&out, rOut); copied <- err }()
	go func() { _, err := io.Copy(&errOut, rErr); copied <- err }()

	os.Stdout = wOut
	os.Stderr = wErr
	os.Args = args
	func() {
		defer func() {
			os.Args = oldArgs
			os.Stdout = oldStdout
			os.Stderr = oldStderr
		}()
		run()
		wOut.Close()
		wErr.Close()
	}()
	for i := 0; i < 2; i++ {
		if err := <-copied; err != nil {
			t.Fatal(err)
		}
	}
	rOut.Close()
	rErr.Close()
	// The captured stderr is logged only when the test fails, so a verbose run
	// stays readable while a failure still carries the command's own warnings.
	t.Cleanup(func() {
		if t.Failed() && errOut.Len() > 0 {
			t.Logf("stderr:\n%s", errOut.String())
		}
	})
	return out.Bytes()
}

// runSeedForTest runs the command with the given extra flags and returns the
// parsed pipeline output.
func runSeedForTest(t *testing.T, input string, extra ...string) types.Output {
	t.Helper()
	out := runSeedDocumentForTest(t, append([]string{"rayweave", "seed", "run"}, extra...), func() {
		runSeed([]byte(input), extra)
	})
	var parsed types.Output
	if err := yaml.Unmarshal(out, &parsed); err != nil {
		t.Fatalf("output yaml.Unmarshal: %v", err)
	}
	return parsed
}

func TestSeedEndToEnd(t *testing.T) {
	out := runSeedForTest(t, seedSmokeYAML, "--draws", "32", "--keep", "4", "--grid-rays", "8")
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
	if res.Params.Sampler != "sobol" || res.Params.Scramble != 1 {
		t.Fatalf("params mode/scramble = %q/%d, want sobol/1", res.Params.Sampler, res.Params.Scramble)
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
	if len(out.Configs) != 1 || len(out.Configs[0].Surfaces) != 3 {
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
  pupil: {mode: entrance_pupil_position, axial_position: -20}
  aperture: {entrance_pupil_diameter: 8}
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
    - {name: ep, target: {type: entrance_pupil, param: axial_position}, min: -30, max: -10, active: true}
`

// TestSeedMaterializesTheSampledStop pins the opt-in handover of a virtual
// pupil: the sampled plane is what the seed scored, and when materialization is
// requested the document it writes carries a real stop that delivers the same
// beam — the pupil model is gone, so the next stage cannot describe a second
// aperture.
func TestSeedMaterializesTheSampledStop(t *testing.T) {
	out := runSeedForTest(t, seedPupilSmokeYAML, "--draws", "16", "--keep", "2", "--grid-rays", "8", "--stop-materialize", "true")
	res := out.SeedResult
	if res == nil || len(res.Candidates) == 0 {
		t.Fatal("no kept candidate")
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
	if out.Chief == nil {
		t.Fatal("output lost the chief block")
	}
	if out.Chief.Pupil == nil || out.Chief.Pupil.Mode != types.PupilModeApertureStop {
		t.Fatalf("saved seed did not declare its physical stop: %+v", out.Chief.Pupil)
	}
	if out.Chief.Pupil.StopSurface <= 0 {
		t.Fatal("saved seed has no physical stop")
	}
	if res.Candidates[0].StopSurface != out.Chief.Pupil.StopSurface {
		t.Fatalf("reported stop %d, written stop %d", res.Candidates[0].StopSurface, out.Chief.Pupil.StopSurface)
	}
	// The stop is a real surface in an air gap (this pupil images in front of
	// the lens, so it becomes the first surface).
	surfaces := out.Configs[0].Surfaces
	at := -1
	for i := range surfaces {
		if surfaces[i].ID == out.Chief.Pupil.StopSurface {
			at = i
		}
	}
	if at < 0 {
		t.Fatalf("stop surface %d is not in the prescription", out.Chief.Pupil.StopSurface)
	}
	if !surfaces[at].Material.IsAir() {
		t.Fatalf("stop surface %d is not in air: %+v", out.Chief.Pupil.StopSurface, surfaces[at].Material)
	}
	// The family key carries the stop's gap: a front stop marks the pattern's
	// start.
	pattern := res.Candidates[0].PowerPattern
	if !strings.ContainsRune(pattern, 'S') {
		t.Fatalf("power pattern %q does not mark the stop", pattern)
	}
}

func TestSeedDeterministicAcrossWorkers(t *testing.T) {
	a := runSeedForTest(t, seedSmokeYAML, "--draws", "48", "--keep", "5", "--workers", "1")
	b := runSeedForTest(t, seedSmokeYAML, "--draws", "48", "--keep", "5", "--workers", "5")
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
	out := runSeedForTest(t, seedSmokeYAML, "--draws", "24", "--keep", "3", "--sampler", "uniform")
	if out.SeedResult == nil || out.SeedResult.Params.Sampler != "uniform" {
		t.Fatalf("uniform mode did not run: %+v", out.SeedResult)
	}
	if out.SeedResult.Feasible != 24 {
		t.Fatalf("feasible = %d, want 24", out.SeedResult.Feasible)
	}
}

func TestSeedFanMode(t *testing.T) {
	out := runSeedForTest(t, seedSmokeYAML, "--draws", "24", "--keep", "3",
		"--score", "fan", "--grid-rays", "8")
	res := out.SeedResult
	if res == nil {
		t.Fatal("no seed_result section")
	}
	if res.Params.ScoreMode != "fan" {
		t.Fatalf("rays = %q, want fan", res.Params.ScoreMode)
	}
	if res.Feasible != 24 {
		t.Fatalf("feasible = %d, want 24 (the smoke document has no first-order target)", res.Feasible)
	}
	if len(res.Candidates) != 3 {
		t.Fatalf("kept %d candidates, want 3", len(res.Candidates))
	}
}

func TestSeedFanDeterministicAcrossWorkers(t *testing.T) {
	a := runSeedForTest(t, seedSmokeYAML, "--draws", "16", "--keep", "3",
		"--score", "fan", "--grid-rays", "8", "--workers", "1")
	b := runSeedForTest(t, seedSmokeYAML, "--draws", "16", "--keep", "3",
		"--score", "fan", "--grid-rays", "8", "--workers", "4")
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
		"--score", "fan",
		"--back-focus", "20",
		"--back-focus-tolerance", "0.1",
		"--paraxial-repair", "true",
		"--repair-gap", "5",
		"--repair-iterations", "4",
	}); err != nil {
		t.Fatal(err)
	}
	sc := resolveSeedConfig(&input, o)
	if sc.Score.Mode != "fan" {
		t.Fatalf("rays = %q, want fan", sc.Score.Mode)
	}
	if sc.Gates.BackFocus == nil || sc.Gates.BackFocus.Target != 20 || sc.Gates.BackFocus.Tolerance != 0.1 {
		t.Fatalf("back focus = %+v, want target 20 tolerance 0.1", sc.Gates.BackFocus)
	}
	if sc.Repair.Paraxial == nil || !sc.Repair.Paraxial.Enabled ||
		sc.Repair.Paraxial.GapSurface != 5 || sc.Repair.Paraxial.Iterations != 4 {
		t.Fatalf("paraxial repair = %+v, want enabled gap 5 iterations 4", sc.Repair.Paraxial)
	}
	if err := validateSeedConfig(sc); err != nil {
		t.Fatalf("validate: %v", err)
	}
}

func TestSeedValidateRejectsUnknownScore(t *testing.T) {
	input := types.Input{Optimization: &types.OptimizationConfig{}}
	o := clispec.Bind(clispec.Seed, flag.NewFlagSet("seed", flag.ContinueOnError))
	if err := o.Parse([]string{"--score", "bad"}); err != nil {
		t.Fatal(err)
	}
	sc := resolveSeedConfig(&input, o)
	if err := validateSeedConfig(sc); err == nil {
		t.Fatal("unknown --score was accepted")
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
	if sc.Gates.BackFocus == nil || sc.Gates.BackFocus.Kind != "min" || sc.Gates.BackFocus.Target != 20 {
		t.Fatalf("back focus = %+v, want kind min target 20", sc.Gates.BackFocus)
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
	if sc.Sampler != "sobol" || sc.Box != "bounds" || sc.Draws != 1000 || sc.Keep != 10 {
		t.Fatalf("unexpected defaults: %+v", sc)
	}
	if sc.Scramble == nil || *sc.Scramble != 1 {
		t.Fatalf("scramble default = %v, want 1", sc.Scramble)
	}
	if sc.Cluster == nil || sc.Cluster.Enabled == nil || !*sc.Cluster.Enabled {
		t.Fatal("clustering is not enabled by default")
	}
	if sc.Cluster.AllowSingle == nil || !*sc.Cluster.AllowSingle {
		t.Fatal("allow_single_cluster is not enabled by default")
	}
	if sc.Cluster.Whitening == nil || !*sc.Cluster.Whitening {
		t.Fatal("whitening is not enabled by default")
	}
}

func TestSeedResolveCLIWins(t *testing.T) {
	input := types.Input{Optimization: &types.OptimizationConfig{Seed: &types.SeedConfig{
		Draws: 7, Keep: 2, Sampler: "uniform",
	}}}
	o := clispec.Bind(clispec.Seed, flag.NewFlagSet("seed", flag.ContinueOnError))
	if err := o.Parse([]string{"--draws", "99", "--cluster", "false", "--scramble", "0"}); err != nil {
		t.Fatal(err)
	}
	sc := resolveSeedConfig(&input, o)
	if sc.Draws != 99 || sc.Sampler != "uniform" || sc.Keep != 2 {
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

// TestSeedOutermostField pins which field defines the widest angle: image
// height first, then finite-conjugate height, then angle.
func TestSeedOutermostField(t *testing.T) {
	cases := []struct {
		name   string
		fields []types.FieldDef
		want   int
	}{
		{"image height", []types.FieldDef{{ImageHeight: 15}, {ImageHeight: 21.633}}, 1},
		{"negative image height", []types.FieldDef{{ImageHeight: 15}, {ImageHeight: -22}}, 1},
		{"angle", []types.FieldDef{{Angle: 0}, {Angle: 4}, {Angle: -2}}, 1},
		{"finite height", []types.FieldDef{{Height: 2}, {Height: -3}}, 1},
		{"axis only", []types.FieldDef{{Angle: 0}, {}}, -1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := seedOutermostField(tc.fields); got != tc.want {
				t.Fatalf("outermost = %d, want %d", got, tc.want)
			}
		})
	}
}

// TestGateOutermostChief pins the rejection of a chief ray that misses the
// image plane and of an image that forms on the wrong side of the axis.
func TestGateOutermostChief(t *testing.T) {
	c := &seedContext{}
	field := types.FieldDef{ImageHeight: 21.633}
	if g := c.gateOutermostChief("main", 2, field, types.Vec3{Y: 21.6}, true, true); g.failed() {
		t.Fatalf("a formed field was rejected: %+v", g)
	}
	g := c.gateOutermostChief("main", 2, field, types.Vec3{Y: -21.6}, true, true)
	if g.Reason != "height_flip:main/2" || g.Violation <= 1 {
		t.Fatalf("reversed field = %+v, want a height_flip above the boundary", g)
	}
	if g := c.gateOutermostChief("main", 2, field, types.Vec3{Y: 21.6}, false, true); g.Reason != "chief:main/2" {
		t.Fatalf("missed chief = %+v, want chief:main/2", g)
	}
	if g := c.gateOutermostChief("main", 2, field, types.Vec3{Y: 21.6}, true, false); g.Reason != "chief:main/2" {
		t.Fatalf("unresolved field = %+v, want chief:main/2", g)
	}
	// A negative declared height is not a reversal when it lands negative,
	// and a field aimed along -y is not one when it lands there.
	if g := c.gateOutermostChief("main", 2, types.FieldDef{ImageHeight: -21.633}, types.Vec3{Y: -21.6}, true, true); g.failed() {
		t.Fatalf("negative declared height was called a flip: %+v", g)
	}
	if g := c.gateOutermostChief("main", 2, types.FieldDef{ImageHeight: 21.633, Direction: []float64{0, -1}}, types.Vec3{Y: -21.6}, true, true); g.failed() {
		t.Fatalf("field aimed at -y was called a flip: %+v", g)
	}
	// An angle field has no image-height sign; only its chief reach is judged.
	if g := c.gateOutermostChief("main", 1, types.FieldDef{Angle: 4}, types.Vec3{Y: -5}, true, true); g.failed() {
		t.Fatalf("angle field was judged on image-height sign: %+v", g)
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

// TestSolvedCamApplyByID pins the portable half of that contract: a solution
// that carries the surface IDs lands on the airspaces it was solved for even
// when the rebuilt geometry puts them at different array positions. The index
// form would write those thicknesses onto whatever now sits at those positions
// — the device solves the cam on the stop-materialized layout, while the CPU
// pass 2 and the save rebuild it, and the stop's insertion point is part of that
// rebuild.
func TestSolvedCamApplyByID(t *testing.T) {
	sc := &solvedCam{
		cam:   map[string][]int{"tele": {4, 5}},
		ids:   map[string][]int{"tele": {12, 14}},
		thick: map[string][]float64{"tele": {1.5, 2.5}},
	}
	surfaces := make([]types.Surface, 9)
	for i := range surfaces {
		surfaces[i] = types.Surface{ID: i + 10, Thickness: 9}
	}
	sc.apply("tele", surfaces)
	if surfaces[2].Thickness != 1.5 || surfaces[4].Thickness != 2.5 {
		t.Fatalf("apply by id wrote %v / %v onto surfaces 12 and 14, want 1.5 / 2.5",
			surfaces[2].Thickness, surfaces[4].Thickness)
	}
	if surfaces[5].Thickness != 9 || surfaces[0].Thickness != 9 {
		t.Fatalf("apply by id touched a surface that is not a cam airspace")
	}
}

// TestSeedZoomHandover is the end-to-end contract of the save path on a zoom:
// the saved document carries the long position's cam airspaces as its own
// variables, the wide gap only for the wide end, a physical stop, and no cam to
// re-solve.
func TestSeedZoomHandover(t *testing.T) {
	data, err := os.ReadFile("testdata/seed_zoom_smoke.yaml")
	if err != nil {
		t.Fatal(err)
	}
	out := runSeedForTest(t, string(data))
	if out.SeedResult == nil || out.SeedResult.Kept == 0 {
		t.Fatalf("no seed kept: %+v", out.SeedResult)
	}
	if out.Cam != nil {
		t.Fatal("the saved seed still carries cam:")
	}
	if out.Optimization == nil || out.Optimization.CamSolve {
		t.Fatal("the saved seed still has optimization.cam_solve")
	}
	if out.Chief == nil || out.Chief.Pupil == nil || out.Chief.Pupil.Mode != types.PupilModeApertureStop || out.Chief.Pupil.StopSurface <= 0 {
		t.Fatalf("the saved seed has no physical stop: %+v", out.Chief)
	}
	local := func(cfg string, surface int) *types.LocalVariableDef {
		for i := range out.Optimization.LocalVariables {
			lv := &out.Optimization.LocalVariables[i]
			if lv.Config == cfg && lv.Target.Type == "surface" && lv.Target.ID == surface && lv.Target.Param == "thickness" {
				return lv
			}
		}
		return nil
	}
	tele := local("tele", 2)
	if tele == nil || tele.Min != 0.2 {
		t.Fatalf("the long position's airspace is not a variable: %+v", tele)
	}
	if bfd := local("tele", 4); bfd == nil {
		t.Fatal("the long position's back-focus airspace is not a variable")
	}
	if wide := local("wide", 2); wide == nil {
		t.Fatal("the wide airspace was not split into its own variable")
	}
	// The cam's answer is the saved surface thickness.
	teleThickness := 0.0
	for _, s := range out.Configs[1].Surfaces {
		if s.ID == 2 {
			teleThickness = s.Thickness
		}
	}
	if teleThickness < tele.Min || teleThickness > tele.Max {
		t.Fatalf("tele gap %v is outside its variable box %v..%v", teleThickness, tele.Min, tele.Max)
	}
}

// TestSeedEdgeGateDisablesFromYAML pins the manual's "0 = no gate" for the
// glass-edge floor: the group's presence carries the explicit 0, while an
// absent group keeps the 0.1 mm default (seedFloat alone would read 0 as unset
// and silently restore the floor).
func TestSeedEdgeGateDisablesFromYAML(t *testing.T) {
	bind := func() *clispec.Options {
		o := clispec.Bind(clispec.Seed, flag.NewFlagSet("seed", flag.ContinueOnError))
		if err := o.Parse(nil); err != nil {
			t.Fatal(err)
		}
		return o
	}

	off := types.Input{Optimization: &types.OptimizationConfig{Seed: &types.SeedConfig{
		Gates: &types.SeedGatesConfig{Edge: &types.SeedMinGate{Min: 0}},
	}}}
	if sc := resolveSeedConfig(&off, bind()); sc.Gates.Edge == nil || sc.Gates.Edge.Min != 0 {
		t.Fatalf("gates.edge.min: 0 resolved to %+v, want 0 (no gate)", sc.Gates.Edge)
	}

	absent := types.Input{Optimization: &types.OptimizationConfig{Seed: &types.SeedConfig{}}}
	if sc := resolveSeedConfig(&absent, bind()); sc.Gates.Edge == nil || sc.Gates.Edge.Min != 0.1 {
		t.Fatalf("absent gates.edge resolved to %+v, want the 0.1 default", sc.Gates.Edge)
	}
}

// seedDocWithSettings inserts keys under optimization.seed of the smoke
// document, which carries none.
func seedDocWithSettings(settings string) string {
	return strings.Replace(seedSmokeYAML, "\noptimization:\n", "\noptimization:\n  seed:\n"+settings, 1)
}

// TestSeedOutputSettingsFromDocument pins optimization.seed.output: save, log
// and the two profiles are document settings, and a flag that was given wins
// over them.
func TestSeedOutputSettingsFromDocument(t *testing.T) {
	dir := t.TempDir()
	save := filepath.Join(dir, "seed")
	log := filepath.Join(dir, "run.jsonl")
	cpu := filepath.Join(dir, "cpu.pprof")
	mem := filepath.Join(dir, "mem.pprof")
	doc := seedDocWithSettings("    output:\n" +
		"      save: " + save + "\n" +
		"      log: " + log + "\n" +
		"      cpuprofile: " + cpu + "\n" +
		"      memprofile: " + mem + "\n")

	out := runSeedForTest(t, doc, "--draws", "16", "--keep", "2", "--device", "cpu")
	if out.SeedResult == nil || len(out.SeedResult.Candidates) == 0 {
		t.Fatal("the run kept no candidates")
	}
	for _, path := range []string{save + "0.yaml", log, cpu, mem} {
		if fi, err := os.Stat(path); err != nil || fi.Size() == 0 {
			t.Fatalf("%s was not written from the document (err %v)", path, err)
		}
	}

	// A flag beats the document: --save names the prefix, the document's file
	// set stays untouched.
	cli := filepath.Join(dir, "cli")
	runSeedForTest(t, doc, "--draws", "16", "--keep", "2", "--device", "cpu", "--save", cli)
	if _, err := os.Stat(cli + "0.yaml"); err != nil {
		t.Fatalf("--save did not win over the document: %v", err)
	}
}
