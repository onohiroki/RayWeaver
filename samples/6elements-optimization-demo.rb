#!/usr/bin/env rayweave
# Macro draft of 6elements-optimization-demo.rb (design example).
# Distortion and logarithmic merit summaries are computed in Ruby from the
# in-memory Documents and JSONL log.

Rayweave.suppress_document_output!

dir = Rayweave.script_dir
outdir = dir
yaml_path = "#{outdir}/6elements-input.yaml"
opt_result_path = "#{outdir}/6elements-result.yaml"
vignette_result_path = "#{outdir}/6elements-vignette.yaml"
opt_log = "#{outdir}/6elements-log.jsonl"
result_path = "#{outdir}/6elements-optimization-result.txt"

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
  Rayweave.clean([opt_result_path, vignette_result_path, opt_log, result_path,
                  "#{outdir}/6elements-init.png", "#{outdir}/6elements-opt.png"])
  puts "  Removed generated files"
  Rayweave.exit(0)
end

interpretation = [
  "",
  "=== How to interpret this result ===",
  "- EFL (mm) and f/#: DLS keeps them near the design targets (50 mm, f/2.8).",
  "  f/# = EFL / entrance-pupil diameter, so it confirms the aperture held.",
  "- Spot RMS (mm): geometric RMS spot radius per field (0/10/16/23 deg).",
  "  On-axis should drop below 0.1 mm; the off-axis fields improve too.",
  "- Distortion (%): deviation of the chief-ray image height from the paraxial",
  "  value f*tan(theta). Negative = barrel (image smaller than paraxial),",
  "  positive = pincushion. A fast standard lens normally trades a little",
  "  distortion for better spot sizes.",
  "- Pass gate: on-axis RMS < 0.1 mm.",
].join("\n") + "\n"

def rms_value(chief, fi)
  rays = chief.dig("chief_rays") || []
  stats = rays[fi] ? rays[fi]["spot_stats"] : nil
  stats ? stats["rms_r"] : -1
end

def distortion_value(chief, fi, efl)
  rays = chief.dig("chief_rays") || []
  ray = rays[fi]
  return 0.0 unless ray
  a = ray["field_angle"] || 0.0
  return 0.0 if a.abs < 1e-9
  ih_arr = ray["image_height"] || [0.0, 0.0]
  ih = ih_arr[1] || 0.0
  denom = efl * Math.tan(a * Math::PI / 180.0)
  denom == 0 ? 0.0 : 100.0 * (ih - denom) / denom
end

