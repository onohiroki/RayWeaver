# `rayweave list` — read-only system data listing

`rayweave list` displays a read-only summary of an optical system's definition
data. Unlike the pipeline subcommands, it never traces rays and prints
formatted tables by default, not pipeline YAML.

```
rayweave list [--format table|yaml|json|csv] [--config ID]
              [--glass-dir DIR] [--curvature] [--computed-aperture] [--all-glasses] [--roles] [--summary] [--definitions]
              [TARGET...] < input.yaml
```

---

## 1. Basic usage

Without arguments, `list` shows the surfaces, glass, paraxial
properties and field-of-view definitions of the first (or only) config:

```sh
rayweave list < lens.yaml
```

```
Surfaces:
ID  Type     Radius[mm]  Thickness[mm]  Material  Diameter[mm]
 1  sphere    10.287149       1.524000  SK18         10.000000
 2  sphere  -239.396795       2.336800  AIR          10.000000
 3  sphere   -12.826987       0.508000  SF12          6.000000
 4  sphere    10.591718       1.498600  AIR           6.000000
 5  sphere          inf       1.016000  AIR           3.782530
 6  sphere    61.845629       1.524000  SK18          6.000000
 7  sphere   -10.007486      21.366952  AIR           6.000000
 8  sphere          inf              0  AIR                  0

Glasses:
Name  Type         nd         vd  587.56nm
SK18  model  1.638540  55.420000  1.638540
SF12  model  1.648310  33.840000  1.648310

Paraxial:
Property                     Value
Focal Length (EFL) [mm]  25.033304
BFL [mm]                 21.434321
F/# (inf conj)            5.419017
NA (inf conj)             0.092268
F/# (working)             5.419017
NA (working)              0.092268
EPD [mm]                  4.619529
EP Location [mm]          6.953003
Total Track [mm]         29.774352
```

Targets can be listed explicitly:

```sh
rayweave list surfaces < lens.yaml       # surfaces only
rayweave list glass < lens.yaml        # glasses only
rayweave list surfaces glass < lens.yaml  # surfaces + glasses
rayweave list surfaces glass paraxial fields < lens.yaml  # all four (same as default)
```

---

## 2. Targets

