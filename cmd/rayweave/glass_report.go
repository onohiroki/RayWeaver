package main

import (
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/types"
)

// glassRanked is one candidate of a slot with its catalog nd/vd and the
// rank metric's distance. The document stores the candidate names only, so a
// display path (`glass rank --verbose-format text`, `list glass`)
// rebuilds the numbers from the catalog at report time.
type glassRanked struct {
	Name         string
	Manufacturer string
	ND           float64
	VD           float64
	OK           bool
	Dist         float64
	DistOK       bool
}

// glassRanking lists a slot's candidates in their stored order with the
// distance recomputed from the slot's model glass. An unresolvable name (a
// hand-added key the catalog does not know, or a glass file that was not
// loaded) keeps its name but carries no numbers; so does a slot without a
// recorded model glass, since the distance is measured from it.
func glassRanking(slot types.GlassSlot, gc *glass.Catalog, metric string) []glassRanked {
	out := make([]glassRanked, 0, len(slot.Glasses))
	for _, name := range slot.Glasses {
		r := glassRanked{Name: name}
		if gc != nil {
			if g, ok := gc.Lookup(name); ok {
				r.Manufacturer = g.Manufacturer
			}
		}
		if nd, vd, ok := glassCandidateNDVD(gc, name); ok {
			r.ND, r.VD, r.OK = nd, vd, true
			// --include-model writes the model glass as a rounded "nd:vd"
			// label; measuring from the rounded point would report a small
			// non-zero distance for the model glass the slot was ranked from.
			if name == glassModelName(slot.Model.ND, slot.Model.VD) {
				r.ND, r.VD = slot.Model.ND, slot.Model.VD
			}
			if slot.Model.ND > 0 && slot.Model.VD > 0 {
				r.Dist = glassDistance(slot, r.ND, r.VD, metric)
				r.DistOK = true
			}
		}
		out = append(out, r)
	}
	return out
}

// glassManufacturerList returns the manufacturers aligned with the slot's
// candidate list, or nil when no candidate carries one. The aligned form keeps
// the JSONL event's "top" array readable without changing its shape.
func glassManufacturerList(slot types.GlassSlot, gc *glass.Catalog) []string {
	if len(slot.Glasses) == 0 {
		return nil
	}
	out := make([]string, 0, len(slot.Glasses))
	any := false
	for _, name := range slot.Glasses {
		mfr := ""
		if gc != nil {
			if g, ok := gc.Lookup(name); ok {
				mfr = g.Manufacturer
			}
		}
		if mfr != "" {
			any = true
		}
		out = append(out, mfr)
	}
	if !any {
		return nil
	}
	return out
}

// glassModelName is the "nd:vd" label rank writes into a candidate list
// when --include-model adds the slot's model glass.
func glassModelName(nd, vd float64) string {
	return fmt.Sprintf("%.5f:%.2f", nd, vd)
}

// glassCandidateNDVD resolves a candidate name to (nd, vd). Rank writes
// catalog keys, and `--include-model` (or a hand edit) can add a model glass
// as "nd:vd"; both forms are accepted.
func glassCandidateNDVD(gc *glass.Catalog, name string) (float64, float64, bool) {
	if gc != nil {
		if g, ok := gc.Lookup(name); ok {
			if nd, vd, ok := glass.NDVD(g); ok && nd > 0 && vd > 0 {
				return nd, vd, true
			}
		}
	}
	if ndStr, vdStr, ok := strings.Cut(name, ":"); ok {
		nd, errND := strconv.ParseFloat(strings.TrimSpace(ndStr), 64)
		vd, errVD := strconv.ParseFloat(strings.TrimSpace(vdStr), 64)
		if errND == nil && errVD == nil && nd > 0 && vd > 0 {
			return nd, vd, true
		}
	}
	return 0, 0, false
}

