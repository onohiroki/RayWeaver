package main

import (
	"math"
	"testing"

	"github.com/hiroki/rayweaver/internal/types"
)

// TestApplyMinimumPupil pins that a stored minimum's pupil model travels with
// it: surfaces alone would leave every extracted solution with the best one's
// pupil plane, which is the same stop position for all of them.
func TestApplyMinimumPupil(t *testing.T) {
	out := &types.Output{Input: types.Input{
		Chief: &types.ChiefInput{PupilModel: &types.PupilModelConfig{
			Mode:          "virtual_entrance_pupil",
			AxialPosition: 28.0333,
			Diameter:      8.75,
		}},
	}}
	min := types.GlobalMinimum{Variables: []types.GlobalVarState{
		// The document's spelling (a pupil_model target's param) and the
		// optimizer's vector spelling both name the same variable.
		{Name: "ep", Config: "wide", Param: "axial_position", After: 42.5},
		{Name: "epd", Config: "tele", Param: "pupil_model_diameter", After: 6.2},
		{Name: "w_c2", Config: "wide", Surf: 2, Param: "curvature", After: 0.01},
		// A surface diameter must not be mistaken for the pupil's.
		{Name: "w_d4", Config: "wide", Surf: 4, Param: "diameter", After: 30},
	}}
	applyMinimumPupil(out, min)

	pm := out.Chief.PupilModel
	if math.Abs(pm.AxialPosition-42.5) > 1e-12 {
		t.Fatalf("axial position %v, want the minimum's 42.5", pm.AxialPosition)
	}
	if math.Abs(pm.Diameter-8.75) > 1e-12 {
		t.Fatalf("shared diameter changed to %v", pm.Diameter)
	}
	if got := pm.DiameterByConfig["tele"]; math.Abs(got-6.2) > 1e-12 {
		t.Fatalf("tele diameter %v, want the minimum's 6.2", got)
	}
}

// TestApplyMinimumPupilSharedDiameter covers a diameter variable that targets
// no config (a single-config run): it replaces the shared value.
func TestApplyMinimumPupilSharedDiameter(t *testing.T) {
	out := &types.Output{Input: types.Input{
		Chief: &types.ChiefInput{PupilModel: &types.PupilModelConfig{AxialPosition: 10, Diameter: 8}},
	}}
	applyMinimumPupil(out, types.GlobalMinimum{Variables: []types.GlobalVarState{
		{Name: "epd", Param: "pupil_model_diameter", After: 12},
	}})
	if got := out.Chief.PupilModel.Diameter; math.Abs(got-12) > 1e-12 {
		t.Fatalf("diameter %v, want 12", got)
	}
}
