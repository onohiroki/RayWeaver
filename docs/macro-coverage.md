# Macro feature coverage, documentation map, and progress

Status: **progress document** for branch `feat/macro` (2026-12-19).
The embedded runtime, `rayweave macro` subcommand, host bridge, Ruby prelude,
default libraries, filesystem helpers, clispec conversion, and unit/CLI tests
are implemented. Remaining work is sample draft verification/parity and the
final documentation move; use this file to see which RayWeaver feature is owned
by which manual, how the macro specification covers it, and what still has to
be verified.

Related documents: [`macro-design.md`](macro-design.md) (execution model and
decisions), [`macro.md`](macro.md) (DSL specification).

## Status legend

- **Done** — written/verified in this branch.
- **Designed** — behavior is specified in `macro.md`; implementation not started.
- **Planned** — work item not yet started.
- **Deferred** — intentionally postponed (for example, external commands not
  supported by `go-mrbvm`).
- **Unchanged** — existing component not modified by this feature.
- **In progress** — partially implemented on `feat/macro`; remaining work is tracked in the checklists below.

## Current milestones

| Item | Status | Notes |
|---|---|---|
| Worktree and branch | Done | `/Volumes/sandisk1Data/worktree/macro`, branch `feat/macro` from `develop` |
| Execution model / subprocess rationale | Done | `docs/macro-design.md` |
| Ruby DSL specification | Done | `docs/macro.md` |
| Feature/documentation coverage matrix | Done | this file |
| Documentation index and agent map entries | Done | `docs/README.md`, `AGENTS.md` |
| Sample macro drafts (all 18 scripts) | In progress | all 18 untracked drafts in `samples.test.ruby/` execute successfully in a temp copy; `.bash` parity, `--clean`, and moving verified scripts to `samples/` remain |
| Macro CLI invocation rules | Done | `-r/--require` preloads; no-script / `-` stdin (source or RITE bytecode); single main script, arguments after `SCRIPT` are `ARGV`; `macro.md` §1 + `macro-design.md` §7 |
| Pre-implementation contract decisions | Done | `docs/macro-review-notes.md` §3 records all decided DSL, Document, command/Result, library, require/preload, and helper contracts |
| Default standard libraries (`JSON`, `YAML`, `CSV`) | Done | registered before prelude/user scripts; embedded require shims; CSV contract and option/error tests in `internal/macro` |
| `.mrb` bytecode script input | Done | direct RITE 04.00 load via go-mrbvm; same host setup as `.rb`; CLI tests for `.mrb`, RITE magic, stdin bytecode |
| Embedding spike (`go-mrbc` + `go-mrbvm`) | Done | go-mrbc v0.3.0 + go-mrbvm v0.3.1 embedded; `.rb`/`.mrb`/stdin, require shims, Windows build and staticcheck checked |
| `internal/macro` host runtime and `rayweave macro` | Done (core) | child runner, YAML/JSON/CSV host bridge, SourceFS, require shims, signal forwarding and child signal status tested; macro CLI/ARGV/stdin/preload and `--` parsing tested |
| Ruby prelude DSL v1 | Done (core) | `Document`/`Config`/`Surface`, builders/default metadata, command dispatch/Result/stderr, YAML/CSV/ENV, glob/clean, `import`, `clispec` keyword validation/rendering, contract and drift tests implemented |
| `clispec` drift test | Done | proves every clispec flag/alias/short/kind renders and unknown keywords fail before spawn |
| Pilot sample rewrites (3 scripts) | In progress | drafts in `samples.test.ruby/`: `run-demo`, `optimize-demo`, `wavefront-demo`; `run-demo` and `wavefront-demo` execute successfully, full `.bash` parity still pending |
| Remaining sample rewrites and `.bash` removal | In progress | all 18 drafts execute (including escape/optimize/glass/asphere and full demo chains); compare outputs/options against `.bash`, verify `--clean`, then move verified scripts to `samples/` and remove `.bash` files only after checks |
| Final documentation move and gates | Planned | promote macro manual out of Design notes when implemented; run full gates |

## RayWeaver feature → documentation → macro specification

