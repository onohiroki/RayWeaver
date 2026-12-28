package main

import (
	"os"
	"testing"

	"github.com/onohiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

// TestSeedDocFromRecordMatchesSavedFile is the replay contract: a record's
// geometry plus the campaign document rebuilds the lens the sweep saved, so
// `seed select` does not need the file. The variable vector the handover hands
// to escape/pso must match the saved document's exactly.
func TestSeedDocFromRecordMatchesSavedFile(t *testing.T) {
	raw, err := os.ReadFile("testdata/seed_zoom_smoke.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var input types.Input
	if err := yaml.Unmarshal(raw, &input); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	out := runSeedSweepForTest(t, string(raw), "--chunks", "1", "--out", dir)
	if len(out.SeedCandidates) == 0 {
		t.Fatal("the sweep recorded no usable seeds")
	}
	gc, _ := openGlass(&input, "")
	var sc *types.SeedConfig
	if input.Optimization != nil {
		sc = input.Optimization.Seed
	}
	checked := 0
	for _, rec := range out.SeedCandidates {
		saved, err := readSeedDocument(rec.File)
		if err != nil {
			t.Fatalf("%s: %v", rec.File, err)
		}
		built, err := seedDocFromRecord(input, sc, gc, rec)
		if err != nil {
			t.Fatalf("%s: %v", rec.File, err)
		}
		wantX, err := seedDocumentVector(saved, gc)
		if err != nil {
			t.Fatal(err)
		}
		gotX, err := seedDocumentVector(built, gc)
		if err != nil {
			t.Fatal(err)
		}
		if len(gotX) != len(wantX) {
			t.Fatalf("%s: rebuilt %d variables, saved %d", rec.File, len(gotX), len(wantX))
		}
		for i := range wantX {
			if gotX[i] != wantX[i] {
				t.Fatalf("%s: variable %d = %v, want %v", rec.File, i, gotX[i], wantX[i])
			}
		}
		// The surfaces themselves, not only the variable values: a rebuilt
		// surface without its type traces as a different surface (the empty
		// type is not a sphere).
		for _, cfg := range saved.Configs {
			var builtSurfaces []types.Surface
			for _, c := range built.Configs {
				if c.ID == cfg.ID {
					builtSurfaces = c.Surfaces
					break
				}
			}
			if len(builtSurfaces) != len(cfg.Surfaces) {
				t.Fatalf("%s: config %s rebuilt %d surfaces, saved %d", rec.File, cfg.ID, len(builtSurfaces), len(cfg.Surfaces))
			}
			for i := range cfg.Surfaces {
				if builtSurfaces[i].Type != cfg.Surfaces[i].Type ||
					builtSurfaces[i].Curvature != cfg.Surfaces[i].Curvature ||
					builtSurfaces[i].Thickness != cfg.Surfaces[i].Thickness ||
					builtSurfaces[i].Diameter != cfg.Surfaces[i].Diameter {
					t.Fatalf("%s: config %s surface %d rebuilt %+v, saved %+v", rec.File, cfg.ID, i,
						builtSurfaces[i], cfg.Surfaces[i])
				}
			}
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("no record carried a lens")
	}
}
