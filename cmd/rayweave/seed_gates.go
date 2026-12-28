package main

import (
	"fmt"
	"math"

	"github.com/onohiroki/rayweaver/internal/chief"
	"github.com/onohiroki/rayweaver/internal/constraint"
	"github.com/onohiroki/rayweaver/internal/raymath"
	"github.com/onohiroki/rayweaver/internal/types"
)

// The gate definitions live here, once. The evaluator asks three questions in
// cost order — geometry, first order, glass edge — and the cascade's violation
// score asks the same three questions without short-circuiting, so the ranking
// and the verdict can never drift apart (and the GPU kernel is written against
// this file, not against a copy of it).
//
// A gate reports two things: Reason, the rejection key of the first limit the
// sample misses (empty when it passes), and Violation, the worst distance
// outside any limit it checked (0 inside, 1 exactly on the boundary). A caller
// that only ranks near-misses ignores Reason and takes the worst Violation.

// seedGate is one group of numeric gates (one stage) and its outcome.
type seedGate struct {
	Stage     int
	Reason    string
	Violation float64
}

// failed reports whether a limit was missed.
func (g seedGate) failed() bool { return g.Reason != "" }

// miss reports whether a gate rejects under the evaluation's margin: the gate
// must be outside its limit by more than the margin (0 = the exact boundary).
// The margin exists so a CPU run can judge the way the device screen does, which
// keeps a boundary sample on the CPU.
func (c *seedContext) miss(g seedGate) bool {
	return g.failed() && g.Violation > c.margin
}

// worse keeps the largest violation seen in the group.
func (g *seedGate) worse(v float64) {
	if v > g.Violation {
		g.Violation = v
	}
}

// ratioMiss is how far a measurement sits outside a symmetric tolerance:
// 0 inside, 1 on the boundary, >1 by that many tolerances.
func ratioMiss(delta, limit float64) float64 {
	if limit <= 0 {
		return 0
	}
	return delta/limit - 1
}

// floorMiss is how far a measurement sits below a floor: 0 above it, 1 on it.
func floorMiss(deficit, limit float64) float64 {
	if limit <= 0 {
		return 0
	}
	return 1 + deficit/limit
}

// gateGeometry checks the thickness and airspace gates of one config: no
// negative thickness, every separation at least min_gap, every internal
// separation at most max_gap (the back focal distance is exempt, because a
// position focuses by extending it).
func (c *seedContext) gateGeometry(cfgID string, surfaces []types.Surface) seedGate {
	var g seedGate
	if len(surfaces) == 0 {
		g.Reason, g.Violation = "no_geometry:"+cfgID, 10
		return g
	}
	set := func(reason string, v float64) {
		g.worse(v)
		if g.Reason == "" {
			g.Reason = reason
		}
	}
	for i := range surfaces {
		t := surfaces[i].Thickness
		if t < -1e-9 {
			set("geometry:"+cfgID, 1+(-t)/math.Max(c.minGap, 1e-3))
		}
		// A plane stop splits one air gap into two: the mechanical gap is the
		// air between the elements (the iris plane sits in it), so the two
		// sub-gaps are judged by their sum, not one at a time.
		if i < len(surfaces)-1 && t < c.minGap {
			switch {
			case surfaces[i].Role == "stop":
				// Its own thickness is the far half of the gap already judged
				// on the surface before the plane.
			case i+2 < len(surfaces) && surfaces[i+1].Role == "stop":
				if t+surfaces[i+1].Thickness < c.minGap {
					set(fmt.Sprintf("gap:%s/%d", cfgID, surfaces[i].ID),
						floorMiss(c.minGap-(t+surfaces[i+1].Thickness), math.Max(c.minGap, 1e-3)))
				}
			default:
				set(fmt.Sprintf("gap:%s/%d", cfgID, surfaces[i].ID),
					floorMiss(c.minGap-t, math.Max(c.minGap, 1e-3)))
			}
		}
		if c.maxGap > 0 && i < len(surfaces)-2 && surfaces[i].Role != "stop" {
			air := t
			if i+2 < len(surfaces) && surfaces[i+1].Role == "stop" {
				air = t + surfaces[i+1].Thickness
			}
			if air > c.maxGap {
				set(fmt.Sprintf("gapmax:%s/%d", cfgID, surfaces[i].ID),
					floorMiss(air-c.maxGap, c.maxGap))
			}
		}
	}
	return g
}

