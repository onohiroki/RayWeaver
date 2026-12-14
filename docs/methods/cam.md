# First-order cam solve

How `rayweave cam` turns "every position must reach EFL *f* with the focus on one
detector" into airspace values. See [../cam.md](../cam.md) for the command and
its YAML.

## 1. The residuals

One zoom position has a surface list, a set of cam surfaces `k = 1..n`, and a
target EFL. A candidate layout is the input with the cam airspaces replaced by
`t ∈ ℝⁿ`. `paraxial.Compute` gives the first order, and the position contributes
the residuals

```
r₀ = |EFL(t)| − EFL_target      EFL error (mm)
r₁ = BFL(t) − d(t)              defocus (mm)
r₂ = Z_plane(t) − Z_hold        image-plane position error (mm; only when held)
```

where `BFL` is the paraxial back focal distance from the last refracting surface
and `d` is the path from that surface to the image plane. `BFL` is measured
*from* the last surface, and `d` is the airspace it sits in, so `r₁ = 0` exactly
when the axial focus lands on the image plane.

`Z_plane` is the image-plane surface's `PhysicalZ` — the folded document-frame
vertex — so holding it means holding the **detector**, not a path length. For an
unfolded system `Z_plane` is the total track, so `hold_image_plane: true` is the
usual "constant overall length" zoom requirement.

`|EFL|` is deliberate: after an odd number of reflections the beam-frame radius
changes sign and `EFL` comes out negative, so the comparison uses the magnitude —
the same convention as the `focal_length` [constraint](../merit-and-constraints.md).
A positive `efl` target therefore accepts either branch; check the printed `efl`
sign if a design must not fold.

The vector `r(t)` is the residual for the position. The whole solve is one such
vector per config, solved independently (the positions share the cam *surface
set* — the same variables — but not their values, which is exactly what a cam
does).

## 2. Regularised Gauss-Newton

At each iteration the solver freezes `J = ∂r/∂t` by central finite differences
(`h = 1e-6` mm; near the thickness floor it drops to a one-sided difference) and
computes the step `d` solving

```
minimise  ‖J·d + r‖² + λ²‖t + d − t₀‖²
```

`t₀` are the input airspaces and `λ` is `motion_weight`. Because the problem is
usually under-determined (four group airspaces against three conditions), the
normal matrix `JᵀJ` is singular without the second term. With `λ = 0` the step is
the **minimum-norm** solution of the linearised system — the smallest step that
reduces the residuals — which for a linear problem is exactly the closest point
to `t₀` in the solution set. That is the minimum-motion cam, and it is the
default.

A Levenberg-Marquardt factor `mu` multiplies the diagonal (`A ← diag(JᵀJ) · (1 +
mu)` after the `λ²` addition) to steer between the Gauss-Newton step and a short
steepest-descent step; `mu` starts at `1e-6`, is multiplied by ten on a rejected
step and divided by three on an accepted one. The `n × n` system is solved by
Gaussian elimination with partial pivoting.

### The family, measured

