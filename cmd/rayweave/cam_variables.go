package main

import (
	"fmt"
	"strings"

	"github.com/onohiroki/rayweaver/internal/cam"
	"github.com/onohiroki/rayweaver/internal/clispec"
	"github.com/onohiroki/rayweaver/internal/types"
)

// camVariablesMode says what cam prune does with the thickness variables of an
// airspace it fixed.
type camVariablesMode int

const (
	// camVariablesDeactivate sets active: false, so the variable is kept for
	// inspection but no longer drives the optimizer.
	camVariablesDeactivate camVariablesMode = iota
	// camVariablesKeep leaves the variable active and warns.
	camVariablesKeep
	// camVariablesRemove deletes the variable (and its links).
	camVariablesRemove
)

// resolveCamVariables reads --variables. --variables is a cam prune flag, not a
// document setting; its effect is the repaired optimization section.
func resolveCamVariables(flags *clispec.Options) camVariablesMode {
	switch flags.String("variables") {
	case "", "deactivate":
		return camVariablesDeactivate
	case "keep":
		return camVariablesKeep
	case "remove":
		return camVariablesRemove
	default:
		errExitf("Error: --variables must be deactivate, keep or remove (got %q)", flags.String("variables"))
		return camVariablesDeactivate
	}
}

// camVariableRef is one repaired variable, for the warning.
type camVariableRef struct {
	kind    string
	name    string
	surface int
}

// repairCamVariables reconciles the optimization variables with a reduced cam
// set: a gap the prune fixed must not stay a free thickness variable, or the
// next --infer would put it back and a later optimize would move it. Casks
// (variable_links) that source a repaired variable are repaired too, because a
// dangling link is silently applied as zero by the optimizer.
func repairCamVariables(input *types.Input, dropped []cam.DroppedAirspace, mode camVariablesMode, fix cam.FixPolicy) {
	if fix == cam.FixKeep {
		errOut("Warning: --fix keep leaves the dropped airspaces moving, so their thickness variables are left alone")
		return
	}
	ids := make(map[int]bool, len(dropped))
	for _, d := range dropped {
		if d.Uniform {
			ids[d.Surface] = true
		}
	}
	if len(ids) == 0 {
		return
	}
	if input.Optimization == nil {
		return
	}
	opt := input.Optimization

	if mode == camVariablesKeep {
		refs := collectCamVariableRefs(opt, ids)
		if len(refs) > 0 {
			errOut("Warning: --variables keep leaves active thickness variables on the fixed airspaces (%s); optimize would move them", formatCamVariableRefs(refs))
		}
		return
	}

	verb := "deactivated"
	if mode == camVariablesRemove {
		verb = "removed"
	}
	dead := map[string]bool{}
	var refs []camVariableRef

	// optimization.variables (the single-config form).
	if mode == camVariablesRemove {
		kept := opt.Variables[:0]
		for _, v := range opt.Variables {
			if v.Active && v.Target.Param == "thickness" && ids[v.Target.ID] {
				refs = append(refs, camVariableRef{kind: "variable", name: v.Name, surface: v.Target.ID})
				if v.Name != "" {
					dead[v.Name] = true
				}
				continue
			}
			kept = append(kept, v)
		}
		opt.Variables = kept
	} else {
		for i := range opt.Variables {
			v := &opt.Variables[i]
			if !v.Active || v.Target.Param != "thickness" || !ids[v.Target.ID] {
				continue
			}
			v.Active = false
			refs = append(refs, camVariableRef{kind: "variable", name: v.Name, surface: v.Target.ID})
			if v.Name != "" {
				dead[v.Name] = true
			}
		}
	}

	// optimization.shared_variables: a shared variable is one value across
	// configs, so one fixed binding fixes the whole variable.
	if mode == camVariablesRemove {
		kept := opt.SharedVariables[:0]
		for _, v := range opt.SharedVariables {
			matched := sharedThicknessMatches(v, ids)
			if v.Active && len(matched) > 0 {
				if v.Name != "" {
					dead[v.Name] = true
				}
				for _, id := range matched {
					refs = append(refs, camVariableRef{kind: "shared variable", name: v.Name, surface: id})
				}
				continue
			}
			kept = append(kept, v)
		}
		opt.SharedVariables = kept
	} else {
		for i := range opt.SharedVariables {
			v := &opt.SharedVariables[i]
			if !v.Active {
				continue
			}
			matched := sharedThicknessMatches(*v, ids)
			if len(matched) == 0 {
				continue
			}
			v.Active = false
			if v.Name != "" {
				dead[v.Name] = true
			}
			for _, id := range matched {
				refs = append(refs, camVariableRef{kind: "shared variable", name: v.Name, surface: id})
			}
		}
	}

	// optimization.local_variables.
	if mode == camVariablesRemove {
		kept := opt.LocalVariables[:0]
		for _, v := range opt.LocalVariables {
			if v.Active && v.Target.Param == "thickness" && ids[v.Target.ID] {
				refs = append(refs, camVariableRef{kind: "local variable", name: v.Name, surface: v.Target.ID})
				if v.Name != "" {
					dead[v.Name] = true
				}
				continue
			}
			kept = append(kept, v)
		}
		opt.LocalVariables = kept
	} else {
		for i := range opt.LocalVariables {
			v := &opt.LocalVariables[i]
			if !v.Active || v.Target.Param != "thickness" || !ids[v.Target.ID] {
				continue
			}
			v.Active = false
			refs = append(refs, camVariableRef{kind: "local variable", name: v.Name, surface: v.Target.ID})
			if v.Name != "" {
				dead[v.Name] = true
			}
		}
	}

	for _, r := range refs {
		errOut("Warning: cam prune %s %s %q (surface %d thickness) because the airspace is fixed",
			verb, r.kind, r.name, r.surface)
	}
	cascadeCamVariableLinks(opt, dead, mode)
}

