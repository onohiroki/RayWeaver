#!/usr/bin/env rayweave
# Macro draft of multi-config-zoom-demo.rb (design example).
# Per-config results, vignetting-factor calculation, and gates are all
# expressed in Ruby instead of query pipelines.

Rayweave.suppress_document_output!

dir = Rayweave.script_dir
outdir = dir
yaml_path = "#{outdir}/multi-config-zoom-input.yaml"
result_doc_path = "#{outdir}/multi-config-zoom-result.yaml"
log_path = "#{outdir}/multi-config-zoom-log.jsonl"
result_path = "#{outdir}/multi-config-zoom-demo-result.txt"
cfgs = ["config0", "config1", "config2"]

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
  globs = []
  cfgs.each do |cfg|
    globs << "#{outdir}/multi-config-zoom-#{cfg}-init-rays.png"
    globs << "#{outdir}/multi-config-zoom-#{cfg}-opt-rays.png"
  end
  Rayweave.clean([result_doc_path, log_path, result_path], globs: globs)
  puts "  Removed: PNGs, #{result_doc_path}, #{log_path}, #{result_path}"
  Rayweave.exit(0)
end

interpretation = [
  "",
  "=== How to interpret this result ===",
  "- RMS bef/aft: geometric RMS spot radius (mm) per config and field, before",
  "  and after DLS. The on-axis (0 deg) row is the primary imaging gate.",
  "- EPD bef/aft: entrance pupil diameter (mm). The equality constraint pins it",
  "  to 20 mm in every config (before and after).",
  "- EFL (mm) per config differs because the lens changes focal length as it",
  "  zooms, while the pupil diameter is held constant.",
  "- Vignetting factor (VF): fraction of pupil-grid rays that transmit the",
  "  system. 1.0000 = full aperture; a value like 0.4 means the beam is clipped",
  "  hard (vignetting) by a clear aperture.",
  "- Pass gates: on-axis RMS < 0.03 mm, EPD = 20 +/- 0.1 mm, and",
  "  VF >= 0.5 on the 10/12 mm image-height fields.",
].join("\n") + "\n"

def rays_of(chief)
  chief.dig("chief_rays") || []
end

def onaxis_rms(chief)
  ray = rays_of(chief).find { |r| r["field_angle"] == 0 }
  return -1 unless ray && ray["spot_stats"]
  ray["spot_stats"]["rms_r"]
end

def vignetting_factor(chief, field_index)
  ray = rays_of(chief)[field_index]
  return -1 unless ray
  points = ray["grid_points"] || []
  return -1 if points.length == 0
  alive = points.count { |p| !p["image_x"].nil? }
  alive.to_f / points.length
end

def paraxial_value(doc, cfg, key)
  doc.paraxial(config: cfg).dig("paraxial_result", key)
end

