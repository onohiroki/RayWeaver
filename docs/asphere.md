# `rayweave asphere` — asphere candidate selection and initial sag estimation

The `asphere` subcommand ranks the candidate surfaces of a system for
introduction of a rotationally-symmetric even-order asphere, fits safe
**initial** asphere coefficients (conic + A4..A12), optionally verifies each
fitted asphere with a short DLS solve, and optionally inserts the top-ranked
validated asphere into the system. The numerical method behind the ranking and
the fit is described in
[asphere-candidates.md](methods/asphere-candidates.md).

```
rayweave asphere [--rings N] [--angles N] [--pupil-samples N] [--sensitivity-samples N]
                 [--top-k N] [--sag-scale α] [--validate] [--apply] < system.yaml
```

It reads standard system YAML, writes pipeline-compatible YAML with an
`asphere_candidate_result:` section appended.

## Options

| Flag | Description |
|---|---|
| `--rings N` | polar cell radial rings (default 8) |
| `--angles N` | polar cell angular sectors (default 16) |
| `--t-bins N` | beam-frame tangential bins (default 8; YAML `asphere_candidate.t_bins`) |
| `--pupil-samples N` | pupil grid radial samples per (field, wavelength) (default 21) |
| `--sensitivity-samples N` | pupil grid radial samples for the measured sensitivity pass (default 9; `0` disables the measured pass and falls back to the analytic index-contrast proxy) |
| `--top-k N` | number of top-ranked surfaces to fit (default 3) |
| `--sag-scale α` | scalar applied to the fitted coefficients for safe insertion (default 0.2; try 0.05..0.5) |
| `--calibrate-scale BOOL` | derive each candidate's embedded asphere scale from the measured ray-trace response instead of the fixed `sag_scale` (on by default; disable with `--calibrate-scale false` / `calibrate_scale: false`) |
| `--scale-probes L` | comma-separated scales to verify instead of the quadratic estimate (e.g. `0.1,0.25,0.5,1.0`) |
| `--validate` | run a short DLS per fitted surface to verify the asphere improves the merit |
| `--apply` | insert the top-ranked DLS-validated asphere onto its surface and output the modified system (implies `--validate`) |
| `--dls-iter N` | DLS iterations per validated surface (default 20, with `--validate`) |
| `--num-rays N` | pupil grid rays for the validation DLS (default 64) |
| `--diagnostics L` | comma-separated extra diagnostics to emit: `opd` (per-candidate OPD map) and/or `focus` (tangential/sagittal focus channel); empty (default) = no extra data (YAML `asphere_candidate.diagnostics`) |
| `--focus-samples N` | rays per T/S fan for the `focus` diagnostic (default 17; YAML `focus_samples`) |
| `--focus-fans L` | comma-separated fans for the `focus` diagnostic: `tangential,sagittal` (default both; YAML `focus_fans`) |
| `--config ID` | select config by id (multi-config mode) |
| `--glass-dir DIR` | AGF glass catalog directory |
| `--glass-file FILE` | AGF glass catalog file (repeatable) |

Flags override the corresponding `asphere_candidate:` YAML values; the
effective (flag-won) values are written back into the output's
`asphere_candidate:` section (CLI/YAML rule).

## Input

The system must carry a `chief` section so the fields (and optionally the stop
surface) are known. Fields may come from `chief.fields` / `chief.field_angles`,
from the selected config's `fields` (which can carry per-field weights), or from
`configs[0].fields`. Wavelengths come from the selected
config's `wavelengths`, else the default 587.56 nm.

```yaml
chief:
  fields:
    - {angle: 0}
    - {angle: 14, weight: 1.0}   # optional weight; default 1
  pupil:
    mode: aperture_stop
    stop_surface: 7             # optional; without a declared pupil the grid
                                # is centred on the derived entrance pupil (the
                                # estimated aperture plane imaged through the
                                # front group)
```

Optional configuration is supplied in an `asphere_candidate:` section. All
fields are optional; unset values keep the defaults.

```yaml
asphere_candidate:
  candidate_surfaces: [2, 4, 6, 8]   # default: every non-mirror surface
  max_even_order: 10                 # 8 → A4..A8, 10 → A4..A10, 12 → A4..A12
  include_conic: true                # fit a conic on the polynomial residual
  preserve_vertex_curvature: true    # true: r² term reported as a warning;
                                     # false: reported as a curvature change
  sag_scale: 0.2                     # probe scale (scalar on embedded coefficients)
  calibrate_scale: true              # per-surface embedded scale from the measured
                                     # ray-trace response (default; see below)
  scale_probes: []                   # explicit scales to verify ([] = quadratic estimate)
  t_bins: 8                          # beam-frame tangential bins
  pupil_samples_radial: 21           # pupil grid radial samples
  sensitivity_samples: 9             # 0 = analytic proxy only
  remove_tilt: true                  # remove best-fit tilt plane from per-field OPD
  remove_defocus: false              # additionally remove best-fit defocus paraboloid
  top_k: 3                           # surfaces to fit coefficients for
  min_rays_per_cell: 3               # minimum ray hits for a cell to count
  score_weights:                     # composite score weights
    common: 0.30
    unique: 0.10
    fit: 0.20
    sensitivity: 0.15
    conflict: 0.10
    asym: 0.10
    manufacturing: 0.05
  validate: false                    # enable the short-DLS validation (--validate)
  apply: false                       # insert the top validated asphere (--apply)
  validation_dls_iter: 20            # validation DLS iterations (--dls-iter)
  validation_num_rays: 64            # validation pupil-grid rays (--num-rays)
```

