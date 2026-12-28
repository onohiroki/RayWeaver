package main

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/onohiroki/rayweaver/internal/chief"
	"github.com/onohiroki/rayweaver/internal/optimize"
	"github.com/onohiroki/rayweaver/internal/paraxial"
	"github.com/onohiroki/rayweaver/internal/pupil"
	"github.com/onohiroki/rayweaver/internal/ray"
	"github.com/onohiroki/rayweaver/internal/seed"
	"github.com/onohiroki/rayweaver/internal/types"
)

// evaluateSeedPass repairs and gates one pass of one sample, then scores the
// survivors on the same chief-grid measurement `zoom` reports. Stage 0 fails
// geometry, stage 1 the first-order gates, stage 2 the ray trace, stage 3
// numerical, and stage 4 is a pass that survived.
//
// cfgs lists the configs (indices into ctx.configs) this pass judges. stage2
// means the second pass of a staged run: the geometry is the materialized stop
// with the cam solved on it, and the first config is not re-evaluated.
//
// beamEdgeJudged says the device already measured the glass edge at the beam
// footprint, so the CPU must not re-impose its rim edge: an auto aperture is
// sized 0.2 mm wider than the beam by convention, and making the rim that much
// larger is a mechanical choice, not something the beam needs. The seed ranks
// starts, so the beam's requirement is the one that counts.
//
// prepared says the caller already applied the repairs to x (the device
// pre-screen prepares every sample before it is screened). The repair is the
// expensive part of one sample — a curvature-scale search and, when the scale
// folds, a damped least squares — so it must not run twice; a second solve
// could also pick a different EFL branch and make the saved lens differ from
// the one the screen scored.
func evaluateSeedPass(opt *optimize.Optimizer, x []float64, ctx *seedContext, solved *solvedCam, beamEdgeJudged bool, cfgs []int, stage2 bool, dev *seedPassDevice, prepared bool, dbgIdx int) seedSampleResult {
	if !prepared {
		if ctx.paraxialRepair {
			ctx.repairParaxial(opt, x)
		}
		if ctx.thicknessRepair {
			ctx.repairThickness(opt, x)
		}
	}

	var geo map[string][]types.Surface
	stopID := 0
	if stage2 {
		g, id, why := ctx.pass2Surfaces(opt, x, solved)
		if why != "" {
			return seedSampleResult{stage: 2, reason: why, violation: 5}
		}
		geo, stopID = g, id
	} else {
		if !prepared {
			if ok, why := ctx.repairFirstPass(opt, x); !ok {
				return seedSampleResult{stage: 1, reason: why, violation: 5}
			}
		}
		geo, _ = opt.FinalConfigsScratch(x)
		if ctx.stopGap {
			id, err := ctx.firstPassStop(geo, ctx.pupilsAt(x))
			if err != nil {
				return seedSampleResult{stage: 2, reason: "stop:" + ctx.configs[ctx.passFirst].ID, violation: 5}
			}
			stopID = id
		}
		if solved != nil {
			// The device solved the zoom linkage; judge the gates on its layout
			// instead of solving again, so the CPU confirms the same geometry
			// the screen saw.
			for _, ci := range cfgs {
				id := ctx.configs[ci].ID
				if s := geo[id]; len(s) > 0 {
					solved.apply(id, s)
				}
			}
		}
	}

	// The virtual entrance pupil fixes the beam by construction, so the stop
	// repair (and the EPD gate) have nothing to solve there. A materialized stop
	// fixes it the same way.
	pm := ctx.pupilsAt(x)
	virtualPupil := pm.declared(ctx.configs[0].ID) || (stage2 && stopID > 0)

	// Stop repair: EPD is linear in the stop diameter for a fixed layout, so
	// one paraxial trace per config gives the exact scale factor. The loop is a
	// config-order walk, not a map walk, so a shared stop variable cannot make
	// the result depend on iteration order.
	changed := false
	for _, ci := range cfgs {
		cfg := &ctx.configs[ci]
		sv, ok := ctx.stopVars[cfg.ID]
		if !ok || virtualPupil {
			continue
		}
		target := ctx.epdTargets[cfg.ID]
		if target <= 0 {
			continue
		}
		surfaces := geo[cfg.ID]
		if len(surfaces) == 0 {
			continue
		}
		pr := paraxial.Compute(types.System{Surfaces: surfaces, StopSurface: cfg.StopSurface}, ctx.wavelength, ctx.gc, ctx.objectHeight, nil)
		d := stopDiameter(surfaces, cfg.StopSurface)
		if d <= 0 || pr.EntrancePupilDiameter <= 0 || math.IsNaN(pr.EntrancePupilDiameter) {
			continue
		}
		newD := d * target / pr.EntrancePupilDiameter * ctx.stopMargin
		if newD < sv.min {
			newD = sv.min
		}
		if newD > sv.max {
			newD = sv.max
		}
		if math.Abs(newD-d) > 1e-12 {
			x[sv.idx] = newD
			changed = true
		}
	}
	if changed {
		geo, _ = opt.FinalConfigsScratch(x)
		if stage2 {
			// The stop moves with the stop diameter, so the materialized layout
			// is stale after the repair. Rebuild it.
			g, id, why := ctx.pass2Surfaces(opt, x, solved)
			if why != "" {
				return seedSampleResult{stage: 2, reason: why, violation: 5}
			}
			geo, stopID = g, id
		}
	}

	if !ctx.singleConfigStop(geo, x) {
		return seedSampleResult{stage: 2, reason: "stop:" + ctx.configs[0].ID, violation: 5}
	}

	type cfgEval struct {
		cfg       *optimize.ConfigInput
		ci        int
		surfaces  []types.Surface
		sys       types.System
		fields    []types.FieldDef
		pupil     *types.ResolvedPupil
		rayGate   bool
		epdTarget float64
		deferEPD  bool
	}
	evals := make([]cfgEval, 0, len(cfgs))
	for _, ci := range cfgs {
		cfg := &ctx.configs[ci]
		surfaces := geo[cfg.ID]
		if len(surfaces) == 0 {
			return seedSampleResult{stage: 0, reason: "no_geometry:" + cfg.ID, violation: 10}
		}
		if g := ctx.gateGeometry(cfg.ID, surfaces); ctx.miss(g) {
			return seedSampleResult{stage: g.Stage, reason: g.Reason, violation: g.Violation}
		}
		// A materialized stop is the config's aperture: the grid must use it
		// instead of the document's virtual pupil.
		stop := cfg.StopSurface
		pupilModel := pm.For(cfg.ID)
		if stopID > 0 && (stage2 || ci == ctx.passFirst) {
			stop = stopID
			pupilModel = nil
		}
		sys := types.System{Surfaces: seedGridSurfaces(surfaces, stop), StopSurface: stop, Profile: ctx.profile}
		if prepared {
			// The confirmation already runs its samples on a worker pool; an inner
			// pool per grid puts a hundred goroutines on ten cores and costs ~5 %
			// in scheduler contention.
			sys.GridWorkers = 1
		}

		pr := paraxial.Compute(sys, ctx.wavelength, ctx.gc, ctx.objectHeight, nil)
		if g := ctx.gateParaxial(cfg.ID, pr, virtualPupil); ctx.miss(g) {
			return seedSampleResult{stage: g.Stage, reason: g.Reason, violation: g.Violation}
		}
		// Paraxial repair places the image plane on the paraxial focus by setting
		// the repair gap thickness to BFD. Reject if the focus is in front of the
		// image plane (BFD < gap) or the two do not match within tolerance.
		if ctx.paraxialRepair && ctx.repairGapSurface > 0 && cfg.ID == ctx.configID {
			gapT := 0.0
			for _, s := range surfaces {
				if s.ID == ctx.repairGapSurface {
					gapT = s.Thickness
					break
				}
			}
			bfd := pr.SecondPrincipalFocus
			if gapT > 0 {
				if math.IsNaN(bfd) || math.IsInf(bfd, 0) || bfd <= 0.2 {
					return seedSampleResult{stage: 1, reason: "focus:" + cfg.ID, violation: 10}
				}
				if bfd < gapT-1e-3 {
					return seedSampleResult{stage: 1, reason: "focus_front:" + cfg.ID, violation: floorMiss(gapT-bfd, math.Max(gapT, 1))}
				}
				if math.Abs(bfd-gapT) > math.Max(0.05, 1e-3*gapT) {
					return seedSampleResult{stage: 1, reason: "focus_mismatch:" + cfg.ID, violation: ratioMiss(math.Abs(bfd-gapT), math.Max(0.05, 1e-3*gapT))}
				}
			}
		}
		if g := ctx.gateIntermediateImage(cfg.ID, surfaces, pr.MarginalHeights); ctx.miss(g) {
			return seedSampleResult{stage: g.Stage, reason: g.Reason, violation: g.Violation}
		}
		e := cfgEval{
			cfg:      cfg,
			ci:       ci,
			surfaces: surfaces,
			sys:      sys,
			fields:   fieldDefsFromItems(cfg.Fields),
			pupil:    pupilModel,
			rayGate:  ctx.rayGate[cfg.ID],
		}
		// A stop-free system reports its EPD only once the chief grid has found
		// the pupil; that check stays here because it needs the ray stage.
		if t := ctx.epdTargets[cfg.ID]; t > 0 && !virtualPupil && pr.EntrancePupilDiameter <= 0 {
			e.deferEPD = true
			e.epdTarget = t
		}
		evals = append(evals, e)
	}

	inPass := func(id string) bool {
		for _, ci := range cfgs {
			if ctx.configs[ci].ID == id {
				return true
			}
		}
		return false
	}
	powersOf := func() []float64 {
		if !inPass(ctx.wideConfig) {
			return nil
		}
		if wide := geo[ctx.wideConfig]; len(wide) > 0 {
			return paraxial.ElementPowers(wide, ctx.wavelength, ctx.gc)
		}
		return nil
	}

	// A screen verdict is not a feasibility verdict. The device's height gate is
	// the EFL tolerance times screenHeightTolerance (three times the CPU's
	// allowance), its ray grid is coarser (25 rays against grid_rays plus
	// rings/spokes), and its kernel has no clear aperture and no stop clipping.
	// A sample it marks feasible is therefore measured here, on the CPU's grid,
	// and the pool holds only what this evaluator accepts — the same predicate
	// the CPU path applies. The device's own score is kept as a calibration
	// number (printed under RAYWEAVE_SEED_DEBUG), never as the seed's value.

	// The solver never sizes a clear aperture. In grid mode the edge is judged
	// at the beam footprint the grid reaches (below, from the trace that scores
	// the field), because an aperture is sized to the beam afterwards: the
	// element has to survive the beam's sagitta, not the document's nominal
	// diameter. The fan mode traces no grid, so it keeps the declared/prescribed
	// radius as the only available measurement.
	if !beamEdgeJudged && ctx.rays == "fan" {
		for ei := range evals {
			e := &evals[ei]
			stop := e.cfg.StopSurface
			if stage2 && stopID > 0 {
				stop = stopID
			}
			if g := ctx.gateEdge(e.cfg.ID, e.surfaces, stop); ctx.miss(g) {
				return seedSampleResult{stage: g.Stage, reason: g.Reason, violation: g.Violation}
			}
		}
	}

	powers := powersOf()
	score := 0.0
	maxSpot := 0.0
	if ctx.rays == "fan" {
		engine := ray.NewEngine(ctx.gc, nil)
		for ei := range evals {
			e := &evals[ei]
			if !e.rayGate {
				continue
			}
			idx := pupil.IndexByMaterial(engine, e.sys.Surfaces, ctx.wavelength)
			outer := seedOutermostField(e.fields)
			var chiefRays []types.ChiefRayResult
			for fi := range e.fields {
				spot, cr, why, ok := seedFanField(engine, e.sys, e.fields[fi], e.cfg.ID, e.pupil, ctx, idx, fi == outer)
				if !ok {
					return seedSampleResult{stage: 2, reason: fmt.Sprintf("fan:%s/%d:%s", e.cfg.ID, fi, why), violation: 5}
				}
				chiefRays = append(chiefRays, cr)
				if math.IsNaN(spot) || math.IsInf(spot, 0) {
					return seedSampleResult{stage: 3, reason: "numerical:" + e.cfg.ID, violation: 10}
				}
				w := ctx.fieldWeightOf(ei, fi)
				// The loss factor the device's score carries: a field that loses
				// rays must not score better for it (the lost rays are the ones
				// with the largest aberrations).
				score += e.cfg.Weight * w * (spot / seedSpotScale) * (spot / seedSpotScale)
				if spot > maxSpot {
					maxSpot = spot
				}
			}
			if e.deferEPD {
				pr := paraxial.Compute(e.sys, ctx.wavelength, ctx.gc, ctx.objectHeight, chiefRays)
				if math.Abs(pr.EntrancePupilDiameter-e.epdTarget) > ctx.epdTol*e.epdTarget {
					return seedSampleResult{stage: 2, reason: "epd:" + e.cfg.ID, violation: 5}
				}
			}
		}
	} else {
		for ei := range evals {
			e := &evals[ei]
			if !e.rayGate {
				continue
			}
			results := chief.DetermineChiefRaysGridMode(
				e.sys, e.fields, ctx.refSurface, ctx.coarseRays, ctx.gc, ctx.pol, ctx.wavelength,
				false, ctx.gridType, nil, nil, nil,
				e.pupil, ctx.numRings, ctx.numSpokes, ctx.rayDefinition,
			)
			if len(results) == 0 {
				return seedSampleResult{stage: 2, reason: "field_unreachable:" + e.cfg.ID, violation: 5}
			}
			dumpCPUGrid(e.cfg.ID, dbgIdx, e.fields, results)
			// The glass edge at the beam this grid reached. The heights come with
			// the trace (chief.Result.BeamHeights), so this is arithmetic; the
			// device screen measures the same number from its kernel's hmax, and
			// a sample without them (a grid mode the tracer could not fill)
			// falls back to the declared/prescribed radius.
			if !beamEdgeJudged {
				heights := seedBeamHeights(results)
				if heights == nil {
					stop := e.cfg.StopSurface
					if stage2 && stopID > 0 {
						stop = stopID
					}
					if g := ctx.gateEdge(e.cfg.ID, e.surfaces, stop); ctx.miss(g) {
						return seedSampleResult{stage: g.Stage, reason: g.Reason, violation: g.Violation}
					}
				} else if g := ctx.gateEdgeAtBeam(e.cfg.ID, seedEdgeSurfacesOf(e.sys.Surfaces), heights); ctx.miss(g) {
					return seedSampleResult{stage: g.Stage, reason: g.Reason, violation: g.Violation}
				}
			}
			// Rank the ray miss by survival: a sample that keeps most of a
			// field's pupil is a better near-miss than one that keeps none, and
			// the cascade descends on that distance.
			badRatio, badField := 1.0, -1
			fieldScore, fieldMax := 0.0, 0.0
			outer := seedOutermostField(e.fields)
			for fi, r := range results {
				if r.PrescribedTotal == 0 {
					return seedSampleResult{stage: 2, reason: "field_unreachable:" + e.cfg.ID, violation: 5}
				}
				ratio := float64(r.PrescribedTraced) / float64(r.PrescribedTotal)
				if ratio < badRatio {
					badRatio, badField = ratio, fi
				}
				// The field must be the one the document declares: the chief
				// solver returns the closest reachable field, and scoring that
				// would measure a different lens.
				if h := math.Hypot(r.ImageHeight.X, r.ImageHeight.Y); fi < len(e.fields) {
					if g := ctx.gateFieldImageHeight(e.cfg.ID, fi, e.fields[fi].ImageHeight, h, seedHeightTolerance); ctx.miss(g) {
						if os.Getenv("RAYWEAVE_SEED_DEBUG") != "" {
							errOut("seed-debug: cpu height %s/%d want %.3f got %.3f", e.cfg.ID, fi, e.fields[fi].ImageHeight, h)
						}
						return seedSampleResult{stage: g.Stage, reason: g.Reason, violation: g.Violation}
					}
					if fi == outer {
						if g := ctx.gateOutermostChief(e.cfg.ID, fi, e.fields[fi], r.ImageHeight, r.ChiefRayReached, r.FieldSolution.Resolved); ctx.miss(g) {
							if os.Getenv("RAYWEAVE_SEED_DEBUG") != "" {
								errOut("seed-debug: cpu outermost %s/%d reached=%v resolved=%v image=(%.3f,%.3f)", e.cfg.ID, fi, r.ChiefRayReached, r.FieldSolution.Resolved, r.ImageHeight.X, r.ImageHeight.Y)
							}
							return seedSampleResult{stage: g.Stage, reason: g.Reason, violation: g.Violation}
						}
					}
				}
				if os.Getenv("RAYWEAVE_SEED_DEBUG") != "" && ratio < 1 {
					errOut("seed-debug: %s field %d traced %d/%d", e.cfg.ID, fi, r.PrescribedTraced, r.PrescribedTotal)
				}
				if r.SpotStats == nil {
					// A field with no image point was lost. The outermost one is a
					// hard rejection: a start that cannot form the document's widest
					// field is not a candidate the later stages can use.
					if fi == outer {
						return seedSampleResult{stage: 2, reason: fmt.Sprintf("field_lost:%s/%d", e.cfg.ID, fi), violation: 5}
					}
					continue
				}
				spot := r.SpotStats.RMS_R
				if math.IsNaN(spot) || math.IsInf(spot, 0) {
					return seedSampleResult{stage: 3, reason: "numerical:" + e.cfg.ID, violation: 10}
				}
				w := ctx.fieldWeightOf(ei, fi)
				fieldScore += e.cfg.Weight * w * (spot / seedSpotScale) * (spot / seedSpotScale) * seedFieldLoss(ratio)
				if spot > fieldMax {
					fieldMax = spot
				}
			}
			if badRatio == 0 {
				return seedSampleResult{stage: 2, reason: fmt.Sprintf("rays:%s/%d", e.cfg.ID, badField), violation: 1}
			}
			// Pass 2 re-judges wide on the physical stop; gate only, no
			// double-counting of the pass-1 score.
			if !(stage2 && e.ci == ctx.passFirst) {
				score += fieldScore
				if fieldMax > maxSpot {
					maxSpot = fieldMax
				}
			}
			if e.deferEPD {
				chiefRays := make([]types.ChiefRayResult, 0, len(results))
				for _, r := range results {
					chiefRays = append(chiefRays, types.ChiefRayResult{
						FieldAngle:    r.FieldAngle,
						EntrancePupil: r.EntrancePupil,
						ImageHeight:   r.ImageHeight,
					})
				}
				pr := paraxial.Compute(e.sys, ctx.wavelength, ctx.gc, ctx.objectHeight, chiefRays)
				if math.Abs(pr.EntrancePupilDiameter-e.epdTarget) > ctx.epdTol*e.epdTarget {
					return seedSampleResult{stage: 2, reason: "epd:" + e.cfg.ID, violation: 5}
				}
			}
		}
	}
	if math.IsNaN(score) || math.IsInf(score, 0) {
		return seedSampleResult{stage: 3, reason: "numerical", violation: 10}
	}
	if dev != nil && os.Getenv("RAYWEAVE_SEED_DEBUG") != "" {
		// The calibration number for the screen's ray verdict: how far the
		// device's score sits from the CPU's on the same geometry.
		errOut("seed-debug: device-vs-cpu score %.1f / %.1f maxspot %.4f / %.4f",
			dev.score, score, dev.maxSpot, maxSpot)
	}
	desc := seed.NewDescriptorWithStop(powers, ctx.stopPatternGap(geo, stopID))
	if os.Getenv("RAYWEAVE_SEED_DEBUG") != "" && ctx.passFirst >= 0 {
		id := ctx.configs[ctx.passFirst].ID
		if geo, _ := opt.FinalConfigs(x); len(geo[id]) > 0 {
			pr := paraxial.Compute(types.System{Surfaces: geo[id]}, ctx.wavelength, ctx.gc, ctx.objectHeight, nil)
			errOut("seed-debug: cand efl=%.3f bfl=%.3f c1=%.6f fv=%.3f", pr.FocalLength, pr.SecondPrincipalFocus, geo[id][0].Curvature, x[ctx.focusVar])
			if ctx.newOpt != nil {
				if g2, _ := ctx.newOpt().FinalConfigs(x); len(g2[id]) > 0 {
					pr2 := paraxial.Compute(types.System{Surfaces: g2[id]}, ctx.wavelength, ctx.gc, ctx.objectHeight, nil)
					errOut("seed-debug: fresh efl=%.3f bfl=%.3f c1=%.6f n=%d", pr2.FocalLength, pr2.SecondPrincipalFocus, g2[id][0].Curvature, len(g2[id]))
				}
			}
			for _, ss := range geo[id] {
				errOut("seed-debug:   cand surf %d R=%.4f t=%.4f nd=%.5f d=%.4f pr=%.4f", ss.ID, ss.Radius(), ss.Thickness, ss.Material.ND, ss.Diameter, ss.ParaxialRadius)
			}
		}
	}
	return seedSampleResult{
		cand: seed.Candidate{
			// The batch reuses its input vector, so the candidate keeps its own
			// copy: the pool outlives the batch.
			X:          append([]float64(nil), x...),
			Score:      score,
			Descriptor: ctx.fingerprintVector(desc.Powers, geo),
			Pattern:    desc.Pattern,
			MaxSpot:    maxSpot,
		},
		stage: 4,
	}
}

