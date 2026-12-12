package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestSeedSelectRebuildsWithoutSavedFiles closes the loop on the record set:
// a campaign whose saved seeds were never kept (or were deleted) still selects,
// because each record carries the lens the save wrote. The selected documents
// are written by the selection.
func TestSeedSelectRebuildsWithoutSavedFiles(t *testing.T) {
	data, err := os.ReadFile("testdata/seed_zoom_smoke.yaml")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	sweep := runSeedSweepForTest(t, string(data), "--chunks", "1", "--out", dir)
	if len(sweep.SeedCandidates) == 0 {
		t.Fatal("the sweep recorded no usable seeds")
	}
	// Drop every saved seed: only the campaign document survives.
	files, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("the sweep wrote no seed files to delete")
	}
	for _, f := range files {
		if err := os.Remove(f); err != nil {
			t.Fatal(err)
		}
	}
	out := runSeedSelectForTest(t, yamlBytes(t, sweep), "--out", filepath.Join(dir, "sel"), "--n", "2")
	sel := out.SeedSelection
	if sel == nil || sel.Count == 0 {
		t.Fatalf("no selection from a record-only campaign: %+v", sel)
	}
	for _, s := range sel.Seeds {
		path := filepath.Join(dir, "sel", s.File)
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("the rebuilt start %s was not written: %v", s.File, err)
		}
		if _, err := readSeedDocument(path); err != nil {
			t.Fatalf("rebuilt start %s does not parse: %v", s.File, err)
		}
	}
}
