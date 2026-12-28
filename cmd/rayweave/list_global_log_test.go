package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/onohiroki/rayweaver/internal/escape"
	"gopkg.in/yaml.v3"
)

// runListGlobalLogCLI runs `list global` (or `list`) over an escape/pso JSONL
// run log and returns the captured stdout.
func runListGlobalLogCLI(t *testing.T, log string, extra ...string) []byte {
	t.Helper()
	args := append([]string{"rayweave", "list", "global"}, extra...)
	return runCommand(t, args, func() { runList([]byte(log)) })
}

// escapeLogFixture is a trimmed full `--log` stream: 2 workers, 3 cycles of
// budget, one retired worker and one timeout, four discovery indices of which
// one is an infeasible basin and one is improved.
const escapeLogFixture = `{"cycle":0,"elapsed":0.1,"time":"2026-09-28T10:00:00Z","event":"params","h":0.1,"h_mult":2.0,"w":0.5,"w_mult":1.3,"distance_threshold":0.1}
{"cycle":0,"elapsed":0.2,"time":"2026-09-28T10:00:00Z","event":"start","max_cycles":3,"max_seconds":600,"workers":2}
{"cycle":0,"elapsed":1.0,"time":"2026-09-28T10:00:01Z","event":"cycle","merit":0.5,"worker":0,"phase":"escape_dls","status":"accepted","dls_status":"converged"}
{"cycle":0,"elapsed":1.5,"time":"2026-09-28T10:00:01Z","event":"minimum","cycle":0,"worker":0,"kind":"new","index":0,"merit":0.004,"min_status":"feasible_local_minimum","invalid_reason":""}
{"cycle":0,"elapsed":2.0,"time":"2026-09-28T10:00:02Z","event":"cycle","merit":0.9,"worker":1,"phase":"escape_dls","status":"accepted","dls_status":"converged"}
{"cycle":0,"elapsed":2.4,"time":"2026-09-28T10:00:02Z","event":"minimum","cycle":0,"worker":1,"kind":"new","index":1,"merit":0.009,"min_status":"infeasible_basin","invalid_reason":"insufficient_field_throughput"}
{"cycle":1,"elapsed":3.0,"time":"2026-09-28T10:00:03Z","event":"cycle","merit":0.3,"worker":0,"phase":"escape_dls","status":"accepted","dls_status":"converged"}
{"cycle":1,"elapsed":3.4,"time":"2026-09-28T10:00:03Z","event":"minimum","cycle":1,"worker":0,"kind":"new","index":2,"merit":0.002,"min_status":"feasible_local_minimum","invalid_reason":""}
{"cycle":1,"elapsed":4.0,"time":"2026-09-28T10:00:04Z","event":"cycle","merit":0.3,"worker":0,"phase":"clean_dls","status":"accepted","dls_status":"converged"}
{"cycle":2,"elapsed":5.0,"time":"2026-09-28T10:00:05Z","event":"cycle","merit":0.2,"worker":0,"phase":"escape_dls","status":"accepted","dls_status":"converged"}
{"cycle":2,"elapsed":5.4,"time":"2026-09-28T10:00:05Z","event":"minimum","cycle":2,"worker":0,"kind":"improved","index":2,"merit":0.001,"min_status":"feasible_local_minimum","invalid_reason":""}
{"cycle":3,"elapsed":6.0,"time":"2026-09-28T10:00:06Z","event":"worker_retired","worker":1,"reason":"memory_pressure","cycle":1,"explored":1,"recorded":1,"best_merit":0.009,"metrics":{"heap_alloc_mb":1024}}
{"cycle":3,"elapsed":6.1,"time":"2026-09-28T10:00:06Z","event":"worker_done","worker":1,"explored":1,"recorded":1,"retired":true,"interrupted":false,"timed_out":false}
{"cycle":3,"elapsed":7.0,"time":"2026-09-28T10:00:07Z","event":"timeout","worker":0,"cycle":3,"max_cycles":3}
{"cycle":3,"elapsed":7.1,"time":"2026-09-28T10:00:07Z","event":"worker_done","worker":0,"explored":3,"recorded":2,"retired":false,"interrupted":false,"timed_out":true}
{"cycle":3,"elapsed":7.5,"time":"2026-09-28T10:00:07Z","event":"done","workers":2,"cycles":3,"explorations":4,"minima":2,"best_merit":0.001,"timed_out":true,"interrupted":false}
{"cycle":3,"elapsed":7.6,"time":"2026-09-28T10:00:07Z","event":"global_complete","workers":2,"cycles":3,"explorations":4,"minima_count":2,"best_merit":0.001,"timed_out":true,"interrupted":false,"minima":[{"index":0,"merit":0.001,"best":true},{"index":1,"merit":0.004,"best":false}]}
`

func TestLooksLikeEscapeJSONL(t *testing.T) {
	if !looksLikeGlobalJSONL([]byte(escapeLogFixture)) {
		t.Fatal("escape log fixture was not recognised as JSONL")
	}
	// A pipeline document is not a run log.
	if looksLikeGlobalJSONL([]byte(singletYAML)) {
		t.Error("singlet pipeline YAML was recognised as a run log")
	}
	// An optimize --log stream has no "event" key.
	optLog := "{\"iter\":0,\"merit\":0.5,\"status\":\"running\"}\n{\"iter\":1,\"merit\":0.2,\"status\":\"converged\"}\n"
	if looksLikeGlobalJSONL([]byte(optLog)) {
		t.Error("optimize --log stream was recognised as an escape run log")
	}
	// A single JSON object without a known event is not a run log either.
	if looksLikeGlobalJSONL([]byte("{\"a\":1}\n{\"b\":2}\n")) {
		t.Error("arbitrary JSONL was recognised as an escape run log")
	}
	// Compact (--verbose) lines, where only the fixed key order survives.
	compact := "{\"cycle\":0,\"e\":\"00:00\",\"t\":\"10:00:00\",\"event\":\"params\",\"h\":1.00000e-01,\"w\":5.00000e-01}\n" +
		"{\"e\":\"00:01\",\"t\":\"10:00:01\",\"event\":\"worker_done\",\"worker\":0,\"escaped\":1,\"recorded\":1}\n"
	if !looksLikeGlobalJSONL([]byte(compact)) {
		t.Error("compact run log was not recognised as JSONL")
	}
	// A pso run log differs from an escape one only in the extra pso_* events.
	psoLog := "{\"e\":\"00:00\",\"t\":\"10:00:00\",\"event\":\"params\",\"h\":1.00000e-01}\n" +
		"{\"swarm_size\":2.00000e+01,\"n_vars\":7.00000e+00,\"pso_iterations\":5.00000e+01,\"inertia\":9.00000e-01,\"event\":\"pso_init\"}\n" +
		"{\"iter\":1.00000e+01,\"gbest_merit\":1.00000e-01,\"phase\":\"pso\",\"event\":\"pso_iter\"}\n"
	if !looksLikeGlobalJSONL([]byte(psoLog)) {
		t.Error("pso run log was not recognised as JSONL")
	}
}

