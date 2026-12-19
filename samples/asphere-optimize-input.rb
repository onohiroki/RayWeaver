# Ruby DSL for samples/asphere-optimize-input.yaml (surface/glass defaults omitted)
doc = document

doc.section(:metadata).notes = "Singlet whose first surface is `asphere_polynomial` (the explicit aperture\nstop, chief.pupil.stop_surface: 1). DLS optimises the conic and a4/a6 asphere\ncoefficients (asphere variables) in addition to curvatures. Input of\nasphere-optimize-demo.rb, which compares a spherical-only optimisation\nagainst one that also varies the asphere.\n"

doc.chief = {
  pupil: { mode: "aperture_stop", stop_surface: 1 },
  pass_through: { surface: 1 },
  fields: [
    { angle: 0.0, direction: [0, 1] },
    { angle: 5.0, direction: [0, 1] },
  ],
  reference_surface: 3,
  reference_wavelength: 0.0005876,
  num_rays: 256,
  grid_type: "hex",
  dump_map: true,
}

doc.optimization = {
  method: "dls",
  max_iter: 300,
  num_rays: 256,
  grid_margin: 1.0,
  variables: [
    { name: "s1_curv", target: { type: "surface", id: 1, param: "curvature" }, min: -0.08, max: 0.08, active: true },
    { name: "s1_conic", target: { type: "surface", id: 1, param: "conic" }, min: -2.0, max: 2.0, active: true },
    { name: "s1_a4", target: { type: "surface", id: 1, param: "a4" }, min: -0.001, max: 0.001, active: true },
    { name: "s1_a6", target: { type: "surface", id: 1, param: "a6" }, min: -0.0001, max: 0.0001, active: true },
    { name: "s2_curv", target: { type: "surface", id: 2, param: "curvature" }, min: -0.08, max: 0.08, active: true },
  ],
}

config id: "cfg1", active: true do |cfg|
  field id: 0, angle_deg: 0.0, weight: 1.0
  field angle_deg: 5.0, weight: 1.0
  wavelength id: 0, value: 0.0005876, weight: 1.0
  surface type: "asphere_polynomial", curvature: 0.02, conic: 0.0, coefficients: [0.0, 0.0], thickness: 6.0, material: { type: "model", nd: 1.5168, vd: 64.17 }, diameter: 12.5
  surface curvature: -0.04, thickness: 45.0, diameter: 12.5
  surface curvature: 0.0, thickness: 0.0, diameter: 44.0
  cfg.merit = {
    type: "weighted_sum",
    terms: [
      { kind: "spot_rms", field: 0, wavelength: 0.0005876, weight: 1.0 },
      { kind: "spot_rms", field: 1, wavelength: 0.0005876, weight: 1.0 },
    ],
  }
end

puts doc.to_yaml
