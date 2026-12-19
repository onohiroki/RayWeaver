# Ruby DSL for samples/escape-6elements-input.yaml (surface/glass defaults omitted)
doc = document

doc.section(:metadata).tool.version = "dev"
doc.section(:metadata).created_at = "2026-10-01T19:30:00Z"
doc.section(:metadata).notes = "Escape optimization v52 demo: 6-element double-Gauss, stated entrance pupil.\nv52 = v51 with three input changes (same start point, constraints, gates, glass_hull, power_solve, merit_schedule, num_rays 256, central_diff+bfgs, initial_perturb 0.10):\n(1) MERIT: wavefront family replaced by spot-based low-order terms in both merit_modes. wavefront_defocus x5 -> spot_flatness x5 (same weights 400/400/480/600/720, target 0); spot_astigmatism x5 added (same weights, target 0); wavefront_rms_residual and wavefront_shift_sag/_tan x10 removed. Remaining: spot_rms_t/_s/worst/ee_radius + lateral/longitudinal colour + glass_role + field_alive + spot_flatness/spot_astigmatism.\n(2) BACK FOCUS: back_focus_solve.type wavefront -> spot, num_rays 400 -> 256; both merit_modes back_focus_type -> spot.\n(3) vp_z variable range -20..50 -> 0..30 mm.\nDemo variant: max_cycles 4 (the v52 prod run found its best gate-passing minimum at cycle 3). Merit numbers are not comparable with v51 (different term set).\nThis file: the merit gains one pupil_fill term per field (weight 1000) in both modes and\nmin_throughput_ratio becomes 0.9 -- the measured optimum for this 6-element system, which\nreached best recorded merit 4.87 with 10 gate-passing minima (only the budget stays this\ndemo's max_cycles 4). The pupil_fill weight is algorithm-dependent: 1000 is the escape\noptimum (best merit 4.87, 10 gate passes) and 300 is the PSO optimum (best merit 4.12, 8)."

glass "SK18", nd: 1.63854, vd: 55.42
glass "SF12", nd: 1.64831, vd: 33.84