// A legacy capture interleaves tagged plain-text warning lines with the compact
// stream. Those lines must not disqualify the whole input: the run log is still
// recognised and read, with the stray lines skipped. JSON Lines that carries no
// escape/pso event is a different case and must be reported, not read as YAML.
func TestLooksLikeMixedGlobalJSONL(t *testing.T) {
	mixed := `{"e":"00:00","t":"10:00:00","event":"params","h":0.1}
rayweave[escape]: back_focus: 1 of 5 field(s) dropped (event 1)
{"e":"00:01","t":"10:00:01","event":"minimum","index":0,"merit":0.004,"min_status":"feasible_local_minimum"}
`
	if !looksLikeGlobalJSONL([]byte(mixed)) {
		t.Fatal("a mixed plain-text/JSON capture was not recognised as a run log")
	}
	if looksLikeJSONLObjects([]byte(mixed)) {
		t.Error("a mixed capture must not count as plain JSON Lines")
	}

	optLog := `{"iter":0,"merit":0.5}
{"iter":1,"merit":0.2}
`
	if looksLikeGlobalJSONL([]byte(optLog)) {
		t.Error("an optimize --log stream was recognised as a run log")
	}
	if !looksLikeJSONLObjects([]byte(optLog)) {
		t.Error("a pure JSON Lines stream was not identified as such")
	}
	if looksLikeJSONLObjects([]byte(singletYAML)) {
		t.Error("a pipeline YAML document was identified as JSON Lines")
	}
	if looksLikeJSONLObjects([]byte(`{"global_result": {"minima": []}}`)) {
		t.Error("a single-line JSON document must not be taken for a JSON Lines stream")
	}
}

// The mixed capture used to fall through to the YAML parser and be reported as
// having no global result at all (exit 0). It must now read the run log.
func TestListGlobalReadsMixedCapture(t *testing.T) {
	mixed := `{"e":"00:00","t":"10:00:00","event":"params","h":0.10000e+00,"distance_threshold":5.00000e-02}
rayweave[escape]: back_focus: 1 of 5 field(s) dropped (event 1)
{"e":"00:05","t":"10:00:05","event":"minimum","index":0,"merit":4.00000e-03,"min_status":"feasible_local_minimum","invalid_reason":""}
{"e":"00:05","t":"10:00:05","event":"minimum_saved","index":0,"merit":4.00000e-03,"file":"min0.yaml"}
`
	out := runListGlobalLogCLI(t, mixed, "--format", "json")
	var doc struct {
		Minima []struct {
			Index int     `json:"index"`
			Merit float64 `json:"merit"`
			File  string  `json:"file"`
		} `json:"minima"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, out)
	}
	if len(doc.Minima) != 1 || doc.Minima[0].File != "min0.yaml" {
		t.Fatalf("minima = %+v, want the one saved feasible minimum", doc.Minima)
	}
}

// A compact (--verbose) run log now carries min_status/invalid_reason/file and
// the infeasible array, so `list global` classifies the basins and recovers the
// --save file names from it instead of reporting every point as feasible.
func TestListGlobalCompactClassification(t *testing.T) {
	log := `{"e":"00:00","t":"10:00:00","event":"start","max_cycles":1.00000e+01,"workers":1.00000e+00}
{"e":"00:01","t":"10:00:01","event":"minimum","index":0,"merit":4.00000e-03,"min_status":"feasible_local_minimum","invalid_reason":""}
{"e":"00:01","t":"10:00:01","event":"minimum_saved","index":0,"merit":4.00000e-03,"file":"min0.yaml"}
{"e":"00:02","t":"10:00:02","event":"minimum","index":1,"merit":9.00000e-01,"min_status":"infeasible_basin","invalid_reason":"glass_hull_violation"}
{"e":"00:02","t":"10:00:02","event":"minimum_saved","index":1,"merit":9.00000e-01,"file":"min1.yaml"}
{"e":"00:03","t":"10:00:03","event":"global_complete","workers":1,"cycles":1,"explorations":2,"minima_count":1,"best_merit":4.00000e-03,"timed_out":false,"interrupted":false,"minima":[{"index":0,"merit":4.00000e-03,"best":true}],"infeasible_basins":1,"infeasible":[{"index":0,"merit":9.00000e-01,"reason":"glass_hull_violation"}]}
`
	out := runListGlobalLogCLI(t, log, "--format", "json")
	var doc struct {
		BestMerit float64 `json:"best_merit"`
		Minima    []struct {
			Merit  float64 `json:"merit"`
			Status string  `json:"status"`
			File   string  `json:"file"`
		} `json:"minima"`
		Infeasible []struct {
			Merit  float64 `json:"merit"`
			Reason string  `json:"reason"`
			File   string  `json:"file"`
		} `json:"infeasible_basins"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, out)
	}
	if len(doc.Minima) != 1 || doc.Minima[0].Status != "feasible_local_minimum" || doc.Minima[0].File != "min0.yaml" {
		t.Fatalf("minima = %+v, want one classified feasible minimum with its file", doc.Minima)
	}
	if len(doc.Infeasible) != 1 || doc.Infeasible[0].Reason != "glass_hull_violation" || doc.Infeasible[0].File != "min1.yaml" {
		t.Fatalf("infeasible = %+v, want the basin with its reason and file", doc.Infeasible)
	}
	if doc.BestMerit != 0.004 {
		t.Errorf("best_merit = %v, want 0.004 (the feasible minimum, not the basin)", doc.BestMerit)
	}
}

