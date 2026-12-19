# Aperture and ray restriction — redesign note

This document is a **design note**. It records what a 35–70 mm varifocal
campaign exposed in the aperture model, the decisions taken for the rewrite,
and the shape it took. Today's behaviour is documented in
[vignette.md](vignette.md), [stop.md](stop.md), [optimize.md](optimize.md),
[chief.md](chief.md), [trace.md](trace.md) and
[merit-and-constraints.md](merit-and-constraints.md); if this note and those
manuals disagree, the manuals and the code are the truth.

## Current status at a glance

Implemented (the code and the manuals are the truth):

- chief.pupil / chief.aperture preparation and types.ResolvedPupil; the
  runtime dynamic pupil is gone.
- Fixed diameter vs fit-managed (omit diameter); auto_aperture is rejected with
  a migration error; a fit pass writes computed_diameter; max_diameter caps a
  fit-managed surface.
- The optimiser never resizes an aperture: the merit reads the declared
  diameters and clips at ClipDiameter(fixedOnly=false) (fixed, else computed,
  else max_diameter; none = no clip). A fixed diameter always clips.
- optimization.grid_margin (launch-grid inflation) and the fit clearance
  (--clearance-mm / vignette.clearance_mm) are separate quantities.

Still open / not implemented (recorded below, not behaviour of the current code):

- The unified RequiredClearAperture sizing kernel and the strict / collect
  trace contract.
- The single prescribed_delivery predicate.
- The image_height policy (re-resolve every evaluation vs freeze the angle),
  the mechanical-limit policy (constraint vs filter), the iris position
  freedom, the zoom max_diameter policy and the vignette command name.

## Status: the entrance-pupil model (implemented)

The pupil half of this note shipped. Its final shape:

- **Two position modes, one runtime pupil.** `chief.pupil.mode` is
  `aperture_stop` (with `stop_surface`) or `entrance_pupil_position` (with
  `axial_position`). The mode is required. A document with no `chief.pupil`
  keeps the preparation pass (the derived entrance pupil); there is no runtime
  dynamic-pupil mode.
- **Brightness is separate.** `chief.aperture` holds exactly one of
  `entrance_pupil_diameter`, `f_number` (`|EFL|/N`) or
  `numerical_aperture` (`1/(2·F/#)`). `aperture_stop` re-solves the stop's
  clear diameter from it; `entrance_pupil_position` uses it as the diameter.
- **A config may override both.** `configs[].pupil` states that position's
  pupil (a different stop or plane) and `configs[].aperture` its brightness;
  the resolver uses the effective declaration per config.
- **One resolver.** `chief.PreparePupil` validates the declaration, images the
  stop through the front group, converts F-number/NA through the paraxial EFL,
  and solves the stop diameter. `chief`, `paraxial`, `list paraxial`,
  `zoom`, the optimiser, the PSF and the constraints all read the resulting
  `types.ResolvedPupil`, so they cannot report different EPDs.
- **CLI.** `--epd` / `--fnum` set the brightness (they do not change the
  mode); `--epz` switches to `entrance_pupil_position`. The
  `--pupil-model-*` aliases and `pupil_model_*` variables are removed and
  rejected with a migration error.
- **`stop insert`** materialises an `entrance_pupil_position` (or the derived
  pupil) as a physical stop and rewrites `chief.pupil` to `aperture_stop`,
  keeping `chief.aperture`; **`stop remove`** deletes that surface again and
  declares its paraxial image.

The sections below are the original campaign note; pupil references in them use
the spellings of the time and are kept as the rationale for the current model.

## Status: the clear-aperture model (implemented)

The clear-aperture half also shipped. Its final shape:

- **The presence of `diameter` is the state.** A declared diameter is fixed
  hardware; a surface without one is fit-managed. There is no `aperture:` key.
- **The solver never sizes a fit aperture.** Optimisation, escape and PSO read
  the declared diameters only; a fit surface's `computed_diameter` is a report
  and is ignored during the solve (only `max_diameter` binds). A declared
  `diameter` variable is ordinary user hardware and is written like any other
  variable. The one iris the solver does solve is an `aperture_stop`'s diameter
  from `chief.aperture` (the pupil model). Automatic fit clear apertures may
  therefore change between designs without the solver chasing them.
- **Fit passes write `computed_diameter`.** `chief --clear-aperture` and
  `vignette` fit every surface except the stop, cap the result at `diameter`
  (fixed) or `max_diameter` (fit), and can `--freeze` the result into a
  fixed diameter.
