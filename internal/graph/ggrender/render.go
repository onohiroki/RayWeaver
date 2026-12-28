// Package ggrender draws graph.Graph values through the gogpu/gg recording
// system. SVG comes from gg-svg; PNG comes from the gg raster backend. The
// data model in internal/graph knows nothing about this package.
package ggrender

import (
	"bytes"
	"fmt"
	"image/color"
	"math"
	"strconv"
	"strings"
	"sync"

	"github.com/gogpu/gg"
	_ "github.com/gogpu/gg-svg" // registers the "svg" backend
	"github.com/gogpu/gg/recording"
	"github.com/gogpu/gg/recording/backends/raster"
	"github.com/gogpu/gg/text"
	"golang.org/x/image/font/gofont/goregular"

	"github.com/onohiroki/rayweaver/internal/graph"
	"github.com/onohiroki/rayweaver/internal/svgmeta"
)

// Input is the SVG side of a render: the graph, the document to embed and the
// metadata block. PNG ignores Source/Comments/Meta.
type Input struct {
	Graph    *graph.Graph
	Source   []byte
	Comments []string
	Meta     svgmeta.PlotMeta
	Embed    bool
}

// SVG renders the graph as an SVG document. With Embed set, the input document
// is inserted in a <metadata> block exactly like the lens diagrams.
func SVG(in Input) (string, error) {
	lay := computeLayout(in.Graph)
	rec := recording.NewRecorder(lay.width, lay.height)
	if err := draw(rec, in.Graph, lay); err != nil {
		return "", err
	}
	return finishSVG(rec, in)
}

// SheetInput is the SVG side of an A4 sheet render.
type SheetInput struct {
	Sheet    *graph.Sheet
	Source   []byte
	Comments []string
	Meta     svgmeta.PlotMeta
	Embed    bool
}

// SheetSVG renders an A4-style multi-section sheet.
func SheetSVG(in SheetInput) (string, error) {
	if in.Sheet == nil || in.Sheet.Width <= 0 || in.Sheet.Height <= 0 {
		return "", fmt.Errorf("sheet has no page dimensions")
	}
	rec := recording.NewRecorder(in.Sheet.Width, in.Sheet.Height)
	fonts, err := newFontSet()
	if err != nil {
		return "", err
	}
	p := &painter{rec: rec, fonts: fonts}
	rec.ClearWithColor(gg.White)
	drawSheet(p, in.Sheet)
	return finishSVG(rec, Input{Source: in.Source, Comments: in.Comments, Meta: in.Meta, Embed: in.Embed})
}

func finishSVG(rec *recording.Recorder, in Input) (string, error) {
	r := rec.FinishRecording()
	backend, err := recording.NewBackend("svg")
	if err != nil {
		return "", fmt.Errorf("svg backend: %w", err)
	}
	if err := r.Playback(backend); err != nil {
		return "", fmt.Errorf("svg playback: %w", err)
	}
	wb, ok := backend.(recording.WriterBackend)
	if !ok {
		return "", fmt.Errorf("svg backend cannot write to a stream")
	}
	var buf bytes.Buffer
	if _, err := wb.WriteTo(&buf); err != nil {
		return "", err
	}
	svg := injectFontFamily(buf.String())
	if in.Embed {
		block, err := svgmeta.EncodeMeta(in.Source, in.Comments, in.Meta)
		if err != nil {
			return "", fmt.Errorf("embed document: %w", err)
		}
		svg = injectMetadata(svg, block)
	}
	return svg, nil
}

// PNG renders the graph at the given pixel scale (1 = 96 dpi, 2 = retina).
func PNG(g *graph.Graph, scale float64) ([]byte, error) {
	if scale <= 0 {
		scale = 1
	}
	lay := computeLayout(g)
	rec := recording.NewRecorder(lay.width, lay.height)
	if err := draw(rec, g, lay); err != nil {
		return nil, err
	}
	return finishPNG(rec, scale)
}

// SheetPNG rasterizes an A4-style multi-section sheet.
func SheetPNG(sheet *graph.Sheet, scale float64) ([]byte, error) {
	if sheet == nil || sheet.Width <= 0 || sheet.Height <= 0 {
		return nil, fmt.Errorf("sheet has no page dimensions")
	}
	if scale <= 0 {
		scale = 1
	}
	rec := recording.NewRecorder(sheet.Width, sheet.Height)
	fonts, err := newFontSet()
	if err != nil {
		return nil, err
	}
	p := &painter{rec: rec, fonts: fonts}
	rec.ClearWithColor(gg.White)
	drawSheet(p, sheet)
	return finishPNG(rec, scale)
}

