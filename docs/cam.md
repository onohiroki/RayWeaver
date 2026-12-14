# `rayweave cam` — first-order cam solve

Solves the **cam** of a multi-config (zoom) system: the airspaces between the
moving groups, one set per position, so that every position reaches its target
EFL while the paraxial focus lands on one image plane pinned to a fixed Z. It is
a **first-order** solve — paraxial only, no ray tracing, no merit — so it is
fast and bit-deterministic, and it belongs *before* `optimize` / `escape`: `cam`
lays the zoom out, then the optimizer gives it the aberrations.

```
rayweave cam [--config ID] [--wl MM] [--max-iter N] [--tolerance MM]
             [--min-airspace MM] [--infer] [--verbose] [--glass-dir DIR]
             < system.yaml
```

## Options

| Flag | Description |
|---|---|
| `--config ID` | solve only this position (a selector, not a setting — nothing is written back) |
| `--wl MM` | reference wavelength in mm for the paraxial solve (default: `chief.reference_wavelength`, else `0.00058756`, the same default `paraxial` uses); written back into `chief.reference_wavelength` |
| `--max-iter N` | solver iteration cap (default: `cam.max_iterations`, else 50); written back into `cam.max_iterations` |
| `--tolerance MM` | convergence tolerance on every residual, in mm (default: `cam.tolerance`, else `1e-9`); written back into `cam.tolerance` |
| `--min-airspace MM` | lower bound every cam airspace must stay at, in mm (default: `cam.min_airspace`, else 0 = no bound); written back into `cam.min_airspace` |
| `--infer` | infer `cam.surfaces` / `cam.targets` from the document's optimization declarations when they are absent or stale; the concrete values are written back and `infer` is cleared |
| `--verbose` | print one line per accepted iteration to stderr |
| `--glass-dir DIR` | AGF glass catalog directory |
| `--glass-file FILE` | AGF glass catalog file (repeatable) |

## Input

Standard multi-config system YAML plus a `cam:` section:

```yaml
configs:
  - id: wide
    active: true
    fields:   [ ... ]          # not used by the solve
    wavelengths: [ ... ]       # not used by the solve
    surfaces: [ ... ]          # the layout this position starts from
  - id: tele
    active: true
    surfaces: [ ... ]

cam:
  surfaces: [5, 8, 11, 16]     # each lists the surface whose FOLLOWING airspace is solved
  targets:                     # one target per solved position
    - {config: wide, efl: 28.0}
    - {config: tele, efl: 70.0}
  image_plane: 17              # optional, resolved (see below)
  image_plane_z: 110.067       # optional, resolved (see below)
  hold_image_plane: true       # optional, default true
  max_iterations: 50           # optional
  tolerance: 0.000000001       # optional
  motion_weight: 0             # optional, default 0
  min_airspace: 0.2            # optional floor for every cam airspace (mm)
  max_airspace: 0              # optional ceiling for the internal airspaces (mm)
  infer: false                 # optional; read surfaces/targets from the document
```

| Field | Meaning |
|---|---|
| `surfaces` | the cam surfaces. For each ID, the airspace that **follows** it — that surface's `thickness` — is a variable, in every solved config. These are the group separations (and the back focus) the cam barrels carry. Required. |
| `targets` | one `{config, efl}` per position that is solved. `efl` is a **magnitude** (positive), compared against the absolute value of the paraxial EFL. Required. |
| `image_plane` | image-plane surface ID. It must be the **last** surface of every solved config, because the paraxial trace reads the last surface as the image plane. Resolved as `cam.image_plane` → `chief.reference_surface` → the last surface of the first solved config. |
| `image_plane_z` | the Z that plane is **held at**. Resolved as `cam.image_plane_z` → the current image-plane vertex Z of the **first solved config** (with several positions solved, the first is the reference the others are moved to — one detector). |
| `hold_image_plane` | `true` (default) also drives the image-plane position to that Z. `false` leaves the plane free, so each position settles wherever its EFL and focus put it — useful to learn where the planes *want* to be. |
| `max_iterations`, `tolerance` | solver controls, mirrored by `--max-iter` and `--tolerance`. |
| `motion_weight` | YAML-only solver control (no flag), see below. |
| `min_airspace` | floor every cam airspace stays above (mm, default 0). A seed search passes the document's value through unchanged; its own `min_gap` is a seed gate, not a cam setting. A position whose geometry needs a gap below the floor is reported as not converged, so a mechanically impossible cam is visible instead of silently accepted. |
| `max_airspace` | YAML-only ceiling for the internal cam airspaces (mm, default 0 = none); the back focal distance is exempt, because a position focuses by extending it. Without the ceiling the solve can drift to a degenerate layout (one huge group gap and a collapsed back focus) that meets the paraxial EFL but cannot form the field. |
| `infer` | when true, read `surfaces` / `targets` out of `optimization` before solving, write the concrete values back and clear the flag. See *Inferring the declaration*. |

