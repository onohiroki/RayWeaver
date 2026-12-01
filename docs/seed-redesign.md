# `seed` redesign — target design

This document is the **specification** of the `seed` revision. Implemented: the
sub-command split (`run` / `sweep` / `select`), the grouped schema with the
legacy-key errors, the enforced wide-first/cam document rules, the `S` marker in
the family pattern, the save path (long-position gaps as variables, split wide
gaps, `cam_solve` off, the physical stop), and `select` with the handover
document, and the multi-start consumers (`escape` / `pso` reading
`seed_selection_result`).

Two implementation notes that differ from the text below:

- The stop is materialized **before** the cam, not after. The conversion shifts
  the document frame (a front stop becomes the new first surface), and the cam
  targets the image plane's Z, so solving the cam first would aim it off the
  plane the stop's frame declares. The stop is still the one the second pass
  gates and the one saved.
- Because the cam may move the front group the stop was solved through, a long
  position's pupil delivery is not re-verified after the cam. The campaign's
  tele pupil was off by that amount; re-checking it (or re-solving the stop on
  the cam's answer with the frame handled) is an open issue.
- A materialized stop is not the handover's representation: `select` converts it
  back to the entrance pupil (a zoom's pupil is one specification, and one stop
  plane delivers a different entrance pupil at each focal length). The stop
  remains in the saved seeds, where the second pass gates with it.
- A materialized stop sharply lowers the `chief` yield: on the 35–70 mm
  campaign (pupil position drawn over [-10, 100] mm) only a few percent of the
  otherwise feasible samples form their height-defined fields with the stop in
  place, while the same prescriptions do with the virtual pupil. The seed's own
  gate sees the lens *before* the stop splits the geometry, so the saved stop
  adds a rejection the screen did not predict. `select --confirm drop` walks a
  large pool for that reason; the deeper fix is to gate the stopped lens in the
  seed itself (the wide's pass-2 evaluation) or to teach the chief solver the
  stop's pupil directly. The current manual is [seed.md](seed.md); the method
write-up of the varifocal workflow is
[methods/varifocal-seed.md](methods/varifocal-seed.md). When the code lands,
this file is merged into `seed.md` and removed.

The revision exists because `seed` accumulated too many concerns (draw, repair,
gates, cascade, families, saving, campaigns, selection) behind one flat option
set, and because the varifocal workflow (one prescription, positions derived by
the cam) needed rules the command left to the document author.

## Sub-commands

```
rayweave seed run      # one draw → one document on stdout
rayweave seed sweep    # a chunk campaign → summary on stdout, chunk files on disk
rayweave seed select   # global families → N starts + a handover document on stdout
rayweave seed          # usage error
```

The first argument after `seed` selects the sub-command. A document on stdin is
the input of `run` and `sweep`; `select` reads a campaign directory instead.

### `seed run`

One draw, one augmented document. Flags (the YAML below is the complete
interface; the flags are the common knobs):

```
--draws N --keep N --sampler NAME --box MODE --jitter F --scramble N
--grid-rays N --score MODE --min-throughput R --efl-tolerance R
--max-track MM --min-gap MM --max-gap MM --min-edge MM
--back-focus MM --back-focus-tolerance R --back-focus-kind K
--confirm keep|drop --device MODE --workers N --save PREFIX
--verbose --log FILE --glass-dir DIR
```

### `seed sweep`

Draws a sequence of chunks over the same box, each with its own Sobol digital
shift, and writes one document and one seed set per chunk. It reuses `run`'s
settings and overrides only what it needs:

```
--chunks N | --hours H --out DIR --resume [--draws N] [--keep N]
--scramble N --device MODE --workers N --verbose --log FILE --glass-dir DIR
```

- Chunk `i` uses `scramble + i − 1`; the effective base is written back into the
  summary.
- `resume` (default on) skips a chunk whose `result-cN.yaml` is non-empty.
- SIGTERM stops after the current chunk; the summary and every finished chunk
  are kept.
- stdout carries `seed_sweep_result` (chunks run/skipped, draws, feasible,
  families, best per chunk, the effective scramble base, the files).

### `seed select`

Reads a campaign directory (`result-c*.yaml` for the scores, the saved seeds
for their prescriptions), clusters globally, selects N starts and emits a
document the next stage consumes:

```
--dir DIR | --from DIR --out DIR --n N --max-score F
--fingerprint NAME --confirm keep|drop --min-cluster N
```

- Families are the seed's own rule: the wide power-sign pattern (with the stop
  marker, below) groups the candidates, then HDBSCAN splits each group.
- `--max-score` drops seeds above the score before the family round-robin.
- `--confirm` runs `chief --all-configs` and drops the seeds it rejects, filling
  the quota from the next candidates.
- The selected files and `selection.csv` go to `--out`; stdout is the
  **handover document** (below), ready for `escape`/`pso`.

## YAML schema

```yaml
optimization:
  seed:
    draws: 500000
    keep: 20
    sampler: sobol          # sobol | uniform | lhs
    box: bounds             # bounds | jitter
    jitter: 0.3
    scramble: 1             # digital shift; chunk i = scramble + i - 1
    score: {mode: grid, grid_rays: 32}
    repair:
      close_curvature: 0    # 0 = the last active curvature of config 0
      stop:
        materialize: true   # a virtual pupil becomes a real stop at save
        place: pupil        # pupil | gap
        anchor: rear        # rear | front
        surface: 0          # 0 = search every air gap
        fraction: 0.5
      paraxial: {enabled: false, gap_surface: 0, iterations: 3}
      thickness: false
    gates:
      efl: {tolerance: 0.01, by_config: {tele: 0.05}}
      epd: {tolerance: 0.05, stop_margin: 1.0}
      throughput: {min: 0.9}
      track: {max: 300}
      gap: {min: 0.2, max: 100}
      edge: {min: 0.5}
      back_focus: {target: 0, tolerance: 0.05, kind: target}
      back_focus_by_config: {tele: {min: 5, max: 100}}
      ray_configs: []
    cascade:
      stages: 2
      keep: 300
      shrink: 0.5
      polish: {top: 40, iters: 6, step: 0.03}
    cluster:
      enabled: true
      min_size: 0
      min_samples: 0
      epsilon: 0
      allow_single: true
      whitening: true
      fingerprint: ""       # "" = powers; wide_powers+gaps adds the air gaps
      max_points: 20000
    confirm: keep
    device: {mode: auto, allow_software: false, adapter: ""}
    workers: 10
    sweep: {chunks: 0, hours: 0, out: "", resume: true}
    output: {save: "", log: "", cpuprofile: "", memprofile: ""}
```

There is no backward compatibility. A document that still uses the old flat
keys (`samples`, `top_n`, `pass`, `coarse_rays`, …) is rejected by `seed` with a
message naming the replacement. Other commands keep parsing the document (their
sections are unchanged); only `seed` owns this schema.

## Enforced document rules

1. **Config 0 is the wide end.** It must be active and have the smallest |EFL|
   target among the active configs (a tie is allowed). Otherwise `seed` errors.
   There is no `pass`/`lead` option: the drawn config is `configs[0]`, always.
2. **Every other config is cam-derived.** With two or more active configs, every
   non-zero config must appear in `cam.targets`; config 0 must not. The cam's
   EFL target must agree with that config's `efl` constraint. With one config
   there is no cam requirement.
3. **Only config 0's variables are drawn.** Variables that target another
   config are kept in the document (they are the next stage's design freedom)
   but never sampled by `seed`. This is what lets a saved seed carry the tele
   gaps as variables without a re-seed disturbing them.
4. **The stop is physical in the output.** When `chief.pupil_model` is a virtual
   entrance pupil, `seed` materializes it with the same solver as
   `rayweave stop` (`internal/stop`), after the cam: cam → stop → save. The
   saved document has the stop surface inside an air gap, `chief.stop_surface`
   set and no pupil model. A sample whose pupil cannot be materialized (no air
   gap, a fold, an image-space pupil) is rejected (`stop:<config>`).

## What the saved seed contains

- The prescription with the cam's long-position airspaces **as variables**:
  `t_a<surface>` (config `<long>`, thickness) and `t_bfd`, bounds
  `gates.gap.min .. cam.max_airspace`. The wide gaps (`w_a*`, `w_bfd`) are
  wide-only: if the input bound them to both positions, the save splits them.
- `optimization.cam_solve: false`, because the cam's result is now a variable
  value; a later `optimize`/`escape` must not re-solve over it.
- The physical stop (above) and one clear aperture per element (the largest beam
  any position needs), marked `auto_aperture`.
- `seed_result` with the candidates, families and the power pattern below.

## The power pattern carries the stop

The family key is the wide config's element-power sign pattern with an `S`
inserted at the stop's gap:

```
powers:  - - + + + + - +
stop between element 2 and 3:   --S++++-+
```

`S` is placed from the materialization report's `PreviousSurface`: the number of
elements in front of the stop. A front stop puts `S` first, a rear stop last, and
a document without a stop has no `S`. Two lenses with the same powers and a
different stop gap are different families.

## The handover document (`select`'s stdout)

```yaml
configs: …                    # the rank-1 seed, cam_solve off, stop present
optimization: …               # full variable set and constraints
seed_selection_result:
  n: 300
  fingerprint: wide_powers+gaps
  max_score: 5000
  seeds:
    - file: c838-s0.yaml
      score: 59.27
      family: 21
      pattern: --S++++-+
      variables:                 # the same shape as global_result.minima[].variables
        - {name: r1, config: wide, surf: 1, param: curvature, after: -0.0110}
        - {name: t_a2, config: tele, surf: 2, param: thickness, after: 11.90}
        - {name: ep, param: pupil_model_axial_position, after: 19.9}
```

`select` adds what the next stage needs and removes what would fight it:

- `rim_gap >= 0.2` (`{kind: inequality_lower, measure: rim_gap, surface: i}`) on
  every internal air gap of every config;
- the EFL constraints as they are;
- no `cam:`/`cam_solve` (the long-position gaps are variables now).

## Multi-start consumers (`escape`, `pso`)

- If the input carries `seed_selection_result.seeds[]`, the workers start from
  those points instead of the document's single variable vector. `--seeds N`
  uses the first N; `--no-seeds` ignores the list.
- Worker `w` starts from `seeds[w mod N]` (plus `initial_perturb`), and after its
  cycle takes the next unused seed before continuing from its own best point.
- `pso` initialises each worker's swarm around its seed.
- The variable names/params/surfaces must match the document's variable
  definitions, and every value must lie inside its box; a mismatch is an error.

## Determinism

- The same `scramble` base, draws, cascade settings, binary and device reproduce
  a chunk; the files differ only in metadata timestamps.
- Chunk `i` is `scramble + i − 1`: extending a run from N to 2N chunks keeps the
  first N unchanged, provided the base is the same (the summary records it).
- Changing `draws` changes the cascade's split (`draws/stages`), so it does not
  reproduce a prefix of the previous run.

## Test plan

Schema and rules (unit, `cmd/rayweave`):

- old key (`samples`, `top_n`, `pass`, …) → explicit error naming the replacement;
- config 0 inactive / no EFL target / not the smallest |EFL| → error;
- ≥2 configs: a non-zero config without a cam target, config 0 as a cam target,
  or a cam target disagreeing with the `efl` constraint → error;
- one config: no cam requirement;
- variables targeting a non-zero config are not drawn.

Pattern and fingerprint (`internal/seed`):

- `S` inserted at the stop's gap (front, interior, rear, no stop);
- two identical power vectors with different stop gaps are different patterns;
- `wide_powers+gaps` appends the wide config's internal gaps (already covered).

Save path (`cmd/rayweave`):

- a saved seed has the stop surface between two real surfaces inside an air gap,
  `chief.stop_surface` set and no pupil model;
- the long-position gaps are variables with the cam's values and the wide gaps
  are wide-only;
- `cam_solve` is off;
- the stop's `S` position equals the saved stop's `PreviousSurface` count.

Sweep (`cmd/rayweaver`):

- two chunks write `result-c1/2.yaml`, `c1/c2-s*.yaml` and a summary; chunk 2
  resumes (skips) on a second run;
- the summary carries the scramble base and the chunk list.

Select (`cmd/rayweave`):

- the stdout document parses as a `seed`-compatible document with
  `seed_selection_result.seeds[].variables` matching the variable definitions;
- the score cap and the `chief` filter are honoured;
- the selected files and `selection.csv` match the list.

Multi-start (`cmd/rayweave` / `internal`):

- N < workers and N > workers assign seeds deterministically;
- a variable mismatch or an out-of-box value is an error;
- `--no-seeds` restores the single-start behaviour.
