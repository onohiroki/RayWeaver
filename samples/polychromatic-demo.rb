#!/usr/bin/env rayweave
# Macro draft of polychromatic-demo.rb (not yet runnable until the macro
# runtime is implemented). Demonstrates paraxial/chief/psf/focus/optimize on
# the four-wavelength design set without shell piping or query processes.

Rayweave.suppress_document_output!

dir = Rayweave.script_dir
input = "#{dir}/polychromatic-4wl-input.yaml"
out_paraxial = "#{dir}/polychromatic-paraxial.yaml"
out_chief = "#{dir}/polychromatic-chief.yaml"
out_psf = "#{dir}/polychromatic-psf.yaml"
out_focus = "#{dir}/polychromatic-focus.yaml"
out_optimized = "#{dir}/polychromatic-optimized.yaml"

while (arg = ARGV.shift)
  case arg
  when "--clean"
    Rayweave.clean([out_paraxial, out_chief, out_psf, out_focus, out_optimized])
    puts "Removed generated files"
    Rayweave.exit(0)
  when "--lens"
    input = ARGV.shift or begin
      warn "error: --lens requires a path"
      Rayweave.exit(1)
    end
  else
    warn "Unknown option: #{arg}"
    Rayweave.exit(1)
  end
end

doc = Document.load_file(input)

puts "== paraxial: design set (d/F/C/g), axial colour and secondary spectrum =="
par = doc.paraxial(wavelength_set: :design)
par.save(out_paraxial)
puts par.list(:paraxial)
puts par.dig("paraxial_result", "color", "axial_color", 2, "shift_mm")
puts par.dig("paraxial_result", "color", "white_back_focal")

puts
puts "== chief: per-wavelength chief height, white spot and lateral colour =="
chief = doc.chief
chief.save(out_chief)
puts chief.dig("chief_rays", 0, "white_spot_stats", "rms_r")
puts chief.dig("chief_rays", 1, "lateral_color", "max_mm")

puts
puts "== psf: design-weighted white PSF at the white best focus =="
psf = doc.psf(wavelength_set: :design, focus_plane: :white,
              psf_grid: 16, num_rays: 64, fields: [0],
              converge_check: false)
psf.save(out_psf)
puts psf.dig("psf_results", 0, "strehl_ratio")
puts psf.dig("psf_results", 0, "spectral_curve")

puts
puts "== focus: file plane vs the wavelength-weighted white plane =="
# NOTE: "focus mtf" is a CLI sub-action; the draft uses focus(:mtf, ...).
focus = doc.focus(:mtf, planes: "file,white", wavelength_set: :design,
                  num_rays: 64, psf_grid: 16, fields: [0], frequencies: [30])
focus.save(out_focus)
puts focus.list(:focus)

puts
puts "== optimize: weighted white merit and the per-wavelength summary =="
optimized = doc.optimize
optimized.save(out_optimized)
puts optimized.dig("opt_results", "back_focus", "method")
puts optimized.dig("opt_results", "wavelength_summary").length

puts
puts "Outputs written to:"
puts "  #{out_paraxial}"
puts "  #{out_chief}"
puts "  #{out_psf}"
puts "  #{out_focus}"
puts "  #{out_optimized}"
