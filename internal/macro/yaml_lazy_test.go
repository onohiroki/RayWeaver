package macro

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLazyPipelineDocumentPassThrough(t *testing.T) {
	dir := t.TempDir()
	raw := "metadata:\n  tool:\n    name: RayWeaver\n    schema_version: 1\n# keep this comment\nconfigs: []\n"
	helper := filepath.Join(dir, "fake-rayweave")
	helperSrc := "#!/bin/sh\n" +
		"cat > '" + dir + "'/stdin-\"$1\".yaml\n" +
		"printf '%s' '" + strings.ReplaceAll(raw, "'", "'\\''") + "'\n"
	if err := os.WriteFile(helper, []byte(helperSrc), 0o755); err != nil {
		t.Fatal(err)
	}
	script := writeScript(t, dir, "lazy-chain.rb", `
doc = document
a = doc.spot
b = a.chief
STDOUT.write(b.to_yaml)
`)
	var out, errBuf bytes.Buffer
	err := Run(context.Background(), Options{
		Script: script,
		Stdin:  strings.NewReader(""),
		Stdout: &out,
		Stderr: &errBuf,
		Binary: helper,
	})
	if err != nil {
		t.Fatalf("run: %v\nstderr=%s\nout=%s", err, errBuf.String(), out.String())
	}
	if got := out.String(); got != raw {
		t.Fatalf("chained document = %q, want exact raw %q", got, raw)
	}
	chiefIn, err := os.ReadFile(filepath.Join(dir, "stdin-chief.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(chiefIn) != raw {
		t.Fatalf("child stdin = %q, want exact raw %q", string(chiefIn), raw)
	}
}

func TestLazyDocumentMaterializesOnAccess(t *testing.T) {
	dir := t.TempDir()
	raw := "metadata:\n  tool:\n    name: RayWeaver\n    schema_version: 1\n# comment\nconfigs: []\n"
	helper := filepath.Join(dir, "fake-rayweave")
	helperSrc := "#!/bin/sh\n" +
		"cat > /dev/null\n" +
		"printf '%s' '" + strings.ReplaceAll(raw, "'", "'\\''") + "'\n"
	if err := os.WriteFile(helper, []byte(helperSrc), 0o755); err != nil {
		t.Fatal(err)
	}
	rawPath := filepath.Join(dir, "raw.yaml")
	if err := os.WriteFile(rawPath, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	script := writeScript(t, dir, "lazy-access.rb", `
doc = document
a = doc.spot
name = a.dig("metadata", "tool", "name")
puts "name=" + name.to_s
puts "raw=" + (a.to_yaml == File.read("`+rawPath+`")).to_s
`)
	var out, errBuf bytes.Buffer
	err := Run(context.Background(), Options{
		Script: script,
		Stdin:  strings.NewReader(""),
		Stdout: &out,
		Stderr: &errBuf,
		Binary: helper,
	})
	if err != nil {
		t.Fatalf("run: %v\nstderr=%s\nout=%s", err, errBuf.String(), out.String())
	}
	for _, want := range []string{"name=RayWeaver", "raw=true"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output missing %q:\n%s", want, out.String())
		}
	}
}

func TestRubyLargeDocumentLazyParse(t *testing.T) {
	dir := t.TempDir()
	script := writeScript(t, dir, "lazy-large.rb", `
big = "a: 1\nb:\n  - " + ("x" * 250000) + "\n"
doc = Document.parse(big)
puts "source=" + (doc.to_yaml == big).to_s
puts "value=" + doc["b"][0].length.to_s
doc["a"] = 5
out = doc.to_yaml
puts "edit=" + (out.include?("a: 5") && out.include?("x" * 250000)).to_s
begin
  Document.parse("bad: [" + ("x" * 250000))
  puts "invalid=no-error"
rescue Rayweave::DocumentError => e
  puts "invalid=" + (!e.reason.to_s.empty?).to_s
end
`)
	out, stderr, err := runScript(t, script, nil, nil, "")
	if err != nil {
		t.Fatalf("run: %v\nstderr=%s\nout=%s", err, stderr, out)
	}
	for _, want := range []string{"source=true", "value=250000", "edit=true", "invalid=true"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}
