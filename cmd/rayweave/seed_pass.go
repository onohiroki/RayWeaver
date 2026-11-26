package main

import (
	"fmt"
	"math"

	"github.com/hiroki/rayweaver/internal/cam"
	"github.com/hiroki/rayweaver/internal/dls"
	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/optimize"
	"github.com/hiroki/rayweaver/internal/paraxial"
	"github.com/hiroki/rayweaver/internal/stop"
	"github.com/hiroki/rayweaver/internal/surface"
	"github.com/hiroki/rayweaver/internal/types"
)

// The two-pass evaluation lives here: resolving the pass from the document,
// the closing-curvature solve that puts every wide sample on its EFL target,
// the virtual-pupil to plane-stop conversion, and the cam solve the second pass
// runs on the converted layout.
//
// The split is what makes a zoom search tractable: the wide end decides the
// shape, and the other positions are derived from it instead of being sampled
// as extra dimensions.

// resolveSeedPass fills the staged-evaluation fields of the context and
// validates the request against the resolved configs and variables. It is a
// no-op when optimization.seed.pass is absent.
func resolveSeedPass(sc types.SeedConfig, input *types.Input, configs []optimize.ConfigInput, vars []dls.VariableInfo, gc *glass.Catalog, ctx *seedContext) error {
	ctx.passFirst = -1
	ctx.closeCurv = -1
	ctx.confirmKeep = sc.ConfirmKeep
	if sc.Pass == nil {
		return nil
	}
	if sc.Pass.First == "" {
		return fmt.Errorf("optimization.seed.pass.first is required (the config the first pass evaluates)")
	}
	if len(configs) < 2 {
		return fmt.Errorf("optimization.seed.pass needs at least two active configs (got %d)", len(configs))
	}
	first := -1
	for i := range configs {
		if configs[i].ID == sc.Pass.First {
			first = i
			break
		}
	}
	if first < 0 {
		return fmt.Errorf("optimization.seed.pass.first %q is not an active config", sc.Pass.First)
	}
	ctx.passFirst = first
	for i := range configs {
		if i != first {
			ctx.passRest = append(ctx.passRest, i)
		}
	}
	if sc.Rays != "grid" {
		return fmt.Errorf("optimization.seed.pass needs rays: grid (got %q: a 3-ray fan cannot measure a pupil fraction)", sc.Rays)
	}
	// The first pass owns its own airspaces, so the cam must not solve them:
	// its EFL comes from the closing curvature, and its layout from the draw.
	camTargets, camOpts, err := seedCamSetup(input, gc)
	if err != nil {
		return err
	}
	ctx.camTargets = camTargets
	ctx.camOpts = camOpts
	ctx.camConfigs = make(map[string]bool, len(camTargets))
	for id := range camTargets {
		ctx.camConfigs[id] = true
	}
	if ctx.camConfigs[configs[first].ID] {
		return fmt.Errorf("optimization.seed.pass.first %q is a cam target; the first pass's airspaces are sampled, not solved (drop it from cam.targets)", configs[first].ID)
	}
	if ctx.eflTargets[configs[first].ID] <= 0 {
		return fmt.Errorf("optimization.seed.pass.first %q needs an EFL target (an efl constraint) so the closing curvature has something to solve", configs[first].ID)
	}
	if sc.ParaxialRepair != nil && sc.ParaxialRepair.Enabled {
		return fmt.Errorf("optimization.seed.pass and paraxial_repair both own the first order; use one")
	}
	ctx.throughputGate = sc.MinThroughput > 0

	stopCfg := types.SeedPassStopConfig{}
	if sc.Pass.Stop != nil {
		stopCfg = *sc.Pass.Stop
	}
	ctx.stopAnchor = stop.Anchor(stopCfg.Anchor)
	ctx.stopHost = stopCfg.Surface
	if ctx.stopAnchor == "" {
		ctx.stopAnchor = stop.Rear
	}
	pm := ctx.pupilModelAt(ctx.initial)
	fp := pm.For(configs[first].ID)
	if fp != nil && pm.Mode == "virtual_entrance_pupil" && fp.Diameter > 0 {
		ctx.stopEnabled = stopCfg.Materialize == nil || *stopCfg.Materialize
	} else if stopCfg.Materialize != nil && *stopCfg.Materialize {
		return fmt.Errorf("optimization.seed.pass.stop.materialize needs a virtual entrance pupil on %q", configs[first].ID)
	}
	if ctx.stopEnabled && input.Chief != nil && input.Chief.StopSurface != 0 {
		return fmt.Errorf("optimization.seed.pass.stop.materialize needs chief.stop_surface unset (the document already has a physical stop)")
	}

	// The closing surface: an explicit ID, else the last surface of the first
	// pass that carries an active curvature variable. Without one the EFL would
	// be random and the first pass would reject almost every sample.
	closeSurface := sc.Pass.CloseCurvature
	if closeSurface <= 0 {
		for si := range configs[first].Surfaces {
			id := configs[first].Surfaces[si].ID
			if _, _, _, ok := seedCurvatureVariable(input.Optimization, id); ok {
				closeSurface = id
			}
		}
		if closeSurface <= 0 {
			return fmt.Errorf("optimization.seed.pass.close_curvature: no active curvature variable to solve the first pass's EFL (declare one, or set close_curvature)")
		}
	}
	name, lo, hi, ok := seedCurvatureVariable(input.Optimization, closeSurface)
	if !ok || hi <= lo {
		return fmt.Errorf("optimization.seed.pass.close_curvature %d has no active curvature variable", closeSurface)
	}
	for i := range vars {
		if vars[i].Name == name && vars[i].Param == "curvature" && vars[i].Max > vars[i].Min {
			ctx.closeCurv = i
			break
		}
	}
	if ctx.closeCurv < 0 {
		return fmt.Errorf("optimization.seed.pass.close_curvature: surface %d's curvature variable %q is pinned", closeSurface, name)
	}
	ctx.closeMin, ctx.closeMax = vars[ctx.closeCurv].Min, vars[ctx.closeCurv].Max
	return nil
}

