# Escape-function global optimization

## References

The escape-function method was originally proposed by Masaki Isshiki and
Hiroki Ono. The first implementation was carried out by Ono using the OSLO CCL
(C-compatible language) environment.

- M. Isshiki, H. Ono & S. Nakadate: "Lens Design: An Attempt to Use 'Escape
  Function' as a Tool in Global Optimization," *Optical Review* **2**(1), 47–51
  (1995). DOI: [10.1007/s10043-995-0047-5](https://doi.org/10.1007/s10043-995-0047-5)
- M. Isshiki, H. Ono, K. Hiraga, J. Ishikawa & S. Nakadate: "Lens Design:
  Global Optimization with Escape Function," *Optical Review* **2**(6), 463–470
  (1995). DOI: [10.1007/s10043-995-0463-6](https://doi.org/10.1007/s10043-995-0463-6)
- M. Isshiki: "Global optimization with escape function," *Proc. SPIE* **3482**,
  104–114 (1998). DOI: [10.1117/12.321984](https://doi.org/10.1117/12.321984)

---

DLS (see [dls-optimization.md](dls-optimization.md)) converges to a *local*
minimum. The escape-function method (Isshiki–Ono style) turns a sequence of DLS
runs into a *global* search: after each convergence a smooth **bump** is added
to the merit landscape around the found minimum so the next run is pushed out
of that valley and can discover other local minima.

## 1. The escape bump

For each recorded minimum `p` with height `H_p` and width `W_p`, the merit is
augmented with

```
E(x) = Σ_p  H_p · exp( −d²(x, p) / W_p² )
```

where `d(x, p)` is the **normalized mean-squared distance** between `x` and the
minimum `p`. The bump is Gaussian: large near the minimum, negligible far from
it, so it deforms the landscape only locally and leaves distant regions — and
their local minima — essentially unchanged.

### Normalized distance

The distance is measured in the normalized variable space (each variable
scaled by its `min..max` range):

```
d² = (1/N) Σ_active  w_j · ( (x_j − p_j) / scale_j )²
```

- Variables with `min == max` (fixed) are **excluded** from the distance.
- Per-variable weights `w_j` (default 1) come from `variable_weights`, keyed by
  parameter name (`curvature`, `thickness`, `nd`, `vd`, …). They normalize the
  physical scale differences between variable types.

### Residuals

The wrapper exposes the escape contribution as residuals:

```
r_escape = √H_p · exp( −d² / (2 W²) )
```

so that `r² = H_p·exp(−d²/W²)`, i.e. the square of the residual is exactly the
escape term. The DLS finite-difference Jacobian therefore captures the escape
gradient naturally — no special-casing needed in the solver.

## 2. The two-step cycle

Each worker repeats, up to `max_cycles` times:

1. **Escape DLS** — run DLS with all recorded minima's bumps active, starting
   from a nudged state. The bumps push the solution away from known minima.
2. **Clean DLS** — run DLS with the bumps cleared, starting from the escaped
   point, to converge to the *true* local minimum of the unperturbed merit.

Step 1 is what separates the two global methods: `escape` always installs the
bumps, while [`pso`](pso.md) never applies the escape function at all — its
swarm minimises the plain merit. Step 2 is switchable with `clean_dls`
(default `true`):

- `clean_dls: false` records the escaped point (or the glass phase's output,
  when one ran) instead of running step 2. The clean phase is still *selected*
  — `PhaseClean` and its phase weights are installed before the point is read —
  so the recorded merit and the validation are computed under exactly the
  weights a real clean solve would have been judged on, and the `clean_dls`
  cycle event reports `status: skipped`. The post-glass retry and the
  glass-hull rescue re-solve are clean DLS solves too and are skipped with the
  phase.

The true minimum is then classified:

- **New** (normalized distance to every known minimum > `distance_threshold`):
  record it as a new `Point{X, Merit, H, W, Status}`.
- **Repeat** of a known minimum: **strengthen** the nearest bump (`H ×= h_mult`,
  `W ×= w_mult`) and double the restart offset, so the next escape run starts on
  a steeper part of the (now taller/wider) bump. If the repeat arrives with a
  **better** merit, the stored `X`/`Merit` of that minimum are replaced (keeping
  the strengthened `H`/`W`), so the search always keeps the better data — the
  version counter (`Store.Replace`, exposed to `--save` file versioning)
  records how many times a minimum has been improved.

The classify-and-record step is one atomic operation (`Store.Record`: find the
same minimum, strengthen it, replace it when better, else append). Checking and
mutating under one lock is what keeps a multi-worker run deterministic: the old
check-then-act sequence let two workers both append a near-identical minimum, or
one append while the other replaced, so the recorded set depended on arrival
order.

Infeasible basins are additionally classified by an optional `ValidateFn` (see
[Infeasible basins](#infeasible-basins) below). A feasible minimum is recorded
as before; an infeasible one is recorded as an infeasible basin (with its own
escape bump to prevent re-visiting) but never listed as a solution.

The starting point for the next cycle is a deterministic perturbation of the
last true minimum (`restartPerturb = 0.1` of the normalized range). Starting
exactly on a recorded minimum would give a zero escape gradient (the bump is
flat at its own centre), so the nudge is necessary.

### Constraint interaction

When `optimization.region_active` is enabled (see
[region-active.md](region-active.md)), the active-set classification is
re-evaluated at the start of each DLS iteration within every escape cycle.
This means the set of binding constraints can change between escape/clean
phases — constraints inactive at one local minimum may become active at
another, which supports thorough global exploration.

### Infeasible basins

In lens design, some regions of variable space produce broken geometries: rays
miss the stop, clear apertures clip the beam, or surface curvatures cause
negative thicknesses. A DLS solver will happily converge to a local minimum
inside such a basin — the merit may be low (all the rays that *do* reach the
image have small spots) but the design is useless. Recording these as minima
pollutes the solution list and wastes escape bumps on invalid regions.

The `ValidateFn` callback addresses this. After each clean DLS converges, the
cycle calls `ValidateFn` with the converged point. The function traces the
pupil grid through the optical system and classifies the point:

- `feasible_local_minimum` — the point passes validation and is recorded as a
  normal minimum (solution).
- `infeasible_basin` — the point fails validation (e.g. insufficient field
  throughput); it is recorded in a separate `InfeasibleBasins` list and
  receives its own escape bump so the search avoids the broken region, but it
  is **not** listed as a solution.
- `evaluation_failure` — the merit is NaN or Inf; the point is not recorded at
  all (no bump, no solution).
- `interrupted_partial` — not a converged minimum: the best point of a DLS
  solve aborted mid-iteration by a hard stop. It is recorded for inspection and
  written to its `--save` file, but never listed as a feasible solution.

The validation is a cheap post-DLS check (one pupil-grid trace per field), not
a mid-iteration abort. This keeps the DLS solver clean — no infeasibility hooks
inside the Jacobian — while still preventing the search from re-entering
broken basins.

The default criterion: any field with fewer than 30 % of its pupil rays
surviving the trace (the `field_alive` threshold, overridable with
`optimization.escape.min_throughput_ratio`) causes the entire point to be
classified as infeasible. This is consistent with the `field_alive` merit
term, so the two classifications agree; the merit side also carries the
unbounded `pupil_fill` kind so a partially clipped pupil is penalised during
the search rather than only rejected at the end. The ratio is measured with
`dls.PrescribedSurvival` — the full prescribed pupil (hex, no declared ellipse,
margin 1.0) — so `ratio ~ 1` is a design that delivers its declared pupil and
the 30 % default is lax: the
delivered-design checks allow only `+-0.03`, i.e. `ratio >= ~0.94` — use a value
near 0.9 for a design that is not deliberately over-vignetted (see
[escape.md](../escape.md#infeasible-basins)).

## 3. Parallel workers

`global_workers` (default 4) goroutines each run their own cycle, sharing a
single store of recorded minima. Recording a minimum is atomic, so the stored
set (its points, merits and version counters) does not depend on which worker
happens to finish first. Each worker's initial state is perturbed by a
deterministic, seed-derived offset (`initialPerturb = 0.05` default) so the
workers explore distinct neighbourhoods. Each worker builds an **isolated model**
(a fresh optimizer) so concurrent merit evaluations never share mutable state.
The escape-bump width is additionally a per-worker function of the index
(`W × (1 + i/(N-1) × (w_span-1))`, default `w_span = 2.0`), widening the spread
so workers drift toward different basins.

Because each DLS run inside a cycle parallelizes its own Jacobian across
`jacobian_workers`, the total goroutine count is `global_workers ×
jacobian_workers`; set `jacobian_workers: 1` when running many escape workers.

The escape phase — which carries the bumps — disables the DLS internal stall
perturbation (`DisableStallEscape`), which would otherwise fight the escape
mechanism. The bump-free solves (the clean re-optimisation, the glass phase and
the glass-hull rescue) keep it: a merit plateau — a saturated `field_alive`
bound, a vignetting discontinuity, a degenerate spot evaluation — has no
gradient, and the perturbation is what lets those solves leave it instead of
converging on it and recording a broken basin.

### Stalled-early-stop (phase-aware)

Escape-phase DLS solves have a capped iteration budget: `escape_iter_frac`
(default 1/3) of the full budget, floored at 50 iterations. With
`stall_early_stop` (default true), a solve whose best merit has not improved by
at least `stall_rel_tol` (default `1e-4`, relative) over a `stall_window_frac`
(default 0.2) window returns the best point found and the cycle moves on. The
clean re-optimisation phase always runs the full budget and never early-stops
(`EnableStallDone` is escape-phase only), so a slow, late-stage merit
improvement (a real source of the global best) is never cut off; it may still
need a DLS stall perturbation to move off a plateau.

## 4. Parameters

| Parameter | Default | Meaning |
|---|---|---|
| `global_workers` | 4 | parallel top-level goroutines |
| `max_cycles` | 10 | DLS cycles per worker |
| `max_seconds` | 0 | soft wall-clock budget in seconds, shared by all workers (0 = unlimited) |
| `distance_threshold` | 0.1 | normalized distance to call a point "new" |
| `h_initial` | 0.1 | initial bump height (escape strength) |
| `w_initial` | 0.5 | initial bump width (locality) |
| `h_mult` | 2.0 | strengthen factor on a repeated minimum |
| `w_mult` | 1.3 | widen factor on a repeated minimum |
| `variable_weights` | 1.0 each | per-parameter distance weights |
| `escape_iter_frac` | 1/3 | escape-phase MaxIter as a fraction of the full budget (min 50) |
| `w_span` | 2.0 | per-worker W scaling span |
| `stall_window_frac` | 0.2 | stalled-early-stop window as a fraction of escape MaxIter |
| `stall_rel_tol` | `1e-4` | stalled-early-stop relative merit threshold |
| `stall_early_stop` | true | stalled-early-stop in the escape phase (clean phase never stalls) |
| `initial_perturb` | 0.05 | normalised spread of parallel-worker start points |
| `clean_dls` | true | run the clean DLS that closes each cycle (false = record the exploration result as-is) |
| `keep_infeasible` | false | include infeasible basins in stdout YAML (`--keep-infeasible`) |

## 4b. Termination

The search normally runs `global_workers` workers for `max_cycles` cycles each.
A worker also stops early after `maxFail = 3` consecutive unacceptable DLS runs
(a solve that neither converges nor produces a finite, sane merit).

`max_seconds` adds a **soft** wall-clock budget shared by all workers: each
worker checks the shared deadline at the start of every cycle and stops as soon
as it is exceeded. The check only happens *between* DLS runs — a running solve
always completes, so the overshoot is bounded by one DLS run. This is a
coarse-grained stop: it never interrupts an in-flight DLS iteration. Minima
recorded before expiry are still reported, and the output sets `timed_out: true`.

A `SIGINT`/`SIGTERM` stops the search in three escalating stages, where the
first two each exit 0 with `interrupted: true`:

1. **First signal** cancels the shared context: workers stop at the next cycle
   boundary (the running DLS solve completes), everything is saved.
2. **Second signal** closes a mid-solve stop channel (`dls.Options.Stop`, wired
   via `RunOptions.HardStop → Cycle.hardStop → Wrapper.SetStop`). The running
   DLS aborts within one iteration — at the iteration top, after the pupil
   update, inside the line search, and between Jacobian column sweeps — and
   returns its best point so far with status `dls.StatusInterrupted`. The cycle
   records that partial point into the store (`Cycle.recordInterrupted`,
   guarded by `Iterations > 0` and a finite merit) with an explicit
   non-solution status: the validator may reject it as infeasible, otherwise it
   is `interrupted_partial`. It is saved to the `--save` file for inspection
   but excluded from `minima[]` and cannot replace a converged minimum.
3. **Third signal** force-quits with exit 1.

`max_seconds` remains a coarse-grained stop (checked *between* DLS runs; a
running solve always completes), so it never interrupts an in-flight iteration —
only the second signal does.

## 4c. Saving minima

`escape --save FILE` writes each recorded minimum to a versioned YAML file as it
is discovered (see `docs/escape.md`): `FILE0.yaml`, `FILE1.yaml`, … in discovery
order, with `FILE N.<version>.yaml` archives for superseded improvements. The
saver is wired through `Store.SetOnRecord` (invoked under the store lock, so
invocations from parallel workers are serialised), materialises each minimum via
`applyEscapeX`/`applyEscapeMulti` (which only read the glass catalog — race-free
against the worker models), and writes atomically (temp + fsync + rename) so a
hard kill never loses already-found minima.

## 5. Output

The best minimum (lowest true merit) is written to the top-level configs,
pipeline-compatible with `rayweave trace`/`plot`. Every discovered minimum is
listed in `global_result.minima[]` with its full surfaces and variable values,
so `escape extract --index N` can recover any of them as a clean lens YAML.
Each minimum also carries `features` — a compact fingerprint for comparing
minima against each other — with one entry per config (`id`) holding
`element_powers`: the thin-lens power of every lens element at the d-line, in
system order (the sum of the surface powers bounding each element, which for a
refractive element in air equals `(n-1)(c1-c2)`; mirrors are single-surface
elements with power `-2n/R`). `merit` stays at the minimum level as the
objective scalar. Every minimum in `minima[]` has `status: feasible_local_minimum`.

Infeasible basins (when `--keep-infeasible` is used) are listed separately in
`global_result.infeasible_basins[]` with the same structure, plus
`status: infeasible_basin` and `invalid_reason`. The `--save` flag never
includes infeasible basins.

## Relationship to DLS

- DLS provides the local-search engine; escape provides the global exploration.
- The escape bump is defined in normalized space and interacts with the same
  variable bounds; fixed variables are excluded from distance computations.
- Escape adds one residual per recorded minimum to the DLS model; the solver
  treats it exactly like any other residual.
