# Ruby DSL for samples/ghost-demo-dbg-input.yaml (surface/glass defaults omitted)
doc = document

doc.section(:metadata).notes = "Ghost-ray trace sample on the optimised double-Gauss (6 elements / 14\nsurfaces, 50 mm f/2.8). Each ray carries an ordered surface-ID list; a\ndirection reversal in the list means REFLECTION (Ono et al., Optical\nReview 32:402-411). One double-reflection ghost path\n[0,1,2,3,4,3,2,3,4,...,14] (reflect at 4, reversed refraction through 3,\nreflect at 2) plus a normal reference ray. The chief section lets\nghost-demo.rb re-adjust lens diameters before plotting.\n"

glass key: "1.63854:55.42", nd: 1.63854, vd: 55.42
glass key: "1.64831:33.84", nd: 1.64831, vd: 33.84
glass key: "1.64611:33.76", nd: 1.6461051462039054, vd: 33.75755661109335
glass key: "1.63623:55.53", nd: 1.6362278540802329, vd: 55.52508513802422

config id: "0", name: "double-gauss (50 mm f/2.8, optimised)" do |cfg|
  surface 1, 49.39374070000524, 3.013603316453576, { nd: 1.63623, vd: 55.53 }, conic: 0, diameter: 18
  surface 2, 97.04161219490474, 0.5184432452140856, conic: 0, diameter: 18
  surface 3, -109.21057661676932, 0.8126157678070938, { nd: 1.64611, vd: 33.76 }, conic: 0, diameter: 15
  surface 4, 70.76305057967143, 3.1731970834633985, conic: 0, diameter: 15
  surface 5, 58.14422502180859, 2.142997019955993, { nd: 1.63623, vd: 55.53 }, conic: 0, diameter: 20
  surface 6, 272.0932143179719, 3.2149368683136057, conic: 0, diameter: 20
  surface conic: 0, thickness: 3, diameter: 18
  surface 8, -181.89976777904423, 3.202201805161384, { nd: 1.63623, vd: 55.53 }, conic: 0, diameter: 26
  surface 9, -74.53609397955607, 3.986917017474553, conic: 0, diameter: 26
  surface 10, -80.35681114132403, 1.8999639628475151, { nd: 1.64611, vd: 33.76 }, conic: 0, diameter: 28
  surface 11, -62.4924967454139, 0.5, conic: 0, diameter: 28
  surface 12, -463.2639923404278, 4.189434775190698, { nd: 1.63623, vd: 55.53 }, conic: 0, diameter: 36
  surface 13, -44.26112593289344, 45.20954468548704, conic: 0, diameter: 36
  surface conic: 0, thickness: 0, diameter: 44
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

doc.rays = {
  rays: [
    {
      id: "ghost_reflect_s4_s2",
      wavelength: 0.0005876,
      initial: { origin: [0.0, 5.0, -100.0], direction: [0.0, 0.0, 1.0] },
      path: [0, 1, 2, 3, 4, 3, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14],
    },
    {
      id: "normal_reference",
      wavelength: 0.0005876,
      initial: { origin: [0.0, 5.0, -100.0], direction: [0.0, 0.0, 1.0] },
      path: [0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14],
    },
  ],
}

puts doc.to_yaml
