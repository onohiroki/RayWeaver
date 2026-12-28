// Package plot implements a small, data-oriented 2D plotting specification on
// top of internal/graph and the gg/gg-svg renderer. It is intentionally
// independent of RayWeaver's domain data: callers provide numeric points or a
// numeric matrix, and the package handles auto axes, colours, markers, panels
// and SVG/PNG rendering.
package plot

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/color"
	"math"
	"strconv"
	"strings"

	"github.com/onohiroki/rayweaver/internal/graph"
	"github.com/onohiroki/rayweaver/internal/graph/ggrender"
	"github.com/onohiroki/rayweaver/internal/svgmeta"
)

// Spec is the JSON-serialisable plot description produced by the macro layer.
type Spec struct {
	Title    string  `json:"title,omitempty"`
	Subtitle string  `json:"subtitle,omitempty"`
	Width    int     `json:"width,omitempty"`
	Columns  int     `json:"columns,omitempty"`
	Legend   *bool   `json:"legend,omitempty"`
	Panels   []Panel `json:"panels"`
}

// Panel describes one plot panel.
type Panel struct {
	Title   string          `json:"title,omitempty"`
	Note    string          `json:"note,omitempty"`
	XLabel  string          `json:"x_label,omitempty"`
	YLabel  string          `json:"y_label,omitempty"`
	XUnit   string          `json:"x_unit,omitempty"`
	YUnit   string          `json:"y_unit,omitempty"`
	XRange  []float64       `json:"x_range,omitempty"`
	YRange  []float64       `json:"y_range,omitempty"`
	Series  []LineSeries    `json:"series,omitempty"`
	Scatter []ScatterSeries `json:"scatter,omitempty"`
	Heatmap *Heatmap        `json:"heatmap,omitempty"`
}

// LineSeries is one polyline.
type LineSeries struct {
	Label      string      `json:"label,omitempty"`
	Color      string      `json:"color,omitempty"`
	Width      float64     `json:"width,omitempty"`
	Dash       []float64   `json:"dash,omitempty"`
	Marker     string      `json:"marker,omitempty"`
	MarkerSize float64     `json:"marker_size,omitempty"`
	Points     [][]float64 `json:"points"`
}

// ScatterSeries is one set of point markers.
type ScatterSeries struct {
	Label  string      `json:"label,omitempty"`
	Color  string      `json:"color,omitempty"`
	Marker string      `json:"marker,omitempty"`
	Radius float64     `json:"radius,omitempty"`
	Points [][]float64 `json:"points"`
}

// Heatmap is a row-major scalar grid. Values[0] is the row at Y0 (bottom).
type Heatmap struct {
	Values   [][]float64 `json:"values"`
	X0       float64     `json:"x0,omitempty"`
	Y0       float64     `json:"y0,omitempty"`
	DX       float64     `json:"dx,omitempty"`
	DY       float64     `json:"dy,omitempty"`
	Palette  string      `json:"palette,omitempty"`
	Min      *float64    `json:"min,omitempty"`
	Max      *float64    `json:"max,omitempty"`
	Colorbar *bool       `json:"colorbar,omitempty"`
}

// UnmarshalJSON accepts null cells as missing/NaN cells; JSON has no NaN token.
func (h *Heatmap) UnmarshalJSON(data []byte) error {
	type rawHeatmap struct {
		Values   [][]*float64 `json:"values"`
		X0       float64      `json:"x0"`
		Y0       float64      `json:"y0"`
		DX       float64      `json:"dx"`
		DY       float64      `json:"dy"`
		Palette  string       `json:"palette"`
		Min      *float64     `json:"min"`
		Max      *float64     `json:"max"`
		Colorbar *bool        `json:"colorbar"`
	}
	var raw rawHeatmap
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		return err
	}
	h.Values = make([][]float64, len(raw.Values))
	for i, row := range raw.Values {
		h.Values[i] = make([]float64, len(row))
		for j, v := range row {
			if v == nil {
				h.Values[i][j] = math.NaN()
			} else {
				h.Values[i][j] = *v
			}
		}
	}
	h.X0, h.Y0, h.DX, h.DY = raw.X0, raw.Y0, raw.DX, raw.DY
	h.Palette = raw.Palette
	h.Min, h.Max, h.Colorbar = raw.Min, raw.Max, raw.Colorbar
	return nil
}

