package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/hiroki/rayweaver/internal/types"
)

// runSeedSweepForTest runs `seed sweep` with the given flags and returns the
// parsed summary document.
func runSeedSweepForTest(t *testing.T, input string, extra ...string) types.Output {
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
	os.Args = append([]string{"rayweave", "seed", "sweep"}, extra...)
	func() {
		defer func() {
			os.Args = oldArgs
			os.Stdout = oldStdout
			os.Stderr = oldStderr
		}()
		runSeedSweep([]byte(input), extra)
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

// TestSeedSweep pins the chunk loop: two chunks write their own documents and
// seed sets, the summary aggregates them, and a second run resumes (skips both)
// without losing the totals.
func TestSeedSweep(t *testing.T) {
	dir := t.TempDir()
	args := []string{"--chunks", "2", "--samples", "32", "--top-n", "2", "--device", "cpu", "--out", dir}
	out := runSeedSweepForTest(t, seedSmokeYAML, args...)
	sr := out.SeedSweepResult
	if sr == nil {
		t.Fatal("no seed_sweep_result section")
	}
	if sr.Chunks != 2 || sr.Skipped != 0 {
		t.Fatalf("chunks/skipped = %d/%d, want 2/0", sr.Chunks, sr.Skipped)
	}
	if sr.Samples != 64 {
		t.Fatalf("samples = %d, want 2 x 32", sr.Samples)
	}
	if sr.ScrambleBase != 1 {
		t.Fatalf("scramble base = %d, want 1", sr.ScrambleBase)
	}
	for _, name := range []string{"result-c1.yaml", "result-c2.yaml", "campaign.log"} {
		fi, err := os.Stat(filepath.Join(dir, name))
		if err != nil || fi.Size() == 0 {
			t.Fatalf("%s missing or empty: %v", name, err)
		}
	}
	seeds, err := filepath.Glob(filepath.Join(dir, "c1-s*.yaml"))
	if err != nil || len(seeds) == 0 {
		t.Fatalf("chunk 1 wrote no seeds: %v", err)
	}

	// A second run skips both chunks and still reports their totals.
	out2 := runSeedSweepForTest(t, seedSmokeYAML, args...)
	sr2 := out2.SeedSweepResult
	if sr2 == nil {
		t.Fatal("no seed_sweep_result on resume")
	}
	if sr2.Chunks != 0 || sr2.Skipped != 2 {
		t.Fatalf("resume chunks/skipped = %d/%d, want 0/2", sr2.Chunks, sr2.Skipped)
	}
	if sr2.Samples != sr.Samples || sr2.Feasible != sr.Feasible {
		t.Fatalf("resume totals %d/%d, want %d/%d", sr2.Samples, sr2.Feasible, sr.Samples, sr.Feasible)
	}
	if len(sr2.Files) != 2 {
		t.Fatalf("resume files %v, want the two chunk documents", sr2.Files)
	}
}
