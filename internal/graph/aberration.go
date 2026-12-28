package graph

import (
	"fmt"
	"image/color"
	"math"
	"sort"
	"strings"

	"github.com/onohiroki/rayweaver/internal/types"
)

// Field is one chief field together with its 0-based position in the document.
// The position names the panel ("Field 3") even when a subset is selected.
type Field struct {
	Index int
	Chief types.ChiefRayResult
	// ParaxialImage is the Gaussian ideal image point in mm, used by the
	// single-wavelength convenience Spot builder.
	ParaxialImage *Point
}

// FieldAxis selects the vertical axis of the longitudinal field panels.
type FieldAxis uint8

const (
	// FieldAxisAuto uses image height when the fields have one, else angle.
	FieldAxisAuto FieldAxis = iota
	// FieldAxisImageHeight forces image height.
	FieldAxisImageHeight
	// FieldAxisFieldAngle forces the field angle.
	FieldAxisFieldAngle
)

// Options carries the reference data used by the captions and the Airy circle.
type Options struct {
	Width        int
	WavelengthMM float64
	FNumber      float64
	// FieldAxis is used by Longitudinal; the other graphs ignore it.
	FieldAxis FieldAxis
	// ParaxialChiefHeight is the paraxial image height per unit tanθ of the
	// chief ray through the current stop centre (mm). Longitudinal uses it as
	// the distortion reference; 0 falls back to EFL/field-height reference.
	ParaxialChiefHeight float64
	// DistortionScales holds the paraxial image-plane height per unit tanθ for
	// each wavelength, matching the standalone distortion analysis.
	DistortionScales map[float64]float64
	// Canonical analysis result sections, when present, supply the distortion
	// and field-curvature panels instead of recomputing them in the sheet.
	Distortion     *types.DistortionAnalysis
	FieldCurvature *types.FieldCurvatureAnalysis
	// AberrationYLimitUM, when > 0, overrides the automatic symmetric um range
	// used by the spot and transverse aberration graphs (shared Y for
	// transverse, shared X/Y for spot). The sheet uses it to give both graphs
	// the same um-per-pixel scale.
	AberrationYLimitUM float64
}

func (o Options) width() int {
	if o.Width > 0 {
		return o.Width
	}
	return DefaultWidth
}

func (o Options) heading() string {
	var parts []string
	if o.WavelengthMM > 0 {
		parts = append(parts, fmt.Sprintf("lambda = %.1f nm", o.WavelengthMM*1e6))
	}
	if o.FNumber > 0 {
		parts = append(parts, fmt.Sprintf("f/%.2g", o.FNumber))
	}
	if len(parts) == 0 {
		return "chief-ray data from this document"
	}
	return strings.Join(parts, ", ")
}

// Colours shared by the aberration graphs.
var (
	ColorMeridional = color.NRGBA{31, 119, 180, 255}
	ColorSagittal   = color.NRGBA{214, 39, 40, 255}
	// ColorStopChief is the thin solid crosshair of the stop-centre chief ray.
	ColorStopChief = color.NRGBA{160, 160, 160, 255}
	ColorSpot      = color.NRGBA{31, 78, 121, 220}
	ColorAiry      = color.NRGBA{140, 140, 140, 255}
	ColorMTFSag    = color.NRGBA{31, 119, 180, 255}
	ColorMTFTan    = color.NRGBA{214, 39, 40, 255}
)

// SelectFields resolves 0-based chief_rays indexes into the panel order. An
// empty list selects every field; an explicit list keeps its order and drops
// duplicates.
func SelectFields(rays []types.ChiefRayResult, wanted []int) ([]Field, error) {
	if len(wanted) == 0 {
		out := make([]Field, len(rays))
		for i := range rays {
			out[i] = Field{Index: i, Chief: rays[i]}
		}
		return out, nil
	}
	seen := make(map[int]bool, len(wanted))
	out := make([]Field, 0, len(wanted))
	for _, i := range wanted {
		if i < 0 || i >= len(rays) {
			return nil, fmt.Errorf("--fields index %d is out of range (%d fields, 0..%d)", i, len(rays), len(rays)-1)
		}
		if seen[i] {
			continue
		}
		seen[i] = true
		out = append(out, Field{Index: i, Chief: rays[i]})
	}
	return out, nil
}