The CLI/manual side lists every user-facing feature documented in
`docs/README.md`; the macro side names the `macro.md` section/API that covers
it. All macro rows are `Designed` until the host/DSL implementation lands.

| RayWeaver feature / command | Owning manual(s) | Macro API / specification (`macro.md`) | Status | Notes |
|---|---|---|---|---|
| Pipeline document format, `metadata`, write-back | `format.md` | §2, §3 `Document`; child CLI owns results/write-back | Designed | Macro never reimplements YAML semantics. |
| Default `JSON`, `YAML`, `CSV` libraries | `format.md`, `glass-catalog.md` | `macro.md` §2 default standard libraries; `JSON`/`YAML`/`CSV` registered before user script | Designed | Available without `require`; `require 'json'/'yaml'/'csv'` compatibility shims; YAML shares `Document` parser; CSV uses Go `encoding/csv` + Ruby shim. |
| CSV file/API compatibility | `query.md` (CSV output), `glass.md` (campaign reports) | `macro.md` §2 CSV; `CSV.parse/read/open/foreach/generate`, `CSV::Table`/`Row` | Designed | RayWeaver-only; supported options and `encoding/csv` limits documented; unsupported options raise errors. |
| Compiled `.mrb` script execution | _design only_ | `macro.md` §1/§2 source and bytecode scripts | Designed | `go-mrbc` compiles `require` as a runtime call; `rayweave macro script.mrb` loads RITE 04.00 directly; same default libraries and host API as `.rb`. |
| Glass catalog, AGF + inline model glasses | `glass-catalog.md` | §3.2 `Document#root` / `#[]=`; §3.4 implicit default Document and `glass` builder; §3.5 Symbol→String and hyphen-free lookup; CLI flags `glass_dir`, `glass_file` via kwargs | Designed | `:NBK7` resolves to catalog `N-BK7` through existing `glass.NormalizeName`/`Catalog.Lookup`; macro only converts Symbol to String. |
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
| `6elements-optimization-demo.bash` | `optimize`, `vignette`, `paraxial`, `chief`, `trace`, `plot`, `query`, gates, reports, cleanup | `6elements-optimization-demo.rb` | `Document`, command methods, `dig`, `gate`, `File`/`clean` | Draft |
| `asphere-demo.bash` | `asphere`, `chief`/`trace`/`plot`, `query`, `yq`, `gnuplot --chart`, cleanup | `asphere-demo.rb` | `Document` surface editing, `asphere`, `plot`, `clean` | Draft; `gnuplot --chart` branch Deferred |
| `asphere-optimize-demo.bash` | `optimize --exclude-param`, `chief`, `trace`, `plot`, `query`, reports/gates | `asphere-optimize-demo.rb` | `Document`, `optimize`, `chief`, `plot`, `gate` | Draft |
| `escape-demo.bash` | `escape`, `escape extract`, `psf`, `plot`, `graph element-powers`, `list global`, JSONL `query`, long run, cleanup | `escape-demo.rb` | `escape`, `escape(:extract)`, `psf`, `graph`, `list`, `jsonl`, `File`/`clean` | Planned; verify `rwrun` stop forwarding |
| `ghost-demo.bash` | `chief --clear-aperture --preserve-rays`, `trace`, `query`, `plot` | `ghost-demo.rb` | `Document`, `chief`, `trace`, `plot`, `dig`, `File` | Draft |
| `glass-attraction-demo.bash` | `optimize` (base/attraction), `glass rank --merit-cost`, `list glass`/`optimization`, `chief`/`trace`/`plot`, `query` | `glass-attraction-demo.rb` | `Document`, `optimize`, `glass(:rank)`, `list`, `graph`, `jsonl` | Draft |
| `glass-color-demo.bash` | `optimize --glass-variables --power-solve`, `paraxial`, `query`, cleanup | `glass-color-demo.rb` | `Document`, `optimize`, `paraxial`, `dig`, `clean` | Draft |
| `glass-optimize-demo.bash` | `optimize` merit schedule, `chief`/`trace`/`plot`, `paraxial`, `query`, role gates/reports | `glass-optimize-demo.rb` | `Document`, `optimize`, `chief`, `plot`, `gate`, report | Draft |
| `multi-config-zoom-demo.bash` | Multi-config `optimize`, `chief`/`trace`/`plot`, `paraxial`, `query`, per-config gates | `multi-config-zoom-demo.rb` | `Document`, config wrappers, `optimize`, `plot`, `gate` | Draft |
| `optimize-demo.bash` | Two `optimize` runs, `vignette`, `chief`/`trace`/`plot`, JSONL breakdown `query --expr`, gate, trap report, cleanup | `optimize-demo.rb` | `Document`, `optimize`, `vignette`, `jsonl`, `gate`, `ensure`, report, `clean` | Draft |
| `polychromatic-demo.bash` | `paraxial`/`chief` wavelength sets, `psf` wavelength/focus options, `focus mtf`, `optimize`, cleanup | `polychromatic-demo.rb` | `Document`, `paraxial`, `chief`, `psf`, `focus`, `optimize`, `clean` | Draft |
| `psf-mtf-demo.bash` | `psf --yaml`, `graph psf`/`graph mtf`, `query`, reports, cleanup | `psf-mtf-demo.rb` | `psf`, `graph`, `dig`, `File`/`clean` | Draft |
| `run-demo.bash` | `chief`, `trace`, `plot`, `paraxial`, `tmm`, `graph spot/transverse/longitudinal`, `query` | `run-demo.rb` | `Document`, command chains, `graph`, `tmm`, `dig` | Draft (pilot) |
| `scale-demo.bash` | `scale`, `chief`, `trace`, `plot`, `paraxial`, `query` | `scale-demo.rb` | `Document`, `scale`, `paraxial`, `plot`, `dig` | Draft |
| `schmidt-demo.bash` | Folded-Schmidt `chief`/`paraxial`/`trace`/`plot`, `query`, `mktemp` | `schmidt-demo.rb` | `Document`, command chains, in-memory intermediate replaces `mktemp`, `File`/`clean` | Draft |
| `simple-zoom-demo.bash` | Multi-config `optimize`, `chief --all-configs`, `trace`, `plot --multi-config`, `paraxial`, `query`, gates | `simple-zoom-demo.rb` | `Document`, `optimize`, `chief`, `trace`, `plot`, `gate` | Draft |
| `vignette-demo.bash` | `chief`, `trace`, `plot`, `vignette`, `chief --marginal-rays`, `query` | `vignette-demo.rb` | `Document`, `chief`, `vignette`, `plot`, `dig` | Draft |
| `wavefront-demo.bash` | `wavefront --best-focus`, `graph opd`/`opd-map`, `yq --defocus`, defocus variants, cleanup | `wavefront-demo.rb` | `Document` defocus edit (replaces `yq`), `wavefront`, `graph`, `clean` | Draft (pilot) |


