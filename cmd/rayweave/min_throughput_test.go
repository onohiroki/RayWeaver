package main

import (
	"strings"
	"testing"

	"github.com/onohiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

func TestMinThroughputSettingsResolution(t *testing.T) {
	input := types.Input{Optimization: &types.OptimizationConfig{
		MinThroughputRatio:  0.9,
		MinThroughputWeight: 250,
		Escape:              &types.EscapeConfig{GlobalConfig: types.GlobalConfig{MinThroughputRatio: 0.8}},
		PSO:                 &types.PSOConfig{GlobalConfig: types.GlobalConfig{MinThroughputRatio: 0.7}},
	}}
	if r, w := minThroughputSettings(input, "escape"); r != 0.9 || w != 250 {
		t.Errorf("top-level override = (%v, %v), want (0.9, 250)", r, w)
	}
	input.Optimization.MinThroughputRatio = 0
	input.Optimization.MinThroughputWeight = 0
	if r, _ := minThroughputSettings(input, "escape"); r != 0.8 {
		t.Errorf("escape fallback = %v, want 0.8", r)
	}
	if r, _ := minThroughputSettings(input, "pso"); r != 0.7 {
		t.Errorf("pso fallback = %v, want 0.7", r)
	}
	if r, _ := minThroughputSettings(input, ""); r != 0.8 {
		t.Errorf("unscoped fallback = %v, want escape section 0.8", r)
	}
	input.Optimization.Escape = nil
	if r, _ := minThroughputSettings(input, ""); r != 0.7 {
		t.Errorf("unscoped pso fallback = %v, want 0.7", r)
	}
}

const minThroughputOptimizeYAML = `glass_catalog:
  entries:
    - {type: model, name: N-BK7, nd: 1.5168, vd: 64.17}
chief:
  pupil:
    mode: aperture_stop
    stop_surface: 1
  fields:
    - {angle: 0, direction: [0, 1]}
  reference_surface: 4
  reference_wavelength: 0.00058756
  num_rays: 32
optimization:
  method: dls
  max_iter: 5
  grid_margin: 1.0
  min_throughput_ratio: 0.9
  variables:
    - name: d2
      target: {type: surface, id: 2, param: diameter}
      min: 4
      max: 22
      active: true
configs:
  - id: c0
    active: true
    fields:
      - {id: 0, angle_deg: 0, weight: 1}
    wavelengths:
      - {id: 0, value: 0.00058756, weight: 1}
    surfaces:
      - {id: 1, type: sphere, curvature: 0, thickness: 1, material: AIR, diameter: 20, role: stop}
      - {id: 2, type: sphere, curvature: 0.04, thickness: 5, material: {key: N-BK7}, diameter: 20}
      - {id: 3, type: sphere, curvature: -0.04, thickness: 50, material: AIR, diameter: 60}
      - {id: 4, type: sphere, curvature: 0, thickness: 0, material: AIR, diameter: 100}
    merit:
      type: weighted_sum
      terms:
        - {kind: spot_rms, field: 0, wavelength: 0.00058756, weight: 1.0}
`

func TestOptimizeMinThroughputConstraintCLI(t *testing.T) {
	out, errOut, exit := runCLI(t, []string{"optimize"}, minThroughputOptimizeYAML)
	if exit != 0 {
		t.Fatalf("optimize exited %d\nstderr:\n%s", exit, errOut)
	}
	var doc types.Output
	if err := yaml.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("output yaml.Unmarshal: %v", err)
	}
	if doc.OptResults == nil {
		t.Fatal("missing opt_results")
	}
	found := false
	for _, c := range doc.OptResults.Constraints {
		if strings.HasPrefix(c.ID, "min_throughput:c0:") {
			found = true
			if c.Measure != string(types.MeasureVignettingFactor) || c.Value < 0.9-1e-9 {
				t.Errorf("generated constraint = %+v, want vignetting_factor >= 0.9", c)
			}
		}
	}
	if !found {
		t.Errorf("opt_results.constraints lacks generated min_throughput constraint: %+v", doc.OptResults.Constraints)
	}
	// The generated constraint is search-only and must not be written back
	// into the saved input config.
	if len(doc.Configs) > 0 && len(doc.Configs[0].Constraints) != 0 {
		t.Errorf("saved configs carry generated constraints: %+v", doc.Configs[0].Constraints)
	}
}

func TestPSOMinThroughputUsesPenalisedDefault(t *testing.T) {
	input := types.Input{Optimization: &types.OptimizationConfig{
		MinThroughputRatio: 0.9,
		PSO:                &types.PSOConfig{},
	}}
	if r, _ := minThroughputSettings(input, "pso"); r != 0.9 {
		t.Fatalf("minThroughputSettings pso = %v, want 0.9", r)
	}
	cfg := input.Optimization.PSO
	if got := psoGbestCriterion(cfg, false); got != "" {
		t.Errorf("unset gbest without throughput guard = %q, want default empty", got)
	}
	if got := psoGbestCriterion(cfg, true); got != "penalised" {
		t.Errorf("unset gbest with throughput guard = %q, want penalised", got)
	}
	cfg.Gbest = "merit"
	if got := psoGbestCriterion(cfg, true); got != "merit" {
		t.Errorf("explicit gbest was overridden to %q, want merit", got)
	}
}