// glassDistance recomputes the rank metric for one candidate. It mirrors
// the loop in runGlassRank: normalized (nd, vd) distance, or the
// sensitivity-weighted distance that also looks at the slot's colour terms.
func glassDistance(slot types.GlassSlot, nd, vd float64, metric string) float64 {
	ndMin, ndMax, vdMin, vdMax := glass.DefaultGlassRange()
	ndSpan := ndMax - ndMin
	vdSpan := vdMax - vdMin
	if metric == "sensitivity" {
		info := glassSlotInfo{nd: slot.Model.ND, vd: slot.Model.VD, diag: slot.Diagnostics}
		return glassSensitivityDistance(info, nd, vd, ndSpan, vdSpan)
	}
	n0 := (slot.Model.ND - ndMin) / ndSpan
	v0 := (slot.Model.VD - vdMin) / vdSpan
	n1 := (nd - ndMin) / ndSpan
	v1 := (vd - vdMin) / vdSpan
	return math.Hypot(n1-n0, v1-v0)
}

// writeGlassTable renders the candidates as one table: the first row of a
// slot carries the slot, its representative surface and every binding, and the
// rows below it are the slot's glasses (the model glass first, then the ranked
// candidates). Column widths span the whole section. The document stores the
// candidate names only, so nd/vd, the manufacturer and the metric distance are
// recomputed from the catalog; an unresolvable name keeps "-" there. The Mfr
// column appears only when at least one candidate has a manufacturer.
// selected maps a slot to
// the glass its surface currently carries ("mixed" when the bindings disagree)
// and marks the matching candidate at the end of the row.
func writeGlassTable(w io.Writer, slots []types.GlassSlot, gc *glass.Catalog, metric string, selected map[string]string) {
	if len(slots) == 0 {
		return
	}
	withSelected := false
	for _, name := range selected {
		if name != "" {
			withSelected = true
			break
		}
	}
	rankings := make([][]glassRanked, len(slots))
	withMfr := false
	for i, slot := range slots {
		rankings[i] = glassRanking(slot, gc, metric)
		for _, r := range rankings[i] {
			if r.Manufacturer != "" {
				withMfr = true
				break
			}
		}
	}
	cols := []tableColumn{
		{header: "slot"},
		{header: "surface", right: true},
		{header: "bindings"},
		{header: "glass"},
	}
	if withMfr {
		cols = append(cols, tableColumn{header: "Mfr"})
	}
	cols = append(cols,
		tableColumn{header: "nd", right: true},
		tableColumn{header: "vd", right: true},
		tableColumn{header: "distance", right: true},
	)
	if withSelected {
		cols = append(cols, tableColumn{header: "selected"})
	}
	add := func(cells []string) {
		for i, cell := range cells {
			cols[i].cells = append(cols[i].cells, cell)
		}
	}
	for i, slot := range slots {
		modelND, modelVD := glassNumber(slot.Model.ND), glassNumber(slot.Model.VD)
		if slot.Model.ND <= 0 || slot.Model.VD <= 0 {
			// An older document (or a hand-written candidate list) may carry
			// no model point; do not print a misleading 0/0.
			modelND, modelVD = "-", "-"
		}
		sel := selected[slot.Slot]
		modelSelected := ""
		switch {
		case sel == mixedGlassSelection:
			modelSelected = mixedGlassSelection
		case sel != "" && glassSameName(gc, glassModelName(slot.Model.ND, slot.Model.VD), sel):
			modelSelected = "selected"
		}
		modelRow := []string{
			slot.Slot,
			strconv.Itoa(slot.Surface),
			glassBindingsText(slot.Bindings),
			"model",
		}
		if withMfr {
			modelRow = append(modelRow, "-")
		}
		modelRow = append(modelRow, modelND, modelVD, "-")
		if withSelected {
			modelRow = append(modelRow, modelSelected)
		}
		add(modelRow)
		for _, r := range rankings[i] {
			nd, vd, distance := "-", "-", "-"
			if r.OK {
				nd, vd = glassNumber(r.ND), glassNumber(r.VD)
			}
			if r.DistOK {
				distance = glassNumber(r.Dist)
			}
			candRow := []string{"", "", "", r.Name}
			if withMfr {
				mfr := r.Manufacturer
				if mfr == "" {
					mfr = "-"
				}
				candRow = append(candRow, mfr)
			}
			candRow = append(candRow, nd, vd, distance)
			if withSelected {
				rowSelected := ""
				if sel != "" && sel != mixedGlassSelection && glassSameName(gc, r.Name, sel) {
					rowSelected = "selected"
				}
				candRow = append(candRow, rowSelected)
			}
			add(candRow)
		}
	}
	fmt.Fprint(w, renderTable(cols))
}

