package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/types"
)

// listGlass renders the glass target: the catalog table for the selected
// config (glasses in first-use order, then unresolved keys, then the remaining
// catalog entries), the ranked candidate slots and every glass campaign result
// the document carries. The n columns cover every wavelength collected from
// chief.reference_wavelength and all configs' wavelengths (deduplicated,
// longest first).
func listGlass(surfaces []types.Surface, input types.Input, output types.Output, gc *glass.Catalog, format string, showCatalog bool) {
	rows := buildGlassRows(surfaces, input, gc, showCatalog)
	wavelengths := collectWavelengths(input)
	slotRows := buildGlassSlotRows(input, gc, output.GlassSelection)
	selected := make(map[string]string, len(slotRows))
	for _, row := range slotRows {
		if row.Selected != "" {
			selected[row.Slot] = row.Selected
		}
	}
	out := glassListOutput{
		Glasses:    rows,
		Candidates: slotRows,
		Sweep:      output.GlassSweepResult,
		Rank:       output.GlassRankResult,
		Assign:     output.GlassAssign,
		Selection:  output.GlassSelection,
	}

	switch format {
	case "yaml":
		emitListOutput("yaml", out)
		return
	case "json":
		doc := map[string]any{"glasses": out.Glasses}
		if len(out.Candidates) > 0 {
			doc["candidates"] = out.Candidates
		}
		if out.Sweep != nil {
			doc["glass_sweep_result"] = yamlValue(out.Sweep)
		}
		if out.Rank != nil {
			doc["glass_rank_result"] = yamlValue(out.Rank)
		}
		if out.Assign != nil {
			doc["glass_assign_result"] = yamlValue(out.Assign)
		}
		if out.Selection != nil {
			doc["glass_selection_result"] = yamlValue(out.Selection)
		}
		data, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			errExitf("Error marshaling list output: %v", err)
		}
		os.Stdout.Write(append(data, '\n'))
		return
	case "csv":
		printGlassCatalogCSV(rows, wavelengths)
		if len(slotRows) > 0 {
			fmt.Println()
			printGlassSlotCSV(slotRows)
		}
		printGlassResultCSV(output)
		return
	}

	printGlassCatalogTable(rows, wavelengths)
	if len(slotRows) > 0 {
		fmt.Printf("\nGlass candidates (%s):\n", glassSummary(input))
		writeGlassTable(os.Stdout, input.Optimization.Glass.Candidates, gc, glassMetric(input), selected)
	}
	printGlassResultText(output)
}

// printGlassCatalogTable writes the catalog table for the text view.
func printGlassCatalogTable(rows []GlassListRow, wavelengths []float64) {
	fmt.Println("Glasses:")
	if len(rows) == 0 {
		fmt.Println("(no glasses)")
		return
	}
	hasMfr := false
	for _, r := range rows {
		if r.Manufacturer != "" {
			hasMfr = true
			break
		}
	}
	cols := []tableColumn{{header: "Name"}}
	if hasMfr {
		cols = append(cols, tableColumn{header: "Mfr"})
	}
	cols = append(cols, tableColumn{header: "Type"})
	cols = append(cols, tableColumn{header: "nd", right: true})
	cols = append(cols, tableColumn{header: "vd", right: true})
	for _, wl := range wavelengths {
		cols = append(cols, tableColumn{header: fmt.Sprintf("%.2fnm", wl*1e6), right: true})
	}
	for _, r := range rows {
		cols[0].cells = append(cols[0].cells, r.Name)
		i := 1
		if hasMfr {
			cols[i].cells = append(cols[i].cells, r.Manufacturer)
			i++
		}
		typeCell := r.Type
		if typeCell == "" {
			typeCell = "-"
		}
		cols[i].cells = append(cols[i].cells, typeCell)
		ndCell := "-"
		if r.ND > 0 {
			ndCell = formatTableFloat(r.ND)
		}
		vdCell := "-"
		if r.VD > 0 {
			vdCell = formatTableFloat(r.VD)
		}
		cols[i+1].cells = append(cols[i+1].cells, ndCell)
		cols[i+2].cells = append(cols[i+2].cells, vdCell)
		for k := range wavelengths {
			nCell := "-"
			if k < len(r.Indices) && r.Indices[k].Index > 0 {
				nCell = formatTableFloat(r.Indices[k].Index)
			}
			cols[i+3+k].cells = append(cols[i+3+k].cells, nCell)
		}
	}
	fmt.Print(renderTable(cols))
}

