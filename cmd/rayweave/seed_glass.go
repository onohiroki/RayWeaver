package main

import (
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hiroki/rayweaver/internal/clispec"
	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/optimize"
	"github.com/hiroki/rayweaver/internal/paraxial"
	"github.com/hiroki/rayweaver/internal/seedgpu"
	"github.com/hiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

type seedGlassSlotInfo struct {
	slot     string
	surface  int
	config   string
	bindings []types.SeedGlassBinding
	nd       float64
	vd       float64
	diag     types.SeedGlassDiagnostics
}

func runSeedGlassRank(data []byte, args []string) {
	fs := flag.NewFlagSet("seed glass rank", flag.ExitOnError)
	opts := clispec.Bind(clispec.SeedGlassRank, fs)
	if err := opts.Parse(args); err != nil {
		errExitf("Error: %v", err)
	}
	verboseFormat := opts.String("verbose-format")
	if verboseFormat == "" {
		verboseFormat = "jsonl"
	}
	switch verboseFormat {
	case "jsonl", "text":
	default:
		errExitf("Error: unknown --verbose-format %q (supported: jsonl, text)", verboseFormat)
	}
	if err := validateSeedKeys(data); err != nil {
		errExitf("Error: %v", err)
	}
	input := parseYAML[types.Input](data)
	if input.Optimization == nil {
		errExitf("Error: 'optimization' is required")
	}
	if input.Chief == nil {
		input.Chief = &types.ChiefInput{}
	}
	opts.WriteBack(&input)
	// --log is the machine-readable record: it always receives JSONL, even when
	// --verbose-format text changes what stderr shows.
	logPath := opts.String("log")
	var logFile *os.File
	if logPath != "" {
		f, err := os.Create(logPath)
		if err != nil {
			errExitf("Error creating log file: %v", err)
		}
		defer f.Close()
		logFile = f
	}
	gc, _ := openGlass(&input, opts.String("glass-dir"), opts.Strings("glass-file")...)
	if gc == nil {
		gc = glass.NewCatalog()
	}
	manufacturers := opts.Strings("manufacturer")
	if input.Optimization.Seed != nil && input.Optimization.Seed.Glass != nil && len(manufacturers) == 0 {
		manufacturers = input.Optimization.Seed.Glass.Manufacturer
	}
	count := 8
	if input.Optimization.Seed != nil && input.Optimization.Seed.Glass != nil && input.Optimization.Seed.Glass.Count > 0 {
		count = input.Optimization.Seed.Glass.Count
	}
	if opts.Set("count") && opts.Int("count") > 0 {
		count = opts.Int("count")
	}
	// The model glass is not a candidate by default: rank proposes real
	// catalog glasses only, so a kept combination always carries real
	// dispersion. include_model: true keeps the model value in the list for
	// a comparison sweep.
	includeModel := false
	if input.Optimization.Seed != nil && input.Optimization.Seed.Glass != nil && input.Optimization.Seed.Glass.IncludeModel != nil {
		includeModel = *input.Optimization.Seed.Glass.IncludeModel
	}
	metric := "ndvd"
	if input.Optimization.Seed != nil && input.Optimization.Seed.Glass != nil && input.Optimization.Seed.Glass.Metric != "" {
		metric = input.Optimization.Seed.Glass.Metric
	}
	if opts.Set("metric") && opts.String("metric") != "" {
		metric = opts.String("metric")
	}

	slots, err := discoverSeedGlassSlots(input, gc)
	if err != nil {
		errExitf("Error: %v", err)
	}
	if len(slots) == 0 {
		errExitf("Error: no nd/vd glass variable slots found (declare nd and vd variables for model glasses)")
	}

	ndMin, ndMax, vdMin, vdMax := glass.DefaultGlassRange()
	ndSpan := ndMax - ndMin
	vdSpan := vdMax - vdMin
	norm := func(nd, vd float64) (float64, float64) { return (nd - ndMin) / ndSpan, (vd - vdMin) / vdSpan }

	cands := catalogGlassCandidates(gc, manufacturers)
	if len(cands) == 0 {
		errExitf("Error: no real catalog glasses found (the catalog has only model glasses; pass --glass-dir or --glass-file)")
	}

	outSlots := make([]types.SeedGlassSlot, 0, len(slots))
	for _, sl := range slots {
		n0, v0 := norm(sl.nd, sl.vd)
		type ranked struct {
			name string
			nd   float64
			vd   float64
			dist float64
		}
		var rs []ranked
		for _, g := range cands {
			nd, vd, ok := glass.NDVD(&g)
			if !ok {
				continue
			}
			n1, v1 := norm(nd, vd)
			d := math.Hypot(n1-n0, v1-v0)
			if metric == "sensitivity" {
				d = seedGlassSensitivityDistance(sl, nd, vd, ndSpan, vdSpan)
			}
			name := g.Name
			if name == "" {
				name = g.Key
			}
			if name == "" {
				name = g.Label
			}
			rs = append(rs, ranked{name: name, nd: nd, vd: vd, dist: d})
		}
		sort.Slice(rs, func(i, j int) bool {
			if rs[i].dist != rs[j].dist {
				return rs[i].dist < rs[j].dist
			}
			return rs[i].name < rs[j].name
		})
		seen := map[string]bool{}
		names := make([]string, 0, count+1)
		add := func(name string) {
			if name == "" || seen[name] {
				return
			}
			seen[name] = true
			names = append(names, name)
		}
		if includeModel {
			add(seedGlassModelName(sl.nd, sl.vd))
		}
		for _, r := range rs {
			if len(names) >= count {
				break
			}
			add(r.name)
		}
		outSlots = append(outSlots, types.SeedGlassSlot{
			Slot:        sl.slot,
			Surface:     sl.surface,
			Config:      sl.config,
			Bindings:    sl.bindings,
			Model:       types.SeedGlassValue{ND: sl.nd, VD: sl.vd},
			Glasses:     names,
			Diagnostics: sl.diag,
		})
	}

	if opts.Bool("verbose") || logFile != nil {
		events := make([]map[string]any, 0, len(outSlots))
		for _, sl := range outSlots {
			events = append(events, seedGlassRankEvent(sl, metric))
		}
		if opts.Bool("verbose") {
			if verboseFormat == "text" {
				noun := "slots"
				if len(outSlots) == 1 {
					noun = "slot"
				}
				fmt.Fprintf(os.Stderr, "glass rank: %d %s, metric %s, count %d, include_model %t\n\n",
					len(outSlots), noun, metric, count, includeModel)
				writeSeedGlassTable(os.Stderr, outSlots, gc, metric, nil)
			} else {
				for _, ev := range events {
					emitLogEvent(ev)
				}
			}
		}
		if logFile != nil {
			for _, ev := range events {
				writeLogEvent(logFile, ev)
			}
		}
	}

	if input.Optimization.Seed == nil {
		input.Optimization.Seed = &types.SeedConfig{}
	}
	if input.Optimization.Seed.Glass == nil {
		input.Optimization.Seed.Glass = &types.SeedGlassConfig{}
	}
	input.Optimization.Seed.Glass.Candidates = outSlots
	if len(manufacturers) > 0 {
		input.Optimization.Seed.Glass.Manufacturer = manufacturers
	}
	input.Optimization.Seed.Glass.Count = count
	input.Optimization.Seed.Glass.Metric = metric
	input.Optimization.Seed.Glass.IncludeModel = &includeModel

	output := types.Output{Input: input}
	if opts.Bool("merit-cost") {
		if len(manufacturers) > 0 {
			errOut("note: --merit-cost uses the full catalog; --manufacturer does not filter the cost")
		}
		run, ok := buildOptimizeRun(data, opts.String("glass-dir"), opts.Strings("glass-file"), "", false, "", false, true)
		if !ok {
			return
		}
		costOpt := newSnapOptimizer(run, &run.input)
		cost, err := computeSnapCost(costOpt)
		if err != nil {
			errExitf("Error: seed glass rank --merit-cost: %v", err)
		}
		output.SeedGlassRankResult = &types.SeedGlassRankResult{MeritCost: cost.snapResult()}
		errOut("glass rank merit: before %.6e after %.6e cost %.6e (%.3f%%)",
			cost.Before, cost.After, cost.Cost, cost.CostPct)
	}
	withOutputMetadata(&output.Input, "seed", subcmdArgs())
	out, err := yaml.Marshal(output)
	if err != nil {
		errExitf("Error: marshal: %v", err)
	}
	fmt.Print(string(out))
}

func catalogGlassCandidates(gc *glass.Catalog, manufacturers []string) []types.Glass {
	allowed := map[string]bool{}
	for _, m := range manufacturers {
		m = strings.ToUpper(strings.TrimSpace(m))
		if m != "" {
			allowed[m] = true
		}
	}
	seen := map[string]bool{}
	var out []types.Glass
	for _, g := range gc.ByName {
		if g == nil || g.Key == "" || seen[g.Key] {
			continue
		}
		// A model glass has nothing but nd/vd, so substituting it would leave
		// the element without real dispersion: rank offers catalog glasses.
		if g.Type == types.GlassTypeModel {
			continue
		}
		if len(allowed) > 0 {
			m := strings.ToUpper(strings.TrimSpace(g.Manufacturer))
			if !allowed[m] {
				continue
			}
		}
		nd, vd, ok := glass.NDVD(g)
		if !ok || nd <= 0 || vd <= 0 {
			continue
		}
		seen[g.Key] = true
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

func seedGlassSensitivityDistance(sl seedGlassSlotInfo, nd, vd, ndSpan, vdSpan float64) float64 {
	// Relative power change + chromatic contribution change, normalized.
	dn := (nd - sl.nd) / math.Max(math.Abs(sl.nd-1), 1e-6)
	dnu := 0.0
	if sl.vd > 0 && vd > 0 {
		dnu = (1/vd - 1/sl.vd) / math.Max(1/sl.vd, 1e-9)
	}
	ca := sl.diag.AxialColor * dnu
	cl := sl.diag.Lateral * dnu
	// Also keep nd/vd proximity as a weak anchor so insensitive slots still rank sanely.
	n0 := (sl.nd - 1.41) / ndSpan
	n1 := (nd - 1.41) / ndSpan
	v0 := (sl.vd - 16.0) / vdSpan
	v1 := (vd - 16.0) / vdSpan
	base := math.Hypot(n1-n0, v1-v0)
	return math.Sqrt(dn*dn + ca*ca + cl*cl + 0.05*base*base)
}

func discoverSeedGlassSlots(input types.Input, gc *glass.Catalog) ([]seedGlassSlotInfo, error) {
	configs := seedConfigInputs(input, gc)
	if len(configs) == 0 {
		return nil, fmt.Errorf("no active config found")
	}
	// Use the draw config (config 0 / wide) as the reference for diagnostics.
	cfg := configs[0]
	wl := effectiveReferenceWavelength(input.Chief)
	roles := paraxial.GlassRoles(cfg.Surfaces, gc)
	if len(roles) == 0 {
		return nil, nil
	}
	powers := paraxial.ElementPowers(cfg.Surfaces, wl, gc)
	powerBySurf := map[int]float64{}
	for i, role := range roles {
		if i >= len(powers) || len(role.SurfaceIDs) == 0 {
			continue
		}
		powerBySurf[role.SurfaceIDs[0]] = powers[i]
	}
	hMarg, hChief := seedGlassRayHeights(cfg, gc, wl)

	shared, local := seedVariables(input, configs)

	// Collect the (config, surface) pairs where an nd and a vd variable meet.
	// A slot is one piece of glass, so both parameters must be free on the same
	// element in the drawn config; the shared variable's other bindings carry
	// the element's surface ID in the remaining positions.
	type slotVars struct {
		nd, vd   bool
		bindings []types.SeedGlassBinding
	}
	bySurf := map[int]*slotVars{}
	addParam := func(config string, id int, param string) {
		if config == "" {
			config = cfg.ID
		}
		sv := bySurf[id]
		if sv == nil {
			sv = &slotVars{}
			bySurf[id] = sv
		}
		if param == "nd" {
			sv.nd = true
		} else {
			sv.vd = true
		}
		for _, b := range sv.bindings {
			if b.Config == config && b.Surface == id {
				return
			}
		}
		sv.bindings = append(sv.bindings, types.SeedGlassBinding{Config: config, Surface: id})
	}
	for _, sv := range shared {
		if !sv.Active {
			continue
		}
		for _, b := range sv.Bindings {
			if b.Param != "nd" && b.Param != "vd" {
				continue
			}
			addParam(b.Config, b.ID, b.Param)
		}
	}
	for _, lv := range local {
		if !lv.Active || (lv.Target.Param != "nd" && lv.Target.Param != "vd") {
			continue
		}
		addParam(lv.Config, lv.Target.ID, lv.Target.Param)
	}
	// Single-config documents declare optimization.variables, which seedVariables
	// converts to locals; scanning them too keeps both spellings working.
	if input.Optimization != nil {
		for _, v := range input.Optimization.Variables {
			if !v.Active || (v.Target.Param != "nd" && v.Target.Param != "vd") {
				continue
			}
			addParam(cfg.ID, v.Target.ID, v.Target.Param)
		}
	}

	var out []seedGlassSlotInfo
	for _, role := range roles {
		if len(role.SurfaceIDs) == 0 {
			continue
		}
		id := role.SurfaceIDs[0]
		sv := bySurf[id]
		if sv == nil || !sv.nd || !sv.vd {
			continue
		}
		nd, vd := materialNDVD(cfg.Surfaces, id, gc)
		if nd <= 0 || vd <= 0 {
			continue
		}
		sl := seedGlassSlotInfo{
			slot: fmt.Sprintf("s%d", id), surface: id, config: cfg.ID,
			bindings: sv.bindings, nd: nd, vd: vd,
		}
		sl.diag.Power = powerBySurf[id]
		sl.diag.HMarginal = lookupFloat(hMarg, id)
		sl.diag.HChief = lookupFloat(hChief, id)
		if vd > 0 {
			sl.diag.Nu = vd
			sl.diag.AxialColor = sl.diag.HMarginal * sl.diag.HMarginal * sl.diag.Power / vd
			sl.diag.Lateral = sl.diag.HMarginal * sl.diag.HChief * sl.diag.Power / vd
		}
		out = append(out, sl)
	}
	return out, nil
}

func materialNDVD(surfaces []types.Surface, id int, gc *glass.Catalog) (float64, float64) {
	for i := range surfaces {
		if surfaces[i].ID != id {
			continue
		}
		m := surfaces[i].Material
		if m.IsAir() {
			return 0, 0
		}
		if m.ND > 0 && m.VD > 0 {
			return m.ND, m.VD
		}
		nd, vd, ok := glass.NDVD(&types.Glass{Type: types.GlassTypeModel, ND: m.ND, VD: m.VD})
		if ok {
			return nd, vd
		}
		// Resolve by key from catalog.
		if m.HasKey() && gc != nil {
			if g, ok := gc.Lookup(m.Key); ok {
				nd, vd, ok2 := glass.NDVD(g)
				if ok2 {
					return nd, vd
				}
			}
		}
		return 0, 0
	}
	return 0, 0
}

func lookupFloat(m map[int]float64, id int) float64 {
	if m == nil {
		return 0
	}
	return m[id]
}

// seedGlassRayHeights traces the paraxial marginal ray (entrance-pupil height
// EPD/2, slope 0) and the chief ray of the widest field (entrance-pupil centre,
// slope tan(angle)) and returns their heights at every surface. The heights
// feed the per-slot axial/lateral colour diagnostics: a slot with a large
// marginal height and a weak power barely matters, a strongly powered one at
// the stop does.
func seedGlassRayHeights(cfg optimize.ConfigInput, gc *glass.Catalog, wl float64) (map[int]float64, map[int]float64) {
	if len(cfg.Surfaces) == 0 {
		return nil, nil
	}
	pr := paraxial.Compute(types.System{Surfaces: cfg.Surfaces, StopSurface: cfg.StopSurface}, wl, gc, 0, nil)
	epd := pr.EntrancePupilDiameter
	if epd <= 0 {
		epd = 10
	}
	epZ := pr.EntrancePupilLocation

	// Vertex positions along the axis: z0 = 0, z[i] follows the thickness of
	// the surface before it.
	z := make([]float64, len(cfg.Surfaces))
	for i := 1; i < len(cfg.Surfaces); i++ {
		z[i] = z[i-1] + cfg.Surfaces[i-1].Thickness
	}

	// The widest field carries the largest chief-ray angle; an image-height
	// field is converted through the paraxial EFL.
	angle := 0.0
	for _, f := range cfg.Fields {
		deg := f.AngleDeg
		if deg == 0 && f.ImageHeight != 0 && pr.FocalLength != 0 {
			deg = math.Atan(f.ImageHeight/math.Abs(pr.FocalLength)) * 180.0 / math.Pi
		}
		if math.Abs(deg) > math.Abs(angle) {
			angle = deg
		}
	}

	trace := func(y, u float64) map[int]float64 {
		out := make(map[int]float64, len(cfg.Surfaces))
		y += u * (z[0] - epZ)
		nBefore := 1.0
		for i := range cfg.Surfaces {
			s := cfg.Surfaces[i]
			if i > 0 {
				y += (z[i] - z[i-1]) * u
			}
			out[s.ID] = y
			nAfter := 1.0
			if !s.Material.IsAir() {
				if idx, err := gc.RefractiveIndex(s.Material, wl); err == nil && idx > 0 {
					nAfter = idx
				} else if s.Material.ND > 0 {
					nAfter = s.Material.ND
				}
			}
			if s.Reflects() {
				nAfter = -nBefore
			}
			phi := s.Curvature * (nAfter - nBefore)
			if nAfter != 0 {
				u = u - phi*y/nAfter
			}
			nBefore = nAfter
		}
		return out
	}
	marg := trace(epd/2, 0)
	chiefH := trace(0, math.Tan(angle*math.Pi/180.0))
	return marg, chiefH
}

// seedGlassChunk is one campaign chunk's record: the combination range it
// covered and the best evaluations of that range. A chunk is the unit of
// resume, append and node sharding, so no two runs evaluate the same
// combination twice (and a resumed campaign reads the finished chunks back
// instead of re-tracing them).
type seedGlassChunk struct {
	Chunk       int  `yaml:"chunk"`
	Per         int  `yaml:"per"`
	Draws       int  `yaml:"draws"`
	Start       int  `yaml:"start"`
	End         int  `yaml:"end"`
	Sampled     int  `yaml:"sampled"`
	Prefiltered int  `yaml:"prefiltered,omitempty"`
	Evaluated   int  `yaml:"evaluated"`
	Feasible    int  `yaml:"feasible"`
	Complete    bool `yaml:"complete"`
	// Phase timings and device counters. They are measurements, not policy:
	// the chunk file records them so a resumed campaign can aggregate the
	// benchmark over every chunk it did not run again.
	PrepareSeconds float64 `yaml:"prepare_seconds,omitempty"`
	ScoreSeconds   float64 `yaml:"score_seconds,omitempty"`
	ConfirmSeconds float64 `yaml:"confirm_seconds,omitempty"`
	GPUSystems     int     `yaml:"gpu_systems,omitempty"`
	CPUFallbacks   int     `yaml:"cpu_fallbacks,omitempty"`
	// The evaluation policy is recorded so a resumed campaign cannot mix
	// combinations scored under different repair or prefilter settings.
	AdjustEFL   *bool                      `yaml:"adjust_efl,omitempty"`
	Refocus     *bool                      `yaml:"refocus,omitempty"`
	Prefilter   int                        `yaml:"prefilter,omitempty"`
	Wavelengths []types.WavelengthSample   `yaml:"wavelengths,omitempty"`
	Candidates  []types.SeedGlassCandidate `yaml:"candidates,omitempty"`
}

// seedGlassPrepared is one combination after phase one: the glass swap, EFL
// repair and paraxial colour measurement.
type seedGlassPrepared struct {
	idx int
	lay seedGlassLayout
}

// seedGlassScored is one combination's phase-two result.
type seedGlassScored struct {
	idx int
	ev  seedGlassEval
}

// seedGlassEval is one combination's evaluation.
type seedGlassEval struct {
	index    int
	score    float64
	maxSpot  float64
	efl      float64
	eflStart float64
	eflErr   float64
	change   float64
	axial    float64
	lateral  float64
	color    float64
}

// seedGlassCandidate converts an evaluation record for the chunk/result YAML.
func seedGlassCandidateFromEval(idx int, ev seedGlassEval, slots []types.SeedGlassSlot, names [][]string) types.SeedGlassCandidate {
	combo := comboAt(names, idx)
	assign := make(map[string]string, len(slots))
	for i := range slots {
		assign[slots[i].Slot] = combo[i]
	}
	return types.SeedGlassCandidate{
		Index: idx, Score: ev.score, Glasses: assign, MaxSpotRMS: ev.maxSpot,
		FocalLength: ev.efl, EFLBefore: ev.eflStart, EFLError: ev.eflErr,
		LayoutChange: ev.change, AxialColor: ev.axial, LateralColor: ev.lateral,
		ColorMetric: ev.color,
	}
}

// seedGlassEvalFromCandidate restores an evaluation from a chunk record so a
// resumed campaign ranks the loaded candidates with the running ones.
func seedGlassEvalFromCandidate(c types.SeedGlassCandidate) seedGlassEval {
	return seedGlassEval{
		index: c.Index, score: c.Score, maxSpot: c.MaxSpotRMS,
		efl: c.FocalLength, eflStart: c.EFLBefore, eflErr: c.EFLError,
		change: c.LayoutChange, axial: c.AxialColor, lateral: c.LateralColor,
		color: c.ColorMetric,
	}
}

func runSeedGlassSweep(data []byte, args []string) {
	fs := flag.NewFlagSet("seed glass sweep", flag.ExitOnError)
	opts := clispec.Bind(clispec.SeedGlassSweep, fs)
	if err := opts.Parse(args); err != nil {
		errExitf("Error: %v", err)
	}
	verboseFormat := opts.String("verbose-format")
	if verboseFormat == "" {
		verboseFormat = "jsonl"
	}
	switch verboseFormat {
	case "jsonl", "text":
	default:
		errExitf("Error: unknown --verbose-format %q (supported: jsonl, text)", verboseFormat)
	}
	if err := validateSeedKeys(data); err != nil {
		errExitf("Error: %v", err)
	}
	input := parseYAML[types.Input](data)
	if input.Optimization == nil {
		errExitf("Error: 'optimization' is required")
	}
	if input.Chief == nil {
		input.Chief = &types.ChiefInput{}
	}
	opts.WriteBack(&input)
	sc := resolveSeedConfig(&input, opts)
	if err := validateSeedConfig(sc); err != nil {
		errExitf("Error: %v", err)
	}
	gc, _ := openGlass(&input, opts.String("glass-dir"), opts.Strings("glass-file")...)
	if gc == nil {
		gc = glass.NewCatalog()
	}
	if sc.Glass == nil || len(sc.Glass.Candidates) == 0 {
		errExitf("Error: optimization.seed.glass.candidates is required (run 'rayweave seed glass rank' first)")
	}
	slots := sc.Glass.Candidates

	// Build the combination lists: one deduplicated list per slot, in document
	// order, so index arithmetic is stable across resumed runs.
	names := make([][]string, len(slots))
	for i := range slots {
		seen := map[string]bool{}
		for _, g := range slots[i].Glasses {
			g = strings.TrimSpace(g)
			if g == "" || seen[g] {
				continue
			}
			seen[g] = true
			names[i] = append(names[i], g)
		}
		if len(names[i]) == 0 {
			errExitf("Error: glass slot %s has no candidates", slots[i].Slot)
		}
	}
	totalComb := 1
	for _, ns := range names {
		if len(ns) > 0 && totalComb > math.MaxInt/len(ns) {
			totalComb = math.MaxInt
			break
		}
		totalComb *= len(ns)
	}

	keep := sc.Keep
	if keep <= 0 {
		keep = 10
	}
	workers := sc.Workers
	if workers <= 0 {
		workers = runtime.GOMAXPROCS(0)
	}
	chunks, hours, outDir, saveTemplate, chunkStart, appendN := 0, 0.0, "", "", 0, 0
	resume := true
	adj := seedGlassAdjust{adjust: true, refocus: false}
	prefilter := 0
	if sc.Glass.Sweep != nil {
		sw := sc.Glass.Sweep
		chunks = sw.Chunks
		hours = sw.Hours
		outDir = sw.Out
		saveTemplate = sw.Save
		if sw.Resume != nil {
			resume = *sw.Resume
		}
		if sw.AdjustEFL != nil {
			adj.adjust = *sw.AdjustEFL
		}
		if sw.Refocus != nil {
			adj.refocus = *sw.Refocus
		}
		prefilter = sw.Prefilter
		chunkStart = sw.ChunkStart
	}
	if prefilter < 0 {
		errExitf("Error: --prefilter must not be negative (got %d)", prefilter)
	}
	appendN = opts.Int("append")
	nodeIndex, nodeCount := opts.Int("node-index"), opts.Int("node-count")
	verbose := opts.Bool("verbose")
	if appendN < 0 {
		errExitf("Error: --append must not be negative (got %d)", appendN)
	}
	if nodeCount < 0 || nodeIndex < 0 || nodeIndex >= max(nodeCount, 1) {
		errExitf("Error: --node-index must be in [0, --node-count) (got %d of %d)", nodeIndex, nodeCount)
	}
	if nodeCount > 1 && chunks <= 0 && appendN <= 0 {
		errExitf("Error: --node-count needs --chunks N (the shard size) or --append N")
	}
	if outDir == "" {
		if appendN > 0 || nodeCount > 1 {
			errExitf("Error: --append and --node-count need --out DIR (one directory per campaign)")
		}
		if chunks > 1 || hours > 0 {
			errExitf("Error: a multi-chunk or timed seed glass sweep needs --out DIR")
		}
		chunks = 1
		resume = false
	}
	logPath := opts.String("log")
	if logPath == "" && outDir != "" {
		logPath = filepath.Join(outDir, "campaign.jsonl")
	}
	if outDir != "" {
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			errExitf("Error: %v", err)
		}
	}
	absOut := ""
	if outDir != "" {
		if abs, err := filepath.Abs(outDir); err == nil {
			absOut = abs
		} else {
			absOut = filepath.Clean(outDir)
		}
	}

	// Wavelengths: the design set of the drawn config (weighted, max 5). The
	// chunk policy check needs them, so resolve them before the campaign shape.
	wls := seedGlassWavelengths(input, sc)

	// Chunk ranges are fixed by the number of combinations per chunk. A
	// campaign whose --draws changed cannot be resumed: the chunk numbers would
	// no longer name the same range, so the mismatch is an error, not a
	// silently different result.
	if appendN > 0 {
		last := lastSeedGlassChunk(outDir, adj, prefilter, wls)
		chunkStart = last + 1
		chunks = appendN
	}
	if nodeCount > 1 && !opts.Set("chunk-start") && chunks > 0 {
		chunkStart = nodeIndex*chunks + 1
	}
	if chunkStart <= 0 {
		chunkStart = 1
	}
	if chunks <= 0 && hours <= 0 {
		// A bounded run needs no campaign shape: --draws names the range of a
		// single chunk. Without --draws the whole product would run, which is
		// hours of work, so it has to be asked for explicitly.
		if per := sc.Draws; per > 0 {
			chunks = 1
		} else {
			errExitf("Error: seed glass sweep needs --draws N, --chunks N, --hours H or --append N")
		}
	}
	per := sc.Draws
	if per <= 0 {
		if chunks > 1 {
			per = (totalComb + chunks - 1) / chunks
		} else if hours > 0 {
			errExitf("Error: --hours needs --draws N (the combinations per chunk)")
		} else {
			per = totalComb
		}
	}
	if per > totalComb {
		per = totalComb
	}

	ctxBase, err := buildSeedGlassContext(input, sc, gc, wls)
	if err != nil {
		errExitf("Error: %v", err)
	}

	freezeFields := false
	fieldScale := 1.0
	if sc.Glass.Sweep != nil {
		if sc.Glass.Sweep.FreezeFields != nil {
			freezeFields = *sc.Glass.Sweep.FreezeFields
		}
		if sc.Glass.Sweep.FieldScale > 0 {
			fieldScale = sc.Glass.Sweep.FieldScale
		}
	}
	var fixed *seedGlassFixedFields
	var dev *seedgpu.Device
	if freezeFields {
		fixed, err = buildSeedGlassFixedFields(ctxBase, gc, wls, fieldScale)
		if err != nil {
			errExitf("Error: %v", err)
		}
		dev, err = seedgpu.OpenWith(seedgpu.Options{
			Mode:          sc.Device.Mode,
			AllowSoftware: sc.Device.AllowSoftware,
			Adapter:       sc.Device.Adapter,
		})
		if err != nil {
			errExitf("Error: %v", err)
		}
		defer func() {
			if dev != nil {
				dev.Close()
			}
		}()
		if dev.CPU() {
			dev = nil
		}
	} else if opts.Set("device") {
		if mode := opts.String("device"); mode != "" && mode != "cpu" {
			errOut("note: seed glass sweep uses the GPU only with --freeze-fields true; evaluating on the CPU")
		}
	}

	var stage atomic.Int32
	stopSignals := relaySignals(func(int, os.Signal) { stage.Add(1) })
	defer stopSignals()
	stopWatch := watchStopFile(os.Getenv(stopFileEnv), func(int) { stage.Add(1) })
	defer stopWatch()
	deadline := time.Time{}
	if hours > 0 {
		deadline = time.Now().Add(time.Duration(hours * float64(time.Hour)))
	}
	var lf *os.File
	if logPath != "" {
		f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			errExitf("Error: %v", err)
		}
		lf = f
		defer lf.Close()
		// In text mode the log is written explicitly (and stays pure JSONL);
		// errLogWriter would also route tagged warnings into it.
		if verboseFormat == "jsonl" {
			oldLog := errLogWriter
			errLogWriter = lf
			defer func() { errLogWriter = oldLog }()
		}
	}
	emit := func(ev map[string]any, text string) {
		if verboseFormat == "jsonl" {
			emitLogEvent(ev)
			return
		}
		if verbose && text != "" {
			fmt.Fprintln(os.Stderr, text)
		}
		if lf != nil {
			writeLogEvent(lf, ev)
		}
	}
	emit(map[string]any{
		"event": "glass_sweep_start", "level": "info",
		"combinations": totalComb, "draws": per, "keep": keep, "chunks": chunks,
		"hours": hours, "out": absOut, "workers": workers,
		"adjust_efl": adj.adjust, "refocus": adj.refocus, "prefilter": prefilter,
	}, "")

	// Load finished chunks first: their candidates join the ranking and their
	// ranges are not evaluated again.
	byIndex := map[int]seedGlassEval{}
	var loaded []seedGlassChunk
	if resume {
		loaded = readSeedGlassChunks(outDir, per, adj, prefilter, wls)
	}
	sum := types.SeedGlassResult{}
	skipped := 0
	done := map[int]bool{}
	for _, ch := range loaded {
		done[ch.Chunk] = true
		sum.Sampled += ch.Sampled
		sum.Prefiltered += ch.Prefiltered
		sum.Evaluated += ch.Evaluated
		sum.PrepareSeconds += ch.PrepareSeconds
		sum.ScoreSeconds += ch.ScoreSeconds
		sum.ConfirmSeconds += ch.ConfirmSeconds
		sum.GPUSystems += ch.GPUSystems
		sum.CPUFallbacks += ch.CPUFallbacks
		for _, c := range ch.Candidates {
			byIndex[c.Index] = seedGlassEvalFromCandidate(c)
		}
	}
	runChunks := 0
	for i := 1; chunks <= 0 || i <= chunks; i++ {
		global := chunkStart + i - 1
		start := (global - 1) * per
		if start >= totalComb {
			break
		}
		end := start + per
		if end > totalComb {
			end = totalComb
		}
		if done[global] {
			skipped++
			continue
		}
		if stage.Load() >= 1 {
			emit(map[string]any{"event": "glass_sweep_stop", "level": "info",
				"msg": fmt.Sprintf("stopping before chunk %d (signal)", global)},
				fmt.Sprintf("stopping before chunk %d (signal)", global))
			break
		}
		if !deadline.IsZero() && time.Now().After(deadline) {
			emit(map[string]any{"event": "glass_sweep_stop", "level": "info",
				"msg": fmt.Sprintf("stopping before chunk %d (hours budget)", global)},
				fmt.Sprintf("stopping before chunk %d (hours budget)", global))
			break
		}
		ch, combos := evaluateSeedGlassChunk(input, ctxBase, gc, slots, names, wls, global, per, start, end, workers, keep, prefilter, adj, fixed, dev, stage.Load() >= 2, verbose)
		runChunks++
		for _, c := range ch.Candidates {
			byIndex[c.Index] = seedGlassEvalFromCandidate(c)
		}
		sum.Sampled += ch.Sampled
		sum.Prefiltered += ch.Prefiltered
		sum.Evaluated += ch.Evaluated
		sum.PrepareSeconds += ch.PrepareSeconds
		sum.ScoreSeconds += ch.ScoreSeconds
		sum.ConfirmSeconds += ch.ConfirmSeconds
		sum.GPUSystems += ch.GPUSystems
		sum.CPUFallbacks += ch.CPUFallbacks
		path := seedGlassChunkPath(outDir, global)
		if outDir != "" {
			if b, err := yaml.Marshal(ch); err == nil {
				if err := os.WriteFile(path, b, 0o644); err != nil {
					errExitf("Error: write %s: %v", path, err)
				}
			}
		}
		ev := map[string]any{"event": "glass_chunk", "level": "info", "chunk": global,
			"start": ch.Start, "end": ch.End, "evaluated": ch.Evaluated, "feasible": ch.Feasible,
			"kept": len(ch.Candidates), "complete": ch.Complete,
			"prepare_seconds": ch.PrepareSeconds, "score_seconds": ch.ScoreSeconds}
		if outDir != "" {
			ev["file"] = path
		}
		best := "-"
		if len(ch.Candidates) > 0 {
			best = seedGlassNumber(ch.Candidates[0].Score)
		}
		line := fmt.Sprintf("chunk %d  %s/%s evaluated  %s feasible  best %s",
			global, formatCount(ch.Evaluated), formatCount(ch.Sampled), formatCount(ch.Feasible), best)
		if ch.PrepareSeconds > 0 || ch.ScoreSeconds > 0 {
			line += fmt.Sprintf("  prepare %.2fs score %.2fs", ch.PrepareSeconds, ch.ScoreSeconds)
		}
		emit(ev, line)
		_ = combos
	}

	// Rank the union of every chunk's best: a combination can only be in the
	// final k best if it was in its own chunk's k best.
	ranked := make([]seedGlassEval, 0, len(byIndex))
	for _, e := range byIndex {
		ranked = append(ranked, e)
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].score != ranked[j].score {
			return ranked[i].score < ranked[j].score
		}
		return ranked[i].index < ranked[j].index
	})
	if len(ranked) > keep {
		ranked = ranked[:keep]
	}

	withOutputMetadata(&input, "seed", subcmdArgs())
	outCands := make([]types.SeedGlassCandidate, 0, len(ranked))
	for _, e := range ranked {
		combo := comboAt(names, e.index)
		rec := seedGlassCandidateFromEval(e.index, e, slots, names)
		if saveTemplate != "" {
			path, err := saveSeedGlassLens(outDir, saveTemplate, e.index, input, ctxBase, gc, slots, combo, wls, adj)
			if err != nil {
				errOut("warning: save combination %d: %v", e.index, err)
			} else {
				rec.File = path
			}
		}
		outCands = append(outCands, rec)
	}

	outDoc := types.Output{Input: input}
	outDoc.SeedGlassResult = &types.SeedGlassResult{
		Sampled:        sum.Sampled,
		Prefiltered:    sum.Prefiltered,
		Evaluated:      sum.Evaluated,
		Feasible:       sum.Evaluated,
		Kept:           len(outCands),
		Combinations:   totalComb,
		Chunks:         runChunks,
		Skipped:        skipped,
		OutDir:         absOut,
		AdjustEFL:      &adj.adjust,
		Refocus:        &adj.refocus,
		PrepareSeconds: sum.PrepareSeconds,
		ScoreSeconds:   sum.ScoreSeconds,
		ConfirmSeconds: sum.ConfirmSeconds,
		GPUSystems:     sum.GPUSystems,
		CPUFallbacks:   sum.CPUFallbacks,
		Wavelengths:    wls,
		Candidates:     outCands,
	}
	if len(outCands) > 0 {
		outDoc.SeedGlassResult.BestIndex = outCands[0].Index
	}
	if verboseFormat == "text" {
		if verbose {
			writeSeedGlassSweepReport(os.Stderr, outDoc.SeedGlassResult)
		}
		if lf != nil {
			writeLogEvent(lf, seedGlassSweepResultEvent(outDoc.SeedGlassResult))
		}
	} else {
		emitLogEvent(seedGlassSweepResultEvent(outDoc.SeedGlassResult))
	}
	b, err := yaml.Marshal(outDoc)
	if err != nil {
		errExitf("Error: marshal: %v", err)
	}
	fmt.Print(string(b))
}

