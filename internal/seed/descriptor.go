package seed

import "math"

// Descriptor is the design fingerprint used to measure how far apart two seeds
// are: the normalised paraxial power of every lens element in the reference
// (wide) config, plus the sign pattern of those powers.
//
// Only the wide config is used. The first-order layout of the wide end is the
// most tightly constrained part of a zoom, and a family that differs there
// differs at every position; concatenating all positions would multiply the
// distance dimensions without adding a new family boundary.
type Descriptor struct {
	Powers  []float64 // normalised so Σ|p| = 1
	Pattern string    // "+-0" per element
}

// NewDescriptor builds the fingerprint of an element-power vector.
func NewDescriptor(powers []float64) Descriptor {
	return NewDescriptorWithStop(powers, -1)
}

// NewDescriptorWithStop builds the fingerprint with the stop's gap in the
// pattern (stopGap as in PatternWithStop; negative = no physical stop).
func NewDescriptorWithStop(powers []float64, stopGap int) Descriptor {
	return Descriptor{Powers: NormalizedPowers(powers), Pattern: PatternWithStop(powers, stopGap)}
}

// Pattern returns the sign pattern of a power vector ("+" / "-" / "0" per
// element). Two layouts with different patterns sit in different first-order
// valleys, which is a stronger distinction than any magnitude difference.
func Pattern(powers []float64) string {
	return PatternWithStop(powers, -1)
}

// PatternWithStop is the family key of a document whose stop is physical: the
// element-power sign pattern with an S marking the stop's gap. stopGap is the
// number of elements in front of the stop (0 is a stop in front of the first
// element, len(powers) one behind the last); a negative value means no stop and
// inserts nothing. Two lenses with the same powers and a different stop gap are
// different families: the stop position is part of the design, not a detail of
// how the prescription is written down.
func PatternWithStop(powers []float64, stopGap int) string {
	buf := make([]byte, 0, len(powers)+1)
	insert := func() {
		if stopGap >= 0 && stopGap <= len(powers) {
			buf = append(buf, 'S')
		}
	}
	for i, p := range powers {
		if i == stopGap {
			insert()
		}
		switch {
		case p > 1e-12:
			buf = append(buf, '+')
		case p < -1e-12:
			buf = append(buf, '-')
		default:
			buf = append(buf, '0')
		}
	}
	if stopGap == len(powers) {
		insert()
	}
	return string(buf)
}

// NormalizedPowers scales the element powers so Σ|p| = 1 (the zero vector is
// returned unchanged). Comparing this vector rather than the raw powers makes
// the distance scale-free: a layout and its uniformly scaled copy are the same
// first-order family.
func NormalizedPowers(powers []float64) []float64 {
	sum := 0.0
	for _, p := range powers {
		sum += math.Abs(p)
	}
	if sum == 0 {
		out := make([]float64, len(powers))
		copy(out, powers)
		return out
	}
	out := make([]float64, len(powers))
	for i, p := range powers {
		out[i] = p / sum
	}
	return out
}

// Scales returns a per-dimension normalisation for a set of descriptors: the
// population standard deviation, with a floor so a dimension that does not vary
// contributes nothing instead of dividing by zero. Whitening stops one
// high-power element from dominating the distance in every pair.
func Scales(rows [][]float64) []float64 {
	if len(rows) == 0 {
		return nil
	}
	dim := len(rows[0])
	out := make([]float64, dim)
	for j := 0; j < dim; j++ {
		mean := 0.0
		for _, r := range rows {
			if j < len(r) {
				mean += r[j]
			}
		}
		mean /= float64(len(rows))
		variance := 0.0
		for _, r := range rows {
			if j < len(r) {
				d := r[j] - mean
				variance += d * d
			}
		}
		variance /= float64(len(rows))
		scale := math.Sqrt(variance)
		if scale < 1e-9 {
			scale = 1
		}
		out[j] = scale
	}
	return out
}

// Distance is the whitened Euclidean distance between two descriptors' powers.
// The sign pattern is not part of the distance: the seed splits the families by
// pattern first and only compares powers inside a pattern group, so a pattern
// penalty would be dead weight here.
func Distance(a, b Descriptor, scales []float64) float64 {
	n := len(a.Powers)
	if len(b.Powers) < n {
		n = len(b.Powers)
	}
	sum := 0.0
	for j := 0; j < n; j++ {
		scale := 1.0
		if j < len(scales) && scales[j] > 0 {
			scale = scales[j]
		}
		d := (a.Powers[j] - b.Powers[j]) / scale
		sum += d * d
	}
	return math.Sqrt(sum)
}

// Centre returns the mean descriptor (element-wise mean of the normalised
// powers). It is a reporting aid: the centroid of a family reads as its
// average power distribution, not as a valid prescription.
func Centre(rows [][]float64) []float64 {
	if len(rows) == 0 {
		return nil
	}
	out := make([]float64, len(rows[0]))
	for _, r := range rows {
		for j := range out {
			if j < len(r) {
				out[j] += r[j]
			}
		}
	}
	for j := range out {
		out[j] /= float64(len(rows))
	}
	return out
}
