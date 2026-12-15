# `rayweave zoom` — per-config summary

Reads every active configuration of a multi-config (zoom) document and reports
one row per position: that position's first order, the image height each field
reaches, its spot RMS and the surviving fraction of its pupil grid. Read-only —
it sizes no diameter and evaluates no merit — so a zoom can be read in one step
instead of looping `paraxial` and `chief` per position by hand.

```
rayweave zoom [--wl MM] [--num-rays N] [--config ID] [--glass-dir DIR] < system.yaml
```

## Options

| Flag | Description |
|---|---|
| `--wl MM` | reference wavelength in mm for the first-order trace and the grids (default: `chief.reference_wavelength`, else `0.00058756`); written back into `chief.reference_wavelength` |
| `--num-rays N` | pupil-grid rays per field (default: `chief.num_rays`, else 64); written back into `chief.num_rays` when given |
| `--config ID` | summarise only this config (a selector, not a setting — nothing is written back) |
| `--glass-dir DIR` | AGF glass catalog directory |
| `--glass-file FILE` | AGF glass catalog file (repeatable) |

## Input

Standard system YAML (`glass_catalog` + `configs[].surfaces`). Surfaces live
under `configs[]`, so at least one config is required. Optional:

```yaml
chief:
  reference_surface: 16     # the image plane the spot and image height use
  pupil:
    mode: aperture_stop     # aperture_stop | entrance_pupil_position
    stop_surface: 1         # omit only for a prepared stop-free document
  aperture:                 # optional: document-wide brightness
    entrance_pupil_diameter: 10.0
  reference_wavelength: 0.00058756
  num_rays: 64
  grid_type: polar          # polar | hex | square

configs:
  - id: wide
    surfaces: [...]
    pupil:                  # optional: this position's pupil position
      mode: aperture_stop   #   aperture_stop | entrance_pupil_position
      stop_surface: 1
    aperture:               # optional: this position's brightness
      f_number: 2.8
```

Only **active** configs are summarised; each config's own `fields` and
`wavelengths` drive its row, so a position's image-height fields are resolved
against that position's surfaces (not another position's).

## Output

Augmented YAML with a `zoom_summary:` section:

```yaml
zoom_summary:
  reference_wavelength: 0.00058756
  num_rays: 64
  configs:
    - id: config0
      active: true
      focal_length: 28.004556        # paraxial EFL of that config
      entrance_pupil_diameter: 7.0
      image_space_f_number: 4.0007   # working f/#
      inf_conj_image_space_f_number: 4.0007
      total_track: 110.067           # first surface → image plane (mm)
      image_plane_z: 110.067         # reference-surface vertex Z, document frame
      min_rim_gap: 0.62              # tightest element-to-element rim clearance
      min_rim_gap_surface: 6         # rear surface of the pair's front element
      min_edge_thickness: 1.84       # tightest glass edge at the clear-aperture rim
      min_edge_thickness_surface: 3  # the element's front surface
      color:                         # when the config declares wavelengths
        reference: 0.00058756
        axial_color:
          - {value: 0.00048613, label: F, shift_mm: -0.12}
        secondary_spectrum_mm: 0.03
        white_focal_length: 28.01
        white_back_focal: 63.72
      fields:
        - field_index: 0
          angle_deg: 0.0
          image_height: 0.0
          spot_rms: 2.5573           # mm at the reference surface
          white_spot_rms: 2.60       # weighted over the config wavelengths
          lateral_color: {reference: 0.00058756, max_mm: 0.0, rms_mm: 0.0}
          vignetting: 1.0            # surviving / launched grid rays
          grid_total: 64
          grid_surviving: 64
```

