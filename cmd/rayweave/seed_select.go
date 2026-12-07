package main

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/hiroki/rayweaver/internal/chief"
	"github.com/hiroki/rayweaver/internal/clispec"
	"github.com/hiroki/rayweaver/internal/cluster"
	"github.com/hiroki/rayweaver/internal/dls"
	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/optimize"
	"github.com/hiroki/rayweaver/internal/seed"
	"github.com/hiroki/rayweaver/internal/surface"
	"github.com/hiroki/rayweaver/internal/svgmeta"
	"github.com/hiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

// seedCampaignCandidate is one kept seed of one chunk, resolved to its file.
type seedCampaignCandidate struct {
	file    string // saved prescription, resolved against the campaign directory
	score   float64
	pattern string
	index   int // sampler position inside the chunk
	chunk   int
	powers  []float64
	gaps    []float64
}

// runSeedSelect reads a sweep's output, clusters every kept seed globally and
// writes the starts the next stage consumes: the selected files, selection.csv
// and — on stdout — the rank-1 prescription as a handover document with the
// rim_gap constraints and a `seed_selection_result` list.
func runSeedSelect(data []byte, args []string) {
	fs := flag.NewFlagSet("seed select", flag.ExitOnError)
	opts := clispec.Bind(clispec.SeedSelect, fs)
	if err := opts.Parse(args); err != nil {
		errExitf("Error: %v", err)
	}

	var stdinDoc *types.Output
	if len(data) > 0 {
		var doc types.Output
		if err := yaml.Unmarshal(data, &doc); err != nil {
			errExitf("Error: parsing stdin YAML: %v", err)
		}
		stdinDoc = &doc
	}

	dirs := opts.Strings("dirs")
	if len(dirs) == 0 {
		if dir := opts.String("dir"); dir != "" {
			dirs = []string{dir}
		}
	}
	// An empty --dirs value would otherwise resolve to the working directory.
	nonEmpty := dirs[:0]
	for _, d := range dirs {
		if d != "" {
			nonEmpty = append(nonEmpty, d)
		}
	}
	dirs = nonEmpty
	if len(dirs) == 0 {
		campaignDir := ""
		if stdinDoc != nil && stdinDoc.SeedSweepResult != nil {
			campaignDir = strings.TrimSpace(stdinDoc.SeedSweepResult.OutDir)
		}
		if campaignDir == "" && stdinDoc != nil && stdinDoc.Input.Optimization != nil && stdinDoc.Input.Optimization.Seed != nil && stdinDoc.Input.Optimization.Seed.Sweep != nil {
			campaignDir = strings.TrimSpace(stdinDoc.Input.Optimization.Seed.Sweep.Out)
		}
		if campaignDir == "" {
			errExitf("Error: seed select needs --dir DIR (or pipe a seed sweep YAML on stdin)")
		}
		if _, err := os.Stat(campaignDir); err != nil {
			errExitf("Error: recorded out_dir %q is not accessible: %v (pass --dir DIR)", campaignDir, err)
		}
		dirs = []string{campaignDir}
	}
	outDir := opts.String("out")
	if outDir == "" {
		outDir = filepath.Join(dirs[0], "selected")
	}

	selectCfg := types.SeedSelectConfig{N: 300, Confirm: "keep"}
	var seedCfg *types.SeedConfig
	if stdinDoc != nil && stdinDoc.Input.Optimization != nil {
		seedCfg = stdinDoc.Input.Optimization.Seed
	}
	if !opts.Set("n") && seedCfg != nil && seedCfg.Select != nil && seedCfg.Select.N > 0 {
		selectCfg.N = seedCfg.Select.N
	}
	if opts.Set("n") {
		selectCfg.N = opts.Int("n")
	}
	if !opts.Set("max-score") && seedCfg != nil && seedCfg.Select != nil {
		selectCfg.MaxScore = seedCfg.Select.MaxScore
	}
	if opts.Set("max-score") {
		selectCfg.MaxScore = opts.Float("max-score")
	}
	if !opts.Set("confirm") && seedCfg != nil && seedCfg.Select != nil && seedCfg.Select.Confirm != "" {
		selectCfg.Confirm = seedCfg.Select.Confirm
	}
	if opts.Set("confirm") {
		selectCfg.Confirm = opts.String("confirm")
	}
	fingerprint := opts.String("fingerprint")
	if !opts.Set("fingerprint") && seedCfg != nil && seedCfg.Cluster != nil && seedCfg.Cluster.Fingerprint != "" {
		fingerprint = seedCfg.Cluster.Fingerprint
	}
	minCluster := opts.Int("min-cluster")
	if !opts.Set("min-cluster") && seedCfg != nil && seedCfg.Cluster != nil && seedCfg.Cluster.MinSize > 0 {
		minCluster = seedCfg.Cluster.MinSize
	}
	verbose := opts.Bool("verbose")
	if selectCfg.N <= 0 {
		errExitf("Error: --n must be positive (got %d)", selectCfg.N)
	}
	switch selectCfg.Confirm {
	case "keep", "drop":
	default:
		errExitf("Error: --confirm must be keep or drop (got %q)", selectCfg.Confirm)
	}
	switch fingerprint {
	case "", "wide_powers+gaps":
	default:
		errExitf("Error: --fingerprint must be \"\" or wide_powers+gaps (got %q)", fingerprint)
	}

	candidates, err := readSeedCampaigns(dirs)
	if err != nil {
		errExitf("Error: %v", err)
	}
	if len(candidates) == 0 {
		errExitf("Error: %s has no seed_result candidates (was the sweep run with --save?)", strings.Join(dirs, ", "))
	}
	capped := candidates[:0]
	for _, c := range candidates {
		if selectCfg.MaxScore > 0 && c.score > selectCfg.MaxScore {
			continue
		}
		capped = append(capped, c)
	}
	if len(capped) == 0 {
		errExitf("Error: no seed scores at or below --max-score %v", selectCfg.MaxScore)
	}
	candidates = capped

	// The global family pass: the power pattern groups the candidates, HDBSCAN
	// splits each group. This is the same rule the per-chunk run used, applied
	// once over the whole campaign, which is what makes the family count a
	// property of the campaign instead of of its chunks.
	items := make([]seed.Candidate, len(candidates))
	for i, c := range candidates {
		vec := c.powers
		if fingerprint == "wide_powers+gaps" {
			if len(c.gaps) == 0 {
				errExitf("Error: %s has no wide_gaps (the campaign predates the field); select on powers only", c.file)
			}
			vec = append(append([]float64{}, c.powers...), c.gaps...)
		}
		desc := seed.NewDescriptor(vec)
		desc.Pattern = c.pattern
		if desc.Pattern == "" {
			desc.Pattern = seed.Pattern(c.powers)
		}
		items[i] = seed.Candidate{Index: i, Score: c.score, Descriptor: desc.Powers, Pattern: desc.Pattern}
	}
	scales := seed.Scales(descriptorsOf(items))
	scaled := make([][]float64, len(items))
	for i := range items {
		row := make([]float64, len(items[i].Descriptor))
		for j, v := range items[i].Descriptor {
			s := 1.0
			if j < len(scales) && scales[j] > 0 {
				s = scales[j]
			}
			row[j] = v / s
		}
		scaled[i] = row
	}
	clusterCfg := cluster.Config{MinClusterSize: minCluster, MinSamples: minCluster, AllowSingleCluster: true}
	if clusterCfg.MinClusterSize <= 0 {
		clusterCfg.MinClusterSize = int(math.Ceil(0.02 * float64(len(items))))
		if clusterCfg.MinClusterSize < 5 {
			clusterCfg.MinClusterSize = 5
		}
	}
	if clusterCfg.MinSamples <= 0 {
		clusterCfg.MinSamples = clusterCfg.MinClusterSize
	}
	res := clusterByPattern(items, clusterCfg, scaled)
	// The confirmation drops starts (a lens whose fields do not resolve is not
	// a start the DLS can use), so the pool it walks is much larger than the
	// quota: every candidate in family order when that is affordable.
	kept := seed.SelectByCluster(items, res.Labels, min(len(items), selectCfg.N*20))
	if verbose {
		errOut("seed select: %d candidates, %d families, selecting %d", len(items), len(res.Sizes), selectCfg.N)
	}

	// Confirmation runs each start through chief --all-configs. A seed the
	// chief solver cannot image is not a start the DLS can use; "drop" removes
	// it and takes the next one in family order.
	docCache := make(map[int]*types.Input, len(kept))
	loadDoc := func(i int) *types.Input {
		if doc, ok := docCache[i]; ok {
			return doc
		}
		doc, err := readSeedDocument(candidates[i].file)
		if err != nil {
			errExitf("Error: %v", err)
		}
		docCache[i] = doc
		return doc
	}
	glassDir := opts.String("glass-dir")
	if glassDir == "" && stdinDoc != nil && stdinDoc.Input.GlassCatalog != nil {
		glassDir = stdinDoc.Input.GlassCatalog.Directory
	}
	gc, _ := openGlass(loadDoc(0), glassDir)
	// By default keep the entrance-pupil setting; opt in to convert starts to a
	// physical stop in the handover.
	materializeStop := false
	if seedCfg != nil && seedCfg.Repair != nil && seedCfg.Repair.Stop != nil && seedCfg.Repair.Stop.Materialize != nil {
		materializeStop = *seedCfg.Repair.Stop.Materialize
	}
	if opts.Set("stop-materialize") {
		v, _, err := opts.BoolString("stop-materialize")
		if err != nil {
			errExitf("Error: %v", err)
		}
		materializeStop = v
	}
	// The handover may keep the seed's physical stop: one plane, one diameter
	// for every position, rear-anchored in the solved host gap. The pupil
	// position is a property of the geometry (seed decides it), not a free ep
	// variable; the DLS may not search unreachable pupils.
	prepare := func(doc *types.Input) *types.Input {
		cp := cloneSeedDocument(doc)
		if materializeStop {
			seedHandoverStop(cp)
		}
		return cp
	}
	failures := make(map[int]string)
	var picked []int
	for _, cand := range kept {
		if len(picked) >= selectCfg.N {
			break
		}
		i := cand.Index
		doc := prepare(loadDoc(i))
		if err := seedConfirmStart(doc, gc); err != nil {
			failures[i] = err.Error()
			if selectCfg.Confirm == "drop" {
				if verbose {
					errOut("seed select: dropping %s: %v", candidates[i].file, err)
				}
				continue
			}
		}
		picked = append(picked, i)
	}
	if len(picked) == 0 {
		errExitf("Error: no start survived the chief confirmation")
	}
	if len(picked) < selectCfg.N && verbose {
		errOut("seed select: only %d starts selected (asked %d)", len(picked), selectCfg.N)
	}

	// The starts, in selection order. The handover's box is the rank-1
	// document's; a value slightly outside it is clamped in rather than
	// dropped: it is a start, and the DLS moves it.
	base := prepare(loadDoc(picked[0]))
	boxes := seedVariableBoxes(base.Optimization)
	labelOf := make(map[int]int, len(items))
	for i, l := range res.Labels {
		labelOf[i] = l
	}
	starts := make([]types.SeedStart, 0, len(picked))
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		errExitf("Error: %v", err)
	}
	for rank, i := range picked {
		doc := loadDoc(i)
		if i != picked[0] {
			doc = prepare(doc)
		} else {
			doc = base
		}
		x, err := seedDocumentVector(doc, gc)
		if err != nil {
			errExitf("Error: %s: %v", candidates[i].file, err)
		}
		states := seedClampStates(seedStartStates(doc, x), boxes)
		name := filepath.Base(candidates[i].file)
		if err := copySeedFile(candidates[i].file, filepath.Join(outDir, name)); err != nil {
			errExitf("Error: %v", err)
		}
		starts = append(starts, types.SeedStart{
			File:      name,
			Score:     candidates[i].score,
			Family:    labelOf[i],
			Pattern:   candidates[i].pattern,
			Variables: states,
		})
		if verbose {
			errOut("seed select: %d %s score %.6g family %d", rank+1, name, candidates[i].score, labelOf[i])
		}
	}
	if err := writeSeedSelectionCSV(filepath.Join(outDir, "selection.csv"), starts, failures, picked); err != nil {
		errExitf("Error: %v", err)
	}

	// The handover document is the rank-1 prescription with what the next
	// stage needs and without what would fight it.
	doc := base
	seedHandoverConstraints(doc, 0.2)
	if opts.Set("n") || opts.Set("max-score") || opts.Set("confirm") {
		if doc.Optimization == nil {
			doc.Optimization = &types.OptimizationConfig{}
		}
		if doc.Optimization.Seed == nil {
			doc.Optimization.Seed = &types.SeedConfig{}
		}
		if doc.Optimization.Seed.Select == nil {
			doc.Optimization.Seed.Select = &types.SeedSelectConfig{}
		}
		if opts.Set("n") {
			doc.Optimization.Seed.Select.N = selectCfg.N
		}
		if opts.Set("max-score") {
			doc.Optimization.Seed.Select.MaxScore = selectCfg.MaxScore
		}
		if opts.Set("confirm") {
			doc.Optimization.Seed.Select.Confirm = selectCfg.Confirm
		}
	}
	if opts.Set("fingerprint") || opts.Set("min-cluster") {
		if doc.Optimization == nil {
			doc.Optimization = &types.OptimizationConfig{}
		}
		if doc.Optimization.Seed == nil {
			doc.Optimization.Seed = &types.SeedConfig{}
		}
		if doc.Optimization.Seed.Cluster == nil {
			doc.Optimization.Seed.Cluster = &types.SeedClusterConfig{}
		}
		if opts.Set("fingerprint") {
			doc.Optimization.Seed.Cluster.Fingerprint = fingerprint
		}
		if opts.Set("min-cluster") {
			doc.Optimization.Seed.Cluster.MinSize = minCluster
		}
	}
	output := types.Output{Input: *doc, SeedSelection: &types.SeedSelectionResult{
		Count:       len(starts),
		Fingerprint: fingerprint,
		MaxScore:    selectCfg.MaxScore,
		Seeds:       starts,
	}}
	withOutputMetadata(&output.Input, "seed", subcmdArgs())
	writeYAML(&output)
}

