package exporter

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/importer"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

func roundTripOptiland(t *testing.T, in *types.Input, idx int, w Warn) (*importer.ParseResult, []byte) {
	t.Helper()
	out, err := WriteOptiland(in, []int{idx}, nil, w)
	if err != nil {
		t.Fatalf("optiland export failed: %v", err)
	}
	pr, err := importer.ParseOptiland(string(out))
	if err != nil {
		t.Fatalf("optiland re-import failed: %v\n--- output ---\n%s", err, out)
	}
	return pr, out
}

// TestWriteOptilandRoundTrip checks the core inverse mapping: standard
// surfaces, conic, clear diameters, fields/wavelengths, stop and aperture.
func TestWriteOptilandRoundTrip(t *testing.T) {
	in := testInput()
	in.Chief.Aperture = &types.ApertureConfig{EntrancePupilDiameter: 8}
	in.Configs[0].Surfaces[0].Conic = -0.5
	in.Configs[0].Surfaces[1].Type = types.AspherePolynomial
	in.Configs[0].Surfaces[1].Conic = -0.25
	in.Configs[0].Surfaces[1].Coefficients = []float64{1e-5, 2e-8}

	pr, out := roundTripOptiland(t, in, 0, nil)
	// Plane radii/object distance are emitted as Python Infinity tokens, not
	// as quoted sentinel strings, and the finite JSON stays standard.
	if bytes.Contains(out, []byte("__RAYWEAVE_OPTILAND")) {
		t.Error("output still contains a non-finite sentinel")
	}
	if !bytes.Contains(out, []byte("Infinity")) {
		t.Error("output has no bare Infinity token for the plane/object plane")
	}
	if bytes.Contains(out, []byte(`"Infinity"`)) {
		t.Error("Infinity must not be quoted")
	}
	if len(pr.Surfaces) != len(in.Configs[0].Surfaces) {
		t.Fatalf("surface count = %d, want %d", len(pr.Surfaces), len(in.Configs[0].Surfaces))
	}
	for i := range in.Configs[0].Surfaces {
		want := in.Configs[0].Surfaces[i]
		got := pr.Surfaces[i]
		if math.Abs(got.Curvature-want.Curvature) > 1e-9 {
			t.Errorf("surface %d curvature = %g, want %g", i, got.Curvature, want.Curvature)
		}
		if math.Abs(got.Thickness-want.Thickness) > 1e-9 {
			t.Errorf("surface %d thickness = %g, want %g", i, got.Thickness, want.Thickness)
		}
		if math.Abs(got.Conic-want.Conic) > 1e-9 {
			t.Errorf("surface %d conic = %g, want %g", i, got.Conic, want.Conic)
		}
		if math.Abs(got.Diameter-want.Diameter) > 1e-9 {
			t.Errorf("surface %d diameter = %g, want %g", i, got.Diameter, want.Diameter)
		}
		if len(got.Coefficients) != len(want.Coefficients) {
			t.Errorf("surface %d coefficients = %v, want %v", i, got.Coefficients, want.Coefficients)
			continue
		}
		for j := range want.Coefficients {
			if got.Coefficients[j] != want.Coefficients[j] {
				t.Errorf("surface %d coefficient %d = %g, want %g", i, j, got.Coefficients[j], want.Coefficients[j])
			}
		}
		if want.Material.HasKey() && got.Material.Key != want.Material.Key {
			t.Errorf("surface %d material = %q, want %q", i, got.Material.Key, want.Material.Key)
		}
	}
	if pr.StopSurface != 2 {
		t.Errorf("stop = %d, want 2", pr.StopSurface)
	}
	if pr.EntrancePupilDiameter != 8 {
		t.Errorf("EPD = %g, want 8", pr.EntrancePupilDiameter)
	}
	if len(pr.Fields) != 2 || pr.Fields[1].AngleDeg != 10 || pr.Fields[1].Weight != 1 {
		t.Errorf("fields = %+v, want angles 0/10", pr.Fields)
	}
	if len(pr.Wavelengths) != 2 ||
		math.Abs(pr.Wavelengths[0].Value-0.00058756) > 1e-12 ||
		math.Abs(pr.Wavelengths[1].Value-0.00048613) > 1e-12 ||
		pr.Wavelengths[1].Weight != 0.5 ||
		pr.ReferenceWavelengthIdx != 0 {
		t.Errorf("wavelengths = %+v (primary %d), want 587.56/486.13 nm, weight 0.5, primary 0", pr.Wavelengths, pr.ReferenceWavelengthIdx)
	}
}

