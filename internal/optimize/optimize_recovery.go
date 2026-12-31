package optimize

import (
	"math"
	"sort"

	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/pupil"
	"github.com/onohiroki/rayweaver/internal/ray"
	"github.com/onohiroki/rayweaver/internal/raymath"
	"github.com/onohiroki/rayweaver/internal/types"
)

const (
	// recoveryNoConditionMargin is the margin assigned to a soft-traced ray
	// that recorded no bounded aperture/TIR/miss condition. It is much
	// larger than any physical margin so such a ray never masks a real
	// violation.
	recoveryNoConditionMargin = 1e6
	// recoveryStructuralMargin is the score of a configuration whose soft trace
	// failed structurally (for example a surface was not found): no signed
	// margin exists to minimise.
	recoveryStructuralMargin = -1e6
	// recoveryLineSearchTries bounds the backtracking tries for one projected
	// soft-margin ascent step.
	recoveryLineSearchTries = 6
	// recoveryImproveTol is the minimum strict improvement of the worst soft
	// margin accepted as a recovery step.
	recoveryImproveTol = 1e-12
)

// RepairFeasibility implements dls.FeasibilityRepairer for the optimisation
// search. It first clears any negative adjacent-surface separation (a
// geometry-only local repair that runs for every optimiser), then, when the
// opt-in max-field recovery is enabled and the outermost field's rays no
// longer pass at x, restores ray survival by a local soft-margin recovery: the
// physical traces are run with SoftTrace so every aperture, TIR and
// missed-surface condition yields a signed margin, then a bounded projected
// ascent on the worst margin moves the active variables in a small trust
// region until the hard search trace passes again. The smallest feasible local
// move is returned. When the rays already pass, recovery is disabled, or no
// local move improves the margin, x is returned unchanged (or gap-repaired
// only). It is called only by the DLS solver during optimisation; post-solve
// reports and all non-optimisation commands keep the physical geometry.
func (o *Optimizer) RepairFeasibility(x []float64) ([]float64, bool) {
	if len(x) != len(o.variables) {
		return x, false
	}
	changed := false
	// Geometry-only surface-gap repair runs for every optimisation search (the
	// DLS solver calls this at the initial point and on trial steps), so a
	// crossed trial cannot become the final incumbent. It is independent of
	// the opt-in max-field recovery below.
	if o.surfaceGapBarrierActive() && len(o.SurfaceGapViolations(x)) > 0 {
		if rx, _, ok := o.repairSurfaceSeparation(x); ok {
			x = rx
			changed = true
		}
	}
	if !o.maxFieldRecoveryEnabled {
		return x, changed
	}
	if o.maxFieldPasses(x) {
		return x, changed
	}
	o.recoveryAttempts++
	repaired, ok := o.localSoftMarginRecovery(x)
	if !ok {
		o.recoveryFailed++
		return x, changed
	}
	o.recoveryRepairs++
	return repaired, true
}

