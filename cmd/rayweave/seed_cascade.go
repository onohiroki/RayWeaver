package main

import (
	"fmt"
	"math"

	"github.com/hiroki/rayweaver/internal/cluster"
	"sort"

	"github.com/hiroki/rayweaver/internal/optimize"
	"github.com/hiroki/rayweaver/internal/paraxial"
	"github.com/hiroki/rayweaver/internal/seed"
	"github.com/hiroki/rayweaver/internal/types"
)

// seedCascade keeps the samples that came closest to passing the gates, so a
// search that finds nothing feasible in a wide box can move to the pocket
// around the best near-misses and search there instead. It is the practical
// form of the sequential sampling a zoom needs: the first stage is a global
// draw, every later stage a narrowed draw around the survivors.
type seedCascade struct {
	// stages is the total number of draws (1 disables the cascade).
	stages int
	// keep is how many near-misses the next stage draws around.
	keep int
	// shrink multiplies the box half-width at every stage.
	shrink float64
	// polishTop is how many of the kept points get the local descent, and
	// polishIters how many rounds it runs.
	polishTop   int
	polishIters int
	polishStep  float64
}

// seedNearMiss is one retained sample: its variable vector (in the active
// subset the sampler works in) and its gate violation (0 = feasible). Index is
// the sampler position, kept so a re-ranking can break ties by index (the run's
// determinism contract) instead of by the order a device reported the samples.
type seedNearMiss struct {
	x         []float64
	violation float64
	index     int
}

// rankKeepByViolation re-ranks the device path's near-misses with the shared
// violation and adds the best to the cascade's keep list. The screen's ordering
// is a different measurement of a different layout (it has no apertures, traces
// 25 rays and aims the chief with a direction rescale), so a list ordered by it
// sends the next stage into a different pocket of the box than the CPU path
// does; the two paths then save different populations (docs/seed-gpu-parity.md).
//
// Only the screen's best seedRankFactor x keep candidates are re-measured: the
// violation runs the repairs and the paraxial gates, so re-ranking every
// rejected sample would cost as much as the CPU path itself. The batch's best
// candidates are the ones the cascade could redraw around anyway.
func rankKeepByViolation(keep *seedKeepList, ctx *seedContext, near []seedNearMiss, opt *optimize.Optimizer) {
	sort.SliceStable(near, func(i, j int) bool {
		if near[i].violation != near[j].violation {
			return near[i].violation < near[j].violation
		}
		return near[i].index < near[j].index
	})
	limit := seedRankFactor * keep.keep
	if limit > len(near) {
		limit = len(near)
	}
	ranked := make([]seedNearMiss, limit)
	for k := 0; k < limit; k++ {
		ranked[k] = seedNearMiss{
			x:         near[k].x,
			violation: ctx.violation(opt, seedScatterVars(ctx, near[k].x)),
			index:     near[k].index,
		}
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].violation != ranked[j].violation {
			return ranked[i].violation < ranked[j].violation
		}
		return ranked[i].index < ranked[j].index
	})
	for _, r := range ranked {
		keep.add(r)
	}
}

// seedRankFactor bounds the CPU re-ranking the device path does per batch: the
// cascade's keep list is small, and a candidate the screen ranked a few hundred
// places worse is not one its list would have redrawn around anyway.
const seedRankFactor = 3

// seedKeepList holds the best keep near-misses in violation order.
type seedKeepList struct {
	keep int
	list []seedNearMiss
}

func (k *seedKeepList) add(n seedNearMiss) {
	if k.keep <= 0 {
		return
	}
	if len(k.list) == k.keep && n.violation >= k.list[len(k.list)-1].violation {
		return
	}
	n.x = append([]float64(nil), n.x...)
	k.list = append(k.list, n)
	// The order within one violation is the sample index, so the list does not
	// depend on the order the workers reported the samples in (the determinism
	// contract); a device ranking that arrives in another order is normalised
	// here too.
	sort.SliceStable(k.list, func(i, j int) bool {
		if k.list[i].violation != k.list[j].violation {
			return k.list[i].violation < k.list[j].violation
		}
		return k.list[i].index < k.list[j].index
	})
	if len(k.list) > k.keep {
		k.list = k.list[:k.keep]
	}
}

