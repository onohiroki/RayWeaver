package ray

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

// apertureTrack is a flat plate with one aperture surface (ID 2) and an image
// plane. A ray parallel to the axis at height h either passes or clips there.
func apertureTrack(s types.Surface) []types.Surface {
	return []types.Surface{
		{ID: 1, Type: types.Sphere, Thickness: 10, Material: types.Material{}, Diameter: 100},
		s,
		{ID: 3, Type: types.Sphere, Thickness: 100, Material: types.Material{}, Diameter: 100},
	}
}

func traceHeight(t *testing.T, surf types.Surface, h float64, ray types.Ray) types.RayResult {
	t.Helper()
	surfaces := apertureTrack(surf)
	surface.Precompute(surfaces)
	ray.Initial = types.RayState{Origin: types.Vec3{X: 0, Y: h, Z: -10}, Direction: types.Vec3{Z: 1}}
	ray.Path = []int{0, 1, 2, 3}
	return NewEngine(nil, nil).TraceRay(ray, surfaces, false)
}

func TestFixedDiameterClipsEveryPolicy(t *testing.T) {
	surf := types.Surface{ID: 2, Type: types.Sphere, Diameter: 6, ComputedDiameter: 2}
	for _, policy := range []types.Ray{{}, {SkipComputedApertureCheck: true}, {IgnoreOpenApertureCaps: true}} {
		tr := traceHeight(t, surf, 4, policy)
		if tr.ErrorCode != string(ErrApertureStop) {
			t.Errorf("policy %+v: error = %q, want aperture_stop at the fixed 6 mm", policy, tr.ErrorCode)
		}
	}
}

func TestComputedApertureClipsOnlyReports(t *testing.T) {
	surf := types.Surface{ID: 2, Type: types.Sphere, ComputedDiameter: 4, MaxDiameter: 20}
	// Report: computed 4 clips a 3 mm ray.
	if tr := traceHeight(t, surf, 3, types.Ray{}); tr.ErrorCode != string(ErrApertureStop) {
		t.Errorf("report clip = %q, want aperture_stop at the computed 4 mm", tr.ErrorCode)
	}
	// Solver: computed is ignored; max 20 passes.
	if tr := traceHeight(t, surf, 3, types.Ray{SkipComputedApertureCheck: true}); tr.ErrorCode != "" {
		t.Errorf("solver clip = %q, want no clip at max 20 mm", tr.ErrorCode)
	}
	// Fit measurement: computed and max are open.
	if tr := traceHeight(t, surf, 15, types.Ray{IgnoreOpenApertureCaps: true}); tr.ErrorCode != "" {
		t.Errorf("fit measurement clip = %q, want no clip", tr.ErrorCode)
	}
	// Solver still clips at max.
	if tr := traceHeight(t, surf, 15, types.Ray{SkipComputedApertureCheck: true}); tr.ErrorCode != string(ErrApertureStop) {
		t.Errorf("solver max clip = %q, want aperture_stop at the 20 mm cap", tr.ErrorCode)
	}
}

// TestApertureMarginRecorded verifies that every trace records the effective
// diameter it enforced and the signed radial clearance on both passing and
// clipping surface results, without needing SoftTrace. This is the data
// `list rays` shows and vignette attributes clipping to.
func TestApertureMarginRecorded(t *testing.T) {
	surf := types.Surface{ID: 2, Type: types.Sphere, Diameter: 6, ComputedDiameter: 2}
	surfaceAt := func(t *testing.T, tr types.RayResult, id int) types.SurfaceResult {
		t.Helper()
		for _, sr := range tr.Surfaces {
			if sr.SurfaceID == id {
				return sr
			}
		}
		t.Fatalf("surface %d not in trace result: %+v", id, tr.Surfaces)
		return types.SurfaceResult{}
	}

	// Inside the fixed 6 mm aperture (radius 3): 2 mm high gives 1 mm clearance.
	inside := traceHeight(t, surf, 2, types.Ray{})
	if inside.ErrorCode != "" {
		t.Fatalf("2 mm ray error = %q, want none", inside.ErrorCode)
	}
	sr := surfaceAt(t, inside, 2)
	if !sr.HasApertureMargin || math.Abs(sr.EffectiveDiameter-6) > 1e-12 {
		t.Errorf("inside surface: has=%v effective=%v, want true/6", sr.HasApertureMargin, sr.EffectiveDiameter)
	}
	if math.Abs(sr.ApertureMargin-1) > 1e-12 {
		t.Errorf("inside margin = %v, want 1 (radius 3 - height 2)", sr.ApertureMargin)
	}

	// Outside the fixed 6 mm aperture: the stopping result carries the margin.
	outside := traceHeight(t, surf, 4, types.Ray{IncludeErrorSurfaces: true})
	if outside.ErrorCode != string(ErrApertureStop) {
		t.Fatalf("4 mm ray error = %q, want aperture_stop", outside.ErrorCode)
	}
	sr = surfaceAt(t, outside, 2)
	if !sr.HasApertureMargin || math.Abs(sr.EffectiveDiameter-6) > 1e-12 {
		t.Errorf("clipped surface: has=%v effective=%v, want true/6", sr.HasApertureMargin, sr.EffectiveDiameter)
	}
	if math.Abs(sr.ApertureMargin-(-1)) > 1e-12 {
		t.Errorf("clipped margin = %v, want -1 (radius 3 - height 4)", sr.ApertureMargin)
	}
}