- **Reports clip in one order:** `diameter`, else `computed_diameter`, else
  `max_diameter`. `trace`, `plot`, `export` and the PSF/wavefront analyses
  see the delivered aperture.
- **`max_diameter` is hardware.** It caps the solver and the fit; alongside a
  `diameter` it is ignored and removed on output.
- **Removed keys are migration errors.** `auto_aperture`,
  `optimization.aperture_margin`, `optimization.aperture_margin_mm` and
  `vignette.margin_mm` name their replacements in the error. The clearance
  default is 0.2 mm.
- **`optimization.aperture_margin` became `grid_margin`.** It only ever
  inflated the launch grid; it does not size a clear aperture.

See [format.md](format.md) for the field table, and [chief.md](chief.md),
[vignette.md](vignette.md), [optimize.md](optimize.md) for the pass behaviour.

## Why

The observations below describe the pre-redesign code and are kept as the
rationale for the model. The status sections above and the manuals are current.

### Five names, three jobs

"The aperture" currently names three document concepts and one measurement
contract:

| Concept | Current spellings | What it is |
|---|---|---|
| aperture geometry | `diameter`, `auto_aperture`, `max_diameter` | the clear glass, and the surface's own ray clip |
| edge / manufacturing | `min_glass_path`, `max_glass_path`, `edge_thickness`, rim clearance (`rim_gap` on the branch that carries it) | a ray-failure or geometric limit that is not the clear aperture |
| pupil / iris | `chief.pupil.stop_surface`, `chief.pupil_model`, the retired dynamic pupil (estimator only) | the incident beam |
| measurement | `vignetting`, `prescribed_vignetting`, `vignetting_factor`, `field_alive`, `pupil_fill`, `min_throughput_ratio`, `beam_clearance`, `ray_validity` | how much of the prescribed beam arrived, and how much room is left |

The first three are hardware or a hardware specification. The last is a
measurement. The current code mixes them: `auto_aperture` is both a request to
size and an exception to the ray clip; `min_glass_path` is a ray-failure
condition that a sizing pass writes onto a surface; the pupil is sometimes a
document section and sometimes a materialized surface.

### Measured symptoms

The campaign (35–70 mm, 8× BK7, one shared 8.75 mm wide entrance pupil,
`|R| >= 40 mm`, one wavelength; untracked run output) produced these. It ran on
the branch that carries the initial-solution search and the `rim_gap` measure;
the aperture lesson does not depend on either.

- The initial-solution handover starts the tele position with a **rim
  clearance of −5.32 mm** at the gap after surface 2: `t = 0.2056 mm`,
  `r = 25.29 mm`, `sag(surface 2) = +3.513`, `sag(surface 3) = −2.017`. The
  vertex gap is +0.21 mm; the rims cross by 5.3 mm.
- A 300-iteration `optimize` on that handover, with `auto_aperture` on and the
  rim-clearance constraints (`rim_gap >= 0.2`) active, converges to
  `wide rim −0.05 mm`, `tele rim −1.10 mm`. Raising the rim weight to 10000
  makes tele worse (−2.40 mm): the constraint is not fixable by weight.
- The same run with `auto_aperture: false` (the handover diameters, shared by
  both positions) converges to `wide rim +0.69 mm`, `tele rim +1.46 mm`, with
  better spots:

| condition | wide rim | tele rim | wide spot (0 / 15 / 21.6 mm) | tele spot |
|---|---|---|---|---|
| auto, rim weight 1000 | −0.05 | −1.10 | 0.101 / 0.148 / 0.524 | 0.166 / 0.063 / 0.211 |
| auto, rim weight 10000 | +1.08 | −2.40 | 0.084 / 0.148 / 0.420 | 0.098 / 0.058 / 0.135 |
| fixed apertures | **+0.69** | **+1.46** | **0.077 / 0.099 / 0.298** | **0.065 / 0.026 / 0.086** |

- A 40-exploration `escape` smoke on the fixed-aperture document found 7
  feasible minima; the best kept `wide rim +0.20`, `tele rim +0.21`, tele fill
  1/1/1.

### Where the complexity came from (before the redesign)

The list describes the model the campaign exposed; the current model is above.

1. **One field, two roles.** `diameter` is declared hardware, but
   `auto_aperture: true` lets the solver overwrite it. Nothing in the document
   says which value `trace`, the merit or the saved file will use.
