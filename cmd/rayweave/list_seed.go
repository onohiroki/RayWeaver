package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/hiroki/rayweaver/internal/types"
)

// seedListOutput is the structured (yaml) shape of `list seed`. JSON is built
// from the same values through yamlValue, because the seed result types carry
// yaml tags only and mirroring their nested shape would duplicate dozens of
// structs.
type seedListOutput struct {
	SeedResult          *types.SeedResult               `yaml:"seed_result,omitempty"`
	SeedSweepResult     *types.SeedSweepResult          `yaml:"seed_sweep_result,omitempty"`
	SeedSelection       *types.SeedSelectionResult      `yaml:"seed_selection_result,omitempty"`
	SeedGlassResult     *types.SeedGlassResult          `yaml:"seed_glass_result,omitempty"`
	SeedGlassRankResult *types.SeedGlassRankResult      `yaml:"seed_glass_rank_result,omitempty"`
	SeedGlassAssign     *types.SeedGlassAssignResult    `yaml:"seed_glass_assign_result,omitempty"`
	SeedGlassSelection  *types.SeedGlassSelectionResult `yaml:"seed_glass_selection_result,omitempty"`
}

// listSeed renders the seed result sections a pipeline document carries. A
// document with none prints an empty section, so the target is always valid in
// a pipeline (`seed run | list seed`).
func listSeed(output types.Output, format string) {
	out := seedListOutput{
		SeedResult:          output.SeedResult,
		SeedSweepResult:     output.SeedSweepResult,
		SeedSelection:       output.SeedSelection,
		SeedGlassResult:     output.SeedGlassResult,
		SeedGlassRankResult: output.SeedGlassRankResult,
		SeedGlassAssign:     output.SeedGlassAssign,
		SeedGlassSelection:  output.SeedGlassSelection,
	}
	switch format {
	case "yaml", "json":
		emitSeedListOutput(format, out)
	case "csv":
		printSeedCSV(out, output.SeedCandidates)
	default:
		printSeedText(out, output.SeedCandidates)
	}
}

// emitSeedListOutput writes the structured form. YAML keeps the native field
// order and omitempty rules; JSON converts the YAML representation so the
// nested types do not need a second set of tags.
func emitSeedListOutput(format string, out seedListOutput) {
	if format == "yaml" {
		data, err := yaml.Marshal(out)
		if err != nil {
			errExitf("Error marshaling list output: %v", err)
		}
		os.Stdout.Write(data)
		return
	}
	doc := map[string]any{}
	if out.SeedResult != nil {
		doc["seed_result"] = yamlValue(out.SeedResult)
	}
	if out.SeedSweepResult != nil {
		doc["seed_sweep_result"] = yamlValue(out.SeedSweepResult)
	}
	if out.SeedSelection != nil {
		doc["seed_selection_result"] = yamlValue(out.SeedSelection)
	}
	if out.SeedGlassResult != nil {
		doc["seed_glass_result"] = yamlValue(out.SeedGlassResult)
	}
	if out.SeedGlassRankResult != nil {
		doc["seed_glass_rank_result"] = yamlValue(out.SeedGlassRankResult)
	}
	if out.SeedGlassAssign != nil {
		doc["seed_glass_assign_result"] = yamlValue(out.SeedGlassAssign)
	}
	if out.SeedGlassSelection != nil {
		doc["seed_glass_selection_result"] = yamlValue(out.SeedGlassSelection)
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		errExitf("Error marshaling list output: %v", err)
	}
	os.Stdout.Write(append(data, '\n'))
}

// yamlValue converts a yaml-tagged value into the generic shape JSON can
// marshal: mappings use the yaml key names, sequences stay arrays and scalars
// become their Go types.
func yamlValue(v any) any {
	data, err := yaml.Marshal(v)
	if err != nil {
		return nil
	}
	var node yaml.Node
	if err := yaml.Unmarshal(data, &node); err != nil || len(node.Content) == 0 {
		return nil
	}
	return yamlNodeValue(node.Content[0])
}

func yamlNodeValue(n *yaml.Node) any {
	switch n.Kind {
	case yaml.DocumentNode:
		if len(n.Content) == 0 {
			return nil
		}
		return yamlNodeValue(n.Content[0])
	case yaml.MappingNode:
		m := make(map[string]any, len(n.Content)/2)
		for i := 0; i+1 < len(n.Content); i += 2 {
			m[n.Content[i].Value] = yamlNodeValue(n.Content[i+1])
		}
		return m
	case yaml.SequenceNode:
		seq := make([]any, 0, len(n.Content))
		for _, c := range n.Content {
			seq = append(seq, yamlNodeValue(c))
		}
		return seq
	case yaml.AliasNode:
		return yamlNodeValue(n.Alias)
	}
	return yamlScalar(n)
}

