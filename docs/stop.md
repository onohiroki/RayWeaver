# `rayweave stop` — convert between the entrance-pupil plane and a real stop

`stop` converts a document between the two ways it can state where the
entrance pupil is. An **action is required**:

| Action | Conversion | Writes |
|---|---|---|
| `stop insert` | stated entrance-pupil plane → `aperture_stop` | a real plane stop surface; `stop_insert_result` |
| `stop remove` | `aperture_stop` → stated entrance-pupil plane | deletes the stop surface; `stop_remove_result` |

An entrance pupil is a **plane in object space and a diameter**, not a stop
plane. The surfaces in front of a physical stop image it, so a stop placed at
the pupil plane with the pupil diameter would change the delivered beam. Both
actions preserve the beam, the F-number and the per-field vignetting
definitions, which the command verifies with a chief-ray pass before and after.

`chief.aperture` is a separate setting (the brightness): `insert` keeps it and
re-solves the stop's clear diameter from it, and `remove` keeps it while
declaring the plane the stop imaged.

## Usage

```sh
rayweave stop insert [--config ID] [--anchor rear|front] [--id N] [--wl MM]
                     [--glass-dir DIR] [--no-verify] [--dry-run]
                     < lens-with-entrance-pupil.yaml > lens-with-stop.yaml

rayweave stop remove [--config ID] [--wl MM] [--glass-dir DIR]
                     [--no-verify] [--dry-run]
                     < lens-with-stop.yaml > lens-with-entrance-pupil.yaml
```

`rayweave stop` without an action is an error; so is an unknown action. Help is
split the same way: `rayweave help stop` is the overview,
`rayweave help stop insert` and `rayweave help stop remove` are the details.

Typical workflow — pull a minimum out of a global search, clean it, give it a
physical stop, and convert it back:

```sh
rayweave escape extract --index 0 < run.yaml \
  | rayweave clean \
  | rayweave stop insert \
  | rayweave paraxial

rayweave stop remove < stopped.yaml | rayweave paraxial
```

## Options

| Flag | insert | remove | Description |
|---|---|---|---|
| `--config ID` | ✓ | ✓ | reference config (default: the first config). For `insert` its stop plane is solved and the other configs follow it; for `remove` its plane is the document-level `chief.pupil`. |
| `--anchor rear\|front` | ✓ | — | (insert) the other configs keep the distance to the surface **behind** (default) or **in front of** the stop. `front` is an error when the reference stop becomes the first surface. |
| `--id N` | ✓ | — | (insert) surface ID for the inserted surface (default: one above the largest existing ID). |
| `--wl MM` | ✓ | ✓ | reference wavelength for the paraxial solve. Written back to `chief.reference_wavelength` only when the flag is given. |
| `--glass-dir DIR` | ✓ | ✓ | AGF glass catalog directory. |
| `--glass-file FILE` | ✓ | ✓ | AGF glass catalog file (repeatable). |
| `--no-verify` | ✓ | ✓ | skip the chief-ray spot-RMS comparison. |
| `--dry-run` | ✓ | ✓ | report the planned conversion without modifying the document. |

`--anchor` and `--id` are insert-only and are rejected by `remove`.

## `stop insert`

`insert` takes a declared `chief.pupil` (mode `entrance_pupil_position`, or the
derived pupil of a document with no declaration) and solves for the plane
inside an air gap whose paraxial image is the requested entrance pupil,
inserting a zero-power plane there. The added surface's clear diameter is the
pupil diameter divided by the front-group magnification.

### Input requirements

- `chief.pupil` must not be an `aperture_stop`: a document that already has a
  physical stop has nothing to materialize (convert it with `stop remove`).
- The entrance pupil needs a position and a diameter. The position comes from
  `chief.pupil` (`entrance_pupil_position` → `axial_position`), or from the
  preparation pass that derives it when no `chief.pupil` is declared. The
  diameter comes from the config's effective `aperture` (its own
  `configs[].aperture`, else `chief.aperture`), or from the derived pupil.
- The stop plane must fall inside an **air gap** before the first fold (a stop
  cannot live inside glass, on an existing vertex, or in the image space).
  An entrance-pupil *position* that is inside glass is fine: the stop itself is
  solved into an air gap whose image is that pupil.
- A folded system is rejected when the stop's entrance pupil would lie beyond
  the first fold, where the unfolded Z is no longer a global coordinate.

### The `stop_insert` section

The placement anchor and the surface ID can be declared in the document; a flag
overrides the YAML value and the effective value is written back.

