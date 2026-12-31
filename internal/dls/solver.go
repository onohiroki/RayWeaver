package dls

import (
	"fmt"
	"math"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/onohiroki/rayweaver/internal/diag"
	"github.com/onohiroki/rayweaver/internal/types"
)

const (
	defaultMaxIter = 100
	defaultMu      = 1e-2
	defaultTol     = 1e-6
	defaultEpsilon = 1e-6
)

func Solve(m Model) Result {
	opts := m.Options()
	if opts.MaxIter <= 0 {
		opts.MaxIter = defaultMaxIter
	}
	if opts.Tol <= 0 {
		opts.Tol = defaultTol
	}
	if opts.Epsilon <= 0 {
		opts.Epsilon = defaultEpsilon
	}
	if opts.NumRays <= 0 {
		opts.NumRays = 64
	}
	if opts.ApertureMargin <= 0 {
		opts.ApertureMargin = 2.0
	}
	if opts.MuConMax <= 0 {
		opts.MuConMax = 100.0
	}
	if opts.Workers <= 0 {
		opts.Workers = runtime.GOMAXPROCS(0)
	}

	variables := m.Variables()
	nVars := len(variables)

	scales := make([]float64, nVars)
	for i, v := range variables {
		scales[i] = v.Max - v.Min
		if scales[i] <= 0 {
			scales[i] = 1.0
		}
	}

	xPhys0 := m.InitialState()
	xNorm := make([]float64, nVars)
	for i := range xPhys0 {
		xNorm[i] = (xPhys0[i] - variables[i].Min) / scales[i]
	}

	repairer, _ := m.(FeasibilityRepairer)
	repairPoint := func(xPhys []float64) ([]float64, []float64, bool) {
		if repairer == nil {
			return xPhys, nil, false
		}
		rx, changed := repairer.RepairFeasibility(xPhys)
		if !changed || len(rx) != nVars {
			return xPhys, nil, false
		}
		rxCopy := make([]float64, nVars)
		rn := make([]float64, nVars)
		for j := 0; j < nVars; j++ {
			if variables[j].Max <= variables[j].Min {
				rn[j] = 0
				rxCopy[j] = variables[j].Min
				continue
			}
			n := (rx[j] - variables[j].Min) / scales[j]
			if math.IsNaN(n) || math.IsInf(n, 0) {
				return xPhys, nil, false
			}
			if n < 0 {
				n = 0
			} else if n > 1 {
				n = 1
			}
			rn[j] = n
			rxCopy[j] = denormValue(j, n, variables, scales)
		}
		return rxCopy, rn, true
	}
	if rx, rn, ok := repairPoint(xPhys0); ok {
		xPhys0 = rx
		copy(xNorm, rn)
	}

	hasConstraints := hasModelConstraints(m)
	var c0 []float64
	if hasConstraints {
		c0 = m.ComputeConstraints(xPhys0)
	}
	nCon := len(c0)

	lambdas := make([]float64, nCon)
	cPrev := make([]float64, nCon)
	copy(cPrev, c0)
	// Per-constraint penalty weight. Each constraint's penalty grows
	// independently so a satisfiable constraint is enforced tightly while an
	// infeasible one can be relaxed (see below) instead of dominating the
	// merit and freezing the solve.
	muConJ := make([]float64, nCon)
	for j := range muConJ {
		muConJ[j] = 0.01
	}

	// allActive is the full set of constraint indices [0..nCon).
	// activeIndices is set per-iteration by the RegionActiveUpdater (or
	// defaults to allActive for legacy behaviour).
	allActive := make([]int, nCon)
	for j := 0; j < nCon; j++ {
		allActive[j] = j
	}

	// Settle the model's frozen state at the start point before the baseline
	// merit is measured. The loop below settles it at the top of every
	// iteration; without the same call here the baseline was evaluated with an
	// unresolved pupil (Z=0) on a system with an explicit stop, so the first
	// step was accepted against a merit that had nothing to do with the design
	// and the solve could leave a good starting point.
	if pu, ok := m.(PupilUpdater); ok {
		pu.UpdatePupils(xPhys0)
	}

	merit := m.EvaluateMerit(xPhys0)
	if hasConstraints {
		merit += sumConstraintTerms(c0, allActive, lambdas, muConJ)
	}
	beforeMerit := merit

	mu := opts.Mu
	if mu <= 0 {
		mu = defaultMu
	}

	bestXNorm := make([]float64, nVars)
	copy(bestXNorm, xNorm)
	bestMerit := merit

	var lastDelta []float64
	status := "max_iterations"
	totalIter := 0
	consecStall := 0
	noImprove := 0

	bestKnownNorm := make([]float64, nVars)
	copy(bestKnownNorm, xNorm)

	bestMeritWindowAgo := bestMerit
	lastCheckIter := 0
	// Stall bookkeeping for the end-of-run diagnostic.
	acceptedSteps := 0
	rejectedSteps := 0
	totalEvals := 0
	lastImproveIter := 0
	singularCount := 0
	cond := jacobianConditioning{minNormRatio: 1.0, minNormIdx: -1, dupA: -1, dupB: -1}
	stallWindowFrac := opts.StallWindowFrac
	if stallWindowFrac <= 0 {
		stallWindowFrac = 0.2
	}
	stallWindow := int(float64(opts.MaxIter) * stallWindowFrac)
	if stallWindow < 50 {
		stallWindow = 50
	}
	stallRelTol := opts.StallRelTol
	if stallRelTol <= 0 {
		stallRelTol = 1e-4
	}

	// BFGS state: inverse Hessian approximation B (n×n). Initialised to I
	// (equivalent to standard LM). Updated after each accepted step using the
	// damped BFGS formula. The normal equations use μ·B⁻¹ instead of μI.
	var bfgsB [][]float64
	var bfgsPrevX, bfgsPrevG []float64
	if opts.BFGS {
		bfgsB = make([][]float64, nVars)
		for i := range bfgsB {
			bfgsB[i] = make([]float64, nVars)
			bfgsB[i][i] = 1.0
		}
	}

	// Adaptive damping state: per-variable diagonal D built from Jacobian
	// sensitivity, variable class, and accept/reject history. Always active;
	// a nil YAML config uses the built-in class defaults.
	adDampingCfg := opts.AdaptiveDamping
	if adDampingCfg == nil {
		defaultCfg := types.AdaptiveDampingConfig{}
		adDampingCfg = &defaultCfg
	}
	adaptiveState := NewAdaptiveDampingState(nVars)

	for totalIter = 0; totalIter < opts.MaxIter; totalIter++ {
		if stopped(opts.Stop) {
			status = StatusInterrupted
			break
		}
		xPhys := denormalize(xNorm, variables, scales)
		if rx, rn, ok := repairPoint(xPhys); ok {
			xPhys = rx
			copy(xNorm, rn)
		}
		if pu, ok := m.(PupilUpdater); ok {
			pu.UpdatePupils(xPhys)
		}
		if msu, ok := m.(MeritScheduleUpdater); ok {
			msu.UpdateMeritWeights(xPhys, totalIter)
		}
		// Region active set update: let the model decide which inequality
		// constraints are active at the current x. The active set is frozen
		// for the rest of this iteration (Jacobian + line search).
		activeIndices := allActive // default: include all constraints
		// Sync lambdas from the model (the model may have updated them
		// externally, e.g. during the previous iteration's write-back).
		if cmp, ok := m.(ConstraintMultipliers); ok {
			if ml := cmp.ConstraintMultipliers(); len(ml) == nCon {
				copy(lambdas, ml)
			}
		}
		if ra, ok := m.(RegionActiveUpdater); ok {
			ra.UpdateRegionActiveSet(xPhys)
			if aci, ok := m.(ActiveConstraintIndices); ok {
				if idx := aci.ActiveConstraintIndices(); len(idx) > 0 {
					activeIndices = idx
				}
			}
		}
		if stopped(opts.Stop) {
			status = StatusInterrupted
			break
		}
		diagLogger, _ := opts.Logger.(CycleDiagnosticsLogger)
		muBefore := mu
		// Snapshot the constraint state at the base point before the step
		// updates lambdas/muConJ; the base evaluation details describe this
		// point, so the logged constraint states must belong to it too.
		var baseActive []bool
		var baseLambda, baseMu []float64
		if hasConstraints {
			baseActive = make([]bool, nCon)
			for _, j := range activeIndices {
				if j >= 0 && j < nCon {
					baseActive[j] = true
				}
			}
			baseLambda = append([]float64(nil), lambdas...)
			baseMu = append([]float64(nil), muConJ...)
		}
		jacStart := time.Now()
		J_opt, r_opt, J_con, c_con, baseEval, jacEvals := computeJacobiansDetailed(m, xNorm, variables, scales, opts.Epsilon, opts.CentralDiff, opts.Workers, opts.Stop, opts.Diagnostics && diagLogger != nil)
		jacMS := float64(time.Since(jacStart).Microseconds()) / 1000.0
		totalEvals += jacEvals
		if stopped(opts.Stop) {
			status = StatusInterrupted
			break
		}

		// Refresh the current merit from the base residuals just evaluated with
		// the freshly settled pupil (UpdatePupils above may have moved grid
		// centring and a dependent stop diameter). The inherited merit was the
		// previous iteration's trial value, measured with the previous pupil;
		// comparing the new trial against that stale scalar made the line
		// search accept/reject on mismatched geometry and left AfterMerit
		// disagreeing with the final breakdown.
		merit = 0
		for _, ri := range r_opt {
			merit += ri * ri
		}
		baseConstraintPenalty := 0.0
		if hasConstraints {
			baseConstraintPenalty = nonMutatingConstraintPenalty(c_con, activeIndices, baseLambda, baseMu)
			merit += baseConstraintPenalty
		}
		baseMerit := merit

		J, r := J_opt, r_opt
		if hasConstraints {
			// Filter to active constraints only for the augmented system.
			// This is the core of the Region Active Method: only constraints
			// in the active set are treated as equality constraints in the
			// DLS subproblem.
			if len(activeIndices) < nCon {
				J, r = buildAugmentedActive(J_opt, r_opt, J_con, c_con, lambdas, muConJ, activeIndices)
			} else {
				J, r = buildAugmented(J_opt, r_opt, J_con, c_con, lambdas, muConJ)
			}
		}

		g := make([]float64, nVars)
		for j := 0; j < nVars; j++ {
			sum := 0.0
			for i := 0; i < len(r); i++ {
				sum += J[i][j] * r[i]
			}
			g[j] = sum
		}

		// BFGS update: use the step s = x_new - x_old and gradient change
		// y = g_new - g_old. prevX/prevG were saved at the END of the
		// previous iteration (before the step was applied there), so s and
		// y are computed from the correct pairs.
		if opts.BFGS && bfgsB != nil && bfgsPrevX != nil {
			s := make([]float64, nVars)
			y := make([]float64, nVars)
			for j := 0; j < nVars; j++ {
				s[j] = xNorm[j] - bfgsPrevX[j]
				y[j] = g[j] - bfgsPrevG[j]
			}
			bfgsUpdate(bfgsB, s, y)
		}

		// Save pre-step x and g for the next iteration's BFGS update.
		// Must happen AFTER Jacobian/g computation but BEFORE the line
		// search modifies xNorm.
		if opts.BFGS {
			if bfgsPrevX == nil {
				bfgsPrevX = make([]float64, nVars)
				bfgsPrevG = make([]float64, nVars)
			}
			copy(bfgsPrevX, xNorm)
			copy(bfgsPrevG, g)
		}

		H := make([][]float64, nVars)
		hDiag := make([]float64, nVars)
		for j := 0; j < nVars; j++ {
			H[j] = make([]float64, nVars)
			for k := 0; k < nVars; k++ {
				sum := 0.0
				for i := 0; i < len(r); i++ {
					sum += J[i][j] * J[i][k]
				}
				H[j][k] = sum
			}
			hDiag[j] = H[j][j]
		}
		// Record the conditioning of the undamped normal equations now: the
		// damping added below would mask it.
		condDiag := cond.observe(H, nVars, variables)
		if opts.BFGS && bfgsB != nil {
			// BFGS-augmented LM: replace μI with μ·B⁻¹.
			// B⁻¹ is the Hessian approximation from the BFGS update.
			if BInv, ok := invertB(bfgsB); ok {
				for j := 0; j < nVars; j++ {
					for k := 0; k < nVars; k++ {
						H[j][k] += mu * BInv[j][k]
					}
				}
			} else {
				// Fallback to adaptive damping if B is not positive-definite.
				diag := adaptiveState.BuildDiagonal(hDiag, variables, *adDampingCfg)
				for j := 0; j < nVars; j++ {
					H[j][j] += mu * diag[j]
				}
			}
		} else {
			diag := adaptiveState.BuildDiagonal(hDiag, variables, *adDampingCfg)
			for j := 0; j < nVars; j++ {
				H[j][j] += mu * diag[j]
			}
		}

		negG := make([]float64, nVars)
		for j := 0; j < nVars; j++ {
			negG[j] = -g[j]
		}

		gNorm := 0.0
		for j := 0; j < nVars; j++ {
			gNorm += g[j] * g[j]
		}
		gradientNorm := math.Sqrt(gNorm)
		if gradientNorm < opts.Tol {
			status = "converged_gradient"
			break
		}

		frozen := make([]bool, nVars)
		for j := 0; j < nVars; j++ {
			if (xNorm[j] < 1e-8 && g[j] >= 0) || (xNorm[j] > 1-1e-8 && g[j] <= 0) {
				frozen[j] = true
			}
		}
		frozenNames := make([]string, 0, 2)
		for j := 0; j < nVars; j++ {
			if frozen[j] {
				if j < len(variables) {
					frozenNames = append(frozenNames, variables[j].Name)
				}
				for k := 0; k < nVars; k++ {
					H[j][k] = 0
					H[k][j] = 0
				}
				H[j][j] = 1
				negG[j] = 0
			}
		}

		delta := solveLinearSystem(H, negG)
		if delta == nil {
			// Singular normal equations: double the damping and retry. Counted
			// for the stall diagnostic — a solve that can only ever hit this
			// path never moves and used to leave no trace at all.
			singularCount++
			mu *= 2.0
			if diagLogger != nil {
				singStats := IterationStats{
					Iter:              totalIter + 1,
					Accepted:          false,
					MeritBefore:       baseMerit,
					MeritAfter:        merit,
					BestMerit:         bestMerit,
					ConstraintPenalty: baseConstraintPenalty,
					StepNorm:          0,
					AppliedStepNorm:   0,
					MuBefore:          muBefore,
					MuAfter:           mu,
					GradientNorm:      gradientNorm,
					Singular:          true,
					FrozenAtBounds:    frozenNames,
					Conditioning:      condDiag,
					Evals:             jacEvals,
					JacobianMS:        jacMS,
				}
				singStats.Conditioning.SingularCount = singularCount
				logIterationDiagnostics(diagLogger, totalIter+1, singStats, baseEval, c_con, baseActive, baseLambda, baseMu)
			}
			continue
		}

		stepBeforeClamp := 0.0
		for _, d := range delta {
			stepBeforeClamp += d * d
		}
		stepBeforeClamp = math.Sqrt(stepBeforeClamp)
		stepClamped := false
		if stepBeforeClamp > 0.5 {
			backoff := 0.5 / stepBeforeClamp
			for j := 0; j < nVars; j++ {
				delta[j] *= backoff
			}
			stepClamped = true
		}

		xNormNew := make([]float64, nVars)
		for j := 0; j < nVars; j++ {
			xNormNew[j] = xNorm[j] + delta[j]
		}

		for j := 0; j < nVars; j++ {
			xNormNew[j] = sanitize(xNormNew[j])
			if xNormNew[j] < 0 {
				xNormNew[j] = 0
			} else if xNormNew[j] > 1 {
				xNormNew[j] = 1
			}
		}

		xPhysNew := denormalize(xNormNew, variables, scales)
		if rx, rn, ok := repairPoint(xPhysNew); ok {
			xPhysNew = rx
			copy(xNormNew, rn)
		}

		lineSearchStart := time.Now()
		lineTries := 0
		alphaUsed := 1.0
		trialEvals := 1
		meritNew := m.EvaluateMerit(xPhysNew)
		var cNew []float64
		if hasConstraints {
			cNew = m.ComputeConstraints(xPhysNew)
			meritNew += sumConstraintTerms(cNew, activeIndices, lambdas, muConJ)
		}

		actualReduction := merit - meritNew
		lineAccepted := actualReduction > 0

		lineStopped := false
		if actualReduction <= 0 {
			dirDeriv := 0.0
			for j := 0; j < nVars; j++ {
				dirDeriv += g[j] * delta[j]
			}

			alpha := 1.0
			for k := 0; k < 8; k++ {
				if stopped(opts.Stop) {
					lineStopped = true
					break
				}
				alpha *= 0.5
				lineTries++
				trialEvals++
				xTestNorm := make([]float64, nVars)
				for j := 0; j < nVars; j++ {
					xTestNorm[j] = xNorm[j] + alpha*delta[j]
				}
				for j := 0; j < nVars; j++ {
					xTestNorm[j] = sanitize(xTestNorm[j])
					if xTestNorm[j] < 0 {
						xTestNorm[j] = 0
					} else if xTestNorm[j] > 1 {
						xTestNorm[j] = 1
					}
				}

				xTestPhys := denormalize(xTestNorm, variables, scales)
				if rx, rn, ok := repairPoint(xTestPhys); ok {
					xTestPhys = rx
					copy(xTestNorm, rn)
				}
				meritTest := m.EvaluateMerit(xTestPhys)
				var cTest []float64
				if hasConstraints {
					cTest = m.ComputeConstraints(xTestPhys)
					meritTest += sumConstraintTerms(cTest, activeIndices, lambdas, muConJ)
				}

				if meritTest <= merit+1e-4*alpha*dirDeriv {
					xNormNew = xTestNorm
					xPhysNew = xTestPhys
					meritNew = meritTest
					cNew = cTest
					actualReduction = merit - meritNew
					alphaUsed = alpha
					lineAccepted = true
					break
				}

				if alpha < 1e-3 {
					break
				}
			}
		}
		if !lineAccepted {
			alphaUsed = 0
		}
		lineSearchMS := float64(time.Since(lineSearchStart).Microseconds()) / 1000.0
		totalEvals += trialEvals

		if lineStopped {
			status = StatusInterrupted
			break
		}

		halfDeltaHDelta := 0.0
		for j := 0; j < nVars; j++ {
			sum := 0.0
			for k := 0; k < nVars; k++ {
				sum += H[j][k] * delta[k]
			}
			halfDeltaHDelta += delta[j] * sum
		}
		normDelta := 0.0
		for _, d := range delta {
			normDelta += d * d
		}
		predictedReduction := 0.5*halfDeltaHDelta + 0.5*mu*normDelta

		rho := 1.0
		if predictedReduction > 1e-20 {
			rho = actualReduction / predictedReduction
		} else if predictedReduction < -1e-20 {
			rho = -1.0
		}

		if rho > 0.25 {
			mu *= math.Max(1.0/3.0, 1.0-(2.0*rho-1.0)*(2.0*rho-1.0)*(2.0*rho-1.0))
		} else {
			mu *= 2.0
		}

		appliedStepNorm := 0.0
		if actualReduction > 0 {
			for j := 0; j < nVars; j++ {
				d := xNormNew[j] - xNorm[j]
				appliedStepNorm += d * d
			}
			appliedStepNorm = math.Sqrt(appliedStepNorm)
			copy(xNorm, xNormNew)
			merit = meritNew
			if hasConstraints && cNew != nil {
				// Update Lagrange multipliers only for active constraints.
				// Inactive constraints keep their current lambda (0 for
				// freshly deactivated, or the stored value from the model
				// for previously-active ones).
				for _, j := range activeIndices {
					if j < len(cNew) {
						lambdas[j] += muConJ[j] * cNew[j]
					}
				}
				for j, cj := range cNew {
					// Enforce harder when this constraint's violation persists
					// or grows on an accepted step.
					if math.Abs(cj) > 0.25*math.Abs(cPrev[j]) && math.Abs(cj) > 1e-4 {
						muConJ[j] *= 10.0
						if muConJ[j] > opts.MuConMax {
							muConJ[j] = opts.MuConMax
						}
					}
				}
				// Write back updated lambdas to the model so it can track
				// them across iterations (region-active state).
				if cmp, ok := m.(ConstraintMultipliers); ok {
					cmp.SetConstraintMultipliers(lambdas)
				}
				copy(cPrev, cNew)
			}
			if merit < bestMerit {
				bestMerit = merit
				copy(bestXNorm, xNorm)
				copy(bestKnownNorm, xNorm)
			}
			acceptedSteps++
			lastImproveIter = totalIter
			adaptiveState.OnAccepted(delta, variables, *adDampingCfg)
		} else {
			rejectedSteps++
			adaptiveState.OnRejected(g, delta, variables, *adDampingCfg)
		}

		stepNorm := math.Sqrt(normDelta)
		lastDelta = delta

		if opts.Logger != nil {
			currVars := make([]float64, nVars)
			for i := range nVars {
				currVars[i] = denormValue(i, xNorm[i], variables, scales)
			}
			var constr []ConstraintState
			if hasConstraints {
				constr = make([]ConstraintState, len(cPrev))
				for j, cj := range cPrev {
					constr[j] = ConstraintState{Residual: cj}
				}
			}
			opts.Logger.LogIter(totalIter+1, merit, actualReduction, stepNorm, currVars, constr)
		}

		if dl, ok := opts.Logger.(DampingLogger); ok {
			summary := buildDampingSummary(variables, adaptiveState)
			dl.LogDamping(totalIter+1, mu, adaptiveState.lastRef, summary)
		}

		if diagLogger != nil {
			condDiag.SingularCount = singularCount
			stats := IterationStats{
				Iter:               totalIter + 1,
				Accepted:           actualReduction > 0,
				MeritBefore:        baseMerit,
				MeritAfter:         merit,
				BestMerit:          bestMerit,
				ConstraintPenalty:  baseConstraintPenalty,
				LineSearchTries:    lineTries,
				Alpha:              alphaUsed,
				StepNorm:           stepNorm,
				AppliedStepNorm:    appliedStepNorm,
				StepClamped:        stepClamped,
				ActualReduction:    actualReduction,
				PredictedReduction: predictedReduction,
				Rho:                rho,
				MuBefore:           muBefore,
				MuAfter:            mu,
				GradientNorm:       gradientNorm,
				FrozenAtBounds:     frozenNames,
				Conditioning:       condDiag,
				Evals:              jacEvals + trialEvals,
				JacobianMS:         jacMS,
				LineSearchMS:       lineSearchMS,
			}
			logIterationDiagnostics(diagLogger, totalIter+1, stats, baseEval, c_con, baseActive, baseLambda, baseMu)
		}

		if actualReduction > 0 {
			consecStall = 0
		} else {
			consecStall++
		}

		// Converge when the merit has not improved over a window and the step
		// is small, and only while every non-relaxed constraint is satisfied
		// (a plateau from an infeasible constraint keeps constraints violated,
		// so it does not converge prematurely; the constraint is relaxed in
		// the stall-escape below and the objective then gets optimised).
		if stepNorm < opts.Tol {
			constraintsOK := true
			if hasConstraints {
				for _, cj := range cPrev {
					if math.Abs(cj) > 1e-4 {
						constraintsOK = false
						break
					}
				}
			}
			if merit >= bestMerit && constraintsOK {
				noImprove++
			} else {
				noImprove = 0
			}
			if noImprove >= 8 && constraintsOK {
				status = "converged"
				break
			}
		}

		// Local-optimisation policy (the optimize command): once the local
		// DLS step stops improving for 10 iterations, stop and report the
		// stalled local minimum. Do not inject a coarse restart kick here:
		// multistart/global search belongs to optimize's escape/pso/seed
		// companions, which opt out of this stop policy.
		if opts.StopOnStall && opts.DisableStallEscape && consecStall >= 10 {
			status = "converged_stalled"
			break
		}

		// Stall escape: when stuck for many iterations, perturb the state and
		// reset damping. A plateau can be caused by an unsatisfiable constraint
		// (its penalty dominates the merit with no descent direction), a
		// vignetting discontinuity, or a degenerate spot evaluation.
		if consecStall >= 10 && totalIter < opts.MaxIter-10 && !opts.DisableStallEscape {
			// Reset to best known state before perturbing (the merit of the
			// perturbed state is recomputed below).
			copy(xNorm, bestKnownNorm)

			// Deterministic pseudo-random perturbation (±10% of normalized range)
			for j := 0; j < nVars; j++ {
				perturb := float64((totalIter+1)*(j+1)%53) / 53.0
				xNorm[j] += (perturb - 0.5) * 0.2
			}
			for j := 0; j < nVars; j++ {
				if xNorm[j] < 0 {
					xNorm[j] = 0
				} else if xNorm[j] > 1 {
					xNorm[j] = 1
				}
			}

			xPhys := denormalize(xNorm, variables, scales)
			if rx, rn, ok := repairPoint(xPhys); ok {
				xPhys = rx
				copy(xNorm, rn)
			}

			// The perturbed point is a new base point for the next iteration:
			// re-settle the dynamic pupil / dependent stop diameter before
			// measuring its merit, otherwise the jump is scored with the old
			// iterate's iris (and the next iteration starts from a mismatch).
			if pu, ok := m.(PupilUpdater); ok {
				pu.UpdatePupils(xPhys)
			}
			meritNew := m.EvaluateMerit(xPhys)
			if hasConstraints {
				cNew := m.ComputeConstraints(xPhys)
				copy(cPrev, cNew)
				meritNew += sumConstraintTerms(cNew, activeIndices, lambdas, muConJ)
			}
			merit = meritNew

			mu = opts.Mu
			consecStall = 0

			if merit < bestMerit {
				bestMerit = merit
				copy(bestKnownNorm, xNorm)
			}
		}

		if stopped(opts.Stop) {
			status = StatusInterrupted
			break
		}

		// When stall escape is disabled (e.g. by the escape-function wrapper),
		// a plateau with no improvement will run to max_iterations. Detect
		// this by checking whether the best merit has stalled over a generous
		// window relative to the total budget and stop early, returning the
		// best point recorded so far. EnableStallDone lets callers opt out
		// (e.g. the clean re-optimisation phase keeps the full budget so a
		// slow late-stage improvement is not cut off).
		if opts.DisableStallEscape && opts.EnableStallDone && totalIter-lastCheckIter >= stallWindow {
			if lastCheckIter > 0 {
				denom := math.Abs(bestMerit)
				if denom < 1e-10 {
					denom = 1e-10
				}
				rel := math.Abs(bestMerit-bestMeritWindowAgo) / denom
				if rel < stallRelTol {
					status = "converged_stalled"
					break
				}
			}
			bestMeritWindowAgo = bestMerit
			lastCheckIter = totalIter
		}
	}

	iterations := totalIter
	if status == "converged" || status == "converged_gradient" || status == "converged_stalled" {
		iterations = totalIter + 1
	}

	// Settle the model's dynamic pupil / dependent stop diameter at the best
	// point that will actually be returned, then re-measure its merit. The
	// pupil was last settled at the last iterated/trial state; returning the
	// old bestMerit with bestX already mismatched the saved document once the
	// aperture/stop was variable-dependent, and a trial merit accepted with the
	// previous frozen iris can differ from the true merit at bestX.
	if pu, ok := m.(PupilUpdater); ok {
		bestXPhys := denormalize(bestXNorm, variables, scales)
		pu.UpdatePupils(bestXPhys)
		// Constrained runs keep the augmented-Lagrangian merit recorded by the
		// solve: recomputing it with the final multipliers can change the
		// penalty of an already-accepted point (and break the Before/After
		// contract). Unconstrained merits are the objective itself, so
		// re-measuring at the settled best point is exact.
		if !hasConstraints {
			bestMerit = m.EvaluateMerit(bestXPhys)
		}
	}

	diagnostic := ""
	if status == "max_iterations" || (status == "converged_stalled" && opts.StopOnStall) {
		stalledIters := totalIter - lastImproveIter
		switch {
		case status == "converged_stalled":
			diagnostic = stallDiagnostic(stalledIters, iterations, bestMerit, variables, cond, singularCount)
		case acceptedSteps == 0 && totalIter >= 5:
			diagnostic = stallDiagnostic(totalIter, iterations, bestMerit, variables, cond, singularCount)
		case stalledIters >= stallWindow:
			diagnostic = stallDiagnostic(stalledIters, iterations, bestMerit, variables, cond, singularCount)
		}
	}

	if opts.Logger != nil {
		finalVars := make([]float64, nVars)
		for i := range nVars {
			finalVars[i] = denormValue(i, bestXNorm[i], variables, scales)
		}
		finalStepNorm := 0.0
		if lastDelta != nil {
			for _, d := range lastDelta {
				finalStepNorm += d * d
			}
			finalStepNorm = math.Sqrt(finalStepNorm)
		}
		var constr []ConstraintState
		if hasConstraints {
			constr = make([]ConstraintState, len(cPrev))
			for j, cj := range cPrev {
				constr[j] = ConstraintState{Residual: cj}
			}
		}
		opts.Logger.LogFinal(iterations, status, bestMerit, finalStepNorm, finalVars, constr)
	}

	vars := make([]VariableState, len(variables))
	for i, vi := range variables {
		vars[i] = VariableState{
			Name:  vi.Name,
			Param: vi.Param,
			After: denormValue(i, bestXNorm[i], variables, scales),
		}
	}

	runStats := RunStats{
		AcceptedSteps: acceptedSteps,
		RejectedSteps: rejectedSteps,
		SingularCount: singularCount,
		Evaluations:   totalEvals,
		FinalMu:       mu,
	}
	if cond.minNormIdx >= 0 {
		runStats.WorstMinColRatio = cond.minNormRatio
		if cond.minNormIdx < len(variables) {
			runStats.WorstMinColVar = variables[cond.minNormIdx].Name
		}
	}
	if cond.dupA >= 0 && cond.dupB >= 0 {
		runStats.WorstMaxAbsCos = cond.maxAbsCos
		if cond.dupA < len(variables) && cond.dupB < len(variables) {
			runStats.WorstDupVars = []string{variables[cond.dupA].Name, variables[cond.dupB].Name}
		}
	}

	return Result{
		BeforeMerit:   beforeMerit,
		AfterMerit:    bestMerit,
		Iterations:    iterations,
		Status:        status,
		Variables:     vars,
		AcceptedSteps: acceptedSteps,
		Diagnostic:    diagnostic,
		RunStats:      runStats,
	}
}