// printGlassCatalogCSV writes the catalog table as csv.
func printGlassCatalogCSV(rows []GlassListRow, wavelengths []float64) {
	fmt.Println("Glasses:")
	header := glassCSVHeader(rows, wavelengths)
	fmt.Println(strings.Join(quoteCSV(header), ","))
	for _, r := range rows {
		cells := []string{r.Name, r.Manufacturer, r.Type}
		ndCell := ""
		if r.ND > 0 {
			ndCell = strconv.FormatFloat(r.ND, 'g', -1, 64)
		}
		vdCell := ""
		if r.VD > 0 {
			vdCell = strconv.FormatFloat(r.VD, 'g', -1, 64)
		}
		cells = append(cells, ndCell, vdCell)
		for k := range wavelengths {
			cell := ""
			if k < len(r.Indices) && r.Indices[k].Index > 0 {
				cell = strconv.FormatFloat(r.Indices[k].Index, 'g', -1, 64)
			}
			cells = append(cells, cell)
		}
		fmt.Println(strings.Join(quoteCSV(cells), ","))
	}
}

// glassMetric returns the effective rank metric. A hand-written candidate
// list may omit it; ndvd is the rank default.
func glassMetric(input types.Input) string {
	if input.Optimization != nil &&
		input.Optimization.Glass != nil && input.Optimization.Glass.Metric != "" {
		return input.Optimization.Glass.Metric
	}
	return "ndvd"
}

// glassSummary formats the rank settings shown above the candidate list.
func glassSummary(input types.Input) string {
	summary := "metric " + glassMetric(input)
	if input.Optimization != nil && input.Optimization.Glass != nil {
		cfg := input.Optimization.Glass
		if cfg.Count > 0 {
			summary += fmt.Sprintf(", count %d", cfg.Count)
		}
		includeModel := cfg.IncludeModel != nil && *cfg.IncludeModel
		summary += fmt.Sprintf(", include_model %t", includeModel)
	}
	return summary
}

// buildGlassSlotRows converts optimization.glass.candidates into the
// list-local structured rows. Candidate distances are recomputed (the document
// stores names only) and stay nil for a name the loaded catalog cannot
// resolve.
func buildGlassSlotRows(input types.Input, gc *glass.Catalog, selection *types.GlassSelectionResult) []GlassSlotRow {
	if input.Optimization == nil || input.Optimization.Glass == nil {
		return nil
	}
	slots := input.Optimization.Glass.Candidates
	if len(slots) == 0 {
		return nil
	}
	metric := glassMetric(input)
	rows := make([]GlassSlotRow, 0, len(slots))
	for _, slot := range slots {
		row := GlassSlotRow{
			Slot:     slot.Slot,
			Surface:  slot.Surface,
			Config:   slot.Config,
			Metric:   metric,
			Selected: glassSlotSelection(input, slot, selection),
			Diagnostics: GlassDiagnosticsRow{
				Power:        slot.Diagnostics.Power,
				Nu:           slot.Diagnostics.Nu,
				HMarginal:    slot.Diagnostics.HMarginal,
				HChief:       slot.Diagnostics.HChief,
				AxialColor:   slot.Diagnostics.AxialColor,
				LateralColor: slot.Diagnostics.Lateral,
			},
		}
		if slot.Model.ND > 0 && slot.Model.VD > 0 {
			row.Model = &GlassModelRow{ND: slot.Model.ND, VD: slot.Model.VD}
		}
		for _, b := range slot.Bindings {
			row.Bindings = append(row.Bindings, GlassBindingRow{Config: b.Config, Surface: b.Surface})
		}
		for _, cand := range glassRanking(slot, gc, metric) {
			cr := GlassCandidateRow{Name: cand.Name, Manufacturer: cand.Manufacturer}
			if cand.OK {
				cr.ND = cand.ND
				cr.VD = cand.VD
			}
			if cand.DistOK {
				dist := cand.Dist
				cr.Distance = &dist
			}
			if row.Selected != "" && row.Selected != mixedGlassSelection &&
				glassSameName(gc, cand.Name, row.Selected) {
				cr.Selected = true
			}
			row.Glasses = append(row.Glasses, cr)
		}
		rows = append(rows, row)
	}
	return rows
}

