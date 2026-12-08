package main

import (
	"fmt"
	"math"
	"os"

	"github.com/hiroki/rayweaver/internal/cam"
	"github.com/hiroki/rayweaver/internal/constraint"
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

// resolveSeedStop resolves the virtual-pupil to plane-stop conversion. It runs
// for a single-config document too: the saved lens carries a real iris either
// way, so the stage after the seed sees a physical stop rather than a virtual
// entrance pupil.
func resolveSeedStop(sc types.SeedConfig, input *types.Input, configs []optimize.ConfigInput, ctx *seedContext) error {
	if len(configs) == 0 {
		return nil
	}
	stopCfg := types.SeedStopConfig{}
	if sc.Repair.Stop != nil {
		stopCfg = *sc.Repair.Stop
	}
	ctx.stopAnchor = stop.Anchor(stopCfg.Anchor)
	ctx.stopHost = stopCfg.Surface
	switch stopCfg.Place {
	case "", "pupil":
	case "gap":
		ctx.stopGap = true
		if ctx.stopHost <= 0 {
			return fmt.Errorf("optimization.seed.repair.stop.place gap needs repair.stop.surface (the host air gap)")
		}
		ctx.stopFraction = stopCfg.Fraction
		if ctx.stopFraction <= 0 || ctx.stopFraction >= 1 {
			ctx.stopFraction = 0.5
		}
	default:
		return fmt.Errorf("optimization.seed.repair.stop.place must be pupil or gap (got %q)", stopCfg.Place)
	}
	if ctx.stopAnchor == "" {
		ctx.stopAnchor = stop.Rear
	}
	pm := ctx.pupilsAt(ctx.initial)
	fp := pm.For(configs[0].ID)
	if fp != nil && fp.Mode == types.PupilModeEntrancePupilPosition && fp.Diameter > 0 {
		// Default: keep the entrance-pupil setting (do not materialize a
		// physical stop). Opt in with --stop-materialize or
		// optimization.seed.repair.stop.materialize: true.
		ctx.stopEnabled = stopCfg.Materialize != nil && *stopCfg.Materialize
	} else if stopCfg.Materialize != nil && *stopCfg.Materialize {
		return fmt.Errorf("optimization.seed.repair.stop.materialize needs chief.pupil in entrance_pupil_position mode on %q", configs[0].ID)
	}
	if ctx.stopEnabled && declaredStopSurface(input) != 0 {
		return fmt.Errorf("optimization.seed.repair.stop.materialize needs chief.pupil without a stop_surface (the document already has a physical stop)")
	}
	return nil
}

// resolveSeedPass fills the staged-evaluation fields of the context and
// validates the request against the resolved configs and variables. It is a
// no-op for a single-config document: the drawn config is always configs[0],
// and with two or more configs the other positions are always derived by the
// cam (docs/seed-redesign.md).
func resolveSeedPass(sc types.SeedConfig, input *types.Input, configs []optimize.ConfigInput, vars []dls.VariableInfo, gc *glass.Catalog, ctx *seedContext) error {
	ctx.passFirst = -1
	ctx.closeCurv = -1
	ctx.confirmKeep = sc.Confirm != "drop"
	if err := resolveSeedStop(sc, input, configs, ctx); err != nil {
		return err
	}
	if len(configs) < 2 {
		return nil
	}
	first := 0
	ctx.passFirst = first
	for i := range configs {
		if i != first {
			ctx.passRest = append(ctx.passRest, i)
		}
	}
	if sc.Score.Mode != "grid" {
		return fmt.Errorf("a multi-config seed needs score.mode: grid (got %q: a 3-ray fan cannot measure a pupil fraction)", sc.Score.Mode)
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
		return fmt.Errorf("configs[0] %q is a cam target; its airspaces are sampled, not solved (drop it from cam.targets)", configs[first].ID)
	}
	if ctx.eflTargets[configs[first].ID] <= 0 {
		return fmt.Errorf("configs[0] %q needs an EFL target (an efl constraint) so the closing curvature has something to solve", configs[first].ID)
	}
	if sc.Repair.Paraxial != nil && sc.Repair.Paraxial.Enabled {
		return fmt.Errorf("a multi-config seed and repair.paraxial both own the first order; use one")
	}
	ctx.throughputGate = sc.Gates.Throughput.Min > 0

	// The EFL repair. An explicit close_curvature solves that one surface; the
	// default (0) runs a small damped least squares on the last group's
	// curvatures for the EFL and the back focal distance together. A global
	// curvature scale is only a valid control for a thin lens: on a thick,
	// widely spaced layout the EFL is not monotone in the scale (it folds
	// through a near-afocal layout), so the scale walked away from the target.
	ctx.closeExplicit = sc.Repair.CloseCurvature > 0
	if ctx.closeExplicit {
		closeSurface := sc.Repair.CloseCurvature
		name, lo, hi, ok := seedCurvatureVariable(input.Optimization, closeSurface)
		if !ok || hi <= lo {
			return fmt.Errorf("optimization.seed.repair.close_curvature %d has no active curvature variable", closeSurface)
		}
		for i := range vars {
			if vars[i].Name == name && vars[i].Param == "curvature" && vars[i].Max > vars[i].Min {
				ctx.closeCurv = i
				break
			}
		}
		if ctx.closeCurv < 0 {
			return fmt.Errorf("optimization.seed.repair.close_curvature: surface %d's curvature variable %q is pinned", closeSurface, name)
		}
		ctx.closeMin, ctx.closeMax = vars[ctx.closeCurv].Min, vars[ctx.closeCurv].Max
	}

	// The image plane must sit on the paraxial focus: the airspace that sets its
	// distance is solved, not drawn. Without it a random draw is defocused by
	// tens of millimetres, which a spot score cannot rank.
	ctx.focusVar, ctx.focusSurface = -1, 0
	firstCfg := configs[first]
	imagePlane := ctx.refSurface
	if imagePlane <= 0 && len(firstCfg.Surfaces) > 0 {
		imagePlane = firstCfg.Surfaces[len(firstCfg.Surfaces)-1].ID
	}
	at := -1
	for i := range firstCfg.Surfaces {
		if firstCfg.Surfaces[i].ID == imagePlane {
			at = i
			break
		}
	}
	if at <= 0 {
		return fmt.Errorf("seed: chief.reference_surface %d is not a surface of %q (the focus needs the image plane)", imagePlane, firstCfg.ID)
	}
	ctx.focusSurface = firstCfg.Surfaces[at-1].ID
	name, fmin, fmax, ok := seedThicknessVariable(input.Optimization, firstCfg.ID, ctx.focusSurface)
	if !ok || fmax <= fmin {
		return fmt.Errorf("seed: the image-plane airspace of configs[0] (surface %d of %q) has no active thickness variable; the wide focus cannot be repaired", ctx.focusSurface, firstCfg.ID)
	}
	for i := range vars {
		if vars[i].Name == name && vars[i].Param == "thickness" && vars[i].Max > vars[i].Min {
			ctx.focusVar = i
			break
		}
	}
	if ctx.focusVar < 0 {
		return fmt.Errorf("seed: the image-plane airspace of configs[0] variable %q is pinned", name)
	}
	ctx.focusMin, ctx.focusMax = vars[ctx.focusVar].Min, vars[ctx.focusVar].Max
	ctx.bfdTarget = ctx.initial[ctx.focusVar]
	if ctx.bfdTarget < 5 {
		ctx.bfdTarget = 5
	}
	if ctx.bfdTarget > 80 {
		ctx.bfdTarget = 80
	}
	ctx.repairVars = nil
	if !ctx.closeExplicit {
		// Every active curvature variable, so the least-norm step spreads the
		// correction and changes the sampled shape as little as it can. A
		// four-surface subset solved the EFL by distorting the last group, and
		// the field stop then lost rays.
		for i := range vars {
			if vars[i].Param == "curvature" && vars[i].Max > vars[i].Min {
				sid := vars[i].SurfaceID
				if sid <= 0 {
					// A shared variable carries its surfaces in bindings, so the
					// optimizer's list has no single id for it.
					sid = seedVariableSurface(input.Optimization, vars[i].Name, firstCfg.ID, 0)
				}
				if sid <= 0 {
					return fmt.Errorf("seed: curvature variable %q has no surface in %q", vars[i].Name, firstCfg.ID)
				}
				ctx.repairVars = append(ctx.repairVars, i)
				ctx.repairSurface = append(ctx.repairSurface, sid)
				ctx.repairLo = append(ctx.repairLo, vars[i].Min)
				ctx.repairHi = append(ctx.repairHi, vars[i].Max)
			}
		}
		if len(ctx.repairVars) == 0 {
			return fmt.Errorf("seed: no active curvature variable to solve the first pass's EFL (declare one)")
		}
	}
	if os.Getenv("RAYWEAVE_SEED_DEBUG") != "" {
		errOut("seed-debug: focus var %d = %q param=%q surf=%d bounds=[%.3f,%.3f]",
			ctx.focusVar, vars[ctx.focusVar].Name, vars[ctx.focusVar].Param, vars[ctx.focusVar].SurfaceID, ctx.focusMin, ctx.focusMax)
	}
	return nil
}

// seedVariableSurface returns the surface a named variable targets in one
// config. A shared variable has no single surface (VariableInfo.SurfaceID is
// unset): its surfaces live in the bindings, one per config.
func seedVariableSurface(oc *types.OptimizationConfig, name, configID string, fallback int) int {
	if oc == nil {
		return fallback
	}
	for i := range oc.SharedVariables {
		sv := &oc.SharedVariables[i]
		if sv.Name != name {
			continue
		}
		for _, b := range sv.Bindings {
			if b.Config == configID && b.Param == "curvature" && b.ID > 0 {
				return b.ID
			}
		}
	}
	for i := range oc.LocalVariables {
		lv := &oc.LocalVariables[i]
		if lv.Name == name && lv.Config == configID && lv.Target.Param == "curvature" {
			return lv.Target.ID
		}
	}
	for i := range oc.Variables {
		v := &oc.Variables[i]
		if v.Name == name && v.Target.Param == "curvature" {
			return v.Target.ID
		}
	}
	return fallback
}

// seedThicknessVariable finds the document variable that drives one surface's
// thickness in one config, in the three spellings the commands accept.
func seedThicknessVariable(oc *types.OptimizationConfig, configID string, surface int) (name string, min, max float64, ok bool) {
	if oc == nil || surface <= 0 {
		return "", 0, 0, false
	}
	match := func(param string, id int) bool { return param == "thickness" && id == surface }
	for i := range oc.LocalVariables {
		lv := &oc.LocalVariables[i]
		if !lv.Active || lv.Config != configID || lv.Target.Type != "surface" {
			continue
		}
		if match(lv.Target.Param, lv.Target.ID) {
			return lv.Name, lv.Min, lv.Max, true
		}
	}
	for i := range oc.Variables {
		v := &oc.Variables[i]
		if !v.Active || v.Target.Type != "surface" {
			continue
		}
		if match(v.Target.Param, v.Target.ID) {
			return v.Name, v.Min, v.Max, true
		}
	}
	for i := range oc.SharedVariables {
		sv := &oc.SharedVariables[i]
		if !sv.Active {
			continue
		}
		for _, b := range sv.Bindings {
			if b.Config == configID && match(b.Param, b.ID) {
				return sv.Name, sv.Min, sv.Max, true
			}
		}
	}
	return "", 0, 0, false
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

// repairFirstPass puts the first config on its first-order targets: the closing
// curvature drives the signed EFL to the target, then the image-plane airspace
// is set to the paraxial back focus so the plane sits on the focus. A layout
// whose back focus is not behind the last element has no real image and is
// rejected here, before any ray is traced.
func (c *seedContext) repairFirstPass(opt *optimize.Optimizer, x []float64) (bool, string) {
	if c.passFirst < 0 {
		// A non-staged run has no first pass to repair (paraxial_repair owns a
		// single-config lens's first order).
		return true, ""
	}
	id := c.configs[c.passFirst].ID
	// The probe evaluates every trial of the EFL solve from one base layout and
	// one index vector. The explicit closing-curvature mode owns a single
	// variable and stays on the rebuild path.
	var probe *firstOrderProbe
	if !c.closeExplicit {
		probe = c.firstOrderProbe(opt, x)
	}
	eflSolved := false
	switch {
	case c.closeExplicit:
		c.solveClosingCurvature(opt, x)
	case probe != nil && c.solveCurvatureScale(probe):
		// The shape-preserving control met the EFL; keep the sampled shape.
		eflSolved = true
	default:
		// A thick or widely spaced layout folds the EFL against the scale; the
		// least-squares solve closes it where the scale cannot.
		if probe == nil || !c.solveFirstOrder(probe) {
			return false, "efl:" + id
		}
		eflSolved = true
	}
	if eflSolved {
		c.commitProbe(probe, x)
	}
	if os.Getenv("RAYWEAVE_SEED_DEBUG") != "" {
		if geo, _ := opt.FinalConfigs(x); len(geo[id]) > 0 {
			pr := paraxial.Compute(types.System{Surfaces: geo[id]}, c.wavelength, c.gc, c.objectHeight, nil)
			errOut("seed-debug: repaired %s efl=%.3f bfl=%.3f c1=%.6f", id, pr.FocalLength, pr.SecondPrincipalFocus, geo[id][0].Curvature)
		}
	}
	if c.focusVar < 0 {
		return true, ""
	}
	// The focus step reads the layout the EFL solve produced: the probe when it
	// was used, otherwise the rebuilt prescription.
	var efl, bfl float64
	if probe != nil && eflSolved {
		efl, bfl, _ = probe.eval()
	} else {
		geo, _ := opt.FinalConfigs(x)
		surfaces := geo[id]
		if len(surfaces) == 0 {
			return false, "no_geometry:" + id
		}
		pr := paraxial.Compute(types.System{Surfaces: surfaces, StopSurface: c.stopSurfaceOf(id)}, c.wavelength, c.gc, c.objectHeight, nil)
		efl, bfl = pr.FocalLength, pr.SecondPrincipalFocus
	}
	if math.IsNaN(bfl) || math.IsInf(bfl, 0) || bfl <= 0.2 {
		if os.Getenv("RAYWEAVE_SEED_DEBUG") != "" {
			errOut("seed-debug: focus fail %s bfl=%.3f efl=%.3f explicit=%v", id, bfl, efl, c.closeExplicit)
		}
		// The beam does not converge behind the last element: no plane stop and
		// no detector can receive it.
		return false, "focus:" + id
	}
	lo, hi := c.focusBounds()
	v := bfl
	if v < lo {
		v = lo
	}
	if v > hi {
		v = hi
	}
	if probe != nil && eflSolved {
		probe.setFocus(v)
		c.commitProbe(probe, x)
	} else {
		x[c.focusVar] = v
	}
	if math.Abs(v-bfl) > math.Max(0.05, 1e-3*bfl) {
		return false, "focus:" + id
	}
	return true, ""
}

// focusBounds returns the image-plane airspace's variable bounds.
func (c *seedContext) focusBounds() (float64, float64) {
	if c.focusVar < 0 {
		return 0, 0
	}
	return c.focusMin, c.focusMax
}

// firstPassStop materializes the iris in the first pass's geometry when the
// document places it in a gap, and returns the stop's surface ID. The repairs
// must already have run: the plane is derived from the repaired layout, and the
// entrance pupil it delivers (which may lie inside the lens) is what the pass
// then traces — the scored and the saved lens are the same.
func (c *seedContext) firstPassStop(geo map[string][]types.Surface, pm seedPupils) (int, error) {
	if !c.stopGap {
		return 0, nil
	}
	first := c.configs[c.passFirst]
	per := pm.For(first.ID)
	if per == nil || per.Diameter <= 0 {
		return 0, fmt.Errorf("no entrance-pupil diameter for %s", first.ID)
	}
	work := append([]types.Surface{}, geo[first.ID]...)
	if len(work) == 0 {
		return 0, fmt.Errorf("no geometry for %s", first.ID)
	}
	surface.Precompute(work)
	zs := make([]float64, len(work))
	cur := 0.0
	for i := range work {
		zs[i] = cur
		cur += work[i].Thickness
	}
	gi := -1
	for i := range work {
		if work[i].ID == c.stopHost {
			gi = i
			break
		}
	}
	if gi < 0 || gi+1 >= len(work) {
		return 0, fmt.Errorf("host surface %d is not in %s", c.stopHost, first.ID)
	}
	plane := zs[gi] + c.stopFraction*(zs[gi+1]-zs[gi])
	ids := make([]string, len(c.configs))
	surfaces := make([][]types.Surface, len(c.configs))
	for i := range c.configs {
		ids[i] = c.configs[i].ID
		surfaces[i] = geo[ids[i]]
		if len(surfaces[i]) == 0 {
			return 0, fmt.Errorf("no geometry for %s", ids[i])
		}
	}
	epds := make([]float64, len(c.configs))
	for i := range c.configs {
		if p := pm.For(c.configs[i].ID); p != nil {
			epds[i] = p.Diameter
		}
	}
	out, rep, err := stop.Materialize(stop.Request{
		ConfigIDs:  ids,
		Surfaces:   surfaces,
		Reference:  c.passFirst,
		EPZ:        per.AxialPosition,
		EPD:        per.Diameter,
		EPDs:       epds,
		Anchor:     c.stopAnchor,
		Surface:    c.stopHost,
		Plane:      plane,
		Wavelength: c.wavelength,
		Glass:      c.gc,
	})
	if err != nil {
		return 0, err
	}
	for i := range c.configs {
		geo[c.configs[i].ID] = out[i]
	}
	if os.Getenv("RAYWEAVE_SEED_DEBUG") != "" {
		cr := rep.Configs[c.passFirst]
		errOut("seed-debug: gap stop %d at Z=%.3f diameter=%.3f EP=%.3f/%.3f", rep.StopID, cr.StopZ, cr.StopDiameter, cr.EntrancePupilZ, cr.EntrancePupilDiameter)
	}
	return rep.StopID, nil
}

// solveCurvatureScale scales every curvature variable together until the signed
// EFL is the target. It is the shape-preserving control a near-thin layout
// wants; it reports whether it met the target and left a real back focus, so the
// caller can fall back to the least-squares solve when it cannot.
func (c *seedContext) solveCurvatureScale(probe *firstOrderProbe) bool {
	if probe == nil || len(c.repairVars) == 0 || c.passFirst < 0 {
		return false
	}
	id := c.configs[c.passFirst].ID
	target := c.eflTargets[id] * c.eflSign[id]
	if target == 0 {
		return false
	}
	base := make([]float64, len(c.repairVars))
	for k := range c.repairVars {
		base[k] = probe.curv(k)
	}
	set := func(s float64) {
		for k := range c.repairVars {
			probe.setCurv(k, base[k]*s)
		}
	}
	eflAt := func(s float64) (float64, bool) {
		set(s)
		efl, _, ok := probe.eval()
		if !ok || math.IsNaN(efl) || math.IsInf(efl, 0) {
			return 0, false
		}
		return efl, true
	}
	// A bracket then a bisection: a secant on two nearby scales assumes the
	// EFL is smooth and monotone in the scale, which a thick, widely spaced
	// eight-element layout is not (it can sit near a flat or folded part of the
	// curve and walk away from the target).
	const lo, hi = 0.05, 20.0
	bestS, bestR := 1.0, math.Inf(1)
	sample := func(sv float64) (float64, bool) {
		f, ok := eflAt(sv)
		if !ok {
			return 0, false
		}
		if r := math.Abs(f - target); r < bestR {
			bestS, bestR = sv, r
		}
		return f, true
	}
	var bLo, bHi float64
	prevS, prevF, prevOK := 0.0, 0.0, false
	for k := 0; k <= 24; k++ {
		sv := lo * math.Pow(hi/lo, float64(k)/24)
		f, ok := sample(sv)
		if ok && prevOK && (prevF-target == 0 || f-target == 0 || (prevF-target < 0) != (f-target < 0)) {
			bLo, bHi = prevS, sv
			break
		}
		prevS, prevF, prevOK = sv, f, ok
	}
	if bHi > 0 {
		fLo, okLo := eflAt(bLo)
		for k := 0; k < 30 && okLo; k++ {
			mid := 0.5 * (bLo + bHi)
			f, ok := sample(mid)
			if !ok {
				break
			}
			if math.Abs(f-target) <= 1e-7*math.Abs(target) {
				break
			}
			if (f-target < 0) == (fLo-target < 0) {
				bLo, fLo = mid, f
			} else {
				bHi = mid
			}
		}
	}
	set(bestS)
	return bestR <= 1e-3*math.Abs(target)
}

// solveFirstOrder puts the first config on its first-order targets with a damped
// least-squares step on a reduced direction basis: the global curvature scale
// (the front group's power) plus the rear group's last three curvatures (the
// focus). It solves two residuals — the signed EFL and the back focal distance —
// so the step is the least-norm one in that basis: the sampled shape survives
// as far as the targets allow. A thin-lens curvature scale cannot do this on a
// thick, widely spaced layout, where the EFL folds through a near-afocal layout
// and walks away from the target.
//
// The basis matters for the seed's cost: a full Jacobian over every curvature
// costs one paraxial solve per variable per iteration (sixteen on an eight-
// element lens), and two residuals cannot use that information.
func (c *seedContext) solveFirstOrder(probe *firstOrderProbe) bool {
	if probe == nil || c.passFirst < 0 || len(c.repairVars) == 0 {
		return false
	}
	id := c.configs[c.passFirst].ID
	target := c.eflTargets[id] * c.eflSign[id]
	if target == 0 {
		return false
	}
	type metrics struct {
		efl, bfl float64
		ok       bool
	}
	eval := func() metrics {
		efl, bfl, ok := probe.eval()
		if !ok || math.IsNaN(efl) || math.IsInf(efl, 0) {
			return metrics{}
		}
		return metrics{efl, bfl, true}
	}
	clampAt := func(j int, v float64) float64 {
		if v < c.repairLo[j] {
			return c.repairLo[j]
		}
		if v > c.repairHi[j] {
			return c.repairHi[j]
		}
		return v
	}
	base := make([]float64, len(c.repairVars))
	for j := range c.repairVars {
		base[j] = probe.curv(j)
	}
	// The direction basis: the global curvature scale plus the rear group's
	// last three curvatures. Two residuals (EFL, back focus) never need sixteen
	// columns — a full Jacobian costs one paraxial solve per variable per
	// iteration, and the layout has exactly two controls: the front group sets
	// the power (the scale direction) and the rear group sets the focus. The
	// scale column is the shape-preserving control the fast path already uses,
	// so this basis keeps the correction as close to the sampled shape as it
	// can while still reaching the focus.
	type dlsDir struct {
		coef []float64
		step float64
	}
	dirs := make([]dlsDir, 0, 4)
	scaleDir := make([]float64, len(c.repairVars))
	copy(scaleDir, base)
	dirs = append(dirs, dlsDir{coef: scaleDir, step: 0.01})
	for k := len(c.repairVars) - 1; k >= 0; k-- {
		d := make([]float64, len(c.repairVars))
		d[k] = 1
		h := 1e-3 * (c.repairHi[k] - c.repairLo[k])
		if h <= 1e-9 {
			h = 1e-5
		}
		dirs = append(dirs, dlsDir{coef: d, step: h})
	}
	// The detector distance is the document's. An EFL-only solve comes first
	// (it changes the sampled shape least); if it leaves the focus in front of
	// the last element, a two-residual solve targets the document's back focus,
	// with one moderate probe when that target is far out: the focus repair
	// accepts any positive back focus, but the layout has to be able to carry
	// one, and a 32 mm target is reachable far more often than a 58 mm one.
	candidates := []float64{0}
	if c.bfdTarget > 0 {
		if probe := 0.9 * math.Abs(target); probe < 0.95*c.bfdTarget {
			candidates = append(candidates, probe)
		}
		candidates = append(candidates, c.bfdTarget)
	}
	// The iteration's working slices are reused: a sample evaluates hundreds of
	// trials, and allocating them per iteration is what the collector spends its
	// time on.
	colE := make([]float64, len(dirs))
	colB := make([]float64, len(dirs))
	delta := make([]float64, len(dirs))
	prev := make([]float64, len(c.repairVars))
	for _, bfdT := range candidates {
		for j := range c.repairVars {
			probe.setCurv(j, base[j])
		}
		lam := 1e-3
		solved := false
		for it := 0; it < 10; it++ {
			cur := eval()
			if !cur.ok {
				break
			}
			r0, r1 := cur.efl-target, 0.0
			if bfdT > 0 {
				r1 = cur.bfl - bfdT
			}
			if os.Getenv("RAYWEAVE_SEED_DEBUG") != "" && it < 6 {
				errOut("seed-debug: dls it=%d efl=%.3f bfl=%.3f target=%.1f bfdT=%.1f lam=%.2g", it, cur.efl, cur.bfl, target, bfdT, lam)
			}
			// The EFL tolerance is 0.1 % of the target: the seed's own gate is
			// 1 %, and chasing 0.01 % costs several extra paraxial solves per
			// sample for a difference the gate never sees.
			if math.Abs(r0) <= 1e-3*math.Abs(target) && (bfdT == 0 || math.Abs(r1) <= 0.1) {
				solved = true
				break
			}
			for q := range dirs {
				colE[q], colB[q] = 0, 0
			}
			if dJEFL, dJBFD, analytic := probe.jacobian(); analytic {
				// One forward trace and two adjoint sweeps replace a full trace
				// per direction: the Jacobian is exact in the curvatures.
				for q := range dirs {
					for j := range c.repairVars {
						colE[q] += dJEFL[probe.curvAt[j]] * dirs[q].coef[j]
						colB[q] += dJBFD[probe.curvAt[j]] * dirs[q].coef[j]
					}
				}
			} else {
				for q := range dirs {
					for j := range c.repairVars {
						prev[j] = probe.curv(j)
						probe.setCurv(j, clampAt(j, prev[j]+dirs[q].step*dirs[q].coef[j]))
					}
					p := eval()
					for j := range c.repairVars {
						probe.setCurv(j, prev[j])
					}
					if !p.ok {
						continue
					}
					colE[q] = (p.efl - cur.efl) / dirs[q].step
					colB[q] = (p.bfl - cur.bfl) / dirs[q].step
				}
			}
			var a11, a12, a22 float64
			for q := range dirs {
				a11 += colE[q] * colE[q]
				a12 += colE[q] * colB[q]
				a22 += colB[q] * colB[q]
			}
			y0, y1 := 0.0, 0.0
			if bfdT > 0 {
				det := (a11+lam)*(a22+lam) - a12*a12
				if math.Abs(det) < 1e-18 {
					lam *= 10
					continue
				}
				y0 = (-r0*(a22+lam) + r1*a12) / det
				y1 = (-r1*(a11+lam) + r0*a12) / det
			} else {
				if a11 <= 0 {
					break
				}
				y0 = -r0 / (a11 + lam)
			}
			// One least-norm step per direction, then a backtracking line search
			// on the scaled residual: the step is a Gauss-Newton one and these
			// layouts are far from linear, so a full step can overshoot into the
			// folded part of the EFL curve.
			for q := range dirs {
				delta[q] = colE[q]*y0 + colB[q]*y1
			}
			for j := range c.repairVars {
				prev[j] = probe.curv(j)
			}
			norm := math.Abs(r0) / math.Abs(target)
			if bfdT > 0 {
				norm += math.Abs(r1) / math.Max(bfdT, 1)
			}
			alpha, accepted := 1.0, false
			for trial := 0; trial < 5; trial++ {
				for j := range c.repairVars {
					v := prev[j]
					for q := range dirs {
						v += alpha * delta[q] * dirs[q].coef[j]
					}
					probe.setCurv(j, clampAt(j, v))
				}
				p := eval()
				if p.ok {
					pn := math.Abs(p.efl-target) / math.Abs(target)
					if bfdT > 0 {
						pn += math.Abs(p.bfl-bfdT) / math.Max(bfdT, 1)
					}
					if pn < norm {
						accepted = true
						break
					}
				}
				alpha /= 2
			}
			if !accepted {
				for j := range c.repairVars {
					probe.setCurv(j, prev[j])
				}
				lam *= 10
				if lam > 1e8 {
					break
				}
				continue
			}
			if lam > 1e-3 {
				lam /= 2
			}
		}
		if solved && (c.repairVars != nil) {
			if p := eval(); p.ok && p.bfl > 0.2 {
				return true
			}
		}
	}
	for j := range c.repairVars {
		probe.setCurv(j, base[j])
	}
	return false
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
func (c *seedContext) materializePassStop(geo map[string][]types.Surface, pm seedPupils) (int, error) {
	return c.materializeStop(geo, pm, c.passFirst)
}

// materializeStop is the same conversion with an explicit reference config, so
// a single-config seed can place its stop too.
func (c *seedContext) materializeStop(geo map[string][]types.Surface, pm seedPupils, ref int) (int, error) {
	first := c.configs[ref].ID
	per := pm.For(first)
	if per == nil || per.Diameter <= 0 {
		return 0, fmt.Errorf("no entrance pupil for %s", first)
	}
	epds := make([]float64, len(c.configs))
	for i := range c.configs {
		if p := pm.For(c.configs[i].ID); p != nil {
			epds[i] = p.Diameter
		}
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
		Reference:  ref,
		EPZ:        per.AxialPosition,
		EPD:        per.Diameter,
		EPDs:       epds,
		Anchor:     c.stopAnchor,
		Surface:    c.stopHost,
		Wavelength: c.wavelength,
		Glass:      c.gc,
	})
	if err != nil {
		return 0, err
	}
	repRef := rep.Configs[ref]
	if math.Abs(repRef.EPZErrorMM) > 1e-3 || math.Abs(repRef.EPDErrorMM) > 1e-3*per.Diameter {
		return 0, fmt.Errorf("the plane stop does not deliver the entrance pupil (Z error %.3g mm, diameter error %.3g mm)",
			repRef.EPZErrorMM, repRef.EPDErrorMM)
	}
	for i := range c.configs {
		geo[c.configs[i].ID] = out[i]
	}
	return rep.StopID, nil
}

// detectorZ returns the drawn position's detector Z. Every derived position is
// solved onto that plane, so a zoom shares one image plane.
func (c *seedContext) detectorZ(surfaces []types.Surface) float64 {
	if c.camOpts.ImagePlane <= 0 || len(surfaces) == 0 {
		return c.camOpts.ImagePlaneZ
	}
	surface.Precompute(surfaces)
	for i := range surfaces {
		if surfaces[i].ID == c.camOpts.ImagePlane {
			return surfaces[i].PhysicalZ
		}
	}
	return c.camOpts.ImagePlaneZ
}

// rimRepairRounds is how many times the repair re-solves a position after opening
// the gaps whose element rims touch. One round fixes what the sizing revealed; a
// later round is needed when opening one gap pulls another pair below the floor.
const rimRepairRounds = 2

// rimRepairMargin is the slack a repaired gap is given beyond the deficit, so the
// pair lands inside the floor instead of exactly on it (a solve that only just
// touches would be rejected again by the same measurement).
const rimRepairMargin = 0.05

// repairRim opens the air gaps whose element rims would touch, then solves the
// derived position again for its EFL with those gaps held. The sagitta
// difference between two facing surfaces is fixed by the clear diameters and the
// curvatures, and the vertex gap is the only term the seed can move without
// changing the form — so the gap carries the deficit.
//
// Only a cam position is repaired. The drawn position's gaps are the sampled
// variables and its EFL is held by the closing curvature, so opening one of its
// gaps would move the focal length the sample was found for; such a layout is
// reported instead (and rejected by the gate).
//
// It returns "" when every pair clears the floor, else the `rim:` reason of the
// worst remaining pair — the same key the gate reports.
func (c *seedContext) repairRim(geo map[string][]types.Surface) string {
	if c.minRim <= 0 {
		return ""
	}
	// A gap the repair has opened is held from then on: every later solve of
	// that position leaves it alone, or the cam would spend the freedom by
	// pulling it back to the floor it just left.
	held := make(map[string]map[int]bool, len(c.configs))
	for round := 0; round <= rimRepairRounds; round++ {
		var opens []rimOpen
		for ci := range c.configs {
			cfg := &c.configs[ci]
			surfaces := geo[cfg.ID]
			if len(surfaces) == 0 {
				continue
			}
			for _, pair := range constraint.RimGaps(surfaces, c.gc) {
				if !pair.Declared || pair.Gap >= c.minRim {
					continue
				}
				opens = append(opens, rimOpen{config: cfg.ID, surface: pair.Surface, add: c.minRim - pair.Gap})
			}
		}
		if len(opens) == 0 {
			return ""
		}
		changed := false
		if round < rimRepairRounds {
			for _, o := range opens {
				if c.openRimGap(geo, o, held) {
					changed = true
				}
			}
		}
		if !changed {
			return c.worstRimReason(geo)
		}
	}
	return c.worstRimReason(geo)
}

// rimOpen is one gap the repair has to widen: the config, the air surface the
// gap starts at, and how much air it is short of the floor.
type rimOpen struct {
	config  string
	surface int
	add     float64
}

// openRimGap widens one cam gap by the deficit and re-solves its position for the
// EFL target with that gap held, so the position keeps its focal length. It
// reports whether the gap could be opened: a drawn position, a gap past the cam's
// ceiling, or a solve that no longer converges is left alone (the gate then
// rejects the seed).
func (c *seedContext) openRimGap(geo map[string][]types.Surface, o rimOpen, held map[string]map[int]bool) bool {
	debug := os.Getenv("RAYWEAVE_SEED_DEBUG") != ""
	target := c.camTargets[o.config]
	if target <= 0 {
		return false
	}
	surfaces := geo[o.config]
	at := -1
	for i := range surfaces {
		if surfaces[i].ID == o.surface {
			at = i
			break
		}
	}
	if at < 0 {
		return false
	}
	thick := surfaces[at].Thickness + o.add + rimRepairMargin
	if c.camOpts.MaxAirspace > 0 && thick > c.camOpts.MaxAirspace {
		if debug {
			errOut("seed-debug: rim repair %s/%d needs %.2f mm, past the %.2f mm ceiling", o.config, o.surface, thick, c.camOpts.MaxAirspace)
		}
		return false
	}
	if c.camOpts.MinAirspace > 0 && thick < c.camOpts.MinAirspace {
		return false
	}
	// Work on a copy: a solve that cannot reach the target must leave the
	// geometry exactly as it was, or the seed would be judged (and saved) with a
	// gap opened and the focal length unbalanced.
	work := append([]types.Surface(nil), surfaces...)
	work[at].Thickness = thick

	// The held gaps leave the moving set; the rest of the position's airspaces
	// absorb the EFL.
	if held[o.config] == nil {
		held[o.config] = make(map[int]bool)
	}
	held[o.config][o.surface] = true
	opts := c.camOpts
	opts.Surfaces = nil
	for _, id := range c.camOpts.Surfaces {
		if !held[o.config][id] {
			opts.Surfaces = append(opts.Surfaces, id)
		}
	}
	if len(opts.Surfaces) == 0 {
		return false
	}
	if c.passFirst >= 0 {
		opts.ImagePlaneZ = c.detectorZ(geo[c.configs[c.passFirst].ID])
	}
	res, err := cam.Solve([]cam.Config{{ID: o.config, Surfaces: work, TargetEFL: target}}, c.gc, opts)
	if err != nil {
		if debug {
			errOut("seed-debug: rim repair %s/%d cam solve failed: %v", o.config, o.surface, err)
		}
		return false
	}
	if len(res.Configs) == 0 || !res.Configs[0].Converged {
		if debug && len(res.Configs) > 0 {
			cr := res.Configs[0]
			errOut("seed-debug: rim repair %s/%d cam did not converge (efl %.3f of %.3f, floor %v, ceiling %v)",
				o.config, o.surface, cr.EFL, target, cr.HitFloor, cr.HitCeiling)
		}
		return false
	}
	if len(res.Configs[0].Surfaces) != len(work) {
		return false
	}
	geo[o.config] = append([]types.Surface{}, res.Configs[0].Surfaces...)
	if debug {
		errOut("seed-debug: rim repair %s/%d opened %.2f -> %.2f mm", o.config, o.surface, thick-o.add-rimRepairMargin, thick)
	}
	return true
}

// worstRimReason returns the `rim:` key and config of the tightest pair the
// geometry still carries, so a repaired-but-still-failing seed is reported with
// the same reason the gate would give.
func (c *seedContext) worstRimReason(geo map[string][]types.Surface) string {
	worst, reason := 0.0, "rim:unknown"
	for ci := range c.configs {
		cfg := &c.configs[ci]
		g := c.gateRim(cfg.ID, geo[cfg.ID])
		if g.failed() && (reason == "rim:unknown" || g.Violation > worst) {
			worst, reason = g.Violation, g.Reason
		}
	}
	return reason
}

// pass2Surfaces builds the second pass's geometry: materialize the virtual
// pupil as a plane stop, then solve the cam on that layout. Materializing first
// keeps the image-plane frame correct even when the stop lands at the front.
// After cam, a stop that no longer fits inside its host gap in any config is
// rejected (the seed stage owns that fit check).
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
		id, err := c.materializePassStop(out, c.pupilsAt(x))
		if err != nil {
			return nil, 0, err.Error()
		}
		stopID = id
	}
	// The detector is the first pass's image plane: every derived position is
	// solved onto that Z, so the zoom shares one plane. It moves with the
	// sample's focus airspace, so it cannot come from the run-level option.
	camOpts := c.camOpts
	if first := c.configs[c.passFirst].ID; c.passFirst >= 0 {
		if plane := out[first]; len(plane) > 0 {
			camOpts.ImagePlaneZ = c.detectorZ(plane)
		}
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
		res, err := cam.Solve([]cam.Config{{ID: id, Surfaces: s, TargetEFL: target}}, c.gc, camOpts)
		if err != nil || len(res.Configs) == 0 || len(res.Configs[0].Surfaces) != len(s) {
			return nil, stopID, "cam:" + id
		}
		out[id] = res.Configs[0].Surfaces
		if os.Getenv("RAYWEAVE_SEED_DEBUG") != "" {
			pr := paraxial.Compute(types.System{Surfaces: out[id]}, c.wavelength, c.gc, c.objectHeight, nil)
			errOut("seed-debug: pass2 cam %s efl=%.4f bfl=%.3f", id, pr.FocalLength, pr.SecondPrincipalFocus)
		}
	}
	// Cam moves airspaces; a rigid stop must still lie inside its host gap in
	// every config.
	if stopID > 0 {
		for _, cfg := range c.configs {
			sl := out[cfg.ID]
			for i, ss := range sl {
				if ss.ID != stopID {
					continue
				}
				if i > 0 && sl[i-1].Thickness < -1e-9 {
					return nil, stopID, "stop_fit:" + cfg.ID
				}
				if ss.Thickness < -1e-9 {
					return nil, stopID, "stop_fit:" + cfg.ID
				}
				break
			}
		}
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
