package main

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

// perConfigPupilYAML states one pupil plane for the wide position and inherits
// the document-wide plane for tele; the surfaces differ only in power.
const perConfigPupilYAML = `glass_catalog:
  entries: []
configs:
  - id: wide
    active: true
    fields:
      - {id: 0, angle_deg: 0, weight: 1}
    wavelengths:
      - {id: 0, value: 0.0005876, weight: 1}
    pupil:
      mode: entrance_pupil_position
      axial_position: 20
    surfaces:
      - {id: 1, type: sphere, radius: 50, thickness: 5, material: {nd: 1.5, vd: 50}, diameter: 30}
      - {id: 2, type: sphere, radius: -50, thickness: 50, material: AIR, diameter: 30}
      - {id: 3, type: sphere, thickness: 0, material: AIR, diameter: 30}
  - id: tele
    active: true
    fields:
      - {id: 0, angle_deg: 0, weight: 1}
    wavelengths:
      - {id: 0, value: 0.0005876, weight: 1}
    surfaces:
      - {id: 1, type: sphere, radius: 80, thickness: 5, material: {nd: 1.5, vd: 50}, diameter: 30}
      - {id: 2, type: sphere, radius: -80, thickness: 50, material: AIR, diameter: 30}
      - {id: 3, type: sphere, thickness: 0, material: AIR, diameter: 30}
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
`

func runParaxialConfig(t *testing.T, config string) types.ParaxialResult {
	t.Helper()
	out := runCommand(t, []string{"rayweaver", "paraxial", "--config", config}, func() {
		runParaxial([]byte(perConfigPupilYAML))
	})
	var doc types.Output
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("yaml.Unmarshal: %v", err)
	}
	if doc.ParaxialResult == nil {
		t.Fatalf("paraxial output has no paraxial_result")
	}
	return *doc.ParaxialResult
}

// TestParaxialUsesPerConfigPupil: configs[].pupil overrides chief.pupil, and
// the selected --config decides which plane the report reads.
func TestParaxialUsesPerConfigPupil(t *testing.T) {
	wide := runParaxialConfig(t, "wide")
	if math.Abs(wide.EntrancePupilLocation-20) > 1e-9 {
		t.Errorf("wide entrance_pupil_location = %v, want the config's 20", wide.EntrancePupilLocation)
	}
	if math.Abs(wide.EntrancePupilDiameter-8) > 1e-9 {
		t.Errorf("wide EPD = %v, want the document-wide 8", wide.EntrancePupilDiameter)
	}
	tele := runParaxialConfig(t, "tele")
	if math.Abs(tele.EntrancePupilLocation-5) > 1e-9 {
		t.Errorf("tele entrance_pupil_location = %v, want the inherited 5", tele.EntrancePupilLocation)
	}
}

// TestChiefFlagsClearPerConfigOverrides: --epz / --epd are document-wide, so
// they must replace the per-config declarations instead of being silently
// overridden by them.
func TestChiefFlagsClearPerConfigOverrides(t *testing.T) {
	out := runCommand(t, []string{"rayweaver", "chief", "--epz", "9"}, func() {
		runChief([]byte(perConfigPupilYAML))
	})
	var doc types.Output
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("yaml.Unmarshal: %v", err)
	}
	for i := range doc.Configs {
		if doc.Configs[i].Pupil != nil {
			t.Errorf("configs[%d].pupil survived --epz: %+v", i, doc.Configs[i].Pupil)
		}
	}
	if doc.Chief == nil || doc.Chief.Pupil == nil || doc.Chief.Pupil.AxialPosition == nil ||
		math.Abs(*doc.Chief.Pupil.AxialPosition-9) > 1e-9 {
		t.Fatalf("chief.pupil = %+v, want the flag's 9", doc.Chief)
	}

	out = runCommand(t, []string{"rayweaver", "chief", "--epd", "6"}, func() {
		runChief([]byte(perConfigPupilYAML))
	})
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("yaml.Unmarshal: %v", err)
	}
	for i := range doc.Configs {
		if doc.Configs[i].Aperture != nil {
			t.Errorf("configs[%d].aperture survived --epd: %+v", i, doc.Configs[i].Aperture)
		}
	}
	if doc.Chief == nil || doc.Chief.Aperture == nil || doc.Chief.Aperture.EntrancePupilDiameter != 6 {
		t.Fatalf("chief.aperture = %+v, want the flag's 6", doc.Chief)
	}
}

// TestZoomReportsPerConfigPupils: the per-position summary resolves each
// config's own plane.
func TestZoomReportsPerConfigPupils(t *testing.T) {
	out := runCommand(t, []string{"rayweaver", "zoom"}, func() {
		runZoom([]byte(perConfigPupilYAML))
	})
	var doc types.Output
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("yaml.Unmarshal: %v", err)
	}
	if doc.ZoomSummary == nil || len(doc.ZoomSummary.Configs) != 2 {
		t.Fatalf("zoom_summary = %+v, want two configs", doc.ZoomSummary)
	}
	for _, row := range doc.ZoomSummary.Configs {
		if math.Abs(row.EntrancePupilDiameter-8) > 1e-9 {
			t.Errorf("config %q EPD = %v, want 8", row.ID, row.EntrancePupilDiameter)
		}
	}
}