// resolveSeedCampaignFile maps a candidate's recorded file onto the campaign
// directory. A sweep records the path it was given, which is relative to the
// sweep's working directory ("campA/c1-s0.yaml" for --out campA), so the file
// is looked up beside the campaign document first and by its base name second.
func resolveSeedCampaignFile(dir, file string) (string, error) {
	if filepath.IsAbs(file) {
		if _, err := os.Stat(file); err != nil {
			return file, err
		}
		return file, nil
	}
	paths := []string{filepath.Join(dir, file)}
	if base := filepath.Base(file); base != filepath.Clean(file) {
		paths = append(paths, filepath.Join(dir, base))
	}
	var firstErr error
	for _, p := range paths {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		} else if firstErr == nil {
			firstErr = err
		}
	}
	return paths[0], firstErr
}

var seedResultChunk = regexp.MustCompile(`^result-c(\d+)\.(?:yaml|yml|svg)$`)

// readSeedCampaigns concatenates the candidates of several campaign
// directories, in the order given (a sharded campaign's nodes each write their
// own directory, and the aggregate is built afterwards). A directory that
// cannot be read is skipped as long as another one can; every directory failing
// is an error, reported with the first failure. A seed file reached through two
// directories (the same directory listed twice) is counted once.
func readSeedCampaigns(dirs []string) ([]seedCampaignCandidate, error) {
	var out []seedCampaignCandidate
	var firstErr error
	loaded := 0
	for _, dir := range dirs {
		cands, err := readSeedCampaign(dir)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		loaded++
		out = append(out, cands...)
	}
	if loaded == 0 {
		if firstErr == nil {
			return nil, fmt.Errorf("no campaign directory given")
		}
		return nil, firstErr
	}
	seen := make(map[string]bool, len(out))
	unique := out[:0]
	for _, c := range out {
		key := filepath.Clean(c.file)
		if seen[key] {
			continue
		}
		seen[key] = true
		unique = append(unique, c)
	}
	return unique, nil
}

