package main

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

// TestScalePolynomialAsphereCoefficients guards the polynomial-asphere scaling
// law: a_n*h^n must scale as s, so a_n -> a_n/s^(n-1).  Multiplying instead
// (the old behaviour) destroys the asphere and clips every off-axis ray.
func TestScalePolynomialAsphereCoefficients(t *testing.T) {
	yamlData := `glass_catalog:
  entries:
    - {type: model, name: N-BK7, nd: 1.5168, vd: 64.17}
configs:
  - id: cfg1
    active: true
    surfaces:
      - {id: 1, type: asphere_polynomial, radius: 60.0, conic: -0.5, thickness: 6.0, material: N-BK7, diameter: 30.0, coefficients: [1.0e-4, -2.0e-7, 0.0]}
      - {id: 2, type: sphere, radius: -80.0, thickness: 90.0, material: AIR, diameter: 30.0}
      - {id: 3, type: sphere, radius: 0, thickness: 0, material: AIR, diameter: 30.0}
`
	out := runScaleWithArgs(t, []string{"--efl", "40"}, []byte(yamlData))

	var doc struct {
		Configs []types.Config `yaml:"configs"`
	}
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("yaml.Unmarshal scaled: %v", err)
	}
	got := doc.Configs[0].Surfaces[0]
	s := got.Thickness / 6.0
	wantA4 := 1.0e-4 / math.Pow(s, 3)
	wantA6 := -2.0e-7 / math.Pow(s, 5)
	if math.Abs(got.Coefficients[0]-wantA4) > 1e-18 {
		t.Errorf("a4 = %g, want %g", got.Coefficients[0], wantA4)
	}
	if math.Abs(got.Coefficients[1]-wantA6) > 1e-24 {
		t.Errorf("a6 = %g, want %g", got.Coefficients[1], wantA6)
	}

	// The physical sag must be scale-invariant: sag'(s*h) = s*sag(h).
	var orig struct {
		Configs []types.Config `yaml:"configs"`
	}
	if err := yaml.Unmarshal([]byte(yamlData), &orig); err != nil {
		t.Fatalf("yaml.Unmarshal original: %v", err)
	}
	origSag := surface.SagFunc(orig.Configs[0].Surfaces[0])
	newSag := surface.SagFunc(got)
	for _, h := range []float64{1, 5, 10} {
		if want, have := s*origSag(h), newSag(s*h); math.Abs(want-have) > 1e-9*math.Max(1, math.Abs(want)) {
			t.Errorf("sag at h=%g: scaled %g, want %g", h, have, want)
		}
	}
}

// TestScaleZernikeAsphereCoefficients checks that a Zernike asphere's
// coefficients stay put while the normalisation radius scales: the normalised
// coordinate h/norm_radius is unchanged.
func TestScaleZernikeAsphereCoefficients(t *testing.T) {
	yamlData := `glass_catalog:
  entries:
    - {type: model, name: N-BK7, nd: 1.5168, vd: 64.17}
configs:
  - id: cfg1
    active: true
    surfaces:
      - {id: 1, type: asphere_zernike, radius: 60.0, conic: 0, thickness: 6.0, material: N-BK7, diameter: 30.0, norm_radius: 12.0, coefficients: [1.0e-3, 2.0e-4, -3.0e-5]}
      - {id: 2, type: sphere, radius: -80.0, thickness: 90.0, material: AIR, diameter: 30.0}
      - {id: 3, type: sphere, radius: 0, thickness: 0, material: AIR, diameter: 30.0}
`
	out := runScaleWithArgs(t, []string{"--efl", "40"}, []byte(yamlData))

	var doc struct {
		Configs []types.Config `yaml:"configs"`
	}
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("yaml.Unmarshal scaled: %v", err)
	}
	got := doc.Configs[0].Surfaces[0]
	s := got.Thickness / 6.0
	want := []float64{1.0e-3, 2.0e-4, -3.0e-5}
	for i := range want {
		if got.Coefficients[i] != want[i] {
			t.Errorf("coefficient[%d] = %g, want %g", i, got.Coefficients[i], want[i])
		}
	}
	if math.Abs(got.NormRadius-12.0*s) > 1e-12 {
		t.Errorf("norm_radius = %g, want %g", got.NormRadius, 12.0*s)
	}
}

