# Seed yield: usable starts, the rim gate, and GPU/CPU parity — plan

**Status: plan only.** Nothing in this document is implemented. It records two
measured problems of `rayweave seed` — the saved seeds are mostly not usable
starts, and the device screen and the CPU confirmation do not mean the same
thing by "feasible" — the changes that address them, and how each change is
verified. When the work lands the facts move into [seed.md](seed.md) and this
file is removed.

The current behaviour reference is [seed.md](seed.md); the method write-up of the
varifocal workflow is [methods/varifocal-seed.md](methods/varifocal-seed.md).

## The metric is usable starts per hour, not saved seeds

Measured 2026-12-08 on an Apple M4 (10 cores, Metal) with the r6 varifocal input
(35–70 mm, 8 BK7 elements, two configs, materialized stop, fit-managed
diameters), `--draws 50000 --chunks 0 --hours 1 --scramble 1 --stop-materialize
true --save 'c%d-s.svg'`, identical flags except `--device`:

| | CPU | GPU | GPU/CPU |
|---|---:|---:|---:|
| samples in 1 h | 132,200,000 | 254,650,000 | 1.93× |
| samples/s | 36,700 | 70,594 | 1.92× |
| feasible | 1,056 | 499 | 0.47× |
| saved seeds | 961 | 159 | 0.17× |

The controlled run over an identical sample stream (chunks 1–100, 5,000,000
samples) gives the same picture: CPU 124.8 s, 38 feasible, 32 saved; GPU 69.1 s
(1.81×), 11 feasible, 2 saved.

Saved seeds are not the objective. A seed is a start, and it is usable only if
the prescription it writes survives the physics the next stage will ask of it.
Two saved properties decide that on this document: the axial clearance between
two elements at their shared clear-aperture rim, and the tele throughput.

Validating saved seeds with `zoom` on the saved document (minimum rim gap per
config, minimum vignetting factor per config; usable = both configs' rim
`>= 0.2 mm` and the tele vignetting factor `>= 0.5`) gives:

| sample | rim-positive (wide / tele) | usable |
|---|---:|---:|
| CPU, 31 saved seeds | 0 / 0 | **0** |
| GPU, 32 saved seeds | 5 / 5 | **4** |

The CPU path saves six times as many seeds per hour and none of the sampled ones
is a usable start: in 31 of 31 the tele rim is below 0.2 mm. The GPU's 159 seeds
per hour are fewer but include usable ones. The same measurement on the 300-start
handover (`seed select --n 236 --fingerprint wide_powers+gaps --confirm drop
--stop-materialize true`) is 3 of 61 selected seeds usable, 5 rim-positive; an
hour of `escape` from that handover yields 10 usable of 56 starts.

Two mechanisms explain the CPU's unusable surplus:

1. **The rim is never gated.** The saved diameters are the beam envelope grown
   by 20 % + 1 mm (`seed.md`, *Apertures are not a gate*), and
   `min_rim_gap`/`rim_gap` is measured on those diameters (element-to-element
   axial clearance at the rim). At the time of this measurement nothing in the
   seed pipeline measured that number, on either path. A layout whose air gaps
   sit at the `gates.gap.min` floor and whose beam is wide passes every gate and
   writes a prescription whose elements touch at their edges.
2. **The CPU path is where the floor-hugging layouts end up.** Tele airspaces at
   the 0.2 mm floor: CPU mean 2.8 per seed (8 of 31 have five or more), GPU mean
   1.0 (none has five or more). The CPU's extra saved seeds are concentrated in
   the region of the box the rim rejects.

So the 961-vs-159 comparison flatters the CPU by roughly an order of magnitude.
The deliverable is **usable starts per hour**, and every change below is judged
on it.

## Root cause of the yield gap: "feasible" is not the same predicate on the two paths

Three asymmetries, all in the seed path:

1. **Field height.** The device trace *aims* the chief at
   `TraceOptions.TargetHeight` (one linear rescale and re-trace,
   `internal/seedgpu/trace.go`), and `seedgpu.TraceSurface` carries only radius,
   thickness and index — **no clear aperture and no stop clipping**. The device
   can therefore put the chief on the requested height whenever the geometry is
   traceable at all, and its height gate (`screenHeightTolerance = 3.0`, three
   times the EFL tolerance, `cmd/rayweave/seed_gates.go`) almost never fires. The
   CPU re-measures the same geometry with the physical stop and the exact grid;
   measured on dropped seeds: `want 15.000 got 11.592`, `want 21.633 got 18.038`,
   `want 21.633 got 20.154` — 20–25 % off, far outside `seedHeightTolerance =
   0.5`. `confirmKeptSeeds` drops the seed, and `seedConfirmKeepable` deliberately
   rescues only `throughput:` and `rays:` reasons.
2. **Ray verdict.** The screen traces Rings 3 / Spokes 8 (25 rays) per field with
   a 10 % margin; the CPU grid is denser (`grid_rays` plus rings/spokes). The two
   estimates disagree at the pupil edge, and they disagree in both directions:
   the screen passes samples the CPU rejects and rejects samples the CPU accepts.
3. **Gate staging.** The device screen switches the back-focus gate off and
   defers it to the CPU, and the CPU's authoritative gates run only in
   `confirmKeptSeeds` / `filterSavedSeeds` — after the feasible pool and the
   clustering have been built on the device verdict. Funnel over 200,000
   identical draws:

   | stage | CPU | GPU |
   |---|---:|---:|
   | geometry | 185,419 | 193,210 |
   | paraxial | 1,391 | 84,489 |
   | rays | 1 | 1 |
   | feasible | 1 | 1 |

   The paths apply the gates at different stages and with different strictness,
   so a GPU "feasible" sample is not the object the CPU path calls feasible.

