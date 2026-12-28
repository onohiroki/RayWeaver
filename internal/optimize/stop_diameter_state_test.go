package optimize

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/chief"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

// stopDiameterFixture is a compact two-surface front group followed by an
// internal plane stop (surface 3) and a rear singlet, so an F-number aperture
// makes the stop diameter depend on surfaces/thicknesses before it.
func stopDiameterFixture() ([]types.Surface, *glass.Catalog) {
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-SK16", ND: 1.62041, VD: 60.32})
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-SK4", ND: 1.61272, VD: 58.63})
	surfs := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 1.0 / 50.452, Thickness: 12.7, Material: types.Material{Key: "N-SK16"}, Diameter: 40},
		{ID: 2, Type: types.Sphere, Curvature: 1.0 / 159.7685, Thickness: 12.3901, Material: types.Material{}, Diameter: 40},
		{ID: 3, Type: types.Sphere, Curvature: 0, Thickness: 2.58064, Material: types.Material{}, Diameter: 30},
		{ID: 4, Type: types.Sphere, Curvature: -1.0 / 65.9663, Thickness: 4.6812, Material: types.Material{Key: "N-SK4"}, Diameter: 30},
		{ID: 5, Type: types.Sphere, Curvature: 1.0 / 61.1454, Thickness: 40, Material: types.Material{}, Diameter: 30},
		{ID: 6, Type: types.Sphere, Curvature: 0, Thickness: 0, Material: types.Material{}, Diameter: 40},
	}
	return surfs, gc
}

func stopDiameterConfig(surfs []types.Surface, gc *glass.Catalog, vars []Variable) Config {
	return Config{
		Surfaces:     surfs,
		Variables:    vars,
		Fields:       []types.FieldItem{{ID: 0, AngleDeg: 0, Weight: 1}},
		Wavelengths:  []types.WavelengthItem{{ID: 0, Value: 0.00058756, Weight: 1}},
		MeritTerms:   []MeritTerm{{FieldAngle: 0, FieldWeight: 1, Wavelength: 0.00058756, WavWeight: 1, Weight: 1}},
		GlassCatalog: gc,
		StopSurface:  3,
		RefSurface:   6,
		NumRays:      32,
		Aperture:     &types.ApertureConfig{FNumber: 3.5},
		MaxIter:      12,
	}
}

// TestUpdatePupilsKeepsBaseStopAndOverlaysDerived pins the dependent stop
// diameter contract: the solved iris is evaluation state, never a mutation of
// the declared base surfaces, and every applyVariables/FinalConfigs copy sees
// the frozen derived diameter.
func TestUpdatePupilsKeepsBaseStopAndOverlaysDerived(t *testing.T) {
	surfs, gc := stopDiameterFixture()
	cfg := stopDiameterConfig(surfs, gc, []Variable{
		{Name: "s1_c", SurfaceID: 1, Param: "curvature", Min: 0.01, Max: 0.04},
		{Name: "s1_t", SurfaceID: 1, Param: "thickness", Min: 5, Max: 20},
	})
	opt := NewOptimizer(cfg)
	opt.UpdatePupils(opt.InitialState())

	cfgState := &opt.configs[0]
	if got := cfgState.surfaces[2].Diameter; got != 30 {
		t.Fatalf("UpdatePupils mutated base stop diameter to %v, want declared 30", got)
	}
	derived := cfgState.derivedStopDiameter
	if !(derived > 0) || math.Abs(derived-30) < 1e-6 {
		t.Fatalf("derived stop diameter = %v, want a solved value distinct from declared 30", derived)
	}
	for name, copySurfs := range map[string][]types.Surface{
		"applyVariables": func() []types.Surface {
			eval, _, _ := opt.applyVariables(opt.InitialState())
			return eval["config1"]
		}(),
		"FinalConfigs": func() []types.Surface {
			out, _ := opt.FinalConfigs(opt.InitialState())
			return out["config1"]
		}(),
	} {
		if got := copySurfs[2].Diameter; math.Abs(got-derived) > 1e-12 {
			t.Errorf("%s stop diameter = %v, want derived %v", name, got, derived)
		}
	}
}

