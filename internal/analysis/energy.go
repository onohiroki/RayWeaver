package analysis

import (
	"math"
	"sort"

	"github.com/hiroki/rayweaver/internal/types"
)

// EncircledEnergy computes energy-weighted geometric EE radii from a polar
// pupil grid. Pupil cells are weighted by annulus area, so a coarse grid still
// represents a uniformly illuminated pupil.
func EncircledEnergy(c Context, opts RIOptions) (*types.EncircledEnergyAnalysis, error) {
	if opts.Rings <= 0 {
		opts.Rings = 16
	}
	if opts.Spokes <= 0 {
		opts.Spokes = 64
	}
	R, S := opts.Rings, opts.Spokes
	out := &types.EncircledEnergyAnalysis{}
	for _, wl := range c.wavelengths() {
		rows := c.chiefs(c.Fields, wl, 0, true, types.GridPolar, nil, R, S)
		for i, r := range rows {
			s := types.EncircledEnergySample{
				FieldIndex: i, FieldAngle: r.FieldAngle, Wavelength: wl,
			}
			if grid := r.GridPoints; len(grid) > 0 {
				aperture := 1.0
				if r.EntrancePupil != nil && r.EntrancePupil.Radius > 0 {
					aperture = r.EntrancePupil.Radius
				} else if c.System.Pupil != nil && c.System.Pupil.Diameter > 0 {
					aperture = c.System.Pupil.Diameter / 2
				}
				var pts []eeSample
				var totalW, totalX, totalY float64
				centerX, centerY := 0.0, 0.0
				if len(grid) > 0 {
					centerX, centerY = grid[0].PupilX, grid[0].PupilY
				}
				for _, gp := range grid {
					if gp.ImageX == nil || gp.ImageY == nil || gp.Intensity <= 0 {
						continue
					}
					x, y := c.localImagePoint(types.Vec3{X: *gp.ImageX, Y: *gp.ImageY, Z: 0})
					rNorm := math.Hypot(gp.PupilX-centerX, gp.PupilY-centerY) / aperture
					w := eeAreaWeight(rNorm, R, S)
					tot := w * gp.Intensity
					if tot <= 0 {
						continue
					}
					pts = append(pts, eeSample{x: x, y: y, w: tot})
					totalW += tot
					totalX += x * tot
					totalY += y * tot
				}
				if totalW > 0 {
					cx, cy := totalX/totalW, totalY/totalW
					for k := range pts {
						pts[k].r = math.Hypot(pts[k].x-cx, pts[k].y-cy)
					}
					sort.SliceStable(pts, func(a, b int) bool { return pts[a].r < pts[b].r })
					weights := make([]float64, len(pts))
					for k := range pts {
						weights[k] = pts[k].w
					}
					s.CentroidX, s.CentroidY = cx, cy
					s.EE50 = eeQuantile(pts, weights, 0.50)
					s.EE80 = eeQuantile(pts, weights, 0.80)
					s.EE90 = eeQuantile(pts, weights, 0.90)
					s.EE95 = eeQuantile(pts, weights, 0.95)
					s.TotalEnergy = totalW
					s.CapturedFraction = totalW / eeTotalWeight(R, S)
					s.Available = true
				}
			}
			out.Fields = append(out.Fields, s)
		}
	}
	return out, nil
}

func eeCenterCut(R int) float64 {
	if R <= 1 {
		return 1.0
	}
	return 0.5 * (1.0/float64(R+1) + 2.0/float64(R+1))
}

func eeTotalWeight(R, S int) float64 {
	cut := eeCenterCut(R)
	total := math.Pi * cut * cut
	prev := cut
	for i := 0; i < R; i++ {
		outer := 1.0
		if i < R-1 {
			c0 := float64(i+1) / float64(R+1)
			c1 := float64(i+2) / float64(R+1)
			outer = 0.5 * (c0 + c1)
		}
		total += math.Pi * (outer*outer - prev*prev)
		prev = outer
	}
	return total
}

func eeAreaWeight(rNorm float64, R, S int) float64 {
	if rNorm < 1e-9 {
		cut := eeCenterCut(R)
		return math.Pi * cut * cut
	}
	ri := int(math.Round(rNorm*float64(R+1))) - 1
	if ri < 0 {
		ri = 0
	}
	if ri >= R {
		ri = R - 1
	}
	center := func(i int) float64 { return float64(i+1) / float64(R+1) }
	rlo := eeCenterCut(R)
	if ri > 0 {
		rlo = 0.5 * (center(ri-1) + center(ri))
	}
	rhi := 1.0
	if ri < R-1 {
		rhi = 0.5 * (center(ri) + center(ri+1))
	}
	return math.Pi * (rhi*rhi - rlo*rlo) / float64(S)
}

type eeSample struct{ x, y, w, r float64 }

func eeQuantile(pts []eeSample, weights []float64, q float64) float64 {
	if len(pts) == 0 {
		return 0
	}
	total := 0.0
	for _, w := range weights {
		total += w
	}
	target := q * total
	cum := 0.0
	prevR, prevCum := 0.0, 0.0
	for i, p := range pts {
		cum += weights[i]
		if cum >= target {
			if cum == prevCum {
				return p.r
			}
			f := (target - prevCum) / (cum - prevCum)
			return prevR + f*(p.r-prevR)
		}
		prevR, prevCum = p.r, cum
	}
	return pts[len(pts)-1].r
}
