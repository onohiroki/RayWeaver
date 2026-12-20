# `rayweave import` — import external lens files

Converts a lens file from another optical design tool into RayWeaver's YAML
format (multi-config format). If the lens data includes field angles, chief
rays and marginal rays are computed automatically so the output can be piped
directly into `rayweave trace` and `rayweave plot`.

```
rayweave import --format zemax < lens.zmx > system.yaml
rayweave import --format oslo  < lens.len > system.yaml
rayweave import --format codev < lens.seq > system.yaml
rayweave import --format optiland < lens.opt > system.yaml
```

## Options

| Flag | Description |
|---|---|
| `--format zemax\|oslo\|codev\|optiland` | input format (required; the format is never inferred from the content or a file name) |
| `--config-id name` | config id in the output YAML (default `config1`) |
| `--config-name name` | config display name (default `Config1`) |
| `--no-chief` | skip automatic chief ray computation |
| `--glass-dir dir` | load an AGF glass catalog from a directory (for resolving glass names) |
| `--glass-file FILE` | load an extra AGF glass catalog file (repeatable) |

## Supported surface types

| Format | Input keywords | RayWeaver surface type |
|---|---|---|
| ZEMAX | `STANDARD`, `EVENASPH` | `sphere`, `asphere_polynomial` |
| OSLO | `SRF` (`RD`/`TH`/`GL`/`AP`/`CV`), `NXT` | `sphere` |
| CODE V | `RDY`/`THI`/`GLA`/`K`/`CIR`/`STO`; `ASP`/`A..J` | `sphere`, `asphere_polynomial` |
| Optiland | JSON `StandardGeometry`/`Plane`, `EvenAsphere`, `Material`/`IdealMaterial`/`AbbeMaterial`/`DataMaterial`, `RadialAperture`, single Optic or MultiConfiguration | `sphere`, `asphere_polynomial`, multiple configs |

Conic constants (`K`, `CON`, `CONI`) map to the `conic` field. Even asphere
polynomial coefficients (`A`/`B`/`C`/`D`/`E`/`F`/`G`/`H`/`J`, `A4`/`A6`/
`A8`/`A10`/`A12`) map to the `coefficients` array of `asphere_polynomial`.
CODE V `CCY` is a variable/control-designation keyword, not the conic constant,
and is ignored. CODE V glass names use the `NAME_MANUFACTURER` spelling
(`NBK7_SCHOTT` for `N-BK7`); the importer strips the separators and the
manufacturer suffix when resolving the built-in glass dictionary, so the
dispersion is recovered without an AGF catalog.

## Optiland native JSON

Optiland's native format is JSON written by `save_optiland_file`
(`Optic.to_dict` / `Optic.from_dict`, schema `version: 1.0`) or by
`MultiConfiguration.to_dict` (`version: 1`, `configurations[]`, `links[]`).
It is the only format whose object plane is explicit: the first surface group
entry is an `ObjectSurface` and becomes RayWeaver's implicit surface 0; the
remaining surfaces (including the image plane) get surface IDs `1..n`. A
MultiConfiguration's first entry is RayWeaver's base config (`config1`); the
additional entries become `config2..configN` with their own surfaces, fields,
wavelengths, stop and aperture. Cross-configuration pickup links are not
imported (each configuration's resolved values are used) and are warned.

The loader accepts Python's `allow_nan` JSON tokens (`Infinity` /
`-Infinity` for plane radii and infinite object distances), since Optiland
writes those for ordinary systems.

