package dls

import "github.com/onohiroki/rayweaver/internal/types"

const (
	MeritSpotRMS      = "spot_rms"
	MeritSpotRMST     = "spot_rms_t"
	MeritSpotRMSS     = "spot_rms_s"
	MeritSpotRMSWorst = "spot_rms_worst"
	MeritSpotWeighted = "spot_rms_weighted"
	MeritSpotEERadius = "spot_ee_radius"
	// MeritSoftSpotRMS is the smooth, margin-aware spot RMS (see soft_spot.go).
	MeritSoftSpotRMS = "soft_spot_rms"
	// MeritSpotFlatness / MeritSpotAstigmatism are the spot-slope
	// decomposition kinds (see internal/dls.SpotDecomp): the image-plane
	// displacement field d(rho) = A*rho is split into the radial part
	// (equivalent longitudinal focus shift of the field) and the traceless
	// symmetric part (astigmatic line-foci deviation), both reported in mm.
	MeritSpotFlatness    = "spot_flatness"
	MeritSpotAstigmatism = "spot_astigmatism"
)

// StatusInterrupted is the solver status returned when the Stop channel is
// closed mid-solve: the best point found so far is returned instead of a
// converged result.
const StatusInterrupted = "interrupted"

type VariableInfo struct {
	Name      string
	SurfaceID int
	GlassName string
	Param     string
	Min       float64
	Max       float64
}

type Result struct {
	BeforeMerit float64
	AfterMerit  float64
	Iterations  int
	Status      string
	Variables   []VariableState
	// AcceptedSteps counts the DLS iterations that actually reduced the merit.
	// Zero after a full run means the solver never moved.
	AcceptedSteps int
	// Diagnostic explains a stalled solve ("" when it made progress or
	// converged): how long the merit has been flat plus the worst Jacobian
	// conditioning seen, so the caller can report the cause instead of leaving
	// the user with a merit that never moved.
	Diagnostic string
	// RunStats aggregates per-iteration solver telemetry for callers that
	// report per-phase diagnostics (escape/pso cycle summaries).
	RunStats RunStats
}

type VariableState struct {
	Name      string
	SurfaceID int
	GlassName string
	Param     string
	Before    float64
	After     float64
}

type Options struct {
	MaxIter            int
	Mu                 float64
	Tol                float64
	Epsilon            float64
	NumRays            int
	ApertureMargin     float64
	MuConMax           float64
	Workers            int
	DisableStallEscape bool
	// StopOnStall is the local-optimisation policy: when stall escape is
	// disabled and no step improves the merit for 10 consecutive iterations,
	// stop with status converged_stalled instead of running on or injecting a
	// coarse restart kick. Global search belongs to escape/pso/seed.
	StopOnStall     bool
	EnableStallDone bool
	// CentralDiff uses central-difference Jacobian (2nd-order accurate) instead
	// of forward-difference (1st-order). Doubles the number of residual
	// evaluations per iteration but improves accuracy for tightly-coupled
	// variables (e.g. high-order aspheres, multi-element lenses).
	CentralDiff bool
	// BFGS enables BFGS-augmented LM: the damping term μI is replaced by
	// μ·B⁻¹ where B is the damped-BFGS inverse Hessian approximation. This
	// improves convergence in well-conditioned valleys where the Hessian has
	// strong anisotropy (typical for lens optimisation with many variables).
	// The inverse Hessian is updated after each accepted step using the
	// standard BFGS formula with damped update to maintain positive-
	// definiteness. O(n²) per update, O(n³) to invert via Cholesky — for
	// n ≤ 50 this is negligible relative to the Jacobian cost.
	BFGS bool
	// AdaptiveDamping configures per-variable adaptive damping. The solver
	// uses μD where D is a diagonal matrix derived from Jacobian sensitivity,
	// variable class, and accept/reject history. nil uses built-in class
	// defaults (curvature 1.5×, thickness 0.5×, asphere 3.0×, etc.).
	AdaptiveDamping *types.AdaptiveDampingConfig
	// StallWindowFrac is the fraction of MaxIter used as the stalled-early-stop
	// window (0 = default 20%, i.e. MaxIter/5, floor 50). Only consulted when
	// EnableStallDone is true.
	StallWindowFrac float64
	// StallRelTol is the relative best-merit improvement that must occur over
	// the stall window to keep the solver running (0 = default 1e-4). Only
	// consulted when EnableStallDone is true.
	StallRelTol float64
	Logger      Logger
	// Stop is an optional channel that, when closed, asks the solver to abort
	// as soon as possible (checked at the top of every iteration and inside
	// the Jacobian sweep and line search). On stop the solver returns the
	// best point found so far with Status "interrupted" instead of a converged
	// result. nil disables interruption.
	Stop <-chan struct{}
	// Diagnostics requests the base-evaluation diagnostic snapshot for each
	// iteration (passed to a CycleDiagnosticsLogger). When false the solver
	// takes the fast path and never calls the detailed evaluator hooks.
	Diagnostics bool
}

