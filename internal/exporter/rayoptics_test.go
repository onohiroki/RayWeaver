package exporter

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/importer"
	"github.com/onohiroki/rayweaver/internal/ray"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

func rayOpticsTestCatalog(entries []types.Glass) *glass.Catalog {
	gc := glass.NewCatalog()
	for _, g := range entries {
		gc.Add(g)
	}
	return gc
}

func rayOpticsGlassEntry(entries []types.Glass, label string) *types.Glass {
	for i := range entries {
		if strings.EqualFold(entries[i].Label, label) {
			return &entries[i]
		}
	}
	return nil
}

func inputFromParseResult(pr *importer.ParseResult) *types.Input {
	fields := make([]types.FieldItem, 0, len(pr.Fields))
	for _, f := range pr.Fields {
		fields = append(fields, types.FieldItem{
			ID:              f.ID,
			AngleDeg:        f.AngleDeg,
			ImageHeight:     f.ImageHeight,
			ImageHeightKind: f.ImageHeightKind,
			Height:          f.Height,
			ObjectZ:         f.ObjectZ,
			Direction:       f.Direction,
			Weight:          f.Weight,
			Vignetting:      f.Vignetting,
		})
	}
	cfg := types.Config{
		ID:          "config1",
		Name:        "Config1",
		Weight:      1,
		Active:      true,
		Surfaces:    pr.Surfaces,
		Fields:      fields,
		Wavelengths: pr.Wavelengths,
	}
	if pr.StopSurface > 0 {
		cfg.RayPaths = []types.RayPath{{StopSurface: pr.StopSurface}}
	}
	ap := types.ApertureConfig{
		EntrancePupilDiameter: pr.EntrancePupilDiameter,
		FNumber:               pr.FNO,
		NumericalAperture:     pr.NumericalAperture,
	}
	if !ap.IsZero() {
		cfg.Aperture = &ap
	}
	ref := types.DefaultWavelength
	if pr.ReferenceWavelengthIdx >= 0 && pr.ReferenceWavelengthIdx < len(pr.Wavelengths) {
		ref = pr.Wavelengths[pr.ReferenceWavelengthIdx].Value
	}
	return &types.Input{
		Configs: []types.Config{cfg},
		Chief:   &types.ChiefInput{ReferenceWavelength: ref},
	}
}

func traceForTest(t *testing.T, surfaces []types.Surface, entries []types.Glass, path []int, origin types.Vec3, wl float64) []types.SurfaceResult {
	t.Helper()
	work := append([]types.Surface(nil), surfaces...)
	surface.Precompute(work)
	eng := ray.NewEngine(rayOpticsTestCatalog(entries), nil)
	r := types.Ray{
		ID:         "probe",
		Wavelength: wl,
		Path:       path,
		Initial: types.RayState{
			Origin:    origin,
			Direction: types.Vec3{Z: 1},
		},
	}
	res := eng.TraceRay(r, work, false)
	if res.Error != "" {
		t.Fatalf("trace failed: %s", res.Error)
	}
	return res.Surfaces
}

func assertSameTrace(t *testing.T, label string, a, b []types.SurfaceResult) {
	t.Helper()
	if len(a) != len(b) {
		t.Fatalf("%s: trace lengths %d vs %d", label, len(a), len(b))
	}
	for i := range a {
		for _, pos := range []struct {
			name   string
			av, bv float64
		}{
			{"x", a[i].Position.X, b[i].Position.X},
			{"y", a[i].Position.Y, b[i].Position.Y},
			{"z", a[i].Position.Z, b[i].Position.Z},
		} {
			if math.Abs(pos.av-pos.bv) > 1e-7 {
				t.Errorf("%s: surface %d %s = %g vs %g", label, a[i].SurfaceID, pos.name, pos.av, pos.bv)
			}
		}
	}
}