// gateParaxial checks the first-order gates of one config. A virtual entrance
// pupil fixes the EPD by construction, so the EPD limit is skipped there; a
// stop-free system reports its EPD only after the chief grid and is checked by
// the caller.
func (c *seedContext) gateParaxial(cfgID string, pr types.ParaxialResult, virtualPupil bool) seedGate {
	g := seedGate{Stage: 1}
	if math.IsNaN(pr.FocalLength) || math.IsInf(pr.FocalLength, 0) {
		g.Reason, g.Violation = "numerical:"+cfgID, 10
		return g
	}
	set := func(reason string, v float64) {
		g.worse(v)
		if g.Reason == "" {
			g.Reason = reason
		}
	}
	if t := c.eflTargets[cfgID]; t > 0 {
		if sign := c.eflSign[cfgID]; sign != 0 && pr.FocalLength*sign < 0 {
			// The magnitude is right but the branch is not: a diverging layout
			// is not a camera lens, however close its |EFL| is to the target.
			set("efl:"+cfgID, 10)
		}
		if v := ratioMiss(math.Abs(math.Abs(pr.FocalLength)-t), c.eflToleranceFor(cfgID)*t); v > 0 {
			set("efl:"+cfgID, v)
		}
	}
	if c.maxTrack > 0 && pr.TotalTrack > c.maxTrack {
		set("track:"+cfgID, floorMiss(pr.TotalTrack-c.maxTrack, c.maxTrack))
	}
	if c.backFocus > 0 {
		bfd := pr.SecondPrincipalFocus
		switch {
		case math.IsNaN(bfd) || math.IsInf(bfd, 0):
			set("bfd:"+cfgID, 10)
		case c.backFocusMin && bfd < c.backFocus:
			set("bfd:"+cfgID, floorMiss(c.backFocus-bfd, c.backFocus))
		case !c.backFocusMin:
			if v := ratioMiss(math.Abs(bfd-c.backFocus), c.backFocusTol*c.backFocus); v > 0 {
				set("bfd:"+cfgID, v)
			}
		}
	}
	if r, ok := c.bfdByConfig[cfgID]; ok {
		bfd := pr.SecondPrincipalFocus
		switch {
		case math.IsNaN(bfd) || math.IsInf(bfd, 0):
			set("focus:"+cfgID, 10)
		case bfd < r[0] || bfd > r[1]:
			// A free image plane leaves the focus to the cam's EFL solve; a
			// position that focuses inside its last element is not a layout.
			miss := r[0] - bfd
			if bfd > r[1] {
				miss = bfd - r[1]
			}
			set("focus:"+cfgID, ratioMiss(miss, math.Max(r[1]-r[0], 1)))
		}
	}
	if t := c.epdTargets[cfgID]; t > 0 && !virtualPupil && pr.EntrancePupilDiameter > 0 {
		if v := ratioMiss(math.Abs(pr.EntrancePupilDiameter-t), c.epdTol*t); v > 0 {
			set("epd:"+cfgID, v)
		}
	}
	return g
}

// gateEdge checks the glass-edge floor of one config on the surfaces it is
// given. The caller sizes auto apertures first, because the rim sagitta — and
// with it the edge — depends on the clear diameter.
func (c *seedContext) gateEdge(cfgID string, surfaces []types.Surface, stop int) seedGate {
	var g seedGate
	for _, sid := range c.edgeSurfaces {
		op := types.ConstraintOperand{
			Kind: types.ConstraintInequalityLower, Measure: types.MeasureEdgeThickness,
			Surface: sid, Lower: 0.1, Active: true,
		}
		ev := constraint.Evaluate(op, surfaces, 0, c.gc, 0, 1, stop, 0, 0)
		if ev < c.minEdge {
			v := floorMiss(c.minEdge-ev, math.Max(c.minEdge, 1e-3))
			g.worse(v)
			if g.Reason == "" {
				g.Reason = fmt.Sprintf("edge:%s/%d", cfgID, sid)
			}
		}
	}
	return g
}

// seedEdgeSurfacesOf flattens a config's surfaces for gateEdgeAtBeam.
func seedEdgeSurfacesOf(surfaces []types.Surface) []seedEdgeSurface {
	out := make([]seedEdgeSurface, len(surfaces))
	for i := range surfaces {
		out[i] = seedEdgeSurface{ID: surfaces[i].ID, Curvature: surfaces[i].Curvature, Thickness: surfaces[i].Thickness}
	}
	return out
}

// seedBeamHeights folds one config's per-field beam extents into the per-surface
// envelope, the same reduction chief.BeamEnvelope makes. nil means the tracer
// reported no heights (an older path, or a fan), and the caller falls back to
// the declared/prescribed radius.
func seedBeamHeights(results []chief.Result) []float64 {
	var out []float64
	for i := range results {
		h := results[i].BeamHeights
		if len(h) == 0 {
			continue
		}
		if out == nil {
			out = make([]float64, len(h))
		}
		if len(h) != len(out) {
			continue
		}
		for k := range h {
			if h[k] > out[k] {
				out[k] = h[k]
			}
		}
	}
	return out
}