// localSoftMarginRecovery raises the minimum soft margin of the monitored
// outermost field(s) by projected finite-difference gradient ascent in the
// normalised variable box. Each iteration probes every free variable with a
// small fraction of its range, takes a backtracked step along the normalised
// gradient, and stops as soon as the normal hard trace passes. Bounds are
// respected by construction; no special target geometry is assumed.
func (o *Optimizer) localSoftMarginRecovery(x []float64) ([]float64, bool) {
	free := make([]int, 0, len(o.variables))
	for i := range o.variables {
		lo, hi := o.variableBounds(i)
		if hi-lo > 1e-12 {
			free = append(free, i)
		}
	}
	if len(free) == 0 {
		return x, false
	}

	cur := append([]float64(nil), x...)
	f0, feasible, valid := o.softMarginScore(cur)
	if !valid {
		return x, false
	}
	if feasible {
		if o.maxFieldPasses(cur) {
			return cur, true
		}
		return x, false
	}

	step := o.maxFieldRecoveryStep
	if !(step > 0) {
		step = 0.1
	}
	if step > 1 {
		step = 1
	}
	maxSteps := o.maxFieldRecoveryMaxSteps
	if maxSteps <= 0 {
		maxSteps = 10
	}

	grad := make([]float64, len(free))
	for iter := 0; iter < maxSteps; iter++ {
		o.recoverySteps++
		accepted := false
		trust := step
		for attempt := 0; attempt < recoveryLineSearchTries; attempt++ {
			for k := range grad {
				grad[k] = 0
			}
			var bestCand []float64
			bestScore := f0
			bestFeasible := feasible
			var normSq float64

			// Probe each free coordinate at the trust step in both reachable
			// directions. This coarse finite difference is robust to the
			// kinks of the min-margin objective (a ray can change which
			// failure condition is worst over a tiny step) while still giving
			// a soft-margin ascent direction.
			for k, vi := range free {
				lo, hi := o.variableBounds(vi)
				span := hi - lo
				if span <= 0 {
					continue
				}
				bestVal := cur[vi]
				bestImp := 0.0
				for _, sign := range []float64{1, -1} {
					val := clampVar(cur[vi]+sign*trust*span, lo, hi)
					if math.Abs(val-cur[vi]) <= 1e-15*math.Max(1, span) {
						continue
					}
					cand := append([]float64(nil), cur...)
					cand[vi] = val
					fc, cFeasible, ok := o.softMarginScore(cand)
					if !ok {
						continue
					}
					imp := fc - f0
					if imp > bestImp {
						bestImp = imp
						bestVal = val
					}
					if imp > recoveryImproveTol && fc > bestScore {
						bestCand = cand
						bestScore = fc
						bestFeasible = cFeasible
					}
				}
				if bestImp > recoveryImproveTol && bestVal != cur[vi] {
					// Improvement is in margin units; use its sign and magnitude
					// as the coordinate weight for the combined direction.
					grad[k] = math.Copysign(bestImp, bestVal-cur[vi])
					normSq += grad[k] * grad[k]
				}
			}

			if normSq > 0 {
				gnorm := math.Sqrt(normSq)
				combined := append([]float64(nil), cur...)
				changed := false
				for k, vi := range free {
					if grad[k] == 0 {
						continue
					}
					lo, hi := o.variableBounds(vi)
					span := hi - lo
					if span <= 0 {
						continue
					}
					val := clampVar(cur[vi]+trust*(grad[k]/gnorm)*span, lo, hi)
					if math.Abs(val-cur[vi]) > 1e-15*math.Max(1, span) {
						changed = true
					}
					combined[vi] = val
				}
				if changed {
					fc, cFeasible, ok := o.softMarginScore(combined)
					if ok && fc > bestScore {
						bestCand = combined
						bestScore = fc
						bestFeasible = cFeasible
					}
				}
			}

			if bestCand != nil && bestScore > f0+recoveryImproveTol {
				cur = bestCand
				f0 = bestScore
				feasible = bestFeasible
				accepted = true
				if feasible && o.maxFieldPasses(cur) {
					return cur, true
				}
				break
			}
			trust *= 0.5
		}
		if !accepted {
			break
		}
	}
	return x, false
}

// softMarginScore traces the monitored outermost field(s) physically with
// SoftTrace and returns the worst required signed margin (higher is better; feasible when it
// is non-negative), whether the soft conditions say the monitored threshold is
// satisfied, and whether the trace produced usable margins.
//
// The monitored margin is the chief ray's minimum signed margin, and when
// min_survival > 0 also the grid's corresponding quantile margin: the smallest
// margin among the top ceil(min_survival·N) grid rays, i.e. the threshold that
// must be non-negative for the required number of rays to pass.
func (o *Optimizer) softMarginScore(x []float64) (score float64, feasible bool, valid bool) {
	if len(o.configs) == 0 {
		return recoveryNoConditionMargin, true, true
	}
	configSurfaces, tempGC, pupils, applyBuf := o.applyVariablesPooled(x)
	defer applyBuf.release()
	gc := effectiveGC(o.gc, tempGC)
	score = recoveryNoConditionMargin
	feasible = true
	checked := false

	for ci := range o.configs {
		cfg := &o.configs[ci]
		if len(cfg.fields) == 0 {
			continue
		}
		surfaces := configSurfaces[cfg.id]
		p := pupils[cfg.id]
		wls := evalWavelengths(cfg)
		if len(wls) == 0 {
			wls = []float64{effectiveReferenceWavelength(cfg.referenceWavelength)}
		}
		fi := o.outermostFieldIndex(cfg, surfaces, gc, wls[0])
		if fi < 0 {
			continue
		}
		angle := o.fieldSizingAngle(cfg, fi, surfaces, gc, wls[0])
		vig := cfg.fields[fi].Vignetting
		pupilZ := o.gridCentring(cfg, p, angle)
		for _, wl := range wls {
			checked = true
			chiefMargin, ok := o.chiefSoftMargin(cfg, surfaces, gc, angle, wl, pupilZ)
			if !ok {
				return recoveryStructuralMargin, false, false
			}
			itemScore := chiefMargin
			itemFeasible := chiefMargin >= 0
			if o.maxFieldRecoveryMinSurvival > 0 {
				gridMargin, ok := o.softGridQuantileMargin(cfg, surfaces, gc, p, angle, pupilZ, wl, vig)
				if !ok {
					return recoveryStructuralMargin, false, false
				}
				if gridMargin < itemScore {
					itemScore = gridMargin
				}
				if gridMargin < 0 {
					itemFeasible = false
				}
			}
			if itemScore < score {
				score = itemScore
			}
			if !itemFeasible {
				feasible = false
			}
		}
	}
	if !checked {
		return recoveryNoConditionMargin, true, true
	}
	return score, feasible, true
}

