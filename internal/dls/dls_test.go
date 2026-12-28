package dls

import (
	"math"
	"testing"
	"time"

	"github.com/onohiroki/rayweaver/internal/types"
)

func TestComputeSpotRMS(t *testing.T) {
	points := []IPoint{
		{X: 1.0, Y: 0.0, OK: true},
		{X: -1.0, Y: 0.0, OK: true},
		{X: 0.0, Y: 1.0, OK: true},
		{X: 0.0, Y: -1.0, OK: true},
	}
	rms := ComputeSpotRMS(points)
	expected := 1.0
	if math.Abs(rms-expected) > 1e-10 {
		t.Errorf("RMS = %v, want %v", rms, expected)
	}
}

func TestComputeSpotRMSAllFailed(t *testing.T) {
	points := []IPoint{
		{OK: false},
		{OK: false},
	}
	rms := ComputeSpotRMS(points)
	if rms != 1e6 {
		t.Errorf("RMS = %v, want 1e6 for all-failed points", rms)
	}
}

func TestBuildPath(t *testing.T) {
	surfaces := []types.Surface{
		{ID: 0},
		{ID: 1},
		{ID: 2},
	}
	path := BuildPath(surfaces)
	if len(path) != 3 || path[0] != 0 || path[1] != 1 || path[2] != 2 {
		t.Errorf("BuildPath = %v, want [0, 1, 2]", path)
	}
}

func TestSurfaceIndex(t *testing.T) {
	surfaces := []types.Surface{
		{ID: 1},
		{ID: 2},
		{ID: 3},
	}
	if SurfaceIndex(surfaces, 2) != 1 {
		t.Error("SurfaceIndex(surfaces, 2) != 1")
	}
	if SurfaceIndex(surfaces, 99) != -1 {
		t.Error("SurfaceIndex(surfaces, 99) should be -1")
	}
}

func TestSolveLinearSystem(t *testing.T) {
	H := [][]float64{
		{2, 0},
		{0, 2},
	}
	g := []float64{1, 1}
	x := solveLinearSystem(H, g)
	if x == nil {
		t.Fatal("solveLinearSystem returned nil")
	}
	if math.Abs(x[0]-0.5) > 1e-10 || math.Abs(x[1]-0.5) > 1e-10 {
		t.Errorf("solveLinearSystem = %v, want [0.5, 0.5]", x)
	}
}

func TestSanitize(t *testing.T) {
	if sanitize(math.NaN()) != 0 {
		t.Error("sanitize(NaN) should be 0")
	}
	if sanitize(math.Inf(1)) != 0 {
		t.Error("sanitize(+Inf) should be 0")
	}
	if sanitize(3.14) != 3.14 {
		t.Error("sanitize(3.14) should be 3.14")
	}
}

// polyModel is an n-dimensional Model whose residuals are nonlinear functions
// of every variable, so every Jacobian column is nontrivial.
type polyModel struct {
	n int
}

func (m polyModel) Variables() []VariableInfo {
	vs := make([]VariableInfo, m.n)
	for i := range vs {
		vs[i] = VariableInfo{Name: "x", Min: -2, Max: 2}
	}
	return vs
}

func (m polyModel) InitialState() []float64 {
	x := make([]float64, m.n)
	for i := range x {
		x[i] = 0.3
	}
	return x
}

func (m polyModel) Options() Options { return Options{MaxIter: 10} }

func (m polyModel) EvaluateMerit(x []float64) float64 {
	r := m.ComputeResiduals(x)
	s := 0.0
	for _, v := range r {
		s += v * v
	}
	return s
}

func (m polyModel) ComputeResiduals(x []float64) []float64 {
	// One residual per variable plus one coupled cross-term.
	r := make([]float64, m.n+1)
	for i := 0; i < m.n; i++ {
		r[i] = x[i]*x[i]*x[i] - 2*x[i]
	}
	cross := 0.0
	for i := 0; i < m.n; i++ {
		cross += x[i]
	}
	r[m.n] = cross * cross * 0.5
	return r
}

