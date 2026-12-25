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
rayweave import --format rayoptics < lens.roa > system.yaml
```

## Options

| Flag | Description |
|---|---|
| `--format zemax\|oslo\|codev\|optiland\|rayoptics` | input format (required; the format is never inferred from the content or a file name) |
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
| Optiland | JSON `StandardGeometry`/`Plane`, `EvenAsphere`, `OddAsphere`, `ThinLensInteractionModel`, `PhaseInteractionModel` (`RadialPhaseProfile`), `Material`/`IdealMaterial`/`AbbeMaterial`/`DataMaterial`, `RadialAperture`, single Optic or MultiConfiguration | `sphere`, `asphere_polynomial`, `radial_polynomial`, `thin_lens`, `phase_fresnel`, multiple configs |
| RayOptics | `.roa` json_tricks JSON: `Spherical`/`Conic`/`EvenPolynomial`/`RadialPolynomial` profiles, `ThinLens` interfaces, `DiffractiveElement` (`radial_phase_fct`) and `HolographicElement` phase elements, catalog/model/constant/interpolated media | `sphere`, `asphere_polynomial`, `radial_polynomial`, `thin_lens`, `phase_fresnel`, `holographic` phase element |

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
| `OddAsphere` (`radius`, `conic`, `coefficients`) | `radial_polynomial`: `coefficients[i]` multiplies `r^(i+1)` (the conic base uses `radius`/`conic`) |
| `interaction_model` `ThinLensInteractionModel` (`focal_length`) | `thin_lens` with `thin_lens_kind: optiland` and `focal_length` in mm (the plane geometry is kept; a non-plane geometry is warned and flattened). Traced with Optiland's `ThinLensInteractionModel` direction formula, including its small off-axis difference from the RayOptics holographic thin lens |
| `interaction_model` `PhaseInteractionModel` with `RadialPhaseProfile` (`phase_type: radial`, `coefficients`) | `phase_fresnel` with `norm_radius: 1`, `phase_coefficients[i] = -coefficients[i]`, `diffraction_order: 1` and `design_wavelength: 0` (efficiency 1). Other phase profile types are warned and imported without their phase; reflective phase models are warned and imported as transmissive; a non-plane geometry is kept |

Decenter/tilt coordinates are imported for every surface in the surface group.
A tilted or shifted non-mirror surface does not bend the coordinate frame of
the following surfaces (each surface carries its own absolute `cs`), which
matches RayWeaver's surface-scope `decenter` steps. Reflective surfaces become
RayWeaver fold mirrors: the fold step flips the beam frame for the following
surfaces, while the absolute pose of every surface (including absolute-
coordinate folded layouts with zero thicknesses) is still reproduced.

Optiland's system aperture (`EPD`, `imageFNO`, `objectNA`) limits the entrance
pupil; when the stop surface has no aperture of its own, the import marks
`chief.pupil.stop_reference: true` and uses `paraxial_entrance_pupil` chief rays
so that the stop remains an aiming reference rather than an extra clipping
iris. Named `Material` glasses carry no dispersion coefficients in the JSON;
supply an AGF catalog with `--glass-dir` / `--glass-file` for exact dispersion,
otherwise the built-in nd/vd approximation is used.

Other unsupported features are reported on stderr and imported best-effort
rather than silently approximated: other geometry types (freeform, toroidal,
NURBS, Zernike, grating/other phase profiles, …) are imported as a sphere when a
radius/conic exists; coatings, BSDFs, pickups, solves, apodization,
object-space telecentricity, polarization and extra sequences are not imported
(resolved surface values are kept); a multi-configuration `links` list
(cross-config pickups) is not imported; and a document with a `version` other
than the supported `1.0` (or MultiConfiguration `1`) is read best-effort with a
warning.

## RayOptics `.roa`

RayOptics native files are `json_tricks` JSON written by
`OpticalModel.save_model`: objects use
`{"__instance_type__": ["module", "Class"], "attributes": {...}}`, numpy
arrays can carry an `__ndarray__` wrapper, and Python's `allow_nan` tokens
(`Infinity` / `NaN`, for example in the derived `specsheet`) are accepted.
Only `optical_model.attributes` prescription fields are read:
`seq_model.ifcs` / `gaps`, `optical_spec`, `system_spec` and `profile_dict`;
derived sections (`parax_model`, `ele_model`, `part_tree`, `specsheet`, ...)
are ignored.

The `ifcs[0]` object interface is RayWeaver's implicit surface 0, so each
remaining interface `ifcs[i]` becomes RayWeaver surface ID `i`; the last one
is the image plane. Consequently `seq_model.stop_surface` maps directly to
`chief.pupil.stop_surface`. Gap `gaps[i].thi` is the signed thickness after
surface `i` (RayOptics stores odd-reflection gaps negative; the importer
converts them to positive unfolded thicknesses in the fold model) and
`gaps[0].thi` is the object distance (negative `object_z` for finite-conjugate
object-height fields). `system_spec._dimensions` is converted
to mm from `m`, `cm`, `in` or `ft` when stated (lengths, curvatures,
diameters, field heights and asphere coefficients); unsupported unit names
are warned and read as mm.

| RayOptics `.roa` | RayWeaver |
|---|---|
| profile `Spherical` (`cv`), `Conic` (`cv`, `cc`) | `sphere` (`curvature`, `conic`) |
| profile `EvenPolynomial` (`cv`, `cc`, `coefs`) | `asphere_polynomial` (RayOptics `coefs[0]` is the `r²` term, dropped with a warning when nonzero; the rest map to `r⁴...` `coefficients`) |
| profile `RadialPolynomial` (`cv`, `ec`, `coefs` or legacy `coef1..coef10`) | `radial_polynomial` with conic `ec - 1` and `coefs[i]` multiplying `r^(i+1)` (odd and even terms preserved; unit-scaled) |
| other profiles (toroids, Zernike, ...) | warned and fall back to a sphere using `cv`/`cc` |
| `ThinLens` interface (`_power`, `phase_element.ref_wl`) | `thin_lens` with `focal_length = scale / power` (mm) and `design_wavelength` from `ref_wl` nm (550 nm default); traced as RayOptics' ideal thin-lens phase element, including its chromatic scaling and backward trace. A non-default `phase_element` point/virtual configuration is stored in `holographic` and used by the trace |
| `Surface` `phase_element` `DiffractiveElement` with `phase_fct_name: radial_phase_fct` (`coefficients`, `ref_wl`, `order`) | `phase_fresnel` with `phase_coefficients[i] = -2π·coefficients[i]/ref_wl_mm`, `norm_radius: 1`, `design_wavelength = ref_wl` and `diffraction_order = order`; the surface's Spherical/Conic/EvenPolynomial profile (curvature, conic, even coefficients) is kept as the phase surface's base geometry and coefficients are unit-scaled. Other phase functions and non-Surface bases are warned. RayOptics' phase element replaces interface refraction, whereas RayWeaver refracts by the surface then applies the phase; they agree on an air/plane diffractive surface (the common case), and RayWeaver applies both refraction and phase on a curved/immersed one |
| `Surface` `phase_element` `HolographicElement` (`ref_pt`, `ref_virtual`, `obj_pt`, `obj_virtual`, `ref_wl`) | the surface's `holographic` element (`ref_pt`/`obj_pt` converted to mm, virtual flags preserved) and `design_wavelength = ref_wl` nm (550 nm default); the surface geometry is kept unchanged. Traced with RayOptics' two-point hologram phase relation including wavelength scaling and backward trace |
| `interact_mode` `transmit`; `dummy` / `phantom` | transmissive surface / plane best-effort (phantom warned) |
| `interact_mode` `reflect` | `reflect: true` plus the canonical fold step (`decenter: [{tilt: [0, 180, 0], scope: both}]`), positive unfolded thickness and the folded-beam-frame profile: the curvature and even-asphere coefficients flip sign on odd reflection parity. The physical mirror pose is placed before the fold step and following surfaces are re-expressed in the folded frame, so tilted/folded mirrors trace the same physical layout |
| `decenter` (`DecenterData`: dtype `decenter`, `dec and return`, `bend` or `reverse`, `dec`, `euler`, `rot_mat`) | RayWeaver `decenter` steps reproducing the surface's physical pose; `rot_mat` is used when present, otherwise the euler angles give `Rx(-α)·Ry(-β)·Rz(γ)` (degrees). Translations are converted to mm, multi-axis poses become ordered steps, and the `decenter` / `dec and return` / `bend` / `reverse` before/after transform semantics match RayOptics. A decenter on the object interface is warned and ignored |
| `max_aperture` (semi-diameter) | clear `diameter = 2·max_aperture` (converted to mm) |
| `clear_apertures`: one centered `Circular` | clear `diameter = 2·radius` |
| other `clear_apertures` (non-circular, offset, obscured, multiple) and `edge_apertures` | warned; fall back to `max_aperture` |
| gap medium `Air` | air |
| gap medium `ModelGlass` (`n`, `v`) | inline model glass `nd`/`vd` (missing V-number becomes a constant-index glass with a warning) |
| gap medium `ConstantIndex` (`n`, `label`) | catalog glass with the constant dispersion formula (`label`, or `RAYOPTICS_CONSTANT_<n>` when unnamed) |
| gap medium `InterpolatedMedium` (`wvls` nm, `rndx`, `label`) | tabulated glass with wavelengths converted to mm; absorption `kvals` is warned and dropped |
| gap medium `SchottGlass`/`OharaGlass` (Sellmeier coefficients stored as `B1,B2,B3,C1,C2,C3`) | catalog `sellmeier_1` glass, coefficients paired `B1,C1,B2,C2,B3,C3` |
| gap medium `HoyaGlass`/`SumitaGlass` | catalog `schott` glass (`A0 + A1λ² + A2λ⁻² + ... + A5λ⁻⁸`) |
| gap medium `HikariGlass` | catalog `extended_3` glass |
| gap medium `CDGMGlass` (`interp_formula` `sellmeier` or Schott) | catalog `sellmeier_1` (paired `K1,L1,...`) or `schott` glass |
| unknown medium type | warned and treated as air |
| `spectral_region` `wavelengths` (nm), `spectral_wts`, `reference_wvl` (0-based) | wavelengths in mm, weights, `chief.reference_wavelength` |
| `pupil` `_key` `["aperture","object","epd"]` / `["aperture","image","f/#"]` / `["aperture","object","NA"]` | `chief.aperture` entrance-pupil diameter / f-number / numerical aperture; other combinations are warned and ignored |
| `field_of_view`: `key` object angle, object height, image `height` (paraxial), image `real height` | `angle_deg`, `height` + `object_z`, `image_height` with `image_height_kind` `paraxial` / `real` |
| field `_x`/`_y` (legacy `x`/`y`), `wt`, `is_relative` (`value` scales the fields) | field value, weight, `direction` (when off-axis or negative Y) and relative fields scaled to absolute values |
| field `vux`/`vuy`/`vlx`/`vly` | `fields[].vignetting` with the same conversion as CODE V (`decenter = (lower − upper)/2`, `compression = (upper + lower)/2`) |
| field legacy `vdx`/`vdy`/`vcx`/`vcy`/`van` | used when the canonical `vux`/`vuy`/`vlx`/`vly` factors are absent or all zero: `decenter = vdx/vdy`, `compression = vcx/vcy`; `van` maps to the vignetting `tangent` in both forms |
| `is_wide_angle: true` | warned; fields are imported in the paraxial convention |

Non-core profiles and interface types, and unsupported interaction modes, are
warned as described above; mirror surfaces are imported as ideal fold mirrors
(a non-air mirror medium is warned and dropped). `ThinLens` extra metadata
(`ref_index`, `bending`, `label`) is not stored; the optical power,
construction wavelength and any non-default `holographic` source points are
preserved. A `HolographicElement` on a mirror is warned and ignored.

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
fraction-of-pupil convention. The `chief` and `analysis wavefront` commands apply it as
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
rayweave import --format rayoptics < lens.roa > system.yaml
```

See `samples/` for imported designs and the `import` demo flows.
