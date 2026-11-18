package main

import (
	"flag"
	"fmt"
	"math"
	"math/rand"
	"os"
	"runtime"
	"sort"
	"sync"

	"github.com/hiroki/rayweaver/internal/chief"
	"github.com/hiroki/rayweaver/internal/clispec"
	"github.com/hiroki/rayweaver/internal/constraint"
	"github.com/hiroki/rayweaver/internal/dls"
	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/optimize"
	"github.com/hiroki/rayweaver/internal/paraxial"
	"github.com/hiroki/rayweaver/internal/ray"
	"github.com/hiroki/rayweaver/internal/seed"
	"github.com/hiroki/rayweaver/internal/surface"
	"github.com/hiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

// runSeed is the random-sampling + top-N initial-solution search. It draws
// variable vectors from the declared bounds, repairs each one with the
// document's cam airspaces and its per-config stop diameters, gates it on the
// document's constraints plus a throughput and track check, and keeps a
// diverse top-N by optical merit. It never runs DLS: the output is a set of
// starts for optimize/escape, not a converged design.
func runSeed(data []byte) {
	fs := flag.NewFlagSet("seed", flag.ContinueOnError)
	opts := clispec.Bind(clispec.Seed, fs)
	if err := opts.Parse(os.Args[2:]); err != nil {
		errExitf("Error: %v", err)
	}

	input := parseYAML[types.Input](data)
	if input.Chief == nil {
		input.Chief = &types.ChiefInput{}
	}
	setReferenceWavelength(input.Chief)
	if input.Optimization == nil {
		errExitf("Error: 'optimization' section is required")
	}
	if len(input.Configs) == 0 {
		errExitf("Error: 'configs' is required (seed searches a multi-config zoom document)")
	}
	warnApertureTargetConflicts(input)

	sc := resolveSeedConfig(&input, opts)
	if err := validateSeedConfig(sc); err != nil {
		errExitf("Error: %v", err)
	}

	gc, _ := openGlass(&input, opts.String("glass-dir"))

	configs := buildConfigInputs(input, gc)
	if len(configs) == 0 {
		errExitf("Error: no active configs found")
	}

	tuning := resolveDLSTuning(input.Optimization, false)
	jacobianWorkers := input.Optimization.JacobianWorkers
	if jacobianWorkers <= 0 {
		jacobianWorkers = 2
	}
	var hull *glass.ConvexHull
	hullMargin, hullWeight := resolveGlassHull(input.Optimization.GlassHull, &hull, gc)

	factory := func() *optimize.Optimizer {
		configsCopy := make([]optimize.ConfigInput, len(configs))
		copy(configsCopy, configs)
		opt := optimize.NewMultiOptimizer(configsCopy, input.Optimization.SharedVariables, input.Optimization.LocalVariables,
			input.Optimization.VariableLinks, gc, tuning.maxIter, tuning.mu, tuning.tol, tuning.epsilon,
			tuning.apertureMargin, sc.CoarseRays, input.Optimization.MuConMax, jacobianWorkers, nil,
			hull, hullMargin, hullWeight, input.Optimization.CentralDiff, input.Optimization.BFGS,
			input.Optimization.AdaptiveDamping, input.Optimization.RegionActive)
		opt.SetApertureMarginMM(tuning.apertureMarginMM)
		applyDegenerate(opt, input.Optimization.Degenerate)
		if input.Optimization.BackFocusSolve != nil && input.Optimization.BackFocusSolve.Enabled {
			opt.SetBackFocusSolve(input.Optimization.BackFocusSolve)
		}
		opt.SetDiffractionMTF(input.Optimization.DiffractionMTF)
		if input.Optimization.MeritSchedule != nil {
			opt.SetMeritSchedule(input.Optimization.MeritSchedule)
		}
		if input.Optimization.GlassAttraction != nil {
			opt.SetGlassAttraction(input.Optimization.GlassAttraction, gc)
		}
		setUpCamCoupling(opt, input, gc)
		return opt
	}

	// One optimizer validates the setup and a second one is built per worker:
	// FieldThroughputs updates the optimizer's glass roles, so sharing a single
	// model across goroutines is not safe.
	probe := factory()
	vars := probe.Variables()
	if len(vars) == 0 {
		errExitf("Error: no active optimization variables (declare shared_variables/local_variables)")
	}
	initial := probe.InitialState()

	var powerIdx []int
	var powerBnds []seed.Bounds
	var allPowerIdx []int
	var allPowerBnds []seed.Bounds
	for i := range vars {
		if vars[i].Param == "power" && vars[i].Max > vars[i].Min {
			allPowerIdx = append(allPowerIdx, i)
			allPowerBnds = append(allPowerBnds, seed.Bounds{Min: vars[i].Min, Max: vars[i].Max})
		}
	}
	if sc.FirstOrder != nil && sc.FirstOrder.Enabled && len(allPowerIdx) != 6 {
		errExitf("Error: optimization.seed.first_order needs exactly six active power variables (found %d)", len(allPowerIdx))
	}

	var foGroups []foGroup
	var foFocus map[string]thicknessVar
	focusSurface := 0
	if sc.FirstOrder != nil && sc.FirstOrder.Enabled {
		if sc.GroupPower == nil || !sc.GroupPower.Enabled || len(sc.GroupPower.Groups) != 3 {
			errExitf("Error: optimization.seed.first_order needs group_power with exactly three groups")
		}
		for gi, g := range sc.GroupPower.Groups {
			if len(g.Variables) != 2 {
				errExitf("Error: optimization.seed.group_power.groups[%d] needs two power variables for first_order", gi)
			}
			var fg foGroup
			for j, name := range g.Variables {
				found := -1
				for vi := range vars {
					if vars[vi].Name == name {
						found = vi
						break
					}
				}
				if found < 0 || vars[found].Param != "power" {
					errExitf("Error: optimization.seed.group_power: %q is not an active power variable", name)
				}
				fg.idx[j] = found
				fg.bnds[j] = seed.Bounds{Min: vars[found].Min, Max: vars[found].Max}
			}
			fg.min, fg.max = g.Min, g.Max
			foGroups = append(foGroups, fg)
		}
		focusSurface = sc.FirstOrder.FocusSurface
		if focusSurface <= 0 {
			errExitf("Error: optimization.seed.first_order needs focus_surface")
		}
		foFocus = make(map[string]thicknessVar)
		for i := range input.Optimization.LocalVariables {
			lv := &input.Optimization.LocalVariables[i]
			if !lv.Active || lv.Target.ID != focusSurface || lv.Target.Param != "thickness" {
				continue
			}
			found := -1
			for vi := range vars {
				if vars[vi].Name == lv.Name {
					found = vi
					break
				}
			}
			if found >= 0 {
				foFocus[lv.Config] = thicknessVar{idx: found, min: lv.Min, max: lv.Max}
			}
		}
		if len(foFocus) != len(configs) {
			errExitf("Error: optimization.seed.first_order: focus_surface %d needs a thickness variable in every config (found %d of %d)", focusSurface, len(foFocus), len(configs))
		}
	}
	if sc.PowerRepair {
		if len(sc.PowerRepairVariables) != 3 {
			errExitf("Error: optimization.seed.power_repair needs exactly three power_repair_variables (got %d)", len(sc.PowerRepairVariables))
		}
		for _, name := range sc.PowerRepairVariables {
			found := -1
			for i := range vars {
				if vars[i].Name == name {
					found = i
					break
				}
			}
			if found < 0 {
				errExitf("Error: optimization.seed.power_repair_variables: no variable named %q", name)
			}
			if vars[found].Param != "power" {
				errExitf("Error: optimization.seed.power_repair_variables: %q is a %q variable, not a power variable", name, vars[found].Param)
			}
			powerIdx = append(powerIdx, found)
			powerBnds = append(powerBnds, seed.Bounds{Min: vars[found].Min, Max: vars[found].Max})
		}
	}

	// chief_fit: after the cam, scale the named group powers and re-solve the
	// cam, keeping the scaling that brings the beam closest to the declared
	// clear apertures. This is the repair that makes the wide end pass its own
	// front group: a stronger front group bends the off-axis chief ray towards
	// the axis before it reaches the middle of the barrel.
	var chiefFitCfg *types.SeedChiefFitConfig
	var chiefFitIdx []int
	var chiefFitBnds []seed.Bounds
	if sc.ChiefFit != nil && sc.ChiefFit.Enabled {
		chiefFitCfg = sc.ChiefFit
		names := sc.ChiefFit.Group
		if len(names) == 0 && sc.GroupPower != nil && len(sc.GroupPower.Groups) > 0 {
			names = sc.GroupPower.Groups[0].Variables
		}
		if len(names) == 0 {
			errExitf("Error: optimization.seed.chief_fit needs group variables (set group:, or group_power.groups[0])")
		}
		for _, name := range names {
			found := -1
			for i := range vars {
				if vars[i].Name == name {
					found = i
					break
				}
			}
			if found < 0 {
				errExitf("Error: optimization.seed.chief_fit: no variable named %q", name)
			}
			if vars[found].Param != "power" {
				errExitf("Error: optimization.seed.chief_fit: %q is a %q variable, not a power variable", name, vars[found].Param)
			}
			chiefFitIdx = append(chiefFitIdx, found)
			chiefFitBnds = append(chiefFitBnds, seed.Bounds{Min: vars[found].Min, Max: vars[found].Max})
		}
	}

	thicknessVars := make(map[int]thicknessVar)
	if sc.ThicknessRepair {
		for i := range input.Optimization.SharedVariables {
			sv := &input.Optimization.SharedVariables[i]
			if len(sv.Bindings) == 0 || sv.Bindings[0].Param != "thickness" {
				continue
			}
			if len(sv.Name) < len("_thickness") || sv.Name[len(sv.Name)-len("_thickness"):] != "_thickness" {
				continue
			}
			found := -1
			for j := range vars {
				if vars[j].Name == sv.Name {
					found = j
					break
				}
			}
			if found < 0 {
				continue
			}
			thicknessVars[sv.Bindings[0].ID] = thicknessVar{idx: found, min: vars[found].Min, max: vars[found].Max}
		}
		if len(thicknessVars) == 0 {
			errOut("Warning: optimization.seed.thickness_repair is on but no active shared *_thickness variable was found")
		}
	}

	// Active variables define the sampling vector; inactive ones (Min == Max)
	// keep their initial value.
	var active []int
	var bounds []seed.Bounds
	var scales []float64
	x0 := make([]float64, len(vars))
	copy(x0, initial)
	for i, v := range vars {
		if v.Max > v.Min {
			active = append(active, i)
			bounds = append(bounds, seed.Bounds{Min: v.Min, Max: v.Max})
			scales = append(scales, v.Max-v.Min)
		}
	}
	if len(active) == 0 {
		errExitf("Error: every optimization variable is pinned (Min == Max)")
	}

	// Gate targets: EFL from the cam targets (or an efl constraint), EPD from
	// each config's entrance_pupil_diameter constraint, track from seed.max_track.
	eflTargets := make(map[string]float64)
	if input.Cam != nil {
		for _, t := range input.Cam.Targets {
			if t.EFL > 0 {
				eflTargets[t.Config] = t.EFL
			}
		}
	}
	epdTargets := make(map[string]float64)
	for i := range input.Configs {
		id := input.Configs[i].ID
		for _, c := range input.Configs[i].Constraints {
			switch string(c.Measure) {
			case "efl":
				if _, ok := eflTargets[id]; !ok && c.Target > 0 {
					eflTargets[id] = c.Target
				}
			case "entrance_pupil_diameter":
				if c.Target > 0 {
					epdTargets[id] = c.Target
				}
			}
		}
	}

	stopSurface := 0
	if input.Chief != nil {
		stopSurface = input.Chief.StopSurface
	}
	stopVars := stopVariableIndices(input.Optimization, stopSurface)

	wl := effectiveReferenceWavelength(input.Chief)
	fieldWeights := make([][]float64, len(configs))
	for ci := range configs {
		for fi := range configs[ci].Fields {
			fieldWeights[ci] = append(fieldWeights[ci], configs[ci].Fields[fi].Weight)
		}
	}
	objectHeight := 0.0
	if input.Paraxial != nil {
		objectHeight = input.Paraxial.ObjectHeight
	}
	ctx := &seedContext{
		configs:         configs,
		fieldWeights:    fieldWeights,
		eflTargets:      eflTargets,
		epdTargets:      epdTargets,
		stopSurface:     stopSurface,
		stopVars:        stopVars,
		wavelength:      wl,
		gc:              gc,
		pol:             polarization(input),
		gridType:        input.Chief.GridType,
		numRings:        input.Chief.NumRings,
		numSpokes:       input.Chief.NumSpokes,
		rayDefinition:   chiefRayDefinition(input),
		refSurface:      chiefRefSurface(input),
		objectHeight:    objectHeight,
		pupilModel:      input.Chief.PupilModel,
		maxTrack:        sc.MaxTrack,
		minGap:          sc.MinGap,
		minThroughput:   sc.MinThroughput,
		eflTol:          sc.EFLTolerance,
		epdTol:          sc.EPDTolerance,
		stopMargin:      sc.StopMargin,
		minEdge:         sc.MinEdge,
		coarseRays:      sc.CoarseRays,
		thicknessRepair: sc.ThicknessRepair,
		thicknessVars:   thicknessVars,
		firstOrder:      sc.FirstOrder != nil && sc.FirstOrder.Enabled,
		firstOrderIter: func() int {
			if sc.FirstOrder != nil && sc.FirstOrder.Iterations > 0 {
				return sc.FirstOrder.Iterations
			}
			return 8
		}(),
		powerAllIdx:      allPowerIdx,
		powerAllBnds:     allPowerBnds,
		firstOrderGroups: foGroups,
		firstOrderFocus:  foFocus,
		focusSurface:     focusSurface,
		powerRepair:      sc.PowerRepair,
		powerRepairIdx:   powerIdx,
		powerRepairBnds:  powerBnds,
		powerRepairIter:  sc.PowerRepairIterations,
		powerRepairStep:  1e-4,
		chiefFit:         chiefFitCfg != nil,
		chiefFitIdx:      chiefFitIdx,
		chiefFitBnds:     chiefFitBnds,
		chiefFitSurfaces: chiefFitSurfaces(chiefFitCfg),
		chiefFitRatio:    chiefFitRatio(chiefFitCfg),
		chiefFitSteps:    chiefFitSteps(chiefFitCfg),
		chiefFitRays:     chiefFitRays(chiefFitCfg),
	}
	for ci := range configs {
		for si := range configs[ci].Surfaces {
			if configs[ci].Surfaces[si].AutoAperture {
				ctx.hasAutoAperture = true
			}
		}
	}
	seenEdge := make(map[int]bool)
	for ci := range input.Configs {
		for _, c := range input.Configs[ci].Constraints {
			if c.Measure == types.MeasureEdgeThickness && !seenEdge[c.Surface] {
				seenEdge[c.Surface] = true
				ctx.edgeSurfaces = append(ctx.edgeSurfaces, c.Surface)
			}
		}
	}

	rng := rand.New(rand.NewSource(sc.Seed))
	// The group-power prior draws from its own stream so a batch boundary never
	// changes the values (the generic stream is consumed in the same order as a
	// single pass).
	groupRng := rand.New(rand.NewSource(sc.Seed ^ 0x5eed5eed))
	workers := sc.Workers
	if workers <= 0 {
		workers = runtime.GOMAXPROCS(0)
	}
	if workers < 1 {
		workers = 1
	}
	// Evaluate in batches: a 1e8-sample run must not hold every vector and
	// result in memory (that was ~9 GB of samples alone).
	const batchCap = 200000
	collector := seed.NewCollector(maxInt(sc.TopN*20, 200))
	rejected := make(map[string]int)
	evaluated, feasible := 0, 0
	firstFeasible := -1
	funnel := types.SeedFunnel{}
	for start := 0; start < sc.Samples; start += batchCap {
		n := sc.Samples - start
		if n > batchCap {
			n = batchCap
		}
		samples := seed.Sample(rng, bounds, subset(x0, active), n, sc.Mode, sc.Space, sc.Jitter)
		if gp := sc.GroupPower; gp != nil && gp.Enabled {
			applyGroupPowerSamples(groupRng, samples, vars, active, gp)
		}
		results := make([]sampleResult, n)
		batchWorkers := workers
		if batchWorkers > n {
			batchWorkers = n
		}
		var wg sync.WaitGroup
		next := make(chan int)
		for w := 0; w < batchWorkers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				opt := factory()
				for idx := range next {
					x := scatter(x0, active, samples[idx])
					cand, stage, reason := evaluateSeedSample(opt, x, ctx)
					cand.Index = start + idx
					results[idx] = sampleResult{index: start + idx, cand: cand, stage: stage, ok: stage >= 4, reason: reason}
				}
			}()
		}
		for i := 0; i < n; i++ {
			next <- i
		}
		close(next)
		wg.Wait()

		// Collect in global sample order so the held set and its tie-breaks are
		// independent of the worker count and the batch size.
		for i := range results {
			if results[i].reason != "" {
				rejected[results[i].reason]++
			}
			if results[i].stage >= 1 {
				funnel.Geometry++
			}
			if results[i].stage >= 2 {
				funnel.Paraxial++
			}
			if results[i].stage >= 3 {
				funnel.Throughput++
			}
			if results[i].ok {
				funnel.Feasible++
				feasible++
				if firstFeasible < 0 {
					firstFeasible = start + i
				}
				collector.Add(results[i].cand)
			}
			evaluated++
		}
	}

	selected := seed.SelectDiverse(collector.Items(), sc.TopN, sc.Diversity, scales)

	template := factory()
	result := types.SeedResult{
		Sampled:            sc.Samples,
		Evaluated:          evaluated,
		Feasible:           feasible,
		Kept:               len(selected),
		BestIndex:          0,
		FirstFeasibleIndex: firstFeasible,
		Funnel:             funnel,
		Rejected:           rejected,
		Params: types.SeedParams{
			Space:                 sc.Space,
			Mode:                  sc.Mode,
			Samples:               sc.Samples,
			TopN:                  sc.TopN,
			Jitter:                sc.Jitter,
			CoarseRays:            sc.CoarseRays,
			MinThroughput:         sc.MinThroughput,
			EFLTolerance:          sc.EFLTolerance,
			EPDTolerance:          sc.EPDTolerance,
			StopMargin:            sc.StopMargin,
			MinEdge:               sc.MinEdge,
			ThicknessRepair:       sc.ThicknessRepair,
			FirstOrder:            sc.FirstOrder != nil && sc.FirstOrder.Enabled,
			GroupPower:            sc.GroupPower,
			PowerRepair:           sc.PowerRepair,
			PowerRepairVariables:  append([]string(nil), sc.PowerRepairVariables...),
			PowerRepairIterations: sc.PowerRepairIterations,
			MaxTrack:              sc.MaxTrack,
			MinGap:                sc.MinGap,
			Diversity:             sc.Diversity,
			Seed:                  sc.Seed,
			Workers:               workers,
			CamSolve:              input.Cam != nil && input.Optimization.CamSolve,
		},
	}

	saveStem, saveExt := "", ""
	if saveBase := opts.String("save"); saveBase != "" {
		saveStem, saveExt = splitSaveBase(saveBase)
	}

	for i, cand := range selected {
		m := buildSeedCandidate(template, &input, cand, i, saveStem, saveExt, gc)
		result.Candidates = append(result.Candidates, m)
	}

	if len(selected) > 0 {
		applySeedCandidate(&input, template, selected[0].X)
	}

	output := types.Output{Input: input, SeedResult: &result}
	withOutputMetadata(&output.Input, "seed", subcmdArgs())
	writeYAML(&output)

	if opts.Bool("verbose") {
		reportSeed(result, sc.Samples, evaluated)
	}
}

