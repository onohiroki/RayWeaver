package macro

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/onohiroki/go-mrbc/bytecode"
)

func pythonFixture(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile("testdata/python_macro.mrb")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func runPythonFixture(t *testing.T, mode string, args ...string) (string, string, error) {
	t.Helper()
	dir := t.TempDir()
	script := pythonFixture(t, dir, "main.mrb")
	all := append([]string{mode}, args...)
	var out, errBuf bytes.Buffer
	err := Run(context.Background(), Options{
		Script: script,
		Args:   all,
		Stdin:  strings.NewReader(""),
		Stdout: &out,
		Stderr: &errBuf,
		Binary: "/bin/sh",
	})
	return out.String(), errBuf.String(), err
}

func TestPythonMacroReportAndIO(t *testing.T) {
	out, stderr, err := runPythonFixture(t, "report", "a", "b")
	if err != nil {
		t.Fatalf("run: %v\nstderr=%s\nout=%s", err, stderr, out)
	}
	for _, want := range []string{
		"argv ['report', 'a', 'b']",
		"get 3 fallback",
		"yaml a: 9|b:|    - 2|    - 3",
		"clone 9 10",
		"file first|second",
		"exists True",
		"exists_after False",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout missing %q:\n%s", want, out)
		}
	}
	if !strings.Contains(stderr, "err line\n") {
		t.Errorf("stderr = %q, want err line", stderr)
	}
}

func TestPythonMacroLazyDocument(t *testing.T) {
	out, stderr, err := runPythonFixture(t, "lazy")
	if err != nil {
		t.Fatalf("run: %v\nstderr=%s\nout=%s", err, stderr, out)
	}
	for _, want := range []string{
		"lazy-get 250000 fallback",
		"lazy-source True",
		"lazy-edit True True",
		"lazy-invalid True",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout missing %q:\n%s", want, out)
		}
	}
}

func TestPythonMacroDefaultDocument(t *testing.T) {
	out, stderr, err := runPythonFixture(t, "doc")
	if err != nil {
		t.Fatalf("run: %v\nstderr=%s\nout=%s", err, stderr, out)
	}
	if !strings.Contains(out, "custom:") || !strings.Contains(out, "x: 42") {
		t.Errorf("stdout missing document:\n%s", out)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
}

func TestPythonMacroPlainReportAndMixedDocument(t *testing.T) {
	out, stderr, err := runPythonFixture(t, "plain")
	if err != nil {
		t.Fatalf("plain run: %v\nstderr=%s", err, stderr)
	}
	if out != "plain report\n" || stderr != "" {
		t.Errorf("plain stdout=%q stderr=%q", out, stderr)
	}

	out, stderr, err = runPythonFixture(t, "mixed")
	if err != nil {
		t.Fatalf("mixed run: %v\nstderr=%s", err, stderr)
	}
	if !strings.Contains(out, "custom:") || strings.Contains(out, "debug line") {
		t.Errorf("mixed stdout should contain only document: %q", out)
	}
	if !strings.Contains(stderr, "debug line\n") {
		t.Errorf("mixed stderr = %q, want debug line", stderr)
	}
}

func TestPythonMacroExitStatus(t *testing.T) {
	_, stderr, err := runPythonFixture(t, "exit")
	ee, ok := err.(*ExitError)
	if !ok || ee.Code != 7 {
		t.Fatalf("exit error = %T %v, want ExitError{7}; stderr=%s", err, err, stderr)
	}
	if !strings.Contains(stderr, "err line\n") {
		t.Errorf("exit stderr = %q, want err line", stderr)
	}
}

func TestPythonMacroCompilePath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake py2mrb shell script is POSIX-only")
	}
	dir := t.TempDir()
	fixture, err := os.ReadFile("testdata/python_macro.mrb")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "fixture.mrb"), fixture, 0o644); err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(dir, "py2mrb")
	script := "#!/bin/sh\nout=\"\"\nwhile [ $# -gt 0 ]; do\n  if [ \"$1\" = \"-o\" ]; then out=\"$2\"; shift 2; else shift; fi\ndone\ncp \"$(dirname \"$0\")/fixture.mrb\" \"$out\"\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	pyPath := filepath.Join(dir, "main.py")
	if err := os.WriteFile(pyPath, []byte("print('source is compiled by py2mrb')\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RAYWEAVER_PY2MRB", fake)
	var out, errBuf bytes.Buffer
	err = Run(context.Background(), Options{
		Script: pyPath,
		Args:   []string{"report"},
		Stdin:  strings.NewReader(""),
		Stdout: &out,
		Stderr: &errBuf,
		Binary: "/bin/sh",
	})
	if err != nil {
		t.Fatalf("run .py: %v\nstderr=%s\nout=%s", err, errBuf.String(), out.String())
	}
	if !strings.Contains(out.String(), "get 3 fallback") {
		t.Errorf("stdout = %q, want fixture output", out.String())
	}
}

