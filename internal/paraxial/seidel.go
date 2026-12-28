package paraxial

import (
	"math"

	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/raymath"
	"github.com/onohiroki/rayweaver/internal/types"
)

type SeidelSurfaceTerm struct {
	SurfaceID   int
	Spherical   float64
	Coma        float64
	Astigmatism float64
	Petzval     float64
	Distortion  float64
}

// ComputeSeidelSurfaceTerms returns the signed third-order Seidel contribution
// of every surface plus their signed sum, evaluated at fieldAngleDeg and
// wavelength. Unlike ComputeSeidel (the optimiser-facing normalised sum), the
// per-surface terms keep their signs so cancellations remain visible.
func ComputeSeidelSurfaceTerms(surfaces []types.Surface, stopSurface int, fieldAngleDeg, wavelength float64, gc *glass.Catalog) ([]SeidelSurfaceTerm, SeidelSurfaceTerm) {
	nIndex := resolveIndices(surfaces, wavelength, gc)
	fieldSlope := math.Tan(raymath.DegToRad(fieldAngleDeg))
	margVerts, _ := traceForward(surfaces, nIndex, 1.0, 0.0)
	chiefVerts := traceChiefForwardThroughStop(surfaces, nIndex, stopSurface, fieldSlope)
	n := len(surfaces)
	if len(margVerts) < n {
		n = len(margVerts)
	}
	if len(chiefVerts) < n {
		n = len(chiefVerts)
	}
	var sum SeidelSurfaceTerm
	terms := make([]SeidelSurfaceTerm, 0, n)
	for i := 0; i < n; i++ {
		y, yp := margVerts[i].Y, chiefVerts[i].Y
		nBefore := 1.0
		if i > 0 {
			nBefore = nIndex[i-1]
		}
		nAfter := nIndex[i]
		if nAfter == 0 {
			nAfter = 1.0
		}
		uBefore, upBefore := 0.0, fieldSlope
		if i > 0 {
			uBefore = margVerts[i-1].U
			upBefore = chiefVerts[i-1].U
		}
		uAfter := margVerts[i].U
		cc := surfaces[i].Curvature
		A := nBefore * (y*cc + uBefore)
		Ap := nBefore * (yp*cc + upBefore)
		rNBefore, rNAfter := 1.0/nBefore, 1.0/nAfter
		deltaUN := uAfter*rNAfter - uBefore*rNBefore
		s1 := A * A * y * deltaUN
		s2 := A * Ap * y * deltaUN
		s3 := Ap * Ap * y * deltaUN
		H := nBefore * (y*upBefore - yp*uBefore)
		s4 := H * H * cc * (rNAfter - rNBefore)
		s5 := 0.0
		if math.Abs(A) > 1e-12 {
			s5 = (Ap / A) * (s3 + s4)
		}
		t := SeidelSurfaceTerm{SurfaceID: surfaces[i].ID, Spherical: s1, Coma: s2,
			Astigmatism: s3, Petzval: s4, Distortion: s5}
		terms = append(terms, t)
		sum.Spherical += s1
		sum.Coma += s2
		sum.Astigmatism += s3
		sum.Petzval += s4
		sum.Distortion += s5
	}
	return terms, sum
}

type SeidelCoefficients struct {
	Spherical   float64 `yaml:"spherical"`
	Coma        float64 `yaml:"coma"`
	Astigmatism float64 `yaml:"astigmatism"`
	Petzval     float64 `yaml:"petzval"`
	Distortion  float64 `yaml:"distortion"`
}

func traceChiefForward(surfaces []types.Surface, nIndex []float64, fieldSlope float64) []rayState {
	return traceChiefForwardFrom(surfaces, nIndex, 0, fieldSlope)
}

// traceChiefForwardThroughStop returns the paraxial chief ray for a field
// whose object-space slope is fieldSlope and which crosses the stop surface on
// the axis. Without a valid stop (0 or absent), it falls back to a ray launched
// from the axis at the first surface, preserving the stop-free convention.
func traceChiefForwardThroughStop(surfaces []types.Surface, nIndex []float64, stopSurface int, fieldSlope float64) []rayState {
	y0 := 0.0
	if stopSurface > 0 {
		stopIdx := -1
		for i := range surfaces {
			if surfaces[i].ID == stopSurface {
				stopIdx = i
				break
			}
		}
		if stopIdx >= 0 {
			vertsA, _ := traceForward(surfaces, nIndex, 1.0, 0.0)
			vertsB, _ := traceForward(surfaces, nIndex, 0.0, 1.0)
			if stopIdx < len(vertsA) && stopIdx < len(vertsB) {
				a := vertsA[stopIdx].Y
				b := vertsB[stopIdx].Y
				if math.Abs(a) > 1e-15 {
					y0 = -b * fieldSlope / a
				}
			}
		}
	}
	return traceChiefForwardFrom(surfaces, nIndex, y0, fieldSlope)
}

