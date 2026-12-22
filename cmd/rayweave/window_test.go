package main

import (
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func TestCloseStdoutForWindowSendsEOF(t *testing.T) {
	oldOut := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	defer func() {
		if os.Stdout != nil && os.Stdout != oldOut {
			_ = os.Stdout.Close()
		}
		os.Stdout = oldOut
		_ = r.Close()
	}()

	closeStdoutForWindow()
	done := make(chan error, 1)
	go func() {
		_, err := io.ReadAll(r)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("read pipe: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("stdout pipe did not receive EOF")
	}
}

func TestWindowAliveWarningNamesCommand(t *testing.T) {
	oldCmd := currentCmd
	oldErr := os.Stderr
	oldJSONL := stderrJSONL
	oldLog := errLogWriter
	currentCmd = "graph transverse"
	stderrJSONL = false
	errLogWriter = nil
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	warnWindowStaysAlive()
	_ = w.Close()
	os.Stderr = oldErr
	currentCmd = oldCmd
	stderrJSONL = oldJSONL
	errLogWriter = oldLog
	got, err := io.ReadAll(r)
	_ = r.Close()
	if err != nil {
		t.Fatal(err)
	}
	text := string(got)
	if !strings.Contains(text, "rayweave[graph transverse]: Warning: --window") {
		t.Errorf("warning lacks command prefix: %q", text)
	}
	if !strings.Contains(text, "remains alive until the window is closed") {
		t.Errorf("warning does not explain process lifetime: %q", text)
	}
}