// candidateSurfaces rebuilds a candidate's survey geometry for the handover:
// the staged pass converts the virtual pupil into a plane stop and solves the
// cam on it, so the saved document describes the lens that was scored and later
// stages open a physically stopped system.
func (c *seedContext) candidateSurfaces(opt *optimize.Optimizer, x []float64, cam *solvedCam) (map[string][]types.Surface, []types.Glass, int) {
	if c.passFirst >= 0 {
		if c.stopGap {
			geo, _ := opt.FinalConfigs(x)
			if id, err := c.firstPassStop(geo, c.pupilsAt(x)); err == nil {
				return geo, nil, id
			}
		}
		if geo, stopID, why := c.pass2Surfaces(opt, x, cam); why == "" {
			if os.Getenv("RAYWEAVE_SEED_DEBUG") != "" {
				id := c.configs[c.passFirst].ID
				if s := geo[id]; len(s) > 0 {
					pr := paraxial.Compute(types.System{Surfaces: s}, c.wavelength, c.gc, c.objectHeight, nil)
					errOut("seed-debug: save %s efl=%.3f bfl=%.3f c1=%.6f fv=%.3f", id, pr.FocalLength, pr.SecondPrincipalFocus, s[0].Curvature, x[c.focusVar])
					if c.newOpt != nil {
						if g2, _ := c.newOpt().FinalConfigs(x); len(g2[id]) > 0 {
							pr2 := paraxial.Compute(types.System{Surfaces: g2[id]}, c.wavelength, c.gc, c.objectHeight, nil)
							errOut("seed-debug: save-fresh efl=%.3f bfl=%.3f n=%d", pr2.FocalLength, pr2.SecondPrincipalFocus, len(g2[id]))
						}
					}
					var noStop []types.Surface
					for _, ss := range s {
						if ss.Role != "stop" {
							noStop = append(noStop, ss)
						}
					}
					pr3 := paraxial.Compute(types.System{Surfaces: noStop}, c.wavelength, c.gc, c.objectHeight, nil)
					errOut("seed-debug: save-nostop efl=%.3f n=%d", pr3.FocalLength, len(noStop))
					for _, ss := range s {
						errOut("seed-debug:   save surf %d R=%.4f t=%.4f nd=%.5f d=%.4f pr=%.4f", ss.ID, ss.Radius(), ss.Thickness, ss.Material.ND, ss.Diameter, ss.ParaxialRadius)
					}
				}
			}
			return geo, nil, stopID
		} else if os.Getenv("RAYWEAVE_SEED_DEBUG") != "" {
			errOut("seed-debug: candidate surfaces fell back: %s", why)
		}
	}
	geo, glasses := opt.FinalConfigs(x)
	if cam != nil {
		for id := range geo {
			cam.apply(id, geo[id])
		}
	}
	if c.stopEnabled && c.passFirst < 0 {
		// A single-config seed still hands over a real iris: the virtual pupil
		// is the same specification, and the stage after the seed should not
		// need `stop` to see a physical stop. The conversion is the same solver,
		// so the delivered beam is unchanged.
		if id, err := c.materializeStop(geo, c.pupilsAt(x), 0); err == nil {
			return geo, glasses, id
		}
	}
	if c.stopEnabled && c.passFirst >= 0 && !c.stopGap {
		// pass2Surfaces failed (cam or stop fit), but the wide layout can still
		// carry a physical stop so the saved document names and draws a real iris.
		if id, err := c.materializeStop(geo, c.pupilsAt(x), c.passFirst); err == nil {
			return geo, glasses, id
		}
	}
	return geo, glasses, 0
}

