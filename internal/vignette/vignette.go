// Package vignette iteratively settles the fitted clear diameter and
// per-field vignetting.
//
// Each pass re-traces every field's pupil grid with the current fixed
// diameters acting as clips, then fits the surfaces without a fixed diameter
// to the surviving-beam
// envelope (computed_diameter). Diameters are sized to the union envelope of
// every field's full beam, so a vignetted off-axis bundle never shrinks the
// lens. The on-axis (field 0)
// marginal-ray envelope bounds the off-axis bundles in the plane perpendicular
// to each field's own chief ray (through its entrance pupil), re-centred on
// that field's chief ray first so pupil aberration does not read as a cut;
// rays falling outside that envelope are vignetted.
package vignette

import (
	"fmt"
	"math"
	"sort"

	"github.com/onohiroki/rayweaver/internal/chief"
	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/ray"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

// Options configures one vignette run.
type Options struct {
	Fields      []types.FieldDef
	RefSurface  int
	StopSurface int
	// Pupil is the prepared entrance pupil (position and diameter). The
	// vignetting grid must sample the same bundle chief and paraxial report.
	Pupil      *types.ResolvedPupil
	NumRays    int
	GridType   types.GridType
	Wavelength float64
	// Wavelengths is the set the diameter sizing must envelope (default:
	// Wavelength only). The per-field vignetting report stays at Wavelength.
	Wavelengths []float64
	ClearanceMM float64
	Iterations  int
	// RayDefinition is the document's chief-ray definition
	// (chief.chief_ray_definition; "" = the per-system default).
	RayDefinition string
}

// FieldResult is one field's vignette report plus its marginal rays.
type FieldResult struct {
	types.VignettingField
	MarginalUpper *types.Ray
	MarginalLower *types.Ray
}

// Result is the settled system state after the vignette iteration.
type Result struct {
	Surfaces  []types.Surface
	ChiefRays []chief.Result
	Fields    []FieldResult
	// FieldSolutions holds one entry per *caller* field, in field order,
	// including the fields the solve left out: a field whose declared
	// image_height this system cannot form would be measured at the closest
	// reachable angle instead, so its vignetting and marginal rays would
	// describe a field the document does not declare. Those fields have
	// Resolved == false and appear in neither ChiefRays nor Fields; the caller
	// reports them by their position here (see chief.FieldResolutionMessage).
	FieldSolutions []chief.FieldSolution
	Iterations     int
	StopSurface    int
	// Warnings lists surfaces a fit pass could not measure (the beam never
	// reached them); their previous computed_diameter is kept.
	Warnings []string
}

// clipEvent is one lost grid ray: why it was lost and, for an aperture clip,
// which surface stopped it and by how much.
type clipEvent struct {
	cause        string
	surfaceID    int
	apertureKind string
	diameter     float64
	margin       float64
	hasMargin    bool
}

// tracedRay is a surviving grid ray with its full per-surface positions.
type tracedRay struct {
	ids        []int
	pos        []types.Vec3
	imgX, imgY float64
	origin     types.Vec3
	dir        types.Vec3
}

// Run performs the iterative vignetting / diameter-fitting loop and returns
// the settled system. The returned surfaces include the final computed_diameter
// reports.
func Run(surfaces []types.Surface, opts Options, gc *glass.Catalog) *Result {
	work := append([]types.Surface{}, surfaces...)
	surface.Precompute(work)

	if opts.Wavelength == 0 {
		opts.Wavelength = types.DefaultWavelength
	}
	if len(opts.Wavelengths) == 0 {
		opts.Wavelengths = []float64{opts.Wavelength}
	}
	if opts.Iterations <= 0 {
		opts.Iterations = 3
	}
	pol := types.NewCircularJones(true)

	last := chief.DetermineChiefRaysGridMode(
		types.System{Surfaces: work, StopSurface: opts.StopSurface, Pupil: opts.Pupil},
		opts.Fields, opts.RefSurface, opts.NumRays, gc, pol, opts.Wavelength,
		true, opts.GridType, nil, nil, nil, nil, 0, 0, opts.RayDefinition,
	)

	// A field whose declared image_height this system cannot form is not the
	// field the document asks for: sizing diameters for, and reporting the
	// vignetting of, the closest reachable one would describe a different
	// field. The first pass decides that, so the solve drops those fields here
	// and keeps their resolution (by position) in FieldSolutions for the caller
	// to report.
	solutions := chief.FieldSolutions(last)
	keptFields := make([]types.FieldDef, 0, len(opts.Fields))
	for i := range last {
		if !last[i].FieldSolution.Resolved {
			continue
		}
		if i < len(opts.Fields) {
			keptFields = append(keptFields, opts.Fields[i])
		}
	}
	opts.Fields = keptFields

	var warnings []string
	warned := make(map[int]bool)
	used := 1
	for it := 1; it < opts.Iterations; it++ {
		used = it + 1
		results := chief.DetermineChiefRaysGridMode(
			types.System{Surfaces: work, StopSurface: opts.StopSurface, Pupil: opts.Pupil},
			opts.Fields, opts.RefSurface, opts.NumRays, gc, pol, opts.Wavelength,
			true, opts.GridType, nil, nil, nil, nil, 0, 0, opts.RayDefinition,
		)
		last = results

		// The sizing measurement opens every fit surface (and its cap), so the
		// beam is not clipped by the diameter it is about to size. Fixed
		// apertures and the stop stay closed.
		_, extents := analyze(work, results, opts, opts.Wavelengths, gc, pol, true)
		changed := false
		for i := range work {
			if work[i].ID == opts.StopSurface {
				continue
			}
			e := extents[work[i].ID]
			if e <= 0 {
				if work[i].ComputedDiameter > 0 && !warned[work[i].ID] {
					warned[work[i].ID] = true
					warnings = append(warnings, fmt.Sprintf(
						"surface %d: the beam did not reach it, keeping computed_diameter %g",
						work[i].ID, work[i].ComputedDiameter))
				}
				continue
			}
			d := 2*e + 2*opts.ClearanceMM
			if work[i].Diameter > 0 {
				// Fixed hardware: the measured beam is already clipped by it;
				// the computed value is a report capped at the fixed diameter.
				if d > work[i].Diameter {
					d = work[i].Diameter
				}
			} else if work[i].MaxDiameter > 0 && d > work[i].MaxDiameter {
				d = work[i].MaxDiameter
			}
			if math.Abs(d-work[i].ComputedDiameter) > 1e-6 {
				changed = true
			}
			work[i].ComputedDiameter = d
		}
		if !changed {
			break
		}
	}

	// Final report: re-trace with the settled diameters under the report policy
	// (a computed aperture clips; a binding max_diameter is visible).
	last = chief.DetermineChiefRaysGridMode(
		types.System{Surfaces: work, StopSurface: opts.StopSurface, Pupil: opts.Pupil},
		opts.Fields, opts.RefSurface, opts.NumRays, gc, pol, opts.Wavelength,
		true, opts.GridType, nil, nil, nil, nil, 0, 0, opts.RayDefinition,
	)
	fields, _ := analyze(work, last, opts, opts.Wavelengths, gc, pol, false)

	return &Result{
		Surfaces:       work,
		ChiefRays:      last,
		Fields:         fields,
		FieldSolutions: solutions,
		Iterations:     used,
		StopSurface:    opts.StopSurface,
		Warnings:       warnings,
	}
}

// analyze computes each field's report (vignetting, pupil-plane envelope,
// marginal rays) and the per-surface max radial extent of the full beam used
// for diameter sizing.
//
// The report re-traces every grid point (including ones the chief grid
// clipped) with the computed aperture opened on fit surfaces, so the
// surfaces being fitted never clip their own measurement; vignetting is driven
// only by the fixed diameters and the crossing-Z bound. The sizing envelope is
// chief.BeamEnvelope, which keeps the reached prefix of a ray that fails later
// and measures the surface-local radius (see the comment in analyze).
func analyze(work []types.Surface, results []chief.Result, opts Options, wavelengths []float64, gc *glass.Catalog, pol types.JonesVector, openFit bool) ([]FieldResult, map[int]float64) {
	path := dls.BuildPath(work)
	engine := ray.NewEngine(gc, nil)

	traceAt := func(wavelength float64) ([][]tracedRay, [][]clipEvent) {
		all := make([][]tracedRay, len(results))
		events := make([][]clipEvent, len(results))
		for fi, r := range results {
			for _, gp := range r.GridPoints {
				tr := engine.TraceRay(types.Ray{
					Wavelength:                wavelength,
					Initial:                   types.RayState{Origin: gp.Origin, Direction: gp.Direction},
					Path:                      path,
					Jones:                     pol,
					SkipComputedApertureCheck: openFit,
					IgnoreOpenApertureCaps:    openFit,
					IncludeErrorSurfaces:      true,
				}, work, false)
				if tr.Error != "" || len(tr.Surfaces) == 0 {
					ev := clipEvent{cause: types.ClipCauseOther}
					if len(tr.Surfaces) > 0 {
						last := tr.Surfaces[len(tr.Surfaces)-1]
						ev.surfaceID = last.SurfaceID
						switch tr.ErrorCode {
						case string(ray.ErrApertureStop):
							ev.cause = types.ClipCauseAperture
							ev.apertureKind = apertureKindFor(work, last.SurfaceID, opts.StopSurface)
							ev.diameter = last.EffectiveDiameter
							ev.margin = last.ApertureMargin
							ev.hasMargin = last.EffectiveDiameter > 0
						case string(ray.ErrMissedSurface):
							ev.cause = types.ClipCauseMiss
						case string(ray.ErrTIR):
							ev.cause = types.ClipCauseTIR
						}
					}
					events[fi] = append(events[fi], ev)
					continue
				}
				ids := make([]int, len(tr.Surfaces))
				positions := make([]types.Vec3, len(tr.Surfaces))
				for j, sr := range tr.Surfaces {
					ids[j] = sr.SurfaceID
					positions[j] = sr.Position
				}
				last := tr.Surfaces[len(tr.Surfaces)-1]
				all[fi] = append(all[fi], tracedRay{
					ids:    ids,
					pos:    positions,
					imgX:   last.Position.X,
					imgY:   last.Position.Y,
					origin: gp.Origin,
					dir:    gp.Direction,
				})
			}
		}
		return all, events
	}
	all, events := traceAt(opts.Wavelength)

	// Envelope (for fitting): the full beam of every field, measured with the
	// computed aperture and cap opened on fit surfaces, and with the surfaces
	// the ray did reach still counted after it fails further on, in the
	// surface-local frame the tracer clips on. chief.BeamEnvelope is that
	// measurement — the same one `chief --clear-aperture` uses — so the two
	// fit passes settle the same diameters. The local copy this replaced took
	// max(|X|,|Y|) in the global frame (up to √2 low on an off-axis footprint)
	// and dropped a ray at its first failure, so one undersized aperture
	// downstream starved the envelope of every surface before it and the wide
	// field never drove the sizes it needed.
	extents := make(map[int]float64)
	addEnvelope := func(wl float64) {
		for id, e := range chief.BeamEnvelope(results, engine, work, path, wl, pol) {
			if e > extents[id] {
				extents[id] = e
			}
		}
	}
	addEnvelope(opts.Wavelength)
	for _, wl := range wavelengths {
		if math.Abs(wl-opts.Wavelength) <= 1e-15 {
			continue
		}
		addEnvelope(wl)
	}

	// Vignetting comparison frames: an off-axis field's rays must fall within
	// field 0's marginal-ray envelope, measured in the plane perpendicular to
	// the field's own chief ray (through the entrance pupil), rather than in a
	// plane perpendicular to the optical axis. The on-axis beam casts a
	// circular aperture; the off-axis bundle must fit within it as seen along
	// its chief ray.
	frames := make([]planeFrame, len(results))
	for fi := range results {
		frames[fi] = chiefPlaneFrame(engine, work, path, results[fi], pol, opts.Wavelength)
	}

	// Diameter (extent) measurement uses the FULL beam of every field, before
	// the bounding cut, so a narrowed off-axis bundle never shrinks the lens: an
	// fit surface is sized to cover the union envelope of all fields'
	// marginal rays (see the extents block above). Only then are the per-field
	// marginal rays re-derived against those diameters (via the bounding cut
	// below).

	// Crossing-plane bounding: an off-axis field's rays must fall within field
	// 0's marginal-ray envelope in the field's chief-ray frame, otherwise they
	// are vignetted (narrowed beam). The comparison is relative to each
	// field's own chief ray: the envelope is re-centered on the off-axis chief
	// ray so pupil aberration (a beam shift, not a beam cut) is not mistaken
	// for vignetting.
	if len(results) >= 2 {
		chiefH := make([]float64, len(results))
		chiefHOK := make([]bool, len(results))
		for fi := range results {
			pos := traceChiefPositions(engine, work, path, results[fi], pol, opts.Wavelength)
			if len(pos) > 0 {
				if h, ok := rayHeightAtPlane(pos, frames[fi]); ok {
					chiefH[fi], chiefHOK[fi] = h, true
				}
			}
		}
		for fi := 1; fi < len(results); fi++ {
			lo, hi, ok := envelopeAtPlane(all[0], frames[fi])
			if !ok {
				continue
			}
			if chiefHOK[0] && chiefHOK[fi] {
				shift := chiefH[fi] - chiefH[0]
				lo += shift
				hi += shift
			}
			keep := all[fi][:0]
			for _, t := range all[fi] {
				h, ok := rayHeightAtPlane(t.pos, frames[fi])
				if !ok || (h >= lo-1e-9 && h <= hi+1e-9) {
					keep = append(keep, t)
					continue
				}
				events[fi] = append(events[fi], clipEvent{cause: types.ClipCauseFrame})
			}
			all[fi] = keep
		}
	}

	fields := make([]FieldResult, len(results))
	for fi := range results {
		traces := all[fi]
		total := len(results[fi].GridPoints)
		kept := len(traces)

		fr := FieldResult{
			VignettingField: types.VignettingField{
				FieldIndex:    fi,
				AngleDeg:      results[fi].FieldAngle,
				Vignetting:    vignettingRatio(kept, total),
				GridTotal:     total,
				GridSurviving: kept,
				Clipping:      aggregateClipping(events[fi], total-kept),
			},
		}
		// Also report the full prescribed-pupil survival (hex, no ellipse): the
		// number `zoom` / `chief` and the optimizer's vignetting_factor
		// constraint use, so a vignette report can be compared with them
		// directly. The Vignetting column above is this command's stricter
		// fixed-aperture / crossing-frame fraction.
		if r := results[fi]; r.EntrancePupil != nil {
			fr.PrescribedVignetting = dls.PrescribedSurvival(gc, work, opts.StopSurface,
				r.EntrancePupil.Center.Z, r.FieldAngle, []float64{0, 1},
				opts.Wavelength, opts.NumRays, 0, 0, 0)
		}
		if results[fi].EntrancePupil != nil {
			fr.EntrancePupilZ = results[fi].EntrancePupil.Center.Z
		}
		if results[fi].ExitPupil != nil {
			fr.ExitPupilZ = results[fi].ExitPupil.Center.Z
		}

		if lo, hi, ok := envelopeAtPlane(all[0], frames[fi]); ok {
			fr.BoundLower = lo
			fr.BoundUpper = hi
		}

		if up, lo := extremeRays(fi, traces); up != nil || lo != nil {
			if up != nil {
				fr.MarginalUpper = rayFromTrace(fi, *up, "Yplus", opts.Wavelength, path, pol)
				if h, ok := rayHeightAtPlane(up.pos, frames[fi]); ok {
					fr.MarginalYUpper = h
				}
			}
			if lo != nil {
				fr.MarginalLower = rayFromTrace(fi, *lo, "Yminus", opts.Wavelength, path, pol)
				if h, ok := rayHeightAtPlane(lo.pos, frames[fi]); ok {
					fr.MarginalYLower = h
				}
			}
		}
		fields[fi] = fr
	}

	return fields, extents
}

func vignettingRatio(kept, total int) float64 {
	if total <= 0 {
		return 0
	}
	return float64(kept) / float64(total)
}

// apertureKindFor names which surface field enforced the clip under the report
// policy (fixed diameter, else computed diameter, else max cap). The stop is
// labelled as such even though it is a fixed diameter.
func apertureKindFor(surfaces []types.Surface, id, stop int) string {
	if id == stop {
		return types.ApertureKindStop
	}
	for i := range surfaces {
		s := &surfaces[i]
		if s.ID != id {
			continue
		}
		if s.Diameter > 0 {
			return types.ApertureKindFixed
		}
		if s.ComputedDiameter > 0 {
			return types.ApertureKindComputed
		}
		if s.MaxDiameter > 0 {
			return types.ApertureKindMax
		}
		break
	}
	return ""
}

// aggregateClipping folds the per-ray loss events into the report's
// clipping[] list, sorted by count descending. want is the field's total lost
// ray count (GridTotal - GridSurviving); if the events do not account for all
// of it, the remainder is recorded as an "other" cause so the breakdown always
// sums to the reported loss.
func aggregateClipping(events []clipEvent, want int) []types.ClipCause {
	type key struct {
		cause     string
		surfaceID int
		kind      string
		diameter  float64
	}
	type bucket struct {
		count    int
		hasWorst bool
		worst    float64
	}
	buckets := make(map[key]*bucket)
	for _, e := range events {
		k := key{cause: e.cause, surfaceID: e.surfaceID, kind: e.apertureKind, diameter: e.diameter}
		b := buckets[k]
		if b == nil {
			b = &bucket{}
			buckets[k] = b
		}
		b.count++
		if e.hasMargin && (!b.hasWorst || e.margin < b.worst) {
			b.hasWorst = true
			b.worst = e.margin
		}
	}
	total := 0
	out := make([]types.ClipCause, 0, len(buckets)+1)
	for k, b := range buckets {
		c := types.ClipCause{
			Cause:        k.cause,
			SurfaceID:    k.surfaceID,
			ApertureKind: k.kind,
			Count:        b.count,
		}
		if k.cause == types.ClipCauseAperture {
			c.EffectiveDiameter = k.diameter
			if b.hasWorst {
				v := b.worst
				c.WorstMargin = &v
			}
		}
		total += b.count
		out = append(out, c)
	}
	if total < want {
		out = append(out, types.ClipCause{Cause: types.ClipCauseOther, Count: want - total})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		if out[i].Cause != out[j].Cause {
			return out[i].Cause < out[j].Cause
		}
		if out[i].SurfaceID != out[j].SurfaceID {
			return out[i].SurfaceID < out[j].SurfaceID
		}
		if out[i].ApertureKind != out[j].ApertureKind {
			return out[i].ApertureKind < out[j].ApertureKind
		}
		return out[i].EffectiveDiameter < out[j].EffectiveDiameter
	})
	if len(out) == 0 {
		return nil
	}
	return out
}

