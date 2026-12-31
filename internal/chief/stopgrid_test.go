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

// TestPhysicalStopGridPassesStop pins the physical-stop pupil model: an
// off-axis field's grid is sampled on the stop aperture, so every launched ray
// crosses the stop inside its clear diameter (positive aperture margin) even
// when pupil aberration displaces the paraxial entrance pupil.
func TestPhysicalStopGridPassesStop(t *testing.T) {
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-BK7", ND: 1.5168, VD: 64.17})
	surfaces := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0.02, Thickness: 5.0, Material: types.Material{Key: "N-BK7"}, Diameter: 30.0},
		{ID: 2, Type: types.Sphere, Curvature: -0.02, Thickness: 10.0, Material: types.Material{Key: "N-BK7"}, Diameter: 30.0},
		{ID: 3, Type: types.Sphere, Curvature: 0.0, Thickness: 25.0, Material: types.Material{}, Diameter: 10.0},
		{ID: 4, Type: types.Sphere, Curvature: 1.0 / 70.0, Thickness: 4.0, Material: types.Material{Key: "N-BK7"}, Diameter: 40.0},
		{ID: 5, Type: types.Sphere, Curvature: -1.0 / 70.0, Thickness: 5.0, Material: types.Material{}, Diameter: 40.0},
		{ID: 6, Type: types.Sphere, Curvature: 0.0, Thickness: 0.0, Material: types.Material{}, Diameter: 40.0},
	}
	surface.Precompute(surfaces)
	const wl = 0.00058756
	fields := []types.FieldDef{{Angle: 0, Direction: []float64{0, 1}}, {Angle: 12, Direction: []float64{0, 1}}}
	pol := types.NewCircularJones(true)
	results := DetermineChiefRaysGrid(types.System{Surfaces: surfaces, StopSurface: 3},
		fields, 6, 32, gc, pol, wl, true, types.GridPolar, nil, nil, nil, nil, 0, 0)
	if len(results) != 2 {
		t.Fatalf("got %d results, want 2", len(results))
	}
	engine := ray.NewEngine(gc, nil)
	path := dls.BuildPath(surfaces)
	for fi, r := range results {
		if len(r.GridPoints) == 0 {
			t.Fatalf("field %d: no grid points", fi)
		}
		// Track the surviving grid points' stop heights; at least one must sit
		// on the stop rim (within the launch tolerance).
		maxH := 0.0
		for gi, gp := range r.GridPoints {
			tr := engine.TraceRay(types.Ray{
				Wavelength: wl,
				Initial:    types.RayState{Origin: gp.Origin, Direction: gp.Direction},
				Path:       path,
				Jones:      pol,
				Lenient:    true,
			}, surfaces, false)
			found := false
			for _, sr := range tr.Surfaces {
				if sr.SurfaceID != 3 {
					continue
				}
				found = true
				if sr.EffectiveDiameter <= 0 {
					t.Errorf("field %d grid %d: stop result has no effective diameter", fi, gi)
				}
				if sr.ApertureMargin < -1e-6 {
					t.Errorf("field %d grid %d: stop aperture margin %.3g mm (clipped)", fi, gi, sr.ApertureMargin)
				}
				h := math.Hypot(sr.Position.X, sr.Position.Y)
				if h > maxH {
					maxH = h
				}
				break
			}
			if !found {
				t.Errorf("field %d grid %d: ray never reached the stop", fi, gi)
			}
		}
		// The polar grid's outer ring sits at 0.9 of the aperture radius.
		if math.Abs(maxH-4.5) > 0.02 || maxH > 5.0 {
			t.Errorf("field %d: max stop height %.4f mm, want the 0.9-ring 4.5 mm inside the 5 mm stop", fi, maxH)
		}
	}
}

// TestPhysicalStopGridRimRaysPassTheStop pins the endpoint contract: every
// grid pattern, including the rim-sampling profile used by the device kernel
// (OuterRim true) and the hex grid that reaches the full diameter, must cross
// the stop with a non-negative aperture margin.
func TestPhysicalStopGridRimRaysPassTheStop(t *testing.T) {
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-BK7", ND: 1.5168, VD: 64.17})
	surfaces := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0.02, Thickness: 5.0, Material: types.Material{Key: "N-BK7"}, Diameter: 30.0},
		{ID: 2, Type: types.Sphere, Curvature: -0.02, Thickness: 10.0, Material: types.Material{Key: "N-BK7"}, Diameter: 30.0},
		{ID: 3, Type: types.Sphere, Curvature: 0.0, Thickness: 25.0, Material: types.Material{}, Diameter: 10.0},
		{ID: 4, Type: types.Sphere, Curvature: 1.0 / 70.0, Thickness: 4.0, Material: types.Material{Key: "N-BK7"}, Diameter: 40.0},
		{ID: 5, Type: types.Sphere, Curvature: -1.0 / 70.0, Thickness: 5.0, Material: types.Material{}, Diameter: 40.0},
		{ID: 6, Type: types.Sphere, Curvature: 0.0, Thickness: 0.0, Material: types.Material{}, Diameter: 40.0},
	}
	surface.Precompute(surfaces)
	const wl = 0.00058756
	pol := types.NewCircularJones(true)
	engine := ray.NewEngine(gc, nil)
	path := dls.BuildPath(surfaces)
	fields := []types.FieldDef{{Angle: 0, Direction: []float64{0, 1}}, {Angle: 12, Direction: []float64{0, 1}}}
	for _, grid := range []types.GridType{types.GridPolar, types.GridSquare, types.GridHex} {
		for _, outerRim := range []bool{false, true} {
			sys := types.System{Surfaces: surfaces, StopSurface: 3, Profile: types.TraceProfile{OuterRim: outerRim}}
			results := DetermineChiefRaysGridMode(sys, fields, 6, 64, gc, pol, wl, true,
				grid, nil, nil, nil, nil, 0, 0, "")
			if len(results) != 2 {
				t.Fatalf("%s/outerRim=%v: got %d results", grid, outerRim, len(results))
			}
			for fi, r := range results {
				if len(r.GridPoints) == 0 {
					t.Errorf("%s/outerRim=%v field %d: no grid points", grid, outerRim, fi)
					continue
				}
				for gi, gp := range r.GridPoints {
					tr := engine.TraceRay(types.Ray{
						Wavelength: wl,
						Initial:    types.RayState{Origin: gp.Origin, Direction: gp.Direction},
						Path:       path, Jones: pol, Lenient: true,
					}, surfaces, false)
					for _, sr := range tr.Surfaces {
						if sr.SurfaceID != 3 {
							continue
						}
						if sr.ApertureMargin < -1e-9 {
							t.Errorf("%s/outerRim=%v field %d grid %d: stop margin %.3g mm (h=%.9f, R=5)",
								grid, outerRim, fi, gi, sr.ApertureMargin,
								math.Hypot(sr.Position.X, sr.Position.Y))
						}
						break
					}
				}
			}
		}
	}
}
