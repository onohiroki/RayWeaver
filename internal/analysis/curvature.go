package analysis

import (
	"math"
	"sort"

	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

// FieldCurvature computes tangential/sagittal focus and an RMS-spot best focus
// per field and wavelength. Focus values are millimetres from the file image
// plane, positive away from the last optical surface (the usual through-focus
// sign).
func FieldCurvature(c Context) (*types.FieldCurvatureAnalysis, error) {
	res := &types.FieldCurvatureAnalysis{}
	fan := &types.RayFanConfig{Angles: []float64{0, 90}, NumRays: 32}
	for _, wl := range c.wavelengths() {
		rows := c.chiefs(c.Fields, wl, 0, false, types.GridPolar, fan, 0, 0)
		for i, fd := range c.Fields {
			s := types.FieldCurvatureSample{FieldAngle: fd.Angle, Wavelength: wl}
			if i < len(rows) {
				s.FieldAngle = rows[i].FieldAngle
				if x, y := chiefLocal(c, rows[i]); math.Hypot(x, y) > 0 {
					s.ImageHeight = math.Hypot(x, y)
				}
				if rows[i].RayFan != nil {
					if t, ok := fanFocus(rows[i].RayFan, true); ok {
						s.TangentialFocus = t
						s.Available = true
					}
					if sg, ok := fanFocus(rows[i].RayFan, false); ok {
						s.SagittalFocus = sg
						s.Available = true
					}
				}
			}
			if s.Available {
				s.Astigmatism = s.TangentialFocus - s.SagittalFocus
				lo := math.Min(s.TangentialFocus, s.SagittalFocus)
				hi := math.Max(s.TangentialFocus, s.SagittalFocus)
				margin := math.Max(0.05, 0.25*(hi-lo))
				best, rms, ok := c.bestFocus(fd, wl, lo-margin, hi+margin)
				if ok {
					s.BestFocus = best
					s.BestRMSRadius = rms
				}
			}
			res.Fields = append(res.Fields, s)
		}
	}
	return res, nil
}

type fanSample struct {
	t, d, e, dz float64
}

// fanFocus reproduces the direction-based focus extraction used by the
// longitudinal sheet: where each fan ray crosses the chief direction, measured
// from the image surface. The median over the fan is the focus.
func fanFocus(rf *types.RayFan, meridional bool) (float64, bool) {
	var pts []types.FanPoint
	if meridional {
		pts = rf.Meridional
	} else {
		pts = rf.Sagittal
	}
	var samples []fanSample
	for _, p := range pts {
		if len(p.Path) == 0 {
			continue
		}
		last := p.Path[len(p.Path)-1]
		var t, d, e, dz float64
		if meridional {
			t, d, e = p.PupilY, last.Direction.Y, p.EY
		} else {
			t, d, e = p.PupilX, last.Direction.X, p.EX
		}
		dz = last.Direction.Z
		samples = append(samples, fanSample{t: t, d: d, e: e, dz: dz})
	}
	if len(samples) < 2 {
		return 0, false
	}
	sort.SliceStable(samples, func(i, j int) bool { return samples[i].t < samples[j].t })
	d0, ok := interpDirection(samples)
	if !ok {
		return 0, false
	}
	var vals []float64
	for _, s := range samples {
		du := s.d - d0
		if math.Abs(du) < 1e-7 {
			continue
		}
		l := -s.e / du * s.dz
		if math.IsNaN(l) || math.IsInf(l, 0) {
			continue
		}
		vals = append(vals, l)
	}
	if len(vals) == 0 {
		return 0, false
	}
	sort.Float64s(vals)
	if len(vals)%2 == 1 {
		return vals[len(vals)/2], true
	}
	return 0.5 * (vals[len(vals)/2-1] + vals[len(vals)/2]), true
}

func interpDirection(s []fanSample) (float64, bool) {
	for i := 0; i+1 < len(s); i++ {
		a, b := s[i], s[i+1]
		if a.t <= 0 && b.t >= 0 {
			if b.t == a.t {
				return 0.5 * (a.d + b.d), true
			}
			f := -a.t / (b.t - a.t)
			return a.d + f*(b.d-a.d), true
		}
	}
	best := s[0]
	for _, p := range s[1:] {
		if math.Abs(p.t) < math.Abs(best.t) {
			best = p
		}
	}
	return best.d, true
}

func (c Context) shifted(dz float64) (Context, bool) {
	if len(c.System.Surfaces) == 0 {
		return c, false
	}
	ref := c.refIndex()
	if ref <= 0 {
		return c, false
	}
	surfs := append([]types.Surface(nil), c.System.Surfaces...)
	surfs[ref-1].Thickness += dz
	surface.Precompute(surfs)
	nc := c
	nc.System.Surfaces = surfs
	return nc, true
}

func (c Context) bestFocus(fd types.FieldDef, wl float64, lo, hi float64) (float64, float64, bool) {
	if !(lo < hi) {
		return 0, 0, false
	}
	eval := func(dz float64) (float64, bool) {
		cc, ok := c.shifted(dz)
		if !ok {
			return 0, false
		}
		rows := cc.chiefs([]types.FieldDef{fd}, wl, 48, false, types.GridPolar, nil, 0, 0)
		if len(rows) == 0 || rows[0].SpotStats == nil {
			return 0, false
		}
		return rows[0].SpotStats.RMS_R, true
	}
	// Ternary search on a unimodal RMS-spot curve.
	const iters = 18
	for i := 0; i < iters; i++ {
		m1 := lo + (hi-lo)/3
		m2 := hi - (hi-lo)/3
		f1, ok1 := eval(m1)
		f2, ok2 := eval(m2)
		if !ok1 || !ok2 {
			return 0, 0, false
		}
		if f1 < f2 {
			hi = m2
		} else {
			lo = m1
		}
	}
	best := 0.5 * (lo + hi)
	rms, ok := eval(best)
	if !ok {
		return 0, 0, false
	}
	return best, rms, true
}