// Round trip through the reporter's own compact writer: the fixed key order and
// the reader's field names must not drift apart, or a captured --verbose stream
// would silently lose the classification, files and basins again.
func TestListGlobalCompactRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	p := escape.NewProgress()
	p.AddCompactWriter(&buf)
	p.Event("params", map[string]any{"h": 2.0, "w": 1.0, "h_mult": 2.0, "w_mult": 1.3, "distance_threshold": 0.05})
	p.Event("start", map[string]any{"workers": 1, "max_cycles": 3, "max_seconds": 60.0})
	p.Event("minimum", map[string]any{"index": 0, "merit": 0.004, "kind": "new", "min_status": "feasible_local_minimum", "invalid_reason": ""})
	p.Event("minimum_saved", map[string]any{"index": 0, "merit": 0.004, "file": "min0.yaml", "new": true, "version": 0})
	p.Event("minimum", map[string]any{"index": 1, "merit": 0.9, "kind": "new", "min_status": "infeasible_basin", "invalid_reason": "glass_hull_violation"})
	p.Event("minimum_saved", map[string]any{"index": 1, "merit": 0.9, "file": "min1.yaml", "new": true, "version": 0})
	p.Event("global_complete", map[string]any{
		"workers": 1, "cycles": 1, "explorations": 2, "minima_count": 1,
		"best_merit": 0.004, "timed_out": false, "interrupted": false,
		"minima":            []any{map[string]any{"index": 0, "merit": 0.004, "best": true}},
		"infeasible_basins": 1,
		"infeasible":        []any{map[string]any{"index": 0, "merit": 0.9, "reason": "glass_hull_violation"}},
	})

	out := runListGlobalLogCLI(t, buf.String(), "--format", "json")
	var doc struct {
		Minima []struct {
			Merit  float64 `json:"merit"`
			Status string  `json:"status"`
			File   string  `json:"file"`
		} `json:"minima"`
		Infeasible []struct {
			Reason string `json:"reason"`
			File   string `json:"file"`
		} `json:"infeasible_basins"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, out)
	}
	if len(doc.Minima) != 1 || doc.Minima[0].Status != "feasible_local_minimum" || doc.Minima[0].File != "min0.yaml" {
		t.Fatalf("minima = %+v, want the classified feasible minimum with its file", doc.Minima)
	}
	if len(doc.Infeasible) != 1 || doc.Infeasible[0].Reason != "glass_hull_violation" {
		t.Fatalf("infeasible = %+v, want the basin with its reason", doc.Infeasible)
	}
}

// escapeSignalLogFixture is a full `--log` stream of a run stopped by two
// signals and then force-quit, with the resource guard tightening the memory
// limit, retiring a worker and reporting a save error.
const escapeSignalLogFixture = `{"elapsed":0.2,"time":"2026-09-28T10:00:00Z","event":"start","max_cycles":40,"workers":4}
{"elapsed":1.0,"time":"2026-09-28T10:00:01Z","event":"minimum","cycle":0,"worker":0,"kind":"new","index":0,"merit":0.001,"min_status":"feasible_local_minimum"}
{"elapsed":5.0,"time":"2026-09-28T10:00:05Z","event":"resource","cycle":2,"workers":4,"heap_alloc_mb":512.3,"heap_sys_mb":700.1,"pressure_level":1,"compaction_rate_per_s":0.35}
{"elapsed":6.0,"time":"2026-09-28T10:00:06Z","event":"memory_limit","kind":"tighten","reason":"heap_pressure","before_mb":2048,"after_mb":1536,"metrics":{}}
{"elapsed":6.5,"time":"2026-09-28T10:00:06Z","event":"worker_retire","worker":2,"reason":"compaction_rate","cycle":3,"workers_before":4,"workers_after":3,"min_workers":1}
{"elapsed":7.0,"time":"2026-09-28T10:00:07Z","event":"resource","cycle":3,"workers":3,"heap_alloc_mb":410.0,"pressure_level":2,"note":"trend_change"}
{"elapsed":8.0,"time":"2026-09-28T10:00:08Z","event":"worker_retired","worker":2,"reason":"compaction_rate","cycle":3,"explored":3,"recorded":2,"best_merit":0.004}
{"elapsed":9.0,"time":"2026-09-28T10:00:09Z","event":"interrupt","signal":"terminated"}
{"elapsed":9.5,"time":"2026-09-28T10:00:09Z","event":"worker_done","worker":0,"explored":5,"recorded":3,"retired":false,"interrupted":true,"timed_out":false}
{"elapsed":12.0,"time":"2026-09-28T10:00:12Z","event":"interrupt_dls","signal":"terminated"}
{"elapsed":12.5,"time":"2026-09-28T10:00:12Z","event":"error","message":"save minima0.yaml: write failed, no space left on device"}
{"elapsed":13.0,"time":"2026-09-28T10:00:13Z","event":"worker_done","worker":0,"explored":5,"recorded":3,"retired":false,"interrupted":true,"timed_out":false}
{"elapsed":14.0,"time":"2026-09-28T10:00:14Z","event":"force_quit"}
`

// escapeInfeasibleLogFixture is a full `--log` stream of a run stopped by one
// signal that recorded only infeasible basins (`--save --keep-infeasible`, so
// every basin has a saved file). Mirrors the shape that used to render an
// empty listing: feasible solutions are kept separate from the basins.
const escapeInfeasibleLogFixture = `{"elapsed":0.2,"time":"2026-09-28T10:00:00Z","event":"start","max_cycles":40,"workers":8,"max_seconds":28800}
{"elapsed":875.1,"time":"2026-09-28T10:14:35Z","event":"minimum_saved","index":0,"file":"v40-min0.yaml","merit":81347.3,"new":true,"version":0}
{"elapsed":875.1,"time":"2026-09-28T10:14:35Z","event":"minimum","cycle":0,"worker":7,"index":0,"kind":"new","merit":81347.3,"min_status":"infeasible_basin","invalid_reason":"glass_hull_violation"}
{"elapsed":967.4,"time":"2026-09-28T10:16:07Z","event":"minimum_saved","index":1,"file":"v40-min1.yaml","merit":2413964.6,"new":true,"version":0}
{"elapsed":967.4,"time":"2026-09-28T10:16:07Z","event":"minimum","cycle":0,"worker":6,"index":1,"kind":"new","merit":2413964.6,"min_status":"infeasible_basin","invalid_reason":"glass_hull_violation"}
{"elapsed":1156.0,"time":"2026-09-28T10:19:16Z","event":"minimum_saved","index":2,"file":"v40-min2.yaml","merit":843930.6,"new":true,"version":0}
{"elapsed":1156.0,"time":"2026-09-28T10:19:16Z","event":"minimum","cycle":0,"worker":4,"index":2,"kind":"new","merit":843930.6,"min_status":"infeasible_basin","invalid_reason":"insufficient_field_throughput"}
{"elapsed":3908.4,"time":"2026-09-28T11:05:08Z","event":"interrupt","signal":"terminated"}
`

func TestListEscapeFromLogInfeasibleOnly(t *testing.T) {
	out := runListGlobalLogCLI(t, escapeInfeasibleLogFixture, "--format", "json")
	var doc struct {
		BestMerit        float64 `json:"best_merit"`
		FileDir          string  `json:"file_directory"`
		Minima           []struct{}
		InfeasibleBasins []struct {
			Index  int     `json:"index"`
			Merit  float64 `json:"merit"`
			Status string  `json:"status"`
			Reason string  `json:"reason"`
			File   string  `json:"file"`
		} `json:"infeasible_basins"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, out)
	}
	// The whole run found no feasible solution: the listing must still report
	// what it discovered, and must not claim a best merit.
	if len(doc.Minima) != 0 {
		t.Errorf("minima = %+v, want none", doc.Minima)
	}
	if doc.BestMerit != 0 {
		t.Errorf("best_merit = %v, want 0 (no feasible minimum)", doc.BestMerit)
	}
	if len(doc.InfeasibleBasins) != 3 {
		t.Fatalf("infeasible_basins = %d, want 3: %+v", len(doc.InfeasibleBasins), doc.InfeasibleBasins)
	}
	// Re-ranked by merit, so the saved discovery indices are permuted.
	want := []struct {
		merit  float64
		reason string
		file   string
	}{
		{81347.3, "glass_hull_violation", "v40-min0.yaml"},
		{843930.6, "insufficient_field_throughput", "v40-min2.yaml"},
		{2413964.6, "glass_hull_violation", "v40-min1.yaml"},
	}
	for i, w := range want {
		got := doc.InfeasibleBasins[i]
		if got.Index != i {
			t.Errorf("basins[%d].index = %d, want %d", i, got.Index, i)
		}
		if got.Merit != w.merit {
			t.Errorf("basins[%d].merit = %v, want %v", i, got.Merit, w.merit)
		}
		if got.Status != "infeasible_basin" {
			t.Errorf("basins[%d].status = %q, want infeasible_basin", i, got.Status)
		}
		if got.Reason != w.reason {
			t.Errorf("basins[%d].reason = %q, want %q", i, got.Reason, w.reason)
		}
		if got.File != w.file {
			t.Errorf("basins[%d].file = %q, want %q (from minimum_saved)", i, got.File, w.file)
		}
	}
	// Relative --save names share the working directory, which carries no
	// information, so no File Directory is reported.
	if doc.FileDir != "" {
		t.Errorf("file_directory = %q, want empty", doc.FileDir)
	}
}