// TestApertureMarginFollowsTracePolicy verifies the recorded diameter is the
// one the policy enforced: computed in report mode, max in solver mode, and
// absent when the fit measurement opens the aperture.
func TestApertureMarginFollowsTracePolicy(t *testing.T) {
	surf := types.Surface{ID: 2, Type: types.Sphere, ComputedDiameter: 4, MaxDiameter: 20}
	find := func(tr types.RayResult) (types.SurfaceResult, bool) {
		for _, sr := range tr.Surfaces {
			if sr.SurfaceID == 2 {
				return sr, true
			}
		}
		return types.SurfaceResult{}, false
	}

	// Report policy: computed 4 mm clips a 3 mm ray (radius 2 - height 3).
	report := traceHeight(t, surf, 3, types.Ray{IncludeErrorSurfaces: true})
	if report.ErrorCode != string(ErrApertureStop) {
		t.Fatalf("report ray error = %q, want aperture_stop", report.ErrorCode)
	}
	sr, _ := find(report)
	if math.Abs(sr.EffectiveDiameter-4) > 1e-12 || math.Abs(sr.ApertureMargin-(-1)) > 1e-12 {
		t.Errorf("report aperture = (%v, %v), want (4, -1)", sr.EffectiveDiameter, sr.ApertureMargin)
	}

	// Solver policy: computed is ignored, max 20 mm passes with radius 10 - 3.
	solver := traceHeight(t, surf, 3, types.Ray{SkipComputedApertureCheck: true})
	if solver.ErrorCode != "" {
		t.Fatalf("solver ray error = %q, want none", solver.ErrorCode)
	}
	sr, _ = find(solver)
	if math.Abs(sr.EffectiveDiameter-20) > 1e-12 || math.Abs(sr.ApertureMargin-7) > 1e-12 {
		t.Errorf("solver aperture = (%v, %v), want (20, 7)", sr.EffectiveDiameter, sr.ApertureMargin)
	}

	// Fit measurement: both computed and max are open, so no aperture is recorded.
	fit := traceHeight(t, surf, 3, types.Ray{IgnoreOpenApertureCaps: true})
	if fit.ErrorCode != "" {
		t.Fatalf("fit ray error = %q, want none", fit.ErrorCode)
	}
	sr, _ = find(fit)
	if sr.HasApertureMargin || sr.EffectiveDiameter != 0 {
		t.Errorf("fit surface recorded an aperture: has=%v effective=%v", sr.HasApertureMargin, sr.EffectiveDiameter)
	}
}

func TestMaxDiameterIsIgnoredWithAFixedDiameter(t *testing.T) {
	// A fixed 6 mm wins; the 2 mm max is stale input the normalizer drops.
	surf := types.Surface{ID: 2, Type: types.Sphere, Diameter: 6, MaxDiameter: 2}
	if tr := traceHeight(t, surf, 2, types.Ray{}); tr.ErrorCode != "" {
		t.Errorf("2 mm ray clipped by the ignored max: %q", tr.ErrorCode)
	}
	if tr := traceHeight(t, surf, 4, types.Ray{}); tr.ErrorCode != string(ErrApertureStop) {
		t.Errorf("4 mm ray = %q, want the fixed 6 mm to clip it", tr.ErrorCode)
	}
	if got := surf.ReportDiameter(); math.Abs(got-6) > 1e-12 {
		t.Errorf("ReportDiameter = %v, want 6 (the fixed diameter wins over max)", got)
	}
}
