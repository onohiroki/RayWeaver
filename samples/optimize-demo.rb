#!/usr/bin/env rayweave
# Macro draft of optimize-demo.rb (design example).
# Replaces query --expr/grep/bc breakdown extraction with JSONL + Ruby math.

Rayweave.suppress_document_output!

dir = Rayweave.script_dir
outdir = dir
offax_yaml = "#{outdir}/us2645157-degraded-input.yaml"
spotrms_yaml = "#{outdir}/us2645157-degraded-spotrms-input.yaml"
opt_spotrms_path = "#{outdir}/optimize-demo-spotrms.yaml"
opt_offax_path = "#{outdir}/optimize-demo-offaxis.yaml"
log_spotrms = "#{outdir}/optimize-demo-spotrms.log"
log_offax = "#{outdir}/optimize-demo-offaxis.log"
vign_path = "#{outdir}/optimize-demo-vignette.yaml"
result_path = "#{outdir}/optimize-demo-result.txt"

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
  Rayweave.clean([opt_spotrms_path, opt_offax_path, vign_path, log_spotrms,
                  log_offax, result_path,
                  "#{outdir}/optimize-demo-init.png",
                  "#{outdir}/optimize-demo-offaxis.png",
                  "#{outdir}/optimize-demo-vignette.png"],
                 globs: ["#{outdir}/optimize-demo-old.*",
                         "#{outdir}/optimize-demo-new.*"])
  puts "  Removed: PNGs, spotrms/offaxis/vignette YAML+logs, #{result_path}"
  Rayweave.exit(0)
end

interpretation = [
  "",
  "=== How to interpret this result ===",
  "- \"RMS before / spot_rms / off-axis / vignette\" is the geometric RMS spot",
  "  radius (mm) of the chief-ray pupil grid: before optimisation, after the",
  "  spot_rms-only merit, after the off-axis merit, and after the off-axis",
  "  optimum is passed through `vignette --iterations 3 --min-glass-path 0.5`.",
  "- The vignette step re-sets fitted clear diameters to the beam envelope and",
  "  settles the per-field vignetting (glass-path edge-thickness >= 0.5 mm).",
  "- Pass gate: on-axis (f0) RMS < 0.3 mm after optimisation, checked on the",
  "  vignetted lens.",
  "- If \"Optimization failed\" appears, DLS did not converge; try more",
  "  iterations or relax the merit weights in the YAML.",
].join("\n") + "\n"

def rms_for(doc, fi)
  rays = doc.dig("chief_rays") || []
  stats = rays[fi] ? rays[fi]["spot_stats"] : nil
  stats ? stats["rms_r"] : -1
end

def rms_chief(doc, fi)
  rms_for(doc.chief, fi)
end

def breakdown_value(events, kind, angle, wl)
  pat = format("%s(f%.1f,%.6f)", kind, angle, wl)
  contrib = nil
  events.each do |e|
    next unless e["event"] == "breakdown"
    terms = e["terms"] || {}
    terms.each do |key, value|
      contrib = value if key.include?(pat)
    end
    break if contrib
  end
  return "n/a" unless contrib
  wprod = case "#{angle}:#{kind}"
          when "16:spot_rms_worst" then 1.0
          when "16:spot_rms_t", "16:spot_rms_s" then 0.5
          when "24:spot_rms_worst" then 0.25
          when "24:spot_rms_weighted", "24:spot_ee_radius" then 0.15
          else 1.0
          end
  format("%.8f", Math.sqrt(contrib / wprod))
end

