# Glass catalog and material resolution

This document explains how RayWeaver resolves glass (optical material) data:
how materials are specified on surfaces in pipeline YAML, how the catalog is
populated from AGF files and built-in entries, and the precedence/fallback
behaviour at both import time and trace time.

## 1. Two data sources

Each surface in a lens file carries a glass name via `GLAS <name>`, which needs
its refractive index n and Abbe number νd (or a dispersion formula). RayWeave
has two sources:

| Source | Location | Contents | Precision |
|---|---|---|---|
| Built-in `commonGlass` | `internal/importer/importer.go` (map in Go code) | Only the **n and νd pair** for each glass | Approximate (Cauchy dispersion derived from n, νd) |
| External AGF catalog | `GLASS/` directory (via `--glass-dir`) | Full data: Sellmeier coefficients, wavelength range, manufacturer name, etc. | High precision |

The built-in table is a fallback dictionary for getting "known name, unknown
values" glasses minimally working with their known n and νd. When a complete AGF
catalog is available, it takes precedence in principle.

## 2. Resolution order (at parse time)

Each surface's `GLAS <name>` is resolved by the importer via
`addGlassEntryNDV` (`internal/importer/helpers.go`) in the following order:

1. **Inline n, νd** — a ZEMAX model-glass line `GLAS <name> <disp-flag> 0 <nd> <vd> ...`
   (disp-flag=1) carries nd/vd directly. Example: `___BLANK` → n=1.76499, νd=15.0.
2. **`"n:νd"` label convention** — a label of the form `1.517:64` is split.
3. **Built-in `commonGlass`** (`LookupGlass`) — the label matches the built-in table.
4. Otherwise → **unresolved model glass** (n=0). Reported as `unresolved` in sweeps.

## 3. AGF "upgrade" (after parsing)

In the later stages of `import` / `importsweep`,
`EnhanceGlassEntriesFromAGF` (`internal/importer/agf_lookup.go`) overwrites
entries with full AGF data, but only for labels that match.

- Matching uses `glass.Catalog.Lookup` (normalized key: hyphens/underscores stripped).
- On a match, `Type=Catalog`, Sellmeier coefficients, `ND`/`VD`, manufacturer
  name, etc. are copied over.
- This runs **only when `--glass-dir` is given** (`cmd/rayweave/import.go`).

## 4. Which one takes precedence

- **AGF wins as long as the label matches** (the built-in n/νd are overwritten by AGF values).
- Only when the label does not match is the built-in `commonGlass` n/νd used.
- In other words, the built-in table is a last-resort safety net reserved for
  names absent from the AGF catalog.

## 5. If the same glass later appears in the AGF catalog

Matching uses a dynamic normalized key. If a future AGF catalog lists the same
glass as `H-LAF2` (normalized `HLAF2`), it automatically matches the built-in
`H_LAF2` (normalized `HLAF2`) and switches to AGF data with no changes needed.

Caveats:

- **Aliases from different manufacturers do not match** (e.g., if a future AGF
  lists `LAF2` as a Nikon spec, normalized `LAF2` ≠ `HLAF2`). That case requires
  adding an alias entry or name normalization.
- Currently only label matching is implemented; **n/νd-based fallback is not**
   (a different-brand glass with the exact same n/νd will not switch automatically).

## 6. Material YAML syntax

Each surface carries a `material` field that specifies the medium after that
surface. Three forms are accepted:

### Catalog reference (key-based)

```yaml
material: {key: N-BK7}
# or flat string
material: "N-BK7"
```

The key is looked up in the glass catalog via `Catalog.Lookup`. The catalog is
populated from `glass_catalog.entries` in the pipeline YAML and from AGF files
loaded via `glass_catalog.directory` (a directory: every `.agf` file in it is
loaded) or `glass_catalog.files` (an explicit list of `.agf` files). The CLI
counterparts are `--glass-dir DIR` and the repeatable `--glass-file FILE`; both
sources load together, so one manufacturer's file can be pinned on top of a
shared catalog directory. `--glass-dir` takes only a directory.

### Inline catalog entries