// evaluateSeedGlassChunk evaluates the combinations in [start, end) on up to
// workers goroutines and returns the chunk's best keep evaluations plus the
// number of combinations it tried. Phase one swaps the glasses, restores the
// EFL and measures the paraxial colour of every combination; phase two runs the
// real-ray spot only on the prefilter survivors (or on all of them when the
// prefilter is off, the default while the metric is being calibrated). At most
// one chunk runs at a time, so the chunk file is the campaign's atomic unit.
func evaluateSeedGlassChunk(input types.Input, base *seedGlassContext, gc *glass.Catalog, slots []types.SeedGlassSlot, names [][]string, wls []types.WavelengthSample, global, per, start, end, workers, keep, prefilter int, adj seedGlassAdjust, fixed *seedGlassFixedFields, gpu *seedgpu.Device, abort bool, verbose bool) (seedGlassChunk, int) {
	ch := seedGlassChunk{
		Chunk: global, Per: per, Draws: end - start, Start: start, End: end, Complete: !abort,
		AdjustEFL: &adj.adjust, Refocus: &adj.refocus, Prefilter: prefilter,
		Wavelengths: append([]types.WavelengthSample(nil), wls...),
	}
	if abort {
		return ch, 0
	}
	budget := end - start
	lays := make([]seedGlassPrepared, 0, budget)
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, workers)
	prepareStart := time.Now()
	for idx := start; idx < end; idx++ {
		sem <- struct{}{}
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			defer func() { <-sem }()
			lay := prepareGlassCombination(base, gc, slots, comboAt(names, idx), wls, adj)
			if lay.reason != "" {
				if verbose {
					errOut("glass %d rejected: %s", idx, lay.reason)
				}
				return
			}
			mu.Lock()
			lays = append(lays, seedGlassPrepared{idx: idx, lay: lay})
			mu.Unlock()
		}(idx)
	}
	wg.Wait()
	ch.PrepareSeconds = time.Since(prepareStart).Seconds()
	ch.Sampled = budget
	ch.Prefiltered = len(lays)
	sort.Slice(lays, func(i, j int) bool {
		if lays[i].lay.color != lays[j].lay.color {
			return lays[i].lay.color < lays[j].lay.color
		}
		return lays[i].idx < lays[j].idx
	})
	if prefilter > 0 && len(lays) > prefilter {
		lays = lays[:prefilter]
	}

	results := make([]seedGlassScored, 0, len(lays))
	scoreStart := time.Now()
	if fixed != nil {
		var fixedResults []seedGlassScored
		if gpu != nil {
			fixedResults, ch.GPUSystems, ch.CPUFallbacks = scoreFixedLayoutsGPU(gpu, input, gc, lays, wls, fixed, workers, verbose)
		} else {
			fixedResults = scoreFixedLayoutsCPU(input, gc, lays, wls, fixed, workers, verbose)
		}
		for _, r := range fixedResults {
			results = append(results, seedGlassScored{idx: r.idx, ev: r.ev})
		}
	} else {
		for _, p := range lays {
			sem <- struct{}{}
			wg.Add(1)
			go func(p seedGlassPrepared) {
				defer wg.Done()
				defer func() { <-sem }()
				score, maxSpot, reason := scoreGlassLayout(input, p.lay.configs, gc, wls)
				if reason != "" {
					if verbose {
						errOut("glass %d rejected: %s", p.idx, reason)
					}
					return
				}
				ev := seedGlassEval{
					index: p.idx, score: score, maxSpot: maxSpot,
					efl: p.lay.efls[0], eflStart: p.lay.eflBefore, eflErr: p.lay.eflErr,
					change: p.lay.change, axial: p.lay.axial, lateral: p.lay.lateral, color: p.lay.color,
				}
				mu.Lock()
				results = append(results, seedGlassScored{idx: p.idx, ev: ev})
				mu.Unlock()
			}(p)
		}
	}
	wg.Wait()
	ch.ScoreSeconds = time.Since(scoreStart).Seconds()
	ch.Evaluated = len(results)
	ch.Feasible = len(results)
	sort.Slice(results, func(i, j int) bool {
		if results[i].ev.score != results[j].ev.score {
			return results[i].ev.score < results[j].ev.score
		}
		return results[i].idx < results[j].idx
	})
	if len(results) > keep {
		results = results[:keep]
	}
	for _, r := range results {
		ch.Candidates = append(ch.Candidates, seedGlassCandidateFromEval(r.idx, r.ev, slots, names))
	}
	return ch, budget
}