// HasRayFan reports whether any field carries fan data.
func HasRayFan(fields []Field) bool {
	for _, f := range fields {
		rf := f.Chief.RayFan
		if rf == nil {
			continue
		}
		if len(rf.Meridional) > 0 || len(rf.Sagittal) > 0 || len(rf.Rotated) > 0 {
			return true
		}
		for i := range rf.Wavelengths {
			w := &rf.Wavelengths[i]
			if len(w.Meridional) > 0 || len(w.Sagittal) > 0 || len(w.Rotated) > 0 {
				return true
			}
		}
	}
	return false
}

// HasGridPoints reports whether any field carries traced pupil-grid rays.
func HasGridPoints(fields []Field) bool {
	for _, f := range fields {
		if len(f.spotPoints()) > 0 {
			return true
		}
	}
	return false
}

var (
	// ColorCentroid and ColorParaxial are the solid/dotted spot crosshairs.
	ColorCentroid = color.NRGBA{90, 90, 90, 255}
	ColorParaxial = color.NRGBA{185, 185, 185, 255}
	// ColorRing is the light concentric-circle background.
	ColorRing = color.NRGBA{232, 232, 232, 255}
)

var spotPalette = []color.NRGBA{
	{31, 119, 180, 230},
	{214, 39, 40, 230},
	{44, 160, 44, 230},
	{255, 127, 14, 230},
	{148, 103, 189, 230},
	{23, 190, 207, 230},
}

// Spot builds a single-wavelength spot sheet from the document's stored grid
// points. It is the convenience path; the CLI uses SpotFromResult so every
// wavelength and the weighted centroid are available.
func Spot(fields []Field, opts Options) (*Graph, error) {
	if len(fields) == 0 {
		return nil, fmt.Errorf("no chief fields to draw")
	}
	result := &types.SpotResult{ReferenceWavelength: opts.WavelengthMM}
	for _, f := range fields {
		if !hasSpotImagePoints(f.Chief.GridPoints) {
			return nil, fmt.Errorf("no grid_points in chief_rays (run chief first; the pupil grid is stored in chief_rays[].grid_points)")
		}
		points := make([]types.SpotPoint, 0, len(f.Chief.GridPoints))
		for _, gp := range f.Chief.GridPoints {
			if gp.ImageX == nil || gp.ImageY == nil {
				continue
			}
			points = append(points, types.SpotPoint{X: *gp.ImageX, Y: *gp.ImageY})
		}
		stats := types.SpotStats{}
		if f.Chief.SpotStats != nil {
			stats = *f.Chief.SpotStats
		}
		fr := types.SpotFieldResult{
			FieldIndex:  f.Index,
			FieldAngle:  f.Chief.FieldAngle,
			ImageHeight: f.Chief.ImageHeight,
			Wavelengths: []types.SpotWavelengthResult{{
				Value: opts.WavelengthMM, Weight: 1, SpotStats: stats, Points: points,
			}},
		}
		if f.ParaxialImage != nil {
			fr.ParaxialImage = types.Vec3{X: f.ParaxialImage.X, Y: f.ParaxialImage.Y}
		}
		result.Fields = append(result.Fields, fr)
	}
	return SpotFromResult(result, opts)
}

