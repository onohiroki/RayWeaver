package graph

import (
	"fmt"
	"math"
	"sort"

	"github.com/hiroki/rayweaver/internal/types"
)

// MTFField is one MTF result loaded from a `psf --yaml` file: one field,
// wavelength (or spectral curve) and its full sagittal/tangential curves.
type MTFField struct {
	Index         int
	Angle         float64
	WavelengthMM  float64
	SpectralCurve string
	Polarization  string
	Summary       types.PSFMTFSummary
}

// MTF builds the modulation-transfer-function sheet. One panel is drawn per
// loaded result; sagittal is solid and tangential dashed. The pipeline document
// only carries MTF thresholds, so the full curves come from the psf --yaml
// files (the command resolves them and passes them in).
func MTF(fields []MTFField, opts Options) (*Graph, error) {
	if len(fields) == 0 {
		return nil, fmt.Errorf("no MTF results to draw")
	}

	maxFreq := 0.0
	for _, f := range fields {
		for _, p := range curvePoints(f.Summary.Sagittal.Curve) {
			maxFreq = math.Max(maxFreq, p.X)
		}
		for _, p := range curvePoints(f.Summary.Tangential.Curve) {
			maxFreq = math.Max(maxFreq, p.X)
		}
	}
	if maxFreq <= 0 {
		return nil, fmt.Errorf("MTF curves are empty (run psf --yaml FILE and pass --mtf-file, or let psf_results[].output_file point at the files)")
	}
	maxFreq = niceCeil(maxFreq)

	g := &Graph{
		Kind:     KindMTF,
		Title:    "Modulation transfer function",
		Subtitle: "sagittal solid, tangential dashed | per-panel curves from psf --yaml",
		Width:    opts.width(),
		Legend: []LegendItem{
			{Label: "sagittal", Color: ColorMTFSag, Symbol: LegendLine},
			{Label: "tangential", Color: ColorMTFTan, Symbol: LegendLine, Dash: []float64{4, 3}},
		},
		Meta: map[string]string{"graph": string(KindMTF)},
	}

	for _, f := range fields {
		sag := curvePoints(f.Summary.Sagittal.Curve)
		tan := curvePoints(f.Summary.Tangential.Curve)
		if len(sag) == 0 && len(tan) == 0 {
			return nil, fmt.Errorf("field %d has no MTF curves (run psf --yaml FILE)", f.Index)
		}
		panel := Panel{
			Title: fmt.Sprintf("Field %d: %s", f.Index+1, formatAngle(f.Angle)),
			Note:  mtfNote(f),
			XAxis: Axis{
				Label: "spatial frequency", Unit: "cycles/mm",
				Min: 0, Max: maxFreq, Ticks: linearTicks(0, maxFreq, 4),
			},
			YAxis: Axis{Label: "MTF", Min: 0, Max: 1.05, Ticks: linearTicks(0, 1, 5)},
		}
		if len(sag) > 0 {
			panel.Series = append(panel.Series, Series{
				Label: "sagittal", Color: ColorMTFSag, Width: 1.8, Points: sag,
			})
		}
		if len(tan) > 0 {
			panel.Series = append(panel.Series, Series{
				Label: "tangential", Color: ColorMTFTan, Width: 1.8, Dash: []float64{4, 3}, Points: tan,
			})
		}
		g.Panels = append(g.Panels, panel)
	}

	return g, nil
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
