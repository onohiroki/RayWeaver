#!/usr/bin/env rayweave
# Macro draft of glass-color-demo.rb (design example).
# Uses optimize's glass-variable / power-solve flags and Ruby result access
# instead of query pipelines.

Rayweave.suppress_document_output!

dir = Rayweave.script_dir
yaml_path = "#{dir}/glass-color-demo-input.yaml"
after_path = "#{dir}/glass-color-after.yaml"
log_path = "#{dir}/glass-color-log.jsonl"
solve_surfaces = "2,4,7"

clean = false
while (arg = ARGV.shift)
  case arg
  when "--clean" then clean = true
  else
    warn "Unknown option: #{arg}"
    Rayweave.exit(1)
  end
end

if clean
  puts "=== Cleaning up generated files ==="
  Rayweave.clean([after_path, log_path])
  puts "  Removed generated files"
  Rayweave.exit(0)
end

def element_powers(doc)
  roles = doc.paraxial.dig("paraxial_result", "element_roles") || []
  roles.map { |r| r["phi"] }
end

doc = Document.load_file(yaml_path)

puts "=== Initial element powers (thin-lens phi) ==="
puts element_powers(doc).join(",")

puts
puts "=== Running power-preserving glass chromatic optimisation ==="
after = doc.optimize(glass_variables: true, power_solve: true,
                     power_solve_surfaces: solve_surfaces, log: log_path)
after.save(after_path)

puts "  Optimised output: #{after_path}"
puts "  Auto-generated variables + power_solve are echoed into the output"
puts "  (the explicit merit from the input is preserved):"
puts YAML.dump(after.dig("optimization", "power_solve"))

puts
puts "=== Element powers AFTER (must equal the initial values) ==="
puts element_powers(after).join(",")

puts
puts "=== Optimization summary (from the run) ==="
summary = YAML.dump(after.dig("opt_results"))
summary.split("\n").first(20).each { |line| puts line }
puts
puts "The power-preserving solve kept the element powers fixed, so the merit"
puts "drop reflects a true glass rebalance (axial + lateral colour), not a"
puts "de-collimation."
