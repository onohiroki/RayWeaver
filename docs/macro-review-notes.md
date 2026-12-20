# Ruby macro language — review notes and contracts to fix

Status: working memo for branch `feat/macro` (2026-12-19). These are the
ambiguities and missing contracts found while writing the 18 macro drafts in
`docs/macro-coverage.md` and the Ruby versions of the 24 sample YAML inputs
(now `samples/*-input.yaml` and `samples/*-input.rb`). The review-time questions were decided on 2026-12-19; §3 records the
resolved contracts. The analysis in §1 is retained as background for why each
contract exists. The normative DSL text lives in [`macro.md`](macro.md) and
[`macro-design.md`](macro-design.md).

## 1. Review findings (background; resolutions in §3)

### 1.1 Default Document and lens builders

- **Direct `document` use.** `document["metadata"] = ...` is valid Ruby
  (`document` is a method returning the default `Document`); `doc = document`
  is only an optional local capture. State this explicitly in `macro.md` and
  show a direct-use example (also note that assigning a local variable named
  `document` shadows the method; `Rayweave.document` avoids that).
- **Identity and ordering.** Confirm that `doc = document` before builder calls
  and top-level `glass` / `config` calls all mutate the same default Document
  object, and state the insertion order when top-level `doc["..."] = ...`
  assignments are interleaved with builder calls.
- **Empty Document.** Define what a freshly created default Document is and
  what `to_yaml` emits for it (empty mapping vs empty string), and whether the
  builder ever injects `metadata` automatically (currently it does not; inputs
  without metadata such as `optimize-demo-input.yaml` stay without it).
- **`config` block scope and return value.** Confirm that the block runs with
  a config-builder `self` and that outer local variables are visible inside it
  (the sample scripts use `surface_data.each` inside `config do ... end`).
  Define what `config` accepts besides `id` / `name`: currently `weight`,
  `active`, `merit`, `constraints`, `ray_paths`, `merit_modes`, etc. must be
  assigned afterwards through `doc["configs"][index]`, which is index-based and
  verbose.
- **Builder kwargs and unknown fields.** Decide whether `surface`, `field`,
  and `wavelength` accept arbitrary documented YAML field names as keyword
  arguments, whether a hash argument `surface(hash)` is also accepted (so the
  DSL does not rely on keyword splats such as `surface(**hash)`), and whether
  unknown keys raise or are passed through. The current text says the builder
  does not validate schema; clarify how that interacts with keyword parsing.
- **ID assignment.** `surface` assigns max existing id + 1 when omitted, but
  auto-assignment/duplicate-id behavior for `field` and `wavelength` is not
  specified. Define auto IDs, duplicates, and whether an explicit id is
  recommended for rewrites.
- **`glass` builder coverage.** The current `glass "name", nd:, vd:` form only
  models simple model glasses. Real inputs also carry `type`, `key`, and
  `label`, and one input (`asphere-optimize-spherical-input.yaml`) has a model glass
  without a `name`. Decide whether `glass` accepts full entry hashes / extra
  keys or explicitly document that non-simple catalog entries use `Document`
  tree assignment.
- **`radius` vs `curvature` in builders.** The helper methods
  `set_curvature`/`set_radius` remove the other key, but the builder contract
  for passing both, converting to curvature, or later editing a loaded
  `radius` field is unspecified. Decide whether the builder preserves the
  given YAML key or normalizes to `curvature`.
- **Branching on builder support.** State whether closure locals, `**opts`,
  `surface(**attrs)`, and helper methods inside blocks are guaranteed; the
  hand-written samples rely on keyword splats and `flat_map`/`each` loops and
  need validation in the go-mrbc/go-mrbvm spike.
- **`Document` operations.** Define `Document#parse` / `load_file` error
  classes and messages, `Document#dig` behavior on missing keys and array
  bounds, whether raw Ruby hashes in the VM provide `dig` or scripts must use
  `[]` inside them, `Document#clone` deep-copy and original-byte semantics,
  `Document#save` overwrite/atomic behavior and relative-path base, and
  serialization guarantees (key order, quoting, key/value Symbol
  normalization, comment loss).

### 1.2 Command API and `Result`

- **Complete sub-action/selector audit.** Drafts found `focus mtf` missing from
  the selector table (now documented as `doc.focus(:mtf, **opts)`). Build a
  complete table of every CLI positional selector and sub-action
  (`trace single`, `cam prune`, `stop insert|remove`, `optimize snap`,
  `escape/pso extract`, all `seed` and `glass` actions, all `graph` kinds and
  aliases, `list` targets, `focus mtf`, `psf` output flags) and add a drift
  test against `help.go` / `clispec`.
