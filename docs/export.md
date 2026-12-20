# `rayweave export` — export to external lens files

Exports a RayWeaver system back out as a native lens file for another optical
design tool — the inverse of `rayweave import`. The output is plain text
written to stdout.

```
rayweave export --format zemax < system.yaml > out.zmx
rayweave export --format codev < system.yaml > out.seq
rayweave export --format oslo  < system.yaml > out.len
rayweave export --format optiland < system.yaml > out.json
```

Foreign-format output is exempt from the CLI/YAML precedence rules (like
`import`): the flags are pure output settings and nothing is written back into
the text output.

## Options

| Flag | Description |
|---|---|
| `--format zemax\|codev\|oslo\|optiland` | output format; required unless `-o` is given — then the format is inferred from the file extension (`.zmx` / `.seq` / `.len` / `.opt`). `.json` is deliberately not inferred (too generic), so `-o out.json` needs `--format optiland` |
| `-o, --output FILE` | write the foreign format to FILE and pass the input YAML through to stdout unchanged (like `plot -o`); without it the foreign format goes to stdout |
| `--config ID` | export a single config; otherwise ZEMAX, CODE V and Optiland export every config, OSLO exports config 0 |
| `--nd-vd` | CODE V: write every glass as its inline `nd:vd` model form instead of the catalog name |
| `--glass-dir dir` | load an AGF glass catalog from a directory (resolves glass names / OSLO model-glass indices) |
| `--glass-file FILE` | load an extra AGF glass catalog file (repeatable) |

With `-o FILE` the pipeline keeps flowing, and `--format` may be omitted when
the extension determines it:

```
rayweave export -o out.zmx < system.yaml | rayweave plot -o lens.svg
rayweave export -o out.seq < system.yaml | rayweave import --format codev
```

## Config mapping

| Format | No `--config` | With `--config` |
|---|---|---|
| ZEMAX | every config as ZEMAX multi-config: base geometry (config 1) + `MNUM`/`CONFIG` + `THIC`/`SDIA` overrides | the selected config only |
| CODE V | every config as zoom positions: `ZOOM n` header + `ZOO <code> S<n> <v1> ... <vn>` rows | the selected config only |
| OSLO | config 0 | the selected config only |
| Optiland | every config as MultiConfiguration | the selected config as a single Optic |

The base (first) config always maps to ZEMAX config 1 / CODE V zoom position 1.
Per-config curvature/conic/asphere differences cannot be expressed in ZEMAX
`THIC`/`SDIA` (thickness and diameter only) and are reported on stderr.

## Supported surface features

| Feature | ZEMAX | CODE V | OSLO |
|---|---|---|---|
| Sphere / conic | `STANDARD` + `CONI` | `S` + `CON`/`K` | `RD`/`TH` (sphere only) |
| Even polynomial asphere | `EVENASPH` + `PARM` | `ASP` + `A..J` | — (warned) |
| Per-surface decenter | `COORDBRK` | `DAR` + `YDE`/`XDE`/`ZDE`/`ADE`/`BDE`/`CDE` | — (warned) |
| Glass (catalog / model) | `GLAS <key>` / inline `nd,vd` | inline `nd:vd` | `GLA <key>` / `<nd> <nF> <nC>` |
| Fields | `FTYP` + `XFLD`/`YFLD`/`FWGT` | `YAN`/`XAN` or `YIM` + `WTF` | `F` (angle only) |
| Field weights / vignetting | `FWGT` + `VDXN..VANN` | `WTF` + `VUX`/`VLX`/`VUY`/`VLY` | weights only |
| Wavelengths | `WAVL`/`WWGT`/`PWAV` | `WL`/`WTW`/`REF` | `WV`/`WW` |
| Aperture stop | `STOP` | `STO` | `AST` |
| Diameters | `DIAM` (semi) | `CIR` (semi) | `AP` (semi) |
| Multi-config | `MNUM`/`THIC`/`SDIA` | `ZOOM`/`ZOO` | single config |

