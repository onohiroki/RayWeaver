# Per-cycle optimisation diagnostics

**Status: implemented (`--diagnostics off|summary|full`).** The shipped shape
is summarised in §10; the rest of this note is the design rationale and the
full field set. This note is about what to report
*while* `optimize`, `escape` and `pso` run, so a failed or stalled run can be
diagnosed and the input settings adjusted without adding temporary prints or
re-running with a modified merit.

Today the run streams (`optimize --verbose/--log`, `escape/pso --verbose/--log`,
`escape --debug`) answer "which iteration/cycle ran and what was the scalar
merit?". They do not answer "why did the merit move or not move, which rays
survived, which terms and constraints dominate, and which setting should I
change?". The data mostly already exists inside the optimiser and the solver;
this note proposes what to surface and how to wire it in without changing the
optimisation itself.

## 1. Current state and gaps

| Command | Stream today | Missing for tuning |
|---|---|---|
| `optimize` | `iter` (merit, improvement, step_norm, variables, `constraints: [{residual}]`), `final`, end-of-run `breakdown`, optional `auto_weights` / `mode_change` / `adaptive_damping` | no constraint identity/value/active/λ/μ, no per-term value/target/contribution per iteration, no surviving-ray counts, no Jacobian conditioning or accept/reject/ρ/line-search/μ details |
| `escape` / `pso` | per-phase `cycle` events (status, `dls_status`, merit, phase-local values), `minimum` events, start/done; DLS internals only with `--debug` | no single per-cycle record; validation collapses to `min_status` + `invalid_reason` (no throughput ratio, no violating constraint names or values); no phase summary (iterations, accepted steps, merit before/after) without `--debug`; no field/constraint/term snapshot at the recorded point |
| all | `--log` is full JSONL, `--verbose` compact (escape/pso) | no option to turn on a richer per-cycle report |

Some useful measurements already exist but are only read post-solve or for a
boolean decision:

- `Optimizer.FieldThroughputs` (prescribed-pupil survival `Ratio`/`Points`) and
  `dls.PrescribedSurvivalPoints` — at end-of-solve warning and escape
  validation only; validation returns a reason but discards the numbers.
- `dls.IPoint` grids in `evalGridCache.spots` — `valid = count(OK)` per
  `(config, field, wavelength, grid kind)` is available after every base
  evaluation, but is not logged.
- `dls` per-iteration state: `rho`, `mu`, `actualReduction`,
  `predictedReduction`, `activeIndices`, `lambdas`, `muConJ`, line-search
  backtracking, `cond` (worst column-norm ratio and column `|cos|`),
  `singularCount`, frozen-at-bound variables.
- `optimize.FinalConstraintMeasurements` — named final constraint values;
  region-active `state.Active` and `state.Lambda` live in
  `optimizer.regionActive`.
- `BackFocusDiagnostics`, `MaxFieldRecoveryStats`, glass hull/attraction
  penalties, schedule mode weights / `auto_weights` — already maintained, but
  reported only at the end or as separate events.
- PSO `pso_iter` every 10 iterations — penalised `gbest_merit`,
  unpenalised `gbest_true`, swarm min/mean/max, restarts. It does not carry
  the final cycle's particle feasibility or constraint penalty.

## 2. Goals and non-goals

**Goals**

- One structured report **per optimisation cycle** (definition in §3) that
  answers, for a tuning user:
  1. Are rays alive, and where do they die? (merit-grid vs prescribed physical
     survival, per field; failure cause and worst margin)
  2. What is the merit made of right now? (per-term value/target/contribution,
     penalties, schedule/auto-weight state)
  3. What are the constraints doing? (id, value vs bound, error/residual,
     declared active, region-active state, λ/μ, violated?)
  4. What did the solver step do? (accepted/rejected, line-search depth, ρ, μ,
     step size, gradient norm, conditioning, singular, bounds)
  5. In global search, what did the cycle produce and why was it rejected?
     (new/repeat/improved/infeasible, all validation failures, phase
     before/after merit and iterations, escape bump geometry, PSO swarm
     state)
- Keep JSONL as the channel (`--log` full, `--verbose` compact), so
  `query --jsonl`, `list global`, MCP job `progress.jsonl` and `rwrun` keep
  working.
- Do not change any optimisation result: no extra merit evaluations that can
  feed back into the solve, no RNG/time in decision paths, no mutation of
  counters that affect later reporting.

**Non-goals**

- No per-cycle history in the pipeline YAML document (that would bloat saved
  lenses; the run log is the history).
- No dumping of every ray path unless a future explicit `full`/ray-level mode
  asks for it.
- No change to the existing acceptance/validation rules, only richer
  reporting of them.

## 3. What is a "cycle"?

- **`optimize`**: one DLS iteration (the existing `iter` record). The report is
  emitted once per iteration, including rejected/stalled iterations.
- **`escape` / `pso`**: one outer worker cycle —
  exploration (`escape_dls` or `pso`) → optional `glass_dls` → `clean_dls`
  (+ `clean_dls_retry`) → optional `hull_rescue` → validation → store
  `Record`. One `cycle_report` is emitted when the cycle reaches its outcome
  (or an abort/failure). The existing per-phase `cycle` events stay unchanged.
- DLS iterations *inside* a global cycle remain available through `--debug`
  (and should use the same per-iteration enrichment as `optimize`).

## 4. Information worth reporting

The table is ordered by how directly each item points at a setting. "Cost"
assumes the base evaluation is already happening; see §7 for details.

