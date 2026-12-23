# Macro feature coverage, documentation map, and progress

Status: **implemented** on branch `feat/macro` (2026-12-19).
The embedded runtime, `rayweave macro` subcommand, host bridge, Ruby prelude,
default libraries, filesystem helpers, clispec conversion, unit/CLI tests, and
the sample migration (18 `samples/*-demo.rb` demos plus 24
`samples/*-input.yaml` / `*-input.rb` pairs) are complete. Use this file to see
which RayWeaver feature is owned by which manual and how the macro
specification covers it.

Related documents: [`macro-design.md`](macro-design.md) (execution model and
decisions), [`macro.md`](macro.md) (DSL specification).

## Status legend

- **Done** — implemented and verified in this branch.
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
| Sample macros (all 18 scripts) | Done | all 18 `samples/*-demo.rb` macros and 24 `samples/*-input.yaml` / `*-input.rb` inputs are in `samples/`; `asphere-demo.rb --chart` uses the built-in Go plot renderer; no `.bash` sample remains |
| Macro CLI invocation rules | Done | `-r/--require` preloads; no-script / `-` stdin (source or RITE bytecode); single main script, arguments after `SCRIPT` are `ARGV`; `macro.md` §1 + `macro-design.md` §7 |
| Pre-implementation contract decisions | Done | `docs/macro-review-notes.md` §3 records all decided DSL, Document, command/Result, library, require/preload, and helper contracts |
| Default standard libraries (`JSON`, `YAML`, `CSV`) | Done | registered before prelude/user scripts; embedded require shims; CSV contract and option/error tests in `internal/macro` |
| `.mrb` bytecode script input | Done | direct RITE 04.00 load via go-mrbvm; same host setup as `.rb`; CLI tests for `.mrb`, RITE magic, stdin bytecode |
| Python `.py` / `.mrb` macro input | Done | `.py` compiled with external `py2mrb` from `RAYWEAVER_PY2MRB`/PATH; Python `.mrb` detected by RITE `META`; embedded pylib + precompiled `rayweave` module; lazy host YAML subtree access and native tagged conversion for large documents; unit/CLI tests for Python report/default document/exit/IO |
| Embedding spike (`go-mrbc` + `go-mrbvm`) | Done | go-mrbc v0.3.5 + go-mrbvm v0.3.5 embedded; `.rb`/`.mrb`/stdin, require shims, Windows build and staticcheck checked |
| `internal/macro` host runtime and `rayweave macro` | Done (core) | child runner, YAML/JSON/CSV host bridge, SourceFS, require shims, signal forwarding and child signal status tested; macro CLI/ARGV/stdin/preload and `--` parsing tested |
| Ruby prelude DSL v1 | Done (core) | `Document`/`Config`/`Surface`, builders/default metadata, command dispatch/Result/stderr, YAML/CSV/ENV, glob/clean, `import`, `clispec` keyword validation/rendering, contract and drift tests implemented |
| `clispec` drift test | Done | proves every clispec flag/alias/short/kind renders and unknown keywords fail before spawn |
| Pilot sample rewrites (3 scripts) | Done | `run-demo`, `optimize-demo`, `wavefront-demo` are `samples/*-demo.rb` with verified Ruby/input pairs |
| Remaining sample rewrites and `.bash` removal | Done | all 18 legacy bash demos removed after Ruby equivalents; `samples.test.ruby/` removed |
| Final documentation move and gates | Done | macro manual promoted to the subcommand index; full Go tests, Windows build/vet, staticcheck and sample runs pass |

## RayWeaver feature → documentation → macro specification

The CLI/manual side lists every user-facing feature documented in
`docs/README.md`; the macro side names the `macro.md` section/API that covers
it. The status column records implemented coverage or an intentional deferral.

