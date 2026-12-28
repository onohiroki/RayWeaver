package main

import (
	"math"
	"os"
	"testing"

	"github.com/onohiroki/rayweaver/internal/optimize"
	"github.com/onohiroki/rayweaver/internal/paraxial"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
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

// TestSeedHandoverStop keeps the physical stop rigid: no ep/pupil_model
// variable, no stop thickness/curvature variable, and one shared stop diameter
// bound across all configs.
func TestSeedHandoverStop(t *testing.T) {
	in := &types.Input{
		Chief: &types.ChiefInput{
			Pupil:    &types.PupilConfig{Mode: types.PupilModeApertureStop, StopSurface: 3},
			Aperture: &types.ApertureConfig{EntrancePupilDiameter: 8.75},
		},
		Configs: []types.Config{
			{ID: "wide", Surfaces: []types.Surface{{ID: 2, Thickness: 1}, {ID: 3, Role: "stop", Diameter: 10, Thickness: 2}, {ID: 4}}},
			{ID: "tele", Aperture: &types.ApertureConfig{EntrancePupilDiameter: 8.75}, Surfaces: []types.Surface{{ID: 2, Thickness: 3}, {ID: 3, Role: "stop", Diameter: 7, Thickness: 0.5}, {ID: 4}}},
		},
		Optimization: &types.OptimizationConfig{
			LocalVariables: []types.LocalVariableDef{
				{Name: "ep", Config: "wide", Target: types.VariableTarget{Type: "entrance_pupil", Param: "axial_position"}, Min: -10, Max: 100, Active: true},
				{Name: "st", Config: "wide", Target: types.VariableTarget{Type: "surface", ID: 3, Param: "thickness"}, Min: 0.2, Max: 20, Active: true},
			},
		},
	}
	seedHandoverStop(in, nil)
	if in.Chief.Pupil == nil || in.Chief.Pupil.Mode != types.PupilModeApertureStop || in.Chief.Pupil.StopSurface != 3 {
		t.Fatalf("handover did not keep the physical stop: %+v", in.Chief.Pupil)
	}
	// One iris: the stop's fixed diameter is the brightness, so no aperture
	// spec may re-solve it per position.
	if in.Chief.Aperture != nil || in.Configs[0].Aperture != nil || in.Configs[1].Aperture != nil {
		t.Fatalf("aperture spec survived the physical stop: chief=%+v wide=%+v tele=%+v", in.Chief.Aperture, in.Configs[0].Aperture, in.Configs[1].Aperture)
	}
	for _, lv := range in.Optimization.LocalVariables {
		if _, ok := types.PupilVariableParam(lv.Target); ok {
			t.Fatalf("entrance-pupil variable survived: %+v", lv)
		}
		if lv.Target.Type == "surface" && lv.Target.ID == 3 {
			t.Fatalf("stop surface variable survived: %+v", lv)
		}
	}
	var diam *types.SharedVariable
	for i := range in.Optimization.SharedVariables {
		sv := &in.Optimization.SharedVariables[i]
		if sv.Name == "stop_diameter" {
			diam = sv
		}
	}
	if diam == nil || len(diam.Bindings) != 2 || !diam.Active {
		t.Fatalf("stop diameter shared variable missing/wrong: %+v", in.Optimization.SharedVariables)
	}
	// One iris: the drawn position's diameter is written onto every config, so
	// the document describes the same physical stop the variable will drive.
	if got := in.Configs[1].Surfaces[1].Diameter; got != 10 {
		t.Fatalf("tele stop diameter = %v, want the drawn position's 10", got)
	}
	if diam.Min != 5 || diam.Max != 20 {
		t.Fatalf("stop diameter box = %v..%v, want 5..20", diam.Min, diam.Max)
	}
}

// TestSeedHandoverKeepsOnlyDrawnEPD pins the one-iris rule on the constraint
// side: the drawn position keeps its entrance-pupil target, every other
// position loses the inherited one (one stop diameter cannot deliver two EPDs),
// and the rim floor still reaches every position exactly once.
func TestSeedHandoverKeepsOnlyDrawnEPD(t *testing.T) {
	glass := types.Material{ND: 1.5168, VD: 64.17}
	air := types.Material{}
	surfaces := func() []types.Surface {
		return []types.Surface{
			{ID: 1, Material: glass, Thickness: 5, Diameter: 20},
			{ID: 2, Material: air, Thickness: 4, Diameter: 20},
			{ID: 3, Material: glass, Thickness: 5, Diameter: 20},
			{ID: 4, Material: air, Thickness: 40, Diameter: 20},
		}
	}
	in := &types.Input{
		Chief: &types.ChiefInput{Pupil: &types.PupilConfig{Mode: types.PupilModeApertureStop, StopSurface: 3}},
		Configs: []types.Config{
			{ID: "wide", Surfaces: surfaces(), Constraints: []types.ConstraintOperand{
				{Kind: types.ConstraintEquality, Measure: types.MeasureEFL, Target: 35, Weight: 1000, Active: true},
				{Kind: types.ConstraintEquality, Measure: types.MeasureEntrancePupilDiameter, Target: 8.75, Weight: 1000, Active: true},
			}},
			{ID: "tele", Surfaces: surfaces(), Constraints: []types.ConstraintOperand{
				{Kind: types.ConstraintEquality, Measure: types.MeasureEFL, Target: 70, Weight: 1000, Active: true},
				{Kind: types.ConstraintEquality, Measure: types.MeasureEntrancePupilDiameter, Target: 8.75, Weight: 1000, Active: true},
			}},
		},
		Optimization: &types.OptimizationConfig{},
	}
	seedHandoverConstraints(in, 0.2, 8.75)
	seedHandoverConstraints(in, 0.2, 8.75) // idempotent: no duplicate rim floors

	count := func(cfg types.Config, measure types.ConstraintMeasure) int {
		n := 0
		for _, c := range cfg.Constraints {
			if c.Measure == measure {
				n++
			}
		}
		return n
	}
	if got := count(in.Configs[0], types.MeasureEntrancePupilDiameter); got != 1 {
		t.Fatalf("wide EPD targets = %d, want 1", got)
	}
	if got := count(in.Configs[1], types.MeasureEntrancePupilDiameter); got != 0 {
		t.Fatalf("tele EPD targets = %d, want 0", got)
	}
	for ci := range in.Configs {
		if got := count(in.Configs[ci], types.MeasureEFL); got != 1 {
			t.Fatalf("config %s EFL constraints = %d, want 1", in.Configs[ci].ID, got)
		}
		if got := count(in.Configs[ci], types.MeasureRimGap); got != 1 {
			t.Fatalf("config %s rim_gap constraints = %d, want 1", in.Configs[ci].ID, got)
		}
	}
}

// TestSeedHandoverEPD pins where the handover's entrance pupil comes from: the
// document's own EPD as given, and an f-number or NA through the drawn config's
// paraxial EFL. A document that states none of the three is an error rather
// than a silently invented diameter.
func TestSeedHandoverEPD(t *testing.T) {
	data, err := os.ReadFile("testdata/seed_zoom_smoke.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var input types.Input
	if err := yaml.Unmarshal(data, &input); err != nil {
		t.Fatal(err)
	}
	input.Chief = nil
	gc, _ := openGlass(&input, "")
	surface.Precompute(input.Configs[0].Surfaces)
	efl := math.Abs(paraxial.Compute(types.System{Surfaces: input.Configs[0].Surfaces},
		types.DefaultWavelength, gc, 0, nil).FocalLength)
	if efl <= 0 {
		t.Fatalf("the fixture has no finite EFL (%g)", efl)
	}

	if _, err := seedHandoverEPD(&input, gc); err == nil {
		t.Fatal("a document that states no aperture resolved to an EPD")
	}

	input.Chief = &types.ChiefInput{Aperture: &types.ApertureConfig{EntrancePupilDiameter: 9}}
	if epd, err := seedHandoverEPD(&input, gc); err != nil || epd != 9 {
		t.Fatalf("stated EPD = %g (err %v), want 9", epd, err)
	}

	input.Chief.Aperture = &types.ApertureConfig{FNumber: 4}
	if epd, err := seedHandoverEPD(&input, gc); err != nil || math.Abs(epd-efl/4) > 1e-9 {
		t.Fatalf("f/4 EPD = %g (err %v), want EFL/4 = %g", epd, err, efl/4)
	}

	input.Chief.Aperture = &types.ApertureConfig{NumericalAperture: 0.1}
	if epd, err := seedHandoverEPD(&input, gc); err != nil || math.Abs(epd-2*efl*0.1) > 1e-9 {
		t.Fatalf("NA 0.1 EPD = %g (err %v), want 2·EFL·NA = %g", epd, err, 2*efl*0.1)
	}
}