func TestListEscapeFromLogInfeasibleTable(t *testing.T) {
	out := runListGlobalLogCLI(t, escapeInfeasibleLogFixture)
	text := string(out)
	if strings.Contains(text, "Local Minima:") {
		t.Errorf("no feasible minimum was found, so Local Minima must be absent:\n%s", text)
	}
	for _, want := range []string{
		"Infeasible Basins:",
		"Reason",
		"File",
		"v40-min0.yaml",
		"glass_hull_violation",
		"insufficient_field_throughput",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("table output missing %q:\n%s", want, text)
		}
	}
	// Best Merit stays absent rather than reporting an infeasible point.
	if strings.Contains(text, "Best Merit") {
		t.Errorf("best merit must not be reported for an infeasible-only run:\n%s", text)
	}

	csvOut := runListGlobalLogCLI(t, escapeInfeasibleLogFixture, "--format", "csv")
	csvText := string(csvOut)
	if !strings.Contains(csvText, "Infeasible Basins:\nindex,merit,file,reason\n") {
		t.Errorf("csv basins header wrong:\n%s", csvText)
	}
	if !strings.Contains(csvText, "0,81347.3,v40-min0.yaml,glass_hull_violation") {
		t.Errorf("csv basin row wrong:\n%s", csvText)
	}
}

// escapeMixedLogFixture mixes one feasible solution (improved once) with two
// infeasible basins; only the feasible one is saved (--save without
// --keep-infeasible), so the two lists disagree about file names.
const escapeMixedLogFixture = `{"elapsed":0.2,"event":"start","max_cycles":10,"workers":2}
{"elapsed":1.0,"event":"minimum_saved","index":0,"file":"/tmp/esc/minima0.yaml","merit":0.004,"new":true,"version":0}
{"elapsed":1.0,"event":"minimum","cycle":0,"worker":0,"index":0,"kind":"new","merit":0.004,"min_status":"feasible_local_minimum"}
{"elapsed":2.0,"event":"minimum","cycle":0,"worker":1,"index":1,"kind":"new","merit":0.05,"min_status":"infeasible_basin","invalid_reason":"aperture_clipping"}
{"elapsed":3.0,"event":"minimum_saved","index":0,"file":"/tmp/esc/minima0.yaml","merit":0.001,"new":false,"version":1}
{"elapsed":3.0,"event":"minimum","cycle":1,"worker":0,"index":0,"kind":"improved","merit":0.001,"min_status":"feasible_local_minimum"}
{"elapsed":4.0,"event":"global_complete","workers":2,"cycles":10,"explorations":2,"minima_count":1,"best_merit":0.001,"minima":[{"index":0,"merit":0.001,"best":true}]}
`

func TestListEscapeFromLogMixedFeasibleAndInfeasible(t *testing.T) {
	out := runListGlobalLogCLI(t, escapeMixedLogFixture, "--format", "json")
	var doc struct {
		FileDir   string  `json:"file_directory"`
		BestMerit float64 `json:"best_merit"`
		Minima    []struct {
			Index int     `json:"index"`
			Merit float64 `json:"merit"`
			File  string  `json:"file"`
		} `json:"minima"`
		InfeasibleBasins []struct {
			Index  int     `json:"index"`
			Merit  float64 `json:"merit"`
			Reason string  `json:"reason"`
			File   string  `json:"file"`
		} `json:"infeasible_basins"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, out)
	}
	// The improved merit replaces the first one; the file name survives.
	if len(doc.Minima) != 1 || doc.Minima[0].Merit != 0.001 || doc.Minima[0].File != "minima0.yaml" {
		t.Fatalf("minima = %+v, want one improved row keeping its file", doc.Minima)
	}
	if doc.BestMerit != 0.001 {
		t.Errorf("best_merit = %v, want 0.001", doc.BestMerit)
	}
	// The basins were not saved (--save without --keep-infeasible), so they
	// carry no file and the File column is dropped for that table.
	if len(doc.InfeasibleBasins) != 1 {
		t.Fatalf("infeasible_basins = %+v, want one", doc.InfeasibleBasins)
	}
	if doc.InfeasibleBasins[0].Reason != "aperture_clipping" {
		t.Errorf("basins[0].reason = %q", doc.InfeasibleBasins[0].Reason)
	}
	if doc.InfeasibleBasins[0].File != "" {
		t.Errorf("basins[0].file = %q, want empty (never written)", doc.InfeasibleBasins[0].File)
	}
	if doc.FileDir != "/tmp/esc" {
		t.Errorf("file_directory = %q, want /tmp/esc", doc.FileDir)
	}

	text := string(runListGlobalLogCLI(t, escapeMixedLogFixture))
	// The minima table gains a File column (recovered), the basins table does
	// not (nothing saved for them).
	if !strings.Contains(text, "Infeasible Basins:\nIndex     Merit  Reason") {
		t.Errorf("basin table should not show a File column:\n%s", text)
	}
	if !strings.Contains(text, "0.001000  feasible_local_minimum  minima0.yaml") {
		t.Errorf("minima table should show the recovered file:\n%s", text)
	}
}

func TestListEscapeFromLogInfeasibleFallback(t *testing.T) {
	// Without `minimum` events the global_complete summary supplies both
	// lists (the basins array carries index, merit and reason).
	log := `{"elapsed":0.2,"event":"start","max_cycles":10,"workers":2}
{"elapsed":9.0,"event":"global_complete","workers":2,"cycles":10,"explorations":12,"minima_count":1,"best_merit":0.002,"minima":[{"index":0,"merit":0.002,"best":true}],"infeasible_basins":2,"infeasible":[{"index":0,"merit":9.5,"reason":"geometry_violation"},{"index":1,"merit":3.25,"reason":"ray_trace_failure"}]}
`
	out := runListGlobalLogCLI(t, log, "--format", "json")
	var doc struct {
		Minima           []struct{ Merit float64 } `json:"minima"`
		InfeasibleBasins []struct {
			Merit  float64 `json:"merit"`
			Reason string  `json:"reason"`
		} `json:"infeasible_basins"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, out)
	}
	if len(doc.Minima) != 1 || doc.Minima[0].Merit != 0.002 {
		t.Fatalf("minima = %+v", doc.Minima)
	}
	if len(doc.InfeasibleBasins) != 2 {
		t.Fatalf("infeasible_basins = %+v, want the global_complete fallback", doc.InfeasibleBasins)
	}
	if doc.InfeasibleBasins[0].Merit != 9.5 || doc.InfeasibleBasins[0].Reason != "geometry_violation" {
		t.Errorf("basins[0] = %+v", doc.InfeasibleBasins[0])
	}
}

