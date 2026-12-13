package main

import (
	"encoding/json"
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

// TestSeedGlassRankVerboseText pins --verbose-format text: a readable block per
// slot with the current glass, the diagnostics, the bindings and every
// candidate with its recomputed distance. The seed command routes stderr
// through JSONL, so the text must not look like a JSONL event.
func TestSeedGlassRankVerboseText(t *testing.T) {
	stderr, out := runSeedGlassRankWithStderr(t, seedGlassTestYAML,
		"--count", "2", "--verbose", "--verbose-format", "text")

	if strings.Contains(stderr, `"level"`) {
		t.Fatalf("text verbose format emitted JSONL:\n%s", stderr)
	}
	for _, want := range []string{
		"glass rank: 1 slot",
		"metric ndvd",
		"count 2",
		"include_current false",
		"surface 1 (wide)",
		"current nd",
		"power",
		"bindings wide/1",
		"glasses:",
		"distance",
	} {
		if !strings.Contains(stderr, want) {
			t.Errorf("verbose text missing %q:\n%s", want, stderr)
		}
	}
	for _, g := range out.Optimization.Seed.Glass.Candidates[0].Glasses {
		if !strings.Contains(stderr, g) {
			t.Errorf("verbose text missing candidate %q:\n%s", g, stderr)
		}
	}
}

// TestSeedGlassRankVerboseJSONL keeps the default format compatible: one JSONL
// event per slot on stderr.
func TestSeedGlassRankVerboseJSONL(t *testing.T) {
	stderr, _ := runSeedGlassRankWithStderr(t, seedGlassTestYAML, "--count", "2", "--verbose")

	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	if len(lines) != 1 {
		t.Fatalf("stderr = %d lines, want 1 JSONL event:\n%s", len(lines), stderr)
	}
	var ev struct {
		Cmd   string `json:"cmd"`
		Level string `json:"level"`
		Msg   string `json:"msg"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &ev); err != nil {
		t.Fatalf("stderr is not JSONL: %v\n%s", err, lines[0])
	}
	if ev.Level != "info" || !strings.Contains(ev.Msg, "glass rank s1 surf=1") {
		t.Errorf("event = %+v, want an info line for slot s1", ev)
	}
}
