package exporter

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/raymath"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

// Optiland's native JSON is JSON with Python's allow_nan convention: infinite
// radii/positions are written as bare Infinity tokens, which RFC 8259 JSON
// does not allow. We emit the same tokens after encoding finite numbers with
// the standard library (which refuses non-finite floats).
const (
	optilandInfSentinel    = "__RAYWEAVE_OPTILAND_INFINITY__"
	optilandNegInfSentinel = "__RAYWEAVE_OPTILAND_NEG_INFINITY__"
	optilandNaNSentinel    = "__RAYWEAVE_OPTILAND_NAN__"
)

// optilandNumber marshals finite floats normally and non-finite floats as
// quoted sentinels that WriteOptiland replaces with bare Python JSON tokens.
type optilandNumber float64

func (f optilandNumber) MarshalJSON() ([]byte, error) {
	v := float64(f)
	switch {
	case math.IsInf(v, 1):
		return []byte(`"` + optilandInfSentinel + `"`), nil
	case math.IsInf(v, -1):
		return []byte(`"` + optilandNegInfSentinel + `"`), nil
	case math.IsNaN(v):
		return []byte(`"` + optilandNaNSentinel + `"`), nil
	}
	return json.Marshal(v)
}

type optilandOutDoc struct {
	Version      json.Number             `json:"version"`
	Name         any                     `json:"name"`
	Aperture     any                     `json:"aperture"`
	Fields       optilandOutFields       `json:"fields"`
	Wavelengths  optilandOutWavelengths  `json:"wavelengths"`
	Apodization  any                     `json:"apodization"`
	Pickups      []any                   `json:"pickups"`
	Solves       optilandOutSolves       `json:"solves"`
	SurfaceGroup optilandOutSurfaceGroup `json:"surface_group"`
	RayTracer    optilandOutRayTracer    `json:"ray_tracer"`
}

type optilandOutSolves struct {
	Solves []any `json:"solves"`
}

type optilandOutRayTracer struct {
	RayAimingConfig optilandOutRayAiming `json:"ray_aiming_config"`
}

type optilandOutRayAiming struct {
	Mode    string  `json:"mode"`
	MaxIter int     `json:"max_iter"`
	Tol     float64 `json:"tol"`
}

type optilandOutFields struct {
	Fields          []optilandOutField  `json:"fields"`
	Telecentric     bool                `json:"telecentric"`
	FieldDefinition optilandOutFieldDef `json:"field_definition"`
}

type optilandOutFieldDef struct {
	FieldType string `json:"field_type"`
}

type optilandOutField struct {
	X      optilandNumber `json:"x"`
	Y      optilandNumber `json:"y"`
	VX     optilandNumber `json:"vx"`
	VY     optilandNumber `json:"vy"`
	Weight optilandNumber `json:"weight"`
}

type optilandOutWavelengths struct {
	Wavelengths  []optilandOutWavelength `json:"wavelengths"`
	Polarization string                  `json:"polarization"`
}

type optilandOutWavelength struct {
	Value     optilandNumber `json:"value"`
	IsPrimary bool           `json:"is_primary"`
	Unit      string         `json:"unit"`
	Weight    optilandNumber `json:"weight"`
}

type optilandOutSurfaceGroup struct {
	Surfaces []any `json:"surfaces"`
}

type optilandOutObjectSurface struct {
	Type         string              `json:"type"`
	Geometry     optilandOutGeometry `json:"geometry"`
	MaterialPost any                 `json:"material_post"`
	Comment      string              `json:"comment"`
}

type optilandOutSurface struct {
	Type             string                 `json:"type"`
	Thickness        optilandNumber         `json:"thickness"`
	Geometry         optilandOutGeometry    `json:"geometry"`
	MaterialPost     any                    `json:"material_post"`
	IsStop           bool                   `json:"is_stop"`
	Aperture         any                    `json:"aperture"`
	Comment          string                 `json:"comment"`
	InteractionModel optilandOutInteraction `json:"interaction_model"`
}

