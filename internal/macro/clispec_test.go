package macro

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/onohiroki/rayweaver/internal/clispec"
)

type driftExpected struct {
	Argv []string
	Err  string
}

func TestCLISpecKeywordDrift(t *testing.T) {
	var cases []map[string]any
	expected := map[string]driftExpected{}
	add := func(id, key, keyword string, value any, want []string) {
		cases = append(cases, map[string]any{
			"id":   id,
			"key":  key,
			"opts": map[string]any{keyword: value},
		})
		expected[id] = driftExpected{Argv: want}
	}
	addErr := func(id, key, keyword string, value any) {
		cases = append(cases, map[string]any{
			"id":   id,
			"key":  key,
			"opts": map[string]any{keyword: value},
		})
		expected[id] = driftExpected{Err: "ArgumentError"}
	}
	for _, spec := range clispec.All {
		for _, key := range cliMetaCommandKeys(spec) {
			prefix := strings.ReplaceAll(key, " ", "/")
			for i := range spec.Flags {
				f := &spec.Flags[i]
				flag := "--" + f.Name
				keyword := strings.ReplaceAll(f.Name, "-", "_")
				idBase := prefix + ":" + f.Name
				switch f.Kind {
				case clispec.Bool:
					add(idBase+":true", key, keyword, true, []string{flag})
					add(idBase+":false", key, keyword, false, nil)
					add(idBase+":nil", key, keyword, nil, nil)
				case clispec.BoolString:
					add(idBase+":true", key, keyword, true, []string{flag, "true"})
					add(idBase+":false", key, keyword, false, []string{flag, "false"})
					add(idBase+":nil", key, keyword, nil, nil)
				case clispec.Int:
					add(idBase, key, keyword, 7, []string{flag, "7"})
				case clispec.Float:
					add(idBase, key, keyword, 0.5, []string{flag, "0.5"})
				case clispec.String:
					add(idBase, key, keyword, "abc", []string{flag, "abc"})
				case clispec.FloatList:
					add(idBase, key, keyword, []any{0.5, 0.75}, []string{flag, "0.5,0.75"})
				case clispec.IntList:
					add(idBase, key, keyword, []any{0, 2}, []string{flag, "0,2"})
				case clispec.StringList:
					add(idBase, key, keyword, []any{"a", "b"}, []string{flag, "a", flag, "b"})
				default:
					t.Fatalf("unhandled clispec kind %d for %s", f.Kind, f.Name)
				}
				var aliasValue any
				switch f.Kind {
				case clispec.Bool, clispec.BoolString:
					aliasValue = true
				case clispec.Int:
					aliasValue = 7
				case clispec.Float:
					aliasValue = 0.5
				case clispec.String:
					aliasValue = "abc"
				case clispec.FloatList:
					aliasValue = []any{0.5, 0.75}
				case clispec.IntList:
					aliasValue = []any{0, 2}
				case clispec.StringList:
					aliasValue = []any{"a", "b"}
				}
				var wantAlias []string
				switch f.Kind {
				case clispec.Bool:
					wantAlias = []string{flag}
				case clispec.BoolString:
					wantAlias = []string{flag, "true"}
				case clispec.Int:
					wantAlias = []string{flag, "7"}
				case clispec.Float:
					wantAlias = []string{flag, "0.5"}
				case clispec.String:
					wantAlias = []string{flag, "abc"}
				case clispec.FloatList:
					wantAlias = []string{flag, "0.5,0.75"}
				case clispec.IntList:
					wantAlias = []string{flag, "0,2"}
				case clispec.StringList:
					wantAlias = []string{flag, "a", flag, "b"}
				}
				if f.Alias != "" {
					add(idBase+":alias", key, strings.ReplaceAll(f.Alias, "-", "_"), aliasValue, wantAlias)
				}
				if f.Short != "" {
					add(idBase+":short", key, f.Short, aliasValue, wantAlias)
				}
			}
			addErr(prefix+":unknown", key, "definitely_unknown_keyword", true)
		}
	}
	casesJSON, err := json.Marshal(cases)
	if err != nil {
		t.Fatal(err)
	}
	ruby := `
cases = JSON.parse(` + strconv.Quote(string(casesJSON)) + `)
cases.each do |c|
  begin
    argv = Rayweave.build_flags(c["opts"], c["key"])
    puts JSON.generate({"id" => c["id"], "argv" => argv})
  rescue => e
    puts JSON.generate({"id" => c["id"], "error" => e.class.to_s, "message" => e.message})
  end
end
puts JSON.generate({"symbol" => Rayweave.build_flags({"config" => :abc}, "paraxial")})
`
	script := writeScript(t, t.TempDir(), "drift.rb", ruby)
	out, stderr, err := runScript(t, script, nil, nil, "")
	if err != nil {
		t.Fatalf("drift run: %v\nstderr=%s\nout=%s", err, stderr, out)
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var got struct {
			ID      string   `json:"id"`
			Argv    []string `json:"argv"`
			Error   string   `json:"error"`
			Symbol  []string `json:"symbol"`
			Message string   `json:"message"`
		}
		if err := json.Unmarshal([]byte(line), &got); err != nil {
			t.Fatalf("bad drift output line %q: %v", line, err)
		}
		if got.Symbol != nil {
			if len(got.Symbol) != 2 || got.Symbol[0] != "--config" || got.Symbol[1] != "abc" {
				t.Errorf("symbol scalar conversion = %#v", got.Symbol)
			}
			continue
		}
		want, ok := expected[got.ID]
		if !ok {
			t.Errorf("unexpected drift case id %q", got.ID)
			continue
		}
		delete(expected, got.ID)
		seen[got.ID] = true
		if want.Err != "" {
			if got.Error != want.Err {
				t.Errorf("%s: error = %q (%s), want %q", got.ID, got.Error, got.Message, want.Err)
			}
			continue
		}
		if got.Error != "" {
			t.Errorf("%s: unexpected %s: %s", got.ID, got.Error, got.Message)
			continue
		}
		if !equalStringSlices(got.Argv, want.Argv) {
			t.Errorf("%s: argv = %#v, want %#v", got.ID, got.Argv, want.Argv)
		}
	}
	for id := range expected {
		t.Errorf("drift case %q was not executed (seen=%v)", id, seen[id])
	}

	// Selector routes must resolve to the matching clispec metadata key.
	routeCases := []struct {
		Name string   `json:"name"`
		Args []string `json:"args"`
		Key  string   `json:"key"`
	}{
		{"trace", nil, "trace"},
		{"trace", []string{"single"}, "trace single"},
		{"optimize", nil, "optimize"},
		{"optimize", []string{"snap"}, "optimize snap"},
		{"escape", nil, "escape"},
		{"escape", []string{"extract"}, "escape extract"},
		{"pso", nil, "pso"},
		{"pso", []string{"extract"}, "pso extract"},
		{"cam", nil, "cam"},
		{"cam", []string{"prune"}, "cam prune"},
		{"stop", []string{"insert"}, "stop insert"},
		{"stop", []string{"remove"}, "stop remove"},
		{"seed", []string{"run"}, "seed run"},
		{"seed", []string{"sweep"}, "seed sweep"},
		{"seed", []string{"merge"}, "seed merge"},
		{"seed", []string{"select"}, "seed select"},
		{"glass", []string{"rank"}, "glass rank"},
		{"glass", []string{"sweep"}, "glass sweep"},
		{"glass", []string{"select"}, "glass select"},
		{"glass", []string{"assign"}, "glass assign"},
		{"glass", []string{"merge"}, "glass merge"},
		{"focus", nil, "focus"},
		{"focus", []string{"mtf"}, "focus mtf"},
		{"focus", []string{"psf"}, "focus"},
		{"focus", []string{"spot"}, "focus"},
		{"spot", nil, "analysis"},
		{"psf", nil, "analysis psf"},
		{"wavefront", nil, "analysis wavefront"},
		{"graph", []string{"spot"}, "graph"},
		{"graph", []string{"opd_map"}, "graph"},
		{"list", []string{"surfaces", "glass"}, "list"},
		{"query", []string{"selector"}, "query"},
	}
	routesJSON, _ := json.Marshal(routeCases)
	routeScript := writeScript(t, t.TempDir(), "routes.rb", `
routes = JSON.parse(`+strconv.Quote(string(routesJSON))+`)
bad = 0
routes.each do |r|
  tokens = Rayweave.action_tokens(r["name"], r["args"] || [])
  key = Rayweave.spec_key_for_tokens(tokens)
  unless key == r["key"]
    bad += 1
    puts r["name"].to_s + "/" + r["args"].join(",") + ": key=" + key.inspect + " want=" + r["key"].inspect
  end
end
[["stop", []], ["seed", []], ["glass", []], ["stop", ["bogus"]], ["seed", ["bogus"]], ["glass", ["bogus"]]].each do |name, args|
  begin
    Rayweave.action_tokens(name, args)
    bad += 1
    puts name + " did not reject invalid selector"
  rescue ArgumentError
  end
end
puts "route_errors=" + bad.to_s
puts JSON.generate({"normalized" => Rayweave.action_tokens("graph", ["opd_map"])})
`)
	out, stderr, err = runScript(t, routeScript, nil, nil, "")
	if err != nil {
		t.Fatalf("route run: %v\nstderr=%s\nout=%s", err, stderr, out)
	}
	if !strings.Contains(out, "route_errors=0") {
		t.Errorf("selector routing drift:\n%s", out)
	}
	if !strings.Contains(out, `{"normalized":["graph","opd-map"]}`) {
		t.Errorf("graph symbol kind was not normalized:\n%s", out)
	}
}

func equalStringSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
