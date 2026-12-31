package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/onohiroki/rayweaver/internal/types"
)

// listRays renders the ray trace results from the Output's results[] section,
// the ray definitions that produced them, and the full chief-grid survival
// counts. When summaryOnly is false (default), per-surface detail is shown
// whenever the results contain surface data. definitions adds the
// Ray Definitions table (the rendered tables always carry Chief Grids when the
// document has chief_rays).
func listRays(output types.Output, summaryOnly bool, format string, definitions bool) {
	// Filter out empty result slots (trace pre-allocates len(rayList) zero-value
	// entries then appends the real results).
	results := make([]types.RayResult, 0, len(output.Results))
	for _, r := range output.Results {
		if r.ID != "" || r.OPLTotal != 0 || len(r.Surfaces) > 0 {
			results = append(results, r)
		}
	}
	var defs []RayDefinitionRow
	if definitions {
		defs = buildRayDefinitions(output)
	}
	grids := buildChiefGridRows(output)
	if len(results) == 0 {
		if len(defs) == 0 && len(grids) == 0 {
			switch format {
			case "yaml", "json":
				emitEmptyList(format, "summary")
			default:
				fmt.Println("Rays: (no ray results)")
			}
			return
		}
		switch format {
		case "yaml", "json":
			emitListOutput(format, raysListOutput{Summary: []RaySummaryRow{}, Definitions: defs, ChiefGrids: grids})
		case "csv":
			if len(defs) > 0 {
				printRayDefinitionsCSV(defs)
				fmt.Println()
			}
			if len(grids) > 0 {
				printChiefGridsCSV(grids)
			}
		default:
			if len(defs) > 0 {
				printRayDefinitions(defs)
				fmt.Println()
			}
			fmt.Println("Rays: (no ray results)")
			if len(grids) > 0 {
				fmt.Println()
				printChiefGrids(grids)
			}
		}
		return
	}

	summary := buildRaySummaryRows(results)
	var details []RayDetailRow
	if !summaryOnly {
		details = buildRayDetailRows(results)
	}

	switch format {
	case "yaml", "json":
		out := raysListOutput{Summary: summary, Details: details, ChiefGrids: grids}
		if definitions {
			out.Definitions = defs
		}
		emitListOutput(format, out)
	case "csv":
		if len(defs) > 0 {
			printRayDefinitionsCSV(defs)
			fmt.Println()
		}
		fmt.Println("Ray Summary:")
		fmt.Println("id,wavelength,opl_total,intensity_s,intensity_p,tcum_s,tcum_p,surfaces,transmitted,missed,error")
		for _, r := range summary {
			cells := []string{
				r.ID,
				strconv.FormatFloat(r.Wavelength, 'g', -1, 64),
				strconv.FormatFloat(r.OPLTotal, 'g', -1, 64),
				strconv.FormatFloat(r.IntensityS, 'g', -1, 64),
				strconv.FormatFloat(r.IntensityP, 'g', -1, 64),
				strconv.FormatFloat(r.TcumS, 'g', -1, 64),
				strconv.FormatFloat(r.TcumP, 'g', -1, 64),
				strconv.Itoa(r.Surfaces),
				strconv.Itoa(r.Transmitted),
				strconv.Itoa(r.Missed),
				r.Error,
			}
			fmt.Println(strings.Join(quoteCSV(cells), ","))
		}
		if len(grids) > 0 {
			fmt.Println()
			printChiefGridsCSV(grids)
		}
		if len(details) > 0 {
			fmt.Println()
			fmt.Println("Ray Detail:")
			fmt.Println("ray_id,surface_id,position_x,position_y,position_z,segment_mm,direction_x,direction_y,direction_z,interaction,thickness,opl,intensity_s,intensity_p,intensity_rs,intensity_rp,jones_re_ex,jones_im_ex,jones_re_ey,jones_im_ey,tcum_s,tcum_p,angle_of_incidence,n1,n2,rs,rp,ts,tp,coating_rs,coating_rp,coating_ts,coating_tp,effective_diameter,aperture_margin,error_code")
			for _, r := range details {
				cells := []string{
					r.RayID,
					strconv.Itoa(r.SurfaceID),
					strconv.FormatFloat(r.Position[0], 'g', -1, 64),
					strconv.FormatFloat(r.Position[1], 'g', -1, 64),
					strconv.FormatFloat(r.Position[2], 'g', -1, 64),
				}
				cells = appendOptionalFloat(cells, r.SegmentMM)
				cells = append(cells,
					strconv.FormatFloat(r.Direction[0], 'g', -1, 64),
					strconv.FormatFloat(r.Direction[1], 'g', -1, 64),
					strconv.FormatFloat(r.Direction[2], 'g', -1, 64),
					r.Interaction,
					strconv.FormatFloat(r.Thickness, 'g', -1, 64),
					strconv.FormatFloat(r.OPL, 'g', -1, 64),
					strconv.FormatFloat(r.IntensityS, 'g', -1, 64),
					strconv.FormatFloat(r.IntensityP, 'g', -1, 64),
				)
				cells = appendOptionalFloat(cells, r.IntensityRs)
				cells = appendOptionalFloat(cells, r.IntensityRp)
				cells = append(cells,
					strconv.FormatFloat(real(r.Jones.Ex), 'g', -1, 64),
					strconv.FormatFloat(imag(r.Jones.Ex), 'g', -1, 64),
					strconv.FormatFloat(real(r.Jones.Ey), 'g', -1, 64),
					strconv.FormatFloat(imag(r.Jones.Ey), 'g', -1, 64),
					strconv.FormatFloat(r.TcumS, 'g', -1, 64),
					strconv.FormatFloat(r.TcumP, 'g', -1, 64),
				)
				cells = appendOptionalFloat(cells, r.AngleOfIncidence)
				cells = appendOptionalFloat(cells, r.N1)
				cells = appendOptionalFloat(cells, r.N2)
				cells = appendOptionalFloat(cells, r.Rs)
				cells = appendOptionalFloat(cells, r.Rp)
				cells = appendOptionalFloat(cells, r.Ts)
				cells = appendOptionalFloat(cells, r.Tp)
				cells = appendOptionalFloat(cells, r.CoatingRs)
				cells = appendOptionalFloat(cells, r.CoatingRp)
				cells = appendOptionalFloat(cells, r.CoatingTs)
				cells = appendOptionalFloat(cells, r.CoatingTp)
				cells = appendOptionalFloat(cells, r.EffectiveDiameter)
				cells = appendOptionalFloat(cells, r.ApertureMargin)
				cells = append(cells, r.ErrorCode)
				fmt.Println(strings.Join(quoteCSV(cells), ","))
			}
		}
	default: // "table"
		if len(defs) > 0 {
			printRayDefinitions(defs)
			fmt.Println()
		}
		fmt.Println("Ray Summary:")
		cols := []tableColumn{
			{header: "ID"},
			{header: "λ[mm]"},
			{header: "OPL[mm]", right: true},
			{header: "Is", right: true},
			{header: "Ip", right: true},
			{header: "Tcum s", right: true},
			{header: "Tcum p", right: true},
			{header: "Surf", right: true},
			{header: "Tx", right: true},
			{header: "Miss", right: true},
			{header: "Error"},
		}
		for _, r := range summary {
			cols[0].cells = append(cols[0].cells, r.ID)
			cols[1].cells = append(cols[1].cells, formatTableFloat(r.Wavelength))
			cols[2].cells = append(cols[2].cells, formatTableFloat(r.OPLTotal))
			cols[3].cells = append(cols[3].cells, formatTableFloat(r.IntensityS))
			cols[4].cells = append(cols[4].cells, formatTableFloat(r.IntensityP))
			cols[5].cells = append(cols[5].cells, formatTableFloat(r.TcumS))
			cols[6].cells = append(cols[6].cells, formatTableFloat(r.TcumP))
			cols[7].cells = append(cols[7].cells, strconv.Itoa(r.Surfaces))
			cols[8].cells = append(cols[8].cells, strconv.Itoa(r.Transmitted))
			cols[9].cells = append(cols[9].cells, strconv.Itoa(r.Missed))
			cols[10].cells = append(cols[10].cells, r.Error)
		}
		fmt.Print(renderTable(cols))

		if len(grids) > 0 {
			fmt.Println()
			printChiefGrids(grids)
		}

		if len(details) > 0 {
			seen := map[string]bool{}
			for _, r := range summary {
				if seen[r.ID] {
					continue
				}
				seen[r.ID] = true
				var rayDetails []RayDetailRow
				for _, d := range details {
					if d.RayID == r.ID {
						rayDetails = append(rayDetails, d)
					}
				}
				fmt.Printf("\nDetail — %s:\n", r.ID)
				printRayDetailTable(rayDetails)
			}
		}
	}
}

