package surface

import (
	"github.com/onohiroki/rayweaver/internal/raymath"
	"github.com/onohiroki/rayweaver/internal/types"
)

// frameRotation accumulates the frame-bending rotations of a surface's decenter
// steps: those with scope frame or both change the beam frame for the surfaces
// following this one. Scope-surface steps leave the frame untouched. A fold
// mirror's own fold is one such step (tilt [0,180,0] with scope: both), so the
// frame rotation here is what the fold walk multiplies into the running frame.
func frameRotation(s types.Surface) types.Mat4 {
	m := types.NewIdentity()
	for _, d := range s.Decenter {
		if !d.Scope.Bends() {
			continue
		}
		rx := types.NewRotationX(raymath.DegToRad(d.Tilt.X))
		ry := types.NewRotationY(raymath.DegToRad(d.Tilt.Y))
		rz := types.NewRotationZ(raymath.DegToRad(d.Tilt.Z))
		m = m.Multiply(rx).Multiply(ry).Multiply(rz)
	}
	return m
}

func Precompute(surfaces []types.Surface) {
	if !bendsFrame(surfaces) {
		// A straight axis: every frame transform is a plain translation, so the
		// vertex Z is a prefix sum of the thicknesses. This is the ordinary
		// camera lens and by far the hottest path here (the seed's first-order
		// repair precomputes the whole layout dozens of times per sample).
		z := 0.0
		for i := range surfaces {
			s := &surfaces[i]
			s.LocalToGlobal = types.NewTranslation(types.Vec3{Z: z})
			s.GlobalToLocal = types.NewTranslation(types.Vec3{Z: -z})
			s.PhysicalZ = z
			precomputeRadius(s)
			z += s.Thickness
		}
		return
	}

	frameOrigin := 0.0
	frameRot := types.NewIdentity()
	currentZ := 0.0

	for i := range surfaces {
		s := &surfaces[i]

		local := raymath.ComputeDecenterTransform(s.Decenter)
		lt := types.NewTranslation(types.Vec3{Z: frameOrigin}).
			Multiply(frameRot).
			Multiply(types.NewTranslation(types.Vec3{Z: currentZ})).
			Multiply(local)
		s.LocalToGlobal = lt
		s.GlobalToLocal = lt.Inverse()
		s.PhysicalZ = lt.MultiplyPoint(types.Vec3{}).Z

		precomputeRadius(s)

		if s.Bends() {
			frameOrigin = s.PhysicalZ
			frameRot = frameRot.Multiply(frameRotation(*s))
			currentZ = s.Thickness
		} else {
			currentZ += s.Thickness
		}
	}
}

// SetCurvature writes a surface's curvature and keeps the derived paraxial
// radius consistent, so an existing layout can be re-evaluated after a
// curvature step without a full Precompute. The paraxial trace reads
// ParaxialRadius, not Curvature: a curvature written alone would be ignored.
func SetCurvature(s *types.Surface, c float64) {
	s.Curvature = c
	if c == 0 {
		s.ParaxialRadius = 0
		return
	}
	switch s.Type {
	case types.PhaseFresnel:
		if len(s.Coefficients) == 0 {
			if c != 0 {
				s.ParaxialRadius = s.Radius()
			} else {
				s.ParaxialRadius = 0
			}
		} else {
			sagFunc := func(h float64) float64 {
				return raymath.PolynomialAsphereSag(h, s.Radius(), s.Conic, s.Coefficients)
			}
			curvature := raymath.ComputeParaxialCurvature(sagFunc)
			if curvature != 0 {
				s.ParaxialRadius = 1.0 / curvature
			} else {
				s.ParaxialRadius = 0
			}
		}
	default:
		s.ParaxialRadius = raymath.SphereParaxialRadius(s.Radius(), s.Coefficients)
	}
}

