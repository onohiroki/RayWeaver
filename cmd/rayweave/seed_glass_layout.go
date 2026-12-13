package main

import (
	"fmt"
	"math"

	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/optimize"
	"github.com/hiroki/rayweaver/internal/paraxial"
	"github.com/hiroki/rayweaver/internal/psf"
	"github.com/hiroki/rayweaver/internal/surface"
	"github.com/hiroki/rayweaver/internal/types"
)

// seedGlassAdjust selects the layout repair a glass combination goes through
// before it is scored: restoring the design EFL and putting the image plane on
// the paraxial focus.
type seedGlassAdjust struct {
	adjust  bool
	refocus bool
}

// seedGlassVar is one adjustable first-order parameter of the repair: a
// declared curvature or thickness variable. A shared variable spanning several
// surfaces or configs is one parameter, so the solve cannot break the binding.
type seedGlassVar struct {
	name    string
	param   string
	targets []seedGlassTarget
	lo, hi  float64
	// scale is the parameter's value at the design, the unit the least-norm
	// step is measured in: a 1 % curvature change and a 1 % thickness change
	// cost the same.
	scale float64
}

// seedGlassTarget locates one surface parameter a variable writes.
type seedGlassTarget struct {
	config int
	index  int
	param  string
}

// discoverSeedGlassVars lists the parameters the EFL repair may move: the
// declared curvature and thickness variables, and nothing else. A parameter
// after the last lens vertex (the image distance) has no EFL effect, so its
// thickness targets are dropped; refocus owns that surface.
func discoverSeedGlassVars(input types.Input, configs []optimize.ConfigInput) []seedGlassVar {
	if input.Optimization == nil || len(configs) == 0 {
		return nil
	}
	oc := input.Optimization
	cfgIndex := func(id string) int {
		for i := range configs {
			if configs[i].ID == id {
				return i
			}
		}
		// A single-config document may carry no id at all.
		if len(configs) == 1 {
			return 0
		}
		return -1
	}
	surfIndex := func(ci, id int) int {
		for k := range configs[ci].Surfaces {
			if configs[ci].Surfaces[k].ID == id {
				return k
			}
		}
		return -1
	}
	bfl := make([]int, len(configs))
	for i := range configs {
		bfl[i] = lastLensVertex(configs[i].Surfaces)
	}
	// newVar turns one declared parameter into a repair variable. A thickness
	// at or after the last lens vertex moves only the image plane, so it is
	// dropped here; refocus owns that surface.
	newVar := func(name, param string, targets []seedGlassTarget, lo, hi float64) (seedGlassVar, bool) {
		var kept []seedGlassTarget
		for _, t := range targets {
			if t.param == "thickness" && t.index >= bfl[t.config] {
				continue
			}
			kept = append(kept, t)
		}
		if len(kept) == 0 {
			return seedGlassVar{}, false
		}
		v := seedGlassSurfaceValue(&configs[kept[0].config], kept[0])
		scale := math.Abs(v)
		switch param {
		case "curvature":
			scale = math.Max(scale, 1e-5)
		case "thickness":
			scale = math.Max(scale, 0.05)
		}
		if hi <= lo {
			lo, hi = math.Inf(-1), math.Inf(1)
		}
		if param == "thickness" {
			lo = math.Max(lo, 0.01)
		}
		return seedGlassVar{name: name, param: param, targets: kept, lo: lo, hi: hi, scale: scale}, true
	}
	// localTarget maps one (config, surface) declaration onto an index. The
	// declared variables are used whether or not they are Active: Active is the
	// DLS switch, and the sweep's repair is an explicit operation.
	localTarget := func(cfgID string, id int, param string) (seedGlassTarget, bool) {
		ci := cfgIndex(cfgID)
		if ci < 0 {
			return seedGlassTarget{}, false
		}
		k := surfIndex(ci, id)
		if k < 0 {
			return seedGlassTarget{}, false
		}
		return seedGlassTarget{config: ci, index: k, param: param}, true
	}
	var out []seedGlassVar

	// Single-config documents declare optimization.variables; convert them to
	// locals of the first config exactly as buildOptimizeRun does.
	if len(configs) == 1 && len(oc.SharedVariables) == 0 && len(oc.LocalVariables) == 0 {
		for _, v := range oc.Variables {
			if v.Target.Type != "surface" {
				continue
			}
			if v.Target.Param != "curvature" && v.Target.Param != "thickness" {
				continue
			}
			t, ok := localTarget(configs[0].ID, v.Target.ID, v.Target.Param)
			if !ok {
				continue
			}
			if sv, ok := newVar(v.Name, v.Target.Param, []seedGlassTarget{t}, v.Min, v.Max); ok {
				out = append(out, sv)
			}
		}
	}
	for _, sv := range oc.SharedVariables {
		var targets []seedGlassTarget
		param := ""
		consistent := true
		for _, b := range sv.Bindings {
			if b.Param != "curvature" && b.Param != "thickness" {
				continue
			}
			if param == "" {
				param = b.Param
			}
			if b.Param != param {
				consistent = false
				break
			}
			if t, ok := localTarget(b.Config, b.ID, b.Param); ok {
				targets = append(targets, t)
			}
		}
		if !consistent || param == "" {
			continue
		}
		if v, ok := newVar(sv.Name, param, targets, sv.Min, sv.Max); ok {
			out = append(out, v)
		}
	}
	for _, lv := range oc.LocalVariables {
		if lv.Target.Type != "surface" {
			continue
		}
		if lv.Target.Param != "curvature" && lv.Target.Param != "thickness" {
			continue
		}
		cfgID := lv.Config
		if cfgID == "" {
			cfgID = configs[0].ID
		}
		t, ok := localTarget(cfgID, lv.Target.ID, lv.Target.Param)
		if !ok {
			continue
		}
		if v, ok := newVar(lv.Name, lv.Target.Param, []seedGlassTarget{t}, lv.Min, lv.Max); ok {
			out = append(out, v)
		}
	}
	return out
}

