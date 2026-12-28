package graph

import (
	"math"
	"strings"
	"testing"

	"github.com/onohiroki/rayweaver/internal/types"
)

func floatPtr(v float64) *float64 { return &v }

func fanPoint(px, py, ex, ey, dx, dy float64) types.FanPoint {
	return types.FanPoint{
		PupilX: px, PupilY: py, EX: ex, EY: ey,
		Path: []types.SurfaceResult{{
			SurfaceID: 2,
			Direction: types.Vec3{X: dx, Y: dy, Z: 1},
		}},
	}
}

func fanChief(angle float64) types.ChiefRayResult {
	return fanChiefAt(angle, 0)
}

func fanChiefAt(angle, imageHeight float64) types.ChiefRayResult {
	return types.ChiefRayResult{
		FieldAngle:  angle,
		ImageHeight: types.Vec3{Y: imageHeight},
		RayFan: &types.RayFan{
			Meridional: []types.FanPoint{
				fanPoint(0, -1, 0, -0.001, 0, -0.01),
				fanPoint(0, 0, 0, 0, 0, 0),
				fanPoint(0, 1, 0, 0.002, 0, 0.01),
			},
			Sagittal: []types.FanPoint{
				fanPoint(-1, 0, -0.002, 0, -0.01, 0),
				fanPoint(0, 0, 0, 0, 0, 0),
				fanPoint(1, 0, 0.002, 0, 0.01, 0),
			},
		},
	}
}

func spotChief(angle float64) types.ChiefRayResult {
	return types.ChiefRayResult{
		FieldAngle: angle,
		GridPoints: []types.GridPoint{
			{PupilX: -1, PupilY: 0, ImageX: floatPtr(0.0010), ImageY: floatPtr(0.0020), Intensity: 1},
			{PupilX: 0, PupilY: 0, ImageX: floatPtr(0.0011), ImageY: floatPtr(0.0019), Intensity: 1},
			{PupilX: 1, PupilY: 0, ImageX: floatPtr(0.0009), ImageY: floatPtr(0.0021), Intensity: 1},
			{PupilX: 0, PupilY: 1, ImageX: nil, ImageY: nil},
		},
		SpotStats: &types.SpotStats{Centroid: types.Vec3{X: 0.001, Y: 0.002}, RMS_R: 0.001},
	}
}