- **Terminal vs pipeline returns.** Confirm which commands return `Document`
  and which return `Result`; specify that commands that emit pass-through YAML
  on stdout with `-o` (`plot -o`, `graph -o`, `export -o`) are recovered by
  `Result#document`. Define `Result#document` behavior when stdout is not YAML
  (raise which exception, or return `nil`), and define `Result#to_s` (currently
  stdout).
- **`check: false` scope.** Terminal methods and `run`/`cli` can return a
  failed `Result`; pipeline methods must return a Document and always raise on
  non-zero status. State this consistently and document `doc.run(...,
  check: false).stderr` as the way to inspect a failed pipeline command.
- **Child stderr capture.** High-level pipeline methods return only a
  `Document`; stderr is live-forwarded. Sample scripts needing stderr files or
  `Before:`/`After:` merit lines use `doc.run(:optimize, ...).stderr` plus
  `.document`. Decide whether to add a reserved keyword such as `stderr: PATH`
  (tee stderr into a file while still forwarding it and returning a Document)
  or make `run` the documented pattern; also need stderr handling for
  `escape --save/--log`, `psf`, and long-running commands.
- **`list` / `query` data shapes.** `list` returns text by default and YAML
  with `format: :yaml`; `escape-demo` parses
  `doc.list(:global, format: :yaml).document` to read `best_index` / `minima`.
  Define when a method returns `Result`, `String`, or `Document`, and how
  structured `query` results (scalar, rows, YAML, JSONL) are represented.
- **Keyword conversion edge cases.** Specify conversion of `false`/`nil` for
  Bool flags vs explicit `BoolString` false, repeatable list flags vs
  comma-separated lists, clispec aliases, short flags (`-o` → `output`),
  reserved DSL keywords (`check`, future `stderr`, `output`), positional
  argument ordering, and flags not present in `clispec`. Add the clispec drift
  test.
- **Errors and exits.** Define `CommandError` fields/message format and status
  for a child killed by a signal, `GateError`, `ArgumentError` for unknown
  keywords, `Rayweave.exit` inside preloads/`ensure` blocks, and how failed
  `check: false` results interact with `Result#document`.
- **Long runs and signals.** Confirm stderr forwarding, `rwrun` two-stage stop
  behavior, `--save`/`--log` path handling, and whether VM instruction/time
  bounds are configured while a long child command runs.

### 1.3 Standard libraries and `require`

- **JSON.** `JSON` is go-mrbvm's native module and is available without
  `require`. Audit its API against common CRuby calls used in macros
  (`JSON.parse`, `JSON.generate`, `JSON.dump`, `JSON.pretty_generate`,
  `JSON.load` if expected), its error classes, and options such as
  `symbolize_names`; document the supported subset or add thin wrappers.
- **YAML.** Specify full signatures and behavior for `YAML.load`,
  `YAML.safe_load`, `YAML.dump`, and `YAML.load_file`: multi-document input,
  anchors/aliases, timestamps/other non-primitive scalars, error classes,
  dump options/indentation, key order, Symbol handling, and the distinction
  from `Document.load_file` (plain data vs Document wrapper).
- **CSV.** Turn the overview into a concrete contract: exact method signatures
  and return types, block/no-block behavior for `CSV.open` and `CSV.foreach`,
  streaming vs whole-file reads, `headers` modes and `CSV::Table`/`CSV::Row`
  methods, supported `col_sep`/`row_sep`/`quote_char`/converter options and
  limits, error classes, and what unsupported CRuby options raise. No sample
  macro currently exercises CSV directly, so this needs dedicated tests.
- **`require` compatibility shims.** Decide and document the return value and
  load-order semantics of `require 'json'` / `'yaml'` / `'csv'` when the
  modules are pre-registered (first true, repeat false is proposed), whether a
  script can detect the already-loaded state, and how shims interact with
  `$LOAD_PATH`.
- **SourceFS and local libraries.** Specify `require_relative` path resolution
  (subdirectories, `..`, symlinks), whether `$LOAD_PATH` mutation can escape the
  script directory, how built-in shims take precedence over host files, and how
  `load` (if supported) differs from `require`.
