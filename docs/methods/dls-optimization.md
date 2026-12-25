# DLS (Damped Least Squares) optimization

This document describes the optimization algorithm used by `rayweave optimize`
(and reused by the escape-function global optimizer). It implements a damped
least-squares (Levenberg–Marquardt-type) solver over a normalized variable
space, with an augmented-Lagrangian treatment of constraints.

## 1. Variable normalization

Each optimization variable has a `min` and `max`. The solver works in a
**normalized space** `x ∈ [0,1]^n`:

```
x_norm = (x_phys − min) / (max − min)
```

Normalization gives curvature, thickness, diameter and glass parameters
comparable magnitudes, which stabilizes the linear algebra and is also the
space in which escape bumps are defined (see
[escape-function.md](escape-function.md)). Variables with `min == max` are
fixed.

### 1a. Adaptive damping (`optimization.adaptive_damping`)

Min–max normalisation does not account for merit sensitivity: a curvature
variable (range ±100) and an nd variable (range 1.4–2.0) may have very
different Jacobian magnitudes. When `adaptive_damping` is configured, the
solver replaces the fixed μI damping with μD where D is a diagonal matrix
derived from Jacobian sensitivity:

```
H_jj = Σᵢ J_ij²                  (Gauss-Newton Hessian diagonal)
h_ref = exp(avg(log(H_jj)))       (geometric mean reference)
q_j   = clamp(H_jj / h_ref)      (sensitivity ratio)
d_j   = clamp(q_j^α × c × l_j)   (per-variable damping)
```

Here α is the per-class sensitivity power, c is the per-class multiplier,
and l_j is the history-based local factor (boosted on rejection, relaxed on
acceptance). Variable classes (curvature, thickness, asphere, etc.) are
auto-detected from `VariableInfo.Param`. Per-variable overrides in
`adaptive_damping.variables` take precedence over class settings.

## 2. Residuals and Jacobian

The model provides a residual vector `r(x)` (typically one entry per merit
term) and an objective `merit(x) = ½ ‖r‖²`-like sum. The solver computes the
Jacobian `J` of `r` with respect to the normalized variables by finite
differences. Two modes are available:

**Forward difference** (default, `central_diff: false`):

```
J[i][j] ≈ (r_i(x + ε·scale_j) − r_i(x)) / ε
```

**Central difference** (`central_diff: true`):

```
J[i][j] ≈ (r_i(x + ε·scale_j) − r_i(x − ε·scale_j)) / (2ε)
```

Central differences are 2nd-order accurate (vs 1st-order for forward) and
produce better gradients for tightly-coupled variables (high-order aspheres,
multi-element lenses), at the cost of 2× the number of residual evaluations
per iteration.

With `ε = optimization.epsilon` (default 1e-6) and `scale_j = max − min`.

The Jacobian columns are embarrassingly parallel: each column requires an
independent perturbed evaluation. `optimization.jacobian_workers` sets the
goroutine count (default `GOMAXPROCS`), and because each column is written to
its own slice, the result is **bit-identical for any worker count**.

### 2a. Determinism requirements

Identical Jacobians are only half of a reproducible run — the residual
evaluations feeding them must be order-stable too. Three invariants hold:

- **`applyVariables` must stay pure**: it may not mutate the `Optimizer` (no
  cached state, no side effects), otherwise the perturbed evaluations would no
  longer start from the same state and the "independent columns" property would
  break.
- **The Delaunay triangulation** (`internal/mesh.Triangulate`) sorts the cavity's
  boundary edges before rebuilding it. Go map iteration order is randomized, and
  for (near-)cocircular points the Bowyer-Watson rebuild would otherwise pick a
  different — equally valid — triangulation on every run, feeding different
  triangle-area weights into every wavefront/PSF fit and making the whole DLS
  run non-reproducible. Regression test:
  `internal/mesh/mesh_test.go` (`TestTriangulateDeterministic`).
- **The wavefront-sample sort** (`psf.TraceWavefront`) orders the
  completion-order-traced samples by their intrinsic entrance-pupil launch
  coordinates, with an index tiebreak — `sort.Slice` is not stable — so the
  Huygens summation order, and with it the floating-point result, is independent
  of the worker count.

The chief grid trace writes each result back into its grid-ordered slot
(`pupil.Trace`), so grid accumulations and `dump_map`'s `grid_points` are stable
for any worker count as well.

