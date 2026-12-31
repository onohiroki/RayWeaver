package optimize

import (
	"math"

	"github.com/onohiroki/rayweaver/internal/constraint"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/types"
)

const (
	// DefaultSurfaceGapMargin is the default minimum axial separation (mm) the
	// optimisation search enforces at every glass edge and element-to-element
	// rim. It is deliberately a small positive floor: large enough that a rear
	// surface cannot cross its front surface and reverse the ray direction,
	// small enough not to impose a mechanical wall on a lens that did not ask
	// for one. optimization.surface_gap_margin overrides it (0 disables).
	DefaultSurfaceGapMargin = 0.01
	// DefaultSurfaceGapWeight is the merit weight of the geometry-only surface
	// gap barrier. It is a direct residual weight (not an augmented
	// constraint): the penalty is zero above the margin, so an already
	// separated design pays nothing and its merit gradient is unchanged.
	DefaultSurfaceGapWeight = 1e4
	// surfaceGapViolationTol absorbs floating-point noise in the final audit.
	surfaceGapViolationTol = 1e-6
)

// SetSurfaceGapOptions overrides the implicit search-time surface-gap margin
// and weight. A non-positive margin disables the barrier (the final audit
// still reports a crossed geometry as a violation); a non-positive weight
// keeps the current/default weight.
func (o *Optimizer) SetSurfaceGapOptions(margin, weight float64) {
	if margin < 0 {
		margin = 0
	}
	o.surfaceGapMargin = margin
	if weight > 0 {
		o.surfaceGapWeight = weight
	} else if o.surfaceGapWeight <= 0 {
		o.surfaceGapWeight = DefaultSurfaceGapWeight
	}
}

// surfaceGapParamAffectsGeometry reports whether a variable parameter can
// change the separation of adjacent surfaces (or the rim at which it is
// measured). Refractive indices, for example, do not, so a lens whose only
// variables are nd/vd does not pay for a gap barrier whose value cannot move.
func surfaceGapParamAffectsGeometry(param string) bool {
	switch param {
	case "curvature", "radius", "thickness", "diameter", "conic", "power",
		"entrance_pupil_diameter":
		return true
	}
	_, ok := AsphereCoefIndex(param)
	return ok
}

func variablesAffectSurfaceGap(variables []Variable, linked []LinkedVariable) bool {
	for i := range variables {
		v := &variables[i]
		if v.IsShared {
			for _, b := range v.Bindings {
				if surfaceGapParamAffectsGeometry(b.Param) {
					return true
				}
			}
			if surfaceGapParamAffectsGeometry(v.Param) {
				return true
			}
			continue
		}
		if surfaceGapParamAffectsGeometry(v.Param) {
			return true
		}
	}
	for i := range linked {
		if surfaceGapParamAffectsGeometry(linked[i].Param) {
			return true
		}
	}
	return false
}

// surfaceGapBarrierActive reports whether the implicit geometry barrier should
// contribute to search evaluations. A fixed system cannot be repaired by
// optimisation, so only variables / in-run solves that can change a gap pay
// for the barrier; the end-of-run physical audit always runs.
func (o *Optimizer) surfaceGapBarrierActive() bool {
	return o != nil && o.surfaceGapActive && o.surfaceGapMargin > 0 && o.surfaceGapWeight > 0
}

// configSurfaceGapResiduals returns one least-squares residual per adjacent
// pair for the current geometry: sqrt(weight) * max(0, margin - gap). Pairs
// already separated at or above the margin contribute exactly zero, so a
// valid design's merit and residual vector are unchanged in value (the zero
// rows keep the finite-difference Jacobian dimension stable). The measurement
// is geometry-only (constraint.SurfaceGapBetween), independent of the
// crossing trace relaxation.
func (o *Optimizer) configSurfaceGapResiduals(cfg *config, surfaces []types.Surface, gc *glass.Catalog, epd float64) []float64 {
	if !o.surfaceGapBarrierActive() {
		return nil
	}
	// A fit-managed surface's computed aperture is cleared on every solver
	// evaluation copy so trace clipping ignores the stale report; the gap
	// barrier still measures against the physical rim the document last fitted
	// (restored from the config's base surface) rather than falling back to a
	// possibly much wider pupil and inventing an artificial crossing.
	gapSurfaces := gapEvaluationSurfaces(cfg, surfaces)
	pairs := constraint.SurfaceGapPairs(gapSurfaces)
	if len(pairs) == 0 {
		return nil
	}
	w := math.Sqrt(o.surfaceGapWeight)
	out := make([]float64, 0, len(pairs))
	stopSurface := 0
	if cfg != nil {
		stopSurface = cfg.stopSurface
	}
	for _, p := range pairs {
		g, ok := constraint.SurfaceGapBetween(gapSurfaces, p.Front, p.Back, p.Kind, gc, stopSurface, epd, 0)
		var d float64
		if ok {
			d = o.surfaceGapMargin - g.Gap
			if d < 0 {
				d = 0
			}
		}
		out = append(out, w*d)
	}
	return out
}

