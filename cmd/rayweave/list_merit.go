package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	psoopt "github.com/hiroki/rayweaver/internal/pso"
	"github.com/hiroki/rayweaver/internal/types"
)

// listMerit renders the merit function definition (terms, modes, constraints)
// from the input configs, and the optimization result when available from the
// piped output.
func listMerit(input types.Input, output types.Output, format string) {
	var terms []MeritTermRow
	var modes []MeritModeRow
	var constraints []MeritConstraintRow

	// optimization.constraints is the fallback source when a config defines
	// no constraints of its own (matching the optimizer's per-config
	// resolution in optimize.go); also used when configs[] is absent entirely
	// (the synthetic single-config path).
	var optConstraints []types.ConstraintOperand
	if input.Optimization != nil {
		optConstraints = input.Optimization.Constraints
	}

	appendConstraints := func(cfgID string, ops []types.ConstraintOperand, inherited bool) {
		for _, c := range ops {
			constraints = append(constraints, MeritConstraintRow{
				Config:      cfgID,
				ID:          c.ID,
				Kind:        string(c.Kind),
				Measure:     string(c.Measure),
				Field:       c.Field,
				Surface:     c.Surface,
				BackSurface: c.BackSurface,
				Target:      c.Target,
				Lower:       c.Lower,
				Upper:       c.Upper,
				BandWidth:   c.BandWidth,
				Softness:    c.Softness,
				Weight:      c.Weight,
				Active:      c.Active,
				Inherited:   inherited,
			})
		}
	}

	for _, cfg := range input.Configs {
		cfgID := configDisplayName(cfg)

		// Fixed merit terms.
		if cfg.Merit != nil {
			for _, t := range cfg.Merit.Terms {
				row := MeritTermRow{
					Config:               cfgID,
					Kind:                 t.Kind,
					Field:                t.Field,
					Wavelength:           t.Wavelength,
					WavelengthSet:        t.WavelengthSet,
					ComparisonWavelength: t.ComparisonWavelength,
					Target:               t.Target,
					Fraction:             t.Fraction,
					SurfaceSet:           t.SurfaceSet,
					Weight:               t.Weight,
				}
				terms = append(terms, row)
			}
		}

		// Merit modes.
		for _, m := range cfg.MeritModes {
			modeRow := MeritModeRow{
				Config:   cfgID,
				Name:     m.Name,
				NumTerms: len(m.Terms),
			}
			for _, t := range m.Terms {
				modeRow.Terms = append(modeRow.Terms, MeritTermRow{
					Config:               cfgID,
					Kind:                 t.Kind,
					Field:                t.Field,
					Wavelength:           t.Wavelength,
					WavelengthSet:        t.WavelengthSet,
					ComparisonWavelength: t.ComparisonWavelength,
					Target:               t.Target,
					Fraction:             t.Fraction,
					SurfaceSet:           t.SurfaceSet,
					Weight:               t.Weight,
				})
			}
			modes = append(modes, modeRow)
		}

		// Constraints: per-config first, else inherited from
		// optimization.constraints.
		if len(cfg.Constraints) > 0 {
			appendConstraints(cfgID, cfg.Constraints, false)
		} else if len(optConstraints) > 0 {
			appendConstraints(cfgID, optConstraints, true)
		}
	}

	// Synthetic single-config fallback: no configs[] at all, constraints only
	// under optimization (mirrors the optimizer's synthetic config1).
	if len(input.Configs) == 0 && len(optConstraints) > 0 {
		appendConstraints("single-config", optConstraints, true)
	}

	// Optimization result (only when piped from optimize or a global run).
	var optResult *OptResultSummary
	if output.OptResults != nil {
		optResult = &OptResultSummary{
			Status:      output.OptResults.Status,
			Iterations:  output.OptResults.Iterations,
			Interrupted: output.OptResults.Interrupted,
		}
	}
	if output.GlobalResult != nil {
		if optResult == nil {
			optResult = &OptResultSummary{}
		}
		optResult.Merit = output.GlobalResult.BestMerit
		if output.GlobalResult.Interrupted {
			optResult.Interrupted = true
		}
		if optResult.Status == "" {
			optResult.Status = "global"
		}
	}

	isEmpty := len(terms) == 0 && len(modes) == 0 && len(constraints) == 0 && optResult == nil
	if isEmpty {
		switch format {
		case "yaml", "json":
			emitEmptyList(format, "terms")
		default:
			fmt.Println("Merit: (no merit defined)")
		}
		return
	}

	switch format {
	case "yaml", "json":
		emitListOutput(format, meritListOutput{
			Terms: terms, Modes: modes, Constraints: constraints, OptResult: optResult,
		})
	case "csv":
		if len(terms) > 0 {
			fmt.Println("Merit Terms:")
			fmt.Println("config,kind,field,wavelength,wavelength_set,comparison_wavelength,target,fraction,surface_set,weight")
			for _, r := range terms {
				cells := []string{
					r.Config, r.Kind,
					strconv.Itoa(r.Field),
					strconv.FormatFloat(r.Wavelength, 'g', -1, 64),
					r.WavelengthSet,
					strconv.FormatFloat(r.ComparisonWavelength, 'g', -1, 64),
					strconv.FormatFloat(r.Target, 'g', -1, 64),
					strconv.FormatFloat(r.Fraction, 'g', -1, 64),
					fmt.Sprintf("%v", r.SurfaceSet),
					strconv.FormatFloat(r.Weight, 'g', -1, 64),
				}
				fmt.Println(strings.Join(quoteCSV(cells), ","))
			}
		}
		if len(modes) > 0 {
			fmt.Println()
			fmt.Println("Merit Modes:")
			fmt.Println("config,name,num_terms")
			for _, r := range modes {
				fmt.Printf("%s,%s,%d\n", r.Config, r.Name, r.NumTerms)
			}
			fmt.Println()
			fmt.Println("Merit Mode Terms:")
			fmt.Println("config,mode,kind,field,wavelength,wavelength_set,comparison_wavelength,target,fraction,surface_set,weight")
			for _, m := range modes {
				for _, r := range m.Terms {
					cells := []string{
						r.Config, m.Name, r.Kind,
						strconv.Itoa(r.Field),
						strconv.FormatFloat(r.Wavelength, 'g', -1, 64),
						r.WavelengthSet,
						strconv.FormatFloat(r.ComparisonWavelength, 'g', -1, 64),
						strconv.FormatFloat(r.Target, 'g', -1, 64),
						strconv.FormatFloat(r.Fraction, 'g', -1, 64),
						fmt.Sprintf("%v", r.SurfaceSet),
						strconv.FormatFloat(r.Weight, 'g', -1, 64),
					}
					fmt.Println(strings.Join(quoteCSV(cells), ","))
				}
			}
		}
		if len(constraints) > 0 {
			anyInherited := false
			for _, r := range constraints {
				if r.Inherited {
					anyInherited = true
					break
				}
			}
			fmt.Println()
			fmt.Println("Constraints:")
			header := "config,id,kind,measure,surface,back_surface,field,target,lower,upper,band_width,softness,weight,active"
			if anyInherited {
				header += ",inherited"
			}
			fmt.Println(header)
			for _, r := range constraints {
				cells := []string{
					r.Config, r.ID, r.Kind, r.Measure,
					strconv.Itoa(r.Surface),
					strconv.Itoa(r.BackSurface),
					strconv.Itoa(r.Field),
					strconv.FormatFloat(r.Target, 'g', -1, 64),
					strconv.FormatFloat(r.Lower, 'g', -1, 64),
					strconv.FormatFloat(r.Upper, 'g', -1, 64),
					strconv.FormatFloat(r.BandWidth, 'g', -1, 64),
					strconv.FormatFloat(r.Softness, 'g', -1, 64),
					strconv.FormatFloat(r.Weight, 'g', -1, 64),
					strconv.FormatBool(r.Active),
				}
				if anyInherited {
					cells = append(cells, strconv.FormatBool(r.Inherited))
				}
				fmt.Println(strings.Join(quoteCSV(cells), ","))
			}
		}
		if optResult != nil {
			fmt.Println()
			fmt.Println("Optimization Result:")
			fmt.Println("status,iterations,merit,interrupted")
			fmt.Printf("%s,%d,%s,%v\n", optResult.Status, optResult.Iterations,
				strconv.FormatFloat(optResult.Merit, 'g', -1, 64), optResult.Interrupted)
		}
	default: // "table"
		// Group terms by config for display.
		termsByConfig := groupMeritTermsByConfig(terms)
		for _, cfgID := range configKeysInOrder(terms) {
			cfgTerms := termsByConfig[cfgID]
			// Find the merit type from the first term's config.
			meritType := "weighted_sum"
			for _, cfg := range input.Configs {
				if configDisplayName(cfg) == cfgID && cfg.Merit != nil {
					meritType = cfg.Merit.Type
					break
				}
			}
			fmt.Printf("Merit Terms (%s, %s, %d terms):\n", cfgID, meritType, len(cfgTerms))
			grouped := groupMeritTermRows(cfgTerms)
			cols := []tableColumn{
				{header: "Kind"},
				{header: "Field(s)"},
				{header: "λ[mm]"},
				{header: "Set"},
				{header: "Weight", right: true},
				{header: "Target", right: true},
				{header: "Surface Set"},
				{header: "N", right: true},
			}
			for _, g := range grouped {
				cols[0].cells = append(cols[0].cells, g.Kind)
				cols[1].cells = append(cols[1].cells, g.Fields)
				cols[2].cells = append(cols[2].cells, g.Wavelengths)
				cols[3].cells = append(cols[3].cells, g.Set)
				cols[4].cells = append(cols[4].cells, g.Weight)
				cols[5].cells = append(cols[5].cells, g.Target)
				cols[6].cells = append(cols[6].cells, g.SurfaceSet)
				cols[7].cells = append(cols[7].cells, g.Count)
			}
			fmt.Print(renderTable(cols))
			fmt.Println()
		}

		// Merit modes.
		if len(modes) > 0 {
			modesByConfig := groupMeritModesByConfig(modes)
			for _, cfgID := range configKeysInOrder(modes) {
				cfgModes := modesByConfig[cfgID]
				for _, r := range cfgModes {
					fmt.Printf("Merit Mode %s (%s, %d terms):\n", r.Name, cfgID, r.NumTerms)
					grouped := groupMeritTermRows(r.Terms)
					cols := []tableColumn{
						{header: "Kind"},
						{header: "Field(s)"},
						{header: "λ[mm]"},
						{header: "Set"},
						{header: "Weight", right: true},
						{header: "Target", right: true},
						{header: "Surface Set"},
						{header: "N", right: true},
					}
					for _, g := range grouped {
						cols[0].cells = append(cols[0].cells, g.Kind)
						cols[1].cells = append(cols[1].cells, g.Fields)
						cols[2].cells = append(cols[2].cells, g.Wavelengths)
						cols[3].cells = append(cols[3].cells, g.Set)
						cols[4].cells = append(cols[4].cells, g.Weight)
						cols[5].cells = append(cols[5].cells, g.Target)
						cols[6].cells = append(cols[6].cells, g.SurfaceSet)
						cols[7].cells = append(cols[7].cells, g.Count)
					}
					fmt.Print(renderTable(cols))
					fmt.Println()
				}
			}
		}

		// Constraints.
		if len(constraints) > 0 {
			constraintsByConfig := groupMeritConstraintsByConfig(constraints)
			for _, cfgID := range configKeysInOrder(constraints) {
				cfgConstraints := constraintsByConfig[cfgID]
				groups := groupConstraintsForDisplay(cfgConstraints)
				for _, g := range groups {
					inherited := len(g.rows) > 0 && g.rows[0].Inherited
					label := g.label
					if g.family == "bound" {
						sameKind := true
						for _, r := range g.rows[1:] {
							if r.Kind != g.rows[0].Kind {
								sameKind = false
								break
							}
						}
						if sameKind {
							label = g.rows[0].Kind
						}
					}
					if inherited {
						fmt.Printf("Constraints (%s, %s, inherited from optimization):\n", cfgID, label)
					} else {
						fmt.Printf("Constraints (%s, %s):\n", cfgID, label)
					}
					cols := constraintColumnsForGroup(g.family, g.rows)
					fmt.Print(renderTable(cols))
					fmt.Println()
				}
			}
		}

		// Optimization result.
		if optResult != nil {
			fmt.Println("Optimization Result:")
			cols := []tableColumn{
				{header: "Status"},
				{header: "Iterations", right: true},
				{header: "Merit", right: true},
				{header: "Interrupted"},
			}
			cols[0].cells = append(cols[0].cells, optResult.Status)
			cols[1].cells = append(cols[1].cells, strconv.Itoa(optResult.Iterations))
			cols[2].cells = append(cols[2].cells, formatTableFloat(optResult.Merit))
			cols[3].cells = append(cols[3].cells, strconv.FormatBool(optResult.Interrupted))
			fmt.Print(renderTable(cols))
		}
	}
}