// lastLensVertex is the index of the surface the paraxial back focal distance
// is measured from: the last one that is not a bare image plane. A thickness
// at or after it does not affect the EFL.
func lastLensVertex(surfaces []types.Surface) int {
	i := len(surfaces) - 1
	for i > 0 && surfaces[i].Radius() == 0 && surfaces[i].Thickness == 0 {
		i--
	}
	return i
}

func seedGlassSurfaceValue(cfg *optimize.ConfigInput, t seedGlassTarget) float64 {
	if t.index < 0 || t.index >= len(cfg.Surfaces) {
		return 0
	}
	if t.param == "curvature" {
		return cfg.Surfaces[t.index].Curvature
	}
	return cfg.Surfaces[t.index].Thickness
}

// seedGlassVarValue reads a variable's current value from its first target.
func seedGlassVarValue(configs []optimize.ConfigInput, v seedGlassVar) float64 {
	if len(v.targets) == 0 {
		return 0
	}
	return seedGlassSurfaceValue(&configs[v.targets[0].config], v.targets[0])
}

// setSeedGlassVar writes one value to every target of a variable and refreshes
// the derived surface geometry.
func setSeedGlassVar(configs []optimize.ConfigInput, v seedGlassVar, val float64) {
	touched := map[int]bool{}
	for _, t := range v.targets {
		if t.index < 0 || t.index >= len(configs[t.config].Surfaces) {
			continue
		}
		if t.param == "curvature" {
			configs[t.config].Surfaces[t.index].Curvature = val
		} else {
			configs[t.config].Surfaces[t.index].Thickness = val
		}
		touched[t.config] = true
	}
	for ci := range touched {
		surface.Precompute(configs[ci].Surfaces)
	}
}

func seedGlassConfigWavelength(cfg *optimize.ConfigInput, ref float64) float64 {
	if cfg.ReferenceWavelength > 0 {
		return cfg.ReferenceWavelength
	}
	return ref
}