// SpotFromResult builds the multi-wavelength spot sheet. Points are plotted
// relative to a common centroid: the weight-mean when weights are specified,
// else the reference wavelength's centroid, else the d-line's, else the first.
// The Gaussian paraxial image point is marked with a dotted crosshair.
func SpotFromResult(result *types.SpotResult, opts Options) (*Graph, error) {
	if result == nil || len(result.Fields) == 0 {
		return nil, fmt.Errorf("no spot fields to draw")
	}
	airy := airyRadiusUM(opts)
	g := &Graph{
		Kind:     KindSpot,
		Title:    "Spot diagrams",
		Subtitle: opts.heading() + " | shared scale | all wavelengths",
		Width:    opts.width(),
		Columns:  1,
		Meta:     map[string]string{"graph": string(KindSpot)},
	}
	if len(result.Fields) > 0 {
		for j, w := range result.Fields[0].Wavelengths {
			g.Legend = append(g.Legend, LegendItem{
				Label: wavelengthLabel(w), Color: spotPalette[j%len(spotPalette)], Symbol: LegendDot,
			})
		}
	}
	hasStopChief := false
	for _, f := range result.Fields {
		if f.StopChiefImage != nil {
			hasStopChief = true
			break
		}
	}
	g.Legend = append(g.Legend,
		LegendItem{Label: "centroid", Color: ColorCentroid, Symbol: LegendCross},
		LegendItem{Label: "paraxial", Color: ColorParaxial, Symbol: LegendCross, Dash: []float64{2, 3}},
	)
	if hasStopChief {
		g.Legend = append(g.Legend,
			LegendItem{Label: "stop-centre chief", Color: ColorStopChief, Symbol: LegendCross})
	}
	if airy > 0 {
		g.Subtitle += fmt.Sprintf(" | Airy radius %.3g um", airy)
		g.Legend = append(g.Legend, LegendItem{Label: "Airy disk", Color: ColorAiry, Symbol: LegendRing, Dash: []float64{4, 3}})
	}

	// Largest image height first, top to bottom (left to right when panels are
	// laid out in one row). Fall back to the paraxial image point when older
	// results carry no image_height, then to the absolute field angle.
	fields := append([]types.SpotFieldResult(nil), result.Fields...)
	sort.SliceStable(fields, func(i, j int) bool {
		return spotFieldOrder(fields[i]) > spotFieldOrder(fields[j])
	})
	type spotPanelData struct {
		f         types.SpotFieldResult
		paraxial  Point
		stopChief Point
		series    []PointSeries
		limit     float64
	}
	ref := result.ReferenceWavelength
	if ref <= 0 {
		ref = opts.WavelengthMM
	}
	var pdata []spotPanelData
	sharedLimit := 0.0
	for _, f := range fields {
		centroid := spotCentroid(f, result.ReferenceWavelength, result.WeightsSpecified)
		paraxial := Point{
			X: (f.ParaxialImage.X - centroid.X) * 1000,
			Y: (f.ParaxialImage.Y - centroid.Y) * 1000,
		}
		limit := math.Max(airy, math.Max(math.Abs(paraxial.X), math.Abs(paraxial.Y)))
		stopChief := Point{}
		if f.StopChiefImage != nil {
			stopChief = Point{
				X: (f.StopChiefImage.X - centroid.X) * 1000,
				Y: (f.StopChiefImage.Y - centroid.Y) * 1000,
			}
			limit = math.Max(limit, math.Max(math.Abs(stopChief.X), math.Abs(stopChief.Y)))
		}
		var series []PointSeries
		for _, j := range spotDrawOrder(f.Wavelengths, ref) {
			w := f.Wavelengths[j]
			pts := make([]Point, 0, len(w.Points))
			for _, p := range w.Points {
				x := (p.X - centroid.X) * 1000
				y := (p.Y - centroid.Y) * 1000
				pts = append(pts, Point{X: x, Y: y})
				limit = math.Max(limit, math.Max(math.Abs(x), math.Abs(y)))
			}
			col := spotPalette[j%len(spotPalette)]
			series = append(series, PointSeries{Label: wavelengthLabel(w), Color: col, Radius: 1.4, Points: pts})
		}
		sharedLimit = math.Max(sharedLimit, limit)
		pdata = append(pdata, spotPanelData{f: f, paraxial: paraxial, stopChief: stopChief, series: series, limit: limit})
	}
	if opts.AberrationYLimitUM > 0 {
		sharedLimit = opts.AberrationYLimitUM
	}

	// One shared x/y range for every field panel so their spatial scales match.
	axis := symmetricAxis(sharedLimit, "", "um")
	half := axis.Max
	for _, pd := range pdata {
		f := pd.f
		panel := Panel{
			Title:      fmt.Sprintf("Field %d: %s", f.FieldIndex+1, formatAngle(f.FieldAngle)),
			Note:       spotRMSNote(f, result.ReferenceWavelength),
			XAxis:      Axis{Label: "x", Unit: "um", Min: axis.Min, Max: axis.Max, Ticks: axis.Ticks},
			YAxis:      Axis{Label: "y", Unit: "um", Min: axis.Min, Max: axis.Max, Ticks: axis.Ticks},
			Square:     true,
			Background: BackgroundRings,
			Rings:      []float64{half * 0.25, half * 0.5, half * 0.75, half},
			Crosshairs: func() []Crosshair {
				crosshairs := []Crosshair{
					{Center: pd.paraxial, Color: ColorParaxial, Width: 1, Dash: []float64{2, 3}},
				}
				if f.StopChiefImage != nil {
					crosshairs = append(crosshairs, Crosshair{Center: pd.stopChief, Color: ColorStopChief, Width: 0.8})
				}
				return append(crosshairs, Crosshair{Center: Point{}, Color: ColorCentroid, Width: 1})
			}(),
			ScaleBar: &ScaleBar{Length: spotScaleLength(half), Label: ""},
			Points:   pd.series,
		}
		panel.ScaleBar.Label = fmt.Sprintf("%.3g um", panel.ScaleBar.Length)
		if airy > 0 {
			panel.References = []Reference{{
				Kind: ReferenceCircle, Center: Point{}, Radius: airy,
				Color: ColorAiry, Width: 1.2, Dash: []float64{4, 3},
			}}
		}
		g.Panels = append(g.Panels, panel)
	}
	return g, nil
}

