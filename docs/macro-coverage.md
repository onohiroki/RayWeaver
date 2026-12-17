# Macro feature coverage, documentation map, and progress

Status: **planning/progress document** for branch `feat/macro` (2026-12-18).
No macro code is implemented yet; every macro-side status below is either
`Designed` (recorded in the specifications) or `Planned` (to do). Use this file
to see which RayWeaver feature is owned by which manual, how the macro
specification covers it, and what still has to be built.

Related documents: [`macro-design.md`](macro-design.md) (execution model and
decisions), [`macro.md`](macro.md) (DSL specification).

## Status legend

- **Done** — written/verified in this branch.
- **Designed** — behavior is specified in `macro.md`; implementation not started.
- **Planned** — work item not yet started.
- **Deferred** — intentionally postponed (for example, external commands not
  supported by `go-mrbvm`).
- **Unchanged** — existing component not modified by this feature.

## Current milestones

| Item | Status | Notes |
|---|---|---|
| Worktree and branch | Done | `/Volumes/sandisk1Data/worktree/macro`, branch `feat/macro` from `develop` |
| Execution model / subprocess rationale | Done | `docs/macro-design.md` |
| Ruby DSL specification | Done | `docs/macro.md` |
| Feature/documentation coverage matrix | Done | this file |
| Documentation index and agent map entries | Done | `docs/README.md`, `AGENTS.md` |
| Embedding spike (`go-mrbc` + `go-mrbvm`) | Planned | dependency check, Windows/staticcheck, prelude cost |
| `internal/macro` host runtime and `rayweave macro` | Planned | child runner, YAML/file helpers, signal forwarding, capabilities |
| Ruby prelude DSL v1 | Planned | `Document`, builder, command methods, helpers |
| `clispec` drift test | Planned | prove every clispec flag is reachable from kwargs |
| Pilot sample rewrites (3 scripts) | Planned | `run-demo`, `optimize-demo`, `wavefront-demo` |
| Remaining sample rewrites and `.bash` removal | Planned | 18 scripts total; `.rb` added beside `.bash`, verified, then `.bash` removed |
| Final documentation move and gates | Planned | promote macro manual out of Design notes when implemented; run full gates |

## RayWeaver feature → documentation → macro specification

The CLI/manual side lists every user-facing feature documented in
`docs/README.md`; the macro side names the `macro.md` section/API that covers
it. All macro rows are `Designed` until the host/DSL implementation lands.