func seedGlassChunkPath(outDir string, chunk int) string {
	return filepath.Join(outDir, fmt.Sprintf("glass-chunk-%06d.yaml", chunk))
}

// readSeedGlassChunks loads the finished chunk files of a campaign. A chunk
// whose recorded --draws differs from the current run cannot be reused: its
// number would name a different range.
func readSeedGlassChunks(outDir string, draws int, adj seedGlassAdjust, prefilter int, wls []types.WavelengthSample) []seedGlassChunk {
	entries, err := os.ReadDir(outDir)
	if err != nil {
		return nil
	}
	var out []seedGlassChunk
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasPrefix(name, "glass-chunk-") || !strings.HasSuffix(name, ".yaml") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(outDir, name))
		if err != nil {
			continue
		}
		var ch seedGlassChunk
		if err := yaml.Unmarshal(b, &ch); err != nil || ch.Chunk <= 0 || !ch.Complete {
			continue
		}
		if draws > 0 && ch.Per != draws {
			errExitf("Error: %s was produced with --draws %d but this run uses %d; rerun with the same chunk size or start a new --out", name, ch.Per, draws)
		}
		if ch.AdjustEFL == nil || ch.Refocus == nil || *ch.AdjustEFL != adj.adjust || *ch.Refocus != adj.refocus ||
			ch.Prefilter != prefilter || !sameSeedGlassWavelengths(ch.Wavelengths, wls) {
			errExitf("Error: %s was produced under a different evaluation policy (adjust_efl/refocus/prefilter/wavelengths); start a new --out", name)
		}
		out = append(out, ch)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Chunk < out[j].Chunk })
	return out
}