Net effect on the device side: the GPU pool mixes device-feasible /
CPU-infeasible samples (wasted families, dropped at confirmation) with a
systematic miss of CPU-feasible samples (the 25-ray gate). Measured drops:
with `RAYWEAVE_SEED_DEBUG=1` over 30 chunks the CPU path dropped 1 of 10 kept
seeds (`chief:tele/2`, the outermost field of the saved geometry), while the GPU
path dropped **all five** screen-feasible seeds earlier, in `confirmKeptSeeds`
(`height:wide/1` ×2, `height:wide/2` ×2, `height:tele/2` ×1), and saved none.

A separate result from the same session: chunk size matters more than device
choice. At `--draws 5000` both paths spend about half their wall time in the
per-chunk cascade polish (`cascade.polish: {top: 40, iters: 6}`) and in the chunk
tail; at `--draws 50000` the CPU rate goes from 20.1 k to 36.7 k samples/s and
the GPU from 24.2 k to 70.6 k. The campaign examples in seed.md already use 500 k
per chunk.

## Plan

Order matters. **Phase 0** makes "saved" mean "usable" on both paths and turns
the yield metric into something the funnel can count; **A** makes the feasible
set mean the same thing on both paths; **B1** and **B2** close the speed/yield
gap; **B3** is a fallback if they do not.

### Phase 0. Gate the rim at save time, and repair the gap it exposes