// seedCurvatureVariable finds the document variable that drives one surface's
// curvature, in the three spellings the commands accept (shared bindings, local
// variables, and a single-config document's variables).
func seedCurvatureVariable(oc *types.OptimizationConfig, surface int) (name string, min, max float64, ok bool) {
	if oc == nil || surface <= 0 {
		return "", 0, 0, false
	}
	matches := func(param string, id int) bool {
		return param == "curvature" && id == surface
	}
	for i := range oc.SharedVariables {
		sv := &oc.SharedVariables[i]
		if !sv.Active {
			continue
		}
		for _, b := range sv.Bindings {
			if matches(b.Param, b.ID) {
				return sv.Name, sv.Min, sv.Max, true
			}
		}
	}
	for i := range oc.LocalVariables {
		lv := &oc.LocalVariables[i]
		if !lv.Active || lv.Target.Type != "surface" {
			continue
		}
		if matches(lv.Target.Param, lv.Target.ID) {
			return lv.Name, lv.Min, lv.Max, true
		}
	}
	for i := range oc.Variables {
		v := &oc.Variables[i]
		if !v.Active || v.Target.Type != "surface" {
			continue
		}
		if matches(v.Target.Param, v.Target.ID) {
			return v.Name, v.Min, v.Max, true
		}
	}
	return "", 0, 0, false
}

// seedCamSetup resolves the cam options and targets the same way
// setUpCamCoupling does, without exiting: the second pass solves the cam
// explicitly on the materialized layout, so it needs the resolved options
// rather than the optimizer's coupling.
func seedCamSetup(input *types.Input, gc *glass.Catalog) (map[string]float64, cam.Options, error) {
	targets := make(map[string]float64)
	if input.Cam == nil {
		return targets, cam.Options{}, nil
	}
	for _, t := range input.Cam.Targets {
		if t.EFL > 0 {
			targets[t.Config] = t.EFL
		}
	}
	if len(targets) == 0 || len(input.Cam.Surfaces) == 0 {
		return targets, cam.Options{}, nil
	}
	var refSurfaces []types.Surface
	for i := range input.Configs {
		if input.Configs[i].Active && len(input.Configs[i].Surfaces) > 0 {
			refSurfaces = append([]types.Surface{}, input.Configs[i].Surfaces...)
			break
		}
	}
	if len(refSurfaces) == 0 {
		return nil, cam.Options{}, fmt.Errorf("needs an active config with surfaces")
	}
	surface.Precompute(refSurfaces)
	imagePlane := input.Cam.ImagePlane
	if imagePlane <= 0 && input.Chief != nil {
		imagePlane = input.Chief.ReferenceSurface
	}
	if imagePlane <= 0 {
		imagePlane = refSurfaces[len(refSurfaces)-1].ID
	}
	imagePlaneZ := input.Cam.ImagePlaneZ
	if imagePlaneZ <= 0 {
		for i := range refSurfaces {
			if refSurfaces[i].ID == imagePlane {
				imagePlaneZ = refSurfaces[i].PhysicalZ
				break
			}
		}
	}
	if imagePlaneZ <= 0 {
		return nil, cam.Options{}, fmt.Errorf("cannot resolve the image plane Z (image plane %d)", imagePlane)
	}
	hold := true
	if input.Cam.HoldImagePlane != nil {
		hold = *input.Cam.HoldImagePlane
	}
	wavelength := types.DefaultWavelength
	if input.Chief != nil && input.Chief.ReferenceWavelength > 0 {
		wavelength = input.Chief.ReferenceWavelength
	}
	return targets, cam.Options{
		Surfaces:       input.Cam.Surfaces,
		ImagePlane:     imagePlane,
		ImagePlaneZ:    imagePlaneZ,
		HoldImagePlane: hold,
		Wavelength:     wavelength,
		MaxIterations:  input.Cam.MaxIterations,
		Tolerance:      input.Cam.Tolerance,
		MotionWeight:   input.Cam.MotionWeight,
		MinAirspace:    input.Cam.MinAirspace,
		MaxAirspace:    input.Cam.MaxAirspace,
	}, nil
}

