# `rayweave export` — export to external lens files

Exports a RayWeaver system back out as a native lens file for another optical
design tool — the inverse of `rayweave import` — or as a Ruby macro script.
The output is plain text written to stdout.

```
rayweave export --format zemax < system.yaml > out.zmx
rayweave export --format codev < system.yaml > out.seq
rayweave export --format oslo  < system.yaml > out.len
rayweave export --format optiland < system.yaml > out.json
rayweave export --format rayoptics < system.yaml > out.roa
rayweave export --format ruby < system.yaml > out.rb
rayweave macro out.rb > system.yaml        # rebuild the same document
```

Foreign-format output is exempt from the CLI/YAML precedence rules (like
`import`): the flags are pure output settings and nothing is written back into
the text output.

## Options

| Flag | Description |
|---|---|
| `--format zemax\|codev\|oslo\|optiland\|rayoptics\|ruby` | output format; required unless `-o` is given — then the format is inferred from the file extension (`.zmx` / `.seq` / `.len` / `.opt` / `.roa` / `.rb`). `.json` is deliberately not inferred (too generic), so `-o out.json` needs `--format optiland` |
| `-o, --output FILE` | write the foreign format to FILE and pass the input YAML through to stdout unchanged (like `plot -o`); without it the foreign format goes to stdout |
| `--config ID` | export a single config; otherwise ZEMAX, CODE V, Optiland and Ruby export every config, OSLO and RayOptics export config 0 |
| `--nd-vd` | CODE V: write every glass as its inline `nd:vd` model form instead of the catalog name |
| `--glass-dir dir` | load an AGF glass catalog from a directory (resolves glass names / OSLO model-glass indices) |
| `--glass-file FILE` | load an extra AGF glass catalog file (repeatable) |

With `-o FILE` the pipeline keeps flowing, and `--format` may be omitted when
the extension determines it:

```
rayweave export -o out.zmx < system.yaml | rayweave plot -o lens.svg
rayweave export -o out.seq < system.yaml | rayweave import --format codev
rayweave export -o out.rb < system.yaml | rayweave macro out.rb
```

## Config mapping

| Format | No `--config` | With `--config` |
|---|---|---|
| ZEMAX | every config as ZEMAX multi-config: base geometry (config 1) + `MNUM`/`CONFIG` + `THIC`/`SDIA` overrides | the selected config only |
| CODE V | every config as zoom positions: `ZOOM n` header + `ZOO <code> S<n> <v1> ... <vn>` rows | the selected config only |
| OSLO | config 0 (other configs dropped with a warning) | the selected config only |
| Optiland | every config as MultiConfiguration | the selected config as a single Optic |
| RayOptics | config 0 (other configs dropped with a warning) | the selected config only |
| Ruby | every config, plus every other top-level section | the selected config only (other configs omitted) |

The base (first) config always maps to ZEMAX config 1 / CODE V zoom position 1.
Per-config curvature/conic/asphere differences cannot be expressed in ZEMAX
`THIC`/`SDIA` (thickness and diameter only) and are reported on stderr.

## Ruby macro (`--format ruby`)

Ruby export writes a `rayweave macro` script that rebuilds the input pipeline
document with the Ruby DSL and lets the macro prelude emit its YAML on normal
exit. It is read from the raw YAML tree, not the typed `types.Input`, so every
top-level section is kept: `metadata`, `glass_catalog`, `configs`, `chief`,
`optimization`, `coating_catalog`, result sections and unknown keys alike.

```sh
rayweave export --format ruby < system.yaml > system.rb
rayweave macro system.rb > roundtrip.yaml
rayweave macro -r system.rb report.rb      # or use it as a preload
```

The script uses the same shorthand as the hand-written `samples/*-input.rb`
files:

- `glass` entries: `glass "SK18", nd: 1.63854, vd: 55.42` (an inferred
  `type: model` is omitted; catalog/table entries keep their keys).