func (m polyModel) ComputeConstraints(x []float64) []float64 {
	c := make([]float64, m.n)
	for i := 0; i < m.n; i++ {
		c[i] = x[i] - 0.25
	}
	return c
}

// pupilRecordingModel implements PupilUpdater to verify the solver calls it
// once per iteration.
type pupilRecordingModel struct {
	polyModel
	updates [][]float64
}

func (m *pupilRecordingModel) UpdatePupils(x []float64) {
	m.updates = append(m.updates, append([]float64{}, x...))
}

// stallTrapModel returns a positive nonzero gradient at its initial point and
// a higher merit at every other point, so every DLS trial step is rejected
// with a nonzero step norm: the solver stalls without converging on gradient
// or step size. It exercises the local-only StopOnStall policy.
type stallTrapModel struct {
	stopOnStall bool
}

func (m stallTrapModel) Variables() []VariableInfo {
	return []VariableInfo{{Name: "x", Min: 0, Max: 1}}
}
func (m stallTrapModel) InitialState() []float64 { return []float64{0.5} }
func (m stallTrapModel) Options() Options {
	return Options{MaxIter: 50, Tol: 1e-9, DisableStallEscape: m.stopOnStall, StopOnStall: m.stopOnStall}
}
func (m stallTrapModel) EvaluateMerit(x []float64) float64 {
	r := m.ComputeResiduals(x)
	return r[0] * r[0]
}
func (m stallTrapModel) ComputeResiduals(x []float64) []float64 {
	if len(x) == 1 && x[0] == 0.5 {
		return []float64{1}
	}
	return []float64{2}
}
func (m stallTrapModel) ComputeConstraints([]float64) []float64 { return nil }

// TestSolveLocalOnlyStopsOnStall pins optimize's local-only stall contract:
// ten consecutive rejected iterations end converged_stalled with the starting
// point unchanged and the stall diagnostic populated, while the multistart
// mode (stopOnStall=false) keeps the deterministic stall-escape kick.
func TestSolveLocalOnlyStopsOnStall(t *testing.T) {
	local := Solve(stallTrapModel{stopOnStall: true})
	if local.Status != "converged_stalled" {
		t.Fatalf("local Status = %q, want converged_stalled", local.Status)
	}
	if local.AfterMerit != local.BeforeMerit {
		t.Errorf("local merit moved: before %v after %v, want unchanged", local.BeforeMerit, local.AfterMerit)
	}
	if len(local.Variables) != 1 || local.Variables[0].After != 0.5 {
		t.Errorf("local variables = %+v, want the untouched start 0.5", local.Variables)
	}
	if local.Diagnostic == "" {
		t.Error("local converged_stalled has empty Diagnostic, want the stall explanation")
	}
}

// TestSolveCallsPupilUpdaterPerIteration verifies that a Model implementing
// PupilUpdater has UpdatePupils invoked at the top of every DLS iteration with
// the physical (denormalised) variable vector.
func TestSolveCallsPupilUpdaterPerIteration(t *testing.T) {
	m := &pupilRecordingModel{polyModel: polyModel{n: 2}}
	res := Solve(m)

	if len(m.updates) < 1 {
		t.Fatalf("UpdatePupils never called")
	}
	// One extra call settles the pupil at the start point before the baseline
	// merit is measured, and one more settles it at the returned best point, so
	// the reference is once per iteration plus those two settles.
	if len(m.updates) < res.Iterations || len(m.updates) > res.Iterations+2 {
		t.Errorf("UpdatePupils called %d times, want %d..%d (once per iteration plus start/final settles)", len(m.updates), res.Iterations, res.Iterations+2)
	}
	for _, x := range m.updates {
		for _, xi := range x {
			if xi < 0 || xi > 1 {
				t.Errorf("UpdatePupils received x=%v outside the variable box", x)
			}
		}
	}
}

// jacobianScopeRecordingModel implements JacobianScoper to verify the solver
// brackets the Jacobian sweep exactly once, and that bracketing does not
// perturb the computed Jacobian or base residuals.
type jacobianScopeRecordingModel struct {
	polyModel
	begins int
	ends   int
	lastX  []float64
}

