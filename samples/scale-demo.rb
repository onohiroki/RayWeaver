#!/usr/bin/env rayweave
# Macro draft of scale-demo.rb (design example).
# Shows the ensure/append report pattern replacing `trap ... EXIT`.

Rayweave.suppress_document_output!

dir = Rayweave.script_dir
outdir = dir
yaml_path = "#{outdir}/us2645157-input.yaml"
scaled_path = "#{outdir}/us2645157-scaled50.yaml"
result_path = "#{outdir}/scale-demo-result.txt"
svg_path = "#{outdir}/us2645157-scaled50.svg"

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
  Rayweave.clean([scaled_path, result_path, svg_path])
  puts "  Removed generated files"
  Rayweave.exit(0)
end

interpretation = [
  "",
  "=== How to interpret this result ===",
  "- The US2645157 triplet (EFL 25.033 mm) is uniformly scaled so the EFL lands",
  "  exactly on 50 mm.",
  "- Every length (radii, thicknesses, diameters) is multiplied by the same",
  "  factor, so the f-number (5.419) is unchanged and the normalised aberrations",
  "  (measured in focal-length units) are preserved.",
  "- A uniformly scaled system is the natural starting point for re-optimising a",
  "  longer lens: pipe us2645157-scaled50.yaml into `optimize`.",
  "- Pass gate: EFL after scaling = 50 +/- 0.01 mm.",
].join("\n") + "\n"

append_interpretation = lambda do
  if File.exist?(result_path)
    File.open(result_path, "a") { |f| f.write(interpretation) }
  else
    File.write(result_path, interpretation)
  end
end

def get_paraxial(doc, key)
  doc.paraxial.dig("paraxial_result", key)
end

begin
  puts "=== Scale demo: 25 mm patent triplet -> 50 mm standard lens ==="
  puts
  puts "The US2645157 triplet (EFL 25.03 mm) is a 50 mm standard once scaled 2x."
  puts "The 'scale' subcommand resizes every length (radii, thicknesses, diameters)"
  puts "by s = target/current_EFL, so the EFL becomes exactly the target and the"
  puts "f-number (and normalized aberration balance) is preserved."
  puts

  doc = Document.load_file(yaml_path)
  efl_before = get_paraxial(doc, "focal_length")
  fno_before = get_paraxial(doc, "image_space_f_number")

  puts "=== Scale to EFL 50 ==="
  scaled = doc.scale(efl: 50.0)
  scaled.save(scaled_path)
  puts "Written: #{scaled_path}"
  puts

  efl_after = get_paraxial(scaled, "focal_length")
  fno_after = get_paraxial(scaled, "image_space_f_number")

  report = []
  report << "=== Scale demo: EFL and f-number before / after ==="
  report << format("  %-12s %12s %12s", "Quantity", "before", "after")
  report << format("  %-12s %12s %12s", "--------", "-------", "------")
  report << format("  %-12s %12.3f %12.3f", "EFL (mm)", efl_before, efl_after)
  report << format("  %-12s %12.3f %12.3f", "f/#", fno_before, fno_after)
  report << ""
  text = report.join("\n") + "\n"
  File.write(result_path, text)
  print text

  if (efl_after - 50.0).abs <= 0.01
    msg = "  >>> Scale passed: EFL = #{efl_after} mm (~50 mm)\n"
    File.open(result_path, "a") { |f| f.write(msg) }
    print msg
  else
    msg = "  >>> Scale failed: EFL = #{efl_after} mm (expected 50)\n"
    File.open(result_path, "a") { |f| f.write(msg) }
    print msg
    Rayweave.exit(1)
  end

  puts
  puts "=== Scaled raytrace diagram ==="
  scaled.chief(clear_aperture: true, ray_fan: true)
        .chief(marginal_rays: true)
        .trace
        .plot(output: svg_path, check: false)
  puts "Written: #{svg_path}"
  puts
  puts "Next step: pipe the scaled system into 'optimize' to refine it at 50 mm."
ensure
  append_interpretation.call
end
