package schema

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/hiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

func compile(t *testing.T, s *Schema) *jsonschema.Resolved {
	t.Helper()
	data, err := Marshal(s)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var js jsonschema.Schema
	if err := json.Unmarshal(data, &js); err != nil {
		t.Fatalf("unmarshal into jsonschema.Schema: %v\n%s", err, data)
	}
	res, err := js.Resolve(nil)
	if err != nil {
		t.Fatalf("resolve schema: %v\n%s", err, data)
	}
	return res
}

func yamlValue(t *testing.T, data []byte) any {
	t.Helper()
	var raw any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		t.Fatalf("yaml: %v", err)
	}
	return normalizeYAML(raw)
}

func normalizeYAML(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = normalizeYAML(val)
		}
		return out
	case map[any]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[toString(k)] = normalizeYAML(val)
		}
		return out
	case []any:
		for i := range x {
			x[i] = normalizeYAML(x[i])
		}
		return x
	default:
		return v
	}
}

func toString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func TestEveryCommandBuilds(t *testing.T) {
	if len(commands) == 0 {
		t.Fatal("no commands registered")
	}
	for _, c := range Commands() {
		for _, kind := range []Kind{Input, Output} {
			s, err := c.Build(kind)
			if ae, ok := err.(*AbsentError); ok {
				if ae.Reason == "" {
					t.Errorf("%s %s: AbsentError with no reason", c.Name(), kind)
				}
				continue
			}
			if err != nil {
				t.Errorf("%s %s: %v", c.Name(), kind, err)
				continue
			}
			if s.Schema != Dialect {
				t.Errorf("%s %s: $schema = %q", c.Name(), kind, s.Schema)
			}
			if s.XCommand != c.Name() || s.XKind != string(kind) || s.XSchemaVersion != SchemaVersion {
				t.Errorf("%s %s: annotations = %q %q %d", c.Name(), kind, s.XCommand, s.XKind, s.XSchemaVersion)
			}
			if len(s.Defs) == 0 {
				t.Errorf("%s %s: no $defs", c.Name(), kind)
			}
			compile(t, s)
			data, _ := Marshal(s)
			if !bytes.HasSuffix(data, []byte("\n")) {
				t.Errorf("%s %s: output does not end in newline", c.Name(), kind)
			}
		}
	}
}

func TestCommandSectionsExist(t *testing.T) {
	b := NewBuilder()
	for _, c := range Commands() {
		for _, kind := range []Kind{Input, Output} {
			spec, err := c.Spec(kind)
			if _, absent := err.(*AbsentError); absent {
				continue
			}
			if err != nil {
				t.Fatalf("%s %s: %v", c.Name(), kind, err)
			}
			for _, sec := range spec.Sections {
				if _, ok := b.SectionType(sec); !ok {
					t.Errorf("%s %s: section %q not found in types.Input/Output", c.Name(), kind, sec)
				}
				if sectionDescriptions[sec] == "" {
					t.Errorf("%s %s: section %q has no description", c.Name(), kind, sec)
				}
			}
		}
	}
}

func TestResolve(t *testing.T) {
	cases := []struct {
		words []string
		want  string
		fail  bool
	}{
		{[]string{"chief"}, "chief", false},
		{[]string{"seed", "sweep"}, "seed sweep", false},
		{[]string{"stop", "insert"}, "stop insert", false},
		{[]string{"graph"}, "graph", false},
		{[]string{"graph", "spot"}, "graph spot", false},
		{[]string{"graph", "fan"}, "graph transverse", false},
		{[]string{"graph", "a4"}, "graph sheet", false},
		{[]string{"focus", "mtf"}, "focus", false},
		{[]string{"focus"}, "focus", false},
		{[]string{"trace", "single"}, "trace single", false},
		{[]string{"seed"}, "", true},
		{[]string{"glass"}, "", true},
		{[]string{"stop"}, "", true},
		{[]string{"seed", "nope"}, "", true},
		{[]string{"nope"}, "", true},
		{[]string{}, "", true},
		{[]string{"chief", "single", "extra"}, "", true},
	}
	for _, tc := range cases {
		c, err := Resolve(tc.words...)
		if tc.fail {
			if err == nil {
				t.Errorf("Resolve(%v) = %s, want error", tc.words, c.Name())
			}
			continue
		}
		if err != nil {
			t.Errorf("Resolve(%v): %v", tc.words, err)
			continue
		}
		if c.Name() != tc.want {
			t.Errorf("Resolve(%v) = %q, want %q", tc.words, c.Name(), tc.want)
		}
	}
}