func TestListEscapeFromPipelineInfeasibleBasins(t *testing.T) {
	// A pipeline document written with --keep-infeasible carries the basins in
	// global_result.infeasible_basins; they are listed the same way.
	pipeline := `global_result:
  best_index: 0
  best_merit: 0.002
  minima:
    - index: 0
      merit: 0.002
      status: feasible_local_minimum
      file: /tmp/esc/minima0.yaml
  infeasible_basins:
    - index: 0
      merit: 5.5
      status: infeasible_basin
      invalid_reason: glass_hull_violation
    - index: 1
      merit: 7.5
      status: infeasible_basin
      invalid_reason: ray_trace_failure
`
	text := string(runListGlobalLogCLI(t, pipeline))
	if !strings.Contains(text, "Infeasible Basins:") {
		t.Fatalf("pipeline basins section missing:\n%s", text)
	}
	if !strings.Contains(text, "glass_hull_violation") || !strings.Contains(text, "ray_trace_failure") {
		t.Errorf("pipeline basin reasons missing:\n%s", text)
	}
	// The feasible list keeps its element powers and file column unchanged.
	if !strings.Contains(text, "Element Powers:") && !strings.Contains(text, "minima0.yaml") {
		t.Errorf("pipeline minima listing changed:\n%s", text)
	}
}

func TestListEscapeFromLogEvents(t *testing.T) {
	out := runListGlobalLogCLI(t, escapeSignalLogFixture, "--format", "json")
	var doc struct {
		Interrupted bool `json:"interrupted"`
		Events      []struct {
			Event   string   `json:"event"`
			Detail  string   `json:"detail"`
			Elapsed *float64 `json:"elapsed_s"`
		} `json:"events"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, out)
	}
	if !doc.Interrupted {
		t.Error("interrupted should still be reported in Global Result")
	}

	// Every run-level event is listed once, in log order.
	want := []struct {
		event   string
		detail  string
		elapsed float64
	}{
		{"resource", "heap=512.3 MB pressure=1 compaction=0.35/s", 5.0},
		{"memory_limit", "tighten heap_pressure 2048→1536 MB", 6.0},
		{"worker_retire", "worker 2 reason=compaction_rate cycle=3", 6.5},
		{"resource", "heap=410.0 MB pressure=2 trend_change", 7.0},
		{"interrupt", "terminated", 9.0},
		{"interrupt_dls", "terminated", 12.0},
		{"error", "save minima0.yaml: write failed, no space left on device", 12.5},
		{"force_quit", "", 14.0},
	}
	if len(doc.Events) != len(want) {
		t.Fatalf("events = %d, want %d: %+v", len(doc.Events), len(want), doc.Events)
	}
	for i, w := range want {
		got := doc.Events[i]
		if got.Event != w.event {
			t.Errorf("events[%d].event = %q, want %q", i, got.Event, w.event)
		}
		if got.Detail != w.detail {
			t.Errorf("events[%d].detail = %q, want %q", i, got.Detail, w.detail)
		}
		if got.Elapsed == nil || *got.Elapsed != w.elapsed {
			t.Errorf("events[%d].elapsed_s = %v, want %v", i, got.Elapsed, w.elapsed)
		}
	}
}

func TestListEscapeFromLogEventsTableAndCSV(t *testing.T) {
	out := runListGlobalLogCLI(t, escapeSignalLogFixture)
	text := string(out)
	if !strings.Contains(text, "Log Events:") {
		t.Fatalf("table output missing the Log Events section:\n%s", text)
	}
	for _, want := range []string{
		"Event",
		"Detail",
		"Elapsed[s]",
		"interrupt",
		"interrupt_dls",
		"terminated",
		"memory_limit",
		"tighten heap_pressure 2048→1536 MB",
		"worker_retire",
		"worker 2 reason=compaction_rate cycle=3",
		"save minima0.yaml: write failed, no space left on device",
		"force_quit",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("Log Events table missing %q:\n%s", want, text)
		}
	}

	csvOut := runListGlobalLogCLI(t, escapeSignalLogFixture, "--format", "csv")
	csvText := string(csvOut)
	if !strings.Contains(csvText, "Log Events:\nevent,detail,elapsed_s\n") {
		t.Errorf("csv output missing the Log Events header:\n%s", csvText)
	}
	if !strings.Contains(csvText, "interrupt,terminated,9\n") {
		t.Errorf("csv signal row wrong:\n%s", csvText)
	}
	if !strings.Contains(csvText, `error,"save minima0.yaml: write failed, no space left on device",12.5`) {
		t.Errorf("csv error row wrong:\n%s", csvText)
	}
}

func TestListEscapeFromLogEventsCompact(t *testing.T) {
	// A compact stream keeps only the event name; the detail columns are
	// dropped and the elapsed time is read from the HH:MM clock.
	log := `{"e":"00:00","t":"10:00:00","event":"start","max_cycles":1.00000e+01,"workers":1.00000e+00}
{"e":"02:05","t":"10:02:05","event":"interrupt"}
{"e":"02:06","t":"10:02:06","event":"interrupt_dls"}
`
	out := runListGlobalLogCLI(t, log, "--format", "json")
	var doc struct {
		Events []struct {
			Event   string   `json:"event"`
			Detail  string   `json:"detail"`
			Elapsed *float64 `json:"elapsed_s"`
		} `json:"events"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, out)
	}
	if len(doc.Events) != 2 {
		t.Fatalf("events = %d, want 2: %+v", len(doc.Events), doc.Events)
	}
	if doc.Events[0].Event != "interrupt" || doc.Events[0].Detail != "" {
		t.Errorf("events[0] = %+v, want interrupt with no detail", doc.Events[0])
	}
	if doc.Events[0].Elapsed == nil || *doc.Events[0].Elapsed != 7500 {
		t.Errorf("events[0].elapsed_s = %v, want 7500 (the compact HH:MM clock, 2h05m)",
			formatOptionalFloat(doc.Events[0].Elapsed))
	}
	if doc.Events[1].Event != "interrupt_dls" {
		t.Errorf("events[1] = %+v", doc.Events[1])
	}
}

// escapeWarnLogFixture is a captured --verbose stream whose optimiser warnings
// have become structured "warn" events. Consecutive copies of one message
// differ only in the throttle sequence the warning appends as " (event N)"; a
// second message and an `interrupt` are interleaved between two copies of the
// first to prove the fold is by message across the whole log, not only
// consecutive rows.
const escapeWarnLogFixture = `{"e":"00:00","t":"10:00:00","event":"start","max_cycles":1.00000e+01,"workers":1.00000e+00}
{"e":"00:01","t":"10:00:01","event":"warn","message":"power_solve: surface 4 has no free curvature variable (event 1)"}
{"e":"00:02","t":"10:00:02","event":"warn","message":"power_solve: surface 4 has no free curvature variable (event 2)"}
{"e":"00:03","t":"10:00:03","event":"warn","message":"cannot read AGF file SK18.agf (event 3)"}
{"e":"00:04","t":"10:00:04","event":"warn","message":"power_solve: surface 4 has no free curvature variable (event 4)"}
{"e":"00:05","t":"10:00:05","event":"interrupt"}
{"e":"00:06","t":"10:00:06","event":"global_complete","workers":1,"cycles":1,"explorations":1,"minima_count":0,"best_merit":1.0,"timed_out":false,"interrupted":true}
`