Diameters export as semi-diameters (`DIAM`, `CIR`, `AP`), matching the import
convention. The exported value is the effective clear aperture: `diameter`,
else `computed_diameter`, else `max_diameter` (a fit-managed surface with no
report exports no aperture limit). The ZEMAX `SDIA` override row carries the
full diameter to match the importer's reading.

A document whose entrance pupil is the stated plane
(`chief.pupil.mode: entrance_pupil_position`) or a derived pupil has no
physical stop to encode. The exporters **materialize one in memory** (the same
solver `rayweave stop insert` uses, so the inserted surface delivers the document's
EPD) and report it through the warning channel; the pipeline YAML on stdout is
unchanged. A geometry that cannot host the solved stop is exported without one,
with a warning.

## CODE V glass names

CODE V references glasses without the separators used in AGF names and with the
manufacturer appended after an underscore (`N-BK7` from Schott →
`NBK7_SCHOTT`). The CODE V exporter follows that convention:

- the glass name is uppercased with hyphens and underscores removed
  (`N-BK7` → `NBK7`, `H-ZF72` → `HZF72`);
- when the glass catalog (`glass_catalog` entries or `--glass-dir`) knows the
  manufacturer, it is appended: `NBK7_SCHOTT`; a glass of unknown manufacturer
  is written as just the normalized name (`NBK7`);
- `--nd-vd` instead resolves every glass to its inline `nd:vd` model form
  (`1.5168:64.17`); an unresolvable key falls back to the CODE V name with a
  warning.

On re-import, the importer resolves these names back to the catalog glass
(`NBK7_SCHOTT` → N-BK7), so the round trip keeps the dispersion.

## CODE V vignetting

RayWeaver vignetting (`fields[].vignetting`, ZEMAX convention: decenter /
compression as fractions of the entrance-pupil radius) maps to CODE V's four
per-field marginal-ray factors:

```
VUY = compressionY - decenterY     VUX = compressionX - decenterX
VLY = compressionY + decenterY     VLX = compressionX + decenterX
```

Non-zoom CODE V writes the slot-aligned vector form (`VUY <f0> <f1> ...`);
zoom writes `ZOO VUY F<n> <v1> <v2> ...` per field across the positions. The
vignetting rotation term (`tangent`) is not representable in CODE V and is
warned.

## Optiland native JSON

Optiland's native format is one JSON Optic document written by
`save_optiland_file` (`Optic.to_dict` / `Optic.from_dict`, schema
`version: 1.0`), or a MultiConfiguration document (`version: 1`,
`configurations[]`, `links[]`). Export writes all selected configs as a
MultiConfiguration when several are selected (`links` empty), or a single
Optic when `--config` selects one. Each Optic has an `ObjectSurface` for
RayWeaver's implicit surface 0, then one `Surface` per RayWeaver surface (the
last is the image plane), its explicit `aperture` (`EPD` / `imageFNO` /
`objectNA`), fields with their `field_definition`, wavelengths in µm with the
primary flag, pickups/solves empty, and `stop` marking plus `RadialAperture`
clear semi-diameters on the surfaces. Configurations keep independent fields,
wavelengths, apertures and stops.

- Sphere/conic → `StandardGeometry`; plane → `Plane`; `asphere_polynomial` →
  `EvenAsphere` (`coefficients` gets a leading zero for the `r²` term).