At the point the save sizes the apertures
(`savedSeedReject` → `candidateSurfaces` → `beamDiameters` →
`applySavedApertures`), measure the shared clear-aperture rim clearance on the
**saved, beam-sized diameters**, repair a failing pair, and reject a seed below
`gates.rim.min` (default 0.2 mm) that cannot be repaired. Measure it with the
same function `zoom` uses for `min_rim_gap`, so the seed gate and the report can
never disagree: one exported helper (`constraint.RimGaps`/`MinRimGap`) replaces
`cmd/rayweave/zoom.go:minRimGap`, with the same stop-crossing rule
(`nextMechanicalSurface` + the stop's own thickness across the plane).

- Document key: `optimization.seed.gates.rim.min` — a document setting like the
  other gates, written back only when a flag sets it, not a constant in the code.
- Rejection reason: `rim:<config>/<surface>` (the surface whose rim is nearest to
  violation), counted in `seed_result.rejected` and the `sweep` funnel.
- The gate is judged **after** sizing, not at the beam: enlarging the diameters
  can only worsen the rim (measured: 1.5× diameters took a seed from −7.31 to
  −22.9 mm), so a gate anywhere earlier would accept layouts that the saved
  document cannot build.
- **Repair, not a wider box.** A hard gate with no gradient deletes most of the
  pool, so Phase 0 also repairs: a pair whose sized rims touch has its air gap
  opened by the deficit, and the derived position is solved again for its EFL
  with that gap held. The sagitta difference between two facing surfaces is fixed
  by the diameters and the curvatures; the vertex gap is the one term that can
  move without changing the form. This is what turns 0 usable seeds into 20 of 38
  feasible on the CPU (see the measurement below).

Expected effect: saved seeds drop to roughly the usable set on both paths (CPU
near zero from the sampled validation, GPU at ~4/32), and the yield metric
becomes comparable. This is a deliberate, large reduction in reported output; the
number that replaces it is usable starts per hour.

### Phase 0 as implemented: measured

The gate and the repair are in the working tree (Phase A as well). Numbers are
from the r6 input on an M4 (`--draws 50000 --chunks 100 --scramble 1
--stop-materialize true`, one run at a time so the wall time is not contended),
validated with `zoom`:

| run | feasible | saved | wall | samples/s |
|---|---:|---:|---:|---:|
| CPU, gate off (`rim: {min: 0}`) | 38 | 32 | 123 s | 40.6 k |
| CPU, gate on, no repair | 39 | 0 | – | – |
| CPU, gate + repair | 38 | 20 | 123 s | 40.6 k |
| CPU, + edge at the beam and the aperture shrink (final) | 213 | 113 | 673 s | 7.4 k |
| GPU, gate + repair, before Phase A | 11 | 2 | 68.8 s | 72.6 k |
| GPU, gate + repair, Phase A (3× height allowance) | 3 | 2 | 107.6 s | 46.5 k |
| GPU, Phase A + aligned height | 2 | 1 | 86.0 s | 58.1 k |
| GPU, + BFD gate on the device (final) | 6 | 1 | 81.4 s | 61.4 k |

Four results, in order of importance:

1. **The rim gate is free.** Sizing and judging the rim runs once per kept seed,
   and a campaign's kept seeds are rare (12.2 s vs 12.8 s per 10 chunks).
2. **The repair recovers most of the pool on the CPU.** Every seed the gate
   rejected had a tele rim of −1 to −12 mm at a 0.2–0.4 mm airspace; opening the
   cam gap by the deficit and re-solving the position for its 70 mm takes the kept
   seeds from 0 to 20 of 38 feasible. Each repaired seed validates with `zoom`:
   tele rim +0.25 mm, EFL 70.00, vignetting ≥ 0.56. The ones that still fail need
   a gap the cam cannot give while holding the EFL (`HitFloor` + `HitCeiling`).
3. **Phase A makes "feasible" mean the same thing, and costs the device its
   speed.** The GPU's 11 feasible samples are 3 after the CPU grid, and the CPU
   grid on ~1 % of draws takes the campaign from 72.6 k to 46.5 k samples/s. The
   aligned height allowance wins part of that back (58.1 k, 1.43× the CPU).
4. **The remaining yield difference is the cascade, not the gates.** The two
   paths prepare the same draw into the same layout and now gate it the same way;
   what differs is which near-misses the cascade redraws around (see *What the
   per-sample comparison shows*), so the feasible sets are different populations
   and only their rates are comparable.

### What the per-sample comparison shows

Two environment variables make the paths comparable. `RAYWEAVE_SEED_VERDICTS=1`
writes one JSONL line per sample (path-independent index, stage, key, the screen's
own score when it had one), and `RAYWEAVE_SEED_PREP=1` writes the layout the
sample was prepared into (per config: EFL, BFD, track, and a checksum of the
curvatures and thicknesses). On the r6 document at `--draws 300000` (stage 1 is
the first 150 000 draws; the rest are the cascade's local redraws):

1. **The repair is shared and deterministic.** Wherever the repair succeeds on
   both paths, the layout checksum is *identical* — 47 762 of 47 762 comparable
   samples. The device's prep is `repairFirstPass` itself (the kernels only
   accelerate the cam and the free-space geometry), so this is the expected
   answer, and it means the divergence is never "two different repairs".
2. **The paraxial gate ordering was the divergence, and it is now aligned.** The
   screen used to switch the drawn position's back-focus floor off and leave it to
   the CPU, which rejected 41 315 stage-1 samples at `bfd` (BFD ≈ 10 mm against a
   20 mm floor) where the screen accepted them and failed them later at
   `gpu:chief`/`gpu:height`. The screen now applies the same gate; on 150 000
   draws the two paths agree on `bfd` in all but 17 samples, and those 41 k
   samples stop costing a CPU grid pass. Stage-1 agreement went from 68.8 % to
   68.2 % only because the key prefixes differ (`bfd` against `gpu:bfd`); the
   remaining disagreements are the edge rule below.
3. **The edge rule is the last disagreement.** 2 779 + 908 stage-1 samples are
   rejected by the CPU at `edge` (the glass edge at the declared diameter or the
   prescribed pupil) and only later by the screen at `gpu:chief`/`gpu:height`.
   The screen judges the edge at the *beam footprint*, which is the documented
   intent of the seed (an aperture is sized to the beam, so the element has to
   survive the beam's sagitta, not the nominal diameter). Aligning this means
   changing the CPU path, not the screen, and it is a yield decision rather than a
   parity fix.
4. **Beyond stage 1 the two paths are different populations by construction.**
   Stage 1 finds no feasible sample on either path at 300 k draws; every feasible
   sample comes from the cascade's local redraw, and the redraw centres are the
   paths' own near-misses. An earlier 5 M measurement that compared the two
   feasible sets by index (35 against 3, no overlap) was therefore reading the
   cascade, not a layout divergence. Sample-level identity beyond stage 1 is
   meaningless; the comparison that counts is the rate — usable starts per hour.

### A. Confirm at feasible time, not at kept time — implemented

When the screen marks a sample feasible, the CPU evaluates it immediately on its
own grid (the same `evaluateSeedPass` the CPU path runs) and the pool, the
cascade and the clustering see that verdict. The screen's own score is kept only
as a calibration number (`RAYWEAVE_SEED_DEBUG` prints device vs CPU side by
side); it never becomes a candidate's score.

- Effect: `feasible` means the same thing on both paths. On the r6 stream the
  device's 11 feasible samples became 3 (8 were screen-only), and on a benign
  two-config fixture the screen accepted all 32 draws while the CPU confirmed
  none (28 lost a field on its grid, 4 missed the EFL).
- Cost: the CPU grid runs on every *screen-accepted* sample. The screen is
  deliberately looser than the CPU (10 % ray margin, three times the height
  allowance), so on the r6 stream that is ~1 % of draws. Measured with the cascade
  polish off (12.0 s → 15.7 s per 20 chunks) the cost is the grid, not the polish.
- Calibration from the same runs: on samples both paths score, the screen's spot
  is systematically larger (×1.2 … ×2.5: 4914.9 vs 3112.3, 44366.3 vs 33107.4,
  49106.3 vs 19232.0) while its throughput is identical (1.000 vs 1.000). The
  screen's number is a different measurement of a different ray set, so a pool
  ranked on it (the old behaviour) ranked noise.

### B1. Report the aim and reject a large correction — tried, rejected

The kernel now reports the aim scale it applied (`TraceResult.Aim`), and an
earlier version of this change rejected a sample whose aim exceeded 0.1 (11 %
with the screen's margin). The gate was removed after it was measured: **the
premise was wrong.** The CPU's chief solver aims the field at the declared image
height exactly the way the kernel does, so a large *successful* correction is
normal and accepted on the CPU; only a correction that fails to converge means
the prescription cannot form the field, and that is what the height gate
(`seedHeightTolerance`) measures — the aim residual, on both paths.

Measured on the same draws, the gate changed single-digit counts in both
directions: at 5 M draws the device found 5 feasible samples without it and 3 with
it; on the 100-chunk campaign 1 saved without it and 2 with it, at 86.0 s and
71.3 s respectively. The counts are that small because of the finding below, so
the gate was neither helping nor hurting in a principled way — it was filtering
on the size of a correction that is not a miss. The aim stays as a reported
diagnostic and the kernel/twin test pins it.

### B2. Align the height tolerance and the paraxial gate order — implemented

Both paths judge a field's height with `seedHeightTolerance` (the screen's
three-times-the-EFL-tolerance allowance is gone), and the screen now applies the
drawn position's back-focus floor instead of leaving it to the CPU. That is the
change the per-sample comparison called for: 41 315 of 150 000 stage-1 draws were
being rejected by the CPU at `bfd` after the screen had already spent a grid pass
on them, and the paths now agree on `bfd` in all but 17 of 150 000. On the
100-chunk campaign the device goes from 2 feasible / 86.0 s to 6 feasible / 81.4 s
with the saved count unchanged.

The ray grid stays at Rings 3 / Spokes 8: the comparison shows the gap is not a
ray resolution problem, and its throughput already agrees with the CPU's (1.000
vs 1.000 on scored samples).

The last rule difference — the glass edge — is now aligned too, to the device's
measurement: both paths judge it at the **beam footprint** the grid reaches. The
CPU takes the per-surface extent from the trace it already makes
(`chief.Result.BeamHeights`, the same number `chief.BeamEnvelope` reports and the
kernel reports as `hmax`), so the measurement is free but it happens *after* the
grid: on the r6 stream the CPU path goes from 123 s to 673 s per 100 chunks, and
from 38 feasible / 20 saved to 213 / 113 at the same rate per seed (5.9 s against
6.2 s). The old pre-grid gate was cheaper because it rejected at a heuristic
radius (an estimate from the first surface, not the declared pupil) — and that
estimate was rejecting buildable layouts.

The save then measures the edge at the diameters it writes and **warns instead of
rejecting** (see `seed.md`): after the aperture shrink 103 of the 113 seeds of a
100-chunk CPU campaign are at or above the floor, and the ten that are not have a
negative edge at any aperture (the element's centre thickness is too small, which
is design freedom for the next stage, not an aperture size).

### B3. Fallback: CPU re-check of ray-rejected near-misses

If B2 leaves a gap, confirm the screen's ray-rejected near-misses on the CPU
during the polish stage (they are already in the keep list). Only if the measured
gap justifies the cost.

### Phase 1. One cascade for both paths - implemented

Two things make the cascade comparable now.

**The ranking number is shared.** Both paths rank a near-miss by the worst
distance outside the *geometry* and *first-order* gates only - the two both can
measure for every draw before the rays. The glass edge and the intermediate-image
check stay gates (the evaluation still rejects on them) but are not part of the
ranking: a device run never computes them for the samples its screen drops, and a
ranking the paths compute differently sends the next stage into a different
pocket. The device screen now reports that number for every sample it screens
(it already measured both gates), so there is no re-ranking pass any more.

**A centre's block is drawn from its own stream.** Stage 2 seeds the sampler from
the centre's sample index and the stage, so a centre that one path keeps and the
other does not changes only its own neighbourhood instead of shifting every later
draw (with one shared stream a single differing centre rewrote the whole stage).

Measured on one 50k-draw run with `keep: 300`: **277 of the 300 centres are shared**
(up from 41) and **93 % of the device's stage-2 layouts also occur on the CPU**
(12 842 of 13 852). The stage-2 *index* sets still differ, because the two lists
are ordered by slightly different numbers (f32 kernel against f64 CPU) and the
block boundaries move with the order; what matters is that the draws themselves
agree.

### Phase 2. The evaluation can be measured the way the device measures it — implemented

The CPU evaluation was changed to match the device ray kernel, and the remaining
kernel conventions are settings (see the table in `seed.md`):

- **No aperture clipping, everywhere.** A ray is lost only when it misses a
  surface or cannot refract. `gates.throughput` is therefore gone (schema break,
  with a migration message), the score carries the device's `Total/Surviving`
  loss factor so losing rays can never improve a rank, and the written lens's
  prescribed-pupil survival is measured at the save and judges usability
  (`min_vignetting` against `gates.vignetting.min`): a seed below the floor is not
  recorded, and the campaign summary counts it under `rejected`.
- **The kernel's grid, ellipse and aim are settings:** `score.grid_outer: rim`,
  `score.vignetting: remap`, `score.field_aim: rescale`, `gates.margin: 0.1`
  (with `chief.num_rings/num_spokes: 3/8`), so one document measures the same way
  on both paths.

On the 49 900 samples both paths evaluate, the verdicts now mostly agree at the
*gate* level (the dominant pair is `bfd` against `bfd`: 12 718 samples). The
residual is of two kinds: gate *ordering* (which of a sample's several misses is
reported first differs, which costs no seed), and a small number of genuine
measurement differences — the device solves the cam in f32 and the CPU in f64, so
a sample can sit either side of a tolerance. At 50 k draws that cost one feasible
sample (the screen rejected it at `bfd`, the CPU accepted it).

Measured on 10 chunks of the r6 input (500 k draws, `--save 'c%d-s.svg'`):

| run | feasible | saved | wall | usable (rim+edge+vignetting) |
|---|---:|---:|---:|---:|
| CPU, default profile | 52 | 13 | 74.4 s | 11 / 13 |
| CPU, device profile (settings above) | 46 | 18 | 90.3 s | 17 / 18 |
| GPU, device profile | 20 | 4 | 85.9 s | 4 / 4 |

The device profile costs two thirds of the draws, which is the point: it measures
the way the screen does. The GPU still finds fewer seeds than the CPU on that
profile.

### Phase 3. The residual, named

Two experiments pin what is left.

**The confirmation band does not recover it.** `device.confirm_band` hands a
screen miss inside its margin plus the band to the CPU instead of rejecting it.
On the aligned profile the screen's misses start at a violation of 1.20 (its
back-focus misses are millimetres outside, not boundary cases), so a band of 0.1
catches nothing: 50 chunks give 5 feasible / 2 saved with the band off and with it
on. A band of 0.2 catches about 1 % of draws and changes the cascade instead
(4 feasible / 1 saved) - more CPU work, no seed. The band stays in as the default
0.1 because it can only prevent a screen-only rejection, but it is not the cure.

