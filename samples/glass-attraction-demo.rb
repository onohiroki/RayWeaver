#!/usr/bin/env rayweave
# Macro draft of glass-attraction-demo.rb (design example).
# Replaces the sed-generated base YAML with in-memory Document editing and uses
# raw doc.run where stderr capture is needed.

Rayweave.suppress_document_output!

dir = Rayweave.script_dir
outdir = dir
yaml_path = "#{outdir}/glass-attraction-demo-input.yaml"
base_result_path = "#{outdir}/glass-attraction-base-result.yaml"
attr_result_path = "#{outdir}/glass-attraction-attr-result.yaml"
base_log = "#{outdir}/glass-attraction-base-log.jsonl"
attr_log = "#{outdir}/glass-attraction-attr-log.jsonl"
result_path = "#{outdir}/glass-attraction-demo-result.txt"
base_stderr_path = "#{outdir}/glass-attraction-base-stderr.txt"
attr_stderr_path = "#{outdir}/glass-attraction-attr-stderr.txt"
base_rank_path = "#{outdir}/glass-attraction-base-rank.yaml"
attr_rank_path = "#{outdir}/glass-attraction-attr-rank.yaml"
base_rank_stderr = "#{outdir}/glass-attraction-base-rank-stderr.txt"
attr_rank_stderr = "#{outdir}/glass-attraction-attr-rank-stderr.txt"

clean = false
rank = false
while (arg = ARGV.shift)
  case arg
  when "--clean" then clean = true
  when "--rank" then rank = true
  else
    warn "Unknown option: #{arg}"
    Rayweave.exit(1)
  end
end

if clean
  puts "=== Cleaning up generated files ==="
  Rayweave.clean([base_result_path, attr_result_path, base_log, attr_log,
                  base_stderr_path, attr_stderr_path, base_rank_path,
                  attr_rank_path, base_rank_stderr, attr_rank_stderr, result_path],
                 globs: ["#{outdir}/glass-attraction-*.png"])
  puts "  Removed generated files"
  Rayweave.exit(0)
end

def surface_glass(doc, sid, field)
  surfaces = doc.dig("configs", 0, "surfaces") || []
  s = surfaces.find { |x| x["id"] == sid }
  mat = s ? s["material"] : nil
  mat ? mat[field] : nil
end

def pair_field(doc, idx, field)
  pairs = doc.dig("opt_results", "glass_attraction", "pairs") || []
  pairs[idx] ? pairs[idx][field] : nil
end

puts "=== Glass attraction demo: base vs attraction ==="
puts
puts "Optical system: the US2645157 Cooke triplet, glasses SWAPPED:"
puts "  Surface 3-4: negative-power element, crown (nd=1.63854, vd=55.42)"
puts "  Surface 6-7: positive-power element, flint (nd=1.64831, vd=33.84)"
puts "  Inline real-glass catalog: 12 glasses (N-BK7, N-SK16, SK18, ...)"
puts
puts "  Base:       glass_attraction configured, weight 0 (no bias)"
puts "  Attraction: glass_attraction weight ramped 1 -> 15 (distance kernel,"
puts "              per-glass vd sensitivity weighting)"
puts

doc = Document.load_file(yaml_path)

puts "=== Step 1: DLS optimization (base, zero-weight attraction) ==="
base_doc = doc.clone
base_doc["optimization"]["glass_attraction"]["weight_from"] = 0.0
base_doc["optimization"]["glass_attraction"]["weight_to"] = 0.0
base_run = base_doc.run(:optimize, verbose: true, log: base_log)
base = base_run.document
File.write(base_stderr_path, base_run.stderr)
base.save(base_result_path)
puts "  Done. Log: #{base_log}"

puts
puts "=== Step 2: DLS optimization (with glass attraction) ==="
attr_run = doc.run(:optimize, verbose: true, log: attr_log)
attr = attr_run.document
File.write(attr_stderr_path, attr_run.stderr)
attr.save(attr_result_path)
puts "  Done. Log: #{attr_log}"

puts
puts "--- Distance to nearest real catalog glass (normalised nd/vd) ---"
table = []
table << format("  %-4s %-11s %9s %8s   %-10s %7s", "Surf", "phase", "nd", "vd", "nearest", "dist")
[3, 6].each_with_index do |sid, i|
  [["base", base], ["attraction", attr]].each do |label, d|
    nd = surface_glass(d, sid, "nd")
    vd = surface_glass(d, sid, "vd")
    near = pair_field(d, i, "nearest_key")
    dist = pair_field(d, i, "distance")
    table << format("  S%-3s %-11s %9.5f %8.3f   %-10s %7.4f",
                     sid, label, nd, vd, near, dist)
  end
end
text = table.join("\n") + "\n"
File.write(result_path, text)
print text
puts