// solveClosingCurvature drives the closing surface's curvature until the first
// config's paraxial EFL magnitude is its target. Every sample then reaches the
// target focal length, so the first pass is decided by the beam and the glass,
// not by a random power error.
//
// The solve is a secant on one variable, clamped to the variable's bounds. A
// sample that cannot reach the target inside the bounds keeps the better
// clamped value and is caught by the ordinary EFL gate.
func (c *seedContext) solveClosingCurvature(opt *optimize.Optimizer, x []float64) {
	if c.closeCurv < 0 || c.passFirst < 0 {
		return
	}
	id := c.configs[c.passFirst].ID
	target := c.eflTargets[id] * c.eflSign[id]
	if target == 0 {
		return
	}
	lo, hi := c.closeMin, c.closeMax
	clamp := func(v float64) float64 {
		if v < lo {
			return lo
		}
		if v > hi {
			return hi
		}
		return v
	}
	eflAt := func(v float64) (float64, bool) {
		x[c.closeCurv] = v
		geo, _ := opt.FinalConfigs(x)
		s := geo[id]
		if len(s) == 0 {
			return 0, false
		}
		pr := paraxial.Compute(types.System{Surfaces: s, StopSurface: c.stopSurfaceOf(id)}, c.wavelength, c.gc, c.objectHeight, nil)
		if math.IsNaN(pr.FocalLength) || math.IsInf(pr.FocalLength, 0) {
			return 0, false
		}
		// The signed EFL, so the solve cannot land on the diverging branch that
		// has the right magnitude.
		return pr.FocalLength, true
	}
	v0 := x[c.closeCurv]
	f0, ok := eflAt(v0)
	if !ok {
		return
	}
	step := 1e-3 * (hi - lo)
	if step <= 0 {
		step = 1e-4
	}
	v1 := clamp(v0 + step)
	f1, ok := eflAt(v1)
	if !ok {
		x[c.closeCurv] = v0
		return
	}
	bestV, bestR := v0, math.Abs(f0-target)
	if r := math.Abs(f1 - target); r < bestR {
		bestV, bestR = v1, r
	}
	for k := 0; k < 8; k++ {
		r0, r1 := f0-target, f1-target
		if math.Abs(r1) <= 1e-7*math.Abs(target) {
			break
		}
		den := r1 - r0
		if math.Abs(den) < 1e-14 {
			break
		}
		v2 := clamp(v1 - r1*(v1-v0)/den)
		if v2 == v1 {
			break
		}
		v0, v1 = v1, v2
		f0 = f1
		f1, ok = eflAt(v1)
		if !ok {
			break
		}
		if r := math.Abs(f1 - target); r < bestR {
			bestV, bestR = v1, r
		}
	}
	x[c.closeCurv] = bestV
}

