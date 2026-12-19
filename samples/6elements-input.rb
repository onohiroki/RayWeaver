# Ruby DSL for samples/6elements-input.yaml (surface/glass defaults omitted)
doc = document

doc.section(:metadata).notes = "6-element symmetric air-spaced starting point for a 35mm-format 50 mm\nf/2.8 standard lens (synthesised by an AI agent via curvature-scale search\nto hit EFL ~50 mm). Carries an optimization.escape section so the same file\ndrives escape-demo.rb --lens 6elements and the --lens 6elements mode of\npsf-mtf-demo.rb and wavefront-demo.rb. The\nescape uses a conditional merit schedule (merit_schedule) that switches from\na spot_rms-based geometric merit (spot_phase) to a wavefront RMS merit\n(wavefront_phase) via a step curve when the merit ratio drops to 0.1. This\ntwo-phase approach first corrects geometric aberrations across all fields,\nthen drives toward diffraction-limited performance. The escape parameters\nare tuned for the 36-variable landscape: distance_threshold 0.05, h_initial\n2.0 with max_cycles 10 — 76 distinct minima found (best Strehl 0.45/0.52/\n0.74/1.00 at 0°/10°/16°/23°). The six glass surfaces carry inline model\nglasses (no catalogue key), so each element's nd/vd is an independent\nvariable — the glass can move (and flip crown/flint roles) during the\nescape. The glass variables span nd 1.4-2.0 / vd 20-80 to allow role\nreversal, and the escape merit adds six low-weight glass_role terms\n(surface_set per element) steering each element toward its chromatic-role\ntarget. The power_solve section adds a dedicated power-preserving glass\nphase to each escape cycle: every variable except the glass dispersions is\nlocked, the merit is reversed to a colour-only axial/lateral objective, and\nthe element thin-lens powers stay constant while only nd/vd move. The\nsurfaces list the dependent back surface of each element (2, 4, 6, 9, 11,\n13); their curvatures are recomputed to hold power.\n"

glass "SK18", nd: 1.63854, vd: 55.42
glass "SF12", nd: 1.64831, vd: 33.84