// seedContext carries the document-level settings every sample is gated on.
type seedContext struct {
	configs       []optimize.ConfigInput
	fieldWeights  [][]float64
	eflTargets    map[string]float64
	epdTargets    map[string]float64
	stopSurface   int
	stopVars      map[string]stopVar
	wavelength    float64
	gc            *glass.Catalog
	pol           types.JonesVector
	gridType      types.GridType
	numRings      int
	numSpokes     int
	rayDefinition string
	refSurface    int
	objectHeight  float64
	pupilModel    *types.PupilModelConfig
	maxTrack      float64
	minGap        float64
	minThroughput float64
	eflTol        float64
	epdTol        float64
	stopMargin    float64
	minEdge       float64
	coarseRays    int
	// Thickness repair: the shared element-thickness variables by surface ID.
	thicknessRepair bool
	thicknessVars   map[int]thicknessVar
	// First-order synthesis: solve every element power from the EFL/focus
	// conditions with the sampled zoom gaps fixed.
	firstOrder       bool
	firstOrderIter   int
	powerAllIdx      []int
	powerAllBnds     []seed.Bounds
	firstOrderGroups []foGroup
	firstOrderFocus  map[string]thicknessVar
	focusSurface     int
	// First-order power repair (optional): the three power-variable indices,
	// their bounds, the iteration cap and the finite-difference step.
	powerRepair     bool
	powerRepairIdx  []int
	powerRepairBnds []seed.Bounds
	powerRepairIter int
	powerRepairStep float64
	// chiefFit scales the front group powers so the sampled beam fits the
	// declared clear apertures (see SeedChiefFitConfig).
	chiefFit         bool
	chiefFitIdx      []int
	chiefFitBnds     []seed.Bounds
	chiefFitSurfaces []int
	chiefFitRatio    float64
	chiefFitSteps    []float64
	chiefFitRays     int
	// hasAutoAperture reports that at least one lens surface is auto_aperture;
	// the evaluator then sizes the clear apertures to the sampled beam before
	// tracing the throughput grid, so a random layout is not rejected by the
	// target's (fixed) barrel.
	hasAutoAperture bool
	// edgeSurfaces are the glass surfaces named by an edge_thickness
	// constraint. A seed only rejects a *geometrically impossible* edge (below
	// 0.1 mm), not the document's manufacturing floor (usually 0.5 mm): the
	// latter is what optimize repairs.
	edgeSurfaces []int
}

