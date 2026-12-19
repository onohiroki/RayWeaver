# Ruby DSL for samples/us2645157-degraded-spotrms-input.yaml (surface/glass defaults omitted)
doc = document

doc.section(:metadata).notes = "The same degraded US2645157 triplet as us2645157-degraded-input.yaml but with the\nplain rotationally-symmetric `spot_rms`-only merit -- the \"old\" baseline\nthat optimize-demo.rb compares the off-axis spot merit kinds against.\n"

glass "SK18", nd: 1.63854, vd: 55.42
glass "SF12", nd: 1.64831, vd: 33.84

doc.chief = {
  pupil: { mode: "aperture_stop", stop_surface: 5 },
  fields: [
    { angle: 0.0, direction: [0, 1] },
    { angle: 16.0, direction: [0, 1] },
    { angle: 24.0, direction: [0, 1] },
  ],
  reference_surface: 8,
  reference_wavelength: 0.0005876,
  num_rays: 512,
  grid_type: "hex",
  dump_map: true,
}

doc.optimization = {
  method: "dls",
  variables: [
    { name: "s1_curvature", target: { type: "surface", id: 1, param: "curvature" }, min: 0.02, max: 0.3, active: true },
    { name: "s3_curvature", target: { type: "surface", id: 3, param: "curvature" }, min: -0.3, max: -0.01, active: true },
    { name: "s6_curvature", target: { type: "surface", id: 6, param: "curvature" }, min: 0.005, max: 0.5, active: true },
    { name: "s7_curvature", target: { type: "surface", id: 7, param: "curvature" }, min: -0.3, max: -0.01, active: true },
  ],
}

config id: 0, name: "degraded_start", active: true do |cfg|
  field id: 0, angle_deg: 0.0, weight: 1.0
  field angle_deg: 16.0, weight: 1.0
  field angle_deg: 24.0, weight: 0.5
  wavelength id: 0, value: 0.0004861, weight: 1.0
  wavelength value: 0.0005876, weight: 1.0
  wavelength value: 0.0006563, weight: 1.0
  surface curvature: 0.12, thickness: 1.524, material: { key: "SK18" }, computed_diameter: 10.0
  surface 2, -239.3967954752, 2.3368, computed_diameter: 10.0
  surface curvature: -0.05, thickness: 0.508, material: { key: "SF12" }, computed_diameter: 6.0
  surface 4, 10.5917184406, 1.4986, computed_diameter: 6.0
  surface 5, 0.0, 1.016, diameter: 3.7825297358
  surface curvature: 0.025, thickness: 1.524, material: { key: "SK18" }, computed_diameter: 6.0
  surface curvature: -0.15, thickness: 21.36695183553, computed_diameter: 6.0
  surface 8, 0.0, 0.0
  cfg.merit = {
    type: "weighted_sum",
    terms: [
      { kind: "spot_rms", field: 0, wavelength: 0.0004861, weight: 1.0 },
      { kind: "spot_rms", field: 0, wavelength: 0.0005876, weight: 1.0 },
      { kind: "spot_rms", field: 0, wavelength: 0.0006563, weight: 1.0 },
      { kind: "spot_rms", field: 1, wavelength: 0.0004861, weight: 1.0 },
      { kind: "spot_rms", field: 1, wavelength: 0.0005876, weight: 1.0 },
      { kind: "spot_rms", field: 1, wavelength: 0.0006563, weight: 1.0 },
      { kind: "spot_rms", field: 2, wavelength: 0.0004861, weight: 0.5 },
      { kind: "spot_rms", field: 2, wavelength: 0.0005876, weight: 0.5 },
      { kind: "spot_rms", field: 2, wavelength: 0.0006563, weight: 0.5 },
    ],
  }
end

puts doc.to_yaml
