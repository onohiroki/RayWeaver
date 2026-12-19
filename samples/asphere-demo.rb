# Ruby macro version of asphere-demo.bash (equivalent core workflow).
# Rank -> validate -> apply -> spot comparison -> diagrams -> gate.
# --epd/--fno variants edit the surface-7 diameter via Document instead of yq.
# The gnuplot-based --chart diagnostics live only in asphere-demo.bash.

Rayweave.suppress_document_output!

dir = Rayweave.script_dir
outdir = dir
base_init_path = "#{outdir}/asphere-demo-input.yaml"
top_k = 3
dls_iter = 30
num_rays = 128
sens_samples = 6

clean = false
stop_mode = nil
stop_value = nil
stop_tag = ""
stop_label = ""

while (arg = ARGV.shift)
  case arg
  when "--clean" then clean = true
  when "--epd"
    stop_value = ARGV.shift
    unless stop_value && stop_value =~ /\A[0-9]+(\.[0-9]+)?\z/
      warn "error: --epd expects a numeric EPD (got '#{stop_value}')"
      Rayweave.exit(1)
    end
    if stop_value.to_f <= 0
      warn "error: --epd expects a positive EPD (got '#{stop_value}')"
      Rayweave.exit(1)
    end
    stop_mode = stop_value.to_f < 1.0 ? "frac" : "mm"
  when "--fno"
    stop_value = ARGV.shift
    unless stop_value && stop_value =~ /\A[0-9]+(\.[0-9]+)?\z/
      warn "error: --fno expects a numeric F-number (got '#{stop_value}')"
      Rayweave.exit(1)
    end
    if stop_value.to_f <= 0
      warn "error: --fno expects a positive F-number (got '#{stop_value}')"
      Rayweave.exit(1)
    end
    stop_mode = "fno"
  else
    warn "Unknown option: #{arg}"
    Rayweave.exit(1)
  end
end

if stop_mode
  case stop_mode
  when "frac"
    stop_tag = "-epd#{stop_value}"
    pct = format("%g", stop_value.to_f * 100.0)
    stop_label = "EPD #{pct}%"
  when "mm"
    stop_tag = "-epd#{stop_value}"
    stop_label = "EPD #{stop_value} mm"
  when "fno"
    raw_tag = stop_value.sub(/\.?0+\z/, "")
    raw_tag = "0" if raw_tag == ""
    stop_tag = "-fno#{raw_tag}"
    stop_label = "F/#{stop_value}"
  end
end

if clean
  puts "=== Cleaning up generated files ==="
  Rayweave.glob("#{outdir}/asphere-demo-*").each do |path|
    next if path == base_init_path
    next if path.end_with?(".bash") || path.end_with?(".rb")
    File.delete(path) if File.exist?(path)
  end
  puts "  Removed all generated asphere-demo artifacts"
  Rayweave.exit(0)
end

NOTES = [
  "",
  "=== How to interpret this result ===",
  "- \"RMS before / RMS after\" is the geometric RMS spot radius (mm) per field",
  "  from the chief-ray pupil grid (all-spherical vs aspherized).",
  "- The validation merit is the same geometric spot RMS, solved by a short DLS",
  "  over the inserted surface's a4..a12 only (all other surfaces frozen).",
  "- A '✓' means the added asphere did not regress the spot for that field",
  "  beyond 1%; '✗' marks a regression. The demo applies the top-ranked",
  "  (highest-scoring) surface.",
].join("\n") + "\n"

def fit(value)
  return format("%9s", "-") if value.nil?
  return format("%9s", "-") if value.is_a?(Float) && value.nan?
  return format("%9s", "-") if value == -1 || value == "-1"
  format("%9.4f", value)
end

def rms_from(chief, fi)
  rays = chief.dig("chief_rays") || []
  stats = rays[fi] ? rays[fi]["spot_stats"] : nil
  stats ? stats["rms_r"] : -1
end