// buildRaySummaryRows builds the summary rows from RayResult slice.
func buildRaySummaryRows(results []types.RayResult) []RaySummaryRow {
	rows := make([]RaySummaryRow, 0, len(results))
	for _, r := range results {
		row := RaySummaryRow{
			ID:         r.ID,
			Wavelength: r.Wavelength,
			OPLTotal:   r.OPLTotal,
			IntensityS: r.IntensityS,
			IntensityP: r.IntensityP,
			Surfaces:   len(r.Surfaces),
			Error:      r.Error,
		}
		// Final cumulative transmittance: multiply each surface's single-surface
		// intensity transmittance (intensity 1 at the object plane; surface 0 and
		// ideal mirrors contribute 1 and are skipped).
		var cumS, cumP float64 = 1, 1
		for _, s := range r.Surfaces {
			switch s.Interaction {
			case types.Transmit:
				row.Transmitted++
			case types.Missed:
				row.Missed++
			}
			if s.SurfaceID != 0 && s.IntensityS > 0 && s.IntensityS <= 1 {
				cumS *= s.IntensityS
				cumP *= s.IntensityP
			}
		}
		row.TcumS = cumS
		row.TcumP = cumP
		rows = append(rows, row)
	}
	return rows
}

// buildRayDetailRows builds the flattened per-surface detail rows.
func buildRayDetailRows(results []types.RayResult) []RayDetailRow {
	var rows []RayDetailRow
	for _, r := range results {
		rayID := r.ID
		if rayID == "" {
			rayID = "unnamed"
		}
		// Cumulative transmittance from the entrance (incident intensity = 1):
		// multiply each surface's single-surface intensity transmittance.
		var cumS, cumP float64 = 1, 1
		var prevPos *types.Vec3
		for _, s := range r.Surfaces {
			row := RayDetailRow{
				RayID:       rayID,
				SurfaceID:   s.SurfaceID,
				Position:    [3]float64{s.Position.X, s.Position.Y, s.Position.Z},
				Direction:   [3]float64{s.Direction.X, s.Direction.Y, s.Direction.Z},
				Interaction: string(s.Interaction),
				Thickness:   s.Thickness,
				OPL:         s.OPL,
				IntensityS:  s.IntensityS,
				IntensityP:  s.IntensityP,
				Jones:       s.Jones,
				ErrorCode:   s.ErrorCode,
			}
			if prevPos != nil {
				seg := s.Position.Subtract(*prevPos).Length()
				row.SegmentMM = &seg
			}
			pos := s.Position
			prevPos = &pos
			// Surface 0 (object plane) and ideal fold mirrors have intensity 1
			// (no transmittance to accumulate); only accumulate physical
			// refractive surfaces.
			if s.SurfaceID != 0 && s.IntensityS > 0 && s.IntensityS <= 1 {
				cumS *= s.IntensityS
				cumP *= s.IntensityP
			}
			row.TcumS = cumS
			row.TcumP = cumP
			if s.IntensityRs != nil {
				v := *s.IntensityRs
				row.IntensityRs = &v
			}
			if s.IntensityRp != nil {
				v := *s.IntensityRp
				row.IntensityRp = &v
			}
			if s.AngleOfIncidence != nil {
				v := *s.AngleOfIncidence
				row.AngleOfIncidence = &v
			}
			if s.N1 != nil {
				v := *s.N1
				row.N1 = &v
			}
			if s.N2 != nil {
				v := *s.N2
				row.N2 = &v
			}
			if s.Rs != nil {
				v := *s.Rs
				row.Rs = &v
			}
			if s.Rp != nil {
				v := *s.Rp
				row.Rp = &v
			}
			if s.Ts != nil {
				v := *s.Ts
				row.Ts = &v
			}
			if s.Tp != nil {
				v := *s.Tp
				row.Tp = &v
			}
			if s.CoatingRs != nil {
				v := *s.CoatingRs
				row.CoatingRs = &v
			}
			if s.CoatingRp != nil {
				v := *s.CoatingRp
				row.CoatingRp = &v
			}
			if s.CoatingTs != nil {
				v := *s.CoatingTs
				row.CoatingTs = &v
			}
			if s.CoatingTp != nil {
				v := *s.CoatingTp
				row.CoatingTp = &v
			}
			if s.EffectiveDiameter > 0 {
				v := s.EffectiveDiameter
				m := s.ApertureMargin
				row.EffectiveDiameter = &v
				row.ApertureMargin = &m
			}
			rows = append(rows, row)
		}
	}
	return rows
}

