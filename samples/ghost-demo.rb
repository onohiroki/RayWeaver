#!/usr/bin/env rayweave
# Macro draft of ghost-demo.rb (design example).
# Shows Ruby aggregation of per-surface Fresnel intensities replacing
# query --product/--each, and a trace diagram without temporary files.

Rayweave.suppress_document_output!

dir = Rayweave.script_dir
outdir = dir
yaml_path = "#{outdir}/ghost-demo-dbg-input.yaml"
trace_result = "#{outdir}/ghost-demo-dbg-trace-result.yaml"
result_path = "#{outdir}/ghost-demo-dbg-result.txt"
svg_path = "#{outdir}/ghost-demo-dbg.svg"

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
  Rayweave.clean([trace_result, result_path, svg_path])
  puts "  Removed generated files"
  Rayweave.exit(0)
end

def product(values)
  values.inject(1.0) { |acc, v| acc * v }
end

puts "=== Double-Gauss ghost ray tracing demo ==="
puts
puts "Optical system: 6-element symmetric double-Gauss (50 mm f/2.8), optimised."
puts "Ghost path: [0,1,2,3,4,3,2,3,4,...,14]"
puts "  - forward to surface 4, reflect there (pattern 3,4,3)"
puts "  - reversed refraction through surface 3 (backward pass)"
puts "  - reflect at surface 2 (pattern 3,2,3)"
puts "  - forward again to the image (surface 14)"
puts

doc = Document.load_file(yaml_path)
puts "=== Re-adjusting lens effective diameters (chief --clear-aperture --preserve-rays) ==="
traced = doc.chief(clear_aperture: true, clear_aperture_rays: 1024,
                   preserve_rays: true).trace
File.write(trace_result, traced.to_yaml)
puts "  Written: #{trace_result}"
puts

puts "--- Effective diameters after adjustment ---"
before_surfaces = (doc.dig("configs", 0, "surfaces") || [])
after_surfaces = (traced.dig("configs", 0, "surfaces") || [])
before_by_id = {}
before_surfaces.each { |s| before_by_id[s["id"]] = s["diameter"] || 0 }
after_surfaces.each do |s|
  sid = s["id"]
  before_d = before_by_id[sid]
  next if before_d.nil?
  after_d = s["diameter"] || 0
  if (after_d - before_d).abs > 1e-6
    puts format("  s%-2d  %6.2f -> %6.2f mm", sid, before_d, after_d)
  end
end
puts

results = traced.dig("results") || []
report = []
[0, 1].each do |ridx|
  res = results[ridx] || {}
  rid = res["id"]
  raw_path = traced.dig("rays", "rays", ridx, "path") || []
  path = raw_path.join(", ")
  report << "ray: #{rid}"
  report << "  path: #{path}"
  report << format("  %-3s %-9s %12s %12s %12s %10s %10s",
                   "surf", "interact", "y (mm)", "z (mm)", "thick", "Is", "Ip")
  surfaces = res["surfaces"] || []
  surfaces.each do |srf|
    pos = srf["position"] || []
    inter = srf["interaction"]
    marker = inter == "REFLECT" ? "  <-- ghost reflection" : ""
    report << format("  %-3s %-9s %12.4f %12.4f %12.4f %10.4f %10.4f%s",
                     srf["surface_id"], inter, pos[1], pos[2],
                     srf["thickness"], srf["intensity_s"],
                     srf["intensity_p"], marker)
  end
  is_refl = product(surfaces.select { |s| s["interaction"] == "REFLECT" }
                            .map { |s| s["intensity_s"] })
  ip_refl = product(surfaces.select { |s| s["interaction"] == "REFLECT" }
                            .map { |s| s["intensity_p"] })
  cum_s = product(surfaces.map { |s| s["intensity_s"] })
  cum_p = product(surfaces.map { |s| s["intensity_p"] })
  if rid.to_s.start_with?("ghost")
    report << "  ghost relative intensity (product of Fresnel reflectances):"
    report << format("    Is = %.3e   Ip = %.3e", is_refl, ip_refl)
  end
  report << format("  cumulative intensity (all surfaces): Is = %.4e  Ip = %.4e",
                   cum_s, cum_p)
  report << ""
end
report << ""
report << "=== How to interpret this result ==="
report << "- Two rays through the re-sized double-Gauss:"
report << "  - ghost_reflect_s4_s2: forward to surface 4, reflect there, reversed"
report << "    refraction through surface 3, reflect at surface 2, then forward to"
report << "    the image (surface 14)."
report << "  - normal_reference: the same field's normal refraction-only ray."
report << "- The two REFLECT rows are the ghost reflections; every other surface is"
report << "  a Fresnel transmission (Is/Ip ~ 0.94)."
report << "- Ghost relative intensity (Is/Ip) is the product of the two Fresnel"
report << "  reflectances (~0.004): the ghost is a few hundredths of one percent of"
report << "  the normal image brightness."
report << "- Cumulative intensity: transmitted light left after all surfaces"
report << "  (~0.48 for the normal ray vs ~0.0015 for the ghost)."
File.write(result_path, report.join("\n") + "\n")
puts "Written: #{result_path}"
puts

puts "--- Console summary ---"
[0, 1].each do |ridx|
  res = results[ridx] || {}
  rid = res["id"]
  if rid.to_s.start_with?("ghost")
    err = res["error"]
    if err && err != ""
      puts "  ghost ray: error: #{err}"
    else
      puts "  ghost ray: traced OK"
    end
    surfaces = res["surfaces"] || []
    surfaces.select { |s| s["interaction"] == "REFLECT" }.each do |srf|
      puts format("    reflect at surface %-2d  Is = %.4f  Ip = %.4f",
                  srf["surface_id"], srf["intensity_s"], srf["intensity_p"])
    end
    last = surfaces.length > 0 ? surfaces[-1] : {}
    pos = last["position"] || []
    puts format("    final hit: surface %d at (y, z) = (%.2f, %.2f) mm",
                last["surface_id"], pos[1], pos[2])
  end
end
puts

puts "=== Diagram ==="
traced.plot(output: svg_path, check: false)
puts "Written: #{svg_path}"
puts
puts "=== Done. See #{result_path} for the full trace table ==="