2. **Per position during the solve, shared at save.** `ComputeConstraints`
   restores and sizes the apertures per config; `FinalApertures` and
   `validationSurfaces` write the maximum over every config. A point can pass
   the solve's rim check and fail the saved document's.
3. **Two sizing kernels.** The per-evaluation sizing uses a coarse unclipped
   envelope (`sizeAutoApertures` → `fieldExtents`); the final sizing uses the
   `chief.BeamEnvelope` with a denser grid and different
   exclusions. They are documented as agreeing, but they are not one function,
   and a sampling or policy difference is visible as a diameter change between
   the merit and the save.
4. **The mechanical check depends on the thing being optimized.** The campaign's
   rim clearance is measured at `r = min(d_front, d_back)/2` and the sag grows
   with `r²`, so growing the aperture by a few percent moves the required
   vertex gap by millimetres. With auto sizing the constraint is a moving,
   quadratic target; when the required gap exceeds the airspace box, DLS
   converges with a violation no weight can remove.
5. **Auto sizing is an upper envelope, not the requirement.** `sizeAutoApertures`
   measures every field and every config wavelength, ignoring aperture
   clipping, and adds a physical margin. The union is larger than any single
   beam: in the campaign the fixed (wide-beam) diameters still delivered tele
   fill 1/1/1, so the "needed" diameter was smaller than the envelope the
   constraints were judged against.
6. **The iris is a mode, not hardware.** `chief.pupil_model` is a first-class
   document section with its own optimization variables, and `stop` converts it.
   After the conversion the frame moves, so surface-numbered variables mean
   something else. The virtual pupil is a *specification* of where the iris
   should be, not a second kind of iris.
7. **Survival is defined five times.** A gate, a merit term, a constraint and
   the global-search classification each recompute "the fraction of the
   prescribed pupil that survived"; the grids carry different margins, and the
   classification tolerates a 1 % constraint error while the merit does not.
   `beam_clearance` is a clearance in mm, not a ratio, but it is documented and
   exempted as if it were another survival number.
8. **Ray restriction is a pile of skip flags.** `SkipApertureCheck`,
   `SkipAutoApertureCheck`, `SkipGlassPathCheck`, `Lenient`, `VirtualMiss` and
   `IncludeErrorSurfaces` encode "measure", "trace" and "diagnose" as
   combinations. The fit, the merit and the diagnostic each choose a different
   combination, so "what the fit measured" and "what the merit sees" are not one
   code path.
9. **`image_height` fields freeze their angle.** `optimize` resolves the field
   angle from the declared image height once, then optimizes; when the geometry
   moves, the delivered height drifts and the merit scores a field the delivered
   document does not form. What the pupil delivers depends on which field the
   run thinks it is tracing.

## Decision: retire the dynamic pupil

**The design state is exactly two: a physical stop, or a virtual entrance
pupil.** The dynamic pupil is not a third state. It is an **estimation method**
used once to prepare a document that prescribes neither.

### Preparation rule

When a document has no `chief.pupil.stop_surface` and no `chief.pupil_model`:

1. Run the current dynamic-pupil estimator once: the chief-ray crossing, the
   low-angle probe and the beam-aware fixed-aperture cap.
2. If the estimator identifies a single fixed surface as the limiter, set
   `chief.pupil.stop_surface` to that surface. This is the preferred result: the
   hardware already exists, and declaring the stop preserves it.
3. Otherwise write a virtual entrance pupil with the estimated axial position
   and diameter:
   `chief.pupil: {mode: entrance_pupil_position, axial_position}` plus
   `chief.aperture: {entrance_pupil_diameter}`.
4. If no fixed aperture limits the beam at all, stop and ask for an explicit
   EPD or F-number. Do not invent a pupil from the first surface.
5. Record the estimate in the output (`pupil_derive_result`: source, probe Z,
   per-field estimate, spread, warnings). The schema is provisional; the
   provenance is not.

The estimator belongs in a **preparation pass**, not during a solve. Once
the document has a stop or a virtual pupil, every command sees only that
prescription. `vignette`, the aperture fit and `optimize` never re-estimate the
pupil. Until the preparation is persisted, an unprepared document is derived
in memory at the chief-grid call (see **Implementation status**); the samples
declare their stops so their runs do not depend on that fallback.

### Why not keep it as a mode

- It is not a physical stop. It is a per-field crossing, so it moves with the
  field and cannot be manufactured as one iris.