func yamlScalar(n *yaml.Node) any {
	switch n.Tag {
	case "!!null":
		return nil
	case "!!bool":
		return n.Value == "true"
	case "!!int":
		if v, err := strconv.ParseInt(n.Value, 0, 64); err == nil {
			return v
		}
	case "!!float":
		if v, err := strconv.ParseFloat(n.Value, 64); err == nil {
			return v
		}
	}
	return n.Value
}

// printSeedText writes the compact form: one summary line per section, then
// only the columns a reader needs to judge the run.
func printSeedText(out seedListOutput, records []types.SeedRecord) {
	if out.SeedResult == nil && out.SeedSweepResult == nil && out.SeedSelection == nil &&
		out.SeedGlassResult == nil && out.SeedGlassRankResult == nil && out.SeedGlassAssign == nil &&
		out.SeedGlassSelection == nil {
		fmt.Println("Seed results: (none)")
		return
	}
	if out.SeedResult != nil {
		printSeedResultText(out.SeedResult)
	}
	if out.SeedSweepResult != nil {
		printSeedSweepText(out.SeedSweepResult, records)
	}
	if out.SeedSelection != nil {
		printSeedSelectionText(out.SeedSelection)
	}
	if out.SeedGlassResult != nil {
		writeSeedGlassSweepReport(os.Stdout, out.SeedGlassResult)
	}
	if out.SeedGlassRankResult != nil {
		printSeedGlassRankText(out.SeedGlassRankResult)
	}
	if out.SeedGlassAssign != nil {
		printSeedGlassAssignText(out.SeedGlassAssign)
	}
	if out.SeedGlassSelection != nil {
		printSeedGlassSelectionText(out.SeedGlassSelection)
	}
}

