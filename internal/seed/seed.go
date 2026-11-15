// Package seed implements the random-sampling + top-N initial-solution search
// behind `rayweave seed`. It is deliberately free of optics: it draws variable
// vectors inside the declared bounds, keeps the best few by score, and selects
// a diverse top-N. The command layer supplies the evaluator (geometry, cam,
// constraints, throughput, merit) and the element-power fingerprint.
package seed

import (
	"math"
	"math/rand"
)

// Bounds is one variable's absolute sampling range.
type Bounds struct {
	Min float64
	Max float64
}

// Sample draws n vectors of len(bounds) values.
//
// space "bounds" samples the declared [Min,Max] box; "jitter" samples
// x0 ± jitter*(Max-Min), clamped to [Min,Max] (x0 is the nominal state, so the
// search stays near a known layout). mode "uniform" draws independently;
// "lhs" draws a Latin hypercube: each variable is split into n equal strata and
// every stratum is used exactly once.
//
// The samples are generated in a fixed order from rng, so two runs with the
// same seed produce bit-identical vectors regardless of how the caller spreads
// the evaluations across workers.
func Sample(rng *rand.Rand, bounds []Bounds, x0 []float64, n int, mode, space string, jitter float64) [][]float64 {
	if n <= 0 || len(bounds) == 0 {
		return nil
	}
	lo := make([]float64, len(bounds))
	hi := make([]float64, len(bounds))
	for j, b := range bounds {
		width := b.Max - b.Min
		switch space {
		case "jitter":
			half := jitter * width
			if half <= 0 {
				half = 0.3 * width
			}
			lo[j] = b.Min
			hi[j] = b.Max
			if x0 != nil && j < len(x0) {
				if v := x0[j] - half; v > lo[j] {
					lo[j] = v
				}
				if v := x0[j] + half; v < hi[j] {
					hi[j] = v
				}
			}
		default:
			lo[j] = b.Min
			hi[j] = b.Max
		}
	}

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

// Pattern returns the sign pattern of a power vector ("+" / "-" / "0" per
// element). Two zoom layouts with different patterns sit in different
// first-order valleys, so the diversity selection treats them as far apart.
func Pattern(powers []float64) string {
	buf := make([]byte, len(powers))
	for i, p := range powers {
		switch {
		case p > 1e-12:
			buf[i] = '+'
		case p < -1e-12:
			buf[i] = '-'
		default:
			buf[i] = '0'
		}
	}
	return string(buf)
}

// NormalizedPowers returns the element powers scaled so Σ|p| = 1 (the zero
// vector is returned unchanged). Comparing this vector rather than the raw
// powers makes the diversity metric scale-free: a layout and its uniformly
// scaled copy are the same valley.
func NormalizedPowers(powers []float64) []float64 {
	sum := 0.0
	for _, p := range powers {
		sum += math.Abs(p)
	}
	if sum == 0 {
		return powers
	}
	out := make([]float64, len(powers))
	for i, p := range powers {
		out[i] = p / sum
	}
	return out
}
