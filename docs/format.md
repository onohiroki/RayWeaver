# Pipeline document format

RayWeaver pipeline subcommands (`chief`, `trace`, `paraxial`, `vignette`,
`optimize`, `escape`, `asphere`, `analysis`, `scale`, `plot`) read a single YAML
document from stdin and write a single YAML document to stdout. Every document
carries a top-level `metadata:` block that identifies it as RayWeaver-managed
and records its generation provenance.

## `metadata`

| Field                | YAML key              | Presence        | Meaning |
|---|---|---|---|
| `Tool.Name`          | `tool.name`            | required (output) | Document owner. Always `RayWeaver` on output. A non-`RayWeaver` value on input is reported as a warning. |
| `Tool.URL`           | `tool.url`             | required (output) | Project repository: `https://github.com/onohiroki/RayWeaver`. |
| `Tool.Version`       | `tool.version,omitempty` | output-time | `rayweave` build version, including the embedded short git revision (e.g. `0.1.0+ed0c5a7d2a1c`; `.dirty` marks a modified build). `-ldflags '-X main.Version=... -X main.Commit=...'` overrides the version or revision. |
| `Tool.SchemaVersion` | `tool.schema_version`  | required | Pipeline-YAML schema version (currently `1`). Replaces the legacy top-level `version` field, which is no longer written. |
| `Tool.Generator`     | `tool.generator,omitempty` | output-time | The subcommand that produced this document (`chief`, `trace`, …). |
| `Tool.Command`       | `tool.command,omitempty` | output-time | Subcommand arguments (excluding the binary name), for reproducibility. |
| `CreatedAt`          | `created_at,omitempty` | output-time     | Generation time, RFC3339 UTC. |
| `Title`              | `title,omitempty`       | input/round-trip | Optional lens/document title. Importers populate it from source titles, exporters prefer it over config names, and graph headings show it. |
| `Notes`              | `notes,omitempty`      | input/round-trip | Free-form human annotation. |

Example of a document produced by `rayweaver chief`:

```yaml
glass_catalog:
    entries: []
metadata:
    tool:
        name: RayWeaver
        url: https://github.com/onohiroki/RayWeaver
        version: "0.1.0+ed0c5a7d2a1c"
        schema_version: 1
        generator: chief
        command: ["--field", "0", "--wl", "0.588"]
    created_at: "2026-08-11T09:14:14Z"
configs:
    - id: config1
      surfaces: []
```

### Hand-written input

Input files written by hand or by `rayweaver import` carry only the identity
trio so they are recognisable as RayWeaver documents:

```yaml
metadata:
    tool:
        name: RayWeaver
        url: https://github.com/onohiroki/RayWeaver
        schema_version: 1
notes: "US2645157 triplet, f/4"
...
```

`metadata` is optional on input: documents without it are accepted (and produce
no warning) for backward compatibility. When present with `tool.name` set to
something other than `RayWeaver`, the parser emits

```
rayweave[<cmd>]: input metadata.tool.name = "..." is not RayWeaver; continuing
```

on stderr and continues.

## SVG container (plot output)