// applySeedStop writes the materialized stop into the document and rewrites
// chief.pupil to aperture_stop, so the saved file cannot describe both beams.
// chief.aperture (the brightness) is kept: the stop's solved diameter is the
// hardware that delivers it.
func applySeedStop(input *types.Input, stopID int) {
	if stopID <= 0 || input == nil {
		return
	}
	if input.Chief == nil {
		input.Chief = &types.ChiefInput{}
	}
	input.Chief.Pupil = &types.PupilConfig{
		Mode:        types.PupilModeApertureStop,
		StopSurface: stopID,
	}
	dropEntrancePupilVariables(input.Optimization)
}

// fieldWeightOf is the field's weight (1 when the document leaves it unset).
func (c *seedContext) fieldWeightOf(ci, fi int) float64 {
	if ci < len(c.fieldWeights) && fi < len(c.fieldWeights[ci]) && c.fieldWeights[ci][fi] > 0 {
		return c.fieldWeights[ci][fi]
	}
	return 1
}

// seedFieldLoss is the device screen's loss factor for one field: a field that
// loses rays is penalised in proportion (the lost rays are the most aberrated
// ones, so scoring only the survivors would flatter the sample). A field with no
// surviving ray never reaches here — the caller rejects it as `rays:`.
func seedFieldLoss(ratio float64) float64 {
	if ratio >= 1 {
		return 1
	}
	if ratio < 1e-3 {
		// A field with almost nothing left is the worst case, and the penalty
		// must stay monotone in the ratio (a dead field never reaches here: the
		// caller rejects it as `rays:`).
		ratio = 1e-3
	}
	return 1 / ratio
}