def run_case(from, tag, label, outdir, top_k, dls_iter, num_rays, sens_samples)
  applied_path = "#{outdir}/asphere-demo#{tag}-applied.yaml"
  rank_path = "#{outdir}/asphere-demo#{tag}-rank.yaml"
  validated_path = "#{outdir}/asphere-demo#{tag}-validated.yaml"
  result_path = "#{outdir}/asphere-demo#{tag}-result.txt"
  spot_path = "#{outdir}/asphere-demo#{tag}-spot.tbl"
  spot_csv_path = "#{outdir}/asphere-demo#{tag}-spot.csv"

  result_lines = []
  result_lines << "=== Case: #{label} ==="
  result_lines << ""
  puts "=== Case: #{label} ==="

  puts "--- Step 1: candidate ranking (top #{top_k}) ---"
  puts "  [progress] tracing pupil grids and ranking candidate surfaces..."
  rank = from.asphere(top_k: top_k, sensitivity_samples: sens_samples)
  rank.save(rank_path)
  puts "  [progress] candidate ranking complete"
  rank_rows = []
  rank_rows << format("  %-6s %10s %10s %10s %10s",
                      "surf", "score", "sens.imprv", "asym", "cons")
  rankings = rank.dig("asphere_candidate_result", "rankings") || []
  top_k.times do |ri|
    entry = rankings[ri] || {}
    sid = entry["surface_id"]
    score = entry["score"]
    sens_h = entry["sensitivity"] || {}
    sens = sens_h["improvement"]
    asym = entry["asym_residual"]
    cons = entry["field_consistency"]
    rank_rows << format("  %-6s %10s %10s %10s %10s", sid.to_s,
                        fit(score), fit(sens), fit(asym), fit(cons))
  end
  result_lines.concat(rank_rows)
  rank_rows.each { |l| puts l }
  puts

  puts "--- Step 2: short-DLS validation (spot-RMS merit, #{dls_iter} it + #{num_rays} rays) ---"
  puts "  [progress] running short DLS validation (this may take a while)..."
  validated = from.asphere(validate: true, top_k: top_k,
                           sensitivity_samples: sens_samples,
                           dls_iter: dls_iter, num_rays: num_rays)
  validated.save(validated_path)
  puts "  [progress] DLS validation complete"
  val_rows = []
  val_rows << format("  %-6s %12s %12s %12s %13s",
                     "surf", "before", "after", "imprv", "a4")
  v_rankings = validated.dig("asphere_candidate_result", "rankings") || []
  top_k.times do |ri|
    entry = v_rankings[ri] || {}
    sid = entry["surface_id"]
    v = entry["validation"] || {}
    before = v["before_merit"]
    after = v["after_merit"]
    imprv = v["improvement"]
    a4 = (v["coefficients"] || {})["A4"]
    if before.nil? || before == -1 || before == "-"
      val_rows << format("  %-6s %12s %12s %12s %13s", sid.to_s, "(no fit)", "", "", "")
    elsif after.nil? || after == -1
      val_rows << format("  %-6s %12s %12s %12s %13s", sid.to_s, "-", "-", "-", "-")
    else
      val_rows << format("  %-6s %12.4f %12.4f %12.4f %13.3e",
                         sid.to_s, before, after, imprv, a4)
    end
  end
  result_lines.concat(val_rows)
  val_rows.each { |l| puts l }
  puts

  puts "--- Step 3: inserting the top-ranked aspherical surface (--apply) ---"
  applied = from.asphere(apply: true, top_k: top_k,
                         dls_iter: dls_iter, num_rays: num_rays)
  applied.save(applied_path)
  line = "Written: #{applied_path}"
  result_lines << line
  puts line
  puts

  puts "--- Step 4: spot RMS comparison (all-spherical vs aspherical) ---"
  before_chief = from.chief
  after_chief = applied.chief
  nfield = (before_chief.dig("chief_rays") || []).length
  spot_rows = []
  spot_csv_rows = []
  nregress = 0
  ngood = 0
  spot_rows << format("  %-6s %12s %12s %10s", "field", "RMS before", "RMS after", "")
  spot_rows << format("  %-6s %12s %12s %10s", "-----", "-----------", "----------", "-------")
  nfield.times do |fi|
    before = rms_from(before_chief, fi)
    after = rms_from(after_chief, fi)
    mark = ""
    if before != -1 && after != -1
      if after < before * 1.01
        mark = "   ✓"
        ngood += 1
      else
        mark = "   ✗"
        nregress += 1
      end
    end
    spot_rows << format("  %-6s %12.4f %12.4f %10s", "f#{fi}", before, after, mark)
    spot_csv_rows << "f#{fi} #{before} #{after}"
  end
  spot_rows << ""
  spot_rows << "  (gate: no field may regress by more than 1%, and at least one must improve)"
  File.write(spot_path, spot_rows.join("\n") + "\n")
  File.write(spot_csv_path, spot_csv_rows.join("\n") + "\n")
  result_lines.concat(spot_rows)
  spot_rows.each { |l| puts l }

  puts "--- Step 5: PNG diagrams ---"
  before_png = "#{outdir}/asphere-demo#{tag}-before.png"
  after_png = "#{outdir}/asphere-demo#{tag}-after.png"
  from.chief(clear_aperture: true, ray_fan: true).trace
      .plot(output: before_png, check: false)
  puts "Written: #{before_png}"
  applied.chief(clear_aperture: true, ray_fan: true).trace
         .plot(output: after_png, asphere_color: "#ff0000", check: false)
  puts "Written: #{after_png}"

  puts "--- Step 6: gate check ---"
  gate_ok = (nregress == 0 && ngood > 0)
  if gate_ok
    msg = "  >>> Passed (#{label}): #{ngood} field(s) improved, none regressed > 1%."
  else
    msg = "  >>> Failed (#{label}): #{nregress} field(s) regressed > 1%, #{ngood} improved."
  end
  result_lines << msg
  puts msg
  result_lines << NOTES
  File.write(result_path, result_lines.join("\n") + "\n")
  puts
  [gate_ok, spot_csv_rows]
