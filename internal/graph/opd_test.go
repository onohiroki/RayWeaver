package graph

import (
	"math"
	"strings"
	"testing"
)

func opdTestField(index int, angle, height float64, hasHeight bool, wl float64) WavefrontField {
	const n = 5
	const dx = 0.4 // mm; grid spans -1..1 mm
	vals := make([]float64, n*n)
	for j := 0; j < n; j++ {
		for i := 0; i < n; i++ {
			// OPD in mm: waves * wavelength, linear in the pupil coordinates.
			waves := 0.1*(float64(i)-2) + 0.05*(float64(j)-2)
			vals[j*n+i] = waves * wl
		}
	}
	return WavefrontField{
		Index: index, Angle: angle, WavelengthMM: wl,
		ImageHeightMM: height, HasImageHeight: hasHeight,
		Polarization: "RCP", RMSMM: 0.1 * wl, PVMM: 0.4 * wl, Strehl: 0.9,
		Grid: WavefrontGrid{NX: n, NY: n, X0: -1, Y0: -1, DX: dx, DY: dx, OPD: vals},
	}
}

func TestOPDLineGraph(t *testing.T) {
	fields := []WavefrontField{
		opdTestField(0, 0, 0, true, 0.00058756),
		opdTestField(2, 24, 10, true, 0.00058756),
	}
	g, err := OPD(fields, Options{WavelengthMM: 0.00058756})
	if err != nil {
		t.Fatalf("OPD: %v", err)
	}
	if g.Kind != KindOPD || g.Columns != 2 || len(g.Panels) != 4 {
		t.Fatalf("graph = %+v", g)
	}
	if !strings.HasPrefix(g.Panels[0].Title, "Field 3: 24.0 deg") || !strings.Contains(g.Panels[0].Title, "meridional") {
		t.Errorf("panel 0 = %q, want Field 3 meridional first", g.Panels[0].Title)
	}
	for i := 1; i < len(g.Panels); i++ {
		if g.Panels[i].YAxis.Min != g.Panels[0].YAxis.Min || g.Panels[i].YAxis.Max != g.Panels[0].YAxis.Max {
			t.Errorf("OPD panel %d Y axis = %v..%v, want shared with panel 0", i, g.Panels[i].YAxis.Min, g.Panels[i].YAxis.Max)
		}
	}
	if !strings.Contains(g.Panels[1].Title, "sagittal") {
		t.Errorf("panel 1 = %q, want sagittal", g.Panels[1].Title)
	}
	mer := g.Panels[0]
	if mer.XAxis.Min != -1 || mer.XAxis.Max != 1 || len(mer.Series) != 1 {
		t.Fatalf("meridional panel = %+v", mer)
	}
	// The centre column/row is exact for an odd grid: meridional is the Y
	// column (pupil x normalized) and its OPD is 0.05*dy index in waves.
	pts := mer.Series[0].Points
	if len(pts) != 5 {
		t.Fatalf("meridional points = %d, want 5", len(pts))
	}
	if math.Abs(pts[0].X+1) > 1e-9 || math.Abs(pts[4].X-1) > 1e-9 {
		t.Errorf("normalized pupil = %v..%v, want -1..1", pts[0].X, pts[4].X)
	}
	for i, p := range pts {
		want := 0.05 * float64(i-2)
		if math.Abs(p.Y-want) > 1e-9 {
			t.Errorf("meridional point %d = %v waves, want %v", i, p.Y, want)
		}
	}
	if !strings.Contains(mer.Note, "Strehl 0.900") || !strings.Contains(mer.Note, "RMS 0.1 λ") {
		t.Errorf("note = %q", mer.Note)
	}
	sag := g.Panels[1]
	for i, p := range sag.Series[0].Points {
		want := 0.1 * float64(i-2)
		if math.Abs(p.Y-want) > 1e-9 {
			t.Errorf("sagittal point %d = %v waves, want %v", i, p.Y, want)
		}
	}
}

func TestOPDMapGraph(t *testing.T) {
	wl := 0.00058756
	f0 := opdTestField(0, 0, 0, true, wl)
	f2 := opdTestField(2, 24, 10, true, wl)
	// Mask one corner cell as outside the pupil and inject an extreme value.
	f2.Grid.OPD[0] = math.NaN()
	f2.Grid.OPD[24] = 1.0 * wl
	g, err := OPDMap([]WavefrontField{f0, f2}, Options{WavelengthMM: wl})
	if err != nil {
		t.Fatalf("OPDMap: %v", err)
	}
	if g.Kind != KindOPDMap || g.Columns != 1 || g.Colorbar == nil {
		t.Fatalf("graph = %+v", g)
	}
	if g.Colorbar.Palette != HeatmapDiverging || g.Colorbar.Min != -1 || g.Colorbar.Max != 1 {
		t.Errorf("colorbar = %+v", g.Colorbar)
	}
	if len(g.Panels) != 2 || !strings.HasPrefix(g.Panels[0].Title, "Field 3: 24.0 deg") {
		t.Fatalf("panel order = %+v", g.Panels)
	}
	p := g.Panels[0]
	if p.Heatmap == nil || p.Heatmap.Palette != HeatmapDiverging || !p.Square {
		t.Fatalf("panel heatmap = %+v", p.Heatmap)
	}
	if !math.IsNaN(p.Heatmap.Values[0]) {
		t.Errorf("masked cell was not preserved as NaN: %v", p.Heatmap.Values[0])
	}
	maxAbs := 0.0
	for _, v := range p.Heatmap.Values {
		if !math.IsNaN(v) && math.Abs(v) > maxAbs {
			maxAbs = math.Abs(v)
		}
	}
	if math.Abs(maxAbs-1) > 1e-9 {
		t.Errorf("normalized max = %v, want 1", maxAbs)
	}
	// Equal x/y axes (larger half extent for both), unit mm; shared across panels.
	if p.XAxis.Unit != "mm" || p.XAxis.Min != -p.XAxis.Max || p.XAxis.Min != p.YAxis.Min {
		t.Errorf("axes = x[%v,%v] y[%v,%v] unit %q", p.XAxis.Min, p.XAxis.Max, p.YAxis.Min, p.YAxis.Max, p.XAxis.Unit)
	}
	if g.Panels[1].XAxis.Max != p.XAxis.Max || g.Panels[1].YAxis.Max != p.YAxis.Max {
		t.Errorf("OPD map axes differ: %v vs %v", p.XAxis, g.Panels[1].XAxis)
	}
	if !strings.Contains(p.Note, "Strehl 0.900") || !strings.Contains(p.Note, "RMS 0.1 λ") {
		t.Errorf("note = %q", p.Note)
	}
}

func TestOPDMapFallsBackToAngleOrder(t *testing.T) {
	fields := []WavefrontField{
		opdTestField(0, 0, 0, false, 0.00058756),
		opdTestField(2, 24, 0, false, 0.00058756),
	}
	g, err := OPDMap(fields, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(g.Panels[0].Title, "Field 3: 24.0 deg") || !strings.HasPrefix(g.Panels[1].Title, "Field 1: 0 deg") {
		t.Errorf("fallback order = %q, %q", g.Panels[0].Title, g.Panels[1].Title)
	}
}
