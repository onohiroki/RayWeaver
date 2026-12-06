package optimize

import (
	"github.com/hiroki/rayweaver/internal/dls"
	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/pupil"
	"github.com/hiroki/rayweaver/internal/raymath"
	"github.com/hiroki/rayweaver/internal/seedgpu"
	"github.com/hiroki/rayweaver/internal/types"
)

func (o *Optimizer) gpuTraceFieldGrid(gc *glass.Catalog, surfaces []types.Surface, cfg *config, angle float64, wavelength float64, apertureMargin float64, numRays int, rotationOffset float64, epdOverride float64, vig *types.VignettingDef, gridType types.GridType, p appliedPupil) ([]dls.IPoint, map[int]float64, bool) {
	if o.gpuDevice == nil || o.gpuDevice.CPU() {
		return nil, nil, false
	}
	if !seedgpu.CanTraceMerit(surfaces) {
		return nil, nil, false
	}

	rayDir := raymath.DirectionFromField(angle, []float64{0, 1})
	apertureRadius := dls.ApertureRadiusForGrid(surfaces, cfg.stopSurface, wavelength, gc, apertureMargin, epdOverride)
	if apertureRadius <= 0 {
		return nil, nil, false
	}
	zStart := -100.0
	pupilZ := o.gridCentring(cfg, p, angle)
	cx, cy := pupil.GridCentre(rayDir, pupilZ, zStart)

	samples := pupil.Launch(pupil.LaunchSpec{
		NumRays:               numRays,
		GridType:              gridType,
		RotationOffset:        rotationOffset,
		ApertureRadius:        apertureRadius,
		RayDir:                rayDir,
		CentreX:               cx,
		CentreY:               cy,
		ZStart:                zStart,
		OPLMode:               pupil.OPLScalar,
		SkipApertureCheck:     false,
		SkipGlassPath:         angle == 0,
		SkipAutoApertureCheck: false,
		VirtualMiss:           false,
		Vig:                   vig,
	})

	// Resolve refractive indices (n2 per surface) for this wavelength.
	indices := make([]float64, len(surfaces))
	for i := range surfaces {
		n, err := gc.RefractiveIndex(surfaces[i].Material, wavelength)
		if err != nil {
			// fall back to CPU (unknown material index)
			return nil, nil, false
		}
		indices[i] = n
	}
	ms, err := seedgpu.FlattenMeritSurfaces(surfaces, indices)
	if err != nil {
		return nil, nil, false
	}
	rays := make([]seedgpu.MeritRay, len(samples))
	for i, s := range samples {
		rays[i] = seedgpu.MeritRay{
			PupilX:   s.PupilX,
			PupilY:   s.PupilY,
			Area:     s.Area,
			Origin:   [3]float64{s.Origin.X, s.Origin.Y, s.Origin.Z},
			Dir:      [3]float64{s.Dir.X, s.Dir.Y, s.Dir.Z},
			OPLDelta: s.OPLDelta,
		}
	}
	res, err := o.gpuDevice.TraceMerit(ms, rays, false, false, angle == 0)
	if err != nil || len(res) != len(samples) {
		return nil, nil, false
	}

	points := make([]dls.IPoint, len(res))
	perSurfMax := make(map[int]float64)
	for i := range res {
		r := res[i]
		if !r.OK {
			points[i] = dls.IPoint{OK: false}
		} else {
			points[i] = dls.IPoint{
				X:         r.X,
				Y:         r.Y,
				OPL:       r.OPL,
				OK:        true,
				Area:      r.Area,
				Intensity: r.Intensity,
				PupilX:    r.PupilX,
				PupilY:    r.PupilY,
			}
		}
		for j, h := range r.Heights {
			if h < 0 {
				continue
			}
			id := surfaces[j].ID
			if h > perSurfMax[id] {
				perSurfMax[id] = h
			}
		}
	}
	return points, perSurfMax, true
}
