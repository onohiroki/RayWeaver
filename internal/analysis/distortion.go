package analysis

import (
	"fmt"
	"math"
	"strconv"

	"github.com/onohiroki/rayweaver/internal/paraxial"
	"github.com/onohiroki/rayweaver/internal/raymath"
	"github.com/onohiroki/rayweaver/internal/types"
)

// DistortionOptions controls the real-chief vs paraxial-ideal comparison.
type DistortionOptions struct {
	Projection string // "f-tan" (default) or "f-theta"
	Aspect     string // TV field aspect, default "3:2"
	Grid       bool   // include a rectangular distortion grid
	GridN      int    // grid divisions per axis (default 11)
}

// Distortion computes optical distortion for every declared field and
// wavelength, plus SMIA/traditional TV distortion on a rectangular field.
func Distortion(c Context, opts DistortionOptions) (*types.DistortionAnalysis, error) {
	if len(c.Fields) == 0 {
		return nil, fmt.Errorf("distortion: no fields to analyse")
	}
	if opts.Projection == "" {
		opts.Projection = "f-tan"
	}
	if opts.Aspect == "" {
		opts.Aspect = "3:2"
	}
	res := &types.DistortionAnalysis{Projection: opts.Projection, Aspect: opts.Aspect}

	maxAngle := 0.0
	for _, f := range c.Fields {
		if math.Abs(f.Angle) > maxAngle {
			maxAngle = math.Abs(f.Angle)
		}
	}

	for _, wl := range c.wavelengths() {
		// The ideal height is the paraxial reference at this same wavelength:
		// using the reference wavelength's scale here would fold lateral colour
		// into distortion and fan the curves apart sharply near the axis.
		scale, haveScale := paraxial.ChiefImageHeightSlope(c.System.Surfaces, c.System.StopSurface, wl, c.Glass)
		if !haveScale || math.Abs(scale) < 1e-15 {
			scale = c.paraxialAt(wl).FocalLength
		}
		scale = math.Abs(scale)
		rows := c.chiefs(c.Fields, wl, 1, false, types.GridPolar, nil, 0, 0)
		if len(rows) != len(c.Fields) {
			continue
		}
		for i, r := range rows {
			if !r.ChiefRayReached || !r.FieldSolution.Resolved {
				continue
			}
			x, y := chiefLocal(c, r)
			real := radial(x, y)
			angle := math.Abs(r.FieldAngle)
			var ideal float64
			if opts.Projection == "f-theta" {
				ideal = scale * raymath.DegToRad(angle)
			} else {
				ideal = scale * math.Tan(raymath.DegToRad(angle))
			}
			pct := 0.0
			if ideal != 0 {
				pct = 100 * (real - ideal) / ideal
			}
			res.Fields = append(res.Fields, types.DistortionSample{
				FieldAngle: r.FieldAngle, Wavelength: wl,
				ImageHeight: real, IdealHeight: ideal, DistortionPercent: pct,
			})
			if math.Abs(pct) > math.Abs(res.MaxPercent) {
				res.MaxPercent = pct
				res.MaxFieldAngle = r.FieldAngle
			}
			_ = i
		}
	}

	if maxAngle > 0 && len(res.Fields) > 0 {
		if tv := c.tvDistortion(opts.Aspect, maxAngle, opts.Projection); tv != nil {
			res.TV = tv
		}
		if opts.Grid {
			n := opts.GridN
			if n < 3 {
				n = 11
			}
			gridScale, ok := paraxial.ChiefImageHeightSlope(c.System.Surfaces, c.System.StopSurface, c.ReferenceWavelength, c.Glass)
			if !ok || math.Abs(gridScale) < 1e-15 {
				gridScale = c.paraxialAt(c.ReferenceWavelength).FocalLength
			}
			res.Grid = c.distortionGrid(opts.Aspect, maxAngle, opts.Projection, math.Abs(gridScale), n)
		}
	}
	if len(res.Fields) == 0 {
		// An empty table is not a valid distortion measurement: every field
		// or every wavelength was skipped (typically the chief ray did not
		// reach the reference surface). Returning success here used to ship
		// `fields: []` with no warning.
		return nil, fmt.Errorf("distortion: no field could be evaluated (%d field(s) x %d wavelength(s): no chief ray reached the reference surface; check chief.pass_through / --pass-through and the chief-ray definition)",
			len(c.Fields), len(c.wavelengths()))
	}
	return res, nil
}

func rectFieldDef(sx, sy, maxAngle float64, projection string) types.FieldDef {
	theta := raymath.DegToRad(maxAngle)
	var tx, ty float64
	if projection == "f-theta" {
		tx, ty = sx*theta, sy*theta
	} else {
		tx, ty = sx*math.Tan(theta), sy*math.Tan(theta)
	}
	mag := math.Hypot(tx, ty)
	dir := []float64{0, 1}
	if mag > 1e-15 {
		dir = []float64{tx / mag, ty / mag}
	}
	return types.FieldDef{Angle: raymath.RadToDeg(math.Atan(mag)), Direction: dir}
}