// foGroup is one zoom group for the first-order synthesis: two element power
// variables whose sum is the group total, the element bounds, and the group
// total range.
type foGroup struct {
	idx  [2]int
	bnds [2]seed.Bounds
	min  float64
	max  float64
}

// thicknessVar is one shared element-thickness variable: its index and bounds.
type thicknessVar struct {
	idx int
	min float64
	max float64
}

// stopVar is one config's stop-diameter variable: its index in the optimizer's
// variable vector, its bounds, and the config it drives.
type stopVar struct {
	idx int
	min float64
	max float64
}

// sampleResult is one sample's outcome. reason is "" when the sample passed
// every gate.
type sampleResult struct {
	index  int
	cand   seed.Candidate
	ok     bool
	stage  int // highest gate stage passed: 0 geometry, 1 paraxial, 2 throughput, 4 feasible
	reason string
}

// seedSpotScale is the spot RMS (mm) that scores 1. The ranking is
// Σ configWeight · fieldWeight · (spot/scale)², so a candidate's score is
// directly comparable across runs and its square root reads as a weighted spot
// in units of 10 µm.
const seedSpotScale = 0.01

// evaluateSeedSample repairs and gates one sample, then scores the survivors on
// the same chief-grid measurement `zoom` reports: the prescribed-pupil survival
// (vignetting) and the per-field spot RMS.
//
// The repair is two deterministic constructions: the document's cam airspaces
// put each position on its EFL target and focus, and the per-config stop
// diameters put the entrance pupil on its target. Both are first-order, so a
// sample that is still rejected after them is genuinely not a usable start.
// chiefFitSurfaces / chiefFitRatio / chiefFitSteps / chiefFitRays are the
// documented defaults of optimization.seed.chief_fit.
func chiefFitSurfaces(cfg *types.SeedChiefFitConfig) []int {
	if cfg == nil {
		return nil
	}
	return cfg.Surfaces
}

func chiefFitRatio(cfg *types.SeedChiefFitConfig) float64 {
	if cfg != nil && cfg.MaxRatio > 0 {
		return cfg.MaxRatio
	}
	return 1.0
}

func chiefFitSteps(cfg *types.SeedChiefFitConfig) []float64 {
	if cfg != nil && len(cfg.ScaleSteps) > 0 {
		return cfg.ScaleSteps
	}
	return []float64{1.15, 1.35, 1.6, 2.0}
}

func chiefFitRays(cfg *types.SeedChiefFitConfig) int {
	if cfg != nil && cfg.Rays > 0 {
		return cfg.Rays
	}
	return 12
}

func seedContainsInt(xs []int, v int) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