```yaml
stop_insert:
  anchor: rear   # rear (default) | front
  id: 0          # 0 = one above the largest existing ID
```

### What `insert` writes

- A new plane surface in every config: `type: sphere`, `curvature: 0`,
  `material: AIR`, a fixed `diameter` (the solved clear aperture), `role: stop`.
- `chief.pupil` rewritten to `{mode: aperture_stop, stop_surface: N}`;
  `chief.aperture` is preserved (the brightness specification).
- Per-config pupil positions (`configs[].pupil`) are removed: one physical
  stop replaces them. Per-config brightness (`configs[].aperture`) is kept,
  because each position's clear diameter is solved from its own specification.
- Optimisation variables that targeted the entrance pupil (type
  `entrance_pupil` with params `axial_position` / `vergence` / `diameter`, or the
  flat `entrance_pupil_axial_position` / `entrance_pupil_vergence` /
  `entrance_pupil_diameter`) are removed, together with variable links sourced
  from them. A later `optimize`/`escape` must not move a pupil that is now fixed
  by a physical stop.

### The pupil position as a conjugate

`axial_position` is a distance in mm, but the entrance pupil is a *conjugate*:
its position is the image of the stop through the front group. A variable may
declare the reciprocal instead — `param: vergence`, in 1/mm — which turns the
infinite conjugate (an afocal front group, or a pupil far enough away to be one)
into an ordinary point of the box (0) instead of a pole at the edge of it. The
box is then in 1/mm: `0.01..0.05` is `z = 100..20 mm`, negative values place the
pupil in front of the first surface, and a sample at 0 is written as the finite
1 km cap so the paraxial model never sees an infinity. Every write converts back
to the document's `axial_position`, so the document still states millimetres.
- Explicit ray paths (`rays[].path`, `configs[].rays[].path`,
  `chief.fields[].path`, `trace_single.path`) are updated to visit the new stop
  when they are forward traversals. A non-monotonic (ghost) path is left alone
  and reported.
- Computed result sections (`chief_rays`, `results`, `paraxial_result`, …) are
  stripped exactly like `clean`: they describe the pre-conversion surface list,
  so keeping them would let a later `trace` skip the new stop. The `stop:`
  configuration block is rewritten with the inserted surface's ID, physical Z
  and diameter.
- `stop_insert_result` (below) and refreshed `metadata`.

### Front-of-lens entrance pupil (insert)

When the entrance-pupil position is at or in front of the first surface
(`axial_position <= 0`, or a derived pupil that lands there), the pupil is at
or in front of the first surface. There is no power in front of it, so the stop
plane and diameter are the pupil's own: the stop is inserted as the **new first
surface**, at the pupil plane, with the pupil diameter (magnification 1).

A surface list starts at Z = 0, so the document frame is shifted by
`|axial_position|`: the stop becomes the first surface and the old first
surface moves to `|axial_position|`. Absolute-Z inputs are shifted with it to
keep the same object distances and ray origins:

- `fields[].object_z` (a finite-conjugate field with no explicit `object_z`
  materialises the implicit `-1000` mm plane first),
- `pass_through.coordinate.z`,
- `rays[].initial.origin.z` (top level and per config),
- `trace_single.origin` / `trace_single.aim`,
- `cam.image_plane_z` when set.

`frame_shift_mm` in `stop_insert_result` records the translation.

### Multi-config (zoom) documents (insert)

The reference config's stop plane is solved so its entrance pupil is the
declared `(axial_position, diameter)`. The other configs insert the stop in the
same surface gap with the anchor rule:

- `rear`: `Z_stop' = Z_rear' − (Z_rear − Z_stop)`,
- `front`: `Z_stop' = Z_front' + (Z_stop − Z_front)`.

The clear diameter is computed per config from that config's effective
entrance-pupil diameter (`configs[].aperture` when declared, else
`chief.aperture`): `diameter = EPD_target / m'`, where `m'` is the config's
front-group magnification at the anchored plane. Every position therefore
delivers its stated EPD, but a single physical stop cannot make every zoom
position's **entrance pupil position** equal the model's; each config's
resulting position is reported and a material difference is warned about.

`--anchor front` with a front-of-lens entrance pupil (the reference stop becomes
the first surface) is rejected: the other configs would have no surface in front
of the stop to anchor to.

All configs receive the stop: `chief.pupil.stop_surface` is one document-wide
surface ID, so a stop present in only the reference config would leave the other
positions pointing at a missing surface. Convert a single-config document when
only one position should be affected. There is no barrel-absolute anchor: each
config's Z origin is its own first surface, so "absolute" would be a third
placement rule with no cross-config frame to anchor to.