### 4.1 Rays and fields

| Field | Meaning / use | Cost |
|---|---|---|
| `fields[].merit_grid` | `{wavelength, kind, valid, total, ratio}` for the optical merit grid(s) actually used in the base evaluation (polar, field vignetting ellipse, `grid_margin`, search relaxation). `valid` = `IPoint.OK` count. Explains the merit the solver saw and whether it is clipping rays away. | free from `evalGridCache.spots` |
| `fields[].prescribed` | `{valid, total, ratio, threshold, pass}` on the full prescribed-pupil hex grid (margin 1.0, no ellipse, physical trace, ref wavelength) — the one `zoom`/`chief`, `vignetting_factor`, `FieldThroughputs` and escape validation use. Compare with `merit_grid`: a large gap points at reference-aperture exemption, `grid_margin`, vignetting ellipse or `allow_surface_crossing`. | one extra hex trace per config field per cycle (summary); captured free from validation/constraint traces in escape |
| `fields[].failure_reasons` | `{aperture, tir, missed, other}` plus per-reason surface (counts) for the prescribed grid. Tells whether to widen a diameter, fix geometry/TIR, or adjust the pupil/field. | full level: reuse trace with error surfaces / diagnostic tracer |
| `fields[].worst_margin` | `{mm, quality ("aperture"|"glass"|"tir"|"miss"), surface}` from a `SoftTrace` pass on the outermost field or all fields. Sign tells how far from passing. | full level: one soft trace per field |
| `fields[].chief` | chief-ray status (`ok`/`error_code`/surface) if cheaply available. | full level |

Tuning targets: `diameter` / `max_diameter` / `aperture_stop`, field
`vignetting`, `grid_margin`, `num_rays`, `field_alive` / `pupil_fill` /
`soft_spot_rms` / `beam_clearance`, `vignetting_factor` /
`min_throughput_ratio`, `max_field_recovery`, `allow_surface_crossing`,
`validation_num_rays`.

### 4.2 Merit composition

| Field | Meaning / use |
|---|---|
| `terms[]` | one row per active/scheduled merit term: `{config, source ("merit"|"mode"|"glass_phase"), mode, kind, field, wavelength, value, target, weight, auto_factor, effective_weight, residual, contribution, share}`. `value` vs `target` exposes a mis-scaled or wrongly targeted term; `share` = contribution / optical total shows which term owns the merit. |
| `penalties` | `{surface_gap, glass_hull, glass_attraction}` (same breakdown keys as the final `breakdown` event), plus `objective_total`, so the pieces reconcile with the solver merit. |
| `merit` | `{inner, escape_bump, constraint_penalty, total, best, improvement}`. During escape exploration `total` includes the bumps; `inner` does not — separates "merit improved because the bump moved" from real progress. `constraint_penalty` is the augmented-Lagrangian value added by `sumConstraintTerms`. |
| `schedule` | active mode, metric (`merit_ratio`/`ray_validity`/`phase`/...), metric value, mode weights, whether auto-weight factors changed this cycle, min/max ratio. Only when configured. |

Tuning targets: term weights, `merit_normalization`, `merit_auto_weighting`
(`share`, `update_interval`, `fixed_kinds`), `merit_schedule`
(`curve`/`anchor_from`/`anchor_to`), degenerate penalties, targets.

### 4.3 Constraints

Per constraint row, in the same order as `ComputeConstraints`:

```json
{
  "index": 0, "id": "efl_lock", "config": "config1",
  "kind": "equality", "measure": "efl",
  "field": 0, "surface": 0, "wavelength": 0.0005876,
  "declared_active": true, "region_active": true,
  "lambda": 12.3, "mu": 0.01, "weight": 1000,
  "value": 49.8, "bound": {"target": 50.0},
  "error": -0.2, "residual": -6.32,
  "penalty": 12.5, "violated": true, "rel_violation": 0.004
}
```

- `bound` carries the applicable fields (`target` / `lower` / `upper` /
  `band_width`, `softness`) so the log can be read without reopening the YAML.
- `error` is the unweighted `constraint.ComputeError` result; `residual` is the
  weighted `√weight·error` the solver sees; `penalty` is the augmented
  Lagrangian contribution currently added to the merit.
- `region_active` is the actual active-set membership (`ActiveConstraintIndices`)
  and is distinct from the user's `active: true`; `lambda` is the current
  multiplier, `mu` the per-constraint penalty weight `muConJ`.
- `violated` / `rel_violation` are informational; the solver's own convergence
  test and escape's 1 % feasibility rule remain authoritative.

Tuning targets: constraint weight, bounds/targets, `region_active` hysteresis
and λ limits, generated `min_throughput_ratio` weight, detecting conflicting or
unsatisfiable constraints. Tells the user why the merit is inflated by a
penalty, or why a constraint "does nothing" (inactive region, tiny weight).

### 4.4 DLS step and Jacobian

```json
"step": {
  "accepted": true, "line_search_tries": 1, "alpha": 0.5,
  "step_norm": 0.031, "applied_step_norm": 0.0155, "clamped": false,
  "actual_reduction": 0.004, "predicted_reduction": 0.006, "rho": 0.67,
  "mu_before": 1e-2, "mu_after": 3.3e-3, "gradient_norm": 0.08,
  "singular": false, "frozen_at_bounds": ["s1_curvature"],
  "evals": 21, "jacobian_ms": 410, "line_search_ms": 30
},
"jacobian": {
  "min_col_ratio": 1.2e-3, "min_col_var": "s3_thickness",
  "max_abs_cos": 0.998, "dup_vars": ["s3_thickness", "s4_thickness"],
  "worst_min_col_ratio": 1.2e-3, "worst_dup_cos": 0.998,
  "singular_count": 0
}
```

