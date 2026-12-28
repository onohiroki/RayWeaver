package main

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/onohiroki/rayweaver/internal/types"
)

// camInferConfigYAML is one position with an efl equality constraint.
func camInferConfigYAML(id string, efl float64) string {
	return strings.Replace(camConfigYAML(id),
		"    surfaces:\n",
		fmt.Sprintf("    constraints:\n      - {id: \"\", kind: equality, measure: efl, target: %g, weight: 1000, active: true}\n    surfaces:\n", efl),
		1)
}

// camInferOptimization is the thickness-variable block the inference reads.
func camInferOptimization(min6 string) string {
	return fmt.Sprintf(`optimization:
  local_variables:
    - {name: t2, config: wide, target: {type: surface, id: 2, param: thickness}, min: 0.2, max: 60, active: true}
    - {name: t4, config: wide, target: {type: surface, id: 4, param: thickness}, min: 0.2, max: 60, active: true}
    - {name: t6, config: wide, target: {type: surface, id: 6, param: thickness}, min: %s, max: 60, active: true}
`, min6)
}

// camInferDocYAML is three positions, an efl constraint each, four cam
// candidates declared in optimization, and no cam: section.
func camInferDocYAML(min6 string) string {
	return "configs:\n" +
		camInferConfigYAML("wide", 22.8) +
		camInferConfigYAML("mid", 24.2) +
		camInferConfigYAML("tele", 25.7) +
		camInferOptimization(min6)
}

// camPruneDocWithOptimizationYAML is the four-airspace prune fixture plus
// thickness variables and a link chain for the repair tests.
func camPruneDocWithOptimizationYAML() string {
	doc := camPruneDocYAML()
	if !strings.Contains(doc, "\ncam:\n") {
		panic("cam prune fixture lost its cam section")
	}
	return doc + `optimization:
  local_variables:
    - {name: t4, config: tele, target: {type: surface, id: 4, param: thickness}, min: 0.2, max: 60, active: true}
    - {name: t99, config: tele, target: {type: surface, id: 99, param: thickness}, min: 0.2, max: 60, active: true}
  variable_links:
    - {name: linked, target: {type: surface, id: 4, param: curvature}, source: t99, active: true}
    - {name: linked2, target: {type: surface, id: 4, param: curvature}, source: linked, active: true}
`
}

// camInferPruneDocYAML is the four-airspace fixture with no cam section, an efl
// constraint per position, and four thickness variables.
func camInferPruneDocYAML() string {
	doc := camPruneDocYAML()
	if i := strings.Index(doc, "\ncam:\n"); i >= 0 {
		doc = doc[:i+1]
	}
	offset := 0
	for _, efl := range []float64{22.8, 24.2, 25.7} {
		i := strings.Index(doc[offset:], "    surfaces:\n")
		if i < 0 {
			panic("cam prune fixture has fewer than three surface blocks")
		}
		i += offset
		insert := fmt.Sprintf("    constraints:\n      - {id: \"\", kind: equality, measure: efl, target: %g, weight: 1000, active: true}\n    surfaces:\n", efl)
		doc = doc[:i] + insert + doc[i+len("    surfaces:\n"):]
		offset = i + len(insert)
	}
	return doc + `optimization:
  local_variables:
    - {name: t2, config: tele, target: {type: surface, id: 2, param: thickness}, min: 0.2, max: 60, active: true}
    - {name: t99, config: tele, target: {type: surface, id: 99, param: thickness}, min: 0.2, max: 60, active: true}
    - {name: t4, config: tele, target: {type: surface, id: 4, param: thickness}, min: 0.2, max: 60, active: true}
    - {name: t6, config: tele, target: {type: surface, id: 6, param: thickness}, min: 0.2, max: 60, active: true}
  variable_links:
    - {name: linked, target: {type: surface, id: 4, param: curvature}, source: t99, active: true}
`
}