- It is self-referential with aperture sizing: the pupil is measured from the
  beam, the beam is clipped by the diameters being fitted, and the fit changes
  the pupil it measured against.
- It makes "the prescribed pupil" ambiguous. The denominator becomes the probe,
  the fixed-aperture cap, or the per-field crossing depending on the caller —
  the origin of the `vignetting` / `prescribed_vignetting` split.
- It needs a heuristic toolkit (centroid-only chief ray, ≤ 3 fixed-point
  iterations, a 1° probe, fallbacks). That is an estimator, not a hardware
  model.
- A zoom needs one shared pupil; per-field inferred pupils make it hard to say
  which surface is the limiter.

### Consequences

- The `centroid` chief-ray definition loses its "only choice for a stop-free
  system" role. After preparation the default is the prescribed-pupil
  definition (`vignetting_centre`, which equals `entrance_pupil_centre` when
  the field declares no vignetting).
- `vignette` sizes against the prescribed pupil, so the fit is not circular.
- `paraxial` no longer needs a dynamic-pupil mode: a prepared document has a
  stop or a virtual pupil, while a document without `chief` keeps its
  first-order-only behaviour.
- `zoom` is prepared once at document level. A zoom whose front group changes
  may need per-config pupil models; that is an open question, not a reason to
  keep the dynamic mode.

### Implementation status

The dynamic-pupil retirement and the entrance-pupil model are implemented:

- `types.PupilConfig` (`chief.pupil`) selects the position mode and
  `types.ApertureConfig` (`chief.aperture`, `configs[].aperture`) states the
  brightness. `types.ValidateInput` rejects the removed keys.
- `chief.PreparePupil` is the single resolver: it validates the declaration,
  images the stop through the front group, converts F-number/NA through the
  paraxial EFL, and solves the stop diameter. It returns a
  `types.ResolvedPupil` that every consumer reads.
- `DeriveEntrancePupil` locates a physical stop candidate (`IdentifyStopSurface`)
  or the estimated aperture plane, images it through the front group
  (`paraxial.EntrancePupil` / `EntrancePupilAtPlane`), and returns the derived
  entrance pupil for a document that declares none. There is no runtime
  dynamic-pupil branch.
- The optimiser re-resolves the pupil each iteration (`UpdatePupils`), so a
  ratio brightness (F-number / NA) re-solves the stop diameter as the EFL
  moves.
- The sample files declare their stops with
  `chief.pupil: {mode: aperture_stop, stop_surface: N}`, so their runs do not
  depend on the estimator.
- `docs/chief.md`, `docs/stop.md`, `docs/vignette.md`, the method notes and
  the sample README describe the current model.

Current limitation: the derived pupil is not written back to the document, so
an unprepared stop-free optimization re-derives it at each pupil update. The
samples declare their stop to avoid this. Still design targets: a written
`pupil_derive_result`, a standalone `pupil derive` pass, the unified
`RequiredClearAperture` kernel, the `strict` / `collect` trace policy, and
the single `prescribed_delivery` predicate.

## Target model

**The document holds hardware; the solver is a declared sequence of passes; one
measurement contract serves every consumer.**

### Three document concepts

| Concept | Fields | Rule |
|---|---|---|
| aperture geometry | `diameter` (mm), `max_diameter` (mm), `computed_diameter` (output, mm) | a declared `diameter` is hardware; omitting it makes the surface fit-managed; `max_diameter` is a deliberate hardware cap; a fit pass writes `computed_diameter` |
| edge / manufacturing | `min_glass_path`, `max_glass_path` on the element entry; `edge_thickness`, rim clearance | a ray-failure or geometric limit; never sized by an aperture fit |
| pupil / iris | `chief.pupil.stop_surface` (physical), `chief.pupil_model` (specification for `stop`), or the preparation result above | the incident beam; exactly one representation after preparation |

- There is no implicit aperture stop. A document that prescribes neither a stop
  nor a virtual pupil is prepared by the estimation pass; it does not run with
  a third mode.
- `role: "stop"` remains inert metadata; the stop is `chief.pupil.stop_surface`.
- A virtual pupil is an input specification, not an optimization variable and
  not an aperture-fit target. It may drive exploration; `stop` materializes it
  once before final hardware or validation.

### Aperture is a value; fit is a pass

- A surface either declares a `diameter` (fixed hardware) or declares none
  (fit-managed). `trace`, the merit, the constraints, the diagnostics and the
  saved document read the fixed diameter; a fit-managed surface has no fixed
  clip and only `max_diameter` binds.