| RayWeaver feature / command | Owning manual(s) | Macro API / specification (`macro.md`) | Status | Notes |
|---|---|---|---|---|
| Pipeline document format, `metadata`, write-back | `format.md` | §2, §3 `Document`; child CLI owns results/write-back | Designed | Macro never reimplements YAML semantics. |
| Glass catalog, AGF + inline model glasses | `glass-catalog.md` | §3.2 `Document#root` / `#[]=`; §3.4 `glass` builder; §3.5 Symbol→String and hyphen-free lookup; CLI flags `glass_dir`, `glass_file` via kwargs | Designed | `:NBK7` resolves to catalog `N-BK7` through existing `glass.NormalizeName`/`Catalog.Lookup`; macro only converts Symbol to String. |
| `import` (foreign formats in) | `import.md` | §3.1 `Rayweave.import(path, format:, **opts)` | Designed | Reads foreign file in host/CLI and returns a `Document`. |
| `export` (foreign formats out) | `export.md` | §4.1 `doc.export(**opts)` → `Result`; `Result#document` for pass-through YAML | Designed | `output:` maps to `--output`; format inferred by CLI as usual. |
| `list` (surfaces, glass, paraxial, fields, ... targets) | `list.md` | §4.1 `doc.list(*targets, **opts)` → `Result`; `Result#to_s` = stdout | Designed | Targets are positional symbols, matching `list surfaces glass`. |
| `trace`, `trace single` | `trace.md` | §4.1 `doc.trace`; §4.2 `doc.trace(:single, **opts)` | Designed | |
| `chief` (chief rays, spot stats, clear aperture, ray fan) | `chief.md` | §4.1 `doc.chief(**opts)` | Designed | Flags such as `clear_aperture`, `ray_fan`, `marginal_rays`, `preserve_rays` map 1:1. |
| `paraxial` | `paraxial.md` | §4.1 `doc.paraxial(**opts)` | Designed | |
| `zoom` | `zoom.md` | §4.1 `doc.zoom(**opts)` | Designed | |
| `cam`, `cam prune` | `cam.md` | §4.1 `doc.cam(**opts)`; §4.2 `doc.cam(:prune, **opts)` | Designed | |
| `tmm` (thin-film transfer matrix) | `tmm.md` | §4.1 `doc.tmm(**opts)` | Designed | |
| `vignette` | `vignette.md` | §4.1 `doc.vignette(**opts)` | Designed | |
| `plot` (SVG/PNG diagrams) | `plot.md` | §4.1 `doc.plot(**opts)` → `Result` | Designed | `output:` → `--output`; stdout SVG remains in `Result#stdout`. |
| `graph` all kinds and aliases | `graph.md` | §4.1 `doc.graph(kind, **opts)` → `Result`; §4.2/4.4 | Designed | Kinds/aliases (spot, transverse/ray-fan/fan, longitudinal/long, mtf/mtf-curve, psf/psf-map/psf-diagram, opd/opd-line/wavefront-line, opd-map/opd-heatmap/wavefront-map, element-powers/powers/element-powers-chart, sheet/all/overview/a4) pass through as the kind token. |
| `spot` | `spot.md` | §4.1 `doc.spot(**opts)` | Designed | |
| `scale` | `scale.md` | §4.1 `doc.scale(**opts)` | Designed | |
| `stop insert`, `stop remove` | `stop.md` | §4.2 `doc.stop(:insert, **opts)` / `doc.stop(:remove, **opts)` | Designed | Action required. |
| `optimize`, `optimize snap` | `optimize.md` | §4.1 `doc.optimize(**opts)`; §4.2 `doc.optimize(:snap, **opts)` | Designed | Long runs: sync child, stderr live, signal forwarding under `rwrun`. |
| WebGPU/device selection flags | `webgpu.md` | §4.3 kwargs (`device`, `gpu_adapter`, `allow_software`, ...); §4.4 raw | Designed | No separate macro feature; flags pass to the CLI child. |
| Merit terms and constraints (catalog) | `merit-and-constraints.md` | §3.2 `Document#root`/edits; §3.4 builder; optimize methods | Designed | No standalone CLI command; document editing covers merit/variable configuration. |
| Contrast / geometric and cumulant MTF merit kinds | `contrast.md` | §3.2 document editing; optimize methods | Designed | |
| `escape`, `escape extract` | `escape.md` | §4.1 `doc.escape(**opts)`; §4.2 `doc.escape(:extract, index: n, **opts)` | Designed | `save:`/`log:`/`stream:` flags handled by CLI; long-run signals via macro host. |
| `pso`, `pso extract` | `pso.md` | §4.1 `doc.pso(**opts)`; §4.2 `doc.pso(:extract, index: n, **opts)` | Designed | |
| `seed run`, `seed sweep`, `seed merge`, `seed select` | `seed.md` | §4.2 `doc.seed(:run|:sweep|:merge|:select, **opts)` | Designed | |
| `glass rank`, `glass sweep`, `glass select`, `glass assign`, `glass merge` | `glass.md` | §4.2 `doc.glass(:rank|:sweep|:select|:assign|:merge, **opts)` | Designed | |
| Variable-glass and seed workflow methods | `methods/varifocal-seed.md`, `methods/glass-dispersion.md`, `glass-catalog.md` | §3.2 document editing; `glass`/`seed` methods | Designed | Numerical methods remain inside CLI; macros configure and call them. |
| `asphere` | `asphere.md` | §4.1 `doc.asphere(**opts)` | Designed | |
| `psf` | `psf.md` | §4.1 `doc.psf(**opts)` | Designed | `--yaml`/`--csv` side files are CLI behavior; pipeline YAML returns `Document`. |
| `focus` (incl. focus MTF/PSF/spot comparisons) | `focus.md` | §4.1 `doc.focus(**opts)` | Designed | |
| `wavefront` | `wavefront.md` | §4.1 `doc.wavefront(**opts)` | Designed | |
| `query` (selector/expr/jsonl/csv/gate) | `query.md` | §4.1 `doc.query(*args, **opts)` → `Result`; §5.1 `Document#dig` and `jsonl` replace common uses | Designed | In-memory Ruby access removes many separate `query` processes; CLI query remains for parity. |
| `clean` (strip results) | `clean.md` | §4.1 `doc.clean(**opts)`; also `Document` editing | Designed | |
| Detached long runs (`rwrun`) | `rwrun.md` | `macro-design.md` §4.3/§5; `macro.md` §2 child contract | Designed | Validate signal forwarding (Unix) and inherited stop file (Windows) in the spike. |
| MCP server | `mcp.md` | — | Unchanged | Not part of the macro CLI feature in this plan. |
| Batch `importsweep` companion | `importsweep.md` | — | Unchanged | Separate binary; not a macro requirement. |
| Help, version, global `--config` | `help.go`, manuals | §1 macro help; §4.3 `config:` kwarg | Designed | Macro has its own `rayweave macro --help`; CLI help remains CLI help. |
| Windows support | `windows.md` | `macro-design.md` §3.3/§6; `macro.md` §8 | Planned | Pure-Go dependencies; run Windows build/vet in gates. |
| `clispec` flag surface (all flags) | `internal/clispec` | §4.3 kwargs conversion + §4.4 raw `run`/`cli` | Designed | Drift test is planned; raw path guarantees completeness even before sugar coverage. |