// readSeedCampaign reads a sweep's candidates. Preferred: sweep_result.yaml.
// Fallbacks: campaign.jsonl seed events, then legacy result-cN.yaml files.
func readSeedCampaign(dir string) ([]seedCampaignCandidate, error) {
	if cands, err := readSeedCampaignSweepResult(filepath.Join(dir, "sweep_result.yaml"), dir); err == nil && len(cands) > 0 {
		return cands, nil
	}
	if cands, err := readSeedCampaignJSONL(filepath.Join(dir, "campaign.jsonl"), dir); err == nil && len(cands) > 0 {
		return cands, nil
	}
	return readSeedCampaignLegacy(dir)
}

func readSeedCampaignSweepResult(path, dir string) ([]seedCampaignCandidate, error) {
	data, err := readSeedFileData(path)
	if err != nil {
		return nil, err
	}
	var doc types.Output
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	if doc.SeedResult == nil {
		return nil, nil
	}
	return seedCandidatesFromResult(doc.SeedResult.Candidates, dir, path, 0), nil
}

func readSeedCampaignJSONL(path, dir string) ([]seedCampaignCandidate, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []seedCampaignCandidate
	seen := map[string]bool{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		var ev struct {
			Event         string    `json:"event"`
			Chunk         int       `json:"chunk"`
			File          string    `json:"file"`
			Score         float64   `json:"score"`
			Pattern       string    `json:"pattern"`
			ElementPowers []float64 `json:"element_powers"`
			WideGaps      []float64 `json:"wide_gaps"`
			SampleIndex   int       `json:"sample_index"`
		}
		if json.Unmarshal(sc.Bytes(), &ev) != nil || ev.Event != "seed" || ev.File == "" {
			continue
		}
		file, err := resolveSeedCampaignFile(dir, ev.File)
		if err != nil {
			continue
		}
		if seen[file] {
			continue
		}
		seen[file] = true
		out = append(out, seedCampaignCandidate{file: file, score: ev.Score, pattern: ev.Pattern, index: ev.SampleIndex, chunk: ev.Chunk, powers: ev.ElementPowers, gaps: ev.WideGaps})
	}
	return out, nil
}

