package optimize

import (
	"math"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

func softSpotTestLens(aperture float64) (*glass.Catalog, []types.Surface) {
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-BK7", ND: 1.5168, VD: 64.17})
	s := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0.02, Thickness: 5.0, Material: types.Material{Key: "N-BK7"}, Diameter: 20.0},
		{ID: 2, Type: types.Sphere, Curvature: -0.02, Thickness: 46.0, Material: types.Material{}, Diameter: aperture},
		{ID: 3, Type: types.Sphere, Curvature: 0, Thickness: 0, Material: types.Material{}, Diameter: 100.0},
	}
	surface.Precompute(s)
	return gc, s
}

func floatPtr(v float64) *float64 { return &v }

func TestSoftSpotKindRoutingDefaultsAndNormalization(t *testing.T) {
	if isGridKind(MeritSoftSpotRMS) {
		t.Error("isGridKind(soft_spot_rms) = true; it has a dedicated evaluator")
	}
	if !isGridTraceKind(MeritSoftSpotRMS) || !isTraceKind(MeritSoftSpotRMS) {
		t.Error("soft_spot_rms must precompute a pupil grid and be a trace kind")
	}
	if isDiffractionKind(MeritSoftSpotRMS) {
		t.Error("isDiffractionKind(soft_spot_rms) = true")
	}
	if got := (&meritTerm{kind: MeritSoftSpotRMS, target: 0.01}).residualTarget(); got != 0.01 {
		t.Errorf("residualTarget(soft_spot_rms) = %v, want target 0.01", got)
	}
	// Spot-size normalization uses the Airy radius.
	scale := normalizationScale(MeritSoftSpotRMS, 0.00058756, 0.003, nil)
	if scale != 0.003 {
		t.Errorf("normalizationScale(soft_spot_rms) = %v, want the Airy radius 0.003", scale)
	}

	// Defaults and explicit overrides.
	sa, pw := resolveSoftOptions(nil, nil)
	if sa != 0.05 || pw != 0.05 {
		t.Errorf("defaults = (%v, %v), want (0.05, 0.05)", sa, pw)
	}
	sa, pw = resolveSoftOptions(floatPtr(0.02), floatPtr(0))
	if sa != 0.02 || pw != 0 {
		t.Errorf("overrides = (%v, %v), want (0.02, 0)", sa, pw)
	}
	sa, pw = resolveSoftOptions(floatPtr(-1), floatPtr(-2))
	if sa != 0.05 || pw != 0 {
		t.Errorf("non-positive handling = (%v, %v), want (0.05, 0)", sa, pw)
	}
}

func TestSoftSpotYAMLFieldsAndBuilder(t *testing.T) {
	var term types.MeritTerm
	if err := yaml.Unmarshal([]byte("kind: soft_spot_rms\nsoft_aperture: 0.02\nprogress_weight: 0\n"), &term); err != nil {
		t.Fatal(err)
	}
	if term.SoftAperture == nil || *term.SoftAperture != 0.02 {
		t.Errorf("soft_aperture = %v, want 0.02", term.SoftAperture)
	}
	if term.ProgressWeight == nil || *term.ProgressWeight != 0 {
		t.Errorf("progress_weight = %v, want explicit 0", term.ProgressWeight)
	}
	var omitted types.MeritTerm
	if err := yaml.Unmarshal([]byte("kind: soft_spot_rms\n"), &omitted); err != nil {
		t.Fatal(err)
	}
	if omitted.SoftAperture != nil || omitted.ProgressWeight != nil {
		t.Error("omitted soft fields must stay nil so defaults apply")
	}

	ci := ConfigInput{
		Surfaces: []types.Surface{{ID: 1, Type: types.Sphere}},
		Fields:   []types.FieldItem{{ID: 0, AngleDeg: 0, Weight: 1}},
	}
	mt := buildMeritTermFromTypes(types.MeritTerm{
		Kind: MeritSoftSpotRMS, Field: 0, Weight: 1,
		SoftAperture: floatPtr(0.02), ProgressWeight: floatPtr(0),
	}, ci, nil)
	if mt.softAperture != 0.02 || mt.progressWeight != 0 {
		t.Errorf("builder soft options = (%v, %v), want (0.02, 0)", mt.softAperture, mt.progressWeight)
	}
	mt = buildMeritTermFromTypes(types.MeritTerm{Kind: MeritSoftSpotRMS, Field: 0, Weight: 1}, ci, nil)
	if mt.softAperture != 0.05 || mt.progressWeight != 0.05 {
		t.Errorf("builder defaults = (%v, %v), want (0.05, 0.05)", mt.softAperture, mt.progressWeight)
	}
}