func (m *jacobianScopeRecordingModel) BeginJacobian(x []float64) {
	m.begins++
	m.lastX = append([]float64{}, x...)
}

func (m *jacobianScopeRecordingModel) EndJacobian() {
	m.ends++
}

func TestComputeJacobiansScopesSweepOnce(t *testing.T) {
	plain := polyModel{n: 4}
	scoped := &jacobianScopeRecordingModel{polyModel: polyModel{n: 4}}

	xNorm := []float64{0.1, 0.4, 0.7, 0.9}
	variables := plain.Variables()
	scales := make([]float64, len(variables))
	for i, v := range variables {
		scales[i] = v.Max - v.Min
	}

	JPlain, r0Plain, _, _ := computeJacobians(plain, xNorm, variables, scales, 1e-6, true, 1, nil)
	JScoped, r0Scoped, _, _ := computeJacobians(scoped, xNorm, variables, scales, 1e-6, true, 1, nil)

	if scoped.begins != 1 {
		t.Errorf("BeginJacobian called %d times, want 1", scoped.begins)
	}
	if scoped.ends != 1 {
		t.Errorf("EndJacobian called %d times, want 1", scoped.ends)
	}

	// BeginJacobian receives the physical (denormalised) variable vector.
	wantX := denormalize(xNorm, variables, scales)
	for i := range wantX {
		wantX[i] = sanitize(wantX[i])
	}
	for i := range wantX {
		if math.Abs(scoped.lastX[i]-wantX[i]) > 1e-12 {
			t.Errorf("BeginJacobian x[%d] = %v, want physical %v", i, scoped.lastX[i], wantX[i])
		}
	}

	// The bracket must not change the Jacobian or the base residuals.
	if len(JPlain) != len(JScoped) {
		t.Fatalf("Jacobian row count mismatch: %d vs %d", len(JPlain), len(JScoped))
	}
	for i := range JPlain {
		for j := range JPlain[i] {
			if math.Abs(JPlain[i][j]-JScoped[i][j]) > 1e-12 {
				t.Errorf("J[%d][%d] = %v (plain) vs %v (scoped)", i, j, JPlain[i][j], JScoped[i][j])
			}
		}
	}
	for i := range r0Plain {
		if math.Abs(r0Plain[i]-r0Scoped[i]) > 1e-12 {
			t.Errorf("r0[%d] = %v (plain) vs %v (scoped)", i, r0Plain[i], r0Scoped[i])
		}
	}
}

func TestComputeJacobiansParallelDeterminism(t *testing.T) {
	m := polyModel{n: 6}
	xNorm := []float64{0.1, 0.4, 0.7, 0.9, 0.2, 0.5}
	variables := m.Variables()
	scales := make([]float64, len(variables))
	for i, v := range variables {
		scales[i] = v.Max - v.Min
	}

	serialJ, serialR, serialJC, serialC := computeJacobians(m, xNorm, variables, scales, 1e-6, false, 1, nil)
	parJ, parR, parJC, parC := computeJacobians(m, xNorm, variables, scales, 1e-6, false, 4, nil)

	if !equalFloats(serialR, parR) {
		t.Errorf("residual baseline mismatch: %v vs %v", serialR, parR)
	}
	if !equalFloats(serialC, parC) {
		t.Errorf("constraint baseline mismatch: %v vs %v", serialC, parC)
	}
	if !equalMatrices(serialJ, parJ) {
		t.Errorf("residual Jacobian mismatch:\nserial=%v\nparallel=%v", serialJ, parJ)
	}
	if !equalMatrices(serialJC, parJC) {
		t.Errorf("constraint Jacobian mismatch:\nserial=%v\nparallel=%v", serialJC, parJC)
	}
}

// noConstraintModel is a polyModel that claims to have no constraints via
// ConstraintChecker. ComputeConstraints is never expected to be called.
type noConstraintModel struct {
	polyModel
	constraintCalls int
}

