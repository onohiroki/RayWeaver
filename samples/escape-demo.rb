#!/usr/bin/env rayweave
# Macro draft of escape-demo.rb (design example).
# The long escape run is a normal synchronous command method; stderr progress
# stays live. `list global --format yaml` is parsed into a Document instead of
# invoking many query processes.

Rayweave.suppress_document_output!

dir = Rayweave.script_dir
outdir = dir
lens = "triplet"
clean = false

while (arg = ARGV.shift)
  case arg
  when "--clean" then clean = true
  when "--lens"
    lens = ARGV.shift
    unless lens == "triplet" || lens == "6elements"
      warn "Error: --lens must be 'triplet' or '6elements' (got '#{lens}')"
      Rayweave.exit(1)
    end
  else
    warn "Unknown option: #{arg}"
    Rayweave.exit(1)
  end
end

if lens == "triplet"
  yaml_path = "#{dir}/escape-demo-input.yaml"
  prefix = "escape-demo-"
  lens_name = "degraded US2645157 triplet"
  save_base = nil
  log_file = nil
else
  yaml_path = "#{dir}/escape-6elements-input.yaml"
  prefix = "escape-demo-6elements-"
  lens_name = "6-element double-Gauss (spot merit + pupil_fill, stated entrance pupil, 4 cycles)"
  save_base = "#{outdir}/#{prefix}min.svg"
  log_file = "#{outdir}/#{prefix}progress.jsonl"
end

result_path = "#{outdir}/#{prefix}result.yaml"
result_txt = "#{outdir}/#{prefix}result.txt"
list_path = "#{outdir}/#{prefix}escape-list.yaml"

if clean
  puts "=== Cleaning up generated files ==="
  Rayweave.clean(["#{outdir}/escape-demo-result.yaml",
                  "#{outdir}/escape-demo-result.txt",
                  "#{outdir}/escape-demo-escape-list.yaml",
                  "#{outdir}/escape-demo-init.png",
                  "#{outdir}/escape-demo-best.png",
                  "#{outdir}/escape-demo-min1.png",
                  "#{outdir}/escape-demo-min1.yaml",
                  "#{outdir}/escape-demo-best.yaml",
                  "#{outdir}/escape-demo-psf.yaml",
                  "#{outdir}/escape-demo-element-powers.png",
                  "#{outdir}/escape-demo-6elements-element-powers.png",
                  "#{outdir}/escape-demo-6elements-result.yaml",
                  "#{outdir}/escape-demo-6elements-result.txt",
                  "#{outdir}/escape-demo-6elements-escape-list.yaml",
                  "#{outdir}/escape-demo-6elements-progress.jsonl",
                  "#{outdir}/escape-demo-6elements-init.png",
                  "#{outdir}/escape-demo-6elements-best.png",
                  "#{outdir}/escape-demo-6elements-best.yaml",
                  "#{outdir}/escape-demo-6elements-psf.yaml"],
                 globs: ["#{outdir}/escape-demo-6elements-min*.svg",
                         "#{outdir}/escape-powers-*.dat",
                         "#{outdir}/escape-powers-*.png"])
  puts "  Removed: triplet and 6elements escape outputs"
  Rayweave.exit(0)
end