func readSeedCampaignLegacy(dir string) ([]seedCampaignCandidate, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	type chunk struct {
		n    int
		file string
	}
	var chunks []chunk
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		m := seedResultChunk.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		chunks = append(chunks, chunk{n: n, file: filepath.Join(dir, e.Name())})
	}
	if len(chunks) == 0 {
		return nil, fmt.Errorf("%s has no sweep_result.yaml, campaign.jsonl, or result-cN.yaml", dir)
	}
	sort.Slice(chunks, func(i, j int) bool { return chunks[i].n < chunks[j].n })
	var out []seedCampaignCandidate
	seen := make(map[string]bool)
	for _, ch := range chunks {
		data, err := readSeedFileData(ch.file)
		if err != nil {
			return nil, err
		}
		var doc types.Output
		if err := yaml.Unmarshal(data, &doc); err != nil {
			return nil, fmt.Errorf("%s: %v", ch.file, err)
		}
		if doc.SeedResult == nil {
			continue
		}
		for _, c := range doc.SeedResult.Candidates {
			if c.File == "" {
				continue
			}
			file, err := resolveSeedCampaignFile(dir, c.File)
			if err != nil {
				return nil, fmt.Errorf("%s names %s, which is missing: %v", ch.file, c.File, err)
			}
			if seen[file] {
				continue
			}
			seen[file] = true
			out = append(out, seedCampaignCandidate{file: file, score: c.Score, pattern: c.PowerPattern, index: c.SampleIndex, chunk: ch.n, powers: c.ElementPowers, gaps: c.WideGaps})
		}
	}
	return out, nil
}

