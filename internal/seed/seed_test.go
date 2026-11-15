package seed

import (
	"math"
	"math/rand"
	"testing"
)

func TestSampleDeterministic(t *testing.T) {
	bounds := []Bounds{{Min: -1, Max: 1}, {Min: 0, Max: 10}, {Min: 2, Max: 2}}
	a := Sample(rand.New(rand.NewSource(7)), bounds, nil, 50, "uniform", "bounds", 0)
	b := Sample(rand.New(rand.NewSource(7)), bounds, nil, 50, "uniform", "bounds", 0)
	if len(a) != len(b) {
		t.Fatalf("lengths differ: %d vs %d", len(a), len(b))
	}
	for i := range a {
		for j := range a[i] {
			if a[i][j] != b[i][j] {
				t.Fatalf("sample %d var %d differs: %v vs %v", i, j, a[i][j], b[i][j])
			}
		}
	}
}

func TestSampleBounds(t *testing.T) {
	bounds := []Bounds{{Min: -1, Max: 1}, {Min: 5, Max: 7}}
	got := Sample(rand.New(rand.NewSource(3)), bounds, nil, 1000, "uniform", "bounds", 0)
	for i, x := range got {
		for j, v := range x {
			if v < bounds[j].Min || v > bounds[j].Max {
				t.Fatalf("sample %d var %d = %v outside [%v,%v]", i, j, v, bounds[j].Min, bounds[j].Max)
			}
		}
	}
}

func TestSampleJitterStaysInsideBounds(t *testing.T) {
	bounds := []Bounds{{Min: -1, Max: 1}}
	x0 := []float64{0.9}
	got := Sample(rand.New(rand.NewSource(3)), bounds, x0, 1000, "uniform", "jitter", 0.1)
	// The jitter box is [0.7, 1.0] (0.9 ± 0.1*2, clamped at the bound).
	for i, x := range got {
		if x[0] < 0.7 || x[0] > 1.0 {
			t.Fatalf("sample %d = %v outside the jitter box [0.7,1.0]", i, x[0])
		}
	}
}

func TestLHSStrata(t *testing.T) {
	const n = 40
	bounds := []Bounds{{Min: 0, Max: 1}, {Min: -2, Max: 2}}
	got := Sample(rand.New(rand.NewSource(11)), bounds, nil, n, "lhs", "bounds", 0)
	for j, b := range bounds {
		seen := make([]bool, n)
		span := b.Max - b.Min
		for i := range got {
			u := (got[i][j] - b.Min) / span
			stratum := int(u * n)
			if stratum < 0 {
				stratum = 0
			}
			if stratum >= n {
				stratum = n - 1
			}
			seen[stratum] = true
		}
		for s, ok := range seen {
			if !ok {
				t.Fatalf("variable %d: stratum %d was never sampled", j, s)
			}
		}
	}
}

func TestCollectorKeepsBest(t *testing.T) {
	c := NewCollector(5)
	for i := 0; i < 100; i++ {
		c.Add(Candidate{Index: i, Score: float64(i)})
	}
	if c.Len() != 5 {
		t.Fatalf("Len = %d, want 5", c.Len())
	}
	items := c.Items()
	for i, cand := range items {
		if cand.Score != float64(i) {
			t.Fatalf("item %d score = %v, want %d", i, cand.Score, i)
		}
	}
}

func TestCollectorTieBreaksByIndex(t *testing.T) {
	c := NewCollector(2)
	c.Add(Candidate{Index: 3, Score: 1})
	c.Add(Candidate{Index: 1, Score: 1})
	c.Add(Candidate{Index: 2, Score: 1})
	items := c.Items()
	if items[0].Index != 1 || items[1].Index != 2 {
		t.Fatalf("tie-break = [%d %d], want [1 2]", items[0].Index, items[1].Index)
	}
}

func TestSelectDiversePrefersDifferentValleys(t *testing.T) {
	// Two clusters of near-identical points with opposite power patterns.
	items := []Candidate{
		{Index: 0, X: []float64{0.00}, Score: 1, Powers: []float64{1, -1}, Pattern: "+-"},
		{Index: 1, X: []float64{0.01}, Score: 2, Powers: []float64{1, -1}, Pattern: "+-"},
		{Index: 2, X: []float64{1.00}, Score: 3, Powers: []float64{-1, 1}, Pattern: "-+"},
	}
	got := SelectDiverse(items, 2, 0.15, []float64{1})
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	if got[0].Index != 0 || got[1].Index != 2 {
		t.Fatalf("selected = [%d %d], want [0 2] (different valleys)", got[0].Index, got[1].Index)
	}
}

func TestSelectDiverseFillsWhenThresholdIsStrict(t *testing.T) {
	items := []Candidate{
		{Index: 0, X: []float64{0}, Score: 1, Powers: []float64{1}},
		{Index: 1, X: []float64{0.001}, Score: 2, Powers: []float64{1}},
		{Index: 2, X: []float64{0.002}, Score: 3, Powers: []float64{1}},
	}
	got := SelectDiverse(items, 3, 0.5, []float64{1})
	if len(got) != 3 {
		t.Fatalf("len = %d, want the list filled to 3", len(got))
	}
}

func TestDistancePatternDominates(t *testing.T) {
	a := Candidate{X: []float64{0}, Powers: []float64{1, -1}, Pattern: "+-"}
	b := Candidate{X: []float64{0}, Powers: []float64{-1, 1}, Pattern: "-+"}
	if d := Distance(a, b, []float64{1}); math.Abs(d-1) > 1e-12 {
		t.Fatalf("Distance = %v, want 1 for a different pattern", d)
	}
}
