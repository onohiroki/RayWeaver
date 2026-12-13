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

// runSeedGlassRankWithStderr runs `seed glass rank` with the seed JSONL routing
// enabled (as runSeedCommand does) and returns the captured stderr plus the
// parsed document. The text format is expected to bypass the JSONL writer.
func runSeedGlassRankWithStderr(t *testing.T, input string, args ...string) (string, types.Output) {
	t.Helper()
	prev := stderrJSONL
	stderrJSONL = true
	t.Cleanup(func() { stderrJSONL = prev })

	var stderr string
	argv := append([]string{"rayweave", "seed", "glass", "rank"}, args...)
	stdout := runSeedDocumentForTest(t, argv, func() {
		stderr = captureStderr(t, func() {
			runSeedGlassRank([]byte(input), args)
		})
	})
	var parsed types.Output
	if err := yaml.Unmarshal(stdout, &parsed); err != nil {
		t.Fatalf("output yaml.Unmarshal: %v\n%s", err, stdout)
	}
	return stderr, parsed
}

// TestSeedGlassRankVerboseText pins --verbose-format text: a compact table per
// slot with the current glass, the bindings and every candidate's recomputed
// distance. The seed command routes stderr through JSONL, so the text must not
// look like a JSONL event; the diagnostics stay in the JSONL/log record.
func TestSeedGlassRankVerboseText(t *testing.T) {
	stderr, out := runSeedGlassRankWithStderr(t, seedGlassTestYAML,
		"--count", "2", "--verbose", "--verbose-format", "text")

	if strings.Contains(stderr, `"event"`) || strings.Contains(stderr, `"level"`) {
		t.Fatalf("text verbose format emitted JSONL:\n%s", stderr)
	}
	for _, want := range []string{
		"glass rank: 1 slot",
		"metric ndvd",
		"count 2",
		"include_model false",
		"slot  surface  bindings",
		"model",
		"distance",
		"wide/1",
	} {
		if !strings.Contains(stderr, want) {
			t.Errorf("verbose text missing %q:\n%s", want, stderr)
		}
	}
	for _, dropped := range []string{"power", "h_chief", "axial"} {
		if strings.Contains(stderr, dropped) {
			t.Errorf("verbose text should not carry diagnostics (%q):\n%s", dropped, stderr)
		}
	}
	for _, g := range out.Optimization.Seed.Glass.Candidates[0].Glasses {
		if !strings.Contains(stderr, g) {
			t.Errorf("verbose text missing candidate %q:\n%s", g, stderr)
		}
	}
}

