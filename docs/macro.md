# `rayweave macro` — Ruby and Python macro language

Status: **implemented** on branch `feat/macro` (2026-12-19); Python macro
support is implemented on `feat/macro-python` (2026-12-20). The embedded
`go-mrbc`/`go-mrbvm` runtime, `rayweave macro` subcommand, Ruby DSL prelude,
Python runtime and `rayweave` module, host bridges, default libraries and
sample layout are in place. The rationale and runtime decisions are in
[`macro-design.md`](macro-design.md); feature and sample progress is in
[`macro-coverage.md`](macro-coverage.md).

## 1. Invocation

```text
rayweave macro [MACRO-OPTIONS] [--] [SCRIPT [ARGV...]]
rayweave macro --help
```

Macro options (recognized only before `SCRIPT`):

- `-h`, `--help` — print the macro usage before running anything.
- `-r FILE`, `--require FILE` — preload a library before the main script;
  repeatable and order-preserving. `FILE` is Ruby source or RITE 04.00
  bytecode (detected by extension/`RITE` magic). `-r -` is rejected, and a
  missing argument is a usage error.
- `--` — stop parsing macro options; the next positional token is `SCRIPT`
  (use this for a script path starting with `-`). A bare `-` still denotes
  stdin.

Selection and argument rules:

- **Shebang shorthand**: when the first argument ends in `.rb` or `.mrb`,
  `rayweave` dispatches to the macro runtime without the `macro` subcommand
  (`rayweave script.rb [ARGV...]`). A leading `#!...` line is stripped before
  Ruby source compilation, so scripts with `#!/usr/bin/env rayweave` run
  directly when `rayweave` is on `PATH`.
- **No positional `SCRIPT`**: read the program from stdin, mirroring
  `gomruby`. Stdin may contain Ruby source or RITE 04.00 bytecode (bytecode is
  detected by the `RITE` magic). `ARGV` is empty in this form.
- **`SCRIPT = -`**: explicitly read the program from stdin; all following
  tokens become `ARGV` (for example `rayweave macro - --clean < script.rb`).
  The same source/bytecode magic detection applies.
- **`SCRIPT` path**: if the extension is `.mrb` or its contents start with
  the `RITE` magic, it is RITE 04.00 bytecode loaded directly by `go-mrbvm`
  (see "Source and bytecode scripts" below); otherwise it is Ruby source
  compiled with `go-mrbc` (the extension need not be `.rb`).
- Macro options are parsed only until the first positional token (or `--`).
  The first positional is `SCRIPT`; **everything after `SCRIPT` is passed
  verbatim to Ruby's `ARGV`**, including flags, `--`, and paths ending in
  `.rb`/`.mrb`. `rayweave macro script.rb --help` passes `--help` to the
  script, and `rayweave macro main.mrb data.mrb` runs `main.mrb` with
  `ARGV = ["data.mrb"]`.
- Multiple `.mrb`/`.rb` files are supported as **main script plus preloads**
  (`rayweave macro -r lib1.mrb --require helpers.rb main.mrb arg`). Preloads
  run in order, before `SCRIPT`, in the same VM and share the default standard
  libraries, prelude, default `Document`, constants/globals and `ARGV` with
  the main script. Several positional script files are not executed
  sequentially: only the first is `SCRIPT`; the rest are `ARGV`.
- `ARGV` is available to preloads and the main script; `$0` and
  `Rayweave.script_path` are `SCRIPT` (or `-` when the program comes from
  stdin). `Rayweave.script_dir` is the directory of the script file, or the
  caller's current working directory for stdin. Paths resolve relative to the
  caller's current directory (the macro does not change the working directory),
  and the environment is inherited.
- When the program itself is read from stdin, stdin is consumed as the program
  and cannot also carry pipeline YAML; documents come from
  `Document.load_file`, `Document.parse` (or the `Rayweave.load` /
  `Rayweave.parse` aliases), or `Rayweave.import`. For a file script,
  stdin is not consumed by the launcher and remains available if the script
  reads it directly.
- Preload and main bytecode must target RITE 04.00 / mruby 4.1.1; malformed or
  unsupported bytecode reports the offending path.
- Exit status is 0 on normal completion. SIGINT/SIGTERM received while a child
  command is active is forwarded to the child (both the first and second stop
  stages) and the macro waits for the child before exiting; with no active
  child it uses the normal signal exit status (SIGINT=130, SIGTERM=143).
  `Rayweave.exit(status)` runs Ruby `ensure` blocks and exits with `status`
  (default 0; useful for `--clean` branches). An uncaught Ruby exception, a
  failed `Rayweave.gate`, or an uncaught child-command failure prints the
  error to stderr and exits with status 1 (child exit codes are not
  propagated).

## 2. Execution model

A macro script is executed on one `go-mrbvm` state with the built-in prelude
and default standard libraries loaded. Ruby source is compiled with `go-mrbc`;
RITE 04.00 bytecode is loaded directly. The prelude is ordinary Ruby code; the
Go host (`internal/macro`) supplies only:

- `_cli(argv, stdin)` — run the `rayweave` executable as a child process and
  return stdout, stderr, and status;
- YAML parse/dump for `Document`, and the default `YAML` library;
- Go `encoding/csv` primitives for the default `CSV` library;
- generic 2D plot building/rendering for `Rayweave.plot` (`internal/graph/plot`
  plus the existing gg/gg-svg renderer);
- filesystem helpers (`glob`, `mkdir_p`, `clean`) and file reading where needed;
- the `clispec` command/flag metadata;
- exit/error plumbing.

### Child command contract

A RayWeaver command call spawns `rayweave` directly (no shell) with:

- argv built from the subcommand, positional selectors, and converted keyword
  arguments;
- stdin = the serialized input document (or a raw string for `import`/`cli`);
- stdout captured by the macro;
- stderr forwarded live to the macro's stderr and retained in the result;
- working directory and environment inherited;
- the active child receiving SIGINT/SIGTERM forwarded by the macro (Unix), and
  inheriting `RAYWEAVE_STOP_FILE` under `rwrun` (Windows and Unix stop-file
  path).

Output discipline:

- **Default-document mode (normal):** stdout is reserved for the default
  `Document`. Ruby `puts` / `print` / `p` / `$stdout` are routed to stderr; when
  the script completes normally after using the default Document (`document`,
  `lens do ... end`, or a top-level builder), the prelude writes that document's
  YAML to stdout. `warn` always writes to stderr. A script that does not use the
  default Document produces no automatic stdout output.
- **Suppressed mode:** calling `Rayweave.suppress_document_output!` disables the
  automatic default-document output and switches Ruby stdout back to the real
  stdout. This is how report/demo scripts print tables and diagrams paths.
  The switch can be made in a preload or at the top of the script. Explicit
  `Rayweave.exit` and uncaught exceptions skip the automatic document output,
  so `--clean` branches and errors never mix YAML into stdout.
