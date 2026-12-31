package constraint

import (
	"math"

	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

// SurfaceGapKind distinguishes the two adjacent-surface pairs whose axial
// separation must stay positive: the glass edge inside one element and the air
// clearance between two elements.
type SurfaceGapKind string

const (
	// SurfaceGapEdge is the glass edge between an element's front surface and
	// the next surface in system order.
	SurfaceGapEdge SurfaceGapKind = "edge"
	// SurfaceGapRim is the rim clearance between an element's air-side rear
	// surface and the next element's glass surface (crossing any materialized
	// plane stop in the gap).
	SurfaceGapRim SurfaceGapKind = "rim"
)

// SurfaceGapPair is one adjacent pair whose separation is measured. Front and
// Back are surface IDs; the front surface names the pair (edge_thickness names
// the glass front, rim_gap names the air rear).
type SurfaceGapPair struct {
	Front int
	Back  int
	Kind  SurfaceGapKind
}

// SurfaceGap is the minimum axial separation of one adjacent pair over the
// sampled radial profile up to the shared clear-aperture rim / prescribed beam
// radius. Gap is in mm; negative means the two surfaces cross (the rear surface
// lies behind the front one at some height). Radius is the sampled height where
// the minimum occurs.
type SurfaceGap struct {
	Front     int
	Back      int
	Kind      SurfaceGapKind
	Gap       float64
	Radius    float64
	VertexGap float64
	HMax      float64
	// CrossRadius is the first radial height at which the axial gap between
	// the two surfaces reaches zero (the surfaces intersect there and overlap
	// beyond it). Nil means the pair does not cross within HMax.
	CrossRadius *float64
}

const (
	// surfaceGapSamples is the radial sampling density of the optimisation
	// barrier and audit. The sagitta of a spherical/conic surface changes
	// monotonically after the single stationary point, so the endpoints and a
	// dense interior sample catch an edge crossing; 16 intervals are cheap and
	// keep finite-difference gradients stable.
	surfaceGapSamples = 16
)

// SurfaceGapPairs returns every adjacent-surface pair whose separation can
// become negative. Glass edges and element-to-element air gaps are disjoint:
// a pair is an edge when its front surface is glass (non-air material), and a
// rim gap when its front is the air surface immediately behind a glass element
// and a later glass element follows (materialized plane stops are skipped and
// their thickness belongs to the gap). The walk matches RimGaps/EdgeThickness
// so the barrier, audit and reports agree on which pairs exist.
func SurfaceGapPairs(surfaces []types.Surface) []SurfaceGapPair {
	pairs := make([]SurfaceGapPair, 0, len(surfaces))
	for i := range surfaces {
		s := &surfaces[i]
		if !s.Material.IsAir() {
			if i+1 < len(surfaces) {
				pairs = append(pairs, SurfaceGapPair{Front: s.ID, Back: surfaces[i+1].ID, Kind: SurfaceGapEdge})
			}
			continue
		}
		// An air surface is the rear of an element only when the preceding
		// surface is glass. Its clearance runs to the next glass across any
		// materialized stop plane; the back focal air is not a mechanical gap.
		if i == 0 || surfaces[i-1].Material.IsAir() {
			continue
		}
		back := -1
		for j := i + 1; j < len(surfaces); j++ {
			t := &surfaces[j]
			if t.Role == "stop" && t.Material.IsAir() && t.Curvature == 0 {
				continue
			}
			back = j
			break
		}
		if back < 0 || surfaces[back].Material.IsAir() {
			continue
		}
		pairs = append(pairs, SurfaceGapPair{Front: s.ID, Back: surfaces[back].ID, Kind: SurfaceGapRim})
	}
	return pairs
}

// SurfaceGaps measures every SurfaceGapPair at its minimum axial separation.
// gc/stopSurface/epd resolve the prescribed beam radius that floors the
// measurement height (the same radius rule the seed's edge gate uses), and a
// fit-managed surface with a computed diameter is measured at that physical
// rim; MaxDiameter alone is a cap, not a declared aperture, so it does not
// enlarge the measured rim during search.
func SurfaceGaps(surfaces []types.Surface, gc *glass.Catalog, stopSurface int, epd float64) []SurfaceGap {
	pairs := SurfaceGapPairs(surfaces)
	out := make([]SurfaceGap, 0, len(pairs))
	for _, p := range pairs {
		if g, ok := SurfaceGapBetween(surfaces, p.Front, p.Back, p.Kind, gc, stopSurface, epd, surfaceGapSamples); ok {
			out = append(out, g)
		}
	}
	return out
}

// SurfaceGapBetween measures one pair over samples radial intervals from the
// vertex to the largest relevant clear-aperture / beam radius. The sagitta is
// the real surface profile clamped at each hemisphere radius (gapSag) so a
// surface whose curvature radius is smaller than the sampled height cannot
// report a false positive at its rim, and the minimum over the profile catches
// an interior crossing that the single rim point would miss.
func SurfaceGapBetween(surfaces []types.Surface, frontID, backID int, kind SurfaceGapKind, gc *glass.Catalog, stopSurface int, epd float64, samples int) (SurfaceGap, bool) {
	fi, bi := -1, -1
	for i := range surfaces {
		if surfaces[i].ID == frontID && fi < 0 {
			fi = i
		}
		if surfaces[i].ID == backID && bi < 0 {
			bi = i
		}
	}
	if fi < 0 || bi <= fi {
		return SurfaceGap{}, false
	}
	if samples <= 0 {
		samples = surfaceGapSamples
	}
	vertexGap := 0.0
	for i := fi; i < bi; i++ {
		vertexGap += surfaces[i].Thickness
	}
	front, back := &surfaces[fi], &surfaces[bi]

	// Shared clear-aperture rim. A pair with one undeclared diameter uses the
	// other's aperture (the only rim the document states); neither declared
	// leaves only the beam/pupil floor.
	rFront, rBack := gapRadius(front), gapRadius(back)
	rim := 0.0
	switch {
	case rFront > 0 && rBack > 0:
		rim = math.Min(rFront, rBack)
	case rFront > 0:
		rim = rFront
	case rBack > 0:
		rim = rBack
	}
	// Measure up to the declared/shared physical rim when the document states
	// one: the surface does not exist beyond its clear aperture, and a beam
	// wider than a fixed diameter is clipped, not crossed. Only a pair with no
	// declared or fit-computed aperture falls back to the prescribed beam
	// radius (same floor convention as the seed's edge gate). A fixed rim does
	// not move with the dynamic pupil, so the barrier cannot be satisfied at
	// one iterate's pupil and violated at the end-of-solve pupil.
	hmax := rim
	if hmax <= 0 {
		hmax = prescribedPupilRadius(surfaces, gc, stopSurface, epd)
	}

	best := vertexGap
	bestR := 0.0
	if hmax > 0 {
		for k := 1; k <= samples; k++ {
			r := hmax * float64(k) / float64(samples)
			g := vertexGap + gapSag(back, r) - gapSag(front, r)
			if g < best {
				best = g
				bestR = r
			}
		}
	}
	cross := gapCrossingRadius(front, back, vertexGap, hmax)
	return SurfaceGap{
		Front:       frontID,
		Back:        backID,
		Kind:        kind,
		Gap:         best,
		Radius:      bestR,
		VertexGap:   vertexGap,
		HMax:        hmax,
		CrossRadius: cross,
	}, true
}

// gapCrossingRadius returns the first radius in [0, hmax] where the axial
// separation between front and back reaches zero, or nil when they do not
// cross. The profile is sampled before bisection so a non-monotonic aspheric
// pair whose gap dips negative and recovers is still caught.
func gapCrossingRadius(front, back *types.Surface, vertexGap, hmax float64) *float64 {
	if hmax <= 0 {
		return nil
	}
	gapAt := func(r float64) float64 {
		return vertexGap + gapSag(back, r) - gapSag(front, r)
	}
	if gapAt(0) <= 0 {
		z := 0.0
		return &z
	}
	const samples = 64
	prevR := 0.0
	for k := 1; k <= samples; k++ {
		r := hmax * float64(k) / float64(samples)
		if gapAt(r) > 0 {
			prevR = r
			continue
		}
		lo, hi := prevR, r
		for iter := 0; iter < 60; iter++ {
			mid := 0.5 * (lo + hi)
			if gapAt(mid) > 0 {
				lo = mid
			} else {
				hi = mid
			}
		}
		cross := 0.5 * (lo + hi)
		return &cross
	}
	return nil
}

func gapRadius(s *types.Surface) float64 {
	switch {
	case s == nil:
		return 0
	case s.Diameter > 0:
		return s.Diameter / 2
	case s.ComputedDiameter > 0:
		return s.ComputedDiameter / 2
	default:
		return 0
	}
}

// gapSag is the surface's real sag profile (sphere, conic, polynomial,
// radial-polynomial and Zernike aspheres share surface.SagFunc) relative to
// its vertex. The base-sphere height is clamped to the hemisphere radius: a
// surface cannot extend beyond |R|, and evaluating past it would make the
// conic root NaN or produce a false positive at the rim.
func gapSag(s *types.Surface, r float64) float64 {
	if s == nil || r <= 0 {
		return 0
	}
	if rad := s.Radius(); rad != 0 {
		if absR := math.Abs(rad); r > absR {
			r = absR
		}
	}
	z := surface.SagAt(*s, r) - surface.SagAt(*s, 0)
	if math.IsNaN(z) || math.IsInf(z, 0) {
		return rimSag(s, r)
	}
	return z
}
