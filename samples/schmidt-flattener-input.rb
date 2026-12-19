# Ruby DSL for samples/schmidt-flattener-input.yaml (surface/glass defaults omitted)
doc = document

doc.section(:metadata).notes = "Folded Schmidt camera (D=200, F/1.93, EFL~386): BK7 corrector plate +\nspherical primary + 2-element field flattener, sensor folded back to\nZ=400. Demonstrates the fold model: positive thicknesses only, fold\ncarried by the primary's decenter [{tilt: [0, 180, 0], scope: both}] plus\ntop-level `reflect: true`; radii after the mirror are in the beam frame.\nInput of schmidt-demo.rb.\n"

glass "N-BK7", nd: 1.5168, vd: 64.17

config id: "config1", name: "Schmidt folded (corrector + mirror + field flattener)", weight: 1, active: true do |cfg|
  surface type: "asphere_polynomial", radius: 0.0, thickness: 5.0, material: { key: "N-BK7" }, diameter: 200.0, coefficients: [-7.012596538707627e-10, -1.8934227166178542e-14], role: "stop"
  surface 2, 0.0, 795.0, diameter: 200.0
  surface 3, 800.0, 340.0, diameter: 300.0, decenter: [
    { tilt: [0, 180, 0], scope: "both" },
  ], reflect: true, role: "primary"
  surface 4, 1097.9971323070158, 3.00737900841865, { key: "N-BK7" }, diameter: 84.0
  surface 5, 4527.917674010644, 12.0, diameter: 84.0
  surface 6, 1208.2550812192317, 3.007046907695411, { key: "N-BK7" }, diameter: 84.0
  surface 7, 4873.116517849829, 42.0, diameter: 84.0
  surface 8, 0.0, 0.0, role: "image"
end

doc.chief = {
  pupil: { mode: "aperture_stop", stop_surface: 1 },
  fields: [
    { angle: 0.0, direction: [0, 1], path: [1, 2, 3, 4, 5, 6, 7, 8] },
    { angle: 1.0, direction: [0, 1], path: [1, 2, 3, 4, 5, 6, 7, 8] },
    { angle: 2.0, direction: [0, 1], path: [1, 2, 3, 4, 5, 6, 7, 8] },
    { angle: 3.22, direction: [0, 1], path: [1, 2, 3, 4, 5, 6, 7, 8] },
  ],
  reference_surface: 8,
  reference_wavelength: 0.00058756,
  num_rays: 200,
  grid_type: "hex",
  dump_map: true,
}

puts doc.to_yaml