func firstOrderEFL(surfaces []types.Surface, nIndex []float64) (float64, bool) {
	fo := paraxial.FirstOrderWithIndices(surfaces, nIndex)
	if !fo.OK || math.IsNaN(fo.FocalLength) || math.IsInf(fo.FocalLength, 0) {
		return 0, false
	}
	return fo.FocalLength, true
}

// solveSeedGlassEFL moves the declared curvature/thickness variables just
// enough to restore every config's design EFL: the least-norm (relative) step
// that satisfies target − EFL = 0, clamped to the declared ranges. It returns
// the EFLs, the worst relative residual and the RMS relative parameter change.
func solveSeedGlassEFL(configs []optimize.ConfigInput, target []float64, vars []seedGlassVar, gc *glass.Catalog, ref float64, maxIter int) ([]float64, float64, float64) {
	m := len(configs)
	efls := make([]float64, m)
	if m == 0 {
		return efls, 0, 0
	}
	vals := make([]float64, len(vars))
	for j := range vars {
		vals[j] = seedGlassVarValue(configs, vars[j])
	}
	start := append([]float64(nil), vals...)
	scratch := make([]paraxial.FirstOrderScratch, m)

	eval := func() float64 {
		worst := 0.0
		for c := range configs {
			wl := seedGlassConfigWavelength(&configs[c], ref)
			nIdx := paraxial.Indices(configs[c].Surfaces, wl, gc)
			efl, ok := firstOrderEFL(configs[c].Surfaces, nIdx)
			if !ok {
				continue
			}
			efls[c] = efl
			if target[c] <= 0 {
				continue
			}
			if rel := math.Abs(target[c]-efl) / target[c]; rel > worst {
				worst = rel
			}
		}
		return worst
	}

	for iter := 0; iter < maxIter; iter++ {
		worst := eval()
		if worst < 1e-6 || len(vars) == 0 {
			break
		}
		A := make([][]float64, m)
		for c := range configs {
			A[c] = make([]float64, len(vars))
			if target[c] <= 0 {
				continue
			}
			wl := seedGlassConfigWavelength(&configs[c], ref)
			nIdx := paraxial.Indices(configs[c].Surfaces, wl, gc)
			dEFL, _, ok := scratch[c].Jacobian(configs[c].Surfaces, nIdx)
			for j := range vars {
				for _, t := range vars[j].targets {
					if t.config != c {
						continue
					}
					switch t.param {
					case "curvature":
						if ok && t.index < len(dEFL) {
							A[c][j] += dEFL[t.index]
						} else {
							A[c][j] += finiteDifferenceEFL(&configs[c], wl, gc, t)
						}
					case "thickness":
						A[c][j] += finiteDifferenceEFL(&configs[c], wl, gc, t)
					}
				}
			}
		}
		r := make([]float64, m)
		for c := range configs {
			if target[c] > 0 {
				r[c] = target[c] - efls[c]
			}
		}
		delta := leastNormStep(A, r, vars)
		for j := range vars {
			p := vals[j] + delta[j]
			if !math.IsNaN(p) {
				if vars[j].hi > vars[j].lo {
					p = math.Min(math.Max(p, vars[j].lo), vars[j].hi)
				}
				if vars[j].param == "thickness" && p < 0.01 {
					p = 0.01
				}
				vals[j] = p
				setSeedGlassVar(configs, vars[j], p)
			}
		}
	}
	worst := eval()
	change := 0.0
	n := 0
	for j := range vars {
		if vars[j].scale <= 0 {
			continue
		}
		d := (vals[j] - start[j]) / vars[j].scale
		change += d * d
		n++
	}
	if n > 0 {
		change = math.Sqrt(change / float64(n))
	}
	return efls, worst, change
}

