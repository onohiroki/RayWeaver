import sys
import rayweave as rw

mode = sys.argv[1] if len(sys.argv) > 1 else "report"

if mode == "doc":
    doc = rw.document()
    doc["custom"] = {"x": 42}
elif mode == "lazy":
    rw.Rayweave.suppress_document_output()
    big = "a: 1\nb:\n  - " + "x" * 250000 + "\n"
    doc = rw.parse(big)
    print("lazy-get", len(rw.get(doc, "b.0", "")), rw.get(doc, "missing", "fallback"))
    print("lazy-source", doc.to_yaml() == big)
    doc["a"] = 5
    out = rw.to_yaml(doc)
    print("lazy-edit", "a: 5" in out, len(out) > len(big))
    try:
        rw.parse("bad: [" + "x" * 250000)
        print("lazy-invalid", "no-error")
    except Exception as exc:
        print("lazy-invalid", "DocumentError" in str(type(exc)))
elif mode == "plain":
    print("plain report")
elif mode == "mixed":
    doc = rw.document()
    print("debug line")
    doc["custom"] = {"x": 42}
else:
    rw.Rayweave.suppress_document_output()
    print("argv", sys.argv[1:])
    print("script_path", rw.script_path())
    print("script_dir", rw.script_dir())
    print("err line", file=sys.stderr)
    doc = rw.parse("a: 1\nb: [2, 3]\n")
    print("get", rw.get(doc, "b.1"), rw.get(doc, "missing.x", "fallback"))
    rw.set(doc, "a", 9)
    print("yaml", rw.to_yaml(doc).strip().replace("\n", "|"))
    copied = rw.clone(doc)
    rw.set(copied, "a", 10)
    print("clone", rw.get(doc, "a"), rw.get(copied, "a"))
    path = rw.script_dir() + "/py-file.txt"
    with open(path, "w") as handle:
        handle.write("first\n")
    with open(path, "a") as handle:
        handle.write("second\n")
    with open(path) as handle:
        print("file", handle.read().strip().replace("\n", "|"))
    print("exists", rw.exists(path))
    rw.remove(path)
    print("exists_after", rw.exists(path))
    if mode == "exit":
        rw.Rayweave.exit(7)
    if mode == "fail":
        raise ValueError("boom")
