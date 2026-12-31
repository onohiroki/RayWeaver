package dls

import (
	"math"
	"runtime"
	"sort"
	"sync"

	"github.com/onohiroki/rayweaver/internal/feasibility"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/paraxial"
	"github.com/onohiroki/rayweaver/internal/pupil"
	"github.com/onohiroki/rayweaver/internal/ray"
	"github.com/onohiroki/rayweaver/internal/raymath"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

// TraceFieldGrid traces one field's entrance-pupil grid. vig is the field's
// declared vignetting ellipse (nil = no clip), applied on the grid exactly as
// the chief / wavefront / psf commands apply it, so the merit measures the
// delivered vignetted pupil.
func TraceFieldGrid(gc *glass.Catalog, surfaces []types.Surface, stopSurface int, pupilZ float64, fieldAngle float64, fieldDir []float64, wavelength float64, apertureMargin float64, numRays int, rotationOffset float64, workers int, epdOverride float64, vig *types.VignettingDef) ([]IPoint, map[int]float64) {
	return TraceFieldGridWithType(gc, surfaces, stopSurface, pupilZ, fieldAngle, fieldDir, wavelength, apertureMargin, numRays, rotationOffset, workers, epdOverride, vig, types.GridPolar)
}

// TraceFieldGridWithType is TraceFieldGrid with an explicit pupil-grid pattern.
// The merit path uses GridPolar; a feasibility gate that must agree with the
// delivered-design check (`chief` / `zoom`, GridHex) uses GridHex.
func TraceFieldGridWithType(gc *glass.Catalog, surfaces []types.Surface, stopSurface int, pupilZ float64, fieldAngle float64, fieldDir []float64, wavelength float64, apertureMargin float64, numRays int, rotationOffset float64, workers int, epdOverride float64, vig *types.VignettingDef, gridType types.GridType) ([]IPoint, map[int]float64) {
	return TraceFieldGridWithTypeOptions(gc, surfaces, stopSurface, pupilZ, fieldAngle, fieldDir, wavelength, apertureMargin, numRays, rotationOffset, workers, epdOverride, vig, gridType, types.TraceOptions{})
}

// TraceFieldGridWithTypeOptions is TraceFieldGridWithType with non-physical
// optimisation trace relaxations (types.TraceOptions).
func TraceFieldGridWithTypeOptions(gc *glass.Catalog, surfaces []types.Surface, stopSurface int, pupilZ float64, fieldAngle float64, fieldDir []float64, wavelength float64, apertureMargin float64, numRays int, rotationOffset float64, workers int, epdOverride float64, vig *types.VignettingDef, gridType types.GridType, opts types.TraceOptions) ([]IPoint, map[int]float64) {
	return traceGridRays(gc, surfaces, stopSurface, pupilZ, fieldAngle, fieldDir, wavelength, apertureMargin, numRays, rotationOffset, false, false, false, workers, gridType, epdOverride, vig, 0, 0, 0, 0, opts)
}

// TraceFieldGridPointsWithTypeOptions is TraceFieldGridWithTypeOptions for
// callers that only need the grid points: it skips the per-surface extent
// reduction, which otherwise walks every ray/surface result and allocates two
// maps per grid trace.
func TraceFieldGridPointsWithTypeOptions(gc *glass.Catalog, surfaces []types.Surface, stopSurface int, pupilZ float64, fieldAngle float64, fieldDir []float64, wavelength float64, apertureMargin float64, numRays int, rotationOffset float64, workers int, epdOverride float64, vig *types.VignettingDef, gridType types.GridType, opts types.TraceOptions) []IPoint {
	points, _ := traceGridRaysMode(gc, surfaces, stopSurface, pupilZ, fieldAngle, fieldDir, wavelength, apertureMargin, numRays, rotationOffset, false, false, false, workers, gridType, epdOverride, vig, 0, 0, 0, 0, false, 0, false, opts)
	return points
}

// TraceFieldSoftGrid traces one field's optical merit grid in soft mode: every
// ray continues through aperture, TIR and miss failures recording signed
// margins, and the returned points carry their smooth survival weight
// and cumulative surface progress for soft_spot_rms. softAperture is the
// smoothstep transition width (mm; rad for TIR). The launch matches
// TraceFieldGrid (polar, vignetting-masked, grid_margin) so the soft and hard
// spot terms sample the same pupil.
func TraceFieldSoftGrid(gc *glass.Catalog, surfaces []types.Surface, stopSurface int, pupilZ float64, fieldAngle float64, fieldDir []float64, wavelength float64, apertureMargin float64, numRays int, rotationOffset float64, workers int, epdOverride float64, vig *types.VignettingDef, softAperture float64) ([]IPoint, map[int]float64) {
	return TraceFieldSoftGridOptions(gc, surfaces, stopSurface, pupilZ, fieldAngle, fieldDir, wavelength, apertureMargin, numRays, rotationOffset, workers, epdOverride, vig, softAperture, types.TraceOptions{})
}

// TraceFieldSoftGridOptions is TraceFieldSoftGrid with non-physical
// optimisation trace relaxations (types.TraceOptions).
func TraceFieldSoftGridOptions(gc *glass.Catalog, surfaces []types.Surface, stopSurface int, pupilZ float64, fieldAngle float64, fieldDir []float64, wavelength float64, apertureMargin float64, numRays int, rotationOffset float64, workers int, epdOverride float64, vig *types.VignettingDef, softAperture float64, opts types.TraceOptions) ([]IPoint, map[int]float64) {
	if !(softAperture > 0) {
		softAperture = DefaultSoftAperture
	}
	return traceGridRaysMode(gc, surfaces, stopSurface, pupilZ, fieldAngle, fieldDir, wavelength, apertureMargin, numRays, rotationOffset, false, false, false, workers, types.GridPolar, epdOverride, vig, 0, 0, 0, 0, true, softAperture, true, opts)
}

// TraceFieldSoftGridPointsOptions is TraceFieldSoftGridOptions without the
// per-surface extent reduction.
func TraceFieldSoftGridPointsOptions(gc *glass.Catalog, surfaces []types.Surface, stopSurface int, pupilZ float64, fieldAngle float64, fieldDir []float64, wavelength float64, apertureMargin float64, numRays int, rotationOffset float64, workers int, epdOverride float64, vig *types.VignettingDef, softAperture float64, opts types.TraceOptions) []IPoint {
	if !(softAperture > 0) {
		softAperture = DefaultSoftAperture
	}
	points, _ := traceGridRaysMode(gc, surfaces, stopSurface, pupilZ, fieldAngle, fieldDir, wavelength, apertureMargin, numRays, rotationOffset, false, false, false, workers, types.GridPolar, epdOverride, vig, 0, 0, 0, 0, true, softAperture, false, opts)
	return points
}

// TraceFieldFan is TraceFieldGridWithType with a meridional fan of fanRays
// equally spaced samples through the pupil centre instead of a 2-D grid. The
// fan direction follows the field azimuth (YZ for the default Y field
// direction) and its outer rays sit at fanInset·R. It is the CPU twin of the
// GPU fixed-angle fan launch in glass sweep.
func TraceFieldFan(gc *glass.Catalog, surfaces []types.Surface, stopSurface int, pupilZ float64, fieldAngle float64, fieldDir []float64, wavelength float64, apertureMargin float64, fanRays int, fanInset float64, workers int, epdOverride float64, vig *types.VignettingDef) ([]IPoint, map[int]float64) {
	return traceGridRays(gc, surfaces, stopSurface, pupilZ, fieldAngle, fieldDir, wavelength, apertureMargin, 0, 0, false, false, false, workers, types.GridPolar, epdOverride, vig, fanRays, fanInset, 0, 0, types.TraceOptions{})
}

// TraceFieldPolarGrid is TraceFieldGrid with an explicit mid-ring polar grid
// of rings×spokes samples (no centre ray), matching the legacy 32-ray grid's
// sampling formula at a selected density. It is the CPU twin of the GPU
// fixed-angle explicit-grid launch in glass sweep.
func TraceFieldPolarGrid(gc *glass.Catalog, surfaces []types.Surface, stopSurface int, pupilZ float64, fieldAngle float64, fieldDir []float64, wavelength float64, apertureMargin float64, rings, spokes int, workers int, epdOverride float64, vig *types.VignettingDef) ([]IPoint, map[int]float64) {
	return traceGridRays(gc, surfaces, stopSurface, pupilZ, fieldAngle, fieldDir, wavelength, apertureMargin, 0, 0, false, false, false, workers, types.GridPolar, epdOverride, vig, 0, 0, rings, spokes, types.TraceOptions{})
}

// PrescribedSurvival returns the fraction of the field's full prescribed
// entrance-pupil grid that reaches the image plane (IPoint.OK).
//
// It is the one vig number every consumer should agree on: the hex lattice
// chief / zoom report, no declared vignetting ellipse (the ellipse is an input
// mask on the merit grid, not a second definition of vig), and margin 1.0 so
// the denominator is the physical pupil rather than the optimizer's inflated
// launch. The optimizer's vignetting_factor constraint, its ray_validity gate
// and the escape throughput check all use it; a spot or wavefront term keeps
// using TraceFieldGrid with the field's ellipse.
func PrescribedSurvival(gc *glass.Catalog, surfaces []types.Surface, stopSurface int, pupilZ, fieldAngle float64, fieldDir []float64, wavelength float64, numRays int, rotationOffset float64, workers int, epdOverride float64) float64 {
	return PrescribedSurvivalOptions(gc, surfaces, stopSurface, pupilZ, fieldAngle, fieldDir, wavelength, numRays, rotationOffset, workers, epdOverride, types.TraceOptions{})
}

// PrescribedSurvivalOptions is PrescribedSurvival with non-physical
// optimisation trace relaxations.
func PrescribedSurvivalOptions(gc *glass.Catalog, surfaces []types.Surface, stopSurface int, pupilZ, fieldAngle float64, fieldDir []float64, wavelength float64, numRays int, rotationOffset float64, workers int, epdOverride float64, opts types.TraceOptions) float64 {
	ratio, _ := PrescribedSurvivalPointsOptions(gc, surfaces, stopSurface, pupilZ, fieldAngle, fieldDir, wavelength, numRays, rotationOffset, workers, epdOverride, opts)
	return ratio
}

// PrescribedSurvivalPoints is PrescribedSurvival with the number of launched
// grid points, so a caller can report the sample size next to the fraction.
func PrescribedSurvivalPoints(gc *glass.Catalog, surfaces []types.Surface, stopSurface int, pupilZ, fieldAngle float64, fieldDir []float64, wavelength float64, numRays int, rotationOffset float64, workers int, epdOverride float64) (float64, int) {
	return PrescribedSurvivalPointsOptions(gc, surfaces, stopSurface, pupilZ, fieldAngle, fieldDir, wavelength, numRays, rotationOffset, workers, epdOverride, types.TraceOptions{})
}

// PrescribedSurvivalPointsOptions is PrescribedSurvivalPoints with
// non-physical optimisation trace relaxations.
func PrescribedSurvivalPointsOptions(gc *glass.Catalog, surfaces []types.Surface, stopSurface int, pupilZ, fieldAngle float64, fieldDir []float64, wavelength float64, numRays int, rotationOffset float64, workers int, epdOverride float64, opts types.TraceOptions) (float64, int) {
	valid, total := PrescribedSurvivalCountsOptions(gc, surfaces, stopSurface, pupilZ, fieldAngle, fieldDir, wavelength, numRays, rotationOffset, workers, epdOverride, opts)
	if total == 0 {
		return 0, 0
	}
	return float64(valid) / float64(total), total
}

// PrescribedSurvivalCountsOptions is PrescribedSurvivalPointsOptions returning
// the number of surviving grid points and the launched total separately, so a
// caller can report both the count and the fraction.
func PrescribedSurvivalCountsOptions(gc *glass.Catalog, surfaces []types.Surface, stopSurface int, pupilZ, fieldAngle float64, fieldDir []float64, wavelength float64, numRays int, rotationOffset float64, workers int, epdOverride float64, opts types.TraceOptions) (valid, total int) {
	points, _ := traceGridRays(gc, surfaces, stopSurface, pupilZ, fieldAngle, fieldDir, wavelength, 1.0, numRays, rotationOffset, false, false, false, workers, types.GridHex, epdOverride, nil, 0, 0, 0, 0, opts)
	valid = countOK(points)
	return valid, len(points)
}

func countOK(points []IPoint) int {
	n := 0
	for _, p := range points {
		if p.OK {
			n++
		}
	}
	return n
}

// SurvivingFraction returns the fraction of a traced grid whose rays reached
// the image plane. An empty grid counts as fully dead (0), so "no grid" and
// "no survivors" are treated alike.
func SurvivingFraction(points []IPoint) float64 {
	if len(points) == 0 {
		return 0
	}
	n := 0
	for _, q := range points {
		if q.OK {
			n++
		}
	}
	return float64(n) / float64(len(points))
}

// TraceFieldGridExtents traces a pupil grid with the computed-aperture check
// disabled (and the fixed apertures and stop kept closed), returning the max
// radial ray extent on each surface: the beam the delivered
// lens actually passes, measured in the surface-local frame the tracer clips
// on. The grid is a dense hex pattern so off-axis beam edges (which the polar
// rings under-sample) are resolved. A ray that fails later in the path still
// contributes every surface it reached (see surfaceExtents), so an undersized
// aperture downstream does not starve the surfaces before it.
//
// The fixed apertures (a declared diameter) stay closed on purpose: they are
// the user's prescription (a stop inside the lens bounds the beam), and a ray
// blocked there is not part of the delivered beam further on. Skipping every
// aperture made this measurement larger than chief.BeamEnvelope and than the
// optimizer's own final sizing, so the three tools settled different
// diameters (measured on the 50 mm f/4 sample: 15.6 mm final vs a 19.8 mm
// "need" on the same surface).
func TraceFieldGridExtents(gc *glass.Catalog, surfaces []types.Surface, stopSurface int, pupilZ float64, fieldAngle float64, fieldDir []float64, wavelength float64, apertureMargin float64, numRays int, rotationOffset float64, workers int, epdOverride float64) map[int]float64 {
	return TraceFieldGridExtentsVignetted(gc, surfaces, stopSurface, pupilZ, fieldAngle, fieldDir, wavelength, apertureMargin, numRays, rotationOffset, workers, epdOverride, nil)
}

// TraceFieldGridExtentsVignetted is TraceFieldGridExtents with the field's
// prescribed (vignetted) pupil: when vig is set the launch is clipped to the
// vignetting ellipse, so the returned extents describe the beam the merit grid
// actually traces. Measuring a deliberately vignetted field against the full
// aperture would report the prescription itself as clipping.
func TraceFieldGridExtentsVignetted(gc *glass.Catalog, surfaces []types.Surface, stopSurface int, pupilZ float64, fieldAngle float64, fieldDir []float64, wavelength float64, apertureMargin float64, numRays int, rotationOffset float64, workers int, epdOverride float64, vig *types.VignettingDef) map[int]float64 {
	return TraceFieldGridExtentsVignettedOptions(gc, surfaces, stopSurface, pupilZ, fieldAngle, fieldDir, wavelength, apertureMargin, numRays, rotationOffset, workers, epdOverride, vig, types.TraceOptions{})
}

// TraceFieldGridExtentsVignettedOptions is TraceFieldGridExtentsVignetted with
// non-physical optimisation trace relaxations.
func TraceFieldGridExtentsVignettedOptions(gc *glass.Catalog, surfaces []types.Surface, stopSurface int, pupilZ float64, fieldAngle float64, fieldDir []float64, wavelength float64, apertureMargin float64, numRays int, rotationOffset float64, workers int, epdOverride float64, vig *types.VignettingDef, opts types.TraceOptions) map[int]float64 {
	return traceFieldGridExtents(gc, surfaces, stopSurface, pupilZ, fieldAngle, fieldDir, wavelength, apertureMargin, numRays, rotationOffset, workers, epdOverride, vig, false, opts)
}

// TraceFieldGridExtentsRelaxed is TraceFieldGridExtentsVignetted with a
// virtual extension past a surface the ray misses: the ray is advanced to that
// surface's vertex tangent plane and the surfaces beyond it are measured too.
// It is a feasibility surrogate used by the beam_clearance merit kind to give
// a slope where the physical trace has no beam at all. Sizing, the clipping
// warning and the beam_clearance constraint keep using the physical envelope:
// a ray that misses a surface entirely is not part of the delivered beam, and
// extending it can only inflate the envelope.
func TraceFieldGridExtentsRelaxed(gc *glass.Catalog, surfaces []types.Surface, stopSurface int, pupilZ float64, fieldAngle float64, fieldDir []float64, wavelength float64, apertureMargin float64, numRays int, rotationOffset float64, workers int, epdOverride float64, vig *types.VignettingDef) map[int]float64 {
	return TraceFieldGridExtentsRelaxedOptions(gc, surfaces, stopSurface, pupilZ, fieldAngle, fieldDir, wavelength, apertureMargin, numRays, rotationOffset, workers, epdOverride, vig, types.TraceOptions{})
}

// TraceFieldGridExtentsRelaxedOptions is TraceFieldGridExtentsRelaxed with
// non-physical optimisation trace relaxations.
func TraceFieldGridExtentsRelaxedOptions(gc *glass.Catalog, surfaces []types.Surface, stopSurface int, pupilZ float64, fieldAngle float64, fieldDir []float64, wavelength float64, apertureMargin float64, numRays int, rotationOffset float64, workers int, epdOverride float64, vig *types.VignettingDef, opts types.TraceOptions) map[int]float64 {
	return traceFieldGridExtents(gc, surfaces, stopSurface, pupilZ, fieldAngle, fieldDir, wavelength, apertureMargin, numRays, rotationOffset, workers, epdOverride, vig, true, opts)
}

func traceFieldGridExtents(gc *glass.Catalog, surfaces []types.Surface, stopSurface int, pupilZ float64, fieldAngle float64, fieldDir []float64, wavelength float64, apertureMargin float64, numRays int, rotationOffset float64, workers int, epdOverride float64, vig *types.VignettingDef, virtualMiss bool, opts types.TraceOptions) map[int]float64 {
	_, perSurfMax := traceGridRays(gc, surfaces, stopSurface, pupilZ, fieldAngle, fieldDir, wavelength, apertureMargin, numRays, rotationOffset, false, true, virtualMiss, workers, types.GridHex, epdOverride, vig, 0, 0, 0, 0, opts)
	return perSurfMax
}

// TraceFieldExtents8Rays measures the per-surface max radial ray extent for
// one field using 8 rays from the entrance pupil: 4 cardinal
// (top/bottom/left/right) and 4 diagonal (45°). The entrance pupil position
// and diameter fully determine the ray origins and directions. Aperture
// checks are disabled so the measurement is a conservative,
// unclipped geometric envelope: a fixed aperture inside the lens cannot
// truncate the bundle before the surfaces it is supposed to protect, so a
// beam-clearance constraint measures the beam that would arrive there. A ray
// that fails later still contributes every surface it reached (see
// surfaceExtents). The delivered clear diameters come from the explicit fit
// passes (chief --clear-aperture / vignette).
func TraceFieldExtents8Rays(gc *glass.Catalog, surfaces []types.Surface, stopSurface int, pupilZ float64, fieldAngle float64, fieldDir []float64, wavelength float64, apertureMargin float64, workers int, epdOverride float64) map[int]float64 {
	engine := ray.NewEngine(gc, nil)
	p := BuildPath(surfaces)

	rayDir := raymath.DirectionFromField(fieldAngle, fieldDir)

	apertureRadius := ApertureRadiusForGrid(surfaces, stopSurface, wavelength, gc, apertureMargin, epdOverride)
	if apertureRadius <= 0 {
		return nil
	}

	zStart := -100.0
	cx, cy := pupil.GridCentre(rayDir, pupilZ, zStart)
	wavefrontC := types.Vec3{X: cx, Y: cy, Z: zStart}

	r := apertureRadius
	d := r * math.Sqrt(2) / 2
	type card struct{ px, py float64 }
	cards := [8]card{
		{0, +r},
		{0, -r},
		{+r, 0},
		{-r, 0},
		{+d, +d},
		{-d, +d},
		{+d, -d},
		{-d, -d},
	}

	samples := make([]pupil.Sample, 8)
	for i, c := range cards {
		origin := types.Vec3{X: cx + c.px, Y: cy + c.py, Z: zStart}
		samples[i] = pupil.Sample{
			PupilX:            c.px,
			PupilY:            c.py,
			Area:              r,
			Origin:            origin,
			Dir:               rayDir,
			OPLDelta:          wavefrontC.Subtract(origin).Dot(rayDir),
			SkipApertureCheck: true,
			SkipField:         true,
		}
	}

	pupil.Trace(engine, p, surfaces, samples, wavelength, types.NewCircularJones(true), workers)

	perSurfMax := surfaceExtents(samples, surfaces)
	pupil.Release(samples)
	return perSurfMax
}

// surfaceExtents reduces traced samples to the maximum radial ray height on
// each surface. It reads every per-surface result a ray produced, including the
// prefix of a ray that later failed: the beam at those surfaces is real, and
// discarding it would leave a broken design with no measurement at all on the
// surfaces it already reached. A Missed entry is skipped because the tracer
// records it at the previous surface's position (or with no hit point); the one
// exception is an aperture clip, which is recorded at the real hit point: the
// beam reached that surface, and its height is exactly the overfill the
// aperture has to cover. A Virtual hit is a real point on the extended ray and
// is measured.
//
// The height is measured in the surface-local frame, which is the frame the
// aperture check uses (ray.TraceRay: h = sqrt(x^2 + y^2) against diameter/2).
// A global max(|X|, |Y|) is a bounding-box measure and overstates the margin
// of an off-axis, tilted or decentered bundle.
func surfaceExtents(samples []pupil.Sample, surfaces []types.Surface) map[int]float64 {
	byID := make(map[int]types.Surface, len(surfaces))
	for _, s := range surfaces {
		byID[s.ID] = s
	}
	perSurfMax := make(map[int]float64)
	for i := range samples {
		for _, sr := range samples[i].Surfaces {
			if sr.Interaction == types.Missed && sr.ErrorCode != string(ray.ErrApertureStop) {
				continue
			}
			s, ok := byID[sr.SurfaceID]
			if !ok {
				continue
			}
			local := s.GlobalToLocal.MultiplyPoint(sr.Position)
			h := math.Hypot(local.X, local.Y)
			if h > perSurfMax[sr.SurfaceID] {
				perSurfMax[sr.SurfaceID] = h
			}
		}
	}
	return perSurfMax
}

// UnreachedClearance is the clearance a caller should use for a surface no
// traced ray reached. It is negative, so an inequality-lower bound treats the
// absent measurement as a violation instead of reading it as the safest
// surface; a caller that needs the distinction can use BeamClearance directly.
const UnreachedClearance = -1.0 // mm

// UnboundedClearance is returned for a fit-managed surface with no fixed
// diameter and no max_diameter cap: the solver does not clip there, so the
// beam has no aperture to clear. A finite large value keeps the constraint and
// merit arithmetic (and their YAML report) well-defined.
const UnboundedClearance = 1e6 // mm

// BeamClearance returns surfaceRadius - radial beam extent for one surface.
// reached is false when the traced samples produced no hit on that surface (a
// missed surface, total internal reflection before it, or a grid that could not
// be launched), so the caller can apply the "absence is a violation" policy.
func BeamClearance(extents map[int]float64, surfaces []types.Surface, surfaceID int) (clearance float64, reached bool) {
	for _, s := range surfaces {
		if s.ID != surfaceID {
			continue
		}
		e, ok := extents[surfaceID]
		if !ok {
			return 0, false
		}
		clip := s.ReportDiameter()
		if clip <= 0 {
			return UnboundedClearance, true
		}
		return clip/2 - e, true
	}
	return 0, false
}

// maxNodeSolves bounds the per-call node solves in the relaxed extents trace:
// the eight outermost missed rays dominate the envelope, and solving more
// would multiply the cost of every merit evaluation (and every finite-
// difference Jacobian column) without moving the measured envelope.
const maxNodeSolves = 8

// solveMissedNodes replaces the virtual (vertex-plane) hits of the outermost
// missed rays with a node-solved physical path when one exists. The node solve
// is the feasibility Layer S fail-over: it turns "this ray has no beam past the
// surface" into an actual path, or leaves the virtual fallback when the least-
// squares path does not converge. It is bounded to maxNodeSolves per call.
func solveMissedNodes(samples []pupil.Sample, surfaces []types.Surface, wavelength float64, gc *glass.Catalog) {
	type candidate struct {
		index  int
		radius float64
	}
	var candidates []candidate
	for i := range samples {
		if hasVirtualHit(samples[i].Surfaces) {
			candidates = append(candidates, candidate{i, math.Hypot(samples[i].PupilX, samples[i].PupilY)})
		}
	}
	if len(candidates) == 0 {
		return
	}
	sort.Slice(candidates, func(a, b int) bool { return candidates[a].radius > candidates[b].radius })
	if len(candidates) > maxNodeSolves {
		candidates = candidates[:maxNodeSolves]
	}
	path := BuildPath(surfaces)
	for _, c := range candidates {
		s := &samples[c.index]
		np := feasibility.SolveNodes(surfaces, path,
			types.RayState{Origin: s.Origin, Direction: s.Dir},
			wavelength, gc,
			feasibility.SolveOptions{MaxIter: 20, Tolerance: 1e-7, Initial: initialPath(*s, path)},
		)
		if !np.Converged {
			continue
		}
		byID := make(map[int]types.Vec3, len(np.Surfaces))
		for k, id := range np.Surfaces {
			byID[id] = np.Points[k]
		}
		for k := range s.Surfaces {
			sr := &s.Surfaces[k]
			p, ok := byID[sr.SurfaceID]
			if !ok {
				continue
			}
			sr.Position = p
			sr.Interaction = types.Transmit
			if idx := SurfaceIndex(surfaces, sr.SurfaceID); idx >= 0 && surfaces[idx].Reflects() {
				sr.Interaction = types.Reflect
			}
			sr.ErrorCode = ""
		}
	}
}

func hasVirtualHit(results []types.SurfaceResult) bool {
	for _, sr := range results {
		if sr.Interaction == types.Virtual {
			return true
		}
	}
	return false
}

// initialPath builds the node solver's warm start from the trace's per-surface
// positions (a virtual hit is still a point on the extended ray). It returns
// nil when a path surface has no result, which makes SolveNodes fall back to
// its launch-line initial guess.
func initialPath(s pupil.Sample, path []int) []types.Vec3 {
	byID := make(map[int]types.Vec3, len(s.Surfaces))
	for _, sr := range s.Surfaces {
		if sr.Interaction == types.Missed {
			continue
		}
		byID[sr.SurfaceID] = sr.Position
	}
	out := make([]types.Vec3, 0, len(path)-1)
	for _, id := range path {
		if id == 0 {
			continue
		}
		p, ok := byID[id]
		if !ok {
			return nil
		}
		out = append(out, p)
	}
	return out
}

func traceGridRays(gc *glass.Catalog, surfaces []types.Surface, stopSurface int, pupilZ float64, fieldAngle float64, fieldDir []float64, wavelength float64, apertureMargin float64, numRays int, rotationOffset float64, skipApertureCheck, skipComputedApertureCheck, virtualMiss bool, workers int, gridType types.GridType, epdOverride float64, vig *types.VignettingDef, fanRays int, fanInset float64, gridRings, gridSpokes int, opts types.TraceOptions) ([]IPoint, map[int]float64) {
	return traceGridRaysMode(gc, surfaces, stopSurface, pupilZ, fieldAngle, fieldDir, wavelength, apertureMargin, numRays, rotationOffset, skipApertureCheck, skipComputedApertureCheck, virtualMiss, workers, gridType, epdOverride, vig, fanRays, fanInset, gridRings, gridSpokes, false, 0, true, opts)
}

// sampleBufferPool reuses the []pupil.Sample launch buffers across grid
// traces. TraceGridRaysMode is the dominant allocator in optimisation profiles
// (172MB of []Sample on the demo run); the buffers are transient and cleared
// before being returned to the pool.
var sampleBufferPool struct {
	sync.Mutex
	free [][]pupil.Sample
}

var sampleBufferPoolSize = max(16, 4*runtime.GOMAXPROCS(0))

func acquireSampleBuffer() []pupil.Sample {
	sampleBufferPool.Lock()
	defer sampleBufferPool.Unlock()
	if n := len(sampleBufferPool.free); n > 0 {
		s := sampleBufferPool.free[n-1]
		sampleBufferPool.free[n-1] = nil
		sampleBufferPool.free = sampleBufferPool.free[:n-1]
		return s
	}
	return nil
}

// pointBufferPool reuses the []IPoint result slices handed out by
// TraceField*Points*. IPoint has no pointer fields, so a released slice needs
// no clearing. Callers that receive points must call ReleaseGridPoints when
// done; callers that never release simply let the slice be collected as before.
var pointBufferPool struct {
	sync.Mutex
	free [][]IPoint
}

var pointBufferPoolSize = max(16, 4*runtime.GOMAXPROCS(0))

func acquirePointBuffer(n int) []IPoint {
	pointBufferPool.Lock()
	defer pointBufferPool.Unlock()
	for i := len(pointBufferPool.free) - 1; i >= 0; i-- {
		if cap(pointBufferPool.free[i]) >= n {
			buf := pointBufferPool.free[i]
			pointBufferPool.free[i] = pointBufferPool.free[len(pointBufferPool.free)-1]
			pointBufferPool.free[len(pointBufferPool.free)-1] = nil
			pointBufferPool.free = pointBufferPool.free[:len(pointBufferPool.free)-1]
			return buf[:n:n]
		}
	}
	return make([]IPoint, n)
}

// ReleaseGridPoints returns a grid-point slice from a TraceField*Points* call
// to the reuse pool. The caller must not use points afterwards.
func ReleaseGridPoints(points []IPoint) {
	if cap(points) == 0 {
		return
	}
	buf := points[:cap(points)]
	pointBufferPool.Lock()
	if len(pointBufferPool.free) < pointBufferPoolSize {
		pointBufferPool.free = append(pointBufferPool.free, buf)
	}
	pointBufferPool.Unlock()
}

// gridTraceScratch holds the per-trace ray engine and path slice. Both are
// constant for a trace and discarded afterwards; pooling them removes two
// allocations from every grid trace (thousands per optimisation run).
type gridTraceScratch struct {
	engine ray.Engine
	path   []int
}

var gridTraceScratchPool struct {
	sync.Mutex
	free []*gridTraceScratch
}

var gridTraceScratchPoolSize = max(16, 4*runtime.GOMAXPROCS(0))

func acquireGridTraceScratch(gc *glass.Catalog, surfaces []types.Surface) *gridTraceScratch {
	gridTraceScratchPool.Lock()
	var s *gridTraceScratch
	if n := len(gridTraceScratchPool.free); n > 0 {
		s = gridTraceScratchPool.free[n-1]
		gridTraceScratchPool.free[n-1] = nil
		gridTraceScratchPool.free = gridTraceScratchPool.free[:n-1]
	} else {
		s = new(gridTraceScratch)
	}
	gridTraceScratchPool.Unlock()
	s.engine = ray.Engine{Glass: gc}
	s.path = BuildPathInto(s.path, surfaces)
	return s
}

func releaseGridTraceScratch(s *gridTraceScratch) {
	gridTraceScratchPool.Lock()
	if len(gridTraceScratchPool.free) < gridTraceScratchPoolSize {
		gridTraceScratchPool.free = append(gridTraceScratchPool.free, s)
	}
	gridTraceScratchPool.Unlock()
}

func releaseSampleBuffer(s []pupil.Sample) {
	// pupil.Release has already dropped every pointer/string field; avoid a
	// full clear of the large value structs, which cost ~0.1s of memory
	// bandwidth on the demo run.
	s = s[:0]
	sampleBufferPool.Lock()
	if len(sampleBufferPool.free) < sampleBufferPoolSize {
		sampleBufferPool.free = append(sampleBufferPool.free, s)
	}
	sampleBufferPool.Unlock()
}

func traceGridRaysMode(gc *glass.Catalog, surfaces []types.Surface, stopSurface int, pupilZ float64, fieldAngle float64, fieldDir []float64, wavelength float64, apertureMargin float64, numRays int, rotationOffset float64, skipApertureCheck, skipComputedApertureCheck, virtualMiss bool, workers int, gridType types.GridType, epdOverride float64, vig *types.VignettingDef, fanRays int, fanInset float64, gridRings, gridSpokes int, soft bool, softAperture float64, needExtents bool, opts types.TraceOptions) ([]IPoint, map[int]float64) {
	scratch := acquireGridTraceScratch(gc, surfaces)
	defer releaseGridTraceScratch(scratch)
	engine := &scratch.engine
	p := scratch.path

	rayDir := raymath.DirectionFromField(fieldAngle, fieldDir)

	apertureRadius := ApertureRadiusForGrid(surfaces, stopSurface, wavelength, gc, apertureMargin, epdOverride, opts)
	if apertureRadius <= 0 {
		return nil, nil
	}

	zStart := -100.0
	cx, cy := pupil.GridCentre(rayDir, pupilZ, zStart)

	// Parallel angle-field bundle: the OPL must carry no launch-geometry tilt.
	// pupil.OPLScalar keeps the origins on the zStart plane and subtracts the
	// tilt from the recorded OPL, so the ray positions (and therefore
	// spot_rms / aperture extents) are bit-identical to the unprojected trace
	// while opd_rms still gets the corrected OPL.
	spec := pupil.LaunchSpec{
		NumRays:                   numRays,
		GridType:                  gridType,
		RotationOffset:            rotationOffset,
		ApertureRadius:            apertureRadius,
		RayDir:                    rayDir,
		CentreX:                   cx,
		CentreY:                   cy,
		ZStart:                    zStart,
		OPLMode:                   pupil.OPLScalar,
		SkipApertureCheck:         skipApertureCheck,
		SkipComputedApertureCheck: skipComputedApertureCheck,
		VirtualMiss:               virtualMiss,
		SoftTrace:                 soft,
		SkipField:                 true,
		TraceOptions:              opts,
		Vig:                       vig,
		StopGrid:                  pupil.StopGridFor(surfaces, stopSurface, engine, wavelength),
	}
	if fanRays > 0 {
		fx, fy := raymath.FieldAzimuth(fieldDir)
		spec.FanRays = fanRays
		spec.FanDirX, spec.FanDirY = fx, fy
		spec.FanInset = fanInset
	}
	if gridRings > 0 && gridSpokes > 0 {
		spec.GridRings = gridRings
		spec.GridSpokes = gridSpokes
	}
	samples := pupil.LaunchInto(spec, acquireSampleBuffer())
	pupil.Trace(engine, p, surfaces, samples, wavelength, types.NewCircularJones(true), workers)
	if virtualMiss && !soft {
		solveMissedNodes(samples, surfaces, wavelength, gc)
	}

	points := acquirePointBuffer(len(samples))
	for i, s := range samples {
		if soft {
			// A soft ray may carry Virtual/Missed surface results and still
			// have reached the image plane; its weight, not a hard OK flag,
			// decides whether it contributes. A structural trace error
			// (surface not found) leaves a dead point.
			if len(s.Surfaces) == 0 {
				points[i] = IPoint{OK: false, Soft: true, Area: s.Area}
				continue
			}
			survival, progress := SoftSurvivalAndProgress(s.Surfaces, softAperture)
			margin, hasMargin := SoftRayMargin(s.Surfaces)
			if s.ErrorCode != "" {
				survival, progress = 0, 0
			}
			last := s.Surfaces[len(s.Surfaces)-1]
			points[i] = IPoint{
				X:             last.Position.X,
				Y:             last.Position.Y,
				OPL:           s.OPL,
				OK:            s.ErrorCode == "",
				Area:          s.Area,
				Intensity:     s.Intensity,
				PupilX:        s.PupilX,
				PupilY:        s.PupilY,
				Soft:          true,
				SoftSurvival:  survival,
				SoftProgress:  progress,
				SoftMinMargin: margin,
				HasSoftMargin: hasMargin,
			}
			continue
		}
		if !s.OK || len(s.Surfaces) == 0 {
			points[i] = IPoint{OK: false}
			continue
		}
		last := s.Surfaces[len(s.Surfaces)-1]
		points[i] = IPoint{
			X:         last.Position.X,
			Y:         last.Position.Y,
			OPL:       s.OPL,
			OK:        true,
			Area:      s.Area,
			Intensity: s.Intensity,
			PupilX:    s.PupilX,
			PupilY:    s.PupilY,
		}
	}
	var perSurfMax map[int]float64
	if needExtents {
		perSurfMax = surfaceExtents(samples, surfaces)
	}
	pupil.Release(samples)
	releaseSampleBuffer(samples)

	return points, perSurfMax
}

func estimateEntrancePupilRadiusFromFirstSurface(surfaces []types.Surface) float64 {
	return paraxial.EstimateEntrancePupilRadiusFromFirstSurface(surfaces)
}

// ApertureRadiusForGrid returns the entrance-pupil radius used for grid
// traces. With an explicit stop the radius is the paraxial entrance-pupil
// radius (the stop's image), so the F-number is preserved and image-side fixed
// surfaces that comfortably exceed the local beam do not shrink the pupil.
// Without a stop the radius is the beam-aware cap of the fixed-aperture
// surfaces: each aperture projected back to the aperture
// position along the paraxial marginal ray, so a surface only caps when its
// clear aperture is smaller than the beam at that surface.
// When EPD is undetermined (no stop, no fixed cap) the fallback is an
// estimate from the first glass/mirror surface radius: 2*|R| with a 0.85
// safety margin, capped at 3x the estimate.
func ApertureRadiusForGrid(surfaces []types.Surface, stopSurface int, wavelength float64, gc *glass.Catalog, margin float64, epdOverride float64, traceOpts ...types.TraceOptions) float64 {
	if epdOverride > 0 {
		return (epdOverride / 2) * margin
	}
	if len(traceOpts) > 0 && traceOpts[0].ExemptApertureSurface != 0 {
		// An exempt surface (optimisation search's reference/image surface) must
		// not shrink the launch grid through its declared diameter, mirroring
		// the semantic trace exemption.
		exempt := traceOpts[0].ExemptApertureSurface
		for i := range surfaces {
			if surfaces[i].ID == exempt && surfaces[i].Diameter > 0 {
				work := append([]types.Surface(nil), surfaces...)
				work[i].Diameter = 0
				surfaces = work
				break
			}
		}
	}
	rPar := paraxial.EntrancePupilRadius(surfaces, stopSurface, wavelength, gc) * margin
	if stopSurface > 0 && rPar > 0 {
		return rPar
	}
	if rPar > 0 {
		return rPar
	}
	rFixed := paraxial.EntrancePupilRadiusStopFree(surfaces, wavelength, gc)
	if rFixed > 0 {
		return rFixed
	}
	rEst := estimateEntrancePupilRadiusFromFirstSurface(surfaces)
	if rEst > 0 {
		r := rEst * paraxial.EstimatedEPDMargin
		maxR := rEst * paraxial.MaxEstimatedEPDMultiplier
		if r > maxR {
			r = maxR
		}
		return r
	}
	return surface.MinApertureRadius(surfaces)
}
