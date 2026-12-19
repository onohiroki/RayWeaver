# Ruby DSL for samples/simple-zoom-input.yaml (surface/glass defaults omitted)
doc = document

doc.section(:metadata).notes = "3-config zoom lens (config0/1/2 = wide/mid/tele) with shared-variable DLS\noptimisation, fuzzy image-height / incident-angle constraints, and\nray_paths (render-only metadata). Input of simple-zoom-demo.rb.\n"

glass label: "BK7", nd: 1.5168, vd: 64.1673
glass label: "F2", nd: 1.62004, vd: 36.37

doc.optimization = {
  method: "dls",
  max_iter: 500,
  mu: 0.1,
  tol: 0.0001,
  epsilon: 0.0001,
  num_rays: 256,
  mu_con_max: 10.0,
  grid_margin: 1.0,
  shared_variables: [
    {
      name: "s1_curvature",
      min: -0.2,
      max: 0.2,
      active: true,
      bindings: [
        { config: "config0", id: 1, param: "curvature" },
        { config: "config1", id: 1, param: "curvature" },
        { config: "config2", id: 1, param: "curvature" },
      ],
    },
    {
      name: "s2_curvature",
      min: -0.2,
      max: 0.2,
      active: true,
      bindings: [
        { config: "config0", id: 2, param: "curvature" },
        { config: "config1", id: 2, param: "curvature" },
        { config: "config2", id: 2, param: "curvature" },
      ],
    },
    {
      name: "s3_curvature",
      min: -0.2,
      max: 0.2,
      active: true,
      bindings: [
        { config: "config0", id: 3, param: "curvature" },
        { config: "config1", id: 3, param: "curvature" },
        { config: "config2", id: 3, param: "curvature" },
      ],
    },
    {
      name: "s4_curvature",
      min: -0.2,
      max: 0.2,
      active: true,
      bindings: [
        { config: "config0", id: 4, param: "curvature" },
        { config: "config1", id: 4, param: "curvature" },
        { config: "config2", id: 4, param: "curvature" },
      ],
    },
    {
      name: "s5_curvature",
      min: -0.2,
      max: 0.2,
      active: true,
      bindings: [
        { config: "config0", id: 5, param: "curvature" },
        { config: "config1", id: 5, param: "curvature" },
        { config: "config2", id: 5, param: "curvature" },
      ],
    },
    {
      name: "s6_curvature",
      min: -0.2,
      max: 0.2,
      active: true,
      bindings: [
        { config: "config0", id: 6, param: "curvature" },
        { config: "config1", id: 6, param: "curvature" },
        { config: "config2", id: 6, param: "curvature" },
      ],
    },
    {
      name: "s7_curvature",
      min: -0.2,
      max: 0.2,
      active: true,
      bindings: [
        { config: "config0", id: 7, param: "curvature" },
        { config: "config1", id: 7, param: "curvature" },
        { config: "config2", id: 7, param: "curvature" },
      ],
    },
    {
      name: "s1_thickness",
      min: 8.0,
      max: 20.0,
      active: true,
      bindings: [
        { config: "config0", id: 1, param: "thickness" },
        { config: "config1", id: 1, param: "thickness" },
        { config: "config2", id: 1, param: "thickness" },
      ],
    },
    {
      name: "s3_thickness",
      min: 8.0,
      max: 20.0,
      active: true,
      bindings: [
        { config: "config0", id: 3, param: "thickness" },
        { config: "config1", id: 3, param: "thickness" },
        { config: "config2", id: 3, param: "thickness" },
      ],
    },
    {
      name: "s5_thickness",
      min: 8.0,
      max: 20.0,
      active: true,
      bindings: [
        { config: "config0", id: 5, param: "thickness" },
        { config: "config1", id: 5, param: "thickness" },
        { config: "config2", id: 5, param: "thickness" },
      ],
    },
    {
      name: "s7_thickness",
      min: 0.5,
      max: 5.0,
      active: true,
      bindings: [
        { config: "config0", id: 7, param: "thickness" },
        { config: "config1", id: 7, param: "thickness" },
        { config: "config2", id: 7, param: "thickness" },
      ],
    },
  ],
  local_variables: [
    { name: "config0_s2_thickness", config: "config0", target: { type: "surface", id: 2, param: "thickness" }, min: 0.1, max: 200.0, active: true },
    { name: "config0_s4_thickness", config: "config0", target: { type: "surface", id: 4, param: "thickness" }, min: 0.1, max: 200.0, active: true },
    { name: "config0_s6_thickness", config: "config0", target: { type: "surface", id: 6, param: "thickness" }, min: 0.1, max: 200.0, active: true },
    { name: "config1_s2_thickness", config: "config1", target: { type: "surface", id: 2, param: "thickness" }, min: 0.1, max: 200.0, active: true },
    { name: "config1_s4_thickness", config: "config1", target: { type: "surface", id: 4, param: "thickness" }, min: 0.1, max: 200.0, active: true },
    { name: "config1_s6_thickness", config: "config1", target: { type: "surface", id: 6, param: "thickness" }, min: 0.1, max: 200.0, active: true },
    { name: "config2_s2_thickness", config: "config2", target: { type: "surface", id: 2, param: "thickness" }, min: 0.1, max: 200.0, active: true },
    { name: "config2_s4_thickness", config: "config2", target: { type: "surface", id: 4, param: "thickness" }, min: 0.1, max: 200.0, active: true },
    { name: "config2_s6_thickness", config: "config2", target: { type: "surface", id: 6, param: "thickness" }, min: 0.1, max: 200.0, active: true },
  ],
  constraints: [],
}