`glass_catalog.entries` can be the only catalog in the document:

```yaml
glass_catalog:
  entries:
    # real catalog data: usable by glass rank/sweep
    - type: catalog
      name: N-BK7
      dispersion_formula: sellmeier_1
      coefficients: [1.03961212, 0.00600069867, 0.231792344, 0.0200179144, 1.01046945, 103.560653]
    # explicit approximation: allowed, but flagged by glass rank/assign
    - {type: model, name: MY-CROWN, nd: 1.52, vd: 60}
```

- A `type: catalog` entry must carry a dispersion formula/coefficients (or be
  declared `type: tabulated` with a refractive-index table). A catalog entry
  with only `nd`/`vd` is **not** silently treated as a model glass: the glass
  commands reject it and ask for the formula or `type: model`.
- A `type: model` entry is an explicit nd/vd approximation. It is a valid
  `glass rank` candidate and can be swept/selected/assigned, with a note that
  its dispersion is approximate.
- An entry with only a `key` is a metadata override for an AGF glass of the
  same key. It is allowed only when the AGF source supplies the full data.
- `glass rank` embeds the resolved candidate definitions in
  `glass_catalog.entries`, so the output document runs without the AGF file.
  `glass_catalog.directory` / `.files` stay as provenance.

### Inline model glass (self-contained)

```yaml
material: {nd: 1.5168, vd: 64.17}
# or flat string
material: "1.5168:64.17"
```

No catalog lookup is needed. The refractive index at any wavelength is
computed from `nd`/`vd` using a cubic-spline dispersion model (see
`docs/methods/glass-dispersion.md`). Useful for quick prototypes or when
the exact glass identity does not matter.

### Air

```yaml
material: AIR
# or empty
material: ""
```

Always resolves to `n = 1.0`.

### Mapping form with mixed fields

```yaml
material:
  key: N-BK7
  nd: 1.5168
  vd: 64.17
```

When `key` is present and non-empty, the catalog lookup takes precedence over
the inline `nd`/`vd`. The inline values are ignored in this case.

## 7. Catalog.Lookup fallback chain

When a surface carries `material: {key: N-BK7}`, the runtime calls
`Catalog.Lookup("N-BK7")` (`internal/glass/glass.go`) which applies the
following fallback chain. Each step is tried in order; the first match wins.

| Step | Pattern | Example | Action |
|---|---|---|---|
| 1. Direct map lookup | `ByName[key]` | `"N-BK7"` → exact match | Return immediately |
| 2. Name scan | `g.Name == key` for all entries | Iterates all glasses | Slow but handles aliasing |
| 3. Normalized match | `NormalizeName(key)` strips `-`/`_`, uppercases | `"N-BK7"` → `"NBK7"` | Catches different delimiter conventions |
| 4. MFR_GLASS suffix | `GlassName_Manufacturer` split on `_` | `"N-BK7_SCHOTT"` → prefix `"N-BK7"`, manufacturer `"SCHOTT"` | Recursively looks up prefix, then verifies manufacturer matches |
| 5. `_MOLD` suffix | `key` ends with `"_MOLD"` | `"N-BK7_MOLD"` → `"N-BK7"` | Moulding-grade blank is the same glass |
| 6. Trailing `"M"` | `key` ends with `"M"` | `"S-BAL42M"` → `"S-BAL42"` | Ohara/CDGM/Sumita moulding suffix |
| 7. Parenthesised resin | `(OKP4HT)` inside the string | `"AL-6263-(OKP4HT)"` → `"OKP4HT"` | Resin compound name inside brackets |
| 8. Not found | — | Returns `(nil, false)` | Triggers `"glass not found"` error at trace time |

Steps 4–7 recursively call `Lookup` on the derived key, so compound patterns
(e.g. `"N-BK7_MOLD_SCHOTT"`) are handled naturally.

### What happens when a glass is not found

`RefractiveIndex` returns `0` and an error `"glass not found: <key>"`. The ray
trace engine discards the error (assigned to `_`), and the Snell's law
computation receives `n = 0`, which produces degenerate refraction or TIR.
The result is silently incorrect — there is no explicit abort. Check `chief`
output for `"glass not found"` warnings on stderr.

