package importer

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/onohiroki/rayweaver/internal/types"
)

type optilandMaterialDef struct {
	Dispersion *optilandDispersion `json:"dispersion"`
	Extinction *optilandExtinction `json:"extinction"`
}

type optilandDispersion struct {
	Kind            string      `json:"kind"`
	WavelengthsUm   []optiFloat `json:"wavelengths_um"`
	Indices         []optiFloat `json:"indices"`
	Formula         string      `json:"formula"`
	Coefficients    []optiFloat `json:"coefficients"`
	WavelengthRange []optiFloat `json:"wavelength_range_um"`
}

type optilandExtinction struct {
	Kind          string      `json:"kind"`
	WavelengthsUm []optiFloat `json:"wavelengths_um"`
	Values        []optiFloat `json:"values"`
}

// addOptilandDataGlass converts a self-contained Optiland DataMaterial into a
// RayWeaver catalog/tabulated glass entry and returns its key. Nativity maps
// the dispersion formulas with an exact RayWeaver equivalent (Sellmeier,
// Laurent/Extended3, Cauchy and Sellmeier form 6); the rest are sampled into a
// refractive-index table over the stated (or document-wavelength) range.
func addOptilandDataGlass(result *ParseResult, mat *optilandMaterial, id int, warn func(string, ...any)) string {
	if mat.Definition == nil || mat.Definition.Dispersion == nil {
		warn("surface %d: DataMaterial has no dispersion definition", id)
		return ""
	}
	key := strings.TrimSpace(mat.Name)
	if key == "" {
		key = fmt.Sprintf("OPTILAND_DATA_%d", id)
	}
	for _, g := range result.GlassEntries {
		if strings.EqualFold(g.Label, key) {
			return key
		}
	}
	if mat.Definition.Extinction != nil && len(mat.Definition.Extinction.Values) > 0 {
		warn("surface %d: extinction (k) of %q is not supported and was dropped", id, key)
	}
	disp := mat.Definition.Dispersion
	switch disp.Kind {
	case "tabulated":
		if len(disp.WavelengthsUm) == 0 || len(disp.WavelengthsUm) != len(disp.Indices) {
			warn("surface %d: DataMaterial %q has invalid tabulated dispersion", id, key)
			return ""
		}
		table := make(types.RefractiveIndexTable, 0, len(disp.WavelengthsUm))
		for i := range disp.WavelengthsUm {
			um := float64(disp.WavelengthsUm[i])
			n := float64(disp.Indices[i])
			if um <= 0 || math.IsNaN(um) || math.IsNaN(n) || n <= 0 {
				warn("surface %d: DataMaterial %q contains an invalid sample", id, key)
				return ""
			}
			table = append(table, types.RefractiveIndexEntry{Wavelength: um * 1e-3, Value: n})
		}
		sort.Slice(table, func(i, j int) bool { return table[i].Wavelength < table[j].Wavelength })
		result.GlassEntries = append(result.GlassEntries, types.Glass{
			Type:              types.GlassTypeTabulated,
			Label:             key,
			Name:              key,
			RefractiveIndices: table,
		})
		return key
	case "formula":
		coeffs := make([]float64, len(disp.Coefficients))
		for i, c := range disp.Coefficients {
			coeffs[i] = float64(c)
		}
		if formula, gc, ok := optilandFormulaToGlass(disp.Formula, coeffs); ok {
			entry := types.Glass{
				Type:              types.GlassTypeCatalog,
				Label:             key,
				Name:              key,
				DispersionFormula: formula,
				Coefficients:      gc,
			}
			if len(disp.WavelengthRange) == 2 {
				lo, hi := float64(disp.WavelengthRange[0]), float64(disp.WavelengthRange[1])
				if lo > 0 && hi > lo {
					entry.WavelengthMin = lo * 1e-3
					entry.WavelengthMax = hi * 1e-3
				}
			}
			result.GlassEntries = append(result.GlassEntries, entry)
			return key
		}
		// No exact formula match: sample the Optiland formula into a table.
		lo, hi := optilandSampleRange(disp, result)
		table, ok := sampleOptilandFormula(disp.Formula, coeffs, lo, hi, 241)
		if !ok {
			warn("surface %d: DataMaterial %q dispersion formula %q is not representable", id, key, disp.Formula)
			return ""
		}
		warn("surface %d: DataMaterial %q formula %q mapped to a tabulated n table over %g..%g um", id, key, disp.Formula, lo, hi)
		result.GlassEntries = append(result.GlassEntries, types.Glass{
			Type:              types.GlassTypeTabulated,
			Label:             key,
			Name:              key,
			RefractiveIndices: table,
		})
		return key
	default:
		if disp.Kind != "" {
			warn("surface %d: DataMaterial dispersion kind %q is not supported", id, disp.Kind)
		}
		return ""
	}
}

