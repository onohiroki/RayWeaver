//go:build !windows

package macro

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestMacroSignalHelper(t *testing.T) {
	if os.Getenv("GO_MACRO_SIGNAL_HELPER") != "1" {
		return
	}
	err := Run(context.Background(), Options{
		Script: os.Getenv("GO_MACRO_SIGNAL_SCRIPT"),
		Binary: os.Getenv("GO_MACRO_SIGNAL_BINARY"),
		Stdin:  strings.NewReader(""),
		Stdout: os.Stdout,
		Stderr: os.Stderr,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

func TestSignalForwardingToChild(t *testing.T) {
	for _, tc := range []struct {
		name   string
		sig    syscall.Signal
		marker string
	}{
		{"SIGINT", syscall.SIGINT, "INT"},
		{"SIGTERM", syscall.SIGTERM, "TERM"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			ready := filepath.Join(dir, "ready")
			marker := filepath.Join(dir, "marker")
			child := filepath.Join(dir, "fake-child")
			childSrc := "#!/bin/sh\n" +
				"cat > /dev/null\n" +
				"trap 'echo INT >> \"" + marker + "\"; exit 0' INT\n" +
				"trap 'echo TERM >> \"" + marker + "\"; exit 0' TERM\n" +
				"echo ready > \"" + ready + "\"\n" +
				"i=0\n" +
				"while [ $i -lt 200 ]; do sleep 0.05; i=$((i + 1)); done\n" +
				"echo TIMEOUT >> \"" + marker + "\"\n" +
				"exit 3\n"
			if err := os.WriteFile(child, []byte(childSrc), 0o755); err != nil {
				t.Fatal(err)
			}
			script := filepath.Join(dir, "script.rb")
			if err := os.WriteFile(script, []byte("Rayweave.suppress_document_output!\ndoc = document\nres = doc.run(:paraxial, check: false)\nputs \"status=\" + res.status.to_s + \" signal=\" + res.signal.to_s\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestMacroSignalHelper$")
			cmd.Env = append(os.Environ(),
				"GO_MACRO_SIGNAL_HELPER=1",
				"GO_MACRO_SIGNAL_SCRIPT="+script,
				"GO_MACRO_SIGNAL_BINARY="+child,
			)
			var out, errBuf bytes.Buffer
			cmd.Stdout = &out
			cmd.Stderr = &errBuf
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(5 * time.Second)
			for {
				if _, err := os.Stat(ready); err == nil {
					break
				}
				if time.Now().After(deadline) {
					_ = cmd.Process.Kill()
					t.Fatalf("child never became ready; out=%s stderr=%s", out.String(), errBuf.String())
				}
				time.Sleep(10 * time.Millisecond)
			}
			if err := cmd.Process.Signal(tc.sig); err != nil {
				_ = cmd.Process.Kill()
				t.Fatalf("signal helper: %v", err)
			}
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
			select {
			case err := <-done:
				if err != nil {
					t.Fatalf("helper exit: %v\nout=%s\nstderr=%s", err, out.String(), errBuf.String())
				}
			case <-time.After(10 * time.Second):
				_ = cmd.Process.Kill()
				t.Fatalf("helper did not exit after %s forwarding\nout=%s\nstderr=%s", tc.name, out.String(), errBuf.String())
			}
			markerData, err := os.ReadFile(marker)
			if err != nil {
				t.Fatalf("marker file: %v (out=%s stderr=%s)", err, out.String(), errBuf.String())
			}
			if !strings.Contains(string(markerData), tc.marker) {
				t.Errorf("child marker = %q, want %s", string(markerData), tc.marker)
			}
			if !strings.Contains(out.String(), "status=0 signal=0") {
				t.Errorf("macro stdout = %q, want status=0 signal=0", out.String())
			}
		})
	}
}

func TestChildSignalStatus(t *testing.T) {
	dir := t.TempDir()
	child := filepath.Join(dir, "fake-signal")
	if err := os.WriteFile(child, []byte("#!/bin/sh\ncat > /dev/null\nkill -TERM $$\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	script := writeScript(t, dir, "status.rb", `
doc = document
begin
  doc.run(:signal)
rescue Rayweave::CommandError => e
  puts "err=" + e.status.to_s + ":" + e.signal.to_s
end
res = doc.run(:signal, check: false)
puts "res=" + res.status.to_s + ":" + res.signal.to_s + ":" + res.success?.to_s
`)
	var out, errBuf bytes.Buffer
	err := Run(context.Background(), Options{Script: script, Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errBuf, Binary: child})
	if err != nil {
		t.Fatalf("run: %v\nstderr=%s\nout=%s", err, errBuf.String(), out.String())
	}
	for _, want := range []string{"err=-15:15", "res=-15:15:false"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output missing %q:\n%s", want, out.String())
		}
	}
}
