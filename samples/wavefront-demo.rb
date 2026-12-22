#!/usr/bin/env rayweave
# Macro draft of wavefront-demo.rb (design example).
# Replaces the yq --defocus edit with in-memory Document editing and uses
# Ruby sorting/formatting instead of awk/sort/query pipelines.

Rayweave.suppress_document_output!

dir = Rayweave.script_dir
outdir = dir
lens_choice = "triplet"
num_rays = 400
zernike_order = 15
defocus = nil
focus_weight = nil
focus_weights = nil
clean = false

while (arg = ARGV.shift)
  case arg
  when "--clean" then clean = true
  when "--lens"
    lens_choice = ARGV.shift
    if lens_choice.nil? || lens_choice == ""
      warn "error: --lens expects 'triplet', '6elements', or a YAML path"
      Rayweave.exit(1)
    end
  when "--num-rays"
    num_rays = ARGV.shift
    if num_rays.nil? || num_rays.to_i < 16
      warn "error: --num-rays expects an integer >= 16 (got '#{num_rays}')"
      Rayweave.exit(1)
    end
  when "--zernike-order"
    zernike_order = ARGV.shift
    if zernike_order.nil? || zernike_order.to_i < 7 || zernike_order.to_i > 37
      warn "error: --zernike-order expects an integer in 7..37 (got '#{zernike_order}')"
      Rayweave.exit(1)
    end
  when "--defocus"
    defocus = ARGV.shift
    if defocus.nil? || defocus.to_f <= 0
      warn "error: --defocus expects a positive number in mm (got '#{defocus}')"
      Rayweave.exit(1)
    end
  when "--focus-weight"
    focus_weight = ARGV.shift
    if focus_weight != "uniform" && focus_weight != "custom"
      warn "error: --focus-weight expects 'uniform' or 'custom' (got '#{focus_weight}')"
      Rayweave.exit(1)
    end
  when "--focus-weights"
    focus_weights = ARGV.shift
  else
    warn "Unknown option: #{arg}"
    Rayweave.exit(1)
  end
end

case lens_choice
when "triplet"
  yaml_path = "#{dir}/us2645157-input.yaml"
  stem = "wavefront-demo"
  lens_name = "US2645157 Cooke triplet (3 fields)"
when "6elements"
  yaml_path = "#{dir}/6elements-input.yaml"
  stem = "wavefront-demo-6elements"
  lens_name = "6-element symmetric lens (4 fields)"
else
  if File.exist?(lens_choice)
    yaml_path = lens_choice
    stem = "wavefront-demo"
    lens_name = File.basename(lens_choice)
  else
    warn "error: --lens must be 'triplet', '6elements', or a path to an input YAML (got '#{lens_choice}')"
    Rayweave.exit(1)
  end
end
stem = "#{stem}-defocus#{defocus}" if defocus

result_yaml_path = "#{outdir}/#{stem}-result.yaml"
result_after_path = "#{outdir}/#{stem}-after.yaml"
result_txt = "#{outdir}/#{stem}-result.txt"
yaml_base = "#{outdir}/#{stem}"
csv_base = "#{outdir}/#{stem}"
defocus_yaml = "#{outdir}/#{stem}-defocused.yaml"
after_yaml_base = "#{outdir}/#{stem}-after"
after_csv_base = "#{outdir}/#{stem}-after"

if clean
  puts "=== Cleaning up generated files ==="
  globs = []
  ["wavefront-demo", "wavefront-demo-6elements"].each do |s|
    globs << "#{outdir}/#{s}-result.yaml"
    globs << "#{outdir}/#{s}-result.txt"
    globs << "#{outdir}/#{s}-after.yaml"
    globs << "#{outdir}/#{s}-defocused.yaml"
    globs << "#{outdir}/#{s}_*.csv"
    globs << "#{outdir}/#{s}_*.yaml"
    globs << "#{outdir}/#{s}-after_*.csv"
    globs << "#{outdir}/#{s}-after_*.yaml"
    globs << "#{outdir}/#{s}-*.png"
  end
  globs << "#{outdir}/wavefront-demo-defocus*_*.csv"
  globs << "#{outdir}/wavefront-demo-defocus*_*.yaml"
  globs << "#{outdir}/wavefront-demo-defocus*-after_*.csv"
  globs << "#{outdir}/wavefront-demo-defocus*-after_*.yaml"
  Rayweave.clean([], globs: globs)
  puts "  Removed: wavefront-demo outputs (result/after/txt/csv/yaml/png/defocused lens)"
  Rayweave.exit(0)
end

doc = Document.load_file(yaml_path)

if defocus
  puts "=== Applying +#{defocus} mm defocus to the image plane ==="
  surfaces = doc["configs"][0]["surfaces"]
  last = surfaces[surfaces.length - 1]
  last["decenter"] ||= [{}]
  last["decenter"][0] ||= {}
  last["decenter"][0]["shift"] ||= [0.0, 0.0, 0.0]
  last["decenter"][0]["shift"][2] = defocus.to_f
  doc.save(defocus_yaml)
