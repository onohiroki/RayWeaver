# `rayweave vignette` — vignetting and clear-diameter fit

The `vignette` subcommand iteratively settles per-field vignetting and the
**clear diameter of every surface without a fixed `diameter`** using the
**prescribed pupil** (the stop's paraxial image, a stated entrance-pupil
plane, or the derived pupil). A stop-free document is prepared as a derived
entrance pupil before the pass: the estimator locates the aperture plane and
images it through the front group, so the fit is not self-referential. A
surface that declares a `diameter` is fixed hardware: it limits the beam and is
never resized (the fit writes a bounded `computed_diameter` report for it).

```
rayweave vignette [--iterations 3] [--clearance-mm 0.2]
                  [--freeze] [--wl 0.00058756] [--config ID]
                  [--glass-dir DIR] < system.yaml
```

It reads standard system YAML, writes pipeline-compatible YAML with updated
`configs[].surfaces[].computed_diameter`, `chief_rays[]`, `rays[]` (marginal
rays) and a `vignetting_result:` report:

```
rayweave vignette < lens.yaml | rayweave trace | rayweave plot -o out.png
```

`vignette` emits ray definitions (not traced `results[]`), so `trace` is needed
before `plot` here (unlike `chief | plot`, where `chief` already emits traced
results).

## Options

| Flag | Description |
|---|---|
| `--iterations N` | number of diameter/pupil passes (default 3) |
| `--clearance-mm M` | clearance added to each side of the fitted clear diameter (mm, default 0.2) |
| `--freeze` | turn fit-managed surfaces into fixed ones: `computed_diameter` becomes `diameter`, and `computed_diameter` / `max_diameter` are removed |
| `--wl λ` | reference wavelength for grid ray tracing (default 587.56 nm) |
| `--config ID` | select config by id (multi-config mode); without it every config is analysed and diameters are sized to the union envelope |
| `--glass-dir DIR` | AGF glass catalog directory |
| `--glass-file FILE` | AGF glass catalog file (repeatable) |

Diameter fitting envelopes **every declared config wavelength** and, when the
document carries a `spectrum`, its 10 nm samples. The per-field vignetting
report stays at the `--wl` reference wavelength, so the settled diameters cover
the F/C/g (or continuous) beams while the table remains the design reference.

## Input YAML — `vignette` section (optional)

Every setting can be given under a top-level `vignette:` section (also valid as
a computation setting under the CLI/YAML rules; the flags override, and the
effective flag-won values are written back into the output section):

```yaml
vignette:
  iterations: 3           # number of diameter/pupil passes
  clearance_mm: 0.2       # clearance per side of the fitted clear diameter (mm)
  wavelength: 0.00058756  # reference wavelength (mm)
```

## Input

The system must carry a `chief` section providing the fields (`fields` or
`field_angles`) plus the grid parameters (`num_rays`, `grid_type`,
`reference_surface`). `--config ID` selects one config; without it every config
is analysed (so a zoom lens is sized to the union of all positions). Each config
supplies its own `fields` first, exactly as `chief` does, so a zoom position is
analysed with its own field list. When the pupil is an `aperture_stop`, the
reported entrance pupil is the stop's paraxial image, shared by every field,
and the pupil grid is sampled on the stop's own clear aperture (`StopGrid`):
each grid ray is solved through the front group to cross the stop at its grid
point, so the stop itself does not clip the grid and losses are attributed to
other surfaces' fixed apertures, computed apertures, frames, misses or TIR. An
`entrance_pupil_position` document keeps the stated-plane grid. A stop-free
document is prepared as a derived entrance pupil (the aperture plane imaged
through the front group); **there is no implicit aperture stop**.

```yaml
chief:
  fields:
    - {angle: 0}
    - {angle: 14}
  reference_surface: 9

configs:
  - surfaces:
      - {id: 1, type: sphere, curvature: 0.02, thickness: 6.0,
         material: {key: N-BK7}}                    # fit-managed: no diameter
      - {id: 7, type: sphere, curvature: 0.0, thickness: 2.0,
         material: AIR, diameter: 15.8}              # fixed limiter
      # ...
```

- A surface **without** `diameter` is fit-managed: each pass writes its
  `computed_diameter` from the beam envelope.
- A fit-managed surface may carry `max_diameter: D`: the fit stops at `D` and
  the beam beyond it is vignetted (the deliberate mechanical-envelope case). A
  capped surface is reported like any other fitted diameter.
- A surface with `diameter: D` is fixed hardware; rays exceeding it are
  vignetted. Its `computed_diameter` is a report capped at `D` (the beam it
  actually passes). The `aperture_stop` surface is never fitted (a physical
  stop aperture is a design input).