// seedGridSurfaces drops every clear diameter except the physical stop's: the
// seed never clips a ray on a diameter, so its grid must see the beam a shape
// carries, not the rims a previous fit or handover wrote. This includes the
// air surfaces, whose diameters a saved seed carries: a saved document is a
// valid seed input, and its own frame must not clip the field the seed then
// measures. A physical stop keeps its diameter, because that is the aperture
// the document declares.
func seedGridSurfaces(surfaces []types.Surface, stop int) []types.Surface {
	out := make([]types.Surface, len(surfaces))
	copy(out, surfaces)
	for i := range out {
		if out[i].ID != stop {
			out[i].Diameter = 0
		}
	}
	return out
}

// mergeSeedPasses folds a second pass into the first. A sample that failed
// either pass keeps that pass's verdict; a survivor carries the summed score.
// The family pattern comes from the second pass when it has one: only that pass
// sees the materialized stop, so only it knows where the iris sits.
func mergeSeedPasses(r1, r2 seedSampleResult) seedSampleResult {
	if r1.stage < 4 {
		return r1
	}
	if r2.stage < 4 {
		return r2
	}
	score, maxSpot := seedPassScore(r1, r2)
	r1.cand.Score = score
	r1.cand.MaxSpot = maxSpot
	if r2.cand.Pattern != "" && strings.ContainsRune(r2.cand.Pattern, 'S') {
		r1.cand.Pattern = r2.cand.Pattern
	}
	return r1
}