doc.chief = {
  pupil: { mode: "aperture_stop", stop_surface: 1 },
  reference_surface: 7,
  reference_wavelength: 0.00058756,
  num_rays: 256,
  fields: [
    { image_height: 0.0 },
    { image_height: 10.0 },
    { image_height: 15.0 },
  ],
}

config id: "config0", name: "Config0", weight: 2.0, active: true do |cfg|
  field id: 0, angle_deg: 0.0, weight: 1.0
  field angle_deg: 4.58, weight: 1.0
  field angle_deg: 7.09, weight: 1.0
  wavelength id: 0, value: 0.00058756, weight: 1.0
  surface curvature: 0.007692308, thickness: 10.0, material: { key: "BK7" }, diameter: 40.0
  surface curvature: -0.01, thickness: 20.0, diameter: 40.0
  surface curvature: -0.01, thickness: 10.0, material: { key: "F2" }, diameter: 40.0
  surface curvature: 0.01, thickness: 80.0, diameter: 40.0
  surface curvature: 0.01, thickness: 10.0, material: { key: "BK7" }, diameter: 40.0
  surface curvature: -0.01, thickness: 40.0, diameter: 40.0
  surface curvature: 0.001, thickness: 0.0, diameter: 40.0
  cfg.ray_paths = [
    { object_surface: 0, image_surface: 7, stop_surface: 1 },
  ]
  cfg.merit = {
    type: "spot_rms",
    terms: [
      { kind: "spot_rms", field: 0, wavelength: 0.00058756, weight: 1.0 },
      { kind: "spot_rms", field: 1, wavelength: 0.00058756, weight: 0.3 },
      { kind: "spot_rms", field: 2, wavelength: 0.00058756, weight: 0.1 },
    ],
  }
  cfg.constraints = [
    { id: "img_h0", kind: "fuzzy", measure: "image_height", field: 0, target: 0.0, band_width: 0.5, softness: 5.0, weight: 1.0, active: true },
    { id: "img_h1", kind: "fuzzy", measure: "image_height", field: 1, target: 10.0, band_width: 0.5, softness: 5.0, weight: 1.0, active: true },
    { id: "img_h2", kind: "fuzzy", measure: "image_height", field: 2, target: 15.0, band_width: 0.5, softness: 5.0, weight: 1.0, active: true },
    { id: "inc_a0", kind: "fuzzy", measure: "incident_angle", field: 0, surface: 1, target: 0.0, band_width: 0.5, softness: 3.0, weight: 0.5, active: true },
    { id: "inc_a1", kind: "fuzzy", measure: "incident_angle", field: 1, surface: 1, target: 5.61, band_width: 2.0, softness: 5.0, weight: 0.5, active: true },
    { id: "inc_a2", kind: "fuzzy", measure: "incident_angle", field: 2, surface: 1, target: 9.27, band_width: 2.0, softness: 5.0, weight: 0.5, active: true },
    { id: "gap12", kind: "inequality_lower", measure: "thickness", surface: 2, lower: 5.0, weight: 10.0, active: true },
    { id: "center_t1", kind: "inequality_lower", measure: "thickness", surface: 1, lower: 8.0, weight: 100.0, active: true },
    { id: "edge_t1", kind: "inequality_lower", measure: "edge_thickness", surface: 1, lower: 8.0, weight: 100.0, active: true },
    { id: "center_t3", kind: "inequality_lower", measure: "thickness", surface: 3, lower: 8.0, weight: 100.0, active: true },
    { id: "edge_t3", kind: "inequality_lower", measure: "edge_thickness", surface: 3, lower: 8.0, weight: 100.0, active: true },
    { id: "center_t5", kind: "inequality_lower", measure: "thickness", surface: 5, lower: 8.0, weight: 100.0, active: true },
    { id: "edge_t5", kind: "inequality_lower", measure: "edge_thickness", surface: 5, lower: 8.0, weight: 100.0, active: true },
  ]
