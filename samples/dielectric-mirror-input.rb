# Ruby DSL for samples/dielectric-mirror-input.yaml (surface/glass defaults omitted)
doc = document

doc.section(:metadata).notes = "TMM (transfer-matrix) input for `rayweave tmm`, used by run-demo.rb step 7:\n9-layer quarter-wave Bragg reflector (SiO2 n=1.46 / TiO2 n=2.35) on glass\n(n=1.52), design wavelength 550 nm. Expects rs/rp ~ 1 at 550 nm.\n"

doc.n_air = 1.0

doc.n_substrate = 1.52

doc.lambda = 0.00055

doc.theta_deg = 0

doc.layers = [
  { thickness: 94.2, n: 1.46 },
  { thickness: 58.5, n: 2.35 },
  { thickness: 94.2, n: 1.46 },
  { thickness: 58.5, n: 2.35 },
  { thickness: 94.2, n: 1.46 },
  { thickness: 58.5, n: 2.35 },
  { thickness: 94.2, n: 1.46 },
  { thickness: 58.5, n: 2.35 },
  { thickness: 94.2, n: 1.46 },
]

puts doc.to_yaml
