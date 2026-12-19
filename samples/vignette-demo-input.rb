# Ruby DSL for samples/vignette-demo-input.yaml (surface/glass defaults omitted)
doc = document

doc.section(:metadata).notes = "Vignette demo input: the OPTIMIZED 6-element 50 mm f/2.8 double-Gauss\n(from doublegauss-result.yaml) with every fit-managed surface carrying a\ndeliberately oversized 36 mm computed_diameter so the \"before\" state reads\nas wasteful glass. `rayweave vignette` fits each surface without a fixed\ndiameter to its surviving-beam envelope (2x extent + clearance), settles\nper-field vignetting, and applies the min_glass_path (>= 0.5 mm)\nedge-thickness constraint. Surface 7 (fixed stop D=17.5) and the image\nplane (D=44) declare a diameter and are fixed.\nchief.pupil.stop_surface: 7; the pupil is the stop's paraxial entrance image.\nThe `rays` section carries hand-written marginal rays (12.5 mm\nbundles) so the initial diagram draws every field at the same width. Input\nof vignette-demo.rb.\n"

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

config id: "config0", name: "nominal", weight: 0, active: true do |cfg|
  surface 1, 33.56596215098807, 3.9606080741488947, { nd: 1.6479054045957615, vd: 55.99968862378612 }, computed_diameter: 36.0
  surface 2, 241.80593748187223, 1.1431075710335505, computed_diameter: 36.0
  surface 3, -97.84670882017936, 1.6411303452513841, { nd: 1.6447460448732198, vd: 33.370063241967586 }, computed_diameter: 36.0
  surface 4, 55.99580673968172, 3.5746475721623603, computed_diameter: 36.0
  surface 5, 53.343957716370966, 2.8998786681153645, { nd: 1.6479054045957615, vd: 55.99968862378612 }, computed_diameter: 36.0
  surface 6, 89.78008756427992, 3.697084046177597, computed_diameter: 36.0
  surface thickness: 3.0, diameter: 17.50278054973999
  surface 8, -79.5392983239215, 3.013299663903782, { nd: 1.6479054045957615, vd: 55.99968862378612 }, computed_diameter: 36.0
  surface 9, -67.94565959206305, 3.330893754449909, computed_diameter: 36.0
  surface 10, -70.16508667678417, 1.7808286650571612, { nd: 1.6447460448732198, vd: 33.370063241967586 }, computed_diameter: 36.0
  surface 11, -58.40120797313765, 0.5, computed_diameter: 36.0
  surface 12, 123.0787597276495, 3.864591699904343, { nd: 1.6479054045957615, vd: 55.99968862378612 }, computed_diameter: 36.0
  surface 13, -68.94881899484034, 40.51095990998758, computed_diameter: 36.0
  surface thickness: 0.0, diameter: 44.0
end

doc.rays = {
  polarization: [1, 0, 0, 1],
  rays: [
    {
      id: "marginal_f0_Yplus",
      wavelength: 0.00058756,
      initial: { origin: [0, 6.25, -100], direction: [0, 0, 1] },
      path: [0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14],
      lenient: true,
    },
    {
      id: "marginal_f0_Yminus",
      wavelength: 0.00058756,
      initial: { origin: [0, -6.25, -100], direction: [0, 0, 1] },
      path: [0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14],
      lenient: true,
    },
    {
      id: "marginal_f1_Yplus",
      wavelength: 0.00058756,
      initial: { origin: [0, -14.741977981736348, -100], direction: [0, 0.17364817766693033, 0.9848077530122081] },
      path: [0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14],
      lenient: true,
    },
    {
      id: "marginal_f1_Yminus",
      wavelength: 0.00058756,
      initial: { origin: [0, -27.241977981736348, -100], direction: [0, 0.17364817766693033, 0.9848077530122081] },
      path: [0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14],
      lenient: true,
    },
    {
      id: "marginal_f2_Yplus",
      wavelength: 0.00058756,
      initial: { origin: [0, -28.42229620626527, -100], direction: [0, 0.2756373558169992, 0.9612616959383189] },
      path: [0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14],
      lenient: true,
    },
    {
      id: "marginal_f2_Yminus",
      wavelength: 0.00058756,
      initial: { origin: [0, -40.92229620626527, -100], direction: [0, 0.2756373558169992, 0.9612616959383189] },
      path: [0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14],
      lenient: true,
    },
    {
      id: "marginal_f3_Yplus",
      wavelength: 0.00058756,
      initial: { origin: [0, -44.28844048989606, -100], direction: [0, 0.39073112848927377, 0.9205048534524404] },
      path: [0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14],
      lenient: true,
    },
    {
      id: "marginal_f3_Yminus",
      wavelength: 0.00058756,
      initial: { origin: [0, -56.78844048989606, -100], direction: [0, 0.39073112848927377, 0.9205048534524404] },
      path: [0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14],
      lenient: true,
    },
  ],
}

doc.chief_rays = [
  {
    field_angle: 0,
    chief_ray: {
      id: "",
      wavelength: 0.00058756,
      initial: { origin: [0, 0, -100], direction: [0, 0, 1] },
      path: [0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14],
      lenient: true,
    },
  },
  {
    field_angle: 10,
    chief_ray: {
      id: "",
      wavelength: 0.00058756,
      initial: { origin: [0, -20.991977981736348, -100], direction: [0, 0.17364817766693033, 0.9848077530122081] },
      path: [0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14],
      lenient: true,
    },
  },
  {
    field_angle: 16,
    chief_ray: {
      id: "",
      wavelength: 0.00058756,
      initial: { origin: [0, -34.67229620626527, -100], direction: [0, 0.2756373558169992, 0.9612616959383189] },
      path: [0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14],
      lenient: true,
    },
  },
  {
    field_angle: 23,
    chief_ray: {
      id: "",
      wavelength: 0.00058756,
      initial: { origin: [0, -50.53844048989606, -100], direction: [0, 0.39073112848927377, 0.9205048534524404] },
      path: [0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14],
      lenient: true,
    },
  },
]

puts doc.to_yaml