config id: "config0", name: "nominal", weight: 0, active: true do |cfg|
  field id: 0, angle_deg: 0, weight: 1
  field angle_deg: 11.5, weight: 1, vignetting: { decenter_x: 0, decenter_y: 0, compression_x: 0, compression_y: 0.25 }
  field angle_deg: 16.1, weight: 1, vignetting: { decenter_x: 0, decenter_y: 0, compression_x: 0, compression_y: 0.35 }
  field angle_deg: 19.55, weight: 1, vignetting: { decenter_x: 0, decenter_y: 0, compression_x: 0, compression_y: 0.425 }
  field angle_deg: 23, weight: 1, vignetting: { decenter_x: 0, decenter_y: 0, compression_x: 0, compression_y: 0.5 }
  wavelength id: 0, value: 0.0004861, weight: 1
  wavelength value: 0.0005876, weight: 1
  wavelength value: 0.0006563, weight: 1
  surface 1, 60.606061, 8.0, { nd: 1.63854, vd: 55.42 }, computed_diameter: 36
  surface 2, -454.545455, 0.5, computed_diameter: 36
  surface 3, 121.212121, 8.0, { nd: 1.64831, vd: 33.84 }, computed_diameter: 28
  surface 4, 45.454545, 3, computed_diameter: 28
  surface 5, 54.545455, 8.0, { nd: 1.63854, vd: 55.42 }, computed_diameter: 26
  surface 6, 181.818182, 6, computed_diameter: 26
  surface 7, -181.818182, 8.0, { nd: 1.63854, vd: 55.42 }, computed_diameter: 26
  surface 8, -54.545455, 3, computed_diameter: 26
  surface 9, -45.454545, 8.0, { nd: 1.64831, vd: 33.84 }, computed_diameter: 28
  surface 10, -121.212121, 0.5, computed_diameter: 28
  surface 11, 454.545455, 8.0, { nd: 1.63854, vd: 55.42 }, computed_diameter: 36
  surface 12, -60.606061, 42, computed_diameter: 36
  surface 13, 0, 0, diameter: 50
  cfg.ray_paths = []
  cfg.merit = nil
  cfg.merit_modes = [
    {
      name: "geometric",
      terms: [
        { kind: "spot_rms_t", field: 0, wavelength: 0.0005876, weight: 1600 },
        { kind: "spot_rms_s", field: 0, wavelength: 0.0005876, weight: 1600 },
        { kind: "spot_rms_worst", field: 0, wavelength: 0.0005876, weight: 1200 },
        { kind: "spot_ee_radius", field: 0, wavelength: 0.0005876, fraction: 0.8, weight: 1200 },
        { kind: "spot_rms_t", field: 1, wavelength: 0.0005876, weight: 1600 },
        { kind: "spot_rms_s", field: 1, wavelength: 0.0005876, weight: 1600 },
        { kind: "spot_rms_worst", field: 1, wavelength: 0.0005876, weight: 1200 },
        { kind: "spot_ee_radius", field: 1, wavelength: 0.0005876, fraction: 0.8, weight: 1200 },
        { kind: "spot_rms_t", field: 2, wavelength: 0.0005876, weight: 1920 },
        { kind: "spot_rms_s", field: 2, wavelength: 0.0005876, weight: 1920 },
        { kind: "spot_rms_worst", field: 2, wavelength: 0.0005876, weight: 1440 },
        { kind: "spot_ee_radius", field: 2, wavelength: 0.0005876, fraction: 0.8, weight: 1440 },
        { kind: "spot_rms_t", field: 3, wavelength: 0.0005876, weight: 2400 },
        { kind: "spot_rms_s", field: 3, wavelength: 0.0005876, weight: 2400 },
        { kind: "spot_rms_worst", field: 3, wavelength: 0.0005876, weight: 1800 },
        { kind: "spot_ee_radius", field: 3, wavelength: 0.0005876, fraction: 0.8, weight: 1800 },
        { kind: "spot_rms_t", field: 4, wavelength: 0.0005876, weight: 2880 },
        { kind: "spot_rms_s", field: 4, wavelength: 0.0005876, weight: 2880 },
        { kind: "spot_rms_worst", field: 4, wavelength: 0.0005876, weight: 2160 },
        { kind: "spot_ee_radius", field: 4, wavelength: 0.0005876, fraction: 0.8, weight: 2160 },
        { kind: "lateral_color", field: 1, wavelength: 0.0004861, comparison_wavelength: 0.0006563, weight: 25 },
        { kind: "lateral_color", field: 2, wavelength: 0.0004861, comparison_wavelength: 0.0006563, weight: 25 },
        { kind: "lateral_color", field: 3, wavelength: 0.0004861, comparison_wavelength: 0.0006563, weight: 15 },
        { kind: "lateral_color", field: 4, wavelength: 0.0004861, comparison_wavelength: 0.0006563, weight: 15 },
        { kind: "longitudinal_color", wavelength: 0.0004861, comparison_wavelength: 0.0006563, weight: 400 },
        { kind: "glass_role", surface_set: [1], weight: 0.0005 },
        { kind: "glass_role", surface_set: [3], weight: 0.0005 },
        { kind: "glass_role", surface_set: [5], weight: 0.0005 },
        { kind: "glass_role", surface_set: [7], weight: 0.0005 },
        { kind: "glass_role", surface_set: [9], weight: 0.0005 },
        { kind: "glass_role", surface_set: [11], weight: 0.0005 },
        { kind: "field_alive", field: 0, weight: 10000, target: 1 },
        { kind: "field_alive", field: 1, weight: 10000, target: 1 },
        { kind: "field_alive", field: 2, weight: 10000, target: 1 },
        { kind: "field_alive", field: 3, weight: 10000, target: 1 },
        { kind: "field_alive", field: 4, weight: 10000, target: 1 },
        { kind: "spot_flatness", field: 0, wavelength: 0.0005876, weight: 400, target: 0 },
        { kind: "spot_flatness", field: 1, wavelength: 0.0005876, weight: 400, target: 0 },
        { kind: "spot_flatness", field: 2, wavelength: 0.0005876, weight: 480, target: 0 },
        { kind: "spot_flatness", field: 3, wavelength: 0.0005876, weight: 600, target: 0 },
        { kind: "spot_flatness", field: 4, wavelength: 0.0005876, weight: 720, target: 0 },
        { kind: "spot_astigmatism", field: 0, wavelength: 0.0005876, weight: 400, target: 0 },
        { kind: "spot_astigmatism", field: 1, wavelength: 0.0005876, weight: 400, target: 0 },
        { kind: "spot_astigmatism", field: 2, wavelength: 0.0005876, weight: 480, target: 0 },
        { kind: "spot_astigmatism", field: 3, wavelength: 0.0005876, weight: 600, target: 0 },
        { kind: "spot_astigmatism", field: 4, wavelength: 0.0005876, weight: 720, target: 0 },
        { kind: "pupil_fill", field: 0, weight: 1000 },
        { kind: "pupil_fill", field: 1, weight: 1000 },
        { kind: "pupil_fill", field: 2, weight: 1000 },
        { kind: "pupil_fill", field: 3, weight: 1000 },
        { kind: "pupil_fill", field: 4, weight: 1000 },
      ],
    },
    {
      name: "wavefront",
      terms: [
        { kind: "spot_rms_t", field: 0, wavelength: 0.0005876, weight: 1600 },
        { kind: "spot_rms_s", field: 0, wavelength: 0.0005876, weight: 1600 },
        { kind: "spot_rms_worst", field: 0, wavelength: 0.0005876, weight: 1200 },
        { kind: "spot_ee_radius", field: 0, wavelength: 0.0005876, fraction: 0.8, weight: 1200 },
        { kind: "spot_flatness", field: 0, wavelength: 0.0005876, weight: 400, target: 0 },
        { kind: "spot_flatness", field: 1, wavelength: 0.0005876, weight: 400, target: 0 },
        { kind: "spot_flatness", field: 2, wavelength: 0.0005876, weight: 480, target: 0 },
        { kind: "spot_flatness", field: 3, wavelength: 0.0005876, weight: 600, target: 0 },
        { kind: "spot_flatness", field: 4, wavelength: 0.0005876, weight: 720, target: 0 },
        { kind: "spot_astigmatism", field: 0, wavelength: 0.0005876, weight: 400, target: 0 },
        { kind: "spot_astigmatism", field: 1, wavelength: 0.0005876, weight: 400, target: 0 },
        { kind: "spot_astigmatism", field: 2, wavelength: 0.0005876, weight: 480, target: 0 },
        { kind: "spot_astigmatism", field: 3, wavelength: 0.0005876, weight: 600, target: 0 },
        { kind: "spot_astigmatism", field: 4, wavelength: 0.0005876, weight: 720, target: 0 },
        { kind: "spot_rms_t", field: 1, wavelength: 0.0005876, weight: 1600 },
        { kind: "spot_rms_s", field: 1, wavelength: 0.0005876, weight: 1600 },
        { kind: "spot_rms_worst", field: 1, wavelength: 0.0005876, weight: 1200 },
        { kind: "spot_ee_radius", field: 1, wavelength: 0.0005876, fraction: 0.8, weight: 1200 },
        { kind: "spot_rms_t", field: 2, wavelength: 0.0005876, weight: 1920 },
        { kind: "spot_rms_s", field: 2, wavelength: 0.0005876, weight: 1920 },
        { kind: "spot_rms_worst", field: 2, wavelength: 0.0005876, weight: 1440 },
        { kind: "spot_ee_radius", field: 2, wavelength: 0.0005876, fraction: 0.8, weight: 1440 },
        { kind: "spot_rms_t", field: 3, wavelength: 0.0005876, weight: 2400 },
        { kind: "spot_rms_s", field: 3, wavelength: 0.0005876, weight: 2400 },
        { kind: "spot_rms_worst", field: 3, wavelength: 0.0005876, weight: 1800 },
        { kind: "spot_ee_radius", field: 3, wavelength: 0.0005876, fraction: 0.8, weight: 1800 },
        { kind: "spot_rms_t", field: 4, wavelength: 0.0005876, weight: 2880 },
        { kind: "spot_rms_s", field: 4, wavelength: 0.0005876, weight: 2880 },
        { kind: "spot_rms_worst", field: 4, wavelength: 0.0005876, weight: 2160 },
        { kind: "spot_ee_radius", field: 4, wavelength: 0.0005876, fraction: 0.8, weight: 2160 },
        { kind: "lateral_color", field: 1, wavelength: 0.0004861, comparison_wavelength: 0.0006563, weight: 25 },
        { kind: "lateral_color", field: 2, wavelength: 0.0004861, comparison_wavelength: 0.0006563, weight: 25 },
        { kind: "lateral_color", field: 3, wavelength: 0.0004861, comparison_wavelength: 0.0006563, weight: 15 },
        { kind: "lateral_color", field: 4, wavelength: 0.0004861, comparison_wavelength: 0.0006563, weight: 15 },
        { kind: "longitudinal_color", wavelength: 0.0004861, comparison_wavelength: 0.0006563, weight: 400 },
        { kind: "glass_role", surface_set: [1], weight: 0.0005 },
        { kind: "glass_role", surface_set: [3], weight: 0.0005 },
        { kind: "glass_role", surface_set: [5], weight: 0.0005 },
        { kind: "glass_role", surface_set: [7], weight: 0.0005 },
        { kind: "glass_role", surface_set: [9], weight: 0.0005 },
        { kind: "glass_role", surface_set: [11], weight: 0.0005 },
        { kind: "field_alive", field: 0, weight: 10000, target: 1 },
        { kind: "field_alive", field: 1, weight: 10000, target: 1 },
        { kind: "field_alive", field: 2, weight: 10000, target: 1 },
        { kind: "field_alive", field: 3, weight: 10000, target: 1 },
        { kind: "field_alive", field: 4, weight: 10000, target: 1 },
        { kind: "pupil_fill", field: 0, weight: 1000 },
        { kind: "pupil_fill", field: 1, weight: 1000 },
        { kind: "pupil_fill", field: 2, weight: 1000 },
        { kind: "pupil_fill", field: 3, weight: 1000 },
        { kind: "pupil_fill", field: 4, weight: 1000 },
      ],
    },
  ]