- `step_norm` is the proposed (normalised) step; `applied_step_norm` is
  `‖x_new − x_old‖` after line-search backoff and box clamping. `rho`,
  `mu_before/after`, and line-search depth explain acceptance/rejection.
- `jacobian` reports the **current** iteration's conditioning plus the
  cumulative worst values; `min_col_ratio` near zero names a dead/low-sensitivity
  variable, `max_abs_cos` near 1 names nearly duplicate variables. Names are
  the variable names, so no index-to-name lookup is needed in the log.
- `evals` and `jacobian_ms` cost a little but let a tuning user relate runtime
  to `central_diff`/`jacobian_workers`/term count.

Tuning targets: `mu`, `adaptive_damping`, `central_diff`, `bfgs`,
`max_iter`, `epsilon`, variable bounds/removal, duplicate variables
(`variable_links`), `stop` fast-return reasons.

### 4.5 In-run hard solves (optional deltas)

Snapshot counters around the cycle and report deltas plus the last state:

- `back_focus`: `{type, shift_mm, fields_used, fields_dropped, failures_delta}`
  (from `Optimizer.BackFocusDiagnostics`/`backFocusStats`).
- `power_solve`: active flag (and locked-variable state during glass phase).
- `max_field_recovery`: `{attempts, repairs, steps, failed}` delta.
- `hull_rescue` / `clean_dls_retry`: handled by escape phase summaries.

Tuning targets: choosing `back_focus_solve.type`/`reference_surface`,
disabling `power_solve`, adjusting `max_field_recovery`, or deciding a
per-evaluation hard solve is hiding the real gradient.

### 4.6 Global cycle (`escape` / `pso`)

In addition to the shared point snapshot at the recorded/final point:

- **Outcome**: `new` / `repeat` / `improved` / `infeasible` /
  `evaluation_failure` / `failed` / `interrupted`, plus `min_status`,
  `invalid_reason`, `store_index`, `best_merit` after the cycle.
- **Validation detail** (computed anyway, currently dropped):
  - `throughput[]`: every config/field `{valid, total, ratio, threshold,
    pass}`; all fields are measured, not only the first failure.
  - `constraint_violations[]`: `{id, config, kind, measure, value, error,
    rel_violation}` for the escape 1 % rule.
  - `failures[]`: all failing checks in priority order (geometry / surface
    gap, field height mismatch, throughput, glass hull, constraints,
    numerical), so a user does not fix one gate only to discover the next.
- **Phase summaries** (one per attempted sub-solve):
  `{phase, status, dls_status, iterations, accepted_steps, singular_count,
  before_merit, after_merit, inner_before, inner_after, escape_bump_before,
  after, elapsed_ms}`. Includes `glass_dls`, `clean_dls_retry`,
  `hull_rescue`, and `clean_dls: skipped` when disabled. The phase values
  expose retry/rescue rejection reasons (`clean_dls_retry: no_improvement`,
  glass-phase main-merit regression, etc.), not just the final outcome.
- **Escape geometry**: `{distance, threshold, fingerprint_distance,
  nearest_index, nearest_merit, bump_h, bump_w, bump_at_start,
  restart_amplitude, repeat_streak, explored, recorded, minima_total}`.
  Distance vs threshold says whether workers are exploring new basins or
  collapsing onto the same one; `bump_at_start` vs merit shows whether the
  bump dominates the reported merit.
- **PSO state**: `{swarm_size, gbest_merit (penalised), gbest_true,
  swarm_min, swarm_mean, swarm_max, restarts, reinitialized,
  constraint_penalty, feasible_particles, eval_count}`. In particular
  `gbest_merit - gbest_true` = the constraint penalty the swarm is paying;
  if it is large while `gbest_true` looks good, tune `gbest` /
  `constraint_penalty` / constraints rather than swarm size.

## 5. Output shape and controls

### 5.1 Channels

- **`optimize`**: extend the existing per-iteration `iter` JSONL record with a
  `"diagnostics"` object (and the `final` record with the final snapshot).
  Existing keys keep their meaning and order; consumers that ignore unknown
  keys are unaffected and `query --jsonl --where 'has("merit")'` does not
  double-count.
- **`escape` / `pso`**: add a new event **`event: "cycle_report"`** emitted
  once per completed/aborted outer cycle (after validation and `store.Record`,
  so `kind`, `index` and validation details are final). Existing per-phase
  `cycle`, `minimum`, `pso_iter` events stay as they are. The per-cycle
  report is a **compact line**; the large point snapshots go into a separate
  `event: "cycle_detail"` emitted only on selected cycles (§5.3). This keeps a
  long multi-worker campaign readable.
- Keep diagnostics out of the pipeline YAML document.

Example `escape` `cycle_report` (compact, one line per cycle — the default
diagnostics output for global runs):