// apertureFitRatio returns the largest beam extent divided by the clear radius
// over the lens surfaces of every config: 1.0 means the beam exactly fills the
// declared aperture, >1 means it is clipped.
func apertureFitRatio(opt *optimize.Optimizer, x []float64, ctx *seedContext) float64 {
	geo, _ := opt.FinalConfigs(x)
	worst := 0.0
	for ci := range ctx.configs {
		cfg := &ctx.configs[ci]
		surfaces := geo[cfg.ID]
		if len(surfaces) == 0 {
			return math.Inf(1)
		}
		sys := types.System{Surfaces: surfaces, StopSurface: cfg.StopSurface}
		// A scaling that closes the cam airspaces is not a fit either: a
		// stronger front group should let the cam keep the variator open, and
		// a scaling that only works with a shut barrel is useless.
		for i := range surfaces {
			if surfaces[i].Thickness < -1e-9 {
				return math.Inf(1)
			}
			if i < len(surfaces)-1 && surfaces[i].Thickness < ctx.minGap {
				return math.Inf(1)
			}
		}
		// A scaling that breaks the EFL target is not a fit: the cam can only
		// restore the EFL by moving the gaps, and past a point it cannot.
		if t := ctx.eflTargets[cfg.ID]; t > 0 {
			pr := paraxial.Compute(sys, ctx.wavelength, ctx.gc, ctx.objectHeight, nil)
			if math.IsNaN(pr.FocalLength) || math.IsInf(pr.FocalLength, 0) || math.Abs(math.Abs(pr.FocalLength)-t) > ctx.eflTol*t {
				return math.Inf(1)
			}
		}
		results := chief.DetermineChiefRaysGridMode(
			sys, fieldDefsFromItems(cfg.Fields), ctx.refSurface, ctx.chiefFitRays,
			ctx.gc, ctx.pol, ctx.wavelength, false, ctx.gridType, nil, nil,
			wavelengthValues(cfg.Wavelengths), ctx.pupilModel,
			ctx.numRings, ctx.numSpokes, ctx.rayDefinition,
		)
		if len(results) == 0 {
			return math.Inf(1)
		}
		surface.Precompute(surfaces)
		path := dls.BuildPath(surfaces)
		env := chief.BeamEnvelope(results, ray.NewEngine(ctx.gc, nil), surfaces, path, ctx.wavelength, ctx.pol)
		for i := range surfaces {
			s := &surfaces[i]
			if s.ID == ctx.refSurface || s.ID == ctx.stopSurface || s.Diameter <= 0 {
				continue
			}
			if len(ctx.chiefFitSurfaces) > 0 && !seedContainsInt(ctx.chiefFitSurfaces, s.ID) {
				continue
			}
			if e := env[s.ID]; e > 0 {
				if r := e / (s.Diameter / 2); r > worst {
					worst = r
				}
			}
		}
	}
	return worst
}

// fitChiefRays scales the group powers named by chief_fit and keeps the
// scaling whose beam fits the clear apertures best. The cam is re-solved at
// every trial, so the EFL target still holds; only the front group's strength
// (and the gaps the cam picks around it) changes. A stronger front group bends
// the off-axis chief ray towards the axis before the beam reaches the middle
// of the barrel, which is where a flat-plate zoom is otherwise clipped.
func fitChiefRays(opt *optimize.Optimizer, x []float64, ctx *seedContext) {
	if len(ctx.chiefFitIdx) == 0 {
		return
	}
	best := apertureFitRatio(opt, x, ctx)
	if best <= ctx.chiefFitRatio {
		return
	}
	base := append([]float64(nil), x...)
	bestK := 1.0
	for _, k := range ctx.chiefFitSteps {
		copy(x, base)
		for j, idx := range ctx.chiefFitIdx {
			v := base[idx] * k
			if j < len(ctx.chiefFitBnds) {
				if v < ctx.chiefFitBnds[j].Min {
					v = ctx.chiefFitBnds[j].Min
				}
				if v > ctx.chiefFitBnds[j].Max {
					v = ctx.chiefFitBnds[j].Max
				}
			}
			x[idx] = v
		}
		r := apertureFitRatio(opt, x, ctx)
		if r < best {
			best, bestK = r, k
		}
		if r <= ctx.chiefFitRatio {
			break
		}
	}
	copy(x, base)
	if bestK != 1.0 {
		for j, idx := range ctx.chiefFitIdx {
			v := base[idx] * bestK
			if j < len(ctx.chiefFitBnds) {
				if v < ctx.chiefFitBnds[j].Min {
					v = ctx.chiefFitBnds[j].Min
				}
				if v > ctx.chiefFitBnds[j].Max {
					v = ctx.chiefFitBnds[j].Max
				}
			}
			x[idx] = v
		}
	}
}

func evaluateSeedSample(opt *optimize.Optimizer, x []float64, ctx *seedContext) (seed.Candidate, int, string) {
	if ctx.firstOrder && len(ctx.firstOrderGroups) == 3 {
		repairFirstOrderGroups(opt, x, ctx)
	} else if ctx.firstOrder {
		repairFirstOrder6(opt, x, ctx)
	}
	if ctx.powerRepair {
		repairFirstOrder(opt, x, ctx)
	}
	if ctx.thicknessRepair {
		repairThickness(opt, x, ctx)
	}
	if ctx.chiefFit {
		fitChiefRays(opt, x, ctx)
	}
	geo, _ := opt.FinalConfigs(x)

	// Stop-diameter repair: EPD is linear in the stop diameter for a fixed
	// layout, so one paraxial trace per config gives the exact scale factor.
	changed := false
	for cfg, sv := range ctx.stopVars {
		target := ctx.epdTargets[cfg]
		if target <= 0 {
			continue
		}
		surfaces := geo[cfg]
		if len(surfaces) == 0 {
			continue
		}
		pr := paraxial.Compute(types.System{Surfaces: surfaces, StopSurface: ctx.stopSurface}, ctx.wavelength, ctx.gc, 0, nil)
		d := stopDiameter(surfaces, ctx.stopSurface)
		if d <= 0 || pr.EntrancePupilDiameter <= 0 || math.IsNaN(pr.EntrancePupilDiameter) {
			continue
		}
		newD := d * target / pr.EntrancePupilDiameter * ctx.stopMargin
		if newD < sv.min {
			newD = sv.min
		}
		if newD > sv.max {
			newD = sv.max
		}
		if math.Abs(newD-d) > 1e-12 {
			x[sv.idx] = newD
			changed = true
		}
	}
	if changed {
		geo, _ = opt.FinalConfigs(x)
	}
	// Stage 0→1: geometry. The cheap first-order gates run here, before the
	// expensive chief grid, so a sample that fails EFL/EPD/track never pays for
	// a pupil trace and the rejection reason names the gate that actually
	// stopped it.
	type cfgEval struct {
		cfg       *optimize.ConfigInput
		surfaces  []types.Surface
		sys       types.System
		fields    []types.FieldDef
		epdTarget float64
		deferEPD  bool
	}
	evals := make([]cfgEval, 0, len(ctx.configs))
	for ci := range ctx.configs {
		cfg := &ctx.configs[ci]
		surfaces := geo[cfg.ID]
		if len(surfaces) == 0 {
			return seed.Candidate{}, 0, "no_geometry:" + cfg.ID
		}
		for i := range surfaces {
			if surfaces[i].Thickness < -1e-9 {
				return seed.Candidate{}, 0, "geometry:" + cfg.ID
			}
			// The last surface is the image plane (a dummy thickness); every
			// surface before it needs a real separation. A cam that drives an
			// airspace to zero has not found a usable zoom.
			if i < len(surfaces)-1 && surfaces[i].Thickness < ctx.minGap {
				return seed.Candidate{}, 0, fmt.Sprintf("gap:%s/%d", cfg.ID, surfaces[i].ID)
			}
		}
		for _, sid := range ctx.edgeSurfaces {
			op := types.ConstraintOperand{
				Kind: types.ConstraintInequalityLower, Measure: types.MeasureEdgeThickness,
				Surface: sid, Lower: 0.1, Active: true,
			}
			if constraint.Evaluate(op, surfaces, 0, ctx.gc, 0, 1, cfg.StopSurface, 0, 0) < ctx.minEdge {
				return seed.Candidate{}, 0, fmt.Sprintf("edge:%s/%d", cfg.ID, sid)
			}
		}
		sys := types.System{Surfaces: surfaces, StopSurface: cfg.StopSurface}
		pr := paraxial.Compute(sys, ctx.wavelength, ctx.gc, ctx.objectHeight, nil)
		if math.IsNaN(pr.FocalLength) || math.IsInf(pr.FocalLength, 0) {
			return seed.Candidate{}, 1, "numerical:" + cfg.ID
		}
		efl := math.Abs(pr.FocalLength)
		if t := ctx.eflTargets[cfg.ID]; t > 0 && math.Abs(efl-t) > ctx.eflTol*t {
			return seed.Candidate{}, 1, "efl:" + cfg.ID
		}
		if ctx.maxTrack > 0 && pr.TotalTrack > ctx.maxTrack {
			return seed.Candidate{}, 1, "track:" + cfg.ID
		}
		e := cfgEval{
			cfg:      cfg,
			surfaces: surfaces,
			sys:      sys,
			fields:   fieldDefsFromItems(cfg.Fields),
		}
		if t := ctx.epdTargets[cfg.ID]; t > 0 {
			if pr.EntrancePupilDiameter > 0 {
				if math.Abs(pr.EntrancePupilDiameter-t) > ctx.epdTol*t {
					return seed.Candidate{}, 1, "epd:" + cfg.ID
				}
			} else {
				// A stop-free system reports its EPD only once the chief grid
				// has found the pupil; check it after the grid.
				e.deferEPD = true
				e.epdTarget = t
			}
		}
		evals = append(evals, e)
	}

	// Size the auto apertures only for the paraxial survivors: the geometric
	// 8-ray extent sizing costs ~78 ms per sample, and only a fraction of a
	// percent reaches this stage.
	if ctx.hasAutoAperture {
		aps := opt.FinalApertures(x)
		for ei := range evals {
			applyApertures(evals[ei].surfaces, aps[evals[ei].cfg.ID])
		}
	}

	// Stage 1→2: throughput and spot, on the same chief grid `zoom` uses.
	var powers []float64
	score := 0.0
	maxSpot := 0.0
	throughputMin := 1.0
	for ei := range evals {
		e := &evals[ei]
		results := chief.DetermineChiefRaysGridMode(
			e.sys, e.fields, ctx.refSurface, ctx.coarseRays, ctx.gc, ctx.pol, ctx.wavelength,
			false, ctx.gridType, nil, nil, wavelengthValues(e.cfg.Wavelengths),
			ctx.pupilModel, ctx.numRings, ctx.numSpokes, ctx.rayDefinition,
		)
		if len(results) == 0 {
			return seed.Candidate{}, 2, "field_unreachable:" + e.cfg.ID
		}
		for fi, r := range results {
			if r.PrescribedTotal == 0 {
				return seed.Candidate{}, 2, "field_unreachable:" + e.cfg.ID
			}
			ratio := float64(r.PrescribedTraced) / float64(r.PrescribedTotal)
			if ratio < throughputMin {
				throughputMin = ratio
			}
			if ratio < ctx.minThroughput {
				reason := fmt.Sprintf("throughput:%s/%d=%.2f", e.cfg.ID, fi, ratio)
				if sid := clipSurface(r); sid > 0 {
					reason += fmt.Sprintf("@%d", sid)
				}
				return seed.Candidate{}, 2, reason
			}
			if r.SpotStats == nil {
				continue
			}
			spot := r.SpotStats.RMS_R
			if math.IsNaN(spot) || math.IsInf(spot, 0) {
				return seed.Candidate{}, 3, "numerical:" + e.cfg.ID
			}
			w := 1.0
			if ei < len(ctx.fieldWeights) && fi < len(ctx.fieldWeights[ei]) && ctx.fieldWeights[ei][fi] > 0 {
				w = ctx.fieldWeights[ei][fi]
			}
			score += e.cfg.Weight * w * (spot / seedSpotScale) * (spot / seedSpotScale)
			if spot > maxSpot {
				maxSpot = spot
			}
		}
		if e.deferEPD {
			chiefRays := make([]types.ChiefRayResult, 0, len(results))
			for _, r := range results {
				chiefRays = append(chiefRays, types.ChiefRayResult{
					FieldAngle:    r.FieldAngle,
					EntrancePupil: r.EntrancePupil,
					ImageHeight:   r.ImageHeight,
				})
			}
			pr := paraxial.Compute(e.sys, ctx.wavelength, ctx.gc, ctx.objectHeight, chiefRays)
			if math.Abs(pr.EntrancePupilDiameter-e.epdTarget) > ctx.epdTol*e.epdTarget {
				return seed.Candidate{}, 2, "epd:" + e.cfg.ID
			}
		}
		if ei == 0 {
			powers = paraxial.ElementPowers(e.surfaces, ctx.wavelength, ctx.gc)
		}
	}
	if math.IsNaN(score) || math.IsInf(score, 0) {
		return seed.Candidate{}, 3, "numerical"
	}
	return seed.Candidate{
		X:             x,
		Score:         score,
		Powers:        powers,
		Pattern:       seed.Pattern(powers),
		ThroughputMin: throughputMin,
		MaxSpot:       maxSpot,
	}, 4, ""
}

