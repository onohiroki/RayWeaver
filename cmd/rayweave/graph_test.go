package main

import (
	"bytes"
	"flag"
	"fmt"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/hiroki/rayweaver/internal/clispec"
	"github.com/hiroki/rayweaver/internal/graph"
	"github.com/hiroki/rayweaver/internal/types"
)

// withCanonicalRayFan moves a test document's legacy chief_rays into the
// canonical analysis_results store so legacy fallbacks are not required.
func withCanonicalRayFan(t *testing.T, doc string) string {
	t.Helper()
	var out types.Output
	if err := yaml.Unmarshal([]byte(doc), &out); err != nil {
		t.Fatalf("unmarshal fixture: %v", err)
	}
	rays := out.ChiefRays
	out.ChiefRays = nil
	if len(rays) > 0 {
		cfg := ""
		if len(out.Configs) > 0 {
			cfg = out.Configs[0].ID
		}
		out.AnalysisResults = append(out.AnalysisResults, types.AnalysisResult{
			ID: "ray-fan", Kind: "ray-fan", Config: cfg, ChiefRays: rays,
		})
	}
	b, err := yaml.Marshal(out)
	if err != nil {
		t.Fatalf("marshal fixture: %v", err)
	}
	return string(b)
}

func TestApplyGraphDocumentTitle(t *testing.T) {
	g := &graph.Graph{Title: "Distortion", Subtitle: "config c0"}
	applyGraphDocumentTitle(g, nil, &types.Metadata{Title: "US2645157 triplet"})
	if g.Title != "Distortion" || g.Subtitle != "US2645157 triplet | config c0" {
		t.Errorf("graph heading = %q / %q", g.Title, g.Subtitle)
	}
	sh := &graph.Sheet{Title: "Aberration sheet"}
	applyGraphDocumentTitle(nil, sh, &types.Metadata{Title: "US2645157 triplet"})
	if sh.Title != "US2645157 triplet | Aberration sheet" {
		t.Errorf("sheet heading = %q", sh.Title)
	}
}

func TestRunGraphTransverseSVG(t *testing.T) {
	doc := `configs:
  - id: c0
    surfaces:
` + camSurfaceYAML + `chief:
  reference_wavelength: 0.00058756
chief_rays:
  - field_angle: 0
    ray_fan:
      meridional:
        - {px: 0, py: -1, ey: -0.001, long: -0.01}
        - {px: 0, py: 0, ey: 0, long: 0}
        - {px: 0, py: 1, ey: 0.001, long: 0.01}
`
	oldArgs := os.Args
	os.Args = []string{"rayweave", "graph", "transverse"}
	defer func() { os.Args = oldArgs }()

	out := captureStdout(t, func() { runGraph([]byte(withCanonicalRayFan(t, doc)), "transverse", nil) })
	for _, want := range []string{"<svg", "Transverse ray aberration", "<metadata", "<rw:document"} {
		if !bytes.Contains(out, []byte(want)) {
			t.Errorf("stdout SVG missing %q", want)
		}
	}
}

func TestRunGraphStdoutContract(t *testing.T) {
	doc := `configs:
  - id: c0
    surfaces:
` + camSurfaceYAML + `chief:
  reference_wavelength: 0.00058756
chief_rays:
  - field_angle: 0
    ray_fan:
      meridional:
        - {px: 0, py: -1, ey: -0.001, long: -0.01}
        - {px: 0, py: 0, ey: 0, long: 0}
        - {px: 0, py: 1, ey: 0.001, long: 0.01}
      sagittal:
        - {px: -1, py: 0, ex: -0.002, long: -0.02}
        - {px: 0, py: 0, ex: 0, long: 0}
        - {px: 1, py: 0, ex: 0.002, long: 0.02}
`
	oldArgs := os.Args
	defer func() { os.Args = oldArgs }()

	os.Args = []string{"rayweave", "graph", "transverse"}
	svgOut := captureStdout(t, func() { runGraph([]byte(withCanonicalRayFan(t, doc)), "transverse", nil) })
	if !bytes.HasPrefix(svgOut, []byte("<?xml")) || !bytes.Contains(svgOut, []byte("<rw:document")) {
		t.Errorf("stdout without -o is not the embedded SVG: %.80s", svgOut)
	}

	out := filepath.Join(t.TempDir(), "fan.svg")
	os.Args = []string{"rayweave", "graph", "transverse", "-o", out}
	yamlOut := captureStdout(t, func() { runGraph([]byte(withCanonicalRayFan(t, doc)), "transverse", nil) })
	if bytes.Contains(yamlOut, []byte("<svg")) {
		t.Error("stdout with -o still carries the drawing instead of YAML")
	}
	if !bytes.Contains(yamlOut, []byte("chief_rays:")) {
		t.Errorf("stdout YAML missing chief_rays: %.80s", yamlOut)
	}
	if _, err := os.Stat(out); err != nil {
		t.Errorf("output file: %v", err)
	}
}