```json
{"event":"cycle_report","cycle":3,"worker":1,"elapsed_ms":1840,
 "outcome":"infeasible","min_status":"infeasible_basin",
 "invalid_reason":"insufficient_field_throughput",
 "merit":0.184,"best_merit":0.091,
 "phases":[
   {"phase":"escape_dls","status":"accepted","dls_status":"converged","iterations":38,"accepted_steps":19,"before_merit":0.52,"after_merit":0.21},
   {"phase":"clean_dls","status":"accepted","dls_status":"converged","iterations":57,"accepted_steps":24,"before_merit":0.21,"after_merit":0.184}],
 "worst_field_ratio":0.271,"worst_field_id":2,"violated_constraints":0,
 "escape":{"distance":0.008,"threshold":0.1,"nearest_index":0,"restart_amplitude":0.2,"repeat_streak":1},
 "detail_emitted":true,"detail_key":"w1-c3-infeasible_field2"
}
```

When triggered (§5.3), the matching detail event carries the full snapshot
(validation all-field table, terms, constraints, fields, schedule, solves):

```json
{"event":"cycle_detail","detail_key":"w1-c3-infeasible_field2",
 "cycle":3,"worker":1,"outcome":"infeasible","anchor":"cycle_end",
 "validation":{
   "failures":[{"kind":"insufficient_field_throughput","field":2,
                "ratio":0.271,"threshold":0.9,"valid":17,"total":63}],
   "throughput":[{"config":"config1","field":0,"valid":63,"total":63,"ratio":1.0,"threshold":0.9,"pass":true},
                 {"config":"config1","field":2,"valid":17,"total":63,"ratio":0.271,"threshold":0.9,"pass":false}],
   "constraint_violations":[]},
 "diagnostics":{
   "merit":{"inner":0.184,"total":0.184},
   "terms":[...],"penalties":{...},
   "fields":[{"config":"config1","field":2,"prescribed":{"valid":17,"total":63,"ratio":0.271},
              "merit_grid":{"valid":23,"total":64,"ratio":0.359}}],
   "constraints":[...],"schedule":{...},"solves":{...}}}
```

`optimize` `iter` (summary level):

```json
{"iter":12,"merit":0.123,"improvement":0.004,"step_norm":0.02,
 "constraints":[{"residual":0.0},{"residual":-0.013}],"variables":[...],
 "diagnostics":{
   "anchor":"iteration_start",
   "merit_before":0.127,"merit_after":0.123,"best_merit":0.123,
   "merit":{"inner":0.123,"constraint_penalty":0.0,"total":0.123},
   "terms":[...],"penalties":{"surface_gap":0.0,"hull":0.0},
   "fields":[...],"constraints":[{"index":0,"id":"efl","value":49.8,"error":-0.2,...}],
   "step":{"accepted":true,"rho":0.67,"mu_before":0.01,"mu_after":0.0033,...},
   "jacobian":{"min_col_ratio":0.0012,"min_col_var":"s3_thickness",...},
   "schedule":{...},"solves":{...}
 }}
```

### 5.2 Levels and flags

Add one run-stream flag to `optimize`, `escape` and `pso`:

```
--diagnostics LEVEL   off (default) | summary | full
```

- **`off`**: current output exactly (byte-compatible except nothing added).
- **`summary`**: every cycle gets the compact report; in addition:
  - `optimize`: the full per-iteration snapshot in `iter.diagnostics`
    (terms, fields, constraints, step, Jacobian, schedule, solves) — one
    iteration is one line and this is the primary tuning surface.
  - `escape`/`pso`: one compact `cycle_report` per cycle (scalars + phase
    summaries + failing-gate summary), plus triggered `cycle_detail` snapshots
    (§5.3) carrying terms/fields/constraints at the cycle end.
- **`full`**:
  - `optimize`: adds per-cause failure histograms and worst soft margins per
    field (diagnostic prescribed-grid traces).
  - `escape`/`pso`: adds those same per-ray details to the triggered
    `cycle_detail` snapshots. The per-DLS-iteration `--debug` events inside
    escape remain the existing slim records; `full` does **not** turn on a
    per-iteration full snapshot for every DLS solve inside every cycle (see
    §5.3 and §10).

Why opt-in rather than always-on: `--log` currently stays compact for long
global campaigns, and the extra prescribed-survival trace is not free on
1–2-variable solves. Keeping `off` as the default preserves existing logs,
tests and speed; tuning runs use `--diagnostics summary`.

Stream behaviour:

- `--log FILE` (full JSONL) stores the complete `cycle_report` and the
  triggered `cycle_detail` records.
- `escape/pso --verbose` compact mode prints `cycle_report` with its compact
  scalar keys; `cycle_detail` is dropped from the compact stream unless the
  user asks for it (use `--log` for drill-down). `optimize --verbose` is
  already full JSON, so it prints `iter.diagnostics` directly.
- `query --jsonl` reads the new fields directly; `list global` recognises
  `cycle_report` and ignores both new events when rebuilding minima (so old
  and new logs both work); `pso_iter` remains as the lightweight in-cycle
  progress.

### 5.3 Volume policy for `escape` / `pso`

Global runs multiply cycles by workers; dumping the full §4 snapshot on every
cycle would be tens of megabytes of near-identical rows for a long campaign
(e.g. 8 workers × 200 cycles × ~30 KB). The useful signal is in **which**
cycles behave differently, not in repeating the same table.

Keep two event shapes:

1. **`cycle_report` — always, one compact line per cycle.** Scalar outcome,
   merit/best, phase summaries (phase, status, iterations, accepted steps,
   before/after merit), worst field survival and violated-constraint count,
   escape/PSO geometry scalars. Enough to see trends (`repeat` rate, infeasible
   rate, phase cost, distance drift, PSO penalty) with `query --jsonl`.