// extremeRays returns the surviving traces with the maximum and minimum image Y
// (upper / lower marginal rays).
func extremeRays(_ int, traces []tracedRay) (up, lo *tracedRay) {
	for i := range traces {
		if up == nil || traces[i].imgY > up.imgY {
			t := traces[i]
			up = &t
		}
		if lo == nil || traces[i].imgY < lo.imgY {
			t := traces[i]
			lo = &t
		}
	}
	return up, lo
}

// traceChiefPositions traces the field's chief ray and returns its per-surface
// positions (used to locate the chief ray in the comparison frame).
func traceChiefPositions(engine *ray.Engine, surfaces []types.Surface, path []int, r chief.Result, pol types.JonesVector, wavelength float64) []types.Vec3 {
	dir := r.ChiefRay.Initial.Direction
	if dir.LengthSq() <= 0 {
		return nil
	}
	tr := engine.TraceRay(types.Ray{
		Wavelength: wavelength,
		Initial:    types.RayState{Origin: r.ChiefRay.Initial.Origin, Direction: dir.Normalize()},
		Path:       path,
		Jones:      pol,
		Lenient:    true,
	}, surfaces, false)
	if tr.Error != "" || len(tr.Surfaces) == 0 {
		return nil
	}
	pos := make([]types.Vec3, len(tr.Surfaces))
	for i, sr := range tr.Surfaces {
		pos[i] = sr.Position
	}
	return pos
}

