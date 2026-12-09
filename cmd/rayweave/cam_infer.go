package main

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/paraxial"
	"github.com/hiroki/rayweaver/internal/surface"
	"github.com/hiroki/rayweaver/internal/types"
)

// camInference is what --infer / cam.infer reads out of a document: the cam
// airspaces, the EFL target of each solved position, and (when all thickness
// variables agree) the minimum airspace.
type camInference struct {
	Surfaces       []int
	FromVariables  bool
	Targets        map[string]float64
	TargetFallback []string
	Min            float64
	MinUniform     bool
	MinWarning     string
}

// inferCamInference reads the cam declaration out of the optimization section.
// The sources are the document's own declarations, in this order:
//
//   - cam.surfaces: active optimization thickness variables (variables,
//     shared_variables bindings and local_variables), else the airspaces whose
//     thickness differs across the active configs;
//   - cam.targets: each position's active efl equality constraint, else its
//     current |EFL|;
//   - cam.min_airspace: the variables' minimum when every one agrees on a
//     positive value (a mixed declaration is reported, not guessed).
//
// It only reads the document.
func inferCamInference(input *types.Input, selection []int, wavelength float64, gc *glass.Catalog) camInference {
	var inf camInference
	var mins []float64
	var fromVariables bool
	inf.Surfaces, mins, fromVariables = camThicknessVariableIDs(input, selection)
	inf.FromVariables = fromVariables
	if len(inf.Surfaces) == 0 {
		inf.Surfaces = differingThicknessIDs(input.Configs)
	}

	// The minimum is only adopted when every thickness variable declares the
	// same positive value. A mixed declaration (0.2 and 0) is a design
	// decision the document does not settle, so it is reported instead.
	if fromVariables && len(mins) > 0 {
		uniform := true
		for _, m := range mins[1:] {
			if m != mins[0] {
				uniform = false
				break
			}
		}
		switch {
		case uniform && mins[0] > 0:
			inf.Min = mins[0]
			inf.MinUniform = true
		case !uniform:
			inf.MinWarning = fmt.Sprintf(
				"the thickness variables declare different minimum airspaces (%s); pass --min-airspace to choose one",
				formatFloats(mins))
		}
	}

	inf.Targets = make(map[string]float64, len(selection))
	for _, ci := range selection {
		cfg := input.Configs[ci]
		if v, ok := eflConstraintTarget(cfg); ok {
			inf.Targets[cfg.ID] = v
			continue
		}
		v, ok := currentEFL(cfg.Surfaces, wavelength, gc)
		if !ok {
			continue
		}
		inf.Targets[cfg.ID] = v
		inf.TargetFallback = append(inf.TargetFallback, cfg.ID)
	}
	return inf
}

// camThicknessVariableIDs collects the surfaces named by active thickness
// variables and the minimum each variable declares. The second return value is
// ordered by declaration (duplicates removed) so the mixed-minimum warning is
// deterministic.
func camThicknessVariableIDs(input *types.Input, selection []int) (ids []int, mins []float64, ok bool) {
	if input.Optimization == nil {
		return nil, nil, false
	}
	opt := input.Optimization
	seenID := map[int]bool{}
	seenMin := map[float64]bool{}
	// A thickness variable is only a cam candidate when the airspace after the
	// surface is air in every solved position: a glass centre thickness (and a
	// variable on it) is not a gap the cam barrel carries.
	addID := func(id int) bool {
		if id <= 0 || seenID[id] || !airCamSurface(input.Configs, selection, id) {
			return false
		}
		seenID[id] = true
		ids = append(ids, id)
		return true
	}
	addMin := func(v float64) {
		if seenMin[v] {
			return
		}
		seenMin[v] = true
		mins = append(mins, v)
	}
	for _, v := range opt.Variables {
		if !v.Active || v.Target.Param != "thickness" {
			continue
		}
		if addID(v.Target.ID) {
			addMin(v.Min)
			ok = true
		}
	}
	for _, v := range opt.SharedVariables {
		if !v.Active {
			continue
		}
		matched := false
		for _, b := range v.Bindings {
			if b.Param != "thickness" {
				continue
			}
			matched = addID(b.ID) || matched
		}
		if matched {
			addMin(v.Min)
			ok = true
		}
	}
	for _, v := range opt.LocalVariables {
		if !v.Active || v.Target.Param != "thickness" {
			continue
		}
		if addID(v.Target.ID) {
			addMin(v.Min)
			ok = true
		}
	}
	sort.Ints(ids)
	if len(ids) == 0 {
		return nil, nil, false
	}
	return ids, mins, ok
}

// airCamSurface reports whether the airspace following id is air in every
// selected config (and exists there).
func airCamSurface(configs []types.Config, selection []int, id int) bool {
	if len(selection) == 0 {
		return false
	}
	for _, ci := range selection {
		found := false
		for _, s := range configs[ci].Surfaces {
			if s.ID != id {
				continue
			}
			if !s.Material.IsAir() {
				return false
			}
			found = true
			break
		}
		if !found {
			return false
		}
	}
	return true
}