| RayWeaver feature / command | Owning manual(s) | Macro API / specification (`macro.md`) | Status | Notes |
|---|---|---|---|---|
| Pipeline document format, `metadata`, write-back | `format.md` | §2, §3 `Document`; child CLI owns results/write-back | Done | Macro never reimplements YAML semantics. |
| Default document stdout and suppression | `format.md`, `macro.md` | §2 output discipline; §3.4 default document; `Rayweave.suppress_document_output!` | Done | Normal mode keeps stdout for document YAML and routes `puts` to stderr; suppression opens stdout for reports. `samples/*-input.rb` use automatic output, `*-demo.rb` suppress it. |
| Default `JSON`, `YAML`, `CSV` libraries | `format.md`, `glass-catalog.md` | `macro.md` §2 default standard libraries; `JSON`/`YAML`/`CSV` registered before user script | Done | Available without `require`; `require 'json'/'yaml'/'csv'` compatibility shims; YAML shares `Document` parser; CSV uses Go `encoding/csv` + Ruby shim. |
| CSV file/API compatibility | `query.md` (CSV output), `glass.md` (campaign reports) | `macro.md` §2 CSV; `CSV.parse/read/open/foreach/generate`, `CSV::Table`/`Row` | Done | RayWeaver-only; supported options and `encoding/csv` limits documented; unsupported options raise errors. |
| Compiled `.mrb` script execution | _design only_ | `macro.md` §1/§2 source and bytecode scripts | Done | `go-mrbc` compiles `require` as a runtime call; `rayweave macro script.mrb` loads RITE 04.00 directly; same default libraries and host API as `.rb`. |
| Local helper `load` | _macro runtime_ | `macro.md` §2 SourceFS and helper loading | Done | SourceFS-confined; exact path (no extension search), re-executes each call, accepts `.mrb`/RITE, supports `wrap=true` constant isolation; `Load` capability permitted. |
| Generic 2D plots (`Rayweave.plot`) | _macro runtime_ | `macro.md` §5.5; `internal/graph/plot` + ggrender | Done | Line/scatter/heatmap plots from Ruby arrays/hashes (CSV is read by the macro); auto axes, markers, colorbar, SVG document embedding and PNG output; no external process. |
| Glass catalog, AGF + inline model glasses | `glass-catalog.md` | §3.2 `Document#root` / `#[]=`; §3.4 implicit default Document and `glass` builder; §3.5 Symbol→String and hyphen-free lookup; CLI flags `glass_dir`, `glass_file` via kwargs | Done | `:NBK7` resolves to catalog `N-BK7` through existing `glass.NormalizeName`/`Catalog.Lookup`; macro only converts Symbol to String. |
| `import` (foreign formats in) | `import.md` | §3.1 `Rayweave.import(path, format:, **opts)` | Done | Reads foreign file in host/CLI and returns a `Document`. |
| `export` (foreign formats out) | `export.md` | §4.1 `doc.export(**opts)` → `Result`; `Result#document` for pass-through YAML | Done | `output:` maps to `--output`; format inferred by CLI as usual. |
| `list` (surfaces, glass, paraxial, fields, ... targets) | `list.md` | §4.1 `doc.list(*targets, **opts)` → `Result`; `Result#to_s` = stdout | Done | Targets are positional symbols, matching `list surfaces glass`. |
| `trace`, `trace single` | `trace.md` | §4.1 `doc.trace`; §4.2 `doc.trace(:single, **opts)` | Done | |
| `chief` (chief rays, spot stats, clear aperture, ray fan) | `chief.md` | §4.1 `doc.chief(**opts)` | Done | Flags such as `clear_aperture`, `ray_fan`, `marginal_rays`, `preserve_rays` map 1:1. |
| `paraxial` | `paraxial.md` | §4.1 `doc.paraxial(**opts)` | Done | |
| `zoom` | `zoom.md` | §4.1 `doc.zoom(**opts)` | Done | |
| `cam`, `cam prune` | `cam.md` | §4.1 `doc.cam(**opts)`; §4.2 `doc.cam(:prune, **opts)` | Done | |
| `tmm` (thin-film transfer matrix) | `tmm.md` | §4.1 `doc.tmm(**opts)` | Done | |
| `vignette` | `vignette.md` | §4.1 `doc.vignette(**opts)` | Done | |
| `plot` (SVG/PNG diagrams) | `plot.md` | §4.1 `doc.plot(**opts)` → `Result` | Done | `output:` → `--output`; stdout SVG remains in `Result#stdout`. |
| `graph` all kinds and aliases | `graph.md` | §4.1 `doc.graph(kind, **opts)` → `Result`; §4.2/4.4 | Done | Kinds/aliases (spot, transverse/ray-fan/fan, longitudinal/long, mtf/mtf-curve, psf/psf-map/psf-diagram, opd/opd-line/wavefront-line, opd-map/opd-heatmap/wavefront-map, element-powers/powers/element-powers-chart, sheet/all/overview/a4) pass through as the kind token. |
| `spot` | `spot.md` | §4.1 `doc.spot(**opts)` | Done | |
| `scale` | `scale.md` | §4.1 `doc.scale(**opts)` | Done | |
| `stop insert`, `stop remove` | `stop.md` | §4.2 `doc.stop(:insert, **opts)` / `doc.stop(:remove, **opts)` | Done | Action required. |
| `optimize`, `optimize snap` | `optimize.md` | §4.1 `doc.optimize(**opts)`; §4.2 `doc.optimize(:snap, **opts)` | Done | Long runs: sync child, stderr live, signal forwarding under `rwrun`. |
| WebGPU/device selection flags | `webgpu.md` | §4.3 kwargs (`device`, `gpu_adapter`, `allow_software`, ...); §4.4 raw | Done | No separate macro feature; flags pass to the CLI child. |
| Merit terms and constraints (catalog) | `merit-and-constraints.md` | §3.2 `Document#root`/edits; §3.4 builder; optimize methods | Done | No standalone CLI command; document editing covers merit/variable configuration. |
| Contrast / geometric and cumulant MTF merit kinds | `contrast.md` | §3.2 document editing; optimize methods | Done | |
| `escape`, `escape extract` | `escape.md` | §4.1 `doc.escape(**opts)`; §4.2 `doc.escape(:extract, index: n, **opts)` | Done | `save:`/`log:`/`stream:` flags handled by CLI; long-run signals via macro host. |
| `pso`, `pso extract` | `pso.md` | §4.1 `doc.pso(**opts)`; §4.2 `doc.pso(:extract, index: n, **opts)` | Done | |
| `seed run`, `seed sweep`, `seed merge`, `seed select` | `seed.md` | §4.2 `doc.seed(:run|:sweep|:merge|:select, **opts)` | Done | |
| `glass rank`, `glass sweep`, `glass select`, `glass assign`, `glass merge` | `glass.md` | §4.2 `doc.glass(:rank|:sweep|:select|:assign|:merge, **opts)` | Done | |
| Variable-glass and seed workflow methods | `methods/varifocal-seed.md`, `methods/glass-dispersion.md`, `glass-catalog.md` | §3.2 document editing; `glass`/`seed` methods | Done | Numerical methods remain inside CLI; macros configure and call them. |
| `asphere` | `asphere.md` | §4.1 `doc.asphere(**opts)` | Done | |
| `psf` | `psf.md` | §4.1 `doc.psf(**opts)` | Done | `--yaml`/`--csv` side files are CLI behavior; pipeline YAML returns `Document`. |
| `focus` (incl. focus MTF/PSF/spot comparisons) | `focus.md` | §4.1 `doc.focus(**opts)` | Done | |
| `wavefront` | `wavefront.md` | §4.1 `doc.wavefront(**opts)` | Done | |
| `query` (selector/expr/jsonl/csv/gate) | `query.md` | §4.1 `doc.query(*args, **opts)` → `Result`; §5.1 `Document#dig` and `jsonl` replace common uses | Done | In-memory Ruby access removes many separate `query` processes; CLI query remains for parity. |
| `clean` (strip results) | `clean.md` | §4.1 `doc.clean(**opts)`; also `Document` editing | Done | |
| Detached long runs (`rwrun`) | `rwrun.md` | `macro-design.md` §4.3/§5; `macro.md` §2 child contract | Done | Child signal forwarding and signal status are covered by runtime tests; `RAYWEAVE_STOP_FILE` is inherited through the child environment. |
| MCP server | `mcp.md` | — | Unchanged | Not part of the macro CLI feature in this plan. |
| Batch `importsweep` companion | `importsweep.md` | — | Unchanged | Separate binary; not a macro requirement. |
| Help, version, global `--config` | `help.go`, manuals | §1 macro help; §4.3 `config:` kwarg | Done | Macro has its own `rayweave macro --help`; CLI help remains CLI help. |
| Windows support | `windows.md` | `macro-design.md` §3.3/§6; `macro.md` §8 | Done | Pure-Go dependencies; Windows build and vet gates pass. |
| `clispec` flag surface (all flags) | `internal/clispec` | §4.3 kwargs conversion + §4.4 raw `run`/`cli` | Done | Drift test proves every flag/alias/kind renders; the raw path guarantees completeness. |

