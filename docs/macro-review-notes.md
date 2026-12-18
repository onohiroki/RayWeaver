# Ruby macro language — review notes and contracts to fix

Status: working memo for branch `feat/macro` (2026-12-19). These are the
ambiguities and missing contracts found while writing the 18 macro drafts in
`docs/macro-coverage.md` and the hand-written Ruby versions of the 24 sample
YAML inputs in `samples.test.ruby/`. This file is a checklist for discussion
before implementation; where a proposed resolution is marked **proposed**, it
is not yet normative. The current target behavior remains in
[`macro.md`](macro.md) and [`macro-design.md`](macro-design.md).

## 1. Open ambiguities and missing details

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
  without metadata such as `optimize-demo.yaml` stay without it).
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
  `label`, and one input (`asphere-optimize-spherical.yaml`) has a model glass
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

## 2. Simplification proposals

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

## 3. Contracts to fix before implementation

| Contract | Proposed decision / open question | Status |
|---|---|---|
| Default Document direct use and identity | `document["..."]` works directly; `doc = document` is optional; builders mutate the same default Document | Open |
| Builder arguments, IDs, unknown keys, radius/curvature | Accept kwargs plus hash form; define field/wavelength auto IDs; choose unknown-key and shape-key normalization rules | Open |
| `config` block extras and handle | Accept scalar config kwargs and yield a Config handle (proposed simplification) | Open |
| `glass` full catalog entries | Full-entry support or explicitly route non-simple entries to Document tree | Open |
| `Document#dig` / clone / save / parse errors | Specify missing-path returns, deep copy, path resolution/atomicity, error classes | Open |
| Complete command/selector coverage | Audit every CLI sub-action and alias; include `focus mtf`; add drift test | Open |
| `Result` behavior (`document`, `to_s`, `check: false`) | Define non-YAML `document` failure, failed-pipeline inspection, stderr access | Open |
| Captured stderr for commands | Add `stderr: PATH` or formally standardize `doc.run(...).stderr` | Open |
| `list`/`query` return shapes | Define text vs YAML/Document vs scalar/rows behavior | Open |
| Keyword/flag conversion edge cases | Document Bool/BoolString/list/alias/short/positional/reserved cases; test against `clispec` | Open |
| Error classes, messages, signal exit status | Freeze `CommandError`/`GateError`/keyword errors and child-signal status | Open |
| JSON supported API and errors | Audit go-mrbvm `JSON` against the documented CRuby subset | Open |
| YAML full API and errors | Define signatures, multi-doc, aliases/tags, dump formatting, error classes | Open |
| CSV API, options, limits, errors | Write concrete supported subset and tests; no samples currently cover it | Open |
| `require` shims and SourceFS | Define return/dedupe semantics, built-in precedence, relative paths, `$LOAD_PATH` bounds | Open |
| Preload `-r` details | Duplicate handling, relative base, scope, errors, require interaction | Open |
| Stdin/bytecode edge cases | Empty/invalid input, shebang source, `.mrb` mismatch, preload + stdin, `$0`/`script_dir` | Open |
| `ENV`, helpers, `clean` exclusions, Ruby feature support | Confirm availability and document or add minimal host helpers | Open |
| Sample/DSL verification | Use the 18 macro drafts and 24 hand-written Ruby data versions as corpus once runtime exists | Planned |

## 4. Related material

- [`macro.md`](macro.md) — target DSL specification
- [`macro-design.md`](macro-design.md) — execution model and CLI decisions
- [`macro-coverage.md`](macro-coverage.md) — feature coverage and sample draft
  findings, including the 18 macro drafts and their open follow-ups
- `samples.test.ruby/` — hand-written Ruby versions of the 24 sample YAML
  inputs (untracked scratch/test directory at present)