2. **`cycle_detail` — only on notable cycles.** Full terms/fields/constraints
   tables (and, at `full`, failure reasons/soft margins), linked by
   `detail_key`. Trigger it when at least one of these holds:
   - the outcome is **`new` or `improved`** (a candidate solution worth
     inspecting);
   - the cycle produces a **new global best**;
   - the cycle is **infeasible / failed** and the failure **signature**
     changed for that worker: signature =
     `(invalid_reason, failing field IDs, violated constraint IDs)`; a repeat
     of the same signature only refreshes the compact report (with
     `detail_key` pointing at the previous detail if desired);
   - the **first finished cycle of each worker** (baseline);
   - a **periodic heartbeat** (recommended default: first cycle and every
     `detail_every` cycles, e.g. 20; configurable or derived from
     `max_cycles`, default roughly 10 snapshots per worker campaign);
   - the **final cycle of each worker** (it may show why the search ended).

   This captures why a gate rejects points and what a good basin looks like
   without one full table per cycle per worker. Repeated infeasible basins are
   summarized by the compact report; if the user wants every cycle, a future
   `--diagnostics-every N` or `detail_every: 1` knob covers it.
3. **Do not put per-DLS-iteration full snapshots into escape by default.**
   Escape runs 2–4 DLS solves per cycle; a per-iteration full snapshot for
   each would multiply the volume again. Keep `--debug` (existing slim `iter`/
   `final` events) as the per-iteration switch, and when
   `--diagnostics full --debug` is requested, emit *enriched but bounded*
   `iter` diagnostics (solver stats + compact term/field/constraint summary),
   not the full nested tables, unless an explicit iteration-level flag says so.

`optimize` is different: one process has one solve and its per-iteration table
is the exact thing being tuned, so it remains one full `iter.diagnostics`
record per iteration under `summary`.

## 6. Where the data comes from and how to wire it

### 6.1 Shared diagnostic types

Create `internal/diag` (stdlib-only, JSON-ready structs) to avoid import
cycles between `dls`, `optimize`, `escape` and `cmd`:

```go
type Evaluation struct {
    Terms       []Term
    Penalties   Penalties
    Fields      []Field
    Constraints []Constraint
}
type Term struct { Config, Source, Mode, Kind string; Field int; Wavelength, Value, Target, Weight, AutoFactor, EffectiveWeight, Residual, Contribution, Share float64 }
type Field struct {
    Config string; Field int; AngleDeg float64
    MeritGrid []GridSurvival `json:"merit_grid,omitempty"`
    Prescribed *GridSurvival `json:"prescribed,omitempty"`
    FailureReasons map[string]int `json:"failure_reasons,omitempty"`
    WorstMargin *Margin `json:"worst_margin,omitempty"`
}
type Constraint struct { /* §4.3 fields */ }
```

`dls` can reference these types without importing `optimize`.

### 6.2 Solver (`internal/dls`)

1. **Per-iteration stats** (`internal/dls/diag.go`): capture what the solver
   already computes — accepted, line-search tries/alpha, proposed and applied
   step norm, actual/predicted reduction, `rho`, `mu` before/after, gradient
   norm, singular, clamped-by-0.5, frozen-at-bound variable indices, active
   constraint indices, per-constraint `λ`/`μ`/residual, **current** Jacobian
   conditioning (add a non-mutating `measure(H)` next to the cumulative
   `record(H)`), evaluation count and timings.
2. **Base-evaluation detail without extra traces**: add optional model
   interfaces, e.g.
   ```go
   type DetailedEvaluator interface {
       EvaluateDetailed(x []float64, opts EvaluateDetailOptions) (residuals []float64, d diag.Evaluation)
   }
   type DetailedConstraintEvaluator interface {
       ComputeConstraintsDetailed(x []float64) (residuals []float64, details []diag.Constraint)
   }
   ```
   `computeJacobians` calls the detailed variants for the **base point only**
   (perturbed columns keep the fast path). It returns the base detail next to
   `J, r`. The model captures the detail from the same `evalGridCache` and
   same `applyVariables` pass, so the residual vector is unchanged and no extra
   ray trace occurs for terms or merit-grid survival.
3. **Logger hook**: keep `dls.Logger`/`LogIter` unchanged (many implementations
   and tests use it). Add an optional interface such as
   ```go
   type CycleDiagnosticsLogger interface {
       LogCycleDiagnostics(iter int, stats IterationStats, eval diag.Evaluation)
   }
   ```
   called once at the end of each iteration (after `LogIter`, so key ordering
   and existing events stay intact), or pass a pointer to stats in
   `Options` when no logger implements it. `multiLogger`/escape `debugLogger`
   forward the optional interface.
4. **Run summary on `dls.Result`**: add a small `RunStats` aggregate
   (`AcceptedSteps` already exists; add rejected counts, singular count, worst
   conditioning, evaluation count, final μ) so the escape `Cycle` can report
   per-phase summaries without scraping logger events.
5. **Wrapper**: `escape.Wrapper` must forward the detailed interfaces to the
   inner model, **including the escape contribution**: `EvaluateDetailed`
   returns inner residuals plus the wrapper's escape residuals, and the
   detail records `escape_bump` separately from inner terms/penalties. The
   optimizer's `inner` merit and the wrapper's `total` merit are both reported.

### 6.3 Optimizer (`internal/optimize`)

1. **Refactor evaluation to collect details**: extract a common core used by
   `EvaluateMerit`, `ComputeResiduals` and `MeritBreakdown` that takes an
   `evalGridCache` and returns per-term `{value, target, weights, contribution}`
   plus penalties. Preserve arithmetic/order so residuals and merit are
   bit-identical (add a regression test comparing old vs new on random
   states).
