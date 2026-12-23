# `rayweave graph` — aberration, MTF, PSF, OPD and element-powers graphs

Draws a graph sheet as SVG (default) or PNG from data in the document (spot
diagrams, transverse ray fans, longitudinal aberration) or from the
`psf --yaml` files its MTF / PSF panels name. Missing legacy data is an error
unless `--compute` is given; then `graph` runs the canonical analysis that
produces it (`chief`, optionally `chief --ray-fan`, `spot`, `psf` or
`wavefront`) and keeps the computed section in the output document. The
explicit flag keeps rendering separate from optical computation while preserving
a one-step convenience path.

```
rayweave graph <kind> [options] < input.yaml
```

`<kind>` is required:

| Kind | Data source | Picture |
|---|---|---|
| `spot` | `spot_result` (or computed automatically) | one square panel per field; every wavelength overlaid around a common centroid, with the Gaussian paraxial image point marked |
| `transverse` | `chief_rays[].ray_fan` | meridional `EY` and sagittal `EX` against the normalized pupil, in µm |
| `longitudinal` | `chief_rays[].ray_fan` | three-panel sheet: spherical aberration (y = pupil height, x = focus), astigmatic field curves (y = image height/angle, x = focus) and distortion (x = %) |
| `mtf` | PSF grid files named by the latest `analysis_results` kind `psf` (or legacy `psf_results`, or `--mtf-file`) | sagittal solid, tangential dashed; frequency or field-angle axis |
| `psf` | PSF grid files named by the latest `analysis_results` kind `psf` (or legacy `psf_results`, or `--psf-file`) | vertically stacked square pseudo-colour PSF maps with a colour bar |
| `opd` | wavefront map files named by the latest `analysis_results` kind `wavefront` (or legacy `wavefront_result`) | residual OPD line graphs: meridional (Y slice) and sagittal (X slice) against normalized pupil, like transverse |
| `opd-map` | same wavefront maps | vertically stacked square pseudo-colour OPD maps with a diverging blue-white-red colour bar |
| `element-powers` | `global_result` features, `seed_result.candidates`, or `seed_candidates` (existing data only; no computation) | element-power fingerprints offset from each candidate's log10-merit baseline |
| `distortion` | `analysis_results` (kind `distortion`, from `analysis distortion`) | optical distortion vs field, with max and TV note |
| `field-curvature` | `analysis_results` (kind `field-curvature`) | tangential, sagittal and best focus vs field |
| `color` | `analysis_results` (kind `color`) | axial focus shift vs wavelength and lateral colour vs field |
| `relative-illumination` | `analysis_results` (kind `relative-illumination`) | relative illumination vs field per wavelength |
| `encircled-energy` | `analysis_results` (kind `encircled-energy`) | EE50/EE80/EE90 radii vs field |
| `seidel` | `analysis_results` (kind `seidel`) | per-surface Seidel contributions |
| `spot` | `analysis_results` (kind `spot`), else `spot_result` | spot panels |
| `transverse` / `longitudinal` | `analysis_results` (kind `ray-fan`), else `chief_rays[].ray_fan` | ray fan / aberration sheet |
| `sheet` | canonical `spot` + `ray-fan` results, else legacy `spot_result` + `chief_rays` | A4 layout of the three sections |


## Output and automatic computation

- **Without `-o`**: stdout is an SVG with the input document embedded in a
  `<metadata>` block.
- **With `-o file.svg|.png`**: the file receives the drawing and stdout receives
  the pipeline YAML, so the command still works inside a pipe.
- If the document lacks legacy data a graph needs, the command exits 1 and
  names the data source. With `--compute`, it computes it at that time when the
  document has the inputs the analysis needs: `spot` for `spot`,
  `chief --ray-fan` for `transverse`/`longitudinal`, `psf` for `mtf` / `psf`
  when no usable `--mtf-file` / `--psf-file` / `psf_results[].output_file`
  exists, or `wavefront` for `opd` / `opd-map` when no usable
  `--wavefront-file` / `wavefront_result.fields[].output_file` exists. The
  computed `spot_result` is kept in the output document.
- When `graph` computes chief or spot data, the computed document is what
  stdout carries with `-o` and what the stdout SVG embeds, so a later stage
  (or a re-read of the SVG) sees the chief rays / fan / grid / spot points the
  graph used.
