# `rayweave analysis psf` — point-spread function via direct vector Huygens integration

The `analysis psf` subcommand computes the point-spread function (PSF) on a **fixed flat
image plane** for each field and wavelength. It performs per-field polarized ray
tracing, samples the resulting wavefront on a reference surface (triangulated
for non-uniform area weights), and integrates it with a **direct vector Huygens
integral** — no FFT. The numerical method is described in
[methods/psf.md](methods/psf.md).

To compare the PSF (or its MTF) across image-plane conventions — the file
plane, the single all-field best focus, and each field's best focus — use the
`focus` command family (`focus psf` / `focus mtf`); see
[focus.md](focus.md). The base `analysis psf` command stays the single-plane
measurement.

```
rayweave analysis psf [--ref-surface N] [--psf-grid 64] [--psf-width W]
             [--num-rays 400] [--fields I1,I2,...] [--wavelengths W1,...]
             [--polarization S] [--best-focus] [--converge-check BOOL]
             [--converge-tol T] [--max-freq N] [--yaml FILE] [--csv FILE] < system.yaml
```

It reads standard system YAML (a `chief` section is required for the stop
surface and the fallback fields),
and writes pipeline-compatible YAML with a lightweight canonical `analysis_results` psf entry
appended. The full intensity grids are written to `--yaml` / `--csv` files so
the pipeline stream stays small.

## Pipeline

```
per-field polarized ray tracing → non-uniform wavefront samples (Delaunay-
triangulated reference surface) → vector Huygens integral → PSF(x,y)
```

No FFT and no flat-pupil assumption: each field's pupil is generated with the
same entrance-pupil preparation / explicit-stop logic as `chief`, the wavefront is sampled on
the actual (curved, possibly vignetted) reference surface, and every image-plane
point is evaluated by directly coherently summing the secondary wavelets. This
remains robust for fisheye and other strongly non-paraxial systems where a
single flat exit pupil would break down.

## Options

| Flag | Description |
|---|---|
| `--ref-surface N` | reference surface ID for wavefront sampling (default: the last optical surface, i.e. the surface before the image plane) |
| `--psf-grid N` | image-plane pixels per side (default 64) |
| `--psf-width W` | evaluation half-width in mm (default: auto from the Airy disk and the geometric spot) |
| `--num-rays N` | pupil grid rays (default 400 monochromatic, 1600 polychromatic ≈ 40×40 polar) |
| `--fields I1,I2,...` | field indices to compute (default: all fields of the selected configuration) |
| `--wavelengths W1,...` | wavelengths in mm (default: selected config wavelengths, else reference wavelength) |
| `--wavelength-set S` | use a resolved set instead: `design` (config wavelengths with their weights), `spectral` (document `spectrum`) or `custom` |
| `--polarization S` | input polarization: `RCP` (default) \| `LCP` \| `X` \| `Y` \| `RCP+LCP` (unpolarised average) |
| `--spectral S` | polychromatic ("white") PSF: `D65` (default when given) \| `FLAT` (YAML `psf.spectral_curve`; without it the PSF is monochromatic at the selected wavelengths) |
| `--psf-workers N` | parallel workers for the Huygens integral and wavefront tracing (default: GOMAXPROCS; YAML `psf.huygens_workers`) |
| `--max-freq N` | MTF frequency cap in cycles/mm (default: `psf.mtf_config.max_frequency`, else the Nyquist) |
| `--mtf-spectral S` | SPD weighting for the polychromatic MTF: `D65` (default when given) \| `FLAT` (YAML `psf.mtf_config.spectral_curve`, independent of `--spectral`) |
| `--mtf-combination S` | how wavelengths are combined for the MTF: `intensity` (default) \| `otf` (YAML `psf.mtf_config.combination_method`; recorded and written back — with an MTF spectral curve set the polychromatic MTF is always the complex-OTF average, see [methods/psf.md §5.4](methods/psf.md)) |
| `--best-focus` | evaluate each field at its **best-focus image plane**: the plane shift maximizing the coherent PSF peak (the plane of greatest peak-ratio Strehl, seeded by the geometric spot-RMS focus) is applied per field before the Huygens integral, removing field-curvature defocus |
| `--focus-plane ''\|all\|white` | evaluate at a common plane instead of the input one: `all` moves the image plane to the **single all-field best focus** (reference wavelength; the plane a saved `escape`/`optimize` minimum carries); `white` uses the **wavelength-weighted white best focus** (`objective: wavefront`, see [methods/polychromatic.md](methods/polychromatic.md)). The applied shift is reported on stderr so the pipeline document on stdout stays clean. Empty (default) keeps the input plane. Action flag — no `psf:` counterpart, nothing is written back |
| `--converge-check BOOL` | label sampling convergence by re-evaluating each result at a higher ray count (**on by default**; use `--converge-check false` to disable) |
| `--converge-tol T` | relative Strehl change threshold for convergence (default 0.10) |
| `--yaml FILE` | write full structured data to FILE, one index-suffixed file per result (`FILE_0.yaml`, `FILE_1.yaml`, …) |
| `--csv FILE` | write an `x,y,intensity` CSV map to FILE, one index-suffixed file per result |
| `--config ID` | select config by id (multi-config mode) |
| `--glass-dir DIR` | AGF glass catalog directory |
| `--glass-file FILE` | AGF glass catalog file (repeatable) |

