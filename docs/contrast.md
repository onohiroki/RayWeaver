# Contrast optimization (MTF merit kinds)

Reference for the contrast/MTF merit kinds. The numerical method (formulas,
residuals, approximations) is documented in
[`methods/contrast-mtf.md`](methods/contrast-mtf.md).

| Kind family | Method | Status |
|---|---|---|
| `geometric_mtf_sag`, `geometric_mtf_tan` | Direct complex sum (geometric OTF) | Implemented |
| `cumulant_mtf_sag`, `cumulant_mtf_tan` | Second-cumulant smooth surrogate | Implemented |
| `wavefront_shift_sag`, `wavefront_shift_tan` | Wavefront-difference variance (sheared pupil pair) | Implemented |
| `wavefront_pair_phase` | Fixed 9-point pupil phase-difference sum | Registered, **inert in the DLS path** (returns 0; do not use as an objective) |
| `diffraction_mtf_sag`, `diffraction_mtf_tan` | Huygens PSF → FFT MTF | Implemented |

See also [`merit-and-constraints.md`](merit-and-constraints.md) §3.9 for the
consolidated merit catalog entry.

## Quick reference

### Geometric MTF (`geometric_mtf_sag` / `_tan`)

- Parameters: `frequency` (lp/mm), `target` (0..1), plus normal term fields (`field`, `wavelength`, `weight`).
- Residual: hinge `max(0, target - MTF)`.
- Use when you want an exact geometric MTF target.

```yaml
merit:
  terms:
    - kind: geometric_mtf_sag
      field: 0
      wavelength: 0.00058756
      frequency: 50
      target: 0.4
      weight: 1000
    - kind: geometric_mtf_tan
      field: 0
      wavelength: 0.00058756
      frequency: 50
      target: 0.4
      weight: 1000
```

### Cumulant MTF surrogate (`cumulant_mtf_sag` / `_tan`)

- Parameters: `frequency` (lp/mm), `target` (0..1, MTF target; converted internally to a variance budget), plus normal term fields.
- Residual: log-space hinge `max(0, σ_u² / σ_req² - 1) = max(0, L_u / L_req - 1)` (smooth, linear growth at large aberration).
- Default scale is `1/L_req` so the reading is `max(0, L_u - L_req)`; degenerate/non-finite inputs return the bounded cap (`1e4`).
- Use as a smooth funnel from large aberration. It is **not a gate**: confirm with `geometric_mtf_*` or `diffraction_mtf_*` / `focus mtf` near the final target.

```yaml
merit:
  terms:
    - kind: cumulant_mtf_sag
      field: 0
      wavelength: 0.00058756
      frequency: 50
      target: 0.4
      weight: 1.0
    - kind: cumulant_mtf_tan
      field: 0
      wavelength: 0.00058756
      frequency: 50
      target: 0.4
      weight: 1.0
```

### Wavefront shift (`wavefront_shift_sag` / `_tan`)

- Parameters: `frequency` (lp/mm), `wavelength` (plus normal term fields). No `target`.
- Residual: weighted variance of reference-sphere-referenced wavefront differences over the sheared pupil pair (lower is better).
- Sees astigmatism/coma/spherical; defocus is removed by the reference sphere (use `wavefront_defocus` per field for curvature).

```yaml
merit:
  terms:
    - kind: wavefront_shift_sag
      field: 0
      wavelength: 0.00058756
      frequency: 50
      weight: 100
```

### Wavefront pair phase (`wavefront_pair_phase`)

- Parameters: `wavelength` (plus normal term fields). No `target`.
- Intended residual: weighted sum of squared phase differences over 9 fixed pupil reference points.
- **Inert in DLS:** fixed reference points are matched by exact 0.001 mm key equality and real traced grids do not hit those keys, so the term returns 0 for every state. Do not use as an optimization objective until wired to Delaunay interpolation.

### Diffraction MTF (`diffraction_mtf_sag` / `_tan`)

- Parameters: `frequency` (lp/mm), `target` (0..1), plus normal term fields.
- Residual: hinge `max(0, target - MTF)`. Unevaluable term yields the full target deficit (0 MTF).
- Evaluates the same Huygens-PSF → FFT MTF as `focus mtf`; a term value equals the reported value for the same state.
- Sampling is configured under `optimization.diffraction_mtf` (YAML only; zero values use defaults). `num_rays` counts samples that **survive** the pupil (the optimizer launches `ceil(num_rays / area)` nominal rays, capped at 4×).

```yaml
optimization:
  diffraction_mtf:
    num_rays: 400        # effective (surviving) samples per field (default 400)
    grid_size: 64        # image-grid pixels before auto-enlargement (default 64)
    max_grid: 128        # cap on the auto-enlarged grid (default 128)
    polarizations: [RCP+LCP]   # incoherent average (default [RCP+LCP])

merit:
  terms:
    - kind: diffraction_mtf_sag
      field: 0
      wavelength: 0.00058756
      frequency: 50
      target: 0.4
      weight: 1000
```

## Comparison

| Feature | geometric_mtf | cumulant_mtf | wavefront_shift | wavefront_pair | diffraction_mtf |
|---|---|---|---|---|---|
| Input | image-plane (X,Y) | image-plane (X,Y) | pupil (PupilX,PupilY,OPL) | pupil (PupilX,PupilY,OPL) | wavefront → Huygens PSF |
| Frequency | specified | specified | specified | fixed pairs | specified |
| Direction | S/T independent | S/T independent | S/T independent | S/T/D simultaneous | S/T independent |
| Residual | `max(0, target-MTF)` | `max(0, σ²/σ_req²-1)` | `Var(δW)` (ref. sphere) | `Σ(Δφ)²` | `max(0, target-MTF)` |
| Target | required | required (MTF) | none | none | required |
| Sees defocus | yes (spot spread) | yes (spot spread) | no (removed) | no (piston+tilt only) | yes |
| Use case | specific MTF target | smooth funnel from large aberration | frequency-specific optimization | broad wavefront quality (inert) | gate-exact MTF target |

## Implementation locations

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

## References

- `methods/contrast-mtf.md` — numerical method (this family's derivations)
- `gMTF.md` — direct complex sum derivation (project note)
- `DigitalContrastOptimization.md` — wavefront shift theory (IODC 2017 / SPIE 2017 context)
- `瞳上 2 点位相差評価.md` — wavefront pair phase approach
