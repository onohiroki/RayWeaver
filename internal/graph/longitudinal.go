package graph

import (
	"fmt"
	"image/color"
	"math"
	"sort"

	"github.com/onohiroki/rayweaver/internal/types"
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
// (axis-crossing) value is not a focus measure. Multi-wavelength fan data is
// drawn with one colour per wavelength (tangential solid, sagittal dashed).
func Longitudinal(fields []Field, paraxial *types.ParaxialResult, opts Options) (*Graph, error) {
	if len(fields) == 0 {
		return nil, fmt.Errorf("no chief fields to draw")
	}
	if !HasRayFan(fields) {
		return nil, fmt.Errorf("no ray_fan in chief_rays (run chief --ray-fan)")
	}

	axial := axialField(fields)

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

	type fieldAtY struct {
		field Field
		y     float64
	}
	ordered := make([]fieldAtY, 0, len(fields))
	yMax := 0.0
	ySeen := map[float64]bool{}
	var yTicks []float64
	for _, f := range fields {
		y := fieldY(f, useImageHeight)
		ordered = append(ordered, fieldAtY{field: f, y: y})
		yMax = math.Max(yMax, y)
		if !ySeen[y] {
			ySeen[y] = true
			yTicks = append(yTicks, y)
		}
	}
	sort.Float64s(yTicks)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].y < ordered[j].y })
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

	type waveSpec struct {
		value float64
		label string
		color color.NRGBA
		multi bool
	}
	vals := fanWavelengths(fields)
	multi := len(vals) > 1
	var waves []waveSpec
	if multi {
		for i, v := range vals {
			waves = append(waves, waveSpec{value: v, label: wavelengthNM(v), color: wavelengthColour(i), multi: true})
		}
	} else {
		waves = append(waves, waveSpec{value: opts.WavelengthMM, label: legendLabel(opts), color: ColorLongitudinal})
	}

	singleField := len(ordered) < 2
	refHeightPerTan := math.Abs(opts.ParaxialChiefHeight)
	refNote := ""
	if refHeightPerTan > 0 {
		refNote = "paraxial chief"
	} else {
		refHeightPerTan, refNote = referenceFocalLength(fields, paraxial)
	}

	var sphSeries []Series
	sphXMax := 0.0
	var fieldSeries []Series
	fieldXMax := 0.0
	var distSeries []Series
	distMax := 0.0

	for _, w := range waves {
		// Spherical aberration panel, from the axial field's fan.
		axialFan := fanForWavelength(axial.Chief, w.value, w.multi)
		if axialFan == nil {
			return nil, fmt.Errorf("field %d has no ray fan for wavelength %s", axial.Index, w.label)
		}
		sphPoints, ok := sphericalAberrationPoints(axialFan)
		if !ok {
			return nil, fmt.Errorf("field %d has no usable fan path for spherical aberration", axial.Index)
		}
		for _, p := range sphPoints {
			sphXMax = math.Max(sphXMax, math.Abs(p.X))
		}
		sphSeries = append(sphSeries, Series{
			Label: w.label, Color: w.color, Width: 1.8, Points: sphPoints,
		})

		// One focus per field and fan for this wavelength.
		type fieldFocus struct {
			fieldAtY
			mer, sag float64
		}
		focuses := make([]fieldFocus, 0, len(ordered))
		var refMer, refSag float64
		haveRef := false
		for _, fy := range ordered {
			fan := fanForWavelength(fy.field.Chief, w.value, w.multi)
			if fan == nil {
				return nil, fmt.Errorf("field %d has no ray fan for wavelength %s", fy.field.Index, w.label)
			}
			mer, okMer := fanFocusForFan(fan, true)
			sag, okSag := fanFocusForFan(fan, false)
			if !okMer || !okSag {
				return nil, fmt.Errorf("field %d has no usable meridional/sagittal fan (run chief --ray-fan for every field)", fy.field.Index)
			}
			focuses = append(focuses, fieldFocus{fieldAtY: fy, mer: mer, sag: sag})
			if fy.field.Index == axial.Index {
				refMer, refSag = mer, sag
				haveRef = true
			}
		}
		fieldFocusRef := 0.0
		if haveRef {
			fieldFocusRef = (refMer + refSag) / 2
		}

		var altTan, altSag []Point
		if opts.FieldCurvature != nil {
			for _, fc := range opts.FieldCurvature.Fields {
				if !fc.Available || math.Abs(fc.Wavelength-w.value) > 1e-12 {
					continue
				}
				y := fc.FieldAngle
				if useImageHeight {
					y = fc.ImageHeight
				}
				altTan = append(altTan, Point{X: fc.TangentialFocus, Y: y})
				altSag = append(altSag, Point{X: fc.SagittalFocus, Y: y})
			}
			if len(altTan) > 0 {
				// The longitudinal sheet is relative to the axial focus; the
				// analysis stores absolute offsets from the image plane.
				axIdx := 0
				for i := range altTan {
					if math.Abs(altTan[i].Y) < math.Abs(altTan[axIdx].Y) {
						axIdx = i
					}
				}
				refT := altTan[axIdx].X
				refS := altSag[axIdx].X
				for i := range altTan {
					altTan[i].X -= refT
					altSag[i].X -= refS
				}
				sort.SliceStable(altTan, func(i, j int) bool { return altTan[i].Y < altTan[j].Y })
				sort.SliceStable(altSag, func(i, j int) bool { return altSag[i].Y < altSag[j].Y })
				for _, p := range append(append([]Point(nil), altTan...), altSag...) {
					fieldXMax = math.Max(fieldXMax, math.Abs(p.X))
				}
			}
		}

		if !singleField {
			tangential := make([]Point, 0, len(focuses))
			sagittal := make([]Point, 0, len(focuses))
			if len(altTan) > 0 {
				tangential = altTan
				sagittal = altSag
			} else {
				for _, ff := range focuses {
					tangential = append(tangential, Point{X: ff.mer - fieldFocusRef, Y: ff.y})
					sagittal = append(sagittal, Point{X: ff.sag - fieldFocusRef, Y: ff.y})
				}
				for _, p := range append(append([]Point(nil), tangential...), sagittal...) {
					fieldXMax = math.Max(fieldXMax, math.Abs(p.X))
				}
			}
			tangLabel, sagLabel := "tangential", "sagittal"
			if multi {
				tangLabel += " " + w.label
				sagLabel += " " + w.label
			}
			fieldSeries = append(fieldSeries,
				Series{Label: tangLabel, Color: w.color, Width: 1.8, Points: tangential},
				Series{Label: sagLabel, Color: w.color, Width: 1.8, Dash: []float64{4, 3}, Points: sagittal},
			)
		}

		if hasImageHeight && refHeightPerTan > 0 {
			scale := refHeightPerTan
			if s, ok := opts.DistortionScales[w.value]; ok && s > 0 {
				scale = s
			}
			var distPoints []Point
			for _, ff := range focuses {
				h := fieldHeightForWavelength(ff.field, w.value, multi)
				if h == 0 {
					distPoints = append(distPoints, Point{X: 0, Y: ff.y})
					continue
				}
				ideal := scale * math.Tan(degToRad(ff.field.Chief.FieldAngle))
				if math.Abs(ideal) < 1e-12 {
					continue
				}
				d := (h - ideal) / ideal * 100
				distPoints = append(distPoints, Point{X: d, Y: ff.y})
				distMax = math.Max(distMax, math.Abs(d))
			}
			sort.SliceStable(distPoints, func(i, j int) bool { return distPoints[i].Y < distPoints[j].Y })
			if len(distPoints) > 0 {
				distSeries = append(distSeries, Series{
					Label: w.label, Color: w.color, Width: 1.8, Points: distPoints,
				})
			}
		}
	}

	if opts.Distortion != nil && len(opts.Distortion.Fields) > 0 {
		distSeries = distSeries[:0]
		distMax = 0
		byWL := map[float64][]Point{}
		var order []float64
		for _, d := range opts.Distortion.Fields {
			if _, ok := byWL[d.Wavelength]; !ok {
				order = append(order, d.Wavelength)
			}
			y := d.FieldAngle
			if useImageHeight {
				y = d.ImageHeight
			}
			byWL[d.Wavelength] = append(byWL[d.Wavelength], Point{X: d.DistortionPercent, Y: y})
			distMax = math.Max(distMax, math.Abs(d.DistortionPercent))
		}
		sort.Float64s(order)
		for i, wl := range order {
			pts := byWL[wl]
			sort.SliceStable(pts, func(a, b int) bool { return pts[a].Y < pts[b].Y })
			label := wavelengthNM(wl)
			col := ColorLongitudinal
			if len(order) > 1 {
				col = wavelengthColour(i)
			}
			distSeries = append(distSeries, Series{Label: label, Color: col, Width: 1.8, Points: pts})
		}
	}

	// The spherical and astigmatic-field panels both plot focus (mm) on x:
	// share one scale between them. Distortion is a separate quantity.
	focusAxis := symmetricAxis(math.Max(sphXMax, fieldXMax), "focus", "mm")
	distAxis := symmetricAxis(distMax, "% distortion", "")

	legend := []LegendItem{
		{Label: legendLabel(opts), Color: ColorLongitudinal, Symbol: LegendLine},
		{Label: "tangential", Color: ColorLongitudinal, Symbol: LegendLine},
		{Label: "sagittal", Color: ColorLongitudinal, Symbol: LegendLine, Dash: []float64{4, 3}},
	}
	if multi {
		legend = nil
		for _, w := range waves {
			legend = append(legend, LegendItem{Label: w.label, Color: w.color, Symbol: LegendLine})
		}
		styleColor := color.NRGBA{105, 105, 105, 255}
		legend = append(legend,
			LegendItem{Label: "tangential", Color: styleColor, Symbol: LegendLine},
			LegendItem{Label: "sagittal", Color: styleColor, Symbol: LegendLine, Dash: []float64{4, 3}},
		)
	}

	g := &Graph{
		Kind:     KindLongitudinal,
		Title:    "Longitudinal aberration",
		Subtitle: opts.heading() + " | focus from traced fan medians",
		Width:    opts.width(),
		Portrait: true,
		Legend:   legend,
		Meta:     map[string]string{"graph": string(KindLongitudinal)},
	}

	sphNote := "y: pupil height | x: focus (mm)"
	if math.Abs(axial.Chief.FieldAngle) > 5e-4 {
		sphNote += " | " + formatAngle(axial.Chief.FieldAngle)
	}
	sphPanelSeries := sphSeries
	g.Panels = append(g.Panels, Panel{
		Title:  "Spherical aberration",
		Note:   sphNote,
		XAxis:  focusAxis,
		YAxis:  Axis{Label: "pupil height", Min: 0, Max: 1, Ticks: linearTicks(0, 1, 4)},
		Series: sphPanelSeries,
	})

	yShort := "IMG HT"
	if !useImageHeight {
		yShort = "ANGLE"
	}
	fieldNote := "y: " + yShort + " (" + yUnit + ") | x: focus (mm)"
	var panelFieldSeries []Series
	if singleField {
		fieldNote = "single field (no field curve)"
	} else {
		panelFieldSeries = fieldSeries
	}
	g.Panels = append(g.Panels, Panel{
		Title:  "Astigmatic field curves",
		Note:   fieldNote,
		XAxis:  focusAxis,
		YAxis:  yAxis,
		Series: panelFieldSeries,
	})

	distNote := "y: " + yShort + " (" + yUnit + ") | x: %"
	if refNote != "" {
		distNote += " | " + refNote
	}
	var panelDistSeries []Series
	switch {
	case singleField:
		distNote = "single field (no field curve)"
	case len(distSeries) == 0:
		distNote = "distortion unavailable (no finite field angle)"
	default:
		panelDistSeries = distSeries
	}
	g.Panels = append(g.Panels, Panel{
		Title:  "Distortion",
		Note:   distNote,
		XAxis:  distAxis,
		YAxis:  yAxis,
		Series: panelDistSeries,
	})
	return g, nil
}