type optilandOutInteraction struct {
	Type         string                   `json:"type"`
	IsReflective bool                     `json:"is_reflective"`
	Coating      any                      `json:"coating"`
	BSDF         any                      `json:"bsdf"`
	FocalLength  *optilandNumber          `json:"focal_length,omitempty"`
	PhaseProfile *optilandOutPhaseProfile `json:"phase_profile,omitempty"`
}

type optilandOutPhaseProfile struct {
	PhaseType    string           `json:"phase_type"`
	Coefficients []optilandNumber `json:"coefficients"`
}

type optilandOutCS struct {
	X           optilandNumber `json:"x"`
	Y           optilandNumber `json:"y"`
	Z           optilandNumber `json:"z"`
	RX          optilandNumber `json:"rx"`
	RY          optilandNumber `json:"ry"`
	RZ          optilandNumber `json:"rz"`
	ReferenceCS any            `json:"reference_cs"`
}

type optilandOutGeometry struct {
	Type         string            `json:"type"`
	CS           optilandOutCS     `json:"cs"`
	Radius       optilandNumber    `json:"radius"`
	Conic        *optilandNumber   `json:"conic,omitempty"`
	Tol          *optilandNumber   `json:"tol,omitempty"`
	MaxIter      *int              `json:"max_iter,omitempty"`
	Coefficients *[]optilandNumber `json:"coefficients,omitempty"`
}

type optilandOutAperture struct {
	Type string         `json:"type"`
	RMax optilandNumber `json:"r_max"`
	RMin optilandNumber `json:"r_min"`
}

// WriteOptiland renders the selected configs as Optiland native JSON. One
// config is written as a single Optic document; several are written as a
// MultiConfiguration document ({"version": 1, "configurations": [...],
// "links": []}). The inverse of ParseOptiland. Fields, wavelengths, apertures
// and stops come from each selected config. Unsupported RayWeaver features
// (Zernike aspheres, coatings, dispersion of model glasses) are reported
// through warn and exported best-effort; decenters/tilts are written into each
// surface's geometry.cs as Optiland absolute coordinate systems and fold
// mirrors become is_reflective surfaces at their folded absolute pose.
func WriteOptiland(input *types.Input, configs []int, gc *glass.Catalog, warn Warn) ([]byte, error) {
	if len(configs) == 0 {
		return nil, fmt.Errorf("no configs to export")
	}
	for _, idx := range configs {
		if idx < 0 || idx >= len(input.Configs) {
			return nil, fmt.Errorf("config index %d out of range", idx)
		}
	}
	input = withMaterializedStop(input, configs, gc, warn)
	docs := make([]optilandOutDoc, 0, len(configs))
	for _, idx := range configs {
		doc, err := buildOptilandOptic(input, idx, gc, warn)
		if err != nil {
			return nil, err
		}
		docs = append(docs, doc)
	}
	var payload any
	if len(docs) == 1 {
		payload = docs[0]
	} else {
		payload = optilandOutMultiDoc{
			Version:        json.Number("1"),
			Configurations: docs,
			Links:          []any{},
		}
	}
	out, err := json.MarshalIndent(payload, "", " ")
	if err != nil {
		return nil, err
	}
	out = optilandNonFiniteTokens(out)
	out = append(bytes.TrimRight(out, " \n"), '\n')
	return out, nil
}

// optilandOutMultiDoc is Optiland's MultiConfiguration serialization
// (MultiConfiguration.to_dict / from_dict).
type optilandOutMultiDoc struct {
	Version        json.Number      `json:"version"`
	Configurations []optilandOutDoc `json:"configurations"`
	Links          []any            `json:"links"`
}

