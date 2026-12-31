# `rayweave chief` — chief rays, spot statistics and pupil grids

Samples the beam for each field, determines the chief ray (spot centroid or
stop-centre), and computes spot statistics, marginal rays, ray fans and the
beam footprint. By default it also emits marginal rays and traced `results[]`,
so the output can be piped directly to `rayweave plot` (`trace` is optional).

```
rayweave chief [flags] < system.yaml
```

## Options

| Flag | Description |
|---|---|
| `--config ID` | select a config by id (multi-config mode) |
| `--all-configs` | run every active config (document order; every config when none is active) and store each position's `chief_rays` / marginal `rays` under `configs[]` |
| `--configs "id1,id2"` | run the listed configs (ids or 0-based indexes, comma-separated; implies `--all-configs`; never capped) |
| `--wl W` | reference wavelength in mm (default `0.00058756`) |
| `--wavelength-set S` | per-wavelength stats set: `design` (config table), `spectral` (document `spectrum`) or `custom` |
| `--wavelengths W1,...` | explicit per-wavelength stats list in mm (custom set; equal weights) |
| `--pass-through N` | constrain the chief ray to pass through `(0,0,0)` (centre) of surface N; overrides the YAML `pass_through.surface` |
| `--chief-ray MODE` | chief-ray definition `entrance_pupil_centre` \| `paraxial_entrance_pupil` \| `centroid` \| `vignetting_centre` (empty = `chief.chief_ray_definition`); written back into the output when given. A document with no declared pupil is prepared as a derived entrance pupil, so every definition is honoured; an unknown name exits 1 |
| `--marginal-rays` | extract marginal (max/min) rays and append them to `rays[]` (also traced into `results[]`). Default: on, except when `--ray-fan` / `--fan-plane` / `--fan-rotation` is given without an explicit `--marginal-rays` flag. Use `--marginal-rays=false` for chief-ray-only output. |
| `--clear-aperture` | trace the chief pupil grid through every surface and **write** `computed_diameter = 2 × max radial extent + 2 × clearance` on every surface except the stop. A surface without a `diameter` (fit-managed) gets its realised clear aperture, capped at `max_diameter`; a fixed surface gets a report capped at its `diameter`, and both grow and shrink to the beam. The envelope is taken over the reference and every declared/evaluated wavelength (design table, `--wavelength-set`, or `chief.wavelengths`), so an off-design beam does not get clipped. The footprint comes from `chief.BeamEnvelope`, traced with the computed aperture and cap opened on fit surfaces, so a stale report never truncates the measurement; the extent is the **surface-local** radial height (the quantity the tracer clips on, not a global `max(\|X\|,\|Y\|)` bounding box, which under-reads an off-axis footprint by up to √2), and a ray that fails later in the system still contributes the surfaces it did reach (dropping the whole ray let one undersized aperture downstream starve the envelope of every surface before it). The stop surface is skipped (it defines the beam); the reference/image surface gets a footprint report. The optimiser never writes a clear aperture, so this pass (or `vignette`) is what fills in a fit-managed surface |
| `--clearance-mm` | with `--clear-aperture`, clearance added to each side of the fitted clear diameter (mm, default 0.2) |
| `--freeze` | with `--clear-aperture`, turn fit-managed surfaces into fixed ones: `computed_diameter` becomes `diameter`, and `computed_diameter` / `max_diameter` are removed (a fixed surface's report is kept) |
| `--clear-aperture-rays` | ray count for `--clear-aperture` beam tracing (0 = use `chief.num_rays`; use a dense grid for accurate footprints) |
| `--preserve-rays` | with `--clear-aperture`, keep the existing `rays` section instead of replacing it with chief rays, and omit `chief_rays` from the output (aperture adjustment only) |
| `--ray-fan` | compute ray fan (transverse aberration) for each field (YZ + XZ planes). The pass also appends a canonical `ray-fan` entry to `analysis_results` for each analysed config. |
| `--fan-plane yz\|xz` | compute only the YZ (meridional) or XZ (sagittal) fan (implies `--ray-fan`) |
| `--fan-rotation DEG` | compute fans in planes rotated by DEG around Z (0 = XZ, 90 = YZ; implies `--ray-fan`; repeatable or space-separated: `--fan-rotation 0 45 90`) |
| `--epz Z` | entrance-pupil axial position Z (mm); switches `chief.pupil` to `entrance_pupil_position` (the stop designation is dropped; the surface and its clear diameter stay for clipping). This only rewrites the declaration: to delete the stop surface and repair the references to it, run `rayweave stop remove` |
| `--epd D` | entrance-pupil diameter (mm): sets `chief.aperture`; an `aperture_stop`'s clear diameter is solved from it. Does not change the pupil mode |
| `--fnum N` | F-number N; sets `chief.aperture.f_number` (EPD = `|paraxial EFL| / N`) |
| `--pupil-model-*` | removed; use `chief.pupil` + `chief.aperture` (or `--epz` / `--epd` / `--fnum`) |
| `--glass-dir DIR` | AGF glass catalog directory |
| `--glass-file FILE` | AGF glass catalog file (repeatable) |

`wavelength_set: spectral` samples the document `spectrum` (400–700 nm by
default) and traces the pupil grid at every sample, so a 31-line spectrum is
31× the grid cost; lower `num_rays` for interactive use. `design` uses the
config table and its weights; `custom` uses `chief.wavelengths` (or the CLI
list, with equal weights).

## Input YAML — `chief` section

```yaml
chief:
  fields:
    - angle: 10.0              # field angle (degrees)
      direction: [0, 1]        # [dx, dy] field vector (default [0, 1])
    - image_height: 17.666     # or specify by image height (mm)
      image_height_kind: real  # optional external-tool hint: paraxial | real
    - height: 10.0             # or object height (mm, finite conjugate)
      object_z: -500           #   object plane Z (default -1000)
  reference_surface: 8         # surface ID for centroid/image height
  wavelength_set: design       # per-wavelength stats: design | spectral | custom
  num_rays: 512                # pupil samples (≈ √n × √n)
  chief_ray_definition: vignetting_centre  # optional: chief-ray definition
                                           #   paraxial_entrance_pupil | entrance_pupil_centre | centroid | vignetting_centre
  grid_type: polar             # pupil grid: polar | square | hex
  dump_map: false              # output per-ray spot data (grid_points)
  wavelength: 0.00058756       # reference wavelength (mm); overridden by --wl
  pass_through:                # optional: constrain chief ray to pass
    surface: 3                 #   through a specific surface coordinate
    coordinate: [0, 0, 0]      #   (default [0, 0, 0] = surface centre)
  pupil:                       # optional: where the entrance pupil is
    mode: aperture_stop        #   aperture_stop | entrance_pupil_position
    stop_surface: 5            #   aperture_stop: stop surface (entrance pupil = its paraxial image)
  # OR
  pupil:
    mode: entrance_pupil_position
    axial_position: 12.5       #   pupil Z (mm); every field's chief ray passes
                               #   through (0,0,axial_position)
  aperture:                    # optional: the brightness specification
    entrance_pupil_diameter: 12.5   # exactly one of EPD, F-number, NA
```

The entrance-pupil position and the brightness are separate settings: `pupil`
says *where* the pupil is, `aperture` says *how large* it is. The mode is
required when `pupil` is present, and exactly one unit may be set in
`aperture`.

`fields` may also be given as `field_angles: [0, 16, 24]`. Field direction is
a unit vector in the pupil plane; the chief ray of each field lies in the plane
spanned by the field vector and the optical axis. `image_height_kind` is
optional metadata preserved from an importing tool that distinguishes the two
image-height definitions (Optiland); it does not change RayWeaver's resolution
and exporters use it to restore the source field type (default paraxial).

**Where the fields come from.** `--config ID` selects a config *and that
config's fields* — a zoom position carries its own field angles, or the constant
image heights of that position. The resolution order is: the selected config's
`fields`, then `configs[0].fields`, then the top-level `chief.fields` /
`chief.field_angles`. The surfaces come from the same config, so the analysis
always uses the field list that belongs to the system it traced. Fields given as
`image_height` are resolved to a field angle by inversion, per config.
`vignette` resolves its fields the same way.

**An unreachable `image_height` is an error, never a substitution.** The
inversion can fail: the requested height may lie beyond the field's traceable
range (the beam clips at a surface aperture or misses a surface as the angle grows), and
the traced height is not necessarily monotone or continuous — the chief ray can
switch branch, leaving a step that no angle lands on. A command that measures
the field then exits 1, naming the field, the height asked for and the closest
reachable one:

```text
rayweave[zoom]: Error: config "config0": field 1 declares image_height 4.868 mm,
which this system cannot form (the closest reachable field delivers 2.741 mm at
7.5 deg) — the traced field is not the one the document declares
```

This covers `chief`, `zoom`, `analysis psf`, `focus` and `analysis wavefront`. Commands that
*report* the field set instead of measuring it keep going and warn: `list
fields` still shows the input/computed mismatch (see
[docs/list.md](list.md)); `paraxial` uses the same prepared entrance pupil as
`chief`, so it reports the same field set rather than a second guess. The
search paths
(`optimize`, `escape`, `pso`) cannot stop mid-run either: they warn once on
stderr, keep the closest reachable angle and record every resolution in
`optimization.field_resolution` (see [docs/optimize.md](optimize.md)). Either
way an `image_height` field never silently becomes the on-axis field, which is
exactly what a spot-only merit would otherwise reward.

### Chief ray definitions

`chief.chief_ray_definition` (or `--chief-ray`) selects how each field's
object-space chief ray is constructed; a `pass_through` target takes precedence
over it.

| Definition | The chief ray passes through |
|---|---|
| `centroid` | the intensity-weighted centroid of the surviving pupil grid at the reference surface (root-solved origin; use it when the bundle centre, not the prescribed pupil, is wanted) |
| `paraxial_entrance_pupil` | the paraxial entrance-pupil centre `(0, 0, z_EP)` — the Optiland-compatible `Px=Py=0` ray (analytic, no search) |
| `entrance_pupil_centre` | the physical stop centre for a prescribed stop (legacy stop-centred definition; also tried by the vignetting-centre path) |
| `vignetting_centre` | the centre of the field's vignetting ellipse (`fields[].vignetting` decenter); without a vignetting specification it is the stop centre |

The default depends on whether the document **prescribes the pupil**:

- **A declared `chief.pupil`** (`aperture_stop` or
  `entrance_pupil_position`) — the default is `vignetting_centre`, so a field
  without a vignetting specification behaves exactly like
  `entrance_pupil_centre` while a vignetted field's chief ray follows the
  transmitted beam's centre.
- **No `chief.pupil` (a stop-free document)** — the preparation pass estimates
  the aperture plane and images it through the front group, producing a derived
  entrance pupil for the run. The default is still `vignetting_centre`, and all
  three definitions are accepted. The derived pupil is an in-memory
  preparation result, not a third pupil mode; declare `chief.pupil` when the
  document should be reproducible without the estimator.

The prescribed-pupil definitions aim the chief ray at the chosen pupil-plane
point and trace it, so `image_height` is the image of the object-space chief ray
of the prescribed pupil rather than the centre of a (possibly vignetted) bundle.

- **With `pass_through`** — the chief ray is the ray from the field that passes
  through the given coordinate on the given surface (the traditional
  "stop-centre" definition), whatever the definition says.

```sh
# Object-space chief ray of the entrance pupil (textbook construction)
rayweave chief --chief-ray entrance_pupil_centre < lens.yaml | rayweave trace
```

### Entrance pupil: position and brightness

The entrance pupil is the stop's paraxial image through the front group, or a
plane the document states outright. It has two independent properties:

- **Position** — `chief.pupil`: mode `aperture_stop` (the paraxial image of
  `stop_surface`) or mode `entrance_pupil_position` (the stated
  `axial_position`). The mode is required.
- **Brightness** — `chief.aperture`: exactly one of `entrance_pupil_diameter`,
  `f_number` (EPD = `|EFL| / N`) or `numerical_aperture`
  (EPD = `2·|EFL|·NA`). These are the infinite-conjugate values
  `paraxial_result` reports. An `aperture_stop` re-solves the stop's clear
  diameter so the delivered EPD matches the stated brightness; the YAML's
  stop diameter becomes the realised iris.

Each position source has exactly one phrase in prose:

| Source | Phrase |
|---|---|
| `aperture_stop` | the stop's paraxial image |
| `entrance_pupil_position` | the stated plane |
| no `chief.pupil` | the derived entrance pupil |

"Declared pupil" is the umbrella term for a document that states `chief.pupil`
at all (either mode); it never means one mode. `derived` is a runtime value,
not a `mode` a document may write.

A config may override either property: `configs[].pupil` states that
position's pupil (a different stop surface, or its own plane) and
`configs[].aperture` states its brightness (a zoom position may run at its own
F-number). The config override wins over `chief.pupil` / `chief.aperture`.

`--epz`, `--epd` and `--fnum` are document-wide: they replace the per-config
overrides of the property they set, so the flag cannot be silently overridden.

A document with no `chief.pupil` is prepared from the estimated aperture plane
(`DeriveEntrancePupil`): the unique fixed limiter, or the chief-ray crossing
imaged through the front group (`paraxial.EntrancePupilAtPlane`). A stated
`chief.aperture` then only sets the diameter. The derived pupil is an in-memory
preparation result, not a third pupil mode, and the document is not rewritten.
This is the retired dynamic-pupil path: the estimate is a preparation step, not
a runtime mode.

`chief`, `paraxial`, `list paraxial`, `zoom`, the optimiser, the PSF and the
constraints all read the same resolved pupil, so they cannot report different
EPDs for one document.

The CLI shorthands are `--epz Z` (switches to `entrance_pupil_position` and
drops the stop designation), `--epd D` (sets `chief.aperture`), and `--fnum N`
(sets `chief.aperture.f_number`). `--epd` and `--fnum` replace whichever unit
`chief.aperture` stated; they do not change the pupil mode (an aperture stop
keeps its stop and solves its clear diameter from the new brightness).

For an `aperture_stop` the reported entrance pupil stays the stop's paraxial
image, but the pupil grid is sampled on the stop surface's clear aperture: each
grid point is solved through the front group to cross the stop at its target
point, so grid rays pass the stop fully and only other surfaces' fixed
apertures or geometry vignette the field. An `entrance_pupil_position` (or a
derived stop-free) document keeps the entrance-pupil-plane grid.

To turn a stated entrance-pupil plane into a physical stop — solving the stop
plane whose paraxial image is the requested entrance pupil and the clear
diameter that keeps the EPD — run [`rayweave stop insert`](stop.md).
`stop insert` sets `chief.pupil` to `aperture_stop` and keeps
`chief.aperture`, so the design no longer depends on the stated plane. The
inverse, [`rayweave stop remove`](stop.md), deletes the surface, merges its air
gap and declares the plane again; `--epz` above changes only the declaration.

Flags override the corresponding YAML values (`--wl` → `chief.reference_wavelength`,
`--pass-through` → `pass_through.surface`); the effective values are written
back into the output YAML (CLI/YAML rule).

## Output

Augmented YAML with a `chief_rays[]` section, one entry per field:

- `field_angle`, `image_height` — the image point of the chief ray
- `chief_ray` — the chief ray itself (single source of chief-ray geometry;
  `rayweave trace` reads it from here)
- `entrance_pupil` — radius and centre of the resolved pupil: the stop's
  paraxial image, the derived entrance pupil, or the stated plane
- `spot_stats` — `centroid`, `rms_x`/`rms_y`/`rms_r`, min/max extent,
  `traced_rays`/`missed_rays`. These are measured on the **delivered** pupil:
  the full-aperture grid when the beam is clear enough, else a reduced grid
  laid over the surviving part of the beam (see `effective_vignetting`), so
  their traced fraction is *not* the vignetting
- `prescribed_total` / `prescribed_traced` — launched / reached counts of the
  **full-aperture** pupil grid, i.e. how much of the prescribed pupil the
  design delivers. These are the counts `zoom` reports as
  `fields[].vignetting`; on a heavily clipped field they are far below
  `spot_stats` (measured 12/74 prescribed against 73/74 delivered)
- `effective_vignetting` (only for a heavily vignetted field) — the estimated
  effective pupil as a `VignettingDef` in the same convention as
  `fields[].vignetting`; see
  [methods/chief-rays-and-spot.md](methods/chief-rays-and-spot.md)
- `grid_points` (only with `dump_map: true`) — per-ray pupil/image position,
  intensity, OPL, and the origin/direction for re-tracing. A ray that does not
  reach the reference surface carries `error_code` and `error_surface`, the
  surface whose aperture or geometry stopped it, so a clipped field can be
  diagnosed surface by surface. For an `aperture_stop` the grid is sampled on
  the stop's clear aperture and `pupil_x`/`pupil_y` are its entrance-pupil-scale
  coordinates, so a stop that has a clear diameter does not produce
  `aperture_stop` grid losses — any loss names the other surface that clipped
  or blocked the ray
- `ray_fan` (with `--ray-fan`) — meridional / sagittal / rotated fans for the
  reference wavelength; when the run evaluates more than one wavelength (the
  config's wavelength table, `chief.wavelength_set` or `--wavelengths`),
  `ray_fan.wavelengths[]` also carries each wavelength's `value` and fans so
  the aberration graphs can colour by wavelength
- `wavelengths` (when the config defines wavelengths) — per-wavelength stats:
  `value`, `label`, `weight`, `chief_height` (the chief ray's image height at
  that λ) and `spot_stats`
- `white_spot_stats` — the flux- and wavelength-weighted spot over every
  `wavelengths` entry: the common centroid and the combined RMS, which includes
  the inter-wavelength (lateral-colour) spread that each per-λ RMS about its
  own centroid cannot see. Both the per-λ and white stats are measured on
  `chief.reference_surface`; with the default `0` (object plane) they carry no
  image-plane colour information, so set it to the image/reference surface
- `lateral_color` — `reference`, `max_mm` and `rms_mm` of the chief-height
  spread relative to the reference wavelength

The top-level `rays` section carries only the extras needed for tracing
(marginal rays with `--marginal-rays`) plus the polarization, so the chief-ray
geometry is not duplicated; `trace` gathers the ray list from `chief_rays[]`
and the `rays` section. With `--preserve-rays` the existing `rays` section is
kept and `chief_rays` is omitted (aperture adjustment only).

## Multi-config runs

A zoom position carries its own surfaces, fields and design wavelengths, so
`--all-configs` (or `--configs`) runs the chief pass for each selected config
and stores the results in that config:

```yaml
configs:
  - id: wide
    surfaces: [...]
    chief_rays: [...]   # this position's fields and spot statistics
    rays:               # its marginal rays, with --marginal-rays
      polarization: [1, 0, 0, 1]
      rays: [...]
```

- `--all-configs` selects the active configs in document order (every config
  when none is active); `--configs wide,tele` selects explicitly; `--config`
  and these two are mutually exclusive.
- Each config uses its own `fields` (and its own `wavelengths` for a `design`
  set); a config that declares no fields falls back to `configs[0].fields`,
  then `chief.fields` / `chief.field_angles`, the same order the single-config
  commands use. `--wl`, `--epd` and `--epz` are document-wide; a per-config
  `pupil` / `aperture` override is cleared by the corresponding flag.
- The top-level `chief_rays[]` and `results[]` keep their single-config meaning
  and describe the **first selected config**, so `chief | plot` and
  `chief | trace | plot` both keep working unchanged. A later single-config
  command that selects another config should read `configs[<id>].chief_rays` /
  `configs[<id>].results`.
- `--fnum` is rejected with a multi-config run (each position has its own EFL);
  `--epd` / `--epz` apply the same brightness / position to every position and
  clear the per-config overrides of that property.
- With `--clear-aperture`, each position's fit-managed surfaces are sized
  from that position's own beam, which is what a zoom needs; a fixed
  `diameter` stays shared hardware.

```sh
# every zoom position, with marginal rays and fans, ready for plot
rayweave chief --all-configs --clear-aperture --marginal-rays --ray-fan \
  < zoom.yaml | rayweave plot --multi-config -o zoom.svg
```

`clean` removes the per-config `chief_rays` / `results` but keeps
`configs[].rays` (a ray definition, like the top-level `rays` section).

## Examples

```sh
# Spot diagrams + paraxial analysis
rayweave chief < lens.yaml | tee chief.yaml | rayweave paraxial

# SVG raytrace diagram (marginal rays are on by default; chief emits traced results)
rayweave chief < lens.yaml | rayweave plot -o diagram.svg

# Chief-ray-only diagram
rayweave chief --marginal-rays=false < lens.yaml | rayweave plot -o diagram.svg

# Ray fan diagram (marginal rays default off when fan is requested)
rayweave chief --ray-fan < lens.yaml | rayweave plot -o diagram.svg

# Auto-size the lens clear apertures, then draw
rayweave chief --clear-aperture --clear-aperture-rays 4000 < lens.yaml \
  | rayweave plot -o diagram.svg

# Stop-centre chief rays
rayweave chief --pass-through 5 < lens.yaml | rayweave trace

# Chief ray through the entrance-pupil centre instead of the spot centroid
rayweave chief --chief-ray entrance_pupil_centre < lens.yaml | rayweave trace

# Virtual entrance pupil at Z=12.5 mm with F/2.5
rayweave chief --epz 12.5 --fnum 2.5 < lens.yaml | rayweave paraxial

# Ray fans in three planes
rayweave chief --fan-rotation 0 45 90 < lens.yaml
```

`trace` is optional before `plot` because `chief` already emits traced `results`.
Use `trace` when you want `--details`, `--verbose`, or `--lenient`, or when
tracing ray definitions from another source.

## Method

The numerical details (pupil grids, centroid weighting, spot statistics, ray
fans, beam footprint) are described in
[methods/chief-rays-and-spot.md](methods/chief-rays-and-spot.md).

`paraxial_entrance_pupil` launches the chief ray through the paraxial
entrance-pupil centre (0, 0, zEP) rather than steering it to the physical stop
centre; use it to match Optiland's `Px=Py=0` convention. An `aperture_stop`
may also declare `stop_reference: true` when its surface is only an aiming /
aberration reference: the entrance-pupil aperture limits the bundle and the
stop surface does not clip it.
