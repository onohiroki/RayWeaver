package graph

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// PSFField is one computed PSF grid (one field, wavelength or spectral curve,
// and polarization) with the summary values shown in its panel header.
type PSFField struct {
	Index          int
	Angle          float64
	ImageHeightMM  float64
	HasImageHeight bool
	WavelengthMM   float64
	SpectralCurve  string
	Polarization   string
	Strehl         float64
	FWHMX, FWHMY   float64
	AiryRadius     float64
	PeakValue      float64
	Grid           PSFGrid
}

// PSFGrid is the image-plane sampling of one PSF: a square (or rectangular)
// intensity grid whose lower-left corner is (X0, Y0) with cell size DX, DY
// (mm). Intensity is row-major with row 0 at Y0.
type PSFGrid struct {
	NX, NY         int
	X0, Y0, DX, DY float64
	Intensity      []float64
}

// PSF builds the vertically stacked PSF map sheet: one square pseudo-colour
// panel per PSF result, ordered like spot diagrams from the largest image
// height (or field angle) at the top down to the field centre at the bottom.
func PSF(fields []PSFField, opts Options) (*Graph, error) {
	if len(fields) == 0 {
		return nil, fmt.Errorf("no PSF results to draw")
	}
	sorted := append([]PSFField(nil), fields...)
	allHeights := true
	for i := range sorted {
		if !sorted[i].HasImageHeight {
			allHeights = false
			break
		}
	}
	orderKey := func(f PSFField) float64 {
		if allHeights {
			return f.ImageHeightMM
		}
		return math.Abs(f.Angle)
	}
	sort.SliceStable(sorted, func(i, j int) bool {
		ai, aj := orderKey(sorted[i]), orderKey(sorted[j])
		if math.Abs(ai-aj) > 1e-9 {
			return ai > aj
		}
		// Within one field: shorter wavelengths first, polychromatic (0) last.
		wi, wj := sorted[i].WavelengthMM, sorted[j].WavelengthMM
		if (wi <= 0) != (wj <= 0) {
			return wj <= 0
		}
		if math.Abs(wi-wj) > 1e-12 {
			return wi < wj
		}
		if sorted[i].SpectralCurve != sorted[j].SpectralCurve {
			return sorted[i].SpectralCurve < sorted[j].SpectralCurve
		}
		return sorted[i].Polarization < sorted[j].Polarization
	})

	g := &Graph{
		Kind:     KindPSF,
		Title:    "Point spread functions",
		Subtitle: opts.heading() + " | pseudo-colour | intensity normalised per panel",
		Width:    opts.width(),
		Columns:  1,
		Colorbar: &Colorbar{Label: "normalized intensity", Min: 0, Max: 1},
		Meta:     map[string]string{"graph": string(KindPSF)},
	}

	for _, f := range sorted {
		grid := f.Grid
		if grid.NX <= 0 || grid.NY <= 0 {
			return nil, fmt.Errorf("field %d: PSF grid has no dimensions", f.Index+1)
		}
		if len(grid.Intensity) != grid.NX*grid.NY {
			return nil, fmt.Errorf("field %d: PSF intensity has %d values, want %d×%d", f.Index+1, len(grid.Intensity), grid.NX, grid.NY)
		}
		maxVal := 0.0
		for _, v := range grid.Intensity {
			if v > maxVal && !math.IsNaN(v) && !math.IsInf(v, 0) {
				maxVal = v
			}
		}
		if maxVal <= 0 {
			return nil, fmt.Errorf("field %d: PSF has no positive intensity", f.Index+1)
		}
		norm := make([]float64, len(grid.Intensity))
		for i, v := range grid.Intensity {
			if v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
				continue
			}
			norm[i] = v / maxVal
		}
		// Show coordinates relative to the grid centre in µm, like spot maps.
		halfW := float64(grid.NX) * grid.DX * 1000 / 2
		halfH := float64(grid.NY) * grid.DY * 1000 / 2
		hm := &Heatmap{
			NX: grid.NX, NY: grid.NY,
			X0: -halfW, Y0: -halfH,
			DX: grid.DX * 1000, DY: grid.DY * 1000,
			Values: norm,
			Min:    0, Max: 1,
		}
		xAxis := Axis{
			Label: "x", Unit: "um",
			Min: -halfW, Max: halfW,
			Ticks: linearTicks(-halfW, halfW, 4),
		}
		yAxis := Axis{
			Label: "y", Unit: "um",
			Min: -halfH, Max: halfH,
			Ticks: linearTicks(-halfH, halfH, 4),
		}
		g.Panels = append(g.Panels, Panel{
			Title:   fmt.Sprintf("Field %d: %s", f.Index+1, formatAngle(f.Angle)),
			Note:    psfPanelNote(f),
			XAxis:   xAxis,
			YAxis:   yAxis,
			Heatmap: hm,
			Square:  true,
		})
	}
	return g, nil
}

func psfPanelNote(f PSFField) string {
	var parts []string
	switch {
	case f.SpectralCurve != "":
		parts = append(parts, f.SpectralCurve)
	case f.WavelengthMM > 0:
		parts = append(parts, wavelengthNM(f.WavelengthMM))
	}
	if f.Polarization != "" {
		parts = append(parts, f.Polarization)
	}
	if f.Strehl > 0 {
		parts = append(parts, fmt.Sprintf("Strehl %.3f", f.Strehl))
	}
	return strings.Join(parts, " | ")
}