// spotDrawOrder returns the paint order of one field's wavelengths: short
// wavelengths first (back), long wavelengths later, and the reference
// wavelength last (front) so its points stay visible where spots overlap.
func spotDrawOrder(waves []types.SpotWavelengthResult, ref float64) []int {
	order := make([]int, 0, len(waves))
	var refIdx []int
	for i, w := range waves {
		isRef := ref > 0 && math.Abs(w.Value-ref) < 1e-12
		if !isRef && ref <= 0 && isDLine(w.Value, w.Label) {
			isRef = true
		}
		if isRef {
			refIdx = append(refIdx, i)
			continue
		}
		order = append(order, i)
	}
	sort.SliceStable(order, func(a, b int) bool {
		return waves[order[a]].Value < waves[order[b]].Value
	})
	return append(order, refIdx...)
}

// spotFieldOrder ranks spot fields for the top-to-bottom sheet order.
func spotFieldOrder(f types.SpotFieldResult) float64 {
	if h := math.Hypot(f.ImageHeight.X, f.ImageHeight.Y); h > 0 {
		return h
	}
	if h := math.Hypot(f.ParaxialImage.X, f.ParaxialImage.Y); h > 0 {
		return h
	}
	return math.Abs(f.FieldAngle)
}

// spotCentroid implements the centroid precedence rule.
func spotCentroid(f types.SpotFieldResult, ref float64, weightsSpecified bool) types.Vec3 {
	if len(f.Wavelengths) == 0 {
		return types.Vec3{}
	}
	if weightsSpecified {
		var wSum, x, y float64
		for _, w := range f.Wavelengths {
			if w.Weight > 0 {
				wSum += w.Weight
				x += w.Weight * w.SpotStats.Centroid.X
				y += w.Weight * w.SpotStats.Centroid.Y
			}
		}
		if wSum > 0 {
			return types.Vec3{X: x / wSum, Y: y / wSum}
		}
	}
	if ref > 0 {
		for _, w := range f.Wavelengths {
			if math.Abs(w.Value-ref) < 1e-12 {
				return w.SpotStats.Centroid
			}
		}
	}
	for _, w := range f.Wavelengths {
		if isDLine(w.Value, w.Label) {
			return w.SpotStats.Centroid
		}
	}
	return f.Wavelengths[0].SpotStats.Centroid
}

