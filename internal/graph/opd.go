package graph

import (
	"fmt"
	"math"
	"sort"

	"github.com/onohiroki/rayweaver/internal/types"
)

// WavefrontField is one wavefront result (field × wavelength × polarization)
// with its sampled residual OPD map on the reference surface.
type WavefrontField struct {
	Index          int
	Angle          float64
	ImageHeightMM  float64
	HasImageHeight bool
	WavelengthMM   float64
	Polarization   string
	// RMSMM, PVMM and Strehl are the wavefront statistics from the analysis
	// (OPD values in mm, as reported in wavefront_result).
	RMSMM  float64
	PVMM   float64
	Strehl float64
	Grid   WavefrontGrid
}

// WavefrontGrid is the interpolated residual-OPD map over the pupil on the
// reference surface. X0/Y0/DX/DY are in mm; OPD is row-major (row 0 at Y0) in
// mm and NaN outside the sampled pupil hull.
type WavefrontGrid struct {
	NX, NY         int
	X0, Y0, DX, DY float64
	OPD            []float64
}

// OPD builds the OPD line-graph sheet: meridional (Y slice) and sagittal
// (X slice) residual OPD through the pupil centre against the normalized
// pupil coordinate, one row of panels per field (latest field angle first).
func OPD(fields []WavefrontField, opts Options) (*Graph, error) {
	if len(fields) == 0 {
		return nil, fmt.Errorf("no wavefront results to draw")
	}
	sorted := append([]WavefrontField(nil), fields...)
	sort.SliceStable(sorted, func(i, j int) bool {
		ai, aj := math.Abs(sorted[i].Angle), math.Abs(sorted[j].Angle)
		if math.Abs(ai-aj) > 1e-9 {
			return ai > aj
		}
		return sorted[i].WavelengthMM < sorted[j].WavelengthMM
	})

	g := &Graph{
		Kind:     KindOPD,
		Title:    "OPD",
		Subtitle: opts.heading() + " | residual OPD (waves) | x = normalized pupil | slices through the pupil centre",
		Width:    opts.width(),
		Columns:  2,
		Meta:     map[string]string{"graph": string(KindOPD)},
	}

	type opdPanelData struct {
		f        WavefrontField
		mer, sag []Point
		baseNote string
	}
	var pdata []opdPanelData
	sharedMax := 0.0
	for _, f := range sorted {
		mer, sag, maxAbs, err := opdProfiles(f, opts.WavelengthMM)
		if err != nil {
			return nil, err
		}
		sharedMax = math.Max(sharedMax, maxAbs)
		wl := opdWavelength(f.WavelengthMM, opts.WavelengthMM)
		rmsWaves := 0.0
		if f.RMSMM > 0 {
			rmsWaves = f.RMSMM / wl
		}
		baseNote := fmt.Sprintf("%s | Strehl %.3f", wavelengthNM(wl), f.Strehl)
		if f.RMSMM > 0 {
			baseNote += fmt.Sprintf(" | RMS %.3g λ", rmsWaves)
		}
		pdata = append(pdata, opdPanelData{f: f, mer: mer, sag: sag, baseNote: baseNote})
	}
	// All OPD line panels share one Y scale (waves).
	sharedY := symmetricAxis(sharedMax, "", "waves")
	for _, pd := range pdata {
		f := pd.f
		addPanel := func(suffix, orientation string, pts []Point) {
			panel := Panel{
				Title: fmt.Sprintf("Field %d: %s — %s", f.Index+1, formatAngle(f.Angle), suffix),
				XAxis: Axis{
					Label: "normalized pupil", Min: -1, Max: 1,
					Ticks: linearTicks(-1, 1, 4),
				},
				YAxis: sharedY,
			}
			limit := 0.0
			if len(pts) >= 2 {
				panel.Series = []Series{{
					Label: orientation + " OPD", Color: ColorMeridional, Width: 1.8, Points: pts,
				}}
				for _, p := range pts {
					limit = math.Max(limit, math.Abs(p.Y))
				}
			}
			if limit > 0 {
				panel.Note = fmt.Sprintf("%s | max %.3g λ", pd.baseNote, limit)
			} else {
				panel.Note = pd.baseNote + " | no OPD data"
			}
			g.Panels = append(g.Panels, panel)
		}
		addPanel("meridional OPD", "meridional", pd.mer)
		addPanel("sagittal OPD", "sagittal", pd.sag)
	}
	return g, nil
}