// jacobianConditioning is the worst conditioning seen over a solve, read off
// the undamped normal-equation matrix H = JᵀJ.
type jacobianConditioning struct {
	// minNormRatio is the smallest column norm relative to the largest; values
	// near 0 mark a variable the merit barely responds to.
	minNormRatio float64
	minNormIdx   int
	// maxAbsCos is the largest |cos| between two columns; values near 1 mark
	// near-duplicate variables (equal seed curvatures in a cemented group).
	maxAbsCos float64
	dupA      int
	dupB      int
}

// conditioningMeasurement is one iteration's conditioning statistics.
type conditioningMeasurement struct {
	minNormRatio float64
	minNormIdx   int
	maxAbsCos    float64
	dupA         int
	dupB         int
	valid        bool
}

// measureConditioning computes the undamped-normal-equation conditioning for
// one H = JᵀJ product. It is the shared read of record and observe so the two
// always agree.
func measureConditioning(H [][]float64, n int) conditioningMeasurement {
	m := conditioningMeasurement{
		minNormRatio: 1.0,
		minNormIdx:   -1,
		dupA:         -1,
		dupB:         -1,
	}
	if n == 0 {
		return m
	}
	norms := make([]float64, n)
	maxNorm := 0.0
	for j := 0; j < n; j++ {
		if d := H[j][j]; d > 0 {
			norms[j] = math.Sqrt(d)
		}
		if norms[j] > maxNorm {
			maxNorm = norms[j]
		}
	}
	if maxNorm <= 0 {
		return m
	}
	m.valid = true
	for j := 0; j < n; j++ {
		r := 0.0
		if norms[j] > 0 {
			r = norms[j] / maxNorm
		}
		if r < m.minNormRatio {
			m.minNormRatio, m.minNormIdx = r, j
		}
	}
	for j := 0; j < n; j++ {
		if norms[j] <= 0 {
			continue
		}
		for k := j + 1; k < n; k++ {
			if norms[k] <= 0 {
				continue
			}
			cos := math.Abs(H[j][k] / (norms[j] * norms[k]))
			if cos > m.maxAbsCos {
				m.maxAbsCos, m.dupA, m.dupB = cos, j, k
			}
		}
	}
	return m
}