func TestWriteRayOpticsRoundTrip(t *testing.T) {
	in := testInput()
	entries := []types.Glass{
		{Type: types.GlassTypeCatalog, Label: "N-BK7", Name: "N-BK7", DispersionFormula: types.Sellmeier1,
			Coefficients: []float64{1.03961212, 0.00600069867, 0.231792344, 0.0200179144, 1.01046945, 103.560653}},
		{Type: types.GlassTypeCatalog, Label: "SF5", Name: "SF5", DispersionFormula: types.Schott,
			Coefficients: []float64{1.524, 0.2, 0.9, 0.01, 0.02, 100}},
	}
	gc := rayOpticsTestCatalog(entries)
	out, err := WriteRayOptics(in, 0, gc, nil)
	if err != nil {
		t.Fatalf("WriteRayOptics: %v", err)
	}
	if !json.Valid(out) {
		t.Errorf("exported .roa is not valid JSON:\n%s", out)
	}
	for _, want := range []string{`"OpticalModel"`, `"SequentialModel"`, `"SchottGlass"`, `"HoyaGlass"`, `"N-BK7"`, `"SF5"`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("output missing %s", want)
		}
	}
	pr, err := importer.ParseRayOptics(string(out))
	if err != nil {
		t.Fatalf("re-import failed: %v\n%s", err, out)
	}
	if len(pr.Warnings) != 0 {
		t.Errorf("re-import warnings = %v", pr.Warnings)
	}
	if len(pr.Surfaces) != len(in.Configs[0].Surfaces) {
		t.Fatalf("surfaces = %d, want %d", len(pr.Surfaces), len(in.Configs[0].Surfaces))
	}
	for i, want := range in.Configs[0].Surfaces {
		got := pr.Surfaces[i]
		if math.Abs(got.Curvature-want.Curvature) > 1e-12 ||
			math.Abs(got.Thickness-want.Thickness) > 1e-12 ||
			math.Abs(got.Conic-want.Conic) > 1e-12 ||
			math.Abs(got.Diameter-want.Diameter) > 1e-12 {
			t.Errorf("surface %d = cv %g th %g cc %g dia %g, want %g/%g/%g/%g",
				i+1, got.Curvature, got.Thickness, got.Conic, got.Diameter,
				want.Curvature, want.Thickness, want.Conic, want.Diameter)
		}
	}
	if pr.StopSurface != 2 {
		t.Errorf("stop = %d, want 2", pr.StopSurface)
	}
	// testInput has no chief.aperture; the stop diameter is exported as EPD.
	if pr.EntrancePupilDiameter != 20 {
		t.Errorf("EPD = %g, want stop diameter 20", pr.EntrancePupilDiameter)
	}
	if len(pr.Fields) != 2 || pr.Fields[1].AngleDeg != 10 || pr.Fields[1].Weight != 1 {
		t.Errorf("fields = %+v", pr.Fields)
	}
	if len(pr.Wavelengths) != 2 || math.Abs(pr.Wavelengths[0].Value-0.00058756) > 1e-15 ||
		math.Abs(pr.Wavelengths[1].Value-0.00048613) > 1e-15 || pr.Wavelengths[1].Weight != 0.5 ||
		pr.ReferenceWavelengthIdx != 0 {
		t.Errorf("wavelengths = %+v ref %d", pr.Wavelengths, pr.ReferenceWavelengthIdx)
	}
	// Catalog dispersion formulas survive the Schott/Hoya remapping.
	g1, ok := gc.Lookup("N-BK7")
	if !ok {
		t.Fatal("N-BK7 missing from test catalog")
	}
	r1, ok := gc.Lookup("SF5")
	if !ok {
		t.Fatal("SF5 missing from test catalog")
	}
	prGC := rayOpticsTestCatalog(pr.GlassEntries)
	for _, check := range []struct {
		key  string
		orig *types.Glass
	}{
		{"N-BK7", g1},
		{"SF5", r1},
	} {
		g, ok := prGC.Lookup(check.key)
		if !ok {
			t.Errorf("re-imported catalog missing %q", check.key)
			continue
		}
		nOrig, err1 := glass.CalcRefractiveIndex(check.orig, 0.00055)
		nGot, err2 := glass.CalcRefractiveIndex(g, 0.00055)
		if err1 != nil || err2 != nil || math.Abs(nOrig-nGot) > 1e-12 {
			t.Errorf("glass %q n(550) = %g (err %v), want %g (err %v)", check.key, nGot, err2, nOrig, err1)
		}
	}
}