// TestCamInfersFromOptimization is the c42 shape: no cam section, the gaps and
// targets are only in optimization.
func TestCamInfersFromOptimization(t *testing.T) {
	out, stderr, code := runCamCLI(t, camInferDocYAML("0.2"), "--infer")
	if code != 0 {
		t.Fatalf("exit %d\nstderr:\n%s", code, stderr)
	}
	parsed := parseCamOutput(t, out)
	if got, want := fmt.Sprint(parsed.Cam.Surfaces), "[2 4 6]"; got != want {
		t.Errorf("cam.surfaces = %v, want %v", got, want)
	}
	if len(parsed.Cam.Targets) != 3 {
		t.Fatalf("cam.targets = %+v, want three", parsed.Cam.Targets)
	}
	want := map[string]float64{"wide": 22.8, "mid": 24.2, "tele": 25.7}
	for _, tg := range parsed.Cam.Targets {
		if math.Abs(tg.EFL-want[tg.Config]) > 1e-9 {
			t.Errorf("target %s = %v, want %v", tg.Config, tg.EFL, want[tg.Config])
		}
	}
	if parsed.Cam.Infer {
		t.Errorf("cam.infer was written back; the effect should be concrete values")
	}
	if math.Abs(parsed.Cam.MinAirspace-0.2) > 1e-12 {
		t.Errorf("cam.min_airspace = %v, want the uniform 0.2", parsed.Cam.MinAirspace)
	}
	if parsed.CamResult == nil || !parsed.CamResult.Converged {
		t.Fatalf("the inferred solve did not converge:\n%s", out)
	}
	if !strings.Contains(stderr, "cam airspaces and active variables") {
		t.Errorf("stderr does not warn about the variable overlap:\n%s", stderr)
	}
}

// TestCamInferReplacesDeclared: an inferred field wins over the declaration,
// with both replacements reported.
func TestCamInferReplacesDeclared(t *testing.T) {
	doc := camInferDocYAML("0.2")
	doc = strings.Replace(doc, "optimization:\n",
		"cam:\n  surfaces: [2, 4]\n  targets:\n    - {config: wide, efl: 30}\noptimization:\n", 1)
	out, stderr, code := runCamCLI(t, doc, "--infer")
	if code != 0 {
		t.Fatalf("exit %d\nstderr:\n%s", code, stderr)
	}
	parsed := parseCamOutput(t, out)
	if got, want := fmt.Sprint(parsed.Cam.Surfaces), "[2 4 6]"; got != want {
		t.Errorf("cam.surfaces = %v, want the inferred %v", got, want)
	}
	for _, tg := range parsed.Cam.Targets {
		if tg.Config == "wide" && math.Abs(tg.EFL-22.8) > 1e-9 {
			t.Errorf("wide target = %v, want the inferred 22.8", tg.EFL)
		}
	}
	for _, want := range []string{"replaces cam.surfaces", "replaces the \"wide\" EFL target"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr lacks %q:\n%s", want, stderr)
		}
	}
}

// TestCamInferMixedMinimum: 0.2 and 0 do not settle a global floor, so the
// minimum is not inferred.
func TestCamInferMixedMinimum(t *testing.T) {
	out, stderr, code := runCamCLI(t, camInferDocYAML("0"), "--infer")
	if code != 0 {
		t.Fatalf("exit %d\nstderr:\n%s", code, stderr)
	}
	parsed := parseCamOutput(t, out)
	if parsed.Cam.MinAirspace != 0 {
		t.Errorf("cam.min_airspace = %v, want it left unset", parsed.Cam.MinAirspace)
	}
	if strings.Contains(out, "min_airspace") {
		t.Errorf("min_airspace was written back from a mixed declaration:\n%s", out)
	}
	if !strings.Contains(stderr, "different minimum airspaces") {
		t.Errorf("stderr does not report the mixed minimums:\n%s", stderr)
	}
}

