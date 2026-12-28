package surface

import (
	"math"

	"github.com/onohiroki/rayweaver/internal/types"
)

// EffectivePhaseNormRadius returns the normalisation radius the trace uses for
// a phase_fresnel surface: NormRadius when positive, else half the reported
// clear diameter when present, else 1 (unnormalised).
func EffectivePhaseNormRadius(s types.Surface) float64 {
	if s.NormRadius > 0 {
		return s.NormRadius
	}
	if d := s.ReportDiameter(); d > 0 {
		return d / 2
	}
	return 1
}

// RadialPhase evaluates the rotationally symmetric phase function:
//
//	φ(r) = Σ coeffs[i] * (r / normR)^(2i+2)   [rad]
//
// If normR ≤ 0 it defaults to 1 (no normalisation).
func RadialPhase(r float64, coeffs []float64, normR float64) float64 {
	if len(coeffs) == 0 {
		return 0
	}
	if normR <= 0 {
		normR = 1
	}
	rho := r / normR
	var phi float64
	rhoPow := rho * rho // ρ²
	for _, c := range coeffs {
		phi += c * rhoPow
		rhoPow *= rho * rho // next even power
	}
	return phi
}

// RadialPhaseGradient evaluates dφ/dr of the rotationally symmetric phase:
//
//	dφ/dr = Σ coeffs[i] * (2i+2) * r^(2i+1) / normR^(2i+2)
//
// Returns 0 at r = 0 (symmetry).
func RadialPhaseGradient(r float64, coeffs []float64, normR float64) float64 {
	if len(coeffs) == 0 || r == 0 {
		return 0
	}
	if normR <= 0 {
		normR = 1
	}
	rho := r / normR
	var dphi float64
	rhoPow := rho // ρ^1
	power := 2.0  // exponent coefficient (2i+2) starts at 2
	for _, c := range coeffs {
		dphi += c * power * rhoPow
		rhoPow *= rho * rho // next odd power of ρ
		power += 2
	}
	return dphi / normR
}

// DiffractionEfficiency computes the scalar diffraction efficiency for
// order m of a kinoform/blazed grating:
//
//	η = sinc²( m · (1 − λ₀/λ) )
//
// At the design wavelength (λ = λ₀) this gives η = 1 for m = 1.
// The formula is independent of the local phase gradient and incidence
// angle, capturing the dominant chromatic rolloff of a kinoform.
func DiffractionEfficiency(lambda, lambda0, thetaInc, dPhiDr float64, order int) float64 {
	if lambda <= 0 || lambda0 <= 0 {
		return 1
	}
	x := float64(order) * (1 - lambda0/lambda)
	if math.Abs(x) < 1e-12 {
		return 1
	}
	sinc := math.Sin(math.Pi*x) / (math.Pi * x)
	return sinc * sinc
}

// PhaseDeflection applies the grating equation to compute the outgoing ray
// direction after diffraction at a kinoform surface.  The phase gradient is
// radial, so only the transverse (x,y) components of the direction change:
//
//	d_out = d_in − (λ / 2π) · (dφ/dr) · t̂
//
// where t̂ = (d_in.x, d_in.y, 0) / r is the radial unit vector in the
// surface plane.
func PhaseDeflection(dIn types.Vec3, r, dPhiDr, lambda float64, order int) types.Vec3 {
	if r == 0 || dPhiDr == 0 || lambda == 0 {
		return dIn
	}
	factor := -lambda * float64(order) * dPhiDr / (2 * math.Pi)
	return types.Vec3{
		X: dIn.X + factor*dIn.X/r,
		Y: dIn.Y + factor*dIn.Y/r,
		Z: dIn.Z,
	}
}

// PhaseDeflectionAt applies the grating equation to compute the outgoing ray
// direction after diffraction at a kinoform surface located at local (x, y).
// The phase gradient is radial, so the deflection is along the transverse
// radial unit vector at the hit point:
//
//	d_out = d_in − (λ / 2π) · order · (dφ/dr) · r̂
//
// The returned direction is not normalised; the trace normalises it.
func PhaseDeflectionAt(dIn types.Vec3, x, y, dPhiDr, lambda float64, order int) types.Vec3 {
	r := math.Hypot(x, y)
	if r == 0 || dPhiDr == 0 || lambda == 0 {
		return dIn
	}
	factor := -lambda * float64(order) * dPhiDr / (2 * math.Pi)
	return types.Vec3{
		X: dIn.X + factor*x/r,
		Y: dIn.Y + factor*y/r,
		Z: dIn.Z,
	}
}

// PhaseDeflectionAtNormal applies the exact grating phase relation at a hit
// point on a surface whose local normal is normal. Phase profile terms are in
// radians, dPhiDr is the radial phase derivative dφ/dr, lambda is the ray
// wavelength and order the diffraction order. The returned direction is
// normalised. For a plane normal this matches RayOptics' DiffractiveElement
// radial_phase_fct trace (including its quadratic normal component).
func PhaseDeflectionAtNormal(dIn, hit, normal types.Vec3, dPhiDr, lambda float64, order int) types.Vec3 {
	r := math.Hypot(hit.X, hit.Y)
	if r == 0 || dPhiDr == 0 || lambda == 0 || order == 0 {
		return dIn
	}
	if n := normal.Length(); n > 0 {
		normal = normal.Scale(1 / n)
	} else {
		normal = types.Vec3{Z: 1}
	}
	// T is the tangential wavevector kick order·μ·∇dW, expressed using the
	// RayWeaver phase gradient (φ = -(2π/ref_wl)·dW).
	kick := -lambda * float64(order) * dPhiDr / (2 * math.Pi)
	t := types.Vec3{X: kick * hit.X / r, Y: kick * hit.Y / r}
	dIn = dIn.Normalize()
	b := dIn.Dot(normal) + t.Dot(normal)
	c := dIn.Dot(t) + t.Dot(t)/(2*float64(order*order))
	disc := b*b - 2*c
	if disc < 0 || math.IsNaN(disc) {
		return dIn
	}
	zDir := 1.0
	if dIn.Z < 0 {
		zDir = -1.0
	}
	q := -b + zDir*math.Sqrt(disc)
	out := types.Vec3{
		X: dIn.X + t.X + q*normal.X,
		Y: dIn.Y + t.Y + q*normal.Y,
		Z: dIn.Z + t.Z + q*normal.Z,
	}
	if n := out.Length(); n > 0 && !math.IsNaN(n) {
		return out.Scale(1 / n)
	}
	return dIn
}

// PhaseOPL returns the optical-path-length contribution of a diffractive
// surface for a given diffraction order:
//
//	OPL = m · φ(r) / (2π)
func PhaseOPL(r float64, coeffs []float64, normR float64, order int) float64 {
	phi := RadialPhase(r, coeffs, normR)
	return float64(order) * phi / (2 * math.Pi)
}

// OPDToPhase converts a CODE V HCO coefficient (OPD in mm at λ₀) to radians:
//
//	rad = OPD_mm × 2π / λ₀_mm
func OPDToPhase(cOPD, lambda0MM float64) float64 {
	if lambda0MM <= 0 {
		return cOPD
	}
	return cOPD * 2 * math.Pi / lambda0MM
}

// PhaseToOPD converts radians to a CODE V HCO coefficient (OPD in mm):
//
//	OPD_mm = rad × λ₀_mm / 2π
func PhaseToOPD(cRad, lambda0MM float64) float64 {
	if lambda0MM <= 0 {
		return cRad
	}
	return cRad * lambda0MM / (2 * math.Pi)
}
