// Package graph holds the resolution-independent data model of the graphs the
// CLI draws. It has no drawing dependencies: the builders produce axes, series
// and annotations in data coordinates, and a renderer (internal/graph/ggrender)
// turns them into pixels or SVG.
package graph

import "image/color"

// Kind identifies one graph type. The strings are the `graph` sub-commands.
type Kind string

const (
	KindSpot                 Kind = "spot"
	KindTransverse           Kind = "transverse"
	KindLongitudinal         Kind = "longitudinal"
	KindMTF                  Kind = "mtf"
	KindPSF                  Kind = "psf"
	KindOPD                  Kind = "opd"
	KindOPDMap               Kind = "opd-map"
	KindElementPowers        Kind = "element-powers"
	KindDistortion           Kind = "distortion"
	KindFieldCurvature       Kind = "field-curvature"
	KindColor                Kind = "color"
	KindRelativeIllumination Kind = "relative-illumination"
	KindEncircledEnergy      Kind = "encircled-energy"
	KindSeidel               Kind = "seidel"
	KindSheet                Kind = "sheet"
	KindPlot                 Kind = "plot"
)

// MarkerShape selects the marker drawn for a scatter point or line vertex.
type MarkerShape uint8

const (
	MarkerSquare MarkerShape = iota
	MarkerCircle
	MarkerTriangle
	MarkerCross
)

// ParseKind accepts a sub-command word and its documented aliases.
func ParseKind(s string) (Kind, error) {
	switch s {
	case string(KindSpot), "spot-diagram":
		return KindSpot, nil
	case string(KindTransverse), "ray-fan", "fan":
		return KindTransverse, nil
	case string(KindLongitudinal), "long":
		return KindLongitudinal, nil
	case string(KindMTF), "mtf-curve":
		return KindMTF, nil
	case string(KindPSF), "psf-map", "psf-diagram":
		return KindPSF, nil
	case string(KindOPD), "opd-line", "wavefront-line":
		return KindOPD, nil
	case string(KindOPDMap), "opd-heatmap", "wavefront-map":
		return KindOPDMap, nil
	case string(KindElementPowers), "powers", "element-powers-chart":
		return KindElementPowers, nil
	case string(KindDistortion):
		return KindDistortion, nil
	case string(KindFieldCurvature):
		return KindFieldCurvature, nil
	case string(KindColor):
		return KindColor, nil
	case string(KindRelativeIllumination):
		return KindRelativeIllumination, nil
	case string(KindEncircledEnergy):
		return KindEncircledEnergy, nil
	case string(KindSeidel):
		return KindSeidel, nil
	case string(KindSheet), "all", "overview", "a4":
		return KindSheet, nil
	default:
		return "", &UnknownKindError{Value: s}
	}
}

// UnknownKindError reports an unrecognised graph sub-command.
type UnknownKindError struct{ Value string }

func (e *UnknownKindError) Error() string {
	return "unknown graph " + e.Value + " (want spot, transverse, longitudinal, mtf, psf, opd, opd-map, element-powers, distortion, field-curvature, color, relative-illumination, encircled-energy, seidel or sheet)"
}

// Point is one sample in data coordinates.
type Point struct {
	X, Y float64
}

// Axis describes one axis: its label, unit, range and preferred ticks. The
// renderer only maps these values to pixels; it never chooses the domain.
type Axis struct {
	Label string
	Unit  string
	Min   float64
	Max   float64
	Ticks []float64
}

// Series is a line through data points.
type Series struct {
	Label  string
	Color  color.NRGBA
	Width  float64
	Dash   []float64
	Points []Point
	// ShowPoints draws a marker at each Point; Marker and MarkerRadius select
	// the shape and size (zero radius uses the renderer default).
	ShowPoints   bool
	Marker       MarkerShape
	MarkerRadius float64
}

// PointSeries is a set of markers (a spot diagram). Radius is in pixels.
type PointSeries struct {
	Label  string
	Color  color.NRGBA
	Radius float64
	Shape  MarkerShape
	Points []Point
}

// ReferenceKind selects a reference annotation drawn behind the data.
type ReferenceKind string

const (
	ReferenceCircle ReferenceKind = "circle"
)

// Reference is a scale/reference annotation in data coordinates.
type Reference struct {
	Kind   ReferenceKind
	Center Point
	Radius float64
	Color  color.NRGBA
	Width  float64
	Dash   []float64
}

// LegendSymbol is the glyph drawn before a legend label.
type LegendSymbol string

const (
	LegendLine  LegendSymbol = "line"
	LegendDot   LegendSymbol = "dot"
	LegendRing  LegendSymbol = "ring"
	LegendCross LegendSymbol = "cross"
)