// sharedThicknessMatches returns the bindings of v that target a thickness in
// ids.
func sharedThicknessMatches(v types.SharedVariable, ids map[int]bool) []int {
	var matched []int
	for _, b := range v.Bindings {
		if b.Param == "thickness" && ids[b.ID] {
			matched = append(matched, b.ID)
		}
	}
	return matched
}

// cascadeCamVariableLinks repairs variable_links whose source was just
// deactivated or removed, transitively. A link whose source name is missing is
// silently applied as zero by the optimizer, so leaving one behind would inject
// a bogus value rather than fail loudly.
func cascadeCamVariableLinks(opt *types.OptimizationConfig, dead map[string]bool, mode camVariablesMode) {
	if len(dead) == 0 {
		return
	}
	for {
		changed := false
		if mode == camVariablesRemove {
			kept := opt.VariableLinks[:0]
			for _, lk := range opt.VariableLinks {
				if lk.Active && dead[lk.Source] {
					errOut("Warning: cam prune removed variable link %q (source %q) because its source was removed", lk.Name, lk.Source)
					if lk.Name != "" {
						dead[lk.Name] = true
					}
					changed = true
					continue
				}
				kept = append(kept, lk)
			}
			opt.VariableLinks = kept
		} else {
			for i := range opt.VariableLinks {
				lk := &opt.VariableLinks[i]
				if !lk.Active || !dead[lk.Source] {
					continue
				}
				lk.Active = false
				if lk.Name != "" {
					dead[lk.Name] = true
				}
				changed = true
				errOut("Warning: cam prune deactivated variable link %q (source %q) because its source was deactivated", lk.Name, lk.Source)
			}
		}
		if !changed {
			return
		}
	}
}

// collectCamVariableRefs lists the active thickness variables that target ids.
func collectCamVariableRefs(opt *types.OptimizationConfig, ids map[int]bool) []camVariableRef {
	var refs []camVariableRef
	for _, v := range opt.Variables {
		if v.Active && v.Target.Param == "thickness" && ids[v.Target.ID] {
			refs = append(refs, camVariableRef{kind: "variable", name: v.Name, surface: v.Target.ID})
		}
	}
	for _, v := range opt.SharedVariables {
		if !v.Active {
			continue
		}
		for _, id := range sharedThicknessMatches(v, ids) {
			refs = append(refs, camVariableRef{kind: "shared variable", name: v.Name, surface: id})
		}
	}
	for _, v := range opt.LocalVariables {
		if v.Active && v.Target.Param == "thickness" && ids[v.Target.ID] {
			refs = append(refs, camVariableRef{kind: "local variable", name: v.Name, surface: v.Target.ID})
		}
	}
	return refs
}

// formatCamVariableRefs renders refs deterministically for a warning.
func formatCamVariableRefs(refs []camVariableRef) string {
	parts := make([]string, 0, len(refs))
	for _, r := range refs {
		name := r.name
		if name == "" {
			name = "(unnamed)"
		}
		parts = append(parts, fmt.Sprintf("%s %q (surface %d)", r.kind, name, r.surface))
	}
	return strings.Join(parts, "; ")
}

// activeThicknessVariableIDs returns the surfaces an active thickness variable
