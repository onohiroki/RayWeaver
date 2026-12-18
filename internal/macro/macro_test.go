package macro

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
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

func TestBytecodeAndStdin(t *testing.T) {
	dir := t.TempDir()
	src := []byte("puts \"from bytecode\"; puts ARGV.inspect\n")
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
	out, stderr, err = runScript(t, "-", []string{"a", "b"}, nil, "puts ARGV.inspect\n")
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
