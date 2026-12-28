package main

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

// TestOptimizeKeepsEntrancePupilVariables pins the flat-variable conversion:
// a single-config document's optimization.variables must forward an
// entrance_pupil target to the optimiser (it was dropped by the surface-only
// switch) and write the optimised position back to chief.pupil.
func TestOptimizeKeepsEntrancePupilVariables(t *testing.T) {
	const yamlData = `glass_catalog:
  entries: []
configs:
  - id: cfg1
    active: true
    fields:
      - {id: 0, angle_deg: 0, weight: 1}
    wavelengths:
      - {id: 0, value: 0.0005876, weight: 1}
    surfaces:
      - {id: 1, type: sphere, radius: 50, thickness: 5, material: {nd: 1.5, vd: 50}, diameter: 30}
      - {id: 2, type: sphere, radius: -50, thickness: 50, material: AIR, diameter: 30}
      - {id: 3, type: sphere, thickness: 0, material: AIR, diameter: 30}
    merit:
      type: spot_rms
      terms:
        - {kind: spot_rms, field: 0, wavelength: 0.0005876, weight: 1}
chief:
  reference_surface: 3
  fields:
    - {angle: 0, direction: [0, 1]}
  pupil:
    mode: entrance_pupil_position
    axial_position: 5
  aperture:
    entrance_pupil_diameter: 8
  num_rays: 16
optimization:
  max_iter: 1
  num_rays: 16
  variables:
    - name: ep_z
      target: {type: entrance_pupil, param: axial_position}
      min: 20
      max: 20
      active: true
`

	out := runCommand(t, []string{"rayweaver", "optimize"}, func() {
		runOptimize([]byte(yamlData), false, "", "", nil, "", false, "", false)
	})
	noSignalRelayLeft(t, "optimize")
	var doc types.Output
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("yaml.Unmarshal: %v", err)
	}
	if doc.Chief == nil || doc.Chief.Pupil == nil || doc.Chief.Pupil.AxialPosition == nil {
		t.Fatalf("chief.pupil = %+v, want a stated position", doc.Chief)
	}
	if got := *doc.Chief.Pupil.AxialPosition; math.Abs(got-20) > 1e-9 {
		t.Errorf("written-back axial_position = %v, want the optimised 20", got)
	}
}
