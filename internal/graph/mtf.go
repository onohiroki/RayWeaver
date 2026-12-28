package graph

import (
	"fmt"
	"image/color"
	"math"
	"sort"
	"strings"

	"github.com/onohiroki/rayweaver/internal/types"
)

// MTFField is one MTF result loaded from a `psf --yaml` file: one field,
// wavelength (or spectral curve) and its full sagittal/tangential curves.
type MTFField struct {
	Index          int
	Angle          float64
	ImageHeightMM  float64
	HasImageHeight bool
	WavelengthMM   float64
	SpectralCurve  string
	Polarization   string
	Summary        types.PSFMTFSummary
}

// MTFXAxis selects the horizontal axis of the MTF sheet.
type MTFXAxis uint8

const (
	// MTFXFrequency plots MTF against spatial frequency (one panel per result).
	MTFXFrequency MTFXAxis = iota
	// MTFXField plots MTF against field angle/image height, with one curve per
	// requested spatial frequency.
	MTFXField
)

// MTFFieldAxis selects the field coordinate on the horizontal axis.
type MTFFieldAxis uint8

const (
	MTFFieldAxisAuto MTFFieldAxis = iota
	MTFFieldAxisImageHeight
	MTFFieldAxisFieldAngle
)

// MTFOptions configures the field-axis mode.
type MTFOptions struct {
	XAxis        MTFXAxis
	FieldAxis    MTFFieldAxis
	Frequencies  []float64 // cycles/mm; empty means 10
	MaxFrequency float64   // frequency-axis maximum; 0 means 100 cycles/mm
}

// MTF builds the modulation-transfer-function sheet. One panel is drawn per
// loaded result; sagittal is solid and tangential dashed. The pipeline document
// only carries MTF thresholds, so the full curves come from the psf --yaml
// files (the command resolves them and passes them in).
func MTF(fields []MTFField, opts Options, mtfOpts MTFOptions) (*Graph, error) {
	if len(fields) == 0 {
		return nil, fmt.Errorf("no MTF results to draw")
	}
	if mtfOpts.XAxis == MTFXField {
		return mtfFieldSheet(fields, opts, mtfOpts)
	}
	return mtfFrequencySheet(fields, opts, mtfOpts)
}

func mtfFrequencySheet(fields []MTFField, opts Options, mtfOpts MTFOptions) (*Graph, error) {
	maxFreq := mtfOpts.MaxFrequency
	if maxFreq <= 0 {
		maxFreq = 100
	}
	haveCurve := false
	for _, f := range fields {
		if len(curvePoints(f.Summary.Sagittal.Curve)) > 0 || len(curvePoints(f.Summary.Tangential.Curve)) > 0 {
			haveCurve = true
		}
	}
	if !haveCurve {
		return nil, fmt.Errorf("MTF curves are empty (run analysis psf --yaml FILE and let the canonical psf result point at the files)")
	}

	g := &Graph{
		Kind:     KindMTF,
		Title:    "Modulation transfer function",
		Subtitle: "sagittal solid, tangential dashed | fields overlaid",
		Width:    opts.width(),
		Wide:     true,
		Meta:     map[string]string{"graph": string(KindMTF), "mtf-axis": "frequency"},
	}
	panel := Panel{
		Title: "MTF vs spatial frequency",
		XAxis: Axis{
			Label: "spatial frequency", Unit: "cycles/mm",
			Min: 0, Max: maxFreq, Ticks: linearTicks(0, maxFreq, 5),
		},
		YAxis: Axis{Label: "MTF", Min: 0, Max: 1.05, Ticks: linearTicks(0, 1, 5)},
	}
	for i, f := range fields {
		sag := curvePoints(f.Summary.Sagittal.Curve)
		tan := curvePoints(f.Summary.Tangential.Curve)
		if len(sag) == 0 && len(tan) == 0 {
			continue
		}
		col := analysisPalette[i%len(analysisPalette)]
		lbl := formatAngle(f.Angle)
		if f.WavelengthMM > 0 {
			lbl += fmt.Sprintf(" %.1f nm", f.WavelengthMM*1e6)
		}
		if f.Polarization != "" && f.Polarization != string(types.PolRCP) {
			lbl += " " + f.Polarization
		}
		if len(sag) > 0 {
			label := lbl + " sagittal"
			panel.Series = append(panel.Series, Series{Label: label, Color: col, Width: 1.6, Points: sag})
			g.Legend = append(g.Legend, LegendItem{Label: label, Color: col, Symbol: LegendLine})
		}
		if len(tan) > 0 {
			label := lbl + " tangential"
			panel.Series = append(panel.Series, Series{Label: label, Color: col, Width: 1.6, Dash: []float64{4, 3}, Points: tan})
			g.Legend = append(g.Legend, LegendItem{Label: label, Color: col, Symbol: LegendLine, Dash: []float64{4, 3}})
		}
	}
	if len(panel.Series) == 0 {
		return nil, fmt.Errorf("MTF curves are empty")
	}
	g.Panels = []Panel{panel}
	return g, nil
}