// printRayDetailTable renders one ray's per-surface detail as a table.
func printRayDetailTable(rayDetails []RayDetailRow) {
	if len(rayDetails) == 0 {
		return
	}
	detailCols := []tableColumn{
		{header: "Surf", right: true},
		{header: "x", right: true},
		{header: "y", right: true},
		{header: "z", right: true},
		{header: "Seg[mm]", right: true},
		{header: "dx", right: true},
		{header: "dy", right: true},
		{header: "dz", right: true},
		{header: "Interact"},
		{header: "OPL[mm]", right: true},
		{header: "Is", right: true},
		{header: "Ip", right: true},
		{header: "Jones"},
		{header: "Tcum s", right: true},
		{header: "Tcum p", right: true},
	}
	hasDetail := false
	for i := range rayDetails {
		if rayDetails[i].AngleOfIncidence != nil || rayDetails[i].N1 != nil {
			hasDetail = true
			break
		}
	}
	if hasDetail {
		detailCols = append(detailCols,
			tableColumn{header: "Irs", right: true},
			tableColumn{header: "Irp", right: true},
			tableColumn{header: "θ[°]", right: true},
			tableColumn{header: "n1", right: true},
			tableColumn{header: "n2", right: true},
			tableColumn{header: "Rs", right: true},
			tableColumn{header: "Rp", right: true},
			tableColumn{header: "Ts", right: true},
			tableColumn{header: "Tp", right: true},
		)
	}
	hasAperture := false
	for i := range rayDetails {
		if rayDetails[i].EffectiveDiameter != nil {
			hasAperture = true
			break
		}
	}
	apertureIdx := -1
	if hasAperture {
		apertureIdx = len(detailCols)
		detailCols = append(detailCols,
			tableColumn{header: "Eff.Ø[mm]", right: true},
			tableColumn{header: "Margin[mm]", right: true},
		)
	}
	hasErr := false
	for i := range rayDetails {
		if rayDetails[i].ErrorCode != "" {
			hasErr = true
			break
		}
	}
	errIdx := -1
	if hasErr {
		errIdx = len(detailCols)
		detailCols = append(detailCols, tableColumn{header: "Err"})
	}
	for _, d := range rayDetails {
		detailCols[0].cells = append(detailCols[0].cells, strconv.Itoa(d.SurfaceID))
		detailCols[1].cells = append(detailCols[1].cells, formatTableFloat(d.Position[0]))
		detailCols[2].cells = append(detailCols[2].cells, formatTableFloat(d.Position[1]))
		detailCols[3].cells = append(detailCols[3].cells, formatTableFloat(d.Position[2]))
		detailCols[4].cells = appendOptionalFloatCells(detailCols[4].cells, d.SegmentMM)
		detailCols[5].cells = append(detailCols[5].cells, formatTableFloat(d.Direction[0]))
		detailCols[6].cells = append(detailCols[6].cells, formatTableFloat(d.Direction[1]))
		detailCols[7].cells = append(detailCols[7].cells, formatTableFloat(d.Direction[2]))
		detailCols[8].cells = append(detailCols[8].cells, d.Interaction)
		detailCols[9].cells = append(detailCols[9].cells, formatTableFloat(d.OPL))
		detailCols[10].cells = append(detailCols[10].cells, formatTableFloat(d.IntensityS))
		detailCols[11].cells = append(detailCols[11].cells, formatTableFloat(d.IntensityP))
		detailCols[12].cells = append(detailCols[12].cells, formatJones(d.Jones))
		detailCols[13].cells = append(detailCols[13].cells, formatTableFloat(d.TcumS))
		detailCols[14].cells = append(detailCols[14].cells, formatTableFloat(d.TcumP))
		if hasDetail {
			detailCols[15].cells = appendOptionalFloatCells(detailCols[15].cells, d.IntensityRs)
			detailCols[16].cells = appendOptionalFloatCells(detailCols[16].cells, d.IntensityRp)
			detailCols[17].cells = appendOptionalFloatCells(detailCols[17].cells, d.AngleOfIncidence)
			detailCols[18].cells = appendOptionalFloatCells(detailCols[18].cells, d.N1)
			detailCols[19].cells = appendOptionalFloatCells(detailCols[19].cells, d.N2)
			detailCols[20].cells = appendOptionalFloatCells(detailCols[20].cells, d.Rs)
			detailCols[21].cells = appendOptionalFloatCells(detailCols[21].cells, d.Rp)
			detailCols[22].cells = appendOptionalFloatCells(detailCols[22].cells, d.Ts)
			detailCols[23].cells = appendOptionalFloatCells(detailCols[23].cells, d.Tp)
		}
		if hasAperture {
			detailCols[apertureIdx].cells = appendOptionalFloatCells(detailCols[apertureIdx].cells, d.EffectiveDiameter)
			detailCols[apertureIdx+1].cells = appendOptionalFloatCells(detailCols[apertureIdx+1].cells, d.ApertureMargin)
		}
		if hasErr {
			detailCols[errIdx].cells = append(detailCols[errIdx].cells, d.ErrorCode)
		}
	}
	fmt.Print(renderTable(detailCols))
}

