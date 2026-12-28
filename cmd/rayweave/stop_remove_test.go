package main

import (
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/onohiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

// stopRemoveSystem is a hand-built physical-stop document that also names the
// stop in every setting the removal has to repair: the pass-through target, an
// explicit ray path, a diameter variable, an edge-thickness constraint, a
// power-solve surface and a merit surface_set. The stop's own diameter defines
// the beam (no chief.aperture), so remove must write the entrance-pupil
// diameter.
const stopRemoveSystem = `glass_catalog:
  entries: []
configs:
  - id: cfg1
    active: true
    fields:
      - {id: 0, angle_deg: 0, weight: 1}
      - {id: 1, angle_deg: 3, weight: 1}
    wavelengths:
      - {id: 0, value: 0.0005876, weight: 1}
    surfaces:
      - {id: 1, type: sphere, radius: 50, thickness: 5, material: {nd: 1.5, vd: 50}, diameter: 30}
      - {id: 2, type: sphere, radius: -50, thickness: 4, material: AIR, diameter: 30}
      - {id: 5, type: sphere, thickness: 2, material: AIR, diameter: 8, role: stop}
      - {id: 3, type: sphere, radius: 50, thickness: 5, material: {nd: 1.5, vd: 50}, diameter: 30}
      - {id: 4, type: sphere, thickness: 100, material: AIR, diameter: 30}
    merit:
      type: spot_rms
      terms:
        - {kind: spot_rms, field: 0, wavelength: 0.0005876, weight: 1}
        - {kind: glass_role, field: 0, wavelength: 0.0005876, surface_set: [5, 1], weight: 0.1}
chief:
  reference_surface: 4
  fields:
    - {angle: 0, direction: [0, 1]}
    - {angle: 3, direction: [0, 1]}
  pupil:
    mode: aperture_stop
    stop_surface: 5
  num_rays: 64
  pass_through: {surface: 5, coordinate: [0, 0, 0]}
rays:
  rays:
    - id: r1
      wavelength: 0.0005876
      initial: {origin: [0, 0, -1000], direction: [0, 0, 1]}
      path: [0, 1, 2, 5, 3, 4]
optimization:
  variables:
    - {name: stop_d, target: {type: surface, id: 5, param: diameter}, min: 1, max: 20, active: true}
    - {name: s1_c, target: {type: surface, id: 1, param: curvature}, min: 0, max: 0.1, active: true}
  constraints:
    - {id: c1, kind: inequality_upper, measure: edge_thickness, surface: 5, back_surface: 3, target: 1, weight: 1, active: true}
  power_solve:
    enabled: true
    surfaces: [1, 5]
`

// TestStopRemoveRestoresPlaneAndRepairsReferences: removing the physical stop
// merges the air gap, declares the stop's paraxial image and drops every
// setting that named the deleted ID (with a warning), while the path loses the
// ID and the surviving interactions keep theirs.
func TestStopRemoveRestoresPlaneAndRepairsReferences(t *testing.T) {
	out := runStopWithArgs(t, "remove", nil, []byte(stopRemoveSystem))
	var doc types.Output
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("yaml.Unmarshal: %v", err)
	}
	if doc.Chief == nil || doc.Chief.Pupil == nil || doc.Chief.Pupil.Mode != types.PupilModeEntrancePupilPosition {
		t.Fatalf("pupil = %+v, want entrance_pupil_position", doc.Chief)
	}
	if doc.Chief.Pupil.AxialPosition == nil {
		t.Fatal("axial_position is not set")
	}
	if doc.Chief.Aperture == nil || doc.Chief.Aperture.EntrancePupilDiameter <= 0 {
		t.Fatalf("aperture = %+v, want the stop's entrance-pupil diameter", doc.Chief.Aperture)
	}

	surfaces := doc.Configs[0].Surfaces
	want := []int{1, 2, 3, 4}
	if len(surfaces) != len(want) {
		t.Fatalf("surfaces = %+v, want ids %v", surfaces, want)
	}
	for i, id := range want {
		if surfaces[i].ID != id {
			t.Fatalf("surface %d id = %d, want %d", i, surfaces[i].ID, id)
		}
	}
	if math.Abs(surfaces[1].Thickness-6) > 1e-9 {
		t.Errorf("surface 2 thickness = %v, want 6 (the merged 4+2 gap)", surfaces[1].Thickness)
	}

	res := doc.StopRemoveResult
	if res == nil {
		t.Fatal("stop_remove_result is missing")
	}
	if res.Configs[0].RemovedSurface != 5 || math.Abs(res.Configs[0].RemovedDiameter-8) > 1e-9 {
		t.Errorf("removed = %+v, want surface 5 diameter 8", res.Configs[0])
	}
	if math.Abs(res.Configs[0].MergedThickness-6) > 1e-9 {
		t.Errorf("merged thickness = %v, want 6", res.Configs[0].MergedThickness)
	}
	if math.Abs(res.EntrancePupil.AxialPosition-*doc.Chief.Pupil.AxialPosition) > 1e-9 {
		t.Errorf("report pupil Z = %v, declaration = %v", res.EntrancePupil.AxialPosition, *doc.Chief.Pupil.AxialPosition)
	}

	if doc.Stop != nil {
		t.Errorf("stop section = %+v, want it removed", doc.Stop)
	}
	if doc.Chief.PassThrough != nil {
		t.Errorf("chief.pass_through = %+v, want it removed", doc.Chief.PassThrough)
	}
	if doc.Rays == nil || len(doc.Rays.Rays) != 1 || !reflect.DeepEqual(doc.Rays.Rays[0].Path, []int{0, 1, 2, 3, 4}) {
		t.Errorf("ray path = %+v, want [0 1 2 3 4]", doc.Rays)
	}
	if opt := doc.Optimization; opt == nil {
		t.Fatal("optimization section disappeared")
	} else {
		if len(opt.Variables) != 1 || opt.Variables[0].Name != "s1_c" {
			t.Errorf("variables = %+v, want only s1_c", opt.Variables)
		}
		if len(opt.Constraints) != 0 {
			t.Errorf("constraints = %+v, want none", opt.Constraints)
		}
		if opt.PowerSolve == nil || !reflect.DeepEqual(opt.PowerSolve.Surfaces, []int{1}) {
			t.Errorf("power_solve = %+v, want surfaces [1]", opt.PowerSolve)
		}
	}
	terms := doc.Configs[0].Merit.Terms
	if len(terms) != 2 || !reflect.DeepEqual(terms[1].SurfaceSet, []int{1}) {
		t.Errorf("merit surface_set = %+v, want [1]", terms)
	}
	if len(doc.ChiefRays) != 0 || doc.ParaxialResult != nil {
		t.Errorf("computed results were not stripped")
	}
	if len(res.Warnings) == 0 {
		t.Error("no warnings for the repaired references")
	}
}