func TestParseKind(t *testing.T) {
	cases := map[string]Kind{
		"spot":                  KindSpot,
		"transverse":            KindTransverse,
		"longitudinal":          KindLongitudinal,
		"mtf":                   KindMTF,
		"psf":                   KindPSF,
		"opd":                   KindOPD,
		"opd-map":               KindOPDMap,
		"element-powers":        KindElementPowers,
		"distortion":            KindDistortion,
		"field-curvature":       KindFieldCurvature,
		"color":                 KindColor,
		"relative-illumination": KindRelativeIllumination,
		"encircled-energy":      KindEncircledEnergy,
		"seidel":                KindSeidel,
		"sheet":                 KindSheet,
	}
	for in, want := range cases {
		got, err := ParseKind(in)
		if err != nil {
			t.Errorf("ParseKind(%q): %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("ParseKind(%q) = %q, want %q", in, got, want)
		}
	}
	for _, old := range []string{"spot-diagram", "ray-fan", "fan", "long", "mtf-curve", "psf-map", "opd-line", "wavefront-map", "powers", "a4", "all", "overview", "lens"} {
		if _, err := ParseKind(old); err == nil {
			t.Errorf("ParseKind accepted retired alias %q", old)
		}
	}
}

func TestSelectFields(t *testing.T) {
	rays := []types.ChiefRayResult{{FieldAngle: 0}, {FieldAngle: 10}, {FieldAngle: 20}}
	all, err := SelectFields(rays, nil)
	if err != nil || len(all) != 3 || all[2].Index != 2 || all[2].Chief.FieldAngle != 20 {
		t.Fatalf("SelectFields(all) = %+v, %v", all, err)
	}
	subset, err := SelectFields(rays, []int{2, 0, 2})
	if err != nil {
		t.Fatalf("SelectFields(subset): %v", err)
	}
	if len(subset) != 2 || subset[0].Index != 2 || subset[1].Index != 0 {
		t.Errorf("subset = %+v, want [2 0] with duplicates dropped", subset)
	}
	if _, err := SelectFields(rays, []int{3}); err == nil || !strings.Contains(err.Error(), "out of range") {
		t.Errorf("out-of-range error = %v", err)
	}
	if _, err := SelectFields(rays, []int{-1}); err == nil {
		t.Error("negative index was accepted")
	}
}

func TestSpotGraph(t *testing.T) {
	fields := []Field{{Index: 0, Chief: spotChief(0)}, {Index: 2, Chief: spotChief(16)}}
	g, err := Spot(fields, Options{WavelengthMM: 0.00058756, FNumber: 5.6})
	if err != nil {
		t.Fatalf("Spot: %v", err)
	}
	if g.Kind != KindSpot || g.Width != DefaultWidth {
		t.Fatalf("graph = %+v", g)
	}
	if len(g.Panels) != 2 {
		t.Fatalf("panels = %d, want 2", len(g.Panels))
	}
	p := g.Panels[0]
	if !p.Square {
		t.Error("spot panel is not square")
	}
	if p.Note != "RMS 1 um" {
		t.Errorf("note = %q, want RMS 1 um", p.Note)
	}
	if p.XAxis.Max <= 0 || p.XAxis.Min >= 0 || p.YAxis.Max != p.XAxis.Max {
		t.Errorf("spot axes = x[%v,%v] y[%v,%v]", p.XAxis.Min, p.XAxis.Max, p.YAxis.Min, p.YAxis.Max)
	}
	if len(p.Points) != 1 || len(p.Points[0].Points) != 3 {
		t.Errorf("spot points = %+v, want 3 traced of 4", p.Points)
	}
	for _, pt := range p.Points[0].Points {
		if math.Abs(pt.X) > 1.1 || math.Abs(pt.Y) > 1.1 {
			t.Errorf("spot point %+v is not centred within ~0.1 um", pt)
		}
	}
	if len(p.References) != 1 {
		t.Errorf("Airy reference = %d, want 1", len(p.References))
	}
	if p.Background != BackgroundRings || len(p.Rings) != 4 {
		t.Errorf("spot background = %v rings=%v, want 4 concentric circles", p.Background, p.Rings)
	}
	if len(p.Crosshairs) != 2 {
		t.Errorf("crosshairs = %+v, want centroid + paraxial", p.Crosshairs)
	}
	if p.ScaleBar == nil || p.ScaleBar.Length <= 0 || p.ScaleBar.Label == "" {
		t.Errorf("scale bar = %+v", p.ScaleBar)
	}
	if len(g.Legend) != 4 {
		t.Errorf("legend = %+v, want wavelength + centroid + paraxial + Airy", g.Legend)
	}
}

func TestSpotStopChiefCrosshair(t *testing.T) {
	r := spotResult()
	stopChief := types.Vec3{Y: 9.002} // centroid is 9.003 mm -> -1 um
	r.Fields[0].StopChiefImage = &stopChief
	g, err := SpotFromResult(r, Options{})
	if err != nil {
		t.Fatalf("SpotFromResult: %v", err)
	}
	p := g.Panels[0]
	if len(p.Crosshairs) != 3 {
		t.Fatalf("crosshairs = %+v, want paraxial + stop chief + centroid", p.Crosshairs)
	}
	sc := p.Crosshairs[1]
	if sc.Color != ColorStopChief || len(sc.Dash) != 0 || sc.Width >= p.Crosshairs[2].Width {
		t.Errorf("stop-chief crosshair = %+v, want thin solid %+v", sc, ColorStopChief)
	}
	if math.Abs(sc.Center.Y-(-1)) > 1e-6 {
		t.Errorf("stop-chief crosshair y = %v um, want -1", sc.Center.Y)
	}
	foundLegend := false
	for _, it := range g.Legend {
		if it.Label == "stop-centre chief" && it.Color == ColorStopChief {
			foundLegend = true
		}
	}
	if !foundLegend {
		t.Errorf("legend = %+v, want stop-centre chief entry", g.Legend)
	}
}

func TestSpotSharedScale(t *testing.T) {
	r := spotResult()
	f0 := r.Fields[0]
	big := f0
	big.FieldIndex = 1
	big.FieldAngle = 20
	big.ImageHeight = types.Vec3{Y: 10}
	big.Wavelengths = []types.SpotWavelengthResult{{
		Value: 0.00058756, Label: "d", Weight: 1,
		SpotStats: types.SpotStats{Centroid: types.Vec3{Y: 10}, RMS_R: 0.01},
		Points:    []types.SpotPoint{{X: 0, Y: 10.01}},
	}}
	r.Fields = []types.SpotFieldResult{f0, big}
	g, err := SpotFromResult(r, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Panels) != 2 {
		t.Fatalf("panels = %d, want 2", len(g.Panels))
	}
	if g.Panels[0].XAxis.Max != g.Panels[1].XAxis.Max || g.Panels[0].YAxis.Max != g.Panels[1].YAxis.Max {
		t.Errorf("spot axes differ: %v vs %v", g.Panels[0].XAxis, g.Panels[1].XAxis)
	}
	if g.Panels[0].ScaleBar.Length != g.Panels[1].ScaleBar.Length {
		t.Errorf("scale bars differ: %v vs %v", g.Panels[0].ScaleBar, g.Panels[1].ScaleBar)
	}
}

func TestSpotOrdersByImageHeight(t *testing.T) {
	fields := []Field{
		{Index: 0, Chief: fanChiefAt(0, 0)},
		{Index: 1, Chief: fanChiefAt(10, 5)},
		{Index: 2, Chief: fanChiefAt(20, 12)},
	}
	for i := range fields {
		fields[i].Chief.GridPoints = spotChief(0).GridPoints
		fields[i].Chief.SpotStats = spotChief(0).SpotStats
	}
	g, err := Spot(fields, Options{})
	if err != nil {
		t.Fatalf("Spot: %v", err)
	}
	want := []string{"Field 3", "Field 2", "Field 1"}
	if len(g.Panels) != len(want) {
		t.Fatalf("panels = %d, want %d", len(g.Panels), len(want))
	}
	for i, prefix := range want {
		if !strings.HasPrefix(g.Panels[i].Title, prefix) {
			t.Errorf("panel %d title = %q, want prefix %q", i, g.Panels[i].Title, prefix)
		}
	}
}

func TestSpotFromResultOrdersByImageHeightAndFallsBack(t *testing.T) {
	r := spotResult()
	r.Fields = []types.SpotFieldResult{
		{FieldIndex: 0, FieldAngle: 24, ImageHeight: types.Vec3{Y: 4}, Wavelengths: r.Fields[0].Wavelengths},
		{FieldIndex: 1, FieldAngle: 16, ImageHeight: types.Vec3{Y: 9}, Wavelengths: r.Fields[0].Wavelengths},
		{FieldIndex: 2, FieldAngle: 0, ImageHeight: types.Vec3{Y: 0}, Wavelengths: r.Fields[0].Wavelengths},
	}
	g, err := SpotFromResult(r, Options{})
	if err != nil {
		t.Fatalf("SpotFromResult: %v", err)
	}
	for i, prefix := range []string{"Field 2", "Field 1", "Field 3"} {
		if !strings.HasPrefix(g.Panels[i].Title, prefix) {
			t.Errorf("panel %d title = %q, want prefix %q", i, g.Panels[i].Title, prefix)
		}
	}

	// Older results without image_height fall back to the paraxial image point.
	old := spotResult()
	old.Fields = []types.SpotFieldResult{
		{FieldIndex: 0, FieldAngle: 5, ParaxialImage: types.Vec3{Y: 2}, Wavelengths: old.Fields[0].Wavelengths},
		{FieldIndex: 1, FieldAngle: 20, ParaxialImage: types.Vec3{Y: 8}, Wavelengths: old.Fields[0].Wavelengths},
	}
	g, err = SpotFromResult(old, Options{})
	if err != nil {
		t.Fatalf("SpotFromResult(old): %v", err)
	}
	if !strings.HasPrefix(g.Panels[0].Title, "Field 2") || !strings.HasPrefix(g.Panels[1].Title, "Field 1") {
		t.Errorf("fallback order = %q, %q; want Field 2, Field 1", g.Panels[0].Title, g.Panels[1].Title)
	}
}

func TestSpotRequiresGrid(t *testing.T) {
	_, err := Spot([]Field{{Index: 0, Chief: fanChief(0)}}, Options{})
	if err == nil || !strings.Contains(err.Error(), "grid_points") {
		t.Fatalf("Spot without grid: %v", err)
	}
}

func TestTransverseGraph(t *testing.T) {
	g, err := Transverse([]Field{{Index: 0, Chief: fanChief(0)}}, Options{WavelengthMM: 0.00058756})
	if err != nil {
		t.Fatalf("Transverse: %v", err)
	}
	if len(g.Panels) != 2 {
		t.Fatalf("panels = %d, want meridional + sagittal panels", len(g.Panels))
	}
	if g.Columns != 2 {
		t.Errorf("columns = %d, want 2", g.Columns)
	}
	for i, want := range []struct {
		label string
		note  string
		maxY  float64
	}{{"meridional", "max 2 um", 2}, {"sagittal", "max 2 um", 2}} {
		p := g.Panels[i]
		if p.XAxis.Min != -1 || p.XAxis.Max != 1 {
			t.Errorf("panel %d pupil axis = [%v,%v], want [-1,1]", i, p.XAxis.Min, p.XAxis.Max)
		}
		if len(p.Series) != 1 || p.Series[0].Label != want.label {
			t.Fatalf("panel %d series = %+v, want %s only", i, p.Series, want.label)
		}
		if p.Series[0].Color != ColorMeridional {
			t.Errorf("panel %d colour = %+v, want the shared single-curve colour", i, p.Series[0].Color)
		}
		for _, pt := range p.Series[0].Points {
			if pt.X < -1-1e-9 || pt.X > 1+1e-9 {
				t.Errorf("%s normalized pupil = %v", p.Series[0].Label, pt.X)
			}
			if math.Abs(pt.Y) > want.maxY+1e-9 {
				t.Errorf("%s v = %v um, want within %v um", p.Series[0].Label, pt.Y, want.maxY)
			}
		}
		if p.Note != want.note {
			t.Errorf("panel %d note = %q, want %q", i, p.Note, want.note)
		}
	}
}

func multiWavelengthChief(chief types.ChiefRayResult, values []float64) types.ChiefRayResult {
	if chief.RayFan == nil {
		return chief
	}
	base := *chief.RayFan
	series := make([]types.RayFanWavelength, len(values))
	for i, v := range values {
		series[i] = types.RayFanWavelength{
			Value:      v,
			Meridional: base.Meridional,
			Sagittal:   base.Sagittal,
			Rotated:    base.Rotated,
		}
	}
	chief.RayFan = &types.RayFan{
		Meridional:  base.Meridional,
		Sagittal:    base.Sagittal,
		Rotated:     base.Rotated,
		Wavelengths: series,
	}
	return chief
}

func TestTransverseMultiWavelengthColours(t *testing.T) {
	values := []float64{0.00065627, 0.00048613, 0.00058756}
	chief := multiWavelengthChief(fanChief(0), values)
	g, err := Transverse([]Field{{Index: 0, Chief: chief}}, Options{WavelengthMM: 0.00058756})
	if err != nil {
		t.Fatalf("Transverse multi: %v", err)
	}
	if len(g.Legend) != 3 {
		t.Fatalf("legend = %+v, want three wavelength entries", g.Legend)
	}
	for i, want := range []string{"486.1 nm", "587.6 nm", "656.3 nm"} {
		if g.Legend[i].Label != want {
			t.Errorf("legend %d = %q, want %q", i, g.Legend[i].Label, want)
		}
		if g.Legend[i].Color != spotPalette[i] {
			t.Errorf("legend %d colour = %+v, want %+v", i, g.Legend[i].Color, spotPalette[i])
		}
	}
	for _, panel := range g.Panels {
		if len(panel.Series) != 3 {
			t.Fatalf("panel %q series = %d, want 3 wavelengths", panel.Title, len(panel.Series))
		}
		for i := range panel.Series {
			if panel.Series[i].Color != spotPalette[i] {
				t.Errorf("panel %q series %d colour = %+v, want %+v", panel.Title, i, panel.Series[i].Color, spotPalette[i])
			}
		}
	}
}

func TestTransverseSharedScale(t *testing.T) {
	big := fanChief(16)
	for i := range big.RayFan.Meridional {
		big.RayFan.Meridional[i].EY *= 10
	}
	fields := []Field{
		{Index: 0, Chief: fanChief(0)},
		{Index: 1, Chief: big},
	}
	g, err := Transverse(fields, Options{})
	if err != nil {
		t.Fatal(err)
	}
	first := g.Panels[0].YAxis
	for i, p := range g.Panels {
		if p.YAxis.Min != first.Min || p.YAxis.Max != first.Max {
			t.Errorf("panel %d Y axis = %v..%v, want shared %v..%v", i, p.YAxis.Min, p.YAxis.Max, first.Min, first.Max)
		}
	}
}

func TestTransverseOrdersLargestFieldFirst(t *testing.T) {
	fields := []Field{
		{Index: 0, Chief: fanChief(0)},
		{Index: 1, Chief: fanChief(16)},
		{Index: 2, Chief: fanChief(24)},
	}
	g, err := Transverse(fields, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Panels) != 6 {
		t.Fatalf("panels = %d, want 3 fields x 2 orientations", len(g.Panels))
	}
	want := []string{"Field 3", "Field 3", "Field 2", "Field 2", "Field 1", "Field 1"}
	for i, prefix := range want {
		if !strings.HasPrefix(g.Panels[i].Title, prefix) {
			t.Errorf("panel %d title = %q, want prefix %q", i, g.Panels[i].Title, prefix)
		}
	}
}

func TestTransverseAberrationYLimitOverride(t *testing.T) {
	fields := []Field{{Index: 0, Chief: fanChief(16)}}
	g, err := Transverse(fields, Options{AberrationYLimitUM: 500})
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range g.Panels {
		if p.YAxis.Max != 500 || p.YAxis.Min != -500 {
			t.Errorf("panel %d Y axis = %v..%v, want -500..500", i, p.YAxis.Min, p.YAxis.Max)
		}
	}
}

func TestSpotAberrationYLimitOverride(t *testing.T) {
	result := &types.SpotResult{
		ReferenceWavelength: 0.0005876,
		Fields: []types.SpotFieldResult{{
			FieldIndex: 0, FieldAngle: 10,
			Wavelengths: []types.SpotWavelengthResult{{
				Value:  0.0005876,
				Points: []types.SpotPoint{{X: 0.001, Y: 0.002}},
			}},
		}},
	}
	g, err := SpotFromResult(result, Options{AberrationYLimitUM: 200})
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range g.Panels {
		if p.XAxis.Max != 200 || p.XAxis.Min != -200 || p.YAxis.Max != 200 || p.YAxis.Min != -200 {
			t.Errorf("panel %d axis = x:%v..%v y:%v..%v, want +/-200", i, p.XAxis.Min, p.XAxis.Max, p.YAxis.Min, p.YAxis.Max)
		}
	}
}

func TestLongitudinalGraph(t *testing.T) {
	fields := []Field{
		{Index: 0, Chief: fanChiefAt(0, 0)},
		{Index: 1, Chief: fanChiefAt(16, 7)},
		{Index: 2, Chief: fanChiefAt(24, 10)},
	}
	g, err := Longitudinal(fields, nil, Options{})
	if err != nil {
		t.Fatalf("Longitudinal: %v", err)
	}
	if len(g.Panels) != 3 {
		t.Fatalf("panels = %d, want spherical + field + distortion", len(g.Panels))
	}
	sph := g.Panels[0]
	if sph.Title != "Spherical aberration" || sph.YAxis.Max != 1 || sph.YAxis.Min != 0 {
		t.Errorf("spherical panel = %+v", sph)
	}
	if len(sph.Series) != 1 {
		t.Fatalf("spherical series = %d", len(sph.Series))
	}
	for _, pt := range sph.Series[0].Points {
		if math.Abs(pt.X) > 0.1 || pt.Y < 0 || pt.Y > 1 {
			t.Errorf("spherical point = %+v, want focus within 0.1 mm and pupil 0..1", pt)
		}
	}
	field := g.Panels[1]
	if field.Title != "Astigmatic field curves" || field.YAxis.Unit != "mm" || field.YAxis.Label != "image height" {
		t.Errorf("field panel = %+v", field)
	}
	if len(field.YAxis.Ticks) != 3 {
		t.Errorf("field y ticks = %v, want the three field heights", field.YAxis.Ticks)
	}
	if len(field.Series) != 2 {
		t.Fatalf("field series = %d, want tangential + sagittal", len(field.Series))
	}
	if sph.XAxis.Min != field.XAxis.Min || sph.XAxis.Max != field.XAxis.Max {
		t.Errorf("focus x axes differ: spherical %v..%v field %v..%v", sph.XAxis.Min, sph.XAxis.Max, field.XAxis.Min, field.XAxis.Max)
	}
	for _, s := range field.Series {
		for _, pt := range s.Points {
			if pt.Y < 0 || pt.Y > 10 {
				t.Errorf("%s image height = %v, want 0..10", s.Label, pt.Y)
			}
			if math.Abs(pt.X) > 0.2 {
				t.Errorf("%s focus = %v mm, want near the axial focus", s.Label, pt.X)
			}
		}
	}
	dist := g.Panels[2]
	if dist.Title != "Distortion" || dist.XAxis.Label != "% distortion" {
		t.Errorf("distortion panel = %+v", dist)
	}
	if len(dist.Series) != 1 || len(dist.Series[0].Points) < 2 {
		t.Errorf("distortion series = %+v, want one curve", dist.Series)
	} else {
		first := dist.Series[0].Points[0]
		if first.X != 0 || first.Y != 0 {
			t.Errorf("distortion origin = %+v, want (0,0)", first)
		}
	}
}

func TestLongitudinalMultiWavelengthColours(t *testing.T) {
	values := []float64{0.00048613, 0.00058756, 0.00065627}
	fields := []Field{
		{Index: 0, Chief: multiWavelengthChief(fanChiefAt(0, 0), values)},
		{Index: 1, Chief: multiWavelengthChief(fanChiefAt(16, 7), values)},
	}
	g, err := Longitudinal(fields, nil, Options{WavelengthMM: 0.00058756})
	if err != nil {
		t.Fatalf("Longitudinal multi: %v", err)
	}
	if len(g.Legend) != len(values)+2 {
		t.Fatalf("legend = %+v, want wavelengths + tangential/sagittal styles", g.Legend)
	}
	for i := range values {
		if g.Legend[i].Color != spotPalette[i] {
			t.Errorf("legend %d colour = %+v, want %+v", i, g.Legend[i].Color, spotPalette[i])
		}
	}
	sph := g.Panels[0]
	if len(sph.Series) != len(values) {
		t.Fatalf("spherical series = %d, want %d wavelengths", len(sph.Series), len(values))
	}
	field := g.Panels[1]
	if len(field.Series) != 2*len(values) {
		t.Fatalf("field series = %d, want tangential+sagittal for each wavelength", len(field.Series))
	}
	for i, srs := range field.Series {
		wantColor := spotPalette[i/2]
		if srs.Color != wantColor {
			t.Errorf("field series %d colour = %+v, want %+v", i, srs.Color, wantColor)
		}
		if i%2 == 0 && len(srs.Dash) != 0 {
			t.Errorf("tangential series %d has dash %v", i, srs.Dash)
		}
		if i%2 == 1 && len(srs.Dash) == 0 {
			t.Errorf("sagittal series %d has no dash", i)
		}
	}
	dist := g.Panels[2]
	if len(dist.Series) != len(values) {
		t.Fatalf("distortion series = %d, want %d wavelengths", len(dist.Series), len(values))
	}
}

func TestLongitudinalDistortionParaxialChiefScale(t *testing.T) {
	const angle = 10.0
	const h = 4.0
	fields := []Field{
		{Index: 0, Chief: fanChiefAt(0, 0)},
		{Index: 1, Chief: fanChiefAt(angle, h)},
	}
	g, err := Longitudinal(fields, nil, Options{ParaxialChiefHeight: 25.0})
	if err != nil {
		t.Fatalf("Longitudinal: %v", err)
	}
	dist := g.Panels[2]
	if len(dist.Series) == 0 {
		t.Fatal("distortion series missing")
	}
	ideal := 25.0 * math.Tan(angle*math.Pi/180)
	want := (h - ideal) / ideal * 100
	found := false
	for _, pt := range dist.Series[0].Points {
		if math.Abs(pt.Y-h) < 1e-9 {
			found = true
			if math.Abs(pt.X-want) > 1e-6 {
				t.Errorf("distortion at h=%v = %v%%, want %v%%", h, pt.X, want)
			}
		}
	}
	if !found {
		t.Errorf("no distortion point at image height %v in %+v", h, dist.Series[0].Points)
	}
	if !strings.Contains(dist.Note, "paraxial chief") {
		t.Errorf("distortion note = %q, want paraxial chief reference", dist.Note)
	}
}

func TestLongitudinalNeedsBothFans(t *testing.T) {
	f := fanChief(0)
	f.RayFan.Sagittal = nil
	fields := []Field{{Index: 0, Chief: f}, {Index: 1, Chief: fanChiefAt(10, 4)}}
	if _, err := Longitudinal(fields, nil, Options{}); err == nil {
		t.Fatal("Longitudinal without a sagittal fan was accepted")
	}
}

func TestFanRequiresRayFan(t *testing.T) {
	if _, err := Transverse([]Field{{Index: 0, Chief: spotChief(0)}}, Options{}); err == nil {
		t.Fatal("Transverse without a ray fan was accepted")
	}
	if _, err := Longitudinal([]Field{{Index: 0, Chief: spotChief(0)}}, nil, Options{}); err == nil {
		t.Fatal("Longitudinal without a ray fan was accepted")
	}
}

func TestMTFGraph(t *testing.T) {
	mk := func(sag, tan float64) *types.PSFMTFSummary {
		return &types.PSFMTFSummary{
			Sagittal: types.PSFMTFAxis{Curve: []types.PSFMTFPoint{
				{Frequency: 0, MTF: 1}, {Frequency: 50, MTF: sag}, {Frequency: 100, MTF: 0.1},
			}},
			Tangential: types.PSFMTFAxis{Curve: []types.PSFMTFPoint{
				{Frequency: 0, MTF: 1}, {Frequency: 50, MTF: tan}, {Frequency: 100, MTF: 0.05},
			}},
		}
	}
	fields := []MTFField{
		{Index: 0, Angle: 0, WavelengthMM: 0.00058756, Summary: *mk(0.8, 0.7)},
		{Index: 1, Angle: 16, WavelengthMM: 0.00058756, Summary: *mk(0.6, 0.5)},
	}
	g, err := MTF(fields, Options{}, MTFOptions{})
	if err != nil {
		t.Fatalf("MTF: %v", err)
	}
	if len(g.Panels) != 1 {
		t.Fatalf("panels = %d, want one overlaid MTF panel", len(g.Panels))
	}
	p := g.Panels[0]
	if p.XAxis.Max != 100 {
		t.Errorf("frequency max = %v, want 100", p.XAxis.Max)
	}
	if p.YAxis.Max < 1 || p.YAxis.Min != 0 {
		t.Errorf("MTF y axis = [%v,%v], want 0..>1", p.YAxis.Min, p.YAxis.Max)
	}
	if len(p.Series) != 4 {
		t.Fatalf("MTF series = %d, want 2 fields x sagittal/tangential", len(p.Series))
	}
	for i, s := range p.Series {
		if (i%2 == 0) != (s.Dash == nil) {
			t.Errorf("series %d dash = %v, want alternating solid/dashed", i, s.Dash)
		}
	}
}

func TestMTFRequiresCurves(t *testing.T) {
	empty := MTFField{Index: 0, Summary: types.PSFMTFSummary{}}
	if _, err := MTF([]MTFField{empty}, Options{}, MTFOptions{}); err == nil {
		t.Fatal("MTF without curves was accepted")
	}
}

func TestHasImageHeight(t *testing.T) {
	if HasImageHeight([]Field{{Chief: types.ChiefRayResult{FieldAngle: 10}}}) {
		t.Error("zero image height reported as finite")
	}
	if !HasImageHeight([]Field{{Chief: types.ChiefRayResult{ImageHeight: types.Vec3{Y: 4}}}}) {
		t.Error("finite image height not detected")
	}
}

func TestLongitudinalFieldAngleAxis(t *testing.T) {
	fields := []Field{
		{Index: 0, Chief: fanChiefAt(0, 0)},
		{Index: 1, Chief: fanChiefAt(16, 7)},
		{Index: 2, Chief: fanChiefAt(24, 10)},
	}
	g, err := Longitudinal(fields, nil, Options{FieldAxis: FieldAxisFieldAngle})
	if err != nil {
		t.Fatalf("Longitudinal: %v", err)
	}
	field := g.Panels[1]
	if field.YAxis.Unit != "deg" || field.YAxis.Label != "field angle" {
		t.Errorf("field axis = %+v, want field angle", field.YAxis)
	}
	for _, s := range field.Series {
		for _, pt := range s.Points {
			if pt.Y != 0 && pt.Y != 16 && pt.Y != 24 {
				t.Errorf("%s y = %v, want a field angle", s.Label, pt.Y)
			}
		}
	}
}

func TestLongitudinalSingleFieldDrawsNoFieldCurve(t *testing.T) {
	fields := []Field{{Index: 0, Chief: fanChiefAt(0, 0)}}
	g, err := Longitudinal(fields, nil, Options{FieldAxis: FieldAxisFieldAngle})
	if err != nil {
		t.Fatalf("Longitudinal: %v", err)
	}
	if len(g.Panels) != 3 {
		t.Fatalf("panels = %d", len(g.Panels))
	}
	if len(g.Panels[0].Series) != 1 {
		t.Error("single-field spherical panel has no curve")
	}
	if len(g.Panels[1].Series) != 0 || len(g.Panels[2].Series) != 0 {
		t.Errorf("single field still draws field/distortion curves: %+v / %+v", g.Panels[1].Series, g.Panels[2].Series)
	}
	if !strings.Contains(g.Panels[1].Note, "single field") {
		t.Errorf("field note = %q", g.Panels[1].Note)
	}
}

func TestNiceCeil(t *testing.T) {
	cases := map[float64]float64{
		0: 1, 0.004: 0.005, 0.9: 1, 1: 1, 1.2: 2, 4.5: 5, 9: 10, 30.9: 50, 99: 100, 101: 200,
	}
	for in, want := range cases {
		if got := niceCeil(in); math.Abs(got-want) > 1e-12 {
			t.Errorf("niceCeil(%v) = %v, want %v", in, got, want)
		}
	}
}

func spotResult() *types.SpotResult {
	return &types.SpotResult{
		ReferenceWavelength: 0.00058756,
		WeightsSpecified:    true,
		Fields: []types.SpotFieldResult{{
			FieldIndex:    0,
			FieldAngle:    10,
			ParaxialImage: types.Vec3{Y: 10},
			Wavelengths: []types.SpotWavelengthResult{
				{Value: 0.00058756, Label: "d", Weight: 1, SpotStats: types.SpotStats{Centroid: types.Vec3{Y: 9}, RMS_R: 0.001}, Points: []types.SpotPoint{{X: 0, Y: 9.000}}},
				{Value: 0.00048613, Label: "F", Weight: 3, SpotStats: types.SpotStats{Centroid: types.Vec3{Y: 9.004}, RMS_R: 0.001}, Points: []types.SpotPoint{{X: 0, Y: 9.004}}},
			},
		}},
	}
}

func TestSpotFromResultWeightedCentroid(t *testing.T) {
	g, err := SpotFromResult(spotResult(), Options{})
	if err != nil {
		t.Fatalf("SpotFromResult: %v", err)
	}
	p := g.Panels[0]
	// (1*9 + 3*9.004)/4 = 9.003 mm; the d point at 9.000 mm is -3 um from it.
	want := -3.0
	if len(p.Points) != 2 || len(p.Points[0].Points) != 1 {
		t.Fatalf("points = %+v", p.Points)
	}
	var got float64
	foundD := false
	for _, ps := range p.Points {
		if strings.HasPrefix(ps.Label, "d:") {
			foundD = true
			got = ps.Points[0].Y
		}
	}
	if !foundD {
		t.Fatalf("no d-line series in %+v", p.Points)
	}
	if math.Abs(got-want) > 1e-6 {
		t.Errorf("weighted centroid offset = %v um, want %v", got, want)
	}
	// Paraxial 10 mm relative to 9.003 mm = +997 um.
	if len(p.Crosshairs) != 2 || math.Abs(p.Crosshairs[0].Center.Y-997) > 1e-6 {
		t.Errorf("paraxial crosshair = %+v, want y≈997 um", p.Crosshairs)
	}
}

func TestSpotDrawOrderShortFirstReferenceLast(t *testing.T) {
	waves := []types.SpotWavelengthResult{
		{Value: 0.00058756, Label: "d"},
		{Value: 0.00065627, Label: "C"},
		{Value: 0.00048613, Label: "F"},
	}
	got := spotDrawOrder(waves, 0.00058756)
	want := []int{2, 1, 0} // F (short) -> C (long) -> d (reference, front)
	if len(got) != len(want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order = %v, want %v", got, want)
		}
	}
}