func seedCandidatesFromResult(cands []types.SeedCandidate, dir, src string, chunk int) []seedCampaignCandidate {
	out := make([]seedCampaignCandidate, 0, len(cands))
	seen := map[string]bool{}
	for _, c := range cands {
		if c.File == "" {
			continue
		}
		file, err := resolveSeedCampaignFile(dir, c.File)
		if err != nil {
			continue
		}
		if seen[file] {
			continue
		}
		seen[file] = true
		out = append(out, seedCampaignCandidate{file: file, score: c.Score, pattern: c.PowerPattern, index: c.SampleIndex, chunk: chunk, powers: c.ElementPowers, gaps: c.WideGaps})
	}
	return out
}

func descriptorsOf(items []seed.Candidate) [][]float64 {
	out := make([][]float64, len(items))
	for i := range items {
		out[i] = items[i].Descriptor
	}
	return out
}

// readSeedFileData returns the pipeline YAML a stored seed or campaign file
// carries. A seed saved as `.svg` embeds the document in the SVG metadata
// (the same container plot writes), so it is unwrapped here; any other file is
// read as YAML.
func readSeedFileData(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if !svgmeta.LooksLikeXML(data) {
		return data, nil
	}
	doc, err := svgmeta.Extract(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %v", path, err)
	}
	if w := doc.HashWarning(); w != "" {
		errOut("Warning: %s: %s", path, w)
	}
	return doc.YAML, nil
}

