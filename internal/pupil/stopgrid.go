package pupil

import (
	"math"

	"github.com/onohiroki/rayweaver/internal/ray"
	"github.com/onohiroki/rayweaver/internal/raymath"
	"github.com/onohiroki/rayweaver/internal/types"
)

// launchStopGrid samples the physical stop's clear aperture and solves each
// grid point's launch state so the ray crosses the stop surface at that exact
// point. Nil means the stop data is unusable and the caller falls back to the
// entrance-pupil launch.
func launchStopGrid(spec LaunchSpec) []Sample {
	sg := spec.StopGrid
	if sg == nil || sg.Engine == nil || len(sg.Surfaces) == 0 {
		return nil
	}
	stopIdx := -1
	for i := range sg.Surfaces {
		if sg.Surfaces[i].ID == sg.SurfaceID {
			stopIdx = i
			break
		}
	}
	if stopIdx < 0 {
		return nil
	}
	stop := &sg.Surfaces[stopIdx]
	radius := stop.Diameter / 2
	if radius <= 0 {
		return nil
	}
	// Grid pattern over the stop clear aperture.
	var pts []raymath.GridPoint
	switch {
	case spec.FanRays > 0:
		pts = raymath.FanGrid(spec.FanRays, radius, spec.FanInset, spec.FanDirX, spec.FanDirY)
	case spec.GridRings > 0 && spec.GridSpokes > 0:
		pts = raymath.PolarGridMid(spec.GridRings, spec.GridSpokes, radius, spec.RotationOffset, spec.OuterRim)
	default:
		pts = raymath.PupilGridOuter(spec.NumRays, radius, spec.GridType, spec.RotationOffset, spec.NumRings, spec.NumSpokes, spec.OuterRim)
	}
	// Ellipse remap (if declared) applies in the stop aperture coordinates.
	var (
		remap                       bool
		rx, ry, ra, rb, ct, st, det = 0.0, 0.0, 0.0, 0.0, 1.0, 0.0, 1.0
	)
	if spec.Remap != nil && !spec.Remap.IsZero() && radius > 0 {
		ra = (1 - spec.Remap.CompressionX) * radius
		rb = (1 - spec.Remap.CompressionY) * radius
		if !(ra > 0) || !(rb > 0) {
			return nil
		}
		theta := math.Atan(spec.Remap.Tangent)
		remap = true
		rx = spec.Remap.DecenterX * radius
		ry = spec.Remap.DecenterY * radius
		ct, st = math.Cos(theta), math.Sin(theta)
		det = (ra / radius) * (rb / radius)
	}

	// Front path through the stop (excluding surfaces after it): each solve
	// only needs the part of the system up to the stop.
	path := []int{0}
	for i := 0; i <= stopIdx; i++ {
		if sg.Surfaces[i].ID > 0 {
			path = append(path, sg.Surfaces[i].ID)
		}
	}
	precomp := stop.GlobalToLocal != (types.Mat4{})
	toLocal := func(p types.Vec3) types.Vec3 {
		if precomp {
			return stop.GlobalToLocal.MultiplyPoint(p)
		}
		return types.Vec3{X: p.X, Y: p.Y, Z: p.Z - stop.PhysicalZ}
	}
	wavefrontC := types.Vec3{X: spec.CentreX, Y: spec.CentreY, Z: spec.ZStart}
	// Sample.PupilX/PupilY are reported on the same entrance-pupil scale as an
	// entrance-pupil launch (ApertureRadius), so downstream consumers that
	// assume a unit pupil disc (vignetting fractions, wavefront/MTF shifts,
	// DCO pairing) see the same coordinates regardless of the stop's
	// front-group magnification. The solver itself works in stop-local mm.
	scale := 1.0
	if spec.ApertureRadius > 0 && radius > 0 {
		scale = spec.ApertureRadius / radius
	}
	out := make([]Sample, 0, len(pts))
	for _, p := range pts {
		x, y, area := p.X, p.Y, p.Area
		if remap {
			su := p.X / radius * ra
			sv := p.Y / radius * rb
			x = rx + su*ct - sv*st
			y = ry + su*st + sv*ct
			area = p.Area * det
		}
		if spec.Vig != nil && !spec.Vig.Contains(x, y, radius) {
			continue
		}
		origin, dir, ok := solveStopLaunch(spec, sg, stop, path, precomp, toLocal, x, y)
		if !ok {
			// Homotopy fallback: walk the stop target toward the stop centre
			// until the launch is solvable. Keeping the ray on the stop aperture
			// (rather than reverting to a paraxial entrance-pupil launch, which
			// pupil aberration can send outside the stop) preserves the model:
			// if a front element still blocks the ray, the trace reports that
			// element, never the stop.
			for _, f := range []float64{0.75, 0.5, 0.25, 0} {
				if origin, dir, ok = solveStopLaunch(spec, sg, stop, path, precomp, toLocal, x*f, y*f); ok {
					break
				}
			}
		}
		if !ok {
			// Last resort: keep the grid whole with the centre's paraxial
			// launch; the trace still reports whatever blocked it.
			qx, qy := spec.CentreX, spec.CentreY
			if spec.HeightOrigin != nil {
				origin = *spec.HeightOrigin
				dir = types.Vec3{X: qx - origin.X, Y: qy - origin.Y, Z: spec.ZStart - origin.Z}.Normalize()
			} else {
				origin = types.Vec3{X: qx, Y: qy, Z: spec.ZStart}
				dir = spec.RayDir
			}
		}
		s := Sample{
			PupilX:                    x * scale,
			PupilY:                    y * scale,
			Area:                      area,
			Origin:                    origin,
			Dir:                       dir,
			SkipApertureCheck:         spec.SkipApertureCheck,
			SkipComputedApertureCheck: spec.SkipComputedApertureCheck,
			IgnoreOpenApertureCaps:    spec.IgnoreOpenApertureCaps,
			VirtualMiss:               spec.VirtualMiss,
			SoftTrace:                 spec.SoftTrace,
			TraceOptions:              spec.TraceOptions,
		}
		if spec.HeightOrigin == nil {
			switch spec.OPLMode {
			case OPLScalar:
				s.OPLDelta = wavefrontC.Subtract(origin).Dot(spec.RayDir)
			default:
				s.Origin = raymath.ProjectOntoWavefront(origin, wavefrontC, spec.RayDir)
				// The projection moves the origin along the ray; re-solve is
				// unnecessary because the line is unchanged and crosses the stop
				// at the same point.
			}
		}
		out = append(out, s)
	}
	return out
}

