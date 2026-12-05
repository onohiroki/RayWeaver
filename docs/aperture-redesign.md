# Aperture and ray restriction — redesign note

This document is a **design note, not a specification of implemented
behaviour**. It records what a 35–70 mm varifocal campaign exposed in the
current aperture model and the shape a rewrite should take. The behaviour that
exists today is documented in [vignette.md](vignette.md), [stop.md](stop.md),
[optimize.md](optimize.md) and [merit-and-constraints.md](merit-and-constraints.md);
if this note and those manuals disagree, the manuals and the code are the truth.

## Why

Five different things are called "the aperture", and each has its own rules:

| Concept | Where it lives today | What makes it hard |
|---|---|---|
| iris (stop) | `chief.pupil_model` (a virtual entrance pupil with `ep` / diameter variables) **or** a materialized plane with `role: stop` | two representations; materializing inserts a surface and shifts the frame, so `surface` IDs in variables, constraints and air gaps change meaning, and `rim_gap` needs an "across the stop" special case |
| clear aperture | `diameter` on each surface | one field is both an input value and a solver output, depending on `auto_aperture` |
| beam requirement | `sizeAutoApertures` (`internal/optimize/optimize_apertures.go`) | measured per config during the solve, but `FinalApertures` writes the maximum over configs at save; the same surface has two diameters depending on who asks |
| mechanical limits | `edge_thickness`, `rim_gap` (`internal/constraint/constraint.go`) | `rim_gap` is measured at `r = min(d_front, d_back)/2`, so it depends on the diameter — and therefore on the auto sizing |
| ray survival | throughput gates, `vignetting`, `field_alive`/`pupil_fill`, `vignetting_factor`/`beam_clearance`, `min_throughput_ratio` | five expressions of "fraction of the prescribed pupil that arrives", on grids with different margins |

### Measured symptoms

The campaign (8× BK7, 35–70 mm, one shared 8.75 mm wide entrance pupil,
`|R| >= 40 mm`, one wavelength; untracked run output) produced these:

- The `seed select` handover starts the tele position with a **rim clearance of
  −5.32 mm** at the gap after surface 2: `t = 0.2056 mm`, `r = 25.29 mm`,
  `sag(surface 2) = +3.513`, `sag(surface 3) = −2.017`. The vertex gap is
  +0.21 mm; the rims cross by 5.3 mm.
- A 300-iteration `optimize` on that handover, with `auto_aperture` on and the
  `rim_gap >= 0.2` constraints active, converges to `wide rim −0.05 mm`,
  `tele rim −1.10 mm`. Raising the rim weight to 10000 makes tele worse
  (−2.40 mm): the constraint is not fixable by weight.
- The same run with `auto_aperture: false` (the handover diameters, shared by
  both positions) converges to `wide rim +0.69 mm`, `tele rim +1.46 mm`, with
  better spots:

| condition | wide rim | tele rim | wide spot (0 / 15 / 21.6 mm) | tele spot |
|---|---|---|---|---|
| auto, rim weight 1000 | −0.05 | −1.10 | 0.101 / 0.148 / 0.524 | 0.166 / 0.063 / 0.211 |
| auto, rim weight 10000 | +1.08 | −2.40 | 0.084 / 0.148 / 0.420 | 0.098 / 0.058 / 0.135 |
| fixed apertures | **+0.69** | **+1.46** | **0.077 / 0.099 / 0.298** | **0.065 / 0.026 / 0.086** |

- A 40-exploration `escape` smoke on the fixed-aperture document found 7 feasible
  minima; the best kept `wide rim +0.20`, `tele rim +0.21`, tele fill 1/1/1.

## Where the complexity comes from

1. **One field, two roles.** `diameter` is the declared hardware, but
   `auto_aperture: true` makes the solver overwrite it on every merit
   evaluation. Nothing in the document says which value a reader gets.
2. **Per position during the solve, shared at save.** `ComputeConstraints`
   restores and sizes the apertures per config; `validationSurfaces` and the
   saved minimum use `FinalApertures`, which writes the maximum over every
   config onto every config (one piece of glass, one clear aperture). A point can
   pass the solve's rim check and fail the saved document's.
3. **The mechanical check depends on the thing being optimized.** `rim_gap`
   uses `r = min(d)/2` and `sag ≈ r²/(2R)`, so growing the aperture by a few
   percent moves the required vertex gap by millimetres. With auto sizing the
   constraint is a moving, quadratic target; when the required gap exceeds the
   airspace box the DLS converges with a violation no weight can remove.
4. **Auto sizing is an upper envelope, not the requirement.**
   `sizeAutoApertures` measures every field and every config wavelength,
   ignoring aperture clipping, and adds a 0.2 mm margin. The union is larger
   than any single beam: in the campaign the fixed (wide-beam) diameters still
   delivered tele fill 1/1/1, so the "needed" diameter was smaller than the
   envelope the constraints were judged against.
5. **The iris is a mode, not hardware.** `chief.pupil_model` is a first-class
   document section with its own optimization variables, and `stop` converts it.
   After the conversion the frame moves, so a document has to be re-read before
   its surface-numbered variables mean the same thing.
