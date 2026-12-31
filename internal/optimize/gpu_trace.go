package optimize

import (
	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/pupil"
	"github.com/onohiroki/rayweaver/internal/ray"
	"github.com/onohiroki/rayweaver/internal/raymath"
	"github.com/onohiroki/rayweaver/internal/seedgpu"
	"github.com/onohiroki/rayweaver/internal/types"
)

// gpuFieldGridInput builds the GPU kernel input for one merit grid: the flattened
// surfaces at this wavelength and the launched rays. ok is false when the system
// or the launch cannot be represented on the device, in which case the caller
// must use the CPU trace.
// SetGPUDevice sets the WebGPU device used for the merit ray-trace hot path.
// A nil device keeps the CPU path.
func (o *Optimizer) SetGPUDevice(dev *seedgpu.Device) {
	o.gpuDevice = dev
}

func (o *Optimizer) gpuFieldGridInput(gc *glass.Catalog, surfaces []types.Surface, cfg *config, angle float64, wavelength float64, gridMargin float64, numRays int, rotationOffset float64, epdOverride float64, vig *types.VignettingDef, gridType types.GridType, p appliedPupil, traceOpts ...types.TraceOptions) (seedgpu.MeritSystem, bool) {
	opts := meritTraceOptions(traceOpts)
	if o.gpuDevice == nil || o.gpuDevice.CPU() {
		return seedgpu.MeritSystem{}, false
	}
	if !seedgpu.CanTraceMerit(surfaces) {
		return seedgpu.MeritSystem{}, false
	}

	rayDir := raymath.DirectionFromField(angle, []float64{0, 1})
	apertureRadius := dls.ApertureRadiusForGrid(surfaces, cfg.stopSurface, wavelength, gc, gridMargin, epdOverride, opts)
	if apertureRadius <= 0 {
		return seedgpu.MeritSystem{}, false
	}
	zStart := -100.0
	pupilZ := o.gridCentring(cfg, p, angle)
	cx, cy := pupil.GridCentre(rayDir, pupilZ, zStart)

	samples := pupil.Launch(pupil.LaunchSpec{
		NumRays:           numRays,
		GridType:          gridType,
		RotationOffset:    rotationOffset,
		ApertureRadius:    apertureRadius,
		RayDir:            rayDir,
		CentreX:           cx,
		CentreY:           cy,
		ZStart:            zStart,
		OPLMode:           pupil.OPLScalar,
		SkipApertureCheck: false,
		VirtualMiss:       false,
		Vig:               vig,
		TraceOptions:      opts,
		StopGrid:          pupil.StopGridFor(surfaces, cfg.stopSurface, ray.NewEngine(gc, nil), wavelength),
	})

	// Resolve refractive indices (n2 per surface) for this wavelength.
	indices := make([]float64, len(surfaces))
	for i := range surfaces {
		n, err := gc.RefractiveIndex(surfaces[i].Material, wavelength)
		if err != nil {
			// fall back to CPU (unknown material index)
			return seedgpu.MeritSystem{}, false
		}
		indices[i] = n
	}
	ms, err := seedgpu.FlattenMeritSurfaces(surfaces, indices, opts)
	if err != nil {
		return seedgpu.MeritSystem{}, false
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
	return seedgpu.MeritSystem{Surfaces: ms, Rays: rays}, true
}

// pointsFromMerit converts one system's GPU results into the IPoint slice and
// per-surface extent map the merit terms consume.
func pointsFromMerit(res []seedgpu.MeritResult, surfaces []types.Surface) ([]dls.IPoint, map[int]float64) {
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
			if h < 0 || j >= len(surfaces) {
				continue
			}
			id := surfaces[j].ID
			if h > perSurfMax[id] {
				perSurfMax[id] = h
			}
		}
	}
	return points, perSurfMax
}

func (o *Optimizer) gpuTraceFieldGrid(gc *glass.Catalog, surfaces []types.Surface, cfg *config, angle float64, wavelength float64, gridMargin float64, numRays int, rotationOffset float64, epdOverride float64, vig *types.VignettingDef, gridType types.GridType, p appliedPupil) ([]dls.IPoint, map[int]float64, bool) {
	return o.gpuTraceFieldGridWithOptions(gc, surfaces, cfg, angle, wavelength, gridMargin, numRays, rotationOffset, epdOverride, vig, gridType, p, o.searchTraceOptionsFor(cfg, surfaces))
}

func (o *Optimizer) gpuTraceFieldGridWithOptions(gc *glass.Catalog, surfaces []types.Surface, cfg *config, angle float64, wavelength float64, gridMargin float64, numRays int, rotationOffset float64, epdOverride float64, vig *types.VignettingDef, gridType types.GridType, p appliedPupil, opts types.TraceOptions) ([]dls.IPoint, map[int]float64, bool) {
	sys, ok := o.gpuFieldGridInput(gc, surfaces, cfg, angle, wavelength, gridMargin, numRays, rotationOffset, epdOverride, vig, gridType, p, opts)
	if !ok {
		return nil, nil, false
	}
	res, err := o.gpuDevice.TraceMeritOptions(sys.Surfaces, sys.Rays, false, opts.AllowSurfaceCrossing)
	if err != nil || len(res) != len(sys.Rays) {
		return nil, nil, false
	}
	points, perSurfMax := pointsFromMerit(res, surfaces)
	return points, perSurfMax, true
}