// groupMeritTermsByConfig groups merit terms by config display name, preserving
// config order.
func groupMeritTermsByConfig(terms []MeritTermRow) map[string][]MeritTermRow {
	out := make(map[string][]MeritTermRow)
	for _, t := range terms {
		out[t.Config] = append(out[t.Config], t)
	}
	return out
}

// groupMeritModesByConfig groups merit modes by config display name.
func groupMeritModesByConfig(modes []MeritModeRow) map[string][]MeritModeRow {
	out := make(map[string][]MeritModeRow)
	for _, m := range modes {
		out[m.Config] = append(out[m.Config], m)
	}
	return out
}

// groupMeritConstraintsByConfig groups constraints by config display name.
func groupMeritConstraintsByConfig(constraints []MeritConstraintRow) map[string][]MeritConstraintRow {
	out := make(map[string][]MeritConstraintRow)
	for _, c := range constraints {
		out[c.Config] = append(out[c.Config], c)
	}
	return out
}

// configKeysInOrder returns the distinct config keys of a row slice in first
// appearance order (the document's config order). The rows are grouped into a
// map for rendering, but the order must come from the slice: iterating the map
// made the section order depend on Go's randomised map order.
func configKeysInOrder[T any](items []T) []string {
	seen := map[string]bool{}
	var keys []string
	for _, item := range items {
		var key string
		switch v := any(item).(type) {
		case MeritTermRow:
			key = v.Config
		case MeritModeRow:
			key = v.Config
		case MeritConstraintRow:
			key = v.Config
		default:
			continue
		}
		if key != "" && !seen[key] {
			seen[key] = true
			keys = append(keys, key)
		}
	}
	return keys
}

