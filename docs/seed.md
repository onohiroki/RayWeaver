# `rayweave seed` — sampled initial solutions, clustered by element power

`seed` draws the optimization variable box of a lens, repairs each draw into a
usable first-order layout, **gates** it on the first-order targets and track,
scores the survivors on a real-ray spot, and groups them into **solution
families**. It never runs a merit optimisation: the output is a set of diverse
starts for `optimize` / `escape` / `pso`.

Three sub-commands name the task:

```sh
rayweave seed run    < lens.yaml > seed.yaml      # one draw, one document
rayweave seed sweep  --chunks N --out DIR < ...   # a chunk campaign
rayweave seed sweep ... | seed merge ... | rayweave seed select   # families → N starts
rayweave seed                                     # usage error
```

A bare `rayweave seed` is an error: the option surface is wide enough that the
task has to be named. The design rationale is in
[seed-redesign.md](seed-redesign.md); the varifocal workflow it was built for is
written up in [methods/varifocal-seed.md](methods/varifocal-seed.md).

## `seed run`

`run` draws once and writes an augmented document to stdout. The drawn config is
**config 0**, always. With two or more active configs the other positions are
derived from it by the cam: they are not sampled, and their airspaces are solved
for their own EFL targets.

### Document rules (enforced, not options)

1. **Config 0 is the wide end.** It must be active and have the smallest |EFL|
   target among the active configs (a tie is allowed). Otherwise `seed run`
   errors and names the configs involved. There is no "which config is drawn"
   flag.
2. **Every other active config is a cam target.** It must appear in
   `cam.targets` with an EFL that agrees with its own `efl` constraint (within
   1e-6 relative). Config 0 must not be a cam target — its airspaces are
   sampled, not solved.
3. **A single-config document** has no cam requirement. `repair.paraxial` is its
   counterpart: a group curvature solve for the EFL and one airspace for the back
   focal distance.

## YAML

The complete input is the `optimization.seed` section; the flags are overrides
of it, and only the flags actually given are written back.

```yaml
optimization:
  seed:
    draws: 500000
    keep: 20
    sampler: sobol          # sobol | uniform | lhs
    box: bounds             # bounds | jitter
    jitter: 0.3             # box jitter only
    scramble: 1             # digital shift; chunk i = scramble + i - 1
    score:
      mode: grid            # grid | fan
      grid_rays: 32
      grid_outer: interior  # interior | rim (rim = the device kernel's layout)
      vignetting: drop      # drop | remap (remap = the device kernel's layout)
      field_aim: solve      # solve | rescale (rescale = the device kernel's aim)
    repair:
      close_curvature: 0    # 0 = the last active curvature of config 0
      stop:
        materialize: true   # materialize the declared entrance pupil as a rigid stop
        place: pupil        # pupil | gap
        anchor: rear        # rear | front
        surface: 0          # 0 = search every air gap
        fraction: 0.5
      paraxial: {enabled: false, gap_surface: 0, iterations: 3}
      thickness: false
    gates:
      efl: {tolerance: 0.01, by_config: {tele: 0.05}}
      epd: {tolerance: 0.05, stop_margin: 1.0}
      vignetting: {min: 0.5}  # warn when the saved lens clips more (no gate)
      margin: 0                # gate boundary allowance (the device screen uses 0.1)
      track: {max: 300}
      gap: {min: 0.2, max: 100}
      edge: {min: 0.5}
      rim: {min: 0.2}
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
    confirm: keep           # keep | drop
    device: {mode: auto, allow_software: false, adapter: "", confirm_band: 0.1,
             screen_margin: 1.10, screen_rings: 3, screen_spokes: 8, confirm_field: true}
    workers: 10
    sweep: {chunks: 0, hours: 0, out: "", save: "", resume: true, chunk_start: 1}
    select: {n: 300, max_score: 0, confirm: keep}
    output: {save: "", log: "", cpuprofile: "", memprofile: ""}
```

There is **no backward compatibility**. A document that still uses the old flat
keys (`samples`, `top_n`, `mode`, `coarse_rays`, `rays`, `pass`, `confirm_keep`,
`min_throughput`, `thickness_repair`, …) is rejected by `seed` with a message
naming the replacement. Other commands still parse the document; only `seed` owns
this section, so the check is local to the command rather than a global
`KnownFields`. An unknown key is also an error.

`gates.throughput` was removed: the evaluation no longer clips on apertures (see
*What a sample goes through*), so a survival fraction is 1 unless a ray misses a
surface, and that case is the `rays` rejection. The written lens is measured at
save time instead (`min_vignetting`, `gates.vignetting.min`). A document that
still carries the key is rejected and says so.

### Aligning the evaluation with the device ray kernel

The device screen measures a layout more simply than the CPU: it has no
clear-aperture diameters, samples a 3×8+1 polar grid whose outer ring sits on the
pupil rim, maps a field's vignetting ellipse instead of clipping it, aims the
chief by rescaling the direction instead of solving the field angle, and keeps a
10 % margin on every gate. Each of those is a setting on the CPU side, so a run
can be measured the way the device measures it:

```yaml
chief: {num_rings: 3, num_spokes: 8}
optimization:
  seed:
    score: {grid_rays: 25, grid_outer: rim, vignetting: remap, field_aim: rescale}
    gates: {margin: 0.1}
```

The zero/default value of every one keeps the document's own behaviour
(`interior`, `drop`, `solve`, margin 0). The apertures are always open in the
seed's evaluation — that is not a setting: the kernel cannot clip them, so a CPU
run that gated on the survival would be judging a different bundle.

