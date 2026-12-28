package dls

import (
	"math"

	"github.com/onohiroki/rayweaver/internal/types"
)

const (
	// DefaultSoftAperture is the default C¹ transition width of soft_spot_rms:
	// failure-side for aperture margins (mm) and threshold-side for TIR (rad)
	// and missed-surface (mm) margins.
	DefaultSoftAperture = 0.05
	// DefaultSoftProgressWeight is the default spot-radius penalty per unit
	// progress loss (mm) of soft_spot_rms.
	DefaultSoftProgressWeight = 0.05
	// softSpotEpsilonRadius regularises the spot RMS sqrt at σ=0 so the
	// derivative stays finite when every surviving ray lands on one point.
	softSpotEpsilonRadius = 1e-9 // mm
	// softSpotEpsilonWeight regularises the W_s denominators so a grid whose
	// rays all die (W_s → 0) has a continuous centroid/variance → 0 instead of
	// a jump from the limit of the tiny surviving distribution.
	softSpotEpsilonWeight = 1e-12
)

// SmoothStepMargin maps a signed clearance to a failure-side C¹ ramp for a
// condition whose continued path is continuous through the boundary (clear
// aperture): 1 for m >= 0 (the ray passes and keeps full weight),
// 0 for m <= -width, and 3u²−2u³ between with u = (m + width)/width. The
// ramp is C¹ at both ends, so a passing ray is never attenuated merely because
// it runs close to an aperture edge; only a ray that actually violates the
// condition fades out. width must be positive; a non-positive width degrades
// to the hard step.
func SmoothStepMargin(margin, width float64) float64 {
	if width <= 0 {
		if margin >= 0 {
			return 1
		}
		return 0
	}
	if margin >= 0 {
		return 1
	}
	u := (margin + width) / width
	if u <= 0 {
		return 0
	}
	if u >= 1 {
		return 1
	}
	return u * u * (3 - 2*u)
}

// smoothStepThreshold is the two-sided ramp for threshold conditions (TIR,
// missed surface) whose continued path jumps at the boundary: 0 for m <= 0,
// 1 for m >= width, and 3u²−2u³ between with u = m/width. It must vanish on
// both sides of the boundary so the objective stays continuous when the trace
// switches to the reflected/vertex-tangent branch. Good designs keep these
// margins far above width, giving factor 1.
func smoothStepThreshold(margin, width float64) float64 {
	if width <= 0 {
		if margin > 0 {
			return 1
		}
		return 0
	}
	u := margin / width
	if u <= 0 {
		return 0
	}
	if u >= 1 {
		return 1
	}
	return u * u * (3 - 2*u)
}

// surfaceSoftFactor is the product of the smooth through-factors of every
// failure condition recorded on one surface result. Aperture failures are
// weighted on the failure side only (their continued path is physical); TIR
// and missed-surface thresholds fade across both sides because the continued
// path is discontinuous at the boundary.
func surfaceSoftFactor(sr types.SurfaceResult, width float64) float64 {
	f := 1.0
	if sr.HasApertureMargin {
		f *= SmoothStepMargin(sr.ApertureMargin, width)
	}
	if sr.HasTIRMargin {
		f *= smoothStepThreshold(sr.TIRMargin, width)
	}
	if sr.HasMissMargin {
		f *= smoothStepThreshold(sr.MissMargin, width)
	}
	return f
}

// SoftRayMargin returns the smallest signed soft margin recorded on one
// soft-traced ray across all surfaces: aperture/miss margins in mm and
// TIR margins in rad, where a positive value is a pass, zero is the boundary
// and negative is a violation. ok is false when the ray recorded no such
// condition (it passed without a bounded aperture or interface margin).
func SoftRayMargin(results []types.SurfaceResult) (margin float64, ok bool) {
	best := math.Inf(1)
	consider := func(v float64) {
		if v < best {
			best = v
		}
	}
	for i := range results {
		sr := &results[i]
		if sr.HasApertureMargin {
			consider(sr.ApertureMargin)
			ok = true
		}
		if sr.HasTIRMargin {
			consider(sr.TIRMargin)
			ok = true
		}
		if sr.HasMissMargin {
			consider(sr.MissMargin)
			ok = true
		}
	}
	if !ok {
		return math.Inf(1), false
	}
	return best, true
}

