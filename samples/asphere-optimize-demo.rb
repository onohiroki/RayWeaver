#!/usr/bin/env rayweave
# Macro draft of asphere-optimize-demo.rb (design example).

Rayweave.suppress_document_output!

dir = Rayweave.script_dir
outdir = dir
yaml_path = "#{outdir}/asphere-optimize-input.yaml"
sph_result_path = "#{outdir}/asphere-optimize-spherical-result.yaml"
sph_log = "#{outdir}/asphere-optimize-spherical-log.jsonl"
asp_result_path = "#{outdir}/asphere-optimize-result.yaml"
asp_log = "#{outdir}/asphere-optimize-log.jsonl"
result_path = "#{outdir}/asphere-optimize-demo-result.txt"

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
  Rayweave.clean([sph_result_path, sph_log, asp_result_path, asp_log,
                  result_path, "#{outdir}/asphere-optimize-init.png",
                  "#{outdir}/asphere-optimize-spherical.png",
                  "#{outdir}/asphere-optimize-opt.png"])
  puts "  Removed generated files"
  Rayweave.exit(0)
end

interpretation = [
  "",
  "=== How to interpret this result ===",
  "- Two optimisation stages on a singlet with an aspheric front surface:",
  "  spherical-opt varies only curvatures; asphere-opt also varies conic/a4/a6.",
  "  The front (aspheric) surface is the explicit aperture stop",
  "  (chief.pupil.stop_surface: 1) and the chief ray passes through its centre",
  "  (chief.pass_through.surface: 1), so the pupil sits at the first surface.",
  "- Coef table: the asphere coefficients stay 0 in the spherical stage (they",
  "  are not variables) and pick up small non-zero values in the asphere stage;",
  "  the \"delta (asp-before)\" column is the asphere-opt value minus the initial",
  "  value of each surface-1 shape parameter (curv / conic / a4 / a6).",
  "- Spot RMS (mm): geometric RMS spot radius; the asphere stage reaches the",
  "  smallest on-axis value.",
  "- OPD RMS (mm): RMS of (optical path length - mean OPL) across the pupil, a",
  "  wavefront-quality measure. Values ~1e-3 mm are near the diffraction limit",
  "  at 587.6 nm (about lambda/4).",
  "- Pass gate: asphere-opt on-axis RMS < 0.3 mm.",
].join("\n") + "\n"

def surface0(doc)
  surfaces = doc.dig("configs", 0, "surfaces") || []
  surfaces[0] || {}
end

def coeffs(doc)
  s = surface0(doc)
  c = s["coefficients"] || []
  [s["curvature"] || 0, s["conic"] || 0, c[0] || 0, c[1] || 0]
end

def rms_value(chief, fi)
  rays = chief.dig("chief_rays") || []
  stats = rays[fi] ? rays[fi]["spot_stats"] : nil
  stats ? stats["rms_r"] : -1
end

def stdev(values)
  n = values.length
  return nil if n == 0
  mean = values.inject(0.0) { |s, v| s + v } / n
  Math.sqrt(values.inject(0.0) { |s, v| s + (v - mean) ** 2 } / n)
end

def opd_value(chief, fi)
  rays = chief.dig("chief_rays") || []
  ray = rays[fi]
  return nil unless ray
  vals = (ray["grid_points"] || []).map { |p| p["opl"] }.select { |v| !v.nil? }
  stdev(vals)
end

def log_summary(log_path)
  entries = Rayweave.jsonl(log_path)
  merits = entries.select { |e| e["merit"] }.map { |e| e["merit"] }
  statuses = entries.select { |e| e["status"] }.map { |e| e["status"] }
  [merits.length > 0 ? merits[-1] : nil,
   statuses.length > 0 ? statuses[-1] : nil]
end

