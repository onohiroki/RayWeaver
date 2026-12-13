package main

import (
	"flag"
	"fmt"
	"os"
	"reflect"
	"sort"

	"gopkg.in/yaml.v3"

	"github.com/hiroki/rayweaver/internal/clispec"
	"github.com/hiroki/rayweaver/internal/types"
)

// seedGlassSource is one sweep result document, either stdin or an --in file.
type seedGlassSource struct {
	name string
	doc  types.Output
}

// runSeedGlassMerge unions the kept combinations of several glass-sweep
// documents (shards, resumed campaigns, or overlapping runs) into one result.
func runSeedGlassMerge(data []byte, args []string) {
	fs := flag.NewFlagSet("seed glass merge", flag.ExitOnError)
	opts := clispec.Bind(clispec.SeedGlassMerge, fs)
	if err := opts.Parse(args); err != nil {
		errExitf("Error: %v", err)
	}
	if err := validateSeedKeys(data); err != nil {
		errExitf("Error: %v", err)
	}
	sources := readSeedGlassSources(data, opts.Strings("in"))
	if len(sources) == 0 {
		errExitf("Error: seed glass merge needs --in FILE (or a sweep result on stdin)")
	}
	out, err := mergeSeedGlassDocuments(sources, opts.Bool("verbose"))
	if err != nil {
		errExitf("Error: %v", err)
	}
	withOutputMetadata(&out.Input, "seed", subcmdArgs())
	b, err := yaml.Marshal(out)
	if err != nil {
		errExitf("Error: marshal: %v", err)
	}
	fmt.Print(string(b))
}

// readSeedGlassSources parses the piped document (when present) and every --in
// file. A file is validated with the same seed-key rules as stdin, so an old
// document fails with the migration message instead of silently losing a key.
func readSeedGlassSources(data []byte, paths []string) []seedGlassSource {
	var sources []seedGlassSource
	if len(data) > 0 {
		var doc types.Output
		if err := yaml.Unmarshal(data, &doc); err != nil {
			errExitf("Error: parsing stdin YAML: %v", err)
		}
		sources = append(sources, seedGlassSource{name: "stdin", doc: doc})
	}
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			errExitf("Error: %v", err)
		}
		if err := validateSeedKeys(raw); err != nil {
			errExitf("Error: %s: %v", path, err)
		}
		var doc types.Output
		if err := yaml.Unmarshal(raw, &doc); err != nil {
			errExitf("Error: %s: %v", path, err)
		}
		sources = append(sources, seedGlassSource{name: path, doc: doc})
	}
	return sources
}

// seedGlassMergeShape is the part of a document the candidates are tied to:
// the prescription, pupil and the rank slots. Campaign settings (chunk ranges,
// out_dir, shard index) differ between shards and are not compared.
type seedGlassMergeShape struct {
	Configs []types.Config
	Chief   *types.ChiefInput
	Cam     *types.CamConfig
	Glass   *types.GlassCatalog
	Slots   []types.SeedGlassSlot
}

func seedGlassShapeOf(in types.Input) seedGlassMergeShape {
	shape := seedGlassMergeShape{
		Configs: in.Configs,
		Chief:   in.Chief,
		Cam:     in.Cam,
		Glass:   in.GlassCatalog,
	}
	if in.Optimization != nil && in.Optimization.Seed != nil && in.Optimization.Seed.Glass != nil {
		shape.Slots = in.Optimization.Seed.Glass.Candidates
	}
	return shape
}