// SoftSurvivalAndProgress reduces one soft-traced ray's per-surface results to
// its final survival weight S_i = Π_k s_k and its mean cumulative progress
//
//	ρ_i = (1/K) Σ_{k=1..K} Π_{j=1..k} s_j,
//
// over the non-object surfaces in trace order (K = number of such surfaces).
// A ray that clears every aperture and stays at least width above every
// TIR/miss threshold gives (1, 1); a ray that fails at surface m with
// zero factor keeps progress (m−1)/K, so a failure deep in the system is
// distinguishable from one at the first surface while remaining continuous as
// the surface factors change.
func SoftSurvivalAndProgress(results []types.SurfaceResult, width float64) (survival, progress float64) {
	cum := 1.0
	sum := 0.0
	k := 0
	for i := range results {
		sr := &results[i]
		if sr.SurfaceID == 0 {
			continue
		}
		cum *= surfaceSoftFactor(*sr, width)
		sum += cum
		k++
	}
	if k == 0 {
		return 1, 1
	}
	return cum, sum / float64(k)
}

// ComputeSoftSpotRMS returns the soft spot merit value (mm):
//
//	r_s + progressWeight · (1 − ρ̄)
//
// where r_s is the equal-weight (one vote per grid ray) RMS spot radius about
// the equal-weight centroid using the effective weights w_i' = S_i, and ρ̄ is
// the unweighted mean progress. Equal weights match plain spot_rms: once every
// ray passes (S_i = 1, ρ_i = 1) the value is exactly ComputeSpotRMS and the
// progress penalty is zero, so the soft surrogate reduces to the hard metric
// in the well-corrected regime. Failed rays keep a finite virtual image
// coordinate; as S_i → 0 their contribution to r_s vanishes smoothly, while the
// progress deficit keeps a fully clipped pupil from looking like a perfect
// zero spot. With progressWeight = 0 the term reduces to r_s alone.
//
// Returns 1e6 when the grid is empty so the evaluator maps it to the bounded
// degenerate penalty; a fully clipped non-empty grid returns the finite
// progress penalty (when progressWeight > 0) instead of that sentinel.
func ComputeSoftSpotRMS(points []IPoint, progressWeight float64) float64 {
	if len(points) == 0 {
		return 1e6
	}
	var wSurv, sumX, sumY, sumProg float64
	for i := range points {
		p := &points[i]
		survival, progress := 1.0, 1.0
		if p.Soft {
			survival, progress = p.SoftSurvival, p.SoftProgress
			if !p.OK {
				survival, progress = 0, 0
			}
		} else if !p.OK {
			survival, progress = 0, 0
		}
		if survival < 0 {
			survival = 0
		}
		if survival > 1 {
			survival = 1
		}
		if progress < 0 {
			progress = 0
		}
		if progress > 1 {
			progress = 1
		}
		wSurv += survival
		sumX += survival * p.X
		sumY += survival * p.Y
		sumProg += progress
	}
	progressBar := sumProg / float64(len(points))
	if wSurv <= 0 && progressWeight <= 0 {
		return 1e6
	}
	denom := wSurv + softSpotEpsilonWeight
	meanX := sumX / denom
	meanY := sumY / denom
	var varR float64
	for i := range points {
		p := &points[i]
		survival := 1.0
		if p.Soft {
			survival = p.SoftSurvival
			if !p.OK {
				survival = 0
			}
		} else if !p.OK {
			survival = 0
		}
		if survival <= 0 {
			continue
		}
		dx := p.X - meanX
		dy := p.Y - meanY
		varR += survival * (dx*dx + dy*dy)
	}
	varR /= denom
	return softSpotRadius(varR) + progressWeight*(1-progressBar)
}

// softSpotRadius regularises sqrt(varR) near zero while staying exactly equal
// to sqrt(varR) for any meaningful spot (varR >= ε²), so an all-passing grid
// matches ComputeSpotRMS bit-for-bit. Below ε² a quadratic C¹ continuation
// keeps the derivative finite when every ray lands on one point.
func softSpotRadius(varR float64) float64 {
	e := softSpotEpsilonRadius
	e2 := e * e
	if varR >= e2 {
		return math.Sqrt(varR)
	}
	u := varR / e2
	return e * (1.5*u - 0.5*u*u)
}
