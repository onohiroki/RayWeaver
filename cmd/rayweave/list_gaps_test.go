package main

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// gapsFixture YAML has a wide config whose surface 2/3 pair crosses (curved
// air gap closes at r≈8.06) and a tele config with a wider vertex gap.
const gapsFixture = `glass_catalog:
  entries:
    - {type: model, name: N-BK7, nd: 1.5168, vd: 64.17}
configs:
  - id: wide
    active: true
    surfaces:
      - {id: 1, type: sphere, thickness: 5, material: N-BK7, diameter: 20}
      - {id: 2, type: sphere, curvature: 0.0047606164151620224, thickness: 0.2, material: AIR, diameter: 26.471420699547803}
      - {id: 3, type: sphere, curvature: -0.0013976917448186245, thickness: 5, material: N-BK7, diameter: 44.866990553972364}
      - {id: 4, type: sphere, thickness: 0, material: AIR, diameter: 50}
  - id: tele
    active: true
    surfaces:
      - {id: 1, type: sphere, thickness: 5, material: N-BK7, diameter: 20}
      - {id: 2, type: sphere, curvature: 0.0047606164151620224, thickness: 1.0, material: AIR, diameter: 26.471420699547803}
      - {id: 3, type: sphere, curvature: -0.0013976917448186245, thickness: 5, material: N-BK7, diameter: 44.866990553972364}
      - {id: 4, type: sphere, thickness: 0, material: AIR, diameter: 50}
`

func TestListGapsTableAndStructured(t *testing.T) {
	for _, cfg := range []struct {
		id        string
		crossed   bool
		wantCross float64
	}{
		{"wide", true, 8.058161},
		{"tele", false, 0},
	} {
		t.Run(cfg.id, func(t *testing.T) {
			text := string(runCommand(t, []string{"rayweave", "list", "gaps", "--config", cfg.id},
				func() { runList([]byte(gapsFixture)) }))
			if !strings.Contains(text, "Gaps:") || !strings.Contains(text, "CrossR[mm]") {
				t.Fatalf("list gaps table missing headers:\n%s", text)
			}
			if cfg.crossed {
				if !strings.Contains(text, "CROSSED") {
					t.Errorf("crossed gap not marked CROSSED:\n%s", text)
				}
			} else if strings.Contains(text, "CROSSED") {
				t.Errorf("non-crossed gap marked CROSSED:\n%s", text)
			}

			out := runCommand(t, []string{"rayweave", "list", "gaps", "--config", cfg.id, "--format", "json"},
				func() { runList([]byte(gapsFixture)) })
			var got gapsListOutput
			if err := yaml.Unmarshal(out, &got); err != nil {
				// json is valid YAML; fall back to JSON decoder if needed
				t.Fatalf("unmarshal gaps output: %v\n%s", err, out)
			}
			if len(got.Gaps) == 0 {
				t.Fatalf("no gaps rows:\n%s", out)
			}
			var row *GapListRow
			for i := range got.Gaps {
				if got.Gaps[i].Front == 2 && got.Gaps[i].Back == 3 {
					row = &got.Gaps[i]
					break
				}
			}
			if row == nil {
				t.Fatalf("surface 2->3 row missing:\n%s", out)
			}
			if row.Kind != "rim" {
				t.Errorf("kind = %q, want rim", row.Kind)
			}
			if row.Crossed != cfg.crossed {
				t.Errorf("crossed = %v, want %v (gap %v)", row.Crossed, cfg.crossed, row.MinGapMM)
			}
			if cfg.crossed {
				if row.CrossingRadius == nil {
					t.Fatalf("crossing radius missing for crossed pair:\n%s", out)
				}
				if d := *row.CrossingRadius - cfg.wantCross; d > 0.01 || d < -0.01 {
					t.Errorf("crossing radius = %v, want ~%v", *row.CrossingRadius, cfg.wantCross)
				}
			} else if row.CrossingRadius != nil {
				t.Errorf("non-crossed pair reported crossing radius %v", *row.CrossingRadius)
			}
		})
	}
}