func (c *jacobianConditioning) fold(m conditioningMeasurement) {
	if !m.valid {
		return
	}
	if m.minNormRatio < c.minNormRatio {
		c.minNormRatio, c.minNormIdx = m.minNormRatio, m.minNormIdx
	}
	if m.maxAbsCos > c.maxAbsCos {
		c.maxAbsCos, c.dupA, c.dupB = m.maxAbsCos, m.dupA, m.dupB
	}
}

// record folds one iteration's normal equations into the worst-so-far
// conditioning. H's diagonal is the squared column norm of J and its
// off-diagonals the column inner products, so both statistics fall out of the
// H = JᵀJ product the solver has already computed — no second pass over J.
func (c *jacobianConditioning) record(H [][]float64, n int) {
	c.fold(measureConditioning(H, n))
}

// observe folds one iteration and returns both the current iteration's
// conditioning and the cumulative worst values, with variable names.
func (c *jacobianConditioning) observe(H [][]float64, n int, vars []VariableInfo) ConditioningDiag {
	m := measureConditioning(H, n)
	c.fold(m)
	name := func(idx int) string {
		if idx >= 0 && idx < len(vars) {
			return vars[idx].Name
		}
		return ""
	}
	out := ConditioningDiag{
		MinColRatio: m.minNormRatio,
		MinColVar:   name(m.minNormIdx),
		MaxAbsCos:   m.maxAbsCos,
	}
	if m.dupA >= 0 && m.dupB >= 0 {
		out.DupVars = []string{name(m.dupA), name(m.dupB)}
	}
	if c.minNormIdx >= 0 {
		out.WorstMinColRatio = c.minNormRatio
		out.WorstMinColVar = name(c.minNormIdx)
	}
	if c.dupA >= 0 && c.dupB >= 0 {
		out.WorstMaxAbsCos = c.maxAbsCos
		out.WorstDupVars = []string{name(c.dupA), name(c.dupB)}
	}
	return out
}