// materializePassStop converts the first pass's virtual entrance pupil into a
// real plane stop on the sampled layout and returns the stop surface ID. It
// runs before the second pass solves the other positions, so the stop is part
// of the layout the cam moves (anchor rear keeps it with the rear group).
//
// The inserted plane has zero power and the seed never clips on a diameter, so
// the first pass's traced rays are unchanged: only the document gains a stop.
func (c *seedContext) materializePassStop(geo map[string][]types.Surface, pm *types.PupilModelConfig) (int, error) {
	first := c.configs[c.passFirst].ID
	per := pm.For(first)
	if per == nil || per.Diameter <= 0 {
		return 0, fmt.Errorf("no virtual entrance pupil for %s", first)
	}
	ids := make([]string, len(c.configs))
	surfaces := make([][]types.Surface, len(c.configs))
	for i := range c.configs {
		ids[i] = c.configs[i].ID
		surfaces[i] = geo[ids[i]]
		if len(surfaces[i]) == 0 {
			return 0, fmt.Errorf("no geometry for %s", ids[i])
		}
	}
	out, rep, err := stop.Materialize(stop.Request{
		ConfigIDs:  ids,
		Surfaces:   surfaces,
		Reference:  c.passFirst,
		EPZ:        per.AxialPosition,
		EPD:        per.Diameter,
		Anchor:     c.stopAnchor,
		Surface:    c.stopHost,
		Wavelength: c.wavelength,
		Glass:      c.gc,
	})
	if err != nil {
		return 0, err
	}
	ref := rep.Configs[c.passFirst]
	if math.Abs(ref.EPZErrorMM) > 1e-3 || math.Abs(ref.EPDErrorMM) > 1e-3*per.Diameter {
		return 0, fmt.Errorf("the plane stop does not deliver the virtual pupil (Z error %.3g mm, diameter error %.3g mm)",
			ref.EPZErrorMM, ref.EPDErrorMM)
	}
	for i := range c.configs {
		geo[c.configs[i].ID] = out[i]
	}
	return rep.StopID, nil
}

// pass2Surfaces builds the second pass's geometry: the sampled layout with the
// virtual pupil materialized as a plane stop, then the cam solved on that
// layout for the configs the cam owns. The first pass's config is returned
// untouched apart from the inserted stop.
//
// A device cam solution, when the screen supplied one, is applied instead of
// solving again: the CPU must judge the lens the device scored.
func (c *seedContext) pass2Surfaces(opt *optimize.Optimizer, x []float64, solved *solvedCam) (map[string][]types.Surface, int, string) {
	geo, _ := opt.FinalConfigs(x)
	out := make(map[string][]types.Surface, len(geo))
	for id, s := range geo {
		out[id] = append([]types.Surface{}, s...)
	}
	stopID := 0
	if c.stopEnabled {
		id, err := c.materializePassStop(out, c.pupilModelAt(x))
		if err != nil {
			return nil, 0, err.Error()
		}
		stopID = id
	}
	for id, target := range c.camTargets {
		s := out[id]
		if len(s) == 0 || target <= 0 {
			continue
		}
		if solved != nil && solved.cam[id] != nil {
			solved.apply(id, s)
			continue
		}
		res, err := cam.Solve([]cam.Config{{ID: id, Surfaces: s, TargetEFL: target}}, c.gc, c.camOpts)
		if err != nil || len(res.Configs) == 0 || len(res.Configs[0].Surfaces) != len(s) {
			return nil, stopID, "cam:" + id
		}
		out[id] = res.Configs[0].Surfaces
	}
	return out, stopID, ""
}

// gateThroughput is the first pass's survival gate. It is the one place a seed
// rejects a sample for its pupil: with the first pass's beam fixed by a virtual
// entrance pupil and the diameters free, a lost ray is a path failure, not a
// small aperture the later sizing could open.
func (c *seedContext) gateThroughput(cfgID string, field int, ratio float64) seedGate {
	g := seedGate{Stage: 2}
	if !c.throughputGate || c.passFirst < 0 || cfgID != c.configs[c.passFirst].ID {
		return g
	}
	if ratio < c.minThroughput {
		g.Reason = fmt.Sprintf("throughput:%s/%d", cfgID, field)
		g.Violation = 1 - ratio/math.Max(c.minThroughput, 1e-6)
	}
	return g
}

// seedPassScore combines the passes into the candidate's ranking value.
func seedPassScore(parts ...seedSampleResult) (score, throughput, maxSpot float64) {
	throughput = 1
	for _, p := range parts {
		score += p.cand.Score
		if p.cand.ThroughputMin < throughput {
			throughput = p.cand.ThroughputMin
		}
		if p.cand.MaxSpot > maxSpot {
			maxSpot = p.cand.MaxSpot
		}
	}
	return score, throughput, maxSpot
}
