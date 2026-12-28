package main

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/onohiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

// camPruneDocYAML is the cam fixture with its first airspace split by a
// zero-power plane: four cam airspaces, of which 2 and 99 are exactly
// redundant, so one of them can be fixed without losing a condition.
func camPruneDocYAML() string {
	doc := camDocYAML()
	old := "      - {id: 2, type: sphere, radius: -100.0, thickness: 12.0, material: AIR, diameter: 40.0}\n"
	repl := "      - {id: 2, type: sphere, radius: -100.0, thickness: 6.0, material: AIR, diameter: 40.0}\n" +
		"      - {id: 99, type: sphere, radius: 0.0, thickness: 6.0, material: AIR, diameter: 40.0}\n"
	out := strings.ReplaceAll(doc, old, repl)
	out = strings.Replace(out, "surfaces: [2, 4, 6]", "surfaces: [2, 99, 4, 6]", 1)
	if out == doc || !strings.Contains(out, "id: 99") {
		panic("cam prune fixture did not change")
	}
	return out
}

// TestCamPruneCLIHelper is the subprocess entry point.
func TestCamPruneCLIHelper(t *testing.T) {
	if os.Getenv("GO_CAM_PRUNE_HELPER") != "1" {
		return
	}
	var args []string
	_ = json.Unmarshal([]byte(os.Getenv("GO_CAM_PRUNE_ARGS")), &args)
	os.Args = append([]string{"rayweave", "cam", "prune"}, args...)
	main()
	os.Exit(0)
}

// runCamPruneCLI runs `rayweave cam prune` with args on stdin and returns
// stdout, stderr and the exit code.
func runCamPruneCLI(t *testing.T, stdin string, args ...string) (string, string, int) {
	t.Helper()
	rawArgs, _ := json.Marshal(args)
	cmd := exec.Command(os.Args[0], "-test.run=^TestCamPruneCLIHelper$")
	cmd.Env = append(os.Environ(), "GO_CAM_PRUNE_HELPER=1", "GO_CAM_PRUNE_ARGS="+string(rawArgs))
	cmd.Stdin = strings.NewReader(stdin)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("cam prune subprocess error: %v", err)
	}
	return out.String(), errBuf.String(), code
}

// parseAnyCamPruneOutput parses a document without requiring cam_result (the
// failed prune writes none).
func parseAnyCamPruneOutput(t *testing.T, out string) *types.Output {
	t.Helper()
	var parsed types.Output
	if err := yaml.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("output does not parse: %v\n%s", err, out)
	}
	if parsed.CamPruneResult == nil {
		t.Fatalf("no cam_prune section in the output:\n%s", out)
	}
	return &parsed
}

// TestCamPruneDropsOneAndWritesBack is the CLI contract: the reduced cam is
// solved, the dropped airspace is one thickness in every position, and both
// cam_prune and cam_result are written.
func TestCamPruneDropsOneAndWritesBack(t *testing.T) {
	out, stderr, code := runCamPruneCLI(t, camPruneDocYAML())
	if code != 0 {
		t.Fatalf("exit code %d, want 0\nstderr:\n%s", code, stderr)
	}
	parsed := parseAnyCamPruneOutput(t, out)
	res := parsed.CamPruneResult
	if !res.Applied {
		t.Fatalf("applied = false: %s\nstderr:\n%s", res.Reason, stderr)
	}
	if len(res.Surfaces) != 3 {
		t.Errorf("cam_prune.surfaces = %v, want three", res.Surfaces)
	}
	if len(res.Dropped) != 1 {
		t.Fatalf("cam_prune.dropped = %+v, want one", res.Dropped)
	}
	if got, want := strings.Join(intStrings(res.Surfaces), ","), strings.Join(intStrings(parsed.Cam.Surfaces), ","); got != want {
		t.Errorf("cam.surfaces = %v, cam_prune.surfaces = %v", parsed.Cam.Surfaces, res.Surfaces)
	}
	if parsed.Cam.ImagePlane != 7 {
		t.Errorf("cam.image_plane = %d, want the resolved 7", parsed.Cam.ImagePlane)
	}
	if parsed.Cam.HoldImagePlane == nil || !*parsed.Cam.HoldImagePlane {
		t.Errorf("cam.hold_image_plane = %v, want true", parsed.Cam.HoldImagePlane)
	}
	if parsed.CamResult == nil || !parsed.CamResult.Converged {
		t.Fatalf("cam_result missing or not converged:\n%s", out)
	}
	dropped := res.Dropped[0]
	for _, cfg := range parsed.Configs {
		v, ok := camSurfaceThickness(cfg.Surfaces, dropped.Surface)
		if !ok {
			t.Errorf("%s: dropped surface %d disappeared", cfg.ID, dropped.Surface)
			continue
		}
		if math.Abs(v-dropped.FixedThickness) > 1e-12 {
			t.Errorf("%s: surface %d = %v, want the fixed %v", cfg.ID, dropped.Surface, v, dropped.FixedThickness)
		}
	}
	if !strings.Contains(stderr, "airspaces") {
		t.Errorf("stderr does not report the reduction:\n%s", stderr)
	}
}