type ConstraintState struct {
	Residual float64
}

type Logger interface {
	LogIter(iter int, merit, improvement, stepNorm float64, variables []float64, constraints []ConstraintState)
	LogFinal(iter int, status string, merit float64, stepNorm float64, variables []float64, constraints []ConstraintState)
}

// ModeChangeLogger is an optional Logger capability: report when the dominant
// mode of a conditional merit schedule changes. Called once per DLS iteration
// only when the dominant mode (largest weight) transitions.
type ModeChangeLogger interface {
	LogModeChange(iter int, from, to string, weights map[string]float64, metric float64)
}

// AutoWeightLogger is an optional Logger capability: report the automatic
// merit-weight factors when they are initialised or updated.
type AutoWeightLogger interface {
	LogAutoWeights(iter int, mode string, terms []types.MeritAutoWeightTermResult)
}

// ConstraintChecker is an optional Model capability: report whether the model
// has any active constraints. When false the solver can skip
// ComputeConstraints entirely, avoiding a full applyVariables + surface sizing
// pass per variable per Jacobian iteration.
type ConstraintChecker interface {
	HasConstraints() bool
}

// JacobianScoper is an optional Model capability: bracket a Jacobian sweep.
// BeginJacobian is called once with the base physical x before the base
// residual and all finite-difference columns; EndJacobian is called once after
// the sweep completes. Models that implement it can cache per-iteration work
// done at the base point and skip it during the expensive column evaluations.
type JacobianScoper interface {
	BeginJacobian(x []float64)
	EndJacobian()
}

// hasModelConstraints reports whether the model has active constraints.
// When the model does not implement ConstraintChecker, the function returns
// true (conservative: assume constraints exist).
func hasModelConstraints(m Model) bool {
	if cc, ok := m.(ConstraintChecker); ok {
		return cc.HasConstraints()
	}
	return true
}

type Model interface {
	Variables() []VariableInfo
	InitialState() []float64
	EvaluateMerit(x []float64) float64
	ComputeResiduals(x []float64) []float64
	ComputeConstraints(x []float64) []float64
	Options() Options
}

// PupilUpdater is an optional Model capability: recompute the dynamic pupil
// (grid centring) at the current variable state before the next Jacobian
// column sweep. The solver calls it once per iteration at the current x, so the
// pupil moves between iterations while staying frozen within one iteration —
// the base-point and all finite-difference residual evaluations share the same
// pupil, keeping the Jacobian consistent. Models that do not implement it keep
// whatever grid centring they were constructed with.
type PupilUpdater interface {
	UpdatePupils(x []float64)
}

// FeasibilityRepairer is an optional Model capability: when the outermost
// field's rays no longer pass at x, return a repaired variable vector whose
// rays pass (changed=true). The solver calls it on the initial point, the
// current iterate at the top of each iteration, and each trial point before
// scoring; a repaired trial point becomes the accepted point when the line
// search accepts it. Models without this capability keep their normal search.
type FeasibilityRepairer interface {
	RepairFeasibility(x []float64) ([]float64, bool)
}