type meritTermDisplayRow struct {
	Kind        string
	Fields      string
	Wavelengths string
	Set         string
	Weight      string
	Target      string
	SurfaceSet  string
	Count       string
}

type constraintGroup struct {
	family string
	label  string
	rows   []MeritConstraintRow
}

func constraintFamily(kind string) string {
	switch kind {
	case "band", "inequality_lower", "inequality_upper":
		return "bound"
	case "equality":
		return "equality"
	case "fuzzy":
		return "fuzzy"
	default:
		return "other"
	}
}

func constraintFamilyLabel(family string) string {
	switch family {
	case "bound":
		return "bounds"
	case "equality":
		return "equality"
	case "fuzzy":
		return "fuzzy"
	default:
		return "other"
	}
}

func groupConstraintsForDisplay(rows []MeritConstraintRow) []constraintGroup {
	var out []constraintGroup
	index := map[string]int{}
	for _, r := range rows {
		fam := constraintFamily(r.Kind)
		if i, ok := index[fam]; ok {
			out[i].rows = append(out[i].rows, r)
			continue
		}
		index[fam] = len(out)
		out = append(out, constraintGroup{family: fam, label: constraintFamilyLabel(fam), rows: []MeritConstraintRow{r}})
	}
	return out
}

func constraintColumnsForGroup(family string, rows []MeritConstraintRow) []tableColumn {
	showField := false
	showSurface := false
	showBackSurface := false
	showKind := false
	seenKind := ""
	for _, r := range rows {
		if r.Field != 0 || r.Measure == "image_height" || r.Measure == "incident_angle" {
			showField = true
		}
		if r.Surface != 0 {
			showSurface = true
		}
		if r.BackSurface != 0 {
			showBackSurface = true
		}
		if seenKind == "" {
			seenKind = r.Kind
		} else if r.Kind != seenKind {
			showKind = true
		}
	}

	cols := []tableColumn{{header: "ID"}}
	if showKind {
		cols = append(cols, tableColumn{header: "Kind"})
	}
	cols = append(cols, tableColumn{header: "Measure"})
	if showSurface {
		cols = append(cols, tableColumn{header: "Surface", right: true})
	}
	if showBackSurface {
		cols = append(cols, tableColumn{header: "BackSurface", right: true})
	}
	if showField {
		cols = append(cols, tableColumn{header: "Field", right: true})
	}

	switch family {
	case "bound":
		showLower, showUpper := false, false
		for _, r := range rows {
			switch r.Kind {
			case "inequality_lower":
				showLower = true
			case "inequality_upper":
				showUpper = true
			case "band":
				showLower = true
				showUpper = true
			default:
				if r.Lower != 0 {
					showLower = true
				}
				if r.Upper != 0 {
					showUpper = true
				}
			}
		}
		if showLower {
			cols = append(cols, tableColumn{header: "Lower", right: true})
		}
		if showUpper {
			cols = append(cols, tableColumn{header: "Upper", right: true})
		}
	case "equality":
		cols = append(cols, tableColumn{header: "Target", right: true})
	case "fuzzy":
		cols = append(cols,
			tableColumn{header: "Target", right: true},
			tableColumn{header: "BandWidth", right: true},
			tableColumn{header: "Softness", right: true},
		)
	default:
		cols = append(cols,
			tableColumn{header: "Target", right: true},
			tableColumn{header: "Lower", right: true},
			tableColumn{header: "Upper", right: true},
			tableColumn{header: "BandWidth", right: true},
			tableColumn{header: "Softness", right: true},
		)
	}
	cols = append(cols, tableColumn{header: "Weight", right: true}, tableColumn{header: "Active"})

	for _, r := range rows {
		add := func(name, val string) {
			for i := range cols {
				if cols[i].header == name {
					cols[i].cells = append(cols[i].cells, val)
					return
				}
			}
		}
		add("ID", r.ID)
		if showKind {
			add("Kind", r.Kind)
		}
		add("Measure", r.Measure)
		if showSurface {
			s := "-"
			if r.Surface != 0 {
				s = strconv.Itoa(r.Surface)
			}
			add("Surface", s)
		}
		if showBackSurface {
			s := "-"
			if r.BackSurface != 0 {
				s = strconv.Itoa(r.BackSurface)
			}
			add("BackSurface", s)
		}
		if showField {
			add("Field", strconv.Itoa(r.Field))
		}

		switch family {
		case "bound":
			lower := "-"
			upper := "-"
			switch r.Kind {
			case "inequality_lower":
				lower = formatTableFloat(r.Lower)
			case "inequality_upper":
				upper = formatTableFloat(r.Upper)
			case "band":
				lower = formatTableFloat(r.Lower)
				upper = formatTableFloat(r.Upper)
			default:
				if r.Lower != 0 {
					lower = formatTableFloat(r.Lower)
				}
				if r.Upper != 0 {
					upper = formatTableFloat(r.Upper)
				}
			}
			add("Lower", lower)
			add("Upper", upper)
		case "equality":
			add("Target", formatTableFloat(r.Target))
		case "fuzzy":
			add("Target", formatTableFloat(r.Target))
			add("BandWidth", formatTableFloat(r.BandWidth))
			add("Softness", formatTableFloat(r.Softness))
		default:
			add("Target", formatTableFloat(r.Target))
			add("Lower", formatTableFloat(r.Lower))
			add("Upper", formatTableFloat(r.Upper))
			add("BandWidth", formatTableFloat(r.BandWidth))
			add("Softness", formatTableFloat(r.Softness))
		}
		add("Weight", formatTableFloat(r.Weight))
		add("Active", strconv.FormatBool(r.Active))
	}
	return cols
}

