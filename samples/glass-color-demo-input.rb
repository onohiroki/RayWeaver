# Ruby DSL for samples/glass-color-demo-input.yaml (surface/glass defaults omitted)
doc = document

doc.section(:metadata).notes = "The real US2645157 Cooke triplet with the flint/crown glasses SWAPPED\n(negative element S3 carries a crown, positive element S6 carries a flint)\n— the classic swap that shows strong axial + lateral chromatic aberration.\nThis file declares the colour merit EXPLICITLY (longitudinal_color +\nlateral_color per off-axis field); the `glass-color-demo.rb` script adds\nthe nd/vd glass variables with `--glass-variables` and pins the element\npowers with `--power-solve`. No merit is auto-generated or rewritten.\n"

glass "SK18", nd: 1.63854, vd: 55.42
glass "SF12", nd: 1.64831, vd: 33.84

doc.chief = {
  pupil: { mode: "aperture_stop", stop_surface: 4 },
  fields: [
    { angle: 0.0, direction: [0, 1] },
    { angle: 16.0, direction: [0, 1] },
    { angle: 24.0, direction: [0, 1] },
  ],
  reference_surface: 8,
  reference_wavelength: 0.0005876,
  num_rays: 256,
}

doc.optimization = { method: "dls", max_iter: 40, mu: 0.01, tol: 0.0001, epsilon: 0.0001, num_rays: 64, grid_margin: 1.0 }

config id: 0, name: "nominal", active: true do |cfg|
  field id: 0, angle_deg: 0.0, weight: 1.0
  field angle_deg: 16.0, weight: 1.0
  field angle_deg: 24.0, weight: 0.5
  wavelength id: 0, value: 0.0004358, weight: 1.0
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
  cfg.merit = {
    type: "sum",
    terms: [
      { kind: "longitudinal_color", wavelength: 0.0004358, comparison_wavelength: 0.0006563, weight: 1.0 },
      { kind: "lateral_color", field: 1, wavelength: 0.0004358, comparison_wavelength: 0.0006563, weight: 1.0 },
      { kind: "lateral_color", field: 2, wavelength: 0.0004358, comparison_wavelength: 0.0006563, weight: 1.0 },
    ],
  }
end

puts doc.to_yaml