// singleConfigStop is the stop materialization the save will perform. A
// single-config seed scores with the virtual pupil (the same beam by
// construction), but the document it writes carries a real stop; a sample whose
// pupil cannot be made physical — no air gap, the pupil inside the glass — must
// be rejected here rather than saved as a pupil the next stage cannot use.
func (c *seedContext) singleConfigStop(geo map[string][]types.Surface, x []float64) bool {
	if !c.stopEnabled || c.passFirst >= 0 {
		return true
	}
	probe := make(map[string][]types.Surface, len(geo))
	for id, s := range geo {
		probe[id] = append([]types.Surface{}, s...)
	}
	_, err := c.materializeStop(probe, c.pupilsAt(x), 0)
	return err == nil
}

// stopPatternGap is the number of elements in front of the stop — where
// PatternWithStop inserts the S — or -1 when this pass has no stop. The
// materialized stop is the authority; before it exists (the first pass draws
// the lens without it), a named host surface gives the same answer, because the
// stop is inserted in the gap after that surface and no element changes.
func (c *seedContext) stopPatternGap(geo map[string][]types.Surface, stopID int) int {
	if c.wideConfig == "" {
		return -1
	}
	surfaces := geo[c.wideConfig]
	if stopID > 0 {
		return paraxial.ElementCountBefore(surfaces, stopID)
	}
	if c.stopEnabled && c.stopHost > 0 {
		return paraxial.ElementCountBefore(surfaces, c.stopHost)
	}
	return -1
}