// chiefRayID returns the synthetic id trace assigns to a chief_rays entry.
func chiefRayID(fieldAngle float64) string {
	return fmt.Sprintf("chief_%.0fdeg", fieldAngle)
}

// buildRayDefinitions lists the document's declared rays and chief rays with
// the results[] entries they produced. Per-config ray sections win when the
// document is a multi-config chief output (the same precedence trace uses).
func buildRayDefinitions(output types.Output) []RayDefinitionRow {
	traced := make(map[string]bool, len(output.Results))
	for _, r := range output.Results {
		if r.ID != "" {
			traced[r.ID] = true
		}
	}
	var rows []RayDefinitionRow
	add := func(rayInput *types.RayInput, chief []types.ChiefRayResult, prefix, config string) {
		if rayInput != nil {
			for _, r := range rayInput.Rays {
				row := RayDefinitionRow{
					Source:     prefix + "rays[]",
					Config:     config,
					ID:         r.ID,
					Kind:       "ray",
					Wavelength: r.Wavelength,
					Origin:     [3]float64{r.Initial.Origin.X, r.Initial.Origin.Y, r.Initial.Origin.Z},
					Direction:  [3]float64{r.Initial.Direction.X, r.Initial.Direction.Y, r.Initial.Direction.Z},
					Path:       append([]int(nil), r.Path...),
					Lenient:    r.Lenient,
					Traced:     traced[r.ID],
				}
				if r.Aim != nil {
					aim := [3]float64{r.Aim.X, r.Aim.Y, r.Aim.Z}
					row.Aim = &aim
				}
				if r.PassThrough != nil {
					pt := *r.PassThrough
					row.PassThrough = &pt
				}
				rows = append(rows, row)
			}
		}
		for i := range chief {
			cr := chief[i]
			id := chiefRayID(cr.FieldAngle)
			idx, angle := i, cr.FieldAngle
			row := RayDefinitionRow{
				Source:     fmt.Sprintf("%schief_rays[%d]", prefix, i),
				Config:     config,
				ID:         id,
				Kind:       "chief",
				FieldIndex: &idx,
				FieldAngle: &angle,
				Wavelength: cr.ChiefRay.Wavelength,
				Origin:     [3]float64{cr.ChiefRay.Initial.Origin.X, cr.ChiefRay.Initial.Origin.Y, cr.ChiefRay.Initial.Origin.Z},
				Direction:  [3]float64{cr.ChiefRay.Initial.Direction.X, cr.ChiefRay.Initial.Direction.Y, cr.ChiefRay.Initial.Direction.Z},
				Path:       append([]int(nil), cr.ChiefRay.Path...),
				Lenient:    cr.ChiefRay.Lenient,
				Traced:     traced[id],
			}
			if cr.ChiefRay.Aim != nil {
				aim := [3]float64{cr.ChiefRay.Aim.X, cr.ChiefRay.Aim.Y, cr.ChiefRay.Aim.Z}
				row.Aim = &aim
			}
			if cr.ChiefRay.PassThrough != nil {
				pt := *cr.ChiefRay.PassThrough
				row.PassThrough = &pt
			}
			rows = append(rows, row)
		}
	}
	hasPerConfig := false
	for i := range output.Configs {
		if output.Configs[i].Rays != nil || len(output.Configs[i].ChiefRays) > 0 {
			hasPerConfig = true
			break
		}
	}
	if hasPerConfig {
		for i := range output.Configs {
			cfg := &output.Configs[i]
			add(cfg.Rays, cfg.ChiefRays, fmt.Sprintf("configs[%s].", cfg.ID), cfg.ID)
		}
	} else {
		add(output.Rays, output.ChiefRays, "", "")
	}
	return rows
}

