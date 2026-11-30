# `rayweave seed` — Sobol-sampled initial solutions, clustered by element power

Draws variable vectors for a lens (single config or a zoom) with a **Sobol
low-discrepancy sequence**, repairs each one into a usable first-order layout
(cam airspaces, stop diameter, optionally thicknesses), **gates** it on the
first-order targets and total track, scores the survivors on a real-ray grid
spot RMS, and groups them into **solution families** with HDBSCAN over the wide
config's element paraxial powers. It never runs a merit optimisation: the
output is a set of diverse starts for `optimize` / `escape`, and the best
candidate is also written into `configs[].surfaces`.

Clear apertures are **not** a gate. The seed never samples, varies or rejects on
a diameter: an aperture is sized to the beam afterwards, so the geometry is
judged where the light actually crosses it (see *Apertures are not a gate*).

```
rayweave seed [--samples N] [--top-n N] [--mode sobol|uniform|lhs]
              [--space bounds|jitter] [--jitter F] [--scramble N]
              [--coarse-rays N] [--rays grid|fan] [--min-throughput R]
              [--efl-tolerance R] [--epd-tolerance R] [--stop-margin F]
              [--back-focus MM] [--back-focus-tolerance R]
              [--paraxial-repair true|false] [--repair-gap N] [--repair-iterations N]
              [--max-track MM] [--min-gap MM] [--min-edge MM] [--max-points N]
              [--cluster true|false] [--min-cluster-size N] [--min-samples N]
              [--cluster-epsilon F] [--allow-single-cluster true|false]
              [--whitening true|false] [--cluster-config ID]
              [--workers N] [--save FILE] [--verbose]
              [--glass-dir DIR] [--cpuprofile FILE] [--memprofile FILE]
              < zoom.yaml
```

## Why Sobol, and what it is not

The Sobol sequence is **not a random-number generator**: it is a deterministic
low-discrepancy sequence whose prefixes cover the variable box evenly (the first
2^m points of a projection form a (t,m,s)-net). Every extra sample refines the
coverage instead of adding an independent draw, and the first N points of an
N-sample run are the first N points of a 2N-sample run.

