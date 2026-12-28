package main

import (
	"strings"
	"testing"

	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/types"
)

// stubModel is a dls.Model that only reports its variables and start vector.
type stubModel struct {
	vars []dls.VariableInfo
	x    []float64
}

func (m stubModel) Variables() []dls.VariableInfo          { return m.vars }
func (m stubModel) InitialState() []float64                { return m.x }
func (m stubModel) Options() dls.Options                   { return dls.Options{} }
func (m stubModel) EvaluateMerit([]float64) float64        { return 0 }
func (m stubModel) ComputeResiduals([]float64) []float64   { return nil }
func (m stubModel) ComputeConstraints([]float64) []float64 { return nil }

func stubOf() stubModel {
	return stubModel{
		vars: []dls.VariableInfo{
			{Name: "r1", Param: "curvature", SurfaceID: 1, Min: -0.03, Max: 0.03},
			{Name: "t_a2", Param: "thickness", SurfaceID: 2, Min: 0.2, Max: 20},
		},
		x: []float64{0.01, 5},
	}
}

func selectionOf(vars ...types.GlobalVarState) *types.SeedSelectionResult {
	return &types.SeedSelectionResult{Count: 1, Seeds: []types.SeedStart{{
		File: "s0.yaml", Score: 1, Family: 0, Pattern: "S+", Variables: vars,
	}}}
}

// TestResolveSeedStarts pins the mapping and its checks: names must match the
// document's variables, params/surfaces must agree, and values must lie inside
// the box.
func TestResolveSeedStarts(t *testing.T) {
	good := selectionOf(
		types.GlobalVarState{Name: "r1", Surf: 1, Param: "curvature", After: -0.02},
		types.GlobalVarState{Name: "t_a2", Config: "tele", Surf: 2, Param: "thickness", After: 12},
	)
	got, err := resolveSeedStarts(good, stubOf(), 0, false)
	if err != nil {
		t.Fatalf("valid selection: %v", err)
	}
	if len(got) != 1 || got[0][0] != -0.02 || got[0][1] != 12 {
		t.Fatalf("mapped vector %v, want [-0.02 12]", got)
	}

	bad := []struct {
		name string
		sel  *types.SeedSelectionResult
		want string
	}{
		{"unknown", selectionOf(types.GlobalVarState{Name: "nope", Param: "curvature", After: 0}), "has no variable"},
		{"param", selectionOf(types.GlobalVarState{Name: "r1", Param: "thickness", After: 0}), "is a curvature here"},
		{"surface", selectionOf(types.GlobalVarState{Name: "r1", Surf: 9, Param: "curvature", After: 0}), "targets surface 1"},
		{"box", selectionOf(types.GlobalVarState{Name: "t_a2", Surf: 2, Param: "thickness", After: 50}), "outside its box"},
	}
	for _, c := range bad {
		if _, err := resolveSeedStarts(c.sel, stubOf(), 0, false); err == nil {
			t.Errorf("%s: accepted", c.name)
		} else if !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %q does not mention %q", c.name, err, c.want)
		}
	}

	// --seeds N keeps the first N.
	two := &types.SeedSelectionResult{Seeds: []types.SeedStart{
		{File: "a.yaml", Variables: selectionOf(types.GlobalVarState{Name: "r1", Surf: 1, Param: "curvature", After: 0.001}).Seeds[0].Variables},
		{File: "b.yaml", Variables: selectionOf(types.GlobalVarState{Name: "r1", Surf: 1, Param: "curvature", After: 0.002}).Seeds[0].Variables},
	}}
	if got, err := resolveSeedStarts(two, stubOf(), 1, false); err != nil || len(got) != 1 || got[0][0] != 0.001 {
		t.Fatalf("--seeds 1: %v %v", got, err)
	}
	// --no-seeds ignores the list.
	if got, err := resolveSeedStarts(good, stubOf(), 0, true); err != nil || got != nil {
		t.Fatalf("--no-seeds: %v %v", got, err)
	}
}