**The rest is the field verdict — and then the cascade.** On 200 k draws with
the aligned profile the CPU finds 7 feasible samples and the device 0. The device
rejected those 7 at `gpu:chief` (3), `gpu:height` (2), `gpu:bfd` (1) and `focus`
(1); the field verdicts were the kernel losing an outermost chief the CPU's grid
finds (`surviving=0/25`) or landing the aim 2–25 % short where the CPU solves it.
Deferring those to the CPU (no rejection, the CPU judges) is what took the device
from 5 to 15 feasible and 2 to 4 saved per 2.5 M draws.

What is left after that is **not arithmetic**: the kernel's paraxial answer
matches the CPU's on the identical flattened surfaces to 1e-5 (EFL 35.00002
against 35.00001, BFD 12.88999 against 12.88999), so its first-order gates are
sound. The difference is *which layout* each path is judging at stage 2, because
their cascades draw different samples (Phase 1). The remaining device/CPU rate
gap is therefore a different exploration of the same box, not a miscomputed
number.

So the CPU can now be *configured* to measure the way the device does, and the
cascade is shared; what remains is the device's own arithmetic.

**The field verdict is now handed to the CPU.** A lost outermost chief or an aim
that missed the declared height is the kernel's model failing (25 rays, a
four-step rescale), not a fact about the lens, so the screen no longer rejects on
it: the sample goes to the CPU (no screen measurement) and the CPU judges it with
its own grid. Cost and effect on the aligned profile, 50 chunks / 2.5 M draws:

