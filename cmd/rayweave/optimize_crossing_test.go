package main

import (
	"strings"
	"testing"

	"github.com/hiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

// crossingOptimizeYAML is a singlet whose front surface is more strongly
// curved than its back surface: at the pupil rim the surfaces cross (Z1 > Z2),
// so the physical trace loses the marginal rays while the optimisation
// relaxation traces them to the vertex-side cap behind surface 1.
const crossingOptimizeYAML = `glass_catalog:
  entries:
    - {name: N-BK7, nd: 1.5168, vd: 64.17}
chief:
  pupil:
    mode: aperture_stop
    stop_surface: 1
  fields:
    - {angle: 0, direction: [0, 1]}
  reference_surface: 3
  reference_wavelength: 0.0005876
  num_rays: 64
  grid_type: hex
optimization:
  method: dls
  max_iter: 60
  num_rays: 64
  grid_margin: 1.0
  variables:
    - name: s1_curvature
      target: {type: surface, id: 1, param: curvature}
      min: 0.05
      max: 0.2
      active: true
    - name: s2_curvature
      target: {type: surface, id: 2, param: curvature}
      min: 0.0
      max: 0.08
      active: true
configs:
  - id: 0
    active: true
    fields:
      - {id: 0, angle_deg: 0.0, weight: 1.0}
    wavelengths:
      - {id: 0, value: 0.0005876, weight: 1.0}
    surfaces:
      - {id: 1, type: sphere, curvature: 0.1, thickness: 5.0, material: {key: N-BK7}, diameter: 20.0, role: stop}
      - {id: 2, type: sphere, curvature: 0.01, thickness: 25.0, material: AIR, diameter: 20.0}
      - {id: 3, type: sphere, curvature: 0, thickness: 0, material: AIR, diameter: 100.0}
    merit:
      type: weighted_sum
      terms:
        - {kind: spot_rms, field: 0, wavelength: 0.0005876, weight: 1.0}
`

const crossingSnapYAML = `glass_catalog:
  entries:
    - {type: model, name: N-BK7, nd: 1.5168, vd: 64.17}
optimization:
  method: dls
  variables:
    - {name: s1_nd, target: {type: surface, id: 1, param: nd}, min: 1.4, max: 1.8, active: true}
    - {name: s1_vd, target: {type: surface, id: 1, param: vd}, min: 20, max: 70, active: true}
configs:
  - id: 0
    active: true
    fields:
      - {id: 0, angle_deg: 0.0, weight: 1.0}
    wavelengths:
      - {id: 0, value: 0.0005876, weight: 1.0}
    surfaces:
      - {id: 1, type: sphere, curvature: 0.1, thickness: 5.0, material: {key: N-BK7}, diameter: 20.0, role: stop}
      - {id: 2, type: sphere, curvature: 0.01, thickness: 25.0, material: AIR, diameter: 20.0}
      - {id: 3, type: sphere, curvature: 0, thickness: 0, material: AIR, diameter: 12.0}
    merit:
      type: weighted_sum
      terms:
        - {kind: spot_rms, field: 0, wavelength: 0.0005876, weight: 1.0}
`

// TestOptimizeSnapUsesPhysicalTrace pins that `optimize snap` / `glass rank
// --merit-cost` are performance evaluations: they must use the physical trace
// even when the crossing relaxation is the optimiser default (and even when the
// input does not disable it).
func TestOptimizeSnapUsesPhysicalTrace(t *testing.T) {
	run := func(doc string) float64 {
		t.Helper()
		out, errOut, exit := runCLI(t, []string{"optimize", "snap"}, doc)
		if exit != 0 {
			t.Fatalf("optimize snap exited %d\nstderr:\n%s", exit, errOut)
		}
		var parsed types.Output
		if err := yaml.Unmarshal([]byte(out), &parsed); err != nil {
			t.Fatalf("output yaml.Unmarshal: %v", err)
		}
		if parsed.OptResults == nil || parsed.OptResults.Snap == nil {
			t.Fatalf("missing opt_results.snap")
		}
		return parsed.OptResults.Snap.BeforeMerit
	}
	off := strings.Replace(crossingSnapYAML, "  method: dls\n", "  method: dls\n  allow_surface_crossing: false\n", 1)
	gotOn := run(crossingSnapYAML)
	gotOff := run(off)
	if gotOn != gotOff {
		t.Errorf("snap default BeforeMerit = %v, physical (allow_surface_crossing:false) = %v; snap used the optimisation relaxation", gotOn, gotOff)
	}
}

// TestOptimizeSurfaceCrossingRelaxation pins the default-on optimisation
// relaxation end to end and its allow_surface_crossing: false escape hatch:
// the relaxed run sees the crossed marginal rays (higher starting merit) and
// converges to a better final design than the physical-only run.
func TestOptimizeSurfaceCrossingRelaxation(t *testing.T) {
	onOut, onErr, exit := runCLI(t, []string{"optimize"}, crossingOptimizeYAML)
	if exit != 0 {
		t.Fatalf("default optimize exited %d\nstderr:\n%s", exit, onErr)
	}
	if strings.Contains(onOut, "allow_surface_crossing") {
		t.Errorf("default run echoed allow_surface_crossing even though it was unset")
	}

	offYAML := strings.Replace(crossingOptimizeYAML, "  method: dls\n", "  method: dls\n  allow_surface_crossing: false\n", 1)
	offOut, offErr, exit := runCLI(t, []string{"optimize"}, offYAML)
	if exit != 0 {
		t.Fatalf("disabled optimize exited %d\nstderr:\n%s", exit, offErr)
	}
	if !strings.Contains(offOut, "allow_surface_crossing: false") {
		t.Errorf("allow_surface_crossing: false was not preserved in the output")
	}

	beforeOn := parseSummaryMerit(t, onErr, "Before:")
	afterOn := parseSummaryMerit(t, onErr, "After:")
	beforeOff := parseSummaryMerit(t, offErr, "Before:")
	afterOff := parseSummaryMerit(t, offErr, "After:")
	if !(beforeOn > beforeOff) {
		t.Errorf("relaxed Before = %v, physical Before = %v; the crossed marginal rays were not included", beforeOn, beforeOff)
	}
	if !(afterOn < afterOff) {
		t.Errorf("relaxed After = %v, physical After = %v; the relaxation did not improve the final design", afterOn, afterOff)
	}
}