failed = false
begin
  doc = Document.load_file(offax_yaml)
  spotrms_doc = Document.load_file(spotrms_yaml)

  puts "=== Optimize demo: degraded US2645157 triplet, spot_rms-only vs off-axis merit ==="
  puts
  puts "--- Initial state (degraded curvatures) ---"
  puts "=== DLS optimisation (spot_rms-only merit) ==="
  opt_spotrms = spotrms_doc.optimize(verbose: true, log: log_spotrms)
  opt_spotrms.save(opt_spotrms_path)
  puts
  puts "=== DLS optimisation (off-axis spot merit kinds) ==="
  opt_offax = doc.optimize(verbose: true, log: log_offax)
  opt_offax.save(opt_offax_path)
  puts
  puts "=== Vignette: settle fitted clear diameters + per-field vignetting ==="
  vign = opt_offax.vignette(iterations: 3, min_glass_path: 0.5)
  vign.save(vign_path)
  puts "Written: #{vign_path}"
  puts "  fitted clear-diameter changes (before -> after):"
  (vign.dig("vignetting_result", "diameters") || []).each do |d|
    puts format("    s%-2d  %8.4f -> %8.4f", d["surface_id"], d["before"], d["after"])
  end
  puts "  per-field vignetting (1.0 = no vignetting):"
  (vign.dig("vignetting_result", "fields") || []).each do |f|
    puts format("    f%d  %5.1f deg  vig=%5.3f",
                f["field_index"], f["angle_deg"], f["vignetting"])
  end
  puts
  puts "--- PNG diagrams ---"
  puts "=== Initial diagram ==="
  doc.chief(clear_aperture: true, ray_fan: true)
     .chief(marginal_rays: true).trace
     .plot(output: "#{outdir}/optimize-demo-init.png")
  puts "Written: #{outdir}/optimize-demo-init.png"
  puts

  puts "=== Optimized diagram (off-axis merit + vignette) ==="
  vign.chief(clear_aperture: true, ray_fan: true)
      .chief(marginal_rays: true).trace
      .plot(output: "#{outdir}/optimize-demo-vignette.png")
  puts "Written: #{outdir}/optimize-demo-vignette.png"
  puts

  rows = []
  rows << "=== Spot RMS Comparison (chief measurement, mm) ==="
  rows << format("  %-8s %6s  %10s  %10s  %10s  %10s  %10s",
                 "Phase", "Field", "before", "spot_rms", "off-axis", "vignette", "rms->off")
  rows << format("  %-8s %6s  %10s  %10s  %10s  %10s  %10s",
                 "-----", "-----", "--------", "--------", "--------", "--------", "---------")
  [0, 1, 2].each do |fi|
    rms_before = rms_chief(doc, fi)
    rms_spotrms = rms_chief(opt_spotrms, fi)
    rms_offax = rms_chief(opt_offax, fi)
    rms_vignette = rms_chief(vign, fi)
    delta = (rms_spotrms != -1 && rms_offax != -1) ?
            format("%.1f%%", (rms_spotrms - rms_offax) / rms_spotrms * 100.0) : ""
    mark = (rms_before != -1 && rms_offax != -1 && rms_offax < rms_before) ? "   ✓" : "   ✗"
    rows << format("  %-8s %6s  %10.4f  %10.4f  %10.4f  %10.4f  %10s%s",
                   "optimize", "f#{fi}", rms_before, rms_spotrms, rms_offax,
                   rms_vignette, delta, mark)
  end
  rows << ""
  text = rows.join("\n") + "\n"
  File.write(result_path, text)
  print text

  events = Rayweave.jsonl(log_offax)
  bd_rows = []
  bd_rows << "=== Off-axis-merit final values (value at the off-axis optimum, mm) ==="
  bd_rows << "  (from the optimize --log breakdown; value = sqrt(contrib/(w*fw*wlw)), target 0)"
  bd_rows << format("  %-20s %6s  %12s  %12s  %12s",
                    "kind", "field", "0.4861um", "0.5876um", "0.6563um")
  bd_rows << format("  %-20s %6s  %12s  %12s  %12s",
                    "----", "-----", "-------", "-------", "-------")
  [["spot_rms_t", 16], ["spot_rms_s", 16], ["spot_rms_worst", 16],
   ["spot_rms_worst", 24], ["spot_rms_weighted", 24], ["spot_ee_radius", 24]].each do |kind, angle|
    v1 = breakdown_value(events, kind, angle, 0.0004861)
    v2 = breakdown_value(events, kind, angle, 0.0005876)
    v3 = breakdown_value(events, kind, angle, 0.0006563)
    bd_rows << format("  %-20s %6s  %12s  %12s  %12s", kind, angle, v1, v2, v3)
  end
  bd_rows << ""
  text = bd_rows.join("\n") + "\n"
  File.open(result_path, "a") { |f| f.write(text) }
  print text

  threshold = 0.3
  puts "  (threshold = #{threshold} mm — on-axis RMS must be below this; checked on the vignetted lens)"
  rms_onaxis = rms_chief(vign, 0)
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
ensure
  if File.exist?(result_path)
    File.open(result_path, "a") { |f| f.write(interpretation) }
  end
end
Rayweave.exit(1) if failed