// logIterationDiagnostics fills the solver-side constraint state/penalty into
// the base evaluation snapshot and forwards the iteration to the optional
// diagnostics logger.
func logIterationDiagnostics(l CycleDiagnosticsLogger, iter int, stats IterationStats, eval diag.Evaluation, cCon []float64, active []bool, lambdas, muCon []float64) {
	if len(eval.Constraints) == 0 && len(cCon) > 0 {
		eval.Constraints = make([]diag.Constraint, len(cCon))
	}
	if len(eval.Constraints) == len(cCon) {
		for j := range eval.Constraints {
			c := &eval.Constraints[j]
			c.Index = j
			c.Residual = cCon[j]
			if j < len(active) {
				c.RegionActive = active[j]
			}
			if j < len(lambdas) {
				c.Lambda = lambdas[j]
			}
			if j < len(muCon) {
				c.Mu = muCon[j]
			}
			if c.RegionActive && j < len(lambdas) && j < len(muCon) {
				term := lambdas[j]*cCon[j] + 0.5*muCon[j]*cCon[j]*cCon[j]
				if term < 0 {
					term = 0.5 * muCon[j] * cCon[j] * cCon[j]
				}
				c.Penalty = term
			} else {
				c.Penalty = 0
			}
		}
	}
	if len(active) > 0 {
		stats.ConstraintStates = make([]ConstraintDiagState, len(active))
		for j := range active {
			stats.ConstraintStates[j] = ConstraintDiagState{Active: active[j]}
			if j < len(lambdas) {
				stats.ConstraintStates[j].Lambda = lambdas[j]
			}
			if j < len(muCon) {
				stats.ConstraintStates[j].Mu = muCon[j]
			}
		}
	}
	l.LogCycleDiagnostics(iter, stats, eval)
}