## Findings from the macro drafts

All 18 shell scripts have a draft counterpart `samples/<stem>.rb` beside the
unchanged `.bash` files (not committed yet). They are Ruby syntax-checked
(`ruby -c`) but are not runnable until the macro runtime exists. The drafts
show what is already expressible and what needs attention.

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

### Draft findings and follow-ups

1. **`focus mtf` selector** — `polychromatic-demo` needs `focus mtf`;
   `docs/macro.md` §4.2 now documents `doc.focus(:mtf, **opts)` and the
   coverage table records it. Verify the command/sub-action table covers every
   CLI sub-action in the implementation.
2. **stderr capture for pipeline methods** — `glass-attraction-demo` and
   `glass-optimize-demo` need optimize's stderr (`Before:`/`After:` merit
   lines) and standalone stderr files. The drafts use
   `doc.run(:optimize, ...).document` plus `.stderr`; high-level
   `doc.optimize` still forwards stderr live but returns only the Document.
   Decide whether to add an optional capture/Result-returning mode to pipeline
   methods or document `run` as the stderr-capture pattern.
3. **Pass-through terminal outputs** — `plot -o` and `graph -o` emit pipeline
   YAML on stdout. Drafts call `.document` on their `Result` (`run-demo`,
   `asphere-demo` uses a Document directly for the working chain). Confirm
   `Result#document` is implemented for these commands and documented in the
   `plot`/`graph` coverage rows.