func TestRunGraphAutoSpot(t *testing.T) {
	data, err := os.ReadFile("../../samples/us2645157-input.yaml")
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "spot.svg")
	oldArgs := os.Args
	os.Args = []string{"rayweave", "graph", "spot", "--compute", "-o", out}
	defer func() { os.Args = oldArgs }()

	yamlOut := captureStdout(t, func() { runGraph(data, "spot", nil) })
	for _, want := range []string{"analysis_results:", "kind: spot", "points:"} {
		if !bytes.Contains(yamlOut, []byte(want)) {
			t.Errorf("auto-spot stdout YAML missing %q", want)
		}
	}
	if _, err := os.Stat(out); err != nil {
		t.Errorf("output file: %v", err)
	}
}

func TestRunGraphAutoFan(t *testing.T) {
	data, err := os.ReadFile("../../samples/us2645157-input.yaml")
	if err != nil {
		t.Fatal(err)
	}
	oldArgs := os.Args
	os.Args = []string{"rayweave", "graph", "transverse", "--compute"}
	defer func() { os.Args = oldArgs }()

	svg := captureStdout(t, func() { runGraph(data, "transverse", nil) })
	if !bytes.Contains(svg, []byte("ray_fan")) {
		t.Error("auto-computed fan is not embedded in the stdout SVG")
	}
	if !bytes.Contains(svg, []byte("<rw:document")) {
		t.Error("stdout SVG is not document-embedded")
	}
}