## Behaviour

Each pass re-traces every field's pupil grid against the **current** apertures
and takes two measurements:

1. **Envelope (for fitting)** — the full beam of every field, measured with the
   computed aperture and cap opened on fit surfaces so the surfaces being fitted
   never clip their own measurement (fixed apertures and the stop stay closed:
   a ray blocked there is not part of the delivered beam further on). The envelope is `chief.BeamEnvelope`, the same **surface-local**
   measurement (the quantity the tracer clips on) that `chief --clear-aperture`
   uses, and a ray that fails later still contributes the surfaces it did
   reach. Each fit-managed surface gets `2 × max extent + 2 × clearance_mm`
   over the union of all fields' envelopes, capped by its `max_diameter` when
   one is set; a fixed surface gets a report capped at its `diameter`.
2. **Vignetting (for the report)** — the surviving fraction of each field's
   grid. Rays are dropped when they exceed a fixed-surface aperture or fall
   outside the bounding envelope. In
   addition `prescribed_vignetting` reports the full prescribed-pupil survival
   (hex lattice, no declared ellipse) — the number `zoom`, `chief` and the
   optimizer's `vignetting_factor` constraint use — so the two definitions can
   be compared.

The off-axis comparison frame is the plane perpendicular to **each field's own
chief ray** through its entrance pupil, not a plane perpendicular to the optical
axis: field 0's marginal-ray envelope casts the reference circle, and each
off-axis bundle must fit inside it as seen along its chief ray.

The envelope is then **re-centred on that field's own chief ray** before the
comparison. Pupil aberration translates an off-axis bundle laterally without
cutting it, so comparing raw meridional heights against field 0's envelope in
field 0's frame reported every off-axis ray as vignetted; the reported
`bound_lower` / `bound_upper` carry the same shift.

The loop runs until the fitted diameters stop changing or `--iterations` passes
are used up (default 3). The final pass re-derives the per-field marginal rays
(`Yplus` / `Yminus`) against the settled diameters under the **report** policy
(a computed aperture clips here).

A field declared by `image_height` that the system cannot form at any angle is
**left out of the solve** (it would be measured at the closest reachable angle,
i.e. a different field) and reported on stderr; the remaining fields still get
fitted. `chief` and `zoom` treat the same situation as a hard error instead,
because they measure the field.

### Clipping diagnostics

The final report pass accounts for every lost grid ray. When a field lost at
least one ray, `vignette` writes one line per such field to stderr naming the
cause, the surface and, for an aperture clip, the effective diameter and worst
signed margin:

```text
rayweave[vignette]: config "config0": field 1 (10°): 250/262 survive, 12 lost — surface 3 (fixed, Ø12.0 mm) ×12, worst margin -0.4901 mm
rayweave[vignette]: config "config0": field 2 (16°): 244/262 survive, 18 lost — surface 3 (fixed, Ø12.0 mm) ×14, worst margin -0.5448 mm; miss at surface 4 ×4
```

