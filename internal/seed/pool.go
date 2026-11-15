package seed

import (
	"math"
	"sort"
)

// Candidate is one evaluated variable vector. Score is the ranking objective
// (lower is better); Powers is the design fingerprint used for diversity.
type Candidate struct {
	Index   int
	X       []float64
	Score   float64
	Powers  []float64
	Pattern string
	// ThroughputMin is the smallest surviving field fraction over every config
	// and field (>0), and MaxSpot the largest field spot RMS in mm. Both are
	// carried so the report does not have to re-trace the candidate.
	ThroughputMin float64
	MaxSpot       float64
}

// Collector keeps the best max candidates by score. It is intentionally small:
// the expensive feasibility gates run on this shortlist, not on every sample.
type Collector struct {
	max   int
	items []Candidate
}

// NewCollector creates a collector for the best max candidates.
func NewCollector(max int) *Collector {
	if max < 1 {
		max = 1
	}
	return &Collector{max: max}
}

// Add offers a candidate. It returns true when the candidate is now held.
// Ties are broken by the sample index, so the held set is deterministic.
func (c *Collector) Add(cand Candidate) bool {
	if len(c.items) < c.max {
		c.items = append(c.items, cand)
		return true
	}
	worst := 0
	for i := 1; i < len(c.items); i++ {
		if worse(c.items[i], c.items[worst]) {
			worst = i
		}
	}
	if worse(cand, c.items[worst]) {
		return false
	}
	c.items[worst] = cand
	return true
}

// Len returns the number of held candidates.
func (c *Collector) Len() int { return len(c.items) }

// Items returns the held candidates sorted best-first.
func (c *Collector) Items() []Candidate {
	out := make([]Candidate, len(c.items))
	copy(out, c.items)
	sort.Slice(out, func(i, j int) bool { return better(out[i], out[j]) })
	return out
}

// worse reports whether a should be discarded before b.
func worse(a, b Candidate) bool {
	if a.Score != b.Score {
		return a.Score > b.Score
	}
	return a.Index > b.Index
}

// better is the strict inverse of worse.
func better(a, b Candidate) bool {
	if a.Score != b.Score {
		return a.Score < b.Score
	}
	return a.Index < b.Index
}

// SelectDiverse walks the score-sorted candidates and keeps one only when it is
// at least diversity away from every already-kept candidate, so the top-N
// spans different valleys instead of repeating one. If the threshold leaves
// fewer than n candidates, the remaining best ones fill the list: a run should
// report the seeds it found, not silently return fewer because the threshold
// was strict.
//
// scales is the per-variable range used to normalize the variable-space
// distance. The power metric is normalized internally, and a different power
// sign pattern counts as the maximum distance (a different first-order valley).
func SelectDiverse(items []Candidate, n int, diversity float64, scales []float64) []Candidate {
	if n <= 0 || len(items) == 0 {
		return nil
	}
	if n > len(items) {
		n = len(items)
	}
	sorted := make([]Candidate, len(items))
	copy(sorted, items)
	sort.Slice(sorted, func(i, j int) bool { return better(sorted[i], sorted[j]) })

	selected := make([]Candidate, 0, n)
	used := make([]bool, len(sorted))
	selected = append(selected, sorted[0])
	used[0] = true

	if diversity > 0 {
		for i := 1; i < len(sorted) && len(selected) < n; i++ {
			if minDistance(sorted[i], selected, scales) >= diversity {
				selected = append(selected, sorted[i])
				used[i] = true
			}
		}
	}
	for i := 0; i < len(sorted) && len(selected) < n; i++ {
		if !used[i] {
			selected = append(selected, sorted[i])
		}
	}
	return selected
}

// minDistance returns the smallest combined distance from cand to any selected
// candidate.
func minDistance(cand Candidate, selected []Candidate, scales []float64) float64 {
	best := math.Inf(1)
	for i := range selected {
		if d := Distance(cand, selected[i], scales); d < best {
			best = d
		}
	}
	return best
}

// Distance is the combined diversity metric: the larger of the normalized
// variable-space distance and the normalized element-power distance. A power
// sign-pattern difference forces the maximum value 1.
func Distance(a, b Candidate, scales []float64) float64 {
	varSum, varN := 0.0, 0
	for j := range a.X {
		if j >= len(b.X) {
			break
		}
		scale := 1.0
		if j < len(scales) && scales[j] > 0 {
			scale = scales[j]
		}
		d := (a.X[j] - b.X[j]) / scale
		varSum += d * d
		varN++
	}
	varDist := 0.0
	if varN > 0 {
		varDist = math.Sqrt(varSum / float64(varN))
	}

	powerDist := 0.0
	pa := NormalizedPowers(a.Powers)
	pb := NormalizedPowers(b.Powers)
	n := len(pa)
	if len(pb) < n {
		n = len(pb)
	}
	for j := 0; j < n; j++ {
		d := pa[j] - pb[j]
		powerDist += d * d
	}
	powerDist = math.Sqrt(powerDist)
	if a.Pattern != b.Pattern {
		powerDist = 1.0
	}

	if powerDist > varDist {
		return powerDist
	}
	return varDist
}