func lastSeedGlassChunk(outDir string, adj seedGlassAdjust, prefilter int, wls []types.WavelengthSample) int {
	last := 0
	for _, ch := range readSeedGlassChunks(outDir, 0, adj, prefilter, wls) {
		if ch.Chunk > last {
			last = ch.Chunk
		}
	}
	return last
}

// buildSeedGlassLens returns one combination as a lens document with its
// catalog glasses substituted and the repaired layout. The nd/vd variables that
// owned the replaced slots are removed: applyVariables drops a material's key
// when it sets nd or vd, so leaving them would let a later optimization undo
// the choice. The curvature/thickness variables stay, carrying the repaired
// values, so the lens starts where the sweep evaluated it.
func buildSeedGlassLens(input types.Input, base *seedGlassContext, gc *glass.Catalog, slots []types.SeedGlassSlot, combo []string, wls []types.WavelengthSample, adj seedGlassAdjust) (types.Input, error) {
	return buildSeedGlassLensStrip(input, base, gc, slots, combo, wls, adj, slots)
}

// buildSeedGlassLensStrip is buildSeedGlassLens with an explicit set of slots
// whose nd/vd variables are removed. `seed glass assign` applies only the slots
// the caller named; the others must keep their glass variables so a later
// optimization can still move them.
func buildSeedGlassLensStrip(input types.Input, base *seedGlassContext, gc *glass.Catalog, slots []types.SeedGlassSlot, combo []string, wls []types.WavelengthSample, adj seedGlassAdjust, strip []types.SeedGlassSlot) (types.Input, error) {
	doc := cloneInputForSave(input)
	if err := applyGlassMaterials(&doc, slots, combo, gc); err != nil {
		return types.Input{}, err
	}
	lay := prepareGlassCombination(base, gc, slots, combo, wls, adj)
	if lay.reason != "" {
		return types.Input{}, fmt.Errorf("%s", lay.reason)
	}
	copyAdjustedGeometry(&doc, lay.configs)
	stripGlassVariables(&doc, strip)
	withOutputMetadata(&doc, "seed", subcmdArgs())
	return doc, nil
}

