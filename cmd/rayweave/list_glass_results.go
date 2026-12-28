package main

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/onohiroki/rayweaver/internal/types"
)

// printGlassResultText renders the glass campaign sections a document carries,
// in the same order the document stores them.
func printGlassResultText(output types.Output) {
	if output.GlassSweepResult != nil {
		writeGlassSweepReport(os.Stdout, output.GlassSweepResult)
	}
	if output.GlassRankResult != nil {
		printGlassRankText(output.GlassRankResult)
	}
	if output.GlassAssign != nil {
		printGlassAssignText(output.GlassAssign)
	}
	if output.GlassSelection != nil {
		printGlassSelectionText(output.GlassSelection)
	}
}

// printGlassResultCSV writes the glass campaign sections as blank-line
// separated csv blocks.
func printGlassResultCSV(output types.Output) {
	if r := output.GlassSweepResult; r != nil {
		printCSVBlock("Glass sweep", []string{"key", "value"}, [][]string{
			{"sampled", strconv.Itoa(r.Sampled)},
			{"prefiltered", strconv.Itoa(r.Prefiltered)},
			{"evaluated", strconv.Itoa(r.Evaluated)},
			{"feasible", strconv.Itoa(r.Feasible)},
			{"kept", strconv.Itoa(r.Kept)},
			{"best_index", strconv.Itoa(r.BestIndex)},
			{"combinations", strconv.Itoa(r.Combinations)},
			{"chunks", strconv.Itoa(r.Chunks)},
			{"skipped", strconv.Itoa(r.Skipped)},
			{"out_dir", r.OutDir},
		})
		if len(r.Candidates) > 0 {
			rows := make([][]string, 0, len(r.Candidates))
			for _, c := range r.Candidates {
				rows = append(rows, []string{
					strconv.Itoa(c.Index), seedNumber(c.Score), seedNumber(c.MaxSpotRMS),
					seedNumber(c.FocalLength), seedNumber(c.EFLBefore), seedNumber(c.EFLError),
					seedNumber(c.LayoutChange), seedNumber(c.AxialColor), seedNumber(c.LateralColor),
					seedNumber(c.ColorMetric), glassComboCSV(c.Glasses), c.File,
				})
			}
			printCSVBlock("Glass sweep candidates",
				[]string{"index", "score", "max_rms", "focal_length", "efl_before", "efl_error",
					"layout_change", "axial_color", "lateral_color", "color_metric", "glasses", "file"}, rows)
		}
	}
	if r := output.GlassRankResult; r != nil && r.MeritCost != nil {
		m := r.MeritCost
		printCSVBlock("Glass rank", []string{"key", "value"}, [][]string{
			{"before_merit", seedNumber(m.BeforeMerit)},
			{"after_merit", seedNumber(m.AfterMerit)},
			{"cost", seedNumber(m.Cost)},
			{"cost_pct", seedNumber(m.CostPct)},
		})
		rows := make([][]string, 0, len(m.Pairs))
		for _, p := range m.Pairs {
			rows = append(rows, []string{
				strconv.Itoa(p.SurfaceID), p.Name, seedNumber(p.FromND), seedNumber(p.FromVD),
				seedNumber(p.ToND), seedNumber(p.ToVD), seedNumber(p.Distance),
			})
		}
		printCSVBlock("Glass rank pairs",
			[]string{"surface", "glass", "from_nd", "from_vd", "to_nd", "to_vd", "distance"}, rows)
	}
	if r := output.GlassAssign; r != nil {
		rows := make([][]string, 0, len(r.Applied))
		for _, a := range r.Applied {
			rows = append(rows, []string{a.Slot, strconv.Itoa(a.Surface), a.Glass})
		}
		printCSVBlock("Glass assignments", []string{"slot", "surface", "glass"}, rows)
		if len(r.ModelSlots) > 0 {
			rows := make([][]string, 0, len(r.ModelSlots))
			for _, slot := range r.ModelSlots {
				rows = append(rows, []string{slot})
			}
			printCSVBlock("Glass model slots", []string{"slot"}, rows)
		}
	}
	if r := output.GlassSelection; r != nil {
		rows := make([][]string, 0, len(r.Selected))
		for _, s := range r.Selected {
			primary := ""
			if s.Primary {
				primary = "yes"
			}
			rows = append(rows, []string{
				strconv.Itoa(s.Rank), strconv.Itoa(s.Index), seedNumber(s.Score),
				primary, glassComboCSV(s.Glasses), s.File,
			})
		}
		printCSVBlock("Glass selection",
			[]string{"rank", "index", "score", "primary", "glasses", "file"}, rows)
	}
}

