package analysis

import (
	"math"

	"github.com/hiroki/rayweaver/internal/types"
)

// Color computes axial colour (paraxial focus shift) and lateral colour
// (chief-ray image-height shift) relative to the reference wavelength.
func Color(c Context) (*types.ColorAnalysis, error) {
	res := &types.ColorAnalysis{Reference: c.ReferenceWavelength}
	wls := c.wavelengths()
	hasRef := false
	for _, w := range wls {
		if math.Abs(w-c.ReferenceWavelength) < 1e-15 {
			hasRef = true
			break
		}
	}
	if !hasRef && c.ReferenceWavelength > 0 {
		wls = append([]float64{c.ReferenceWavelength}, wls...)
	}

	focus := make(map[float64]float64, len(wls))
	var refFocus float64
	for _, wl := range wls {
		pr := c.paraxialAt(wl)
		focus[wl] = pr.SecondPrincipalFocus
		if math.Abs(wl-c.ReferenceWavelength) < 1e-15 {
			refFocus = pr.SecondPrincipalFocus
		}
	}
	for _, wl := range wls {
		shift := focus[wl] - refFocus
		res.Axial = append(res.Axial, types.AxialColorSample{
			Wavelength: wl, FocusMM: focus[wl], ShiftMM: shift,
		})
		if math.Abs(shift) > math.Abs(res.MaxAxialShiftMM) {
			res.MaxAxialShiftMM = shift
		}
	}

	type chiefRow struct {
		angle  float64
		height float64
		ok     bool
	}
	heights := make(map[float64][]chiefRow, len(wls))
	for _, wl := range wls {
		rows := c.chiefs(c.Fields, wl, 1, false, types.GridPolar, nil, 0, 0)
		hs := make([]chiefRow, len(c.Fields))
		for i := range hs {
			hs[i].angle = c.Fields[i].Angle
			if i < len(rows) && rows[i].ChiefRayReached {
				x, y := chiefLocal(c, rows[i])
				hs[i].height = radial(x, y)
				hs[i].angle = rows[i].FieldAngle
				hs[i].ok = true
			}
		}
		heights[wl] = hs
	}
	ref := heights[c.ReferenceWavelength]
	for _, wl := range wls {
		hs := heights[wl]
		for i := range hs {
			if !hs[i].ok {
				continue
			}
			shift := math.NaN()
			if i < len(ref) && ref[i].ok {
				shift = hs[i].height - ref[i].height
			}
			res.Lateral = append(res.Lateral, types.LateralColorSample{
				FieldAngle: hs[i].angle, Wavelength: wl, ImageHeight: hs[i].height, ShiftMM: shift,
			})
			if !math.IsNaN(shift) && math.Abs(shift) > math.Abs(res.MaxLateralShiftMM) {
				res.MaxLateralShiftMM = shift
			}
		}
	}
	return res, nil
}
