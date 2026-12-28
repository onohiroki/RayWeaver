// Package escape implements the Ishiki-Ono style escape-function global
// optimisation. After DLS converges to a local minimum, a smooth bump is
// added to the merit function around that minimum so the next DLS run moves
// away and discovers other local minima. The bump only deforms the merit
// landscape near the recorded minimum.
package escape

import (
	"math"

	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/seedgpu"
	"github.com/onohiroki/rayweaver/internal/types"
)

// MinStatus classifies a converged DLS point. The escape package uses these
// local constants to keep the package decoupled from the types package; the
// cmd layer maps them to types.GlobalMinimumStatus.
type MinStatus int

const (
	// MinStatusFeasibleLocalMinimum is a valid local minimum satisfying all
	// constraints. It is listed as a solution and receives escape bumps.
	MinStatusFeasibleLocalMinimum MinStatus = iota
	// MinStatusInfeasibleBasin is a point where DLS converged but constraints
	// are violated. It is not listed as a solution but receives an escape
	// bump to prevent re-visiting the basin.
	MinStatusInfeasibleBasin
	// MinStatusEvaluationFailure is a point where merit evaluation failed.
	// It is not listed and does not receive an escape bump.
	MinStatusEvaluationFailure
	// MinStatusInterruptedPartial is the best point of a DLS solve aborted
	// mid-iteration by a hard stop. It is not a converged local minimum: it
	// is preserved for inspection (and the --save file) but is never listed
	// as a feasible solution or given an escape bump.
	MinStatusInterruptedPartial
)

// InvalidReason describes why an infeasible basin was classified as such.
type InvalidReason int

const (
	// ReasonNone means no invalidity was detected.
	ReasonNone InvalidReason = iota
	ReasonInsufficientFieldThroughput
	ReasonFieldUnreachable
	ReasonSevereVignetting
	ReasonApertureClipping
	ReasonPupilInconsistency
	ReasonRayTraceFailure
	ReasonGeometryViolation
	ReasonNumericalFailure
	// ReasonGlassHullViolation marks a converged point whose nd/vd glass lies
	// outside the real-glass convex hull (the hull is a core constraint).
	ReasonGlassHullViolation
	// ReasonConstraintViolation marks a converged point whose active hard
	// constraints (EFL, image height, ...) are violated beyond tolerance. Such
	// a point's merit is inflated by the constraint penalty but it is not a
	// feasible design; recording it as a minimum is what let a 445 mm EFL
	// point ship as `feasible_local_minimum`.
	ReasonConstraintViolation
	// ReasonFieldHeightMismatch marks a converged point whose lens cannot form a
	// field the document declares by image_height (the chief solver resolves a
	// different height). See types.ReasonFieldHeightMismatch.
	ReasonFieldHeightMismatch
)

// Params holds the escape-function parameters. H controls the bump height
// (escape strength), W controls its width (locality), and per-variable
// weights normalise the physical scale differences between variable types.
type Params struct {
	H       float64
	W       float64
	HMult   float64
	WMult   float64
	Dt      float64
	DtFp    float64   // fingerprint-distance threshold: a candidate is a repeat only when it is close in variables AND close in the design fingerprint (<= 0 disables the fingerprint criterion)
	Weights []float64 // optional per-variable weight (nil or 0 -> 1.0)
	Active  []int     // indices of variables where Min != Max (excluded from distance)
	Scales  []float64 // Max - Min for each variable (normalisation scale)
	// Execution tuning (wiring of the DLS options; not part of the bump).
	EscapeIterFrac  float64 // escape-phase MaxIter as a fraction of the full budget (0 = 1/3)
	GlassIterFrac   float64 // glass-phase MaxIter as a fraction of the full budget (0 = 1/3)
	WSpan           float64 // worker W scaling span: W*(1 + i/(N-1)*(WSpan-1)); 0 = 2
	StallWindowFrac float64 // stalled-early-stop window as a fraction of MaxIter (0 = 0.2)
	StallRelTol     float64 // stalled-early-stop relative merit threshold (0 = 1e-4)
	StallEarlyStop  bool    // enable stalled-early-stop in the escape phase (clean phase never stalls)
	InitialPerturb  float64 // normalised amplitude spreading parallel workers (0 = 0.05)
	// HullRescue enables the glass-hull rescue: a point classified as a hull
	// violation is projected back onto the hull (via the inner model's
	// RescueGlassHull capability) and re-solved with a short clean DLS; a
	// result that passes validation is recorded as a feasible minimum.
	HullRescue bool
	// HullRescueIterFrac is the rescue DLS MaxIter as a fraction of the full
	// budget (0 = 0.25).
	HullRescueIterFrac float64
	// UsesBumps reports that the exploration phase places the Gaussian escape
	// bumps on the recorded minima. It is derived from the run shape rather
	// than read from YAML: a run driven by an Explorer has no bumps at all, so
	// the h/w fields stay out of its params report. See Tuning.
	UsesBumps bool
	// CleanDLS runs the clean re-optimisation that closes every cycle. When
	// false the cycle records the exploration point as-is (or the glass-phase
	// output when one ran) and skips the clean retry and the glass-hull
	// rescue re-solve with it. Default true.
	CleanDLS bool
}