// evaluateFullSeed runs every pass of one sample on the CPU and folds the
// result. It is the reference path the cascade polish and the kept-seed
// confirmation use, so a staged run judges a seed exactly as the batch did.
//
// prepared says x already carries the seed's repairs (a candidate's vector does;
// the polish's scattered vector does not). Re-running the first-order repair on
// an already-repaired candidate is not idempotent enough: it can move the
// curvatures off the ones the cam was solved with, and the kept seed then fails
// the rear position's EFL gate it had just passed.
func evaluateFullSeed(newOpt func() *optimize.Optimizer, x []float64, ctx *seedContext, solved *solvedCam, beamEdgeJudged, prepared bool) seedSampleResult {
	cfgs := make([]int, 0, len(ctx.configs))
	if ctx.passFirst >= 0 {
		cfgs = append(cfgs, ctx.passFirst)
	} else {
		for i := range ctx.configs {
			cfgs = append(cfgs, i)
		}
	}
	r := evaluateSeedPass(newOpt(), x, ctx, solved, beamEdgeJudged, cfgs, false, nil, prepared, -1)
	if ctx.passFirst < 0 || r.stage < 4 {
		return r
	}
	// Re-evaluate the wide (passFirst) on the physical stop too: a stop that
	// fits the virtual pupil can clip the wide corner once materialized. Its
	// gates count, its score does not (pass 1 already scored it).
	pass2Cfgs := make([]int, 0, len(ctx.passRest)+1)
	pass2Cfgs = append(pass2Cfgs, ctx.passFirst)
	pass2Cfgs = append(pass2Cfgs, ctx.passRest...)
	r2 := evaluateSeedPass(newOpt(), x, ctx, solved, beamEdgeJudged, pass2Cfgs, true, nil, prepared, -1)
	return mergeSeedPasses(r, r2)
}

