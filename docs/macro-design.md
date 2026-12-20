# Ruby macro language — execution model and design decisions

Status: design note for branch `feat/macro` (2026-12-18, updated 2026-12-19).
This records the decisions taken before macro code and the execution model; the
implementation and sample migration are complete. The macro language itself is
specified in [`macro.md`](macro.md); the feature/documentation/progress
correspondence is in [`macro-coverage.md`](macro-coverage.md).

## 1. Goal and constraints

RayWeaver should gain a **Ruby internal DSL as a macro language** for optical
workflows:

- run every `rayweave` CLI subcommand from a macro;
- read, create, and edit pipeline documents (YAML documents) in Ruby;
- rewrite the shell demo scripts in `samples/` as macros.

The runtime is fixed by the project direction: Ruby source is compiled with
[`go-mrbc`](https://github.com/onohiroki/go-mrbc) to RITE bytecode and executed
by [`go-mrbvm`](https://github.com/onohiroki/go-mrbvm). Both are pure Go, so the
`CGO_ENABLED=0` and Windows build properties of the repository stay intact.

Arbitrary external command execution is **not** available in the VM
(`go-mrbvm` has no `system`, backtick, `popen`, or process-spawn primitive). Any
shell feature that needs an external command is therefore deferred unless the
VM/compiler stack gains support for it. Replacing such a command with a DSL
feature is in scope; invoking a shell command from a macro is not.

## 2. Decisions

| Decision | Choice | Rationale |
|---|---|---|
| CLI integration | Add a `rayweave macro [-r FILE ...] [--] [SCRIPT [ARGV...]]` subcommand | One binary, one help/index entry, and the macro runtime can resolve its own executable for command calls. |
| RayWeaver execution | Run `rayweave` as a **child process** with stdin/stdout YAML and per-call arguments | Keeps the existing CLI as the single behavioral contract; avoids the process-global refactor described in §3; gives full CLI coverage without duplicating YAML semantics. |
| DSL location | An embedded Ruby prelude loaded into the VM before the user script | Keeps the Go host surface small; the document, builder, command and error APIs can evolve as ordinary Ruby. |
| Default standard libraries | `JSON`, `YAML`, `CSV` registered before every user script; embedded `require` compatibility shims | Default availability without `require` while `require`-style scripts still run. JSON uses go-mrbvm's native module, YAML reuses the RayWeaver host parser, and CSV uses Go `encoding/csv` plus a Ruby shim. |
| Script input | `.rb` source, `.mrb` RITE 04.00 bytecode, or stdin (source or RITE bytecode); no positional script reads stdin like `gomruby` | `go-mrbc` compiles source and `require` calls normally; `go-mrbvm` loads precompiled `.mrb` directly with the same host setup; stdin bytes are selected by the `RITE` magic. |
| Macros and arguments | Macro options only before `SCRIPT`; everything after `SCRIPT` is `ARGV`; `-r FILE`/`--require FILE` preloads libraries in order; `-` explicitly reads stdin with following tokens as `ARGV`; multiple positional scripts are not executed sequentially | Mirrors Ruby/`gomruby` conventions, avoids ambiguity between library paths, script args and flags, and supports multi-`.mrb` main+library macros. |
| External commands | No generic shell execution from macros | Not supported by `go-mrbvm`; defer rather than build a second command-execution policy. `yq` is replaced by document editing; `gnuplot` charts remain deferred. |
| Sample migration | Rename lens data to `samples/*-input.yaml` with concise `*-input.rb` DSL versions; convert all 18 demos to `samples/*-demo.rb`, verify and remove the 17 non-chart `.bash` scripts (keep `asphere-demo.bash` for gnuplot `--chart` only) | Matches the unified sample naming rule and keeps the gnuplot branch available where it is supported. |
| Implementation order | Documents first, then code | This branch started with the execution model, DSL specification, and feature/progress matrix; the embedding spike, host runtime, `rayweave macro` subcommand, and initial prelude are now implemented (see `macro-coverage.md`). |

## 3. Why RayWeaver commands run as child processes

### 3.1 The CLI is already the stable contract

`rayweave` commands read optional YAML from stdin and write YAML (or a
terminal output/file) to stdout, with diagnostics and verbose progress on
stderr. Flags are described by `internal/clispec`, and every pipeline command
appends results and writes back effective settings according to the rules in
the manuals.

The macro language needs to cover **all** of that behavior. Calling the same
binary with the same argv and stdin gives it by construction:

- identical flag parsing, defaults, write-back and metadata (`metadata.tool.command`);
- identical YAML output and result sections;
- identical long-run behavior (`--log`, `--save`, `--stream`, `rwrun` stop files);
- no second implementation of any command in the macro layer.

The child process is the boundary between two concerns: the **RayWeaver engine**
(compute, document semantics, output contracts) and the **macro runtime**
(script execution, document editing, orchestration, reporting).

### 3.2 What in-process execution would require

The current CLI was written for one invocation per process. None of that is a
problem for a subprocess, but in-process reuse would require a large refactor
across `cmd/rayweave`:

1. **Package and return values.** Command implementations live in
   `package main` and return nothing (`runChief(data []byte)`, etc.). They write
   results directly to stdout and terminate the process on error. They cannot be
   imported or called by a library API without moving them to an importable
   package and changing every command signature to accept per-call arguments and
   return results/errors.
2. **Process exits as control flow.** `errExitf` (hundreds of call sites) and
   direct `os.Exit` calls end the process on invalid flags, bad input, and
   intended gate exits (`query --gate`, `plot`, `seed`/`glass` usage exits).
   In-process calls must convert all of these to returned status codes/errors;
   one missed path terminates the macro VM and loses cleanup/reporting.
3. **`os.Args` and `flag.ExitOnError`.** Commands re-parse `os.Args[2:]` in their
   own bodies and use flag sets that exit on parse errors. Every command needs an
   explicit argument slice and `ContinueOnError`-style error returns.
4. **Package-level mutable state.** Flag values were passed from `main` through
   package variables (`optEscape*`, `optPSO*`, `optOptimize*`, ...), alongside
   `currentCmd`, `errLogWriter`, `stderrJSONL`, warning sink routing, device
   state and warning-suppression maps. Reusing one process for several commands
   requires all state to become per-invocation and reset on every call.
5. **Streams wired to process globals.** Helpers write directly to `os.Stdout` /
   `os.Stderr`; `readStdin` uses `os.Stdin.Stat/ReadAll`. Capturing command output
   for a `Document` requires passing explicit writers/input through every command
   and helper. Swapping `os.Stdout` around a call is not safe: it is process
   global and conflicts with worker goroutines and libraries that write progress.
6. **Runtime-global side effects.** `optimize` and related commands change GC
   settings, memory limits, CPU/memory/goroutine profiles, and drain stderr from
   worker goroutines. Long runs also interact with signal handling and stop-file
   polling. In-process reuse needs per-call contexts, cancellation, and
   restoration of runtime settings; process isolation gets all of this for free.
7. **Regression risk.** The CLI's output, error text, metadata, write-back, exit
   codes and signal behavior are all observable contracts. A full in-process
   refactor must preserve them while also introducing the macro feature; doing
   both at once makes failures hard to attribute.

A partial in-process implementation (for example only "fast" commands) would
create two execution paths and two contracts that can drift apart. If
in-process execution is ever wanted, it should be a dedicated `internal/cliapp`
extraction with its own tests and performance target, not a prerequisite for
the macro language.

### 3.3 Costs of the child-process choice

- **Startup latency** per command. Heavy analyses dominate runtime; lightweight
  work such as value extraction from a result document is performed in Ruby on
  the in-memory `Document` instead of an extra `query` process. A spike should
  still measure the typical startup cost and confirm it is acceptable for the
  sample scripts.
- **Binary resolution.** The macro runtime must invoke the same `rayweave`
  executable that is running the macro (`os.Executable()`), with an explicit
  `RAYWEAVE` override for tests/packaging.
- **Signal propagation.** When a macro is launched under `rwrun`, the macro
  process receives the stop signal and must forward it to the active child so
  the CLI's two-stage stop still works. On Windows the child inherits the stop
  file environment (`RAYWEAVE_STOP_FILE`) from the macro.
- **Process isolation hides crashes.** A child crash is reported as a failed
  `CommandError` rather than taking down the VM; that is desirable for reports
  and cleanup, and the error includes status/stderr.

### 3.4 Keeping the door open for in-process later

The macro host will depend on a small runner interface rather than a concrete
process function:

```go
type Runner interface {
    Run(ctx context.Context, argv []string, stdin []byte) (Result, error)
}
```

The initial (and only planned for this feature) implementation is the child
process runner. If a future `internal/cliapp` extraction makes in-process calls
worthwhile, a second implementation can replace it without changing the Ruby
DSL. Criteria for considering that later: measured startup overhead matters for
real scripts, another consumer needs an in-process API (library use, MCP, tests),
and a dedicated refactor/regression-test budget exists.

## 4. Runtime architecture

```text
Ruby source (script.rb)        RITE bytecode (script.mrb)
        │ go-mrbc compile              │
        └──────────────┬───────────────┘
                       ▼
   go-mrbvm + default libraries (JSON / YAML / CSV)
             + embedded prelude (DSL classes)
                       │
                       ▼
        host primitives in internal/macro (Go)
                       │  exec argv, stdin bytes, working dir, env
                       ▼
 rayweave child process ── stdout (YAML/text) / stderr / exit code
                       │
                       ▼
        Document / Result returned to Ruby
```

### 4.1 CLI layer

- `cmd/rayweave/macro.go` implements `rayweave macro`.
- `main` dispatches to it before any pipeline stdin read: a macro consumes its
  script file (or, with no `SCRIPT`/`SCRIPT` = `-`, stdin as the program) and
  `ARGV`; pipeline YAML inputs for commands come from `Document`s, not the
  macro's stdin.
- The script path is the first non-option argument; everything after it is
  passed to `ARGV` unchanged (including `--clean` and script-specific flags).
- `--help` before the script path prints the macro usage; `--` separates macro
  options from a script path that starts with `-`.

### 4.2 Host layer (`internal/macro`)

- Executes both `.rb` source and `.mrb` RITE 04.00 bytecode on a `go-mrbvm`
  `State`. Source (including the embedded prelude) is compiled with `go-mrbc`;
  bytecode is detected by `.mrb` extension or `RITE` magic and loaded directly
  with `State.LoadBytecode`/`State.Run`. The prelude owns a lazily created
  default `Document` exposed as `document`, so top-level lens-building calls
  (`glass`, `config`) and the scoped `lens do ... end` builder work without an
  explicit `Rayweave.lens do ... end` wrapper.
- Initialization order before the user script: Go host primitives, default
  standard libraries, RayWeaver prelude, then the script. Default libraries
  are registered so `require` is not needed:
  - `JSON`: go-mrbvm's native JSON module (no change needed);
  - `YAML`: a host module backed by `gopkg.in/yaml.v3`, sharing the `Document`
    parser/dumper;
  - `CSV`: RayWeaver-only implementation using Go `encoding/csv` host
    primitives plus an embedded Ruby `CSV` shim (supported API/options and
    `encoding/csv` limits are documented in `macro.md`).
- RayWeaver provides embedded `json.rb`, `yaml.rb`, and `csv.rb` compatibility
  shims so `require` of those names succeeds even though the modules are
  already registered. A composite SourceFS resolves built-in shims
  deterministically ahead of host files and limits user helper files to the
  script directory; `Options.Compiler` is wired to `mrbc.Compile` so `.rb`
  shims/helpers can be compiled on demand, while `.mrb` helpers load directly.
  No `go-mrbvm`/`go-mrbc` changes are needed for CSV, YAML, or shims.
- Sets `ARGV`, `$0`, and exposes the script path/directory.
- Exposes minimal host primitives to the prelude:
  - run a `rayweave` command with argv and optional stdin string, returning
    stdout, stderr and exit status;
  - parse/serialize YAML documents and install the default `YAML` module;
  - Go `encoding/csv` parse/generate primitives for the default `CSV` module;
  - filesystem helpers the VM lacks (for example glob/mkdir/rename);
  - generic 2D plot building/rendering for `Rayweave.plot` (via
    `internal/graph/plot` and `internal/graph/ggrender`);
  - the `clispec` command/flag metadata used to validate keyword arguments;
  - explicit exit and runtime error reporting.
- Capability policy: allow `IO`, `FileRead`, `FileWrite`, `Require`, and
  `Load`; deny `Network` and `Process`. `Require` serves the embedded
  compatibility shims and script-local helper files; `Load` permits explicit
  `load` calls under the same composite SourceFS restriction to the script
  directory, and neither grants arbitrary filesystem reach or shell execution.
  A `.mrb` script is not self-contained for RayWeaver libraries: running the
  same bytecode under plain `gomruby`/`mruby` will not have the host API or
  default libraries.
- The prelude is compiled at startup initially. If the measured cost is
  significant, it can be shipped as precompiled RITE bytecode embedded with
  `go:embed`; this is an implementation detail behind the same API.
- stdout discipline: by default the macro's stdout belongs to the default
  `Document`: Ruby `puts` / `print` / `p` / `$stdout` are routed to stderr, and
  on normal completion the used default Document is written to stdout.
  `Rayweave.suppress_document_output!` switches off that automatic output and
  routes Ruby stdout to the real stdout for report/demo scripts. A child
  command's stdout is captured (YAML to `Document`, text to `Result`), never
  forwarded raw. The child's stderr is forwarded live to the macro's stderr
  (progress/verbose JSONL/warnings) and also retained for error reporting.

### 4.3 Command runner

- Uses `os/exec` without a shell: argv is an array, so there is no quoting or
  injection layer.
- Inherits the working directory and environment; passes the serialized
  `Document` (or raw string/empty stdin) on stdin.
- Captures stdout, tees/captures stderr, and returns exit status. A non-zero
  status raises a structured Ruby exception by default (`check: false` returns
  the `Result` for inspection, e.g. boolean-style commands).
- Resolves the executable from `RAYWEAVE` (if set for tests/packaging), otherwise
  `os.Executable()`; it never searches `$PATH` for a possibly older binary.
- On Unix, SIGINT/SIGTERM received by the macro is forwarded to the active
  child; the macro waits for the child to finish its normal graceful/stop
  handling. On Windows the child inherits `RAYWEAVE_STOP_FILE` from the run.

## 5. Implementation plan (completed)

1. **Spike / dependency check.** Add `go-mrbc` and `go-mrbvm`; compile/execute a
   trivial `.rb` script and load the same script as `.mrb` via
   `State.LoadBytecode`/`Run`; verify `require` with SourceFS/LoadPaths and
   injected compiler; verify Windows build/vet and `staticcheck`; measure
   prelude/default-library load and process start cost; confirm the Ruby subset
   needed by the prelude and CSV/YAML shims.
2. **Host runtime and `rayweave macro`.** Add `internal/macro` primitives,
   `.rb`/`.mrb` script loader, default `JSON`/`YAML`/`CSV` registration and
   require shims, composite SourceFS, command runner, signal forwarding,
   YAML/CSV/file helpers, capability policy, error/exit handling, help and
   documentation wiring.
3. **Prelude DSL v1.** Document model and editing, lens builder, clispec-driven
   command methods, raw runner fallback, results/errors, JSONL/gate/cleanup
   helpers, and a drift test proving every `clispec` flag is reachable.
4. **Pilot sample rewrites.** Convert representative scripts (plain pipeline:
   `run-demo`; long optimization/report: `optimize-demo`; document edit and
   option parsing: `wavefront-demo`) to `.rb`; compare outputs to `.bash`
   modulo timestamps/metadata/command paths; fix DSL gaps.
5. **Sample migration.** All 18 demos are `samples/*-demo.rb` with
   `samples/*-input.yaml` / `*-input.rb` data; the 17 non-chart `.bash`
   scripts are removed. Only the legacy `asphere-demo.bash` remains for the
   gnuplot `--chart` diagnostics, documented in `samples/README.md`.
6. **Documentation and gates.** Move/link the macro manuals in `docs/README.md`
   and `AGENTS.md`; run `go test ./...`, `staticcheck ./...`, Windows build/vet,
   sample `--clean` checks and targeted run checks.

The per-feature and per-script progress is tracked in
[`macro-coverage.md`](macro-coverage.md).

## 6. Spike validation items (resolved)

The following items were validated during implementation and are kept as a
record of the embedding checks:

- `go-mrbc` supports the Ruby syntax used by the prelude (keyword splats,
  blocks, `instance_eval` builder style, exception classes), and `go-mrbvm`
  needs only the host helpers implemented in `internal/macro`.
- Prelude and require-shim compile cost is acceptable; `.mrb` embedding remains
  optional and is not required.
- Default standard libraries are present before prelude/user code for both
  `.rb` and `.mrb`; `require` shims succeed and repeated require returns false.
- Composite SourceFS precedence is covered by tests: built-in shims first,
  script-local helpers restricted to the script directory, no cwd shadowing.
- `encoding/csv` option/limit mapping and CRuby-compatible CSV tests (parse,
  generate, headers/Table/Row, file open/read/foreach, error cases) are covered.
- `.mrb` RITE 04.00 compatibility diagnostics and source/bytecode parity are
  covered by tests.
- `File`/directory helper gaps and host primitives are implemented and tested.
- Signal forwarding and stop-file behavior for a macro launched under `rwrun`
  are implemented; Unix signal forwarding/status is tested, and Windows
  inherits `RAYWEAVE_STOP_FILE`.
- `clispec` coverage of every CLI flag and positional form is enforced by the
  drift test; raw `run`/`cli` covers anything not represented in `clispec`.
- Long/streaming commands buffer the final YAML in the runner and
  live-forward stderr without changing CLI behavior.
## 7. CLI invocation decisions and draft follow-ups

Status: the CLI invocation decisions in §7.2 were adopted on 2026-12-19 and
are normative in [`macro.md`](macro.md) §1. The draft follow-ups in §7.1 were
resolved by the implementation (see [`macro-coverage.md`](macro-coverage.md)).

### 7.1 Draft findings (persisted)

The 18 demo macros (`samples/*-demo.rb`) and their 24 `samples/*-input.yaml` /
`samples/*-input.rb` lens-data pairs are recorded in
[`macro-coverage.md`](macro-coverage.md#findings-from-the-macro-drafts). The
main draft follow-ups were resolved as follows:

- `focus(:mtf, **opts)` is in the documented selector set (`macro.md` §4.2);
- pipeline methods expose child stderr through `doc.run(:optimize, ...).stderr`
  plus `.document` (used by `glass-attraction-demo`/`glass-optimize-demo`);
- `Result#document` covers pass-through `plot -o` / `graph -o` output and
  `list(:global, format: :yaml).document`;
- `asphere-demo` uses the `glob` + `File.delete` skip-list pattern to preserve
  tracked inputs; `Rayweave.clean` remains the simple removal helper;
- the Ruby helpers used to replace `query` (`Document#dig`, nested raw `[]`,
  `String#sub/scan`, `Float#nan?`, keyword splats, `ensure`, append files) are
  covered in the embedding spike;
- `gnuplot` charts remain only in the legacy `asphere-demo.bash --chart`;
  `asphere-demo.rb` rejects `--chart`. All other sample shell dependencies
  (`yq`, `mktemp`, `awk`, `bc`, `sed`, `grep`, `tee`, `rm`) are replaced by
  macro features.

### 7.2 Adopted CLI invocation rules

| Issue | Decision |
|---|---|
| Grammar | `rayweave macro [MACRO-OPTIONS] [--] [SCRIPT [ARGV...]]`; macro options are parsed only until the first positional token (or `--`), and everything after `SCRIPT` becomes `ARGV` verbatim |
| Macro options | `-h`/`--help`; repeatable `-r FILE` / `--require FILE`; `--` ends option parsing |
| Program source | `SCRIPT` path, or stdin when `SCRIPT` is omitted (like `gomruby`) or `SCRIPT = -`; a file is bytecode when its extension is `.mrb` or its contents start with `RITE`, otherwise Ruby source; stdin is bytecode when its bytes start with `RITE`, otherwise Ruby source |
| stdin arguments | No positional `SCRIPT` reads stdin with empty `ARGV`; `SCRIPT = -` reads stdin and passes all following tokens to `ARGV` |
| Multiple `.mrb` files | Main script plus repeatable `-r FILE` / `--require FILE` preloads (each `.rb` source or `.mrb`/RITE bytecode), executed in order before `SCRIPT` in the same VM; several positional files are never executed sequentially — the first is `SCRIPT`, the rest are `ARGV` |
| Preload rules | `-r` is recognized only before `SCRIPT`; `-r -` and missing arguments are errors; preloads share standard libraries, prelude, default `Document`, globals/constants and `ARGV` with the main script; `$0`/`script_path` identify the main script; bytecode must target RITE 04.00 / mruby 4.1.1 and errors name the offending path |
| stdin consumption | When the program comes from stdin, stdin cannot also carry pipeline YAML for documents; `Document.load_file`/`parse`/`import` are used. With a file script the launcher leaves stdin untouched |
| Script metadata | `Rayweave.script_path` and `$0` are `SCRIPT` (or `-` for stdin); `Rayweave.script_dir` is the script file's directory, or the caller's cwd for stdin; working directory/env are inherited |

### 7.3 Argument-handling examples

| Invocation | Behavior |
|---|---|
| `rayweave macro script.rb --clean --lens foo.yaml` | SCRIPT = `script.rb`; ARGV = `["--clean", "--lens", "foo.yaml"]` |
| `rayweave macro -- -leading-name.rb arg` | SCRIPT = `-leading-name.rb`; ARGV = `["arg"]` |
| `rayweave macro main.mrb data.mrb` | SCRIPT = `main.mrb`; ARGV = `["data.mrb"]` (does not execute `data.mrb`) |
| `rayweave macro -r lib1.mrb --require helpers.rb main.mrb --clean` | preload `lib1.mrb` and `helpers.rb` in order, then run `main.mrb` with ARGV = `["--clean"]` |
| `rayweave macro < script.rb` | SCRIPT = stdin source; ARGV = `[]` |
| `rayweave macro < script.mrb` | SCRIPT = stdin RITE bytecode; ARGV = `[]` |
| `rayweave macro - --clean < script.rb` | SCRIPT = stdin source; ARGV = `["--clean"]` |
| `rayweave macro - --clean < script.mrb` | SCRIPT = stdin RITE bytecode; ARGV = `["--clean"]` |
| `rayweave macro script.rb --help` | run `script.rb` with ARGV = `["--help"]` (macro help only before `SCRIPT`) |
| `rayweave macro -- --help` | `--help` is a script path, not macro help |

These rules need implementation tests for source and bytecode scripts, stdin
source and stdin bytecode, no-script vs `-` stdin, multiple preloads, `$0` /
`script_dir`, and argument tokens that look like files or options.
