package main

import (
	"fmt"
	"math"
	"sort"
	"strconv"

	"github.com/onohiroki/rayweaver/internal/chief"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/types"
)

// seedHandover rewrites a saved seed for the stage after it. A camera zoom is
// one prescription with positions derived by the cam; once the seed has chosen
// the wide layout and the cam has solved the long positions, the cam's answer
// is a *value*, not something to re-solve. So:
//
//   - every long position's cam airspaces become its own thickness variables,
//     at the cam's values, with the seed's airspace bounds;
//   - the drawn config's airspaces stay its own: a variable that bound one to
//     both positions is split, so moving the wide gap no longer drags the long
//     gap with it;
//   - the document no longer carries `cam:` or `optimization.cam_solve`, so a
//     following `optimize` / `escape` cannot overwrite the solved airspaces.
//
// The element thicknesses stay shared: one piece of glass has one thickness.
func seedHandover(input *types.Input, ctx *seedContext, geo map[string][]types.Surface) {
	if input == nil || input.Optimization == nil || ctx == nil || len(ctx.configs) < 2 {
		return
	}
	camSurfaces := seedCamSurfaceIDs(input)
	if len(camSurfaces) == 0 {
		return
	}
	opt := input.Optimization
	drawID := ctx.configs[0].ID
	longIDs := make([]string, 0, len(ctx.configs)-1)
	for i := 1; i < len(ctx.configs); i++ {
		longIDs = append(longIDs, ctx.configs[i].ID)
	}
	// The back-focal airspace is the cam surface whose next surface is the
	// image plane; it gets the camera window rather than the airspace ceiling.
	camBFD := make(map[string]int, len(ctx.configs))
	for i := range ctx.configs {
		id := ctx.configs[i].ID
		imagePlane := seedImagePlane(input, geo[id])
		for _, sid := range camSurfaces {
			if seedNextSurfaceID(geo[id], sid) == imagePlane {
				camBFD[id] = sid
				break
			}
		}
	}

	used := seedVariableNames(opt)
	seedSplitAirspaces(input, ctx, geo, opt, camSurfaces, drawID, longIDs, camBFD, used)

	// The long positions' cam airspaces are now design freedom.
	for _, id := range longIDs {
		for _, sid := range camSurfaces {
			bfd := sid == camBFD[id]
			if i := seedLocalThickness(opt, id, sid); i >= 0 {
				// A document that already declares it keeps its name; only the
				// bounds are made to contain the value the seed wrote.
				lo, hi := seedHandoverBounds(input, ctx, geo, id, bfd, sid)
				lv := &opt.LocalVariables[i]
				lv.Min = math.Min(lv.Min, lo)
				lv.Max = math.Max(lv.Max, hi)
				continue
			}
			name := seedFreeName(used, seedAirspaceName(longNamePrefix, sid, bfd))
			used[name] = true
			lo, hi := seedHandoverBounds(input, ctx, geo, id, bfd, sid)
			opt.LocalVariables = append(opt.LocalVariables, types.LocalVariableDef{
				Name:   name,
				Config: id,
				Target: types.VariableTarget{Type: "surface", ID: sid, Param: "thickness"},
				Min:    lo,
				Max:    hi,
				Active: true,
			})
		}
	}

	// A gap that a materialized stop splits no longer has the seed's airspace
	// floor on its element side: the screened piece (the gap from the element to
	// the iris) can be thinner than min_gap, and the real clearance is measured
	// across the stop by the rim_gap constraint. Widen that box so the handover
	// describes the lens it actually saved.
	seedWidenSplitGaps(opt, geo)
	seedKeepDrawnEPD(input)
	if ctx != nil && ctx.stopEnabled {
		seedHandoverStop(input, ctx.gc)
	}

	// The cam has delivered its answer; re-solving it would overwrite the
	// airspaces the seed just wrote.
	opt.CamSolve = false
	input.Cam = nil
}