Piston is **always** removed (per-field OPD is referenced to the field's mean
OPL), so there is no piston knob. The former `remove_piston`, `max_sag`,
`max_slope_deg` and `max_curvature_variation` fields were removed from the
document schema and are ignored — see
[asphere-candidates.md](methods/asphere-candidates.md) for what actually happens.

## Output

The output preserves the input and appends `asphere_candidate_result:`. The
`rankings` array is sorted by descending score. The example below is the first
entry for `samples/asphere-demo-input.yaml` run with `--validate`; long arrays
are abridged with `# ...`:

```yaml
asphere_candidate_result:
  rankings:
    - surface_id: 8
      score: 0.3775720187151719
      coverage: 0.4764124030834245
      common_energy: 0.4764124030834245
      conflict: 0.001883753616765402
      unique_energy: 0
      fit_quality: 0.6854831196382771
      manufacturing_penalty: 0.3652340067847657
      sensitivity_penalty: 0.6201885183812164
      asym_residual: 0.012895741112952264
      field_consistency: 0.3430789742677929
      astig_y0_r2: 0.6861579485355858
      defocus_y0_r2: -0.03937051607119213
      coefficients:
        A4: -1.1620020421590248e-05
        A6: -2.603853329011191e-07
        A8: -4.3666971295690456e-09
        A10: -6.887794673041962e-11
      scaled_coefficients:
        A4: -2.32400408431805e-06
        # ...
      calibrated_coefficients:
        A4: -1.7774424525707818e-06
        # ...
      sensitivity:
        base_merit: 0.03192706624453839
        asphere_merit: 0.021541475991339407
        improvement: 0.3252910923181235
        d_merit_d_coef: [-2101.495130008936, -158278.89937038752, -1.5813359522043336e+06, 3.836039107071514e+08, 5.389956830351863e+09]
        calibrated_scale: 0.152963797659792
        calibrated_merit: 0.012126266334079178
        calibrated_improvement: 0.6201885183812164
      # only with --validate:
      validation:
        surface_id: 8
        before_merit: 0.33045111017863443
        after_merit: 0.15547360457690781
        improvement: 0.529511023603878
        iterations: 20
        status: converged
        coefficients:
          A4: 3.097370177028437e-06
          # ...
      warnings:
        - "removed defocus r² term (2·a2=0.00133457); not part of the asphere coefficients"
  opd_profiles:
    - surface_id: 1
      max_r: 14.908153906902898
      fields:
        - field_id: 0
          ring_radius: [0.8339456150656154, 2.7103232489632507, 4.58670088286088, 6.463078516758521, 8.13096974688978]
          opd: [-0.008517984760985087, -0.010880497925785453, -0.01122193289500236, 0.002304588913825899, 0.040613071896529324]
          # ...
  warnings: []
```

Meaning of the ranking fields (see the method document for the exact formulas):

| Field | Meaning |
|---|---|
| `score` | composite score with the exact-ray common fit, conflict, and asymmetry terms |
| `coverage` | fraction of the surface's cell OPD energy that an asphere could address |
| `common_energy` / `unique_energy` | shared (multi-sample) vs single-sample OPD energy fractions |
| `conflict` | weighted inter-sample variance at shared footprint regions (0..1); a sample is one (field, wavelength) footprint |
| `asym_residual` | sagittal-antisymmetric residual energy fraction |
| `field_consistency` | clamped average of the astigmatism/defocus y₀² consistency R²; reduces the asymmetry penalty |
| `astig_y0_r2` / `defocus_y0_r2` | field-law consistency diagnostics |
| `fit_quality` | R² of fitting all raw rays to a radial asphere basis |
| `manufacturing_penalty` | base curvature magnitude and beam radius penalty (0..1) |
| `sensitivity_penalty` | the sensitivity term H (measured improvement, or the analytic proxy) |
| `coefficients` | fitted initial coefficients (conic + A4..A12) |
| `scaled_coefficients` | coefficients × `sag_scale` for safe embedding (the probe) |
| `calibrated_coefficients` | the embedded set recommended by the measured-response calibration (see below); falls back to `scaled_coefficients` when calibration is disabled |
| `sensitivity` | measured merit data: `base_merit`, `asphere_merit`, relative `improvement`, and `d_merit_d_coef` (per-coefficient ∂Merit/∂c_j, A4..A12); with calibration also `calibrated_scale`, `calibrated_merit`, `calibrated_improvement` |
| `warnings` | analysis notes, e.g. a removed r² defocus term, bounded coefficient, or a skipped fit |