// Decode parses a JSON plot spec, rejecting unknown fields so typos are
// reported instead of silently ignored.
func Decode(data []byte) (Spec, error) {
	var spec Spec
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&spec); err != nil {
		return Spec{}, fmt.Errorf("invalid plot spec: %w", err)
	}
	return spec, nil
}

var defaultPalette = []color.NRGBA{
	{31, 119, 180, 255},
	{255, 127, 14, 255},
	{44, 160, 44, 255},
	{214, 39, 40, 255},
	{148, 103, 189, 255},
	{140, 86, 75, 255},
	{227, 119, 194, 255},
	{127, 127, 127, 255},
	{188, 189, 34, 255},
	{23, 190, 207, 255},
}

var namedColors = map[string]color.NRGBA{
	"black":   {0, 0, 0, 255},
	"white":   {255, 255, 255, 255},
	"red":     {214, 39, 40, 255},
	"green":   {44, 160, 44, 255},
	"blue":    {31, 119, 180, 255},
	"orange":  {255, 127, 14, 255},
	"purple":  {148, 103, 189, 255},
	"brown":   {140, 86, 75, 255},
	"pink":    {227, 119, 194, 255},
	"gray":    {127, 127, 127, 255},
	"grey":    {127, 127, 127, 255},
	"olive":   {188, 189, 34, 255},
	"cyan":    {23, 190, 207, 255},
	"magenta": {227, 119, 194, 255},
}

func parseColor(s string) (color.NRGBA, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" {
		return color.NRGBA{}, fmt.Errorf("empty colour")
	}
	if c, ok := namedColors[s]; ok {
		return c, nil
	}
	if strings.HasPrefix(s, "#") {
		h := strings.TrimPrefix(s, "#")
		if len(h) == 3 {
			h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
		}
		if len(h) != 6 && len(h) != 8 {
			return color.NRGBA{}, fmt.Errorf("invalid colour %q (want #rgb, #rrggbb or #rrggbbaa)", s)
		}
		v, err := strconv.ParseUint(h, 16, 32)
		if err != nil {
			return color.NRGBA{}, fmt.Errorf("invalid colour %q", s)
		}
		if len(h) == 6 {
			return color.NRGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}, nil
		}
		return color.NRGBA{uint8(v >> 24), uint8(v >> 16), uint8(v >> 8), uint8(v)}, nil
	}
	return color.NRGBA{}, fmt.Errorf("unknown colour %q (use a hex colour or a basic colour name)", s)
}

func parseMarker(s string) (graph.MarkerShape, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "square":
		return graph.MarkerSquare, nil
	case "circle", "dot":
		return graph.MarkerCircle, nil
	case "triangle", "tri":
		return graph.MarkerTriangle, nil
	case "cross", "x":
		return graph.MarkerCross, nil
	default:
		return graph.MarkerSquare, fmt.Errorf("unknown marker %q (want square, circle, triangle or cross)", s)
	}
}

func parsePalette(s string) (graph.HeatmapPalette, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "pseudo", "sequential", "heat":
		return graph.HeatmapPseudo, nil
	case "diverging", "opd":
		return graph.HeatmapDiverging, nil
	default:
		return graph.HeatmapPseudo, fmt.Errorf("unknown heatmap palette %q (want sequential or diverging)", s)
	}
}

func finite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func parsePoints(points [][]float64, what string) ([]graph.Point, error) {
	out := make([]graph.Point, len(points))
	for i, pt := range points {
		if len(pt) != 2 {
			return nil, fmt.Errorf("%s point %d has %d coordinates, want [x, y]", what, i, len(pt))
		}
		if !finite(pt[0]) || !finite(pt[1]) {
			return nil, fmt.Errorf("%s point %d is not finite", what, i)
		}
		out[i] = graph.Point{X: pt[0], Y: pt[1]}
	}
	return out, nil
}