Only **active** configs are solved, and `--config` narrows that further. Every
solved position must have a target; a `cam.targets` entry naming a config that is
not solved is ignored.

### Inferring the declaration

A campaign artefact often states the cam intent in `optimization` instead of a
`cam:` section: thickness variables name the gaps and `efl` constraints name the
targets. `--infer` (or `cam.infer: true`) reads them:

- **`cam.surfaces`**: the surfaces of active thickness variables
  (`optimization.variables`, `shared_variables` bindings and
  `local_variables`), keeping only those whose following airspace is **air** in
  every solved position — a glass centre thickness is not a cam gap. If there
  are no such variables, the airspaces whose thickness differs across the
  active configs are used.
- **`cam.targets`**: each solved position's active `efl` equality constraint.
  A position without one keeps a declared target; only when neither exists does
  it fall back to the current `|EFL|`, with a warning.
- **`cam.min_airspace`**: adopted from the variables only when *every* thickness
  variable declares the same positive minimum. A mixed declaration (0.2 and 0,
  for example) is reported and left unset; pass `--min-airspace` to choose one.

An inferred field wins over a declared one and the replacement is reported:
`--infer` repairs a stale declaration rather than silently merging. The output
keeps the concrete `surfaces` / `targets` and omits `infer`, so the next stage
reads a normal declaration. The input file is never modified.

Without `--infer`, a document with no `cam.surfaces` fails with a hint naming the
candidate surfaces, which can be copied into the section.

### Minimum airspace

`cam.min_airspace` (or `--min-airspace`) is a single global floor: an airspace is
a thickness, so the solver's step is clipped to keep every cam variable at or
above it, and a position that cannot converge from there is reported with a
"lower bound" warning. It is global on purpose — per-surface minimums are a
declaration the solver does not carry. `--max-travel` is different: it caps the
**stroke** between positions, not the absolute thickness.

When a cam airspace is also an active thickness variable, `cam` warns once: with
`optimization.cam_solve` the cam overrides it every evaluation; without it a
later `optimize` moves the cam solution away.

## Output

