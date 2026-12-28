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
