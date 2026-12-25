package main

import (
	"fmt"

	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/optimize"
	"github.com/hiroki/rayweaver/internal/types"
)

// snapCostResult is the shared cost of rounding the declared nd/vd glasses to
// the nearest catalog glasses. `optimize snap` and `glass rank
// --merit-cost` both compute it through this helper, so their numbers cannot
// drift apart.
type snapCostResult struct {
	Before, After, Cost, CostPct float64
	Pairs                        []types.SnapPairResult
	Snapped                      []float64
	ConfigSurfaces               map[string][]types.Surface
	NewGlasses                   []types.Glass
}

// newSnapOptimizer builds the optimizer `optimize snap` and the rank cost use.
func newSnapOptimizer(run optimizeRun, input *types.Input) *optimize.Optimizer {
	var hull *glass.ConvexHull
	hullMargin, hullWeight := resolveGlassHull(input.Optimization.GlassHull, &hull, run.gc)
	opt := optimize.NewMultiOptimizer(run.configs, run.sharedVars, run.localVars, input.Optimization.VariableLinks, run.gc,
		run.maxIter, run.mu, run.tol, run.epsilon, run.gridMargin, run.numRays,
		input.Optimization.MuConMax, input.Optimization.JacobianWorkers, nil,
		hull, hullMargin, hullWeight, input.Optimization.CentralDiff, input.Optimization.BFGS,
		input.Optimization.AdaptiveDamping, input.Optimization.RegionActive)
	// `optimize snap` / `glass rank --merit-cost` are performance evaluations,
	// not the optimisation search: keep the physical forward-only trace.
	opt.SetAllowSurfaceCrossing(false)
	opt.SetExemptReferenceAperture(false)
	// Record the field angles the model froze at this start geometry; snap
	// evaluates the same fields the solve would.
	freezeFieldReport(input, opt)
	return opt
}

// computeSnapCost evaluates the optical merit before and after snapping every
// declared nd/vd pair to its nearest catalog glass.
func computeSnapCost(opt *optimize.Optimizer) (*snapCostResult, error) {
	if opt == nil || !opt.HasGlassPairs() {
		return nil, fmt.Errorf("no declared nd/vd glass variables to snap")
	}
	x := opt.InitialState()
	opt.UpdatePupils(x)
	before := opt.OpticalMerit(x)

	snappedX, pairs := opt.SnapVariables(x)
	if len(pairs) == 0 {
		return nil, fmt.Errorf("could not resolve any catalog glasses")
	}
	opt.UpdatePupils(snappedX)
	after := opt.OpticalMerit(snappedX)

	cost := after - before
	costPct := 0.0
	if before != 0 {
		costPct = 100 * cost / before
	}
	configSurfaces, newGlasses := opt.FinalConfigs(snappedX)
	return &snapCostResult{
		Before:         before,
		After:          after,
		Cost:           cost,
		CostPct:        costPct,
		Pairs:          pairs,
		Snapped:        snappedX,
		ConfigSurfaces: configSurfaces,
		NewGlasses:     newGlasses,
	}, nil
}

func (c *snapCostResult) snapResult() *types.SnapResult {
	return &types.SnapResult{
		BeforeMerit: c.Before,
		AfterMerit:  c.After,
		Cost:        c.Cost,
		CostPct:     c.CostPct,
		Pairs:       c.Pairs,
	}
}