func buildOptilandOptic(input *types.Input, configIdx int, gc *glass.Catalog, warn Warn) (optilandOutDoc, error) {
	cfg := &input.Configs[configIdx]
	if len(cfg.Surfaces) == 0 {
		return optilandOutDoc{}, fmt.Errorf("config %q has no surfaces", cfg.ID)
	}

	fields := cfg.Fields
	ftyp := dominantFieldClass(fields, warn)

	objectZ := optilandNumber(math.Inf(-1))
	if ftyp == fieldObjectHeight {
		if oz := firstObjectZ(fields); oz != 0 && !math.IsInf(oz, 0) && !math.IsNaN(oz) {
			objectZ = optilandNumber(oz)
		} else {
			warnf(warn, "object-height fields without a finite object_z; object surface left at infinity")
		}
	}

	name := configName(input, cfg)
	var nameOut any
	if name != "" {
		nameOut = name
	}

	// Fields: choose the definition matching the dominant class.
	fieldType := "AngleField"
	switch ftyp {
	case fieldObjectHeight:
		fieldType = "ObjectHeightField"
	case fieldImageHeight:
		fieldType = optilandImageHeightFieldType(fields, warn)
	}
	outFields := make([]optilandOutField, 0, len(fields))
	for i := range fields {
		f := &fields[i]
		x, y := fieldXY(f)
		var vx, vy float64
		if f.Vignetting != nil {
			v := f.Vignetting
			if v.DecenterX != 0 || v.DecenterY != 0 || v.Tangent != 0 {
				warnf(warn, "field %d: vignetting decenter/tangent is not representable in Optiland; only compression is exported", i)
			}
			vx, vy = v.CompressionX, v.CompressionY
		}
		w := f.Weight
		outFields = append(outFields, optilandOutField{
			X:      optilandNumber(x),
			Y:      optilandNumber(y),
			VX:     optilandNumber(vx),
			VY:     optilandNumber(vy),
			Weight: optilandNumber(w),
		})
	}

	// Wavelengths: RayWeaver stores mm, Optiland's default unit is um.
	wavelengths, primary, err := exportWavelengths(input, cfg)
	if err != nil {
		return optilandOutDoc{}, err
	}
	outWavelengths := make([]optilandOutWavelength, 0, len(wavelengths))
	for i, w := range wavelengths {
		outWavelengths = append(outWavelengths, optilandOutWavelength{
			Value:     optilandNumber(w.Value * 1000),
			IsPrimary: i+1 == primary,
			Unit:      "um",
			Weight:    optilandNumber(w.Weight),
		})
	}

	aperture := optilandOutApertureFor(cfg.EffectiveAperture(input.Chief))
	stopIdx := resolveStop(cfg, input.Chief)
	if aperture == nil && stopIdx >= 0 && stopIdx < len(cfg.Surfaces) {
		if d := cfg.Surfaces[stopIdx].ReportDiameter(); d > 0 {
			aperture = map[string]any{"type": "float_by_stop_size", "value": d}
		}
	}

	surfaces := make([]any, 0, len(cfg.Surfaces)+1)
	// Object surface (index 0 in Optiland's surface group).
	surfaces = append(surfaces, optilandOutObjectSurface{
		Type: "ObjectSurface",
		Geometry: optilandOutGeometry{
			Type:   "Plane",
			CS:     optilandOutCS{Z: objectZ},
			Radius: optilandNumber(math.Inf(1)),
		},
		MaterialPost: optilandAirMaterial(),
		Comment:      "",
	})

	// Resolve every surface's absolute global pose (translation plus rotation)
	// with the same fold/decenter walk RayWeaver traces; Optiland stores that
	// pose directly as geometry.cs.
	posed := append([]types.Surface(nil), cfg.Surfaces...)
	surface.Precompute(posed)
	for i := range cfg.Surfaces {
		s := &cfg.Surfaces[i]
		cs := optilandCSFromMat(posed[i].LocalToGlobal)
		interaction := optilandOutInteraction{
			Type:         "RefractiveReflectiveModel",
			IsReflective: s.Reflect,
		}
		if s.Holographic != nil {
			warnf(warn, "surface %d: holographic phase element not representable in Optiland JSON; exported without it", s.ID)
		}
		var geom optilandOutGeometry
		switch s.Type {
		case types.AspherePolynomial:
			radius := radiusOrInf(s)
			conic := optilandNumber(s.Conic)
			tol := optilandNumber(1e-6)
			maxIter := 100
			coeffs := make([]optilandNumber, 0, len(s.Coefficients)+1)
			// Optiland's EvenAsphere list starts at r^2; RayWeaver's starts at r^4.
			coeffs = append(coeffs, 0)
			for _, c := range s.Coefficients {
				coeffs = append(coeffs, optilandNumber(c))
			}
			geom = optilandOutGeometry{
				Type:         "EvenAsphere",
				CS:           cs,
				Radius:       optilandNumber(radius),
				Conic:        &conic,
				Tol:          &tol,
				MaxIter:      &maxIter,
				Coefficients: &coeffs,
			}
		case types.RadialPolynomial:
			radius := radiusOrInf(s)
			conic := optilandNumber(s.Conic)
			tol := optilandNumber(1e-6)
			maxIter := 100
			coeffs := make([]optilandNumber, len(s.Coefficients))
			for j, c := range s.Coefficients {
				coeffs[j] = optilandNumber(c)
			}
			geom = optilandOutGeometry{
				Type:         "OddAsphere",
				CS:           cs,
				Radius:       optilandNumber(radius),
				Conic:        &conic,
				Tol:          &tol,
				MaxIter:      &maxIter,
				Coefficients: &coeffs,
			}
		case types.PhaseFresnel:
			if len(s.Coefficients) > 0 {
				warnf(warn, "surface %d: even-asphere base of phase surface not representable in Optiland JSON; exported without it", s.ID)
			}
			if s.Reflect {
				warnf(warn, "surface %d: reflective phase surface not representable in Optiland JSON; exported as transmissive", s.ID)
				interaction.IsReflective = false
			}
			if s.DesignWavelength > 0 {
				warnf(warn, "surface %d: phase design wavelength and efficiency are not represented in Optiland JSON", s.ID)
			}
			geom = optilandStandardGeometry(s, cs, warn)
			normR := surface.EffectivePhaseNormRadius(*s)
			order := s.DiffractionOrder
			if order == 0 {
				order = 1
			}
			coeffs := make([]optilandNumber, len(s.PhaseCoefficients))
			for j, phi := range s.PhaseCoefficients {
				coeffs[j] = optilandNumber(-float64(order) * phi / math.Pow(normR, float64(2*j+2)))
			}
			interaction.Type = "PhaseInteractionModel"
			interaction.PhaseProfile = &optilandOutPhaseProfile{PhaseType: "radial", Coefficients: coeffs}
		case types.ThinLens:
			if s.Curvature != 0 || s.Conic != 0 || len(s.Coefficients) > 0 {
				warnf(warn, "surface %d: thin-lens geometry is not a plane; exported as a plane", s.ID)
			}
			geom = optilandOutGeometry{
				Type:   "Plane",
				CS:     cs,
				Radius: optilandNumber(math.Inf(1)),
			}
			fl := optilandNumber(s.FocalLength)
			interaction.Type = "ThinLensInteractionModel"
			interaction.FocalLength = &fl
		case types.AsphereZernike:
			warnf(warn, "surface %d: Zernike asphere not representable in Optiland JSON; exported as sphere + conic", s.ID)
			geom = optilandStandardGeometry(s, cs, warn)
		default:
			geom = optilandStandardGeometry(s, cs, warn)
		}

		matPost := optilandMaterialFor(s.Material, gc, warn, s.ID)
		var aperture any
		if d := s.ReportDiameter(); d > 0 {
			aperture = optilandOutAperture{
				Type: "RadialAperture",
				RMax: optilandNumber(d / 2),
				RMin: 0,
			}
		}
		surfaces = append(surfaces, optilandOutSurface{
			Type:             "Surface",
			Thickness:        optilandNumber(s.Thickness),
			Geometry:         geom,
			MaterialPost:     matPost,
			IsStop:           i == stopIdx,
			Aperture:         aperture,
			Comment:          "",
			InteractionModel: interaction,
		})
	}

	doc := optilandOutDoc{
		Version:  json.Number("1.0"),
		Name:     nameOut,
		Aperture: aperture,
		Fields: optilandOutFields{
			Fields:          outFields,
			Telecentric:     false,
			FieldDefinition: optilandOutFieldDef{FieldType: fieldType},
		},
		Wavelengths: optilandOutWavelengths{
			Wavelengths:  outWavelengths,
			Polarization: "ignore",
		},
		Apodization: nil,
		Pickups:     []any{},
		Solves:      optilandOutSolves{Solves: []any{}},
		SurfaceGroup: optilandOutSurfaceGroup{
			Surfaces: surfaces,
		},
		RayTracer: optilandOutRayTracer{RayAimingConfig: optilandOutRayAiming{
			Mode:    "paraxial",
			MaxIter: 10,
			Tol:     1e-6,
		}},
	}

	return doc, nil
}