// seedKeepDrawnEPD drops an inherited entrance_pupil_diameter target from every
// position but the drawn one (config 0). The iris is one piece of hardware with
// one diameter, so only the drawn position states the pupil spec; keeping a
// second target would pull the shared stop diameter away from the aperture the
// drawn position must deliver. The other positions' F-number is free.
func seedKeepDrawnEPD(input *types.Input) {
	if input == nil || len(input.Configs) < 2 {
		return
	}
	var doc []types.ConstraintOperand
	docEPD := false
	if input.Optimization != nil {
		doc = input.Optimization.Constraints
		for _, c := range doc {
			if c.Measure == types.MeasureEntrancePupilDiameter {
				docEPD = true
				break
			}
		}
	}
	for ci := 1; ci < len(input.Configs); ci++ {
		cfg := &input.Configs[ci]
		src := cfg.Constraints
		if len(src) == 0 {
			// A config without its own list inherits the document-wide one; the
			// strip has to materialise that list or the target survives.
			if !docEPD {
				continue
			}
			src = doc
		}
		kept := make([]types.ConstraintOperand, 0, len(src))
		for _, c := range src {
			if c.Measure == types.MeasureEntrancePupilDiameter {
				continue
			}
			kept = append(kept, c)
		}
		cfg.Constraints = kept
	}
}

// seedHandoverEPD resolves the entrance-pupil diameter a document states: an
// entrance_pupil_diameter as given, and an f_number or numerical_aperture
// through the drawn config's paraxial EFL (the conversion chief, paraxial and
// the optimiser share). A document that states none of the three has no
// aperture to hand over, and the caller says so instead of inventing one.
func seedHandoverEPD(input *types.Input, gc *glass.Catalog) (float64, error) {
	if input == nil || len(input.Configs) == 0 {
		return 0, fmt.Errorf("the handover needs a config to resolve the entrance pupil")
	}
	cfg := input.Configs[0]
	a := cfg.Aperture
	if a == nil || a.IsZero() {
		a = nil
		if input.Chief != nil {
			a = input.Chief.Aperture
		}
	}
	if a == nil || a.IsZero() {
		return 0, fmt.Errorf("no entrance pupil stated: set chief.aperture to entrance_pupil_diameter, f_number or numerical_aperture")
	}
	wl := types.DefaultWavelength
	if input.Chief != nil && input.Chief.ReferenceWavelength > 0 {
		wl = input.Chief.ReferenceWavelength
	}
	epd, err := chief.ApertureDiameter(a, cfg.Surfaces, wl, gc)
	if err != nil {
		return 0, err
	}
	if epd <= 0 {
		return 0, fmt.Errorf("the document's aperture resolves to no entrance-pupil diameter")
	}
	return epd, nil
}

// seedHandoverStop keeps the seed's physical stop for the next stage. The stop
// is one rigid plane: its rear offset (its own thickness) stays constant in
// every config, the front air gap is the degree of freedom, and the diameter
// is one shared variable bound across all configs (a real iris). The pupil
// position is a geometry consequence, never a free ep variable.
func seedHandoverStop(input *types.Input, gc *glass.Catalog) {
	if input == nil || declaredStopSurface(input) <= 0 || input.Optimization == nil {
		return
	}
	// Resolve the stated pupil before the aperture is dropped below: a stop
	// surface without a diameter falls back to it.
	epd, epdErr := seedHandoverEPD(input, gc)
	stopID := declaredStopSurface(input)
	opt := input.Optimization
	// The stop is the iris: chief.pupil says so, and no entrance-pupil
	// variable may reopen the position.
	input.Chief.Pupil = &types.PupilConfig{
		Mode:        types.PupilModeApertureStop,
		StopSurface: stopID,
	}
	// The stop is now hardware: its fixed diameter is the brightness. A
	// document-wide (or per-config) aperture would re-solve the hole from the
	// EPD in every position — two diameters for one iris — and fight the
	// shared stop_diameter variable below. Only the drawn position's EPD
	// target survives, as its optimization constraint.
	input.Chief.Aperture = nil
	for ci := range input.Configs {
		input.Configs[ci].Aperture = nil
	}
	local := opt.LocalVariables[:0]
	for _, lv := range opt.LocalVariables {
		if _, ok := types.PupilVariableParam(lv.Target); ok {
			continue
		}
		// The stop plane itself is rigid: its thickness (rear offset) and
		// curvature are not design variables. Its diameter is driven by the
		// shared stop_diameter variable below.
		if lv.Target.Type == "surface" && lv.Target.ID == stopID {
			continue
		}
		local = append(local, lv)
	}
	opt.LocalVariables = local
	// Drop any shared variable that binds the stop (the diameter shared var
	// is re-created below).
	shared := opt.SharedVariables[:0]
	for _, sv := range opt.SharedVariables {
		bindsStop := false
		for _, b := range sv.Bindings {
			if b.ID == stopID {
				bindsStop = true
				break
			}
		}
		if !bindsStop {
			shared = append(shared, sv)
		}
	}
	opt.SharedVariables = shared

	// One iris, one diameter: the drawn position (config 0) sizes the stop and
	// every other position carries the same physical hole. Writing it here keeps
	// the document consistent before the optimizer applies the shared variable,
	// whose initial value is the first binding's — also the drawn position.
	var refD float64
	for si := range input.Configs[0].Surfaces {
		if input.Configs[0].Surfaces[si].ID == stopID {
			refD = input.Configs[0].Surfaces[si].Diameter
			break
		}
	}
	if refD > 0 {
		for ci := 1; ci < len(input.Configs); ci++ {
			for si := range input.Configs[ci].Surfaces {
				if input.Configs[ci].Surfaces[si].ID == stopID {
					input.Configs[ci].Surfaces[si].Diameter = refD
					break
				}
			}
		}
	}

	// One shared diameter variable: the iris is one piece of hardware.
	used := seedVariableNames(opt)
	name := seedFreeName(used, "stop_diameter")
	bindings := make([]types.SharedVariableBinding, 0, len(input.Configs))
	minD, maxD := math.MaxFloat64, 0.0
	for ci := range input.Configs {
		cfg := &input.Configs[ci]
		for si := range cfg.Surfaces {
			if cfg.Surfaces[si].ID != stopID {
				continue
			}
			d := cfg.Surfaces[si].Diameter
			if d <= 0 {
				if epdErr != nil {
					errExitf("Error: %v", epdErr)
				}
				d = epd
			}
			if d < minD {
				minD = d
			}
			if d > maxD {
				maxD = d
			}
			bindings = append(bindings, types.SharedVariableBinding{Config: cfg.ID, ID: stopID, Param: "diameter"})
			break
		}
	}
	if len(bindings) == 0 {
		return
	}
	if minD == math.MaxFloat64 {
		minD, maxD = 2, 40
	}
	lo := math.Max(1.0, minD*0.5)
	hi := math.Max(maxD*2.0, minD+1.0)
	opt.SharedVariables = append(opt.SharedVariables, types.SharedVariable{
		Name:     name,
		Min:      lo,
		Max:      hi,
		Active:   true,
		Bindings: bindings,
	})
}

