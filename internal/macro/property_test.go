package macro

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPropertyAccessContracts(t *testing.T) {
	dir := t.TempDir()
	script := writeScript(t, dir, "property.rb", `
def show(label, value)
  puts label + "=" + value.to_s
end

doc = document
doc["raw"] = { pupil: { mode: :aperture_stop } }
show("raw", [doc.dig("raw", "pupil", "mode"), doc["raw"]["pupil"]["mode"]].join("|"))

doc.metadata = { tool: { name: "RayWeaver", url: "https://github.com/onohiroki/RayWeaver", schema_version: 1 }, revision: 2 }
doc.custom = { enabled: true }
show("doctop", [doc.dig("metadata", "revision"), doc.dig("custom", "enabled")].join("|"))
begin
  doc.metadata
  show("docgetter", "unexpected")
rescue NoMethodError
  show("docgetter", "NoMethodError")
end

doc["configs"] = [{
  id: "cfg0", name: "old", weight: 1, active: false,
  surfaces: [{ id: 1, type: "sphere", radius: 10.0, thickness: 2.0, material: "BK7", conic: 0.0 }],
  merit: { type: "sum", terms: [] },
}]
cfg = doc.configs[0]
cfg.weight = 2
cfg.active = true
cfg.name = "new"
show("cfg", [cfg.weight, cfg.active, cfg.name, cfg["weight"], cfg["active"], cfg["name"], cfg.missing_prop.inspect].join("|"))
cfg.merit.type = "weighted_sum"
cfg.merit.extra = { flag: :yes }
show("merit", [cfg.merit.type, cfg["merit"]["type"], cfg["merit"]["extra"]["flag"], cfg.missing_prop.inspect].join("|"))

s = cfg.surfaces[0]
s.conic = -0.5
s.coefficients = [0, 0, 1e-4]
s.decenter = [{ tilt: [0, 180, 0], scope: :both }]
s.radius = 11.5
s.type = "asphere_polynomial"
show("surface", [s.conic, s["conic"], s.radius, s.coefficients.length, s.decenter[0]["scope"], s["decenter"][0]["scope"], s.type, s.missing_prop.inspect].join("|"))
copy = s.to_h
copy["conic"] = 123
show("toh", [s.conic, copy["conic"]].join("|"))

chief = doc.section(:chief)
show("section_create", doc.root.key?("chief").to_s)
chief.pupil = { mode: :aperture_stop, stop_surface: 5 }
chief.fields = [
  { angle: 0.0, direction: [0, 1] },
  { angle: 16.0, direction: [0, 1] },
  { angle: 24.0, direction: [0, 1] },
]
chief.reference_surface = 8
chief.reference_wavelength = 0.00058756
chief.num_rays = 1000
chief.grid_type = :hex
chief.dump_map = true
chief.pupil.mode = "aperture_stop"
chief.pupil.stop_surface = 5
chief.fields << { angle: 30, direction: [0, 1] }
chief["new_key"] = { nested: :value }
show("chief", [
  doc.dig("chief", "pupil", "mode"),
  doc.dig("chief", "pupil", "stop_surface"),
  doc.dig("chief", "reference_surface"),
  doc.dig("chief", "grid_type"),
  doc.dig("chief", "dump_map"),
  doc.dig("chief", "fields", 2, "angle").to_i,
  doc.dig("chief", "fields").length,
  chief["pupil"]["mode"],
  chief.missing_field.inspect,
  doc["chief"].is_a?(Hash),
  chief.pupil.is_a?(Rayweave::Section),
  chief.new_key.nested,
  chief["new_key"]["nested"],
  chief.dig("new_key", "nested"),
].join("|"))
show("missing_nested", chief.nested_missing.inspect)

doc["rays"] = []
begin
  doc.section(:rays)
  show("section_nonhash", "unexpected")
rescue TypeError
  show("section_nonhash", "TypeError")
end

doc.chief = {
  pupil: { mode: :aperture_stop, stop_surface: 5 },
  fields: [
    { angle: 0.0, direction: [0, 1] },
    { angle: 16.0, direction: [0, 1] },
  ],
  dump_map: true,
}
show("docchief", [doc.section(:chief).pupil.mode, doc.dig("chief", "pupil", "mode"), doc.dig("chief", "dump_map"), doc["chief"].is_a?(Hash)].join("|"))

doc2 = Document.parse("metadata: {tool: {name: RayWeaver, url: https://github.com/onohiroki/RayWeaver, schema_version: 1}}\nconfigs: []\n")
doc2.section(:chief).pupil = { mode: "aperture_stop" }
yaml = doc2.to_yaml
clone = doc2.clone
clone.section(:chief).pupil.mode = "x"
show("clone", [yaml.include?("chief:"), yaml.include?("pupil:"), doc2.section(:chief).pupil.mode, clone.section(:chief).pupil.mode].join("|"))

roundtrip = Document.parse(doc.to_yaml)
show("roundtrip", [
  roundtrip.dig("configs", 0, "weight"),
  roundtrip.dig("configs", 0, "surfaces", 0, "decenter", 0, "scope"),
  roundtrip.dig("chief", "pupil", "mode"),
  roundtrip.dig("chief", "fields").length,
  roundtrip.dig("raw", "pupil", "mode"),
].join("|"))
`)
	out, stderr, err := runScript(t, script, nil, nil, "")
	if err != nil {
		t.Fatalf("run: %v\nstderr=%s\nout=%s", err, stderr, out)
	}
	want := map[string]string{
		"raw":             `aperture_stop|aperture_stop`,
		"doctop":          `2|true`,
		"docgetter":       `NoMethodError`,
		"cfg":             `2|true|new|2|true|new|nil`,
		"merit":           `weighted_sum|weighted_sum|yes|nil`,
		"surface":         `-0.5|-0.5|11.5|3|both|both|asphere_polynomial|nil`,
		"toh":             `-0.5|123`,
		"section_create":  `true`,
		"chief":           `aperture_stop|5|8|hex|true|24|4|aperture_stop|nil|true|true|value|value|value`,
		"missing_nested":  `nil`,
		"section_nonhash": `TypeError`,
		"docchief":        `aperture_stop|aperture_stop|true|true`,
		"clone":           `true|true|aperture_stop|x`,
		"roundtrip":       `2|both|aperture_stop|2|aperture_stop`,
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		idx := strings.Index(line, "=")
		if idx < 0 {
			continue
		}
		key, val := line[:idx], line[idx+1:]
		if wantVal, ok := want[key]; ok {
			if val != wantVal {
				t.Errorf("%s = %s, want %s", key, val, wantVal)
			}
			seen[key] = true
		}
	}
	for key := range want {
		if !seen[key] {
			t.Errorf("missing property output %s in:\n%s", key, out)
		}
	}
}

