package main

import (
	"math"
	"testing"

	"github.com/hiroki/rayweaver/internal/optimize"
	"github.com/hiroki/rayweaver/internal/types"
)

// handoverFixture is a two-position zoom whose shared airspace variable binds
// both positions, plus an element thickness that must stay shared.
func handoverFixture() (*types.Input, *seedContext, map[string][]types.Surface) {
	in := &types.Input{
		Chief: &types.ChiefInput{ReferenceSurface: 5},
		Cam: &types.CamConfig{
			Surfaces:    []int{2, 4},
			ImagePlane:  5,
			MaxAirspace: 20,
			Targets:     []types.CamTarget{{Config: "tele", EFL: 70}},
		},
		Optimization: &types.OptimizationConfig{
			CamSolve: true,
			SharedVariables: []types.SharedVariable{
				{Name: "r1", Min: -0.03, Max: 0.03, Active: true, Bindings: []types.SharedVariableBinding{
					{Config: "wide", ID: 1, Param: "curvature"},
					{Config: "tele", ID: 1, Param: "curvature"},
				}},
				{Name: "t1", Min: 1, Max: 10, Active: true, Bindings: []types.SharedVariableBinding{
					{Config: "wide", ID: 1, Param: "thickness"},
					{Config: "tele", ID: 1, Param: "thickness"},
				}},
				{Name: "gap", Min: 0.2, Max: 18, Active: true, Bindings: []types.SharedVariableBinding{
					{Config: "wide", ID: 2, Param: "thickness"},
					{Config: "tele", ID: 2, Param: "thickness"},
				}},
			},
			LocalVariables: []types.LocalVariableDef{
				{Name: "w_bfd", Config: "wide", Target: types.VariableTarget{Type: "surface", ID: 4, Param: "thickness"}, Min: 5, Max: 100, Active: true},
			},
		},
	}
	ctx := &seedContext{
		configs:     []optimize.ConfigInput{{ID: "wide"}, {ID: "tele"}},
		minGap:      0.2,
		bfdByConfig: map[string][2]float64{"tele": {5, 100}},
	}
	geo := map[string][]types.Surface{
		"wide": {
			{ID: 1, Thickness: 5}, {ID: 2, Thickness: 6}, {ID: 3, Thickness: 4},
			{ID: 4, Thickness: 40}, {ID: 5},
		},
		"tele": {
			{ID: 1, Thickness: 5}, {ID: 2, Thickness: 12}, {ID: 3, Thickness: 4},
			{ID: 4, Thickness: 60}, {ID: 5},
		},
	}
	return in, ctx, geo
}

func findLocal(in *types.Input, cfgID string, surface int) *types.LocalVariableDef {
	for i := range in.Optimization.LocalVariables {
		lv := &in.Optimization.LocalVariables[i]
		if lv.Config == cfgID && lv.Target.Type == "surface" && lv.Target.ID == surface && lv.Target.Param == "thickness" {
			return lv
		}
	}
	return nil
}

// TestSeedHandover pins the seed → DLS contract: the long positions' cam
// airspaces become their own variables at the cam's values, a shared airspace is
// split so the wide gap stops dragging the long one, element thicknesses stay
// shared, and the document no longer carries a cam to re-solve.
func TestSeedHandover(t *testing.T) {
	in, ctx, geo := handoverFixture()
	seedHandover(in, ctx, geo)

	if in.Cam != nil {
		t.Fatal("the handover kept cam:")
	}
	if in.Optimization.CamSolve {
		t.Fatal("the handover kept optimization.cam_solve")
	}

	names := map[string]bool{}
	for _, sv := range in.Optimization.SharedVariables {
		names[sv.Name] = true
		switch sv.Name {
		case "r1", "t1":
		case "gap":
			t.Fatal("the shared airspace variable was not split")
		default:
			t.Fatalf("unexpected shared variable %q", sv.Name)
		}
	}
	if !names["r1"] || !names["t1"] {
		t.Fatalf("shared variables after the split: %v", names)
	}

	// The long position gets the cam's airspaces with the seed's bounds.
	air := findLocal(in, "tele", 2)
	if air == nil {
		t.Fatal("no tele airspace variable")
	}
	if air.Name != "t_a2" || air.Min != 0.2 || air.Max != 20 {
		t.Fatalf("tele airspace %+v, want t_a2 0.2..20 (cam.max_airspace)", air)
	}
	// The back focal distance takes the camera window, not the airspace ceiling.
	bfd := findLocal(in, "tele", 4)
	if bfd == nil || bfd.Name != "t_bfd" || bfd.Min != 5 || bfd.Max != 100 {
		t.Fatalf("tele bfd %+v, want t_bfd 5..100", bfd)
	}
	// The wide copy keeps the declared bounds: its layout is what was drawn.
	wide := findLocal(in, "wide", 2)
	if wide == nil || wide.Name != "w_a2" || wide.Min != 0.2 || wide.Max != 18 {
		t.Fatalf("wide airspace %+v, want w_a2 0.2..18", wide)
	}
	// An element thickness is one piece of glass: it stays shared.
	if findLocal(in, "wide", 1) != nil || findLocal(in, "tele", 1) != nil {
		t.Fatal("an element thickness was split into per-config variables")
	}

	seen := map[string]bool{}
	for _, lv := range in.Optimization.LocalVariables {
		if seen[lv.Name] {
			t.Fatalf("duplicate variable name %q", lv.Name)
		}
		seen[lv.Name] = true
	}
}