- Command stdout is never forwarded raw; a pipeline command's stdout is parsed
  into a new `Document`, while terminal output is available in `Result#stdout`.

Capabilities: `IO`, `FileRead`, `FileWrite`, `Require`, and `Load` are
permitted; `Network` and `Process` are denied. There is no `system`, backtick,
`popen`, or process-spawn API. `Require` covers the embedded compatibility
shims (`json`, `yaml`, `csv`) and script-local helper files; `Load` permits
explicit `load` calls under the same SourceFS root restriction. The SourceFS
restricts host filesystem access to the main script directory (or cwd for
stdin) and resolves built-ins first. Execution limits are unlimited by default
(no instruction, wall-time, memory, or output-byte cap), so long-running child
commands and long local loops are not artificially terminated; the sandbox
capability policy is the only resource restriction. Terminate a runaway macro
with SIGINT/SIGTERM.

### Source and bytecode scripts

- Ruby source (a file whose name does not end in `.mrb` and whose contents do
  not start with `RITE`, or non-`RITE` stdin) is compiled with `go-mrbc` using
  the script path (or `-` for stdin) for diagnostics, then executed with
  `State.Execute`.
- RITE 04.00 bytecode (a `.mrb` file, any file whose contents start with the
  `RITE` magic, or stdin starting with that magic) is loaded directly by
  `go-mrbvm` (`State.LoadBytecode` / `State.Run` / `DecodeBytecode`); the
  program is not compiled again.
- `-r FILE` / `--require FILE` preloads use the same source/bytecode loader
  and execute in order before the main script in the same VM.
- Both forms run with the same host setup, prelude, default standard libraries,
  `ARGV`, `$0`, and capability policy. An unsupported bytecode version is a
  startup error.
- `go-mrbc` compiles `require 'csv'` (and any other `require`) as an ordinary
  runtime method call; it does not resolve libraries or need CSV-specific
  support. Compile a script with `gomrbc -o script.mrb script.rb` and run
  `rayweave macro script.mrb` with a toolchain targeting RITE 04.00 / mruby
  4.1.1.
- Runtime `require` resolution still uses RayWeaver's SourceFS. A `.mrb` script
  that uses `require 'csv'`, the RayWeaver host API, or the DSL is therefore not
  self-contained: it works under `rayweave macro` because RayWeaver provides
  those libraries, but not under a plain `gomruby`/`mruby` runtime without
  them.

### Python macros

A Python macro is either a `.py` source script or precompiled RITE 04.00
bytecode carrying py2mrb's `META` section (`language=python`,
`compiler=py2mrb`, `requires=pylib`). Python `.mrb` programs and precompiled
modules are detected from that metadata; Ruby bytecode (`GMRC`/`language=ruby`
or old binaries without `META`) continues to use the Ruby runtime.

```sh
# Compile externally with py2mrb, then run the bytecode
py2mrb -no-runtime -o script.mrb script.py
rayweave macro script.mrb --clean

# Or let rayweave macro invoke py2mrb from PATH (or RAYWEAVER_PY2MRB)
rayweave macro script.py --clean
```

- `py2mrb` is **not** embedded in RayWeaver. For a `.py` script RayWeaver
  looks up `RAYWEAVER_PY2MRB` first and otherwise `py2mrb` in `PATH`, then runs
  `py2mrb -no-runtime -o TEMP script.py`. Precompiled `.mrb` programs need no
  `py2mrb` at run time.
- RayWeaver embeds py2mrb's Python runtime (`pylib.mrb`, containing
  `PyHostBridge`), the precompiled `rayweave` Python module and its host
  bootstrap/adapters. The module and `pylib` are loaded in the same VM before
  the user program; an embedded `pylib` child in a user `.mrb` is neutralized
  so the runtime is not initialized twice.
- Python macros use the same host primitives as Ruby macros: the same child
  `rayweave` command runner, YAML bridge, CSV primitives, glob/clean helpers,
  default-document output routing, signal forwarding, `RAYWEAVE_SCRIPT_PATH` /
  `RAYWEAVE_SCRIPT_DIR` (`rayweave.script_path()` / `script_dir()`), and the
  same `IO`, `FileRead`, `FileWrite`, `Require` capability policy.
- `rayweave` exposes both a function-oriented bridge (`load`, `parse`, `save`,
  `get`, `set`, `clone`, `to_yaml`, pipeline/terminal command functions such
  as `paraxial`, `chief`, `trace`, `optimize`, `plot`, `graph`, `list`, and
  helpers `clean`, `glob`, `exists`, `remove`, `jsonl`, `gate`, `exit`) and
  wrapper classes (`Document`, `Result`, `Config`, `Surface`, `Section`,
  `Rayweave`, error classes). `import rayweave as rw` is resolved from the
  embedded precompiled module, so the wrapper source is not needed at run
  time.
- Large pipeline outputs are kept as their original YAML source and parsed on
  demand. `rw.get(doc, path, default)` navigates the host YAML tree and
  converts only the requested subtree, avoiding materializing multi-megabyte
  chief/ray-fan documents as Python dicts and lists. Direct `Document` tree
  access (`doc.root`, `doc[...]`, `doc.dig`) and edits materialize the tree;
  saving a changed document reserializes it through the host YAML bridge.
- Python `print` / `sys.stdout` output is buffered: if the script uses the
  default Document, the buffered text is moved to stderr and the Document YAML
  is written to stdout (so stdout still carries only YAML); if no default
  Document is used, the buffered report text goes to stdout. Calling
  `rw.Rayweave.suppress_document_output()` switches stdout to direct streaming
  immediately; `sys.stderr` always goes to stderr. `open`,
  `print(file=...)`, `sys.exit(n)`, `rayweave.exit(n)`/`Rayweave.exit(n)`,
  `with open(...)` and file iteration are adapted to the RayWeaver/go-mrbvm
  host.
- `-r FILE` preloads work for Python `.py` or `.mrb` programs too; mixing Ruby
  and Python preloads in one invocation is rejected with a clear error.

The Python bridge is implemented in `internal/macro/python.go`,
`internal/macro/rayweave.py` (compiled to `internal/macro/py/rayweave.mrb`)
and the embedded Ruby bootstrap/adapters under `internal/macro/py/`. The
generated `.mrb` runtime files are checked in alongside the sources so a
normal Go build needs no Python toolchain or py2mrb compiler.

### Default standard libraries

Before any user script runs (`.rb` or `.mrb`), RayWeaver registers `JSON`,
`YAML`, and `CSV` so they are available **without `require`**. Initialization
order is: Go host primitives, default standard libraries, RayWeaver prelude,
user script. `require 'json'`, `require 'yaml'`, and `require 'csv'` are also
supported through tiny embedded compatibility shims; see the notes below.

#### JSON