func hasSpotImagePoints(points []types.GridPoint) bool {
	for _, gp := range points {
		if gp.ImageX != nil && gp.ImageY != nil {
			return true
		}
	}
	return false
}

func isDLine(value float64, label string) bool {
	switch strings.ToLower(strings.TrimSpace(label)) {
	case "d", "d-line", "d line":
		return true
	}
	return math.Abs(value-0.00058756) < 2e-6
}

func wavelengthLabel(w types.SpotWavelengthResult) string {
	name := strings.TrimSpace(w.Label)
	nm := fmt.Sprintf("%.1f nm", w.Value*1e6)
	if name == "" {
		return nm
	}
	return name + ": " + nm
}

func spotRMSNote(f types.SpotFieldResult, ref float64) string {
	if len(f.Wavelengths) == 0 {
		return ""
	}
	stats := f.Wavelengths[0].SpotStats
	if ref > 0 {
		for _, w := range f.Wavelengths {
			if math.Abs(w.Value-ref) < 1e-12 {
				stats = w.SpotStats
				break
			}
		}
	}
	return fmt.Sprintf("RMS %.3g um", stats.RMS_R*1000)
}

// spotScaleLength picks a 1/2/5 × 10^n length for the panel scale bar.
func spotScaleLength(halfRange float64) float64 {
	if halfRange <= 0 {
		return 1
	}
	return niceCeil(halfRange / 3)
}

// wavelengthColour returns the shared wavelength colour for multi-wavelength
// overlays.
func wavelengthColour(i int) color.NRGBA {
	return spotPalette[i%len(spotPalette)]
}

// wavelengthNM formats a wavelength in mm for a legend or series label.
func wavelengthNM(value float64) string {
	if value <= 0 {
		return "reference"
	}
	return fmt.Sprintf("%.1f nm", value*1e6)
}

// fanWavelengths returns the sorted wavelengths carried by the fields' ray
// fans, or nil for single-wavelength data.
func fanWavelengths(fields []Field) []float64 {
	for _, f := range fields {
		if f.Chief.RayFan == nil || len(f.Chief.RayFan.Wavelengths) < 2 {
			continue
		}
		var vals []float64
		for i := range f.Chief.RayFan.Wavelengths {
			v := f.Chief.RayFan.Wavelengths[i].Value
			if v <= 0 {
				continue
			}
			dup := false
			for _, have := range vals {
				if math.Abs(have-v) <= 1e-12 {
					dup = true
					break
				}
			}
			if !dup {
				vals = append(vals, v)
			}
		}
		if len(vals) > 1 {
			sort.Float64s(vals)
			return vals
		}
	}
	return nil
}

// fanForWavelength picks one wavelength's fan from a multi-wavelength chief
// ray, or the top-level reference fan when the data is single-wavelength.
func fanForWavelength(f types.ChiefRayResult, value float64, multi bool) *types.RayFan {
	if f.RayFan == nil {
		return nil
	}
	if !multi {
		return f.RayFan
	}
	for i := range f.RayFan.Wavelengths {
		w := &f.RayFan.Wavelengths[i]
		if math.Abs(w.Value-value) <= 1e-12 {
			return &types.RayFan{Meridional: w.Meridional, Sagittal: w.Sagittal, Rotated: w.Rotated}
		}
	}
	return nil
}