// optilandFormulaToGlass maps the refractiveindex.info formula identifiers to
// the RayWeaver glass dispersion formulas where the algebra is identical.
//
// formula 1/2: Sellmeier 1 with squared/direct resonance terms (constant term
// must be zero, 1..3 pairs).
// formula 3: sqrt power series matching either the Laurent/Schott exponents
// (2, -2, -4, -6, -8) or AGF Extended3 (2, 4, -2, -4, -6, -8, -10, -12).
// formula 5: direct power series matching Cauchy (-2, -4, -6, ...).
func optilandFormulaToGlass(formula string, c []float64) (types.DispersionFormula, []float64, bool) {
	allFinite := func() bool {
		for _, v := range c {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return false
			}
		}
		return true
	}
	if !allFinite() {
		return "", nil, false
	}
	switch formula {
	case "formula 1", "formula 2":
		if len(c) < 3 || len(c)%2 == 0 || c[0] != 0 {
			return "", nil, false
		}
		pairs := (len(c) - 1) / 2
		if pairs > 3 {
			return "", nil, false
		}
		out := make([]float64, 6)
		for i := 0; i < pairs; i++ {
			b, cc := c[1+2*i], c[2+2*i]
			if formula == "formula 1" {
				cc *= cc
			}
			out[2*i], out[2*i+1] = b, cc
		}
		return types.Sellmeier1, out, true
	case "formula 3":
		if len(c) < 1 || len(c)%2 == 0 {
			return "", nil, false
		}
		// Pairs are (coefficient, exponent) after the constant c[0].
		exps := make([]float64, 0, (len(c)-1)/2)
		vals := make([]float64, 0, (len(c)-1)/2)
		for i := 1; i+1 < len(c); i += 2 {
			vals = append(vals, c[i])
			exps = append(exps, c[i+1])
		}
		matchPattern := func(want []float64) bool {
			if len(exps) != len(want) {
				return false
			}
			for i := range want {
				if exps[i] != want[i] {
					return false
				}
			}
			return true
		}
		if matchPattern([]float64{2, -2, -4, -6, -8}) {
			// RayWeaver Laurent/Schott: n^2 = A0 + A1 l^2 + A2 l^-2 + ... + A5 l^-8.
			out := []float64{c[0], vals[0], vals[1], vals[2], vals[3], vals[4]}
			return types.Laurent, out, true
		}
		if matchPattern([]float64{2, 4, -2, -4, -6, -8, -10, -12}) {
			// AGF Extended3: A0 + A1 l^2 + A2 l^4 + A3 l^-2 + ... + A8 l^-12.
			out := make([]float64, 0, 9)
			out = append(out, c[0])
			for i := 0; i < 8; i++ {
				out = append(out, vals[i])
			}
			return types.Extended3, out, true
		}
		return "", nil, false
	case "formula 5":
		if len(c) < 3 || len(c)%2 == 0 {
			return "", nil, false
		}
		out := []float64{c[0]}
		want := -2.0
		for i := 1; i+1 < len(c); i += 2 {
			if c[i+1] != want {
				return "", nil, false
			}
			out = append(out, c[i])
			want -= 2
		}
		return types.Cauchy, out, true
	}
	return "", nil, false
}

// optilandSampleRange picks the wavelength range (um) for sampling a formula
// that has no direct RayWeaver equivalent: the stated formula range, else a
// window around the document wavelengths extended to cover 0.2..2.0 um.
func optilandSampleRange(disp *optilandDispersion, result *ParseResult) (lo, hi float64) {
	if len(disp.WavelengthRange) == 2 {
		a, b := float64(disp.WavelengthRange[0]), float64(disp.WavelengthRange[1])
		if a > 0 && b > a {
			return a, b
		}
	}
	lo, hi = 0.2, 2.0
	for _, wl := range result.Wavelengths {
		um := wl.Value * 1000
		if um > 0 {
			if um < lo {
				lo = um * 0.5
			}
			if um > hi {
				hi = um * 1.5
			}
		}
	}
	if lo < 0.05 {
		lo = 0.05
	}
	return lo, hi
}