// buildChiefGridRows summarises each chief field's full prescribed-grid
// survival and miss breakdown from chief_rays[].
func buildChiefGridRows(output types.Output) []ChiefGridRow {
	var rows []ChiefGridRow
	add := func(chief []types.ChiefRayResult, config string) {
		for i := range chief {
			cr := chief[i]
			total, traced := cr.PrescribedTotal, cr.PrescribedTraced
			if total <= 0 && cr.SpotStats != nil {
				total, traced = cr.SpotStats.TotalRays, cr.SpotStats.TracedRays
			}
			if total <= 0 {
				continue
			}
			row := ChiefGridRow{
				Config:     config,
				Field:      i,
				FieldAngle: cr.FieldAngle,
				Traced:     traced,
				Total:      total,
				Missed:     total - traced,
			}
			if row.Missed < 0 {
				row.Missed = 0
			}
			if cr.SpotStats != nil {
				for _, d := range cr.SpotStats.MissedDetails {
					row.Details = append(row.Details, ChiefGridMiss{ErrorCode: d.ErrorCode, Surface: d.Surface, Count: d.Count})
				}
			}
			if len(row.Details) == 0 && len(cr.GridPoints) > 0 {
				type missKey struct {
					code    string
					surface int
				}
				counts := map[missKey]int{}
				var order []missKey
				for _, gp := range cr.GridPoints {
					if gp.ImageX != nil && gp.ImageY != nil && gp.ErrorCode == "" {
						continue
					}
					code := gp.ErrorCode
					if code == "" {
						code = "unknown"
					}
					k := missKey{code: code, surface: gp.ErrorSurface}
					if counts[k] == 0 {
						order = append(order, k)
					}
					counts[k]++
				}
				sort.SliceStable(order, func(a, b int) bool {
					if counts[order[a]] != counts[order[b]] {
						return counts[order[a]] > counts[order[b]]
					}
					return order[a].surface < order[b].surface
				})
				for _, k := range order {
					row.Details = append(row.Details, ChiefGridMiss{ErrorCode: k.code, Surface: k.surface, Count: counts[k]})
				}
			}
			rows = append(rows, row)
		}
	}
	hasPerConfig := false
	for i := range output.Configs {
		if len(output.Configs[i].ChiefRays) > 0 {
			hasPerConfig = true
			break
		}
	}
	if hasPerConfig {
		for i := range output.Configs {
			add(output.Configs[i].ChiefRays, output.Configs[i].ID)
		}
	} else {
		add(output.ChiefRays, "")
	}
	return rows
}