- Explicit data always wins: an existing `chief_rays` grid/fan is reused, and
  `--mtf-file` or readable `psf_results[].output_file` files are reused instead
  of recomputing MTF.
- Automatic MTF, PSF and OPD computation is in memory: it uses the document's
  `psf:` / `wavefront:` settings (400 rays, 64 grid and a 200 cycles/mm cap
  when unset) and does not add `psf_results` / `wavefront_result` to the
  output document. Run `psf --yaml` or `wavefront --yaml` if you need the full
  curves / grids stored as files.

## Window preview

`--window` opens a native GoGPU window showing the same graph or A4 sheet as
the SVG output. The graph is drawn directly from the `internal/graph` model
(shared painter with the SVG/PNG exporters) onto the live gg vector context,
so resizing the window redraws text and lines at the new window/DPI resolution
instead of stretching a bitmap. The window preserves the aspect ratio, closes
with the window button or `Esc`, and is unavailable on headless hosts (error).

The normal pipeline output is unchanged: `-o` writes the file and stdout YAML,
without `-o` stdout carries the SVG. Stdout is then closed immediately (EOF)
before the window opens, so downstream stages do not wait for the window; the
process stays alive until the window is closed. A warning is written to stderr
with the normal command prefix (`rayweave[graph <kind>]:`), so in a pipeline
with several `--window` commands the prefix identifies which command owns the
window.

```sh
rayweave graph spot --window < result.yaml
rayweave graph transverse --window -o fan.svg < result.yaml | next-command
```

## Data and rendering

The graph data is built in `internal/graph` as a resolution-independent model
(panels, axes, series, points, references). Drawing is separate:
`internal/graph/ggrender` replays the model through the **gogpu/gg** recording
system. SVG is written by `gg-svg`; PNG is rasterized by gg's software raster
backend; `--window` draws the same painter directly onto a live gg vector
context (with a fit transform and HiDPI resize redraws). All three outputs
share the same scene and painter, so they cannot drift apart.

Every stdout SVG carries the input document in a `<metadata>` block; a file SVG
carries it when `--embed-document` is given, exactly like `plot`, so a graph can
be fed back into the pipeline:

```sh
cat result.yaml | rayweave graph transverse > fan.svg
rayweave paraxial < fan.svg
```

As with plot SVGs, the embedded document can contain file paths (for example
`glass_catalog.directory` or `psf_results[].output_file`) and `notes`; treat the
SVG like the source document when sharing it.

## Options

| Flag | Description |
|---|---|
| `-o, --output file.svg\|.png` | output file; stdout then carries the pipeline YAML (without `-o`, stdout is the embedded SVG) |
| `--config ID` | select a config by id |
| `--fields "0,1"` | field indexes to draw (default: all; duplicates dropped, original numbering kept) |
| `--result ID` | `analysis_results` id to draw for result-backed graphs (default: latest matching kind and config) |
| `--compute` | compute missing legacy chief/spot/PSF/wavefront data when the graph needs it (default: error instead) |
| `--field-samples N` | field angles to sample for `graph longitudinal` (default 11; `N >= 11` forces N samples) |
| `--y-axis auto\|image-height\|field-angle` | vertical axis of the longitudinal field panels (default `auto`: image height when available, else field angle) |
| `--mtf-file FILE` | reuse a `psf --yaml` file for `graph mtf` (repeatable; default: existing `psf_results[].output_file`, else compute) |
| `--psf-file FILE` | reuse a `psf --yaml` file for `graph psf` (repeatable; default: existing `psf_results[].output_file`, else compute) |
| `--psf-profile` | with `graph psf`, draw 1D peak-row intensity profiles instead of the 2D pseudo-colour maps |
| `--wavefront-file FILE` | reuse a `wavefront --yaml` file for `graph opd` / `graph opd-map` (repeatable; default: existing `wavefront_result.fields[].output_file`, else compute) |
| `--powers-limit N` | maximum element-powers series to plot for `graph element-powers` (default 20; `0` = all; best N by merit/score are kept) |
| `--mtf-x-axis frequency\|field-angle` | MTF horizontal axis (default `frequency`) |
| `--mtf-field-axis auto\|image-height\|field-angle` | field coordinate for `--mtf-x-axis field-angle` (default `auto`: image height when available) |
| `--frequencies "10,20"` | spatial frequencies in cycles/mm for the field-angle mode (default 10; repeatable/comma-separated) |
| `--width 1100` | canvas width in pixels (minimum 480); `graph sheet` defaults to 1400 and follows the A4 landscape ratio |
| `--scale 1` | PNG pixel scale (2 = retina; ignored for SVG) |
| `--embed-document` | embed the input document in a file SVG (stdout SVG always embeds it) |
| `--window` | open a native GoGPU window showing the same vector drawing as the SVG output, then wait until the window is closed (or `Esc` is pressed). The normal `-o`/stdout output is still written first; stdout is closed immediately afterwards so pipelines receive EOF without waiting for the window. Not written back to YAML and not exposed to MCP. |