// gateRim checks the element-to-element clearance at the shared clear-aperture
// rim, on the clear diameters the surfaces carry. A pair without a declared rim
// is skipped: the measurement would fall back to the one aperture the pair has,
// which is not the mechanical clearance the saved document will have.
//
// The rim is measured on the clear diameters, never at the beam: a wider
// diameter moves the rim outward along a curved surface and can only lower the
// clearance (measured: 1.5x the diameters took a seed from -7.3 to -22.9 mm),
// so an earlier measurement would pass seeds the written prescription cannot
// build. constraint.RimGaps is the same walk zoom reports as min_rim_gap.
func (c *seedContext) gateRim(cfgID string, surfaces []types.Surface) seedGate {
	var g seedGate
	if c.minRim <= 0 {
		return g
	}
	for _, pair := range constraint.RimGaps(surfaces, c.gc) {
		if !pair.Declared || pair.Gap >= c.minRim {
			continue
		}
		g.worse(floorMiss(c.minRim-pair.Gap, c.minRim))
		if g.Reason == "" {
			g.Reason = fmt.Sprintf("rim:%s/%d", cfgID, pair.Surface)
		}
	}
	return g
}

// gateFieldImageHeight checks that the traced chief actually reaches the
// declared image height. A grid scored at a field the shape cannot form is not
// a start: the chief solver returns the closest reachable field, and ranking
// that would silently measure a different lens.
func (c *seedContext) gateFieldImageHeight(cfgID string, field int, declared, achieved, tolMul float64) seedGate {
	g := seedGate{Stage: 2}
	if declared <= 0 || achieved < 0 {
		return g
	}
	if tolMul <= 0 {
		tolMul = 1
	}
	tol := c.eflToleranceFor(cfgID) * tolMul
	if tol <= 0 {
		tol = 0.005 * tolMul
	}
	if d := math.Abs(achieved - declared); d > tol*declared {
		g.Reason = fmt.Sprintf("height:%s/%d", cfgID, field)
		g.Violation = d / (tol * declared)
		if g.Violation < 1 {
			g.Violation = 1
		}
	}
	return g
}

// seedOutermostField returns the index of the field that defines the widest
// angle: the largest declared image height, else the largest finite-conjugate
// height, else the largest field angle. -1 means every field is on axis.
func seedOutermostField(fields []types.FieldDef) int {
	measures := []func(types.FieldDef) float64{
		func(f types.FieldDef) float64 { return math.Abs(f.ImageHeight) },
		func(f types.FieldDef) float64 { return math.Abs(f.Height) },
		func(f types.FieldDef) float64 { return math.Abs(f.Angle) },
	}
	for _, measure := range measures {
		best, index := 0.0, -1
		for i := range fields {
			if v := measure(fields[i]); v > best {
				best, index = v, i
			}
		}
		if index >= 0 {
			return index
		}
	}
	return -1
}

// gateOutermostChief rejects a sample whose outermost field cannot be formed:
// the chief ray must reach the reference surface, an image-height field must
// resolve to the declared height, and the chief must land on the declared side
// of the axis. A positive image_height that lands at a negative height is a
// reversed image, not the field the document asks for. Only the outermost
// field is judged here, so an inner field's small vignetting does not veto a
// layout the document's widest field still forms.
func (c *seedContext) gateOutermostChief(cfgID string, field int, fd types.FieldDef, image types.Vec3, reached, resolved bool) seedGate {
	g := seedGate{Stage: 2}
	if !reached {
		g.Reason, g.Violation = fmt.Sprintf("chief:%s/%d", cfgID, field), 5
		return g
	}
	if math.Abs(fd.ImageHeight) <= 1e-12 {
		return g
	}
	if !resolved {
		g.Reason, g.Violation = fmt.Sprintf("chief:%s/%d", cfgID, field), 5
		return g
	}
	dx, dy := raymath.FieldAzimuth(fd.Direction)
	sign := 1.0
	if fd.ImageHeight < 0 {
		sign = -1
	}
	dot := (image.X*dx + image.Y*dy) * sign
	if dot <= 0 {
		g.Reason = fmt.Sprintf("height_flip:%s/%d", cfgID, field)
		g.Violation = 1 + math.Abs(dot)/math.Max(math.Hypot(image.X, image.Y), 1e-12)
	}
	return g
}