func rayFromTrace(fi int, t tracedRay, tag string, wavelength float64, path []int, pol types.JonesVector) *types.Ray {
	r := types.Ray{
		ID:         fmt.Sprintf("marginal_f%d_%s", fi, tag),
		Wavelength: wavelength,
		Initial:    types.RayState{Origin: t.origin, Direction: t.dir},
		Path:       path,
		Jones:      pol,
		Lenient:    true,
	}
	return &r
}

// planeFrame is a comparison plane for one field: the plane through the
// field's entrance pupil, perpendicular to its chief ray. The meridional axis
// m is the unit direction in the meridional (Y-Z) plane perpendicular to the
// chief ray, so heights are measured along the true off-axis bundle direction
// rather than along the optical axis.
type planeFrame struct {
	center types.Vec3
	axis   types.Vec3 // unit chief-ray direction (plane normal)
	m      types.Vec3 // unit meridional axis (in-plane height direction)
}

// chiefPlaneFrame builds the chief-ray-perpendicular comparison plane for one
// field. The chief ray is traced so the plane normal reflects the in-lens beam
// direction at the entrance pupil. Falls back to the optical axis when no
// entrance pupil or chief direction is available.
func chiefPlaneFrame(engine *ray.Engine, surfaces []types.Surface, path []int, r chief.Result, pol types.JonesVector, wavelength float64) planeFrame {
	axis := types.Vec3{X: 0, Y: 0, Z: 1}
	if r.EntrancePupil != nil && r.ChiefRay.Initial.Direction.LengthSq() > 0 {
		dir := r.ChiefRay.Initial.Direction.Normalize()
		// Trace the chief ray so the plane normal matches the beam direction at
		// the entrance pupil (in-lens), not the object-space direction.
		tr := engine.TraceRay(types.Ray{
			Wavelength: wavelength,
			Initial:    types.RayState{Origin: r.ChiefRay.Initial.Origin, Direction: dir},
			Path:       path,
			Jones:      pol,
			Lenient:    true,
		}, surfaces, false)
		if tr.Error == "" {
			z := r.EntrancePupil.Center.Z
			if d, ok := rayDirAtZ(tr.Surfaces, z); ok && d.LengthSq() > 1e-18 {
				axis = d.Normalize()
			}
		}
	}
	m := meridionalAxis(axis)
	center := types.Vec3{X: 0, Y: 0, Z: 0}
	if r.EntrancePupil != nil {
		center = r.EntrancePupil.Center
	}
	return planeFrame{center: center, axis: axis, m: m}
}

