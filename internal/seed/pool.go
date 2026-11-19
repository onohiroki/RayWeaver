package seed

import (
	"math/rand"
	"sort"
)

// Sample draws n vectors for the `uniform` and `lhs` modes. The Sobol mode
// lives in sobol.go; both map the unit box through variableBox so the modes are
// directly comparable.
//
// mode "uniform" draws independently; "lhs" draws a Latin hypercube: each
// variable is split into n equal strata and every stratum is used once.
func Sample(rng *rand.Rand, bounds []Bounds, x0 []float64, n int, mode, space string, jitter float64) [][]float64 {
	if n <= 0 || len(bounds) == 0 {
		return nil
	}
	lo, hi := variableBox(bounds, x0, space, jitter)
	out := make([][]float64, n)
	for i := range out {
		out[i] = make([]float64, len(bounds))
	}
	if mode == "lhs" {
		for j := range bounds {
			perm := rng.Perm(n)
			span := hi[j] - lo[j]
			for i := 0; i < n; i++ {
				u := (float64(perm[i]) + rng.Float64()) / float64(n)
				out[i][j] = lo[j] + u*span
			}
		}
		return out
	}
	for i := 0; i < n; i++ {
		for j := range bounds {
			out[i][j] = lo[j] + rng.Float64()*(hi[j]-lo[j])
		}
	}
	return out
}

// Candidate is one evaluated variable vector that passed every gate. Score is
// the ranking objective (lower is better); Descriptor is the wide-config
// element-power fingerprint used for clustering and diversity.
type Candidate struct {
	Index         int // sampler position, the deterministic tie-breaker
	X             []float64
	Score         float64
	Descriptor    []float64
	Pattern       string
	ThroughputMin float64
	MaxSpot       float64
}

// worse reports whether a should be discarded before b.
func worse(a, b Candidate) bool {
	if a.Score != b.Score {
		return a.Score > b.Score
	}
	return a.Index > b.Index
}

// Pool keeps the best max candidates by score. The feasible set can be large,
// and both the clustering (O(n^2)) and the report only need the best slice of
// it; the pool bounds memory and run time without changing which seed wins.
type Pool struct {
	max   int
	items []Candidate // max-heap on worse()
}

// NewPool creates a pool for the best max candidates.
func NewPool(max int) *Pool {
	if max < 1 {
		max = 1
	}
	return &Pool{max: max}
}

// Add offers a candidate and reports whether it is now held.
func (p *Pool) Add(c Candidate) bool {
	if len(p.items) < p.max {
		p.items = append(p.items, c)
		siftUp(p.items, len(p.items)-1)
		return true
	}
	if worse(c, p.items[0]) {
		return false
	}
	p.items[0] = c
	siftDown(p.items, 0)
	return true
}

// Len returns the number of held candidates.
func (p *Pool) Len() int { return len(p.items) }

// Sorted returns the held candidates best-first.
func (p *Pool) Sorted() []Candidate {
	out := make([]Candidate, len(p.items))
	copy(out, p.items)
	sort.Slice(out, func(i, j int) bool { return worse(out[j], out[i]) })
	return out
}

func siftUp(h []Candidate, i int) {
	for i > 0 {
		parent := (i - 1) / 2
		if !worse(h[i], h[parent]) {
			return
		}
		h[i], h[parent] = h[parent], h[i]
		i = parent
	}
}

func siftDown(h []Candidate, i int) {
	for {
		l, r := 2*i+1, 2*i+2
		worst := i
		if l < len(h) && worse(h[l], h[worst]) {
			worst = l
		}
		if r < len(h) && worse(h[r], h[worst]) {
			worst = r
		}
		if worst == i {
			return
		}
		h[i], h[worst] = h[worst], h[i]
		i = worst
	}
}