### Flag conversion coverage checklist (to verify in the drift test)

- [ ] Every `clispec.Spec` command/flag appears in the prelude acceptance set.
- [ ] `Bool` true/false/nil, `BoolString` explicit true/false, `Int`, `Float`,
      `String`, `IntList`/`FloatList`/`StringList` repeatable vs comma forms,
      and clispec aliases all render correctly.
- [ ] Short flags use their long names (`output:` → `--output`).
- [ ] Every command with positional selectors/actions is covered by a sugar
      method or explicitly listed as raw `run`/`cli` (no silent omissions).
- [ ] Unknown keyword raises `ArgumentError` before spawning; raw `run` passes
      tokens verbatim.
- [ ] Symbol→String normalization covers builder/tree keys and values, and a
      hyphen-free material symbol such as `:NBK7` resolves to the catalog glass
      `N-BK7` through the existing CLI lookup (not a macro-side matcher).

## External shell features → macro replacement

| Shell feature used in `samples/*.bash` | Macro replacement | Status |
|---|---|---|
| `yq` YAML edits | `Document` / `Config` / `Surface` edits (`root` for arbitrary schema) | Designed |
| `awk`, `bc` arithmetic/comparisons | Ruby arithmetic/comparisons (`Float`, `Integer`, `Math`) | Designed |
| `printf`, `column`, `paste`, `cut` | Ruby `format`/`sprintf` and string building | Designed |
| `tee`, `cat`, report files | `File.write` / `File.open("a")` + `puts` | Designed |
| `grep`/`sed`/`awk` on JSONL logs | `Rayweave.jsonl(path)` + Ruby `select`/`map`/`find` | Designed |
| `rm` and glob cleanup | `File.delete`, `Rayweave.clean(paths, globs:)`, `Rayweave.glob` | Designed |
| `mktemp` for intermediate YAML | In-memory `Document` flowing between command methods; explicit paths when a file is required | Designed |
| Shell functions, loops, `case`, option parsing | Ruby `def`, blocks, `while`, `case`, `ARGV` | Designed |
| Pipelines / command substitution | `Document` chaining and `Result#stdout`/`#document` | Designed |
| Binary discovery (`RAYWEAVE`, `PATH`, script dir) | Macro host resolves the running `rayweave` executable; scripts need no lookup logic | Designed |
| `query --gate` exit status as boolean | Ruby condition + `Rayweave.gate` (or `query(check: false).status`) | Designed |
| `gnuplot` diagnostic charts | Deferred | No process-spawn API in `go-mrbvm`; `asphere-demo --chart` reports the chart as skipped/unavailable, as the bash script does without `gnuplot`. |

## Sample migration matrix

All 18 scripts keep their input YAML files; each gets a `.rb` sibling first.
The `.bash` file is removed only after the `.rb` replacement matches its outputs
(excluding timestamps, metadata build/command fields, and absolute paths) and
`--clean` is verified. `Planned` means no `.rb` exists yet.

