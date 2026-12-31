# `rayweave optimize` — DLS optimization

DLS (Damped Least Squares) optimization of lens surfaces. Reads an
`optimization` section and (optionally) a `configs` section from YAML, runs the
damped least-squares solver, and writes an optimized YAML document with the
updated surface parameters.

```
rayweave optimize [--verbose] [--log FILE] [--diagnostics LEVEL] [--merit-auto-weighting MODE] [--glass-dir DIR] [--exclude-param LIST] < input.yaml
rayweave optimize snap [--glass-dir DIR] < optimized.yaml
```

`optimize snap` is a sub-subcommand (see [Snap to catalog](#snap-to-catalog-optimize-snap))
that does not run DLS.

## Options

| Flag | Description |
|---|---|
| `--verbose` | print per-iteration progress to stderr (JSONL) |
| `--log FILE` | write per-iteration progress to FILE (JSONL) |
| `--diagnostics LEVEL` | per-cycle tuning diagnostics: `off` (default), `summary` or `full` (see [Per-cycle diagnostics](methods/optimization-diagnostics.md)) |
| `--glass-dir DIR` | AGF glass catalog directory |
| `--glass-file FILE` | AGF glass catalog file (repeatable) |
| `--exclude-param LIST` | comma-separated target param names to drop from the optimization variables (e.g. `conic,a4,a6`) |
| `--merit-auto-weighting MODE` | automatic per-term merit-weight balancing: `off`, `initial`, or `adaptive` (overrides `optimization.merit_auto_weighting.mode`; see [Automatic merit weighting](#automatic-merit-weighting-optimizationmerit_auto_weighting)) |
| `--device MODE` | merit ray-trace device: `auto`, `gpu`, `cpu` (default), `software` — see [webgpu.md](webgpu.md) |
| `--gpu-adapter S` | GPU adapter index or name/vendor substring |
| `--allow-software` | let `--device auto` use a software adapter |
| `--gpu-list` | list the WebGPU adapters and exit |

The Jacobian and damping knobs are **input-YAML settings, not flags**:
`optimization.central_diff` (central-difference Jacobian, 2nd-order accurate,
2× residual evaluations), `optimization.bfgs` (BFGS-augmented damping, μ·B⁻¹
instead of μD; pair it with `central_diff`) and `optimization.mu` (initial
damping) have no command-line counterpart.

`--glass-dir` is written back into the output's `glass_catalog.directory`
(CLI/YAML rule); `--exclude-param` removes the named targets from the echoed
`optimization.variables`; `--verbose` / `--log` are run-stream flags.
`--merit-auto-weighting` is written back as
`optimization.merit_auto_weighting.mode` only when the flag is given, so an
unset flag leaves the input YAML untouched. `optimize snap` accepts only
`--glass-dir` (the snap settings are read from the input's
`optimization`/`glass_catalog`).

### Diagnostics

| Flag | Description |
|---|---|
| `--cpuprofile FILE` | write a CPU profile (pprof) to FILE |
| `--memprofile FILE` | write a heap profile (pprof) to FILE at exit |
| `--gorprofile FILE` | write a goroutine profile to FILE at exit |
| `--gogc N` | GC target percentage for the run (0 uses the compute-command default, 400) |

These are developer diagnostics: they do not change the optimisation, and an
empty file name disables the profile.

## Input — single-config mode

```yaml
optimization:
  method: dls
  jacobian_workers: 8       # parallel Jacobian goroutines (default GOMAXPROCS)
  max_iter: 100
  central_diff: true        # central-difference Jacobian (2nd-order, 2× cost)
  bfgs: true                # BFGS-augmented damping (μ·B⁻¹ instead of μD)
  allow_surface_crossing: true   # default; see Surface-crossing relaxation
  surface_gap_margin: 0.01       # implicit edge/rim floor (mm; 0 = off)
  surface_gap_weight: 1e4        # search barrier weight (0 = built-in default)
  adaptive_damping:         # per-variable adaptive damping (sensitivity-based)
    sensitivity_ema: 0.70
    classes:
      curvature:
        sensitivity_power: 1.20
        multiplier: 1.50
      thickness:
        sensitivity_power: 0.75
        multiplier: 0.50
  variables:
    - name: s2_curvature
      target:
        type: surface
        id: 2
        param: curvature
      min: -0.2
      max: 0.2
      active: true
```

The `configs[0].surfaces` hold the system, and the merit is defined either by
`optimization.merit` or `configs[0].merit`:

```yaml
configs:
  - id: config1
    surfaces: [...]
    merit:
      type: spot_rms
      terms:
        - kind: spot_rms
          field: 0
          wavelength: 0.0005876
          weight: 1.0
        - kind: distortion_pct
          field: 2
          weight: 0.5
```

### Surface-crossing relaxation (`optimization.allow_surface_crossing`)

When surface 1 is more strongly curved than surface 2, their sags can meet
inside the clear aperture: at the rim the front surface reaches a larger Z than
the back surface (`Z1 > Z2`, a negative edge thickness). A sequential ray then
hits surface 1 *behind* surface 2. The physical trace rejects the behind root
(or, worse, lands on the far side of the sphere), so the ray is lost or
mis-measured and a spot-only merit can silently improve by clipping the
crossed marginal rays away; DLS can also stall when those rays appear and
disappear across finite-difference steps.

By default during optimisation (`allow_surface_crossing: true`), a sequential
ray may intersect the **vertex-side cap** of the next surface on the backward
extension of its line (`t < 0`) when that surface lies behind the previous hit.
The ray stays in the surface sequence and continues to the image plane — the
segment from surface 1 to surface 2 runs backward in Z, the "drawn backwards"
path CODE V/ZEMAX show during optimisation — and its segment length uses
`|t|`. This keeps the merit finite and continuous while a trial lens is
temporarily self-intersecting, so the optimiser sees the crossed rays and is
pushed away from the crossing.

The relaxation is a **merit-smoothness rule only**: it is used for the smooth
objective terms and the search machinery that measures them (DLS/escape/PSO
merit residuals, merit-schedule metrics, automatic-weight updates and
back-focus solves, including the GPU merit kernel). Ray-survival guards always
use the physical forward-only trace regardless of this setting: constraints
(including `vignetting_factor`, generated `min_throughput`, `chief_ray_margin`
and `beam_clearance`), the guard merit terms (`field_alive`, `pupil_fill`,
`soft_spot_rms`), the `image_height_target` survival margin, field resolution,
`max_field_recovery`, schedule physical survival gates and escape/PSO
feasibility validation.

Everything outside the merit search also keeps the physical trace: post-solve
reports (`optimize`'s merit breakdown, constraint measurements,
spot-flatness/wavelength summaries and automatic-weight report),
`optimize snap` / `glass rank --merit-cost`, clear-aperture fitting
(`chief --clear-aperture`, `vignette`), and all performance commands (`chief`,
`zoom`, `trace`, `psf`, `wavefront`, `plot`, ...). Set
`allow_surface_crossing: false` to restore the pre-relaxation physical rule
for the merit objective too (useful for an A/B comparison).

### Surface-gap barrier and final physical audit (`optimization.surface_gap_margin`)

`allow_surface_crossing` only keeps the search merit continuous through a
temporarily crossed trial. It does not by itself forbid the solver from
returning a crossed design, so optimisation search also carries a
**geometry-only** adjacent-surface barrier:

- every glass element's edge (`front -> next surface`) and every
  element-to-element air gap (`air rear -> next glass`, crossing any
  materialized plane stop) is measured as
  `vertex thickness + sag(back, r) - sag(front, r)`, taking the minimum over a
  sampled radial profile up to the shared clear-aperture rim (or the prescribed
  beam radius when neither side declares an aperture). The sag uses the real
  surface profile (sphere, conic, polynomial/radial/Zernike asphere) clamped at
  the hemisphere radius, so an edge crossing inside the aperture is caught; a
  fixed diameter is not widened by the pupil.
- a shortfall below the margin contributes `sqrt(weight) *
  max(0, margin - gap)` to the smooth merit/residual path (zero above the
  margin, so a separated design's merit and Jacobian are unchanged). The
  barrier is present in every search evaluation (CPU/GPU batch scoring and
  merit breakdown) when variables or in-run solves can move a gap; it is not
  a user constraint and is never serialized.
- the default floor is `surface_gap_margin: 0.01` mm with
  `surface_gap_weight: 1e4`; set `surface_gap_margin: 0` to disable the
  barrier and the requirement, or raise it for a larger buildability margin.
- the DLS feasibility-repair hook also clears a crossed initial/trial point
  locally inside the declared variable bounds. After the solve, `Optimize`
  runs a **physical separation audit** at the returned point, repairs locally
  if any pair remains below the margin, and re-audits. The result is always
  reported in `opt_results.surface_separation` (`margin`, `min_gap`,
  `repaired`, `repair_steps`, `violations[]`). If a crossed pair cannot be
  cleared (for example, fixed geometry with no free variable that separates
  it), the status becomes `infeasible_geometry`, `optimize` prints the
  violating pair(s) and exits non-zero instead of reporting a successful
  design. Escape/PSO feasibility validation rejects the same point with
  `geometry_violation`.
  Reports, `optimize snap` / `glass rank --merit-cost`, seed selection and all
  performance commands never include the search barrier or the crossing
  relaxation; their audits and geometry are physical.

### Outermost-field recovery (`optimization.max_field_recovery`)

When the outermost field (largest |field angle|) loses its rays during the
optimisation search, the solver can pause the normal step and run a local
soft-margin recovery: the search trace of that field is run with `SoftTrace`,
which records a signed margin for every clear-aperture, TIR and
missed-surface condition, and recovery raises the worst signed margin by a
bounded pattern/projected-ascent search over the free variables. Each iteration
probes the variables inside a trust region, combines the improving directions,
and stops at the first point where the normal hard search trace passes again.
It is **opt-in**: absent from the config (or `enabled: false`) leaves the search
unchanged. Present a block to enable it.

```yaml
optimization:
  max_field_recovery:
    enabled: true        # default when the block is present
    step: 0.1            # trust-region step in normalised variable coordinates per iteration
    max_steps: 10        # local recovery iterations tried per failure
    min_survival: 0.0    # 0 = only the chief ray is checked; >0 also requires this grid fraction
```

All active free variables are eligible and every candidate is clamped to the
declared `[min, max]` bounds, so recovery never leaves the variable box and
makes a local move rather than jumping to a special target geometry. The
objective is the worst signed soft margin: the chief ray's minimum margin, plus
— when `min_survival > 0` — the quantile margin of the outermost field's soft
grid needed for that fraction of rays to pass. Recovery traces the **physical**
geometry and clear apertures (it does not inherit the merit search relaxation),
so a reference/image-surface clip is a lost field that recovery can restore.
The returned point is applied at the current iterate/trial point and the normal
DLS step resumes.
`opt_results.max_field_recovery` reports `attempts`, `repairs`, `steps` and
`failed` (`steps` counts the local recovery iterations tried).

Recovery is a **search-only** mechanism (like `allow_surface_crossing`): it is
called by the DLS solver during optimisation, while post-solve reports,
`optimize snap` / `glass rank --merit-cost`, clear-aperture fitting and all
performance commands keep the physical geometry.

Measured behaviour (why it is opt-in): on a controlled single-element test with
a strongly curved back surface and a 30° field, recovery restored the lost chief
ray and improved the final merit by more than an order of magnitude; on some
other field/curvature combinations the local move can enter a worse basin, so
compare against a run without it. Use `min_survival` when the whole outermost
grid, not just the chief ray, must be restored.

### Reference-surface aperture exemption (merit search only)

The reference/image surface is where the smooth merit measures the image, so a
declared sensor diameter (or `max_diameter` cap) does not act as a
clear-aperture limiter for the **smooth merit objective** (spot / OPD /
wavefront / PSF / MTF terms). Those search traces ignore the clear aperture —
`diameter`, `max_diameter` and `computed_diameter` — on the config's reference
surface (`chief.reference_surface` when declared and present), or on the
last/image surface when no reference surface is declared. The same exemption
keeps a tiny image-surface diameter from shrinking the merit grid's launch
aperture radius; it is independent of `allow_surface_crossing` and is on by
default during optimisation search.

Ray-survival guards and reports are **physical** and still clip at the declared
image-surface diameter:

- constraints (`vignetting_factor`, generated `min_throughput`,
  `chief_ray_margin`, `beam_clearance`, ...), including the search constraint
  residuals and `FeasibilityConstraintViolations`;
- guard merit terms (`field_alive`, `pupil_fill`, `soft_spot_rms`) and the
  `image_height_target` survival margin;
- field resolution, `max_field_recovery`, and the schedule's physical survival
  gate;
- `FieldThroughputs` / `WarnFieldThroughput`, escape/PSO feasibility validation,
  `zoom` / `chief`, post-solve reports (`MeritBreakdown`,
  `WavelengthBreakdown`, `SpotFlatnessDiagnostics`,
  `FinalConstraintMeasurements`, `MeritAutoWeightingResult`,
  `WarnBeamClipping`), saved results, `optimize snap` /
  `glass rank --merit-cost`, seed handover/selection, clear-aperture fitting
  (`chief --clear-aperture`, `vignette`) and all performance commands.

Thus the delivered-throughput definition is one physical number everywhere: a
reference-surface clip lowers `FieldThroughputs`, the throughput/chief-margin
constraints and the escape throughput verdict together. Increase the sensor
diameter (or remove the cap) when the field is meant to fit; the smooth merit
does not by itself hide the clip from the guards.

### Variable targets

`optimize` accepts the following surface parameters:

| Param | Meaning |
|---|---|
| `curvature` | surface curvature (1/mm) |
| `thickness` | axial thickness (mm) |
| `diameter` | fixed surface diameter (mm). A diameter variable writes hardware, so the surface is fixed for that evaluation and a later fit pass reports it rather than resizing it. A `diameter` variable on an `aperture_stop` surface is dead (the stop's clear diameter is re-solved from `chief.aperture`) |
| `nd` / `vd` | glass refractive index / Abbe number (model glasses) |
| `conic` | conic constant (on `asphere_polynomial` surfaces) |
| `a4` / `a6` / `a8` / `a10` / `a12` | even asphere polynomial coefficients (also addressable as `coefficient_0`…`coefficient_4`) |
| `power` | thin-lens power φ (1/mm) of the element containing the target surface (see below) |

Asphere coefficients can be excluded from the variable set wholesale with
`--exclude-param`.

#### The `power` variable

A `power` variable targets the element's **dependent solve surface** (the back
surface of a lens element):

```yaml
  variables:
    - name: s2_power
      target: {type: surface, id: 2, param: power}
      min: -0.04
      max: 0.04
```

The element's thin-lens power φ becomes the optimisation variable;
`applyVariables` re-solves the targeted surface's curvature via
`paraxial.SolveElementPower` after every curvature and glass variable is
applied, so the element power is exact — not finite-differenced geometry — and
matches the φ that `rayweave paraxial`'s `element_roles` reports. The initial
state reads φ from the surfaces (`ElementPowerCurvature`), so a flattened
zero-power start starts at 0 and the optimisation can **build** element power.
Declare the dependent back surfaces as `power` variables instead of
`curvature` variables (the power solve overwrites the curvature); the front
surfaces stay ordinary curvature variables.

The `power` variable composes with the escape glass phase: the non-glass lock
freezes the power variables (`Min == Max`), which activates the
power-preserving solve for exactly the glass phase — without any
`optimization.power_solve` section (whose initial-state snapshot would pin a
zero-power start's zeros forever). A surface driven by a power variable is
skipped by `power_solve`'s snapshot when both are declared, so the variable
wins. Adaptive damping treats `power` like curvature (sensitivity power 1.20,
multiplier 1.50).

#### Entrance-pupil variables

The entrance-pupil position and diameter are optimisation variables of their own
(they are not surface parameters):

```yaml
  variables:
    - name: ep_z
      target: {type: entrance_pupil, param: axial_position}
      min: -30
      max: 0
    - name: epd
      target: {type: entrance_pupil, param: diameter}
      min: 4
      max: 20
```

`axial_position` requires `chief.pupil.mode: entrance_pupil_position` (a stop's
position is its paraxial image, so a position variable on an `aperture_stop`
document is rejected). `diameter` overrides the config's aperture
specification: it becomes the delivered EPD, and with an `aperture_stop` the
stop's clear diameter is re-solved. Multi-config documents use the same params
in `local_variables` (or a `shared_variables` binding), and the optimised
values are written back to `chief.pupil.axial_position` /
`chief.aperture.entrance_pupil_diameter`.

The former `type: pupil_model` / `pupil_model_*` spellings are rejected with a
migration error.

#### Glass (`nd` / `vd`) variables and catalogue write-back

An `nd` or `vd` variable targets the surface's `material`
(see [glass-catalog.md](glass-catalog.md) for the two material forms). It may be
declared in any of the three variable containers — single-config
`optimization.variables`, multi-config `local_variables`, or multi-config
`shared_variables` (via a `bindings` entry with `param: nd`/`vd`). A **shared**
glass variable keeps one element's glass a single degree of freedom across zoom
positions: the value is written to every bound surface, so all configs share the
same dispersion.

Whichever form is used, only the **surfaces the variable actually targets** are
rewritten (bindings only). A targeted **catalogue reference**
(`material: {key: …}`) is converted to a self-contained **inline** model glass
(`{nd, vd}`, `key` removed) seeded from the catalogue entry's `nd`/`vd`; the base
catalogue is never mutated. A surface that merely shares the same key but is not
targeted is **left untouched** — it keeps its key and its own dispersion. So an
optimised glass leaves the run as an inline model, and re-running the output
document reproduces the same dispersion without consulting the AGF files.

A **shared** `nd`/`vd` variable must be well defined:

- every binding must use the same param (`nd` or `vd`), and
- every bound surface must start from the **same glass** (the same catalogue key,
  or the same inline `nd`/`vd`).

A binding set that mixes glass and non-glass params, mixes `nd` with `vd`, or
binds surfaces with different initial glasses is rejected at startup with an
error. Use `--glass-variables` to declare one shared `nd`/`vd` pair per physical
element automatically (a single-config run keeps the `optimization.variables`
form). The generated set takes its elements from **every** active config, not
just the first: a zoom whose positions number their surfaces differently, or
give one position an extra element, otherwise left that element out of the
optimisation without a word. An element that is missing (or air) in some active
config binds only the configs where it exists — the glass cannot be shared with
a surface that is not there — and that partial binding is reported on stderr,
naming the surface and the configs it is absent from.

`glass_hull` and `glass_attraction` apply to shared glass variables as well.


## Input — multi-config mode

Multi-config mode is auto-detected when `shared_variables`, `local_variables`,
`variable_links`, or `configs[].merit` exist.

A config may state its own brightness with `configs[].aperture` (the same
one-of shape as `chief.aperture`: `entrance_pupil_diameter`, `f_number` or
`numerical_aperture`). It overrides the document-wide specification for that
position, so a zoom can hold F/# constant (each position states `f_number`)
or hold the EPD constant (state `entrance_pupil_diameter`). With an
`aperture_stop`, each config's stop clear diameter is solved from its own
effective aperture; an `entrance_pupil_position` uses it as the diameter.

A config may also state its own pupil position with `configs[].pupil` (same
shape as `chief.pupil`): a zoom position can image a different stop surface or
state its own plane. The per-config declaration wins over `chief.pupil`; the
optimiser resolves each config separately, and `entrance_pupil` variables
apply only where the effective mode is `entrance_pupil_position`.

```yaml
optimization:
  method: dls
  shared_variables:
    - name: group2_shift
      min: -5.0
      max: 5.0
      active: true
      bindings:
        - config: wide
          id: 3
          param: thickness
          scale: 1.0
          offset: 0.0
  local_variables:
    - name: wide_extra_space
      config: wide
      target:
        type: surface
        id: 4
        param: thickness
      min: 0.1
      max: 50.0
      active: true
  variable_links:
    # Concave/convex symmetry: surface 5 curvature = -surface 1
    - name: s5_curvature
      target:
        type: surface
        id: 5
        param: curvature
        config: wide
      source: group2_shift
      relation:
        scale: -1.0
      active: true
    # Cross-config coupling: tele surface 3 = wide surface 3 * 0.5
    - name: tele_group2
      target:
        type: surface
        id: 3
        param: thickness
        config: tele
      source: group2_shift
      relation:
        scale: 0.5
      active: true

configs:
  - id: wide
    name: Wide
    weight: 1.0
    active: true
    fields: [...]
    wavelengths: [...]
    surfaces: [...]
    merit:
      type: spot_rms
      terms: [...]
  - id: tele
    name: Tele
    weight: 1.0
    active: true
    fields: [...]
    wavelengths: [...]
    surfaces: [...]
    merit:
      type: spot_rms
      terms: [...]
```

Merit terms are evaluated per config and summed weighted by the config `weight`.
A `CONF` operand selects which config's merit terms are active for each rule.

### Variable links

`optimization.variable_links[]` declares dependent variables whose value is
**computed** from another variable — a shared, local, or earlier link:

```yaml
optimization:
  variable_links:
    - name: s5_curvature           # concave/convex symmetry: s5 = -s1
      target: {type: surface, id: 5, param: curvature}
      source: s1_curvature
      relation: {scale: -1.0}      # value = scale * source + offset
      active: true
```

- `value = relation.scale * source + relation.offset` (defaults `scale: 1`,
  `offset: 0`).
- Links **do not occupy the optimisation vector**: they are not varied, not
  finite-differenced and not counted in the variable-space dimension (the
  escape store/distance semantics therefore see only the independent
  variables). Their values are derived inside `applyVariables`, after every
  independent variable has been applied.
- Links are processed in **definition order**, so a link may reference another
  link that appears earlier in the list (chained relationships).

Typical uses: concave/convex surface symmetry (`scale: -1`), cross-config
parameter coupling (`source: cfg1_s1`, `relation: {scale: 0.5}`), and chained
relationships (`source: another_link`).

### Merit kinds

The full catalog of merit terms — every kind, its setting syntax, its effect and
its computation — is in
[merit-and-constraints.md](merit-and-constraints.md). The table below is the
quick summary.

| Kind | Quantity minimized |
|---|---|
| `spot_rms` | RMS spot radius on the reference surface |
| `spot_rms_t` / `spot_rms_s` | flux-weighted tangential / sagittal RMS spot (off-axis decomposition) |
| `spot_rms_worst` | `max`(tangential RMS, sagittal RMS) |
| `spot_rms_weighted` | flux-weighted (pupil-cell-area × intensity) RMS spot |
| `spot_ee_radius` | encircled-energy radius (`fraction` on the term, default 0.8) |
| `soft_spot_rms` | smooth equal-weight margin-aware spot RMS plus a vanishing progress-loss penalty; reduces to plain `spot_rms` when all rays pass (`soft_aperture` / `progress_weight`, default 0.05 mm each; CPU-only) |
| `spot_flatness` | field curvature as a spot: the field's equivalent focus shift `δz` (mm) minus the mean `δz` over `config.fields` at that wavelength — a common defocus is `back_focus_solve`'s business, only the spread is penalised |
| `spot_astigmatism` | astigmatic focal deviation (mm) from the same linear spot fit (target 0; focal separation = 2× the value) |
| `opd_rms` | RMS optical path difference across the pupil |
| `field_alive` | bounded pupil-aliveness deficit `max(0, threshold − valid/total)`; `target` sets the **threshold** only (default 0.3) — the residual is the plain deficit, so a high threshold never rewards a dead field |
| `pupil_fill` | unbounded pupil-fill deficit `(1 − ratio)/ratio` (capped at 999); defeats the "clip the pupil to shrink the survivor-only residual" incentive |
| `distortion_pct` | percent distortion (chief-ray vs paraxial height) |
| `lateral_color` | lateral colour (chief-ray height difference between two wavelengths) |
| `longitudinal_color` | longitudinal colour (EFL difference between two wavelengths) |
| `axial_color` | axial colour (back-focal-distance difference between two wavelengths) |
| `secondary_spectrum` | largest BFL departure from the F–C line over `wavelength_set` |
| `polychromatic_spot_rms` | white spot RMS about the common centroid (includes lateral colour) |
| `polychromatic_ee_radius` | white encircled-energy radius about the common centroid |
| `polychromatic_strehl` | white Strehl (target defaults to 1) |
| `polychromatic_mtf_sag` / `_tan` | white MTF at `frequency` (set a non-zero `target`); one Huygens PSF per field/set |
| `glass_role` | vd/nd vs the element's chromatic-role target (`surface_set[0]`, see below) |
| `seidel_spherical` / `seidel_coma` / `seidel_astigmatism` / `seidel_distortion` | the corresponding third-order Seidel coefficient |
| `wavefront_defocus` | paraboloid defocus `(a+b)/2` of the fitted wavefront OPD |
| `wavefront_astigmatism` | paraboloid astigmatism `√(((a-b)/2)² + (c/2)²)` |
| `wavefront_tilt` | paraboloid tilt `√(d²+e²)` |
| `wavefront_rms_residual` | RMS of OPD minus the paraboloid (high-order residual) |
| `wavefront_sphere_rms` | **reference-sphere residual RMS** — piston + tilt + defocus removed, **astigmatism retained**; the exact quantity `analysis psf --best-focus` reports as `rms_opd` and the direct Strehl determinant |
| `wavefront_sphere_pv` | reference-sphere residual PV (same model as `wavefront_sphere_rms`) |
| `wavefront_x2` / `wavefront_y2` / `wavefront_xy` / `wavefront_x` / `wavefront_y` / `wavefront_constant` | the raw paraboloid fit coefficients `a…f` |

The white diffraction kinds (`polychromatic_strehl`, `polychromatic_mtf_sag/tan`)
run one Huygens PSF per field and wavelength set; use them in a final
`merit_modes` stage or a short local refinement with a reduced
`optimization.diffraction_mtf.num_rays`/`grid_size`, never as a global
`escape`/`pso` merit. Their `target` is the desired Strehl/MTF (Strehl defaults
to 1; MTF needs a non-zero target). The PSF uses the optimizer's frozen pupil
centre and `ApertureRadiusForGrid` radius (including the grid margin), the
vignetting ray-count compensation and `optimization.diffraction_mtf.max_grid`
are forwarded. The gate's physical-pupil PSF can differ by that margin
oversampling, but the merit and grid terms see the same bundle.

The wavefront kinds fit the least-squares quadratic
`P(x,y) = a·x² + b·y² + c·xy + d·x + e·y + f` to the field's OPD sampled on the
reference surface (default: the last optical surface; override via
`chief.reference_surface`). The OPD is referenced to the best-focus point
(coherent-PSF-peak maximization), exactly like the `analysis wavefront` command, so the
coefficient values match the `analysis_results` wavefront `fields[].paraboloid`. The
`wavefront_sphere_rms`/`_pv` kinds instead evaluate the best-fit reference
sphere `S(x,y) = a + b·x + c·y + d·(x²+y²)` (piston/tilt/defocus only), so
astigmatism stays in the residual — matching the `analysis_results` wavefront
`fields[].statistics.rms`/`pv` and the `analysis_results` psf `rms_opd`/`pv_opd`. This is the
quantity the Strehl is computed from, so a `wavefront_sphere_rms` term (with
`target: 0`) drives the psf-reported Strehl directly, whereas the paraboloid
kinds drive the low-order coefficients separately. The pupil grid
follows `optimization.num_rays` and `optimization.grid_margin`, and — like
every grid term — is centred on the config's per-iteration frozen pupil, so the
DLS Jacobian stays consistent. A degenerate fit returns the bounded
`optimization.degenerate` penalty (see below).

The off-axis spot kinds (`spot_rms_t`/`_s`/`_worst`/`spot_rms_weighted`/
`spot_ee_radius`) address the blind spot of the rotationally symmetric,
uniformly-weighted `spot_rms`: it cannot separate coma (a tangential flare) from
astigmatism, is dominated by a sparse comatic tail, and ignores vignetting and
Fresnel reflection losses. Each grid ray is weighted by its pupil-cell area ×
mean transmitted intensity (see `docs/methods/merit-functions.md`), the
deviation is decomposed into the field's tangential axis (the image-plane
azimuth of `fields[].direction`, default Y) and the perpendicular sagittal axis,
and the five kinds target the tangential/sagittal/worst RMS, the flux-weighted
RMS, and the encircled-energy radius respectively. All five contribute
`(value − target)²`; they reuse the same frozen-pupil grid, so the DLS Jacobian
remains consistent. These kinds are the reference implementation of the
area-weighted spot statistics also reported by `chief`/`vignette`.

`glass_role` steers an element's glass toward the vd/nd its chromatic role
needs, judged by its y²-weighted power `w = φ·y²` against the opposite-sign
neighbours (`internal/paraxial`, the same element grouping as `asphere`): the
element with the larger `|w|` is the couple's crown (`vd* = 60`), the smaller
the flint (`vd* = 60·|w|/W_opp`, clamped 20…60), with a neutral 45 for
near-stop / partner-less elements. The role is sign-free, so it also expresses
the positive flint and the negative crown; `nd*` follows the normal glass line
plus a +0.04 boost for positive-power elements. The term contributes
`(vd_actual − vd*)² + K²·(nd_actual − nd*)²` as one signed residual (K = 60),
and the role classification is frozen each DLS iteration in `UpdatePupils` (see
`docs/methods/merit-functions.md`, §2 — including the worked Cooke-triplet
example showing the stop-suppressed middle flint). It is the directed gradient
that recovers a swapped flint/crown arrangement even when the imagery is not yet
converged.

### Conditional merit schedule (`optimization.merit_schedule`)

A fixed weighted-sum merit can be replaced by a **blend of named merit modes**
whose weights follow the evaluation state — e.g. run a colour-only merit while
the imaging merit is still unconverged, then ramp the imaging terms in. The mode
term lists are declared per config:

```yaml
configs:
  - id: config1
    merit_modes:
      - name: color_first
        terms:
          - kind: longitudinal_color
            wavelength: 0.0004358
            comparison_wavelength: 0.0006563
            weight: 1.0
          - kind: lateral_color
            field: 1
            wavelength: 0.0004358
            comparison_wavelength: 0.0006563
            weight: 0.5
          - kind: glass_role
            surface_set: [3, 5]
            weight: 0.01
      - name: full
        terms:
          - kind: spot_rms
            field: 0
            wavelength: 0.0005876
            weight: 1.0
          - kind: longitudinal_color
            wavelength: 0.0004358
            comparison_wavelength: 0.0006563
            weight: 1.0
```

and the weights are scheduled globally:

```yaml
optimization:
  merit_schedule:
    metric: merit_ratio        # merit_ratio | iteration | glass_role | spot_diffraction | phase | ray_validity
    curve: linear              # linear | sigmoid | step
    anchor_from: 1.0
    anchor_to: 0.05
    glass_surfaces: [3, 5]     # required when metric is glass_role
    modes:
      - name: color_first
        weight_from: 1.0
        weight_to: 0.0
      - name: full
        weight_from: 0.0
        weight_to: 1.0
```

`configs[].merit_modes` replaces that config's `merit`; configs without
`merit_modes` keep their fixed `merit` at full weight. **`merit_modes` without
a `merit_schedule` evaluates the config's fixed `merit`** (empty when
undefined) — the mode terms are ignored and the objective stays 0, so a
schedule is required for the modes to run. The schedule's weights
are continuous functions of the state metric (`merit_ratio`, `iteration`,
the `glass_role` residual aggregated over `glass_surfaces`, or `phase`),
are recomputed once per DLS iteration and frozen for it, and
`Σ residual² == merit` is preserved via per-term `√weight` scaling (see
`docs/methods/merit-functions.md`, §5). The `phase` metric (escape-only)
maps the escape-cycle phase to a numeric value on [0,1] (`PhaseEscape`→0,
`PhaseGlassSolve`→0.5, `PhaseClean`→1), enabling hard mode switches at
phase boundaries (e.g. an exploration mode with few terms during the
escape phase and a full local mode during the clean phase). `ray_validity`
(0…1) is the minimum relaxed beam clearance over every config and field,
measured against the clearance the design asks for — each surface's
`beam_clearance` `target` when the config declares one, otherwise 0.5 mm — and
clamped. It is 0 while a fixed clear aperture or a `max_diameter` cap clips the beam (or a surface is
unreached) and 1 when every measured aperture meets its target (the stop and
the image surface are excluded). Two refinements keep it honest: the value is
also the minimum of the field's **physical** surviving-grid fraction (an
effective-pupil-only measurement cannot report 1 while the real trace is dead),
and a config that declares no `beam_clearance` term defines no contract — it
keeps its fixed merit instead of gating the ramp, while the fallback to "every
clear aperture at 0.5 mm" applies only when no config declares a term at all.
Because the relaxed envelope is defined where
the real trace has no rays, `ray_validity` is the metric for a
**paraxial/analytic → real-ray homotopy**: start in a first-order/feasibility
mode and let `anchor_from`/`anchor_to` (default 0.1/0.9) ramp the real terms in
once the geometry is clear.
The active mode is reported in the output (`opt_results.active_mode`) and the
per-iteration weights as JSONL `weights` events.

A mode may also carry a `back_focus_type` (`paraxial` / `spot` / `wavefront`) so
the conditional schedule drives the
[back-focus solve](#back-focus-solve-optimizationback_focus_solve) type — see
that section for the dynamic switching.

### Merit weight normalization (`optimization.merit_normalization`)

The merit is `Σ weight·((value−target)/scale)²` (except `field_alive`, whose
`target` is an aliveness threshold — see the kinds table). Because the term kinds carry
very different units (spot RMS and focal length in mm, wavefront in mm, MTF
dimensionless), a weight that is large for one kind can be negligible for
another: a `spot_rms` of 1 µm with weight 3000 contributes ~3e-3, while a
0.3 mm `focal_length` error with weight 5000 contributes ~450. Enabling

```yaml
optimization:
  merit_normalization:
    enabled: true
    scales:                 # optional per-kind overrides (denominator)
      spot_rms: 0.003
      wavefront_rms_residual: 0.0005876
```

divides each term's residual by a characteristic scale so the weights become
comparable:

- **Spot kinds** use the diffraction-limited **Airy radius** `0.61·λ/NA` (from
  `paraxial.Compute`, the same NA the `spot_diffraction` metric reads), so a
  diffraction-limited spot normalizes to 1: `spot_rms` / `spot_rms_t` /
  `spot_rms_s` / `spot_rms_worst` / `spot_rms_weighted` / `spot_ee_radius`, and
`soft_spot_rms` for the smooth aberrated-stage objective (see
`merit-and-constraints.md` §3.1; `soft_aperture` is the failure-side/threshold
width and `progress_weight` the progress-loss penalty in mm). When
  the NA cannot be computed it falls back to the wavelength.
- **Focus-shift kinds** (`spot_flatness`, `spot_astigmatism`) use `2λ/NA²`, the
  plane shift that puts one wave of defocus at the pupil edge (NA recovered from
  the Airy radius as above): the normalized residual is "waves of curvature",
  comparable with the wavefront family. Fallback: the wavelength.
- **Other length-valued kinds** use the term's wavelength (mm), i.e. the
  residual is measured in **waves**: `wavefront_rms_residual` /
  `wavefront_sphere_rms` / `wavefront_sphere_pv`, `opd_rms`,
  `longitudinal_color` / `lateral_color`.
- **Kinds with no natural length scale** (geometric MTF, cumulant MTF,
  `focal_length` in mm, `field_alive`, `pupil_fill`, `distortion_pct`,
  `glass_role`, ...) keep scale 1.

A per-term `scale:` on a merit term overrides both the automatic scale and the
per-kind map, and works even when normalization is disabled. Normalization is
**off by default** (weights keep their raw units). The effective configuration
round-trips through the pipeline; `list optimization` shows the section.

To recalibrate weights, measure the actual per-term magnitudes first:
`optimize --verbose` emits a `{"event":"breakdown", ...}` JSONL line with each
term's contribution at the final point (see [Logs and `query`](#logs-and-query)).
For a systematic alternative to manual recalibration, see
[Automatic merit weighting](#automatic-merit-weighting-optimizationmerit_auto_weighting)
below.

### Automatic merit weighting (`optimization.merit_auto_weighting`)

`merit_normalization` makes term residuals comparable in units, but it is
static: two terms with the same weight can still differ by orders of magnitude
at a given design (e.g. a `1e-4` mm spot term beside a `0.3` mm focal-length
error), so a large term dominates the DLS line search while a small term is
effectively ignored. `optimization.merit_auto_weighting` adds a per-term
**auto factor** `a_i` that balances the terms' actual contributions while
preserving the designer's `weight` as the relative priority.

```yaml
optimization:
  merit_auto_weighting:
    mode: off                 # off (default) | initial | adaptive
    share: weight             # weight (default) | equal
    smoothing: 0.5            # adaptive log-update rate (0 = freeze, 1 = jump)
    min_factor: 1e-6          # clamp on a_i
    max_factor: 1e6
    min_residual: 1e-12       # skip terms below this fraction of the pool
    update_interval: 1        # adaptive update cadence (DLS iterations; 1 = every)
    fixed_kinds: []           # terms whose kind is listed keep a_i = 1
```

The merit becomes

```
M = Σ_configs w_cfg · Σ_terms a_i · w_mode · w_term · w_field · w_wavelength ·
    ((value − target)/scale)²
```

and `ComputeResiduals` carries `√(a_i · …)` so `Σ residual² == M` still holds.
`a_i = 1` when the section is absent (`mode: off`) or for a fixed term.

- **`mode: off`** (default): no factors and no behaviour change.
- **`mode: initial`**: at the document's initial state (`InitialState()`),
  measure every active term's base-weight contribution `W_i r_i²` (before the
  auto factor), compute `a_i` once so the adjustable terms' final contributions
  follow their target shares, then freeze the factors for the whole run. This
  is deterministic and comparable across workers, so it is available to
  `optimize`, `escape` and `pso`; every global worker builds its optimizer from
  the same document state and therefore shares the same initial factors.
- **`mode: adaptive`**: initialise as `initial`, then re-evaluate the factors
  at the top of every `update_interval`-th DLS iteration (after pupils and
  merit-schedule mode weights are resolved, before the Jacobian sweep). The
  update is a clamped, smoothed multiplicative step in log space; factors are
  frozen for the whole iteration (base residual, every Jacobian column and the
  line search), exactly like the pupil. **`adaptive` is currently accepted by
  `optimize` only**: a global run compares merits across workers and stored
  minima, and a path-dependent objective would make that ranking
  non-stationary. `escape` and `pso` accept `off` and `initial`; `adaptive`
  there is a usage error.

`share` chooses the target contribution shares of the adjustable pool:

- **`share: weight`** (default): each term's target contribution is
  proportional to its base weight `W_i` (config × mode × term `weight` ×
  field × wavelength), so `term.weight` remains the relative priority and a
  weight-10 term receives ten times the contribution of a weight-1 term.
- **`share: equal`**: every participating term gets the same target
  contribution, regardless of its base weight.

Fixed terms (listed in `fixed_kinds`, or a merit term with
`auto_weight: false`) keep `a_i = 1` and are excluded from the balancing pool;
the target contributions of the adjustable terms are normalised to their own
pool total (a full update with smoothing 1 preserves that total without
clamping; partial smoothing steps move towards it). Degenerate evaluations and
terms whose contribution is below `min_residual ×` the candidate pool total are
left unchanged rather than amplified. A typical guard setup is:

```yaml
optimization:
  merit_auto_weighting:
    mode: adaptive
    fixed_kinds: [field_alive, pupil_fill, beam_clearance]
configs:
  - id: config1
    merit:
      terms:
        - {kind: spot_rms, field: 0, weight: 1.0}
        - {kind: pupil_fill, field: 2, weight: 50000, auto_weight: false}
```

`share: weight` preserves the user's relative priority; `fixed_kinds` and
`auto_weight: false` keep feasibility guards outside the balance.
`merit_normalization` (and a per-term `scale:`) still supplies the unit
normalisation; auto weighting acts on the already-normalised residual and
composes with `merit_schedule` mode weights. Constraints, the glass hull and
glass attraction are not merit terms and keep their own solver-managed weights.

**CLI:** `--merit-auto-weighting MODE` sets the mode without editing the YAML
(`off` is useful to disable a document's `initial`/`adaptive` setting). The
effective flag value is written back to
`optimization.merit_auto_weighting.mode`; the input term `weight` values are
never rewritten. `rayweave optimize --merit-auto-weighting initial` and
`rayweave optimize --merit-auto-weighting adaptive` are the common invocations.

**Diagnostics:** `opt_results.merit_auto_weighting` records the effective mode
and share plus one row per participating term (config, source, term index,
kind, field ID, wavelength, base weight, auto factor, effective weight, final
contribution, and any skip/fixed reason). `--verbose` / `--log` emits an
`{"event":"auto_weights", ...}` JSONL record when factors are initialised or
updated; the final `breakdown` event already carries the effective-weight
contributions. The run summary prints a single `Merit weights: …` line when
the feature is active. The detailed algorithm, update formula and determinism
rules are in
[methods/merit-functions.md §6](methods/merit-functions.md#6-automatic-merit-weighting-optimizationmerit_auto_weighting)
and the configuration reference is in
[merit-and-constraints.md §4.4](merit-and-constraints.md#44-automatic-merit-weighting).

### Back-focus solve (`optimization.back_focus_solve`)

A **hard solve** that keeps the image plane at the desired focus during
optimization: after every variable application (and after `power_solve`) the
target surface's thickness is adjusted so the paraxial, spot-RMS or wavefront
best focus coincides with the image plane. It is the back-focus analogue of the
`power` variable / `power_solve` family, and runs per config, so a multi-config
zoom pins each config's own back focus.

```yaml
optimization:
  back_focus_solve:
    enabled: true
    type: paraxial             # paraxial (default) | spot | wavefront | white
    surface: 8                 # 0 = auto-detect (back air gap of the last powered element)
    reference_surface: 0       # spot / wavefront only; 0 = last optical surface
    num_rays: 200              # spot / wavefront only (pupil-grid rays per field)
    wavelength: 0.0005876      # spot / wavefront only; default = config reference wavelength
    weight_type: on_axis_only  # on_axis_only (default) | uniform | custom
    custom_weights: [1.0, 0.5] # weight_type: custom
    # type: white (wavelength-weighted polychromatic focus):
    objective: spot            # spot (closed form, default) | wavefront
    wavelength_set: design     # design | spectral | custom
```

`surface: 0` (the default) auto-detects the target: the back air gap after the
image-side-most **powered** element (that element's rear surface, whose thickness
is the back focal distance). A powerless window / filter before the image plane
is skipped, so the gap chosen is the one *before* it and the downstream block
(the window and the image plane) translates rigidly. An explicit `surface` ID
must exist; an invalid ID disables the solve.

- `type: paraxial` shifts the image plane to the paraxial second principal focus
  (`paraxial.Compute`, `SecondPrincipalFocus`) — fast, but blind to real-ray
  aberration (it ignores spherical aberration, field curvature and vignetting).
- `type: spot` places the plane at the **geometric spot-RMS minimum**
  (`psf.SpotFocusShift`: the flux-weighted spot radius² summed over the selected
  fields, minimised in closed form) — a real-ray focus without the wavefront
  solve's cost: the spot radius is an exact quadratic of the plane, so one
  pupil-grid trace per field yields the minimiser, instead of the ~20
  evaluations of the coherent-peak search. Intermediate in accuracy and cost.
- `type: wavefront` references the wavefront to the **best-focus point**
  (`wavefront.Compute` with `BestFocus`, sphere center from the coherent-PSF-peak
  maximization) — accurate but far more expensive.
- `type: white` places the plane at the **wavelength-weighted polychromatic
  focus**. `objective: spot` (default) minimises
  `Σ w_field · w_λ · spot RMS²` in closed form (one grid trace per field and
  wavelength); `objective: wavefront` is the weighted mean of the per-wavelength
  wavefront best-focus shifts. The wavelength set comes from
  `wavelength_set` (`design` default, `spectral` or `custom`). See
  [methods/polychromatic.md](methods/polychromatic.md).

For the `spot` and `wavefront` types, `reference_surface: 0` uses the last
optical surface, `num_rays` defaults to 200 (the pupil-grid rays traced per
field and wavelength), `wavelength` defaults to the config reference wavelength,
and `weight_type` selects the fields combined into the focus determination
(`on_axis_only` default, `uniform`, or `custom` with `custom_weights`). For
`spot` that combination is the plane minimising `Σ w_field · spot RMS²` over the
selected fields — every field measured about its own centroid, so a field with a
larger aberration floor does not drag the plane; its weight only scales its
contribution. The setting is YAML-only (no CLI flag); an unknown `type` is
reported once and falls back to the paraxial solve.

#### Partial solves: a degenerate field is dropped, not the whole solve

The `spot` and `wavefront` solves are **partial**: a field whose bundle cannot
be sampled (a clipped off-axis bundle under a tight aperture — the "only 0 valid
grid rays" / "paraboloid fit: singular normal matrix" failure) is dropped and
reported, and the solve still returns the best focus of the fields that did
analyse. Only when *every* field fails does the solve fall back to the paraxial
shift, so the image plane is never left stale while the merit keeps improving
against it. Dropped fields are counted in `opt_results.back_focus`
(`fields_used` / `fields_dropped` / `failures`) and reported on stderr
(throttled: the first three, then one in fifty).

On the **save path** (materialising a recorded minimum, `--save`, `escape
extract`), a real-ray solve must end at its own fixed point and must not change
branch with pupil sampling. A solve that does not settle after three passes or
is severely sampling-unstable (opposite sign, or more than 10% shift
disagreement) is not shipped: the save path falls back to the closed-form
`spot` solve (retrying at higher `num_rays`) and then to `paraxial`, reporting
the substitution. The 2% sampling warning is still emitted for smaller
disagreements.

#### Wavelength summary

A multi-wavelength merit also writes `opt_results.wavelength_summary`, one row
per config and resolved wavelength:

```yaml
opt_results:
  wavelength_summary:
    - {config: visible, wavelength: 0.00043583, label: g, weight: 0.142857, contribution: 0.0234}
    - {config: visible, wavelength: 0.00048613, label: F, weight: 0.285714, contribution: 2.9044}
    ...
```

`contribution` is the optical merit attributed to that wavelength (aggregate
`polychromatic_*` terms are split by their normalised weights), so the rows sum
to the optical merit. The section is omitted for a single-wavelength merit and
for a merit containing the white diffraction kinds (recomputing their Huygens
PSFs just for the report is too expensive).

#### Dynamic type switching (`back_focus_solve.schedule`)

When a merit schedule is active, the back-focus type can switch between
`paraxial`, `spot` and `wavefront` as the optimization progresses — e.g. track
the focus cheaply with the paraxial solve while aberrations dominate, use the
real-ray `spot` minimum once the geometric spot is the meaningful focus, and
switch to the wavefront solve near the diffraction limit:

```yaml
optimization:
  merit_schedule:
    metric: spot_diffraction
    curve: step
    anchor_from: 3.0
    anchor_to: 1.0
    modes:
      - {name: spot,      weight_from: 1.0, weight_to: 0.0, back_focus_type: paraxial}
      - {name: wavefront, weight_from: 0.0, weight_to: 1.0, back_focus_type: wavefront}
  back_focus_solve:
    enabled: true
    type: paraxial             # fallback when no dominant mode sets a type
    schedule:
      dominant_threshold: 0.5
```

Each mode may carry a `back_focus_type` (`paraxial` / `spot` / `wavefront` /
unset). At the top of every DLS iteration the optimizer finds the dominant mode;
if its weight reaches `dominant_threshold` (default 0.5) and it declares a
`back_focus_type`, that type is used, otherwise the static `type` is the
fallback. The switch is a hard change (no blending) and, like the mode weights,
is frozen for the iteration. Modes without `back_focus_type` fall back to the
fixed `type`. A `schedule` section without a merit schedule is inert.

### Constraints

Constraints are defined via `optimization.constraints` (or per config) and
follow the `ConstraintOperand` format. Kinds: `equality`, `inequality_upper`,
`inequality_lower`, `band`, `fuzzy`. Multiple `equality` constraints are
supported (satisfiable targets converge; an unreachable target is reported with
a warning). `edge_thickness` constraints take the back surface via
`back_surface`; when it is omitted the next surface in system order is used.
Constraints are enforced with an augmented-Lagrangian penalty inside
the DLS solve. The full constraint catalog — kinds, measures, fields and
computation — is in [merit-and-constraints.md](merit-and-constraints.md).

## Output

Optimized YAML with updated surface parameters (and materialized model-glass
entries), plus the optimizer `result` section:

```yaml
result:
  before_merit: ...
  after_merit: ...
  iterations: ...
  status: ...              # converged | converged_gradient | converged_stalled | max_iterations
  variables: [...]         # per-variable before/after values
```

When automatic merit weighting is active, `opt_results.merit_auto_weighting`
reports the effective mode/share and the final per-term base weight, auto
factor, effective weight and contribution (see
[Automatic merit weighting](#automatic-merit-weighting-optimizationmerit_auto_weighting)).
Input term `weight:` values are preserved; the factors are results, not
rewritten inputs.

## Logs and `query`

`--log FILE` (or `--verbose`) writes one JSON object per line: `merit`,
`improvement`, `step_norm`, `variables`, `event: "breakdown"` lines carrying
a `terms` map for the per-term merit breakdown, and `event: "auto_weights"`
lines when automatic merit weight factors are initialised or updated (only
when `optimization.merit_auto_weighting` is enabled). These can be inspected
with `rayweave query --jsonl`:

```sh
rayweave optimize --log opt.jsonl < lens.yaml > out.yaml
rayweave query --jsonl --where 'has("merit")' -r merit < opt.jsonl
rayweave query --jsonl --where 'event=="breakdown"' \
  --each 'terms:key,value' --printf '  %s: %.6e' < opt.jsonl
```

With `--diagnostics summary` (or `full`) each `iter` record also carries a
`diagnostics` object for tuning: merit before/after/best, per-term
value/target/weight/contribution, penalties, per-field merit-grid and
prescribed-pupil survival counts, named constraint states (value, bound,
error, residual, penalty, region-active flag, λ, μ), step/line-search/μ/ρ
values and Jacobian conditioning. `full` additionally traces per-field ray
failure reasons and the worst signed soft margin. The schema and tuning guide
are in [methods/optimization-diagnostics.md](methods/optimization-diagnostics.md).
`--diagnostics off` (the default) leaves the log unchanged.

## Notes

- **The frozen pupil follows the lens.** `optimize` / `escape` / `pso` re-derive
  each config's grid centring at the top of every iteration
  (`Optimizer.UpdatePupils`), so the aperture position moves with the lens while
  staying frozen for the duration of one iteration — the base-point residuals
  and the Jacobian columns then share the same pupil, which is what keeps the
  derivatives consistent (and why the solve also settles the pupil once at its
  starting point, see
  [merit-and-constraints.md §2](merit-and-constraints.md#2-how-to-configure)).
  The plane is the stop's **paraxial image, the same for every field**, when
  the config has an explicit `stop_surface` — the pupil `chief` / `zoom`
  report for the design (the optimiser derives it directly now; it used to run a
  redundant chief pass to obtain the same plane); a **stop-free** config is
  prepared as a derived entrance pupil (the estimated aperture plane imaged
  through the front group), and `entrance_pupil_position` uses the stated
  `axial_position` / `chief.aperture` directly. An `entrance_pupil` position or
  diameter variable overrides the declaration per evaluation.
  A config is skipped unless `chief.reference_surface`
  is set **and** it declares fields (`chief.fields` / `configs[].fields`).
- **Paraxial image-height fields follow the current EFL.** A field declared by
  `image_height` with `image_height_mode: paraxial` — or with an
  `image_height_target` merit term, which implies paraxial resolution — is not
  frozen: its angle is `atan(H / |EFL_paraxial|)` from the current paraxial EFL
  on every evaluation (and all merit/constraint/throughput consumers share
  that angle). Pair it with an `image_height_target` merit term (`target: H`,
  or omitted to use the field's `image_height`) to drive the real stop-centre
  chief-ray height to the target and recover the field when its rays do not yet
  pass; the same evaluation is available as the `chief_image_height` /
  `chief_ray_margin` constraints. An angle-declared field with
  `image_height_target` and no `target` uses its current paraxial image height
  (`≈ |EFL|·tan θ`) as the target, aiming at zero distortion at that field. At
  the final geometry `opt_results.image_height_targets[]` reports the paraxial
  angle, target/delivered height, chief-ray margin/progress and whether the
  target is satisfied. A field with no target term and no paraxial mode keeps
  the legacy `real` behaviour below.
- **Image-height fields are frozen at the start geometry.** A field declared by
  `image_height` (rather than `angle`) is converted to a field angle once, when
  the model is built: `optimize` launches a single probe ray **through the
  entrance-pupil centre** and inverts the height/angle relationship. The launch
  must not come from the optical axis — with a stop on the first surface (the
  wide-angle zoom layouts) an axis launch reaches the stop ~`100·tan θ` off-axis
  and is clipped, which used to collapse every off-axis image-height field onto
  ~0° so the optimizer silently worked them on-axis. The solved angle is then
  **frozen for the whole run** and feeds the merit grid, the `image_height`
  constraint and the beam-envelope measurement alike. Resolving per evaluation made
  the field a function of the variables: the same field could be the declared
  4.868 mm at one evaluation and a 1.533 mm near-axis field at the next, and a
  spot-only merit is lowered by exactly that substitution — a run could then
  report a merit for a field the document does not declare.
- **An image-height field the system cannot form is reported, not folded onto
  the axis.** The resolved angle is accepted only when the height it delivers
  comes within 1 % of the request (the same acceptance `chief`,
  `zoom`, `psf` and `wavefront` apply, which abort on such a field instead of
  optimising it). When it does not — the height function steps over the request
  as the traced chief ray switches branch — the closest reachable angle is
  frozen instead, the run continues (a solve must never abort mid-search) and
  the summary carries a `Warning:` naming the config for each such field. Every
  run that declares an image-height field writes what it froze into the output
  document, one entry per field:

  ```yaml
  optimization:
    field_resolution:
      - config: config0
        field_index: 1
        field_id: 1
        requested_image_height: 4.868022426727439
        delivered_image_height: 2.741025836583559
        angle_deg: 7.5
        resolved: false
  ```

  `resolved: false` means the run optimised the closest reachable field, not the
  declared one, so a merit read off the document has to be read with that in
  mind. `rayweave zoom < doc` is the honest cross-check: it measures the
  declared fields and exits 1 on the same one. The rows are **re-measured at the
  solved geometry** before the document is written (the frozen angle is kept,
  but `delivered_image_height` / `resolved` describe the design being shipped):
  a run whose variables moved the design away from the frozen angle used to
  report the start-geometry height as resolved, while the same document traced
  26 mm and 0/74 rays there; `optimize` now prints a final `Warning: … the frozen
  … deg delivers … mm — the merit measured a field the delivered document does
  not form` for a field the solve broke (a field already unresolvable at the
  start is reported once, before the solve).
- **`optimize` is local-only on a stall.** After 10 consecutive iterations with
  no improvement the local DLS solve stops with status `converged_stalled` and
  returns the best point without injecting a coarse restart perturbation (the
  summary prints `WARNING: DLS stalled — …`). Multistart/global escapes belong
  to `escape`, `pso` and `seed`; those keep their own phase-aware stall-escape
  behaviour. When the solve reaches `max_iterations` with no accepted step (or
  with no improvement over a long tail), `optimize` also prints the same
  `WARNING: DLS stalled — …` line naming the worst Jacobian conditioning it saw:
  a near-zero column (a variable the merit barely responds to) or a
  near-parallel column pair (equal seed curvatures in a cemented group). See
  [methods/dls-optimization.md §3](methods/dls-optimization.md).
- **A dying field is reported.** The merit is evaluated over the rays that
  survive, so a merit without a liveliness guard (a bare `spot_rms`) can be
  lowered by clipping a field's pupil away. At the end of a solve `optimize`
  measures each config field's **full prescribed-pupil** survival
  (`dls.PrescribedSurvival`: hex lattice, no declared vignetting ellipse, margin
  1.0 — the same number `zoom` / `chief` report) and warns (stderr) about every
  field below 0.5. Warning only — the merit and the solve are untouched; the
  message is suppressed when the config already carries a `field_alive` /
  `pupil_fill` / `beam_clearance` term or a `vignetting_factor` constraint. See
  [merit-and-constraints.md §3.2](merit-and-constraints.md).
- **One vig number.** `field_alive` / `pupil_fill` are measured on the same full
  prescribed-pupil grid as `vignetting_factor`, the `ray_validity` gate and
  `zoom`: hex, margin 1.0, **no** declared `fields[].vignetting` ellipse. The
  ellipse is an input mask on the optical merit (spot / wavefront / OPD are
  traced on the vignetted pupil), not a second definition of vig. The old
  behaviour measured `field_alive` on the ellipsed grid and with
  `optimization.grid_margin` applied, so a field that declared 0.8 read 1.0
  there and 0.8 in `zoom`, and a launch margin of 1.2 made the constraint read
  lower than the delivered design.
- **A clipping clear aperture is reported.** A declared `diameter` nothing
  sizes to the beam clips the merit grid on a lens surface, and the optimizer
  would otherwise exploit that silently. (The reference/image surface is exempt
  from search clipping, as above.) At the end of a solve `optimize` measures, per config
  field and per sizing wavelength, the prescribed beam envelope on a dense grid
  with the computed-aperture check disabled — the measurement the
  `beam_clearance` constraint and `chief --clear-aperture` use, at
  `optimization.grid_margin` 1.0 so the grid's deliberate overfill is not
  reported — and warns (stderr) for every surface left in deficit, worst first,
  up to eight entries with a `(+N more)` tail. The stop is exempt (it defines
  the beam), and so is the reference/image surface (a wide field is supposed to
  spread there) and the implicit stop-free aperture (the tightest fixed surface
  is the prepared stop candidate). A fit-managed surface without a cap is
  skipped: its fitted report is not a clip, and the solver waits for the
  explicit fit pass. A surface whose `max_diameter` cap binds **is** reported,
  because the cap is a deliberate limiter. A config that already constrains
  `beam_clearance` / `beam_diameter` or carries a `beam_clearance` merit term
  is left alone (the constraint/term reporting names the violation there).
  Warning only; the merit and the diameters are untouched.
- **A dead diameter target on the stop is reported.** With
  `chief.pupil.mode: aperture_stop`, the stop's clear diameter is re-solved from
  `chief.aperture` every evaluation, so a `diameter` variable (or shared/local
  binding) on that surface has a zero Jacobian column. `optimize` / `escape` /
  `pso` warn once per such target. A `beam_clearance` /
  `beam_diameter` term on a fit surface is **not** tautological now: the
  computed report is ignored by the solver, so the measurement sees fixed
  hardware or a `max_diameter` cap and can guard clipping.
- **The solver never sizes a fit aperture.** `optimize`, `escape` and
  `pso` leave `computed_diameter` as the document states it; a declared
  `diameter` variable is user-requested hardware and is written like any other
  variable. The one aperture the solver does solve is an `aperture_stop`'s iris
  diameter from `chief.aperture` (the pupil specification, not a fit report).
  The saved minimum is otherwise the declared prescription. Report commands
  (`trace`, `analysis psf`, `analysis wavefront`) clip at the document's `computed_diameter`,
  while the optimizer's terms run on the solver prescription (a fit report is
  ignored; only `max_diameter` binds). When `optimize` / `optimize snap` writes
  its output document, it clears stale template reports and runs the vignette
  fit on the solved geometry for any surface without a fixed `diameter`, writing
  the fresh `computed_diameter`; fixed `diameter` hardware is unchanged. This is
  a save-time report only and never enters the merit. Use `vignette --freeze`
  when the fitted diameter should become hardware.
- `optimization.grid_margin` is clamped to ≥ 1.0; smaller values make the
  pupil grid smaller than the aperture and stall DLS. It inflates the
  **launch** only; it does **not** enter the vig denominator —
  `vignetting_factor`, `ray_validity`, `field_alive` / `pupil_fill` and the
  throughput check all measure at margin 1.0, the physical pupil.
- `optimization.min_throughput_ratio` (default unset/0 = off) makes a minimum
  field throughput an explicit search constraint. When set, every config field
  gets a generated `vignetting_factor >= ratio` inequality using the **physical**
  full prescribed-pupil survival (the same number `FieldThroughputs`, `zoom`,
  `chief` and escape validation use; a reference/image-surface diameter clips
  it) for DLS, escape and PSO search. A spot/OPD merit therefore cannot improve
  by retaining only a few clipped rays; the generated constraint is search-only
  (not written back to the document) and its final physical value/residual is
  reported in `opt_results.constraints` as `min_throughput:<config>:<field>`. `optimization.min_throughput_weight`
  sets the generated constraint weight (0 uses the strong built-in default).
  An existing stronger explicit `vignetting_factor` lower bound on the same
  field is kept instead of duplicated. Escape/PSO's
  `optimization.escape.min_throughput_ratio` /
  `optimization.pso.min_throughput_ratio` remain accepted as the same search
  constraint when the top-level key is absent; the top-level key takes
  precedence. See [merit-and-constraints.md §3.2](merit-and-constraints.md#32-pupil-coverage-kinds).
- `max_diameter: D` is the mechanical cap on a fit-managed surface; it clips
  the solver and the fit, and a binding cap is reported. Alongside a declared
  `diameter` it is ignored and removed from the output. The fit clearance
  itself (`--clearance-mm`, default 0.2 mm) belongs to the fit pass, not to
  `optimize`.
- `optimization.cam_solve: true` keeps the zoom linkage inside the solve: every
  merit evaluation re-solves the document's `cam:` airspaces to their per-position
  EFL targets before it measures anything, so a DLS step cannot trade an
  airspace against the other positions. The cam surfaces must not also be
  variables (the solve owns them and prints a warning if one is); a position
  whose solve fails keeps the variable layout so the merit still reports the EFL
  error. It runs after `back_focus_solve` and wins the back-focus thickness. See
  [cam.md](cam.md#cam-inside-optimize).
- `optimization.jacobian_workers` sets the goroutines used for the finite
  difference Jacobian (default `GOMAXPROCS`). The Jacobian is deterministic:
  the result is identical for any worker count.
- `optimization.allow_surface_crossing` (default `true`) lets the smooth merit
  trace hit the vertex-side cap of a surface that lies behind the previous hit
  when the two surfaces cross at that height (`Z1 > Z2`, e.g. negative edge
  thickness); the crossed segment runs backward in Z while the merit stays
  continuous. Constraints, ray-survival guards, recovery, field resolution,
  escape/PSO feasibility and all reports/performance commands always keep the
  physical forward-only rule. Set `false` for the pre-relaxation merit trace. See
  [Surface-crossing relaxation](#surface-crossing-relaxation-optimizationallow_surface_crossing).
- `optimization.surface_gap_margin` (default `0.01` mm; 0 disables) and
  `surface_gap_weight` (default `1e4`) keep every glass edge and
  element-to-element rim separated during search with a geometry-only merit
  barrier, and the final physical separation audit repairs a crossed returned
  point (or fails with `infeasible_geometry` if no variable can clear it). See
  [Surface-gap barrier](#surface-gap-barrier-and-final-physical-audit-optimizationsurface_gap_margin).
- `optimization.max_field_recovery` (opt-in, default off) raises the outermost
  field's worst signed soft-ray margin locally within the declared variable
  bounds when its rays stop passing during optimisation search, then resumes
  normal optimisation. Enable it with `max_field_recovery: {enabled: true}`. See
  [Outermost-field recovery](#outermost-field-recovery-optimizationmax_field_recovery).
- **Reference-surface aperture exemption (merit search only).** The smooth
  merit objective ignores a clear aperture (`diameter` / `max_diameter`) on the
  config's reference surface, or the last/image surface when none is declared,
  so an explicit sensor diameter cannot distort the merit or shrink the merit
  grid launch. Constraints and survival guards (`min_throughput` / `chief_ray_margin` /
  `field_alive` / `pupil_fill` / `soft_spot_rms` / `image_height_target`'s
  margin / recovery / escape validation) and all reports, saved results,
  `FieldThroughputs`, `zoom`, `optimize snap` / `glass rank --merit-cost`, seed
  handover/selection, clear-aperture fitting and performance commands stay
  physical. See
  [Reference-surface aperture exemption](#reference-surface-aperture-exemption-merit-search-only).
- `optimization.central_diff` switches to central-difference Jacobian
  (2nd-order accurate). Doubles the residual evaluations per iteration but
  improves gradient accuracy for tightly-coupled variables. **Strongly
  recommended when using `bfgs: true`** — forward-difference gradient errors
  make the BFGS inverse Hessian approximation unreliable.
- `optimization.bfgs` enables BFGS-augmented damping: the normal equations
  use `μ·B⁻¹` instead of `μD`, where `B` is the damped-BFGS inverse Hessian
  approximation. Gives superlinear convergence in well-conditioned valleys.
  **Always pair with `central_diff: true`** — BFGS alone may stall because
  noisy forward-difference gradients corrupt the Hessian update.
- `optimization.adaptive_damping` enables per-variable adaptive damping: the
  solver replaces the fixed μI damping with μD where D is a diagonal matrix
  derived from Jacobian sensitivity, variable class (curvature, thickness,
  asphere, etc.), and accept/reject history. This gives high-sensitivity
  variables stronger damping while letting low-sensitivity variables move more
  freely.
- A variable declared `min == max` (pinned) never leaves its pin. The
  normalized-space scale falls back to `1.0` when the span is non-positive, so
  an unguarded LM step walked the normalized coordinate freely and
  `denormalize` handed out `Min + n·1.0` — observed as `vp_dia` declared
  `min: 12.5 max: 12.5` yet delivered at 13.34 mm, i.e. the shipped entrance
  pupil disagreed with the design's EPD. The solver now pins such variables to
  `Min` and zeroes their Jacobian column.
- Grid traces for different (field, wavelength) pairs within a single merit
  evaluation are now parallelised across CPU cores.
- `configs[].ray_paths` is render-only metadata; the optimizer ignores it.
- Glass variables (nd/vd) are constrained to stay inside the glass hull when
  `optimization.glass_hull.enabled: true`. The region is chosen by
  `optimization.glass_hull.source` — `union` (default; built-in real-glass region
  ∪ the loaded catalogue/AGF), `builtin` (built-in region only), `catalog` (the
  loaded catalogue only) or `explicit` (an explicit `glasses:` `{nd, vd}` list,
  ≥3 points). `catalog`/`explicit` fall back to `builtin` when they cannot form
  a hull. Two further settings tune the soft constraint itself:
  `guard_band` (default `0.01`, `0` disables) evaluates the penalty against a
  hull shrunk by `guard_band × hull radius` — capped at half the centroid's
  clearance so the guarded zone stays a shell around the boundary — so the
  penalty's ramp onset, and with it the DLS balance point, rests **inside**
  the true hull instead of just outside it (exact catalogue points stay at
  zero penalty); `exploration_weight_factor` (default `0.1`) scales the whole
  hull-penalty term during a global run's exploration phase only (`escape`
  and `pso`; the glass/clean phases and a plain `optimize` run keep full
  strength), letting the exploration still cross the soft wall — see
  `docs/escape.md`.
- A `SIGINT`/`SIGTERM` stops the solve gracefully (`interrupted: true`, exit 0):
  the first signal interrupts the running DLS within one iteration and writes
  the best point found so far to stdout; the second force-quits (exit 1).

### Degenerate merit terms (`optimization.degenerate`)

A merit term that cannot be evaluated — a pupil grid with no valid rays
(a fully clipped off-axis beam), or a wavefront fit that fails even after the
derived-pupil fallback — returns a **bounded penalty** instead of the legacy
1e6 sentinel (which fed `weight·1e12` into the merit and stalled the DLS line
search). The penalties are configured per metric category:

```yaml
optimization:
  degenerate:
    spot_value: 0.1          # mm; spot_rms / spot_rms_t/s/worst / weighted / ee_radius / flatness / astigmatism
    opd_value: 1.0e-2        # mm; opd_rms
    wavefront_value: 1.0e-2  # mm; wavefront_* paraboloid kinds
```

All values default when unset (0.1 / 0.01 / 0.01 mm). Non-positive values keep
the built-in default. The fallbacks are sized to exceed a realistic residual —
the campaign's starting design reaches ~0.007 mm off-axis RMS (12 waves at
587.6 nm) — so a failed evaluation is never cheaper than a real measurement; a
too-small fallback lets the solver prefer killing the fit (the wavefront value
was 0.001 mm, below the realistic residual). The contribution is
`weight·value²` (e.g. a `wavefront_astigmatism` term at weight 14000
contributes at most `14000·(1e-2)² = 1.4`), staying bounded so a degenerate
off-axis field pushes the solver towards a region where the term can be
evaluated without exploding the merit. Successful terms are unaffected, so
their merit values are unchanged.

### Glass attraction (`optimization.glass_attraction`)

A soft-min potential field that pulls nd/vd glass variables toward the nearest
real catalog glass during optimisation. The attraction supplements the glass
hull: the hull prevents unphysical glass, the attraction actively pulls toward
real glass.

```yaml
optimization:
  glass_attraction:
    enabled: true
    kernel: distance            # distance (default) | gaussian
    sigma_nd: 0.03              # gaussian kernel width (normalised)
    sigma_vd: 0.03
    weight_from: 0.0            # weight at anchor_from
    weight_to: 1.0              # weight at anchor_to
    metric: merit_ratio         # iteration | run_iteration | merit_ratio
    anchor_from: 1.0            # metric value at t=0
    anchor_to: 0.2              # metric value at t=1
    curve: linear               # linear | sigmoid | step
    sensitivity_weighted: true  # per-glass vd sensitivity weighting (default false)
    sensitivity_metric: elasticity  # elasticity (only mode currently implemented)
    sensitivity_ema: 0.6        # EMA smoothing across iterations
    sensitivity_power: 1.0      # exponent for scale = (s/s_ref)^p
    sensitivity_ref: mean       # mean | max
    sensitivity_scale_min: 0.1
    sensitivity_scale_max: 4.0
```

**How it works:**

1. At startup, `BuildCatalogField` collects every glass in the catalog with
   valid nd/vd and normalises them to the default glass range
   (nd ∈ [1.413, 2.154], vd ∈ [16.48, 101.0]).

2. Each DLS iteration, the attraction weight `w(t)` is interpolated along the
   curve between `weight_from` (at `anchor_from`) and `weight_to` (at
   `anchor_to`). The metric is normalised to [0,1] by the anchor range.

3. For each glass variable pair (nd_i, vd_i), the soft-min potential
   `F = min_j φ_j(r_j)` is computed where `r_j` is the normalised distance
   to catalog glass j. The `distance` kernel uses `φ = r²`; the `gaussian`
   kernel uses `φ = 1 − exp(−r²/2σ²)`.

4. The contribution to the merit is `w(t) · scale_i · F` where `scale_i` is
   the per-glass sensitivity scale (default 1.0 when sensitivity is disabled).

5. **Sensitivity weighting** (when `sensitivity_weighted: true`): the vd
   elasticity `|∂M_optical/∂vd_i| · vd_i / (M_optical + ε)` is computed via
   forward finite differences of the optical merit (excluding attraction and
   hull). EMA-smoothed across iterations, normalised to the mean (or max),
   and raised to the power `sensitivity_power`. Glasses with higher merit
   sensitivity to their Abbe number get stronger attraction.

**Escape integration:** glass attraction is active during escape sub-solves.
The `merit_ratio` metric (default for escape) uses the optical-only merit
to avoid self-reference. The weight ramp persists per worker across escape
cycles via `run_iteration` or `merit_ratio`.

**Diagnostics:** `opt_results.glass_attraction` (optimize only) carries
`weight` (final attraction weight) and per-pair `name`, `nd`, `vd`,
`nearest_key`, `nearest_nd`, `nearest_vd`, `distance`, `scale`.
Displayed by `list optimization` when present.

## Snap to catalog (`optimize snap`)

```
rayweave optimize snap [--glass-dir DIR] < optimized.yaml
```

A sub-subcommand that performs a **discrete** glass selection without running
DLS. It reads a document (typically the output of `optimize` or of
`escape extract`), replaces every **declared nd/vd glass variable** with the
nearest real catalog glass in normalised (nd, vd) space, and reports the
resulting change in the **optical merit** (the glass-attraction and glass-hull
penalties are excluded, so the number is the raw cost of discretising the
glass). It is a pure transform: the DLS solver is never invoked, other
variables are left at their input values, and the substitution is
deterministic.

Snap targets are exactly the surfaces carrying a declared `nd`/`vd` variable
(the same pairs the glass attraction uses) — the command does not touch
un-declared glass surfaces or non-glass variables. Each snapped surface is
written back as an inline model glass holding the catalog glass's nd/vd (the
chosen catalog glass is named in the report).

Output (in addition to the updated surfaces):

```yaml
opt_results:
  status: snapped
  snap:
    before_merit: 2.088717e-03
    after_merit: 1.386312e-01
    cost: 1.365425e-01        # after - before
    cost_pct: 6537.15          # 100*(after-before)/before
    pairs:
      - surface_id: 3
        name: LF5              # chosen catalog glass
        from_nd: 1.56049
        from_vd: 34.630
        to_nd: 1.58144
        to_vd: 40.850
        distance: 0.0788       # normalised distance before snapping
```

A large `cost_pct` is a warning that the continuous optimum was far from any
real glass and that snapping would materially degrade the design; a `cost_pct`
near zero means the glasses were already effectively on the catalog. The
command exits non-zero when the input declares no nd/vd glass variables or the
catalog cannot be resolved.

`glass rank --merit-cost` reports the same before/after merit, cost and
pairs through one shared helper, without applying the substitution; see
[the glass manual](glass.md). Keep the two in step by editing the
helper, not by copying the formula.

## Method

The damped least-squares algorithm, Jacobian construction, constraint handling
and merit assembly are described in
[methods/dls-optimization.md](methods/dls-optimization.md) and
[methods/merit-functions.md](methods/merit-functions.md).