// TestSeedGlassRankVerboseJSONL keeps the default format structured: one event
// per slot with named fields instead of a formatted msg string.
func TestSeedGlassRankVerboseJSONL(t *testing.T) {
	stderr, _ := runSeedGlassRankWithStderr(t, seedGlassTestYAML, "--count", "2", "--verbose")

	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	if len(lines) != 1 {
		t.Fatalf("stderr = %d lines, want 1 JSONL event:\n%s", len(lines), stderr)
	}
	var ev struct {
		Event   string   `json:"event"`
		Cmd     string   `json:"cmd"`
		Level   string   `json:"level"`
		Slot    string   `json:"slot"`
		Surface int      `json:"surface"`
		Metric  string   `json:"metric"`
		ND      float64  `json:"nd"`
		Top     []string `json:"top"`
		Msg     string   `json:"msg"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &ev); err != nil {
		t.Fatalf("stderr is not JSONL: %v\n%s", err, lines[0])
	}
	if ev.Event != "glass_rank" || ev.Slot != "s1" || ev.Surface != 1 || ev.Metric != "ndvd" {
		t.Errorf("event = %+v, want glass_rank/s1/1/ndvd", ev)
	}
	if ev.Level != "info" || ev.ND <= 0 || len(ev.Top) != 2 {
		t.Errorf("event = %+v, want info with nd and both candidates", ev)
	}
	if ev.Msg != "" {
		t.Errorf("event still carries a formatted msg: %q", ev.Msg)
	}
}

// TestSeedGlassRankTextLogIsJSONL checks the split agreed for display and
// logging: stderr is the readable table, while --log always records the
// structured JSONL event.
func TestSeedGlassRankTextLogIsJSONL(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rank.jsonl")
	stderr, out := runSeedGlassRankWithStderr(t, seedGlassTestYAML,
		"--count", "2", "--verbose", "--verbose-format", "text", "--log", path)

	if strings.Contains(stderr, `"event"`) {
		t.Fatalf("stderr mixed a JSONL event into the text table:\n%s", stderr)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != len(out.Optimization.Seed.Glass.Candidates) {
		t.Fatalf("log = %d events, want %d:\n%s", len(lines), len(out.Optimization.Seed.Glass.Candidates), data)
	}
	for _, line := range lines {
		var ev struct {
			Event string `json:"event"`
			Slot  string `json:"slot"`
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("log is not JSONL: %v\n%s", err, line)
		}
		if ev.Event != "glass_rank" || ev.Slot == "" {
			t.Errorf("log event = %+v, want glass_rank with a slot", ev)
		}
	}
}

// runSeedGlassSweepWithStderr runs `seed glass sweep` with the seed JSONL
// routing enabled and returns stderr plus stdout.
func runSeedGlassSweepWithStderr(t *testing.T, input string, args ...string) (string, []byte) {
	t.Helper()
	prev := stderrJSONL
	stderrJSONL = true
	t.Cleanup(func() { stderrJSONL = prev })

	var stderr string
	argv := append([]string{"rayweave", "seed", "glass", "sweep"}, args...)
	stdout := runSeedDocumentForTest(t, argv, func() {
		stderr = captureStderr(t, func() {
			runSeedGlassSweep([]byte(input), args)
		})
	})
	return stderr, stdout
}

// TestSeedGlassSweepVerboseText pins the compact text format: one line per
// chunk and a final table with each combination on two lines.
func TestSeedGlassSweepVerboseText(t *testing.T) {
	_, ranked := runSeedGlassRankWithStderr(t, seedGlassTestYAML, "--count", "2")
	body, err := yaml.Marshal(ranked.Input)
	if err != nil {
		t.Fatal(err)
	}
	stderr, _ := runSeedGlassSweepWithStderr(t, string(body),
		"--draws", "2", "--keep", "2", "--verbose", "--verbose-format", "text")

	if strings.Contains(stderr, `"event"`) {
		t.Fatalf("text sweep emitted JSONL on stderr:\n%s", stderr)
	}
	for _, want := range []string{"chunk 1", "Seed glass sweep", "s1"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("sweep text missing %q:\n%s", want, stderr)
		}
	}
}

// TestSeedGlassSweepVerboseJSONL keeps the default structured: the final event
// carries the candidate records, not a formatted msg.
func TestSeedGlassSweepVerboseJSONL(t *testing.T) {
	_, ranked := runSeedGlassRankWithStderr(t, seedGlassTestYAML, "--count", "2")
	body, err := yaml.Marshal(ranked.Input)
	if err != nil {
		t.Fatal(err)
	}
	stderr, _ := runSeedGlassSweepWithStderr(t, string(body),
		"--draws", "2", "--keep", "2", "--verbose")

	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	if len(lines) < 2 {
		t.Fatalf("stderr = %d lines, want start/chunk/result events:\n%s", len(lines), stderr)
	}
	var ev struct {
		Event      string `json:"event"`
		BestIndex  int    `json:"best_index"`
		Candidates []struct {
			Index   int               `json:"index"`
			Glasses map[string]string `json:"glasses"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &ev); err != nil {
		t.Fatalf("last line is not JSONL: %v\n%s", err, lines[len(lines)-1])
	}
	if ev.Event != "glass_sweep_result" || len(ev.Candidates) == 0 {
		t.Errorf("result event = %+v, want glass_sweep_result with candidates", ev)
	}
	if len(ev.Candidates) > 0 && len(ev.Candidates[0].Glasses) == 0 {
		t.Errorf("candidate carries no glasses: %+v", ev.Candidates[0])
	}
}

// TestSeedGlassSweepTextLogIsJSONL keeps the log structured even when stderr
// is the text table.
func TestSeedGlassSweepTextLogIsJSONL(t *testing.T) {
	_, ranked := runSeedGlassRankWithStderr(t, seedGlassTestYAML, "--count", "2")
	body, err := yaml.Marshal(ranked.Input)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "sweep.jsonl")
	stderr, _ := runSeedGlassSweepWithStderr(t, string(body),
		"--draws", "2", "--keep", "2", "--verbose", "--verbose-format", "text", "--log", path)
	if strings.Contains(stderr, `"event"`) {
		t.Fatalf("stderr mixed JSONL into the text output:\n%s", stderr)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	var ev struct {
		Event string `json:"event"`
	}
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &ev); err != nil {
		t.Fatalf("log is not JSONL: %v\n%s", err, lines[len(lines)-1])
	}
	if ev.Event != "glass_sweep_result" {
		t.Errorf("log last event = %q, want glass_sweep_result", ev.Event)
	}
}
