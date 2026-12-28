package main

import (
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/onohiroki/rayweaver/internal/types"
)

// glassShards runs the same three-combination sweep as two disjoint
// chunk ranges: chunk 1 covers indices 0..1, chunk 2 covers index 2.
func glassShards(t *testing.T, dir string) (string, string, types.Output, types.Output) {
	t.Helper()
	ranked := runGlassForTest(t, glassTestYAML, "rank", "--count", "3")
	doc := ranked.Input
	doc.Optimization.Glass.Candidates[0].Glasses = []string{"G1", "G2", "G3"}
	body, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	first := runGlassForTest(t, string(body), "sweep",
		"--draws", "2", "--keep", "2", "--chunk-start", "1")
	second := runGlassForTest(t, string(body), "sweep",
		"--draws", "2", "--keep", "2", "--chunk-start", "2")
	firstBody, err := yaml.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	secondBody, err := yaml.Marshal(second)
	if err != nil {
		t.Fatal(err)
	}
	firstPath := filepath.Join(dir, "shard-a.yaml")
	secondPath := filepath.Join(dir, "shard-b.yaml")
	if err := os.WriteFile(firstPath, firstBody, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secondPath, secondBody, 0o644); err != nil {
		t.Fatal(err)
	}
	return firstPath, secondPath, first, second
}

// TestGlassMerge unions two shards, sums the campaign counts and re-ranks
// the candidates by score.
func TestGlassMerge(t *testing.T) {
	dir := t.TempDir()
	firstPath, secondPath, first, second := glassShards(t, dir)
	merged := runGlassForTest(t, "", "merge", "--in", firstPath, "--in", secondPath)
	res := merged.GlassSweepResult
	if res == nil {
		t.Fatal("merge wrote no glass_sweep_result")
	}
	want := len(first.GlassSweepResult.Candidates) + len(second.GlassSweepResult.Candidates)
	if len(res.Candidates) != want {
		t.Fatalf("candidates = %d, want %d", len(res.Candidates), want)
	}
	if res.Kept != want || res.Chunks != 2 || res.Sampled != 3 || res.Combinations != 3 {
		t.Errorf("counts = kept %d chunks %d sampled %d combinations %d, want %d/2/3/3",
			res.Kept, res.Chunks, res.Sampled, res.Combinations, want)
	}
	if res.BestIndex != res.Candidates[0].Index {
		t.Errorf("best_index = %d, want candidates[0] %d", res.BestIndex, res.Candidates[0].Index)
	}
	for i := 1; i < len(res.Candidates); i++ {
		prev, cur := res.Candidates[i-1], res.Candidates[i]
		if prev.Score > cur.Score || (prev.Score == cur.Score && prev.Index > cur.Index) {
			t.Errorf("candidates not score/index sorted at %d: %+v then %+v", i, prev, cur)
		}
	}
}

// TestGlassSelectInMerges reads the shards directly: --in merges in memory,
// so select sees the union without a merge file.
func TestGlassSelectInMerges(t *testing.T) {
	dir := t.TempDir()
	firstPath, secondPath, first, second := glassShards(t, dir)
	merged := runGlassForTest(t, "", "merge", "--in", firstPath, "--in", secondPath)
	if len(merged.GlassSweepResult.Candidates) < 3 {
		t.Fatalf("merge candidates = %d, want 3", len(merged.GlassSweepResult.Candidates))
	}
	want := merged.GlassSweepResult.Candidates[2].Index
	selected := runGlassForTest(t, "", "select",
		"--in", firstPath, "--in", secondPath, "--rank", "3")
	sel := selected.GlassSelection
	if sel == nil || len(sel.Selected) != 1 {
		t.Fatalf("selection = %+v, want one entry", sel)
	}
	if sel.PrimaryIndex != want || sel.Selected[0].Rank != 3 {
		t.Errorf("selection = primary %d rank %d, want primary %d rank 3",
			sel.PrimaryIndex, sel.Selected[0].Rank, want)
	}
	// The stdout surfaces must be the rank-3 combination, not the first shard's
	// model lens.
	if len(first.GlassSweepResult.Candidates) == 0 || len(second.GlassSweepResult.Candidates) == 0 {
		t.Fatal("shards carry no candidates")
	}
	if selected.Input.Configs[0].Surfaces[0].Material.HasModel() {
		t.Errorf("selected stdout still has the model glass: %+v",
			selected.Input.Configs[0].Surfaces[0].Material)
	}
}
