// Package analysis holds the optical analyses exposed by `rayweave analysis`.
// Each function returns numeric data only; rendering belongs to internal/graph.
package analysis

import (
	"math"

	"github.com/hiroki/rayweaver/internal/chief"
	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/paraxial"
	"github.com/hiroki/rayweaver/internal/surface"
	"github.com/hiroki/rayweaver/internal/types"
)

// Context is the prepared system and sampling shared by every analysis.
type Context struct {
	System              types.System
	Fields              []types.FieldDef
	Wavelengths         []types.WavelengthSample
	ReferenceWavelength float64
	Glass               *glass.Catalog
	Polarization        types.JonesVector
	NumRays             int
	ReferenceSurface    int
	ChiefDefinition     string
	ObjectHeight        float64
}

func (c Context) refIndex() int {
	if c.ReferenceSurface > 0 {
		for i := range c.System.Surfaces {
			if c.System.Surfaces[i].ID == c.ReferenceSurface {
				return i
			}
		}
	}
	return len(c.System.Surfaces) - 1
}

func (c Context) localImagePoint(p types.Vec3) (float64, float64) {
	k := c.refIndex()
	if k < 0 || k >= len(c.System.Surfaces) {
		return p.X, p.Y
	}
	s := c.System.Surfaces[k]
	if s.GlobalToLocal == (types.Mat4{}) {
		return p.X, p.Y
	}
	l := s.GlobalToLocal.MultiplyPoint(p)
	return l.X, l.Y
}

func (c Context) wavelengths() []float64 {
	if len(c.Wavelengths) == 0 {
		return []float64{c.ReferenceWavelength}
	}
	out := make([]float64, 0, len(c.Wavelengths))
	for _, w := range c.Wavelengths {
		if w.Value > 0 {
			out = append(out, w.Value)
		}
	}
	if len(out) == 0 {
		return []float64{c.ReferenceWavelength}
	}
	return out
}

func (c Context) chiefs(fields []types.FieldDef, wavelength float64, numRays int, dump bool, grid types.GridType, fan *types.RayFanConfig, rings, spokes int) []chief.Result {
	if numRays <= 0 {
		numRays = c.NumRays
	}
	if numRays <= 0 {
		numRays = 128
	}
	return chief.DetermineChiefRaysGridMode(
		c.System, fields, c.ReferenceSurface, numRays, c.Glass, c.Polarization,
		wavelength, dump, grid, nil, fan, nil, c.System.Pupil, rings, spokes, c.ChiefDefinition,
	)
}

func chiefLocal(c Context, r chief.Result) (float64, float64) {
	return c.localImagePoint(r.ImageHeight)
}

func radial(x, y float64) float64 { return math.Hypot(x, y) }

func copySurfaces(s []types.Surface) []types.Surface {
	out := append([]types.Surface(nil), s...)
	surface.Precompute(out)
	return out
}

// paraxialAt returns first-order data for one wavelength.
func (c Context) paraxialAt(wavelength float64) types.ParaxialResult {
	return paraxial.Compute(c.System, wavelength, c.Glass, c.ObjectHeight, nil)
}