- **Preloads (`-r/--require`).** Decide duplicate preload behavior (run twice
  vs deduplicate), relative path base (caller cwd), top-level local scope and
  exception reporting, whether preloads participate in `require` dedupe, and
  whether `-r` may point at a directory or non-source file.
- **Stdin and bytecode edge cases.** Define empty stdin, invalid RITE magic,
  source files with a shebang, `.mrb` extension containing source, stdin with
  `-r` preloads, `$0` / `script_dir` for stdin, and diagnostics for compiled
  files without debug info.
- **Script environment.** Confirm whether `ENV` is available, how `ARGV` may be
  mutated, relative path base for `Rayweave.glob` / `clean` / `mkdir_p`, hidden
  files and symlink behavior, `clean` excluding tracked inputs (or the
  `glob` + `File.delete` skip-list pattern), and availability of `File.open`
  append/block forms and common String/Array helpers used by the drafts.

## 2. Simplification proposals (adopted where reflected in §3)

These are the proposed ways to make the DSL smaller and more predictable.
They are candidates for a spec decision, not yet required for every item.

1. **Give the `config` block a handle and accept config scalar kwargs.**
   Proposed form:

   ```ruby
   config id: "0", name: "nominal", weight: 1, active: true do |cfg|
     surface id: 1, type: :sphere, ...
     cfg["merit"] = { type: "weighted_sum", terms: terms }
   end
   ```

   This removes `cfg = doc["configs"][0]` index bookkeeping seen in almost
   every sample rewrite.
2. **Make direct `document[...]` the primary example.** Keep `doc = document`
   as an optional local capture; avoid documenting two mandatory-looking names.
3. **Builder ergonomics.** Let `glass` accept full catalog entries (including
   `type`/`key`/`label`) or provide a single hash-entry method; let
   `surface`/`field`/`wavelength` accept a hash as an alternative to keyword
   splats; define auto IDs and unknown-key errors; decide whether builders
   normalize `radius` to `curvature`.
4. **One reserved command keyword for captured stderr.** Proposed:
   `stderr: PATH` on all command methods writes a copy of child stderr to PATH
   while still forwarding it live and returning the usual Document/Result.
   That would make `doc.run(:optimize, ...).stderr` unnecessary except for
   unusual raw invocations.
5. **Do not build a DSL for every schema.** Keep geometry builders
   (`glass`, `config`, `surface`, `field`, `wavelength`) and express
   `optimization`, variables, merits, constraints, coating layers, etc. with
   ordinary Ruby hashes/arrays + loops/helpers. The hand-written Ruby versions
   already show that repeated terms, variables, catalog entries and coating
   layers become concise this way (arrays + `map`, `flat_map`, `each`).
6. **Limit new helpers to the top three needs.** Prioritize the `config`
   handle, captured-stderr support, and builder argument/ID rules. Avoid a
   coating DSL, a large collection of convenience methods, or automatic
   merit builders unless a real sample demands them.

## 3. Decided contracts (2026-12-19)

All review-time contract questions have been decided. Implementation should
follow these rules and the normative text in [`macro.md`](macro.md).