func readSeedDocument(path string) (*types.Input, error) {
	data, err := readSeedFileData(path)
	if err != nil {
		return nil, err
	}
	var doc types.Input
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("%s: %v", path, err)
	}
	return &doc, nil
}

// seedConfirmPupil resolves the config's entrance pupil for the handover
// check: the prepared pupil the optimiser already resolved, else one prepared
// here so the check reads the same pupil the command would report.
func seedConfirmPupil(input *types.Input, cfg types.Config, gc *glass.Catalog, wl float64) *types.ResolvedPupil {
	if cfg.PreparedPupil != nil {
		return cfg.PreparedPupil
	}
	if rp, ok := preparePupilFor(input, &cfg, fieldDefsFromItems(cfg.Fields), wl, gc); ok {
		return &rp
	}
	return nil
}

// seedConfirmStart runs the chief solver over every active config, which is
// what `chief --all-configs` reports as an error.
func seedConfirmStart(input *types.Input, gc *glass.Catalog) error {
	if input.Chief == nil || len(input.Configs) == 0 {
		return fmt.Errorf("no chief section or configs")
	}
	wl := input.Chief.ReferenceWavelength
	if wl <= 0 {
		wl = types.DefaultWavelength
	}
	pol := types.NewCircularJones(true)
	if input.Rays != nil {
		pol = input.Rays.Polarization
	}
	for i := range input.Configs {
		cfg := &input.Configs[i]
		if !cfg.Active {
			continue
		}
		cfgCopy := cfg
		surface.Precompute(cfgCopy.Surfaces)
		sys := types.System{Surfaces: cfgCopy.Surfaces, StopSurface: declaredStopSurface(input)}
		results := chief.DetermineChiefRaysGridMode(
			sys,
			fieldDefsFromItems(cfgCopy.Fields),
			input.Chief.ReferenceSurface,
			input.Chief.NumRays,
			gc,
			pol,
			wl,
			false,
			input.Chief.GridType,
			nil, nil, nil,
			seedConfirmPupil(input, *cfgCopy, gc, wl),
			input.Chief.NumRings, input.Chief.NumSpokes,
			input.Chief.ChiefRayDefinition,
		)
		if err := chief.CheckFieldResolution(cfg.ID, results); err != nil {
			return err
		}
	}
	return nil
}

