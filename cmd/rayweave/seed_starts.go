package main

import (
	"fmt"

	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

// parseSeedSelection reads the handover list from the raw pipeline document.
// The section is an Output-level one, and escape / pso parse the document as an
// Input, so it has to be read before the Input parse drops it.
func parseSeedSelection(data []byte) *types.SeedSelectionResult {
	if len(data) == 0 {
		return nil
	}
	var doc struct {
		SeedSelection *types.SeedSelectionResult `yaml:"seed_selection_result,omitempty"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil
	}
	return doc.SeedSelection
}

// resolveSeedStarts maps a `seed select` handover's starts onto the model's
// variable vector, so escape and pso can begin each worker at a different
// point. limit > 0 keeps only the first N starts; disabled ignores the list.
//
// The list is checked against the document's own variable definitions: an
// unknown name, a different param or surface, or a value outside its box is an
// error. A start that silently did not apply would run the document's single
// start and look like a multi-start run that found nothing new.
func resolveSeedStarts(sel *types.SeedSelectionResult, model dls.Model, limit int, disabled bool) ([][]float64, error) {
	if disabled || sel == nil {
		return nil, nil
	}
	seeds := sel.Seeds
	if limit > 0 && limit < len(seeds) {
		seeds = seeds[:limit]
	}
	if len(seeds) == 0 {
		return nil, nil
	}
	vars := model.Variables()
	base := model.InitialState()
	if len(vars) != len(base) {
		return nil, fmt.Errorf("the model reports %d variables but a %d-long start vector", len(vars), len(base))
	}
	byName := make(map[string]int, len(vars))
	for i, v := range vars {
		byName[v.Name] = i
	}
	out := make([][]float64, 0, len(seeds))
	for si, s := range seeds {
		x := append([]float64{}, base...)
		for _, st := range s.Variables {
			i, ok := byName[st.Name]
			if !ok {
				return nil, fmt.Errorf("start %d (%s): the document has no variable %q", si+1, s.File, st.Name)
			}
			v := vars[i]
			// A pupil variable is reported by its document target
			// (axial_position / diameter) and named by the model's vector
			// (entrance_pupil_axial_position / entrance_pupil_diameter): both
			// spell the same variable.
			param := st.Param
			switch {
			case v.Param == "entrance_pupil_axial_position" && param == "axial_position":
				param = v.Param
			case v.Param == types.PupilVergenceParam && (param == "vergence" || param == types.PupilVergenceParam):
				param = v.Param
			case v.Param == "entrance_pupil_diameter" && param == "diameter":
				param = v.Param
			}
			if param != v.Param {
				return nil, fmt.Errorf("start %d (%s): variable %q is a %s here, not %s", si+1, s.File, st.Name, v.Param, st.Param)
			}
			if st.Surf != 0 && v.SurfaceID != 0 && st.Surf != v.SurfaceID {
				return nil, fmt.Errorf("start %d (%s): variable %q targets surface %d here, not %d", si+1, s.File, st.Name, v.SurfaceID, st.Surf)
			}
			if st.After < v.Min || st.After > v.Max {
				return nil, fmt.Errorf("start %d (%s): variable %q value %v is outside its box %v..%v", si+1, s.File, st.Name, st.After, v.Min, v.Max)
			}
			x[i] = st.After
		}
		out = append(out, x)
	}
	return out, nil
}

// seedStartsOrExit resolves the starts or fails the run: a handover list that
// does not match the document is a user error, not a reason to fall back to a
// single start.
func seedStartsOrExit(sel *types.SeedSelectionResult, model dls.Model, limit int, noSeeds bool) [][]float64 {
	starts, err := resolveSeedStarts(sel, model, limit, noSeeds)
	if err != nil {
		errExitf("Error: %v", err)
	}
	return starts
}
