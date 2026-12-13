package main

import (
	"flag"
	"fmt"

	"gopkg.in/yaml.v3"

	"github.com/hiroki/rayweaver/internal/clispec"
	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/types"
)

// runSeedGlassSelect turns selected combinations of a sweep result into lens
// documents. It reuses the sweep's save path, so the material replacement, the
// EFL repair and the nd/vd variable removal are identical to --save.
func runSeedGlassSelect(data []byte, args []string) {
	fs := flag.NewFlagSet("seed glass select", flag.ExitOnError)
	opts := clispec.Bind(clispec.SeedGlassSelect, fs)
	if err := opts.Parse(args); err != nil {
		errExitf("Error: %v", err)
	}
	if err := validateSeedKeys(data); err != nil {
		errExitf("Error: %v", err)
	}

	out := parseYAML[types.Output](data)
	res := out.SeedGlassResult
	if res == nil || len(res.Candidates) == 0 {
		errExitf("Error: seed_glass_result.candidates is required (run 'rayweave seed glass sweep' first)")
	}
	input := out.Input
	if input.Optimization == nil || input.Optimization.Seed == nil || input.Optimization.Seed.Glass == nil ||
		len(input.Optimization.Seed.Glass.Candidates) == 0 {
		errExitf("Error: optimization.seed.glass.candidates is required in the same document")
	}
	sc := *input.Optimization.Seed
	slots := sc.Glass.Candidates

	savePrefix := opts.String("save")
	if savePrefix == "" {
		errExitf("Error: --save PREFIX is required")
	}
	indices := opts.Ints("index")
	top := opts.Int("top")
	if top < 0 {
		errExitf("Error: --top must not be negative (got %d)", top)
	}
	if len(indices) > 0 && top > 0 {
		errExitf("Error: use either --index or --top, not both")
	}
	if len(indices) == 0 && top <= 0 {
		errExitf("Error: select combinations with --index N (repeatable) or --top N")
	}
	chosen, err := chooseSeedGlassCandidates(res.Candidates, indices, top)
	if err != nil {
		errExitf("Error: %v", err)
	}

	gc, _ := openGlass(&input, opts.String("glass-dir"), opts.Strings("glass-file")...)
	if gc == nil {
		gc = glass.NewCatalog()
	}
	wls := seedGlassWavelengths(input, sc)
	base, err := buildSeedGlassContext(input, sc, gc, wls)
	if err != nil {
		errExitf("Error: %v", err)
	}
	// The sweep records the policy; a result written before the fields existed
	// is treated as the sweep default (EFL repair on, refocus off).
	adj := seedGlassAdjust{adjust: true, refocus: false}
	if res.AdjustEFL != nil {
		adj.adjust = *res.AdjustEFL
	}
	if res.Refocus != nil {
		adj.refocus = *res.Refocus
	}

	selected := make([]types.SeedGlassSelected, 0, len(chosen))
	for _, cand := range chosen {
		combo, err := seedGlassComboForCandidate(slots, cand)
		if err != nil {
			errExitf("Error: %v", err)
		}
		path, err := saveSeedGlassLens("", savePrefix, cand.Index, input, base, gc, slots, combo, wls, adj)
		if err != nil {
			errExitf("Error: save combination %d: %v", cand.Index, err)
		}
		selected = append(selected, types.SeedGlassSelected{
			Index:   cand.Index,
			Score:   cand.Score,
			Glasses: cand.Glasses,
			File:    path,
		})
	}

	out.SeedGlassSelection = &types.SeedGlassSelectionResult{Selected: selected}
	withOutputMetadata(&out.Input, "seed", subcmdArgs())
	b, err := yaml.Marshal(out)
	if err != nil {
		errExitf("Error: marshal: %v", err)
	}
	fmt.Print(string(b))
}

// chooseSeedGlassCandidates resolves --index/--top against the sweep's kept
// list. --index keeps the requested order; --top follows the score order.
func chooseSeedGlassCandidates(cands []types.SeedGlassCandidate, indices []int, top int) ([]types.SeedGlassCandidate, error) {
	if top > 0 {
		if top > len(cands) {
			top = len(cands)
		}
		return append([]types.SeedGlassCandidate(nil), cands[:top]...), nil
	}
	byIndex := make(map[int]types.SeedGlassCandidate, len(cands))
	for _, c := range cands {
		byIndex[c.Index] = c
	}
	seen := map[int]bool{}
	out := make([]types.SeedGlassCandidate, 0, len(indices))
	for _, idx := range indices {
		if seen[idx] {
			continue
		}
		c, ok := byIndex[idx]
		if !ok {
			return nil, fmt.Errorf("index %d is not in seed_glass_result.candidates (kept %d)", idx, len(cands))
		}
		seen[idx] = true
		out = append(out, c)
	}
	return out, nil
}

// seedGlassComboForCandidate orders a candidate's glasses by the slot list the
// sweep used, so the save path applies the same surfaces.
func seedGlassComboForCandidate(slots []types.SeedGlassSlot, cand types.SeedGlassCandidate) ([]string, error) {
	combo := make([]string, len(slots))
	for i, slot := range slots {
		g, ok := cand.Glasses[slot.Slot]
		if !ok || g == "" {
			return nil, fmt.Errorf("combination %d has no glass for slot %s", cand.Index, slot.Slot)
		}
		combo[i] = g
	}
	return combo, nil
}