func TestListEscapeWarnEventsFolded(t *testing.T) {
	if !looksLikeGlobalJSONL([]byte(escapeWarnLogFixture)) {
		t.Fatal("a stream carrying warn events was not recognised as a run log")
	}

	out := runListGlobalLogCLI(t, escapeWarnLogFixture, "--format", "json")
	var doc struct {
		Events []struct {
			Event   string   `json:"event"`
			Detail  string   `json:"detail"`
			Elapsed *float64 `json:"elapsed_s"`
			Count   int      `json:"count"`
		} `json:"events"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, out)
	}

	// Every copy of one message folds into its first row even when copies are
	// separated by another message; the distinct message keeps its own row,
	// then the interrupt follows.
	if len(doc.Events) != 3 {
		t.Fatalf("events = %d, want 3: %+v", len(doc.Events), doc.Events)
	}
	warn0, warn1, interrupt := doc.Events[0], doc.Events[1], doc.Events[2]
	if warn0.Event != runEventWarn || warn1.Event != runEventWarn {
		t.Fatalf("events[0..1] = %q / %q, want warn / warn", warn0.Event, warn1.Event)
	}
	if warn0.Count != 3 {
		t.Errorf("events[0].count = %d, want 3 log rows summarised across the whole log", warn0.Count)
	}
	if !strings.Contains(warn0.Detail, "power_solve") {
		t.Errorf("events[0].detail = %q, want the first occurrence's message", warn0.Detail)
	}
	if warn0.Elapsed == nil || *warn0.Elapsed != 60 {
		t.Errorf("events[0].elapsed_s = %v, want 60 (the first occurrence's time, e=00:01)",
			formatOptionalFloat(warn0.Elapsed))
	}
	if warn1.Count != 1 {
		t.Errorf("events[1].count = %d, want 1 (an unfolded warn reports its lone occurrence)", warn1.Count)
	}
	if !strings.Contains(warn1.Detail, "cannot read AGF") {
		t.Errorf("events[1].detail = %q, want the differing message", warn1.Detail)
	}
	if interrupt.Event != "interrupt" {
		t.Errorf("events[2] = %+v, want the interrupt that followed the warnings", interrupt)
	}

	// The human-readable formats show the fold as (×N) in the Detail cell.
	table := string(runListGlobalLogCLI(t, escapeWarnLogFixture))
	if !strings.Contains(table, "(×3)") {
		t.Errorf("table output missing the fold count (×3):\n%s", table)
	}
	csv := string(runListGlobalLogCLI(t, escapeWarnLogFixture, "--format", "csv"))
	if !strings.Contains(csv, "warn,") || !strings.Contains(csv, "(×3)") {
		t.Errorf("csv output missing the folded warn row:\n%s", csv)
	}
}

// The per-evaluation back_focus diagnostics are omitted from Log Events: they
// are not run-level events and on a long run their few dozen distinct messages
// span tens of thousands of rows. A log whose only warnings are those gains no
// section at all, while every other warning still appears.
func TestListEscapeBackFocusWarnsOmitted(t *testing.T) {
	log := `{"e":"00:00","t":"10:00:00","event":"start","max_cycles":1.00000e+01,"workers":1.00000e+00}
{"e":"00:01","t":"10:00:01","event":"warn","message":"back_focus: 1 of 5 field(s) dropped: field 4 @ 587.600000 nm: only 0 valid grid rays; spot best focus of the surviving fields applied (event 1)"}
{"e":"00:02","t":"10:00:02","event":"warn","message":"back_focus: 2 of 5 field(s) dropped: field 3 @ 587.600000 nm: only 0 valid grid rays; field 4 @ 587.600000 nm: only 0 valid grid rays; spot best focus of the surviving fields applied (event 1)"}
{"e":"00:03","t":"10:00:03","event":"warn","message":"cannot parse AGF file SK18.agf: bad header"}
{"e":"00:04","t":"10:00:04","event":"interrupt"}
`
	table := string(runListGlobalLogCLI(t, log))
	if strings.Contains(table, "back_focus:") {
		t.Errorf("back_focus warn must be omitted from Log Events:\n%s", table)
	}
	if !strings.Contains(table, "cannot parse AGF file") {
		t.Errorf("a non-back_focus warn must stay in Log Events:\n%s", table)
	}

	// A log whose only run-level event was a back_focus warn has no section.
	onlyBackFocus := `{"e":"00:00","t":"10:00:00","event":"start","max_cycles":1.00000e+01,"workers":1.00000e+00}
{"e":"00:01","t":"10:00:01","event":"warn","message":"back_focus: 1 of 5 field(s) dropped: field 4 @ 587.600000 nm: only 0 valid grid rays; spot best focus of the surviving fields applied (event 1)"}
`
	if strings.Contains(string(runListGlobalLogCLI(t, onlyBackFocus, "--format", "json")), "\"events\"") {
		t.Error("a log whose only warning was a back_focus diagnostic must not gain a Log Events section")
	}
}

func TestRunEventKey(t *testing.T) {
	// Only a trailing " (event N)" is stripped, and only when N is all digits.
	cases := []struct{ in, want string }{
		{"a warning (event 1)", "a warning"},
		{"a warning (event 12345)", "a warning"},
		{"a warning (event 1) (event 2)", "a warning (event 1)"},
		{"a warning (event)", "a warning (event)"},
		{"a warning (event )", "a warning (event )"},
		{"a warning (event x1)", "a warning (event x1)"},
		{"a (event 2) b (event 3)", "a (event 2) b"},
		{"event 7", "event 7"},
		{"", ""},
	}
	for _, c := range cases {
		if got := runEventKey(c.in); got != c.want {
			t.Errorf("runEventKey(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestListEscapeNoEventsForCleanLog(t *testing.T) {
	// A log without any run-level event must not gain an empty section.
	out := runListGlobalLogCLI(t, escapeLogFixture, "--format", "json")
	if strings.Contains(string(out), "\"events\"") {
		t.Errorf("events key must be absent for a log with no run-level events:\n%s", out)
	}
	// The pipeline path never has it either.
	if strings.Contains(string(runListGlobalLogCLI(t, "global_result:\n  best_index: 0\n", "--format", "json")), "events") {
		t.Error("events key must be absent for a pipeline document")
	}
}

func TestListEscapeFromLogYAML(t *testing.T) {
	out := runListGlobalLogCLI(t, escapeLogFixture, "--format", "yaml")
	var doc struct {
		Params []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"params"`
		Minima []struct {
			Index  int     `json:"index"`
			Merit  float64 `json:"merit"`
			Status string  `json:"status"`
		} `json:"minima"`
		BestIndex   int     `json:"best_index"`
		BestMerit   float64 `json:"best_merit"`
		TimedOut    bool    `json:"timed_out"`
		Interrupted bool    `json:"interrupted"`
		Run         *struct {
			Workers      int     `json:"workers"`
			Cycles       int     `json:"cycles"`
			Explorations int     `json:"explorations"`
			Minima       int     `json:"minima_count"`
			Elapsed      float64 `json:"elapsed_s"`
		} `json:"run"`
		Workers []struct {
			Worker    int      `json:"worker"`
			Status    string   `json:"status"`
			Cycles    int      `json:"cycles"`
			Explored  int      `json:"explored"`
			Recorded  int      `json:"recorded"`
			BestMerit *float64 `json:"best_merit"`
			Elapsed   float64  `json:"elapsed_s"`
			Reason    string   `json:"reason"`
		} `json:"workers"`
	}
	if err := json.Unmarshal(convertYAMLtoJSON(t, out), &doc); err != nil {
		t.Fatalf("unmarshal list output: %v\n%s", err, out)
	}

	// Params come from the params/start events only.
	want := map[string]string{
		"Max Cycles":         "3",
		"Global Workers":     "2",
		"Max Seconds":        "600.000000",
		"Distance Threshold": "0.100000",
		"H Initial":          "0.100000",
		"W Initial":          "0.500000",
		"H Mult":             "2.000000",
		"W Mult":             "1.300000",
	}
	got := map[string]string{}
	for _, p := range doc.Params {
		got[p.Name] = p.Value
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("param %s = %q, want %q", k, got[k], v)
		}
	}
	// Parameters absent from the log must not appear.
	if _, ok := got["Stall Early Stop"]; ok {
		t.Error("Stall Early Stop must not be shown for a run log (not in the params event)")
	}

	// Minima: merit-sorted rank, infeasible basin excluded, improved merit kept.
	if len(doc.Minima) != 2 {
		t.Fatalf("minima count = %d, want 2 (%+v)", len(doc.Minima), doc.Minima)
	}
	if doc.Minima[0].Index != 0 || doc.Minima[0].Merit != 0.001 {
		t.Errorf("minima[0] = %+v, want index 0 merit 0.001", doc.Minima[0])
	}
	if doc.Minima[0].Status != "feasible_local_minimum" {
		t.Errorf("minima[0].status = %q, want feasible_local_minimum", doc.Minima[0].Status)
	}
	if doc.Minima[1].Index != 1 || doc.Minima[1].Merit != 0.004 {
		t.Errorf("minima[1] = %+v, want index 1 merit 0.004", doc.Minima[1])
	}
	if doc.BestIndex != 0 || doc.BestMerit != 0.001 {
		t.Errorf("best = %d/%v, want 0/0.001", doc.BestIndex, doc.BestMerit)
	}
	if !doc.TimedOut || doc.Interrupted {
		t.Errorf("timed_out/interrupted = %v/%v, want true/false", doc.TimedOut, doc.Interrupted)
	}

	// Run aggregate.
	if doc.Run == nil {
		t.Fatal("run section missing")
	}
	if doc.Run.Workers != 2 || doc.Run.Cycles != 3 || doc.Run.Explorations != 4 || doc.Run.Minima != 2 {
		t.Errorf("run = %+v, want workers 2 cycles 3 explorations 4 minima 2", *doc.Run)
	}
	if doc.Run.Elapsed != 7.6 {
		t.Errorf("run.elapsed_s = %v, want 7.6", doc.Run.Elapsed)
	}

	// Worker lifecycle.
	if len(doc.Workers) != 2 {
		t.Fatalf("workers = %d, want 2", len(doc.Workers))
	}
	w0, w1 := doc.Workers[0], doc.Workers[1]
	if w0.Worker != 0 || w0.Status != "timeout" || w0.Cycles != 4 || w0.Explored != 3 || w0.Recorded != 2 {
		t.Errorf("workers[0] = %+v", w0)
	}
	if w0.Elapsed != 7.1 {
		t.Errorf("workers[0].elapsed_s = %v, want 7.1", w0.Elapsed)
	}
	if w0.BestMerit != nil {
		t.Errorf("workers[0].best_merit = %v, want absent", *w0.BestMerit)
	}
	if w1.Worker != 1 || w1.Status != "retired" || w1.Cycles != 2 || w1.Reason != "memory_pressure" {
		t.Errorf("workers[1] = %+v", w1)
	}
	if w1.BestMerit == nil || *w1.BestMerit != 0.009 {
		t.Errorf("workers[1].best_merit = %v, want 0.009", w1.BestMerit)
	}
}