// TestCamInferFallbackFromDifferences: with no optimization declaration, the
// gaps that differ across configs are used and the current |EFL| becomes the
// target.
func TestCamInferFallbackFromDifferences(t *testing.T) {
	doc := camPruneDocYAML()
	if i := strings.Index(doc, "\ncam:\n"); i >= 0 {
		doc = doc[:i+1]
	}
	needle := "{id: 2, type: sphere, radius: -100.0, thickness: 6.0, material: AIR, diameter: 40.0}"
	i := strings.LastIndex(doc, needle)
	if i < 0 {
		t.Fatal("fixture changed: surface 2 line not found")
	}
	doc = doc[:i] + strings.Replace(needle, "thickness: 6.0", "thickness: 8.0", 1) + doc[i+len(needle):]

	out, stderr, code := runCamCLI(t, doc, "--infer")
	if code != 0 {
		t.Fatalf("exit %d\nstderr:\n%s", code, stderr)
	}
	parsed := parseCamOutput(t, out)
	if got, want := fmt.Sprint(parsed.Cam.Surfaces), "[2]"; got != want {
		t.Errorf("cam.surfaces = %v, want the differing %v", got, want)
	}
	if len(parsed.Cam.Targets) != 3 {
		t.Fatalf("targets = %+v, want three current-EFL fallbacks", parsed.Cam.Targets)
	}
	for _, tg := range parsed.Cam.Targets {
		if tg.EFL <= 0 {
			t.Errorf("target %s = %v, want a positive current EFL", tg.Config, tg.EFL)
		}
	}
	if !strings.Contains(stderr, "current |EFL|") {
		t.Errorf("stderr does not report the current-EFL fallback:\n%s", stderr)
	}
}

// TestCamMissingSurfacesHint: without --infer the error names the candidate
// surfaces.
func TestCamMissingSurfacesHint(t *testing.T) {
	_, stderr, code := runCamCLI(t, camInferDocYAML("0.2"))
	if code != 1 {
		t.Fatalf("exit %d, want 1\nstderr:\n%s", code, stderr)
	}
	for _, want := range []string{"cam.surfaces", "[2 4 6]", "--infer"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr lacks %q:\n%s", want, stderr)
		}
	}
}

// TestCamMinAirspace: a floor the geometry cannot meet is reported, and the
// effective value is written back.
func TestCamMinAirspace(t *testing.T) {
	out, stderr, code := runCamCLI(t, camDocYAML(), "--min-airspace", "20")
	if code != 0 {
		t.Fatalf("exit %d, want 0\nstderr:\n%s", code, stderr)
	}
	parsed := parseCamOutput(t, out)
	if math.Abs(parsed.Cam.MinAirspace-20) > 1e-12 {
		t.Errorf("cam.min_airspace = %v, want 20", parsed.Cam.MinAirspace)
	}
	if parsed.CamResult.Converged {
		t.Errorf("converged = true with a 20 mm floor the fixture cannot meet")
	}
	if !strings.Contains(stderr, "lower bound") {
		t.Errorf("stderr does not report the floor:\n%s", stderr)
	}
}

// TestCamPruneInfers: --infer also feeds cam prune; the inferred set is reduced
// and the dropped variable is repaired.
func TestCamPruneInfers(t *testing.T) {
	out, stderr, code := runCamPruneCLI(t, camInferPruneDocYAML(), "--infer", "--freeze", "99")
	if code != 0 {
		t.Fatalf("exit %d\nstderr:\n%s", code, stderr)
	}
	parsed := parseAnyCamPruneOutput(t, out)
	res := parsed.CamPruneResult
	if !res.Applied || len(res.Surfaces) != 3 {
		t.Fatalf("cam_prune = %+v", res)
	}
	if len(res.Dropped) != 1 || res.Dropped[0].Surface != 99 {
		t.Errorf("dropped = %+v, want 99", res.Dropped)
	}
	if parsed.Cam.Infer {
		t.Errorf("cam.infer was left in the output")
	}
	for _, v := range parsed.Optimization.LocalVariables {
		if v.Name == "t99" && v.Active {
			t.Errorf("t99 is still active")
		}
	}
	for _, lk := range parsed.Optimization.VariableLinks {
		if lk.Name == "linked" && lk.Active {
			t.Errorf("linked is still active")
		}
	}
}