// OPDMap builds the vertically stacked pseudo-colour residual-OPD maps: one
// square panel per wavefront result, ordered like spot/PSF panels from the
// largest image height (or field angle) at the top down to the field centre.
func OPDMap(fields []WavefrontField, opts Options) (*Graph, error) {
	if len(fields) == 0 {
		return nil, fmt.Errorf("no wavefront results to draw")
	}
	sorted := append([]WavefrontField(nil), fields...)
	allHeights := true
	for i := range sorted {
		if !sorted[i].HasImageHeight {
			allHeights = false
			break
		}
	}
	orderKey := func(f WavefrontField) float64 {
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
		wi, wj := sorted[i].WavelengthMM, sorted[j].WavelengthMM
		if (wi <= 0) != (wj <= 0) {
			return wj <= 0
		}
		if math.Abs(wi-wj) > 1e-12 {
			return wi < wj
		}
		return sorted[i].Polarization < sorted[j].Polarization
	})

	g := &Graph{
		Kind:     KindOPDMap,
		Title:    "OPD maps",
		Subtitle: opts.heading() + " | residual OPD (waves) | pseudo-colour | normalised per panel",
		Width:    opts.width(),
		Columns:  1,
		Colorbar: &Colorbar{Label: "OPD / panel max", Min: -1, Max: 1, Palette: HeatmapDiverging},
		Meta:     map[string]string{"graph": string(KindOPDMap)},
	}
	mapLimit := 0.0

	for _, f := range sorted {
		grid := f.Grid
		if grid.NX <= 0 || grid.NY <= 0 {
			return nil, fmt.Errorf("field %d: wavefront map has no dimensions", f.Index+1)
		}
		if len(grid.OPD) != grid.NX*grid.NY {
			return nil, fmt.Errorf("field %d: OPD map has %d values, want %d×%d", f.Index+1, len(grid.OPD), grid.NX, grid.NY)
		}
		wl := opdWavelength(f.WavelengthMM, opts.WavelengthMM)
		maxAbs := 0.0
		waves := make([]float64, len(grid.OPD))
		for i, v := range grid.OPD {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				waves[i] = math.NaN()
				continue
			}
			// Reference surface OPD is in mm; display in waves of this field's
			// wavelength.
			w := v / wl
			waves[i] = w
			if a := math.Abs(w); a > maxAbs {
				maxAbs = a
			}
		}
		if maxAbs <= 0 {
			maxAbs = 1
		}
		norm := make([]float64, len(waves))
		for i, w := range waves {
			if math.IsNaN(w) {
				norm[i] = math.NaN()
				continue
			}
			v := w / maxAbs
			if v < -1 {
				v = -1
			}
			if v > 1 {
				v = 1
			}
			norm[i] = v
		}
		halfW := float64(grid.NX) * grid.DX / 2 // mm
		halfH := float64(grid.NY) * grid.DY / 2
		hm := &Heatmap{
			NX: grid.NX, NY: grid.NY,
			X0: -halfW, Y0: -halfH,
			DX: grid.DX, DY: grid.DY,
			Values:  norm,
			Min:     -1,
			Max:     1,
			Palette: HeatmapDiverging,
		}
		// Keep equal x/y units: the pupil footprint is foreshortened on the
		// curved reference surface for off-axis fields, so use the larger half
		// extent for both axes and leave the map in its true proportions.
		limit := math.Max(halfW, halfH)
		if limit > mapLimit {
			mapLimit = limit
		}
		xAxis := Axis{
			Label: "x", Unit: "mm",
			Min: -limit, Max: limit,
			Ticks: linearTicks(-limit, limit, 4),
		}
		yAxis := Axis{
			Label: "y", Unit: "mm",
			Min: -limit, Max: limit,
			Ticks: linearTicks(-limit, limit, 4),
		}
		noteParts := []string{wavelengthNM(wl)}
		if f.Polarization != "" && f.Polarization != string(types.PolRCP) {
			noteParts = append(noteParts, f.Polarization)
		}
		noteParts = append(noteParts, fmt.Sprintf("Strehl %.3f", f.Strehl))
		if f.RMSMM > 0 {
			noteParts = append(noteParts, fmt.Sprintf("RMS %.3g λ", f.RMSMM/wl))
		}
		if f.PVMM > 0 {
			noteParts = append(noteParts, fmt.Sprintf("PV %.3g λ", f.PVMM/wl))
		}
		noteParts = append(noteParts, fmt.Sprintf("max ±%.3g λ", maxAbs))
		g.Panels = append(g.Panels, Panel{
			Title:   fmt.Sprintf("Field %d: %s", f.Index+1, formatAngle(f.Angle)),
			Note:    joinNote(noteParts),
			XAxis:   xAxis,
			YAxis:   yAxis,
			Heatmap: hm,
			Square:  true,
		})
	}
	// All map panels share one spatial axis range (mm).
	if mapLimit > 0 {
		sharedAxis := Axis{
			Label: "x", Unit: "mm",
			Min: -mapLimit, Max: mapLimit,
			Ticks: linearTicks(-mapLimit, mapLimit, 4),
		}
		sharedYAxis := Axis{
			Label: "y", Unit: "mm",
			Min: -mapLimit, Max: mapLimit,
			Ticks: linearTicks(-mapLimit, mapLimit, 4),
		}
		for i := range g.Panels {
			g.Panels[i].XAxis = sharedAxis
			g.Panels[i].YAxis = sharedYAxis
		}
	}
	return g, nil
}

