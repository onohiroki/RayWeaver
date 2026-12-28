package main

import (
	"flag"
	"math"
	"os"
	"reflect"
	"sort"

	"github.com/onohiroki/rayweaver/internal/clispec"
	"github.com/onohiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

// runSeedMerge unions the usable-seed records of several campaign documents.
// It is a data operation, not a selection: no clustering, no thresholds, no
// geometry. A sharded campaign runs one sweep per node, and each node keeps its
// own document; merge is how the shards become the single document `seed
// select` reads. Duplicates resolve to the later input, so a resumed or
// appended run that repeats chunks still has one record per (chunk, seed).
func runSeedMerge(data []byte, args []string) {
	fs := flag.NewFlagSet("seed merge", flag.ExitOnError)
	opts := clispec.Bind(clispec.SeedMerge, fs)
	if err := opts.Parse(args); err != nil {
		errExitf("Error: %v", err)
	}
	verbose := opts.Bool("verbose")

	paths := opts.Strings("in")
	if len(paths) == 0 && len(data) == 0 {
		errExitf("Error: seed merge needs --in FILE (or a campaign document on stdin)")
	}
	type source struct {
		name string
		doc  types.Output
	}
	var sources []source
	if len(data) > 0 {
		var doc types.Output
		if err := yaml.Unmarshal(data, &doc); err != nil {
			errExitf("Error: parsing stdin YAML: %v", err)
		}
		sources = append(sources, source{name: "stdin", doc: doc})
	}
	for _, p := range paths {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			errExitf("Error: %s is a directory; --in takes a campaign document (see seed sweep stdout or --out/sweep_result.yaml was never written)", p)
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			errExitf("Error: %v", err)
		}
		var doc types.Output
		if err := yaml.Unmarshal(raw, &doc); err != nil {
			errExitf("Error: %s: %v", p, err)
		}
		sources = append(sources, source{name: p, doc: doc})
	}

	// The documents must describe the same lens and the same variable set: a
	// record is only rebuildable against the document it was drawn from.
	base := sources[0].doc
	if base.SeedSweepResult == nil {
		errExitf("Error: %s is not a campaign document (no seed_sweep_result)", sources[0].name)
	}
	for _, s := range sources[1:] {
		if s.doc.SeedSweepResult == nil {
			errExitf("Error: %s is not a campaign document (no seed_sweep_result)", s.name)
		}
		if !reflect.DeepEqual(seedMergeShape(base.Input), seedMergeShape(s.doc.Input)) {
			errExitf("Error: %s describes a different system or variable set from %s; only documents of one campaign can be merged", s.name, sources[0].name)
		}
	}

	sum := types.SeedSweepResult{ScrambleBase: base.SeedSweepResult.ScrambleBase, OutDir: base.SeedSweepResult.OutDir, Rejected: map[string]int{}}
	byKey := make(map[[2]int]types.SeedRecord)
	best := math.Inf(1)
	for _, s := range sources {
		sr := s.doc.SeedSweepResult
		sum.Chunks += sr.Chunks
		sum.Skipped += sr.Skipped
		sum.Samples += sr.Samples
		sum.Feasible += sr.Feasible
		sum.Families += sr.Families
		sum.Selected += sr.Selected
		sum.Usable += sr.Usable
		for key, n := range sr.Rejected {
			sum.Rejected[key] += n
		}
		if sr.BestScore > 0 && sr.BestScore < best {
			best = sr.BestScore
		}
		for _, r := range s.doc.SeedCandidates {
			byKey[[2]int{r.Chunk, r.SampleIndex}] = r
		}
		if verbose {
			errOut("seed merge: %s: %d records, %d usable", s.name, len(s.doc.SeedCandidates), sr.Usable)
		}
	}
	records := make([]types.SeedRecord, 0, len(byKey))
	for _, r := range byKey {
		records = append(records, r)
	}
	sort.Slice(records, func(i, j int) bool {
		if records[i].Chunk != records[j].Chunk {
			return records[i].Chunk < records[j].Chunk
		}
		return records[i].SampleIndex < records[j].SampleIndex
	})
	sum.Usable = len(records)
	if !math.IsInf(best, 1) {
		sum.BestScore = best
	}

	input := base.Input
	withOutputMetadata(&input, "seed", subcmdArgs())
	if verbose {
		errOut("seed merge: %d records from %d documents (chunks %d, usable %d)", len(records), len(sources), sum.Chunks, sum.Usable)
	}
	// The merged document is in the same streamed form a sweep writes, so the
	// next stage reads one format whether it got one run or several.
	stream := newSeedStream(os.Stdout)
	stream.header(input)
	for _, r := range records {
		stream.record(r)
	}
	stream.complete(sum)
	if stream.err != nil {
		errExitf("Error: writing the merged document: %v", stream.err)
	}
}

// seedMergeShape is the part of a document a record is rebuildable against: the
// prescription, the pupil and the variable set. Run settings (the output
// directory, a shard's first chunk) differ between the documents of one
// campaign by construction and are not compared.
type seedMergeShapeValue struct {
	configs     []types.Config
	chief       *types.ChiefInput
	cam         *types.CamConfig
	glass       *types.GlassCatalog
	shared      []types.SharedVariable
	local       []types.LocalVariableDef
	links       []types.VariableLink
	constraints []types.ConstraintOperand
}

func seedMergeShape(in types.Input) seedMergeShapeValue {
	v := seedMergeShapeValue{configs: in.Configs, chief: in.Chief, cam: in.Cam, glass: in.GlassCatalog}
	if in.Optimization != nil {
		v.shared = in.Optimization.SharedVariables
		v.local = in.Optimization.LocalVariables
		v.links = in.Optimization.VariableLinks
		v.constraints = in.Optimization.Constraints
	}
	return v
}
