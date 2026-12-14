package graph

import (
	"math"
	"strings"
	"testing"

	"github.com/hiroki/rayweaver/internal/types"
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
		"spot":         KindSpot,
		"spot-diagram": KindSpot,
		"transverse":   KindTransverse,
		"ray-fan":      KindTransverse,
		"fan":          KindTransverse,
		"longitudinal": KindLongitudinal,
		"long":         KindLongitudinal,
		"mtf":          KindMTF,
		"mtf-curve":    KindMTF,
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
	if _, err := ParseKind("lens"); err == nil {
		t.Error("ParseKind accepted an unknown kind")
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
	if len(g.Panels) != 1 {
		t.Fatalf("panels = %d", len(g.Panels))
	}
	p := g.Panels[0]
	if p.XAxis.Min != -1 || p.XAxis.Max != 1 {
		t.Errorf("pupil axis = [%v,%v], want [-1,1]", p.XAxis.Min, p.XAxis.Max)
	}
	if len(p.Series) != 2 {
		t.Fatalf("series = %d, want meridional + sagittal", len(p.Series))
	}
	for _, s := range p.Series {
		for _, pt := range s.Points {
			if pt.X < -1-1e-9 || pt.X > 1+1e-9 {
				t.Errorf("%s normalized pupil = %v", s.Label, pt.X)
			}
			if math.Abs(pt.Y) > 2+1e-9 {
				t.Errorf("%s v = %v um, want within 2 um", s.Label, pt.Y)
			}
		}
	}
	if p.Note != "max 2 um" {
		t.Errorf("note = %q, want max 2 um", p.Note)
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
	if len(g.Panels) != 2 {
		t.Fatalf("panels = %d", len(g.Panels))
	}
	p := g.Panels[0]
	if p.XAxis.Max != 100 {
		t.Errorf("frequency max = %v, want 100", p.XAxis.Max)
	}
	if p.YAxis.Max < 1 || p.YAxis.Min != 0 {
		t.Errorf("MTF y axis = [%v,%v], want 0..>1", p.YAxis.Min, p.YAxis.Max)
	}
	if len(p.Series) != 2 || p.Series[1].Dash == nil {
		t.Errorf("MTF series = %+v, want solid sagittal + dashed tangential", p.Series)
	}
	if p.Note != "lambda = 587.6 nm" {
		t.Errorf("note = %q", p.Note)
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
	got := p.Points[0].Points[0].Y
	if math.Abs(got-want) > 1e-6 {
		t.Errorf("weighted centroid offset = %v um, want %v", got, want)
	}
	// Paraxial 10 mm relative to 9.003 mm = +997 um.
	if len(p.Crosshairs) != 2 || math.Abs(p.Crosshairs[0].Center.Y-997) > 1e-6 {
		t.Errorf("paraxial crosshair = %+v, want y≈997 um", p.Crosshairs)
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
