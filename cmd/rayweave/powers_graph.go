package main

import (
	"fmt"
	"sort"
	"strings"

	"github.com/onohiroki/rayweaver/internal/graph"
	"github.com/onohiroki/rayweaver/internal/types"
)

// extractElementPowerSeries pulls element-power fingerprints from the
// document: escape/pso global_result minima first, then seed_result candidates
// and seed campaign records. Unlike the other graph kinds it never computes
// data: the input must already carry element_powers.
func extractElementPowerSeries(output types.Output, configID string, limit int) ([]graph.PowerSeries, string, error) {
	var series []graph.PowerSeries
	source := ""
	switch {
	case output.GlobalResult != nil:
		entries := append([]types.GlobalMinimum(nil), effectiveGlobalMinima(output.GlobalResult)...)
		sort.SliceStable(entries, func(i, j int) bool { return entries[i].Merit < entries[j].Merit })
		pick := func(features []types.ConfigFeatures) []float64 {
			if configID != "" {
				for _, f := range features {
					if f.ID == configID && len(f.ElementPowers) > 0 {
						return f.ElementPowers
					}
				}
				return nil
			}
			for _, f := range features {
				if len(f.ElementPowers) > 0 {
					return f.ElementPowers
				}
			}
			return nil
		}
		for _, m := range entries {
			powers := pick(m.Features)
			if len(powers) == 0 {
				continue
			}
			series = append(series, graph.PowerSeries{
				Label: fmt.Sprintf("min %d", len(series)), Merit: m.Merit, Powers: powers,
			})
		}
		source = "escape / PSO minima by merit"
	case output.SeedResult != nil:
		type cand struct {
			score  float64
			powers []float64
		}
		var cs []cand
		for _, c := range output.SeedResult.Candidates {
			if len(c.ElementPowers) == 0 {
				continue
			}
			cs = append(cs, cand{score: c.Score, powers: c.ElementPowers})
		}
		sort.SliceStable(cs, func(i, j int) bool { return cs[i].score < cs[j].score })
		for _, c := range cs {
			series = append(series, graph.PowerSeries{
				Label: fmt.Sprintf("seed %d", len(series)), Merit: c.score, Powers: c.powers,
			})
		}
		source = "seed candidates by score"
	case len(output.SeedCandidates) > 0:
		type cand struct {
			score  float64
			powers []float64
		}
		var cs []cand
		for _, r := range output.SeedCandidates {
			if len(r.Powers) == 0 {
				continue
			}
			cs = append(cs, cand{score: r.Score, powers: r.Powers})
		}
		sort.SliceStable(cs, func(i, j int) bool { return cs[i].score < cs[j].score })
		for _, c := range cs {
			series = append(series, graph.PowerSeries{
				Label: fmt.Sprintf("seed %d", len(series)), Merit: c.score, Powers: c.powers,
			})
		}
		source = "seed sweep candidates by score"
	}
	if len(series) == 0 {
		return nil, "", fmt.Errorf("input has no element_powers data (need global_result.minima[].features[].element_powers, seed_result.candidates[].element_powers, or seed_candidates[].powers)")
	}
	if limit > 0 && len(series) > limit {
		source += fmt.Sprintf(" | top %d of %d", limit, len(series))
		series = series[:limit]
	}
	return series, strings.TrimSpace(source), nil
}