// TestUpdatePupilsRejectsImplausibleStopRescale pins the magnification-pole
// guard: a solve far outside maxStopDiameterRescale of the first anchor is
// rejected rather than ratcheting the iris to a tiny hole.
func TestUpdatePupilsRejectsImplausibleStopRescale(t *testing.T) {
	surfs, gc := stopDiameterFixture()
	opt := NewOptimizer(stopDiameterConfig(surfs, gc, nil))
	cfgState := &opt.configs[0]
	// Seed a valid anchor and derived value, then force the next solve far away.
	opt.UpdatePupils(opt.InitialState())
	anchor := cfgState.derivedStopDiameter
	if anchor <= 0 {
		t.Fatal("fixture did not solve a stop diameter")
	}
	cfgState.stopDiameterAnchor = anchor * 1000 // makes the next solve 1/1000 of anchor
	cfgState.derivedStopDiameter = anchor
	opt.UpdatePupils(opt.InitialState())
	if cfgState.derivedStopDiameter != anchor {
		t.Errorf("implausible stop rescale was accepted: got %v, want frozen %v", cfgState.derivedStopDiameter, anchor)
	}
	if acceptDerivedStopDiameter(10, 0) || acceptDerivedStopDiameter(10, math.NaN()) || acceptDerivedStopDiameter(10, 1000) {
		t.Error("acceptDerivedStopDiameter accepted non-positive/NaN/outside-range values")
	}
	if !acceptDerivedStopDiameter(10, 99) || !acceptDerivedStopDiameter(10, 1.01) {
		t.Error("acceptDerivedStopDiameter rejected a plausible rescale")
	}
}

// TestSetLocalOnlyOptions pins optimize's local-optimisation contract: the
// local-only flag disables stall-escape perturbations and enables the
// converged_stalled stop. Multistart belongs to escape/pso/seed
// (localOnly=false), which keep both flags off.
func TestSetLocalOnlyOptions(t *testing.T) {
	surfs, gc := stopDiameterFixture()
	opt := NewOptimizer(stopDiameterConfig(surfs, gc, nil))
	opt.SetLocalOnly(true)
	opts := opt.Options()
	if !opts.DisableStallEscape || !opts.StopOnStall {
		t.Fatalf("SetLocalOnly(true) options = DisableStallEscape:%v StopOnStall:%v, want both true",
			opts.DisableStallEscape, opts.StopOnStall)
	}
	global := NewOptimizer(stopDiameterConfig(surfs, gc, nil))
	if gopts := global.Options(); gopts.DisableStallEscape || gopts.StopOnStall {
		t.Errorf("localOnly=false options = DisableStallEscape:%v StopOnStall:%v, want both false",
			gopts.DisableStallEscape, gopts.StopOnStall)
	}
}

// TestOptimizeSettlesBestStopDiameterAndMerit pins the end-of-solve contract:
// Optimize re-settles the dependent stop at bestX, FinalConfigs carries that
// same diameter, and the breakdown total equals Result.AfterMerit.
func TestOptimizeSettlesBestStopDiameterAndMerit(t *testing.T) {
	surfs, gc := stopDiameterFixture()
	cfg := stopDiameterConfig(surfs, gc, []Variable{
		{Name: "s1_c", SurfaceID: 1, Param: "curvature", Min: 0.015, Max: 0.025},
		{Name: "s1_t", SurfaceID: 1, Param: "thickness", Min: 8, Max: 16},
		{Name: "s2_c", SurfaceID: 2, Param: "curvature", Min: 0.001, Max: 0.012},
	})
	opt := NewOptimizer(cfg)
	result := opt.Optimize()
	if result.Iterations == 0 || result.AfterMerit >= result.BeforeMerit {
		t.Fatalf("fixture did not optimize: iterations=%d before=%v after=%v", result.Iterations, result.BeforeMerit, result.AfterMerit)
	}
	if got := opt.configs[0].surfaces[2].Diameter; got != 30 {
		t.Errorf("Optimize mutated base stop diameter to %v, want declared 30", got)
	}
	x := make([]float64, len(result.Variables))
	for i, vs := range result.Variables {
		x[i] = vs.After
	}
	out, _ := opt.FinalConfigs(x)
	finalSurfs := out["config1"]
	gotStop := finalSurfs[2].Diameter

	// Independent re-solve of the final geometry gives the expected iris.
	surface.Precompute(finalSurfs)
	_, solved, err := chief.PreparePupil(chief.PupilRequest{
		Chief:      &types.ChiefInput{Pupil: &types.PupilConfig{Mode: types.PupilModeApertureStop, StopSurface: 3}},
		Aperture:   cfg.Aperture,
		Surfaces:   finalSurfs,
		Wavelength: 0.00058756,
		Glass:      gc,
	})
	if err != nil {
		t.Fatalf("PreparePupil at final state: %v", err)
	}
	wantStop := solved[2].Diameter
	if math.Abs(gotStop-wantStop) > 1e-9 {
		t.Errorf("final stop diameter = %v, want solved %v for the returned variables", gotStop, wantStop)
	}
	bd := opt.MeritBreakdown(x)
	if math.Abs(bd["objective_total"]-result.AfterMerit) > 1e-9*math.Max(1, result.AfterMerit) {
		t.Errorf("breakdown total = %v, want AfterMerit %v", bd["objective_total"], result.AfterMerit)
	}
}