// TestWriteRayOpticsFoldedAndDecenteredRoundTrip re-exports the real
// RayOptics fixtures and checks that re-importing preserves the physical ray
// trace for folded, decentered and tilted-mirror systems.
func TestWriteRayOpticsFoldedAndDecenteredRoundTrip(t *testing.T) {
	cases := []struct {
		name string
		file string
		z    float64
	}{
		{"folded", "rayoptics-folded.roa", -100},
		{"decenter", "rayoptics-decenter.roa", -100},
		{"bend", "rayoptics-bend.roa", -10},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data, err := os.ReadFile("../importer/testdata/" + tc.file)
			if err != nil {
				t.Fatal(err)
			}
			src, err := importer.ParseRayOptics(string(data))
			if err != nil {
				t.Fatal(err)
			}
			if len(src.Warnings) != 0 {
				t.Fatalf("source fixture warnings = %v", src.Warnings)
			}
			in := inputFromParseResult(src)
			gc := rayOpticsTestCatalog(src.GlassEntries)
			var warns []string
			out, err := WriteRayOptics(in, 0, gc, func(f string, a ...any) {
				warns = append(warns, fmt.Sprintf(f, a...))
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(warns) != 0 {
				t.Errorf("export warnings = %v, want none", warns)
			}
			rt, err := importer.ParseRayOptics(string(out))
			if err != nil {
				t.Fatalf("re-import failed: %v\n%s", err, out)
			}
			if len(rt.Warnings) != 0 {
				t.Errorf("re-import warnings = %v", rt.Warnings)
			}
			if len(rt.Surfaces) != len(src.Surfaces) {
				t.Fatalf("surfaces = %d, want %d", len(rt.Surfaces), len(src.Surfaces))
			}
			path := make([]int, 0, len(src.Surfaces))
			for _, s := range src.Surfaces {
				path = append(path, s.ID)
			}
			wl := src.Wavelengths[0].Value
			origin := types.Vec3{Y: 1, Z: tc.z}
			srcTrace := traceForTest(t, src.Surfaces, src.GlassEntries, path, origin, wl)
			rtTrace := traceForTest(t, rt.Surfaces, rt.GlassEntries, path, origin, wl)
			assertSameTrace(t, tc.name, srcTrace, rtTrace)
		})
	}
}