`JSON` comes from `go-mrbvm`'s native implementation (`JSON.parse`,
`JSON.generate`, `JSON.dump`, `JSON.pretty_generate` etc.) and is available
from the start of the script without `require 'json'`. The native API is the
documented contract; RayWeaver does not add wrappers for missing CRuby entry
points (unsupported methods raise the usual `NoMethodError`).

#### YAML

`YAML` is a RayWeaver host module backed by `gopkg.in/yaml.v3`, sharing the
parse/dump implementation used by `Document` so the two cannot drift apart.

```ruby
obj = YAML.load(string)       # Hash / Array / scalars
obj = YAML.safe_load(string)  # same safe data conversion
str = YAML.dump(obj)          # Ruby data -> YAML string
obj = YAML.load_file(path)    # reads via FileRead capability
```

- Mappings, sequences and scalars convert to Ruby Hash / Array / String /
  Integer / Float / true / false / nil.
- Ruby Symbols are normalized to Strings when dumping, matching `Document`.
- Only safe data tags are accepted; YAML tags that would construct arbitrary
  objects are rejected. Comments and original formatting are not preserved.
- `YAML.load`, `YAML.safe_load`, and `YAML.dump` are string operations and need
  no filesystem capability; `YAML.load_file` obeys `FileRead`.
- Only the four methods `load`, `safe_load`, `dump`, `load_file` are specified
  for v1; there are no dump formatting options and no multi-document stream API.
- Parse/read failures raise `Rayweave::DocumentError` (`path` / `line` /
  `column` / `reason`), shared with `Document`.

#### CSV

CSV support is implemented **only in RayWeaver** (no `go-mrbvm`/`go-mrbc`
changes): Go host primitives in `internal/macro/csv.go` perform parsing and
generation, and an embedded Ruby shim provides the user-facing `CSV` module.
`CSV` is registered at VM initialization and needs no `require`.

The v1 supported subset is a common CRuby-style API:

- Parsing: `CSV.parse(string, **opts)`, `CSV.parse_line(line, **opts)`,
  `CSV.read(path, **opts)`, `CSV.foreach(path, **opts)`.
- Files: `CSV.open(path, mode = "r", **opts) { |csv| ... }`. Reader modes are
  `"r"`/`"rb"`; writer modes are `"w"`/`"wb"` and append `"a"`/`"ab"`. A
  reader handle supports `read`, `each`, `to_a`, `headers`, and `[]`. A writer
  handle supports `<<`, `write`, `close`, and `flush`; `<<` writes each row
  immediately. With a block, `CSV.open` returns the block's value; without a
  block it returns the handle.
- Generation: `CSV.generate(**opts) { |csv| csv << row }` and
  `CSV.generate_line(row, **opts)`. `write_headers: true` with
  `headers: [..]` emits that header row first (also for `CSV.open` writers).
- Parse options: `headers`, `col_sep`, `row_sep`, `quote_char`, `skip_blanks`,
  `converters`, `header_converters`, `return_headers`. Generate options:
  `col_sep`, `row_sep`, `quote_char`, `headers`, `write_headers`.
  `parse_line` accepts the format/converter options, and `generate_line`
  accepts only the format options; options outside an operation's set raise
  `ArgumentError`.
- `headers: true` consumes the first row as headers and returns a `CSV::Table`
  whose rows are `CSV::Row` objects; `headers: [..]` supplies headers for every
  input row. `return_headers: true` includes a header `Row` as the first table
  row. `CSV::Row#[]`/`#[]=` accept an integer index or a header name (String or
  Symbol), and `Table#[]` selects a row by integer or a column array by
  header. `Table#to_a` returns row field arrays from `Table#rows`.
- `skip_blanks` defaults to false (empty records parse as `[]`); true omits
  them. `row_sep` defaults to `"\n"` and accepts only `"\n"` or `"\r\n"`.

Compatibility limits validated by the shim:

- `col_sep` and `quote_char` are single characters (one rune), must differ,
  and cannot be CR/LF; multi-character or invalid separators are rejected.
- `row_sep` supports LF and CRLF (`\n` / `\r\n`); arbitrary custom row
  separators and character encodings are not supported. Input with the default
  `row_sep` accepts both LF and CRLF.
- Built-in data converters are `:integer`, `:float`, `:numeric`; built-in
  header converters are `:symbol` (CRuby-style lowercased underscore symbol),
  `:symbol_raw`, `:downcase`, and `:strip`, plus the numeric ones. Each accepts
  a single converter or an Array, applied in order while the value remains a
  String; custom callables are accepted (one argument, or two with
  `(field, field_info)` where `field_info` has `:index`, `:line`, `:header`).
- Unsupported options or converters raise `ArgumentError`; malformed CSV
  (unclosed quote, bare quote, characters after a closing quote) raises
  `CSV::MalformedCSVError`. They are never silently ignored.

String parse/generate calls need no filesystem capability; path-based methods
use `FileRead`/`FileWrite` through the VM file APIs. This is a practical subset
of CRuby's `csv` gem, not a byte-for-byte reimplementation; the supported API
and limits live in this manual and are exercised by tests.

#### `require` compatibility shims

Tiny embedded `json.rb`, `yaml.rb`, and `csv.rb` shims live in RayWeaver's
SourceFS. Because the functions are already registered at startup, `require`
of any of these names succeeds without changing behavior: it loads the shim,
returns `true` the first time, and returns `false` on a repeated require (the
shim itself defines no replacement API). The composite SourceFS resolves these
built-in names deterministically before host files, so a stray `csv.rb` in the
working directory cannot shadow the built-in; script-local `require_relative`
helpers remain limited to the script directory. `Require` and `Load` are
permitted in the sandbox for these shims and local helpers.

- Built-in names (`json`, `yaml`, `csv`) always resolve to the embedded shims
  first and cannot be shadowed by host files.
- Other `require` / `require_relative` / `load` loads are restricted to the
  main script directory (or the caller's cwd when the program comes from
  stdin). `$LOAD_PATH` entries cannot escape that root and out-of-root
  requests raise `LoadError`; absolute paths and symlinks that resolve outside
  the root are rejected too.
- `require` returns `true` the first time a feature is loaded and `false` on a
  repeated require; it searches `$LOAD_PATH` and appends `.rb`/`.mrb` when no
  extension is given. `require_relative` resolves relative to the requiring
  file.
- `load` follows Ruby's reload semantics: the path is exact (no automatic
  `.rb`/`.mrb` extension search), it resolves relative to the SourceFS root
  (the main script directory, or cwd for stdin), executes every call and
  returns `true`, accepts source or RITE bytecode, and `load(path, true)` runs
  the file in a fresh anonymous module so its constants do not leak into the
  main scope. `load` does not affect `require`'s once-only cache. `YAML.load`
  and `Rayweave.load` are separate APIs and are unaffected.
- `ENV` is available read-only; assignment or deletion raises
  `RuntimeError`.

## 3. Documents and lens data

