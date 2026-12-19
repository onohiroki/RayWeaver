# Ruby DSL for samples/escape-demo-input.yaml (surface/glass defaults omitted)
doc = document

doc.section(:metadata).notes = "Input for samples/escape-demo.rb (default lens).\nEscape-function global optimisation of a degraded US2645157 triplet:\n3 fields (0/16/24 deg), d/F/C wavelengths, 4 curvature variables\n(s1/s3/s6/s7), DLS max_iter 200 with 4 escape cycles / 3 workers.\nThe merit is the off-axis spot set (spot_rms + spot_rms_worst per field)\nwith NO wavefront term: the full spot_rms_t/_s/_weighted/spot_ee_radius\nset collapses the landscape to a single basin, so the escape merit keeps\nonly the spot_rms backbone plus one spot_rms_worst term per field to\npreserve multiple local minima (5 found). The escape then robustly finds\nthe well-corrected basin (0/16/24 deg Strehl ~0.99/~0.11/~0.63 — the 24°\nouter field is already >= 0.5). escape-demo.rb reports the per-field\nbest-focus Strehl of the extracted best minimum with\n`rayweave psf --best-focus`; it does not refine, so a 4-cycle spot-merit\nrun typically reports below 0.5 (a full 30-cycle run reaches 0.76-0.84).\nFeed to `rayweave escape` to get global_result.minima[]; the macro demo\nwraps it with --verbose + JSONL progress.\n"

doc.chief = {
  pupil: { mode: "aperture_stop", stop_surface: 5 },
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
  max_iter: 200,
  escape: { max_cycles: 4, global_workers: 3, distance_threshold: 0.15, h_initial: 0.5, w_initial: 0.4, h_mult: 2.0, w_mult: 1.3 },
  pso: { max_cycles: 4, global_workers: 3, distance_threshold: 0.15, swarm_size: 30, pso_iterations: 40 },
  variables: [
    { name: "s1_curvature", target: { type: "surface", id: 1, param: "curvature" }, min: 0.02, max: 0.3, active: true },
    { name: "s3_curvature", target: { type: "surface", id: 3, param: "curvature" }, min: -0.3, max: -0.01, active: true },
    { name: "s6_curvature", target: { type: "surface", id: 6, param: "curvature" }, min: 0.005, max: 0.5, active: true },
    { name: "s7_curvature", target: { type: "surface", id: 7, param: "curvature" }, min: -0.3, max: -0.01, active: true },
  ],
}

config id: "config0", name: "degraded_start", active: true do |cfg|
  field id: 0, angle_deg: 0.0, weight: 1.0
  field angle_deg: 16.0, weight: 1.0
  field angle_deg: 24.0, weight: 0.5
  wavelength id: 0, value: 0.0004861, weight: 1.0
  wavelength value: 0.0005876, weight: 1.0
  wavelength value: 0.0006563, weight: 1.0
  surface curvature: 0.12, thickness: 1.524, material: { nd: 1.63854, vd: 55.42 }
  surface 2, -239.3967954752, 2.3368
  surface curvature: -0.05, thickness: 0.508, material: { nd: 1.64831, vd: 33.84 }
  surface 4, 10.5917184406, 1.4986
  surface 5, 0.0, 1.016, diameter: 3.7825297358
  surface curvature: 0.025, thickness: 1.524, material: { nd: 1.63854, vd: 55.42 }
  surface curvature: -0.15, thickness: 21.36695183553
  surface 8, 0.0, 0.0
  cfg.merit = {
    type: "weighted_sum",
    terms: [
      { kind: "spot_rms", field: 0, wavelength: 0.0004861, weight: 2.0 },
      { kind: "spot_rms", field: 0, wavelength: 0.0005876, weight: 2.0 },
      { kind: "spot_rms", field: 0, wavelength: 0.0006563, weight: 2.0 },
      { kind: "spot_rms", field: 1, wavelength: 0.0004861, weight: 1.0 },
      { kind: "spot_rms_worst", field: 1, wavelength: 0.0004861, weight: 0.5 },
      { kind: "spot_rms", field: 1, wavelength: 0.0005876, weight: 1.0 },
      { kind: "spot_rms_worst", field: 1, wavelength: 0.0005876, weight: 0.5 },
      { kind: "spot_rms", field: 1, wavelength: 0.0006563, weight: 1.0 },
      { kind: "spot_rms_worst", field: 1, wavelength: 0.0006563, weight: 0.5 },
      { kind: "spot_rms", field: 2, wavelength: 0.0004861, weight: 0.5 },
      { kind: "spot_rms_worst", field: 2, wavelength: 0.0004861, weight: 0.3 },
      { kind: "spot_rms", field: 2, wavelength: 0.0005876, weight: 0.5 },
      { kind: "spot_rms_worst", field: 2, wavelength: 0.0005876, weight: 0.3 },
      { kind: "spot_rms", field: 2, wavelength: 0.0006563, weight: 0.5 },
      { kind: "spot_rms_worst", field: 2, wavelength: 0.0006563, weight: 0.3 },
    ],
  }
end

puts doc.to_yaml
