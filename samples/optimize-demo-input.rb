# Ruby DSL for samples/optimize-demo-input.yaml (surface/glass defaults omitted)
doc = document

glass "SK18", nd: 1.63854, vd: 55.42
glass "SF12", nd: 1.64831, vd: 33.84

doc.optimization = {
  method: "dls",
  grid_margin: 1.0,
  variables: [
    { name: "s1_curvature", target: { type: "surface", id: 1, param: "curvature" }, min: -0.5, max: 0.5, active: true },
    { name: "s3_curvature", target: { type: "surface", id: 3, param: "curvature" }, min: -0.5, max: 0.5, active: true },
    { name: "s6_curvature", target: { type: "surface", id: 6, param: "curvature" }, min: -0.5, max: 0.5, active: true },
    { name: "s7_curvature", target: { type: "surface", id: 7, param: "curvature" }, min: -0.5, max: 0.5, active: true },
  ],
}

config id: 0, name: "nominal", active: true do |cfg|
  field id: 0, angle_deg: 0.0, weight: 1.0
  field angle_deg: 16.0, weight: 1.0
  field angle_deg: 24.0, weight: 0.5
  wavelength id: 0, value: 0.0004861, weight: 1.0
  wavelength value: 0.0005876, weight: 1.0
  wavelength value: 0.0006563, weight: 1.0
  surface 1, 10.2871491742, 1.524, { key: "SK18" }, diameter: 10.0
  surface 2, -239.3967954752, 2.3368, diameter: 10.0
  surface 3, -12.826987173, 0.508, { key: "SF12" }, diameter: 6.0
  surface 4, 10.5917184406, 1.4986, diameter: 6.0
  surface 5, 0.0, 1.016, diameter: 3.7825297358
  surface 6, 61.84562942, 1.524, { key: "SK18" }, diameter: 6.0
  surface 7, -10.0074859032, 21.36695183553, diameter: 6.0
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