### Flag conversion coverage checklist (covered by the drift test)

- [x] Every `clispec.Spec` command/flag appears in the prelude acceptance set.
- [x] `Bool` true/false/nil, `BoolString` explicit true/false, `Int`, `Float`,
      `String`, `IntList`/`FloatList`/`StringList` repeatable vs comma forms,
      and clispec aliases all render correctly.
- [x] Short flags use their long names (`output:` → `--output`).
- [x] Every command with positional selectors/actions is covered by a sugar
      method or explicitly listed as raw `run`/`cli` (no silent omissions).
- [x] Unknown keyword raises `ArgumentError` before spawning; raw `run` passes
      tokens verbatim.
- [x] Symbol→String normalization covers builder/tree keys and values, and a
      hyphen-free material symbol such as `:NBK7` resolves to the catalog glass
      `N-BK7` through the existing CLI lookup (not a macro-side matcher).

## External shell features → macro replacement

| Shell feature used in the original `samples/*.bash` demos | Macro replacement | Status |
|---|---|---|
| `yq` YAML edits | `Document` / `Config` / `Surface` edits (`root` for arbitrary schema) | Done |
| `awk`, `bc` arithmetic/comparisons | Ruby arithmetic/comparisons (`Float`, `Integer`, `Math`) | Done |
| `printf`, `column`, `paste`, `cut` | Ruby `format`/`sprintf` and string building | Done |
| `tee`, `cat`, report files | `File.write` / `File.open("a")` + `puts` | Done |
| `grep`/`sed`/`awk` on JSONL logs | `Rayweave.jsonl(path)` + Ruby `select`/`map`/`find` | Done |
| `rm` and glob cleanup | `File.delete`, `Rayweave.clean(paths, globs:)`, `Rayweave.glob` | Done |
| `mktemp` for intermediate YAML | In-memory `Document` flowing between command methods; explicit paths when a file is required | Done |
| Shell functions, loops, `case`, option parsing | Ruby `def`, blocks, `while`, `case`, `ARGV` | Done |
| Pipelines / command substitution | `Document` chaining and `Result#stdout`/`#document` | Done |
| Binary discovery (`RAYWEAVE`, `PATH`, script dir) | Macro host resolves the running `rayweave` executable; scripts need no lookup logic | Done |
| `query --gate` exit status as boolean | Ruby condition + `Rayweave.gate` (or `query(check: false).status`) | Done |
| `gnuplot` diagnostic charts | Done (Go renderer) | Ruby macros use `Rayweave.plot` / `internal/graph/plot` + gg/gg-svg instead of gnuplot; `asphere-demo.rb --chart` draws the charts. |