// stallDiagnostic explains a stalled solve: how long the merit has been flat
// plus whatever conditioning defect was observed, and what to try. It is the
// "no improving step" message the solver never used to produce — the merit just
// stayed put and the run reported max_iterations with no cause.
func stallDiagnostic(stalledIters, iterations int, bestMerit float64, variables []VariableInfo, cond jacobianConditioning, singularCount int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "no step improved the merit in the last %d of %d iterations (merit %.6g)", stalledIters, iterations, bestMerit)
	if cond.minNormIdx >= 0 && cond.minNormIdx < len(variables) && cond.minNormRatio < 1e-6 {
		fmt.Fprintf(&b, "; variable %q has a near-zero Jacobian column (%.1e of the largest)", variables[cond.minNormIdx].Name, cond.minNormRatio)
	}
	if cond.dupA >= 0 && cond.dupB >= 0 && cond.dupA < len(variables) && cond.dupB < len(variables) && cond.maxAbsCos > 0.999 {
		fmt.Fprintf(&b, "; variables %q and %q are nearly parallel (|cos| = %.4f)", variables[cond.dupA].Name, variables[cond.dupB].Name, cond.maxAbsCos)
	}
	if singularCount > 0 {
		fmt.Fprintf(&b, "; the damped normal equations were singular on %d iteration(s)", singularCount)
	}
	b.WriteString("; try optimization.central_diff or optimization.bfgs, raise optimization.mu, or break a symmetric seed")
	return b.String()
}

