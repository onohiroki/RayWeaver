package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func exportRubyAndRun(t *testing.T, src []byte, extraArgs ...string) (string, string) {
	t.Helper()
	args := append([]string{"export", "--format", "ruby"}, extraArgs...)
	script, stderr, code := runMacroCLI(t, "", args, src)
	if code != 0 {
		t.Fatalf("export --format ruby failed (exit %d): %s", code, stderr)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "system.rb")
	if err := os.WriteFile(path, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	yamlOut, macroErr, code := runMacroCLI(t, dir, []string{"macro", path}, nil)
	if code != 0 {
		t.Fatalf("macro failed (exit %d): %s\n--- script ---\n%s", code, macroErr, script)
	}
	return script, yamlOut
}

func normalizeRubyExportYAML(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, val := range x {
			out[k] = normalizeRubyExportYAML(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = normalizeRubyExportYAML(val)
		}
		return out
	default:
		return v
	}
}

func stripRubyExportDefaults(v any) any {
	root := normalizeRubyExportYAML(v).(map[string]any)
	if gc, ok := root["glass_catalog"].(map[string]any); ok {
		if entries, ok := gc["entries"].([]any); ok {
			for _, e := range entries {
				if m, ok := e.(map[string]any); ok {
					if s, _ := m["type"].(string); s == "model" {
						delete(m, "type")
					}
				}
			}
		}
	}
	if configs, ok := root["configs"].([]any); ok {
		for _, c := range configs {
			cm, ok := c.(map[string]any)
			if !ok {
				continue
			}
			surfaces, _ := cm["surfaces"].([]any)
			for _, s := range surfaces {
				sm, ok := s.(map[string]any)
				if !ok {
					continue
				}
				if typ, _ := sm["type"].(string); typ == "sphere" {
					delete(sm, "type")
				}
				switch mat := sm["material"].(type) {
				case nil:
					delete(sm, "material")
				case string:
					if strings.EqualFold(mat, "AIR") || mat == "" {
						delete(sm, "material")
					}
				case map[string]any:
					if len(mat) == 0 {
						delete(sm, "material")
					} else if key, _ := mat["key"].(string); len(mat) == 1 {
						if strings.EqualFold(key, "AIR") {
							delete(sm, "material")
						} else {
							// A {key: NAME} material and the bare string NAME reference
							// the same catalog glass; the DSL shorthand writes the string.
							sm["material"] = key
						}
					}
				}
			}
		}
	}
	return root
}

func parseYAMLAny(t *testing.T, data []byte) any {
	t.Helper()
	var v any
	if err := yaml.Unmarshal(data, &v); err != nil {
		t.Fatalf("parse YAML: %v\n%s", err, data)
	}
	return v
}

func TestExportRubyMacroRoundTripSamples(t *testing.T) {
	files := []string{
		"6elements-input.yaml",
		"asphere-optimize-input.yaml",
		"multi-config-zoom-input.yaml",
		"us2645157-degraded-input.yaml",
		"ar-coating-input.yaml",
	}
	for _, name := range files {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join("..", "..", "samples", name)
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			script, yamlOut := exportRubyAndRun(t, src)
			if len(yamlOut) == 0 {
				t.Fatalf("macro emitted no YAML\n%s", script)
			}
			want := stripRubyExportDefaults(parseYAMLAny(t, src))
			got := stripRubyExportDefaults(parseYAMLAny(t, []byte(yamlOut)))
			if !reflect.DeepEqual(want, got) {
				t.Errorf("round-trip YAML differs from %s\n--- exported script ---\n%s", name, script)
			}
		})
	}
}

func TestExportRubyOutputOptionAndConfigSelection(t *testing.T) {
	src := []byte(`metadata: {tool: {name: RayWeaver, url: https://example.test, schema_version: 1}}
configs:
- id: cfg1
  fields: [{id: 0, angle_deg: 0.0, weight: 1.0}]
  surfaces:
  - {id: 1, type: sphere, curvature: 0.02, thickness: 4.0, material: AIR}
- id: cfg2
  fields: [{id: 0, angle_deg: 5.0, weight: 1.0}]
  surfaces:
  - {id: 1, type: sphere, curvature: -0.02, thickness: 8.0, material: AIR}
`)
	dir := t.TempDir()
	out := filepath.Join(dir, "system.rb")
	stdout, stderr, code := runMacroCLI(t, "", []string{"export", "-o", out, "--config", "cfg2"}, src)
	if code != 0 {
		t.Fatalf("export -o .rb failed (exit %d): %s", code, stderr)
	}
	if string(stdout) != string(src) {
		t.Errorf("-o must pass the input YAML through to stdout, got:\n%s", stdout)
	}
	scriptBytes, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	script := string(scriptBytes)
	if !strings.Contains(script, `"cfg2"`) || strings.Contains(script, `"cfg1"`) {
		t.Errorf("--config cfg2 selection wrong:\n%s", script)
	}
	yamlOut, macroErr, code := runMacroCLI(t, dir, []string{"macro", out}, nil)
	if code != 0 {
		t.Fatalf("macro on exported -o file failed (exit %d): %s", code, macroErr)
	}
	root := parseYAMLAny(t, []byte(yamlOut)).(map[string]any)
	configs, _ := root["configs"].([]any)
	if len(configs) != 1 {
		t.Fatalf("exported configs = %d, want 1\n%s", len(configs), yamlOut)
	}
	cfg := configs[0].(map[string]any)
	if cfg["id"] != "cfg2" {
		t.Errorf("selected config id = %v, want cfg2", cfg["id"])
	}
}
