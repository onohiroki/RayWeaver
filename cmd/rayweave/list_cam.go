package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/onohiroki/rayweaver/internal/types"
)

// camListOutput is the structured (yaml/json) shape of `list cam`: the
// document's own sections echoed under their pipeline keys, so a script reads
// exactly the fields it would read from the document.
type camListOutput struct {
	Cam       *types.CamConfig      `json:"cam,omitempty" yaml:"cam,omitempty"`
	CamResult *types.CamResult      `json:"cam_result,omitempty" yaml:"cam_result,omitempty"`
	CamPrune  *types.CamPruneResult `json:"cam_prune,omitempty" yaml:"cam_prune,omitempty"`
}

// listCam renders the cam declaration (input.cam), the solve
// (output.cam_result) and the prune report (output.cam_prune): which airspaces
// the cam owns, which EFL every position must reach, how far the solve got and
// which airspaces a prune dropped. It never solves — a document that has not run
// `cam` yet shows its declaration and a hint.
func listCam(input types.Input, output types.Output, format string) {
	cam, res, prune := input.Cam, output.CamResult, output.CamPruneResult
	if cam == nil && res == nil && prune == nil {
		switch format {
		case "yaml":
			fmt.Println("cam: {}")
		case "json":
			fmt.Println(`{"cam":{}}`)
		default:
			fmt.Println("Cam: (no cam section or cam_result; run 'cam' first)")
		}
		return
	}

	switch format {
	case "yaml", "json":
		emitListOutput(format, camListOutput{Cam: cam, CamResult: res, CamPrune: prune})
	case "csv":
		writeCamCSV(cam, res, prune)
	default:
		writeCamTable(cam, res, prune)
	}
}

// camDeclarationProps flattens the cam declaration into key-value rows. Only the
// set values appear, matching the section's omitempty semantics (the image
// plane, the solver controls and the airspace bounds are all resolved by the
// solve and written back, so a solved document shows them).
func camDeclarationProps(cam *types.CamConfig) []propRow {
	var p []propRow
	if len(cam.Surfaces) > 0 {
		p = append(p, propRow{Name: "Surfaces", Value: fmt.Sprintf("%v", cam.Surfaces)})
	}
	p = appendIntProp(p, "Image Plane", cam.ImagePlane)
	p = appendNumProp(p, "Image Plane Z", cam.ImagePlaneZ)
	p = appendBoolPtrProp(p, "Hold Image Plane", cam.HoldImagePlane)
	p = appendIntProp(p, "Max Iterations", cam.MaxIterations)
	p = appendNumProp(p, "Tolerance", cam.Tolerance)
	p = appendNumProp(p, "Motion Weight", cam.MotionWeight)
	p = appendNumProp(p, "Min Airspace", cam.MinAirspace)
	p = appendNumProp(p, "Max Airspace", cam.MaxAirspace)
	p = appendBoolTrueProp(p, "Infer", cam.Infer)
	return p
}

// camPruneProps flattens the prune report into key-value rows. Applied is
// always shown: `applied: false` is the report of a reduction that was not
// possible, and its Reason explains why.
func camPruneProps(p *types.CamPruneResult) []propRow {
	props := []propRow{{Name: "Applied", Value: strconv.FormatBool(p.Applied)}}
	props = appendStrProp(props, "Mode", p.Mode)
	props = appendStrProp(props, "Reason", p.Reason)
	if len(p.Surfaces) > 0 {
		props = append(props, propRow{Name: "Surfaces", Value: fmt.Sprintf("%v", p.Surfaces)})
	}
	return props
}

// printCamProps renders one key-value block of `list cam`. It leaves no blank
// line after the table, so the caller controls the spacing between blocks.
func printCamProps(title string, props []propRow) {
	fmt.Println(title)
	cols := []tableColumn{
		{header: "Property"},
		{header: "Value", right: true},
	}
	for _, p := range props {
		cols[0].cells = append(cols[0].cells, p.Name)
		cols[1].cells = append(cols[1].cells, p.Value)
	}
	fmt.Print(renderTable(cols))
}