// mergeSolved combines the passes' cam solutions for one sample.
func mergeSolved(a, b *solvedCam) *solvedCam {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	out := &solvedCam{
		cam:   make(map[string][]int, len(a.cam)+len(b.cam)),
		thick: make(map[string][]float64, len(a.thick)+len(b.thick)),
		ids:   make(map[string][]int, len(a.ids)+len(b.ids)),
	}
	for id, idx := range a.cam {
		out.cam[id] = idx
		out.thick[id] = a.thick[id]
		out.ids[id] = a.ids[id]
	}
	for id, idx := range b.cam {
		out.cam[id] = idx
		out.thick[id] = b.thick[id]
		out.ids[id] = b.ids[id]
	}
	return out
}

// dumpCPUGrid writes the CPU's own grid numbers for one sample's fields when
// RAYWEAVE_SEED_GRID_DUMP is set: the same sums, count and angle the device
// reports, so a field verdict that disagrees can be traced to the rays, the
// angle or the centroid's weighting rather than guessed at.
func dumpCPUGrid(cfgID string, index int, fields []types.FieldDef, results []chief.Result) {
	if index < 0 || os.Getenv("RAYWEAVE_SEED_GRID_DUMP") == "" {
		return
	}
	rays := os.Getenv("RAYWEAVE_SEED_GRID_RAYS")
	for fi := range results {
		r := &results[fi]
		var sx, sy float64
		n := 0
		for _, gp := range r.GridPoints {
			if gp.ImageX == nil || gp.ImageY == nil {
				continue
			}
			sx += *gp.ImageX
			sy += *gp.ImageY
			n++
		}
		want := 0.0
		if fi < len(fields) {
			want = fields[fi].ImageHeight
		}
		var hv []string
		for q := range r.BeamHeights {
			if q >= 11 {
				hv = append(hv, fmt.Sprintf("%d:%.4f", q, r.BeamHeights[q]))
			}
		}
		errOut("seed-grid-cpu idx=%d cfg=%s field=%d want=%.5f cent=(%.6f,%.6f) n=%d traced=%d angle=%.6f resolved=%v h=%s",
			index, cfgID, fi, want, r.ImageHeight.X, r.ImageHeight.Y, n, r.PrescribedTraced, r.FieldAngle, r.FieldSolution.Resolved, strings.Join(hv, ","))
		if rays == "" || !seedIndexListed(rays, index) {
			continue
		}
		for gi, gp := range r.GridPoints {
			if gp.ImageX == nil || gp.ImageY == nil {
				continue
			}
			errOut("seed-ray-cpu idx=%d field=%d n=%d px=%.6f py=%.6f ix=%.7f iy=%.7f w=%.6f",
				index, fi, gi, gp.PupilX, gp.PupilY, *gp.ImageX, *gp.ImageY, gp.Intensity)
		}
	}
}

// seedIndexListed reports whether one comma-separated sample index list names
// index.
func seedIndexListed(list string, index int) bool {
	if strings.TrimSpace(list) == "all" {
		return true
	}
	for _, part := range strings.Split(list, ",") {
		if v, err := strconv.Atoi(strings.TrimSpace(part)); err == nil && v == index {
			return true
		}
	}
	return false
}
