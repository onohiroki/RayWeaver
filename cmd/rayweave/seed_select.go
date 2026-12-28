package main

import (
	"encoding/csv"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/onohiroki/rayweaver/internal/chief"
	"github.com/onohiroki/rayweaver/internal/clispec"
	"github.com/onohiroki/rayweaver/internal/cluster"
	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/optimize"
	"github.com/onohiroki/rayweaver/internal/seed"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/svgmeta"
	"github.com/onohiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

// seedCampaignCandidate is one usable record of the campaign, resolved to the
// saved document when the record names one.
type seedCampaignCandidate struct {
	file    string // saved prescription, resolved against the campaign directory
	score   float64
	pattern string
	index   int // sampler position inside the chunk
	chunk   int
	powers  []float64
	gaps    []float64
	x       []float64 // the seed vector, in the document-declared order
	// The saved lens's measurements, carried into the handover so a reader can
	// rank or filter the starts on them.
	maxSpot   float64
	edge      float64
	vig       float64
	rim       float64
	savedSpot float64
	// rec is the campaign record itself: its lens geometry is what makes the
	// seed rebuildable without the saved file.
	rec *types.SeedRecord
}

// seedRecordFile resolves a record file. A sweep records the path it was run
// with, relative to its working directory, so a reader finds it as recorded
// first and beside the campaign directory second.
func seedRecordFile(campaignDir, file string) string {
	if file == "" {
		return ""
	}
	if filepath.IsAbs(file) {
		return file
	}
	if _, err := os.Stat(file); err == nil {
		return file
	}
	if campaignDir != "" {
		p := filepath.Join(campaignDir, filepath.Base(file))
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return file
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

	// The campaign document is the input: a sweep streamed stdout, or a merge
	// of several of them. A record carries the variable vector, so its saved
	// file is an optimisation, not a requirement.
	if stdinDoc == nil || len(stdinDoc.SeedCandidates) == 0 {
		errExitf("Error: seed select needs a campaign document on stdin (seed_candidates); pipe seed sweep or seed merge into it")
	}
	campaignDir := strings.TrimSpace(stdinDoc.SeedSweepResult.OutDir)
	outDir := opts.String("out")
	if outDir == "" {
		outDir = "selected"
	}

	candidates := make([]seedCampaignCandidate, 0, len(stdinDoc.SeedCandidates))
	seenSeed := make(map[[2]int]bool, len(stdinDoc.SeedCandidates))
	for _, rec := range stdinDoc.SeedCandidates {
		key := [2]int{rec.Chunk, rec.SampleIndex}
		if seenSeed[key] {
			continue
		}
		seenSeed[key] = true
		candidates = append(candidates, seedCampaignCandidate{
			file:      seedRecordFile(campaignDir, rec.File),
			score:     rec.Score,
			pattern:   rec.Pattern,
			index:     rec.SampleIndex,
			chunk:     rec.Chunk,
			powers:    rec.Powers,
			gaps:      rec.Gaps,
			x:         rec.X,
			savedSpot: rec.SavedSpot,
			maxSpot:   rec.MaxSpot,
			edge:      rec.Edge,
			vig:       rec.Vig,
			rim:       rec.Rim,
			rec:       &rec,
		})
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

	if len(candidates) == 0 {
		errExitf("Error: the campaign document has no seed candidates")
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
	// Rank on the saved lens, not on the coarse pre-save grid: the worst field
	// RMS of the grid the usability check traced, then the sweep score. A
	// candidate without the measurement (an older campaign) ranks last.
	rankLess := func(a, b int) bool {
		ka, kb := candidates[a].savedSpot, candidates[b].savedSpot
		if ka <= 0 {
			ka = math.Inf(1)
		}
		if kb <= 0 {
			kb = math.Inf(1)
		}
		if ka != kb {
			return ka < kb
		}
		return candidates[a].score < candidates[b].score
	}
	// Families in rank order, members in rank order. The walk takes one
	// representative per family first, then a second pass, and so on, so the
	// handover is as diverse as the quota allows and a family that cannot
	// produce a start does not take another family's place.
	type seedFamily struct {
		label   int
		members []int
	}
	byLabel := make(map[int]*seedFamily, len(res.Sizes))
	fams := make([]*seedFamily, 0, len(res.Sizes))
	for i, l := range res.Labels {
		f := byLabel[l]
		if f == nil {
			f = &seedFamily{label: l}
			byLabel[l] = f
			fams = append(fams, f)
		}
		f.members = append(f.members, i)
	}
	for _, f := range fams {
		sort.SliceStable(f.members, func(a, b int) bool { return rankLess(f.members[a], f.members[b]) })
	}
	sort.SliceStable(fams, func(a, b int) bool { return rankLess(fams[a].members[0], fams[b].members[0]) })
	order := make([]int, 0, len(items))
	for round := 0; ; round++ {
		added := false
		for _, f := range fams {
			if round < len(f.members) {
				order = append(order, f.members[round])
				added = true
			}
		}
		if !added {
			break
		}
	}
	if verbose {
		errOut("seed select: %d candidates, %d families, selecting %d", len(items), len(fams), selectCfg.N)
	}

	glassDir := opts.String("glass-dir")
	if glassDir == "" && stdinDoc.Input.GlassCatalog != nil {
		glassDir = stdinDoc.Input.GlassCatalog.Directory
	}
	glassFiles := opts.Strings("glass-file")
	gc, _ := openGlass(&stdinDoc.Input, glassDir, glassFiles...)
	// The campaign document is the base every record is rebuilt on: a record
	// carries the lens the save wrote, so the saved file is only an artefact.
	// An old campaign without geometry falls back to reading the file.
	docCache := make(map[int]*types.Input, len(order))
	loadDoc := func(i int) *types.Input {
		if doc, ok := docCache[i]; ok {
			return doc
		}
		var doc *types.Input
		if rec := candidates[i].rec; rec != nil && len(rec.Lenses) > 0 {
			built, err := seedDocFromRecord(stdinDoc.Input, seedCfg, gc, *rec)
			if err != nil {
				errExitf("Error: %s: %v", candidates[i].file, err)
			}
			doc = built
		} else {
			loaded, err := readSeedDocument(candidates[i].file)
			if err != nil {
				errExitf("Error: %v", err)
			}
			doc = loaded
		}
		docCache[i] = doc
		return doc
	}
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
			seedHandoverStop(cp, gc)
		}
		return cp
	}
	failures := make(map[int]string)
	// unconfirmed marks a start whose chief confirmation was skipped: the sweep
	// already judged every field of exactly this lens (the record set is
	// usable-only) and prepare() does not change the geometry unless it
	// materializes the stop, so the confirmation would trace the same fields
	// again. selection.csv says "usable" for those, not "ok".
	unconfirmed := make(map[int]bool)
	var picked []int
	for _, i := range order {
		if len(picked) >= selectCfg.N {
			break
		}
		doc := prepare(loadDoc(i))
		if !materializeStop {
			unconfirmed[i] = true
			picked = append(picked, i)
			continue
		}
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

	// The handover document is the rank-1 start's, so rank 1 must be a lens the
	// next stage can actually optimise: the optimiser freezes every
	// image-height field on a strict trace, and a rank-1 whose written apertures
	// clip the declared wide field leaves every escape/pso minimum infeasible
	// (measured at f/2.8 with a 0.5 mm edge floor). The chief command resolves
	// fields leniently, so this is a separate check, and only rank 1 needs it:
	// the other starts are points in the same variable space.
	baseIdx := -1
	for _, i := range picked {
		if seedConfirmFields(loadDoc(i), gc) == nil {
			baseIdx = i
			break
		}
	}
	if baseIdx < 0 {
		errExitf("Error: no selected start forms the declared fields at the handover geometry")
	}
	if baseIdx != picked[0] {
		for k, i := range picked {
			if i == baseIdx {
				copy(picked[1:k+1], picked[0:k])
				picked[0] = baseIdx
				break
			}
		}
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
		if name == "" || name == "." {
			name = fmt.Sprintf("c%d-s%d.yaml", candidates[i].chunk, candidates[i].index)
		}
		target := filepath.Join(outDir, name)
		// A campaign that saved its seeds is copied exactly; a record-only
		// campaign writes the rebuilt document instead.
		if candidates[i].file != "" {
			if _, err := os.Stat(candidates[i].file); err == nil {
				if err := copySeedFile(candidates[i].file, target); err != nil {
					errExitf("Error: %v", err)
				}
			} else if err := writeSeedDocument(doc, target); err != nil {
				errExitf("Error: %v", err)
			}
		} else if err := writeSeedDocument(doc, target); err != nil {
			errExitf("Error: %v", err)
		}
		starts = append(starts, types.SeedStart{
			File:      name,
			Score:     candidates[i].score,
			Family:    labelOf[i],
			Pattern:   candidates[i].pattern,
			MaxSpot:   candidates[i].maxSpot,
			Edge:      candidates[i].edge,
			Vig:       candidates[i].vig,
			Rim:       candidates[i].rim,
			Variables: states,
		})
		if verbose {
			errOut("seed select: %d %s score %.6g family %d", rank+1, name, candidates[i].score, labelOf[i])
		}
	}
	if err := writeSeedSelectionCSV(filepath.Join(outDir, "selection.csv"), starts, failures, picked, unconfirmed); err != nil {
		errExitf("Error: %v", err)
	}

	// The handover document is the rank-1 prescription with what the next
	// stage needs and without what would fight it.
	doc := base
	// The handover states the drawn position's entrance pupil as a constraint,
	// so the document has to state one: EPD, or an f-number / NA resolved
	// through the paraxial EFL. A document with none of them cannot hand over a
	// pupil, and the campaign's own input is where it belongs.
	epd, epdErr := seedHandoverEPD(&stdinDoc.Input, gc)
	if epdErr != nil {
		errExitf("Error: %v", epdErr)
	}
	seedHandoverConstraints(doc, 0.2, epd)
	seedHandoverMeritGuard(doc)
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

// seedConfirmFields checks the field resolution the optimiser freezes when it
// builds the run's model: every image-height field must be reachable on a
// strict trace at the start geometry. The chief command resolves fields
// leniently, so a lens whose written apertures clip a declared field can pass
// that check and still be unoptimisable (no escape/pso minimum is feasible).
func seedConfirmFields(doc *types.Input, gc *glass.Catalog) error {
	model, err := seedDocumentModel(doc, gc)
	if err != nil {
		return err
	}
	fr, ok := model.(dls.FieldResolutionReporter)
	if !ok {
		return nil
	}
	for _, row := range fr.FieldResolutionDiagnostics() {
		if row.Resolved {
			continue
		}
		return fmt.Errorf("config %q: field %d declares image_height %g mm, which this system cannot form (closest %g mm at %g deg)",
			row.Config, row.FieldIndex, row.Requested, row.Reached, row.AngleDeg)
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
	opt := optimize.NewMultiOptimizer(configs, shared, local, oc.VariableLinks, gc,
		tuning.maxIter, tuning.mu, tuning.tol, tuning.epsilon, tuning.gridMargin,
		tuning.numRays, oc.MuConMax, 2, nil, nil, 0, 0, false, false,
		oc.AdaptiveDamping, oc.RegionActive)
	// The seed handover/selection model is not an optimisation search: keep the
	// physical forward-only trace and no search-only surface-gap penalty.
	opt.SetAllowSurfaceCrossing(false)
	opt.SetExemptReferenceAperture(false)
	opt.SetSurfaceGapOptions(0, 0)
	return opt, nil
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
// file, score, family, pattern and how the start was checked. The chief column
// is "ok" when the document-level confirmation passed, "failed: ..." when it
// did not, and "usable" when it was skipped because the sweep had already
// judged every field of the same lens.
func writeSeedSelectionCSV(path string, starts []types.SeedStart, failures map[int]string, picked []int, unconfirmed map[int]bool) error {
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
			if unconfirmed[picked[i]] {
				status = "usable"
			}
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
func seedHandoverConstraints(input *types.Input, floor, epd float64) {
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
		// free (a brighter tele is welcome), so no tele EPD constraint. The
		// target is the document's own aperture, resolved once by the caller.
		if ci == 0 && !hasEPD {
			list = append(list, types.ConstraintOperand{
				Kind:    types.ConstraintEquality,
				Measure: types.MeasureEntrancePupilDiameter,
				Target:  epd,
				Weight:  1000,
				Active:  true,
			})
		}
		cfg.Constraints = list
	}
}

// seedHandoverMeritGuard appends a field_alive guardrail to every off-axis
// field of every config. The handover's clear apertures are the seed's written
// ones and the merit (spot RMS) has no aperture term, so a DLS free to move the
// curvatures can grow the beam past them and lose the field entirely — the
// validator then rejects every converged point as insufficient field
// throughput. Measured on the 35-70 mm f/2.8 handover: without the guardrail a
// five-minute escape found 100 converged points and no feasible minimum; with
// it the same run found minima. The guardrail is the one
// merit-and-constraints.md documents for exactly this purpose: the target is
// the aliveness threshold and the weight is high enough to bind.
func seedHandoverMeritGuard(input *types.Input) {
	if input == nil {
		return
	}
	const weight = 5000.0
	const threshold = 0.3
	for ci := range input.Configs {
		cfg := &input.Configs[ci]
		if cfg.Merit == nil || len(cfg.Fields) == 0 {
			continue
		}
		guarded := make(map[int]bool)
		for _, term := range cfg.Merit.Terms {
			if term.Kind == optimize.MeritFieldAlive {
				guarded[term.Field] = true
			}
		}
		for _, f := range cfg.Fields {
			if f.ImageHeight == 0 && f.AngleDeg == 0 {
				continue // on-axis; it survives by construction
			}
			if guarded[f.ID] {
				continue
			}
			cfg.Merit.Terms = append(cfg.Merit.Terms, types.MeritTerm{
				Kind:   optimize.MeritFieldAlive,
				Field:  f.ID,
				Target: threshold,
				Weight: weight,
			})
		}
	}
}