6. **Survival is defined five times.** A gate, a merit term, a constraint and
   the escape classification each recompute "the fraction of the prescribed
   pupil that survived"; the merit's grid carries `aperture_margin` while the
   physical-pupil definition does not, and the classification tolerates a 1 %
   constraint error while the merit does not.
7. **`image_height` fields freeze their angle.** `optimize` resolves the field
   angle from the declared image height once, then optimizes; when the geometry
   moves, the delivered height drifts and the merit scores a field the delivered
   document does not form (the command warns about exactly this). Aperture work
   and field definition are coupled here: what the pupil delivers depends on
   which field the run thinks it is tracing.

## Target model

**The document is hardware; the solver is a declared sequence of passes.**

1. **Every surface has one clear aperture, and it is a value.** `diameter` is
   read, never silently derived. A design that wants a beam-fitted aperture asks
   for it with an explicit pass.
2. **Derived sizes are written by passes, not during a solve.** `aperture fit`
   (today's `vignette` / `chief --clear-aperture` idea) measures the beam and
   writes diameters; `stop` materializes the iris. An optimization may run a
   fit between DLS runs, but a merit evaluation never changes the hardware.
3. **The iris is one surface with a diameter.** The virtual entrance pupil is a
   *specification* ("place the iris so the entrance pupil is at Z, diameter D"),
   solved once by `stop`; the document afterwards has a physical stop and no
   pupil model. A pupil position/diameter is not an optimization variable — the
   geometry decides the pupil, so the search cannot ask for an unreachable one
   (the seed handover already takes this position).
4. **One beam definition, one survival predicate.** The prescribed-pupil grid
   with one margin is computed once per evaluation; the clear aperture, the iris
   and the mechanical checks all use that one map. Gates, merit terms,
   constraints and the global-search classification call the same predicate, so
   "the merit saw it" and "the saved document delivers it" cannot disagree.
5. **Zooms: one clear aperture per element, per position a constraint.** The
   clear aperture is shared by every position (one piece of glass). A position
   whose beam does not fit is reported (`beam <= clear - clearance`) and the
   design must open a gap or the element, not silently grow a second diameter.
6. **Mechanical limits are functions of declared values.** `rim_gap` is
   computed from the declared diameters; `edge_thickness` from the declared
   thickness and diameter. Neither depends on where a sizing pass would put the
   diameter.
7. **One evaluation order.** diameters → beam → mechanical (edge / rim) →
   optics (spot / wavefront / constraints) → merit. No stage after the first
   changes the diameters.

## Migration sketch

- `auto_aperture: true` becomes either a one-shot fit at load (`aperture fit`
  on read) or an explicit `optimization.aperture_mode: fixed | fit` whose `fit`
  runs between DLS runs. The flag is rejected with a message pointing at the
  replacement (the `seed` revision used the same clean-break style; see
  [seed-redesign.md](seed-redesign.md)).
- `chief.pupil_model` survives as *input to `stop`* only; a pipeline document
  never carries it after preparation.
- `field_alive`, `pupil_fill`, `min_throughput_ratio` and
  `vignetting_factor` converge on one survival measure; the weights keep their
  current meaning, the definition is shared.
- `rim_gap` keeps its formula and its constraint kind, but is evaluated from
  declared diameters only. A fit pass that runs inside a solve must re-evaluate
  the mechanical checks after it writes the diameters, or the two disagree
  again.
- `image_height` fields need a decision: re-resolve the angle every evaluation
  (correct, more expensive) or declare the angle as the primary field and the
  height as a report (cheaper, changes the document's meaning). Either way the
  run must not score a field the delivered document cannot form.

## Interim rules

Until this is implemented, the working rules behind the measured results:

- **Fix the apertures before relying on `rim_gap`.** Set `auto_aperture: false`
  on a zoom whose rims must clear, and let the DLS move the airspaces.
- **Verify `image_height` delivery after a global run**: `zoom` on every saved
  minimum (a field it cannot form is an error, not a warning).
- **One diameter per element across positions**; the optimizer's
  `FinalApertures` already takes the maximum, so a per-position value is always
  a bug.
- A seed handover carrying a longer position's `entrance_pupil_diameter` target
  must drop it: one stop diameter cannot deliver two EPDs (see
  [seed.md](seed.md)).

## Acceptance criteria for the rewrite

- For any document, the diameter used by `trace`, the merit, the constraints
  and the saved document is the same number.
- `rim_gap` is a function of declared values only; a solve cannot make it move
  by resizing an aperture.
- One survival predicate: gates, merit, constraints and the escape/pso
  classification agree within one stated tolerance.
- A zoom's saved document reproduces the classification the solve reported (no
  "passed the solve, failed the save").
- A field declared by image height is either re-resolved every evaluation or
  reported as not formed; it is never silently scored at a frozen angle.

## Open questions

- Should a fit pass ever run during a DLS iteration? If yes, the mechanical
  checks must be re-evaluated after it, and the Jacobian must see the same
  diameters the merit does.
- Are mechanical limits constraints (penalized) or filters (a point is
  infeasible)? Today they are constraints for the DLS and a hard test for the
  escape classification, with a 1 % tolerance that lets a 0.2 mm rim floor pass
  a few micrometres of interference.
- How should the iris keep its position freedom (the front air gap) without the
  hidden "rear offset is constant" rule that a materialized stop brings?