// mixedGlassSelection marks a slot whose bindings carry different glasses.
const mixedGlassSelection = "mixed"

// glassSameName compares a candidate name with a surface material. Catalog
// names and keys can differ, so both sides resolve through the catalog; an
// exact string match also covers "nd:vd" model labels.
func glassSameName(gc *glass.Catalog, a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	if gc == nil {
		return false
	}
	ga, oka := gc.Lookup(a)
	gb, okb := gc.Lookup(b)
	if !oka || !okb {
		return false
	}
	return types.ResolveGlassKey(*ga) == types.ResolveGlassKey(*gb)
}

// writeGlassSweepReport renders a sweep's kept combinations as one compact
// block: a numeric row per candidate followed by its glass combination. The
// sweep's text stderr and `list glass` share it, so both views stay identical.
func writeGlassSweepReport(w io.Writer, r *types.GlassSweepResult) {
	if r == nil {
		return
	}
	fmt.Fprintf(w, "Glass sweep (%s combinations, %s evaluated, %s kept, best %d):\n",
		formatCount(r.Combinations), formatCount(r.Evaluated), formatCount(r.Kept), r.BestIndex)
	if r.PrepareSeconds > 0 || r.ScoreSeconds > 0 || r.ConfirmSeconds > 0 {
		per := 0.0
		if r.Evaluated > 0 {
			per = (r.PrepareSeconds + r.ScoreSeconds + r.ConfirmSeconds) / float64(r.Evaluated) * 1000
		}
		fmt.Fprintf(w, "  timing: prepare %.2fs, score %.2fs", r.PrepareSeconds, r.ScoreSeconds)
		if r.ConfirmSeconds > 0 {
			fmt.Fprintf(w, ", confirm %.2fs", r.ConfirmSeconds)
		}
		fmt.Fprintf(w, " (%.1f ms/combination)\n", per)
	}
	if r.GPUSystems > 0 || r.CPUFallbacks > 0 {
		fmt.Fprintf(w, "  device: %s GPU systems, %s CPU fallbacks\n",
			formatCount(r.GPUSystems), formatCount(r.CPUFallbacks))
	}
	if len(r.Candidates) == 0 {
		return
	}
	headers := []string{"index", "score", "max RMS", "EFL", "axial"}
	widths := []int{len(headers[0]), len(headers[1]), len(headers[2]), len(headers[3]), len(headers[4])}
	rows := make([][5]string, 0, len(r.Candidates))
	for _, c := range r.Candidates {
		row := [5]string{
			strconv.Itoa(c.Index),
			glassNumber(c.Score),
			glassNumber(c.MaxSpotRMS),
			glassNumber(c.FocalLength),
			glassNumber(c.AxialColor),
		}
		rows = append(rows, row)
		for i, cell := range row {
			if len(cell) > widths[i] {
				widths[i] = len(cell)
			}
		}
	}
	for i, h := range headers {
		if i > 0 {
			fmt.Fprint(w, "  ")
		}
		fmt.Fprint(w, padCell(h, widths[i], true))
	}
	fmt.Fprintln(w)
	for i, row := range rows {
		for j, cell := range row {
			if j > 0 {
				fmt.Fprint(w, "  ")
			}
			fmt.Fprint(w, padCell(cell, widths[j], true))
		}
		fmt.Fprintln(w)
		combo := glassComboText(r.Candidates[i].Glasses)
		if r.Candidates[i].File != "" {
			combo += "  file " + seedFileLabel(r.Candidates[i].File)
		}
		fmt.Fprintf(w, "%s%s\n", strings.Repeat(" ", widths[0]+2), combo)
	}
}

