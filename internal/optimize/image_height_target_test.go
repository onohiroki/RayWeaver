package optimize

import (
	"math"
	"testing"

	"github.com/hiroki/rayweaver/internal/chief"
	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/paraxial"
	"github.com/hiroki/rayweaver/internal/surface"
	"github.com/hiroki/rayweaver/internal/types"
)

func TestParaxialFieldAngleUsesCurrentEFL(t *testing.T) {
	gc, surfs := vignettingTestGC(), vignettingTestSurfaces()
	const wl = 0.00058756
	cfg := &config{id: "c", stopSurface: 0, referenceWavelength: wl}
	o := &Optimizer{gridMargin: 1.0}

	angle := func(ss []types.Surface) float64 {
		pr := paraxial.Compute(types.System{Surfaces: ss}, wl, gc, 0, nil)
		efl := math.Abs(pr.FocalLength)
		if efl <= 0 {
			t.Fatal("setup: zero EFL")
		}
		return math.Atan(10.0/efl) * 180 / math.Pi
	}
	got := o.paraxialFieldAngle(cfg, surfs, gc, 10.0, wl)
	if want := angle(surfs); math.Abs(got-want) > 1e-9 {
		t.Errorf("paraxialFieldAngle = %v, want %v", got, want)
	}

	// Stronger curvatures shorten the EFL, so the same image height needs a
	// larger paraxial field angle on the next evaluation.
	stronger := append([]types.Surface(nil), surfs...)
	stronger[0].Curvature = 0.03
	stronger[1].Curvature = -0.03
	precomputeSurfaces(stronger)
	got2 := o.paraxialFieldAngle(cfg, stronger, gc, 10.0, wl)
	if want2 := angle(stronger); math.Abs(got2-want2) > 1e-9 {
		t.Errorf("paraxialFieldAngle (stronger) = %v, want %v", got2, want2)
	}
	if !(got2 > got) {
		t.Errorf("larger power angle = %v, want > %v", got2, got)
	}
}

// precomputeSurfaces refreshes the derived surface fields after a test edits
// curvature directly.
func precomputeSurfaces(ss []types.Surface) {
	surface.Precompute(ss)
}

func paraxialTargetConfig(gc *glass.Catalog, surfs []types.Surface, target float64) Config {
	return Config{
		Surfaces:            surfs,
		Fields:              []types.FieldItem{{ID: 0, ImageHeight: 10.0, ImageHeightMode: types.ImageHeightModeParaxial, Weight: 1}},
		MeritTerms:          []MeritTerm{{Kind: MeritImageHeightTarget, FieldAngle: 0, FieldIndex: 0, FieldWeight: 1, Wavelength: 0.00058756, WavWeight: 1, Weight: 1, Target: target}},
		GlassCatalog:        gc,
		NumRays:             32,
		StopSurface:         1,
		ReferenceWavelength: 0.00058756,
	}
}

func TestParaxialImageHeightFieldIsNotFrozen(t *testing.T) {
	gc, surfs := vignettingTestGC(), vignettingTestSurfaces()
	opt := NewOptimizer(paraxialTargetConfig(gc, surfs, 10.0))
	cfg := opt.primaryConfig()
	if _, ok := frozenFieldAngle(cfg, 0); ok {
		t.Fatal("frozenFieldAngle returned an angle for a paraxial image-height field")
	}
	wl := cfg.referenceWavelength
	want := opt.paraxialFieldAngle(cfg, surfs, gc, 10.0, wl)
	if got := opt.fieldAngleAt(cfg, 0, surfs, gc); math.Abs(got-want) > 1e-9 {
		t.Errorf("fieldAngleAt = %v, want %v", got, want)
	}
	rows := opt.FieldResolutionDiagnostics()
	if len(rows) != 1 || rows[0].Mode != types.ImageHeightModeParaxial {
		t.Fatalf("FieldResolutionDiagnostics = %+v, want one paraxial row", rows)
	}
}