| | feasible | saved | wall |
|---|---:|---:|---:|
| before (field verdict final) | 5 | 2 | 36.0 s |
| after (field verdict deferred) | 15 | 4 | 66.2 s |
| CPU, same document | 56 | 26 | 96.3 s |

The device is now at a quarter of the CPU's feasible count instead of a tenth.
What is left is the screen's *paraxial* (cam) verdict: the CPU-accepted samples
that still die on the device fail at `bfd`, where the device's f32 cam settles on
a materially different layout for a handful of samples (about 0.01 % of its
back-focus rejections). Deferring those too would send a third of the draws to the
CPU, which is the whole point of the screen; the fix belongs in the kernel's cam.

### Phase 4. The first-order repair on the device, and the field's real number — implemented

The screen's prep batch was the CPU's largest remaining fixed cost: every draw,
accepted or not, runs the first pass's closing-curvature search (a 25-point log
bracket plus a bisection) and, when the scale folds, the reduced damped least
squares — up to a few hundred paraxial traces per sample. `internal/seedgpu.FirstOrder`
ports that sequence number-for-number, including the analytic curvature Jacobian
and the focus check, as one kernel over the batch. A document outside its shape
(an explicit closing curvature, an asphere or decenter, more than 16 curvature
variables or 24 surfaces) keeps the CPU repair, and `RAYWEAVE_SEED_CPU_PREP=1`
forces it.

Agreement was checked per sample (`RAYWEAVE_SEED_PREP_CHECK=1`, which re-repairs
the same draw on the CPU and compares): of the **9 043 samples the device solved**,
every verdict and rejection reason matched the CPU's, with a mean layout
difference of 6e-6 mm in EFL and 8e-6 mm in the back focus. On 500 k draws the
prep phase fell from 3.44 s to 2.39 s; the kernel is 40 ms per 20 k batch and the
rest is the CPU glue that remains by design (apply the variables once to hand the
kernel its base layout, and rebuild once to carry the solved curvatures into every
config the shared variables bind).

**The field's number is the lenient chief's height.** A two-sided grid dump
(`RAYWEAVE_SEED_GRID_DUMP=1`, plus `RAYWEAVE_SEED_GRID_RAYS=<sample indices>` for
the 25 rays) settled what "the field's image height" means: `buildResult` always
overwrites the grid centroid with the **chief ray's** hit at the reference
surface, and the CPU traces that chief **leniently** — a missed surface is
skipped, so a wide field can deliver a height where a strict ray would end. The
kernel traced it strictly, and its aim probed the rim rays as well; on exactly the
wide fields a seed exists to find, the aim therefore stopped at the paraxial
angle while the CPU's aim stepped 10–13° further and converged. The kernel now
traces its chief leniently, aims it the same way (`aimFieldAngle` probes the chief
alone) and reports its hit; where the chief did not reach, it reports the centroid
as the CPU's `buildResult` does. With the angle and the ray set aligned the two
grids are equal: for the same index, the beam height at every surface agrees to
0.000 mm and the image-position sums to 1e-5.

**The grid centroid is the kernel's reliability test, not its gate value.** The
CPU and the kernel now judge the same number, but the kernel's 25-ray model still
cannot settle a *comatic* field: its chief can land on the declared height while
the bundle's centroid sits percent away. Those are exactly the samples whose
verdicts part company, so a field whose centroid misses its height is deferred to
the CPU (and one more than ten times outside is rejected, because the CPU rejects
those too). The same applies to the glass edge at the beam, whose envelope depends
on where the aim settled.

**The deferral is decided per class, and measured.** A dump of every deferred
sample with the CPU's final verdict (500 k draws, `RAYWEAVE_SEED_GRID_DUMP`) gives
each class's cost and its agreement:

