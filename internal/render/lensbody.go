package render

import (
	"fmt"
	"math"
	"strings"

	"github.com/onohiroki/rayweaver/internal/types"
)

type element struct {
	Index      int
	r1Idx      int
	r2Idx      int
	r1Surf     types.Surface
	r2Surf     types.Surface
	h1         float64
	h2         float64
	r1Cemented bool
	r2Cemented bool
}

func computeZPositions(surfaces []types.Surface) []float64 {
	precomputed := false
	for _, s := range surfaces {
		if s.PhysicalZ != 0 {
			precomputed = true
			break
		}
	}
	if precomputed {
		z := make([]float64, len(surfaces))
		for i, s := range surfaces {
			z[i] = s.PhysicalZ
		}
		return z
	}
	z := make([]float64, len(surfaces))
	var acc float64
	for i := 0; i < len(surfaces); i++ {
		z[i] = acc
		acc += surfaces[i].Thickness
	}
	return z
}

func globalMaxSemiDiameter(surfaces []types.Surface) float64 {
	maxH := 1.0
	for _, s := range surfaces {
		if d := s.ReportDiameter(); d > 0 {
			h := d / 2
			if h > maxH {
				maxH = h
			}
		}
	}
	return maxH
}

// isGlassSurface reports whether the surface bounds a glass medium on its
// exit side (used to detect cemented interfaces between two glass elements).
func isGlassSurface(s types.Surface) bool {
	return !s.Material.IsAir() && s.Material.Key != "1"
}

// findElementPairs returns the surface index pairs (front, rear) of the glass
// elements in an optical axis order. A glass surface (exit side is glass)
// starts an element at its rear surface.
func findElementPairs(surfaces []types.Surface) [][2]int {
	var pairs [][2]int
	for i := 0; i < len(surfaces); {
		if !isGlassSurface(surfaces[i]) {
			i++
			continue
		}
		r1 := i
		r2 := i + 1
		if r2 >= len(surfaces) {
			break
		}
		pairs = append(pairs, [2]int{r1, r2})
		i = r2
	}
	return pairs
}

func findElements(surfaces []types.Surface, globalMaxH float64) []element {
	elems := make([]element, 0)
	elemIdx := 1
	for _, pair := range findElementPairs(surfaces) {
		r1, r2 := pair[0], pair[1]
		elems = append(elems, element{
			Index:      elemIdx,
			r1Idx:      r1,
			r2Idx:      r2,
			r1Surf:     surfaces[r1],
			r2Surf:     surfaces[r2],
			h1:         surfaceSemiDiameter(surfaces[r1], globalMaxH),
			h2:         surfaceSemiDiameter(surfaces[r2], globalMaxH),
			r1Cemented: r1 > 0 && isGlassSurface(surfaces[r1-1]),
			r2Cemented: r2 < len(surfaces) && isGlassSurface(surfaces[r2]),
		})
		elemIdx++
	}
	return elems
}

// findElementsWithHeights builds the drawn elements with the resolved display
// semi-diameters from the scene (see resolveDisplayAperture).
func findElementsWithHeights(surfaces []types.Surface, semi []float64) []element {
	elems := make([]element, 0)
	elemIdx := 1
	for _, pair := range findElementPairs(surfaces) {
		r1, r2 := pair[0], pair[1]
		h1, h2 := 1.0, 1.0
		if r1 < len(semi) && semi[r1] > 0 {
			h1 = semi[r1]
		}
		if r2 < len(semi) && semi[r2] > 0 {
			h2 = semi[r2]
		}
		elems = append(elems, element{
			Index:      elemIdx,
			r1Idx:      r1,
			r2Idx:      r2,
			r1Surf:     surfaces[r1],
			r2Surf:     surfaces[r2],
			h1:         h1,
			h2:         h2,
			r1Cemented: r1 > 0 && isGlassSurface(surfaces[r1-1]),
			r2Cemented: r2 < len(surfaces) && isGlassSurface(surfaces[r2]),
		})
		elemIdx++
	}
	return elems
}

// CountElements returns how many lens elements findElements detects.
func CountElements(surfaces []types.Surface) int {
	return len(findElements(surfaces, globalMaxSemiDiameter(surfaces)))
}

func buildElemPath(e element, z1, z2 float64) string {
	ee := computeElemEdges(e, z1, z2)

	var b strings.Builder

	b.WriteString(surfaceDownPath(e.r1Surf, ee.h1eff, z1))

	b.WriteByte(' ')
	b.WriteString(edgeToPath(ee.bottomPts))

	b.WriteByte(' ')
	b.WriteString(surfaceUpPath(e.r2Surf, ee.h2eff, z2))

	b.WriteByte(' ')
	b.WriteString(edgeToPath(ee.topPts))

	b.WriteString(" Z")
	return b.String()
}

