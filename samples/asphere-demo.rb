#!/usr/bin/env rayweave
# Asphere demo: add one asphere to an optimised all-spherical double-Gauss.
# Rank -> validate -> apply -> spot comparison -> diagrams -> gate.
# --epd/--fno variants edit the surface-7 diameter via Document.
# --chart adds the OPD-overlap, focus-footprint and field-defocus diagnostics
# through the generic Go-backed Rayweave.plot renderer.

Rayweave.suppress_document_output!

dir = Rayweave.script_dir
outdir = dir
base_init_path = "#{outdir}/asphere-demo-input.yaml"
top_k = 3
dls_iter = 30
num_rays = 128
sens_samples = 6

clean = false
chart = false
stop_mode = nil
stop_value = nil
stop_tag = ""
stop_label = ""

while (arg = ARGV.shift)
  case arg
  when "--clean" then clean = true
  when "--chart" then chart = true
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
    next if path.end_with?(".rb")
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
  "- The OPD chart is the same data BEFORE vs right AFTER the initial asphere",
  "  (the calibrated initial coefficients, no DLS yet): each field is plotted",
  "  versus surface radius; each column has its own y-range and zero reference.",
  "- The focus footprint chart plots each candidate surface's traced fan rays:",
  "  x = surface-local hit radius, y = focus shift relative to the centre-field",
  "  best focus; colour identifies the field and marker shape distinguishes T/S.",
  "- The field defocus chart compares per-field best-focus Z relative to field 0",
  "  for the all-spherical and initial-asphere systems.",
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


CHART_COLORS = ["#1f77b4", "#ff7f0e", "#2ca02c", "#d62728", "#9467bd", "#8c564b", "#e377c2", "#7f7f7f"].freeze

def build_applied_initial(rank, from)
  rankings = rank.dig("asphere_candidate_result", "rankings") || []
  chosen = nil
  src = nil
  rankings.each do |entry|
    sid = entry["surface_id"]
    next if sid.nil? || sid == -1 || sid == "-1"
    cal = entry["calibrated_coefficients"]
    sc = entry["scaled_coefficients"]
    candidate_src = nil
    if cal.is_a?(Hash) && cal.key?("A4")
      a4 = cal["A4"]
      candidate_src = cal unless a4.nil? || a4 == -1 || a4 == "-1"
    end
    if candidate_src.nil? && sc.is_a?(Hash) && sc.key?("A4")
      a4 = sc["A4"]
      candidate_src = sc unless a4.nil? || a4 == -1 || a4 == "-1"
    end
    next if candidate_src.nil?
    chosen = entry
    src = candidate_src
    break
  end
  return nil if chosen.nil? || src.nil?
  sid = chosen["surface_id"]
  coeffs = ["A4", "A6", "A8", "A10", "A12"].map do |k|
    v = src[k]
    (v.nil? || v == -1 || v == "-1") ? 0 : v
  end
  doc = from.clone
  configs = doc["configs"] || []
  return nil if configs.empty? || !configs[0].is_a?(Hash)
  surfaces = configs[0]["surfaces"] || []
  target = surfaces.find { |s| s["id"].to_s == sid.to_s }
  return nil if target.nil?
  target["type"] = "asphere_polynomial"
  target["conic"] = 0
  target["coefficients"] = coeffs
  doc
end

def opd_panels_for(rank, label, dual)
  profiles = rank.dig("asphere_candidate_result", "opd_profiles") || []
  return nil if profiles.empty?
  panels = []
  profiles.each do |profile|
    sid = profile["surface_id"]
    fields = profile["fields"] || []
    series = []
    fields.each_with_index do |field, fi|
      radii = field["ring_radius"] || []
      opds = field["opd"] || []
      pts = []
      radii.each_with_index do |r, j|
        next if opds[j].nil?
        pts << [r.to_f, opds[j].to_f]
      end
      next if pts.empty?
      fid = field["field_id"].nil? ? fi : field["field_id"]
      color = CHART_COLORS[fid.to_i % CHART_COLORS.length]
      series << {
        label: "field #{fid}", points: pts, color: color,
        width: 1.5, marker: "circle", marker_size: 2.2
      }
    end
    next if series.empty?
    panels << {
      title: "surface #{sid} — #{label}",
      x_label: "surface radius (mm)", y_label: "OPD (mm)",
      series: series
    }
  end
  panels.empty? ? nil : panels
end

