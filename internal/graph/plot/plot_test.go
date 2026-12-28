package plot

import (
	"bytes"
	"image/png"
	"strings"
	"testing"

	"github.com/onohiroki/rayweaver/internal/graph"
	"github.com/onohiroki/rayweaver/internal/svgmeta"
)

func TestBuildLineScatterHeatmap(t *testing.T) {
	legend := true
	spec := Spec{
		Title: "Generic", Width: 900, Columns: 2, Legend: &legend,
		Panels: []Panel{
			{
				Title: "lines", XLabel: "x", YLabel: "y",
				Series: []LineSeries{
					{Label: "a", Color: "#1f77b4", Points: [][]float64{{0, 0}, {1, 1}, {2, 4}}, Marker: "circle"},
				},
				Scatter: []ScatterSeries{
					{Label: "pts", Points: [][]float64{{0.5, 0.2}}, Marker: "triangle", Radius: 4},
				},
			},
			{
				Title: "map", XLabel: "x", YLabel: "y",
				Heatmap: &Heatmap{
					Values: [][]float64{{0, 1}, {2, 3}}, X0: -1, Y0: -1, DX: 1, DY: 1,
					Palette: "diverging",
				},
			},
		},
	}
	g, err := Build(spec)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if g.Kind != graph.KindPlot || g.Title != "Generic" || len(g.Panels) != 2 {
		t.Fatalf("graph = %+v", g)
	}
	if g.Columns != 2 || g.Width != 900 || len(g.Legend) != 2 {
		t.Errorf("columns=%d width=%d legend=%d", g.Columns, g.Width, len(g.Legend))
	}
	p0 := g.Panels[0]
	if len(p0.Series) != 1 || !p0.Series[0].ShowPoints || p0.Series[0].Marker != graph.MarkerCircle {
		t.Errorf("line series = %+v", p0.Series)
	}
	if len(p0.Points) != 1 || p0.Points[0].Shape != graph.MarkerTriangle || p0.Points[0].Radius != 4 {
		t.Errorf("scatter = %+v", p0.Points)
	}
	if p0.XAxis.Min >= 0 || p0.XAxis.Max <= 2 || p0.YAxis.Min >= 0 || p0.YAxis.Max <= 4 {
		t.Errorf("line axes = %+v / %+v", p0.XAxis, p0.YAxis)
	}
	spec.Panels[0].XRange = []float64{0, 10}
	spec.Panels[0].YRange = []float64{-5, 5}
	gExplicit, err := Build(spec)
	if err != nil {
		t.Fatalf("Build explicit range: %v", err)
	}
	if ax := gExplicit.Panels[0].XAxis; ax.Min != 0 || ax.Max != 10 || len(ax.Ticks) < 2 {
		t.Errorf("explicit x axis = %+v", ax)
	}
	if ay := gExplicit.Panels[0].YAxis; ay.Min != -5 || ay.Max != 5 || len(ay.Ticks) < 2 {
		t.Errorf("explicit y axis = %+v", ay)
	}
	p1 := g.Panels[1]
	if p1.Heatmap == nil || p1.Heatmap.Palette != graph.HeatmapDiverging {
		t.Fatalf("heatmap = %+v", p1.Heatmap)
	}
	if p1.XAxis.Min > -1 || p1.XAxis.Max < 1 || p1.YAxis.Min > -1 || p1.YAxis.Max < 1 {
		t.Errorf("heatmap axes = %+v / %+v", p1.XAxis, p1.YAxis)
	}
	if g.Colorbar == nil || g.Colorbar.Min != 0 || g.Colorbar.Max != 3 {
		t.Errorf("colorbar = %+v", g.Colorbar)
	}

	svg, err := RenderSVG(g, []byte("configs: []\n"), true)
	if err != nil {
		t.Fatalf("RenderSVG: %v", err)
	}
	for _, want := range []string{"<svg", "Generic", "lines", "map", "<metadata"} {
		if !strings.Contains(svg, want) {
			t.Errorf("SVG missing %q", want)
		}
	}
	extracted, err := svgmeta.Extract([]byte(svg))
	if err != nil {
		t.Fatalf("svgmeta.Extract: %v", err)
	}
	if string(extracted.YAML) != "{configs: []}\n" {
		t.Errorf("embedded YAML = %q", extracted.YAML)
	}
	svgNoEmbed, err := RenderSVG(g, []byte("configs: []\n"), false)
	if err != nil {
		t.Fatalf("RenderSVG unembedded: %v", err)
	}
	if strings.Contains(svgNoEmbed, "<metadata") {
		t.Error("unembedded SVG contains metadata")
	}

	pngData, err := RenderPNG(g, 2)
	if err != nil {
		t.Fatalf("RenderPNG: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(pngData))
	if err != nil {
		t.Fatalf("decode PNG: %v", err)
	}
	if img.Bounds().Dx() <= 0 || img.Bounds().Dy() <= 0 {
		t.Errorf("bad PNG bounds %v", img.Bounds())
	}
}

func TestDecodeHeatmapNullCell(t *testing.T) {
	spec, err := Decode([]byte(`{
		"panels":[{"heatmap":{"values":[[1,null],[null,4]],"x0":0,"y0":0,"dx":1,"dy":1}}]
	}`))
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	g, err := Build(spec)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	vals := g.Panels[0].Heatmap.Values
	if len(vals) != 4 || vals[1] == vals[1] || vals[2] == vals[2] || vals[0] != 1 || vals[3] != 4 {
		t.Errorf("heatmap values = %v", vals)
	}
}

func TestDecodeRejectsUnknownField(t *testing.T) {
	if _, err := Decode([]byte(`{"panels":[{"titel":"typo"}]}`)); err == nil {
		t.Fatal("Decode accepted unknown field")
	}
}

func TestBuildErrors(t *testing.T) {
	cases := []Spec{
		{},
		{Panels: []Panel{{Series: []LineSeries{{Label: "a", Points: [][]float64{{1}}}}}}},
		{Panels: []Panel{{Series: []LineSeries{{Label: "a", Color: "not-a-color", Points: [][]float64{{0, 0}}}}}}},
		{Panels: []Panel{{Scatter: []ScatterSeries{{Label: "a", Marker: "hexagon", Points: [][]float64{{0, 0}}}}}}},
		{Panels: []Panel{{Heatmap: &Heatmap{Values: [][]float64{{1, 2}, {3}}}}}},
		{Panels: []Panel{{Heatmap: &Heatmap{Values: [][]float64{{1, 2}}, Palette: "rainbow"}}}},
		{Panels: []Panel{{Series: []LineSeries{{Label: "a", Points: [][]float64{{0, 0}}}}, XRange: []float64{2, 1}}}},
	}
	for i, spec := range cases {
		if _, err := Build(spec); err == nil {
			t.Errorf("case %d: Build succeeded, want error", i)
		}
	}
}
