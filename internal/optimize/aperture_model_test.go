package optimize

import (
	"math"
	"testing"

	"github.com/hiroki/rayweaver/internal/dls"
	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/types"
)

// TestFieldAliveUsesPrescribedPupil pins the one-vig contract: field_alive and
// pupil_fill are measured on dls.PrescribedSurvival (hex, no declared ellipse,
// margin 1.0), not on the merit's ellipsed grid. A field whose declared
// vignetting hides the clipped rim used to report a fully alive field while
// zoom reported the delivery.
func TestFieldAliveUsesPrescribedPupil(t *testing.T) {
	gc := vignettingTestGC()
	surfs := vignettingTestSurfaces() // 30 mm singlet, no stop
	clip := &types.VignettingDef{CompressionX: 0.5, CompressionY: 0.5}

	cfg := Config{
		Surfaces:  surfs,
		Variables: []Variable{},
		Fields:    []types.FieldItem{{ID: 0, AngleDeg: 20.0, Weight: 1, Vignetting: clip}},
		MeritTerms: []MeritTerm{
			{Kind: MeritFieldAlive, FieldAngle: 20.0, FieldIndex: 0, FieldWeight: 1, Target: 1.0, Wavelength: 0.00058756, WavWeight: 1, Weight: 1},
			{Kind: MeritPupilFill, FieldAngle: 20.0, FieldIndex: 0, FieldWeight: 1, Wavelength: 0.00058756, WavWeight: 1, Weight: 1},
		},
		GlassCatalog: gc,
		NumRays:      64,
	}
	opt := NewOptimizer(cfg)
	ccfg := opt.primaryConfig()
	opt.UpdatePupils(opt.InitialState())

	term := &ccfg.meritTerms[0]
	angle := opt.termFieldAngle(ccfg, term, surfs, gc)
	pupilZ := opt.gridCentring(ccfg, appliedPupil{}, angle)
	ratio, _ := dls.PrescribedSurvivalPointsOptions(gc, surfs, 0, pupilZ, angle, []float64{0, 1}, 0.00058756, opt.numRays, 0, 1, 0, opt.searchTraceOptionsFor(ccfg, surfs))
	if ratio >= 1 {
		t.Fatalf("prescribed survival = %v, want a clipped off-axis pupil (test setup)", ratio)
	}

	if got, want := opt.evaluateFieldAliveTerm(ccfg, &ccfg.meritTerms[0], surfs, gc, nil, appliedPupil{}), 1.0-ratio; math.Abs(got-want) > 1e-9 {
		t.Errorf("field_alive = %v, want the prescribed deficit %v (ellipsed merit grid used instead)", got, want)
	}
	if got, want := opt.evaluatePupilFillTerm(ccfg, &ccfg.meritTerms[1], surfs, gc, nil, appliedPupil{}), pupilFillValue(ratio); math.Abs(got-want) > 1e-9 {
		t.Errorf("pupil_fill = %v, want %v", got, want)
	}
}

// TestSolverIgnoresComputedApertures pins the split: a fit surface's computed
// diameter is a report, not a clip, so the evaluation copy clears it while the
// max cap stays (it is hardware). The output document restores the report.
func TestSolverIgnoresComputedApertures(t *testing.T) {
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-BK7", ND: 1.5168, VD: 64.17})
	surfs := []types.Surface{
		{ID: 1, Type: types.Sphere, Thickness: 5, Material: types.Material{Key: "N-BK7"}, Diameter: 20},
		{ID: 2, Type: types.Sphere, Thickness: 0, Material: types.Material{}, ComputedDiameter: 10, MaxDiameter: 16},
		{ID: 3, Type: types.Sphere, Thickness: 50, Material: types.Material{}, Diameter: 20},
	}
	opt := NewOptimizer(Config{Surfaces: surfs, GlassCatalog: gc, NumRays: 16})

	eval, _, _ := opt.applyVariables(nil)
	fit := eval["config1"][1]
	if fit.ComputedDiameter != 0 {
		t.Errorf("solver evaluation kept computed_diameter %v; it must not clip", fit.ComputedDiameter)
	}
	if fit.MaxDiameter != 16 {
		t.Errorf("solver evaluation max_diameter = %v, want the hardware cap 16", fit.MaxDiameter)
	}

	out, _ := opt.FinalConfigs(nil)
	if got := out["config1"][1].ComputedDiameter; math.Abs(got-10) > 1e-12 {
		t.Errorf("FinalConfigs computed_diameter = %v, want the declared report 10", got)
	}
}
