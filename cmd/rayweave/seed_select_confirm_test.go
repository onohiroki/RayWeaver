package main

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSeedSelectSkipsChiefWhenStopIsNotMaterialized pins the de-duplication
// between the sweep and the selection: the record set is usable-only (the sweep
// judged every field of the written lens), and a handover that does not
// re-materialize the stop describes the same geometry, so the document-level
// chief confirmation would trace the same fields again. selection.csv says
// "usable" for those starts instead of "ok".
func TestSeedSelectSkipsChiefWhenStopIsNotMaterialized(t *testing.T) {
	data, err := os.ReadFile("testdata/seed_zoom_smoke.yaml")
	if err != nil {
		t.Fatal(err)
	}
	// The smoke document materializes the stop; without it the handover keeps
	// the seed document as saved.
	doc := strings.Replace(string(data), "        materialize: true", "        materialize: false", 1)
	if doc == string(data) {
		t.Fatal("the smoke document has no stop.materialize to turn off")
	}
	dir := t.TempDir()
	sweep := runSeedSweepForTest(t, doc, "--chunks", "1", "--out", dir)
	if len(sweep.SeedCandidates) == 0 {
		t.Fatal("the sweep recorded no usable seeds")
	}
	out := runSeedSelectForTest(t, yamlBytes(t, sweep), "--out", filepath.Join(dir, "sel"), "--n", "2")
	if out.SeedSelection == nil || out.SeedSelection.Count == 0 {
		t.Fatalf("no selection: %+v", out.SeedSelection)
	}
	f, err := os.Open(filepath.Join(dir, "sel", "selection.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i < len(rows); i++ {
		if rows[i][5] != "usable" {
			t.Fatalf("row %d chief status %q, want usable (the confirmation was skipped)", i, rows[i][5])
		}
	}
}

// TestSeedSelectConfirmsWhenStopIsMaterialized keeps the other side: a handover
// that materializes the stop changes the geometry, so the confirmation runs.
func TestSeedSelectConfirmsWhenStopIsMaterialized(t *testing.T) {
	data, err := os.ReadFile("testdata/seed_zoom_smoke.yaml")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	sweep := runSeedSweepForTest(t, string(data), "--chunks", "1", "--out", dir)
	out := runSeedSelectForTest(t, yamlBytes(t, sweep), "--out", filepath.Join(dir, "sel"), "--n", "2")
	if out.SeedSelection == nil || out.SeedSelection.Count == 0 {
		t.Fatalf("no selection: %+v", out.SeedSelection)
	}
	f, err := os.Open(filepath.Join(dir, "sel", "selection.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i < len(rows); i++ {
		if rows[i][5] != "ok" {
			t.Fatalf("row %d chief status %q, want ok (the confirmation ran)", i, rows[i][5])
		}
	}
}