A field with no lost rays prints nothing. Causes are `aperture` (labelled
`stop`, `fixed`, `computed` or `max`, with the enforced diameter and the most
negative `margin`), `frame` (the off-axis envelope cut), `miss`, `tir` and
`other`. The same breakdown is written to `vignetting_result.fields[].clipping`
(see [Output](#output)); the stderr line and the YAML entries come from the
same measurement.

## Output

```yaml
vignetting_result:
  iterations: 3
  stop_surface: 7                      # set when the input had one
  diameters:
    - {surface_id: 1, before: 36, after: 22.54226692364057}
    - {surface_id: 2, before: 36, after: 21.37808521496089}
    # ... only fit-managed surfaces (no fixed diameter)
  fields:
    - config: wide             # present when more than one config is analysed
      field_index: 0
      angle_deg: 0
      vignetting: 1.0                  # surviving fraction of the grid
      grid_total: 261
      grid_surviving: 261
      entrance_pupil_z: 11.942597095   # stop's paraxial entrance image (same for every field)
      exit_pupil_z: -10.6054675884     # image-side chief-ray crossing (omitted when unreliable)
      bound_lower: -6.79067084459      # field 0's envelope at this field's pupil plane,
                                       # re-centred on this field's chief ray
      bound_upper: 6.79067084459
      marginal_y_lower: 6.79067084459  # this field's +Y/−Y marginal-ray heights there
      marginal_y_upper: -6.79067084459
      clipping:                        # omitted when no grid ray was lost
        - {cause: aperture, surface_id: 3, aperture_kind: fixed,
           effective_diameter: 12.0, count: 9, worst_margin: -0.101}
        - {cause: frame, count: 3}
    - field_index: 1
      angle_deg: 10
      vignetting: 1.0
      # ...
```

Per-field fields:

| Field | Meaning |
|---|---|
| `config` | config id (present when more than one config is analysed) |
| `vignetting` | surviving fraction of the pupil grid (1.0 = no vignetting), including the fixed-aperture and crossing-frame cuts |
| `prescribed_vignetting` | survival of the full prescribed pupil (hex, no declared ellipse): the `zoom` / `chief` / `vignetting_factor` definition |
| `grid_total` / `grid_surviving` | grid points before / after the cuts |
| `entrance_pupil_z` | entrance pupil Z (the stop's paraxial image; the same for every field, absent when ill-conditioned) |
| `exit_pupil_z` | exit pupil Z from the image-side chief-ray crossing (omitted when unreliable) |
| `bound_lower` / `bound_upper` | field 0's marginal-ray envelope at this field's entrance-pupil plane, re-centred on this field's chief ray |
| `marginal_y_lower` / `marginal_y_upper` | this field's marginal-ray heights there (within the bounds ⇒ not additionally vignetted) |
| `clipping` | lost grid rays broken down by cause (`aperture`, `frame`, `miss`, `tir`, `other`), sorted by `count` descending and omitted when none were lost. An aperture entry carries `surface_id`, `aperture_kind` (`stop`/`fixed`/`computed`/`max`), `effective_diameter` and the most negative `worst_margin` [mm]; a `miss`/`tir` entry names `surface_id`. An `aperture_stop` grid samples the stop clear aperture, so a stop with a positive fixed diameter does not produce `aperture_kind: stop` entries |

`diameters[]` lists each fit-managed surface's `before`/`after`
`computed_diameter`.

In addition the output carries:

- updated `configs[].surfaces[].computed_diameter`,
- `chief_rays[]` with the settled per-field chief rays, entrance/exit pupils and
  spot statistics — a field clipped below the grid's 25% survival threshold also
  carries `effective_vignetting`, its estimated effective pupil (see
  [chief-rays-and-spot.md](methods/chief-rays-and-spot.md)),
- `rays[]` with the per-field marginal rays (`marginal_f<N>_Yplus` /
  `marginal_f<N>_Yminus`) plus the polarization, ready for `trace` / `plot`.

When more than one config is analysed, every config carries its own
`configs[].rays` and `configs[].chief_rays`; the top-level `rays[]` /
`chief_rays[]` repeat the first config's. That lets one document draw every
config and every field angle in a single stacked SVG:

```sh
rayweave vignette < lens.yaml | rayweave trace \
  | rayweave plot --multi-config -o zoom.svg
```

Each panel reads its own config's rays, so a zoom position is traced with its
own surfaces rather than the first config's.

## Pipelines

```sh
rayweave vignette --iterations 3 < lens.yaml \
  | rayweave trace | rayweave plot -o lens.png

rayweave vignette < lens.yaml | rayweave paraxial
```

`--freeze` turns the fitted apertures into hardware before piping, so the next
command sees fixed diameters:

```sh
rayweave vignette --freeze < lens.yaml | rayweave optimize > opt.yaml
```

See `samples/vignette-demo.rb` (double-Gauss, physical stop 7) and the
`vignette` step of `samples/6elements-optimization-demo.rb` for end-to-end
demos.

## Notes

- Use `chief --clear-aperture` for a **one-shot** fit (iterated to settle, no
  delivery report); `vignette` is the iterative settling tool.
  Both use `chief.BeamEnvelope` for the measurement, so the diameters they
  settle agree.
- The stop (`role: "stop"`) is inert metadata; the pupil is defined by
  `chief.pupil` (or the derived entrance pupil), and the clear apertures by the
  presence of `diameter` on each surface.
- The optimiser never writes a clear aperture. A fit surface's
  `computed_diameter` is ignored during the solve (only `max_diameter` clips),
  so run `vignette` (or `chief --clear-aperture`) after the solve, then
  `--freeze` if the result is the hardware.
- The entrance-pupil preparation and the interplay of the pupil with fixed
  surfaces are described in
  [chief-rays-and-spot.md](methods/chief-rays-and-spot.md).

## Known rough edges

`diameter` is hardware and `computed_diameter` is a report, but the two share
one `max_diameter` cap and one surface list, so a delivery report must say which
one it clipped on. The optimizer's warning names a `max_diameter` cap; a
fixed-diameter deficit is a user prescription and is reported as a beam-clearance
warning. The design history and the reasons for the split are in
[aperture-redesign.md](aperture-redesign.md).
