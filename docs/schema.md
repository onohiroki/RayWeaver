# YAML schemas (`rayweave schema`)

`rayweave schema` prints JSON Schema (draft 2020-12) for the pipeline YAML
document a subcommand reads (**input**) or writes (**output**). The schemas are
generated from the document Go types in `internal/types`, so the YAML shape has
one source of truth, and they are available both on the CLI and over MCP.

```
rayweave schema                              list the topics and available kinds
rayweave schema <topic> [input|output]       one single-word command (default: input)
rayweave schema <topic> <subtopic> [input|output]
```

The positional `input` / `output` word selects the kind; without it the input
schema is printed. Schemas go to stdout as indented JSON (no wrapper), so they
pipe directly into `jq` or an editor.

```sh
rayweave schema chief                       # input schema of chief
rayweave schema chief output                # result sections chief writes
rayweave schema seed sweep input            # nested subcommand
rayweave schema stop insert output
rayweave schema graph spot                  # the graph schema is shared by every kind
rayweave schema analysis spot               # analysis kinds share the analysis schema
rayweave schema seed sweep > sweep.schema.json
```

## Partial schemas

A command reads a small part of the pipeline document and passes the rest
through. Each schema is therefore **partial**:

- the root lists only the top-level sections that command reads (input) or
  writes (output), and allows any other top-level section
  (`additionalProperties: true`);
- every type inside a listed section is **strict**
  (`additionalProperties: false`), so a typo inside `chief` or a surface is
  reported rather than silently ignored;
- the schema is self-contained: referenced types live under `$defs`, there are
  no external `$ref`s.

The input schema of `chief` describes `metadata`, `glass_catalog`,
`coating_catalog`, `spectrum`, `configs` and `chief`. A larger document that
also carries `optimization` or `chief_rays` is still valid input: the extra
top-level keys are allowed. But a `chief` document that is fed to `trace` can
be validated against `trace input`, which lists `rays` and `chief_rays` too.

Output schemas list the result sections a command writes (for example
`chief` writes `chief_rays`, `results` and `configs`) and follow the same rule.
They are not validators for the complete stdout document: the input sections
the command copied through are allowed but not listed.

`tmm` is not a pipeline document: its schemas are the `TMMInput` and `TMMOutput`
objects directly.

## What is enforced, and what is not

JSON Schema checks structure: field names, types, array element types, nullable
optional mappings, enums for closed vocabularies (surface types, grid types,
pupil modes, constraint kinds, glass types, ...), `[x, y, z]` vector lengths,
and a few required keys (`pupil.mode`, `merit_term.kind`, ...). Descriptions
name the units and defaults of fields.

Semantic rules remain with the parser and the subcommand:

- reference integrity (field indices, surface IDs, config ids, variables);
- mutually exclusive or one-of-a-kind settings (`aperture` brightness units,
  `pupil.mode` vs `stop_surface`/`axial_position`, ...);
- units and ranges that depend on the optical problem;
- values accepted for backward compatibility (for example a numeric config
  `id` or the legacy `wavelength2` merit key), and removed keys the parser
  rejects with a migration message (they are absent from the schemas).

A document that validates against a schema can still be rejected by the
command; a document that fails the schema is worth fixing first. For a semantic
check run the command itself or `rayweave validate`.

## Topic resolution

Topics follow the CLI command tree (`help` does the same):

| Form | Examples |
|---|---|
| bare command | `chief`, `trace`, `optimize`, `escape`, `pso`, `cam`, `graph` |
| command + subtopic | `trace single`, `optimize snap`, `escape extract`, `pso extract`, `cam prune` |
| required subtopic | `seed run\|sweep\|select\|merge`, `glass rank\|sweep\|select\|assign\|merge`, `stop insert\|remove` |
| graph kinds | `graph spot`, `transverse`, `longitudinal`, `mtf`, `psf`, `opd`, `opd-map`, `element-powers`, `sheet` (aliases such as `fan`, `long`, `a4` resolve to the canonical kind) |
| analysis kinds | `analysis spot`, `psf`, `wavefront`, `ray-fan`, `distortion`, `color`, `field-curvature`, `relative-illumination`, `encircled-energy`, `seidel`, `footprint`, `pupil-aberration`, `angle-vs-height` share the `analysis` schema |
| shared-contract kinds | `focus mtf\|psf\|spot` resolve to the shared `focus` schema |

