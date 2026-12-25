# `rayweave plot` — SVG / PNG cross-section diagrams

Renders a cross-section drawing of the lens system with ray paths overlaid, as
SVG (default) or PNG. A multi-config (zoom) document can be drawn as several
stacked panels at one shared scale, aligned on their image planes (see
[Multi-config layouts](#multi-config-layouts)). PNG rasterization is done
in-process via `golang.org/x/image/vector`; no external tools are required.

For aberration and MTF graphs, see [`graph.md`](graph.md).

```
rayweave plot [-o file.svg|.png] [flags] < input.yaml
```

## Options

| Flag | Description |
|---|---|
| `-o, --output file.svg\|.png` | output file (default: stdout, SVG) |
| `--config ID` | select a config by id (single-config mode) |
| `--multi-config` | draw several configs stacked vertically: the first 5 **active** configs in document order (every config when none is active) unless `--configs` is given |
| `--configs "id1,id2,..."` | configs to draw in multi-config mode, by id or 0-based index (comma-separated; implies `--multi-config`; not capped) |
| `--lens-width 0.1` | lens-body stroke width |
| `--ray-width 0.1` | ray-path stroke width |
| `--scale 0` | SVG/PNG scale factor (0 = auto; one shared value in multi-config mode) |
| `--right-margin 20` | right-side margin beyond the image plane (% of lens length) |
| `--fan-rays 11` | max fan rays drawn per field in the lens diagram (0 = hide fan rays) |
| `--show-invalid-rays` | boolean toggle, no value argument (default `false` = off): draw rays whose path carries an error code in full instead of the default hiding; `--show-invalid-ray-fan` is an alias |
| `--clip-invalid-rays` | boolean toggle, no value argument (default `false` = off): draw error-coded rays only up to the first surface that errored; `--clip-invalid-ray-fan` is an alias |
| `--glass-dir DIR` | AGF glass catalog directory (resolves material colours; written back into `glass_catalog.directory`) |
| `--glass-file FILE` | AGF glass catalog file (repeatable) |
| `--element-color "1=#ff0000,3=#00ff00"` | element fill colors by 1-based index (repeatable; hex, rgb(), or CSS named colors) |
| `--asphere-color "#ff0000"` / `--asphere-color "3=#ff0000,7=#0000ff"` | aspheric **surface edge** colors (the sag curve line, not the element fill): single color for all aspheres, or per-surface-ID map (repeatable) |
| `--embed-document` | boolean toggle (default: on when SVG is written to stdout, off when `-o` writes a file). Embeds the input document in the SVG `<metadata>` block (see below). For file output, pass `--embed-document` explicitly. Ignored for PNG output. |
| `--window` | open a native GoGPU window showing the same vector drawing as the SVG output, then wait until the window is closed (or `Esc` is pressed). The normal `-o`/stdout output is still written first; stdout is closed immediately afterwards so pipelines receive EOF without waiting for the window. Not written back to YAML and not exposed to MCP. |

## Input

YAML with `configs[].surfaces` plus optional `results[]` and `chief_rays[]`.
For ray paths, piping after `chief` is enough (`chief` emits marginal rays and
traced `results` by default):

```sh
cat system.yaml | rayweave chief | rayweave plot -o lens.svg
cat system.yaml | rayweave chief | rayweave plot -o lens.png
```

`trace` is still available when you want to trace separately (for example with
`--details`, `--verbose`, or `--lenient`) or to materialize `results[]` as a
standalone step: `chief | trace | plot` continues to work.

In single-config mode, use `--config` to choose which config to draw:

```sh
cat result.yaml | rayweave plot --config wide -o wide.svg
cat result.yaml | rayweave plot --config tele -o tele.png
```

## Multi-config layouts

Zoom and other multi-config documents can be drawn in one picture. Every config
becomes a **panel**:

```sh
# the first 5 active configs, in document order
cat zoom.yaml | rayweave plot --multi-config -o zoom.svg

# an explicit selection (ids or 0-based indexes)
cat zoom.yaml | rayweave plot --configs wide,mid,tele -o zoom.png
cat zoom.yaml | rayweave plot --configs 0,2 -o zoom.png
```

`--configs` implies `--multi-config` and selects in the order given (duplicates
are dropped). `--config` and the multi-config flags are mutually exclusive.

Selection rules for `--multi-config` without `--configs`:

- the **active** configs in document order, at most 5; when the document does
  not mark any config active, every config is drawn in document order;
- configs without surfaces are skipped with a warning;
- if more than 5 configs would be drawn, the first 5 are drawn and a warning
  says so (`--configs` selects a different set, without a cap).

Layout rules:

- **one shared scale** for every panel (`--scale` overrides it globally);
- the **image planes are aligned** on one vertical line. The image plane is the
  `chief.reference_surface` when the document declares one, else the last
  surface of the config;
- panels are **stacked vertically** with a fixed gap, so two configs never
  overlap. Each band is as tall as that config's own beam envelope at the shared
  scale, the stack is centred in the one-diagram canvas while it fits, and the
  canvas grows taller as panels are added (a one-panel plot is the ordinary
  diagram);
- each panel's rays are clipped to that panel's displayed Z span, so a ray's
  object-side tail cannot reach into the neighbouring band;
- panel order is the selection order, and no config labels are drawn.

Rays are drawn from each panel's **own** rays: `configs[].results` and
`configs[].chief_rays`. `chief --all-configs` writes both (including traced
results), so it can be piped directly to `plot`:

```sh
rayweave chief --all-configs --clear-aperture --marginal-rays --ray-fan < zoom.yaml \
  | rayweave plot --multi-config -o zoom.png
```

A panel whose config has no per-config rays is drawn as a cross-section and a
warning says so. When the document only carries the top-level `results[]` /
`chief_rays[]` (one config, from a plain single-config `chief`), a multi-config
plot draws the lens cross-sections without rays and warns, because those rays
belong to one position only; run `chief` with `--all-configs` to overlay them.
`trace` is still available as a separate step if you want to trace explicitly.

In single-config mode the drawn rays are `configs[<selected>].results` when the
document has them, else the top-level sections.

```sh
# zoom positions, aligned and to scale, each with its own rays
cat samples/simple-zoom-input.yaml \
  | rayweave chief --all-configs --marginal-rays \
  | rayweave plot --multi-config -o zoom.png

# one config with rays (the usual raytrace diagram)
cat result.yaml | rayweave plot --config config0 -o wide.png
```

## Window preview

`--window` opens a native window through the gogpu/gg stack (same vector scene
as the SVG output; nothing is rasterized to a fixed bitmap). The window redraws
at the current window size and DPI when resized, keeps the drawing's aspect
ratio with white margins, and closes with the window close button or `Esc`.

The pipeline output is still produced exactly as usual. With `-o`, the file and
stdout YAML are written; without `-o`, the SVG is written to stdout. In both
cases stdout is then closed immediately (sending EOF) before the window opens,
so downstream readers are not held open by the viewer. The process itself stays
alive until the window is closed; a warning with the normal
`rayweave[plot]:` prefix is written to stderr to make this clear (in a pipeline
with several `--window` commands, the prefix identifies which command owns the
window). Window creation requires a graphical session; on a headless host
`--window` exits with an error.

```sh
rayweave plot --window < lens.yaml
rayweave plot --window -o lens.svg < lens.yaml | next-command
```

## Styling

- Glass types are colour-coded using the nd/vd values from the `glass_catalog`
  section.
- Ray colours follow the field angle (low = blue, high = red).
- Aspheric surfaces are drawn from the sag function (see the asphere rendering
  in `internal/render`).
- **Element colors**: `--element-color "0=#ff0000,2=blue"` overrides the glass-based
  fill for specific elements (1-based index from `findElements` order).
- **Asphere colors**: `--asphere-color "#ff0000"` colors the aspheric surface
  **edge line** itself (the sag curve stroked on top of the lens body; mirrors
  included) — the element fill keeps its glass colour. `--asphere-color "3=#ff0000,7=blue"`
  sets per-surface-ID colors. Both flags are repeatable.

## Warnings (stderr, rendering continues)

Three warning cases may appear when `--element-color` or `--asphere-color`
are used:

| Situation | Warning (stderr) |
|---|---|
| Element index out of range | `Warning: --element-color %d=... ignored: no element %d (elements are numbered 1..%d)` |
| Non-aspheric surface ID | `Warning: --asphere-color %d=... ignored: surface %d is not an aspheric surface in this config` |
| All-color but no aspheres | `Warning: --asphere-color %s ignored: this config has no aspheric surfaces` |

All warnings are emitted to stderr, the run continues normally (exit 0), and the
rendering proceeds with the effective (merged) values. The YAML output carries
the merged element/asphere colors that were actually used.

A surface with no clear aperture (`diameter`, `computed_diameter` or
`max_diameter`) is still drawn coherently: its height falls back to the maximum
surface-local radial height of the rays actually drawn in that panel (capped by
`max_diameter`, then the element partner and the largest resolved height if the
rays do not reach it). This is display-only and is never written back to the
document. The run prints a warning naming the surfaces and suggesting
`chief --clear-aperture` (or `vignette`) when the fitted clear aperture is
wanted; documents saved by `escape`/`pso`/`optimize`/`seed` already carry
resolved apertures where they can be fitted.

## Invalid rays

A ray whose path records an error code on any surface (e.g. `aperture_stop`,
`missed_surface`, `total_internal_reflection`) is considered invalid. By default such rays are not
drawn at all; pass `--show-invalid-rays` to draw them in full (the previous
behaviour) or `--clip-invalid-rays` to stop the path at the first erroring
surface. Both are boolean toggles (default `false`): enabled by giving them
alone, disabled with `--show-invalid-rays=false` / `--clip-invalid-rays=false`.
The two flags are mutually exclusive.

The policy covers every drawn ray: traced `results[]` (including marginal and
chief rays written by `chief --marginal-rays`) and `chief_rays[].ray_fan` fan
rays. A marginal ray that misses the stop is hidden like an invalid fan ray
instead of being drawn across the aperture. The older flag spellings
`--show-invalid-ray-fan` / `--clip-invalid-ray-fan` are kept as aliases.

## Embedded document (SVG)

When embedding is active (stdout SVG by default, or `-o file.svg --embed-document`),
the SVG carries the input document inside a `<metadata>` block:

- `<rw:document format="yaml" style="flow" role="input" ...>` — the input YAML
  converted to YAML flow style (indentation-independent). Comments are removed
  from the payload and stored separately.
- `<rw:comments>` — comment bodies in document order (without `#`), one per
  `<rw:comment>`. Comment positions are not preserved.
- `<rw:plot .../>` — the plot settings used to render the SVG (informational).

The `sha256` attribute is the SHA-256 of the (sanitized) payload; a mismatch is
reported as a warning on input but does not prevent reading.

RayWeaver reads an SVG with an embedded document automatically (except
`import`, which expects a foreign lens format):

```sh
cat lens.yaml | rayweave chief | rayweave plot > diagram.svg
rayweave paraxial < diagram.svg        # auto-detected
rayweave plot < diagram.svg > out.svg  # re-renders; comments are preserved
```

Notes:

- SVG optimisers such as svgo remove `<metadata>` by default (`removeMetadata`).
  Disable that plugin if you want to keep the embedded document.
- The embedded document may contain file paths (e.g. `glass_catalog.directory`)
  and `notes`; treat the SVG like the source document when sharing it.
- CRLF line endings are normalized by XML parsers; the hash covers the decoded
  payload.
- PNG output cannot carry the embedded document.

## Examples

```sh
# SVG raytrace diagram (centroid-based chief rays)
cat samples/us2645157-input.yaml \
  | rayweave chief --clear-aperture \
  | rayweave chief --marginal-rays \
  | rayweave trace \
  | rayweave plot -o diagram.svg

# PNG version (same pipeline, just change the extension)
cat samples/us2645157-input.yaml \
  | rayweave chief --clear-aperture \
  | rayweave chief --marginal-rays \
  | rayweave trace \
  | rayweave plot -o diagram.png

# Custom element colors (element 1 = red, element 3 = blue)
cat samples/us2645157-input.yaml \
  | rayweave chief --clear-aperture \
  | rayweave chief --marginal-rays \
  | rayweave trace \
  | rayweave plot --element-color "1=#ff0000,3=blue" -o colored.svg

# Custom asphere edge color (all aspheric surfaces = green)
cat samples/us2645157-input.yaml \
  | rayweave chief --clear-aperture \
  | rayweave chief --marginal-rays \
  | rayweave trace \
  | rayweave plot --asphere-color "green" -o asphere.svg
```

## Reference

The SVG rendering approach is based on the method described at
<http://onohiroki.cycling.jp/comp-perllens>.