// mtfFieldSheet plots MTF against field angle/image height. One panel is drawn
// per wavelength group; each requested spatial frequency contributes a
// sagittal (solid) and tangential (dashed) curve.
func mtfFieldSheet(fields []MTFField, opts Options, mtfOpts MTFOptions) (*Graph, error) {
	freqs := append([]float64(nil), mtfOpts.Frequencies...)
	if len(freqs) == 0 {
		freqs = []float64{10, 30}
	}
	for _, f := range freqs {
		if f <= 0 || math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, fmt.Errorf("MTF frequencies must be positive (got %g)", f)
		}
	}
	sort.Float64s(freqs)
	freqs = uniqueFloats(freqs)

	g := &Graph{
		Kind:     KindMTF,
		Title:    "MTF vs field",
		Subtitle: "sagittal solid, tangential dashed | " + freqList(freqs),
		Width:    opts.width(),
		Meta:     map[string]string{"graph": string(KindMTF), "mtf-axis": "field"},
	}
	for i, f := range freqs {
		g.Legend = append(g.Legend, LegendItem{
			Label: fmt.Sprintf("%.3g c/mm", f), Color: mtfFreqColor(i), Symbol: LegendLine,
		})
	}
	styleColor := color.NRGBA{105, 105, 105, 255}
	g.Legend = append(g.Legend,
		LegendItem{Label: "sagittal", Color: styleColor, Symbol: LegendLine},
		LegendItem{Label: "tangential", Color: styleColor, Symbol: LegendLine, Dash: []float64{4, 3}},
	)

	groups := groupMTFFields(fields)
	any := false
	for _, grp := range groups {
		useImageHeight := false
		switch mtfOpts.FieldAxis {
		case MTFFieldAxisImageHeight:
			useImageHeight = true
			for _, f := range grp {
				if !f.HasImageHeight {
					return nil, fmt.Errorf("MTF field-axis image-height needs chief image heights; field %d has none (run chief first)", f.Index)
				}
			}
		case MTFFieldAxisFieldAngle:
			useImageHeight = false
		default:
			useImageHeight = true
			for _, f := range grp {
				if !f.HasImageHeight {
					useImageHeight = false
					break
				}
			}
		}
		sort.SliceStable(grp, func(i, j int) bool { return fieldPos(grp[i], useImageHeight) < fieldPos(grp[j], useImageHeight) })
		xVals := make([]float64, 0, len(grp))
		for _, f := range grp {
			xVals = append(xVals, fieldPos(f, useImageHeight))
		}
		xTicks := uniqueFloats(append([]float64(nil), xVals...))
		if len(xTicks) > 6 {
			xTicks = linearTicks(xTicks[0], xTicks[len(xTicks)-1], 4)
		}
		axisLabel, unit := "field angle", "deg"
		if useImageHeight {
			axisLabel, unit = "image height", "mm"
		}
		xMin, xMax := 0.0, 1.0
		if len(xVals) > 0 {
			xMin = xVals[0]
			xMax = xVals[len(xVals)-1]
			if xMax <= xMin {
				xMax = xMin + 1
			}
		}
		panel := Panel{
			Title: "MTF",
			Note:  mtfNote(grp[0]),
			XAxis: Axis{Label: axisLabel, Unit: unit, Min: xMin, Max: xMax, Ticks: xTicks},
			YAxis: Axis{Label: "MTF", Min: 0, Max: 1.05, Ticks: linearTicks(0, 1, 5)},
		}
		for i, f := range freqs {
			col := mtfFreqColor(i)
			sag, tan := make([]Point, 0, len(grp)), make([]Point, 0, len(grp))
			for _, field := range grp {
				x := fieldPos(field, useImageHeight)
				if y, ok := sampleCurve(field.Summary.Sagittal.Curve, f); ok {
					sag = append(sag, Point{X: x, Y: y})
				}
				if y, ok := sampleCurve(field.Summary.Tangential.Curve, f); ok {
					tan = append(tan, Point{X: x, Y: y})
				}
			}
			if len(sag) > 0 {
				panel.Series = append(panel.Series, Series{Label: fmt.Sprintf("%.3g c/mm sag", f), Color: col, Width: 1.8, Points: sag})
				any = true
			}
			if len(tan) > 0 {
				panel.Series = append(panel.Series, Series{Label: fmt.Sprintf("%.3g c/mm tan", f), Color: col, Width: 1.8, Dash: []float64{4, 3}, Points: tan})
				any = true
			}
		}
		g.Panels = append(g.Panels, panel)
	}
	if !any {
		return nil, fmt.Errorf("no MTF samples at the requested frequencies %v", freqs)
	}
	return g, nil
}