// computeJacobians evaluates the finite-difference Jacobian of the residuals
// and constraints with respect to every variable. Each perturbed evaluation
// writes a distinct column of J_opt/J_con, so the loop is embarrassingly
// parallel and produces bit-identical results regardless of worker count.
//
// When centralDiff is true, central differences are used:
//
//	J[i][j] = (r(x+ε·e_j) - r(x-ε·e_j)) / (2ε)
//
// Otherwise, forward differences are used:
//
//	J[i][j] = (r(x+ε·e_j) - r(x)) / ε
func computeJacobians(m Model, xNorm []float64, variables []VariableInfo, scales []float64, epsilon float64, centralDiff bool, workers int, stop <-chan struct{}) ([][]float64, []float64, [][]float64, []float64) {
	Jopt, r0, Jcon, c0, _, _ := computeJacobiansDetailed(m, xNorm, variables, scales, epsilon, centralDiff, workers, stop, false)
	return Jopt, r0, Jcon, c0
}

// computeJacobiansDetailed is computeJacobians with optional base-point
// diagnostic capture. It returns the same Jacobian/residual/constraint values
// (bit-identical for the same inputs) plus the detailed base evaluation and
// the number of residual evaluations performed.
func computeJacobiansDetailed(m Model, xNorm []float64, variables []VariableInfo, scales []float64, epsilon float64, centralDiff bool, workers int, stop <-chan struct{}, collectDetail bool) ([][]float64, []float64, [][]float64, []float64, diag.Evaluation, int) {
	nVars := len(xNorm)
	xPhys := denormalize(xNorm, variables, scales)

	for j := 0; j < nVars; j++ {
		xPhys[j] = sanitize(xPhys[j])
	}

	// Bracket the Jacobian sweep so the model can cache per-iteration work at
	// the base point. EndJacobian runs via
	// defer so an early return or panic never leaves the cache active.
	if js, ok := m.(JacobianScoper); ok {
		js.BeginJacobian(xPhys)
		defer js.EndJacobian()
	}

	var base diag.Evaluation
	var r0 []float64
	if collectDetail {
		if de, ok := m.(DetailedEvaluator); ok {
			r0, base = de.EvaluateDetailed(xPhys)
		} else {
			r0 = m.ComputeResiduals(xPhys)
		}
	} else {
		r0 = m.ComputeResiduals(xPhys)
	}
	evals := 1
	nOpt := len(r0)

	skipCon := !hasModelConstraints(m)
	var c0 []float64
	if !skipCon {
		if collectDetail {
			if dc, ok := m.(DetailedConstraintEvaluator); ok {
				var cdet []diag.Constraint
				c0, cdet = dc.ComputeConstraintsDetailed(xPhys)
				base.Constraints = cdet
			} else {
				c0 = m.ComputeConstraints(xPhys)
			}
		} else {
			c0 = m.ComputeConstraints(xPhys)
		}
	}
	nCon := len(c0)
	for j := range variables {
		if variables[j].Max <= variables[j].Min {
			continue
		}
		if centralDiff {
			evals += 2
		} else {
			evals++
		}
	}

	J_opt := make([][]float64, nOpt)
	for i := 0; i < nOpt; i++ {
		J_opt[i] = make([]float64, nVars)
	}

	J_con := make([][]float64, nCon)
	for i := 0; i < nCon; i++ {
		J_con[i] = make([]float64, nVars)
	}

	if centralDiff {
		column := func(j int) {
			// A fixed variable (Max <= Min) has no physical range to
			// differentiate across: the perturbation would be applied to an
			// out-of-pin value while the pinned design never moves, giving a
			// spurious non-zero column that the LM step then follows (the
			// normalized coordinate drifts and, with the 1.0 scale fallback,
			// delivers a physical value past the pin). Leave the column zero:
			// the row is then governed by the damping term alone.
			if variables[j].Max <= variables[j].Min {
				return
			}
			xPlus := make([]float64, nVars)
			xMinus := make([]float64, nVars)
			copy(xPlus, xPhys)
			copy(xMinus, xPhys)
			xPlus[j] += epsilon * scales[j]
			xMinus[j] -= epsilon * scales[j]

			rPlus := m.ComputeResiduals(xPlus)
			rMinus := m.ComputeResiduals(xMinus)

			var cPlus, cMinus []float64
			if !skipCon {
				cPlus = m.ComputeConstraints(xPlus)
				cMinus = m.ComputeConstraints(xMinus)
			}

			twoEps := 2.0 * epsilon
			for i := 0; i < nOpt; i++ {
				J_opt[i][j] = sanitize((rPlus[i] - rMinus[i]) / twoEps)
			}
			for i := 0; i < nCon; i++ {
				J_con[i][j] = sanitize((cPlus[i] - cMinus[i]) / twoEps)
			}
		}

		if workers > 1 && nVars > 1 {
			parallelColumns(nVars, workers, column, stop)
		} else {
			for j := 0; j < nVars && !stopped(stop); j++ {
				column(j)
			}
		}
	} else {
		column := func(j int) {
			if variables[j].Max <= variables[j].Min {
				return
			}
			xPert := make([]float64, nVars)
			copy(xPert, xPhys)
			xPert[j] += epsilon * scales[j]

			rPert := m.ComputeResiduals(xPert)

			var cPert []float64
			if !skipCon {
				cPert = m.ComputeConstraints(xPert)
			}

			for i := 0; i < nOpt; i++ {
				diff := rPert[i] - r0[i]
				J_opt[i][j] = sanitize(diff / epsilon)
			}
			for i := 0; i < nCon; i++ {
				diff := cPert[i] - c0[i]
				J_con[i][j] = sanitize(diff / epsilon)
			}
		}

		if workers > 1 && nVars > 1 {
			parallelColumns(nVars, workers, column, stop)
		} else {
			for j := 0; j < nVars && !stopped(stop); j++ {
				column(j)
			}
		}
	}

	return J_opt, r0, J_con, c0, base, evals
}