func traceChiefForwardFrom(surfaces []types.Surface, nIndex []float64, y0, fieldSlope float64) []rayState {
	vertices := make([]rayState, 0, len(surfaces))
	z := 0.0
	y, u := y0, fieldSlope
	for i := 0; i < len(surfaces); i++ {
		nBefore := 1.0
		if i > 0 {
			nBefore = nIndex[i-1]
		}
		nAfter := nIndex[i]

		R := surfaces[i].ParaxialRadius
		if surfaces[i].Type == types.ThinLens {
			u = paraxialThinLens(surfaces[i], nBefore, nAfter, y, u, false)
		} else if R != 0 {
			phi := (nAfter - nBefore) / R
			u = (nBefore*u - y*phi) / nAfter
		}
		// Store state at this surface (height at surface, angle after refraction)
		vertices = append(vertices, rayState{Z: z, Y: y, U: u})
		y = y + surfaces[i].Thickness*u
		z += surfaces[i].Thickness
	}
	return vertices
}

func ComputeSeidel(surfaces []types.Surface, stopSurface int, fieldAngleDeg float64, wavelength float64, gc *glass.Catalog) SeidelCoefficients {
	nIndex := resolveIndices(surfaces, wavelength, gc)

	fieldSlope := math.Tan(raymath.DegToRad(fieldAngleDeg))

	margVerts, _ := traceForward(surfaces, nIndex, 1.0, 0.0)
	chiefVerts := traceChiefForwardThroughStop(surfaces, nIndex, stopSurface, fieldSlope)

	n := len(surfaces)
	if len(margVerts) < n {
		n = len(margVerts)
	}
	if len(chiefVerts) < n {
		n = len(chiefVerts)
	}

	var S1, S2, S3, S4, S5 float64

	for i := 0; i < n; i++ {
		y := margVerts[i].Y
		yp := chiefVerts[i].Y

		nBefore := 1.0
		if i > 0 {
			nBefore = nIndex[i-1]
		}
		nAfter := nIndex[i]
		if nAfter == 0 {
			nAfter = 1.0
		}

		uBefore := 0.0
		upBefore := fieldSlope
		if i > 0 {
			uBefore = margVerts[i-1].U
			upBefore = chiefVerts[i-1].U
		}

		uAfter := margVerts[i].U

		c := surfaces[i].Curvature

		A := nBefore * (y*c + uBefore)
		Ap := nBefore * (yp*c + upBefore)

		rNBefore := 1.0 / nBefore
		rNAfter := 1.0 / nAfter
		deltaUN := uAfter*rNAfter - uBefore*rNBefore

		s1 := A * A * y * deltaUN
		s2 := A * Ap * y * deltaUN
		s3 := Ap * Ap * y * deltaUN

		H := nBefore * (y*upBefore - yp*uBefore)
		s4 := H * H * c * (rNAfter - rNBefore)

		// Distortion (S5): per-surface contribution (Ap/A)*(S3 + S4).
		// A == 0 (normal incidence of the marginal ray) is a degenerate case;
		// skip the surface to avoid a division by zero.
		var s5 float64
		if math.Abs(A) > 1e-12 {
			s5 = (Ap / A) * (s3 + s4)
		}

		S1 += s1
		S2 += s2
		S3 += s3
		S4 += s4
		S5 += s5
	}

	// Standard ZEMAX sign convention: positive coefficients.
	// S5 (distortion) keeps its sign since barrel/pincushion is meaningful.
	if S1 < 0 {
		S1 = -S1
	}
	if S2 < 0 {
		S2 = -S2
	}
	if S3 < 0 {
		S3 = -S3
	}
	if S4 < 0 {
		S4 = -S4
	}

	return SeidelCoefficients{
		Spherical:   S1,
		Coma:        S2,
		Astigmatism: S3,
		Petzval:     S4,
		Distortion:  S5,
	}
}