- Catalog glass keys → `Material` (name + catalog manufacturer reference when
  known) for plain named/model entries; catalog or tabulated entries with
  explicit dispersion data → self-contained `DataMaterial` (Sellmeier/Laurent/
  Extended3/Cauchy formulas where Optiland has the same algebra, otherwise a
  121-point sampled n table); inline model glass (`nd`/`vd`) → `AbbeMaterial`;
  a model glass with no Abbe number and constant-index catalog entries (the
  importer's `OPTILAND_IDEAL_*`) → `IdealMaterial`. Absorption/extinction is
  not written.
- Object-height fields write the object surface `z` from `object_z`; fields
  of other types leave the object plane at `-Infinity`. Image-height fields
  use `RealImageHeightField` when `image_height_kind: real`, otherwise
  `ParaxialImageHeightField` (mixed kinds are warned and the majority wins).
  Infinite radii and object planes are written as bare `Infinity` /
  `-Infinity` tokens following Optiland's Python JSON convention (standard
  JSON parsers, including Go's `encoding/json`, reject them).
- When `chief.aperture` states no brightness but the physical stop carries a
  clear diameter, the system aperture is written as `float_by_stop_size` with
  that diameter; a stated EPD/F-number/NA takes precedence.
- Per-surface `decenter` steps (shift/tilt, including multi-step and
  frame-bending steps) are resolved with the same frame walk RayWeaver traces
  into each surface's absolute global pose: translation `x`/`y`/`z` (mm) and
  Euler angles `rx`/`ry`/`rz` in radians with `R = Rz·Ry·Rx`. Thicknesses stay
  RayWeaver's; an absolute-coordinate Optiland file round-trips through
  `shift.z` and the surface's absolute `cs`.
- Fold mirrors (`reflect: true`, including the fold decenter step) are written
  as `interaction_model.is_reflective: true` at the same absolute pose; on
  re-import they return as `reflect: true` with the canonical fold step. The
  mirrored pose is preserved, so folded systems round-trip.
- Vignetting maps to `vx = compression_x`, `vy = compression_y`; a
  decenter/tangent component is warned and dropped.
- A file saved as `.json` is valid Optiland input; the extension alone only
  matters for `export -o` inference, where `.opt` selects Optiland and
  `.json` does not.
- MultiConfiguration output has an empty `links` list (RayWeaver pickups are
  not exported as cross-configuration pickups).

## Limitations (reported on stderr)

- ZEMAX, CODE V and OSLO export folded mirrors (`reflect: true`) as transmit
  surfaces — those formats do not get Optiland's `is_reflective` mapping.
- Zernike aspheres (`asphere_zernike`) export as sphere + conic.
- OSLO cannot represent conics, aspheres or decenters (exported as spheres) and
  carries a single config.
- Object-height (finite-conjugate) fields export to ZEMAX (`FTYP 1`) and
  Optiland (`ObjectHeightField`); CODE V and OSLO skip them with a warning.
- Optiland export writes per-surface decenters/tilts and fold mirrors at
  their absolute poses into `geometry.cs`/`is_reflective`, drops coatings and
  absorption, writes Zernike/phase surfaces as sphere + conic, writes a model
  glass with no Abbe number (and the constant-index `OPTILAND_IDEAL_*` catalog
  entries) as `IdealMaterial`, writes unsupported catalog dispersion formulas
  as a sampled DataMaterial table (warned), leaves the object plane at
  infinity with a warning when object-height fields carry no finite
  `object_z`, and writes MultiConfiguration `links: []`.
- Multiple decenter steps on one surface collapse to the first (CODE V `DAR`
  carries one block per surface; consecutive ZEMAX `COORDBRK` surfaces would
  otherwise be dropped on re-import).
- Per-config fields/wavelengths differences use the first config's values in ZEMAX/CODE V/OSLO (Optiland preserves them per configuration).
- ZEMAX writes `configs[0].wavelengths[].value` as `WAVL` in micrometres and
  `configs[0].wavelengths[].weight` as `WWGT`; `PWAV` is the 1-based position
  of `chief.reference_wavelength` in that table. CODE V writes the same data
  as `WL`/`WTW` in nanometres and `REF`.

## Examples

```sh
rayweave export --format zemax < system.yaml > out.zmx
rayweave export --format codev < system.yaml > out.seq
rayweave export -o out.zmx < system.yaml | rayweave plot -o lens.svg
rayweave export --format oslo --config config1 < system.yaml > out.len
rayweave export --format optiland < system.yaml > out.json
rayweave export -o out.opt < system.yaml | rayweave plot -o lens.svg
```

Round-trip: `rayweave export --format codev < system.yaml | rayweave import --format codev`

See also [`docs/import.md`](import.md) for the reverse direction.