// stopped reports whether the stop channel has been closed.
func stopped(stop <-chan struct{}) bool {
	if stop == nil {
		return false
	}
	select {
	case <-stop:
		return true
	default:
		return false
	}
}

// parallelColumns runs work(j) for j in [0, n) across up to workers goroutines.
// It checks stop between dispatched jobs so an interrupted sweep stops early
// (returning partial, unused Jacobian columns — the caller aborts the solve).
// Dispatcher and workers both select on stop to avoid a send/receive deadlock
// when a worker exits mid-sweep.
func parallelColumns(n, workers int, work func(j int), stop <-chan struct{}) {
	if workers > n {
		workers = n
	}
	jobs := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case j, ok := <-jobs:
					if !ok {
						return
					}
					work(j)
				case <-stop:
					return
				}
			}
		}()
	}
dispatch:
	for j := 0; j < n; j++ {
		select {
		case jobs <- j:
		case <-stop:
			break dispatch
		}
	}
	close(jobs)
	wg.Wait()
}

// constraintTerm returns the augmented-Lagrangian penalty contribution of
// constraint j to the merit function: lambdas[j]*cj + 0.5*muConJ[j]*cj^2.
// An infeasible constraint contributes zero so the objective is not held
// hostage by it; its violation is reported via the residuals.
func constraintTerm(j int, cj float64, lambdas []float64, muConJ []float64) float64 {
	term := lambdas[j]*cj + 0.5*muConJ[j]*cj*cj
	if term < 0 {
		lambdas[j] = 0
		term = 0.5 * muConJ[j] * cj * cj
	}
	return term
}

