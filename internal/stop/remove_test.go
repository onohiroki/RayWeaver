package stop

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/types"
)

// removeRequest builds a RemoveRequest from a materialization report: the
// entrance pupils the inserted stops deliver are what the removal declares.
func removeRequest(ids []string, surfaces [][]types.Surface, rep Report) RemoveRequest {
	epz := make([]float64, len(rep.Configs))
	epd := make([]float64, len(rep.Configs))
	for i := range rep.Configs {
		epz[i] = rep.Configs[i].EntrancePupilZ
		epd[i] = rep.Configs[i].EntrancePupilDiameter
	}
	return RemoveRequest{
		ConfigIDs:   ids,
		Surfaces:    surfaces,
		Reference:   rep.Reference,
		StopSurface: rep.StopID,
		EPZ:         epz,
		EPD:         epd,
		Wavelength:  testWavelength,
		Glass:       glass.NewCatalog(),
	}
}

func sameSurfaces(a, b []types.Surface) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID || a[i].Type != b[i].Type ||
			math.Abs(a[i].Curvature-b[i].Curvature) > 1e-12 ||
			math.Abs(a[i].Thickness-b[i].Thickness) > 1e-12 ||
			math.Abs(a[i].Diameter-b[i].Diameter) > 1e-12 ||
			a[i].Material != b[i].Material || a[i].Role != b[i].Role {
			return false
		}
	}
	return true
}

// TestRemoveIsTheInverseOfMaterialize: the deleted plane's gap is folded back
// into the surface in front of it, so the surface list returns to the original.
func TestRemoveIsTheInverseOfMaterialize(t *testing.T) {
	src := doublet(5)
	inserted, rep, err := Materialize(request([][]types.Surface{src}, []string{"cfg"}, 0, 6, 10, Rear))
	if err != nil {
		t.Fatalf("Materialize: %v", err)
	}
	out, rrep, err := Remove(removeRequest([]string{"cfg"}, inserted, rep))
	if err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if len(out) != 1 || !sameSurfaces(out[0], src) {
		t.Fatalf("surfaces after remove = %+v, want the original list %+v", out, src)
	}
	if rrep.FrameShiftMM != 0 {
		t.Errorf("frame shift = %v, want 0 for an interior stop", rrep.FrameShiftMM)
	}
	cr := rrep.Configs[0]
	if cr.RemovedSurface != 5 || math.Abs(cr.RemovedDiameter-10/math.Abs(rep.Configs[0].Magnification)) > 1e-6 {
		t.Errorf("report = %+v, want surface 5 with the stop's clear diameter", cr)
	}
	if math.Abs(cr.MergedThickness-5) > 1e-9 {
		t.Errorf("merged thickness = %v, want the original 5 mm gap", cr.MergedThickness)
	}
	if math.Abs(cr.EntrancePupilZ-6) > 1e-4 || math.Abs(cr.EntrancePupilDiameter-10) > 1e-6 {
		t.Errorf("declared pupil = (%v, %v), want (6, 10)", cr.EntrancePupilZ, cr.EntrancePupilDiameter)
	}
}

// TestRemoveFrontStopUndoesTheFrame: when the stop is the first surface the
// removal reports the shift to undo and declares the plane in the restored frame.
func TestRemoveFrontStopUndoesTheFrame(t *testing.T) {
	src := doublet(5)
	inserted, rep, err := Materialize(request([][]types.Surface{src}, []string{"cfg"}, 0, -20, 10, Rear))
	if err != nil {
		t.Fatalf("Materialize: %v", err)
	}
	out, rrep, err := Remove(removeRequest([]string{"cfg"}, inserted, rep))
	if err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if !sameSurfaces(out[0], src) {
		t.Fatalf("surfaces after remove = %+v, want the original list", out[0])
	}
	if math.Abs(rrep.FrameShiftMM-20) > 1e-12 {
		t.Errorf("frame shift to undo = %v, want 20", rrep.FrameShiftMM)
	}
	if cr := rrep.Configs[0]; math.Abs(cr.EntrancePupilZ-(-20)) > 1e-9 || cr.MergedThickness != 0 {
		t.Errorf("report = %+v, want the plane at -20 in the restored frame", cr)
	}
}