// elemEdge holds the per-surface effective heights, sag values and the
// top/bottom edge polylines of a lens element. topPts runs from the surface-2
// edge to the surface-1 edge; bottomPts runs from the surface-1 edge to the
// surface-2 edge. Both include their endpoints (each polylines' first point
// coincides with where the adjacent curved surface ends).
type elemEdge struct {
	h1eff     float64
	h2eff     float64
	sag1h     float64
	sag1mh    float64
	sag2h     float64
	sag2mh    float64
	topPts    []vec2
	bottomPts []vec2
}

// validAtHeight reports whether the surface's sag is well-defined at height h.
// For non-plane surfaces h must not exceed the radius of curvature (sag(h) is
// NaN beyond it); planes are valid at any height.
func validAtHeight(surf types.Surface, h float64) bool {
	r := math.Abs(surf.Radius())
	return r == 0 || h <= r
}

// computeElemEdges evaluates each surface and builds the top and bottom rim
// geometry. The lens is classified from the two curvatures alone: a diverging
// (concave) lens has c1 < c2 (edge thickness greater than the center), a
// converging (convex) lens has c1 >= c2. This covers biconvex, biconcave,
// plano and meniscus shapes alike.
//
//   - Cemented element: at least one surface is bonded to the neighbouring
//     element, so both elements draw that surface at its own semi-diameter
//     (never the taller shared height) and the interface curves coincide. The
//     rim is an axial land along the taller rim plus a diagonal to the shorter
//     rim, so a lens whose free front is the largest diameter keeps a
//     parallel-to-axis edge before it steps in to the bond. A Z-flange is
//     never used on a bonded surface: it would cross the interface into the
//     neighbouring element.
//   - Concave lens (c1 < c2) with two free surfaces: the chamfer carrier (the
//     surface from which the edge chamfer extends) is the taller surface —
//     except for negative curvature radii where the mirror-image geometry
//     makes surface 2 the carrier.  The chamfer geometry depends on the
//     curvature sign:
//   - Positive curvature: when the carrier edge is closer to the image plane
//     (zChamfer >= zOther), the taller surface's rim is the element's physical
//     edge, so the edge is drawn as the real edge: an axial land at the
//     carrier height running from the carrier rim back to the other surface's
//     rim, then a radial shoulder to the other rim's height. A +Z flange there
//     would draw a face perpendicular to the axis outside the element, since
//     the carrier rim is already the most +Z point of the body. Otherwise
//     (zChamfer < zOther) the classic midpoint-Z chamfer is used.
//   - Negative curvature (c1 < 0): the carrier is surface 2.
//     When Z1 < Z2 (R2's edge lies on the +Z side of R1's edge,
//     e.g. a tight concave R1 with a looser R2): classic midpoint
//     chamfer — a Z-parallel line at the carrier height (Y2) up to the
//     midpoint of Z1 and Z2, then a single diagonal to Y1 (no vertical
//     segment).  When Z1 >= Z2 (e.g. a rear negative meniscus whose
//     large rear rim curls back past the front edge): the chamfer
//     extends from z2Top in the −Z direction by the edge thickness
//     (minimum 1 mm), drops vertically to the Y-midpoint, then connects
//     diagonally to p1Top.
//     Equal-height elements keep a plain horizontal rim.
//   - Convex lens (c1 >= c2) with two free surfaces: both surfaces are drawn
//     at the taller surface's height so the rim is a plain horizontal line,
//     the classic drawing style. When that shared height would exceed a
//     surface's radius of curvature (the sag becomes undefined), it falls back
//     to the per-surface heights joined by a straight diagonal.
//
// If the element's two surfaces cross (their axial spacing reaches zero at
// some height), the element is clipped at that height so nothing is drawn
// beyond the crossing.
func computeElemEdges(e element, z1, z2 float64) elemEdge {
	c1 := e.r1Surf.Curvature
	c2 := e.r2Surf.Curvature
	concave := c1 < c2

	h1eff, h2eff := e.h1, e.h2
	// Cemented surfaces are always drawn at their own semi-diameter; only a
	// convex element with two free surfaces may share the taller height.
	if !concave && !e.r1Cemented && !e.r2Cemented {
		hShared := math.Max(e.h1, e.h2)
		if validAtHeight(e.r1Surf, hShared) && validAtHeight(e.r2Surf, hShared) {
			h1eff, h2eff = hShared, hShared
		}
	}

	// Clip the element at the height where its two surfaces first cross.
	if hc, ok := surfaceCrossHeight(e, z1, z2, math.Min(h1eff, h2eff)); ok && hc > 0 {
		h1eff, h2eff = hc, hc
	}

	ee := elemEdge{
		h1eff:  h1eff,
		h2eff:  h2eff,
		sag1h:  globalSag(e.r1Surf, h1eff),
		sag1mh: globalSag(e.r1Surf, -h1eff),
		sag2h:  globalSag(e.r2Surf, h2eff),
		sag2mh: globalSag(e.r2Surf, -h2eff),
	}

	z1Top := z1 + ee.sag1h
	z2Top := z2 + ee.sag2h
	p1Top := vec2{X: z1Top, Y: h1eff}
	p2Top := vec2{X: z2Top, Y: h2eff}
	p1Bot := vec2{X: z1 + ee.sag1mh, Y: -h1eff}
	p2Bot := vec2{X: z2 + ee.sag2mh, Y: -h2eff}

	if h1eff == h2eff {
		ee.topPts = []vec2{p2Top, p1Top}
		ee.bottomPts = []vec2{p1Bot, p2Bot}
		return ee
	}

	// Cemented element: a bonded surface is drawn at its own semi-diameter,
	// and the neighbouring element draws the identical curve, so the rim has
	// to close on this element's side of the bond. The axial land follows the
	// taller rim — the element's physical edge — and the diagonal falls on the
	// shorter one, which is the bonded surface when the bond is the smaller
	// diameter. The ±1 mm Z-flange used on a free edge is never drawn on a
	// bonded one: it would cross the interface into the neighbouring element.
	if e.r1Cemented || e.r2Cemented {
		landR1 := h1eff >= h2eff
		hLand, zLand, zOther := h2eff, z2Top, z1Top
		if landR1 {
			hLand, zLand, zOther = h1eff, z1Top, z2Top
		}
		zLandEnd := (zLand + zOther) / 2
		ee.topPts = []vec2{p2Top, {X: zLandEnd, Y: hLand}, p1Top}
		ee.bottomPts = []vec2{p1Bot, {X: zLandEnd, Y: -hLand}, p2Bot}
		return ee
	}

	// Convex lens with unequal effective heights (the shared height broke):
	// join the two edges directly with a diagonal.
	if !concave {
		ee.topPts = []vec2{p2Top, p1Top}
		ee.bottomPts = []vec2{p1Bot, p2Bot}
		return ee
	}

	// Unequal heights on a concave lens: the chamfer (horizontal, parallel to
	// the optical axis) is placed on the taller surface; the other surface
	// connects diagonally. The chamfer point must always sit at a greater
	// height (in absolute value) than where the diagonal meets the other
	// surface; when the negative-curvature carrier below puts the chamfer on
	// the shorter side, connect with a horizontal rim at a shared height
	// instead (the taller height when both surfaces are well-defined there,
	// else the shorter one).
	chamferR1 := h1eff >= h2eff
	// Negative curvature radii produce a mirror-image geometry: the chamfer
	// carrier is always surface 2 (R2/Z2) rather than the taller surface.
	if c1 < 0 {
		chamferR1 = false
	}
	var hChamfer, zChamfer, hOther, zOther float64
	if chamferR1 {
		hChamfer, zChamfer = h1eff, z1Top
		hOther, zOther = h2eff, z2Top
	} else {
		hChamfer, zChamfer = h2eff, z2Top
		hOther, zOther = h1eff, z1Top
	}

	if hChamfer < hOther {
		// Chamfer on the shorter side is invalid geometry. Connect with a
		// horizontal rim instead: draw both surfaces at one shared height,
		// preferring the taller height when both surfaces are well-defined
		// there, otherwise the shorter one (always well-defined).
		hShared := math.Min(h1eff, h2eff)
		if hMax := math.Max(h1eff, h2eff); validAtHeight(e.r1Surf, hMax) && validAtHeight(e.r2Surf, hMax) {
			hShared = hMax
		}
		ee.h1eff, ee.h2eff = hShared, hShared
		ee.sag1h = globalSag(e.r1Surf, hShared)
		ee.sag1mh = globalSag(e.r1Surf, -hShared)
		ee.sag2h = globalSag(e.r2Surf, hShared)
		ee.sag2mh = globalSag(e.r2Surf, -hShared)
		zt1, zt2 := z1+ee.sag1h, z2+ee.sag2h
		ee.topPts = []vec2{{X: zt2, Y: hShared}, {X: zt1, Y: hShared}}
		ee.bottomPts = []vec2{{X: z1 + ee.sag1mh, Y: -hShared}, {X: z2 + ee.sag2mh, Y: -hShared}}
		return ee
	}

	// Negative curvature: mirror-image geometry.  The chamfer carrier is
	// surface 2 (swapped above), so zChamfer = z2Top and zOther = z1Top.
	// Z1 < Z2 restores the classic midpoint chamfer (no vertical segment);
	// Z1 >= Z2 keeps the 1 mm −Z chamfer with the vertical drop.
	if c1 < 0 {
		if zChamfer > zOther {
			chZ := (zChamfer + zOther) / 2
			ee.topPts = []vec2{p2Top, vec2{X: chZ, Y: hChamfer}, p1Top}
			ee.bottomPts = []vec2{p1Bot, vec2{X: chZ, Y: -hChamfer}, p2Bot}
		} else {
			chamferZ := zChamfer - 1.0
			chamferY := (h1eff + h2eff) / 2
			ee.topPts = []vec2{p2Top, vec2{X: chamferZ, Y: hChamfer}, vec2{X: chamferZ, Y: chamferY}, p1Top}
			ee.bottomPts = []vec2{p1Bot, vec2{X: chamferZ, Y: -chamferY}, vec2{X: chamferZ, Y: -hChamfer}, p2Bot}
		}
	} else if zChamfer >= zOther {
		// Positive curvature with the carrier rim already at the most +Z
		// point of the body: the taller surface's rim is the element's
		// physical edge. Draw the real edge — a land at the carrier height
		// from the carrier rim back to the other rim, then a radial shoulder
		// down to the other rim's height. A +Z flange would draw a face
		// perpendicular to the axis outside the element.
		ee.topPts = []vec2{p2Top, vec2{X: zOther, Y: hChamfer}, p1Top}
		ee.bottomPts = []vec2{p1Bot, vec2{X: zOther, Y: -hChamfer}, p2Bot}
	} else {
		chZ := (zChamfer + zOther) / 2
		ee.topPts = []vec2{p2Top, vec2{X: chZ, Y: hChamfer}, p1Top}
		ee.bottomPts = []vec2{p1Bot, vec2{X: chZ, Y: -hChamfer}, p2Bot}
	}
	return ee
}