puts "--- Spot RMS comparison (primary λ=587.6nm) ---"
init_chief = doc.chief
base_chief = base.chief
attr_chief = attr.chief
rms_at = lambda do |c, fi|
  rays = c.dig("chief_rays") || []
  stats = rays[fi] ? rays[fi]["spot_stats"] : nil
  stats ? stats["rms_r"] : nil
end
rms_onaxis_base = rms_at.call(base_chief, 0)
rms_onaxis_attr = rms_at.call(attr_chief, 0)
rows = []
rows << format("  %-6s %10s  %10s  %10s", "Field", "Initial", "Base", "Attraction")
rows << format("  %-6s %10s  %10s  %10s", "-----", "-------", "----", "----------")
[0, 1, 2].each do |fi|
  rows << format("  %-6s %10.4f  %10.4f  %10.4f", "f#{fi}",
                 rms_at.call(init_chief, fi), rms_at.call(base_chief, fi),
                 rms_at.call(attr_chief, fi))
end
rows << ""
text = rows.join("\n") + "\n"
File.open(result_path, "a") { |f| f.write(text) }
print text

puts "--- Glass attraction diagnostics (attraction run) ---"
puts "  Final weight: #{attr.dig('opt_results', 'glass_attraction', 'weight')}"
puts attr.list(:optimization, format: :table).stdout
puts

puts "=== Pass gates ==="
vd3_attr = surface_glass(attr, 3, "vd")
vd6_attr = surface_glass(attr, 6, "vd")
dist_s3 = pair_field(attr, 0, "distance")
gates = [
  ["Attraction S3 is near a real glass (dist=#{dist_s3} < 0.05)", dist_s3 < 0.05],
  ["Attraction S3 is a flint (vd=#{vd3_attr} < 45)", vd3_attr < 45],
  ["Attraction S6 is a crown (vd=#{vd6_attr} > 45)", vd6_attr > 45],
  ["Attraction on-axis spot bounded (RMS=#{rms_onaxis_attr} < 0.25 mm)", rms_onaxis_attr < 0.25],
]
fail = false
gates.each do |desc, ok|
  if ok
    puts "  PASS  #{desc}"
  else
    puts "  FAIL  #{desc}"
    fail = true
  end
end
msg = fail ? "  >>> Demo failed one or more gates\n" : "  >>> All gates passed\n"
File.open(result_path, "a") { |f| f.write(msg) }
print msg
puts

if rank
  puts "=== glass rank (nearest catalog glasses) ==="
  base_rank_run = base.run(:glass, :rank, merit_cost: true, count: 1)
  attr_rank_run = attr.run(:glass, :rank, merit_cost: true, count: 1)
  base_rank = base_rank_run.document
  attr_rank = attr_rank_run.document
  File.write(base_rank_stderr, base_rank_run.stderr)
  File.write(attr_rank_stderr, attr_rank_run.stderr)
  base_rank.save(base_rank_path)
  attr_rank.save(attr_rank_path)
  rank_rows = []
  rank_rows << format("  %-11s %13s %13s %13s %10s",
                      "phase", "before merit", "after merit", "cost", "cost %")
  rank_rows << format("  %-11s %13s %13s %13s %10s",
                      "-----", "------------", "-----------", "----", "------")
  [["base", base_rank], ["attraction", attr_rank]].each do |label, d|
    mc = d.dig("glass_rank_result", "merit_cost") || {}
    rank_rows << format("  %-11s %13.6e %13.6e %+13.6e %9.3f%%",
                        label, mc["before_merit"], mc["after_merit"],
                        mc["cost"], mc["cost_pct"])
  end
  rank_rows << ""
  text = rank_rows.join("\n") + "\n"
  File.open(result_path, "a") { |f| f.write(text) }
  print text
  puts "  Nearest-catalog pairs (base):"
  puts base_rank.list(:glass).stdout
  puts "  Nearest-catalog pairs (attraction):"
  puts attr_rank.list(:glass).stdout
  puts "  glass rank finds the nearest real catalog glass for each declared nd/vd"
  puts "  pair and reports the (attraction/hull-excluded) optical-merit cost of"
  puts "  that discretisation. It ranks; it does not modify the lens. Apply a"
  puts "  chosen candidate with 'glass assign' or a sweep result with 'glass select'."
  puts
end

Rayweave.exit(1) if fail

puts "=== PNG diagrams ==="
doc.chief(clear_aperture: true, ray_fan: true).trace.plot(
  output: "#{outdir}/glass-attraction-init.png", check: false)
puts "Written: #{outdir}/glass-attraction-init.png"
base.chief(clear_aperture: true, ray_fan: true).trace.plot(
  output: "#{outdir}/glass-attraction-base.png", check: false)
puts "Written: #{outdir}/glass-attraction-base.png"
attr.chief(clear_aperture: true, ray_fan: true).trace.plot(
  output: "#{outdir}/glass-attraction-attr.png", check: false)
puts "Written: #{outdir}/glass-attraction-attr.png"
puts
puts "=== Logs saved: #{base_log}, #{attr_log} ==="