// glassSlotSelection is the glass the slot's surface carries now: the
// primary of a selection result when the document has one, otherwise the
// material found through the slot's bindings. "mixed" means the bindings
// disagree, and "" means the document is still on the unselected rank state.
func glassSlotSelection(input types.Input, slot types.GlassSlot, selection *types.GlassSelectionResult) string {
	if primary := glassSelectedPrimary(selection); primary != nil {
		if g := primary.Glasses[slot.Slot]; g != "" {
			return g
		}
	}
	return glassSurfaceLabel(input, slot)
}

func glassSelectedPrimary(selection *types.GlassSelectionResult) *types.GlassSelected {
	if selection == nil || len(selection.Selected) == 0 {
		return nil
	}
	for i := range selection.Selected {
		if selection.Selected[i].Primary {
			return &selection.Selected[i]
		}
	}
	for i := range selection.Selected {
		if selection.Selected[i].Index == selection.PrimaryIndex {
			return &selection.Selected[i]
		}
	}
	return &selection.Selected[0]
}

// glassSurfaceLabel reads the glasses of every binding. A shared nd/vd
// variable should place the same material in all of them; "mixed" reports a
// document where that is no longer true. A model material alone means the
// document is still on the rank state, so it returns "" rather than marking the
// model row as selected.
func glassSurfaceLabel(input types.Input, slot types.GlassSlot) string {
	bindings := slot.Bindings
	if len(bindings) == 0 {
		bindings = []types.GlassBinding{{Config: slot.Config, Surface: slot.Surface}}
	}
	seen := map[string]bool{}
	modelSeen := false
	for _, b := range bindings {
		mat, ok := glassSurfaceMaterial(input, b.Config, b.Surface)
		if !ok || mat.IsAir() {
			continue
		}
		switch {
		case mat.HasKey():
			seen[mat.Key] = true
		case mat.HasModel():
			modelSeen = true
		}
	}
	if len(seen) == 0 {
		return ""
	}
	if modelSeen || len(seen) > 1 {
		return mixedGlassSelection
	}
	for name := range seen {
		return name
	}
	return ""
}

func glassSurfaceMaterial(input types.Input, config string, surfaceID int) (types.Material, bool) {
	for ci := range input.Configs {
		cfg := &input.Configs[ci]
		if config != "" && cfg.ID != config {
			continue
		}
		for si := range cfg.Surfaces {
			if cfg.Surfaces[si].ID == surfaceID {
				return cfg.Surfaces[si].Material, true
			}
		}
	}
	return types.Material{}, false
}

// printGlassSlotCSV writes the candidate block as a second csv table. The
// first table is slot-independent, so the candidate list follows it after a
// blank line. Candidate nd/vd/distance live in the table, YAML and JSON
// renderings; the csv cells keep the plain names and manufacturers
// (semicolon-separated and positionally aligned), and selected names the glass
// the surface now carries ("mixed" when its bindings disagree).
func printGlassSlotCSV(rows []GlassSlotRow) {
	fmt.Println("Glass candidates:")
	fmt.Println("slot,surface,config,mfr,nd,vd,power,nu,h_marginal,h_chief,axial_color,lateral_color,glasses,selected")
	for _, r := range rows {
		names := make([]string, 0, len(r.Glasses))
		mfrs := make([]string, 0, len(r.Glasses))
		for _, cand := range r.Glasses {
			names = append(names, cand.Name)
			mfrs = append(mfrs, cand.Manufacturer)
		}
		modelND, modelVD := "", ""
		if r.Model != nil {
			modelND = strconv.FormatFloat(r.Model.ND, 'g', -1, 64)
			modelVD = strconv.FormatFloat(r.Model.VD, 'g', -1, 64)
		}
		cells := []string{
			r.Slot,
			strconv.Itoa(r.Surface),
			r.Config,
			strings.Join(mfrs, ";"),
			modelND,
			modelVD,
			formatListCSVFloat(r.Diagnostics.Power),
			formatListCSVFloat(r.Diagnostics.Nu),
			formatListCSVFloat(r.Diagnostics.HMarginal),
			formatListCSVFloat(r.Diagnostics.HChief),
			formatListCSVFloat(r.Diagnostics.AxialColor),
			formatListCSVFloat(r.Diagnostics.LateralColor),
			strings.Join(names, ";"),
			r.Selected,
		}
		fmt.Println(strings.Join(quoteCSV(cells), ","))
	}
}

