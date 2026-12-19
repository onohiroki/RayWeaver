# Ruby DSL for samples/psf-mtf-demo-input.yaml (surface/glass defaults omitted)
doc = document

doc.section(:metadata).notes = "PSF/OTF/MTF demo input: the US2645157 triplet after the escape-function\nglobal optimiser plus a DLS re-optimisation with the 16 deg\nwavefront_astigmatism merit (w16=14000) and 24 deg spot terms (w24=0.05).\nCleaned copy carrying only the sections `rayweave psf` consumes\n(glass_catalog / configs / chief); 3 fields (0/16/24 deg), reference\nsurface 8, best-focus default. Expected Strehl profile 0.99/0.62/0.59 with\nMTF50 ~104/~70/~51 c/mm (0 deg > 16 deg > 24 deg). Input of\npsf-mtf-demo.rb.\n"

glass "SK18", key: "1.63854:55.42", nd: 1.63854, vd: 55.42
glass "SF12", key: "1.64831:33.84", nd: 1.64831, vd: 33.84

config id: "config0", name: "degraded_start", weight: 0, active: true do |cfg|
  field id: 0, angle_deg: 0, weight: 1
  field angle_deg: 16, weight: 1
  field angle_deg: 24, weight: 0.5
  wavelength id: 0, value: 0.0004861, weight: 1
  wavelength value: 0.0005876, weight: 1
  wavelength value: 0.0006563, weight: 1
  surface curvature: 0.09341997031986016, conic: 0, thickness: 1.524, material: { key: "SK18" }, computed_diameter: 9.743125216956289
  surface 2, -239.39679547519998, 2.3368, conic: 0, computed_diameter: 9.480197075618014
  surface curvature: -0.07749141534421253, conic: 0, thickness: 0.508, material: { key: "SF12" }, computed_diameter: 5.199332339708295
  surface 4, 10.5917184406, 1.4986, conic: 0, computed_diameter: 4.481962830742521
  surface conic: 0, thickness: 1.016, diameter: 3.7825297358
  surface curvature: 0.02300805346608626, conic: 0, thickness: 1.524, material: { key: "SK18" }, computed_diameter: 3.3706523126634833
  surface curvature: -0.09769148146620998, conic: 0, thickness: 21.36695183553, computed_diameter: 4.1831974215913545
  surface conic: 0, thickness: 0
  cfg.ray_paths = []
end

doc.chief = {
  pupil: { mode: "aperture_stop", stop_surface: 5 },
  fields: [
    { angle: 0, direction: [0, 1] },
    { angle: 16, direction: [0, 1] },
    { angle: 24, direction: [0, 1] },
  ],
  reference_surface: 8,
  reference_wavelength: 0.0005876,
  num_rays: 512,
  grid_type: "hex",
  dump_map: true,
}

doc.psf = { mtf_config: { max_frequency: 200 } }

puts doc.to_yaml
