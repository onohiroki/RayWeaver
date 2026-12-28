package main

import (
	"testing"

	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/types"
)

// TestSeedStopVariableFindsSharedDiameter pins the handover's form as a seed
// input: a document that already carries a physical stop declares its iris as
// one shared diameter variable bound across the positions. The EPD repair reads
// the variable's index and bounds per config from it; without this scan the
// repair never runs and the stop keeps whatever width the draw gave it.
func TestSeedStopVariableFindsSharedDiameter(t *testing.T) {
	oc := &types.OptimizationConfig{
		SharedVariables: []types.SharedVariable{
			{Name: "c1", Active: true, Min: -0.02, Max: 0.02, Bindings: []types.SharedVariableBinding{{Config: "wide", ID: 1, Param: "curvature"}}},
			{Name: "stop_diameter", Active: true, Min: 6.875, Max: 27.5,
				Bindings: []types.SharedVariableBinding{
					{Config: "wide", ID: 18, Param: "diameter"},
					{Config: "tele", ID: 18, Param: "diameter"},
				}},
		},
	}
	vars := []dls.VariableInfo{
		{Name: "c1", Param: "curvature", SurfaceID: 1, Min: -0.02, Max: 0.02},
		{Name: "stop_diameter", Param: "diameter", SurfaceID: 18, Min: 6.875, Max: 27.5},
	}
	out := seedStopVariableIndices(oc, vars, 18, "")
	for _, cfg := range []string{"wide", "tele"} {
		got, ok := out[cfg]
		if !ok {
			t.Fatalf("%s: the shared diameter variable was not found", cfg)
		}
		if got.idx != 1 || got.min != 6.875 || got.max != 27.5 {
			t.Fatalf("%s: idx %d min %g max %g", cfg, got.idx, got.min, got.max)
		}
	}

	// A stop surface no variable binds stays unfound.
	if got := seedStopVariableIndices(oc, vars, 99, ""); len(got) != 0 {
		t.Fatalf("surface 99 has no diameter variable, found %v", got)
	}
}
