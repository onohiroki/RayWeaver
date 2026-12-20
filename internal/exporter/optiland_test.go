package exporter

import (
	"bytes"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/hiroki/rayweaver/internal/importer"
	"github.com/hiroki/rayweaver/internal/types"
)

func roundTripOptiland(t *testing.T, in *types.Input, idx int, w Warn) (*importer.ParseResult, []byte) {
	t.Helper()
	out, err := WriteOptiland(in, idx, nil, w)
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
	in.Configs[0].Surfaces[0].Reflect = true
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
	for _, want := range []string{"single system", "folded mirror", "decenter", "vignetting decenter/tangent", "Zernike"} {
		if !strings.Contains(joined, want) {
			t.Errorf("warnings missing %q:\n%s", want, joined)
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
		out, err := WriteOptiland(in, 0, nil, nil)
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
