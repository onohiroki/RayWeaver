# RayWeaver

You describe the lens. RayWeaver traces the rays.

**RayWeaver** is a CLI-first ray tracing and lens design engine written in Go.
Describe an optical system in YAML, pipe it through analysis and optimization commands, and keep the whole workflow versioned, scriptable, and reproducible.

## Why RayWeaver

- **Pipeline-native**: Every command reads/writes YAML on stdin/stdout, so lens design steps compose naturally in shell scripts and CI.
- **Design workflow, not just tracing**: Sequential ray tracing, paraxial analysis, PSF/wavefront/MTF-style analyses, DLS optimization, global search (`escape`, `pso`), sampled seed search, real-glass replacement, asphere fitting, plotting, and more.
- **Built for automation**: A single Go binary, JSON Schema for machine-readable I/O, a `query` command for pipeline extraction, `rwrun` for detached long runs, and an MCP server for AI agents.
- **Interoperable**: Import/export ZEMAX (ZMX), CODE V (SEQ), OSLO (LEN), Optiland JSON, and RayOptics `.roa`.

## Features

- Sequential ray tracing through spherical and aspheric surfaces
- Chief-ray (spot centroid) determination with hexagonal / polar / square pupil grids
- Paraxial (first-order) analysis: EFL, principal points, f/#, entrance/exit pupils
- Thin-film coating analysis via the transfer-matrix method
- SVG cross-section diagram generation
- Support for decentered and tilted elements
- Folded systems (mirrors): positive thicknesses only, fold via `decenter: [{tilt: [0, 180, 0], scope: both}]` + top-level `reflect: true`, fold-aware paraxial/chief/ray tracing
- Glass dispersion via Sellmeier or Cauchy models
- Jones-matrix polarization tracking
- Point-spread function via direct vector Huygens integration (no FFT, fisheye-safe, RCP/LCP/X/Y input)
- DLS (damped least squares) local optimization of lens surfaces
- Two global optimizers that find multiple local minima: the escape-function
  method (`escape`) and particle-swarm optimization (`pso`)
- Sampled initial-solution search (`seed run` / `seed sweep`): gate the samples
  on the first-order targets and cluster them into solution families by element
  power, over one draw or a resumable chunk campaign
- Real-glass replacement (`glass rank` / `sweep` / `select` / `assign`): rank
  catalog candidates per free nd/vd element, sweep combinations with EFL repair,
  and apply a chosen set
- Parallel computation for pupil grids and optimization Jacobians
- YAML-based input/output, pipeable between subcommands

## Build

```sh
go build -o rayweave ./cmd/rayweave/
go build -o rwrun ./cmd/rwrun/            # optional: detached long runs
go build -o rayweave-mcp ./cmd/rayweave-mcp/   # optional: MCP server for agents
```

`go build` embeds the git revision from Go's VCS build info, and
`rayweave --version` / `rayweave version` prints it with the version number:

```sh
./rayweave --version        # e.g. rayweave 0.1.0+ed0c5a7d2a1c
```

A dirty working tree is marked `.dirty`; `-ldflags "-X main.Version=... -X
main.Commit=..."` overrides either part.

