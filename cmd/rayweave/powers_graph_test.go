package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/onohiroki/rayweaver/internal/types"
)

func TestExtractElementPowerSeriesSources(t *testing.T) {
	global := types.Output{GlobalResult: &types.GlobalResult{
		Minima: []types.GlobalMinimum{
			{Index: 0, Merit: 20, Features: []types.ConfigFeatures{{ID: "c0", ElementPowers: []float64{0.02, -0.01}}}},
			{Index: 1, Merit: 10, Features: []types.ConfigFeatures{{ID: "c0", ElementPowers: []float64{0.01, -0.02}}}},
		},
	}}
	series, source, err := extractElementPowerSeries(global, "", 0)
	if err != nil {
		t.Fatalf("global: %v", err)
	}
	if len(series) != 2 || series[0].Merit != 10 || series[0].Label != "min 0" || !strings.Contains(source, "escape / PSO") {
		t.Errorf("global series = %+v source=%q", series, source)
	}
	// pso uses the same global_result source and honours the config id.
	series, _, err = extractElementPowerSeries(global, "c0", 1)
	if err != nil || len(series) != 1 || series[0].Merit != 10 {
		t.Errorf("limited series = %+v err=%v", series, err)
	}

	seed := types.Output{SeedResult: &types.SeedResult{Candidates: []types.SeedCandidate{
		{Score: 30, ElementPowers: []float64{0.03}},
		{Score: 10, ElementPowers: []float64{0.01}},
		{Score: 20},
	}}}
	series, source, err = extractElementPowerSeries(seed, "", 0)
	if err != nil || len(series) != 2 || series[0].Merit != 10 || !strings.Contains(source, "seed candidates") {
		t.Errorf("seed_result series = %+v source=%q err=%v", series, source, err)
	}

	campaign := types.Output{SeedCandidates: []types.SeedRecord{
		{Score: 2, Powers: []float64{0.02, -0.01}},
		{Score: 1, Powers: []float64{0.01, -0.02}},
	}}
	series, source, err = extractElementPowerSeries(campaign, "", 0)
	if err != nil || len(series) != 2 || series[0].Merit != 1 || !strings.Contains(source, "seed sweep") {
		t.Errorf("seed_candidates series = %+v source=%q err=%v", series, source, err)
	}

	if _, _, err := extractElementPowerSeries(types.Output{}, "", 0); err == nil || !strings.Contains(err.Error(), "no element_powers data") {
		t.Errorf("missing data error = %v", err)
	}
}

func TestRunGraphElementPowers(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "powers.svg")
	doc := `configs:
  - id: c0
    surfaces:
` + camSurfaceYAML + `global_result:
  best_index: 1
  best_merit: 10
  minima:
    - index: 0
      merit: 20
      features:
        - id: c0
          element_powers: [0.02, -0.01, 0.01]
    - index: 1
      merit: 10
      features:
        - id: c0
          element_powers: [0.01, -0.02, 0.02]
`
	oldArgs := os.Args
	os.Args = []string{"rayweave", "graph", "element-powers", "-o", out}
	defer func() { os.Args = oldArgs }()
	yamlOut := captureStdout(t, func() { runGraph([]byte(doc), "element-powers", nil) })
	if !strings.Contains(string(yamlOut), "configs:") {
		t.Errorf("stdout YAML missing document")
	}
	svgData, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	svg := string(svgData)
	for _, want := range []string{"Element powers", "Element power curves", "min 0", "min 1"} {
		if !strings.Contains(svg, want) {
			t.Errorf("powers SVG missing %q", want)
		}
	}
}