// chiefSoftMargin traces the outermost field's chief ray physically with
// SoftTrace and returns its minimum signed soft margin.
func (o *Optimizer) chiefSoftMargin(cfg *config, surfaces []types.Surface, gc *glass.Catalog, angle, wavelength, pupilZ float64) (float64, bool) {
	path := dls.BuildPath(surfaces)
	engine := ray.NewEngine(gc, nil)
	dir := raymath.DirectionFromAngle(angle)
	origin := types.Vec3{Z: -100.0}
	origin.X, origin.Y = pupil.GridCentre(dir, pupilZ, -100.0)
	opts := types.TraceOptions{} // guards/recovery measure the physical trace
	r := types.Ray{
		Wavelength:            wavelength,
		Initial:               types.RayState{Origin: origin, Direction: dir},
		Path:                  path,
		Jones:                 types.NewCircularJones(true),
		SoftTrace:             true,
		AllowSurfaceCrossing:  opts.AllowSurfaceCrossing,
		ExemptApertureSurface: opts.ExemptApertureSurface,
	}
	result := engine.TraceRay(r, surfaces, false)
	if result.Error != "" || len(result.Surfaces) == 0 {
		return recoveryStructuralMargin, false
	}
	margin, has := dls.SoftRayMargin(result.Surfaces)
	if !has {
		return recoveryNoConditionMargin, true
	}
	return margin, true
}

// softGridQuantileMargin traces the outermost field's soft grid and returns the
// quantile margin needed for min_survival of the rays to pass: the smallest
// margin among the top ceil(min_survival·N) rays.
func (o *Optimizer) softGridQuantileMargin(cfg *config, surfaces []types.Surface, gc *glass.Catalog, p appliedPupil, angle, pupilZ, wavelength float64, vig *types.VignettingDef) (float64, bool) {
	points := dls.TraceFieldSoftGridPointsOptions(gc, surfaces, cfg.stopSurface, pupilZ,
		angle, []float64{0, 1}, wavelength, 1.0, o.numRays, o.gridRotation,
		o.gridWorkers(), p.dia, vig, dls.DefaultSoftAperture, types.TraceOptions{})
	defer dls.ReleaseGridPoints(points)
	if len(points) == 0 {
		return recoveryStructuralMargin, false
	}
	margins := make([]float64, 0, len(points))
	for i := range points {
		point := &points[i]
		if !point.Soft || !point.OK {
			return recoveryStructuralMargin, false
		}
		m := recoveryNoConditionMargin
		if point.HasSoftMargin {
			m = point.SoftMinMargin
		}
		margins = append(margins, m)
	}
	sort.Float64s(margins)
	need := int(math.Ceil(o.maxFieldRecoveryMinSurvival * float64(len(margins))))
	if need < 1 {
		need = 1
	}
	if need > len(margins) {
		need = len(margins)
	}
	return margins[len(margins)-need], true
}

// maxFieldPasses reports whether every config's outermost field chief ray
// reaches the image and its surviving-grid fraction meets min_survival at x.
func (o *Optimizer) maxFieldPasses(x []float64) bool {
	status := o.maxFieldStatus(x)
	threshold := o.maxFieldRecoveryMinSurvival
	if threshold <= 0 {
		return status.chiefOK && status.survival > 0
	}
	return status.chiefOK && status.survival >= threshold-1e-12
}

type maxFieldStatusResult struct {
	survival float64
	chiefOK  bool
}

