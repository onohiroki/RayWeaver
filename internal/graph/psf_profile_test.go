package graph

import (
	"math"
	"strings"
	"testing"
)

func TestPSFProfiles(t *testing.T) {
	grid := func(peak float64) PSFGrid {
		// 3 columns, 3 rows; row 1 is the peak row and increases to the right.
		return PSFGrid{
			NX: 3, NY: 3,
			X0: -0.003, Y0: -0.003, DX: 0.001, DY: 0.001,
			Intensity: []float64{
				0, 0, 0,
				peak * 0.25, peak * 0.5, peak,
				0, 0, 0,
			},
		}
	}
	fields := []PSFField{
		{Index: 0, Angle: 0, WavelengthMM: 0.00058756, Polarization: "RCP", Grid: grid(2)},
		{Index: 2, Angle: 24, WavelengthMM: 0.00048613, Polarization: "LCP", Grid: grid(1)},
	}
	g, err := PSFProfiles(fields, Options{WavelengthMM: 0.00058756})
	if err != nil {
		t.Fatalf("PSFProfiles: %v", err)
	}
	if g.Kind != KindPSF || !g.Wide || g.Meta["psf-view"] != "profile" {
		t.Fatalf("graph = %+v", g)
	}
	if len(g.Panels) != 1 || len(g.Panels[0].Series) != 2 {
		t.Fatalf("panels/series = %d/%d, want 1/2", len(g.Panels), len(g.Panels[0].Series))
	}
	if g.Legend[0].Label != "Field 1: 0 deg, 587.6 nm" {
		t.Errorf("legend 0 = %q", g.Legend[0].Label)
	}
	if !strings.Contains(g.Legend[1].Label, "Field 3: 24.0 deg") || !strings.Contains(g.Legend[1].Label, "486.1 nm") || !strings.Contains(g.Legend[1].Label, "LCP") {
		t.Errorf("legend 1 = %q, want field, wavelength and LCP", g.Legend[1].Label)
	}
	pts := g.Panels[0].Series[0].Points
	if len(pts) != 3 {
		t.Fatalf("profile points = %d, want 3", len(pts))
	}
	// Grid cell centres relative to the grid centre: -1, 0, +1 µm.
	for i, wantX := range []float64{-1, 0, 1} {
		if math.Abs(pts[i].X-wantX) > 1e-9 {
			t.Errorf("point %d x = %v, want %v um", i, pts[i].X, wantX)
		}
	}
	if math.Abs(pts[2].Y-2) > 1e-9 || math.Abs(g.Panels[0].Series[1].Points[2].Y-1) > 1e-9 {
		t.Errorf("peak values = %v / %v, want 2 / 1 (raw grid intensity)", pts[2].Y, g.Panels[0].Series[1].Points[2].Y)
	}
	if g.Panels[0].XAxis.Unit != "um" || g.Panels[0].YAxis.Min != 0 {
		t.Errorf("axes = x%+v y%+v", g.Panels[0].XAxis, g.Panels[0].YAxis)
	}
}
