package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/onohiroki/rayweaver/internal/graph"
	"github.com/onohiroki/rayweaver/internal/types"
)

func writeMinimalWavefrontFile(t *testing.T, dir, name string, index int, angle float64) string {
	t.Helper()
	path := filepath.Join(dir, name)
	doc := fmt.Sprintf(`field_index: %d
field_angle: %g
wavelength: 0.00058756
polarization: RCP
statistics:
  rms: 5.8756e-05
  pv: 0.000235024
  strehl: 0.9
map:
  grid:
    nx: 2
    ny: 2
    x0: -0.001
    y0: -0.001
    dx: 0.001
    dy: 0.001
  opd: [0, 0.00029378, -0.00029378, 0.00058756]
`, index, angle)
	if err := os.WriteFile(path, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRunGraphOPDWithFiles(t *testing.T) {
	dir := t.TempDir()
	f0 := writeMinimalWavefrontFile(t, dir, "wf_0.yaml", 0, 0)
	f2 := writeMinimalWavefrontFile(t, dir, "wf_2.yaml", 2, 24)
	doc := `configs:
  - id: c0
    surfaces:
` + camSurfaceYAML + fmt.Sprintf(`analysis_results:
  - id: wavefront
    kind: wavefront
    config: c0
    wavefront:
      fields:
        - {field_index: 0, field_angle: 0, output_file: %q}
        - {field_index: 2, field_angle: 24, output_file: %q}
`, f0, f2)

	for _, kind := range []string{"opd", "opd-map"} {
		out := filepath.Join(dir, kind+".svg")
		oldArgs := os.Args
		os.Args = []string{"rayweave", "graph", kind, "-o", out}
		yamlOut := captureStdout(t, func() { runGraph([]byte(doc), kind, nil) })
		os.Args = oldArgs
		if !strings.Contains(string(yamlOut), "configs:") {
			t.Errorf("%s stdout YAML missing document", kind)
		}
		svgData, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		svg := string(svgData)
		want := "OPD / panel max"
		if kind == "opd" {
			want = "meridional OPD"
		}
		if !strings.Contains(svg, want) {
			t.Errorf("%s SVG missing %q", kind, want)
		}
	}
}

func TestAttachWavefrontImageHeightsMatchesAngle(t *testing.T) {
	output := types.Output{
		ChiefRays: []types.ChiefRayResult{
			{FieldAngle: 0, ImageHeight: types.Vec3{Y: 0}},
			{FieldAngle: 16, ImageHeight: types.Vec3{Y: 7}},
			{FieldAngle: 24, ImageHeight: types.Vec3{Y: 11}},
		},
	}
	fields := []graph.WavefrontField{{Index: 1, Angle: 24}}
	got := attachWavefrontImageHeights(fields, output, 0)
	if got[0].Index != 2 || !got[0].HasImageHeight || got[0].ImageHeightMM != 11 {
		t.Errorf("24 deg field = %+v, want index 2 and height 11", got[0])
	}
}