// TestStopRemoveRoundTripsInsert: insert then remove returns the original
// surfaces and the declared pupil (the stop's image is the requested plane).
func TestStopRemoveRoundTripsInsert(t *testing.T) {
	inserted := runStopWithArgs(t, "insert", nil, []byte(stopTestSystem))
	removed := runStopWithArgs(t, "remove", nil, inserted)

	var doc types.Output
	if err := yaml.Unmarshal(removed, &doc); err != nil {
		t.Fatalf("yaml.Unmarshal: %v", err)
	}
	if doc.Chief == nil || doc.Chief.Pupil == nil || doc.Chief.Pupil.Mode != types.PupilModeEntrancePupilPosition {
		t.Fatalf("pupil = %+v, want entrance_pupil_position", doc.Chief)
	}
	if doc.Chief.Pupil.AxialPosition == nil || math.Abs(*doc.Chief.Pupil.AxialPosition-6) > 1e-3 {
		t.Errorf("axial_position = %v, want 6", doc.Chief.Pupil.AxialPosition)
	}
	if doc.Chief.Aperture == nil || math.Abs(doc.Chief.Aperture.EntrancePupilDiameter-10) > 1e-9 {
		t.Errorf("aperture = %+v, want the stated 10 mm EPD", doc.Chief.Aperture)
	}

	surfaces := doc.Configs[0].Surfaces
	if len(surfaces) != 4 || surfaces[0].ID != 1 || surfaces[3].ID != 4 {
		t.Fatalf("surfaces = %+v, want the original four", surfaces)
	}
	wantThickness := []float64{5, 5, 5, 100}
	for i, v := range wantThickness {
		if math.Abs(surfaces[i].Thickness-v) > 1e-6 {
			t.Errorf("surface %d thickness = %v, want %v", surfaces[i].ID, surfaces[i].Thickness, v)
		}
	}
	if doc.StopRemoveResult == nil || doc.StopInsertResult != nil {
		t.Errorf("results = remove %v / insert %v, want only stop_remove_result", doc.StopRemoveResult, doc.StopInsertResult)
	}
}