func (m *noConstraintModel) HasConstraints() bool { return false }

func (m *noConstraintModel) ComputeConstraints(x []float64) []float64 {
	m.constraintCalls++
	panic("ComputeConstraints called despite HasConstraints()=false")
}

// TestSolveSkipsConstraintsWhenNone verifies that when the model reports
// HasConstraints()=false, the solver never calls ComputeConstraints during
// the entire solve (initial eval, Jacobian base, and every Jacobian column).
func TestSolveSkipsConstraintsWhenNone(t *testing.T) {
	m := &noConstraintModel{polyModel: polyModel{n: 3}}
	_ = Solve(m)
	if m.constraintCalls != 0 {
		t.Errorf("ComputeConstraints called %d times, want 0", m.constraintCalls)
	}
}

// TestComputeJacobiansSkipsConstraints verifies computeJacobians does not
// call ComputeConstraints when the model reports no constraints.
func TestComputeJacobiansSkipsConstraints(t *testing.T) {
	m := &noConstraintModel{polyModel: polyModel{n: 3}}
	xNorm := []float64{0.3, 0.5, 0.7}
	variables := m.Variables()
	scales := make([]float64, len(variables))
	for i, v := range variables {
		scales[i] = v.Max - v.Min
	}
	J_opt, r, J_con, c := computeJacobians(m, xNorm, variables, scales, 1e-6, false, 1, nil)
	if m.constraintCalls != 0 {
		t.Errorf("ComputeConstraints called %d times, want 0", m.constraintCalls)
	}
	if len(c) != 0 {
		t.Errorf("constraint baseline len = %d, want 0", len(c))
	}
	if len(J_con) != 0 {
		t.Errorf("constraint Jacobian len = %d, want 0", len(J_con))
	}
	if len(J_opt) == 0 {
		t.Error("residual Jacobian is empty")
	}
	_ = r
}

func equalFloats(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func equalMatrices(a, b [][]float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !equalFloats(a[i], b[i]) {
			return false
		}
	}
	return true
}

func TestComputeJacobiansCentralDiff(t *testing.T) {
	m := polyModel{n: 4}
	xNorm := []float64{0.2, 0.5, 0.8, 0.3}
	variables := m.Variables()
	scales := make([]float64, len(variables))
	for i, v := range variables {
		scales[i] = v.Max - v.Min
	}

	// Serial central diff
	fwdJ, _, _, _ := computeJacobians(m, xNorm, variables, scales, 1e-6, false, 1, nil)
	ctrJ, _, _, _ := computeJacobians(m, xNorm, variables, scales, 1e-6, true, 1, nil)

	// Central diff should be more accurate than forward diff.
	// Both must produce finite values.
	for i := range ctrJ {
		for j := range ctrJ[i] {
			if math.IsNaN(ctrJ[i][j]) || math.IsInf(ctrJ[i][j], 0) {
				t.Errorf("central Jacobian[%d][%d] = %v, want finite", i, j, ctrJ[i][j])
			}
		}
	}

	// Central and forward should be close for smooth functions (but not identical
	// since forward is O(ε) and central is O(ε²)).
	if !equalMatrices(fwdJ, ctrJ) {
		// Expected: they differ slightly due to different truncation error orders.
		// Verify the difference is small.
		for i := range fwdJ {
			for j := range fwdJ[i] {
				diff := math.Abs(fwdJ[i][j] - ctrJ[i][j])
				if diff > 0.1 {
					t.Errorf("forward vs central Jacobian[%d][%d] differ by %v (too large)", i, j, diff)
				}
			}
		}
	}
}