doc.optimization = {
  method: "dls",
  max_iter: 500,
  tol: 1.0e-07,
  epsilon: 1.0e-06,
  num_rays: 256,
  grid_margin: 1.2,
  power_solve: { enabled: true, surfaces: [2, 4, 6, 9, 11, 13] },
  escape: {
    max_cycles: 10,
    global_workers: 8,
    distance_threshold: 0.05,
    h_initial: 2.0,
    w_initial: 0.8,
    h_mult: 2.0,
    w_mult: 1.3,
    escape_iter_frac: 0.25,
    w_span: 3.0,
    initial_perturb: 0.1,
  },
  merit_schedule: {
    metric: "merit_ratio",
    curve: "step",
    anchor_from: 1.0,
    anchor_to: 0.1,
    modes: [
      { name: "spot_phase", weight_from: 1.0, weight_to: 0.0 },
      { name: "wavefront_phase", weight_from: 0.0, weight_to: 1.0 },
    ],
  },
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
    { name: "s1_thk", target: { type: "surface", id: 1, param: "thickness" }, min: 8.0, max: 20.0, active: true },
    { name: "s2_thk", target: { type: "surface", id: 2, param: "thickness" }, min: 0.5, max: 8.0, active: true },
    { name: "s3_thk", target: { type: "surface", id: 3, param: "thickness" }, min: 8.0, max: 20.0, active: true },
    { name: "s4_thk", target: { type: "surface", id: 4, param: "thickness" }, min: 0.5, max: 8.0, active: true },
    { name: "s5_thk", target: { type: "surface", id: 5, param: "thickness" }, min: 8.0, max: 20.0, active: true },
    { name: "s6_thk", target: { type: "surface", id: 6, param: "thickness" }, min: 0.5, max: 8.0, active: true },
    { name: "s8_thk", target: { type: "surface", id: 8, param: "thickness" }, min: 8.0, max: 20.0, active: true },
    { name: "s9_thk", target: { type: "surface", id: 9, param: "thickness" }, min: 0.5, max: 8.0, active: true },
    { name: "s10_thk", target: { type: "surface", id: 10, param: "thickness" }, min: 8.0, max: 20.0, active: true },
    { name: "s12_thk", target: { type: "surface", id: 12, param: "thickness" }, min: 8.0, max: 20.0, active: true },
    { name: "s13_thk", target: { type: "surface", id: 13, param: "thickness" }, min: 36.0, max: 52.0, active: true },
    { name: "s1_dia", target: { type: "surface", id: 1, param: "diameter" }, min: 20.0, max: 45.0, active: true },
    { name: "s2_dia", target: { type: "surface", id: 2, param: "diameter" }, min: 20.0, max: 45.0, active: true },
    { name: "s3_dia", target: { type: "surface", id: 3, param: "diameter" }, min: 18.0, max: 40.0, active: true },
    { name: "s4_dia", target: { type: "surface", id: 4, param: "diameter" }, min: 18.0, max: 40.0, active: true },
    { name: "s5_dia", target: { type: "surface", id: 5, param: "diameter" }, min: 16.0, max: 38.0, active: true },
    { name: "s6_dia", target: { type: "surface", id: 6, param: "diameter" }, min: 16.0, max: 38.0, active: true },
    { name: "s7_dia", target: { type: "surface", id: 7, param: "diameter" }, min: 12.0, max: 25.0, active: true },
    { name: "s8_dia", target: { type: "surface", id: 8, param: "diameter" }, min: 16.0, max: 38.0, active: true },
    { name: "s9_dia", target: { type: "surface", id: 9, param: "diameter" }, min: 16.0, max: 38.0, active: true },
    { name: "s10_dia", target: { type: "surface", id: 10, param: "diameter" }, min: 18.0, max: 40.0, active: true },
    { name: "s11_dia", target: { type: "surface", id: 11, param: "diameter" }, min: 18.0, max: 40.0, active: true },
    { name: "s12_dia", target: { type: "surface", id: 12, param: "diameter" }, min: 20.0, max: 45.0, active: true },
    { name: "s13_dia", target: { type: "surface", id: 13, param: "diameter" }, min: 20.0, max: 45.0, active: true },
    { name: "s3_sf12_nd", target: { type: "surface", id: 3, param: "nd" }, min: 1.4, max: 2.0, active: true },
    { name: "s3_sf12_vd", target: { type: "surface", id: 3, param: "vd" }, min: 20, max: 80, active: true },
    { name: "s10_sf12_nd", target: { type: "surface", id: 10, param: "nd" }, min: 1.4, max: 2.0, active: true },
    { name: "s10_sf12_vd", target: { type: "surface", id: 10, param: "vd" }, min: 20, max: 80, active: true },
    { name: "s1_sk18_nd", target: { type: "surface", id: 1, param: "nd" }, min: 1.4, max: 2.0, active: true },
    { name: "s1_sk18_vd", target: { type: "surface", id: 1, param: "vd" }, min: 20, max: 80, active: true },
    { name: "s5_sk18_nd", target: { type: "surface", id: 5, param: "nd" }, min: 1.4, max: 2.0, active: true },
    { name: "s5_sk18_vd", target: { type: "surface", id: 5, param: "vd" }, min: 20, max: 80, active: true },
    { name: "s8_sk18_nd", target: { type: "surface", id: 8, param: "nd" }, min: 1.4, max: 2.0, active: true },
    { name: "s8_sk18_vd", target: { type: "surface", id: 8, param: "vd" }, min: 20, max: 80, active: true },
    { name: "s12_sk18_nd", target: { type: "surface", id: 12, param: "nd" }, min: 1.4, max: 2.0, active: true },
    { name: "s12_sk18_vd", target: { type: "surface", id: 12, param: "vd" }, min: 20, max: 80, active: true },
  ],
}