func sampleOptilandFormula(formula string, c []float64, lo, hi float64, n int) (types.RefractiveIndexTable, bool) {
	if n < 3 || !(hi > lo) || lo <= 0 {
		return nil, false
	}
	table := make(types.RefractiveIndexTable, 0, n)
	step := (hi - lo) / float64(n-1)
	for i := 0; i < n; i++ {
		um := lo + step*float64(i)
		v, ok := optilandFormulaN(formula, c, um)
		if !ok || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
			return nil, false
		}
		table = append(table, types.RefractiveIndexEntry{Wavelength: um * 1e-3, Value: v})
	}
	return table, true
}

// optilandFormulaN evaluates Optiland's refractiveindex.info dispersion
// formulas (wavelength in um) for the table fallback.
func optilandFormulaN(formula string, c []float64, w float64) (float64, bool) {
	if len(c) == 0 || w <= 0 || math.IsNaN(w) || math.IsInf(w, 0) {
		return 0, false
	}
	l2 := w * w
	sellmeier := func(squared bool) (float64, bool) {
		if len(c) < 1 || len(c)%2 == 0 {
			return 0, false
		}
		v := 1 + c[0]
		for i := 1; i+1 < len(c); i += 2 {
			res := c[i+1]
			if squared {
				res *= res
			}
			den := l2 - res
			if den == 0 {
				return 0, false
			}
			v += c[i] * l2 / den
		}
		return math.Sqrt(v), true
	}
	switch formula {
	case "formula 1":
		return sellmeier(true)
	case "formula 2":
		return sellmeier(false)
	case "formula 3":
		if len(c) < 1 || len(c)%2 == 0 {
			return 0, false
		}
		v := c[0]
		for i := 1; i+1 < len(c); i += 2 {
			v += c[i] * math.Pow(w, c[i+1])
		}
		return math.Sqrt(v), true
	case "formula 4":
		if len(c) < 9 || len(c)%2 == 0 {
			return 0, false
		}
		d1 := l2 - math.Pow(c[3], c[4])
		d2 := l2 - math.Pow(c[7], c[8])
		if d1 == 0 || d2 == 0 {
			return 0, false
		}
		v := c[0] + c[1]*math.Pow(w, c[2])/d1 + c[5]*math.Pow(w, c[6])/d2
		for i := 9; i+1 < len(c); i += 2 {
			v += c[i] * math.Pow(w, c[i+1])
		}
		return math.Sqrt(v), true
	case "formula 5":
		if len(c) < 1 || len(c)%2 == 0 {
			return 0, false
		}
		v := c[0]
		for i := 1; i+1 < len(c); i += 2 {
			v += c[i] * math.Pow(w, c[i+1])
		}
		return v, true
	case "formula 6":
		if len(c) < 1 || len(c)%2 == 0 {
			return 0, false
		}
		v := 1 + c[0]
		inv := 1 / l2
		for i := 1; i+1 < len(c); i += 2 {
			den := c[i+1] - inv
			if den == 0 {
				return 0, false
			}
			v += c[i] / den
		}
		return v, true
	case "formula 7":
		if len(c) < 3 {
			return 0, false
		}
		den := l2 - 0.028
		if den == 0 {
			return 0, false
		}
		res := 1 / den
		v := c[0] + c[1]*res + c[2]*res*res
		for i := 3; i < len(c); i++ {
			v += c[i] * math.Pow(w, float64(2*(i-2)))
		}
		return v, true
	case "formula 8":
		if len(c) != 4 {
			return 0, false
		}
		den := l2 - c[2]
		if den == 0 {
			return 0, false
		}
		v := c[0] + c[1]*l2/den + c[3]*l2
		num := 1 + 2*v
		den2 := 1 - v
		if den2 == 0 || num/den2 < 0 {
			return 0, false
		}
		return math.Sqrt(num / den2), true
	case "formula 9":
		if len(c) != 6 {
			return 0, false
		}
		den := l2 - c[2]
		if den == 0 {
			return 0, false
		}
		d := w - c[4]
		dd := d*d + c[5]
		if dd == 0 {
			return 0, false
		}
		v := c[0] + c[1]/den + c[3]*d/dd
		return math.Sqrt(v), true
	}
	return 0, false
}
