package dls

import (
	"math"

	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/pupil"
	"github.com/onohiroki/rayweaver/internal/ray"
	"github.com/onohiroki/rayweaver/internal/raymath"
	"github.com/onohiroki/rayweaver/internal/types"
)

// GridDiagnostic is a full-level field diagnostic: failure reason histogram,
// failing surface counts and the worst signed soft margin. It is computed from
// dedicated diagnostic traces and never feeds the optimisation.
type GridDiagnostic struct {
	Valid        int
	Total        int
	Aperture     int
	TIR          int
	Missed       int
	Other        int
	FailSurfaces map[int]int
	HasMargin    bool
	WorstMargin  float64
	MarginKind   string
	MarginSurf   int
}

func launchGridSamples(gc *glass.Catalog, surfaces []types.Surface, stopSurface int, pupilZ, fieldAngle float64, fieldDir []float64, wavelength, apertureMargin float64, numRays int, rotationOffset float64, workers int, gridType types.GridType, epdOverride float64, soft bool) ([]pupil.Sample, *ray.Engine, []int) {
	engine := ray.NewEngine(gc, nil)
	p := BuildPath(surfaces)
	rayDir := raymath.DirectionFromField(fieldAngle, fieldDir)
	apertureRadius := ApertureRadiusForGrid(surfaces, stopSurface, wavelength, gc, apertureMargin, epdOverride)
	if apertureRadius <= 0 {
		return nil, engine, p
	}
	zStart := -100.0
	cx, cy := pupil.GridCentre(rayDir, pupilZ, zStart)
	spec := pupil.LaunchSpec{
		NumRays:        numRays,
		GridType:       gridType,
		RotationOffset: rotationOffset,
		ApertureRadius: apertureRadius,
		RayDir:         rayDir,
		CentreX:        cx,
		CentreY:        cy,
		ZStart:         zStart,
		OPLMode:        pupil.OPLScalar,
		SoftTrace:      soft,
		SkipField:      true,
		StopGrid:       pupil.StopGridFor(surfaces, stopSurface, engine, wavelength),
	}
	samples := pupil.Launch(spec)
	pupil.Trace(engine, p, surfaces, samples, wavelength, types.NewCircularJones(true), workers)
	return samples, engine, p
}

// DiagnoseFieldGrid traces a prescribed full-pupil hex grid (margin 1.0, no
// vignetting ellipse, physical trace) to report per-cause ray loss and the
// worst signed soft margin of any ray. Only called from full diagnostics.
func DiagnoseFieldGrid(gc *glass.Catalog, surfaces []types.Surface, stopSurface int, pupilZ, fieldAngle float64, fieldDir []float64, wavelength float64, numRays int, rotationOffset float64, workers int, epdOverride float64) GridDiagnostic {
	var d GridDiagnostic
	d.FailSurfaces = make(map[int]int)

	samples, _, _ := launchGridSamples(gc, surfaces, stopSurface, pupilZ, fieldAngle, fieldDir, wavelength, 1.0, numRays, rotationOffset, workers, types.GridHex, epdOverride, false)
	d.Total = len(samples)
	for i := range samples {
		s := &samples[i]
		if s.ErrorCode == "" && len(s.Surfaces) > 0 {
			ok := true
			for _, sr := range s.Surfaces {
				if sr.Interaction == types.Virtual {
					ok = false
					break
				}
			}
			if ok {
				d.Valid++
				continue
			}
			d.Other++
			continue
		}
		surf := 0
		if n := len(s.Surfaces); n > 0 {
			surf = s.Surfaces[n-1].SurfaceID
		}
		switch s.ErrorCode {
		case string(ray.ErrApertureStop):
			d.Aperture++
		case string(ray.ErrTIR):
			d.TIR++
		case string(ray.ErrMissedSurface):
			d.Missed++
		default:
			d.Other++
		}
		if surf != 0 {
			d.FailSurfaces[surf]++
		}
	}
	pupil.Release(samples)

	// Soft margin pass: traces through failures and records signed clearances.
	softSamples, _, _ := launchGridSamples(gc, surfaces, stopSurface, pupilZ, fieldAngle, fieldDir, wavelength, 1.0, numRays, rotationOffset, workers, types.GridHex, epdOverride, true)
	for i := range softSamples {
		for _, sr := range softSamples[i].Surfaces {
			check := func(has bool, v float64, kind string) {
				if !has || math.IsNaN(v) || math.IsInf(v, 0) {
					return
				}
				if !d.HasMargin || v < d.WorstMargin {
					d.HasMargin = true
					d.WorstMargin = v
					d.MarginKind = kind
					d.MarginSurf = sr.SurfaceID
				}
			}
			check(sr.HasApertureMargin, sr.ApertureMargin, "aperture")
			check(sr.HasTIRMargin, sr.TIRMargin, "tir")
			check(sr.HasMissMargin, sr.MissMargin, "miss")
		}
	}
	pupil.Release(softSamples)
	return d
}