- A fit pass writes `computed_diameter`; it never writes `diameter`. The solver
  ignores `computed_diameter`, and the Jacobian sees the same apertures the
  merit does. This is the separation that lets exploration change the beam
  without the aperture fit chasing it inside DLS.
- Fit passes:
  - `chief --clear-aperture` — one shot (iterated to settle), `--freeze`
    turns the result into hardware;
  - `vignette` — iterative, with the delivery report, `--freeze` likewise.
- The fit writes `computed_diameter = 2 × (extent + clearance)`, capped by
  `diameter` on a fixed surface and by `max_diameter` on a fit surface. It
  writes every surface except the stop (the reference/image plane gets a
  footprint report).
- `max_diameter` is a hardware cap, never a fitted value; it caps the solver
  as well as the fit. When it binds, the run reports it; the surface is a
  deliberate limiter, not a surface the fit sized. On a surface that also
  declares `diameter`, `max_diameter` is ignored and removed from the output.
- What the fit measures and what it skips:

| Surface | Fit target | Clips the solver | Report |
|---|---|---|---|
| stop | no | yes | defines the beam |
| reference / image | yes (footprint) | yes (fixed) or no (fit) | a wide field is supposed to spread |
| fixed `diameter` | report only | yes | user hardware; a deficit is a warning or a constraint |
| fit-managed (no `diameter`) | yes | no (only `max_diameter`) | `computed_diameter`; a binding cap is reported |
| stop-free tightest fixed | no | yes | the preparation identifies it as the stop candidate |

The earlier draft used `aperture: fixed | fit` and wrote `diameter` from the
fit. The implementation dropped the extra key: the presence of `diameter` is
the state, and the fit result lives in `computed_diameter` (see
[format.md](format.md)). `optimize` never resizes an aperture.

### One sizing kernel, explicit policy (not yet implemented)

`RequiredClearAperture(surfaces, fields, wavelengths, grid, pupil, policy)`
returns the required clear radius per surface. It replaces the three current
measurements.

The kernel's fixed properties are not policy, because they are what makes the
measurement correct:

- the height is the **surface-local** radius, the quantity the tracer clips on
  (not a global `max(|X|,|Y|)` bounding box, which under-reads an off-axis
  footprint);
- the reached prefix of a ray that fails later still counts — one undersized
  aperture downstream must not starve the surfaces before it;
- the surfaces being fitted are open during the measurement, while fixed
  apertures, the stop and the edge path stay closed;
- every field and every declared/evaluated wavelength is enveloped; a shared
  element takes the union.

Policy is explicit and per call: the target set, the physical clearance
(`clearance_mm`), the wavelength set, the grid density, and whether the fit
writes one value per position or the maximum over positions.

`chief --clear-aperture`, `vignette`, the optimizer's fit and the diagnostics
all call this kernel. A test must assert that the same document and policy give
the same diameter from all of them.

**Two margins, two names.** `optimization.grid_margin` (a launch-grid
inflation, clamped to ≥ 1.0) and the fit clearance (`--clearance-mm` /
`vignette.clearance_mm`, a physical clearance in mm, default 0.2) are different
quantities. They are the renamed `aperture_margin` / `aperture_margin_mm`; the
fit clearance was consolidated on the 0.2 mm default.

### One trace contract (not yet implemented)

A trace result carries a structured stop reason: `{kind: aperture | edge_path |
miss | total_internal_reflection, surface}`. A caller no longer infers "where it
stopped" from a truncated surface list.

Two independent axes replace the skip-flag combinations:

- `strict | collect` — stop at the first violation, or record it and continue
  (for measurement and diagnosis);
- `AperturePolicy` — `all | fixed_only | ignore`; `EdgePolicy` — `enforce |
  ignore`. A geometric miss has its own continuation policy.

The normal trace is `strict + all + enforce(edge)`. A beam measurement is
`collect + fixed_only + enforce(edge)`. The old `SkipApertureCheck`,
`SkipAutoApertureCheck`, `SkipGlassPathCheck`, `Lenient`, `VirtualMiss` and
`IncludeErrorSurfaces` become shims over these; a new measurement does not add
another skip flag. Because the fit and the merit use one contract, "the fit
measured it" and "the merit sees it" cannot diverge by a flag combination.

### One survival predicate, named auxiliaries (not yet implemented)