// maxFieldStatus measures the outermost field of every config at x: the
// minimum surviving-grid fraction over every evaluated wavelength, and whether
// each outermost field's chief ray reaches the image. A config whose outermost
// field grid cannot be built contributes 0; no fields at all returns survival
// 1 and chiefOK true (nothing to recover). With min_survival <= 0 the grid is
// not traced and only the chief ray is checked (survival stays 1).
func (o *Optimizer) maxFieldStatus(x []float64) maxFieldStatusResult {
	if len(o.configs) == 0 {
		return maxFieldStatusResult{survival: 1, chiefOK: true}
	}
	configSurfaces, tempGC, pupils, applyBuf := o.applyVariablesPooled(x)
	defer applyBuf.release()
	gc := effectiveGC(o.gc, tempGC)
	out := maxFieldStatusResult{survival: 1, chiefOK: true}
	checked := false
	for ci := range o.configs {
		cfg := &o.configs[ci]
		if len(cfg.fields) == 0 {
			continue
		}
		surfaces := configSurfaces[cfg.id]
		p := pupils[cfg.id]
		wls := evalWavelengths(cfg)
		if len(wls) == 0 {
			wls = []float64{effectiveReferenceWavelength(cfg.referenceWavelength)}
		}
		fi := o.outermostFieldIndex(cfg, surfaces, gc, wls[0])
		if fi < 0 {
			continue
		}
		angle := o.fieldSizingAngle(cfg, fi, surfaces, gc, wls[0])
		vig := cfg.fields[fi].Vignetting
		pupilZ := o.gridCentring(cfg, p, angle)
		needGrid := o.maxFieldRecoveryMinSurvival > 0
		for _, wl := range wls {
			checked = true
			if !o.chiefRayPasses(cfg, surfaces, angle, wl, pupilZ, gc) {
				out.chiefOK = false
				if !needGrid {
					continue
				}
			}
			if !needGrid {
				continue
			}
			points := dls.TraceFieldGridPointsWithTypeOptions(gc, surfaces, cfg.stopSurface,
				pupilZ, angle, []float64{0, 1}, wl, 1.0, o.numRays, o.gridRotation,
				o.gridWorkers(), p.dia, vig, types.GridPolar, types.TraceOptions{})
			if len(points) == 0 {
				dls.ReleaseGridPoints(points)
				out.survival = 0
				out.chiefOK = false
				continue
			}
			ok := 0
			for i := range points {
				if points[i].OK {
					ok++
				}
			}
			dls.ReleaseGridPoints(points)
			ratio := float64(ok) / float64(len(points))
			if ratio < out.survival {
				out.survival = ratio
			}
		}
	}
	if !checked {
		return maxFieldStatusResult{survival: 1, chiefOK: true}
	}
	return out
}

// chiefRayPasses traces the chief ray of one config field through the current
// geometry with the physical trace options.
func (o *Optimizer) chiefRayPasses(cfg *config, surfaces []types.Surface, angle, wavelength, pupilZ float64, gc *glass.Catalog) bool {
	path := dls.BuildPath(surfaces)
	engine := ray.NewEngine(gc, nil)
	dir := raymath.DirectionFromAngle(angle)
	origin := types.Vec3{Z: -100.0}
	origin.X, origin.Y = pupil.GridCentre(dir, pupilZ, -100.0)
	opts := types.TraceOptions{} // guards/recovery measure the physical trace
	r := types.Ray{
		Wavelength:            wavelength,
		Initial:               types.RayState{Origin: origin, Direction: dir},
		Path:                  path,
		Jones:                 types.NewCircularJones(true),
		AllowSurfaceCrossing:  opts.AllowSurfaceCrossing,
		ExemptApertureSurface: opts.ExemptApertureSurface,
	}
	result := engine.TraceRay(r, surfaces, false)
	return result.Error == "" && len(result.Surfaces) > 0
}

// outermostFieldIndex returns the field position with the largest absolute
// effective angle (the frozen angle for an image-height field). Ties keep the
// earlier field so the choice is deterministic.
func (o *Optimizer) outermostFieldIndex(cfg *config, surfaces []types.Surface, gc *glass.Catalog, wl float64) int {
	if cfg == nil || len(cfg.fields) == 0 {
		return -1
	}
	best := 0
	bestAbs := -1.0
	for i := range cfg.fields {
		angle := o.fieldSizingAngle(cfg, i, surfaces, gc, wl)
		a := math.Abs(angle)
		if a > bestAbs {
			bestAbs = a
			best = i
		}
	}
	return best
}
