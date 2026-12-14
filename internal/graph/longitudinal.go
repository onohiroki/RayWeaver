package graph

import (
	"fmt"
	"image/color"
	"math"
	"sort"

	"github.com/hiroki/rayweaver/internal/types"
)

// ColorLongitudinal is the reference-wavelength colour of the longitudinal
// sheet. A future multi-wavelength overlay can assign one colour per dataset.
var ColorLongitudinal = color.NRGBA{31, 119, 180, 255}

// Longitudinal builds the classic three-panel longitudinal-aberration sheet:
//
//	spherical aberration  y = normalized pupil height, x = focus (mm)
//	astigmatic field      y = image height (or field angle), x = focus (mm)
//	distortion            y = image height (or field angle), x = % distortion
//
// Focus values are derived from the traced fans: the direction-based
// longitudinal aberration is the distance from the reference surface to where
// the ray crosses the chief ray, and the median over a fan is that fan's focus.
// This makes the sheet usable for off-axis fields, where the raw LONG
// (axis-crossing) value is not a focus measure.
func Longitudinal(fields []Field, paraxial *types.ParaxialResult, opts Options) (*Graph, error) {
	if len(fields) == 0 {
		return nil, fmt.Errorf("no chief fields to draw")
	}
	if !HasRayFan(fields) {
		return nil, fmt.Errorf("no ray_fan in chief_rays (run chief --ray-fan)")
	}

	axial := axialField(fields)
	sph, ok := fanLongitudinalFor(axial.Chief, true)
	if !ok {
		sph, _ = fanLongitudinalFor(axial.Chief, false)
	}
	if len(sph) < 2 {
		return nil, fmt.Errorf("field %d has no usable fan path for spherical aberration", axial.Index)
	}
	sphFocus := medianValues(sph)

	// Normalize the pupil height and keep the non-negative branch: the
	// longitudinal spherical curve is symmetric for an axial field, and the
	// reference figure labels the vertical axis 0..1.
	maxT := 0.0
	for _, p := range sph {
		maxT = math.Max(maxT, math.Abs(p.X))
	}
	if maxT <= 0 {
		return nil, fmt.Errorf("field %d fan has no pupil extent", axial.Index)
	}
	var sphPoints []Point
	for _, p := range sph {
		t := math.Abs(p.X) / maxT
		if p.X < 0 {
			continue
		}
		sphPoints = append(sphPoints, Point{X: p.Y - sphFocus, Y: t})
	}
	if len(sphPoints) < 2 {
		for _, p := range sph {
			sphPoints = append(sphPoints, Point{X: p.Y - sphFocus, Y: math.Abs(p.X) / maxT})
		}
	}
	sort.SliceStable(sphPoints, func(i, j int) bool { return sphPoints[i].Y < sphPoints[j].Y })

	// One focus per field and fan. The axial focus is the zero of both the
	// spherical and the field-curve panels.
	type fieldFocus struct {
		field Field
		y     float64
		mer   float64
		sag   float64
	}
	focuses := make([]fieldFocus, 0, len(fields))
	var refMer, refSag float64
	haveRef := false
	for _, f := range fields {
		mer, okMer := fanFocus(f.Chief, true)
		sag, okSag := fanFocus(f.Chief, false)
		if !okMer || !okSag {
			return nil, fmt.Errorf("field %d has no usable meridional/sagittal fan (run chief --ray-fan for every field)", f.Index)
		}
		focuses = append(focuses, fieldFocus{field: f, mer: mer, sag: sag})
		if f.Index == axial.Index {
			refMer, refSag = mer, sag
			haveRef = true
		}
	}
	fieldFocusRef := 0.0
	if haveRef {
		fieldFocusRef = (refMer + refSag) / 2
	}

	// The vertical axis is image height when the chief rays reach a finite
	// image, unless the caller forces the field angle. A finite-conjugate
	// system with all-zero heights naturally falls back to the angle.
	hasImageHeight := HasImageHeight(fields)
	useImageHeight := hasImageHeight
	switch opts.FieldAxis {
	case FieldAxisImageHeight:
		useImageHeight = true
	case FieldAxisFieldAngle:
		useImageHeight = false
	}
	yLabel, yUnit := "field angle", "deg"
	if useImageHeight {
		yLabel, yUnit = "image height", "mm"
	}
	yMax := 0.0
	ySeen := map[float64]bool{}
	var yTicks []float64
	for i := range focuses {
		y := fieldY(focuses[i].field, useImageHeight)
		focuses[i].y = y
		yMax = math.Max(yMax, y)
		if !ySeen[y] {
			ySeen[y] = true
			yTicks = append(yTicks, y)
		}
	}
	sort.Float64s(yTicks)
	sort.SliceStable(focuses, func(i, j int) bool { return focuses[i].y < focuses[j].y })
	if len(yTicks) > 6 {
		yTicks = linearTicks(0, yMax, 4)
	}
	if len(yTicks) == 0 || yMax <= 0 {
		yMax = 1
		yTicks = linearTicks(0, 1, 4)
	}
	yAxis := Axis{
		Label: yLabel,
		Unit:  yUnit,
		Min:   0,
		Max:   yMax,
		Ticks: yTicks,
	}

	// Field curves: tangential (meridional fan) solid, sagittal dashed.
	tangential := make([]Point, 0, len(focuses))
	sagittal := make([]Point, 0, len(focuses))
	for _, ff := range focuses {
		tangential = append(tangential, Point{X: ff.mer - fieldFocusRef, Y: ff.y})
		sagittal = append(sagittal, Point{X: ff.sag - fieldFocusRef, Y: ff.y})
	}

	fieldXMax := 0.0
	for _, p := range append(append([]Point(nil), tangential...), sagittal...) {
		fieldXMax = math.Max(fieldXMax, math.Abs(p.X))
	}
	fieldAxis := symmetricAxis(fieldXMax, "focus", "mm")
	sphXMax := 0.0
	for _, p := range sphPoints {
		sphXMax = math.Max(sphXMax, math.Abs(p.X))
	}
	sphAxis := symmetricAxis(sphXMax, "focus", "mm")

	// Distortion relative to the paraxial image height. With no paraxial
	// result the largest field defines the zero (a common convention); the
	// panel note says which reference was used.
	focalLength, refNote := referenceFocalLength(fields, paraxial)
	var distPoints []Point
	distMax := 0.0
	if hasImageHeight && focalLength > 0 {
		for _, ff := range focuses {
			h := fieldY(ff.field, true)
			if h == 0 {
				distPoints = append(distPoints, Point{X: 0, Y: 0})
				continue
			}
			ideal := focalLength * math.Tan(degToRad(ff.field.Chief.FieldAngle))
			if math.Abs(ideal) < 1e-12 {
				continue
			}
			d := (h - ideal) / ideal * 100
			distPoints = append(distPoints, Point{X: d, Y: ff.y})
			distMax = math.Max(distMax, math.Abs(d))
		}
		sort.SliceStable(distPoints, func(i, j int) bool { return distPoints[i].Y < distPoints[j].Y })
	}

	g := &Graph{
		Kind:     KindLongitudinal,
		Title:    "Longitudinal aberration",
		Subtitle: opts.heading() + " | focus from traced fan medians",
		Width:    opts.width(),
		Legend: []LegendItem{
			{Label: legendLabel(opts), Color: ColorLongitudinal, Symbol: LegendLine},
			{Label: "tangential", Color: ColorLongitudinal, Symbol: LegendLine},
			{Label: "sagittal", Color: ColorLongitudinal, Symbol: LegendLine, Dash: []float64{4, 3}},
		},
		Meta: map[string]string{"graph": string(KindLongitudinal)},
	}

	sphNote := "y: pupil height | x: focus (mm)"
	if math.Abs(axial.Chief.FieldAngle) > 5e-4 {
		sphNote += " | " + formatAngle(axial.Chief.FieldAngle)
	}
	g.Panels = append(g.Panels, Panel{
		Title: "Spherical aberration",
		Note:  sphNote,
		XAxis: sphAxis,
		YAxis: Axis{Label: "pupil height", Min: 0, Max: 1, Ticks: linearTicks(0, 1, 4)},
		Series: []Series{{
			Label: legendLabel(opts), Color: ColorLongitudinal, Width: 1.8, Points: sphPoints,
		}},
	})

	yShort := "IMG HT"
	if !useImageHeight {
		yShort = "ANGLE"
	}
	singleField := len(focuses) < 2
	fieldNote := "y: " + yShort + " (" + yUnit + ") | x: focus (mm)"
	var fieldSeries []Series
	if singleField {
		fieldNote = "single field (no field curve)"
	} else {
		fieldSeries = []Series{
			{Label: "tangential", Color: ColorLongitudinal, Width: 1.8, Points: tangential},
			{Label: "sagittal", Color: ColorLongitudinal, Width: 1.8, Dash: []float64{4, 3}, Points: sagittal},
		}
	}
	g.Panels = append(g.Panels, Panel{
		Title:  "Astigmatic field curves",
		Note:   fieldNote,
		XAxis:  fieldAxis,
		YAxis:  yAxis,
		Series: fieldSeries,
	})

	distNote := "y: " + yShort + " (" + yUnit + ") | x: %"
	if refNote != "" {
		distNote += " | " + refNote
	}
	distAxis := symmetricAxis(distMax, "% distortion", "")
	var distSeries []Series
	switch {
	case singleField:
		distNote = "single field (no field curve)"
	case len(distPoints) == 0:
		distNote = "distortion unavailable (no finite field angle)"
	default:
		distSeries = []Series{{Label: legendLabel(opts), Color: ColorLongitudinal, Width: 1.8, Points: distPoints}}
	}
	g.Panels = append(g.Panels, Panel{
		Title:  "Distortion",
		Note:   distNote,
		XAxis:  distAxis,
		YAxis:  yAxis,
		Series: distSeries,
	})
	return g, nil
}

