// Package diag holds JSON-ready diagnostic records shared by the DLS solver,
// the optimiser and the command-layer run streams. It depends only on the
// standard library so every internal package can import it without cycles.
package diag

// Evaluation is the per-cycle point snapshot captured from the same base
// evaluation the solver already performs (no extra ray traces for terms,
// constraints or merit-grid survival).
type Evaluation struct {
	Terms       []Term       `json:"terms,omitempty"`
	Penalties   Penalties    `json:"penalties"`
	Fields      []Field      `json:"fields,omitempty"`
	Constraints []Constraint `json:"constraints,omitempty"`
	Schedule    *Schedule    `json:"schedule,omitempty"`
	Solves      *Solves      `json:"solves,omitempty"`
}

// Term is one scheduled merit term at the evaluation point.
type Term struct {
	Config          string  `json:"config,omitempty"`
	Source          string  `json:"source,omitempty"`
	Mode            string  `json:"mode,omitempty"`
	Kind            string  `json:"kind"`
	Field           int     `json:"field"`
	Wavelength      float64 `json:"wavelength,omitempty"`
	Value           float64 `json:"value"`
	Target          float64 `json:"target"`
	Weight          float64 `json:"weight"`
	AutoFactor      float64 `json:"auto_factor,omitempty"`
	EffectiveWeight float64 `json:"effective_weight"`
	Residual        float64 `json:"residual"`
	Contribution    float64 `json:"contribution"`
	Share           float64 `json:"share,omitempty"`
}

// Penalties mirrors the named non-term merit contributions.
type Penalties struct {
	SurfaceGap      float64 `json:"surface_gap"`
	GlassHull       float64 `json:"glass_hull"`
	GlassAttraction float64 `json:"glass_attraction"`
}

// GridSurvival is one traced pupil grid's survival count.
type GridSurvival struct {
	Wavelength float64 `json:"wavelength,omitempty"`
	Kind       string  `json:"kind,omitempty"`
	Valid      int     `json:"valid"`
	Total      int     `json:"total"`
	Ratio      float64 `json:"ratio"`
	Threshold  float64 `json:"threshold,omitempty"`
	Pass       *bool   `json:"pass,omitempty"`
}

// FailureReasons is the per-field ray-loss histogram from a diagnostic trace.
type FailureReasons struct {
	Aperture int `json:"aperture"`
	TIR      int `json:"tir"`
	Missed   int `json:"missed"`
	Other    int `json:"other"`
}

// Margin is the worst signed soft margin of one field.
type Margin struct {
	MM      float64 `json:"mm"`
	Quality string  `json:"quality,omitempty"`
	Surface int     `json:"surface,omitempty"`
}

// Field is one config field's ray-survival picture.
type Field struct {
	Config         string          `json:"config,omitempty"`
	Field          int             `json:"field"`
	AngleDeg       float64         `json:"angle_deg,omitempty"`
	MeritGrid      []GridSurvival  `json:"merit_grid,omitempty"`
	Prescribed     *GridSurvival   `json:"prescribed,omitempty"`
	FailureReasons *FailureReasons `json:"failure_reasons,omitempty"`
	WorstMargin    *Margin         `json:"worst_margin,omitempty"`
}

// ConstraintBound carries the applicable bound/target fields of a constraint.
type ConstraintBound struct {
	Target    *float64 `json:"target,omitempty"`
	Lower     *float64 `json:"lower,omitempty"`
	Upper     *float64 `json:"upper,omitempty"`
	BandWidth float64  `json:"band_width,omitempty"`
	Softness  float64  `json:"softness,omitempty"`
}

// Constraint is one constraint's measured state at the evaluation point.
type Constraint struct {
	Index          int              `json:"index"`
	ID             string           `json:"id"`
	Config         string           `json:"config,omitempty"`
	Kind           string           `json:"kind"`
	Measure        string           `json:"measure"`
	Field          int              `json:"field,omitempty"`
	Surface        int              `json:"surface,omitempty"`
	BackSurface    int              `json:"back_surface,omitempty"`
	Wavelength     float64          `json:"wavelength,omitempty"`
	DeclaredActive bool             `json:"declared_active"`
	RegionActive   bool             `json:"region_active"`
	Lambda         float64          `json:"lambda"`
	Mu             float64          `json:"mu"`
	Weight         float64          `json:"weight,omitempty"`
	Value          float64          `json:"value"`
	Bound          *ConstraintBound `json:"bound,omitempty"`
	Error          float64          `json:"error"`
	Residual       float64          `json:"residual"`
	Penalty        float64          `json:"penalty,omitempty"`
	Violated       bool             `json:"violated"`
	RelViolation   float64          `json:"rel_violation,omitempty"`
}

// Schedule is the merit-schedule / automatic-weight state.
type Schedule struct {
	Mode          string             `json:"mode,omitempty"`
	Metric        string             `json:"metric,omitempty"`
	MetricValue   float64            `json:"metric_value,omitempty"`
	Weights       map[string]float64 `json:"weights,omitempty"`
	AutoMode      string             `json:"auto_mode,omitempty"`
	AutoShare     string             `json:"auto_share,omitempty"`
	AutoFactorMin float64            `json:"auto_factor_min,omitempty"`
	AutoFactorMax float64            `json:"auto_factor_max,omitempty"`
	GlassPhase    bool               `json:"glass_phase,omitempty"`
}

// BackFocusInfo reports the back-focus hard solve state.
type BackFocusInfo struct {
	Method        string   `json:"method,omitempty"`
	ShiftMM       float64  `json:"shift_mm,omitempty"`
	FieldsUsed    int      `json:"fields_used,omitempty"`
	FieldsDropped []string `json:"fields_dropped,omitempty"`
	Failures      int      `json:"failures,omitempty"`
	FailuresDelta int      `json:"failures_delta,omitempty"`
}

// RecoveryInfo reports outermost-field recovery counters (per-cycle deltas when
// Delta is populated).
type RecoveryInfo struct {
	Attempts int `json:"attempts,omitempty"`
	Repairs  int `json:"repairs,omitempty"`
	Steps    int `json:"steps,omitempty"`
	Failed   int `json:"failed,omitempty"`
}

// Solves reports in-run hard-solve state.
type Solves struct {
	BackFocus        *BackFocusInfo `json:"back_focus,omitempty"`
	MaxFieldRecovery *RecoveryInfo  `json:"max_field_recovery,omitempty"`
	PowerSolve       bool           `json:"power_solve,omitempty"`
}
