package escape

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/types"
)

func TestDetailsForCyclePolicy(t *testing.T) {
	rep := ValidationReport{Status: MinStatusFeasibleLocalMinimum}
	c := &Cycle{maxCycles: 100, lastDetailCycle: -1}
	if !c.detailsForCycle(5, "new", rep) || !c.detailsForCycle(5, "improved", rep) {
		t.Error("new/improved must always emit a detail snapshot")
	}
	if !c.detailsForCycle(0, "repeat", rep) {
		t.Error("cycle 0 must emit a baseline detail")
	}
	if !c.detailsForCycle(10, "repeat", rep) {
		t.Error("cycle 10 must emit the heartbeat detail (maxCycles/10)")
	}
	if c.detailsForCycle(11, "repeat", rep) {
		t.Error("cycle 11 must not emit detail without a trigger")
	}
	if !c.detailsForCycle(99, "repeat", rep) {
		t.Error("the final cycle must emit detail")
	}

	inf1 := ValidationReport{
		Status: MinStatusInfeasibleBasin, Reason: ReasonInsufficientFieldThroughput,
		Failures: []ValidationFailure{{Kind: "insufficient_field_throughput", Field: 2}},
	}
	inf2 := ValidationReport{
		Status: MinStatusInfeasibleBasin, Reason: ReasonInsufficientFieldThroughput,
		Failures: []ValidationFailure{{Kind: "insufficient_field_throughput", Field: 1}},
	}
	c2 := &Cycle{maxCycles: 100, lastDetailCycle: -1}
	if !c2.detailsForCycle(30, "infeasible", inf1) {
		t.Error("first infeasible signature must emit detail")
	}
	if c2.detailsForCycle(31, "infeasible", inf1) {
		t.Error("repeated infeasible signature must not emit detail")
	}
	if !c2.detailsForCycle(32, "infeasible", inf2) {
		t.Error("changed failure signature must emit detail")
	}
}

func TestCycleReportCompactAndDetailStreams(t *testing.T) {
	var full, compact bytes.Buffer
	p := NewProgress()
	p.AddWriter(&full)
	p.AddCompactWriter(&compact)
	c := &Cycle{workerID: 1, progress: p, diagLevel: "summary", maxCycles: 10, lastDetailCycle: -1}
	c.emitCycleDiagnostics(cycleReportData{
		cycle: 0, worker: 1, outcome: "new", status: MinStatusFeasibleLocalMinimum,
		merit: 0.1, bestMerit: 0.1,
		report: ValidationReport{
			Status:     MinStatusFeasibleLocalMinimum,
			Throughput: []ThroughputDetail{{Config: "c", Field: 0, Valid: 64, Total: 64, Ratio: 1, Threshold: 0.9, Pass: true}},
		},
		phases: []PhaseSummary{{Phase: "escape_dls", Status: "accepted", Iterations: 5}},
	})
	fullLines := strings.Split(strings.TrimSpace(full.String()), "\n")
	kinds := map[string]int{}
	for _, l := range fullLines {
		var ev map[string]any
		if err := json.Unmarshal([]byte(l), &ev); err != nil {
			t.Fatalf("invalid full JSONL %q: %v", l, err)
		}
		kinds[ev["event"].(string)]++
	}
	if kinds["cycle_report"] != 1 || kinds["cycle_detail"] != 1 {
		t.Fatalf("full events = %v, want one cycle_report and one cycle_detail", kinds)
	}
	compactLines := strings.Split(strings.TrimSpace(compact.String()), "\n")
	if len(compactLines) != 1 {
		t.Fatalf("compact lines = %d (%q), want only cycle_report", len(compactLines), compact.String())
	}
	var cev map[string]any
	if err := json.Unmarshal([]byte(compactLines[0]), &cev); err != nil {
		t.Fatalf("compact json: %v", err)
	}
	if cev["event"] != "cycle_report" || cev["outcome"] != "new" || cev["detail_key"] != "w1-c0" {
		t.Errorf("compact report = %v, want outcome/detail_key", cev)
	}
	if _, ok := cev["phases"]; ok {
		t.Errorf("compact report kept nested phases: %v", cev)
	}
}

func TestParallelEscapeEmitsCycleDiagnostics(t *testing.T) {
	var buf bytes.Buffer
	p := NewProgress()
	p.AddWriter(&buf)
	cfg := types.EscapeConfig{
		GlobalConfig: types.GlobalConfig{MaxCycles: 1, GlobalWorkers: 1, DistanceThreshold: 0.1},
		HInitial:     0.5, WInitial: 0.5, HMult: 2, WMult: 1,
	}
	detailed := func(x []float64, merit float64, inner dls.Model) ValidationReport {
		return ValidationReport{
			Status: MinStatusFeasibleLocalMinimum, Reason: ReasonNone,
			Throughput: []ThroughputDetail{{Config: "c", Field: 0, Valid: 4, Total: 4, Ratio: 1, Threshold: 0.3, Pass: true}},
		}
	}
	res := parallelEscapeOf(func() dls.Model { return twoWell{} }, cfg, RunOptions{
		Progress: p, ValidateDetailedFn: detailed, Diagnostics: "summary",
	})
	if len(res.Minima) == 0 {
		t.Fatal("expected a minimum")
	}
	var reports, details []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		var ev map[string]any
		if err := json.Unmarshal([]byte(l), &ev); err != nil {
			continue
		}
		switch ev["event"] {
		case "cycle_report":
			reports = append(reports, ev)
		case "cycle_detail":
			details = append(details, ev)
		}
	}
	if len(reports) != 1 {
		t.Fatalf("cycle_report events = %d, want 1", len(reports))
	}
	r := reports[0]
	if r["outcome"] != "new" || r["best_merit"] == nil || r["detail_emitted"] != true {
		t.Errorf("cycle_report = %v", r)
	}
	phases, ok := r["phases"].([]any)
	if !ok || len(phases) != 2 {
		t.Errorf("cycle_report phases = %v, want escape_dls + clean_dls", r["phases"])
	}
	if _, ok := r["escape"]; !ok {
		t.Errorf("cycle_report missing escape summary: %v", r)
	}
	if len(details) != 1 {
		t.Fatalf("cycle_detail events = %d, want 1", len(details))
	}
	val, ok := details[0]["validation"].(map[string]any)
	if !ok {
		t.Fatalf("cycle_detail missing validation: %v", details[0])
	}
	if tp, ok := val["throughput"].([]any); !ok || len(tp) != 1 {
		t.Errorf("validation throughput = %v, want 1 row", val["throughput"])
	}
}
