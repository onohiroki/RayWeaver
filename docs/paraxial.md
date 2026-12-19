# `rayweave paraxial` — first-order analysis

Performs a paraxial (first-order) ray trace and cardinal analysis: effective
focal length, principal points, focal points, entrance/exit pupils, f/numbers
and (for finite conjugates) magnification.

```
rayweave paraxial [--wl MM] [--config ID] [--glass-dir DIR] < system.yaml
```

## Options

| Flag | Description |
|---|---|
| `--wl MM` | reference wavelength in mm for the trace (default: the document's `chief.reference_wavelength`, else `0.00058756`); written back into `chief.reference_wavelength` |
| `--config ID` | select a config by id (multi-config mode); defaults to `configs[0]` |
| `--glass-dir DIR` | AGF glass catalog directory |
| `--glass-file FILE` | AGF glass catalog file (repeatable) |
| `--wavelengths W1,...` | explicit colour sweep (mm); overrides `paraxial.wavelengths` |
| `--wavelength-set S` | colour sweep set: `design` (config wavelengths with weights), `spectral` (document `spectrum`) or `custom` |

A colour sweep evaluates the same system at every set member and adds
`paraxial_result.wavelengths[]` (EFL, BFL, f/#, NA and normalised weight) plus
`paraxial_result.color`: the axial-colour shifts `BFL(λ) − BFL(ref)`, the
secondary spectrum (largest departure from the F–C BFL line) and the weighted
white EFL/BFL. Without a sweep the command keeps its reference-wavelength-only
behaviour.

```sh
rayweave paraxial --wavelength-set design < lens.yaml
```

```yaml
paraxial:
  object_height: 10.0
  wavelength_set: design       # or wavelengths: [0.00048613, 0.00065627]
```

The reference wavelength sets the glass index (nd at that wavelength) for every
paraxial quantity, so it shifts the focal length with dispersion — useful for a
quick Abbe check of a design, and for reading a config's first order at F/d/C:

```sh
for wl in 0.00048613 0.00058756 0.00065627; do
  rayweave paraxial --wl $wl < lens.yaml \
    | rayweave query -r paraxial_result.focal_length
done
```

## Input

Standard system YAML (`glass_catalog` + `configs[].surfaces`). Optional:

```yaml
paraxial:
  object_height: 10.0        # object height in mm (0 = infinite conjugate)
```

When piped after `rayweave chief`, the `chief_rays` section is used for the
entrance-pupil location and the field-of-view (half angle of view).

## Output

Augmented YAML with a `paraxial_result:` section:

| Field | Meaning |
|---|---|
| `focal_length` | effective focal length (mm) |
| `image_space_f/#` | working f-number |
| `inf_conj_image_space_f/#` | infinite-conjugate f-number |
| `entrance_pupil_diameter` / `entrance_pupil_location` | mm / mm from first surface |
| `exit_pupil_diameter` / `exit_pupil_location` | mm / mm from last surface |
| `magnification` / `minification` | lateral mag / 1\|mag\| (finite conjugate) |
| `half_angle_of_view` | degrees (from chief rays, if present) |
| `total_track` | mm, first to last surface (image plane) |
| `first_focal_length` / `second_focal_length` | front / rear focal lengths |
| `first_principal_focus` | mm from first surface |
| `first_principal_point` | mm from first surface |
| `second_principal_focus` | BFL in mm from last surface |
| `second_principal_point` | mm from last surface |
| `wavelengths[]` | colour-sweep rows: `value`, `label`, `weight`, `focal_length`, `second_principal_focus`, `image_space_f_number`, `image_space_na` |
| `color.axial_color[]` | `BFL(λ) − BFL(reference)` in mm |
| `color.secondary_spectrum_mm` | largest departure from the F–C BFL line |
| `color.white_focal_length` / `white_back_focal` | weighted white EFL / BFL |
| `element_roles` | per-lens-element glass-role classification (`surface_ids`, `phi`, `y`, `w`, `role` = `dominant`\|`compensating`\|`neutral`, `nd_target`, `vd_target`, plus `nd_actual`/`vd_actual`) — the same judgement the optimizer's `glass_role` merit kind uses |
| `marginal_heights` | the infinite-conjugate paraxial marginal ray's normalised height at every surface (1 at the first). A sign change before the image plane is an intermediate image; `seed` rejects one by default. |

`element_roles` is always populated: it is computed from the surface groups
before the marginal-ray trace's early returns, so it is present even when that
trace degenerates. (`internal/paraxial.GlassRoles` maps its records onto
`types.ElementRole`, because the `types` package cannot import `paraxial`.)

## Examples

```sh
rayweave paraxial < samples/us2645157-input.yaml
rayweave chief < lens.yaml | rayweave paraxial

# Read one quantity with query
rayweave paraxial < lens.yaml | rayweave query -r paraxial_result.focal_length

# Read the glass-role classification per element
rayweave paraxial < lens.yaml | rayweave query -r paraxial_result.element_roles[1].role
rayweave paraxial < lens.yaml | rayweave query --each 'paraxial_result.element_roles[]:surface_ids,role,vd_target'
```

## Method

The first-order theory and the ray-transfer/power-matrix approach used here are
described in [methods/paraxial.md](methods/paraxial.md).