// differingThicknessIDs returns the surfaces present in every active config
// whose thickness differs between them, in ascending order.
func differingThicknessIDs(configs []types.Config) []int {
	var active []int
	for i := range configs {
		if configs[i].Active {
			active = append(active, i)
		}
	}
	if len(active) < 2 {
		return nil
	}
	values := map[int][]float64{}
	present := map[int]int{}
	for _, ci := range active {
		seen := map[int]bool{}
		for _, s := range configs[ci].Surfaces {
			if seen[s.ID] {
				continue
			}
			seen[s.ID] = true
			values[s.ID] = append(values[s.ID], s.Thickness)
			present[s.ID]++
		}
	}
	var ids []int
	for id, vals := range values {
		if present[id] != len(active) || len(vals) < 2 || !airCamSurface(configs, active, id) {
			continue
		}
		differs := false
		for _, v := range vals[1:] {
			if math.Abs(v-vals[0]) > 1e-9 {
				differs = true
				break
			}
		}
		if differs {
			ids = append(ids, id)
		}
	}
	sort.Ints(ids)
	return ids
}

// eflConstraintTarget returns the position's active efl equality target.
func eflConstraintTarget(cfg types.Config) (float64, bool) {
	for _, c := range cfg.Constraints {
		if !c.Active || c.Measure != types.MeasureEFL {
			continue
		}
		if c.Kind != types.ConstraintEquality && c.Kind != "" {
			continue
		}
		return c.Target, true
	}
	return 0, false
}

// currentEFL computes the position's paraxial |EFL| for the target fallback.
func currentEFL(surfaces []types.Surface, wavelength float64, gc *glass.Catalog) (float64, bool) {
	cp := append([]types.Surface{}, surfaces...)
	surface.Precompute(cp)
	p := paraxial.Compute(types.System{Surfaces: cp}, wavelength, gc, 0, nil)
	efl := math.Abs(p.FocalLength)
	if efl <= 0 {
		return 0, false
	}
	return efl, true
}

// camSurfacesHint names the surfaces an absent cam.surfaces could use, so the
// error message can point at --infer or a copyable declaration.
func camSurfacesHint(input *types.Input, selection []int) string {
	ids, _, _ := camThicknessVariableIDs(input, selection)
	source := "the document's thickness variables"
	if len(ids) == 0 {
		ids = differingThicknessIDs(input.Configs)
		source = "the airspaces that differ across configs"
	}
	if len(ids) == 0 {
		return ""
	}
	return fmt.Sprintf("; %s are %v — pass --infer or add cam.surfaces: %v", source, ids, ids)
}

// formatFloats renders the declared minimums deterministically.
func formatFloats(vs []float64) string {
	parts := make([]string, len(vs))
	for i, v := range vs {
		parts[i] = fmt.Sprintf("%g", v)
	}
	return strings.Join(parts, ", ")
}

// sameSurfaceList reports whether two surface lists are identical in order.
func sameSurfaceList(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// activeThicknessVariableIDs returns the surfaces an active thickness variable
// drives, across all three declaration forms.
func activeThicknessVariableIDs(opt *types.OptimizationConfig) map[int]bool {
	ids := map[int]bool{}
	for _, v := range opt.Variables {
		if v.Active && v.Target.Param == "thickness" {
			ids[v.Target.ID] = true
		}
	}
	for _, v := range opt.SharedVariables {
		if !v.Active {
			continue
		}
		for _, b := range v.Bindings {
			if b.Param == "thickness" {
				ids[b.ID] = true
			}
		}
	}
	for _, v := range opt.LocalVariables {
		if v.Active && v.Target.Param == "thickness" {
			ids[v.Target.ID] = true
		}
	}
	return ids
}

// warnCamVariableOverlap reports the surfaces owned by both the cam and an
// active optimization variable. With cam_solve the cam overrides the variable
// every evaluation; without it the optimizer moves the cam solution away.
func warnCamVariableOverlap(input *types.Input) {
	if input.Optimization == nil || len(input.Cam.Surfaces) == 0 {
		return
	}
	ids := activeThicknessVariableIDs(input.Optimization)
	var overlap []int
	for _, id := range input.Cam.Surfaces {
		if ids[id] {
			overlap = append(overlap, id)
		}
	}
	if len(overlap) == 0 {
		return
	}
	if input.Optimization.CamSolve {
		errOut("Warning: surfaces %v are cam airspaces and active variables; optimization.cam_solve overrides them every evaluation", overlap)
		return
	}
	errOut("Warning: surfaces %v are cam airspaces and active variables; optimize without cam_solve will move them away from the cam (enable optimization.cam_solve or deactivate them)", overlap)
}
