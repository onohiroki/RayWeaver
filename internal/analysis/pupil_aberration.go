package analysis

import (
	"fmt"
	"math"
	"sort"

	"github.com/onohiroki/rayweaver/internal/paraxial"
	"github.com/onohiroki/rayweaver/internal/types"
)

type PupilAberrationOptions struct {
	NumFanRays int
}

// PupilAberration measures the real-vs-paraxial intersection error at the stop
// surface as a percentage of the on-axis paraxial stop radius.
func PupilAberration(c Context, opts PupilAberrationOptions) (*types.PupilAberrationAnalysis, error) {
	stopID := c.System.StopSurface
	stopIdx := surfaceIndexByID(c.System.Surfaces, stopID)
	if stopIdx < 0 {
		return nil, fmt.Errorf("pupil aberration needs an aperture stop surface")
	}
	fanRays := opts.NumFanRays
	if fanRays <= 0 {
		fanRays = 64
	}
	fan := &types.RayFanConfig{Angles: []float64{0, 90}, NumRays: fanRays}
	out := &types.PupilAberrationAnalysis{StopSurfaceID: stopID}
	// The paraxial reference is defined at the system reference (primary)
	// wavelength: the on-axis paraxial stop radius and the paraxial stop
	// intersection for every wavelength use that same scale, matching the
	// standard pupil-aberration definition.
	refWl := c.ReferenceWavelength
	if refWl <= 0 {
		refWl = c.wavelengths()[0]
	}
	refHeights := paraxial.MarginalRayHeights(c.System.Surfaces, refWl, c.Glass)
	if stopIdx >= len(refHeights) {
		return nil, fmt.Errorf("stop surface %d is outside the paraxial trace", stopID)
	}
	for _, wl := range c.wavelengths() {
		rows := c.chiefs(c.Fields, wl, 1, false, types.GridPolar, fan, 0, 0)
		for i, res := range rows {
			apRadius := 0.0
			if res.EntrancePupil != nil {
				apRadius = res.EntrancePupil.Radius
			} else if c.System.Pupil != nil {
				apRadius = c.System.Pupil.Diameter / 2
			}
			d := math.Abs(refHeights[stopIdx]) * apRadius
			if d <= 0 {
				d = apRadius
			}
			if math.Abs(d) < 1e-15 {
				continue
			}
			if math.Abs(out.StopRadiusMM) < 1e-15 {
				out.StopRadiusMM = d
			}
			f := types.PupilAberrationField{FieldAngle: res.FieldAngle, Wavelength: wl}
			if res.RayFan != nil {
				for _, p := range res.RayFan.Sagittal {
					if x, _, ok := fanPointAtSurface(p, c, stopID); ok {
						pc := p.PupilX / apRadius
						f.X = append(f.X, types.PupilAberrationPoint{PupilCoordinate: pc, AberrationPercent: (pc*d - x) / d * 100})
					}
				}
				for _, p := range res.RayFan.Meridional {
					if _, y, ok := fanPointAtSurface(p, c, stopID); ok {
						pc := p.PupilY / apRadius
						f.Y = append(f.Y, types.PupilAberrationPoint{PupilCoordinate: pc, AberrationPercent: (pc*d - y) / d * 100})
					}
				}
			}
			sort.SliceStable(f.X, func(a, b int) bool { return f.X[a].PupilCoordinate < f.X[b].PupilCoordinate })
			sort.SliceStable(f.Y, func(a, b int) bool { return f.Y[a].PupilCoordinate < f.Y[b].PupilCoordinate })
			_ = i
			out.Fields = append(out.Fields, f)
		}
	}
	return out, nil
}

func fanPointAtSurface(p types.FanPoint, c Context, surfaceID int) (float64, float64, bool) {
	for _, sr := range p.Path {
		if sr.SurfaceID != surfaceID {
			continue
		}
		x, y := c.localAt(surfaceID, sr.Position)
		if math.IsNaN(x) || math.IsNaN(y) {
			return 0, 0, false
		}
		return x, y, true
	}
	return 0, 0, false
}