// glassComboText renders one combination as "s1 E-FK5  s3 E-K3".
func glassComboText(glasses map[string]string) string {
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
		parts = append(parts, slot+" "+glasses[slot])
	}
	return strings.Join(parts, "  ")
}

// glassSlotNumber returns the numeric tail of a slot name (s11 -> 11).
func glassSlotNumber(slot string) (int, bool) {
	i := len(slot)
	for i > 0 && slot[i-1] >= '0' && slot[i-1] <= '9' {
		i--
	}
	if i == len(slot) {
		return 0, false
	}
	n, err := strconv.Atoi(slot[i:])
	return n, err == nil
}

// glassSweepResultEvent is the final JSONL record of a glass sweep: the
// aggregate counts and every kept candidate with its measurements, so a --log
// file carries the same result as stdout without being parsed as YAML.
func glassSweepResultEvent(r *types.GlassSweepResult) map[string]any {
	ev := map[string]any{
		"event":           "glass_sweep_result",
		"level":           "info",
		"sampled":         r.Sampled,
		"prefiltered":     r.Prefiltered,
		"evaluated":       r.Evaluated,
		"feasible":        r.Feasible,
		"kept":            r.Kept,
		"best_index":      r.BestIndex,
		"combinations":    r.Combinations,
		"chunks":          r.Chunks,
		"skipped":         r.Skipped,
		"prepare_seconds": r.PrepareSeconds,
		"score_seconds":   r.ScoreSeconds,
		"confirm_seconds": r.ConfirmSeconds,
		"gpu_systems":     r.GPUSystems,
		"cpu_fallbacks":   r.CPUFallbacks,
		"fan_rays":        r.FanRays,
		"grid_rings":      r.GridRings,
		"grid_spokes":     r.GridSpokes,
		"wavelengths":     yamlValue(r.Wavelengths),
		"candidates":      yamlValue(r.Candidates),
	}
	if r.OutDir != "" {
		ev["out_dir"] = r.OutDir
	}
	return ev
}

// glassRankEvent is the structured JSONL record of one slot. It carries
// the text table's values plus the diagnostics and the full candidate list, so
// a --log file alone identifies the ranking.
func glassRankEvent(slot types.GlassSlot, metric string) map[string]any {
	ev := map[string]any{
		"event":         "glass_rank",
		"level":         "info",
		"slot":          slot.Slot,
		"surface":       slot.Surface,
		"metric":        metric,
		"nd":            slot.Model.ND,
		"vd":            slot.Model.VD,
		"power":         slot.Diagnostics.Power,
		"nu":            slot.Diagnostics.Nu,
		"h_marginal":    slot.Diagnostics.HMarginal,
		"h_chief":       slot.Diagnostics.HChief,
		"axial_color":   slot.Diagnostics.AxialColor,
		"lateral_color": slot.Diagnostics.Lateral,
		"top":           slot.Glasses,
	}
	if slot.Config != "" {
		ev["config"] = slot.Config
	}
	if len(slot.Bindings) > 0 {
		bindings := make([]map[string]any, 0, len(slot.Bindings))
		for _, b := range slot.Bindings {
			bindings = append(bindings, map[string]any{"config": b.Config, "surface": b.Surface})
		}
		ev["bindings"] = bindings
	}
	return ev
}

// glassBindingsText renders a slot's (config, surface) bindings as
// "wide/1, tele/1".
func glassBindingsText(bindings []types.GlassBinding) string {
	parts := make([]string, 0, len(bindings))
	for _, b := range bindings {
		if b.Config == "" {
			parts = append(parts, strconv.Itoa(b.Surface))
			continue
		}
		parts = append(parts, fmt.Sprintf("%s/%d", b.Config, b.Surface))
	}
	return strings.Join(parts, ", ")
}

// glassNumber formats a report value with six significant digits, keeping
// exact zeros readable instead of 0.00000e+00.
func glassNumber(v float64) string {
	if math.Abs(v) < 1e-12 {
		return "0"
	}
	return strconv.FormatFloat(v, 'g', 6, 64)
}
