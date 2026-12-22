#!/usr/bin/env rayweave
# Macro draft of simple-zoom-demo.rb (design example).
# Illustrates per-config command options, multi-config layouts, and collecting
# gate results in Ruby instead of query --gate exit statuses.

Rayweave.suppress_document_output!

dir = Rayweave.script_dir
outdir = dir
yaml_path = "#{outdir}/simple-zoom-input.yaml"
result_doc_path = "#{outdir}/simple-zoom-optimized.yaml"
log_path = "#{outdir}/simple-zoom-log.jsonl"
result_path = "#{outdir}/simple-zoom-demo-result.txt"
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
    globs << "#{outdir}/simple-zoom-#{cfg}-init-rays.png"
    globs << "#{outdir}/simple-zoom-#{cfg}-opt-rays.png"
  end
  globs << "#{outdir}/simple-zoom-init-layout.png"
  globs << "#{outdir}/simple-zoom-opt-layout.png"
  Rayweave.clean([result_doc_path, log_path, result_path], globs: globs)
  puts "  Removed: PNGs, #{result_doc_path}, #{log_path}, #{result_path}"
  Rayweave.exit(0)
end

interpretation = [
  "",
  "=== How to interpret this result ===",
  "- Simple 3-config zoom lens; config0/1/2 are the wide / mid / tele positions.",
  "- RMS before/after = on-axis (0 deg) geometric RMS spot radius (mm) per",
  "  config, evaluated before and after the shared-variable DLS run.",
  "- Pass gate: every config on-axis RMS < 0.5 mm.",
  "- The lens1-lens2 gap check confirms the config0 air gap stays >= 5 mm",
  "  (a geometric anti-collision guard).",
  "- The point of multi-config optimisation is that all three configs must be",
  "  good simultaneously, not just one.",
].join("\n") + "\n"

def config_by_id(doc, cid)
  configs = doc.dig("configs") || []
  configs.find { |c| c["id"] == cid } || {}
end

def surface_in_config(doc, cid, sid)
  cfg = config_by_id(doc, cid)
  surfaces = cfg["surfaces"] || []
  surfaces.find { |s| s["id"] == sid }
end

def onaxis_rms(doc, cfg)
  chief = doc.chief(config: cfg)
  rays = chief.dig("chief_rays") || []
  ray = rays.find { |r| r["field_angle"] == 0 }
  return -1 unless ray && ray["spot_stats"]
  ray["spot_stats"]["rms_r"]
end

def efl_for(doc, cfg)
  doc.paraxial(config: cfg).dig("paraxial_result", "focal_length")
end