// optilandImageHeightFieldType picks the Optiland field definition from the
// preserved image-height kind; mixed kinds warn and use the majority (paraxial
// on a tie). Empty kinds keep the historical paraxial default.
func optilandImageHeightFieldType(fields []types.FieldItem, warn Warn) string {
	paraxial, real := 0, 0
	for i := range fields {
		switch fields[i].ImageHeightKind {
		case "real":
			real++
		case "paraxial":
			paraxial++
		}
	}
	if real > 0 && paraxial > 0 {
		warnf(warn, "mixed paraxial/real image-height fields; exported as %s", map[bool]string{true: "RealImageHeightField", false: "ParaxialImageHeightField"}[real > paraxial])
	}
	if real > paraxial {
		return "RealImageHeightField"
	}
	return "ParaxialImageHeightField"
}

// optilandCSFromMat converts an absolute RayWeaver pose (LocalToGlobal) to an
// Optiland coordinate system: translation x/y/z and Euler angles in radians
// with R = Rz*Ry*Rx (Optiland's rotation_matrix convention).
func optilandCSFromMat(m types.Mat4) optilandOutCS {
	rx, ry, rz := raymath.EulerFromMatrix(m)
	clean := func(v float64) optilandNumber {
		if math.Abs(v) < 1e-12 {
			return 0
		}
		return optilandNumber(v)
	}
	return optilandOutCS{
		X:  clean(m[0][3]),
		Y:  clean(m[1][3]),
		Z:  clean(m[2][3]),
		RX: clean(rx),
		RY: clean(ry),
		RZ: clean(rz),
	}
}

