package graph

import (
	"fmt"
	"image/color"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/onohiroki/rayweaver/internal/types"
)

// IsAnalysisKind reports whether kind is rendered from the canonical
// analysis_result section rather than legacy chief/spot/psf data.
func IsAnalysisKind(k Kind) bool {
	for _, info := range Kinds {
		if info.Name == k {
			return info.Analysis
		}
	}
	return false
}

var analysisPalette = []color.NRGBA{
	{31, 119, 180, 255}, {255, 127, 14, 255}, {44, 160, 44, 255},
	{214, 39, 40, 255}, {148, 103, 189, 255}, {140, 86, 75, 255},
}

func aspectRatio(s string) float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	idx := -1
	for i := 0; i < len(s); i++ {
		if s[i] == ':' || s[i] == '/' || s[i] == 'x' || s[i] == 'X' {
			idx = i
			break
		}
	}
	if idx <= 0 || idx >= len(s)-1 {
		return 0
	}
	w, err1 := strconv.ParseFloat(strings.TrimSpace(s[:idx]), 64)
	h, err2 := strconv.ParseFloat(strings.TrimSpace(s[idx+1:]), 64)
	if err1 != nil || err2 != nil || w <= 0 || h <= 0 {
		return 0
	}
	return w / h
}

func axisFor(values []float64, label, unit string, symmetric bool) Axis {
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, v := range values {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		lo = math.Min(lo, v)
		hi = math.Max(hi, v)
	}
	if math.IsInf(lo, 0) {
		lo, hi = 0, 1
	}
	if symmetric {
		m := math.Max(math.Abs(lo), math.Abs(hi))
		if m < 1e-12 {
			m = 1
		}
		return symmetricAxis(m, label, unit)
	}
	if hi-lo < 1e-12 {
		hi = lo + 1
	}
	pad := 0.05 * (hi - lo)
	lo -= pad
	hi += pad
	return Axis{Label: label, Unit: unit, Min: lo, Max: hi, Ticks: linearTicks(lo, hi, 5)}
}

func linePanel(title, xLabel, xUnit, yLabel, yUnit string, series []Series) Panel {
	var xs, ys []float64
	for _, s := range series {
		for _, p := range s.Points {
			xs = append(xs, p.X)
			ys = append(ys, p.Y)
		}
	}
	return Panel{Title: title, XAxis: axisFor(xs, xLabel, xUnit, false),
		YAxis: axisFor(ys, yLabel, yUnit, false), Series: series}
}

func fieldAngleAxis(fields []float64) Axis {
	maxField := 0.0
	for _, f := range fields {
		if math.Abs(f) > maxField {
			maxField = math.Abs(f)
		}
	}
	if maxField <= 0 {
		maxField = 1
	}
	return Axis{Label: "field angle", Unit: "deg", Min: 0, Max: maxField, Ticks: linearTicks(0, maxField, 5)}
}

func sortedByX(points []Point) []Point {
	out := append([]Point(nil), points...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].X < out[j].X })
	return out
}

// spectralColour maps wavelength from the shortest (blue) to the longest
// (red) across the result set.
func spectralColour(wl, lo, hi float64) color.NRGBA {
	t := 0.0
	if hi > lo {
		t = (wl - lo) / (hi - lo)
	}
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	blue := [3]float64{31, 90, 200}
	green := [3]float64{40, 170, 90}
	red := [3]float64{214, 39, 40}
	var c [3]float64
	if t <= 0.5 {
		f := t / 0.5
		for i := 0; i < 3; i++ {
			c[i] = blue[i] + f*(green[i]-blue[i])
		}
	} else {
		f := (t - 0.5) / 0.5
		for i := 0; i < 3; i++ {
			c[i] = green[i] + f*(red[i]-green[i])
		}
	}
	return color.NRGBA{uint8(c[0]), uint8(c[1]), uint8(c[2]), 255}
}

func minWavelength(fields []types.PupilAberrationField) float64 {
	lo := 0.0
	for _, f := range fields {
		if lo == 0 || (f.Wavelength > 0 && f.Wavelength < lo) {
			lo = f.Wavelength
		}
	}
	return lo
}

func maxWavelength(fields []types.PupilAberrationField) float64 {
	hi := 0.0
	for _, f := range fields {
		if f.Wavelength > hi {
			hi = f.Wavelength
		}
	}
	return hi
}