func TestPythonMacroRequiresPy2mrb(t *testing.T) {
	t.Setenv("RAYWEAVER_PY2MRB", "/nonexistent/py2mrb")
	dir := t.TempDir()
	path := filepath.Join(dir, "main.py")
	if err := os.WriteFile(path, []byte("print(1)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errBuf bytes.Buffer
	err := Run(context.Background(), Options{
		Script: path,
		Stdin:  strings.NewReader(""),
		Stdout: &out,
		Stderr: &errBuf,
		Binary: "/bin/sh",
	})
	if err == nil || !strings.Contains(err.Error(), "py2mrb") {
		t.Fatalf("err = %v, want py2mrb error", err)
	}
}

func TestClassifyPythonBytecode(t *testing.T) {
	data, err := os.ReadFile("testdata/python_macro.mrb")
	if err != nil {
		t.Fatal(err)
	}
	python, meta, err := classifyPythonBytecode(data)
	if err != nil || !python || meta.Language != "python" || meta.Compiler != "py2mrb" {
		t.Fatalf("classify Python = %v %+v %v", python, meta, err)
	}

	rubyPayload, err := bytecode.EncodeMetadata([]bytecode.MetadataEntry{
		{Key: "language", Value: "ruby"},
		{Key: "compiler", Value: "go-mrbc"},
	})
	if err != nil {
		t.Fatal(err)
	}
	irep := &bytecode.Irep{Nlocals: 1, Nregs: 1, Code: []byte{byte(bytecode.OpRETNIL)}}
	rubyData, err := bytecode.DumpBinaryWithOptions(irep, bytecode.DumpOptions{
		CompilerName: "GMRC",
		Metadata:     rubyPayload,
	})
	if err != nil {
		t.Fatal(err)
	}
	python, meta, err = classifyPythonBytecode(rubyData)
	if err != nil || python || meta.Language != "ruby" {
		t.Fatalf("classify Ruby = %v %+v %v", python, meta, err)
	}
}

func TestStripEmbeddedPythonRuntime(t *testing.T) {
	noop := []byte{byte(bytecode.OpRETNIL)}
	runtimeIrep := &bytecode.Irep{Nlocals: 1, Nregs: 1, Code: noop}
	root := &bytecode.Irep{Nlocals: 1, Nregs: 1, Code: noop, Reps: []*bytecode.Irep{runtimeIrep}}
	data, err := bytecode.DumpBinary(root)
	if err != nil {
		t.Fatal(err)
	}
	stripped, err := stripEmbeddedPythonRuntime(data)
	if err != nil {
		t.Fatal(err)
	}
	got, err := bytecode.ReadBinary(stripped)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Reps) != 1 || len(got.Reps[0].Code) != 1 || got.Reps[0].Code[0] != byte(bytecode.OpRETNIL) {
		t.Fatalf("embedded runtime not replaced: %+v", got.Reps)
	}
}
