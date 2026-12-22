package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	docschema "github.com/hiroki/rayweaver/internal/schema"
	"gopkg.in/yaml.v3"
)

func TestSchemaCLIIndex(t *testing.T) {
	out, stderr, exit := runCLI(t, []string{"schema"}, "")
	if exit != 0 {
		t.Fatalf("schema exited %d: %s", exit, stderr)
	}
	for _, want := range []string{"Usage: rayweave schema", "chief", "seed", "glass", "stop", "input", "output"} {
		if !strings.Contains(out, want) {
			t.Errorf("schema index lacks %q", want)
		}
	}
}

func TestSchemaCLISubsets(t *testing.T) {
	cases := []struct {
		args  []string
		wants []string
	}{
		{[]string{"schema", "chief"}, []string{`"chief"`, `"configs"`, `"ChiefInput"`}},
		{[]string{"schema", "chief", "output"}, []string{`"chief_rays"`, `"results"`, `"ChiefRayResult"`}},
		{[]string{"schema", "seed", "sweep", "input"}, []string{`"optimization"`, `"SeedConfig"`}},
		{[]string{"schema", "stop", "insert", "output"}, []string{`"stop_insert_result"`, `"StopInsertResult"`}},
		{[]string{"schema", "tmm"}, []string{`"layers"`, `"n_air"`}},
		{[]string{"schema", "tmm", "output"}, []string{`"ts"`, `"input"`}},
	}
	for _, tc := range cases {
		out, stderr, exit := runCLI(t, tc.args, "")
		if exit != 0 {
			t.Errorf("%v exited %d: %s", tc.args, exit, stderr)
			continue
		}
		if !strings.HasSuffix(out, "\n") {
			t.Errorf("%v: output does not end in a newline", tc.args)
		}
		var parsed map[string]any
		if err := json.Unmarshal([]byte(out), &parsed); err != nil {
			t.Errorf("%v: output is not JSON: %v", tc.args, err)
			continue
		}
		if parsed["$schema"] != docschema.Dialect {
			t.Errorf("%v: $schema = %v", tc.args, parsed["$schema"])
		}
		for _, w := range tc.wants {
			if !strings.Contains(out, w) {
				t.Errorf("%v: schema lacks %s", tc.args, w)
			}
		}
	}
}

func TestSchemaCLIGraphAliasesShareSchema(t *testing.T) {
	a, _, exitA := runCLI(t, []string{"schema", "graph", "spot"}, "")
	b, _, exitB := runCLI(t, []string{"schema", "graph", "spot-diagram"}, "")
	if exitA != 0 || exitB != 0 {
		t.Fatalf("graph schemas failed: exit %d / %d", exitA, exitB)
	}
	if a != b {
		t.Error("graph spot and graph spot-diagram produced different schemas")
	}
}

func TestSchemaCLIErrors(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"schema", "plot", "output"}, "no YAML schema"},
		{[]string{"schema", "export", "output"}, "no YAML schema"},
		{[]string{"schema", "import", "input"}, "no YAML schema"},
		{[]string{"schema", "seed"}, "needs a subtopic"},
		{[]string{"schema", "stop"}, "needs a subtopic"},
		{[]string{"schema", "nope"}, "unknown schema topic"},
		{[]string{"schema", "chief", "nonsense"}, "unknown subtopic"},
		{[]string{"schema", "--flag"}, "takes no flags"},
	}
	for _, tc := range cases {
		out, stderr, exit := runCLI(t, tc.args, "")
		if exit == 0 {
			t.Errorf("%v: exited 0 (stdout %q)", tc.args, out)
			continue
		}
		if !strings.Contains(stderr, tc.want) {
			t.Errorf("%v: stderr %q lacks %q", tc.args, stderr, tc.want)
		}
		if strings.TrimSpace(out) != "" {
			t.Errorf("%v: errors must not print a schema on stdout (got %q)", tc.args, out)
		}
	}
}

func TestSchemaHelpIsListed(t *testing.T) {
	out, _, exit := runCLI(t, []string{"--help"}, "")
	if exit != 0 {
		t.Fatalf("--help exited %d", exit)
	}
	if !strings.Contains(out, "schema") {
		t.Error("top-level help does not list schema")
	}
	out, _, exit = runCLI(t, []string{"help", "schema"}, "")
	if exit != 0 || !strings.Contains(out, "rayweave schema") {
		t.Errorf("help schema failed (exit %d): %s", exit, out)
	}
}

// TestSchemaValidatesChiefOutput runs a real command and validates its output
// against the published output schema, exercising the generated result defs
// (not only the input samples).
func TestSchemaValidatesChiefOutput(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "samples", "us2645157-input.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	out, stderr, exit := runCLI(t, []string{"chief"}, string(data))
	if exit != 0 {
		t.Fatalf("chief exited %d: %s", exit, stderr)
	}
	var raw any
	if err := yaml.Unmarshal([]byte(out), &raw); err != nil {
		t.Fatalf("chief output YAML: %v", err)
	}
	cmd, kind, err := docschema.LookupPath("chief/output")
	if err != nil {
		t.Fatal(err)
	}
	schemaBytes, err := docschema.MarshalCommand(cmd, kind)
	if err != nil {
		t.Fatal(err)
	}
	var js jsonschema.Schema
	if err := json.Unmarshal(schemaBytes, &js); err != nil {
		t.Fatal(err)
	}
	res, err := js.Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := res.Validate(normalizeJSONValue(raw)); err != nil {
		t.Errorf("chief output does not validate against the chief output schema: %v", err)
	}
}

func normalizeJSONValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			x[k] = normalizeJSONValue(val)
		}
		return x
	case map[any]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			if s, ok := k.(string); ok {
				out[s] = normalizeJSONValue(val)
			} else {
				b, _ := json.Marshal(k)
				out[string(b)] = normalizeJSONValue(val)
			}
		}
		return out
	case []any:
		for i := range x {
			x[i] = normalizeJSONValue(x[i])
		}
		return x
	default:
		return v
	}
}