func formatRayVec(v [3]float64) string {
	return fmt.Sprintf("[%s, %s, %s]", formatTableFloat(v[0]), formatTableFloat(v[1]), formatTableFloat(v[2]))
}

func formatPassThrough(p *types.PassThroughTarget) string {
	if p == nil {
		return "-"
	}
	return fmt.Sprintf("surface %d [%s, %s]", p.Surface, formatTableFloat(p.Coordinate.X), formatTableFloat(p.Coordinate.Y))
}

func formatGridDetails(details []ChiefGridMiss) string {
	if len(details) == 0 {
		return "-"
	}
	parts := make([]string, 0, len(details))
	for _, d := range details {
		var where string
		if d.Surface > 0 {
			where = fmt.Sprintf("surface %d ", d.Surface)
		}
		parts = append(parts, fmt.Sprintf("%s%s ×%d", where, d.ErrorCode, d.Count))
	}
	return strings.Join(parts, "; ")
}

func printRayDefinitions(defs []RayDefinitionRow) {
	if len(defs) == 0 {
		return
	}
	hasConfig, hasAim, hasPT := false, false, false
	for _, d := range defs {
		if d.Config != "" {
			hasConfig = true
		}
		if d.Aim != nil {
			hasAim = true
		}
		if d.PassThrough != nil {
			hasPT = true
		}
	}
	fmt.Println("Ray Definitions:")
	cols := []tableColumn{
		{header: "Source"},
		{header: "ID"},
	}
	if hasConfig {
		cols = append(cols, tableColumn{header: "Config"})
	}
	cols = append(cols,
		tableColumn{header: "Field", right: true},
		tableColumn{header: "Angle[deg]", right: true},
		tableColumn{header: "λ[mm]", right: true},
		tableColumn{header: "Origin"},
		tableColumn{header: "Direction"},
	)
	if hasAim {
		cols = append(cols, tableColumn{header: "Aim"})
	}
	if hasPT {
		cols = append(cols, tableColumn{header: "Pass-through"})
	}
	cols = append(cols,
		tableColumn{header: "Path"},
		tableColumn{header: "Lenient"},
		tableColumn{header: "Traced"},
	)
	for _, d := range defs {
		fieldCell, angleCell := "-", "-"
		if d.FieldIndex != nil {
			fieldCell = strconv.Itoa(*d.FieldIndex)
		}
		if d.FieldAngle != nil {
			angleCell = formatTableFloat(*d.FieldAngle)
		}
		pathCell := "-"
		if len(d.Path) > 0 {
			pathCell = fmt.Sprint(d.Path)
		}
		tracedCell := "no"
		if d.Traced {
			tracedCell = "yes"
		}
		cols[0].cells = append(cols[0].cells, d.Source)
		cols[1].cells = append(cols[1].cells, d.ID)
		idx := 2
		if hasConfig {
			cfgCell := d.Config
			if cfgCell == "" {
				cfgCell = "-"
			}
			cols[idx].cells = append(cols[idx].cells, cfgCell)
			idx++
		}
		cols[idx].cells = append(cols[idx].cells, fieldCell)
		cols[idx+1].cells = append(cols[idx+1].cells, angleCell)
		cols[idx+2].cells = append(cols[idx+2].cells, formatTableFloat(d.Wavelength))
		cols[idx+3].cells = append(cols[idx+3].cells, formatRayVec(d.Origin))
		cols[idx+4].cells = append(cols[idx+4].cells, formatRayVec(d.Direction))
		idx += 5
		if hasAim {
			aimCell := "-"
			if d.Aim != nil {
				aimCell = formatRayVec(*d.Aim)
			}
			cols[idx].cells = append(cols[idx].cells, aimCell)
			idx++
		}
		if hasPT {
			cols[idx].cells = append(cols[idx].cells, formatPassThrough(d.PassThrough))
			idx++
		}
		cols[idx].cells = append(cols[idx].cells, pathCell)
		cols[idx+1].cells = append(cols[idx+1].cells, strconv.FormatBool(d.Lenient))
		cols[idx+2].cells = append(cols[idx+2].cells, tracedCell)
	}
	fmt.Print(renderTable(cols))
}