- `rayweave schema seed` (and `glass`, `stop`) is an error naming the required
  subtopics; it never prints a combined schema.
- Every graph kind shares one schema (`rayweave schema graph`, `graph spot`,
  `graph mtf`, ... all return the same document); it is the document graph
  reads, not a different format per kind.
- `rayweave schema` with no arguments lists every topic, subtopic and whether
  input/output is available.

### Commands without one side

An absent schema is an error naming the reason, not an empty schema:

| Command | Missing | Reason |
|---|---|---|
| `plot`, `graph ...` | output | writes SVG or PNG, not a pipeline document |
| `export` | output | writes a foreign lens format (ZMX/SEQ/LEN/optiland/rayoptics/ruby) |
| `list`, `query` | output | read-only views / selector-dependent output |
| `import` | input | reads a foreign lens format, not YAML |
| `tmm` | — | input/output are the TMM objects, not the pipeline document |

`clean` has both: its input schema is the full pipeline document and its output
schema is every input section plus `stop` (the fields `clean` preserves).

## Schema conventions

- `$schema` is `https://json-schema.org/draft/2020-12/schema`;
- `$id` is
  `https://github.com/onohiroki/RayWeaver/schema/v1/<topic>[/<subtopic>]/<input|output>.json`;
- `x-rayweave-schema-version` is the pipeline YAML schema version (`1`, the
  same value as `metadata.tool.schema_version`);
- `x-rayweave-command` / `x-rayweave-kind` name the resolved command and
  `input`/`output`;
- optional pointer sections are nullable (`anyOf: [schema, {type: "null"}]`), so
  an empty YAML section (`merit:`) is accepted as the parser accepts it;
- `Vec3` is a 3-number array (`[x, y, z]`, mm), `JonesVector` a 4-number array
  (`[Re(Ex), Im(Ex), Re(Ey), Im(Ey)]`);
- `material` is either a scalar catalog name/`AIR` or an object with
  `key`/`nd`/`vd` (and the optional `type` hint);
- `surface` accepts `radius` or `curvature`, plus the type-specific fields;
  surface type is an enum (`sphere`, `asphere_polynomial`, `radial_polynomial`,
  `asphere_zernike`, `phase_fresnel`, `thin_lens`).

## Over MCP

The MCP server exposes the same bytes as resources:

| URI | Contents |
|---|---|
| `rayweave://schemas` | index of every available schema |
| `rayweave://schema/<topic>/<kind>` | e.g. `rayweave://schema/chief/input`, `rayweave://schema/chief/output` |
| `rayweave://schema/<topic>/<subtopic>/<kind>` | e.g. `rayweave://schema/seed/sweep/input`, `rayweave://schema/stop/insert/output`, `rayweave://schema/graph/spot/input` |

The MIME type is `application/schema+json`. An absent schema (for example
`rayweave://schema/plot/output`) is a resource error naming the reason. The
server instructions mention the schema resources, and `rayweave://schemas` is
the browsable index.

## Examples

Validate a document against a command's partial schema with any draft 2020-12
validator (for example the Python `jsonschema` package or a JSON Schema-aware
editor):

```sh
# write the schema beside the document and point the editor at it
rayweave schema optimize > optimize-input.schema.json
# add to the YAML:  # yaml-language-server: $schema=./optimize-input.schema.json
```

```python
import json, yaml
from jsonschema import Draft202012Validator
schema = json.load(open("optimize-input.schema.json"))
Draft202012Validator(schema).validate(yaml.safe_load(open("lens.yaml")))
```

```sh
# extract a schema for a nested command
rayweave schema glass sweep input | jq '.properties | keys'
# -> ["cam", "chief", "coating_catalog", "configs", "glass_catalog", "metadata", "optimization", "paraxial", "spectrum"]
```

Related manuals: [format.md](format.md) for the pipeline document format,
[mcp.md](mcp.md) for the MCP resources, and each command's own manual for its
YAML sections and semantics.
