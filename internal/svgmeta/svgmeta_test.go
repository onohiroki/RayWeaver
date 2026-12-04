package svgmeta

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestFlowYAMLRoundTripAndComments(t *testing.T) {
	input := []byte("# file comment\n#\n# second line\nmetadata:\n  tool:\n    name: RayWeaver\nconfigs:\n  - id: c1\n    surfaces:\n      - id: 1\n        curvature: 0.01\n        thickness: 5.0\n")
	flow, comments, err := FlowYAML(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(comments) == 0 {
		t.Fatalf("expected comments, got none")
	}
	if comments[0] != "file comment" || comments[1] != "" || comments[2] != "second line" {
		t.Fatalf("comments=%q", comments)
	}
	for _, c := range comments {
		if strings.HasPrefix(c, "#") {
			t.Fatalf("comment still has #: %q", c)
		}
	}
	var a, b any
	if err := yaml.Unmarshal(input, &a); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(flow, &b); err != nil {
		t.Fatalf("flow YAML did not parse: %v\n%s", err, flow)
	}
	aj, _ := yaml.Marshal(a)
	bj, _ := yaml.Marshal(b)
	if string(aj) != string(bj) {
		t.Fatalf("semantic mismatch\nA:\n%s\nB:\n%s", aj, bj)
	}
	flow2, comments2, err := FlowYAML(flow)
	if err != nil {
		t.Fatal(err)
	}
	if string(flow2) != string(flow) {
		t.Fatalf("not a fixed point:\n%s\n---\n%s", flow, flow2)
	}
	if len(comments2) != 0 {
		t.Fatalf("flow had no comments but got %v", comments2)
	}
}

func TestFlowYAMLPreservesStringScalars(t *testing.T) {
	input := []byte("a: \"00123\"\nb: \"yes\"\nc: \"true\"\n")
	flow, _, err := FlowYAML(input)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := yaml.Unmarshal(flow, &m); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{"a": "00123", "b": "yes", "c": "true"} {
		got, ok := m[k].(string)
		if !ok || got != want {
			t.Fatalf("%s = %#v (%T), want %q", k, m[k], m[k], want)
		}
	}
}

func TestEncodeExtractRoundTrip(t *testing.T) {
	source := []byte("metadata:\n  tool:\n    name: RayWeaver\nconfigs: []\n")
	meta := PlotMeta{SchemaVersion: 1, CreatedAt: "2026-12-04T00:00:00Z", RayweaveVersion: "dev", Attrs: map[string]string{"lens-width": "0.1"}}
	block, err := EncodeMeta(source, []string{"hello", "world"}, meta)
	if err != nil {
		t.Fatal(err)
	}
	svg := []byte(`<?xml version="1.0" encoding="UTF-8"?><svg xmlns="http://www.w3.org/2000/svg" width="1" height="1">` + block + `</svg>`)
	doc, err := Extract(svg)
	if err != nil {
		t.Fatal(err)
	}
	if w := doc.HashWarning(); w != "" {
		t.Fatal(w)
	}
	if len(doc.Comments) != 2 || doc.Comments[0] != "hello" || doc.Comments[1] != "world" {
		t.Fatalf("comments=%v", doc.Comments)
	}
	var a, b any
	if err := yaml.Unmarshal(source, &a); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(doc.YAML, &b); err != nil {
		t.Fatal(err)
	}
	aj, _ := yaml.Marshal(a)
	bj, _ := yaml.Marshal(b)
	if string(aj) != string(bj) {
		t.Fatalf("mismatch\n%s\n%s", aj, bj)
	}
}

func TestExtractNoDocument(t *testing.T) {
	_, err := Extract([]byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`))
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "no embedded RayWeaver document") {
		t.Fatalf("err=%v", err)
	}
}

func TestLooksLikeXML(t *testing.T) {
	if !LooksLikeXML([]byte("<?xml version=\"1.0\"?><svg/>")) {
		t.Fatal("xml")
	}
	if !LooksLikeXML([]byte("\n  <svg/>")) {
		t.Fatal("svg")
	}
	if !LooksLikeXML([]byte("\xef\xbb\xbf<svg/>")) {
		t.Fatal("bom")
	}
	if LooksLikeXML([]byte("metadata:\n  tool: x\n")) {
		t.Fatal("yaml")
	}
}

func TestEscapeText(t *testing.T) {
	got := EscapeText([]byte("a&b<c>d\n\tX"))
	want := "a&amp;b&lt;c&gt;d\n\tX"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}