func TestComputeJacobiansCentralDiffParallel(t *testing.T) {
	m := polyModel{n: 6}
	xNorm := []float64{0.1, 0.4, 0.7, 0.9, 0.2, 0.5}
	variables := m.Variables()
	scales := make([]float64, len(variables))
	for i, v := range variables {
		scales[i] = v.Max - v.Min
	}

	serialJ, serialR, serialJC, serialC := computeJacobians(m, xNorm, variables, scales, 1e-6, true, 1, nil)
	parJ, parR, parJC, parC := computeJacobians(m, xNorm, variables, scales, 1e-6, true, 4, nil)

	if !equalFloats(serialR, parR) {
		t.Errorf("central diff residual baseline mismatch")
	}
	if !equalFloats(serialC, parC) {
		t.Errorf("central diff constraint baseline mismatch")
	}
	if !equalMatrices(serialJ, parJ) {
		t.Errorf("central diff Jacobian mismatch between serial and parallel")
	}
	if !equalMatrices(serialJC, parJC) {
		t.Errorf("central diff constraint Jacobian mismatch")
	}
}

// bfgsModel is a simple quadratic bowl that converges superlinearly with BFGS.
type bfgsModel struct {
	n int
}

func (m bfgsModel) Variables() []VariableInfo {
	vs := make([]VariableInfo, m.n)
	for i := range vs {
		vs[i] = VariableInfo{Name: "x", Min: -5, Max: 5}
	}
	return vs
}

func (m bfgsModel) InitialState() []float64 {
	x := make([]float64, m.n)
	for i := range x {
		x[i] = 3.0
	}
	return x
}

func (m bfgsModel) Options() Options { return Options{MaxIter: 50} }

func (m bfgsModel) EvaluateMerit(x []float64) float64 {
	r := m.ComputeResiduals(x)
	s := 0.0
	for _, v := range r {
		s += v * v
	}
	return s
}

func (m bfgsModel) ComputeResiduals(x []float64) []float64 {
	r := make([]float64, m.n)
	for i := range x {
		r[i] = x[i] * (1.0 + 0.1*float64(i)) // anisotropic scaling
	}
	return r
}

func (m bfgsModel) ComputeConstraints(x []float64) []float64 { return nil }

func TestSolveBFGSConverges(t *testing.T) {
	m := bfgsModel{n: 4}
	res := Solve(m)

	if res.AfterMerit > 1e-6 {
		t.Errorf("BFGS: AfterMerit = %v, want < 1e-6", res.AfterMerit)
	}
	if res.Status != "converged" && res.Status != "converged_gradient" && res.Status != "converged_stalled" {
		t.Errorf("BFGS: Status = %q, want converged", res.Status)
	}
}

func TestBFGSUpdateBasic(t *testing.T) {
	B := [][]float64{{2, 0}, {0, 2}}
	s := []float64{0.1, 0.2}
	y := []float64{0.3, 0.4}

	ok := bfgsUpdate(B, s, y)
	if !ok {
		t.Fatal("bfgsUpdate returned false for positive curvature")
	}

	// B should remain symmetric.
	if math.Abs(B[0][1]-B[1][0]) > 1e-10 {
		t.Errorf("BFGS B not symmetric: B[0][1]=%v, B[1][0]=%v", B[0][1], B[1][0])
	}

	// B should remain positive-definite (check diagonal > 0).
	if B[0][0] <= 0 || B[1][1] <= 0 {
		t.Errorf("BFGS B diagonal non-positive: [%v, %v]", B[0][0], B[1][1])
	}
}

func TestBFGSUpdateSkipsNonPositiveCurvature(t *testing.T) {
	B0 := [][]float64{{1, 0}, {0, 1}}
	B := make([][]float64, 2)
	for i := range B {
		B[i] = make([]float64, 2)
		copy(B[i], B0[i])
	}

	// y^T·s < 0 → skip
	s := []float64{1, 0}
	y := []float64{-1, 0}
	ok := bfgsUpdate(B, s, y)
	if ok {
		t.Error("bfgsUpdate should return false for non-positive curvature")
	}
	// B should be unchanged.
	for i := range B {
		for j := range B[i] {
			if math.Abs(B[i][j]-B0[i][j]) > 1e-15 {
				t.Errorf("B was modified despite non-positive curvature")
			}
		}
	}
}

