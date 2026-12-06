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

// runSeedSelectForTest runs `seed select` with the given flags and returns the
// parsed handover document.
func runSeedSelectForTest(t *testing.T, extra ...string) types.Output {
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
		runSeedSelect(nil, extra)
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

// seedSelectCampaign runs a two-chunk sweep of the zoom smoke document.
func seedSelectCampaign(t *testing.T) (string, types.Output) {
	t.Helper()
	data, err := os.ReadFile("testdata/seed_zoom_smoke.yaml")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	runSeedSweepForTest(t, string(data), "--chunks", "2", "--out", dir)
	return dir, runSeedSelectForTest(t, "--dir", dir, "--out", filepath.Join(dir, "selected"), "--n", "4")
}

// TestSeedSelect pins the select contract: the stdout document is the rank-1
// handover (physical stop, no cam, rim_gap constraints), and the starts carry
// the document's variables.
func TestSeedSelect(t *testing.T) {
	dir, out := seedSelectCampaign(t)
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
	runSeedSweepForTest(t, string(data), "--chunks", "1", "--out", dir)
	// The best score of the smoke campaign is about 6.8; a cap below it leaves
	// only the tails.
	out := runSeedSelectForTest(t, "--dir", dir, "--out", filepath.Join(dir, "s"), "--n", "50", "--max-score", "1000")
	if out.SeedSelection == nil || out.SeedSelection.MaxScore != 1000 {
		t.Fatalf("max score not recorded: %+v", out.SeedSelection)
	}
	for _, s := range out.SeedSelection.Seeds {
		if s.Score > 1000 {
			t.Fatalf("seed %s score %v is above the cap", s.File, s.Score)
		}
	}
}

// TestSeedSelectDirs aggregates two campaign directories, which is what a
// sharded campaign needs: each node writes its own directory and the selection
// is made once over both.
func TestSeedSelectDirs(t *testing.T) {
	data, err := os.ReadFile("testdata/seed_zoom_smoke.yaml")
	if err != nil {
		t.Fatal(err)
	}
	a, b := t.TempDir(), t.TempDir()
	runSeedSweepForTest(t, string(data), "--chunks", "1", "--out", a)
	runSeedSweepForTest(t, string(data), "--chunks", "1", "--chunk-start", "2", "--out", b)

	candsA, err := readSeedCampaign(a)
	if err != nil || len(candsA) == 0 {
		t.Fatalf("campaign A: %d candidates, err %v", len(candsA), err)
	}
	candsB, err := readSeedCampaign(b)
	if err != nil || len(candsB) == 0 {
		t.Fatalf("campaign B: %d candidates, err %v", len(candsB), err)
	}
	merged, err := readSeedCampaigns([]string{a, b})
	if err != nil {
		t.Fatal(err)
	}
	if len(merged) != len(candsA)+len(candsB) {
		t.Fatalf("merged %d candidates, want %d + %d", len(merged), len(candsA), len(candsB))
	}
	// The same directory twice is one campaign, not two.
	if merged, err := readSeedCampaigns([]string{a, a}); err != nil || len(merged) != len(candsA) {
		t.Fatalf("duplicate directory: %d candidates, err %v, want %d", len(merged), err, len(candsA))
	}
	// One readable directory is enough; all of them failing is an error.
	if merged, err := readSeedCampaigns([]string{a, t.TempDir()}); err != nil || len(merged) != len(candsA) {
		t.Fatalf("one bad directory: %d candidates, err %v", len(merged), err)
	}
	if _, err := readSeedCampaigns([]string{t.TempDir()}); err == nil {
		t.Fatal("a directory that is not a campaign was accepted")
	}

	out := runSeedSelectForTest(t, "--dirs", a, "--dirs", b, "--n", "4")
	sel := out.SeedSelection
	if sel == nil || sel.Count == 0 {
		t.Fatalf("no selection: %+v", sel)
	}
	for _, s := range sel.Seeds {
		if _, err := os.Stat(filepath.Join(a, "selected", s.File)); err != nil {
			t.Fatalf("start file %s is missing from the default out dir: %v", s.File, err)
		}
	}
}

// TestSeedCampaignFileResolution pins how a recorded seed path is found again:
// a sweep with a relative --out records "campA/c1-s0.yaml", while the file sits
// in the campaign directory the document belongs to.
func TestSeedCampaignFileResolution(t *testing.T) {
	root := t.TempDir()
	camp := filepath.Join(root, "campA")
	if err := os.MkdirAll(camp, 0o755); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(camp, "c1-s0.yaml")
	if err := os.WriteFile(want, []byte("seed: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := resolveSeedCampaignFile(camp, filepath.Join("campA", "c1-s0.yaml"))
	if err != nil || got != want {
		t.Fatalf("resolved %q (err %v), want %q", got, err, want)
	}
	// An absolute path is taken as recorded.
	if got, err := resolveSeedCampaignFile(camp, want); err != nil || got != want {
		t.Fatalf("absolute %q (err %v), want %q", got, err, want)
	}
	if _, err := resolveSeedCampaignFile(camp, "missing.yaml"); err == nil {
		t.Fatal("a missing seed file was accepted")
	}
}

// TestSeedSelectionFeedsMultiStart closes the loop: the select handover parses
// as a pipeline document, escape's reader finds its starts, and they map onto
// the document's own variable vector.
func TestSeedSelectionFeedsMultiStart(t *testing.T) {
	_, out := seedSelectCampaign(t)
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

func TestSeedSelectFromSweepStdin(t *testing.T) {
	dir, _ := seedSelectCampaign(t)
	data, err := os.ReadFile(filepath.Join(dir, "sweep_result.yaml"))
	if err != nil {
		t.Fatal(err)
	}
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
	os.Args = []string{"rayweave", "seed", "select", "--n", "2"}
	func() {
		defer func() { os.Args = oldArgs; os.Stdout = oldStdout; os.Stderr = oldStderr }()
		runSeedSelect(data, []string{"--n", "2"})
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
	if parsed.SeedSelection == nil || len(parsed.SeedSelection.Seeds) == 0 {
		t.Fatalf("expected selection from stdin sweep doc")
	}
}