// DefaultParams returns the literature-recommended starting values adapted to
// the normalised variable space.
func DefaultParams() Params {
	return Params{
		H:                  0.1,
		W:                  0.5,
		HMult:              2.0,
		WMult:              1.3,
		Dt:                 0.1,
		DtFp:               0,
		EscapeIterFrac:     1.0 / 3.0,
		GlassIterFrac:      1.0 / 3.0,
		WSpan:              2.0,
		StallWindowFrac:    0.2,
		StallRelTol:        1e-4,
		StallEarlyStop:     true,
		InitialPerturb:     0.05,
		HullRescue:         true,
		HullRescueIterFrac: 0.25,
		UsesBumps:          true,
		CleanDLS:           true,
	}
}

// Tuning carries the escape-function-specific parameters of a run: the bump
// geometry and the escape-phase DLS budget, supplied by the `escape` section
// of the input document. A nil Tuning marks a run without bumps (PSO): the
// cycle installs no escape points on the wrapper, and the params report and
// the JSONL params event omit the h/w fields.
type Tuning struct {
	H              float64
	W              float64
	HMult          float64
	WMult          float64
	EscapeIterFrac float64
	WSpan          float64
}

// TuningFrom turns the escape section of an input document into the bump
// tuning the cycle uses. The command layer and the tests both go through it,
// so the section-to-Params mapping exists once.
func TuningFrom(cfg types.EscapeConfig) *Tuning {
	return &Tuning{
		H:              cfg.HInitial,
		W:              cfg.WInitial,
		HMult:          cfg.HMult,
		WMult:          cfg.WMult,
		EscapeIterFrac: cfg.EscapeIterFrac,
		WSpan:          cfg.WSpan,
	}
}

// Point is one recorded local minimum together with the escape parameters
// (H, W) currently associated with it. These grow when DLS keeps returning to
// the same minimum. Fingerprint is the optional design descriptor (e.g. the
// thin-lens element powers) used as an additional "distinct minimum" criterion.
type Point struct {
	X             []float64
	Merit         float64
	H             float64
	W             float64
	Fingerprint   []float64
	Status        MinStatus
	InvalidReason InvalidReason
}

// Phase selects the current phase of the escape cycle for the Wrapper's
// Options() adaptation.
type Phase int

const (
	PhaseEscape Phase = iota
	PhaseClean
	PhaseGlassSolve
)

// Explorer is the optional pluggable exploration engine that replaces the
// default DLS escape phase. When set on a Cycle the run carries no escape
// points (see Tuning), so the explorer searches the plain merit landscape. The
// PSO package provides an implementation via pso.NewExplorer.
type Explorer interface {
	// Explore searches the model's merit starting from x0 and returns the
	// best point it found. The returned dls.Result must have Variables
	// populated (After field) in the same order as model.Variables(), a finite
	// AfterMerit, and a Status of "converged", "max_iterations", or
	// "interrupted".
	Explore(model dls.Model, x0 []float64) dls.Result
}

// glassPhaseable is the optional capability an inner dls.Model may implement
// to enter/exit the power-preserving glass phase: lock every variable except
// the glass dispersions, route the merit to the colour-only glass terms, and
// toggle the power-preserving solve. The escape package stays decoupled from
// the concrete Optimizer (it only depends on this interface).
type glassPhaseable interface {
	EnterGlassPhase(x []float64)
	ExitGlassPhase()
}

// powerSettler is the optional capability an inner dls.Model may implement to
// carry the power-preserving solve's curvature compensation into the variable
// vector: during the glass phase applyPowerSolve overwrites the solve
// surfaces' curvatures, and a solve-off evaluation of the same x would drop
// that compensation. SettlePowerSolve returns an equivalent vector whose
// solve-off evaluation reproduces the element powers the phase held, so the
// clean phase starts from the lens the glass phase actually produced.
type powerSettler interface {
	SettlePowerSolve(x []float64) []float64
}