func parseRange(r []float64, what string) (float64, float64, bool, error) {
	if len(r) == 0 {
		return 0, 0, false, nil
	}
	if len(r) != 2 || !finite(r[0]) || !finite(r[1]) || r[1] <= r[0] {
		return 0, 0, false, fmt.Errorf("%s must be [min, max] with min < max", what)
	}
	return r[0], r[1], true, nil
}

func niceAxis(lo, hi float64) (float64, float64, []float64) {
	if !finite(lo) || !finite(hi) {
		lo, hi = 0, 1
	}
	if hi <= lo {
		d := math.Abs(lo) * 0.1
		if d == 0 {
			d = 1
		}
		lo -= d
		hi += d
	}
	span := hi - lo
	pad := span * 0.05
	lo -= pad
	hi += pad
	raw := (hi - lo) / 5
	mag := math.Pow(10, math.Floor(math.Log10(raw)))
	norm := raw / mag
	step := mag
	switch {
	case norm <= 1:
		step = mag
	case norm <= 2:
		step = 2 * mag
	case norm <= 5:
		step = 5 * mag
	default:
		step = 10 * mag
	}
	nlo := math.Floor(lo/step) * step
	nhi := math.Ceil(hi/step) * step
	var ticks []float64
	for v := nlo; v <= nhi+step*1e-9; v += step {
		if len(ticks) >= 24 {
			ticks = ticks[:0]
			break
		}
		ticks = append(ticks, v)
	}
	if len(ticks) < 2 {
		nlo, nhi = lo, hi
		ticks = []float64{nlo, (nlo + nhi) / 2, nhi}
	}
	return nlo, nhi, ticks
}

func buildAxis(label, unit string, explicit []float64, lo, hi float64, hasData bool, what string) (graph.Axis, error) {
	emin, emax, ok, err := parseRange(explicit, what)
	if err != nil {
		return graph.Axis{}, err
	}
	if ok {
		ticks := make([]float64, 5)
		for i := range ticks {
			ticks[i] = emin + (emax-emin)*float64(i)/float64(len(ticks)-1)
		}
		return graph.Axis{Label: label, Unit: unit, Min: emin, Max: emax, Ticks: ticks}, nil
	}
	if !hasData {
		lo, hi = 0, 1
	}
	lo, hi, ticks := niceAxis(lo, hi)
	return graph.Axis{Label: label, Unit: unit, Min: lo, Max: hi, Ticks: ticks}, nil
}

func addLegend(g *graph.Graph, seen map[string]bool, item graph.LegendItem) {
	if item.Label == "" {
		return
	}
	key := fmt.Sprintf("%s|%v|%s", item.Label, item.Color, item.Symbol)
	if seen[key] {
		return
	}
	seen[key] = true
	g.Legend = append(g.Legend, item)
}