// finiteDifferenceEFL is the derivative of the EFL with respect to one surface
// parameter, for the parameters whose analytic Jacobian is unavailable (all
// thicknesses, and curvature on a non-spherical system).
func finiteDifferenceEFL(cfg *optimize.ConfigInput, wl float64, gc *glass.Catalog, t seedGlassTarget) float64 {
	if t.index < 0 || t.index >= len(cfg.Surfaces) {
		return 0
	}
	nIdx := paraxial.Indices(cfg.Surfaces, wl, gc)
	base, ok := firstOrderEFL(cfg.Surfaces, nIdx)
	if !ok {
		return 0
	}
	s := &cfg.Surfaces[t.index]
	var h float64
	if t.param == "curvature" {
		h = math.Max(math.Abs(s.Curvature)*1e-4, 1e-8)
		s.Curvature += h
	} else {
		h = math.Max(math.Abs(s.Thickness)*1e-4, 1e-5)
		s.Thickness += h
	}
	surface.Precompute(cfg.Surfaces)
	v, ok := firstOrderEFL(cfg.Surfaces, nIdx)
	if t.param == "curvature" {
		s.Curvature -= h
	} else {
		s.Thickness -= h
	}
	surface.Precompute(cfg.Surfaces)
	if !ok {
		return 0
	}
	return (v - base) / h
}

// leastNormStep solves the damped least-norm step in the variables' relative
// units: minimise Sum((dp/scale)^2) subject to A dp = r.
func leastNormStep(A [][]float64, r []float64, vars []seedGlassVar) []float64 {
	n := len(vars)
	out := make([]float64, n)
	m := len(A)
	if m == 0 || n == 0 {
		return out
	}
	// A' = A * diag(scale); G = A' A'^T (+ lambda I).
	G := make([][]float64, m)
	for i := 0; i < m; i++ {
		G[i] = make([]float64, m)
		for k := 0; k < m; k++ {
			sum := 0.0
			for j := 0; j < n; j++ {
				sum += A[i][j] * vars[j].scale * A[k][j] * vars[j].scale
			}
			G[i][k] = sum
		}
	}
	damp := 0.0
	for i := 0; i < m; i++ {
		if G[i][i] > damp {
			damp = G[i][i]
		}
	}
	damp *= 1e-9
	if damp == 0 {
		damp = 1e-12
	}
	for i := 0; i < m; i++ {
		G[i][i] += damp
	}
	y, ok := solveSmall(G, r)
	if !ok {
		return out
	}
	for j := 0; j < n; j++ {
		sum := 0.0
		for i := 0; i < m; i++ {
			sum += A[i][j] * vars[j].scale * y[i]
		}
		out[j] = sum * vars[j].scale
	}
	return out
}

// solveSmall solves a small dense linear system by Gaussian elimination with
// partial pivoting. The repair only ever has one row per config.
func solveSmall(a [][]float64, b []float64) ([]float64, bool) {
	n := len(b)
	m := make([][]float64, n)
	for i := 0; i < n; i++ {
		m[i] = append([]float64(nil), a[i]...)
		m[i] = append(m[i], b[i])
	}
	for col := 0; col < n; col++ {
		pivot := col
		for row := col + 1; row < n; row++ {
			if math.Abs(m[row][col]) > math.Abs(m[pivot][col]) {
				pivot = row
			}
		}
		if math.Abs(m[pivot][col]) < 1e-300 {
			return nil, false
		}
		m[col], m[pivot] = m[pivot], m[col]
		for row := col + 1; row < n; row++ {
			f := m[row][col] / m[col][col]
			if f == 0 {
				continue
			}
			for k := col; k <= n; k++ {
				m[row][k] -= f * m[col][k]
			}
		}
	}
	x := make([]float64, n)
	for i := n - 1; i >= 0; i-- {
		sum := m[i][n]
		for k := i + 1; k < n; k++ {
			sum -= m[i][k] * x[k]
		}
		x[i] = sum / m[i][i]
	}
	return x, true
}