// formatListCSVFloat renders a diagnostic value for the glass csv block.
// A non-zero value keeps full precision; exact zero is written as 0 so the
// column layout does not depend on formatting.
func formatListCSVFloat(v float64) string {
	if math.Abs(v) < 1e-12 {
		return "0"
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}

// glassCSVHeader builds the csv header row: name,mfr,type,nd,vd plus one
// column per collected wavelength (the row Indices are aligned to
// collectWavelengths).
func glassCSVHeader(rows []GlassListRow, wavelengths []float64) []string {
	header := []string{"name", "mfr", "type", "nd", "vd"}
	for _, wl := range wavelengths {
		header = append(header, fmt.Sprintf("%.2fnm", wl*1e6))
	}
	return header
}

// collectWavelengths gathers the analysis wavelengths from the input:
// chief.reference_wavelength plus every config's wavelengths, deduplicated
// within a small tolerance and sorted longest first. Falls back to the d line
// when the input carries no wavelengths at all.
func collectWavelengths(input types.Input) []float64 {
	var wl []float64
	if input.Chief != nil && input.Chief.ReferenceWavelength > 0 {
		wl = append(wl, input.Chief.ReferenceWavelength)
	}
	for _, cfg := range input.Configs {
		for _, w := range cfg.Wavelengths {
			if w.Value > 0 {
				wl = append(wl, w.Value)
			}
		}
	}
	const tol = 1e-12 // mm (= 1e-6 nm): near-equal wavelengths collapse to one
	sort.Float64s(wl)
	var deduped []float64
	for i, v := range wl {
		if i == 0 || math.Abs(v-deduped[len(deduped)-1]) > tol {
			deduped = append(deduped, v)
		}
	}
	for l, r := 0, len(deduped)-1; l < r; l, r = l+1, r-1 {
		deduped[l], deduped[r] = deduped[r], deduped[l]
	}
	if len(deduped) == 0 {
		return []float64{types.DefaultWavelength}
	}
	return deduped
}

// buildGlassRows assembles the glasses table rows: surfaces' catalog glasses
// in first-use order, then unresolved material keys, then the remaining
// glass_catalog entries (YAML/AGF declaration order). Each resolvable row
// carries n at every collected wavelength.
func buildGlassRows(surfaces []types.Surface, input types.Input, gc *glass.Catalog, showCatalog bool) []GlassListRow {
	wavelengths := collectWavelengths(input)
	seenKeys := map[string]bool{}
	unresolvedSeen := map[string]bool{}
	var rows []GlassListRow

	modelDedupKey := func(g *types.Glass) string {
		return "model:" + strconv.FormatFloat(g.ND, 'g', -1, 64) + ":" + strconv.FormatFloat(g.VD, 'g', -1, 64)
	}

	appendResolved := func(g *types.Glass) {
		// For catalog glasses, resolve through the catalog to pick up the
		// full AGF data (dispersion formula, coefficients) when the YAML
		// entry is incomplete (e.g. key-only override).
		resolved := g
		if g.Type == types.GlassTypeCatalog || (g.Type == "" && g.Key != "") {
			if lookup, ok := gc.Lookup(types.ResolveGlassKey(*g)); ok {
				resolved = lookup
			}
		}

		// Dedup key: same resolved display name, manufacturer,
		// type and nd/vd means the same glass — show once.
		// The exception is a catalog entry that resolves to a
		// different type (e.g. a catalog override resolving to
		// a tabulated glass): these are distinct rows.
		var dedupKey string
		switch {
		case resolved.Type == types.GlassTypeModel:
			dedupKey = modelDedupKey(resolved)
		default:
			nd, vd, _ := glass.NDVD(resolved)
			dedupKey = strings.Join([]string{
				glassDisplayName(resolved),
				resolved.Manufacturer,
				glassTypeString(resolved),
				strconv.FormatFloat(nd, 'g', -1, 64),
				strconv.FormatFloat(vd, 'g', -1, 64),
			}, "|")
			// A catalog entry resolving to a different type
			// (e.g. a catalog override for a glass that exists
			// only as tabulated in the catalog) is a distinct row.
			if g.Type == types.GlassTypeCatalog && resolved.Type != g.Type {
				dedupKey += "|" + string(g.Type)
			}
		}
		if dedupKey == "" || seenKeys[dedupKey] {
			return
		}
		seenKeys[dedupKey] = true

		row := GlassListRow{
			Name:         glassDisplayName(resolved),
			Manufacturer: resolved.Manufacturer,
			Type:         glassTypeString(resolved),
		}
		if nd, vd, ok := glass.NDVD(resolved); ok {
			row.ND = nd
			row.VD = vd
		}
		for _, wl := range wavelengths {
			idx := GlassIndex{WavelengthNM: wl * 1e6}
			var n float64
			var err error
			switch {
			case resolved.Type == types.GlassTypeModel:
				n, err = glass.CalcRefractiveIndex(resolved, wl)
			case resolved.Type == types.GlassTypeTabulated && len(resolved.RefractiveIndices) > 0:
				n, err = glass.CalcRefractiveIndex(resolved, wl)
			default:
				mat := types.Material{Key: types.ResolveGlassKey(*resolved)}
				n, err = gc.RefractiveIndex(mat, wl)
			}
			if err != nil {
				glass.Warnf("list[glass]: cannot compute %q at %.2fnm: %v", dedupKey, wl*1e6, err)
			} else {
				idx.Index = n
			}
			row.Indices = append(row.Indices, idx)
		}
		rows = append(rows, row)
	}

	for _, s := range surfaces {
		if s.ID == 0 {
			continue
		}
		if s.Material.HasModel() && !s.Material.HasKey() {
			dk := "model:" + strconv.FormatFloat(s.Material.ND, 'g', -1, 64) + ":" + strconv.FormatFloat(s.Material.VD, 'g', -1, 64)
			if !seenKeys[dk] {
				seenKeys[dk] = true
				row := GlassListRow{
					Name: fmt.Sprintf("%.5f:%.2f", s.Material.ND, s.Material.VD),
					Type: "model",
					ND:   s.Material.ND,
					VD:   s.Material.VD,
				}
				mat := types.Material{ND: s.Material.ND, VD: s.Material.VD}
				for _, wl := range wavelengths {
					idx := GlassIndex{WavelengthNM: wl * 1e6}
					if n, err := gc.RefractiveIndex(mat, wl); err != nil {
						glass.Warnf("list[glass]: cannot compute model glass at %.2fnm: %v", wl*1e6, err)
					} else {
						idx.Index = n
					}
					row.Indices = append(row.Indices, idx)
				}
				rows = append(rows, row)
			}
			continue
		}
		if !s.Material.HasKey() {
			continue
		}
		g, ok := gc.Lookup(s.Material.Key)
		if !ok {
			if !unresolvedSeen[s.Material.Key] {
				unresolvedSeen[s.Material.Key] = true
				rows = append(rows, GlassListRow{Name: s.Material.Key})
				errOut("Warning: glass %q not found in the catalog", s.Material.Key)
			}
			continue
		}
		appendResolved(g)
	}
	if showCatalog && input.GlassCatalog != nil {
		for i := range input.GlassCatalog.Entries {
			appendResolved(&input.GlassCatalog.Entries[i])
		}
	}
	return rows
}

// glassDisplayName picks a glass's display name: name, else key/label.
func glassDisplayName(g *types.Glass) string {
	switch {
	case g.Name != "":
		return g.Name
	case g.Key != "":
		return g.Key
	case g.Label != "":
		return g.Label
	}
	return types.ResolveGlassKey(*g)
}

// glassTypeString maps a glass onto its dispersion category label: the formula
// name for catalog glasses (e.g. sellmeier_1), "constant" for a fixed index,
// "model" for nd/vd-based computation and "tabulated" for index tables.
func glassTypeString(g *types.Glass) string {
	switch g.Type {
	case types.GlassTypeModel:
		return "model"
	case types.GlassTypeTabulated:
		return "tabulated"
	}
	// Catalog glass: an absent formula with stored nd/vd falls back to the
	// model-glass computation inside CalcRefractiveIndex.
	f := g.DispersionFormula
	if f == "" {
		if g.ND > 0 {
			return "model"
		}
		return ""
	}
	return string(f)
}