// TestStopRemoveDryRunLeavesDocumentAlone: the preview reports the removal but
// keeps the stop and its references.
func TestStopRemoveDryRunLeavesDocumentAlone(t *testing.T) {
	out := runStopWithArgs(t, "remove", []string{"--dry-run"}, []byte(stopRemoveSystem))
	var doc types.Output
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("yaml.Unmarshal: %v", err)
	}
	if len(doc.Configs[0].Surfaces) != 5 || doc.Configs[0].Surfaces[2].ID != 5 {
		t.Errorf("dry run changed the surfaces: %+v", doc.Configs[0].Surfaces)
	}
	if doc.Chief == nil || doc.Chief.Pupil == nil || doc.Chief.Pupil.Mode != types.PupilModeApertureStop {
		t.Errorf("dry run changed the pupil: %+v", doc.Chief)
	}
	if doc.StopRemoveResult == nil || !doc.StopRemoveResult.DryRun {
		t.Errorf("stop_remove_result = %+v, want dry_run: true", doc.StopRemoveResult)
	}
}

// TestStopRequiresAnAction: stop is not runnable without a sub-subcommand, and
// the insert-only flags are rejected by remove.
func TestStopRequiresAnAction(t *testing.T) {
	if _, stderr, exit := runCLI(t, []string{"stop"}, ""); exit == 0 ||
		!strings.Contains(stderr, "stop needs an action") {
		t.Errorf("bare stop: exit %d, stderr %q", exit, stderr)
	}
	if _, stderr, exit := runCLI(t, []string{"stop", "bogus"}, ""); exit == 0 ||
		!strings.Contains(stderr, "unknown stop action") {
		t.Errorf("unknown action: exit %d, stderr %q", exit, stderr)
	}
	if _, stderr, exit := runCLI(t, []string{"stop", "remove", "--anchor", "rear"}, stopRemoveSystem); exit == 0 ||
		!strings.Contains(stderr, "only apply to 'stop insert'") {
		t.Errorf("remove --anchor: exit %d, stderr %q", exit, stderr)
	}
	if _, stderr, exit := runCLI(t, []string{"stop", "remove", "--id", "7"}, stopRemoveSystem); exit == 0 ||
		!strings.Contains(stderr, "only apply to 'stop insert'") {
		t.Errorf("remove --id: exit %d, stderr %q", exit, stderr)
	}
}

// TestStopHelpLevels: help stop is the overview, help stop insert|remove the
// detail, and the sub-subcommand form reaches the same text.
func TestStopHelpLevels(t *testing.T) {
	cases := []struct {
		args []string
		want []string
	}{
		{[]string{"help", "stop"}, []string{"stop insert", "stop remove", "Common options"}},
		{[]string{"--help", "stop"}, []string{"Common options"}},
		{[]string{"stop", "--help"}, []string{"Common options"}},
		{[]string{"help", "stop", "insert"}, []string{"stop insert", "stop_insert_result", "--anchor"}},
		{[]string{"help", "stop", "remove"}, []string{"stop remove", "stop_remove_result", "chief --epz"}},
		{[]string{"stop", "insert", "--help"}, []string{"stop insert", "stop_insert_result"}},
		{[]string{"stop", "remove", "--help"}, []string{"stop remove", "stop_remove_result"}},
	}
	for _, tc := range cases {
		out, _, exit := runCLI(t, tc.args, "")
		if exit != 0 {
			t.Errorf("%v: exit %d", tc.args, exit)
			continue
		}
		for _, want := range tc.want {
			if !strings.Contains(out, want) {
				t.Errorf("%v: output does not contain %q", tc.args, want)
			}
		}
	}
}