func joinNote(parts []string) string {
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += " | "
		}
		out += p
	}
	return out
}

func opdWavelength(wl, fallback float64) float64 {
	if wl <= 0 {
		wl = fallback
	}
	if wl <= 0 {
		wl = types.DefaultWavelength
	}
	return wl
}

// opdProfiles extracts the meridional (vertical Y slice) and sagittal
// (horizontal X slice) OPD curves through the pupil centre. Returned points
// are (normalized pupil, OPD waves). The slices are bilinearly interpolated
// at the exact grid centre when the center falls between cells.
func opdProfiles(f WavefrontField, fallbackWL float64) (mer, sag []Point, maxAbs float64, err error) {
	g := f.Grid
	if g.NX <= 0 || g.NY <= 0 {
		return nil, nil, 0, fmt.Errorf("field %d: wavefront map has no dimensions", f.Index+1)
	}
	if len(g.OPD) != g.NX*g.NY {
		return nil, nil, 0, fmt.Errorf("field %d: OPD map has %d values, want %d×%d", f.Index+1, len(g.OPD), g.NX, g.NY)
	}
	wl := opdWavelength(f.WavelengthMM, fallbackWL)
	scale := 1.0 / wl
	xc := g.X0 + float64(g.NX)*g.DX/2
	yc := g.Y0 + float64(g.NY)*g.DY/2

	// Sagittal slice: y = pupil centre, scan x.
	fcy := float64(g.NY)/2 - 0.5
	j0 := int(math.Floor(fcy))
	if j0 < 0 {
		j0 = 0
	}
	if j0 >= g.NY {
		j0 = g.NY - 1
	}
	j1 := j0 + 1
	fy := fcy - float64(j0)
	if j1 >= g.NY {
		j1 = j0
		fy = 0
	}
	for i := 0; i < g.NX; i++ {
		v0 := g.OPD[j0*g.NX+i]
		v1 := v0
		if fy > 0 {
			v1 = g.OPD[j1*g.NX+i]
		}
		v, ok := opdPair(v0, v1, fy)
		if !ok {
			continue
		}
		sag = append(sag, Point{X: g.X0 + (float64(i)+0.5)*g.DX - xc, Y: v * scale})
	}

	// Meridional slice: x = pupil centre, scan y.
	fcx := float64(g.NX)/2 - 0.5
	i0 := int(math.Floor(fcx))
	if i0 < 0 {
		i0 = 0
	}
	if i0 >= g.NX {
		i0 = g.NX - 1
	}
	i1 := i0 + 1
	fx := fcx - float64(i0)
	if i1 >= g.NX {
		i1 = i0
		fx = 0
	}
	for j := 0; j < g.NY; j++ {
		v0 := g.OPD[j*g.NX+i0]
		v1 := v0
		if fx > 0 {
			v1 = g.OPD[j*g.NX+i1]
		}
		v, ok := opdPair(v0, v1, fx)
		if !ok {
			continue
		}
		mer = append(mer, Point{X: g.Y0 + (float64(j)+0.5)*g.DY - yc, Y: v * scale})
	}

	maxR := 0.0
	for _, pts := range [][]Point{sag, mer} {
		for _, p := range pts {
			maxR = math.Max(maxR, math.Abs(p.X))
			maxAbs = math.Max(maxAbs, math.Abs(p.Y))
		}
	}
	if maxR <= 0 {
		maxR = 1
	}
	for i := range sag {
		sag[i].X /= maxR
	}
	for i := range mer {
		mer[i].X /= maxR
	}
	sort.SliceStable(sag, func(i, j int) bool { return sag[i].X < sag[j].X })
	sort.SliceStable(mer, func(i, j int) bool { return mer[i].X < mer[j].X })
	return mer, sag, maxAbs, nil
}

func opdPair(v0, v1, frac float64) (float64, bool) {
	if math.IsNaN(v0) || math.IsInf(v0, 0) {
		return 0, false
	}
	if frac <= 0 {
		return v0, true
	}
	if math.IsNaN(v1) || math.IsInf(v1, 0) {
		return 0, false
	}
	return v0 + frac*(v1-v0), true
}
