package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/onohiroki/rayweaver/internal/graph"
	"github.com/onohiroki/rayweaver/internal/types"
)

func writeMinimalPSFFile(t *testing.T, dir, name string, index int, angle float64, strehl float64) string {
	t.Helper()
	path := filepath.Join(dir, name)
	doc := fmt.Sprintf(`field_index: %d
field_angle: %g
wavelength: 0.00058756
polarization: RCP
strehl_ratio: %g
fwhm: [0.003, 0.003]
airy_radius: 0.004
peak: [0.02, 0, 0]
grid:
  nx: 2
  ny: 2
  x0: -0.001
  y0: -0.001
  dx: 0.001
  dy: 0.001
intensity: [0, 0.25, 0.5, 1]
`, index, angle, strehl)
	if err := os.WriteFile(path, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRunGraphPSFWithFiles(t *testing.T) {
	dir := t.TempDir()
	f0 := writeMinimalPSFFile(t, dir, "f0.yaml", 0, 0, 0.96)
	f1 := writeMinimalPSFFile(t, dir, "f1.yaml", 2, 24, 0.17)
	doc := `configs:
  - id: c0
    surfaces:
` + camSurfaceYAML + fmt.Sprintf(`analysis_results:
  - id: psf
    kind: psf
    config: c0
    psf_results:
      - {field_index: 0, field_angle: 0, output_file: %q}
      - {field_index: 2, field_angle: 24, output_file: %q}
`, f0, f1)
	out := filepath.Join(dir, "psf.svg")
	oldArgs := os.Args
	os.Args = []string{"rayweave", "graph", "psf", "-o", out}
	defer func() { os.Args = oldArgs }()

	yamlOut := captureStdout(t, func() { runGraph([]byte(doc), "psf", nil) })
	if !bytes.Contains(yamlOut, []byte("configs:")) {
		t.Errorf("graph psf stdout YAML missing document: %s", yamlOut)
	}
	svgData, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	svg := string(svgData)
	for _, want := range []string{"Point spread functions", "normalized intensity", "Field 3: 24.0 deg", "Field 1: 0 deg"} {
		if !strings.Contains(svg, want) {
			t.Errorf("PSF SVG missing %q", want)
		}
	}
	if a, b := strings.Index(svg, "Field 3: 24.0 deg"), strings.Index(svg, "Field 1: 0 deg"); a < 0 || b < 0 || a > b {
		t.Errorf("PSF panels not ordered largest field first: Field3=%d Field1=%d", a, b)
	}
}

func TestAttachPSFImageHeightsMatchesAngle(t *testing.T) {
	output := types.Output{
		ChiefRays: []types.ChiefRayResult{
			{FieldAngle: 0, ImageHeight: types.Vec3{Y: 0}},
			{FieldAngle: 16, ImageHeight: types.Vec3{Y: 7}},
			{FieldAngle: 24, ImageHeight: types.Vec3{Y: 11}},
		},
	}
	fields := []graph.PSFField{
		{Index: 1, Angle: 24},
		{Index: 0, Angle: 16},
	}
	got := attachPSFImageHeights(fields, output, 0)
	if got[0].Index != 2 || !got[0].HasImageHeight || got[0].ImageHeightMM != 11 {
		t.Errorf("24 deg field = %+v, want index 2 and height 11", got[0])
	}
	if got[1].Index != 1 || !got[1].HasImageHeight || got[1].ImageHeightMM != 7 {
		t.Errorf("16 deg field = %+v, want index 1 and height 7", got[1])
	}
}

func TestRunGraphPSFProfile(t *testing.T) {
	dir := t.TempDir()
	f0 := writeMinimalPSFFile(t, dir, "f0.yaml", 0, 0, 0.96)
	f1 := writeMinimalPSFFile(t, dir, "f1.yaml", 2, 24, 0.17)
	doc := `configs:
  - id: c0
    surfaces:
` + camSurfaceYAML + fmt.Sprintf(`analysis_results:
  - id: psf
    kind: psf
    config: c0
    psf_results:
      - {field_index: 0, field_angle: 0, output_file: %q}
      - {field_index: 2, field_angle: 24, output_file: %q}
`, f0, f1)
	out := filepath.Join(dir, "profiles.svg")
	oldArgs := os.Args
	os.Args = []string{"rayweave", "graph", "psf", "--psf-profile", "-o", out}
	defer func() { os.Args = oldArgs }()
	captureStdout(t, func() { runGraph([]byte(doc), "psf", nil) })
	svgData, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	svg := string(svgData)
	for _, want := range []string{"PSF peak profiles", "PSF peak-row profiles", "Field 3: 24.0 deg, 587.6 nm", "Field 1: 0 deg, 587.6 nm"} {
		if !strings.Contains(svg, want) {
			t.Errorf("PSF profile SVG missing %q", want)
		}
	}
}