config id: "config0", name: "nominal", active: true do |cfg|
  field id: 0, angle_deg: 0.0, weight: 1.0
  field angle_deg: 10.0, weight: 1.0
  field angle_deg: 16.0, weight: 1.0
  field angle_deg: 23.0, weight: 1.0
  wavelength id: 0, value: 0.0004861, weight: 1.0
  wavelength value: 0.0005876, weight: 1.0
  wavelength value: 0.0006563, weight: 1.0
  surface 1, 60.606061, 8.0, { nd: 1.63854, vd: 55.42 }, computed_diameter: 36.0
  surface 2, -454.545455, 0.5, computed_diameter: 36.0
  surface 3, 121.212121, 8.0, { nd: 1.64831, vd: 33.84 }, computed_diameter: 28.0
  surface 4, 45.454545, 3.0, computed_diameter: 28.0
  surface 5, 54.545455, 8.0, { nd: 1.63854, vd: 55.42 }, computed_diameter: 26.0
  surface 6, 181.818182, 3.0, computed_diameter: 26.0
  surface 7, 0.0, 3.0, diameter: 15.8
  surface 8, -181.818182, 8.0, { nd: 1.63854, vd: 55.42 }, computed_diameter: 26.0
  surface 9, -54.545455, 3.0, computed_diameter: 26.0
  surface 10, -45.454545, 8.0, { nd: 1.64831, vd: 33.84 }, computed_diameter: 28.0
  surface 11, -121.212121, 0.5, computed_diameter: 28.0
  surface 12, 454.545455, 8.0, { nd: 1.63854, vd: 55.42 }, computed_diameter: 36.0
  surface 13, -60.606061, 42.0, computed_diameter: 36.0
  surface 14, 0.0, 0.0, diameter: 44.0
  cfg.merit_modes = [
    {
      name: "spot_phase",
      terms: [
        { kind: "glass_role", surface_set: [1], weight: 0.01 },
        { kind: "glass_role", surface_set: [3], weight: 0.01 },
        { kind: "glass_role", surface_set: [5], weight: 0.01 },
        { kind: "glass_role", surface_set: [8], weight: 0.01 },
        { kind: "glass_role", surface_set: [10], weight: 0.01 },
        { kind: "glass_role", surface_set: [12], weight: 0.01 },
        { kind: "spot_rms", field: 0, wavelength: 0.0004861, weight: 2.0 },
        { kind: "spot_rms", field: 0, wavelength: 0.0005876, weight: 2.0 },
        { kind: "spot_rms", field: 0, wavelength: 0.0006563, weight: 2.0 },
        { kind: "spot_rms", field: 1, wavelength: 0.0004861, weight: 1.0 },
        { kind: "spot_rms", field: 1, wavelength: 0.0005876, weight: 1.0 },
        { kind: "spot_rms", field: 1, wavelength: 0.0006563, weight: 1.0 },
        { kind: "spot_rms_t", field: 1, wavelength: 0.0005876, weight: 1.0 },
        { kind: "spot_rms_s", field: 1, wavelength: 0.0005876, weight: 1.0 },
        { kind: "spot_rms_worst", field: 1, wavelength: 0.0005876, weight: 1.0 },
        { kind: "spot_rms", field: 2, wavelength: 0.0004861, weight: 1.0 },
        { kind: "spot_rms", field: 2, wavelength: 0.0005876, weight: 1.0 },
        { kind: "spot_rms", field: 2, wavelength: 0.0006563, weight: 1.0 },
        { kind: "spot_rms_t", field: 2, wavelength: 0.0005876, weight: 1.0 },
        { kind: "spot_rms_s", field: 2, wavelength: 0.0005876, weight: 1.0 },
        { kind: "spot_rms_worst", field: 2, wavelength: 0.0005876, weight: 1.0 },
        { kind: "spot_rms", field: 3, wavelength: 0.0004861, weight: 0.5 },
        { kind: "spot_rms", field: 3, wavelength: 0.0005876, weight: 0.5 },
        { kind: "spot_rms", field: 3, wavelength: 0.0006563, weight: 0.5 },
        { kind: "spot_rms_worst", field: 3, wavelength: 0.0005876, weight: 0.5 },
        { kind: "lateral_color", field: 0, wavelength: 0.0004861, comparison_wavelength: 0.0006563, weight: 0.6 },
        { kind: "lateral_color", field: 1, wavelength: 0.0004861, comparison_wavelength: 0.0006563, weight: 0.3 },
        { kind: "lateral_color", field: 2, wavelength: 0.0004861, comparison_wavelength: 0.0006563, weight: 0.3 },
        { kind: "lateral_color", field: 3, wavelength: 0.0004861, comparison_wavelength: 0.0006563, weight: 0.15 },
      ],
    },
    {
      name: "wavefront_phase",
      terms: [
        { kind: "glass_role", surface_set: [1], weight: 0.01 },
        { kind: "glass_role", surface_set: [3], weight: 0.01 },
        { kind: "glass_role", surface_set: [5], weight: 0.01 },
        { kind: "glass_role", surface_set: [8], weight: 0.01 },
        { kind: "glass_role", surface_set: [10], weight: 0.01 },
        { kind: "glass_role", surface_set: [12], weight: 0.01 },
        { kind: "opd_rms", field: 0, wavelength: 0.0005876, weight: 30000.0 },
        { kind: "opd_rms", field: 1, wavelength: 0.0005876, weight: 50000.0 },
        { kind: "opd_rms", field: 2, wavelength: 0.0005876, weight: 80000.0 },
        { kind: "opd_rms", field: 3, wavelength: 0.0005876, weight: 40000.0 },
        { kind: "wavefront_astigmatism", field: 1, wavelength: 0.0005876, weight: 1000.0, target: 0 },
        { kind: "wavefront_astigmatism", field: 2, wavelength: 0.0005876, weight: 2000.0, target: 0 },
        { kind: "wavefront_astigmatism", field: 3, wavelength: 0.0005876, weight: 1000.0, target: 0 },
        { kind: "spot_rms", field: 0, wavelength: 0.0005876, weight: 2.0 },
        { kind: "spot_rms", field: 1, wavelength: 0.0005876, weight: 1.0 },
        { kind: "spot_rms_t", field: 1, wavelength: 0.0005876, weight: 1.0 },
        { kind: "spot_rms_s", field: 1, wavelength: 0.0005876, weight: 1.0 },
        { kind: "spot_rms", field: 2, wavelength: 0.0005876, weight: 1.0 },
        { kind: "spot_rms_t", field: 2, wavelength: 0.0005876, weight: 1.0 },
        { kind: "spot_rms_s", field: 2, wavelength: 0.0005876, weight: 1.0 },
        { kind: "spot_rms", field: 3, wavelength: 0.0005876, weight: 0.5 },
        { kind: "spot_rms_worst", field: 3, wavelength: 0.0005876, weight: 0.5 },
        { kind: "lateral_color", field: 0, wavelength: 0.0004861, comparison_wavelength: 0.0006563, weight: 0.6 },
        { kind: "lateral_color", field: 1, wavelength: 0.0004861, comparison_wavelength: 0.0006563, weight: 0.3 },
        { kind: "lateral_color", field: 2, wavelength: 0.0004861, comparison_wavelength: 0.0006563, weight: 0.3 },
        { kind: "lateral_color", field: 3, wavelength: 0.0004861, comparison_wavelength: 0.0006563, weight: 0.15 },
      ],
    },
  ]
  cfg.constraints = [
    { kind: "band", measure: "focal_length", target: 50.0, lower: 49.5, upper: 50.5, weight: 3.0, active: true },
    { kind: "band", measure: "entrance_pupil_diameter", target: 17.86, lower: 17.5, upper: 18.2, weight: 3.0, active: true },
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
    { angle: 0.0, direction: [0, 1] },
    { angle: 10.0, direction: [0, 1] },
    { angle: 16.0, direction: [0, 1] },
    { angle: 23.0, direction: [0, 1] },
  ],
  reference_surface: 14,
  reference_wavelength: 0.0005876,
  num_rays: 256,
  grid_type: "hex",
  dump_map: true,
}

puts doc.to_yaml
