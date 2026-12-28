package optimize

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

// traceActualGeometricMTF traces a fresh pupil grid for the given surfaces and
// returns the exact direct-sum geometric MTF (the existing ComputeGeometricMTF
// measurement) on the sagittal and tangential axes.
func traceActualGeometricMTF(t *testing.T, gc *glass.Catalog, surfaces []types.Surface, angle, wl, freq float64, rays int) (sag, tan float64) {
	t.Helper()
	surfs := append([]types.Surface(nil), surfaces...)
	surface.Precompute(surfs)
	cfg := Config{
		Surfaces:     surfs,
		Variables:    []Variable{},
		GlassCatalog: gc,
		NumRays:      rays,
	}
	opt := NewOptimizer(cfg)
	ccfg := opt.primaryConfig()
	cache := newEvalGridCache()
	term := &meritTerm{
		kind:       MeritGeometricMTFSag,
		fieldAngle: angle,
		fieldIndex: -1,
		wavelength: wl,
		frequency:  freq,
	}
	points := opt.gridForTerm(cache, gc, surfs, ccfg, term, appliedPupil{})
	return dls.ComputeGeometricMTF(points, freq)
}

// TestCumulantMTFOptimizationImprovesActualGeometricMTF is the "result really
// improves" regression: the smooth cumulant surrogate drives DLS from a badly
// degraded triplet and the exact geometric MTF measured on a fresh trace after
// the solve must be higher than before it (both axes on the on-axis field).
func TestCumulantMTFOptimizationImprovesActualGeometricMTF(t *testing.T) {
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "SK18", ND: 1.63854, VD: 55.42})
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "SF12", ND: 1.64831, VD: 33.84})

	makeSurfaces := func() []types.Surface {
		s := []types.Surface{
			{ID: 1, Type: types.Sphere, Curvature: 0.12, Thickness: 1.524, Material: types.Material{Key: "SK18"}, Diameter: 10.0},
			{ID: 2, Type: types.Sphere, Curvature: -0.004177, Thickness: 2.3368, Material: types.Material{}, Diameter: 10.0},
			{ID: 3, Type: types.Sphere, Curvature: -0.05, Thickness: 0.508, Material: types.Material{Key: "SF12"}, Diameter: 6.0},
			{ID: 4, Type: types.Sphere, Curvature: 0.094413, Thickness: 1.4986, Material: types.Material{}, Diameter: 6.0},
			{ID: 5, Type: types.Sphere, Curvature: 0, Thickness: 1.016, Material: types.Material{}, Diameter: 3.7825297358},
			{ID: 6, Type: types.Sphere, Curvature: 0.025, Thickness: 1.524, Material: types.Material{Key: "SK18"}, Diameter: 6.0},
			{ID: 7, Type: types.Sphere, Curvature: -0.15, Thickness: 21.36695183553, Material: types.Material{}, Diameter: 6.0},
			{ID: 8, Type: types.Sphere, Curvature: 0, Thickness: 0.0, Material: types.Material{}},
		}
		surface.Precompute(s)
		return s
	}

	const wl = 0.0005876
	const freq = 5.0
	const rays = 128
	const target = 0.2

	terms := []MeritTerm{
		{Kind: MeritCumulantMTFSag, FieldAngle: 0, FieldDir: []float64{0, 1}, FieldWeight: 1, Wavelength: wl, WavWeight: 1, Weight: 1, Frequency: freq, Target: target},
		{Kind: MeritCumulantMTFTan, FieldAngle: 0, FieldDir: []float64{0, 1}, FieldWeight: 1, Wavelength: wl, WavWeight: 1, Weight: 1, Frequency: freq, Target: target},
	}
	variables := []Variable{
		{Name: "s1_curvature", SurfaceID: 1, Param: "curvature", Min: 0.02, Max: 0.3},
		{Name: "s3_curvature", SurfaceID: 3, Param: "curvature", Min: -0.3, Max: -0.01},
		{Name: "s6_curvature", SurfaceID: 6, Param: "curvature", Min: 0.005, Max: 0.5},
		{Name: "s7_curvature", SurfaceID: 7, Param: "curvature", Min: -0.3, Max: -0.01},
	}

	startSurfaces := makeSurfaces()
	beforeSag, beforeTan := traceActualGeometricMTF(t, gc, startSurfaces, 0, wl, freq, 256)

	cfg := Config{
		Surfaces:     makeSurfaces(),
		Variables:    variables,
		MeritTerms:   terms,
		GlassCatalog: gc,
		NumRays:      rays,
		MaxIter:      30,
	}
	opt := NewOptimizer(cfg)
	res := opt.Optimize()

	if res.AfterMerit >= res.BeforeMerit {
		t.Fatalf("cumulant merit did not improve: before=%v after=%v", res.BeforeMerit, res.AfterMerit)
	}
	x := make([]float64, len(res.Variables))
	for i, v := range res.Variables {
		x[i] = v.After
	}
	finalMap, _ := opt.FinalConfigs(x)
	afterSag, afterTan := traceActualGeometricMTF(t, gc, finalMap[opt.primaryConfig().id], 0, wl, freq, 256)

	t.Logf("merit %.6g -> %.6g (%d iters, status %s); actual geometric MTF sag %.6f -> %.6f, tan %.6f -> %.6f",
		res.BeforeMerit, res.AfterMerit, res.Iterations, res.Status, beforeSag, afterSag, beforeTan, afterTan)

	if !(afterSag > beforeSag+1e-3) || !(afterTan > beforeTan+1e-3) {
		t.Errorf("actual geometric MTF did not improve: sag %.6f -> %.6f, tan %.6f -> %.6f", beforeSag, afterSag, beforeTan, afterTan)
	}
	if math.IsNaN(afterSag) || math.IsNaN(afterTan) {
		t.Errorf("actual geometric MTF is NaN: sag=%v tan=%v", afterSag, afterTan)
	}
}
