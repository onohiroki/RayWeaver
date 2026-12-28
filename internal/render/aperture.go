package render

import (
	"math"

	"github.com/onohiroki/rayweaver/internal/types"
)

// displayAperture is the resolved drawing geometry of one panel: the
// semi-diameter every surface is drawn at and the surfaces whose height was
// taken from the traced rays because the document declares no clear aperture.
type displayAperture struct {
	semi      []float64
	fallbacks []int
}

// FallbackApertureSurfaceIDs returns the surfaces whose drawn aperture had to
// fall back to the traced ray height (no fixed diameter, computed report or
// max_diameter cap). The plot command warns with this list.
func FallbackApertureSurfaceIDs(cfg Config) []int {
	return resolveDisplayAperture(cfg).fallbacks
}

// resolveDisplayAperture resolves every surface's drawn semi-diameter. The
// clear aperture order is diameter, computed_diameter, max_diameter; a surface
// with none falls back to the maximum radial height the panel's own drawn rays
// reach on it (capped by max_diameter), then to its element partner, then to
// the largest resolved height in the system. Nothing is written back to the
// surfaces: this is display-only, so plot can draw a lens coherently even
// before a fit pass has run.
func resolveDisplayAperture(cfg Config) displayAperture {
	surfaces := cfg.Surfaces
	n := len(surfaces)
	res := displayAperture{semi: make([]float64, n)}
	if n == 0 {
		return res
	}
	rayHeight := raySurfaceHeights(cfg)
	resolved := make([]bool, n)
	fallback := make(map[int]bool, n)

	for i := range surfaces {
		s := &surfaces[i]
		if d := s.ReportDiameter(); d > 0 {
			res.semi[i] = clampDrawSemi(*s, d/2)
			resolved[i] = true
			continue
		}
		if h := rayHeight[s.ID]; h > 0 {
			if s.MaxDiameter > 0 && h > s.MaxDiameter/2 {
				h = s.MaxDiameter / 2
			}
			res.semi[i] = clampDrawSemi(*s, h)
			resolved[i] = true
			fallback[s.ID] = true
		}
	}

	// A surface the rays did not reach can share its element partner's height.
	for _, pair := range findElementPairs(surfaces) {
		r1, r2 := pair[0], pair[1]
		switch {
		case resolved[r1] && !resolved[r2]:
			res.semi[r2] = clampDrawSemi(surfaces[r2], res.semi[r1])
			resolved[r2] = true
			fallback[surfaces[r2].ID] = true
		case !resolved[r1] && resolved[r2]:
			res.semi[r1] = clampDrawSemi(surfaces[r1], res.semi[r2])
			resolved[r1] = true
			fallback[surfaces[r1].ID] = true
		}
	}

	globalMax := 0.0
	for i := range surfaces {
		if resolved[i] && res.semi[i] > globalMax {
			globalMax = res.semi[i]
		}
	}
	if globalMax <= 0 {
		globalMax = 1.0
	}
	for i := range surfaces {
		if resolved[i] {
			continue
		}
		res.semi[i] = clampDrawSemi(surfaces[i], globalMax)
		resolved[i] = true
		fallback[surfaces[i].ID] = true
	}

	// Only warn for surfaces the diagram actually draws: element surfaces and
	// mirrors. An un-apertured image plane or object plane is normal.
	drawn := make(map[int]bool, n)
	for _, pair := range findElementPairs(surfaces) {
		drawn[surfaces[pair[0]].ID] = true
		drawn[surfaces[pair[1]].ID] = true
	}
	for i := range surfaces {
		if surfaces[i].Reflects() {
			drawn[surfaces[i].ID] = true
		}
	}
	for i := range surfaces {
		if fallback[surfaces[i].ID] && drawn[surfaces[i].ID] {
			res.fallbacks = append(res.fallbacks, surfaces[i].ID)
		}
	}
	return res
}

func clampDrawSemi(s types.Surface, h float64) float64 {
	if r := math.Abs(s.Radius()); r > 0 && h > r {
		h = r
	}
	if h <= 0 {
		h = 1.0
	}
	return h
}

// raySurfaceHeights collects the maximum surface-local radial height of the
// rays the panel will actually draw. It follows the same invalid-ray policy
// and fan sampling as buildRayPaths, so hidden rays never size the lens.
func raySurfaceHeights(cfg Config) map[int]float64 {
	heights := make(map[int]float64)
	if len(cfg.Surfaces) == 0 {
		return heights
	}
	byID := make(map[int]*types.Surface, len(cfg.Surfaces))
	for i := range cfg.Surfaces {
		byID[cfg.Surfaces[i].ID] = &cfg.Surfaces[i]
	}
	add := func(path []types.SurfaceResult) {
		for _, sr := range path {
			s, ok := byID[sr.SurfaceID]
			if !ok {
				continue
			}
			p := sr.Position
			if s.GlobalToLocal[3][3] != 0 {
				p = s.GlobalToLocal.MultiplyPoint(p)
			}
			h := math.Hypot(p.X, p.Y)
			if h > heights[sr.SurfaceID] {
				heights[sr.SurfaceID] = h
			}
		}
	}

	for _, r := range cfg.Results {
		if path := drawnSurfacePath(r.Surfaces, cfg.InvalidRays); path != nil {
			add(path)
		}
	}
	if cfg.MaxFanRays <= 0 {
		return heights
	}
	for _, cr := range cfg.ChiefRays {
		if cr.RayFan == nil {
			continue
		}
		addFan := func(points []types.FanPoint) {
			for _, fp := range sampleFanPoints(points, cfg.MaxFanRays) {
				if path := drawnSurfacePath(fp.Path, cfg.InvalidRays); path != nil {
					add(path)
				}
			}
		}
		addFan(cr.RayFan.Meridional)
		for _, rf := range cr.RayFan.Rotated {
			addFan(rf.Points)
		}
	}
	return heights
}

// drawnSurfacePath returns the part of a ray path the renderer draws under the
// invalid-ray mode, mirroring invalidRayPath (nil = the ray is not drawn).
func drawnSurfacePath(surfaces []types.SurfaceResult, invalid InvalidRayMode) []types.SurfaceResult {
	if len(surfaces) < 2 {
		return nil
	}
	clipTo := len(surfaces)
	found := false
	for i := range surfaces {
		if surfaces[i].ErrorCode == "" {
			continue
		}
		found = true
		if clipTo > i+1 {
			clipTo = i + 1
		}
	}
	if !found {
		return surfaces
	}
	switch invalid {
	case InvalidRayShow:
		return surfaces
	case InvalidRayHide:
		return nil
	default: // InvalidRayClip
		if clipTo < 2 {
			return nil
		}
		return surfaces[:clipTo]
	}
}