2. **Field survival from the cache**: after the base evaluation, walk
   `cache.spots`:

   - `prescribed` keys → hex, margin 1.0, no ellipse, physical: count
     `OK`/`len(points)`.
   - default keys → optical merit grid: count `OK`/`len(points)`, tagged with
     field/wavelength.
   - `soft` keys → report weighted survival separately, not as a hard count.

   If no prescribed grid was traced for a config field (no `field_alive`,
   `pupil_fill`, or `vignetting_factor` constraint), `summary` level traces
   one hex grid per config/field using the **already applied** `surfaces`,
   `pupils`, `pupilZ` and `gc` from the base pass (not a fresh
   `applyVariables`, which would re-run back-focus solves and bump warning
   counters). Replace `PrescribedSurvivalPoints` with a counts-returning
   helper (or compute `valid = round(ratio*points)` from a new
   `Surviving int` on `FieldThroughput`).
3. **Constraints**: extend the constraint evaluation to return `value` and
   `error` alongside residuals, with the `types.ConstraintOperand` metadata
   (id, kind, measure, field, surface, wavelength, bound) and region-active
   state (`state.Active`, `state.Lambda` from `o.regionActive`). The solver
   merges `muConJ` and `activeIndices` by index. `gap`/hull/hull-attraction are
   reported from the same evaluation, not recomputed.
4. **Schedules / auto weights / solves**: snapshot `modeWeights`,
   `meritSchedule` active mode/metric, `meritAuto` change flag and factor
   range; snapshot `backFocusStats`/`BackFocusDiagnostics` and
   `MaxFieldRecoveryStats` before and after the cycle and emit deltas.
5. **Full-level extras**: add a diagnostic grid tracer that records per-ray
   failure reasons/surfaces from `pupil.Sample.ErrorCode` (the tracer already
   has it; `IPoint` drops it) and optionally a `SoftTrace` pass for
   `worst_margin`. Keep this out of the hot merit path; run only when
   `--diagnostics full` requests it. Also allow evaluating grid survival when
   no grid merit term exists (e.g. paraxial-only merit) — one ordinary field
   grid trace per field at reference wavelength.

### 6.4 Escape / PSO (`internal/escape`, `internal/pso`, `cmd/rayweave`)

1. **Validation report**: change the internal validator callback from
   `(MinStatus, InvalidReason)` to a `ValidationReport` carrying the existing
   status/reason plus `Failures []ValidationFailure`; keep the primary
   `InvalidReason` priority ordering so `global_result`/`minima` are
   unchanged. `escapeValidator` in `cmd/rayweave/escape.go` fills it from:
   - `FieldThroughputs` (add `Valid int`/`Total int` to `FieldThroughput`,
     collect **all** fields instead of returning on the first failure),
   - `FeasibilityConstraintViolations` (add measured value/bound/relative
     violation; evaluate all active constraints),
   - geometry/gap pair IDs, glass-hull offending IDs, field-height mismatch
     details, numerical failure.
   The existing throughput **threshold** (`min_throughput_ratio` or 0.3) is
   included per field.
2. **Phase summaries**: create a small `cycleRecorder` in `Cycle.Run` that
   appends a phase entry after each `dls.Solve` / explorer / retry / rescue
   using `dls.Result.RunStats` plus `InnerMerit` at phase start/end and
   `time.Since`. It also records the escape bump at start (`wrapper.EscapeMerit`)
   and the PSO explorer summary.
3. **Publish the cycle report**: after validation and `store.Record` (all
   continue paths also emit partial/failure reports), build the compact
   `cycle_report` event. Then apply the trigger policy (§5.3) to decide whether
   to build a `cycle_detail`: only on triggered cycles obtain the final point
   snapshot (terms/constraints/fields) from an optional
   `CycleDiagnostics(x)` capability on the inner model, implemented by
   `Optimizer` using the same detailed evaluator (one extra base evaluation
   per triggered cycle is negligible compared to three DLS solves, and the
   untriggered cycles pay nothing). Track per-worker `prevFailureSig`,
   `lastDetailCycle`, and `maxCycles` in the `Cycle`/worker state to implement
   the triggers. Forward `BreakdownProvider`-style capabilities through the
   wrapper's `inner` as `cycle.go` already does for `BreakdownProvider`; note
   that at this point the clean weights are installed (or restore the phase
   state) so the breakdown matches the recorded merit.
4. **PSO**: add summary fields to `dls.Result` (or an optional
   `ExplorerSummary` interface): gbest penalised/true, swarm min/mean/max,
   restarts, reinitialized count, constraint penalty, particle feasibility
   count, eval count. Attach to `phases[0]`/`pso` in `cycle_report`.
5. **Streams and consumers**:
   - `Progress.Event("cycle_report", ...)` (always per cycle) and
     `Progress.Event("cycle_detail", ...)` (triggered cycles only); add the
     compact scalar keys of `cycle_report` to `eventKeyOrder`; full mode emits
     all remaining keys. `cycle_detail` is full-stream data; compact mode may
     either drop it or emit the same compact root keys with
     `detail_key` (recommended: drop it, since `--log` is the drill-down file).
   - `cmd/rayweave/list_global_log.go`: add `cycle_report` and
     `cycle_detail` to `globalLogEventNames` (log detection) and ignore both
     in the minima parser; do not show them in `Log Events` unless useful.
   - `cmd/rayweave/main.go` + `internal/clispec/runs.go`: add
     `--diagnostics` to `Optimize`, `Escape`, `PSO` (`off|summary|full`;
     default `off`), thread through `runOptimize`/`runEscape`/`runPSO`.
     Existing `--debug` for escape remains the per-DLS-iteration event switch;
     `--diagnostics full` adds the detailed payload to triggered
     `cycle_detail`, not full snapshots for every DLS iteration.
   - `query --jsonl` needs no change (nested objects are already available in
     its expression engine); add examples in the docs.