Terminology in this manual: a **document** (formally a *pipeline document*,
matching [`format.md`](format.md)) is the whole YAML file or stream, including
`metadata`, `configs`, result sections, campaigns and so on. The **optical
system** is the physical design data inside a document (`configs` with its
surfaces, fields, wavelengths, pupil and glass data). **Lens** is used
colloquially for a physical lens and as the name of the lens-input builder
(`lens do ... end`); *lens* is not the name of a whole document. The default
document accessor is therefore `document`.

### 3.1 Loading and creating

```ruby
doc = Document.load_file("us2645157-degraded-input.yaml") # YAML file -> Document
doc = Document.parse(yaml_string)                   # YAML string -> Document

doc = Rayweave.load("us2645157-degraded-input.yaml")      # alias of Document.load_file
doc = Rayweave.parse(yaml_string)                   # alias of Document.parse

doc = Rayweave.import("lens.zmx", format: :zemax)   # CLI import -> Document
```

- `Document.load_file(path)` is the class-level file loader; `Rayweave.load(path)`
  is its convenience alias. `Document.parse(yaml_string)` parses an in-memory
  YAML string and `Rayweave.parse(yaml_string)` is its alias.
- `YAML.load_file(path)` returns plain Ruby data (Hash/Array/scalars), while
  `Document.load_file(path)` returns a `Document` that additionally tracks dirty
  state/original bytes, exposes `Config`/`Surface` wrappers and carries the
  RayWeaver command methods. Use `YAML.load_file` for raw data interchange and
  `Document.load_file` when the data is a RayWeaver document.
- `Rayweave.import(path, format:, **opts)` reads the foreign lens file and calls
  `rayweave import` with `--format` and the remaining keyword options; it returns
  the generated pipeline document. `format` is required, matching the CLI; an
  omitted/nil `format` raises `ArgumentError` before reading or spawning.
