package analysis

import (
	"fmt"
	"math"

	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

type AngleVsHeightOptions struct {
	SurfaceID int
	Mode      string // "field" or "pupil"
	Axis      string // "y" or "x"
	NumRays   int
	Rings     int
	Spokes    int
}

// AngleVsHeight reports the ray height on a selected surface and the incidence
// angle there. In field mode the chief ray is scanned over fields; in pupil
// mode the pupil axis is scanned at each field. The selected surface may be a
// DOE / holographic / phase surface, whose diffraction order is recorded.
func AngleVsHeight(c Context, opts AngleVsHeightOptions) (*types.AngleVsHeightAnalysis, error) {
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
	mode := opts.Mode
	if mode == "" {
		mode = "field"
	}
	if mode != "field" && mode != "pupil" {
		return nil, fmt.Errorf("angle-vs-height mode must be field or pupil (got %q)", mode)
	}
	axis := opts.Axis
	if axis == "" {
		axis = "y"
	}
	if axis != "x" && axis != "y" {
		return nil, fmt.Errorf("angle-vs-height axis must be x or y (got %q)", axis)
	}
	surf := c.System.Surfaces[idx]
	diffractive := surf.Holographic != nil || len(surf.PhaseCoefficients) > 0 || surf.Type == types.PhaseFresnel
	order := 0
	if diffractive {
		order = surf.DiffractionOrder
		if order == 0 {
			order = 1
		}
	}
	out := &types.AngleVsHeightAnalysis{
		SurfaceID: targetID, Mode: mode, Axis: axis,
		Diffractive: diffractive, DiffractionOrder: order,
	}
	addPoint := func(wl, fieldAngle, px, py, height, aoi, outgoing float64) {
		out.Points = append(out.Points, types.AngleVsHeightPoint{
			FieldAngle: fieldAngle, Wavelength: wl, PupilX: px, PupilY: py,
			HeightMM: height, IncidentAngleDeg: aoi, OutgoingAngleDeg: outgoing,
		})
	}
	for _, wl := range c.wavelengths() {
		if mode == "field" {
			rows := c.chiefs(c.Fields, wl, 1, false, types.GridPolar, nil, 0, 0)
			for _, res := range rows {
				if !res.ChiefRayReached {
					continue
				}
				tr, _ := c.traceDetail(wl, res.ChiefRay.Initial.Origin, res.ChiefRay.Initial.Direction)
				if x, y, aoi, outgoing, ok := hitAtSurface(tr, c, targetID); ok {
					h := y
					if axis == "x" {
						h = x
					}
					addPoint(wl, res.FieldAngle, 0, 0, h, aoi, outgoing)
				}
			}
			continue
		}
		rings, spokes := opts.Rings, opts.Spokes
		if rings <= 0 {
			rings = 8
		}
		if spokes <= 0 {
			spokes = 16
		}
		for _, fd := range c.Fields {
			rows := c.chiefs([]types.FieldDef{fd}, wl, 0, true, types.GridPolar, nil, rings, spokes)
			if len(rows) == 0 {
				continue
			}
			res := rows[0]
			aperture := 1.0
			if res.EntrancePupil != nil && res.EntrancePupil.Radius > 0 {
				aperture = res.EntrancePupil.Radius
			} else if c.System.Pupil != nil && c.System.Pupil.Diameter > 0 {
				aperture = c.System.Pupil.Diameter / 2
			}
			tol := math.Max(1e-7, aperture*1e-5)
			for _, gp := range res.GridPoints {
				if gp.Direction == (types.Vec3{}) {
					continue
				}
				if axis == "y" && math.Abs(gp.PupilX) > tol {
					continue
				}
				if axis == "x" && math.Abs(gp.PupilY) > tol {
					continue
				}
				tr, _ := c.traceDetail(wl, gp.Origin, gp.Direction)
				if x, y, aoi, outgoing, ok := hitAtSurface(tr, c, targetID); ok {
					h := y
					if axis == "x" {
						h = x
					}
					addPoint(wl, res.FieldAngle, gp.PupilX/aperture, gp.PupilY/aperture, h, aoi, outgoing)
				}
			}
		}
	}
	return out, nil
}

func hitAtSurface(tr types.RayResult, c Context, surfaceID int) (x, y, aoi, outgoing float64, ok bool) {
	for _, sr := range tr.Surfaces {
		if sr.SurfaceID != surfaceID {
			continue
		}
		if sr.AngleOfIncidence == nil {
			return 0, 0, 0, 0, false
		}
		lx, ly := c.localAt(surfaceID, sr.Position)
		if math.IsNaN(lx) || math.IsNaN(ly) {
			return 0, 0, 0, 0, false
		}
		idx := surfaceIndexByID(c.System.Surfaces, surfaceID)
		if idx < 0 {
			return lx, ly, *sr.AngleOfIncidence, 0, true
		}
		s := c.System.Surfaces[idx]
		localPos := s.GlobalToLocal.MultiplyPoint(sr.Position)
		localDir := s.GlobalToLocal.MultiplyVector(sr.Direction).Normalize()
		normal := surface.Normal(s, localPos).Normalize()
		cos := math.Abs(localDir.Dot(normal))
		if cos > 1 {
			cos = 1
		}
		outgoing = math.Acos(cos) * 180 / math.Pi
		return lx, ly, *sr.AngleOfIncidence, outgoing, true
	}
	return 0, 0, 0, 0, false
}
