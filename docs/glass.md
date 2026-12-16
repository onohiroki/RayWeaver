# Glass selection (`rayweave glass`)

A lens whose elements carry model glasses (`material: {nd: …, vd: …}` with `nd`
and `vd` optimization variables) has no real dispersion, so a final design must
swap those models for catalog glasses. The `glass` family does that; it is
independent of the `seed` campaign (the input is a lens document and its
optimization variables, so it also works on an optimized lens):

```sh
rayweave glass rank|sweep|select|assign|merge [options] < lens.yaml
```

`rank` proposes candidates per element, `sweep` evaluates the combinations,
`select` applies a sweep result, `assign` applies explicit choices, and `merge`
unions sweep results. The settings live in `optimization.glass`; the results
are `glass_rank_result`, `glass_sweep_result`, `glass_selection_result` and
`glass_assign_result`. `rayweave list glass` renders the catalog, the ranked
slots and those results.

```sh
rayweave glass rank --glass-file ~/catalogs/NIKON-HIKARI.agf --count 6 \
    < lens.yaml > ranked.yaml
# edit optimization.glass.candidates by hand (drop glasses, add others)
rayweave glass sweep --draws 200 --chunks 4 --keep 10 --out glass-camp \
    --save glass-camp/best < ranked.yaml > glass-result.yaml
```

**`glass rank`** finds every element whose `nd` *and* `vd` are free (a
shared variable bound across the positions or a local variable in the drawn
config), and writes one `optimization.glass.candidates` slot per element:

```yaml
optimization:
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
- **Candidates come from the document catalog and AGF.** A
  `glass_catalog.entries` item with a dispersion formula/coefficients (or a
  `type: tabulated` index table) is a real catalog glass. An explicit
  `type: model` entry is also a candidate, but it is only an nd/vd
  approximation: rank reports its count in the verbose summary and
  `glass assign` prints a note. The slot's own model glass is recorded as
  `model` (and its diagnostics) but is not in `glasses`; `--include-model true`
  adds the `nd:vd` point when a comparison sweep is wanted. A `type: catalog`
  entry without dispersion data is rejected unless AGF data supplies the same
  key. The key is `include_model` in the document; `include_current` is
  rejected with a message naming the replacement.
- `manufacturer` (repeatable `--manufacturer`) limits the catalog.
- `diagnostics` are first-order numbers at the reference wavelength, with the
  marginal ray (entrance-pupil height `EPD/2`) and the chief ray of the widest
  field traced paraxially from the entrance pupil: `power` is the element power,
  `axial_color` and `lateral_color` its thin-element colour contributions
  (`h²φ/ν` and `h·h̄·φ/ν`).
- `--verbose` prints the per-slot ranking to stderr. Glass commands route stderr
  through JSONL, so the default is one structured `glass_rank` event per slot
  (`slot`, `surface`, `config`, `metric`, `bindings`, the model `nd`/`vd`,
  the diagnostics and the full candidate list in `top`); when the candidates
  carry a manufacturer, the aligned `top_manufacturers` array is added. The
  rank is not squeezed into a `msg` string. `--verbose-format text` prints a
  compact table instead (the same table `list glass` shows): slot, surface,
  bindings, and the model glass followed by each candidate's manufacturer,
  recomputed `nd`/`vd` and distance. The `Mfr` column is omitted when no
  candidate has a manufacturer. `--log FILE` always records the structured
  JSONL events, even when stderr is the text table, so a log stays
  machine-readable. The candidate list stores the names; rank also embeds each
  candidate's full definition in `glass_catalog.entries`, so the manufacturer,
  distance and `nd`/`vd` are recomputed from the document even after the AGF
  source is gone.
- The candidate names are catalog keys, model entry names, or `nd:vd` if you add one by hand.
  **Edit the lists freely**: reorder, delete, or add any catalog key from the
  loaded catalog (a name the catalog does not know is accepted at sweep time and
  fails only if it cannot be resolved).
- The catalog comes from the document's `glass_catalog.entries`, from
  `--glass-dir DIR` (every `.agf` in the directory) and from the repeatable
  `--glass-file FILE`, written back as `glass_catalog.directory` /
  `glass_catalog.files`. rank also embeds the candidate definitions in
  `glass_catalog.entries`, so `rank | sweep | select | assign` does not depend
  on the AGF path surviving. A single-manufacturer AGF file belongs in
  `--glass-file`; `--glass-dir` takes a directory only.
- `--merit-cost` adds the optical-merit cost of discretising the glass, computed
  exactly as [`optimize snap`](optimize.md#snap-to-catalog-optimize-snap) does
  (one shared helper): every declared nd/vd pair is moved to its nearest
  **catalog** glass in normalised (nd, vd) space and the merit is evaluated
  before and after. It is a **diagnostic**: the lens in stdout is not snapped,
  and the section is only written when the flag is given:

  ```yaml
  glass_rank_result:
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
  error. `clean` removes the section with the other glass results.

