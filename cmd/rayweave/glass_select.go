package main

import (
	"flag"
	"fmt"
	"sort"

	"gopkg.in/yaml.v3"

	"github.com/onohiroki/rayweaver/internal/clispec"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/types"
)

// glassChoice is one selected combination and its 1-based rank in
// glass_sweep_result.candidates (the score order).
type glassChoice struct {
	Rank int
	Cand types.GlassCandidate
}

// runGlassSelect applies one selected combination to the stdout document
// and optionally saves the primary and a top-N batch. The applied lens is built
// through the same path as sweep --save, so the material swap, EFL repair,
// refocus policy and nd/vd removal match.
func runGlassSelect(data []byte, args []string) {
	fs := flag.NewFlagSet("glass select", flag.ExitOnError)
	opts := clispec.Bind(clispec.GlassSelect, fs)
	if err := opts.Parse(args); err != nil {
		errExitf("Error: %v", err)
	}
	if err := validateOptimizationKeys(data); err != nil {
		errExitf("Error: %v", err)
	}

	sources := readGlassSources(data, opts.Strings("in"))
	if len(sources) == 0 {
		errExitf("Error: glass select needs a sweep result (stdin or --in FILE)")
	}
	var out types.Output
	if len(sources) == 1 {
		out = sources[0].doc
	} else {
		var err error
		out, err = mergeGlassDocuments(sources, opts.Bool("verbose"))
		if err != nil {
			errExitf("Error: %v", err)
		}
	}
	res := out.GlassSweepResult
	if res == nil || len(res.Candidates) == 0 {
		errExitf("Error: glass_sweep_result.candidates is required (run 'rayweave glass sweep' first)")
	}
	input := out.Input
	if input.Optimization == nil || input.Optimization.Glass == nil ||
		len(input.Optimization.Glass.Candidates) == 0 {
		errExitf("Error: optimization.glass.candidates is required in the same document")
	}
	slots := input.Optimization.Glass.Candidates

	savePrefix := opts.String("save")
	saveTop := opts.Int("save-top")
	if saveTop < 0 {
		errExitf("Error: --save-top must not be negative (got %d)", saveTop)
	}
	if saveTop > 0 && savePrefix == "" {
		errExitf("Error: --save-top N needs --save PREFIX")
	}

	primary, choices, err := chooseGlassSelection(
		res.Candidates, opts.Int("rank"), opts.Set("rank"), opts.Int("index"), opts.Set("index"), saveTop)
	if err != nil {
		errExitf("Error: %v", err)
	}

	gc, _ := openGlass(&input, opts.String("glass-dir"), opts.Strings("glass-file")...)
	if gc == nil {
		gc = glass.NewCatalog()
	}
	if err := validateGlassCatalogData(input, gc); err != nil {
		errExitf("Error: %v", err)
	}
	wls := glassWavelengths(input, input.Optimization.Glass)
	base, err := buildGlassContext(input, gc)
	if err != nil {
		errExitf("Error: %v", err)
	}
	// The sweep records the policy; a result written before the fields existed
	// is treated as the sweep default (EFL repair on, refocus off).
	adj := glassAdjust{adjust: true, refocus: false}
	if res.AdjustEFL != nil {
		adj.adjust = *res.AdjustEFL
	}
	if res.Refocus != nil {
		adj.refocus = *res.Refocus
	}

	selected := make([]types.GlassSelected, 0, len(choices))
	for _, choice := range choices {
		entry := types.GlassSelected{
			Rank:    choice.Rank,
			Index:   choice.Cand.Index,
			Score:   choice.Cand.Score,
			Primary: choice.Cand.Index == primary.Index,
			Glasses: choice.Cand.Glasses,
		}
		if savePrefix != "" {
			combo, err := glassComboForCandidate(slots, choice.Cand)
			if err != nil {
				errExitf("Error: %v", err)
			}
			path, err := saveGlassLens("", savePrefix, choice.Cand.Index, input, base, gc, slots, combo, wls, adj)
			if err != nil {
				errExitf("Error: save combination %d: %v", choice.Cand.Index, err)
			}
			entry.File = path
		}
		selected = append(selected, entry)
	}

	// The stdout document is the primary combination applied to the lens; the
	// sweep result and the selection list stay beside it as provenance.
	primaryCombo, err := glassComboForCandidate(slots, primary)
	if err != nil {
		errExitf("Error: %v", err)
	}
	lens, err := buildGlassLens(input, base, gc, slots, primaryCombo, wls, adj)
	if err != nil {
		errExitf("Error: applying combination %d: %v", primary.Index, err)
	}
	out.Input = lens
	out.GlassSelection = &types.GlassSelectionResult{
		PrimaryIndex: primary.Index,
		Selected:     selected,
	}
	b, err := yaml.Marshal(out)
	if err != nil {
		errExitf("Error: marshal: %v", err)
	}
	fmt.Print(string(b))
}

// chooseGlassSelection resolves --rank/--index (the primary) and
// --save-top (the batch). The primary is always part of the returned choices,
// even when its rank is outside the top N. With no selector the primary is
// rank 1 (best).
func chooseGlassSelection(cands []types.GlassCandidate, rank int, rankSet bool, index int, indexSet bool, top int) (types.GlassCandidate, []glassChoice, error) {
	if len(cands) == 0 {
		return types.GlassCandidate{}, nil, fmt.Errorf("glass_sweep_result.candidates is empty")
	}
	if rankSet && indexSet {
		return types.GlassCandidate{}, nil, fmt.Errorf("use either --rank or --index, not both")
	}
	if top < 0 {
		return types.GlassCandidate{}, nil, fmt.Errorf("--save-top must not be negative")
	}
	primaryPos := 0
	switch {
	case indexSet:
		primaryPos = -1
		for i := range cands {
			if cands[i].Index == index {
				primaryPos = i
				break
			}
		}
		if primaryPos < 0 {
			return types.GlassCandidate{}, nil, fmt.Errorf("index %d is not in glass_sweep_result.candidates (kept %d)", index, len(cands))
		}
	case rankSet:
		if rank < 1 || rank > len(cands) {
			return types.GlassCandidate{}, nil, fmt.Errorf("--rank %d is outside 1..%d (the sweep kept %d combinations)", rank, len(cands), len(cands))
		}
		primaryPos = rank - 1
	}

	seen := map[int]bool{}
	choices := make([]glassChoice, 0, max(top, 1)+1)
	add := func(pos int) {
		if pos < 0 || pos >= len(cands) || seen[pos] {
			return
		}
		seen[pos] = true
		choices = append(choices, glassChoice{Rank: pos + 1, Cand: cands[pos]})
	}
	n := top
	if n > len(cands) {
		n = len(cands)
	}
	for i := 0; i < n; i++ {
		add(i)
	}
	add(primaryPos)
	sort.Slice(choices, func(i, j int) bool { return choices[i].Rank < choices[j].Rank })
	return cands[primaryPos], choices, nil
}

// glassComboForCandidate orders a candidate's glasses by the slot list the
// sweep used, so the save path applies the same surfaces.
func glassComboForCandidate(slots []types.GlassSlot, cand types.GlassCandidate) ([]string, error) {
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
