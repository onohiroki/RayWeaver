package dls

import "github.com/onohiroki/rayweaver/internal/diag"

// DetailedEvaluator is an optional Model capability: evaluate the residual
// vector together with a named diagnostic snapshot from the same ray traces.
// The solver calls it for the base point of an iteration only, and only when
// Options.Diagnostics is set. Models without it keep the fast path.
type DetailedEvaluator interface {
	EvaluateDetailed(x []float64) ([]float64, diag.Evaluation)
}

// DetailedConstraintEvaluator is an optional Model capability: evaluate the
// constraint residuals together with their measured values, metadata and
// bounds. The solver fills the active-set/multiplier/penalty fields.
type DetailedConstraintEvaluator interface {
	ComputeConstraintsDetailed(x []float64) ([]float64, []diag.Constraint)
}

// ConditioningDiag is the Jacobian conditioning of one iteration plus the
// worst values seen so far in the solve. Names are variable names.
type ConditioningDiag struct {
	MinColRatio      float64  `json:"min_col_ratio"`
	MinColVar        string   `json:"min_col_var,omitempty"`
	MaxAbsCos        float64  `json:"max_abs_cos"`
	DupVars          []string `json:"dup_vars,omitempty"`
	WorstMinColRatio float64  `json:"worst_min_col_ratio,omitempty"`
	WorstMinColVar   string   `json:"worst_min_col_var,omitempty"`
	WorstMaxAbsCos   float64  `json:"worst_max_abs_cos,omitempty"`
	WorstDupVars     []string `json:"worst_dup_vars,omitempty"`
	SingularCount    int      `json:"singular_count,omitempty"`
}

// ConstraintDiagState is the solver-side state of one constraint at the base
// point of the iteration (aligned with ComputeConstraints output order).
type ConstraintDiagState struct {
	Active bool
	Lambda float64
	Mu     float64
}

// IterationStats is the solver-level per-iteration telemetry passed to an
// optional CycleDiagnosticsLogger. It is captured from values the solver
// already computes, so logging it does not add ray traces.
type IterationStats struct {
	Iter               int                   `json:"iter"`
	Accepted           bool                  `json:"accepted"`
	MeritBefore        float64               `json:"merit_before"`
	MeritAfter         float64               `json:"merit_after"`
	BestMerit          float64               `json:"best_merit"`
	ConstraintPenalty  float64               `json:"constraint_penalty,omitempty"`
	LineSearchTries    int                   `json:"line_search_tries"`
	Alpha              float64               `json:"alpha"`
	StepNorm           float64               `json:"step_norm"`
	AppliedStepNorm    float64               `json:"applied_step_norm"`
	StepClamped        bool                  `json:"step_clamped,omitempty"`
	ActualReduction    float64               `json:"actual_reduction"`
	PredictedReduction float64               `json:"predicted_reduction"`
	Rho                float64               `json:"rho"`
	MuBefore           float64               `json:"mu_before"`
	MuAfter            float64               `json:"mu_after"`
	GradientNorm       float64               `json:"gradient_norm"`
	Singular           bool                  `json:"singular,omitempty"`
	FrozenAtBounds     []string              `json:"frozen_at_bounds,omitempty"`
	ConstraintStates   []ConstraintDiagState `json:"-"`
	Conditioning       ConditioningDiag      `json:"jacobian"`
	Evals              int                   `json:"evals,omitempty"`
	JacobianMS         float64               `json:"jacobian_ms,omitempty"`
	LineSearchMS       float64               `json:"line_search_ms,omitempty"`
}

// RunStats is the aggregate solver summary attached to Result so callers can
// report per-phase diagnostics without parsing log events.
type RunStats struct {
	AcceptedSteps    int      `json:"accepted_steps"`
	RejectedSteps    int      `json:"rejected_steps"`
	SingularCount    int      `json:"singular_count"`
	Evaluations      int      `json:"evaluations"`
	FinalMu          float64  `json:"final_mu"`
	WorstMinColRatio float64  `json:"worst_min_col_ratio,omitempty"`
	WorstMinColVar   string   `json:"worst_min_col_var,omitempty"`
	WorstMaxAbsCos   float64  `json:"worst_max_abs_cos,omitempty"`
	WorstDupVars     []string `json:"worst_dup_vars,omitempty"`
}

// CycleDiagnosticsLogger is an optional Logger capability: receive the solver
// stats and the base-point diagnostic evaluation once per iteration, after the
// legacy LogIter call.
type CycleDiagnosticsLogger interface {
	LogCycleDiagnostics(iter int, stats IterationStats, eval diag.Evaluation)
}