// TestCamPruneFailureLeavesTheDocumentUntouched pins the agreed failure
// behaviour: no cam_result, cam.surfaces and the thicknesses unchanged, a
// minimal applied:false section, the reason on stderr, and exit 0.
func TestCamPruneFailureLeavesTheDocumentUntouched(t *testing.T) {
	out, stderr, code := runCamPruneCLI(t, camDocYAML())
	if code != 0 {
		t.Fatalf("exit code %d, want 0 (an infeasible prune is a warning)\nstderr:\n%s", code, stderr)
	}
	parsed := parseAnyCamPruneOutput(t, out)
	res := parsed.CamPruneResult
	if res.Applied {
		t.Fatalf("applied = true although three airspaces cannot lose one")
	}
	if res.Reason == "" {
		t.Errorf("no reason in the failed cam_prune section")
	}
	if got := strings.Join(intStrings(res.Surfaces), ","); got != "2,4,6" {
		t.Errorf("cam_prune.surfaces = %v, want the input 2,4,6", res.Surfaces)
	}
	if got := strings.Join(intStrings(parsed.Cam.Surfaces), ","); got != "2,4,6" {
		t.Errorf("cam.surfaces = %v, want the input 2,4,6", parsed.Cam.Surfaces)
	}
	if parsed.CamResult != nil {
		t.Errorf("cam_result was written by a failed prune")
	}
	if parsed.Cam.ImagePlane != 0 || parsed.Cam.ImagePlaneZ != 0 || parsed.Cam.HoldImagePlane != nil {
		t.Errorf("the failed prune injected cam settings: %+v", parsed.Cam)
	}
	if !strings.Contains(stderr, "no candidate") {
		t.Errorf("stderr does not explain the failure:\n%s", stderr)
	}
}

// TestCamPruneFreezeAndKeep checks that the forced membership reaches the
// engine through the CLI.
func TestCamPruneFreezeAndKeep(t *testing.T) {
	out, stderr, code := runCamPruneCLI(t, camPruneDocYAML(), "--freeze", "99")
	if code != 0 {
		t.Fatalf("freeze: exit %d\n%s", code, stderr)
	}
	res := parseAnyCamPruneOutput(t, out).CamPruneResult
	if !res.Applied || len(res.Dropped) != 1 || res.Dropped[0].Surface != 99 {
		t.Errorf("--freeze 99 produced %+v", res)
	}

	out, stderr, code = runCamPruneCLI(t, camPruneDocYAML(), "--keep", "4")
	if code != 0 {
		t.Fatalf("keep: exit %d\n%s", code, stderr)
	}
	res = parseAnyCamPruneOutput(t, out).CamPruneResult
	found := false
	for _, id := range res.Surfaces {
		if id == 4 {
			found = true
		}
	}
	if !found {
		t.Errorf("--keep 4 produced %v", res.Surfaces)
	}
}

// TestCamPruneMinCountAndVerbose checks the alternate mode and that --verbose
// adds the rank analysis and the candidate table on stderr only.
func TestCamPruneMinCountAndVerbose(t *testing.T) {
	out, stderr, code := runCamPruneCLI(t, camPruneDocYAML(), "--min-count", "--verbose")
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, stderr)
	}
	res := parseAnyCamPruneOutput(t, out).CamPruneResult
	if !res.Applied || len(res.Surfaces) != 3 {
		t.Errorf("--min-count produced %+v", res)
	}
	for _, want := range []string{"rank", "candidate(s)", "keep ["} {
		if !strings.Contains(stderr, want) {
			t.Errorf("verbose stderr lacks %q:\n%s", want, stderr)
		}
	}
}

// TestCamPruneTravelLimit: a limit no candidate can meet is an unapplied
// report, not an error.
func TestCamPruneTravelLimit(t *testing.T) {
	out, stderr, code := runCamPruneCLI(t, camPruneDocYAML(), "--max-travel", "0.001")
	if code != 0 {
		t.Fatalf("exit %d, want 0\n%s", code, stderr)
	}
	res := parseAnyCamPruneOutput(t, out).CamPruneResult
	if res.Applied {
		t.Errorf("applied under a 0.001 mm travel limit")
	}
	if !strings.Contains(stderr, "travel limit") {
		t.Errorf("stderr does not mention the travel limit:\n%s", stderr)
	}
}

// TestCamPruneRejectsBadFlags covers the malformed command lines.
func TestCamPruneRejectsBadFlags(t *testing.T) {
	cases := []struct {
		name  string
		args  []string
		wants string
	}{
		{name: "two modes", args: []string{"--count", "3", "--min-count"}, wants: "mutually exclusive"},
		{name: "zero count", args: []string{"--count", "0"}, wants: "--count must be positive"},
		{name: "count not smaller", args: []string{"--count", "4"}, wants: "must be smaller"},
		{name: "bad fix", args: []string{"--fix", "bogus"}, wants: "--fix must be"},
		{name: "zero travel", args: []string{"--max-travel", "0"}, wants: "--max-travel must be positive"},
		{name: "keep and freeze", args: []string{"--keep", "2", "--freeze", "2"}, wants: "both kept and frozen"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, stderr, code := runCamPruneCLI(t, camPruneDocYAML(), tc.args...)
			if code != 1 {
				t.Fatalf("exit code %d, want 1\nstderr:\n%s", code, stderr)
			}
			if !strings.Contains(stderr, tc.wants) {
				t.Errorf("stderr does not mention %q:\n%s", tc.wants, stderr)
			}
		})
	}
}

// intStrings renders ints for a comparison message.
func intStrings(v []int) []string {
	out := make([]string, len(v))
	for i, n := range v {
		out[i] = strconv.Itoa(n)
	}
	return out
}
