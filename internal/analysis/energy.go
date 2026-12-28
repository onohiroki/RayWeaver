package analysis

import (
	"fmt"
	"math"
	"sort"

	"github.com/onohiroki/rayweaver/internal/types"
)

// EncircledEnergy computes energy-weighted geometric EE radii from a polar
// pupil grid. Pupil cells are weighted by annulus area, so a coarse grid still
// represents a uniformly illuminated pupil.
func EncircledEnergy(c Context, opts RIOptions) (*types.EncircledEnergyAnalysis, error) {
	if opts.Rings <= 0 {
		opts.Rings = 32
	}
	if opts.Spokes <= 0 {
		opts.Spokes = 128
	}
	reference := opts.Reference
	if reference == "" {
		reference = "centroid"
	}
	if reference != "centroid" && reference != "chief" {
		return nil, fmt.Errorf("encircled-energy reference must be centroid or chief (got %q)", reference)
	}
	R, S := opts.Rings, opts.Spokes
	cc := c
	cc.System.Profile.OuterRim = true
	out := &types.EncircledEnergyAnalysis{Reference: reference}
	for _, wl := range c.wavelengths() {
		rows := cc.chiefs(c.Fields, wl, 0, true, types.GridPolar, nil, R, S)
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
					rx, ry := cx, cy
					if reference == "chief" {
						if x, y := chiefLocal(c, r); r.ChiefRayReached {
							rx, ry = x, y
						}
					}
					for k := range pts {
						pts[k].r = math.Hypot(pts[k].x-rx, pts[k].y-ry)
					}
					sort.SliceStable(pts, func(a, b int) bool { return pts[a].r < pts[b].r })
					weights := make([]float64, len(pts))
					for k := range pts {
						weights[k] = pts[k].w
					}
					s.CentroidX, s.CentroidY = cx, cy
					s.ReferenceX, s.ReferenceY = rx, ry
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

// eeTotalWeight is the total pupil-disk area represented by the polar grid:
// a centre cell plus R rings whose samples sit at i/R (the outer ring on the
// rim). Cell boundaries are the midpoints between neighbouring rings; the
// centre and outer rim use the half cell.
func eeTotalWeight(R, S int) float64 {
	return math.Pi
}

// eeAreaWeight returns the area represented by one sample of the outer-rim
// polar grid: the centre sample covers radius 0..0.5/R, ring i (1..R) covers
// [i-0.5, i+0.5]/R with the outermost ring capped at the pupil rim.
func eeAreaWeight(rNorm float64, R, S int) float64 {
	if R <= 0 {
		return 0
	}
	area := 0.0
	if rNorm < 1e-9 {
		cut := 0.5 / float64(R)
		return math.Pi * cut * cut
	} else {
		ri := int(math.Round(rNorm * float64(R)))
		if ri < 1 {
			ri = 1
		}
		if ri > R {
			ri = R
		}
		rlo := (float64(ri) - 0.5) / float64(R)
		rhi := (float64(ri) + 0.5) / float64(R)
		if ri == R {
			rhi = 1.0
		}
		area = math.Pi * (rhi*rhi - rlo*rlo)
	}
	return area / float64(S)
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