func TestSpotCentroidWithoutWeightsUsesReference(t *testing.T) {
	r := spotResult()
	r.WeightsSpecified = false
	// Reference d centroid is 9.000, so the d point is at the origin.
	c := spotCentroid(r.Fields[0], r.ReferenceWavelength, false)
	if math.Abs(c.Y-9.0) > 1e-12 {
		t.Errorf("centroid = %+v, want the reference d centroid", c)
	}
}

func TestSpotCentroidFallsBackToDLine(t *testing.T) {
	f := types.SpotFieldResult{Wavelengths: []types.SpotWavelengthResult{
		{Value: 0.00048613, Label: "F", SpotStats: types.SpotStats{Centroid: types.Vec3{Y: 5}}},
		{Value: 0.00058756, Label: "d", SpotStats: types.SpotStats{Centroid: types.Vec3{Y: 6}}},
	}}
	c := spotCentroid(f, 0.00065627, false) // reference not in the set
	if math.Abs(c.Y-6) > 1e-12 {
		t.Errorf("centroid = %+v, want the d-line centroid", c)
	}
}

func TestSpotCentroidFallsBackToFirst(t *testing.T) {
	f := types.SpotFieldResult{Wavelengths: []types.SpotWavelengthResult{
		{Value: 0.00048613, Label: "F", SpotStats: types.SpotStats{Centroid: types.Vec3{Y: 5}}},
		{Value: 0.00065627, Label: "C", SpotStats: types.SpotStats{Centroid: types.Vec3{Y: 7}}},
	}}
	c := spotCentroid(f, 0.00058756, false)
	if math.Abs(c.Y-5) > 1e-12 {
		t.Errorf("centroid = %+v, want the first wavelength", c)
	}
}