// TestCamPruneInferFailureLeavesNoCam: a failed prune does not write the
// inferred declaration; the candidates stay in the report.
func TestCamPruneInferFailureLeavesNoCam(t *testing.T) {
	out, stderr, code := runCamPruneCLI(t, camInferDocYAML("0.2"), "--infer")
	if code != 0 {
		t.Fatalf("exit %d, want 0\nstderr:\n%s", code, stderr)
	}
	parsed := parseAnyCamPruneOutput(t, out)
	res := parsed.CamPruneResult
	if res.Applied {
		t.Fatalf("the three-airspace fixture was reduced")
	}
	if parsed.Cam != nil {
		t.Errorf("a failed prune wrote cam: %+v", parsed.Cam)
	}
	if len(res.Surfaces) != 3 {
		t.Errorf("cam_prune.surfaces = %v, want the considered set", res.Surfaces)
	}
	if parsed.CamResult != nil {
		t.Errorf("a failed prune wrote cam_result")
	}
}

// TestCamPruneInferAirspaces: --infer-airspaces takes every air gap as the
// candidate pool, keeps declared targets, and prunes.
func TestCamPruneInferAirspaces(t *testing.T) {
	out, stderr, code := runCamPruneCLI(t, camPruneDocYAML(), "--infer-airspaces", "--count", "3")
	if code != 0 {
		t.Fatalf("exit %d\nstderr:\n%s", code, stderr)
	}
	parsed := parseAnyCamPruneOutput(t, out)
	res := parsed.CamPruneResult
	if !res.Applied || len(res.Surfaces) != 3 {
		t.Fatalf("cam_prune = %+v", res)
	}
	for _, id := range res.Surfaces {
		switch id {
		case 2, 4, 6, 99:
		default:
			t.Errorf("chose non-airspace surface %d", id)
		}
	}
	want := map[string]float64{"wide": 22.8, "mid": 24.2, "tele": 25.7}
	for _, tg := range parsed.Cam.Targets {
		if math.Abs(tg.EFL-want[tg.Config]) > 1e-9 {
			t.Errorf("target %s = %v, want the declared %v", tg.Config, tg.EFL, want[tg.Config])
		}
	}
	if strings.Contains(stderr, "replaces cam.surfaces") {
		t.Errorf("warned about replacing the same set:\n%s", stderr)
	}
}

// TestCamPruneInferAirspacesReplacesSubset: a declared subset is replaced by
// every air gap.
func TestCamPruneInferAirspacesReplacesSubset(t *testing.T) {
	doc := strings.Replace(camPruneDocYAML(), "surfaces: [2, 99, 4, 6]", "surfaces: [2, 4]", 1)
	out, stderr, code := runCamPruneCLI(t, doc, "--infer-airspaces", "--count", "3")
	if code != 0 {
		t.Fatalf("exit %d\nstderr:\n%s", code, stderr)
	}
	res := parseAnyCamPruneOutput(t, out).CamPruneResult
	if !res.Applied || len(res.Surfaces) != 3 {
		t.Fatalf("cam_prune = %+v", res)
	}
	if !strings.Contains(stderr, "replaces cam.surfaces") {
		t.Errorf("stderr does not report the pool replacement:\n%s", stderr)
	}
}

// TestCamInferKeepsDeclaredTargets: the current-|EFL| fallback never overwrites
// an explicit target.
func TestCamInferKeepsDeclaredTargets(t *testing.T) {
	out, stderr, code := runCamCLI(t, camDocYAML(), "--infer")
	if code != 0 {
		t.Fatalf("exit %d\nstderr:\n%s", code, stderr)
	}
	parsed := parseCamOutput(t, out)
	want := map[string]float64{"wide": 22.8, "mid": 24.2, "tele": 25.7}
	for _, tg := range parsed.Cam.Targets {
		if math.Abs(tg.EFL-want[tg.Config]) > 1e-9 {
			t.Errorf("target %s = %v, want the declared %v", tg.Config, tg.EFL, want[tg.Config])
		}
	}
	if strings.Contains(stderr, "current |EFL|") {
		t.Errorf("the fallback replaced a declared target:\n%s", stderr)
	}
}