func TestSoftSpotEvaluationMatchesSoftGridAndSharesCache(t *testing.T) {
	// 17.51 mm puts the outer ring inside the failure-side transition band
	// (-soft_aperture < margin < 0), so the soft grid differs from both the
	// hard clipped spot and a wider soft_aperture.
	gc, surfaces := softSpotTestLens(17.51)
	const wl = 0.00058756
	sa, pw := 0.05, 0.05
	cfg := Config{
		Surfaces:    surfaces,
		StopSurface: 1,
		MeritTerms: []MeritTerm{{
			Kind: MeritSoftSpotRMS, FieldIndex: -1, FieldWeight: 1,
			Wavelength: wl, WavWeight: 1, Weight: 1,
			SoftAperture: floatPtr(sa), ProgressWeight: floatPtr(pw),
		}},
		GlassCatalog: gc,
		NumRays:      32,
	}
	opt := NewOptimizer(cfg)
	ccfg := opt.primaryConfig()
	term := &ccfg.meritTerms[0]

	cache := newEvalGridCache()
	opt.precomputeGrids(ccfg, surfaces, gc, cache, appliedPupil{})
	if len(cache.spots) != 1 {
		t.Fatalf("precompute cached %d grids, want 1 soft grid", len(cache.spots))
	}
	for k := range cache.spots {
		if !k.soft || k.softAperture != sa {
			t.Errorf("cache key = %+v, want soft with width %v", k, sa)
		}
	}

	pupilZ := opt.gridCentring(ccfg, appliedPupil{}, 0)
	hard, _ := dls.TraceFieldGrid(gc, surfaces, ccfg.stopSurface, pupilZ, 0, []float64{0, 1}, wl, opt.gridMargin, opt.numRays, opt.gridRotation, opt.gridWorkers(), 0, nil)
	wantHard := dls.ComputeSpotRMS(hard)
	softPts, _ := dls.TraceFieldSoftGrid(gc, surfaces, ccfg.stopSurface, pupilZ, 0, []float64{0, 1}, wl, opt.gridMargin, opt.numRays, opt.gridRotation, opt.gridWorkers(), 0, nil, sa)
	wantSoft := dls.ComputeSoftSpotRMS(softPts, pw)

	gotSoft := opt.evaluateKindTerm(ccfg, term, surfaces, gc, cache, appliedPupil{})
	if math.Abs(gotSoft-wantSoft) > 1e-12 {
		t.Errorf("evaluateKindTerm(soft_spot_rms) = %v, want %v", gotSoft, wantSoft)
	}
	// Full merit assembly routes the term through evaluateKindTerm (not the
	// hard grid kind path) and squares the unnormalized residual.
	if gotMerit := opt.EvaluateMerit(opt.InitialState()); math.Abs(gotMerit-gotSoft*gotSoft) > 1e-12 {
		t.Errorf("EvaluateMerit(soft_spot_rms) = %v, want %v", gotMerit, gotSoft*gotSoft)
	}
	// The hard spot kind is unchanged and remains a different value/route.
	hardTerm := &meritTerm{kind: MeritSpotRMS, fieldIndex: -1, fieldAngle: 0, wavelength: wl, fieldWeight: 1, wavWeight: 1, weight: 1}
	if gotHard := opt.evaluateKindTerm(ccfg, hardTerm, surfaces, gc, nil, appliedPupil{}); math.Abs(gotHard-wantHard) > 1e-12 {
		t.Errorf("evaluateKindTerm(spot_rms) = %v, want unchanged hard RMS %v", gotHard, wantHard)
	}
	if math.Abs(gotSoft-wantHard) < 1e-9 {
		t.Error("soft and hard spot values coincide on the clipping fixture; test is not discriminating")
	}

	// Two soft terms with the same width share one cached grid; a different
	// width traces its own grid (the weights depend on it).
	shared := *term
	sameCache := newEvalGridCache()
	if got := opt.evaluateKindTerm(ccfg, term, surfaces, gc, sameCache, appliedPupil{}); math.Abs(got-wantSoft) > 1e-12 {
		t.Fatalf("first cached evaluation = %v, want %v", got, wantSoft)
	}
	if got := opt.evaluateKindTerm(ccfg, &shared, surfaces, gc, sameCache, appliedPupil{}); math.Abs(got-wantSoft) > 1e-12 {
		t.Fatalf("shared cached evaluation = %v, want %v", got, wantSoft)
	}
	if len(sameCache.spots) != 1 {
		t.Errorf("same-width pair cached %d grids, want 1", len(sameCache.spots))
	}
	wide := *term
	wide.softAperture = 0.2
	if got := opt.evaluateKindTerm(ccfg, &wide, surfaces, gc, sameCache, appliedPupil{}); math.Abs(got-wantSoft) < 1e-12 {
		t.Error("a wider soft_aperture must change the soft spot value")
	}
	if len(sameCache.spots) != 2 {
		t.Errorf("different-width terms cached %d grids, want 2", len(sameCache.spots))
	}
}