type fanSeries struct {
	kind   string
	label  string
	color  color.NRGBA
	points []Point
}

// fanSeriesForRayFan extracts the fan curves from one ray fan without
// normalizing the pupil coordinate. All series of a field share the colour of
// their wavelength (or the single curve colour).
func fanSeriesForRayFan(rf *types.RayFan, col color.NRGBA, labelSuffix string) []fanSeries {
	if rf == nil {
		return nil
	}
	var out []fanSeries
	add := func(points []types.FanPoint, angleRad float64, kind, label string) {
		if len(points) == 0 {
			return
		}
		cosA, sinA := math.Cos(angleRad), math.Sin(angleRad)
		s := fanSeries{kind: kind, label: label, color: col}
		for _, p := range points {
			t := p.PupilX*cosA + p.PupilY*sinA
			v := (p.EX*cosA + p.EY*sinA) * 1000 // mm -> um
			s.points = append(s.points, Point{X: t, Y: v})
		}
		if len(s.points) == 0 {
			return
		}
		out = append(out, s)
	}
	add(rf.Sagittal, 0, "sagittal", "sagittal"+labelSuffix)
	add(rf.Meridional, math.Pi/2, "meridional", "meridional"+labelSuffix)
	for _, rf := range rf.Rotated {
		label := fmt.Sprintf("rot %.3g deg", rf.AngleDeg)
		add(rf.Points, rf.AngleDeg*math.Pi/180, "rot:"+label, label+labelSuffix)
	}
	return out
}

// Transverse builds the transverse ray-aberration sheet: meridional EY and
// sagittal EX against the normalized pupil, in micrometres. Meridional and
// sagittal share one colour; multi-wavelength data is coloured per wavelength.
func Transverse(fields []Field, opts Options) (*Graph, error) {
	if len(fields) == 0 {
		return nil, fmt.Errorf("no chief fields to draw")
	}
	if !HasRayFan(fields) {
		return nil, fmt.Errorf("no ray_fan in chief_rays (run chief --ray-fan)")
	}

	// Always list the largest field angle first, top to bottom.
	sorted := append([]Field(nil), fields...)
	sort.SliceStable(sorted, func(i, j int) bool {
		return math.Abs(sorted[i].Chief.FieldAngle) > math.Abs(sorted[j].Chief.FieldAngle)
	})

	vals := fanWavelengths(fields)
	multi := len(vals) > 1
	var waveLabels []string
	var waveColors []color.NRGBA
	if multi {
		for i, v := range vals {
			waveLabels = append(waveLabels, wavelengthNM(v))
			waveColors = append(waveColors, wavelengthColour(i))
		}
	} else {
		waveLabels = []string{legendLabel(opts)}
		waveColors = []color.NRGBA{ColorMeridional}
	}

	const unit = "um"
	g := &Graph{
		Kind:     KindTransverse,
		Title:    "Transverse ray aberration",
		Subtitle: opts.heading() + " | x = normalized pupil | shared Y scale (um) | meridional and sagittal separate",
		Width:    opts.width(),
		Columns:  2,
		Meta:     map[string]string{"graph": string(KindTransverse)},
	}
	for i, label := range waveLabels {
		g.Legend = append(g.Legend, LegendItem{Label: label, Color: waveColors[i], Symbol: LegendLine})
	}

	type transPanel struct {
		f      Field
		curves []fanSeries
	}
	var tpanels []transPanel
	for _, f := range sorted {
		var curves []fanSeries
		for wi, w := range waveLabels {
			waveValue := 0.0
			if multi {
				waveValue = vals[wi]
			} else {
				waveValue = opts.WavelengthMM
			}
			fan := fanForWavelength(f.Chief, waveValue, multi)
			if fan == nil {
				continue
			}
			suffix := ""
			if multi {
				suffix = " " + w
			}
			curves = append(curves, fanSeriesForRayFan(fan, waveColors[wi], suffix)...)
		}

		// Normalize the pupil coordinate by the largest traced height across
		// every wavelength and orientation of this field.
		maxT := 0.0
		for _, cs := range curves {
			for _, p := range cs.points {
				if a := math.Abs(p.X); a > maxT {
					maxT = a
				}
			}
		}
		if maxT <= 0 {
			maxT = 1
		}
		for i := range curves {
			for j := range curves[i].points {
				curves[i].points[j].X /= maxT
			}
		}

		tpanels = append(tpanels, transPanel{f: f, curves: curves})
	}
	// One shared Y scale for every field and orientation panel.
	sharedLimit := 0.0
	for _, tp := range tpanels {
		for _, cs := range tp.curves {
			sharedLimit = math.Max(sharedLimit, seriesMaxAbs(cs))
		}
	}
	if opts.AberrationYLimitUM > 0 {
		sharedLimit = opts.AberrationYLimitUM
	}
	sharedY := symmetricAxis(sharedLimit, "", unit)
	for _, tp := range tpanels {
		f, curves := tp.f, tp.curves
		addPanel := func(kind, suffix string) {
			panel := Panel{
				Title: fmt.Sprintf("Field %d: %s — %s", f.Index+1, formatAngle(f.Chief.FieldAngle), suffix),
				XAxis: Axis{Label: "normalized pupil", Min: -1, Max: 1, Ticks: linearTicks(-1, 1, 4)},
				YAxis: sharedY,
			}
			limit := 0.0
			for _, cs := range curves {
				if cs.kind != kind {
					continue
				}
				panel.Series = append(panel.Series, Series{
					Label: cs.label, Color: cs.color, Width: 1.8, Points: cs.points,
				})
				limit = math.Max(limit, seriesMaxAbs(cs))
			}
			if limit > 0 {
				panel.Note = fmt.Sprintf("max %.3g %s", limit, unit)
			} else {
				panel.Note = "no ray fan data"
			}
			g.Panels = append(g.Panels, panel)
		}

		addPanel("meridional", "meridional EY")
		addPanel("sagittal", "sagittal EX")
		seenRot := map[string]bool{}
		for _, cs := range curves {
			if !strings.HasPrefix(cs.kind, "rot:") || seenRot[cs.kind] {
				continue
			}
			seenRot[cs.kind] = true
			label := strings.TrimPrefix(cs.kind, "rot:")
			addPanel(cs.kind, label)
		}
	}
	return g, nil
}