func printGlassRankText(r *types.GlassRankResult) {
	if r == nil || r.MeritCost == nil {
		return
	}
	m := r.MeritCost
	fmt.Printf("Glass rank (before %.6e, after %.6e, cost %.6e, %.3f%%):\n",
		m.BeforeMerit, m.AfterMerit, m.Cost, m.CostPct)
	if len(m.Pairs) == 0 {
		return
	}
	cols := []tableColumn{
		{header: "surface", right: true},
		{header: "glass"},
		{header: "from nd", right: true},
		{header: "from vd", right: true},
		{header: "to nd", right: true},
		{header: "to vd", right: true},
		{header: "distance", right: true},
	}
	for _, p := range m.Pairs {
		cols[0].cells = append(cols[0].cells, strconv.Itoa(p.SurfaceID))
		cols[1].cells = append(cols[1].cells, p.Name)
		cols[2].cells = append(cols[2].cells, seedNumber(p.FromND))
		cols[3].cells = append(cols[3].cells, seedNumber(p.FromVD))
		cols[4].cells = append(cols[4].cells, seedNumber(p.ToND))
		cols[5].cells = append(cols[5].cells, seedNumber(p.ToVD))
		cols[6].cells = append(cols[6].cells, seedNumber(p.Distance))
	}
	fmt.Print(renderTable(cols))
}

// printGlassAssignText renders the explicit assignments `glass assign`
// applied and the slots it deliberately left as model glass.
func printGlassAssignText(r *types.GlassAssignResult) {
	fmt.Printf("Glass assignment (%s applied, %s model):\n",
		formatCount(len(r.Applied)), formatCount(len(r.ModelSlots)))
	if len(r.Applied) > 0 {
		cols := []tableColumn{
			{header: "slot"},
			{header: "surface", right: true},
			{header: "glass"},
		}
		for _, a := range r.Applied {
			cols[0].cells = append(cols[0].cells, a.Slot)
			cols[1].cells = append(cols[1].cells, strconv.Itoa(a.Surface))
			cols[2].cells = append(cols[2].cells, a.Glass)
		}
		fmt.Print(renderTable(cols))
	}
	if len(r.ModelSlots) > 0 {
		fmt.Printf("  model slots: %s\n", strings.Join(r.ModelSlots, ", "))
	}
}

func printGlassSelectionText(r *types.GlassSelectionResult) {
	fmt.Printf("Glass selection (%s selected, primary %d):\n", formatCount(len(r.Selected)), r.PrimaryIndex)
	if len(r.Selected) == 0 {
		return
	}
	cols := []tableColumn{
		{header: "rank", right: true},
		{header: "index", right: true},
		{header: "score", right: true},
		{header: "primary", right: true},
		{header: "file"},
	}
	for _, s := range r.Selected {
		primary := "-"
		if s.Primary {
			primary = "yes"
		}
		cols[0].cells = append(cols[0].cells, strconv.Itoa(s.Rank))
		cols[1].cells = append(cols[1].cells, strconv.Itoa(s.Index))
		cols[2].cells = append(cols[2].cells, seedNumber(s.Score))
		cols[3].cells = append(cols[3].cells, primary)
		cols[4].cells = append(cols[4].cells, seedFileLabel(s.File))
	}
	fmt.Print(renderTable(cols))
	for _, s := range r.Selected {
		fmt.Printf("       %s\n", glassComboText(s.Glasses))
	}
}

// printSeedCSV writes the same sections as blank-line-separated blocks: a

func glassComboCSV(glasses map[string]string) string {
	slots := make([]string, 0, len(glasses))
	for slot := range glasses {
		slots = append(slots, slot)
	}
	sort.Slice(slots, func(i, j int) bool {
		ai, aok := glassSlotNumber(slots[i])
		bi, bok := glassSlotNumber(slots[j])
		if aok && bok && ai != bi {
			return ai < bi
		}
		return slots[i] < slots[j]
	})
	parts := make([]string, 0, len(slots))
	for _, slot := range slots {
		parts = append(parts, slot+"="+glasses[slot])
	}
	return strings.Join(parts, ";")
}