// repairFirstOrderGroups is the three-group first-order synthesis: the three
// group total powers drive the three configs' EFLs and the three back-focus
// gaps drive their focus (six Newton variables, six residuals). The element
// splits are fixed from the sample; only the totals and the focus gaps move.
func repairFirstOrderGroups(opt *optimize.Optimizer, x []float64, ctx *seedContext) {
	nG := len(ctx.firstOrderGroups)
	nC := len(ctx.configs)
	if nG != 3 || nC != 3 || len(ctx.firstOrderFocus) != nC {
		return
	}
	var target [3]float64
	for i := range ctx.configs {
		t := ctx.eflTargets[ctx.configs[i].ID]
		if t <= 0 {
			return
		}
		target[i] = t
	}
	focusIdx := make([]int, nC)
	focusBnds := make([]thicknessVar, nC)
	for i := range ctx.configs {
		fv, ok := ctx.firstOrderFocus[ctx.configs[i].ID]
		if !ok {
			return
		}
		focusIdx[i] = fv.idx
		focusBnds[i] = fv
	}
	totals := make([]float64, nG)
	splits := make([]float64, nG)
	for gi := range ctx.firstOrderGroups {
		g := &ctx.firstOrderGroups[gi]
		t := x[g.idx[0]] + x[g.idx[1]]
		if t != 0 {
			splits[gi] = x[g.idx[0]] / t
		} else {
			splits[gi] = 0.5
		}
		totals[gi] = t
	}
	bestX := append([]float64(nil), x...)
	best := math.Inf(1)
	lm := 1e-3
	for iter := 0; iter < ctx.firstOrderIter; iter++ {
		f := firstOrder6Residual(opt, x, ctx, target)
		norm := maxAbsSlice(f)
		if norm < 1e-4 {
			return
		}
		if norm < best {
			best = norm
			copy(bestX, x)
		}
		n := nG + nC
		jac := make([][]float64, n)
		for i := range jac {
			jac[i] = make([]float64, n)
		}
		for gj := 0; gj < nG; gj++ {
			xt := append([]float64(nil), x...)
			setGroupPower(xt, gj, totals[gj]+1e-4, splits[gj], ctx)
			fp := firstOrder6Residual(opt, xt, ctx, target)
			for i := 0; i < n; i++ {
				jac[i][gj] = (fp[i] - f[i]) / 1e-4
			}
		}
		for ci := 0; ci < nC; ci++ {
			xt := append([]float64(nil), x...)
			xt[focusIdx[ci]] += 1e-4
			fp := firstOrder6Residual(opt, xt, ctx, target)
			for i := 0; i < n; i++ {
				jac[i][nG+ci] = (fp[i] - f[i]) / 1e-4
			}
		}
		// Levenberg-Marquardt: (JᵀJ + λ·diag) dx = −Jᵀf. The normal
		// equations handle the ill-conditioned EFL block that made the plain
		// Newton step explode.
		A := make([][]float64, n)
		g := make([]float64, n)
		for i := 0; i < n; i++ {
			A[i] = make([]float64, n)
			for j := 0; j < n; j++ {
				sum := 0.0
				for k := 0; k < n; k++ {
					sum += jac[k][i] * jac[k][j]
				}
				A[i][j] = sum
			}
			sum := 0.0
			for k := 0; k < n; k++ {
				sum += jac[k][i] * f[k]
			}
			g[i] = sum
		}
		improved := false
		for attempt := 0; attempt < 6; attempt++ {
			M := make([][]float64, n)
			rhs := make([]float64, n)
			for i := 0; i < n; i++ {
				M[i] = make([]float64, n)
				copy(M[i], A[i])
				d := A[i][i]
				if d < 1e-12 {
					d = 1e-12
				}
				M[i][i] += lm * d
				rhs[i] = -g[i]
			}
			dx, ok := solveLinear(M, rhs)
			if !ok {
				lm *= 10
				continue
			}
			xt := append([]float64(nil), x...)
			for gj := 0; gj < nG; gj++ {
				setGroupPower(xt, gj, totals[gj]+dx[gj], splits[gj], ctx)
			}
			for ci := 0; ci < nC; ci++ {
				v := x[focusIdx[ci]] + dx[nG+ci]
				if v < focusBnds[ci].min {
					v = focusBnds[ci].min
				} else if v > focusBnds[ci].max {
					v = focusBnds[ci].max
				}
				xt[focusIdx[ci]] = v
			}
			if fn := maxAbsSlice(firstOrder6Residual(opt, xt, ctx, target)); fn < norm {
				copy(x, xt)
				for gj := 0; gj < nG; gj++ {
					totals[gj] += dx[gj]
					if gg := ctx.firstOrderGroups[gj]; totals[gj] < gg.min {
						totals[gj] = gg.min
					} else if totals[gj] > gg.max {
						totals[gj] = gg.max
					}
				}
				lm /= 3
				improved = true
				break
			}
			lm *= 10
		}
		if !improved {
			break
		}
	}
	if final := maxAbsSlice(firstOrder6Residual(opt, x, ctx, target)); final > best {
		copy(x, bestX)
	}
}

// setGroupPower writes a group total split into its two element power
// variables, clamped to each element's bounds.
func setGroupPower(x []float64, gi int, total, split float64, ctx *seedContext) {
	g := &ctx.firstOrderGroups[gi]
	if total < g.min {
		total = g.min
	} else if total > g.max {
		total = g.max
	}
	v0 := total * split
	v1 := total * (1 - split)
	if v0 < g.bnds[0].Min {
		v0 = g.bnds[0].Min
	} else if v0 > g.bnds[0].Max {
		v0 = g.bnds[0].Max
	}
	if v1 < g.bnds[1].Min {
		v1 = g.bnds[1].Min
	} else if v1 > g.bnds[1].Max {
		v1 = g.bnds[1].Max
	}
	x[g.idx[0]] = v0
	x[g.idx[1]] = v1
}

