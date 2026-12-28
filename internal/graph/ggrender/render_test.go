package ggrender

import (
	"bytes"
	"encoding/xml"
	"image"
	"image/png"
	"math"
	"strings"
	"testing"

	"image/color"

	"github.com/gogpu/gg"

	"github.com/onohiroki/rayweaver/internal/graph"
	"github.com/onohiroki/rayweaver/internal/svgmeta"
)

func testGraph() *graph.Graph {
	return &graph.Graph{
		Kind:     graph.KindTransverse,
		Title:    "Test graph",
		Subtitle: "lambda = 587.6 nm",
		Width:    900,
		Legend: []graph.LegendItem{
			{Label: "meridional", Color: color.NRGBA{31, 119, 180, 255}},
			{Label: "tangential", Color: color.NRGBA{214, 39, 40, 255}, Dash: []float64{4, 3}},
		},
		Panels: []graph.Panel{{
			Title: "Field 1: 0 deg",
			Note:  "max 2 um",
			XAxis: graph.Axis{Label: "normalized pupil", Min: -1, Max: 1, Ticks: []float64{-1, -0.5, 0, 0.5, 1}},
			YAxis: graph.Axis{Label: "", Unit: "um", Min: -2, Max: 2, Ticks: []float64{-2, -1, 0, 1, 2}},
			Series: []graph.Series{{
				Label: "meridional", Color: color.NRGBA{31, 119, 180, 255}, Width: 1.8,
				Points: []graph.Point{{X: -1, Y: -2}, {X: 0, Y: 0}, {X: 1, Y: 2}},
			}},
		}},
	}
}

func TestSVGEmbedsDocument(t *testing.T) {
	g := testGraph()
	meta := svgmeta.PlotMeta{SchemaVersion: 1, Attrs: map[string]string{"graph": "transverse"}}
	svg, err := SVG(Input{
		Graph: g, Source: []byte("configs: []\n"), Meta: meta, Embed: true,
	})
	if err != nil {
		t.Fatalf("SVG: %v", err)
	}
	for _, want := range []string{
		"<svg", `font-family="sans-serif"`, "<metadata", "Test graph",
		"Field 1: 0 deg", "<text", `<path`, `stroke-dasharray`,
	} {
		if !strings.Contains(svg, want) {
			t.Errorf("SVG missing %q", want)
		}
	}
	var doc struct{}
	if err := xml.Unmarshal([]byte(svg), &doc); err != nil {
		t.Fatalf("SVG is not well-formed XML: %v", err)
	}
	extracted, err := svgmeta.Extract([]byte(svg))
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if string(extracted.YAML) != "{configs: []}\n" {
		t.Errorf("embedded YAML = %q", extracted.YAML)
	}
}

func TestSVGWithoutEmbed(t *testing.T) {
	svg, err := SVG(Input{Graph: testGraph()})
	if err != nil {
		t.Fatalf("SVG: %v", err)
	}
	if strings.Contains(svg, "<metadata") {
		t.Error("unembedded SVG carries a metadata block")
	}
}

func TestPNGScale(t *testing.T) {
	g := testGraph()
	lay := computeLayout(g)
	data, err := PNG(g, 2)
	if err != nil {
		t.Fatalf("PNG: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decode PNG: %v", err)
	}
	b := img.Bounds()
	if b.Dx() != lay.width*2 || b.Dy() != lay.height*2 {
		t.Fatalf("PNG size = %dx%d, want %dx%d", b.Dx(), b.Dy(), lay.width*2, lay.height*2)
	}
	nonWhite := 0
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			r, gg, bb, _ := img.At(x, y).RGBA()
			if r != 0xffff || gg != 0xffff || bb != 0xffff {
				nonWhite++
			}
		}
	}
	if nonWhite < 500 {
		t.Errorf("PNG has %d non-white pixels, want the graph drawn", nonWhite)
	}
}