| Bash script | Main RayWeaver features / shell dependencies | Macro target | Macro building blocks | Status / caveat |
|---|---|---|---|---|
| `6elements-optimization-demo.bash` | `optimize`, `vignette`, `paraxial`, `chief`, `trace`, `plot`, `query`, gates, reports, cleanup | `6elements-optimization-demo.rb` | `Document`, command methods, `dig`, `gate`, `File`/`clean` | Planned |
| `asphere-demo.bash` | `asphere`, `chief`/`trace`/`plot`, `query`, `yq`, `gnuplot --chart`, cleanup | `asphere-demo.rb` | `Document` surface editing, `asphere`, `plot`, `clean` | Planned; `gnuplot --chart` branch Deferred |
| `asphere-optimize-demo.bash` | `optimize --exclude-param`, `chief`, `trace`, `plot`, `query`, reports/gates | `asphere-optimize-demo.rb` | `Document`, `optimize`, `chief`, `plot`, `gate` | Planned |
| `escape-demo.bash` | `escape`, `escape extract`, `psf`, `plot`, `graph element-powers`, `list global`, JSONL `query`, long run, cleanup | `escape-demo.rb` | `escape`, `escape(:extract)`, `psf`, `graph`, `list`, `jsonl`, `File`/`clean` | Planned; verify `rwrun` stop forwarding |
| `ghost-demo.bash` | `chief --clear-aperture --preserve-rays`, `trace`, `query`, `plot` | `ghost-demo.rb` | `Document`, `chief`, `trace`, `plot`, `dig`, `File` | Planned |
| `glass-attraction-demo.bash` | `optimize` (base/attraction), `glass rank --merit-cost`, `list glass`/`optimization`, `chief`/`trace`/`plot`, `query` | `glass-attraction-demo.rb` | `Document`, `optimize`, `glass(:rank)`, `list`, `graph`, `jsonl` | Planned |
| `glass-color-demo.bash` | `optimize --glass-variables --power-solve`, `paraxial`, `query`, cleanup | `glass-color-demo.rb` | `Document`, `optimize`, `paraxial`, `dig`, `clean` | Planned |
| `glass-optimize-demo.bash` | `optimize` merit schedule, `chief`/`trace`/`plot`, `paraxial`, `query`, role gates/reports | `glass-optimize-demo.rb` | `Document`, `optimize`, `chief`, `plot`, `gate`, report | Planned |
| `multi-config-zoom-demo.bash` | Multi-config `optimize`, `chief`/`trace`/`plot`, `paraxial`, `query`, per-config gates | `multi-config-zoom-demo.rb` | `Document`, config wrappers, `optimize`, `plot`, `gate` | Planned |
| `optimize-demo.bash` | Two `optimize` runs, `vignette`, `chief`/`trace`/`plot`, JSONL breakdown `query --expr`, gate, trap report, cleanup | `optimize-demo.rb` | `Document`, `optimize`, `vignette`, `jsonl`, `gate`, `ensure`, report, `clean` | Planned |
| `polychromatic-demo.bash` | `paraxial`/`chief` wavelength sets, `psf` wavelength/focus options, `focus mtf`, `optimize`, cleanup | `polychromatic-demo.rb` | `Document`, `paraxial`, `chief`, `psf`, `focus`, `optimize`, `clean` | Planned |
| `psf-mtf-demo.bash` | `psf --yaml`, `graph psf`/`graph mtf`, `query`, reports, cleanup | `psf-mtf-demo.rb` | `psf`, `graph`, `dig`, `File`/`clean` | Planned |
| `run-demo.bash` | `chief`, `trace`, `plot`, `paraxial`, `tmm`, `graph spot/transverse/longitudinal`, `query` | `run-demo.rb` | `Document`, command chains, `graph`, `tmm`, `dig` | Planned (pilot) |
| `scale-demo.bash` | `scale`, `chief`, `trace`, `plot`, `paraxial`, `query` | `scale-demo.rb` | `Document`, `scale`, `paraxial`, `plot`, `dig` | Planned |
| `schmidt-demo.bash` | Folded-Schmidt `chief`/`paraxial`/`trace`/`plot`, `query`, `mktemp` | `schmidt-demo.rb` | `Document`, command chains, in-memory intermediate replaces `mktemp`, `File`/`clean` | Planned |
| `simple-zoom-demo.bash` | Multi-config `optimize`, `chief --all-configs`, `trace`, `plot --multi-config`, `paraxial`, `query`, gates | `simple-zoom-demo.rb` | `Document`, `optimize`, `chief`, `trace`, `plot`, `gate` | Planned |
| `vignette-demo.bash` | `chief`, `trace`, `plot`, `vignette`, `chief --marginal-rays`, `query` | `vignette-demo.rb` | `Document`, `chief`, `vignette`, `plot`, `dig` | Planned |
| `wavefront-demo.bash` | `wavefront --best-focus`, `graph opd`/`opd-map`, `yq --defocus`, defocus variants, cleanup | `wavefront-demo.rb` | `Document` defocus edit (replaces `yq`), `wavefront`, `graph`, `clean` | Planned (pilot) |

## Documentation work remaining

- [ ] Add `samples/README.md` entries for the `.rb` scripts when they are added
      and keep the generated-output lists aligned.
- [ ] Move `macro.md` from Design notes to the subcommand manuals section of
      `docs/README.md` once implemented (it stays marked design-only before
      that).
- [ ] Update `AGENTS.md` sample-script conventions (macro scripts, `.rb`
      invocation, external command policy) when the first sample is converted.
- [ ] Add the macro implementation files and test plan to the documentation map
      as code lands.

## Implementation checklist

- [ ] Embedding spike: `go-mrbc` + `go-mrbvm` compile/execute, pure-Go and
      Windows/staticcheck gates, prelude load cost.
- [ ] Prelude default document: lazy top-level `lens` / `Rayweave.document`,
      top-level `glass`/`config`, scoped `lens do ... end`, and independent
      multiple documents.
- [ ] `cmd/rayweave/macro.go` + `internal/macro` host primitives and runner.
- [ ] Prelude `Document`, lens builder, command methods, helpers v1.
- [ ] `clispec` drift test and DSL unit tests.
- [ ] Pilot sample `.rb` files and parity checks.
- [ ] Remaining 15 sample `.rb` files; remove verified `.bash` files.
- [ ] Final docs/index updates and full gates (`go test ./...`,
      `staticcheck ./...`, Windows build/vet, macro/sample checks).