func TestWriteRayOpticsMaterialsAndWarnings(t *testing.T) {
	entries := []types.Glass{
		{Type: types.GlassTypeCatalog, Label: "CONST", Name: "CONST", DispersionFormula: types.Constant, ND: 1.75},
		{Type: types.GlassTypeTabulated, Label: "TAB", Name: "TAB", RefractiveIndices: types.RefractiveIndexTable{
			{Wavelength: 0.0004, Value: 1.6}, {Wavelength: 0.0007, Value: 1.575},
		}},
		{Type: types.GlassTypeCatalog, Label: "SELL", Name: "SELL", DispersionFormula: types.Sellmeier1,
			Coefficients: []float64{1.03961212, 0.00600069867, 0.231792344, 0.0200179144, 1.01046945, 103.560653}},
		{Type: types.GlassTypeCatalog, Label: "SCHOTT", Name: "SCHOTT", DispersionFormula: types.Schott,
			Coefficients: []float64{2.1894054, -0.0099044908, 0.008640337, 0.00022263067, -1.2291942e-05, 5.9386349e-07}},
		{Type: types.GlassTypeCatalog, Label: "EXT3", Name: "EXT3", DispersionFormula: types.Extended3,
			Coefficients: []float64{2.42114503, -0.00899959341, -9.30006854e-05, 0.014307112, 0.000189993274, 6.09602388e-06, 2.25737069e-07, 0, 0}},
		{Type: types.GlassTypeCatalog, Label: "CAUCHY", Name: "CAUCHY", DispersionFormula: types.Cauchy,
			Coefficients: []float64{1.5, 0.01}},
	}
	// MISSING is deliberately absent from lookup to exercise the missing-key
	// warning.
	lookup := rayOpticsTestCatalog(entries)
	cfg := types.Config{
		ID: "config1",
		Surfaces: []types.Surface{
			{ID: 1, Type: types.Sphere, Curvature: 0.01, Thickness: 1, Material: types.Material{Key: "CONST"}},
			{ID: 2, Type: types.Sphere, Thickness: 1, Material: types.Material{Key: "TAB"}},
			{ID: 3, Type: types.Sphere, Thickness: 1, Material: types.Material{Key: "SELL"}},
			{ID: 4, Type: types.Sphere, Thickness: 1, Material: types.Material{Key: "SCHOTT"}},
			{ID: 5, Type: types.Sphere, Thickness: 1, Material: types.Material{Key: "EXT3"}},
			{ID: 6, Type: types.Sphere, Thickness: 1, Material: types.Material{Key: "CAUCHY"}},
			{ID: 7, Type: types.Sphere, Thickness: 1, Material: types.Material{Key: "MISSING"}},
			{ID: 8, Type: types.Sphere},
		},
		Fields:      []types.FieldItem{{ID: 0, AngleDeg: 0, Weight: 1}},
		Wavelengths: []types.WavelengthItem{{ID: 0, Value: 0.00058756, Weight: 1}},
		Aperture:    &types.ApertureConfig{EntrancePupilDiameter: 10},
	}
	in := &types.Input{Configs: []types.Config{cfg}, Chief: &types.ChiefInput{ReferenceWavelength: 0.00058756}}
	var warns []string
	out, err := WriteRayOptics(in, 0, lookup, func(f string, a ...any) {
		warns = append(warns, fmt.Sprintf(f, a...))
	})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(warns, "\n")
	for _, want := range []string{"not representable exactly", "not found in glass catalog"} {
		if !strings.Contains(joined, want) {
			t.Errorf("warnings missing %q: %v", want, warns)
		}
	}
	for _, want := range []string{`"ConstantIndex"`, `"InterpolatedMedium"`, `"SchottGlass"`, `"HoyaGlass"`, `"HikariGlass"`, `"Air"`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("output missing %s", want)
		}
	}
	pr, err := importer.ParseRayOptics(string(out))
	if err != nil {
		t.Fatalf("re-import failed: %v\n%s", err, out)
	}
	if got := pr.Surfaces[0].Material.Key; got != "CONST" {
		t.Errorf("surface 1 material = %q, want CONST", got)
	}
	if got := pr.Surfaces[1].Material.Key; got != "TAB" {
		t.Errorf("surface 2 material = %q, want TAB", got)
	}
	if got := pr.Surfaces[2].Material.Key; got != "SELL" {
		t.Errorf("surface 3 material = %q, want SELL", got)
	}
	if got := pr.Surfaces[5].Material.Key; got != "CAUCHY" {
		t.Errorf("surface 6 material = %q, want sampled CAUCHY table", got)
	}
	if !pr.Surfaces[6].Material.IsAir() {
		t.Errorf("surface 7 material = %+v, want air for missing catalog key", pr.Surfaces[6].Material)
	}
	// CONST/TAB round-trip their self-contained data; SELL/SCHOTT/EXT3 keep
	// their index values at 550 nm.
	find := func(label string) *types.Glass {
		for i := range pr.GlassEntries {
			if strings.EqualFold(pr.GlassEntries[i].Label, label) {
				return &pr.GlassEntries[i]
			}
		}
		return nil
	}
	for _, label := range []string{"CONST", "TAB", "SELL", "SCHOTT", "EXT3", "CAUCHY"} {
		if find(label) == nil {
			t.Errorf("re-imported glass catalog missing %q", label)
		}
	}
	if c := find("CONST"); c != nil && (c.DispersionFormula != types.Constant || c.ND != 1.75) {
		t.Errorf("CONST entry = %+v", c)
	}
	if tb := find("TAB"); tb != nil && (tb.Type != types.GlassTypeTabulated || len(tb.RefractiveIndices) != 2) {
		t.Errorf("TAB entry = %+v", tb)
	}
	if cau := find("CAUCHY"); cau != nil {
		if cau.Type != types.GlassTypeTabulated || len(cau.RefractiveIndices) != 241 {
			t.Errorf("CAUCHY entry = %+v, want 241-point tabulated glass", cau)
		}
		if n, err := glass.CalcRefractiveIndex(cau, 0.00055); err != nil || math.Abs(n-(1.5+0.01/(0.55*0.55))) > 1e-8 {
			t.Errorf("CAUCHY n(550nm) = %g (err %v), want %g", n, err, 1.5+0.01/(0.55*0.55))
		}
	}
}