| Target | Description |
|---|---|
| `surfaces` | Surface table of the selected config. Includes asphere coefficients and thickness differences when applicable. |
| `gaps` | Adjacent-surface clearance table of the selected config: glass edge thickness and element-to-element rim gap, with vertex gap, minimum gap, radius at the minimum, maximum measured radius, first crossing radius and `OK`/`CROSSED` status. A negative gap means the two surfaces cross; see [§14](#14-gaps-section--adjacent-surface-clearance). |
| `glass` | Refractive-index table of the glasses used by the selected config, the ranked candidate slots from optimization.glass.candidates, and the glass campaign results (glass_sweep_result, glass_rank_result, glass_assign_result, glass_selection_result). See [§5](#5-glass-section--catalog-candidates-and-results). |
| `paraxial` | First-order optical properties (EFL, F/#, NA, EPD, BFL, …). With `--roles`, appends the per-element glass-role table. |
| `fields` | Field-of-view definitions from `chief.fields[]` (or `configs[].fields[]` as fallback). Shows each field's type (`angle`, `image_height`, `height`) with input values from the YAML and computed values (actual angle, image height) from the real-ray chief trace. When input and computed values match, only one is shown; when they differ (e.g. `image_height` mode where the angle is solved iteratively), both are shown as `input (computed)`. |
| `wavelengths` | The selected config's design wavelength table: value (nm), label, declared (`Raw`) and normalised `Weight`, and whether the line is included (`weight <= 0` excludes it). Also reports `chief.reference_wavelength`, the effective `chief.wavelength_set` with its resolved sample count/range, and the document `spectrum` (curve/range/step). Structured output includes the full resolved set. |
| `rays` | Ray trace results from the `results[]` section (requires `trace` / `trace single` output). |
| `merit` | Merit function definition from `configs[].merit`, `configs[].merit_modes` and `configs[].constraints`. Shows merit terms (kind, field, wavelength, `wavelength_set`, comparison_wavelength, weight, target), merit modes with term counts, the effective `wavelength_normalization` (`sum` default | `none`), and constraints (per-config first, else inherited from `optimization.constraints`). When piped from `optimize` or a global run, also shows the optimization result (status, iterations, merit). |
| `optimization` | Optimizer configuration from `optimization[]`: solver settings, variables/shared/local variables/variable links, `merit_schedule`, and the sub-configs (`escape`, `pso`, `glass_hull`, `glass_attraction`, `degenerate`, `power_solve`, `region_active`, `adaptive_damping`, `merit_auto_weighting`). No constraints (the merit target owns the effective constraint display). When piped from `optimize`, also shows the optimization result. |
| `seed` | Seed result sections: `seed_result` (funnel, families and kept candidates), `seed_sweep_result` (campaign totals and per-chunk counts rebuilt from `seed_candidates`) and `seed_selection_result` (the selected starts). A document with none prints an empty section. See [§13](#13-seed-results). |
| `global` | Global-optimisation results for either global method (`escape` or `pso`). Reads either the `global_result` section of a pipeline document or, detected automatically, an escape/pso JSONL run log (`--log FILE` / a captured `--verbose` stream), showing the run parameters (escape-only ones listed for an `escape` run), the run aggregate, discovered local minima with their per-minimum element powers and variable values (both from a pipeline document; the variables only in structured output), and the per-worker completion list (run log only). See [§11](#11-global-section--escapepso-global-search-results). |
| `focus` | Image-plane comparison results from the `focus_comparison` section (requires `focus mtf` / `focus psf` output). Auto-detects the MTF/PSF sub-section and renders the per-(field, wavelength) × plane table. |
| `cam` | First-order cam report: the declaration from the `cam:` section (surfaces, targets, image plane, solver controls, airspace floor / ceiling), the solve from `cam_result` (image plane Z, wavelength, convergence, one row per position with its EFL, focus, residuals and iterations, the solved airspaces and the stroke table across the positions), and the `cam prune` report from `cam_prune` (kept surfaces, dropped airspaces with their fixed thickness, or the reason no reduction was possible). See [§12](#12-cam-section--cam-solve-and-cam-prune-results). |
| `summary` | Compact, JSON-safe view of a document: `configs` become ids and surface counts, `rays`/`grid_points` become counts, `results[]` keeps its scalars and drops the per-surface path, `chief_rays[]` keeps the per-field `spot_stats`; every other top-level section is passed through unchanged. YAML/JSON only. This is the view the MCP server returns as its tool summary, so the CLI owns what a document means. |

Default (no target arguments): `surfaces glass paraxial fields`. The
explicit keyword `default` expands to this set **in place**, preserving the
order of the remaining targets — `rayweave list default merit` shows the
default targets followed by merit, and `rayweave list merit default` shows
merit first. The explicit keyword `all` expands to all targets
(`surfaces`, `gaps`, `glass`, `paraxial`, `fields`, `wavelengths`, `rays`, `merit`,
`optimization`, `seed`, `global`, `focus`) and implies `--computed-aperture`,
`--all-glasses`, and `--roles`
so every optional detail is shown without specifying each flag individually.
Duplicate targets (e.g. `default surfaces`, `all merit`) are shown once.
`cam` is deliberately in neither set: the report belongs to an earlier pipeline
stage (it needs `cam` / `cam prune` output), so name it explicitly.

```sh
rayweave list paraxial < lens.yaml            # first-order properties
rayweave list paraxial --roles < lens.yaml    # + element glass roles
rayweave list fields < lens.yaml              # field-of-view definitions
rayweave list wavelengths < lens.yaml         # design table + normalised weights
rayweave list merit < lens.yaml               # merit function definition
rayweave list default < lens.yaml             # same as the bare invocation
rayweave list default merit < lens.yaml       # default targets, then merit
rayweave list all < lens.yaml                 # all targets, implies --computed-aperture --all-glasses --roles
rayweave list optimization < lens.yaml        # optimizer configuration
rayweave list seed < campaign.yaml            # seed run / sweep / selection results
rayweave list global < run.jsonl              # escape/pso run log (auto-detected)
rayweave list cam < solved.yaml               # cam solve + cam prune report
rayweave chief | rayweave trace | rayweave list rays
rayweave optimize < lens.yaml | rayweave list merit         # + optimization result
rayweave optimize < lens.yaml | rayweave list optimization  # + optimization result
```

---

## 3. Options

| Flag | Description |
|---|---|
| `--format table\|yaml\|json\|csv` | Output format (default: `table`). |
| `--config ID` | Select one config by id. Without it, all configs are considered. |
| `--glass-dir DIR` | Load an AGF glass catalog directory (resolves glass names). |
| `--glass-file FILE` | Load an AGF glass catalog file (repeatable). |
| `--curvature` | Show curvature [1/mm] instead of radius [mm]. |
| `--computed-aperture` | For `surfaces`: show the per-surface `computed_diameter` column (the last fit result). Also applies to the `default` set, which includes `surfaces`. |
| `--all-glasses` | For `glass`: show all glasses, including the `glass_catalog` entries not used by any surface. |
| `--roles` | For `paraxial`: append the per-element glass-role table. |
| `--summary` | For `rays`: show only the summary table (no per-surface detail). |
| `--definitions` | For `rays`: also list the declared ray definitions (`rays[]` and `chief_rays[]`, origin/direction/aim/pass-through/path, traced flag). |

Flags may appear before or after the target arguments.

---

## 4. Surfaces section

Columns: `ID`, `Type`, `Radius[mm]` (or `Curvature[1/mm]` with `--curvature`),
`Thickness[mm]`, `Material`, `Diameter[mm]` (the fixed clear aperture;
empty/`-` when the surface is fit-managed), and with `--computed-aperture` a
`Computed[mm]` column. Object plane 0 is excluded.

A flat surface has no finite radius: it is shown as `inf` in tables and
omitted in yaml/json/csv.

### Computed column

With `--computed-aperture`, each row shows the surface's
`computed_diameter` — the value the last fit pass (`chief --clear-aperture`
or `vignette`) wrote. It is a report: on a fixed surface it never exceeds
`diameter`; on a fit-managed surface it is the realised aperture (capped at
`max_diameter`). A surface never fitted shows empty/`-`.

Without the flag the column (and the `computed_diameter` field in structured
output) is absent entirely. The flag also applies when `surfaces` is reached
via the `default` keyword (`rayweave list --computed-aperture`).

### Material display

| Source | Display |
|---|---|
| Air (no material) | `AIR` |
| Catalogue glass | Resolved name (+ manufacturer when known) |
| Inline model glass | `nd:vd` (e.g. `1.6385:55.42`) |
| Unresolved key | Raw key string |

### Asphere Coefficients

When the config contains aspheric surfaces (`asphere_polynomial` /
`asphere_zernike`), an **Asphere Coefficients:** section follows the
Surfaces section:

```
Asphere Coefficients:
ID  Type                Conic          A4          A6
 1  asphere_polynomial      0  0.0000e+00  0.0000e+00
```

Columns extend to the highest even order present (A4..A12). With no
aspheres the section is omitted entirely. Structured output carries it
under `asphere_coefficients` only when non-empty.

### Thickness Differences

Without `--config` and with multiple configs whose common surface IDs
carry different thickness across configs, a **Thickness Differences:**
section compares them:

```
Thickness Differences:
Config  Name  Surface 3  Surface 6
     0  Wide  20.000000  50.000000
     1  Mid   40.000000  30.000000
     2  Tele  60.000000  10.000000
```

Rows are configs; columns are the differing surfaces. The section is
skipped when `--config` is given or no differences exist. Structured
output carries it under `thickness_differences` only when non-empty.

---

## 5. Glass section — catalog, candidates and results

Columns: `Name`, `Mfr` (only when a glass carries a manufacturer),
`Type`, `nd`, `vd`, and one `n` column per collected wavelength
(longest wavelength first).

### Row ordering

1. Catalogue glasses used by the selected config's surfaces (first-use
   order).
2. Unresolved keys (surface `material` references not found in the
   catalog).
3. Remaining `glass_catalog` entries in YAML declaration order.

### nd and vd

| Situation | nd | vd |
|---|---|---|
| Catalogue glass with dispersion formula | Computed at d-line | Computed from n(d), n(F), n(C) |
| Inline model glass (`nd`/`vd` set) | Stored value | Stored value |
| Constant-index glass | Stored value | `-` |
| Unresolved key | `-` | `-` |

The d-line index and Abbe number are obtained via `glass.NDVD`: stored
values are returned when present; otherwise they are computed from the
dispersion data.

### Wavelength columns

Wavelengths are the union of `chief.reference_wavelength` and every
config's `wavelengths[].value`, deduplicated within 1e-12 mm. When the
input carries no wavelength, the d line (587.56 nm) is used as a
fallback.

### Type labels

| Glass kind | Type |
|---|---|
| Catalogue glass | Dispersion formula name (e.g. `sellmeier_1`) |
| Constant index | `constant` |
| nd/vd model glass | `model` |
| Tabulated index table | `tabulated` |
| Unresolved key | `-` |

Unresolved keys produce a stderr warning instead of aborting.

### Glass candidates and results

When the document carries `optimization.glass.candidates` (written by
`glass rank`), `list glass` appends a candidates section. It is
independent of `--all-glasses` and `--config`: the section is shown whenever the
document has candidates, and a document without them keeps the old output in
every format.

The table format prints a blank line, the section title, and one aligned table
for all slots:

```text
Glass candidates (metric ndvd, count 3, include_model false):
slot  surface  bindings          glass     Mfr      nd       vd    distance  selected
s1          1  wide/1, tele/1    model       -  1.52138  73.2734           -
                                 E-PKH1  HIKARI   1.5186  69.9732   0.0390026
                                 J-PKH1  HIKARI   1.5186  69.8908   0.0399678
                                 E-FK5   HIKARI  1.48749  70.4064   0.0563847  selected
s3          3  wide/3, tele/3    model       -  1.52107  58.1117           -
                                 J-K3    HIKARI  1.51823  58.8168  0.00912192
```

The `Mfr` column appears only when at least one candidate has a manufacturer;
model rows and unresolved names show `-`. The manufacturer is recomputed from
the same catalog as `nd`/`vd`, so it also works from the rank document's
embedded `glass_catalog.entries`.

The `selected` column marks the glass the surface now carries. It comes from
`glass_selection_result` (the primary entry) when the document is a
`glass select` result, or from the surface material reached through the
slot's bindings when it is a sweep-saved lens. A rank-only document has no
marker; a document whose bindings carry different glasses shows `mixed` on the
model row. If the selected glass is not in the ranked list, nothing is marked
(the structured `selected` field still names it).

The slot, surface and bindings cells are filled on the group's first row and
left empty on the rows below; `model` is the glass the rank measured from and
has no distance. Documents written before the `current` → `model` rename are
not upgraded: `current` is ignored, so re-run `glass rank` to write a
`model` point (the table shows `-` until then). The paraxial diagnostics are
not in the table (they remain in the structured outputs). Column widths span
the whole section, so `nd`, `vd` and `distance` line up across every slot.

`--format yaml|json` adds `candidates[]` next to `glasses[]`, with
one row per slot (`slot`, `surface`, `config`, `metric`, `model`, `bindings`,
`diagnostics`, `selected`) and one entry per candidate (`name`,
`manufacturer`, `nd`, `vd`, `distance`, `selected`). The slot-level `selected`
names the applied glass (or `mixed`); the candidate flag marks the matching
row.
`--format csv` keeps the glass table first, then a blank line and a second
table:

```
slot,surface,config,mfr,nd,vd,power,nu,h_marginal,h_chief,axial_color,lateral_color,glasses,selected
```

The csv `mfr` and `glasses` cells are semicolon-separated and positionally
aligned. The document stores the candidate names only, so each candidate's
`manufacturer`, `nd`/`vd` and its `distance` under the slot's `metric` are
recomputed at list time from the loaded catalog (`--glass-dir`,
`--glass-file`, and the document's embedded `glass_catalog.entries` /
`glass_catalog.directory` / `glass_catalog.files`, resolved through the same
rules as the ray trace). A name the catalog cannot resolve stays in the list
without `manufacturer`/`nd`/`vd`/`distance`; `nd:vd` names written by
`glass rank --include-model true` are parsed back. The csv `glasses`
cell keeps the plain names, semicolon-separated.

The same target renders every glass campaign section the document carries,
after the catalog and candidates: `glass_sweep_result` (the
`Glass sweep (...)` summary and kept combinations), `glass_rank_result` (the
snap merit cost and pairs), `glass_assign_result` (the explicit assignments and
`model_slots`) and `glass_selection_result` (the selected combinations, files
and primary index). YAML/JSON keep the native section names at the top level;
csv emits `Glass sweep:`, `Glass sweep candidates:`, `Glass rank:`,
`Glass rank pairs:`, `Glass assignments:`, `Glass model slots:` and
`Glass selection:` blocks after the candidate table.

---

## 6. Fields section — field-of-view definitions

The `fields` target shows the field-of-view definitions of the selected
configuration: `--config` supplies that position's fields, falling back to
`configs[0].fields[]` and then `chief.fields[]` — the same resolution order as
`chief`, `vignette`, `psf`, `wavefront` and `focus`. It runs the chief ray trace
internally to provide computed values alongside the YAML input values.

```sh
rayweave list fields < lens.yaml
```

### Field types

| Type | Input | Computed |
|---|---|---|
| `angle` | `angle` (degrees) | `angle` (same, verified), `image_height` (chief ray Y on reference surface) |
| `image_height` | `image_height` (mm) | `angle` (bisection-recovered angle), `image_height` (chief ray Y on reference surface) |
| `height` | `height` (mm), `object_z` (mm) | `image_height` (chief ray Y on reference surface) |

### Table format

```
Fields:
#  Type          Angle[deg]       Image Height[mm]  Height[mm]  Object Z[mm]  Direction
1  angle                  0                      0           -             -  [0 1]
2  image_height    7.873695  10.000000 (12.340900)           -             -  [0 1]
3  image_height   12.003209  15.000000 (14.832436)           -             -  [0 1]
```

When input and computed values match (within 1e-9), only one value is shown.
When they differ (e.g. `image_height` mode where the angle is solved
iteratively), both are shown as `input (computed)`.

An `image_height` the system cannot form — the beam clips below the requested
height, or the traced height steps over it — is exactly the discrepancy this
target exists to show, so `list fields` still lists the field and adds a warning
on stderr naming the closest reachable height:

```text
rayweave[list]: Warning: field 2 declares image_height 10 mm, which this system
cannot form (the closest reachable field delivers 12.341 mm at 7.874 deg) — the
traced field is not the one the document declares
```

Commands that *measure* the field (`chief`, `zoom`, `analysis psf`, `focus`,
`analysis wavefront`) exit 1 instead; see [docs/chief.md](chief.md).

For `height` mode, the Angle column shows `-` (the field angle is not stored
in `ChiefRayResult` for height-mode fields).

### Structured output

```yaml
fields:
    - index: 1
      type: angle
      input_angle: 0
      direction: [0, 1]
      computed_angle: 0
      computed_image_height: 0
    - index: 2
      type: image_height
      input_image_height: 10
      direction: [0, 1]
      computed_angle: 7.873695168791073
      computed_image_height: 12.340900
```

Nil fields (not applicable for the type) are omitted in yaml/json and shown
as `-` in table/csv.

---

## 7. Merit section — merit function definition

The `merit` target shows the merit function definition from `configs[].merit`,
`configs[].merit_modes` and `configs[].constraints`. When piped from
`optimize`/`escape`, it also shows the optimization result.

```sh
rayweave list merit < lens.yaml
rayweave optimize < lens.yaml | rayweave list merit
```

### What is shown

| Section | Source | When shown |
|---|---|---|
| Merit Terms | `configs[].merit.terms` | When a fixed merit is defined |
| Merit Modes | `configs[].merit_modes` | When merit_modes is used instead of fixed merit |
| Constraints | `configs[].constraints`, else `optimization.constraints` | When constraints are defined (per-config first, matching the optimizer's resolution) |
| Optimization Result | `output.opt_results` / `output.global_result` | Only when piped from optimize or a global run |

Constraints follow the optimizer's per-config resolution: a config's own
`constraints` win; a config without its own inherits `optimization.constraints`
(shown with an `inherited from optimization` marker). When `configs[]` is
absent entirely, `optimization.constraints` display under a `single-config`
label.

### Table format

For a config with fixed merit:

```
Merit Terms (config0, weighted_sum):
Kind         Field  λ[mm]       Weight  Target  Surface Set
spot_rms        0  4.8610e-04      1.0       0  -
spot_rms        0  5.8760e-04      1.0       0  -
spot_rms        0  6.5630e-04      1.0       0  -
spot_rms        1  4.8610e-04      1.0       0  -
spot_rms        1  5.8760e-04      1.0       0  -
spot_rms        1  6.5630e-04      1.0       0  -
```

For a config with merit modes:

```
Merit Modes (config0):
Mode             Terms
spot_phase          15
wavefront_phase     15
```

For constraints:

```
Constraints (config0):
ID       Kind   Measure         Field  Target  BandWidth  Weight  Active
img_h0   fuzzy  image_height       0     0.0        0.5     1.0  true
img_h1   fuzzy  image_height       1    10.0        0.5     1.0  true
img_h2   fuzzy  image_height       2    15.0        0.5     1.0  true
```

After optimization (when `opt_results` is present):

```
Optimization Result:
Status    Iterations  Merit
converged         47  3.2451e-03
```

### Structured output

```yaml
terms:
    - config: config0
      kind: spot_rms
      wavelength: 0.0005876
      weight: 1
modes:
    - config: config0
      name: spot_phase
      num_terms: 15
constraints:
    - config: config0
      id: img_h0
      kind: fuzzy
      measure: image_height
      target: 0
      band_width: 0.5
      weight: 1
      active: true
opt_result:
    status: converged
    iterations: 47
    merit: 0.0032451
```

When no merit is defined, `Merit: (no merit defined)` is printed.

---

## 8. Rays section — ray trace results

The `rays` target renders the results of a previous `trace` / `trace single`
run (the `results[]` section). It never re-traces: the data comes straight from
the pipeline document.

```sh
rayweave trace single --origin 0,2,-100 --direction 0,0,1 < lens.yaml | rayweave list rays
rayweave chief | rayweave trace | rayweave list rays --summary
rayweave chief --dump-map | rayweave list rays --definitions
```

With no `results[]` present, `list rays` aborts with a hint:

```
rayweave[list]: Error: no ray results found (results[] is empty; run 'trace' or 'trace single' first)
```

### Summary table

One row per ray:

```
Ray Summary:
ID            λ[mm]          OPL[mm]        Is        Ip    Tcum s    Tcum p  Surf  Tx  Miss  Error
trace_single  5.8756e-04  132.050200  1.000000  1.000000  0.681460  0.700724     9   9     0       
chief_0deg    5.8756e-04  132.049964  1.000000  1.000000  0.694194  0.694194     9   9     0       
```

| Column | Meaning |
|---|---|
| `ID` | ray id |
| `λ[mm]` | ray wavelength |
| `OPL[mm]` | cumulative optical path length at the last surface |
| `Is`, `Ip` | per-surface intensity of the last surface (as reported by the engine) |
| `Tcum s`, `Tcum p` | **final cumulative transmittance** from the entrance (incident intensity 1 at the object plane; product of every physical refractive surface's single-surface intensity transmittance; the object plane and ideal fold mirrors contribute 1) |
| `Surf` | number of surface records |
| `Tx` | surfaces transmitted (`TRANSMIT` interaction) |
| `Miss` | surfaces missed (e.g. `MISSED` on a stopping surface) |
| `Error` | the ray's trace error message, when it stopped |

A ray whose trace failed keeps its error in the summary (and its stopping
surface carries the `error_code` in the detail table).

### Ray definitions and chief-grid coverage

`--definitions` prepends a `Ray Definitions:` table listing every declared
`rays[]` entry and every `chief_rays[]` entry (with its synthetic
`chief_<angle>deg` result id): source, id, field/angle for chief rays,
origin/direction, aim/pass-through when present, path, lenient and whether a
matching entry exists in `results[]`. Per-config ray sections
(`configs[].rays[]` / `configs[].chief_rays[]`) are shown when present, matching
the precedence `trace` uses.

Independently of `--definitions`, `list rays` always prints a `Chief Grids:`
table when `chief_rays[]` carries full-prescribed-grid counts:
`Field`, `Angle[deg]`, `Traced`, `Total`, `Missed` and the miss details
(`surface 11 missed_surface ×8`). This makes grid losses visible even though
`results[]` may only contain the chief/marginal subset. The structured output
carries the same rows under `chief_grids`, and `definitions` is included when
`--definitions` is given.

### Per-surface detail

Unless `--summary` is given, `list rays` prints a `Detail — <id>:` block per
ray whenever the results carry surface data:

```
Detail — trace_single:
Surf  x  y          z           dx  dy        dz  Interact  OPL[mm]  Is  Ip  Jones  Tcum s  Tcum p  ...
```

Base columns: `Surf`, `x`, `y`, `z` (intersection position), `Seg[mm]` (the
straight-line distance from the previous surface hit, `-` for the object
plane), `dx`, `dy`, `dz` (propagated direction), `Interact`
(`TRANSMIT`/`REFLECT`/`MISSED`), `OPL[mm]`, per-surface intensity `Is`/`Ip`,
the Jones vector, and the cumulative transmittance `Tcum s`/`Tcum p` from the
entrance. A near-zero `Seg[mm]` between two surfaces exposes a closing air gap
(for example `9.2700e-06` at a surface pair just inside its crossing height).

When the trace recorded a clear aperture at any reached surface, two more
columns follow: `Eff.Ø[mm]` (the effective diameter the trace enforced there:
fixed diameter, else computed diameter, else max cap) and `Margin[mm]` (the
signed radial clearance to that rim, `Eff.Ø/2 − local hit radius`). A positive
margin is inside, `0` is on the rim and a negative margin means that surface
clipped the ray. A surface with no aperture shows `-`. Both columns are omitted
entirely for trace results that predate the fields; re-run `trace` to populate
them. They are details only — the summary table and structured `summary` are
unchanged.

When the results carry detail data (a `--details` trace), the columns `Irs`,
`Irp` (power reflection), `θ[°]` (angle of incidence), `n1`, `n2` and the
Fresnel coefficients `Rs`, `Rp`, `Ts`, `Tp` are appended. An `Err` column is
appended when any surface carries an error code:

```
Surf  x  y          z  dx  dy        dz  Interact  OPL[mm]  Is  Ip  Jones  Tcum s  Tcum p  Irs  Irp  θ[°]  n1  n2  Rs  Rp  Ts  Tp  Err
   0  0  5.000000  -100  0  0.087156  0.996195  TRANSMIT        0  1  1  1+0i 0+1i  1.000  1.000   -    -    -    -   -   -   -   -
   1  0  5.000000  -100  0  0.087156  0.996195  MISSED          0  0  0  0+0i 0+0i   1.000  1.000   -    -    -    -   -   -   -   -  missed_surface
```

Missing values render as `-`; empty `Jones` cells indicate the trace stopped
before that surface was reached.

### Structured output

YAML/JSON wrap the tables in a self-describing shape:

```yaml
summary:
    - id: trace_single
      wavelength: 0.00058756
      opl_total: 132.0502003574585
      intensity_s: 1
      intensity_p: 1
      tcum_s: 0.68146029210437
      tcum_p: 0.7007242275675368
      surfaces: 9
      transmitted: 9
      missed: 0
details:
    - ray_id: trace_single
      surface_id: 0
      position: [0, 2, -100]
      segment_mm: 12.5            # absent on the object-plane row
      direction: [0, 0, 1]
      interaction: TRANSMIT
      thickness: 0
      opl: 0
      intensity_s: 1
      intensity_p: 1
      jones: [1, 0, 0, 1]          # [ReEx, ImEx, ReEy, ImEy]
      tcum_s: 1
      tcum_p: 1
      angle_of_incidence: 11.21    # only with --details data
      n1: 1
      n2: 1.63854
      rs: 0
      ...
      effective_diameter: 10.0     # only when the surface has an aperture
      aperture_margin: 1.25        # signed mm, positive inside / negative clipped
```

`effective_diameter` and `aperture_margin` are absent on surfaces without an
aperture and on trace results written before these fields; the csv detail block
carries them as `effective_diameter,aperture_margin` columns before `error_code`
with empty cells when absent.

CSV emits an optional `Ray Definitions:` block, `Ray Summary:`, an optional
`Chief Grids:` block, and `Ray Detail:` with one header row each. The detail
block has a `segment_mm` column after `position_z`.

---

## 9. Optimization section — optimizer configuration

The `optimization` target shows the optimizer configuration from
`optimization[]`: solver settings, variables, the merit schedule and the
sub-configs. It shows **no constraints** — the effective constraint display
lives in the `merit` target (per-config constraints, else inherited from
`optimization.constraints`).

```sh
rayweave list optimization < lens.yaml
rayweave optimize < lens.yaml | rayweave list optimization
```

### What is shown

| Section | Source | When shown |
|---|---|---|
| Optimization | `optimization.method` + solver settings | Set values only |
| Variables | `optimization.variables[]` | When per-config variables exist |
| Shared Variables | `optimization.shared_variables[]` | When shared variables exist |
| Local Variables | `optimization.local_variables[]` | When local variables exist |
| Variable Links | `optimization.variable_links[]` | When variable links exist |
| Merit Schedule | `optimization.merit_schedule` | When a schedule is configured |
| Merit Auto Weighting | `optimization.merit_auto_weighting` | When the section is present |
| Escape / PSO / Glass Hull / Glass Attraction / Degenerate / Power Solve / Region Active / Adaptive Damping | sub-configs | Each only when present |
| Optimization Result | `output.opt_results` | Only when piped from optimize |
| Spot Flatness | `output.opt_results.spot_flatness` | Only when a `spot_flatness` / `spot_astigmatism` term was evaluated |

### Table format

```
Optimization (dls):
Property              Value
Method                  dls
Max Iterations          500
Tolerance        1.0000e-07
Num Rays                256

Shared Variables:
Name                Min        Max  Active  Bindings
s1_curvature  -0.200000   0.200000  true    config0:1:curvature, config1:1:curvature, ...

Merit Schedule (metric=merit_ratio, curve=step, anchors 1.000000→0.100000):
Mode             WeightFrom  WeightTo
spot_phase         1.000000         0
wavefront_phase           0  1.000000

Power Solve:
Property            Value
Enabled              true
Surfaces  [2 4 6 9 11 13]
```

Bindings render as `config:id:param` with optional `(×scale)` / `(+offset)`
suffixes when non-zero. Boolean settings appear only when true; numeric and
string settings appear only when set (mirroring the `omitempty` YAML
semantics).

### Structured output

```yaml
solver:
    - name: Method
      value: dls
    - name: Max Iterations
      value: "500"
shared_variables:
    - name: s1_curvature
      min: -0.2
      max: 0.2
      active: true
      bindings:
        - {config: config0, id: 1, param: curvature}
variable_links:
    - name: s5_curvature
      target: {type: surface, id: 5, param: curvature, config: config0}
      source: s1_curvature
      relation: {scale: -1.0}
      active: true
merit_schedule:
    metric: merit_ratio
    curve: step
    anchor_from: 1
    anchor_to: 0.1
    modes:
      - {name: spot_phase, weight_from: 1, weight_to: 0}
      - {name: wavefront_phase, weight_from: 0, weight_to: 1}
sub_configs:
    - name: power_solve
      settings:
        - {name: Enabled, value: "true"}
        - {name: Surfaces, value: "[2 4 6 9 11 13]"}
opt_result:
    status: converged
    iterations: 38
```

### Optimization Result (piped)

```
Optimization Result:
Property        Value
Status      converged
Iterations         38
```

Fields: `Status`, `Iterations`, `Active Mode`, `Mode Weights` (sorted `k=v`
pairs), `Mode Changes`, `Metric Value`, `Effective Num Rays`, `Interrupted`,
`Reason` — each only when present.

### Spot Flatness (piped)

When a `spot_flatness` / `spot_astigmatism` term was evaluated, `opt_results`
also carries `spot_flatness[]` — one row per (config, field, wavelength) of the
spot-slope decomposition — and `list optimization` prints it as its own table
(it is a table rather than a key-value list, so it is not folded into
Optimization Result):

```
Spot Flatness:
Config  Field  Angle[deg]  Wl[mm]  Defocus[mm]  Flatness[mm]  Astig[mm]  Residual[mm]  Rays  OK
config0      0         0 5.876e-4      -0.4127       0.6181    0.0203       0.0031    64 true
config0      1        16 5.876e-4      -1.0308      -0.4013    0.1462       0.0119    64 true
```

`Defocus` is the field's own equivalent focus shift from the delivered plane
(positive = the plane must move +z), `Flatness` the same value minus the
field-weighted mean over `config.fields` (what the merit term penalises),
`Astig` the traceless-symmetric deviation (focal separation = 2×), `Residual`
the higher-order spot content the linear fit does not explain, and `OK` marks a
degenerate fit (all values then 0). `--format csv` emits the same columns as a
`Spot Flatness:` section; yaml/json carry `opt_result.spot_flatness`.
`rayweave clean` drops the whole `opt_results` section with it.

---

## 10. Focus section — image-plane comparison results

The `focus` target renders the results of a previous `focus mtf` / `focus psf`
run (the `focus_comparison` section). It never re-computes: the data comes
straight from the pipeline document.

```sh
rayweave focus analysis psf --planes all,best < lens.yaml | rayweave list focus
rayweave focus mtf --frequencies 30,50,80 < lens.yaml | rayweave list focus
```

The `mtf` or `psf` sub-section is auto-detected (normally only one is
present); if both are present they are shown in that order. With no
`focus_comparison`, the target prints a hint and continues.

### Table format

One row per (field, wavelength) × plane:

```
focus psf: PSF comparison (planes: file, focus_plane_all, best_focus, polarization: RCP)
  all-field best-focus shift: -55.418357 mm
  fld  angle   wl(nm)    plane            strehl   fwhm_x    fwhm_y    ee50       centroid_x centroid_y
  0    0.00    587.6     file             0.8128   0.02114   0.02203   16.38433   0.0014     0.0013
  0    0.00    587.6     focus_plane_all  0.8480   0.00152   0.00150   1.13083    0.0001     0.0001
  0    0.00    587.6     best_focus       0.7622   0.00136   0.00136   0.23575    0.0000     0.0000
```

Plane names: `file`, `focus_plane_all` (the single all-field best focus),
`focus_plane_white` (the wavelength-weighted white best focus), and
`best_focus` (each field's own best focus). `focus mtf` adds one
`MTF<f>(sag/tan)` column per reported frequency.

`focus spot` renders the geometric spot: six metric columns — `spot_rms`,
`rms_t`, `rms_s`, `rms_x`, `rms_y` and a combined `centroid` (`x,y`) — all mm.
The `t`/`s` pair is tangential/sagittal (field azimuth), the `x`/`y` pair the
image-plane axes.

A `through_focus` section (from `focus ... --through-focus FROM,STEP,COUNT`)
renders one row per (base, field, wavelength, `focus_mm`): a `base` column and a
`focus_mm` column replace the plane blocks. Bases are `file` / `all` /
`on_axis`; `focus mtf` adds the MTF pair columns, `focus psf` the FWHM / EE50 /
centroid columns, and `focus spot` the six spot columns.

### CSV

`--format csv` flattens one row per (row, plane):

```
Focus Comparison (mtf):
field_index,field_angle,wavelength,plane,strehl,best_focus_shift_mm,mtf_sagittal_20,mtf_tangential_20,...
```

`focus psf` CSV replaces the MTF columns with
`encircled_energy_50,centroid_x,centroid_y`. `yaml`/`json` echo the section
under `focus_comparison`; the `json` output uses the same key names as the YAML
(`focus_plane_all_shift_mm`, `focus_plane_all`, `mtf_sagittal`, …). See
`docs/focus.md` for the full shape.

---

## 11. Global section — escape/pso global-search results

The `global` target renders the results of a previous `escape` / `pso` run. It
accepts **two kinds of input, detected automatically**:

- a **pipeline document** — the `global_result` section written to stdout by
  `escape` / `pso` (the usual `rayweave escape … | rayweave list global` pipe);
- an **escape/pso JSONL run log** — the file written by `escape --log FILE` /
  `pso --log FILE`, or the `--verbose` stream captured from stderr.

A run log is recognised when at least one non-empty line is a JSON object
carrying one of the event names the search emits (`params`, `start`, `cycle`,
`minimum`, `worker_done`, `worker_retired`, `timeout`, `interrupt`,
`interrupt_dls`, `done`, `global_complete`, the `pso_*` events, …). Non-JSON
lines are skipped and their total is reported on stderr, so a legacy capture
that interleaves tagged plain-text warning lines with the compact stream is
still read. A pipeline document never matches, and a stream that is JSON Lines
but carries no such event (an `optimize --log`, say) is rejected with an error
instead of being parsed as YAML.

```sh
rayweave escape --log run.jsonl --save minima.svg < lens.yaml > out.yaml
rayweave list global < out.yaml        # pipeline document
rayweave list global < run.jsonl       # run log
rayweave list < run.jsonl              # a bare list defaults to the global target
```

A run log carries no system definition, so `global` is the only target it can
serve; any other target is rejected with an error.

### Pipeline document

Shows the effective run parameters, the best solution, the local minima
(status, `--save` file basename, file directory when all minima share one) and
the per-minimum element powers. A document written with `--keep-infeasible` also
lists its infeasible basins:

The minima rows are **ranked by merit (ascending)** and each row's `Index` is
the position in `global_result.minima`, so the number shown is the one
`escape extract --index` takes (ties keep their document order). A one-shot
document already stores `minima` merit-sorted, which makes this a no-op; a
**streamed** document stores it in discovery order, and before ranking every
minimum that a repeat visit improved is replaced by its
`global_result.minima_improvements` entry (indexed by the position it
supersedes), so the table reports each minimum's final merit — a raw `query` on
`global_result.minima[]` would show the first-discovery values instead.

A script that renders the minima ranking (tables, charts, per-solution gates)
should therefore read this target's structured output instead of reaching into
`global_result`: `--format yaml` carries `params`, the `minima` rows (`index`,
`merit`, `status`, `reason`, `file`, `element_powers` and — from a pipeline
document — `variables`, the minimum's name/param/after variable values, e.g.
the nd/vd a glass-changing run settled on), `infeasible_basins`, `best_index`
and `best_merit`, which is everything the ranking display needs.

```
Global Parameters:
Property                 Value
Max Cycles                   2
Global Workers              2
Distance Threshold  0.150000
H Initial           0.500000
...

Global Result:
Property           Value
Best Merit  2.6688e-04
File Directory  /tmp/esc

Local Minima:
Index       Merit  Status  File
    0  2.6688e-04          minima0.yaml
    1    0.025995          minima1.yaml

Element Powers:
Index  Config  Element 1  Element 2  Element 3
    0       0  0.059673  -0.115466   0.083749

Infeasible Basins:
Index     Merit  Reason
    0   0.152937  insufficient_field_throughput
```

### Run log

The progress stream records what happened, not the design, so the log listing
reproduces the same sections from the data it does carry and adds four that
only exist in a log: the run aggregate, the per-worker completion list, the
infeasible basins (a document hides them unless `--keep-infeasible` was used,
while the log always has them) and the run-level event log.

```
Global Parameters:
Property               Value
Max Cycles                 2
Global Workers             2
Distance Threshold  0.150000
H Initial           0.500000
W Initial           0.400000
H Mult              2.000000
W Mult              1.300000

Global Result:
Property         Value
Best Merit  2.6688e-04

Global Run:
Property        Value
Workers             2
Cycles             2
Escapes            4
Minima              2
Run Elapsed  0.971095

Local Minima:
Index       Merit  Status
    0  2.6688e-04  feasible_local_minimum
    1    0.025995  feasible_local_minimum

Workers:
Worker  Status     Cycles  Escaped  Recorded  Best Merit  Elapsed[s]
     0  completed       2        2         2           -  0.797353
     1  completed       2        2         1           -  0.947846
```

What is recovered from a run log:

| Section | Source events |
|---|---|
| Global Parameters: Max Cycles / Global Workers / Max Seconds | `start` |
| Global Parameters: Distance Threshold / H, W Initial / H, W Mult | `params` |
| Global Result: Best Merit | best (lowest-merit) `minimum` event, or `global_complete.best_merit` |
| Global Result: Timed Out / Interrupted | `global_complete`/`done`, else the `timeout` / `interrupt` events |
| Global Run | `global_complete` / `done` (absent when the log was truncated before them) |
| Local Minima | `minimum` events, aggregated per discovery index and re-ranked by merit; the feasible points only, matching the document's `global_result.minima` (with `minima_improvements` applied) |
| Infeasible Basins | the `minimum` events classified `infeasible_basin` (re-ranked by merit, with their `invalid_reason`), or the `global_complete.infeasible` array |
| File column / File Directory | `minimum_saved` events (`index` + `file`), present when the run used `--save` |
| Workers | `worker_done`, `worker_retired`, `timeout`, `interrupted`, `cycle` |
| Log Events | `interrupt`, `interrupt_dls`, `force_quit`, `memory_limit`, `worker_retire`, `resource`, `error`, `warn` (folded by message; the per-evaluation `back_focus:` diagnostics omitted) |

### Infeasible basins

A converged point that violates a constraint is an **infeasible basin**: a
region of variable space where the design is broken, which the search still
records (an `escape` run also places a bump on it) but does not offer as a
solution. It is a separate
list, exactly as in the pipeline document, so a run that found only basins still
reports what it discovered — and never promotes one of them to `Best Merit`:

The classification is the verdict of the run that recorded the point — the
escape/pso feasibility check, which measures each field's surviving pupil
fraction on the same grids the merit traced (see
[escape.md §Infeasible basins](escape.md#infeasible-basins)). `list` reports the
recorded `status`, so the two never disagree by construction.

```
Infeasible Basins:
Index        Merit  File           Reason
    0  1228.739842  v40-min6.yaml  glass_hull_violation
    1   1.2680e+04  v40-min7.yaml  glass_hull_violation
    2   3.4446e+04  v40-min4.yaml  glass_hull_violation
    3   8.1347e+04  v40-min0.yaml  glass_hull_violation
    4   1.4958e+05  v40-min5.yaml  glass_hull_violation
    5   8.4393e+05  v40-min3.yaml  insufficient_field_throughput
    6   2.4140e+06  v40-min2.yaml  glass_hull_violation
    7   2.9022e+06  v40-min1.yaml  glass_hull_violation
```

A pipeline document lists them too when it was written with `--keep-infeasible`
(`global_result.infeasible_basins[]`). Note that the document records the saved
file name of its **feasible** minima only, so on the document path the basins
have no file column.

### Recovered file names

The `File` column is recovered from the log itself, not from looking at the
filesystem: every `--save` write emits a `minimum_saved` event carrying the
`index` (the discovery number of the minimum, the same one the `minimum` events
use) and the `file` it wrote. The latest event for an index wins, so an improved
minimum keeps its live `FILE N.yaml` (the archived `FILE N.<version>.yaml` is
not reported).

The only condition is that the run used `--save` (otherwise no `minimum_saved`
event exists); both the full `--log` file and the compact `--verbose` stream
carry `file`. When no file is recovered the column is omitted entirely.
`File Directory` appears in the `Global Result` section when every saved file
sits in one real directory (a working-directory-relative name reports nothing).

Workers columns: the completion state (`completed`, `timeout`, `interrupted`,
`retired` — a retirement outranks an interrupt, which outranks the time budget),
the number of cycles the worker reached, its exploration and minimum-recording
counts, the best merit it reached, the seconds from run start to its completion
event, and the resource-guard retirement reason. The `Best Merit` and `Reason`
columns are omitted when no worker has them.

### Log Events

`Log Events` lists the run-level events of the log in the order they were
recorded, with the seconds from run start. It is the section that explains *how*
a run ended:

```
Log Events:
Event          Detail                                          Elapsed[s]
interrupt      terminated                                        3.003952
interrupt_dls  terminated                                       12.410337
memory_limit   tighten heap_pressure 2048→1536 MB                 60.412639
worker_retire  worker 2 reason=heap_ceiling cycle=3              23.212378
error          save minima0.yaml: write failed, no space left    12.523104
force_quit     -                                               135.000000
```

| Event | Detail |
|---|---|
| `interrupt` / `interrupt_dls` | the OS signal (`interrupt`, `terminated`) — the first and second `SIGINT`/`SIGTERM` stages |
| `force_quit` | — (the third signal, an immediate exit 1) |
| `memory_limit` | the memory-limit action, its reason and the move, e.g. `tighten heap_pressure 2048→1536 MB` |
| `worker_retire` | the resource guard's decision: `worker N reason=… cycle=M` |
| `resource` | a periodic resource sample: `heap=… MB pressure=… compaction=…/s` |
| `error` | the error message |
| `warn` | the warning text, except the per-evaluation `back_focus:` diagnostics (see below), e.g. `power_solve: surface 4 … has no free curvature variable` |

**Repeated warnings are folded into one row, keyed by message across the whole
log.** Every copy of one message becomes a single row carrying how many there
were, at the position and elapsed time of its first occurrence:

```
Log Events:
Event   Detail                                                            Elapsed[s]
warn    power_solve: surface 4 (cfg1) has no free curvature variable (×3)   12.500000
```

Only `warn` folds; every other run-level event is rare and reports its own
state, so each stays a row of its own. The comparison ignores the trailing
`(event N)` throttle counter a warning appends, which is the only thing that
differs between copies of one message, and the `count` field of the structured
(`--format json`/`yaml`) output carries the total.

**The per-evaluation `back_focus:` warnings are omitted.** A `spot`/`wavefront`
back-focus solve reports every field set it had to drop on *each* merit
evaluation, so even folded to one row per message its handful of distinct texts
would still fill the section (measured on one v53 run: 36 distinct messages
spanning ~88 000 log rows), while describing a merit-evaluation artifact rather
than a run-level event. The run-level totals are in `opt_results.back_focus`
(`fields_used` / `fields_dropped` / `failures`), and the raw `--log` /
`--verbose` stream keeps every message, so nothing is lost — but `list global`
shows the back-focus drop diagnostic in no format. A log whose only warnings are
those gains no `Log Events` section at all. Every other warning (a glass-file
load failure, an unknown solve type, an unsettled `power_solve`) is rare and
stays.

The section is omitted when the log recorded none of these events, so a
completed run without a resource guard and a pipeline document both leave it
out. `resource` samples are periodic, so a guarded run can list many rows; use
`rayweave query --jsonl` for the raw metrics of a specific event.

### Structured output

`--format yaml` / `--format json` use the same shape as the pipeline document,
with `run`, `workers` and `events` added and the log-only fields omitted
(`element_powers` and `variables` on a minima row are the reverse: they come
from the document and are absent for a log — see
[What a run log cannot show](#what-a-run-log-cannot-show)):

```yaml
params:
    - name: Max Cycles
      value: "2"
    ...
minima:
    - index: 0
      merit: 0.00026687664351083754
      status: feasible_local_minimum
      file: minima0.yaml
      variables:
        - name: s3_vd
          param: vd
          after: 47.5
infeasible_basins:
    - index: 0
      merit: 0.15293706031950147
      status: infeasible_basin
      reason: insufficient_field_throughput
best_index: 0
best_merit: 0.00026687664351083754
run:
    workers: 2
    cycles: 2
    explorations: 4
    minima_count: 2
    elapsed_s: 0.971095125
workers:
    - worker: 0
      status: completed
      cycles: 2
      explored: 2
      recorded: 2
      elapsed_s: 0.797353125
events:
    - event: interrupt
      detail: terminated
      elapsed_s: 3.003952
    - event: memory_limit
      detail: tighten heap_pressure 2048→1536 MB
      elapsed_s: 60.412639
```

`--format csv` adds an `Global Run:` block, a `Workers:` block
(`worker,status,cycles,explored,recorded,best_merit,elapsed_s,reason`), an
`Infeasible Basins:` block (`index,merit[,file],reason`) and a `Log Events:`
block (`event,detail,elapsed_s`); for a run log the `Local Minima` header drops
its `file` column when no file name was recovered.

### What a run log cannot show

The progress stream records no design data, so these are unavailable and the
corresponding columns/sections are simply absent — this is a property of the
log, not a failure to read it:

- the per-minimum **element powers** (the `Element Powers` section) — use the
  pipeline document or the saved `FILE<n>.yaml` for those;
- the per-minimum **variable values** (`minima[].variables` in the structured
  output) — same sources: the log records the merit of a minimum, not the
  point that produced it;
- the cycle tuning parameters outside the `params` event (`escape_iter_frac`
  and `w_span` for an `escape` run, plus `stall_*`, `initial_perturb`,
  `clean_dls`, `fingerprint_distance_threshold` and the variable weights),
  which are shown for a pipeline document and skipped here;
- the saved file names when the run used no `--save` (see
  [Recovered file names](#recovered-file-names)).

The compact `--verbose` stream additionally drops every field outside the fixed
key order, so the worker completion flags (`retired`, `timed_out`, `interrupted`)
and the retirement `reason` are only recoverable from a full `--log` file — and
the same applies to the `Log Events` details of `interrupt`/`error` (the `signal`
and the `error` message), the guard reasons and the resource metrics, leaving
only the event names. The minimum classification (`min_status`, `invalid_reason`),
the `--save` file name and the infeasible-basin list are part of the fixed key
order, so a compact capture separates the basins from the feasible minima and
recovers the files just like a full `--log` does. A listed `warn` row keeps its
text in both streams: `message` is part of the fixed key order precisely so the
compact stream still carries what the warning said. Without the dropped fields the
listing degrades gracefully: every worker is shown as `completed`. The compact
clock `e` (`HH:MM`) is still used for the elapsed column, at minute resolution.

---

## 12. Cam section — cam solve and cam prune results

The `cam` target renders a first-order cam solve (the `cam_result` section of
`rayweave cam`) and the reduction report of `rayweave cam prune` (`cam_prune`),
together with the `cam:` declaration that produced them. It never solves: the
data comes straight from the pipeline document.

```sh
rayweave cam < zoom.yaml | rayweave list cam
rayweave cam prune < zoom.yaml | rayweave list cam --format csv
```

Unlike the other result targets it is in neither the default set nor the `all`
keyword — the report belongs to an earlier pipeline stage, so name it
explicitly.

### Table format

```
Cam:
Property              Value
Surfaces            [2 4 6]
Image Plane               7
Image Plane Z     43.000000
Hold Image Plane       true

Cam Targets:
Config    EFL[mm]
wide    22.800000
mid     24.200000
tele    25.700000

Cam Result:
Property            Value
Image Plane Z   43.000000
Wavelength     5.8756e-04
Converged            true

Cam Positions:
Config  EFL Target        EFL    Plane Z      Focus Δ       EFL Δ      Plane Δ  Iters  OK
wide     22.800000  22.800000  43.000000  -1.2649e-11  1.2836e-11  -5.3149e-12      4  true
mid      24.200000  24.200000  43.000000  -1.4948e-10  1.2520e-10  -4.5972e-11      3  true
tele     25.700000  25.700000  43.000000  -7.0477e-13  7.8870e-13  -5.7554e-13      4  true

Cam Airspaces:
Config  Surface       From         To      Delta
wide          2  12.000000  14.948537   2.948537
wide          4  10.000000   4.915710  -5.084290
...

Cam Strokes:
Surface       wide        mid       tele
      2  14.948537  13.465778  12.690697
      4   4.915710   8.810665  11.891304
      6   6.135753   3.723557   1.417998
```

Each section appears only when the document carries it:

| Section | Source | When shown |
|---|---|---|
| `Cam` | `cam:` | When the document has a cam declaration |
| `Cam Targets` | `cam.targets` | When targets are declared |
| `Cam Result` | `cam_result` | When the solve ran |
| `Cam Positions` | `cam_result.configs` | One row per solved position |
| `Cam Airspaces` | `cam_result.configs[].airspaces` | When the solve reported a position's airspaces |
| `Cam Strokes` | `cam_result.strokes` | When 2+ positions were solved |
| `Cam Prune` | `cam_prune` | When `cam prune` ran |
| `Cam Prune Dropped` | `cam_prune.dropped` | When the prune dropped an airspace |

`Cam Positions` maps one-to-one onto `cam_result.configs`: `EFL` is the signed
paraxial value (negative after an odd reflection count), `Focus Δ` is
`residual_focus_mm` (focus − plane, positive = the focus falls beyond the
plane), `EFL Δ` is `residual_efl_mm` (`|EFL|` − target), `Plane Δ` is
`residual_image_plane_mm`, and `OK` is that position's `converged` flag — the
`Cam Result` block reports the run-level `converged`, true only when every
position converged. `Cam Strokes` is the cam curve as a table (one row per cam
surface, one column per position), the slot positions a barrel must carry; a
value a stroke does not list renders as `-`. `Cam Prune` shows `Applied`
always, because `applied: false` is the report of a reduction that was not
possible, with its `Reason`.

A document that has not run the solve yet keeps the declaration and adds
`Cam Result: (no cam_result; run 'cam' first)`; a failed prune (no candidate
converged) shows its report and no such hint, because `cam prune` writes no
`cam_result` in that case. With neither a declaration nor a result the target
prints `Cam: (no cam section or cam_result; run 'cam' first)`.

### Structured output

`--format yaml` / `--format json` echo the document's own sections under their
pipeline keys, so a script reads the same fields it would from the document
(keys are omitted when the section is absent):

```yaml
cam:
    surfaces: [2, 4, 6]
    image_plane: 7
    image_plane_z: 43
    hold_image_plane: true
    targets:
        - {config: wide, efl: 22.8}
        - {config: mid, efl: 24.2}
cam_result:
    image_plane_z: 43
    wavelength: 0.00058756
    converged: true
    configs:
        - {config: wide, efl_target: 22.8, efl: 22.8, ...}
    strokes:
        - {surface: 2, values: [{config: wide, thickness: 14.948537}, ...]}
cam_prune:
    applied: true
    mode: drop-one
    surfaces: [2, 4]
    dropped:
        - {surface: 6, fixed_thickness: 4.0}
```

`--format csv` emits one block per section — `Cam:` and `Cam Result:` /
`Cam Prune:` as `property,value`, `Cam Targets:` as `config,efl`,
`Cam Positions:` as
`config,efl_target,efl,image_plane_z,focus_z,residual_efl_mm,residual_focus_mm,residual_image_plane_mm,iterations,converged`,
`Cam Airspaces:` as `config,surface,from,to,delta`, `Cam Strokes:` as
`surface,<config>...`, and `Cam Prune Dropped:` as `surface,fixed_thickness`.

---

## 13. Seed results

`list seed` reads the seed result sections a pipeline document carries:

| Section | Written by | Text view |
|---|---|---|
| `seed_result` | `seed run` | funnel, rejected/save-rejected tallies, effective params, family table, kept-candidate table |
| `seed_sweep_result` | `seed sweep` | campaign totals and one row per chunk, rebuilt from the document's `seed_candidates` |
| `seed_selection_result` | `seed select` | the selected starts, in selection order |

A document with none of them prints `Seed results: (none)`; YAML/JSON print an
empty object and csv prints nothing. The section is in `list all`, not in the
default target set.

```
Seed result (100 sampled, 60 evaluated, 5 feasible, 2 selected, 1 kept, best index 7):
  funnel: geometry 100, paraxial 60, rays 10, feasible 5
  params: sampler sobol, draws 100, keep 10, scramble 1, score grid/16 rays, device cpu
family  size  best index  best score  spread  pattern
0       5     7           0.5         0.42    +-+

Seed sweep (2 chunks, 0 skipped, 200 samples, 4 feasible, 2 families, best score 0.4):
chunk  seeds  best score
1      1      0.6
2      1      0.4

Seed selection (1 seeds, fingerprint -, max score 0.4):
rank  score  family  max spot  edge  vig  rim  pattern  file
1     0.4    0      0.1       0.5   0.9  0.3  +-+      start1.yaml
```

Text tables show file base names; YAML/JSON keep the full paths. The structured
forms keep every field of the original sections; JSON is generated from the
same yaml-tagged values, so its keys match the pipeline document (`params`,
`funnel`, `clusters`, `candidates`, …). CSV is block-based: `Seed result:`,
`Seed families:`, `Seed candidates:`, `Seed sweep:`, `Seed sweep chunks:`,
`Seed selection:` and `Seed starts:`, separated by blank lines.

---

## 14. Gaps section — adjacent-surface clearance

`list gaps` reports every adjacent surface pair whose axial separation can
become negative: the glass edge inside one element (`edge`) and the air rim
clearance between two elements (`rim`, crossing any materialized plane stop).
It reuses the same `constraint.SurfaceGaps` geometry as the `rim_gap` /
`edge_thickness` constraints and `zoom`'s `min_rim_gap`, without tracing rays.

```sh
rayweave list gaps --config wide < zoom.yaml
rayweave list gaps --config wide --format yaml < zoom.yaml
```

```text
Gaps:
Front  Back  Kind  Vertex[mm]  MinGap[mm]    AtR[mm]   HMax[mm]  CrossR[mm]  Status
    1     2  edge    9.289441    9.289441          0  40.742030           -  OK
    2     3  rim    14.479662    2.511168  38.406709  38.406709           -  OK
...
   10    11  rim     0.200000   -0.339844  13.235710  13.235710    8.058161  CROSSED
```

| Column | Meaning |
|---|---|
| `Front` / `Back` | surface IDs of the pair (front names the pair, matching `rim_gap` / `edge_thickness`) |
| `Kind` | `edge` (glass thickness) or `rim` (element-to-element air clearance) |
| `Vertex[mm]` | axial gap between the surface vertices (summed across a plane stop) |
| `MinGap[mm]` | minimum axial separation over the sampled radial profile up to `HMax`; negative means the surfaces cross |
| `AtR[mm]` | radial height where `MinGap` occurs |
| `HMax[mm]` | shared clear-aperture rim radius, or the prescribed beam radius when no diameter is declared |
| `CrossR[mm]` | first radial height where the gap reaches zero; `-` when the pair does not cross |
| `Status` | `CROSSED` when `MinGap < 0`, else `OK` |

Structured output (`--format yaml|json`) carries `gaps[]` with
`front_surface`, `back_surface`, `kind`, `vertex_gap_mm`, `min_gap_mm`,
`min_at_radius_mm`, `max_radius_mm`, `crossing_radius_mm` (when crossing) and
`crossed`.

---

## 15. Output formats

### Table (default)

Human-readable, right-aligned numeric columns:

```
rayweave list < lens.yaml
rayweave list --config wide --format table < lens.yaml
```

### CSV

```
rayweave list --format csv < lens.yaml
```

```
surfaces:
id,type,radius,thickness,material,diameter
1,sphere,10.2871491742,1.524,SK18,10
2,sphere,-239.39679547519998,2.3368,AIR,10
...

glasses:
name,mfr,type,nd,vd,587.56nm
SK18,,model,1.63854,55.42,1.63854
SF12,,model,1.64831,33.84,1.64831
```

### YAML

```
rayweave list --format yaml < lens.yaml
```

```yaml
surfaces:
    - id: 1
      type: sphere
      radius: 10.2871491742
      thickness: 1.524
      material: SK18
      diameter: 10
    ...

glasses:
    - name: SK18
      type: model
      nd: 1.63854
      vd: 55.42
      indices:
        - wavelength_nm: 587.56
          "n": 1.63854
```

### JSON

```
rayweave list --format json < lens.yaml
```

```json
{
  "surfaces": [
    {"id": 1, "type": "sphere", "radius": 10.287, "thickness": 1.524,
     "material": "SK18", "diameter": 10}
  ],
  "glasses": [
    {"name": "SK18", "type": "model", "nd": 1.63854, "vd": 55.42,
     "indices": [{"wavelength_nm": 587.56, "n": 1.63854}]}
  ]
}
```

---

## 16. Examples

```sh
# Full listing (surfaces + glass + paraxial + fields)
rayweave list < lens.yaml

# Surfaces only with curvature
rayweave list surfaces --curvature < lens.yaml

# Surfaces with the computed_diameter report column (also works via default)
rayweave list surfaces --computed-aperture < lens.yaml
rayweave list --computed-aperture < lens.yaml

# Multi-config: thickness differences shown automatically
rayweave list < zoom.yaml

# Single config: thickness differences suppressed
rayweave list --config tele < zoom.yaml

# Field-of-view definitions with computed image heights
rayweave list fields < lens.yaml

# Fields only in YAML format
rayweave list fields --format yaml < lens.yaml

# CSV for spreadsheet import
rayweave list --format csv < lens.yaml > lenses.csv

# Trace results: summary + per-surface detail
rayweave trace single --origin 0,2,-100 --direction 0,0,1 < lens.yaml | rayweave list rays

# Trace results: summary only
rayweave chief | rayweave trace | rayweave list rays --summary

# First-order properties with element glass roles
rayweave list paraxial --roles < lens.yaml

# Merit function definition
rayweave list merit < lens.yaml

# Merit definition in YAML format
rayweave list merit --format yaml < lens.yaml

# After optimization: merit definition + optimization result
rayweave optimize < lens.yaml | rayweave list merit

# Optimizer configuration (solver, variables, sub-configs)
rayweave list optimization < lens.yaml

# Global results from the pipeline document
rayweave escape --save minima.svg < lens.yaml | rayweave list global

# Global results reconstructed from the JSONL run log (adds the worker list)
rayweave escape --log run.jsonl < lens.yaml > out.yaml
rayweave list global < run.jsonl

# Focus plane comparison results (MTF/PSF, from focus mtf/focus psf)
rayweave focus analysis psf --planes all,best < lens.yaml | rayweave list focus
rayweave focus mtf --frequencies 30,50,80 < lens.yaml | rayweave list focus --format csv

# Pipe into query for programmatic access
rayweave list --format yaml < lens.yaml | rayweave query -r glasses[0].nd
```