// Wrapper implements dls.Model by delegating to an inner model and adding a
// smooth escape residual for every recorded local minimum. Passing a nil or
// empty escape list makes the wrapper behave exactly like the inner model
// (used for the clean re-optimisation step of the cycle).
type Wrapper struct {
	inner        dls.Model
	escapes      []Point
	params       Params
	startX       []float64
	phase        Phase
	stop         <-chan struct{}
	glassPhase   bool        // insert the power-preserving glass phase between escape and clean DLS
	inGlassPhase bool        // the inner model is currently in the glass phase
	rescueMode   bool        // the next solve is the glass-hull rescue re-solve (reduced MaxIter)
	phaseLog     PhaseSetter // optional DLS logger phase context forwarder
	exploreGPU   any         // optional *seedgpu.Device used only during PhaseEscape
}

// gpuDeviceSetter is the optional capability an inner model may implement to
// accept a WebGPU device for the merit ray-trace hot path.
type gpuDeviceSetter interface {
	SetGPUDevice(dev *seedgpu.Device)
}

// NewWrapper wraps an inner dls.Model with escape-function support.
func NewWrapper(inner dls.Model, params Params) *Wrapper {
	return &Wrapper{inner: inner, params: params}
}

// SetStop sets the optional channel that aborts a running DLS solve mid-way
// (see dls.Options.Stop). nil disables mid-solve interruption.
func (w *Wrapper) SetStop(stop <-chan struct{}) {
	w.stop = stop
}

// SetEscapes replaces the active escape points. Empty list clears them.
func (w *Wrapper) SetEscapes(points []Point) {
	w.escapes = points
}

// SetStartX sets a custom initial state (returned by InitialState). nil falls
// back to the inner model's own initial state.
func (w *Wrapper) SetStartX(x []float64) {
	if x == nil {
		w.startX = nil
		return
	}
	w.startX = make([]float64, len(x))
	copy(w.startX, x)
}

// distanceSq returns the normalised mean-squared distance between x and the
// point p. Variables with Min == Max (fixed) are excluded.
func (w *Wrapper) distanceSq(x []float64, p Point) float64 {
	n := len(w.params.Active)
	if n == 0 {
		return 0
	}
	sum := 0.0
	for _, j := range w.params.Active {
		scale := w.params.Scales[j]
		if scale <= 0 {
			scale = 1.0
		}
		wt := 1.0
		if j < len(w.params.Weights) && w.params.Weights[j] != 0 {
			wt = w.params.Weights[j]
		}
		du := (x[j] - p.X[j]) / scale
		sum += wt * du * du
	}
	return sum / float64(n)
}

// EscapeMerit returns the escape-function value for all recorded minima at x.
func (w *Wrapper) EscapeMerit(x []float64) float64 {
	total := 0.0
	for _, p := range w.escapes {
		total += p.H * math.Exp(-w.distanceSq(x, p)/(p.W*p.W))
	}
	return total
}

func (w *Wrapper) Variables() []dls.VariableInfo {
	return w.inner.Variables()
}

func (w *Wrapper) InitialState() []float64 {
	if w.startX != nil {
		return w.startX
	}
	return w.inner.InitialState()
}