// configSurfaceGapPenalty is the squared sum of configSurfaceGapResiduals.
func (o *Optimizer) configSurfaceGapPenalty(cfg *config, surfaces []types.Surface, gc *glass.Catalog, epd float64) float64 {
	sum := 0.0
	for _, r := range o.configSurfaceGapResiduals(cfg, surfaces, gc, epd) {
		sum += r * r
	}
	return sum
}

// gapEvaluationSurfaces restores the base config's fit-computed clear
// diameters onto an evaluation copy for gap measurement only. applyVariables
// deliberately clears them so solver traces ignore the stale report; the
// geometry audit still needs the physical rim rather than a wider beam radius.
func gapEvaluationSurfaces(cfg *config, surfaces []types.Surface) []types.Surface {
	if cfg == nil {
		return surfaces
	}
	need := false
	for i := range surfaces {
		s := &surfaces[i]
		if s.Diameter > 0 || s.ComputedDiameter > 0 {
			continue
		}
		for j := range cfg.surfaces {
			b := &cfg.surfaces[j]
			if b.ID == s.ID && b.Diameter <= 0 && b.ComputedDiameter > 0 {
				need = true
				break
			}
		}
		if need {
			break
		}
	}
	if !need {
		return surfaces
	}
	out := append([]types.Surface(nil), surfaces...)
	for i := range out {
		s := &out[i]
		if s.Diameter > 0 || s.ComputedDiameter > 0 {
			continue
		}
		for j := range cfg.surfaces {
			b := &cfg.surfaces[j]
			if b.ID == s.ID && b.Diameter <= 0 {
				s.ComputedDiameter = b.ComputedDiameter
				break
			}
		}
	}
	return out
}

// SurfaceSeparation audits physical axial separation at x. It measures the
// geometry-only minimum over each adjacent pair's rim/beam profile and reports
// every pair below the configured Margin; Violations is empty when the design
// is physically separated. This is the end-of-run gate (and escape's
// feasibility check), independent of the crossing search relaxation.
func (o *Optimizer) SurfaceSeparation(x []float64) *types.SurfaceSeparationResult {
	configSurfaces, tempGC, pupils, applyBuf := o.applyVariablesPooled(x)
	defer applyBuf.release()
	gc := effectiveGC(o.gc, tempGC)
	margin := o.surfaceGapMargin
	if margin < 0 {
		margin = 0
	}
	res := &types.SurfaceSeparationResult{Margin: margin}
	minGap := math.Inf(1)
	hasGap := false
	for ci := range o.configs {
		cfg := &o.configs[ci]
		surfaces := gapEvaluationSurfaces(cfg, configSurfaces[cfg.id])
		p := pupils[cfg.id]
		for _, g := range constraint.SurfaceGaps(surfaces, gc, cfg.stopSurface, p.dia) {
			hasGap = true
			if g.Gap < minGap {
				minGap = g.Gap
			}
			if margin > 0 && g.Gap < margin-surfaceGapViolationTol {
				res.Violations = append(res.Violations, types.SurfaceGapViolation{
					Config:      cfg.id,
					Surface:     g.Front,
					BackSurface: g.Back,
					Kind:        string(g.Kind),
					Gap:         g.Gap,
					Required:    margin,
				})
			}
		}
	}
	if hasGap {
		res.MinGap = minGap
	}
	return res
}

// SurfaceGapViolations is the list form of SurfaceSeparation used by the
// escape/PSO feasibility validators.
func (o *Optimizer) SurfaceGapViolations(x []float64) []types.SurfaceGapViolation {
	return o.SurfaceSeparation(x).Violations
}