func TestDocumentChiefSetterKeepsCommandDispatch(t *testing.T) {
	dir := t.TempDir()
	argsLog := filepath.Join(dir, "args.txt")
	stdinLog := filepath.Join(dir, "stdin.txt")
	helper := filepath.Join(dir, "fake-rayweave")
	helperSrc := "#!/bin/sh\n" +
		"printf '%s\\n' \"$@\" > '" + argsLog + "'\n" +
		"cat > '" + stdinLog + "'\n" +
		"printf 'metadata:\\n  tool:\\n    name: RayWeaver\\n    schema_version: 1\\n'\n"
	if err := os.WriteFile(helper, []byte(helperSrc), 0o755); err != nil {
		t.Fatal(err)
	}
	script := writeScript(t, dir, "chief-command.rb", `
doc = document
doc.chief = { pupil: { mode: :aperture_stop, stop_surface: 5 }, dump_map: true }
res = doc.chief(clear_aperture: true)
puts "result=" + res.dig("metadata", "tool", "name")
`)
	var out, errBuf bytes.Buffer
	err := Run(context.Background(), Options{Script: script, Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errBuf, Binary: helper})
	if err != nil {
		t.Fatalf("run: %v\nstderr=%s\nout=%s", err, errBuf.String(), out.String())
	}
	if strings.TrimSpace(out.String()) != "result=RayWeaver" {
		t.Errorf("stdout = %q, want result=RayWeaver", out.String())
	}
	argsData, err := os.ReadFile(argsLog)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Fields(string(argsData)); len(got) < 2 || got[0] != "chief" || got[1] != "--clear-aperture" {
		t.Errorf("child argv = %#v", got)
	}
	stdinData, err := os.ReadFile(stdinLog)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(stdinData), "chief:") || !strings.Contains(string(stdinData), "stop_surface: 5") {
		t.Errorf("child stdin missing edited chief section:\n%s", string(stdinData))
	}
}