// mergeSeedGlassDocuments unions the candidates, sums the campaign counts and
// re-ranks by score. Duplicate combination indices keep the better score; a
// duplicate with different glasses is an error (the same index must name the
// same combination).
func mergeSeedGlassDocuments(sources []seedGlassSource, verbose bool) (types.Output, error) {
	if len(sources) == 0 {
		return types.Output{}, fmt.Errorf("no input documents")
	}
	base := sources[0]
	if base.doc.SeedGlassResult == nil {
		return types.Output{}, fmt.Errorf("%s is not a glass sweep result (no seed_glass_result)", base.name)
	}
	shape := seedGlassShapeOf(base.doc.Input)
	adjust, refocus := seedGlassPolicy(base.doc.SeedGlassResult)

	sum := types.SeedGlassResult{
		Combinations: base.doc.SeedGlassResult.Combinations,
		AdjustEFL:    boolPtr(adjust),
		Refocus:      boolPtr(refocus),
		Wavelengths:  append([]types.WavelengthSample(nil), base.doc.SeedGlassResult.Wavelengths...),
	}
	outDir := base.doc.SeedGlassResult.OutDir
	byIndex := map[int]types.SeedGlassCandidate{}
	duplicates := 0

	for i, src := range sources {
		r := src.doc.SeedGlassResult
		if r == nil {
			return types.Output{}, fmt.Errorf("%s is not a glass sweep result (no seed_glass_result)", src.name)
		}
		if i > 0 {
			if !reflect.DeepEqual(shape, seedGlassShapeOf(src.doc.Input)) {
				return types.Output{}, fmt.Errorf("%s describes a different system or rank slots from %s; only documents of one glass sweep can be merged", src.name, base.name)
			}
			if !sameSeedGlassWavelengths(sum.Wavelengths, r.Wavelengths) {
				return types.Output{}, fmt.Errorf("%s uses different wavelengths from %s", src.name, base.name)
			}
			a, rf := seedGlassPolicy(r)
			if a != adjust || rf != refocus {
				return types.Output{}, fmt.Errorf("%s uses a different adjust_efl/refocus policy from %s", src.name, base.name)
			}
		}
		sum.Sampled += r.Sampled
		sum.Prefiltered += r.Prefiltered
		sum.Evaluated += r.Evaluated
		sum.Feasible += r.Feasible
		sum.Chunks += r.Chunks
		sum.Skipped += r.Skipped
		if r.Combinations > sum.Combinations {
			sum.Combinations = r.Combinations
		}
		if outDir != r.OutDir {
			outDir = ""
		}
		for _, cand := range r.Candidates {
			prev, ok := byIndex[cand.Index]
			if !ok {
				byIndex[cand.Index] = cand
				continue
			}
			duplicates++
			if !reflect.DeepEqual(prev.Glasses, cand.Glasses) {
				return types.Output{}, fmt.Errorf("combination index %d has different glasses in %s and %s", cand.Index, base.name, src.name)
			}
			if cand.Score < prev.Score {
				byIndex[cand.Index] = cand
			}
		}
		if verbose {
			errOut("seed glass merge: %s: %d candidates", src.name, len(r.Candidates))
		}
	}

	merged := make([]types.SeedGlassCandidate, 0, len(byIndex))
	for _, cand := range byIndex {
		merged = append(merged, cand)
	}
	sort.Slice(merged, func(i, j int) bool {
		if merged[i].Score != merged[j].Score {
			return merged[i].Score < merged[j].Score
		}
		return merged[i].Index < merged[j].Index
	})
	sum.Kept = len(merged)
	sum.OutDir = outDir
	sum.Candidates = merged
	if len(merged) > 0 {
		sum.BestIndex = merged[0].Index
	}

	out := base.doc
	out.SeedGlassResult = &sum
	out.SeedGlassSelection = nil
	if verbose {
		errOut("seed glass merge: %d documents, %d candidates (%d duplicates)", len(sources), len(merged), duplicates)
	}
	return out, nil
}

func seedGlassPolicy(r *types.SeedGlassResult) (adjust, refocus bool) {
	adjust, refocus = true, false
	if r.AdjustEFL != nil {
		adjust = *r.AdjustEFL
	}
	if r.Refocus != nil {
		refocus = *r.Refocus
	}
	return adjust, refocus
}

func boolPtr(v bool) *bool { return &v }