| Optiland JSON | RayWeaver |
|---|---|
| `aperture.type` `EPD` / `imageFNO` / `objectNA` | `chief.aperture` entrance pupil diameter / F-number / numerical aperture |
| `aperture.type` `float_by_stop_size` (`value`) | the stop surface clear `diameter` (when the surface has no `RadialAperture`); no `chief.aperture` brightness is set, matching the stop-size aperture definition |
| `fields.field_definition.field_type`: `AngleField`, `ObjectHeightField`, `ParaxialImageHeightField`, `RealImageHeightField` | field type angle, object height (with `object_z` from the ObjectSurface `z`), image height (`image_height`, with `image_height_kind: paraxial|real` preserved) |
| field `x`/`y`/`weight`; `vx`/`vy` | field angle or height / weight; `vignetting` compression factors `compression_x = vx`, `compression_y = vy` |
| `wavelengths[]` `value`/`unit` (`nm`, `um`, `mm`)/`weight`, `is_primary` | `value` in mm and `weight`; primary ↔ `chief.reference_wavelength` |
| `geometry.cs` `x`/`y`/`z`, `rx`/`ry`/`rz` (radians, `R = Rz·Ry·Rx`; `reference_cs` composed) | `decenter` steps relative to the nominal surface frame (tilt in degrees). Multi-axis poses use ordered steps because one RayWeaver step composes `Rx·Ry·Rz`; a single-axis decenter/tilt collapses to one step. Surfaces after a decentered one keep their own axis, matching Optiland's absolute per-surface coordinate systems, including absolute-coordinate files (zero thickness → `shift.z`) |
| `interaction_model.is_reflective: true` | `reflect: true` plus the canonical fold step (`decenter: [{tilt: [0, 180, 0], scope: both}]`). The surface's physical pose is placed first and the fold step is appended last; following surfaces are re-expressed in the folded beam frame. The mirror's curvature stays in Optiland's local frame, so its absolute pose (and reflected rays) match the source |
| `material_post.type` `Material` (name) | catalog glass key (resolved by the AGF catalog or built-in fallback) |
| `material_post.type` `AbbeMaterial` (`index`/`abbe`) | inline model glass (`nd`/`vd`). `AbbeMaterialE` is approximated as d-line with a warning |
| `material_post.type` `IdealMaterial` (`index`, `absorp`) | constant-index catalog glass `OPTILAND_IDEAL_<n>`; nonzero absorption is dropped with a warning |
| `material_post.type` `DataMaterial` (`definition.dispersion`) | self-contained `glass_catalog.entries` entry keyed by the material name: tabulated n → `type: tabulated` with the table in mm; formula 1/2 → Sellmeier 1 (squared/direct resonance, constant term 0, up to 3 pairs); formula 3 matching Laurent/Schott or AGF Extended3 exponents → `laurent`/`extended_3`; formula 5 matching Cauchy exponents → `cauchy`; other formulas are sampled into a 241-point tabulated n table over the stated `wavelength_range_um` (or the document wavelength range) with a warning. Extinction (`k`) is not supported and is dropped with a warning |
| surface `aperture.type` `RadialAperture` | clear `diameter = 2·r_max`; `r_min > 0` (obscuration) is warned and dropped |
| surface `is_stop` | stop surface (`chief.pupil.stop_surface`) |
| `StandardGeometry` `radius`/`conic`, `Plane`, `EvenAsphere` `coefficients` | sphere + conic, plane, `asphere_polynomial` (Optiland's list starts at `r²`; that leading term is dropped with a warning when nonzero and the rest maps to RayWeaver's `r⁴...` coefficients) |

Decenter/tilt coordinates are imported for every surface in the surface group.
A tilted or shifted non-mirror surface does not bend the coordinate frame of
the following surfaces (each surface carries its own absolute `cs`), which
matches RayWeaver's surface-scope `decenter` steps. Reflective surfaces become
RayWeaver fold mirrors: the fold step flips the beam frame for the following
surfaces, while the absolute pose of every surface (including absolute-
coordinate folded layouts with zero thicknesses) is still reproduced.

Other unsupported features are reported on stderr and imported best-effort
rather than silently approximated: other geometry types (freeform, toroidal,
NURBS, Zernike, gratings, …) are imported as a sphere when a radius/conic
exists; coatings, BSDFs, pickups, solves, apodization, object-space
telecentricity, polarization and extra sequences are not imported (resolved
surface values are kept); a multi-configuration `links` list (cross-config
pickups) is not imported; and a document with a `version` other than the
supported `1.0` (or MultiConfiguration `1`) is read best-effort with a warning.

## ZEMAX fields and vignetting