// seedWidenSplitGaps lowers the floor of a thickness variable whose gap is
// split by a plane stop to 0.
func seedWidenSplitGaps(opt *types.OptimizationConfig, geo map[string][]types.Surface) {
	for i := range opt.LocalVariables {
		lv := &opt.LocalVariables[i]
		if lv.Target.Type != "surface" || lv.Target.Param != "thickness" {
			continue
		}
		surfaces := geo[lv.Config]
		for j := range surfaces {
			if surfaces[j].ID != lv.Target.ID || j+1 >= len(surfaces) {
				continue
			}
			if surfaces[j+1].Role == "stop" && surfaces[j+1].Material.IsAir() {
				lv.Min = math.Min(lv.Min, 0)
			}
			break
		}
	}
}

const (
	wideNamePrefix = "w"
	longNamePrefix = "t"
)

// seedCamSurfaceIDs is the document's cam variable set, sorted so a save is
// reproducible.
func seedCamSurfaceIDs(input *types.Input) []int {
	if input.Cam == nil {
		return nil
	}
	out := append([]int{}, input.Cam.Surfaces...)
	sort.Ints(out)
	return out
}

// seedImagePlane resolves the image plane the handover treats as the back-focal
// surface's neighbour.
func seedImagePlane(input *types.Input, surfaces []types.Surface) int {
	if input.Cam != nil && input.Cam.ImagePlane > 0 {
		return input.Cam.ImagePlane
	}
	if input.Chief != nil && input.Chief.ReferenceSurface > 0 {
		return input.Chief.ReferenceSurface
	}
	if len(surfaces) > 0 {
		return surfaces[len(surfaces)-1].ID
	}
	return 0
}

func seedNextSurfaceID(surfaces []types.Surface, id int) int {
	for i := range surfaces {
		if surfaces[i].ID == id {
			if i+1 < len(surfaces) {
				return surfaces[i+1].ID
			}
			return 0
		}
	}
	return 0
}

