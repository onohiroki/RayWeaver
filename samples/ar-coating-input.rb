# Ruby DSL for samples/ar-coating-input.yaml (surface/glass defaults omitted)
doc = document

doc.section(:metadata).notes = "TMM (transfer-matrix) input for `rayweave tmm`, used by run-demo.rb step 7:\nsingle-layer MgF2 anti-reflection coating on N-SK16 (n=1.62), quarter-wave\nat 550 nm (t=99.6 nm). Expects rs/rp ~ 0 at 550 nm.\n"

doc.n_air = 1.0

doc.n_substrate = 1.62

doc.lambda = 0.00055

doc.theta_deg = 0

doc.layers = [
  { thickness: 99.6, n: 1.38 },
]

puts doc.to_yaml