// HasImageHeight reports whether any field reaches a finite image height.
func HasImageHeight(fields []Field) bool {
	for _, f := range fields {
		if math.Hypot(f.Chief.ImageHeight.X, f.Chief.ImageHeight.Y) > 0 {
			return true
		}
	}
	return false
}

func axialField(fields []Field) Field {
	best := fields[0]
	for _, f := range fields[1:] {
		if math.Abs(f.Chief.FieldAngle) < math.Abs(best.Chief.FieldAngle) {
			best = f
		}
	}
	return best
}

func fieldY(f Field, imageHeight bool) float64 {
	if !imageHeight {
		return math.Abs(f.Chief.FieldAngle)
	}
	return math.Hypot(f.Chief.ImageHeight.X, f.Chief.ImageHeight.Y)
}

func legendLabel(opts Options) string {
	if opts.WavelengthMM > 0 {
		return fmt.Sprintf("%.1f nm", opts.WavelengthMM*1e6)
	}
	return "reference"
}

func referenceFocalLength(fields []Field, paraxial *types.ParaxialResult) (float64, string) {
	if paraxial != nil && paraxial.FocalLength > 0 {
		return paraxial.FocalLength, "paraxial EFL"
	}
	best := fields[0]
	for _, f := range fields[1:] {
		if math.Abs(f.Chief.FieldAngle) > math.Abs(best.Chief.FieldAngle) {
			best = f
		}
	}
	angle := math.Abs(best.Chief.FieldAngle)
	if angle < 5e-4 {
		return 0, ""
	}
	h := math.Hypot(best.Chief.ImageHeight.X, best.Chief.ImageHeight.Y)
	if h <= 0 {
		return 0, ""
	}
	return h / math.Tan(degToRad(angle)), "ref " + formatAngle(angle)
}