// repairFirstOrder6 is the group-level first-order synthesis: a six-variable
// Newton on every element power with the sampled zoom gaps fixed, driving the
// three configs' paraxial EFL and focus (six residuals) to their targets. The
// cam is not used here; the gaps are searched by the sampler.
func repairFirstOrder6(opt *optimize.Optimizer, x []float64, ctx *seedContext) {
	if len(ctx.powerAllIdx) != 6 || len(ctx.configs) != 3 {
		return
	}
	var target [3]float64
	for i := range ctx.configs {
		t := ctx.eflTargets[ctx.configs[i].ID]
		if t <= 0 {
			return
		}
		target[i] = t
	}
	bestX := append([]float64(nil), x...)
	best := math.Inf(1)
	for iter := 0; iter < ctx.firstOrderIter; iter++ {
		f := firstOrder6Residual(opt, x, ctx, target)
		norm := maxAbsSlice(f)
		if norm < 1e-6 {
			return
		}
		if norm < best {
			best = norm
			copy(bestX, x)
		}
		n := 6
		jac := make([][]float64, n)
		for i := range jac {
			jac[i] = make([]float64, n)
		}
		for j, idx := range ctx.powerAllIdx {
			xp := append([]float64(nil), x...)
			xp[idx] += 1e-4
			fp := firstOrder6Residual(opt, xp, ctx, target)
			for i := 0; i < n; i++ {
				jac[i][j] = (fp[i] - f[i]) / 1e-4
			}
		}
		step, ok := solveLinear(jac, f)
		if !ok {
			break
		}
		// Backtracking line search: a full Newton step on a random zoom can
		// overshoot; halve it until the residual norm improves.
		lambda := 1.0
		accepted := false
		for trial := 0; trial < 4; trial++ {
			xt := append([]float64(nil), x...)
			for j, idx := range ctx.powerAllIdx {
				v := x[idx] - lambda*step[j]
				if b := ctx.powerAllBnds[j]; v < b.Min {
					v = b.Min
				} else if v > b.Max {
					v = b.Max
				}
				xt[idx] = v
			}
			if fn := maxAbsSlice(firstOrder6Residual(opt, xt, ctx, target)); fn < norm {
				copy(x, xt)
				accepted = true
				break
			}
			lambda *= 0.5
		}
		if !accepted {
			break
		}
	}
	if final := maxAbsSlice(firstOrder6Residual(opt, x, ctx, target)); final > best {
		copy(x, bestX)
	}
}

// firstOrder6Residual returns three EFL errors followed by three defocus
// errors (BFL − airspace to the image plane).
func firstOrder6Residual(opt *optimize.Optimizer, x []float64, ctx *seedContext, target [3]float64) []float64 {
	r := make([]float64, 0, 6)
	geo, _ := opt.FinalConfigs(x)
	for ci := range ctx.configs {
		surfaces := geo[ctx.configs[ci].ID]
		if len(surfaces) == 0 {
			r = append(r, 1e6, 1e6)
			continue
		}
		pr := paraxial.Compute(types.System{Surfaces: surfaces, StopSurface: ctx.configs[ci].StopSurface}, ctx.wavelength, ctx.gc, ctx.objectHeight, nil)
		if math.IsNaN(pr.FocalLength) || math.IsInf(pr.FocalLength, 0) {
			r = append(r, 1e6, 1e6)
			continue
		}
		r = append(r, math.Abs(pr.FocalLength)-target[ci], pr.SecondPrincipalFocus-distanceToImagePlane(surfaces))
	}
	return r
}

// distanceToImagePlane is the airspace from the last refracting surface to the
// image plane, the same measure the cam uses for its defocus residual.
func distanceToImagePlane(surfaces []types.Surface) float64 {
	b := len(surfaces) - 1
	for b > 0 && surfaces[b].Radius() == 0 && surfaces[b].Thickness == 0 {
		b--
	}
	d := 0.0
	for j := b; j < len(surfaces)-1; j++ {
		d += surfaces[j].Thickness
	}
	return d
}

func maxAbsSlice(v []float64) float64 {
	m := 0.0
	for _, x := range v {
		if a := math.Abs(x); a > m {
			m = a
		}
	}
	return m
}

// solveLinear solves the n×n system a·x = b with Gauss-Jordan elimination.
func solveLinear(a [][]float64, b []float64) ([]float64, bool) {
	n := len(b)
	if n == 0 || len(a) != n {
		return nil, false
	}
	m := make([][]float64, n)
	for i := 0; i < n; i++ {
		m[i] = make([]float64, n+1)
		copy(m[i], a[i])
		m[i][n] = b[i]
	}
	for col := 0; col < n; col++ {
		piv := col
		for r := col + 1; r < n; r++ {
			if math.Abs(m[r][col]) > math.Abs(m[piv][col]) {
				piv = r
			}
		}
		if math.Abs(m[piv][col]) < 1e-12 {
			return nil, false
		}
		m[col], m[piv] = m[piv], m[col]
		for r := 0; r < n; r++ {
			if r == col {
				continue
			}
			f := m[r][col] / m[col][col]
			for c := col; c <= n; c++ {
				m[r][c] -= f * m[col][c]
			}
		}
	}
	out := make([]float64, n)
	for i := 0; i < n; i++ {
		out[i] = m[i][n] / m[i][i]
	}
	return out, true
}

// repairThickness grows each shared element thickness by the amount its worst
// config's glass edge is below minEdge. The edge scales 1:1 with the centre
// thickness at a fixed diameter, so one pass is exact; the growth is clamped to
// the variable bounds and shared across configs (the max requirement wins).
func repairThickness(opt *optimize.Optimizer, x []float64, ctx *seedContext) {
	if len(ctx.thicknessVars) == 0 {
		return
	}
	geo, _ := opt.FinalConfigs(x)
	need := make(map[int]float64)
	for ci := range ctx.configs {
		surfaces := geo[ctx.configs[ci].ID]
		if len(surfaces) == 0 {
			continue
		}
		for _, sid := range ctx.edgeSurfaces {
			op := types.ConstraintOperand{
				Kind: types.ConstraintInequalityLower, Measure: types.MeasureEdgeThickness,
				Surface: sid, Lower: ctx.minEdge, Active: true,
			}
			edge := constraint.Evaluate(op, surfaces, 0, ctx.gc, 0, 1, ctx.configs[ci].StopSurface, 0, 0)
			if d := ctx.minEdge - edge; d > need[sid] {
				need[sid] = d
			}
		}
	}
	for sid, d := range need {
		tv, ok := ctx.thicknessVars[sid]
		if !ok || d <= 0 {
			continue
		}
		v := x[tv.idx] + d
		if v < tv.min {
			v = tv.min
		}
		if v > tv.max {
			v = tv.max
		}
		x[tv.idx] = v
	}
}

// repairFirstOrder is the first-order power solve: a 3-variable Newton on the
// named element powers, with the cam re-solved at every trial, so the three
// configs' paraxial EFLs meet their targets. It keeps the best point seen (a
// Newton step can overshoot) and clamps every update to the variable bounds.
func repairFirstOrder(opt *optimize.Optimizer, x []float64, ctx *seedContext) {
	if len(ctx.powerRepairIdx) != 3 || len(ctx.configs) != 3 {
		return
	}
	var target [3]float64
	for i := range ctx.configs {
		t := ctx.eflTargets[ctx.configs[i].ID]
		if t <= 0 {
			return
		}
		target[i] = t
	}
	bestX := append([]float64(nil), x...)
	best := math.Inf(1)
	for iter := 0; iter < ctx.powerRepairIter; iter++ {
		f := firstOrderResidual(opt, x, ctx, target)
		norm := maxAbs3(f)
		if norm < 1e-6 {
			return
		}
		if norm < best {
			best = norm
			copy(bestX, x)
		}
		var jac [3][3]float64
		for j, idx := range ctx.powerRepairIdx {
			xp := append([]float64(nil), x...)
			xp[idx] += ctx.powerRepairStep
			fp := firstOrderResidual(opt, xp, ctx, target)
			for i := 0; i < 3; i++ {
				jac[i][j] = (fp[i] - f[i]) / ctx.powerRepairStep
			}
		}
		step, ok := solve3(jac, f)
		if !ok {
			break
		}
		for j, idx := range ctx.powerRepairIdx {
			v := x[idx] - step[j]
			if b := ctx.powerRepairBnds[j]; v < b.Min {
				v = b.Min
			} else if v > b.Max {
				v = b.Max
			}
			x[idx] = v
		}
	}
	if final := maxAbs3(firstOrderResidual(opt, x, ctx, target)); final > best {
		copy(x, bestX)
	}
}