failed = false
begin
  doc = Document.load_file(yaml_path)
  par_before = doc.paraxial
  efl_before = par_before.dig("paraxial_result", "focal_length")
  fno_before = par_before.dig("paraxial_result", "image_space_f_number")
  before_chief = doc.chief

  puts "=== 6-element optimization demo: 50 mm f/2.8 symmetric lens ==="
  puts
  puts "Optical system:"
  puts "  6-element symmetric air-spaced lens (front: crown/flint/meniscus |"
  puts "  stop | meniscus/flint/crown). Total 14 surfaces."
  puts "  Fields: 0 deg / 10 deg / 16 deg / 23 deg (35 mm format half-diagonal)"
  puts "  Wavelengths: F (486nm) / d (588nm) / C (656nm)"
  puts "  48 variables: curvatures, thicknesses, glass nd/vd, surface diameters"
  puts "  Constraints: focal_length band 50±0.5 mm, EPD band 17.86±0.3 mm"
  puts "  Merit: spot RMS (12 terms) + lateral colour + OPD RMS"
  puts "  Target threshold: on-axis RMS < 0.1 mm"
  puts

  puts "--- Initial state ---"
  [0, 1, 2, 3].each do |fi|
    ray = (before_chief.dig("chief_rays") || [])[fi] || {}
    ang = ray["field_angle"] || "?"
    puts format("  field %s°  RMS = %.4f mm", ang, rms_value(before_chief, fi))
  end
  puts format("  EFL = %.2f mm   f/%.2f", efl_before, fno_before)
  puts

  puts "=== DLS optimization (256 rays, 500 iterations) ==="
  opt = doc.optimize(verbose: true, log: opt_log)
  opt.save(opt_result_path)
  puts "  Written: #{opt_result_path}"
  puts

  puts "=== Vignette: settle vignetting + record clear-diameter reports ==="
  vign = opt.vignette(iterations: 3, min_glass_path: 0.5)
  vign.save(vignette_result_path)
  puts "  Written: #{vignette_result_path}"
  puts "  fitted clear-diameter changes (fit-managed surfaces only):"
  (vign.dig("vignetting_result", "diameters") || []).each do |d|
    puts format("    s%-2d  %8.4f -> %8.4f", d["surface_id"], d["before"], d["after"])
  end
  puts "  (no rows = every surface declares a fixed diameter; the fit writes"
  puts "   computed_diameter reports capped at those diameters)"
  puts "  per-field vignetting (1.0 = no vignetting):"
  (vign.dig("vignetting_result", "fields") || []).each do |f|
    puts format("    f%d  %5.1f deg  vig=%5.3f",
                f["field_index"], f["angle_deg"], f["vignetting"])
  end
  puts

  puts "--- Optimized state (after vignette) ---"
  par_after = vign.paraxial
  efl_after = par_after.dig("paraxial_result", "focal_length")
  fno_after = par_after.dig("paraxial_result", "image_space_f_number")
  after_chief = vign.chief
  [0, 1, 2, 3].each do |fi|
    ray = (after_chief.dig("chief_rays") || [])[fi] || {}
    ang = ray["field_angle"] || "?"
    puts format("  field %s°  RMS = %.4f mm", ang, rms_value(after_chief, fi))
  end
  puts format("  EFL = %.2f mm   f/%.2f", efl_after, fno_after)
  puts

  puts "--- Stage summary ---"
  events = Rayweave.jsonl(opt_log)
  statuses = events.select { |e| e["status"] }
  status = statuses.length > 0 ? statuses[-1]["status"] : "unknown"
  merits = events.select { |e| e["merit"] }.map { |e| e["merit"] }
  merit_first = merits.length > 0 ? merits[0] : nil
  merit_last = merits.length > 0 ? merits[-1] : nil
  improvement = (merit_first && merit_last && merit_first > 0) ?
                (1.0 - merit_last / merit_first) * 100.0 : 0.0
  puts "  Status:      #{status}"
  puts "  Iterations:  #{merits.length}"
  puts format("  Merit init:  %.6e", merit_first) if merit_first
  puts format("  Merit final: %.6e", merit_last) if merit_last
  puts format("  Improvement: %.1f%%", improvement)
  puts

  rows = []
  rows << "=== 6-element f/2.8 symmetric lens — optimization result ==="
  rows << ""
  rows << "--- Lens parameters ---"
  rows << format("  %-12s %12s %12s", "Quantity", "before", "after")
  rows << format("  %-12s %12s %12s", "---------", "-------", "------")
  rows << format("  %-12s %12.3f %12.3f", "EFL (mm)", efl_before, efl_after)
  rows << format("  %-12s %12.3f %12.3f", "f/#", fno_before, fno_after)
  rows << ""
  rows << "--- Spot RMS (d=587.6nm, chief evaluation) ---"
  rows << format("  %-6s %6s  %10s  %10s", "Field", "Angle", "before", "after")
  rows << format("  %-6s %6s  %10s  %10s", "-----", "-----", "--------", "-------")
  [0, 1, 2, 3].each do |fi|
    ray = (before_chief.dig("chief_rays") || [])[fi] || {}
    ang = ray["field_angle"] || "?"
    rows << format("  %-6s %5s°  %10.4f  %10.4f", "f#{fi}", ang,
                   rms_value(before_chief, fi), rms_value(after_chief, fi))
  end
  rows << ""
  rows << "--- Distortion (d=587.6nm, chief vs paraxial image height) ---"
  rows << format("  %-6s %6s  %10s  %10s", "Field", "Angle", "before", "after")
  rows << format("  %-6s %6s  %10s  %10s", "-----", "-----", "--------", "-------")
  [0, 1, 2, 3].each do |fi|
    ray = (before_chief.dig("chief_rays") || [])[fi] || {}
    ang = ray["field_angle"] || "?"
    rows << format("  %-6s %5s°  %9.2f%%  %9.2f%%", "f#{fi}", ang,
                   distortion_value(before_chief, fi, efl_before),
                   distortion_value(after_chief, fi, efl_after))
  end
  rows << ""
  rows << "--- Vignetting (beam-footprint reports after optimization) ---"
  (vign.dig("vignetting_result", "diameters") || []).each do |d|
    rows << format("  s%-2d  %8.4f -> %8.4f", d["surface_id"], d["before"], d["after"])
  end
  rows << ""
  rows << ""
  File.write(result_path, rows.join("\n"))

  puts "--- Lens parameters ---"
  puts format("  %-12s %12s %12s", "Quantity", "before", "after")
  puts format("  %-12s %12.3f %12.3f", "EFL (mm)", efl_before, efl_after)
  puts format("  %-12s %12.3f %12.3f", "f/#", fno_before, fno_after)
  puts
  puts "  (full spot RMS and distortion tables in #{result_path})"

  if File.exist?(opt_log)
    puts "--- Merit breakdown (final state) ---"
    bd = events.select { |e| e["event"] == "breakdown" }
    if bd.length > 0
      (bd[-1]["terms"] || {}).each { |k, v| puts format("  %s: %.6e", k, v) }
    end
    puts
  end

  puts "=== Diagrams ==="
  doc.chief(clear_aperture: true).chief(marginal_rays: true).trace
     .plot(output: "#{outdir}/6elements-init.png", check: false)
  puts "Written: #{outdir}/6elements-init.png"
  vign.trace.chief(marginal_rays: true).trace
      .plot(output: "#{outdir}/6elements-opt.png", check: false)
  puts "Written: #{outdir}/6elements-opt.png"
  puts

  threshold = 0.1
  puts format("  (threshold = %.1f mm — on-axis RMS must be below this)", threshold)
  rms_onaxis = rms_value(after_chief, 0)
  if rms_onaxis != -1 && rms_onaxis < threshold
    msg = format("  >>> Optimization passed: on-axis RMS = %.4f mm < %s mm\n",
                 rms_onaxis, threshold)
  else
    msg = format("  >>> Optimization failed: on-axis RMS = %.4f mm >= %s mm\n",
                 rms_onaxis, threshold)
    failed = true
  end
  File.open(result_path, "a") { |f| f.write(msg) }
  print msg
  puts
  puts "=== Iteration log saved: #{opt_log} ==="
  puts "=== Results saved: #{result_path} ==="
ensure
  if File.exist?(result_path)
    File.open(result_path, "a") { |f| f.write(interpretation) }
  end
end
Rayweave.exit(1) if failed