func TestRunGraphAutoMTF(t *testing.T) {
	data, err := os.ReadFile("../../samples/us2645157-input.yaml")
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "mtf.png")
	oldArgs := os.Args
	os.Args = []string{"rayweave", "graph", "mtf", "--compute", "--fields", "0", "--artifacts", t.TempDir(), "-o", out}
	defer func() { os.Args = oldArgs }()

	captureStdout(t, func() { runGraph(data, "mtf", nil) })
	if _, err := os.Stat(out); err != nil {
		t.Errorf("auto-MTF output file: %v", err)
	}
}
func TestGraphFlagTableRejectsMultiConfig(t *testing.T) {
	fs := flag.NewFlagSet("graph", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	opts := clispec.Bind(clispec.Graph, fs)
	if err := opts.Parse([]string{"--multi-config"}); err == nil {
		t.Fatal("graph accepted --multi-config")
	}
}

func writeMTFFile(t *testing.T, dir, name string, field int, angle float64) string {
	t.Helper()
	body := fmt.Sprintf(`field_index: %d
field_angle: %g
wavelength: 0.00058756
mtf:
  sagittal:
    curve:
      - {frequency: 0, mtf: 1}
      - {frequency: 50, mtf: 0.5}
  tangential:
    curve:
      - {frequency: 0, mtf: 1}
      - {frequency: 50, mtf: 0.4}
`, field, angle)
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func psfOutputWithFiles(paths ...string) (rows []types.PSFResult) {
	for i, p := range paths {
		rows = append(rows, types.PSFResult{FieldIndex: i, OutputFile: p})
	}
	return rows
}

func TestLoadMTFFields(t *testing.T) {
	dir := t.TempDir()
	p0 := writeMTFFile(t, dir, "f0.yaml", 0, 0)
	p1 := writeMTFFile(t, dir, "f1.yaml", 1, 16)

	fields, err := loadMTFFields(psfOutputWithFiles(p0, p1), nil)
	if err != nil {
		t.Fatalf("loadMTFFields(auto): %v", err)
	}
	if len(fields) != 2 || fields[1].Index != 1 || fields[1].Angle != 16 {
		t.Fatalf("fields = %+v", fields)
	}

	filtered, err := filterMTFFields(fields, []int{1})
	if err != nil || len(filtered) != 1 || filtered[0].Index != 1 {
		t.Fatalf("filter = %+v, %v", filtered, err)
	}
	if _, err := filterMTFFields(fields, []int{9}); err == nil {
		t.Fatal("--fields 9 selected nothing but returned no error")
	}
}

func TestLoadMTFFieldsNeedsFiles(t *testing.T) {
	if _, err := loadMTFFields(psfOutputWithFiles(), nil); err == nil {
		t.Fatal("no MTF files was accepted")
	}
}

func TestFieldSamplingPlan(t *testing.T) {
	cases := []struct {
		n        int
		explicit bool
		count    int
		want     bool
		wantN    int
	}{
		{1, false, 11, false, 0},
		{2, false, 11, true, 11},
		{4, false, 11, true, 11},
		{10, false, 11, true, 11},
		{5, false, 11, true, 11},
		{11, false, 11, false, 0},
		{3, true, 12, true, 12},
		{8, true, 13, true, 13},
		{1, true, 11, true, 11},
		{3, true, 1, false, 0},
	}
	for _, c := range cases {
		got, gotN := fieldSamplingPlan(c.n, c.explicit, c.count)
		if got != c.want || gotN != c.wantN {
			t.Errorf("fieldSamplingPlan(%d,%v,%d) = %v,%d; want %v,%d", c.n, c.explicit, c.count, got, gotN, c.want, c.wantN)
		}
	}
}

func TestRunGraphSheet(t *testing.T) {
	data, err := os.ReadFile("../../samples/us2645157-input.yaml")
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "sheet.png")
	oldArgs := os.Args
	os.Args = []string{"rayweave", "graph", "sheet", "--compute", "-o", out}
	defer func() { os.Args = oldArgs }()

	yamlOut := captureStdout(t, func() { runGraph(data, "sheet", nil) })
	for _, want := range []string{"analysis_results:", "kind: spot", "chief_rays:", "ray_fan:"} {
		if !bytes.Contains(yamlOut, []byte(want)) {
			t.Errorf("sheet stdout YAML missing %q", want)
		}
	}
	f, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cfg, err := png.DecodeConfig(f)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Width != 1400 || cfg.Height != 990 {
		t.Errorf("sheet = %dx%d, want 1400x990", cfg.Width, cfg.Height)
	}
}

func TestRunGraphMTFFieldAxis(t *testing.T) {
	dir := t.TempDir()
	p0 := writeMTFFile(t, dir, "f0.yaml", 0, 0)
	p1 := writeMTFFile(t, dir, "f1.yaml", 1, 16)
	doc := `configs:
  - id: c0
    surfaces:
` + camSurfaceYAML + fmt.Sprintf(`analysis_results:
  - id: psf
    kind: psf
    config: c0
    psf_results:
      - {field_index: 0, output_file: %q}
      - {field_index: 1, output_file: %q}
`, p0, p1)

	oldArgs := os.Args
	os.Args = []string{"rayweave", "graph", "mtf",
		"--mtf-x-axis", "field-angle", "--frequencies", "10"}
	defer func() { os.Args = oldArgs }()

	svg := captureStdout(t, func() { runGraph([]byte(doc), "mtf", nil) })
	for _, want := range []string{"MTF vs field", "field angle", "10 c/mm"} {
		if !bytes.Contains(svg, []byte(want)) {
			t.Errorf("MTF field SVG missing %q", want)
		}
	}
}