end

config id: "config1", name: "Config1", weight: 2.0, active: true do |cfg|
  field id: 0, angle_deg: 0.0, weight: 1.0
  field angle_deg: 3.52, weight: 1.0
  field angle_deg: 5.3, weight: 1.0
  wavelength id: 0, value: 0.00058756, weight: 1.0
  surface curvature: 0.007692308, thickness: 10.0, material: { key: "BK7" }, diameter: 40.0
  surface curvature: -0.01, thickness: 50.0, diameter: 40.0
  surface curvature: -0.01, thickness: 10.0, material: { key: "F2" }, diameter: 40.0
  surface curvature: 0.01, thickness: 50.0, diameter: 40.0
  surface curvature: 0.01, thickness: 10.0, material: { key: "BK7" }, diameter: 40.0
  surface curvature: -0.01, thickness: 40.0, diameter: 40.0
  surface curvature: 0.001, thickness: 0.0, diameter: 40.0
  cfg.ray_paths = [
    { object_surface: 0, image_surface: 7, stop_surface: 1 },
  ]
  cfg.merit = {
    type: "spot_rms",
    terms: [
      { kind: "spot_rms", field: 0, wavelength: 0.00058756, weight: 1.0 },
      { kind: "spot_rms", field: 1, wavelength: 0.00058756, weight: 0.3 },
      { kind: "spot_rms", field: 2, wavelength: 0.00058756, weight: 0.1 },
    ],
  }
  cfg.constraints = [
    { id: "img_h0", kind: "fuzzy", measure: "image_height", field: 0, target: 0.0, band_width: 0.5, softness: 5.0, weight: 1.0, active: true },
    { id: "img_h1", kind: "fuzzy", measure: "image_height", field: 1, target: 10.0, band_width: 0.5, softness: 5.0, weight: 1.0, active: true },
    { id: "img_h2", kind: "fuzzy", measure: "image_height", field: 2, target: 15.0, band_width: 0.5, softness: 5.0, weight: 1.0, active: true },
    { id: "inc_a0", kind: "fuzzy", measure: "incident_angle", field: 0, surface: 1, target: 0.0, band_width: 0.5, softness: 3.0, weight: 0.5, active: true },
    { id: "inc_a1", kind: "fuzzy", measure: "incident_angle", field: 1, surface: 1, target: 4.93, band_width: 2.0, softness: 5.0, weight: 0.5, active: true },
    { id: "inc_a2", kind: "fuzzy", measure: "incident_angle", field: 2, surface: 1, target: 6.73, band_width: 2.0, softness: 5.0, weight: 0.5, active: true },
    { id: "center_t1", kind: "inequality_lower", measure: "thickness", surface: 1, lower: 8.0, weight: 100.0, active: true },
    { id: "edge_t1", kind: "inequality_lower", measure: "edge_thickness", surface: 1, lower: 8.0, weight: 100.0, active: true },
    { id: "center_t3", kind: "inequality_lower", measure: "thickness", surface: 3, lower: 8.0, weight: 100.0, active: true },
    { id: "edge_t3", kind: "inequality_lower", measure: "edge_thickness", surface: 3, lower: 8.0, weight: 100.0, active: true },
    { id: "center_t5", kind: "inequality_lower", measure: "thickness", surface: 5, lower: 8.0, weight: 100.0, active: true },
    { id: "edge_t5", kind: "inequality_lower", measure: "edge_thickness", surface: 5, lower: 8.0, weight: 100.0, active: true },
  ]