// seedViolation scores how far a sample sits outside the gates: 0 is feasible
// and 1 is exactly on the boundary, so a value of 0.2 is "5x closer than the
// tolerance". Only the numerically scored gates are measured (geometry, edge,
// EFL, EPD, track, BFD); a ray-level miss is not scored here because it has no
// distance, and the caller ranks those below any sample that reached the rays.
// The repairs run first so the score describes the geometry the sample would
// actually deliver.
func (c *seedContext) violation(opt *optimize.Optimizer, x []float64) float64 {
	if c.paraxialRepair {
		c.repairParaxial(opt, x)
	}
	if c.thicknessRepair {
		c.repairThickness(opt, x)
	}
	if ok, _ := c.repairFirstPass(opt, x); !ok {
		return 10
	}
	geo, _ := opt.FinalConfigs(x)
	virtualPupil := c.pupilsAt(x).declared(c.configs[0].ID)

	// The gates themselves live in seed_gates.go so this ranking and the
	// evaluator's verdict cannot drift. Auto apertures are not sized here: the
	// score only orders near-misses, and the sizing is the expensive part.
	//
	// A staged search ranks near-misses on its first pass alone: the remaining
	// configs are derived from the draw (stop and cam), so their miss is not a
	// direction in the sampled variables.
	first, last := 0, len(c.configs)
	if c.passFirst >= 0 {
		first, last = c.passFirst, c.passFirst+1
	}
	worst := 0.0
	for ci := first; ci < last; ci++ {
		cfg := &c.configs[ci]
		surfaces := geo[cfg.ID]
		if len(surfaces) == 0 {
			return 10
		}
		if g := c.gateGeometry(cfg.ID, surfaces); g.Violation > worst {
			worst = g.Violation
		}
		if g := c.gateEdge(cfg.ID, surfaces, cfg.StopSurface); g.Violation > worst {
			worst = g.Violation
		}
		sys := types.System{Surfaces: surfaces, StopSurface: cfg.StopSurface}
		pr := paraxial.Compute(sys, c.wavelength, c.gc, c.objectHeight, nil)
		if g := c.gateParaxial(cfg.ID, pr, virtualPupil); g.Violation > worst {
			worst = g.Violation
		}
		if g := c.gateIntermediateImage(cfg.ID, surfaces, pr.MarginalHeights); g.Violation > worst {
			worst = g.Violation
		}
	}
	if math.IsNaN(worst) || math.IsInf(worst, 0) {
		return 10
	}
	return worst
}

// seedPolish runs a coordinate descent on the gate violation, the cheap stand-in
// for a DLS polish: it only has to make the sample pass the gates, and the
// spot merit is the caller's later job (escape / pso). Each round walks the
// active variables, tries both directions at a fixed step and keeps a move only
// when it lowers the violation.
func seedPolish(
	opt *optimize.Optimizer,
	c *seedContext,
	xSub []float64,
	bounds []seed.Bounds,
	step float64,
	iters int,
) ([]float64, float64) {
	if iters <= 0 || len(xSub) == 0 {
		return xSub, c.violation(opt, seedScatterVars(c, xSub))
	}
	best := append([]float64(nil), xSub...)
	bestV := c.violation(opt, seedScatterVars(c, best))
	if bestV <= 0 {
		return best, 0
	}
	for round := 0; round < iters && bestV > 0; round++ {
		improved := false
		for i := range bounds {
			w := bounds[i].Max - bounds[i].Min
			if w <= 0 {
				continue
			}
			s := step * w
			for _, dir := range []float64{+s, -s} {
				try := append([]float64(nil), best...)
				try[i] += dir
				if try[i] < bounds[i].Min {
					try[i] = bounds[i].Min
				}
				if try[i] > bounds[i].Max {
					try[i] = bounds[i].Max
				}
				if try[i] == best[i] {
					continue
				}
				if v := c.violation(opt, seedScatterVars(c, try)); v < bestV-1e-12 {
					best, bestV, improved = try, v, true
				}
			}
		}
		if !improved {
			break
		}
	}
	return best, bestV
}