end

doc.optimization = {
  method: "dls",
  max_iter: 1000,
  tol: 1.0e-07,
  epsilon: 0.0001,
  num_rays: 256,
  grid_margin: 1,
  jacobian_workers: 1,
  central_diff: true,
  bfgs: true,
  variables: [
    { name: "s1_c", target: { type: "surface", id: 1, param: "curvature" }, min: -0.05, max: 0.05, active: true },
    { name: "s2_c", target: { type: "surface", id: 2, param: "curvature" }, min: -0.05, max: 0.05, active: true },
    { name: "s3_c", target: { type: "surface", id: 3, param: "curvature" }, min: -0.05, max: 0.05, active: true },
    { name: "s4_c", target: { type: "surface", id: 4, param: "curvature" }, min: -0.05, max: 0.05, active: true },
    { name: "s5_c", target: { type: "surface", id: 5, param: "curvature" }, min: -0.05, max: 0.05, active: true },
    { name: "s6_c", target: { type: "surface", id: 6, param: "curvature" }, min: -0.05, max: 0.05, active: true },
    { name: "s7_c", target: { type: "surface", id: 7, param: "curvature" }, min: -0.05, max: 0.05, active: true },
    { name: "s8_c", target: { type: "surface", id: 8, param: "curvature" }, min: -0.05, max: 0.05, active: true },
    { name: "s9_c", target: { type: "surface", id: 9, param: "curvature" }, min: -0.05, max: 0.05, active: true },
    { name: "s10_c", target: { type: "surface", id: 10, param: "curvature" }, min: -0.05, max: 0.05, active: true },
    { name: "s11_c", target: { type: "surface", id: 11, param: "curvature" }, min: -0.05, max: 0.05, active: true },
    { name: "s12_c", target: { type: "surface", id: 12, param: "curvature" }, min: -0.05, max: 0.05, active: true },
    { name: "s1_thk", target: { type: "surface", id: 1, param: "thickness" }, min: 8.0, max: 10, active: true },
    { name: "s2_thk", target: { type: "surface", id: 2, param: "thickness" }, min: 0.4, max: 40, active: true },
    { name: "s3_thk", target: { type: "surface", id: 3, param: "thickness" }, min: 8.0, max: 10, active: true },
    { name: "s4_thk", target: { type: "surface", id: 4, param: "thickness" }, min: 0.4, max: 40, active: true },
    { name: "s5_thk", target: { type: "surface", id: 5, param: "thickness" }, min: 8.0, max: 10, active: true },
    { name: "s6_thk", target: { type: "surface", id: 6, param: "thickness" }, min: 0.4, max: 40, active: true },
    { name: "s7_thk", target: { type: "surface", id: 7, param: "thickness" }, min: 8.0, max: 10, active: true },
    { name: "s8_thk", target: { type: "surface", id: 8, param: "thickness" }, min: 0.4, max: 40, active: true },
    { name: "s9_thk", target: { type: "surface", id: 9, param: "thickness" }, min: 8.0, max: 10, active: true },
    { name: "s11_thk", target: { type: "surface", id: 11, param: "thickness" }, min: 8.0, max: 10, active: true },
    { name: "s12_thk", target: { type: "surface", id: 12, param: "thickness" }, min: 0.4, max: 40, active: false },
    { name: "s1_dia", target: { type: "surface", id: 1, param: "diameter" }, min: 20, max: 45, active: false },
    { name: "s2_dia", target: { type: "surface", id: 2, param: "diameter" }, min: 20, max: 45, active: false },
    { name: "s3_dia", target: { type: "surface", id: 3, param: "diameter" }, min: 18, max: 40, active: false },
    { name: "s4_dia", target: { type: "surface", id: 4, param: "diameter" }, min: 18, max: 40, active: false },
    { name: "s5_dia", target: { type: "surface", id: 5, param: "diameter" }, min: 16, max: 38, active: false },
    { name: "s6_dia", target: { type: "surface", id: 6, param: "diameter" }, min: 16, max: 38, active: false },
    { name: "s7_dia", target: { type: "surface", id: 7, param: "diameter" }, min: 16, max: 38, active: false },
    { name: "s8_dia", target: { type: "surface", id: 8, param: "diameter" }, min: 16, max: 38, active: false },
    { name: "s9_dia", target: { type: "surface", id: 9, param: "diameter" }, min: 18, max: 40, active: false },
    { name: "s10_dia", target: { type: "surface", id: 10, param: "diameter" }, min: 18, max: 40, active: false },
    { name: "s11_dia", target: { type: "surface", id: 11, param: "diameter" }, min: 20, max: 45, active: false },
    { name: "s12_dia", target: { type: "surface", id: 12, param: "diameter" }, min: 20, max: 45, active: false },
    { name: "s1_nd", target: { type: "surface", id: 1, param: "nd" }, min: 1.4, max: 2, active: true },
    { name: "s1_vd", target: { type: "surface", id: 1, param: "vd" }, min: 20, max: 80, active: true },
    { name: "s3_nd", target: { type: "surface", id: 3, param: "nd" }, min: 1.4, max: 2, active: true },
    { name: "s3_vd", target: { type: "surface", id: 3, param: "vd" }, min: 20, max: 80, active: true },
    { name: "s5_nd", target: { type: "surface", id: 5, param: "nd" }, min: 1.4, max: 2, active: true },
    { name: "s5_vd", target: { type: "surface", id: 5, param: "vd" }, min: 20, max: 80, active: true },
    { name: "s7_nd", target: { type: "surface", id: 7, param: "nd" }, min: 1.4, max: 2, active: true },
    { name: "s7_vd", target: { type: "surface", id: 7, param: "vd" }, min: 20, max: 80, active: true },
    { name: "s9_nd", target: { type: "surface", id: 9, param: "nd" }, min: 1.4, max: 2, active: true },
    { name: "s9_vd", target: { type: "surface", id: 9, param: "vd" }, min: 20, max: 80, active: true },
    { name: "s11_nd", target: { type: "surface", id: 11, param: "nd" }, min: 1.4, max: 2, active: true },
    { name: "s11_vd", target: { type: "surface", id: 11, param: "vd" }, min: 20, max: 80, active: true },
    { name: "vp_dia", target: { type: "entrance_pupil", param: "diameter" }, min: 12.5, max: 12.5, active: true },
    { name: "vp_z", target: { type: "entrance_pupil", param: "axial_position" }, min: 0, max: 30, active: true },
    { name: "s10_thk", target: { type: "surface", id: 10, param: "thickness" }, min: 0.4, max: 40, active: true },
  ],
  constraints: [
    { id: "edge_e1", kind: "band", measure: "edge_thickness", surface: 1, lower: 8.0, upper: 20, weight: 100000, active: true },
    { id: "edge_e2", kind: "band", measure: "edge_thickness", surface: 3, lower: 8.0, upper: 20, weight: 100000, active: true },
    { id: "edge_e3", kind: "band", measure: "edge_thickness", surface: 5, lower: 8.0, upper: 20, weight: 100000, active: true },
    { id: "edge_e4", kind: "band", measure: "edge_thickness", surface: 7, lower: 8.0, upper: 20, weight: 100000, active: true },
    { id: "edge_e5", kind: "band", measure: "edge_thickness", surface: 9, lower: 8.0, upper: 20, weight: 100000, active: true },
    { id: "edge_e6", kind: "band", measure: "edge_thickness", surface: 11, lower: 8.0, upper: 20, weight: 100000, active: true },
    { id: "efl_band", kind: "band", measure: "efl", lower: 49.5, upper: 50.5, weight: 1000, active: true },
    { id: "center_t1", kind: "inequality_lower", measure: "thickness", surface: 1, lower: 8.0, weight: 100.0, active: true },
    { id: "center_t3", kind: "inequality_lower", measure: "thickness", surface: 3, lower: 8.0, weight: 100.0, active: true },
    { id: "center_t5", kind: "inequality_lower", measure: "thickness", surface: 5, lower: 8.0, weight: 100.0, active: true },
    { id: "center_t7", kind: "inequality_lower", measure: "thickness", surface: 7, lower: 8.0, weight: 100.0, active: true },
    { id: "center_t9", kind: "inequality_lower", measure: "thickness", surface: 9, lower: 8.0, weight: 100.0, active: true },
    { id: "center_t11", kind: "inequality_lower", measure: "thickness", surface: 11, lower: 8.0, weight: 100.0, active: true },
  ],
  glass_hull: { enabled: true, exploration_weight_factor: 1 },
  power_solve: { enabled: true, surfaces: [2, 4, 6, 7, 9, 11], color_scale: 100 },
  back_focus_solve: {
    enabled: true,
    surface: 12,
    type: "spot",
    num_rays: 256,
    wavelength: 0.0005876,
    weight_type: "uniform",
    schedule: { dominant_threshold: 0.5 },
    reference_surface: 12,
  },
  wavefront_reference: "image_plane",
  merit_schedule: {
    metric: "spot_diffraction",
    curve: "step",
    anchor_from: 1,
    anchor_to: 0.1,
    modes: [
      { name: "geometric", weight_from: 1, weight_to: 0, back_focus_type: "spot" },
      { name: "wavefront", weight_from: 0, weight_to: 1, back_focus_type: "spot" },
    ],
  },
  escape: {
    max_cycles: 4,
    global_workers: 8,
    distance_threshold: 0.05,
    h_initial: 2,
    w_initial: 1,
    h_mult: 2,
    w_mult: 1.3,
    escape_iter_frac: 0.45,
    w_span: 4,
    initial_perturb: 0.1,
    max_seconds: 28800,
    min_throughput_ratio: 0.9,
  },
}

doc.chief = {
  fields: [
    { angle: 0, direction: [0, 1] },
    { angle: 11.5, direction: [0, 1], vignetting: { decenter_x: 0, decenter_y: 0, compression_x: 0, compression_y: 0.25 } },
    { angle: 16.1, direction: [0, 1], vignetting: { decenter_x: 0, decenter_y: 0, compression_x: 0, compression_y: 0.35 } },
    { angle: 19.55, direction: [0, 1], vignetting: { decenter_x: 0, decenter_y: 0, compression_x: 0, compression_y: 0.425 } },
    { angle: 23, direction: [0, 1], vignetting: { decenter_x: 0, decenter_y: 0, compression_x: 0, compression_y: 0.5 } },
  ],
  reference_surface: 13,
  pupil: { mode: "entrance_pupil_position", axial_position: 15 },
  aperture: { entrance_pupil_diameter: 12.5 },
  num_rays: 256,
  grid_type: "hex",
  dump_map: true,
  reference_wavelength: 0.0005876,
}

puts doc.to_yaml