func printRayDefinitionsCSV(defs []RayDefinitionRow) {
	fmt.Println("Ray Definitions:")
	fmt.Println("source,config,id,kind,field_index,field_angle,wavelength,origin_x,origin_y,origin_z,direction_x,direction_y,direction_z,aim_x,aim_y,aim_z,pass_through_surface,pass_through_x,pass_through_y,pass_through_z,path,lenient,traced")
	for _, d := range defs {
		field, angle := "", ""
		if d.FieldIndex != nil {
			field = strconv.Itoa(*d.FieldIndex)
		}
		if d.FieldAngle != nil {
			angle = strconv.FormatFloat(*d.FieldAngle, 'g', -1, 64)
		}
		cells := []string{
			d.Source, d.Config, d.ID, d.Kind, field, angle,
			strconv.FormatFloat(d.Wavelength, 'g', -1, 64),
			strconv.FormatFloat(d.Origin[0], 'g', -1, 64),
			strconv.FormatFloat(d.Origin[1], 'g', -1, 64),
			strconv.FormatFloat(d.Origin[2], 'g', -1, 64),
			strconv.FormatFloat(d.Direction[0], 'g', -1, 64),
			strconv.FormatFloat(d.Direction[1], 'g', -1, 64),
			strconv.FormatFloat(d.Direction[2], 'g', -1, 64),
		}
		if d.Aim != nil {
			cells = append(cells,
				strconv.FormatFloat(d.Aim[0], 'g', -1, 64),
				strconv.FormatFloat(d.Aim[1], 'g', -1, 64),
				strconv.FormatFloat(d.Aim[2], 'g', -1, 64))
		} else {
			cells = append(cells, "", "", "")
		}
		if d.PassThrough != nil {
			cells = append(cells,
				strconv.Itoa(d.PassThrough.Surface),
				strconv.FormatFloat(d.PassThrough.Coordinate.X, 'g', -1, 64),
				strconv.FormatFloat(d.PassThrough.Coordinate.Y, 'g', -1, 64),
				strconv.FormatFloat(d.PassThrough.Coordinate.Z, 'g', -1, 64))
		} else {
			cells = append(cells, "", "", "", "")
		}
		cells = append(cells,
			fmt.Sprint(d.Path),
			strconv.FormatBool(d.Lenient),
			strconv.FormatBool(d.Traced),
		)
		fmt.Println(strings.Join(quoteCSV(cells), ","))
	}
}