### 6.5 Ordered implementation slices

1. **Slice A — DLS + optimize** (most tuning value, smallest surface):
   per-iteration stats, detailed base evaluation in `Optimizer`, term/field/
   constraint/step/Jacobian diagnostics, `--diagnostics` on `optimize`.
2. **Slice B — escape/pso cycles**: `ValidationReport`, phase summaries,
   compact `cycle_report` + triggered `cycle_detail` (trigger policy §5.3),
   PSO summary, `list global` log detection, `--diagnostics` on escape/pso.
3. **Slice C — full level**: failure-reason histogram, worst soft margin,
   per-wavelength grids, timing, help/docs/examples, performance checks.

## 7. Cost and determinism

- **Zero extra ray trace** for: solver step/conditioning stats, terms,
  penalties, constraint values/metadata/state, merit-grid survival, schedule/
  auto state, hard-solve deltas (all captured in the base evaluation and
  solver loop).
- **One extra hex grid per config field per cycle** for `prescribed` survival
  when no `field_alive`/`pupil_fill`/`vignetting_factor` guard is active.
  Typical 16-variable forward-difference iteration has ~18–20 evaluations, so
  this is ~2–5 % overhead; on a 1-variable solve it is larger. Escape gets
  the validation throughput numbers for free from validation already performed
  (it currently only returns a reason).
- **Full level** adds one diagnostic grid trace per field (failure reasons)
  and optionally one soft trace per field; never enabled by default, and in
  escape/pso only on triggered cycles (never for every cycle/worker), so the
  cost stays proportional to the number of interesting cycles. If this proves
  too costly, add an explicit `--diagnostics-every N` / `detail_every` knob.
- **Escape/pso volume**: compact `cycle_report` is O(cycles × workers), while
  nested snapshots are O(triggered cycles) — bounded by new/improved cycles,
  signature changes and periodic heartbeats rather than all cycles.
- **No feedback into the solve**: diagnostics are computed from the base
  evaluation already used for `J`/`r` (or an explicitly read-only extra path
  at cycle end), never from `applyVariables` that could re-run back-focus/
  power solves or increment recovery/warning counters. They must not alter
  RNG, ordering, floating-point accumulation for residuals, or control flow.
- **Parallel safety**: base evaluation detail is produced on the solver's
  main goroutine from the per-evaluation cache; worker-local loggers are
  already per-worker in escape, and `Progress` keeps its mutex. No shared
  mutable diagnostic state on the optimizer across workers.
- Formatting: sanitise NaN/Inf to 0 as `safeF` does today; use structs (fixed
  key order) for nested diagnostics; omit zero/empty optional fields to keep
  summary logs readable.

## 8. Verification

- **Solver**: unit tests for accepted/rejected paths, line-search retries and
  alpha, `mu`/`rho` evolution, singular solve path, frozen-at-bound variables,
  per-iteration vs cumulative conditioning, `dls.Result.RunStats`; verify the
  optimized `Result` is bit-identical with diagnostics on/off.
- **Optimizer**: detailed evaluation vs existing `EvaluateMerit`/
  `ComputeResiduals`/`MeritBreakdown` exact equality; terms sum to
  `objective_total` and merit; constraint details match
  `FinalConstraintMeasurements` and solver residuals; field survival matches
  `dls.PrescribedSurvivalPoints`/`FieldThroughputs`; no counter mutation
  (`backFocusStats`, recovery counters) when collecting diagnostics;
  multi-config and glass-phase merit paths.
- **Escape/pso**: cycle report emitted for new/repeat/improved/infeasible/
  evaluation-failure/retry/hull-rescue/clean-disabled/interrupted paths;
  `cycle_detail` trigger policy (first cycle per worker, new/improved, new
  best, signature change, periodic heartbeat, final cycle; repeat signatures
  suppressed); validation detail lists all failures and preserves primary
  reason; `list global` still parses old and new logs; compact `--verbose` key
  order tests; PSO summary matches `pso_iter`.
- **CLI**: `optimize --diagnostics summary --log` and `escape/pso
  --diagnostics summary --log` JSONL valid and filterable with
  `query --jsonl`; `off` reproduces current output; help/clispec tests.
- **Performance**: benchmark typical 3-field spot merit with/without
  `summary`; document measured overhead; verify memory (no per-cycle history
  retained on the optimizer).

## 9. Open decisions

1. **Default**: opt-in `--diagnostics` (recommended) vs always-on when
   `--verbose`/`--log` is present. Opt-in keeps existing logs/tests/speed;
   `--diagnostics-every N` can be added later if full data is wanted on long
   runs.
2. **`optimize` event shape**: extending `iter` (recommended, avoids double
   matches in `query --jsonl --where 'has("merit")'`) vs adding a separate
   `cycle_report` event for uniformity with escape.
3. **Prescribed survival every iteration**: include in `summary`
   (recommended; one extra hex trace per field) vs only when already traced /
   only in `full`.