func minWavelengthPoints(points []types.AngleVsHeightPoint) float64 {
	lo := 0.0
	for _, p := range points {
		if lo == 0 || (p.Wavelength > 0 && p.Wavelength < lo) {
			lo = p.Wavelength
		}
	}
	return lo
}

func maxWavelengthPoints(points []types.AngleVsHeightPoint) float64 {
	hi := 0.0
	for _, p := range points {
		if p.Wavelength > hi {
			hi = p.Wavelength
		}
	}
	return hi
}

// AnalysisFromResult renders one canonical analysis result. It performs no
// optical calculation: every plotted number is read from the result.
func AnalysisFromResult(res *types.AnalysisResult, width int) (*Graph, error) {
	if res == nil {
		return nil, fmt.Errorf("analysis_result is missing")
	}
	if width <= 0 {
		width = DefaultWidth
	}
	g := &Graph{Width: width, Subtitle: fmt.Sprintf("config %s | reference wavelength %.6g mm", res.Config, res.ReferenceWavelength)}
	switch res.Kind {
	case "distortion":
		a := res.Distortion
		if a == nil || len(a.Fields) == 0 {
			return nil, fmt.Errorf("distortion result has no fields")
		}
		g.Kind = KindDistortion
		g.Title = "Distortion"
		byWL := map[float64][]Point{}
		var order []float64
		for _, f := range a.Fields {
			if _, ok := byWL[f.Wavelength]; !ok {
				order = append(order, f.Wavelength)
			}
			byWL[f.Wavelength] = append(byWL[f.Wavelength], Point{X: f.DistortionPercent, Y: f.FieldAngle})
		}
		sort.Float64s(order)
		series := make([]Series, 0, len(order))
		for i, wl := range order {
			pts := byWL[wl]
			sort.SliceStable(pts, func(a, b int) bool { return pts[a].Y < pts[b].Y })
			series = append(series, Series{
				Label: fmt.Sprintf("%.1f nm", wl*1e6), Color: analysisPalette[i%len(analysisPalette)],
				Width: 1.8, Points: pts,
			})
		}
		note := fmt.Sprintf("max %.3f%% at %.3g deg", a.MaxPercent, a.MaxFieldAngle)
		if a.TV != nil {
			note += fmt.Sprintf(" | SMIA-TV %.3f%% | aspect %s", a.TV.SMIA, a.TV.Aspect)
		}
		p := linePanel("Distortion", "% distortion", "%", "field angle", "deg", series)
		var angles []float64
		for _, f := range a.Fields {
			angles = append(angles, f.FieldAngle)
		}
		p.YAxis = fieldAngleAxis(angles)
		p.Note = note
		g.Panels = []Panel{p}
		if n := int(math.Round(math.Sqrt(float64(len(a.Grid))))); n >= 2 && n*n == len(a.Grid) {
			var idealRows, realRows []Series
			idealColor := color.NRGBA{150, 150, 150, 255}
			realColor := analysisPalette[0]
			addLine := func(pts []Point, real bool, label string) {
				if len(pts) < 2 {
					return
				}
				if real {
					realRows = append(realRows, Series{Label: label, Color: realColor, Width: 1.6, Points: pts})
				} else {
					idealRows = append(idealRows, Series{Label: label, Color: idealColor, Width: 1.0, Dash: []float64{3, 3}, Points: pts})
				}
			}
			for y := 0; y < n; y++ {
				var ip, rp []Point
				for x := 0; x < n; x++ {
					q := a.Grid[y*n+x]
					ip = append(ip, Point{X: q.IdealX, Y: q.IdealY})
					if !math.IsNaN(q.RealX) && !math.IsNaN(q.RealY) {
						rp = append(rp, Point{X: q.RealX, Y: q.RealY})
					}
				}
				lbl := ""
				if y == 0 {
					lbl = "ideal / real grid"
				}
				addLine(ip, false, lbl)
				addLine(rp, true, lbl)
			}
			for x := 0; x < n; x++ {
				var ip, rp []Point
				for y := 0; y < n; y++ {
					q := a.Grid[y*n+x]
					ip = append(ip, Point{X: q.IdealX, Y: q.IdealY})
					if !math.IsNaN(q.RealX) && !math.IsNaN(q.RealY) {
						rp = append(rp, Point{X: q.RealX, Y: q.RealY})
					}
				}
				addLine(ip, false, "")
				addLine(rp, true, "")
			}
			gp := linePanel("Grid distortion", "image x", "mm", "image y", "mm", append(idealRows, realRows...))
			gp.Note = fmt.Sprintf("%d x %d field grid, aspect %s", n, n, a.Aspect)
			if ratio := aspectRatio(a.Aspect); ratio > 0 {
				gp.Aspect = ratio
			}
			g.Panels = append(g.Panels, gp)
		}
		if len(g.Panels) == 1 {
			g.Wide = true
		}
	case "color":
		a := res.Color
		if a == nil {
			return nil, fmt.Errorf("color result missing")
		}
		g.Kind = KindColor
		g.Title = "Chromatic aberration"
		var axial Series
		for _, x := range a.Axial {
			axial.Points = append(axial.Points, Point{X: x.Wavelength * 1000, Y: x.ShiftMM * 1000})
		}
		axial = Series{Label: "axial focus shift", Color: analysisPalette[0], Width: 1.8, Points: sortedByX(axial.Points)}
		var lateral []Series
		byWL := map[float64][]Point{}
		var order []float64
		for _, x := range a.Lateral {
			if math.IsNaN(x.ShiftMM) {
				continue
			}
			if _, ok := byWL[x.Wavelength]; !ok {
				order = append(order, x.Wavelength)
			}
			byWL[x.Wavelength] = append(byWL[x.Wavelength], Point{X: x.FieldAngle, Y: x.ShiftMM * 1000})
		}
		sort.Float64s(order)
		for i, wl := range order {
			lateral = append(lateral, Series{Label: fmt.Sprintf("%.1f nm", wl*1e6), Color: analysisPalette[i%len(analysisPalette)], Width: 1.8, Points: byWL[wl]})
		}
		g.Panels = []Panel{
			linePanel("Axial colour", "wavelength", "nm", "focus shift", "um", []Series{axial}),
			linePanel("Lateral colour", "field angle", "deg", "image-height shift", "um", lateral),
		}
	case "field-curvature":
		a := res.FieldCurvature
		if a == nil || len(a.Fields) == 0 {
			return nil, fmt.Errorf("field curvature result has no fields")
		}
		g.Kind = KindFieldCurvature
		g.Title = "Field curvature and astigmatism"
		byWL := map[float64][]types.FieldCurvatureSample{}
		var order []float64
		for _, f := range a.Fields {
			if !f.Available {
				continue
			}
			if _, ok := byWL[f.Wavelength]; !ok {
				order = append(order, f.Wavelength)
			}
			byWL[f.Wavelength] = append(byWL[f.Wavelength], f)
		}
		sort.Float64s(order)
		var series []Series
		maxFocus, maxField := 0.0, 0.0
		for i, wl := range order {
			var tan, sag, best []Point
			for _, f := range byWL[wl] {
				tan = append(tan, Point{X: f.TangentialFocus, Y: f.FieldAngle})
				sag = append(sag, Point{X: f.SagittalFocus, Y: f.FieldAngle})
				best = append(best, Point{X: f.BestFocus, Y: f.FieldAngle})
				maxFocus = math.Max(maxFocus, math.Max(math.Abs(f.TangentialFocus), math.Abs(f.SagittalFocus)))
				maxField = math.Max(maxField, math.Abs(f.FieldAngle))
			}
			col := analysisPalette[i%len(analysisPalette)]
			series = append(series,
				Series{Label: fmt.Sprintf("tangential %.1f nm", wl*1e6), Color: col, Width: 1.8, Points: tan},
				Series{Label: fmt.Sprintf("sagittal %.1f nm", wl*1e6), Color: col, Width: 1.5, Dash: []float64{4, 3}, Points: sag},
				Series{Label: fmt.Sprintf("best focus %.1f nm", wl*1e6), Color: col, Width: 1.2, Dash: []float64{1, 3}, Points: best},
			)
		}
		if maxField <= 0 {
			maxField = 1
		}
		yAxis := Axis{Label: "field angle", Unit: "deg", Min: 0, Max: maxField, Ticks: linearTicks(0, maxField, 5)}
		if maxFocus <= 0 {
			maxFocus = 1
		}
		g.Panels = []Panel{{
			Title:  "Focus offset from image plane",
			XAxis:  symmetricAxis(maxFocus, "focus offset", "mm"),
			YAxis:  yAxis,
			Series: series,
		}}
		g.Wide = true
	case "relative-illumination":
		a := res.RelativeIllumination
		if a == nil || len(a.Wavelengths) == 0 {
			return nil, fmt.Errorf("relative illumination result missing")
		}
		g.Kind = KindRelativeIllumination
		g.Title = "Relative illumination"
		var series []Series
		for i, w := range a.Wavelengths {
			var pts []Point
			for _, f := range w.Fields {
				pts = append(pts, Point{X: f.FieldAngle, Y: f.Relative})
			}
			series = append(series, Series{Label: fmt.Sprintf("%.1f nm", w.Wavelength*1e6), Color: analysisPalette[i%len(analysisPalette)], Width: 1.8, Points: sortedByX(pts)})
		}
		p := linePanel("Relative illumination", "field angle", "deg", "relative illumination", "", series)
		p.Note = "normalised to maximum field"
		g.Panels = []Panel{p}
		g.Wide = true
	case "encircled-energy":
		a := res.EncircledEnergy
		if a == nil || len(a.Fields) == 0 {
			return nil, fmt.Errorf("encircled energy result missing")
		}
		g.Kind = KindEncircledEnergy
		g.Title = "Encircled energy"
		byWL := map[float64][]types.EncircledEnergySample{}
		var order []float64
		for _, f := range a.Fields {
			if !f.Available {
				continue
			}
			if _, ok := byWL[f.Wavelength]; !ok {
				order = append(order, f.Wavelength)
			}
			byWL[f.Wavelength] = append(byWL[f.Wavelength], f)
		}
		sort.Float64s(order)
		if len(order) == 0 {
			return nil, fmt.Errorf("encircled energy result has no available fields")
		}
		lo, hi := order[0], order[len(order)-1]
		metrics := []struct {
			name string
			get  func(types.EncircledEnergySample) float64
		}{
			{"EE50", func(f types.EncircledEnergySample) float64 { return f.EE50 }},
			{"EE80", func(f types.EncircledEnergySample) float64 { return f.EE80 }},
			{"EE90", func(f types.EncircledEnergySample) float64 { return f.EE90 }},
			{"EE95", func(f types.EncircledEnergySample) float64 { return f.EE95 }},
		}
		for mi, metric := range metrics {
			var series []Series
			for _, wl := range order {
				rows := append([]types.EncircledEnergySample(nil), byWL[wl]...)
				sort.SliceStable(rows, func(i, j int) bool { return rows[i].FieldAngle < rows[j].FieldAngle })
				pts := make([]Point, 0, len(rows))
				for _, f := range rows {
					pts = append(pts, Point{X: f.FieldAngle, Y: metric.get(f)})
				}
				label := ""
				if mi == 0 {
					label = wavelengthNM(wl)
				}
				series = append(series, Series{
					Label: label, Color: spectralColour(wl, lo, hi),
					Width: 1.8, Points: pts,
				})
			}
			p := linePanel("Encircled energy "+metric.name, "field angle", "deg", "radius", "mm", series)
			ref := a.Reference
			if ref == "" {
				ref = "centroid"
			}
			p.Note = "area-weighted geometric EE (" + ref + " centre)"
			g.Panels = append(g.Panels, p)
		}
		if len(g.Panels) > 3 {
			g.Columns = 2
		}
	case "seidel":
		a := res.Seidel
		if a == nil || len(a.Surfaces) == 0 {
			return nil, fmt.Errorf("seidel result missing")
		}
		g.Kind = KindSeidel
		g.Title = "Seidel coefficients"
		names := []string{"spherical", "coma", "astigmatism", "petzval", "distortion"}
		get := func(t types.SeidelSurfaceTerm, k int) float64 {
			switch k {
			case 0:
				return t.Spherical
			case 1:
				return t.Coma
			case 2:
				return t.Astigmatism
			case 3:
				return t.Petzval
			default:
				return t.Distortion
			}
		}
		var series []Series
		for k, name := range names {
			var pts []Point
			for _, t := range a.Surfaces {
				pts = append(pts, Point{X: float64(t.SurfaceID), Y: get(t, k)})
			}
			series = append(series, Series{Label: name, Color: analysisPalette[k], Width: 1.6, ShowPoints: true, MarkerRadius: 2.5, Points: pts})
		}
		p := linePanel("Per-surface contributions", "surface id", "", "coefficient", "mm", series)
		p.Note = fmt.Sprintf("field %.3g deg | sum S1=%.4g S2=%.4g S3=%.4g S4=%.4g S5=%.4g",
			a.FieldAngle, a.Sum.Spherical, a.Sum.Coma, a.Sum.Astigmatism, a.Sum.Petzval, a.Sum.Distortion)
		g.Panels = []Panel{p}
		g.Wide = true
	case "footprint":
		a := res.Footprint
		if a == nil || len(a.Fields) == 0 {
			return nil, fmt.Errorf("footprint result missing")
		}
		g.Kind = KindFootprint
		g.Title = "Footprint"
		maxR := a.MaxRadiusMM * 1.1
		if a.ApertureRadiusMM > maxR {
			maxR = a.ApertureRadiusMM * 1.1
		}
		if maxR <= 0 {
			maxR = 1
		}
		ax := symmetricAxis(maxR, "local x", "mm")
		ay := symmetricAxis(maxR, "local y", "mm")
		panel := Panel{
			Title: fmt.Sprintf("Footprint, surface %d", a.SurfaceID),
			XAxis: ax, YAxis: ay, Square: true,
		}
		byField := map[float64][]types.FootprintPoint{}
		var order []float64
		for _, f := range a.Fields {
			if _, ok := byField[f.FieldAngle]; !ok {
				order = append(order, f.FieldAngle)
			}
			byField[f.FieldAngle] = append(byField[f.FieldAngle], f.Points...)
		}
		sort.Float64s(order)
		var clipped []Point
		for i, angle := range order {
			var passed []Point
			for _, p := range byField[angle] {
				pt := Point{X: p.X, Y: p.Y}
				if p.Clipped {
					clipped = append(clipped, pt)
				} else {
					passed = append(passed, pt)
				}
			}
			if len(passed) > 0 {
				panel.Points = append(panel.Points, PointSeries{
					Label: formatAngle(angle), Color: analysisPalette[i%len(analysisPalette)],
					Radius: 2, Shape: MarkerCircle, Points: passed,
				})
			}
		}
		if len(clipped) > 0 {
			panel.Points = append(panel.Points, PointSeries{
				Label: "clipped", Color: color.NRGBA{130, 130, 130, 255},
				Radius: 3, Shape: MarkerCross, Points: clipped,
			})
		}
		if a.ApertureRadiusMM > 0 {
			panel.References = append(panel.References, Reference{
				Kind: ReferenceCircle, Center: Point{}, Radius: a.ApertureRadiusMM,
				Color: color.NRGBA{120, 120, 120, 255}, Width: 1,
			})
		}
		g.Panels = []Panel{panel}
	case "pupil-aberration":
		a := res.PupilAberration
		if a == nil || len(a.Fields) == 0 {
			return nil, fmt.Errorf("pupil aberration result missing")
		}
		g.Kind = KindPupilAberration
		g.Title = "Pupil aberration"
		g.Columns = 2
		type fieldGroup struct {
			x, y []Series
		}
		groups := map[float64]*fieldGroup{}
		var order []float64
		for _, f := range a.Fields {
			grp, ok := groups[f.FieldAngle]
			if !ok {
				grp = &fieldGroup{}
				groups[f.FieldAngle] = grp
				order = append(order, f.FieldAngle)
			}
			col := spectralColour(f.Wavelength, minWavelength(a.Fields), maxWavelength(a.Fields))
			label := wavelengthNM(f.Wavelength)
			var xp, yp []Point
			for _, p := range f.X {
				xp = append(xp, Point{X: p.PupilCoordinate, Y: p.AberrationPercent})
			}
			for _, p := range f.Y {
				yp = append(yp, Point{X: p.PupilCoordinate, Y: p.AberrationPercent})
			}
			grp.x = append(grp.x, Series{Label: label, Color: col, Width: 1.6, Points: xp})
			grp.y = append(grp.y, Series{Label: label, Color: col, Width: 1.6, Points: yp})
		}
		sort.Float64s(order)
		for _, angle := range order {
			grp := groups[angle]
			for _, spec := range []struct {
				axis string
				s    []Series
			}{{"X (Px)", grp.x}, {"Y (Py)", grp.y}} {
				var ys []float64
				for _, s := range spec.s {
					for _, p := range s.Points {
						ys = append(ys, p.Y)
					}
				}
				maxAbs := 0.0
				for _, v := range ys {
					if math.Abs(v) > maxAbs {
						maxAbs = math.Abs(v)
					}
				}
				if maxAbs < 1e-9 {
					maxAbs = 1
				}
				panel := Panel{
					Title:  fmt.Sprintf("%s | field %.3g deg", spec.axis, angle),
					XAxis:  Axis{Label: "normalized pupil", Min: -1, Max: 1, Ticks: linearTicks(-1, 1, 5)},
					YAxis:  symmetricAxis(maxAbs, "pupil aberration", "%"),
					Series: spec.s,
				}
				g.Panels = append(g.Panels, panel)
			}
		}
	case "angle-vs-height":
		a := res.AngleVsHeight
		if a == nil || len(a.Points) == 0 {
			return nil, fmt.Errorf("angle-vs-height result missing")
		}
		g.Kind = KindAngleVsHeight
		g.Title = "Incident angle vs height"
		lo, hi := minWavelengthPoints(a.Points), maxWavelengthPoints(a.Points)
		var series []Series
		if a.Mode == "field" {
			byWL := map[float64][]Point{}
			var order []float64
			for _, p := range a.Points {
				if _, ok := byWL[p.Wavelength]; !ok {
					order = append(order, p.Wavelength)
				}
				byWL[p.Wavelength] = append(byWL[p.Wavelength], Point{X: p.HeightMM, Y: p.IncidentAngleDeg})
			}
			sort.Float64s(order)
			for _, wl := range order {
				pts := byWL[wl]
				sort.SliceStable(pts, func(i, j int) bool { return pts[i].X < pts[j].X })
				series = append(series, Series{
					Label: wavelengthNM(wl), Color: spectralColour(wl, lo, hi), Width: 1.8,
					Points: pts, ShowPoints: len(pts) <= 8, Marker: MarkerCircle, MarkerRadius: 2.5,
				})
			}
		} else {
			type key struct{ field, wl float64 }
			groups := map[key][]Point{}
			var keys []key
			for _, p := range a.Points {
				k := key{p.FieldAngle, p.Wavelength}
				if _, ok := groups[k]; !ok {
					keys = append(keys, k)
				}
				groups[k] = append(groups[k], Point{X: p.HeightMM, Y: p.IncidentAngleDeg})
			}
			sort.SliceStable(keys, func(i, j int) bool {
				if keys[i].field != keys[j].field {
					return keys[i].field < keys[j].field
				}
				return keys[i].wl < keys[j].wl
			})
			for _, k := range keys {
				pts := groups[k]
				sort.SliceStable(pts, func(i, j int) bool { return pts[i].X < pts[j].X })
				label := fmt.Sprintf("%s %s", formatAngle(k.field), wavelengthNM(k.wl))
				series = append(series, Series{
					Label: label, Color: spectralColour(k.wl, lo, hi), Width: 1.6,
					Points: pts, ShowPoints: len(pts) <= 8, Marker: MarkerCircle, MarkerRadius: 2.2,
				})
			}
		}
		p := linePanel(fmt.Sprintf("Surface %d incident angle vs height", a.SurfaceID), "height", "mm", "incident angle", "deg", series)
		p.Note = "incident AOI to local normal"
		if a.Diffractive {
			p.Note = fmt.Sprintf("diffractive surface | order %d | incident AOI to local normal", a.DiffractionOrder)
		}
		g.Panels = []Panel{p}
		g.Wide = true
	default:
		return nil, fmt.Errorf("analysis kind %q has no graph", res.Kind)
	}
	for _, p := range g.Panels {
		for _, s := range p.Series {
			if s.Label == "" {
				continue
			}
			g.Legend = append(g.Legend, LegendItem{Label: s.Label, Color: s.Color, Symbol: LegendLine, Dash: s.Dash})
		}
	}
	return g, nil
}
