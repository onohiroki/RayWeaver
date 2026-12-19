# Ruby DSL for samples/glass-attraction-demo-input.yaml (surface/glass defaults omitted)
doc = document

doc.section(:metadata).notes = "Self-contained Cooke triplet with a 12-glass inline real-glass catalog.\nS3/S6 nd/vd variables, glass_attraction enabled. 3 fields (0/16/24 deg),\n4 wavelengths (g/F/d/C). Input of glass-attraction-demo.rb.\n"

glass "N-BK7", nd: 1.5168, vd: 64.17
glass "N-SK16", nd: 1.62041, vd: 60.32
glass "SK18", nd: 1.63854, vd: 55.42
glass "N-SSK8", nd: 1.61821, vd: 49.61
glass "N-BAF10", nd: 1.67003, vd: 47.11
glass "N-SF2", nd: 1.64769, vd: 33.82
glass "SF12", nd: 1.64831, vd: 33.84
glass "N-SF5", nd: 1.67268, vd: 32.21
glass "N-SF6", nd: 1.80518, vd: 25.43
glass "N-SF8", nd: 1.68893, vd: 31.16
glass "F2", nd: 1.62004, vd: 36.37
glass "LF5", nd: 1.58144, vd: 40.85

doc.chief = {
  pupil: { mode: "aperture_stop", stop_surface: 4 },
  pass_through: { surface: 4 },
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
  max_iter: 300,
  mu: 0.01,
  tol: 0.0001,
  epsilon: 0.0001,
  num_rays: 256,
  mu_con_max: 50.0,
  grid_margin: 1.0,
  variables: [
    { name: "s3_nd", target: { type: "surface", id: 3, param: "nd" }, min: 1.4, max: 1.9, active: true },
    { name: "s3_vd", target: { type: "surface", id: 3, param: "vd" }, min: 20.0, max: 80.0, active: true },
    { name: "s6_nd", target: { type: "surface", id: 6, param: "nd" }, min: 1.4, max: 1.9, active: true },
    { name: "s6_vd", target: { type: "surface", id: 6, param: "vd" }, min: 20.0, max: 80.0, active: true },
  ],
  glass_attraction: {
    enabled: true,
    weight_from: 1.0,
    weight_to: 15.0,
    metric: "iteration",
    curve: "linear",
    anchor_from: 1,
    anchor_to: 100,
    kernel: "distance",
    sigma_nd: 0.1,
    sigma_vd: 10.0,
    sensitivity_weighted: true,
    sensitivity_ema: 0.6,
    sensitivity_power: 1.0,
    sensitivity_ref: "mean",
  },
}

config id: 0, name: "nominal", active: true do |cfg|
  field id: 0, angle_deg: 0.0, weight: 1.0
  field angle_deg: 16.0, weight: 1.0
  field angle_deg: 24.0, weight: 0.5
  wavelength id: 0, value: 0.0004358, weight: 1.0
  wavelength value: 0.0004861, weight: 1.0
  wavelength value: 0.0005876, weight: 1.0
  wavelength value: 0.0006563, weight: 1.0
  surface 1, 10.2871491742, 1.524, { key: "N-BK7" }, diameter: 10.0
  surface 2, -239.3967954752, 2.3368, diameter: 10.0
  surface 3, -12.826987173, 0.508, { nd: 1.63854, vd: 55.42 }, diameter: 6.0
  surface 4, 10.5917184406, 1.4986, diameter: 6.0
  surface 5, 0.0, 1.016, diameter: 3.7825297358
  surface 6, 61.84562942, 1.524, { nd: 1.64831, vd: 33.84 }, diameter: 6.0
  surface 7, -10.0074859032, 21.36695183553, diameter: 6.0
  surface 8, 0.0, 0.0
  cfg.merit = {
    type: "",
    terms: [
      { kind: "spot_rms", field: 0, wavelength: 0.0005876, weight: 1.0 },
      { kind: "spot_rms", field: 1, wavelength: 0.0005876, weight: 1.0 },
      { kind: "spot_rms", field: 2, wavelength: 0.0005876, weight: 0.5 },
      { kind: "lateral_color", field: 0, wavelength: 0.0004358, comparison_wavelength: 0.0006563, weight: 1.0 },
      { kind: "lateral_color", field: 1, wavelength: 0.0004358, comparison_wavelength: 0.0006563, weight: 1.0 },
      { kind: "lateral_color", field: 2, wavelength: 0.0004358, comparison_wavelength: 0.0006563, weight: 0.5 },
      { kind: "longitudinal_color", wavelength: 0.0004358, comparison_wavelength: 0.0006563, weight: 1.0 },
    ],
  }
end

puts doc.to_yaml
