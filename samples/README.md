# RayWeave — sample data

This directory contains sample optical system data and demo scripts for the
[RayWeave](https://github.com/hiroki/rayweaver) ray tracing toolkit.

## Source files (input data and demo scripts)

Each `<name>-input.yaml` has a concise Ruby DSL equivalent `<name>-input.rb`
that builds the same lens document with the macro builders; on normal exit the
default document is written to stdout, so `rayweave macro
samples/<name>-input.rb` prints the YAML without an explicit `puts`. Demo
macros are `samples/*-demo.rb`; they call
`Rayweave.suppress_document_output!` so their reports use stdout. The only
remaining bash script is the legacy gnuplot chart demo `asphere-demo.bash`.

| File | Description |
|---|---|
| `ai-agent-optical-design-50mm-f4-input.yaml` | Reproducible input for the paper's AI-agent case study: a 6-element air-spaced lens in a double-Gauss-like layout, adapted from `6elements-input.yaml` for 35 mm full-frame, 50 mm F/4. All six elements are singlets (no cemented doublets); the initial layout is approximately symmetric, but the independent optimization variables do not constrain symmetry. It uses 0°/10°/16°/23.4° fields, F/d/C wavelengths, and `field_alive`/`pupil_fill` guard terms. This is a derived starting design, not a from-scratch prescription. |
| `us2645157-input.yaml` | Triplet-derivative lens from US patent 2,645,157 (MIT license, ©2014 Daniel J. Reiley). Converted from a ZMX file obtained from [lens-designs.com](https://www.lens-designs.com/). The original patent data was validated against [LensForge](https://www.ripplon.com/LensForge/) trace output (`lens-designs.com/US02645157-1-Trace*.txt`) — ray positions at every surface are consistent. |
| `us2645157-degraded-input.yaml` | Degraded US2645157 triplet (curvatures distorted so every field is badly out of focus) with the **off-axis spot merit kinds** (`spot_rms_t`/`spot_rms_s`/`spot_rms_worst` on the 16° field, `spot_rms_worst`/`spot_rms_weighted`/`spot_ee_radius` on the 24° field). Input of `optimize-demo.rb`. |
| `us2645157-degraded-spotrms-input.yaml` | The same degraded triplet with the plain `spot_rms`-only merit — the "old" baseline that `optimize-demo.rb` compares the off-axis merit against. |
| `optimize-demo-input.yaml` | SK18/SF12 triplet with a declared curvature-variable `optimization` section and a `weighted_sum` / `spot_rms` merit. Kept as an input sample; no demo script reads it (`optimize-demo.rb` uses the `us2645157-degraded*-input.yaml` files). |
| `escape-demo-input.yaml` | Degraded US2645157 triplet (fit-managed surfaces: no fixed diameters) with the escape-function merit: `spot_rms` + `spot_rms_worst` per field (weights 2.0/1.0/0.5 on `spot_rms` and 0.5/0.3 on `spot_rms_worst` for 16°/24°) — a pure **spot** merit (no wavefront term). It carries an `optimization.pso` section with the same cycle budget, so the same file drives `rayweave pso` as well (no bump geometry: PSO never deforms the merit). The full off-axis set (`spot_rms_t`/`_s`/`spot_rms_weighted`/`spot_ee_radius`) collapses the escape landscape to a single basin, so it is kept out of the escape merit to preserve multiple local minima (5 found). The escape then robustly finds the well-corrected landscape (0/16/24° Strehl ~0.99/~0.11/~0.63: the 24° outer field is already ≥ 0.5). `escape-demo.rb` does not refine the extracted best minimum; it reports its per-field best-focus Strehl (`rayweave psf --best-focus`). |
| `ar-coating-input.yaml` | Single-layer MgF2 anti-reflection coating on N-SK16 glass, quarter-wave at 550 nm. |
| `dielectric-mirror-input.yaml` | 9-layer quarter-wave Bragg reflector (SiO2/TiO2) on glass, design wavelength 550 nm. |
| `glass-optimize-demo-input.yaml` | 3-lens 7-surface system with glass-model variables (nd/vd) intended for DLS optimisation. 3 fields (0°/16°/24°), 4 wavelengths (g/F/d/C). |
| `glass-color-demo-input.yaml` | The US2645157 Cooke triplet with the flint/crown glasses **swapped** (the negative element carries a crown, the positive one a flint), so the axial + lateral colour is obvious. Declares the colour merit explicitly (`longitudinal_color` + per-field `lateral_color`); the script adds the nd/vd glass variables with `--glass-variables` and pins the element powers with `--power-solve`, so a lower merit is a true glass rebalance. |
| `multi-config-zoom-input.yaml` | 3-config zoom demo. Uses `entrance_pupil_diameter` **equality** constraints (now supported), `edge_thickness` with the `back_surface` field, and vignetting constraints. |
| `multi-config-zoom-demo.rb` | Multi-config zoom under hard engineering gates: DLS with an EPD equality constraint (20 mm), a per-field vignetting floor (`VF ≥ 0.5`) and the on-axis spot-RMS merit. Prints before/after RMS + vignetting factor per config/field, EFL and EPD per config, and the ray-overlaid layouts; every config must pass all gates. |
| `simple-zoom-input.yaml` | 3-config zoom with fuzzy image-height / incident-angle constraints and `ray_paths` (render-only metadata). |
| `simple-zoom-demo.rb` | Multi-config (shared-variable) zoom optimisation: one set of shared variables plus per-config local air gaps over wide/mid/tele. Runs `optimize --verbose --log`, then reports before/after EFL and on-axis RMS per config (gate: RMS < 0.5 mm each), draws the per-config ray-overlaid layouts, draws the before/after **multi-config layouts** (`chief --all-configs | trace | plot --multi-config`: all three positions in one PNG at a shared scale, image planes aligned, each with its own rays) and checks the lens air gap never falls below 5 mm. |
| `asphere-optimize-input.yaml` | Singlet whose first surface is `asphere_polynomial`; optimizes `conic` and `a4`/`a6` coefficients (asphere variables). |
| `asphere-optimize-spherical-input.yaml` | The same singlet with **only curvature** variables (no `conic`/`a4`/`a6`) and no `pass_through` — a spherical-only optimisation input. It is a standalone variant: `asphere-optimize-demo.rb` runs its spherical stage on `asphere-optimize-input.yaml` with `--exclude-param conic,a4,a6,...` and writes `asphere-optimize-spherical-result.yaml`. |
| `asphere-demo-input.yaml` | Optimised 6-element double-Gauss (f/2.8 50 mm) whose curvatures carry **no** aspherical correction — the all-spherical baseline for `asphere-demo.rb` (and the `.bash` chart demo). |
| `6elements-input.yaml` | 6-element symmetric air-spaced starting point for a 35mm-format 50 mm f/2.8 standard lens. Its lens-data prescription was generated by an AI agent without an existing lens prescription as a seed: the agent searched curvature scales to reach EFL ≈ 50 mm, then handed the result to DLS optimisation. Other settings in the current sample (merit, constraints, multi-field/wavelength evaluation, and related configuration) were added later through interactions between the human user and the AI agent. The optimised result reaches on-axis RMS < 0.1 mm (see `6elements-optimization-demo.rb`). It also carries an `optimization.escape` section so the same file drives the escape-function demo (`escape-demo.rb --lens 6elements`); the normal `6elements-optimization-demo.rb` ignores it. When the escape demo uses `--save`, each discovered minimum is written as a document-embedded SVG (`escape-demo-6elements-min*.svg`). The escape merit is the spot merit (`spot_rms` per field, weights 2.0/1.0/1.0/0.5) plus moderate-weight off-axis spot kinds (`spot_rms_t`/`_s`/`spot_rms_worst` on 10°/16° at 0.3/0.3/0.6, `spot_rms_worst`/`spot_rms_weighted`/`spot_ee_radius` on 23° at 0.2/0.15/0.15), `lateral_color` and `opd_rms` — the full-weight off-axis set collapses the escape landscape to a single basin, but these reduced weights keep ~20 local minima while improving the edge-field (23°) spot RMS. |
| `escape-6elements-input.yaml` | v52 spot-merit 6-element demo input (stated entrance-pupil plane + diameter, 37 variables, 256 rays). Same start point as the original v14 init but with the wavefront merit family replaced by `spot_flatness`/`spot_astigmatism`, `back_focus_solve.type: spot` (num_rays 256), `vp_z` range 0..30 mm, and `max_cycles: 4`. Carries one `pupil_fill` term per field (weight 1000) in both merit modes and `min_throughput_ratio: 0.9`: the unbounded pupil-coverage term stops the search buying a smaller spot residual by clipping a field's periphery, and the threshold makes the feasible/infeasible classification match the `+-0.03` delivered-vignetting checks (see [merit-and-constraints.md §3.2](../docs/merit-and-constraints.md) and [escape.md §Infeasible basins](../docs/escape.md#infeasible-basins)). Used by `escape-demo.rb --lens 6elements`. |
| `doublegauss-ghost-input.yaml` | Ghost-ray trace sample on the optimised double-Gauss. Uses the surface-sequence encoding of Ono et al. (Optical Review 32:402-411): each ray carries an ordered surface-ID list; a direction reversal in the list means reflection. One ghost path `[0,1,2,3,4,3,2,3,4,...,14]` (reflect at surface 4, reversed refraction through surface 3, reflect at surface 2) plus a normal reference ray, and a `chief` section for re-adjusting the lens effective diameters. See `ghost-demo.rb`. |
| `ghost-demo-dbg-input.yaml` | Same system as `doublegauss-ghost-input.yaml` with the diagnostic comments expanded; `ghost-demo.rb` reads this copy for its traces and tables. |
| `vignette-demo-input.yaml` | Optimised double-Gauss whose fit-managed surfaces carry a deliberately oversized `computed_diameter` of 36 mm so the beam only fills the centre of each element. `rayweave vignette` shrinks them to the surviving-beam envelope (2× extent + clearance) with `min_glass_path: 0.5`, settling per-field vignetting; surfaces 7 (f/2.8 stop, D=17.5) and 14 (image, D=44) are fixed and never re-sized. `chief.pupil.stop_surface: 7` (the f/2.8 stop) defines the pupil; its paraxial image is the entrance pupil. |
| `run-demo.rb` | End-to-end demo script using `us2645157-input.yaml`. |
| `optimize-demo.rb` | DLS optimisation of the degraded US2645157 triplet, comparing the `spot_rms`-only merit against the off-axis spot merit kinds: per-field spot RMS before/old/new (chief), the new-merit final values from the `--log` breakdown, and PNG diagrams. |
| `psf-mtf-demo-input.yaml` | PSF/OTF/MTF demo input: the US2645157 triplet after the escape-function global optimiser **plus a DLS re-optimisation with the 16° `wavefront_astigmatism` merit (w16=14000) and the 24° spot terms at w24=0.05**. Cleaned copy — only the sections `psf` consumes (glass_catalog / configs / chief) are kept. Three fields (0/16/24 deg), reference surface 8; best-focus evaluation is the default so the aberrated off-axis fields are measured at their own focus. Reports MTF up to `psf.mtf_config.max_frequency` (200 c/mm). The 0° field is nearly diffraction-limited (Strehl ≈ 0.99, MTF50 ≈ 104 c/mm); the 16° field reaches Strehl ≈ 0.62 (MTF50 ≈ 70 c/mm); the 24° field stays at Strehl ≈ 0.59 (MTF50 ≈ 51 c/mm) — a monotone 0° > 16° > 24° profile meeting 0.9/0.6/0.5. |
| `psf-mtf-demo.rb` | PSF + OTF + MTF demo. Default lens `psf-mtf-demo-input.yaml` (0/16/24 deg): a single `rayweave psf` run (RCP+LCP, `--max-freq 200` cap, best-focus default) computes the image-plane PSF and the FFT-derived OTF/MTF per field, then prints a Strehl / FWHM / EE50 / Airy / MTF50-30-10 table (`<stem>-result.txt`), draws the vertically stacked pseudo-colour PSF maps with `graph psf` (`<stem>-psf.png`), the per-field sagittal/tangential MTF curves with `graph mtf` (`<stem>-mtf.png`), and the overlaid peak-row intensity profiles with `graph psf --psf-profile` (`<stem>-radial.png`). `--lens 6elements` (or any YAML path) switches the lens — the MTF cap keeps working via `--max-freq`, which overrides `psf.mtf_config.max_frequency` even when the chosen YAML has no `psf:` section. |
| `wavefront-demo.rb` | Wavefront analysis of the US2645157 triplet (0/16/24°, d line) in one `rayweave wavefront` pass: paraboloid fit (defocus / astigmatism / tilt), best-focus sphere, stabilized Fringe-Zernike decomposition and the statistics per field, OPD line graphs (`graph opd`, `<stem>-opd.png`) and pseudo-colour OPD maps (`graph opd-map`, `<stem>-opd-map.png`), and the **best-focus correction** (apply `--best-focus`, re-analyse, the defocus vanishes; `--defocus` also draws `<stem>-opd-map-after.png`). `--lens 6elements` switches to the 4-field 6-element lens; `--defocus D` shifts the image plane by +D mm in the Document before analysis so the correction is dramatic. `--clean` removes every artifact it generated. |
| `glass-optimize-demo.rb` | Glass-role rebalancing demo on `glass-optimize-demo-input.yaml`: one `optimize` run with a smooth `merit_schedule` from colour-only (`color_first`) to full merit (`full`) with the geometry frozen and only the two glass elements' nd/vd as variables. Reports the schedule state, glass before/after and S3/S6 glass-role gates (S3.vd < 45, S6.vd > 35), prints spot RMS before/after, and draws before/after PNG raytrace diagrams. |
| `polychromatic-4wl-input.yaml` | Four-wavelength (d/F/C/g, weights 1/1/1/0.5) polychromatic sample on a simple singlet. Carries a white spot + axial/secondary colour merit, a `wavelength_set: design` white back-focus solve, a D65 `spectrum` section (for `--wavelength-set spectral`) and one curvature variable for a short optimisation. |
| `polychromatic-demo.rb` | Four-wavelength workflow on `polychromatic-4wl-input.yaml` (override with `--lens PATH`): `paraxial --wavelength-set design` (per-λ EFL/BFL, axial colour, secondary spectrum), `chief` (per-λ chief height, white spot RMS and lateral colour), a design-weighted white PSF at the wavelength-weighted white best focus (`psf --wavelength-set design --focus-plane white`), the `focus mtf` file-vs-white plane comparison, and a short `optimize` run reporting the white back focus and per-wavelength summary. `--clean` removes its five generated YAML files. |
| `glass-color-demo.rb` | Power-preserving glass chromatic optimisation on the swapped-crown/flint triplet (`glass-color-demo-input.yaml`). `optimize --glass-variables --power-solve --power-solve-surfaces 2,4,7` auto-creates nd/vd variables for every element (the merit is left unchanged) while each element's thin-lens power is pinned by the hard solve, so a lower merit is a genuine glass rebalance rather than a de-collimation. Prints the element powers from `paraxial element_roles` before/after (they must match), the echoed `power_solve` write-back and the `opt_results` summary. `--clean` removes the generated YAML/log. |
| `glass-attraction-demo-input.yaml` | Self-contained Cooke triplet with inline 12-glass catalog, S3/S6 nd/vd variables, glass_attraction enabled. 3 fields (0/16/24 deg), g/F/d/C wavelengths. |
| `glass-attraction-demo.rb` | Base vs glass-attraction comparison. Two DLS runs (base + attraction), compares nd/vd, spot RMS, and displays `opt_results.glass_attraction` diagnostics. `--rank` also runs `glass rank --merit-cost` and reports the nearest-catalog optical-merit cost. |
| `scale-demo.rb` | Demonstrates the `scale` subcommand: resizes the 25 mm triplet to a 50 mm standard (EFL exact, f/# preserved). |
| `6elements-optimization-demo.rb` | AI-assisted design demonstration: optimises the 6-element symmetric lens with 256 rays / 500 iterations (48 variables including glass nd/vd). Reports spot RMS / EFL / f-number / distortion before and after, draws raytrace diagrams, and checks the on-axis RMS stays below 0.1 mm. |
| `asphere-optimize-demo.rb` | Asphere-optimisation demo using `asphere-optimize-input.yaml`: optimizes `conic`/`a4`/`a6` and reports the coefficients before/after in the result file. |
| `asphere-demo.rb` | Ruby macro demo: adds one asphere to an optimised all-spherical double-Gauss (`asphere-demo-input.yaml`): surface ranking, short-DLS validation, `--apply`, spot-RMS comparison, PNG diagrams and a per-case gate. Supports `--epd`/`--fno` variants by editing the surface-7 diameter in the Document and `--clean`. Gnuplot diagnostics are not in the Ruby demo. |
| `asphere-demo.bash` | Legacy gnuplot chart demo kept alongside `asphere-demo.rb` solely for the gnuplot `--chart` diagnostics (and the bash `--epd`/`--fno`/`--chart` variants); the same core demo is provided by `asphere-demo.rb`. |
| `schmidt-flattener-input.yaml` | Folded Schmidt camera: corrector plate + spherical primary + 2-element field flattener. Demonstrates the **fold model** — positive thicknesses only, the fold is carried by the primary's `decenter: [{tilt: [0, 180, 0], scope: both}]` plus a top-level `reflect: true`. Physical Z: corrector/stop at 0, primary at 800, flat sensor at 400 (EFL≈386, F/1.93, D=200). |
| `schmidt-demo.rb` | Folded-Schmidt demo: chief rays, per-field spot RMS, paraxial analysis (EFL / f/# / pupil / track), and SVG/PNG raytrace diagrams. |
| `ghost-demo.rb` | Ghost-ray demo on the optimised double-Gauss (`doublegauss-ghost-input.yaml`): re-adjusts the lens effective diameters with `chief --clear-aperture --clear-aperture-rays 1024 --preserve-rays`, traces the ghost path and a normal reference ray through the re-sized system, prints the per-surface interaction / Fresnel-intensity table with the accumulated ghost intensity, and draws an SVG diagram. |
| `vignette-demo.rb` | Physical stop + iterative vignetting / clear-diameter fit on the optimized double-Gauss with oversized computed reports (`vignette-demo-input.yaml`): `chief` (the f/2.8 stop's paraxial entrance/exit pupil) → `trace` + `plot` of the before state → `vignette` (3 passes shrinking the fit-managed clear diameters to the surviving-beam envelope and applying `min_glass_path`) → `chief --marginal-rays` + `trace` + `plot` of the settled system, plus the per-field vignetting/pupil/diameter report. |
| `escape-demo.rb` | Escape-function global-optimisation demo. Default lens: degraded US2645157 triplet (`escape-demo-input.yaml`); `--lens 6elements` runs the escape optimiser on `escape-6elements-input.yaml` (37 variables, stated entrance pupil, spot merit, 4 cycles). Lists every discovered minimum with its `features[].element_powers` fingerprint, extracts the best with `escape extract`, then **reports** the per-field best-focus PSF Strehl of that minimum (RCP+LCP, d line) as a table with an `OK`/`BELOW 0.5` flag — the demo does **not** refine, so the flag is informational: a 4-cycle spot-merit run typically reports below 0.5 at every field, and reaching the ≥ 0.5 target needs a full run (a 30-cycle escape run with this merit reports 0.76-0.84). It also draws the initial/best diagrams and the element-powers chart (`graph element-powers`), and a gate checks that the glass actually changed between minima. |

## External dependencies

The Ruby macro demo scripts (`*-demo.rb`) run with `rayweave macro SCRIPT`
(each suppresses automatic default-document output so its report uses stdout)
and depend only on the `rayweave` binary itself (built with `go build -o rayweave
./cmd/rayweave` from the repository root). No external plotting or YAML
editing tool is required: spot diagrams, aberration graphs, PSF maps, MTF
curves, OPD graphs (line and pseudo-colour maps), raytrace diagrams and the
element-powers chart are all drawn by `rayweave graph` / `rayweave plot`.
YAML/JSONL parsing, document editing and numeric comparison use the macro
runtime and the built-in `rayweave` subcommands.

The only optional external plotting tool is `gnuplot`, used solely by the
legacy `asphere-demo.bash --chart` for its diagnostic charts when available
(skipped with a message when absent); all Ruby demos and figures need none.
`yq` is optional and needed only by `asphere-demo.bash --epd` / `--fno` /
`--chart`; the Ruby demos edit Documents directly instead of using `yq`. No
Python and no other external tools are used, and every script accepts
`--clean` to delete exactly the files it generated.

## Optimisation-related notes (current syntax)

- The optimisation demos enforce 8 mm minimum center and edge thicknesses on
  glass elements whose center thickness is an optimization variable (lower
  bounds and initial thicknesses are raised to 8 mm unless already larger;
  when an upper bound was also 8 mm it is raised to 20 mm so the thickness
  variable stays free); fixed-thickness glass elements are left unchanged.
- Multiple `equality` constraints are supported (satisfiable targets converge;
  an unreachable target is reported with a WARNING instead of freezing).
- `optimization.grid_margin` is clamped to ≥ 1.0 (smaller values stall DLS).
  The solver never writes a clear aperture; omit `diameter` for a fit-managed
  surface, then run `vignette` or `chief --clear-aperture`.
- `configs[].ray_paths` is render-only metadata; the optimizer ignores it.
- `edge_thickness` constraints take the back surface via `back_surface`; when it
  is omitted the next surface in system order is used (the old
  `target`-as-back-surface usage is gone).
- Asphere variables: `conic`, `a4`/`a6`/`a8`/`a10`/`a12` (aliases
  `coefficient_0`…`coefficient_4`).
- `power` variables (element thin-lens power): the dependent back surface's
  curvature is re-solved every evaluation; the escape glass phase freezes them
  (power preservation) without `power_solve`, whose snapshot would pin a
  zero-power start's zeros forever.
- `merit_modes` require `optimization.merit_schedule`: without a schedule the
  config's (possibly absent) fixed `merit` is evaluated and the objective stays
  0, so the run chases constraints only.
- `chief --clear-aperture` writes every non-stop surface's
  `computed_diameter` = beam footprint + clearance (so it both grows and
  shrinks); `--freeze` turns the fit surfaces into fixed diameters.
- `optimize --verbose` / `--log` also emits a per-term `{"event":"breakdown"}` line.
- The `optimize` output YAML gains an `opt_results.constraints` block: the final
  measured `value` and `residual` of every active constraint (e.g. the
  `vignetting_factor` the DLS constraint enforced). The multi-config and glass
  demo gates check the optimizer-reported vignetting factor; the `chief`-based
  vignetting printed in the result files is a reference measurement with a
  different pupil-grid sampling.

## Generated files

### Output of `run-demo.rb`

| File | Description |
|---|---|
| `us2645157-chief-result.yaml` | Chief-ray computation result with pupil grid, spot statistics and ray fans. |
| `us2645157-trace-result.yaml` | Traced system with clear apertures and marginal rays. |
| `us2645157.svg` / `us2645157.png` | SVG/PNG cross-section raytrace diagram. |
| `spot-00.png` / `spot-f16.png` / `spot-f24.png` | Spot diagram per field (0°/16°/24°), drawn by `graph spot` (vertical layout, centroid and paraxial markers, scale bar). |
| `aberr-transverse.png` | Transverse ray aberration sheet (fields largest-first, meridional and sagittal panels), drawn by `graph transverse`. |
| `aberr-longitudinal.png` | Longitudinal aberration sheet (spherical, astigmatic field curves, distortion; portrait panels), drawn by `graph longitudinal`. |

### Output of `psf-mtf-demo.rb`

| File | Description |
|---|---|
| `psf-mtf-demo-result.yaml` | Pipeline document with `psf_results[]` summaries and `output_file` paths to the full grids/curves. |
| `psf-mtf-demo-result.txt` | Strehl / FWHM / EE50 / Airy / MTF50-30-10 table. |
| `psf-mtf-demo_<i>.csv` / `psf-mtf-demo_<i>.yaml` | Per-field intensity map CSV and full PSF/MTF YAML grid (index-suffixed). |
| `psf-mtf-demo-psf.png` | Vertically stacked pseudo-colour PSF maps, largest field at the top, drawn by `graph psf`. |
| `psf-mtf-demo-mtf.png` | Per-field sagittal (solid) / tangential (dashed) MTF curves, drawn by `graph mtf`. |
| `psf-mtf-demo-radial.png` | Overlaid 1D PSF intensity profiles along each result's peak row, drawn by `graph psf --psf-profile`. |

With `--lens 6elements` (or another lens path) the same files use the stem
`psf-mtf-demo-6elements` (or `psf-mtf-demo` for an explicit path).

### Output of `optimize-demo.rb`

| File | Description |
|---|---|
| `optimize-demo-old.yaml` | Optimised system with the `spot_rms`-only merit (baseline). |
| `optimize-demo-new.yaml` | Optimised system with the off-axis spot merit kinds. |
| `optimize-demo-old.log` / `optimize-demo-new.log` | DLS logs; the new one ends with the per-term `{"event":"breakdown"}` for the new merit. |
| `optimize-demo-result.txt` | Per-field spot RMS before / old / new (chief measurement, same sampling), the new-merit final values (RMS_T/S/worst, weighted RMS, EE80), and the on-axis threshold check. |
| `optimize-demo-init.png` / `-old.png` / `-new.png` | Raytrace diagrams of the degraded start and the two optima. |

### Output of `6elements-optimization-demo.rb`

| File | Description |
|---|---|
| `6elements-result.yaml` | Optimised 6-element symmetric lens system YAML. |
| `6elements-vignette.yaml` | Optimised system after `vignette` settles per-field vignetting and records the beam footprint. |
| `6elements-log.jsonl` | Per-iteration log plus `{"event":"breakdown"}` merit decomposition (256 rays × 500 iters). |
| `6elements-optimization-result.txt` | Spot RMS, EFL, f-number, and distortion before/after, plus threshold check (on-axis < 0.1 mm). |
| `6elements-init.png` | Raytrace diagram before optimisation. |
| `6elements-opt.png` | Raytrace diagram after optimisation. |

### Output of `glass-optimize-demo.rb`

| File | Description |
|---|---|
| `glass-optimize-result.yaml` | Optimised system YAML (glass nd/vd updated; geometry frozen). |
| `glass-optimize-log.jsonl` | Per-iteration optimisation log (merit, status, variable deltas, `weights` schedule events). |
| `glass-optimize-stderr.txt` | Optimizer stderr (verbose progress/events). |
| `glass-optimize-demo-result.txt` | Spot RMS before/after table, interpreter notes and gate results. |
| `glass-optimize-init.png` / `glass-optimize-opt.png` | PNG raytrace diagrams before/after optimisation (`plot`). |

### Output of `asphere-optimize-demo.rb`

| File | Description |
|---|---|
| `asphere-optimize-result.yaml` | Optimised system YAML (asphere coefficients, curvatures). |
| `asphere-optimize-log.jsonl` | Per-iteration optimisation log (merit, status) plus a `{"event":"breakdown"}` line with the per-term merit contributions. |
| `asphere-optimize-spherical-result.yaml` / `asphere-optimize-spherical-log.jsonl` | Stage-1 spherical-only optimisation result and log (curvatures only, asphere coefficients excluded). |
| `asphere-optimize-demo-result.txt` | Two-stage comparison: asphere coefficients (before / spherical-opt / asphere-opt), spot RMS and OPD RMS (before / spherical / asphere), and threshold check. |
| `asphere-optimize-init.png` | Raytrace diagram before optimisation. |
| `asphere-optimize-spherical.png` | Raytrace diagram after the spherical-only stage. |
| `asphere-optimize-opt.png` | Raytrace diagram after the aspheric stage. |

### Output of `scale-demo.rb`

| File | Description |
|---|---|
| `us2645157-scaled50.yaml` | The 25 mm triplet uniformly scaled to EFL = 50 mm. |
| `us2645157-scaled50.svg` | Raytrace diagram of the scaled system. |
| `scale-demo-result.txt` | EFL / f-number before and after scaling. |

### Output of `schmidt-demo.rb`

| File | Description |
|---|---|
| `schmidt-chief-result.yaml` | Chief-ray computation with pupil grid and per-field spot statistics. |
| `schmidt-trace-result.yaml` | Traced rays with per-field spot RMS. |
| `schmidt-demo-result.txt` | Per-field spot RMS and paraxial summary. |
| `schmidt.svg` / `schmidt.png` | Folded-layout raytrace diagram (beam to primary at 800, back to sensor at 400). |

### Output of `glass-attraction-demo.rb`

| File | Description |
|---|---|
| `glass-attraction-base-result.yaml` / `glass-attraction-attr-result.yaml` | Optimised system for the base (zero-weight attraction) and attraction runs. |
| `glass-attraction-base-log.jsonl` / `glass-attraction-attr-log.jsonl` | Per-iteration optimisation logs of the two runs. |
| `glass-attraction-base-stderr.txt` / `glass-attraction-attr-stderr.txt` | Optimizer stderr (verbose progress) of the two runs. |
| `glass-attraction-demo-result.txt` | nd/vd, nearest catalog glass and spot RMS comparison, diagnostics and gate results. |
| `glass-attraction-init.png` / `-base.png` / `-attr.png` | Raytrace diagrams of the initial, base and attraction systems. |
| `--rank` in addition: `glass-attraction-base-rank.yaml` / `glass-attraction-attr-rank.yaml` (+ `-rank-stderr.txt`) | `glass rank --merit-cost` output and stderr for the two results. |

### Output of `glass-color-demo.rb`

| File | Description |
|---|---|
| `glass-color-after.yaml` | Optimised system with the power-preserving glass variables applied. |
| `glass-color-log.jsonl` | Per-iteration optimisation log. |

### Output of `ghost-demo.rb`

| File | Description |
|---|---|
| `ghost-demo-dbg-trace-result.yaml` | System with re-adjusted effective diameters plus the traced rays: the ghost path and the normal reference path, with per-surface interaction, direction, OPL and Fresnel intensity. |
| `ghost-demo-dbg-result.txt` | Per-surface trace table for both rays, ghost relative intensity (product of the two Fresnel reflectances), and cumulative intensity. |
| `ghost-demo-dbg.svg` | Raytrace diagram of the re-sized lens showing the ghost ray doubling back through surface 3. |

## Run the demos

The Ruby demo scripts are location-independent: run them from the repo root,
from `cd samples`, or from a copied directory (the `*-input.yaml` data files
must live next to the script). Output files are always written next to the
script. Invoke them with `rayweave macro SCRIPT [ARGS...]`; the macro host
launches its own `rayweave` executable for child commands.

```sh
# Basic raytrace and demo (from the repo root)
./rayweave trace < samples/us2645157-input.yaml
./rayweave macro samples/run-demo.rb

# Also works from inside samples/ using ../rayweave
cd samples && ../rayweave macro run-demo.rb

# Glass optimisation demo (runs DLS, generates PNG diagrams and a gate report)
./rayweave macro samples/glass-optimize-demo.rb

# Optimise demo: old (spot_rms-only) vs new (off-axis spot merit kinds)
./rayweave macro samples/optimize-demo.rb

# Folded Schmidt demo (chief + trace + paraxial + diagrams)
./rayweave macro samples/schmidt-demo.rb

# Ghost-ray demo on the optimised double-Gauss (trace + intensity table + SVG)
./rayweave macro samples/ghost-demo.rb

# Legacy gnuplot chart demo (the only remaining .bash script)
bash samples/asphere-demo.bash --chart
```

## What `run-demo.rb` does

1. **Chief ray computation** — `rayweave chief --ray-fan` finds the chief ray (spot centroid), a hexagonal pupil grid and the meridional/sagittal ray fans for each field (0°, 16°, 24°). Result saved as `us2645157-chief-result.yaml`.

2. **Spot diagrams** — `rayweave graph spot --fields <i>` draws one PNG per field (0°/16°/24°) from the chief result.

3. **Aberration graphs** — `rayweave graph transverse` and `rayweave graph longitudinal` draw the transverse (meridional/sagittal) and longitudinal (spherical, field curves, distortion) sheets from the same chief result.

4. **Ray-path traces** — `rayweave trace` shows intersection coordinates at every surface in a Markdown table, both on the original YAML and on the chief-result YAML.

5. **Paraxial analysis** — `rayweave paraxial` computes first-order properties (EFL, principal points, f/#, entrance/exit pupils) with and without chief-ray data.

6. **SVG raytrace diagram** — `rayweave chief --clear-aperture --marginal-rays` determines clear apertures from the pupil grid and adds marginal rays; `rayweave trace` traces them; `rayweave plot` draws the SVG and PNG.

7. **TMM coating analysis** — `rayweave tmm` computes reflectance/transmittance for the AR coating and the dielectric mirror via the transfer-matrix method.

## What `optimize-demo.rb` does

1. **Two DLS optimisations** — `rayweave optimize` runs on the degraded triplet
   twice: once with the `spot_rms`-only merit (`us2645157-degraded-spotrms-input.yaml`,
   the "old" baseline) and once with the off-axis spot merit kinds
   (`us2645157-degraded-input.yaml`, the "new" merit). Logs are saved as
   `optimize-demo-old.log` / `optimize-demo-new.log`.

2. **Per-field spot RMS comparison** — `rayweave chief` re-measures the
   geometric RMS spot radius per field (0/16/24°) on the degraded start, the old
   optimum and the new optimum (same pupil-grid sampling), and writes
   `optimize-demo-result.txt` with the before/old/new table and the old→new
   improvement.

3. **New-merit breakdown** — the new run's `breakdown` event is read via
   `rayweave query --jsonl`, giving the final values of `spot_rms_t`/`spot_rms_s`/
   `spot_rms_worst` (16°), `spot_rms_worst`/`spot_rms_weighted`/`spot_ee_radius`
   (24°) at the optimum.

4. **PNG diagrams** — `chief --clear-aperture --ray-fan | chief --marginal-rays
   | trace | plot` draws the degraded start, the old optimum and the new optimum.

## What `glass-optimize-demo.rb` does

1. **DLS optimisation** — `rayweave optimize` runs one damped least-squares pass on `glass-optimize-demo-input.yaml` with the geometry frozen and only the two glass elements' nd/vd as variables. The `optimization.merit_schedule` starts in the colour-only `color_first` mode and blends to `full` (spot RMS + colour) as the colour errors collapse. Log saved as `glass-optimize-log.jsonl`.

2. **Results summary** — Prints the schedule state (active mode, mode changes, final weights), the glass nd/vd before/after on surfaces 3 and 6, and the per-field spot RMS before/after table; gates check S3 crown/flint role, S6 crown role, on-axis RMS improvement and that the run ended in `full` mode.

3. **PNG raytrace diagrams** — Two PNG diagrams (`init` and `opt`) generated via `chief --clear-aperture | chief --marginal-rays | trace | plot`.

The PNG diagrams are written even when a gate fails; the script then still exits 1 to report the failed gate.

## Notes

- All units are millimetres (thicknesses, radii, coordinates, wavelengths).
- Surface 0 (object plane) is implicit.
- In `us2645157-input.yaml` the stop is on surface 5. ZEMAX DIAM values are semi-diameters; the YAML stores full diameters.
- The glass optimisation demo starts with the flint and crown glasses swapped on surfaces 3 and 6 (SK18 on the negative element, SF12 on the positive) to demonstrate DLS convergence.
- Ghost paths are expressed as explicit surface-ID sequences in `rays[].path` (and `chief.fields[].path`): a direction reversal in the sequence means reflection at that surface, a continuous ascent/descent means refraction. Backward (reversed-direction) refraction through a surface uses the physically correct incident/emergent media; path-encoded reflections at lens surfaces report the Fresnel reflectance (ideal `intensity = 1.0` is reserved for fold-mirror surfaces).