// firstOrderResidual returns |EFL| − target for every config, with the cam
// re-solved for the trial power vector.
func firstOrderResidual(opt *optimize.Optimizer, x []float64, ctx *seedContext, target [3]float64) [3]float64 {
	var r [3]float64
	geo, _ := opt.FinalConfigs(x)
	for i := range ctx.configs {
		surfaces := geo[ctx.configs[i].ID]
		if len(surfaces) == 0 {
			r[i] = 1e6
			continue
		}
		pr := paraxial.Compute(types.System{Surfaces: surfaces, StopSurface: ctx.configs[i].StopSurface}, ctx.wavelength, ctx.gc, ctx.objectHeight, nil)
		if math.IsNaN(pr.FocalLength) || math.IsInf(pr.FocalLength, 0) {
			r[i] = 1e6
			continue
		}
		r[i] = math.Abs(pr.FocalLength) - target[i]
	}
	return r
}

// solve3 solves the 3x3 system jac·x = rhs with Gauss-Jordan elimination and
// returns x.
func solve3(jac [3][3]float64, rhs [3]float64) ([3]float64, bool) {
	var m [3][4]float64
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			m[i][j] = jac[i][j]
		}
		m[i][3] = rhs[i]
	}
	for col := 0; col < 3; col++ {
		piv := col
		for r := col + 1; r < 3; r++ {
			if math.Abs(m[r][col]) > math.Abs(m[piv][col]) {
				piv = r
			}
		}
		if math.Abs(m[piv][col]) < 1e-12 {
			return [3]float64{}, false
		}
		m[col], m[piv] = m[piv], m[col]
		for r := 0; r < 3; r++ {
			if r == col {
				continue
			}
			f := m[r][col] / m[col][col]
			for c := col; c < 4; c++ {
				m[r][c] -= f * m[col][c]
			}
		}
	}
	var out [3]float64
	for i := 0; i < 3; i++ {
		out[i] = m[i][3] / m[i][i]
	}
	return out, true
}

func maxAbs3(v [3]float64) float64 {
	m := 0.0
	for _, x := range v {
		if a := math.Abs(x); a > m {
			m = a
		}
	}
	return m
}

// clipSurface returns the surface on which most of a field's failed grid rays
// stopped (0 when the result carries no failed-point detail). It turns a
// throughput rejection into "which surface is the wall".
func clipSurface(r chief.Result) int {
	counts := make(map[int]int)
	for _, gp := range r.GridPoints {
		if gp.ImageX == nil && gp.ErrorSurface > 0 {
			counts[gp.ErrorSurface]++
		}
	}
	best, n := 0, 0
	for sid, c := range counts {
		if c > n || (c == n && sid < best) {
			best, n = sid, c
		}
	}
	return best
}

// stopDiameter returns the diameter of the surface with the given ID.
func stopDiameter(surfaces []types.Surface, id int) float64 {
	for i := range surfaces {
		if surfaces[i].ID == id {
			return surfaces[i].Diameter
		}
	}
	return 0
}

// buildSeedCandidate materialises one kept candidate: its metrics, variable
// values, element-power fingerprint and (with --save) its YAML file.
func buildSeedCandidate(opt *optimize.Optimizer, input *types.Input, cand seed.Candidate, position int, saveStem, saveExt string, gc *glass.Catalog) types.SeedCandidate {
	m := types.SeedCandidate{
		Index:        position,
		SampleIndex:  cand.Index,
		Score:        cand.Score,
		PowerPattern: cand.Pattern,
		Variables:    buildMultiVarStates(input.Optimization, cand.X),
	}
	geo, _ := opt.FinalConfigs(cand.X)
	wl := effectiveReferenceWavelength(input.Chief)
	for ci := range input.Configs {
		cfg := input.Configs[ci]
		surfaces := geo[cfg.ID]
		if len(surfaces) == 0 {
			continue
		}
		stop := 0
		if input.Chief != nil {
			stop = input.Chief.StopSurface
		}
		if len(cfg.RayPaths) > 0 && cfg.RayPaths[0].StopSurface > 0 {
			stop = cfg.RayPaths[0].StopSurface
		}
		pr := paraxial.Compute(types.System{Surfaces: surfaces, StopSurface: stop}, wl, gc, 0, nil)
		eflTarget := 0.0
		if input.Cam != nil {
			for _, t := range input.Cam.Targets {
				if t.Config == cfg.ID {
					eflTarget = t.EFL
				}
			}
		}
		epdTarget := 0.0
		for _, c := range cfg.Constraints {
			if string(c.Measure) == "entrance_pupil_diameter" && c.Target > 0 {
				epdTarget = c.Target
			}
		}
		efl := math.Abs(pr.FocalLength)
		m.EFL = append(m.EFL, types.SeedMetric{Config: cfg.ID, Value: efl, Target: eflTarget, Residual: efl - eflTarget})
		m.EPD = append(m.EPD, types.SeedMetric{Config: cfg.ID, Value: pr.EntrancePupilDiameter, Target: epdTarget, Residual: pr.EntrancePupilDiameter - epdTarget})
		m.Track = append(m.Track, types.SeedMetric{Config: cfg.ID, Value: pr.TotalTrack})
		m.Features = append(m.Features, types.ConfigFeatures{ID: cfg.ID, ElementPowers: paraxial.ElementPowers(surfaces, wl, gc)})
	}
	m.ThroughputMin = cand.ThroughputMin
	m.MaxSpotRMS = cand.MaxSpot
	if saveStem != "" {
		m.File = fmt.Sprintf("%s%d%s", saveStem, position, saveExt)
		saveSeedCandidate(*input, opt, cand.X, m.File)
	}
	return m
}

// applySeedCandidate writes one candidate's prescription (with the cam solve
// and the sized apertures) into the output document.
func applySeedCandidate(input *types.Input, opt *optimize.Optimizer, x []float64) {
	geo, glasses := opt.FinalConfigs(x)
	apertures := opt.FinalApertures(x)
	for i := range input.Configs {
		if s, ok := geo[input.Configs[i].ID]; ok {
			applyApertures(s, apertures[input.Configs[i].ID])
			input.Configs[i].Surfaces = s
		}
	}
	if len(glasses) > 0 && input.GlassCatalog != nil {
		input.GlassCatalog.Entries = append(input.GlassCatalog.Entries, glasses...)
	}
}

// saveSeedCandidate writes one candidate as a pipeline-compatible input file.
func saveSeedCandidate(input types.Input, opt *optimize.Optimizer, x []float64, path string) {
	clone := input
	clone.Configs = make([]types.Config, len(input.Configs))
	copy(clone.Configs, input.Configs)
	geo, glasses := opt.FinalConfigs(x)
	apertures := opt.FinalApertures(x)
	for i := range clone.Configs {
		if s, ok := geo[clone.Configs[i].ID]; ok {
			applyApertures(s, apertures[clone.Configs[i].ID])
			clone.Configs[i].Surfaces = s
		}
	}
	if len(glasses) > 0 && clone.GlassCatalog != nil {
		clone.GlassCatalog.Entries = append(clone.GlassCatalog.Entries, glasses...)
	}
	withOutputMetadata(&clone, "seed", subcmdArgs())
	data, err := yaml.Marshal(clone)
	if err != nil {
		errExitf("Error marshaling seed candidate %s: %v", path, err)
	}
	if err := writeFileAtomic(path, data); err != nil {
		errExitf("Error writing seed candidate %s: %v", path, err)
	}
}