// seedScatterVars expands an active-subset vector to the full variable vector,
// which is the form the repairs and FinalConfigs take.
func seedScatterVars(c *seedContext, sub []float64) []float64 {
	return seedScatter(c.initial, c.active, sub)
}

// seedCascadeFrom resolves the cascade settings, applying the defaults that
// make a bare `cascade: {}` a usable two-stage search.
func seedCascadeFrom(sc types.SeedConfig) seedCascade {
	c := seedCascade{stages: 1}
	if sc.Cascade == nil {
		return c
	}
	c.stages = sc.Cascade.Stages
	if c.stages <= 0 {
		c.stages = 2
	}
	c.keep = sc.Cascade.Keep
	if c.keep <= 0 {
		c.keep = 200
	}
	c.shrink = sc.Cascade.Shrink
	if c.shrink <= 0 {
		c.shrink = 0.5
	}
	if p := sc.Cascade.Polish; p != nil {
		c.polishTop = p.Top
		c.polishIters = p.Iters
		c.polishStep = p.Step
	}
	if c.polishTop > 0 && c.polishIters <= 0 {
		c.polishIters = 8
	}
	if c.polishStep <= 0 {
		c.polishStep = 0.03
	}
	return c
}

// fanClipReason names the surface a fan ray failed to reach, so a rejected
// sample reports where the beam stopped instead of a bare "fan" key.
func fanClipReason(tr types.RayResult) string {
	sid := 0
	for _, sr := range tr.Surfaces {
		if sr.ErrorCode != "" {
			sid = sr.SurfaceID
		}
	}
	if sid > 0 {
		return fmt.Sprintf("clip@%d", sid)
	}
	return "clip"
}

// clusterByPattern splits the feasible set by element-power pattern first, then
// runs HDBSCAN inside each pattern group. Two designs whose elements change
// sign are different structures by construction, so one dense blob of the base
// design's pattern must not swallow every other family; designs that share a
// pattern are still separated by their element powers. Groups are ordered by
// their best member (the pool is best-first), so family ids follow the ranking.
func clusterByPattern(items []seed.Candidate, cfg cluster.Config, scaled [][]float64) cluster.Result {
	groups := make(map[string][]int, 8)
	var order []string
	for i := range items {
		p := items[i].Pattern
		if _, ok := groups[p]; !ok {
			order = append(order, p)
		}
		groups[p] = append(groups[p], i)
	}
	labels := make([]int, len(items))
	for i := range labels {
		labels[i] = -1
	}
	var sizes []int
	var stability []float64
	distance := func(a, b []float64) float64 {
		n := len(a)
		if len(b) < n {
			n = len(b)
		}
		sum := 0.0
		for k := 0; k < n; k++ {
			d := a[k] - b[k]
			sum += d * d
		}
		return math.Sqrt(sum)
	}
	for _, pattern := range order {
		members := groups[pattern]
		if len(members) < 3 {
			// Too few to cluster: the pattern itself is the family, so a rare
			// structure still counts as one instead of disappearing as noise.
			id := len(sizes)
			sizes = append(sizes, len(members))
			stability = append(stability, 0)
			for _, i := range members {
				labels[i] = id
			}
			continue
		}
		sub := cfg
		if sub.MinClusterSize > len(members) {
			sub.MinClusterSize = len(members)
		}
		if sub.MinSamples > len(members) {
			sub.MinSamples = len(members)
		}
		local := func(a, b int) float64 {
			return distance(scaled[members[a]], scaled[members[b]])
		}
		res := cluster.Run(len(members), local, sub)
		remap := make(map[int]int, len(res.Sizes))
		for li, l := range res.Labels {
			if l < 0 {
				continue
			}
			id, ok := remap[l]
			if !ok {
				id = len(sizes)
				remap[l] = id
				sizes = append(sizes, 0)
				stability = append(stability, res.Stability[l])
			}
			labels[members[li]] = id
			sizes[id]++
		}
	}
	return cluster.Result{Labels: labels, Sizes: sizes, Stability: stability}
}
