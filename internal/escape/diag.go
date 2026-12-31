package escape

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/onohiroki/rayweaver/internal/diag"
	"github.com/onohiroki/rayweaver/internal/dls"
)

// ValidationFailure is one failed feasibility gate reported by a detailed
// validator. The first failure determines the primary status/reason; the full
// list is emitted in the cycle diagnostics so every gate is visible at once.
type ValidationFailure struct {
	Kind         string  `json:"kind"`
	Config       string  `json:"config,omitempty"`
	Field        int     `json:"field,omitempty"`
	ID           string  `json:"id,omitempty"`
	Measure      string  `json:"measure,omitempty"`
	Surface      int     `json:"surface,omitempty"`
	BackSurface  int     `json:"back_surface,omitempty"`
	Ratio        float64 `json:"ratio,omitempty"`
	Threshold    float64 `json:"threshold,omitempty"`
	Valid        int     `json:"valid,omitempty"`
	Total        int     `json:"total,omitempty"`
	Value        float64 `json:"value,omitempty"`
	Error        float64 `json:"error,omitempty"`
	RelViolation float64 `json:"rel_violation,omitempty"`
	Message      string  `json:"message,omitempty"`
}

// ThroughputDetail is one config/field prescribed-pupil survival measurement.
type ThroughputDetail struct {
	Config    string  `json:"config,omitempty"`
	Field     int     `json:"field"`
	Valid     int     `json:"valid"`
	Total     int     `json:"total"`
	Ratio     float64 `json:"ratio"`
	Threshold float64 `json:"threshold,omitempty"`
	Pass      bool    `json:"pass"`
}

// ConstraintViolationDetail is one hard constraint rejected by the escape
// feasibility rule (unweighted error exceeds 1% of the natural scale).
type ConstraintViolationDetail struct {
	ID           string  `json:"id"`
	Config       string  `json:"config,omitempty"`
	Kind         string  `json:"kind,omitempty"`
	Measure      string  `json:"measure,omitempty"`
	Value        float64 `json:"value,omitempty"`
	Error        float64 `json:"error,omitempty"`
	RelViolation float64 `json:"rel_violation,omitempty"`
}

// ValidationReport is the detailed result of one feasibility validation.
// Status/Reason are the legacy classification; Failures/Throughput/
// ConstraintViolations are the diagnostic detail.
type ValidationReport struct {
	Status               MinStatus                   `json:"-"`
	Reason               InvalidReason               `json:"-"`
	Failures             []ValidationFailure         `json:"failures,omitempty"`
	Throughput           []ThroughputDetail          `json:"throughput,omitempty"`
	ConstraintViolations []ConstraintViolationDetail `json:"constraint_violations,omitempty"`
}

// PhaseSummary is one sub-solve's summary inside a cycle report.
type PhaseSummary struct {
	Phase         string        `json:"phase"`
	Status        string        `json:"status,omitempty"`
	DLSStatus     string        `json:"dls_status,omitempty"`
	Iterations    int           `json:"iterations,omitempty"`
	AcceptedSteps int           `json:"accepted_steps,omitempty"`
	RejectedSteps int           `json:"rejected_steps,omitempty"`
	BeforeMerit   float64       `json:"before_merit,omitempty"`
	AfterMerit    float64       `json:"after_merit,omitempty"`
	InnerBefore   float64       `json:"inner_before,omitempty"`
	InnerAfter    float64       `json:"inner_after,omitempty"`
	ElapsedMS     float64       `json:"elapsed_ms,omitempty"`
	Run           *dls.RunStats `json:"run,omitempty"`
}

