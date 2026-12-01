package main

import (
	"math"
	"sort"
	"strconv"

	"github.com/hiroki/rayweaver/internal/chief"
	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/paraxial"
	"github.com/hiroki/rayweaver/internal/surface"
	"github.com/hiroki/rayweaver/internal/types"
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

	// The cam has delivered its answer; re-solving it would overwrite the
	// airspaces the seed just wrote.
	opt.CamSolve = false
	input.Cam = nil
}

// seedRestoreVirtualPupil replaces a materialized plane stop with the entrance
// pupil it delivers. A zoom's pupil is a specification — one plane and one
// diameter for every position — and a single physical stop cannot deliver the
// same entrance pupil at two focal lengths (it images through the wide's front
// group, not the tele's). The saved stop is therefore undone for the handover:
// its thickness goes back into the air gap in front of it, and
// chief.pupil_model carries the entrance pupil the stop was solved for.
//
// It returns the delivered entrance-pupil Z.
func seedRestoreVirtualPupil(input *types.Input, gc *glass.Catalog, wl float64) (float64, bool) {
	if input == nil || input.Chief == nil || input.Chief.StopSurface <= 0 || len(input.Configs) == 0 {
		return 0, false
	}
	stop := input.Chief.StopSurface
	wide := input.Configs[0].Surfaces
	surfaces := append([]types.Surface{}, wide...)
	surface.Precompute(surfaces)
	pr := paraxial.Compute(types.System{Surfaces: surfaces, StopSurface: stop}, wl, gc, 0, nil)
	epz, ok := chief.StopEntrancePupilZ(surfaces, stop, wl, gc)
	if !ok || pr.EntrancePupilDiameter <= 0 {
		return 0, false
	}
	for ci := range input.Configs {
		input.Configs[ci].Surfaces = removeStopSurface(input.Configs[ci].Surfaces, stop)
	}
	input.Chief.StopSurface = 0
	input.Chief.PupilModel = &types.PupilModelConfig{
		Mode:          "virtual_entrance_pupil",
		AxialPosition: epz,
		Diameter:      pr.EntrancePupilDiameter,
	}
	seedDropStopVariables(input.Optimization, stop)
	return epz, true
}

// removeStopSurface deletes the stop plane from one config's surface list and
// returns the air gap it split to the surface in front of it.
func removeStopSurface(surfaces []types.Surface, stopID int) []types.Surface {
	out := make([]types.Surface, 0, len(surfaces))
	for i := range surfaces {
		if surfaces[i].ID != stopID {
			out = append(out, surfaces[i])
			continue
		}
		if n := len(out); n > 0 {
			out[n-1].Thickness += surfaces[i].Thickness
		}
	}
	return out
}

// seedDropStopVariables removes variables that targeted the stop plane.
func seedDropStopVariables(opt *types.OptimizationConfig, stopID int) {
	if opt == nil {
		return
	}
	local := opt.LocalVariables[:0]
	for _, lv := range opt.LocalVariables {
		if lv.Target.Type == "surface" && lv.Target.ID == stopID {
			continue
		}
		local = append(local, lv)
	}
	opt.LocalVariables = local
	shared := opt.SharedVariables[:0]
	for _, sv := range opt.SharedVariables {
		keep := sv.Bindings[:0]
		for _, b := range sv.Bindings {
			if b.ID == stopID {
				continue
			}
			keep = append(keep, b)
		}
		if len(keep) == 0 {
			continue
		}
		sv.Bindings = keep
		shared = append(shared, sv)
	}
	opt.SharedVariables = shared
}

// seedEnsurePupilVariable gives the handover back the pupil position as design
// freedom: the seed's saved document dropped it when the stop was materialized,
// and the campaign searched it over [-10, 100] mm.
func seedEnsurePupilVariable(opt *types.OptimizationConfig, wide string) {
	if opt == nil {
		return
	}
	for i := range opt.LocalVariables {
		lv := &opt.LocalVariables[i]
		if lv.Target.Type == "pupil_model" && lv.Target.Param == "axial_position" {
			return
		}
	}
	name := seedFreeName(seedVariableNames(opt), "ep")
	opt.LocalVariables = append(opt.LocalVariables, types.LocalVariableDef{
		Name:   name,
		Config: wide,
		Target: types.VariableTarget{Type: "pupil_model", ID: 0, Param: "axial_position"},
		Min:    -10,
		Max:    100,
		Active: true,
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