// TestScaleRadialPolynomialAndThinLens checks the radial polynomial coefficient
// law a_i -> a_i / s^i (for h^(i+1)) and thin-lens focal length scaling.
func TestScaleRadialPolynomialAndThinLens(t *testing.T) {
	yamlData := `glass_catalog:
  entries:
    - {type: model, name: N-BK7, nd: 1.5168, vd: 64.17}
configs:
  - id: cfg1
    active: true
    surfaces:
      - {id: 1, type: radial_polynomial, radius: 60.0, conic: -0.5, thickness: 6.0, material: N-BK7, diameter: 30.0, coefficients: [0.0, 0.0, -0.0008, 0.00002, -1.0e-7]}
      - {id: 2, type: thin_lens, focal_length: 20.0, thickness: 10.0, material: AIR, diameter: 30.0, design_wavelength: 0.00055}
      - {id: 3, type: sphere, radius: 0, thickness: 0, material: AIR, diameter: 30.0}
`
	out := runScaleWithArgs(t, []string{"--efl", "40"}, []byte(yamlData))

	var doc struct {
		Configs []types.Config `yaml:"configs"`
	}
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("yaml.Unmarshal scaled: %v", err)
	}
	radial := doc.Configs[0].Surfaces[0]
	thin := doc.Configs[0].Surfaces[1]
	s := radial.Thickness / 6.0
	want := []float64{0, 0, -0.0008 / math.Pow(s, 2), 0.00002 / math.Pow(s, 3), -1.0e-7 / math.Pow(s, 4)}
	for i := range want {
		if math.Abs(radial.Coefficients[i]-want[i]) > 1e-14*math.Max(1, math.Abs(want[i])) {
			t.Errorf("radial coefficient[%d] = %g, want %g", i, radial.Coefficients[i], want[i])
		}
	}
	if math.Abs(thin.FocalLength-20.0*s) > 1e-12 {
		t.Errorf("thin lens focal_length = %g, want %g", thin.FocalLength, 20.0*s)
	}
	if math.Abs(thin.DesignWavelength-0.00055) > 1e-15 {
		t.Errorf("thin lens design_wavelength = %g, want 0.00055", thin.DesignWavelength)
	}

	// Physical sag must scale with s.
	var orig struct {
		Configs []types.Config `yaml:"configs"`
	}
	if err := yaml.Unmarshal([]byte(yamlData), &orig); err != nil {
		t.Fatalf("yaml.Unmarshal original: %v", err)
	}
	origSag := surface.SagFunc(orig.Configs[0].Surfaces[0])
	newSag := surface.SagFunc(radial)
	for _, h := range []float64{1, 5, 10} {
		if w, have := s*origSag(h), newSag(s*h); math.Abs(w-have) > 1e-9*math.Max(1, math.Abs(w)) {
			t.Errorf("radial sag at h=%g: scaled %g, want %g", h, have, w)
		}
	}
}

// TestScalePhaseFresnelAndHolographic checks phase-surface scaling: a phase
// normalized by a radius keeps its dimensionless phase coefficients while the
// radius scales, an unnormalised phase scales its coefficients, the optional
// even-polynomial base sag scales like an asphere, and hologram source points
// scale as lengths.
func TestScalePhaseFresnelAndHolographic(t *testing.T) {
	yamlData := `glass_catalog:
  entries:
    - {type: model, name: N-BK7, nd: 1.5168, vd: 64.17}
configs:
  - id: cfg1
    active: true
    surfaces:
      - {id: 1, type: sphere, radius: 60.0, conic: 0, thickness: 6.0, material: N-BK7, diameter: 30.0}
      - {id: 2, type: phase_fresnel, conic: 0, thickness: 4.0, material: AIR, diameter: 30.0, norm_radius: 15.0, coefficients: [1.0e-5], phase_coefficients: [100.0, -2.0], design_wavelength: 0.00055, diffraction_order: 1}
      - {id: 3, type: phase_fresnel, conic: 0, thickness: 4.0, material: AIR, phase_coefficients: [100.0, -2.0], design_wavelength: 0.00055, diffraction_order: 1}
      - {id: 4, type: sphere, radius: 0, conic: 0, thickness: 5.0, material: AIR, diameter: 30.0, holographic: {ref_pt: [0, 0, -100], ref_virtual: false, obj_pt: [1, 2, 50], obj_virtual: true}, design_wavelength: 0.00055}
      - {id: 5, type: sphere, radius: -80.0, thickness: 90.0, material: AIR, diameter: 30.0}
      - {id: 6, type: sphere, radius: 0, thickness: 0, material: AIR, diameter: 30.0}
`
	out := runScaleWithArgs(t, []string{"--efl", "40"}, []byte(yamlData))

	var doc struct {
		Configs []types.Config `yaml:"configs"`
	}
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("yaml.Unmarshal scaled: %v", err)
	}
	s := doc.Configs[0].Surfaces[0].Thickness / 6.0
	normed := doc.Configs[0].Surfaces[1]
	if math.Abs(normed.NormRadius-15.0*s) > 1e-12 {
		t.Errorf("norm_radius = %g, want %g", normed.NormRadius, 15.0*s)
	}
	if normed.PhaseCoefficients[0] != 100.0 || normed.PhaseCoefficients[1] != -2.0 {
		t.Errorf("normalized phase coefficients = %v, want unchanged", normed.PhaseCoefficients)
	}
	if want := 1.0e-5 / math.Pow(s, 3); math.Abs(normed.Coefficients[0]-want) > 1e-18 {
		t.Errorf("phase base coefficient = %g, want %g", normed.Coefficients[0], want)
	}
	unnormed := doc.Configs[0].Surfaces[2]
	wantP0 := 100.0 / math.Pow(s, 2)
	wantP1 := -2.0 / math.Pow(s, 4)
	if math.Abs(unnormed.PhaseCoefficients[0]-wantP0) > 1e-9 || math.Abs(unnormed.PhaseCoefficients[1]-wantP1) > 1e-11 {
		t.Errorf("unnormalized phase coefficients = %v, want [%g %g]", unnormed.PhaseCoefficients, wantP0, wantP1)
	}
	h := doc.Configs[0].Surfaces[3].Holographic
	if h == nil {
		t.Fatal("holographic surface lost its element")
	}
	if math.Abs(h.RefPt.Z-(-100*s)) > 1e-12 || math.Abs(h.ObjPt.X-1*s) > 1e-12 ||
		math.Abs(h.ObjPt.Y-2*s) > 1e-12 || math.Abs(h.ObjPt.Z-50*s) > 1e-12 || !h.ObjVirtual {
		t.Errorf("scaled holographic element = %+v, want points scaled by %g", h, s)
	}
	// The physical sag of the phase base scales with s.
	var orig struct {
		Configs []types.Config `yaml:"configs"`
	}
	if err := yaml.Unmarshal([]byte(yamlData), &orig); err != nil {
		t.Fatalf("yaml.Unmarshal original: %v", err)
	}
	origSag := surface.SagFunc(orig.Configs[0].Surfaces[1])
	newSag := surface.SagFunc(normed)
	for _, r := range []float64{1, 5, 10} {
		if want, have := s*origSag(r), newSag(s*r); math.Abs(want-have) > 1e-9*math.Max(1, math.Abs(want)) {
			t.Errorf("phase sag at r=%g: scaled %g, want %g", r, have, want)
		}
	}
}