// Build turns a plot spec into the internal graph model.
func Build(spec Spec) (*graph.Graph, error) {
	if len(spec.Panels) == 0 {
		return nil, fmt.Errorf("plot spec has no panels")
	}
	if spec.Columns < 0 {
		return nil, fmt.Errorf("columns must be >= 0")
	}
	width := spec.Width
	if width <= 0 {
		width = graph.DefaultWidth
	}
	g := &graph.Graph{
		Kind:     graph.KindPlot,
		Title:    spec.Title,
		Subtitle: spec.Subtitle,
		Width:    width,
		Columns:  spec.Columns,
		Meta:     map[string]string{"graph": string(graph.KindPlot)},
	}
	if g.Title == "" {
		g.Title = "Plot"
	}
	legendOn := true
	if spec.Legend != nil {
		legendOn = *spec.Legend
	}

	// First pass: validate heatmaps and determine the global colourbar range.
	heatMin, heatMax := math.Inf(1), math.Inf(-1)
	haveHeatValue := false
	haveHeatmap := false
	wantColorbar := false
	colorbarPalette := graph.HeatmapPseudo
	for pi := range spec.Panels {
		hm := spec.Panels[pi].Heatmap
		if hm == nil {
			continue
		}
		haveHeatmap = true
		if len(hm.Values) == 0 || len(hm.Values[0]) == 0 {
			return nil, fmt.Errorf("panel %d: heatmap has no values", pi+1)
		}
		nx := len(hm.Values[0])
		for ri, row := range hm.Values {
			if len(row) != nx {
				return nil, fmt.Errorf("panel %d: heatmap row %d has %d values, want %d", pi+1, ri, len(row), nx)
			}
			for _, v := range row {
				if finite(v) {
					heatMin = math.Min(heatMin, v)
					heatMax = math.Max(heatMax, v)
					haveHeatValue = true
				}
			}
		}
		if hm.DX < 0 || hm.DY < 0 {
			return nil, fmt.Errorf("panel %d: heatmap dx/dy must be positive", pi+1)
		}
		if (hm.Min == nil) != (hm.Max == nil) {
			return nil, fmt.Errorf("panel %d: heatmap min and max must both be set", pi+1)
		}
		if hm.Min != nil && hm.Max != nil && *hm.Max <= *hm.Min {
			return nil, fmt.Errorf("panel %d: heatmap max must be greater than min", pi+1)
		}
		pal, err := parsePalette(hm.Palette)
		if err != nil {
			return nil, fmt.Errorf("panel %d: %w", pi+1, err)
		}
		colorbarPalette = pal
		if hm.Colorbar == nil || *hm.Colorbar {
			wantColorbar = true
		}
	}
	if haveHeatValue && heatMax <= heatMin {
		d := math.Abs(heatMin) * 0.05
		if d == 0 {
			d = 1
		}
		heatMin -= d
		heatMax += d
	}
	if !haveHeatValue {
		heatMin, heatMax = 0, 1
	}

	paletteIdx := 0
	legendSeen := map[string]bool{}
	for pi := range spec.Panels {
		p := &spec.Panels[pi]
		gp := graph.Panel{Title: p.Title, Note: p.Note}
		hasX, hasY := false, false
		var xmin, xmax, ymin, ymax float64
		addX := func(v float64) {
			if !finite(v) {
				return
			}
			if !hasX {
				xmin, xmax, hasX = v, v, true
			} else {
				xmin, xmax = math.Min(xmin, v), math.Max(xmax, v)
			}
		}
		addY := func(v float64) {
			if !finite(v) {
				return
			}
			if !hasY {
				ymin, ymax, hasY = v, v, true
			} else {
				ymin, ymax = math.Min(ymin, v), math.Max(ymax, v)
			}
		}

		for si := range p.Series {
			ls := &p.Series[si]
			pts, err := parsePoints(ls.Points, fmt.Sprintf("panel %d series %d", pi+1, si+1))
			if err != nil {
				return nil, err
			}
			var col color.NRGBA
			if strings.TrimSpace(ls.Color) != "" {
				col, err = parseColor(ls.Color)
				if err != nil {
					return nil, fmt.Errorf("panel %d series %d: %w", pi+1, si+1, err)
				}
			} else {
				col = defaultPalette[paletteIdx%len(defaultPalette)]
				paletteIdx++
			}
			shape := graph.MarkerSquare
			if strings.TrimSpace(ls.Marker) != "" {
				shape, err = parseMarker(ls.Marker)
				if err != nil {
					return nil, fmt.Errorf("panel %d series %d: %w", pi+1, si+1, err)
				}
			}
			lw := ls.Width
			if lw <= 0 {
				lw = 1.8
			}
			if ls.MarkerSize < 0 {
				return nil, fmt.Errorf("panel %d series %d: marker_size must be positive", pi+1, si+1)
			}
			for _, pt := range pts {
				addX(pt.X)
				addY(pt.Y)
			}
			gp.Series = append(gp.Series, graph.Series{
				Label: ls.Label, Color: col, Width: lw, Dash: ls.Dash,
				Points: pts, ShowPoints: strings.TrimSpace(ls.Marker) != "",
				Marker: shape, MarkerRadius: ls.MarkerSize,
			})
			if legendOn {
				addLegend(g, legendSeen, graph.LegendItem{
					Label: ls.Label, Color: col, Symbol: graph.LegendLine, Dash: ls.Dash,
				})
			}
		}

		for si := range p.Scatter {
			sc := &p.Scatter[si]
			pts, err := parsePoints(sc.Points, fmt.Sprintf("panel %d scatter %d", pi+1, si+1))
			if err != nil {
				return nil, err
			}
			var col color.NRGBA
			if strings.TrimSpace(sc.Color) != "" {
				col, err = parseColor(sc.Color)
				if err != nil {
					return nil, fmt.Errorf("panel %d scatter %d: %w", pi+1, si+1, err)
				}
			} else {
				col = defaultPalette[paletteIdx%len(defaultPalette)]
				paletteIdx++
			}
			shape := graph.MarkerCircle
			if strings.TrimSpace(sc.Marker) != "" {
				shape, err = parseMarker(sc.Marker)
				if err != nil {
					return nil, fmt.Errorf("panel %d scatter %d: %w", pi+1, si+1, err)
				}
			}
			radius := sc.Radius
			if radius <= 0 {
				radius = 3
			}
			for _, pt := range pts {
				addX(pt.X)
				addY(pt.Y)
			}
			gp.Points = append(gp.Points, graph.PointSeries{
				Label: sc.Label, Color: col, Radius: radius, Shape: shape, Points: pts,
			})
			if legendOn {
				addLegend(g, legendSeen, graph.LegendItem{
					Label: sc.Label, Color: col, Symbol: graph.LegendDot,
				})
			}
		}

		if p.Heatmap != nil {
			hm := p.Heatmap
			nx := len(hm.Values[0])
			ny := len(hm.Values)
			dx, dy := hm.DX, hm.DY
			if dx == 0 {
				dx = 1
			}
			if dy == 0 {
				dy = 1
			}
			pal, _ := parsePalette(hm.Palette)
			lo, hi := heatMin, heatMax
			if hm.Min != nil && hm.Max != nil {
				lo, hi = *hm.Min, *hm.Max
			}
			gp.Heatmap = &graph.Heatmap{
				NX: nx, NY: ny,
				X0: hm.X0, Y0: hm.Y0, DX: dx, DY: dy,
				Values: append([]float64(nil), flattenHeatmap(hm.Values)...),
				Min:    lo, Max: hi, Palette: pal,
			}
			addX(hm.X0)
			addX(hm.X0 + float64(nx)*dx)
			addY(hm.Y0)
			addY(hm.Y0 + float64(ny)*dy)
		}

		xaxis, err := buildAxis(p.XLabel, p.XUnit, p.XRange, xmin, xmax, hasX, fmt.Sprintf("panel %d x_range", pi+1))
		if err != nil {
			return nil, err
		}
		yaxis, err := buildAxis(p.YLabel, p.YUnit, p.YRange, ymin, ymax, hasY, fmt.Sprintf("panel %d y_range", pi+1))
		if err != nil {
			return nil, err
		}
		gp.XAxis, gp.YAxis = xaxis, yaxis
		g.Panels = append(g.Panels, gp)
	}
	if haveHeatmap && wantColorbar {
		g.Colorbar = &graph.Colorbar{
			Label: "value", Min: heatMin, Max: heatMax, Palette: colorbarPalette,
		}
	}
	return g, nil
}

func flattenHeatmap(rows [][]float64) []float64 {
	if len(rows) == 0 {
		return nil
	}
	out := make([]float64, 0, len(rows)*len(rows[0]))
	for _, row := range rows {
		out = append(out, row...)
	}
	return out
}

// RenderSVG renders the graph as SVG. When embed is true and source is
// non-empty, the source document is embedded in the SVG metadata block.
func RenderSVG(g *graph.Graph, source []byte, embed bool) (string, error) {
	attrs := map[string]string{"graph": "plot"}
	if g != nil {
		if g.Title != "" {
			attrs["title"] = g.Title
		}
		if g.Width > 0 {
			attrs["width"] = fmt.Sprint(g.Width)
		}
	}
	meta := svgmeta.PlotMeta{SchemaVersion: 1, Attrs: attrs}
	return ggrender.SVG(ggrender.Input{
		Graph: g, Source: source, Meta: meta, Embed: embed && len(source) > 0,
	})
}

// RenderPNG renders the graph as PNG at the given scale.
func RenderPNG(g *graph.Graph, scale float64) ([]byte, error) {
	if scale <= 0 {
		scale = 1
	}
	return ggrender.PNG(g, scale)
}