The solved airspaces are written back into `configs[].surfaces[].thickness` (the
same contract as `scale`), and a `cam_result:` section reports the solve. Read
it back as tables with `rayweave list cam` (see
[list.md §12](list.md#12-cam-section--cam-solve-and-cam-prune-results)), which
also renders the `cam` declaration and a `cam prune` report:

```yaml
cam_result:
  image_plane_z: 43.0
  wavelength: 0.00058756
  converged: true                  # true only when EVERY position converged
  configs:
    - config: wide
      efl_target: 22.8             # the magnitude that was asked for
      efl: 22.800000000012837      # signed paraxial EFL (negative after an odd reflection count)
      image_plane_z: 42.999999999994685
      focus_z: 42.99999999998204   # where the axial focus landed
      residual_efl_mm: 1.28e-11    # |EFL| − target
      residual_focus_mm: -1.26e-11 # focus − plane; positive = focus falls beyond the plane
      residual_image_plane_mm: -5.3e-12
      iterations: 4
      converged: true
      airspaces:
        - {surface: 2, from: 12.0,  to: 14.948537, delta: 2.948537}
        - {surface: 4, from: 10.0,  to:  4.915710, delta: -5.084290}
        - {surface: 6, from:  4.0,  to:  6.135753, delta: 2.135753}
  strokes:                         # present when 2+ positions are solved
    - surface: 2
      values:
        - {config: wide, thickness: 14.948537}
        - {config: mid,  thickness: 13.465778}
        - {config: tele, thickness: 12.690697}
```

`strokes` is the cam curve as a table, not a fit: one row per cam variable, each
listing the solved thickness at every position in config order. Fed to a
machinist, those are the slot positions the barrel must carry (interpolate
between them for intermediate focal lengths).

The image plane is written back too, so a `cam` output document records the
detector it was solved onto: `cam.image_plane`, `cam.image_plane_z` and
`cam.hold_image_plane` always carry the resolved values.

## What it does and does not solve

Per position the solve drives three residuals to zero:

1. the **EFL error** — the paraxial EFL magnitude minus the target,
2. the **defocus** — the back focal distance from the last refracting surface
   minus the airspace from it to the image plane (zero exactly when the axial
   focus sits on the plane),
3. the **image-plane position error** — when the plane is held.

The unknowns are the cam airspaces, so a position with more airspaces than
conditions spends the extra freedom on the **minimum-motion** solution (see
`motion_weight` below). A position with **too few** is reported as
`converged: false` with its residuals, so "this cam surface set cannot hold a
fixed detector" is visible rather than hidden behind a lucky-looking answer — and
the best layout found is still written back, so the pipeline can keep going.

What it does **not** do:

- **No aberrations.** The lens is not ray traced; spot size, vignetting and the
  merit are untouched. Run `optimize` / `escape` afterwards.
- **No f-number control.** The stop diameter is not a cam variable, so the
  working f/# drifts as the EFL changes. A constant-f/# zoom needs the stop
  diameter (or an iris) on the cam as an extra variable and condition — that is
  outside this command. A cam airspace at or before the stop surface also moves
  the stop itself between positions; `cam` warns about that, because the pupil
  and the f-number follow it.
- **No powers.** The curvatures and glasses are fixed. If a target is out of
  reach, the fix is a different group power or total track, not a bigger cam
  step; the reported residual shows by how much.
- **No focus cure for a raw seed.** A starting layout whose paraxial focus is
  far from its image plane (common in a raw, merit-free seed) cannot be pulled
  onto a fixed plane by moving spacings alone at a fixed total track. Run with
  `hold_image_plane: false` first to see where the focus *wants* to be, then
  rebalance the powers.

## `motion_weight`

`0` (the default) makes every Newton step the **smallest** that reduces the
residuals, so the solved layout stays as close to the input as the conditions
allow — the minimum-motion cam. A positive value adds an explicit Tikhonov pull
toward the input airspaces, which competes with the conditions: the solve then
settles with the residuals above the tolerance (and is reported as not
converged). It is a probe — "how little motion could this take?" — not the normal
mode.

## Examples

```sh
# Solve every active position onto one plane and read the summary
rayweave cam < zoom.yaml > solved.yaml

# Just the cam curve, one line per variable
rayweave cam < zoom.yaml \
  | rayweave query --each 'cam_result.strokes[]:surface,values[].thickness'

# Solve one position only, from YAML to YAML
rayweave cam --config tele < zoom.yaml | rayweave zoom --config tele

# Probe where the planes want to be (no fixed detector)
rayweave cam < zoom.yaml > free.yaml \
  && rayweave query --each 'cam_result.configs[]:config,image_plane_z,residual_focus_mm'
```

A typical verification is `cam` followed by `zoom`: `zoom` re-derives each
position's first order from the written-back surfaces, so
`cam | zoom` shows the EFLs and the one image-plane Z that the solve achieved,
independently of the `cam_result` block.

When every target is reachable the summary reads, for example:

```
$ rayweave cam < zoom.yaml 2>&1 >/dev/null
=== Cam solve: 3 position(s) ===
  image plane Z 43.000000 mm (surface 7), wavelength 0.00058756 mm
  config0      EFL    22.8000 (target    22.8000)  focus -1.26e-11  plane -5.31e-12   4 iters
  config1      EFL    24.2000 (target    24.2000)  focus -1.49e-10  plane -4.60e-11   3 iters
  config2      EFL    25.7000 (target    25.7000)  focus -7.05e-13  plane -5.76e-13   4 iters
```

and when one is not, that position is marked and explained instead:

```
  wide         EFL    39.3015 (target    28.0000)  focus -1.17e+01  plane -6.91e+00  29 iters  NOT CONVERGED
rayweave[cam]: Warning: cam did not converge for wide (EFL off 11.3 mm, focus off -11.7 mm, image plane off -6.91 mm)
rayweave[cam]: Warning: wide: a cam airspace is at its lower bound — the barrels cannot reach this EFL with a fixed image plane here
```

## Cam inside `optimize`

`cam` lays the zoom out; `optimize` must keep that linkage while it moves the
shared elements. Set `optimization.cam_solve: true` and every merit evaluation
re-solves the document's `cam:` airspaces first, so a DLS step cannot trade an
airspace against the EFL targets:

```yaml
optimization:
  cam_solve: true          # requires a cam: section with surfaces and targets
  shared_variables: [...]  # the elements every position shares
```

- The cam surfaces are **not** variables: the solve owns those thicknesses, and
  a DLS column that perturbs a shared curvature sees the airspaces absorbed back
  onto the targets. A cam surface that is also a (local) `thickness` variable
  prints a warning, because the solve overrides it on every evaluation.
- The solve runs inside `applyVariables`, which stays pure: it reads the
  document's `cam:` settings and the trial geometry and returns new surfaces, so
  the finite-difference Jacobian stays deterministic.
- A position whose cam solve fails keeps the layout the variables produced, so
  the merit reports the resulting EFL error instead of hiding it; `optimize`
  still warns about unsatisfied `efl` constraints at the end.
- `back_focus_solve` and `cam_solve` both write the back-focus thickness. The
  cam runs last and wins (it holds one detector across the positions), so use
  one or the other.

## Pruning the cam surface set

`cam prune` reduces `cam.surfaces`: it chooses which airspaces must stay
variables, fixes the rest at one thickness, and re-solves the reduced cam. It is
a subcommand of `cam` (`rayweave cam prune`), so it reads the same
document and writes the same `cam_result`.

~~~sh
rayweave cam prune [--count N | --min-count] [--keep IDS] [--freeze IDS]
                   [--max-travel MM] [--fix reference|search|keep]
                   [--variables deactivate|keep|remove]
                   [--min-airspace MM] [--infer]
                   [--config ID] [--wl MM] [--max-iter N] [--tolerance MM]
                   [--verbose] [--glass-dir DIR] < zoom.yaml
~~~

| Flag | Description |
|---|---|
| `--drop-one` | drop exactly one airspace (the **default** mode) |
| `--count N` | keep `N` airspaces |
| `--min-count` | find the fewest airspaces that still converge |
| `--keep IDS` | surface IDs that must stay variables |
| `--freeze IDS` | surface IDs that must be fixed (they count towards the target) |
| `--max-travel MM` | reject a candidate whose kept airspaces need a longer stroke |
| `--fix POLICY` | fixed value for a dropped airspace: `reference` (default), `search` or `keep` (see below) |
| `--variables MODE` | repair the thickness variables of a dropped airspace: `deactivate` (default), `keep` or `remove` (see below) |
| `--min-airspace MM` | the cam floor used to score candidates (default: `cam.min_airspace`, else 0) |
| `--infer` | infer `cam.surfaces` / `cam.targets` before pruning (same rules as `cam --infer`) |
| `--infer-airspaces` | use every airspace of the solved positions as the candidate pool (image plane excluded), then prune; targets/min as `--infer`. CLI-only: in YAML, list the IDs in `cam.surfaces`. |
| `--config ID` | score only this position (a selector; the `cam.surfaces` change is document-wide) |
| `--wl`, `--max-iter`, `--tolerance` | the cam solver settings, as for `cam` |
| `--verbose` | rank analysis and every candidate on stderr |
| `--glass-dir DIR` | AGF glass catalog directory |
| `--glass-file FILE` | AGF glass catalog file (repeatable) |

The candidate pool is `cam.surfaces`. `--infer-airspaces` is a CLI action that
replaces it with every airspace (air after the surface, present in every solved
position, image plane excluded, ID order) and then prunes; the output records
the concrete pool, so there is no YAML flag.

A chosen airspace before the stop surface moves the stop plane between
positions; the gap after the stop changes the stop-to-next spacing. Both are
reported, because `cam` solves EFL, focus and the image plane but not the
f-number.

The choice is **not** "the airspace that moved least". The default cam is the
minimum-norm solution, which moves an effective airspace *least*, so little
motion is a reason to keep it, not to drop it. Every candidate subset is
re-solved from the document and scored:

1. every position converges,
2. no airspace sits at the configured floor (`cam.min_airspace`, 0 by default)
   and no internal airspace needs to exceed `cam.max_airspace` (0 = no
   ceiling); a candidate that the floor blocks, or whose travel exceeds the
   ceiling, is rejected like a non-converged one (the ceiling is reported as
   `hit_ceiling`, not as a rejection reason of its own),
3. the stroke the kept airspaces need across the positions (largest, then sum),
4. the total change from the input layout — the tie-break that decides a
   single-position run, where every stroke is zero.

A dropped airspace keeps **one** thickness in every solved position, so it
becomes a fixed spacer, and the reduced set is solved and reported in
`cam_result`.

On success the document carries the reduced `cam.surfaces`, the fixed
thicknesses in `configs[].surfaces[].thickness`, a `cam_prune:` section and the
reduced `cam_result:`:

~~~yaml
cam_prune:
  applied: true
  mode: drop-one
  surfaces: [2, 4, 6]            # the kept variables
  dropped:
    - {surface: 99, fixed_thickness: 7.474269}
~~~

When no candidate is feasible the reduction is **not** applied: the document's
`cam.surfaces`, targets and thicknesses stay exactly as they were (an inferred
declaration from `--infer` is not written either; it appears only in the
report), a minimal section reports the set the search considered and why, and
the command still exits 0 so a pipeline continues:

~~~yaml
cam_prune:
  applied: false
  mode: drop-one
  reason: 'no candidate converges (best: keep [4 6], max residual 0.694 mm)'
  surfaces: [2, 4, 6]
~~~

The reason is also on stderr, and no `cam_result` is written in that case. The
input file is never modified: like every pipeline stage, the document goes to
stdout.

### Variables and links

A dropped airspace is no longer a cam variable, so a thickness variable that
still drives it is stale — and harmful. On the next `--infer` it would put the
gap back into `cam.surfaces`, and a later `optimize` would move the "fixed"
spacer. `cam prune` repairs them (`--variables`):

- `deactivate` (default): set `active: false` on `optimization.variables`,
  `shared_variables` and `local_variables` entries whose thickness target is a
  dropped surface. The entry is kept for inspection.
- `keep`: leave them active and warn; use this to inspect a reduction before
  committing to the optimization change.
- `remove`: delete the entry.

A shared variable is one value across configs, so one fixed binding fixes the
whole variable. `variable_links` that source a repaired variable are repaired
too, transitively: the optimizer silently applies a dangling link as zero, so
leaving one behind would inject a bogus value. The repair is skipped when
`--fix keep` left the dropped gaps moving, and when the reduction was not
applied.

When an airspace that remains a cam variable is also an active thickness
variable, both `cam` and `cam prune` warn: with `optimization.cam_solve` the
cam overrides it every evaluation, without it `optimize` moves the cam
solution away.

### Modes and how far the set can shrink

A position with `hold_image_plane: true` has three conditions (EFL, focus,
image-plane Z), so it needs three **independent** airspaces; with the plane free
it needs two. Dropping below that cannot converge, and the search reports it.

- `--drop-one` evaluates every single removal: exact for that step, and
  repeated runs are a greedy path.
- `--min-count` enumerates subset sizes from small to large and stops at the
  first feasible one: global, but limited to 12 cam surfaces (the enumeration
  is exponential).
- `--count N` evaluates the `N`-subsets directly.

A **redundant pair** — two airspaces the paraxial trace sees only through their
sum, such as a zero-power plane splitting one gap — shows up in the rank
analysis as a Jacobian rank below the column count; one of the pair can be fixed
without losing a condition, and the travel tie falls back to the surface order.

### `--fix`

- `reference` (default) fixes a dropped airspace at the value the **first
  solved position** solved it to — the same position that defines the held
  image-plane Z.
- `search` samples the span the full solve asked of the airspace and keeps
  the value with the best score.
- `keep` leaves each position's own thickness in place, so the dropped
  airspaces still move between positions. It answers "what if I stop solving
  these?" without pretending they are fixed spacers.

When only some positions are solved (`--config`, or inactive configs), the
other configs keep their own thickness; the command warns, because
`cam.surfaces` is one list for the whole document and a fixed spacer has to
be one value everywhere.

### What it does not do

- It does not change `cam.targets`, the aperture or the powers. A set that
  cannot be reduced needs a different power/track distribution, not a smaller
  cam.
- It does not size or check anything mechanical beyond the stroke span; the
  barrels, slots and clearances remain the designer's.

## Method

[methods/cam.md](methods/cam.md) derives the residuals, the regularised
Gauss-Newton iteration, the trust region, the thickness-floor active set and the
determinism contract. The paraxial first order itself is
[paraxial.md](paraxial.md) / [methods/paraxial.md](methods/paraxial.md).
