// Package seed implements the sampling and solution-diversity machinery behind
// `rayweave seed`: a low-discrepancy (Sobol) sampler over the optimisation
// variable box, the element-power fingerprint that measures how far apart two
// first-order solutions are, and a cluster-coverage selection that keeps the
// best seed of every solution family. It is deliberately free of optics: the
// command layer supplies the evaluator (geometry, cam, constraints,
// throughput, merit).
package seed

import (
	"fmt"
	"math/bits"
)

// SobolMaxDim is the largest dimension the tabled direction numbers support:
// dimension 1 is the van der Corput sequence and the table adds dimensions
// 2..66.
const SobolMaxDim = 66

// Bounds is one variable's absolute sampling range.
type Bounds struct {
	Min float64
	Max float64
}

// Sobol generates a Sobol sequence in [0,1)^dim. It is a deterministic
// low-discrepancy sequence, not a stream of independent random numbers: the
// points are chosen so that every prefix covers the box evenly (the first 2^m
// points of a t-dimension projection form a (t,m,s)-net).
//
// scramble is a digital-shift seed, not a random-number seed. Zero leaves the
// sequence unscrambled (the first point is the origin corner); any other value
// XORs a fixed per-dimension bit pattern into every point, which decorrelates
// the coordinates and moves the origin corner without losing the
// low-discrepancy structure. The stream is a pure function of (dim, scramble),
// so two runs with the same scramble produce bit-identical points.
type Sobol struct {
	dim   int
	v     [][32]uint32 // direction numbers, one row per dimension
	shift []uint32
	x     []uint32 // current point, before the digital shift
	n     uint32   // index of the current point
}

// NewSobol creates a generator for dim dimensions. Dim must be in
// [1, SobolMaxDim].
func NewSobol(dim int, scramble uint64) (*Sobol, error) {
	if dim < 1 {
		return nil, fmt.Errorf("sobol: dimension must be positive (got %d)", dim)
	}
	if dim > SobolMaxDim {
		return nil, fmt.Errorf("sobol: %d dimensions requested, the direction-number table holds %d", dim, SobolMaxDim)
	}
	s := &Sobol{
		dim:   dim,
		v:     make([][32]uint32, dim),
		shift: make([]uint32, dim),
		x:     make([]uint32, dim),
	}
	// Dimension 1: v_k = 1/2^(k+1).
	for k := 0; k < 32; k++ {
		s.v[0][k] = 1 << (31 - k)
	}
	for j := 1; j < dim; j++ {
		p := sobolParams[j-1]
		for k := 0; k < p.s && k < 32; k++ {
			s.v[j][k] = p.m[k] << (31 - k)
		}
		for k := p.s; k < 32; k++ {
			v := s.v[j][k-p.s] ^ (s.v[j][k-p.s] >> p.s)
			for i := 1; i < p.s; i++ {
				if (p.a>>(p.s-1-i))&1 == 1 {
					v ^= s.v[j][k-i]
				}
			}
			s.v[j][k] = v
		}
	}
	if scramble != 0 {
		state := scramble
		for j := 0; j < dim; j++ {
			s.shift[j] = uint32(splitmix64(&state))
		}
	}
	return s, nil
}

// Next returns the next point, in [0,1)^dim.
func (s *Sobol) Next() []float64 {
	out := make([]float64, s.dim)
	for j := 0; j < s.dim; j++ {
		out[j] = float64(s.x[j]^s.shift[j]) / 4294967296.0
	}
	// Advance in Gray-code order: only the bit at ctz(n+1) flips, so the next
	// point costs one XOR per dimension rather than a popcount walk.
	s.n++
	if s.n != 0 {
		c := bits.TrailingZeros32(s.n)
		for j := 0; j < s.dim; j++ {
			s.x[j] ^= s.v[j][c]
		}
	}
	return out
}

// SobolSampler maps a persistent Sobol stream into a variable box. Keeping the
// generator in the sampler lets a batched search continue the same sequence
// instead of restarting it at every batch, so "the first N points of a 2N run"
// stays true.
type SobolSampler struct {
	gen    *Sobol
	lo, hi []float64
}

// NewSobolSampler creates a sampler over the given box.
func NewSobolSampler(bounds []Bounds, x0 []float64, space string, jitter float64, scramble uint64) (*SobolSampler, error) {
	gen, err := NewSobol(len(bounds), scramble)
	if err != nil {
		return nil, err
	}
	lo, hi := variableBox(bounds, x0, space, jitter)
	return &SobolSampler{gen: gen, lo: lo, hi: hi}, nil
}

// Next returns the next point mapped into the variable box.
func (s *SobolSampler) Next() []float64 {
	u := s.gen.Next()
	for j := range u {
		u[j] = s.lo[j] + u[j]*(s.hi[j]-s.lo[j])
	}
	return u
}

// SampleSobol draws n unit-box vectors and maps them into the variable box.
//
// space "bounds" maps each coordinate to [Min,Max]; "jitter" maps it to the
// nominal x0 ± jitter*(Max-Min), clamped to [Min,Max]. The mapping is the same
// one the uniform and Latin-hypercube modes use, so the modes are directly
// comparable.
func SampleSobol(bounds []Bounds, x0 []float64, n int, space string, jitter float64, scramble uint64) ([][]float64, error) {
	if n <= 0 || len(bounds) == 0 {
		return nil, nil
	}
	sampler, err := NewSobolSampler(bounds, x0, space, jitter, scramble)
	if err != nil {
		return nil, err
	}
	out := make([][]float64, n)
	for i := 0; i < n; i++ {
		out[i] = sampler.Next()
	}
	return out, nil
}

// variableBox resolves the sampling box of every variable. It is the single
// definition of the "bounds" and "jitter" spaces, shared by every sampler.
func variableBox(bounds []Bounds, x0 []float64, space string, jitter float64) (lo, hi []float64) {
	lo = make([]float64, len(bounds))
	hi = make([]float64, len(bounds))
	for j, b := range bounds {
		lo[j], hi[j] = b.Min, b.Max
		if space != "jitter" {
			continue
		}
		half := jitter * (b.Max - b.Min)
		if half <= 0 {
			half = 0.3 * (b.Max - b.Min)
		}
		if x0 != nil && j < len(x0) {
			if v := x0[j] - half; v > lo[j] {
				lo[j] = v
			}
			if v := x0[j] + half; v < hi[j] {
				hi[j] = v
			}
		}
	}
	return lo, hi
}

// splitmix64 advances a SplitMix64 state and returns the next word. It expands
// the scramble seed into independent per-dimension shifts; the generator is
// small and its output is fixed by the seed.
func splitmix64(state *uint64) uint64 {
	*state += 0x9e3779b97f4a7c15
	z := *state
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}