The primary number is **`prescribed_delivery`**: the fraction of the full
prescribed pupil that survives the stop, the fixed apertures and the edge
constraints. It is computed once per (config, field, wavelength set) from the
same trace contract.

- Gates (`min_throughput_ratio`), `vignetting_factor`, `field_alive`,
  `pupil_fill`, the `zoom` report and the `escape` / `pso` classification all
  read `prescribed_delivery`.
- Clearance is the same envelope in millimetres:
  `clearance = surface_radius − beam_extent`. `beam_clearance` and
  `beam_diameter` use it. A non-negative clearance means the aperture is not
  the cause of loss; it is not a second survival ratio.
- `vignette` reports `prescribed_delivery` plus a component breakdown (stop,
  fixed aperture, edge path), so the cause is visible without a second
  definition.
- The spot statistics measured on the surviving rays are **`delivered_spot`**,
  not "the vignetting". They answer a different question and must carry a name
  that says so.
- One tolerance for classification is shared by the gate, the merit, the
  constraints and the global search.

The names follow one rule: **one primary ratio, every auxiliary says what it
is**. Proposed substitutions (provisional):

| Today | Proposed | Meaning |
|---|---|---|
| `vignetting` (vignette), `prescribed_vignetting` | `prescribed_delivery` + components | fraction of the full prescribed pupil that arrives |
| `vignetting_factor`, `field_alive`, `pupil_fill`, `min_throughput_ratio` | `prescribed_delivery` | the same number, different consumers |
| `beam_clearance` / `beam_diameter` | `clearance` / `beam_diameter` | the same envelope, in mm |
| `spot_stats` on the surviving grid | `delivered_spot` | a spot measured on the delivered rays |
| `aperture_margin` / `aperture_margin_mm` | `grid_margin` / `clearance_mm` / `--clearance-mm` | launch inflation vs physical clearance |

### One evaluation order

1. Resolve the pupil specification (physical stop, virtual pupil, or the
   preparation result).
2. Resolve the diameters: read the document. A declared fit pass has already
   run and written them.
3. Trace the beam and compute `prescribed_delivery` / clearance from the one
   contract.
4. Evaluate the mechanical limits (`edge_thickness`, rim clearance) from the
   declared diameters and thicknesses.
5. Evaluate the optics (spot, wavefront, MTF) on the surviving rays.
6. Evaluate the merit.

No step after 2 writes a diameter. A fit inside a solve is a declared step
between whole evaluations, not a hidden write inside 3–6; the next evaluation
starts again at 3 with the new diameters.

### Zooms

- One clear aperture per physical element. The fit takes the maximum over
  positions and writes it to every position.
- A position whose beam does not fit is a constraint or a report
  (`extent + clearance <= diameter/2`), not a second diameter.
- `max_diameter` is shared hardware. When it binds, the report names the
  position and the field; the fit does not silently grow past it.
- The stop is shared hardware. A zoom whose front group changes may need a
  per-config pupil specification; the physical stop is the default.

### Mechanical limits are functions of declared values

`edge_thickness` and the rim clearance are computed from the declared
`diameter` and `thickness`; they never trigger a resize. A fit pass that writes
new diameters must re-evaluate the mechanical limits before the next optics
pass, or the merit and the saved document disagree again. `min_glass_path` /
`max_glass_path` are an **edge-path** ray failure, not a rim gap and not an
aperture; they get their own report.

### Tool responsibilities