// saveSeedGlassLens writes one kept combination as a lens document. The build
// step is shared with `seed glass select`, which applies the same document to
// stdout.
func saveSeedGlassLens(outDir, tmpl string, index int, input types.Input, base *seedGlassContext, gc *glass.Catalog, slots []types.SeedGlassSlot, combo []string, wls []types.WavelengthSample, adj seedGlassAdjust) (string, error) {
	name := tmpl
	if name == "" {
		name = "glass-%d"
	}
	if strings.Contains(name, "%d") {
		name = fmt.Sprintf(name, index)
	} else {
		name += strconv.Itoa(index)
	}
	if filepath.Ext(name) == "" {
		name += ".yaml"
	}
	// A bare prefix lands in the campaign directory; a prefix that carries a
	// path (relative or absolute) is used as given, so "--save DIR/best" does
	// not nest DIR under itself.
	if !filepath.IsAbs(name) && filepath.Dir(name) == "." {
		name = filepath.Join(outDir, name)
	}
	doc, err := buildSeedGlassLens(input, base, gc, slots, combo, wls, adj)
	if err != nil {
		return "", fmt.Errorf("combine %d: %w", index, err)
	}
	b, err := yaml.Marshal(doc)
	if err != nil {
		return "", err
	}
	if dir := filepath.Dir(name); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
	}
	if err := os.WriteFile(name, b, 0o644); err != nil {
		return "", err
	}
	return name, nil
}