## Sample migration matrix

All 18 original bash demos are now Ruby macros `samples/*-demo.rb` with
`samples/*-input.yaml` inputs and concise `samples/*-input.rb` DSL versions.
All `.bash` samples were removed.

| Demo macro | Main RayWeaver features | Macro building blocks | Status / caveat |
|---|---|---|---|
| `6elements-optimization-demo.rb` | `optimize`, `vignette`, `paraxial`, `chief`, `trace`, `plot`, `query`, gates, reports, cleanup | `Document`, command methods, `dig`, `gate`, `File`/`clean` | Done |
| `asphere-demo.rb` | `asphere`, `chief`/`trace`/`plot`, ranking/validation/`--apply`, spot RMS, diagrams, `--epd`/`--fno`, `--chart`, `--clean` | `Document` surface editing, `asphere`, `plot`, `Rayweave.plot`, `clean` | Done |
| `asphere-optimize-demo.rb` | `optimize --exclude-param`, `chief`, `trace`, `plot`, `query`, reports/gates | `Document`, `optimize`, `chief`, `plot`, `gate` | Done |
| `escape-demo.rb` | `escape`, `escape extract`, `psf`, `plot`, `graph element-powers`, `list global`, JSONL `query`, long run, cleanup | `escape`, `escape(:extract)`, `psf`, `graph`, `list`, `jsonl`, `File`/`clean` | Done |
| `ghost-demo.rb` | `chief --clear-aperture --preserve-rays`, `trace`, `query`, `plot` | `Document`, `chief`, `trace`, `plot`, `dig`, `File` | Done |
| `glass-attraction-demo.rb` | `optimize` (base/attraction), `glass rank --merit-cost`, `list glass`/`optimization`, `chief`/`trace`/`plot`, `query` | `Document`, `optimize`, `glass(:rank)`, `list`, `graph`, `jsonl` | Done |
| `glass-color-demo.rb` | `optimize --glass-variables --power-solve`, `paraxial`, `query`, cleanup | `Document`, `optimize`, `paraxial`, `dig`, `clean` | Done |
| `glass-optimize-demo.rb` | `optimize` merit schedule, `chief`/`trace`/`plot`, `paraxial`, `query`, role gates/reports | `Document`, `optimize`, `chief`, `plot`, `gate`, report | Done |
| `multi-config-zoom-demo.rb` | Multi-config `optimize`, `chief`/`trace`/`plot`, `paraxial`, `query`, per-config gates | `Document`, config wrappers, `optimize`, `plot`, `gate` | Done |
| `optimize-demo.rb` | Two `optimize` runs, `vignette`, `chief`/`trace`/`plot`, JSONL breakdown `query --expr`, gate, trap report, cleanup | `Document`, `optimize`, `vignette`, `jsonl`, `gate`, `ensure`, report, `clean` | Done |
| `polychromatic-demo.rb` | `paraxial`/`chief` wavelength sets, `psf` wavelength/focus options, `focus mtf`, `optimize`, cleanup | `Document`, `paraxial`, `chief`, `psf`, `focus`, `optimize`, `clean` | Done |
| `psf-mtf-demo.rb` | `psf --yaml`, `graph psf`/`graph mtf`, `query`, reports, cleanup | `psf`, `graph`, `dig`, `File`/`clean` | Done |
| `run-demo.rb` | `chief`, `trace`, `plot`, `paraxial`, `tmm`, `graph spot/transverse/longitudinal`, `query` | `Document`, command chains, `graph`, `tmm`, `dig` | Done |
| `scale-demo.rb` | `scale`, `chief`, `trace`, `plot`, `paraxial`, `query` | `Document`, `scale`, `paraxial`, `plot`, `dig` | Done |
| `schmidt-demo.rb` | Folded-Schmidt `chief`/`paraxial`/`trace`/`plot`, `query`, `mktemp` | `Document`, command chains, in-memory intermediate replaces `mktemp`, `File`/`clean` | Done |
| `simple-zoom-demo.rb` | Multi-config `optimize`, `chief --all-configs`, `trace`, `plot --multi-config`, `paraxial`, `query`, gates | `Document`, `optimize`, `chief`, `trace`, `plot`, `gate` | Done |
| `vignette-demo.rb` | `chief`, `trace`, `plot`, `vignette`, `chief --marginal-rays`, `query` | `Document`, `chief`, `vignette`, `plot`, `dig` | Done |
| `wavefront-demo.rb` | `wavefront --best-focus`, `graph opd`/`opd-map`, `--defocus` Document edit, cleanup | `Document` defocus edit (replaces `yq`), `wavefront`, `graph`, `clean` | Done |