// SelectByCluster keeps up to n candidates with cluster coverage first: the
// best of every cluster, then the member closest to each cluster's centre, then
// a round-robin of the remaining members, then noise. The final list is sorted
// by score. This is what makes the seeds span solution families instead of
// repeating the single best valley.
func SelectByCluster(items []Candidate, labels []int, n int) []Candidate {
	if n <= 0 || len(items) == 0 {
		return nil
	}
	if n > len(items) {
		n = len(items)
	}
	groups := make(map[int][]int)
	var noise []int
	for i, label := range labels {
		if i >= len(items) {
			break
		}
		if label < 0 {
			noise = append(noise, i)
			continue
		}
		groups[label] = append(groups[label], i)
	}
	byScore := func(idx []int) {
		sort.Slice(idx, func(a, b int) bool { return worse(items[idx[b]], items[idx[a]]) })
	}
	for label := range groups {
		byScore(groups[label])
	}
	byScore(noise)

	order := make([]int, 0, len(groups))
	for label := range groups {
		order = append(order, label)
	}
	sort.Slice(order, func(a, b int) bool {
		ia, ib := groups[order[a]][0], groups[order[b]][0]
		return worse(items[ib], items[ia])
	})

	taken := make([]bool, len(items))
	out := make([]int, 0, n)
	take := func(i int) bool {
		if taken[i] {
			return false
		}
		taken[i] = true
		out = append(out, i)
		return len(out) >= n
	}

	// 1. The best seed of every family.
	for _, label := range order {
		if take(groups[label][0]) {
			return finishSelection(items, out)
		}
	}

	// 2. The member closest to each family's centre: the best seed can sit on
	// an edge of the family, and the centre is the more representative start.
	centres := make(map[int][]float64, len(groups))
	for _, label := range order {
		rows := make([][]float64, 0, len(groups[label]))
		for _, i := range groups[label] {
			rows = append(rows, items[i].Descriptor)
		}
		centres[label] = Centre(rows)
	}
	scales := Scales(descriptorsOf(items))
	for _, label := range order {
		best, bestDist := -1, 0.0
		for _, i := range groups[label] {
			if taken[i] {
				continue
			}
			d := Distance(Descriptor{Powers: items[i].Descriptor, Pattern: items[i].Pattern},
				Descriptor{Powers: centres[label], Pattern: ""}, scales, 0)
			if best < 0 || d < bestDist {
				best, bestDist = i, d
			}
		}
		if best >= 0 && take(best) {
			return finishSelection(items, out)
		}
	}

	// 3. Round-robin over the families, best score first.
	next := make(map[int]int, len(order))
	for round := 0; len(out) < n; round++ {
		progress := false
		for _, label := range order {
			idx := groups[label]
			for next[label] < len(idx) && taken[idx[next[label]]] {
				next[label]++
			}
			if next[label] >= len(idx) {
				continue
			}
			progress = true
			if take(idx[next[label]]) {
				return finishSelection(items, out)
			}
			next[label]++
		}
		if !progress {
			break
		}
	}

	// 4. Noise, then anything left, by score.
	for _, i := range noise {
		if take(i) {
			return finishSelection(items, out)
		}
	}
	rest := make([]int, 0, len(items))
	for i := range items {
		if !taken[i] {
			rest = append(rest, i)
		}
	}
	sort.Slice(rest, func(a, b int) bool { return worse(items[rest[b]], items[rest[a]]) })
	for _, i := range rest {
		if take(i) {
			break
		}
	}
	return finishSelection(items, out)
}

// SelectByScore keeps the n best candidates, the fallback when clustering is
// disabled or finds no families.
func SelectByScore(items []Candidate, n int) []Candidate {
	if n <= 0 {
		return nil
	}
	sorted := make([]Candidate, len(items))
	copy(sorted, items)
	sort.Slice(sorted, func(i, j int) bool { return worse(sorted[j], sorted[i]) })
	if n > len(sorted) {
		n = len(sorted)
	}
	return sorted[:n]
}

func descriptorsOf(items []Candidate) [][]float64 {
	out := make([][]float64, len(items))
	for i := range items {
		out[i] = items[i].Descriptor
	}
	return out
}

func finishSelection(items []Candidate, idx []int) []Candidate {
	out := make([]Candidate, 0, len(idx))
	for _, i := range idx {
		out = append(out, items[i])
	}
	sort.Slice(out, func(a, b int) bool { return worse(out[b], out[a]) })
	return out
}
