package main

import (
	"encoding/json"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const listSeedDocument = `configs: []
seed_result:
  sampled: 100
  evaluated: 60
  feasible: 5
  selected: 2
  kept: 1
  best_index: 7
  candidate_count: 1
  funnel: {geometry: 100, paraxial: 60, rays: 10, feasible: 5}
  params:
    sampler: sobol
    box: bounds
    draws: 100
    keep: 10
    scramble: 1
    score_mode: grid
    grid_rays: 16
    confirm: keep
    draw_config: wide
    efl_tolerance: 0.01
    epd_tolerance: 0.05
    stop_margin: 1
    min_gap: 0.1
    min_edge: 0.1
    min_rim: 0.2
    hardware_gpu: false
    max_points: 1000
    cluster: true
    min_cluster_size: 5
    min_samples: 5
    allow_single_cluster: true
    whitening: true
    workers: 8
  clusters:
    - {id: 0, size: 5, best_index: 7, best_score: 0.5, pattern: "+-+", candidates: [7]}
  candidates:
    - {index: 7, sample_index: 42, score: 0.5, cluster: 0, power_pattern: "+-+",
       max_spot_rms: 0.1, file: /tmp/seeds/seed7.yaml}
seed_sweep_result:
  chunks: 2
  skipped: 0
  samples: 200
  feasible: 4
  families: 2
  selected: 4
  usable: 3
  best_score: 0.4
  out_dir: /tmp/campaign
seed_candidates:
  - {chunk: 1, sample_index: 5, score: 0.6, edge: 0.5, vig: 0.9, rim: 0.3, pattern: "+-+"}
  - {chunk: 2, sample_index: 6, score: 0.4, edge: 0.5, vig: 0.9, rim: 0.3, pattern: "+-+"}
seed_selection_result:
  count: 1
  seeds:
    - {file: /tmp/selected/start1.yaml, score: 0.4, family: 0, pattern: "+-+", variables: []}
seed_glass_result:
  sampled: 10
  evaluated: 10
  feasible: 10
  kept: 1
  best_index: 3
  combinations: 10
  chunks: 1
  candidates:
    - {index: 3, score: 0.3, glasses: {s1: G1, s3: G2}, max_spot_rms: 0.2,
       focal_length: 50, axial_color: 0.1, file: /tmp/glass/best3.yaml}
seed_glass_rank_result:
  merit_cost:
    before_merit: 0.002
    after_merit: 0.138
    cost: 0.136
    cost_pct: 6800
    pairs:
      - {surface_id: 3, name: G2, from_nd: 1.56, from_vd: 34.6, to_nd: 1.58, to_vd: 40.8, distance: 0.07}
seed_glass_assign_result:
  applied:
    - {slot: s1, surface: 1, config: wide, bindings: [{config: wide, surface: 1}], glass: G1}
  model_slots: [s3]
seed_glass_selection_result:
  primary_index: 3
  selected:
    - {rank: 1, index: 3, score: 0.3, primary: true, glasses: {s1: G1, s3: G2},
       file: /tmp/glass/selected3.yaml}
`

// TestListSeedText pins the compact table of the seed target: one summary per
// section, the family/candidate tables, the per-chunk counts rebuilt from
// seed_candidates, and the selection starts.
func TestListSeedText(t *testing.T) {
	out := string(runCommand(t, []string{"rayweave", "list", "seed"},
		func() { runList([]byte(listSeedDocument)) }))
	for _, want := range []string{
		"Seed result (100 sampled, 60 evaluated, 5 feasible, 2 selected, 1 kept, best index 7):",
		"funnel: geometry 100, paraxial 60, rays 10, feasible 5",
		"family  size  best index  best score",
		"index  sample  score  family  max RMS  min edge  file",
		"Seed sweep (2 chunks, 0 skipped, 200 samples, 4 feasible, 2 families, best score 0.4):",
		"chunk  seeds  best score",
		"Seed selection (1 seeds",
		"Seed glass sweep (10 combinations, 10 evaluated, 1 kept, best 3):",
		"s1 G1",
		"best3.yaml",
		"Seed glass rank (before 2.000000e-03, after 1.380000e-01, cost 1.360000e-01, 6800.000%):",
		"G2",
		"Seed glass assignment (1 applied, 1 model):",
		"model slots: s3",
		"Seed glass selection (1 selected, primary 3):",
		"selected3.yaml",
		"seed7.yaml",
		"start1.yaml",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("list seed table missing %q:\n%s", want, out)
		}
	}
}

// TestListSeedStructured checks that YAML keeps the native keys and JSON uses
// the same names (the nested seed types carry yaml tags only).
func TestListSeedStructured(t *testing.T) {
	for _, format := range []string{"yaml", "json"} {
		t.Run(format, func(t *testing.T) {
			out := runCommand(t, []string{"rayweave", "list", "seed", "--format", format},
				func() { runList([]byte(listSeedDocument)) })
			var doc map[string]any
			if format == "json" {
				if err := json.Unmarshal(out, &doc); err != nil {
					t.Fatalf("json.Unmarshal: %v\n%s", err, out)
				}
			} else if err := yaml.Unmarshal(out, &doc); err != nil {
				t.Fatalf("yaml.Unmarshal: %v\n%s", err, out)
			}
			for _, key := range []string{"seed_result", "seed_sweep_result", "seed_selection_result", "seed_glass_result", "seed_glass_rank_result", "seed_glass_assign_result", "seed_glass_selection_result"} {
				if _, ok := doc[key]; !ok {
					t.Errorf("%s missing %q:\n%s", format, key, out)
				}
			}
			result, _ := doc["seed_result"].(map[string]any)
			params, _ := result["params"].(map[string]any)
			if params["sampler"] != "sobol" {
				t.Errorf("%s params.sampler = %v, want sobol", format, params["sampler"])
			}
		})
	}
}

// TestListSeedCSV checks the block layout.
func TestListSeedCSV(t *testing.T) {
	out := string(runCommand(t, []string{"rayweave", "list", "seed", "--format", "csv"},
		func() { runList([]byte(listSeedDocument)) }))
	for _, want := range []string{
		"Seed result:",
		"Seed families:",
		"Seed candidates:",
		"Seed sweep:",
		"Seed sweep chunks:",
		"Seed selection:",
		"Seed starts:",
		"Seed glass sweep:",
		"Seed glass candidates:",
		"Seed glass rank:",
		"Seed glass rank pairs:",
		"Seed glass assignments:",
		"Seed glass model slots:",
		"Seed glass selection:",
		"chunk,seeds,best_score",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("list seed csv missing %q:\n%s", want, out)
		}
	}
}

// TestListSeedWithoutResults keeps the target valid on a normal lens document.
func TestListSeedWithoutResults(t *testing.T) {
	for _, tc := range []struct {
		format string
		want   string
	}{
		{"table", "Seed results: (none)"},
		{"yaml", "{}"},
		{"json", "{}"},
		{"csv", ""},
	} {
		out := string(runCommand(t, []string{"rayweave", "list", "seed", "--format", tc.format},
			func() { runList([]byte("configs: []\n")) }))
		if !strings.Contains(out, tc.want) {
			t.Errorf("format %s: output %q, want %q", tc.format, out, tc.want)
		}
	}
}