// cloneInputForSave deep-copies a document through YAML. The sweep evaluates
// thousands of combinations in shared memory; writing one of them must not
// touch the input the others still read.
func cloneInputForSave(input types.Input) types.Input {
	b, err := yaml.Marshal(input)
	if err != nil {
		return input
	}
	var out types.Input
	if err := yaml.Unmarshal(b, &out); err != nil {
		return input
	}
	return out
}

// applyGlassMaterials replaces every slot's surface material in every config
// the slot occupies. Surfaces without bindings (a hand-edited candidate list)
// fall back to the slot's recorded config and surface.
func applyGlassMaterials(doc *types.Input, slots []types.SeedGlassSlot, combo []string, gc *glass.Catalog) error {
	for si, slot := range slots {
		mat, err := resolveGlassMaterial(combo[si], gc)
		if err != nil {
			return fmt.Errorf("slot %s: %w", slot.Slot, err)
		}
		bindings := slot.Bindings
		if len(bindings) == 0 {
			bindings = []types.SeedGlassBinding{{Config: slot.Config, Surface: slot.Surface}}
		}
		for _, b := range bindings {
			for ci := range doc.Configs {
				if b.Config != "" && doc.Configs[ci].ID != b.Config {
					continue
				}
				for k := range doc.Configs[ci].Surfaces {
					if doc.Configs[ci].Surfaces[k].ID == b.Surface {
						doc.Configs[ci].Surfaces[k].Material = mat
					}
				}
			}
		}
	}
	return nil
}

