package main

import (
	"strings"
	"testing"

	"github.com/onohiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

const recoveryOptimizeYAML = `glass_catalog:
  entries:
    - {name: N-BK7, nd: 1.5168, vd: 64.17}
chief:
  pupil:
    mode: aperture_stop
    stop_surface: 1
  fields:
    - {angle: 0, direction: [0, 1]}
    - {angle: 30, direction: [0, 1]}
  reference_surface: 4
  reference_wavelength: 0.0005876
  num_rays: 64
optimization:
  method: dls
  max_iter: 40
  num_rays: 32
  grid_margin: 1.0
  variables:
    - name: s2_curvature
      target: {type: surface, id: 2, param: curvature}
      min: -0.3
      max: 0.3
      active: true
configs:
  - id: 0
    active: true
    fields:
      - {id: 0, angle_deg: 0.0, weight: 1.0}
      - {id: 1, angle_deg: 30.0, weight: 1.0}
    wavelengths:
      - {id: 0, value: 0.0005876, weight: 1.0}
    surfaces:
      - {id: 1, type: sphere, curvature: 0, thickness: 5.0, material: {key: N-BK7}, diameter: 20.0, role: stop}
      - {id: 2, type: sphere, curvature: 0.3, thickness: 30.0, material: AIR, diameter: 30.0}
      - {id: 3, type: sphere, curvature: 0, thickness: 0, material: AIR, diameter: 100.0}
      - {id: 4, type: sphere, curvature: 0, thickness: 0, material: AIR, diameter: 100.0}
    merit:
      type: weighted_sum
      terms:
        - {kind: spot_rms, field: 0, wavelength: 0.0005876, weight: 1.0}
        - {kind: spot_rms, field: 1, wavelength: 0.0005876, weight: 1.0}
`

func TestOptimizeMaxFieldRecoveryCLI(t *testing.T) {
	// Recovery is opt-in: the base document (no block) leaves it off.
	offOut, offErr, exit := runCLI(t, []string{"optimize"}, recoveryOptimizeYAML)
	if exit != 0 {
		t.Fatalf("optimize (default off) exited %d\nstderr:\n%s", exit, offErr)
	}
	var offDoc types.Output
	if err := yaml.Unmarshal([]byte(offOut), &offDoc); err != nil {
		t.Fatalf("off output yaml.Unmarshal: %v", err)
	}
	if offDoc.OptResults != nil && offDoc.OptResults.MaxFieldRecovery != nil {
		t.Errorf("default (off) recovery reported stats: %+v", offDoc.OptResults.MaxFieldRecovery)
	}

	onYAML := strings.Replace(recoveryOptimizeYAML, "  method: dls\n", "  method: dls\n  max_field_recovery:\n    enabled: true\n", 1)
	onOut, onErr, exit := runCLI(t, []string{"optimize"}, onYAML)
	if exit != 0 {
		t.Fatalf("optimize (recovery on) exited %d\nstderr:\n%s", exit, onErr)
	}
	var onDoc types.Output
	if err := yaml.Unmarshal([]byte(onOut), &onDoc); err != nil {
		t.Fatalf("output yaml.Unmarshal: %v", err)
	}
	if onDoc.OptResults == nil || onDoc.OptResults.MaxFieldRecovery == nil {
		t.Fatalf("missing opt_results.max_field_recovery: %+v", onDoc.OptResults)
	}
	if onDoc.OptResults.MaxFieldRecovery.Repairs == 0 {
		t.Errorf("recovery repairs = 0, want > 0")
	}
	if !(parseSummaryMerit(t, onErr, "After:") < parseSummaryMerit(t, offErr, "After:")) {
		t.Errorf("recovered After = %v, disabled After = %v; want recovered better",
			parseSummaryMerit(t, onErr, "After:"), parseSummaryMerit(t, offErr, "After:"))
	}
}