ZEMAX field data is read from both the legacy slot rows (`XFLN`/`YFLN`,
`FWGN` weights) and the modern 2016+ rows (`XFLD`/`YFLD`, `FWGT` weights). The
values are interpreted by the system field type `FTYP[0]`:

| FTYP | ZEMAX meaning | RayWeaver field |
| --: | --- | --- |
| `0` | Angle (deg) | `angle_deg` (+ `direction` when `XFLD` ≠ 0) |
| `1` | Object height | `height` + `object_z` (object distance = surface-0 thickness) |
| `2` | Paraxial image height | `image_height` (chief ray resolved to that height) |
| `3` | Real image height | `image_height` |

Only the first `FTYP` value is used: the trailing values are internal
compatibility flags, not per-field field types. Field weights (`FWGN`/`FWGT`)
map to `fields[].weight`.

A field imported as `image_height` (FTYP 2 or 3) is resolved to its field angle
through the entrance pupil of the imported system. If the imported system cannot
form that height at any angle, the field is **skipped** rather than imported at
the closest reachable one (which would hand the pipeline a chief ray for a field
the imported document does not ask for), and the skip is reported on stderr —
the same rule as `vignette` and the optimisers. `chief` and `zoom` treat the
same situation as a hard error instead, because they measure the field.

ZEMAX vignetting factors (`VDXN`/`VDYN`/`VCXN`/`VCYN`/`VANN`) are imported per
field as `fields[].vignetting` (`decenter_x`, `decenter_y`, `compression_x`,
`compression_y`, `tangent`) — an entrance-pupil ellipse clip in the ZEMAX
fraction-of-pupil convention. The `chief` (and `wavefront`) commands apply it as
a per-field entrance-pupil grid mask, so spot diagrams, PSF and wavefront
sampling honor the vignetted pupil. The legacy 24-slot `WAVM` wavelength table
is truncated at its trailing fill run (the unused-slot placeholder value is not
imported as real wavelengths); modern files use `WAVL`/`WWGT` directly. ZEMAX
`FNUM` and `ENPD`/`ENVD` set the F-number / entrance-pupil diameter used for
stop-aperture sizing when the file carries no per-surface diameters.

## CODE V vignetting and zoom

CODE V field vignetting (`VUX`/`VLX`/`VUY`/`VLY`, slot-aligned per field) is
imported as `fields[].vignetting` (ZEMAX convention). The four marginal-ray
factors convert via

```
decenterY = (VLY - VUY)/2     decenterX = (VLX - VUX)/2
compressionY = (VUY + VLY)/2  compressionX = (VUX + VLX)/2
```

Multi-config CODE V files use zoom positions: a `ZOOM n` header plus `ZOO
<code> S<n> <v1> ... <vn>` rows (surface data: `RDY`/`THI`/`K`/`CIR`/`A..J`)
and `ZOO VUY|VLY|VUX|VLX F<n> <v1> ... <vn>` rows (per-field vignetting). The
base geometry is zoom position 1; positions 2..n become separate configs. Per-
config field vignetting lands in each config's `fields[].vignetting`.

## Output

Writes a YAML document with a `configs[0]` section (id/name from the flags)
containing the converted `surfaces`. Unless `--no-chief` is given and the input
carries field data, a `chief_rays[]` section (per-field chief rays, pupils, spot
stats) plus a `rays` section carrying the marginal rays is added so the result
can be piped into `rayweave trace`.

Glass names found in the lens file are resolved against `--glass-dir` (AGF
catalog) or carried through as catalog entries. When `--glass-dir` is given,
the written YAML's `glass_catalog.directory` records it so the downstream
pipeline (`chief` / `trace` / `optimize` / …) resolves the same AGF catalog
without re-passing the flag.

## Examples

```sh
rayweave import --format zemax < lens.zmx > system.yaml
rayweave import --format oslo  < lens.len | rayweave trace
rayweave import --format zemax < lens.zmx | rayweave plot -o lens.svg
rayweave import --format optiland < lens.json > system.yaml
```

See `samples/` for imported designs and the `import` demo flows.