// refocusSeedGlass puts each config's image plane on its paraxial focus by
// setting the thickness of the last lens surface. The image distance has no
// EFL effect, so it is a separate step; a declared variable on that surface
// keeps its bounds.
func refocusSeedGlass(configs []optimize.ConfigInput, vars []seedGlassVar, gc *glass.Catalog, ref float64) {
	for c := range configs {
		cfg := &configs[c]
		bfl := lastLensVertex(cfg.Surfaces)
		if bfl <= 0 || bfl >= len(cfg.Surfaces)-1 {
			// No separate image plane to move (or nothing to measure from).
			continue
		}
		wl := seedGlassConfigWavelength(cfg, ref)
		nIdx := paraxial.Indices(cfg.Surfaces, wl, gc)
		fo := paraxial.FirstOrderWithIndices(cfg.Surfaces, nIdx)
		if !fo.OK || math.IsNaN(fo.BackFocalDistance) || fo.BackFocalDistance <= 0.01 {
			continue
		}
		d := fo.BackFocalDistance
		for _, v := range vars {
			if v.param != "thickness" {
				continue
			}
			for _, t := range v.targets {
				if t.config == c && t.index == bfl && v.hi > v.lo {
					d = math.Min(math.Max(d, v.lo), v.hi)
				}
			}
		}
		cfg.Surfaces[bfl].Thickness = d
		surface.Precompute(cfg.Surfaces)
	}
}

// cloneGlassConfigs copies the config list deeply enough that a combination
// can move curvatures and thicknesses without touching the shared base.
func cloneGlassConfigs(base []optimize.ConfigInput) []optimize.ConfigInput {
	out := make([]optimize.ConfigInput, len(base))
	for i := range base {
		out[i] = base[i]
		out[i].Surfaces = append([]types.Surface(nil), base[i].Surfaces...)
	}
	return out
}

// applyGlassToConfigs substitutes every slot's glass in the given configs.
func applyGlassToConfigs(configs []optimize.ConfigInput, slots []types.SeedGlassSlot, combo []string, gc *glass.Catalog) error {
	for si, slot := range slots {
		mat, err := resolveGlassMaterial(combo[si], gc)
		if err != nil {
			return fmt.Errorf("slot %s: %w", slot.Slot, err)
		}
		bindings := slot.Bindings
		if len(bindings) == 0 {
			bindings = []types.SeedGlassBinding{{Config: slot.Config, Surface: slot.Surface}}
		}
		for _, b := range bindings {
			for ci := range configs {
				if b.Config != "" && configs[ci].ID != b.Config {
					continue
				}
				for k := range configs[ci].Surfaces {
					if configs[ci].Surfaces[k].ID == b.Surface {
						configs[ci].Surfaces[k].Material = mat
					}
				}
			}
		}
	}
	for ci := range configs {
		surface.Precompute(configs[ci].Surfaces)
	}
	return nil
}

// seedGlassLayout is one combination after the glass swap and the repair.
type seedGlassLayout struct {
	configs   []optimize.ConfigInput
	efls      []float64
	eflBefore float64
	eflErr    float64
	change    float64
	axial     float64
	lateral   float64
	color     float64
	reason    string
}

// seedGlassAxialTolerance and seedGlassLateralTolerance turn the paraxial
// colour spans into the dimensionless prefilter metric. They are the budget a
// glass swap may add to the design's own colour.
const (
	seedGlassAxialTolerance   = 0.05 // mm of BFL drift across the design wavelengths
	seedGlassLateralTolerance = 0.02 // mm of chief-ray height drift
)

