package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/onohiroki/go-mrbc/mrbc"
)

func TestMacroCLIHelper(t *testing.T) {
	if os.Getenv("GO_MACRO_HELPER") != "1" {
		return
	}
	var args []string
	_ = json.Unmarshal([]byte(os.Getenv("GO_MACRO_ARGS")), &args)
	os.Args = append([]string{"rayweave"}, args...)
	main()
	os.Exit(0)
}

func runMacroCLI(t *testing.T, dir string, args []string, stdin []byte) (string, string, int) {
	t.Helper()
	raw, _ := json.Marshal(args)
	cmd := exec.Command(os.Args[0], "-test.run=^TestMacroCLIHelper$")
	cmd.Env = append(os.Environ(), "GO_MACRO_HELPER=1", "GO_MACRO_ARGS="+string(raw))
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Stdin = bytes.NewReader(stdin)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	err := cmd.Run()
	exit := 0
	if err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			t.Fatalf("run rayweave macro %v: %v", args, err)
		}
		exit = ee.ExitCode()
	}
	return out.String(), errBuf.String(), exit
}

func writeMacroFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if strings.HasSuffix(name, ".rb") {
		content = "Rayweave.suppress_document_output!\n" + content
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func compileMacroMRB(t *testing.T, source string) []byte {
	t.Helper()
	irep, err := mrbc.Compile(context.Background(), []byte(source), mrbc.Options{FilePath: "test.rb"})
	if err != nil {
		t.Fatal(err)
	}
	data, err := mrbc.Dump(irep)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestMacroCLIInvocationAndPreloads(t *testing.T) {
	dir := t.TempDir()
	writeMacroFile(t, dir, "lib1.rb", `$order = ($order || []) + ["a"]`)
	writeMacroFile(t, dir, "lib2.rb", `$order = ($order || []) + ["b"]`)
	preMRB := filepath.Join(dir, "pre.mrb")
	if err := os.WriteFile(preMRB, compileMacroMRB(t, `$order = ($order || []) + ["m"]`), 0o644); err != nil {
		t.Fatal(err)
	}
	writeMacroFile(t, dir, "script.rb", `
puts "argv=" + ARGV.inspect
puts "order=" + $order.join(",")
puts "zero=" + $0
puts "path=" + Rayweave.script_path
puts "dir=" + Rayweave.script_dir
`)
	out, stderr, exit := runMacroCLI(t, dir, []string{"macro", "-r", "lib1.rb", "--require=lib2.rb", "-r", "pre.mrb", "script.rb", "--flag", "data.rb"}, nil)
	if exit != 0 {
		t.Fatalf("macro failed exit=%d stderr=%s out=%s", exit, stderr, out)
	}
	for _, want := range []string{
		`argv=["--flag", "data.rb"]`,
		"order=a,b,m",
		"zero=script.rb",
		"path=script.rb",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	dirLine := ""
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "dir=") {
			dirLine = strings.TrimPrefix(line, "dir=")
		}
	}
	realExpected, _ := filepath.EvalSymlinks(dir)
	realGot, _ := filepath.EvalSymlinks(dirLine)
	if realExpected != realGot {
		t.Errorf("script_dir = %q (real %q), want %q", dirLine, realGot, realExpected)
	}

	// Everything after SCRIPT is ARGV, including --help.
	writeMacroFile(t, dir, "args.rb", `puts ARGV.inspect`)
	out, stderr, exit = runMacroCLI(t, dir, []string{"macro", "args.rb", "--help"}, nil)
	if exit != 0 || strings.TrimSpace(out) != `["--help"]` || strings.Contains(out, "Usage:") {
		t.Errorf("script --help handling: exit=%d out=%q stderr=%q", exit, out, stderr)
	}

	// Macro --help is handled before running a program.
	out, stderr, exit = runMacroCLI(t, dir, []string{"macro", "--help"}, nil)
	if exit != 0 || !strings.Contains(out, "Usage: rayweave macro") || stderr != "" {
		t.Errorf("macro --help: exit=%d out=%q stderr=%q", exit, out, stderr)
	}
	if strings.Contains(out, "Python") || strings.Contains(out, "py2mrb") {
		t.Errorf("macro --help should not advertise hidden Python support:\n%s", out)
	}

	// -- ends macro options, so a script path beginning with '-' is accepted.
	writeMacroFile(t, dir, "-dash.rb", `puts "dash=" + ARGV.inspect`)
	out, stderr, exit = runMacroCLI(t, dir, []string{"macro", "--", "-dash.rb", "arg"}, nil)
	if exit != 0 || strings.TrimSpace(out) != `dash=["arg"]` {
		t.Errorf("-- script: exit=%d out=%q stderr=%q", exit, out, stderr)
	}

	// Invalid macro options fail before running anything.
	for _, args := range [][]string{
		{"macro", "-r"},
		{"macro", "-r", "-"},
		{"macro", "--require="},
		{"macro", "--bogus", "script.rb"},
	} {
		out, stderr, exit = runMacroCLI(t, dir, args, nil)
		if exit != 1 || strings.TrimSpace(out) != "" || !strings.Contains(stderr, "rayweave[macro]:") {
			t.Errorf("args %v: exit=%d out=%q stderr=%q", args, exit, out, stderr)
		}
	}
}

func TestMacroCLIDefaultDocumentOutput(t *testing.T) {
	dir := t.TempDir()
	write := func(name, src string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("lens.rb", "doc = document\ndoc[\"custom\"] = 42\n")
	out, stderr, exit := runMacroCLI(t, dir, []string{"macro", "lens.rb"}, nil)
	if exit != 0 || !strings.Contains(out, "custom: 42") || stderr != "" {
		t.Errorf("auto output: exit=%d out=%q stderr=%q", exit, out, stderr)
	}

	write("report.rb", "doc = document\nputs \"debug line\"\ndoc[\"custom\"] = 42\n")
	out, stderr, exit = runMacroCLI(t, dir, []string{"macro", "report.rb"}, nil)
	if exit != 0 || !strings.Contains(out, "custom: 42") || strings.Contains(out, "debug line") {
		t.Errorf("mixed output: exit=%d out=%q stderr=%q", exit, out, stderr)
	}
	if !strings.Contains(stderr, "debug line") {
		t.Errorf("mixed stderr missing puts output: %q", stderr)
	}

	write("suppressed.rb", "Rayweave.suppress_document_output!\ndoc = document\nputs \"report line\"\n")
	out, stderr, exit = runMacroCLI(t, dir, []string{"macro", "suppressed.rb"}, nil)
	if exit != 0 || out != "report line\n" || stderr != "" {
		t.Errorf("suppressed output: exit=%d out=%q stderr=%q", exit, out, stderr)
	}
}

func TestMacroCLIStdinAndBytecode(t *testing.T) {
	dir := t.TempDir()
	src := "Rayweave.suppress_document_output!\nputs ARGV.inspect\nputs Rayweave.script_path\nputs Rayweave.script_dir\nputs 42\n"
	out, stderr, exit := runMacroCLI(t, dir, []string{"macro"}, []byte(src))
	if exit != 0 {
		t.Fatalf("stdin source: exit=%d stderr=%s out=%s", exit, stderr, out)
	}
	if !strings.Contains(out, "[]\n-\n") || !strings.Contains(out, "\n42\n") {
		t.Errorf("stdin source output missing expected values:\n%s", out)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) < 3 {
		t.Fatalf("stdin source lines = %q", out)
	}
	realExpected, _ := filepath.EvalSymlinks(dir)
	realGot, _ := filepath.EvalSymlinks(lines[2])
	if realExpected != realGot {
		t.Errorf("stdin script_dir = %q (real %q), want %q", lines[2], realGot, realExpected)
	}

	// '-': read stdin, following tokens are ARGV.
	out, stderr, exit = runMacroCLI(t, dir, []string{"macro", "-", "--clean", "lens.rb"}, []byte("Rayweave.suppress_document_output!\nputs ARGV.inspect\n"))
	if exit != 0 || strings.TrimSpace(out) != `["--clean", "lens.rb"]` {
		t.Errorf("stdin dash: exit=%d out=%q stderr=%q", exit, out, stderr)
	}

	// stdin RITE bytecode.
	mrb := compileMacroMRB(t, "Rayweave.suppress_document_output!\nputs \"byte\"\nputs ARGV.inspect\n")
	out, stderr, exit = runMacroCLI(t, dir, []string{"macro"}, mrb)
	if exit != 0 || !strings.Contains(out, "byte\n[]\n") {
		t.Errorf("stdin bytecode: exit=%d out=%q stderr=%q", exit, out, stderr)
	}
	out, stderr, exit = runMacroCLI(t, dir, []string{"macro", "-", "a"}, mrb)
	if exit != 0 || !strings.Contains(out, "byte\n[\"a\"]\n") {
		t.Errorf("stdin bytecode with args: exit=%d out=%q stderr=%q", exit, out, stderr)
	}

	// stdin bytecode with default libraries and require shims.
	libsMRB := compileMacroMRB(t, `
Rayweave.suppress_document_output!
require "json"
require "yaml"
require "csv"
puts JSON.generate({"a" => 1})
puts YAML.dump({"z" => 1, "a" => 2})
puts CSV.generate { |csv| csv << ["x", "y"] }
`)
	out, stderr, exit = runMacroCLI(t, dir, []string{"macro"}, libsMRB)
	if exit != 0 || !strings.Contains(out, "{\"a\":1}\nz: 1\na: 2\n\nx,y\n") {
		t.Errorf("stdin bytecode libraries: exit=%d out=%q stderr=%q", exit, out, stderr)
	}

	// .mrb file by extension and RITE magic in a non-.mrb file.
	mrbPath := filepath.Join(dir, "main.mrb")
	if err := os.WriteFile(mrbPath, mrb, 0o644); err != nil {
		t.Fatal(err)
	}
	out, stderr, exit = runMacroCLI(t, dir, []string{"macro", "main.mrb", "x"}, nil)
	if exit != 0 || !strings.Contains(out, "byte\n[\"x\"]\n") {
		t.Errorf("mrb file: exit=%d out=%q stderr=%q", exit, out, stderr)
	}
	magicPath := filepath.Join(dir, "magic.rb")
	if err := os.WriteFile(magicPath, mrb, 0o644); err != nil {
		t.Fatal(err)
	}
	out, stderr, exit = runMacroCLI(t, dir, []string{"macro", "magic.rb", "y"}, nil)
	if exit != 0 || !strings.Contains(out, "byte\n[\"y\"]\n") {
		t.Errorf("RITE magic file: exit=%d out=%q stderr=%q", exit, out, stderr)
	}
}

func TestMacroCLIExitAndErrors(t *testing.T) {
	dir := t.TempDir()
	writeMacroFile(t, dir, "exit.rb", "begin\n  Rayweave.exit(7)\nensure\n  puts \"ensured\"\nend\n")
	out, stderr, exit := runMacroCLI(t, dir, []string{"macro", "exit.rb"}, nil)
	if exit != 7 || !strings.Contains(out, "ensured") {
		t.Errorf("macro exit: exit=%d out=%q stderr=%q", exit, out, stderr)
	}

	writeMacroFile(t, dir, "raise.rb", "raise \"boom\"\n")
	out, stderr, exit = runMacroCLI(t, dir, []string{"macro", "raise.rb"}, nil)
	if exit != 1 || !strings.Contains(stderr, "boom") {
		t.Errorf("macro raise: exit=%d out=%q stderr=%q", exit, out, stderr)
	}

	writeMacroFile(t, dir, "gate.rb", "Rayweave.gate(\"bad gate\") { false }\n")
	out, stderr, exit = runMacroCLI(t, dir, []string{"macro", "gate.rb"}, nil)
	if exit != 1 || !strings.Contains(stderr, "GateError") || !strings.Contains(stderr, "bad gate") {
		t.Errorf("macro gate: exit=%d out=%q stderr=%q", exit, out, stderr)
	}

	// A missing preload is a startup error.
	out, stderr, exit = runMacroCLI(t, dir, []string{"macro", "-r", "missing.rb", "exit.rb"}, nil)
	if exit != 1 || !strings.Contains(stderr, "missing.rb") {
		t.Errorf("missing preload: exit=%d out=%q stderr=%q", exit, out, stderr)
	}

	// An unsupported bytecode header reports the offending path as an error.
	bad := filepath.Join(dir, "bad.mrb")
	if err := os.WriteFile(bad, append([]byte("RITE"), make([]byte, 16)...), 0o644); err != nil {
		t.Fatal(err)
	}
	out, stderr, exit = runMacroCLI(t, dir, []string{"macro", "bad.mrb"}, nil)
	if exit != 1 || stderr == "" {
		t.Errorf("bad bytecode: exit=%d out=%q stderr=%q", exit, out, stderr)
	}
}

func TestMacroCLIExtensionShorthand(t *testing.T) {
	dir := t.TempDir()
	writeMacroFile(t, dir, "script.rb", `
puts "argv=" + ARGV.inspect
puts "zero=" + $0
`)
	out, stderr, exit := runMacroCLI(t, dir, []string{"script.rb", "--flag", "x"}, nil)
	if exit != 0 {
		t.Fatalf("macro failed exit=%d stderr=%s out=%s", exit, stderr, out)
	}
	for _, want := range []string{`argv=["--flag", "x"]`, "zero=script.rb"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}

	// Shebang line is accepted (extension dispatch + source shebang stripping).
	shebang := filepath.Join(dir, "tool.rb")
	content := "#!/usr/bin/env rayweave\nRayweave.suppress_document_output!\nputs \"shebang argv=\" + ARGV.inspect\n"
	if err := os.WriteFile(shebang, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
	out, stderr, exit = runMacroCLI(t, dir, []string{shebang, "a", "b"}, nil)
	if exit != 0 {
		t.Fatalf("shebang macro failed exit=%d stderr=%s out=%s", exit, stderr, out)
	}
	if !strings.Contains(out, `shebang argv=["a", "b"]`) {
		t.Errorf("output missing shebang argv:\n%s", out)
	}
}