- The reverse generator is `rayweave export --format ruby < system.yaml > system.rb`,
  which writes a macro script using this DSL (glass/config/surface/field/wavelength
  shorthand and `document[...]` for complex sections). Run it with
  `rayweave macro system.rb` to print the pipeline YAML; see
  [`docs/export.md`](export.md#ruby-macro---format-ruby).

### 3.2 Document model

A `Document` wraps a YAML tree (mappings, sequences, scalars) with a dirty flag
and the original source bytes:

- `doc.root` returns the live Ruby tree (Hash/Array/scalars). `doc["key"]`,
  `doc["key"] = value`, `doc.dig("configs", 0, "surfaces")` operate on the tree;
  edits mark the document dirty. Symbols are accepted for String data in both
  mapping keys and scalar values; assignment through `doc[...]=`, `doc.key=`,
  and the Config/Surface/Section setters normalizes Symbol keys/values to
  Strings recursively (`:sphere` → `"sphere"`, `label: :d` → `label: d`).
  YAML serialization also normalizes any remaining Symbols.
- `doc.dig(*path)` accepts String/Symbol keys and Integer array indices. A
  missing key, out-of-range index, or non-container on the path returns `nil`
  (never raises). Raw Ruby containers inside the tree use `[]`.
- `doc["key"]` / `doc["key"] = value` read and write raw top-level tree entries.
  `doc.key = value` is accepted as a top-level section setter (`doc.chief = { ... }`,
  `doc.metadata = { ... }`). `Document` intentionally has no generic property
  getter: command methods such as `doc.chief` must keep executing the CLI
  command, so data lookup uses `doc["key"]`, `doc.section(:key)`, or `doc.dig`.
- `doc.section(:key)` returns a `Rayweave::Section` editing proxy for a mapping
  section. A missing key is created as `{}`; an existing non-mapping value
  raises `TypeError`. A `Section` supports property-style reads/writes over its
  string keys (`chief.pupil = {...}`, `chief.reference_surface = 8`), `[]`/`[]=`,
  `dig`, and `to_h`; nested Hash values are returned as another `Section`,
  while arrays and scalars are returned raw. On Config/Surface/Section, an
  unknown property getter returns `nil` and a setter creates the key; explicit
  methods/accessors take precedence over properties. Mutation through the
  proxy edits the live document tree and participates in dirty tracking.
- `doc.to_yaml` returns YAML in tree insertion order with normalized formatting
  and no comments; Symbol keys/values become Strings. `doc.clone` is a deep
  independent copy preserving original bytes and dirty state.
- `doc.save(path)` writes the original bytes if the document is unedited,
  otherwise `to_yaml`; it replaces an existing file atomically through a
  same-directory temporary file, resolves relative paths against the caller's
  cwd, and returns `self`. Parse/load/save failures raise
  `Rayweave::DocumentError` (`path` / `line` / `column` / `reason`).
- If a document has never been edited, its original source text is passed to
  child commands and returned by `to_yaml`/`save` unchanged. After an edit, YAML
  serialization normalizes formatting (indentation, quoting, key order as
  represented by the tree) and does not preserve comments. Values and semantics
  round-trip; comments are a known limitation of editing.
- A fresh default Document contains only `metadata.tool`'s identity trio
  (`name`, `url`, `schema_version`); `configs`, `glass_catalog`, `chief`, etc.
  are not auto-created. Its `to_yaml` therefore emits only that metadata block.
  `version`, `created_at`, `generator`, `command` and `notes` are not
  auto-filled; scripts edit `metadata` explicitly if needed.
- Commands are non-mutating with respect to the receiver: `doc.chief` returns a
  new `Document`; it does not replace `doc`'s tree. Editing methods mutate the
  document they are called on.

### 3.3 Configuration and surface helpers

Thin wrappers select common editing targets while leaving the full schema
accessible through `root`:

- `doc.configs` returns an array of `Config` wrappers (one per `configs[]`
  entry). `doc.config(id = nil)` selects by `id`, or the first config when `id`
  is nil.
- `Config#id`, `#name`, `#surfaces` (array of `Surface`), `#surface(id)` (by
  YAML `id`, raises `KeyError` when absent), `#surface_at(index)`, `#fields`,
  `#wavelengths`, `#ray_paths`, `#append_surface(hash)`, `#remove_surface(id)`,
  `#append_field(hash)`, `#append_wavelength(hash)`.
- `Surface#[]` / `#[]=` read and write any schema key (`"curvature"`,
  `"thickness"`, `"material"`, `"diameter"`, `"conic"`, `"coefficients"`,
  `"decenter"`, ...); `#to_h` returns a shallow copy. Convenience accessors:
  `#id`, `#type`, and read/write accessors for `curvature`, `thickness`,
  `material`, `diameter`, `computed_diameter`. Property-style assignment also
  works for any schema key (`surface.conic = -0.5`,
  `surface.coefficients = [...]`, `surface.radius = 11.5`), with the explicit
  accessors above taking precedence; `Config` accepts the same property-style
  access for its fields (`cfg.weight = 2`, `cfg.active = true`,
  `cfg.merit.type = "weighted_sum"`). Hash-valued properties return a
  `Section` proxy, arrays/scalars are raw, missing property reads return `nil`,
  and property writes create the key.
- `Surface#set_curvature(value)` writes `curvature` and removes `radius`;
  `Surface#set_radius(value)` writes `radius` and removes `curvature`. This
  prevents a document from carrying two conflicting shape fields. The raw
  `curvature`/`curvature=` accessor reads/writes the `curvature` key only;
  use the explicit setters when converting between `radius` and `curvature`.
- `append_surface` and the builders assign the next free integer `id` (max
  existing id + 1) when omitted, for `surface`, `field`, and `wavelength`
  alike. Explicit ids are accepted; duplicate-id validation is left to the CLI.
  All other fields are written as given; validation is performed by the next
  RayWeaver command (the macro layer does not duplicate schema rules such as
  positive thicknesses).

### 3.4 Lens builder and the implicit default document

The prelude owns one lazily created **default Document** for each macro run.
Top-level DSL calls target it, so the common case needs no
`Rayweave.lens do ... end` wrapper:

```ruby
glass :SK18, nd: 1.63854, vd: 55.42
glass :SF12, nd: 1.64831, vd: 33.84

config id: "config1", name: "Config1", weight: 1, active: true do |cfg|
  surface id: 1, type: :sphere, radius: 10.2871491742, thickness: 1.524,
          material: :SK18, diameter: 10.0
  surface id: 2, type: :sphere, radius: -239.3967954752, thickness: 2.3368,
          material: :AIR, diameter: 10.0
  field id: 0, angle_deg: 0.0, weight: 1.0
  wavelength id: 0, value: 0.0004861, label: :F, weight: 1.0
end

# Direct document[...] or section editing is official; doc = document is optional.
document["chief"] = { pupil: { mode: :aperture_stop, stop_surface: 5 },
                      reference_surface: 2, reference_wavelength: 0.00058756 }

chief = document.section(:chief)
chief.pupil = { mode: :aperture_stop, stop_surface: 5 }
chief.reference_surface = 2
document.save("triplet.yaml")
```

- Top-level `glass` appends to the default document's glass catalog.
- Top-level `config ... do ... end` appends a config to the default document.
  Inside its block `self` is the config builder, so `surface`, `field`, and
  `wavelength` append to that config. `config` accepts config settings as
  scalar keyword arguments or as one settings hash and yields the Config
  handle (`do |cfg| ... end`); both forms may be combined (hash first, kwargs
  win). Complex sections are assigned through the handle, for example
  `cfg["merit"] = ...` or `cfg["constraints"] = ...`.
- `document` with no block returns the current default `Document`, creating
  it lazily on first access with only the `metadata.tool` identity trio.
  `document["..."]` is the primary direct form; `doc = document` is an
  optional local capture. `Rayweave.document` is the explicit module API and
  cannot be shadowed by a local variable named `document`.
- **Automatic output and suppression:** accessing `document`, running `lens do
  ... end`, or calling a top-level builder marks the default Document as used.
  On normal exit it is serialized to stdout unless
  `Rayweave.suppress_document_output!` was called. In normal mode Ruby stdout
  methods (`puts`, `print`, `p`, `$stdout`) go to stderr; after suppression no
  automatic YAML is emitted and Ruby stdout goes to stdout. `warn` always goes
  to stderr. Thus pipeline data on stdout never mixes with report/debug text.
  `samples/*-input.rb` rely on automatic output, while `samples/*-demo.rb`
  call `Rayweave.suppress_document_output!` near the top so their reports keep
  using stdout.
- Builder calls (`surface`, `field`, `wavelength`, `glass`, `config`) accept
  keyword arguments, one settings hash, or both; when both are given the hash
  is merged first and keyword arguments win. Unknown keys are passed through
  unchanged (schema validation stays with the next RayWeaver command). A
  `surface` keeps `radius` / `curvature` keys as given; the builder performs no
  conversion or conflict check. If `type` is omitted, `surface` writes
  `type: "sphere"` by default; if `material` is omitted, it writes
  `material: "AIR"` (both kwargs and hash forms). Non-spherical types and
  non-air materials must be given explicitly. `diameter` has no default: when
  omitted, the key stays absent and the surface keeps RayWeaver's fit-managed
  clear-aperture semantics (see `format.md` / `vignette.md`), rather than
  receiving a fixed diameter. `material` accepts every form in
  [`glass-catalog.md`](glass-catalog.md) §6: `"AIR"` / `:AIR` / `""` for air;
  a catalog key as a String or Symbol (for example `"N-BK7"`, `:NBK7`,
  `{ key: :NBK7 }`; hyphen-free Symbols resolve through `Catalog.Lookup`); an
  inline model as `{ nd: ..., vd: ... }` or `"nd:vd"`; and mixed key/nd/vd
  hashes (a non-empty `key` takes precedence). Symbol values stringify
  recursively.
- `glass` accepts both the concise `glass "SK18", nd: ..., vd: ...` form and a
  complete entry settings hash/kwargs (including `type`, `key`, `label`; the
  name may be omitted when the entry does not need one). A positional name is
  merged with a hash/kwargs with keyword arguments winning.
- `surface` also has a positional shorthand:
  `surface id, radius, thickness, material = "AIR", diameter = nil, **extras`.
  It builds the same base attributes (`id`, `type: "sphere"`, `radius`,
  `thickness`, `material: "AIR"`, and `diameter` when given) and merges
  trailing keyword arguments (`**extras`) on top with keyword arguments
  winning. Thus `type:` can override the spherical default (for example
  `type: :asphere_polynomial`), and attributes such as `conic:`,
  `coefficients:`, `decenter:`, or `coating:` are accepted. Omitting `material`
  means `"AIR"`; omitting `diameter` leaves the key absent (fit-managed clear
  aperture). The dispatch chooses the positional form when the first argument
  is an integer/ID, and the settings-hash/kwargs form otherwise.

```ruby
config id: "config1", name: "Config1" do
  surface 1, 50.0, 8.0, "BK7", 20.0   # type sphere, fixed diameter 20.0
  surface 2, -50.0, 42.0, :AIR, 20.0
  surface 3, 0.0, 10.0, :AIR          # fit-managed (no diameter)
  surface 4, 50.0, 8.0, "BK7", 20.0, type: :asphere_polynomial, conic: -0.6
end
```
- `lens do ... end` is the lens-input builder sugar. It starts a **fresh**
  default Document, evaluates the block in the lens-builder context, makes the
  new document current, and returns it. `lens` requires a block; the module
  form `Rayweave.lens do ... end` remains available as an explicit spelling
  with the same behavior. Use the block form to scope creation or to create
  several independent documents:

```ruby
first = lens do
  glass :BK7, nd: 1.5168, vd: 64.17
  config id: "wide" do
    surface id: 1, type: :sphere, curvature: 0.05,
            thickness: 4.0, material: :BK7, diameter: 20.0
  end
end

second = lens do
  glass :SF11, nd: 1.7847, vd: 25.68
  config id: "tele" do
    surface id: 1, type: :sphere, curvature: 0.04,
            thickness: 5.0, material: :SF11, diameter: 18.0
  end
end

first.save("wide.yaml")   # earlier assigned documents remain independent
```

- `surface`, `field`, and `wavelength` are scoped to a `config` block; they are
  not defined at top level. `glass` is document-scoped and can be called at top
  level or inside a `lens` block.
- The default Document is local to the macro VM. `Rayweave.load`,
  `Rayweave.parse`, `Rayweave.import`, and command methods do not replace it.
  If a script assigns a local variable named `document` (`document = ...`),
  Ruby shadows the getter in that scope; use `Rayweave.document` or capture
  `doc = document` before assigning.
- Builder calls accept String or Symbol values; the examples use Symbols for
  enumerations and material names. A Symbol is converted to its String spelling
  before YAML serialization. Use Strings when the exact spelling matters (for
  example a canonical catalog key or a path), because Symbol-to-String
  conversion does not add or move characters.
- The builder writes the documented YAML field names; complex sections (`chief`,
  `optimization`, merit, variables, etc.) are written through `Document#[]=` or
  edited through `root` after the block. The builder does not perform schema
  validation; the first command run reports invalid documents via the CLI.

### 3.5 Glass names and hyphen-free symbols

RayWeaver's existing catalog lookup already accepts separator-free glass names:
`glass.NormalizeName` in `internal/glass/glass.go` removes `-` and `_` and
uppercases the result, `Catalog.Add` registers the normalized key, and
`Catalog.Lookup` tries the normalized key as a fallback (see
[`glass-catalog.md`](glass-catalog.md) §7, step 3). The macro layer does not
reimplement this matching; it only converts Symbols to Strings and lets the CLI
resolve the material.

Therefore a catalog glass spelled `N-BK7` can be written with a hyphen-free
Symbol:

```ruby
surface id: 1, type: :sphere, material: :NBK7, thickness: 4.0
# :NBK7 -> "NBK7" -> Catalog.Lookup resolves the catalog entry "N-BK7"
```

The same normalized fallback covers underscores (`:N_BK7` → `NBK7`), letter
case differences, and manufacturer/moulding suffixes supported by the existing
lookup chain. This normalization applies to glass/material lookup only: config
ids, labels, file paths and other strings are stored exactly as their converted
spelling, and a displayed/exported spelling may remain `NBK7`. When the
canonical spelling must be preserved in the saved YAML, use the String form
`"N-BK7"` (or a quoted symbol `:"N-BK7"`).

## 4. Running RayWeaver commands

### 4.1 Command families and return values

Pipeline commands consume a document (stdin YAML) and return a new `Document`
parsed from stdout YAML. Terminal/read-only commands return a `Result`; its
`stdout` carries text, SVG, or foreign-format output. `Result#to_s` returns
`stdout`, so `puts doc.list(:surfaces)` works.

| Kind | Methods | Return |
|---|---|---|
| Pipeline analysis | `doc.chief`, `doc.trace`, `doc.paraxial`, `doc.zoom`, `doc.tmm`, `doc.spot`, `doc.vignette`, `doc.asphere`, `doc.psf`, `doc.focus`, `doc.wavefront`, `doc.scale`, `doc.clean`, `doc.cam`, `doc.stop` | `Document` |
| Pipeline optimization / campaigns | `doc.optimize`, `doc.escape`, `doc.pso`, `doc.seed`, `doc.glass` | `Document` |
| Terminal | `doc.plot`, `doc.graph`, `doc.export`, `doc.list`, `doc.query` | `Result` |
| Input generator | `Rayweave.import(path, format:, **opts)` | `Document` |
| Generic | `doc.run(*argv, **opts)`, `Rayweave.cli(input, *argv, **opts)` | `Result` |

All command methods accept the reserved keyword `check:` (default `true`).
When `check: true`, a non-zero child exit raises `Rayweave::CommandError`.
Terminal methods and `run`/`cli` accept `check: false` and return the `Result`
for inspection. Pipeline methods must return a `Document`, so a non-zero exit
always raises; use `doc.run(..., check: false)` to inspect a failed pipeline
invocation's stdout/stderr/status.

`Result#document` parses `stdout` as YAML into a `Document`; this is how a
terminal command that emits pass-through pipeline YAML (for example
`graph(output: ...)` or `export(output: ...)`) can be chained. If stdout is
not valid YAML, `Result#document` raises `Rayweave::DocumentError` (including the
command argv where possible). `doc.list` and `doc.query` always return a
`Result`; use `.stdout`, `.to_s` (stdout), or `.document` as appropriate.

All command methods also accept the reserved keyword `stderr: PATH`. Child
stderr is still forwarded live, and the same content is also written to PATH
(relative to the caller's cwd); failure to open/write PATH before the command
raises `Rayweave::DocumentError` (`path` / `reason`). `check:` and `stderr:`
are DSL keywords and are never forwarded to the CLI; unknown keywords raise
`ArgumentError` before spawning.

### 4.2 Sub-action selectors

Every CLI sub-action is selected by a leading Symbol positional argument
(the uniform form is `doc.focus(:mtf, **opts)` rather than a separate method
name; a bare command uses the CLI default where one exists, while `graph`
requires a kind and `stop`, `seed` and `glass` require their action). The
complete selector/alias set is checked against the CLI help and `clispec` by
drift tests.

| Call | CLI equivalent |
|---|---|
| `doc.trace` / `doc.trace(:single, **opts)` | `trace` / `trace single` |
| `doc.optimize` / `doc.optimize(:snap, **opts)` | `optimize` / `optimize snap` |
| `doc.escape` / `doc.escape(:extract, index: 2, **opts)` | `escape` / `escape extract --index 2` |
| `doc.pso` / `doc.pso(:extract, index: 2, **opts)` | `pso` / `pso extract --index 2` |
| `doc.cam` / `doc.cam(:prune, **opts)` | `cam` / `cam prune` |
| `doc.stop(:insert, **opts)` / `doc.stop(:remove, **opts)` | `stop insert` / `stop remove` |
| `doc.seed(:run, **opts)` / `:sweep` / `:merge` / `:select` | `seed run` / `sweep` / `merge` / `select` |
| `doc.glass(:rank, **opts)` / `:sweep` / `:select` / `:assign` / `:merge` | `glass rank` / `sweep` / `select` / `assign` / `merge` |
| `doc.graph(:spot, **opts)` (all graph kinds and CLI aliases) | `graph spot` |
| `doc.list(:surfaces, :glass, **opts)` | `list surfaces glass` |
| `doc.focus` / `doc.focus(:mtf, **opts)` | `focus` / `focus mtf` |
| `doc.query("selector", **opts)` | `query [flags] selector` |

`doc.seed` and `doc.glass` require an action; the other commands default to
their CLI default when the selector is omitted. `graph` requires a kind.
Positional tokens for selectors are passed before flag arguments, in the order
shown.

### 4.3 Keyword arguments → CLI flags

Keyword arguments map to the command's long flags, with `_` translated to `-`:

```ruby
doc.chief(clear_aperture: true, field: 0, num_rays: 256)
# -> chief --clear-aperture --field 0 --num-rays 256
```

Conversion rules (driven by `internal/clispec`):

| Ruby value | CLI rendering |
|---|---|
| `true` (Bool flag) | `--flag` |
| `false` / `nil` (Bool flag) | omitted (flag left unset, YAML/default wins) |
| `true`/`false` on a `BoolString` flag | `--flag true` / `--flag false` (explicit value, because unset differs from false) |
| Integer/Float/String/Symbol | `--flag VALUE` (`Symbol` becomes its name) |
| Array on a repeatable list flag | repeated `--flag VALUE` for each element |
| Array on a comma-list flag | rendered in the CLI's documented list form (clispec kind decides) |
| alias flag | accepted under the alias's snake_case name |
| `nil` on any flag | omitted (flag left unset) |

Short flags use their long name (`plot(output: "lens.png")` → `--output
lens.png`, not `-o lens.png`). Keywords are validated against the command's
clispec: an unknown keyword is a Ruby `ArgumentError` before any process is
spawned. Flags not present in `clispec`, unusual ordering, or positional input
that is not a documented selector use `run`/`cli` with raw argv.

### 4.4 Raw command access

```ruby
result = doc.run(:graph, :spot, output: "spot.png", fields: [0, 1])
result = doc.run("chief", "--epd", "10", check: false)
result = Rayweave.cli(File.read("lens.zmx"), "import", "--format", "zemax")
```

`doc.run(*argv, **opts, check: true)` sends the document as stdin, appends
keyword-converted flags after the positional argv tokens, and returns a
`Result`. `Rayweave.cli(input, *argv, **opts, check: true)` accepts a
`Document`, a String (raw stdin bytes), or `nil` (empty stdin). This is the
completeness escape hatch: every `rayweave` invocation can be expressed even if
a future command/flag has no sugar method yet. `argv` tokens are passed
verbatim; keyword conversion still uses clispec when a spec exists.

## 5. Script utilities

### 5.1 Results and logs

```ruby
doc = document
par = doc.paraxial
efl = par.dig("paraxial_result", "focal_length")
rms = doc.chief.dig("chief_rays", 0, "spot_stats", "rms_r")

entries = Rayweave.jsonl("optimize-demo-offaxis.log")
breakdowns = entries.select { |e| e["event"] == "breakdown" }

summary = doc.list(:surfaces, :glass, format: :yaml) # Result; summary.stdout
```

`Rayweave.jsonl(path)` reads JSON Lines (blank lines skipped) and returns an
array of Ruby Hash/Array/scalar values; malformed JSON raises with the line
number. For ordinary result access, `Document#dig` + Ruby arithmetic replaces
most `rayweave query` pipelines (the CLI `query` method remains available for
exact parity, including `--expr`, `--gate`, `--jsonl`, and `--csv`).

### 5.2 Files and cleanup

- Standard VM `File.read`, `File.write`, `File.open` (including `"a"` append),
  `File.delete`, `File.exist?`, `File.basename/dirname/extname` are available.
- All relative paths in macros (`Document.load_file` / `save`, `Rayweave.glob`
  / `clean`, `stderr:` files, etc.) resolve against the caller's current
  working directory; use `Rayweave.script_dir` explicitly for script-relative
  paths.
- `Rayweave.glob(pattern)` returns a lexicographically sorted array of
  matching paths (missing entries yield `[]`). Patterns follow shell-style
  `*`, `?`, `[...]` per path segment and support recursive `**` (zero or more
  non-hidden path segments); dot files are matched only when the pattern
  segment explicitly starts with `.`. Directory symbolic links are not
  followed during recursive expansion.
- `Rayweave.clean(paths = [], globs: [], except: [])` deletes matching existing
  regular files and symlinks (removing the symlink itself, not its target),
  ignores missing paths, and never deletes directories. Entries matching
  `except` (as an exact normalized path or glob) are kept.
- `Rayweave.mkdir_p(path)` creates parent directories as needed.
- Cleanup pattern for scripts:

```ruby
if ARGV.delete("--clean")
  Rayweave.clean(["optimize-demo-result.yaml"],
                 globs: ["optimize-demo-*.png"])
  puts "Removed generated files"
  Rayweave.exit(0)
end
```

### 5.3 Gates and reports

```ruby
Rayweave.gate("on-axis RMS < 0.3 mm") { rms < 0.3 }

report = format("EFL = %.3f mm\nRMS = %.4f mm\n", efl, rms)
puts report
File.write(result_path, report)
```

`Rayweave.gate(message) { condition }` evaluates the block; when false it
raises `Rayweave::GateError` with `message`, which the macro command reports on
stderr and exits 1 (matching a failed sample gate). It does not call `exit`
inside nested commands, so `ensure` blocks still run. Reports and `tee`
behavior are plain Ruby: call `Rayweave.suppress_document_output!` at the top
of a report script, build a string, write it to a file, and `puts` it (stdout
is available only after suppression). `warn(*messages)` is built into the
prelude and always writes its string forms to stderr, independent of the
output mode. There is no separate report DSL.

### 5.4 Error classes

- `Rayweave::PlotError < StandardError`: plotting/render/write failures from
  `Rayweave.plot`; invalid plot specifications and data rows raise
  `ArgumentError` before reaching the host.
- `Rayweave::CommandError < StandardError`: `argv`, `status`, `signal`,
  `stdout`, `stderr`; raised by command methods and `check: true` runs on
  non-zero status. `status` is the normal exit code, or a negative signal
  number on signal termination (`signal` holds the signal number; for example
  SIGTERM gives `status == -15`). The message includes the command line and a
  stderr excerpt. `Result#success?` is `status == 0`.
- `Rayweave::DocumentError < StandardError`: `path`, `line`, `column`,
  `reason`; YAML parse/read/write failures in `Document` and `YAML`, and
  `Result#document` failures.
- `Rayweave::GateError < StandardError`: raised by `Rayweave.gate`.
- Ruby `ArgumentError` for unknown keywords / unsupported CSV options;
  `LoadError` for out-of-root or unsupported `require`; `RuntimeError` for
  writing read-only `ENV`; other Ruby errors for script mistakes.

### 5.5 Generic plots (`Rayweave.plot`)

`Rayweave.plot(spec, output: nil, embed_document: false, document: nil, scale: 1.0)`
draws a 2D graph with the Go `internal/graph/plot` builder and the existing
gg/gg-svg renderer. It does not invoke an external plotting program and does not
read CSV files itself: a macro reads CSV with the default `CSV` library (or
builds arrays/hashes from any other source) and passes the resulting data.

The plot spec is a Hash (String or Symbol keys):

```ruby
rows = CSV.read("data.csv", headers: true).rows.map { |r| r.to_h }

Rayweave.plot(
  {
    title: "Line chart",
    width: 1000,
    columns: 1,
    legend: true,
    panels: [
      {
        title: "Field 0",
        x_label: "r", x_unit: "mm",
        y_label: "OPD", y_unit: "mm",
        series: [
          { data: rows, x: "r", y: "opd", label: "field 0", color: "#1f77b4" }
        ]
      }
    ]
  },
  output: "chart.svg",
  embed_document: true
)
```

- **Series / scatter data** accepts `points: [[x, y], ...]` or `data:` plus
  `x:` / `y:` selectors. `data` may be an Array of Arrays (selectors are
  0-based Integer indices) or an Array of Hashes (selectors are String/Symbol
  keys). Integer/Float and numeric Strings are accepted; invalid values, missing
  keys/columns and non-finite numbers raise `ArgumentError` with the row context.
- **Line series** support `label`, `color`, `width`, `dash`, and optional
  `marker` (`square` / `circle` / `triangle` / `cross`) with `marker_size`.
- **Scatter series** support `label`, `color`, `radius`, and `marker` (default
  `circle`). Colors may be hex (`#rgb`, `#rrggbb`, `#rrggbbaa`) or basic names
  (`red`, `blue`, `green`, `orange`, `purple`, `gray`, ...); omitted colors use
  a built-in palette.
- **Heatmap** accepts either `values: [[...], ...]` (row 0 is at `y0`, bottom;
  `nil` cells are blank) with optional `x0`, `y0`, `dx`, `dy` (defaults
  0/0/1/1), or `data:` rows with `x:`, `y:` and `value:` selectors on a regular
  grid (non-uniform spacing or duplicate points raise `ArgumentError`).
  `palette:` is `sequential`/`pseudo` (default) or `diverging`;
  `colorbar: false` hides the scale; `min:`/`max:` override the automatic range
  (both must be set).
- **Axes** (`x_label`, `y_label`, `x_unit`, `y_unit`, `x_range`, `y_range`) use
  automatic nice ranges/ticks from the data when ranges are omitted. Panels
  share the graph legend; multiple panels use `columns:`.
- **Output**: `output:` omitted returns the SVG String; `output: "file.svg"`
  writes SVG atomically and returns `true`; `output: "file.png"` writes PNG
  (`scale:` sets the raster scale) and returns `true`.
- **Document embedding**: `embed_document: true` embeds the default Document;
  `embed_document: doc` (or `document: doc`) embeds that Document in the SVG
  `<metadata>` block (using the same `svgmeta` format as `plot`/`graph`).
  PNG output ignores embedding. SVG returned without an embed option contains no
  document metadata.

## 6. Examples

### 6.1 Pipeline and diagram

```ruby
doc = Rayweave.load("us2645157-input.yaml")

doc.chief(clear_aperture: true, ray_fan: true)
   .trace
   .plot(output: "run-demo.png")

doc.graph(:spot, output: "run-demo-spot.png")
```

### 6.2 Optimization, vignette, reports and gates

```ruby
Rayweave.suppress_document_output!   # reports use stdout instead of auto YAML
doc = Rayweave.load("us2645157-degraded-input.yaml")
log = "optimize-demo-log.jsonl"

opt  = doc.optimize(verbose: true, log: log)
opt.save("optimize-demo-result.yaml")

vign = opt.vignette(iterations: 3, min_glass_path: 0.5)
vign.save("optimize-demo-vignette.yaml")

rms = vign.chief.dig("chief_rays", 0, "spot_stats", "rms_r")
Rayweave.gate("on-axis RMS < 0.3 mm") { rms < 0.3 }
puts format("on-axis RMS = %.4f mm\n", rms)
```

### 6.3 Editing an input document (`yq` replacement)

```ruby
doc = Rayweave.load("wavefront-demo.yaml")
doc["configs"][0]["surfaces"].last["decenter"][0]["shift"][2] = defocus
doc.config(0).surface(7).diameter = 12.0
doc.save("wavefront-demo-defocused.yaml")
```

### 6.4 Argument parsing

```ruby
lens_name = "us2645157-input.yaml"
clean = false
chart = false
while (arg = ARGV.shift)
  case arg
  when "--clean" then clean = true
  when "--chart" then chart = true
  when "--lens"  then lens_name = ARGV.shift
  else
    warn "Unknown option: #{arg}"
    Rayweave.exit(1)
  end
end
```

## 7. External commands and deferred work

The macro VM cannot execute arbitrary OS commands, and this specification does
not add a shell executor. Consequences for the sample rewrite:

- `yq` is unnecessary: input edits use `Document`/`Surface` APIs.
- `awk`, `sed`, `grep`, `bc`, `cut`, `paste`, `tee`, `cat`, `printf`, and shell
  arithmetic are replaced by Ruby control flow, `String`/`Enumerable` methods,
  `format`, and `File.write`.
- `gnuplot` is not used by Ruby macros. `asphere-demo.rb --chart` draws its
  OPD-overlap, focus-footprint and field-defocus diagnostics through the
  built-in generic `Rayweave.plot` / Go graph renderer; no shell-based plotting
  remains.
- If a future sample needs an external tool that `go-mrbvm` cannot spawn, it
  stays deferred or requires a separate tooling decision; no hidden fallback
  shell execution is added here.

## 8. Compatibility and verification contract

- Every `clispec` flag is reachable through keyword conversion; the drift test
  compares the specs with the prelude. Raw `run`/`cli` covers CLI forms not
  represented in clispec (for example arbitrary positional tokens or future
  flags).
- CLI behavior must not change as part of adding macros: the child process is
  the existing binary, and no command semantics are duplicated in Ruby.
- Sample macros are `samples/*-demo.rb` with `samples/*-input.yaml` /
  `*-input.rb` data; all sample demos are Ruby macros and no bash script
  remains. Parity checks compare Ruby outputs/options with the original bash
  behaviour on generated files and stdout/stderr, excluding timestamps,
  `metadata.tool` build and command provenance, and absolute paths; `--clean`
  must remove exactly the generated files.
- Default `JSON`, `YAML`, and `CSV` are tested without `require` and with the
  compatibility shims, for both `.rb` and compiled `.mrb` scripts; CSV API,
  option validation, and supported limits are covered by tests.
- `.rb` and `.mrb` execution share the same prelude, default libraries, `ARGV`,
  and host API; both paths are covered by parity tests.
- `load` is covered by tests for repeated execution, exact-path extension
  behavior, `.mrb` loading, `wrap=true` constant isolation, SourceFS escape
  rejection, and stdout routing inside loaded files.
- The implementation gates are `go test ./...`, `staticcheck ./...`,
  `GOOS=windows go build ./...`, `GOOS=windows go vet ./...`, plus the sample
  checks described in [`macro-coverage.md`](macro-coverage.md).