- config blocks: `config id: "cfg1", name: "Wide", active: true do |cfg| ... end`
  with scalar settings in the header and complex sections assigned as
  `cfg[:merit] = {...}`.
- fields and wavelengths: `field angle_deg: 10.0, weight: 1.0`,
  `wavelength value: 0.0005876, label: :F, weight: 1.0`; an `id` is omitted when
  the builder would auto-assign the same id.
- sphere surfaces: `surface 1, 10.0, 2.0, :SK18, 8.0` (positional
  id/radius/thickness/material/diameter; `type: sphere`, an AIR material and an
  absent diameter are omitted). Surfaces using `curvature` or non-sphere types
  use keyword form (`surface curvature: 0.05, thickness: 4.0, material: :SK18`),
  with extra attributes as trailing keywords (`conic:`, `decenter:`, ...).
- model glass materials use `{ nd: ..., vd: ... }`; catalog references use a
  symbol (`:SK18`) when the key is an identifier and a string (`"N-BK7"`)
  otherwise. Labels use symbols when possible (`:F`, `:d`).

Complex sections are written as Ruby literals (`document[:chief] = {...}`),
with shortest round-trip floats and Ruby string escaping. YAML comments and
formatting are not kept. DSL defaults are normalized by the builders: an
omitted `type: sphere` / `material: AIR` and a glass `type: model` come back
as their defaults, and a `{key: NAME}` material reference may appear as the
equivalent bare `NAME` string; the semantic content matches the input YAML.
The emitted script can also rebuild a config-less document (coating/mirror
demos), and accepts `--config ID` to restrict the `configs` array.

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
  `EvenAsphere` (`coefficients` gets a leading zero for the `r²` term);
  `radial_polynomial` → `OddAsphere` (`coefficients[i]` multiplies `r^(i+1)`).
- `phase_fresnel` → `PhaseInteractionModel` with a radial
  `RadialPhaseProfile` (`phase_type: radial`) and normalized coefficients
  `-order·phase_coefficients[i]/norm_radius^(2i+2)`, so the Optiland trace
  matches RayWeaver's deflection; the even-polynomial base of a phase surface
  is warned and exported without it. `design_wavelength`/diffraction
  efficiency is not represented in Optiland (warned when set), and a
  reflective phase surface is exported as transmissive with a warning.
- `thin_lens` → a `Plane` geometry with `ThinLensInteractionModel` and
  `focal_length` (mm); a non-plane thin-lens geometry is warned and flattened.
  Holographic two-point elements have no Optiland JSON equivalent and are
  warned.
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

## RayOptics `.roa`

RayOptics export writes one `OpticalModel` as a json_tricks document
(`optical_model` with `__instance_type__`/`attributes` wrappers and
`__ndarray__` numpy arrays) that RayOptics 0.9.12 `open_roa` loads, rebuilds
its derived specsheet/paraxial/element models, and traces. RayOptics has no
multi-configuration sequential document; only the selected config is written
(config 0 unless `--config` selects another).

- `seq_model.ifcs` has RayWeaver's implicit object interface at index 0, then
  one `Surface` per RayWeaver surface (the last image surface is a `dummy`
  interface). `gaps[0].thi` is the object distance (`1e10` for infinite
  conjugates; `-object_z` for object-height fields). Gap `j` carries the
  signed unfolded thickness and adjacent medium after surface `j-1`;
  reflection parity changes the gap sign exactly as RayOptics stores it
  (`thi = (-1)^parity · thickness`). RayOptics `max_aperture` records the
  semi-diameter (`ReportDiameter()/2`).