// seedHandoverBounds is the box a handover airspace variable gets: the seed's
// airspace floor to the cam's ceiling, and for the back focal distance the
// camera window the gate named.
func seedHandoverBounds(input *types.Input, ctx *seedContext, geo map[string][]types.Surface, cfgID string, bfd bool, surface int) (float64, float64) {
	lo := ctx.minGap
	if lo <= 0 {
		lo = 0.05
	}
	value := 0.0
	for _, s := range geo[cfgID] {
		if s.ID == surface {
			value = s.Thickness
			break
		}
	}
	if bfd {
		if r, ok := ctx.bfdByConfig[cfgID]; ok && r[1] > r[0] {
			if r[0] > lo {
				lo = r[0]
			}
			return lo, math.Max(r[1], value)
		}
		return lo, math.Max(math.Max(100, value*1.2), lo+1)
	}
	hi := 0.0
	if input.Cam != nil {
		hi = input.Cam.MaxAirspace
	}
	if hi <= lo {
		hi = ctx.maxGap
	}
	if hi <= lo {
		hi = math.Max(math.Max(value*2, lo+10), value)
	}
	return lo, math.Max(hi, value)
}

func seedAirspaceName(prefix string, surface int, bfd bool) string {
	if bfd {
		return prefix + "_bfd"
	}
	return prefix + "_a" + strconv.Itoa(surface)
}

// seedVariableNames collects every name in the document's variable set, so a
// new airspace variable does not collide with an existing one.
func seedVariableNames(opt *types.OptimizationConfig) map[string]bool {
	out := make(map[string]bool)
	for i := range opt.SharedVariables {
		out[opt.SharedVariables[i].Name] = true
	}
	for i := range opt.LocalVariables {
		out[opt.LocalVariables[i].Name] = true
	}
	for i := range opt.Variables {
		out[opt.Variables[i].Name] = true
	}
	for i := range opt.VariableLinks {
		out[opt.VariableLinks[i].Name] = true
	}
	return out
}

func seedFreeName(used map[string]bool, base string) string {
	if !used[base] {
		return base
	}
	for i := 2; ; i++ {
		name := base + "_" + strconv.Itoa(i)
		if !used[name] {
			return name
		}
	}
}

// seedLocalThickness finds the local variable that already moves one config's
// airspace (its target is the surface's thickness).
func seedLocalThickness(opt *types.OptimizationConfig, cfgID string, surface int) int {
	for i := range opt.LocalVariables {
		lv := &opt.LocalVariables[i]
		if lv.Config == cfgID && lv.Target.Type == "surface" && lv.Target.ID == surface && lv.Target.Param == "thickness" {
			return i
		}
	}
	return -1
}

// seedSplitAirspaces removes every airspace binding from the shared variables
// and gives each position its own local copy. The drawn config's copy keeps the
// declared bounds (its layout is what the samples drew); the long positions'
// copies get the handover bounds.
func seedSplitAirspaces(input *types.Input, ctx *seedContext, geo map[string][]types.Surface, opt *types.OptimizationConfig, camSurfaces []int, drawID string, longIDs []string, camBFD map[string]int, used map[string]bool) {
	isCam := make(map[int]bool, len(camSurfaces))
	for _, id := range camSurfaces {
		isCam[id] = true
	}
	out := make([]types.SharedVariable, 0, len(opt.SharedVariables))
	for i := range opt.SharedVariables {
		sv := opt.SharedVariables[i]
		var keep, air []types.SharedVariableBinding
		for _, b := range sv.Bindings {
			if b.Param == "thickness" && isCam[b.ID] {
				air = append(air, b)
				continue
			}
			keep = append(keep, b)
		}
		if len(air) == 0 {
			out = append(out, sv)
			continue
		}
		if len(keep) > 0 {
			sv.Bindings = keep
			out = append(out, sv)
		}
		for _, b := range air {
			if seedLocalThickness(opt, b.Config, b.ID) >= 0 {
				continue
			}
			bfd := b.ID == camBFD[b.Config]
			prefix := longNamePrefix
			lo, hi := seedHandoverBounds(input, ctx, geo, b.Config, bfd, b.ID)
			if b.Config == drawID {
				// The wide end's own gap: it is what the samples drew, so it
				// keeps the declared bounds.
				prefix = wideNamePrefix
				lo, hi = sv.Min, sv.Max
			}
			name := seedFreeName(used, seedAirspaceName(prefix, b.ID, bfd))
			used[name] = true
			opt.LocalVariables = append(opt.LocalVariables, types.LocalVariableDef{
				Name:   name,
				Config: b.Config,
				Target: types.VariableTarget{Type: "surface", ID: b.ID, Param: "thickness"},
				Min:    lo,
				Max:    hi,
				Active: true,
			})
		}
	}
	opt.SharedVariables = out
}