func TestLayoutColumns(t *testing.T) {
	for _, tc := range []struct {
		panels, cols, rows int
	}{
		{1, 1, 1}, {2, 2, 1}, {3, 3, 1}, {4, 3, 2}, {6, 3, 2}, {7, 3, 3},
	} {
		g := testGraph()
		g.Panels = nil
		for i := 0; i < tc.panels; i++ {
			g.Panels = append(g.Panels, testGraph().Panels[0])
		}
		lay := computeLayout(g)
		if lay.cols != tc.cols || lay.rows != tc.rows {
			t.Errorf("%d panels: layout = %dx%d, want %dx%d", tc.panels, lay.cols, lay.rows, tc.cols, tc.rows)
		}
		if len(lay.panelRects) != tc.panels {
			t.Errorf("%d panels: %d rects", tc.panels, len(lay.panelRects))
		}
		if lay.height <= 0 || lay.width <= 0 {
			t.Errorf("%d panels: invalid canvas %dx%d", tc.panels, lay.width, lay.height)
		}
	}
}

func TestSquareSpotLayout(t *testing.T) {
	g := testGraph()
	g.Panels[0].Square = true
	g.Panels[0].XAxis = graph.Axis{Min: -5, Max: 5, Ticks: []float64{-5, 0, 5}}
	g.Panels[0].YAxis = graph.Axis{Min: -5, Max: 5, Ticks: []float64{-5, 0, 5}}
	g.Panels[0].Points = []graph.PointSeries{{
		Color: color.NRGBA{1, 2, 3, 255}, Radius: 1.5,
		Points: []graph.Point{{X: 0, Y: 0}, {X: 1, Y: 1}},
	}}
	g.Panels[0].References = []graph.Reference{{
		Kind: graph.ReferenceCircle, Radius: 2, Color: color.NRGBA{1, 2, 3, 255}, Width: 1, Dash: []float64{4, 3},
	}}
	g.Panels[0].Background = graph.BackgroundRings
	g.Panels[0].Rings = []float64{1, 2, 3, 4}
	g.Panels[0].Crosshairs = []graph.Crosshair{
		{Color: color.NRGBA{90, 90, 90, 255}, Width: 1},
		{Center: graph.Point{X: 1, Y: 1}, Color: color.NRGBA{185, 185, 185, 255}, Width: 1, Dash: []float64{2, 3}},
	}
	g.Panels[0].ScaleBar = &graph.ScaleBar{Length: 2, Label: "2 um"}
	lay := computeLayout(g)
	if lay.panelH != lay.panelW {
		t.Errorf("square panel = %vx%v", lay.panelW, lay.panelH)
	}
	svg, err := SVG(Input{Graph: g})
	if err != nil {
		t.Fatalf("square SVG: %v", err)
	}
	for _, want := range []string{"2 um", "rgb(232,232,232)", `stroke-dasharray="2 3"`} {
		if !strings.Contains(svg, want) {
			t.Errorf("spot SVG missing %q", want)
		}
	}
	if _, err := PNG(g, 1); err != nil {
		t.Fatalf("square PNG: %v", err)
	}
}