// stopZoomSystem is a two-position document with different air gaps; insert
// places one physical stop per config, and remove must restore each position's
// own delivered pupil (the reference config at the document level).
const stopZoomSystem = `glass_catalog:
  entries: []
configs:
  - id: cfg1
    active: true
    fields:
      - {id: 0, angle_deg: 0, weight: 1}
      - {id: 1, angle_deg: 3, weight: 1}
    wavelengths:
      - {id: 0, value: 0.0005876, weight: 1}
    surfaces:
      - {id: 1, type: sphere, radius: 50, thickness: 5, material: {nd: 1.5, vd: 50}, diameter: 30}
      - {id: 2, type: sphere, radius: -50, thickness: 5, material: AIR, diameter: 30}
      - {id: 3, type: sphere, radius: 50, thickness: 5, material: {nd: 1.5, vd: 50}, diameter: 30}
      - {id: 4, type: sphere, thickness: 100, material: AIR, diameter: 30}
  - id: cfg2
    active: true
    fields:
      - {id: 0, angle_deg: 0, weight: 1}
      - {id: 1, angle_deg: 3, weight: 1}
    wavelengths:
      - {id: 0, value: 0.0005876, weight: 1}
    surfaces:
      - {id: 1, type: sphere, radius: 50, thickness: 5, material: {nd: 1.5, vd: 50}, diameter: 30}
      - {id: 2, type: sphere, radius: -50, thickness: 8, material: AIR, diameter: 30}
      - {id: 3, type: sphere, radius: 50, thickness: 5, material: {nd: 1.5, vd: 50}, diameter: 30}
      - {id: 4, type: sphere, thickness: 100, material: AIR, diameter: 30}
chief:
  reference_surface: 4
  fields:
    - {angle: 0, direction: [0, 1]}
    - {angle: 3, direction: [0, 1]}
  pupil:
    mode: entrance_pupil_position
    axial_position: 6
  aperture:
    entrance_pupil_diameter: 10
  num_rays: 64
`

// TestStopRemoveMultiConfigWritesEachPlane: removing a zoom document's physical
// stop declares each position's delivered entrance pupil, with --config
// choosing which one is the document-level declaration.
func TestStopRemoveMultiConfigWritesEachPlane(t *testing.T) {
	inserted := runStopWithArgs(t, "insert", nil, []byte(stopZoomSystem))
	removed := runStopWithArgs(t, "remove", []string{"--config", "cfg2"}, inserted)

	var doc types.Output
	if err := yaml.Unmarshal(removed, &doc); err != nil {
		t.Fatalf("yaml.Unmarshal: %v", err)
	}
	res := doc.StopRemoveResult
	if res == nil {
		t.Fatal("stop_remove_result is missing")
	}
	if res.ReferenceConfig != "cfg2" {
		t.Errorf("reference config = %q, want cfg2", res.ReferenceConfig)
	}
	if doc.Chief == nil || doc.Chief.Pupil == nil || doc.Chief.Pupil.AxialPosition == nil {
		t.Fatalf("chief.pupil = %+v, want a stated plane", doc.Chief)
	}
	if math.Abs(*doc.Chief.Pupil.AxialPosition-res.Configs[1].EntrancePupilZ) > 1e-9 {
		t.Errorf("top-level axial_position = %v, want cfg2's %v",
			*doc.Chief.Pupil.AxialPosition, res.Configs[1].EntrancePupilZ)
	}
	if doc.Configs[0].Pupil == nil || doc.Configs[0].Pupil.AxialPosition == nil {
		t.Fatalf("config cfg1 has no pupil override: %+v", doc.Configs[0].Pupil)
	}
	if math.Abs(*doc.Configs[0].Pupil.AxialPosition-res.Configs[0].EntrancePupilZ) > 1e-9 {
		t.Errorf("cfg1 override = %v, want %v", *doc.Configs[0].Pupil.AxialPosition, res.Configs[0].EntrancePupilZ)
	}
	for _, cfg := range doc.Configs {
		if len(cfg.Surfaces) != 4 {
			t.Errorf("config %s has %d surfaces, want the original 4", cfg.ID, len(cfg.Surfaces))
		}
	}
}