// MeritScheduleUpdater is an optional Model capability: recompute the smooth
// merit-blend weights at the current variable state before the next Jacobian
// column sweep. Like PupilUpdater, the solver calls it once per iteration at
// the current x, so the weights stay frozen within one iteration — the
// base-point and all finite-difference residual evaluations share the same
// weights, keeping the Jacobian consistent with the merit actually minimised.
// Models without a schedule keep the weights they were constructed with.
type MeritScheduleUpdater interface {
	UpdateMeritWeights(x []float64, iter int)
}

// RegionActiveUpdater is an optional Model capability: update the dynamic
// active set of inequality constraints at the current variable state before
// the next Jacobian column sweep. The solver calls it once per iteration at
// the current x, so the active set is frozen within one iteration — the
// base-point and all finite-difference residual evaluations share the same
// active constraint subset, keeping the Jacobian consistent. Models that do
// not implement it keep all constraints active (legacy behaviour).
type RegionActiveUpdater interface {
	UpdateRegionActiveSet(x []float64)
}

// FieldResolutionReporter is an optional Model capability: report every config
// field declared by image_height together with the field angle the model
// resolved at its start geometry and froze for the whole run, the height that
// angle delivers, and whether it delivers the declared one. A model freezes
// those angles when it is constructed, so the report is available before the
// search starts — the caller can warn about an unreachable field and record the
// resolution in the output document, instead of shipping a run whose merit
// measured a different field than the document declares. Models without
// image-height fields return an empty slice.
type FieldResolutionReporter interface {
	FieldResolutionDiagnostics() []types.FieldResolution
}

// FieldVerifier is an optional Model capability: re-measure the image-height
// fields at x (the frozen angles stay, the delivered height/resolved flag are
// refreshed). The solver itself never calls it; the end-of-run report does, so
// a document records what the solved geometry delivers rather than only what
// the start geometry promised.
type FieldVerifier interface {
	VerifyFieldResolutions(x []float64)
}

// ActiveConstraintIndices is an optional Model capability: return the indices
// of constraints that should be included in the augmented system. The solver
// calls this after UpdateRegionActiveSet to determine which constraints to
// treat as active in the normal equations. Models that do not implement it
// return nil, causing the solver to include all constraints (legacy behaviour).
type ActiveConstraintIndices interface {
	ActiveConstraintIndices() []int
}

// ConstraintMultipliers is an optional Model capability: read/write the
// Lagrange multipliers for the region-active constraints. The solver reads
// the current multipliers before building the augmented system and writes
// the updated multipliers after an accepted step. Models that do not
// implement it use the solver's internal lambda tracking (legacy behaviour).
type ConstraintMultipliers interface {
	ConstraintMultipliers() []float64
	SetConstraintMultipliers(lambdas []float64)
}

// DampingClassStats holds aggregated adaptive damping statistics for one
// variable class (curvature, thickness, asphere, etc.).
type DampingClassStats struct {
	Count  int     `json:"count"`
	DMean  float64 `json:"d_mean"`
	DMax   float64 `json:"d_max"`
	LfMean float64 `json:"lf_mean"`
}

// DampingSummary carries class-aggregated adaptive damping diagnostics for
// one DLS iteration, replacing the per-variable dump with a compact summary.
type DampingSummary struct {
	Classes map[string]DampingClassStats `json:"classes"`
	DMin    float64                      `json:"d_min"`
	DMax    float64                      `json:"d_max"`
	DMean   float64                      `json:"d_mean"`
}

// DampingLogger is an optional Logger capability: report class-aggregated
// adaptive damping diagnostics each iteration.
type DampingLogger interface {
	LogDamping(iter int, mu float64, ref float64, summary DampingSummary)
}
