package main

import (
	"strings"
	"testing"

	"github.com/onohiroki/rayweaver/internal/constraint"
	"github.com/onohiroki/rayweaver/internal/types"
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

// TestOptimizeSurfaceCrossingRelaxation pins the search relaxation and the
// implicit surface-gap barrier end to end: the default relaxed run and the
// physical-only allow_surface_crossing: false run both return a design whose
// glass edge stays above the default small positive margin, and the disabled
// setting is preserved in the output. (The relaxation only keeps a crossed
// trial's merit continuous; it is no longer allowed to ship a crossed final
// design.)
func TestOptimizeSurfaceCrossingRelaxation(t *testing.T) {
	checkSeparated := func(name, out string) {
		t.Helper()
		var parsed types.Output
		if err := yaml.Unmarshal([]byte(out), &parsed); err != nil {
			t.Fatalf("%s output yaml.Unmarshal: %v", name, err)
		}
		if parsed.OptResults == nil || parsed.OptResults.SurfaceSeparation == nil {
			t.Fatalf("%s missing opt_results.surface_separation", name)
		}
		sep := parsed.OptResults.SurfaceSeparation
		if len(sep.Violations) != 0 {
			t.Errorf("%s final surface separation violations = %+v", name, sep.Violations)
		}
		if sep.MinGap < sep.Margin-1e-6 {
			t.Errorf("%s min gap = %v, want >= margin %v", name, sep.MinGap, sep.Margin)
		}
		if len(parsed.Configs) == 0 {
			t.Fatalf("%s output has no configs", name)
		}
		for _, g := range constraint.SurfaceGaps(parsed.Configs[0].Surfaces, nil, 1, 0) {
			if g.Gap < sep.Margin-1e-6 {
				t.Errorf("%s output pair %d->%d gap = %v, want >= %v", name, g.Front, g.Back, g.Gap, sep.Margin)
			}
		}
	}

	onOut, onErr, exit := runCLI(t, []string{"optimize"}, crossingOptimizeYAML)
	if exit != 0 {
		t.Fatalf("default optimize exited %d\nstderr:\n%s", exit, onErr)
	}
	if strings.Contains(onOut, "allow_surface_crossing") {
		t.Errorf("default run echoed allow_surface_crossing even though it was unset")
	}
	checkSeparated("default", onOut)

	offYAML := strings.Replace(crossingOptimizeYAML, "  method: dls\n", "  method: dls\n  allow_surface_crossing: false\n", 1)
	offOut, offErr, exit := runCLI(t, []string{"optimize"}, offYAML)
	if exit != 0 {
		t.Fatalf("disabled optimize exited %d\nstderr:\n%s", exit, offErr)
	}
	if !strings.Contains(offOut, "allow_surface_crossing: false") {
		t.Errorf("allow_surface_crossing: false was not preserved in the output")
	}
	checkSeparated("physical", offOut)
}

// TestOptimizeFailsWhenSurfaceGapCannotBeRepaired pins that a crossed design
// whose variables cannot clear the gap is reported as a failed geometry (exit
// 1 and status infeasible_geometry), never as a successful converged result.
func TestOptimizeFailsWhenSurfaceGapCannotBeRepaired(t *testing.T) {
	fixed := crossingOptimizeYAML
	fixed = strings.Replace(fixed,
		"    - name: s1_curvature\n      target: {type: surface, id: 1, param: curvature}\n      min: 0.05\n      max: 0.2\n",
		"    - name: s1_curvature\n      target: {type: surface, id: 1, param: curvature}\n      min: 0.1\n      max: 0.1\n", 1)
	fixed = strings.Replace(fixed,
		"    - name: s2_curvature\n      target: {type: surface, id: 2, param: curvature}\n      min: 0.0\n      max: 0.08\n",
		"    - name: s2_curvature\n      target: {type: surface, id: 2, param: curvature}\n      min: 0.01\n      max: 0.01\n", 1)
	out, errOut, exit := runCLI(t, []string{"optimize"}, fixed)
	if exit == 0 {
		t.Fatalf("unrepairable crossed geometry exited 0\nstderr:\n%s", errOut)
	}
	if !strings.Contains(out, "status: infeasible_geometry") {
		t.Errorf("output does not carry status infeasible_geometry:\n%s", out)
	}
	if !strings.Contains(errOut, "surface separation could not be repaired") {
		t.Errorf("stderr lacks the surface-separation failure message:\n%s", errOut)
	}
}

// TestOptimizeSurfaceGapMarginOption pins the optimization.surface_gap_margin
// override: the configured floor is written to the result and enforced on the
// final geometry.
func TestOptimizeSurfaceGapMarginOption(t *testing.T) {
	doc := strings.Replace(crossingOptimizeYAML, "  method: dls\n", "  method: dls\n  surface_gap_margin: 0.05\n", 1)
	out, errOut, exit := runCLI(t, []string{"optimize"}, doc)
	if exit != 0 {
		t.Fatalf("optimize with surface_gap_margin exited %d\nstderr:\n%s", exit, errOut)
	}
	var parsed types.Output
	if err := yaml.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("output yaml.Unmarshal: %v", err)
	}
	if parsed.OptResults == nil || parsed.OptResults.SurfaceSeparation == nil {
		t.Fatal("missing opt_results.surface_separation")
	}
	sep := parsed.OptResults.SurfaceSeparation
	if sep.Margin != 0.05 || sep.MinGap < 0.05-1e-6 {
		t.Errorf("surface separation = %+v, want margin 0.05 and min_gap >= 0.05", sep)
	}
}