func printChiefGrids(rows []ChiefGridRow) {
	if len(rows) == 0 {
		return
	}
	hasConfig := false
	for _, r := range rows {
		if r.Config != "" {
			hasConfig = true
			break
		}
	}
	fmt.Println("Chief Grids:")
	cols := []tableColumn{}
	if hasConfig {
		cols = append(cols, tableColumn{header: "Config"})
	}
	cols = append(cols,
		tableColumn{header: "Field", right: true},
		tableColumn{header: "Angle[deg]", right: true},
		tableColumn{header: "Traced", right: true},
		tableColumn{header: "Total", right: true},
		tableColumn{header: "Missed", right: true},
		tableColumn{header: "Details"},
	)
	for _, r := range rows {
		idx := 0
		if hasConfig {
			cfgCell := r.Config
			if cfgCell == "" {
				cfgCell = "-"
			}
			cols[0].cells = append(cols[0].cells, cfgCell)
			idx++
		}
		cols[idx].cells = append(cols[idx].cells, strconv.Itoa(r.Field))
		cols[idx+1].cells = append(cols[idx+1].cells, formatTableFloat(r.FieldAngle))
		cols[idx+2].cells = append(cols[idx+2].cells, strconv.Itoa(r.Traced))
		cols[idx+3].cells = append(cols[idx+3].cells, strconv.Itoa(r.Total))
		cols[idx+4].cells = append(cols[idx+4].cells, strconv.Itoa(r.Missed))
		cols[idx+5].cells = append(cols[idx+5].cells, formatGridDetails(r.Details))
	}
	fmt.Print(renderTable(cols))
}

func printChiefGridsCSV(rows []ChiefGridRow) {
	if len(rows) == 0 {
		return
	}
	fmt.Println("Chief Grids:")
	fmt.Println("config,field,field_angle,traced,total,missed,details")
	for _, r := range rows {
		cells := []string{
			r.Config,
			strconv.Itoa(r.Field),
			strconv.FormatFloat(r.FieldAngle, 'g', -1, 64),
			strconv.Itoa(r.Traced),
			strconv.Itoa(r.Total),
			strconv.Itoa(r.Missed),
			formatGridDetails(r.Details),
		}
		fmt.Println(strings.Join(quoteCSV(cells), ","))
	}
}

// formatJones renders a Jones vector as two complex numbers "reEx±imExi
// reEy±imEyi" (matching the YAML component order [ReEx, ImEx, ReEy, ImEy]).
func formatJones(j types.JonesVector) string {
	return formatComplexPart(real(j.Ex), imag(j.Ex)) + " " + formatComplexPart(real(j.Ey), imag(j.Ey))
}

// formatComplexPart renders "re±imi" with a sign-aware imaginary term.
func formatComplexPart(re, im float64) string {
	sign := "+"
	if im < 0 {
		sign = "-"
		im = -im
	}
	return formatTableFloat(re) + sign + formatTableFloat(im) + "i"
}

// appendOptionalFloat appends a float cell (formatted or "-") to a CSV cell slice.
func appendOptionalFloat(cells []string, v *float64) []string {
	if v != nil {
		return append(cells, strconv.FormatFloat(*v, 'g', -1, 64))
	}
	return append(cells, "")
}

// appendOptionalFloatCells appends a float cell to table column cells.
func appendOptionalFloatCells(cells []string, v *float64) []string {
	if v != nil {
		return append(cells, formatTableFloat(*v))
	}
	return append(cells, "-")
}
