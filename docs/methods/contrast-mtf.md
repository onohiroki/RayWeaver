# Contrast and MTF merit methods

This document describes the numerical methods behind the contrast / MTF merit
kinds. For YAML usage and the term catalog, see
[`../contrast.md`](../contrast.md) and
[`../merit-and-constraints.md`](../merit-and-constraints.md).

The kinds form a family with different cost / fidelity trade-offs:

| Kind family | Method | What it measures |
|---|---|---|
| `geometric_mtf_sag/tan` | direct complex sum over ray intercepts | geometric OTF magnitude at one frequency |
| `cumulant_mtf_sag/tan` | second-cumulant (variance) surrogate | smooth small-phase MTF proxy, no zeros/sidelobes |
| `wavefront_shift_sag/tan` | wavefront-difference variance over a sheared pupil pair | frequency-specific wavefront slope variance |
| `wavefront_pair_phase` | fixed 9-point pupil phase-difference sum | broad wavefront quality (registered; inert in DLS) |
| `diffraction_mtf_sag/tan` | Huygens PSF → FFT MTF | gate-exact diffraction MTF at one frequency |

All of them operate on traced pupil-grid samples (`IPoint{X, Y, OPL, PupilX,
PupilY, Area, Intensity}`) except the diffraction kind, which forms a PSF from
the traced wavefront.

## 1. Geometric MTF (direct complex sum)

Geometric MTF computes the modulation transfer function from the image-plane ray
intercept distribution, without diffraction.

For a field, wavelength and image plane, let the pupil-grid rays produce
image-plane coordinates `r_i = (x_i, y_i)` with weights `w_i = Area_i ×
Intensity_i`. The geometric MTF in direction `u = (u_x, u_y)` at spatial
frequency `ν` [lp/mm] is

```
MTF_u(ν) = | Σ w_i exp(-j 2π ν (u_x x'_i + u_y y'_i)) | / Σ w_i
```

where `x'_i = x_i - x̄`, `y'_i = y_i - ȳ` are coordinates relative to the
flux-weighted centroid.

Sagittal uses the x projection (`u=(1,0)`), tangential uses y (`u=(0,1)`).

**Residual (hinge, only penalizes under-performance):**

```
residual = max(0, target - MTF_u(ν))
```

`target` is required (0..1). `frequency` is in lp/mm.

## 2. Second-cumulant smooth geometric MTF surrogate (`cumulant_mtf`)

`cumulant_mtf_sag/tan` is the recent smooth surrogate for the geometric MTF.
It keeps the same rays and weights as `ComputeGeometricMTF` but replaces the
oscillatory complex sum with a second-cumulant (Gaussian-spot) approximation.

### 2.1 Principle

The direct complex sum is the modulus of the characteristic function of the
image-plane ray-intercept distribution, so its log has the cumulant expansion

```
log |H_u(ν)| = −2π²ν² κ₂,u + (2π)^4 ν^4 κ₄,u / 24 − …
κ₂,u = σ_u²   (sagittal: X projection; tangential: Y projection)
```

Keeping only the second cumulant gives the MTF of a Gaussian spot with the same
directional variance:

```
M̃_u(ν) = exp(−2π² ν² σ_u²) = exp(−L_u)
L_u = 2π²ν² σ_u²
```

with the flux-weighted centroid and weights `w_i = Area_i × Intensity_i`.

The actual spot is not assumed Gaussian; the Gaussian is the distribution whose
higher cumulants vanish. This is a small-phase approximation that drops `κ₄`
and above. It has no zeros, sidelobes or sampling oscillation, is strictly
monotone in `σ_u²`, and is smooth in the ray coordinates. The two axes use the
same ray set but different marginal projections (`x` for sagittal, `y` for
tangential), so a non-circular spot gives different values on the two axes; 2-D
cross-covariance and higher-order shape information are not represented.

### 2.2 Log-space residual

A linear residual `max(0, target − exp(−L))` would saturate at large aberration
(both value and derivative decay exponentially with `σ²`). The merit is
therefore evaluated in log-MTF space and made dimensionless:

```
L_u = 2π²ν² σ_u²
L_req = −ln(target)               (0 < target < 1)
σ_req² = L_req / (2π²ν²)
residual_u = max(0, L_u / L_req − 1) = max(0, σ_u² / σ_req² − 1)
```

`target` is the MTF target (same meaning as `geometric_mtf_*`), converted to the
frequency-dependent variance budget `σ_req²`. The residual is 0 at/above target
and grows linearly with `σ_u²` (a soft large-aberration funnel, not a hard
wall).

The shared merit normalizer's `auto_mtf` band (`start=1e-4`, `full=0.01`) is
sized for ordinary O(1) residuals and can be overwhelmed by a large cMTF sum;
the cMTF kinds therefore default to `1/L_req` so the reading is `max(0, L_u −
L_req)`. This keeps the target crossing and the ranking among cMTF terms
unchanged.

