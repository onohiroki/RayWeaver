# Embedded Python macro runtime

Visibility policy: Python macro support was added as a hidden feature in
`996e36a`. `rayweave macro --help` and the public macro docs (`docs/macro.md`,
`docs/macro-coverage.md`) intentionally do not mention Python or `py2mrb`.
Do not mention this support in help or documentation until `feat/macro-python`
is merged.

These files are embedded into the RayWeaver binary by `internal/macro/python.go`:

- `pylib.mrb` — py2mrb v0.3.4's `runtime/pylib/pylib.rb` compiled with
  `go-mrbc` v0.3.4 (`PyHostBridge` included);
- `rayweave.mrb` — `internal/macro/rayweave.py` compiled as the precompiled
  Python module `rayweave` with `py2mrb -m rayweave -no-runtime`;
- `python_finish.mrb` — `python_finish.py` compiled with
  `py2mrb -no-runtime`, run after the main program to emit the default
  Document when needed;
- `python_host.rb` / `python_postload.rb` — Ruby bootstrap and host adapters
  compiled at runtime with RayWeaver's existing `go-mrbc` dependency. They also
  contain the native tagged-JSON value converters and a compatibility adapter
  for py2mrb v0.3.4 f-strings with format specs.

Regenerate the Python artifacts from the sibling py2mrb/go-mrbc checkouts:

```sh
# from the RayWeaver repository root
gomrbc -o internal/macro/py/pylib.mrb \
  /path/to/py2mrb/runtime/pylib/pylib.rb
py2mrb -m rayweave -no-runtime -o internal/macro/py/rayweave.mrb \
  internal/macro/rayweave.py
py2mrb -no-runtime -o internal/macro/py/python_finish.mrb \
  internal/macro/py/python_finish.py
```

The wrapper exports more than 50 module globals. Use py2mrb v0.3.4 or newer:
it includes the extended-register jump-offset fix in `internal/compiler/asm.go`
(earlier releases corrupted the generated module accessor's `JMPNOT` operands
above `R255`).