### Output: `stop_insert_result`

```yaml
stop_insert_result:
  entrance_pupil: {mode: entrance_pupil_position, axial_position: 15, diameter: 12.5}
  anchor: rear
  reference_config: config0
  frame_shift_mm: 0          # > 0 only for the front-of-lens case
  configs:
    - id: config0
      reference: true
      stop_surface: 14
      stop_z: 15.9072        # plane in the output document frame
      stop_diameter: 10.8488 # clear aperture (not the EPD)
      magnification: 1.15220 # EPD / stop diameter
      entrance_pupil_z: 15.0
      entrance_pupil_diameter: 12.5
      ep_z_error_mm: 0
      epd_error_mm: 0
      previous_surface: 6
      next_surface: 7
      gap_front_mm: 5.2072
      gap_rear_mm: 0.7928
  verification:
    fields:
      - {index: 0, before_spot_rms_mm: 0.443053, after_spot_rms_mm: 0.443053}
    max_spot_rms_delta_mm: 0
    max_spot_rms_delta_rel: 0
  warnings: []
```

`entrance_pupil_z` / `entrance_pupil_diameter` are the paraxial entrance pupil
the inserted stop actually delivers; `ep_z_error_mm` / `epd_error_mm` are the
residuals against the declared pupil (zero for the reference config by
construction, and the EPD zero for every config). The verification compares the
reference config's per-field chief-ray spot RMS in the entrance-pupil and
materialized systems. The entrance-pupil position and EPD are preserved by
construction (the residuals report any solve error); the two grids sample the
same first-order beam but on different planes, so a small spot-RMS delta from
pupil aberration is expected, and a large delta means the stop no longer
selects the same rays (check the warning). Other configs deliver the same EPD
but their entrance pupil position follows their own front group, as the
warnings report.

## `stop remove`

`remove` is the exact inverse: it deletes the physical stop surface, folds the
air gap it occupied back into the surface in front of it (or undoes the frame
shift when it was the first surface), and declares the plane its paraxial image
— measured before the removal, so the delivered beam is unchanged.

Unlike `chief --epz`, which only rewrites the declaration and leaves the stop
surface in the beam, `remove` changes the surface list. That is why it also
repairs every setting that named the removed surface.

### Input requirements

- The effective `chief.pupil` (`configs[].pupil` included) must be an
  `aperture_stop` in every config, and every config must name the same
  `stop_surface`. A document with a stated plane has nothing to remove
  (`chief --epz` changes the position without deleting a surface).
- The stop must be a zero-power plane in an air gap: no curvature, no
  coefficients, no decenter/tilt, air on both sides, and a fixed diameter.
  A curved or decentered surface that happens to carry the aperture is refused,
  because deleting it would change the optics.
- `chief.reference_surface` must not be the stop. Neither may
  `psf.reference_surface`, `focus.*.reference_surface`,
  `wavefront.reference_surface`, `optimization.back_focus_solve.reference_surface`
  or `cam.image_plane`.

### What `remove` writes

- The stop surface is deleted from every config. Its air gap is merged into the
  surface in front of it (`previous.thickness += stop.thickness`), so the
  following surfaces keep their physical Z.