// TestWriteOptilandSurfaceTypes round-trips OddAsphere, ThinLensInteractionModel
// and PhaseInteractionModel (radial phase) including a multi-config export.
func TestWriteOptilandSurfaceTypes(t *testing.T) {
	cfg := types.Config{
		ID: "config1",
		Surfaces: []types.Surface{
			{ID: 1, Type: types.RadialPolynomial, Curvature: 0.1, Conic: -0.5,
				Coefficients: []float64{0, 0, 0.001, 1e-5}, Thickness: 10, Diameter: 10},
			{ID: 2, Type: types.ThinLens, FocalLength: 5, ThinLensKind: types.ThinLensKindOptiland,
				Thickness: 10, Diameter: 10},
			{ID: 3, Type: types.PhaseFresnel, PhaseCoefficients: []float64{0.01, -0.0002},
				NormRadius: 1, Thickness: 10, Diameter: 10},
			{ID: 4, Type: types.Sphere},
		},
		Fields:      []types.FieldItem{{ID: 0, AngleDeg: 0, Weight: 1}},
		Wavelengths: []types.WavelengthItem{{ID: 0, Value: 0.00058756, Weight: 1}},
		Aperture:    &types.ApertureConfig{EntrancePupilDiameter: 8},
	}
	in := &types.Input{Configs: []types.Config{cfg}, Chief: &types.ChiefInput{
		Pupil:               &types.PupilConfig{Mode: types.PupilModeApertureStop, StopSurface: 1},
		ReferenceWavelength: 0.00058756,
	}}
	var warns []string
	out, err := WriteOptiland(in, []int{0}, nil, func(f string, a ...any) {
		warns = append(warns, fmt.Sprintf(f, a...))
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(warns) != 0 {
		t.Errorf("export warnings = %v, want none", warns)
	}
	for _, want := range []string{`"OddAsphere"`, `"ThinLensInteractionModel"`, `"PhaseInteractionModel"`, `"phase_type": "radial"`} {
		if !bytes.Contains(out, []byte(want)) {
			t.Errorf("output missing %s:\n%s", want, out)
		}
	}
	pr, err := importer.ParseOptiland(string(out))
	if err != nil {
		t.Fatalf("re-import failed: %v\n%s", err, out)
	}
	if len(pr.Warnings) != 0 {
		t.Errorf("re-import warnings = %v", pr.Warnings)
	}
	if len(pr.Surfaces) != 4 {
		t.Fatalf("surfaces = %d, want 4", len(pr.Surfaces))
	}
	if s := pr.Surfaces[0]; s.Type != types.RadialPolynomial || s.Curvature != 0.1 || s.Conic != -0.5 ||
		len(s.Coefficients) != 4 || s.Coefficients[2] != 0.001 || s.Coefficients[3] != 1e-5 {
		t.Errorf("odd asphere round trip = %+v", s)
	}
	if s := pr.Surfaces[1]; s.Type != types.ThinLens || s.FocalLength != 5 || s.ThinLensKind != types.ThinLensKindOptiland {
		t.Errorf("thin lens round trip = %+v", s)
	}
	if s := pr.Surfaces[2]; s.Type != types.PhaseFresnel || s.NormRadius != 1 ||
		len(s.PhaseCoefficients) != 2 || s.PhaseCoefficients[0] != 0.01 || s.PhaseCoefficients[1] != -0.0002 {
		t.Errorf("phase round trip = %+v", s)
	}
	path := []int{1, 2, 3, 4}
	origin := types.Vec3{Y: 1, Z: -10}
	srcTrace := traceForTest(t, in.Configs[0].Surfaces, nil, path, origin, 0.0005875618)
	rtTrace := traceForTest(t, pr.Surfaces, pr.GlassEntries, path, origin, 0.0005875618)
	assertSameTrace(t, "optiland surface types", srcTrace, rtTrace)

	// MultiConfiguration export: a second config with different thicknesses
	// retains the new surface kinds alongside the first.
	cfg2 := cfg
	cfg2.ID = "config2"
	cfg2.Surfaces = append([]types.Surface(nil), cfg.Surfaces...)
	cfg2.Surfaces[1].Thickness = 12
	in.Configs = append(in.Configs, cfg2)
	multi, err := WriteOptiland(in, []int{0, 1}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	pm, err := importer.ParseOptiland(string(multi))
	if err != nil {
		t.Fatalf("multi re-import failed: %v\n%s", err, multi)
	}
	if len(pm.ConfigSurfaces) != 1 {
		t.Fatalf("multi extra configs = %d, want 1", len(pm.ConfigSurfaces))
	}
	second := pm.ConfigSurfaces[2]
	if len(second) != 4 || second[0].Type != types.RadialPolynomial ||
		second[1].Type != types.ThinLens || second[1].Thickness != 12 ||
		second[2].Type != types.PhaseFresnel {
		t.Errorf("multi-config surfaces = %+v, want radial/thin/phrase in config2", second)
	}
}

// TestWriteOptilandMaterials checks the AbbeMaterial and IdealMaterial
// encodings and the constant-dispersion catalog entry round-trip.
func TestWriteOptilandMaterials(t *testing.T) {
	in := testInput()
	in.Configs[0].Surfaces[0].Material = types.Material{ND: 1.7, VD: 30}
	// HasModel but no Abbe number: exported as IdealMaterial with a warning.
	in.Configs[0].Surfaces[2].Material = types.Material{ND: 1.8}

	var warns []string
	collect := func(f string, a ...any) { warns = append(warns, fmt.Sprintf(f, a...)) }
	pr, out := roundTripOptiland(t, in, 0, collect)
	if !bytes.Contains(out, []byte(`"type": "AbbeMaterial"`)) {
		t.Errorf("output missing AbbeMaterial:\n%s", out)
	}
	if !bytes.Contains(out, []byte(`"type": "IdealMaterial"`)) {
		t.Errorf("output missing IdealMaterial:\n%s", out)
	}
	if !strings.Contains(strings.Join(warns, "\n"), "without an Abbe number") {
		t.Errorf("warnings = %v, want a model-glass-without-Abbe warning", warns)
	}
	if got := pr.Surfaces[0].Material; got.ND != 1.7 || got.VD != 30 {
		t.Errorf("Abbe material roundtrip = %+v, want 1.7/30", got)
	}
	// 1.8 has no Abbe number, so the importer represents it as a constant
	// index catalog glass with the exact index.
	key := pr.Surfaces[2].Material.Key
	if key != "OPTILAND_IDEAL_1.8" {
		t.Fatalf("ideal material key = %q, want OPTILAND_IDEAL_1.8", key)
	}
	found := false
	for _, g := range pr.GlassEntries {
		if g.Label == key && g.DispersionFormula == types.Constant && g.ND == 1.8 {
			found = true
		}
	}
	if !found {
		t.Errorf("constant index glass %q missing from %+v", key, pr.GlassEntries)
	}
}

// TestWriteOptilandObjectHeightAndWarnings exercises the object-height field
// write-back plus the warning paths for unsupported features and multi-config.
func TestWriteOptilandObjectHeightAndWarnings(t *testing.T) {
	in := testInput()
	cfg2 := in.Configs[0]
	cfg2.ID = "config2"
	in.Configs = append(in.Configs, cfg2)
	in.Configs[0].Fields = []types.FieldItem{
		{ID: 0, AngleDeg: 0, Weight: 1},
		{ID: 1, Height: 10, ObjectZ: -100, Weight: 1, Vignetting: &types.VignettingDef{CompressionX: 0.2, DecenterX: 0.1}},
	}
	in.Configs[0].Surfaces[0].Decenter = []types.DecenterStep{{Tilt: types.Vec3{Y: 5}}}
	in.Configs[0].Surfaces[1].Type = types.AsphereZernike

	var warns []string
	collect := func(f string, a ...any) { warns = append(warns, fmt.Sprintf(f, a...)) }
	pr, out := roundTripOptiland(t, in, 0, collect)
	if !bytes.Contains(out, []byte(`"field_type": "ObjectHeightField"`)) {
		t.Errorf("output field definition is not ObjectHeightField:\n%s", out)
	}
	if !bytes.Contains(out, []byte(`"z": -100`)) {
		t.Errorf("object surface z is not -100:\n%s", out)
	}
	if len(pr.Fields) != 2 || pr.Fields[1].Height != 10 || pr.Fields[1].ObjectZ != -100 {
		t.Errorf("object-height fields = %+v, want height 10 at object_z -100", pr.Fields)
	}
	// The exported EvenAsphere writes r^2 = 0, which the importer accepts
	// without reporting an unrepresentable-term warning.
	if strings.Contains(strings.Join(pr.Warnings, "\n"), "r^2") {
		t.Errorf("unexpected r^2 warning: %v", pr.Warnings)
	}
	joined := strings.Join(warns, "\n")
	for _, want := range []string{"vignetting decenter/tangent", "Zernike"} {
		if !strings.Contains(joined, want) {
			t.Errorf("warnings missing %q:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "decenter is not exported") {
		t.Errorf("decenter must now be exported, warnings = %v", warns)
	}
	// The surface0 decenter (tilt 5 deg about Y) must survive the round trip.
	if len(pr.Surfaces[0].Decenter) != 1 || math.Abs(pr.Surfaces[0].Decenter[0].Tilt.Y-5) > 1e-9 {
		t.Errorf("surface 1 decenter = %+v, want tilt.y=5 deg", pr.Surfaces[0].Decenter)
	}
}

// TestWriteOptilandDecenterRoundTrip checks Optiland's absolute cs convention:
// RayWeaver degree decenter/tilt values become radians in geometry.cs and
// re-import as the same decenter steps. Multi-axis rotations must reproduce
// the same absolute transform even though the Euler order differs.
func TestWriteOptilandDecenterRoundTrip(t *testing.T) {
	readCS := func(t *testing.T, out []byte, surface int) map[string]float64 {
		t.Helper()
		// Optiland writes non-finite radii as bare Infinity tokens; the poses
		// read here are finite, so substitute 0 for the others before parsing.
		clean := strings.ReplaceAll(string(out), "-Infinity", "0")
		clean = strings.ReplaceAll(clean, "Infinity", "0")
		var doc map[string]any
		if err := json.Unmarshal([]byte(clean), &doc); err != nil {
			t.Fatal(err)
		}
		group := doc["surface_group"].(map[string]any)["surfaces"].([]any)
		cs := group[surface].(map[string]any)["geometry"].(map[string]any)["cs"].(map[string]any)
		got := map[string]float64{}
		for _, k := range []string{"x", "y", "z", "rx", "ry", "rz"} {
			got[k] = cs[k].(float64)
		}
		return got
	}

	in := testInput()
	in.Configs[0].Surfaces[0].Decenter = []types.DecenterStep{{
		Shift: types.Vec3{Y: 1.0},
		Tilt:  types.Vec3{X: 5.0},
	}}
	pr, out := roundTripOptiland(t, in, 0, nil)
	cs := readCS(t, out, 1)
	if math.Abs(cs["y"]-1.0) > 1e-12 || math.Abs(cs["z"]) > 1e-12 {
		t.Errorf("cs y/z = %g/%g, want 1/0", cs["y"], cs["z"])
	}
	if math.Abs(cs["rx"]-5*math.Pi/180) > 1e-12 || math.Abs(cs["ry"]) > 1e-12 || math.Abs(cs["rz"]) > 1e-12 {
		t.Errorf("cs rx/ry/rz = %g/%g/%g, want 5deg/0/0 rad", cs["rx"], cs["ry"], cs["rz"])
	}
	steps := pr.Surfaces[0].Decenter
	if len(steps) != 1 || steps[0].Shift.Y != 1 || math.Abs(steps[0].Tilt.X-5) > 1e-9 {
		t.Errorf("round-trip decenter = %+v, want shift.y=1 tilt.x=5", steps)
	}

	// Multi-axis: compare the absolute transforms before and after.
	in = testInput()
	in.Configs[0].Surfaces[0].Decenter = []types.DecenterStep{{
		Shift: types.Vec3{X: 0.5, Y: -1.5, Z: 2.0},
		Tilt:  types.Vec3{X: 10, Y: -20, Z: 30},
	}}
	orig := append([]types.Surface(nil), in.Configs[0].Surfaces...)
	surface.Precompute(orig)
	pr, _ = roundTripOptiland(t, in, 0, nil)
	surface.Precompute(pr.Surfaces)
	for i := 0; i < 4; i++ {
		for j := 0; j < 4; j++ {
			if math.Abs(orig[0].LocalToGlobal[i][j]-pr.Surfaces[0].LocalToGlobal[i][j]) > 1e-9 {
				t.Errorf("multi-axis transform [%d][%d] = %g, want %g", i, j, pr.Surfaces[0].LocalToGlobal[i][j], orig[0].LocalToGlobal[i][j])
			}
		}
	}
}

// TestWriteOptilandApertures checks the three system aperture encodings.
func TestWriteOptilandApertures(t *testing.T) {
	cases := []struct {
		a      types.ApertureConfig
		outSub string
	}{
		{types.ApertureConfig{EntrancePupilDiameter: 7}, `"type": "EPD"`},
		{types.ApertureConfig{FNumber: 2.8}, `"type": "imageFNO"`},
		{types.ApertureConfig{NumericalAperture: 0.133}, `"type": "objectNA"`},
	}
	for _, c := range cases {
		in := testInput()
		a := c.a
		in.Chief.Aperture = &a
		out, err := WriteOptiland(in, []int{0}, nil, nil)
		if err != nil {
			t.Fatalf("%+v: %v", c.a, err)
		}
		if !bytes.Contains(out, []byte(c.outSub)) {
			t.Errorf("aperture %+v: output missing %s", c.a, c.outSub)
		}
		if _, err := importer.ParseOptiland(string(out)); err != nil {
			t.Errorf("aperture %+v re-import failed: %v", c.a, err)
		}
	}
}

// TestWriteOptilandFoldedMirror exports a RayWeaver fold mirror as an
// Optiland is_reflective surface and checks that its absolute pose (with the
// fold step in the local transform) is preserved on re-import.
func TestWriteOptilandFoldedMirror(t *testing.T) {
	in := testInput()
	in.Configs[0].Surfaces[0].Reflect = true
	in.Configs[0].Surfaces[0].Decenter = []types.DecenterStep{
		{Tilt: types.Vec3{Y: 180}, Scope: types.ScopeBoth},
	}
	orig := append([]types.Surface(nil), in.Configs[0].Surfaces...)
	surface.Precompute(orig)
	pr, out := roundTripOptiland(t, in, 0, nil)
	if !bytes.Contains(out, []byte(`"is_reflective": true`)) {
		t.Errorf("output has no is_reflective mirror:\n%s", out)
	}
	if !pr.Surfaces[0].Reflect {
		t.Fatal("re-imported first surface is not reflective")
	}
	steps := pr.Surfaces[0].Decenter
	if len(steps) == 0 || steps[len(steps)-1] != (types.DecenterStep{Tilt: types.Vec3{Y: 180}, Scope: types.ScopeBoth}) {
		t.Errorf("re-imported mirror decenter = %+v, want fold step", steps)
	}
	surface.Precompute(pr.Surfaces)
	for i := range orig {
		for r := 0; r < 4; r++ {
			for c := 0; c < 4; c++ {
				if math.Abs(orig[i].LocalToGlobal[r][c]-pr.Surfaces[i].LocalToGlobal[r][c]) > 1e-9 {
					t.Errorf("surface %d pose[%d][%d] = %g, want %g", i+1, r, c, pr.Surfaces[i].LocalToGlobal[r][c], orig[i].LocalToGlobal[r][c])
				}
			}
		}
	}
}

// TestWriteOptilandMultiConfig checks that several RayWeaver configs become
// an Optiland MultiConfiguration document and round-trip back to per-config
// surfaces, fields and wavelengths.
func TestWriteOptilandMultiConfig(t *testing.T) {
	in := testInput()
	cfg2 := in.Configs[0]
	cfg2.ID, cfg2.Name = "config2", "Config2"
	cfg2.Surfaces = append([]types.Surface(nil), in.Configs[0].Surfaces...)
	cfg2.Surfaces[0].Thickness = 6.5
	cfg2.Fields = []types.FieldItem{{ID: 0, AngleDeg: 0, Weight: 1}, {ID: 1, AngleDeg: 3, Weight: 1}}
	cfg2.Wavelengths = []types.WavelengthItem{
		{ID: 0, Value: 0.00058756, Weight: 1},
		{ID: 1, Value: 0.00055, Weight: 1},
	}
	in.Configs = append(in.Configs, cfg2)

	out, err := WriteOptiland(in, []int{0, 1}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(out, []byte(`"configurations"`)) || !bytes.Contains(out, []byte(`"links": []`)) {
		t.Fatalf("multi-config output missing configurations/links:\n%s", out)
	}
	pr, err := importer.ParseOptiland(string(out))
	if err != nil {
		t.Fatalf("multi-config re-import failed: %v", err)
	}
	if len(pr.ConfigSurfaces) != 1 {
		t.Fatalf("re-imported extra configs = %d, want 1", len(pr.ConfigSurfaces))
	}
	if got := pr.ConfigSurfaces[2][0].Thickness; got != 6.5 {
		t.Errorf("config 2 thickness = %g, want 6.5", got)
	}
	if fs := importer.ConfigFields(pr, 2); len(fs) != 2 || fs[1].AngleDeg != 3 {
		t.Errorf("config 2 fields = %+v, want 2 fields with angle 3", fs)
	}
	if ws := importer.ConfigWavelengths(pr, 2); len(ws) != 2 || ws[1].Value != 0.00055 {
		t.Errorf("config 2 wavelengths = %+v, want 0.58756um and 0.55um", ws)
	}
	// Selecting a single config writes a plain Optic document, not a wrapper.
	single, err := WriteOptiland(in, []int{1}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(single, []byte(`"configurations"`)) {
		t.Errorf("single-config export unexpectedly contains configurations")
	}
}

// TestWriteOptilandInlineMaterials checks that tabulated and analytic catalog
// glasses export as self-contained DataMaterial and survive re-import.
func TestWriteOptilandInlineMaterials(t *testing.T) {
	in := testInput()
	entries := []types.Glass{
		{Type: types.GlassTypeCatalog, Key: "TestSell", Name: "TestSell", DispersionFormula: types.Sellmeier1,
			Coefficients: []float64{1.03961212, 0.00600069867, 0.231792344, 0.0200179144, 1.01046945, 103.560653}},
		{Type: types.GlassTypeCatalog, Key: "TestCau", Name: "TestCau", DispersionFormula: types.Cauchy,
			Coefficients: []float64{1.5, 0.01, 0.001}},
		{Type: types.GlassTypeTabulated, Label: "TestTab", Name: "TestTab", RefractiveIndices: types.RefractiveIndexTable{
			{Wavelength: 0.0004, Value: 1.60}, {Wavelength: 0.0005, Value: 1.58}, {Wavelength: 0.0006, Value: 1.57},
		}},
		{Type: types.GlassTypeCatalog, Key: "TestHart", Name: "TestHart", DispersionFormula: types.Hartmann,
			Coefficients: []float64{1.5, 0.01, 0.1}},
	}
	in.GlassCatalog = &types.GlassCatalog{Entries: entries}
	in.Configs[0].Surfaces[0].Material = types.Material{Key: "TestSell"}
	in.Configs[0].Surfaces[1].Material = types.Material{Key: "TestCau"}
	in.Configs[0].Surfaces[2].Material = types.Material{Key: "TestTab"}
	in.Configs[0].Surfaces[3].Material = types.Material{Key: "TestHart"}
	gc := glass.NewCatalog()
	for _, g := range entries {
		gc.Add(g)
	}
	var warns []string
	collect := func(f string, a ...any) { warns = append(warns, fmt.Sprintf(f, a...)) }
	out, err := WriteOptiland(in, []int{0}, gc, collect)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(out, []byte(`"type": "DataMaterial"`)) {
		t.Errorf("output has no DataMaterial:\n%s", out)
	}
	if !bytes.Contains(out, []byte(`"formula": "formula 2"`)) || !bytes.Contains(out, []byte(`"formula": "formula 5"`)) {
		t.Errorf("expected Sellmeier/Cauchy formula encodings in output")
	}
	pr, err := importer.ParseOptiland(string(out))
	if err != nil {
		t.Fatalf("re-import failed: %v", err)
	}
	find := func(label string) *types.Glass {
		for i := range pr.GlassEntries {
			if pr.GlassEntries[i].Label == label {
				return &pr.GlassEntries[i]
			}
		}
		return nil
	}
	sell := find("TestSell")
	if sell == nil || sell.DispersionFormula != types.Sellmeier1 {
		t.Fatalf("TestSell = %+v, want sellmeier_1", sell)
	}
	if n, err := glass.CalcRefractiveIndex(sell, 0.0005876); err != nil || math.Abs(n-1.5168) > 1e-4 {
		t.Errorf("TestSell n(0.5876) = %g (%v), want ~1.5168", n, err)
	}
	cau := find("TestCau")
	if cau == nil || cau.DispersionFormula != types.Cauchy {
		t.Fatalf("TestCau = %+v, want cauchy", cau)
	}
	if n, err := glass.CalcRefractiveIndex(cau, 0.0005876); err != nil || math.Abs(n-1.53735080) > 1e-5 {
		t.Errorf("TestCau n(0.5876) = %g (%v), want ~1.53735", n, err)
	}
	tab := find("TestTab")
	if tab == nil || tab.Type != types.GlassTypeTabulated || len(tab.RefractiveIndices) != 3 {
		t.Fatalf("TestTab = %+v, want tabulated", tab)
	}
	if n, err := glass.CalcRefractiveIndex(tab, 0.00055); err != nil || math.Abs(n-1.5740625) > 1e-6 {
		t.Errorf("TestTab n(0.55um) = %g (%v), want 1.5740625", n, err)
	}
	// The Hartmann formula has no exact Optiland mapping; it falls back to a
	// sampled table with a warning.
	if len(warns) == 0 || !strings.Contains(strings.Join(warns, "\n"), "tabulated DataMaterial") {
		t.Errorf("warnings = %v, want a tabulated-fallback warning", warns)
	}
}

// TestWriteOptilandFieldKindAndStopSize checks image_height_kind preservation
// and the float_by_stop_size aperture fallback when no chief.aperture exists.
func TestWriteOptilandFieldKindAndStopSize(t *testing.T) {
	// Real image height fields keep their kind.
	in := testInput()
	in.Configs[0].Fields = []types.FieldItem{
		{ID: 0, ImageHeight: 5, ImageHeightKind: "real", Weight: 1},
		{ID: 1, ImageHeight: 10, ImageHeightKind: "real", Weight: 1},
	}
	out, err := WriteOptiland(in, []int{0}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(out, []byte(`"field_type": "RealImageHeightField"`)) {
		t.Errorf("output does not use RealImageHeightField:\n%s", out)
	}
	pr, err := importer.ParseOptiland(string(out))
	if err != nil {
		t.Fatal(err)
	}
	if len(pr.Fields) != 2 || pr.Fields[0].ImageHeightKind != "real" || pr.Fields[1].ImageHeight != 10 {
		t.Errorf("real image-height roundtrip = %+v", pr.Fields)
	}

	// Paraxial/empty kinds keep the historical ParaxialImageHeightField.
	in.Configs[0].Fields = []types.FieldItem{
		{ID: 0, ImageHeight: 5, Weight: 1},
		{ID: 1, ImageHeight: 10, ImageHeightKind: "paraxial", Weight: 1},
	}
	out, err = WriteOptiland(in, []int{0}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(out, []byte(`"field_type": "ParaxialImageHeightField"`)) {
		t.Errorf("output does not use ParaxialImageHeightField")
	}
	pr, err = importer.ParseOptiland(string(out))
	if err != nil {
		t.Fatal(err)
	}
	if pr.Fields[0].ImageHeightKind != "paraxial" {
		t.Errorf("paraxial kind = %q, want paraxial", pr.Fields[0].ImageHeightKind)
	}

	// No chief.aperture: the fixed stop diameter is exported as
	// float_by_stop_size so the stop-size aperture survives a round trip.
	in = testInput()
	if in.Chief.Aperture != nil {
		t.Fatal("testInput unexpectedly has a chief aperture")
	}
	out, err = WriteOptiland(in, []int{0}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(out, []byte(`"type": "float_by_stop_size"`)) {
		t.Errorf("output missing float_by_stop_size aperture:\n%s", out)
	}
	pr, err = importer.ParseOptiland(string(out))
	if err != nil {
		t.Fatal(err)
	}
	if len(pr.Warnings) != 0 {
		t.Errorf("warnings = %v, want none", pr.Warnings)
	}
	if pr.StopSurface != 2 {
		t.Errorf("stop = %d, want 2", pr.StopSurface)
	}
	if d := pr.Surfaces[1].Diameter; d != 20 {
		t.Errorf("stop diameter = %g, want 20", d)
	}
}