func TestImageHeightTargetTermMatchesChiefEvaluation(t *testing.T) {
	gc, base := vignettingTestGC(), vignettingTestSurfaces()
	surfs := append([]types.Surface(nil), base...)
	surfs[2].Diameter = 1000
	precomputeSurfaces(surfs)
	opt := NewOptimizer(paraxialTargetConfig(gc, surfs, 10.0))
	cfg := opt.primaryConfig()
	term := &cfg.meritTerms[0]
	angle := opt.termFieldAngle(cfg, term, surfs, gc)
	wantAngle := opt.paraxialFieldAngle(cfg, surfs, gc, 10.0, cfg.referenceWavelength)
	if math.Abs(angle-wantAngle) > 1e-9 {
		t.Fatalf("term angle = %v, want paraxial %v", angle, wantAngle)
	}
	res, ok := chief.TraceStopCentreChiefRay(types.System{Surfaces: surfs, StopSurface: cfg.stopSurface},
		gc, angle, 0, 1, term.wavelength, surfs[len(surfs)-1].ID, term.softAperture, types.TraceOptions{})
	if !ok {
		t.Fatal("chief trace failed")
	}
	got := opt.evaluateKindTerm(cfg, term, surfs, gc, nil, appliedPupil{})
	want := math.Hypot(res.ImageHeightMM-10.0, math.Max(0, -res.MinMargin))
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("image_height_target value = %v, want %v", got, want)
	}
}

func TestChiefConstraintMeasuresRouteThroughOptimizer(t *testing.T) {
	gc, base := vignettingTestGC(), vignettingTestSurfaces()
	surfs := append([]types.Surface(nil), base...)
	surfs[2].Diameter = 1000
	precomputeSurfaces(surfs)
	cfg := paraxialTargetConfig(gc, surfs, 10.0)
	cfg.MeritTerms = uploadSpotTermForTest()
	cfg.Constraints = []types.ConstraintOperand{
		{ID: "imh", Kind: types.ConstraintEquality, Measure: types.MeasureChiefImageHeight, Field: 0, Target: 10.0, Weight: 100, Active: true},
		{ID: "alive", Kind: types.ConstraintInequalityLower, Measure: types.MeasureChiefRayMargin, Field: 0, Lower: 0, Weight: 100, Active: true},
	}
	opt := NewOptimizer(cfg)
	x := opt.InitialState()
	vals := opt.ComputeConstraints(x)
	if len(vals) != 2 {
		t.Fatalf("ComputeConstraints returned %d values, want 2", len(vals))
	}
	for i, v := range vals {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			t.Errorf("constraint %d = %v, want finite", i, v)
		}
	}
	rows := opt.FinalConstraintMeasurements(x)
	if len(rows) != 2 || rows[0].Measure != string(types.MeasureChiefImageHeight) || rows[1].Measure != string(types.MeasureChiefRayMargin) {
		t.Fatalf("FinalConstraintMeasurements = %+v", rows)
	}
	if rows[0].Value <= 0 {
		t.Errorf("chief_image_height = %v, want > 0", rows[0].Value)
	}
	if rows[1].Value <= 0 {
		t.Errorf("chief_ray_margin = %v, want positive on a clear ray", rows[1].Value)
	}
}

// uploadSpotTermForTest returns a harmless merit term so the config has a
// surface/field setup without another image_height_target in the way.
func uploadSpotTermForTest() []MeritTerm {
	return []MeritTerm{{Kind: MeritSpotRMS, FieldAngle: 0, FieldIndex: 0, FieldWeight: 1, Wavelength: 0.00058756, WavWeight: 1, Weight: 1}}
}

func TestImageHeightTargetTermKeepsMarginGradientWhenClipped(t *testing.T) {
	gc, base := vignettingTestGC(), vignettingTestSurfaces()
	base[2].Diameter = 1000
	valueForDiameter := func(d float64) float64 {
		surfs := append([]types.Surface(nil), base...)
		surfs[1].Diameter = d
		precomputeSurfaces(surfs)
		opt := NewOptimizer(paraxialTargetConfig(gc, surfs, 10.0))
		cfg := opt.primaryConfig()
		return opt.evaluateKindTerm(cfg, &cfg.meritTerms[0], surfs, gc, nil, appliedPupil{})
	}
	// Shrinking the second surface clips the chief ray and the margin deficit
	// must grow monotonically instead of collapsing to a flat softstep-zero
	// value.
	clear := valueForDiameter(30)
	clip1 := valueForDiameter(1.0)
	clip2 := valueForDiameter(0.5)
	if !(clip1 > clear) {
		t.Errorf("clipped value %v = want > clear value %v (clipping must not erase the height error)", clip1, clear)
	}
	if !(clip2 > clip1) {
		t.Errorf("smaller aperture value %v = want > larger aperture value %v", clip2, clip1)
	}
}
