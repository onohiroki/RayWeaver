package escape

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync/atomic"
	"time"

	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/resource"
)

// Cycle runs the two-step escape optimisation loop for one worker:
//
//  1. DLS with escape functions active (pushes away from known minima)
//  2. DLS with escapes cleared (converges to the true local minimum)
//
// The true minimum is recorded or, if it matches a known one, that minimum's
// escape is strengthened (and its stored X/Merit replaced when the new point
// is better) and the restart offset grows so the next escape run starts
// farther from the trap.
// PhaseSetter is an optional interface that the DLS logger can implement to
// receive phase context updates before each sub-solve. This lets the logger
// tag DLS events (iter, final, etc.) with the current escape phase.
type PhaseSetter interface {
	SetPhase(phase string, cycle, worker int)
}

// BreakdownProvider is optionally implemented by the inner model (the Optimizer)
// to provide per-term merit decomposition at a given variable state. The escape
// cycle calls this after the clean DLS converges so the debug output shows
// which merit terms (fields, wavelengths) contribute most.
type BreakdownProvider interface {
	MeritBreakdown(x []float64) map[string]float64
}

type Cycle struct {
	wrapper    *Wrapper
	store      *Store
	params     Params
	maxCycles  int
	nextStart  func(cycle int) ([]float64, bool)
	maxFail    int
	seed       int64
	workerID   int
	progress   *Progress
	deadline   time.Time
	ctx        context.Context
	hardStop   <-chan struct{}
	validateFn func(x []float64, merit float64, inner dls.Model) (MinStatus, InvalidReason)
	// validateDetailedFn, when set, returns the full validation report
	// (identical primary status/reason plus failures/throughput/violations).
	validateDetailedFn func(x []float64, merit float64, inner dls.Model) ValidationReport
	diagLevel          string
	prevFailureSig     string
	lastDetailCycle    int
	explorer           Explorer
	debug              bool
	failures           int
	retiredA           atomic.Bool
	escapedA           atomic.Int64
	recordedA          atomic.Int64
	bestMeritA         atomic.Uint64 // math.Float64bits of the best recorded merit; 0 = none
	cycleA             atomic.Int64  // last cycle index this worker started
	// retire is closed by the resource guard to request a graceful stop at the
	// next cycle boundary. retireReason (when non-nil) is written by the guard
	// before the close and read at exit to label the worker_retired event.
	retire       <-chan struct{}
	retireReason *string
	dlsStop      <-chan struct{} // merged hard-stop+retire when mid_dls_stop
	stopped      bool
}

// NewCycle creates an escape cycle bound to a wrapper and shared store.
// progress may be nil to disable verbose reporting. A zero deadline disables
// the time budget (unlimited runtime); a nil context and a nil hardStop are
// ignored. validateFn is called after each clean DLS convergence to classify
// the point; nil treats every converged point as feasible. When debug is true,
// cycle events carry additional DLS diagnostics (iterations, before/after
// merit, escape count, nearest distance, failures). The wrapper's PhaseLog
// (when set) receives phase context updates before each sub-solve so the DLS
// logger can tag events with the current escape phase.
func NewCycle(wrapper *Wrapper, store *Store, params Params, maxCycles int, seed int64, progress *Progress, deadline time.Time, ctx context.Context, hardStop <-chan struct{}, validateFn func(x []float64, merit float64, inner dls.Model) (MinStatus, InvalidReason), explorer Explorer, debug bool) *Cycle {
	return &Cycle{
		wrapper:         wrapper,
		store:           store,
		params:          params,
		maxCycles:       maxCycles,
		maxFail:         3,
		seed:            seed,
		workerID:        int(seed),
		progress:        progress,
		deadline:        deadline,
		ctx:             ctx,
		hardStop:        hardStop,
		validateFn:      validateFn,
		explorer:        explorer,
		debug:           debug,
		lastDetailCycle: -1,
	}
}

// SetDetailedValidator installs a detailed validation callback. When set it
// supersedes validateFn for classification and supplies the diagnostic failure
// list, throughput table and constraint violations.
func (c *Cycle) SetDetailedValidator(fn func(x []float64, merit float64, inner dls.Model) ValidationReport) {
	c.validateDetailedFn = fn
}

// SetDiagnostics enables cycle-level diagnostics at the given level
// ("summary" or "full"; "" / "off" disables).
func (c *Cycle) SetDiagnostics(level string) {
	c.diagLevel = level
}

// validate runs the detailed validator when installed, else adapts the legacy
// callback, else accepts every point.
func (c *Cycle) validate(x []float64, merit float64) ValidationReport {
	if c.validateDetailedFn != nil {
		return c.validateDetailedFn(x, merit, c.wrapper.inner)
	}
	if c.validateFn != nil {
		st, r := c.validateFn(x, merit, c.wrapper.inner)
		return ValidationReport{Status: st, Reason: r}
	}
	return ValidationReport{Status: MinStatusFeasibleLocalMinimum, Reason: ReasonNone}
}

// phaseFromResult builds a phase summary from a dls.Result.
func phaseFromResult(phase, status string, res dls.Result, elapsed time.Duration) PhaseSummary {
	ps := PhaseSummary{
		Phase:         phase,
		Status:        status,
		DLSStatus:     res.Status,
		Iterations:    res.Iterations,
		AcceptedSteps: res.AcceptedSteps,
		BeforeMerit:   safeF(res.BeforeMerit),
		AfterMerit:    safeF(res.AfterMerit),
		ElapsedMS:     float64(elapsed.Microseconds()) / 1000.0,
	}
	if res.RunStats.AcceptedSteps > 0 || res.RunStats.RejectedSteps > 0 || res.RunStats.Evaluations > 0 || res.RunStats.SingularCount > 0 {
		rs := res.RunStats
		ps.AcceptedSteps = rs.AcceptedSteps
		ps.RejectedSteps = rs.RejectedSteps
		ps.Run = &rs
	}
	return ps
}