// TestRemoveMultiConfig: every config loses its own stop plane and gets its own
// declared pupil.
func TestRemoveMultiConfig(t *testing.T) {
	a := doublet(5)
	b := doublet(8)
	ids := []string{"a", "b"}
	inserted, rep, err := Materialize(request([][]types.Surface{a, b}, ids, 0, 6, 10, Rear))
	if err != nil {
		t.Fatalf("Materialize: %v", err)
	}
	out, rrep, err := Remove(removeRequest(ids, inserted, rep))
	if err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if !sameSurfaces(out[0], a) || !sameSurfaces(out[1], b) {
		t.Fatalf("surfaces after remove = %+v / %+v, want the originals", out[0], out[1])
	}
	if len(rrep.Configs) != 2 {
		t.Fatalf("report configs = %d, want 2", len(rrep.Configs))
	}
	for i, cr := range rrep.Configs {
		if math.Abs(cr.EntrancePupilZ-rep.Configs[i].EntrancePupilZ) > 1e-6 ||
			math.Abs(cr.EntrancePupilDiameter-rep.Configs[i].EntrancePupilDiameter) > 1e-6 {
			t.Errorf("config %s declared pupil = (%v, %v), want the delivered (%v, %v)",
				cr.ConfigID, cr.EntrancePupilZ, cr.EntrancePupilDiameter,
				rep.Configs[i].EntrancePupilZ, rep.Configs[i].EntrancePupilDiameter)
		}
	}
}

// TestRemoveRejectsNonPlaneStop: a powered surface that carries the aperture is
// not a materialized stop; deleting it would change the optics.
func TestRemoveRejectsNonPlaneStop(t *testing.T) {
	src := doublet(5)
	src[1].Diameter = 8 // the air-gap surface becomes a curved "stop"
	req := RemoveRequest{
		ConfigIDs:   []string{"cfg"},
		Surfaces:    [][]types.Surface{src},
		Reference:   0,
		StopSurface: 2,
		EPZ:         []float64{6},
		EPD:         []float64{10},
		Wavelength:  testWavelength,
		Glass:       glass.NewCatalog(),
	}
	if _, _, err := Remove(req); err == nil {
		t.Fatal("removing a curved stop must fail")
	}
}

// TestRemoveRejectsStopAfterGlass: a physical stop lives in an air gap, so a
// plane surface inside glass is not removable as a pupil plane.
func TestRemoveRejectsStopAfterGlass(t *testing.T) {
	src := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 1.0 / 50.0, Thickness: 5, Material: types.Material{ND: 1.5, VD: 50}, Diameter: 30},
		{ID: 2, Type: types.Sphere, Thickness: 2, Material: types.Material{ND: 1.5, VD: 50}, Diameter: 8},
		{ID: 3, Type: types.Sphere, Curvature: -1.0 / 50.0, Thickness: 100, Material: types.Material{}, Diameter: 30},
	}
	req := RemoveRequest{
		ConfigIDs:   []string{"cfg"},
		Surfaces:    [][]types.Surface{src},
		Reference:   0,
		StopSurface: 2,
		EPZ:         []float64{6},
		EPD:         []float64{10},
		Wavelength:  testWavelength,
		Glass:       glass.NewCatalog(),
	}
	if _, _, err := Remove(req); err == nil {
		t.Fatal("removing a stop inside glass must fail")
	}
}

// TestRemoveRejectsMissingSurface: the declared stop must exist in every config.
func TestRemoveRejectsMissingSurface(t *testing.T) {
	src := doublet(5)
	req := RemoveRequest{
		ConfigIDs:   []string{"cfg"},
		Surfaces:    [][]types.Surface{src},
		Reference:   0,
		StopSurface: 99,
		EPZ:         []float64{6},
		EPD:         []float64{10},
		Wavelength:  testWavelength,
		Glass:       glass.NewCatalog(),
	}
	if _, _, err := Remove(req); err == nil {
		t.Fatal("removing a missing surface must fail")
	}
}

// TestRemoveDeterministic: two runs on the same request agree.
func TestRemoveDeterministic(t *testing.T) {
	src := doublet(5)
	inserted, rep, err := Materialize(request([][]types.Surface{src}, []string{"cfg"}, 0, 6, 10, Rear))
	if err != nil {
		t.Fatalf("Materialize: %v", err)
	}
	req := removeRequest([]string{"cfg"}, inserted, rep)
	a, ra, err := Remove(req)
	if err != nil {
		t.Fatalf("Remove (1): %v", err)
	}
	b, rb, err := Remove(req)
	if err != nil {
		t.Fatalf("Remove (2): %v", err)
	}
	if !sameSurfaces(a[0], b[0]) {
		t.Fatalf("two runs differ: %+v vs %+v", a[0], b[0])
	}
	if ra.Configs[0] != rb.Configs[0] {
		t.Errorf("reports differ: %+v vs %+v", ra.Configs[0], rb.Configs[0])
	}
}