func printSeedGlassRankText(r *types.SeedGlassRankResult) {
	if r == nil || r.MeritCost == nil {
		return
	}
	m := r.MeritCost
	fmt.Printf("Seed glass rank (before %.6e, after %.6e, cost %.6e, %.3f%%):\n",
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

// printSeedGlassAssignText renders the explicit assignments `seed glass assign`
// applied and the slots it deliberately left as model glass.
func printSeedGlassAssignText(r *types.SeedGlassAssignResult) {
	fmt.Printf("Seed glass assignment (%s applied, %s model):\n",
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

func printSeedResultText(r *types.SeedResult) {
	fmt.Printf("Seed result (%s sampled, %s evaluated, %s feasible, %s selected, %s kept, best index %d):\n",
		formatCount(r.Sampled), formatCount(r.Evaluated), formatCount(r.Feasible),
		formatCount(r.Selected), formatCount(r.Kept), r.BestIndex)
	fmt.Printf("  funnel: geometry %s, paraxial %s, rays %s, feasible %s\n",
		formatCount(r.Funnel.Geometry), formatCount(r.Funnel.Paraxial),
		formatCount(r.Funnel.Rays), formatCount(r.Funnel.Feasible))
	if len(r.Rejected) > 0 {
		fmt.Printf("  rejected: %s\n", formatCountMap(r.Rejected))
	}
	if len(r.SaveRejected) > 0 {
		fmt.Printf("  save rejected: %s\n", formatCountMap(r.SaveRejected))
	}
	fmt.Printf("  params: sampler %s, draws %d, keep %d, scramble %d, score %s/%d rays, device %s\n",
		seedDash(r.Params.Sampler), r.Params.Draws, r.Params.Keep, r.Params.Scramble,
		seedDash(r.Params.ScoreMode), r.Params.GridRays, seedDeviceLabel(r.Params))

	if len(r.Clusters) > 0 {
		cols := []tableColumn{
			{header: "family", right: true},
			{header: "size", right: true},
			{header: "best index", right: true},
			{header: "best score", right: true},
			{header: "spread", right: true},
			{header: "pattern"},
		}
		for _, c := range r.Clusters {
			cols[0].cells = append(cols[0].cells, strconv.Itoa(c.ID))
			cols[1].cells = append(cols[1].cells, strconv.Itoa(c.Size))
			cols[2].cells = append(cols[2].cells, strconv.Itoa(c.BestIndex))
			cols[3].cells = append(cols[3].cells, seedNumber(c.BestScore))
			cols[4].cells = append(cols[4].cells, seedNumber(c.Spread))
			cols[5].cells = append(cols[5].cells, c.Pattern)
		}
		fmt.Print(renderTable(cols))
	}
	if len(r.Candidates) > 0 {
		cols := []tableColumn{
			{header: "index", right: true},
			{header: "sample", right: true},
			{header: "score", right: true},
			{header: "family", right: true},
			{header: "max RMS", right: true},
			{header: "min edge", right: true},
			{header: "file"},
		}
		for _, c := range r.Candidates {
			cols[0].cells = append(cols[0].cells, strconv.Itoa(c.Index))
			cols[1].cells = append(cols[1].cells, strconv.Itoa(c.SampleIndex))
			cols[2].cells = append(cols[2].cells, seedNumber(c.Score))
			cols[3].cells = append(cols[3].cells, strconv.Itoa(c.Cluster))
			cols[4].cells = append(cols[4].cells, seedOptionalNumber(c.MaxSpotRMS))
			cols[5].cells = append(cols[5].cells, seedOptionalNumber(c.MinEdgeThickness))
			cols[6].cells = append(cols[6].cells, seedFileLabel(c.File))
		}
		fmt.Print(renderTable(cols))
	}
}

// printSeedSweepText renders a sweep/summary and, when the campaign document
// also carries seed_candidates, the per-chunk counts derived from them.
func printSeedSweepText(r *types.SeedSweepResult, records []types.SeedRecord) {
	fmt.Printf("Seed sweep (%s chunks, %s skipped, %s samples, %s feasible, %s families, best score %s):\n",
		formatCount(r.Chunks), formatCount(r.Skipped), formatCount64(r.Samples),
		formatCount(r.Feasible), formatCount(r.Families), seedOptionalNumber(r.BestScore))
	if len(r.Rejected) > 0 {
		fmt.Printf("  rejected: %s\n", formatCountMap(r.Rejected))
	}
	if len(records) == 0 {
		return
	}
	cols := []tableColumn{
		{header: "chunk", right: true},
		{header: "seeds", right: true},
		{header: "best score", right: true},
	}
	for _, c := range seedRecordChunks(records) {
		cols[0].cells = append(cols[0].cells, strconv.Itoa(c.chunk))
		cols[1].cells = append(cols[1].cells, strconv.Itoa(c.seeds))
		cols[2].cells = append(cols[2].cells, seedNumber(c.best))
	}
	fmt.Print(renderTable(cols))
}

// seedChunkStat is one chunk's record count and best score, rebuilt from the
// document's seed_candidates.
type seedChunkStat struct {
	chunk int
	seeds int
	best  float64
}

func seedRecordChunks(records []types.SeedRecord) []seedChunkStat {
	byChunk := map[int]*seedChunkStat{}
	for _, rec := range records {
		st := byChunk[rec.Chunk]
		if st == nil {
			st = &seedChunkStat{chunk: rec.Chunk, best: rec.Score}
			byChunk[rec.Chunk] = st
		}
		st.seeds++
		if rec.Score < st.best {
			st.best = rec.Score
		}
	}
	out := make([]seedChunkStat, 0, len(byChunk))
	for _, st := range byChunk {
		out = append(out, *st)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].chunk < out[j].chunk })
	return out
}

func printSeedSelectionText(r *types.SeedSelectionResult) {
	fmt.Printf("Seed selection (%s seeds, fingerprint %s, max score %s):\n",
		formatCount(r.Count), seedDash(r.Fingerprint), seedOptionalNumber(r.MaxScore))
	if len(r.Seeds) == 0 {
		return
	}
	cols := []tableColumn{
		{header: "rank", right: true},
		{header: "score", right: true},
		{header: "family", right: true},
		{header: "max spot", right: true},
		{header: "edge", right: true},
		{header: "vig", right: true},
		{header: "rim", right: true},
		{header: "pattern"},
		{header: "file"},
	}
	for i, s := range r.Seeds {
		cols[0].cells = append(cols[0].cells, strconv.Itoa(i+1))
		cols[1].cells = append(cols[1].cells, seedNumber(s.Score))
		cols[2].cells = append(cols[2].cells, strconv.Itoa(s.Family))
		cols[3].cells = append(cols[3].cells, seedOptionalNumber(s.MaxSpot))
		cols[4].cells = append(cols[4].cells, seedOptionalNumber(s.Edge))
		cols[5].cells = append(cols[5].cells, seedOptionalNumber(s.Vig))
		cols[6].cells = append(cols[6].cells, seedOptionalNumber(s.Rim))
		cols[7].cells = append(cols[7].cells, s.Pattern)
		cols[8].cells = append(cols[8].cells, seedFileLabel(s.File))
	}
	fmt.Print(renderTable(cols))
}

// printSeedGlassSelectionText renders the combinations `seed glass select`
// chose, with the lens file each one was written to. The primary row is the
// combination applied to the document's surfaces.
func printSeedGlassSelectionText(r *types.SeedGlassSelectionResult) {
	fmt.Printf("Seed glass selection (%s selected, primary %d):\n", formatCount(len(r.Selected)), r.PrimaryIndex)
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
		fmt.Printf("       %s\n", seedGlassComboText(s.Glasses))
	}
}

// printSeedCSV writes the same sections as blank-line-separated blocks: a
// summary block and one block per table.
func printSeedCSV(out seedListOutput, records []types.SeedRecord) {
	if out.SeedResult != nil {
		r := out.SeedResult
		printSeedCSVBlock("Seed result", []string{"key", "value"}, [][]string{
			{"sampled", strconv.Itoa(r.Sampled)},
			{"evaluated", strconv.Itoa(r.Evaluated)},
			{"feasible", strconv.Itoa(r.Feasible)},
			{"selected", strconv.Itoa(r.Selected)},
			{"kept", strconv.Itoa(r.Kept)},
			{"best_index", strconv.Itoa(r.BestIndex)},
			{"first_feasible_index", strconv.Itoa(r.FirstFeasibleIndex)},
			{"candidate_count", strconv.Itoa(r.CandidateCount)},
		})
		if len(r.Clusters) > 0 {
			rows := make([][]string, 0, len(r.Clusters))
			for _, c := range r.Clusters {
				rows = append(rows, []string{
					strconv.Itoa(c.ID), strconv.Itoa(c.Size), strconv.Itoa(c.BestIndex),
					seedNumber(c.BestScore), seedNumber(c.Spread), c.Pattern,
				})
			}
			printSeedCSVBlock("Seed families", []string{"family", "size", "best_index", "best_score", "spread", "pattern"}, rows)
		}
		if len(r.Candidates) > 0 {
			rows := make([][]string, 0, len(r.Candidates))
			for _, c := range r.Candidates {
				rows = append(rows, []string{
					strconv.Itoa(c.Index), strconv.Itoa(c.SampleIndex), seedNumber(c.Score),
					strconv.Itoa(c.Cluster), seedOptionalNumber(c.MaxSpotRMS),
					seedOptionalNumber(c.MinEdgeThickness), c.File,
				})
			}
			printSeedCSVBlock("Seed candidates", []string{"index", "sample", "score", "family", "max_rms", "min_edge", "file"}, rows)
		}
	}
	if out.SeedSweepResult != nil {
		r := out.SeedSweepResult
		printSeedCSVBlock("Seed sweep", []string{"key", "value"}, [][]string{
			{"chunks", strconv.Itoa(r.Chunks)},
			{"skipped", strconv.Itoa(r.Skipped)},
			{"samples", strconv.FormatInt(r.Samples, 10)},
			{"feasible", strconv.Itoa(r.Feasible)},
			{"families", strconv.Itoa(r.Families)},
			{"selected", strconv.Itoa(r.Selected)},
			{"usable", strconv.Itoa(r.Usable)},
			{"best_score", seedOptionalNumber(r.BestScore)},
			{"out_dir", r.OutDir},
		})
		chunks := seedRecordChunks(records)
		if len(chunks) > 0 {
			rows := make([][]string, 0, len(chunks))
			for _, c := range chunks {
				rows = append(rows, []string{strconv.Itoa(c.chunk), strconv.Itoa(c.seeds), seedNumber(c.best)})
			}
			printSeedCSVBlock("Seed sweep chunks", []string{"chunk", "seeds", "best_score"}, rows)
		}
	}
	if out.SeedSelection != nil {
		r := out.SeedSelection
		printSeedCSVBlock("Seed selection", []string{"key", "value"}, [][]string{
			{"count", strconv.Itoa(r.Count)},
			{"fingerprint", r.Fingerprint},
			{"max_score", seedOptionalNumber(r.MaxScore)},
		})
		if len(r.Seeds) > 0 {
			rows := make([][]string, 0, len(r.Seeds))
			for i, s := range r.Seeds {
				rows = append(rows, []string{
					strconv.Itoa(i + 1), seedNumber(s.Score), strconv.Itoa(s.Family),
					seedOptionalNumber(s.MaxSpot), seedOptionalNumber(s.Edge),
					seedOptionalNumber(s.Vig), seedOptionalNumber(s.Rim), s.Pattern, s.File,
				})
			}
			printSeedCSVBlock("Seed starts", []string{"rank", "score", "family", "max_spot", "edge", "vig", "rim", "pattern", "file"}, rows)
		}
	}
	if out.SeedGlassResult != nil {
		r := out.SeedGlassResult
		printSeedCSVBlock("Seed glass sweep", []string{"key", "value"}, [][]string{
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
					seedNumber(c.ColorMetric), seedGlassComboCSV(c.Glasses), c.File,
				})
			}
			printSeedCSVBlock("Seed glass candidates",
				[]string{"index", "score", "max_rms", "focal_length", "efl_before", "efl_error",
					"layout_change", "axial_color", "lateral_color", "color_metric", "glasses", "file"}, rows)
		}
	}
	if out.SeedGlassRankResult != nil && out.SeedGlassRankResult.MeritCost != nil {
		m := out.SeedGlassRankResult.MeritCost
		printSeedCSVBlock("Seed glass rank", []string{"key", "value"}, [][]string{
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
		printSeedCSVBlock("Seed glass rank pairs",
			[]string{"surface", "glass", "from_nd", "from_vd", "to_nd", "to_vd", "distance"}, rows)
	}
	if out.SeedGlassAssign != nil {
		rows := make([][]string, 0, len(out.SeedGlassAssign.Applied))
		for _, a := range out.SeedGlassAssign.Applied {
			rows = append(rows, []string{a.Slot, strconv.Itoa(a.Surface), a.Glass})
		}
		printSeedCSVBlock("Seed glass assignments", []string{"slot", "surface", "glass"}, rows)
		if len(out.SeedGlassAssign.ModelSlots) > 0 {
			rows := make([][]string, 0, len(out.SeedGlassAssign.ModelSlots))
			for _, slot := range out.SeedGlassAssign.ModelSlots {
				rows = append(rows, []string{slot})
			}
			printSeedCSVBlock("Seed glass model slots", []string{"slot"}, rows)
		}
	}
	if out.SeedGlassSelection != nil {
		rows := make([][]string, 0, len(out.SeedGlassSelection.Selected))
		for _, s := range out.SeedGlassSelection.Selected {
			primary := ""
			if s.Primary {
				primary = "yes"
			}
			rows = append(rows, []string{
				strconv.Itoa(s.Rank), strconv.Itoa(s.Index), seedNumber(s.Score),
				primary, seedGlassComboCSV(s.Glasses), s.File,
			})
		}
		printSeedCSVBlock("Seed glass selection",
			[]string{"rank", "index", "score", "primary", "glasses", "file"}, rows)
	}
}

// seedGlassComboCSV renders a combination as slot=glass pairs for one csv cell.
func seedGlassComboCSV(glasses map[string]string) string {
	slots := make([]string, 0, len(glasses))
	for slot := range glasses {
		slots = append(slots, slot)
	}
	sort.Slice(slots, func(i, j int) bool {
		ai, aok := seedGlassSlotNumber(slots[i])
		bi, bok := seedGlassSlotNumber(slots[j])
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

func printSeedCSVBlock(title string, header []string, rows [][]string) {
	fmt.Println(title + ":")
	fmt.Println(strings.Join(quoteCSV(header), ","))
	for _, row := range rows {
		fmt.Println(strings.Join(quoteCSV(row), ","))
	}
	fmt.Println()
}

// seedDeviceLabel prefers the effective backend and falls back to the request.
func seedDeviceLabel(p types.SeedParams) string {
	if p.Device != "" {
		return p.Device
	}
	if p.DeviceRequested != "" {
		return p.DeviceRequested
	}
	return "-"
}

func seedNumber(v float64) string {
	return strconv.FormatFloat(v, 'g', 6, 64)
}

func seedOptionalNumber(v float64) string {
	if v == 0 {
		return "-"
	}
	return seedNumber(v)
}

func seedDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// seedFileLabel keeps a text table narrow: the directory is in the structured
// output and in the csv.
func seedFileLabel(path string) string {
	if path == "" {
		return "-"
	}
	return filepath.Base(path)
}

func formatCount(n int) string {
	if n == 0 {
		return "0"
	}
	return formatCount64(int64(n))
}

func formatCount64(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

func formatCountMap(m map[string]int) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s %d", k, m[k]))
	}
	return strings.Join(parts, ", ")
}
