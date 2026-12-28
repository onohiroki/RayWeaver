package importer

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/onohiroki/rayweaver/internal/types"
)

// rayOpticsMediumAttrs holds the attributes used by the opticalglass medium
// classes serialized in RayOptics .roa gaps.
type rayOpticsMediumAttrs struct {
	Label         string     `json:"label"`
	GName         string     `json:"gname"`
	Name          string     `json:"name"`
	Coefs         roList     `json:"coefs"`
	InterpFormula string     `json:"interp_formula"`
	N             *optiFloat `json:"n"`
	V             *optiFloat `json:"v"`
	Wvls          roList     `json:"wvls"`
	Rndx          roList     `json:"rndx"`
	Kvals         roList     `json:"kvals"`
	CatalogName   string     `json:"_catalog_name"`
}

// rayOpticsMediumMaterial maps a RayOptics medium object to a RayWeaver
// material and registers any self-contained glass entry it needs.
func rayOpticsMediumMaterial(result *ParseResult, med *roTyped, id int, warn func(string, ...any)) types.Material {
	if med == nil {
		return types.Material{}
	}
	var ma rayOpticsMediumAttrs
	if err := json.Unmarshal(med.Attributes, &ma); err != nil {
		warn("surface %d: invalid material definition: %v; treated as air", id, err)
		return types.Material{}
	}
	switch med.Class() {
	case "", "Air":
		return types.Material{}
	case "ModelGlass":
		n, v := optiFloatValue(ma.N), optiFloatValue(ma.V)
		if n > 0 && v > 0 && !math.IsNaN(n) && !math.IsInf(n, 0) && !math.IsNaN(v) && !math.IsInf(v, 0) {
			return types.Material{ND: n, VD: v}
		}
		if n > 0 && !math.IsNaN(n) && !math.IsInf(n, 0) {
			warn("surface %d: ModelGlass has no V-number; imported as constant index %g", id, n)
			return types.Material{Key: addRayOpticsConstantGlass(result, n, ma.Label)}
		}
		warn("surface %d: ModelGlass has an invalid refractive index; treated as air", id)
		return types.Material{}
	case "ConstantIndex":
		n := optiFloatValue(ma.N)
		if n <= 0 || math.IsNaN(n) || math.IsInf(n, 0) {
			warn("surface %d: ConstantIndex has an invalid refractive index; treated as air", id)
			return types.Material{}
		}
		if math.Abs(n-1.0) < 1e-12 {
			return types.Material{}
		}
		return types.Material{Key: addRayOpticsConstantGlass(result, n, ma.Label)}
	case "InterpolatedMedium":
		return rayOpticsInterpolatedMaterial(result, &ma, id, warn)
	case "SchottGlass", "HoyaGlass", "OharaGlass", "HikariGlass", "SumitaGlass", "CDGMGlass":
		if key := addRayOpticsCatalogGlass(result, med.Class(), &ma, id, warn); key != "" {
			return types.Material{Key: key}
		}
		return types.Material{}
	default:
		warn("surface %d: material type %q is not supported; treated as air", id, med.Class())
		return types.Material{}
	}
}

// addRayOpticsConstantGlass registers a constant-index material. RayWeaver
// model glasses carry an Abbe number, so a catalog entry with the constant
// dispersion formula preserves the exact index.
func addRayOpticsConstantGlass(result *ParseResult, n float64, label string) string {
	base := strings.TrimSpace(label)
	if base == "" {
		base = fmt.Sprintf("RAYOPTICS_CONSTANT_%g", n)
	}
	key := base
	for suffix := 2; ; suffix++ {
		conflict := false
		for i := range result.GlassEntries {
			g := &result.GlassEntries[i]
			if !strings.EqualFold(g.Label, key) {
				continue
			}
			if g.Type == types.GlassTypeCatalog && g.DispersionFormula == types.Constant &&
				math.Abs(g.ND-n) < 1e-12 {
				return g.Label
			}
			conflict = true
			break
		}
		if !conflict {
			result.GlassEntries = append(result.GlassEntries, types.Glass{
				Type:              types.GlassTypeCatalog,
				Label:             key,
				Name:              key,
				DispersionFormula: types.Constant,
				ND:                n,
			})
			return key
		}
		key = fmt.Sprintf("%s_%d", base, suffix)
	}
}

// rayOpticsInterpolatedMaterial maps an InterpolatedMedium (wavelengths in nm,
// indices tabulated) to a RayWeaver tabulated glass.
func rayOpticsInterpolatedMaterial(result *ParseResult, ma *rayOpticsMediumAttrs, id int, warn func(string, ...any)) types.Material {
	label := strings.TrimSpace(ma.Label)
	if label == "" {
		label = strings.TrimSpace(ma.Name)
	}
	if label == "" {
		label = fmt.Sprintf("RAYOPTICS_TABLE_%d", id)
	}
	if len(ma.Wvls) == 0 || len(ma.Wvls) != len(ma.Rndx) {
		warn("surface %d: InterpolatedMedium %q has invalid wavelength/index tables; treated as air", id, label)
		return types.Material{}
	}
	if len(ma.Kvals) > 0 {
		warn("surface %d: absorption (k) of %q is not supported and was dropped", id, label)
	}
	table := make(types.RefractiveIndexTable, 0, len(ma.Wvls))
	for i := range ma.Wvls {
		nm := float64(ma.Wvls[i])
		n := float64(ma.Rndx[i])
		if nm <= 0 || n <= 0 || math.IsNaN(nm) || math.IsInf(nm, 0) || math.IsNaN(n) || math.IsInf(n, 0) {
			warn("surface %d: InterpolatedMedium %q contains an invalid sample; treated as air", id, label)
			return types.Material{}
		}
		table = append(table, types.RefractiveIndexEntry{
			Wavelength: nm * 1e-6, // nm -> mm
			Value:      n,
		})
	}
	sort.Slice(table, func(i, j int) bool { return table[i].Wavelength < table[j].Wavelength })

	key := label
	for suffix := 2; ; suffix++ {
		conflict := false
		for i := range result.GlassEntries {
			g := &result.GlassEntries[i]
			if !strings.EqualFold(g.Label, key) {
				continue
			}
			if g.Type == types.GlassTypeTabulated {
				return types.Material{Key: g.Label}
			}
			conflict = true
			break
		}
		if !conflict {
			result.GlassEntries = append(result.GlassEntries, types.Glass{
				Type:              types.GlassTypeTabulated,
				Label:             key,
				Name:              key,
				RefractiveIndices: table,
			})
			return types.Material{Key: key}
		}
		key = fmt.Sprintf("%s_%d", label, suffix)
	}
}

