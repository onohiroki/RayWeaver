package main

import (
	"strings"
	"testing"

	"github.com/onohiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

func TestWriteBackMeritAutoWeighting(t *testing.T) {
	var untouched types.Input
	writeBackMeritAutoWeighting(&untouched, "initial", false)
	if untouched.Optimization != nil {
		t.Fatalf("unset flag wrote a section: %+v", untouched.Optimization)
	}

	var fresh types.Input
	writeBackMeritAutoWeighting(&fresh, " INITIAL ", true)
	if fresh.Optimization == nil || fresh.Optimization.MeritAutoWeighting == nil ||
		fresh.Optimization.MeritAutoWeighting.Mode != "initial" {
		t.Fatalf("flag write-back = %+v, want mode initial", fresh.Optimization)
	}

	keep := types.Input{Optimization: &types.OptimizationConfig{
		MeritAutoWeighting: &types.MeritAutoWeightingConfig{Mode: "adaptive", Share: "equal"},
	}}
	writeBackMeritAutoWeighting(&keep, "off", true)
	aw := keep.Optimization.MeritAutoWeighting
	if aw == nil || aw.Mode != "off" || aw.Share != "equal" {
		t.Fatalf("CLI override should change mode only: %+v", aw)
	}
}

func TestMeritAutoWeightingOptimizeCLI(t *testing.T) {
	for _, mode := range []string{"initial", "adaptive"} {
		t.Run(mode, func(t *testing.T) {
			out, errOut, exit := runCLI(t, []string{"optimize", "--merit-auto-weighting", mode}, brokenClearanceYAML)
			if exit != 0 {
				t.Fatalf("optimize exited %d\nstderr:\n%s", exit, errOut)
			}
			var doc types.Output
			if err := yaml.Unmarshal([]byte(out), &doc); err != nil {
				t.Fatalf("yaml.Unmarshal: %v", err)
			}
			if doc.Optimization == nil || doc.Optimization.MeritAutoWeighting == nil ||
				doc.Optimization.MeritAutoWeighting.Mode != mode {
				t.Fatalf("output optimization.merit_auto_weighting = %+v, want mode %s", doc.Optimization, mode)
			}
			if doc.OptResults == nil || doc.OptResults.MeritAutoWeighting == nil {
				t.Fatalf("output is missing opt_results.merit_auto_weighting")
			}
			if doc.OptResults.MeritAutoWeighting.Mode != mode ||
				doc.OptResults.MeritAutoWeighting.Share != "weight" {
				t.Errorf("result header = %+v, want mode %s share weight", doc.OptResults.MeritAutoWeighting, mode)
			}
			if len(doc.OptResults.MeritAutoWeighting.Terms) == 0 {
				t.Errorf("result has no term rows")
			}
			if !strings.Contains(errOut, "Merit weights: "+mode) {
				t.Errorf("stderr summary missing Merit weights line:\n%s", errOut)
			}
		})
	}
}

func TestMeritAutoWeightingGlobalRejectsAdaptive(t *testing.T) {
	_, errOut, exit := runCLI(t, []string{"escape", "--merit-auto-weighting", "adaptive"}, brokenClearanceYAML)
	if exit == 0 {
		t.Fatalf("escape accepted adaptive mode")
	}
	if !strings.Contains(errOut, "only supported by optimize") {
		t.Errorf("unexpected error:\n%s", errOut)
	}
}

func TestMeritAutoWeightingRejectsUnknownMode(t *testing.T) {
	_, errOut, exit := runCLI(t, []string{"optimize", "--merit-auto-weighting", "nope"}, brokenClearanceYAML)
	if exit == 0 {
		t.Fatalf("optimize accepted unknown mode")
	}
	if !strings.Contains(errOut, "merit_auto_weighting.mode") {
		t.Errorf("unexpected error:\n%s", errOut)
	}
}

func TestListOptimizationShowsMeritAutoWeighting(t *testing.T) {
	in := `optimization:
  merit_auto_weighting:
    mode: initial
    share: equal
    fixed_kinds: [field_alive, pupil_fill]
`
	out, errOut, exit := runCLI(t, []string{"list", "optimization"}, in)
	if exit != 0 {
		t.Fatalf("list optimization exited %d\nstderr:\n%s", exit, errOut)
	}
	for _, want := range []string{"Merit Auto Weighting:", "Mode", "initial", "Share", "equal"} {
		if !strings.Contains(out, want) {
			t.Errorf("list optimization missing %q:\n%s", want, out)
		}
	}
}

func TestMeritTermAutoWeightFalseRoundTrips(t *testing.T) {
	no := false
	in := types.Input{Configs: []types.Config{{
		ID: "c",
		Merit: &types.MeritFunction{Terms: []types.MeritTerm{{
			Kind: "pupil_fill", Weight: 50000, AutoWeight: &no,
		}}},
	}}}
	data, err := yaml.Marshal(in)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(data), "auto_weight: false") {
		t.Fatalf("auto_weight: false not preserved:\n%s", data)
	}
}