func solveStopLaunch(spec LaunchSpec, sg *StopGridSpec, stop *types.Surface, path []int, precomp bool,
	toLocal func(types.Vec3) types.Vec3, tx, ty float64) (types.Vec3, types.Vec3, bool) {
	engine := sg.Engine
	height := spec.HeightOrigin != nil
	trace := func(qx, qy float64) (float64, float64, bool) {
		var origin, dir types.Vec3
		if height {
			origin = *spec.HeightOrigin
			dir = types.Vec3{X: qx - origin.X, Y: qy - origin.Y, Z: spec.ZStart - origin.Z}.Normalize()
			if dir.LengthSq() == 0 {
				return 0, 0, false
			}
		} else {
			origin = types.Vec3{X: qx, Y: qy, Z: spec.ZStart}
			dir = spec.RayDir
		}
		r := types.Ray{
			Wavelength:            sg.Wavelength,
			Initial:               types.RayState{Origin: origin, Direction: dir},
			Path:                  path,
			Jones:                 types.NewCircularJones(true),
			SkipApertureCheck:     true,
			AllowSurfaceCrossing:  spec.TraceOptions.AllowSurfaceCrossing,
			ExemptApertureSurface: spec.TraceOptions.ExemptApertureSurface,
		}
		res := engine.TraceRay(r, sg.Surfaces, false)
		if res.Error != "" {
			return 0, 0, false
		}
		for i := range res.Surfaces {
			if res.Surfaces[i].SurfaceID != stop.ID {
				continue
			}
			local := toLocal(res.Surfaces[i].Position)
			return local.X, local.Y, true
		}
		return 0, 0, false
	}

	// Initial launch intercept: the paraxial entrance-pupil grid point at the
	// same relative aperture position. The chief launch centre is already a
	// traceable ray, and the old entrance-grid offset is a good warm start
	// even when pupil aberration displaces the stop footprint.
	scale := 1.0
	if spec.ApertureRadius > 0 && stop.Diameter > 0 {
		scale = spec.ApertureRadius / (stop.Diameter / 2)
	}
	qx := spec.CentreX + tx*scale
	qy := spec.CentreY + ty*scale
	fx, fy, ok := trace(qx, qy)
	if !ok {
		return types.Vec3{}, types.Vec3{}, false
	}
	tol := 1e-10
	step := 1e-4
	converged := false
	for iter := 0; iter < 20; iter++ {
		ex, ey := fx-tx, fy-ty
		if math.Hypot(ex, ey) < tol {
			converged = true
			break
		}
		ax, ay, ok1 := trace(qx+step, qy)
		if !ok1 {
			step *= 0.1
			if step < 1e-9 {
				break
			}
			continue
		}
		bx, by, ok2 := trace(qx, qy+step)
		if !ok2 {
			step *= 0.1
			if step < 1e-9 {
				break
			}
			continue
		}
		j11, j12 := (ax-fx)/step, (bx-fx)/step
		j21, j22 := (ay-fy)/step, (by-fy)/step
		det := j11*j22 - j12*j21
		if math.Abs(det) < 1e-14 {
			break
		}
		rx, ry := -ex, -ey
		dx := (rx*j22 - j12*ry) / det
		dy := (j11*ry - rx*j21) / det
		// Damped line search.
		alpha := 1.0
		improved := false
		for ls := 0; ls < 10; ls++ {
			nx, ny := qx+alpha*dx, qy+alpha*dy
			nfx, nfy, nok := trace(nx, ny)
			if nok && math.Hypot(nfx-tx, nfy-ty) < math.Hypot(ex, ey) {
				qx, qy, fx, fy = nx, ny, nfx, nfy
				improved = true
				break
			}
			alpha *= 0.5
		}
		if !improved {
			break
		}
	}
	// Accept only a target hit close enough that a rim point cannot fall outside
	// the stop; a looser failure route walks the target inward via the
	// homotopy in launchStopGrid instead.
	if !converged && math.Hypot(fx-tx, fy-ty) > 1e-9 {
		return types.Vec3{}, types.Vec3{}, false
	}
	if height {
		origin := *spec.HeightOrigin
		dir := types.Vec3{X: qx - origin.X, Y: qy - origin.Y, Z: spec.ZStart - origin.Z}.Normalize()
		return origin, dir, true
	}
	return types.Vec3{X: qx, Y: qy, Z: spec.ZStart}, spec.RayDir, true
}

// StopGridFor returns the stop-grid specification for a physical stop, or nil
// when stopID has no usable clear aperture. The surfaces must already be
// precomputed.
func StopGridFor(surfaces []types.Surface, stopID int, engine *ray.Engine, wavelength float64) *StopGridSpec {
	if stopID <= 0 || engine == nil {
		return nil
	}
	for i := range surfaces {
		if surfaces[i].ID == stopID && surfaces[i].Diameter > 0 {
			return &StopGridSpec{
				SurfaceID:  stopID,
				Surfaces:   surfaces,
				Engine:     engine,
				Wavelength: wavelength,
			}
		}
	}
	return nil
}
