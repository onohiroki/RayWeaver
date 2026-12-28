package analysis

import (
	"fmt"
	"math"

	"github.com/onohiroki/rayweaver/internal/ray"
	"github.com/onohiroki/rayweaver/internal/types"
)

func tracePath(surfaces []types.Surface) []int {
	path := []int{0}
	for _, s := range surfaces {
		if s.ID > 0 {
			path = append(path, s.ID)
		}
	}
	return path
}

func surfaceIndexByID(surfaces []types.Surface, id int) int {
	for i := range surfaces {
		if surfaces[i].ID == id {
			return i
		}
	}
	return -1
}

func (c Context) localAt(surfaceID int, p types.Vec3) (float64, float64) {
	idx := surfaceIndexByID(c.System.Surfaces, surfaceID)
	if idx < 0 {
		return p.X, p.Y
	}
	s := c.System.Surfaces[idx]
	if s.GlobalToLocal == (types.Mat4{}) {
		return p.X, p.Y
	}
	l := s.GlobalToLocal.MultiplyPoint(p)
	return l.X, l.Y
}

// traceDetail retraces one launched ray with per-surface incidence details.
func (c Context) traceDetail(wavelength float64, origin, direction types.Vec3) (types.RayResult, bool) {
	engine := ray.NewEngine(c.Glass, nil)
	r := types.Ray{
		Wavelength: wavelength,
		Initial:    types.RayState{Origin: origin, Direction: direction},
		Path:       tracePath(c.System.Surfaces),
		Jones:      c.Polarization,
		Lenient:    true,
	}
	tr := engine.TraceRay(r, c.System.Surfaces, true)
	return tr, len(tr.Surfaces) > 0
}

type FootprintOptions struct {
	SurfaceID int
	NumRays   int
	GridType  types.GridType
}

// Footprint records where rays from every field and wavelength land on a
// selected surface, in that surface's local coordinates.
func Footprint(c Context, opts FootprintOptions) (*types.FootprintAnalysis, error) {
	targetID := opts.SurfaceID
	if targetID <= 0 {
		if len(c.System.Surfaces) == 0 {
			return nil, fmt.Errorf("no surfaces")
		}
		targetID = c.System.Surfaces[len(c.System.Surfaces)-1].ID
	}
	idx := surfaceIndexByID(c.System.Surfaces, targetID)
	if idx < 0 {
		return nil, fmt.Errorf("surface %d not found", targetID)
	}
	grid := opts.GridType
	if grid == "" {
		grid = types.GridSquare
	}
	numRays := opts.NumRays
	if numRays <= 0 {
		numRays = c.NumRays
	}
	if numRays <= 0 {
		numRays = 128
	}
	out := &types.FootprintAnalysis{
		SurfaceID:        targetID,
		ApertureRadiusMM: c.System.Surfaces[idx].ReportDiameter() / 2,
	}
	for _, wl := range c.wavelengths() {
		rows := c.chiefs(c.Fields, wl, numRays, true, grid, nil, 0, 0)
		for i, res := range rows {
			name := ""
			if i < len(c.Fields) {
				name = fmt.Sprintf("%g", c.Fields[i].Angle)
			}
			_ = name
			f := types.FootprintField{FieldAngle: res.FieldAngle, Wavelength: wl}
			for _, gp := range res.GridPoints {
				if gp.Direction == (types.Vec3{}) {
					continue
				}
				tr, _ := c.traceDetail(wl, gp.Origin, gp.Direction)
				for _, sr := range tr.Surfaces {
					if sr.SurfaceID != targetID {
						continue
					}
					x, y := c.localAt(targetID, sr.Position)
					if math.IsNaN(x) || math.IsNaN(y) {
						continue
					}
					intensity := 0.5 * (sr.IntensityS + sr.IntensityP)
					clipped := sr.ErrorCode != "" || intensity <= 0
					f.Points = append(f.Points, types.FootprintPoint{
						X: x, Y: y, Intensity: intensity, Clipped: clipped,
					})
					if r := math.Hypot(x, y); r > out.MaxRadiusMM {
						out.MaxRadiusMM = r
					}
					break
				}
			}
			out.Fields = append(out.Fields, f)
		}
	}
	return out, nil
}