**`glass assign`** applies an explicit choice without a sweep:

```sh
rayweave glass rank --count 6 --glass-file ~/catalogs/NIKON-HIKARI.agf \
    < lens.yaml | rayweave glass assign --set s3=E-FK5 --set s1=N-KZFS5 \
    > assigned.yaml
```

Only the named slots change: each gets the catalog glass's real dispersion and
loses its own `nd`/`vd` variables, while every other slot keeps its model glass
and its variables (so a later `optimize` can still move them). `GLASS` must be a
catalog key; an inline `nd:vd` and a `model` catalog entry are rejected because
they would leave the element without real dispersion. The slots come from
`optimization.glass.candidates` when the document has a rank result, and
are discovered from the `nd`/`vd` variables otherwise.

The design EFL is restored by the same repair the sweep uses (only the declared
curvature/thickness variables move); `--adjust-efl false` keeps the shifted EFL
and `--refocus true` puts the image plane on the paraxial focus. Both read and
write `optimization.glass.sweep.adjust_efl` / `.refocus`, the section a
sweep uses; a document that also carries `glass_sweep_result` falls back to the
policy the campaign recorded. `--save FILE` also writes the assigned document
(`.yaml` is added when the name has no extension); stdout always carries it.
The result records what was applied and what stayed model:

```yaml
glass_assign_result:
  applied:
    - slot: s3
      surface: 3
      config: wide
      bindings: [{config: wide, surface: 3}, {config: tele, surface: 3}]
      glass: E-FK5
    - {slot: s1, surface: 1, glass: N-KZFS5}
  model_slots: [s5]
```

**`glass sweep`** walks the Cartesian product of the slots' lists (65,536
combinations for eight slots × four glasses, for example). A combination is
scored by the field-, config- and wavelength-weighted spot RMS squared over the
reference config's design wavelengths (the first five, with their weights;
`optimization.glass.wavelengths` overrides them):

```
score = Σ_configs Σ_fields Σ_λ  w_config · w_field · w_λ · (RMSλ / 1 mm)²
```

The sweep settings live in `optimization.glass.sweep`: `draws`, `keep`,
`workers`, `chunks`, `hours`, `out`, `save`, `resume`, `chunk_start`,
`prefilter`, `adjust_efl`, `refocus`, `freeze_fields`, `field_scale`,
`fan_rays`, `grid_rings` and `grid_spokes`. The `--device` flag writes
`optimization.device.mode` (the shared optimization device), not a glass-local
key.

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

Each candidate records the reference config's `focal_length` **after** the repair,
the `efl_before` value the swap produced, the two colour spans and the color
metric used by the prefilter. The result also records the phase timings
(`prepare_seconds`, `score_seconds`, `confirm_seconds`) and the device counters
(`gpu_systems`, `cpu_fallbacks`), so a CPU run and a GPU run of the same range
can be compared without external timing.