// surfaceCrossHeight returns the height at which the element's two surfaces
// first meet (z1+sag1(h) == z2+sag2(h)) within [0, hmax], and whether such a
// crossing exists. Beyond the crossing the lens body would be
// self-intersecting, so the element is clipped there.
func surfaceCrossHeight(e element, z1, z2, hmax float64) (float64, bool) {
	if hmax <= 0 {
		return 0, false
	}
	n := 64
	var prevH, prevSp float64
	for i := 0; i <= n; i++ {
		h := hmax * float64(i) / float64(n)
		sp := (z2 + globalSag(e.r2Surf, h)) - (z1 + globalSag(e.r1Surf, h))
		if math.IsNaN(sp) {
			return 0, false
		}
		if i == 0 {
			if sp <= 0 {
				return 0, true
			}
			prevH, prevSp = h, sp
			continue
		}
		if sp <= 0 {
			t := prevSp / (prevSp - sp)
			return prevH + t*(h-prevH), true
		}
		prevH, prevSp = h, sp
	}
	return 0, false
}

// edgeToPath appends the polyline as absolute L commands (the caller's current
// point is already the first point of the polyline).
func edgeToPath(pts []vec2) string {
	var b strings.Builder
	for _, p := range pts {
		b.WriteString(fmt.Sprintf("L %.6f,%.6f", p.X, p.Y))
		b.WriteByte(' ')
	}
	return b.String()
}

// buildStopLines returns the aperture-stop marker as SVG path commands: short
// vertical line segments above and below the stop surface's clear aperture
// (at ± half the stop diameter). It only draws a marker when a stop surface is
// defined (stopID > 0) and found among the surfaces; otherwise nothing is
// emitted. The returned paths start with "M " and are wrapped in a
// <path class="stop"> by the SVG renderer or rasterized by the PNG renderer.
func buildStopLines(surfaces []types.Surface, zPos []float64, stopID int) []string {
	if stopID <= 0 {
		return nil
	}
	var out []string
	for i := 0; i < len(surfaces); i++ {
		if surfaces[i].ID != stopID {
			continue
		}
		if surfaces[i].Diameter <= 0 {
			return nil
		}
		z := zPos[i]
		sag := globalSag(surfaces[i], 0)
		x := z + sag
		h := surfaces[i].Diameter / 2
		tick := h * 0.2
		if tick < 0.5 {
			tick = 0.5
		}
		out = append(out, fmt.Sprintf("M %.6f,%.6f L %.6f,%.6f M %.6f,%.6f L %.6f,%.6f",
			x, h, x, h+tick, x, -h, x, -h-tick))
		return out
	}
	return out
}
