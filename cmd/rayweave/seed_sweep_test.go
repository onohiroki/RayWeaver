package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/hiroki/rayweaver/internal/types"
)

// sweepLogEvents reads a campaign.jsonl and returns its chunk events as
// global chunk number -> digital shift.
func sweepLogEvents(t *testing.T, path string) map[int]int64 {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	out := map[int]int64{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		var ev struct {
			Event    string `json:"event"`
			Chunk    int    `json:"chunk"`
			Scramble int64  `json:"scramble"`
		}
		if json.Unmarshal(sc.Bytes(), &ev) != nil || ev.Event != "chunk" {
			continue
		}
		out[ev.Chunk] = ev.Scramble
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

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

// sweepResultFiles lists the candidate files the aggregate sweep_result.yaml a
// campaign keeps records.
func sweepResultFiles(t *testing.T, dir string) []string {
	t.Helper()
	doc := readSweepResultFile(t, dir)
	if doc.SeedResult == nil {
		return nil
	}
	files := make([]string, 0, len(doc.SeedResult.Candidates))
	for _, c := range doc.SeedResult.Candidates {
		files = append(files, filepath.Base(c.File))
	}
	return files
}

// readSweepResultFile parses the aggregate sweep_result.yaml a campaign keeps.
func readSweepResultFile(t *testing.T, dir string) types.Output {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "sweep_result.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var doc types.Output
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("sweep_result.yaml: %v", err)
	}
	return doc
}

// TestSeedSweep pins the chunk loop: two chunks write their own documents and
// seed sets, the summary aggregates them, and a second run resumes (skips both)
// without losing the totals.
func TestSeedSweep(t *testing.T) {
	dir := t.TempDir()
	args := []string{"--chunks", "2", "--draws", "32", "--keep", "2", "--device", "cpu", "--out", dir}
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
	for _, name := range []string{"sweep_result.yaml", "campaign.jsonl"} {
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

// TestSeedSweepAppend appends one chunk to a finished campaign: the new chunk
// takes the next global number (so its shift and filenames continue the
// campaign), and a later resume skips both chunks.
func TestSeedSweepAppend(t *testing.T) {
	dir := t.TempDir()
	base := []string{"--draws", "32", "--keep", "2", "--device", "cpu", "--out", dir}

	first := append([]string{"--chunks", "1"}, base...)
	out := runSeedSweepForTest(t, seedSmokeYAML, first...)
	if sr := out.SeedSweepResult; sr == nil || sr.Chunks != 1 {
		t.Fatalf("first run: %+v, want 1 chunk", out.SeedSweepResult)
	}
	if seeds, _ := filepath.Glob(filepath.Join(dir, "c1-s*.yaml")); len(seeds) == 0 {
		t.Fatal("chunk 1 wrote no seeds")
	}

	// --append needs no --chunks: it continues after the last recorded chunk.
	appended := append([]string{"--append", "1"}, base...)
	out2 := runSeedSweepForTest(t, seedSmokeYAML, appended...)
	sr := out2.SeedSweepResult
	if sr == nil {
		t.Fatal("no seed_sweep_result on append")
	}
	if sr.Chunks != 1 || sr.Skipped != 0 {
		t.Fatalf("append chunks/skipped = %d/%d, want 1/0", sr.Chunks, sr.Skipped)
	}
	if seeds, _ := filepath.Glob(filepath.Join(dir, "c2-s*.yaml")); len(seeds) == 0 {
		t.Fatal("the appended run wrote no c2-s*.yaml seeds")
	}
	// The aggregate keeps the chunks the run skipped: an appended campaign is
	// one campaign, not just its newest chunks (two seeds per chunk).
	if got := sweepResultFiles(t, dir); len(got) != 4 {
		t.Fatalf("aggregate candidates = %v, want 4 (two per chunk)", got)
	}
	chunks := sweepLogEvents(t, filepath.Join(dir, "campaign.jsonl"))
	if len(chunks) != 2 || chunks[1] != 1 || chunks[2] != 2 {
		t.Fatalf("log chunk events %v, want {1:1, 2:2}", chunks)
	}

	// The campaign now has two chunks; resuming skips both and keeps the totals.
	resumed := append([]string{"--chunks", "2"}, base...)
	out3 := runSeedSweepForTest(t, seedSmokeYAML, resumed...)
	sr3 := out3.SeedSweepResult
	if sr3 == nil {
		t.Fatal("no seed_sweep_result on resume")
	}
	if sr3.Chunks != 0 || sr3.Skipped != 2 {
		t.Fatalf("resume chunks/skipped = %d/%d, want 0/2", sr3.Chunks, sr3.Skipped)
	}
	if sr3.Samples != sr.Samples+32 {
		t.Fatalf("resume samples = %d, want %d", sr3.Samples, sr.Samples+32)
	}
	if got := sweepResultFiles(t, dir); len(got) != 4 {
		t.Fatalf("resume aggregate candidates = %v, want 4 (two per chunk)", got)
	}
}

// TestSeedSweepChunkStart pins the global numbering: --chunk-start 5 makes the
// one chunk this run draws chunk 5, in its filenames and in its log event, and
// its digital shift follows the global number (scramble + 5 - 1).
func TestSeedSweepChunkStart(t *testing.T) {
	dir := t.TempDir()
	args := []string{"--chunks", "1", "--chunk-start", "5", "--draws", "32", "--keep", "2", "--device", "cpu", "--out", dir}
	out := runSeedSweepForTest(t, seedSmokeYAML, args...)
	sr := out.SeedSweepResult
	if sr == nil || sr.Chunks != 1 || sr.Skipped != 0 {
		t.Fatalf("chunks/skipped = %+v, want 1/0", sr)
	}
	if sr.ScrambleBase != 1 {
		t.Fatalf("scramble base = %d, want the base 1", sr.ScrambleBase)
	}
	if seeds, _ := filepath.Glob(filepath.Join(dir, "c5-s*.yaml")); len(seeds) == 0 {
		t.Fatal("chunk 5 wrote no c5-s*.yaml seeds")
	}
	if seeds, _ := filepath.Glob(filepath.Join(dir, "c1-s*.yaml")); len(seeds) != 0 {
		t.Fatalf("a chunk_start 5 run wrote chunk 1 seeds: %v", seeds)
	}
	chunks := sweepLogEvents(t, filepath.Join(dir, "campaign.jsonl"))
	if len(chunks) != 1 || chunks[5] != 5 {
		t.Fatalf("log chunk events %v, want {5:5}", chunks)
	}
}

// TestSeedSweepNodeShard pins the shard arithmetic: node 1 of 2 with --chunks 1
// covers global chunk 2, and the shards together cover the campaign without
// repeating a chunk.
func TestSeedSweepNodeShard(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	common := []string{"--chunks", "1", "--node-count", "2", "--draws", "16", "--keep", "1", "--device", "cpu"}
	outA := runSeedSweepForTest(t, seedSmokeYAML, append([]string{"--node-index", "0", "--out", a}, common...)...)
	outB := runSeedSweepForTest(t, seedSmokeYAML, append([]string{"--node-index", "1", "--out", b}, common...)...)
	if outA.SeedSweepResult == nil || outA.SeedSweepResult.Chunks != 1 {
		t.Fatalf("node 0: %+v", outA.SeedSweepResult)
	}
	if outB.SeedSweepResult == nil || outB.SeedSweepResult.Chunks != 1 {
		t.Fatalf("node 1: %+v", outB.SeedSweepResult)
	}
	if seeds, _ := filepath.Glob(filepath.Join(a, "c1-s*.yaml")); len(seeds) == 0 {
		t.Fatal("node 0 wrote no c1-s*.yaml seeds")
	}
	if seeds, _ := filepath.Glob(filepath.Join(b, "c2-s*.yaml")); len(seeds) == 0 {
		t.Fatal("node 1 wrote no c2-s*.yaml seeds")
	}
	if seeds, _ := filepath.Glob(filepath.Join(b, "c1-s*.yaml")); len(seeds) != 0 {
		t.Fatalf("node 1 repeated node 0's chunk: %v", seeds)
	}
	chunks := sweepLogEvents(t, filepath.Join(b, "campaign.jsonl"))
	if len(chunks) != 1 || chunks[2] != 2 {
		t.Fatalf("node 1 log chunk events %v, want {2:2}", chunks)
	}
}