// TestScaleFieldLengths checks that image-height field definitions, object
// distances and a virtual pupil are scaled with the system.
func TestScaleFieldLengths(t *testing.T) {
	yamlData := `glass_catalog:
  entries:
    - {type: model, name: N-BK7, nd: 1.5168, vd: 64.17}
configs:
  - id: cfg1
    active: true
    fields:
      - {id: 0, angle_deg: 0, weight: 1}
      - {id: 1, image_height: 10.0, weight: 1}
    pupil:
      mode: entrance_pupil_position
      axial_position: 15.0
    aperture:
      entrance_pupil_diameter: 6.0
    surfaces:
      - {id: 1, type: sphere, radius: 50.0, thickness: 5.0, material: N-BK7, diameter: 30.0}
      - {id: 2, type: sphere, radius: -50.0, thickness: 100.0, material: AIR, diameter: 30.0}
      - {id: 3, type: sphere, radius: 0, thickness: 0, material: AIR, diameter: 30.0}
chief:
  fields:
    - {angle: 0}
    - {image_height: 10.0}
  reference_surface: 3
  pupil:
    mode: entrance_pupil_position
    axial_position: 20.0
  aperture:
    entrance_pupil_diameter: 8.0
`
	out := runScaleWithArgs(t, []string{"--efl", "40"}, []byte(yamlData))

	var doc types.Input
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("yaml.Unmarshal scaled: %v", err)
	}
	s := doc.Configs[0].Surfaces[0].Thickness / 5.0
	if got := doc.Configs[0].Fields[1].ImageHeight; math.Abs(got-10*s) > 1e-12 {
		t.Errorf("config field image_height = %g, want %g", got, 10*s)
	}
	if doc.Chief == nil {
		t.Fatal("chief section missing")
	}
	if got := doc.Chief.Fields[1].ImageHeight; math.Abs(got-10*s) > 1e-12 {
		t.Errorf("chief field image_height = %g, want %g", got, 10*s)
	}
	if doc.Chief.Pupil == nil || doc.Chief.Pupil.AxialPosition == nil {
		t.Fatal("chief.pupil missing")
	}
	if got := *doc.Chief.Pupil.AxialPosition; math.Abs(got-20*s) > 1e-12 {
		t.Errorf("pupil axial_position = %g, want %g", got, 20*s)
	}
	if doc.Chief.Aperture == nil {
		t.Fatal("chief.aperture missing")
	}
	if got := doc.Chief.Aperture.EntrancePupilDiameter; math.Abs(got-8*s) > 1e-12 {
		t.Errorf("pupil diameter = %g, want %g", got, 8*s)
	}
	if doc.Configs[0].Pupil == nil || doc.Configs[0].Pupil.AxialPosition == nil {
		t.Fatal("configs[0].pupil missing")
	}
	if got := *doc.Configs[0].Pupil.AxialPosition; math.Abs(got-15*s) > 1e-12 {
		t.Errorf("config pupil axial_position = %g, want %g", got, 15*s)
	}
	if doc.Configs[0].Aperture == nil ||
		math.Abs(doc.Configs[0].Aperture.EntrancePupilDiameter-6*s) > 1e-12 {
		t.Errorf("config pupil diameter = %+v, want %g", doc.Configs[0].Aperture, 6*s)
	}
}