func finishPNG(rec *recording.Recorder, scale float64) ([]byte, error) {
	r := rec.FinishRecording()
	backend := raster.NewBackendWithScale(scale)
	if err := r.Playback(backend); err != nil {
		return nil, fmt.Errorf("png playback: %w", err)
	}
	var buf bytes.Buffer
	if _, err := backend.WriteTo(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// injectFontFamily gives the SVG text a family. gg-svg emits font-size but no
// family, so the viewer would otherwise pick its default serif.
func injectFontFamily(svg string) string {
	return strings.Replace(svg, "<svg ", `<svg font-family="sans-serif" `, 1)
}

// injectMetadata inserts the RayWeaver metadata block after the root <svg>
// opening tag.
func injectMetadata(svg, block string) string {
	pos := strings.Index(svg, "<svg")
	if pos < 0 {
		return svg
	}
	end := strings.IndexByte(svg[pos:], '>')
	if end < 0 {
		return svg
	}
	end += pos + 1
	return svg[:end] + "\n" + block + svg[end:]
}

// --------------------------------------------------------------------------
// Fonts
// --------------------------------------------------------------------------

type fontSet struct {
	title    text.Face
	subtitle text.Face
	panel    text.Face
	note     text.Face
	tick     text.Face
	axis     text.Face
	legend   text.Face
}

var (
	fontOnce sync.Once
	fontReg  *text.FontSource
	fontErr  error
)

func loadFonts() (*text.FontSource, error) {
	fontOnce.Do(func() {
		fontReg, fontErr = text.NewFontSource(goregular.TTF)
	})
	return fontReg, fontErr
}

func newFontSet() (*fontSet, error) {
	reg, err := loadFonts()
	if err != nil {
		return nil, fmt.Errorf("load font: %w", err)
	}
	return &fontSet{
		title:    reg.Face(20),
		subtitle: reg.Face(12),
		panel:    reg.Face(13),
		note:     reg.Face(10),
		tick:     reg.Face(10),
		axis:     reg.Face(10),
		legend:   reg.Face(10),
	}, nil
}

// --------------------------------------------------------------------------
// Layout
// --------------------------------------------------------------------------

const (
	marginX          = 40.0
	panelGap         = 22.0
	bottomPad        = 24.0
	maxColumns       = 3
	fanPanelH        = 250.0
	titleBaseline    = 48.0
	subtitleBaseline = 72.0
)

type panelRect struct {
	x, y, w, h float64
}

type layout struct {
	width, height  int
	cols, rows     int
	panelW, panelH float64
	x0, panelsTop  float64
	panelRects     []panelRect
}

func computeLayout(g *graph.Graph) layout {
	width := g.Width
	if width <= 0 {
		width = graph.DefaultWidth
	}
	n := len(g.Panels)
	if n < 1 {
		n = 1
	}
	cols := g.Columns
	if cols <= 0 {
		cols = n
		if cols > maxColumns {
			cols = maxColumns
		}
	}
	if cols > n {
		cols = n
	}
	if cols < 1 {
		cols = 1
	}
	rows := (n + cols - 1) / cols

	avail := float64(width) - 2*marginX
	square := true
	for _, p := range g.Panels {
		if !p.Square {
			square = false
			break
		}
	}
	pw := 0.0
	if g.Wide {
		pw = avail
	} else if g.Portrait {
		// Keep each panel taller than wide: cap the width so one/two panels
		// do not become huge horizontal strips, then make the height 1.3×.
		maxW := 420.0
		if cols == 1 {
			pw = math.Min(maxW, avail)
		} else {
			pw = math.Min(maxW, (avail-float64(cols-1)*panelGap)/float64(cols))
		}
	} else if cols == 1 {
		// A vertical stack of square panels stays a readable column: cap the
		// side so the page does not grow into a very tall strip.
		maxW := 560.0
		if square {
			maxW = 420.0
		}
		pw = math.Min(maxW, avail)
	} else {
		pw = (avail - float64(cols-1)*panelGap) / float64(cols)
	}
	ph := fanPanelH
	switch {
	case square:
		ph = pw
	case g.Wide:
		ph = 420
	case g.Portrait:
		ph = pw * 1.3
	}

	// Header: title, subtitle, optional legend and pseudo-colour scale.
	panelsTop := subtitleBaseline + 18
	if len(g.Legend) > 0 {
		rows := 1
		if fonts, err := newFontSet(); err == nil {
			rows = (&painter{fonts: fonts}).legendLineCount(g.Legend, avail)
		}
		panelsTop += 20 + float64(rows-1)*15
	}
	if g.Colorbar != nil {
		panelsTop += 34
	}

	totalW := float64(cols)*pw + float64(cols-1)*panelGap
	x0 := (float64(width) - totalW) / 2

	lay := layout{
		width: width, cols: cols, rows: rows,
		panelW: pw, panelH: ph, x0: x0, panelsTop: panelsTop,
	}
	for i := 0; i < n; i++ {
		col := i % cols
		row := i / cols
		lay.panelRects = append(lay.panelRects, panelRect{
			x: x0 + float64(col)*(pw+panelGap),
			y: panelsTop + float64(row)*(ph+panelGap),
			w: pw, h: ph,
		})
	}
	bottom := panelsTop + float64(rows)*ph + float64(rows-1)*panelGap
	lay.height = int(math.Ceil(bottom + bottomPad))
	return lay
}

// --------------------------------------------------------------------------
// Painting
// --------------------------------------------------------------------------

var (
	gridColor  = color.NRGBA{226, 226, 226, 255}
	frameColor = color.NRGBA{175, 175, 175, 255}
	axisColor  = color.NRGBA{110, 110, 110, 255}
	textColor  = color.NRGBA{40, 40, 40, 255}
	mutedColor = color.NRGBA{105, 105, 105, 255}
)

// paintTarget is the drawing surface shared by the recording backend (used
// for SVG/PNG export) and a live gg.Context (used by --window). Keeping the
// painter on this interface guarantees that the window shows the same layout,
// colours, markers and text as the exported SVG.
type paintTarget interface {
	SetFillRGBA(r, g, b, a float64)
	SetStrokeRGBA(r, g, b, a float64)
	SetFont(face text.Face)
	DrawString(s string, x, y float64)
	SetLineWidth(width float64)
	SetLineCap(cap recording.LineCap)
	SetLineJoin(join recording.LineJoin)
	SetDash(lengths ...float64)
	ClearDash()
	MoveTo(x, y float64)
	LineTo(x, y float64)
	ClosePath()
	Fill()
	Stroke()
	DrawCircle(x, y, radius float64)
	DrawRectangle(x, y, w, h float64)
}

// ggTarget adapts gg.Context to paintTarget. gg.Context has one solid colour
// for fill and stroke (SetRGBA), which is sufficient because the painter
// always sets the colour immediately before filling or stroking.
type ggTarget struct {
	dc  *gg.Context
	err error
}

func (t *ggTarget) SetFillRGBA(r, g, b, a float64) { t.dc.SetRGBA(r, g, b, a) }
func (t *ggTarget) SetStrokeRGBA(r, g, b, a float64) {
	t.dc.SetRGBA(r, g, b, a)
}
func (t *ggTarget) SetFont(face text.Face)            { t.dc.SetFont(face) }
func (t *ggTarget) DrawString(s string, x, y float64) { t.dc.DrawString(s, x, y) }
func (t *ggTarget) SetLineWidth(width float64)        { t.dc.SetLineWidth(width) }
func (t *ggTarget) SetDash(lengths ...float64)        { t.dc.SetDash(lengths...) }
func (t *ggTarget) ClearDash()                        { t.dc.ClearDash() }
func (t *ggTarget) MoveTo(x, y float64)               { t.dc.MoveTo(x, y) }
func (t *ggTarget) LineTo(x, y float64)               { t.dc.LineTo(x, y) }
func (t *ggTarget) ClosePath()                        { t.dc.ClosePath() }
func (t *ggTarget) DrawCircle(x, y, radius float64)   { t.dc.DrawCircle(x, y, radius) }
func (t *ggTarget) DrawRectangle(x, y, w, h float64)  { t.dc.DrawRectangle(x, y, w, h) }
func (t *ggTarget) SetLineCap(cap recording.LineCap) {
	switch cap {
	case recording.LineCapRound:
		t.dc.SetLineCap(gg.LineCapRound)
	case recording.LineCapSquare:
		t.dc.SetLineCap(gg.LineCapSquare)
	default:
		t.dc.SetLineCap(gg.LineCapButt)
	}
}
func (t *ggTarget) SetLineJoin(join recording.LineJoin) {
	switch join {
	case recording.LineJoinRound:
		t.dc.SetLineJoin(gg.LineJoinRound)
	case recording.LineJoinBevel:
		t.dc.SetLineJoin(gg.LineJoinBevel)
	default:
		t.dc.SetLineJoin(gg.LineJoinMiter)
	}
}
func (t *ggTarget) Fill() {
	if err := t.dc.Fill(); err != nil && t.err == nil {
		t.err = err
	}
}
func (t *ggTarget) Stroke() {
	if err := t.dc.Stroke(); err != nil && t.err == nil {
		t.err = err
	}
}

type painter struct {
	rec   paintTarget
	fonts *fontSet
}

// GraphSize returns the logical canvas dimensions of a graph.
func GraphSize(g *graph.Graph) (int, int) {
	lay := computeLayout(g)
	return lay.width, lay.height
}

// SheetSize returns the page dimensions of an A4-style sheet.
func SheetSize(sheet *graph.Sheet) (int, int) {
	if sheet == nil {
		return 0, 0
	}
	return sheet.Width, sheet.Height
}

func drawGraph(p *painter, g *graph.Graph, lay layout) {
	center := float64(lay.width) / 2
	y := titleBaseline
	p.text(center, y, g.Title, p.fonts.title, textColor, anchorCenter)
	y = subtitleBaseline
	p.text(center, y, g.Subtitle, p.fonts.subtitle, mutedColor, anchorCenter)
	y += 20
	if len(g.Legend) > 0 {
		rows := p.legendAtMax(center, y, g.Legend, float64(lay.width)-2*marginX)
		y += 20
		if rows > 1 {
			y += float64(rows-1) * 15
		}
	}
	if g.Colorbar != nil {
		p.colorbar(center, y, g.Colorbar)
	}

	for i, panel := range g.Panels {
		if i >= len(lay.panelRects) {
			break
		}
		p.panel(lay.panelRects[i], panel)
	}
}

func draw(rec *recording.Recorder, g *graph.Graph, lay layout) error {
	fonts, err := newFontSet()
	if err != nil {
		return err
	}
	rec.ClearWithColor(gg.White)
	p := &painter{rec: rec, fonts: fonts}
	drawGraph(p, g, lay)
	return nil
}

// DrawContext draws g onto dc in the graph's own logical pixel coordinates.
// The context is cleared to white first; the caller may wrap the call in a
// transform to fit the drawing into a window.
func DrawContext(dc *gg.Context, g *graph.Graph) error {
	if dc == nil {
		return fmt.Errorf("nil graphics context")
	}
	fonts, err := newFontSet()
	if err != nil {
		return err
	}
	dc.ClearWithColor(gg.White)
	tgt := &ggTarget{dc: dc}
	p := &painter{rec: tgt, fonts: fonts}
	drawGraph(p, g, computeLayout(g))
	return tgt.err
}

// DrawSheetContext draws an A4-style sheet onto dc in the sheet's own pixel
// coordinates, clearing to white first.
func DrawSheetContext(dc *gg.Context, sheet *graph.Sheet) error {
	if dc == nil || sheet == nil || sheet.Width <= 0 || sheet.Height <= 0 {
		return fmt.Errorf("invalid sheet or graphics context")
	}
	fonts, err := newFontSet()
	if err != nil {
		return err
	}
	dc.ClearWithColor(gg.White)
	tgt := &ggTarget{dc: dc}
	p := &painter{rec: tgt, fonts: fonts}
	drawSheet(p, sheet)
	return tgt.err
}

// drawSheet lays out the sections of an A4-style page. Each section gets a
// header, its legend and a grid of panels; the remaining page height is split
// across the panel rows.
func drawSheet(p *painter, sheet *graph.Sheet) {
	if sheet.Layout == graph.SheetSplit && len(sheet.Sections) >= 3 {
		drawSheetSplit(p, sheet)
		return
	}
	width, height := float64(sheet.Width), float64(sheet.Height)
	const (
		margin     = 32.0
		top        = 58.0
		bottom     = 24.0
		headerH    = 62.0
		sectionGap = 10.0
		panelGap   = 10.0
		maxCols    = 3
	)
	type sectionLayout struct {
		section graph.Section
		cols    int
		rows    int
	}
	var layouts []sectionLayout
	totalRows := 0
	for _, sec := range sheet.Sections {
		if len(sec.Panels) == 0 {
			continue
		}
		cols := len(sec.Panels)
		if sec.Columns > 0 {
			cols = sec.Columns
		}
		if cols > maxCols {
			cols = maxCols
		}
		rows := (len(sec.Panels) + cols - 1) / cols
		layouts = append(layouts, sectionLayout{section: sec, cols: cols, rows: rows})
		totalRows += rows
	}
	if len(layouts) == 0 {
		return
	}

	center := width / 2
	p.text(center, 34, sheet.Title, p.fonts.title, textColor, anchorCenter)
	avail := height - top - bottom - float64(len(layouts))*headerH - float64(len(layouts)-1)*sectionGap - float64(totalRows)*panelGap
	panelH := avail / float64(totalRows)
	if panelH < 70 {
		panelH = 70
	}

	y := top
	for _, lay := range layouts {
		sec := lay.section
		p.text(center, y+18, sec.Title, p.fonts.panel, textColor, anchorCenter)
		if sec.Subtitle != "" {
			p.text(center, y+34, sec.Subtitle, p.fonts.note, mutedColor, anchorCenter)
		}
		if len(sec.Legend) > 0 {
			p.legendAt(center, y+49, sec.Legend)
		}
		panelsTop := y + headerH
		panelW := (width - 2*margin - float64(lay.cols-1)*panelGap) / float64(lay.cols)
		totalW := float64(lay.cols)*panelW + float64(lay.cols-1)*panelGap
		x0 := (width - totalW) / 2
		for i, panel := range sec.Panels {
			col := i % lay.cols
			row := i / lay.cols
			p.panel(panelRect{
				x: x0 + float64(col)*(panelW+panelGap),
				y: panelsTop + float64(row)*(panelH+panelGap),
				w: panelW, h: panelH,
			}, panel)
		}
		y = panelsTop + float64(lay.rows)*panelH + float64(lay.rows-1)*panelGap + sectionGap
	}
}

func sectionColumns(sec graph.Section, maxCols int) int {
	cols := len(sec.Panels)
	if sec.Columns > 0 {
		cols = sec.Columns
	}
	if cols > maxCols {
		cols = maxCols
	}
	if cols < 1 {
		cols = 1
	}
	return cols
}

// drawSectionHeaderMax draws a section header, wrapping its legend within
// maxW when maxW > 0.
func drawSectionHeaderMax(p *painter, centerX, y float64, sec graph.Section, maxW float64) {
	p.text(centerX, y+18, sec.Title, p.fonts.panel, textColor, anchorCenter)
	if sec.Subtitle != "" {
		p.text(centerX, y+34, sec.Subtitle, p.fonts.note, mutedColor, anchorCenter)
	}
	if len(sec.Legend) > 0 {
		p.legendAtMax(centerX, y+49, sec.Legend, maxW)
	}
}

// drawSheetSplit is the A4 sheet layout: spot and longitudinal sections stack
// in the left column (longitudinal panels stay portrait), while the
// transverse section uses the full height of the right column.
func drawSheetSplit(p *painter, sheet *graph.Sheet) {
	width, height := float64(sheet.Width), float64(sheet.Height)
	const (
		margin   = 32.0
		top      = 58.0
		bottom   = 24.0
		headerH  = 62.0
		panelGap = 10.0
		colGap   = 20.0
	)
	p.text(width/2, 34, sheet.Title, p.fonts.title, textColor, anchorCenter)
	avail := height - top - bottom
	fullW := width - 2*margin - 2*colGap
	// Three columns: the spot column stacks one square per field top to
	// bottom (largest image height first), the middle column holds the
	// two-column transverse panels, and the narrow right column stacks the
	// three portrait longitudinal panels.
	spotW := math.Round(fullW * 0.255)
	longW := math.Round(fullW * 0.20)
	transW := fullW - spotW - longW
	spotX := margin
	transX := spotX + spotW + colGap
	longX := transX + transW + colGap

	// Left: spot diagrams, square panels sized to fill the column height.
	spotSec := sheet.Sections[0]
	spotRows := len(spotSec.Panels)
	if spotRows < 1 {
		spotRows = 1
	}
	spotHeaderH := headerH
	if n := p.legendLineCount(spotSec.Legend, spotW); n > 1 {
		spotHeaderH += float64(n-1) * 15
	}

	transSec := sheet.Sections[1]
	transHeaderH := headerH
	if n := p.legendLineCount(transSec.Legend, transW); n > 1 {
		transHeaderH += float64(n-1) * 15
	}
	cols := sectionColumns(transSec, 3)
	transRows := (len(transSec.Panels) + cols - 1) / cols
	if transRows < 1 {
		transRows = 1
	}

	// Spot and transverse share the same panel height and row baseline so the
	// um-per-pixel scale matches when their data ranges are unified.
	commonHeaderH := math.Max(spotHeaderH, transHeaderH)
	rows := spotRows
	if transRows > rows {
		rows = transRows
	}
	panelH := (avail - commonHeaderH - float64(rows-1)*panelGap) / float64(rows)
	if panelH > spotW {
		panelH = spotW
	}
	if panelH < 70 {
		panelH = 70
	}
	panelTop := top + commonHeaderH

	drawSectionHeaderMax(p, spotX+spotW/2, top, spotSec, spotW)
	spotPad := (spotW - panelH) / 2
	for i, panel := range spotSec.Panels {
		p.panel(panelRect{
			x: spotX + spotPad,
			y: panelTop + float64(i)*(panelH+panelGap),
			w: panelH, h: panelH,
		}, panel)
	}

	// Middle: transverse ray fans in two columns over the full height.
	drawSectionHeaderMax(p, transX+transW/2, top, transSec, transW)
	pw := (transW - float64(cols-1)*panelGap) / float64(cols)
	for i, panel := range transSec.Panels {
		col := i % cols
		row := i / cols
		p.panel(panelRect{
			x: transX + float64(col)*(pw+panelGap),
			y: panelTop + float64(row)*(panelH+panelGap),
			w: pw, h: panelH,
		}, panel)
	}

	// Right: longitudinal panels stacked vertically, each portrait (h = 1.3w).
	longSec := sheet.Sections[2]
	longHeaderH := headerH
	if n := p.legendLineCount(longSec.Legend, longW); n > 1 {
		longHeaderH += float64(n-1) * 15
	}
	drawSectionHeaderMax(p, longX+longW/2, top, longSec, longW)
	longRows := len(longSec.Panels)
	if longRows < 1 {
		longRows = 1
	}
	maxPH := (avail - longHeaderH - float64(longRows-1)*panelGap) / float64(longRows)
	longPW := maxPH / 1.3
	if longPW > longW {
		longPW = longW
	}
	longPH := maxPH
	if longPH > longPW*1.3 {
		longPH = longPW * 1.3
	}
	longPad := (longW - longPW) / 2
	longTop := top + longHeaderH
	for i, panel := range longSec.Panels {
		p.panel(panelRect{
			x: longX + longPad,
			y: longTop + float64(i)*(longPH+panelGap),
			w: longPW, h: longPH,
		}, panel)
	}
}

type anchor uint8

const (
	anchorLeft anchor = iota
	anchorCenter
	anchorRight
)

func (p *painter) text(x, y float64, s string, face text.Face, col color.NRGBA, a anchor) {
	if s == "" {
		return
	}
	p.rec.SetFillRGBA(rgba(col))
	p.rec.SetFont(face)
	if a != anchorLeft {
		w, _ := text.Measure(s, face)
		if a == anchorCenter {
			x -= w / 2
		} else {
			x -= w
		}
	}
	p.rec.DrawString(s, x, y)
}

func (p *painter) line(x1, y1, x2, y2 float64, col color.NRGBA, width float64, dash []float64) {
	p.rec.SetStrokeRGBA(rgba(col))
	p.rec.SetLineWidth(width)
	p.setDash(dash)
	p.rec.MoveTo(x1, y1)
	p.rec.LineTo(x2, y2)
	p.rec.Stroke()
}

func (p *painter) setDash(dash []float64) {
	if len(dash) == 0 {
		p.rec.ClearDash()
		return
	}
	p.rec.SetDash(dash...)
}

func (p *painter) polyline(points []graph.Point, col color.NRGBA, width float64, dash []float64) {
	if len(points) < 2 {
		return
	}
	p.rec.SetStrokeRGBA(rgba(col))
	p.rec.SetLineWidth(width)
	p.rec.SetLineCap(recording.LineCapRound)
	p.rec.SetLineJoin(recording.LineJoinRound)
	p.setDash(dash)
	p.rec.MoveTo(points[0].X, points[0].Y)
	for _, pt := range points[1:] {
		p.rec.LineTo(pt.X, pt.Y)
	}
	p.rec.Stroke()
}

func (p *painter) dot(x, y, r float64, col color.NRGBA) {
	p.rec.SetFillRGBA(rgba(col))
	p.rec.DrawCircle(x, y, r)
	p.rec.Fill()
}

func (p *painter) ring(x, y, r float64, col color.NRGBA, width float64, dash []float64) {
	p.rec.SetStrokeRGBA(rgba(col))
	p.rec.SetLineWidth(width)
	p.setDash(dash)
	p.rec.DrawCircle(x, y, r)
	p.rec.Stroke()
}

func (p *painter) panel(r panelRect, panel graph.Panel) {
	p.rec.SetStrokeRGBA(rgba(color.NRGBA{232, 232, 232, 255}))
	p.rec.SetLineWidth(1)
	p.setDash(nil)
	p.rec.DrawRectangle(r.x, r.y, r.w, r.h)
	p.rec.Stroke()

	p.text(r.x+10, r.y+19, panel.Title, p.fonts.panel, textColor, anchorLeft)
	// Move the note to its own line when the panel is too narrow for both.
	noteBelow := false
	if panel.Note != "" {
		tw, _ := text.Measure(panel.Title, p.fonts.panel)
		nw, _ := text.Measure(panel.Note, p.fonts.note)
		noteBelow = tw+nw+32 > r.w
	}
	if noteBelow {
		p.text(r.x+10, r.y+32, panel.Note, p.fonts.note, mutedColor, anchorLeft)
	} else {
		p.text(r.x+r.w-10, r.y+19, panel.Note, p.fonts.note, mutedColor, anchorRight)
	}

	if panel.Square {
		p.squarePanel(r, panel, noteBelow)
		return
	}
	p.rectPanel(r, panel, noteBelow)
}

func (p *painter) rectPanel(r panelRect, panel graph.Panel, noteBelow bool) {
	extraTop := 0.0
	if noteBelow {
		extraTop = 13
	}
	left := r.x + 54
	top := r.y + 30 + extraTop
	pw := r.w - 68
	ph := r.h - 78 - extraTop
	if panel.Aspect > 0 {
		availW, availH := pw, ph
		if availW/availH > panel.Aspect {
			pw = availH * panel.Aspect
		} else {
			ph = availW / panel.Aspect
		}
		left += (availW - pw) / 2
		top += (availH - ph) / 2
	}
	right := left + pw
	bottom := top + ph

	ax, ay := saneAxes(panel.XAxis, panel.YAxis)
	mapX := func(v float64) float64 {
		return left + (clamp(v, ax.Min, ax.Max)-ax.Min)/(ax.Max-ax.Min)*pw
	}
	mapY := func(v float64) float64 {
		return bottom - (clamp(v, ay.Min, ay.Max)-ay.Min)/(ay.Max-ay.Min)*ph
	}

	if panel.Heatmap != nil {
		p.heatmap(panel.Heatmap, mapX, mapY)
	} else {
		for _, t := range ax.Ticks {
			p.line(mapX(t), top, mapX(t), bottom, gridColor, 1, nil)
		}
		for _, t := range ay.Ticks {
			p.line(left, mapY(t), right, mapY(t), gridColor, 1, nil)
		}
		if ax.Min <= 0 && ax.Max >= 0 {
			p.line(mapX(0), top, mapX(0), bottom, axisColor, 1, nil)
		}
		if ay.Min <= 0 && ay.Max >= 0 {
			p.line(left, mapY(0), right, mapY(0), axisColor, 1, nil)
		}
	}
	p.rec.SetStrokeRGBA(rgba(frameColor))
	p.rec.SetLineWidth(1)
	p.setDash(nil)
	p.rec.DrawRectangle(left, top, pw, ph)
	p.rec.Stroke()

	for _, t := range ax.Ticks {
		p.text(mapX(t), bottom+14, formatTick(t), p.fonts.tick, mutedColor, anchorCenter)
	}
	for _, t := range ay.Ticks {
		p.text(left-6, mapY(t)+4, formatTick(t), p.fonts.tick, mutedColor, anchorRight)
	}
	xLabel := ax.Label
	if ax.Unit != "" {
		xLabel += " (" + ax.Unit + ")"
	}
	p.text((left+right)/2, bottom+29, xLabel, p.fonts.axis, mutedColor, anchorCenter)

	p.drawPanelData(panel, mapX, mapY, pw/(ax.Max-ax.Min))
}

// squarePanel draws a spot diagram: equal x/y units and a square plot area.
func (p *painter) squarePanel(r panelRect, panel graph.Panel, noteBelow bool) {
	extraTop := 0.0
	if noteBelow {
		extraTop = 13
	}
	ph := r.h - 78 - extraTop
	side := math.Min(r.w-74, ph)
	left := r.x + (r.w-side)/2
	top := r.y + 30 + extraTop
	right := left + side
	bottom := top + side

	ax, ay := saneAxes(panel.XAxis, panel.YAxis)
	scaleX := side / (ax.Max - ax.Min)
	scaleY := side / (ay.Max - ay.Min)
	mapX := func(v float64) float64 {
		return left + (clamp(v, ax.Min, ax.Max)-ax.Min)*scaleX
	}
	mapY := func(v float64) float64 {
		return bottom - (clamp(v, ay.Min, ay.Max)-ay.Min)*scaleY
	}

	if panel.Heatmap != nil {
		p.heatmap(panel.Heatmap, mapX, mapY)
	} else {
		if panel.Background == graph.BackgroundRings {
			for _, r := range panel.Rings {
				p.ring(mapX(0), mapY(0), r*scaleX, graph.ColorRing, 1, nil)
			}
		} else {
			for _, t := range ax.Ticks {
				p.line(mapX(t), top, mapX(t), bottom, gridColor, 1, nil)
			}
			for _, t := range ay.Ticks {
				p.line(left, mapY(t), right, mapY(t), gridColor, 1, nil)
			}
		}
		for _, ch := range panel.Crosshairs {
			p.line(left, mapY(ch.Center.Y), right, mapY(ch.Center.Y), ch.Color, ch.Width, ch.Dash)
			p.line(mapX(ch.Center.X), top, mapX(ch.Center.X), bottom, ch.Color, ch.Width, ch.Dash)
		}
	}
	p.rec.SetStrokeRGBA(rgba(frameColor))
	p.rec.SetLineWidth(1)
	p.setDash(nil)
	p.rec.DrawRectangle(left, top, side, side)
	p.rec.Stroke()

	for _, t := range ax.Ticks {
		p.text(mapX(t), bottom+14, formatTick(t), p.fonts.tick, mutedColor, anchorCenter)
	}
	for _, t := range ay.Ticks {
		p.text(left-6, mapY(t)+4, formatTick(t), p.fonts.tick, mutedColor, anchorRight)
	}
	unit := ax.Unit
	if unit == "" {
		unit = ay.Unit
	}
	xyLabel := "x / y"
	if unit != "" {
		xyLabel += " (" + unit + ")"
	}
	p.text((left+right)/2, bottom+29, xyLabel, p.fonts.axis, mutedColor, anchorCenter)

	p.drawPanelData(panel, mapX, mapY, scaleX)
	p.drawScaleBar(panel, scaleX, left, bottom)
}

// drawPanelData paints references, markers and lines with the panel's pixel
// mappings. It is shared by rectangular and square panels so both paths show
// the same data.
func (p *painter) drawPanelData(panel graph.Panel, mapX, mapY func(float64) float64, scale float64) {
	for _, ref := range panel.References {
		p.drawReference(ref, mapX, mapY, scale)
	}
	for _, ps := range panel.Points {
		pts := make([]graph.Point, len(ps.Points))
		for i, pt := range ps.Points {
			pts[i] = graph.Point{X: mapX(pt.X), Y: mapY(pt.Y)}
		}
		p.markers(pts, ps.Radius, ps.Color, ps.Shape)
	}
	for _, s := range panel.Series {
		pts := make([]graph.Point, len(s.Points))
		for i, pt := range s.Points {
			pts[i] = graph.Point{X: mapX(pt.X), Y: mapY(pt.Y)}
		}
		p.polyline(pts, s.Color, s.Width, s.Dash)
		if s.ShowPoints {
			r := s.MarkerRadius
			if r <= 0 {
				r = 2.5
			}
			p.markers(pts, r, s.Color, s.Marker)
		}
	}
}

// markers draws one point series with the requested marker shape. Squares are
// batched into one path and fill (the default, matching spot diagrams); other
// shapes use the individual primitive calls.
func (p *painter) markers(points []graph.Point, r float64, col color.NRGBA, shape graph.MarkerShape) {
	if len(points) == 0 {
		return
	}
	if r <= 0 {
		r = 2
	}
	switch shape {
	case graph.MarkerCircle:
		p.rec.SetFillRGBA(rgba(col))
		for _, pt := range points {
			p.rec.DrawCircle(pt.X, pt.Y, r)
			p.rec.Fill()
		}
	case graph.MarkerTriangle:
		p.rec.SetFillRGBA(rgba(col))
		for _, pt := range points {
			p.rec.MoveTo(pt.X, pt.Y-r*1.15)
			p.rec.LineTo(pt.X+r, pt.Y+r*0.85)
			p.rec.LineTo(pt.X-r, pt.Y+r*0.85)
			p.rec.ClosePath()
			p.rec.Fill()
		}
	case graph.MarkerCross:
		p.rec.SetStrokeRGBA(rgba(col))
		p.rec.SetLineWidth(math.Max(1, r*0.55))
		p.setDash(nil)
		for _, pt := range points {
			p.rec.MoveTo(pt.X-r, pt.Y-r)
			p.rec.LineTo(pt.X+r, pt.Y+r)
			p.rec.MoveTo(pt.X-r, pt.Y+r)
			p.rec.LineTo(pt.X+r, pt.Y-r)
		}
		p.rec.Stroke()
	default:
		p.rec.SetFillRGBA(rgba(col))
		for _, pt := range points {
			p.rec.MoveTo(pt.X-r, pt.Y-r)
			p.rec.LineTo(pt.X+r, pt.Y-r)
			p.rec.LineTo(pt.X+r, pt.Y+r)
			p.rec.LineTo(pt.X-r, pt.Y+r)
			p.rec.ClosePath()
		}
		p.rec.Fill()
	}
}

func saneAxes(ax, ay graph.Axis) (graph.Axis, graph.Axis) {
	if ax.Max <= ax.Min {
		ax.Max = ax.Min + 1
	}
	if ay.Max <= ay.Min {
		ay.Max = ay.Min + 1
	}
	return ax, ay
}

func (p *painter) drawReference(ref graph.Reference, mapX, mapY func(float64) float64, scale float64) {
	if ref.Kind != graph.ReferenceCircle {
		return
	}
	p.ring(mapX(ref.Center.X), mapY(ref.Center.Y), ref.Radius*scale, ref.Color, ref.Width, ref.Dash)
}

func (p *painter) legendAt(centerX, centerY float64, items []graph.LegendItem) {
	p.legendAtMax(centerX, centerY, items, 0)
}

func (p *painter) legendItemWidths(items []graph.LegendItem) []float64 {
	widths := make([]float64, len(items))
	for i, it := range items {
		w, _ := text.Measure(it.Label, p.fonts.legend)
		widths[i] = 30 + w + 22
	}
	return widths
}

// legendLineCount returns how many rows the legend needs when wrapped at maxW
// (maxW <= 0 means a single row).
func (p *painter) legendLineCount(items []graph.LegendItem, maxW float64) int {
	widths := p.legendItemWidths(items)
	lines, cur := 1, 0.0
	for _, w := range widths {
		if maxW > 0 && cur > 0 && cur+w > maxW {
			lines++
			cur = 0
		}
		cur += w
	}
	return lines
}

func (p *painter) legendAtMax(centerX, centerY float64, items []graph.LegendItem, maxW float64) int {
	widths := p.legendItemWidths(items)
	// Split into rows; maxW <= 0 keeps everything on one row.
	var rows [][]int
	var cur []int
	curW := 0.0
	for i, w := range widths {
		if maxW > 0 && len(cur) > 0 && curW+w > maxW {
			rows = append(rows, cur)
			cur = nil
			curW = 0
		}
		cur = append(cur, i)
		curW += w
	}
	if len(cur) > 0 {
		rows = append(rows, cur)
	}
	for rowIdx, row := range rows {
		total := 0.0
		for _, i := range row {
			total += widths[i]
		}
		x := centerX - total/2
		y := centerY + float64(rowIdx)*15
		for _, i := range row {
			it := items[i]
			switch it.Symbol {
			case graph.LegendDot:
				p.dot(x+9, y-4, 3, it.Color)
			case graph.LegendRing:
				p.ring(x+9, y-4, 6, it.Color, 1.2, it.Dash)
			case graph.LegendCross:
				p.cross(x+9, y-4, 5, it.Color, 1.2, it.Dash)
			default:
				p.line(x, y-4, x+20, y-4, it.Color, 2.2, it.Dash)
			}
			p.text(x+24, y, it.Label, p.fonts.legend, mutedColor, anchorLeft)
			x += widths[i]
		}
	}
	return len(rows)
}

func (p *painter) cross(x, y, half float64, col color.NRGBA, width float64, dash []float64) {
	p.line(x-half, y, x+half, y, col, width, dash)
	p.line(x, y-half, x, y+half, col, width, dash)
}

// heatStops is an inferno-like sequential pseudo-colour ramp from
// black/violet (low) to pale yellow (high).
var heatStops = []struct {
	t       float64
	r, g, b uint8
}{
	{0.00, 4, 4, 12},
	{0.13, 28, 12, 68},
	{0.25, 80, 18, 105},
	{0.38, 130, 34, 106},
	{0.50, 183, 54, 86},
	{0.63, 226, 88, 52},
	{0.75, 249, 140, 10},
	{0.88, 250, 198, 49},
	{1.00, 252, 255, 168},
}

// divergingStops is the blue-white-red signed ramp centred on zero (OPD).
var divergingStops = []struct {
	t       float64
	r, g, b uint8
}{
	{0.00, 49, 54, 149},
	{0.25, 116, 173, 209},
	{0.50, 247, 247, 247},
	{0.75, 244, 165, 130},
	{1.00, 165, 0, 38},
}

type colourStop struct {
	t       float64
	r, g, b uint8
}

func rampColor(stops []colourStop, t float64) color.NRGBA {
	if len(stops) == 0 {
		return color.NRGBA{}
	}
	if math.IsNaN(t) || t <= 0 {
		return color.NRGBA{stops[0].r, stops[0].g, stops[0].b, 255}
	}
	if t >= 1 {
		last := stops[len(stops)-1]
		return color.NRGBA{last.r, last.g, last.b, 255}
	}
	for i := 0; i+1 < len(stops); i++ {
		a, b := stops[i], stops[i+1]
		if t <= b.t {
			f := (t - a.t) / (b.t - a.t)
			lerp := func(x, y uint8) uint8 {
				return uint8(math.Round(float64(x) + f*(float64(y)-float64(x))))
			}
			return color.NRGBA{lerp(a.r, b.r), lerp(a.g, b.g), lerp(a.b, b.b), 255}
		}
	}
	last := stops[len(stops)-1]
	return color.NRGBA{last.r, last.g, last.b, 255}
}

func heatColourStops() []colourStop {
	out := make([]colourStop, len(heatStops))
	for i, s := range heatStops {
		out[i] = colourStop{t: s.t, r: s.r, g: s.g, b: s.b}
	}
	return out
}

func divergingColourStops() []colourStop {
	out := make([]colourStop, len(divergingStops))
	for i, s := range divergingStops {
		out[i] = colourStop{t: s.t, r: s.r, g: s.g, b: s.b}
	}
	return out
}

// heatColor maps t in [0,1] to the sequential pseudo-colour palette.
func heatColor(t float64) color.NRGBA {
	return rampColor(heatColourStops(), t)
}

func paletteColor(p graph.HeatmapPalette, t float64) color.NRGBA {
	if p == graph.HeatmapDiverging {
		return rampColor(divergingColourStops(), t)
	}
	return heatColor(t)
}

// heatmap paints a scalar grid as quantized pseudo-colour cell rectangles,
// batched into one filled path per colour level so the SVG and raster
// backends both stay compact and fast. NaN/Inf cells are skipped (blank).
func (p *painter) heatmap(hm *graph.Heatmap, mapX, mapY func(float64) float64) {
	if hm == nil || hm.NX <= 0 || hm.NY <= 0 || len(hm.Values) != hm.NX*hm.NY {
		return
	}
	const levels = 64
	span := hm.Max - hm.Min
	buckets := make([][]float64, levels)
	for j := 0; j < hm.NY; j++ {
		y0 := hm.Y0 + float64(j)*hm.DY
		y1 := y0 + hm.DY
		py := mapY(y1)
		ph := mapY(y0) - py
		for i := 0; i < hm.NX; i++ {
			v := hm.Values[j*hm.NX+i]
			if math.IsNaN(v) || math.IsInf(v, 0) {
				continue
			}
			t := 0.0
			if span > 0 {
				t = (v - hm.Min) / span
			}
			if t < 0 {
				t = 0
			}
			if t > 1 {
				t = 1
			}
			b := int(math.Round(t * float64(levels-1)))
			x0 := hm.X0 + float64(i)*hm.DX
			px := mapX(x0)
			pw := mapX(x0+hm.DX) - px
			buckets[b] = append(buckets[b], px, py, pw+0.35, ph+0.35)
		}
	}
	for b := 0; b < levels; b++ {
		rects := buckets[b]
		if len(rects) == 0 {
			continue
		}
		t := float64(b) / float64(levels-1)
		p.rec.SetFillRGBA(rgba(paletteColor(hm.Palette, t)))
		for k := 0; k < len(rects); k += 4 {
			x, y, w, h := rects[k], rects[k+1], rects[k+2], rects[k+3]
			p.rec.MoveTo(x, y)
			p.rec.LineTo(x+w, y)
			p.rec.LineTo(x+w, y+h)
			p.rec.LineTo(x, y+h)
			p.rec.ClosePath()
		}
		p.rec.Fill()
	}
}

// colorbar draws the horizontal pseudo-colour scale in the graph header.
func (p *painter) colorbar(centerX, top float64, cb *graph.Colorbar) {
	const (
		barW = 200.0
		barH = 11.0
		n    = 64
	)
	x0 := centerX - barW/2
	y0 := top + 4
	for i := 0; i < n; i++ {
		t := float64(i) / float64(n-1)
		p.rec.SetFillRGBA(rgba(paletteColor(cb.Palette, t)))
		p.rec.DrawRectangle(x0+barW*float64(i)/float64(n), y0, barW/float64(n)+0.4, barH)
		p.rec.Fill()
	}
	p.rec.SetStrokeRGBA(rgba(frameColor))
	p.rec.SetLineWidth(1)
	p.setDash(nil)
	p.rec.DrawRectangle(x0, y0, barW, barH)
	p.rec.Stroke()
	if cb.Label != "" {
		p.text(x0-10, y0+barH-1, cb.Label, p.fonts.note, mutedColor, anchorRight)
	}
	mid := (cb.Min + cb.Max) / 2
	p.text(x0, y0+barH+11, formatTick(cb.Min), p.fonts.tick, mutedColor, anchorCenter)
	p.text(x0+barW/2, y0+barH+11, formatTick(mid), p.fonts.tick, mutedColor, anchorCenter)
	p.text(x0+barW, y0+barH+11, formatTick(cb.Max), p.fonts.tick, mutedColor, anchorCenter)
}

func (p *painter) drawScaleBar(panel graph.Panel, scaleX, left, bottom float64) {
	if panel.ScaleBar == nil || panel.ScaleBar.Length <= 0 {
		return
	}
	barPx := panel.ScaleBar.Length * scaleX
	if barPx <= 1 {
		return
	}
	x := left + 12
	y := bottom - 12
	p.rec.SetFillRGBA(1, 1, 1, 0.92)
	p.rec.DrawRectangle(x-5, y-15, barPx+10, 20)
	p.rec.Fill()
	p.line(x, y, x+barPx, y, textColor, 1.2, nil)
	p.line(x, y-3, x, y+3, textColor, 1, nil)
	p.line(x+barPx, y-3, x+barPx, y+3, textColor, 1, nil)
	label := panel.ScaleBar.Label
	if label == "" {
		label = formatTick(panel.ScaleBar.Length) + " um"
	}
	p.text(x+barPx/2, y-6, label, p.fonts.tick, mutedColor, anchorCenter)
}

func rgba(c color.NRGBA) (float64, float64, float64, float64) {
	return float64(c.R) / 255, float64(c.G) / 255, float64(c.B) / 255, float64(c.A) / 255
}

func clamp(v, min, max float64) float64 {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

func formatTick(v float64) string {
	if math.Abs(v) < 5e-13 {
		return "0"
	}
	// Three significant digits keep the label readable while hiding the
	// floating-point dust in values like -0.1 + 0.05 + 0.05.
	exp := int(math.Floor(math.Log10(math.Abs(v))))
	decimals := 3 - exp - 1
	if decimals < 0 {
		decimals = 0
	}
	if decimals > 9 {
		decimals = 9
	}
	s := strconv.FormatFloat(v, 'f', decimals, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(s, "0")
		s = strings.TrimRight(s, ".")
	}
	if s == "0" || s == "-0" {
		return strconv.FormatFloat(v, 'g', 3, 64)
	}
	return s
}
