package main

import (
	"fmt"
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

// apertureExemptionYAML is a 20-degree singlet whose image-surface diameter is
// substituted per test. It carries nd/vd glass variables so `optimize snap` can
// measure a before/after snap cost on the same geometry.
const apertureExemptionYAML = `glass_catalog:
  entries:
    - {type: model, name: N-BK7, nd: 1.5168, vd: 64.17}
chief:
  pupil:
    mode: aperture_stop
    stop_surface: 1
  fields:
    - {angle: 0, direction: [0, 1]}
    - {angle: 20, direction: [0, 1]}
  reference_surface: 3
  reference_wavelength: 0.0005876
  num_rays: 64
optimization:
  method: dls
  max_iter: 1
  num_rays: 64
  grid_margin: 1.0
  variables:
    - {name: s1_nd, target: {type: surface, id: 1, param: nd}, min: 1.4, max: 1.8, active: true}
    - {name: s1_vd, target: {type: surface, id: 1, param: vd}, min: 20, max: 70, active: true}
configs:
  - id: 0
    active: true
    fields:
      - {id: 0, angle_deg: 0.0, weight: 1.0}
      - {id: 1, angle_deg: 20.0, weight: 1.0}
    wavelengths:
      - {id: 0, value: 0.0005876, weight: 1.0}
    surfaces:
      - {id: 1, type: sphere, curvature: 0.02, thickness: 5.0, material: {key: N-BK7}, diameter: 30.0, role: stop}
      - {id: 2, type: sphere, curvature: -0.02, thickness: 100.0, material: AIR, diameter: 30.0}
      - {id: 3, type: sphere, curvature: 0, thickness: 0, material: AIR, diameter: %s}
    merit:
      type: weighted_sum
      terms:
        - {kind: spot_rms, field: 1, wavelength: 0.0005876, weight: 1.0}
`

func apertureExemptionDoc(imageDiameter string) string {
	return fmt.Sprintf(apertureExemptionYAML, imageDiameter)
}

// TestOptimizeApertureExemptionAndPhysicalModes checks the command boundary:
// optimisation search ignores an explicit image-surface diameter, while
// `optimize snap` / `glass rank --merit-cost` and seed handover stay physical.
func TestOptimizeApertureExemptionAndPhysicalModes(t *testing.T) {
	small := apertureExemptionDoc("5.0")
	large := apertureExemptionDoc("1000.0")

	// Search: max_iter 1 still reports the starting merit; the image diameter
	// must not change it.
	_, smallErr, exit := runCLI(t, []string{"optimize"}, small)
	if exit != 0 {
		t.Fatalf("optimize small exited %d\nstderr:\n%s", exit, smallErr)
	}
	_, largeErr, exit := runCLI(t, []string{"optimize"}, large)
	if exit != 0 {
		t.Fatalf("optimize large exited %d\nstderr:\n%s", exit, largeErr)
	}
	beforeSmall := parseSummaryMerit(t, smallErr, "Before:")
	beforeLarge := parseSummaryMerit(t, largeErr, "Before:")
	if math.Abs(beforeSmall-beforeLarge) > 1e-9*math.Max(1, math.Abs(beforeLarge)) {
		t.Errorf("optimize search Before merit with image diameter 5 = %v, unclipped = %v; search clipped at the image surface", beforeSmall, beforeLarge)
	}

	// Snap: a physical performance evaluation, so the image diameter clips and
	// the before-merit changes.
	runSnap := func(doc string) float64 {
		t.Helper()
		out, errOut, exit := runCLI(t, []string{"optimize", "snap"}, doc)
		if exit != 0 {
			t.Fatalf("optimize snap exited %d\nstderr:\n%s", exit, errOut)
		}
		var parsed types.Output
		if err := yaml.Unmarshal([]byte(out), &parsed); err != nil {
			t.Fatalf("snap output yaml.Unmarshal: %v", err)
		}
		if parsed.OptResults == nil || parsed.OptResults.Snap == nil {
			t.Fatalf("missing opt_results.snap")
		}
		return parsed.OptResults.Snap.BeforeMerit
	}
	snapSmall := runSnap(small)
	snapLarge := runSnap(large)
	if math.Abs(snapSmall-snapLarge) <= 1e-9*math.Max(1, math.Abs(snapLarge)) {
		t.Errorf("snap BeforeMerit with image diameter 5 = %v, unclipped = %v; snap is not physical", snapSmall, snapLarge)
	}

	// Seed handover/selection model: physical as well.
	modelMerit := func(doc string) float64 {
		t.Helper()
		var input types.Input
		if err := yaml.Unmarshal([]byte(doc), &input); err != nil {
			t.Fatalf("yaml.Unmarshal: %v", err)
		}
		gc, _ := openGlass(&input, "")
		model, err := seedDocumentModel(&input, gc)
		if err != nil {
			t.Fatalf("seedDocumentModel: %v", err)
		}
		return model.EvaluateMerit(model.InitialState())
	}
	seedSmall := modelMerit(small)
	seedLarge := modelMerit(large)
	if math.Abs(seedSmall-seedLarge) <= 1e-9*math.Max(1, math.Abs(seedLarge)) {
		t.Errorf("seed model merit with image diameter 5 = %v, unclipped = %v; seed selection is not physical", seedSmall, seedLarge)
	}
	// The seed model's physical merit must agree with snap's physical merit.
	if math.Abs(seedSmall-snapSmall) > 1e-9*math.Max(1, math.Abs(snapSmall)) {
		t.Errorf("seed physical merit %v != snap physical merit %v", seedSmall, snapSmall)
	}
}