// sphericalAberrationPoints returns the axial spherical-aberration curve
// (x = focus offset from the fan median, y = normalized pupil height 0..1).
func sphericalAberrationPoints(rf *types.RayFan) ([]Point, bool) {
	sph, ok := fanLongitudinalFan(rf, true)
	if !ok {
		sph, _ = fanLongitudinalFan(rf, false)
	}
	if len(sph) < 2 {
		return nil, false
	}
	sphFocus := medianValues(sph)
	maxT := 0.0
	for _, p := range sph {
		maxT = math.Max(maxT, math.Abs(p.X))
	}
	if maxT <= 0 {
		return nil, false
	}
	var pts []Point
	for _, p := range sph {
		t := math.Abs(p.X) / maxT
		if p.X < 0 {
			continue
		}
		pts = append(pts, Point{X: p.Y - sphFocus, Y: t})
	}
	if len(pts) < 2 {
		for _, p := range sph {
			pts = append(pts, Point{X: p.Y - sphFocus, Y: math.Abs(p.X) / maxT})
		}
	}
	sort.SliceStable(pts, func(i, j int) bool { return pts[i].Y < pts[j].Y })
	return pts, true
}

// fieldHeightForWavelength returns the chief image height at one wavelength
// when the chief result carries per-wavelength stats, else the reference image
// height.
func fieldHeightForWavelength(f Field, value float64, multi bool) float64 {
	if multi && value > 0 {
		for _, w := range f.Chief.Wavelengths {
			if math.Abs(w.Value-value) <= 1e-12 {
				return math.Abs(w.ChiefHeight)
			}
		}
	}
	return math.Hypot(f.Chief.ImageHeight.X, f.Chief.ImageHeight.Y)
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

// fanLongitudinalFan returns the direction-based longitudinal aberration of
// one fan: the Z distance from the reference surface to where the ray crosses
// the chief ray. The chief direction at the pupil centre is interpolated from
// the two samples bracketing zero.
func fanLongitudinalFan(rf *types.RayFan, meridional bool) ([]Point, bool) {
	if rf == nil {
		return nil, false
	}
	if meridional {
		return fanLongitudinal(rf.Meridional, 0, 1)
	}
	return fanLongitudinal(rf.Sagittal, 1, 0)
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

func fanFocusForFan(rf *types.RayFan, meridional bool) (float64, bool) {
	pts, ok := fanLongitudinalFan(rf, meridional)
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
