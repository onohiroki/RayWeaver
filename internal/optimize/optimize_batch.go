package optimize

import (
	"runtime"
	"sync"

	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/seedgpu"
	"github.com/onohiroki/rayweaver/internal/types"
)

// evalPrep is one particle's prepared merit state: the surfaces and pupils for
// one variable vector and every config's collected grid jobs. Preparing does
// not trace; traceEvalPreps traces a whole generation in one device batch.
type evalPrep struct {
	cfg      *config
	surfaces []types.Surface
	gc       *glass.Catalog
	p        appliedPupil
	cache    *evalGridCache
	jobs     []gridJob
}

// prepareEval applies x and collects the grid work without tracing it.
// The returned buffer must be released after the prepared surfaces are done.
func (o *Optimizer) prepareEval(x []float64) ([]evalPrep, *applyVarsBuf) {
	configSurfaces, tempGC, pupils, applyBuf := o.applyVariablesPooled(x)
	gc := effectiveGC(o.gc, tempGC)
	cache := newEvalGridCacheWithOptions(o.traceOptions())
	preps := make([]evalPrep, 0, len(o.configs))
	for ci := range o.configs {
		cfg := &o.configs[ci]
		surfaces := configSurfaces[cfg.id]
		p := pupils[cfg.id]
		preps = append(preps, evalPrep{
			cfg:      cfg,
			surfaces: surfaces,
			gc:       gc,
			p:        p,
			cache:    cache,
			jobs:     o.collectGridJobs(cfg, surfaces, gc),
		})
	}
	return preps, applyBuf
}

// traceEvalPreps traces every grid of every prepared particle in one device
// batch and fills each particle's cache. Jobs the kernel cannot represent are
// traced on the CPU. ok is false when the device cannot run the batch at all,
// so the caller must fall back to per-point EvaluateMerit.
func (o *Optimizer) traceEvalPreps(all [][]evalPrep) bool {
	if o.gpuDevice == nil || o.gpuDevice.CPU() {
		return false
	}
	type slot struct{ particle, config, job int }
	var systems []seedgpu.MeritSystem
	var slots []slot
	var pending []slot
	for pi := range all {
		for ci := range all[pi] {
			prep := &all[pi][ci]
			opts := o.evalTraceOptionsFor(prep.cache, prep.cfg, prep.surfaces)
			for ji := range prep.jobs {
				jb := &prep.jobs[ji]
				if jb.soft || jb.physical {
					pending = append(pending, slot{pi, ci, ji})
					continue
				}
				margin, vig, gridType := o.gridMargin, jb.vig, types.GridPolar
				if jb.prescribed {
					margin, vig, gridType = 1.0, nil, types.GridHex
				}
				sys, ok := o.gpuFieldGridInput(prep.gc, prep.surfaces, prep.cfg, jb.angle, jb.wl, margin, o.numRays, o.gridRotation, prep.p.dia, vig, gridType, prep.p, opts)
				if !ok {
					pending = append(pending, slot{pi, ci, ji})
					continue
				}
				systems = append(systems, sys)
				slots = append(slots, slot{pi, ci, ji})
			}
		}
	}
	if len(systems) == 0 {
		return false
	}
	traceOpts := o.traceOptions()
	if len(all) > 0 && len(all[0]) > 0 {
		traceOpts = o.evalTraceOptionsFor(all[0][0].cache, all[0][0].cfg, all[0][0].surfaces)
	}
	res, err := o.gpuDevice.TraceMeritBatchOptions(systems, false, traceOpts.AllowSurfaceCrossing)
	if err != nil || len(res) != len(systems) {
		return false
	}
	for k, sl := range slots {
		prep := &all[sl.particle][sl.config]
		points, _ := pointsFromMerit(res[k], prep.surfaces)
		prep.cache.spots[prep.jobs[sl.job].key] = points
	}
	for _, sl := range pending {
		prep := &all[sl.particle][sl.config]
		jb := &prep.jobs[sl.job]
		prep.cache.spots[jb.key] = o.traceGridJobCPU(prep.cfg, prep.surfaces, prep.gc, prep.p, jb, o.gridTraceOptionsFor(prep.cache, prep.cfg, prep.surfaces, jb.physical))
	}
	return true
}

// scoreEval evaluates a prepared particle's terms from its filled cache.
func (o *Optimizer) scoreEval(preps []evalPrep, x []float64) float64 {
	merit := 0.0
	for ci := range preps {
		p := &preps[ci]
		merit += p.cfg.weight * o.configMerit(p.cfg, p.surfaces, p.gc, p.cache, p.p)
	}
	return o.outerMerit(x, merit)
}

// EvaluateMeritBatch prepares every variable vector, traces all of their grids
// in one device batch and scores them. ok is false when the device path cannot
// be used, so the caller must fall back to per-point EvaluateMerit.
func (o *Optimizer) EvaluateMeritBatch(xs [][]float64) ([]float64, bool) {
	if o.gpuDevice == nil || o.gpuDevice.CPU() || len(xs) == 0 {
		return nil, false
	}
	all := make([][]evalPrep, len(xs))
	bufs := make([]*applyVarsBuf, len(xs))
	var wg sync.WaitGroup
	sem := make(chan struct{}, runtime.GOMAXPROCS(0))
	for i := range xs {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			all[i], bufs[i] = o.prepareEval(xs[i])
		}(i)
	}
	wg.Wait()
	if !o.traceEvalPreps(all) {
		for pi := range all {
			if len(all[pi]) > 0 {
				all[pi][0].cache.release()
			}
			bufs[pi].release()
		}
		return nil, false
	}
	out := make([]float64, len(xs))
	for i := range xs {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			out[i] = o.scoreEval(all[i], xs[i])
		}(i)
	}
	wg.Wait()
	for pi := range all {
		if len(all[pi]) > 0 {
			all[pi][0].cache.release()
		}
		bufs[pi].release()
	}
	return out, true
}
