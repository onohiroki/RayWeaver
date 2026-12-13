package main

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/hiroki/rayweaver/internal/types"
)

// seedGlassSweepForSelect ranks the test lens, runs a small sweep and returns
// the result document plus its saved lens prefix.
func seedGlassSweepForSelect(t *testing.T, dir string, keep int) ([]byte, *types.Output) {
	t.Helper()
	ranked := runSeedGlassForTest(t, seedGlassTestYAML, "glass", "rank", "--count", "3")
	doc := ranked.Input
	doc.Optimization.Seed.Glass.Candidates[0].Glasses = []string{"G1", "G2", "G3"}
	body, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	sweep := runSeedGlassForTest(t, string(body), "glass", "sweep",
		"--draws", "3", "--keep", strconv.Itoa(keep), "--save", filepath.Join(dir, "sweep"))
	resultBody, err := yaml.Marshal(sweep)
	if err != nil {
		t.Fatal(err)
	}
	return resultBody, &sweep
}

// TestSeedGlassSelectMatchesSweepSave selects one combination by index: the
// stdout lens must carry the same configs and optimization as the sweep's own
// saved file, which proves the material swap, EFL repair, refocus policy and
// variable removal were reproduced.
func TestSeedGlassSelectMatchesSweepSave(t *testing.T) {
	dir := t.TempDir()
	resultBody, sweep := seedGlassSweepForSelect(t, dir, 3)
	res := sweep.SeedGlassResult
	index := res.Candidates[0].Index
	sweepFile := res.Candidates[0].File

	selected := runSeedGlassForTest(t, string(resultBody), "glass", "select",
		"--index", strconv.Itoa(index), "--save", filepath.Join(dir, "select"))
	if selected.SeedGlassSelection == nil || len(selected.SeedGlassSelection.Selected) != 1 {
		t.Fatalf("selection = %+v, want one entry", selected.SeedGlassSelection)
	}
	entry := selected.SeedGlassSelection.Selected[0]
	if entry.Index != index || entry.Rank != 1 || !entry.Primary || entry.File == "" {
		t.Errorf("selection entry = %+v, want rank 1 / primary / file", entry)
	}
	if selected.SeedGlassSelection.PrimaryIndex != index {
		t.Errorf("primary_index = %d, want %d", selected.SeedGlassSelection.PrimaryIndex, index)
	}

	var want types.Input
	wantBytes, err := os.ReadFile(sweepFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(wantBytes, &want); err != nil {
		t.Fatal(err)
	}
	assertSeedGlassLensMatches(t, want, selected.Input)
}

// TestSeedGlassSelectRank checks --rank 2 without --save: the stdout document
// is the rank-2 lens and the selection entry carries no file.
func TestSeedGlassSelectRank(t *testing.T) {
	dir := t.TempDir()
	resultBody, sweep := seedGlassSweepForSelect(t, dir, 3)
	res := sweep.SeedGlassResult
	wantIndex := res.Candidates[1].Index
	wantFile := res.Candidates[1].File

	selected := runSeedGlassForTest(t, string(resultBody), "glass", "select", "--rank", "2")
	sel := selected.SeedGlassSelection
	if sel == nil || len(sel.Selected) != 1 {
		t.Fatalf("selection = %+v, want one entry", sel)
	}
	entry := sel.Selected[0]
	if entry.Rank != 2 || entry.Index != wantIndex || !entry.Primary || entry.File != "" {
		t.Errorf("entry = %+v, want rank 2 / index %d / primary / no file", entry, wantIndex)
	}
	if sel.PrimaryIndex != wantIndex {
		t.Errorf("primary_index = %d, want %d", sel.PrimaryIndex, wantIndex)
	}

	var want types.Input
	wantBytes, err := os.ReadFile(wantFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(wantBytes, &want); err != nil {
		t.Fatal(err)
	}
	assertSeedGlassLensMatches(t, want, selected.Input)
}

// TestSeedGlassSelectSaveTop saves the top two combinations and applies rank 1
// to stdout.
func TestSeedGlassSelectSaveTop(t *testing.T) {
	dir := t.TempDir()
	resultBody, sweep := seedGlassSweepForSelect(t, dir, 3)
	selected := runSeedGlassForTest(t, string(resultBody), "glass", "select",
		"--save-top", "2", "--save", filepath.Join(dir, "top"))
	sel := selected.SeedGlassSelection
	if sel == nil || len(sel.Selected) != 2 {
		t.Fatalf("selection = %+v, want two entries", sel)
	}
	if sel.PrimaryIndex != sweep.SeedGlassResult.Candidates[0].Index {
		t.Errorf("primary_index = %d, want the best %d", sel.PrimaryIndex, sweep.SeedGlassResult.Candidates[0].Index)
	}
	for i, s := range sel.Selected {
		if s.Rank != i+1 {
			t.Errorf("entry %d rank = %d, want %d", i, s.Rank, i+1)
		}
		if s.Primary != (i == 0) {
			t.Errorf("entry %d primary = %v", i, s.Primary)
		}
		if _, err := os.Stat(s.File); err != nil {
			t.Errorf("saved file %q: %v", s.File, err)
		}
	}
}

// TestSeedGlassSelectPrimaryOutsideTop keeps the primary even when its rank is
// outside --save-top.
func TestSeedGlassSelectPrimaryOutsideTop(t *testing.T) {
	dir := t.TempDir()
	resultBody, sweep := seedGlassSweepForSelect(t, dir, 3)
	wantPrimary := sweep.SeedGlassResult.Candidates[2].Index
	selected := runSeedGlassForTest(t, string(resultBody), "glass", "select",
		"--rank", "3", "--save-top", "2", "--save", filepath.Join(dir, "top"))
	sel := selected.SeedGlassSelection
	if sel == nil || len(sel.Selected) != 3 {
		t.Fatalf("selection = %+v, want ranks 1,2,3", sel)
	}
	if sel.PrimaryIndex != wantPrimary {
		t.Errorf("primary_index = %d, want %d", sel.PrimaryIndex, wantPrimary)
	}
	ranks := []int{sel.Selected[0].Rank, sel.Selected[1].Rank, sel.Selected[2].Rank}
	if ranks[0] != 1 || ranks[1] != 2 || ranks[2] != 3 {
		t.Errorf("ranks = %v, want [1 2 3]", ranks)
	}
	if !sel.Selected[2].Primary || sel.Selected[0].Primary || sel.Selected[1].Primary {
		t.Errorf("primary flags = %v/%v/%v, want only rank 3",
			sel.Selected[0].Primary, sel.Selected[1].Primary, sel.Selected[2].Primary)
	}
	for _, s := range sel.Selected {
		if _, err := os.Stat(s.File); err != nil {
			t.Errorf("saved file %q: %v", s.File, err)
		}
	}
}

// TestSeedGlassSelectDefaultBest applies rank 1 when no selector is given.
func TestSeedGlassSelectDefaultBest(t *testing.T) {
	dir := t.TempDir()
	resultBody, sweep := seedGlassSweepForSelect(t, dir, 3)
	selected := runSeedGlassForTest(t, string(resultBody), "glass", "select")
	sel := selected.SeedGlassSelection
	if sel == nil || len(sel.Selected) != 1 {
		t.Fatalf("selection = %+v, want one entry", sel)
	}
	if sel.PrimaryIndex != sweep.SeedGlassResult.Candidates[0].Index {
		t.Errorf("primary_index = %d, want the best", sel.PrimaryIndex)
	}
	if sel.Selected[0].Rank != 1 || !sel.Selected[0].Primary || sel.Selected[0].File != "" {
		t.Errorf("entry = %+v, want rank 1 / primary / no file", sel.Selected[0])
	}
}

// TestChooseSeedGlassSelection pins the pure selection rules, including index 0
// (a valid combination number) and the primary-outside-top case.
func TestChooseSeedGlassSelection(t *testing.T) {
	cands := []types.SeedGlassCandidate{{Index: 0}, {Index: 5}, {Index: 9}}
	if _, _, err := chooseSeedGlassSelection(cands, 0, true, 5, true, 0); err == nil {
		t.Error("--rank with --index was accepted")
	}
	if _, _, err := chooseSeedGlassSelection(cands, 4, true, 0, false, 0); err == nil {
		t.Error("rank 4 of 3 was accepted")
	}
	primary, choices, err := chooseSeedGlassSelection(cands, 0, false, 0, true, 0)
	if err != nil || primary.Index != 0 || len(choices) != 1 || choices[0].Rank != 1 {
		t.Errorf("index 0: primary %d choices %+v err %v", primary.Index, choices, err)
	}
	primary, choices, err = chooseSeedGlassSelection(cands, 3, true, 0, false, 2)
	if err != nil || primary.Index != 9 || len(choices) != 3 {
		t.Errorf("rank 3 outside top 2: primary %d choices %d err %v", primary.Index, len(choices), err)
	}
}

// assertSeedGlassLensMatches compares the parts a select must reproduce.
func assertSeedGlassLensMatches(t *testing.T, want, got types.Input) {
	t.Helper()
	wantCfg, _ := yaml.Marshal(want.Configs)
	gotCfg, _ := yaml.Marshal(got.Configs)
	if string(wantCfg) != string(gotCfg) {
		t.Errorf("selected configs differ from the sweep save:\nwant %s\ngot  %s", wantCfg, gotCfg)
	}
	wantOpt, _ := yaml.Marshal(want.Optimization)
	gotOpt, _ := yaml.Marshal(got.Optimization)
	if string(wantOpt) != string(gotOpt) {
		t.Errorf("selected optimization differs from the sweep save:\nwant %s\ngot  %s", wantOpt, gotOpt)
	}
}