## Findings from the macro drafts

All 18 original shell demos are now Ruby macros `samples/*-demo.rb`; no
`.bash` sample remains. Lens data is `samples/*-input.yaml` with concise Ruby
DSL versions `samples/*-input.rb`. The runtime, macro execution, all 24 input
pairs and the 18 demo macros (their default modes, including `--clean`) were
verified from temp copies after the stdout-routing change, and the 18 `.bash`
scripts were removed. `escape-demo.rb --lens 6elements` was additionally
smoke-tested with a reduced optimization budget for its long SVG-save path.

### What translates cleanly

- **Shell control flow** becomes Ruby: option parsing with `ARGV`/`case`,
  loops, helper methods/lambdas, arithmetic, comparisons, `format`, numeric
  thresholds and `ensure` cleanup notes.
- **YAML edits without `yq`**: `wavefront-demo` shifts the image plane with
  `Document` edits; `asphere-demo --epd/--fno` resizes surface 7 in memory;
  `glass-attraction-demo` zeroes `weight_from`/`weight_to` in a cloned
  Document instead of running `sed`.
- **Pipelines and temporary files** disappear into Documents: `chief -> trace
  -> plot` chains, multi-config layouts, `mktemp` in `schmidt-demo`, the
  `plot -o` pass-through chain in `run-demo` (via `Result#document`), and
  reusing one `vignette` result for both the report and final diagram.
- **Report/table logic** becomes Ruby: JSONL logs via `Rayweave.jsonl`
  (merit/status/weights/breakdown events), per-surface intensity products,
  population standard deviations, distortion formulas, MTF threshold lookup,
  CSV rows, tee-style `File.write` + `puts`, and `trap ... EXIT`-style
  append notes via `ensure`.
- **Files and cleanup**: `File.read/write/open("a")/delete/exist?`,
  `Rayweave.glob`, and `Rayweave.clean` replace `rm`, glob loops and
  `cat`/`tee`.
- **Binary discovery** is unnecessary: the host resolves its own
  `rayweave` executable for command calls.

### Draft findings (resolved)

