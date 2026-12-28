package main

import (
	"strings"
	"testing"

	"github.com/onohiroki/rayweaver/internal/optimize"
	"github.com/onohiroki/rayweaver/internal/types"
)

// TestSeedLegacyKeysRejected pins the migration contract: a document written
// for the old flat optimization.seed section names what replaced each key
// instead of silently dropping half its settings.
func TestSeedLegacyKeysRejected(t *testing.T) {
	cases := []struct {
		yaml string
		want string
	}{
		{"optimization:\n  seed:\n    samples: 10\n", "optimization.seed.samples is gone: use optimization.seed.draws"},
		{"optimization:\n  seed:\n    top_n: 3\n", "optimization.seed.top_n is gone: use optimization.seed.keep"},
		{"optimization:\n  seed:\n    coarse_rays: 8\n", "optimization.seed.coarse_rays is gone: use optimization.seed.score.grid_rays"},
		{"optimization:\n  seed:\n    rays: fan\n", "optimization.seed.rays is gone: use optimization.seed.score.mode"},
		{"optimization:\n  seed:\n    pass:\n      first: wide\n", "optimization.seed.pass is gone: nothing: config 0 is the drawn config"},
		{"optimization:\n  seed:\n    confirm_keep: true\n", "use optimization.seed.confirm (keep|drop)"},
		{"optimization:\n  seed:\n    device: cpu\n", "optimization.seed.device is gone: use optimization.seed.device.mode"},
		{"optimization:\n  seed:\n    min_throughput: 0.9\n", "removed: the seed no longer gates the prescribed-pupil survival"},
		{"optimization:\n  seed:\n    gates:\n      throughput: {min: 0.9}\n", "removed: the seed no longer gates the prescribed-pupil survival"},
		{"optimization:\n  seed:\n    cluster:\n      min_cluster_size: 5\n", "use optimization.seed.cluster.min_size"},
		{"optimization:\n  seed:\n    cluster:\n      config: wide\n", "optimization.seed.cluster.config is gone"},
		{"optimization:\n  seed:\n    cascade:\n      polish_top: 4\n", "use optimization.seed.cascade.polish.top"},
		{"optimization:\n  seed:\n    glass:\n      include_current: true\n", "optimization.seed.glass is gone: use optimization.glass"},
		{"optimization:\n  glass:\n    include_current: true\n", "optimization.glass.include_current is gone: use optimization.glass.include_model"},
		{"optimization:\n  seed:\n    what_is_this: 1\n", "optimization.seed.what_is_this is not a recognized setting"},
	}
	for _, c := range cases {
		err := validateOptimizationKeys([]byte(c.yaml))
		if err == nil {
			t.Errorf("%q was accepted", c.yaml)
			continue
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Errorf("error %q does not name the replacement %q", err, c.want)
		}
	}
}

// TestSeedCurrentKeysAccepted is the other half: the grouped schema and a
// document without a seed section both pass.
func TestSeedCurrentKeysAccepted(t *testing.T) {
	doc := `optimization:
  seed:
    draws: 100
    keep: 5
    sampler: sobol
    score: {mode: grid, grid_rays: 16, grid_outer: rim, vignetting: remap, field_aim: rescale}
    repair:
      close_curvature: 6
      stop: {materialize: true, place: pupil, anchor: rear, surface: 0, fraction: 0.5}
      paraxial: {enabled: false, gap_surface: 5, iterations: 3}
      thickness: false
    gates:
      efl: {tolerance: 0.01, by_config: {tele: 0.05}}
      epd: {tolerance: 0.05, stop_margin: 1.1}
      vignetting: {min: 0.5}
      margin: 0.1
      track: {max: 300}
      gap: {min: 0.2, max: 100}
      edge: {min: 0.5}
      back_focus: {target: 20, tolerance: 0.05, kind: target}
      back_focus_by_config: {tele: {min: 5, max: 100}}
      ray_configs: [wide]
    cascade: {stages: 2, keep: 300, shrink: 0.5, polish: {top: 40, iters: 6, step: 0.03}}
    cluster: {enabled: true, min_size: 5, min_samples: 5, epsilon: 0, allow_single: true, whitening: true, fingerprint: wide_powers+gaps, max_points: 20000}
    confirm: keep
    device: {mode: auto, allow_software: false, adapter: ""}
    workers: 10
    sweep: {chunks: 2, hours: 0, out: run, save: "c%d-s", resume: true}
    select: {n: 300, max_score: 5000, confirm: keep}
    output: {save: seed, log: run.jsonl, cpuprofile: "", memprofile: ""}
  glass: {manufacturer: [NIKON], count: 3, include_model: false, metric: ndvd}
`
	if err := validateOptimizationKeys([]byte(doc)); err != nil {
		t.Fatalf("current schema rejected: %v", err)
	}
	if err := validateOptimizationKeys([]byte("chief:\n  num_rays: 8\n")); err != nil {
		t.Fatalf("document without a seed section rejected: %v", err)
	}
}

