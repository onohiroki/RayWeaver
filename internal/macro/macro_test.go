package macro

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/onohiroki/go-mrbc/mrbc"
	"github.com/onohiroki/go-mrbvm/mrbvm"
)

func runScript(t *testing.T, script string, args []string, preloads []string, stdin string) (string, string, error) {
	t.Helper()
	var out, errBuf bytes.Buffer
	err := Run(context.Background(), Options{
		Script:   script,
		Args:     args,
		Preloads: preloads,
		Stdin:    strings.NewReader(stdin),
		Stdout:   &out,
		Stderr:   &errBuf,
		Binary:   "/bin/sh",
	})
	return out.String(), errBuf.String(), err
}

func writeScript(t *testing.T, dir, name, source string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if strings.HasSuffix(name, ".rb") {
		source = "Rayweave.suppress_document_output!\n" + source
	}
	if err := os.WriteFile(p, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDefaultDocumentAndBuilders(t *testing.T) {
	dir := t.TempDir()
	script := writeScript(t, dir, "main.rb", `
doc = document
puts doc.to_yaml
config id: "c1", name: "C1", weight: 1, active: true do |cfg|
  surface 1, 50.0, 8.0, "SK18", 20.0
  surface id: 2, radius: -50.0, thickness: 42.0
  surface id: 3, radius: 0.0, thickness: 0.0, material: :AIR
  field angle_deg: 0.0, weight: 1.0
  wavelength value: 0.00058756, label: :d, weight: 1.0
  cfg["merit"] = { type: "sum", terms: [] }
end
puts JSON.generate(doc.dig("configs", 0, "surfaces"))
puts doc.dig("configs", 0, "active").to_s
`)
	out, stderr, err := runScript(t, script, nil, nil, "")
	if err != nil {
		t.Fatalf("run: %v\nstderr=%s\nout=%s", err, stderr, out)
	}
	for _, want := range []string{
		"name: RayWeaver",
		"schema_version: 1",
		`"id":1`,
		`"type":"sphere"`,
		`"material":"SK18"`,
		`"id":2`,
		`"material":"AIR"`,
		`"id":3`,
		"true",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestDefaultDocumentOutputRouting(t *testing.T) {
	dir := t.TempDir()
	writeRaw := func(name, source string) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}

	// Normal mode: the used default document goes to stdout, while Ruby puts
	// stays on stderr so stdout cannot be polluted by debug/report text.
	script := writeRaw("auto.rb", "doc = document\ndoc[\"custom\"] = {\"x\" => 1}\n")
	out, stderr, err := runScript(t, script, nil, nil, "")
	if err != nil {
		t.Fatalf("auto run: %v stderr=%s", err, stderr)
	}
	if !strings.Contains(out, "custom:") || !strings.Contains(out, "x: 1") {
		t.Errorf("auto stdout missing document:\n%s", out)
	}
	if stderr != "" {
		t.Errorf("auto stderr = %q, want empty", stderr)
	}

	script = writeRaw("puts-with-doc.rb", "doc = document\nputs \"note\"\ndoc[\"custom\"] = 1\n")
	out, stderr, err = runScript(t, script, nil, nil, "")
	if err != nil {
		t.Fatalf("mixed run: %v stderr=%s", err, stderr)
	}
	if !strings.Contains(out, "custom: 1") || strings.Contains(out, "note") {
		t.Errorf("stdout must contain only the document:\n%s", out)
	}
	if !strings.Contains(stderr, "note\n") {
		t.Errorf("puts did not go to stderr: %q", stderr)
	}

	script = writeRaw("puts-only.rb", "puts \"only text\"\n")
	out, stderr, err = runScript(t, script, nil, nil, "")
	if err != nil {
		t.Fatalf("puts-only run: %v stderr=%s", err, stderr)
	}
	if out != "" {
		t.Errorf("puts-only stdout = %q, want empty", out)
	}
	if !strings.Contains(stderr, "only text\n") {
		t.Errorf("puts-only stderr = %q", stderr)
	}

	// Suppression turns off document output and lets Ruby stdout reach stdout.
	script = writeRaw("suppressed.rb", "Rayweave.suppress_document_output!\ndoc = document\nputs \"report\"\nwarn \"diagnostic\"\n")
	out, stderr, err = runScript(t, script, nil, nil, "")
	if err != nil {
		t.Fatalf("suppressed run: %v stderr=%s", err, stderr)
	}
	if out != "report\n" {
		t.Errorf("suppressed stdout = %q, want report\\n", out)
	}
	if !strings.Contains(stderr, "diagnostic\n") || strings.Contains(stderr, "report") {
		t.Errorf("suppressed stderr = %q", stderr)
	}

	// STDOUT/$stdout follow the same routing as Kernel#puts.
	script = writeRaw("streams.rb", "doc = document\nSTDOUT.puts \"const-out\"\n$stdout.puts \"global-out\"\ndoc[\"custom\"] = 1\n")
	out, stderr, err = runScript(t, script, nil, nil, "")
	if err != nil {
		t.Fatalf("streams run: %v stderr=%s", err, stderr)
	}
	if !strings.Contains(out, "custom: 1") || strings.Contains(out, "const-out") || strings.Contains(out, "global-out") {
		t.Errorf("streams stdout must contain only the document:\n%s", out)
	}
	if !strings.Contains(stderr, "const-out\n") || !strings.Contains(stderr, "global-out\n") {
		t.Errorf("STDOUT/$stdout did not go to stderr: %q", stderr)
	}

	script = writeRaw("streams-suppressed.rb", "Rayweave.suppress_document_output!\nSTDOUT.puts \"const-out\"\n$stdout.puts \"global-out\"\n")
	out, stderr, err = runScript(t, script, nil, nil, "")
	if err != nil {
		t.Fatalf("streams suppressed run: %v stderr=%s", err, stderr)
	}
	if out != "const-out\nglobal-out\n" || stderr != "" {
		t.Errorf("streams suppressed stdout=%q stderr=%q", out, stderr)
	}

	// Preload suppression also switches main-script output to stdout.
	pre := writeRaw("pre_suppress.rb", "Rayweave.suppress_document_output!\n")
	main := writeRaw("after_preload.rb", "puts \"from main\"\n")
	out, stderr, err = runScript(t, main, nil, []string{pre}, "")
	if err != nil {
		t.Fatalf("preload suppress run: %v stderr=%s", err, stderr)
	}
	if out != "from main\n" || stderr != "" {
		t.Errorf("preload suppress stdout=%q stderr=%q", out, stderr)
	}

	// Explicit exit does not auto-print a document.
	script = writeRaw("exit-doc.rb", "doc = document\nRayweave.exit(3)\n")
	out, stderr, err = runScript(t, script, nil, nil, "")
	ee, ok := err.(*ExitError)
	if !ok || ee.Code != 3 {
		t.Fatalf("exit doc error = %T %v, want ExitError{3}; stderr=%s", err, err, stderr)
	}
	if out != "" {
		t.Errorf("exit-doc stdout = %q, want empty", out)
	}

	script = writeRaw("exit-zero-doc.rb", "doc = document\nRayweave.exit(0)\n")
	out, stderr, err = runScript(t, script, nil, nil, "")
	ee, ok = err.(*ExitError)
	if !ok || ee.Code != 0 {
		t.Fatalf("exit-zero doc error = %T %v, want ExitError{0}; stderr=%s", err, err, stderr)
	}
	if out != "" {
		t.Errorf("exit-zero stdout = %q, want empty", out)
	}
}

func TestBytecodeAndStdin(t *testing.T) {
	dir := t.TempDir()
	src := []byte("Rayweave.suppress_document_output!\nputs \"from bytecode\"; puts ARGV.inspect\n")
	irep, err := mrbc.Compile(context.Background(), src, mrbc.Options{FilePath: "test.rb"})
	if err != nil {
		t.Fatal(err)
	}
	data, err := mrbc.Dump(irep)
	if err != nil {
		t.Fatal(err)
	}
	mrbPath := filepath.Join(dir, "main.mrb")
	if err := os.WriteFile(mrbPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	out, stderr, err := runScript(t, mrbPath, []string{"x"}, nil, "")
	if err != nil {
		t.Fatalf("mrb run: %v\nstderr=%s", err, stderr)
	}
	if !strings.Contains(out, "from bytecode") || !strings.Contains(out, `["x"]`) {
		t.Fatalf("unexpected mrb output: %q", out)
	}

	// stdin source
	out, stderr, err = runScript(t, "-", []string{"a", "b"}, nil, "Rayweave.suppress_document_output!\nputs ARGV.inspect\n")
	if err != nil {
		t.Fatalf("stdin source: %v\nstderr=%s", err, stderr)
	}
	if !strings.Contains(out, `["a", "b"]`) {
		t.Fatalf("unexpected stdin output: %q", out)
	}

	// stdin bytecode
	out, stderr, err = runScript(t, "-", nil, nil, string(data))
	if err != nil {
		t.Fatalf("stdin mrb: %v\nstderr=%s", err, stderr)
	}
	if !strings.Contains(out, "from bytecode") {
		t.Fatalf("unexpected stdin mrb output: %q", out)
	}
}

func TestPreloadsRequireAndScope(t *testing.T) {
	dir := t.TempDir()
	writeScript(t, dir, "helper.rb", "def helper_value; 42; end\n")
	main := writeScript(t, dir, "main.rb", "require_relative \"helper\"\nputs helper_value\n")
	preload := writeScript(t, dir, "pre.rb", "$preload_runs = ($preload_runs || 0) + 1\n")
	var out, errBuf bytes.Buffer
	err := Run(context.Background(), Options{
		Script:   main,
		Preloads: []string{preload, preload},
		Stdin:    strings.NewReader(""),
		Stdout:   &out,
		Stderr:   &errBuf,
		Binary:   "/bin/sh",
	})
	if err != nil {
		t.Fatalf("run: %v\nstderr=%s", err, errBuf.String())
	}
	if !strings.Contains(out.String(), "42") {
		t.Fatalf("helper output missing: %q", out.String())
	}

	// out-of-root require must fail
	bad := writeScript(t, dir, "bad.rb", "begin\n  require \"../outside\"\nrescue LoadError => e\n  puts \"loaderror\"\nend\n")
	out.Reset()
	errBuf.Reset()
	err = Run(context.Background(), Options{Script: bad, Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errBuf, Binary: "/bin/sh"})
	if err != nil {
		t.Fatalf("bad require run: %v\nstderr=%s", err, errBuf.String())
	}
	if !strings.Contains(out.String(), "loaderror") {
		t.Fatalf("expected LoadError, got %q", out.String())
	}
}

func TestDefaultLibrariesAndErrors(t *testing.T) {
	dir := t.TempDir()
	script := writeScript(t, dir, "libs.rb", `
require "json"
require "yaml"
require "csv"
puts JSON.generate({"a" => 1})
puts YAML.dump({"a" => [1, 2]})
puts CSV.generate { |csv| csv << ["a", "b"]; csv << ["1", "2"] }
p CSV.parse("a,b\n1,2\n")
begin
  YAML.load("a: [1, 2")
rescue Rayweave::DocumentError => e
  puts "document-error"
end
begin
  ENV["X"] = "y"
rescue RuntimeError
  puts "env-readonly"
end
`)
	out, stderr, err := runScript(t, script, nil, nil, "")
	if err != nil {
		t.Fatalf("run: %v\nstderr=%s\nout=%s", err, stderr, out)
	}
	for _, want := range []string{`{"a":1}`, "a,b", "1,2", "document-error", "env-readonly"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output:\n%s", want, out)
		}
	}
}

func TestExitStatus(t *testing.T) {
	dir := t.TempDir()
	script := writeScript(t, dir, "exit.rb", "begin\n  Rayweave.exit(3)\nensure\n  puts \"ensured\"\nend\n")
	out, stderr, err := runScript(t, script, nil, nil, "")
	ee, ok := err.(*ExitError)
	if !ok || ee.Code != 3 {
		t.Fatalf("expected ExitError{3}, got %T %v stderr=%s", err, err, stderr)
	}
	if !strings.Contains(out, "ensured") {
		t.Fatalf("ensure did not run: %q", out)
	}
	_ = mrbvm.Nil
}

func TestToYAMLPreservesOrderAndDocumentErrors(t *testing.T) {
	dir := t.TempDir()
	missingErr := filepath.Join(dir, "no-such-dir", "child.err")
	missingOut := filepath.Join(dir, "no-such-dir", "out.yaml")
	badYAML := writeScript(t, dir, "bad.yaml", "a: [1, 2\n")
	script := writeScript(t, dir, "order-errors.rb", `
doc = Document.parse("z: 1\na: [2, 3]\nm: {q: 4, b: 5}\n")
begin
  doc.save("`+missingOut+`")
rescue => e
  puts "save:" + [e.class, e.path, e.line.inspect, e.column.inspect, !e.reason.to_s.empty?].join("|")
end
begin
  Document.load_file("`+badYAML+`")
rescue => e
  puts "load:" + [e.class, e.path, e.line.to_s, e.column.inspect, !e.reason.to_s.empty?].join("|")
end
doc["z"] = 2
serialized = doc.to_yaml
puts "order:" + [serialized.index("z: 2"), serialized.index("a:"), serialized.index("m:"), serialized.index("q: 4"), serialized.index("b: 5")].map(&:to_s).join(",")
copy = doc.clone
copy["z"] = 3
puts "clone:" + [copy["z"].to_s, doc["z"].to_s, copy.to_yaml.include?("z: 3"), doc.to_yaml.include?("z: 2")].join("|")
orig_doc = Document.parse("z: 1\n")
orig_copy = orig_doc.clone
orig_copy["z"] = 9
puts "clone-orig:" + [orig_doc.to_yaml == "z: 1\n", orig_copy.to_yaml.include?("z: 9")].join("|")
loaded = YAML.load("z: 1\na: [2, 3]\nm: {q: 4, b: 5}\n")
puts "keys:" + loaded.keys.join(",")
puts "dump-order:" + YAML.dump({ "z" => 1, "a" => { "q" => 2, "b" => 3 }, "sym" => :d }).include?("z: 1\na:\n    q: 2\n    b: 3\nsym: d").to_s
begin
  YAML.load("a: [1, 2")
rescue Rayweave::DocumentError => e
  puts "parse:" + [e.line.to_s, e.column.inspect, e.reason.to_s.include?("did not find")].join("|")
end
begin
  doc.run(:paraxial, stderr: "`+missingErr+`")
rescue Rayweave::DocumentError => e
  puts "stderr:" + [e.path == "`+missingErr+`", !e.reason.to_s.empty?, e.line.inspect, e.column.inspect].join("|")
end
`)
	out, stderr, err := runScript(t, script, nil, nil, "")
	if err != nil {
		t.Fatalf("run: %v\nstderr=%s\nout=%s", err, stderr, out)
	}
	wantLines := []string{
		"save:Rayweave::DocumentError|" + missingOut + "|nil|nil|true",
		"load:Rayweave::DocumentError|" + badYAML + "|1|nil|true",
		"order:0,5,24,31,40",
		"clone:3|2|true|true",
		"clone-orig:true|true",
		"keys:z,a,m",
		"dump-order:true",
		"parse:1|nil|true",
		"stderr:true|true|nil|nil",
	}
	for _, want := range wantLines {
		found := false
		for _, line := range strings.Split(out, "\n") {
			if strings.TrimSpace(line) == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("output missing line %q:\n%s", want, out)
		}
	}
}

func TestCSVSubsetContract(t *testing.T) {
	dir := t.TempDir()
	script := writeScript(t, dir, "csv-contract.rb", `
def show(label, value)
  puts label + "=" + JSON.generate(value)
end
def errclass
  yield
  "none"
rescue => e
  e.class.to_s
end

show("basic", CSV.parse("a,b\n1,2\n"))
show("line", CSV.parse_line("a,b"))
show("empty", CSV.parse(""))
show("semi", CSV.parse("a;b\n1;2\n", col_sep: ";"))
show("quote", CSV.parse("'a,b','c''d'\r\n", quote_char: "'", row_sep: "\r\n"))
show("multiline", CSV.parse("a,'b\nc',d\n", quote_char: "'"))
show("blanks", CSV.parse("a,b\n\n1,2\n"))
show("skipblanks", CSV.parse("a,b\n\n1,2\n", skip_blanks: true))
show("trailblank", CSV.parse("a,b\n\n"))
show("genquote", CSV.generate_line(["a,b", "c'd"], quote_char: "'"))
show("genquote2", CSV.generate_line(["a'b", "c"], quote_char: "'"))
show("gencrlf", CSV.generate_line(["a", "b"], row_sep: "\r\n"))
show("gensemi", CSV.generate_line(["a", "b"], col_sep: ";"))
show("genhead", CSV.generate(headers: ["a", "b"], write_headers: true) { |csv| csv << [1, 2] })
show("gennohead", CSV.generate(headers: ["a", "b"]) { |csv| csv << [1, 2] })
show("malformed", [
  errclass { CSV.parse("a,\"b\n") },
  errclass { CSV.parse("a,b\"c\n") },
  errclass { CSV.parse("\"a\"x,b\n") }
])
show("badopts", [
  errclass { CSV.parse("a\n", col_sep: "::") },
  errclass { CSV.parse("a\n", quote_char: "''") },
  errclass { CSV.parse("a\n", quote_char: ",") },
  errclass { CSV.parse("a\n", row_sep: ";") },
  errclass { CSV.parse("a\n", headers: "A") },
  errclass { CSV.parse("a\n", converters: :date) },
  errclass { CSV.parse("a\n", converters: 123) },
  errclass { CSV.parse("a\n", bogus: 1) },
  errclass { CSV.generate(skip_blanks: true) { |csv| } },
  errclass { CSV.generate_line(["a"], headers: []) },
  errclass { CSV.open("x", "r+") }
])

table = CSV.parse("A,B\n1,2\n3,4\n", headers: true)
table[0]["A"] = "9"
show("table", [table.headers, table.length, table.size, table.to_a, table[0]["A"], table[0][:B], table["A"], table[1]["B"], table[0].to_h["B"]])
provided = CSV.parse("1,2\n3,4\n", headers: ["x", "y"], header_converters: :symbol)
show("provided", [provided.headers.map { |h| h.to_s }, provided.to_a, provided[:x], provided[0][:y]])
down = CSV.parse(" A , B \n1,2\n", headers: true, header_converters: [:strip, :downcase])
show("hconv", [down.headers, down[0]["a"], down[0]["b"]])
customh = CSV.parse("A,B\n1,2\n", headers: true, header_converters: ->(h) { h.downcase })
show("hconv2", [customh.headers, customh[0]["a"]])
reth = CSV.parse("A,B\n1,2\n", headers: true, header_converters: :symbol, return_headers: true)
show("reth", [reth.length, reth.to_a, reth[0].headers.map { |h| h.to_s }, reth[0]["a"], reth[1]["a"]])
reth2 = CSV.parse("1,2\n", headers: ["x", "y"], return_headers: true)
show("reth2", reth2.to_a)

show("convint", CSV.parse("1,01,1.5,a\n", converters: :integer))
show("convfloat", CSV.parse("1,1,1.5,a\n", converters: :float))
show("convfloatclass", CSV.parse("1\n", converters: :float)[0][0].class.to_s)
show("convnum", CSV.parse("1,1.5,1e3,a\n", converters: :numeric))
show("convnumclass", CSV.parse("1,1.5\n", converters: :numeric).map { |r| r.map { |v| v.class.to_s } })
show("convorder", CSV.parse("1,2.5,x\n", converters: [:integer, :float]))
show("convcustom", CSV.parse("1,2\n", converters: ->(f) { f == "1" ? nil : "X" }))
info_conv = ->(f, info) { info[:index].to_s + ":" + info[:line].to_s + ":" + f }
show("convinfo", CSV.parse("a,b\nc,d\n", converters: info_conv))
head_conv = ->(f, info) { info[:header].to_s + "=" + f }
show("convhead", CSV.parse("N,S\n1,x\n", headers: true, converters: head_conv).to_a)

root = `+strconvQuote(dir)+`
p1 = root + "/t1.csv"
p2 = root + "/t2.csv"
CSV.open(p1, "w", headers: ["x", "y"], write_headers: true) { |csv| csv << [1, "a,b"]; csv << ["2", "c"] }
show("openwrite", File.read(p1))
show("openret", CSV.open(p1 + ".ret", "w") { |csv| 123 })
w = CSV.open(p2, "w")
w << ["u", "v"]
w.close
show("writernoblock", File.read(p2))
CSV.open(p2, "a") { |csv| csv << ["w", "z"] }
show("append", File.read(p2))
show("openreadblock", CSV.open(p1, "r", headers: true) { |csv| [csv.headers, csv.read.to_a] })
show("readerread", CSV.open(p1, "r").read)
r = CSV.open(p1, "r", headers: true)
vals = []
r.each { |row| vals << row["x"] }
show("readereach", [vals, r.headers])
show("readmethod", CSV.read(p1, headers: true).to_a)
hit = nil
foreach_ret = CSV.foreach(p1) { |row| hit = row if row[0] == "2" }
show("foreach", [foreach_ret.nil?, hit, CSV.foreach(p1)])
`)
	out, stderr, err := runScript(t, script, nil, nil, "")
	if err != nil {
		t.Fatalf("run: %v\nstderr=%s\nout=%s", err, stderr, out)
	}
	expected := map[string]string{
		"basic":          `[["a","b"],["1","2"]]`,
		"line":           `["a","b"]`,
		"empty":          `[]`,
		"semi":           `[["a","b"],["1","2"]]`,
		"quote":          `[["a,b","c'd"]]`,
		"multiline":      `[["a","b\nc","d"]]`,
		"blanks":         `[["a","b"],[],["1","2"]]`,
		"skipblanks":     `[["a","b"],["1","2"]]`,
		"trailblank":     `[["a","b"],[]]`,
		"genquote":       `"'a,b','c''d'\n"`,
		"genquote2":      `"'a''b',c\n"`,
		"gencrlf":        `"a,b\r\n"`,
		"gensemi":        `"a;b\n"`,
		"genhead":        `"a,b\n1,2\n"`,
		"gennohead":      `"1,2\n"`,
		"malformed":      `["CSV::MalformedCSVError","CSV::MalformedCSVError","CSV::MalformedCSVError"]`,
		"badopts":        `["ArgumentError","ArgumentError","ArgumentError","ArgumentError","ArgumentError","ArgumentError","ArgumentError","ArgumentError","ArgumentError","ArgumentError","ArgumentError"]`,
		"table":          `[["A","B"],2,2,[["9","2"],["3","4"]],"9","2",["9","3"],"4","2"]`,
		"provided":       `[["x","y"],[["1","2"],["3","4"]],["1","3"],"2"]`,
		"hconv":          `[["a","b"],"1","2"]`,
		"hconv2":         `[["a","b"],"1"]`,
		"reth":           `[2,[["A","B"],["1","2"]],["a","b"],"A","1"]`,
		"reth2":          `[["x","y"],["1","2"]]`,
		"convint":        `[[1,1,"1.5","a"]]`,
		"convfloat":      `[[1,1,1.5,"a"]]`,
		"convfloatclass": `"Float"`,
		"convnum":        `[[1,1.5,1000,"a"]]`,
		"convnumclass":   `[["Integer","Float"]]`,
		"convorder":      `[[1,2.5,"x"]]`,
		"convcustom":     `[[null,"X"]]`,
		"convinfo":       `[["0:1:a","1:1:b"],["0:2:c","1:2:d"]]`,
		"convhead":       `[["N=1","S=x"]]`,
	}
	lines := strings.Split(out, "\n")
	seen := map[string]bool{}
	for _, line := range lines {
		idx := strings.Index(line, "=")
		if idx < 0 {
			continue
		}
		key := line[:idx]
		val := line[idx+1:]
		if want, ok := expected[key]; ok {
			if val != want {
				t.Errorf("%s = %s, want %s", key, val, want)
			}
			seen[key] = true
		}
	}
	for key := range expected {
		if !seen[key] {
			t.Errorf("missing output for %s in:\n%s", key, out)
		}
	}
	for _, prefix := range []string{"openwrite=", "openret=", "writernoblock=", "append=", "openreadblock=", "readerread=", "readereach=", "readmethod=", "foreach="} {
		if !strings.Contains(out, prefix) {
			t.Errorf("missing CSV file output %q:\n%s", prefix, out)
		}
	}
	if !strings.Contains(out, `openwrite="x,y\n1,\"a,b\"\n2,c\n"`) {
		t.Errorf("openwrite mismatch:\n%s", out)
	}
	if !strings.Contains(out, `openret=123`) {
		t.Errorf("openret mismatch:\n%s", out)
	}
	if !strings.Contains(out, `writernoblock="u,v\n"`) {
		t.Errorf("writernoblock mismatch:\n%s", out)
	}
	if !strings.Contains(out, `append="u,v\nw,z\n"`) {
		t.Errorf("append mismatch:\n%s", out)
	}
	if !strings.Contains(out, `openreadblock=[["x","y"],[["1","a,b"],["2","c"]]]`) {
		t.Errorf("openreadblock mismatch:\n%s", out)
	}
	if !strings.Contains(out, `readerread=[["x","y"],["1","a,b"],["2","c"]]`) {
		t.Errorf("readerread mismatch:\n%s", out)
	}
	if !strings.Contains(out, `readereach=[["1","2"],["x","y"]]`) {
		t.Errorf("readereach mismatch:\n%s", out)
	}
	if !strings.Contains(out, `readmethod=[["1","a,b"],["2","c"]]`) {
		t.Errorf("readmethod mismatch:\n%s", out)
	}
	if !strings.Contains(out, `foreach=[true,["2","c"],[["x","y"],["1","a,b"],["2","c"]]]`) {
		t.Errorf("foreach mismatch:\n%s", out)
	}
}

func TestGlobCleanAndRequireContracts(t *testing.T) {
	dir := t.TempDir()
	oldCwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(oldCwd)

	writeTree := func(name, content string) {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(name, ".rb") {
			content = "Rayweave.suppress_document_output!\n" + content
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"a.txt", "b.txt", ".hidden.txt", "sub/c.txt", "sub/d.log", "sub/deep/e.txt", "sub/deep/.sec.txt", ".hdir/h.txt"} {
		writeTree(name, "x\n")
	}
	symlinkOK := os.Symlink("a.txt", filepath.Join(dir, "link.txt")) == nil
	dirLinkOK := os.Symlink("sub", filepath.Join(dir, "dirlink")) == nil
	escapedDir := t.TempDir()
	outside := filepath.Join(escapedDir, "outside.rb")
	if err := os.WriteFile(outside, []byte("def outside_value; 99; end\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	escapeOK := os.Symlink(outside, filepath.Join(dir, "escape_link.rb")) == nil
	writeTree("lib/b.rb", "def bval; 2; end\n")
	writeTree("lib/a.rb", "require_relative \"b\"\ndef aval; bval + 1; end\n")
	writeTree("csv.rb", "raise \"stray csv.rb was loaded\"\n")
	writeTree("main.rb", `
require_relative "lib/a"
puts "aval=" + aval.to_s
puts "again=" + require_relative("lib/a").to_s
puts "builtin=" + require("csv").to_s
puts "builtin2=" + require("csv").to_s
puts "csv=" + CSV.respond_to?(:parse).to_s
begin
  load "lib/b.rb"
  puts "load=ok"
rescue LoadError => e
  puts "load=LoadError"
rescue => e
  puts "load=" + e.class.to_s
end
begin
  require_relative "escape_link"
  puts "escape=loaded"
rescue LoadError
  puts "escape=LoadError"
end
$LOAD_PATH.unshift("`+escapedDir+`")
begin
  require "outside"
  puts "loadpath=loaded"
rescue LoadError
  puts "loadpath=LoadError"
end
`)
	out, stderr, err := runScript(t, filepath.Join(dir, "main.rb"), nil, nil, "")
	if err != nil {
		t.Fatalf("require run: %v\nstderr=%s\nout=%s", err, stderr, out)
	}
	for _, want := range []string{"aval=3", "again=false", "builtin=true", "builtin2=false", "csv=true", "load=ok"} {
		if !strings.Contains(out, want) {
			t.Errorf("require output missing %q:\n%s", want, out)
		}
	}
	if symlinkOK && !strings.Contains(out, "escape=LoadError") {
		t.Errorf("symlink escape was not rejected:\n%s", out)
	}
	if escapeOK && !strings.Contains(out, "loadpath=LoadError") {
		t.Errorf("$LOAD_PATH escape was not rejected:\n%s", out)
	}

	globExpected := func() (one, recursive, subRec, absRec string) {
		top := `["a.txt","b.txt"]`
		all := `["a.txt","b.txt","sub/c.txt","sub/deep/e.txt"]`
		if symlinkOK {
			top = `["a.txt","b.txt","link.txt"]`
			all = `["a.txt","b.txt","link.txt","sub/c.txt","sub/deep/e.txt"]`
		}
		return top, all, `["sub/c.txt","sub/deep/e.txt"]`, `["` + filepath.ToSlash(filepath.Join(dir, "sub/c.txt")) + `","` + filepath.ToSlash(filepath.Join(dir, "sub/deep/e.txt")) + `"]`
	}
	top, all, subRec, absRec := globExpected()
	writeTree("files.rb", `
puts "one=" + JSON.generate(Rayweave.glob("*.txt"))
puts "rec=" + JSON.generate(Rayweave.glob("**/*.txt"))
puts "subrec=" + JSON.generate(Rayweave.glob("sub/**/*.txt"))
puts "absrec=" + JSON.generate(Rayweave.glob("`+filepath.ToSlash(dir)+`/sub/**/*.txt"))
puts "hidden=" + JSON.generate(Rayweave.glob(".*.txt"))
puts "hiddenrec=" + JSON.generate(Rayweave.glob("**/.*.txt"))
puts "bracket=" + JSON.generate(Rayweave.glob("sub/[cd].*"))
puts "missing=" + JSON.generate(Rayweave.glob("no-such-*"))
`)
	out, stderr, err = runScript(t, filepath.Join(dir, "files.rb"), nil, nil, "")
	if err != nil {
		t.Fatalf("glob run: %v\nstderr=%s\nout=%s", err, stderr, out)
	}
	for label, want := range map[string]string{
		"one":       `["a.txt","b.txt","link.txt"]`,
		"rec":       all,
		"subrec":    subRec,
		"absrec":    absRec,
		"hidden":    `[".hidden.txt"]`,
		"hiddenrec": `[".hidden.txt","sub/deep/.sec.txt"]`,
		"bracket":   `["sub/c.txt","sub/d.log"]`,
		"missing":   `[]`,
	} {
		if label == "one" {
			want = top
		}
		if !strings.Contains(out, label+"="+want) {
			t.Errorf("glob %s expected %s, got:\n%s", label, want, out)
		}
	}
	_ = dirLinkOK

	// clean: except exact/glob, directories untouched, symlinks removed not followed
	for _, name := range []string{"keep.tmp", "rm1.tmp", "rm2.tmp", "dir.tmp/inside.tmp", "sub2/keep.log", "sub2/drop.log", "x1.dat", "x2.dat"} {
		writeTree(name, "x\n")
	}
	cleanLinkOK := os.Symlink("keep.tmp", filepath.Join(dir, "slink.tmp")) == nil
	writeTree("clean.rb", `
puts "clean1=" + Rayweave.clean(["keep.tmp", "missing.tmp"], globs: ["*.tmp", "sub2/*.log"], except: ["keep.tmp", "sub2/keep.log"]).to_s
puts "exists=" + [File.exist?("keep.tmp"), File.exist?("rm1.tmp"), File.exist?("rm2.tmp"), File.exist?("slink.tmp"), File.exist?("sub2/keep.log"), File.exist?("sub2/drop.log"), File.exist?("dir.tmp"), File.exist?("dir.tmp/inside.tmp")].join(",")
puts "clean2=" + Rayweave.clean(globs: ["*.dat"], except: ["x1*"]).to_s
puts "dat=" + [File.exist?("x1.dat"), File.exist?("x2.dat")].join(",")
`)
	out, stderr, err = runScript(t, filepath.Join(dir, "clean.rb"), nil, nil, "")
	if err != nil {
		t.Fatalf("clean run: %v\nstderr=%s\nout=%s", err, stderr, out)
	}
	wantClean1 := 3
	if cleanLinkOK {
		wantClean1 = 4
	}
	if !strings.Contains(out, "clean1="+strconv.Itoa(wantClean1)) {
		t.Errorf("clean1 mismatch:\n%s", out)
	}
	wantExists := "exists=true,false,false,false,true,false,true,true"
	if !cleanLinkOK {
		// slink.tmp was not created, so File.exist? is false as well; same result.
	}
	if !strings.Contains(out, wantExists) {
		t.Errorf("clean exists mismatch:\n%s", out)
	}
	if !strings.Contains(out, "clean2=1") || !strings.Contains(out, "dat=true,false") {
		t.Errorf("clean except glob mismatch:\n%s", out)
	}

	// preload symlink/duplicate paths run once; ARGV is shared with the script.
	pre := filepath.Join(dir, "pre.rb")
	if err := os.WriteFile(pre, []byte("$pre_runs = ($pre_runs || 0) + 1\n$pre_argv = ARGV.dup\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	preLink := filepath.Join(dir, "pre_link.rb")
	if err := os.Symlink(pre, preLink); err != nil {
		// Skip only the symlink dedupe detail; duplicate paths still checked.
		preLink = pre
	}
	preMain := filepath.Join(dir, "pre_main.rb")
	if err := os.WriteFile(preMain, []byte("Rayweave.suppress_document_output!\nputs \"pre=#{$pre_runs.to_s}:#{$pre_argv.inspect}:#{ARGV.inspect}\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var preOut, preErr bytes.Buffer
	err = Run(context.Background(), Options{
		Script:   preMain,
		Args:     []string{"a", "--flag"},
		Preloads: []string{pre, preLink, filepath.Join(dir, ".", "pre.rb")},
		Stdin:    strings.NewReader(""),
		Stdout:   &preOut,
		Stderr:   &preErr,
		Binary:   "/bin/sh",
	})
	if err != nil {
		t.Fatalf("preload run: %v\nstderr=%s\nout=%s", err, preErr.String(), preOut.String())
	}
	if !strings.Contains(preOut.String(), `pre=1:["a", "--flag"]:["a", "--flag"]`) {
		t.Errorf("preload dedupe/ARGV mismatch: %q", preOut.String())
	}
}

func TestYAMLNonFiniteFloats(t *testing.T) {
	dir := t.TempDir()
	script := writeScript(t, dir, "nonfinite.rb", `
doc = Document.parse("a: .inf\nb: -.inf\nc: .nan\nd: 1.5\n")
puts "parsed=" + [doc["a"].to_s, doc["b"].to_s, doc["c"].to_s, doc["d"].to_s].join("|")
yaml = doc.to_yaml
puts "yaml=" + [yaml.include?("a: .inf"), yaml.include?("b: -.inf"), yaml.include?("c: .nan")].join("|")
puts "load=" + [YAML.load("x: .inf")["x"].to_s, YAML.load("x: .nan")["x"].nan?.to_s].join("|")
dump = YAML.dump({"p" => 1.0 / 0.0, "m" => -1.0 / 0.0, "n" => 0.0 / 0.0})
puts "dump=" + [dump.include?("p: .inf"), dump.include?("m: -.inf"), dump.include?("n: .nan")].join("|")
`)
	out, stderr, err := runScript(t, script, nil, nil, "")
	if err != nil {
		t.Fatalf("nonfinite run: %v\nstderr=%s\nout=%s", err, stderr, out)
	}
	for _, want := range []string{
		"parsed=Infinity|-Infinity|NaN|1.5",
		"yaml=true|true|true",
		"load=Infinity|true",
		"dump=true|true|true",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("nonfinite output missing %q:\n%s", want, out)
		}
	}
}

func TestPlotMacroAPI(t *testing.T) {
	dir := t.TempDir()
	oldCwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(oldCwd)
	script := writeScript(t, dir, "plot.rb", `
File.write("data.csv", "x,y\n0,0\n1,2\n2,1\n")
table = CSV.read("data.csv", headers: true)
rows = table.rows.map { |r| r.to_h }
svg = Rayweave.plot({
  title: "CSV plot",
  panels: [{
    title: "panel",
    x_label: "x", y_label: "y",
    series: [{ data: rows, x: "x", y: "y", label: "csv" }],
    scatter: [{ data: [[0, 0], [1, 2]], x: 0, y: 1, label: "arr", marker: :triangle }]
  }]
})
puts "svg=" + svg.include?("<svg").to_s + ":" + svg.include?("CSV plot").to_s + ":" + svg.include?("<metadata").to_s
Rayweave.plot({
  title: "Embedded",
  panels: [{ series: [{ points: [[0, 0], [1, 1]], label: "line" }] }]
}, output: "out.svg", embed_document: true)
puts "out=" + File.exist?("out.svg").to_s + ":" + File.read("out.svg").include?("<metadata").to_s
doc = Document.parse("metadata: {tool: {name: DocName}}\nconfigs: []\n")
Rayweave.plot({
  panels: [{ series: [{ points: [[0, 0], [1, 1]], label: "line" }] }]
}, output: "doc.svg", embed_document: doc)
puts "doc=" + File.read("doc.svg").include?("DocName").to_s
rows2 = [
  { x: 0, y: 0, v: 1.0 },
  { x: 1, y: 0, v: 2.0 },
  { x: 0, y: 1, v: 3.0 },
]
Rayweave.plot({
  panels: [{
    title: "map",
    heatmap: { data: rows2, x: :x, y: :y, value: :v, palette: :diverging, colorbar: true }
  }]
}, output: "map.png", scale: 1.5)
puts "png=" + File.exist?("map.png").to_s + ":" + (File.size("map.png") > 100).to_s
begin
  Rayweave.plot({ panels: [{ series: [{ data: [[0, 1]], x: 0 }] }] })
rescue ArgumentError
  puts "argerr"
end
begin
  Rayweave.plot({ panels: [{ series: [{ points: [[0, "x"]] }] }] })
rescue ArgumentError
  puts "badnum"
end
begin
  Rayweave.plot({ panels: [{ series: [{ points: [[0, 1]] }] }] }, output: "x.txt")
rescue Rayweave::PlotError
  puts "ploterr"
end
`)
	out, stderr, err := runScript(t, script, nil, nil, "")
	if err != nil {
		t.Fatalf("plot macro run: %v\nstderr=%s\nout=%s", err, stderr, out)
	}
	for _, want := range []string{
		"svg=true:true:false",
		"out=true:true",
		"doc=true",
		"png=true:true",
		"argerr",
		"badnum",
		"ploterr",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("plot output missing %q:\n%s", want, out)
		}
	}
}

func TestLoadSemantics(t *testing.T) {
	dir := t.TempDir()
	writeRaw := func(name, source string) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	writeRaw("load_helper.rb", "$load_count = ($load_count || 0) + 1\nLOAD_CONST = \"loaded\"\ndef loaded_value; \"v\" + $load_count.to_s; end\nputs \"helper-run-#{$load_count}\"\n")
	script := writeScript(t, dir, "load_main.rb", `
load "load_helper.rb"
first = [$load_count, loaded_value]
load "load_helper.rb"
second = [$load_count, loaded_value]
puts "counts=" + first[0].to_s + "," + second[0].to_s
puts "values=" + first[1] + "," + second[1]
begin
  load "load_helper"
rescue LoadError
  puts "noext=LoadError"
end
begin
  load "/etc/passwd"
rescue LoadError
  puts "abs=LoadError"
end
begin
  load "../outside.rb"
rescue LoadError
  puts "escape=LoadError"
end
puts "yaml=" + YAML.load("a: 1")["a"].to_s
`)
	out, stderr, err := runScript(t, script, nil, nil, "")
	if err != nil {
		t.Fatalf("load run: %v\nstderr=%s\nout=%s", err, stderr, out)
	}
	for _, want := range []string{
		"helper-run-1", "helper-run-2",
		"counts=1,2", "values=v1,v2",
		"noext=LoadError", "abs=LoadError", "escape=LoadError", "yaml=1",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("load output missing %q:\n%s", want, out)
		}
	}

	// load accepts .mrb bytecode.
	irep, err := mrbc.Compile(context.Background(), []byte("def byte_loaded; \"byte\"; end\n"), mrbc.Options{FilePath: "load_byte.rb"})
	if err != nil {
		t.Fatal(err)
	}
	bytecode, err := mrbc.Dump(irep)
	if err != nil {
		t.Fatal(err)
	}
	writeRaw("load_byte.mrb", string(bytecode))
	script = writeScript(t, dir, "load_mrb.rb", "load \"load_byte.mrb\"\nputs \"byte=\" + byte_loaded.to_s\n")
	out, stderr, err = runScript(t, script, nil, nil, "")
	if err != nil {
		t.Fatalf("load mrb run: %v\nstderr=%s\nout=%s", err, stderr, out)
	}
	if !strings.Contains(out, "byte=byte") {
		t.Errorf("load mrb output missing byte=byte:\n%s", out)
	}

	// wrap=true keeps the loaded constants isolated from the main scope.
	writeRaw("wrap_helper.rb", "WRAP_CONST = \"inside\"\n")
	script = writeScript(t, dir, "load_wrap.rb", `
load "wrap_helper.rb", true
begin
  puts "wrap_const=" + WRAP_CONST
rescue NameError
  puts "wrap_const=isolated"
end
`)
	out, stderr, err = runScript(t, script, nil, nil, "")
	if err != nil {
		t.Fatalf("load wrap run: %v\nstderr=%s\nout=%s", err, stderr, out)
	}
	if !strings.Contains(out, "wrap_const=isolated") {
		t.Errorf("load wrap did not isolate constant:\n%s", out)
	}

	// Loaded files follow the active stdout routing.
	writeRaw("loaded_puts.rb", "puts \"from-loaded\"\n")
	rawMain := writeRaw("loaded_routing.rb", "doc = document\nload \"loaded_puts.rb\"\ndoc[\"custom\"] = 1\n")
	out, stderr, err = runScript(t, rawMain, nil, nil, "")
	if err != nil {
		t.Fatalf("loaded routing run: %v\nstderr=%s\nout=%s", err, stderr, out)
	}
	if !strings.Contains(out, "custom: 1") || strings.Contains(out, "from-loaded") || !strings.Contains(stderr, "from-loaded\n") {
		t.Errorf("loaded puts routing: stdout=%q stderr=%q", out, stderr)
	}
}

func TestRayweaveImport(t *testing.T) {
	dir := t.TempDir()
	lensPath := filepath.Join(dir, "lens.zmx")
	if err := os.WriteFile(lensPath, []byte("ZEMAXDATA\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	argsLog := filepath.Join(dir, "import-args.txt")
	stdinLog := filepath.Join(dir, "import-stdin.txt")
	helper := filepath.Join(dir, "fake-rayweave")
	helperSrc := "#!/bin/sh\n" +
		"printf '%s\\n' \"$@\" > '" + argsLog + "'\n" +
		"cat > '" + stdinLog + "'\n" +
		"printf 'metadata:\\n  tool:\\n    name: RayWeaver\\n    schema_version: 1\\nconfigs:\\n  - id: imported\\n    name: lens\\n'\n"
	if err := os.WriteFile(helper, []byte(helperSrc), 0o755); err != nil {
		t.Fatal(err)
	}
	script := writeScript(t, dir, "import.rb", `
doc = Rayweave.import("lens.zmx", format: :zemax, config_id: "cfg9", no_chief: true)
puts "id=" + doc.dig("configs", 0, "id").to_s
begin
  Rayweave.import("missing.zmx", format: :zemax)
rescue Rayweave::DocumentError => e
  puts "missing=" + (e.path == "missing.zmx").to_s + "|" + (!e.reason.to_s.empty?).to_s
end
begin
  Rayweave.import("lens.zmx")
  puts "format=none"
rescue ArgumentError
  puts "format=ArgumentError"
end
`)
	oldCwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(oldCwd)
	var out, errBuf bytes.Buffer
	err = Run(context.Background(), Options{Script: script, Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errBuf, Binary: helper})
	if err != nil {
		t.Fatalf("run: %v\nstderr=%s\nout=%s", err, errBuf.String(), out.String())
	}
	for _, want := range []string{"id=imported", "missing=true|true", "format=ArgumentError"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("import output missing %q:\n%s", want, out.String())
		}
	}
	argsData, err := os.ReadFile(argsLog)
	if err != nil {
		t.Fatal(err)
	}
	gotArgs := strings.Fields(string(argsData))
	wantArgs := []string{"import", "--format", "zemax", "--config-id", "cfg9", "--no-chief"}
	if !equalStringSlices(gotArgs, wantArgs) {
		t.Errorf("import argv = %#v, want %#v", gotArgs, wantArgs)
	}
	stdinData, err := os.ReadFile(stdinLog)
	if err != nil || string(stdinData) != "ZEMAXDATA\n" {
		t.Errorf("import stdin = %q, err=%v", string(stdinData), err)
	}
}

func strconvQuote(s string) string { return strconv.Quote(s) }

func TestCommandDispatchStderrAndErrors(t *testing.T) {
	dir := t.TempDir()
	argsLog := filepath.Join(dir, "args.txt")
	errPath := filepath.Join(dir, "child-stderr.txt")
	helper := filepath.Join(dir, "fake-rayweave")
	helperSrc := "#!/bin/sh\n" +
		"printf '%s\\n' \"$@\" > '" + argsLog + "'\n" +
		"cat > /dev/null\n" +
		"if [ \"$1\" = \"fail\" ]; then echo 'boom failure' >&2; exit 3; fi\n" +
		"echo 'from child stderr' >&2\n" +
		"printf 'metadata:\\n  tool:\\n    name: RayWeaver\\n    schema_version: 1\\n'\n"
	if err := os.WriteFile(helper, []byte(helperSrc), 0o755); err != nil {
		t.Fatal(err)
	}
	script := writeScript(t, dir, "cmd.rb", `
doc = document
res = doc.run(:paraxial, wavelengths: [0.5, 0.6], wavelength_set: :design, stderr: `+strconvQuote(errPath)+`)
puts res.status
parsed = res.document
puts parsed.dig("metadata", "tool", "name")
puts doc.paraxial.dig("metadata", "tool", "schema_version")
begin
  doc.run(:fail)
rescue Rayweave::CommandError => e
  puts e.status
  puts e.stderr.include?("boom failure")
end
failres = doc.run(:fail, check: false)
puts failres.success?
`)
	var out, errBuf bytes.Buffer
	err := Run(context.Background(), Options{Script: script, Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errBuf, Binary: helper})
	if err != nil {
		t.Fatalf("run: %v\nstderr=%s\nout=%s", err, errBuf.String(), out.String())
	}
	for _, want := range []string{"0", "RayWeaver", "1", "3", "true", "false"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output missing %q:\n%s", want, out.String())
		}
	}
	argsData, err := os.ReadFile(argsLog)
	if err != nil {
		t.Fatal(err)
	}
	// The final invocation is the check:false failed command.
	if got := strings.TrimSpace(string(argsData)); got != "fail" {
		t.Errorf("last child argv = %q, want fail", got)
	}
	stderrData, err := os.ReadFile(errPath)
	if err != nil || !strings.Contains(string(stderrData), "from child stderr") {
		t.Errorf("stderr file = %q, err=%v", string(stderrData), err)
	}
}