4. **`list global` as a Document** — `escape-demo` parses
   `res.list(:global, format: :yaml).document` to read `best_index`,
   `minima[].merit/element_powers/variables` without dozens of query calls.
   Verify `list` accepts `:global` as a target and `Result#document` handles
   its YAML output.
5. **Cleanup exclusions** — `asphere-demo --clean` must delete
   `asphere-demo-*` except tracked inputs/scripts; `Rayweave.clean` currently
   has no exclude option, so the draft uses `Rayweave.glob` +
   `File.delete` with an explicit skip list. Consider `clean(..., except:)`
   or keep the documented manual pattern.
6. **Ruby-only query replacements** — scripts that used `query --stdev`,
   `--product`, filters, `--expr`, `--gate`, `--len`, `--count`, and
   `--csv` are rewritten with `Document#dig`, raw `[]`, `Array#find/map/`
   `select/inject`, `Math.sqrt`, and Ruby format strings. The implementation
   must cover these Ruby helpers and nested `Document#dig` paths; `query`
   remains available for parity.
7. **Deferred external command** — `gnuplot` charts in
   `asphere-demo --chart` have no shell-execution path. The draft parses
   `--chart`, skips the chart generation with the documented message, and
   preserves the core rank/validate/apply/spot/gate workflow. No sample needs
   `yq` or `mktemp` anymore.
8. **Runtime-only checks** — drafts rely on `go-mrbc`/`go-mrbvm` supporting
   keyword splats (`**opts`), `ensure`, `File.open(..., "a")`,
   `String#sub/scan`, `Float#nan?`, and the `format` specifiers used in
   report tables; these are syntactically valid Ruby but must be validated by
   the embedding spike and parity runs.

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

- [x] Embedding spike: `go-mrbc` + `go-mrbvm` compile/execute, pure-Go and
      Windows/staticcheck gates, prelude load cost.
- [ ] Prelude default Document: lazy top-level `document` /
      `Rayweave.document`, top-level `glass`/`config`, scoped `lens do ... end`
      builder, and independent multiple documents.
- [x] `cmd/rayweave/macro.go` + `internal/macro` host primitives and runner.
- [x] `.rb`/`.mrb` script loader: RITE magic/extension detection, `State.LoadBytecode`/`Run`, shared host setup, unsupported-version diagnostics.
- [x] CLI invocation decided: macro-option vs `ARGV` boundary, `-r/--require FILE` preloads for `.mrb`/`.rb`, no-script and `-` stdin accepting source or RITE bytecode, single main script (no sequential positional scripts); documented in `macro.md` §1 and `macro-design.md` §7.
- [x] Tests for `ARGV` containing flags/paths ending `.rb`/`.mrb`, multiple preloads, stdin source/bytecode with and without args (no-script and `-`), `$0`/`script_dir`, `-r -` error, and source/bytecode invocation parity.
- [x] Default standard libraries before prelude/user code: `JSON` (native), `YAML` (goyaml host module), `CSV` (Go host parser/writer + Ruby shim), and embedded `json.rb`/`yaml.rb`/`csv.rb` require shims.
- [x] Composite SourceFS (built-in shims first, script-local helpers restricted), `Options.Compiler` wiring, `Require` capability.
- [x] CSV API/options/limits tests plus YAML order/error tests, DocumentError fields, glob/clean/require/preload/signal tests; CLI tests cover `.rb` and `.mrb`.
- [x] Prelude `Document`, lens builder, command methods, helpers v1.
- [x] `clispec` drift test and contract tests (in `internal/macro`); remaining sample parity stays below.
- [x] Pre-implementation review contracts decided and recorded in `docs/macro-review-notes.md` §3 and `docs/macro.md`.
- [x] Draft macro translations for all 18 sample shell scripts (Ruby syntax-checked; execution/parity pending).
- [ ] Pilot sample parity checks (`.rb` vs `.bash`) once the runtime works.
- [ ] Verify all 18 sample drafts, then remove the verified `.bash` files.
- [ ] Final docs/index updates and full gates (`go test ./...`,
      `staticcheck ./...`, Windows build/vet, macro/sample checks).