// writeCamTable renders the cam report as text tables.
func writeCamTable(cam *types.CamConfig, res *types.CamResult, prune *types.CamPruneResult) {
	first := true
	sep := func() {
		if !first {
			fmt.Println()
		}
		first = false
	}

	if cam != nil {
		sep()
		props := camDeclarationProps(cam)
		if len(props) == 0 {
			fmt.Println("Cam: (bare cam section)")
		} else {
			printCamProps("Cam:", props)
		}
		if len(cam.Targets) > 0 {
			if len(props) > 0 {
				fmt.Println()
			}
			fmt.Println("Cam Targets:")
			cols := []tableColumn{
				{header: "Config"},
				{header: "EFL[mm]", right: true},
			}
			for _, t := range cam.Targets {
				cols[0].cells = append(cols[0].cells, t.Config)
				cols[1].cells = append(cols[1].cells, formatTableFloat(t.EFL))
			}
			fmt.Print(renderTable(cols))
		}
	}

	if res != nil {
		sep()
		printCamProps("Cam Result:", []propRow{
			{Name: "Image Plane Z", Value: formatTableFloat(res.ImagePlaneZ)},
			{Name: "Wavelength", Value: formatTableFloat(res.Wavelength)},
			{Name: "Converged", Value: strconv.FormatBool(res.Converged)},
		})
		if len(res.Configs) > 0 {
			fmt.Println()
			fmt.Println("Cam Positions:")
			cols := []tableColumn{
				{header: "Config"},
				{header: "EFL Target", right: true},
				{header: "EFL", right: true},
				{header: "Plane Z", right: true},
				{header: "Focus Δ", right: true},
				{header: "EFL Δ", right: true},
				{header: "Plane Δ", right: true},
				{header: "Iters", right: true},
				{header: "OK"},
			}
			hasAirspaces := false
			for _, c := range res.Configs {
				if len(c.Airspaces) > 0 {
					hasAirspaces = true
				}
				cols[0].cells = append(cols[0].cells, c.Config)
				cols[1].cells = append(cols[1].cells, formatTableFloat(c.EFLTarget))
				cols[2].cells = append(cols[2].cells, formatTableFloat(c.EFL))
				cols[3].cells = append(cols[3].cells, formatTableFloat(c.ImagePlaneZ))
				cols[4].cells = append(cols[4].cells, formatTableFloat(c.ResidualFocus))
				cols[5].cells = append(cols[5].cells, formatTableFloat(c.ResidualEFL))
				cols[6].cells = append(cols[6].cells, formatTableFloat(c.ResidualImagePlane))
				cols[7].cells = append(cols[7].cells, strconv.Itoa(c.Iterations))
				cols[8].cells = append(cols[8].cells, strconv.FormatBool(c.Converged))
			}
			fmt.Print(renderTable(cols))

			if hasAirspaces {
				fmt.Println()
				fmt.Println("Cam Airspaces:")
				airCols := []tableColumn{
					{header: "Config"},
					{header: "Surface", right: true},
					{header: "From", right: true},
					{header: "To", right: true},
					{header: "Delta", right: true},
				}
				for _, c := range res.Configs {
					for _, a := range c.Airspaces {
						airCols[0].cells = append(airCols[0].cells, c.Config)
						airCols[1].cells = append(airCols[1].cells, strconv.Itoa(a.Surface))
						airCols[2].cells = append(airCols[2].cells, formatTableFloat(a.From))
						airCols[3].cells = append(airCols[3].cells, formatTableFloat(a.To))
						airCols[4].cells = append(airCols[4].cells, formatTableFloat(a.Delta))
					}
				}
				fmt.Print(renderTable(airCols))
			}
		}
		if len(res.Strokes) > 0 {
			fmt.Println()
			fmt.Println("Cam Strokes:")
			cols := make([]tableColumn, 0, 1+len(res.Strokes[0].Values))
			cols = append(cols, tableColumn{header: "Surface", right: true})
			for _, v := range res.Strokes[0].Values {
				cols = append(cols, tableColumn{header: v.Config, right: true})
			}
			for _, s := range res.Strokes {
				cells := make([]string, len(cols))
				cells[0] = strconv.Itoa(s.Surface)
				for i := 1; i < len(cols); i++ {
					cells[i] = "-"
					if i-1 < len(s.Values) {
						cells[i] = formatTableFloat(s.Values[i-1].Thickness)
					}
				}
				for i := range cols {
					cols[i].cells = append(cols[i].cells, cells[i])
				}
			}
			fmt.Print(renderTable(cols))
		}
	} else if cam != nil && prune == nil {
		sep()
		fmt.Println("Cam Result: (no cam_result; run 'cam' first)")
	}

	if prune != nil {
		sep()
		printCamProps("Cam Prune:", camPruneProps(prune))
		if len(prune.Dropped) > 0 {
			fmt.Println()
			fmt.Println("Cam Prune Dropped:")
			cols := []tableColumn{
				{header: "Surface", right: true},
				{header: "Fixed[mm]", right: true},
			}
			for _, d := range prune.Dropped {
				fixed := "-"
				if d.FixedThickness != 0 {
					fixed = formatTableFloat(d.FixedThickness)
				}
				cols[0].cells = append(cols[0].cells, strconv.Itoa(d.Surface))
				cols[1].cells = append(cols[1].cells, fixed)
			}
			fmt.Print(renderTable(cols))
		}
	}
}