func (w *Wrapper) Options() dls.Options {
	opts := w.inner.Options()
	// When a per-worker PhaseSetter (debugLogger) is registered, override the
	// inner model's logger so the DLS solver emits iter/final/damping events
	// through the per-worker logger that carries the correct phase context.
	if w.phaseLog != nil {
		if l, ok := w.phaseLog.(dls.Logger); ok {
			opts.Logger = l
		}
	}
	// The escape phase carries the bumps, which are its own escape mechanism;
	// the DLS internal stall perturbation would fight them. The bump-free
	// sub-solves (the clean re-optimisation, the glass phase and the glass-hull
	// rescue) keep the perturbation: a saturated merit guardrail, a vignetting
	// discontinuity or a degenerate spot evaluation leaves those solves with no
	// gradient, and without the perturbation the DLS converges on the resulting
	// plateau — which the cycle then records as a (broken) basin.
	opts.DisableStallEscape = w.phase == PhaseEscape
	// The mid-solve stop channel is set per-solve by the cycle from the shared
	// interrupt signal. Each worker owns its Wrapper and runs sequentially, so
	// per-wrapper state is race-free.
	opts.Stop = w.stop
	// Only the basin-escape DLS uses stalled early termination; the clean
	// re-optimisation keeps the full budget so a slow late-stage improvement
	// (e.g. a max_iterations clean run yielding the global best) is not cut
	// off prematurely.
	opts.EnableStallDone = w.phase == PhaseEscape && w.params.StallEarlyStop
	opts.StallWindowFrac = w.params.StallWindowFrac
	opts.StallRelTol = w.params.StallRelTol
	if w.phase == PhaseEscape && w.params.EscapeIterFrac > 0 {
		if opts.MaxIter > 3 {
			opts.MaxIter = max(50, int(float64(opts.MaxIter)*w.params.EscapeIterFrac))
		}
	}
	if w.phase == PhaseGlassSolve && w.params.GlassIterFrac > 0 {
		if opts.MaxIter > 3 {
			opts.MaxIter = max(50, int(float64(opts.MaxIter)*w.params.GlassIterFrac))
		}
	}
	// The glass-hull rescue re-solve runs under PhaseClean but on a reduced
	// budget: it only needs to settle the projected glass back into the local
	// minimum, not explore.
	if w.rescueMode {
		frac := w.params.HullRescueIterFrac
		if frac <= 0 {
			frac = 0.25
		}
		if opts.MaxIter > 3 {
			opts.MaxIter = max(50, int(float64(opts.MaxIter)*frac))
		}
	}
	// The power-preserving glass phase is a plain DLS (no escape bumps), so the
	// phase-aware DisableStallEscape set above already leaves the perturbation
	// enabled for it.
	return opts
}

// SetPhase selects the escape-cycle phase so Options() can adapt MaxIter.
// When the glass phase is enabled, entering PhaseGlassSolve pushes the inner
// model into its glass phase (locking non-glass variables to the current
// x/startX and switching to the colour merit); leaving it (escape/clean)
// restores the inner model. The inner model only participates if it implements
// the glassPhaseable capability.
func (w *Wrapper) SetPhase(p Phase) {
	if w.glassPhase && w.phase == PhaseGlassSolve && p != PhaseGlassSolve && w.inGlassPhase {
		if gp, ok := w.inner.(glassPhaseable); ok {
			gp.ExitGlassPhase()
		}
		w.inGlassPhase = false
	}
	if w.glassPhase && p == PhaseGlassSolve && !w.inGlassPhase {
		if gp, ok := w.inner.(glassPhaseable); ok {
			gp.EnterGlassPhase(w.startX)
		}
		w.inGlassPhase = true
	}
	w.phase = p
	// Forward the phase to the inner model immediately (in addition to
	// ensurePhaseWeights), so phase-dependent merit shaping (the "phase"
	// schedule metric and the hull exploration_weight_factor) is never stale even
	// for solve paths that skip ensurePhaseWeights (the PSO explorer).
	if pe, ok := w.inner.(interface{ SetEscapePhase(float64) }); ok {
		pe.SetEscapePhase(w.phaseMetric())
	}
	// Exploration phase may use GPU for merit evaluation; clean/glass stay on CPU.
	if gs, ok := w.inner.(gpuDeviceSetter); ok {
		if p == PhaseEscape {
			if dev, ok2 := w.exploreGPU.(*seedgpu.Device); ok2 {
				gs.SetGPUDevice(dev)
			}
		} else {
			gs.SetGPUDevice(nil)
		}
	}
}

// SetExplorationGPU sets the WebGPU device used during the escape/exploration
// phase. Clean and glass phases always use the CPU path.
func (w *Wrapper) SetExplorationGPU(dev *seedgpu.Device) {
	w.exploreGPU = dev
}

// SetRescueMode marks the next solve as the glass-hull rescue re-solve, which
// Options() runs on a reduced iteration budget. Always pair with a false call
// after the solve returns.
func (w *Wrapper) SetRescueMode(on bool) {
	w.rescueMode = on
}

// SetGlassPhase enables or disables the power-preserving glass phase between
// the escape and clean DLS of each cycle. The inner model must implement
// glassPhaseable for the phase to take effect.
func (w *Wrapper) SetGlassPhase(enabled bool) {
	w.glassPhase = enabled
}

// SetPhaseLog registers the DLS logger that receives phase context updates
// before each sub-solve. nil disables phase forwarding.
func (w *Wrapper) SetPhaseLog(ps PhaseSetter) {
	w.phaseLog = ps
}