`opd_profiles` holds the graph data behind the demo: per candidate surface and
field, `t_radius` is the beam-frame tangential position and `opd_plus` /
`opd_minus` are the raw preprocessed OPD means in the +s/-s half beams. Their
separation exposes sagittal asymmetry; the demo plots both curves before and
after inserting the initial asphere.

## Scale calibration

The fitted `coefficients` are an OPD-to-sag estimate whose **absolute
magnitude** is approximate (`dz ≈ −O/(n2−n1)`, normal incidence). A fixed
`sag_scale` damps it for safe embedding, but the "right" scale differs per
surface, and an oversized probe can overshoot (the measured OPD merit then
worsens). By default (`calibrate_scale: true`, requires `sensitivity_samples > 0`)
the embedded scale is derived **per surface from the measured ray-trace
response** instead of the fixed α:

1. The sensitivity pass already traces the merit `M(0)=base` (no asphere),
   `M(α)=asphere` at the probe scale α = `sag_scale`, and the per-coefficient
   derivatives `∂M/∂c_j`. The directional derivative along the fitted
   coefficients `D = Σ_j ∂M/∂c_j·c_j` is the local slope of the merit w.r.t.
   the scale.
2. `M(β)` is modelled by a quadratic through those three local data points and
   the minimizer `β*` proposed, clamped to `[α/4, 2α] ∩ [0.05, 1.0]`.
3. The proposal is **verified** by one extra merit trace; the scale with the
   lowest traced merit wins, with the probe α as the fallback (pick-min
   property: calibration never does worse than the fixed-α behaviour).
4. The chosen scale becomes `calibrated_scale`; `calibrated_coefficients` =
   `coefficients × calibrated_scale` is what `--validate` seeds and what the
   ranking's sensitivity term uses (`calibrated_improvement`, floored at 0 so
   an overshooting probe can never demote a genuinely aspherizable surface).

`--scale-probes` replaces the quadratic estimate with an explicit list of
scales to trace and verify (each is still checked against the probe). See
[asphere-candidates.md](methods/asphere-candidates.md) §7.6 for the algorithm
and a worked example. The OPD profiles (`opd_profiles`) are measured ray-trace
data and are unaffected by calibration.

## Pipelines

```sh
# Rank candidates and estimate initial coefficients (default: no validation)
rayweave asphere < lens.yaml | rayweave optimize > optimized.yaml

# Verify each fitted asphere against spot RMS (short DLS)
rayweave asphere --validate < lens.yaml | rayweave optimize > optimized.yaml

# Insert the top-ranked validated asphere, then evaluate and plot it
rayweave asphere --validate --apply < lens.yaml \
  | rayweave chief | rayweave plot -o aspherized.svg
```

The `--apply` output replaces the chosen surface's `type` with
`asphere_polynomial`, sets `conic: 0`, and fills `coefficients` with the
DLS-solved values in every config, so the real spot before/after can be
compared directly. See `samples/asphere-demo.rb` for an end-to-end Ruby macro
demo that ranks, validates, applies and plots (including the `--chart`
OPD-overlap, focus-footprint and field-defocus charts through the built-in Go
plot renderer), using `samples/asphere-demo-input.yaml` as its starting system.

## Notes

- A `chief` section with fields is required; without one the command exits with
  an error.
- With an `aperture_stop`, the footprint/focus grids are sampled on the stop's
  clear aperture (each point solved through the front group, as in `chief`), so
  the stop itself does not clip; without one, the grid centring uses the
  **derived entrance pupil**: the estimator locates the aperture plane (the
  tightest fixed limiter, or the chief-ray crossing) and images it through the
  front group, the same convention as `chief`.
- The fit is an approximation (`dz ≈ −O/(n2−n1)`, radius normalised to the
  footprint, ridge-regularised); it estimates a *start*, not a final design. Use
  the returned coefficients as `optimize` variables and re-optimise.
- Surfaces whose fit fails (degenerate index difference, no footprint) are
  skipped from the top-K selection, so the fitted set is genuinely aspherisable.
- The rank's sensitivity term is *measured*: the scaled asphere is inserted and
  the pupil grid re-traced, comparing weighted-RMS-OPD with and without it. Set
  `--sensitivity-samples 0` to skip this and use the analytic index-contrast
  proxy (faster, less informative).