func TestWriteRayOpticsSampledDispersionFormulas(t *testing.T) {
	entries := []types.Glass{
		{Type: types.GlassTypeCatalog, Label: "EXT2", Name: "EXT2", DispersionFormula: types.Extended2,
			Coefficients: []float64{1.0, 0.01, 0, 0, 0, 0, 0, 0, 0, 0}},
		{Type: types.GlassTypeCatalog, Label: "CAUCHY", Name: "CAUCHY", DispersionFormula: types.Cauchy,
			Coefficients: []float64{1.5, 0.01, 0.0001}},
		{Type: types.GlassTypeCatalog, Label: "HARTMANN", Name: "HARTMANN", DispersionFormula: types.Hartmann,
			Coefficients: []float64{1.5, 0.02, 0.1}},
	}
	lookup := rayOpticsTestCatalog(entries)
	cfg := types.Config{
		ID: "config1",
		Surfaces: []types.Surface{
			{ID: 1, Type: types.Sphere, Thickness: 1, Material: types.Material{Key: "EXT2"}},
			{ID: 2, Type: types.Sphere, Thickness: 1, Material: types.Material{Key: "CAUCHY"}},
			{ID: 3, Type: types.Sphere, Thickness: 1, Material: types.Material{Key: "HARTMANN"}},
			{ID: 4, Type: types.Sphere},
		},
		Fields:      []types.FieldItem{{ID: 0, AngleDeg: 0, Weight: 1}},
		Wavelengths: []types.WavelengthItem{{ID: 0, Value: 0.00058756, Weight: 1}},
		Aperture:    &types.ApertureConfig{EntrancePupilDiameter: 10},
	}
	in := &types.Input{Configs: []types.Config{cfg}, Chief: &types.ChiefInput{ReferenceWavelength: 0.00058756}}
	var warns []string
	out, err := WriteRayOptics(in, 0, lookup, func(f string, a ...any) {
		warns = append(warns, fmt.Sprintf(f, a...))
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(out), `"InterpolatedMedium"`); n != 3 {
		t.Errorf("output has %d InterpolatedMedium objects, want 3", n)
	}
	if len(warns) != 3 {
		t.Errorf("warnings = %v, want one per sampled glass", warns)
	}
	for _, w := range warns {
		if !strings.Contains(w, "sampled as InterpolatedMedium") {
			t.Errorf("warning %q missing sampled notice", w)
		}
	}
	pr, err := importer.ParseRayOptics(string(out))
	if err != nil {
		t.Fatalf("re-import failed: %v\n%s", err, out)
	}
	if len(pr.Warnings) != 0 {
		t.Errorf("re-import warnings = %v", pr.Warnings)
	}
	want := map[string]types.Glass{
		"EXT2":     entries[0],
		"CAUCHY":   entries[1],
		"HARTMANN": entries[2],
	}
	for label, g := range want {
		tab := rayOpticsGlassEntry(pr.GlassEntries, label)
		if tab == nil || tab.Type != types.GlassTypeTabulated || len(tab.RefractiveIndices) != 241 {
			t.Fatalf("re-imported %s entry = %+v, want 241-point tabulated glass", label, tab)
		}
		for _, w := range []float64{0.000486133, 0.000587562, 0.000656273} {
			wantN, err1 := glass.CalcRefractiveIndex(&g, w)
			gotN, err2 := glass.CalcRefractiveIndex(tab, w)
			if err1 != nil || err2 != nil || math.Abs(gotN-wantN) > 1e-8 {
				t.Errorf("%s n(%gnm) = %g (err %v), want %g (err %v)", label, w*1e6, gotN, err2, wantN, err1)
			}
		}
	}
}

func TestWriteRayOpticsThinLensAndRadialPolynomialRoundTrip(t *testing.T) {
	cfg := types.Config{
		ID: "config1",
		Surfaces: []types.Surface{
			{
				ID: 1, Type: types.ThinLens, FocalLength: 5, DesignWavelength: 0.00055,
				Thickness: 7.5, Diameter: 3.75,
			},
			{
				ID: 2, Type: types.RadialPolynomial, Curvature: 0.02, Conic: -0.5,
				Coefficients: []float64{0, 0, -0.0008, 0.00002, -1e-7, 0, 0},
				Thickness:    20, Diameter: 10,
			},
			{ID: 3, Type: types.Sphere},
		},
		Fields:      []types.FieldItem{{ID: 0, AngleDeg: 0, Weight: 1}},
		Wavelengths: []types.WavelengthItem{{ID: 0, Value: 0.00058756, Weight: 1}},
		Aperture:    &types.ApertureConfig{EntrancePupilDiameter: 4},
	}
	in := &types.Input{Configs: []types.Config{cfg}, Chief: &types.ChiefInput{ReferenceWavelength: 0.00058756}}
	var warns []string
	out, err := WriteRayOptics(in, 0, nil, func(f string, a ...any) {
		warns = append(warns, fmt.Sprintf(f, a...))
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(warns) != 0 {
		t.Errorf("export warnings = %v, want none", warns)
	}
	for _, want := range []string{`"ThinLens"`, `"RadialPolynomial"`, `"_power"`, `"ec"`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("output missing %s", want)
		}
	}
	pr, err := importer.ParseRayOptics(string(out))
	if err != nil {
		t.Fatalf("re-import failed: %v\n%s", err, out)
	}
	if len(pr.Warnings) != 0 {
		t.Errorf("re-import warnings = %v", pr.Warnings)
	}
	if len(pr.Surfaces) != 3 {
		t.Fatalf("surfaces = %d, want 3", len(pr.Surfaces))
	}
	if s := pr.Surfaces[0]; s.Type != types.ThinLens || s.FocalLength != 5 || math.Abs(s.DesignWavelength-0.00055) > 1e-15 ||
		s.Thickness != 7.5 || s.Diameter != 3.75 {
		t.Errorf("thin lens round trip = %+v", s)
	}
	if s := pr.Surfaces[1]; s.Type != types.RadialPolynomial || s.Curvature != 0.02 || s.Conic != -0.5 ||
		len(s.Coefficients) != 7 || s.Coefficients[2] != -0.0008 || s.Coefficients[4] != -1e-7 ||
		s.Thickness != 20 || s.Diameter != 10 {
		t.Errorf("radial polynomial round trip = %+v", s)
	}
	path := []int{1, 2, 3}
	origin := types.Vec3{X: 0.2, Y: 1, Z: -15}
	srcTrace := traceForTest(t, in.Configs[0].Surfaces, nil, path, origin, 0.0005875618)
	rtTrace := traceForTest(t, pr.Surfaces, pr.GlassEntries, path, origin, 0.0005875618)
	assertSameTrace(t, "thinlens+radial", srcTrace, rtTrace)
}

func TestRayOpticsEulerDecomposition(t *testing.T) {
	cases := [][3]float64{
		{0, 0, 0},
		{0.3, 0.4, 0.5},
		{-12.0, 30.0, 7.5},
		{0, 45, 0},
		{0, 90, 0},
		{10, -20, 30},
	}
	for _, e := range cases {
		r := rayOpticsEulerMatrix(e[0], e[1], e[2])
		a, b, c := rayOpticsEulerDegrees(r)
		r2 := rayOpticsEulerMatrix(a, b, c)
		for i := 0; i < 3; i++ {
			for j := 0; j < 3; j++ {
				if math.Abs(r[i][j]-r2[i][j]) > 1e-12 {
					t.Errorf("euler %v -> (%g,%g,%g): matrix[%d][%d] = %g, want %g", e, a, b, c, i, j, r2[i][j], r[i][j])
				}
			}
		}
	}
}

func TestWriteRayOpticsZernikeWarnings(t *testing.T) {
	cfg := types.Config{
		ID: "config1",
		Surfaces: []types.Surface{
			{ID: 1, Type: types.AsphereZernike, Curvature: 0.01, Conic: 0.5, NormRadius: 5, Thickness: 2},
			{ID: 2, Type: types.PhaseFresnel, Thickness: 3, PhaseCoefficients: []float64{1}},
			{ID: 3, Type: types.Sphere},
		},
		Fields:      []types.FieldItem{{ID: 0, AngleDeg: 0, Weight: 1}},
		Wavelengths: []types.WavelengthItem{{ID: 0, Value: 0.00058756, Weight: 1}},
		Aperture:    &types.ApertureConfig{EntrancePupilDiameter: 10},
	}
	in := &types.Input{Configs: []types.Config{cfg}, Chief: &types.ChiefInput{ReferenceWavelength: 0.00058756}}
	var warns []string
	out, err := WriteRayOptics(in, 0, nil, func(f string, a ...any) {
		warns = append(warns, fmt.Sprintf(f, a...))
	})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(warns, "\n")
	if !strings.Contains(joined, "asphere_zernike is not representable") {
		t.Errorf("warnings missing Zernike fallback: %v", warns)
	}
	if strings.Contains(joined, "phase_fresnel is not representable") {
		t.Errorf("phase_fresnel must be exported as a DiffractiveElement, warnings = %v", warns)
	}
	pr, err := importer.ParseRayOptics(string(out))
	if err != nil {
		t.Fatalf("re-import failed: %v\n%s", err, out)
	}
	if pr.Surfaces[0].Type != types.Sphere || pr.Surfaces[0].Curvature != 0.01 || pr.Surfaces[0].Conic != 0.5 {
		t.Errorf("Zernike fallback surface = %+v, want sphere + conic", pr.Surfaces[0])
	}
	if pr.Surfaces[1].Type != types.PhaseFresnel || len(pr.Surfaces[1].PhaseCoefficients) != 1 ||
		math.Abs(pr.Surfaces[1].PhaseCoefficients[0]-1) > 1e-12 {
		t.Errorf("phase surface = %+v, want phase_fresnel with coefficient 1", pr.Surfaces[1])
	}
}

func TestWriteRayOpticsPhaseAndHolographicRoundTrip(t *testing.T) {
	cfg := types.Config{
		ID: "config1",
		Surfaces: []types.Surface{
			{
				ID: 1, Type: types.PhaseFresnel, Thickness: 10, Diameter: 10,
				PhaseCoefficients: []float64{0.02, -0.001}, NormRadius: 2,
				DesignWavelength: 0.00055, DiffractionOrder: 1,
			},
			{
				ID: 2, Type: types.Sphere, Thickness: 10, Diameter: 10,
				DesignWavelength: 0.00055,
				Holographic: &types.HolographicElement{
					RefPt: types.Vec3{Z: -1e10}, ObjPt: types.Vec3{Z: 5}, ObjVirtual: true,
				},
			},
			{ID: 3, Type: types.Sphere},
		},
		Fields:      []types.FieldItem{{ID: 0, AngleDeg: 0, Weight: 1}},
		Wavelengths: []types.WavelengthItem{{ID: 0, Value: 0.00058756, Weight: 1}},
		Aperture:    &types.ApertureConfig{EntrancePupilDiameter: 8},
	}
	in := &types.Input{Configs: []types.Config{cfg}, Chief: &types.ChiefInput{ReferenceWavelength: 0.00058756}}
	var warns []string
	out, err := WriteRayOptics(in, 0, nil, func(f string, a ...any) {
		warns = append(warns, fmt.Sprintf(f, a...))
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(warns) != 0 {
		t.Errorf("export warnings = %v, want none", warns)
	}
	for _, want := range []string{`"DiffractiveElement"`, `"HolographicElement"`, `"radial_phase_fct"`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("output missing %s", want)
		}
	}
	pr, err := importer.ParseRayOptics(string(out))
	if err != nil {
		t.Fatalf("re-import failed: %v\n%s", err, out)
	}
	if len(pr.Warnings) != 0 {
		t.Errorf("re-import warnings = %v", pr.Warnings)
	}
	if len(pr.Surfaces) != 3 {
		t.Fatalf("surfaces = %d, want 3", len(pr.Surfaces))
	}
	if s := pr.Surfaces[0]; s.Type != types.PhaseFresnel || s.NormRadius != 1 ||
		len(s.PhaseCoefficients) != 2 || math.Abs(s.PhaseCoefficients[0]-0.02/4) > 1e-12 ||
		math.Abs(s.PhaseCoefficients[1]-(-0.001/16)) > 1e-12 || s.DiffractionOrder != 1 ||
		math.Abs(s.DesignWavelength-0.00055) > 1e-15 {
		t.Errorf("phase round trip = %+v", s)
	}
	if s := pr.Surfaces[1]; s.Type != types.Sphere || s.Holographic == nil ||
		math.Abs(s.Holographic.RefPt.Z-(-1e10)) > 1 || s.Holographic.RefVirtual ||
		math.Abs(s.Holographic.ObjPt.Z-5) > 1e-12 || !s.Holographic.ObjVirtual ||
		math.Abs(s.DesignWavelength-0.00055) > 1e-15 {
		t.Errorf("holographic round trip = %+v", s)
	}
	path := []int{1, 2, 3}
	origin := types.Vec3{Y: 1, Z: -10}
	srcTrace := traceForTest(t, in.Configs[0].Surfaces, nil, path, origin, 0.0005875618)
	rtTrace := traceForTest(t, pr.Surfaces, pr.GlassEntries, path, origin, 0.0005875618)
	assertSameTrace(t, "phase+holographic", srcTrace, rtTrace)
}

func TestWriteRayOpticsFieldsApertureAndWarnings(t *testing.T) {
	// Object-height fields with finite object_z and vignetting factors.
	in := testInput()
	in.Chief.Aperture = &types.ApertureConfig{FNumber: 4}
	in.Configs[0].Aperture = nil
	in.Configs[0].Fields = []types.FieldItem{
		{ID: 0, Height: 10, ObjectZ: -100, Weight: 1},
		{ID: 1, Height: 20, ObjectZ: -100, Weight: 0.5, Vignetting: &types.VignettingDef{
			DecenterX: 0.1, CompressionY: 0.2, Tangent: 0.02,
		}},
	}
	entries := []types.Glass{}
	gc := rayOpticsTestCatalog(entries)
	var warns []string
	out, err := WriteRayOptics(in, 0, gc, func(f string, a ...any) {
		warns = append(warns, fmt.Sprintf(f, a...))
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(warns, "\n"), "vignetting tangent") {
		t.Errorf("warnings = %v, want tangent drop", warns)
	}
	var raw struct {
		OpticalModel struct {
			Attributes struct {
				SeqModel struct {
					Attributes struct {
						Gaps []struct {
							Attributes struct {
								Thi float64 `json:"thi"`
							} `json:"attributes"`
						} `json:"gaps"`
					} `json:"attributes"`
				} `json:"seq_model"`
				OpticalSpec struct {
					Attributes struct {
						Pupil       map[string]any `json:"pupil"`
						FieldOfView map[string]any `json:"field_of_view"`
					} `json:"attributes"`
				} `json:"optical_spec"`
			} `json:"attributes"`
		} `json:"optical_model"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		t.Fatal(err)
	}
	if raw.OpticalModel.Attributes.SeqModel.Attributes.Gaps[0].Attributes.Thi != 100 {
		t.Errorf("object gap = %g, want 100", raw.OpticalModel.Attributes.SeqModel.Attributes.Gaps[0].Attributes.Thi)
	}
	pr, err := importer.ParseRayOptics(string(out))
	if err != nil {
		t.Fatal(err)
	}
	if pr.FNO != 4 {
		t.Errorf("FNO = %g, want 4", pr.FNO)
	}
	if len(pr.Fields) != 2 || pr.Fields[1].Height != 20 || pr.Fields[1].ObjectZ != -100 {
		t.Errorf("fields = %+v", pr.Fields)
	}
	if v := pr.Fields[1].Vignetting; v == nil || math.Abs(v.DecenterX-0.1) > 1e-12 || math.Abs(v.CompressionY-0.2) > 1e-12 {
		t.Errorf("vignetting = %+v, want decenterX 0.1 compressionY 0.2", v)
	}

	// Image-height field kind and mixed-type warning.
	in2 := testInput()
	in2.Chief.Aperture = &types.ApertureConfig{NumericalAperture: 0.2}
	in2.Configs[0].Aperture = nil
	in2.Configs[0].Fields = []types.FieldItem{
		{ID: 0, AngleDeg: 1, Weight: 1},
		{ID: 1, ImageHeight: 5, ImageHeightKind: "real", Weight: 1},
		{ID: 2, ImageHeight: 6, ImageHeightKind: "real", Weight: 1},
	}
	var warns2 []string
	out2, err := WriteRayOptics(in2, 0, nil, func(f string, a ...any) {
		warns2 = append(warns2, fmt.Sprintf(f, a...))
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(warns2, "\n"), "mixed field types") {
		t.Errorf("warnings = %v, want mixed field type warning", warns2)
	}
	pr2, err := importer.ParseRayOptics(string(out2))
	if err != nil {
		t.Fatal(err)
	}
	if pr2.NumericalAperture != 0.2 {
		t.Errorf("NA = %g, want 0.2", pr2.NumericalAperture)
	}
	if len(pr2.Fields) != 3 || pr2.Fields[1].ImageHeightKind != "real" || pr2.Fields[1].ImageHeight != 5 || pr2.Fields[2].ImageHeight != 6 {
		t.Errorf("image-height fields = %+v, want real heights 5 and 6", pr2.Fields)
	}
}