// seedRuleInput builds a two-config document with configs 0 and 1 active and
// their EFL constraints, so each case changes one thing.
func seedRuleInput() (*types.Input, []optimize.ConfigInput, map[string]float64, map[string]float64) {
	in := &types.Input{Configs: []types.Config{
		{ID: "wide", Active: true},
		{ID: "tele", Active: true},
	}}
	configs := []optimize.ConfigInput{{ID: "wide"}, {ID: "tele"}}
	efl := map[string]float64{"wide": 35, "tele": 70}
	cam := map[string]float64{"tele": 70}
	return in, configs, efl, cam
}

// TestSeedDrawConfigRules pins the enforced document rules: config 0 is the
// wide end and every other active config is a cam target.
func TestSeedDrawConfigRules(t *testing.T) {
	single := &types.Input{Configs: []types.Config{{ID: "wide", Active: true}}}
	draw, err := seedDrawConfig(single, []optimize.ConfigInput{{ID: "wide"}},
		map[string]float64{"wide": 35}, map[string]float64{"wide": 35}, nil)
	if err != nil || draw != "wide" {
		t.Fatalf("single config: draw %q err %v", draw, err)
	}

	if _, err := func() (string, error) {
		in, configs, efl, cam := seedRuleInput()
		in.Configs[0].Active = false
		return seedDrawConfig(in, configs, efl, efl, cam)
	}(); err == nil || !strings.Contains(err.Error(), "must be active") {
		t.Fatalf("inactive config 0: err %v", err)
	}

	if _, err := func() (string, error) {
		in, configs, efl, cam := seedRuleInput()
		return seedDrawConfig(in, configs, efl, efl, cam)
	}(); err != nil {
		t.Fatalf("valid two-config document rejected: %v", err)
	}

	if _, err := func() (string, error) {
		in, configs, efl, _ := seedRuleInput()
		return seedDrawConfig(in, configs, efl, efl, map[string]float64{})
	}(); err == nil || !strings.Contains(err.Error(), `config "tele" is not the drawn config`) {
		t.Fatalf("missing cam target: err %v", err)
	}

	if _, err := func() (string, error) {
		in, configs, efl, cam := seedRuleInput()
		cam["wide"] = 35
		return seedDrawConfig(in, configs, efl, efl, cam)
	}(); err == nil || !strings.Contains(err.Error(), "must not name the drawn config") {
		t.Fatalf("drawn config as cam target: err %v", err)
	}

	if _, err := func() (string, error) {
		in, configs, efl, cam := seedRuleInput()
		efl["tele"] = 80
		return seedDrawConfig(in, configs, efl, efl, cam)
	}(); err == nil || !strings.Contains(err.Error(), "disagrees with its efl constraint") {
		t.Fatalf("cam/constraint disagreement: err %v", err)
	}

	if _, err := func() (string, error) {
		in, configs, efl, cam := seedRuleInput()
		efl["tele"] = 28
		cam["tele"] = 28
		return seedDrawConfig(in, configs, efl, efl, cam)
	}(); err == nil || !strings.Contains(err.Error(), "must be the wide end") {
		t.Fatalf("config 0 with a shorter sibling: err %v", err)
	}

	if _, err := func() (string, error) {
		in, configs, efl, cam := seedRuleInput()
		delete(efl, "wide")
		return seedDrawConfig(in, configs, efl, efl, cam)
	}(); err == nil || !strings.Contains(err.Error(), "needs an EFL target") {
		t.Fatalf("config 0 without an EFL target: err %v", err)
	}
}
