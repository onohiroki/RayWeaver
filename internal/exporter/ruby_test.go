package exporter

import (
	"strings"
	"testing"
)

func TestWriteRubyShorthandAndPreservation(t *testing.T) {
	src := `metadata:
  tool: {name: RayWeaver, url: https://example.test, schema_version: 1}
glass_catalog:
  entries:
  - type: model
    name: SK18
    nd: 1.63854
    vd: 55.42
custom_section:
  text: "has #{interpolation} and #{$global}"
chief:
  pupil: {mode: aperture_stop, stop_surface: 2}
  fields:
  - {angle: 0.0, direction: [0, 1]}
configs:
- id: cfg1
  name: Nominal
  active: true
  fields:
  - {id: 0, angle_deg: 0.0, weight: 1.0}
  - {id: 1, angle_deg: 10.0, weight: 1.0}
  wavelengths:
  - {id: 0, value: 0.0005876, label: F, weight: 1.0}
  surfaces:
  - id: 1
    type: sphere
    radius: 10.0
    thickness: 2.0
    material: {nd: 1.63854, vd: 55.42}
    diameter: 8.0
  - id: 2
    type: sphere
    radius: -20.0
    thickness: 1.0
    material: AIR
  - id: 3
    type: sphere
    curvature: 0.05
    thickness: 40.0
    material: {key: N-BK7}
  merit:
    type: weighted_sum
    terms: [{kind: spot_rms, field: 0, wavelength: 0.0005876, weight: 1.0}]
`
	out, err := WriteRuby([]byte(src), nil)
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, want := range []string{
		"doc = document",
		`glass "SK18", nd: 1.63854, vd: 55.42`,
		`surface 1, 10.0, 2.0, { nd: 1.63854, vd: 55.42 }, 8.0`,
		`surface 2, -20.0, 1.0`,
		`surface curvature: 0.05, thickness: 40.0, material: "N-BK7"`,
		`field id: 0, angle_deg: 0.0, weight: 1.0`,
		`field angle_deg: 10.0, weight: 1.0`,
		`wavelength id: 0, value: 0.0005876, label: :F, weight: 1.0`,
		`doc[:custom_section] = {`,
		`\#{interpolation}`,
		`\#{$global}`,
		`cfg[:merit] = {`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("WriteRuby output missing %q\n--- output ---\n%s", want, s)
		}
	}
	if strings.Contains(s, "type: :sphere") {
		t.Errorf("sphere type should be omitted:\n%s", s)
	}
}

func TestWriteRubyNonIdentifierCatalogMaterial(t *testing.T) {
	src := `configs:
- id: cfg1
  surfaces:
  - id: 1
    type: sphere
    curvature: 0.02
    thickness: 4.0
    material: {key: N-BK7}
`
	out, err := WriteRuby([]byte(src), nil)
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if !strings.Contains(s, `material: "N-BK7"`) {
		t.Errorf("expected exact catalog key as a string, got:\n%s", s)
	}
	if strings.Contains(s, "doc[:metadata]") {
		t.Errorf("metadata absent from input must be removed from the default document:\n%s", s)
	}
	if !strings.Contains(s, `doc.root.delete("metadata")`) {
		t.Errorf("expected default metadata deletion, got:\n%s", s)
	}
}

func TestWriteRubyConfigSelection(t *testing.T) {
	src := `configs:
- id: cfg1
  fields: [{id: 0, angle_deg: 0.0, weight: 1.0}]
- id: cfg2
  fields: [{id: 0, angle_deg: 5.0, weight: 1.0}]
`
	out, err := WriteRuby([]byte(src), []int{1})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if strings.Contains(s, `"cfg1"`) {
		t.Errorf("unselected config cfg1 leaked into output:\n%s", s)
	}
	if !strings.Contains(s, `"cfg2"`) {
		t.Errorf("selected config cfg2 missing:\n%s", s)
	}
}

func TestWriteRubyEmptyConfigsPreserved(t *testing.T) {
	out, err := WriteRuby([]byte("configs: []\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "doc[:configs] = []") {
		t.Errorf("empty configs array was dropped:\n%s", out)
	}
}