// prepareGlassCombination swaps the glasses and repairs the layout: the EFL is
// restored from the declared curvature/thickness variables, the image plane is
// put on the paraxial focus, and the paraxial colour spans are measured.
func prepareGlassCombination(base *seedGlassContext, gc *glass.Catalog, slots []types.SeedGlassSlot, combo []string, wls []types.WavelengthSample, adj seedGlassAdjust) seedGlassLayout {
	lay := seedGlassLayout{configs: cloneGlassConfigs(base.configs)}
	if err := applyGlassToConfigs(lay.configs, slots, combo, gc); err != nil {
		lay.reason = err.Error()
		return lay
	}
	ref := base.ref
	wl := seedGlassConfigWavelength(&lay.configs[0], ref)
	if efl, ok := firstOrderEFL(lay.configs[0].Surfaces, paraxial.Indices(lay.configs[0].Surfaces, wl, gc)); ok {
		lay.eflBefore = efl
	}
	if adj.adjust {
		lay.efls, lay.eflErr, lay.change = solveSeedGlassEFL(lay.configs, base.eflTarget, base.vars, gc, ref, 6)
	} else {
		lay.efls = make([]float64, len(lay.configs))
		for c := range lay.configs {
			cwl := seedGlassConfigWavelength(&lay.configs[c], ref)
			if efl, ok := firstOrderEFL(lay.configs[c].Surfaces, paraxial.Indices(lay.configs[c].Surfaces, cwl, gc)); ok {
				lay.efls[c] = efl
			}
			if base.eflTarget[c] > 0 {
				if rel := math.Abs(lay.efls[c]-base.eflTarget[c]) / base.eflTarget[c]; rel > lay.eflErr {
					lay.eflErr = rel
				}
			}
		}
	}
	if adj.refocus {
		refocusSeedGlass(lay.configs, base.vars, gc, ref)
	}
	lay.axial = seedGlassAxialSpan(&lay.configs[0], gc, wls)
	lay.lateral = seedGlassLateralSpan(&lay.configs[0], gc, wls)
	lay.color = math.Hypot(lay.axial/seedGlassAxialTolerance, lay.lateral/seedGlassLateralTolerance)
	return lay
}

// seedGlassAxialSpan is the BFL drift across the design wavelengths: the same
// axial colour the paraxial sweep reports.
func seedGlassAxialSpan(cfg *optimize.ConfigInput, gc *glass.Catalog, wls []types.WavelengthSample) float64 {
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, w := range wls {
		if w.Value <= 0 {
			continue
		}
		nIdx := paraxial.Indices(cfg.Surfaces, w.Value, gc)
		fo := paraxial.FirstOrderWithIndices(cfg.Surfaces, nIdx)
		if !fo.OK || math.IsNaN(fo.BackFocalDistance) || math.IsInf(fo.BackFocalDistance, 0) {
			continue
		}
		if fo.BackFocalDistance < lo {
			lo = fo.BackFocalDistance
		}
		if fo.BackFocalDistance > hi {
			hi = fo.BackFocalDistance
		}
	}
	if hi < lo {
		return 0
	}
	return hi - lo
}

// seedGlassLateralSpan is the chief-ray height drift at the image plane across
// the design wavelengths, measured at the widest field.
func seedGlassLateralSpan(cfg *optimize.ConfigInput, gc *glass.Catalog, wls []types.WavelengthSample) float64 {
	slope := seedGlassWidestFieldSlope(cfg, gc, wls)
	if slope == 0 {
		return 0
	}
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, w := range wls {
		if w.Value <= 0 {
			continue
		}
		h, ok := paraxial.ChiefImageHeight(cfg.Surfaces, w.Value, gc, slope)
		if !ok || math.IsNaN(h) || math.IsInf(h, 0) {
			continue
		}
		if h < lo {
			lo = h
		}
		if h > hi {
			hi = h
		}
	}
	if hi < lo {
		return 0
	}
	return hi - lo
}

// seedGlassWidestFieldSlope is tan(angle) of the widest field. A field
// declared by image height has no angle, so its slope is height/EFL.
func seedGlassWidestFieldSlope(cfg *optimize.ConfigInput, gc *glass.Catalog, wls []types.WavelengthSample) float64 {
	angle, height := 0.0, 0.0
	for _, f := range fieldDefsFromItems(cfg.Fields) {
		if math.Abs(f.Angle) > math.Abs(angle) {
			angle = f.Angle
		}
		if math.Abs(f.ImageHeight) > math.Abs(height) {
			height = f.ImageHeight
		}
	}
	if angle != 0 {
		return math.Tan(angle * math.Pi / 180)
	}
	if height == 0 {
		return 0
	}
	ref := types.DefaultWavelength
	if len(wls) > 0 && wls[0].Value > 0 {
		ref = wls[0].Value
	}
	wl := seedGlassConfigWavelength(cfg, ref)
	if efl, ok := firstOrderEFL(cfg.Surfaces, paraxial.Indices(cfg.Surfaces, wl, gc)); ok && math.Abs(efl) > 1e-9 {
		return height / math.Abs(efl)
	}
	return 0
}

