# Ruby DSL for samples/asphere-demo-input.yaml (surface/glass defaults omitted)
doc = document

doc.section(:metadata).notes = "Optimized 6-element double-Gauss (f/2.8 50 mm) whose curvatures carry NO\naspherical correction -- the all-spherical baseline for asphere-demo.rb (the legacy .bash chart demo also uses it).\nThe demo ranks candidate surfaces for asphere introduction, fits even-order\ncoefficients from the per-field OPD residuals, validates each top-K fit\nwith a short DLS, and (with --apply) inserts the top-ranked asphere.\n"

glass key: "1.63854:55.42", nd: 1.63854, vd: 55.42
glass key: "1.64831:33.84", nd: 1.64831, vd: 33.84

doc.optimization = {
  method: "dls",
  max_iter: 500,
  tol: 1.0e-07,
  epsilon: 1.0e-06,
  num_rays: 256,
  grid_margin: 1.2,
  variables: [
    { name: "s1_c", target: { type: "surface", id: 1, param: "curvature" }, min: -0.04, max: 0.04, active: true },
    { name: "s2_c", target: { type: "surface", id: 2, param: "curvature" }, min: -0.04, max: 0.04, active: true },
    { name: "s3_c", target: { type: "surface", id: 3, param: "curvature" }, min: -0.04, max: 0.04, active: true },
    { name: "s4_c", target: { type: "surface", id: 4, param: "curvature" }, min: -0.04, max: 0.04, active: true },
    { name: "s5_c", target: { type: "surface", id: 5, param: "curvature" }, min: -0.04, max: 0.04, active: true },
    { name: "s6_c", target: { type: "surface", id: 6, param: "curvature" }, min: -0.04, max: 0.04, active: true },
    { name: "s8_c", target: { type: "surface", id: 8, param: "curvature" }, min: -0.04, max: 0.04, active: true },
    { name: "s9_c", target: { type: "surface", id: 9, param: "curvature" }, min: -0.04, max: 0.04, active: true },
    { name: "s10_c", target: { type: "surface", id: 10, param: "curvature" }, min: -0.04, max: 0.04, active: true },
    { name: "s11_c", target: { type: "surface", id: 11, param: "curvature" }, min: -0.04, max: 0.04, active: true },
    { name: "s12_c", target: { type: "surface", id: 12, param: "curvature" }, min: -0.04, max: 0.04, active: true },
    { name: "s13_c", target: { type: "surface", id: 13, param: "curvature" }, min: -0.04, max: 0.04, active: true },
    { name: "s1_thk", target: { type: "surface", id: 1, param: "thickness" }, min: 8.0, max: 20, active: true },
    { name: "s2_thk", target: { type: "surface", id: 2, param: "thickness" }, min: 0.5, max: 8, active: true },
    { name: "s3_thk", target: { type: "surface", id: 3, param: "thickness" }, min: 8.0, max: 20, active: true },
    { name: "s4_thk", target: { type: "surface", id: 4, param: "thickness" }, min: 0.5, max: 8, active: true },
    { name: "s5_thk", target: { type: "surface", id: 5, param: "thickness" }, min: 8.0, max: 20, active: true },
    { name: "s6_thk", target: { type: "surface", id: 6, param: "thickness" }, min: 0.5, max: 8, active: true },
    { name: "s8_thk", target: { type: "surface", id: 8, param: "thickness" }, min: 8.0, max: 20, active: true },
    { name: "s9_thk", target: { type: "surface", id: 9, param: "thickness" }, min: 0.5, max: 8, active: true },
    { name: "s10_thk", target: { type: "surface", id: 10, param: "thickness" }, min: 8.0, max: 20, active: true },
    { name: "s12_thk", target: { type: "surface", id: 12, param: "thickness" }, min: 8.0, max: 20, active: true },
    { name: "s13_thk", target: { type: "surface", id: 13, param: "thickness" }, min: 36, max: 52, active: true },
    { name: "s1_dia", target: { type: "surface", id: 1, param: "diameter" }, min: 20, max: 45, active: true },
    { name: "s2_dia", target: { type: "surface", id: 2, param: "diameter" }, min: 20, max: 45, active: true },
    { name: "s3_dia", target: { type: "surface", id: 3, param: "diameter" }, min: 18, max: 40, active: true },
    { name: "s4_dia", target: { type: "surface", id: 4, param: "diameter" }, min: 18, max: 40, active: true },
    { name: "s5_dia", target: { type: "surface", id: 5, param: "diameter" }, min: 16, max: 38, active: true },
    { name: "s6_dia", target: { type: "surface", id: 6, param: "diameter" }, min: 16, max: 38, active: true },
    { name: "s7_dia", target: { type: "surface", id: 7, param: "diameter" }, min: 12, max: 25, active: true },
    { name: "s8_dia", target: { type: "surface", id: 8, param: "diameter" }, min: 16, max: 38, active: true },
    { name: "s9_dia", target: { type: "surface", id: 9, param: "diameter" }, min: 16, max: 38, active: true },
    { name: "s10_dia", target: { type: "surface", id: 10, param: "diameter" }, min: 18, max: 40, active: true },
    { name: "s11_dia", target: { type: "surface", id: 11, param: "diameter" }, min: 18, max: 40, active: true },
    { name: "s12_dia", target: { type: "surface", id: 12, param: "diameter" }, min: 20, max: 45, active: true },
    { name: "s13_dia", target: { type: "surface", id: 13, param: "diameter" }, min: 20, max: 45, active: true },
    { name: "s3_sf12_nd", target: { type: "surface", id: 3, param: "nd" }, min: 1.55, max: 1.75, active: true },
    { name: "s3_sf12_vd", target: { type: "surface", id: 3, param: "vd" }, min: 28, max: 45, active: true },
    { name: "s10_sf12_nd", target: { type: "surface", id: 10, param: "nd" }, min: 1.55, max: 1.75, active: true },
    { name: "s10_sf12_vd", target: { type: "surface", id: 10, param: "vd" }, min: 28, max: 45, active: true },
    { name: "s1_sk18_nd", target: { type: "surface", id: 1, param: "nd" }, min: 1.55, max: 1.75, active: true },
    { name: "s1_sk18_vd", target: { type: "surface", id: 1, param: "vd" }, min: 45, max: 65, active: true },
    { name: "s5_sk18_nd", target: { type: "surface", id: 5, param: "nd" }, min: 1.55, max: 1.75, active: true },
    { name: "s5_sk18_vd", target: { type: "surface", id: 5, param: "vd" }, min: 45, max: 65, active: true },
    { name: "s8_sk18_nd", target: { type: "surface", id: 8, param: "nd" }, min: 1.55, max: 1.75, active: true },
    { name: "s8_sk18_vd", target: { type: "surface", id: 8, param: "vd" }, min: 45, max: 65, active: true },
    { name: "s12_sk18_nd", target: { type: "surface", id: 12, param: "nd" }, min: 1.55, max: 1.75, active: true },
    { name: "s12_sk18_vd", target: { type: "surface", id: 12, param: "vd" }, min: 45, max: 65, active: true },
  ],
  escape: {
    max_cycles: 6,
    global_workers: 8,
    distance_threshold: 0.15,
    h_initial: 0.5,
    w_initial: 0.8,
    h_mult: 2,
    w_mult: 1.3,
    escape_iter_frac: 0.25,
    w_span: 3,
    initial_perturb: 0.1,
  },
}