- When the stop was the first surface, it is dropped and the absolute-Z inputs
  listed under [Front-of-lens entrance pupil](#front-of-lens-entrance-pupil-insert)
  are shifted **back** by its thickness (the undo of the insert shift).
- `chief.pupil` becomes `{mode: entrance_pupil_position, axial_position: EP Z}`.
  `chief.aperture` is kept; when the document stated no brightness at all, the
  stop's delivered `entrance_pupil_diameter` is written. A config whose
  resolved plane or diameter differs from the reference config gets its own
  `configs[].pupil` / `configs[].aperture` override, so every zoom position
  keeps the pupil it delivered.
- The `stop:` section and every computed result are removed (the surface and
  the ray paths changed), and `stop_remove_result` records the conversion.

### Reference repair

Surface references are IDs, so the surviving surfaces keep theirs; what needs
repair is a reference to the deleted ID. Each change is reported in
`warnings`.

| Setting | Action |
|---|---|
| `rays[].path`, `configs[].rays[].path`, `chief.fields[].path`, `trace_single.path` | the deleted ID is spliced out |
| `chief.pass_through.surface`, `rays[].pass_through.surface` | removed (the chief ray is aimed by the declared pupil) |
| `optimization.variables` / `local_variables` targeting the surface | removed, and variable links sourced from them removed too |
| `optimization.shared_variables[].bindings` | the binding is removed; a shared variable left with no binding is removed |
| `optimization.constraints[]`, `configs[].constraints[]` (`surface` / `back_surface`) | removed |
| `optimization.power_solve.surfaces` | the entry is removed |
| `optimization.merit_schedule.glass_surfaces` | the entry is removed |
| merit `surface_set` (config `merit` and `merit_modes`) | the entry is removed |
| `cam.surfaces` | the entry is removed |
| `asphere_candidate.candidate_surfaces` | the entry is removed |
| `configs[].ray_paths[].stop_surface` | cleared (the path keeps its object/image surfaces) |
| `optimization.back_focus_solve.surface` | reset to `0` (auto-detect), with a warning |

A `reference_surface` (chief, psf, focus, wavefront, back-focus solve) or
`cam.image_plane` that names the stop is an **error**: those settings need a
small real surface that still exists.

### Front-of-lens stop (remove)

If the removed stop is the first surface, the frame shift is undone: the
absolute-Z inputs are shifted by the stop's thickness in the opposite direction
of the insert, and the declared `axial_position` is the stop's paraxial image in
the restored frame. `frame_shift_mm` in `stop_remove_result` is the translation
this command applied (negative of the insert's value).

### Multi-config documents (remove)

The same `stop_surface` ID is deleted from every config (each config's stop
plane may sit in a different gap). The declared `(axial_position, diameter)` is
taken from each config's own resolved pupil, and written as a per-config override
where it differs from the reference config, so a single stop's zoom positions
keep their individual pupils.

### Output: `stop_remove_result`

```yaml
stop_remove_result:
  entrance_pupil: {mode: entrance_pupil_position, axial_position: 15.86, diameter: 19.73}
  reference_config: config0
  frame_shift_mm: 0          # non-zero only when the stop was the first surface
  configs:
    - id: config0
      reference: true
      removed_surface: 7
      removed_z: 16.9165
      removed_diameter: 17.5028
      previous_surface: 6
      next_surface: 8
      merged_thickness: 6.6971
      entrance_pupil_z: 15.8590
      entrance_pupil_diameter: 19.7277
      magnification: 1.1271   # EPD / removed stop diameter
  verification:
    fields:
      - {index: 0, before_spot_rms_mm: 0.062899, after_spot_rms_mm: 0.066868}
    max_spot_rms_delta_mm: 0.00723
    max_spot_rms_delta_rel: 0.0656
    warning: the converted system's chief spot RMS differs by up to 0.0130 mm (8.6%); check the stop conversion
  warnings:
    - 'config config0: surface 7 carried no role: "stop" (the declared pupil named it)'
    - removed the deleted stop 7 from 8 explicit ray path(s)
```

The verification compares the physical stop with the declared plane. A small
delta is expected because an `aperture_stop` samples the grid on the stop clear
aperture while an `entrance_pupil_position` samples the stated plane: the two
are equivalent to first order (same entrance-pupil position and EPD), not ray
for ray under pupil aberration.

## Round trip

`stop insert` followed by `stop remove` restores the surface list (IDs, order
and thicknesses) and the declared pupil, and `remove` followed by `insert`
returns to a physical stop. Settings that `insert` drops — entrance-pupil
variables and the per-config pupil overrides — are not recreated by `remove`;
write them again if the converted document needs them.

## Errors

- no action, or an unknown action,
- `--anchor` / `--id` on `remove`,
- no `chief` section,
- `insert`: `chief.pupil` already an `aperture_stop`; no resolvable entrance
  pupil; a non-positive diameter; no air gap yields the requested pupil (the
  message lists every air gap and the entrance-pupil range it can produce); the
  solved plane falls outside a config's gap; the requested surface ID is already
  used; a fold between the stop and its entrance pupil; `--anchor front` when
  the reference stop is the first surface,
- `remove`: a config is not an `aperture_stop`, configs disagree on
  `stop_surface`, the surface is missing or is not a zero-power plane stop in
  air, a needed reference surface (or `cam.image_plane`) names the stop, the
  stop is `chief.reference_surface`.

## Related

- [chief.md](chief.md) — the entrance pupil (`chief.pupil`,
  `chief.aperture`, `--epz` / `--epd` / `--fnum`) and the chief-ray definitions.
- [paraxial.md](paraxial.md) — the entrance-pupil location and diameter the
  converted document reports.
- [clean.md](clean.md) — the result stripping both actions apply.
- [methods/ray-tracing.md](methods/ray-tracing.md) — surface paths and the
  list-order interaction rule (surface IDs are labels).
