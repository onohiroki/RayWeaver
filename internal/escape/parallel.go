package escape

import (
	"context"
	"sync"
	"time"

	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/seedgpu"
	"github.com/onohiroki/rayweaver/internal/types"
)

// Result is the outcome of a parallel escape search: every discovered local
// minimum ordered by merit, plus the parameters used.
type Result struct {
	Params             Params
	Minima             []Point // feasible local minima only
	MinimaIdx          []int   // discovery-order store index of each minimum in Minima
	InfeasibleBasins   []Point // infeasible basins (not listed as solutions)
	InfeasibleBasinIdx []int   // discovery-order store index of each basin
	PartialPoints      []Point // interrupted mid-solve snapshots (not solutions)
	PartialPointIdx    []int   // discovery-order store index of each partial point
	BestIdx            int
	BestMerit          float64
	Explorations       int
	Workers            int
	Cycles             int
	MaxSeconds         float64
	TimedOut           bool
	Interrupted        bool
}

// startQueue hands the seeds beyond the first worker count to the workers, one
// per cycle. It is safe for concurrent use and deterministic: the order in
// which the workers arrive does not change which seed is consumed next, only
// which worker gets it.
type startQueue struct {
	mu    sync.Mutex
	seeds [][]float64
	next  int
}

// take returns the next unused start, or nil when the list is exhausted.
func (q *startQueue) take(cycle int) ([]float64, bool) {
	if cycle == 0 {
		return nil, false // the first cycle already started from the worker's seed
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.next >= len(q.seeds) {
		return nil, false
	}
	s := q.seeds[q.next]
	q.next++
	return s, true
}

// RunOptions configures a parallel escape search.
type RunOptions struct {
	// Progress is the JSONL reporter (nil disables verbose reporting).
	Progress *Progress
	// OnRecord is called when a minimum is recorded or improved (nil disables).
	OnRecord RecordHandler
	// Fingerprint maps a variable vector to a compact design descriptor (e.g.
	// the thin-lens element powers). When set together with the
	// fingerprint_distance_threshold escape parameter, IsNew treats a candidate
	// as a repeat only when it is close in variable space AND close in
	// fingerprint space, so numerically-close but structurally-different
	// solutions are recorded as distinct minima. nil disables the criterion.
	Fingerprint func(x []float64) []float64
	// ValidateFn is called after each DLS convergence to classify the point
	// as feasible, infeasible, or evaluation failure. When nil, every
	// converged point is treated as feasible. The function receives the
	// converged variable vector and merit value, and should return the
	// classification and (for infeasible) the invalidity reason. The inner
	// model is passed so the callback can call EvaluateMerit to re-check
	// under the current variable state if needed.
	ValidateFn func(x []float64, merit float64, inner dls.Model) (MinStatus, InvalidReason)
	// ValidateDetailedFn, when set, supersedes ValidateFn and supplies the full
	// validation report (failures, throughput table, constraint violations) for
	// per-cycle diagnostics.
	ValidateDetailedFn func(x []float64, merit float64, inner dls.Model) ValidationReport
	// Diagnostics enables per-cycle cycle_report/cycle_detail events at the
	// given level ("summary"/"full"; ""/"off" disables).
	Diagnostics string
	// Context cancels the search: workers stop at the next cycle boundary
	// once the current DLS run finishes (nil = run to completion).
	Context context.Context
	// HardStop aborts a running DLS solve mid-iteration (see
	// dls.Options.Stop): when closed, the in-flight solve returns its best
	// point so far and the cycle stops immediately (nil = never interrupt a
	// running solve). A second interrupt signal typically closes this after
	// Context was already cancelled by the first.
	HardStop <-chan struct{}
	// GlassPhase enables the power-preserving glass phase between the escape
	// and clean DLS of every cycle: the inner model locks every variable except
	// the glass dispersions, switches to the colour-only merit, and holds the
	// element powers fixed. The inner model must implement the glassPhaseable
	// capability (the Optimizer does when power_solve is configured).
	GlassPhase bool
	// Debug enables enriched cycle events with DLS diagnostics (iterations,
	// before/after merit, escape count, nearest distance, failures).
	Debug bool
	// NewPhaseLog, when non-nil, is called once per worker goroutine to create
	// a per-worker PhaseSetter (DLS logger phase context forwarder). The returned
	// setter is installed on the worker's Wrapper so the DLS logger receives
	// phase updates before each sub-solve. Each call must return a fresh
	// instance to avoid data races between workers.
	NewPhaseLog func() PhaseSetter
	// NewExplorer, when non-nil, is called once per worker goroutine to create
	// a pluggable exploration engine for Phase 1. When set, the escape cycle
	// uses the returned Explorer instead of the default DLS. Each call receives
	// the shared Progress instance so PSO-internal events flow through the same
	// writers. Each call must return a fresh instance to avoid data races
	// between workers. nil uses the default DLS escape phase.
	NewExplorer func(progress *Progress, seed int64) Explorer
	// Tuning carries the escape-function bump geometry and escape-phase DLS
	// budget of the `escape` section. nil marks a run without bumps (PSO): the
	// cycle installs no escape points and the params report omits the h/w
	// fields.
	Tuning *Tuning
	// Seeds are multi-start points in the model's variable order (already
	// mapped and bounds-checked by the caller). Worker w begins at
	// Seeds[w % N]; the seeds beyond the worker count are handed out one per
	// cycle in order, so a campaign's starts are all visited. Empty keeps the
	// document's single start.
	Seeds [][]float64
	// ExplorationGPU, when non-nil, is used for merit ray tracing during the
	// exploration phase only. Clean and glass phases stay on CPU.
	ExplorationGPU *seedgpu.Device
}

// BuildParams derives the cycle parameters from the shared YAML config, the
// method's escape tuning and the model's variable definitions. Variables with
// Min == Max are excluded from the escape distance; per-variable weights come
// from VariableWeights keyed by variable parameter name (curvature, thickness,
// nd, vd, ...). A nil tuning means the run places no bumps, so UsesBumps stays
// false and the h/w values keep their (unused) defaults.
func BuildParams(cfg types.GlobalConfig, tuning *Tuning, variables []dls.VariableInfo) Params {
	p := DefaultParams()
	p.UsesBumps = tuning != nil
	if tuning != nil {
		if tuning.H != 0 {
			p.H = tuning.H
		}
		if tuning.W != 0 {
			p.W = tuning.W
		}
		if tuning.HMult != 0 {
			p.HMult = tuning.HMult
		}
		if tuning.WMult != 0 {
			p.WMult = tuning.WMult
		}
	}
	if cfg.DistanceThreshold != 0 {
		p.Dt = cfg.DistanceThreshold
	}
	if cfg.FingerprintDistanceThreshold > 0 {
		p.DtFp = cfg.FingerprintDistanceThreshold
	}
	for _, m := range []struct {
		src float64
		dst *float64
	}{
		{cfg.StallWindowFrac, &p.StallWindowFrac},
		{cfg.StallRelTol, &p.StallRelTol},
		{cfg.InitialPerturb, &p.InitialPerturb},
	} {
		if m.src > 0 {
			*m.dst = m.src
		}
	}
	if cfg.StallEarlyStop != nil {
		p.StallEarlyStop = *cfg.StallEarlyStop
	}
	if cfg.HullRescue != nil {
		p.HullRescue = *cfg.HullRescue
	}
	if cfg.HullRescueIterFrac > 0 {
		p.HullRescueIterFrac = cfg.HullRescueIterFrac
	}
	if tuning != nil {
		if tuning.EscapeIterFrac > 0 {
			p.EscapeIterFrac = tuning.EscapeIterFrac
		}
		if tuning.WSpan > 0 {
			p.WSpan = tuning.WSpan
		}
	} else {
		// No bumps: the escape phase never runs, so its DLS budget and the
		// per-worker W spread are irrelevant and must not be reported.
		p.EscapeIterFrac = 0
		p.WSpan = 0
	}
	if cfg.CleanDLS != nil {
		p.CleanDLS = *cfg.CleanDLS
	}

	p.Weights = make([]float64, len(variables))
	p.Scales = make([]float64, len(variables))
	for i, v := range variables {
		p.Scales[i] = v.Max - v.Min
		if p.Scales[i] <= 0 {
			p.Scales[i] = 1.0
		}
		if v.Min != v.Max {
			p.Active = append(p.Active, i)
		}
		if cfg.VariableWeights != nil {
			p.Weights[i] = cfg.VariableWeights[v.Param]
		}
		if p.Weights[i] == 0 {
			p.Weights[i] = 1.0
		}
	}
	return p
}

// NumWorkers resolves the escape worker count from the YAML config (default 4).
// ParallelEscape and ReportParams share it so the reported global_workers is
// always the count the run actually uses.
func NumWorkers(cfg types.GlobalConfig) int {
	if cfg.GlobalWorkers <= 0 {
		return 4
	}
	return cfg.GlobalWorkers
}

// MaxCycles resolves the cycle budget from the YAML config (default 10).
func MaxCycles(cfg types.GlobalConfig) int {
	if cfg.MaxCycles <= 0 {
		return 10
	}
	return cfg.MaxCycles
}

// ParamsInfo renders the global_result.params report for a run. Both the
// pre-run streaming header (ReportParams) and the completion report
// (assembleGlobalResult) go through it, so the two cannot drift: the values
// depend only on the resolved parameters, the worker count and the cycle
// budget, all of which are known before the search starts.
func ParamsInfo(p Params, maxSeconds float64, workers, cycles int) types.GlobalParamsInfo {
	// StallEarlyStop is reported only when on (a nil pointer omits the key), so
	// an explicitly-off value stays distinguishable from the default.
	var stallEarlyStop *bool
	if p.StallEarlyStop {
		v := true
		stallEarlyStop = &v
	}
	// The clean DLS is default-on, so it is reported only when off: a default
	// run's params block keeps its exact key set.
	var cleanDLS *bool
	if !p.CleanDLS {
		v := false
		cleanDLS = &v
	}
	info := types.GlobalParamsInfo{
		DistanceThreshold:            p.Dt,
		FingerprintDistanceThreshold: p.DtFp,
		MaxCycles:                    cycles,
		GlobalWorkers:                workers,
		MaxSeconds:                   maxSeconds,
		StallWindowFrac:              p.StallWindowFrac,
		StallRelTol:                  p.StallRelTol,
		StallEarlyStop:               stallEarlyStop,
		InitialPerturb:               p.InitialPerturb,
		CleanDLS:                     cleanDLS,
	}
	// The bump geometry belongs to the escape method alone, so a run without
	// bumps (PSO) reports none of it.
	if p.UsesBumps {
		info.HInitial = p.H
		info.WInitial = p.W
		info.HMult = p.HMult
		info.WMult = p.WMult
		info.EscapeIterFrac = p.EscapeIterFrac
		info.WSpan = p.WSpan
	}
	return info
}

// ReportParams builds global_result.params before the run starts, from the
// YAML config and the model's variable definitions — the same inputs
// ParallelEscape derives its parameters from, so the streamed header and the
// completed document report identical values.
func ReportParams(cfg types.GlobalConfig, tuning *Tuning, variables []dls.VariableInfo) types.GlobalParamsInfo {
	return ParamsInfo(BuildParams(cfg, tuning, variables), cfg.MaxSeconds, NumWorkers(cfg), MaxCycles(cfg))
}

// ParallelEscape runs the escape loop across escapeWorkers goroutines, each with
// its own freshly-built model (via the factory) so the shared catalog and
// surface state stay race-free. All workers share one Store. opts.Progress may
// be nil to disable verbose reporting; opts.Context cancels the search.
func ParallelEscape(newModel func() dls.Model, cfg types.GlobalConfig, opts RunOptions) Result {
	params := BuildParams(cfg, opts.Tuning, newModel().Variables())

	numWorkers := NumWorkers(cfg)
	maxCycles := MaxCycles(cfg)

	// Soft wall-clock budget shared by all workers. A zero value disables the
	// limit; expiry is checked between DLS runs, so a running solve always
	// finishes (overshoot is bounded by one DLS run).
	var deadline time.Time
	if cfg.MaxSeconds > 0 {
		deadline = time.Now().Add(time.Duration(cfg.MaxSeconds * float64(time.Second)))
	}

	progress := opts.Progress
	// The bump geometry is escape-only: a run without bumps (PSO) says nothing
	// about it in the log either.
	paramsEvent := map[string]any{"distance_threshold": params.Dt}
	if params.UsesBumps {
		paramsEvent["h"] = params.H
		paramsEvent["w"] = params.W
		paramsEvent["h_mult"] = params.HMult
		paramsEvent["w_mult"] = params.WMult
	}
	progress.Event("params", paramsEvent)
	start := map[string]any{"workers": numWorkers, "max_cycles": maxCycles}
	if len(opts.Seeds) > 0 {
		start["seeds"] = len(opts.Seeds)
	}
	if !deadline.IsZero() {
		start["max_seconds"] = cfg.MaxSeconds
	}
	// The clean DLS is default-on, so it is reported only when off.
	if !params.CleanDLS {
		start["clean_dls"] = false
	}
	progress.Event("start", start)

	// The seeds beyond the workers are consumed one per cycle, in order, so a
	// campaign's whole start list is explored without waiting for the workers
	// to retire.
	seedQueue := &startQueue{}
	if len(opts.Seeds) > numWorkers {
		seedQueue.mu.Lock()
		seedQueue.next = numWorkers
		seedQueue.seeds = opts.Seeds
		seedQueue.mu.Unlock()
	}

	store := NewStore(params)
	store.SetFingerprint(opts.Fingerprint)
	store.SetOnRecord(opts.OnRecord)
	var wg sync.WaitGroup
	totalExplorations := 0
	timedOut := false
	var escMu sync.Mutex

	// Per-worker graceful-retirement plumbing for the resource guard: each
	// worker owns a retire channel the guard closes and a reason slot the guard
	// fills before closing, so the worker_retired event can report why.
	retires := make([]chan struct{}, numWorkers)
	reasons := make([]string, numWorkers)
	cycles := make([]*Cycle, numWorkers)
	guardEnabled := cfg.ResourceGuard != nil && cfg.ResourceGuard.Enabled != nil && *cfg.ResourceGuard.Enabled
	midDLS := guardEnabled && cfg.ResourceGuard.MidDLSStop

	for i := 0; i < numWorkers; i++ {
		seed := int64(i)
		inner := newModel()
		workerParams := params
		wSpan := workerParams.WSpan
		if wSpan <= 0 {
			wSpan = 2.0
		}
		if numWorkers > 1 {
			workerParams.W = workerParams.W * (1 + float64(seed)/float64(numWorkers-1)*(wSpan-1))
		}
		wrapper := NewWrapper(inner, workerParams)
		wrapper.SetGlassPhase(opts.GlassPhase)
		if opts.ExplorationGPU != nil {
			wrapper.SetExplorationGPU(opts.ExplorationGPU)
		}
		if opts.NewPhaseLog != nil {
			wrapper.SetPhaseLog(opts.NewPhaseLog())
		}
		var explorer Explorer
		if opts.NewExplorer != nil {
			explorer = opts.NewExplorer(progress, seed)
		}
		retires[i] = make(chan struct{})
		cycle := NewCycle(wrapper, store, workerParams, maxCycles, seed, progress, deadline, opts.Context, opts.HardStop, opts.ValidateFn, explorer, opts.Debug)
		cycle.SetDetailedValidator(opts.ValidateDetailedFn)
		cycle.SetDiagnostics(opts.Diagnostics)
		cycle.SetRetire(retires[i], &reasons[i], midDLS)
		cycle.SetNextStart(seedQueue.take)
		cycles[i] = cycle

		wg.Add(1)
		go func(seed int64, inner dls.Model, cyc *Cycle, perturbAmp float64) {
			defer wg.Done()
			x0 := inner.InitialState()
			if len(opts.Seeds) > 0 {
				x0 = append([]float64{}, opts.Seeds[int(seed)%len(opts.Seeds)]...)
				if seed != 0 {
					x0 = cyc.perturb(x0, int(seed), perturbAmp)
				}
			} else if seed != 0 {
				x0 = cyc.perturb(x0, int(seed), perturbAmp)
			}
			cyc.Run(x0)
			progress.Event("worker_done", map[string]any{
				"worker":      int(seed),
				"explored":    cyc.Explored(),
				"recorded":    cyc.Recorded(),
				"retired":     cyc.Retired(),
				"interrupted": cyc.Interrupted(),
				"timed_out":   cyc.StoppedByTime(),
			})

			escMu.Lock()
			totalExplorations += cyc.Explored()
			if cyc.StoppedByTime() {
				timedOut = true
			}
			escMu.Unlock()
		}(seed, inner, cycle, workerParams.InitialPerturb)
	}
	guardDone := make(chan struct{})
	if guard := newResourceGuard(cfg.ResourceGuard, progress, cycles, retires, reasons); guard != nil {
		go guard.run(opts.Context, guardDone)
	}
	wg.Wait()
	close(guardDone)

	allPoints, allIdxs := store.SortedByMerit()

	// Separate feasible minima, infeasible basins and interrupted partial
	// snapshots. Only feasible points are listed as solutions in the output;
	// a partial point was never validated as a converged minimum and must
	// not ship as one.
	var feasiblePoints []Point
	var feasibleIdxs []int
	var infeasiblePoints []Point
	var infeasibleIdxs []int
	var partialPoints []Point
	var partialIdxs []int
	for i, p := range allPoints {
		switch p.Status {
		case MinStatusInfeasibleBasin:
			infeasiblePoints = append(infeasiblePoints, p)
			infeasibleIdxs = append(infeasibleIdxs, allIdxs[i])
		case MinStatusInterruptedPartial:
			partialPoints = append(partialPoints, p)
			partialIdxs = append(partialIdxs, allIdxs[i])
		case MinStatusFeasibleLocalMinimum:
			feasiblePoints = append(feasiblePoints, p)
			feasibleIdxs = append(feasibleIdxs, allIdxs[i])
		}
	}

	res := Result{
		Params:             params,
		Minima:             feasiblePoints,
		MinimaIdx:          feasibleIdxs,
		InfeasibleBasins:   infeasiblePoints,
		InfeasibleBasinIdx: infeasibleIdxs,
		PartialPoints:      partialPoints,
		PartialPointIdx:    partialIdxs,
		Explorations:       totalExplorations,
		Workers:            numWorkers,
		Cycles:             maxCycles,
		MaxSeconds:         cfg.MaxSeconds,
		TimedOut:           timedOut,
		Interrupted:        (opts.Context != nil && opts.Context.Err() != nil) || hardStopped(opts.HardStop),
		BestIdx:            -1,
	}
	if len(feasiblePoints) > 0 {
		res.BestIdx = 0
		res.BestMerit = feasiblePoints[0].Merit
	}
	return res
}
