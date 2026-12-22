#!/usr/bin/env rayweave
# Macro draft of vignette-demo.rb (design example).
# Demonstrates reusing the vignetted Document for both the report and the final
# chain instead of running vignette twice.

Rayweave.suppress_document_output!

dir = Rayweave.script_dir
outdir = dir
yaml_path = "#{outdir}/vignette-demo-input.yaml"
prefix = "vignette-demo-"
result_path = "#{outdir}/#{prefix}result.yaml"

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
  Rayweave.clean(["#{outdir}/#{prefix}chief.yaml", result_path,
                  "#{outdir}/#{prefix}init.png", "#{outdir}/#{prefix}final.png"])
  puts "  Removed: vignette demo outputs"
  Rayweave.exit(0)
end

puts "=== Vignette demo: optimized double-Gauss, physical stop, iterative vignetting ==="
puts "  Lens: f/2.8 50 mm double-Gauss (DLS-optimized base), effective diameters"
puts "  deliberately inflated to 36 mm — the beam only fills the center of each element."
puts

doc = Document.load_file(yaml_path)

puts "--- 1. Physical-stop chief (chief.pupil.stop_surface: 7 -> paraxial pupils) ---"
chief = doc.chief
File.write("#{outdir}/#{prefix}chief.yaml", chief.to_yaml)
puts "  Written: #{outdir}/#{prefix}chief.yaml"
puts "  (entrance/exit pupils are reported in vignetting_result below)"

puts "--- 2. Initial diagram (uniform-thickness bundles through the oversized lens) ---"
doc.trace.plot(output: "#{outdir}/#{prefix}init.png")
puts "  Written: #{outdir}/#{prefix}init.png"
puts "  (every field's bundle is drawn at the same 12.5 mm width — the widest"
puts "   uniform bundle that focuses cleanly for all fields; rays are in focus)"

puts "--- 3. Vignette: 3 passes settling diameters + vignetting ---"
vign = doc.vignette(iterations: 3, min_glass_path: 0.5)
vign.save(result_path)
vr = vign["vignetting_result"] || {}
puts "  iterations     = #{vr["iterations"]}"
puts "  min_glass_path = #{vr["min_glass_path"]}"
puts "  Per-field vignetting / entrance pupil / pupil-plane envelope / marginals:"
(vr["fields"] || []).each do |f|
  puts format("    f%d  %5.1f deg  vig=%5.3f  epZ=%7.3f  bound=[%7.3f, %7.3f]  marginal=[%7.3f, %7.3f]",
              f["field_index"], f["angle_deg"], f["vignetting"],
              f["entrance_pupil_z"], f["bound_lower"], f["bound_upper"],
              f["marginal_y_lower"], f["marginal_y_upper"])
end
puts "  fitted clear-diameter changes (oversized -> beam envelope):"
(vr["diameters"] || []).each do |d|
  puts format("    s%-2d  %8.3f -> %8.3f", d["surface_id"], d["before"], d["after"])
end
puts "  Written: #{result_path}"

puts "--- 4. Final diagram (chief + marginal rays re-extracted from the pupil grid) ---"
vign.chief(marginal_rays: true)
    .trace
    .plot(output: "#{outdir}/#{prefix}final.png")
puts "  Written: #{outdir}/#{prefix}final.png"
puts "  (effective diameters now fit the beam; edge thickness >= 0.5 mm enforced;"
puts "   the vignetted off-axis bundles draw narrower but stay coherent)"

puts "--- 5. Spot RMS before/after (vignette does not touch curvatures) ---"
before_chief = doc.chief
after_chief = vign.chief
[0, 1, 2, 3].each do |fi|
  b = (before_chief.dig("chief_rays", fi) || {})
  a = (after_chief.dig("chief_rays", fi) || {})
  ang = b["field_angle"] || "?"
  before = b["spot_stats"] ? b["spot_stats"]["rms_r"] : "?"
  after = a["spot_stats"] ? a["spot_stats"]["rms_r"] : "?"
  puts format("    f%d  %5.1f deg  RMS=%.4f -> %.4f mm", fi, ang, before, after)
end

notes = [
  "",
  "=== How to interpret this result ===",
  "- The base lens is the DLS-optimized double-Gauss (on-axis spot RMS ~0.06 mm),",
  "  so the rays come to a tight focus in both diagrams; vignette only re-fits",
  "  the clear diameters (curvatures untouched, spot RMS unchanged).",
  "- The initial diagram draws every field's bundle at the same 12.5 mm thickness",
  "  (hand-written rays in vignette-demo-input.yaml, chief ray height +- 6.25 mm at",
  "  z=-100). The physically vignetted off-axis bundles are narrower, and drawing",
  "  them at the on-axis's full aperture makes the outer rays refract wildly off",
  "  the rear elements; 12.5 mm is the widest uniform bundle that focuses cleanly",
  "  for all four fields.",
  "- vignetting_result.fields[].vignetting is the surviving fraction of each",
  "  field's pupil grid (1.0 = no vignetting). The on-axis field is the reference",
  "  envelope; wide fields are vignetted by the fixed aperture (s7) and by the",
  "  glass-path (edge-thickness) check.",
  "- The final diagram re-extracts the marginal rays with 'chief --marginal-rays'",
  "  from the vignetted system: the vignette output's own marginal rays pick the",
  "  surviving grid rays with the extreme image Y, which after heavy vignetting",
  "  can come from scattered pupil regions and land far from the field's image",
  "  point (crossing, messy lines). Re-extraction gives the coherent pupil",
  "  top/bottom rays, so the vignetted off-axis bundles stay clean.",
  "- diameters[] list the fit surfaces before and after: every",
  "  one starts at the deliberate 36.0 mm (oversized / wasteful glass) and is",
  "  shrunk to 2x its surviving-beam extent + clearance (~16 .. 25 mm). Fixed",
  "  (a declared diameter) surfaces are never re-sized.",
  "- min_glass_path: 0.5 is applied to every glass element's entry surface; rays",
  "  that would bring the edge thickness below it are vignetted, so the \"after\"",
  "  lens is manufacturable (proper koba / edge thickness).",
  "- entrance_pupil_z is the paraxial entrance pupil of the physical stop",
  "  (surface 7). exit_pupil_z is available in the YAML (omitted when the",
  "  outgoing-ray crossing is unreliable).",
  "- bound_lower/bound_upper is field 0's marginal-ray envelope at the field's",
  "  entrance pupil plane; marginal_y_lower/upper are this field's marginal rays",
  "  there (within the bounds means the beam is not additionally vignetted).",
  "- Pipe the result into trace/plot to reproduce the final diagram.",
].join("\n") + "\n"
File.open(result_path, "a") { |f| f.write(notes) }

puts
puts "=== Vignette demo complete ==="