// precomputeRadius sets the surface's paraxial radius from its type and shape.
func precomputeRadius(s *types.Surface) {
	switch s.Type {
	case types.Sphere:
		if s.Curvature != 0 {
			s.ParaxialRadius = raymath.SphereParaxialRadius(s.Radius(), s.Coefficients)
		} else {
			s.ParaxialRadius = 0
		}
	case types.AspherePolynomial:
		sagFunc := func(h float64) float64 {
			return raymath.PolynomialAsphereSag(h, s.Radius(), s.Conic, s.Coefficients)
		}
		curvature := raymath.ComputeParaxialCurvature(sagFunc)
		if curvature != 0 {
			s.ParaxialRadius = 1.0 / curvature
		} else {
			s.ParaxialRadius = 0
		}
	case types.RadialPolynomial:
		sagFunc := func(h float64) float64 {
			return raymath.RadialPolynomialSag(h, s.Radius(), s.Conic, s.Coefficients)
		}
		curvature := raymath.ComputeParaxialCurvature(sagFunc)
		if curvature != 0 {
			s.ParaxialRadius = 1.0 / curvature
		} else {
			s.ParaxialRadius = 0
		}
	case types.ThinLens:
		// A thin lens has no curvature; its power is applied directly by the
		// paraxial and real ray traces.
		s.ParaxialRadius = 0
	case types.AsphereZernike:
		sagFunc := func(h float64) float64 {
			return raymath.ZernikeAsphereSag(h, s.Radius(), s.Conic, s.Coefficients, s.NormRadius)
		}
		curvature := raymath.ComputeParaxialCurvature(sagFunc)
		if curvature != 0 {
			s.ParaxialRadius = 1.0 / curvature
		} else {
			s.ParaxialRadius = 0
		}
	case types.PhaseFresnel:
		if len(s.Coefficients) == 0 {
			if s.Curvature != 0 {
				s.ParaxialRadius = s.Radius()
			} else {
				s.ParaxialRadius = 0
			}
		} else {
			sagFunc := func(h float64) float64 {
				return raymath.PolynomialAsphereSag(h, s.Radius(), s.Conic, s.Coefficients)
			}
			curvature := raymath.ComputeParaxialCurvature(sagFunc)
			if curvature != 0 {
				s.ParaxialRadius = 1.0 / curvature
			} else {
				s.ParaxialRadius = 0
			}
		}
	}
}

// bendsFrame reports whether any surface deviates from a straight axis: a
// decenter step (surface or frame scope) or a fold mirror. Without one, every
// transform is a translation and the fold walk collapses to a prefix sum.
func bendsFrame(surfaces []types.Surface) bool {
	for i := range surfaces {
		if len(surfaces[i].Decenter) > 0 || surfaces[i].Bends() {
			return true
		}
	}
	return false
}

// PhysicalZ returns the folded physical vertex Z of every surface, using the
// same fold walk as Precompute. It is self-contained and does not require
// Precompute to have run.
func PhysicalZ(surfaces []types.Surface) []float64 {
	z := make([]float64, len(surfaces))
	PhysicalZInto(surfaces, z)
	return z
}

// PhysicalZInto writes the folded physical vertex Z of every surface into dst
// (len(dst) must equal len(surfaces)). A repair loop re-traces one layout
// thousands of times, so the z column must be reusable instead of allocated per
// trial.
func PhysicalZInto(surfaces []types.Surface, z []float64) {
	if len(z) != len(surfaces) {
		return
	}
	if !bendsFrame(surfaces) {
		t := 0.0
		for i := range surfaces {
			z[i] = t
			t += surfaces[i].Thickness
		}
		return
	}
	frameOrigin := 0.0
	frameRot := types.NewIdentity()
	currentZ := 0.0

	for i := range surfaces {
		s := &surfaces[i]

		local := raymath.ComputeDecenterTransform(s.Decenter)
		computed := types.NewTranslation(types.Vec3{Z: frameOrigin}).
			Multiply(frameRot).
			Multiply(types.NewTranslation(types.Vec3{Z: currentZ})).
			Multiply(local)
		z[i] = computed.MultiplyPoint(types.Vec3{}).Z

		if s.Bends() {
			frameOrigin = z[i]
			frameRot = frameRot.Multiply(frameRotation(*s))
			currentZ = s.Thickness
		} else {
			currentZ += s.Thickness
		}
	}
}
