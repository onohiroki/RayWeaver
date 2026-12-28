package analysis

import (
	"math"

	"github.com/onohiroki/rayweaver/internal/chief"
	"github.com/onohiroki/rayweaver/internal/ray"
	"github.com/onohiroki/rayweaver/internal/types"
)

// RIOptions chooses the polar pupil grid used by relative illumination and
// encircled energy, plus the reference point for encircled energy.
type RIOptions struct {
	Rings     int
	Spokes    int
	Reference string // encircled energy origin: centroid (default) or chief
}

type riSample struct {
	l, m      float64
	intensity float64
	ok        bool
}

// RelativeIllumination follows Rimmer's direction-cosine-area method: the
// projected solid angle of the exit pupil seen from each image point, weighted
// by the ray intensity. A polar cell mesh maps pupil cells into (L, M); cells
// whose mapping folds (a caustic) mark the field unreliable.
func RelativeIllumination(c Context, opts RIOptions) (*types.RelativeIlluminationAnalysis, error) {
	if opts.Rings <= 0 {
		opts.Rings = 16
	}
	if opts.Spokes <= 0 {
		opts.Spokes = 64
	}
	R, S := opts.Rings, opts.Spokes
	// Relative illumination integrates cells in direction-cosine space. Put
	// the outermost ring on the pupil rim ((i+1)/R) so the full disk is
	// covered; the legacy inner-rim grid left the outer annulus unsampled.
	cc := c
	cc.System.Profile.OuterRim = true
	out := &types.RelativeIlluminationAnalysis{}
	for _, wl := range c.wavelengths() {
		rows := cc.chiefs(c.Fields, wl, 0, true, types.GridPolar, nil, R, S)
		series := types.RelativeIlluminationSeries{
			Wavelength: wl, Normalization: "max",
		}
		var peak, axis float64
		for i, r := range rows {
			irr, rel, reliable, traced, trans, meanT := cc.riField(r, R, S, wl)
			s := types.RelativeIlluminationSample{
				FieldAngle: r.FieldAngle, Irradiance: irr, Reliable: reliable,
				TransmittedFraction: trans, MeanTransmission: meanT,
			}
			s.Relative = rel
			_ = traced
			if irr > peak {
				peak = irr
			}
			if i == 0 || (math.Abs(r.FieldAngle) < 1e-12 && axis == 0) {
				axis = irr
			}
			series.Fields = append(series.Fields, s)
		}
		for i := range series.Fields {
			if peak > 0 {
				series.Fields[i].Relative = series.Fields[i].Irradiance / peak
			}
			if axis > 0 {
				series.Fields[i].RelativeToAxis = series.Fields[i].Irradiance / axis
			}
		}
		out.Wavelengths = append(out.Wavelengths, series)
	}
	return out, nil
}

func (c Context) riField(r chief.Result, R, S int, wl float64) (irradiance float64, rel float64, reliable bool, traced int, transmittedFraction, meanTransmission float64) {
	grid := r.GridPoints
	expected := 1 + R*S
	if len(grid) == 0 {
		return 0, 0, false, 0, 0, 0
	}
	aperture := 1.0
	if c.System.Pupil != nil && c.System.Pupil.Diameter > 0 {
		aperture = c.System.Pupil.Diameter / 2
	}
	centerX, centerY := 0.0, 0.0
	if len(grid) > 0 {
		centerX, centerY = grid[0].PupilX, grid[0].PupilY
	}
	samples := make([][]riSample, R+1)
	for i := range samples {
		samples[i] = make([]riSample, S)
	}
	center := riSample{}
	engine := ray.NewEngine(c.Glass, nil)
	path := make([]int, len(c.System.Surfaces))
	for i := range path {
		path[i] = i
	}
	ref := c.refIndex()
	reached := 0
	for _, gp := range grid {
		ox, oy := gp.PupilX-centerX, gp.PupilY-centerY
		rNorm := math.Hypot(ox, oy) / aperture
		sm := riSample{}
		if gp.ImageX != nil && gp.ImageY != nil && gp.Intensity > 0 {
			reached++
			sm.intensity = gp.Intensity
			res := engine.TraceRay(types.Ray{
				Wavelength: wl,
				Initial:    types.RayState{Origin: gp.Origin, Direction: gp.Direction},
				Path:       path, Jones: c.Polarization,
			}, c.System.Surfaces, false)
			if res.Error == "" && len(res.Surfaces) > 0 && ref >= 0 && ref < len(c.System.Surfaces) {
				d := c.System.Surfaces[ref].GlobalToLocal.MultiplyVector(res.Surfaces[len(res.Surfaces)-1].Direction).Normalize()
				sm.l, sm.m = d.X, d.Y
				sm.ok = true
			}
		}
		if rNorm < 1e-9 {
			center = sm
			continue
		}
		ri := 0
		if c.System.Profile.OuterRim {
			ri = int(math.Round(rNorm*float64(R))) - 1
		} else {
			ri = int(math.Round(rNorm*float64(R+1))) - 1
		}
		if ri < 0 {
			ri = 0
		}
		if ri >= R {
			ri = R - 1
		}
		step := 2 * math.Pi / float64(S)
		ang := math.Atan2(oy, ox)
		if ang < 0 {
			ang += 2 * math.Pi
		}
		j := int(math.Round(ang/step)) % S
		if j < 0 {
			j += S
		}
		samples[ri+1][j] = sm
	}
	get := func(level, j int) riSample {
		j %= S
		if j < 0 {
			j += S
		}
		if level == 0 {
			return center
		}
		return samples[level][j]
	}
	step := 2 * math.Pi / float64(S)
	var weightedArea float64
	var pos, neg float64
	for i := 0; i < R; i++ {
		for j := 0; j < S; j++ {
			a := get(i, j)
			b := get(i+1, j)
			cc := get(i+1, j+1)
			d := get(i, j+1)
			if !a.ok || !b.ok || !cc.ok || !d.ok {
				continue
			}
			area := 0.5 * ((cc.l-a.l)*(d.m-b.m) - (d.l-b.l)*(cc.m-a.m))
			w := 0.25 * (a.intensity + b.intensity + cc.intensity + d.intensity)
			weightedArea += math.Abs(area) * w
			if area > 0 {
				pos += area * w
			} else if area < 0 {
				neg += area * w
			}
		}
	}
	corr := 1.0
	if math.Abs(math.Sin(step)) > 1e-12 {
		corr = step / math.Sin(step)
	}
	irradiance = math.Abs(weightedArea) * corr
	reliable = !(pos > 1e-12 && neg < -1e-12)
	if expected > 0 {
		transmittedFraction = float64(reached) / float64(expected)
	}
	var sumI float64
	count := 0
	for _, gp := range grid {
		if gp.ImageX != nil && gp.ImageY != nil {
			sumI += gp.Intensity
			count++
		}
	}
	if count > 0 {
		meanTransmission = sumI / float64(count)
	}
	return irradiance, 0, reliable, reached, transmittedFraction, meanTransmission
}