failed = false
begin
  doc = Document.load_file(yaml_path)

  puts "=== Asphere optimization demo: singlet with aspheric front surface ==="
  puts
  puts "Two-stage comparison:"
  puts "  Stage 1 (spherical): optimize s1/s2 curvature only — the asphere"
  puts "    coefficients (conic, a4, a6) stay fixed at 0."
  puts "  Stage 2 (asphere):   additionally optimize conic / a4 / a6."
  puts
  puts "Optical system:"
  puts "  Surface 1: asphere_polynomial (N-BK7, explicit aperture stop),"
  puts "  Surface 2: sphere,  Surface 3: image"
  puts "  Fields: 0 deg / 5 deg, wavelength d (587.6 nm)"
  puts

  puts "=== Stage 1: optimize with curvature only (no asphere variables) ==="
  sph = doc.optimize(exclude_param: "conic,a4,a6,coefficient_0,coefficient_1",
                     log: sph_log)
  sph.save(sph_result_path)
  puts "  Written: #{sph_result_path}"
  puts

  puts "=== Stage 2: optimize with asphere variables (conic, a4, a6) ==="
  asp = doc.optimize(verbose: true, log: asp_log)
  asp.save(asp_result_path)
  puts "  Written: #{asp_result_path}"
  puts

  sph_after, sph_status = log_summary(sph_log)
  asp_after, asp_status = log_summary(asp_log)

  before_coef = coeffs(doc)
  sph_coef = coeffs(sph)
  asp_coef = coeffs(asp)
  labels = ["curv", "conic", "a4", "a6"]

  before_chief = doc.chief
  sph_chief = sph.chief
  asp_chief = asp.chief

  rows = []
  rows << "=== Asphere optimization demo: two-stage comparison ==="
  rows << ""
  rows << "--- Asphere coefficient (surface 1) ---"
  rows << format("  %-8s %14s %14s %14s %16s",
                 "Coef", "before", "spherical-opt", "asphere-opt", "delta (asp-before)")
  rows << format("  %-8s %14s %14s %14s %16s",
                 "----", "-------", "-------------", "-----------", "------------------")
  4.times do |i|
    delta = asp_coef[i] - before_coef[i]
    rows << format("  %-8s %14.6f %14.6f %14.6f %16.6e",
                   labels[i], before_coef[i], sph_coef[i], asp_coef[i], delta)
  end
  rows << ""
  rows << "--- Spot RMS (d=587.6nm, chief evaluation) ---"
  rows << format("  %-6s %6s  %10s  %10s  %10s", "Field", "Angle", "before", "spherical", "asphere")
  rows << format("  %-6s %6s  %10s  %10s  %10s", "-----", "-----", "--------", "---------", "-------")
  [0, 1].each do |fi|
    ray = (before_chief.dig("chief_rays") || [])[fi] || {}
    ang = ray["field_angle"] || "?"
    rows << format("  %-6s %5s°  %10.4f  %10.4f  %10.4f", "f#{fi}", ang,
                   rms_value(before_chief, fi), rms_value(sph_chief, fi), rms_value(asp_chief, fi))
  end
  rows << ""
  rows << "--- OPD RMS (d=587.6nm, chief evaluation) ---"
  rows << format("  %-6s %6s  %12s  %12s  %12s", "Field", "Angle", "before", "spherical", "asphere")
  rows << format("  %-6s %6s  %12s  %12s  %12s", "-----", "-----", "--------", "---------", "-------")
  [0, 1].each do |fi|
    ray = (before_chief.dig("chief_rays") || [])[fi] || {}
    ang = ray["field_angle"] || "?"
    b = opd_value(before_chief, fi)
    s = opd_value(sph_chief, fi)
    a = opd_value(asp_chief, fi)
    rows << format("  %-6s %5s°  %12.3e  %12.3e  %12.3e", "f#{fi}", ang, b, s, a)
  end
  rows << ""
  text = rows.join("\n") + "\n"
  File.write(result_path, text)
  print text

  puts "--- Stage summaries (DLS-internal merit; spot RMS above is the reference) ---"
  puts format("  %-18s status=%-15s final merit=%.3e", "spherical-opt", sph_status, sph_after)
  puts format("  %-18s status=%-15s final merit=%.3e", "asphere-opt", asp_status, asp_after)
  puts

  if File.exist?(asp_log)
    puts "--- Merit breakdown (asphere stage, final state) ---"
    events = Rayweave.jsonl(asp_log).select { |e| e["event"] == "breakdown" }
    if events.length > 0
      terms = events[-1]["terms"] || {}
      terms.each { |key, value| puts format("  %s: %.6e", key, value) }
    end
    puts
  end

  puts "=== Diagrams ==="
  doc.chief(clear_aperture: true).chief(marginal_rays: true).trace
     .plot(output: "#{outdir}/asphere-optimize-init.png", check: false)
  puts "Written: #{outdir}/asphere-optimize-init.png"
  sph.chief(clear_aperture: true).chief(marginal_rays: true).trace
     .plot(output: "#{outdir}/asphere-optimize-spherical.png", check: false)
  puts "Written: #{outdir}/asphere-optimize-spherical.png"
  asp.chief(clear_aperture: true).chief(marginal_rays: true).trace
     .plot(output: "#{outdir}/asphere-optimize-opt.png", check: false)
  puts "Written: #{outdir}/asphere-optimize-opt.png"
  puts

  threshold = 0.3
  puts "  (threshold = #{threshold} mm — asphere-opt on-axis RMS must be below this)"
  rms_onaxis = rms_value(asp_chief, 0)
  if rms_onaxis != -1 && rms_onaxis < threshold
    msg = format("  >>> Optimization passed: asphere on-axis RMS = %.4f mm < %s mm\n",
                 rms_onaxis, threshold)
  else
    msg = format("  >>> Optimization failed: asphere on-axis RMS = %.4f mm >= %s mm\n",
                 rms_onaxis, threshold)
    failed = true
  end
  File.open(result_path, "a") { |f| f.write(msg) }
  print msg
  puts
  puts "=== Iteration logs: #{sph_log}, #{asp_log} ==="
  puts "=== Results saved: #{result_path} ==="
ensure
  if File.exist?(result_path)
    File.open(result_path, "a") { |f| f.write(interpretation) }
  end
end
Rayweave.exit(1) if failed
