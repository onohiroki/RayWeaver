package dls

import "math"

// ComputeCumulantMTF returns the second-cumulant log-loss of the geometric
// MTF for the sagittal and tangential axes at frequency freqLPmm:
//
//	L_u = 2π² ν² σ_u²
//
// where σ_s² / σ_t² are the flux-weighted variances of the image-plane X / Y
// intercepts about the flux-weighted centroid, with the same ray weights
// (Area × Intensity) as ComputeGeometricMTF. Truncating the log-characteristic
// function after the second cumulant leaves the MTF of a Gaussian spot with the
// same directional variance: exp(-L_u). That surrogate is smooth and strictly
// monotone in σ_u², avoiding the zeros, sidelobes and sampling oscillations of
// the direct complex sum at large aberrations.
//
// It is a small-phase approximation of ComputeGeometricMTF (the κ₄ term is
// dropped), so it is a merit surrogate, not a replacement for the exact value.
//
// Returns ok=false when freqLPmm is not positive or no ray has positive weight.
func ComputeCumulantMTF(points []IPoint, freqLPmm float64) (sagLoss, tanLoss float64, ok bool) {
	if !(freqLPmm > 0) || math.IsInf(freqLPmm, 0) {
		return 0, 0, false
	}

	var total, sumX, sumY float64
	for _, p := range points {
		if !p.OK {
			continue
		}
		w := p.Area * p.Intensity
		if w <= 0 {
			continue
		}
		total += w
		sumX += w * p.X
		sumY += w * p.Y
	}
	if total <= 0 {
		return 0, 0, false
	}
	meanX := sumX / total
	meanY := sumY / total

	var varX, varY float64
	for _, p := range points {
		if !p.OK {
			continue
		}
		w := p.Area * p.Intensity
		if w <= 0 {
			continue
		}
		dx := p.X - meanX
		dy := p.Y - meanY
		varX += w * dx * dx
		varY += w * dy * dy
	}
	varX /= total
	varY /= total

	// 2π²ν² is the second-cumulant coefficient of |E[e^{-i2πνx}]|.
	a := 2 * math.Pi * math.Pi * freqLPmm * freqLPmm
	sagLoss = a * varX
	tanLoss = a * varY
	if math.IsNaN(sagLoss) || math.IsInf(sagLoss, 0) || math.IsNaN(tanLoss) || math.IsInf(tanLoss, 0) {
		return 0, 0, false
	}
	return sagLoss, tanLoss, true
}
