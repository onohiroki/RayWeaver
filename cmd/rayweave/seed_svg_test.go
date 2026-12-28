package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/onohiroki/rayweaver/internal/svgmeta"
	"github.com/onohiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

func TestSweepSavePrefix(t *testing.T) {
	cases := []struct {
		name   string
		out    string
		tmpl   string
		global int
		want   string
	}{
		{name: "default", out: "/camp", tmpl: "", global: 7, want: "/camp/c7-s"},
		{name: "template", out: "/camp", tmpl: "c%d-s", global: 7, want: "/camp/c7-s"},
		{name: "svg", out: "/camp", tmpl: "c%d-s.svg", global: 7, want: "/camp/c7-s.svg"},
		{name: "no placeholder", out: "/camp", tmpl: "seed", global: 3, want: "/camp/seed3"},
		{name: "absolute", out: "/camp", tmpl: "/abs/c%d-s.svg", global: 2, want: "/abs/c2-s.svg"},
	}
	for _, c := range cases {
		if got := sweepSavePrefix(c.out, c.tmpl, c.global); got != c.want {
			t.Errorf("%s: sweepSavePrefix(%q, %q, %d) = %q, want %q", c.name, c.out, c.tmpl, c.global, got, c.want)
		}
	}
}

func TestSeedResultChunkAcceptsSVG(t *testing.T) {
	for _, name := range []string{"result-c1.yaml", "result-c2.yml", "result-c3.svg"} {
		if seedResultChunk.FindStringSubmatch(name) == nil {
			t.Errorf("seedResultChunk rejected %q", name)
		}
	}
	if seedResultChunk.FindStringSubmatch("result-c4.txt") != nil {
		t.Error("seedResultChunk accepted a non-document file")
	}
}

// TestReadSeedDocumentUnwrapsSVG checks the reader side of --save seed.svg:
// select consumes the embedded pipeline document, not the drawing.
func TestReadSeedDocumentUnwrapsSVG(t *testing.T) {
	doc := []byte("" +
		"metadata:\n" +
		"  tool:\n" +
		"    name: RayWeaver\n" +
		"    url: https://example.invalid\n" +
		"    schema_version: 1\n" +
		"configs:\n" +
		"  - id: wide\n" +
		"    surfaces:\n" +
		"      - {id: 1, type: sphere, radius: 50, thickness: 4, material: {nd: 1.5168, vd: 64.17}}\n" +
		"      - {id: 2, type: sphere, radius: -50, thickness: 10, material: AIR}\n")
	meta, err := svgmeta.EncodeMeta(doc, nil, svgmeta.PlotMeta{SchemaVersion: 1, RayweaveVersion: "test"})
	if err != nil {
		t.Fatalf("EncodeMeta: %v", err)
	}
	svg := []byte("<svg xmlns=\"http://www.w3.org/2000/svg\">" + meta + "</svg>")
	path := filepath.Join(t.TempDir(), "seed0.svg")
	if err := os.WriteFile(path, svg, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := readSeedDocument(path)
	if err != nil {
		t.Fatalf("readSeedDocument: %v", err)
	}
	if len(got.Configs) != 1 || got.Configs[0].ID != "wide" {
		t.Fatalf("readSeedDocument configs = %+v, want one wide config", got.Configs)
	}
}

// TestSeedSVGEmbedsDocument checks that a saved seed becomes an SVG container
// that carries the same pipeline document back to the next stage.
func TestSeedSVGEmbedsDocument(t *testing.T) {
	input := types.Input{
		Configs: []types.Config{{
			ID:     "wide",
			Active: true,
			Fields: []types.FieldItem{{ID: 0, AngleDeg: 0, Weight: 1}},
			Wavelengths: []types.WavelengthItem{
				{ID: 0, Value: 0.00058756, Weight: 1},
			},
			Surfaces: []types.Surface{
				{ID: 1, Type: types.Sphere, Curvature: 0.02, Thickness: 4, Material: types.Material{ND: 1.5168, VD: 64.17}, Diameter: 20},
				{ID: 2, Type: types.Sphere, Curvature: -0.02, Thickness: 20, Material: types.Material{}},
				{ID: 3, Type: types.Sphere, Thickness: 0, Material: types.Material{}, Diameter: 30},
			},
		}},
		Chief: &types.ChiefInput{
			Fields:              []types.FieldDef{{Angle: 0}},
			ReferenceSurface:    3,
			NumRays:             8,
			GridType:            types.GridPolar,
			ReferenceWavelength: 0.00058756,
		},
	}
	doc := []byte("metadata:\n  tool:\n    name: RayWeaver\nconfigs:\n  - id: wide\n")
	svg, err := seedSVG(doc, &input, nil, nil, "seed0.svg")
	if err != nil {
		t.Fatalf("seedSVG: %v", err)
	}
	if !strings.Contains(string(svg), "<svg") {
		t.Fatalf("seedSVG did not return an SVG container: %.80s", svg)
	}
	extracted, err := svgmeta.Extract(svg)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	var parsed types.Input
	if err := yaml.Unmarshal(extracted.YAML, &parsed); err != nil {
		t.Fatalf("embedded document is not YAML: %v", err)
	}
	if len(parsed.Configs) != 1 || parsed.Configs[0].ID != "wide" {
		t.Fatalf("embedded configs = %+v, want one wide config", parsed.Configs)
	}
}
