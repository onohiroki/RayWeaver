package dls

import (
	"math"

	"github.com/hiroki/rayweaver/internal/types"
)

const (
	// DefaultSoftAperture is the default smoothstep transition width of
	// soft_spot_rms (mm for aperture/glass/miss margins, rad for TIR margins).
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

// SmoothStepMargin maps a signed margin to a one-sided C¹ ramp: 0 for m <= 0
// (on or beyond the failure boundary), 1 for m >= width, and 3u²−2u³ between.
// width must be positive; a non-positive width degrades to the hard step.
func SmoothStepMargin(margin, width float64) float64 {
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
// failure condition recorded on one surface result.
func surfaceSoftFactor(sr types.SurfaceResult, width float64) float64 {
	f := 1.0
	if sr.HasApertureMargin {
		f *= SmoothStepMargin(sr.ApertureMargin, width)
	}
	if sr.HasTIRMargin {
		f *= SmoothStepMargin(sr.TIRMargin, width)
	}
	if sr.HasGlassPathMargin {
		f *= SmoothStepMargin(sr.GlassPathMargin, width)
	}
	if sr.HasMissMargin {
		f *= SmoothStepMargin(sr.MissMargin, width)
	}
	return f
}

// SoftSurvivalAndProgress reduces one soft-traced ray's per-surface results to
// its final survival weight S_i = Π_k s_k and its mean cumulative progress
//
//	ρ_i = (1/K) Σ_{k=1..K} Π_{j=1..k} s_j,
//
// over the non-object surfaces in trace order (K = number of such surfaces).
// A ray that clears every surface gives (1, 1); a ray that fails at surface m
// with zero factor keeps progress (m−1)/K, so a failure deep in the system is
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
// where r_s is the flux-weighted RMS spot radius about the flux-weighted
// centroid using the effective weights w_i' = Area_i × Intensity_i × S_i, and
// ρ̄ is the base-weight mean progress. Failed rays keep a finite virtual image
// coordinate; as S_i → 0 their contribution to r_s vanishes smoothly, while the
// progress deficit keeps a fully clipped pupil from looking like a perfect
// zero spot. With progressWeight = 0 the term reduces to r_s alone.
//
// Returns 1e6 when the grid is empty or has no positive nominal weight so the
// evaluator maps it to the bounded degenerate penalty; a fully clipped grid
// with positive nominal weight returns the finite progress penalty (when
// progressWeight > 0) instead of that sentinel.
func ComputeSoftSpotRMS(points []IPoint, progressWeight float64) float64 {
	if len(points) == 0 {
		return 1e6
	}
	var wNom, wSurv, sumX, sumY, sumProg float64
	for i := range points {
		p := &points[i]
		w := pointWeight(*p)
		if w <= 0 {
			continue
		}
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
		wNom += w
		wSurv += w * survival
		sumX += w * survival * p.X
		sumY += w * survival * p.Y
		sumProg += w * progress
	}
	if wNom <= 0 {
		return 1e6
	}
	progressBar := sumProg / wNom
	if wSurv <= 0 && progressWeight <= 0 {
		return 1e6
	}
	denom := wSurv + softSpotEpsilonWeight
	meanX := sumX / denom
	meanY := sumY / denom
	var varR float64
	for i := range points {
		p := &points[i]
		w := pointWeight(*p)
		if w <= 0 {
			continue
		}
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
		varR += w * survival * (dx*dx + dy*dy)
	}
	varR /= denom
	r := math.Sqrt(varR+softSpotEpsilonRadius*softSpotEpsilonRadius) - softSpotEpsilonRadius
	return r + progressWeight*(1-progressBar)
}
