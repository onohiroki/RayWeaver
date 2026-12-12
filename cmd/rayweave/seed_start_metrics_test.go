package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestSeedStartCarriesRecordMeasurements checks that the handover reports the
// saved lens measurements the sweep recorded: a reader can rank or filter the
// starts on them without opening a file.
func TestSeedStartCarriesRecordMeasurements(t *testing.T) {
	data, err := os.ReadFile("testdata/seed_zoom_smoke.yaml")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	sweep := runSeedSweepForTest(t, string(data), "--chunks", "1", "--out", dir)
	byFile := make(map[string]int, len(sweep.SeedCandidates))
	for i, r := range sweep.SeedCandidates {
		byFile[filepath.Base(r.File)] = i
	}
	out := runSeedSelectForTest(t, yamlBytes(t, sweep), "--out", filepath.Join(dir, "sel"), "--n", "2")
	if out.SeedSelection == nil || len(out.SeedSelection.Seeds) == 0 {
		t.Fatal("no selection")
	}
	for _, s := range out.SeedSelection.Seeds {
		i, ok := byFile[s.File]
		if !ok {
			t.Fatalf("start %s names no campaign record", s.File)
		}
		r := sweep.SeedCandidates[i]
		if s.MaxSpot != r.MaxSpot || s.Edge != r.Edge || s.Vig != r.Vig || s.Rim != r.Rim {
			t.Fatalf("start %s carries %+v, want the record %+v", s.File, s, r)
		}
	}
}