func TestSpotScaleLength(t *testing.T) {
	for _, tc := range []struct{ half, want float64 }{
		{500, 200}, {5, 2}, {0.05, 0.02}, {0, 1},
	} {
		if got := spotScaleLength(tc.half); math.Abs(got-tc.want) > 1e-12 {
			t.Errorf("spotScaleLength(%v) = %v, want %v", tc.half, got, tc.want)
		}
	}
}

func mtfFieldResult(index int, angle, height float64, sag, tan float64) MTFField {
	return MTFField{
		Index: index, Angle: angle, ImageHeightMM: height, HasImageHeight: true,
		WavelengthMM: 0.00058756,
		Summary: types.PSFMTFSummary{
			Sagittal: types.PSFMTFAxis{Curve: []types.PSFMTFPoint{
				{Frequency: 0, MTF: 1}, {Frequency: 10, MTF: sag}, {Frequency: 20, MTF: sag * 0.5},
			}},
			Tangential: types.PSFMTFAxis{Curve: []types.PSFMTFPoint{
				{Frequency: 0, MTF: 1}, {Frequency: 10, MTF: tan}, {Frequency: 20, MTF: tan * 0.5},
			}},
		},
	}
}

func TestMTFFieldSheet(t *testing.T) {
	fields := []MTFField{
		mtfFieldResult(0, 0, 0, 0.8, 0.7),
		mtfFieldResult(1, 10, 5, 0.6, 0.5),
	}
	g, err := MTF(fields, Options{}, MTFOptions{XAxis: MTFXField, Frequencies: []float64{10, 20}})
	if err != nil {
		t.Fatalf("MTF field sheet: %v", err)
	}
	if len(g.Panels) != 1 {
		t.Fatalf("panels = %d, want one wavelength panel", len(g.Panels))
	}
	p := g.Panels[0]
	if p.XAxis.Label != "image height" || p.XAxis.Unit != "mm" {
		t.Errorf("x axis = %+v, want image height", p.XAxis)
	}
	if len(p.Series) != 4 {
		t.Fatalf("series = %d, want 2 frequencies x sag/tan", len(p.Series))
	}
	for _, s := range p.Series {
		if len(s.Points) != 2 {
			t.Errorf("%s points = %d, want 2 fields", s.Label, len(s.Points))
		}
	}
	// At 10 c/mm the on-axis sagittal is 0.8 and the 10° field is 0.6.
	for _, s := range p.Series {
		if s.Label == "10 c/mm sag" && (len(s.Points) != 2 || math.Abs(s.Points[0].Y-0.8) > 1e-9 || math.Abs(s.Points[1].Y-0.6) > 1e-9) {
			t.Errorf("10 c/mm sag = %+v", s.Points)
		}
	}
}