config id: "config0", name: "nominal", weight: 0, active: true do |cfg|
  field id: 0, angle_deg: 0, weight: 1
  field angle_deg: 10, weight: 1
  field angle_deg: 16, weight: 1
  field angle_deg: 23, weight: 1
  wavelength id: 0, value: 0.0004861, weight: 1
  wavelength value: 0.0005876, weight: 1
  wavelength value: 0.0006563, weight: 1
  surface 1, 34.88722616139275, 8.0, { nd: 1.6371956474698723, vd: 55.63544934027395 }, conic: 0, computed_diameter: 30.296889806073857
  surface 2, 109.12265722246056, 1.3710839445529723, conic: 0, computed_diameter: 28.862422164339225
  surface 3, -323.64649154701016, 8.0, { nd: 1.648138117766265, vd: 33.704769307904634 }, conic: 0, computed_diameter: 28.748227649451827
  surface 4, 66.68277601457545, 3.812726735963935, conic: 0, computed_diameter: 26.305253642510873
  surface 5, 51.203042890002074, 8.0, { nd: 1.6371956474698723, vd: 55.63544934027395 }, conic: 0, computed_diameter: 22.85582626118981
  surface 6, 71.33291637193408, 3.977839833671402, conic: 0, computed_diameter: 21.062802022711868
  surface conic: 0, thickness: 3, diameter: 17.512857916377936
  surface 8, -53.83935353406009, 8.0, { nd: 1.6371956474698723, vd: 55.63544934027395 }, conic: 0, computed_diameter: 16.21952195746271
  surface 9, -99.44322523585522, 3.510872567889333, conic: 0, computed_diameter: 15.36421216438556
  surface 10, -58.487921589214984, 8.0, { nd: 1.648138117766265, vd: 33.704769307904634 }, conic: 0, computed_diameter: 18.443808613965498
  surface 11, -81.03040146390943, 0.5, conic: 0, computed_diameter: 19.89551048619595
  surface 12, 208.33718995367641, 8.0, { nd: 1.6371956474698723, vd: 55.63544934027395 }, conic: 0, computed_diameter: 21.394219919934656
  surface 13, -29.227968135154462, 41.440671726298206, conic: 0, computed_diameter: 22.20001426808098
  surface conic: 0, thickness: 0, diameter: 44
  cfg.ray_paths = []
  cfg.merit = {
    type: "weighted_sum",
    terms: [
      { kind: "spot_rms", field: 0, wavelength: 0.0004861, surface_set: [], weight: 2 },
      { kind: "spot_rms", field: 0, wavelength: 0.0005876, surface_set: [], weight: 2 },
      { kind: "spot_rms", field: 0, wavelength: 0.0006563, surface_set: [], weight: 2 },
      { kind: "spot_rms", field: 1, wavelength: 0.0004861, surface_set: [], weight: 1 },
      { kind: "spot_rms", field: 1, wavelength: 0.0005876, surface_set: [], weight: 1 },
      { kind: "spot_rms", field: 1, wavelength: 0.0006563, surface_set: [], weight: 1 },
      { kind: "spot_rms", field: 2, wavelength: 0.0004861, surface_set: [], weight: 1 },
      { kind: "spot_rms", field: 2, wavelength: 0.0005876, surface_set: [], weight: 1 },
      { kind: "spot_rms", field: 2, wavelength: 0.0006563, surface_set: [], weight: 1 },
      { kind: "spot_rms", field: 3, wavelength: 0.0004861, surface_set: [], weight: 0.5 },
      { kind: "spot_rms", field: 3, wavelength: 0.0005876, surface_set: [], weight: 0.5 },
      { kind: "spot_rms", field: 3, wavelength: 0.0006563, surface_set: [], weight: 0.5 },
      { kind: "lateral_color", field: 0, wavelength: 0.0004861, wavelength2: 0.0006563, surface_set: [], weight: 0.6 },
      { kind: "lateral_color", field: 1, wavelength: 0.0004861, wavelength2: 0.0006563, surface_set: [], weight: 0.3 },
      { kind: "lateral_color", field: 2, wavelength: 0.0004861, wavelength2: 0.0006563, surface_set: [], weight: 0.3 },
      { kind: "lateral_color", field: 3, wavelength: 0.0004861, wavelength2: 0.0006563, surface_set: [], weight: 0.15 },
      { kind: "opd_rms", field: 0, wavelength: 0.0005876, surface_set: [], weight: 0.3 },
      { kind: "opd_rms", field: 2, wavelength: 0.0005876, surface_set: [], weight: 0.2 },
    ],
  }
  cfg.constraints = [
    { id: "", kind: "band", measure: "abs_efl", target: 50, lower: 49.5, upper: 50.5, weight: 3, active: true },
    { id: "", kind: "band", measure: "entrance_pupil_diameter", target: 17.86, lower: 17.5, upper: 18.2, weight: 3, active: true },
    { id: "center_t1", kind: "inequality_lower", measure: "thickness", surface: 1, lower: 8.0, weight: 100.0, active: true },
    { id: "edge_t1", kind: "inequality_lower", measure: "edge_thickness", surface: 1, lower: 8.0, weight: 100.0, active: true },
    { id: "center_t3", kind: "inequality_lower", measure: "thickness", surface: 3, lower: 8.0, weight: 100.0, active: true },
    { id: "edge_t3", kind: "inequality_lower", measure: "edge_thickness", surface: 3, lower: 8.0, weight: 100.0, active: true },
    { id: "center_t5", kind: "inequality_lower", measure: "thickness", surface: 5, lower: 8.0, weight: 100.0, active: true },
    { id: "edge_t5", kind: "inequality_lower", measure: "edge_thickness", surface: 5, lower: 8.0, weight: 100.0, active: true },
    { id: "center_t8", kind: "inequality_lower", measure: "thickness", surface: 8, lower: 8.0, weight: 100.0, active: true },
    { id: "edge_t8", kind: "inequality_lower", measure: "edge_thickness", surface: 8, lower: 8.0, weight: 100.0, active: true },
    { id: "center_t10", kind: "inequality_lower", measure: "thickness", surface: 10, lower: 8.0, weight: 100.0, active: true },
    { id: "edge_t10", kind: "inequality_lower", measure: "edge_thickness", surface: 10, lower: 8.0, weight: 100.0, active: true },
    { id: "center_t12", kind: "inequality_lower", measure: "thickness", surface: 12, lower: 8.0, weight: 100.0, active: true },
    { id: "edge_t12", kind: "inequality_lower", measure: "edge_thickness", surface: 12, lower: 8.0, weight: 100.0, active: true },
  ]
end

doc.chief = {
  pupil: { mode: "aperture_stop", stop_surface: 7 },
  fields: [
    { angle: 0, direction: [0, 1] },
    { angle: 10, direction: [0, 1] },
    { angle: 16, direction: [0, 1] },
    { angle: 23, direction: [0, 1] },
  ],
  reference_surface: 14,
  reference_wavelength: 0.0005876,
  num_rays: 256,
  grid_type: "hex",
  dump_map: true,
}

puts doc.to_yaml
