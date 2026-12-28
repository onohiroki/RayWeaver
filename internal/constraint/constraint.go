package constraint

import (
	"math"

	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/paraxial"
	"github.com/onohiroki/rayweaver/internal/ray"
	"github.com/onohiroki/rayweaver/internal/raymath"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

// Evaluate evaluates one constraint operand against the current system.
// epd is the prescribed entrance-pupil diameter the caller already resolved
// (the prepared entrance-pupil diameter, or 0 to fall back to the paraxial
// entrance pupil). It only feeds the edge_thickness measure, which needs to
// know where the beam actually reaches the element.
func Evaluate(op types.ConstraintOperand, surfaces []types.Surface, fieldAngle float64, gc *glass.Catalog, numRays int, apertureMargin float64, stopSurface int, pupilZ float64, epd float64) float64 {
	return EvaluateWithOptions(op, surfaces, fieldAngle, gc, numRays, apertureMargin, stopSurface, pupilZ, epd, types.TraceOptions{})
}

// EvaluateWithOptions is Evaluate with non-physical optimisation trace
// relaxations. The reported/gate measurements keep calling Evaluate (physical).
func EvaluateWithOptions(op types.ConstraintOperand, surfaces []types.Surface, fieldAngle float64, gc *glass.Catalog, numRays int, apertureMargin float64, stopSurface int, pupilZ float64, epd float64, opts types.TraceOptions) float64 {
	if !op.Active {
		return 0
	}

	switch op.Measure {
	case types.MeasureImageHeight:
		return evaluateImageHeight(surfaces, fieldAngle, op.Wavelength, gc, opts)
	case types.MeasureIncidentAngle:
		return evaluateIncidentAngle(surfaces, fieldAngle, op.Wavelength, op.Surface, gc, opts)
	case types.MeasureChiefImageHeight, types.MeasureChiefRayMargin, types.MeasureChiefRayProgress:
		return EvaluateChiefWithOptions(op, surfaces, fieldAngle, gc, stopSurface, ChiefRayOptions{TraceOptions: opts})
	case types.MeasureThickness:
		return evaluateThickness(surfaces, op.Surface)
	case types.MeasureEFL:
		return evaluateEFL(surfaces, op.Wavelength, gc)
	case types.MeasureBackFocalLength:
		return evaluateBackFocalLength(surfaces, op.Wavelength, gc)
	case types.MeasureFocalLength:
		return math.Abs(evaluateEFL(surfaces, op.Wavelength, gc))
	case types.MeasureSystemLength:
		return evaluateSystemLength(surfaces)
	case types.MeasureSurfaceRange:
		return evaluateSurfaceRange(surfaces, op.Surface, op.BackSurface)
	case types.MeasureEntrancePupilDiameter:
		// A physical stop is authoritative: the constraint must see the EPD the
		// current geometry delivers, not the grid's frozen copy (otherwise it
		// cannot drive the stop's clear diameter). A pupil with no stop reads
		// the prepared diameter.
		if stopSurface > 0 {
			return evaluateEntrancePupilDiameter(surfaces, gc, stopSurface)
		}
		if epd > 0 {
			return epd
		}
		return evaluateEntrancePupilDiameter(surfaces, gc, stopSurface)
	case types.MeasureDiameter:
		return evaluateDiameter(surfaces, op.Surface)
	case types.MeasureEdgeThickness:
		backID := op.BackSurface
		if backID == 0 {
			// Auto-derive the back surface: the next surface in system
			// (slice) order, which is what front.Thickness is measured to.
			backID = nextSurfaceID(surfaces, op.Surface)
		}
		return evaluateEdgeThickness(surfaces, op.Surface, backID, gc, stopSurface, epd)
	case types.MeasureFNumber:
		return evaluateFNumber(surfaces, op.Wavelength, gc, stopSurface, epd)
	case types.MeasureBeamClearance:
		return evaluateBeamClearance(surfaces, stopSurface, pupilZ, fieldAngle, op.Wavelength, gc, op.Surface, numRays, apertureMargin, epd, opts)
	case types.MeasureVignettingFactor:
		return evaluateVignettingFactor(surfaces, stopSurface, pupilZ, fieldAngle, op.Wavelength, gc, numRays, apertureMargin, epd, opts)
	case types.MeasureRimGap:
		if op.BackSurface != 0 {
			return evaluateRimGap(surfaces, op.Surface, op.BackSurface)
		}
		backID, acrossStop := nextMechanicalSurface(surfaces, op.Surface)
		return evaluateRimGap(surfaces, op.Surface, backID) + acrossStop
	case types.MeasureBeamDiameter:
		return evaluateBeamDiameter(surfaces, stopSurface, pupilZ, fieldAngle, op.Wavelength, gc, op.Surface, numRays, apertureMargin, epd, opts)
	default:
		return 0
	}
}

// Scale returns the natural magnitude of a constraint's measure, used by the
// escape feasibility rule as the denominator of a scale-free (relative)
// violation test. Equality and fuzzy constraints scale with their target;
// inequality/band constraints scale with their bound. A scale-less constraint
// returns 1 so the test reduces to an absolute one.
func Scale(op types.ConstraintOperand) float64 {
	switch op.Kind {
	case types.ConstraintEquality, types.ConstraintFuzzy:
		if op.Target != 0 {
			return math.Abs(op.Target)
		}
	case types.ConstraintInequalityUpper:
		if op.Upper != 0 {
			return math.Abs(op.Upper)
		}
	case types.ConstraintInequalityLower:
		if op.Lower != 0 {
			return math.Abs(op.Lower)
		}
	case types.ConstraintBand:
		m := math.Max(math.Abs(op.Lower), math.Abs(op.Upper))
		if m > 0 {
			return m
		}
	}
	m := math.Max(math.Abs(op.Target), math.Max(math.Abs(op.Lower), math.Abs(op.Upper)))
	if m > 0 {
		return m
	}
	return 1
}

func ComputeError(kind types.ConstraintKind, value float64, op types.ConstraintOperand) float64 {
	switch kind {
	case types.ConstraintEquality:
		return value - op.Target

	case types.ConstraintInequalityUpper:
		if value > op.Upper {
			return value - op.Upper
		}
		return 0

	case types.ConstraintInequalityLower:
		if value < op.Lower {
			return op.Lower - value
		}
		return 0

	case types.ConstraintBand:
		if value < op.Lower {
			return op.Lower - value
		}
		if value > op.Upper {
			return value - op.Upper
		}
		return 0

	case types.ConstraintFuzzy:
		d := math.Abs(value - op.Target)
		if d <= op.BandWidth {
			return 0
		}
		return (d - op.BandWidth) / op.Softness

	default:
		return 0
	}
}

func traceChiefRay(surfaces []types.Surface, fieldAngle, wavelength float64, gc *glass.Catalog, opts types.TraceOptions) types.RayResult {
	engine := ray.NewEngine(gc, nil)

	thetaRad := raymath.DegToRad(fieldAngle)
	sinT := math.Sin(thetaRad)
	cosT := math.Cos(thetaRad)

	dx, dy := 0.0, 1.0
	rayDir := types.Vec3{X: sinT * dx, Y: sinT * dy, Z: cosT}.Normalize()

	zStart := -100.0
	origin := types.Vec3{X: 0, Y: 0, Z: zStart}

	path := dls.BuildPath(surfaces)

	r := types.Ray{
		Wavelength:            wavelength,
		Initial:               types.RayState{Origin: origin, Direction: rayDir},
		Path:                  path,
		Jones:                 types.NewCircularJones(true),
		AllowSurfaceCrossing:  opts.AllowSurfaceCrossing,
		ExemptApertureSurface: opts.ExemptApertureSurface,
	}

	return engine.TraceRay(r, surfaces, false)
}

func evaluateImageHeight(surfaces []types.Surface, fieldAngle, wavelength float64, gc *glass.Catalog, opts types.TraceOptions) float64 {
	if wavelength == 0 {
		wavelength = types.DefaultWavelength
	}
	result := traceChiefRay(surfaces, fieldAngle, wavelength, gc, opts)
	if result.Error != "" || len(result.Surfaces) == 0 {
		return 0
	}
	last := result.Surfaces[len(result.Surfaces)-1]
	return last.Position.Y
}

func evaluateIncidentAngle(surfaces []types.Surface, fieldAngle, wavelength float64, targetSurface int, gc *glass.Catalog, opts types.TraceOptions) float64 {
	if targetSurface == 0 {
		return 0
	}
	if wavelength == 0 {
		wavelength = types.DefaultWavelength
	}
	result := traceChiefRay(surfaces, fieldAngle, wavelength, gc, opts)
	if result.Error != "" || len(result.Surfaces) == 0 {
		return 0
	}

	targetIdx := -1
	prevIdx := -1
	for i, sr := range result.Surfaces {
		if sr.SurfaceID == targetSurface {
			targetIdx = i
			prevIdx = i - 1
			break
		}
	}
	if targetIdx < 0 || prevIdx < 0 {
		return 0
	}

	approachingDir := result.Surfaces[prevIdx].Direction

	surf := findSurfaceByID(surfaces, targetSurface)
	if surf == nil {
		return 0
	}

	hitGlobal := result.Surfaces[targetIdx].Position
	hitLocal := surf.GlobalToLocal.MultiplyPoint(hitGlobal)
	localDir := surf.GlobalToLocal.MultiplyVector(approachingDir).Normalize()

	normal := computeNormal(surf, hitLocal)

	cosTheta := -localDir.Dot(normal)
	if cosTheta < 0 {
		cosTheta = -cosTheta
	}

	return math.Acos(cosTheta) * 180.0 / math.Pi
}

func evaluateThickness(surfaces []types.Surface, targetSurface int) float64 {
	for _, s := range surfaces {
		if s.ID == targetSurface {
			return s.Thickness
		}
	}
	return 0
}

func evaluateEFL(surfaces []types.Surface, wavelength float64, gc *glass.Catalog) float64 {
	if wavelength <= 0 {
		wavelength = types.DefaultWavelength
	}
	sys := types.System{Surfaces: surfaces}
	res := paraxial.Compute(sys, wavelength, gc, 0, nil)
	return res.FocalLength
}

// evaluateBackFocalLength returns the paraxial back focal distance: the last
// surface vertex to the paraxial focus. It is the quantity a mirrorless camera
// flange distance constrains, and it is independent of where the image plane
// happens to be.
func evaluateBackFocalLength(surfaces []types.Surface, wavelength float64, gc *glass.Catalog) float64 {
	if wavelength <= 0 {
		wavelength = types.DefaultWavelength
	}
	res := paraxial.Compute(types.System{Surfaces: surfaces}, wavelength, gc, 0, nil)
	return res.SecondPrincipalFocus
}

func evaluateDiameter(surfaces []types.Surface, id int) float64 {
	for _, s := range surfaces {
		if s.ID == id {
			return s.Diameter
		}
	}
	return 0
}

// evaluateBeamClearance measures the beam envelope of the field's prescribed
// pupil: the stop's paraxial entrance pupil (or the prescribed EPD when the
// document declares an aperture), so the constraint sees the same beam
// `chief --clear-aperture` reports. Passing no stop fell back to the
// stop-free beam-aware cap, i.e. a different pupil from every other grid.
func evaluateBeamClearance(surfaces []types.Surface, stopSurface int, pupilZ float64, fieldAngle, wavelength float64, gc *glass.Catalog, surfaceID int, numRays int, apertureMargin, epd float64, opts types.TraceOptions) float64 {
	if wavelength == 0 {
		wavelength = types.DefaultWavelength
	}
	perSurfMax := dls.TraceFieldGridExtentsVignettedOptions(gc, surfaces, stopSurface, pupilZ, fieldAngle, []float64{0, 1}, wavelength, apertureMargin, numRays, 0, 1, epd, nil, opts)
	return beamClearanceFromExtents(perSurfMax, surfaces, surfaceID)
}

// beamClearanceFromExtents applies the "absence is not safety" rule on top of
// dls.BeamClearance: a surface no traced ray reached has no extent, and that
// must read as a violated clearance, not as the largest one. The previous code
// returned diameter/2 - 0 == diameter/2 (a Go map zero value), i.e. reported
// the one surface the beam never reached as the safest one, letting a dead
// design satisfy its clearance constraints.
func beamClearanceFromExtents(extents map[int]float64, surfaces []types.Surface, surfaceID int) float64 {
	clearance, reached := dls.BeamClearance(extents, surfaces, surfaceID)
	if !reached {
		return dls.UnreachedClearance
	}
	return clearance
}

func evaluateBeamDiameter(surfaces []types.Surface, stopSurface int, pupilZ float64, fieldAngle, wavelength float64, gc *glass.Catalog, surfaceID int, numRays int, apertureMargin, epd float64, opts types.TraceOptions) float64 {
	if wavelength == 0 {
		wavelength = types.DefaultWavelength
	}
	perSurfMax := dls.TraceFieldGridExtentsVignettedOptions(gc, surfaces, stopSurface, pupilZ, fieldAngle, []float64{0, 1}, wavelength, apertureMargin, numRays, 0, 1, epd, nil, opts)
	if perSurfMax == nil {
		return 0
	}
	for _, s := range surfaces {
		if s.ID == surfaceID {
			return 2 * perSurfMax[surfaceID]
		}
	}
	return 0
}

func evaluateVignettingFactor(surfaces []types.Surface, stopSurface int, pupilZ float64, fieldAngle, wavelength float64, gc *glass.Catalog, numRays int, apertureMargin, epd float64, opts types.TraceOptions) float64 {
	if wavelength == 0 {
		wavelength = types.DefaultWavelength
	}
	// No vignetting ellipse: a constraint operand has no access to the field's
	// declared fields[].vignetting, so this measures the physical vignetting
	// (aperture / edge-thickness clipping) of the full prescribed pupil.
	//
	// The grid and the radius are dls.PrescribedSurvival's: the hex lattice
	// chief / zoom report, at margin 1.0. A polar grid under-samples the pupil
	// rim, and an optimizer grid_margin > 1.0 inflated the denominator so
	// the constraint read lower than the delivered design (the wide field of
	// the zoom study read 0.34 on a polar/full-pupil grid where the prescribed
	// hex survival was 0.18).
	_ = apertureMargin
	return dls.PrescribedSurvivalOptions(gc, surfaces, stopSurface, pupilZ, fieldAngle, []float64{0, 1}, wavelength, numRays, 0, 1, epd, opts)
}

// Sagitta returns the surface sag at a semi-diameter: R − copysign(sqrt(R² − h²), R),
// and zero for a flat surface or a height outside the sphere. It is exported so a
// gate that measures an element at the beam height (rather than at the clear
// diameter) uses the same geometry as the edge-thickness constraint.
func Sagitta(curvature, semiDiam float64) float64 {
	if curvature == 0 || semiDiam <= 0 {
		return 0
	}
	R := 1.0 / curvature
	absR := math.Abs(R)
	h := math.Abs(semiDiam)
	if h >= absR {
		return 0
	}
	return R - math.Copysign(math.Sqrt(absR*absR-h*h), R)
}

// nextSurfaceID returns the ID of the surface immediately after frontID in the
// system (slice) order, which is the surface front.Thickness is measured to. It
// returns 0 when frontID is unknown or is the last surface.
func nextSurfaceID(surfaces []types.Surface, frontID int) int {
	idx := dls.SurfaceIndex(surfaces, frontID)
	if idx < 0 || idx+1 >= len(surfaces) {
		return 0
	}
	return surfaces[idx+1].ID
}

// evaluateEdgeThickness returns the edge thickness of the element between
// frontID and backID, measured at the larger of the element's physical rim
// min(front, back diameter)/2 and the prescribed entrance-pupil radius.
//
// The rim alone was not enough: a fixed diameter may be an optimisation
// variable, so the solver could shrink it and make the sagitta height - and with
// it the required thickness - disappear, while the beam still lands further out
// than the rim the band was being measured at. Flooring the height by the pupil
// keeps the constraint measuring the edge the light actually crosses. A design
// whose rim already reaches beyond the pupil is unaffected, so the extra floor
// only ever fires when an aperture has been drawn in below the beam.
// Returns 0 when either surface is unknown.
func evaluateEdgeThickness(surfaces []types.Surface, frontID, backID int, gc *glass.Catalog, stopSurface int, epd float64) float64 {
	var front, back *types.Surface
	for i := range surfaces {
		if surfaces[i].ID == frontID {
			front = &surfaces[i]
		}
		if surfaces[i].ID == backID {
			back = &surfaces[i]
		}
	}
	if front == nil || back == nil {
		return 0
	}

	center := front.Thickness
	h := elementEdgeRadius(front, back, surfaces, gc, stopSurface, epd)
	return center + Sagitta(back.Curvature, h) - Sagitta(front.Curvature, h)
}

// elementEdgeRadius returns the semi-diameter at which an element's glass edge
// is measured. A fit-managed (open) surface has ReportDiameter() == 0; it must
// not collapse the min() with a dimensioned mating surface to zero, which used
// to make the edge fall back to the tiny entrance-pupil radius and silently
// under-report the sag. When only one side declares a diameter, measure at
// that rim; when neither does, fall back to the prescribed pupil radius.
func elementEdgeRadius(front, back *types.Surface, surfaces []types.Surface, gc *glass.Catalog, stopSurface int, epd float64) float64 {
	df, db := front.ReportDiameter(), back.ReportDiameter()
	var h float64
	switch {
	case df > 0 && db > 0:
		h = math.Min(df, db) / 2.0
	case df > 0:
		h = df / 2.0
	case db > 0:
		h = db / 2.0
	}
	if r := prescribedPupilRadius(surfaces, gc, stopSurface, epd); r > h {
		h = r
	}
	return h
}

// EdgeGap is one element's glass edge: the axial thickness left at the rim of
// the element whose front surface is Surface (its centre thickness is that
// surface's thickness, its rear the next surface in order).
type EdgeGap struct {
	Thickness float64
	Surface   int
}

// EdgeThickness returns the glass edge of every element in a surface list, in
// system order. An element is a glass surface and the surface after it (the
// document stores an element's centre thickness on its front surface and the
// rear surface's material is the medium the light enters), so a cemented group
// contributes one entry per piece of glass, which is what a grinder has to hold.
//
// The rim radius is the smaller of the pair's report diameters, raised to the
// prescribed pupil when that is wider: a saved document has its diameters sized,
// so this is the edge the finished part has; an unsized one falls back to the
// pupil, which is what the seed's own gate measures before the save.
func EdgeThickness(surfaces []types.Surface, gc *glass.Catalog, stopSurface int, epd float64) []EdgeGap {
	out := make([]EdgeGap, 0, len(surfaces)/2)
	for i := 0; i+1 < len(surfaces); i++ {
		if surfaces[i].Material.IsAir() {
			continue
		}
		front, back := &surfaces[i], &surfaces[i+1]
		h := elementEdgeRadius(front, back, surfaces, gc, stopSurface, epd)
		out = append(out, EdgeGap{
			Thickness: front.Thickness + Sagitta(back.Curvature, h) - Sagitta(front.Curvature, h),
			Surface:   front.ID,
		})
	}
	return out
}

// MinEdgeThickness returns the tightest glass edge of a surface list and the
// front surface of the element that carries it (0 for a list with no glass).
func MinEdgeThickness(surfaces []types.Surface, gc *glass.Catalog, stopSurface int, epd float64) (float64, int) {
	edges := EdgeThickness(surfaces, gc, stopSurface, epd)
	if len(edges) == 0 {
		return 0, 0
	}
	best := edges[0]
	for _, e := range edges[1:] {
		if e.Thickness < best.Thickness {
			best = e
		}
	}
	return best.Thickness, best.Surface
}

// prescribedPupilRadius is the radius at which the prescribed beam reaches the
// element. The caller's explicit entrance-pupil diameter wins (the virtual
// entrance pupil resolves it once per evaluation and needs no catalogue), else
// the paraxial entrance pupil; 0 when neither is available, which leaves the
// physical rim as the measurement height.
func prescribedPupilRadius(surfaces []types.Surface, gc *glass.Catalog, stopSurface int, epd float64) float64 {
	if epd > 0 {
		return epd / 2
	}
	if gc == nil {
		return 0
	}
	if r := paraxial.EntrancePupilRadius(surfaces, stopSurface, types.DefaultWavelength, gc); r > 0 {
		return r
	}
	return 0
}

// evaluateRimGap returns the axial clearance between two adjacent surfaces at
// their shared clear-aperture rim:
//
//	t_front + sag(back, r) − sag(front, r),   r = min(d_front, d_back) / 2
//
// It is the mechanical air gap a barrel has to leave between two elements; the
// vertex-to-vertex thickness says nothing about it when the surfaces are
// strongly curved. A zoom whose positions share one piece of glass needs it:
// the wide position sizes the diameters, and the cam can bring the tele
// position's rims together while the vertex gap stays positive.

// nextMechanicalSurface returns the ID of the surface after id and the summed
// thickness of any plane stops between them. A materialized stop is a zero-power
// air plane, not a mechanical surface: the clearance between two elements is
// measured across it, or the gap on the element's side of the stop would be
// mistaken for the whole gap (and a seed's handover would ask the DLS to open
// the wrong airspace).
func nextMechanicalSurface(surfaces []types.Surface, id int) (int, float64) {
	at := -1
	for i := range surfaces {
		if surfaces[i].ID == id {
			at = i
			break
		}
	}
	if at < 0 {
		return 0, 0
	}
	across := 0.0
	for i := at + 1; i < len(surfaces); i++ {
		if surfaces[i].Role == "stop" && surfaces[i].Material.IsAir() && surfaces[i].Curvature == 0 {
			across += surfaces[i].Thickness
			continue
		}
		return surfaces[i].ID, across
	}
	return 0, across
}

func evaluateRimGap(surfaces []types.Surface, frontID, backID int) float64 {
	var front, back *types.Surface
	for i := range surfaces {
		if surfaces[i].ID == frontID {
			front = &surfaces[i]
		}
		if surfaces[i].ID == backID {
			back = &surfaces[i]
		}
	}
	if front == nil || back == nil {
		return 0
	}
	d := math.Min(front.Diameter, back.Diameter)
	if d <= 0 {
		// One rim undeclared: the other is the only aperture the pair has.
		d = math.Max(front.Diameter, back.Diameter)
	}
	if d <= 0 {
		return 0
	}
	r := d / 2
	return front.Thickness + rimSag(back, r) - rimSag(front, r)
}

// rimSag is the axial sag at radius r, clamped to the surface's own edge: a
// surface whose curvature radius is smaller than the rim cannot reach it, and
// the hemisphere is the largest sag it can have there (the conservative side
// for a clearance).
func rimSag(s *types.Surface, r float64) float64 {
	if s.Curvature == 0 || r <= 0 {
		return 0
	}
	R := 1 / s.Curvature
	absR := math.Abs(R)
	if r > absR {
		r = absR
	}
	return R - math.Copysign(math.Sqrt(absR*absR-r*r), R)
}

// RimGap is one element-to-element axial clearance: the air space between an
// element's rear surface and the next element's front surface, measured at
// their shared clear-aperture rim.
type RimGap struct {
	// Gap is the clearance in mm (negative when the rims overlap).
	Gap float64
	// Surface is the rear surface of the front element (the air surface the gap
	// starts at), which is the id a rim_gap constraint names.
	Surface int
	// Declared reports that both surfaces carry a diameter, so Gap was measured
	// at a rim the document states. A pair with an undeclared side falls back to
	// the one aperture it has, which is a vertex-projected guess, not a rim.
	Declared bool
}

// RimGaps returns every element-to-element clearance of a surface list, in
// system order. A pair is an air surface that follows glass: the object-side
// air, the back focal distance and a stop plane are not gaps. A materialized
// plane stop inside a gap is crossed (nextMechanicalSurface) and its thickness
// counts toward the clearance, while a stop in front of the first element has
// no element behind it to leave a rim against.
//
// zoom's min_rim_gap and the seed's rim gate both measure through here, so the
// reported number and the verdict cannot drift.
func RimGaps(surfaces []types.Surface, gc *glass.Catalog) []RimGap {
	byID := make(map[int]types.Surface, len(surfaces))
	for i := range surfaces {
		byID[surfaces[i].ID] = surfaces[i]
	}
	out := make([]RimGap, 0, len(surfaces)/2)
	for i := 1; i < len(surfaces); i++ {
		if !surfaces[i].Material.IsAir() || surfaces[i-1].Material.IsAir() {
			continue
		}
		back, _ := nextMechanicalSurface(surfaces, surfaces[i].ID)
		if b, ok := byID[back]; !ok || b.Material.IsAir() {
			continue
		}
		g := Evaluate(types.ConstraintOperand{
			Measure: types.MeasureRimGap, Surface: surfaces[i].ID, Active: true,
		}, surfaces, 0, gc, 0, 0, 0, 0, 0)
		out = append(out, RimGap{
			Gap:      g,
			Surface:  surfaces[i].ID,
			Declared: surfaces[i].Diameter > 0 && byID[back].Diameter > 0,
		})
	}
	return out
}

// MinRimGap returns the tightest element-to-element clearance and the rear
// surface of the pair that carries it (0 for a list without a gap).
func MinRimGap(surfaces []types.Surface, gc *glass.Catalog) (float64, int) {
	gaps := RimGaps(surfaces, gc)
	if len(gaps) == 0 {
		return 0, 0
	}
	best := gaps[0]
	for _, g := range gaps[1:] {
		if g.Gap < best.Gap {
			best = g
		}
	}
	return best.Gap, best.Surface
}

func evaluateFNumber(surfaces []types.Surface, wavelength float64, gc *glass.Catalog, stopSurface int, preparedEPD float64) float64 {
	if wavelength <= 0 {
		wavelength = types.DefaultWavelength
	}
	sys := types.System{Surfaces: surfaces, StopSurface: stopSurface}
	res := paraxial.Compute(sys, wavelength, gc, 0, nil)
	// A physical stop is authoritative (the geometry's current F/#); a
	// stop-free document uses the prepared diameter, then the beam estimate.
	if stopSurface > 0 && res.InfConjImageSpaceFNumber != 0 {
		return res.InfConjImageSpaceFNumber
	}
	if preparedEPD > 0 && math.Abs(res.FocalLength) > 1e-15 {
		return res.FocalLength / preparedEPD
	}
	if res.InfConjImageSpaceFNumber != 0 {
		return res.InfConjImageSpaceFNumber
	}
	// No explicit stop: the beam is limited by the smallest fixed surface.
	epd := evaluateEntrancePupilDiameter(surfaces, gc, stopSurface)
	if epd > 0 && math.Abs(res.FocalLength) > 1e-15 {
		return res.FocalLength / epd
	}
	return 0
}

func evaluateEntrancePupilDiameter(surfaces []types.Surface, gc *glass.Catalog, stopSurface int) float64 {
	sys := types.System{Surfaces: surfaces, StopSurface: stopSurface}
	res := paraxial.Compute(sys, types.DefaultWavelength, gc, 0, nil)
	if res.EntrancePupilDiameter > 0 {
		return res.EntrancePupilDiameter
	}
	// No explicit stop: the aperture is the smallest fixed surface.
	r := surface.FixedMinApertureRadius(surfaces)
	if r <= 0 {
		r = surface.MinApertureRadius(surfaces)
	}
	return 2 * r
}

func evaluateSystemLength(surfaces []types.Surface) float64 {
	total := 0.0
	for _, s := range surfaces {
		total += s.Thickness
	}
	return total
}

// evaluateSurfaceRange returns the axial distance between the vertices of two
// surfaces: the sum of the thicknesses of the surfaces from frontID up to (but
// not including) backID. It is the "group span" a zoom uses to pin a group's
// position — a partial sum system_length cannot express — and with frontID at
// the first surface and backID at the image plane it equals system_length.
// Returns 0 when either surface is unknown or backID precedes frontID.
func evaluateSurfaceRange(surfaces []types.Surface, frontID, backID int) float64 {
	i := dls.SurfaceIndex(surfaces, frontID)
	j := dls.SurfaceIndex(surfaces, backID)
	if i < 0 || j < 0 || j < i {
		return 0
	}
	total := 0.0
	for k := i; k < j; k++ {
		total += surfaces[k].Thickness
	}
	return total
}

func findSurfaceByID(surfaces []types.Surface, id int) *types.Surface {
	for i := range surfaces {
		if surfaces[i].ID == id {
			return &surfaces[i]
		}
	}
	return nil
}

func computeNormal(surf *types.Surface, p types.Vec3) types.Vec3 {
	return surface.Normal(*surf, p)
}
