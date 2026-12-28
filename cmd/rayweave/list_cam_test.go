package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/onohiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

// runCamPipeline runs `cam` over the three-position fixture and returns the
// pipeline document, so the list tests read a real cam_result rather than a
// hand-written one.
func runCamPipeline(t *testing.T) []byte {
	t.Helper()
	return runCommand(t, []string{"rayweave", "cam"}, func() { runCam([]byte(camDocYAML())) })
}

// runListCam runs `list cam` over a piped document with the given extra flags.
func runListCam(t *testing.T, pipeline []byte, extra ...string) []byte {
	t.Helper()
	args := append([]string{"rayweave", "list", "cam"}, extra...)
	return runCommand(t, args, func() { runList(pipeline) })
}

// TestListCamTable verifies the table report: the declaration, the per-position
// solve, the solved airspaces and the stroke table of a cam document.
func TestListCamTable(t *testing.T) {
	text := string(runListCam(t, runCamPipeline(t)))
	for _, want := range []string{
		"Cam:", "Cam Targets:", "Cam Result:", "Cam Positions:",
		"Cam Airspaces:", "Cam Strokes:",
		"Surfaces", "wide", "mid", "tele", "Converged", "Iters", "OK",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("list cam table missing %q:\n%s", want, text)
		}
	}
}

// TestListCamYAML verifies the structured output echoes the pipeline sections
// under their own keys: a script reads the same fields as from the document.
func TestListCamYAML(t *testing.T) {
	out := runListCam(t, runCamPipeline(t), "--format", "yaml")
	var res types.Output
	if err := yaml.Unmarshal(out, &res); err != nil {
		t.Fatalf("unmarshal list cam yaml: %v", err)
	}
	if res.Cam == nil || len(res.Cam.Surfaces) != 3 {
		t.Fatalf("list cam yaml carried no cam declaration: %s", out)
	}
	if res.CamResult == nil || !res.CamResult.Converged {
		t.Fatalf("list cam yaml carried no converged cam_result: %s", out)
	}
	if len(res.CamResult.Configs) != 3 || len(res.CamResult.Strokes) != 3 {
		t.Errorf("configs = %d, strokes = %d, want 3 and 3",
			len(res.CamResult.Configs), len(res.CamResult.Strokes))
	}
}

// TestListCamCSV verifies the CSV blocks and the columns scripts index by.
func TestListCamCSV(t *testing.T) {
	text := string(runListCam(t, runCamPipeline(t), "--format", "csv"))
	for _, want := range []string{
		"Cam:", "property,value", "config,efl",
		"Cam Positions:",
		"config,efl_target,efl,image_plane_z,focus_z,residual_efl_mm,residual_focus_mm,residual_image_plane_mm,iterations,converged",
		"Cam Airspaces:", "config,surface,from,to,delta",
		"Cam Strokes:", "surface,wide,mid,tele",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("list cam csv missing %q:\n%s", want, text)
		}
	}
}

// TestListCamEmpty verifies the placeholder of a document that carries neither a
// cam declaration nor a result, in both the table and the structured form.
func TestListCamEmpty(t *testing.T) {
	text := string(runListCam(t, []byte(singletYAML)))
	if !strings.Contains(text, "no cam section or cam_result") {
		t.Errorf("expected the empty placeholder, got:\n%s", text)
	}

	out := runListCam(t, []byte(singletYAML), "--format", "json")
	var got map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("empty json does not parse: %v\n%s", err, out)
	}
	if _, ok := got["cam"]; !ok {
		t.Errorf("empty json has no cam key: %s", out)
	}
}

// TestListCamDeclarationOnly verifies that a document with a cam section but no
// solve still shows the declaration and explains that it has not run.
func TestListCamDeclarationOnly(t *testing.T) {
	text := string(runListCam(t, []byte(camDocYAML())))
	if !strings.Contains(text, "Cam Targets:") {
		t.Errorf("declaration-only report missing the targets:\n%s", text)
	}
	if !strings.Contains(text, "no cam_result; run 'cam' first") {
		t.Errorf("declaration-only report missing the hint:\n%s", text)
	}
}

// TestListCamMaxAirspace verifies the declaration block shows the airspace
// ceiling the cam solve enforces (a solved layout needs both bounds to be
// readable: the floor alone hides a degenerate collapsed airspace).
func TestListCamMaxAirspace(t *testing.T) {
	doc := strings.Replace(camDocYAML(), "surfaces: [2, 4, 6]",
		"surfaces: [2, 4, 6]\n  max_airspace: 40", 1)
	text := string(runListCam(t, []byte(doc)))
	if !strings.Contains(text, "Max Airspace") || !strings.Contains(text, "40.000000") {
		t.Errorf("declaration block missing the max_airspace ceiling:\n%s", text)
	}
}

// TestListCamPrune verifies that a cam prune output renders its report: the
// applied reduction, its kept surfaces and the dropped airspaces.
func TestListCamPrune(t *testing.T) {
	pipeline := runCommand(t, []string{"rayweave", "cam", "prune"},
		func() { runCamPrune([]byte(camPruneDocYAML())) })

	text := string(runListCam(t, pipeline))
	for _, want := range []string{"Cam Prune:", "Applied", "drop-one", "Cam Prune Dropped:", "Fixed[mm]"} {
		if !strings.Contains(text, want) {
			t.Errorf("list cam prune table missing %q:\n%s", want, text)
		}
	}

	var res types.Output
	if err := yaml.Unmarshal(runListCam(t, pipeline, "--format", "yaml"), &res); err != nil {
		t.Fatalf("unmarshal list cam prune yaml: %v", err)
	}
	if res.CamPruneResult == nil || !res.CamPruneResult.Applied || res.CamPruneResult.Mode != "drop-one" {
		t.Fatalf("list cam yaml carried no applied prune: %+v", res.CamPruneResult)
	}
	if len(res.CamPruneResult.Dropped) != 1 {
		t.Errorf("dropped = %+v, want one airspace", res.CamPruneResult.Dropped)
	}
}

// TestListCamNotInAll pins the deliberate scope: the cam report belongs to an
// earlier pipeline stage, so the "all" keyword leaves it out.
func TestListCamNotInAll(t *testing.T) {
	pipeline := runCamPipeline(t)
	text := string(runCommand(t, []string{"rayweave", "list", "all"},
		func() { runList(pipeline) }))
	if strings.Contains(text, "Cam Positions:") {
		t.Error("list all must not include the cam target")
	}
}

// TestListOptimizationCamSolve verifies that the optimizer configuration shows
// the cam_solve switch: it decides whether every merit evaluation re-solves the
// cam airspaces.
func TestListOptimizationCamSolve(t *testing.T) {
	doc := camDocYAML() + "optimization:\n  cam_solve: true\n"
	text := string(runCommand(t, []string{"rayweave", "list", "optimization"},
		func() { runList([]byte(doc)) }))
	if !strings.Contains(text, "Cam Solve") || !strings.Contains(text, "true") {
		t.Errorf("list optimization did not show cam_solve:\n%s", text)
	}
}
