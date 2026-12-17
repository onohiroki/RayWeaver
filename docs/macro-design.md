# Ruby macro language — execution model and design decisions

Status: design note for branch `feat/macro` (2026-12-18). This records the
decisions taken before any macro code exists. The macro language itself is
specified in [`macro.md`](macro.md); the feature/documentation/progress
correspondence is in [`macro-coverage.md`](macro-coverage.md).

## 1. Goal and constraints

RayWeaver should gain a **Ruby internal DSL as a macro language** for optical
workflows:

- run every `rayweave` CLI subcommand from a macro;
- read, create, and edit lens documents (YAML pipeline documents) in Ruby;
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
| CLI integration | Add a `rayweave macro SCRIPT.rb [args...]` subcommand | One binary, one help/index entry, and the macro runtime can resolve its own executable for command calls. |
| RayWeaver execution | Run `rayweave` as a **child process** with stdin/stdout YAML and per-call arguments | Keeps the existing CLI as the single behavioral contract; avoids the process-global refactor described in §3; gives full CLI coverage without duplicating YAML semantics. |
| DSL location | An embedded Ruby prelude loaded into the VM before the user script | Keeps the Go host surface small; the document, builder, command and error APIs can evolve as ordinary Ruby. |
| External commands | No generic shell execution from macros | Not supported by `go-mrbvm`; defer rather than build a second command-execution policy. `yq` is replaced by document editing; `gnuplot` charts remain deferred. |
| Sample migration | Add `.rb` beside each `.bash`, verify parity and `--clean`, then remove the `.bash` | Allows incremental conversion without losing the working baseline. |
| Implementation order | Documents first, then code | This branch starts with the execution model, DSL specification, and feature/progress matrix. No Go code is implemented yet. |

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
Ruby script (script.rb + ARGV)
        │  go-mrbc compile
        ▼
   RITE 04.00 bytecode
        │  go-mrbvm + embedded prelude (DSL classes)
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
- `main` dispatches to it before stdin is read: a macro consumes its script
  file and `ARGV`, not pipeline YAML on stdin.
- The script path is the first non-option argument; everything after it is
  passed to `ARGV` unchanged (including `--clean` and script-specific flags).
- `--help` before the script path prints the macro usage; `--` separates macro
  options from a script path that starts with `-`.

### 4.2 Host layer (`internal/macro`)

- Compiles the embedded prelude and the user script with `go-mrbc`; executes on
  a `go-mrbvm` `State`. The prelude owns a lazily created default `Document` so
  top-level lens-building calls (`glass`, `config`, `lens`) work without an
  explicit `Rayweave.lens do ... end` wrapper.
- Sets `ARGV`, `$0`, and exposes the script path/directory.
- Exposes minimal host primitives to the prelude:
  - run a `rayweave` command with argv and optional stdin string, returning
    stdout, stderr and exit status;
  - parse/serialize YAML documents;
  - filesystem helpers the VM lacks (for example glob/mkdir/rename);
  - the `clispec` command/flag metadata used to validate keyword arguments;
  - explicit exit and runtime error reporting.
- Capability policy: allow `IO`, `FileRead`, `FileWrite`; deny `Network` and
  `Process`. Script-local `require_relative`/`load` support (with load paths
  restricted to the script directory) is a planned capability to validate in
  the embedding spike; it does not grant arbitrary filesystem reach or shell
  execution.
- The prelude is compiled at startup initially. If the measured cost is
  significant, it can be shipped as precompiled RITE bytecode embedded with
  `go:embed`; this is an implementation detail behind the same API.
- stdout discipline: the macro's stdout belongs to the Ruby script. A child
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

## 5. Implementation plan

1. **Spike / dependency check.** Add `go-mrbc` and `go-mrbvm`; compile/execute a
   trivial script; verify Windows build/vet and `staticcheck`; measure prelude
   load and process start cost; confirm the Ruby subset needed by the prelude.
2. **Host runtime and `rayweave macro`.** Add `internal/macro` primitives,
   command runner, signal forwarding, YAML/file helpers, capability policy,
   error/exit handling, help and documentation wiring.
3. **Prelude DSL v1.** Document model and editing, lens builder, clispec-driven
   command methods, raw runner fallback, results/errors, JSONL/gate/cleanup
   helpers, and a drift test proving every `clispec` flag is reachable.
4. **Pilot sample rewrites.** Convert representative scripts (plain pipeline:
   `run-demo`; long optimization/report: `optimize-demo`; document edit and
   option parsing: `wavefront-demo`) to `.rb`; compare outputs to `.bash`
   modulo timestamps/metadata/command paths; fix DSL gaps.
5. **Remaining sample rewrites.** Convert all 18 scripts and remove `.bash`
   only after its `.rb` replacement is verified; update `samples/README.md`.
   `asphere-demo --chart` keeps the deferred `gnuplot` branch documented.
6. **Documentation and gates.** Move/link the macro manuals in `docs/README.md`
   and `AGENTS.md`; run `go test ./...`, `staticcheck ./...`, Windows build/vet,
   sample `--clean` checks and targeted run checks.

The per-feature and per-script progress is tracked in
[`macro-coverage.md`](macro-coverage.md).

## 6. Open items to validate in the spike

- `go-mrbc` support for the exact Ruby syntax used by the prelude (keyword
  splats, blocks, `instance_eval` builder style, exception classes) and whether
  `go-mrbvm` needs any host helper for it.
- Runtime compile cost of the prelude; embed `.mrb` if needed.
- `File`/directory helper gaps in the VM and exact host primitives required.
- Signal forwarding and stop-file behavior for a macro launched under `rwrun`
  on Unix and Windows.
- `clispec` coverage of every CLI flag and positional form; the raw argv
  fallback covers anything not represented in `clispec`, and a drift test will
  keep the sugar methods aligned.
- Output volume of long/streaming commands: buffering the final YAML in the
  runner and live-forwarding stderr must not change CLI behavior.