func TestMTFFieldAngleAxis(t *testing.T) {
	fields := []MTFField{mtfFieldResult(0, 0, 0, 0.8, 0.7), mtfFieldResult(1, 10, 5, 0.6, 0.5)}
	g, err := MTF(fields, Options{}, MTFOptions{XAxis: MTFXField, FieldAxis: MTFFieldAxisFieldAngle})
	if err != nil {
		t.Fatal(err)
	}
	p := g.Panels[0]
	if p.XAxis.Label != "field angle" || p.XAxis.Unit != "deg" {
		t.Errorf("x axis = %+v, want field angle", p.XAxis)
	}
	if len(p.Series) != 2 {
		t.Fatalf("series = %d, want default 10 c/mm sag+tan", len(p.Series))
	}
}

func TestSampleCurve(t *testing.T) {
	curve := []types.PSFMTFPoint{{Frequency: 0, MTF: 1}, {Frequency: 10, MTF: 0.5}, {Frequency: 20, MTF: 0.1}}
	for _, tc := range []struct{ f, want float64 }{{0, 1}, {5, 0.75}, {10, 0.5}, {15, 0.3}, {20, 0.1}} {
		got, ok := sampleCurve(curve, tc.f)
		if !ok || math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("sampleCurve(%v) = %v,%v want %v", tc.f, got, ok, tc.want)
		}
	}
	if _, ok := sampleCurve(curve, 25); ok {
		t.Error("out-of-range frequency sampled")
	}
}

