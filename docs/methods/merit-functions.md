# Merit functions

The optimizer minimizes a scalar **merit function** assembled from merit terms,
each weighted and summed. This document lists the term kinds, how each is
evaluated, and how weights combine across fields, wavelengths and configs.

## 1. Assembly

In multi-config mode each config contributes its own merit. The total merit is

```
M = Σ_configs  w_cfg · M_cfg
```

and within a config

```
M_cfg = Σ_terms  w_mode · a_i · w_term · w_field · w_wavelength · r_i²
```

where `r_i = (value_i − target_i) / scale_i` is the per-term residual
(including `merit_normalization` and the per-term `scale:`), `w_mode` is the
active merit-schedule mode weight (1 without a schedule), and `a_i` is the
automatic weight factor (`a_i = 1` when `optimization.merit_auto_weighting` is
off, the term is fixed, or no factor applies; see §6). Weighting lets the
designer balance fields, wavelengths and configs (zoom positions).

## 2. Term kinds

Contrast/MTF merit kinds (`geometric_mtf_*`, `cumulant_mtf_*`,
`wavefront_shift_*`, `wavefront_pair_phase`, `diffraction_mtf_*`) are
documented in [contrast-mtf.md](contrast-mtf.md); the catalog entry is in
[`../merit-and-constraints.md`](../merit-and-constraints.md).

| Kind | Residual |
|---|---|---|
| `spot_rms` | RMS radial spot size on the reference surface (see below) |
| `spot_rms_t` / `spot_rms_s` / `spot_rms_worst` | flux-weighted tangential / sagittal spot RMS and their maximum (see below) |
| `spot_rms_weighted` | flux-weighted (pupil-cell-area × intensity) RMS spot size |
| `spot_ee_radius` | encircled-energy radius (EE fraction via `fraction`, default 0.8) |
| `soft_spot_rms` | smooth margin-aware equal-weight spot RMS plus a vanishing `progress_weight·(1 − ρ̄)` term; equals plain `spot_rms` when all rays pass (mm); soft_aperture/progress_weight default 0.05 |
| `spot_flatness` | equivalent focus shift `δz` (mm) minus the mean over `config.fields` at that wavelength — the field-curvature **spread** (see below) |
| `spot_astigmatism` | astigmatic focal deviation (mm) from the same linear spot fit, target 0 |
| `opd_rms` | RMS optical path difference across the pupil grid |
| `field_alive` | bounded pupil-aliveness deficit `max(0, threshold − valid/total)`; `target` is the **threshold** only (default 0.3) — the residual is the plain deficit |
| `pupil_fill` | unbounded pupil-fill deficit `(1 − ratio)/ratio` (capped at 999), so partial clipping cannot be traded against a smaller survivor-only residual |
| `image_height_target` | stop-centre chief-ray recovery: `hypot(h_virtual − target, max(0, −m_min))` (mm), with the paraxial field angle `atan(H/|EFL|)` for `image_height_mode: paraxial`; `target` is the requested real image height |
| `distortion_pct` | percent distortion |
| `lateral_color` | lateral colour |
| `longitudinal_color` | longitudinal colour |
| `seidel_spherical` / `seidel_coma` / `seidel_astigmatism` / `seidel_distortion` | third-order Seidel coefficients |
| `wavefront_defocus` / `wavefront_astigmatism` / `wavefront_tilt` / `wavefront_rms_residual` | derived low-order paraboloid-fit magnitudes |
| `wavefront_sphere_rms` / `wavefront_sphere_pv` | reference-sphere residual RMS / PV (piston+tilt+defocus removed, astigmatism retained — the psf `rms_opd` / Strehl determinant) |
| `wavefront_x2` / `wavefront_y2` / `wavefront_xy` / `wavefront_x` / `wavefront_y` / `wavefront_constant` | raw paraboloid-fit coefficients |

### spot_rms

A field/wavelength grid of rays is traced and the intensity-weighted spot RMS
radius about the centroid is computed (see
[chief-rays-and-spot.md](chief-rays-and-spot.md), §5). The grid density follows
`optimization.num_rays`, and the pupil is scaled by
`optimization.grid_margin` (clamped ≥ 1). Polychromatic spot RMS uses the
per-wavelength grid re-trace. The contribution is `(value − target)²`, so
`target: 0` (the default) minimises the spot size and a non-zero target drives
the spot to that value.

### Off-axis spot kinds (spot_rms_t / _s / _worst / spot_rms_weighted / spot_ee_radius)

Plain `spot_rms` measures a rotationally symmetric, uniformly-weighted RMS about
the centroid, which limits off-axis-field optimisation: it cannot tell coma
(a tangential flare) from astigmatism from field curvature, is dominated by a
sparse comatic tail, and ignores vignetting / reflection-loss energy weighting.
The five off-axis kinds reuse the same pupil grid but weight and decompose it:

- **Flux weighting.** Each grid ray carries `area` (its polar pupil cell area,
  ∝ radius — the entrance-pupil flux it represents) and `intensity` (mean
  transmitted s/p intensity, Fresnel/TMM reflection losses). The weight is
  `area × intensity`, falling back to area, then to equal weight, for grids
  without the data. This mirrors the chief path's intensity-weighted centroid
  and measures vignetted, asymmetric off-axis pupils correctly.