failed = false
begin
  doc = Document.load_file(yaml_path)

  puts "=== Simple Zoom Lens Optimization Demo ==="
  puts
  puts "Configs: config0 (S2=20, S4=80), config1 (S2=50, S4=50), config2 (S2=80, S4=20)"
  puts
  puts "Constraint: config0 air gap between lens 1 and lens 2 >= 5mm"
  puts

  puts "=== DLS Multi-Config Optimization ==="
  puts "  Merit: on-axis + off-axis spot RMS (center weight 1.0, mid 0.3, edge 0.1)"
  opt = doc.optimize(verbose: true, log: log_path)
  opt.save(result_doc_path)
  puts
  puts "--- Optimization results ---"
  puts "  (see stderr for iteration details)"
  puts

  puts "=== Initial ray-overlaid layout ==="
  cfgs.each do |cfg|
    puts "  Config: #{cfg}"
    doc.chief(clear_aperture: true, ray_fan: true, config: cfg)
       .chief(marginal_rays: true, config: cfg)
       .trace(config: cfg)
       .plot(config: cfg, output: "#{outdir}/simple-zoom-#{cfg}-init-rays.png")
    puts "    PNG: #{outdir}/simple-zoom-#{cfg}-init-rays.png"
  end
  puts

  puts "=== Optimized ray-overlaid layout ==="
  cfgs.each do |cfg|
    puts "  Config: #{cfg}"
    opt.chief(clear_aperture: true, ray_fan: true, config: cfg)
       .chief(marginal_rays: true, config: cfg)
       .trace(config: cfg)
       .plot(config: cfg, output: "#{outdir}/simple-zoom-#{cfg}-opt-rays.png")
    puts "    PNG: #{outdir}/simple-zoom-#{cfg}-opt-rays.png"
  end
  puts

  puts "=== Multi-config layout (all configs, shared scale, own rays) ==="
  doc.chief(all_configs: true, clear_aperture: true, marginal_rays: true,
            ray_fan: true).trace
     .plot(multi_config: true, output: "#{outdir}/simple-zoom-init-layout.png")
  puts "  PNG (before): #{outdir}/simple-zoom-init-layout.png"
  opt.chief(all_configs: true, clear_aperture: true, marginal_rays: true,
            ray_fan: true).trace
     .plot(multi_config: true, output: "#{outdir}/simple-zoom-opt-layout.png")
  puts "  PNG (after):  #{outdir}/simple-zoom-opt-layout.png"
  puts

  puts "=== Iteration log saved: #{log_path} ==="
  if File.exist?(log_path)
    puts "  Log entries:"
    puts Rayweave.jsonl(log_path).length
  end
  puts

  puts "=== Focal Length (EFL) ==="
  cfgs.each do |cfg|
    puts format("  %-8s before=%8.2f mm  after=%8.2f mm",
                cfg, efl_for(doc, cfg), efl_for(opt, cfg))
  end
  puts

  puts "=== Spot RMS Comparison (on-axis, field 0°) ==="
  puts format("  %-8s %12s %12s", "Config", "RMS before", "RMS after")
  threshold = 0.5
  puts "  (threshold = #{threshold} mm — all configs on-axis RMS must be below this)"
  cfgs.each do |cfg|
    before = onaxis_rms(doc, cfg)
    after = onaxis_rms(opt, cfg)
    mark = before != -1 && after != -1 && after < before ? "   ✓" : "   ✗"
    puts format("  %-8s %12.4f %12.4f%s", cfg, before, after, mark)
    failed = true if after != -1 && after >= threshold
  end

  rows = []
  rows << "=== Spot RMS Comparison (on-axis, field 0°) ==="
  rows << format("  %-8s %12s %12s", "Config", "RMS before", "RMS after")
  rows << "  (threshold = #{threshold} mm)"
  cfgs.each do |cfg|
    rows << format("  %-8s %12.4f %12.4f", cfg, onaxis_rms(doc, cfg), onaxis_rms(opt, cfg))
  end
  rows << ""
  text = rows.join("\n") + "\n"
  File.write(result_path, text)
  puts "  (RMS comparison saved to #{result_path})"
  if failed
    msg = "  >>> Optimization failed: not all configs on-axis RMS < #{threshold} mm\n"
  else
    msg = "  >>> Optimization passed: all configs on-axis RMS < #{threshold} mm\n"
  end
  File.open(result_path, "a") { |f| f.write(msg) }
  print msg

  gap_target = 5.0
  puts
  puts "=== Lens1-Lens2 gap threshold check (config0) ==="
  puts "  (threshold = #{gap_target} mm — air gap between lens 1 and lens 2 must be >= this)"
  s_before = surface_in_config(doc, "config0", 2) || {}
  s_after = surface_in_config(opt, "config0", 2) || {}
  gap_before = s_before["thickness"]
  gap_after = s_after["thickness"]
  puts format("  %-8s gap before = %8.4f mm", "config0", gap_before)
  puts format("  %-8s gap after  = %8.4f mm", "config0", gap_after)
  gap_rows = []
  gap_rows << "=== Lens1-Lens2 gap check (config0) ==="
  gap_rows << "  (threshold = #{gap_target} mm)"
  gap_rows << format("  %-8s gap before = %8.4f mm", "config0", gap_before)
  gap_rows << format("  %-8s gap after  = %8.4f mm", "config0", gap_after)
  gap_rows << ""
  File.open(result_path, "a") { |f| f.write(gap_rows.join("\n") + "\n") }
  if gap_after && gap_after < gap_target
    puts "   ✗"
    File.open(result_path, "a") do |f|
      f.write(format("  >>> Optimization failed: config0 lens1-lens2 gap %.4f mm < %s mm\n",
                     gap_after, gap_target))
    end
    failed = true
  else
    puts "   ✓"
    File.open(result_path, "a") do |f|
      f.write(format("  >>> Optimization passed: config0 lens1-lens2 gap %.4f mm >= %s mm\n",
                     gap_after, gap_target))
    end
  end
ensure
  if File.exist?(result_path)
    File.open(result_path, "a") { |f| f.write(interpretation) }
  end
end
Rayweave.exit(1) if failed