| Command | Role |
|---|---|
| `chief --clear-aperture` | one-shot fit; writes diameters; no separate survival report |
| `vignette` | iterative fit plus `prescribed_delivery`, components and marginal rays |
| `optimize` | never writes an aperture; the merit reads the declared diameters (a fit surface's computed report is ignored) |
| `trace` | `strict` by default; `--collect` for a diagnosed trace |
| `stop` | materializes a virtual pupil; not a fit |
| `zoom`, `list`, `query` | read `prescribed_delivery`; do not recompute a local definition |

## Sample migration

The input files can stay readable: a loader that finds neither a stop nor a
virtual pupil runs the preparation pass. For deterministic samples, declare the
known physical stop explicitly rather than relying on the estimator.

### No change

| Sample | Why |
|---|---|
| `asphere-optimize-input.yaml`, `asphere-optimize-spherical-input.yaml` | `chief.pupil.stop_surface: 1` |
| `glass-attraction-demo-input.yaml`, `glass-color-demo-input.yaml`, `glass-optimize-demo-input.yaml` | `chief.pupil.stop_surface: 4` |
| `polychromatic-4wl-input.yaml` | `chief.pupil.stop_surface: 1` |
| `schmidt-flattener-input.yaml` | `chief.pupil.stop_surface: 1` |
| `us2645157-degraded-input.yaml` | `chief.pupil.stop_surface: 4` |
| `escape-6elements-input.yaml` | already states an `entrance_pupil_position` + diameter |
| `ar-coating-input.yaml`, `dielectric-mirror-input.yaml`, `optimize-demo-input.yaml` | no chief/pupil consumed by a beam command |

### A physical stop is identifiable — add it explicitly

These files used to omit `chief.pupil.stop_surface` but have one fixed, clearly
smallest aperture. The preparation pass selects it; the samples now declare it
explicitly, so their runs do not depend on the estimator.

| Samples | Surface | Evidence |
|---|---|---|
| `us2645157-input.yaml`, `us2645157-degraded-spotrms-input.yaml`, `escape-demo-input.yaml`, `psf-mtf-demo-input.yaml` | 5 | D = 3.7825 mm, neighbours 6–10 mm |
| `6elements-input.yaml`, `ai-agent-optical-design-50mm-f4-input.yaml`, `asphere-demo-input.yaml`, `doublegauss-ghost-input.yaml`, `ghost-demo-dbg-input.yaml`, `vignette-demo-input.yaml` | 7 | D = 12.5–18 mm, all other real surfaces larger |
| `multi-config-zoom-input.yaml` | 1 | front aperture D = 20 mm; this is the surface whose paraxial image gives the declared 20 mm EPD. Surface 4 also has D = 20 mm, but its entrance pupil is 50.66 mm, so it is not the stop. The 15 mm field was not reachable with that stop; the sample now declares 12 mm (all three positions) and the demo gates say 10/12 mm. |

`vignette-demo-input.yaml` now declares `chief.pupil.stop_surface: 7`; its comments,
`vignette-demo.rb` prose and the `samples/README.md` entry were updated to
describe a physical stop rather than the retired dynamic pupil.

### No unique fixed limiter — declare a stop or derive a pupil

| Sample | Situation |
|---|---|
| `simple-zoom-input.yaml` | every surface D = 40 mm, so the first fixed aperture (surface 1) is the practical limiter; `ray_paths[].stop_surface` was render-only metadata and was moved to 1. `chief.pupil.stop_surface: 1` gives the same 40 mm EPD the estimator used. |

A zoom whose front group changes may need a per-config pupil; `configs[].pupil`
now states one per position when the document-wide plane cannot cover all of
them.

### Verification before changing sample files

- `chief` on the original and prepared document: compare per-field
  `image_height`, `spot_stats` and `prescribed_delivery`.
- `zoom` on every `image_height` sample: a prepared pupil must not change the
  delivered field silently.
- `vignette`: compare the settled diameters and the per-field delivery report.
- The demo scripts' printed gates and `samples/README.md` prose were updated
  where the pupil change moved a number or a claim.
- `go test ./...` plus the determinism tests after each phase.

## Implementation status of the migration sketch

| Step | Status |
|---|---|
| 0. Preparation pass | **Done.** chief.PreparePupil / DeriveEntrancePupil; chief, paraxial, zoom and the optimiser resolve the pupil through it. |
| 1. Extract the sizing kernel into RequiredClearAperture | **Not done.** The optimiser no longer sizes (it reads declared diameters), so the shared kernel is still a target; sizeAutoApertures / FinalApertures were removed rather than unified. |
| 2. Trace contract (strict / collect, structured stop reason) | **Not done.** The tracer still reports an ErrorCode per ray; the contract is a target. |
| 3. One authoritative value | **Done, differently.** A fit pass writes computed_diameter; the solver ignores it and clips at the declared fixed diameter or max_diameter; sizeAutoApertures and FinalApertures are gone. |
| 4. Document and types | **Done.** auto_aperture is rejected; omitting diameter is fit-managed; max_diameter caps; the stop is excluded by the fit policy. |
| 5. Unify survival as prescribed_delivery | **Not done.** The gate, merit, constraints and global search still use their own survival helpers. |
| 6. Edge constraint and image_height | **Open.** min_glass_path / max_glass_path remain edge-path constraints; the image_height policy is undecided (see Open questions). |

Gates for every step: go test ./..., GOOS=windows go build ./..., GOOS=windows
go vet ./..., staticcheck ./..., and the determinism tests. Fixed-aperture
documents must produce the same result before and after step 3; that is the
regression that proves the refactor did not change a delivered design.

## Acceptance criteria - current status

- [x] For any document, trace, the merit, the constraints and the saved
  document use the same diameter for every surface (declared, or the fit's
  computed_diameter).
- [ ] chief --clear-aperture, vignette and the optimizer settle the same
  diameter from the same document and policy: they are separate fits today; the
  optimiser does not fit.
- [ ] prescribed_delivery is one predicate shared by the gate, merit,
  constraints and global-search classification.
- [ ] A zoom's saved document reproduces the classification the solve reported;
  one element has one clear aperture (an open item: the shared max_diameter and
  barrel report).
- [x] The mechanical limits are functions of declared values: the solver cannot
  move edge_thickness or the rim clearance by resizing an aperture inside an
  evaluation.
- [ ] Every failed ray carries a structured stop reason; strict and collect
  differ only in whether tracing continues (an ErrorCode exists, the contract
  does not).
- [x] A document with no stop and no virtual pupil is prepared once by the
  preparation pass; no command silently runs a third pupil mode.
- [ ] A field declared by image height is either re-resolved every evaluation or
  reported as not formed (open).
- [ ] A binding max_diameter and a stop-free implicit limiter are reported as
  what they are, not as fitted apertures (partially: the fit policy excludes the
  stop, the report naming is open).
- [x] A fixed-aperture document produces the same result before and after the
  refactor.

## Open questions

**Resolved by the implementation:**

- Should a fit ever run inside a DLS iteration? **No.** The optimiser never
  fits; a fit is a declared pass (chief --clear-aperture / vignette) before the
  solve, so the Jacobian sees the same declared diameters as the merit.
- Backward compatibility: **settled** as an immediate rejection. auto_aperture
  is a migration error naming the replacement.
- diameter: 0 is not a special spelling: **omitting** the key is the fit-managed
  state; a declared diameter is always fixed hardware.

**Still open:**

- Are mechanical limits constraints (penalized) or filters (a point is
  infeasible)? Today they are constraints for DLS and a hard test for the escape
  classification, with a tolerance that can let a rim floor pass with
  micrometres of interference.
- How should the iris keep its position freedom (the front air gap) without the
  hidden "rear offset is constant" rule that a materialized stop brings?
- image_height: re-resolve every evaluation, or make the angle primary and the
  height a report? The first is correct and expensive; the second is cheap and
  changes the document's meaning.
- max_diameter on a zoom: one shared cap for the element, or a per-position cap?
  One element has one mechanical envelope, so the shared cap is the likely
  answer, but the report must name the binding position.
- A zoom whose front group changes can state a pupil per position:
  configs[].pupil overrides chief.pupil and configs[].aperture overrides the
  brightness. The open part is the physical barrel: one stop surface shared by
  every position still images to a different entrance pupil per position, which
  the stop report warns about.
- Should vignette remain the command name, or should the operation become
  aperture fit with vignette as the report? Keeping the command names and
  making "fit" the shared operation is the smaller change (and is what the code
  does today).

## Interim rules

These interim rules are historical; the implemented model is above:

- **Fix the apertures before relying on the rim clearance.** Declare `diameter`
  on a zoom whose rims must clear, and let DLS move the airspaces.
- **Verify `image_height` delivery after a global run.** Run `zoom` on every
  saved minimum; a field it cannot form is an error, not a warning.
- **A fitted clear aperture is a report.** Run `vignette` (or `chief
  --clear-aperture`) after the solve, then `--freeze` if the hardware is
  fixed.
- **Use `prescribed_delivery`, not the delivered spot count, to judge
  vignetting.** The spot is measured on the rays that arrived; it cannot tell
  you how many did not.
- **Keep the stop and the image/reference surface out of sizing.** The stop
  defines the beam; a wide field is supposed to spread at the image.
- **A stop-free design's tightest fixed surface is the limiter.** Identify it
  before calling clipping a bug; it is the preparation pass's stop candidate.
- **A fit that changes diameters re-runs the mechanical checks.** The merit and
  the saved document must see the same edge and rim values.
- **Keep the two margins apart.** `optimization.grid_margin` inflates the launch
  grid; `--clearance-mm` / `vignette.clearance_mm` is physical clearance. Do not
  use one as the other.
