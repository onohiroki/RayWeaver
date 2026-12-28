package main

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/types"
)

// TestApplyMinimumPupil pins that a stored minimum's entrance pupil travels
// with it: surfaces alone would leave every extracted solution with the best
// one's pupil plane, which is the same stop position for all of them.
func TestApplyMinimumPupil(t *testing.T) {
	pos := 28.0333
	out := &types.Output{Input: types.Input{
		Chief: &types.ChiefInput{
			Pupil:    &types.PupilConfig{Mode: types.PupilModeEntrancePupilPosition, AxialPosition: &pos},
			Aperture: &types.ApertureConfig{EntrancePupilDiameter: 8.75},
		},
	}}
	min := types.GlobalMinimum{Variables: []types.GlobalVarState{
		// The document's spelling (an entrance_pupil target's param) and the
		// optimiser's vector spelling both name the same variable.
		{Name: "ep", Config: "wide", Param: "axial_position", After: 42.5},
		{Name: "epd", Config: "tele", Param: "entrance_pupil_diameter", After: 6.2},
		{Name: "w_c2", Config: "wide", Surf: 2, Param: "curvature", After: 0.01},
		// A surface diameter must not be mistaken for the pupil's.
		{Name: "w_d4", Config: "wide", Surf: 4, Param: "diameter", After: 30},
	}}
	applyMinimumPupil(out, min)

	if out.Chief.Pupil == nil || out.Chief.Pupil.AxialPosition == nil {
		t.Fatal("the minimum's pupil position was not written")
	}
	if got := *out.Chief.Pupil.AxialPosition; math.Abs(got-42.5) > 1e-12 {
		t.Fatalf("axial position %v, want the minimum's 42.5", got)
	}
	if out.Chief.Aperture == nil {
		t.Fatal("the minimum's entrance-pupil diameter was not written")
	}
	if got := out.Chief.Aperture.EntrancePupilDiameter; math.Abs(got-6.2) > 1e-12 {
		t.Fatalf("diameter %v, want the minimum's 6.2", got)
	}
}

// TestApplyMinimumPupilSharedDiameter covers a diameter variable that targets
// no config (a single-config run): it replaces the document-wide value.
func TestApplyMinimumPupilSharedDiameter(t *testing.T) {
	out := &types.Output{Input: types.Input{
		Chief: &types.ChiefInput{Aperture: &types.ApertureConfig{EntrancePupilDiameter: 8}},
	}}
	applyMinimumPupil(out, types.GlobalMinimum{Variables: []types.GlobalVarState{
		{Name: "epd", Param: "entrance_pupil_diameter", After: 12},
	}})
	if out.Chief.Aperture == nil {
		t.Fatal("diameter not written")
	}
	if got := out.Chief.Aperture.EntrancePupilDiameter; math.Abs(got-12) > 1e-12 {
		t.Fatalf("diameter %v, want 12", got)
	}
}
