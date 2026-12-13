package main

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/hiroki/rayweaver/internal/types"
)

// TestSeedGlassSelectMatchesSweepSave runs a sweep with --save and selects one
// of its combinations: the selected lens must carry the same configs and
// optimization as the sweep's own saved file, which proves the material swap,
// EFL repair, refocus policy and variable removal were reproduced.
func TestSeedGlassSelectMatchesSweepSave(t *testing.T) {
	ranked := runSeedGlassForTest(t, seedGlassTestYAML, "glass", "rank", "--count", "3")
	doc := ranked.Input
	doc.Optimization.Seed.Glass.Candidates[0].Glasses = []string{"G1", "G2", "G3"}
	body, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	sweep := runSeedGlassForTest(t, string(body), "glass", "sweep",
		"--draws", "3", "--keep", "3", "--save", filepath.Join(dir, "sweep"))
	if sweep.SeedGlassResult == nil || len(sweep.SeedGlassResult.Candidates) == 0 {
		t.Fatal("sweep wrote no candidates")
	}
	resultBody, err := yaml.Marshal(sweep)
	if err != nil {
		t.Fatal(err)
	}
	index := sweep.SeedGlassResult.Candidates[0].Index
	sweepFile := sweep.SeedGlassResult.Candidates[0].File
	if sweepFile == "" {
		t.Fatal("sweep did not record the saved file")
	}

	selected := runSeedGlassForTest(t, string(resultBody), "glass", "select",
		"--index", strconv.Itoa(index), "--save", filepath.Join(dir, "select"))
	if selected.SeedGlassSelection == nil || len(selected.SeedGlassSelection.Selected) != 1 {
		t.Fatalf("selection = %+v, want one entry", selected.SeedGlassSelection)
	}
	entry := selected.SeedGlassSelection.Selected[0]
	if entry.Index != index || entry.File == "" {
		t.Errorf("selection entry = %+v, want index %d and a file", entry, index)
	}
	if len(entry.Glasses) != 1 || entry.Glasses["s1"] == "" {
		t.Errorf("selection glasses = %v, want the s1 glass", entry.Glasses)
	}

	var want, got types.Input
	wantBytes, err := os.ReadFile(sweepFile)
	if err != nil {
		t.Fatal(err)
	}
	gotBytes, err := os.ReadFile(entry.File)
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(wantBytes, &want); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(gotBytes, &got); err != nil {
		t.Fatal(err)
	}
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

// TestSeedGlassSelectTop writes the requested number of top candidates and
// keeps the selection order (score order).
func TestSeedGlassSelectTop(t *testing.T) {
	ranked := runSeedGlassForTest(t, seedGlassTestYAML, "glass", "rank", "--count", "3")
	doc := ranked.Input
	doc.Optimization.Seed.Glass.Candidates[0].Glasses = []string{"G1", "G2", "G3"}
	body, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	sweep := runSeedGlassForTest(t, string(body), "glass", "sweep", "--draws", "3", "--keep", "3")
	resultBody, err := yaml.Marshal(sweep)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	selected := runSeedGlassForTest(t, string(resultBody), "glass", "select",
		"--top", "2", "--save", filepath.Join(dir, "top"))
	if selected.SeedGlassSelection == nil || len(selected.SeedGlassSelection.Selected) != 2 {
		t.Fatalf("selection = %+v, want two entries", selected.SeedGlassSelection)
	}
	if selected.SeedGlassSelection.Selected[0].Index != sweep.SeedGlassResult.Candidates[0].Index {
		t.Errorf("first selection = %d, want the best index %d",
			selected.SeedGlassSelection.Selected[0].Index, sweep.SeedGlassResult.Candidates[0].Index)
	}
	for _, s := range selected.SeedGlassSelection.Selected {
		if _, err := os.Stat(s.File); err != nil {
			t.Errorf("saved file %q: %v", s.File, err)
		}
	}
}
