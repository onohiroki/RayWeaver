#!/usr/bin/env rayweave
# Macro draft of glass-optimize-demo.rb (design example).
# Uses JSONL parsing instead of grep, Ruby gates collected before diagrams, and
# raw doc.run for stderr merit extraction.

Rayweave.suppress_document_output!

dir = Rayweave.script_dir
outdir = dir
yaml_path = "#{outdir}/glass-optimize-demo-input.yaml"
result_doc_path = "#{outdir}/glass-optimize-result.yaml"
log_path = "#{outdir}/glass-optimize-log.jsonl"
result_path = "#{outdir}/glass-optimize-demo-result.txt"
stderr_path = "#{outdir}/glass-optimize-stderr.txt"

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
  Rayweave.clean([result_doc_path, log_path, stderr_path, result_path],
                 globs: ["#{outdir}/glass-optimize-init.png",
                         "#{outdir}/glass-optimize-opt.png"])
  puts "  Removed generated files"
  Rayweave.exit(0)
end

interpretation = [
  "",
  "=== How to interpret this result ===",
  "- The system is the real US2645157 Cooke triplet with the second and third",
  "  element glasses swapped: the negative-power element carries a crown (SK18",
  "  values) and the positive-power element a flint (SF12 values). The geometry",
  "  is FROZEN — only the two glasses' nd/vd are optimised, so the swap cannot be",
  "  hidden by re-bending the surfaces.",
  "- \"RMS before / RMS after\" is the geometric RMS spot radius (mm) per field at",
  "  the primary wavelength (d = 587.6 nm), measured on the fixed image plane.",
  "- The merit_schedule started in the colour-only \"color_first\" mode (no spot",
  "  terms — imagery deliberately not converged) and blended to \"full\" as the",
  "  colour errors collapsed.",
  "- Gates: S3.vd < 45 (the negative-power element became a flint) AND",
  "  S6.vd > 35 (the positive-power element moved up from its SF12 flint",
  "  baseline); the on-axis RMS improved; the run ended in the full mode.",
  "- A single optimize run recovers the roles: no chained two-stage runs.",
].join("\n") + "\n"

def extract_surface_glass(doc, sid, field)
  surfaces = doc.dig("configs", 0, "surfaces") || []
  s = surfaces.find { |x| x["id"] == sid }
  mat = s ? s["material"] : nil
  mat ? mat[field] : nil
end

def rms_field(doc, fi)
  rays = doc.dig("chief_rays") || []
  stats = rays[fi] ? rays[fi]["spot_stats"] : nil
  stats ? stats["rms_r"] : nil
end