The solution set is an affine family of dimension `n − conditions` (8 airspaces
and three conditions leave five), and the residuals have no gradient along it:
the iteration stops at the first point it reaches. Solving from perturbed
starting layouts makes that visible: on the 35–70 mm campaign (8 airspaces, image
plane held) a 20 % perturbation of the start gives layouts that still meet EFL
and focus to 1e-11 and differ by **3.2 mm** at the wide position and 1.24 mm at
the tele position (`TestSolveFamilyIsPathDependent` pins the property on the
test fixture). The point the solver reports is therefore one member of that
family, not a unique answer, and which member it is depends on the iteration's
path — the same property that keeps the device cam kernel from reproducing the
CPU's layout ([seed-gpu-parity.md](../seed-gpu-parity.md)), and why the seed caps
that kernel at six airspaces: a document that moves more (the 35-70 mm
campaign's eight) is cammed on the CPU in the prep batch.

## 3. Two ways the geometry fights back

**Thickness floor.** Airspaces are positive, so a step may not push one below
`min_airspace`. The floor is one global value (`cam.min_airspace`, 0 by default)
rather than a per-surface declaration. The naive fix — shorten the whole step until
nothing crosses the floor — is a trap: a tiny back-focus airspace then caps
*every* variable and the solve crawls. Instead the solver runs an **active set**:
any airspace already on the floor whose step would push it further down is
frozen, and the step is re-solved for the variables that can still move. The
freeze/unfreeze decision is remade from scratch each iteration, so a variable the
direction later releases is released.

**Trust region.** The Newton direction is built on a linearisation of a curved
`r`, so a single unclipped step can teleport the layout. Each variable is capped
at `max(0.5·|t|, 1.0)` mm, and the step is then halved (line search) until it
lowers the objective. The cap is per variable; the applied `α` is the smallest
ratios of cap to step, so a long direction still moves every variable in
proportion.

## 4. Convergence and stopping

A position is converged when `max|rᵢ| ≤ tolerance` (default `1e-9` mm). The loop
stops on convergence, on `max_iterations` (default 50), or when no step lowers
the objective — a local minimum of the regularised objective, which is the honest
answer when the targets are out of reach from this layout.

The two floor/convergence outcomes are reported distinctly: `HitFloor` (an
airspace ended at the floor) means the *geometry* blocked the solve, while a
plain non-convergence with a large EFL residual means the *targets* are outside
what this power/track distribution can reach. The command turns both into a
stderr warning and still writes back the best layout found, so the residuals — not
a silent success — are what the pipeline sees.

## 5. Determinism

The solve is a pure function of (surfaces, cam surface list, targets, options).
Every iterate materialises a fresh copy of the surfaces, precomputes it anew, and
evaluates the same residuals in the same order; no map iteration or floating
point reduction touches the arithmetic. Two runs are bit-identical, which is what
makes a cam result reproducible and a diff meaningful. (The doc's per-config
index map is used only to look up surfaces by ID before the iteration starts.)

## 6. Cost

One paraxial first-order trace per residual evaluation, `2n + 1` evaluations per
Jacobian, and a handful of Newton iterations (the tests converge in 4–5). A
four-variable, three-position zoom solves in well under a millisecond, which is
why `cam` can sit in front of every heavy pipeline.

## 7. Pruning the surface set

`cam prune` turns "which airspaces must stay variables" into an optimisation:
fix the dropped airspaces at one thickness and re-solve. The obvious heuristic —
drop the airspace that moved least in the full solve — is wrong, and the
minimum-norm step is the reason. For `J·d = −r` it is
`Jᵀ(JJᵀ)⁻¹(−r)`, so an airspace with a large column in `J` (high leverage)
takes a *small* step. Little motion therefore marks an effective airspace, or
one of a redundant pair sharing the work. The prune scores candidates by
re-solving them, never by their motion.

### Candidate enumeration

The declared set `S` is split by the `keep` and `freeze` lists into
forced variables, forced drops and an optional remainder. A mode fixes how many
airspaces are kept:

- **drop-one** (default): every subset of size `n − 1`; exact for that step.
- **count N**: every subset of size `N`.
- **min-count**: for `k = 1 … n − 1` (respecting the forced lists), every
  subset of size `k`; stop at the first `k` with a feasible candidate. This is
  the global answer, bounded by `n ≤ 12` because the enumeration is exponential.

Subsets are generated in lexicographic index order over the declared surface
list, so the enumeration itself is deterministic. A search that would evaluate
more than 20000 subsets is refused with a message asking for a narrower mode.

### Feasibility and score

A candidate is the document with the dropped airspaces set to their fixed
thickness and the kept set handed to `Solve`. It is **feasible** when

1. every position converged (`|r| ≤ tolerance`),
2. no airspace ended at the configured floor (`cam.min_airspace`; `HitFloor`), and
3. the largest stroke of a kept airspace is within `--max-travel` (when given).

Converged candidates are then ordered by the largest stroke, the sum of the
strokes, and the total change from the input layout (the last one is what
distinguishes candidates when a single position is scored and every stroke is
zero). A candidate that did not converge is ordered by its maximum residual
first (a converged residual is below the tolerance and not a design
difference). Scores
are quantised before comparison: the residual at `10⁻⁹` mm (the solver
tolerance), the strokes and the motion at 1 µm. A redundant pair produces
mathematically equal travel that differs in the last bits, and letting a
picometre decide would make the choice depend on round-off. Equal scores keep
the earlier candidate, i.e. the earlier surface list, so for a redundant pair
the first-declared member stays the variable.

### Fixed values

A dropped airspace is not free: its thickness is a candidate parameter.

- **reference** (default): the value the first solved position solved it to. The
  first solved position is the same reference the held image plane uses.
- **search**: sample the span the full solve asked of the airspace
  (`[min, max]` over the positions, 5 points by default), evaluate each
  sample, and repeat the coordinate pass over the dropped airspaces (up to two
  passes) while a sample improves the score.
- **keep**: no fixed value; each position keeps its own thickness, so the
  airspace still moves. It is a diagnostic, not a fixed spacer.

Because the fixed value is part of the candidate, `reference` scores one solve
per subset while `search` multiplies that by the sample count.

### Rank analysis

At the full solution the solver's finite-difference Jacobian is decomposed with
modified Gram-Schmidt and column pivoting (one re-orthogonalisation pass). The
pivot order lists the airspaces from most to least useful, and the columns after
the numerical rank are redundant. This is **diagnostic**: it explains a
redundant pair and tells the user where a subset is rank-deficient, but the
selection itself always re-solves.

### Determinism and cost

The prune is a pure function of (configs, surface list, targets, options):
candidates are enumerated in a fixed order, each `Solve` deterministic, and
the comparisons are quantised, so two runs choose the same set and the same
fixed values. Input surfaces are never mutated; a candidate copies the surface
slice it changes. The cost is one full solve plus one solve per candidate (times
the fixed-value samples for `search`), each a handful of Newton iterations on
the paraxial trace.

When no candidate is feasible the command reports `applied: false` with the
closest candidate and leaves `cam.surfaces` and every thickness untouched, so a
"this cam cannot be reduced" answer is visible without silently shipping an
unbuildable spacer.

A chosen airspace before the stop surface moves the stop between positions, and
the gap after the stop changes the stop-to-next spacing; both are reported.
`cam` solves EFL, focus and the image plane only, so the warning is the only
report of the pupil/f-number drift.

## 8. Inferring the declaration

`--infer` (or `cam.infer: true`) treats the optimization section as the source
of truth for a cam declaration the document does not carry. It is explicit
because inference is a guess about intent: the same surfaces with a different
`optimization` section would solve differently, and a wrong set converges just
as convincingly as a right one.

The sources are read in order:

1. **Surfaces** — active thickness variables: `optimization.variables`,
   `shared_variables` bindings, `local_variables` targets. A candidate is kept
   only when the airspace after it is **air in every solved position**; a glass
   centre thickness is a variable too, but it is not a gap a cam barrel carries.
   Without thickness variables the fallback is the airspaces whose thickness
   differs across the active configs (also air-only). `cam prune
   --infer-airspaces` replaces this source with **every airspace** (image plane
   excluded), which is the candidate pool for choosing a subset.
2. **Targets** — each solved position's active `efl` equality constraint. A
   position without one keeps its declared `cam.targets` entry; only when
   neither exists does it use the current paraxial `|EFL|`, and that fallback
   is reported. The current EFL never overwrites an explicit target.
3. **Minimum** — adopted only when every matched thickness variable declares the
   same positive minimum. A mixed declaration (0.2 and 0) is a design decision
   the document does not settle, so it is reported and `min_airspace` stays
   unset.

An inferred field wins over a declared one and the replacement is reported; the
output carries the concrete values and clears `infer`, so the result is a normal
declaration. The evaluation is deterministic: surfaces are sorted by ID, targets
follow the config order, and no map iteration reaches the output.

## 9. Repairing the optimization variables

A pruned gap is fixed, so a thickness variable that still drives it is stale.
Left in place it would feed the next `--infer` (putting the gap back into
`cam.surfaces`) and let `optimize` move the "fixed" spacer. `cam prune`
therefore repairs the three declaration forms together:

- `deactivate` sets `active: false` (the entry stays for inspection);
- `remove` drops the entry;
- `keep` leaves it and warns.

A shared variable is a single value across configs, so one fixed binding fixes
the whole variable. Links are repaired transitively: `variable_links` whose
source was deactivated/removed are deactivated/removed too, because the
optimizer resolves a missing source to index −1 and silently applies the link
with a zero value. The repair runs only when the reduction was applied and the
dropped gaps were fixed uniformly (`--fix keep` leaves them moving).