func TestLookupPath(t *testing.T) {
	cases := []struct {
		path string
		name string
		kind Kind
		fail bool
	}{
		{"chief/input", "chief", Input, false},
		{"chief/output", "chief", Output, false},
		{"seed/sweep/input", "seed sweep", Input, false},
		{"stop/insert/output", "stop insert", Output, false},
		{"graph/spot/input", "graph spot", Input, false},
		{"chief", "", "", true},
		{"chief/nope", "", "", true},
		{"chief/output/extra", "", "", true},
	}
	for _, tc := range cases {
		c, kind, err := LookupPath(tc.path)
		if tc.fail {
			if err == nil {
				t.Errorf("LookupPath(%q) = %s %s, want error", tc.path, c.Name(), kind)
			}
			continue
		}
		if err != nil {
			t.Errorf("LookupPath(%q): %v", tc.path, err)
			continue
		}
		if c.Name() != tc.name || kind != tc.kind {
			t.Errorf("LookupPath(%q) = %s %s, want %s %s", tc.path, c.Name(), kind, tc.name, tc.kind)
		}
	}
}

func TestDescriptionsReferenceRealTypesAndFields(t *testing.T) {
	inputFields := yamlFieldsOf(inputType)
	outputFields := yamlFieldsOf(outputType)
	for key := range sectionDescriptions {
		if !inputFields[key] && !outputFields[key] {
			t.Errorf("sectionDescriptions[%q]: no such top-level section", key)
		}
	}
	for key := range typeDescriptions {
		if _, ok := knownTypes[key]; !ok {
			t.Errorf("typeDescriptions[%q]: no such type", key)
		}
	}
	for key := range fieldDescriptions {
		parts := strings.SplitN(key, ".", 2)
		if len(parts) != 2 {
			t.Errorf("fieldDescriptions[%q]: want Type.field", key)
			continue
		}
		ft, ok := knownTypes[parts[0]]
		if !ok {
			t.Errorf("fieldDescriptions[%q]: no such type", key)
			continue
		}
		if !yamlFieldsOf(ft)[parts[1]] {
			t.Errorf("fieldDescriptions[%q]: type %s has no yaml field %q", key, parts[0], parts[1])
		}
	}
	for key := range fieldEnums {
		parts := strings.SplitN(key, ".", 2)
		if len(parts) != 2 {
			t.Errorf("fieldEnums[%q]: want Type.field", key)
			continue
		}
		ft, ok := knownTypes[parts[0]]
		if !ok {
			t.Errorf("fieldEnums[%q]: no such type", key)
			continue
		}
		if !yamlFieldsOf(ft)[parts[1]] {
			t.Errorf("fieldEnums[%q]: type %s has no yaml field %q", key, parts[0], parts[1])
		}
	}
}

// knownTypes indexes every named type reachable from the pipeline document
// types (not only the ones a description mentions).
var knownTypes = func() map[string]reflect.Type {
	out := map[string]reflect.Type{
		"TMMInput":  reflect.TypeOf(types.TMMInput{}),
		"TMMOutput": reflect.TypeOf(types.TMMOutput{}),
	}
	seen := map[reflect.Type]bool{}
	var walk func(reflect.Type)
	walk = func(t reflect.Type) {
		for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Array || t.Kind() == reflect.Map {
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct || seen[t] {
			return
		}
		seen[t] = true
		if t.Name() != "" {
			out[t.Name()] = t
		}
		for i := 0; i < t.NumField(); i++ {
			walk(t.Field(i).Type)
		}
	}
	walk(reflect.TypeOf(types.Input{}))
	walk(reflect.TypeOf(types.Output{}))
	return out
}()

// yamlFieldsOf returns the yaml keys of a struct (inline embedded structs
// flattened) as a set.
func yamlFieldsOf(t reflect.Type) map[string]bool {
	out := map[string]bool{}
	var walk func(reflect.Type)
	walk = func(t reflect.Type) {
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct {
			return
		}
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if f.PkgPath != "" || strings.HasPrefix(f.Name, "Legacy") {
				continue
			}
			tag := f.Tag.Get("yaml")
			if tag == "-" {
				continue
			}
			name, opts := parseYAMLOpts(tag)
			if opts.inline {
				walk(f.Type)
				continue
			}
			if name == "" {
				name = strings.ToLower(f.Name)
			}
			out[name] = true
		}
	}
	walk(t)
	return out
}

func TestValidateSamples(t *testing.T) {
	repo := filepath.Join("..", "..")
	matches, err := filepath.Glob(filepath.Join(repo, "samples", "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) == 0 {
		t.Fatal("no samples found")
	}
	listCmd, err := Resolve("list")
	if err != nil {
		t.Fatal(err)
	}
	s, err := listCmd.Build(Input)
	if err != nil {
		t.Fatal(err)
	}
	validator := compile(t, s)
	for _, path := range matches {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		v := yamlValue(t, data)
		root, ok := v.(map[string]any)
		if !ok {
			t.Logf("%s: not a mapping, skipping", path)
			continue
		}
		// Samples are pipeline documents; an embedded-document SVG is not.
		if len(root) == 0 {
			continue
		}
		if err := validator.Validate(v); err != nil {
			t.Errorf("%s: %v", filepath.Base(path), err)
		}
	}
}