func seriesMaxAbs(s fanSeries) float64 {
	m := 0.0
	for _, p := range s.points {
		if a := math.Abs(p.Y); a > m {
			m = a
		}
	}
	return m
}

func (f Field) spotPoints() []Point {
	var raw []Point
	for _, gp := range f.Chief.GridPoints {
		if gp.ImageX == nil || gp.ImageY == nil {
			continue
		}
		raw = append(raw, Point{X: *gp.ImageX, Y: *gp.ImageY})
	}
	if len(raw) == 0 {
		return nil
	}

	cx, cy := 0.0, 0.0
	if f.Chief.SpotStats != nil {
		cx, cy = f.Chief.SpotStats.Centroid.X, f.Chief.SpotStats.Centroid.Y
	} else {
		for _, p := range raw {
			cx += p.X
			cy += p.Y
		}
		cx /= float64(len(raw))
		cy /= float64(len(raw))
	}

	out := make([]Point, len(raw))
	for i, p := range raw {
		out[i] = Point{X: (p.X - cx) * 1000, Y: (p.Y - cy) * 1000}
	}
	return out
}

func airyRadiusUM(opts Options) float64 {
	if opts.WavelengthMM <= 0 || opts.FNumber <= 0 {
		return 0
	}
	return 1.22 * opts.WavelengthMM * opts.FNumber * 1000
}

func formatAngle(a float64) string {
	if math.Abs(a) < 5e-4 {
		return "0 deg"
	}
	return fmt.Sprintf("%.1f deg", a)
}