// escapeCycleSummary carries the escape-specific geometry scalars of a cycle.
type escapeCycleSummary struct {
	Distance            float64 `json:"distance,omitempty"`
	Threshold           float64 `json:"threshold,omitempty"`
	NearestIndex        int     `json:"nearest_index"`
	NearestMerit        float64 `json:"nearest_merit,omitempty"`
	FingerprintDistance float64 `json:"fingerprint_distance,omitempty"`
	BumpH               float64 `json:"bump_h,omitempty"`
	BumpW               float64 `json:"bump_w,omitempty"`
	RestartAmplitude    float64 `json:"restart_amplitude,omitempty"`
	RepeatStreak        int     `json:"repeat_streak,omitempty"`
	Explored            int     `json:"explored,omitempty"`
	Recorded            int     `json:"recorded,omitempty"`
	MinimaTotal         int     `json:"minima_total,omitempty"`
}

// failureSignature condenses a validation report into a comparable signature
// so repeated failures of the same kind do not trigger a full detail snapshot
// on every cycle.
func failureSignature(report ValidationReport) string {
	var parts []string
	parts = append(parts, fmt.Sprintf("r=%d", int(report.Reason)))
	for _, f := range report.Failures {
		parts = append(parts, strings.Join([]string{"f", f.Kind, f.Config, fmt.Sprintf("%d", f.Field), f.ID}, ":"))
	}
	sort.Strings(parts[1:])
	return strings.Join(parts, "|")
}

// detailsForCycle decides whether this cycle should emit a full cycle_detail
// snapshot per the volume policy: first cycle of a worker, new/improved
// minima, failure-signature changes, a periodic heartbeat (~10 per worker
// campaign) and the worker's final cycle.
func (c *Cycle) detailsForCycle(cyc int, outcome string, report ValidationReport) bool {
	if outcome == "new" || outcome == "improved" {
		c.prevFailureSig = ""
		return true
	}
	if outcome != "infeasible" && outcome != "failed" && outcome != "evaluation_failure" &&
		report.Status == MinStatusFeasibleLocalMinimum {
		// A feasible cycle clears the previous failure signature so a later
		// infeasible outcome with an old signature still emits its detail.
		c.prevFailureSig = ""
	}
	sig := failureSignature(report)
	if (outcome == "infeasible" || outcome == "failed" || outcome == "evaluation_failure") && sig != c.prevFailureSig {
		c.prevFailureSig = sig
		return true
	}
	if cyc == 0 || cyc == c.maxCycles-1 {
		return true
	}
	heartbeat := (c.maxCycles + 9) / 10
	if heartbeat < 1 {
		heartbeat = 1
	}
	return cyc%heartbeat == 0
}

// cycleReportData bundles everything needed to emit cycle_report/cycle_detail.
type cycleReportData struct {
	cycle      int
	worker     int
	elapsedMS  float64
	outcome    string
	status     MinStatus
	reason     InvalidReason
	merit      float64
	bestMerit  float64
	phases     []PhaseSummary
	report     ValidationReport
	point      []float64
	escapeInfo *escapeCycleSummary
	psoInfo    map[string]any
}

