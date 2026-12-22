package main

import (
	"io"
	"os"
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