func optilandNonFiniteTokens(in []byte) []byte {
	in = bytes.ReplaceAll(in, []byte(`"`+optilandInfSentinel+`"`), []byte("Infinity"))
	in = bytes.ReplaceAll(in, []byte(`"`+optilandNegInfSentinel+`"`), []byte("-Infinity"))
	in = bytes.ReplaceAll(in, []byte(`"`+optilandNaNSentinel+`"`), []byte("NaN"))
	return in
}

func firstObjectZ(fields []types.FieldItem) float64 {
	for i := range fields {
		if fields[i].ObjectZ != 0 {
			return fields[i].ObjectZ
		}
	}
	return 0
}

func radiusOrInf(s *types.Surface) float64 {
	if s.Curvature == 0 {
		return math.Inf(1)
	}
	return 1 / s.Curvature
}

func optilandStandardGeometry(s *types.Surface, cs optilandOutCS, warn Warn) optilandOutGeometry {
	if s.Curvature == 0 {
		if s.Conic != 0 {
			warnf(warn, "surface %d: conic on a plane surface is not representable; conic dropped", s.ID)
		}
		return optilandOutGeometry{
			Type:   "Plane",
			CS:     cs,
			Radius: optilandNumber(math.Inf(1)),
		}
	}
	conic := optilandNumber(s.Conic)
	return optilandOutGeometry{
		Type:   "StandardGeometry",
		CS:     cs,
		Radius: optilandNumber(1 / s.Curvature),
		Conic:  &conic,
	}
}