// Explored reports how many successful exploration steps this cycle performed.
func (c *Cycle) Explored() int { return int(c.escapedA.Load()) }

// Recorded reports how many distinct minima this cycle recorded.
func (c *Cycle) Recorded() int { return int(c.recordedA.Load()) }

// CycleCount reports the last cycle index this worker started.
func (c *Cycle) CycleCount() int { return int(c.cycleA.Load()) }

// BestMerit reports the best (lowest) merit this worker has recorded, or +Inf
// when it has recorded none. It is read by the resource guard for worker
// selection, so it is updated atomically on every record.
func (c *Cycle) BestMerit() float64 {
	bits := c.bestMeritA.Load()
	if bits == 0 {
		return math.Inf(1)
	}
	return math.Float64frombits(bits)
}

// SetRetire installs the resource guard's graceful-stop signal: once ch is
// closed the cycle finishes the current cycle, records its result and returns.
// reason (may be nil) is read when the worker_retired event is emitted. When
// midDLS is true the running DLS solve is additionally aborted (the shared
// hard-stop and ch are merged into one stop channel) instead of waiting for the
// cycle boundary.
// SetNextStart installs the multi-start hook: at the top of every cycle after
// the first, a non-nil point replaces the cycle's carry-over start.
func (c *Cycle) SetNextStart(fn func(cycle int) ([]float64, bool)) {
	c.nextStart = fn
}

func (c *Cycle) SetRetire(ch <-chan struct{}, reason *string, midDLS bool) {
	c.retire = ch
	c.retireReason = reason
	if midDLS && ch != nil {
		merged := make(chan struct{})
		go func() {
			select {
			case <-ch:
			case <-c.hardStop: // nil blocks forever, leaving ch as the only trigger
			}
			close(merged)
		}()
		c.dlsStop = merged
	}
}

// stopCh returns the channel the DLS solve listens on (the merged stop channel
// when mid_dls_stop is enabled, else the shared hard-stop).
func (c *Cycle) stopCh() <-chan struct{} {
	if c.dlsStop != nil {
		return c.dlsStop
	}
	return c.hardStop
}

// noteRecorded increments the recorded-minimum counter and keeps the best-merit
// high-water mark, atomically so the guard can read them concurrently.
func (c *Cycle) noteRecorded(merit float64) {
	c.recordedA.Add(1)
	for {
		cur := c.bestMeritA.Load()
		if cur != 0 && math.Float64frombits(cur) <= merit {
			return
		}
		if c.bestMeritA.CompareAndSwap(cur, math.Float64bits(merit)) {
			return
		}
	}
}

// retireRequested reports whether the guard asked this worker to stop.
func (c *Cycle) retireRequested() bool {
	if c.retire == nil {
		return false
	}
	select {
	case <-c.retire:
		return true
	default:
		return false
	}
}

// retireReasonValue returns the guard-supplied reason (empty when unset).
func (c *Cycle) retireReasonValue() string {
	if c.retireReason == nil {
		return ""
	}
	return *c.retireReason
}

// StoppedByTime reports whether the cycle was cut short by the time budget
// (not by an external interrupt or a hard stop).
func (c *Cycle) StoppedByTime() bool { return c.stopped && !c.ctxDone() && !hardStopped(c.hardStop) }

// Interrupted reports whether the shared context was cancelled or the hard
// stop fired while the cycle ran (SIGINT/SIGTERM handled at the command layer).
func (c *Cycle) Interrupted() bool { return c.ctxDone() || hardStopped(c.hardStop) }

// setPhase updates the phase context on the DLS logger (when debug is active).
func (c *Cycle) setPhase(phase string, cyc int) {
	if c.debug {
		c.wrapper.SetPhaseCtx(phase, cyc, c.workerID)
	}
}

// ctxDone reports whether the shared stop context has been cancelled.
func (c *Cycle) ctxDone() bool {
	if c.ctx == nil {
		return false
	}
	select {
	case <-c.ctx.Done():
		return true
	default:
		return false
	}
}

// hardStopped reports whether the mid-solve interrupt channel has been closed.
func hardStopped(hardStop <-chan struct{}) bool {
	if hardStop == nil {
		return false
	}
	select {
	case <-hardStop:
		return true
	default:
		return false
	}
}

// timeUp reports whether the shared wall-clock budget has been exhausted or
// the shared stop context has been cancelled.
func (c *Cycle) timeUp() bool {
	return (!c.deadline.IsZero() && time.Now().After(c.deadline)) || c.ctxDone()
}

func isConverged(status string) bool {
	return strings.HasPrefix(status, "converged")
}

// hullRescuer is the optional capability an inner dls.Model implements to
// repair a point whose glass lies outside the real-glass convex hull (the
// Optimizer's RescueGlassHull). Structural typing keeps the escape package
// decoupled from the concrete model.
type hullRescuer interface {
	RescueGlassHull(x []float64) ([]float64, bool)
}

// acceptable reports whether the DLS run reached a usable stopping point: it
// converged, or ran out of iterations while producing a finite, sane merit.
// A truly broken solve (all rays missing, degenerate evaluation) shows up as
// an absurdly large merit and is rejected.
func (c *Cycle) acceptable(status string, x []float64) bool {
	if !(isConverged(status) || status == "max_iterations") {
		return false
	}
	m := c.wrapper.InnerMerit(x)
	return !math.IsNaN(m) && !math.IsInf(m, 0) && m < 1e12
}