func groupMeritTermRows(terms []MeritTermRow) []meritTermDisplayRow {
	type gkey struct {
		kind                 string
		weight               string
		target               string
		fraction             string
		wavelengthSet        string
		comparisonWavelength string
	}
	// Preserve order of first appearance.
	var keys []gkey
	groups := map[gkey][]MeritTermRow{}
	for _, t := range terms {
		k := gkey{
			kind:                 t.Kind,
			weight:               formatTableFloat(t.Weight),
			target:               formatTableFloat(t.Target),
			fraction:             formatTableFloat(t.Fraction),
			wavelengthSet:        t.WavelengthSet,
			comparisonWavelength: formatTableFloat(t.ComparisonWavelength),
		}
		if _, ok := groups[k]; !ok {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], t)
	}

	var out []meritTermDisplayRow
	for _, k := range keys {
		rows := groups[k]
		out = append(out, compressMeritGroup(rows)...)
	}
	return out
}

func compressMeritGroup(rows []MeritTermRow) []meritTermDisplayRow {
	// Try full cartesian-product merge: same kind/weight/target/... and the
	// actual rows cover the cartesian product of unique fields x wavelengths x
	// surface sets. This safely collapses common patterns (spot_rms over
	// fields×wavelengths, glass_role over surface sets) without losing meaning.
	fields := uniqueIntsInOrderMerit(rows, func(r MeritTermRow) int { return r.Field })
	wavelengths := uniqueFloat64sInOrderMerit(rows, func(r MeritTermRow) float64 { return r.Wavelength })
	surfaceSets := uniqueStringsInOrderMerit(rows, func(r MeritTermRow) string { return fmt.Sprint(r.SurfaceSet) })

	if len(fields)*len(wavelengths)*len(surfaceSets) == len(rows) && isMeritCartesianProduct(rows, fields, wavelengths, surfaceSets) {
		return []meritTermDisplayRow{buildMeritDisplayRow(rows[0], fields, wavelengths, surfaceSets, len(rows))}
	}

	// Fallback: merge by (field, surface_set) varying wavelength only, then by
	// (wavelength, surface_set) varying field only, then by (field,wavelength)
	// varying surface_set only. Keeps order stable.
	// 1) collapse wavelength-only variation
	type subKey struct {
		field      int
		surfaceSet string
	}
	var skeys []subKey
	sub := map[subKey][]MeritTermRow{}
	for _, r := range rows {
		sk := subKey{field: r.Field, surfaceSet: fmt.Sprint(r.SurfaceSet)}
		if _, ok := sub[sk]; !ok {
			skeys = append(skeys, sk)
		}
		sub[sk] = append(sub[sk], r)
	}
	if len(skeys) != len(rows) {
		// some wavelength collapsing happened
		collapsed := make([]MeritTermRow, 0, len(skeys))
		wlByKey := map[subKey][]float64{}
		for _, sk := range skeys {
			rs := sub[sk]
			collapsed = append(collapsed, rs[0])
			wlByKey[sk] = uniqueFloat64sInOrderMerit(rs, func(r MeritTermRow) float64 { return r.Wavelength })
		}
		// Try to further collapse field-only variation on top.
		wlList := make([][]float64, len(skeys))
		ssList := make([]string, len(skeys))
		for i, sk := range skeys {
			wlList[i] = wlByKey[sk]
			ssList[i] = sk.surfaceSet
		}
		return compressMeritCollapsed(collapsed, wlList, ssList)
	}

	// No wavelength collapse possible; try surface_set-only collapse.
	type subKey2 struct {
		field      int
		wavelength string
	}
	var sk2 []subKey2
	sub2 := map[subKey2][]MeritTermRow{}
	for _, r := range rows {
		sk := subKey2{field: r.Field, wavelength: formatTableFloat(r.Wavelength)}
		if _, ok := sub2[sk]; !ok {
			sk2 = append(sk2, sk)
		}
		sub2[sk] = append(sub2[sk], r)
	}
	if len(sk2) != len(rows) {
		var out []meritTermDisplayRow
		for _, sk := range sk2 {
			rs := sub2[sk]
			ss := uniqueStringsInOrderMerit(rs, func(r MeritTermRow) string { return fmt.Sprint(r.SurfaceSet) })
			out = append(out, buildMeritDisplayRow(rs[0], []int{rs[0].Field}, []float64{rs[0].Wavelength}, ss, len(rs)))
		}
		return out
	}

	// No compression possible; emit individually.
	out := make([]meritTermDisplayRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, buildMeritDisplayRow(r, []int{r.Field}, []float64{r.Wavelength}, []string{fmt.Sprint(r.SurfaceSet)}, 1))
	}
	return out
}