`--scramble` is therefore a **digital-shift seed**, not a random seed. It XORs a
fixed per-dimension bit pattern into every point, which decorrelates the
coordinates and moves the origin corner; `0` leaves the sequence unscrambled
(the first point is the box's minimum corner). The stream is a pure function of
(mode, scramble, bounds), so a run is reproducible bit-for-bit.

`--mode uniform` and `--mode lhs` are kept for comparison. They use the same
box mapping, so the three modes answer the same question with different
coverage. (A Latin hypercube is drawn per evaluation batch.)

The direction-number table covers 66 dimensions. A document with more active
variables than that must use `--mode uniform` (the error says so).

## Input

```yaml
optimization:
  cam_solve: true              # optional: the cam airspaces are part of the repair
  seed:
    samples: 10000
    top_n: 10
    mode: sobol
    space: bounds              # bounds | jitter
    jitter: 0.3                # jitter half-width as a fraction of the range
    scramble: 1                # digital shift (0 = unscrambled)
    coarse_rays: 16
    rays: grid                  # grid | fan (chief + upper/lower marginal)
    min_throughput: 0.9        # gate on the staged first pass; report-only otherwise
    efl_tolerance: 0.01
    efl_tolerance_by_config: {tele: 0.07}   # per-config override (relative)
    epd_tolerance: 0.05
    stop_margin: 1.0
    back_focus: {target: 0, tolerance: 0.05, kind: target}   # 0 = no BFD gate
    back_focus_by_config:      # per-config BFD window (a zoom with a free plane)
      tele: {min: 5, max: 100}
    paraxial_repair: {enabled: false, gap_surface: 0, iterations: 3}
    max_track: 350             # 0 disables the track gate
    min_gap: 0.05
    max_gap: 0                 # 0 = no ceiling; the back focus is exempt
    min_edge: 0.1
    thickness_repair: false    # grow element thickness variables to the edge floor
    ray_gate_configs: []       # [] = every config gets the real-ray gate
    device: auto               # auto | gpu | cpu | software (debug)
    allow_software: false      # let auto use the SPIR-V interpreter
    cascade:                   # staged search; omit for a single global draw
      stages: 2
      keep: 200
      shrink: 0.5
      polish_top: 0            # local gate descent on the closest near-misses
      polish_iters: 8
      polish_step: 0.03
    max_points: 20000
    workers: 10
    cluster:
      enabled: true
      min_cluster_size: 0      # 0 = auto: max(5, 2% of feasible)
      min_samples: 0           # 0 = min_cluster_size
      epsilon: 0               # 0 = no merge
      allow_single_cluster: true
      whitening: true
      config: ""               # "" = the wide end (smallest |EFL|)
      fingerprint: ""          # "" = powers; wide_powers+gaps adds the air gaps
cam:
  surfaces: [4, 12, 14]        # the airspaces the cam repairs
  targets:
    - {config: wide, efl: 34.32}
    - {config: mid,  efl: 59.42}
    - {config: tele, efl: 102.88}
  image_plane: 15
```

The search samples the declared optimisation variables (`shared_variables`,
`local_variables`, or a single-config document's `variables`). At least one
variable must have `min < max`; pinned variables keep their initial value. A
single-config document without a `configs[]` wrapper is supported and becomes
one synthetic config.

`space: jitter` narrows every variable to `x0 ± jitter·(max−min)` (clamped to
its declared bounds), for exploring around a known layout.

## What a sample goes through

1. **Draw** — the unit-box point is mapped to the variable box, in a fixed
   order, so the samples are independent of the worker count.
2. **Cam repair** — `optimization.cam_solve` re-solves the `cam.surfaces`
   airspaces of every position, so the sample reaches its EFL targets with the
   focus on the plane.
3. **Stop repair** — for every config with a stop-diameter variable and an
   `entrance_pupil_diameter` target, the diameter is scaled by
   `target / EPD` (EPD is linear in the stop diameter at a fixed layout),
   multiplied by `stop_margin`, then clamped to the variable bounds.
4. **Gates** — in order, cheapest first, so a sample that fails the first order
   never pays for a pupil trace:

   | Gate | Rejection key |
   |---|---|
   | no negative thickness, geometry present | `geometry:<config>` |
   | every separation ≥ `min_gap` | `gap:<config>/<surface>` |
   | every internal separation ≤ `max_gap` (0 = off) | `gapmax:<config>/<surface>` |
   | a glass edge meets `min_edge` at the beam footprint | `edge:<config>/<surface>` |
   | paraxial \|EFL\| within `efl_tolerance` (or its per-config override) | `efl:<config>` |
   | paraxial EPD within `epd_tolerance` of the target | `epd:<config>` |
   | total track ≤ `max_track` | `track:<config>` |
   | a field keeps no grid ray (the sample cannot image it) | `rays:<config>/<field>` (device: `gpu:rays:…`) / `fan:<config>/<field>:<why>` |
   | a field whose pupil grid is empty | `field_unreachable:<config>` |
   | no NaN/Inf | `numerical:<config>` |

   On the CPU path auto apertures are sized after the paraxial gates and before
   the edge gate, because the rim sagitta depends on the clear diameter. On the
   device the edge is measured at the traced beam instead, so no diameter is
   involved at all — see *Apertures are not a gate*.

   The fan's `<why>` is `unresolved` (the field solve returned nothing),
   `height` (the field's image height cannot be formed), `pupil` (no entrance
   pupil or an empty chief path), `clip@<surface>` (a marginal ray stopped at a
   clear aperture) or `noref` (the ray never reached the reference surface).
5. **Score** — `Σ configWeight · fieldWeight · (spotRMS / 0.01 mm)²` over every
   config and field. On the device it is the real-ray grid; on the CPU path it is
   the chief grid `zoom` uses. A score of 100 is a weighted 0.1 mm spot; lower is
   better. The device's fields are aimed at their declared image height first
   (one linear step on the chief-ray angle), so the score is measured on the
   bundle the document declares rather than on a paraxial approximation of it.
6. **Fingerprint** — the wide config's element paraxial powers, normalised so
   Σ|p| = 1, plus their sign pattern.
7. **Cluster** — HDBSCAN over the feasible fingerprints (see below).
8. **Select** — cluster coverage first, score second (see below).

## Score modes: pupil grid or fan

`rays: grid` (default) traces `coarse_rays` points of the entrance-pupil grid
per field and uses the grid spot RMS, the same measurement `zoom` reports.

`rays: fan` traces **three rays per field**: the chief ray and the upper/lower
marginal ray. The marginal radius is `fields[].pupil_fraction` of the prescribed
pupil (default 1.0; 0.5 is a half-diameter field), inset by 5 % so a ray exactly
on the stop edge is not lost to numerical pupil distortion or to the
auto-aperture envelope. The score is the
spot RMS about the three image points, so a fan run costs `3 × fields` rays
instead of `coarse_rays × fields`. A marginal that does not reach the reference
surface rejects the sample (`fan:<config>/<field>`): a two-point "spot" is not
a fan. A field the system cannot form is returned by the chief search as the
closest reachable field; the fan rejects that sample too instead of silently
scoring a different field.

`fields[].pupil_fraction` is ignored by the grid mode; the grid uses the
field's `vignetting` ellipse instead. A document that wants the same half-pupil
in both modes sets `pupil_fraction: 0.5` and
`vignetting: {compression_x: 0.5, compression_y: 0.5}`.

## Back focal distance and the prime paraxial repair

`back_focus: {target: 20, tolerance: 0.05, kind: target}` gates the **paraxial
back focal distance** (`paraxial.SecondPrincipalFocus`, last surface vertex to
the paraxial focus): `kind: target` checks `target ± tolerance·target` mm, and
`kind: min` accepts any distance `>= target` (the mirrorless flange clearance).
The image plane distance itself is the document's last airspace.

`back_focus_by_config: {tele: {min: 5, max: 100}}` gates one config's BFD to a
window (mm) independently of the others. A zoom whose image plane is free
(`cam.hold_image_plane: false`) solves only the EFL, so a position can put its
focus inside the last element and still pass the first-order gates; the window
is what keeps every position a real camera layout. The pass-first config keeps
its own focus repair (the image-plane airspace is set to the back focus) and is
normally not listed. The rejection is `focus:<config>`.

A prime lens has no cam, so a random draw almost never satisfies EFL, BFD and
EPD at once. `paraxial_repair` (single active config) is the counterpart of the
cam repair: after the draw it scales **all active curvature variables** to put
EFL on its target and moves **one airspace** (`gap_surface`) to put BFD on its
target, with alternating 1D secants. A global curvature scale leaves the
normalised element-power descriptor unchanged, so the repair puts the sample on
the first-order targets without deciding its family. It needs an EFL target (a
cam target or an `efl` constraint) and `back_focus.target`.

The EPD repair (stop diameter) runs after the paraxial repair, as usual.

`thickness_repair: true` grows the active element thickness variables until
every edge meets `min_edge`: the edge scales 1:1 with the centre thickness at a
fixed clear aperture, so one pass is exact up to the variable bound. It is the
geometry counterpart of the cam/EPD repairs and lets a broad sampling box reach
the gates without rejecting every thin edge. It needs a thickness variable on
each edge surface (a shared variable's bindings count).

## Per-config tolerances and the real-ray gate

`efl_tolerance_by_config: {tele: 0.07}` overrides `efl_tolerance` for the named
configs. A zoom can hold the end that sets its field angle strict and let the
other end miss; the fan's image-height allowance follows the same value, so a
loose EFL tolerance is not silently re-tightened by the field check.

`ray_gate_configs: [wide]` restricts the real-ray gate (field imaging and the
grid trace) to the listed configs. The others are gated on their first order
only — geometry, cam EFL, EPD — so a zoom position the cam can solve but whose
field is still rough does not veto a sample that is a valid starting point. An
empty list gates every config. The relaxation is a seed-time device: the later
`escape`/`pso` run must prove the field.

`max_gap` rejects a sample whose internal airspace exceeds the ceiling (mm,
0 = none). The back focal distance is exempt. It is the gate counterpart of
`cam.max_airspace`: a cam solve with no ceiling can buy the EFL with one huge
group gap and a collapsed back focus, and such a layout cannot form the field.

## Two-pass evaluation (wide first)

A zoom's feasible pocket is a pocket in the **wide end's shape**: the other
positions are derived from it, not drawn as extra dimensions. `pass` makes that
hierarchical:

```yaml
optimization:
  seed:
    pass:
      first: wide                  # evaluated and gated alone
      close_curvature: 16          # solved from the paraxial EFL (0 = last)
      stop: {materialize: true, anchor: rear, surface: 8}
    min_throughput: 0.97           # the first pass's floor
cam:
  targets: [{config: tele, efl: 70}]   # the first pass is not a cam target
```

- **Pass 1** draws the variables, repairs the geometry, puts the layout on its
  first order, and gates geometry, first order, the glass edge at the beam, and
  the grid. `min_throughput` becomes a **gate here** (and only here): the beam
  is fixed by the document, so a lost ray is a path failure, not a small
  aperture the later sizing could open. The fraction is reported, not enforced,
  on every other config and in a run without `pass`.
- **The first order is two solves, not one.** The EFL is closed by scaling every
  curvature together (`close_curvature: 0`, the default): a global scale keeps
  the sampled shape and the sign of the back focus, while a one-surface solve on
  the last element can put the focus in front of it (a negative back focus) even
  with the right |EFL|. Naming a surface (`close_curvature: 16`) selects that
  one-surface solve. When the scale cannot reach the target, a damped least
  squares solves the signed EFL and the back focus together: an EFL-only attempt
  (it keeps the sampled shape), then a two-residual attempt aimed at the
  document's back focus, with one moderate probe in between when that target is
  far out. The Jacobian is taken over every active curvature, so the step is the
  least-norm one; its tolerance is 0.1 % of the EFL (the EFL gate is 1 %). The
  Jacobian is analytic in the curvatures: one forward trace and two adjoint
  sweeps give both derivatives for every surface, where a finite-difference
  Jacobian needs one full trace per variable per iteration (a non-spherical or
  folded layout falls back to finite differences). The image-plane airspace is
  then set to the paraxial back focus, so the plane sits on the focus; a layout
  whose back focus is not behind the last element is rejected
  (`focus:<config>`), because no detector can receive it.
- **The repair evaluates trials without rebuilding the prescription.** The
  repair runs tens of paraxial trials per sample, so `repairFirstPass` builds
  one base layout (the variables applied) and one resolved index vector, then
  rewrites only the trial curvatures and the focus airspace before each
  first-order trace (`paraxial.FirstOrderWithIndices`, the same forward trace
  `paraxial.Compute` uses, minus the element roles, cardinal points and entrance
  pupil the repair never reads). Rebuilding the prescription for every trial was
  most of the search's cost. The trace reuses its physical-Z and vertex buffers
  across trials, and a `seed` run raises the collector's heap goal (`GOGC=400`
  unless the environment sets one): the search allocates a vector per sample
  but holds a small live set, and the default goal made the collector run about
  a thousand times a second.
- **The EFL branch is checked.** A refracting system must converge; only an odd
  reflection count flips the expected sign. A layout with the right |EFL| but the
  wrong branch is rejected, not accepted as a camera lens.
- `thickness_repair` grows element thicknesses to the edge floor at the
  document's clear diameters; with `auto_aperture` sizes not yet computed it can
  inflate a whole element to its bound and change the first order. A campaign
  that samples thicknesses and lets the apertures be sized later should leave it
  off and gate the edge instead.
A worked varifocal campaign — one prescription, two positions, airspace-only
focal change — is described in
[methods/varifocal-seed.md](methods/varifocal-seed.md).

- **Pass 2** runs only for the samples that passed pass 1. It converts the
  virtual entrance pupil into a real plane stop (`stop.Materialize`, anchored in
  the named air gap), solves the cam **on that layout** for the remaining
  configs (their airspaces are not variables), and gates and scores them. The
  device cam kernel solves at most six airspaces; a position that moves more is
  cammed on the CPU in the prep batch, and the device gates then judge that
  solved layout. A
  sample whose stop cannot be materialized is rejected (`stop:<config>`).
- The first pass's config must **not** be a cam target: its airspaces are drawn,
  not solved. `close_curvature` defaults to the last surface that carries an
  active curvature variable, and that variable is removed from the draw (it is
  solved for every sample). Without one, the run errors: a random EFL would
  reject almost every draw.
- `rays: grid` is required (a three-ray fan cannot measure a pupil fraction).
- The saved seed carries the materialized stop (`chief.stop_surface`, the virtual
  pupil removed) and the cammed derived positions, so the file a later stage
  opens is the lens that was scored.
- Ray misses are ranked by survival: a sample that keeps most of a field's pupil
  is a nearer miss than one that keeps none, so the cascade descends on that
  distance instead of treating every ray failure as equal.
- **No intermediate image.** The paraxial marginal ray must keep its sign and at
  least 2 % of its peak height at every surface before the image plane: a
  crossing inside the system means the prescription is a relay, not a camera
  lens. The gate rejects `intermediate:<config>/<surface>`.
- **The saved seed is sized to its beam.** After the stop and the cam are
  applied, every field's chief grid (at least 256 rays, denser than the screen's
  coarse grid) is solved on the saved surfaces with the sample's own pupil model
  and traced without an aperture check; every surface (air included) gets a clear
  diameter of twice the largest height plus 20 % and 1 mm. Measuring with the
  dynamic pupil instead of the sample's shifts the beam inside the lens, and the
  diameters written from it then clip the virtual-pupil bundle — a later `chief`
  run fails on a field the seed accepted. Without any sizing a drawing falls
  back to the system's largest semi-diameter (an element shows as a blob).
- **`stop.place: gap` puts the iris inside the barrel.** The default `pupil`
  solves the plane whose paraxial image is the virtual pupil (which, for a
  pupil in front of the lens, is a plane in front of it). `gap` places the iris
  at `fraction` of the `surface` air gap and takes the entrance pupil that plane
  delivers — inside the lens, as a camera lens has it. The pass is then
  evaluated with the physical stop (`pupil` model ignored, EPD sized by the
  stop), on the CPU path: the device grid starts its rays at the pupil plane and
  cannot start inside the lens.
- **An air gap must stay open across the beam.** The axial `min_gap` only
  describes the axis; the gap at the beam is `thickness + sag(next) − sag(this)`
  at the larger of the two beam heights, and a gap that closes off-axis is two
  elements running through each other (`air:<config>/<surface>`).

The device screen follows the same split: it screens the first pass alone, and
only its survivors are prepared (stop and cam on the CPU) and screened for the
remaining configs. Its grid samples the same 3-ring x 8-spoke pupil as the CPU's
`coarse_rays` grid, so the screen and the kept-seed confirmation agree at the
pupil edge.

The evaluated count can exceed `samples`: the cascade's polish re-evaluates a
handful of points, and each is a real draw.

## Device selection

The samples can be evaluated on a WebGPU device. `device` (or `--device`) picks
where:

| Mode | Behaviour |
|---|---|
| `auto` (default) | a hardware adapter (Metal, Vulkan, DX12, GL) if one exists, else the CPU path |
| `gpu` | a hardware adapter is required; no adapter is an error |
| `cpu` | never open a WebGPU device |
| `software` | force the SPIR-V software backend — a debug aid, not the reference implementation |

`allow_software` (or `--allow-software`) only affects `auto`: with it, a machine
that offers only the software backend runs the interpreter instead of the CPU.
Without it the software backend is **skipped**: it is slower than the CPU path
and its results are not the reference. The rules are asymmetric on purpose — a
mode that names a device fails when that device is unavailable, `auto` falls
back to the CPU because it did not ask for one.

The requested mode is written back into `optimization.seed.device`, and the
effective device and adapter are reported in `seed_result.params.device` /
`adapter` (`cpu`, `metal`, `vulkan`, `dx12`, `gl` or `software`), so a document
records what actually ran. A run never switches device mid-flight: the CPU and
the GPU disagree at gate boundaries (f32 against f64), and a mixed run would not
be reproducible from the same `scramble`. A device lost during a run is an
error; re-run with `--device cpu`.

Four kernels are implemented in `internal/seedgpu` and validated against the CPU
reference:

- **Paraxial marginal trace + entrance pupil** (EFL, back focus, track, EPD):
  2e-6 relative on random 14-surface systems, 65k systems in about 6.1 ms
  including upload and readback.
- **Cam Newton** (the zoom linkage): solves the signed EFL (negative after an
  odd number of mirrors, which the caller passes) and the defocus over the six
  cam airspaces with a finite-difference Jacobian, a least-norm step, an active
  set on the airspace bounds and a line search. It converges the 35-70 wide
  position in one iteration, and 4,096 positions take about 6.7 ms. The f32
  kernel stops at a 1e-2 mm residual (its defocus is a difference of two ~26 mm
  numbers, so f32 cannot resolve the CPU's 1e-4) and uses a 1e-2 mm
  finite-difference step for the same reason; the CPU remains the reference.
- **Geometry** (negative thickness, `min_gap`/`max_gap`, edge at the pupil):
  same verdicts as `seed_gates.go`, worst edge difference 1e-5 mm; 65k systems
  in about 5.6 ms.
- **Real-ray grid** (spot RMS, survival and beam footprint): a polar grid of 33
  rays (2 rings x 16 spokes + centre) through on-axis spheres at the field's
  fixed pupil — no dynamic-pupil iteration, which a virtual entrance pupil does
  not need. The grid samples the field's `vignetting` ellipse (compression,
  decentre, rotation), aims the chief ray at the declared image height with one
  linear step on the angle, and reports the largest beam height every surface
  sees. It **never clips on a diameter**: the seed does not gate on apertures.
  4,096 systems x 33 rays x 14 surfaces take about 2.2 ms (about 2.3 ms with the
  field aim). Surfaces with decentres, conics, aspheres or a mirror stay on the
  CPU, and the grid size is fixed, so the score is a screening score. It is
  cross-checked against `internal/ray`: the same rays land in the same place
  (spot RMS and per-surface heights to 1e-6), which a float64 twin of the
  shader cannot prove, because a twin repeats the kernel's own conventions.

**The screen is wired into the seed.** With a device selected, every batch is
first run on the GPU: the variables are applied on the CPU, the cam is solved on
the device, the first-order and geometry gates are checked there, and the
real-ray grid measures the score, the survival and each surface's beam height. A
sample is rejected only when it is clearly outside a gate (the GPU must be
beyond the limit by `screenMargin` = 10%). The back-focus gate stays with the
CPU, because the cam's minimum-motion layout puts the focus somewhere the CPU's
Newton would not.

The screen also **supplies the score**: a sample the grid traced leaves with its
spot, survival and beam footprint, so the CPU does not trace the chief grid for
every sample. The CPU still judges the same geometry on the **device's own
airspaces** and confirms the glass edge; and the seeds that are actually reported
are re-measured on the CPU's chief grid once the pool is ranked, so the document
carries the CPU's number for the lens it saves. That confirmation is the only CPU
ray work a device run pays for (`top_n` seeds).

Measured on the 35-70 mm six-element zoom (the kernel tests' own fixture,
`internal/seedgpu/testdata/seed-zoom-35-70-6e.yaml`) with the campaign's
sign-free curvature box, the off-axis field at 12 mm and no cascade, using
`--samples N --scramble 1 --space bounds --thickness-repair`, 10 workers, an
Apple M4. Both paths read the same document and apply the same gates;
`--device` is the only difference:

| Samples | CPU path | Device path | Speedup |
|---|---|---|---|
| 20k | 152.6 s (382 feasible, 54 families) | **0.64 s (56 feasible, 23 families)** | 238x |
| 100k | 679.2 s (1,903 feasible, 57 families) | **2.11 s (311 feasible, 43 families)** | 322x |

At the document's declared 21.633 mm the device path finds **0 feasible in
20 k**: a ray at that image height cannot even intersect a surface whose |R| is
below 21.6 mm, and the box samples |R| down to ~17 mm. That is the document, not
the screen: `zoom` on the same file reports the limit directly (the tele
position cannot form its declared image height; the closest reachable field
delivers 9.56 mm at 10.5°), and the wide position is a 31.7° half-field on
element radii of 32-128 mm.

The counts are a cost comparison, not a like-for-like yield:

- The screen's first-order gate is deliberately loose (10% margin), so 2,205 of
  20k samples reach its ray stage where the CPU's strict gate admits 382; the
  device then rejects 2,149 of those because their declared field cannot be
  traced at all. The CPU never reaches that verdict: its own cam solves those
  samples to longer layouts, which carry the field, and its chief grid scores
  the **closest field it can reach** rather than the declared one. That is also
  why the CPU's best scores are lower (1.3 against 10.8 at 100k): it measures an
  easier field.
- The device aims each field at the declared height, falls back to the reachable
  one, and scales the spot by the fraction of the beam that reached the image
  plane, so a field that loses three quarters of its rays ranks low without
  being rejected.
- Every device-feasible seed is re-measured on the CPU before it is reported, so
  the device's candidates carry CPU numbers for the lens the device scored.

The device cam also converges on layouts the CPU solver misses (checked against
the CPU solver: on 100 perturbed prescriptions it finds every solution the CPU
does and nine more). The flattening — variables, repairs, surface copy — is the
CPU part of the screen and runs on the worker pool, and it is where a device run
spends most of its wall time: the four kernels together account for tens of
milliseconds of the 0.64 s a 20k run takes.

A run's result therefore depends on the device: the same scramble is
deterministic on the same device, and `optimization.seed.device`/`adapter`
record which one produced it.

## Validation

The kernels are tested against references, not only against each other:

| Kernel | Test | Reference | Result |
|---|---|---|---|
| paraxial | `TestParaxialKernelMatchesCPU` | `internal/paraxial` | 6.9e-7 relative EFL, 1.3e-6 BFD |
| cam | `TestCamKernelConvergesLikeCPU` | `internal/cam` | 48 of 100 perturbed layouts converge on both, 57 on the device; none the CPU finds is missed |
| geometry | `TestGeometryKernelMatchesConstraint` | `seed_gates.go` | worst edge difference 1e-5 mm |
| real-ray grid | `TestTraceKernelMatchesTheRayEngine` | `internal/ray` | spot RMS and per-surface heights to 1e-6 |

Kernel cost, from
`go test ./internal/seedgpu -run '^$' -bench 'Benchmark.*Batch' -benchtime 10x -count 3`
(median of three runs on an Apple M4; each benchmark warms the shader and the
GPU clock first, so the first call's compilation is not charged to the sample):

| Kernel | Workload | Time |
|---|---|---|
| paraxial | 65,536 systems x 14 surfaces | 6.1 ms (5.8-6.4) |
| cam | 4,096 positions | 6.7 ms (4.2-8.8) |
| geometry | 65,536 systems | 5.6 ms (5.2-6.2) |
| real-ray grid | 4,096 systems x 33 rays x 14 surfaces | 2.2 ms (1.7-3.1) |

The GPU is shared with the desktop compositor, so the spread in parentheses is
what repeated runs of the same command produced on this machine; treat the table
as the cost scale, not as three significant digits.

### Superseded numbers

Two kernel bugs were found and fixed while the screen was being wired: the
inline Snell step took `cos θ = d·n` without the sign flip the formula needs
(roughly doubling every refraction), and the cam's EFL residual used `|EFL|`,
which let the solver land on the diverging branch (right magnitude, wrong lens).
They change **what a run counts**, and in the cam's case how many iterations it
takes, so earlier counts and some timings do not carry over:

| Number | Status |
|---|---|
| the kernel times in this section | current; measured after both fixes |
| paraxial 2e-6, geometry 1e-5 mm, cam convergence 48/57 | valid; those code paths did not change |
| GPU-screen feasible counts and scores from before this fix | superseded: the grid over-refracted, and the cam could return a diverging layout |
| the grid's earlier 1.8-2.5 ms | superseded: the benchmark copied its systems before setting the field direction, so it dispatched a zero direction and timed the NaN/failure path; re-measured with a real direction it is about 2.2 ms |
| "float64 twin agrees to 2e-7" as a validation | superseded: the twin repeated the kernel's bug; `internal/ray` is the authority |
| the earlier 49.2 s / 547-feasible 100k screen | the time is a valid cost measurement of that build, but the count and the "14x" ratio are not comparable to the table above (different gates and document) |

## Staged search (cascade)

A wide box is usually empty under the full gates: a zoom's feasible region is a
pocket, and a uniform draw hits it at a rate around 1e-4. `cascade` turns the
draw into a sequence:

```yaml
cascade: {stages: 3, keep: 200, shrink: 0.5, polish_top: 50, polish_iters: 8}
```

- **Stage 1** draws the whole box (the `samples` budget is split across the
  stages).
- Every near-miss carries a **violation score** — 0 on the boundary, 1 when the
  miss equals the tolerance — and the closest `keep` are retained.
- **Later stages** redraw a box around each retained sample, half-width
  `jitter · shrink^(stage−1)` of a variable's range, so the search follows the
  samples toward the pocket instead of sampling the box again.
- **`polish_top`** runs a coordinate descent on the violation of the closest
  points (a cheap stand-in for a DLS polish): every active variable is tried in
  both directions at `polish_step` of its range and a move is kept only when it
  lowers the violation. A point that reaches 0 is re-evaluated in full and joins
  the feasible pool.

The cascade is deterministic for a fixed `scramble`: the retained set, the draw
order and the polish order are all index order, so worker count never changes
the result.

## Virtual entrance pupil

When `chief.pupil_model` declares a virtual entrance pupil, the seed samples
`pupil_model.axial_position` through a variable

```yaml
- {name: ep, config: wide, target: {type: pupil_model, param: axial_position},
   min: -60, max: 40, active: true}
```

and traces every config with its own diameter (`diameter_by_config`). The
entrance pupil then fixes the beam by construction: the EPD gate and the stop
repair are skipped, and the physical stop may be left as a plain aperture. The
sampled position is written back into `chief.pupil_model.axial_position` for the
best seed (and for every `--save` file), so the saved document describes the
lens that was scored. Define the fields by `image_height` rather than
`angle_deg` in this mode: with a pinned pupil the traced image height of a fixed
angle moves with the pupil position (tens of millimetres), while an image-height
field solves the angle and keeps the image circle.

## Apertures are not a gate

A `seed` run does not sample, vary or reject on a clear diameter. The sample's
job is to find out whether a *shape* can carry the declared fields; how wide the
elements have to be is an answer, not a precondition. In the document's own
words, the beam may take whatever room it needs.

What that changes:

- **The grid never clips.** The device trace applies no diameter at all, and the
  CPU confirmation drops every diameter except the physical stop's (the air
  surfaces included, whose diameters a previous seed's sizing writes without
  `auto_aperture`), so a ray is lost only when the prescription itself cannot
  carry it (a miss, total internal reflection). The row `rays:<config>/<field>`
  in the gate table is that path check, not an aperture check: a grid that keeps
  no ray means the element cannot take the beam at all, not that a rim is small.
  A field that keeps at least one ray is scored on the rays that got through,
  weighted by the fraction that did not (the device), or on the CPU's chief grid
  (the CPU).
- **The glass edge is judged at the beam footprint.** The trace reports the
  largest height the grid reaches at every surface; the edge of an element is
  `centre_thickness + sag(back, h) − sag(front, h)` at the wider of its two
  surfaces' beams. That is the thickness the element has to have for the light
  it carries — the smallest rim it can be made with. The CPU path, which sizes
  `auto_aperture` first, keeps its rim edge; a device run's confirmation does
  not re-impose it, because the 0.2 mm aperture clearance is a mechanical choice,
  not something the beam needs.
- **`min_throughput` is reported, and enforced on a staged first pass.** Each
  candidate records its worst field survival (`throughput_min`); a run with
  `optimization.seed.pass` rejects a first-pass sample whose field keeps less
  than the fraction, because the beam is fixed by the document there. Without a
  pass the setting stays a report, because an aperture is sized to the beam.
- **The EFL branch is part of the gate.** A refracting system must converge, so
  an EFL with the wrong sign is rejected even when its magnitude is on target
  (only an odd reflection count flips the expected sign). The closing-curvature
  solve targets the signed EFL for the same reason.
- **`confirm_keep` keeps a seed the CPU confirmation misses.** The device aims
  the chief at the declared image height while the CPU solves it, so the two
  grids disagree at the pupil edge; with the option on, a device-scored
  candidate survives that difference and the missed gate is recorded in
  `candidates[].cpu_reject`. Without it the candidate is dropped.
- **The written document is sized.** The kept seeds (and the best candidate
  written into `configs[]`) carry `auto_aperture` diameters sized to the beam by
  the CPU — measured with the sample's own pupil model, so the saved frame and a
  later `chief` pass see the same bundle the seed scored. A surface sized this
  way is marked `auto_aperture` (the diameter is beam-derived, not a mechanical
  aperture), so `chief --clear-aperture` may re-size it and the seed's own grid
  ignores it. A zoom's positions share one piece of glass, so each surface takes
  the **largest beam any position needs**: one element has one clear aperture,
  not one per position.

## Solution families

Two seeds are in the same family when their **wide-config element powers** are
close. The wide config is the one with the smallest |EFL| target (the tightest
first-order constraint); `cluster.config` overrides it, and a document without
EFL targets falls back to the widest field, then to the first config.

`cluster.fingerprint: wide_powers+gaps` appends the wide config's **internal air
gaps** to the power vector (the default is the powers alone). A varifocal shares
its curvatures between positions, so every position has the same element powers
and the powers cannot separate one zoom from another; the airspace layout the
cam solves can. Use it for a zoom whose positions differ only in their
airspaces, and keep `whitening: true` so the millimetre gaps and the
dimensionless powers contribute on the same scale.

**The sign pattern is the first key.** The feasible set is split by the wide
config's element-power pattern (e.g. `++--++`), and HDBSCAN runs inside each
pattern group. A design whose elements change sign is a different structure by
construction, so one dense blob of the base design's pattern cannot swallow
every other family — which is what happened before the split, when a campaign
of 16 x 100k draws reported a single family despite six distinct patterns.

Inside a pattern group the distance between two fingerprints is

```
d = sqrt( Σ_j ((p̂_a[j] − p̂_b[j]) / scale_j)² )
```

- `p̂` is the normalised element-power vector, so a layout and its uniformly
  scaled copy are the same family.
- `scale_j` is the population standard deviation of that element power across
  the feasible set (`whitening: true`, the default), so one high-power element
  cannot dominate every distance.

A pattern group with fewer than three members is reported as one family of its
own size: a rare structure is a family, not noise. Families are numbered by
their best member (the pool is best-first), so family 0 is the best family.

HDBSCAN (`internal/cluster`) is density-based, so the number of families does
not have to be declared and families separated by an empty region stay
separate. The implementation is a port of the reference algorithm:

- core distance from `min_samples` nearest neighbours,
- mutual-reachability minimum spanning tree (Prim, on the fly: O(n²) distance
  evaluations, O(n) memory),
- condensed tree with `min_cluster_size` runt pruning,
- excess-of-mass cluster selection, optional `cluster_selection_epsilon`, GLOSH
  outlier scores and DBCV-style membership strength.

`epsilon` (> 0) follows HDBSCAN's `cluster_selection_epsilon`: a cluster whose
separation from its parent level is below `epsilon` is merged upward, so with
`allow_single_cluster: true` a large `epsilon` can collapse every family into
the root. Two families that sit directly under the root and `allow_single_cluster:
false` stay separate (the reference behaviour); the default is 0 (no merge).

`min_cluster_size` defaults to `max(5, ceil(0.02·feasible))`; `min_samples`
defaults to `min_cluster_size`. `allow_single_cluster: true` returns one family
when the feasible set is a single dense group (the sparse fringe is still
noise). Noise points are not discarded: they are the reservoir for the last
selection slots, so a rare one-off design is not lost.

Clustering runs on the best `max_points` feasible candidates (default 20 000,
ranked by score), which bounds both memory and the O(n²) tree.

## Selection

`top_n` seeds are chosen in this order:

1. the best candidate of every family (families ordered by their best score),
2. the member closest to each family's centre (the best seed can sit on a
   family's edge; the centre is more representative),
3. a round-robin of the remaining members, best family first,
4. noise candidates by score, then anything left by score.

The kept list is sorted by score. With `--cluster false` the seeds are simply
the `top_n` best scorers.

## Output

The best candidate's prescription (cam solve and sized apertures included) is
written back into `configs[].surfaces`, and a `seed_result` section reports the
search:

```yaml
seed_result:
  sampled: 10000
  evaluated: 10000
  feasible: 431
  kept: 10
  best_index: 0
  first_feasible_index: 5
  candidate_count: 431
  funnel:
    geometry: 9980
    paraxial: 812
    rays: 500
    feasible: 431
  rejected:
    efl:config3: 9211
    rays:config1/4: 551
    track:config1: 39
  params:
    space: bounds
    mode: sobol
    samples: 10000
    top_n: 10
    scramble: 1
    coarse_rays: 16
    min_throughput: 0.9        # gate on the staged first pass; report-only otherwise
    efl_tolerance: 0.01
    epd_tolerance: 0.05
    stop_margin: 1.0
    max_track: 350
    min_gap: 0.05
    min_edge: 0.1
    thickness_repair: false    # grow element thickness variables to the edge floor
    max_points: 20000
    cluster: true
    min_cluster_size: 9
    min_samples: 9
    allow_single_cluster: true
    whitening: true
    cluster_config: wide
    workers: 10
  clusters:
    - id: 0
      size: 96
      best_index: 25853
      best_score: 293.164
      pattern: "+--+-+"
      centre: [0.41, -0.22, 0.09, -0.11, 0.14, 0.03]
      spread: 0.12
      stability: 184.2
      candidates: [25853, 26110, 26402]
  noise: 23
  candidates:
    - index: 0
      sample_index: 25853
      score: 293.164
      cluster: 0
      membership: 0.91
      outlier: 0.08
      power_pattern: "+--+-+"
      element_powers: [0.0102, -0.0055, 0.0022, -0.0027, 0.0035, 0.0008]
      efl:
        - {config: wide, value: 34.320000, target: 34.320000, residual: 2.0e-10}
      epd:
        - {config: wide, value: 12.282091, target: 12.282091, residual: 0}
      bfd:
        - {config: wide, value: 20.01, target: 20, residual: 0.01}
      track:
        - {config: wide, value: 313.249}
      throughput_min: 0.9375
      max_spot_rms: 0.0298
      variables:
        - {name: s1_curvature, param: curvature, surf: 1, value: 0.00412}
      file: seed0.yaml          # only with --save
```

`funnel` counts samples that passed each stage (`rays` is the real-ray grid), and
`rejected` counts them by the gate that stopped them, so a run that finds no seed
says why. `best_index`
is the position in `candidates[]` (0 = the best seed); the sampler position is
`candidates[0].sample_index`. `candidates` lists the kept seeds; each is a start
for `optimize` / `escape`, not a converged design.

`clusters[].candidates` lists the **kept** seeds of that family (sample
indices), not every member; the full membership lives in the clustering run and
would bloat the document. `clusters[].best_index` / `best_score` are the
sampler index and score of that family's best member, which selection step 1
always keeps.

If **no** candidate passes every gate, `kept` is 0, `candidates` is empty,
`first_feasible_index` is `-1`, and the output document's
`configs[].surfaces` is the input unchanged.

## Determinism

The sampler is a stream, the evaluator writes results by sample index, the
feasible pool ties break by index, and the MST/condensed tree ties break by
point index. The same document and flags therefore produce the same
`seed_result` for any worker count; `params.workers` is the only field that
changes. `--save` files are written atomically.

## Performance

Measured on a 10-core Apple M4 with the JP 2008-122556A three-position zoom
(13 shared curvatures, 3 configs × 6 fields, 16 coarse rays, 10 workers):

| Workload | Wall time |
|---|---|
| 20 000 samples, first-order gates only (every sample fails before the grid) | 0.21 s |
| 20 000 samples, every sample reaches the grid | 5.8 s |
| 20 000 samples, 7 900 feasible + clustering | 6.8 s |
| 20 000 samples, fan mode (2 fields, 6 rays) + paraxial repair | 1.5 s |

That is ≈10 µs per sample for the variable application, cam/stop repair,
paraxial trace and gates, and ≈0.28 ms per sample once the pupil grid is
traced. The grid is the dominant cost: a sample pays it only after the
first-order gates, so a wide box that rejects most samples is cheap (and the
`funnel` shows how many reach it). The fan mode is the cheap alternative: the
80 mm f/4 experiment (two fields, six rays, paraxial repair) runs 20 000 samples
in ≈1.5 s and clusters its feasible set.

The clustering is O(feasible²) and single-threaded; measured 12 ms at 1 000
points, 47 ms at 2 000, 272 ms at 5 000 and ≈1.1 s at 7 900. `max_points`
(default 20 000) caps it.

Two overheads dominated the first profile and are gone:

- The grid was re-traced once per config wavelength to fill the per-field
  `wavelengths` statistics. `seed` scores the reference-wavelength grid, so it
  no longer asks for those statistics (the `zoom` / `chief` output keeps them);
  on a three-wavelength document that alone was two thirds of the grid work.
- The chief per-wavelength grid allocated a surface slice per ray. It now
  reuses one slab per wavelength and precomputes the material index map.

`--cpuprofile` and `--memprofile` write pprof files for the sampling loop and
the clustering, so the numbers above can be reproduced on another machine:

```sh
rayweave seed --samples 20000 --cpuprofile seed.cpu --memprofile seed.mem \
    < zoom.yaml > /dev/null
go tool pprof -top seed.cpu
```

The CPU path above is the reference; `--device gpu` (the default `auto` picks it
when an adapter exists) moves the whole per-sample evaluation to the device —
cam, paraxial, geometry and the real-ray grid — so the CPU only applies the
variables, confirms the gates it can judge identically, and re-measures the kept
seeds. The grid was the dominant CPU cost, which is why the device's 33-ray grid
(one field, one pupil, a fixed score) is the piece that pays: 100 000 samples go
from minutes to 2 s. Clustering stays on the CPU.

Determinism is per device: the same `scramble` and the same device reproduce a
run bit-for-bit, and `optimization.seed.device` / `adapter` record which device
produced it. The device's score is a screening score (f32, 33 rays); the CPU
re-measures every kept seed in float64 before it is reported.

## Notes and limits

- **Sobol improves coverage, not the feasible rate.** A wide variable box still
  fails the EFL/track gates most of the time; the `funnel` and `rejected`
  counts are the measurement that says which gate binds. Narrow the box (or use
  `space: jitter`) rather than raising `samples` blindly.
- **A family needs enough members.** With fewer than ~5 feasible candidates per
  family, HDBSCAN returns noise and the selection falls back to score order;
  the `noise` count and `clusters` list are the signal.
- **The fingerprint is first-order only.** Two designs with the same element
  powers but different glass or spacing can land in one family; the score and
  the saved prescriptions distinguish them.
- **Element powers are defined per element** (`paraxial.ElementPowers`): a
  cemented doublet is one element, and a dummy image-plane surface contributes
  no power.
- The Sobol direction numbers are the Joe & Kuo (2008) table
  (`new-joe-kuo-6.21201`); the BSD-style notice is reproduced in
  `internal/seed/sobol_directions.go`.

## Examples

```sh
# 10 diverse starts from the declared bounds, then inspect the best
rayweave seed --samples 10000 --top-n 10 --verbose < zoom.yaml > seed.yaml
rayweave zoom < seed.yaml

# Compare samplers on the same document
rayweave seed --samples 10000 --mode sobol   < zoom.yaml > sobol.yaml
rayweave seed --samples 10000 --mode uniform < zoom.yaml > uniform.yaml

# Save the seeds and optimize them
rayweave seed --samples 10000 --top-n 10 --save seed < zoom.yaml > seed.yaml
for f in seed*.yaml; do rayweave optimize < "$f" > "opt-$(basename "$f")"; done

# Only the best-scoring seeds, no clustering
rayweave seed --samples 10000 --top-n 10 --cluster false < zoom.yaml > best.yaml
```