| class | deferred | CPU accepted |
|---|---:|---:|
| outermost chief (`chief:wide`) | 23 972 | 18 (0.08 %) |
| comatic field (`comatic:height`) | 4 186 | 501 (12 %) |
| chief height (`height`) | 44 | 0 |
| edge at beam (`edge`) | 200 | 7 (3.5 %) |
| height flip (part of `chief`) | 2 276 | 8 (0.35 %) |

The outermost-chief class is 78 % of the confirmation and the CPU rejects it in
99.92 % of the cases; its 18 accepted samples did not change the saved set. The
screen now rejects that class itself and keeps the other three (the comatic class
is where the seeds are). The list is `screenDeferClassList`, overridable with
`RAYWEAVE_SEED_DEFER_CLASSES` for a measurement.

**B3 measured: a rank-based rescue cannot work, but the measurement found a
class.** Re-checking what a bounded rescue of the best-ranked *device-rejected*
samples would recover (`RAYWEAVE_SEED_RESCUE_MEASURE=1` re-evaluates every
rejection on the CPU and dumps the pair) killed the idea: the shared rank is the
*pre-ray* violation, and every sample the device rejects at the field level has
passed those gates, so 181 642 rejections tie at rank 0. There is no ordering to
take the top K from, and recovering the freely-rescuable samples would mean
re-evaluating the whole field-rejection set (10 % of the draws) — the CPU path's
cost. The dump did show *where* the device is wrong, per class:

| device rejection | samples | CPU accepted |
|---|---:|---:|
| `gpu:bfd` | 817 045 | 0 |
| `gpu:height` | 133 939 | 196 (0.15 %) |
| `gpu:chief` | 112 821 | 38 (0.03 %) |
| `gpu:height_flip` | 8 507 | 37 (0.4 %) |
| **`gpu:air`** (air gap at the beam) | 270 | 86 (32 %) |
| `gpu:edge` | 94 | 9 (9.6 %) |

The `air` class is the air-gap-at-beam check, which reads the same beam envelope
the edge gate does and is therefore wrong for the same reason — but it was
device-final. Deferring it (one line, `screenDeferClassList`) costs 270 CPU
evaluations per 2.5 M draws and recovers **11 feasible and 3 saved** for about a
second. The height-flip class is next (0.4 %) but costs ~2 s for two feasible and
no saved, so it stays device-final.

On the aligned profile, 5 chunks of 500 k draws (2.5 M):

| run | feasible | saved | wall | usable |
|---|---:|---:|---:|---:|
| device, every class deferred | 32 | 13 | 42.8 s | 11 / 13 |
| device, chief class rejected | 27 | **13** | 24.0 s | **11 / 13** |
| device, chief class rejected + patch commit | 27 | 13 | 22.5 s | 11 / 13 |
| device, + surface buffer reuse | 27 | 13 | 21.5 s | 11 / 13 |
| device, + stop search, chief and input buffers reused | 27 | 13 | 20.8 s | 11 / 13 |
| device, + air-gap class deferred | 38 | 16 | 21.8 s | 14 / 16 |
| **device, + save path fixed** | **38** | **17** | **22.9 s** | **15 / 17** |
| CPU, same document | 41 | 21 | 55.8 s | 20 / 21 |

So the device is **2.5x** the CPU's speed and delivers **1.8x its usable starts
per hour** (15 of 17 saved are usable, against 20 of 21), with 93 % of the CPU's
feasible set. At 50 k chunks the same comparison is 27.7 s against 70.4 s (2.5x).

**The save path lost seeds twice, for reasons that were not the lens.** The dump
(`RAYWEAVE_SEED_SAVE_DUMP=1`, per feasible sample: score, selected, saved, why)
showed two things:

- The final confirmation ran the *first-order repair again* on a candidate whose
  vector already carried it, and the second solve could move the curvatures off
  the ones the cam had been solved with: the seed then failed the rear position's
  EFL gate (`efl:tele`) it had just passed in the batch, and was dropped. The
  confirmation now measures the candidate as it is (`evaluateFullSeed`'s
  `prepared` flag); the drops moved to the legitimate rim gate and one seed per
  2.5 M was recovered.
- A pool smaller than the clustering's minimum size cannot form a family: HDBSCAN
  labels most of it noise, and `SelectByCluster` never takes a noise point. A run
  that found four feasible samples handed over one of them (3 noise, 1 saved).
  A pool that small is now kept by score instead of clustered.

The rim gate itself is path-consistent: the same sample drops on both paths with
the same reason (`rim:wide/4`, `rim:tele/6`). What remains of the saved gap is the
pool's composition — the device's feasible set is a slightly different subset of
the CPU's, and whether a lens survives the rim gate is a property of the lens.