def opd_yrange(panels)
  lo = nil
  hi = nil
  panels.each do |panel|
    (panel[:series] || []).each do |series|
      (series[:points] || []).each do |pt|
        v = pt[1]
        lo = v if lo.nil? || v < lo
        hi = v if hi.nil? || v > hi
      end
    end
  end
  return nil if lo.nil? || hi.nil?
  pad = (hi - lo) * 0.05
  pad = 0.05 if pad == 0
  [lo - pad, hi + pad]
end

def plot_opd_overlap(out, rank_left, label_left, rank_right, label_right)
  dual = !rank_right.nil?
  left_panels = opd_panels_for(rank_left, label_left, dual)
  if left_panels.nil?
    puts "  (OPD-overlap chart skipped: no opd_profiles in ranking)"
    return
  end
  right_panels = dual ? opd_panels_for(rank_right, label_right, true) : nil
  yl = opd_yrange(left_panels)
  yr = dual && right_panels ? opd_yrange(right_panels) : nil
  left_panels.each { |p| p[:y_range] = yl if yl }
  if right_panels
    right_panels.each { |p| p[:y_range] = yr if yr }
  end
  panels = []
  if dual && right_panels && right_panels.length == left_panels.length
    left_panels.each_with_index do |lp, i|
      panels << lp
      panels << right_panels[i]
    end
  else
    panels = left_panels
    dual = false
  end
  title = "Per-field OPD per candidate surface — #{label_left}"
  if dual
    title = "Per-field OPD per candidate surface — left: #{label_left}, right: #{label_right} (per-case y-ranges, overlap = common OPD)"
  end
  Rayweave.plot({
    title: title,
    width: dual ? 2400 : 1200,
    columns: dual ? 2 : 1,
    legend: true,
    panels: panels
  }, output: out)
  puts "Written: #{out}"
end

def plot_focus_footprint(out, rank, label)
  surfaces = rank.dig("asphere_candidate_result", "surfaces") || []
  if surfaces.empty?
    puts "  (focus footprint chart skipped: no focus data)"
    return
  end
  has_samples = surfaces.any? { |s| (s["samples"] || []).length > 0 }
  unless has_samples
    puts "  (focus footprint chart skipped: no samples data)"
    return
  end
  sorted = surfaces.sort_by { |s| s["surface_id"].to_i }
  panels = []
  sorted.each do |surface|
    samples = surface["samples"] || []
    next if samples.empty?
    groups = {}
    samples.each do |sample|
      hx = sample["hit_x_mm"]
      next if hx.nil? || hx == "null"
      hy = sample["hit_y_mm"]
      dz = sample["delta_z_mm"]
      fid = sample["field_id"]
      fk = sample["fan_kind"]
      trial = sample["trial"] == true
      r = Math.sqrt(hx.to_f * hx.to_f + hy.to_f * hy.to_f)
      key = "#{fid}|#{fk}|#{trial}"
      unless groups.key?(key)
        groups[key] = { fid: fid, fan: fk, trial: trial, points: [] }
      end
      groups[key][:points] << [r, dz.nil? ? 0.0 : dz.to_f]
    end
    next if groups.empty?
    series = []
    groups.keys.sort.each do |key|
      g = groups[key]
      fid = g[:fid]
      fan = g[:fan]
      color = CHART_COLORS[fid.to_i % CHART_COLORS.length]
      marker = fan == "tangential" ? "square" : "circle"
      short_fan = fan == "tangential" ? "T" : "S"
      series << {
        label: "field #{fid} #{short_fan}", points: g[:points],
        color: color, width: 1.0, marker: marker, marker_size: 2.4
      }
    end
    panels << {
      title: "surface #{surface["surface_id"]}",
      x_label: "surface radius (mm)", y_label: "ST focus shift (mm)",
      series: series
    }
  end
  if panels.empty?
    puts "  (focus footprint chart skipped: no valid samples)"
    return
  end
  Rayweave.plot({
    title: "Focus footprint — field-coloured common-reference Δz — #{label}",
    width: 700,
    columns: 1,
    legend: true,
    panels: panels
  }, output: out)
  puts "Written: #{out}"
end

def wavefront_center_z(field)
  sphere = field["best_fit_sphere"]
  return nil unless sphere.is_a?(Hash)
  center = sphere["center"]
  return nil unless center.is_a?(Array) && center.length >= 3
  center[2]
end

