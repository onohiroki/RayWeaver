package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/onohiroki/rayweaver/internal/chief"
	"github.com/onohiroki/rayweaver/internal/constraint"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/types"
)

// listGaps renders the geometric clearance of every adjacent surface pair in
// the selected config: glass edge thickness and element-to-element rim gap.
// A pair with min_gap_mm < 0 has crossing surfaces; crossing_radius_mm is the
// first height where the axial clearance reaches zero.
func listGaps(input types.Input, gc *glass.Catalog, format, configFlag string) {
	cfg := selectedConfig(&input, configFlag)
	if cfg == nil {
		switch format {
		case "yaml", "json":
			emitEmptyList(format, "gaps")
		default:
			fmt.Println("Gaps:")
			fmt.Println("(no gaps)")
		}
		return
	}

	// Resolve the selected config's stop/EPD for pairs without declared
	// diameters. This is geometry-only (declared rims already have HMax), and
	// a malformed/missing chief section simply leaves the pair at its vertex.
	stopSurface, epd := 0, 0.0
	if input.Chief != nil {
		if p := cfg.EffectivePupil(input.Chief); p != nil && p.Mode == types.PupilModeApertureStop {
			stopSurface = p.StopSurface
		}
		if a := cfg.EffectiveAperture(input.Chief); a != nil {
			wl := types.DefaultWavelength
			if input.Chief.ReferenceWavelength > 0 {
				wl = input.Chief.ReferenceWavelength
			}
			if d, err := chief.ApertureDiameter(a, cfg.Surfaces, wl, gc); err == nil {
				epd = d
			}
		}
	}

	gaps := constraint.SurfaceGaps(cfg.Surfaces, gc, stopSurface, epd)
	rows := make([]GapListRow, 0, len(gaps))
	for _, g := range gaps {
		row := GapListRow{
			Front:          g.Front,
			Back:           g.Back,
			Kind:           string(g.Kind),
			VertexGapMM:    g.VertexGap,
			MinGapMM:       g.Gap,
			MinAtRadiusMM:  g.Radius,
			MaxRadiusMM:    g.HMax,
			CrossingRadius: g.CrossRadius,
			Crossed:        g.Gap < 0,
		}
		rows = append(rows, row)
	}

	switch format {
	case "yaml", "json":
		emitListOutput(format, gapsListOutput{Gaps: rows})
	case "csv":
		fmt.Println("Gaps:")
		fmt.Println("front_surface,back_surface,kind,vertex_gap_mm,min_gap_mm,min_at_radius_mm,max_radius_mm,crossing_radius_mm,crossed")
		for _, r := range rows {
			cells := []string{
				strconv.Itoa(r.Front),
				strconv.Itoa(r.Back),
				r.Kind,
				strconv.FormatFloat(r.VertexGapMM, 'g', -1, 64),
				strconv.FormatFloat(r.MinGapMM, 'g', -1, 64),
				strconv.FormatFloat(r.MinAtRadiusMM, 'g', -1, 64),
				strconv.FormatFloat(r.MaxRadiusMM, 'g', -1, 64),
			}
			cells = appendOptionalFloat(cells, r.CrossingRadius)
			cells = append(cells, strconv.FormatBool(r.Crossed))
			fmt.Println(strings.Join(quoteCSV(cells), ","))
		}
	default:
		fmt.Println("Gaps:")
		if len(rows) == 0 {
			fmt.Println("(no gaps)")
			return
		}
		cols := []tableColumn{
			{header: "Front", right: true},
			{header: "Back", right: true},
			{header: "Kind"},
			{header: "Vertex[mm]", right: true},
			{header: "MinGap[mm]", right: true},
			{header: "AtR[mm]", right: true},
			{header: "HMax[mm]", right: true},
			{header: "CrossR[mm]", right: true},
			{header: "Status"},
		}
		for _, r := range rows {
			status := "OK"
			if r.Crossed {
				status = "CROSSED"
			}
			crossCell := "-"
			if r.CrossingRadius != nil {
				crossCell = formatTableFloat(*r.CrossingRadius)
			}
			cols[0].cells = append(cols[0].cells, strconv.Itoa(r.Front))
			cols[1].cells = append(cols[1].cells, strconv.Itoa(r.Back))
			cols[2].cells = append(cols[2].cells, r.Kind)
			cols[3].cells = append(cols[3].cells, formatTableFloat(r.VertexGapMM))
			cols[4].cells = append(cols[4].cells, formatTableFloat(r.MinGapMM))
			cols[5].cells = append(cols[5].cells, formatTableFloat(r.MinAtRadiusMM))
			cols[6].cells = append(cols[6].cells, formatTableFloat(r.MaxRadiusMM))
			cols[7].cells = append(cols[7].cells, crossCell)
			cols[8].cells = append(cols[8].cells, status)
		}
		fmt.Print(renderTable(cols))
	}
}
