package analysis

import (
	"math"

	"github.com/onohiroki/rayweaver/internal/paraxial"
	"github.com/onohiroki/rayweaver/internal/types"
)

// Seidel computes signed per-surface third-order coefficients and their sum.
func Seidel(c Context, fieldAngle, wavelength float64) (*types.SeidelAnalysis, error) {
	if wavelength <= 0 {
		wavelength = c.ReferenceWavelength
	}
	terms, sum := paraxial.ComputeSeidelSurfaceTerms(c.System.Surfaces, c.System.StopSurface, fieldAngle, wavelength, c.Glass)
	out := &types.SeidelAnalysis{FieldAngle: fieldAngle, Wavelength: wavelength}
	for _, t := range terms {
		out.Surfaces = append(out.Surfaces, types.SeidelSurfaceTerm{
			SurfaceID: t.SurfaceID, Spherical: t.Spherical, Coma: t.Coma,
			Astigmatism: t.Astigmatism, Petzval: t.Petzval, Distortion: t.Distortion,
		})
	}
	out.Sum = types.SeidelTerm{Spherical: sum.Spherical, Coma: sum.Coma,
		Astigmatism: sum.Astigmatism, Petzval: sum.Petzval, Distortion: sum.Distortion}
	return out, nil
}

// MaxFieldAngle is the largest declared field angle, used as the default
// Seidel evaluation field.
func MaxFieldAngle(fields []types.FieldDef) float64 {
	m := 0.0
	for _, f := range fields {
		if math.Abs(f.Angle) > math.Abs(m) {
			m = f.Angle
		}
	}
	return m
}