failed = false
begin
  doc = Document.load_file(yaml_path)

  puts "=== Glass optimization demo: swapped flint/crown recovery ==="
  puts
  puts "Optical system: the US2645157 Cooke triplet, glasses SWAPPED:"
  puts "  Surface 3-4: negative-power element, crown (nd=1.63854, vd=55.42)"
  puts "  Surface 6-7: positive-power element, flint (nd=1.64831, vd=33.84)"
  puts "  Geometry frozen: variables are only the two elements' nd/vd (4 variables)"
  puts "  Fields: 0/16/24 degrees — 3 fields, wavelengths g/F/d/C — 4 colours"
  puts
  puts "Merit schedule (optimization.merit_schedule, smooth blend):"
  puts "  metric: merit_ratio  curve: linear  anchor 1.0 -> 0.05"
  puts "  color_first: lateral_color + longitudinal_color only (imagery unconverged)"
  puts "  full: spot_rms (4 wl x 3 fields) + lateral_color + longitudinal_color"
  puts

  puts "=== DLS optimization (single run) ==="
  run = doc.run(:optimize, verbose: true, log: log_path)
  opt = run.document
  File.write(stderr_path, run.stderr)
  opt.save(result_doc_path)

  puts
  puts "--- Optimization results ---"
  events = Rayweave.jsonl(log_path)
  statuses = events.select { |e| e["status"] }
  log_status = statuses.length > 0 ? statuses[0]["status"] : "unknown"
  log_iter = statuses.length > 0 ? statuses[0]["iter"] : nil
  before_match = run.stderr.scan(/Before: +([0-9.eE+-]+)/)
  after_match = run.stderr.scan(/After: +([0-9.eE+-]+)/)
  before_merit = before_match.length > 0 ? before_match[0][0] : "?"
  after_merit = after_match.length > 0 ? after_match[0][0] : "?"
  puts "  Status:      #{log_status}"
  puts "  Iterations:  #{log_iter}"
  puts "  Before:      #{before_merit}"
  puts "  After:       #{after_merit}"
  puts
  puts "--- Merit schedule state ---"
  active = opt.dig("opt_results", "active_mode")
  changes = opt.dig("opt_results", "mode_changes")
  wcolor = opt.dig("opt_results", "mode_weights", "color_first")
  wfull = opt.dig("opt_results", "mode_weights", "full")
  puts "  Active mode:   #{active}"
  puts "  Mode changes:  #{changes}"
  puts "  Final weights: color_first=#{wcolor}  full=#{wfull}"
  weight_events = events.select { |e| e["weights"] }
  puts "  First weights: #{weight_events.length > 0 ? JSON.generate(weight_events[0]) : ''}"
  puts "  Last weights:  #{weight_events.length > 0 ? JSON.generate(weight_events[-1]) : ''}"
  puts

  puts "--- Glass before → after (surfaces 3 / 6) ---"
  [3, 6].each do |sid|
    nd0 = extract_surface_glass(doc, sid, "nd")
    vd0 = extract_surface_glass(doc, sid, "vd")
    nd1 = extract_surface_glass(opt, sid, "nd")
    vd1 = extract_surface_glass(opt, sid, "vd")
    role = vd1 < 45 ? "flint" : "crown"
    puts format("  S%d: nd %-8s -> %-8s   vd %-8s -> %-8s   (%s)",
                sid, nd0, nd1, vd0, vd1, role)
  end
  puts

  before_chief = doc.chief
  after_chief = opt.chief
  rms_before = rms_field(before_chief, 0)
  rms_after = rms_field(after_chief, 0)
  rows = []
  rows << "=== Spot RMS Comparison (primary λ=587.6nm) ==="
  rows << format("  %-8s %6s  %10s  %10s", "Phase", "Field", "RMS before", "RMS after")
  rows << format("  %-8s %6s  %10s  %10s", "-----", "-----", "--------", "--------")
  [0, 1, 2].each do |fi|
    b = rms_field(before_chief, fi)
    a = rms_field(after_chief, fi)
    mark = a < b ? "   ✓" : "   ✗"
    rows << format("  %-8s %6s  %10.4f  %10.4f%s", "optimize", "f#{fi}", b, a, mark)
  end
  rows << ""
  text = rows.join("\n") + "\n"
  File.write(result_path, text)
  print text

  puts "=== Pass gates ==="
  vd3 = extract_surface_glass(opt, 3, "vd")
  vd6 = extract_surface_glass(opt, 6, "vd")
  gates = [
    ["S3.vd < 45 (negative element is a flint, vd=#{vd3})", vd3 < 45],
    ["S6.vd > 35 (positive element moved up from SF12, vd=#{vd6})", vd6 > 35],
    ["on-axis RMS improved (#{rms_before} -> #{rms_after} mm)", rms_after < rms_before],
    ["run ended in the full mode (active_mode=#{active})", active == "full"],
  ]
  gates.each do |desc, ok|
    if ok
      puts "  PASS  #{desc}"
    else
      puts "  FAIL  #{desc}"
      failed = true
    end
  end
  msg = failed ? "  >>> Demo failed one or more gates\n" : "  >>> All gates passed\n"
  File.open(result_path, "a") { |f| f.write(msg) }
  print msg
  puts

  puts "=== PNG diagrams ==="
  doc.chief(clear_aperture: true, ray_fan: true)
     .chief(marginal_rays: true).trace
     .plot(output: "#{outdir}/glass-optimize-init.png", check: false)
  puts "Written: #{outdir}/glass-optimize-init.png"
  opt.chief(clear_aperture: true, ray_fan: true)
     .chief(marginal_rays: true).trace
     .plot(output: "#{outdir}/glass-optimize-opt.png", check: false)
  puts "Written: #{outdir}/glass-optimize-opt.png"
  puts
  puts "=== Iteration log saved: #{log_path} ==="
ensure
  if File.exist?(result_path)
    File.open(result_path, "a") { |f| f.write(interpretation) }
  end
end
Rayweave.exit(1) if failed