## 8. Manufacturer priority

When the same glass name exists in multiple manufacturers' AGF files (e.g.
`N-BK7` from SCHOTT and a Chinese equivalent), only one entry is kept. The
priority is controlled by `glass_catalog.manufacturer_order`:

```yaml
glass_catalog:
  manufacturer_order: [SCHOTT, OHARA, HOYA, CDGM, HIKARI, SUMITA]  # default
```

`Catalog.Add()` registers glasses in this sorted order. Because `Add` overwrites
existing keys, the first-registered (highest-priority) manufacturer's glass
wins for duplicate names.

During `import`, the order is auto-detected from AGF files (first-seen order)
via `BuildManufacturerOrder`. When detection fails, the default applies.

## 9. key / name / label

A `types.Glass` entry in `glass_catalog.entries` carries three identity fields.
They serve different purposes:

| Field | Set by | Used for | Example |
|---|---|---|---|
| **`key`** | `ResolveGlassKey()` at `Catalog.Add()`; or set explicitly in YAML | Runtime catalog lookup (`Catalog.Lookup`); `Material.Key` on surfaces; cache keys; error messages | `"N-BK7"`, `"1.51680:64.17"` |
| **`name`** | AGF parser (`NM`/`NAME` lines); preserved through AGF enhancement | Display name (`glassDisplayName`); CODE V export spelling; fallback key for catalog glasses | `"N-BK7"`, `"L-LAL12"` |
| **`label`** | Importers (ZEMAX/CODE V/OSLO); hand-written YAML; required for tabulated glasses | Import-time AGF lookup key; registered as catalog alias; preserved through enhancement; used by `ResolveGlassKey` as fallback for model/tabulated glasses | `"___BLANK"`, `"NOA61"` |

### Resolution by glass type

| Glass type | `key` | `name` | `label` |
|---|---|---|---|
| AGF catalog | = glass name in AGF (`"N-BK7"`) | Same as AGF name | Empty (not set by AGF parser) |
| Model glass (hand-written) | Auto-generated from `nd:vd` or from `label` | Empty | User-chosen name |
| Model glass (imported, e.g. ZEMAX `___BLANK`) | Auto-generated from `nd:vd` | Empty | `"___BLANK"` |
| Model glass (imported + AGF enhanced) | From AGF match | From AGF match | Preserved from import |
| Tabulated glass (CODE V PRV) | Set to the PRV name | Empty | Same as key |

The `ResolveGlassKey` function (`internal/types/yaml.go`) picks the key as
follows: explicit `Key` → `Name` (catalog type) → `Label` (model/tabulated) →
auto-generated `"nd:vd"` string.

## 10. Built-in `commonGlass` listing