// seedDocumentVector is the variable vector the document itself describes:
// every variable's current value, in the optimizer's order.
func seedDocumentVector(input *types.Input, gc *glass.Catalog) ([]float64, error) {
	model, err := seedDocumentModel(input, gc)
	if err != nil {
		return nil, err
	}
	return model.InitialState(), nil
}

// seedDocumentModel builds the optimizer a document describes, without running
// it: the variable order and the values are all the handover and the selection
// need.
func seedDocumentModel(input *types.Input, gc *glass.Catalog) (dls.Model, error) {
	if input.Optimization == nil {
		return nil, fmt.Errorf("no optimization section")
	}
	configs := buildConfigInputs(*input, gc)
	if len(configs) == 0 {
		return nil, fmt.Errorf("no active configs")
	}
	oc := input.Optimization
	shared, local := oc.SharedVariables, oc.LocalVariables
	if len(shared) == 0 && len(local) == 0 {
		shared, local = seedVariables(*input, configs)
	}
	tuning := resolveDLSTuning(oc, false)
	return optimize.NewMultiOptimizer(configs, shared, local, oc.VariableLinks, gc,
		tuning.maxIter, tuning.mu, tuning.tol, tuning.epsilon, tuning.gridMargin,
		tuning.numRays, oc.MuConMax, 2, nil, nil, 0, 0, false, false,
		oc.AdaptiveDamping, oc.RegionActive), nil
}

// seedStartStates renders the vector as the state list escape / pso consume.
func seedStartStates(input *types.Input, x []float64) []types.GlobalVarState {
	oc := input.Optimization
	if len(oc.SharedVariables) == 0 && len(oc.LocalVariables) == 0 {
		vars := make([]optimize.Variable, 0, len(oc.Variables))
		for _, v := range oc.Variables {
			if !v.Active {
				continue
			}
			vars = append(vars, optimize.Variable{Name: v.Name, SurfaceID: v.Target.ID, Param: v.Target.Param})
		}
		return buildSingleVarStates(vars, x)
	}
	return buildMultiVarStates(oc, x)
}

// seedVariableBoxes maps every active variable name to its (min, max).
func seedVariableBoxes(opt *types.OptimizationConfig) map[string][2]float64 {
	out := make(map[string][2]float64)
	if opt == nil {
		return out
	}
	for _, sv := range opt.SharedVariables {
		if sv.Active {
			out[sv.Name] = [2]float64{sv.Min, sv.Max}
		}
	}
	for _, lv := range opt.LocalVariables {
		if lv.Active {
			out[lv.Name] = [2]float64{lv.Min, lv.Max}
		}
	}
	for _, v := range opt.Variables {
		if v.Active {
			out[v.Name] = [2]float64{v.Min, v.Max}
		}
	}
	return out
}

// seedClampStates brings each value into the handover's box.
func seedClampStates(states []types.GlobalVarState, boxes map[string][2]float64) []types.GlobalVarState {
	for i := range states {
		box, ok := boxes[states[i].Name]
		if !ok {
			continue
		}
		if states[i].After < box[0] {
			states[i].After = box[0]
		}
		if states[i].After > box[1] {
			states[i].After = box[1]
		}
	}
	return states
}

// cloneSeedDocument copies the sections the handover rewrites (surfaces, the
// variable set, the chief block), so restoring one start cannot mutate another.
func cloneSeedDocument(in *types.Input) *types.Input {
	out := *in
	out.Configs = append([]types.Config{}, in.Configs...)
	for i := range out.Configs {
		out.Configs[i].Surfaces = append([]types.Surface{}, in.Configs[i].Surfaces...)
	}
	if in.Chief != nil {
		c := *in.Chief
		out.Chief = &c
	}
	if in.Optimization != nil {
		o := *in.Optimization
		o.LocalVariables = append([]types.LocalVariableDef{}, in.Optimization.LocalVariables...)
		o.SharedVariables = append([]types.SharedVariable{}, in.Optimization.SharedVariables...)
		for i := range o.SharedVariables {
			o.SharedVariables[i].Bindings = append([]types.SharedVariableBinding{}, in.Optimization.SharedVariables[i].Bindings...)
		}
		o.Constraints = append([]types.ConstraintOperand{}, in.Optimization.Constraints...)
		out.Optimization = &o
	}
	return &out
}