// extractX pulls the final (After) variable vector out of a DLS result.
func extractX(r dls.Result) []float64 {
	x := make([]float64, len(r.Variables))
	for i, vs := range r.Variables {
		x[i] = vs.After
	}
	return x
}

// perturb applies a deterministic perturbation of ±amplitude of the variable
// range, derived from the seed and a counter, so each worker explores a
// distinct neighbourhood while remaining reproducible.
func (c *Cycle) perturb(x []float64, counter int, amplitude float64) []float64 {
	out := make([]float64, len(x))
	copy(out, x)
	for j, vi := range c.wrapper.inner.Variables() {
		scale := vi.Max - vi.Min
		if scale <= 0 {
			scale = 1.0
		}
		r := float64((c.seed+int64(counter)+1)*(int64(j)+1)%97) / 97.0
		out[j] += (r - 0.5) * 2 * amplitude * scale
		// Clamp to the variable bounds.
		if out[j] < vi.Min {
			out[j] = vi.Min
		} else if out[j] > vi.Max {
			out[j] = vi.Max
		}
	}
	return out
}

// restartPerturb is the normalised-amplitude nudge applied to the starting
// point of the next escape DLS. Starting exactly on a recorded minimum gives a
// zero gradient (the escape bump is flat there), so a small offset is needed
// for the escape to exert a push.
const restartPerturb = 0.1

// debugCycleFields returns additional diagnostic fields for a cycle event when
// debug mode is active. Returns nil when debug is off (zero allocation on the
// hot path).
func (c *Cycle) debugCycleFields(x []float64, res dls.Result, phase string) map[string]any {
	if !c.debug {
		return nil
	}
	fields := map[string]any{
		"dls_iterations": res.Iterations,
		"before_merit":   safeF(res.BeforeMerit),
		"after_merit":    safeF(res.AfterMerit),
		"escape_count":   len(c.store.All()),
		"failures":       c.failures,
	}
	if len(x) > 0 {
		d, nearest := c.store.FindNearest(x)
		if nearest >= 0 {
			fields["nearest_distance"] = safeF(d)
			fields["nearest_index"] = nearest
			fields["nearest_merit"] = safeF(c.store.points[nearest].Merit)
			fields["nearest_h"] = safeF(c.store.points[nearest].H)
			fields["nearest_w"] = safeF(c.store.points[nearest].W)
		}
		if fp := c.store.fingerprint; fp != nil && c.params.DtFp > 0 && nearest >= 0 {
			fpDist := c.store.FingerprintDistance(x, c.store.points[nearest])
			if fpDist > 0 && fpDist < 1e10 {
				fields["fingerprint_distance"] = safeF(fpDist)
			}
		}
		// Per-term merit breakdown for clean phases: shows which fields/terms
		// contribute most to the total merit after the clean DLS converges.
		if phase == "clean_dls" || phase == "clean_dls_retry" {
			if bp, ok := c.wrapper.inner.(BreakdownProvider); ok {
				fields["breakdown"] = bp.MeritBreakdown(x)
			}
		}
	}
	return fields
}