The engine's dependencies are listed in `go.mod` and fetched through the
module cache: `gopkg.in/yaml.v3` (the YAML pipeline format),
`golang.org/x/image` (fonts/PNG), the gogpu renderer/WebGPU stack
(`github.com/gogpu/gg`, `gg-svg`, `wgpu`, `gputypes`, `gogpu`), and the official
`github.com/modelcontextprotocol/go-sdk` for the MCP companion. See
[Dependencies](#dependencies).

Windows usage is covered in [docs/windows.md](docs/windows.md): installing Go
and PowerShell 7.2+ (the recommended shell), and the `rayweaver.exe` build.
Linux and macOS need no special handling — the build, `docs/`, and Ruby macro
demos (`rayweave macro samples/*-demo.rb`) all work as written, with no POSIX
shell or external plotting tool required.

## Quick start

```sh
./rayweave trace < samples/us2645157-input.yaml
./rayweave macro samples/run-demo.rb
./rayweave macro samples/optimize-demo.rb
```

## Subcommands

Subcommands are grouped by their role in the data flow
`system → ray bundle → quantities`, with each stage piping YAML to the next.

| Category | Subcommand | Role | Input → Output |
|---|---|---|---|
| Data | `import` | Convert an external lens file into the internal YAML format. | ZMX / SEQ / LEN / Optiland JSON / RayOptics `.roa` → YAML system |
| Data | `export` | Write the internal YAML format back out as a native lens file. `--format zemax\|codev\|oslo\|optiland\|rayoptics\|ruby`; every config by default (ZEMAX multi-config / CODE V zoom positions / Optiland MultiConfiguration / Ruby macro) or `--config` for one. | YAML system → ZMX / SEQ / LEN / Optiland JSON / RayOptics `.roa` / Ruby macro script |
| Data | `list` | Read-only listing of system definition data: surfaces, asphere coefficients, thickness differences, the glass catalog/candidates/results, plus paraxial properties and ray trace results. Flags: `--format table\|yaml\|json\|csv`, `--config`, `--glass-dir`, `--curvature`, `--all-glasses`, `--roles`, `--summary`. See `docs/list.md`. | YAML system → formatted table / yaml / json / csv |
| Propagation | `trace` | Trace individual rays and report per-surface intersection data (low-level). `trace single` traces one ray from CLI flags (`--origin`, `--direction`, `--aim`, `--angle-yz`, `--pass-through`, `--path`, `--details`, `--verbose`), needs no `rays` section, and pipes into `plot`/`list rays`. | rays → per-surface results |
| Propagation | `chief` | Sample the beam for each field: chief ray, the prepared entrance pupil (the stop's paraxial image, a declared plane, or the derived one), pupil grid, marginal rays, spot statistics and OPL. Flags: `--clear-aperture` (fit `computed_diameter` on surfaces without a fixed `diameter`, clearance `--clearance-mm`, `--freeze` to make the result hardware; `--clear-aperture-rays`), `--preserve-rays` (keep the existing rays section during aperture adjustment), `--marginal-rays`, `--pass-through N`, `--config ID`, `--wl`, `--ray-fan`/`--fan-plane`/`--fan-rotation`, entrance pupil (`--epz Z`, `--epd D`, `--fnum N`, or the YAML `chief.pupil` + `chief.aperture`). | system + fields → chief_rays / grid |
| Analysis | `paraxial` | First-order / cardinal properties: EFL, BFL, FFL, principal points, pupil positions, f/#. | system → paraxial_result |
| Analysis | `analysis` | Numeric analyses written to `analysis_results`: `distortion` (including TV on a 3:2 field by default), `color`, `field-curvature`, `relative-illumination`, `encircled-energy`, `seidel`, `spot`, `ray-fan`, `psf`, `wavefront`, `footprint`, `pupil-aberration`, `angle-vs-height`. See `docs/analysis.md`. | system → analysis_results |
| Analysis | `tmm` | Thin-film coating analysis: reflectance, transmittance, phase. | system + coating → R/T/phase |
| Transform | `scale` | Uniformly scale a system so its EFL equals `--efl TARGET` (exact; preserves f/#). Useful for building a starting point before optimizing. | system → scaled system |
| Transform | `stop insert` / `stop remove` | Convert between the stated entrance-pupil plane and a real plane stop (an action is required). `insert` solves the stop plane whose paraxial image is the requested pupil and the clear diameter that keeps the EPD, inserts it in every config, rewrites `chief.pupil` to `aperture_stop`, drops the entrance-pupil variables and reports each config's entrance pupil. `remove` deletes that surface, merges its air gap, restores the stated plane, repairs every setting that named the surface and reports the removed plane. Common flags: `--config ID`, `--wl`, `--glass-dir`, `--no-verify`, `--dry-run`; `insert` adds `--anchor rear\|front` and `--id N`. See `docs/stop.md`. | system + entrance pupil → system + `stop_insert_result` / `stop_remove_result` |
| Synthesis | `vignette` | Iteratively settle per-field vignetting and the fitted clear diameter of surfaces without a fixed `diameter`; declared diameters narrow the beam. Flags: `--iterations`, `--clearance-mm`, `--freeze`, `--config`. See `docs/vignette.md`. | system → fitted system + `vignetting_result` |
| Synthesis | `optimize` | DLS optimization of lens surfaces. Reads `optimization` and `configs` sections from YAML. `--verbose` also emits a per-term merit breakdown. `--exclude-param` drops target params (e.g. asphere coefficients) from the variable set. | system + merit → optimized system |
| Synthesis | `escape` | Escape-function global optimization (Ishiki-Ono style): repeatedly run DLS, adding a smooth merit-function bump at each discovered local minimum so the next run escapes the valley and finds other minima. Sub-command `escape extract --index N` pulls one minimum out as a clean lens. Flags: `--glass-dir`, `--verbose`, `--log FILE`, `--save FILE` (versioned per-minimum files), `--index N` (extract). See `docs/escape.md`. | system + merit → best solution + `global_result` |
| Synthesis | `pso` | Particle-swarm global optimization: a plain multi-start search over the same cycle as `escape` (exploration → glass → clean DLS) with no escape-function bumps — the swarm minimises the plain merit. Shares the budget, workers, deduplication and `global_result` with `escape`; sub-command `pso extract --index N`. Flags: `--swarm-size`, `--pso-iterations`, `--constraint-penalty`, `--glass-dir`, `--verbose`, `--log FILE`, `--save FILE`, `--index N` (extract). See `docs/pso.md`. | system + merit → best solution + `global_result` |
| Synthesis | `seed run\|sweep` | Sobol-sampled initial-solution search: draws the optimization variable box of config 0 (the wide end, enforced), repairs each sample (closing curvature, cam airspaces, stop diameter, optionally thicknesses), gates it on the first-order targets/throughput/track, scores the survivors on the chief grid, then clusters the drawn config's element power signs with HDBSCAN and keeps the best seed of every family. `sweep` repeats it over a chunk sequence with per-chunk digital shifts and resume. Flags: `--draws`, `--keep`, `--sampler sobol\|uniform\|lhs`, `--box`, `--scramble`, `--score grid\|fan`, `--min-throughput`, `--efl-tolerance`, `--epd-tolerance`, `--cluster`, `--min-size`, `--fingerprint`, `--save`, `--verbose`; `sweep` adds `--chunks`, `--hours`, `--out`, `--resume`. See `docs/seed.md`. | system + optimization variables → best solution + `seed_result` |
| Synthesis | `glass rank\|sweep\|select\|assign\|merge` | Replace model glasses with real catalog glasses: rank candidates per free nd/vd element, sweep combinations with EFL repair, select a sweep result, assign explicit slot=glass choices, merge campaign shards. `--merit-cost` on rank reports the snap cost. See `docs/glass.md`. | system + model-glass variables → real-glass lens + `glass_*_result` |
| Synthesis | `asphere` | Rank candidate surfaces for aspheric introduction and fit safe initial even-order asphere coefficients (conic + A4..A12) from the per-field OPD residuals. `--validate` runs a short DLS against the spot RMS per fitted surface (`validation:` block with the DLS-solved coefficients); `--apply` inserts the top-ranked validated asphere (implies `--validate`) so `asphere --validate --apply \| chief \| trace \| plot` shows all-spherical vs aspherized. See `docs/asphere.md` and `docs/methods/asphere-candidates.md`. | system + `chief` fields → `asphere_candidate_result` (+ modified system with `--apply`) |
| Analysis | `analysis psf` | Point-spread function on the flat image plane via per-field polarized ray tracing, non-uniform wavefront sampling (Delaunay-triangulated reference surface) and a direct vector Huygens integral (no FFT; fisheye-safe). Flags: `--ref-surface`, `--psf-grid`, `--psf-width`, `--num-rays`, `--fields`, `--wavelengths`, `--polarization RCP\|LCP\|X\|Y\|RCP+LCP`, `--yaml FILE` (full structured data), `--csv FILE` (CSV intensity map). See `docs/psf.md` and `docs/methods/psf.md`. | system + `chief` fields → `analysis_results` psf summary (+ `--yaml`/`--csv` files) |
| Analysis | `analysis wavefront` | Wavefront analysis: paraboloid fit, best-focus sphere, Fringe-Zernike decomposition and weighted best image-plane shift. See `docs/wavefront.md`. | system + `chief` fields → `analysis_results` (wavefront) |
| Analysis | `focus` | Image-plane comparison of the same system across focus conventions (`file`, single all-field `all`, per-field `best`). Sub-subcommands `focus mtf` (MTF at requested frequencies + Strehl), `focus psf` (Strehl/FWHM/EE50/centroid) and `focus spot` (geometric spot RMS + tangential/sagittal and x/y decompositions; no Huygens). Flags: `--wavelengths`, `--frequencies` (mtf), `--fields`, `--planes`, `--through-focus FROM,STEP,COUNT` (scan around base planes `file`/`all`/`on_axis`), `--num-rays`, `--psf-grid`, `--polarization`, `--ref-surface`, `--converge-check`, `--config`, `--glass-dir`. See `docs/focus.md`. | system + `chief` fields → `focus_comparison` |
| Presentation | `plot` | Render an SVG or PNG cross-section diagram, or show it in a native window. Flags: `-o file.svg|.png`, `--window`, `--lens-width`, `--ray-width`, `--scale`, `--right-margin`, `--config`. | system + rays → diagram |
| Analysis | `analysis spot` | Compute the per-field, per-wavelength pupil-grid spot data (`analysis_results` kind `spot`) used by `graph spot`. Flags: `--config`, `--fields`, `--wavelengths`, `--wavelength-set`, `--num-rays`, `--glass-dir`, `--glass-file`, `--id`, `--field-samples`. See `docs/spot.md`. | lens + `chief` fields → `analysis_results` (spot) |
| Presentation | `graph` | Draw `spot`, `transverse`, `longitudinal`, `mtf`, `psf`, `opd`, `opd-map`, `element-powers`, result-backed `distortion` / `field-curvature` / `color` / `relative-illumination` / `encircled-energy` / `seidel`, or the A4 `sheet`. Result-backed graphs select an `analysis_results` entry (`--result ID`) and refuse stale fingerprints; legacy families error unless --compute is given. Without `-o`, stdout is a document-embedded SVG; with `-o`, stdout is the pipeline YAML. Flags: `-o file.svg|.png`, `--window`, `--config`, `--fields`, `--result`, `--compute`, `--artifacts`, `--y-axis`, `--psf-profile`, `--powers-limit`, `--mtf-x-axis`, `--mtf-field-axis`, `--frequencies`, `--width`, `--scale`, `--embed-document`. See `docs/graph.md`. | graph |
| Tooling | `schema` | Print the JSON Schema (draft 2020-12) for the pipeline YAML sections a subcommand reads (`input`, default) or writes (`output`): `rayweave schema <topic> [<subtopic>] [input\|output]`. Partial schemas (the command's sections are strict inside, other top-level sections are allowed); no stdin. See `docs/schema.md`. | schema request → JSON Schema |
| Tooling | `query` | YAML/JSONL selector with in-memory edits: extract values, iterate arrays, aggregate, evaluate expressions, pass-gates and yq-style `--edit` mutations (`.`, `.key`, `PATH = VALUE`, `PATH \|= EXPR`, `del`, `+=`/`-=`) from a shell pipeline. Replaces `python3 + PyYAML` / `yq` in the sample demos. See `docs/query.md`. | YAML/JSONL → plain text / YAML / JSON / CSV |

## Documentation

Per-subcommand usage manuals live in [`docs/`](docs/):

| Document | Covers |
|---|---|
| [docs/import.md](docs/import.md) | ZEMAX / OSLO / CODE V / Optiland JSON / RayOptics `.roa` import |
| [docs/export.md](docs/export.md) | ZEMAX ZMX / CODE V SEQ / OSLO LEN / Optiland JSON / RayOptics `.roa` / Ruby macro export |
| [docs/list.md](docs/list.md) | surfaces, glass catalog/candidates/results, asphere coefficients, thickness differences, paraxial properties, ray trace results |
| [docs/glass.md](docs/glass.md) | real-glass replacement: rank, sweep, select, assign, merge, EFL repair, fixed fields and GPU parity |
| [docs/trace.md](docs/trace.md) | low-level ray tracing, `trace single` for a single ray from CLI flags |
| [docs/chief.md](docs/chief.md) | chief rays, pupil grids, spot stats, ray fans, clear aperture |
| [docs/paraxial.md](docs/paraxial.md) | first-order / cardinal analysis |
| [docs/analysis.md](docs/analysis.md) | `analysis <kind>` numeric analyses: distortion/TV, colour, field curvature, relative illumination, encircled energy, Seidel, spot, ray-fan, psf, wavefront, footprint, pupil aberration and angle-vs-height |
| [docs/tmm.md](docs/tmm.md) | thin-film coating analysis |
| [docs/schema.md](docs/schema.md) | per-subcommand JSON Schema for pipeline YAML sections (`rayweave schema`, MCP resources) |
| [docs/vignette.md](docs/vignette.md) | vignetting and clear-diameter fitting |
| [docs/plot.md](docs/plot.md) | SVG / PNG cross-section diagrams |
| [docs/graph.md](docs/graph.md) | spot, ray-fan, longitudinal, MTF, PSF, OPD, element-powers and sheet graphs through gogpu/gg |
| [docs/spot.md](docs/spot.md) | per-field, per-wavelength spot data |
| [docs/scale.md](docs/scale.md) | EFL scaling |
| [docs/stop.md](docs/stop.md) | convert between the stated entrance-pupil plane and a real plane stop |
| [docs/optimize.md](docs/optimize.md) | DLS optimization |
| [docs/escape.md](docs/escape.md) | escape-function global optimization |
| [docs/pso.md](docs/pso.md) | particle-swarm global optimization |
| [docs/asphere.md](docs/asphere.md) | asphere candidate ranking and initial coefficient estimation |
| [docs/psf.md](docs/psf.md) | point-spread function via direct vector Huygens integration |
| [docs/focus.md](docs/focus.md) | image-plane comparison of MTF/PSF across focus conventions |
| [docs/wavefront.md](docs/wavefront.md) | wavefront analysis: paraboloid fit, best-focus sphere, Fringe-Zernike and best image plane |
| [docs/query.md](docs/query.md) | YAML/JSONL selector |
| [docs/rwrun.md](docs/rwrun.md) | `rwrun` companion binary: start a long run detached so an AI agent's shell teardown cannot kill it |
| [docs/mcp.md](docs/mcp.md) | `rayweave-mcp` companion binary: serve the subcommands to AI agents over the Model Context Protocol |
| [docs/windows.md](docs/windows.md) | Windows usage: Go/PowerShell 7.2+ install, `rayweaver.exe` build, macro demos |

The numerical methods behind the analyses and optimizations are described
separately in [`docs/methods/`](docs/methods/README.md) (ray tracing, chief-ray
and spot computation, paraxial optics, merit functions, DLS, escape functions,
particle-swarm optimization, glass dispersion, thin-film TMM, asphere candidate selection, point-spread
function via vector Huygens integration, and EFL scaling).

### Long runs and AI agents

An optimization run routinely takes hours, but an AI coding agent (OpenCode, an
editor agent) owns the shell it launches commands in and periodically releases
the workspace, deleting the background task and signalling the process group —
which kills the run and empties its stdout report. `rwrun`
(`cmd/rwrun/`, no build needed) starts the command in its own session so the
process survives, and returns immediately:

```sh
go run ./cmd/rwrun -n v42 -i v42-escape-input.yaml -o v42-result.yaml \
    -e v42-stderr.jsonl -- escape --verbose --keep-infeasible \
    --log v42-progress.jsonl --save v42-min.svg
go run ./cmd/rwrun -status -n v42     # pid, elapsed, artefact sizes
go run ./cmd/rwrun -stop   -n v42     # two stages (SIGTERM twice; stop file on Windows)
```

See [docs/rwrun.md](docs/rwrun.md).

### AI agents over MCP

`cmd/rayweave-mcp` serves the same subcommands over the Model Context Protocol
(stdio), so an agent can run analyses and optimisations as typed tool calls
instead of composing shell pipelines. It is a protocol adapter: each call runs
`rayweave <subcommand>`, so the CLI remains the single source of truth for the
YAML semantics and the CLI-wins/write-back rules.

```sh
go build -o rayweave-mcp ./cmd/rayweave-mcp/
```

```sh
opencode mcp add rayweave \
  --env RAYWEAVE=/path/to/rayweave \
  -- /path/to/rayweave-mcp
```

(or the same under `mcp.servers` in `opencode.json`).

Tools take a pipeline document inline or by `document_id`, and every result
returns a compact summary plus a `rayweave://documents/<id>` resource for the
full YAML. `escape` and `pso` start detached jobs (`job_status`, `job_result`,
`job_stop`) that survive a server restart and are stopped in two graceful
stages (SIGTERM twice on Unix, a control file on Windows).
Manual: [docs/mcp.md](docs/mcp.md), with copy-paste setups for
[OpenCode, Claude Code, VS Code/Copilot, Claude Desktop and Cursor](docs/mcp.md#client-configuration).
Both companion binaries also build on Windows
(`go build -o rayweave-mcp.exe ./cmd/rayweave-mcp/`); a detached run there uses
a stop file instead of SIGTERM — see [docs/windows.md](docs/windows.md).

## Pipeline examples

```sh
# Ray-path trace
./rayweave trace < samples/us2645157-input.yaml

# Chief ray with spot diagrams + paraxial analysis
./rayweave chief < samples/us2645157-input.yaml | tee chief-result.yaml \
  | ./rayweave paraxial

# SVG raytrace diagram (centroid-based chief rays)
cat samples/us2645157-input.yaml \
  | ./rayweave chief --clear-aperture \
  | ./rayweave chief --marginal-rays \
  | ./rayweave trace \
  | ./rayweave plot -o diagram.svg

# PNG raytrace diagram (same pipeline, just change extension)
cat samples/us2645157-input.yaml \
  | ./rayweave chief --clear-aperture \
  | ./rayweave chief --marginal-rays \
  | ./rayweave trace \
  | ./rayweave plot -o diagram.png

# SVG raytrace diagram (stop-centre chief rays via --pass-through)
cat samples/us2645157-input.yaml \
  | ./rayweave chief --pass-through 5 --clear-aperture \
  | ./rayweave plot -o diagram-stop.svg

# DLS optimization
./rayweave optimize < samples/optimize-demo-input.yaml > optimized.yaml

# DLS optimization with verbose progress (JSONL on stderr)
./rayweave optimize --verbose < samples/optimize-demo-input.yaml > optimized.yaml

# DLS optimization with progress logged to a file (JSONL)
./rayweave optimize --log /tmp/opt-progress.jsonl < samples/optimize-demo-input.yaml > optimized.yaml

# Escape-function global optimization (finds multiple local minima)
./rayweave escape < samples/escape-demo-input.yaml | tee escape-result.yaml
# or on the 6-element lens (slow): ./rayweave macro samples/escape-demo.rb --lens 6elements

# Extract local minimum N as a clean lens YAML
./rayweave escape extract --index 1 < escape-result.yaml > min1.yaml
./rayweave escape extract --index 1 < escape-result.yaml | rayweave chief | rayweave plot -o min1.svg

# Scale a reference design to a target focal length, then optimize it
cat reference25mm.yaml | ./rayweave scale --efl 50 | ./rayweave optimize > optimized.yaml

# TMM coating analysis
./rayweave tmm < samples/ar-coating-input.yaml
```

## Optimization variables

`optimize` accepts `curvature`, `thickness`, `diameter`, `nd`/`vd` (glass), and —
on aspheric surfaces (`asphere_polynomial`) — `conic` and the even polynomial
coefficients `a4`/`a6`/`a8`/`a10`/`a12` (also addressable as
`coefficient_0`…`coefficient_4`). For example:

```yaml
optimization:
  variables:
    - {name: s1_conic, target: {type: surface, id: 1, param: conic}, min: -1, max: 1, active: true}
    - {name: s1_a4,    target: {type: surface, id: 1, param: a4},    min: -1e-3, max: 1e-3, active: true}
```

Notes:

- Constraint kinds: `equality`, `inequality_upper`, `inequality_lower`, `band`,
  `fuzzy`. Multiple `equality` constraints are supported (satisfiable targets
  converge; an unreachable target is reported with a warning).
- `optimization.grid_margin` is clamped to ≥ 1.0 (smaller values make the
  pupil grid smaller than the aperture and stall DLS). The solver never writes
  a clear aperture; a surface without `diameter` is fitted by `vignette` or
  `chief --clear-aperture`.
- `optimization.jacobian_workers` sets the number of goroutines used for the
  DLS finite-difference Jacobian (default `GOMAXPROCS`; the `escape` command
  defaults an unset value to 2 instead). The Jacobian is deterministic: the
  result is identical for any worker count.
- `optimization.escape.global_workers` sets the top-level parallel escape
  goroutines (default 4). Each escape worker runs a DLS solve that itself
  parallelises its Jacobian across `jacobian_workers`, so the total goroutine
  count is `global_workers × jacobian_workers`; set `jacobian_workers: 1` when
  running many global workers to avoid oversubscription.
- `optimization.escape` execution tuning extends the defaults: `escape_iter_frac`
  caps escape-phase DLS iterations (default 1/3), `stall_early_stop` (default
  true) ends an escape-phase solve whose best merit stalls over
  `stall_window_frac` (default 0.2) with a relative change below `stall_rel_tol`
  (default `1e-4`) — the clean phase always runs the full budget; `w_span`
  (default 2.0) widens per-worker escape-bump widths and `initial_perturb`
  (default 0.05) spreads worker start points in the normalised variable space.
- `optimization.escape.max_seconds` adds a soft wall-clock budget (seconds,
  shared by all workers) to the escape search: expiry is checked between DLS
  runs, so a running solve always finishes. The output marks `timed_out: true`
  when the search was cut short.
- `configs[].ray_paths` is render-only metadata; the optimizer ignores it.
- `edge_thickness` constraints take the back surface via `back_surface`
  (default: the next surface in system order).
- `optimization.escape` enables the escape-function global optimizer (see
  `docs/escape.md` and `docs/methods/escape-function.md`), and
  `optimization.pso` enables particle-swarm global optimization (`docs/pso.md`,
  `docs/methods/pso.md`). Both are *global* methods: they wrap the same
  `variables`/`merit` definitions as `optimize`, share the cycle budget, the
  worker pool and the deduplication of discovered points, and report into the
  same `global_result` section (the best solution is written to the top-level
  configs, pipeline-compatible), with `features` (per-config thin-lens
  `element_powers` of each lens element) as a compact fingerprint for comparing
  the minima. Under `escape` a repeat of a known minimum with a better merit
  replaces the stored point ("keep the better data"). `escape --save FILE` /
  `pso --save FILE` write each minimum to `FILE0.yaml`, `FILE1.yaml`, ...
  (improvements are kept as `FILE N.<version>.yaml`), and a `SIGINT`/`SIGTERM`
  stops the search gracefully (`interrupted: true`, exit 0): the first signal
  waits for the cycle boundary, the second interrupts the running DLS within one
  iteration (preserving its best point so far), and the third force-quits. The
  results of either method are listed with `rayweave list global`.
- `optimize` also stops gracefully on `SIGINT`/`SIGTERM` (`interrupted: true`,
  exit 0): the first signal interrupts the running DLS within one iteration and
  writes the best point found so far to stdout; the second force-quits.


## Sample data

The [`samples/`](samples/) directory contains:

- `us2645157-input.yaml` — triplet-derivative lens from US patent 2,645,157 (MIT license, ©2014 Daniel J. Reiley). Converted from a ZMX file obtained from [lens-designs.com](https://www.lens-designs.com/), validated against [LensForge](https://www.ripplon.com/LensForge/) trace output.
- `us2645157-degraded-input.yaml` — same triplet with perturbed curvatures (pin-blur starting state) and `optimization` + `configs` sections for the `optimize` subcommand.
- `optimize-demo.rb` — compares the old `spot_rms`-only merit with the off-axis spot merit kinds on the degraded US2645157 triplet: DLS logs, per-field RMS table and before/after PNG cross-sections.
- `ar-coating-input.yaml` — single-layer MgF2 AR coating on N-SK16.
- `dielectric-mirror-input.yaml` — 9-layer quarter-wave Bragg reflector (SiO2/TiO2).
- `run-demo.rb` — end-to-end demo script producing spot diagrams, aberration graphs, an SVG/PNG raytrace diagram and TMM results.
- `psf-mtf-demo-input.yaml` + `psf-mtf-demo.rb` — PSF/OTF/MTF demo on the escape-optimised US2645157 triplet: a single `rayweave analysis psf` run (RCP+LCP) computes the PSF and FFT-derived OTF/MTF, then prints a Strehl/FWHM/EE50/Airy/MTF50-30-10 table (MTF reported up to 200 c/mm via `--max-freq`), draws vertically stacked pseudo-colour PSF maps (`graph psf`), the overlaid peak-row intensity profiles (`graph psf --psf-profile`) and per-field sagittal/tangential MTF curves (`graph mtf`). The 0/16/24° fields show a monotone 0° > 16° > 24° Strehl profile (~0.99/0.62/0.59); `--lens 6elements` (or any YAML path) switches to another lens with the MTF cap kept by the CLI flag.
- `README.md` — detailed documentation of all sample files and workflow.

The [`samples/`](samples/) directory also includes generated artifacts (spot-diagram data, SVG diagrams, chief-ray results) produced by the demo pipeline.

## Units

All units are millimetres (wavelengths, thicknesses, radii, coordinates). Coating layer thicknesses are in nanometres (converted internally). The Z axis is the optical axis (positive right). Surface 0 is the implicit object plane.

## Dependencies

| Library | License |
|:---:|:---:|
| [gopkg.in/yaml.v3](https://github.com/go-yaml/yaml) | MIT |
| [golang.org/x/image](https://pkg.go.dev/golang.org/x/image) | BSD |
| [github.com/gogpu/gogpu](https://github.com/gogpu/gogpu) | MIT |
| [github.com/gogpu/gpucontext](https://github.com/gogpu/gpucontext) | MIT |
| [github.com/gogpu/gg](https://github.com/gogpu/gg) | MIT |
| [github.com/gogpu/gg-svg](https://github.com/gogpu/gg-svg) | MIT |
| [github.com/gogpu/wgpu](https://github.com/gogpu/wgpu) | MIT |
| [github.com/gogpu/gputypes](https://github.com/gogpu/gputypes) | MIT |
| [modelcontextprotocol/go-sdk](https://github.com/modelcontextprotocol/go-sdk) | Apache-2.0 / MIT (see its LICENSE) |

## Credits

The CODE V / ZEMAX importers and the RayOptics `.roa` mapping draw on [ray-optics](https://github.com/mjhoptics/ray-optics)
by Michael J. Hayford (mjhoptics) for command semantics and model transforms (e.g. TLA dispatch, decenter/return transforms). Thanks to
him for open-sourcing it.

## License

This project is MIT licensed. The sample lens data in `samples/us2645157-input.yaml` is derived from US patent 2,645,157 and carries the original MIT license (© 2014 Daniel J. Reiley).
