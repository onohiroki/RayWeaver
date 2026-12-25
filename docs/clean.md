# `rayweave clean` — strip calculation results from a pipeline document

`clean` reads a pipeline YAML document from stdin, removes every *calculation
result* section and writes the remaining configuration back to stdout. It is the
inverse of the analysis commands: `chief` (and optionally `trace`) accumulates
results, `clean` turns the result document back into a loadable input.

No rays are traced; the command only edits the document.

## Usage

```sh
rayweave clean < result.yaml > clean.yaml

# show what was dropped
rayweave clean --verbose < result.yaml > clean.yaml 2>removed.jsonl
```

| Flag | Description |
|---|---|
| `--verbose` | print the removed fields as JSONL on **stderr**, one line per field: `{"field":"analysis_results","count":3}` (`count` is the number of entries for array fields, `1` for scalar sections) |

`clean` is a YAML-only command: it takes no computation settings, so there is
nothing for the CLI/YAML three-principles rule to apply to.

## What is removed

| Field | Produced by |
|---|---|
| `chief_rays` | `chief` |
| `results` | `trace` / `trace single` |
| `configs[].chief_rays` | `chief --all-configs` / `chief --configs` |
| `configs[].results` | `trace` (per-config rays) / `trace --configs` |
| `paraxial_result` | `paraxial` |
| `analysis_results` | `analysis` (all kinds, including `spot`, `ray-fan`, `wavefront` and `psf`), `chief --ray-fan` |
| `opt_results` | `optimize` (including `spot_flatness[]`, `back_focus[]`, `glass_attraction`, `snap`, `constraints`) |
| `global_result` | `escape` / `pso` |
| `global_minimum` | `escape --save` / `pso --save` (the index/merit/status provenance block written into each saved minimum file) |
| `vignetting_result` | `vignette` |
| `asphere_candidate_result` | `asphere` |
| `focus_comparison` | `focus mtf` / `focus psf` / `focus spot` |
| `stop_insert_result` / `stop_remove_result` | `stop insert` / `stop remove` (the conversion report; the converted surface list and `chief.pupil` stay) |
| `seed_result` | `seed run` (candidates, families, funnel and parameters) |
| `seed_sweep_result` | `seed sweep` (campaign totals and `out_dir`) |
| `seed_candidates` | `seed run` / `seed sweep` (the usable-seed records: the geometry, measurements and variable vectors the selection reads) |
| `seed_selection_result` | `seed select` (the handover list `escape --seeds` / `pso --seeds` reads) |
| `glass_sweep_result` | `glass sweep` (the ranked glass combinations) |
| `glass_rank_result` | `glass rank --merit-cost` (the optical-merit cost of snapping to the catalog) |
| `glass_assign_result` | `glass assign` (the explicit slot assignments and the slots left as model glass) |
| `glass_selection_result` | `glass select` (the chosen combinations and their lens files) |
| `optimization.glass.candidates` | `glass rank` (the per-slot candidate list a sweep reads; re-rank after cleaning) |
| `optimization.field_resolution` | `optimize` / `optimize snap` / `escape` / `pso` (the per-field image-height resolution the run froze at its start geometry) |

Only the fields above are touched; a field that is absent is simply not
reported (and not listed by `--verbose`).

`seed_selection_result` is a computed result, so `clean` removes it. It is also
the handover list `escape --seeds` / `pso --seeds` consumes, so clean a
`seed select` document only when the multi-start list is no longer needed.

## What is preserved

- **Configuration**: `metadata`, `notes`, `chief` (fields, pupil, aperture,
  reference surface, …), `configs`, `optimization` (except
  `optimization.field_resolution`, above), and the analysis *settings*
  sections (`psf`, `wavefront`, `focus`, `vignette`, `asphere_candidate`, …) —
  so a cleaned document can be re-run exactly as before.
- **The top-level `stop` section** (`surface_id` / `physical_z` / `diameter`),
  which `chief` writes but which may equally be hand-entered as input; it is
  configuration, not a calculation result. `rayweave stop remove` deletes it
  with the surface it names.
- **The `stop_insert` section**, the `rayweave stop insert` placement settings
  (`anchor`, `id`), along with the inserted surface itself and
  `chief.pupil`.
- Input data such as `rays` … — note that `results` (the traced output of
  `rays`) *is* removed, while the `rays` definitions stay. The same applies per
  config: `configs[].rays` (a ray definition) stays, while
  `configs[].chief_rays` and `configs[].results` are removed.

## Metadata

Like every other subcommand, `clean` stamps the output with its own identity:
`metadata.tool.name` / `url` / `schema_version` are reset to RayWeaver's own
values (a foreign `tool.name` would otherwise survive the round trip),
`metadata.tool.generator` / `command` / `version` record this invocation and
`created_at` is refreshed. See [format.md](format.md).

## Pipeline

```sh
# analyse, then go back to a reusable input
rayweave chief < lens.yaml | rayweave clean > lens-chief.yaml

# re-run the cleaned document: configuration only, no stale results
rayweave clean < escape-result.yaml | rayweave chief
```

`clean` is also how a stale result section is dropped before piping a document
into a command that would otherwise mix old and new data (`list`, `escape`,
`optimize`).

See [README.md](README.md) for the full command index.