4. **YAML vs CLI**: keep diagnostics as run-stream flags only (recommended,
   matches `--verbose`/`--log`/`--debug`); no `optimization.diagnostics`
   schema key unless config-file control is wanted.
5. **Failure-reason detail**: full-level diagnostic trace (recommended) vs
   always-on by extending `IPoint` in the hot path.
6. **Escape detail trigger cadence**: recommended defaults are first cycle per
   worker, outcome `new`/`improved`, new global best, failure-signature change,
   and a heartbeat every ~`max(1, max_cycles/10)` cycles (plus the final
   cycle). A fixed `--detail-every N` (default 0 = trigger policy only) and a
   `--detail-all` escape hatch can cover the "every cycle" case if needed.

## 10. As built

The shipped implementation follows the policy above with these concrete
shapes:

- **Flag**: `--diagnostics off|summary|full` on `optimize`, `escape` and
  `pso` (default `off`; an unknown value is rejected). `off` keeps the
  existing streams byte-compatible.
- **`optimize`**: each `iter` record gains a `diagnostics` object anchored at
  `iteration_start`: `merit` (`before`, `after`, `inner_before`,
  `constraint_penalty`, `best`, `improvement`, `relative_improvement`),
  `terms[]`, `penalties`, `fields[]` (`merit_grid[]` from the grids already
  traced + `prescribed` from one extra hex trace when no guard traced it),
  `constraints[]` (named, with declared/region active, value, bound, error,
  residual, penalty, λ, μ, violated, rel_violation), `schedule`, `solves`,
  `step` (accepted, line-search tries/alpha, proposed/applied step norm,
  clamped, actual/predicted reduction, ρ, μ before/after, gradient norm,
  singular, frozen_at_bounds, evals, timings) and `jacobian` (current and
  cumulative conditioning with variable names, singular count). `full` adds
  `failure_reasons` (aperture / TIR / missed / other) and `worst_margin`
  (`mm`, `quality`, `surface`) per field from diagnostic traces (physical
  prescribed hex grid, hard trace + soft-margin pass). The solver still emits
  the legacy `iter` keys; the `final`/`breakdown` end-of-run records are
  unchanged.
- **Solver integration**: `dls.Options.Diagnostics` plus optional
  `DetailedEvaluator` / `DetailedConstraintEvaluator` /
  `CycleDiagnosticsLogger` capabilities. The detailed base evaluation uses the
  same `evalGridCache` as the residual vector, so terms, penalties, constraints
  and merit-grid counts cost no extra ray trace. `Result.RunStats` carries the
  accepted/rejected/singular/evaluation counts and worst conditioning for phase
  summaries. Diagnostics never change `Result`.
- **`escape` / `pso`**: `cycle_report` is emitted once per finished cycle
  (compact writers included; keys added to the compact order: `outcome`,
  `detail_key`, `detail_emitted`, `worst_field_ratio`, `worst_field_id`,
  `violated_constraints`, `elapsed_ms`). Root fields: `cycle`, `worker`,
  `elapsed_ms`, `outcome`, `min_status`, `invalid_reason`, `merit`,
  `best_merit`, `phases[]` (phase, status, dls_status, iterations,
  accepted/rejected steps, before/after merit, inner before/after, elapsed ms,
  optional `run` `RunStats`), `violated_constraints`,
  `worst_field_ratio`/`worst_field_id` (from the validation table), and
  `escape` (distance/threshold/nearest index/merit/fingerprint distance/bump
  H,W/restart amplitude/repeat streak/explored/recorded/minima total) or
  `pso` (swarm size/iterations, penalised and true gbest, swarm min/mean/max,
  restarts, feasible particles, constraint penalty, eval count,
  reinitialized when a restart happened). `failed` outcomes omit
  `min_status`/`invalid_reason`.
- **`cycle_detail`** is full-writer only (`--log`; compact `--verbose` drops
  it) and is emitted on: outcome `new`/`improved`, cycle 0, failure-signature
  change for infeasible/failed/evaluation-failure outcomes, heartbeat every
  `ceil(max_cycles/10)` cycles, and the worker's final cycle. It carries
  `detail_key` (`w<worker>-c<cycle>`), the validation report (`failures[]`,
  `throughput[]` with all fields, `constraint_violations[]`), the phase list,
  and `diagnostics` (`terms`, `penalties`, `fields`, `constraints`, schedule,
  solves) from `Optimizer.BuildCycleDiagnostics` at the recorded point.
  `BuildCycleDiagnostics` snapshots/restores the back-focus counters so the
  read does not alter later reports; its constraint rows take region-active
  λ from the model (μ is solver-local and stays 0 there).
- **Validation detail**: when diagnostics are on, `escapeValidatorDetailed`
  collects every failing gate while preserving the legacy first-failure
  status/reason priority; `checkThroughput` now has a detailed twin that
  reports every field (valid/total/ratio/threshold/pass) and
  `FeasibilityConstraintDetails` supplies value/error/relative violation. With
  diagnostics off the legacy validator and throughput path are unchanged.
- **PSO**: `Explorer.LastSummary()` supplies the cycle report's PSO summary
  from the last swarm update (including restart re-evaluation).
- **Volume update**: the per-DLS-iteration events inside escape remain the
  existing slim `--debug` records; `full` enriches triggered `cycle_detail`
  snapshots only. This keeps the escape stream bounded by one compact line per
  cycle plus a few triggered snapshots per worker.
- **`list global`** recognises `cycle_report`/`cycle_detail` as run-log events
  and ignores them when rebuilding minima, so old and new logs both parse.