| Contract | Decided rule | Status |
|---|---|---|
| Default Document access and identity | `document["..."] = ...` is a first-class direct use; `doc = document` is an optional local capture; `Rayweave.document` is the explicit module alias and cannot be shadowed by a local variable. Top-level builders and direct `document` operations mutate the same default Document. | Decided |
| Default Document initial content | A fresh default Document contains only `metadata.tool` (`name: RayWeaver`, `url: https://github.com/onohiroki/RayWeaver`, `schema_version: 1`). `to_yaml` emits only that metadata block; `configs`/`glass_catalog`/`chief` are not auto-created and `notes`/`version`/`created_at`/`generator`/`command` are not auto-filled. | Decided |
| `config` block form | Config accepts scalar config settings as kwargs or as one settings hash and yields a Config handle (a `cfg` block parameter); both may be combined, hash first with kwargs winning. Complex sections (`merit`, `constraints`, `ray_paths`, `merit_modes`, ...) are assigned through `cfg["..."] = ...`. | Decided |
| Builder argument forms | `surface`, `field`, `wavelength`, `glass`, `config` accept keyword arguments, one settings hash, or both. With both, hash entries are merged first and kwargs override. | Decided |
| Builder unknown keys | Keys not known to the schema are passed through unchanged; the builder does not validate schema. Validation remains with the next RayWeaver command. | Decided |
| ID auto-assignment | `surface`, `field`, and `wavelength` assign `max existing integer id + 1` when `id` is omitted; explicit ids are accepted. Duplicate-id validation is left to the CLI. | Decided |
| `radius` / `curvature`, default type and material in builders | Keys are preserved exactly as given; no conversion, no conflict check. Passing both is passed through to the CLI. When `surface` omits `type`, the builder writes `type: "sphere"` by default; when it omits `material`, it writes `material: "AIR"`. Non-spherical types and non-air materials must be explicit. `diameter` has no default: omitting it keeps the key absent and preserves RayWeaver's fit-managed clear-aperture semantics (not a fixed diameter). | Decided |
| `glass` builder | Both concise `glass "name", nd:, vd:` and complete entry hash/kwargs (`type`, `key`, `label`, optional `name`, ...) are accepted; positional name plus hash/kwargs merge with kwargs winning. | Decided |
| Positional `surface` shorthand | `surface id, radius, thickness, material = "AIR", diameter = nil, **extras` builds the base attributes (`id`, `type: "sphere"`, `radius`, `thickness`, `material: "AIR"`, optional `diameter`) and merges trailing kwargs on top with kwargs winning; `type:` may override the sphere default and `conic`/`coefficients`/`decenter`/`coating` may be passed. Dispatch uses positional form when the first argument is an integer/ID; dedicated `sphere` method is not provided. | Decided |
| `Document#dig` | Accepts String/Symbol keys and Integer array indices. Missing key, out-of-range index, or non-container on the path returns `nil` (never raises). Raw Ruby containers in the tree use `[]`. | Decided |
| `Document.load_file` / `parse` errors | Raise `Rayweave::DocumentError` with `path` / `line` / `column` / `reason`. | Decided |
| `Document#clone` | Deep independent copy including original source bytes and dirty state; edits to clone do not affect the original. | Decided |
| `Document#save` | Writes original bytes if unedited, otherwise `to_yaml`; atomically replaces the file via same-directory temp file; relative path against caller cwd; returns `self`. Read/write/parse failures raise `Rayweave::DocumentError` (`path` / `line` / `column` / `reason`). | Decided |
| `Document#to_yaml` formatting | Preserves tree insertion order, normalizes formatting, drops comments, and stringifies Symbol keys/values. | Decided |
| Default document stdout and suppression | Normal mode routes Ruby `puts`/`print`/`p`/`$stdout` to stderr and prints the used default Document to stdout on normal exit; `Rayweave.suppress_document_output!` disables auto output and routes Ruby stdout to stdout. `warn` stays on stderr; explicit exit/errors skip auto output. | Decided |
| Generic plots | `Rayweave.plot(spec, output:, embed_document:, document:, scale:)` accepts line/scatter/heatmap specs with data as points or `data:` plus `x`/`y` (and `value`) selectors over Arrays of Arrays or Hashes. Go `internal/graph/plot` builds `graph.Graph`; gg/gg-svg renders SVG/PNG; SVG optionally embeds a Document via `svgmeta`. Invalid data raises `ArgumentError`, render/IO failures `PlotError`. | Decided |
| `list` / `query` return type | Always return `Result`; use `.stdout`, `.to_s` (stdout), and `.document` (YAML parse, raising `DocumentError` with argv when not YAML). | Decided |
| `Result#document` failure | Raises `Rayweave::DocumentError`, including command argv where possible. | Decided |
| `check:` scope | Terminal methods and `run`/`cli` accept `check: false` returning a failed `Result`; pipeline methods always raise on non-zero exit because they must return a Document. | Decided |
| Captured stderr | All command methods accept reserved `stderr: PATH`; stderr is live-forwarded and also written to PATH (cwd-relative). Opening/writing failure before spawn raises `Rayweave::DocumentError` (`path` / `reason`). Return type is unchanged. | Decided |
| Sub-action selectors | Every CLI sub-action uses a leading Symbol positional argument (`doc.focus(:mtf, ...)`, `doc.seed(:sweep, ...)`, `doc.graph(:spot, ...)`, `doc.trace(:single, ...)`, ...). Bare defaults are kept where the CLI has one; `graph` requires a kind and `stop`/`seed`/`glass` require their action. Drift tests cover the full selector/alias list. | Decided |
| Keyword conversion / reserved keywords | `check:` and `stderr:` are never forwarded to CLI. Unknown keyword raises `ArgumentError` before spawn. Bool `false`/`nil` omits flag, BoolString emits explicit `true`/`false`, arrays follow clispec repeat/comma forms, short flags use long names, aliases accepted. | Decided |
| `CommandError` and exit status | `CommandError` has `argv`, `status`, `signal`, `stdout`, `stderr`; normal exit codes are integers, signal exits use negative signal number (`SIGTERM` -> `-15`) plus `signal`. Message names the command and stderr excerpt. `Result#success?` is `status == 0`. | Decided |
| `JSON` | go-mrbvm native API (`parse`, `generate`, `dump`, `pretty_generate`, ...) is the documented contract; no extra CRuby wrappers; unsupported methods raise `NoMethodError`. | Decided |
| `YAML` | Only `YAML.load(string)`, `safe_load(string)`, `dump(object)`, `load_file(path)`. Single document, safe data types only, anchors resolved, arbitrary tags rejected, no dump formatting options; errors reuse `Rayweave::DocumentError`. | Decided |
| `CSV` | Common CRuby subset: `parse`/`parse_line`/`read`/`foreach`/`open`/`generate`/`generate_line`, headers/`Table`/`Row`, basic options and converters; unsupported options raise `ArgumentError`, malformed input raises `CSV::MalformedCSVError`. | Decided |
| `require` shims and scope | Embedded `json`/`yaml`/`csv` shims take precedence over host files and cannot be shadowed; `require` returns true first time/false on repeat. Other `require`/`require_relative` loads are restricted to the main script directory (cwd for stdin); `$LOAD_PATH` cannot escape it and out-of-root requests raise `LoadError`. | Decided |
| `load` | Supported under SourceFS; exact path (no extension search), executes every call and returns `true`, accepts `.mrb`/RITE, `wrap=true` isolates constants, and relative paths resolve against the SourceFS root (main script dir, or cwd for stdin). `Load` capability is permitted; `YAML.load` / `Rayweave.load` are unaffected. | Decided |
| Preload `-r/--require` | Explicit paths relative to caller cwd; duplicate resolved real paths execute only once; each preload runs at top level in the same VM, sharing constants/globals/default Document/`ARGV` but not locals; `$0` remains main script; failure reports preload path and aborts startup. | Decided |
| `ENV` | Read-only view of inherited environment via `ENV["NAME"]`; assignment/deletion raises `RuntimeError`. | Decided |
| VM execution limits | Unlimited by default: no instruction, wall-time, memory, or output-byte caps; only the capability sandbox applies. SIGINT/SIGTERM terminate a runaway macro. | Decided |
| Signals and exit codes | SIGINT/SIGTERM are forwarded to the active child (both stages) and the macro waits for it; with no child the normal signal status (130/143) applies. `Rayweave.exit(n)` runs `ensure` blocks then exits n (default 0). Uncaught exceptions/CommandError/GateError exit 1 (child exit codes are not propagated). | Decided |
| `clean` / `glob` / paths | All relative paths are cwd-relative. `Rayweave.glob` supports shell `*` / `?` / `[...]` and recursive `**`, matches dot files only when explicitly dotted, returns lexicographically sorted paths, ignores missing, and does not follow directory symlinks recursively. `clean` deletes existing regular files/symlinks only (never directories; symlink itself is removed), ignores missing, and `except` matches exact paths or globs. | Decided |
| Stdin / bytecode edge cases | Empty stdin is a valid empty Ruby program (exit 0); invalid or unsupported RITE bytecode is a startup error naming the source; `.mrb` with non-RITE data is an error rather than compiled; shebang source is treated as Ruby source; preloads run before stdin program and see `ARGV`; `$0 = "-"` for stdin. | Decided |
| Sample / implementation checks | Use the 18 macro demos and 24 hand-written Ruby data versions as test corpus; validate go-mrbc/go-mrbvm support for keyword splats, `ensure`, `String#sub/scan`, `File.open` append, `Float#nan?`, format specifiers. | Done |

## 4. Related material

- [`macro.md`](macro.md) — target DSL specification
- [`macro-design.md`](macro-design.md) — execution model and CLI decisions
- [`macro-coverage.md`](macro-coverage.md) — feature coverage and sample draft
  findings, including the 18 demo macros and their resolved follow-ups
- `samples/*-input.yaml` / `samples/*-input.rb` — the 24 sample lens inputs in
  YAML and concise Ruby DSL form; `samples/*-demo.rb` are the 18 demo macros
  (the legacy `samples/asphere-demo.bash` remains for gnuplot charts)