# `rayweave seed` — random-sampling + top-N initial solutions

Draws random variable vectors for a multi-config (zoom) system, **repairs** each
one so it can actually be a zoom (cam airspaces and per-config stop diameters),
**gates** it on the first-order targets, throughput and total track, and keeps a
**diverse top-N** ranked by the same chief-grid spot RMS `zoom` reports. It never
runs DLS: the output is a set of starts for `optimize` / `escape`, and the best
candidate is also written into `configs[].surfaces`.

```
rayweave seed [--samples N] [--top-n N] [--mode uniform|lhs]
              [--space bounds|jitter] [--jitter F] [--coarse-rays N]
              [--min-throughput R] [--max-track MM] [--diversity D]
              [--seed N] [--workers N] [--save FILE] [--verbose]
              [--glass-dir DIR] < zoom.yaml
```

## Options

| Flag | Description |
|---|---|
| `--samples N` | variable vectors to draw (default `optimization.seed.samples`, else 1000) |
| `--top-n N` | diverse candidates to keep (default `seed.top_n`, else 10) |
| `--mode uniform\|lhs` | sampling distribution: independent uniform draws (default) or a Latin hypercube (one sample per stratum of every variable) |
| `--space bounds\|jitter` | sampling box: the declared `min`/`max` (default) or the nominal value ±`jitter`×(max−min), clamped to the bounds |
| `--jitter F` | jitter half-width as a fraction of the variable range (default 0.3; `space: jitter` only) |
| `--coarse-rays N` | pupil-grid rays for the throughput gate and the spot score (default `seed.coarse_rays`, else 16) |
| `--min-throughput R` | smallest surviving fraction any field of any config may have (default 0.9) |
| `--epd-tolerance R` | relative entrance-pupil-diameter error a sample may have (default `seed.epd_tolerance`, else 0.05) |
| `--stop-margin F` | multiply the EPD-repaired stop diameter (default `seed.stop_margin`, else 1.0); values > 1 open the stop to pass an off-axis beam at the cost of a slower f/# |
| `--max-track MM` | reject a candidate whose total track exceeds MM (0 = no track gate) |
| `--diversity D` | minimum distance between kept candidates (default 0.15; 0 disables) |
| `--seed N` | deterministic sampler seed (default 1) |
| `--workers N` | evaluation workers (default GOMAXPROCS) |
| `--save FILE` | save every kept candidate to `FILE0.yaml`, `FILE1.yaml`, … (atomic writes) |
| `--verbose` | print a search summary to stderr |
| `--glass-dir DIR` | AGF glass catalog directory |

## Input

```yaml
optimization:
  cam_solve: true            # required: the cam airspaces are part of the repair
  seed:
    samples: 10000
    top_n: 10
    mode: uniform            # uniform | lhs
    space: bounds            # bounds | jitter
    jitter: 0.3
    coarse_rays: 16
    min_throughput: 0.9
    efl_tolerance: 0.01      # relative EFL error a sample may have
    epd_tolerance: 0.05      # relative EPD error a sample may have
    stop_margin: 1.0         # >1 opens the stop after the EPD repair
    max_track: 350           # 0 disables the track gate
    min_gap: 0.05            # reject a cam solution that closes an airspace
    thickness_repair: true   # grow shared element thicknesses to meet min_edge
    first_order:             # optional: three-group EFL/focus synthesis (experimental)
      enabled: true
      iterations: 8
      focus_surface: 14
    power_repair: false      # optional: three-power Newton (experimental)
    chief_fit:               # optional: keep the beam inside the clear apertures
      enabled: true
      max_ratio: 0.9         # beam extent / clear radius a fit must reach
      group: [s2_power, s4_power]   # default: group_power.groups[0]
      scale_steps: [1.2, 1.5, 1.9, 2.4]
      rays: 8
    group_power:             # optional: sample group totals instead of element powers
      enabled: true
      groups:
        - {variables: [s2_power, s4_power], min: -0.03, max: -0.003}
        - {variables: [s7_power, s8_power], min: 0.005, max: 0.04}
        - {variables: [s12_power, s14_power], min: 0.003, max: 0.03}
      split_min: -0.5        # fraction of the total on the first element
      split_max: 1.5         # outside [0,1] gives the pair opposite signs
    diversity: 0.15
    seed: 1
    workers: 10
cam:
  surfaces: [4, 12, 14]      # the airspaces the cam repairs
  targets:
    - {config: wide, efl: 34.32}
    - {config: mid,  efl: 59.42}
    - {config: tele, efl: 102.88}
  image_plane: 15
  hold_image_plane: false    # true if the detector is mechanically fixed
```

The search samples the declared optimisation variables (`shared_variables`,
`local_variables`; `variables` in a single-config document). At least one
variable must have `min < max`; pinned variables keep their initial value.

For the **entrance-pupil repair** to work on a zoom whose f/# is held, each
config needs a stop-diameter variable:

```yaml
  local_variables:
    - name: wide_s5_diameter
      config: wide
      target: {type: surface, id: 5, param: diameter}
      min: 24
      max: 40
      active: true
```

A document without those variables still runs; the EPD gate then just measures
what the fixed stop delivers.

## What a sample goes through

1. **Draw** — every variable inside the chosen box (uniform or LHS), in a fixed
   order from `seed`.
2. **Cam repair** — `optimization.cam_solve` re-solves the `cam.surfaces`
   airspaces of every position, so the sample reaches its EFL targets with the
   focus on the plane (or on each position's own plane when
   `hold_image_plane: false`).
3. **Stop repair** — for every config with a stop-diameter variable and an
   `entrance_pupil_diameter` target, the diameter is scaled by
   `target / EPD` (EPD is linear in the stop diameter for a fixed layout),
   multiplied by `stop_margin`, then clamped to the variable bounds.
4. **Gates** — in order:
   The cheap geometry and paraxial gates run before the chief grid, so a sample
   that fails the first order never pays for a pupil trace and `rejected` names
   the gate that actually stopped it.

   | Gate | Rejection key |
   |---|---|
   | no negative thickness, geometry present | `geometry:<config>` |
   | a pre-image surface's thickness ≥ `min_gap` (a cam that closed an airspace is not a usable zoom) | `gap:<config>/<surface>` |
   | a glass edge is not geometrically impossible (≥ 0.1 mm) | `edge:<config>/<surface>` |
   | paraxial \|EFL\| within `efl_tolerance` of the cam/`efl` target | `efl:<config>` |
   | paraxial EPD within `epd_tolerance` of the `entrance_pupil_diameter` target | `epd:<config>` |
   | total track ≤ `max_track` | `track:<config>` |
   | every field keeps ≥ `min_throughput` of its prescribed pupil | `throughput:<config>/<field>=<ratio>[@<surface>]` |
   | a field whose pupil grid is empty | `field_unreachable:<config>` |

   The optional `@<surface>` on a throughput rejection is the surface on which
   most of that field's failed grid rays stopped (the chief result's
   `ErrorSurface`). It separates "the stop is too small" (surface 5 in a typical
   document) from "a lens clear aperture clips" — the first is fixed with
   `stop_margin`, the second with aperture sizing.
   | no NaN/Inf | `numerical` |

   **Edge thickness is only a geometric gate at 0.1 mm**, not the document's
   manufacturing floor (usually 0.5 mm): a thin edge is something `optimize`
   repairs, but an edge that is geometrically impossible (below 0.1 mm) is not a
   usable start. The same applies to the document's other constraints
   (distortion, image height, …): they belong to the refinement stage.
   **Thickness repair** (`seed.thickness_repair`): when enabled, each shared
   element thickness is grown by the amount its worst config's glass edge is
   below `min_edge` before the geometry gate. The edge scales 1:1 with the
   centre thickness at a fixed diameter, so one pass is exact; the growth is
   clamped to the variable bounds and shared across configs. It needs the
   element thicknesses as active shared variables.

   **Group power sampling** (`seed.group_power`): when enabled, the listed
   power variables are not drawn independently. Each group's **total** power is
   drawn in `[min,max]` and split between its one or two element variables by
   `split`; the cam then only has to solve the intervals for the EFL/focus,
   instead of inventing a zoom power arrangement. A split outside `[0,1]` lets a
   front negative group's two elements carry opposite signs.

   **First-order synthesis** (`seed.first_order`, experimental): the three
   group total powers are solved for the three configs' EFLs and the
   `focus_surface` thickness in every config for their focus, with a
   Levenberg-Marquardt iteration. It needs three `group_power` groups of two
   power variables, a focus-surface thickness variable per config, and the cam
   off. The current prototype starts from a random gap/power point and does
   **not** converge (one paraxial pass per 10 000 in the S-neutral experiment);
   a closed-form three-group zoom initial solution is the missing step.

   **Chief-ray / aperture fit** (`seed.chief_fit`): after the cam, the repair
   scales the named `power` variables (the front group, by default
   `group_power.groups[0]`) and re-solves the cam, keeping the scaling that
   minimises the largest **beam extent / clear radius** over every lens surface.
   The measurement is the traced beam envelope (`chief.BeamEnvelope`), not the
   chief ray alone, and a trial is discarded when it closes a cam airspace below
   `min_gap` or moves a paraxial EFL outside `efl_tolerance`. A stronger front
   group bends the off-axis chief ray towards the axis before the beam reaches
   the middle of the barrel, which is what a wide-to-tele zoom needs at its wide
   end; without it the corner field is clipped a group downstream of the stop.
   The fit costs 4-8 cam + envelope evaluations per paraxial survivor, so it is
   the most expensive seed option (tens of ms per sample). It needs the front
   group's `power` variables to have room above the sampled range, otherwise
   `clamp` stops the scaling at the variable maximum.

   **First-order power repair** (`seed.power_repair`, experimental): a Newton
   on three named `power` variables, with the cam re-solved at every trial. It
   did not raise the paraxial rate in the S-neutral experiment and is a
   diagnostic option, not the synthesis path.