Two numbers the alignment depends on are not free settings. The field height the
grid is judged on is the **chief ray's** hit at the reference surface, traced
leniently (a missed surface is skipped) — that is what `chief`'s `Result.ImageHeight`
is, and `field_aim: rescale` aims the same ray. The kernel's 25-ray model still
cannot settle a **comatic** field (its chief can be on the declared height while
the bundle's centroid sits percent away), so a field whose centroid misses is
deferred to the CPU instead of judged (`screenDeferRatio`: more than ten times
outside the tolerance is rejected, because the CPU rejects those too). The
first-order repair of the first pass runs on the device as well
(`internal/seedgpu.FirstOrder`: the closing-curvature search and the reduced
least squares, ported number-for-number); a document outside that kernel's shape —
an explicit closing curvature, an asphere, more than 16 curvature variables —
falls back to the CPU repair per sample, and `RAYWEAVE_SEED_CPU_PREP=1` forces it.

## What a sample goes through

1. **Draw** — one point of the active variable box of config 0. Variables that
   target another config are kept in the document (they are the next stage's
   design freedom) but never sampled.
2. **Repair** (each step is skipped when it does not apply):
   - **closing curvature** — one curvature is solved from the drawn config's
     paraxial EFL, so every sample reaches its target focal length instead of
     being rejected for a random one (`repair.close_curvature`, 0 = the last
     active curvature variable);
   - **cam** — the airspaces of every cam target are solved for that position's
     EFL, with the image plane either held or solved;
   - **thickness** — active element thickness variables grow until every edge
     meets the gate's floor (`repair.thickness`);
   - **paraxial** (single config only) — adjust one curvature for the EFL
     target and set `repair.paraxial.gap_surface` thickness to the paraxial
     back focal distance, so the paraxial focus coincides with the image
     plane. Samples whose paraxial focus would form in front of the image
     plane, or cannot be placed on the image plane within the gap bounds, are
     rejected (`repair.paraxial`).
3. **Stop** — a declared entrance-pupil plane becomes a real plane stop on the
   sampled layout, and the cam then solves the remaining positions on that answer
   (`repair.stop`). The stop is materialized first because it shifts the document
   frame (a front stop becomes the new first surface), and the cam targets the
   image plane's Z; the stop the pass gates is the stop the save writes.
4. **Gates** — `gates.*`: EFL (per config), entrance-pupil diameter, total
track, airspace bounds, glass edge, back focal distance (per config), and the
real-ray gate (`gates.ray_configs` restricts it). `gates.margin` (default 0)
lets a gate sit that far outside its limit before it rejects, which is how the
device screen judges (0.1). The evaluation **does not clip on clear apertures**
(the device ray kernel has none): a ray is lost only when it misses a surface or
cannot refract, which is the `rays:<config>/<field>` rejection. `gates.throughput`
is therefore gone; the written lens's survival is measured at save time (step 6)
and reported as `min_vignetting`. The outermost field
   (largest declared image height, else finite-conjugate height, else field
   angle) is judged again after its chief grid: its chief ray must reach the
   reference surface, an `image_height` field must resolve to the declared
   height, and the chief must land on the declared side of the axis. A reversed
   image (`height_flip:<config>/<field>`) or a lost chief (`chief:<config>/<field>`)
   is rejected before the save.
   The glass-edge gate and the clear-aperture rim gate ask different questions:
   `edge` is the axial thickness left at the glass edge of one element, `rim` is
   the axial clearance between two elements at their shared rim (the same
   `min_rim_gap` `zoom` reports, see
   [merit-and-constraints.md](merit-and-constraints.md)). Both are measured at
   the radius the beam reaches — the grid's per-surface extent, the same number
   the device screen reports as `hmax` — because an aperture is sized to the beam
   afterwards; the elements the document names with an `edge_thickness`
   constraint are judged at `gates.edge.min` (default 0.1 mm, 0 = no gate). A
   fan score (no grid) falls back to the declared/prescribed radius.
   `gates.rim.min` defaults to 0.2 mm and 0 turns the gate off. The rim is
   measured at save time on the sized diameters (step 6), because it depends on
   them; a pair whose document declares no diameter is not judged (there is no
   rim to measure yet).
5. **Score** — the pupil-grid spot RMS (or the 3-ray fan with
   `score.mode: fan`).
6. **Size, adjust and measure the apertures** — the saved document's diameters
   are sized from its own beam envelope (*Apertures are not a gate*), then:
   - **the glass edge is brought back to the floor by shrinking the aperture**,
     never below the beam the element has to pass (a smaller rim has more glass,
     and an aperture does not enter the first order, so no EFL or cam re-solve is
     involved);
   - the **rim clearance** is measured on the final diameters. A pair below
     `gates.rim.min` is **repaired** — the air gap is opened by the deficit and
     the derived position is solved again for its EFL target with that gap held,
     because the sagitta difference is fixed by the clear diameters and the
     curvatures and the vertex gap is the only term that can move. A seed whose
     gap cannot be opened (the drawn position's gaps are the sampled design, or
     the cam cannot reach the EFL with the gap held) is rejected as
     `rim:<config>/<surface>`;
   - the **glass edge is measured again on the final diameters and recorded**:
     below `gates.edge.min` the seed is not a usable start, so it is not
     written and not recorded, and the campaign summary counts the rejection
     (`rejected.edge`). The value is design freedom for the next stage, but a
     start the next stage would have to rebuild is not a start;
   - the **prescribed-pupil survival is measured on the written lens** (real
     stop, sized diameters, clipping on — the number `zoom` reports per field)
     and judged the same way: below `gates.vignetting.min` (default 0.5) the
     seed is not usable, so it is neither written nor recorded and the summary
     counts `rejected.vignetting`. The cascade does **not** rank on the rim: a ranking term
     was measured and removed (3.2× CPU, 30× GPU per chunk, no seed recovered),
     because the pool has no sample near the floor for a polish step to reach.

## What the saved seed contains

A seed is handed to `optimize` / `escape` / `pso`, so the document it writes is
already the next stage's input:

- **The long positions' airspaces are variables.** Every cam surface of every
  non-zero config becomes a local `thickness` variable of that config, at the
  cam's value, with the seed's airspace bounds (`gates.gap.min` to
  `cam.max_airspace`, or `gates.gap.max` when the cam has no ceiling). A
  back-focal airspace takes the camera window from `gates.back_focus_by_config`
  when it is declared.
- **The wide gaps stay the wide end's.** A variable that bound an airspace to
  both positions is split: the drawn config keeps its own copy at the sampled
  value and the declared bounds, the long positions get their copies at the cam's
  values. Element thicknesses stay shared — one piece of glass has one thickness.
- **The cam is gone.** `cam:` is dropped and `optimization.cam_solve` is off, so
  a following `optimize` cannot re-solve over the airspaces the seed chose.
- **The stop is physical and rigid.** When the drawn config declares
  `chief.pupil` in `entrance_pupil_position` mode, the seed converts it with the
  same solver as `rayweave stop`: `chief.pupil` is rewritten to
  `aperture_stop` naming a plane inside an air gap. The stop is one piece of
  hardware: its rear offset is constant in
  every config, its diameter is one shared variable bound across configs, and the
  front air gap carries the position freedom. The handover keeps that stop (it
  does **not** restore a free entrance-pupil variable): the pupil
  position is a consequence of the geometry the seed chose, so `escape`/`pso`
  cannot search unreachable pupils. The wide position gets an
  `entrance_pupil_diameter = 8.75` equality constraint (weight 1000); the tele
  F-number is free, and `seed select` drops an inherited EPD target from every
  other position rather than leaving it to fight the shared diameter. The drawn
  position sizes the iris, so the handover writes its diameter onto every config
  and the document describes the same hole the variable drives. The aperture
  spec is dropped at the same time: the stop's fixed diameter is the
  brightness, and a `chief.aperture` would re-solve the hole in each position
  (two diameters for one iris). A sample whose
  pupil cannot be placed in an air gap in every config is rejected
  (`stop:<config>` / `stop_fit:<config>`). The `rim_gap` constraint measures
  the element clearance across the stop (see
  [merit-and-constraints.md](merit-and-constraints.md)).
- **Sized clear apertures.** Every fit-managed surface (the elements and the
  air gaps between them) gets a fixed `diameter` from the saved beam envelope,
  not only grown from the template; a surface whose input already declares a
  diameter and the materialized stop keep their declared diameters.

## Families: the element-power pattern

Families are the drawn config's **element paraxial power signs**
(`+−+-…`, `0` for a flat element), not the raw curvatures: a family is a lens
*form*, and the DLS can move every curvature inside it. Two mechanisms widen the
key when a form alone does not separate lenses:

- `cluster.fingerprint: wide_powers+gaps` appends the drawn config's internal air
  gaps, because a zoom shares its curvatures between positions and only the
  airspaces the cam solves tell one zoom from another.
- A physical stop is part of the design: the pattern carries an `S` at the
  stop's gap (`--S++++-+` for a stop between elements 2 and 3), so two otherwise
  identical prescriptions whose iris sits in a different airspace are different
  families. The marker is the element count in front of the gated stop
  (`paraxial.ElementCountBefore`); a front stop puts `S` first, a rear stop last.
  A document whose stop is not materialized (no declared entrance-pupil plane,
  no physical stop) has no `S`.

Inside each pattern group, HDBSCAN (`cluster.*`) splits the group; a family is
reported with its size, best member, centre, spread and stability.

## Selection

`keep` seeds are chosen in this order:

1. the best candidate of every family (families ordered by their best score),
2. the member closest to each family's centre,
3. a round-robin of the remaining members, best family first,
4. noise candidates by score, then anything left by score.

The kept list is sorted by score. With `cluster.enabled: false` the seeds are
simply the `keep` best scorers.

That list is an **order**, and the walk to the handover continues down it past a
drop: the CPU confirmation and the save filter can each reject a seed (the
CPU's grid disagrees, or the written geometry collides), and the pool behind the
quota holds far more seeds than the quota. On the 35-70 mm campaign (5 M draws)
a chunk's 20 selected seeds became 5 usable ones when the walk stopped at the
first drop, and 18 when it continued (four times the quota at most, one geometry
build per extra candidate: 34.9 s to 41.9 s). Shrinking the clear apertures to
meet the rim floor was measured beside it and is neutral once the walk can fill
the quota (17 against 18 usable): the aperture is not what the quota was losing.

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
    rim:tele/2: 12
  params:
    sampler: sobol
    box: bounds
    draws: 10000
    keep: 10
    scramble: 1
    score_mode: grid
    grid_rays: 16
    grid_outer: interior      # the device-aligned evaluation uses rim/remap/rescale
    vignetting_mode: drop
    field_aim: solve
    gate_margin: 0
    min_vignetting: 0.5       # the save warns below it; not a gate
    device_confirm_band: 0.1  # a screen miss within this band goes to the CPU
    device_screen_margin: 1.10 # how far outside a limit the screen rejects
    device_screen_rings: 3    # the screen's pupil grid (rings x spokes + 1)
    device_screen_spokes: 8
    device_confirm_field: true # hand a missed field height/chief to the CPU
    efl_tolerance: 0.01
    epd_tolerance: 0.05
    stop_margin: 1.0
    max_track: 350
    min_gap: 0.05
    min_edge: 0.1
    min_rim: 0.2
    thickness_repair: false
    max_points: 20000
    cluster: true
    cluster_fingerprint: ""
    min_cluster_size: 9
    min_samples: 9
    allow_single_cluster: true
    whitening: true
    draw_config: wide         # config 0: what the samples drew
    confirm: keep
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
      max_spot_rms: 0.0298
      min_edge_thickness: 0.51  # glass edge at the written diameters (mm)
      min_edge_config: wide
      min_edge_surface: 3
      min_vignetting: 0.94      # prescribed-pupil survival of the written lens
      min_vignetting_config: tele
      min_vignetting_field: 2
      variables:
        - {name: s1_curvature, param: curvature, surf: 1, value: 0.00412}
      file: seed0.yaml          # only with --save (seed0.svg for --save seed.svg)
```

`funnel` counts samples that passed each stage (`rays` is the real-ray grid), and
`rejected` counts them by the gate that stopped them, so a run that finds no seed
says why. A candidate saved with a glass edge under `gates.edge.min` says so on
stderr (and in the log) and carries the number in `min_edge_thickness`.
`best_index` is the position in `candidates[]` (0 = the best seed); the sampler
position is `candidates[0].sample_index`. `candidates` lists the kept
seeds; each is a start for `optimize` / `escape`, not a converged design.

`clusters[].candidates` lists the **kept** seeds of that family (sample
indices), not every member; the full membership would bloat the document.
`clusters[].best_index` / `best_score` are the sampler index and score of that
family's best member, which selection step 1 always keeps.

If **no** candidate passes every gate, `kept` is 0, `candidates` is empty,
`first_feasible_index` is `-1`, and the output document's `configs[].surfaces`
is the input unchanged. `seed_candidates` carries the same run's usable
seeds in the compact record form a sweep streams (a single run has no chunk
number).

`--save PREFIX` writes every usable kept seed to `PREFIX0.yaml`, `PREFIX1.yaml`,
and records the file in `seed_result.candidates[].file`; a kept seed that fails
the document floors on the written lens is reported in the candidate `why`
instead and is not written. A `.svg` PREFIX
(`--save seeds/seed.svg`) writes `seed0.svg`, `seed1.svg`, … instead: each is a
lens drawing with rays and the pipeline document embedded in its `<metadata>`
(the same container `plot` and `escape --save` write). The rays come from the
same clear-aperture fit `vignette` runs: the drawn diameters and the per-field
vignetting are the ones `vignette` would report, so the diagram matches
`vignette | trace | plot` instead of an unvignetted fan (a field the system
cannot form is dropped with a warning). Every tool that consumes a seed
(including `seed select`) unwraps the embedded document, so the two forms are
interchangeable. `--log FILE` writes a JSONL copy of the progress stream.

## `seed sweep`

A campaign is many draws over the same box with different digital shifts. It used
to need a shell loop; `sweep` is that loop:

```sh
rayweave seed sweep --chunks 200 --draws 500000 --keep 20 --out campaign \
    --device gpu < zoom.yaml > campaign-summary.yaml
```

- Chunk `i` runs `seed run` with `scramble + i − 1`, writes `cN-sM.yaml` for its
  usable seeds, appends to `campaign.jsonl`, and streams the campaign document on
  stdout. Here `i` is the **global** chunk number: a run that starts at
  `chunk_start` numbers its chunks from there (see below).
- `--save PREFIX` names the per-chunk seed prefix (default `c%d-s`, a template
  whose `%d` is the global chunk number). `--save c%d-s.svg` writes
  `cN-sM.svg` embedded-document drawings with rays. Only a usable seed is
  written: the file set and the record stream are the same seeds.
- stdout is the campaign document, written as the run goes: the input, then
  `seed_candidates` (one flow-style line per usable seed, carrying its variable
  vector), then `seed_sweep_result` (including the absolute `out_dir`) at the
  end. A resumed or appended run streams the records the log already holds and
  then the new chunks, so its stdout is the campaign, not only this run. Pipe it
  into `seed select`, or merge several shards first.
- `--resume` (default on) skips a chunk already recorded as a `chunk` event in
  `campaign.jsonl` (legacy `result-cN.yaml` files are also recognised), so
  extending a campaign from N to 2N chunks keeps the first N unchanged.
- SIGTERM stops the loop after the chunk in flight; finished chunks and their
  streamed records survive (the log is written as each chunk completes).
- `--hours H` stops starting new chunks after the budget; `--chunks 0` means
  "until the budget".
- Settings the flags do not name come from the document, as in `run`.
- `--chunk-start N` (or `sweep.chunk_start`) is the first global chunk number of
  the run; the digital shift is `scramble + N − 1`, so the chunk a given global
  number names is always the same sample block. Chunks that already exist in
  `--out` are still skipped by `--resume`.
- `--append N` runs N chunks after the highest completed chunk recorded in
  `--out` (read from `campaign.jsonl` — or the `--log FILE` given — or the legacy
  `result-cN.yaml` files), and needs no `--chunks`. This extends a finished
  campaign in place, and the stdout document keeps the union of the chunks it did
  not run.
- `--node-index` / `--node-count` shard a campaign: with `--chunks M` a node runs
  the contiguous range `node-index*M+1 … (node-index+1)*M` (0-based; an explicit
  `--chunk-start` wins). Each node writes its own `--out` directory and streams
  its own document; `seed merge` unions them afterwards.

**Non-overlap** rests entirely on disjoint global chunk ranges: chunk `i` always
uses `scramble + i − 1`, so two runs sample the same points exactly when their
global ranges overlap. Appending and sharding keep the ranges disjoint by
construction; nothing else has to be coordinated.

A distributed campaign — one directory per node, aggregated after the fact:

```sh
rayweave seed sweep --chunks 50 --chunk-start 1  --out campA < lens.yaml > a.yaml
rayweave seed sweep --chunks 50 --chunk-start 51 --out campB < lens.yaml > b.yaml
rayweave seed merge --in a.yaml --in b.yaml | rayweave seed select --n 300 > handover.yaml
```

`--node-index` / `--node-count` is the same split without computing the start by
hand (`--chunk-start` is only for unequal or resumed ranges).

stderr and the log are JSONL events. The stream is deliberately small:

- `sweep_start` once, with the requested/effective device, adapter, reason,
  `hardware_gpu`, worker count, `GOMAXPROCS`, draws/keep/chunks/hours, out dir and
  scramble base;
- one compact `chunk` record per completed chunk (`chunk`, `scramble`, `draws`,
  `feasible`, `clusters`, `selected`, `usable`, `rejected`, `best_score`) —
  `--resume` reads these;
- one `seed` record per usable seed, carrying the whole record the stdout line
  carries (score, measurements, pattern, powers, gaps, variable vector, file);
- a final `sweep` summary.

stdout is the campaign document: the input, one `seed_candidates` flow-style
line per usable seed, and a `seed_sweep_result` summary (including `out_dir`):

```yaml
seed_candidates:
  - {chunk: 3, sample_index: 5018312, score: 3283.98, saved_spot: 0.031, max_spot: 0.44,
     pattern: --++S++++, edge: 1.30, edge_at: wide/15, vig: 1, rim: 0.21, rim_at: tele/2,
     stop_surface: 18, stop_diameter: 13.75, pupil: -0.5,
     powers: [...], gaps: [...], x: [...],
     lenses: [{config: wide, surfaces: [{id: 1, type: sphere, c: 0.00478, t: 17.9, d: 124.7, nd: 1.5168, vd: 64.17}, ...]}, ...]}
seed_sweep_result:
  chunks: 200
  skipped: 0
  samples: 100000000
  feasible: 4211
  families: 1832
  selected: 4000
  usable: 3120
  rejected: {rim: 880, edge: 62, vignetting: 18, field: 3}
  best_score: 12.16
  scramble_base: 1
  out_dir: /abs/path/to/campaign
```

Each record carries the lens the save wrote (`lenses`: the sized apertures, the
repaired rims and the solved cam, per config, with the material and the stop
marker), the catalog entries the solve resolved (`glasses`), the sampled pupil plane
(`pupil`) and the variable vector `x`. The campaign document plus those fields
rebuilds the saved document, so `seed select` does not read the cN-sM files and
`--save` is only useful for inspection. `saved_spot` is the worst field RMS of the
grid the usability check traced (the written stop and diameters); it ranks a
campaign better than `score`, which is the coarse pre-save grid.

`usable` is the number of records `seed_candidates` carries: a seed the save
could build that then meets the document's own floors on the written lens
(`gates.edge.min`, `gates.vignetting.min`, the rim floor, and a field height every
config can form). `selected` is how many the family selection handed to the save,
and `rejected` says where the difference went, keyed by the gate family that
dropped it. `keep` is the knob that sets the pool: measured on the 35-70 mm
f/2.8 document, one 10 M-draw GPU chunk with `keep 20` took 65 s and produced
19 usable starts, and `keep 40` took 67 s and produced 36 (+3 % wall, +89 %
starts), because the extra seeds are sized and rejected in the same walk. A seed that is only nearly usable is not recorded: the tally is the
campaign's answer to why a family is missing. A recorded seed carries its own
measurements (`edge`, `vig`, `rim`, `saved_spot`) for the selection to rank and
filter on.

## `seed glass`

A lens whose elements carry model glasses (`material: {nd: …, vd: …}` with `nd`
and `vd` optimization variables) has no real dispersion, so a final design must
swap those models for catalog glasses. `seed glass rank` proposes the swaps,
`seed glass sweep` evaluates them, and `seed glass select` / `seed glass assign`
apply a chosen set:

```sh
rayweave seed glass rank --glass-file ~/catalogs/NIKON-HIKARI.agf --count 6 \
    < lens.yaml > ranked.yaml
# edit optimization.seed.glass.candidates by hand (drop glasses, add others)
rayweave seed glass sweep --draws 200 --chunks 4 --keep 10 --out glass-camp \
    --save glass-camp/best < ranked.yaml > glass-result.yaml
```

**`seed glass rank`** finds every element whose `nd` *and* `vd` are free (a
shared variable bound across the positions or a local variable in the drawn
config), and writes one `optimization.seed.glass.candidates` slot per element:

```yaml
optimization:
  seed:
    glass:
      count: 6
      metric: ndvd
      candidates:
        - slot: s3
          surface: 3
          config: wide
          bindings:                 # the same glass in every position
            - {config: wide, surface: 3}
            - {config: tele, surface: 3}
          model: {nd: 1.63854, vd: 55.42}
          glasses: [SK18, E-SK18, J-SK18, E-LAK04, LAK04, N-SK16]
          diagnostics:
            power: -0.1101
            nu: 55.42
            h_marginal: 3.246
            h_chief: -0.0297
            axial_color: -0.0209
            lateral_color: 0.0002
```

- `metric: ndvd` (default) ranks by the normalized `(nd, vd)` distance to the
  slot's model glass; `metric: sensitivity` also weights the distance by
  the slot's paraxial axial/lateral colour contribution, so an insensitive slot
  is allowed to move further in glass space.
- **Only real catalog glasses are candidates.** The slot's model glass
  is recorded as `model` (and its diagnostics) but is not in `glasses`, and a
  model entry of `glass_catalog.entries` is never offered either: a model glass
  has nothing but nd/vd, so choosing it would leave the element without real
  dispersion. `--include-model true` adds `nd:vd` to the list when a
  comparison sweep is wanted. The key is `include_model` in the document;
  `include_current` is rejected with a message naming the replacement.
- `manufacturer` (repeatable `--manufacturer`) limits the catalog.
- `diagnostics` are first-order numbers at the reference wavelength, with the
  marginal ray (entrance-pupil height `EPD/2`) and the chief ray of the widest
  field traced paraxially from the entrance pupil: `power` is the element power,
  `axial_color` and `lateral_color` its thin-element colour contributions
  (`h²φ/ν` and `h·h̄·φ/ν`).
- `--verbose` prints the per-slot ranking to stderr. Seed commands route stderr
  through JSONL, so the default is one structured `glass_rank` event per slot
  (`slot`, `surface`, `config`, `metric`, `bindings`, the model `nd`/`vd`,
  the diagnostics and the full candidate list in `top`); the rank is not
  squeezed into a `msg` string. `--verbose-format text` prints a compact table
  instead (the same table `list glasses` shows): slot, surface, bindings, and
  the model glass followed by each candidate's recomputed `nd`/`vd` and
  distance. `--log FILE` always records the structured JSONL events, even when
  stderr is the text table, so a log stays machine-readable. The document
  stores the candidate names only, so the distance and each candidate's
  `nd`/`vd` are recomputed from the loaded catalog when printed.
- The candidate names are catalog keys (or `nd:vd` if you add one by hand).
  **Edit the lists freely**: reorder, delete, or add any catalog key from the
  loaded catalog (a name the catalog does not know is accepted at sweep time and
  fails only if it cannot be resolved).
- The catalog comes from `--glass-dir DIR` (every `.agf` in the directory) plus
  the repeatable `--glass-file FILE`, written back as
  `glass_catalog.directory` / `glass_catalog.files`. A single-manufacturer AGF
  file belongs in `--glass-file`; `--glass-dir` takes a directory only.
- `--merit-cost` adds the optical-merit cost of discretising the glass, computed
  exactly as [`optimize snap`](optimize.md#snap-to-catalog-optimize-snap) does
  (one shared helper): every declared nd/vd pair is moved to its nearest
  **catalog** glass in normalised (nd, vd) space and the merit is evaluated
  before and after. It is a **diagnostic**: the lens in stdout is not snapped,
  and the section is only written when the flag is given:

  ```yaml
  seed_glass_rank_result:
    merit_cost:
      before_merit: 2.088717e-03
      after_merit: 1.386312e-01
      cost: 1.365425e-01        # after - before
      cost_pct: 6537.15         # 100*(after-before)/before
      pairs:
        - {surface_id: 3, name: LF5, from_nd: 1.56049, from_vd: 34.63,
           to_nd: 1.58144, to_vd: 40.85, distance: 0.0788}
  ```

  The cost always uses the full loaded catalog, so `--manufacturer` narrows the
  rank candidates but not the cost (a note is printed). The input needs merit
  terms; without them the command exits with the usual "no merit terms defined"
  error. `clean` removes the section with the other seed results.

**`seed glass assign`** applies an explicit choice without a sweep:

```sh
rayweave seed glass rank --count 6 --glass-file ~/catalogs/NIKON-HIKARI.agf \
    < lens.yaml | rayweave seed glass assign --set s3=E-FK5 --set s1=N-KZFS5 \
    > assigned.yaml
```

Only the named slots change: each gets the catalog glass's real dispersion and
loses its own `nd`/`vd` variables, while every other slot keeps its model glass
and its variables (so a later `optimize` can still move them). `GLASS` must be a
catalog key; an inline `nd:vd` and a `model` catalog entry are rejected because
they would leave the element without real dispersion. The slots come from
`optimization.seed.glass.candidates` when the document has a rank result, and
are discovered from the `nd`/`vd` variables otherwise.

The design EFL is restored by the same repair the sweep uses (only the declared
curvature/thickness variables move); `--adjust-efl false` keeps the shifted EFL
and `--refocus true` puts the image plane on the paraxial focus. Both read and
write `optimization.seed.glass.sweep.adjust_efl` / `.refocus`, the section a
sweep uses; a document that also carries `seed_glass_result` falls back to the
policy the campaign recorded. `--save FILE` also writes the assigned document
(`.yaml` is added when the name has no extension); stdout always carries it.
The result records what was applied and what stayed model:

```yaml
seed_glass_assign_result:
  applied:
    - slot: s3
      surface: 3
      config: wide
      bindings: [{config: wide, surface: 3}, {config: tele, surface: 3}]
      glass: E-FK5
    - {slot: s1, surface: 1, glass: N-KZFS5}
  model_slots: [s5]
```

**`seed glass sweep`** walks the Cartesian product of the slots' lists (6551
combinations for eight slots × four glasses, for example). A combination is
scored by the field-, config- and wavelength-weighted spot RMS squared over the
drawn config's design wavelengths (the first five, with their weights;
`optimization.seed.glass.wavelengths` overrides them):

```
score = Σ_configs Σ_fields Σ_λ  w_config · w_field · w_λ · (RMSλ / 1 mm)²
```

**EFL repair (default on).** Swapping glasses shifts the focal length, so each
combination first restores every config's design EFL — the paraxial EFL the
document has with its own model glasses. The repair moves only the **declared
curvature and thickness variables**: shared variables stay shared across their
surfaces and configs, local and single-config `optimization.variables` entries
count too, and `active: false` still counts because that flag is the DLS switch,
not a freeze. Each step is the least-norm change in *relative* units (1 % of a
curvature costs the same as 1 % of a thickness), clamped to the variable's
min/max, so the layout stays as close to the design as the target allows:
`layout_change` reports the RMS relative change, `efl_error` the relative
residual (zero when the variables can reach the target). `--adjust-efl false`
skips the repair and records the shifted EFL.

`--refocus` (default **false**) moves each config's image plane to the paraxial
focus by setting the thickness of the last lens surface. It is off because the
image plane is part of the design and because the paraxial focus ignores
spherical aberration: on the f28 varifocal the paraxial focus sits 2.3 mm behind
the best RMS focus, and refocusing there raised the best spot RMS from 0.233 mm
(repair only) to 0.425 mm, worse than leaving the design plane (0.280 mm). Use
`--refocus true` only when the document's image distance is a free refocus and
the paraxial focus is the intended one; a best-focus refocus belongs after the
sweep, on the saved candidates.

Each candidate records the drawn config's `focal_length` **after** the repair,
the `efl_before` value the swap produced, the two colour spans and the color
metric used by the prefilter. The result also records the phase timings
(`prepare_seconds`, `score_seconds`, `confirm_seconds`) and the device counters
(`gpu_systems`, `cpu_fallbacks`), so a CPU run and a GPU run of the same range
can be compared without external timing.

```yaml
seed_glass_result:
  sampled: 800
  prefiltered: 800
  evaluated: 800
  feasible: 800
  kept: 10
  best_index: 217
  combinations: 6551
  chunks: 4
  out_dir: /abs/path/glass-camp
  prepare_seconds: 0.2
  score_seconds: 51.0
  wavelengths: [{value: 0.00048613, weight: 1}, …]
  candidates:
    - index: 217
      score: 0.6619
      glasses: {s1: E-PKH1, s3: J-K3, …}
      max_spot_rms: 0.3066
      focal_length: 35.0002
      efl_before: 36.0436
      efl_error: 0.0000073
      layout_change: 0.0097
      axial_color: 0.7741
      lateral_color: 0.0
      color_metric: 15.48
```

**Paraxial colour prefilter.** Phase one of a chunk also measures the design
wavelengths' axial colour (BFL drift) and lateral colour (chief-ray height drift
at the widest field), and turns them into
`color_metric = hypot(axial/0.05 mm, lateral/0.02 mm)`. `--prefilter N` keeps
only the `N` best combinations of a chunk by that metric before the real-ray
spot. It is **off by default** while the metric is calibrated: the run records
`color_metric` (and `prefiltered`, the number of phase-one survivors) so a
campaign can be analysed without rejecting anything. Turning it on trades
coverage for speed: one phase-one combination costs about 1 ms, a spot
evaluation about 60 ms on the f28 budget.

**Fixed fields and the GPU.** By default each combination re-solves an
`image_height` field's angle against its own glass/EFL-repaired surfaces.
`--freeze-fields true` resolves those angles once at the base design (the rank
geometry, reference wavelength) and reuses them for every combination;
`--field-scale 0.9` scales the declared image heights before solving, so the
sweep evaluates 90% fields. Freezing removes the per-combination
`ComputeFieldGrid` call — the dominant cost of the score phase — and gives the
CPU and GPU the same launched grids. `--device gpu` is honoured only together
with `--freeze-fields true`; the CPU path (`dls.TraceFieldGrid`) is the parity
reference and the GPU path traces the same pupil cells with `TraceMerit`. A
surface with `min_glass_path`/`max_glass_path` is traced with the glass-path
check skipped on the device (`CanTraceMeritSweep`), so compare a fixed GPU run
with `--device cpu` when that gate matters. Without `--freeze-fields` the
sweep stays on the CPU and `--device` is ignored. Fixed fields are opt-in: they
can change the ranking relative to the per-combination resolution, especially
for the widest field.

**Campaign files.** A chunk covers the fixed combination range
`[(n−1)·draws, n·draws)`. With `--out DIR` each completed chunk is written to
`DIR/glass-chunk-NNNNNN.yaml`, and `DIR/campaign.jsonl` records `sweep_start`,
one `glass_chunk` event per finished chunk and a `stop` event. `--resume`
(default on) reads the finished chunk files instead of re-tracing them,
`--append N` continues after the highest finished chunk, and
`--node-index`/`--node-count` shard the chunks across nodes exactly as
`seed sweep` does. `--hours H` and SIGTERM stop between chunks; the candidates
of every finished chunk are still ranked and written. A single run needs no
`--out` and no `--chunks`: `--draws N` alone evaluates one chunk of `N`
combinations in memory and writes only the result document (plus `--save`
files, if asked).

`--verbose` reports the campaign as JSONL: one `glass_chunk` event per finished
chunk and a final `glass_sweep_result` event whose `candidates` array carries
every kept combination. `--verbose-format text` prints a compact `chunk N …`
line per chunk and the final table instead (two lines per candidate: the
numbers, then the slot/glass combination and saved file); `list seed` renders
the same table from the result document. `--log` always records JSONL, even
when stderr is the text table.

**`--save PREFIX`** writes each kept combination as a lens document
(`PREFIX<combination-index>.yaml`) with the catalog glass in place of the model
value and the repaired curvature/thickness values written into the surfaces. A bare prefix lands beside the chunk files in `--out DIR`; a prefix with
a path (`--save glass-camp/best`) is used as given. The `nd`/`vd` variables
that owned the replaced elements are removed from
that document: `applyVariables` drops a material's key when it sets `nd` or
`vd`, so leaving them behind would let the next optimization undo the glass
choice.

**`seed glass select`** reads one or more sweep result documents (stdin and/or
`--in FILE`, merged in memory) and applies one chosen combination to stdout:
the catalog glass replaces the model material, the sweep's `adjust_efl` /
`refocus` policy is replayed, and the nd/vd variables of the replaced elements
are removed. `--rank N` picks the N-th candidate in score order (1 = best, the
default) and `--index N` picks a combination by its `index` (mutually exclusive
with `--rank`; 0 is a valid index). stdout is the applied lens plus the input's
`seed_glass_result` and `seed_glass_selection_result` (the primary index, rank,
score, glasses and any saved file).

`--save PREFIX` is optional: it writes the primary lens to
`PREFIX<index>.yaml` (a format directive in PREFIX is expanded with the index).
`--save-top N` also saves the top N combinations and requires `--save`; the
primary is always part of the saved set, so `--rank 12 --save-top 10 --save
best` saves ranks 1..10 and rank 12.

**`seed glass merge`** unions the kept combinations of several sweep result
documents, for sharded or resumed campaigns:

```sh
rayweave seed glass merge --in campA.yaml --in campB.yaml > merged.yaml
rayweave seed glass select --in campA.yaml --in campB.yaml --rank 2 > selected.yaml
```

The candidates are re-ranked by score (tie by index); duplicate indices keep
the better score, and a duplicate with different glasses is an error. Counts
(`sampled`, `evaluated`, `chunks`, …) are summed, `combinations` is the campaign
product, and the input document (prescription, rank slots, catalog, wavelengths,
`adjust_efl`/`refocus`) must be identical across the sources.


**Limits.** The sweep's repair is first-order only: it restores the EFL and
focus from the declared variables, but it does not run the seed's geometry
repair, first-order gates or cascade, does not check edge thickness or
vignetting, and does not re-optimize curvatures for the spot afterwards. When a
document declares no curvature/thickness variable the EFL stays shifted and
`efl_error` says by how much; `optimization.variable_links` are not
re-evaluated (a linked parameter keeps the value the document declares). Compare the top combinations with `paraxial` and
`psf` on the saved lens, then start the next optimization from the saved
document. Without `--freeze-fields` the evaluation is CPU-only; with it,
`--device gpu` traces the fixed grids and `--workers` parallelizes the phase-one
and grid-building loops.

**Cost.** One combination costs whatever one spot evaluation costs, so the
evaluation budget (configs × fields × wavelengths) sets the per-combination
price and the number of elements sets the exponent: `k^n` combinations for `k`
candidates in `n` slots. Measured on ten CPU workers (Apple M4): about 2 ms per
combination for a single-config 6-element lens with 4 fields and 3 wavelengths,
and about 57 ms for the 8-element f28 varifocal (two configs × 13 fields × 3
wavelengths). The element count itself only adds two surfaces, so each added
element multiplies the total by `k`:

| slots `n` | 5 candidates | 3 candidates |
|---|---|---|
| 4 | 625 (≈36 s) | 81 (≈5 s) |
| 6 | 15,625 (≈15 min) | 729 (≈42 s) |
| 8 | 390,625 (≈6.2 h) | 6,561 (≈6.5 min) |
| 9 | 1,953,125 (≈31 h) | 19,683 (≈19 min) |
| 10 | 9,765,625 (≈6.4 days) | 59,049 (≈56 min) |

(Times use the f28 per-combination price of 57 ms.) The phase-one repair and
colour measurement add about 1–2 ms per combination, so a prefiltered sweep pays
that for the whole product and the spot only for the survivors: the 10-candidate
product above (100,000,000 combinations) scans paraxially in about 3 h on ten
workers and then evaluates only the per-chunk survivors. Chunking and node
shards make a long campaign resumable and allow it to be split across machines;
they do not reduce the total work. Prune each list to the candidates the
diagnostics leave plausible before starting a large sweep.



A sharded campaign runs one sweep per node, and each node streams its own
document. `merge` unions their records into the single document `seed select`
reads:

```sh
rayweave seed merge --in a.yaml --in b.yaml > campaign.yaml
rayweave seed merge --in a.yaml --in b.yaml | rayweave seed select --n 300 > handover.yaml
```

- It is a data operation, not a selection: no clustering, no thresholds and no
  geometry, so it is cheap and deterministic.
- `--in FILE` (repeatable) takes a campaign document, never a directory. stdin,
  when it carries a document, is the first input.
- Records are ordered by `(chunk, sample_index)` and a duplicate pair resolves to
  the later input, so a resumed or appended run that repeated a chunk still has
  one record per seed.
- `seed_sweep_result` is summed (`best_score` is the minimum). Merge is for
  documents covering disjoint chunks; merging overlapping documents double
  counts the summary even though the records stay deduplicated.
- The inputs must describe the same system and variable set (the configs, the
  chief block, the cam, the glass catalog and the variable declarations). Run
  settings such as a shard's first chunk differ by construction and are not
  compared.

## `seed select`

A campaign's per-chunk clustering overcounts families (the same form found in
ten chunks is ten families) and cannot choose globally. `select` reads the
campaign and decides once:

```sh
rayweave seed sweep --out campaign < zoom.yaml | rayweave seed select --n 300 > handover.yaml
rayweave seed merge --in a.yaml --in b.yaml | rayweave seed select --n 300 --max-score 5000 > handover.yaml
```

- It reads a campaign document on stdin: a sweep's streamed stdout, or the merge
  of several of them. `seed_candidates` is the candidate set (the usable seeds,
  with their scores, measurements, element powers, wide gaps and variable
  vectors); `seed_sweep_result.out_dir` is where their saved files sit, and a
  record's `file` is resolved as recorded and then beside that directory.
- A record carries the lens the save wrote (`lenses`) and the variable vector, so
  the document is rebuilt from the campaign document; the saved file (YAML or
  an embedded-document SVG) is only read for a campaign that predates the
  geometry field. The rebuilt document is what is written under `--out`.
- Records are ordered by `(chunk, sample_index)`, and `seed sweep` / `seed merge`
  have already resolved duplicates (the later record wins).
- Select settings default from the input document's `optimization.seed.select`
  and `optimization.seed.cluster` (and `glass_catalog.directory` /
  `glass_catalog.files`) when present; CLI options override, and only the
  options actually given are written back.
- `--max-score` drops the seeds above the cap before the family round-robin.
- The **global family pass** is the seed's own rule applied once: the power
  pattern (with the stop's `S`) groups the candidates and HDBSCAN splits each
  group. Families are ordered by their best member, members by `saved_spot` then
  `score`, and the walk takes **one representative per family first**, then a
  second pass, and so on: the starts are as diverse as the quota allows, and a
  family that cannot produce a start does not take another family's place. `--fingerprint wide_powers+gaps` clusters on the air gaps as well; it
  needs the campaign to carry `seed_candidates[].gaps`, which this revision
  records (an older campaign has to select on powers).
- `--confirm` runs the chief solver over every active config of each start, which
  is what `chief --all-configs` reports as an error. `keep` (default) records a
  failure in `selection.csv` and keeps the start; `drop` drops it and takes the
  next start in family order. The candidate pool the confirmation walks is
  twenty times the quota (bounded by the candidate count), because a start the
  chief solver rejects is not a start the DLS can use.
- The confirmation is **skipped when the handover does not materialize the
  stop**: the records are usable-only (the sweep judged every field of the
  written lens) and `stop.materialize: false` leaves the seed document as
  saved, so the document-level check would trace the same fields again.
  `selection.csv` then says `usable` for those starts, `ok` for a confirmed
  one and `failed: ...` for a kept failure.
- **Rank 1 must form the declared fields.** The optimiser freezes every
  image-height field on a strict trace when it builds the run's model, and the
  chief command resolves the same field leniently; a rank-1 whose written
  apertures clip the wide field leaves every `escape` / `pso` minimum
  infeasible (measured at f/2.8 with a 0.5 mm edge floor). The selection checks
  the model-level resolution of the rank-1 lens and, when it fails, promotes the
  first start that passes; if none does, it stops instead of handing over a
  document that cannot be optimised.
- A start whose own prescription puts a variable slightly outside the handover
  document's box is clamped into the box rather than dropped. The listed value
  is what `escape` / `pso` start from.
- The selected files and `selection.csv` (`rank,file,score,family,pattern,chief`)
  go to `--out` (default `./selected`).

stdout is the **handover document**: the rank-1 seed's prescription with

- the physical stop kept rigid, a shared `stop_diameter` variable and a wide
  `entrance_pupil_diameter` equality constraint at the document's own wide EPD
  (8.75 mm in the r6 campaign, 12.5 mm at f/2.8; tele F-number free);
- a `rim_gap >= 0.2` constraint (`inequality_lower`) on every internal air gap
  (the stop plane is excluded — it has no rim), applied to every position;
- a `field_alive` guardrail per off-axis field (`target: 0.3`, `weight: 5000`,
  the term merit-and-constraints.md documents). The handover's clear apertures
  are the seed's written ones and the spot merit has no aperture term, so a DLS
  free to move the curvatures can grow the beam past them and lose the field:
  measured on the f/2.8 handover, a five-minute run without the guardrail found
  100 converged points and no feasible minimum, and the same run with it found
  minima;
- the EFL constraints as they are;
- no `cam:` / `cam_solve` (the long positions' gaps are variables, see above);
- `seed_selection_result`:

```yaml
seed_selection_result:
  count: 300
  fingerprint: wide_powers+gaps
  max_score: 5000
  seeds:
    - file: c838-s0.yaml
      score: 59.27
      family: 21
      pattern: --S++++-+
      max_spot: 0.44              # the saved lens's measurements, from the sweep
      edge: 1.30
      vig: 1
      rim: 0.21
      variables:                 # the same shape as global_result.minima[].variables
        - {name: r1, param: curvature, after: -0.0110}
        - {name: t_a2, config: tele, surf: 2, param: thickness, after: 11.90}
```

The four measurements describe the seed the sweep saved; the handover re-states
the floors as constraints, it does not re-measure the lens. A reader can rank or
filter the starts on them without opening a file.

`escape` and `pso` consume that list for multi-start: worker `w` begins at
`seeds[w mod N]`, the surplus seeds are handed out one per cycle, `--seeds N`
takes the first N and `--no-seeds` ignores the list
([escape.md](escape.md#multi-start-from-a-seed-handover)).

## Determinism

The sampler is a stream, the evaluator writes results by sample index, the
feasible pool ties break by index, and the MST/condensed tree ties break by point
index. The same document, flags, binary and device therefore produce the same
`seed_result` for any worker count; `params.workers` is the only field that
changes. Chunk `i` of a sweep is `scramble + i − 1`, so a campaign is
reproducible chunk by chunk; changing `draws` changes the cascade's split, so it
does not reproduce a prefix of an older run.

## Device selection

`device.mode` is `auto` (hardware GPU when an adapter exists, else the CPU path),
`gpu` (hardware required), `cpu`, or `software` (the SPIR-V interpreter, a debug
aid). `device.allow_software` lets `auto` land on the interpreter;
`device.adapter` pins an adapter by index or by a name/vendor substring.
`--gpu-list` writes the WebGPU adapters as YAML on stdout and exits: a bare
`rayweave seed --gpu-list` writes a `gpu_adapters` section, and a piped document
is preserved with the section appended. The device that actually ran is written
into `params.device` (effective kind), `params.device_requested`, the real
`params.adapter`, `params.device_reason`, and `params.hardware_gpu`. The same
information is the first `seed_start` / `sweep_start` log event, so a
GPU-capable machine can show whether it used the GPU.

The screen is an *accelerator*, not a second opinion: a sample it marks feasible
is re-measured on the CPU's own grid as soon as it is found, and the pool holds
only what the CPU evaluator accepts. The screen also keeps a **confirmation
band** (`device.confirm_band`, default 0.1): a gate miss inside its 10 % margin
plus that band is handed to the CPU instead of being rejected, so a device
measurement that is merely pessimistic cannot throw a sample away. `0` rejects at
the margin (the fastest, least forgiving screen). On the r6 campaign the band
changes nothing measurable — the screen's misses there are far outside it — but it
is what keeps a boundary sample from being final. `device.screen_rings` /
`device.screen_spokes` set the screen's own pupil grid (default 3x8, 25 rays; the
kernel takes at most 65).

The screen's **field verdicts are not final by default** (`device.confirm_field`,
on): a lost outermost chief or an aim
that missed the declared height is the kernel's approximation (a 25-ray grid and
a four-step direction rescale), so it hands the sample to the CPU instead of
rejecting it. That is what the screen cannot measure reliably, and it is where the
device's remaining yield was going: on the r6 campaign deferring those samples
(none of the *other* gates changed) took the device from 5 to 15 feasible and
from 2 to 4 saved per 2.5 M draws, at 1.8x the wall time.

The deferral is decided **per class**, and the classes were measured (500 k draws
with the CPU's verdict for every deferred sample; the table is in
[seed-gpu-parity.md](seed-gpu-parity.md)). The outermost-chief class is 78 % of
the confirmation and the CPU rejects 99.92 % of it, so the screen rejects that
class itself; the comatic-field class (12 % of it accepted — where the seeds are),
the chief-height class and the edge-at-beam class are still deferred. The list is
`screenDeferClassList` in the code, overridable with
`RAYWEAVE_SEED_DEFER_CLASSES` for a measurement. On 5 chunks of 500 k draws of
the aligned profile (2.5 M):

| run | feasible | saved | usable | wall |
|---|---:|---:|---:|---:|
| device, every class deferred | 32 | 13 | 11 / 13 | 42.8 s |
| device, chief class rejected | 27 | 13 | 11 / 13 | 20.8 s |
| **device (the default)**: air-gap class deferred, save path fixed | **38** | **17** | **15 / 17** | **22.9 s** |
| CPU, same document | 41 | 21 | 20 / 21 | 55.8 s |

So the deferral of the *right* classes keeps every saved seed, halves the wall and
recovers most of the yield: the device is **2.5x** the CPU's speed with 93 % of
its feasible set and **1.8x its usable starts per hour**. The screen's verdict is still only a filter, never the seed's
value or its feasibility: a sample it accepts is re-measured on the CPU grid. Its
field height is judged with the same `seedHeightTolerance` the CPU applies, on
the residual the kernel's aim left (a large *successful* aim correction is normal
— the CPU's chief solver aims the same way — so only a failed one is a miss), and
the glass edge is judged at the beam footprint. The kept seeds are confirmed once
more before the save, which is where the materialized stop and the sized
apertures exist.

The **cam is not on the device's list** and stays on the CPU. The kernel solves a
cam of up to six airspaces (`camKernelAirspaces`); this campaign moves eight, so
the second pass's prep solves it on the CPU. Raising the cap was measured
([seed-gpu-parity.md](seed-gpu-parity.md)): the kernel leaves a solved layout
untouched, but from the raw layout it and the CPU reach different points of the
cam's family — two residuals against n airspaces leave an (n−2)-dimensional set,
and the answer is whichever point the iteration reaches (1.65 mm apart on
average, 4.9 mm at worst). Both points are equally valid: on 2 M draws the
device's point passed the second pass *slightly more often* (5.8 % against
4.4 %), and the campaign-level difference came from the cascade's keep list, not
from quality. The solve stays on the CPU because changing the solver changes the
campaign's results for a 1–3 % share of the wall time — one lens, one solver —
not because one answer is better.

## Apertures are not a gate

A sample's clear apertures are *measured* from its own beam, not required to be
present in the document: the seed's job is to find a form, and a form whose
aperture would need to grow is still a valid start. The output writes one fixed
`diameter` per fit-managed element, the largest beam any position needs.

The saved diameters are assigned from the beam the *saved* document carries, not
only grown from the template. When a declared entrance pupil is materialized as
a real stop, the envelope is measured on the stopped geometry (fixed stop, every
field, a 256-ray grid) and every surface without a fixed `diameter` is set to
twice the envelope plus the seed clearance (20% + 1 mm, capped by
`max_diameter`). Declared diameters (the stop and any user-set rim) are left
alone, and a materialized seed whose beam cannot be measured is rejected as
`beam:<config>`.

Sizing is not free: the rim clearance is the axial distance between two element
rims, and the glass edge is the thickness left at an element's own rim. A larger
diameter moves both further out along a curved surface, which *reduces* them, so
both are measured **after** the sizes are written and never at the beam — a
threshold earlier would accept seeds whose saved prescription has touching or
paper-thin edges. This is the reason a seed can pass every first-order gate and
still fail at the save.

The generous size (20 % + 1 mm over the beam) is what costs the glass: on the
35–70 mm campaign most saved lenses had *negative* edge thickness at the size the
sizing chose (the rear surface had passed the front at the rim), which is
unbuildable at any aperture. Bringing the aperture back to `1.02 ×` the beam the
element has to pass fixed almost all of them — the saved seeds land on the
`gates.edge.min` floor exactly — and the ones that remain need a thicker element,
not a smaller hole, so they are reported instead of shrunk further.

## Performance

The final measurement is a six-run benchmark of 400 M draws each (40 chunks of
10 M) on the 35-70 mm campaign: **66.9 k samples/s on the CPU path and 151.0 k on
the GPU path (2.26x)**, with 2.4x the usable starts per hour, on a Mac mini M4
(10 cores, 24 GB; the full table, the environment and the option comparisons are
in [seed-gpu-parity.md](seed-gpu-parity.md#final-benchmark)). At 50 k chunks the
rates are 36 k and 94 k. Before the alignment the device ran about four times
faster, on a much simpler measurement. The device's speed comes from the
samples its screen rejects. Every sample it accepts is re-measured on the CPU
grid - that share was 59 % of the draws before the field gate was aligned, 6 %
after the field model and 1 % after the class decision, and the first-order
repair is now the largest single piece of the device's evaluation. At 5 k draws
both paths lose about half their wall time to the per-chunk cascade polish, so
chunk size matters more than the device.
[seed-gpu-parity.md](seed-gpu-parity.md) has the per-phase measurements.

A full pipeline on the same machine and document, at f/2.8 (EPD 12.5 mm: 35/2.8,
and the same iris at 70 mm is f/5.6) with `gates.edge.min: 0.2`: the two-hour
sweep ran 102 chunks of 10 M draws (1.02 B samples) and recorded 1,592 usable
seeds in 166 families (23,289 feasible, 2,040 selected, rejected rim 2,915 /
edge 426 / chief 203 / height 15 / vignetting 22; 52 MB of seed files and an
8 MB streamed document). `seed select --n 40` took about two seconds and handed
over one start per family. The two-hour `escape` (10 workers, 40 starts)
explored 1,562 cycles, found 85 minima and stopped on its budget with best merit
0.0300; the delivered lens forms every field (wide field 2 at 35.8 deg,
21.633 mm), with a worst-field RMS of 0.145 wide and 0.109 tele against 0.309 and
0.363 at the handover, `min_edge_thickness` 0.554 mm and `min_rim_gap` 0.294 mm.

The same document at `gates.edge.min: 0.5` produced 1,933 usable seeds but no
escape result: the aperture shrink the edge floor needs clips the wide field
(the strict trace misses surface 7 past 36 deg), so every converged point was
rejected as insufficient field throughput. That is why the handover now checks
the rank-1 lens's field resolution and carries the `field_alive` guardrail.

On the CPU the gates are what the rate costs: judging the glass edge at the beam
needs the grid trace, so the samples an earlier pre-grid estimate used to discard
(6 % of draws on this document, many of them buildable) are now traced.

A saved seed is a start, not a design, so the yield that matters is **usable
starts per hour**: validating the saved documents with `zoom` (the minimum rim
gap, the minimum glass edge and the minimum vignetting of every config) is what
says whether a start can be built. The current measurement, the rim gate that makes "saved" mean "usable",
and the device/CPU gap are in [seed-gpu-parity.md](seed-gpu-parity.md). The
sampling loop sets `GOGC=400` unless the environment sets it: the live set is
small (one batch plus the feasible pool), and the default heap goal otherwise
runs the collector about a thousand times a second. `--cpuprofile` /
`--memprofile` cover the sampling loop and the clustering.

## Examples

```sh
# 10 diverse starts from the declared bounds, then inspect the best
rayweave seed run --draws 10000 --keep 10 --verbose < zoom.yaml > seed.yaml

# Compare samplers on the same document
rayweave seed run --draws 10000 --sampler sobol   < zoom.yaml > sobol.yaml
rayweave seed run --draws 10000 --sampler uniform < zoom.yaml > uniform.yaml

# Save the seeds and optimize them
rayweave seed run --draws 10000 --keep 10 --save seed < zoom.yaml > seed.yaml
# Save them as drawings with marginal rays (the document stays embedded)
rayweave seed run --draws 10000 --keep 10 --save seeds/seed.svg < zoom.yaml > seed.yaml

# Only the best-scoring seeds, no clustering
rayweave seed run --draws 10000 --keep 10 --cluster false < zoom.yaml > best.yaml

# A campaign, resumed if interrupted
rayweave seed sweep --chunks 200 --draws 500000 --out campaign < zoom.yaml
```