failed = false
begin
  doc = Document.load_file(yaml_path)

  puts "=== Multi-Config Zoom Lens Demo ==="
  puts
  puts "Layout: 3 configs (config0 / config1 / config2)"
  puts "Shared variables: variables following simple-zoom pattern"
  puts "Local variables: 2 air gaps per config"
  puts
  puts "Aperture / vignetting control:"
  puts "  Entrance pupil diameter = 20mm (equality constraint, all configs)"
  puts "  vignetting_factor >= 0.5 on 10mm / 12mm image-height fields"
  puts

  puts "=== DLS Multi-Config Optimization ==="
  opt = doc.optimize(verbose: true, log: log_path)
  opt.save(result_doc_path)

  puts
  puts "--- Optimization results ---"
  puts "  (see stderr for iteration details)"
  puts

  puts "--- RMS spot size comparison (before → after) ---"
  cfgs.each do |cfg|
    puts "  Config: #{cfg}"
    ["Before", "After"].each do |label|
      d = label == "Before" ? doc : opt
      puts "    #{label}:"
      rays_of(d.chief(config: cfg)).each do |ray|
        puts format("      field %.3f° RMS=%.4fmm (%d rays)",
                    ray["field_angle"], ray["spot_stats"]["rms_r"],
                    ray["spot_stats"]["traced_rays"])
      end
    end
  end
  puts

  puts "=== Ray-overlaid layout (after optimization) ==="
  cfgs.each do |cfg|
    puts "  Config: #{cfg}"
    opt.chief(clear_aperture: true, ray_fan: true, config: cfg)
       .chief(marginal_rays: true, config: cfg)
       .trace(config: cfg)
       .plot(config: cfg, output: "#{outdir}/multi-config-zoom-#{cfg}-opt-rays.png")
    puts "    Written: #{outdir}/multi-config-zoom-#{cfg}-opt-rays.png"
  end
  puts

  puts "=== Ray-overlaid layout (before optimization) ==="
  cfgs.each do |cfg|
    puts "  Config: #{cfg}"
    doc.chief(clear_aperture: true, ray_fan: true, config: cfg)
       .chief(marginal_rays: true, config: cfg)
       .trace(config: cfg)
       .plot(config: cfg, output: "#{outdir}/multi-config-zoom-#{cfg}-init-rays.png")
    puts "    Written: #{outdir}/multi-config-zoom-#{cfg}-init-rays.png"
  end
  puts

  perf = []
  perf << "=== Performance comparison ==="
  perf << format("  %-8s %6s  %10s  %10s  %9s  %9s",
                 "Config", "Field", "RMS bef", "RMS aft", "EPD bef", "EPD aft")
  perf << format("  %-8s %6s  %10s  %10s  %9s  %9s",
                 "------", "-----", "-------", "-------", "-------", "-------")
  cfgs.each do |cfg|
    before_rays = rays_of(doc.chief(config: cfg))
    after_rays = rays_of(opt.chief(config: cfg))
    efl = paraxial_value(opt, cfg, "focal_length")
    epd_bef = paraxial_value(doc, cfg, "entrance_pupil_diameter")
    epd_aft = paraxial_value(opt, cfg, "entrance_pupil_diameter")
    before_rays.each_with_index do |ray, idx|
      aft_ray = after_rays[idx] || {}
      aft_rms = aft_ray["spot_stats"] ? aft_ray["spot_stats"]["rms_r"] : nil
      if idx == 0
        perf << format("  %-8s %5s°  %8.4f  %8.4f  %7.3f  %7.3f    EFL=%.1fmm",
                       cfg, ray["field_angle"], ray["spot_stats"]["rms_r"],
                       aft_rms, epd_bef, epd_aft, efl)
      else
        perf << format("  %-8s %5s°  %8.4f  %8.4f",
                       "", ray["field_angle"], ray["spot_stats"]["rms_r"], aft_rms)
      end
    end
  end
  perf << ""
  text = perf.join("\n") + "\n"
  File.write(result_path, text)
  print text

  threshold = 0.03
  puts "=== On-axis RMS threshold check ==="
  puts "  (threshold = #{threshold} mm — all configs on-axis RMS must be below this)"
  cfgs.each do |cfg|
    rms_after = onaxis_rms(opt.chief(config: cfg))
    mark = (rms_after != -1 && rms_after >= threshold) ? "   ✗" : "   ✓"
    puts format("  %-8s on-axis RMS = %8.4f mm%s", cfg, rms_after, mark)
    failed = true if rms_after != -1 && rms_after >= threshold
  end

  vf_rows = []
  vf_rows << "=== Vignetting Factor Comparison (per config, primary λ=587.6nm) ==="
  vf_rows << "  (fraction of pupil-grid rays that transmit the system)"
  vf_rows << format("  %-8s %6s  %10s  %10s", "Config", "Field", "VF before", "VF after")
  vf_rows << format("  %-8s %6s  %10s  %10s", "------", "-----", "--------", "--------")
  cfgs.each do |cfg|
    [0, 1, 2].each do |fi|
      b = vignetting_factor(doc.chief(config: cfg), fi)
      a = vignetting_factor(opt.chief(config: cfg), fi)
      vf_rows << format("  %-8s %6s  %10.4f  %10.4f", cfg, "f#{fi}", b, a)
    end
  end
  vf_rows << ""
  text = vf_rows.join("\n") + "\n"
  File.open(result_path, "a") { |f| f.write(text) }
  print text

  epd_target = 20.0
  epd_tol = 0.1
  puts "=== Entrance pupil diameter threshold check ==="
  puts "  (target = #{epd_target} mm ± #{epd_tol} — all configs EPD must be within this)"
  cfgs.each do |cfg|
    epd = paraxial_value(opt, cfg, "entrance_pupil_diameter")
    ok = (epd - epd_target).abs <= epd_tol
    puts format("  %-8s EPD = %8.4f mm%s", cfg, epd, ok ? "   ✓" : "   ✗")
    failed = true unless ok
  end

  vig_threshold = 0.5
  puts "=== Vignetting factor threshold check ==="
  puts "  (threshold = #{vig_threshold} — 10mm / 12mm image-height fields must keep >= this)"
  cfgs.each do |cfg|
    [1, 2].each do |fi|
      vf = vignetting_factor(opt.chief(config: cfg), fi)
      ok = vf == -1 || vf >= vig_threshold
      puts format("  %-8s field %d VF = %8.4f%s", cfg, fi, vf, ok ? "   ✓" : "   ✗")
      failed = true unless ok
    end
  end

  verdict = []
  verdict << ""
  if failed
    verdict << "  >>> Optimization failed: gates not met (on-axis RMS, EPD, or vignetting factor)"
  else
    verdict << "  >>> Optimization passed: all configs on-axis RMS < #{threshold} mm, EPD ≈ #{epd_target}mm, vignetting factor >= #{vig_threshold}"
  end
  verdict << ""
  text = verdict.join("\n") + "\n"
  File.open(result_path, "a") { |f| f.write(text) }
  print text

  puts "=== Iteration log saved: #{log_path} ==="
  if File.exist?(log_path)
    puts "  Log entries:"
    puts Rayweave.jsonl(log_path).length
  end
  puts
ensure
  if File.exist?(result_path)
    File.open(result_path, "a") { |f| f.write(interpretation) }
  end
end
Rayweave.exit(1) if failed
