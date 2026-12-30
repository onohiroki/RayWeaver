package dls

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/diag"
)

type diagPolyModel struct {
	logger      Logger
	diagnostics bool
}

func (m diagPolyModel) Variables() []VariableInfo {
	return []VariableInfo{{Name: "alpha", Min: -2, Max: 2}, {Name: "beta", Min: -2, Max: 2}}
}
func (m diagPolyModel) InitialState() []float64 { return []float64{0.4, -0.3} }
func (m diagPolyModel) Options() Options {
	return Options{MaxIter: 12, Mu: 0.1, Tol: 1e-8, Epsilon: 1e-7, Logger: m.logger, Diagnostics: m.diagnostics}
}
func (m diagPolyModel) ComputeResiduals(x []float64) []float64 {
	return []float64{x[0]*x[0] - 0.2, x[1]*x[1] - 0.1, x[0]*x[1] - 0.05}
}
func (m diagPolyModel) EvaluateMerit(x []float64) float64 {
	s := 0.0
	for _, r := range m.ComputeResiduals(x) {
		s += r * r
	}
	return s
}
func (m diagPolyModel) ComputeConstraints(x []float64) []float64 {
	return []float64{x[0] - 0.1}
}
func (m diagPolyModel) EvaluateDetailed(x []float64) ([]float64, diag.Evaluation) {
	r := m.ComputeResiduals(x)
	return r, diag.Evaluation{
		Terms:  []diag.Term{{Config: "c1", Kind: "spot_rms", Field: 0, Value: 1, Target: 0, Weight: 1, EffectiveWeight: 1, Contribution: 1}},
		Fields: []diag.Field{{Config: "c1", Field: 0, Prescribed: &diag.GridSurvival{Valid: 1, Total: 2, Ratio: 0.5}}},
	}
}
func (m diagPolyModel) ComputeConstraintsDetailed(x []float64) ([]float64, []diag.Constraint) {
	c := m.ComputeConstraints(x)
	return c, []diag.Constraint{{
		ID: "c0", Config: "c1", Kind: "inequality_lower", Measure: "efl",
		DeclaredActive: true, Value: 1, Error: c[0], Residual: c[0],
	}}
}

type diagCaptureLogger struct {
	iters []IterationStats
	evals []diag.Evaluation
}

func (l *diagCaptureLogger) LogIter(int, float64, float64, float64, []float64, []ConstraintState) {
}
func (l *diagCaptureLogger) LogFinal(int, string, float64, float64, []float64, []ConstraintState) {
}
func (l *diagCaptureLogger) LogCycleDiagnostics(iter int, stats IterationStats, eval diag.Evaluation) {
	l.iters = append(l.iters, stats)
	l.evals = append(l.evals, eval)
}

func TestCycleDiagnosticsCaptureWithoutChangingSolve(t *testing.T) {
	off := Solve(diagPolyModel{})
	cap := &diagCaptureLogger{}
	on := Solve(diagPolyModel{logger: cap, diagnostics: true})

	if off.Status != on.Status || off.Iterations != on.Iterations {
		t.Fatalf("status/iterations changed with diagnostics: off=%s/%d on=%s/%d", off.Status, off.Iterations, on.Status, on.Iterations)
	}
	if math.Abs(off.BeforeMerit-on.BeforeMerit) > 1e-15 || math.Abs(off.AfterMerit-on.AfterMerit) > 1e-15 {
		t.Fatalf("merit changed with diagnostics: off=%v/%v on=%v/%v", off.BeforeMerit, off.AfterMerit, on.BeforeMerit, on.AfterMerit)
	}
	for i := range off.Variables {
		if math.Abs(off.Variables[i].After-on.Variables[i].After) > 1e-15 {
			t.Fatalf("variable %d changed with diagnostics", i)
		}
	}
	if len(cap.iters) == 0 || len(cap.evals) != len(cap.iters) {
		t.Fatalf("captured %d stats and %d evals, want equal and > 0", len(cap.iters), len(cap.evals))
	}
	s := cap.iters[0]
	if s.Iter != 1 || s.Evals == 0 {
		t.Errorf("first stats = %+v, want iter 1 and evals > 0", s)
	}
	if s.MuAfter == 0 || s.Rho == 0 {
		t.Errorf("first stats missing mu/rho: %+v", s)
	}
	if s.Conditioning.MinColVar == "" && s.Conditioning.MinColRatio != 0 {
		t.Errorf("conditioning missing variable name: %+v", s.Conditioning)
	}
	if len(cap.evals[0].Terms) != 1 || len(cap.evals[0].Fields) != 1 {
		t.Fatalf("detailed evaluation missing term/field: %+v", cap.evals[0])
	}
	if len(cap.evals[0].Constraints) != 1 {
		t.Fatalf("detailed constraints = %+v, want 1", cap.evals[0].Constraints)
	}
	c := cap.evals[0].Constraints[0]
	if c.ID != "c0" || !c.RegionActive || c.Lambda == 0 && c.Residual == 0 {
		t.Errorf("constraint detail = %+v, want populated solver state", c)
	}
	if c.Penalty < 0 {
		t.Errorf("constraint penalty = %v, want >= 0", c.Penalty)
	}
	if on.RunStats.Evaluations <= 0 || on.RunStats.AcceptedSteps <= 0 {
		t.Errorf("RunStats = %+v, want populated", on.RunStats)
	}
}