func degToRad(deg float64) float64 { return deg * math.Pi / 180 }

// fanLongitudinalFor returns the direction-based longitudinal aberration of one
// fan: the Z distance from the reference surface to where the ray crosses the
// chief ray. The chief direction at the pupil centre is interpolated from the
// two samples bracketing zero.
func fanLongitudinalFor(f types.ChiefRayResult, meridional bool) ([]Point, bool) {
	if f.RayFan == nil {
		return nil, false
	}
	if meridional {
		return fanLongitudinal(f.RayFan.Meridional, 0, 1)
	}
	return fanLongitudinal(f.RayFan.Sagittal, 1, 0)
}

type longitudinalSample struct {
	t, d, e, dz float64
}

func fanLongitudinal(points []types.FanPoint, cosA, sinA float64) ([]Point, bool) {
	samples := make([]longitudinalSample, 0, len(points))
	for _, p := range points {
		if len(p.Path) == 0 {
			continue
		}
		last := p.Path[len(p.Path)-1]
		samples = append(samples, longitudinalSample{
			t:  p.PupilX*cosA + p.PupilY*sinA,
			d:  last.Direction.X*cosA + last.Direction.Y*sinA,
			e:  p.EX*cosA + p.EY*sinA,
			dz: last.Direction.Z,
		})
	}
	if len(samples) < 2 {
		return nil, false
	}
	sort.SliceStable(samples, func(i, j int) bool { return samples[i].t < samples[j].t })

	d0, ok := interpolateDirection(samples)
	if !ok {
		return nil, false
	}
	out := make([]Point, 0, len(samples))
	for _, s := range samples {
		du := s.d - d0
		if math.Abs(du) < 1e-7 {
			continue
		}
		l := -s.e / du * s.dz
		if math.IsNaN(l) || math.IsInf(l, 0) {
			continue
		}
		out = append(out, Point{X: s.t, Y: l})
	}
	if len(out) < 2 {
		return nil, false
	}
	return out, true
}

func interpolateDirection(samples []longitudinalSample) (float64, bool) {
	for i := 0; i+1 < len(samples); i++ {
		a, b := samples[i], samples[i+1]
		if a.t <= 0 && b.t >= 0 {
			if b.t == a.t {
				return (a.d + b.d) / 2, true
			}
			f := -a.t / (b.t - a.t)
			return a.d + f*(b.d-a.d), true
		}
	}
	// A fully vignetted side leaves no bracket: use the sample nearest the
	// centre; the focus error is small compared with the panel scale.
	best := samples[0]
	for _, s := range samples[1:] {
		if math.Abs(s.t) < math.Abs(best.t) {
			best = s
		}
	}
	return best.d, true
}

func fanFocus(f types.ChiefRayResult, meridional bool) (float64, bool) {
	pts, ok := fanLongitudinalFor(f, meridional)
	if !ok {
		return 0, false
	}
	return medianValues(pts), true
}

func medianValues(pts []Point) float64 {
	vals := make([]float64, len(pts))
	for i, p := range pts {
		vals[i] = p.Y
	}
	sort.Float64s(vals)
	if len(vals)%2 == 1 {
		return vals[len(vals)/2]
	}
	return (vals[len(vals)/2-1] + vals[len(vals)/2]) / 2
}