## 3. Gauss–Newton step with damping

The DLS solver also accepts an optional model capability,
`dls.FeasibilityRepairer`: before scoring a trial/current point it may return a
repaired variable vector when the outermost field's rays stop passing. The
optimiser implements this as the opt-in local soft-ray-margin recovery
described in
[optimize.md](../optimize.md#outermost-field-recovery-optimizationmax_field_recovery):
it is search-only and does not alter the residual algebra or any report path.

At each iteration the solver forms the normal equations

```
(JᵀJ + μD) δ = −Jᵀ r
```

and solves for the step `δ`. The linear system is solved via **Cholesky
decomposition** first (`raymath.SolveCholesky`, O(n³/3)), which exploits the
symmetry and positive-definiteness of `JᵀJ + μD`; on failure it falls back to
Gaussian elimination with partial pivoting (`raymath.SolveLinear`, O(n³)).

The damping is `μD`, where `D` is the always-active per-variable adaptive
diagonal (`optimization.adaptive_damping`): it is derived from the Jacobian
sensitivity, the variable class (curvature, thickness, asphere, …) and the
accept/reject history, so each variable is damped according to how nonlinear
and how sensitive it is. Large damping behaves like gradient descent (robust,
slow), small damping like Gauss–Newton (fast, fragile). The legacy fixed `μI`
damping has been removed.

### 3a. BFGS-augmented damping (`optimization.bfgs`)

When `bfgs: true`, the damping term `μD` is replaced by `μ·B⁻¹` where `B` is
the **damped-BFGS inverse Hessian approximation**. This captures the curvature
anisotropy of the merit landscape (e.g. tight valleys in some variables, flat
in others), giving superlinear convergence in well-conditioned regions where
standard LM converges only linearly.

At each iteration the normal equations become:

```
(JᵀJ + μ·B⁻¹) δ = −Jᵀ r
```

The step `s` and gradient change `y` are computed from the **pre-step** state:
`s = xNorm − prevX`, `y = g − prevG`, where `prevX`/`prevG` are saved after
Jacobian computation but **before** the line search applies the step. This
ensures `s` captures the actual displacement rather than being zero.

After each accepted step, `B` is updated using the standard BFGS formula:

```
s = x_new − x_old          (step)
y = g_new − g_old          (gradient change)
ρ = 1 / (yᵀ·s)

B_new = (I − ρ·s·yᵀ) · B · (I − ρ·y·sᵀ) + ρ·s·sᵀ
```

The update is skipped when `yᵀ·s ≤ 0` (non-positive curvature), keeping `B`
unchanged. `B⁻¹` is computed via Cholesky at each iteration (O(n³), negligible
for n ≤ 50 typical in lens design). `B` is initialised to `I` (equivalent to
standard LM) and the damping `μ` is adapted identically to the standard case.

**Relationship with `central_diff`**: The BFGS `y = g_new − g_old` uses the
Gauss–Newton gradient `g = Jᵀr`. With forward differences (1st-order), `g`
carries O(ε) truncation error, making `y` noisy and the inverse Hessian
approximation unreliable — BFGS may stall or diverge. Central differences
(2nd-order) reduce this error to O(ε²), producing accurate `y` values and
reliable BFGS updates. **Always pair `bfgs: true` with `central_diff: true`**.

- The step length is capped (‖δ‖ ≤ 0.5 in normalized space) to avoid wild
  jumps.
- Steps are clamped to the variable box `[0,1]`.
- If the trial point does not reduce the merit, a **backtracking line search**
  halves the step up to 8 times (Armijo-like condition).
- The damping is adapted after each step using the classic Levenberg ratio

```
ρ = actual_reduction / predicted_reduction
```

with `μ` decreased when `ρ > 0.25` (good fit) and doubled otherwise.

Convergence is declared when the gradient norm is below `optimization.tol`
(`converged_gradient`), or when the step is small and the merit has not
improved for a window of iterations while every non-relaxed constraint is
satisfied (`converged`).

### 3b. A stalled solve is diagnosed

`Result.AcceptedSteps` counts the iterations that actually reduced the merit, and
`optimize` prints it as `Accepted:` in the run summary. When the solve reaches
`max_iterations` with no accepted step, or with no improvement over a long tail
(`optimization.max_iter`-scaled window), `Result.Diagnostic` carries a
**stall diagnostic** instead of leaving the user with a merit that never moved:

- how many of the iterations since the merit last improved;
- the worst conditioning of the undamped normal equations over the run — the
  smallest column norm relative to the largest (a **near-zero Jacobian column**,
  a variable the merit barely responds to) and the largest `|cos|` between two
  columns (a **near-duplicate pair**, which is what identical seed curvatures
  inside a cemented group produce). Both statistics are read off the `H = JᵀJ`
  product the solver already forms, so they cost nothing;
- how many iterations the damped normal equations were singular (that path used
  to double `μ` and `continue` without a trace);
- what to try: `optimization.central_diff`, `optimization.bfgs`, a larger
  `optimization.mu`, or breaking the symmetric seed.

The diagnostic is advisory only: it changes no merit value and no step.

## 4. Stall escape

After 10 consecutive iterations without improvement the multistart solver
resets to the best known state and applies a **deterministic pseudo-random
perturbation** of ±10% of the normalized range, then resets the damping. This
is disabled when the escape-function wrapper runs (`optimization.escape`),
because the escape cycle provides its own restart mechanism.

The local `optimize` command opts out of this coarse perturbation
(`Optimizer.SetLocalOnly(true)`): it stops with status `converged_stalled`
after those 10 stalled iterations and returns the best point, leaving
multistart/global exploration to `escape`, `pso` and `seed`.

## 5. Constraints (augmented Lagrangian)

Constraints are handled by appending residuals to the system. Each constraint
`c_j(x)` contributes the penalty

```
p_j = λ_j·c_j + ½·μ_j·c_j²
```

to the merit (clamped to be non-negative), and an equivalent augmented residual

```
r_aug = √(μ_j/2) · (c_j + λ_j/μ_j)
```

whose square reproduces the penalty gradient. On accepted steps the multiplier
is updated `λ_j ← λ_j + μ_j·c_j`, and the per-constraint penalty weight `μ_j`
grows ×10 when a violation persists, up to `mu_con_max`. Each constraint is
therefore enforced tightly when satisfiable, but an infeasible constraint can be
relaxed rather than freezing the solve.

When `optimization.region_active` is enabled, only a dynamically-selected
**active subset** of inequality constraints contributes to the penalty (see
[region-active.md](region-active.md) for the hysteresis-based switching rules
and Lagrange multiplier management).  Equality constraints are always included.

## 6. Options summary

| Option | Default | Meaning |
|---|---|---|
| `optimization.max_iter` | 100 | max outer iterations |
| `optimization.mu` | 1e-2 | initial damping |
| `optimization.tol` | 1e-6 | gradient / step tolerance |
| `optimization.epsilon` | 1e-6 | finite-difference step |
| `optimization.num_rays` | 64 | pupil grid rays per merit evaluation |
| `optimization.grid_margin` | 1.0 | pupil grid radius multiplier (clamped ≥ 1) |
| `optimization.mu_con_max` | 100 | max constraint penalty weight |
| `optimization.jacobian_workers` | GOMAXPROCS | Jacobian parallelism |
| `optimization.central_diff` | false | central-difference Jacobian (2nd-order) |
| `optimization.bfgs` | false | BFGS-augmented damping |
| `optimization.adaptive_damping` | nil | per-variable adaptive damping (see §1a) |
| `optimization.region_active` | nil | Okudaira Region Active Method (see [region-active.md](region-active.md)) |
| `optimization.back_focus_solve` | nil | hard back-focus solve adjusting the target surface thickness to the paraxial / spot / wavefront best focus (see [optimize.md](../optimize.md#back-focus-solve-optimizationback_focus_solve)); its `schedule` follows the merit schedule's dominant mode |

## 7. Shared / local variables (multi-config)

In multi-config mode a **shared variable** binds one normalized component to
several surface parameters across configs via `scale`/`offset` bindings
(`param = scale·x + offset`), letting e.g. a group shift move the same group in
every zoom position. A **local variable** targets one surface parameter of one
config. A **variable link** defines a dependent variable whose value is computed
from another variable (shared, local, or another link) via
`value = scale·source + offset`. Links do not occupy the optimisation vector;
their values are derived during `applyVariables` after all independent variables
are applied. Links are processed in definition order so a link can reference
another link that appears earlier. All configs' merits are summed (weighted by
config `weight`) into a single objective, and the Jacobian is computed with
respect to the combined shared+local variable vector.