func TestMTFFieldNeedsImageHeight(t *testing.T) {
	fields := []MTFField{mtfFieldResult(0, 0, 0, 0.8, 0.7)}
	fields[0].HasImageHeight = false
	if _, err := MTF(fields, Options{}, MTFOptions{XAxis: MTFXField, FieldAxis: MTFFieldAxisImageHeight}); err == nil {
		t.Fatal("missing image height accepted in image-height mode")
	}
}

func TestPSFGraphStacksByImageHeight(t *testing.T) {
	grid := func(peak float64) PSFGrid {
		return PSFGrid{
			NX: 2, NY: 2,
			X0: -0.001, Y0: -0.001, DX: 0.001, DY: 0.001,
			Intensity: []float64{0, peak * 0.25, peak * 0.5, peak},
		}
	}
	fields := []PSFField{
		{Index: 0, Angle: 0, ImageHeightMM: 0, HasImageHeight: true, WavelengthMM: 0.00058756, Polarization: "RCP", Strehl: 0.96, Grid: grid(2)},
		{Index: 2, Angle: 24, ImageHeightMM: 10, HasImageHeight: true, WavelengthMM: 0.00058756, Polarization: "RCP", Strehl: 0.17, Grid: grid(4)},
		{Index: 2, Angle: 24, ImageHeightMM: 10, HasImageHeight: true, WavelengthMM: 0.00048613, Polarization: "RCP", Strehl: 0.20, Grid: grid(8)},
	}
	g, err := PSF(fields, Options{WavelengthMM: 0.00058756})
	if err != nil {
		t.Fatalf("PSF: %v", err)
	}
	if g.Kind != KindPSF || g.Columns != 1 || g.Colorbar == nil {
		t.Fatalf("graph = %+v", g)
	}
	if len(g.Panels) != 3 {
		t.Fatalf("panels = %d, want 3", len(g.Panels))
	}
	// Largest image height first, shortest wavelength before longer within a field.
	wantTitles := []string{"Field 3: 24.0 deg", "Field 3: 24.0 deg", "Field 1: 0 deg"}
	for i, want := range wantTitles {
		if g.Panels[i].Title != want {
			t.Errorf("panel %d title = %q, want %q", i, g.Panels[i].Title, want)
		}
	}
	if !strings.Contains(g.Panels[0].Note, "486.1 nm") || !strings.Contains(g.Panels[1].Note, "587.6 nm") {
		t.Errorf("notes = %q, %q; want wavelength ordered", g.Panels[0].Note, g.Panels[1].Note)
	}
	hm := g.Panels[0].Heatmap
	if hm == nil || !g.Panels[0].Square {
		t.Fatalf("panel 0 heatmap/square missing: %+v", g.Panels[0])
	}
	if hm.Values[3] != 1 || hm.Values[0] != 0 {
		t.Errorf("normalized heatmap = %v, want peak 1 and zero 0", hm.Values)
	}
	if hm.X0 != -1 || hm.Y0 != -1 || hm.DX != 1 || hm.DY != 1 {
		t.Errorf("heatmap geometry = %+v, want [-1,1] µm with 1 µm cells", hm)
	}
	if g.Panels[0].XAxis.Min != -1 || g.Panels[0].XAxis.Max != 1 {
		t.Errorf("x axis = %+v, want [-1,1]", g.Panels[0].XAxis)
	}
}