- Surface profiles: `sphere` + zero conic → `Spherical`; conic → `Conic`;
  `asphere_polynomial` → `EvenPolynomial` with a leading zero `coefs[0]` for
  the `r²` term; `radial_polynomial` → `RadialPolynomial` with conic `ec =
  conic + 1` and the odd/even `coefficients` in `coefs`; `thin_lens` →
  RayOptics `ThinLens` with `_power = 1/focal_length`, `phase_element.ref_wl`
  in nm from `design_wavelength`, default `ref_index` and maximum aperture;
  an Optiland thin lens (`thin_lens_kind: optiland`) is warned because
  RayOptics uses its own slightly different off-axis thin-lens formula. A
  thin lens with `holographic` source points writes those points as its
  `phase_element` instead of the canonical two-point thin-lens hologram.
  `asphere_zernike` is warned and written as sphere + conic.
- `phase_fresnel` → its Spherical/Conic/EvenPolynomial base profile plus a
  `rayoptics.oprops.doe.DiffractiveElement` phase element with
  `phase_fct_name: radial_phase_fct`, `coefficients[i] =
  -phase_coefficients[i]·ref_wl_mm/(2π·norm_radius^(2i+2))` (so RayWeaver's
  `phase_coefficients` in radians, `norm_radius` and `design_wavelength`
  round-trip), `ref_wl` in nm and `order = diffraction_order`. A surface with
  `holographic` writes a `HolographicElement` phase element with its source
  points, virtual flags and `ref_wl` (nm). RayOptics' phase element bypasses
  interface refraction; on a non-air-immersed phase surface the exporter warns
  that RayOptics may trace it differently from RayWeaver's
  refraction-plus-phase model.
- Every surface's absolute physical pose is resolved with the same fold and
  decenter walk RayWeaver traces (`surface.Precompute`), undoing the folded
  beam-frame rotation/sag sign on odd reflection parity. It is written as a
  `DecenterData` with `_dtype: "decenter"`, `dec` (translation separated from
  the gap thickness), `euler` in degrees using
  `R = Rx(-α)·Ry(-β)·Rz(γ)`, `rot_pt`, and `rot_mat`; the previous gap `thi`
  is the inter-surface axial term. Fold mirrors become `interact_mode:
  "reflect"` with the same physical pose, so folded and decentered systems
  open and trace at the original physical layout in RayOptics.
- Materials: air → `Air`; inline model glass → `ModelGlass` (`n`/`v`);
  constant-index catalog / model entries → `ConstantIndex`; tabulated catalog
  glass → `InterpolatedMedium` (`wvls` nm, `rndx`, absorption not written);
  catalog `sellmeier_1` → `SchottGlass` (coefs reordered from paired
  `[B1,C1,B2,C2,B3,C3]` to `[B1,B2,B3,C1,C2,C3]`); `schott`/`laurent` →
  `HoyaGlass` (the same Schott polynomial); `extended_3` → `HikariGlass`.
  Other catalog dispersion formulas (for example `extended_2`, `cauchy`,
  `hartmann`, or Sellmeier/Schott polynomials with an incompatible coefficient
  count) cannot use a matching RayOptics vendor class: they are evaluated on a
  241-point wavelength grid (the glass's declared `wavelength_range_min`/`max`
  when present, else 200–2000 nm) and written as `InterpolatedMedium` with a
  warning; if sampling fails, `ModelGlass` nd/vd is the fallback. An unknown
  glass key is warned and exported as air.
- Fields use one `FieldSpec` type: dominant class chooses object `angle`,
  object `height`, image `height` (paraxial) or `real height` (a real-height
  majority); mixed field classes/kinds are warned. Angle fields write
  `(x, y) = normalized direction · angle`; height fields write the height in
  Y. Vignetting writes `vux/vuy/vlx/vly` from the CODE V-compatible factors
  (`vux = compression_x − decenter_x`, etc.); a `tangent` component is warned
  and dropped. Field weights are preserved and `_value` is the maximum field
  magnitude. `is_wide_angle` is false.
- `spectral_region` writes wavelengths in nm, weights, the 0-based
  `reference_wvl` and `coating_wvl`; `pupil` maps the effective aperture to
  `object epd`, `image f/#` or `object NA`. With no aperture stated, the
  stop's clear diameter is exported as the entrance-pupil diameter (or 1 mm
  with a warning when no stop diameter exists). `defocus` is zero.