// TestSeedHandoverWidensExistingBounds keeps a declared long-position variable
// (its name is the author's) and only makes the bounds contain the cam's value.
func TestSeedHandoverWidensExistingBounds(t *testing.T) {
	in, ctx, geo := handoverFixture()
	in.Optimization.LocalVariables = append(in.Optimization.LocalVariables,
		types.LocalVariableDef{Name: "tele_gap", Config: "tele",
			Target: types.VariableTarget{Type: "surface", ID: 2, Param: "thickness"},
			Min:    0.5, Max: 8, Active: true})
	seedHandover(in, ctx, geo)
	lv := findLocal(in, "tele", 2)
	if lv == nil || lv.Name != "tele_gap" {
		t.Fatalf("declared variable lost: %+v", lv)
	}
	if lv.Min > 0.2 || lv.Max < 20 {
		t.Fatalf("bounds not widened to the handover box: %+v", lv)
	}
}

// TestSeedRemoveStopSurface pins the handover conversion's geometry: the stop
// plane goes away and the air gap it split returns to the surface in front of
// it, so the elements keep their spacing.
func TestSeedRemoveStopSurface(t *testing.T) {
	air := types.Material{}
	bk7 := types.Material{ND: 1.5168}
	surfaces := []types.Surface{
		{ID: 1, Material: bk7, Curvature: 1.0 / 60, Thickness: 5, Diameter: 24},
		{ID: 2, Material: air, Thickness: 0.4, Diameter: 22},
		{ID: 3, Material: air, Thickness: 10, Diameter: 8, Role: "stop"},
		{ID: 4, Material: bk7, Curvature: -1.0 / 200, Thickness: 4, Diameter: 22},
		{ID: 5, Material: air, Diameter: 22},
	}
	out := removeStopSurface(surfaces, 3)
	if len(out) != 4 {
		t.Fatalf("surfaces after removal: %d, want 4", len(out))
	}
	if out[1].ID != 2 || math.Abs(out[1].Thickness-10.4) > 1e-12 {
		t.Fatalf("gap after the stop was not restored: %+v", out[1])
	}
	if out[2].ID != 4 {
		t.Fatalf("next element moved: %+v", out[2])
	}
}

// TestSeedEnsurePupilVariable gives the handover back the pupil position.
func TestSeedEnsurePupilVariable(t *testing.T) {
	opt := &types.OptimizationConfig{
		LocalVariables: []types.LocalVariableDef{
			{Name: "w_a2", Config: "wide", Target: types.VariableTarget{Type: "surface", ID: 2, Param: "thickness"}, Min: 0.2, Max: 20, Active: true},
		},
	}
	seedEnsurePupilVariable(opt, "wide")
	seedEnsurePupilVariable(opt, "wide") // idempotent
	n := 0
	for _, lv := range opt.LocalVariables {
		if lv.Target.Type == "pupil_model" && lv.Target.Param == "axial_position" {
			n++
			if lv.Name != "ep" || lv.Config != "wide" || lv.Min != -10 || lv.Max != 100 {
				t.Fatalf("pupil variable %+v", lv)
			}
		}
	}
	if n != 1 {
		t.Fatalf("pupil variables: %d, want 1", n)
	}
}