// SetPhase forwards the phase context to the registered PhaseSetter (when
// non-nil). Called by the Cycle before each dls.Solve.
func (w *Wrapper) SetPhaseCtx(phase string, cycle, worker int) {
	if w.phaseLog != nil {
		w.phaseLog.SetPhase(phase, cycle, worker)
	}
}

// GlassPhaseEnabled reports whether the glass phase is enabled on this wrapper.
func (w *Wrapper) GlassPhaseEnabled() bool {
	return w.glassPhase
}

// SettlePowerSolve returns a copy of x with the power-preserving solve's
// curvature compensation written into the controlling variable slots, so a
// solve-off evaluation reproduces the element powers the glass phase held.
// Call it while the glass phase is active (its variable bounds are still
// pinned, which the inner clamps against the remembered originals) or right
// after SetPhase(PhaseClean) has left it; both give the same result. x is
// returned unchanged when the inner model does not implement the capability
// (no power solve configured).
func (w *Wrapper) SettlePowerSolve(x []float64) []float64 {
	if s, ok := w.inner.(powerSettler); ok {
		return s.SettlePowerSolve(x)
	}
	return x
}

// EvaluateMerit returns the inner merit plus all escape terms.
func (w *Wrapper) EvaluateMerit(x []float64) float64 {
	return w.inner.EvaluateMerit(x) + w.EscapeMerit(x)
}

// EvaluateMeritBatch forwards a batched merit evaluation to the inner model
// when there are no escape points to add. PSO's swarm uses it; the escape DLS
// evaluates one point at a time and never calls it.
func (w *Wrapper) EvaluateMeritBatch(xs [][]float64) ([]float64, bool) {
	if len(w.escapes) != 0 {
		return nil, false
	}
	bm, ok := w.inner.(interface {
		EvaluateMeritBatch(xs [][]float64) ([]float64, bool)
	})
	if !ok {
		return nil, false
	}
	return bm.EvaluateMeritBatch(xs)
}

// ComputeResiduals returns the inner residuals plus one residual per escape
// point. Each residual is sqrt(H) * exp(-d² / (2 W²)) so that its square is
// exactly the escape term H * exp(-d² / W²). The finite-difference Jacobian
// in DLS therefore captures the escape gradient naturally.
func (w *Wrapper) ComputeResiduals(x []float64) []float64 {
	r := w.inner.ComputeResiduals(x)
	for _, p := range w.escapes {
		d2 := w.distanceSq(x, p)
		r = append(r, math.Sqrt(p.H)*math.Exp(-d2/(2*p.W*p.W)))
	}
	return r
}

func (w *Wrapper) ComputeConstraints(x []float64) []float64 {
	return w.inner.ComputeConstraints(x)
}

// HasConstraints reports whether the inner model has any active constraints.
// When false, the PSO fitness evaluator can skip the redundant
// ComputeConstraints call (which re-runs applyVariables).
func (w *Wrapper) HasConstraints() bool {
	type constraintChecker interface {
		HasConstraints() bool
	}
	if cc, ok := w.inner.(constraintChecker); ok {
		return cc.HasConstraints()
	}
	return true // conservative: assume constraints exist
}

// UpdateRegionActiveSet implements dls.RegionActiveUpdater by forwarding to
// the inner model (the Optimizer). The escape terms are inequality-free so
// only the inner model's constraints are evaluated for the active-set update.
func (w *Wrapper) UpdateRegionActiveSet(x []float64) {
	if ra, ok := w.inner.(dls.RegionActiveUpdater); ok {
		ra.UpdateRegionActiveSet(x)
	}
}

// ActiveConstraintIndices implements dls.ActiveConstraintIndices by forwarding
// to the inner model. Returns nil when the inner model has no active-set info
// (legacy: all constraints active).
func (w *Wrapper) ActiveConstraintIndices() []int {
	if aci, ok := w.inner.(dls.ActiveConstraintIndices); ok {
		return aci.ActiveConstraintIndices()
	}
	return nil
}

// ConstraintMultipliers implements dls.ConstraintMultipliers by forwarding to
// the inner model.
func (w *Wrapper) ConstraintMultipliers() []float64 {
	if cmp, ok := w.inner.(dls.ConstraintMultipliers); ok {
		return cmp.ConstraintMultipliers()
	}
	return nil
}

