package render

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/types"
)

func fallbackSurfaces() []types.Surface {
	return []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0.01, Thickness: 2, Material: types.Material{Key: "1.81:22.8"}},
		{ID: 2, Type: types.Sphere, Curvature: -0.01, Thickness: 2, Material: types.Material{Key: "AIR"}},
	}
}

func rayHitting(id string, hits map[int]float64) types.RayResult {
	r := types.RayResult{ID: id}
	for sid := 1; sid <= len(hits); sid++ {
		y, ok := hits[sid]
		if !ok {
			continue
		}
		r.Surfaces = append(r.Surfaces, types.SurfaceResult{
			SurfaceID: sid,
			Position:  types.Vec3{Z: float64(sid), Y: y},
		})
	}
	return r
}

func TestDisplayApertureFallsBackToDrawnRayHeights(t *testing.T) {
	cfg := Config{
		Surfaces: fallbackSurfaces(),
		Results: []types.RayResult{
			rayHitting("marginal", map[int]float64{1: 4, 2: 3.5}),
			rayHitting("chief", map[int]float64{1: 1, 2: 1}),
		},
		InvalidRays: InvalidRayHide,
	}
	got := resolveDisplayAperture(cfg)
	if math.Abs(got.semi[0]-4) > 1e-9 || math.Abs(got.semi[1]-3.5) > 1e-9 {
		t.Fatalf("fallback semi = %v, want [4 3.5]", got.semi)
	}
	if len(got.fallbacks) != 2 || got.fallbacks[0] != 1 || got.fallbacks[1] != 2 {
		t.Errorf("fallback IDs = %v, want [1 2]", got.fallbacks)
	}
	sc := buildScene(cfg)
	if len(sc.elements) != 1 || math.Abs(sc.elements[0].h1-4) > 1e-9 || math.Abs(sc.elements[0].h2-3.5) > 1e-9 {
		t.Errorf("element heights = %+v, want 4 / 3.5", sc.elements)
	}
}

func TestDisplayApertureClearApertureWinsOverRays(t *testing.T) {
	surfs := fallbackSurfaces()
	surfs[0].Diameter = 5
	surfs[1].ComputedDiameter = 4
	cfg := Config{
		Surfaces: surfs,
		Results:  []types.RayResult{rayHitting("marginal", map[int]float64{1: 8, 2: 8})},
	}
	got := resolveDisplayAperture(cfg)
	if math.Abs(got.semi[0]-2.5) > 1e-9 || math.Abs(got.semi[1]-2) > 1e-9 {
		t.Fatalf("declared/computed semi = %v, want [2.5 2]", got.semi)
	}
	if len(got.fallbacks) != 0 {
		t.Errorf("fallback IDs = %v, want none when apertures are declared", got.fallbacks)
	}
}

func TestDisplayApertureIgnoresHiddenInvalidRaysAndCapsMax(t *testing.T) {
	surfs := fallbackSurfaces()
	surfs[0].MaxDiameter = 6 // fallback capped at 3 mm semi-diameter
	cfg := Config{
		Surfaces:    surfs,
		InvalidRays: InvalidRayHide,
		Results: []types.RayResult{
			func() types.RayResult {
				r := rayHitting("bad", map[int]float64{1: 10, 2: 10})
				r.Surfaces[1].ErrorCode = "aperture_stop"
				return r
			}(),
		},
	}
	got := resolveDisplayAperture(cfg)
	if got.semi[0] > 3+1e-9 {
		t.Errorf("fallback semi = %v, want capped by max_diameter/2 = 3", got.semi[0])
	}
	// The ray is hidden, so surface 2 has no height; it shares the element
	// partner's resolved height.
	if math.Abs(got.semi[1]-got.semi[0]) > 1e-9 {
		t.Errorf("partner semi = %v, want %v", got.semi[1], got.semi[0])
	}
}

func TestDisplayApertureUsesFanRays(t *testing.T) {
	cr := types.ChiefRayResult{
		FieldAngle: 10,
		RayFan: &types.RayFan{Meridional: []types.FanPoint{
			{Path: []types.SurfaceResult{
				{SurfaceID: 1, Position: types.Vec3{Y: 6}},
				{SurfaceID: 2, Position: types.Vec3{Y: 5}},
			}},
		}},
	}
	cfg := Config{Surfaces: fallbackSurfaces(), ChiefRays: []types.ChiefRayResult{cr}, MaxFanRays: 11}
	got := resolveDisplayAperture(cfg)
	if math.Abs(got.semi[0]-6) > 1e-9 || math.Abs(got.semi[1]-5) > 1e-9 {
		t.Errorf("fan fallback semi = %v, want [6 5]", got.semi)
	}
	// Hiding fan rays (--fan-rays 0) removes that source.
	cfg.MaxFanRays = 0
	got = resolveDisplayAperture(cfg)
	if got.semi[0] != 1 {
		t.Errorf("without fan rays semi = %v, want last-resort 1", got.semi[0])
	}
}
