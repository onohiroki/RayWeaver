package graph

import (
	"fmt"
	"image/color"
	"math"
	"sort"
)

// PowerSeries is one element-powers fingerprint: a label, the merit (or seed
// score) that places its baseline, and the thin-lens power of each element in
// system order (1/mm).
type PowerSeries struct {
	Label  string
	Merit  float64
	Powers []float64
}

// powerMeritScale is the vertical offset per 1/mm of element power in the
// log10-merit coordinate, matching the escape demo's chart convention.
const powerMeritScale = 6.0

var powerBaselineColor = color.NRGBA{185, 185, 185, 255}

// ElementPowers builds the element-powers chart: one line per local minimum
// or seed over the element index, offset from that candidate's merit baseline
// (base + 6 × power), with a faint horizontal rule at each baseline
// (log10 merit, higher is better). source names where the series came from.
func ElementPowers(series []PowerSeries, opts Options, source string) (*Graph, error) {
	var valid []PowerSeries
	maxN := 0
	for _, s := range series {
		if len(s.Powers) == 0 {
			continue
		}
		valid = append(valid, s)
		if len(s.Powers) > maxN {
			maxN = len(s.Powers)
		}
	}
	if len(valid) == 0 || maxN == 0 {
		return nil, fmt.Errorf("no element_powers data to draw")
	}
	sort.SliceStable(valid, func(i, j int) bool { return valid[i].Merit < valid[j].Merit })

	baseOf := func(merit float64) float64 {
		if merit <= 0 {
			return -30
		}
		return math.Log10(merit)
	}

	g := &Graph{
		Kind:     KindElementPowers,
		Title:    "Element powers",
		Subtitle: source + " | y = log10(merit) + 6 × element power (1/mm) | faint lines = merit baselines",
		Width:    opts.width(),
		Columns:  1,
		Wide:     true,
		Meta:     map[string]string{"graph": string(KindElementPowers)},
	}

	xMin, xMax := 0.5, float64(maxN)+0.5
	var baselines []Series
	var curves []Series
	yMin, yMax := math.Inf(1), math.Inf(-1)
	for i, s := range valid {
		col := spotPalette[i%len(spotPalette)]
		label := s.Label
		if label == "" {
			label = fmt.Sprintf("series %d", i)
		}
		base := baseOf(s.Merit)
		g.Legend = append(g.Legend, LegendItem{Label: label, Color: col, Symbol: LegendLine})
		baselines = append(baselines, Series{
			Color: powerBaselineColor, Width: 1,
			Points: []Point{{X: xMin, Y: base}, {X: xMax, Y: base}},
		})
		pts := make([]Point, len(s.Powers))
		for ei, p := range s.Powers {
			y := base + p*powerMeritScale
			pts[ei] = Point{X: float64(ei + 1), Y: y}
			yMin = math.Min(yMin, y)
			yMax = math.Max(yMax, y)
		}
		curves = append(curves, Series{Label: label, Color: col, Width: 2.2, Points: pts})
	}
	// Include the baseline rules in the y range so they are never clipped.
	for _, b := range baselines {
		for _, p := range b.Points {
			yMin = math.Min(yMin, p.Y)
			yMax = math.Max(yMax, p.Y)
		}
	}
	if yMax-yMin < 0.5 {
		mid := (yMin + yMax) / 2
		yMin, yMax = mid-0.25, mid+0.25
	}
	pad := (yMax - yMin) * 0.06
	yMin -= pad
	yMax += pad

	xticks := make([]float64, maxN)
	for i := range xticks {
		xticks[i] = float64(i + 1)
	}
	panel := Panel{
		Title: "Element power curves",
		Note:  fmt.Sprintf("%d series | x = element (1..%d)", len(valid), maxN),
		XAxis: Axis{
			Label: "element", Min: xMin, Max: xMax, Ticks: xticks,
		},
		YAxis: Axis{
			Label: "log10(merit) + offset", Min: yMin, Max: yMax,
			Ticks: linearTicks(yMin, yMax, 4),
		},
		Series: append(append([]Series(nil), baselines...), curves...),
	}
	g.Panels = append(g.Panels, panel)
	return g, nil
}