1. **`focus mtf` selector** — `docs/macro.md` §4.2 documents `doc.focus(:mtf, **opts)` and the command/sub-action table covers the CLI sub-actions.
2. **stderr capture for pipeline methods** — `doc.run(:optimize, ...).document` plus `.stderr` is the documented capture pattern used by `glass-attraction-demo` / `glass-optimize-demo`; high-level `doc.optimize` forwards stderr live and returns a Document.
3. **Pass-through terminal outputs** — `Result#document` is implemented for `plot -o` / `graph -o` and used by `run-demo`.
4. **`list global` as a Document** — `res.list(:global, format: :yaml).document` works and is used by `escape-demo`.
5. **Cleanup exclusions** — `asphere-demo --clean` uses `Rayweave.glob` + `File.delete` with an explicit skip list so tracked inputs/scripts survive; `Rayweave.clean` stays the simple removal helper.
6. **Ruby-only query replacements** — scripts use `Document#dig`, raw `[]`, `Array#find/map/select/inject`, `Math.sqrt`, and Ruby format strings; `query` remains available for parity.
7. **External plotting** — Ruby macros use `Rayweave.plot` (Go `internal/graph/plot` + gg/gg-svg); `asphere-demo.rb --chart` is implemented without gnuplot. No Ruby sample needs `yq`, `gnuplot` or `mktemp`.
8. **Runtime checks** — `go-mrbc`/`go-mrbvm` support for keyword splats, `ensure`, `File.open(..., "a")`, `String#sub/scan`, `Float#nan?` and the format specifiers is exercised by the runtime tests and sample demos.

## Documentation and verification checklist

- [x] Add `samples/README.md` entries for the `*-demo.rb` scripts, `*-input.yaml` / `*-input.rb` inputs and generated-output lists.
- [x] Move `macro.md` from Design notes to the subcommand manuals section of `docs/README.md`.
- [x] Update `AGENTS.md` sample-script conventions (macro scripts, `*-demo.rb` / `*-input.rb`, external command policy).
- [x] Add the macro implementation files and test plan to the documentation map as code lands.

## Implementation checklist

- [x] Embedding spike: `go-mrbc` + `go-mrbvm` compile/execute, pure-Go and
      Windows/staticcheck gates, prelude load cost.
- [x] Prelude default Document: lazy top-level `document` /
      `Rayweave.document`, top-level `glass`/`config`, scoped `lens do ... end`
      builder, and independent multiple documents.
- [x] `cmd/rayweave/macro.go` + `internal/macro` host primitives and runner.
- [x] `.rb`/`.mrb` script loader: RITE magic/extension detection, `State.LoadBytecode`/`Run`, shared host setup, unsupported-version diagnostics.
- [x] CLI invocation decided: macro-option vs `ARGV` boundary, `-r/--require FILE` preloads for `.mrb`/`.rb`, no-script and `-` stdin accepting source or RITE bytecode, single main script (no sequential positional scripts); documented in `macro.md` §1 and `macro-design.md` §7.
- [x] Tests for `ARGV` containing flags/paths ending `.rb`/`.mrb`, multiple preloads, stdin source/bytecode with and without args (no-script and `-`), `$0`/`script_dir`, `-r -` error, and source/bytecode invocation parity.
- [x] Default standard libraries before prelude/user code: `JSON` (native), `YAML` (goyaml host module), `CSV` (Go host parser/writer + Ruby shim), and embedded `json.rb`/`yaml.rb`/`csv.rb` require shims.
- [x] Composite SourceFS (built-in shims first, script-local helpers restricted), `Options.Compiler` wiring, `Require` and `Load` capabilities.
- [x] CSV API/options/limits tests plus YAML order/error tests, DocumentError fields, glob/clean/require/preload/signal tests; CLI tests cover `.rb` and `.mrb`.
- [x] Prelude `Document`, lens builder, command methods, helpers v1.
- [x] `clispec` drift test and contract tests (in `internal/macro`); sample inputs and demos are verified separately below.
- [x] Pre-implementation review contracts decided and recorded in `docs/macro-review-notes.md` §3 and `docs/macro.md`.
- [x] Draft macro translations for all 18 sample shell scripts, now `samples/*-demo.rb`.
- [x] Pilot sample checks (`run-demo`, `optimize-demo`, `wavefront-demo`); all 18 demos execute and pass their gates.
- [x] Verify all 18 sample demos and remove all legacy `.bash` files.
- [x] Final docs/index updates and full gates (`go test ./...`,
      `staticcheck ./...`, Windows build/vet, macro/sample checks).