// stripGlassVariables removes the nd/vd variables whose element is now a
// catalog glass. A shared variable keeps any bindings on other parameters; a
// variable left with none is dropped.
func stripGlassVariables(doc *types.Input, slots []types.SeedGlassSlot) {
	if doc.Optimization == nil {
		return
	}
	owned := func(config string, id int) bool {
		for _, slot := range slots {
			bindings := slot.Bindings
			if len(bindings) == 0 {
				bindings = []types.SeedGlassBinding{{Config: slot.Config, Surface: slot.Surface}}
			}
			for _, b := range bindings {
				if b.Surface == id && (b.Config == config || b.Config == "" || config == "") {
					return true
				}
			}
		}
		return false
	}
	var shared []types.SharedVariable
	for _, sv := range doc.Optimization.SharedVariables {
		var keepBindings []types.SharedVariableBinding
		for _, b := range sv.Bindings {
			if (b.Param == "nd" || b.Param == "vd") && owned(b.Config, b.ID) {
				continue
			}
			keepBindings = append(keepBindings, b)
		}
		sv.Bindings = keepBindings
		if len(keepBindings) > 0 {
			shared = append(shared, sv)
		}
	}
	doc.Optimization.SharedVariables = shared
	var local []types.LocalVariableDef
	for _, lv := range doc.Optimization.LocalVariables {
		if (lv.Target.Param == "nd" || lv.Target.Param == "vd") && owned(lv.Config, lv.Target.ID) {
			continue
		}
		local = append(local, lv)
	}
	doc.Optimization.LocalVariables = local
	var vars []types.OptimizationVariable
	for _, v := range doc.Optimization.Variables {
		if (v.Target.Param == "nd" || v.Target.Param == "vd") && owned("", v.Target.ID) {
			continue
		}
		vars = append(vars, v)
	}
	doc.Optimization.Variables = vars
}