// nonMutatingConstraintPenalty is sumConstraintTerms without the side effect
// on the lambda slice: diagnostics report the base-point penalty from
// snapshot copies.
func nonMutatingConstraintPenalty(c []float64, indices []int, lambdas, muConJ []float64) float64 {
	s := 0.0
	for _, j := range indices {
		if j < 0 || j >= len(c) || j >= len(lambdas) || j >= len(muConJ) {
			continue
		}
		term := lambdas[j]*c[j] + 0.5*muConJ[j]*c[j]*c[j]
		if term < 0 {
			term = 0.5 * muConJ[j] * c[j] * c[j]
		}
		s += term
	}
	return s
}

// sumConstraintTerms sums the augmented-Lagrangian penalty for the given
// constraint indices. Used by the region-active solver to only count active
// constraints in the merit.
func sumConstraintTerms(c []float64, indices []int, lambdas []float64, muConJ []float64) float64 {
	s := 0.0
	for _, j := range indices {
		if j < len(c) {
			s += constraintTerm(j, c[j], lambdas, muConJ)
		}
	}
	return s
}

func buildAugmented(J_opt [][]float64, r_opt []float64, J_con [][]float64, c_con []float64, lambdas []float64, muConJ []float64) ([][]float64, []float64) {
	nOpt := len(r_opt)
	nCon := len(c_con)
	nVars := len(J_opt[0])

	rAug := make([]float64, nOpt+nCon)
	JAug := make([][]float64, nOpt+nCon)

	for i := 0; i < nOpt; i++ {
		rAug[i] = r_opt[i]
		JAug[i] = make([]float64, nVars)
		copy(JAug[i], J_opt[i])
	}

	// The merit penalty term is lambdas[j]*cj + 0.5*muConJ[j]*cj^2 (see
	// Solve). Square the augmented residual to reproduce that gradient:
	//   r^2 = (muConJ[j]/2)*(cj + lambda/muConJ[j])^2
	//       = 0.5*muConJ[j]*cj^2 + lambdas[j]*cj + lambda^2/(2*muConJ[j])
	// The constant term is irrelevant for minimisation, and the gradient
	// (muConJ[j]*cj + lambdas[j]) matches the merit penalty's gradient.
	for j := 0; j < nCon; j++ {
		sqrtMu := math.Sqrt(muConJ[j] / 2.0)
		rAug[nOpt+j] = sqrtMu * (c_con[j] + lambdas[j]/muConJ[j])
		JAug[nOpt+j] = make([]float64, nVars)
		for k := 0; k < nVars; k++ {
			JAug[nOpt+j][k] = sqrtMu * J_con[j][k]
		}
	}

	return JAug, rAug
}

// buildAugmentedActive is like buildAugmented but only includes the constraints
// whose indices are in activeIndices. This is the core of the Region Active
// Method: only the active subset of inequality constraints is treated as an
// equality constraint in the DLS subproblem.
func buildAugmentedActive(J_opt [][]float64, r_opt []float64, J_con [][]float64, c_con []float64, lambdas []float64, muConJ []float64, activeIndices []int) ([][]float64, []float64) {
	nOpt := len(r_opt)
	nActive := len(activeIndices)
	nVars := len(J_opt[0])

	rAug := make([]float64, nOpt+nActive)
	JAug := make([][]float64, nOpt+nActive)

	for i := 0; i < nOpt; i++ {
		rAug[i] = r_opt[i]
		JAug[i] = make([]float64, nVars)
		copy(JAug[i], J_opt[i])
	}

	for k, j := range activeIndices {
		if j >= len(c_con) {
			continue
		}
		sqrtMu := math.Sqrt(muConJ[j] / 2.0)
		rAug[nOpt+k] = sqrtMu * (c_con[j] + lambdas[j]/muConJ[j])
		JAug[nOpt+k] = make([]float64, nVars)
		for v := 0; v < nVars; v++ {
			JAug[nOpt+k][v] = sqrtMu * J_con[j][v]
		}
	}

	return JAug, rAug
}

// denormValue converts one normalized coordinate back to physical space. A
// fixed variable (Max <= Min) is pinned to Min: its normalized coordinate is
// meaningless because the scale fallback is 1.0 (see Run), so letting it run
// delivers a value beyond the pin — observed as vp_dia declared min 12.5 max
// 12.5 yet delivered at 13.34 mm, i.e. the delivered entrance pupil disagreed
// with the design's EPD.
func denormValue(i int, n float64, variables []VariableInfo, scales []float64) float64 {
	if variables[i].Max <= variables[i].Min {
		return variables[i].Min
	}
	return variables[i].Min + n*scales[i]
}

func denormalize(n []float64, variables []VariableInfo, scales []float64) []float64 {
	x := make([]float64, len(n))
	for i := range n {
		x[i] = denormValue(i, n[i], variables, scales)
	}
	return x
}
