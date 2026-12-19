# Ruby DSL for samples/us2645157-input.yaml (surface/glass defaults omitted)
doc = document

doc.section(:metadata).notes = "US2645157 patent triplet (MIT license, (c)2014 Daniel J. Reiley), converted\nfrom the lens-designs.com ZMX file. EFL ~25 mm, f/5.42, 3 fields (0/16/24\ndeg), d/F/C wavelengths, stop on surface 5. Primary input of run-demo.rb\n(chief -> trace -> plot -> tmm), scale-demo.rb (scale to EFL 50), and\nwavefront-demo.rb (--lens triplet).\n"

glass "SK18", nd: 1.63854, vd: 55.42
glass "SF12", nd: 1.64831, vd: 33.84

config id: "config1", name: "Config1", weight: 1, active: true do |cfg|
  surface 1, 10.2871491742, 1.524, { key: "SK18" }, diameter: 10.0
  surface 2, -239.3967954752, 2.3368, diameter: 10.0
  surface 3, -12.826987173, 0.508, { key: "SF12" }, diameter: 6.0
  surface 4, 10.5917184406, 1.4986, diameter: 6.0
  surface 5, 0.0, 1.016, diameter: 3.7825297358
  surface 6, 61.84562942, 1.524, { key: "SK18" }, diameter: 6.0
  surface 7, -10.0074859032, 21.36695183553, diameter: 6.0
  surface 8, 0.0, 0.0
end

doc.chief = {
  pupil: { mode: "aperture_stop", stop_surface: 5 },
  fields: [
    { angle: 0.0, direction: [0, 1] },
    { angle: 16.0, direction: [0, 1] },
    { angle: 24.0, direction: [0, 1] },
  ],
  reference_surface: 8,
  reference_wavelength: 0.00058756,
  num_rays: 1000,
  grid_type: "hex",
  dump_map: true,
}

puts doc.to_yaml