func TestListEscapeFromLogTable(t *testing.T) {
	out := runListGlobalLogCLI(t, escapeLogFixture)
	text := string(out)
	for _, want := range []string{
		"Global Parameters:",
		"Global Result:",
		"Global Run:",
		"Local Minima:",
		"Workers:",
		"Run Elapsed",
		"Timed Out",
		"timeout",
		"retired",
		"memory_pressure",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("table output missing %q:\n%s", want, text)
		}
	}
	// A run log has no saved-file names, so the File column is dropped.
	if strings.Contains(text, "File Directory") || strings.Contains(text, "File\n") {
		t.Errorf("run log table must not show saved-file information:\n%s", text)
	}
	// Element powers are not recoverable from a run log.
	if strings.Contains(text, "Element Powers") {
		t.Errorf("run log table must not show element powers:\n%s", text)
	}
}

func TestListEscapeFromLogCSV(t *testing.T) {
	out := runListGlobalLogCLI(t, escapeLogFixture, "--format", "csv")
	text := string(out)
	if !strings.Contains(text, "Local Minima:\nindex,merit,status\n") {
		t.Errorf("csv minima header should drop the file column:\n%s", text)
	}
	if !strings.Contains(text, "Global Run:") {
		t.Errorf("csv output missing the Global Run section:\n%s", text)
	}
	if !strings.Contains(text, "worker,status,cycles,explored,recorded,best_merit,elapsed_s,reason\n") {
		t.Errorf("csv output missing the workers header:\n%s", text)
	}
	if !strings.Contains(text, "1,retired,2,1,1,0.009,6.1,memory_pressure") {
		t.Errorf("csv worker row wrong:\n%s", text)
	}
}

