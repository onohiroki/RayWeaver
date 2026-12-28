package surface

import (
	"github.com/onohiroki/rayweaver/internal/raymath"
	"github.com/onohiroki/rayweaver/internal/types"
)

// SagFunc returns the sag function for a surface: its height-dependent
// deviation from the vertex plane along the optical axis.
func SagFunc(s types.Surface) func(h float64) float64 {
	switch s.Type {
	case types.AspherePolynomial:
		return func(h float64) float64 {
			return raymath.PolynomialAsphereSag(h, s.Radius(), s.Conic, s.Coefficients)
		}
	case types.RadialPolynomial:
		return func(h float64) float64 {
			return raymath.RadialPolynomialSag(h, s.Radius(), s.Conic, s.Coefficients)
		}
	case types.AsphereZernike:
		return func(h float64) float64 {
			return raymath.ZernikeAsphereSag(h, s.Radius(), s.Conic, s.Coefficients, s.NormRadius)
		}
	case types.PhaseFresnel:
		return func(h float64) float64 {
			return raymath.PolynomialAsphereSag(h, s.Radius(), s.Conic, s.Coefficients)
		}
	default:
		return func(h float64) float64 {
			return raymath.PolynomialAsphereSag(h, s.Radius(), s.Conic, nil)
		}
	}
}

// Normal returns the outward surface normal at point p.
func Normal(s types.Surface, p types.Vec3) types.Vec3 {
	switch s.Type {
	case types.AspherePolynomial, types.RadialPolynomial, types.AsphereZernike, types.PhaseFresnel:
		return raymath.AsphereNormal(p, SagFunc(s))
	default:
		if s.Radius() == 0 {
			return types.Vec3{Z: 1}
		}
		return raymath.SphereNormal(p, s.Radius())
	}
}

// Intersect returns the ray parameter t at which the ray (origin, dir)
// intersects the surface, or false on a miss.
func Intersect(s types.Surface, origin, dir types.Vec3) (float64, bool) {
	return IntersectWithMode(s, origin, dir, false)
}

// IntersectWithMode is Intersect with the optional surface-crossing relaxation
// used by optimisation traces (see raymath.IntersectSphereMode): when
// allowSurfaceCrossing is true the vertex-side cap may be returned with a
// negative t when the surface lies behind the ray.
func IntersectWithMode(s types.Surface, origin, dir types.Vec3, allowSurfaceCrossing bool) (float64, bool) {
	switch s.Type {
	case types.AspherePolynomial, types.RadialPolynomial, types.AsphereZernike, types.PhaseFresnel:
		return raymath.IntersectAsphereMode(origin, dir, SagFunc(s), s.Radius(), 50, 1e-12, allowSurfaceCrossing)
	default:
		return raymath.IntersectSphereMode(origin, dir, s.Radius(), allowSurfaceCrossing)
	}
}