func TestSheetSVGAndPNG(t *testing.T) {
	g := testGraph()
	sheet := graph.NewSheet("A4 test", 1400, 990, g, g, g)
	if len(sheet.Sections) != 3 {
		t.Fatalf("sections = %d", len(sheet.Sections))
	}
	meta := svgmeta.PlotMeta{SchemaVersion: 1, Attrs: map[string]string{"graph": "sheet"}}
	svg, err := SheetSVG(SheetInput{Sheet: sheet, Source: []byte("configs: []\n"), Meta: meta, Embed: true})
	if err != nil {
		t.Fatalf("SheetSVG: %v", err)
	}
	for _, want := range []string{`width="1400"`, `height="990"`, "A4 test", "<rw:document", "Test graph"} {
		if !strings.Contains(svg, want) {
			t.Errorf("sheet SVG missing %q", want)
		}
	}
	data, err := SheetPNG(sheet, 1)
	if err != nil {
		t.Fatalf("SheetPNG: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 1400 || b.Dy() != 990 {
		t.Errorf("sheet PNG = %dx%d, want 1400x990", b.Dx(), b.Dy())
	}
}

func TestHeatmapAndColorbar(t *testing.T) {
	g := testGraph()
	g.Legend = nil
	g.Colorbar = &graph.Colorbar{Label: "normalized intensity", Min: 0, Max: 1}
	g.Panels[0].Series = nil
	g.Panels[0].Square = true
	g.Panels[0].XAxis = graph.Axis{Label: "x", Unit: "um", Min: -1, Max: 1, Ticks: []float64{-1, 0, 1}}
	g.Panels[0].YAxis = graph.Axis{Label: "y", Unit: "um", Min: -1, Max: 1, Ticks: []float64{-1, 0, 1}}
	g.Panels[0].Heatmap = &graph.Heatmap{
		NX: 2, NY: 2, X0: -1, Y0: -1, DX: 1, DY: 1,
		Values: []float64{0, 0.5, 1, 0.25}, Min: 0, Max: 1,
	}
	lay := computeLayout(g)
	base := testGraph()
	base.Colorbar = nil
	if lay.panelsTop <= computeLayout(base).panelsTop {
		t.Errorf("colorbar did not reserve header height: panelsTop = %v", lay.panelsTop)
	}
	svg, err := SVG(Input{Graph: g})
	if err != nil {
		t.Fatalf("heatmap SVG: %v", err)
	}
	for _, want := range []string{"normalized intensity", "rgb(252,255,168)", "Field 1: 0 deg"} {
		if !strings.Contains(svg, want) {
			t.Errorf("heatmap SVG missing %q", want)
		}
	}
	data, err := PNG(g, 1)
	if err != nil {
		t.Fatalf("heatmap PNG: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	colored := 0
	for y := 0; y < img.Bounds().Dy(); y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			r, gg, b, _ := img.At(x, y).RGBA()
			if r != gg || gg != b {
				colored++
			}
		}
	}
	if colored < 500 {
		t.Errorf("heatmap PNG has only %d coloured pixels, want the pseudo-colour map drawn", colored)
	}
}

func TestDivergingHeatmapSkipsNaN(t *testing.T) {
	g := testGraph()
	g.Legend = nil
	g.Colorbar = &graph.Colorbar{Label: "OPD / panel max", Min: -1, Max: 1, Palette: graph.HeatmapDiverging}
	g.Panels[0].Series = nil
	g.Panels[0].Square = true
	g.Panels[0].XAxis = graph.Axis{Label: "x", Unit: "mm", Min: -1, Max: 1, Ticks: []float64{-1, 0, 1}}
	g.Panels[0].YAxis = graph.Axis{Label: "y", Unit: "mm", Min: -1, Max: 1, Ticks: []float64{-1, 0, 1}}
	g.Panels[0].Heatmap = &graph.Heatmap{
		NX: 2, NY: 2, X0: -1, Y0: -1, DX: 1, DY: 1,
		Values: []float64{-1, math.NaN(), 0, 1}, Min: -1, Max: 1,
		Palette: graph.HeatmapDiverging,
	}
	svg, err := SVG(Input{Graph: g})
	if err != nil {
		t.Fatalf("diverging SVG: %v", err)
	}
	for _, want := range []string{"OPD / panel max", "rgb(49,54,149)", "rgb(165,0,38)", "x / y (mm)"} {
		if !strings.Contains(svg, want) {
			t.Errorf("diverging SVG missing %q", want)
		}
	}
	if _, err := PNG(g, 1); err != nil {
		t.Fatalf("diverging PNG: %v", err)
	}
}

func nonWhiteCount(img image.Image) int {
	b := img.Bounds()
	n := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := img.At(x, y).RGBA()
			if r != 0xffff || g != 0xffff || bl != 0xffff {
				n++
			}
		}
	}
	return n
}

func TestDrawContextMatchesGraphSize(t *testing.T) {
	g := testGraph()
	w, h := GraphSize(g)
	lay := computeLayout(g)
	if w != lay.width || h != lay.height {
		t.Fatalf("GraphSize = %dx%d, want %dx%d", w, h, lay.width, lay.height)
	}
	dc := gg.NewContext(w, h)
	if err := DrawContext(dc, g); err != nil {
		t.Fatalf("DrawContext: %v", err)
	}
	if n := nonWhiteCount(dc.Image()); n < 500 {
		t.Errorf("DrawContext painted %d non-white pixels, want the graph drawn", n)
	}
}

func TestDrawSheetContext(t *testing.T) {
	g := testGraph()
	sheet := graph.NewSheet("A4 test", 1400, 990, g, g, g)
	w, h := SheetSize(sheet)
	if w != 1400 || h != 990 {
		t.Fatalf("SheetSize = %dx%d, want 1400x990", w, h)
	}
	dc := gg.NewContext(w, h)
	if err := DrawSheetContext(dc, sheet); err != nil {
		t.Fatalf("DrawSheetContext: %v", err)
	}
	if n := nonWhiteCount(dc.Image()); n < 1000 {
		t.Errorf("DrawSheetContext painted %d non-white pixels, want the sheet drawn", n)
	}
}