end

base_doc = Document.load_file(base_init_path)
gate_ok = true

ok, full_spot = run_case(base_doc, "", "full aperture", outdir,
                         top_k, dls_iter, num_rays, sens_samples)
gate_ok = false unless ok

if stop_mode
  full_diam = base_doc.paraxial.dig("paraxial_result", "entrance_pupil_diameter")
  stop_diam = case stop_mode
              when "frac" then full_diam.to_f * stop_value.to_f
              when "mm" then stop_value.to_f
              when "fno"
                efl = base_doc.paraxial.dig("paraxial_result", "focal_length")
                efl.to_f / stop_value.to_f
              end
  variant_doc = Document.load_file(base_init_path)
  surfaces = variant_doc["configs"][0]["surfaces"] || []
  target = surfaces.find { |s| s["id"] == 7 }
  if target
    target["diameter"] = stop_diam
  end
  variant_path = "#{outdir}/asphere-demo-init#{stop_tag}.yaml"
  variant_doc.save(variant_path)
  puts "=== Stopped-down case (input: #{variant_path}, #{stop_label}) ==="
  ok2, stop_spot = run_case(variant_doc, stop_tag, stop_label, outdir,
                            top_k, dls_iter, num_rays, sens_samples)
  gate_ok = false unless ok2

  puts "--- Step 7: full-aperture vs #{stop_label} spot-RMS comparison ---"
  comp = []
  comp << format("  %-6s %14s %14s %14s %14s",
                 "field", "full.before", "full.after", "stop.before", "stop.after")
  comp << format("  %-6s %14s %14s %14s %14s",
                 "-----", "----------", "---------", "----------", "---------")
  full_spot.each_with_index do |line, fi|
    parts = line.split(" ")
    sparts = stop_spot[fi] ? stop_spot[fi].split(" ") : ["", "0", "0"]
    comp << format("  %-6s %14.4f %14.4f %14.4f %14.4f",
                   "f#{fi}", parts[1].to_f, parts[2].to_f,
                   sparts[1].to_f, sparts[2].to_f)
  end
  text = comp.join("\n") + "\n"
  File.open("#{outdir}/asphere-demo-result.txt", "a") { |f| f.write(text) }
  print text
  puts
end

summary = gate_ok ? "  >>> All cases passed the gate.\n" : "  >>> At least one case failed the gate.\n"
File.open("#{outdir}/asphere-demo-result.txt", "a") { |f| f.write(summary) }
print summary
Rayweave.exit(1) unless gate_ok