func compressMeritCollapsed(collapsed []MeritTermRow, wlList [][]float64, ssList []string) []meritTermDisplayRow {
	// Group by (surfaceSet, wavelength signature) to merge fields.
	type k2 struct {
		surfaceSet string
		wlSig      string
	}
	var keys []k2
	groups := map[k2][]MeritTermRow{}
	wls := map[k2][]float64{}
	counts := map[k2]int{}
	for i, r := range collapsed {
		wl := wlList[i]
		sig := fmt.Sprint(wl)
		k := k2{surfaceSet: ssList[i], wlSig: sig}
		if _, ok := groups[k]; !ok {
			keys = append(keys, k)
			wls[k] = wl
		}
		groups[k] = append(groups[k], r)
		counts[k] += len(wl)
	}
	// If no field merging happened either, also try surface_set merge.
	if len(keys) == len(collapsed) {
		type k3 struct {
			field int
			wlSig string
		}
		var k3s []k3
		g3 := map[k3][]MeritTermRow{}
		wl3 := map[k3][]float64{}
		count3 := map[k3]int{}
		for i, r := range collapsed {
			wl := wlList[i]
			k := k3{field: r.Field, wlSig: fmt.Sprint(wl)}
			if _, ok := g3[k]; !ok {
				k3s = append(k3s, k)
				wl3[k] = wl
			}
			g3[k] = append(g3[k], r)
			count3[k] += len(wl)
		}
		if len(k3s) != len(collapsed) {
			var out []meritTermDisplayRow
			for _, k := range k3s {
				rs := g3[k]
				ss := uniqueStringsInOrderMerit(rs, func(r MeritTermRow) string { return fmt.Sprint(r.SurfaceSet) })
				out = append(out, buildMeritDisplayRow(rs[0], []int{rs[0].Field}, wl3[k], ss, count3[k]))
			}
			return out
		}
		// nothing merged
		var out []meritTermDisplayRow
		for i, r := range collapsed {
			out = append(out, buildMeritDisplayRow(r, []int{r.Field}, wlList[i], []string{ssList[i]}, len(wlList[i])))
		}
		return out
	}

	var out []meritTermDisplayRow
	for _, k := range keys {
		rs := groups[k]
		fields := uniqueIntsInOrderMerit(rs, func(r MeritTermRow) int { return r.Field })
		out = append(out, buildMeritDisplayRow(rs[0], fields, wls[k], []string{k.surfaceSet}, counts[k]))
	}
	return out
}