func (c Context) distortionGrid(aspect string, maxAngle float64, projection string, scale float64, n int) []types.DistortionGridPoint {
	w, h, ok := parseAspect(aspect)
	if !ok {
		return nil
	}
	diag := math.Hypot(w, h)
	xn, yn := w/diag, h/diag
	fields := make([]types.FieldDef, 0, n*n)
	ideal := make([]types.DistortionGridPoint, 0, n*n)
	for iy := 0; iy < n; iy++ {
		sy := yn * (-1 + 2*float64(iy)/float64(n-1))
		for ix := 0; ix < n; ix++ {
			sx := xn * (-1 + 2*float64(ix)/float64(n-1))
			fields = append(fields, rectFieldDef(sx, sy, maxAngle, projection))
			var idealX, idealY float64
			if projection == "f-theta" {
				theta := raymath.DegToRad(maxAngle)
				idealX, idealY = scale*sx*theta, scale*sy*theta
			} else {
				tan := math.Tan(raymath.DegToRad(maxAngle))
				idealX, idealY = scale*sx*tan, scale*sy*tan
			}
			ideal = append(ideal, types.DistortionGridPoint{IdealX: idealX, IdealY: idealY})
		}
	}
	rows := c.chiefs(fields, c.ReferenceWavelength, 1, false, types.GridPolar, nil, 0, 0)
	if len(rows) != len(fields) {
		return nil
	}
	for i, r := range rows {
		if !r.ChiefRayReached {
			ideal[i].RealX = math.NaN()
			ideal[i].RealY = math.NaN()
			continue
		}
		x, y := chiefLocal(c, r)
		ideal[i].RealX, ideal[i].RealY = x, y
	}
	return ideal
}

func (c Context) tvDistortion(aspect string, maxAngle float64, projection string) *types.TVDistortion {
	w, h, ok := parseAspect(aspect)
	if !ok {
		return nil
	}
	diag := math.Hypot(w, h)
	if diag == 0 {
		return nil
	}
	xn, yn := w/diag, h/diag
	theta := raymath.DegToRad(maxAngle)
	// Build six field definitions on the rectangular frame: top/bottom centre
	// and the four corners. f-tan maps a rectangular object grid; f-theta uses
	// the angle coordinates directly.
	fieldFromXY := func(tx, ty float64) types.FieldDef {
		if projection == "f-theta" {
			tx, ty = tx*theta, ty*theta
		} else {
			tx, ty = tx*math.Tan(theta), ty*math.Tan(theta)
		}
		mag := math.Hypot(tx, ty)
		dir := []float64{0, 1}
		if mag > 1e-15 {
			dir = []float64{tx / mag, ty / mag}
		}
		return types.FieldDef{Angle: raymath.RadToDeg(math.Atan(mag)), Direction: dir}
	}
	fields := []types.FieldDef{
		fieldFromXY(0, yn), fieldFromXY(0, -yn),
		fieldFromXY(-xn, yn), fieldFromXY(-xn, -yn),
		fieldFromXY(xn, yn), fieldFromXY(xn, -yn),
	}
	rows := c.chiefs(fields, c.ReferenceWavelength, 1, false, types.GridPolar, nil, 0, 0)
	if len(rows) != 6 {
		return nil
	}
	pt := make([][2]float64, 6)
	for i, r := range rows {
		if !r.ChiefRayReached {
			return nil
		}
		x, y := chiefLocal(c, r)
		pt[i] = [2]float64{x, y}
	}
	b := pt[0][1] - pt[1][1]
	if math.Abs(b) < 1e-12 {
		return nil
	}
	a1 := pt[2][1] - pt[3][1]
	a2 := pt[4][1] - pt[5][1]
	a := 0.5 * (a1 + a2)
	smia := 100 * (a - b) / b
	return &types.TVDistortion{
		Aspect: aspect, FieldAngle: maxAngle,
		SMIA: smia, Traditional: smia / 2,
		Definition: "SMIA-TV = 100*(A-B)/B on a rectangular field; traditional = SMIA/2",
	}
}

func parseAspect(s string) (float64, float64, bool) {
	if s == "" {
		return 3, 2, true
	}
	var a, b float64
	i := -1
	for k := 0; k < len(s); k++ {
		if s[k] == ':' || s[k] == '/' || s[k] == 'x' || s[k] == 'X' {
			i = k
			break
		}
	}
	if i <= 0 || i >= len(s)-1 {
		return 0, 0, false
	}
	a, err := strconv.ParseFloat(s[:i], 64)
	if err != nil {
		return 0, 0, false
	}
	b, err = strconv.ParseFloat(s[i+1:], 64)
	if err != nil {
		return 0, 0, false
	}
	if a <= 0 || b <= 0 {
		return 0, 0, false
	}
	return a, b, true
}
