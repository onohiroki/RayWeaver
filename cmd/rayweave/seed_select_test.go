package main

import (
	"bytes"
	"encoding/csv"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/hiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

// runSeedSelectForTest runs `seed select` on a campaign document and returns
// the parsed handover document.
func runSeedSelectForTest(t *testing.T, data []byte, extra ...string) types.Output {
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
	os.Args = append([]string{"rayweave", "seed", "select"}, extra...)
	func() {
		defer func() {
			os.Args = oldArgs
			os.Stdout = oldStdout
			os.Stderr = oldStderr
		}()
		runSeedSelect(data, extra)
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

// seedSelectCampaign runs a two-chunk sweep of the zoom smoke document and
// selects from the document it streamed.
func seedSelectCampaign(t *testing.T) (string, types.Output, types.Output) {
	t.Helper()
	data, err := os.ReadFile("testdata/seed_zoom_smoke.yaml")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	sweep := runSeedSweepForTest(t, string(data), "--chunks", "2", "--out", dir)
	doc := yamlBytes(t, sweep)
	sel := runSeedSelectForTest(t, doc, "--out", filepath.Join(dir, "selected"), "--n", "4")
	return dir, sweep, sel
}

// yamlBytes renders a document the way a pipeline stage would hand it on.
func yamlBytes(t *testing.T, v any) []byte {
	t.Helper()
	b, err := yaml.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// runSeedMergeForTest runs `seed merge` and returns the merged document.
func runSeedMergeForTest(t *testing.T, data []byte, extra ...string) types.Output {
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
	os.Args = append([]string{"rayweave", "seed", "merge"}, extra...)
	func() {
		defer func() {
			os.Args = oldArgs
			os.Stdout = oldStdout
			os.Stderr = oldStderr
		}()
		runSeedMerge(data, extra)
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
		t.Fatalf("merge output yaml.Unmarshal: %v", err)
	}
	return parsed
}

// TestSeedSelect pins the select contract: the stdout document is the rank-1
// handover (physical stop, no cam, rim_gap constraints), and the starts carry
// the document's variables.
func TestSeedSelect(t *testing.T) {
	dir, _, out := seedSelectCampaign(t)
	sel := out.SeedSelection
	if sel == nil {
		t.Fatal("no seed_selection_result")
	}
	if sel.Count != 4 || len(sel.Seeds) != 4 {
		t.Fatalf("count = %d, seeds = %d, want 4/4", sel.Count, len(sel.Seeds))
	}
	if out.Cam != nil || (out.Optimization != nil && out.Optimization.CamSolve) {
		t.Fatal("the handover document still carries a cam")
	}
	if out.Chief == nil || out.Chief.Pupil == nil || out.Chief.Pupil.Mode != types.PupilModeApertureStop || out.Chief.Pupil.StopSurface <= 0 {
		t.Fatalf("the handover document has no physical stop: %+v", out.Chief)
	}
	// The rim floor lives in every position's own list: a config that declares
	// its own constraints (the EFL) replaces the document-wide ones.
	for ci := range out.Configs {
		rim := 0
		for _, c := range out.Configs[ci].Constraints {
			if c.Measure == types.MeasureRimGap {
				rim++
				if c.Kind != types.ConstraintInequalityLower || c.Lower != 0.2 || c.Weight != 1000 {
					t.Fatalf("config %s rim_gap constraint %+v, want inequality_lower 0.2 weight 1000", out.Configs[ci].ID, c)
				}
				if c.Surface == out.Chief.Pupil.StopSurface {
					t.Fatalf("config %s: the stop plane was given a rim gap", out.Configs[ci].ID)
				}
			}
		}
		if rim == 0 {
			t.Fatalf("config %s has no rim_gap constraints", out.Configs[ci].ID)
		}
	}

	// Every start names a file that exists in --out and carries the document's
	// own variables (name/config/surf/param).
	defs := map[string]bool{}
	for _, lv := range out.Optimization.LocalVariables {
		if lv.Active {
			defs[lv.Name] = true
		}
	}
	for _, sv := range out.Optimization.SharedVariables {
		if sv.Active {
			defs[sv.Name] = true
		}
	}
	for _, s := range sel.Seeds {
		if _, err := os.Stat(filepath.Join(dir, "selected", s.File)); err != nil {
			t.Fatalf("start file %s is missing: %v", s.File, err)
		}
		if len(s.Variables) == 0 {
			t.Fatalf("start %s has no variables", s.File)
		}
		for _, v := range s.Variables {
			if !defs[v.Name] {
				t.Fatalf("start %s reports variable %q, which the document does not define", s.File, v.Name)
			}
		}
	}

	// selection.csv matches the list.
	f, err := os.Open(filepath.Join(dir, "selected", "selection.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != len(sel.Seeds)+1 {
		t.Fatalf("csv rows %d, want %d + header", len(rows), len(sel.Seeds))
	}
	for i, s := range sel.Seeds {
		if rows[i+1][1] != s.File {
			t.Fatalf("csv row %d file %q, want %q", i+1, rows[i+1][1], s.File)
		}
		if rows[i+1][5] != "ok" {
			t.Fatalf("csv row %d chief status %q", i+1, rows[i+1][5])
		}
	}
}

// TestSeedSelectMaxScore drops the seeds above the cap.
func TestSeedSelectMaxScore(t *testing.T) {
	dir := t.TempDir()
	data, err := os.ReadFile("testdata/seed_zoom_smoke.yaml")
	if err != nil {
		t.Fatal(err)
	}
	sweep := runSeedSweepForTest(t, string(data), "--chunks", "1", "--out", dir)
	// The best score of the smoke campaign is about 6.8; a cap below it leaves
	// only the tails.
	out := runSeedSelectForTest(t, yamlBytes(t, sweep), "--out", filepath.Join(dir, "s"), "--n", "50", "--max-score", "1000")
	if out.SeedSelection == nil || out.SeedSelection.MaxScore != 1000 {
		t.Fatalf("max score not recorded: %+v", out.SeedSelection)
	}
	for _, s := range out.SeedSelection.Seeds {
		if s.Score > 1000 {
			t.Fatalf("seed %s score %v is above the cap", s.File, s.Score)
		}
	}
}

// TestSeedMergeDocuments unions two shard documents, which is what a sharded
// campaign needs: each node streams its own document and merge makes them one
// record set for the selection.
func TestSeedMergeDocuments(t *testing.T) {
	data, err := os.ReadFile("testdata/seed_zoom_smoke.yaml")
	if err != nil {
		t.Fatal(err)
	}
	a, b := t.TempDir(), t.TempDir()
	outA := runSeedSweepForTest(t, string(data), "--chunks", "1", "--out", a)
	outB := runSeedSweepForTest(t, string(data), "--chunks", "1", "--chunk-start", "2", "--out", b)
	if len(outA.SeedCandidates) == 0 || len(outB.SeedCandidates) == 0 {
		t.Fatalf("shards recorded %d/%d seeds", len(outA.SeedCandidates), len(outB.SeedCandidates))
	}
	fileA, fileB := filepath.Join(a, "stream.yaml"), filepath.Join(b, "stream.yaml")
	if err := os.WriteFile(fileA, yamlBytes(t, outA), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fileB, yamlBytes(t, outB), 0o644); err != nil {
		t.Fatal(err)
	}

	merged := runSeedMergeForTest(t, nil, "--in", fileA, "--in", fileB)
	want := len(outA.SeedCandidates) + len(outB.SeedCandidates)
	if len(merged.SeedCandidates) != want {
		t.Fatalf("merged %d records, want %d + %d", len(merged.SeedCandidates), len(outA.SeedCandidates), len(outB.SeedCandidates))
	}
	if merged.SeedSweepResult == nil || merged.SeedSweepResult.Chunks != 2 {
		t.Fatalf("merged summary %+v, want 2 chunks", merged.SeedSweepResult)
	}
	// The later input wins: merging a document with itself is one record set.
	again := runSeedMergeForTest(t, nil, "--in", fileA, "--in", fileA)
	if len(again.SeedCandidates) != len(outA.SeedCandidates) {
		t.Fatalf("self-merge %d records, want %d", len(again.SeedCandidates), len(outA.SeedCandidates))
	}
	// Two records with the same (chunk, sample_index) collapse to the later one.
	dup := outA
	dup.SeedCandidates = append(append([]types.SeedRecord{}, outA.SeedCandidates...), outA.SeedCandidates...)
	fileDup := filepath.Join(a, "dup.yaml")
	if err := os.WriteFile(fileDup, yamlBytes(t, dup), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := runSeedMergeForTest(t, nil, "--in", fileDup); len(got.SeedCandidates) != len(outA.SeedCandidates) {
		t.Fatalf("duplicate records: %d, want %d", len(got.SeedCandidates), len(outA.SeedCandidates))
	}

	// The merged document is what select reads.
	sel := runSeedSelectForTest(t, yamlBytes(t, merged), "--out", filepath.Join(a, "selected"), "--n", "4")
	if sel.SeedSelection == nil || sel.SeedSelection.Count == 0 {
		t.Fatalf("no selection from the merged document: %+v", sel.SeedSelection)
	}
}

// TestSeedRecordFileResolution pins how a record's saved file is found: an
// absolute path as recorded, a relative one as recorded, else beside the
// campaign directory the document came from.
func TestSeedRecordFileResolution(t *testing.T) {
	root := t.TempDir()
	camp := filepath.Join(root, "campA")
	if err := os.MkdirAll(camp, 0o755); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(camp, "c1-s0.yaml")
	if err := os.WriteFile(want, []byte("seed: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := seedRecordFile(root, want); got != want {
		t.Fatalf("absolute %q, want %q", got, want)
	}
	if got := seedRecordFile(camp, filepath.Join("campA", "c1-s0.yaml")); got != want {
		t.Fatalf("relative %q, want %q", got, want)
	}
	// An unresolvable path is returned as recorded; the caller reports it.
	if got := seedRecordFile(camp, "missing.yaml"); got != "missing.yaml" {
		t.Fatalf("missing %q, want the recorded name", got)
	}
}

// TestSeedSelectionFeedsMultiStart closes the loop: the select handover parses
// as a pipeline document, escape's reader finds its starts, and they map onto
// the document's own variable vector.
func TestSeedSelectionFeedsMultiStart(t *testing.T) {
	_, _, out := seedSelectCampaign(t)
	data, err := yaml.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	sel := parseSeedSelection(data)
	if sel == nil || len(sel.Seeds) != 4 {
		t.Fatalf("parsed %d starts, want 4", len(sel.Seeds))
	}
	gc, _ := openGlass(&out.Input, "")
	model, err := seedDocumentModel(&out.Input, gc)
	if err != nil {
		t.Fatal(err)
	}
	starts, err := resolveSeedStarts(sel, model, 2, false)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if len(starts) != 2 {
		t.Fatalf("--seeds 2 gave %d starts", len(starts))
	}
	if len(starts[0]) != len(model.InitialState()) {
		t.Fatalf("start length %d, want %d", len(starts[0]), len(model.InitialState()))
	}
	if reflect.DeepEqual(starts[0], starts[1]) {
		t.Fatal("the two starts are identical")
	}
	if got, err := resolveSeedStarts(sel, model, 0, true); err != nil || got != nil {
		t.Fatalf("--no-seeds: %v %v", got, err)
	}
}