func TestPSFMapSharedAxes(t *testing.T) {
	small := PSFGrid{NX: 2, NY: 2, X0: -0.001, Y0: -0.001, DX: 0.001, DY: 0.001, Intensity: []float64{0, 0, 0, 1}}
	large := PSFGrid{NX: 2, NY: 2, X0: -0.005, Y0: -0.005, DX: 0.005, DY: 0.005, Intensity: []float64{0, 0, 0, 1}}
	fields := []PSFField{
		{Index: 0, Angle: 0, Grid: small},
		{Index: 1, Angle: 20, Grid: large},
	}
	g, err := PSF(fields, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if g.Panels[0].XAxis.Max != g.Panels[1].XAxis.Max || g.Panels[0].XAxis.Max != 5 {
		t.Errorf("PSF map axes differ: %v vs %v, want shared 5 um", g.Panels[0].XAxis, g.Panels[1].XAxis)
	}
}

func TestPSFGraphFallsBackToFieldAngleOrder(t *testing.T) {
	grid := PSFGrid{NX: 2, NY: 2, X0: -1, Y0: -1, DX: 1, DY: 1, Intensity: []float64{0, 0, 0, 1}}
	fields := []PSFField{
		{Index: 0, Angle: 0, Grid: grid},
		{Index: 2, Angle: 24, Grid: grid},
	}
	g, err := PSF(fields, Options{})
	if err != nil {
		t.Fatalf("PSF: %v", err)
	}
	if !strings.HasPrefix(g.Panels[0].Title, "Field 3: 24.0 deg") || !strings.HasPrefix(g.Panels[1].Title, "Field 1: 0 deg") {
		t.Errorf("fallback order = %q, %q", g.Panels[0].Title, g.Panels[1].Title)
	}
}

func TestPSFGraphRejectsBadGrid(t *testing.T) {
	if _, err := PSF([]PSFField{{Grid: PSFGrid{NX: 2, NY: 2, Intensity: []float64{1}}}}, Options{}); err == nil {
		t.Fatal("short PSF grid was accepted")
	}
	if _, err := PSF([]PSFField{{Grid: PSFGrid{NX: 2, NY: 2, Intensity: []float64{0, 0, 0, 0}}}}, Options{}); err == nil {
		t.Fatal("all-zero PSF grid was accepted")
	}
}