5. **Score** — `Σ configWeight · fieldWeight · (spotRMS / 0.01 mm)²` over every
   config and field, measured by the same chief grid `zoom` uses. A score of
   100 is a weighted 0.1 mm spot; lower is better.
6. **Select** — the best `top_n·20` (at least 200) candidates are kept, then
   greedy farthest-point selection keeps a candidate only when it is at least
   `diversity` away from every kept one. Distance is the larger of the
   normalised variable-space distance and the normalised element-power distance;
   a different element-power **sign pattern** counts as the maximum distance
   (a different first-order valley). If the threshold leaves fewer than
   `top_n`, the remaining best candidates fill the list.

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
  first_feasible_index: 5      # sample index of the first candidate that passed
                               # every gate (-1 = none)
  funnel:                      # samples reaching each gate stage
    geometry: 9980             # geometry / gap / edge passed
    paraxial: 812              # EFL / EPD / track passed
    throughput: 500            # prescribed pupil passed
    feasible: 431              # scored survivors
  rejected:
    efl:config3: 21
    epd:config2: 3
    track:config1: 39
    throughput:config1/4=0.88: 551
  params:
    space: bounds
    mode: uniform
    samples: 10000
    top_n: 10
    coarse_rays: 16
    min_throughput: 0.9
    efl_tolerance: 0.01
    epd_tolerance: 0.05
    stop_margin: 1.0
    max_track: 350
    min_gap: 0.05
    diversity: 0.15
    seed: 1
    workers: 10
    cam_solve: true
  candidates:
    - index: 0
      sample_index: 25853        # the sampler position this candidate came from
      score: 293.164
      power_pattern: "-+++-++"
      file: seed-0.yaml          # only with --save
      efl:
        - {config: config1, value: 34.320000, target: 34.320000, residual: 2.0e-10}
      epd:
        - {config: config1, value: 12.282091, target: 12.282091, residual: 0}
      track:
        - {config: config1, value: 313.249}
      throughput_min: 0.9375
      max_spot_rms: 0.0298
      variables:
        - {name: s1_curvature, param: curvature, surf: 1, after: 0.00412}
      features:
        - {id: config1, element_powers: [...]}
```

`rejected` counts samples by the gate that stopped them, so a run that finds no
seed says why (`efl`, `gap`, `track`, `throughput:<config>/<field>`, …), and
`funnel` shows how many samples reached each stage.
`first_feasible_index` is the first sample that passed every gate (`-1` when
none), and each candidate's `sample_index` is the sampler position it came from,
so a run's "samples to first hit" and the cost of the best candidate are
recoverable from the document.

If **no** candidate passes every gate, `kept` is 0, `candidates` is empty,
`first_feasible_index` is `-1`, and the output document's
`configs[].surfaces` is the **input unchanged** — the command never writes an
infeasible sample back. The `rejected` counts are then the record of what
stopped the search; rerun with a narrower box, a looser `epd_tolerance` /
`max_track`, or a lower `min_throughput` to see which gate is binding.

## Determinism

The samples are generated in a fixed order from `seed`, evaluated in parallel
but stored by sample index, and collected in index order. The same document,
`seed`, `samples` and `top_n` therefore produce the same candidates and the same
report for any worker count. `--save` files are written atomically, so a killed
run never leaves a partial candidate.

## Example

```sh
# 10 diverse starts from the declared bounds, then inspect the best
rayweave seed --samples 10000 --top-n 10 --verbose < zoom.yaml > seed.yaml
rayweave zoom < seed-result.yaml

# Save the candidates for a DLS run
rayweave seed --samples 10000 --top-n 10 --save seed < zoom.yaml > seed.yaml
for f in seed*.yaml; do rayweave optimize < "$f" > "opt-$(basename "$f")"; done
```

## Notes and limits

- **No DLS.** The candidates are starts, not converged designs; their spots are
  whatever the random layout happens to give, ranked. Run `optimize` on the
  saved files.
- **Sample quality depends on the box.** A narrow box around a known layout
  (or `space: jitter`) has a high feasible rate; a wide raw box mostly fails the
  EFL/track gates. The `rejected` counts and `feasible` fraction are the
  measurement that tells which regime a document is in.
- **Not every field is a hard gate on its own.** A field that keeps 88 % of its
  pupil is rejected by `min_throughput`; lower the floor for a seed search and
  let `optimize` recover the vignetting.
- **Cost** is `samples × configs × fields × coarse_rays` rays plus one cam solve
  per config. On a 10-core M4 a 3-position, 6-field, 16-ray sample costs roughly
  1.2 ms, so 100 000 samples ≈ 2 minutes; 1 000 000 ≈ 20 minutes. The branch's
  GPU decision is made from this number: a seed search that fits in the budget
  on the CPU does not need WebGPU.