// LegendItem is one entry in the sheet-level legend.
type LegendItem struct {
	Label  string
	Color  color.NRGBA
	Symbol LegendSymbol
	Dash   []float64
}

// BackgroundKind selects the panel backdrop.
type BackgroundKind uint8

const (
	// BackgroundGrid is the rectangular grid used by the line plots.
	BackgroundGrid BackgroundKind = iota
	// BackgroundRings draws concentric circles about the panel origin.
	BackgroundRings
)

// Crosshair is a full-width/full-height pair of lines at Center, in data
// coordinates. A nil Dash is solid.
type Crosshair struct {
	Center Point
	Color  color.NRGBA
	Width  float64
	Dash   []float64
}

// ScaleBar is a labelled reference length in data units, drawn at the panel
// corner.
type ScaleBar struct {
	Length float64
	Label  string
}

// HeatmapPalette selects the pseudo-colour ramp for a Heatmap or Colorbar.
type HeatmapPalette uint8

const (
	// HeatmapPseudo is the sequential black/violet-to-pale-yellow ramp.
	HeatmapPseudo HeatmapPalette = iota
	// HeatmapDiverging is the blue-white-red ramp for signed values centred
	// on zero (used by OPD maps).
	HeatmapDiverging
)

// Heatmap is a 2D scalar grid drawn as a pseudo-colour image inside a panel.
// Values are row-major with row 0 at Y0 (bottom); X0/Y0 is the lower-left
// corner and DX/DY the cell size in axis units. Values map linearly from
// [Min, Max] to the selected palette; NaN/Inf cells are left blank.
type Heatmap struct {
	NX, NY   int
	X0, Y0   float64
	DX, DY   float64
	Values   []float64
	Min, Max float64
	Palette  HeatmapPalette
}

// Colorbar describes the horizontal pseudo-colour scale shown in the graph
// header (used by heatmap graphs such as PSF and OPD maps).
type Colorbar struct {
	Label    string
	Min, Max float64
	Palette  HeatmapPalette
}

// Panel is one field's plot. Square asks the renderer to use equal x and y
// units (spot diagrams, PSF maps).
type Panel struct {
	Title      string
	Note       string
	XAxis      Axis
	YAxis      Axis
	Series     []Series
	Points     []PointSeries
	References []Reference
	Heatmap    *Heatmap
	Square     bool
	Background BackgroundKind
	Rings      []float64
	Crosshairs []Crosshair
	ScaleBar   *ScaleBar
}

// Graph is one sheet: a title, a legend and a grid of panels. Width is the
// preferred canvas width in pixels; the renderer computes the height from the
// panel count.
type Graph struct {
	Kind     Kind
	Title    string
	Subtitle string
	Width    int
	// Columns overrides the automatic panel grid width (0 = up to 3, or the
	// natural count for one row).
	Columns int
	// Portrait asks the single-graph layout to make panels taller than wide.
	Portrait bool
	// Wide stretches a single-panel chart across the canvas width with a
	// taller panel (used by the element-powers chart).
	Wide     bool
	Colorbar *Colorbar
	Legend   []LegendItem
	Panels   []Panel
	Meta     map[string]string
}

// DefaultWidth is the canvas width when the caller does not set one.
const DefaultWidth = 1100

// Section is one titled block of a Sheet: a copy of a Graph's title, legend
// and panels.
type Section struct {
	Title    string
	Subtitle string
	Columns  int
	Portrait bool
	Legend   []LegendItem
	Panels   []Panel
}

// SheetLayout selects how sections are arranged on a page.
type SheetLayout uint8

const (
	// SheetStacked stacks every section vertically.
	SheetStacked SheetLayout = iota
	// SheetSplit puts sections 0 and 2 in a left column and section 1 in a
	// right column (used by the A4 aberration sheet).
	SheetSplit
)

// Sheet is a fixed page (A4 landscape in practice) holding several graph
// sections.
type Sheet struct {
	Title    string
	Width    int
	Height   int
	Layout   SheetLayout
	Sections []Section
}

// NewSheet composes graph sections into one page. Nil graphs and graphs with
// no panels are skipped.
func NewSheet(title string, width, height int, graphs ...*Graph) *Sheet {
	s := &Sheet{Title: title, Width: width, Height: height}
	for _, g := range graphs {
		if g == nil || len(g.Panels) == 0 {
			continue
		}
		s.Sections = append(s.Sections, Section{
			Title: g.Title, Subtitle: g.Subtitle, Columns: g.Columns,
			Portrait: g.Portrait, Legend: g.Legend, Panels: g.Panels,
		})
	}
	return s
}
