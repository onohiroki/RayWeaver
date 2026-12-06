package optimize

import (
	"github.com/hiroki/rayweaver/internal/dls"
	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/pupil"
	"github.com/hiroki/rayweaver/internal/raymath"
	"github.com/hiroki/rayweaver/internal/seedgpu"
	"github.com/hiroki/rayweaver/internal/types"
	"math"
)

// gpuFieldGridInput builds the GPU kernel input for one merit grid: the flattened
// surfaces at this wavelength and the launched rays. ok is false when the system
// or the launch cannot be represented on the device, in which case the caller
// must use the CPU trace.
func (o *Optimizer) gpuFieldGridInput(gc *glass.Catalog, surfaces []types.Surface, cfg *config, angle float64, wavelength float64, apertureMargin float64, numRays int, rotationOffset float64, epdOverride float64, vig *types.VignettingDef, gridType types.GridType, p appliedPupil) (seedgpu.MeritSystem, bool) {
	if o.gpuDevice == nil || o.gpuDevice.CPU() {
		return seedgpu.MeritSystem{}, false
	}
	if !seedgpu.CanTraceMerit(surfaces) {
		return seedgpu.MeritSystem{}, false
	}

	rayDir := raymath.DirectionFromField(angle, []float64{0, 1})
	apertureRadius := dls.ApertureRadiusForGrid(surfaces, cfg.stopSurface, wavelength, gc, apertureMargin, epdOverride)
	if apertureRadius <= 0 {
		return seedgpu.MeritSystem{}, false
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
			return seedgpu.MeritSystem{}, false
		}
		indices[i] = n
	}
	ms, err := seedgpu.FlattenMeritSurfaces(surfaces, indices)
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

func (o *Optimizer) gpuTraceFieldGrid(gc *glass.Catalog, surfaces []types.Surface, cfg *config, angle float64, wavelength float64, apertureMargin float64, numRays int, rotationOffset float64, epdOverride float64, vig *types.VignettingDef, gridType types.GridType, p appliedPupil) ([]dls.IPoint, map[int]float64, bool) {
	sys, ok := o.gpuFieldGridInput(gc, surfaces, cfg, angle, wavelength, apertureMargin, numRays, rotationOffset, epdOverride, vig, gridType, p)
	if !ok {
		return nil, nil, false
	}
	res, err := o.gpuDevice.TraceMerit(sys.Surfaces, sys.Rays, false, false, angle == 0)
	if err != nil || len(res) != len(sys.Rays) {
		return nil, nil, false
	}
	points, perSurfMax := pointsFromMerit(res, surfaces)
	return points, perSurfMax, true
}

// gpuFieldExtents traces the auto-aperture extent rays for every (field,
// wavelength) pair in one GPU batch and returns the per-surface maximum radial
// height, keyed like the CPU cache: (fieldAngle, wavelength). It mirrors
// dls.TraceFieldExtents8Rays exactly — eight cardinal/diagonal rays at the
// physical pupil radius, aperture and glass-path checks skipped, measured in
// the on-axis local frame — so the sized diameters match the CPU reference.
//
// ok is false when the device or the prescription cannot run the kernel, in
// which case the caller must fall back to the CPU extent trace.
func (o *Optimizer) gpuFieldExtents(cfg *config, surfaces []types.Surface, gc *glass.Catalog, angles map[float64]bool, wls []float64, p appliedPupil) (map[gridKey]map[int]float64, bool) {
	if o.gpuDevice == nil || o.gpuDevice.CPU() || len(angles) == 0 || len(wls) == 0 {
		return nil, false
	}
	if !seedgpu.CanTraceMerit(surfaces) {
		return nil, false
	}

	type extentJob struct {
		key gridKey
		sys seedgpu.MeritSystem
	}
	jobs := make([]extentJob, 0, len(angles)*len(wls))
	for angle := range angles {
		rayDir := raymath.DirectionFromField(angle, []float64{0, 1})
		pupilZ := o.gridCentring(cfg, p, angle)
		for _, wl := range wls {
			apertureRadius := dls.ApertureRadiusForGrid(surfaces, cfg.stopSurface, wl, gc, o.apertureMargin, p.dia)
			if apertureRadius <= 0 {
				return nil, false
			}
			zStart := -100.0
			cx, cy := pupil.GridCentre(rayDir, pupilZ, zStart)
			wavefrontC := [3]float64{cx, cy, zStart}

			indices := make([]float64, len(surfaces))
			for i := range surfaces {
				n, err := gc.RefractiveIndex(surfaces[i].Material, wl)
				if err != nil {
					return nil, false
				}
				indices[i] = n
			}
			ms, err := seedgpu.FlattenMeritSurfaces(surfaces, indices)
			if err != nil {
				return nil, false
			}

			r := apertureRadius
			d := r * math.Sqrt2 / 2
			cards := [8][2]float64{{0, r}, {0, -r}, {r, 0}, {-r, 0}, {d, d}, {-d, d}, {d, -d}, {-d, -d}}
			rays := make([]seedgpu.MeritRay, 8)
			for i, c := range cards {
				origin := [3]float64{cx + c[0], cy + c[1], zStart}
				dir := [3]float64{rayDir.X, rayDir.Y, rayDir.Z}
				opl := (wavefrontC[0]-origin[0])*dir[0] + (wavefrontC[1]-origin[1])*dir[1] + (wavefrontC[2]-origin[2])*dir[2]
				rays[i] = seedgpu.MeritRay{
					PupilX:   c[0],
					PupilY:   c[1],
					Area:     r,
					Origin:   origin,
					Dir:      dir,
					OPLDelta: opl,
				}
			}
			jobs = append(jobs, extentJob{
				key: gridKey{configID: cfg.id, fieldAngle: angle, wavelength: wl},
				sys: seedgpu.MeritSystem{Surfaces: ms, Rays: rays},
			})
		}
	}
	if len(jobs) == 0 {
		return nil, false
	}
	systems := make([]seedgpu.MeritSystem, len(jobs))
	for i := range jobs {
		systems[i] = jobs[i].sys
	}
	res, err := o.gpuDevice.TraceMeritBatch(systems, true, true, true)
	if err != nil || len(res) != len(systems) {
		return nil, false
	}
	out := make(map[gridKey]map[int]float64, len(jobs))
	for j := range jobs {
		perSurf := make(map[int]float64)
		for _, r := range res[j] {
			for si, h := range r.Heights {
				if h < 0 || si >= len(surfaces) {
					continue
				}
				id := surfaces[si].ID
				if h > perSurf[id] {
					perSurf[id] = h
				}
			}
		}
		out[jobs[j].key] = perSurf
	}
	return out, true
}