end

wf_args = {
  num_rays: num_rays, zernike_order: zernike_order,
  wavelengths: [0.00058756]
}
wf_args[:focus_weight] = focus_weight if focus_weight
wf_args[:focus_weights] = focus_weights if focus_weights

puts "=== Wavefront analysis: #{lens_name} (#{num_rays} rays, Fringe <= #{zernike_order}, d-line) ==="
wf = doc.chief.wavefront(best_focus: true, yaml: "#{yaml_base}.yaml",
                         csv: "#{csv_base}.csv", **wf_args)
wf.save(result_yaml_path)
fields = wf.dig("wavefront_result", "fields") || []
if fields.length == 0
  warn "error: wavefront analysis produced no fields"
  Rayweave.exit(1)
end

def scalar_at(doc, *path)
  v = doc.dig(*path)
  v.nil? ? "-" : v
end

def top_zernike(doc, fi, n)
  fields = doc.dig("wavefront_result", "fields") || []
  field = fields[fi] || {}
  zin = field["zernike"] || {}
  terms = zin["terms"] || []
  return "-" if terms.length == 0
  sorted = terms.sort_by { |t| -(t["coefficient"] ? t["coefficient"].abs : 0.0) }
  sorted.first(n).map { |t| format("%s(%+.3g)", t["name"], t["coefficient"]) }.join(", ")
end

result = []
result << "Wavefront analysis — #{lens_name}, #{num_rays} rays, Fringe <= #{zernike_order}, d-line"
result << "field  angle  defocus     astig       tilt       RMS        PV       Strehl   shift(mm)   dominant Zernike"
fields.each_with_index do |f, i|
  ang = f["field_angle"] || 0
  para = f["paraboloid"] || {}
  stats = f["statistics"] || {}
  df = para["defocus"] || 0
  ast = para["astigmatism"] || 0
  tl = para["tilt"] || 0
  rms = stats["rms"] || 0
  pv = stats["pv"] || 0
  st = stats["strehl"] || 0
  shifts = wf.dig("wavefront_result", "best_focus", "per_field") || []
  sh = (shifts[i] && shifts[i]["shift_mm"]) || 0
  zn = top_zernike(wf, i, 3)
  result << format("  %2d   %6.1f  %9.3e %9.3e %9.3e %9.3e %9.3e  %8.4f  %+9.4f   %s",
                   i, ang, df, ast, tl, rms, pv, st, sh, zn)
end
weighted_shift = scalar_at(wf, "wavefront_result", "best_focus",
                           "weighted_average", "shift_mm")
result << "weighted best-focus shift: #{weighted_shift} mm"
result << "(positive shift = move the image plane away from the lens, +Z)"
text = result.join("\n") + "\n"
File.write(result_txt, text)
print text
puts "Written: #{result_txt}"
puts

puts "=== Best-focus correction (re-analysis at the shifted image plane) ==="
after_args = wf_args.clone
if defocus
  after_args[:yaml] = "#{after_yaml_base}.yaml"
  after_args[:csv] = "#{after_csv_base}.csv"
end
after = wf.wavefront(**after_args)
after.save(result_after_path)
after_fields = after.dig("wavefront_result", "fields") || []
after_rows = []
after_rows << "field  angle   defocus before    defocus after    RMS before    RMS after"
fields.each_with_index do |f, i|
  a = after_fields[i] || {}
  para = f["paraboloid"] || {}
  stats = f["statistics"] || {}
  apara = a["paraboloid"] || {}
  astats = a["statistics"] || {}
  after_rows << format("  %2d   %6.1f  %13.4e %13.4e %12.4e %12.4e",
                       i, f["field_angle"] || 0, para["defocus"] || 0,
                       apara["defocus"] || "-", stats["rms"] || 0,
                       astats["rms"] || "-")
end
after_rows << ""
after_rows << "Note: the weighted shift removes the common (on-axis) defocus. The"
after_rows << "angle fields are launched from the wavefront plane (perpendicular to"
after_rows << "the ray direction), so their OPL carries no launch-geometry tilt and the"
after_rows << "paraboloid defocus is the true field curvature — it vanishes with the"
after_rows << "weighted flat-plane shift (see the 'defocus after' column). Use --defocus"
after_rows << "D to see the correction applied to a deliberately defocused lens."
text = after_rows.join("\n") + "\n"
File.open(result_txt, "a") { |f| f.write(text) }
print text
puts

puts "=== OPD graphs ==="
wf.graph(:opd, output: "#{outdir}/#{stem}-opd.png")
puts "Written: #{outdir}/#{stem}-opd.png"
wf.graph(:opd_map, output: "#{outdir}/#{stem}-opd-map.png")
puts "Written: #{outdir}/#{stem}-opd-map.png"
if defocus
  after.graph(:opd_map, output: "#{outdir}/#{stem}-opd-map-after.png")
  puts "Written: #{outdir}/#{stem}-opd-map-after.png"
end
puts
puts "See #{result_txt} for the full table."