// SetConstraintMultipliers implements dls.ConstraintMultipliers setter by
// forwarding to the inner model.
func (w *Wrapper) SetConstraintMultipliers(lambdas []float64) {
	if cmp, ok := w.inner.(dls.ConstraintMultipliers); ok {
		cmp.SetConstraintMultipliers(lambdas)
	}
}

// BeginJacobian implements dls.JacobianScoper by forwarding to the inner model.
func (w *Wrapper) BeginJacobian(x []float64) {
	if js, ok := w.inner.(dls.JacobianScoper); ok {
		js.BeginJacobian(x)
	}
}

// EndJacobian implements dls.JacobianScoper by forwarding to the inner model.
func (w *Wrapper) EndJacobian() {
	if js, ok := w.inner.(dls.JacobianScoper); ok {
		js.EndJacobian()
	}
}

// RepairFeasibility implements dls.FeasibilityRepairer by forwarding to the
// inner model (the Optimizer), so outermost-field recovery is active in the
// DLS solves run by escape/PSO as well as in a direct optimize solve.
func (w *Wrapper) RepairFeasibility(x []float64) ([]float64, bool) {
	if fr, ok := w.inner.(dls.FeasibilityRepairer); ok {
		return fr.RepairFeasibility(x)
	}
	return x, false
}

// UpdatePupils implements dls.PupilUpdater by forwarding to the inner model
// (the Optimizer), so the dynamic pupil grid is recomputed at the current
// variable state during each DLS iteration inside escape.
func (w *Wrapper) UpdatePupils(x []float64) {
	if pu, ok := w.inner.(dls.PupilUpdater); ok {
		pu.UpdatePupils(x)
	}
}

// UpdateMeritWeights implements dls.MeritScheduleUpdater by forwarding to the
// inner model (the Optimizer), so the conditional merit schedule weights are
// recomputed at the current variable state during each DLS iteration inside
// escape.  It also forwards the current escape-cycle phase so the "phase"
// schedule metric can switch mode weights at phase boundaries.
func (w *Wrapper) UpdateMeritWeights(x []float64, iter int) {
	if pe, ok := w.inner.(interface{ SetEscapePhase(float64) }); ok {
		pe.SetEscapePhase(w.phaseMetric())
	}
	if msu, ok := w.inner.(dls.MeritScheduleUpdater); ok {
		msu.UpdateMeritWeights(x, iter)
	}
}

// phaseMetric maps the current escape-cycle phase to a numeric value on [0,1]
// for the "phase" schedule metric: PhaseEscape=0, PhaseGlassSolve=0.5,
// PhaseClean=1.
func (w *Wrapper) phaseMetric() float64 {
	switch w.phase {
	case PhaseEscape:
		return 0.0
	case PhaseGlassSolve:
		return 0.5
	case PhaseClean:
		return 1.0
	default:
		return 0.0
	}
}

// ensurePhaseWeights installs the mode weights for the current escape-cycle
// phase at startX, so the DLS solver's beforeMerit and bestMerit are computed
// with the correct (not stale) weight vector.  Called before each dls.Solve
// in Cycle.Run to prevent cross-phase merit mismatches when the schedule
// metric changes between phases (e.g. metric: phase).
func (w *Wrapper) ensurePhaseWeights() {
	if pe, ok := w.inner.(interface{ SetEscapePhase(float64) }); ok {
		pe.SetEscapePhase(w.phaseMetric())
	}
	if msu, ok := w.inner.(dls.MeritScheduleUpdater); ok {
		x := w.startX
		if x == nil {
			x = w.inner.InitialState()
		}
		msu.UpdateMeritWeights(x, 0)
	}
}

// InnerMerit evaluates the real (unescaped) merit at x, bypassing the
// escape-function bumps. The cycle reports every phase's before/after merit on
// this scale so an escape bump never shows up as an improvement.
func (w *Wrapper) InnerMerit(x []float64) float64 {
	// Settle the frozen pupil at x first. The grid terms are launched from the
	// config's entrance pupil, and the optimizer keeps the last settled pupil
	// until the next UpdatePupils; after a stall perturbation (or any step that
	// left the iterate far from the returned best point) that pupil belongs to
	// a different design and the reported merit is measured on a different
	// bundle. Reporting, acceptance and the store ranking must all read the
	// merit at x, not the merit of x under a stale pupil.
	if pu, ok := w.inner.(dls.PupilUpdater); ok {
		pu.UpdatePupils(x)
	}
	return w.inner.EvaluateMerit(x)
}