func optilandAirMaterial() any {
	return map[string]any{
		"type":              "IdealMaterial",
		"propagation_model": map[string]any{"class": "HomogeneousPropagation"},
		"index":             1.0,
		"absorp":            0.0,
	}
}

func optilandMaterialFor(m types.Material, gc *glass.Catalog, warn Warn, id int) any {
	if m.IsAir() {
		return optilandAirMaterial()
	}
	if m.HasKey() {
		// Constant-index ideal materials imported from Optiland carry this
		// synthetic catalog key; without the catalog entry to confirm the
		// constant formula, parse the index back from the key.
		if strings.HasPrefix(m.Key, "OPTILAND_IDEAL_") {
			if n, err := strconv.ParseFloat(strings.TrimPrefix(m.Key, "OPTILAND_IDEAL_"), 64); err == nil {
				return map[string]any{
					"type":              "IdealMaterial",
					"propagation_model": map[string]any{"class": "HomogeneousPropagation"},
					"index":             n,
					"absorp":            0.0,
				}
			}
		}
		var reference any
		if gc != nil {
			if g, ok := gc.Lookup(m.Key); ok {
				// Constant-dispersion catalog entries are how the importer
				// represents Optiland IdealMaterial indices; write them back
				// as IdealMaterial so Optiland resolves no database name.
				if g.DispersionFormula == types.Constant && g.ND > 0 {
					return map[string]any{
						"type":              "IdealMaterial",
						"propagation_model": map[string]any{"class": "HomogeneousPropagation"},
						"index":             g.ND,
						"absorp":            0.0,
					}
				}
				if data := optilandDataMaterialFor(g, m.Key, warn, id); data != nil {
					return data
				}
				if g.Manufacturer != "" {
					reference = g.Manufacturer
				}
			}
		}
		return map[string]any{
			"type":              "Material",
			"propagation_model": map[string]any{"class": "HomogeneousPropagation"},
			"name":              m.Key,
			"reference":         reference,
			"catalog":           nil,
			"match_policy":      "warn",
			"robust_search":     nil,
			"min_wavelength":    nil,
			"max_wavelength":    nil,
			"bounds":            "clamp",
		}
	}
	if m.HasModel() && m.VD > 0 {
		return map[string]any{
			"type":              "AbbeMaterial",
			"propagation_model": map[string]any{"class": "HomogeneousPropagation"},
			"index":             m.ND,
			"abbe":              m.VD,
			"model":             "polynomial",
		}
	}
	if m.HasModel() {
		warnf(warn, "surface %d: model glass without an Abbe number; exported as a constant ideal index", id)
		return map[string]any{
			"type":              "IdealMaterial",
			"propagation_model": map[string]any{"class": "HomogeneousPropagation"},
			"index":             m.ND,
			"absorp":            0.0,
		}
	}
	return optilandAirMaterial()
}

// optilandOutApertureFor maps RayWeaver's system brightness specification to
// Optiland's aperture object (EPD / imageFNO / objectNA); nil stays null.
func optilandOutApertureFor(a *types.ApertureConfig) any {
	if a == nil {
		return nil
	}
	switch {
	case a.EntrancePupilDiameter > 0:
		return map[string]any{"type": "EPD", "value": a.EntrancePupilDiameter}
	case a.FNumber > 0:
		return map[string]any{"type": "imageFNO", "value": a.FNumber}
	case a.NumericalAperture > 0:
		return map[string]any{"type": "objectNA", "value": a.NumericalAperture}
	}
	return nil
}