// addRayOpticsCatalogGlass registers a catalog glass from the coefficients
// stored in the .roa file. RayOptics vendor classes store the vendor formula
// with vendor-specific coefficient ordering:
//
//	SchottGlass/OharaGlass:            Sellmeier [B1,B2,B3,C1,C2,C3]
//	HoyaGlass/SumitaGlass:             n² = A0 + A1λ² + A2λ⁻² + ... + A5λ⁻⁸
//	HikariGlass:                       extended-3 [A0..A8] (λ², λ⁴, λ⁻² ...)
//	CDGMGlass:                         interp_formula selects sellmeier
//	                                   [K1,L1,K2,L2,K3,L3] or Schott polynomial
//
// The returned key is the glass name; addRayOpticsGlassEntry keeps a single
// entry per name and upgrades a name-only placeholder when coefficients become
// available.
func addRayOpticsCatalogGlass(result *ParseResult, class string, ma *rayOpticsMediumAttrs, id int, warn func(string, ...any)) string {
	name := strings.TrimSpace(ma.GName)
	if name == "" {
		name = strings.TrimSpace(ma.Label)
	}
	if name == "" {
		warn("surface %d: %s has no glass name; treated as air", id, class)
		return ""
	}
	coefs := make([]float64, len(ma.Coefs))
	for i, c := range ma.Coefs {
		v := float64(c)
		if math.IsNaN(v) || math.IsInf(v, 0) {
			warn("surface %d: %s glass %q has a non-finite coefficient; imported by name", id, class, name)
			addGlassEntry(result, name)
			return name
		}
		coefs[i] = v
	}

	var formula types.DispersionFormula
	var out []float64
	ok := true
	// Vendor Sellmeier tables (Schott/Ohara) list all B then all C; RayWeaver
	// pairs them [B1,C1,B2,C2,B3,C3].
	sellmeierFromOhara := func(c []float64) []float64 {
		return []float64{c[0], c[3], c[1], c[4], c[2], c[5]}
	}
	switch class {
	case "SchottGlass", "OharaGlass":
		// Both store the three Sellmeier terms as all B then all C;
		// RayWeaver pairs them [B1,C1,B2,C2,B3,C3].
		if len(coefs) == 6 {
			formula, out = types.Sellmeier1, sellmeierFromOhara(coefs)
		} else {
			ok = false
		}
	case "HoyaGlass", "SumitaGlass":
		// Hoya and Sumita use the Schott polynomial ordering.
		if len(coefs) >= 6 {
			formula, out = types.Schott, coefs[:6]
		} else {
			ok = false
		}
	case "HikariGlass":
		if len(coefs) >= 9 {
			formula, out = types.Extended3, coefs[:9]
		} else {
			ok = false
		}
	case "CDGMGlass":
		if strings.Contains(strings.ToLower(ma.InterpFormula), "sellmeier") {
			// CDGM's Sellmeier coefficients are paired [K1,L1,K2,L2,K3,L3].
			if len(coefs) == 6 {
				formula, out = types.Sellmeier1, coefs[:6]
			} else {
				ok = false
			}
		} else if len(coefs) >= 6 {
			formula, out = types.Schott, coefs[:6]
		} else {
			ok = false
		}
	default:
		ok = false
	}
	if !ok {
		warn("surface %d: %s glass %q has unexpected coefficients; imported by name", id, class, name)
		addGlassEntry(result, name)
		return name
	}
	manufacturer := map[string]string{
		"SchottGlass": "SCHOTT",
		"HoyaGlass":   "HOYA",
		"OharaGlass":  "OHARA",
		"HikariGlass": "HIKARI",
		"SumitaGlass": "SUMITA",
		"CDGMGlass":   "CDGM",
	}[class]
	entry := types.Glass{
		Type:              types.GlassTypeCatalog,
		Label:             name,
		Name:              name,
		Manufacturer:      manufacturer,
		DispersionFormula: formula,
		Coefficients:      out,
	}
	addRayOpticsGlassEntry(result, entry)
	return name
}

// addRayOpticsGlassEntry appends entry, deduplicating by case-insensitive
// label. A placeholder entry with no dispersion data (for example one created
// earlier from a bare name) is upgraded in place; a full entry is kept.
func addRayOpticsGlassEntry(result *ParseResult, entry types.Glass) {
	for i := range result.GlassEntries {
		g := &result.GlassEntries[i]
		if !strings.EqualFold(g.Label, entry.Label) {
			continue
		}
		if len(g.Coefficients) == 0 && len(g.RefractiveIndices) == 0 && g.DispersionFormula == "" {
			label := g.Label
			*g = entry
			if label != "" {
				g.Label = label
			}
		}
		return
	}
	result.GlassEntries = append(result.GlassEntries, entry)
}