**The evaluation reuses the surface buffer instead of copying it per sample.**
`FinalConfigs` deep-copies every surface of every config, and the evaluation calls
it per sample: 9.4 GB of copies for 500 k draws, 40 % of everything the run
allocated. `FinalConfigsScratch` writes into a buffer the optimizer owns (one
optimizer per worker, and nothing retains the transient layout), which takes that
to 0.3 GB and the run's total allocations from 24.3 GB to 14.8 GB. The single
500 k run fell from 4.0 s to 3.8 s. Three more buffers followed, and took the run's total allocations from 14.8 GB to
7.9 GB per 500 k draws: the gap stop's placement search now probes into one
scratch layout instead of allocating a surface slice per bisection step (5.5 GB
to nothing; it was the confirmation's largest); the field aim and the image-height
measurement reuse the engine's result buffer (`TraceRayReuse`), which halves the
chief traces' per-surface slices (3.2 GB to 1.8 GB); and a batch reuses its
per-sample input vector (`seedScatterInto`), copying only a feasible sample's
vector into its candidate. The campaign fell from 21.5 s to 20.8 s with the same
27 feasible / 13 saved / 11 usable.

**Stage 2's verdicts agree.** The second pass (the materialized stop and the
cam's other positions) has its own screen, so its rejections were measured the
same way (`RAYWEAVE_SEED_STAGE2_MEASURE`, which re-evaluates every stage-2
rejection with the CPU's own two-pass evaluation). On 2.5 M draws the screen
rejected 3 140 stage-1 survivors: 1 100 at its own first-order gates (`gpu:efl` /
`gpu:bfd` of the rear position), of which the CPU accepts **7** (0.22 % of the
rejections); the rest are prep failures ("no stop plane produces an entrance
pupil", "the stop plane falls outside the air gap") that the CPU reproduces with
the same numbers to the sixth decimal.

The **device cam kernel is not in this document's path**: it caps a solve at six
airspaces and the campaign moves eight, so the prep solves the cam on the CPU and
the screen judges that layout. Raising the cap to eight was measured
(`RAYWEAVE_SEED_CAM_CHECK`). The kernel keeps a converged answer untouched — fed
the CPU's solved layout it reports 0 iterations and agrees to 3e-7 mm — but the
cam problem is underdetermined (two residuals against n airspaces), and from the
*raw* layout the two solvers land on different members of that family: 1.65 mm
apart on average, worst 4.9 mm on the test fixture, and the campaign's feasible
count moved from 45 to 12 per 2 M draws once the screen judged the device's
branch. A `motion_weight` large enough to pin the family does not help: the CPU
then stops converging at its 1e-9 tolerance, so the point the CPU picks is a
property of its damping path, not of the problem. The cap therefore stays at six
and the interface is the CPU solve; a determined cam (extra conditions) is what
would let the device take over. The solve stays on the CPU not because the
device's point is worse — on 2 M draws it passed the second pass slightly more
often (5.8 % against 4.4 %) — but because switching solvers changes the
campaign for a 1–3 % share of the wall time. Where the kernel's paraxial is compared with the
CPU's on the identical layout they agree to 1e-5 (`RAYWEAVE_SEED_PARAXIAL_DUMP`),
so the 7 are the margin, not the solver. The remaining feasible gap (38 against
41) is therefore the *cascade*: the device accepts a slightly broader stage-1 set
(268 against 225 per 200 k), and the survivors' stage-2 pass rate differs with it.

**The commit patches the layout instead of rebuilding it.** The prep's second
`FinalConfigs` (after the kernel returns the solved curvatures) is gone: the first
pass reads one config, so the solved curvatures and the focus thickness are
patched into the flattened layout the screen already holds — and into x, for the
CPU confirmation to rebuild from. The paraxial index vector is computed once per
batch, because only a material variable would move it, and the flatten covers only
the configs the pass's screen reads (the first pass one, the second the rest).
Prep fell from 2.34 s to 2.04 s per 500 k draws, and the per-sample comparison
still agrees (87 378 of 87 378 solved samples, mean EFL difference 9e-6 mm). The
flatten half is inside the noise of the build phase, which FinalConfigs dominates;
it is kept because it removes work and memory nothing reads.

**The aim no longer pays for a grid it does not read.** For a prescribed pupil
(`entrance_pupil_centre` or `vignetting_centre`) the height is the chief's hit and
the aim's reach question is answered by that same ray; the pupil grid it traced
first could only turn a chief-reached field into a rejection, which the field's
own ray verdict does after the aim anyway. Dropping it for the prescribed branch
made every aim step one chief trace instead of a 25-ray grid: the CPU confirmation
fell from 188 us to 126 us per sample, the CPU path itself from 91.2 s to 70.4 s
(50 k chunks), and the confirmation was then halved again by the class decision.

## Final benchmark

Hardware: **Mac mini (Mac16,10), Apple M4, 10 cores (4 performance + 6
efficiency), 24 GB**, macOS 27.2.1 (build 26B131), Go 1.27.4 darwin/arm64, Metal
through WebGPU (adapter "Apple M4", hardware device).

Document: the 35–70 mm r6 varifocal profile (8 elements, two configurations, d
line), six campaigns of **400 M draws each** (`--draws 10000000 --chunks 40
--hours 0 --scramble 1 --stop-materialize true --save 'c%d-s.svg'`). Quality is
measured by re-reading the saved documents with `zoom` (a sample of 300 per run;
usable = every config's `min_rim_gap >= 0.2`, `min_edge_thickness >= 0.5` and
`vignetting >= 0.5`; the edge is warn-only at save, so a saved seed can fall
below it and is then counted as not usable).

| run | feasible | saved | usable (est.) | wall | samples/s | usable/h |
|---|---:|---:|---:|---:|---:|---:|
| CPU | 5 069 | 325 | 297 | 5 975 s | 66.9 k | 179 |
| **GPU, default** | **9 915** | **344** | **322** | **2 649 s** | **151.0 k** | **437** |
| GPU, `confirm_field: false` | 46 | 21 | 16 | 1 800 s | 222.2 k | 32 |
| GPU, `screen_margin 1.00 / confirm_band 0.02` | 9 830 | 343 | 322 | 2 610 s | 153.3 k | 444 |
| GPU, `screen_rings 4 / spokes 12` | 9 880 | 350 | 328 | 2 669 s | 149.8 k | 442 |
| GPU, every class deferred (chief included) | 9 354 | 298 | 278 | 5 257 s | 76.1 k | 190 |

**The device is 2.26x the CPU's speed and 2.4x its usable starts per hour**
(437 against 179), and its best seed is better (score 757 against 880). At this
chunk size it finds **1.96x the CPU's feasible set** (9 915 against 5 069): with
ten million draws per chunk the first stage is twenty times larger than in the
500 k chunks used during the work, the keep list holds better centres, and the
stage-2 draws around them hit far more often. The *saved* count stays close (344
against 325) because the handover is capped by the per-chunk selection and the
save gates, not by the feasible set.

The speed options, measured on the same stream:

- **`confirm_field: false` is the speed ceiling**: 222 k/s (3.3x the CPU) for 46
  feasible and 21 saved. The screen's field model is where the seeds live.
- **The margin/band and the screen density do not matter at this scale**: the
  tight run differs by 0.9 % in feasible and 0.3 % in saved, the dense grid by
  0.4 % and 1.7 %, both inside run-to-run noise. The earlier 2.5 M result that
  made the tight setting look better was a small-sample artifact.
- **Deferring the chief class hurts**: 9 354 feasible / 298 saved in 5 257 s,
  slower *and* fewer seeds than the default. The 2.5 M measurement that
  suggested the opposite was an artifact of the tiny pool; the class stays
  device-final.
- `--hours 0` is required for a benchmark of this shape: `seed sweep` stops at
  its one-hour budget otherwise (the first attempt silently ended at 24 of 40
  chunks).

## Acceptance

1. Identical 100-chunk stream (`--draws 50000 --chunks 100 --scramble 1
   --stop-materialize true`, device the only difference): wall time, samples/s
   and **post-gate saved** are reported; GPU feasible within 10 % of the CPU's
   38 and post-gate saved within 10 % of the CPU's.
2. 1 h campaign at 50 k chunks: GPU samples/s at least 1.5× the CPU's, and GPU
   **usable starts** at least 90 % of the CPU's, where usable is the `zoom`
   validation above.
3. The rim gate's own evidence: every saved seed passes `zoom`'s `min_rim_gap >=
   gates.rim.min` bit-for-bit, on both paths, for any worker count.
4. `go test ./...`, `go vet ./...`, `GOOS=windows go build/vet`,
   `staticcheck` (2026.2.2 or newer).
5. seed.md's *Gates*, *Apertures are not a gate*, *Device selection* and
   *Performance* sections describe the final behaviour; this file is removed and
   its facts folded into seed.md.

Measured against these targets, the final benchmark above meets the rate and
usable criteria (2.26x the CPU's samples/s, 2.4x its usable starts per hour) and
the saved count within 6 % (344 against 325). The feasible count no longer
matches the CPU's within 10 %: at large chunks the device finds 1.96x as many
(9 915 against 5 069), which is a yield advantage of the larger first stage, not
a divergence of the rules.

## Reproducing the measurements

```sh
# 1 h campaign, both devices, identical chunk size
rayweave seed sweep --draws 50000 --chunks 0 --hours 1 --scramble 1 \
    --stop-materialize true --save 'c%d-s.svg' --device cpu --out camp-cpu
rayweave seed sweep --draws 50000 --chunks 0 --hours 1 --scramble 1 \
    --stop-materialize true --save 'c%d-s.svg' --device gpu --out camp-gpu

# identical sample stream (chunks 1..100): wall time, samples/s, post-gate saved
rayweave seed sweep --draws 50000 --chunks 100 --scramble 1 \
    --stop-materialize true --device cpu --out range-cpu
rayweave seed sweep --draws 50000 --chunks 100 --scramble 1 \
    --stop-materialize true --device gpu --out range-gpu

# usable-start validation of a saved seed (or a sample of a campaign)
rayweave zoom < c1-s0.svg        # w_rim / t_rim >= 0.2, t_vigmin >= 0.5

# drop reasons (saved:/confirm: lines), fatal log volume: 2.6 GB for 30 chunks
RAYWEAVE_SEED_DEBUG=1 rayweave seed sweep --draws 50000 --chunks 30 ...
grep -a 'saved: dropped\|confirm: dropped' <stderr log>

# per-sample comparison of the two paths on one draw stream: one JSONL line per
# sample (index, stage, key, the screen's score when it had one)
RAYWEAVE_SEED_VERDICTS=1 rayweave seed run --draws 5000000 --device cpu < doc.yaml > cpu.yaml 2> cpu.jsonl
RAYWEAVE_SEED_VERDICTS=1 rayweave seed run --draws 5000000 --device gpu < doc.yaml > gpu.yaml 2> gpu.jsonl
grep '"stage":4' cpu.jsonl | sed -E 's/.*"index":([0-9]+).*/\1/' | sort -n > cpu.ok
grep '"stage":4' gpu.jsonl | sed -E 's/.*"index":([0-9]+).*/\1/' | sort -n > gpu.ok
comm -23 cpu.ok gpu.ok | while read i; do grep -F "\"index\":$i," gpu.jsonl; done
```

## Open questions

- The repair cannot open a drawn position's gaps (its EFL is held by the closing
  curvature, and opening a sampled gap changes the design the sample was found
  for), so a wide-position rim failure still rejects the seed. On the r6
  measurement the CPU loses none that way and the GPU loses one; if a document's
  drawn position fails more often, the next lever is a closing-curvature re-solve
  on the saved geometry, not a wider box.
- Is B1 alone enough in practice, or does B2 carry most of the recovery? B2
  changes the device's ray cost, so it must be measured, not assumed.
- Should the aim threshold be a constant in `seed_gates.go` or a document knob
  (`optimization.seed.gates.aim`)? A constant keeps the document surface small;
  a knob is justified only if campaigns differ in tolerance.
- The same device/CPU asymmetry may affect `pso` and `optimize` device
  exploration. Out of scope here; check separately before assuming parity.