Degenerate inputs (no valid rays, no finite positive weight, non-finite moment,
`target` outside `(0,1)`, or non-positive `frequency`) return the bounded
degenerate cap (`cumulantMTFResidualCap = 1e4`, value `1e4 + 1`), never the
best value.

### 2.3 Notes

- `cumulant_mtf_*` is a smoothness/funnel term, not a gate. There is no
  guarantee that the exact `geometric_mtf_*` or diffraction gate reaches its
  target. Use exact `geometric_mtf_*` / `diffraction_mtf_*` near the final
  target when the design is already close.
- The regression `TestCumulantMTFOptimizationImprovesActualGeometricMTF`
  optimizes the degraded US2645157 triplet with cumulant kinds and checks that
  the actual `ComputeGeometricMTF` improves; the tests also compare
  `ComputeCumulantMTF` against a small-aberration Taylor expansion of
  `ComputeGeometricMTF`.

## 3. Wavefront shift

Wavefront shift raises MTF at a specific frequency by reducing the wavefront
difference between pupil-shifted ray pairs. For spatial frequency `ν` the pupil
displacement is

```
s = ν · λ · z        (pupil plane, z = pupil-to-image path scale)
```

which in entrance-pupil coordinates is `ν · λ · R_ent/NA`; for an infinite
conjugate the working F-number collapses that to `ν · λ · EFL`. The optimizer
supplies that length as the shear scale.

The merit is the weighted variance of path differences over a reference-sphere-
referenced wavefront `W`:

```
MF = Σ w_i (ΔW_i - <ΔW>)² / Σ w_i,   w_i = Area_i × Intensity_i
ΔW_i = W(PupilX_i, PupilY_i) - W(PupilX_i - s, PupilY_i)   [sag]
     = W(PupilX_i, PupilY_i) - W(PupilX_i, PupilY_i - s)   [tan]
```

`W` is OPL with constant, tilt and radial quadratic removed (the same three
terms `wavefront_sphere_rms` removes). This is required: the focusing of a
converging bundle is a quadratic in the pupil, so its sheared difference is
linear and would dominate an unreferenced statistic; tilt must not be charged
(a displaced PSF keeps the same MTF magnitude); piston cancels.

For small aberration `|OTF(ν)| ≈ 1 - ½·Var(2π·ΔW/λ)`, so minimising `MF`
maximises MTF at `ν`. The statistic scales as `s²` (frequency-specific proxy,
not a spot size).

What survives the reference sphere is the same aberration set as
`wavefront_sphere_rms`: astigmatism, spherical aberration, coma. Defocus is
removed (a best-focus OTF cannot see it; per-field defocus/field curvature is
carried by `wavefront_defocus`).

**Computation.** Delaunay-triangulate `(PupilX,PupilY)`, fit/remove the
reference sphere (`c0 + c1·x + c2·y + c3·(x²+y²)`, skipped when degenerate),
then for each valid point locate the sheared point by scanning triangles
incident to the nearest sample (complete for a Delaunay triangulation) and
interpolate `W`. Pairs outside the triangulation (no pupil overlap at this
displacement) are dropped. Result 0 when no pair survives. The displaced point
is a real displacement (not a sub-cell key match), so interpolation is required.

Residual: variance `MF` (no target; lower is better).

## 4. Wavefront pair phase

Evaluates wavefront structure at 9 fixed pupil reference points and minimizes
the weighted sum of squared phase differences between symmetric pairs. Unlike
wavefront shift, pairs are fixed (not frequency-dependent), giving a
direction-inclusive wavefront quality metric.

Reference points on a normalized pupil:

```
    (0, +s)          P1: tangential upper
(-s, +t)  (+s, +t)   P2/P3: diagonal upper
(-s,  0)  (0,  0)  (+s, 0)  P4/P5/P6
(-s, -t)  (+s, -t)   P7/P8: diagonal lower
    (0, -s)          P9: tangential lower
```

Sagittal pairs: (P2,P3), (P4,P6), (P7,P8). Tangential: (P1,P9), (P2,P7),
(P3,P8). Phase difference `Δφ = 2π·ΔOPL/λ`, constant and tilt subtracted over
the 9 points. The solver minimises `Σ w_ij · (Δφ_ij)²`.

**Status:** the kind is registered but **inert in the DLS path**. The 9 fixed
reference coordinates are matched by exact 0.001 mm key equality and real traced
grids do not land on those exact keys, so it returns 0 for every state. Wiring
the 9 points into the Delaunay barycentric interpolator (the same one
`ComputeWavefrontShift` uses) is the intended fix; until then the kind must not
be used as an optimization objective.

## 5. Diffraction MTF (Huygens integral)