// gateIntermediateImage rejects a layout whose paraxial marginal ray crosses
// the axis before the image plane. A camera lens focuses once, at the detector:
// a crossing inside the system is an intermediate image, which makes the
// prescription a relay (or an erector) rather than a camera lens.
func (c *seedContext) gateIntermediateImage(cfgID string, surfaces []types.Surface, heights []float64) seedGate {
	g := seedGate{Stage: 1}
	if len(heights) < 3 || len(heights) != len(surfaces) {
		return g
	}
	sign := 1.0
	if heights[0] < 0 {
		sign = -1
	}
	maxH := 0.0
	for i := 0; i < len(heights)-1; i++ {
		if v := math.Abs(heights[i]); v > maxH {
			maxH = v
		}
	}
	if maxH <= 0 {
		return g
	}
	// The floor keeps a marginal ray that merely grazes the axis (a field lens
	// can legitimately pinch it) from counting as an image.
	floor := 0.02 * maxH
	for i := 0; i < len(heights)-1; i++ {
		if v := heights[i] * sign; v <= floor {
			g.Reason = fmt.Sprintf("intermediate:%s/%d", cfgID, surfaces[i].ID)
			g.Violation = 1 + (floor-v)/maxH
			return g
		}
	}
	return g
}

// gateAirAtBeam checks that every air gap stays open across the beam: the axial
// gap plus the two facing surfaces' sag difference must stay above min_gap. A
// gap that closes off-axis is two elements running through each other, which a
// drawing shows immediately and a camera lens never has. air reports whether
// the space after surface i is air (index 1.0 in the paraxial layout).
func (c *seedContext) gateAirAtBeam(cfgID string, surfaces []seedEdgeSurface, heights []float64, air []bool) seedGate {
	var g seedGate
	if len(heights) != len(surfaces) {
		return g
	}
	for i := 0; i+1 < len(surfaces); i++ {
		if i < len(air) && !air[i] {
			continue
		}
		h := math.Max(heights[i], heights[i+1])
		if h <= 0 {
			continue
		}
		gap := surfaces[i].Thickness +
			constraint.Sagitta(surfaces[i+1].Curvature, h) -
			constraint.Sagitta(surfaces[i].Curvature, h)
		if gap < c.minGap {
			v := floorMiss(c.minGap-gap, math.Max(c.minGap, 1e-3))
			g.worse(v)
			if g.Reason == "" {
				g.Reason = fmt.Sprintf("air:%s/%d", cfgID, surfaces[i].ID)
			}
		}
	}
	return g
}

// seedEdgeSurface is the part of a surface the beam-footprint edge gate reads.
// It keeps a prepared sample from holding a full types.Surface per surface.
type seedEdgeSurface struct {
	ID        int
	Curvature float64
	Thickness float64
}

// gateEdgeAtBeam checks the glass-edge floor of one config at the footprint the
// traced beam actually reaches, instead of at the clear diameter the document
// declares. heights is indexed like surfaces (the device's order), and the
// height of an element is the wider of its two surfaces' beams, because the rim
// is where the two surfaces meet, outside both beams.
//
// The seed must not reject a sample for a small aperture: an aperture is sized to
// the beam afterwards, so what the element has to survive is the beam's sagitta,
// not the document's nominal diameter. A caller that has no traced heights (the
// CPU path, or a config the device cannot trace) keeps gateEdge.
func (c *seedContext) gateEdgeAtBeam(cfgID string, surfaces []seedEdgeSurface, heights []float64) seedGate {
	var g seedGate
	if len(heights) != len(surfaces) {
		return g
	}
	at := make(map[int]int, len(surfaces))
	for i := range surfaces {
		at[surfaces[i].ID] = i
	}
	for _, sid := range c.edgeSurfaces {
		front, ok := at[sid]
		if !ok || front+1 >= len(surfaces) {
			continue
		}
		back := front + 1
		h := math.Max(heights[front], heights[back])
		if h <= 0 {
			continue
		}
		// The same expression as constraint.evaluateEdgeThickness, at the beam
		// height instead of the rim or the entrance pupil.
		ev := surfaces[front].Thickness +
			constraint.Sagitta(surfaces[back].Curvature, h) -
			constraint.Sagitta(surfaces[front].Curvature, h)
		if ev < c.minEdge {
			v := floorMiss(c.minEdge-ev, math.Max(c.minEdge, 1e-3))
			g.worse(v)
			if g.Reason == "" {
				g.Reason = fmt.Sprintf("edge:%s/%d", cfgID, sid)
			}
		}
	}
	return g
}

// seedHeightTolerance is the field-height allowance, relative to the config's
// EFL tolerance, and both paths judge a field's height with it. It is half the
// chief solver's own 1 % resolution tolerance: the seed's compiled grid and the
// `chief` command solve the field slightly differently, and a seed that sits on
// the boundary would be reported unreachable by the command a later stage runs.
//
// The device applies it to the height the kernel achieved *after* aiming the
// field at the declared one, so on the device it is a consistency check; the
// question "can this prescription form the field" is answered by the aim
// correction (seedAimTolerance) and, exactly, by the CPU confirmation.
const seedHeightTolerance = 0.5