- `spot_rms_t` / `spot_rms_s` — the flux-weighted RMS of the spot deviation
  decomposed into the tangential direction (the field's image-plane azimuth,
  from `fields[].direction`, default the Y axis) and the perpendicular sagittal
  direction. A comatic spot has RMS_T ≫ RMS_S; astigmatism separates the two
  even at the circle of least confusion.
- `spot_rms_worst` — `max(RMS_T, RMS_S)`, attacking the dominant axis directly.
- `spot_rms_weighted` — the flux-weighted RMS about the flux-weighted centroid.
- `spot_ee_radius` — the radius about the flux-weighted centroid enclosing the
  `fraction` of the total flux (default 0.8 = EE80, set via the term's
  `fraction` YAML field). Insensitive to a sparse tail, so it correlates with
  MTF better than RMS for off-axis fields.

All grid-based kinds contribute `(value − target)²`, so `target: 0` minimises
them and a non-zero target drives them to that value — except `field_alive`,
whose `target` is an aliveness threshold and whose residual target is always 0
(see [field_alive / pupil_fill](#field_alive--pupil_fill)).

### Smooth spot kind (`soft_spot_rms`)

`soft_spot_rms` is the continuous counterpart used while aberrations are still
large; the hard `spot_rms*` kinds are unchanged. It uses the same equal-weight
spot statistic as plain `spot_rms` (not the flux-weighted off-axis kinds), so
once every ray passes it returns exactly the `spot_rms` value and the
progress penalty is zero; the two only differ smoothly around actual failures.
Its grid is traced in soft mode, where every failure is recorded as a signed
margin instead of dropping the ray: aperture clearance (mm), TIR clearance
(rad), and an approximate miss clearance (base-sphere radial gap, with the ray
continued on the vertex tangent plane). Each margin
maps through a C¹ ramp of width `w = soft_aperture`:

- Clear aperture (continued path continuous): failure-side ramp
  `s(m)=1` for `m≥0`, `0` for `m≤−w`, `3u²−2u³` with `u=(m+w)/w` between.
  Passing rays keep full weight even near the edge.
- TIR and missed surface (continued path jumps): two-sided ramp `s(m)=0` for
  `m≤0`, `1` for `m≥w`, `3u²−2u³` with `u=m/w` between; well-corrected designs
  keep these margins far above `w`.

The per-surface factors multiply into the ray survival `S_i`, and the cumulative
product over non-object surfaces averaged over `K` surfaces gives the progress
`ρ_i ∈ [0,1]`:

```
S_{i,k} = Π_{j≤k} s_j,   ρ_i = (1/K) Σ_k S_{i,k}
w_i' = S_i                      (equal weight per ray)
x̄    = Σ w_i' x_i / (W_s + ε_w)
r_s  = sqrt(Σ w_i' |x_i − x̄|² / (W_s + ε_w))   (C¹-regularised only near zero)
ρ̄   = (1/N) Σ ρ_i
value = r_s + progress_weight · (1 − ρ̄)     (mm)
```

where `N` is the number of grid points. When all rays pass aperture/glass with
non-negative clearance and TIR/miss margins `≥ w`, `S_i=1` and `ρ_i=1`, so
`value == r_s == spot_rms` exactly. A ray failing at surface `m` keeps progress
`(m−1)/K`, so changing the first failing surface is continuous; when the entire
pupil fails, `r_s → 0` but the progress penalty remains (`progress_weight` at
`ρ̄=0`), defeating the "clip the pupil to shrink the spot" incentive.
`progress_weight: 0` leaves only `r_s`. The two parameters default to 0.05 mm
(TIR uses the numeric value as radians for its angular margin) and are tuned
manually; the kind is CPU-only (no GPU soft-margin kernel) and reuses the
frozen-pupil grid contract and Airy normalization.

### spot-slope kinds (spot_flatness / spot_astigmatism)

These two reuse the same pupil grid but fit the spot's **linear displacement
field** instead of its size: a flux-weighted (cell area × transmitted intensity)
least-squares fit of `d(ρ) = A·ρ + t`, where `d` is the ray's image-plane
intersection relative to the flux-weighted centroid and `ρ` its entrance-pupil
coordinate in mm. The intercept is estimated and removed (so a chief-ray offset
leaks into neither), and the antisymmetric part of `A` (image rotation) is
excluded, leaving

```
Defocus = trace(A)/2                              isotropic part
Astig   = hypot((A11−A22)/2, (A12+A21)/2)         traceless symmetric part
```

Both are converted to an equivalent longitudinal focus shift with the paraxial
focus scale `B = R_marginal/NA′ ≡ |EFL|`: a plane displaced by `dz` moves a
pupil ray at height `ρ` by `dz·ρ·NA′/R`, hence `δz = Defocus·B`, and the two
astigmatic line foci sit at `±Astig·B`. The conversion is exact for an
aberration-free bundle; on an uncorrected field the tangential and sagittal
bundles converge at different rates, biasing each field's `δz` by roughly
`astig/B`.

- **`spot_flatness`** subtracts the field-weighted mean of `δz` over
  `config.fields` at the term's wavelength, so the term measures the **spread
  across fields** (the field curvature) and leaves the common defocus to
  `back_focus_solve` / the `focus analysis psf --planes file,all` gate. A config with no
  declared fields has no curvature to measure and evaluates to 0.
- **`spot_astigmatism`** is the absolute traceless-symmetric magnitude
  (residual target 0; focal separation = 2× the reported value). Being
  traceless, it is invariant under a shift of the delivered image plane.

Both contribute `(value − target)²` like the other grid kinds. A fit that
degenerates (fewer than four accepted rays, zero total weight, a
one-dimensional surviving pupil) reports the bounded spot penalty. The
`optimize` result carries `opt_results.spot_flatness[]` (per config/field/
wavelength: `defocus_mm`, `flatness_mm`, `astig_mm`, `residual_mm`, `rays`,
`ok`) — `defocus_mm` is the *unsubtracted* `δz`, so the absolute plane offset
stays visible next to the penalised spread.

### opd_rms

The same pupil grid is traced and each ray's **optical path length** (OPL) is
recorded. The residual is the RMS of `OPL − ⟨OPL⟩` over the accepted rays, i.e.
the wavefront error expressed as an optical path difference:

```
OPD_RMS = √( (1/N) Σ (OPLᵢ − OPL̄)² )
```

This is a convenient aberration measure that does not require a chosen
reference sphere.

### field_alive / pupil_fill

Both consume the same pupil-grid trace and measure how much of the field's
pupil survives (the fraction of grid rays with a valid image point):

```
field_alive = max(0, threshold − ratio)      # bounded by `threshold`
pupil_fill  = (1 − ratio) / ratio            # unbounded (capped at 999)
```

`field_alive` is a bounded aliveness guardrail (default threshold 0.3, override
with `target`). Its `target` is the **threshold only** — the residual is the
plain deficit — so a high threshold penalises any fill below it rather than
rewarding a dead field. Its residual is bounded by `threshold`, so it needs a
large weight to matter next to the spot/OPD residuals: **5000–10000** is the
working range (calibrate against `optimize --verbose`'s per-term breakdown). `pupil_fill` is its unbounded counterpart: the spot/OPD
kinds are
computed on the **surviving** rays only, so clipping the pupil shrinks their
residual and a design could otherwise trade a dead periphery for a smaller
aberration. `pupil_fill` grows without bound as the surviving fraction shrinks
(`0.5 → 1`, `0.1 → 9`, `0.03 → ~32.3`), so with a suitable weight (`~1e4–1e5`,
calibrate with `optimize --verbose`'s breakdown) partial clipping dominates any
live-field aberration. Neither kind adds a trace (they share the grid cache).

### image_height_target

`image_height_target` drives a field's stop-centre chief ray to a requested
real image height while keeping it passing:

```
value = hypot(h_virtual − H, max(0, −m_min))
```

- `H = target`; when omitted/0, an `image_height` field uses its declared
  height, while an angle-declared field uses its current paraxial image
  height (the stop-centre paraxial chief height at the image plane, `≈
  |EFL|·tan θ` at the paraxial focus) — i.e. a zero-distortion target at that
  field. Finite-conjugate object-height fields use the paraxial magnification.
- The chief ray is constructed through the stop centre and soft-traced
  (`TraceStopCentreChiefRay`). `h_virtual` is the image height on the soft
  continued path — an aperture clip does not bend that path, so clipping
  cannot erase the height error — and `m_min` is the worst signed soft margin
  (mm aperture/miss, rad TIR). The margin deficit is linear outside the
  `soft_aperture` width, so a ray far outside an aperture still has a
  recovery gradient.
- An `image_height` field carrying this term resolves its angle paraxially
  (`atan(H/|EFL|)` from the **current** paraxial EFL) without needing
  `image_height_mode: paraxial`; the term implies it. An angle field keeps its
  fixed angle. The same evaluation is exposed as the `chief_image_height` /
  `chief_ray_margin` / `chief_ray_progress` constraints. Beam survival remains
  the job of the existing throughput guards (`min_throughput_ratio`,
  `vignetting_factor`, `field_alive`, `pupil_fill`).

### wavefront paraboloid coefficients

The `wavefront_*` kinds evaluate the least-squares quadratic (paraboloid) fit

```
P(x,y) = a·x² + b·y² + c·xy + d·x + e·y + f
```

of the field's OPD sampled on the reference surface (default: the last optical
surface, overridable via `chief.reference_surface`). The OPD is referenced to
the **best-focus point** — the coherent-PSF-peak maximization along the
image-plane normal — exactly like the `analysis wavefront` command, so:
`wavefront_defocus = (a+b)/2`, `wavefront_astigmatism = √(((a−b)/2)² + (c/2)²)`,
`wavefront_tilt = √(d²+e²)`, and `wavefront_rms_residual` is the area-weighted
RMS of `OPD − P` (the high-order residual after removing
piston/tilt/defocus/astigmatism). The raw coefficients `wavefront_x2` … 
`wavefront_constant` address `a…f` directly.

Setting `target` on such a term drives the corresponding low-order aberration to
zero (or any value): e.g. `wavefront_astigmatism` with `target: 0` forces
astigmatism-free design, while `wavefront_rms_residual` minimises the residual
aberration. The values match the wavefront analysis result's `fields[].paraboloid`.

**Reference-sphere kinds.** `wavefront_sphere_rms` and `wavefront_sphere_pv`
fit the best-fit reference sphere `S(x,y) = a + b·x + c·y + d·(x²+y²)` to the
same best-focus OPD and return its residual RMS / PV. The reference sphere
removes piston + tilt + defocus only, so **astigmatism stays in the residual** —
this is the standard wavefront-aberration definition and the exact quantity
`analysis psf --best-focus` reports as `rms_opd`/`pv_opd` and the wavefront
result's `fields[].statistics.rms`/`pv`, from which the Strehl is computed. A `wavefront_sphere_rms`
term with `target: 0` therefore drives the psf-reported Strehl directly (and
balances astigmatism against high-order residual in a single term), unlike the
paraboloid kinds which drive the low-order coefficients separately.

The entrance-pupil grid follows `optimization.num_rays` and
`optimization.grid_margin`, and — like every grid term — is centred on the
config's per-iteration **frozen** pupil Z — the stop's paraxial image for an
`aperture_stop`, the stated plane, or the derived entrance pupil for a
stop-free system — so the DLS base point and its Jacobian perturbations share
one pupil. For an explicit `aperture_stop` each grid point is solved through the
front group onto the stop clear aperture (`pupil.StopGridSpec`), so the merit
grid samples the same physical iris the paraxial pupil describes. A degenerate fit (no grid, fewer than
six valid rays) returns the bounded wavefront degenerate penalty
(`optimization.degenerate.wavefront_value`, default 0.01 mm).

**Reference-surface fallback.** The wavefront fit needs a sampling surface
strictly before the image plane. A `chief.reference_surface` set to the image
plane (the conventional last surface) is rejected and falls back to the last
optical surface — the same default the `analysis wavefront` command uses —
instead of returning the penalty.

**Pupil retry.** The frozen-grid fit does not apply the fixed-surface
vignetting cut, so a strongly off-axis field whose beam clips a fixed aperture
can produce a singular paraboloid fit (e.g. the 24° field of the US2645157
triplet at an un-resolved `pupilZ`). On a failed fit the term retries once with
the pupil the wavefront analysis resolves itself (the `analysis wavefront` command's own
grid: the entrance pupil of the field's chief ray), before giving the bounded
wavefront degenerate penalty.

**Weight design (escape-demo).** The term weight must be balanced against the
measured residual, not the idealised value: with `wavefront_rms_residual` the
contribution is `weight × value²`, so a weight chosen from an optimistic
`value` can dominate the merit ~10× once the solver moves. In `escape-demo-input.yaml`
the 24° `wavefront_rms_residual` term at weight 8000 (designed for value 4.5e-5)
measured 3.9e-4 against the spot terms' ~3.5e-5 and drove the solver to
solutions with a **broken 24° pupil** (spot RMS ~1 mm); the same term at any
weight up to 1000 still degraded the 24° spot in DLS (frozen-pupil evaluation
diverging from the chief-measured spot). The 24° residual is better controlled
through its spot terms (`spot_rms_worst` / `spot_rms_weighted` /
`spot_ee_radius` raised to weight 1.0) than through the wavefront residual. The
16° `wavefront_astigmatism` term (weight 14000) is safe: a DLS re-optimisation
of the escape best lifts the 16° Strehl to ~0.62 while the 24° spot terms at
weight 0.05 hold the 24° Strehl at ~0.59, giving a monotone 0° > 16° > 24°
profile (0.99/0.62/0.59) that keeps 0° near-diffraction-limited.

### distortion_pct

```
distortion = 100 · (y_chief − y_paraxial) / y_paraxial
```

where `y_chief` is the traced chief-ray image height for the field and
`y_paraxial = EFL · tan θ` is the paraxial (perfect) height.

### lateral_color

The difference between the chief-ray image heights at two wavelengths
(`wavelength` = λ₁, `comparison_wavelength` = λ₂):

```
lateral_color = y_chief(λ₂) − y_chief(λ₁)
```

### longitudinal_color

The difference in paraxial EFL between two wavelengths
(`wavelength` = λ₁, `comparison_wavelength` = λ₂):

```
longitudinal_color = EFL(λ₂) − EFL(λ₁)
```

### glass_role

Pushes a lens element's glass toward the vd **and** nd its chromatic role in
the system requires. The role is **not** decided by the sign of the element's
power alone but by its chromatic weight relative to the neighbouring elements —
the marginal-ray-height-weighted power `w = φ·y²` (the Seidel axial-colour
weight), with φ the d-line thin-lens power and y the paraxial marginal-ray
height (`paraxial.MarginalRayHeights`). The element is identified by
`surface_set[0]` (the ID of one of its bounding glass surfaces), using the same
`paraxial.ElementPowers` grouping (a cemented doublet is one element, a mirror
a single surface).

**Classification.** `paraxial.GlassRoles` computes one `ElementRole` per element
in system order: a refractive element is two consecutive non-air surfaces (a
cemented doublet counts as one element, its power and marginal height shared),
a mirror a single surface; a trailing lone glass surface (no exit surface) is
dropped, exactly like `paraxial.ElementPowers`. The classification proceeds as:

```
for each element e with chromatic weight w_e = φ_e·y_e²:
    W_opp   = Σ |w| over adjacent elements of the opposite sign of w_e
              (0 when there is no such partner)
    role    = "neutral"       if |w_e| ≈ 0 (|w_e| < 0.05·(|w_e|+W_opp))
                                or W_opp == 0            → vd* = 45
              "dominant"      if |w_e| > W_opp           → vd* = 60
              "compensating"  otherwise                  → vd* =
                                clamp(60·|w_e|/W_opp, 20, 60)
```

An element may have several opposite-sign neighbours (a Cooke-triplet middle
element pairs with both outer elements) — `W_opp` then sums them, so the
compensating target follows the *couple* achromatism `w_c/V_c + w_f/V_f = 0`,
i.e. `V_f = V_c·|w_f|/|w_c|`, rather than a fixed band. The "dominant" member
is the couple's **crown** (power-bearer, target `vd* = 60`), the
"compensating" member its **flint** (chromatic corrector, target scaled by the
actual power balance). Because the rule is sign-free, a positive-power element
can be steered to a **positive flint** (a weak positive next to a strong
negative partner — the double-Gauss rear group) and a negative-power element to
a **negative crown** (a negative relay/Barlow group whose negative member
dominates); both are unrepresentable under the old sign-based
`45 + 16·tanh(φ)` rule.

**nd target.** Keeps the glass on a real trajectory:

```
nd* = clamp(nd_line(vd*) + boost, 1.4, 2.0)
nd_line(vd) = 1.635 − 0.0025·(vd − 50)     ("normal glass line")
boost        = +0.04                       for w_e > 0 (positive-power elements)
```

The boost steers a high-nd crown (which flattens the Petzval sum and reduces the
surface bending). Physical reality of the (nd, vd) point is additionally
enforced by the `optimization.glass_hull` penalty.

**Combined residual.** The term contributes a single **signed magnitude**
residual that maps the vd and nd deviations into one least-squares value:

```
residual = sign(dv + dn) · √(dv² + dn²),   with
dv = vd_actual − vd*                       (Abbe-number units)
dn = K·(nd_actual − nd*),  K = 60          (nd error scaled to Abbe-number span)
```

Since `residual² = (vd_actual − vd*)² + K²·(nd_actual − nd*)²` exactly, the
least-squares identity `Σ residual² == merit` holds and the term is a valid
weighted penalty on both glass parameters at once. The sign (of `dv + dn`,
i.e. the net deviation) is what makes the finite-difference Jacobian point in a
consistent direction — near the optimum the magnitude residual is a valid
parameterisation of `½·∇q` with `q = dv² + dn²`, so `Jᵀr ∝ ∇merit` up to the
solver's step scale. With a bare signed vd-only residual, an element on target
for vd but far off for nd would contribute ~0; the combined residual keeps the
nd error visible.

`vd_actual`/`nd_actual` are the `surface_set[0]` material resolved through the
in-flight glass catalog when keyed, inline for model glasses (`surface_set[0]`
is required; the term contributes 0 when absent).

**Frozen per iteration.** The role classification depends on the current powers
and marginal heights (both move with the nd variables), so `Optimizer.
UpdatePupils` recomputes it at the top of every DLS iteration and freezes the
per-config, per-surface `ElementRole` map (`Optimizer.roleTargets`) for the
base-point and Jacobian residual evaluations — the same frozen-per-iteration
convention as the pupil, keeping the derivative consistent. The
`glass_role` schedule metric (§5) reads the same frozen map, so the blend weight
and the residuals always agree within one iteration. Evaluations outside the
solver (a nil frozen map) fall back to a fresh classification of the current
surfaces.

**Worked example (US2645157 Cooke triplet).** Marginal-ray heights at the stop
suppress the middle element's bare power, so the classification inverts the
naive sign-based assignment:

| element | surfaces | φ | y | w = φ·y² | W_opp | role | vd* | nd* |
|---|---|---|---|---|---|---|---|---|
| front | 1,2 | +0.0647 | 1.000 | +0.0647 | 0.0700 | compensating | 55.5 | 1.661 |
| middle | 3,4 | −0.1117 | 0.791 | −0.0700 | 0.1174 | compensating | 35.8 | 1.671 |
| rear | 6,7 | +0.0741 | 0.843 | +0.0526 | 0.0700 | compensating | 45.1 | 1.687 |

The middle element has the largest bare `|φ|` yet — because it sits near the
stop where `y` is small — its chromatic weight `|w| = 0.0700` is *below* the
combined `W_opp = 0.0647 + 0.0526 = 0.1174` of its two positive neighbours, so
it is the couple's **flint** with the lowest vd target (35.8), exactly the real
SF12 flint of the design. Both outer elements are compensating too (their
single opposite-sign partner, the middle element, outweighs each of them),
giving vd targets 55.5 and 45.1 — the crown-side SK18 pair. The nd targets
land on the normal-glass line (middle, no boost: `1.635 + 0.0025·14.2 =
1.671`) and line+boost for the positive elements. This is the "frequency
dependent" case the old `tanh(φ)` rule got wrong: it read only `sign(φ)` and
forced the middle element crown-side (vd → 60) even though it is the flint.

**Weight calibration.** The residual is in Abbe-number units, so `residual²` is
of order a few hundred for a swapped element, versus ~1e-2 for the colour terms
and ~1e-4 for the spot terms. A weight around 1e-4…1e-3 therefore balances the
term against the spot terms; combined with the colour-only `color_first` mode of
a merit schedule (§5) it drives the glass directly while the imaging merit is
still unconverged.

### Seidel coefficients

Third-order (Seidel) aberration coefficients computed for a field and
wavelength (see `internal/paraxial/seidel.go`). Each kind targets one
coefficient (spherical, coma, astigmatism, distortion).

## 3. Constraints

Constraints are *not* merit terms: they are enforced by the DLS solver through
an augmented-Lagrangian penalty (see
[dls-optimization.md](dls-optimization.md), §5). The solver adds
`λ·c + ½μ·c²` per constraint residual `c`, so a constraint pushes the solution
toward `c = 0` while the penalty weight is managed automatically. Constraint
kinds: `equality`, `inequality_upper`, `inequality_lower`, `band`, `fuzzy`.

## 4. Notes

- An evaluation that degenerates (all rays missing, division by zero) returns a
  bounded penalty (`optimization.degenerate`, defaults 0.1 / 0.01 / 0.01 mm)
  large enough to exceed a realistic residual, so the solver is pushed away
  rather than misled — and a failed fit is never cheaper than a real one.
- `distortion`/`colour`/`seidel` terms are evaluated from chief-ray / paraxial
  traces rather than a full grid, so they are cheap.
- The `breakdown` event in `optimize --log`/`--verbose` JSONL output lists the
  per-term residual values, which helps find which term dominates the merit.

## 5. Smooth merit blending (`optimization.merit_schedule`)

By default the merit is a fixed weighted sum. `optimization.merit_schedule`
replaces it with a **blend of named merit modes** whose weights depend
continuously on the current evaluation state — e.g. run a colour-only merit
while the imaging merit is still unconverged (so the glass alone fixes chromatic
aberration), then ramp the imaging terms in. `curve: step` reduces the blend to
a hard mode switch, so the same machinery covers both styles.

Each config declares its modes as `merit_modes` (a list of `{name, terms}`);
the schedule assigns every mode a weight that is a monotone function of a scalar
state metric `s(x)`:

```
merit(x) = Σ_configs  w_cfg · Σ_modes  w_k(s(x)) · M_{cfg,k}(x)
```

where `M_{cfg,k}` is the config's merit built from that mode's terms. A config
without `merit_modes` keeps its ordinary `merit` terms, always active at full
weight. `merit_modes` **without** a `merit_schedule` has no weights to blend
with: the config's fixed `merit` is evaluated instead (empty when undefined),
the mode terms are ignored, and the objective stays 0 — a run then chases the
constraints only. A schedule is required for the modes to run. The residual
vector carries each term scaled by `√w_k`, so
`Σ residual² == merit` exactly — the same least-squares identity the fixed
merit uses.

### Metrics

`s(x)` is evaluated at the current variable state:

| `metric` | value |
|---|---|
| `merit_ratio` (default) | `EvaluateMerit(x) / initialMerit` |
| `iteration` | the DLS iteration number |
| `glass_role` | Σ over `glass_surfaces` of the glass-role residual magnitude (the §2 term, aggregated over every config) |
| `spot_diffraction` | weighted-average geometric spot RMS / Airy radius (`0.61·λ/NA`). Measures how many Airy radii the geometric spot spans. Ratio ≥ 1 means the geometric spot exceeds the diffraction-limited Airy disk. Per-config image-space NA from `paraxial.Compute`. Field-weighted mean (default) or max via `metric_aggregation`. When no valid grid data is available, falls back to a large ratio (1e3) so geometric mode stays active. Default anchors: `anchor_from: 3` / `anchor_to: 1` (switch from geometric to wavefront when the average ratio drops from ≥3 to ≤1). |

### Weight curve

The metric is normalised to `t ∈ [0,1]` between the schedule anchors,
`t = clamp((s − anchor_from)/(anchor_to − anchor_from), 0, 1)` (t = 0.5 when the
anchors coincide), then each mode's weight is interpolated:

| `curve` | weight of mode k |
|---|---|
| `linear` (default) | `weight_from + (weight_to − weight_from)·t` |
| `sigmoid` | `weight_from + (weight_to − weight_from)·σ(t)`, `σ(t) = 1/(1+exp(−10(t−0.5)))` |
| `step` | `weight_from` when `t < 0.5`, else `weight_to` |

A two-mode schedule `color_first {weight_from: 1, weight_to: 0}` /
`full {weight_from: 0, weight_to: 1}` over `merit_ratio` therefore runs the
colour-only merit while the objective is large and blends to the full merit as
it improves.

### `spot_diffraction` — geometric vs wavefront switching

The `spot_diffraction` metric drives a two-stage optimization strategy:
start with a geometric merit (e.g. `spot_rms`) while aberrations dominate,
then switch to a wavefront/diffraction merit (e.g. `wavefront_sphere_rms` /
`opd_rms`) once the system approaches the diffraction limit.

The metric evaluates:

```
s(x) = (weighted-average geometric spot RMS) / (0.61·λ / NA)
```

where the NA comes from `paraxial.Compute` (image-space NA) and the spot RMS
is the per-field `dls.ComputeSpotRMS` traced with the frozen pupil grid
(the same grid the `spot_rms` merit uses).

**Recommended anchors and mode wiring:**

```yaml
optimization:
  merit_schedule:
    metric: spot_diffraction
    curve: step              # hard switch
    anchor_from: 3.0         # spot/Airy ratio ≥ 3 → geometric mode
    anchor_to: 1.0           # spot/Airy ratio ≤ 1 → wavefront mode
    modes:
      - {name: spot,      weight_from: 1.0, weight_to: 0.0}
      - {name: wavefront, weight_from: 0.0, weight_to: 1.0}
configs:
  - id: cfg1
    merit_modes:
      - {name: spot,      terms: [{kind: spot_rms, ...}]}
      - {name: wavefront, terms: [{kind: wavefront_sphere_rms, ...}]}
```

**Aggregation** (`metric_aggregation`): `mean` (default, config×field weighted
average) or `max` (worst field). Use `mean` for overall quality; use `max` to
delay switching until the worst field approaches the diffraction limit.

**Output:** The last evaluated ratio is reported in `opt_results.metric_value`
and in the `{"event":"weights","metric":...}` JSONL record, so you can tune
the anchors empirically.

### Back-focus type switching (`back_focus_type`)

The same dominant-mode machinery drives the
[back-focus solve](../optimize.md#back-focus-solve-optimizationback_focus_solve)
type: a mode may declare `back_focus_type: paraxial|spot|wavefront`, and the
optimizer switches the hard solve to that type when the mode is dominant (its
weight reaches `optimization.back_focus_solve.schedule.dominant_threshold`,
default 0.5). At the top of every DLS iteration `UpdateMeritWeights` recomputes
the weights and calls `updateBackFocusType`, which finds the largest-weight mode
and adopts its `back_focus_type`; modes without one, or a weight below the
threshold, fall back to the static `optimization.back_focus_solve.type`.

Unlike the merit blend, the back-focus switch is a **hard change** (no
interpolation): a mode is chosen, not mixed. It is evaluated once per iteration
and frozen together with the mode weights, so every residual and Jacobian
evaluation in the iteration uses the same solve type. Because this only selects
*how* the hard solve computes the focus (`paraxial`, `spot` and `wavefront` all
target the same image-plane position), it does not change the least-squares
identity `Σ residual² == merit`. It lets e.g. a `spot_diffraction` schedule track
the focus cheaply with `paraxial` while the geometric spot dominates, use the
real-ray `spot` minimum once the spot itself is the meaningful focus, and the
accurate `wavefront` best focus once the system approaches the diffraction
limit.

### Freezing and convergence

Like the pupil, the weights are computed once per DLS iteration at the
current `x` and **frozen for the whole iteration**, so the base-point residual
and every Jacobian finite-difference share the same weights — the Jacobian
matches the merit actually minimised. The weights and metric are reported per
iteration as a JSONL `{"event":"weights",...}` record, and the final weights /
dominant mode are echoed in the output's `opt_results.active_mode` /
`opt_results.mode_weights` / `opt_results.mode_changes`. Because the merit
definition itself changes, the DLS convergence test applies to the blend in its
current state; a schedule that ends one-hot (`weight_to: 1` on the final mode)
makes the final optimum the plain optimum of that mode.

## 6. Automatic merit weighting (`optimization.merit_auto_weighting`)

`optimization.merit_auto_weighting` makes the per-term weights self-calibrating
by introducing a multiplicative auto factor `a_i` on each active merit term; the
designer's `weight` and the unit-normalisation `scale` stay intact. For term
`i` let

```
r_i = (value_i − target_i) / scale_i
W_i = w_cfg · w_mode · w_term · w_field · w_wavelength
c_i = a_i · W_i · r_i²
```

The merit is `M = Σ_i c_i + (outer penalties)` and the least-squares residual
vector entry for term `i` is `√(a_i W_i) · r_i`, so the sum of squared residual
entries still equals `M`. The additive outer penalties (`glass_hull`,
`glass_attraction`) are not auto-weighted.

### 6.1 Participating terms and fixed terms

The candidate pool `P` is the active merit terms at the current state that are
not fixed: the terms of the active merit configuration (fixed `merit`, or the
active `merit_modes`; during a glass phase, the active glass-phase merit) with
positive effective base weight, excluding

- kinds listed in `fixed_kinds`,
- terms with `auto_weight: false` on the merit term,
- degenerate evaluations (the bounded `optimization.degenerate` penalty is not
  used to drive a weight update).

Let `T` be the total contribution of `P` (the candidate pool total). The
participating adjustable pool `A` is the subset of `P` whose current
contribution is at least `min_residual × T` (initial mode evaluates the same
test on the pre-factor contribution `q_i`). Terms below the floor are left
unchanged rather than amplified.

Fixed terms keep `a_i = 1` and are not part of `P` or `A`; their contributions
are excluded from the candidate total, so a large fixed guardrail cannot
inflate the adjustable terms. A term absent from the active merit (a mode with
zero weight or another inactive source) is not measured; when it becomes active
with no stored factor it starts at `a_i = 1` (and remains there in `initial`).

### 6.2 Target shares

```
share: weight (default)   π_i = W_i / Σ_{j∈A} W_j
share: equal              π_i = 1 / |A|
```

With `C_A = Σ_{j∈A} c_j`, the target contribution of term `i` is
`π_i · C_A`, so the target contributions sum to the participating pool total.
Under `share: weight` a term whose `term.weight` is ten times another's
receives ten times the target contribution; the factor compensates for units
and residual magnitude, not for the user's priority preference. A full update
(`α = 1`) reaches that target when no factor clamp binds; a partial step
(`α < 1`) moves a fraction of the way in log space, so the instantaneous sum
of contributions is not strictly constant. Clamping and skipped terms can also
move it.

### 6.3 Initial mode

At the document's initial state (`InitialState()` — the optimizer's own start
state, not a worker's perturbed start), start with `a_i = 1` and measure each
active term's base-weight contribution `q_i = W_i · r_i²` (before the auto
factor). Let `T_q = Σ_{i∈P} q_i` and `A = {i ∈ P : q_i ≥ min_residual · T_q}`;
with `Q_A = Σ_{j∈A} q_j`, set

```
a_i = clamp(π_i · Q_A / q_i, min_factor, max_factor)
```

for every term in `A`; leave smaller-contribution terms at `a_i = 1`. The
factors are fixed for the rest of the run. Because the weights depend only on the document's initial state and
not on worker history or a worker's perturbed/seed start, every `escape`/`pso`
worker shares the same factors (all workers and stored minima read the same
merit) and `before_merit` / `after_merit` stay comparable.

### 6.4 Adaptive mode

`adaptive` initialises exactly as §6.3, then at the top of every
`update_interval`-th DLS iteration (after `UpdatePupils` settles the pupil and
the merit-schedule mode weights are resolved, before the base residual and
Jacobian sweep) computes the current candidate contributions
`c_i = a_i W_i r_i²`, `T_c = Σ_{i∈P} c_i`, `A = {i ∈ P : c_i ≥ min_residual ·
T_c}`, and `C_A = Σ_{j∈A} c_j`, then updates each adjustable term in `A`
multiplicatively in log space:

```
a_i ← clamp( a_i · (π_i · C_A / c_i)^α, min_factor, max_factor )
```

where `α` is `smoothing` (default 0.5; `0` freezes the factor, `1` jumps to the
instantaneous target). Equivalently, in log form,
`log a_i ← log a_i + α · (log(π_i C_A) − log c_i)` followed by the clamp.
Terms below the `min_residual` threshold or in a degenerate evaluation keep
their previous factor. The ideal fixed point is `c_i = π_i C_A`; because the
update uses the current participating pool total and never divides by a term
whose contribution is below the floor, it does not amplify zero-residual or
dead terms without bound. `update_interval: 0` and `1` both mean every iteration.

The auto factors are part of `UpdateMeritWeights` and therefore **frozen for
the whole DLS iteration**: the base-point residual, every Jacobian column and
the line search share the same `a_i`, and the solver's convergence test sees the
merit actually minimised. They are recomputed only between iterations, together
with the merit-schedule mode weights. As with a schedule, the merit definition
can change between iterations; use `initial` when a fixed objective across the
run is wanted, and `adaptive` only for plain `optimize` (not `escape`/`pso`,
whose workers compare merits across different states).

### 6.5 Interaction with existing weighting layers

- `optimization.merit_normalization` and a per-term `scale:` determine `r_i`
  first; the auto factor multiplies the already-normalised contribution.
- `optimization.merit_schedule` resolves `w_mode` first (same
  `UpdateMeritWeights` hook); `W_i` includes it, so mode weights still choose
  which terms are active and how strongly a mode participates. Inactive mode
  terms are absent from the pool.
- `configs[].weight`, `fields[].weight`, `wavelengths[].weight` and
  `term.weight` all remain in `W_i`; under `share: weight` they define the
  target contribution shares. Under `share: equal` only the auto factor
  equalises contributions.
- Constraints, `glass_hull` and `glass_attraction` are not in the term pool;
  their augmented-Lagrangian multipliers/weights and run-level schedules are
  unchanged.
- Fixed terms (`fixed_kinds` / `auto_weight: false`) keep `a_i = 1`, so
  feasibility guardrails (`field_alive`, `pupil_fill`, `beam_clearance`) can
  stay under the designer's explicit weight.

### 6.6 Determinism and diagnostics

Term iteration order and term identity are fixed (config order, active
source/mode order, term index within the source), not map order, so identical
runs and different `jacobian_workers` counts produce identical factors. Factors
are computed before the Jacobian sweep, never inside `applyVariables` or a
residual evaluation. `initial` is a pure function of the starting state and
`adaptive` is a deterministic function of the iteration sequence.

`optimize` reports the effective `mode`/`share` and one row per participating
term in `opt_results.merit_auto_weighting` with config, source, term index,
kind, field ID, wavelength, `base_weight` (`W_i`), `auto_factor` (`a_i`),
`effective_weight` (`a_i W_i`), final `contribution`, and `fixed` or skip
reason. When `--verbose` or `--log` is active in `optimize` (or `--debug` in
`escape`), an `{"event":"auto_weights", ...}` JSONL event is emitted when
factors are initialised or changed (carrying the same per-term fields), and the
final `breakdown` event reports contributions under the effective weights. The
input term `weight:` is never rewritten on output; the effective mode is written back
to `optimization.merit_auto_weighting.mode` only when
`--merit-auto-weighting` was given on the command line. `escape` and `pso` have
no `opt_results` section and report the effective setting through the echoed
`optimization.merit_auto_weighting` configuration. `list optimization` shows
the configured `merit_auto_weighting` section.