def plot_field_defocus(out, wf_before, label_before, wf_after, label_after)
  fields_before = wf_before.dig("wavefront_result", "fields") || []
  fields_after = wf_after.dig("wavefront_result", "fields") || []
  if fields_before.empty? || fields_after.empty?
    puts "  (defocus chart skipped: no fields)"
    return
  end
  cz0_before = wavefront_center_z(fields_before[0] || {})
  cz0_after = wavefront_center_z(fields_after[0] || {})
  if cz0_before.nil? || cz0_after.nil?
    puts "  (defocus chart skipped: missing center[2])"
    return
  end
  before_pts = []
  after_pts = []
  n = fields_before.length < fields_after.length ? fields_before.length : fields_after.length
  n.times do |i|
    fb = fields_before[i] || {}
    fa = fields_after[i] || {}
    ang_b = fb["field_angle"]
    ang_a = fa["field_angle"]
    cz_b = wavefront_center_z(fb)
    cz_a = wavefront_center_z(fa)
    next if ang_b.nil? || ang_a.nil? || cz_b.nil? || cz_a.nil?
    before_pts << [ang_b.to_f, cz_b.to_f - cz0_before.to_f]
    after_pts << [ang_a.to_f, cz_a.to_f - cz0_after.to_f]
  end
  if before_pts.empty?
    puts "  (defocus chart: no valid data points)"
    return
  end
  xmax = 0.0
  before_pts.each { |pt| xmax = pt[0] if pt[0] > xmax }
  after_pts.each { |pt| xmax = pt[0] if pt[0] > xmax }
  xrange = xmax > 0 ? [0.0, xmax * 1.08] : [0.0, 1.0]
  Rayweave.plot({
    title: "Field defocus",
    width: 800,
    columns: 1,
    legend: true,
    panels: [{
      title: "focus shift relative to field 0",
      x_label: "field angle (deg)", y_label: "focus shift relative to field 0 (mm)",
      x_range: xrange,
      series: [
        { label: label_before, points: before_pts, color: "#1f77b4", width: 1.8, marker: "circle", marker_size: 3 },
        { label: label_after, points: after_pts, color: "#d62728", width: 1.8, marker: "circle", marker_size: 3 },
      ]
    }]
  }, output: out)
  puts "Written: #{out}"
end

def run_case(from, tag, label, outdir, top_k, dls_iter, num_rays, sens_samples, chart)
  applied_path = "#{outdir}/asphere-demo#{tag}-applied.yaml"
  applied_init_path = "#{outdir}/asphere-demo#{tag}-applied-initial.yaml"
  rank_after_path = "#{outdir}/asphere-demo#{tag}-rank-after-initial.yaml"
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
  asphere_args = { top_k: top_k, sensitivity_samples: sens_samples }
  asphere_args[:diagnostics] = "opd,focus" if chart
  rank = from.asphere(**asphere_args)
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

  if chart
    applied_init = build_applied_initial(rank, from)
    if applied_init.nil?
      puts "  (before/after OPD chart skipped: top candidate has no initial coefficients)"
    else
      applied_init.save(applied_init_path)
      puts "Written: #{applied_init_path}"
      puts "  [progress] re-running analysis for the initial-asphere OPD comparison..."
      rank_after = applied_init.asphere(top_k: top_k, sensitivity_samples: sens_samples,
                                        diagnostics: "opd,focus")
      rank_after.save(rank_after_path)
      puts "  [progress] initial-asphere analysis complete"
      plot_opd_overlap("#{outdir}/asphere-demo#{tag}-opd-overlap.png",
                       rank, "all-spherical (before)",
                       rank_after, "initial asphere (after)")
    end
  end
  puts

  if chart
    puts "--- Step 1b: Focus Channel footprint chart ---"
    puts "  [progress] preparing focus-footprint data..."
    plot_focus_footprint("#{outdir}/asphere-demo#{tag}-focus-footprint.png", rank, label)
    puts "  [progress] focus-footprint chart complete"
    puts
  end

  if chart
    applied_init = build_applied_initial(rank, from)
    if applied_init.nil?
      puts "  (defocus chart skipped: wf generation failed)"
    else
      applied_init.save(applied_init_path)
      puts "Written: #{applied_init_path}"
      puts "  [progress] tracing wavefront data for the defocus comparison..."
      wf_after = applied_init.chief.wavefront(wavelengths: [0.00058756], num_rays: num_rays)
      wf_before = from.chief.wavefront(wavelengths: [0.00058756], num_rays: num_rays)
      wf_before.save("#{outdir}/asphere-demo#{tag}-wf-before.yaml")
      wf_after.save("#{outdir}/asphere-demo#{tag}-wf-after.yaml")
      puts "  [progress] defocus wavefront analysis complete"
      plot_field_defocus("#{outdir}/asphere-demo#{tag}-defocus.png",
                         wf_before, "all-spherical (before)",
                         wf_after, "initial asphere (after)")
    end
  end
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
                         top_k, dls_iter, num_rays, sens_samples, chart)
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
                            top_k, dls_iter, num_rays, sens_samples, chart)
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