func groupMTFFields(fields []MTFField) [][]MTFField {
	var order []string
	byKey := map[string][]MTFField{}
	for _, f := range fields {
		key := mtfGroupKey(f)
		if _, ok := byKey[key]; !ok {
			order = append(order, key)
		}
		byKey[key] = append(byKey[key], f)
	}
	out := make([][]MTFField, 0, len(order))
	for _, key := range order {
		out = append(out, byKey[key])
	}
	return out
}

func mtfGroupKey(f MTFField) string {
	pol := strings.ToUpper(strings.TrimSpace(f.Polarization))
	if f.SpectralCurve != "" {
		return "spec:" + f.SpectralCurve + "|" + pol
	}
	return fmt.Sprintf("wl:%.12g|%s", f.WavelengthMM, pol)
}

func fieldPos(f MTFField, imageHeight bool) float64 {
	if imageHeight {
		return f.ImageHeightMM
	}
	return math.Abs(f.Angle)
}

func freqList(freqs []float64) string {
	parts := make([]string, len(freqs))
	for i, f := range freqs {
		parts[i] = fmt.Sprintf("%.3g c/mm", f)
	}
	return strings.Join(parts, ", ")
}

func mtfFreqColor(i int) color.NRGBA {
	palette := []color.NRGBA{
		{31, 119, 180, 255},
		{214, 39, 40, 255},
		{44, 160, 44, 255},
		{255, 127, 14, 255},
		{148, 103, 189, 255},
		{23, 190, 207, 255},
	}
	return palette[i%len(palette)]
}

func uniqueFloats(v []float64) []float64 {
	if len(v) == 0 {
		return nil
	}
	sort.Float64s(v)
	out := []float64{v[0]}
	for _, x := range v[1:] {
		if math.Abs(x-out[len(out)-1]) > 1e-12 {
			out = append(out, x)
		}
	}
	return out
}

// sampleCurve linearly interpolates an MTF curve at frequency f.
func sampleCurve(curve []types.PSFMTFPoint, f float64) (float64, bool) {
	pts := curvePoints(curve)
	if len(pts) == 0 || f < pts[0].X-1e-9 || f > pts[len(pts)-1].X+1e-9 {
		return 0, false
	}
	for i := range pts {
		if math.Abs(pts[i].X-f) < 1e-9 {
			return pts[i].Y, true
		}
		if i+1 < len(pts) && pts[i].X < f && f < pts[i+1].X {
			dx := pts[i+1].X - pts[i].X
			if dx <= 0 {
				return pts[i].Y, true
			}
			t := (f - pts[i].X) / dx
			return pts[i].Y + t*(pts[i+1].Y-pts[i].Y), true
		}
	}
	return 0, false
}

func curvePoints(curve []types.PSFMTFPoint) []Point {
	pts := make([]Point, 0, len(curve))
	for _, p := range curve {
		if p.Frequency < 0 || math.IsNaN(p.Frequency) || math.IsInf(p.Frequency, 0) ||
			math.IsNaN(p.MTF) || math.IsInf(p.MTF, 0) {
			continue
		}
		pts = append(pts, Point{X: p.Frequency, Y: p.MTF})
	}
	sort.SliceStable(pts, func(i, j int) bool { return pts[i].X < pts[j].X })
	return pts
}

func mtfNote(f MTFField) string {
	var note string
	if f.SpectralCurve != "" {
		note = f.SpectralCurve
	} else if f.WavelengthMM > 0 {
		note = fmt.Sprintf("lambda = %.1f nm", f.WavelengthMM*1e6)
	}
	if f.Polarization != "" {
		if note != "" {
			note += " | "
		}
		note += f.Polarization
	}
	return note
}