`rayweave plot` can embed the input pipeline document inside the SVG output's
`<metadata>` block (`--embed-document`, and by default when SVG is written to
stdout). The embedded payload is the input YAML converted to flow style, with
comments stored separately; see [plot.md](plot.md#embedded-document-svg). When
such an SVG is piped back into RayWeaver, the embedded document is extracted
automatically (except `import`).

## Pipeline document shape

Top-level sections (all except `metadata` may be `omitempty`):

| Section             | Tag                          | Meaning |
|---|---|---|
| `glass_catalog`     | `glass_catalog,omitempty`    | Glass / dispersion definitions. |
| `coating_catalog`   | `coating_catalog,omitempty`  | Thin-film coating material definitions. |
| `spectrum`          | `spectrum,omitempty`         | Continuous source spectrum (`curve`, `range` nm, `step`/`optimize_step` nm, `entries`) used by the `spectral` wavelength set. |
| `metadata`          | `metadata,omitempty`         | Document identity & provenance (above). |
| `gpu_adapters`      | `gpu_adapters,omitempty`     | WebGPU adapter list written by `seed --gpu-list`; machine information, not lens data or an optimisation setting. |
| `seed_result`       | `seed_result,omitempty`      | Written by `seed run`: candidates, families, funnel and parameters. |
| `seed_sweep_result` | `seed_sweep_result,omitempty`| Written by `seed sweep`: campaign totals and `out_dir`. |
| `seed_candidates`   | `seed_candidates,omitempty`  | Written by `seed run` / `seed sweep`: the usable-seed records (`seed select` reads them). |
| `seed_selection_result` | `seed_selection_result,omitempty` | Written by `seed select`: the handover list `escape --seeds` / `pso --seeds` reads. |
| `optimization`      | `optimization,omitempty`     | Multi-config optimizer definition. |
| `configs`           | `configs,omitempty`          | Lens surfaces, fields, wavelengths, ray paths (one or more), plus the per-config ray pipeline (`chief_rays`, `rays`, `results`) written by `chief --all-configs` and `trace`. |
| `chief`             | `chief,omitempty`            | Chief-ray / pupil-grid parameters. |
| `rays`              | `rays,omitempty`            | Explicit ray list to trace. |
| `paraxial`          | `paraxial,omitempty`        | Paraxial-analysis parameters. |
| `asphere_candidate` | `asphere_candidate,omitempty`| Asphere candidate selection settings. |
| `psf`               | `psf,omitempty`              | Point-spread-function settings. |
| `vignette`          | `vignette,omitempty`         | Vignetting solver settings. |
| `scale`             | `scale,omitempty`            | EFL-scaling settings. |
| `stop_insert`       | `stop_insert,omitempty`      | `rayweave stop insert` settings: multi-config placement anchor (`rear` / `front`) and the surface ID to insert. |
| `cam`               | `cam,omitempty`              | First-order cam-solve settings (cam surfaces, per-position EFL targets, fixed image plane). |

`configs[].wavelengths[]` is the design wavelength table: `value` (mm),
optional `label` (d/F/C/g), and `weight` (a non-positive weight excludes the
line). A merit term or an evaluation command selects it with
`wavelength_set: design`; the other modes are `spectral` (the document
`spectrum`) and `custom` (an explicit `wavelengths: [{value, label, weight}]`
list). The definitions and weighting rules are in
[methods/polychromatic.md](methods/polychromatic.md).

### Surface clear-aperture fields

Every surface carries one `diameter` (mm, a diameter — the tracer halves it
internally) or none. The two states mean different things:

| Field | State | Meaning |
|---|---|---|
| `diameter` | fixed | Declared hardware. The ray trace, the merit and every report clip at it, and no fit pass resizes it (a `diameter` optimisation variable is ordinary hardware optimisation). |
| *(omitted)* | fit-managed | The clear aperture is decided by an explicit fit pass. The solver does **not** clip at the last fit result; only `max_diameter` binds during optimisation. |
| `computed_diameter` | output | The value written by a fit pass (`chief --clear-aperture`, `vignette`). Reports, plots and exports clip with it (`diameter`, else `computed_diameter`, else `max_diameter`). It is a report, not hardware: a later fit overwrites it, and the optimiser ignores it. |
| `max_diameter` | fixed cap | Mechanical upper bound for a surface without a `diameter`. It clips the solver and the reports. On a surface that also declares `diameter` it is ignored and dropped from the output. |

A fit pass writes `computed_diameter` for every surface the beam reaches,
except the stop: on a fit-managed surface it is the realised clear aperture,
capped at `max_diameter`; on a fixed surface it is a bounded report
(`<= diameter`). A surface the beam never reaches keeps its previous report,
and the fit warns.
The stop surface itself must declare a `diameter` — a fit-managed surface
cannot be the aperture stop. The fit clearance defaults to 0.2 mm
(`--clearance-mm`, `vignette.clearance_mm`).

`--freeze` (on `chief --clear-aperture` and `vignette`) turns fit-managed
surfaces into fixed ones: `computed_diameter` becomes `diameter`, and both
`computed_diameter` and `max_diameter` are removed. A fixed surface's
`computed_diameter` report is kept.

`auto_aperture` was removed. It is a migration error that tells you to omit
`diameter` for a fit-managed surface (there is no `aperture: fit` key), and
to give `diameter` for fixed hardware.

Output documents inline the full input (preserving every section and `metadata`)
and append the computed result sections on top (e.g. `chief_rays`, `results`,
`paraxial_result`, `zoom_summary`, `cam_result`, `global_result`,
`stop_insert_result`, `gpu_adapters`, `seed_result`, `seed_sweep_result`,
`seed_candidates`, `seed_selection_result`, etc.), so a pipeline such as
`chief → trace → plot` stays pipe-compatible at every stage.

The one result written *into* an input section rather than appended beside it is
`optimization.field_resolution`: a solve records there the field angles it froze
for the fields the input declares by image height. It is what the run actually
measured, so it belongs with the settings rather than in a result block (and
`clean` removes it — see [clean.md](clean.md), [optimize.md](optimize.md)).

A second, explicit exception is the **per-config ray pipeline**:
`chief --all-configs` writes `configs[].chief_rays` and `configs[].rays`, and
`trace` writes `configs[].results` for every config that carries per-config
rays. A zoom position is a complete
system state (its own surfaces, fields and wavelengths), so its rays belong to
that position, not to the document as a whole; the top-level `chief_rays[]` /
`results[]` keep their single-config meaning (the first/selected config). The
per-config `chief_rays` and `results` are computed output and are removed by
`clean`; `configs[].rays` is a ray definition and is preserved, like the
top-level `rays` section.

## Machine-readable schema

`rayweave schema <topic> [<subtopic>] [input|output]` prints a JSON Schema
(draft 2020-12) describing the pipeline YAML sections a subcommand reads or
writes. The schemas are partial and generated from the same Go types as this
parser; see [schema.md](schema.md). The MCP server serves the same schemas as
`rayweave://schema/<path>` resources ([mcp.md](mcp.md)).