// scoreGlassLayout is the wavelength- and field-weighted spot RMS squared of a
// prepared layout, over every config.
func scoreGlassLayout(input types.Input, configs []optimize.ConfigInput, gc *glass.Catalog, wls []types.WavelengthSample) (float64, float64, string) {
	score := 0.0
	maxSpot := 0.0
	for ci := range configs {
		cfg := configs[ci]
		sys := types.System{Surfaces: append([]types.Surface(nil), cfg.Surfaces...), StopSurface: cfg.StopSurface}
		fields := fieldDefsFromItems(cfg.Fields)
		if len(fields) == 0 {
			fields = []types.FieldDef{{Angle: 0}}
		}
		wavelengths := make([]float64, 0, len(wls))
		weights := make([]float64, 0, len(wls))
		for _, w := range wls {
			if w.Value > 0 {
				wavelengths = append(wavelengths, w.Value)
				wt := w.Weight
				if wt <= 0 {
					wt = 1
				}
				weights = append(weights, wt)
			}
		}
		if len(wavelengths) == 0 {
			wavelengths = []float64{effectiveReferenceWavelength(input.Chief)}
			weights = []float64{1}
		}
		opts := psfOptionsFor(cfg)
		spots, err := psf.ComputeSpot(sys, gc, fields, wavelengths, opts)
		if err != nil {
			return 0, 0, err.Error()
		}
		if len(spots) == 0 {
			return 0, 0, "no spot results"
		}
		wConfig := cfg.Weight
		if wConfig <= 0 {
			wConfig = 1
		}
		for _, sp := range spots {
			wField := 1.0
			if sp.FieldIndex >= 0 && sp.FieldIndex < len(cfg.Fields) {
				wField = cfg.Fields[sp.FieldIndex].Weight
				if wField <= 0 {
					wField = 1
				}
			}
			wWl := 1.0
			for wi, wl := range wavelengths {
				if math.Abs(wl-sp.Wavelength) < 1e-12 && wi < len(weights) {
					wWl = weights[wi]
					break
				}
			}
			rms := sp.SpotRMS
			if math.IsNaN(rms) || math.IsInf(rms, 0) {
				return 0, 0, "non-finite spot"
			}
			score += wConfig * wField * wWl * rms * rms
			if rms > maxSpot {
				maxSpot = rms
			}
		}
	}
	return score, maxSpot, ""
}

// psfOptionsFor is the sweep's fixed spot grid: 32 polar rays at the config's
// prepared pupil, referenced to the config's image surface.
func psfOptionsFor(cfg optimize.ConfigInput) psf.Options {
	opts := psf.Options{NumRays: 32, GridType: types.GridPolar, Pupil: cfg.Pupil}
	opts.ReferenceSurface = cfg.RefSurface
	if opts.ReferenceSurface <= 0 {
		opts.ReferenceSurface = len(cfg.Surfaces) - 1
	}
	return opts
}

// copyAdjustedGeometry writes the repaired curvature and thickness values back
// into the document that will be saved, matching configs and surfaces by id.
func copyAdjustedGeometry(doc *types.Input, configs []optimize.ConfigInput) {
	for ci := range configs {
		cfg := &configs[ci]
		for di := range doc.Configs {
			if doc.Configs[di].ID != cfg.ID {
				continue
			}
			for _, s := range cfg.Surfaces {
				for k := range doc.Configs[di].Surfaces {
					if doc.Configs[di].Surfaces[k].ID == s.ID {
						doc.Configs[di].Surfaces[k].Curvature = s.Curvature
						doc.Configs[di].Surfaces[k].Thickness = s.Thickness
					}
				}
			}
			break
		}
	}
}
