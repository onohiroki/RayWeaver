package macro

import "testing"

func TestYAMLGetTagged(t *testing.T) {
	data := []byte("metadata:\n  name: test\nconfigs:\n  - surfaces:\n      - id: 1\n        radius: -5.5\n        material: SK18\n      - id: 2\n        active: true\n        missing: null\n")
	got, found, err := yamlGetTagged(data, []string{"configs", "0", "surfaces", "1"})
	if err != nil || !found {
		t.Fatalf("yamlGetTagged = %q, %v, %v", got, found, err)
	}
	want := `["map",[["id",["int","2"]],["active",["bool",true]],["missing",["null"]]]]`
	if got != want {
		t.Fatalf("yamlGetTagged = %s, want %s", got, want)
	}

	if out, found, err := yamlGetTagged(data, []string{"configs", "0", "surfaces", "9"}); err != nil || found || out != "" {
		t.Fatalf("missing index = %q, %v, %v", out, found, err)
	}
	if out, found, err := yamlGetTagged(data, []string{"metadata", "missing"}); err != nil || found || out != "" {
		t.Fatalf("missing key = %q, %v, %v", out, found, err)
	}
	if _, _, err := yamlGetTagged([]byte("a: [1, 2"), []string{"a"}); err == nil {
		t.Fatal("invalid YAML should fail")
	}
}

func TestValidateYAML(t *testing.T) {
	if err := validateYAML([]byte("a: [1, 2]\n")); err != nil {
		t.Fatalf("valid YAML: %v", err)
	}
	if err := validateYAML([]byte("a: [1, 2\n")); err == nil {
		t.Fatal("invalid YAML should fail")
	}
}
