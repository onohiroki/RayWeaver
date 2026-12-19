# Ruby DSL for samples/glass-optimize-demo-input.yaml (surface/glass defaults omitted)
doc = document

doc.section(:metadata).notes = "3-lens 7-surface system (the real US2645157 Cooke triplet with the\nflint/crown glasses SWAPPED) with glass-model variables (nd/vd) for DLS\noptimisation. 3 fields (0/16/24 deg), 4 wavelengths (g/F/d/C). Demonstrates\nthe conditional merit_schedule (color_first -> full blend). Input of\nglass-optimize-demo.rb.\n"

glass "SK18", nd: 1.63854, vd: 55.42
glass "SF12", nd: 1.64831, vd: 33.84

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
  merit_schedule: {
    metric: "merit_ratio",
    curve: "linear",
    anchor_from: 1.0,
    anchor_to: 0.05,
    modes: [
      { name: "color_first", weight_from: 1.0, weight_to: 0.0 },
      { name: "full", weight_from: 0.0, weight_to: 1.0 },
    ],
  },
  variables: [
    { name: "s3_nd", target: { type: "surface", id: 3, param: "nd" }, min: 1.4, max: 1.9, active: true },
    { name: "s3_vd", target: { type: "surface", id: 3, param: "vd" }, min: 20.0, max: 80.0, active: true },
    { name: "s6_nd", target: { type: "surface", id: 6, param: "nd" }, min: 1.4, max: 1.9, active: true },
    { name: "s6_vd", target: { type: "surface", id: 6, param: "vd" }, min: 20.0, max: 80.0, active: true },
  ],
}

config id: 0, name: "nominal", active: true do |cfg|
  field id: 0, angle_deg: 0.0, weight: 1.0
  field angle_deg: 16.0, weight: 1.0
  field angle_deg: 24.0, weight: 0.5
  wavelength id: 0, value: 0.0004358, weight: 1.0
  wavelength value: 0.0004861, weight: 1.0
  wavelength value: 0.0005876, weight: 1.0
  wavelength value: 0.0006563, weight: 1.0
  surface 1, 10.2871491742, 1.524, { key: "SK18" }, diameter: 10.0
  surface 2, -239.3967954752, 2.3368, diameter: 10.0
  surface 3, -12.826987173, 0.508, { nd: 1.63854, vd: 55.42 }, diameter: 6.0
  surface 4, 10.5917184406, 1.4986, diameter: 6.0
  surface 5, 0.0, 1.016, diameter: 3.7825297358
  surface 6, 61.84562942, 1.524, { nd: 1.64831, vd: 33.84 }, diameter: 6.0
  surface 7, -10.0074859032, 21.36695183553, diameter: 6.0
  surface 8, 0.0, 0.0
  cfg.merit_modes = [
    {
      name: "color_first",
      terms: [
        { kind: "lateral_color", field: 0, wavelength: 0.0004358, comparison_wavelength: 0.0006563, weight: 1.0 },
        { kind: "lateral_color", field: 1, wavelength: 0.0004358, comparison_wavelength: 0.0006563, weight: 1.0 },
        { kind: "lateral_color", field: 2, wavelength: 0.0004358, comparison_wavelength: 0.0006563, weight: 0.5 },
        { kind: "longitudinal_color", wavelength: 0.0004358, comparison_wavelength: 0.0006563, weight: 1.0 },
      ],
    },
    {
      name: "full",
      terms: [
        { kind: "spot_rms", field: 0, wavelength: 0.0004358, weight: 1.0 },
        { kind: "spot_rms", field: 0, wavelength: 0.0004861, weight: 1.0 },
        { kind: "spot_rms", field: 0, wavelength: 0.0005876, weight: 1.0 },
        { kind: "spot_rms", field: 0, wavelength: 0.0006563, weight: 1.0 },
        { kind: "spot_rms", field: 1, wavelength: 0.0004358, weight: 1.0 },
        { kind: "spot_rms", field: 1, wavelength: 0.0004861, weight: 1.0 },
        { kind: "spot_rms", field: 1, wavelength: 0.0005876, weight: 1.0 },
        { kind: "spot_rms", field: 1, wavelength: 0.0006563, weight: 1.0 },
        { kind: "spot_rms", field: 2, wavelength: 0.0004358, weight: 0.5 },
        { kind: "spot_rms", field: 2, wavelength: 0.0004861, weight: 0.5 },
        { kind: "spot_rms", field: 2, wavelength: 0.0005876, weight: 0.5 },
        { kind: "spot_rms", field: 2, wavelength: 0.0006563, weight: 0.5 },
        { kind: "lateral_color", field: 0, wavelength: 0.0004358, comparison_wavelength: 0.0006563, weight: 1.0 },
        { kind: "lateral_color", field: 1, wavelength: 0.0004358, comparison_wavelength: 0.0006563, weight: 1.0 },
        { kind: "lateral_color", field: 2, wavelength: 0.0004358, comparison_wavelength: 0.0006563, weight: 0.5 },
        { kind: "longitudinal_color", wavelength: 0.0004358, comparison_wavelength: 0.0006563, weight: 1.0 },
      ],
    },
  ]
end

puts doc.to_yaml