func copySeedFile(src, dst string) error {
	if filepath.Clean(src) == filepath.Clean(dst) {
		return nil
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return writeFileAtomic(dst, data)
}

// writeSeedSelectionCSV records the selection in the campaign's own words: rank,
// file, score, family, pattern and whether the chief confirmation passed.
func writeSeedSelectionCSV(path string, starts []types.SeedStart, failures map[int]string, picked []int) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	defer w.Flush()
	if err := w.Write([]string{"rank", "file", "score", "family", "pattern", "chief"}); err != nil {
		return err
	}
	for i, s := range starts {
		status := "ok"
		if i < len(picked) {
			if msg, bad := failures[picked[i]]; bad {
				status = "failed: " + msg
			}
		}
		if err := w.Write([]string{
			strconv.Itoa(i + 1), s.File, strconv.FormatFloat(s.Score, 'g', -1, 64),
			strconv.Itoa(s.Family), s.Pattern, status,
		}); err != nil {
			return err
		}
	}
	return w.Error()
}

// seedHandoverConstraints appends a rim_gap floor to every internal air gap of
// the document, so the DLS keeps the mechanical clearance the seed's shape needs
// at every position. It is idempotent, and it writes the constraint into each
// position's own list: a config that declares its own constraints replaces the
// document-wide ones, so a global rim list would never reach it.
func seedHandoverConstraints(input *types.Input, floor float64) {
	if input.Optimization == nil || len(input.Configs) == 0 {
		return
	}
	// The iris is one piece of hardware, so the handover states one pupil spec:
	// the drawn position's. A longer position's inherited EPD target is dropped
	// here, before the merge below, or it would survive in its own list and pull
	// the shared stop diameter away from the wide aperture.
	seedKeepDrawnEPD(input)
	oc := input.Optimization
	stop := declaredStopSurface(input)
	// Every config shares one prescription, so the air gaps of config 0 are the
	// air gaps of the document. A materialized stop is a plane inside an air
	// gap, not an element: look past it for the next glass, or the gap it
	// splits is left unconstrained.
	var gaps []int
	for i := 0; i+1 < len(input.Configs[0].Surfaces); i++ {
		s := input.Configs[0].Surfaces[i]
		next := i + 1
		for next < len(input.Configs[0].Surfaces) && input.Configs[0].Surfaces[next].Role == "stop" {
			next++
		}
		if next >= len(input.Configs[0].Surfaces) || !s.Material.IsAir() || input.Configs[0].Surfaces[next].Material.IsAir() || s.ID == stop {
			continue
		}
		gaps = append(gaps, s.ID)
	}
	for ci := range input.Configs {
		cfg := &input.Configs[ci]
		base := cfg.Constraints
		if len(base) == 0 {
			base = oc.Constraints
		}
		list := append([]types.ConstraintOperand{}, base...)
		existingRim := make(map[int]bool)
		hasEPD := false
		for _, c := range list {
			if c.Measure == types.MeasureRimGap {
				existingRim[c.Surface] = true
			}
			if c.Measure == types.MeasureEntrancePupilDiameter {
				hasEPD = true
			}
		}
		for _, id := range gaps {
			if existingRim[id] {
				continue
			}
			list = append(list, types.ConstraintOperand{
				Kind:    types.ConstraintInequalityLower,
				Measure: types.MeasureRimGap,
				Surface: id,
				Lower:   floor,
				Weight:  1000,
				Active:  true,
			})
		}
		// The wide position's entrance pupil is the spec; tele's F-number is
		// free (a brighter tele is welcome), so no tele EPD constraint.
		if ci == 0 && !hasEPD {
			list = append(list, types.ConstraintOperand{
				Kind:    types.ConstraintEquality,
				Measure: types.MeasureEntrancePupilDiameter,
				Target:  8.75,
				Weight:  1000,
				Active:  true,
			})
		}
		cfg.Constraints = list
	}
}
