#!/usr/bin/env rayweave
# Macro draft of psf-mtf-demo.rb (design example).
# Shows psf --yaml/--csv side outputs returning a pipeline Document, Ruby
# table assembly from psf_results, and graph terminal commands.

Rayweave.suppress_document_output!

dir = Rayweave.script_dir
outdir = dir
lens_choice = "triplet"
maxfreq = 200
num_rays = 400
psf_grid = 96
best_focus = "auto"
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
  when "--best-focus" then best_focus = "true"
  when "--no-best-focus" then best_focus = "false"
  when "--max-freq"
    maxfreq = ARGV.shift
    if maxfreq.nil? || maxfreq.to_f < 0
      warn "error: --max-freq expects a number >= 0 (got '#{maxfreq}')"
      Rayweave.exit(1)
    end
  when "--num-rays"
    num_rays = ARGV.shift
    if num_rays.nil? || num_rays.to_i < 16
      warn "error: --num-rays expects an integer >= 16 (got '#{num_rays}')"
      Rayweave.exit(1)
    end
  when "--psf-grid"
    psf_grid = ARGV.shift
    if psf_grid.nil? || psf_grid.to_i < 16
      warn "error: --psf-grid expects an integer >= 16 (got '#{psf_grid}')"
      Rayweave.exit(1)
    end
  else
    warn "Unknown option: #{arg}"
    Rayweave.exit(1)
  end
end

case lens_choice
when "triplet"
  yaml_path = "#{dir}/psf-mtf-demo-input.yaml"
  stem = "psf-mtf-demo"
  lens_name = "escape-optimised US2645157 triplet (0/16/24 deg)"
  best_focus = "true" if best_focus == "auto"
when "6elements"
  yaml_path = "#{dir}/6elements-input.yaml"
  stem = "psf-mtf-demo-6elements"
  lens_name = "6-element symmetric lens (f/2.8 50 mm)"
  best_focus = "true" if best_focus == "auto"
else
  if File.exist?(lens_choice)
    yaml_path = lens_choice
    stem = "psf-mtf-demo"
    lens_name = File.basename(lens_choice)
  else
    warn "error: --lens must be 'triplet', '6elements', or a path to an input YAML (got '#{lens_choice}')"
    Rayweave.exit(1)
  end
end
best_focus = "false" if best_focus == "auto"

result_yaml = "#{outdir}/#{stem}-result.yaml"
result_txt = "#{outdir}/#{stem}-result.txt"
csv_base = "#{outdir}/#{stem}"
yaml_base = "#{outdir}/#{stem}"

if clean
  puts "=== Cleaning up generated files ==="
  globs = []
  ["psf-mtf-demo", "psf-mtf-demo-6elements"].each do |s|
    globs << "#{outdir}/#{s}-result.yaml"
    globs << "#{outdir}/#{s}-result.txt"
    globs << "#{outdir}/#{s}_*.csv"
    globs << "#{outdir}/#{s}_*.yaml"
    globs << "#{outdir}/#{s}-*.png"
    globs << "#{outdir}/#{s}-radial*.csv"
    globs << "#{outdir}/#{s}-radial.png"
    globs << "#{outdir}/#{s}-mtf*.dat"
    globs << "#{outdir}/#{s}-mtf.png"
  end
  Rayweave.clean([], globs: globs)
  puts "  Removed: psf-mtf-demo outputs (result/csv/png/yaml/mtf)"
  Rayweave.exit(0)
end

doc = Document.load_file(yaml_path)

puts "=== PSF + OTF + MTF computation: #{lens_name} (RCP+LCP, #{num_rays} rays, #{psf_grid}^2 grid, MTF cap #{maxfreq} c/mm, best-focus: #{best_focus}) ==="
psf_args = {
  polarization: "RCP+LCP", num_rays: num_rays, psf_grid: psf_grid,
  max_freq: maxfreq, csv: "#{csv_base}.csv", yaml: "#{yaml_base}.yaml"
}
psf_args[:best_focus] = true if best_focus == "true"
psf = doc.psf(**psf_args)
psf.save(result_yaml)

results = psf.dig("psf_results") || []

def threshold_freq(mtf_hash, target)
  list = mtf_hash ? mtf_hash["thresholds"] : nil
  return nil unless list
  entry = list.find { |t| t["mtf"] == target }
  entry ? entry["frequency"] : nil
end

lines = []
lines << "PSF/OTF/MTF summary — #{lens_name}, RCP+LCP, #{num_rays} rays, #{psf_grid}^2 grid, MTF cap #{maxfreq} c/mm"
lines << "field  angle   Strehl   FWHM_x    FWHM_y    EE50      Airy      MTF50/30/10 (c/mm)  valid/total"
results.each_with_index do |r, i|
  fi = r["field_index"] || i
  ang = r["field_angle"] || 0
  s = r["strehl_ratio"] || 0
  fx = r["fwhm_x"] || 0
  fy = r["fwhm_y"] || 0
  ee = r["encircled_energy_50"] || 0
  ai = r["airy_radius"] || 0
  sag = r["mtf"] ? r["mtf"]["sagittal"] : nil
  m50 = threshold_freq(sag, 0.5)
  m30 = threshold_freq(sag, 0.3)
  m10 = threshold_freq(sag, 0.1)
  mtf50 = m50 ? format("%6.1f", m50) : format("%6s", "-")
  mtf30 = m30 ? format("%6.1f", m30) : format("%6s", "-")
  mtf10 = m10 ? format("%6.1f", m10) : format("%6s", "-")
  v = r["valid_rays"] || 0
  t = r["total_rays"] || 0
  lines << format("  %2d   %6.1f  %7.4f  %8.5f  %8.5f  %8.5f  %8.5f  %s/%s/%s   %s/%s",
                   fi, ang, s, fx, fy, ee, ai, mtf50, mtf30, mtf10, v, t)
end
text = lines.join("\n") + "\n"
File.write(result_txt, text)
print text
puts "Written: #{result_txt}"
puts

puts "=== PSF maps (graph psf) ==="
psf.graph(:psf, output: "#{outdir}/#{stem}-psf.png")
puts "Written: #{outdir}/#{stem}-psf.png"
puts

puts "=== MTF curves (graph mtf) ==="
psf.graph(:mtf, output: "#{outdir}/#{stem}-mtf.png")
puts "Written: #{outdir}/#{stem}-mtf.png"
puts

puts "=== PSF peak profiles (graph psf --psf-profile) ==="
psf.graph(:psf, psf_profile: true, output: "#{outdir}/#{stem}-radial.png")
puts "Written: #{outdir}/#{stem}-radial.png"