// surfaceGapDeficit returns the sum of squared shortfalls (margin - gap)^2
// over every adjacent pair at x, and whether the system has any pair to audit.
func (o *Optimizer) surfaceGapDeficit(x []float64) (float64, bool) {
	configSurfaces, tempGC, pupils, applyBuf := o.applyVariablesPooled(x)
	defer applyBuf.release()
	gc := effectiveGC(o.gc, tempGC)
	margin := o.surfaceGapMargin
	if margin <= 0 {
		return 0, false
	}
	total := 0.0
	has := false
	for ci := range o.configs {
		cfg := &o.configs[ci]
		surfaces := gapEvaluationSurfaces(cfg, configSurfaces[cfg.id])
		p := pupils[cfg.id]
		for _, g := range constraint.SurfaceGaps(surfaces, gc, cfg.stopSurface, p.dia) {
			has = true
			if d := margin - g.Gap; d > 0 {
				total += d * d
			}
		}
	}
	return total, has
}

// repairSurfaceSeparation runs a local geometry-only projected descent on the
// total squared gap shortfall, inside the declared variable bounds, until
// every adjacent pair clears the margin or no local move improves it. It does
// not trace rays; all merit/constraint solves are applied by applyVariables
// exactly as in search. Returns the repaired x, the iterations attempted, and
// whether a separated point was found. On failure x is returned unchanged.
func (o *Optimizer) repairSurfaceSeparation(x []float64) ([]float64, int, bool) {
	if o.surfaceGapMargin <= 0 || len(x) != len(o.variables) {
		return x, 0, true
	}
	f0, has := o.surfaceGapDeficit(x)
	if !has || f0 <= 0 {
		return x, 0, true
	}
	free := make([]int, 0, len(o.variables))
	for i := range o.variables {
		lo, hi := o.variableBounds(i)
		if hi-lo > 1e-12 {
			free = append(free, i)
		}
	}
	if len(free) == 0 {
		return x, 0, false
	}
	const (
		maxSteps   = 32
		maxTrust   = 0.1
		minTrust   = 1e-4
		improveTol = 1e-14
		lineTries  = 4
	)
	cur := append([]float64(nil), x...)
	trust := maxTrust
	steps := 0
	for iter := 0; iter < maxSteps; iter++ {
		steps++
		bestCand := []float64(nil)
		bestScore := f0
		for attempt := 0; attempt < lineTries; attempt++ {
			grad := make([]float64, len(free))
			normSq := 0.0
			for k, vi := range free {
				lo, hi := o.variableBounds(vi)
				span := hi - lo
				if span <= 0 {
					continue
				}
				bestImp := 0.0
				bestVal := cur[vi]
				for _, sign := range []float64{1, -1} {
					val := clampVar(cur[vi]+sign*trust*span, lo, hi)
					if math.Abs(val-cur[vi]) <= 1e-15*math.Max(1, span) {
						continue
					}
					cand := append([]float64(nil), cur...)
					cand[vi] = val
					fc, ok := o.surfaceGapDeficit(cand)
					if !ok {
						continue
					}
					imp := f0 - fc
					if imp > bestImp {
						bestImp = imp
						bestVal = val
						if fc < bestScore {
							bestScore = fc
							bestCand = cand
						}
					}
				}
				if bestImp > improveTol {
					grad[k] = math.Copysign(bestImp, bestVal-cur[vi])
					normSq += grad[k] * grad[k]
				}
			}
			// Combined direction over all coordinates that improved alone.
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
					fc, ok := o.surfaceGapDeficit(combined)
					if ok && fc < bestScore {
						bestScore = fc
						bestCand = combined
					}
				}
			}
			if bestCand != nil && bestScore < f0-improveTol*math.Max(1, f0) {
				break
			}
			bestCand = nil
			trust *= 0.5
			if trust < minTrust {
				break
			}
		}
		if bestCand != nil && bestScore < f0-improveTol*math.Max(1, f0) {
			cur = bestCand
			f0 = bestScore
			if f0 <= 0 {
				return cur, steps, true
			}
			continue
		}
		if trust <= minTrust {
			break
		}
	}
	if f0 <= 0 {
		return cur, steps, true
	}
	return x, steps, false
}
