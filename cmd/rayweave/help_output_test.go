package main

import (
	"bytes"
	"io"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/hiroki/rayweaver/internal/clispec"
)

// captureHelp runs fn and returns the text it wrote to stdout.
func captureHelp(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	os.Stdout = w
	var out bytes.Buffer
	done := make(chan struct{})
	go func() {
		defer close(done)
		io.Copy(&out, r)
	}()
	func() {
		defer func() { os.Stdout = old }()
		fn()
	}()
	w.Close()
	<-done
	r.Close()
	return out.String()
}

// TestHelpEndsWithNewline pins the last byte of every help text. A help string
// that ends mid-line — a trailing space instead of the newline, which an
// indented closing backquote leaves behind — puts the cursor off column 0, and
// zsh's PROMPT_SP then prints its "%" end-of-line mark right after the help.
// That mark is the stray "%" seen at the end of "rayweave help optimize",
// "help escape" and "help pso"; the terminal, not the program, draws it.
func TestHelpEndsWithNewline(t *testing.T) {
	// Every subcommand the CLI knows, taken from the flag tables so a new
	// command is covered without editing this test. clispec spells subcommands
	// as "focus mtf" / "optimize snap"; printHelp takes the bare name.
	seen := map[string]bool{"": true} // "" prints the top-level usage
	for _, spec := range clispec.All {
		name := spec.Command
		if i := strings.IndexByte(name, ' '); i >= 0 {
			name = name[:i]
		}
		seen[name] = true
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)

	check := func(what, text string) {
		t.Helper()
		switch {
		case text == "":
			t.Errorf("help %q: no output", what)
		case !strings.HasSuffix(text, "\n"):
			t.Errorf("help %q: does not end with a newline (ends %q)", what, helpTail(text, 40))
		case strings.HasSuffix(text, " \n"):
			t.Errorf("help %q: last line has trailing whitespace (ends %q)", what, helpTail(text, 40))
		}
	}

	for _, name := range names {
		text := captureHelp(t, func() { printHelp(name) })
		check(name, text)
	}
	// stop dispatches on an action rather than a command name.
	for _, action := range []string{"insert", "remove"} {
		text := captureHelp(t, func() { printStopHelp(action) })
		check("stop "+action, text)
	}
}

// helpTail returns the last n bytes of s so a failure shows what the help text
// actually ended with (the offending space, or a missing newline).
func helpTail(s string, n int) string {
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}