The in-optimization counterpart of the gate measurement (`focus mtf`): trace the
field's entrance pupil, propagate the polarized wavefront to the reference
surface, integrate on the delivered flat image plane with the direct vector
Huygens integral, and read MTF at the term's frequency off that PSF (same
window, same image-grid auto-enlargement rule, same FFT as the `analysis psf` command).
A term value and a reported value are therefore the same number for the same
state.

Residual (hinge, same as geometric MTF): `max(0, target − MTF)`. An unevaluable
term (no PSF can be formed) yields 0, i.e. the full target deficit.

`num_rays` is the count of samples that **survive** the pupil (the builders
clip the nominal grid against a field's prescribed vignetting ellipse rather
than re-laying it). The optimizer launches `ceil(num_rays / area)` nominal rays,
capped at 4× the target.

Sampling floor (measured on a diffraction-limited triplet at 10 c/mm against the
1600-ray gate value 0.907 / 0.907):

| effective samples | sagittal | tangential |
|---|---|---|
| 64 | 0.693 | 0.685 |
| 128 | 0.703 | 0.703 |
| 256 | 0.838 | 0.840 |
| **400 (default)** | **0.902** | **0.904** |
| 1600 (gate) | 0.907 | 0.907 |

128 samples read ~0.20 below the gate near the hinge. 400 is within 0.005-0.02.
Configured under `optimization.diffraction_mtf` (`num_rays`, `grid_size`,
`max_grid`, `polarizations`; zero values use defaults).

## 6. Comparison

| Feature | geometric_mtf | cumulant_mtf | wavefront_shift | wavefront_pair | diffraction_mtf |
|---|---|---|---|---|---|
| Input | image-plane (X,Y) | image-plane (X,Y) | pupil (PupilX,PupilY,OPL) | pupil (PupilX,PupilY,OPL) | wavefront → Huygens PSF |
| Frequency | specified | specified | specified | fixed pairs | specified |
| Direction | S/T independent | S/T independent | S/T independent | S/T/D simultaneous | S/T independent |
| Residual | `max(0, target-MTF)` | `max(0, σ²/σ_req²-1)` | `Var(δW)` (ref. sphere) | `Σ(Δφ)²` | `max(0, target-MTF)` |
| Target | required | required (MTF) | none | none | required |
| Sees defocus | yes (spot spread) | yes (spot spread) | no (removed) | no (piston+tilt only) | yes |
| Extra cost | none | weighted variance | triangulation + interpolation/field | 9-point lookup (inert) | one Huygens integral/field |
| Use case | specific MTF target | smooth funnel from large aberration | frequency-specific optimization | broad wavefront quality | gate-exact MTF target |

## 7. Implementation

| File | Role |
|---|---|
| `internal/dls/stats.go` | `PupilX, PupilY` on `IPoint` |
| `internal/dls/grid.go` | populate `PupilX/PupilY` from `Sample` |
| `internal/dls/mtf.go` | `ComputeGeometricMTF`, `ComputeWavefrontShift`, `ComputeWavefrontPairPhase` |
| `internal/dls/mtf_test.go` | geometric MTF tests |
| `internal/dls/mtf_cumulant.go` | `ComputeCumulantMTF` |
| `internal/dls/mtf_cumulant_test.go` | cumulant small-phase/weights/degenerate tests |
| `internal/optimize/merit_cumulant.go` | log-space hinge mapping and cumulant evaluator |
| `internal/optimize/cumulant_mtf_test.go` | routing/hinge/bounds/cache |
| `internal/optimize/cumulant_mtf_opt_test.go` | regression: optimization improves actual geometric MTF |
| `internal/dls/wavefront_shift_test.go` | reference sphere, frequency weighting, overlap/degeneracy |
| `internal/optimize/merit_routing_test.go` | routing, non-inertness, shear-scale |
| `internal/optimize/merit.go` | constants + evaluation cases |
| `internal/optimize/optimize.go` | `meritTerm.frequency`, `isGridKind`, `isTraceKind` |
| `internal/types/types.go` | `MeritTerm.Frequency`, `DiffractionMTFConfig` |
| `internal/psf/diffraction.go` | `FrozenPupilGrid`, `ComputeDiffractionMTF`, `capImageGrid` |
| `internal/psf/diffraction_cap_test.go` | `capImageGrid` tests |
| `internal/optimize/diffraction_mtf_test.go` | routing/hinge/cache-sharing tests |

## 8. References

- Hopkins, H. H. (1955), "The frequency response of a defocused optical system," *Proc. R. Soc. A* 231, 91–103. (geometric/OTF basis)
- `gMTF.md` — direct complex sum derivation, equivalence proof, YAML examples (project note)
- `DigitalContrastOptimization.md` — wavefront shift theory, pupil shift derivation (IODC 2017 / SPIE 2017 context)
- `瞳上 2 点位相差評価.md` — wavefront pair phase approach