## Spot diagrams

Uses the `spot_result` section written by [`spot`](spot.md). If it is missing,
`graph spot` computes the per-field, per-wavelength grids itself (the result is
added to the output document). All wavelengths are overlaid in distinct
colours; the legend names each wavelength.

The panel origin is one common centroid:

1. if `spot_result.weights_specified` is true, the weight-mean of the
   per-wavelength centroids;
2. otherwise the reference wavelength's centroid;
3. otherwise the d-line centroid (587.56 nm or label `d` / `d-line`);
4. otherwise the first wavelength's centroid.

Fields are stacked vertically, one square panel per row, ordered from the
largest image height at the top down to the field centre (0° / axial) at the
bottom (e.g. Field 3, Field 2, Field 1); a stored result without `image_height`
falls back to the paraxial image point, then to the absolute field angle.

Wavelengths are painted short-to-long, with the reference wavelength drawn
last (front): overlapping points show the reference on top, then the longer
wavelengths over the shorter ones.

Points are shown in µm relative to that origin. The **centroid** is marked with
solid vertical/horizontal crosshairs. The **Gaussian ideal image point** is
marked with light-grey dotted crosshairs: angle and image-height fields use
`EFL × tan(solved angle)`, finite object-height fields use
`magnification × object_height`. When the stored result carries
`stop_chief_image`, the **chief ray through the current aperture-stop centre**
is marked with thin solid light-grey crosshairs (independent of the
document's `chief_ray_definition`). The background is a set of light-grey
concentric circles (no square grid); the Airy disk remains a dashed reference
circle. Each panel has numeric x/y ticks and a labelled µm scale bar; every
field panel shares one x/y range and scale bar so spot sizes can be compared
across fields.

```sh
rayweave spot < lens.yaml | rayweave graph spot -o spot.svg
rayweave spot --wavelength-set design --fields 1 < lens.yaml | rayweave graph spot -o field1.png
rayweave graph spot < lens.yaml > spot.svg   # computes spot_result when absent
```

## PSF maps

`graph psf` draws the point-spread functions
as a vertical stack of square panels, like spot diagrams:

- one square panel per PSF result (field × wavelength/spectral curve ×
  polarization), stacked in one column;
- fields are ordered like spot diagrams: largest image height at the top down
  to the field centre at the bottom, falling back to absolute field angle when
  no chief image height is available; within one field, shorter wavelengths
  come first;
- each panel is a pseudo-colour map (a fixed black/violet → orange → pale
  yellow ramp), normalised to that panel's own peak intensity;
- the header carries a colour bar labelled `normalized intensity` (0..1);
- all map panels share one spatial axis range (shared µm-per-pixel scale), so
  field-to-field PSF sizes compare directly; the colour normalisation stays
  per panel;
- axes are `x / y` in µm relative to the grid centre, with the panel note
  giving the wavelength (or spectral curve), polarization and Strehl ratio.

The full intensity grids come from `psf --yaml` files: `--psf-file` when given,
else the readable files named by `psf_results[].output_file`. When no usable
file exists, `graph psf` computes the PSF with `psf` in memory (honouring the
document's `psf:` settings) and keeps the grids out of the output document.

```sh
rayweave psf --yaml psf.yaml < lens.yaml | rayweave graph psf -o psf.png
rayweave graph psf --psf-file psf-0.yaml --psf-file psf-1.yaml < result.yaml
rayweave graph psf < lens.yaml > psf.svg   # computes the grids when absent
```

`graph psf --psf-profile` replaces the maps with a 1D overlay chart: for each
PSF result it takes the horizontal grid row through that result's intensity
peak and plots intensity against `x` relative to the grid centre in µm. All
results are overlaid in one wide panel, one line per PSF result (the legend
names field, wavelength or spectral curve and non-RCP polarization); the
intensity is the PSF grid's normalised-energy intensity, so peak heights stay
comparable between fields. It reads the same `--psf-file` / `psf_results`
grids (or computes them in memory when absent).

## OPD graphs

The wavefront stage (`wavefront --yaml` / `wavefront_result.fields[].output_file`)
provides the residual OPD map on the reference surface (OPL minus the best-fit
sphere; NaN outside the sampled pupil hull). The OPD graphs show that residual
in **waves** of each field's wavelength (RESIDUAL / λ), in two styles:

- **`graph opd`** — line graphs like
  `graph transverse`: for each field, a meridional panel (vertical Y slice
  through the pupil centre) and a sagittal panel (horizontal X slice), against
  the normalized pupil coordinate (-1..1), two columns; fields are ordered
  largest field angle first. All line panels share one OPD Y scale (waves);
  panel notes give wavelength, Strehl, RMS, peak |OPD| in waves.
- **`graph opd-map`** — pseudo-colour
  maps like `graph psf`: one square panel per wavefront result stacked
  vertically (largest image height or field angle at the top, field centre at
  the bottom). Uses a diverging blue-white-red palette centred on zero OPD,
  normalized per panel to its peak |OPD|; the colour bar is labelled
  `OPD / panel max` from -1 to 1 (blue negative, white zero, red positive).
  Coordinates are `x / y` in mm relative to the map centre with equal x/y
  units; all map panels share one spatial axis range (mm) and cells outside
  the sampled pupil are left white. Panel notes give the
  wavelength, polarization, Strehl, RMS, PV and peak |OPD| in waves.

Wavefront map files are read from `wavefront --yaml`: `--wavefront-file` when
given, else the readable files named by
`wavefront_result.fields[].output_file`. When none is available the graph
computes the wavefront with `wavefront` in memory (honouring the document's
`wavefront:` settings).

```sh
rayweave chief < lens.yaml | rayweave wavefront --yaml wf.yaml \
  | rayweave graph opd -o opd.png
rayweave graph opd-map --wavefront-file wf_0.yaml --wavefront-file wf_1.yaml < result.yaml
rayweave graph opd < lens.yaml > opd.svg   # computes the wavefront when absent
```

## Transverse ray aberration

Uses `chief --ray-fan` data (runs it when missing). The meridional fan is `EY` and the sagittal fan is
`EX` against the pupil coordinate normalized by the largest traced fan height,
so a vignetted fan still spans -1..1. Units are µm; the largest `|EY|`/`|EX|` is
printed in the panel header. Meridional and sagittal share one colour; when the
chief ray fan carries multiple wavelengths (`ray_fan.wavelengths[]`), each
wavelength is drawn as its own curve in the shared wavelength palette. Rotated
fans (`chief --fan-rotation`) are drawn with the error projected on their scan
direction.

Each field gets its own meridional panel and its own sagittal panel (two
columns), and the fields are ordered top to bottom from the largest absolute
field angle down (e.g. Field 3, Field 2, Field 1). All transverse panels share
one Y scale (µm) so fan amplitudes can be compared directly; panel notes keep
each panel's own maximum.

```sh
rayweave chief --ray-fan < lens.yaml | rayweave graph transverse -o fan.svg
```

## Longitudinal aberration

Uses `chief --ray-fan` data (runs it when missing). The sheet has the classic three panels, with the
aberration on the horizontal axis:

| Panel | Vertical axis | Horizontal axis |
|---|---|---|
| Spherical aberration | normalized pupil height, 0..1 | focus (mm), relative to the axial fan focus |
| Astigmatic field curves | image height (mm), or field angle (deg) when no image height is available | focus (mm), relative to the axial focus |
| Distortion | image height or field angle | distortion (%) |

The focus of a fan is the median of its direction-based longitudinal aberration:
the Z distance from the reference surface to where each ray crosses the chief
ray, with the chief direction interpolated at the pupil centre. This is the
quantity that remains meaningful for off-axis fields (the raw `LONG` is an
axis-crossing distance). Tangential is solid and sagittal dashed; the spherical
panel uses the axial field (the smallest |field angle|).

Distortion uses the **paraxial chief-ray height at the current image plane**:
`y_parax = C·tanθ`, where `C` is the paraxial image-plane height per unit tanθ
of the chief ray passing through the current aperture-stop centre, computed
from the config surfaces (panel note `paraxial chief`). This removes the
constant defocus offset that an `EFL·tanθ` reference produces when the image
plane is slightly off paraxial focus, so the curve stays smooth and zero at
the axis. Without a stop/surfaces it falls back to `paraxial_result`'s EFL,
then to the largest field defining zero distortion.

Each of the three panels is drawn taller than wide (portrait aspect). The
spherical-aberration and astigmatic-field panels share one focus X scale (mm);
distortion keeps its own `%` axis. For a multi-wavelength chief fan
(`ray_fan.wavelengths[]`), every wavelength gets its own colour in all three
panels; tangential stays solid and sagittal dashed.

The fan data comes from `chief_rays[].ray_fan`: the reference wavelength's
fans plus `ray_fan.wavelengths[]` when `chief` evaluated multiple wavelengths.

### Field sampling

The longitudinal sheet samples field angles whenever the input carries fewer
than 11 fields, on **both** axes (image height and field angle):

- **one field** (the centre): no field curve and no distortion are drawn; the
  spherical panel still is;
- **fewer than 11 fields**: `graph` traces 11 equally spaced angles from 0 to
  the maximum (both the centre and the maximum included) and draws those
  results; the sampled rays stay in memory and do not rewrite the document's
  fields. With the image-height axis the sampled angles' chief image heights
  become the vertical coordinates;
- **11 or more fields**: the document's fields are used as supplied;
- `--field-samples N` forces N angles (N >= 11) even when the document already
  has 11 or more.

`--y-axis image-height|field-angle` selects the vertical coordinate; it no
longer disables sampling.

```sh
rayweave chief --ray-fan < lens.yaml | rayweave graph longitudinal -o long.svg
```

## Element powers chart

`graph element-powers` draws the
thin-lens power fingerprint of each candidate as a line over the element index
(`1..N`), offset from its merit baseline:

- vertical coordinate = `log10(merit) + 6 × element power (1/mm)`;
- a faint horizontal rule marks each candidate's `log10(merit)` baseline
  (higher is better);
- one line per candidate, best merit/score first; legend labels are `min N`
  (global minima) or `seed N` (seed candidates), ranked by merit/score;
- `--powers-limit N` keeps the best `N` series (default 20; `0` = all) and the
  subtitle records when series were truncated.

Unlike the other graph kinds this chart **does not compute data**: the input
document must already carry element powers, and a document without them is an
error. Sources are tried in this order:

1. `global_result.minima[].features[].element_powers` — `escape` and `pso`
   results (improved minima substituted, ranked by effective merit; with
   `--config ID` the matching config feature is used, else the first one);
2. `seed_result.candidates[].element_powers` — a `rayweave seed` result
   (ranked by `score`);
3. `seed_candidates[].powers` — a `seed sweep` / `seed merge` campaign
   document (ranked by `score`).

```sh
rayweave escape < lens.yaml | rayweave graph element-powers -o powers.png
rayweave pso    < lens.yaml | rayweave graph element-powers -o powers.png
rayweave seed   < lens.yaml | rayweave graph element-powers -o seed-powers.png
```

## A4 landscape sheet

`graph sheet` (aliases `all`, `overview`, `a4`) composes the spot, transverse
and longitudinal sections on one page with the A4 landscape aspect ratio. It
uses `spot_result` for the spot section and `chief --ray-fan` data for the two
aberration sections; missing sections are computed automatically.

- default page: 1400 × 990 px (A4 landscape aspect);
- three columns: spot diagrams stacked vertically on the left (largest image
  height on top), transverse ray fans (meridional/sagittal columns) in the
  middle, longitudinal panels stacked vertically on the right;
- the sheet uses three field angles or one: a single field is kept unchanged;
  otherwise the sheet draws the minimum, the maximum and a middle angle. The
  middle angle is an existing field at the midpoint between min and max when
  one exists, else the nearest existing interior field just outside that
  midpoint, else the computed midpoint (traced on demand). Missing angles are
  computed in memory and do not rewrite the document's field list;
- longitudinal panels follow the 11-point sampling rule above (11 angles
  including the centre and maximum when fewer than 11 fields are available,
  on both axes);
- `--width W` scales the page, the height follows `W / √2`;
- `--fields`, `--y-axis` and `--field-samples` apply to the matching sections;
- stdout/SVG/YAML contract is the same as the other graph kinds.

```sh
rayweave graph sheet -o aberration-sheet.png < lens.yaml
rayweave graph sheet --width 1800 -o sheet.svg < result.yaml
```

## MTF

The pipeline document only carries MTF thresholds and the frequencies the user
asked for, not the full curve. The curves live in the per-result files written
by `psf --yaml FILE`; `psf_results[].output_file` records their names, so a
pipeline works directly. When neither `--mtf-file` nor a readable
`psf_results[].output_file` exists, `graph mtf` computes the curves from the
document with `psf` (in memory; see above):

```sh
rayweave psf --yaml psf.yaml < lens.yaml | rayweave graph mtf -o mtf.svg
```

With no files at all it computes the MTF itself (this takes a PSF run):

```sh
rayweave graph mtf -o mtf.png < lens.yaml
```

### MTF against field angle

`--mtf-x-axis field-angle` changes the sheet to **MTF versus field** (image
height in mm, or field angle in degrees when no image height is available):

- one panel per wavelength (or spectral curve/polarization group);
- one sagittal (solid) and one tangential (dashed) curve per requested
  spatial frequency, coloured by frequency;
- `--frequencies` selects the frequencies (default `10` cycles/mm; repeat or
  comma-separate for more);
- `--mtf-field-axis image-height|field-angle` forces the coordinate. `auto`
  uses image height when the document/chief data provides it, else angle;
- the image height is taken from `chief_rays[]` (or computed with a chief pass
  when `--mtf-field-axis image-height` needs it).

```sh
rayweave graph mtf --mtf-x-axis field-angle --frequencies 10,30 \
  -o mtf-vs-field.svg < result.yaml
```

`--mtf-file` selects files explicitly (repeat the flag; no comma list):

```sh
rayweave graph mtf --mtf-file psf-0.yaml --mtf-file psf-1.yaml -o mtf.svg < result.yaml
```

Each file becomes one panel; the panel note names the wavelength or spectral
curve. Sagittal is solid, tangential dashed; the frequency axis is shared by
all panels and the MTF axis is 0..1.05.

## Layout

- Panels are placed up to three per row; the canvas grows downwards as fields
  are added.
- The title, subtitle and legend are drawn once at the top.
- Panels of the same kind share their data scale so multiple panels compare
  directly: spot panels share one x/y µm range and scale bar; transverse panels
  share one Y scale; longitudinal spherical and astigmatic-field panels share
  one focus X scale (distortion keeps its `%` axis); OPD line panels share one
  OPD Y scale; PSF and OPD map panels share one spatial axis range (colour
  normalisation stays per panel); MTF panels share the frequency and 0..1.05
  MTF axes.
- SVG text uses the viewer's sans-serif font; PNG uses the Go font bundled at
  build time.

## Warnings and errors

- Missing grid/fan data is computed automatically; a warning on stderr says
  which analysis ran. Failures (no `chief` section, unresolved fields, no
  surfaces, psf error) are reported as errors.
- `--mtf-file` with a non-MTF kind is ignored with a warning.
- `--fields` with `graph mtf` filters on the `field_index` recorded in the
  loaded files or the selected field in an automatic computation; selecting
  nothing is an error.
- Automatic MTF computation warns that the curves stay in memory. Pass
  `--mtf-file` or run `psf --yaml` to persist them.

## Reference

The renderer uses the gogpu ecosystem: [`github.com/gogpu/gg`](https://github.com/gogpu/gg)
for the recording/raster pipeline and [`github.com/gogpu/gg-svg`](https://github.com/gogpu/gg-svg)
for SVG output.