// printCamPropsCSV renders one key-value block of `list cam --format csv`.
func printCamPropsCSV(title string, props []propRow) {
	fmt.Println(title)
	fmt.Println("property,value")
	for _, p := range props {
		fmt.Println(strings.Join(quoteCSV([]string{p.Name, p.Value}), ","))
	}
}

// writeCamCSV renders the cam report as CSV blocks, one block per section.
func writeCamCSV(cam *types.CamConfig, res *types.CamResult, prune *types.CamPruneResult) {
	first := true
	sep := func() {
		if !first {
			fmt.Println()
		}
		first = false
	}
	f := func(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }

	if cam != nil {
		sep()
		printCamPropsCSV("Cam:", camDeclarationProps(cam))
		if len(cam.Targets) > 0 {
			sep()
			fmt.Println("Cam Targets:")
			fmt.Println("config,efl")
			for _, t := range cam.Targets {
				fmt.Println(strings.Join(quoteCSV([]string{t.Config, f(t.EFL)}), ","))
			}
		}
	}

	if res != nil {
		sep()
		printCamPropsCSV("Cam Result:", []propRow{
			{Name: "Image Plane Z", Value: f(res.ImagePlaneZ)},
			{Name: "Wavelength", Value: f(res.Wavelength)},
			{Name: "Converged", Value: strconv.FormatBool(res.Converged)},
		})
		if len(res.Configs) > 0 {
			sep()
			fmt.Println("Cam Positions:")
			fmt.Println("config,efl_target,efl,image_plane_z,focus_z,residual_efl_mm,residual_focus_mm,residual_image_plane_mm,iterations,converged")
			for _, c := range res.Configs {
				fmt.Println(strings.Join(quoteCSV([]string{
					c.Config, f(c.EFLTarget), f(c.EFL), f(c.ImagePlaneZ), f(c.FocusZ),
					f(c.ResidualEFL), f(c.ResidualFocus), f(c.ResidualImagePlane),
					strconv.Itoa(c.Iterations), strconv.FormatBool(c.Converged),
				}), ","))
			}
		}
		hasAirspaces := false
		for _, c := range res.Configs {
			if len(c.Airspaces) > 0 {
				hasAirspaces = true
				break
			}
		}
		if hasAirspaces {
			sep()
			fmt.Println("Cam Airspaces:")
			fmt.Println("config,surface,from,to,delta")
			for _, c := range res.Configs {
				for _, a := range c.Airspaces {
					fmt.Println(strings.Join(quoteCSV([]string{
						c.Config, strconv.Itoa(a.Surface), f(a.From), f(a.To), f(a.Delta),
					}), ","))
				}
			}
		}
		if len(res.Strokes) > 0 {
			sep()
			fmt.Println("Cam Strokes:")
			header := []string{"surface"}
			for _, v := range res.Strokes[0].Values {
				header = append(header, v.Config)
			}
			fmt.Println(strings.Join(quoteCSV(header), ","))
			for _, s := range res.Strokes {
				cells := []string{strconv.Itoa(s.Surface)}
				for i := 0; i < len(header)-1; i++ {
					cell := ""
					if i < len(s.Values) {
						cell = f(s.Values[i].Thickness)
					}
					cells = append(cells, cell)
				}
				fmt.Println(strings.Join(quoteCSV(cells), ","))
			}
		}
	} else if cam != nil && prune == nil {
		sep()
		fmt.Println("Cam Result: (no cam_result; run 'cam' first)")
	}

	if prune != nil {
		sep()
		printCamPropsCSV("Cam Prune:", camPruneProps(prune))
		if len(prune.Dropped) > 0 {
			sep()
			fmt.Println("Cam Prune Dropped:")
			fmt.Println("surface,fixed_thickness")
			for _, d := range prune.Dropped {
				fixed := ""
				if d.FixedThickness != 0 {
					fixed = f(d.FixedThickness)
				}
				fmt.Println(strings.Join(quoteCSV([]string{strconv.Itoa(d.Surface), fixed}), ","))
			}
		}
	}
}