// TestCamPruneStopWarning: a chosen airspace before the stop is reported.
func TestCamPruneStopWarning(t *testing.T) {
	doc := camPruneDocYAML() + "chief:\n  pupil:\n    mode: aperture_stop\n    stop_surface: 3\n"
	out, stderr, code := runCamPruneCLI(t, doc, "--freeze", "99")
	if code != 0 {
		t.Fatalf("exit %d\nstderr:\n%s", code, stderr)
	}
	if res := parseAnyCamPruneOutput(t, out).CamPruneResult; !res.Applied {
		t.Fatalf("prune not applied: %s", res.Reason)
	}
	if !strings.Contains(stderr, "upstream of the stop surface") {
		t.Errorf("stderr does not warn about the stop:\n%s", stderr)
	}
}

// TestAllAirspaces: glass thicknesses and the image plane are not candidates.
func TestAllAirspaces(t *testing.T) {
	configs := []types.Config{{
		Active: true,
		Surfaces: []types.Surface{
			{ID: 1, Material: types.Material{ND: 1.5, VD: 50}},
			{ID: 2, Material: types.Material{}},
			{ID: 3, Material: types.Material{}},
			{ID: 4, Material: types.Material{}},
		},
	}}
	if got, want := fmt.Sprint(allAirspaces(configs, []int{0}, 4)), "[2 3]"; got != want {
		t.Errorf("allAirspaces = %v, want %v", got, want)
	}
}

// TestCamPruneVariablesModes covers deactivate (default), keep, remove and the
// --fix keep skip, including the link cascade.
func TestCamPruneVariablesModes(t *testing.T) {
	active := func(out string) map[string]bool {
		parsed := parseAnyCamPruneOutput(t, out)
		m := map[string]bool{}
		for _, v := range parsed.Optimization.LocalVariables {
			m[v.Name] = v.Active
		}
		for _, lk := range parsed.Optimization.VariableLinks {
			m[lk.Name] = lk.Active
		}
		return m
	}
	has := func(out, name string) bool {
		parsed := parseAnyCamPruneOutput(t, out)
		for _, v := range parsed.Optimization.LocalVariables {
			if v.Name == name {
				return true
			}
		}
		for _, lk := range parsed.Optimization.VariableLinks {
			if lk.Name == name {
				return true
			}
		}
		return false
	}

	out, stderr, code := runCamPruneCLI(t, camPruneDocWithOptimizationYAML(), "--freeze", "99")
	if code != 0 {
		t.Fatalf("deactivate: exit %d\n%s", code, stderr)
	}
	m := active(out)
	if m["t99"] || m["linked"] || m["linked2"] {
		t.Errorf("deactivate left a dropped variable or link active: %v", m)
	}
	if !m["t4"] {
		t.Errorf("deactivate touched the kept surface's variable")
	}

	out, stderr, code = runCamPruneCLI(t, camPruneDocWithOptimizationYAML(), "--freeze", "99", "--variables", "keep")
	if code != 0 {
		t.Fatalf("keep: exit %d\n%s", code, stderr)
	}
	m = active(out)
	if !m["t99"] || !m["linked"] {
		t.Errorf("keep changed the variables: %v", m)
	}
	if !strings.Contains(stderr, "--variables keep") {
		t.Errorf("keep did not warn:\n%s", stderr)
	}

	out, stderr, code = runCamPruneCLI(t, camPruneDocWithOptimizationYAML(), "--freeze", "99", "--variables", "remove")
	if code != 0 {
		t.Fatalf("remove: exit %d\n%s", code, stderr)
	}
	for _, name := range []string{"t99", "linked", "linked2"} {
		if has(out, name) {
			t.Errorf("remove left %q in the document", name)
		}
	}
	if !has(out, "t4") {
		t.Errorf("remove deleted the kept surface's variable")
	}

	out, stderr, code = runCamPruneCLI(t, camPruneDocWithOptimizationYAML(), "--freeze", "99", "--fix", "keep")
	if code != 0 {
		t.Fatalf("fix keep: exit %d\n%s", code, stderr)
	}
	if m := active(out); !m["t99"] {
		t.Errorf("--fix keep repaired a variable although the gap still moves")
	}
	if !strings.Contains(stderr, "left alone") {
		t.Errorf("--fix keep did not warn about the untouched variables:\n%s", stderr)
	}
}