interpretation = [
  "",
  "=== How to interpret this result ===",
  "- Escape-function global optimisation of the #{lens_name}.",
  "- Best merit is the lowest DLS merit among all discovered local minima",
  "  (lower = better); [0] is the best minimum, [1] a worse secondary one.",
  "- The '*' marks the best minimum. #{File.basename(result_path)} contains the full",
  "  surfaces of every minimum; `escape extract --index N` pulls one out",
  "  (e.g. #{prefix}min1.yaml) to re-optimise from.",
  "- The minima summary above is rendered from #{prefix}escape-list.yaml, the",
  "  `list global --format yaml` listing of the result: its rows carry every",
  "  minimum's final merit ranked ascending, plus element powers and variable",
  "  values of that solution. Each line's [i] is that minimum's position in",
  "  global_result.minima — the number `escape extract --index` takes.",
  "- `element_powers` (per minimum, per config) is the thin-lens power of each",
  "  lens element at the d-line — a fingerprint for comparing minima.",
  "- The per-field PSF Strehl at best focus is informational OK/BELOW 0.5:",
  "  the demo does not refine, so a 4-cycle spot-merit run typically reports",
  "  below 0.5 (reaching the target needs a full run).",
  "- If the best merit is only marginally better than a plain local DLS run,",
  "  the merit landscape is effectively single-modal and escape is unnecessary.",
  "- The double-Gauss glass surfaces are inline model glasses: each element's",
  "  nd/vd is an independent escape variable, so different local minima can",
  "  carry different glasses. The vd column shows the crown/flint arrangement",
  "  of every solution, and a '.' marks a vd flipped across the 45 boundary",
  "  relative to the SK18/SF12 start. The escape merit adds six low-weight",
  "  glass_role terms steering each element toward its chromatic-role target.",
]
if save_base
  interpretation << "- This double-Gauss run used --save: every discovered minimum was written to a"
  interpretation << "  document-embedded SVG (#{prefix}min0.svg, #{prefix}min1.svg, ...) as it was found"
  interpretation << "  (atomic writes, so even a killed run keeps them). When a minimum is improved,"
  interpretation << "  the previous version is archived as #{prefix}minN.<version>.svg. The JSONL"
  interpretation << "  progress went to #{prefix}progress.jsonl."
end
interpretation = interpretation.join("\n") + "\n"

def find_variable(minimum, name)
  vars = minimum["variables"] || []
  v = vars.find { |x| x["name"] == name }
  v ? v["after"] : nil
end

def format_powers(minimum)
  powers = minimum["element_powers"] || []
  first = powers[0] || []
  first.map { |p| format("%.4g", p) }.join(",")
end

puts "=== Escape demo: global optimisation of the #{lens_name} ==="
puts

puts "--- Running escape-function global optimisation (JSONL progress on stderr) ---"
doc = Document.load_file(yaml_path)
escape_args = { verbose: true, keep_infeasible: true }
escape_args[:log] = log_file if log_file
escape_args[:save] = save_base if save_base
res = doc.escape(**escape_args)
res.save(result_path)

ranking = res.list(:global, format: :yaml).document
ranking.save(list_path)
puts "Written: #{list_path} (minima ranking from `list global --format yaml`)"
puts

puts "--- Local minima summary ---"
best_idx = ranking.dig("best_index")
best_merit = ranking.dig("best_merit")
minima = ranking.dig("minima") || []
summary = []
summary << "  Best index: #{best_idx}  Best merit: #{format('%.6e', best_merit)}"
glass_vars = lens == "6elements" ? ["s1_vd", "s3_vd", "s5_vd", "s7_vd", "s9_vd", "s11_vd"] :
             ["s1_sk18_vd", "s3_sf12_vd", "s5_sk18_vd", "s8_sk18_vd", "s10_sf12_vd", "s12_sk18_vd"]
minima.each do |m|
  idx = m["index"]
  merit = format("%.6e", m["merit"])
  mark = idx == best_idx ? "*" : " "
  powers = format_powers(m)
  glass_parts = []
  glass_vars.each do |vn|
    vd = find_variable(m, vn)
    next if vd.nil? || vd == -1
    flag = vd < 45 ? "." : " "
    glass_parts << "#{vd}#{flag}"
  end
  glass = glass_parts.join(" ")
  if save_base
    summary << format("  %s[%s] merit=%s  file=%s  element_powers=%s  vd[1 3 5 8 10 12]=%s",
                      mark, idx, merit, m["file"], powers, glass)
  else
    summary << format("  %s[%s] merit=%s  element_powers=%s  vd[1 3 5 8 10 12]=%s",
                      mark, idx, merit, powers, glass)
  end