func buildMeritDisplayRow(sample MeritTermRow, fields []int, wavelengths []float64, surfaceSets []string, count int) meritTermDisplayRow {
	set := sample.WavelengthSet
	if set == "" {
		set = "-"
	}
	return meritTermDisplayRow{
		Kind:        sample.Kind,
		Fields:      summarizeIntList(fields),
		Wavelengths: summarizeFloatList(wavelengths),
		Set:         set,
		Weight:      formatTableFloat(sample.Weight),
		Target:      formatTableFloat(sample.Target),
		SurfaceSet:  summarizeSurfaceSetList(surfaceSets),
		Count:       strconv.Itoa(count),
	}
}

func isMeritCartesianProduct(rows []MeritTermRow, fields []int, wavelengths []float64, surfaceSets []string) bool {
	seen := make(map[string]bool, len(rows))
	for _, r := range rows {
		k := fmt.Sprintf("%d|%v|%s", r.Field, r.Wavelength, fmt.Sprint(r.SurfaceSet))
		seen[k] = true
	}
	for _, f := range fields {
		for _, w := range wavelengths {
			for _, s := range surfaceSets {
				k := fmt.Sprintf("%d|%v|%s", f, w, s)
				if !seen[k] {
					return false
				}
			}
		}
	}
	return true
}

