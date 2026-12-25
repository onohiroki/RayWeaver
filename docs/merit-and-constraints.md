# Merit functions and constraints

This is the consolidated reference for everything the optimizer minimizes
(`optimize`, `escape`, `pso`): the **merit terms** and the **constraints** you
can configure, how to set each one, what it does, and how it is computed.

It is the "one place" view that ties together the command manual
([optimize.md](optimize.md)), the merit-term methods
([methods/merit-functions.md](methods/merit-functions.md)), the DLS solver and
augmented-Lagrangian constraint treatment
([methods/dls-optimization.md](methods/dls-optimization.md)), the Okudaira
Region Active Method ([methods/region-active.md](methods/region-active.md)), and
the contrast/MTF merit kinds ([contrast.md](contrast.md)). Those documents
remain the deep dives; this one is the full catalog with the setting syntax.

## Contents

1. [Overview](#1-overview)
2. [How to configure](#2-how-to-configure)
3. [Merit term catalog](#3-merit-term-catalog)
4. [Assembly, weighting and normalization](#4-assembly-weighting-and-normalization)
5. [Conditional merit schedule](#5-conditional-merit-schedule)
6. [Degenerate penalties](#6-degenerate-penalties)
7. [Constraint catalog](#7-constraint-catalog)
8. [Constraint enforcement](#8-constraint-enforcement)
9. [Quick reference](#9-quick-reference)
10. [References](#10-references)

---

## 1. Overview

The optimizer minimizes a scalar **merit function**

```
M(x) = Σ_configs  w_cfg · Σ_terms  w_term · ((value(x) − target) / scale)²
```

assembled from weighted merit **terms**, plus (when configured) glass-hull and
glass-attraction penalties. Each term contributes one least-squares residual

```
r = √(w_cfg · w_term · w_field · w_wavelength) · (value − target) / scale
```

so that `Σ r² == M` holds **exactly**. The DLS solver relies on this identity:
the constraint penalties are appended to the same residual vector, and a
degenerate term is a bounded penalty, never a fabricated `1e6` sentinel (see
[§6](#6-degenerate-penalties)).

**Constraints** are *not* merit terms. They are enforced by the solver through
an augmented-Lagrangian penalty (see [§8](#8-constraint-enforcement)) and are
used for hard physical requirements — a target EFL, a minimum edge thickness, a
maximum total track — that must hold rather than merely be preferred.

Merit terms live in `optimization.merit` (single-config) or `configs[].merit`
(multi-config); constraints live in `optimization.constraints` or
`configs[].constraints`. Both sections accept the same operand shape in either
place.

---

## 2. How to configure

### 2.1 Merit function placement

```yaml
# Single-config: the merit is the objective for the one system.
optimization:
  method: dls
  num_rays: 64
  wavelength_normalization: sum   # sum (default) | none (ZEMAX WWGT)
  merit:
    type: spot_rms          # label only; the terms do the work
    terms:
      # One term per config wavelength, weighted by the table and normalised
      # so the set averages like a single term.
      - {kind: spot_rms, field: 0, wavelength_set: design, weight: 1.0}
      # Or one aggregate metric that also sees lateral colour:
      - {kind: polychromatic_spot_rms, field: 1, wavelength_set: design, weight: 1.0}

configs:
  - id: config1
    surfaces: [...]
    # Multi-config: each config carries its own merit (weight- and sum-combined)
    merit:
      type: spot_rms
      terms:
        - {kind: spot_rms, field: 0, wavelength: 0.0005876, weight: 1.0}
        - {kind: distortion_pct, field: 2, weight: 0.5}
```

- In multi-config mode the per-config merits are summed weighted by the config
  `weight`. Multi-config is auto-detected when `shared_variables`,
  `local_variables`, `variable_links`, or `configs[].merit` exist.
- A config may instead declare `merit_modes` (named term lists blended by a
  schedule — see [§5](#5-conditional-merit-schedule)); configs without
  `merit_modes` keep their fixed `merit` at full weight.
- A term without a `kind` is treated as `spot_rms`.

### 2.2 Merit term fields

| Field | Type | Meaning |
|---|---|---|
| `kind` | string | Term kind (see [§3](#3-merit-term-catalog)); empty = `spot_rms` |
| `field` | int | The field's **ID** (matches `fields[].id`), not its list index; default 0 |
| `wavelength` | float | Wavelength in **mm** (e.g. `0.0005876` = 587.6 nm); 0 = reference |
| `wavelength_set` | string | Expand over a resolved set: `design` (config wavelengths), `spectral` (document `spectrum`) or `custom` (the term's `wavelengths`) |
| `wavelengths` | list | Explicit `{value, label, weight}` samples for `wavelength_set: custom` |
| `comparison_wavelength` | float | Second wavelength (mm) for the colour kinds |
| `target` | float | The value the term drives toward; residual is `(value − target)²`. For `field_alive` it is the **aliveness threshold**, and for the MTF kinds the **target MTF** |
| `frequency` | float | Spatial frequency in **lp/mm** for the MTF / wavefront-shift kinds |
| `fraction` | float | Encircled-energy fraction for `spot_ee_radius` (default 0.8 = EE80) |
| `soft_aperture` | float | C¹ transition width of `soft_spot_rms` (failure-side for aperture/glass, threshold-side for TIR/miss; mm except TIR in rad; default 0.05; must be positive) |
| `progress_weight` | float | `soft_spot_rms` penalty per unit progress loss (mm; default 0.05; explicit 0 disables the progress term) |
| `surface_set` | []int | Surface IDs the term operates on (`glass_role`, `pupil_position`, `vignetting`, `clear_aperture`, `edge_thickness`); the first entry is used |
| `weight` | float | Term weight; the term contributes `weight · (…/scale)²` |
| `scale` | float | Explicit normalization denominator (overrides `merit_normalization`); see [§4.3](#43-weight-normalization) |
| `auto_weight` | bool | Set to `false` to keep this term out of automatic merit weighting (its auto factor stays 1); default `true` when `optimization.merit_auto_weighting` is enabled; see [§4.4](#44-automatic-merit-weighting) |

### 2.3 Constraint operand fields

```yaml
optimization:
  constraints:
    - id: efl_lock
      kind: equality           # equality | inequality_upper | inequality_lower | band | fuzzy
      measure: efl
      target: 50.0
      weight: 1000.0
      active: true
    - id: min_edge
      kind: inequality_lower
      measure: edge_thickness
      surface: 3
      back_surface: 4          # optional; default = next surface in system order
      lower: 1.0
      weight: 100.0
      active: true
```

| Field | Type | Meaning |
|---|---|---|
| `id` | string | Identifier reported in the output |
| `kind` | string | Constraint kind (see [§7.1](#71-constraint-kinds)) |
| `measure` | string | Quantity measured (see [§7.2](#72-constraint-measures)) |
| `field` | int | Field ID the measurement uses (for field-dependent measures) |
| `wavelength` | float | Wavelength (mm) for the measurement |
| `surface` | int | Target surface ID for surface-local measures |
| `back_surface` | int | Rear surface for `edge_thickness`; 0 = next surface in order |
| `target` | float | Target value (equality / fuzzy) |
| `lower` / `upper` | float | Bounds (inequality / band) |
| `band_width` | float | Inner dead-band half-width for `fuzzy` |
| `softness` | float | Linear scale beyond the band for `fuzzy` |
| `weight` | float | Constraint weight; the residual is `√weight · error` (≤0 → 1) |
| `active` | bool | Whether the constraint participates |

### 2.4 Global merit knobs

| Setting | Default | Effect |
|---|---|---|
| `optimization.num_rays` | 64 | Entrance-pupil grid rays per grid-based merit evaluation |
| `optimization.grid_margin` | 1.0 | Grid-radius multiplier over the aperture (clamped ≥ 1) |
| `optimization.merit_normalization` | off | Per-kind residual scaling (see [§4.3](#43-weight-normalization)) |
| `optimization.merit_auto_weighting` | off | Per-term automatic weight balancing (see [§4.4](#44-automatic-merit-weighting)) |
| `optimization.degenerate` | see [§6](#6-degenerate-penalties) | Bounded penalties for unevaluable terms |
| `optimization.wavefront_reference` | `best_focus` | `best_focus` or `image_plane`: the OPD reference of the wavefront terms (see [§3.4](#34-wavefront-kinds)) |
| `optimization.diffraction_mtf` | see [§3.9](#39-contrast--mtf-kinds) | Sampling of the `diffraction_mtf_*` kinds |
| `optimization.merit_schedule` | – | Mode blending (see [§5](#5-conditional-merit-schedule)) |
| `optimization.wavelength_normalization` | `sum` | How a `wavelength_set` expansion weights its terms: `sum` normalises the set to Σw = 1; `none` keeps the raw weights (ZEMAX `WWGT`) |

#### Wavelength sets and weights

A term with `wavelength_set` expands over the resolved set (declaration order
for `design`; ascending for `spectral`). Ordinary kinds become one term per
wavelength, each carrying the normalised table weight (`sum`) or the raw weight
(`none`). The aggregate kinds (`polychromatic_*`, `secondary_spectrum`) stay one
term and receive the whole normalised set. The reference wavelength is always
used for reference quantities even when it is excluded (`weight <= 0`) from the
white combination. Non-expandable kinds (`lateral_color`, `longitudinal_color`,
`axial_color`, `focal_length`, `glass_role`) report an error if given a set.
See [methods/polychromatic.md](methods/polychromatic.md) for the definitions.

The grid-based and wavefront terms are centred on the config's **per-iteration
frozen pupil** — settled once per DLS iteration and held for the base point and
every Jacobian perturbation — so the finite-difference derivative matches the
merit actually minimized. The plane is the stop's paraxial image (the same for
every field) when the config is an `aperture_stop`, the derived entrance
pupil prepared for a stop-free system, and `chief.pupil.axial_position` in
`entrance_pupil_position` mode; that is the same pupil `chief` / `zoom` report
for the design. The solve also settles the pupil once at its starting
point before the baseline merit is measured, so the reported "before" merit (and
the value the first step is accepted against) belongs to the same beam as the
design. A merit re-evaluated outside a solve — a reported minimum, an escape
cycle's before/after comparison — must settle the pupil at the point it
evaluates first; otherwise a stale pupil from another iterate measures a
different bundle.

---

## 3. Merit term catalog

Every entry gives the **effect**, the **key parameters**, the **residual** in
the formula `weight · (value − target)²` (unless noted), and the
**computation**.

### 3.1 Spot-size kinds

The spot family shares one pupil grid (`optimization.num_rays`,
`optimization.grid_margin`). Plain `spot_rms` uses equal weights; the
off-axis kinds weight each grid ray by its **pupil-cell area × mean transmitted
intensity** (Fresnel/TMM losses), falling back to area, then to equal weight.

| Kind | Value |
|---|---|
| `spot_rms` | RMS spot radius about the centroid on the reference surface |
| `spot_rms_t` | Tangential RMS — deviation projected on the field's image-plane azimuth (`fields[].direction`, default +Y) |
| `spot_rms_s` | Sagittal RMS — the perpendicular component |
| `spot_rms_worst` | `max(RMS_T, RMS_S)` |
| `spot_rms_weighted` | Flux-weighted RMS about the flux-weighted centroid |
| `spot_ee_radius` | Radius about the flux-weighted centroid enclosing the flux `fraction` (default 0.8) |
| `soft_spot_rms` | Smooth margin-aware spot RMS that reduces to plain `spot_rms` when all rays pass, plus a vanishing progress-loss penalty: `r_s + progress_weight·(1 − ρ̄)` (mm) |
| `spot_flatness` | Field-curvature defocus: the field's equivalent focus shift `δz` (mm) **minus the mean `δz` over `config.fields` at that wavelength** |
| `spot_astigmatism` | Astigmatic focal deviation (mm): `hypot` of the traceless-symmetric part of the same linear fit, converted with the focus scale (focal separation = 2× the value) |

```yaml
- {kind: spot_rms_weighted, field: 1, wavelength: 0.0005876, weight: 1.0}
- {kind: spot_ee_radius,     field: 2, wavelength: 0.0005876, fraction: 0.8, weight: 1.0}
- {kind: soft_spot_rms,      field: 2, wavelength: 0.0005876, soft_aperture: 0.05, progress_weight: 0.05, weight: 1.0}
- {kind: spot_flatness,      field: 1, wavelength: 0.0005876, weight: 4000}
- {kind: spot_astigmatism,   field: 1, wavelength: 0.0005876, weight: 4000}
```

**Why the off-axis kinds exist.** Plain `spot_rms` is rotationally symmetric
and uniformly weighted: it cannot separate coma (a tangential flare) from
astigmatism, is dominated by a sparse comatic tail, and ignores vignetting and
reflection losses. `spot_rms_t/_s` split the axes, `_worst` attacks the
dominant axis, `_weighted` respects the energy distribution, and `spot_ee_radius`
is insensitive to a sparse tail (so it correlates better with MTF off-axis).

**Computation.** A field/wavelength pupil grid is traced and the intensity- and
area-weighted spot statistics are computed about the flux-weighted centroid (the
same statistics `chief` and `vignette` report). The residual is
`(value − target)²`; a `target` of 0 (the default) minimizes the spot, a non-zero
target drives the spot to that size. Degenerate grid → bounded spot penalty.

### Smooth spot RMS (`soft_spot_rms`)

`soft_spot_rms` is a separate merit kind for the early, strongly aberrated
stage of a design (for example the default geometric merit: combine
`soft_spot_rms` with the smooth `cumulant_mtf_sag` / `_tan` kinds). It is
designed to be a smooth surrogate for plain bulk `spot_rms`, not a different
weighting objective: when every ray passes it reduces exactly to the equal-weight
`spot_rms` value, so a converged design judged with the hard `spot_rms*` family
(and PSF/MTF) is not pulled toward a different optimum. When aberrations are
large or rays fail, the value differs smoothly from the hard metric.

A fixed optical merit grid is traced in **soft mode** (the same polar,
vignetting-masked, `grid_margin` launch as the hard spot kinds): rays continue
through failures instead of being dropped, recording a signed clearance `m` for
each condition:

| Condition | Signed margin `m` |
|---|---|
| clear aperture / stop | `clip_radius − hit_radius` (mm) |
| total internal reflection (denser → rarer) | `critical_angle − incidence_angle` (rad) |
| missed surface | base-sphere approximation `|R| − d_perp` (mm), with the ray extended to the vertex tangent plane |

The miss margin is the perpendicular clearance of the ray line from the base
sphere's centre against its radius; an asphere's departure from its base sphere
is ignored (hence "approximate"). A structural trace error (a surface ID not in
the list) is not softened and marks the point dead. A ray that misses a surface
is continued on its vertex tangent plane, an over-aperture ray still refracts,
and a TIR ray reflects.

Each margin maps through a C¹ ramp with width `w = soft_aperture`, with the
ramp shape chosen by whether the continued path is continuous at the failure
boundary:

- **Continuous conditions** (clear aperture): the ray keeps
  refracting as if the aperture were open, so only actual violations fade out:
  `s_f(m; w) = 1` for `m ≥ 0`, `0` for `m ≤ −w`, and `3u² − 2u³` with
  `u = (m + w)/w` between. Passing rays keep full weight even when grazing an
  edge; they are not attenuated before they fail.
- **Threshold conditions** (TIR, missed surface): the continued path switches
  branches at the boundary, so the factor must vanish on both sides:
  `s_t(m; w) = 0` for `m ≤ 0`, `1` for `m ≥ w`, and `3u² − 2u³` with
  `u = m/w` between. Well-corrected designs keep these margins far above `w`,
  giving factor 1.

The product over every recorded condition on a surface gives that surface's
through-factor, and the ray's survival weight is

```
S_i = Π_k s(m_{i,k}; w)          ∈ [0, 1]
```

The cumulative surface progress uses every non-object surface in trace order
(`K` surfaces, the stop and image plane included):

```
S_{i,k} = Π_{j≤k} s(m_{i,j}; w)
ρ_i = (1/K) Σ_{k=1..K} S_{i,k}   ∈ [0, 1]
```

so a ray that clears everything has `ρ_i = 1`, and one that fails at surface
`m` with zero factor keeps `(m − 1)/K`. Averaging over the fixed grid keeps
progress continuous even when the first failing surface changes or a ray moves
across an aperture, TIR or miss boundary.

The spot statistics use equal weights (one vote per grid ray, matching plain
`spot_rms`) multiplied only by the survival factor, about the weighted centroid
(`W_s = Σ S_i`):

```
x̄   = Σ S_i x_i / (W_s + ε_w),   ȳ = Σ S_i y_i / (W_s + ε_w)
r_s = sqrt(Σ S_i ((x_i − x̄)² + (y_i − ȳ)²) / (W_s + ε_w))
ρ̄  = (1/N) Σ ρ_i
value = r_s + progress_weight · (1 − ρ̄)
```

The small `ε_w = 1e-12` regularises the centroid/variance when every ray has
zero survival, and `sqrt` is C¹-regularised only below a `1e-9 mm` radius scale
so `r_s` matches plain `sqrt` exactly for any meaningful spot and keeps a finite
derivative when the surviving spot collapses to one point. As `S_i → 0` a
failing ray's virtual image coordinate drops out of `r_s` smoothly, while the
progress term stays finite when the whole pupil fails: it is `progress_weight`
when every ray dies at the first surface, so a dead grid cannot look like a
zero spot. `progress_weight: 0` reduces the value to `r_s` (and the term then
falls back to the bounded degenerate penalty if every ray has zero weight).

**Good-regime equivalence.** When every ray has non-negative aperture/glass
clearance and TIR/miss margin at least `w`, all factors are 1, so `S_i = 1`,
`ρ_i = 1`, the progress penalty is 0, and `r_s` is the plain equal-weight RMS
`spot_rms` value. A design is therefore steered toward the same optimum as
`spot_rms` once aberrations are small and the pupil clears; with large
aberrations or clipped rays the soft value differs smoothly and the progress
term penalises reducing the spot by clipping the pupil.

`soft_aperture` is the transition width in the condition's natural unit (mm for
aperture and miss; rad for TIR); the two fields default to
`soft_aperture: 0.05` and `progress_weight: 0.05` (mm). Both are ordinary
per-term YAML fields and are tuned manually today; an automatic narrowing
continuation in `merit_schedule` is not implemented yet.

`soft_spot_rms` reuses the frozen-pupil grid contract, contributes
`(value − target)² / scale²` like the hard spot kinds (Airy-radius
normalization when `optimization.merit_normalization` is enabled), is evaluated
on the CPU (the GPU merit kernel has no soft-margin mode), and does not change
`field_alive` or `pupil_fill`. Use the exact hard kinds / `focus mtf` / `psf`
on the final design to verify the continuous surrogate did not trade a small
residual for a partly dead or clipping pupil. It does not replace
`field_alive`/`pupil_fill` guards against a partly clipped pupil.

#### `spot_flatness` / `spot_astigmatism` — the spot-slope kinds

Both fit the **linear displacement field** of the traced spot by flux-weighted
least squares (cell area × transmitted intensity, intercept removed so a
chief-ray offset cannot leak in):

```
d(ρ) = A·ρ + t            ρ = entrance-pupil coordinate (mm)
Defocus = trace(A)/2                              isotropic part
Astig   = hypot((A11−A22)/2, (A12+A21)/2)         traceless symmetric part
```

and convert the slope to a longitudinal plane displacement with the **paraxial
focus scale `B = R_marginal/NA′ ≡ |EFL|`** (`paraxial.Compute` defines
`ImageSpaceNA = EPD/(2·|EFL|)`): a plane displaced by `dz` moves a pupil ray at
height `ρ` by `dz·ρ·NA′/R`, hence `δz = Defocus·B` and the two astigmatic line
foci sit at `±Astig·B`. `B` is exact for an aberration-free bundle; on an
uncorrected field the tangential and sagittal bundles converge at different
rates, which biases each field's `δz` by roughly `astig/B` — negligible on a
corrected design, and, because it enters every field the same way, a weight
factor rather than a bias in the mean-subtracted residual.

- **`spot_flatness`** reports `δz − mean(δz)` over `config.fields` at the term's
  wavelength (field weights included). The subtracted mean is the *common*
  defocus that `back_focus_solve` owns and that the `focus analysis psf --planes file,all`
  gate measures separately — only the **spread across fields** (the field
  curvature) is penalised. A config that declares no fields has no curvature to
  measure and the term evaluates to 0.
- **`spot_astigmatism`** is the absolute traceless-symmetric magnitude (target
  0), a plane-invariant quantity: a common plane shift cannot create or remove
  it.

The companion diagnostics (`optimize` writes `opt_results.spot_flatness[]`,
one row per (config, field, wavelength): `defocus_mm`, `flatness_mm`,
`astig_mm`, `residual_mm`, `rays`, `ok`) report the *unsubtracted* `δz` next to
the value the merit uses, so the absolute plane offset and the penalised spread
can be compared directly. `residual_mm` is the higher-order spot content the
linear model does not explain. Degenerate grid or unusable scale → bounded spot
penalty.

### 3.2 Pupil-coverage kinds

Both reuse the same prescribed-pupil grid trace (no extra tracing), with
`ratio` = the fraction of grid rays that survived (OK):

| Kind | Residual |
|---|---|
| `field_alive` | `max(0, threshold − ratio)`, threshold from `target` (default 0.3); **bounded** by the threshold |
| `pupil_fill` | `(1 − ratio) / ratio`, capped at 999 for `ratio < 1e-3`; **unbounded** |

```yaml
- {kind: field_alive, field: 2, target: 0.3, weight: 5000}
- {kind: pupil_fill,  field: 2, weight: 50000}
```

`ratio` is the **full prescribed-pupil** survival: the hex lattice `zoom` /
`chief` report, margin 1.0 and **no** declared `fields[].vignetting` ellipse.
That ellipse is an input mask on the optical merit (spot / wavefront / OPD
trace the vignetted pupil), not a second definition of vig, so a field that
declares `compression_x/y: 0.2` reports its physical delivery here (≈0.8 when
the declared pupil is fully delivered), not 1.0. `optimization.grid_margin`
does not enter the denominator either: it inflates the merit's launch, but vig
is measured at the physical pupil. The `field_alive` / `pupil_fill` guard
traces are physical even during search: a reference/image-surface aperture
clips their survival exactly as it clips `FieldThroughputs` and `zoom`, while
the smooth spot/OPD merit may ignore that aperture for continuity.

`field_alive` is a guardrail; its `target` is the **threshold only** and the
residual target is always 0, so a high threshold penalises any fill below it and
never rewards a dead field. `pupil_fill` exists because the spot/OPD kinds are
computed on the **surviving** rays: clipping the pupil shrinks their residual,
so a design could otherwise trade a dead periphery for a smaller aberration.
`pupil_fill` grows without bound as the surviving fraction shrinks
(`0.5 → 1`, `0.1 → 9`, `0.03 → ~32`), so a suitable weight keeps partial
clipping dominant. Use both together (a bounded-plus-unbounded pair).

Because the spot/OPD kinds are blind to a dead field, `optimize` **warns about
it by default**: at the end of a solve it measures every field's prescribed
survival (the same definition as above) and reports each field below **0.5** on
stderr, naming the config, the field index and its angle.
This is a warning only — the merit values and the solve are untouched. The
message is suppressed for a config that already carries a `field_alive` /
`pupil_fill` / `beam_clearance` term or a `vignetting_factor` constraint, so it
appears exactly for a merit that cannot see the dead field (a bare
`spot_rms`). A field declared by
`image_height` is measured at its resolved angle.

The **weight matters as much as the kind, and it is algorithm-dependent**. The
term is unbounded, so a weight that is large next to the imaging terms lets a
clipped intermediate iterate dominate the DLS line search. Measured on the
repository's 6-element double-Gauss benchmark: for the **escape** optimiser a
strong weight wins (weight 1000 reached best recorded merit 4.9 and 10 gate
passes; 300 reached only 10.2, because the escape's perturbed restarts land in
clipped regions and need the strong penalty to push back), while for **PSO** a
moderate weight wins (300 reached 4.1 with 8 gate passes versus 27.5 at 1000 and
14.2 with the term absent — the swarm never selects a clipped design, so there
the strong penalty only distorts the clean refinement). Start near 1000 for
escape and near 300 for PSO when the imaging terms are of order 1-10, and tune
from the run's own gate table.

#### Minimum throughput constraint (`optimization.min_throughput_ratio`)

For a general optimisation guardrail that does not depend on manually declaring
a merit term per field, set:

```yaml
optimization:
  min_throughput_ratio: 0.9    # 0/unset = off
  min_throughput_weight: 0.0   # optional; 0 uses the strong built-in default
```

Every active config and each of its fields then receives a generated
`inequality_lower` constraint on `measure: vignetting_factor` with
`lower: min_throughput_ratio` and ID `min_throughput:<config>:<field position>`.
The generated constraint participates in DLS augmented-Lagrangian/active-set
handling, escape clean/phase DLS, PSO constraint penalty (and, when PSO's
`gbest` is unset, PSO ranks its global best on the penalised fitness), and the
final feasibility validation. It is measured on the **physical** prescribed
pupil (the same reference-wavelength number `FieldThroughputs`, `zoom`, `chief`
and escape validation use), not on the merit search relaxation: a
reference/image-surface diameter clips both the constraint and the report
identically. It is search-only and is never serialised into the saved input
document; `opt_results.constraints` reports its measured value and residual so
it can be compared directly with `FieldThroughputs` / `zoom`. A manual stricter
`vignetting_factor` lower bound on the same field is kept without duplication.
The existing `optimization.escape.min_throughput_ratio` and
`optimization.pso.min_throughput_ratio` keys feed the same generated search
constraint when the top-level key is unset; the top-level key wins when both
are present. Post-solve reports, `optimize snap` / `glass rank --merit-cost`,
clear-aperture fitting and performance commands remain physical.

### 3.2.1 Image-height recovery kind (`image_height_target`)

`image_height_target` drives a field's **stop-centre chief ray** to a target
real image height while keeping the ray passing.

```yaml
chief:
  fields:
    - {angle: 0, direction: [0, 1]}
    - {angle: 16, direction: [0, 1]}
    - {image_height: 16.0, image_height_mode: paraxial, direction: [0, 1]}

optimization:
  merit:
    terms:
      - {kind: spot_rms, field: 2, weight: 1}
      - {kind: image_height_target, field: 2, target: 16.0, weight: 100}
```

- `target` is the requested real image height `H` (mm). When it is omitted/0:
  - a field declared by `image_height` uses that declared height;
  - an angle-declared field (or a finite-conjugate object-height field) uses
    its **paraxial image height** at the current geometry — the paraxial
    chief-ray height through the stop at the image plane (`≈ |EFL|·tan θ` when
    the image plane is at the paraxial focus; the paraxial magnification times
    the object height for a finite conjugate). This aims the real chief height
    at the paraxial height, i.e. zero distortion at that field.
- An `image_height` field carrying an `image_height_target` term resolves its
  angle paraxially (`atan(H / |EFL_paraxial|)` from the **current** paraxial
  EFL) without needing `image_height_mode: paraxial`; the term implies it.
  `image_height_mode: paraxial` remains useful for a fixed paraxial
  image-height field without a target term. Fields with neither keep the
  legacy `real` freeze of the traced height/angle inversion.
- The term's value is
  `hypot(h_virtual − H, max(0, −m_min))`, where the chief ray is constructed
  through the stop centre and soft-traced: `h_virtual` is the image height on
  the continued path (an aperture clip does not bend it, so clipping cannot
  erase the height error) and `m_min` is the worst signed soft margin
  (aperture/miss in mm, TIR in rad). The height residual uses the merit-search
  relaxation, while `m_min` and the diagnostics' `Reached` flag are measured
  physically, so a reference-surface clip contributes the margin deficit and
  agrees with `ImageHeightTargetDiagnostics`. `soft_aperture` (default 0.05)
  sets the soft survival transition width. The residual target is always 0.
- The margin deficit is linear outside the smoothstep width, so a ray far
  outside an aperture still has a recovery gradient. Use existing
  `min_throughput_ratio` / `vignetting_factor` / `field_alive` to keep the
  full beam alive; the recovery term itself is chief-ray only.

### 3.3 OPD kind

| Kind | Residual |
|---|---|
| `opd_rms` | `(OPD_RMS − target)²` |

```yaml
- {kind: opd_rms, field: 0, wavelength: 0.0005876, weight: 100}
```

**Computation.** The pupil grid is traced and each ray's optical path length
(OPL) recorded. The value is the RMS of `OPL − ⟨OPL⟩` over the accepted rays:

```
OPD_RMS = √( (1/N) Σᵢ (OPLᵢ − OPL̄)² )
```

A reference-sphere-free aberration measure. Degenerate grid → bounded OPD
penalty (`optimization.degenerate.opd_value`).

### 3.4 Wavefront kinds

The wavefront terms fit the field's OPD sampled on the reference surface
(default: the last optical surface; override with `chief.reference_surface`).
The OPD is referenced to the **per-field best-focus point** — the sphere center
from the coherent-PSF-peak maximization — so the coefficients match
the wavefront `analysis_results` `fields[]`. Setting `optimization.wavefront_reference:
image_plane` instead references the delivered image plane, so the defocus term
carries the image-plane focus error (field curvature + system defocus) reported
in mm.

**Paraboloid kinds.** A least-squares quadratic is fitted:

```
P(x,y) = a·x² + b·y² + c·xy + d·x + e·y + f
```

| Kind | Value |
|---|---|
| `wavefront_defocus` | `(a+b)/2` (in mm when referencing the image plane) |
| `wavefront_astigmatism` | `√(((a−b)/2)² + (c/2)²)` |
| `wavefront_tilt` | `√(d² + e²)` |
| `wavefront_rms_residual` | area-weighted RMS of `OPD − P` (high-order residual) |
| `wavefront_x2` / `y2` / `xy` / `x` / `y` / `constant` | the raw coefficients `a…f` |

```yaml
- {kind: wavefront_astigmatism, field: 1, wavelength: 0.0005876, target: 0, weight: 14000}
- {kind: wavefront_rms_residual, field: 0, wavelength: 0.0005876, weight: 8000}
```

`target: 0` drives the corresponding low-order aberration to zero; a non-zero
target drives it to that value.

**Reference-sphere kinds.**

| Kind | Value |
|---|---|
| `wavefront_sphere_rms` | RMS of the residual after removing piston + tilt + defocus from the best-fit reference sphere — **astigmatism retained** |
| `wavefront_sphere_pv` | The same residual's peak-to-valley |

These fit `S(x,y) = a + b·x + c·y + d·(x²+y²)`. This is the standard
wavefront-error definition and the exact quantity `analysis psf --best-focus` reports as
`rms_opd`/`pv_opd` (and the wavefront `fields[].statistics.rms`/`pv`), from
which the Strehl is computed. A `wavefront_sphere_rms` term with `target: 0`
therefore drives the reported Strehl directly and balances astigmatism against
high-order residual in a single term.

**Computation and failure handling.** The grid follows `optimization.num_rays`
and `optimization.grid_margin` at the frozen pupil. A reference surface set
to the image plane is rejected and falls back to the last optical surface. On a
failed fit the term retries once with the pupil the wavefront analysis resolves
itself (the `analysis wavefront` command's grid); if it still fails it returns the
bounded wavefront penalty (`optimization.degenerate.wavefront_value`).

**Weight design caution.** The contribution is `weight × value²`, so calibrate
the weight against the *measured* residual (use `optimize --verbose`'s
`breakdown` event), not an optimistic ideal value: a `wavefront_rms_residual`
weighted for an estimated `value` can dominate the merit ~10× once the solver
moves. Prefer spot terms to control a strongly-aberrated corner residual.

### 3.5 Colour and distortion kinds

| Kind | Value |
|---|---|
| `distortion_pct` | `100 · (y_chief − y_paraxial) / y_paraxial` |
| `lateral_color` | `y_chief(λ₂) − y_chief(λ₁)` (chief-ray image heights) |
| `longitudinal_color` | `EFL(λ₂) − EFL(λ₁)` (historical definition) |
| `axial_color` | `BFL(λ₂) − BFL(λ₁)` (second principal focus) |
| `secondary_spectrum` | Largest departure from the F–C BFL line over the term's `wavelength_set` |
| `polychromatic_spot_rms` | White spot RMS about the common centroid over the term's set (includes lateral colour) |
| `polychromatic_ee_radius` | White encircled-energy radius about the common centroid |
| `polychromatic_strehl` | White Strehl (target defaults to 1) |
| `polychromatic_mtf_sag` / `_tan` | White MTF at `frequency`; hinge at `target` (set a non-zero target) |

```yaml
- {kind: distortion_pct, field: 2, wavelength: 0.0005876, weight: 0.5}
- {kind: lateral_color, field: 1, wavelength: 0.0004358,
   comparison_wavelength: 0.0006563, weight: 0.5}
- {kind: longitudinal_color, wavelength: 0.0004358,
   comparison_wavelength: 0.0006563, weight: 1.0}
```

`wavelength` is λ₁ and `comparison_wavelength` is λ₂. For distortion,
`y_paraxial = EFL · tan θ`. These are cheap chief-ray / paraxial evaluations
rather than grid traces.

### 3.6 Seidel kinds

| Kind | Value |
|---|---|
| `seidel_spherical` | Third-order spherical aberration coefficient |
| `seidel_coma` | Third-order coma |
| `seidel_astigmatism` | Third-order astigmatism |
| `seidel_distortion` | Third-order distortion |

```yaml
- {kind: seidel_astigmatism, field: 1, wavelength: 0.0005876, weight: 100}
```

Computed by the paraxial third-order (Seidel) machinery
(`internal/paraxial/seidel.go`) for a field and wavelength.

### 3.7 Glass-role kind

`glass_role` steers a lens element's glass toward the vd **and** nd its
chromatic role requires, judged not by the bare sign of its power but by its
marginal-ray-height-weighted power `w = φ·y²` against its opposite-sign
neighbours.

```yaml
- {kind: glass_role, field: 0, wavelength: 0.0005876, surface_set: [3], weight: 0.0005}
```

The element is identified by `surface_set[0]` (one of its bounding glass
surfaces).

**Classification** (per element, in system order):

```
w_e     = φ_e · y_e²                       (axial-colour weight)
W_opp   = Σ |w| of adjacent opposite-sign elements   (0 if none)
role    = "neutral"      if |w_e| < 0.05·(|w_e|+W_opp) or W_opp == 0   → vd* = 45
          "dominant"     if |w_e| > W_opp                              → vd* = 60
          "compensating" otherwise                                     → vd* = clamp(60·|w_e|/W_opp, 20, 60)
```

The dominant member is the couple's **crown**, the compensating member its
**flint** (scaled by the actual power balance). The rule is sign-free, so it can
also express a positive flint or a negative crown. `nd*` follows the normal
glass line plus a +0.04 boost for positive-power elements:

```
nd* = clamp(1.635 − 0.0025·(vd* − 50) + boost, 1.4, 2.0)   boost = 0.04 if w_e > 0
```

**Combined residual** (a single signed magnitude):

```
residual = sign(dv + dn) · √(dv² + dn²)
dv = vd_actual − vd*
dn = K·(nd_actual − nd*),   K = 60
```

so `residual² = (vd_actual − vd*)² + K²·(nd_actual − nd*)²` and the
least-squares identity holds. The sign keeps the finite-difference Jacobian
pointing consistently. The role classification depends on the current powers and
marginal heights, so it is recomputed and **frozen once per DLS iteration** (same
convention as the frozen pupil). The residual is in Abbe-number units
(`residual²` ~ hundreds for a swapped element), so a weight around
`1e-4…1e-3` balances it against the spot terms; combined with a colour-only
`merit_schedule` mode it can fix a swapped flint/crown. See
[methods/merit-functions.md](methods/merit-functions.md) §2 for the worked
Cooke-triplet example.

### 3.8 System and pupil-geometry kinds

| Kind | Value | Key params |
|---|---|---|
| `focal_length` | Effective focal length (mm, signed) at the term's `wavelength` (default: the config reference) | `target` = desired EFL |
| `pupil_position` | Entrance-pupil centre Z (mm) | `field`; `target` = desired Z |
| `pupil_diameter` | Entrance-pupil diameter (mm) | `field`; `target` = desired EPD |
| `vignetting` | Vignetted fraction of the pupil grid (0 = none) | `field`, `surface_set[0]` |
| `clear_aperture` | Beam-envelope diameter at the surface (mm) | `field`, `surface_set[0]` |
| `beam_clearance` | Clearance `surfaceRadius − beam extent` (mm), clamped at `target` so only under-clearance is penalised | `field`, `surface_set[0]`; `target` = required clearance (default 0 = only clipping) |

```yaml
- {kind: focal_length, weight: 5000, target: 50.0}
- {kind: pupil_diameter, field: 0, weight: 1000, target: 25.4}
- {kind: clear_aperture, field: 2, surface_set: [7], target: 40.0, weight: 10}
- {kind: beam_clearance, field: 2, surface_set: [7], target: 0.3, weight: 200}
```

`focal_length` is the system-level EFL term (it replaces the older
constraint-based EFL preference); the sign is preserved, so a flipped
(negative-EFL) system receives a large penalty. `pupil_position`,
`pupil_diameter` and `clear_aperture` run a chief pass mirroring the document's
own stop and chief-ray definition, so they measure what `chief` reports.
The smooth `spot_rms` / wavefront / OPD merit traces ignore a clear aperture
declared on the reference/image surface during search (see
[optimize.md](optimize.md#reference-surface-aperture-exemption-merit-search-only));
the guard terms (`field_alive`, `pupil_fill`, `soft_spot_rms`), constraints,
reports and analysis keep the physical clip.

`beam_clearance` is the merit-side twin of the constraint of the same name: it
measures the same kind of beam envelope (the field's prescribed pupil, with the
computed-aperture check disabled and the fixed apertures and stop kept
closed) and returns the clearance, clamped at `target`. Unlike the
constraint, it uses the **relaxed** envelope: a ray that misses a surface is
extended to that surface's vertex tangent plane, and the eight outermost missed
rays are re-solved as a node system when a physical path exists, so the surfaces
beyond the miss still contribute. Sizing, the clipping warning and the
constraint keep the physical envelope. The residual
is therefore the one-sided hinge `max(0, target − clearance)²`: an aperture at
or above the required clearance contributes nothing, and only clipping (or a
shortfall against `target`) is penalised. It exists because the constraint
alone reaches only the DLS augmented Lagrangian — the escape bump and the PSO
fitness rank on the **merit**, so a clearance that lives only in constraints
leaves their landscape flat ([methods/feasibility-continuation.md](methods/feasibility-continuation.md)).
A surface no traced ray reaches reports a negative clearance (a violation), not
a vanishing term. On the stop of an `aperture_stop` document the term is
**tautological**: the stop's clear diameter is re-solved from `chief.aperture`
every evaluation, so the clearance is defined by the beam. The optimizer warns
when a document targets it. A fit-managed surface is a valid target when it
carries a `max_diameter` cap: its `computed_diameter` is ignored during the
solve, so the measurement sees the cap and can guard clipping. A fit-managed
surface with neither a fixed diameter nor a cap is unbounded (the solver never
clips there), so `beam_clearance` reports a large positive clearance rather
than a false violation.

### 3.9 Contrast / MTF kinds

Five families, all evaluated from pupil-grid data or a Huygens integral. The
`geometric_mtf_*` and `diffraction_mtf_*` kinds are MTF-valued and use a linear
**hinge residual** — they only penalise under-performance:

```
residual = max(0, target − MTF)          (implemented by clamping value at target)
```

with `target` being the minimum acceptable MTF (0..1) and `frequency` the
spatial frequency in lp/mm. The `cumulant_mtf_*` kinds keep `target` in the same
MTF units, but evaluate the residual in log-MTF space so it does not saturate
at large aberration:

```
residual = max(0, σ² / σ_req² − 1),   σ_req² = −ln(target) / (2π²ν²)
```

The residual is capped at `1e4` (degenerate grids return a higher penalty; see
[contrast.md](contrast.md#2a2-merit-operand-and-log-space-residual)). Because
it grows linearly with `σ²`, it can be far larger than an ordinary O(1) guard
residual at a strongly aberrated start; set an explicit term `scale:` when
combining it with `field_alive` / `pupil_fill` or escape bump heights.

| Kind | Value | Params |
|---|---|---|
| `geometric_mtf_sag` | Sagittal MTF at `frequency` from image-plane ray density | `frequency`, `target` |
| `geometric_mtf_tan` | Tangential MTF at `frequency` | `frequency`, `target` |
| `cumulant_mtf_sag` | Smooth second-cumulant sagittal MTF surrogate (`exp(−2π²ν²σ²)`) | `frequency`, `target` |
| `cumulant_mtf_tan` | Smooth second-cumulant tangential MTF surrogate | `frequency`, `target` |
| `wavefront_shift_sag` | Weighted variance of the reference-sphere-referenced OPL difference across the sagittal pupil shear | `frequency`; no target |
| `wavefront_shift_tan` | Same, tangentially sheared | `frequency`; no target |
| `wavefront_pair_phase` | Σ weighted squared phase difference over 9 fixed pupil reference points — **inert in the DLS path**, see below | `wavelength`; no target |
| `diffraction_mtf_sag` | Sagittal MTF from a full vector Huygens PSF (the gate measurement) | `frequency`, `target` |
| `diffraction_mtf_tan` | Tangential MTF from the Huygens PSF | `frequency`, `target` |

```yaml
- {kind: geometric_mtf_sag, field: 0, wavelength: 0.00058756, frequency: 50, target: 0.4, weight: 1000}
- {kind: diffraction_mtf_tan, field: 2, wavelength: 0.00058756, frequency: 50, target: 0.3, weight: 100}
```

**Geometric MTF** (Phase 1, direct complex sum):

```
MTF_u(ν) = | Σᵢ wᵢ exp(−j 2πν (u_x x′ᵢ + u_y y′ᵢ)) | / Σᵢ wᵢ
```

over the flux-weighted image-plane coordinates `(x′ᵢ, y′ᵢ)` relative to the
centroid, with `wᵢ = areaᵢ × intensityᵢ`.

**Cumulant MTF surrogate** (Phase 1b): truncating the log-characteristic
function after the second cumulant gives the MTF of a Gaussian spot with the
same directional variance, `exp(−2π²ν²σ²)`, using the flux-weighted variance
of the X intercepts (sagittal) or Y intercepts (tangential). It is smooth and
monotone in `σ²` and has no zeros or sidelobes, unlike the direct complex sum
at large aberration; the 4th and higher cumulants are dropped, so it is a
small-phase approximation and a merit funnel rather than a replacement for
`geometric_mtf_*`. Its residual is evaluated in log-MTF space (above) and its
2-D cross-covariance and higher-order shape information are not represented.
Pair it with `pupil_fill` / `field_alive` when rays can be clipped, and keep an
exact `geometric_mtf_*` or `diffraction_mtf_*` term near the final target if
the gate value itself must be guaranteed. At large aberration its residual is
unbounded (capped at 1e4), so when mixing with guard weights or an escape
`h_initial` choose an explicit term `scale:` — a guard weight or bump height
sized for O(1) residuals is otherwise swamped.

**Wavefront shift** (Phase 2a): the incoherent OTF is the autocorrelation of the
pupil function, so the path difference between two pupil samples one *displacement*
apart carries the frequency content. The displacement a spatial frequency
corresponds to is `s = ν·λ·R_ent/NA`, which for an infinite conjugate collapses
to `ν·λ·EFL`; the optimizer supplies that length as the shear scale, so
`frequency` is a genuine spatial frequency in lp/mm. A constant, a tilt and a
radial quadratic — the reference sphere, the same three terms
`wavefront_sphere_rms` removes — are fitted over the pupil and subtracted before
the differences are formed, and the value is the weighted variance of what is
left:

```
value = Σᵢ wᵢ (ΔWᵢ − ⟨ΔW⟩)² / Σᵢ wᵢ,   wᵢ = areaᵢ·intensityᵢ
ΔWᵢ = W(PupilXᵢ, PupilYᵢ) − W(PupilXᵢ − s, PupilYᵢ)   [sag]
     = W(PupilXᵢ, PupilYᵢ) − W(PupilXᵢ, PupilYᵢ − s)   [tan]
```

The displaced point is interpolated on a Delaunay triangulation of the pupil
samples; one that has left the sampled pupil has no pupil overlap at that
displacement and its pair is dropped. For a small aberration
`|OTF(ν)| ≈ 1 − ½·Var(2π·ΔW/λ)`, so minimizing the value maximizes the MTF at
`ν`. The reading is weighted as `s²` — the sheared difference of a smooth
wavefront is proportional to `s` and the statistic is a variance of it — so it is
a frequency-specific proxy rather than another spot size.

Two properties decide what the kind can be used for.

The reference sphere is what makes it a *wavefront* measure. The focusing of a
converging bundle is itself a quadratic in the pupil, so its sheared difference
is *linear* in the pupil; without the subtraction an ideal lens scores a large
residual and the solver walks the image plane instead of fixing the wavefront.
Removing the tilt is equally required — a displaced PSF has the same MTF
magnitude, so the tilt must not be charged — and the piston cancels in the
difference anyway.

The same subtraction is why the kind does **not** see defocus, and therefore not
field curvature: a defocus term is one of the removed quadratics. That is not an
estimator limitation but what an OTF at a best-focus plane can show. The
delivered-plane gate is measured at the plane the back-focus solve picks, where
the residual defocus is small by construction, so the per-field defocus that
curvature is made of belongs in the `wavefront_defocus` terms (one per field,
also cheap). What survives the reference sphere is the set
`wavefront_sphere_rms` keeps: astigmatism, spherical aberration, coma.

Cost is one Delaunay plus one interpolation per field per merit evaluation
(~1 ms), which is why this kind, not the Huygens term, is the affordable
frequency-specific MTF term for an inner DLS loop: the `diffraction_mtf_*` terms
were measured at 92% of a merit evaluation on a 6-element (400 samples × a
128² image grid, five fields), i.e. 15 s per DLS iteration with `central_diff`
over 50 variables and 4–15 hours per clean phase.

**Wavefront pair phase** (Phase 2b): 9 fixed pupil reference points (centre,
axes, diagonals) are paired (sagittal {left,right}, tangential {bottom,top},
diagonals {…}), and

```
value = Σ_pairs w_pair · ((OPL_i − OPL_j) / λ)²
```

penalizing astigmatism (S/T imbalance) and coma (asymmetric wavefront).

**This kind is registered but measures nothing in the DLS path.** Its nine
reference points sit at exactly `±R` and `±R/√2` on the axes and diagonals,
while a traced polar grid puts its outer ring at `rings/(rings+1)·R` and its
spokes at `2πj/spokes`; the lookup is an exact coordinate match, so no reference
point lands on a sample and the value is 0 for every state. Verified on a traced
6-element: 0.000000 against a live `spot_rms` of 0.001529 on the same grid.
Making it usable needs its reference radii and directions reworked onto samples
that exist (interpolating onto them, as `wavefront_shift_*` now does), which is a
redesign rather than a fix; nothing in the repository uses it.

**Diffraction MTF** (Phase 3): the field's entrance pupil is traced to the
reference surface, propagated with the direct vector Huygens integral on the
delivered flat image plane, and the MTF is read off that PSF — the same window,
auto-enlargement and FFT the `analysis psf` command reports, so a term value and a
reported value are the same number. Sampling is YAML-only:

```yaml
optimization:
  diffraction_mtf:
    num_rays: 400        # effective (surviving) samples per field (default 400)
    grid_size: 64        # image-grid pixels before auto-enlargement (default 64)
    max_grid: 128        # cap on auto-enlarged grid (default 128)
    polarizations: [RCP+LCP]   # incoherent average (default)
```

`num_rays` counts **surviving** samples (the launch count is
vignetting-compensated), so 400 is the floor that keeps the near-hinge MTF within
~0.005–0.02 of the 1600-ray gate. See [contrast.md](contrast.md) for the full
derivations and comparisons.

---

## 4. Assembly, weighting and normalization

### 4.1 The merit

```
M = Σ_configs w_cfg · Σ_terms a_i · w_mode · w_term · w_field · w_wavelength ·
    ((value − target)/scale)²
```

`w_field` is the field's declared `fields[].weight` and `w_wavelength` the
wavelength's declared weight (both default 1). Configs are combined by their
`weight`. `w_mode` is the active merit-schedule mode weight (1 without a
schedule) and `a_i` is the automatic-weight factor of the term (`a_i = 1` when
automatic weighting is off, the term is fixed, or no factor has been assigned;
see [§4.4](#44-automatic-merit-weighting)).

### 4.2 Residual scaling

The solver builds `r = √(a_i · w_cfg · w_mode · w_term · w_field · w_wavelength)
· (value − target)/scale`, so `Σ r² == M`. The schedule's per-mode weight enters
as `w_mode`/`√w_k` (see [§5](#5-conditional-merit-schedule)); the automatic
weighting enters as `√a_i` (see [§4.4](#44-automatic-merit-weighting)). This
exact identity is why constraints can be appended to the same vector and why
`optimize --verbose` can report a `breakdown` that reconciles with the DLS
merit.

### 4.3 Weight normalization

Enabled by `optimization.merit_normalization.enabled: true` (off by default),
each term's residual is divided by a characteristic `scale` so weights become
comparable across kinds with different units:

- **Spot kinds** (`spot_rms`, `_t`, `_s`, `_worst`, `_weighted`,
  `spot_ee_radius`, `soft_spot_rms`) use the diffraction-limited Airy radius
  `0.61·λ/NA`, so a
  diffraction-limited spot normalizes to 1 (falls back to the wavelength when
  the NA is unavailable).
- **Focus-shift kinds** (`spot_flatness`, `spot_astigmatism`) use `2λ/NA²` — the
  plane shift that puts one wave of defocus at the pupil edge (NA recovered from
  the Airy radius as above, falling back to the wavelength): a design at the
  diffraction limit has field curvature / astigmatism at that scale, so the
  normalized residual is "waves of curvature" just like the wavefront family.
- **Other length-valued kinds** (`opd_rms`, `wavefront_rms_residual`,
  `wavefront_sphere_rms`, `wavefront_sphere_pv`, `longitudinal_color`,
  `lateral_color`, `axial_color`, `secondary_spectrum`) use the term's
  wavelength (mm), i.e. the residual is measured in waves. The white spot kinds
  (`polychromatic_spot_rms`, `polychromatic_ee_radius`) use the Airy radius at
  the reference wavelength.
- **Kinds with no natural length scale** (MTF, `focal_length`,
  `field_alive`, `pupil_fill`, `distortion_pct`, `glass_role`, …) keep scale 1.

Precedence: a per-term `scale:` overrides both the automatic scale and the
per-kind map and works even when normalization is disabled; then the
`merit_normalization.scales` per-kind map; then the automatic rule.

```yaml
optimization:
  merit_normalization:
    enabled: true
    scales:                 # optional per-kind overrides (the denominator)
      spot_rms: 0.003
      wavefront_rms_residual: 0.0005876
```

To recalibrate, measure the actual term magnitudes with `optimize --verbose`
(the `{"event":"breakdown"}` JSONL line) before changing weights.

> **Also available but not merit terms:** glass-hull and glass-attraction
> penalties are appended to the merit (see [optimize.md](optimize.md) and
> [methods/glass-dispersion.md](methods/glass-dispersion.md)). The hull keeps
> nd/vd physical; the attraction pulls them toward real catalog glasses.

### 4.4 Automatic merit weighting

`optimization.merit_normalization` fixes the *unit* scale per kind, but two
terms with comparable units can still contribute wildly different amounts at a
design (a 1 µm spot residual contributes `1e-6·w` where a 0.3 mm focal-length
error contributes `0.09·w`). `optimization.merit_auto_weighting` adds a
per-term auto factor `a_i` so the terms' actual contributions follow their
relative priorities without hand-tuning every `weight`.

```yaml
optimization:
  merit_auto_weighting:
    mode: off                 # off (default) | initial | adaptive
    share: weight             # weight (default) | equal
    smoothing: 0.5            # adaptive log-update rate (0 = freeze, 1 = jump)
    min_factor: 1e-6
    max_factor: 1e6
    min_residual: 1e-12
    update_interval: 1
    fixed_kinds: []           # kind names that keep a_i = 1
```

- **`mode: off`** (default): no factors, identical merit and behaviour to a
  document without the section.
- **`mode: initial`**: at the document's `InitialState()`, measure every
  participating term's base-weight contribution `W_i r_i²` (before the auto
  factor) and set `a_i` once so the adjustable terms' contributions follow their
  target shares. The factors are then fixed for the entire run. Deterministic
  and shared by every worker built from the document; accepted by `optimize`,
  `escape` and `pso`.
- **`mode: adaptive`**: initialise as `initial`, then update the factors at
  the top of every `update_interval`-th DLS iteration, after pupils and
  merit-schedule weights are resolved and before the Jacobian sweep. Updates
  are smoothed multiplicative steps in log space, clamped to
  `[min_factor, max_factor]`. Factors are frozen for the whole iteration
  (base residual, Jacobian columns, line search), so the Jacobian matches the
  merit actually minimised. Currently accepted by `optimize` only; `escape` and
  `pso` reject it because they compare merits across workers and stored states.

**Target shares.** For the participating adjustable pool `A`, let
`W_i = w_cfg · w_mode · w_term · w_field · w_wavelength` be the base weight
and `c_i = a_i W_i r_i²` the current contribution. The pool target shares are
`π_i = W_i / Σ_{j∈A} W_j` for `share: weight` (default; `term.weight` remains
the relative priority) or `π_i = 1/|A|` for `share: equal`. The target
contributions `π_i · Σ_{j∈A} c_j` sum to the participating pool total; a full
update (`smoothing: 1`, outside the factor clamps) preserves that total while
the balance moves between terms. Partial smoothing steps move towards the
target, and clamping or skipped terms can shift the instantaneous total.

**Fixed and skipped terms.** A term is outside the pool and keeps `a_i = 1`
when its kind is listed in `fixed_kinds`, its merit term sets
`auto_weight: false`, its weight is zero, or it is inactive. A term whose
current contribution is below `min_residual ×` the total contribution of the
active adjustable candidates, or whose evaluation degenerates, is left
unchanged rather than amplified without bound. This is the intended way to keep feasibility guardrails
(`field_alive`, `pupil_fill`, `beam_clearance`) or an explicit tool-driven term
at the user's weight. Terms absent from the active merit (inactive schedule
modes) are not measured; when a mode becomes active its previously unseen
terms start at `a_i = 1` (and stay there in `initial`).

**Composition.** `merit_normalization` and a per-term `scale:` stay the unit
normalisation; auto weighting operates on the normalised residual `r_i`.
`merit_schedule` mode weights enter `W_i` and are resolved before the auto
factors in the same `UpdateMeritWeights` hook. Constraints, the glass hull and
glass attraction are not merit terms and keep their solver-managed weights.
The exact update formula, `Σr² == merit` invariant and determinism rules are in
[methods/merit-functions.md §6](methods/merit-functions.md#6-automatic-merit-weighting-optimizationmerit_auto_weighting).

**CLI and reporting.** `--merit-auto-weighting off|initial|adaptive` sets
`mode` for `optimize`, `escape` and `pso` (subject to the `adaptive` rule
above) and writes the effective value back to the output only when the flag was
given; see [optimize.md](optimize.md#automatic-merit-weighting-optimizationmerit_auto_weighting).
The input term `weight` is never rewritten. `optimize` reports the final state
in `opt_results.merit_auto_weighting` (effective mode, share, and per-term base
weight, auto factor, effective weight, contribution and fixed/skip reason);
`optimize --verbose` / `--log` emits an `{"event":"auto_weights", ...}` JSONL
record when factors are initialised or updated (`escape --debug` routes it
through the global JSONL stream), and the final `breakdown` event reconciles
the effective-weight contributions. The `optimize` run summary prints a
`Merit weights: …` line when active. `escape` and `pso` have no `opt_results`
section; they express the effective setting through the echoed
`optimization.merit_auto_weighting` configuration (the CLI flag is written back
to `mode` only when given).

---

## 5. Conditional merit schedule

A fixed weighted sum can be replaced by a blend of **named merit modes** whose
weights follow the evaluation state — e.g. run a colour-only merit while the
imaging merit is still unconverged, then ramp the imaging terms in.

```yaml
configs:
  - id: cfg1
    merit_modes:
      - name: color_first
        terms:
          - {kind: longitudinal_color, wavelength: 0.0004358,
             comparison_wavelength: 0.0006563, weight: 1.0}
          - {kind: glass_role, surface_set: [3, 5], weight: 0.01}
      - name: full
        terms:
          - {kind: spot_rms, field: 0, wavelength: 0.0005876, weight: 1.0}
          - {kind: wavefront_astigmatism, field: 1, wavelength: 0.0005876, weight: 14000}

optimization:
  merit_schedule:
    metric: merit_ratio        # merit_ratio | iteration | glass_role | spot_diffraction | phase
    curve: linear              # linear | sigmoid | step
    anchor_from: 1.0
    anchor_to: 0.05
    glass_surfaces: [3, 5]     # required when metric is glass_role
    metric_aggregation: mean   # mean (default) | max  (spot_diffraction only)
    modes:
      - {name: color_first, weight_from: 1.0, weight_to: 0.0}
      - {name: full,        weight_from: 0.0, weight_to: 1.0}
```

The blended merit is

```
M(x) = Σ_configs w_cfg · Σ_modes w_k(s(x)) · M_{cfg,k}(x)
```

- A config with `merit_modes` uses only those terms; `merit_modes` **without** a
  `merit_schedule` evaluates the config's fixed `merit` instead (mode terms
  ignored).
- `s(x)` is normalised to `t ∈ [0,1]` between the anchors, and each mode's weight
  interpolates `weight_from → weight_to` along the curve: `linear`,
  `sigmoid` (`σ(t) = 1/(1+exp(−10(t−0.5)))`), or `step` (hard switch at
  `t = 0.5`). The residual carries a `√w_k` scale so `Σ r² == M` still holds.

**Metrics:**

| `metric` | `s(x)` |
|---|---|
| `merit_ratio` (default) | current merit / initial merit |
| `iteration` | DLS iteration number |
| `glass_role` | glass-role residual magnitude summed over `glass_surfaces` (all configs) |
| `spot_diffraction` | weighted-average geometric spot RMS / Airy radius (`0.61·λ/NA`); ratio ≥ 1 means the spot exceeds the diffraction limit. Default anchors 3→1 switch geometric→wavefront |
| `ray_validity` | minimum relaxed beam clearance over every config and field, measured against each surface's `beam_clearance` `target` when declared (else 0.5 mm) and clamped to [0,1]; 0 = a clear aperture clips (or a surface is unreached), 1 = every measured aperture meets its target. Stop and image surface excluded. Also the minimum of each field's physical surviving-grid fraction (hex, the `chief`/`zoom` grid), and a config that declares no `beam_clearance` term keeps its fixed merit instead of gating (the all-clear-aperture fallback applies only when no config declares one) |
| `phase` (escape only) | escape cycle phase: 0 = escape, 0.5 = glass, 1 = clean |

`spot_diffraction`'s aggregation is `mean` (default) or `max` (worst field). The
weights and metric are recomputed once per iteration and **frozen**, and are
reported as `opt_results.active_mode` / `mode_weights` / `mode_changes` and as
JSONL `{"event":"weights"}` records.

A mode may also carry `back_focus_type: paraxial|spot|wavefront`: when that mode
is dominant (its weight reaches `back_focus_solve.schedule.dominant_threshold`,
default 0.5) the hard back-focus solve switches to that type (hard switch, frozen
per iteration). See
[optimize.md](optimize.md#back-focus-solve-optimizationback_focus_solve) and
[methods/merit-functions.md](methods/merit-functions.md) §5.

---

## 6. Degenerate penalties

A merit term that cannot be evaluated — a pupil grid with no valid rays, or a
wavefront fit that fails even on the retry pupil — returns a **bounded
penalty** instead of the legacy `1e6` sentinel (which fed `weight·1e12` into the
merit and stalled the line search):

```yaml
optimization:
  degenerate:
    spot_value: 0.1          # mm; spot_rms*, spot_ee_radius, spot_flatness, spot_astigmatism
    opd_value: 1.0e-2        # mm; opd_rms
    wavefront_value: 1.0e-2  # mm; wavefront_* kinds
```

All values default (0.1 / 0.01 / 0.01 mm); non-positive values keep the default.
The fallbacks are sized to exceed a realistic residual, so a failed evaluation is
never cheaper than a real measurement. The contribution is `weight·value²`, so it
pushes the solver away from the degenerate region without exploding the merit.
Successful terms are unaffected.

---

## 7. Constraint catalog

Constraints are enforced by the solver, not summed into the objective the way a
merit term is; the constraint residual is `√weight · error`, and the error is
defined per kind.

### 7.1 Constraint kinds

| Kind | Error `c` | Fields used |
|---|---|---|
| `equality` | `value − target` | `target` |
| `inequality_upper` | `max(0, value − upper)` | `upper` |
| `inequality_lower` | `max(0, lower − value)` | `lower` |
| `band` | `lower − value` if below, `value − upper` if above, else 0 | `lower`, `upper` |
| `fuzzy` | `max(0, \|value − target\| − band_width) / softness` | `target`, `band_width`, `softness` |

Multiple `equality` constraints are supported. An unreachable equality target is
reported with a warning rather than freezing the solve.

### 7.2 Constraint measures

| `measure` | Value | Uses |
|---|---|---|
| `image_height` | Chief-ray image-plane Y for the field | `field`, `wavelength` |
| `incident_angle` | Chief-ray incidence angle (deg) on the surface | `surface`, `field` |
| `thickness` | The surface's axial thickness | `surface` |
| `efl` | Signed paraxial EFL | – |
| `focal_length` | `\|EFL\|` (unsigned) | – |
| `system_length` | Sum of every surface thickness | – |
| `back_focal_length` | Paraxial back focal distance: last surface vertex to the paraxial focus (independent of the image-plane position) | `wavelength` |
| `surface_range` | Axial vertex-to-vertex distance from `surface` to `back_surface`: the partial thickness sum over the range | `surface`, `back_surface` |
| `entrance_pupil_diameter` | Paraxial EPD of the stop; for a stop-free document without a prepared pupil, the constraint falls back to `2×` the smallest fixed aperture radius (the unified derived-pupil predicate is still a target) | – |
| `edge_thickness` | Center thickness + back sagitta − front sagitta at `min(diameter)/2` | `surface`, `back_surface` |
| `diameter` | The surface's diameter | `surface` |
| `f_number` | Image-space F/# (infinite conjugate), fallback `EFL/EPD` | – |
| `beam_clearance` | `surfaceRadius − max beam extent` at the surface for the field | `surface`, `field` |
| `vignetting_factor` | Surviving fraction of the full prescribed pupil grid (hex lattice, no declared ellipse, margin 1.0 — the same number `zoom` reports) | `field` |
| `beam_diameter` | `2 × max beam extent` at the surface | `surface`, `field` |
| `rim_gap` | Axial air clearance between two adjacent surfaces at the shared rim: `thickness + sag(back) − sag(front)` at `min(diameter)/2` | `surface`, `back_surface` |
| `chief_image_height` | Radial image height (mm) of the stop-centre chief ray at the image plane (soft virtual height when blocked) | `field`, `wavelength` |
| `chief_ray_margin` | Worst signed soft margin of the stop-centre chief ray (mm aperture/miss, rad TIR; positive passes; linear outside the soft width) | `field`, `wavelength` |
| `chief_ray_progress` | Soft cumulative progress of the stop-centre chief ray (0..1; 1 when every condition passes) | `field`, `wavelength` |

The three chief-ray measures share one stop-centre **physical** soft trace
(constraints never inherit the merit search relaxation) and are the constraint
twin of the `image_height_target` merit kind: for example

```yaml
constraints:
  - {id: imh, kind: equality, measure: chief_image_height, field: 2, target: 16.0, weight: 1000, active: true}
  - {id: chief_alive, kind: inequality_lower, measure: chief_ray_margin, field: 2, lower: 0, weight: 1000, active: true}
```

`chief_ray_margin` (rather than `chief_ray_progress`) is the primary passing
measure because its deficit stays linear beyond the soft transition width,
where the smoothstep progress and `image_height_target`'s soft height weight
would saturate.

For `edge_thickness`, `back_surface` may be omitted; the rear surface then
defaults to the next surface in system order (the surface the front's thickness
is measured to). `seed` and `zoom` share one implementation of it
(`constraint.EdgeThickness`): one entry per piece of glass, measured at the
element's own clear-aperture rim, with the front surface naming it — so the number
a seed reports (`min_edge_thickness`) is the one `zoom` reports for the saved
document.

`rim_gap` is the **mechanical air gap between two elements** and takes the same
default rear surface. A materialized plane stop inside the gap is not a
mechanical surface: the default rear surface looks past it and the measure adds
its thickness, so the clearance is the element-to-element gap, not the piece on
one side of the iris. It differs from `edge_thickness` (inside one element) and
from the vertex thickness: with strongly curved surfaces the rims meet long
before the vertices do, which is what makes a varifocal whose positions share
one element (and therefore one clear aperture, the widest beam any position
needs) unbuildable. The radius is clamped to each surface's own edge (`|R|`): a
surface whose curvature radius is smaller than the rim cannot reach it, and the
hemisphere is the conservative sag. A pair with one undeclared diameter uses the
other one; with neither declared the measure is 0. The usual constraint is
`{kind: inequality_lower, measure: rim_gap, surface: i, lower: 0.2}` on every
internal air gap of every position.

`beam_clearance` and `beam_diameter` measure the same envelope the optimizer's
beam-clipping warning does (a dense grid of the field's prescribed pupil, with
the computed-aperture check disabled and the fixed apertures and stop
kept closed), and declaring either one suppresses that warning:
the config is already managing the clearance, and the constraint reporting names
the violation. A surface the trace never reached has no envelope;
`beam_clearance` then reports a negative value (a violation) instead of the
surface's radius, so a dead field cannot satisfy a clearance requirement by
having no rays. On the stop of an `aperture_stop` document both measures are
derived from the beam (the stop's clear diameter is re-solved each iteration),
so the optimizer warns about such a target; on a fit-managed surface the
`computed_diameter` report is ignored and the measures see the declared
hardware.

All three beam measures launch the **prepared** pupil: the stop's paraxial
image, the stated plane and diameter, or the derived entrance pupil for a
stop-free document.
`vignetting_factor` is `dls.PrescribedSurvival`: the hex lattice `chief` /
`zoom` report, margin 1.0 and no declared ellipse. An empty stop argument used
to select the old stop-free cap and a polar grid under-sampled the pupil rim,
so a constraint and the delivered-design check described different beams on the
same lens (`vignetting_factor` read 0.29 where
`zoom` reported 0.18 for the wide field), and a `grid_margin` > 1.0
inflated the denominator further. They are evaluated on the optimizer's
current apertures: the declared diameters, with a fit surface's computed report
ignored (only `max_diameter` caps), so the fraction describes the beam the
merit actually traces.

`system_length` sums every thickness, so it pins the whole track — the image
plane measured from surface 1 — but cannot express a single group's position.
`surface_range` is that partial sum: the sum of the surfaces from `surface` up
to (but not including) `back_surface`, i.e. the axial distance between their
vertices. It is the measure a cam or a zoom position uses to hold a group
(`surface: 6, back_surface: 9` holds the gap from surface 6 to surface 9). With
`surface` at the first surface and `back_surface` at the image plane it equals
`system_length`. Both endpoints are required; an unknown surface, or a
`back_surface` that precedes `surface`, measures 0.

```yaml
optimization:
  constraints:
    - {id: efl_lock, kind: equality, measure: efl, target: 50.0, weight: 1000, active: true}
    - {id: edge3, kind: inequality_lower, measure: edge_thickness,
       surface: 3, back_surface: 4, lower: 1.0, weight: 100, active: true}
    - {id: track, kind: inequality_upper, measure: system_length, upper: 120.0,
       weight: 50, active: true}
    - {id: bfd, kind: band, measure: thickness, surface: 9,
       lower: 8.0, upper: 10.0, weight: 1000, active: true}
```

---

## 8. Constraint enforcement

### 8.1 Weighted residual and augmented Lagrangian

Each constraint contributes the augmented-Lagrangian penalty

```
p_j = λ_j · c_j + ½ · μ_j · c_j²
```

with `λ_j` the Lagrange multiplier and `μ_j` the per-constraint penalty weight,
and an equivalent augmented residual

```
r_aug = √(μ_j/2) · (c_j + λ_j/μ_j),   c_j = √weight · error
```

whose square reproduces the penalty gradient, so constraints append to the same
least-squares system as the merit terms. On an accepted step
`λ_j ← λ_j + μ_j·c_j`, and `μ_j` grows ×10 while a violation persists, up to
`optimization.mu_con_max` (default 100). An infeasible constraint can therefore
be relaxed rather than freezing the solve.

### 8.2 Region Active Method

When `optimization.region_active.enabled: true`, only a dynamically-selected
**active subset** of inequality constraints contributes to the penalty; equality
constraints are always active. Activation/deactivation uses hysteresis
(`violation > eps_activate` activates; `violation < eps_deactivate` and small
`|λ|` deactivates; defaults `1e-3` / `1e-4` mm) to prevent chattering, and only
active constraints have their multipliers updated
(`λ ← max(0, λ + alpha·g)`, capped at `max_lambda`). See
[methods/region-active.md](methods/region-active.md).

### 8.3 Reporting

The final state is checked and reported as `opt_results.constraint_violations[]`
for active constraints whose weighted residual magnitude exceeds the tolerance,
and as `opt_results.constraint_measurements[]` (the reached value of every active
constraint). `list merit` resolves constraints the same way the optimizer does:
per-config constraints when present, else `optimization.constraints` (marked
`inherited from optimization`).

---

## 9. Quick reference

### 9.1 Merit kinds

| Kind | Effect | Key params | Value |
|---|---|---|---|
| `spot_rms` | minimize RMS spot | `field`, `target` | RMS radius |
| `spot_rms_t` / `_s` | shape coma/astigmatism | `field`, `target` | tangential / sagittal RMS |
| `spot_rms_worst` | attack worst axis | `field`, `target` | `max(RMS_T, RMS_S)` |
| `spot_rms_weighted` | energy-weighted RMS | `field`, `target` | flux-weighted RMS |
| `spot_ee_radius` | tail-insensitive spot | `field`, `fraction` | EE radius |
| `soft_spot_rms` | smooth spot for the aberrated early stage; reduces to plain `spot_rms` when all rays pass | `field`, `soft_aperture`, `progress_weight` | equal-weight soft increment + vanishing progress penalty (mm) |
| `spot_flatness` | field curvature as a spot | `field` | `δz − mean(δz)` over `config.fields` (mm) |
| `spot_astigmatism` | astigmatism as a spot | `field`, `target` | traceless-symmetric focal deviation (mm) |
| `field_alive` | keep fields alive | `field`, `target`=threshold | bounded deficit |
| `pupil_fill` | defeat pupil clipping | `field` | `(1−ratio)/ratio` |
| `opd_rms` | minimize OPD | `field` | RMS OPL deviation |
| `wavefront_defocus` / `_astigmatism` / `_tilt` | drive a low-order aberration | `field`, `target` | paraboloid magnitude |
| `wavefront_rms_residual` | minimize high-order residual | `field` | fit residual RMS |
| `wavefront_sphere_rms` / `_pv` | drive Strehl directly | `field`, `target` | reference-sphere residual |
| `wavefront_x2`…`constant` | drive a raw coefficient | `field`, `target` | paraboloid `a…f` |
| `distortion_pct` | minimize distortion | `field`, `target` | percent distortion |
| `lateral_color` / `longitudinal_color` | achromatize | `wavelength`, `comparison_wavelength` | height / EFL difference |
| `axial_color` | achromatize the back focal distance | `wavelength`, `comparison_wavelength` | BFL difference |
| `secondary_spectrum` | suppress the residual after F–C | `wavelength`, `comparison_wavelength`, `wavelength_set` | max deviation from the F–C line |
| `polychromatic_spot_rms` / `_ee_radius` | white imaging | `wavelength_set`, `fraction` | common-centroid white RMS / EE |
| `polychromatic_strehl` / `_mtf_sag` / `_mtf_tan` | white diffraction | `wavelength_set`, `frequency`, `target` | white Strehl / MTF (one Huygens PSF) |
| `seidel_*` | control third-order term | `field` | Seidel coefficient |
| `glass_role` | pick correct glass | `surface_set[0]` | signed vd/nd residual |
| `focal_length` | target EFL | `target` | EFL (mm) |
| `pupil_position` / `_diameter` | pin the pupil | `field`, `target` | Z / EPD (mm) |
| `vignetting` | bound vignetting | `field`, `surface_set[0]` | vignetted fraction |
| `clear_aperture` | size a surface | `field`, `surface_set[0]` | beam-envelope diameter |
| `beam_clearance` | keep the beam off the clear aperture | `field`, `surface_set[0]`, `target` | clearance (mm), hinged at `target` |
| `cumulant_mtf_sag` / `_tan` | raise MTF smoothly from large aberration | `frequency`, `target` | log-space second-cumulant hinge |
| `geometric_mtf_sag` / `_tan` | raise MTF | `frequency`, `target` | MTF (hinge) |
| `wavefront_shift_sag` / `_tan` | raise MTF at ν (not defocus) | `frequency` | Var(δW) over the pupil shear |
| `wavefront_pair_phase` | broad wavefront quality (inert in the DLS path) | `wavelength` | Σ(Δφ)² |
| `diffraction_mtf_sag` / `_tan` | gate-exact MTF | `frequency`, `target` | Huygens MTF (hinge) |

### 9.2 Constraint kinds

| Kind | Error |
|---|---|
| `equality` | `value − target` |
| `inequality_upper` | `max(0, value − upper)` |
| `inequality_lower` | `max(0, lower − value)` |
| `band` | distance outside `[lower, upper]` |
| `fuzzy` | `max(0, \|value − target\| − band_width)/softness` |

### 9.3 Constraint measures

`image_height`, `incident_angle`, `thickness`, `efl`, `focal_length`,
`system_length`, `surface_range`, `entrance_pupil_diameter`, `edge_thickness`,
`diameter`, `f_number`, `beam_clearance`, `vignetting_factor`,
`beam_diameter`.

---

## 10. References

- [optimize.md](optimize.md) — the `optimize` command, variables, and YAML.
- [methods/merit-functions.md](methods/merit-functions.md) — merit-term methods
  and the worked `glass_role` example.
- [methods/dls-optimization.md](methods/dls-optimization.md) — DLS solver,
  Jacobian, augmented-Lagrangian constraints, damping.
- [methods/region-active.md](methods/region-active.md) — Okudaira Region Active
  Method for inequality constraints.
- [contrast.md](contrast.md) — geometric MTF, wavefront shift, wavefront pair,
  and diffraction MTF derivations.
- [escape.md](escape.md) / [pso.md](pso.md) — the global optimizers that reuse
  the same merit and constraint machinery.