// safeF sanitises NaN/Inf to 0 for JSON serialisation.
func safeF(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

// enrich merges extra fields into the base map (in-place). nil extra is a no-op.
func enrich(base, extra map[string]any) {
	for k, v := range extra {
		base[k] = v
	}
}

// escapesFor returns the escape points the exploration phase must see: the DLS
// path pushes away from every point the store has recorded, while an
// explorer-driven run (PSO) sees none at all — that is what makes it a plain
// multi-start search rather than an escape-function one.
func (c *Cycle) escapesFor() []Point {
	if c.explorer != nil {
		return nil
	}
	return c.store.All()
}

// Run performs the escape loop starting from x0. It returns the final point
// (the last converged minimum) and its unescaped merit.
func (c *Cycle) Run(x0 []float64) ([]float64, float64) {
	currentX := make([]float64, len(x0))
	copy(currentX, x0)
	bestX := make([]float64, len(x0))
	copy(bestX, x0)
	bestMerit := math.Inf(1) // first cycle always beats +Inf; avoids stale cross-phase merit

	c.failures = 0
	repeatStreak := 0
	restartAmp := restartPerturb
	for cyc := 0; cyc < c.maxCycles; cyc++ {
		if c.timeUp() {
			event := "timeout"
			if c.ctxDone() {
				event = "interrupted"
			}
			c.progress.Event(event, map[string]any{
				"worker":     c.workerID,
				"cycle":      cyc,
				"max_cycles": c.maxCycles,
			})
			c.stopped = true
			break
		}
		// Resource guard graceful stop: finish at this cycle boundary (the
		// previous cycle's result is already recorded) and report the reason
		// plus the resource metrics that triggered it.
		// A multi-start run hands the worker a fresh start at a cycle boundary:
		// the previous cycle's best is already recorded, so the next one can
		// spend its budget on a different seed.
		if c.nextStart != nil && cyc > 0 {
			if x, ok := c.nextStart(cyc); ok && len(x) == len(currentX) {
				copy(currentX, x)
			}
		}
		if c.retireRequested() {
			c.retiredA.Store(true)
			c.progress.Event("worker_retired", map[string]any{
				"worker":     c.workerID,
				"reason":     c.retireReasonValue(),
				"cycle":      cyc,
				"explored":   c.Explored(),
				"recorded":   c.Recorded(),
				"best_merit": c.BestMerit(),
				"metrics":    resourceMetrics(),
			})
			break
		}
		// Per-cycle diagnostics tracking. The closures capture the variables of
		// this cycle iteration; emitting happens on each exit path.
		cycleStart := time.Now()
		var diagPhases []PhaseSummary
		var diagReport ValidationReport
		var diagPSO map[string]any
		emitDiag := func(outcome string, status MinStatus, reason InvalidReason, merit float64, point []float64, esc *escapeCycleSummary) {
			c.emitCycleDiagnostics(cycleReportData{
				cycle:      cyc,
				worker:     c.workerID,
				elapsedMS:  float64(time.Since(cycleStart).Microseconds()) / 1000.0,
				outcome:    outcome,
				status:     status,
				reason:     reason,
				merit:      merit,
				bestMerit:  c.BestMerit(),
				phases:     diagPhases,
				report:     diagReport,
				point:      point,
				escapeInfo: esc,
				psoInfo:    diagPSO,
			})
		}
		// Step 1: exploration. The DLS escape path pushes away from every
		// recorded minimum; a run driven by a pluggable explorer (PSO) carries
		// no escape points at all and searches the plain merit landscape, while
		// the store keeps growing and drives the new/repeat classification, the
		// restart widening and the output.
		c.wrapper.SetEscapes(c.escapesFor())
		c.wrapper.SetStartX(currentX)
		c.wrapper.SetPhase(PhaseEscape)
		c.wrapper.SetStop(c.stopCh())
		phaseName := "escape_dls"
		var escRes dls.Result
		phaseStart := time.Now()
		if c.explorer != nil {
			phaseName = "pso"
			c.setPhase("pso", cyc)
			escRes = c.explorer.Explore(c.wrapper, currentX)
		} else {
			c.setPhase("escape_dls", cyc)
			c.wrapper.ensurePhaseWeights() // install phase weights before beforeMerit
			escRes = dls.Solve(c.wrapper)
		}
		phaseDur := time.Since(phaseStart)
		if sp, ok := c.explorer.(interface{ LastSummary() map[string]any }); ok {
			diagPSO = sp.LastSummary()
		}
		escapedX := extractX(escRes)
		if escRes.Status == dls.StatusInterrupted {
			diagPhases = append(diagPhases, phaseFromResult(phaseName, "interrupted", escRes, phaseDur))
			c.recordInterrupted(escRes, cyc, phaseName)
			c.stopped = true
			break
		}
		if !c.acceptable(escRes.Status, escapedX) {
			diagPhases = append(diagPhases, phaseFromResult(phaseName, "rejected", escRes, phaseDur))
			c.failures++
			fields := map[string]any{
				"cycle":      cyc,
				"worker":     c.workerID,
				"phase":      phaseName,
				"status":     "rejected",
				"dls_status": escRes.Status,
			}
			enrich(fields, c.debugCycleFields(escapedX, escRes, phaseName))
			c.progress.Event("cycle", fields)
			emitDiag("failed", MinStatusInfeasibleBasin, ReasonNone, escRes.AfterMerit, escapedX, c.escapeSummaryFor(escapedX, restartAmp, repeatStreak))
			if c.failures >= c.maxFail {
				break
			}
			currentX = c.perturb(currentX, cyc, restartAmp)
			continue
		}
		diagPhases = append(diagPhases, phaseFromResult(phaseName, "accepted", escRes, phaseDur))
		escapeMerit := c.wrapper.InnerMerit(escapedX)
		diagPhases[len(diagPhases)-1].InnerAfter = safeF(escapeMerit)
		fields := map[string]any{
			"cycle":      cyc,
			"worker":     c.workerID,
			"phase":      phaseName,
			"status":     "accepted",
			"dls_status": escRes.Status,
			"merit":      escapeMerit,
		}
		enrich(fields, c.debugCycleFields(escapedX, escRes, phaseName))
		c.progress.Event("cycle", fields)

		// Step 1.5 (optional): power-preserving glass phase. Lock every variable
		// except the glass dispersions (via the inner glassPhaseable), switch to
		// the colour-only merit, and hold the element powers fixed, so the glass
		// is rebalanced while the layout stays put. This runs between the escape
		// (layout exploration) and the clean DLS (full refinement). The result
		// feeds the clean DLS start; the clean solution is what the store
		// records, so the escape distance/store stay in the full variable-space
		// dimension regardless of the phase's reduced active set.
		cleanStart := escapedX
		if c.wrapper.GlassPhaseEnabled() {
			c.wrapper.SetEscapes(nil)
			c.wrapper.SetStartX(escapedX)
			c.wrapper.SetPhase(PhaseGlassSolve)
			c.wrapper.SetStop(c.stopCh())
			c.setPhase("glass_dls", cyc)
			c.wrapper.ensurePhaseWeights() // install phase weights before beforeMerit
			glassStart := time.Now()
			glassRes := dls.Solve(c.wrapper)
			glassDur := time.Since(glassStart)
			glassX := extractX(glassRes)
			if glassRes.Status == dls.StatusInterrupted {
				diagPhases = append(diagPhases, phaseFromResult("glass_dls", "interrupted", glassRes, glassDur))
				c.recordInterrupted(glassRes, cyc, "glass_dls")
				c.stopped = true
				break
			}
			// The colour (glass) merits must be read while the glass phase is
			// still active: leaving it swaps the merit back to the ordinary one.
			startGlass := c.wrapper.InnerMerit(escapedX) // colour merit at the phase entry
			endGlass := glassRes.AfterMerit
			// Leave the glass phase *before* judging it. The acceptance test has
			// to run on the solve-off lens the clean phase will actually inherit,
			// not on the solve-on materialisation the glass phase optimised (which
			// carries the power solve's curvature overwrite, so its merit says
			// nothing about the document that gets delivered).
			c.wrapper.SetPhase(PhaseClean)

			if c.acceptable(glassRes.Status, glassX) {
				// Carry the power-preserving solve's curvature compensation into
				// the variable vector: without it the solve-off clean start would
				// drop the compensation and the element powers would jump by the
				// nd-induced d-line drift the glass phase introduced.
				settled := c.wrapper.SettlePowerSolve(glassX)
				// Reject the glass phase if it regressed the layout merit or
				// failed to improve the colour merit. Both layout merits are the
				// ordinary (solve-off) merit of the lens the clean DLS will start
				// from, under one set of clean-phase weights, so the comparison is
				// an apples-to-apples read of what the clean phase inherits.
				c.wrapper.SetStartX(escapedX)
				c.wrapper.ensurePhaseWeights()
				startMain := c.wrapper.InnerMerit(escapedX)
				endMain := c.wrapper.InnerMerit(settled)
				mainOK := endMain <= startMain*1.5 || startMain < 1e-10
				glassImproved := endGlass < startGlass*0.99 || startGlass < 1e-10
				if mainOK && glassImproved {
					cleanStart = settled
					gs := phaseFromResult("glass_dls", "accepted", glassRes, glassDur)
					gs.InnerBefore = safeF(startMain)
					gs.InnerAfter = safeF(endMain)
					diagPhases = append(diagPhases, gs)
					fields := map[string]any{
						"cycle":        cyc,
						"worker":       c.workerID,
						"phase":        "glass_dls",
						"status":       "accepted",
						"dls_status":   glassRes.Status,
						"merit":        endMain,
						"main_before":  startMain,
						"main_after":   endMain,
						"glass_before": startGlass,
						"glass_after":  endGlass,
					}
					enrich(fields, c.debugCycleFields(settled, glassRes, "glass_dls"))
					c.progress.Event("cycle", fields)
				} else {
					gs := phaseFromResult("glass_dls", "rejected", glassRes, glassDur)
					gs.InnerBefore = safeF(startMain)
					gs.InnerAfter = safeF(endMain)
					diagPhases = append(diagPhases, gs)
					fields := map[string]any{
						"cycle":      cyc,
						"worker":     c.workerID,
						"phase":      "glass_dls",
						"status":     "rejected",
						"dls_status": glassRes.Status,
						"reason":     fmt.Sprintf("mainMerit %.1f→%.1f (x%.2f) glassMerit %.4f→%.4f", startMain, endMain, endMain/startMain, startGlass, endGlass),
					}
					// Rejected: the settled vector was not used, so the debug
					// dump shows the raw glass result the phase produced.
					enrich(fields, c.debugCycleFields(glassX, glassRes, "glass_dls"))
					c.progress.Event("cycle", fields)
				}
			} else {
				diagPhases = append(diagPhases, phaseFromResult("glass_dls", "rejected", glassRes, glassDur))
				fields := map[string]any{
					"cycle":      cyc,
					"worker":     c.workerID,
					"phase":      "glass_dls",
					"status":     "rejected",
					"dls_status": glassRes.Status,
				}
				enrich(fields, c.debugCycleFields(nil, glassRes, "glass_dls"))
				c.progress.Event("cycle", fields)
			}
		}

		// Step 2: clean DLS. Remove escapes and converge to the true minimum.
		c.wrapper.SetEscapes(nil)
		cleanStartCopy := make([]float64, len(cleanStart))
		copy(cleanStartCopy, cleanStart)
		c.wrapper.SetStartX(cleanStartCopy)
		// The glass phase was already left above when one ran; this is a no-op
		// then and the phase switch (escape → clean) for the no-glass-phase case.
		c.wrapper.SetPhase(PhaseClean)
		c.wrapper.SetStop(c.stopCh())
		c.setPhase("clean_dls", cyc)
		c.wrapper.ensurePhaseWeights() // install phase weights before beforeMerit

		// With CleanDLS disabled the cycle records cleanStart unchanged (the
		// exploration result, or the glass-phase output when one ran) and runs
		// neither the clean solve nor the post-glass retry. The clean phase and
		// its weights are still selected above, so the recorded merit and the
		// validation below read the same weighted lens a real clean solve would
		// have produced. A copy keeps the recorded point independent of the
		// vectors the store already holds.
		trueX := append([]float64(nil), cleanStart...)
		// cleanRes is only assigned when a clean solve runs; its Status is the
		// empty string when the phase was skipped, which is the signal for
		// "the exploration point was recorded as-is" in the events below.
		var cleanRes dls.Result
		if c.params.CleanDLS {
			cleanStartT := time.Now()
			cleanRes = dls.Solve(c.wrapper)
			cleanDur := time.Since(cleanStartT)
			trueX = extractX(cleanRes)
			if cleanRes.Status == dls.StatusInterrupted {
				diagPhases = append(diagPhases, phaseFromResult("clean_dls", "interrupted", cleanRes, cleanDur))
				c.recordInterrupted(cleanRes, cyc, "clean_dls")
				c.stopped = true
				break
			}
			if !c.acceptable(cleanRes.Status, trueX) {
				diagPhases = append(diagPhases, phaseFromResult("clean_dls", "rejected", cleanRes, cleanDur))
				c.failures++
				fields := map[string]any{
					"cycle":      cyc,
					"worker":     c.workerID,
					"phase":      "clean_dls",
					"status":     "rejected",
					"dls_status": cleanRes.Status,
				}
				enrich(fields, c.debugCycleFields(trueX, cleanRes, "clean_dls"))
				c.progress.Event("cycle", fields)
				emitDiag("failed", MinStatusInfeasibleBasin, ReasonNone, cleanRes.AfterMerit, trueX, c.escapeSummaryFor(trueX, restartAmp, repeatStreak))
				if c.failures >= c.maxFail {
					break
				}
				currentX = c.perturb(cleanStart, cyc, restartAmp)
				continue
			}
			diagPhases = append(diagPhases, phaseFromResult("clean_dls", "accepted", cleanRes, cleanDur))
			cleanInner := c.wrapper.InnerMerit(trueX)
			diagPhases[len(diagPhases)-1].InnerAfter = safeF(cleanInner)
			fields = map[string]any{
				"cycle":      cyc,
				"worker":     c.workerID,
				"phase":      "clean_dls",
				"status":     "accepted",
				"dls_status": cleanRes.Status,
				"merit":      cleanInner,
			}
			enrich(fields, c.debugCycleFields(trueX, cleanRes, "clean_dls"))
			c.progress.Event("cycle", fields)

			// Post-glass retry: if clean DLS regressed vs the post-escape start,
			// retry clean from escapedX (glass result discarded).  Both merits
			// are evaluated under the current (PhaseClean / local) weights so
			// the comparison is meaningful and consistent.
			cleanMerit := c.wrapper.InnerMerit(trueX)
			escapeMeritLocal := c.wrapper.InnerMerit(escapedX) // same local weights as cleanMerit
			if cleanMerit > escapeMeritLocal {
				retryFields := map[string]any{
					"cycle":        cyc,
					"worker":       c.workerID,
					"phase":        "clean_dls",
					"status":       "retry",
					"escape_merit": escapeMeritLocal,
					"clean_merit":  cleanMerit,
				}
				enrich(retryFields, c.debugCycleFields(trueX, cleanRes, "clean_dls"))
				c.progress.Event("cycle", retryFields)
				c.wrapper.SetEscapes(nil)
				retryCopy := make([]float64, len(escapedX))
				copy(retryCopy, escapedX)
				c.wrapper.SetStartX(retryCopy)
				c.wrapper.SetPhase(PhaseClean)
				c.wrapper.SetStop(c.stopCh())
				c.setPhase("clean_dls_retry", cyc)
				c.wrapper.ensurePhaseWeights() // install phase weights before beforeMerit
				retryStart := time.Now()
				retryRes := dls.Solve(c.wrapper)
				retryDur := time.Since(retryStart)
				retryX := extractX(retryRes)
				if retryRes.Status == dls.StatusInterrupted {
					diagPhases = append(diagPhases, phaseFromResult("clean_dls_retry", "interrupted", retryRes, retryDur))
					c.recordInterrupted(retryRes, cyc, "clean_dls_retry")
					c.stopped = true
					break
				}
				if c.acceptable(retryRes.Status, retryX) {
					retryMerit := c.wrapper.InnerMerit(retryX)
					if retryMerit < cleanMerit {
						trueX = retryX
						rp := phaseFromResult("clean_dls_retry", "accepted", retryRes, retryDur)
						rp.InnerAfter = safeF(retryMerit)
						diagPhases = append(diagPhases, rp)
						retryAcceptedFields := map[string]any{
							"cycle":      cyc,
							"worker":     c.workerID,
							"phase":      "clean_dls_retry",
							"status":     "accepted",
							"dls_status": retryRes.Status,
							"merit":      retryMerit,
						}
						enrich(retryAcceptedFields, c.debugCycleFields(retryX, retryRes, "clean_dls_retry"))
						c.progress.Event("cycle", retryAcceptedFields)
					} else {
						rp := phaseFromResult("clean_dls_retry", "no_improvement", retryRes, retryDur)
						rp.InnerAfter = safeF(retryMerit)
						diagPhases = append(diagPhases, rp)
						c.progress.Event("cycle", map[string]any{
							"cycle":  cyc,
							"worker": c.workerID,
							"phase":  "clean_dls_retry",
							"status": "no_improvement",
							"merit":  retryMerit,
						})
					}
				} else {
					diagPhases = append(diagPhases, phaseFromResult("clean_dls_retry", "rejected", retryRes, retryDur))
					retryRejectedFields := map[string]any{
						"cycle":      cyc,
						"worker":     c.workerID,
						"phase":      "clean_dls_retry",
						"status":     "rejected",
						"dls_status": retryRes.Status,
					}
					enrich(retryRejectedFields, c.debugCycleFields(retryX, retryRes, "clean_dls_retry"))
					c.progress.Event("cycle", retryRejectedFields)
				}
			}
		} else {
			skippedMerit := c.wrapper.InnerMerit(trueX)
			diagPhases = append(diagPhases, PhaseSummary{
				Phase:      "clean_dls",
				Status:     "skipped",
				InnerAfter: safeF(skippedMerit),
				AfterMerit: safeF(skippedMerit),
			})
			c.progress.Event("cycle", map[string]any{
				"cycle":  cyc,
				"worker": c.workerID,
				"phase":  "clean_dls",
				"status": "skipped",
				"merit":  skippedMerit,
			})
		}

		c.failures = 0
		c.escapedA.Add(1)

		trueMerit := c.wrapper.InnerMerit(trueX)

		// Validate the converged point: classify as feasible, infeasible, or
		// evaluation failure. When validateFn is nil, every point is feasible.
		status := MinStatusFeasibleLocalMinimum
		invalidReason := ReasonNone
		diagReport = c.validate(trueX, trueMerit)
		status, invalidReason = diagReport.Status, diagReport.Reason

		// Evaluation failures are not recorded (no escape bump placed).
		if status == MinStatusEvaluationFailure {
			// The clean solve is what the phase label normally refers to; with
			// it skipped the event must not claim an accepted clean solve.
			cleanStatus := "accepted"
			if cleanRes.Status == "" {
				cleanStatus = "skipped"
			}
			ef := map[string]any{
				"cycle":      cyc,
				"worker":     c.workerID,
				"phase":      "clean_dls",
				"status":     cleanStatus,
				"merit":      trueMerit,
				"min_status": "evaluation_failure",
			}
			// Present only when a clean solve actually produced the point; with
			// the phase skipped the exploration result is recorded as-is and
			// carries no DLS status of its own.
			if cleanRes.Status != "" {
				ef["dls_status"] = cleanRes.Status
			}
			c.progress.Event("cycle", ef)
			emitDiag("evaluation_failure", status, invalidReason, trueMerit, trueX, c.escapeSummaryFor(trueX, restartAmp, repeatStreak))
			currentX = c.perturb(trueX, cyc, restartAmp)
			continue
		}

		// Glass-hull rescue: project the offending nd/vd pairs back onto the
		// real-glass hull (inner model's RescueGlassHull capability) and
		// re-run a short clean DLS from there. A result that passes
		// validation replaces the point and is recorded as a feasible
		// minimum, so the cycle produces a solution instead of an infeasible
		// basin; otherwise the original classification (and its escape bump)
		// is kept. Skipped when the run is stopping or out of time, and with
		// the clean phase itself disabled — the rescue *is* a clean DLS.
		if status == MinStatusInfeasibleBasin && invalidReason == ReasonGlassHullViolation &&
			c.params.CleanDLS && c.params.HullRescue && !c.timeUp() && !hardStopped(c.hardStop) {
			if rs, isRescuer := c.wrapper.inner.(hullRescuer); isRescuer {
				if projected, ok := rs.RescueGlassHull(trueX); ok {
					c.wrapper.SetEscapes(nil)
					rescueStart := make([]float64, len(projected))
					copy(rescueStart, projected)
					c.wrapper.SetStartX(rescueStart)
					c.wrapper.SetPhase(PhaseClean) // full hull weight for the re-solve
					c.wrapper.SetRescueMode(true)
					c.wrapper.SetStop(c.stopCh())
					c.setPhase("hull_rescue", cyc)
					c.wrapper.ensurePhaseWeights() // install phase weights before beforeMerit
					rescueStartT := time.Now()
					rescueRes := dls.Solve(c.wrapper)
					rescueDur := time.Since(rescueStartT)
					c.wrapper.SetRescueMode(false)
					rescueX := extractX(rescueRes)
					if rescueRes.Status == dls.StatusInterrupted {
						diagPhases = append(diagPhases, phaseFromResult("hull_rescue", "interrupted", rescueRes, rescueDur))
						c.recordInterrupted(rescueRes, cyc, "hull_rescue")
						c.stopped = true
						break
					}
					fields := map[string]any{
						"cycle":      cyc,
						"worker":     c.workerID,
						"phase":      "hull_rescue",
						"dls_status": rescueRes.Status,
					}
					rescuePhase := phaseFromResult("hull_rescue", "rejected", rescueRes, rescueDur)
					if c.acceptable(rescueRes.Status, rescueX) {
						rescueMerit := c.wrapper.InnerMerit(rescueX)
						rescueReport := c.validate(rescueX, rescueMerit)
						rst, rreason := rescueReport.Status, rescueReport.Reason
						rescuePhase.InnerAfter = safeF(rescueMerit)
						if rst == MinStatusFeasibleLocalMinimum {
							trueX = rescueX
							trueMerit = rescueMerit
							status = rst
							invalidReason = rreason
							diagReport = rescueReport
							rescuePhase.Status = "accepted"
							fields["status"] = "accepted"
							fields["merit"] = rescueMerit
						} else {
							fields["status"] = "rejected"
							fields["min_status"] = statusString(rst)
							fields["invalid_reason"] = reasonString(rreason)
						}
					} else {
						fields["status"] = "rejected"
					}
					diagPhases = append(diagPhases, rescuePhase)
					c.progress.Event("cycle", fields)
				}
			}
		}

		// Record decides insert/strengthen/replace under one lock, so two
		// workers cannot both insert a near-identical minimum or lose an
		// improvement (the old IsNew/Add/Replace sequence was arrival-ordered).
		idx, kind, improved := c.store.Record(Point{X: trueX, Merit: trueMerit, Status: status, InvalidReason: invalidReason})
		if kind == "new" {
			c.noteRecorded(trueMerit)
			c.progress.Event("minimum", map[string]any{
				"cycle":          cyc,
				"worker":         c.workerID,
				"kind":           "new",
				"index":          idx,
				"merit":          trueMerit,
				"min_status":     statusString(status),
				"invalid_reason": reasonString(invalidReason),
			})
			repeatStreak = 0
			restartAmp = restartPerturb
		} else {
			kindName := "repeat"
			if improved {
				kindName = "improved"
			}
			c.progress.Event("minimum", map[string]any{
				"cycle":          cyc,
				"worker":         c.workerID,
				"kind":           kindName,
				"index":          idx,
				"merit":          trueMerit,
				"min_status":     statusString(status),
				"invalid_reason": reasonString(invalidReason),
			})
			// Repeatedly returning to the same minimum: the bump was
			// strengthened inside Record; push the next restart farther out so
			// the escape DLS starts on a steeper part of the bump.
			repeatStreak++
			if repeatStreak > 1 {
				restartAmp *= 2
				if restartAmp > 0.5 {
					restartAmp = 0.5
				}
			}
		}

		if trueMerit < bestMerit {
			bestMerit = trueMerit
			copy(bestX, trueX)
		}

		outcome := "repeat"
		if status == MinStatusInfeasibleBasin {
			outcome = "infeasible"
		} else if kind == "new" || kind == "improved" {
			outcome = kind
		}
		emitDiag(outcome, status, invalidReason, trueMerit, trueX, c.escapeSummaryFor(trueX, restartAmp, repeatStreak))

		// Nudge away from the freshly recorded minimum: the escape bump is
		// flat at its own centre, so restarting exactly there would stall.
		currentX = c.perturb(trueX, cyc, restartAmp)
	}

	return bestX, bestMerit
}

// recordInterrupted records the best point found so far by a DLS solve that
// was aborted mid-iteration by the hard stop. The point is a partial solution,
// not a converged local minimum, but preserving it means an interrupted run
// never loses its best work. A solve stopped before completing any iteration
// (or yielding a finite merit) has nothing worth keeping and is skipped.
func (c *Cycle) recordInterrupted(res dls.Result, cyc int, phase string) {
	if res.Iterations <= 0 {
		c.progress.Event("cycle", map[string]any{
			"cycle":      cyc,
			"worker":     c.workerID,
			"phase":      phase,
			"status":     "interrupted",
			"dls_status": res.Status,
		})
		return
	}
	x := extractX(res)
	m := c.wrapper.InnerMerit(x)
	if math.IsNaN(m) || math.IsInf(m, 0) || m >= 1e12 {
		return
	}
	c.progress.Event("cycle", map[string]any{
		"cycle":      cyc,
		"worker":     c.workerID,
		"phase":      phase,
		"status":     "interrupted",
		"dls_status": res.Status,
		"merit":      m,
	})
	// Classify the partial point explicitly. The zero MinStatus is
	// MinStatusFeasibleLocalMinimum, so recording a bare Point here used to
	// ship an unconverged, unvalidated DLS snapshot as a feasible solution.
	// A validator may reject it as infeasible/evaluation failure; a point
	// that merely has not converged stays MinStatusInterruptedPartial.
	status := MinStatusInterruptedPartial
	invalidReason := ReasonNone
	rep := c.validate(x, m)
	if rep.Status == MinStatusInfeasibleBasin || rep.Status == MinStatusEvaluationFailure {
		status, invalidReason = rep.Status, rep.Reason
	}
	idx, kind, _ := c.store.Record(Point{X: x, Merit: m, Status: status, InvalidReason: invalidReason})
	if kind == "new" {
		c.noteRecorded(m)
		c.progress.Event("minimum", map[string]any{
			"cycle":          cyc,
			"worker":         c.workerID,
			"kind":           "interrupted",
			"index":          idx,
			"merit":          m,
			"min_status":     statusString(status),
			"invalid_reason": reasonString(invalidReason),
		})
		return
	}
	c.progress.Event("minimum", map[string]any{
		"cycle":          cyc,
		"worker":         c.workerID,
		"kind":           kind,
		"index":          idx,
		"merit":          m,
		"min_status":     statusString(status),
		"invalid_reason": reasonString(invalidReason),
	})
}

// Retired reports whether the resource guard retired this worker. It is set
// atomically so the guard can observe the actual exit and time the next
// retirement from it.
func (c *Cycle) Retired() bool { return c.retiredA.Load() }

// resourceMetrics snapshots the process/system resource state for a JSONL event.
func resourceMetrics() map[string]any {
	s := resource.SampleNow()
	return map[string]any{
		"heap_alloc_mb":  s.HeapAllocMB,
		"heap_sys_mb":    s.HeapSysMB,
		"heap_inuse_mb":  s.HeapInuseMB,
		"goroutines":     s.Goroutines,
		"gc_count":       s.GCCount,
		"gc_pause_ms":    s.GCPauseMS,
		"cpu_sec":        s.CPUSeconds,
		"pressure_level": s.PressureLevel,
		"memory_level":   s.MemoryLevel,
		"compaction":     s.CompactionActivity,
	}
}

// statusString returns a human-readable label for a MinStatus.
func statusString(s MinStatus) string {
	switch s {
	case MinStatusFeasibleLocalMinimum:
		return "feasible_local_minimum"
	case MinStatusInfeasibleBasin:
		return "infeasible_basin"
	case MinStatusEvaluationFailure:
		return "evaluation_failure"
	case MinStatusInterruptedPartial:
		return "interrupted_partial"
	default:
		return "unknown"
	}
}

// reasonString returns a human-readable label for an InvalidReason.
func reasonString(r InvalidReason) string {
	switch r {
	case ReasonNone:
		return ""
	case ReasonInsufficientFieldThroughput:
		return "insufficient_field_throughput"
	case ReasonFieldUnreachable:
		return "field_unreachable"
	case ReasonSevereVignetting:
		return "severe_vignetting"
	case ReasonApertureClipping:
		return "aperture_clipping"
	case ReasonPupilInconsistency:
		return "pupil_inconsistency"
	case ReasonRayTraceFailure:
		return "ray_trace_failure"
	case ReasonGeometryViolation:
		return "geometry_violation"
	case ReasonNumericalFailure:
		return "numerical_failure"
	case ReasonGlassHullViolation:
		return "glass_hull_violation"
	case ReasonConstraintViolation:
		return "constraint_violation"
	case ReasonFieldHeightMismatch:
		return "field_height_mismatch"
	default:
		return "unknown"
	}
}
