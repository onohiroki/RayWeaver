package exporter

import (
	"math"
	"sort"

	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/types"
)

// optilandDataMaterialFor writes a RayWeaver catalog/tabulated glass entry as
// a self-contained Optiland DataMaterial when it has explicit dispersion data
// (native formula where the algebra matches, otherwise a sampled table).
// Plain named/model glasses return nil so the caller keeps the Material name.
func optilandDataMaterialFor(g *types.Glass, name string, warn Warn, id int) any {
	if g == nil {
		return nil
	}
	if g.Type == types.GlassTypeTabulated && len(g.RefractiveIndices) > 0 {
		pairs := make([]struct{ um, n float64 }, 0, len(g.RefractiveIndices))
		for _, e := range g.RefractiveIndices {
			if e.Wavelength > 0 && math.Abs(e.Value) > 0 {
				pairs = append(pairs, struct{ um, n float64 }{e.Wavelength * 1000, e.Value})
			}
		}
		if len(pairs) > 0 {
			sort.Slice(pairs, func(i, j int) bool { return pairs[i].um < pairs[j].um })
			waves := make([]float64, len(pairs))
			indices := make([]float64, len(pairs))
			for i, p := range pairs {
				waves[i], indices[i] = p.um, p.n
			}
			return optilandDataMaterial(name, map[string]any{
				"kind":           "tabulated",
				"wavelengths_um": waves,
				"indices":        indices,
			})
		}
	}
	if g.Type == types.GlassTypeCatalog && len(g.Coefficients) > 0 {
		if formula, coeffs, ok := glassFormulaToOptiland(g.DispersionFormula, g.Coefficients); ok {
			return optilandDataMaterial(name, map[string]any{
				"kind":                "formula",
				"formula":             formula,
				"coefficients":        coeffs,
				"wavelength_range_um": optilandWavelengthRange(g),
			})
		}
		// No exact Optiland formula: sample RayWeaver's evaluation into a table.
		lo, hi := 0.0002, 0.002 // 0.2..2.0 um in mm
		if g.WavelengthMin > 0 && g.WavelengthMax > g.WavelengthMin {
			lo, hi = g.WavelengthMin, g.WavelengthMax
		}
		const n = 121
		waves := make([]float64, 0, n)
		indices := make([]float64, 0, n)
		for i := 0; i < n; i++ {
			w := lo + (hi-lo)*float64(i)/float64(n-1)
			v, err := glass.CalcRefractiveIndex(g, w)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
				warnf(warn, "surface %d: glass %q dispersion cannot be represented in Optiland", id, name)
				return nil
			}
			waves = append(waves, w*1000)
			indices = append(indices, v)
		}
		warnf(warn, "surface %d: glass %q dispersion formula mapped to a tabulated DataMaterial", id, name)
		return optilandDataMaterial(name, map[string]any{
			"kind":           "tabulated",
			"wavelengths_um": waves,
			"indices":        indices,
		})
	}
	return nil
}

func optilandDataMaterial(name string, dispersion map[string]any) any {
	return map[string]any{
		"type":              "DataMaterial",
		"propagation_model": map[string]any{"class": "HomogeneousPropagation"},
		"name":              name,
		"definition": map[string]any{
			"dispersion": dispersion,
			"extinction": nil,
			"thermal":    nil,
		},
		"bounds":   "clamp",
		"metadata": map[string]any{},
	}
}

func optilandWavelengthRange(g *types.Glass) any {
	if g.WavelengthMin > 0 && g.WavelengthMax > g.WavelengthMin {
		return []float64{g.WavelengthMin * 1000, g.WavelengthMax * 1000}
	}
	return nil
}

// glassFormulaToOptiland is the inverse of the importer's formula mapping.
func glassFormulaToOptiland(formula types.DispersionFormula, c []float64) (string, []float64, bool) {
	finite := func(vals ...float64) bool {
		for _, v := range vals {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return false
			}
		}
		return true
	}
	if len(c) == 0 || !finite(c...) {
		return "", nil, false
	}
	switch formula {
	case types.Sellmeier1:
		if len(c) < 6 {
			return "", nil, false
		}
		out := make([]float64, 0, 7)
		out = append(out, 0)
		out = append(out, c[:6]...)
		return "formula 2", out, true
	case types.Extended2:
		if len(c) < 10 {
			return "", nil, false
		}
		out := make([]float64, 0, 11)
		out = append(out, 0)
		out = append(out, c[:10]...)
		return "formula 2", out, true
	case types.Schott, types.Laurent:
		if len(c) < 6 {
			return "", nil, false
		}
		return "formula 3", []float64{
			c[0], c[1], 2, c[2], -2, c[3], -4, c[4], -6, c[5], -8,
		}, true
	case types.Extended3:
		if len(c) < 9 {
			return "", nil, false
		}
		return "formula 3", []float64{
			c[0],
			c[1], 2,
			c[2], 4,
			c[3], -2,
			c[4], -4,
			c[5], -6,
			c[6], -8,
			c[7], -10,
			c[8], -12,
		}, true
	case types.Cauchy:
		out := make([]float64, 0, 2*len(c)-1)
		out = append(out, c[0])
		for i := 1; i < len(c); i++ {
			out = append(out, c[i], float64(-2*i))
		}
		return "formula 5", out, true
	}
	return "", nil, false
}
