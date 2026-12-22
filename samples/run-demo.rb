#!/usr/bin/env rayweave
# Macro draft of run-demo.rb (design example).
# Shows chained Documents, Result#document from file-output commands, YAML
# default module, and in-memory result tables replacing query --each.

Rayweave.suppress_document_output!

dir = Rayweave.script_dir
outdir = dir
yaml_path = "#{outdir}/us2645157-input.yaml"
chief_result = "#{outdir}/us2645157-chief-result.yaml"
trace_result = "#{outdir}/us2645157-trace-result.yaml"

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
  Rayweave.clean([chief_result, trace_result,
                  "#{outdir}/us2645157.svg", "#{outdir}/us2645157.png"],
                 globs: ["#{outdir}/spot-*.txt", "#{outdir}/spot-*.png",
                         "#{outdir}/aberr-*.txt", "#{outdir}/aberr-*.png"])
  puts "  Removed generated files"
  Rayweave.exit(0)
end

def print_trace_table(trace_doc, idx)
  puts "=== Trace: ray paths through surfaces ==="
  puts
  puts "| s | x (mm) | y (mm) | z (mm) |"
  puts "|---|--------|--------|--------|"
  result = (trace_doc.dig("results", idx) || {})
  (result["surfaces"] || []).each do |srf|
    pos = srf["position"] || []
    puts format("| %d | %.4f | %.4f | %.4f |",
                srf["surface_id"], pos[0], pos[1], pos[2])
  end
  puts
end

doc = Document.load_file(yaml_path)

puts "=== Chief ray computation (with ray fan) ==="
chief = doc.chief(ray_fan: true)
File.write(chief_result, chief.to_yaml)

[["0", "00"], ["1", "f16"], ["2", "f24"]].each do |idx, label|
  path = "#{outdir}/spot-#{label}.png"
  chief.graph(:spot, fields: [idx.to_i], output: path)
  puts "Written: #{path}"
end

puts
chief.graph(:transverse, output: "#{outdir}/aberr-transverse.png")
puts "Written: #{outdir}/aberr-transverse.png"
chief.graph(:longitudinal, output: "#{outdir}/aberr-longitudinal.png")
puts "Written: #{outdir}/aberr-longitudinal.png"
puts

puts "=== Trace (post-chief) ==="
traced = chief.trace
[0, 1, 2].each { |idx| print_trace_table(traced, idx) }

puts "=== Paraxial analysis ==="
puts "without chief data:"
puts YAML.dump(doc.paraxial.dig("paraxial_result"))
puts "with chief data:"
puts YAML.dump(chief.paraxial.dig("paraxial_result"))

puts
puts "=== Raytrace diagram (SVG + PNG) ==="
# plot with -o passes the pipeline YAML through to stdout; Result#document
# recovers it for the next stage.
chain = doc.chief(clear_aperture: true, ray_fan: true)
chain = chain.plot(output: "#{outdir}/us2645157.png").document
chain = chain.plot(output: "#{outdir}/us2645157.svg").document
final_trace = chain.chief(marginal_rays: true, ray_fan: true).trace
File.write(trace_result, final_trace.to_yaml)
puts "Written: #{outdir}/us2645157.svg and #{outdir}/us2645157.png"

puts
puts "=== TMM: single-layer AR coating (MgF2 on N-SK16, lambda=550nm) ==="
ar_doc = Document.load_file("#{outdir}/ar-coating-input.yaml")
ar = ar_doc.tmm
puts "rs=#{ar["rs"]}  rp=#{ar["rp"]}"

puts
puts "=== TMM: 9-layer dielectric mirror (SiO2/TiO2 on glass) ==="
mirror_doc = Document.load_file("#{outdir}/dielectric-mirror-input.yaml")
mirror = mirror_doc.tmm
puts "rs=#{mirror["rs"]}  rp=#{mirror["rp"]}"