func TestListEscapeFromLogMinimal(t *testing.T) {
	// A log truncated before global_complete: the minima still come from the
	// `minimum` events, and the best merit from them rather than the summary.
	log := `{"elapsed":0.1,"event":"params","h":0.1,"w":0.5,"h_mult":2.0,"w_mult":1.3,"distance_threshold":0.1}
{"elapsed":0.2,"event":"start","max_cycles":10,"workers":4}
{"elapsed":1.0,"event":"minimum","cycle":0,"worker":0,"kind":"new","index":3,"merit":0.5,"min_status":"feasible_local_minimum"}
{"elapsed":2.0,"event":"minimum","cycle":1,"worker":1,"kind":"new","index":7,"merit":0.25,"min_status":"feasible_local_minimum"}
`
	out := runListGlobalLogCLI(t, log, "--format", "json")
	var doc struct {
		BestMerit float64 `json:"best_merit"`
		Minima    []struct {
			Index  int     `json:"index"`
			Merit  float64 `json:"merit"`
			Status string  `json:"status"`
		} `json:"minima"`
		Run     *struct{}         `json:"run"`
		Workers []json.RawMessage `json:"workers"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, out)
	}
	if len(doc.Minima) != 2 || doc.Minima[0].Merit != 0.25 || doc.Minima[0].Index != 0 {
		t.Fatalf("minima = %+v, want the merit-sorted 0.25 first", doc.Minima)
	}
	if doc.Minima[1].Merit != 0.5 || doc.Minima[1].Index != 1 {
		t.Errorf("minima[1] = %+v, want merit 0.5 at rank 1", doc.Minima[1])
	}
	if doc.BestMerit != 0.25 {
		t.Errorf("best_merit = %v, want 0.25", doc.BestMerit)
	}
	if doc.Run != nil {
		t.Error("run section must be absent without a done/global_complete event")
	}
}

func TestListEscapeFromLogCompleteOnlyFallback(t *testing.T) {
	// A log with only the final summary (no `minimum` events): the
	// merit-sorted minima array of global_complete is the fallback source.
	log := `{"elapsed":0.2,"event":"start","max_cycles":10,"workers":2}
{"elapsed":9.0,"event":"global_complete","workers":2,"cycles":10,"explorations":12,"minima_count":2,"best_merit":0.002,"minima":[{"index":0,"merit":0.002,"best":true},{"index":1,"merit":0.03,"best":false}]}
`
	out := runListGlobalLogCLI(t, log, "--format", "json")
	var doc struct {
		BestMerit float64 `json:"best_merit"`
		Minima    []struct {
			Index int     `json:"index"`
			Merit float64 `json:"merit"`
		} `json:"minima"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, out)
	}
	if len(doc.Minima) != 2 || doc.Minima[0].Merit != 0.002 || doc.Minima[1].Merit != 0.03 {
		t.Fatalf("minima = %+v, want the global_complete fallback list", doc.Minima)
	}
	if doc.BestMerit != 0.002 {
		t.Errorf("best_merit = %v, want 0.002", doc.BestMerit)
	}
}

func TestListEscapeFromLogCompactDropsFields(t *testing.T) {
	// A legacy compact capture from before the classification fields entered
	// the fixed key order (or one whose warnings took the plain-text path)
	// carries no min_status, and the worker_done flags are outside the fixed
	// key order, so the listing degrades gracefully instead of failing.
	log := `{"cycle":0,"e":"00:00","t":"10:00:00","event":"params","h":1.00000e-01,"w":5.00000e-01,"h_mult":2.00000e+00,"w_mult":1.30000e+00,"distance_threshold":1.00000e-01}
{"e":"00:00","t":"10:00:00","event":"start","max_cycles":1.00000e+01,"workers":4.00000e+00}
{"cycle":0,"e":"00:01","t":"10:00:01","event":"minimum","cycle":0,"worker":0,"index":0,"merit":1.23400e-03}
{"e":"00:02","t":"10:00:02","event":"worker_done","worker":0,"explored":2.00000e+00,"recorded":1.00000e+00}
`
	out := runListGlobalLogCLI(t, log, "--format", "json")
	var doc struct {
		Minima []struct {
			Index  int     `json:"index"`
			Merit  float64 `json:"merit"`
			Status string  `json:"status"`
		} `json:"minima"`
		Workers []struct {
			Worker   int    `json:"worker"`
			Status   string `json:"status"`
			Explored int    `json:"explored"`
		} `json:"workers"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, out)
	}
	if len(doc.Minima) != 1 || doc.Minima[0].Merit != 0.001234 {
		t.Fatalf("minima = %+v, want one entry at 0.001234", doc.Minima)
	}
	if doc.Minima[0].Status != "" {
		t.Errorf("status = %q, want empty (dropped by the compact stream)", doc.Minima[0].Status)
	}
	if len(doc.Workers) != 1 || doc.Workers[0].Explored != 2 {
		t.Fatalf("workers = %+v, want one worker with 2 explorations", doc.Workers)
	}
	if doc.Workers[0].Status != "completed" {
		t.Errorf("status = %q, want completed (no flags in the compact stream)", doc.Workers[0].Status)
	}
}

func TestEscapeLogTargetError(t *testing.T) {
	// A run log has no system definition, so a non-global target is rejected
	// rather than silently listing nothing.
	if err := globalLogTargetError(nil); err != nil {
		t.Errorf("bare invocation should default to global: %v", err)
	}
	if err := globalLogTargetError([]string{"global"}); err != nil {
		t.Errorf("global target should be accepted: %v", err)
	}
	for _, target := range []string{"surfaces", "all", "default", "focus"} {
		if err := globalLogTargetError([]string{target}); err == nil {
			t.Errorf("target %q should be rejected for a run log", target)
		}
	}
}

func TestListEscapeFromPipelineUnchanged(t *testing.T) {
	// The pipeline path keeps its shape: workers/run are absent, and the File
	// column is always shown.
	pipeline := `global_result:
  best_index: 0
  best_merit: 0.001234
  params:
    h_initial: 0.1
    w_initial: 0.5
    max_cycles: 10
    global_workers: 4
  minima:
    - index: 0
      merit: 0.001234
      status: feasible_local_minimum
      file: /tmp/esc/minima0.yaml
      features:
        - id: config1
          element_powers: [0.0184, -0.0092]
    - index: 1
      merit: 0.0021
      status: feasible_local_minimum
      file: /tmp/esc/minima3.yaml
      features:
        - id: config1
          element_powers: [0.0179, -0.0088]
`
	out := runListGlobalLogCLI(t, pipeline)
	text := string(out)
	for _, want := range []string{"Global Parameters:", "Global Result:", "Local Minima:", "Element Powers:", "minima0.yaml", "minima3.yaml"} {
		if !strings.Contains(text, want) {
			t.Errorf("pipeline listing missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Workers:") || strings.Contains(text, "Global Run:") {
		t.Errorf("pipeline listing must not show run-log-only sections:\n%s", text)
	}

	outY := runListGlobalLogCLI(t, pipeline, "--format", "json")
	var doc map[string]any
	if err := json.Unmarshal(outY, &doc); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, outY)
	}
	if _, ok := doc["workers"]; ok {
		t.Error("workers key must be absent for a pipeline document")
	}
	if _, ok := doc["run"]; ok {
		t.Error("run key must be absent for a pipeline document")
	}
}

// convertYAMLtoJSON re-encodes a YAML document as JSON for decoding with
// encoding/json in the tests.
func convertYAMLtoJSON(t *testing.T, data []byte) []byte {
	t.Helper()
	var v any
	if err := yaml.Unmarshal(data, &v); err != nil {
		t.Fatalf("yaml.Unmarshal: %v", err)
	}
	out, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	return out
}