// emitCycleDiagnostics writes the compact cycle_report (always) and the
// triggered cycle_detail snapshot (volume policy) to the progress stream.
func (c *Cycle) emitCycleDiagnostics(d cycleReportData) {
	if c.progress == nil || !c.progress.Enabled() || c.diagLevel == "" || c.diagLevel == "off" {
		return
	}
	detailKey := fmt.Sprintf("w%d-c%d", d.worker, d.cycle)
	emitDetail := c.detailsForCycle(d.cycle, d.outcome, d.report)
	if emitDetail && c.lastDetailCycle == d.cycle {
		emitDetail = false
	}
	if emitDetail {
		c.lastDetailCycle = d.cycle
	}

	worstRatio := 0.0
	worstField := -1
	hasField := false
	for _, t := range d.report.Throughput {
		if !hasField || t.Ratio < worstRatio {
			worstRatio = t.Ratio
			worstField = t.Field
			hasField = true
		}
	}

	root := map[string]any{
		"cycle":                d.cycle,
		"worker":               d.worker,
		"elapsed_ms":           d.elapsedMS,
		"outcome":              d.outcome,
		"min_status":           statusString(d.status),
		"invalid_reason":       reasonString(d.reason),
		"merit":                safeF(d.merit),
		"best_merit":           safeF(d.bestMerit),
		"phases":               d.phases,
		"violated_constraints": len(d.report.ConstraintViolations),
		"detail_emitted":       emitDetail,
	}
	if d.outcome == "failed" || d.outcome == "evaluation_failure" {
		delete(root, "min_status")
		if d.outcome == "failed" {
			delete(root, "invalid_reason")
		}
	}
	if hasField {
		root["worst_field_ratio"] = safeF(worstRatio)
		root["worst_field_id"] = worstField
	}
	if d.escapeInfo != nil {
		root["escape"] = d.escapeInfo
	}
	if d.psoInfo != nil {
		root["pso"] = d.psoInfo
	}
	if emitDetail {
		root["detail_key"] = detailKey
	}
	c.progress.Event("cycle_report", root)

	if !emitDetail {
		return
	}
	detail := map[string]any{
		"detail_key":     detailKey,
		"cycle":          d.cycle,
		"worker":         d.worker,
		"outcome":        d.outcome,
		"min_status":     statusString(d.status),
		"invalid_reason": reasonString(d.reason),
		"anchor":         "cycle_end",
		"merit":          safeF(d.merit),
		"best_merit":     safeF(d.bestMerit),
		"phases":         d.phases,
	}
	if len(d.report.Failures) > 0 || len(d.report.Throughput) > 0 || len(d.report.ConstraintViolations) > 0 {
		detail["validation"] = d.report
	}
	if ev, ok := c.cycleEvaluation(d.point); ok {
		detail["diagnostics"] = ev
	}
	c.progress.Event("cycle_detail", detail)
}

// cycleEvaluation asks the inner model for the cycle-end diagnostic snapshot
// (the Optimizer implements BuildCycleDiagnostics). Models without the
// capability simply produce a detail event with validation/phase data only.
func (c *Cycle) cycleEvaluation(x []float64) (diag.Evaluation, bool) {
	if len(x) == 0 {
		return diag.Evaluation{}, false
	}
	p, ok := c.wrapper.inner.(interface {
		BuildCycleDiagnostics(x []float64) diag.Evaluation
	})
	if !ok {
		return diag.Evaluation{}, false
	}
	return p.BuildCycleDiagnostics(x), true
}

// escapeSummaryFor builds the escape-specific scalars of a cycle report from
// the store and the worker's current state. It returns nil for an Explorer run
// (PSO), which places no escape bumps.
func (c *Cycle) escapeSummaryFor(x []float64, restartAmp float64, repeatStreak int) *escapeCycleSummary {
	if c.diagLevel == "" || c.diagLevel == "off" {
		return nil
	}
	if c.explorer != nil {
		return nil
	}
	info := &escapeCycleSummary{
		Threshold:        c.params.Dt,
		RestartAmplitude: restartAmp,
		RepeatStreak:     repeatStreak,
		Explored:         c.Explored(),
		Recorded:         c.Recorded(),
		MinimaTotal:      c.store.Len(),
		NearestIndex:     -1,
	}
	d, idx := c.store.FindNearest(x)
	if idx >= 0 {
		info.Distance = safeF(d)
		info.NearestIndex = idx
		if p, ok := c.store.PointAt(idx); ok {
			info.NearestMerit = safeF(p.Merit)
			info.BumpH = p.H
			info.BumpW = p.W
			if fp := c.store.FingerprintDistance(x, p); fp < 1e100 {
				info.FingerprintDistance = safeF(fp)
			}
		}
	}
	return info
}

// marshalReportJSON is used by tests to assert the report shape.
func marshalReportJSON(r ValidationReport) ([]byte, error) { return json.Marshal(r) }