- `ro_version` is `0.9.12`, `system_spec._dimensions` is `mm`, and the title
  is the config name.

## Limitations (reported on stderr)

- ZEMAX, CODE V and OSLO export folded mirrors (`reflect: true`) as transmit
  surfaces — those formats do not get Optiland's `is_reflective` mapping.
- Zernike aspheres (`asphere_zernike`) export as sphere + conic.
- OSLO cannot represent conics, aspheres or decenters (exported as spheres) and
  carries a single config.
- Object-height (finite-conjugate) fields export to ZEMAX (`FTYP 1`) and
  Optiland (`ObjectHeightField`); CODE V and OSLO skip them with a warning.
- Optiland export writes per-surface decenters and fold mirrors at
  their absolute poses into `geometry.cs`/`is_reflective`, drops coatings and
  absorption, writes Zernike surfaces as sphere + conic, drops a phase
  surface's even-polynomial base and its design wavelength/efficiency (warned),
  writes holographic elements without their phase (warned), writes a model
  glass with no Abbe number (and the constant-index `OPTILAND_IDEAL_*` catalog
  entries) as `IdealMaterial`, writes unsupported catalog dispersion formulas
  as a sampled DataMaterial table (warned), leaves the object plane at
  infinity with a warning when object-height fields carry no finite
  `object_z`, and writes MultiConfiguration `links: []`.
- RayOptics `.roa` export is single-config only (RayOptics stores one
  `OpticalModel` per file; only config 0 unless `--config` selects another),
  warns and exports Zernike surfaces as sphere + conic, samples unsupported
  catalog dispersion formulas as `InterpolatedMedium` tables (falling back to
  `ModelGlass` nd/vd if sampling fails), drops vignetting tangent and trailing
  image-surface thickness, and warns/uses air for unknown glass keys.
  Decenters are re-expressed as equivalent physical `decenter` poses rather
  than preserving the source `DecenterData` dtype
  (`bend`/reverse/dec-and-return) or step grouping. ZEMAX, CODE V and OSLO
  cannot represent `thin_lens`, `radial_polynomial`, `phase_fresnel` or
  `holographic` elements: they warn and export a plane/sphere or omit the
  phase.
- Multiple decenter steps on one surface collapse to the first (CODE V `DAR`
  carries one block per surface; consecutive ZEMAX `COORDBRK` surfaces would
  otherwise be dropped on re-import).
- Per-config fields/wavelengths differences use the first config's values in ZEMAX/CODE V/OSLO (Optiland preserves them per configuration).
- Ruby export preserves all document sections, but comments and YAML formatting are not carried; DSL-builder defaults (`type: sphere`, `material: AIR`, glass `type: model`) and `{key: NAME}` material spellings normalize to equivalent forms when the script runs.
- ZEMAX writes `configs[0].wavelengths[].value` as `WAVL` in micrometres and
  `configs[0].wavelengths[].weight` as `WWGT`; `PWAV` is the 1-based position
  of `chief.reference_wavelength` in that table. CODE V writes the same data
  as `WL` (nanometres), an integer `WTW` ratio normalized from the relative
  weights, and `REF`, and declares millimetre lengths with `DIM M`.

## Examples

```sh
rayweave export --format zemax < system.yaml > out.zmx
rayweave export --format codev < system.yaml > out.seq
rayweave export -o out.zmx < system.yaml | rayweave plot -o lens.svg
rayweave export --format oslo --config config1 < system.yaml > out.len
rayweave export --format optiland < system.yaml > out.json
rayweave export --format rayoptics < system.yaml > out.roa
rayweave export --format ruby < system.yaml > out.rb
rayweave macro out.rb > roundtrip.yaml
rayweave export -o out.roa < system.yaml | rayweave plot -o lens.svg
```

Round-trip: `rayweave export --format codev < system.yaml | rayweave import --format codev`

See also [`docs/import.md`](import.md) for the reverse direction.