```yaml
glass_sweep_result:
  sampled: 800
  prefiltered: 800
  evaluated: 800
  feasible: 800
  kept: 10
  best_index: 217
  combinations: 65536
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
reference and the GPU path traces the same pupil cells with `TraceMerit`. The
fixed GPU path groups every field of one config and wavelength into one device
system, sharing the surface prescription across fields (on a 2-config × 7-field
× 3-wavelength lens that is 6 systems per combination instead of 42), and
skips the per-ray surface-height read-back, which glass scoring does not use;
`gpu_systems` counts the device systems actually dispatched. A
surface with `min_glass_path`/`max_glass_path` is traced with the glass-path
check skipped on the device (`CanTraceMeritSweep`), so compare a fixed GPU run
with `--device cpu` when that gate matters. Without `--freeze-fields` the
sweep stays on the CPU and `--device` is ignored. Fixed fields are opt-in: they
can change the ranking relative to the per-combination resolution, especially
for the widest field.

**Meridional fan sampling.** `--fan-rays N` (odd N ≥ 3, YAML
`optimization.glass.sweep.fan_rays`) replaces the 32-ray polar grid with `N`
equally spaced rays along the field azimuth through the pupil centre; for the
default Y field direction this is the YZ fan. The outer rays sit at 0.95·R
(the same inset as `seed --score fan`) and every sample has uniform weight;
vignetting clips the fan as it clips a grid, and the score remains the
flux-weighted RMS about the centroid. Fan sampling requires
`--freeze-fields true` and launches the same points on CPU and GPU. `fan_rays:
0` (default) keeps the grid. The effective `fan_rays` is recorded in
`glass_sweep_result` and in every chunk file, and resuming a campaign with a
different sampler is rejected.

**Explicit polar grid.** `--grid-rings R --grid-spokes S` (YAML
`optimization.glass.sweep.grid_rings` / `grid_spokes`, both set together)
replaces the legacy 32-ray polar grid (`sqrt(32) -> 5×5 = 25` mid-ring rays)
with `R×S` mid-ring rays. The rings sit at `(i+0.5)/R`, spokes at
`(j+0.5)/S` with a half-sector rotation, and each ray keeps the legacy
`r/R` area weight (no centre ray); e.g. `3×4 = 12` rays, roughly half the
25-ray grid. Explicit-grid sampling requires `--freeze-fields true`, uses the
same launch points on CPU and GPU, is recorded in `glass_sweep_result` and
the chunk files, and is mutually exclusive with `--fan-rays`.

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
numbers, then the slot/glass combination and saved file); `list glass` renders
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

**`glass select`** reads one or more sweep result documents (stdin and/or
`--in FILE`, merged in memory) and applies one chosen combination to stdout:
the catalog glass replaces the model material, the sweep's `adjust_efl` /
`refocus` policy is replayed, and the nd/vd variables of the replaced elements
are removed. `--rank N` picks the N-th candidate in score order (1 = best, the
default) and `--index N` picks a combination by its `index` (mutually exclusive
with `--rank`; 0 is a valid index). stdout is the applied lens plus the input's
`glass_sweep_result` and `glass_selection_result` (the primary index, rank,
score, glasses and any saved file).

`--save PREFIX` is optional: it writes the primary lens to
`PREFIX<index>.yaml` (a format directive in PREFIX is expanded with the index).
`--save-top N` also saves the top N combinations and requires `--save`; the
primary is always part of the saved set, so `--rank 12 --save-top 10 --save
best` saves ranks 1..10 and rank 12.

**`glass merge`** unions the kept combinations of several sweep result
documents, for sharded or resumed campaigns:

```sh
rayweave glass merge --in campA.yaml --in campB.yaml > merged.yaml
rayweave glass select --in campA.yaml --in campB.yaml --rank 2 > selected.yaml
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
