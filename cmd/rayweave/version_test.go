package main

import (
	"strings"
	"testing"
)

func TestFormatVersion(t *testing.T) {
	cases := []struct {
		name    string
		version string
		commit  string
		dirty   bool
		want    string
	}{
		{name: "version and revision", version: "0.1.0", commit: "ed0c5a7d2a1c", want: "0.1.0+ed0c5a7d2a1c"},
		{name: "short revision", version: "0.1.0", commit: "abc1234", want: "0.1.0+abc1234"},
		{name: "long revision is shortened", version: "0.1.0", commit: "ed0c5a7d2a1c0000", want: "0.1.0+ed0c5a7d2a1c"},
		{name: "dirty tree", version: "0.1.0", commit: "ed0c5a7d2a1c", dirty: true, want: "0.1.0+ed0c5a7d2a1c.dirty"},
		{name: "no revision", version: "0.1.0", want: "0.1.0"},
		{name: "no version", commit: "ed0c5a7d2a1c", want: "dev+ed0c5a7d2a1c"},
		{name: "nothing", want: "dev"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := formatVersion(c.version, c.commit, c.dirty); got != c.want {
				t.Fatalf("formatVersion(%q, %q, %t) = %q, want %q", c.version, c.commit, c.dirty, got, c.want)
			}
		})
	}
}

func TestVersionTextUsesCommitOverride(t *testing.T) {
	oldVersion, oldCommit := Version, Commit
	defer func() { Version, Commit = oldVersion, oldCommit }()

	Version = "1.2.3"
	Commit = "deadbeefcafe"
	if got, want := versionText(), "1.2.3+deadbeefcafe"; got != want {
		t.Fatalf("versionText() = %q, want %q", got, want)
	}
}

func TestHelpShowsVersion(t *testing.T) {
	oldVersion, oldCommit := Version, Commit
	defer func() { Version, Commit = oldVersion, oldCommit }()

	Version = "1.2.3"
	Commit = "deadbeefcafe"

	text := captureHelp(t, func() { printHelp("") })
	if want := "Version: 1.2.3+deadbeefcafe\n"; !strings.Contains(text, want) {
		t.Fatalf("top-level help does not contain %q:\n%s", want, text)
	}
}
