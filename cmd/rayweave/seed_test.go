package main

import (
	"testing"

	"github.com/hiroki/rayweaver/internal/types"
)

// TestStopVariableIndices pins the variable-vector mapping the EPD repair
// relies on: local variables follow the *active* shared variables, and only a
// diameter variable on the stop surface is a stop control.
func TestStopVariableIndices(t *testing.T) {
	opt := &types.OptimizationConfig{
		SharedVariables: []types.SharedVariable{
			{Name: "s1", Active: true},
			{Name: "s2", Active: false},
			{Name: "s3", Active: true},
		},
		LocalVariables: []types.LocalVariableDef{
			{Name: "wide_stop", Config: "wide", Active: true,
				Target: types.VariableTarget{Type: "surface", ID: 5, Param: "diameter"}},
			{Name: "mid_curvature", Config: "mid", Active: true,
				Target: types.VariableTarget{Type: "surface", ID: 5, Param: "curvature"}},
			{Name: "tele_stop", Config: "tele", Active: true,
				Target: types.VariableTarget{Type: "surface", ID: 5, Param: "diameter"}},
			{Name: "inactive_stop", Config: "extra", Active: false,
				Target: types.VariableTarget{Type: "surface", ID: 5, Param: "diameter"}},
		},
	}
	got := stopVariableIndices(opt, 5)
	if len(got) != 2 {
		t.Fatalf("got %d stop variables, want 2: %+v", len(got), got)
	}
	if sv, ok := got["wide"]; !ok || sv.idx != 2 {
		t.Fatalf("wide stop = %+v (ok=%v), want idx 2", sv, ok)
	}
	if _, ok := got["mid"]; ok {
		t.Fatal("mid curvature variable was treated as a stop control")
	}
	if sv, ok := got["tele"]; !ok || sv.idx != 4 {
		t.Fatalf("tele stop = %+v (ok=%v), want idx 4", sv, ok)
	}
	if _, ok := got["extra"]; ok {
		t.Fatal("inactive stop variable was included")
	}
}

func TestStopDiameter(t *testing.T) {
	surfaces := []types.Surface{{ID: 1, Diameter: 10}, {ID: 5, Diameter: 31.5}}
	if got := stopDiameter(surfaces, 5); got != 31.5 {
		t.Fatalf("stopDiameter = %v, want 31.5", got)
	}
	if got := stopDiameter(surfaces, 9); got != 0 {
		t.Fatalf("stopDiameter(missing) = %v, want 0", got)
	}
}