| Field | Meaning |
|---|---|
| `focal_length`, `entrance_pupil_diameter`, `image_space_f_number`, `inf_conj_image_space_f_number`, `total_track` | the values `paraxial_result` reports for that config's surfaces |
| `image_plane_z` | the `reference_surface` vertex Z in the document frame — the same position `psf` / `focus` treat as the image plane |
| `min_rim_gap`, `min_rim_gap_surface` | the tightest axial air clearance between adjacent elements at their shared clear-aperture rim (the `rim_gap` constraint measure), and the **rear surface of the pair's front element** — the air surface the gap starts at, which is the id a `rim_gap` constraint names. A zoom whose positions share one element needs this positive at every position; the vertex thickness alone does not show it. |
| `min_edge_thickness`, `min_edge_thickness_surface` | the tightest glass edge of the config's elements at their own clear-aperture rim (the `edge_thickness` measure, taken at `max(declared/computed rim, EPD/2)` so a prescribed pupil wider than the element is included), and that element's front surface. `seed` measures the same number on the lens it writes, warns below `gates.edge.min`, and records it on the candidate; a saved start can therefore be checked here. |
| `fields[].angle_deg`, `image_height` | the field's angle and the chief ray's image-plane height (mm) |
| `fields[].spot_rms` | RMS spot radius at the reference surface (mm), over the grid rays that reached it — the same statistic as `chief_rays[].spot_stats.rms_r` |
| `color` | the config's `paraxial_result.color`: axial colour, secondary spectrum and weighted white EFL/BFL, when it declares wavelengths |
| `fields[].white_spot_rms` | wavelength-weighted spot RMS about the common centroid (mm) |
| `fields[].lateral_color` | chief-ray height spread over the config wavelengths (max/rms) |
| `fields[].vignetting`, `grid_surviving` / `grid_total` | the fraction of the **prescribed** (full-aperture) pupil grid that survives an aperture clip or the glass-path (edge-thickness) check — `chief_rays[].prescribed_traced` / `prescribed_total` |

`vignetting` is measured on the config's surfaces as they are in the document:
nothing is sized. It is the full prescribed pupil (hex lattice, margin 1.0, no
declared `fields[].vignetting` ellipse) — the same number the optimizer's
`vignetting_factor` constraint, its `field_alive` / `pupil_fill` guards and
`vignette`'s `prescribed_vignetting` report. Compare it with `vignette`, which
also fits the clear diameter of surfaces without a fixed one, and with
`optimize`'s end-of-solve
warnings, which report the two ways this fraction is lost (a collapsed field, a
clipped fixed clear aperture).

It is **not** the traced fraction of `chief_rays[].spot_stats`. That statistic
is measured on the *delivered* pupil: when the beam is clipped below 25 % of the
grid, chief follows the surviving part of the beam with a reduced grid (and
reports it as `effective_vignetting`), so its own survival is near 1 by
construction — a field delivering a sixth of its prescribed pupil read 0.99
that way. `fields[].spot_rms` comes from that same delivered grid, so it
describes the image the design actually forms, while `vignetting` says how much
of the pupil got there.

A field declared by `image_height` is solved to a field angle per config before
the row is built. When the config's surfaces cannot form that image height the
summary would otherwise describe a different field than the document declares,
so `zoom` exits 1 and names the field, the height asked for and the closest
reachable one (see [docs/chief.md](chief.md), *Where the fields come from*):

```text
rayweave[zoom]: Error: config "config0": field 1 declares image_height 4.868 mm,
which this system cannot form (the closest reachable field delivers 2.741 mm at
7.5 deg) — the traced field is not the one the document declares
```

## Examples

```sh
rayweave zoom < zoom.yaml

# One line per zoom position
rayweave zoom < zoom.yaml \
  | rayweave query --each 'zoom_summary.configs[]:id,focal_length,image_plane_z'

# Every field of the long position: angle, image height, spot, vignetting
rayweave zoom --config config2 < zoom.yaml \
  | rayweave query --each 'zoom_summary.configs[0].fields[]:angle_deg,image_height,spot_rms,vignetting'

# Quick longitudinal colour check per position (F vs C line)
rayweave zoom --wl 0.00048613 < zoom.yaml > f.yaml
rayweave zoom --wl 0.00065627 < zoom.yaml > c.yaml
```

## Method

The first order comes from the same paraxial trace as
[paraxial.md](paraxial.md) ([methods/paraxial.md](methods/paraxial.md)); the
per-field columns come from the same chief-ray grid as [chief.md](chief.md)
([methods/chief-rays-and-spot.md](methods/chief-rays-and-spot.md)). Passing the
config's own chief pass into the paraxial trace is what lets a stop-free
position (prepared as a derived entrance pupil) report an entrance-pupil
diameter instead of an empty first order.
