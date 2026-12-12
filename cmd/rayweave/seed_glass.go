package main

import (
	"flag"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"

	"github.com/hiroki/rayweaver/internal/clispec"
	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/optimize"
	"github.com/hiroki/rayweaver/internal/paraxial"
	"github.com/hiroki/rayweaver/internal/psf"
	"github.com/hiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

type seedGlassSlotInfo struct {
	slot    string
	surface int
	config  string
	ndVar   int
	vdVar   int
	nd      float64
	vd      float64
	diag    types.SeedGlassDiagnostics
}

func runSeedGlassRank(data []byte, args []string) {
	fs := flag.NewFlagSet("seed glass rank", flag.ExitOnError)
	opts := clispec.Bind(clispec.SeedGlassRank, fs)
	if err := opts.Parse(args); err != nil {
		errExitf("Error: %v", err)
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
	gc, _ := openGlass(&input, opts.String("glass-dir"))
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
	includeCurrent := true
	if input.Optimization.Seed != nil && input.Optimization.Seed.Glass != nil && input.Optimization.Seed.Glass.IncludeCurrent != nil {
		includeCurrent = *input.Optimization.Seed.Glass.IncludeCurrent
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
		errExitf("Error: no catalog glasses found (check --glass-dir / manufacturer filter)")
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
		if includeCurrent {
			add(fmt.Sprintf("%.5f:%.2f", sl.nd, sl.vd))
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
			Current:     types.SeedGlassValue{ND: sl.nd, VD: sl.vd},
			Glasses:     names,
			Diagnostics: sl.diag,
		})
		if opts.Bool("verbose") {
			top := names
			if len(top) > 5 {
				top = top[:5]
			}
			errOut("glass rank %s surf=%d nd=%.5f vd=%.2f phi=%.4g Ca=%.4g Cl=%.4g top=%s",
				sl.slot, sl.surface, sl.nd, sl.vd, sl.diag.Power, sl.diag.AxialColor, sl.diag.Lateral, strings.Join(top, ","))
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
	input.Optimization.Seed.Glass.IncludeCurrent = &includeCurrent

	out, err := yaml.Marshal(input)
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
	varSlots := map[string]seedGlassSlotInfo{}

	addSlot := func(config string, surf int, nd, vd float64) {
		key := fmt.Sprintf("%s/%d", config, surf)
		if _, ok := varSlots[key]; ok {
			return
		}
		sl := seedGlassSlotInfo{slot: fmt.Sprintf("s%d", surf), surface: surf, config: config, nd: nd, vd: vd}
		sl.diag.Power = powerBySurf[surf]
		sl.diag.HMarginal = lookupFloat(hMarg, surf)
		sl.diag.HChief = lookupFloat(hChief, surf)
		if vd > 0 {
			sl.diag.Nu = vd
			sl.diag.AxialColor = sl.diag.HMarginal * sl.diag.HMarginal * sl.diag.Power / vd
			sl.diag.Lateral = sl.diag.HMarginal * sl.diag.HChief * sl.diag.Power / vd
		}
		varSlots[key] = sl
	}

	if len(configs) > 1 && (len(shared) > 0 || len(local) == 0) {
		bySurf := map[int]map[string]bool{}
		for _, sv := range shared {
			if !sv.Active {
				continue
			}
			for _, b := range sv.Bindings {
				if b.Param != "nd" && b.Param != "vd" {
					continue
				}
				if bySurf[b.ID] == nil {
					bySurf[b.ID] = map[string]bool{}
				}
				bySurf[b.ID][b.Param] = true
			}
		}
		for _, role := range roles {
			if len(role.SurfaceIDs) == 0 {
				continue
			}
			id := role.SurfaceIDs[0]
			m := bySurf[id]
			if !m["nd"] || !m["vd"] {
				continue
			}
			nd, vd := materialNDVD(cfg.Surfaces, id, gc)
			if nd <= 0 || vd <= 0 {
				continue
			}
			addSlot(cfg.ID, id, nd, vd)
		}
		_ = local
	} else {
		bySurf := map[int]map[string]bool{}
		for _, lv := range local {
			if !lv.Active || lv.Config != cfg.ID {
				continue
			}
			if lv.Target.Param != "nd" && lv.Target.Param != "vd" {
				continue
			}
			if bySurf[lv.Target.ID] == nil {
				bySurf[lv.Target.ID] = map[string]bool{}
			}
			bySurf[lv.Target.ID][lv.Target.Param] = true
		}
		if input.Optimization != nil {
			for _, v := range input.Optimization.Variables {
				if !v.Active || (v.Target.Param != "nd" && v.Target.Param != "vd") {
					continue
				}
				if bySurf[v.Target.ID] == nil {
					bySurf[v.Target.ID] = map[string]bool{}
				}
				bySurf[v.Target.ID][v.Target.Param] = true
			}
		}
		for _, role := range roles {
			if len(role.SurfaceIDs) == 0 {
				continue
			}
			id := role.SurfaceIDs[0]
			m := bySurf[id]
			if !m["nd"] || !m["vd"] {
				continue
			}
			nd, vd := materialNDVD(cfg.Surfaces, id, gc)
			if nd <= 0 || vd <= 0 {
				continue
			}
			addSlot(cfg.ID, id, nd, vd)
		}
	}

	out := make([]seedGlassSlotInfo, 0, len(varSlots))
	for _, role := range roles {
		if len(role.SurfaceIDs) == 0 {
			continue
		}
		id := role.SurfaceIDs[0]
		key := fmt.Sprintf("%s/%d", cfg.ID, id)
		if sl, ok := varSlots[key]; ok {
			out = append(out, sl)
		}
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

func runSeedGlassSweep(data []byte, args []string) {
	fs := flag.NewFlagSet("seed glass sweep", flag.ExitOnError)
	opts := clispec.Bind(clispec.SeedGlassSweep, fs)
	if err := opts.Parse(args); err != nil {
		errExitf("Error: %v", err)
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
	sc := resolveSeedConfig(&input, opts)
	if err := validateSeedConfig(sc); err != nil {
		errExitf("Error: %v", err)
	}
	gc, _ := openGlass(&input, opts.String("glass-dir"))
	if gc == nil {
		gc = glass.NewCatalog()
	}
	if sc.Glass == nil || len(sc.Glass.Candidates) == 0 {
		errExitf("Error: optimization.seed.glass.candidates is required (run 'rayweave seed glass rank' first)")
	}
	slots := sc.Glass.Candidates
	// Build combinations.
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
		totalComb *= len(ns)
		if totalComb < 0 {
			totalComb = math.MaxInt
		}
	}

	draws := sc.Draws
	if draws <= 0 || draws > totalComb {
		draws = totalComb
	}
	keep := sc.Keep
	if keep <= 0 {
		keep = 10
	}
	workers := sc.Workers
	if workers <= 0 {
		workers = 1
	}
	chunks := 1
	outDir := ""
	savePrefix := ""
	resume := true
	chunkStart := 1
	if sc.Glass.Sweep != nil {
		if sc.Glass.Sweep.Chunks > 0 {
			chunks = sc.Glass.Sweep.Chunks
		}
		outDir = sc.Glass.Sweep.Out
		savePrefix = sc.Glass.Sweep.Save
		if sc.Glass.Sweep.Resume != nil {
			resume = *sc.Glass.Sweep.Resume
		}
		if sc.Glass.Sweep.ChunkStart > 0 {
			chunkStart = sc.Glass.Sweep.ChunkStart
		}
	}
	if opts.Set("chunks") && opts.Int("chunks") > 0 {
		chunks = opts.Int("chunks")
	}
	if opts.Set("out") {
		outDir = opts.String("out")
	}
	if opts.Set("save") {
		savePrefix = opts.String("save")
	}
	if opts.Set("resume") {
		v, _, _ := opts.BoolString("resume")
		resume = v
	}
	if opts.Set("chunk-start") && opts.Int("chunk-start") > 0 {
		chunkStart = opts.Int("chunk-start")
	}
	_ = resume
	if outDir != "" {
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			errExitf("Error: %v", err)
		}
	}

	// Wavelengths (M1: reference wavelength only; M2 extends to config wavelengths max 5).
	wls := seedGlassWavelengths(input, sc)
	ctxBase, err := buildSeedGlassContext(input, sc, gc, wls)
	if err != nil {
		errExitf("Error: %v", err)
	}

	type cand struct {
		index   int
		score   float64
		maxSpot float64
		glasses map[string]string
		reason  string
	}
	results := make([]cand, 0, draws)
	for chunk := 0; chunk < chunks; chunk++ {
		chunkNo := chunkStart + chunk
		start := chunk * draws
		end := start + draws
		if start >= totalComb {
			break
		}
		if end > totalComb {
			end = totalComb
		}
		for idx := start; idx < end; idx++ {
			combo := comboAt(names, idx)
			assign := make(map[string]string, len(slots))
			for i := range slots {
				assign[slots[i].Slot] = combo[i]
			}
			score, maxSpot, reason := evaluateGlassCombination(input, ctxBase, sc, gc, slots, combo, wls)
			if reason != "" {
				if opts.Bool("verbose") {
					errOut("glass %d rejected: %s", idx, reason)
				}
				continue
			}
			results = append(results, cand{index: idx, score: score, maxSpot: maxSpot, glasses: assign})
			_ = chunkNo
		}
	}

	sort.Slice(results, func(i, j int) bool {
		if results[i].score != results[j].score {
			return results[i].score < results[j].score
		}
		return results[i].index < results[j].index
	})
	if len(results) > keep {
		results = results[:keep]
	}

	outDoc := types.Output{Input: input}
	outCands := make([]types.SeedGlassCandidate, 0, len(results))
	for rank, r := range results {
		rec := types.SeedGlassCandidate{Index: rank, Score: r.score, Glasses: r.glasses, MaxSpotRMS: r.maxSpot}
		outCands = append(outCands, rec)
		_ = savePrefix
	}
	outDoc.SeedGlassResult = &types.SeedGlassResult{
		Sampled:      draws * chunks,
		Evaluated:    draws * chunks,
		Feasible:     len(outCands),
		Kept:         len(outCands),
		BestIndex:    0,
		Combinations: totalComb,
		Wavelengths:  wls,
		Candidates:   outCands,
	}
	b, err := yaml.Marshal(outDoc)
	if err != nil {
		errExitf("Error: marshal: %v", err)
	}
	fmt.Print(string(b))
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

type seedGlassContext struct {
	configs []optimize.ConfigInput
	input   types.Input
}

func buildSeedGlassContext(input types.Input, sc types.SeedConfig, gc *glass.Catalog, wls []types.WavelengthSample) (*seedGlassContext, error) {
	configs := seedConfigInputs(input, gc)
	if len(configs) == 0 {
		return nil, fmt.Errorf("no active config found")
	}
	_ = sc
	_ = wls
	return &seedGlassContext{configs: configs, input: input}, nil
}

func evaluateGlassCombination(input types.Input, base *seedGlassContext, sc types.SeedConfig, gc *glass.Catalog, slots []types.SeedGlassSlot, combo []string, wls []types.WavelengthSample) (float64, float64, string) {
	configs := make([]optimize.ConfigInput, len(base.configs))
	for i := range base.configs {
		configs[i] = base.configs[i]
		configs[i].Surfaces = append([]types.Surface(nil), base.configs[i].Surfaces...)
	}
	for si, slot := range slots {
		name := combo[si]
		mat, err := resolveGlassMaterial(name, gc)
		if err != nil {
			return 0, 0, fmt.Sprintf("slot %s: %v", slot.Slot, err)
		}
		for ci := range configs {
			for k := range configs[ci].Surfaces {
				if configs[ci].Surfaces[k].ID == slot.Surface {
					configs[ci].Surfaces[k].Material = mat
				}
			}
		}
	}

	score := 0.0
	maxSpot := 0.0
	for ci := range configs {
		cfg := configs[ci]
		sys := types.System{Surfaces: append([]types.Surface(nil), cfg.Surfaces...), StopSurface: cfg.StopSurface}
		fields := fieldDefsFromItems(cfg.Fields)
		if len(fields) == 0 {
			fields = []types.FieldDef{{Angle: 0}}
		}
		wavelengths := make([]float64, 0, len(wls))
		weights := make([]float64, 0, len(wls))
		for _, w := range wls {
			if w.Value > 0 {
				wavelengths = append(wavelengths, w.Value)
				wt := w.Weight
				if wt <= 0 {
					wt = 1
				}
				weights = append(weights, wt)
			}
		}
		if len(wavelengths) == 0 {
			wavelengths = []float64{effectiveReferenceWavelength(input.Chief)}
			weights = []float64{1}
		}
		opts := psf.Options{NumRays: 32, GridType: types.GridPolar, Pupil: cfg.Pupil}
		opts.ReferenceSurface = cfg.RefSurface
		if opts.ReferenceSurface <= 0 {
			opts.ReferenceSurface = len(sys.Surfaces) - 1
		}
		spots, err := psf.ComputeSpot(sys, gc, fields, wavelengths, opts)
		if err != nil {
			return 0, 0, err.Error()
		}
		if len(spots) == 0 {
			return 0, 0, "no spot results"
		}
		wConfig := cfg.Weight
		if wConfig <= 0 {
			wConfig = 1
		}
		for _, sp := range spots {
			wField := 1.0
			if sp.FieldIndex >= 0 && sp.FieldIndex < len(cfg.Fields) {
				wField = cfg.Fields[sp.FieldIndex].Weight
				if wField <= 0 {
					wField = 1
				}
			}
			wWl := 1.0
			for wi, wl := range wavelengths {
				if math.Abs(wl-sp.Wavelength) < 1e-12 && wi < len(weights) {
					wWl = weights[wi]
					break
				}
			}
			rms := sp.SpotRMS
			if math.IsNaN(rms) || math.IsInf(rms, 0) {
				return 0, 0, "non-finite spot"
			}
			score += wConfig * wField * wWl * rms * rms
			if rms > maxSpot {
				maxSpot = rms
			}
		}
	}
	return score, maxSpot, ""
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
