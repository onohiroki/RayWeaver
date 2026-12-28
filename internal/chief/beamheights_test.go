package chief

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/ray"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

// TestBeamHeightsMatchTheEnvelope pins the contract the seed's glass-edge gate
// depends on: the beam extent the grid trace reports with the result is the one
// chief.BeamEnvelope measures (same surface-local radius, same maximum over the
// grid), so the CPU can judge an element's edge at the beam without paying for a
// second trace. The device kernel reports the same number as hmax.
func TestBeamHeightsMatchTheEnvelope(t *testing.T) {
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-BK7", ND: 1.5168, VD: 64.17})
	// Generous fixed apertures: nothing clips, so every surface both paths see
	// carries the same rays and the two measurements must agree exactly.
	surfaces := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0.01, Thickness: 6, Material: types.Material{Key: "N-BK7"}, Diameter: 80},
		{ID: 2, Type: types.Sphere, Curvature: -0.012, Thickness: 10, Material: types.Material{}, Diameter: 80},
		{ID: 3, Type: types.Sphere, Curvature: 0.004, Thickness: 5, Material: types.Material{Key: "N-BK7"}, Diameter: 80},
		{ID: 4, Type: types.Sphere, Curvature: 0, Thickness: 70, Material: types.Material{}, Diameter: 80},
	}
	surface.Precompute(surfaces)
	pol := types.NewCircularJones(true)
	pupil := &types.ResolvedPupil{Mode: "virtual_entrance_pupil", AxialPosition: 0, Diameter: 40}
	res := DetermineChiefRaysGridMode(types.System{Surfaces: surfaces},
		[]types.FieldDef{{Angle: 8, Direction: []float64{0, 1}}},
		4, 64, gc, pol, 0.00058756, false, types.GridPolar,
		nil, nil, nil, pupil, 0, 0, "")
	if len(res) != 1 {
		t.Fatalf("results = %d, want 1", len(res))
	}
	if res[0].PrescribedTraced != res[0].PrescribedTotal {
		t.Fatalf("fixture clips the grid: %d/%d survived", res[0].PrescribedTraced, res[0].PrescribedTotal)
	}
	if len(res[0].BeamHeights) != len(surfaces) {
		t.Fatalf("beam heights = %d entries, want %d (one per surface)", len(res[0].BeamHeights), len(surfaces))
	}
	engine := ray.NewEngine(gc, nil)
	env := BeamEnvelope(res, engine, surfaces, dls.BuildPath(surfaces), 0.00058756, pol)
	for k := range surfaces {
		want := env[surfaces[k].ID]
		if want <= 0 {
			t.Fatalf("surface %d has no envelope: the fixture is wrong", surfaces[k].ID)
		}
		if got := res[0].BeamHeights[k]; math.Abs(got-want) > 1e-9 {
			t.Fatalf("surface %d: beam height %v, envelope %v", surfaces[k].ID, got, want)
		}
	}
}