func comboAt(names [][]string, index int) []string {
	out := make([]string, len(names))
	for i := len(names) - 1; i >= 0; i-- {
		n := len(names[i])
		out[i] = names[i][index%n]
		index /= n
	}
	return out
}

func seedGlassWavelengths(input types.Input, sc types.SeedConfig) []types.WavelengthSample {
	if sc.Glass != nil && len(sc.Glass.Wavelengths) > 0 {
		return append([]types.WavelengthSample(nil), sc.Glass.Wavelengths...)
	}
	// Drawing config design wavelengths.
	if len(input.Configs) > 0 {
		for ci := range input.Configs {
			cfg := input.Configs[ci]
			if !cfg.Active || len(cfg.Wavelengths) == 0 {
				continue
			}
			wls := make([]types.WavelengthSample, 0, len(cfg.Wavelengths))
			for _, w := range cfg.Wavelengths {
				if w.Value <= 0 {
					continue
				}
				wt := w.Weight
				if wt <= 0 {
					wt = 1
				}
				wls = append(wls, types.WavelengthSample{Value: w.Value, Weight: wt})
				if len(wls) >= 5 {
					break
				}
			}
			if len(wls) > 0 {
				return wls
			}
		}
	}
	ref := effectiveReferenceWavelength(input.Chief)
	if ref <= 0 {
		ref = types.DefaultWavelength
	}
	return []types.WavelengthSample{{Value: ref, Weight: 1}}
}

// seedGlassContext is the campaign-wide evaluation base: the configs as the
// document declares them, the design EFL each config must keep, and the
// declared curvature/thickness variables the repair may move.
type seedGlassContext struct {
	configs   []optimize.ConfigInput
	input     types.Input
	ref       float64
	eflTarget []float64
	vars      []seedGlassVar
}

func buildSeedGlassContext(input types.Input, sc types.SeedConfig, gc *glass.Catalog, wls []types.WavelengthSample) (*seedGlassContext, error) {
	configs := seedConfigInputs(input, gc)
	if len(configs) == 0 {
		return nil, fmt.Errorf("no active config found")
	}
	ref := effectiveReferenceWavelength(input.Chief)
	if ref <= 0 {
		ref = types.DefaultWavelength
	}
	// The design EFL is measured on the document's own glasses, before any
	// swap: that is the focal length the glass sweep restores.
	target := make([]float64, len(configs))
	for i := range configs {
		wl := seedGlassConfigWavelength(&configs[i], ref)
		nIdx := paraxial.Indices(configs[i].Surfaces, wl, gc)
		if efl, ok := firstOrderEFL(configs[i].Surfaces, nIdx); ok {
			target[i] = efl
		}
	}
	_ = sc
	_ = wls
	return &seedGlassContext{
		configs:   configs,
		input:     input,
		ref:       ref,
		eflTarget: target,
		vars:      discoverSeedGlassVars(input, configs),
	}, nil
}

func resolveGlassMaterial(name string, gc *glass.Catalog) (types.Material, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return types.Material{}, fmt.Errorf("empty glass name")
	}
	if strings.Contains(name, ":") {
		parts := strings.SplitN(name, ":", 2)
		var nd, vd float64
		if _, err := fmt.Sscanf(parts[0], "%f", &nd); err != nil {
			return types.Material{}, fmt.Errorf("invalid glass %q", name)
		}
		if _, err := fmt.Sscanf(parts[1], "%f", &vd); err != nil {
			return types.Material{}, fmt.Errorf("invalid glass %q", name)
		}
		if nd <= 0 || vd <= 0 {
			return types.Material{}, fmt.Errorf("invalid glass %q", name)
		}
		return types.Material{ND: nd, VD: vd}, nil
	}
	if gc != nil {
		if g, ok := gc.Lookup(name); ok {
			key := g.Key
			if key == "" {
				key = name
			}
			return types.Material{Key: key}, nil
		}
	}
	return types.Material{Key: name}, nil
}

// sameSeedGlassWavelengths compares the design wavelength sets a chunk was
// produced with against this run's.
func sameSeedGlassWavelengths(a, b []types.WavelengthSample) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Value != b[i].Value || a[i].Weight != b[i].Weight {
			return false
		}
	}
	return true
}