func TestInvertB(t *testing.T) {
	B := [][]float64{{4, 1}, {1, 3}}
	BInv, ok := invertB(B)
	if !ok {
		t.Fatal("invertB returned false for SPD matrix")
	}
	// Verify B·B⁻¹ ≈ I.
	for i := 0; i < 2; i++ {
		for j := 0; j < 2; j++ {
			sum := 0.0
			for k := 0; k < 2; k++ {
				sum += B[i][k] * BInv[k][j]
			}
			want := 0.0
			if i == j {
				want = 1.0
			}
			if math.Abs(sum-want) > 1e-6 {
				t.Errorf("(B·B⁻¹)[%d][%d] = %v, want %v", i, j, sum, want)
			}
		}
	}
}

// interruptibleModel is a shallow bowl whose residuals have tiny gradients.
// Once the solver reaches the second iteration, UpdatePupils blocks on the
// Stop channel, so the solve cannot run ahead of a test closing it — the
// interrupt is reached deterministically regardless of goroutine scheduling.
type interruptibleModel struct {
	stop chan struct{}
	iter int
}

func (m *interruptibleModel) Variables() []VariableInfo {
	return []VariableInfo{
		{Name: "x", Min: 0, Max: 1},
		{Name: "y", Min: 0, Max: 1},
	}
}

func (m *interruptibleModel) InitialState() []float64 { return []float64{0.3, 0.3} }

func (m *interruptibleModel) Options() Options {
	return Options{MaxIter: 100000, Tol: 1e-14, Stop: m.stop}
}

func (m *interruptibleModel) UpdatePupils(x []float64) {
	m.iter++
	// The solver settles the pupil once before the baseline merit, so the
	// second call is the first iteration's: block from the third on, when at
	// least one descent step has already been accepted.
	if m.iter >= 3 && m.stop != nil {
		<-m.stop // pause the solve mid-descent until the test interrupts it
	}
}

func (m *interruptibleModel) ComputeResiduals(x []float64) []float64 {
	r := make([]float64, len(x))
	for i := range x {
		r[i] = (x[i] - 0.5) * 1e-4
	}
	return r
}

func (m *interruptibleModel) ComputeConstraints(x []float64) []float64 { return nil }

func (m *interruptibleModel) EvaluateMerit(x []float64) float64 {
	r := m.ComputeResiduals(x)
	s := 0.0
	for _, v := range r {
		s += v * v
	}
	return s
}

// TestSolveInterruptedReturnsBestSoFar verifies that closing the Stop channel
// mid-solve aborts the solver with Status "interrupted" while still returning
// the best point found so far.
func TestSolveInterruptedReturnsBestSoFar(t *testing.T) {
	stop := make(chan struct{})
	m := &interruptibleModel{stop: stop}
	done := make(chan Result, 1)
	go func() { done <- Solve(m) }()

	// The model blocks at iteration 2 until Stop is closed, so a tiny delay
	// guarantees we interrupt a solve that has already completed a descent step.
	<-time.After(5 * time.Millisecond)
	close(stop)

	select {
	case res := <-done:
		if res.Status != StatusInterrupted {
			t.Fatalf("Status = %q, want %q", res.Status, StatusInterrupted)
		}
		if res.Iterations <= 0 {
			t.Fatalf("Iterations = %d, want > 0 (interrupted mid-descent)", res.Iterations)
		}
		if len(res.Variables) != 2 {
			t.Fatalf("len(Variables) = %d, want 2", len(res.Variables))
		}
		for _, vs := range res.Variables {
			if math.IsNaN(vs.After) || vs.After < 0 || vs.After > 1 {
				t.Fatalf("best-so-far After=%v outside the variable box", vs.After)
			}
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Solve did not return after Stop was closed")
	}
}

// TestSolveUninterruptedNeverStops verifies that a nil Stop channel leaves the
// solver running to its normal termination.
func TestSolveUninterruptedNeverStops(t *testing.T) {
	m := &interruptibleModel{stop: nil}
	res := Solve(m)
	if res.Status == StatusInterrupted {
		t.Fatal("nil Stop channel must not produce an interrupted status")
	}
}
