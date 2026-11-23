package seed

import (
	"math"
	"math/rand"
	"testing"
)

func TestSampleBounds(t *testing.T) {
	bounds := []Bounds{{Min: -1, Max: 1}, {Min: 2, Max: 4}}
	rng := rand.New(rand.NewSource(1))
	for _, mode := range []string{"uniform", "lhs"} {
		samples := Sample(rng, bounds, nil, 100, mode, "bounds", 0)
		for i, s := range samples {
			for j, b := range bounds {
				if s[j] < b.Min || s[j] > b.Max {
					t.Fatalf("%s sample %d dim %d = %v outside bounds", mode, i, j, s[j])
				}
			}
		}
	}
}

func TestLHSStrata(t *testing.T) {
	bounds := []Bounds{{Min: 0, Max: 1}}
	samples := Sample(rand.New(rand.NewSource(2)), bounds, nil, 64, "lhs", "bounds", 0)
	buckets := make([]int, 64)
	for _, s := range samples {
		buckets[int(s[0]*64)]++
	}
	for i, n := range buckets {
		if n != 1 {
			t.Fatalf("stratum %d holds %d samples, want 1", i, n)
		}
	}
}

func TestPoolKeepsBest(t *testing.T) {
	p := NewPool(3)
	for i := 0; i < 10; i++ {
		p.Add(Candidate{Index: i, Score: float64(10 - i)})
	}
	got := p.Sorted()
	if len(got) != 3 {
		t.Fatalf("pool holds %d, want 3", len(got))
	}
	if got[0].Score != 1 || got[1].Score != 2 || got[2].Score != 3 {
		t.Fatalf("pool scores = %v, %v, %v; want 1,2,3", got[0].Score, got[1].Score, got[2].Score)
	}
}

func TestPoolTieBreaksByIndex(t *testing.T) {
	p := NewPool(2)
	p.Add(Candidate{Index: 5, Score: 1})
	p.Add(Candidate{Index: 3, Score: 1})
	p.Add(Candidate{Index: 4, Score: 1})
	got := p.Sorted()
	if got[0].Index != 3 || got[1].Index != 4 {
		t.Fatalf("kept %d,%d; want 3,4", got[0].Index, got[1].Index)
	}
}

// clusterItems builds three families of four candidates each plus one noise
// candidate, with scores that put a cluster's best ahead of the others.
func clusterItems() ([]Candidate, []int) {
	patterns := []string{"+-+", "-+-", "++-"}
	var items []Candidate
	var labels []int
	idx := 0
	for g := 0; g < 3; g++ {
		for m := 0; m < 4; m++ {
			powers := []float64{0.5 + 0.04*float64(m), -0.3, 0.2}
			items = append(items, Candidate{
				Index:      idx,
				Score:      100 - float64(g*10+m),
				Descriptor: NormalizedPowers(powers),
				Pattern:    patterns[g],
			})
			labels = append(labels, g)
			idx++
		}
	}
	items = append(items, Candidate{Index: idx, Score: 1, Descriptor: NormalizedPowers([]float64{0, 0, 1}), Pattern: "00+"})
	labels = append(labels, -1)
	return items, labels
}

func TestSelectByClusterCoversFamilies(t *testing.T) {
	items, labels := clusterItems()
	got := SelectByCluster(items, labels, 3)
	if len(got) != 3 {
		t.Fatalf("got %d seeds, want 3", len(got))
	}
	seen := map[int]bool{}
	for _, c := range got {
		seen[labels[c.Index]] = true
	}
	for g := 0; g < 3; g++ {
		if !seen[g] {
			t.Fatalf("cluster %d is not represented: %v", g, seen)
		}
	}
}

func TestSelectByClusterFillsWithNoise(t *testing.T) {
	items, labels := clusterItems()
	got := SelectByCluster(items, labels, 20)
	if len(got) != len(items) {
		t.Fatalf("got %d seeds, want all %d", len(got), len(items))
	}
	found := false
	for _, c := range got {
		if c.Index == len(items)-1 {
			found = true
		}
	}
	if !found {
		t.Fatal("noise candidate was not kept when top_n exceeds the clusters")
	}
}

func TestDistanceIgnoresPattern(t *testing.T) {
	// The sign pattern is the family key, not part of the metric: the seed
	// splits by pattern first and only compares powers inside a group, so two
	// vectors that differ only in sign are as far apart as their magnitudes
	// say and nothing more.
	a := NewDescriptor([]float64{1, -1})
	b := NewDescriptor([]float64{1, 1})
	if d := Distance(a, b, []float64{1, 1}); math.Abs(d-1) > 1e-12 {
		t.Fatalf("distance = %v, want 1 (normalised powers differ by 1)", d)
	}
}