The `commonGlass` map in `internal/importer/importer.go`. Current as of
2026-08. Several of these entries were added from lens data obtained from
[lens-designs.com](https://www.lens-designs.com/).

| Name | nd | νd | Category |
|---|---|---|---|
| BK7 | 1.51680 | 64.17 | Standard crown |
| F2 | 1.62004 | 36.37 | Flint |
| SF12 | 1.64831 | 33.84 | Flint |
| S-LAH66 | 1.77250 | 49.60 | Lanthanum |
| SK18 | 1.63854 | 55.42 | Crown |
| SF5 | 1.67270 | 32.21 | Flint |
| SF11 | 1.78470 | 25.76 | Flint |
| LAKN22 | 1.65113 | 55.89 | Lanthanum |
| K10 | 1.50137 | 56.41 | Crown |
| H_LAF2 | 1.74320 | 49.31 | Hoya family |
| H-LAK52 | 1.72916 | 54.68 | Hoya family |
| H-LAK53 | 1.72151 | 50.79 | Hoya family |
| H-ZF3 | 1.71736 | 29.51 | Hoya family |
| H-F1 | 1.62588 | 35.70 | Hoya family |
| H-ZLAF56 | 1.77377 | 47.25 | Hoya family |
| E48R | 1.53016 | 55.99 | Optical plastic |
| 480R | 1.52500 | 56.00 | Optical plastic |
| COC | 1.53000 | 56.00 | Resin |
| POLYCARB | 1.58547 | 30.16 | Resin |
| POLYSTYR | 1.59030 | 30.90 | Resin |
| PMMA | 1.49180 | 57.40 | Optical plastic |
| ACRYLIC | 1.49180 | 57.40 | Optical plastic (PMMA) |
| OKP4 | 1.52500 | 56.00 | Zeonex resin |
| OKP4HT | 1.52500 | 56.00 | Zeonex resin |
| 330R | 1.50940 | 56.20 | Zeonex resin |
| CAF2 | 1.43380 | 95.30 | Fluoride |
| QUARTZ | 1.45846 | 67.82 | Fused silica |
| SUPRASIL | 1.45846 | 67.82 | Synthetic fused silica |
| PYREX | 1.47340 | 67.50 | Borosilicate |
| SKN18 | 1.63854 | 55.42 | Crown |
| LAKN16 | 1.73400 | 51.49 | Lanthanum |
| H-ZF72 | 1.92286 | 18.90 | Hoya legacy |
| H-ZLAF70 | 1.90366 | 31.32 | Hoya legacy |
| H-LAK51 | 1.69680 | 55.44 | Hoya legacy |
| H-ZF4 | 1.72825 | 28.32 | Hoya legacy |
| H-QK3 | 1.48749 | 70.44 | Hoya legacy |
| H-ZLAF54 | 1.81600 | 46.54 | Hoya legacy |
| H-ZLAF55 | 1.83480 | 42.73 | Hoya legacy |
| H-ZLAF53 | 1.83400 | 37.32 | Hoya legacy |
| H-LAK2 | 1.69099 | 54.75 | Hoya legacy |
| H-ZLAF50B | 1.80400 | 46.56 | Hoya legacy |
| H-ZLAF55F | 1.83480 | 42.73 | Hoya legacy |
| H-LAF6L | 1.75699 | 47.70 | Hoya legacy |
| H-LAF50A | 1.77250 | 49.60 | Hoya legacy |
| H-LAF3 | 1.74400 | 44.89 | Hoya legacy |
| H-FK70 | 1.56907 | 71.30 | Hoya legacy |
| H-ZPK2 | 1.60300 | 65.44 | Hoya legacy |
| H-ZLAF55A | 1.83480 | 42.73 | Hoya legacy |
| H-LAK50 | 1.65160 | 58.39 | Hoya legacy |
| H-ZF75 | 1.94595 | 17.99 | Hoya legacy |
| H-ZLAF68 | 1.88299 | 40.79 | Hoya legacy |
| H-ZLAF80 | 2.00069 | 25.47 | Hoya legacy |

The Hoya legacy entries use the values of the equivalent glasses as supplied by
the manufacturers that keep the H- naming (湖北新华光 NHG, CDGM; Ohara S-PHM53
for H-ZPK2; Sumita K-GFK70 for H-FK70), since these families were renamed and
discontinued from HOYA's own catalog.

Note: the listing is maintained manually. For the authoritative values always
refer to `commonGlass` in `internal/importer/importer.go`.

## 11. Obtaining the listing

- Currently the only way is to read `commonGlass` in the source (there is no
  enumeration API).
- The exported function `LookupGlass(name)` looks up a single name and cannot
  dump the whole table.
- No CLI prints the full list (`importsweep -dump` prints the glass entries and
  unresolved determination for one file, not the entire built-in table).

## 12. When unresolved entries remain

Patent files in the corpus often use non-catalog notations that do not match the
AGF catalog (`H_LAF2`, `E48R`, `AL-6263-(OKP4HT)`, `MIRROR`, etc.). The built-in
`commonGlass` deliberately omits glasses of unclear identity (`MIRROR` = mirror
surface handling, `SF17`/`IRG15` = discontinued special glasses whose data is not
publicly available). As identities are confirmed, they are added to `commonGlass`.

Reference: the wide-angle entrance-pupil analysis is in
`wide-angle-pupil-analysis.md` (repo root).
