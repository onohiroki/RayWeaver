# Ruby DSL for samples/polychromatic-4wl-input.yaml (surface/glass defaults omitted)
doc = document

doc.section(:metadata).notes = "Four-wavelength (d/F/C/g) polychromatic evaluation and optimisation sample.\nThe design table carries explicit weights (d=1, F=1, C=1, g=0.5); the merit\nuses a white spot plus axial and secondary colour, and the image plane is\nsolved at the wavelength-weighted white focus. The singlet is intentionally\nsimple so the colour numbers are easy to read; it is the input of\npolychromatic-demo.rb. A D65 spectrum is also declared so\n--wavelength-set spectral works with the same document.\n"

doc.spectrum = { curve: "D65", range: [400, 700], step: 10, optimize_step: 10 }

doc.glass_catalog = {}

doc.chief = {
  pupil: { mode: "aperture_stop", stop_surface: 1 },
  reference_surface: 3,
  reference_wavelength: 0.00058756,
  num_rays: 64,
  fields: [
    { id: 0, angle: 0 },
    { id: 1, angle: 10 },
  ],
}

config id: "visible", name: "Four-line visible", weight: 1, active: true do |cfg|
  field id: 0, angle_deg: 0, weight: 1
  field angle_deg: 10, weight: 1
  wavelength id: 0, value: 0.00058756, label: "d", weight: 1.0
  wavelength value: 0.00048613, label: "F", weight: 1.0
  wavelength value: 0.00065627, label: "C", weight: 1.0
  wavelength value: 0.00043583, label: "g", weight: 0.5
  surface 1, 50, 8, { nd: 1.5168, vd: 64.17 }, diameter: 20
  surface 2, -50, 42, diameter: 20
  surface 3, 0, 10, computed_diameter: 40
  cfg.merit = {
    terms: [
      { kind: "polychromatic_spot_rms", field: 0, wavelength_set: "design", weight: 1.0 },
      { kind: "axial_color", wavelength: 0.00048613, comparison_wavelength: 0.00065627, weight: 10.0 },
      { kind: "secondary_spectrum", wavelength: 0.00048613, comparison_wavelength: 0.00065627, wavelength_set: "design", weight: 10.0 },
    ],
  }
end

doc.optimization = {
  method: "dls",
  max_iter: 2,
  num_rays: 32,
  wavelength_normalization: "sum",
  back_focus_solve: { enabled: true, type: "white", objective: "spot", wavelength_set: "design", weight_type: "uniform", num_rays: 32 },
  variables: [
    { name: "s1_curvature", target: { type: "surface", id: 1, param: "curvature" }, min: 0.01, max: 0.04, active: true },
  ],
}

puts doc.to_yaml