end

config id: "config2", name: "Config2", weight: 2.0, active: true do |cfg|
  field id: 0, angle_deg: 0.0, weight: 1.0
  field angle_deg: 3.19, weight: 1.0
  field angle_deg: 5.06, weight: 1.0
  wavelength id: 0, value: 0.00058756, weight: 1.0
  surface curvature: 0.007692308, thickness: 10.0, material: { key: "BK7" }, diameter: 40.0
  surface curvature: -0.01, thickness: 80.0, diameter: 40.0
  surface curvature: -0.01, thickness: 10.0, material: { key: "F2" }, diameter: 40.0
  surface curvature: 0.01, thickness: 20.0, diameter: 40.0
  surface curvature: 0.01, thickness: 10.0, material: { key: "BK7" }, diameter: 40.0
  surface curvature: -0.01, thickness: 40.0, diameter: 40.0
  surface curvature: 0.001, thickness: 0.0, diameter: 40.0
  cfg.ray_paths = [
    { object_surface: 0, image_surface: 7, stop_surface: 1 },
  ]
  cfg.merit = {
    type: "spot_rms",
    terms: [
      { kind: "spot_rms", field: 0, wavelength: 0.00058756, weight: 1.0 },
      { kind: "spot_rms", field: 1, wavelength: 0.00058756, weight: 0.3 },
      { kind: "spot_rms", field: 2, wavelength: 0.00058756, weight: 0.1 },
    ],
  }
  cfg.constraints = [
    { id: "img_h0", kind: "fuzzy", measure: "image_height", field: 0, target: 0.0, band_width: 0.5, softness: 5.0, weight: 1.0, active: true },
    { id: "img_h1", kind: "fuzzy", measure: "image_height", field: 1, target: 10.0, band_width: 0.5, softness: 5.0, weight: 1.0, active: true },
    { id: "img_h2", kind: "fuzzy", measure: "image_height", field: 2, target: 15.0, band_width: 0.5, softness: 5.0, weight: 1.0, active: true },
    { id: "inc_a0", kind: "fuzzy", measure: "incident_angle", field: 0, surface: 1, target: 0.0, band_width: 0.5, softness: 3.0, weight: 0.5, active: true },
    { id: "inc_a1", kind: "fuzzy", measure: "incident_angle", field: 1, surface: 1, target: 3.36, band_width: 2.0, softness: 5.0, weight: 0.5, active: true },
    { id: "inc_a2", kind: "fuzzy", measure: "incident_angle", field: 2, surface: 1, target: 5.06, band_width: 2.0, softness: 5.0, weight: 0.5, active: true },
    { id: "center_t1", kind: "inequality_lower", measure: "thickness", surface: 1, lower: 8.0, weight: 100.0, active: true },
    { id: "edge_t1", kind: "inequality_lower", measure: "edge_thickness", surface: 1, lower: 8.0, weight: 100.0, active: true },
    { id: "center_t3", kind: "inequality_lower", measure: "thickness", surface: 3, lower: 8.0, weight: 100.0, active: true },
    { id: "edge_t3", kind: "inequality_lower", measure: "edge_thickness", surface: 3, lower: 8.0, weight: 100.0, active: true },
    { id: "center_t5", kind: "inequality_lower", measure: "thickness", surface: 5, lower: 8.0, weight: 100.0, active: true },
    { id: "edge_t5", kind: "inequality_lower", measure: "edge_thickness", surface: 5, lower: 8.0, weight: 100.0, active: true },
  ]
end

puts doc.to_yaml