// meridionalAxis returns the unit direction in the Y-Z (meridional) plane
// perpendicular to the given chief-ray direction, pointing toward +Y.
func meridionalAxis(axis types.Vec3) types.Vec3 {
	// Project +Y onto the plane perpendicular to the axis.
	y := types.Vec3{X: 0, Y: 1, Z: 0}
	along := axis.Scale(y.Dot(axis))
	m := y.Subtract(along)
	if m.LengthSq() < 1e-18 {
		return y
	}
	return m.Normalize()
}

// envelopeAtPlane returns the min/max meridional height of the given rays at
// the comparison plane. ok is false when no ray spans that plane.
func envelopeAtPlane(rays []tracedRay, f planeFrame) (lo, hi float64, ok bool) {
	lo, hi = math.Inf(1), math.Inf(-1)
	hit := false
	for _, t := range rays {
		h, hok := rayHeightAtPlane(t.pos, f)
		if !hok {
			continue
		}
		hit = true
		if h < lo {
			lo = h
		}
		if h > hi {
			hi = h
		}
	}
	if !hit {
		return 0, 0, false
	}
	return lo, hi, true
}

// rayHeightAtPlane interpolates the ray's meridional height at the field's
// comparison plane (through center, normal axis) along its piecewise-linear
// path. The height is the signed projection of (pos - center) onto the
// meridional axis m.
func rayHeightAtPlane(pos []types.Vec3, f planeFrame) (float64, bool) {
	dist := func(p types.Vec3) float64 {
		return (p.X-f.center.X)*f.axis.X + (p.Y-f.center.Y)*f.axis.Y + (p.Z-f.center.Z)*f.axis.Z
	}
	height := func(p types.Vec3) float64 {
		return (p.X-f.center.X)*f.m.X + (p.Y-f.center.Y)*f.m.Y + (p.Z-f.center.Z)*f.m.Z
	}
	for k := 0; k+1 < len(pos); k++ {
		a, b := pos[k], pos[k+1]
		da, db := dist(a), dist(b)
		if (da <= 0 && db >= 0) || (db <= 0 && da >= 0) {
			dz := db - da
			if math.Abs(dz) < 1e-18 {
				if math.Abs(da) < 1e-9 {
					return height(a), true
				}
				continue
			}
			t := -da / dz
			return height(a) + t*(height(b)-height(a)), true
		}
	}
	return 0, false
}

// rayDirAtZ returns the interpolated ray direction at the plane Z along its
// piecewise-linear trace.
func rayDirAtZ(pts []types.SurfaceResult, z float64) (types.Vec3, bool) {
	for k := 0; k+1 < len(pts); k++ {
		a, b := pts[k], pts[k+1]
		if (a.Position.Z <= z && z <= b.Position.Z) || (b.Position.Z <= z && z <= a.Position.Z) {
			dz := b.Position.Z - a.Position.Z
			if math.Abs(dz) < 1e-18 {
				if math.Abs(a.Position.Z-z) < 1e-9 {
					return a.Direction, true
				}
				continue
			}
			t := (z - a.Position.Z) / dz
			return a.Direction.Add(b.Direction.Subtract(a.Direction).Scale(t)), true
		}
	}
	return types.Vec3{}, false
}