func uniqueIntsInOrderMerit(rows []MeritTermRow, fn func(MeritTermRow) int) []int {
	seen := map[int]bool{}
	var out []int
	for _, r := range rows {
		v := fn(r)
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

func uniqueFloat64sInOrderMerit(rows []MeritTermRow, fn func(MeritTermRow) float64) []float64 {
	seen := map[float64]bool{}
	var out []float64
	for _, r := range rows {
		v := fn(r)
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

func uniqueStringsInOrderMerit(rows []MeritTermRow, fn func(MeritTermRow) string) []string {
	seen := map[string]bool{}
	var out []string
	for _, r := range rows {
		v := fn(r)
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

func summarizeIntList(vs []int) string {
	if len(vs) == 0 {
		return "-"
	}
	if len(vs) == 1 {
		return strconv.Itoa(vs[0])
	}
	// compact contiguous range
	contiguous := true
	for i := 1; i < len(vs); i++ {
		if vs[i] != vs[i-1]+1 {
			contiguous = false
			break
		}
	}
	if contiguous {
		return fmt.Sprintf("%d-%d", vs[0], vs[len(vs)-1])
	}
	parts := make([]string, len(vs))
	for i, v := range vs {
		parts[i] = strconv.Itoa(v)
	}
	return strings.Join(parts, ",")
}

func summarizeFloatList(vs []float64) string {
	if len(vs) == 0 {
		return "-"
	}
	parts := make([]string, len(vs))
	for i, v := range vs {
		parts[i] = formatTableFloat(v)
	}
	return strings.Join(parts, ",")
}

func summarizeSurfaceSetList(ss []string) string {
	if len(ss) == 0 {
		return "-"
	}
	// ss elements are like "[1]" or "[]" or "[1 3]" from fmt.Sprint([]int)
	// Normalize: parse ints where possible for a clean display.
	var all []string
	for _, s := range ss {
		s = strings.TrimSpace(s)
		if s == "[]" || s == "" {
			continue
		}
		// fmt.Sprint([]int{1,2}) => "[1 2]"
		inner := strings.TrimSuffix(strings.TrimPrefix(s, "["), "]")
		if inner == "" {
			continue
		}
		for _, f := range strings.Fields(inner) {
			all = append(all, f)
		}
	}
	if len(all) == 0 {
		return "-"
	}
	// dedupe preserving order
	seen := map[string]bool{}
	var uniq []string
	for _, a := range all {
		if !seen[a] {
			seen[a] = true
			uniq = append(uniq, a)
		}
	}
	return "[" + strings.Join(uniq, ",") + "]"
}

// appendNumProp appends a non-zero numeric property to a key-value list.
func appendNumProp(props []propRow, name string, v float64) []propRow {
	if v != 0 {
		return append(props, propRow{Name: name, Value: formatTableFloat(v)})
	}
	return props
}

// appendIntProp appends a non-zero integer property to a key-value list.
func appendIntProp(props []propRow, name string, v int) []propRow {
	if v != 0 {
		return append(props, propRow{Name: name, Value: strconv.Itoa(v)})
	}
	return props
}

// appendStrProp appends a non-empty string property to a key-value list.
func appendStrProp(props []propRow, name, v string) []propRow {
	if v != "" {
		return append(props, propRow{Name: name, Value: v})
	}
	return props
}

// appendBoolTrueProp appends a boolean property only when it is true (unset
// boolean settings default to false and carry no information).
func appendBoolTrueProp(props []propRow, name string, v bool) []propRow {
	if v {
		return append(props, propRow{Name: name, Value: "true"})
	}
	return props
}

// appendBoolPtrProp appends a boolean property when the pointer is set.
func appendBoolPtrProp(props []propRow, name string, v *bool) []propRow {
	if v != nil {
		return append(props, propRow{Name: name, Value: strconv.FormatBool(*v)})
	}
	return props
}

// sortedFloatMapJoin renders a string→float map as sorted "k=v" pairs so the
// output is deterministic despite Go map iteration order.
func sortedFloatMapJoin(m map[string]float64) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf("%s=%s", k, formatTableFloat(m[k]))
	}
	return strings.Join(parts, ",")
}

// sortedStringKeysJoin renders the sorted keys of a string-keyed map.
func sortedStringKeysJoin[T any](m map[string]T) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return strings.Join(keys, ", ")
}

// sharedBindingsCompact renders a shared variable's bindings as a compact
// comma-joined list for table/csv cells: config:id:param with optional
// (×scale) / (+offset) suffixes when non-zero.
func sharedBindingsCompact(bindings []SharedBindingRow) string {
	parts := make([]string, 0, len(bindings))
	for _, b := range bindings {
		s := fmt.Sprintf("%s:%d:%s", b.Config, b.ID, b.Param)
		if b.Scale != 0 {
			s += fmt.Sprintf("(×%s)", formatTableFloat(b.Scale))
		}
		if b.Offset != 0 {
			s += fmt.Sprintf("(+%s)", formatTableFloat(b.Offset))
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, ", ")
}

// escapeSettings flattens the set fields of optimization.escape into
// key-value rows.
func escapeSettings(e *types.EscapeConfig) []propRow {
	var p []propRow
	p = appendIntProp(p, "Max Cycles", e.MaxCycles)
	p = appendIntProp(p, "Global Workers", e.GlobalWorkers)
	p = appendNumProp(p, "Max Seconds", e.MaxSeconds)
	p = appendNumProp(p, "Distance Threshold", e.DistanceThreshold)
	p = appendNumProp(p, "Fingerprint Distance Threshold", e.FingerprintDistanceThreshold)
	p = appendNumProp(p, "H Initial", e.HInitial)
	p = appendNumProp(p, "W Initial", e.WInitial)
	p = appendNumProp(p, "H Mult", e.HMult)
	p = appendNumProp(p, "W Mult", e.WMult)
	p = appendNumProp(p, "Escape Iter Frac", e.EscapeIterFrac)
	p = appendNumProp(p, "W Span", e.WSpan)
	p = appendNumProp(p, "Stall Window Frac", e.StallWindowFrac)
	p = appendNumProp(p, "Stall Rel Tol", e.StallRelTol)
	p = appendBoolPtrProp(p, "Stall Early Stop", e.StallEarlyStop)
	p = appendNumProp(p, "Initial Perturb", e.InitialPerturb)
	// Stream is only present when the run set it (an unset flag never writes
	// the value back), so it is reported the same way as the other pointer
	// property, Stall Early Stop.
	p = appendBoolPtrProp(p, "Stream", e.Stream)
	p = appendBoolPtrProp(p, "Hull Rescue", e.HullRescue)
	p = appendNumProp(p, "Hull Rescue Iter Frac", e.HullRescueIterFrac)
	if len(e.VariableWeights) > 0 {
		p = append(p, propRow{Name: "Variable Weights", Value: sortedFloatMapJoin(e.VariableWeights)})
	}
	return p
}

func psoSettings(pso *types.PSOConfig) []propRow {
	var p []propRow
	p = appendIntProp(p, "Swarm Size", pso.SwarmSize)
	p = appendIntProp(p, "PSO Iterations", pso.PsoIterations)
	p = appendNumProp(p, "Inertia", pso.Inertia)
	p = appendNumProp(p, "Cognitive", pso.Cognitive)
	p = appendNumProp(p, "Social", pso.Social)
	p = appendNumProp(p, "Velocity Clamp", pso.VelocityClamp)
	p = appendNumProp(p, "Init Spread", pso.InitSpread)
	p = appendNumProp(p, "Constraint Penalty", pso.ConstraintPenalty)
	// The criterion has a non-empty default, so it is reported even when the
	// document never set it — the scale the run ranked gbest on is what makes
	// two runs comparable.
	gbestRank := pso.Gbest
	if gbestRank == "" {
		gbestRank = psoopt.GbestMerit + " (default)"
	}
	p = append(p, propRow{Name: "GBest Rank", Value: gbestRank})
	// The cycle machinery is shared with `escape` and lives in the embedded
	// GlobalConfig, so it is shown as a collapsed sub-block under the method's
	// own knobs. The escape bump geometry (h_initial / w_initial / ...) is not
	// part of it and never appears here.
	g := &pso.GlobalConfig
	p = append(p, propRow{Name: "global (shared)", Value: "-"})
	p = appendIntProp(p, "  Max Cycles", g.MaxCycles)
	p = appendIntProp(p, "  Global Workers", g.GlobalWorkers)
	p = appendNumProp(p, "  Max Seconds", g.MaxSeconds)
	p = appendNumProp(p, "  Distance Threshold", g.DistanceThreshold)
	p = appendNumProp(p, "  Initial Perturb", g.InitialPerturb)
	p = appendBoolPtrProp(p, "  Stream", g.Stream)
	return p
}

// globalParamsSettings flattens the set fields of global_result.params into
// key-value rows.
func globalParamsSettings(p *types.GlobalParamsInfo) []propRow {
	var rows []propRow
	rows = appendIntProp(rows, "Max Cycles", p.MaxCycles)
	rows = appendIntProp(rows, "Global Workers", p.GlobalWorkers)
	rows = appendNumProp(rows, "Max Seconds", p.MaxSeconds)
	rows = appendNumProp(rows, "Distance Threshold", p.DistanceThreshold)
	rows = appendNumProp(rows, "Fingerprint Distance Threshold", p.FingerprintDistanceThreshold)
	rows = appendNumProp(rows, "H Initial", p.HInitial)
	rows = appendNumProp(rows, "W Initial", p.WInitial)
	rows = appendNumProp(rows, "H Mult", p.HMult)
	rows = appendNumProp(rows, "W Mult", p.WMult)
	rows = appendNumProp(rows, "Escape Iter Frac", p.EscapeIterFrac)
	rows = appendNumProp(rows, "W Span", p.WSpan)
	rows = appendNumProp(rows, "Stall Window Frac", p.StallWindowFrac)
	rows = appendNumProp(rows, "Stall Rel Tol", p.StallRelTol)
	rows = appendBoolPtrProp(rows, "Stall Early Stop", p.StallEarlyStop)
	rows = appendNumProp(rows, "Initial Perturb", p.InitialPerturb)
	if len(p.VariableWeights) > 0 {
		rows = append(rows, propRow{Name: "Variable Weights", Value: sortedFloatMapJoin(p.VariableWeights)})
	}
	return rows
}