end
text = summary.join("\n") + "\n"
File.write(result_txt, text)
print text
puts

glass_ok = true
if lens == "6elements"
  puts "--- Power-preserving glass phase (double-Gauss) ---"
  puts "  Each cycle added a glass_dls phase: it locked every variable except the"
  puts "  glass dispersions, reversed the merit to a colour-only (LCA/TCA) objective,"
  puts "  and held the element thin-lens powers fixed so only the glasses rebalanced."
  if log_file && File.exist?(log_file)
    lines = File.read(log_file).split("\n")
    phases = lines.select { |line| line.include?('"phase":"glass_dls"') }.length
    puts "  glass_dls phases run: #{phases}"
  end
  puts "--- Glass-change gate (glass optimized per element) ---"
  glass_ok = false
  if minima.length >= 2
    vd0 = find_variable(minima[0], "s3_vd")
    vd1 = find_variable(minima[1], "s3_vd")
    if !vd0.nil? && !vd1.nil? && vd0 != vd1
      glass_ok = true
      puts "  S3 vd differs between minima: #{vd0} vs #{vd1}"
    end
  end
  if glass_ok
    puts "  => The escape changed the glass between minima (per-element nd/vd)."
  else
    puts "  => No glass change detected between the first two minima (merit may need retuning)."
  end
  puts
end

best_path = "#{outdir}/#{prefix}best.yaml"
psf_path = "#{outdir}/#{prefix}psf.yaml"
nmin = minima.length
extract_idx = nmin >= 2 ? 1 : 0
best = res.escape(:extract, index: best_idx)
best.save(best_path)
puts "Written: #{best_path} (best minimum #{best_idx})"
puts

puts "--- PSF verification (all fields Strehl >= 0.5) ---"
psf_input = lens == "6elements" ? best.chief(clear_aperture: true) : best
psf = psf_input.psf(polarization: "RCP+LCP", wavelengths: [0.0005876],
                    best_focus: true)
psf.save(psf_path)
psf_gate_ok = true
(psf.dig("psf_results") || []).each do |r|
  ang = r["field_angle"]
  s = r["strehl_ratio"]
  ok = s >= 0.5 ? "OK" : "BELOW 0.5"
  psf_gate_ok = false unless ok == "OK"
  puts format("  %s deg: Strehl %.4f  %s", ang, s, ok)
end
if psf_gate_ok
  puts "  => All fields reach Strehl >= 0.5."
else
  puts "  => Some fields are below Strehl 0.5."
end
puts

puts "--- PNG diagrams ---"
puts "=== Initial diagram ==="
doc.chief(clear_aperture: true, ray_fan: true).trace
   .plot(output: "#{outdir}/#{prefix}init.png")
puts "Written: #{outdir}/#{prefix}init.png"

puts "=== Best-solution diagram ==="
best.chief(clear_aperture: true, ray_fan: true).trace
    .plot(output: "#{outdir}/#{prefix}best.png")
puts "Written: #{outdir}/#{prefix}best.png"

puts "=== Element-powers chart ==="
res.graph(:element_powers, output: "#{outdir}/#{prefix}element-powers.png")
puts "Written: #{outdir}/#{prefix}element-powers.png"

if save_base
  puts "=== Saved local minima (--save) ==="
  puts "  Every discovered minimum was written as a document-embedded SVG:"
  files = Rayweave.glob("#{outdir}/#{prefix}min*.svg")
  files.each { |p| puts "    #{File.basename(p)}" }
else
  puts "=== Extracting a local minimum ==="
  other = res.escape(:extract, index: extract_idx)
  other_path = "#{outdir}/#{prefix}min1.yaml"
  other.save(other_path)
  puts "Written: #{other_path} (minimum #{extract_idx})"
end

# Append interpretation notes as the last section (matches trap ... EXIT).
File.open(result_txt, "a") { |f| f.write(interpretation) }