// resolveSeedConfig applies the CLI overrides (CLI wins) and writes the flags
// that were actually given back into optimization.seed. The built-in defaults
// are resolved into the returned effective config only: they are reported in
// seed_result.params, not injected into the document.
func resolveSeedConfig(input *types.Input, o *clispec.Options) types.SeedConfig {
	if input.Optimization.Seed == nil {
		input.Optimization.Seed = &types.SeedConfig{}
	}
	sc := input.Optimization.Seed
	if o.Set("samples") {
		sc.Samples = o.Int("samples")
	}
	if o.Set("top-n") {
		sc.TopN = o.Int("top-n")
	}
	if o.Set("mode") {
		sc.Mode = o.String("mode")
	}
	if o.Set("space") {
		sc.Space = o.String("space")
	}
	if o.Set("jitter") {
		sc.Jitter = o.Float("jitter")
	}
	if o.Set("coarse-rays") {
		sc.CoarseRays = o.Int("coarse-rays")
	}
	if o.Set("min-throughput") {
		sc.MinThroughput = o.Float("min-throughput")
	}
	if o.Set("epd-tolerance") {
		sc.EPDTolerance = o.Float("epd-tolerance")
	}
	if o.Set("stop-margin") {
		sc.StopMargin = o.Float("stop-margin")
	}
	if o.Set("min-edge") {
		sc.MinEdge = o.Float("min-edge")
	}
	if o.Set("max-track") {
		sc.MaxTrack = o.Float("max-track")
	}
	if o.Set("diversity") {
		sc.Diversity = o.Float("diversity")
	}
	if o.Set("seed") {
		sc.Seed = int64(o.Int("seed"))
	}
	if o.Set("workers") {
		sc.Workers = o.Int("workers")
	}

	eff := *sc
	if eff.Samples <= 0 {
		eff.Samples = 1000
	}
	if eff.TopN <= 0 {
		eff.TopN = 10
	}
	if eff.Mode == "" {
		eff.Mode = "uniform"
	}
	if eff.Space == "" {
		eff.Space = "bounds"
	}
	if eff.Jitter <= 0 {
		eff.Jitter = 0.3
	}
	if eff.CoarseRays <= 0 {
		eff.CoarseRays = 16
	}
	if eff.MinThroughput <= 0 {
		eff.MinThroughput = 0.9
	}
	if eff.EFLTolerance <= 0 {
		eff.EFLTolerance = 0.01
	}
	if eff.EPDTolerance <= 0 {
		eff.EPDTolerance = 0.05
	}
	if eff.StopMargin <= 0 {
		eff.StopMargin = 1.0
	}
	if eff.MinEdge <= 0 {
		eff.MinEdge = 0.1
	}
	if eff.PowerRepair && eff.PowerRepairIterations <= 0 {
		eff.PowerRepairIterations = 3
	}
	if eff.FirstOrder != nil && eff.FirstOrder.Enabled && eff.FirstOrder.Iterations <= 0 {
		gp := *eff.FirstOrder
		gp.Iterations = 8
		eff.FirstOrder = &gp
	}
	if gp := eff.GroupPower; gp != nil {
		copyGP := *gp
		if copyGP.SplitMin == 0 && copyGP.SplitMax == 0 {
			copyGP.SplitMin, copyGP.SplitMax = -0.5, 1.5
		}
		eff.GroupPower = &copyGP
	}
	if eff.MinGap <= 0 {
		eff.MinGap = 0.05
	}
	if eff.Diversity < 0 {
		eff.Diversity = 0
	}
	if eff.Seed == 0 {
		eff.Seed = 1
	}
	return eff
}

func validateSeedConfig(sc types.SeedConfig) error {
	switch sc.Mode {
	case "uniform", "lhs":
	default:
		return fmt.Errorf("optimization.seed.mode %q: want uniform or lhs", sc.Mode)
	}
	switch sc.Space {
	case "bounds", "jitter":
	default:
		return fmt.Errorf("optimization.seed.space %q: want bounds or jitter", sc.Space)
	}
	if sc.MinThroughput > 1 {
		return fmt.Errorf("optimization.seed.min_throughput %v: want a fraction in (0,1]", sc.MinThroughput)
	}
	if sc.MaxTrack < 0 {
		return fmt.Errorf("optimization.seed.max_track %v: want a positive length or 0", sc.MaxTrack)
	}
	if sc.MinGap < 0 {
		return fmt.Errorf("optimization.seed.min_gap %v: want a positive length or 0", sc.MinGap)
	}
	if gp := sc.GroupPower; gp != nil && gp.Enabled {
		if len(gp.Groups) == 0 {
			return fmt.Errorf("optimization.seed.group_power: at least one group is required")
		}
		for i, g := range gp.Groups {
			if len(g.Variables) < 1 || len(g.Variables) > 2 {
				return fmt.Errorf("optimization.seed.group_power.groups[%d]: want one or two variables", i)
			}
			if !(g.Min < g.Max) {
				return fmt.Errorf("optimization.seed.group_power.groups[%d]: min %v must be below max %v", i, g.Min, g.Max)
			}
		}
		if !(gp.SplitMin == 0 && gp.SplitMax == 0) && !(gp.SplitMin < gp.SplitMax) {
			return fmt.Errorf("optimization.seed.group_power: split_min %v must be below split_max %v", gp.SplitMin, gp.SplitMax)
		}
	}
	return nil
}

// stopVariableIndices maps each config to its stop-diameter variable. Local
// variables follow the active shared variables in the optimizer's vector, so
// the index is derived from that same order.
func stopVariableIndices(opt *types.OptimizationConfig, stopSurface int) map[string]stopVar {
	out := make(map[string]stopVar)
	if opt == nil || stopSurface <= 0 {
		return out
	}
	shared := 0
	for i := range opt.SharedVariables {
		if opt.SharedVariables[i].Active {
			shared++
		}
	}
	local := 0
	for i := range opt.LocalVariables {
		lv := &opt.LocalVariables[i]
		if !lv.Active {
			continue
		}
		idx := shared + local
		local++
		if lv.Target.Param == "diameter" && lv.Target.ID == stopSurface {
			out[lv.Config] = stopVar{idx: idx, min: lv.Min, max: lv.Max}
		}
	}
	return out
}

// applyGroupPowerSamples overwrites the group's element power variables with a
// group-level draw: the group total is sampled in [min,max] and split between
// its element variables (a split outside [0,1] gives the elements opposite
// signs). The other variables keep their independent draw. The values are
// clamped to each variable's bounds.
func applyGroupPowerSamples(rng *rand.Rand, samples [][]float64, vars []dls.VariableInfo, active []int, gp *types.SeedGroupPowerConfig) {
	activePos := make(map[int]int, len(active))
	for j, vi := range active {
		activePos[vi] = j
	}
	type grp struct {
		idx    []int
		lo, hi float64
	}
	var groups []grp
	for _, g := range gp.Groups {
		var idx []int
		for _, name := range g.Variables {
			found := -1
			for i := range vars {
				if vars[i].Name == name {
					found = i
					break
				}
			}
			if found < 0 {
				errExitf("Error: optimization.seed.group_power: no variable named %q", name)
			}
			if vars[found].Param != "power" {
				errExitf("Error: optimization.seed.group_power: %q is a %q variable, not a power variable", name, vars[found].Param)
			}
			if _, ok := activePos[found]; !ok {
				errExitf("Error: optimization.seed.group_power: %q is pinned (Min == Max)", name)
			}
			idx = append(idx, found)
		}
		if len(idx) < 1 || len(idx) > 2 {
			errExitf("Error: optimization.seed.group_power: each group needs one or two variables (got %d)", len(idx))
		}
		groups = append(groups, grp{idx: idx, lo: g.Min, hi: g.Max})
	}
	lo, hi := gp.SplitMin, gp.SplitMax
	if lo == 0 && hi == 0 {
		lo, hi = -0.5, 1.5
	}
	for i := range samples {
		for _, g := range groups {
			phi := g.lo + rng.Float64()*(g.hi-g.lo)
			if len(g.idx) == 1 {
				samples[i][activePos[g.idx[0]]] = clampPower(vars[g.idx[0]], phi)
				continue
			}
			r := lo + rng.Float64()*(hi-lo)
			samples[i][activePos[g.idx[0]]] = clampPower(vars[g.idx[0]], phi*r)
			samples[i][activePos[g.idx[1]]] = clampPower(vars[g.idx[1]], phi*(1-r))
		}
	}
}

func clampPower(v dls.VariableInfo, x float64) float64 {
	if x < v.Min {
		return v.Min
	}
	if x > v.Max {
		return v.Max
	}
	return x
}

// subset returns the values of x at the active indices.
func subset(x []float64, idx []int) []float64 {
	out := make([]float64, len(idx))
	for i, j := range idx {
		out[i] = x[j]
	}
	return out
}

// scatter writes a sampled active subset back into a full variable vector,
// keeping the inactive variables at their initial values.
func scatter(x0 []float64, idx []int, values []float64) []float64 {
	x := make([]float64, len(x0))
	copy(x, x0)
	for i, j := range idx {
		x[j] = values[i]
	}
	return x
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func reportSeed(res types.SeedResult, sampled, evaluated int) {
	errOut("=== Seed search: %d sample(s) ===", sampled)
	errOut("  sampled %d  evaluated %d  feasible %d  kept %d", res.Sampled, res.Evaluated, res.Feasible, res.Kept)
	if len(res.Candidates) == 0 {
		errOut("  no candidate passed the gates (see seed_result.rejected)")
		return
	}
	best := res.Candidates[0]
	errOut("  best score %.6g  throughput %.3f  pattern %s", best.Score, best.ThroughputMin, best.PowerPattern)
	rows := make([]string, 0, len(res.Candidates))
	for _, c := range res.Candidates {
		rows = append(rows, fmt.Sprintf("%d:%.4g", c.Index, c.Score))
	}
	sort.Strings(rows)
	errOut("  kept scores: %v", rows)
}
