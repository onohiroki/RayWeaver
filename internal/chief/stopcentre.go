package chief

import (
	"math"

	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/pupil"
	"github.com/onohiroki/rayweaver/internal/ray"
	"github.com/onohiroki/rayweaver/internal/raymath"
	"github.com/onohiroki/rayweaver/internal/types"
)

// StopCentreChiefRay is the soft-traced stop-centre chief ray of one field:
// the object-space ray of the field angle that passes through the stop centre,
// continued through aperture/TIR/miss conditions with signed margins.
type StopCentreChiefRay struct {
	Result types.RayResult
	// ImageHeightMM is the radial image height at the reference/image surface
	// (sqrt(X^2+Y^2)); for a blocked ray it is the soft virtual continuation.
	ImageHeightMM float64
	// Survival is the product of every soft surface factor (1 = clear).
	Survival float64
	// Progress is the cumulative soft progress (1 when every condition passes).
	Progress float64
	// MinMargin is the worst signed soft margin (mm for aperture/miss, rad for
	// TIR; positive passes). HasMargin is false when the ray recorded none.
	MinMargin float64
	HasMargin bool
	// Reached reports whether the ray physically cleared every condition and
	// reached the reference surface.
	Reached bool
	// UsedFallback reports that the stop-centre construction could not be
	// solved and the paraxial entrance-pupil chief ray was used instead.
	UsedFallback bool
}

// TraceStopCentreChiefRay constructs the chief ray of an angle field that
// passes through the stop centre (the same backward-from-stop construction as
// the chief pass-through path) and traces it with SoftTrace. The aiming probe
// is soft as well, so a ray clipped by a clear aperture before the stop can
// still be constructed and measured instead of being dropped. When the stop
// geometry cannot be solved, the analytic paraxial entrance-pupil chief ray is
// used as a continuous fallback. softWidth is the C1 transition width of the
// soft aperture/TIR/miss margins (<= 0 uses dls.DefaultSoftAperture).
func TraceStopCentreChiefRay(
	system types.System,
	gc *glass.Catalog,
	angleDeg, dx, dy, wavelength float64,
	refSurfaceID int,
	softWidth float64,
	opts types.TraceOptions,
) (StopCentreChiefRay, bool) {
	if len(system.Surfaces) == 0 {
		return StopCentreChiefRay{}, false
	}
	if softWidth <= 0 {
		softWidth = dls.DefaultSoftAperture
	}
	if wavelength <= 0 {
		wavelength = types.DefaultWavelength
	}
	engine := ray.NewEngine(gc, nil)
	path := dls.BuildPath(system.Surfaces)
	zStart := -100.0
	thetaRad := raymath.DegToRad(angleDeg)
	pol := types.NewCircularJones(true)

	pupilZ := 0.0
	if system.Pupil != nil {
		pupilZ = system.Pupil.AxialPosition
	}

	findRef := func(result *types.RayResult) *types.SurfaceResult {
		var hit *types.SurfaceResult
		for i := range result.Surfaces {
			sr := &result.Surfaces[i]
			if refSurfaceID > 0 {
				if sr.SurfaceID == refSurfaceID {
					hit = sr
					break
				}
				continue
			}
			hit = sr
		}
		if hit == nil || math.IsNaN(hit.Position.X) || math.IsNaN(hit.Position.Y) ||
			math.IsInf(hit.Position.X, 0) || math.IsInf(hit.Position.Y, 0) {
			return nil
		}
		return hit
	}
	trace := func(origin, dir types.Vec3) (types.RayResult, *types.SurfaceResult) {
		rayDef := types.Ray{
			Wavelength:            wavelength,
			Initial:               types.RayState{Origin: origin, Direction: dir},
			Path:                  path,
			Jones:                 pol,
			SoftTrace:             true,
			AllowSurfaceCrossing:  opts.AllowSurfaceCrossing,
			ExemptApertureSurface: opts.ExemptApertureSurface,
		}
		result := engine.TraceRay(rayDef, system.Surfaces, false)
		return result, findRef(&result)
	}
	makeResult := func(result types.RayResult, hit *types.SurfaceResult, usedFallback bool) StopCentreChiefRay {
		survival, progress := dls.SoftSurvivalAndProgress(result.Surfaces, softWidth)
		margin, hasMargin := dls.SoftRayMargin(result.Surfaces)
		out := StopCentreChiefRay{
			Result:        result,
			ImageHeightMM: math.Hypot(hit.Position.X, hit.Position.Y),
			Survival:      survival,
			Progress:      progress,
			MinMargin:     margin,
			HasMargin:     hasMargin,
			UsedFallback:  usedFallback,
		}
		out.Reached = result.Error == "" && (hasMargin && margin >= 0 || !hasMargin && survival >= 1-1e-9)
		return out
	}

	// Preferred: the same backward-from-stop construction as the chief
	// pass-through path (soft validation keeps a clipped front group usable).
	if system.StopSurface > 0 {
		if origin, dir, ok := backwardChiefOriginMode(engine, system.Surfaces, path, system.StopSurface,
			types.Vec3{}, thetaRad, dx, dy, zStart, wavelength, true, opts); ok {
			if result, hit := trace(origin, dir); hit != nil {
				return makeResult(result, hit, false), true
			}
		}
		// Same forward origin search the chief pass-through path falls back to:
		// it matches the chief command's construction when the backward probe
		// cannot validate.
		dir := types.Vec3{X: math.Sin(thetaRad) * dx, Y: math.Sin(thetaRad) * dy, Z: math.Cos(thetaRad)}.Normalize()
		origin := solveOriginForTarget(dir, zStart, system.StopSurface, 0, 0,
			path, wavelength, pol, engine, system.Surfaces, pupilZ, opts)
		if result, hit := trace(origin, dir); hit != nil {
			return makeResult(result, hit, true), true
		}
	}

	// Last resort: the analytic paraxial entrance-pupil chief ray, always
	// defined even when the geometry cannot be aimed at the stop.
	dir := raymath.DirectionFromField(angleDeg, []float64{dx, dy})
	origin := types.Vec3{Z: zStart}
	origin.X, origin.Y = pupil.GridCentre(dir, pupilZ, zStart)
	result, hit := trace(origin, dir)
	if hit == nil {
		return StopCentreChiefRay{}, false
	}
	return makeResult(result, hit, true), true
}