`--wavelength-set design` makes the PSF polychromatic with the config table's
weights (the result's `spectral_curve` is `DESIGN`); `--spectral` keeps the
physical SPD weighting. The two are mutually exclusive (an explicit
`--spectral` cannot be combined with `--wavelength-set design`). They are
independent of `psf.mtf_config.spectral_curve`.

Flags override the corresponding `psf:` YAML values, and the effective
(flag-won) values are written back into the output's `psf:` section;
`--glass-dir` is written back into `glass_catalog.directory` (CLI/YAML rule,
`psf` is the reference implementation).

## Polarization

The ray tracer accepts an arbitrary Jones vector. The default input is
**right-handed circular** (RCP, `(1, i)/√2`), which avoids biasing toward a
specific linear direction and is the natural reference case for
rotationally-symmetric systems.

| Value | Meaning |
|---|---|
| `RCP` | right circular `(1, i)/√2` — the default |
| `LCP` | left circular `(1, −i)/√2` |
| `X` | x-linear `(1, 0)` |
| `Y` | y-linear `(0, 1)` |
| `RCP+LCP` | compute both and average the intensities incoherently — the polarization-independent (unpolarised) PSF `½(h_RCP + h_LCP)` |

`RCP+LCP` averages **intensities**, never complex amplitudes, so no spurious
interference is introduced. The propagation at every surface applies the Fresnel
amplitudes to the s/p components of the field (with coating transmission), so
oblique-incidence and large-field polarization effects are included.

## Input

The system must carry a `chief` section so the stop surface (and the fallback
fields) are known. The analysed fields come from the `--config`-selected
position, then `configs[0].fields`, then the top-level `chief.fields` /
`chief.field_angles` — the same resolution order as `chief` and `vignette`
(see [chief.md](chief.md)), so the fields always belong to the position whose
surfaces are analysed. Without an `aperture_stop`, each field's pupil is the
prepared entrance pupil (the stated plane, or the **derived** one — the
estimated aperture plane imaged through the front group), the same convention
as `chief`.

```yaml
chief:
  fields:
    - {angle: 0}
    - {angle: 24, direction: [0, 1]}
  wavelengths: [0.00058756, 0.00048613]   # optional
```

Optional configuration is supplied in a `psf:` section. All fields are optional;
unset values keep the defaults, and flags override them.

```yaml
psf:
  reference_surface: 7        # wavefront sampling surface (default: last optical surface)
  grid_size: 128              # image-plane pixels per side
  half_width: 0.02            # evaluation half-width mm (0 = auto)
  num_rays: 900               # pupil grid rays
  huygens_workers: 8          # parallel workers (0 = GOMAXPROCS)
  fields: [0, 1]              # field indices (default: all)
  wavelengths: [0.00058756]   # mm (default: selected config wavelengths)
  polarization: "RCP+LCP"     # RCP | LCP | X | Y | RCP+LCP
  spectral_curve: D65         # polychromatic ("white") PSF: D65 | FLAT (absent = monochromatic)
  best_focus: false           # per-field best-focus image plane (default: fixed plane)
  converge_check: true        # label sampling convergence (default: on)
  converge_tol: 0.10          # relative Strehl change threshold (default 0.10)
  mtf_config:
    max_frequency: 200        # cycles/mm (0/absent = Nyquist)
    spectral_curve: D65       # MTF polychromatic weighting, independent of spectral_curve
    combination_method: intensity   # intensity (default) | otf
```

## Output

The pipeline YAML appends an `analysis_results` psf entry, one row per
(field, wavelength, polarization):

```yaml
analysis_results:
  - id: psf
    kind: psf
    psf_results:
      - field_index: 0
        field_angle: 0
        wavelength: 0.00058756
        polarization: RCP
        strehl_ratio: 0.958
        best_focus_shift_mm: 0.0   # only with --best-focus
        fwhm_x: 0.00408
        fwhm_y: 0.00408
        centroid_x: 2.5e-07
        centroid_y: -1.5e-06
        peak_value: 0.0175
        peak_x: -0.00030
        peak_y: 0.00030
        encircled_energy_50: 0.00214
        airy_radius: 0.00485
        grid_size: 64
        resolution: 0.000606
        total_rays: 400
        valid_rays: 400
        vignetted: 0
        converged: true             # sampling-convergence label (only when converge_check is on)
        strehl_rel_change: 0.021   # relative Strehl change vs the higher-ray-count re-check
        check_rays: 600           # higher ray count used for the convergence re-check
        output_file: psf_0.yaml     # only when --yaml was given
```

| Field | Meaning |
|---|---|
| `strehl_ratio` | peak intensity of the actual PSF divided by the peak of the diffraction-limited PSF computed from the **same** samples (a converging sphere to the window centre). A perfect system gives 1.0. |
| `best_focus_shift_mm` | with `--best-focus`: the image-plane shift applied to this field (the coherent-peak-maximizing plane) before the Huygens integral; the sign is the plane displacement, so `+` means the best focus lies **beyond** the fixed plane |
| `fwhm_x` / `fwhm_y` | full width at half maximum through the peak, sub-pixel interpolated |
| `centroid_x` / `centroid_y` | intensity-weighted centroid of the sampled PSF |
| `peak_value` / `peak_x` / `peak_y` | peak of the intensity-normalised grid (Σ I·Δx·Δy = 1) |
| `encircled_energy_50` | radius enclosing 50 % of the energy, from the centroid |
| `airy_radius` | `0.61·λ/NA` with the image-space NA from the reference-surface footprint as seen from the focus |
| `total_rays` / `valid_rays` / `vignetted` | pupil grid rays, those reaching the reference surface, and those clipped by apertures |
| `converged` / `strehl_rel_change` / `check_rays` | sampling-convergence report (only when `converge_check` is on): the result is re-evaluated at `check_rays` = 1.5× the ray count and `strehl_rel_change` is the relative Strehl change; `converged` is true when it is below `converge_tol` (0.10). Strongly aberrated / speckle off-axis PSFs stay `converged: false` until `--num-rays` is raised. Costs ~1.5× the run time. |
| `output_file` | path of the full `--yaml` data file for this result |

### `--yaml` full structured data

One file per result, referenced by `output_file`. Contains the grid geometry
(`nx, ny, x0, y0, dx, dy`), the row-major `intensity` array, the complex field
components `ex_real/imag, ey_real/imag, ez_real/imag`, an `encircled_energy`
radius/fraction curve, the `wavefront` best-fit-sphere `rms_opd` / `pv_opd`, and
`samples` counts.

### `--csv` map

One file per result with an `x,y,intensity` header and **a blank line between
rows** (one scan line per blank-line-separated block).

## Pipelines

```sh
# PSF for every field at the default wavelength, RCP
rayweave analysis psf < lens.yaml

# All fields, unpolarised average, full data to files
rayweave analysis psf --polarization RCP+LCP --yaml psf.yaml --csv psf.csv < lens.yaml

# A single field, finer sampling for a reliable off-axis Strehl
rayweave analysis psf --fields 2 --num-rays 1600 --psf-grid 128 < lens.yaml

# Best-focus PSF (removes field-curvature defocus; comparable with wavefront)
rayweave analysis psf --best-focus < lens.yaml

# Draw the PSF grids (full --yaml files) as vertically stacked pseudo-colour maps
rayweave analysis psf --yaml psf.yaml < lens.yaml | rayweave graph psf -o psf.png

# Overlay the 1D intensity profiles along each PSF's peak row
rayweave analysis psf --yaml psf.yaml < lens.yaml | rayweave graph analysis psf --psf-profile -o psf-profiles.png

# Best-focus via the input YAML section (equivalent)
rayweave analysis psf < psf-bestfocus.yaml

# Pipe from chief (the chief_rays output is ignored; the grid is re-derived)
rayweave chief < lens.yaml | rayweave analysis psf > psf-summary.yaml
```

## Notes

- A `chief` section with fields is required; without one the command exits with
  an error.
- The default reference surface is the **last optical surface**. Sampling the
  wavefront there and propagating to the fixed image plane means field curvature
  and defocus appear naturally in the PSF (they are not refocused away).
- An evaluated MTF frequency above the PSF grid's representable range is
  **out of range**: it is omitted from `evaluated` (and reads as `NaN` in
  `focus mtf` tables) and a warning on stderr names the grid limit. It is never
  silently clamped to the last (near-cutoff) sample, which made a coarse or
  defocused grid look like a plausible tiny MTF at the requested frequency.
  Raise `--psf-grid` / `--num-rays` or use a lower frequency.
- `--best-focus` (or `psf.best_focus`) instead propagates each field to its
  best-focus plane: the shift that **maximizes the coherent PSF peak** (the plane
  of greatest peak-ratio Strehl, found by a coarse scan of the vector Huygens
  sum around a geometric spot-RMS seed) is applied per field before the Huygens
  integral, removing field-curvature defocus. Use it when the fixed-plane Strehl
  is dominated by focus — the result then measures wavefront quality directly
  and is comparable with the `analysis wavefront` command's best-focus `rms`/`strehl`
  (the two agree; the wavefront result's `best_focus.per_field[].shift_mm` carries
  the same magnitude with the opposite sign). The on-axis field of a field-curved
  system typically gains the most (e.g. the Schmidt flat-field example:
  fixed-plane Strehl 0.04–0.08 → best-focus 0.04–0.096 across the field). The
  objective is the coherent peak rather than the geometric spot RMS because the
  two diverge for strongly aberrated (astigmatic) fields — the spot-RMS minimum
  can sit at a plane with a *lower* Strehl than the fixed plane, whereas the
  coherent-peak plane is by construction the Strehl maximum.
- The evaluation window is centred on the geometric spot centroid and sized to
  cover both the diffraction core and the geometric spot. Set `--psf-width` to
  override. When the geometric spot dominates the window (fast or aberrated
  systems), the grid is **auto-enlarged** so the pixel pitch stays ≤ Airy
  radius/2: the peak-ratio Strehl is only meaningful when the ideal
  (diffraction-limited) reference core is resolved — an under-resolved core
  would make Strehl unreliable and can exceed 1. The effective grid size is
  reported in `analysis_results[].psf_results[].grid_size`.
- For strongly aberrated fields the PSF is a coherent speckle pattern whose peak
  (and therefore Strehl) is sensitive to the pupil sampling; increase
  `--num-rays` for stable off-axis metrics. Near-diffraction-limited
  monochromatic systems are stable at the default 400 rays; polychromatic
  PSF/MTF defaults to 1600 rays for the common multi-wavelength grid.
- The wavefront `rms_opd`/`pv_opd` are referenced to the best-fit sphere
  (piston + tilt + defocus removed), the standard wavefront-aberration
  definition.
- Absolute intensities are not calibrated (no photometric scale); the PSF is
  energy-normalised over the sampled window.
