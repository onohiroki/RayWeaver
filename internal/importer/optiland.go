package importer

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/onohiroki/rayweaver/internal/raymath"
	"github.com/onohiroki/rayweaver/internal/types"
)

// Optiland's native JSON is Python json output with allow_nan enabled, so
// plane radii and infinite object distances appear as bare Infinity/-Infinity
// tokens. Standard JSON parsers reject them, hence the optiFloat decoder and
// the token quoting pass below.
type optiFloat float64

func (f *optiFloat) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	if s[0] == '"' {
		var lit string
		if err := json.Unmarshal(b, &lit); err != nil {
			return err
		}
		switch lit {
		case "Infinity", "+Infinity", "Inf":
			*f = optiFloat(math.Inf(1))
		case "-Infinity", "-Inf":
			*f = optiFloat(math.Inf(-1))
		case "NaN", "-NaN":
			*f = optiFloat(math.NaN())
		default:
			return fmt.Errorf("invalid numeric literal %q", lit)
		}
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return err
	}
	*f = optiFloat(v)
	return nil
}

// quoteOptilandNonFinite rewrites bare Infinity/NaN tokens outside JSON
// strings as quoted literals. Strings are copied byte for byte (respecting
// backslash escapes) so user comments containing the same words are untouched.
func quoteOptilandNonFinite(input []byte) []byte {
	var b strings.Builder
	b.Grow(len(input) + 16)
	inString := false
	escaped := false
	for i := 0; i < len(input); {
		c := input[i]
		if inString {
			b.WriteByte(c)
			i++
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
			continue
		}
		if c == '"' {
			inString = true
			b.WriteByte(c)
			i++
			continue
		}
		if c == '-' || c == '+' || c == 'I' || c == 'N' {
			sign := ""
			body := i
			if c == '-' || c == '+' {
				sign = string(c)
				body++
			}
			rest := input[body:]
			for _, tok := range []string{"Infinity", "NaN"} {
				if len(rest) >= len(tok) && string(rest[:len(tok)]) == tok {
					// Only rewrite a complete token: the next byte must not
					// continue an identifier or number.
					next := byte(0)
					if len(rest) > len(tok) {
						next = rest[len(tok)]
					}
					if isJSONWordByte(next) {
						continue
					}
					lit := sign + tok
					b.WriteByte('"')
					b.WriteString(lit)
					b.WriteByte('"')
					i = body + len(tok)
					goto nextByte
				}
			}
		}
		b.WriteByte(c)
		i++
	nextByte:
	}
	return []byte(b.String())
}

func isJSONWordByte(c byte) bool {
	return c == '_' || (c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

type optilandDocument struct {
	Version      optiFloat             `json:"version"`
	Name         *string               `json:"name"`
	Aperture     *optilandAperture     `json:"aperture"`
	Fields       optilandFieldGroup    `json:"fields"`
	Wavelengths  optilandWavelengths   `json:"wavelengths"`
	Apodization  json.RawMessage       `json:"apodization"`
	Pickups      json.RawMessage       `json:"pickups"`
	Solves       json.RawMessage       `json:"solves"`
	Sequences    json.RawMessage       `json:"sequences"`
	RayTracer    json.RawMessage       `json:"ray_tracer"`
	SurfaceGroup *optilandSurfaceGroup `json:"surface_group"`
}

type optilandAperture struct {
	Type  string    `json:"type"`
	Value optiFloat `json:"value"`
}

type optilandFieldGroup struct {
	Fields          []optilandField   `json:"fields"`
	Telecentric     bool              `json:"telecentric"`
	FieldDefinition *optilandFieldDef `json:"field_definition"`
	FieldType       string            `json:"field_type"`
}

type optilandFieldDef struct {
	FieldType string `json:"field_type"`
}

type optilandField struct {
	X      optiFloat `json:"x"`
	Y      optiFloat `json:"y"`
	VX     optiFloat `json:"vx"`
	VY     optiFloat `json:"vy"`
	Weight optiFloat `json:"weight"`
}

type optilandWavelengths struct {
	Wavelengths  []optilandWavelength `json:"wavelengths"`
	Polarization json.RawMessage      `json:"polarization"`
}

type optilandWavelength struct {
	Value     optiFloat `json:"value"`
	IsPrimary bool      `json:"is_primary"`
	Unit      string    `json:"unit"`
	Weight    optiFloat `json:"weight"`
}

type optilandSurfaceGroup struct {
	Surfaces []optilandSurface `json:"surfaces"`
}

type optilandSurface struct {
	Type             string               `json:"type"`
	Thickness        optiFloat            `json:"thickness"`
	Geometry         optilandGeometry     `json:"geometry"`
	MaterialPost     optilandMaterial     `json:"material_post"`
	IsStop           bool                 `json:"is_stop"`
	Aperture         *optilandSurfApert   `json:"aperture"`
	Comment          string               `json:"comment"`
	InteractionModel *optilandInteraction `json:"interaction_model"`
	// Pre-interaction-model files carried these on the surface itself.
	IsReflective bool            `json:"is_reflective"`
	Coating      json.RawMessage `json:"coating"`
	BSDF         json.RawMessage `json:"bsdf"`
}

type optilandGeometry struct {
	Type         string      `json:"type"`
	CS           optilandCS  `json:"cs"`
	Radius       optiFloat   `json:"radius"`
	Conic        optiFloat   `json:"conic"`
	NormRadius   optiFloat   `json:"norm_radius"`
	Coefficients []optiFloat `json:"coefficients"`
}

type optilandCS struct {
	X           optiFloat   `json:"x"`
	Y           optiFloat   `json:"y"`
	Z           optiFloat   `json:"z"`
	RX          optiFloat   `json:"rx"`
	RY          optiFloat   `json:"ry"`
	RZ          optiFloat   `json:"rz"`
	ReferenceCS *optilandCS `json:"reference_cs"`
}

type optilandMaterial struct {
	Type       string               `json:"type"`
	Name       string               `json:"name"`
	Filename   string               `json:"filename"`
	Index      optiFloat            `json:"index"`
	Absorp     optiFloat            `json:"absorp"`
	Abbe       optiFloat            `json:"abbe"`
	Model      string               `json:"model"`
	Definition *optilandMaterialDef `json:"definition"`
	Bounds     string               `json:"bounds"`
}

type optilandSurfApert struct {
	Type string    `json:"type"`
	RMax optiFloat `json:"r_max"`
	RMin optiFloat `json:"r_min"`
}

type optilandInteraction struct {
	Type         string                `json:"type"`
	IsReflective bool                  `json:"is_reflective"`
	Coating      json.RawMessage       `json:"coating"`
	BSDF         json.RawMessage       `json:"bsdf"`
	FocalLength  *optiFloat            `json:"focal_length"`
	PhaseProfile *optilandPhaseProfile `json:"phase_profile"`
}

type optilandPhaseProfile struct {
	PhaseType    string      `json:"phase_type"`
	Coefficients []optiFloat `json:"coefficients"`
}

// ParseOptiland converts an Optiland native JSON Optic document (to_dict /
// save_optiland_file) into the shared ParseResult. The core mapping covers
// standard/plane/even-asphere surfaces, catalog and ideal/Abbe materials,
// angle/object-height/image-height fields, wavelengths, stop, surface radii
// as clear diameters and the system aperture. Unsupported features are kept
// at their closest representable approximation and reported through
// ParseResult.Warnings for the caller to print.
func ParseOptiland(input string) (*ParseResult, error) {
	raw := quoteOptilandNonFinite([]byte(decodeBOM(input)))
	var env struct {
		Version        optiFloat         `json:"version"`
		Configurations []json.RawMessage `json:"configurations"`
		Links          [][]int           `json:"links"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("invalid Optiland JSON: %w", err)
	}
	if len(env.Configurations) > 0 {
		return parseOptilandMulti(env.Version, env.Configurations, env.Links)
	}
	var doc optilandDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("invalid Optiland JSON: %w", err)
	}
	return parseOptilandOptic(&doc)
}

// parseOptilandMulti parses a MultiConfiguration document
// ({"version": 1, "configurations": [<Optic dict>, ...], "links": [...]}).
// Each configuration is parsed independently; the extra configurations are
// stored under the same external config keys 2..N that the CODE V zoom path
// uses (config 0 is the base / config 1). Cross-configuration pickup links are
// not imported: each configuration's resolved surface values are used.
func parseOptilandMulti(version optiFloat, raws []json.RawMessage, links [][]int) (*ParseResult, error) {
	if len(raws) == 0 {
		return nil, fmt.Errorf("optiland MultiConfiguration has no configurations")
	}
	results := make([]*ParseResult, 0, len(raws))
	for i, raw := range raws {
		var doc optilandDocument
		if err := json.Unmarshal(raw, &doc); err != nil {
			return nil, fmt.Errorf("invalid Optiland MultiConfiguration configuration %d: %w", i, err)
		}
		one, err := parseOptilandOptic(&doc)
		if err != nil {
			return nil, fmt.Errorf("optiland configuration %d: %w", i, err)
		}
		results = append(results, one)
	}
	base := results[0]
	if math.Abs(float64(version)-1) > 1e-9 && version != 0 {
		base.Warnings = append(base.Warnings, fmt.Sprintf("Optiland MultiConfiguration version %g is newer than the supported 1; read best-effort", float64(version)))
	}
	if len(links) > 0 {
		base.Warnings = append(base.Warnings, "cross-configuration pickups/links are not imported; each configuration's resolved surface values are used")
	}
	if base.ConfigSurfaces == nil {
		base.ConfigSurfaces = map[int][]types.Surface{}
	}
	if base.ConfigFieldsMap == nil {
		base.ConfigFieldsMap = map[int][]types.FieldItem{}
	}
	if base.ConfigWavelengthsMap == nil {
		base.ConfigWavelengthsMap = map[int][]types.WavelengthItem{}
	}
	if base.ConfigStopSurface == nil {
		base.ConfigStopSurface = map[int]int{}
	}
	if base.ConfigAperture == nil {
		base.ConfigAperture = map[int]*types.ApertureConfig{}
	}
	if base.ConfigReferenceWavelengthIdx == nil {
		base.ConfigReferenceWavelengthIdx = map[int]int{}
	}
	for i := 1; i < len(results); i++ {
		one := results[i]
		key := i + 1 // external key 2 for the second configuration (config 2)
		mergeOptilandGlassEntries(base, one, i)
		base.ConfigSurfaces[key] = one.Surfaces
		base.ConfigFieldsMap[key] = one.Fields
		base.ConfigWavelengthsMap[key] = one.Wavelengths
		base.ConfigStopSurface[key] = one.StopSurface
		base.ConfigReferenceWavelengthIdx[key] = one.ReferenceWavelengthIdx
		if a := optilandApertureSpec(one); a != nil {
			base.ConfigAperture[key] = a
		}
		for _, w := range one.Warnings {
			base.Warnings = append(base.Warnings, fmt.Sprintf("config %d: %s", i+1, w))
		}
	}
	return base, nil
}

func optilandApertureSpec(r *ParseResult) *types.ApertureConfig {
	switch {
	case r.EntrancePupilDiameter > 0:
		return &types.ApertureConfig{EntrancePupilDiameter: r.EntrancePupilDiameter}
	case r.FNO > 0:
		return &types.ApertureConfig{FNumber: r.FNO}
	case r.NumericalAperture > 0:
		return &types.ApertureConfig{NumericalAperture: r.NumericalAperture}
	}
	return nil
}

func mergeOptilandGlassEntries(base, extra *ParseResult, configIndex int) {
	find := func(label string) *types.Glass {
		for i := range base.GlassEntries {
			if strings.EqualFold(base.GlassEntries[i].Label, label) {
				return &base.GlassEntries[i]
			}
		}
		return nil
	}
	for _, g := range extra.GlassEntries {
		if g.Label == "" {
			continue
		}
		existing := find(g.Label)
		if existing == nil {
			base.GlassEntries = append(base.GlassEntries, g)
			continue
		}
		if optilandSameGlass(*existing, g) {
			continue
		}
		newKey := fmt.Sprintf("%s_c%d", g.Label, configIndex+1)
		oldKey := g.Label
		for i := range extra.Surfaces {
			if strings.EqualFold(extra.Surfaces[i].Material.Key, oldKey) {
				extra.Surfaces[i].Material.Key = newKey
			}
		}
		g.Key, g.Label, g.Name = newKey, newKey, newKey
		base.GlassEntries = append(base.GlassEntries, g)
		base.Warnings = append(base.Warnings, fmt.Sprintf("config %d: glass %q differs from the base configuration; kept as %q", configIndex+1, oldKey, newKey))
	}
}

func optilandSameGlass(a, b types.Glass) bool {
	if a.Type != b.Type || a.DispersionFormula != b.DispersionFormula ||
		a.ND != b.ND || a.VD != b.VD || len(a.Coefficients) != len(b.Coefficients) ||
		len(a.RefractiveIndices) != len(b.RefractiveIndices) {
		return false
	}
	for i := range a.Coefficients {
		if a.Coefficients[i] != b.Coefficients[i] {
			return false
		}
	}
	for i := range a.RefractiveIndices {
		if a.RefractiveIndices[i] != b.RefractiveIndices[i] {
			return false
		}
	}
	return true
}

func parseOptilandOptic(doc *optilandDocument) (*ParseResult, error) {
	if doc.SurfaceGroup == nil || len(doc.SurfaceGroup.Surfaces) == 0 {
		return nil, fmt.Errorf("missing surface_group.surfaces in Optiland JSON")
	}

	result := &ParseResult{ReferenceWavelengthIdx: -1}
	if doc.Name != nil {
		result.Title = strings.TrimSpace(*doc.Name)
	}
	warn := func(format string, args ...any) {
		result.Warnings = append(result.Warnings, fmt.Sprintf(format, args...))
	}

	// System aperture: the brightness specification, not a per-surface stop.
	stopSizeDiameter := 0.0
	if doc.Aperture != nil {
		switch doc.Aperture.Type {
		case "EPD":
			result.EntrancePupilDiameter = float64(doc.Aperture.Value)
		case "imageFNO":
			result.FNO = float64(doc.Aperture.Value)
		case "objectNA":
			result.NumericalAperture = float64(doc.Aperture.Value)
		case "float_by_stop_size":
			// The value is the stop surface's full clear diameter; apply it
			// below once the stop surface is known.
			if v := float64(doc.Aperture.Value); v > 0 {
				stopSizeDiameter = v
			}
		default:
			if doc.Aperture.Type != "" {
				warn("aperture type %q is not supported; ignored", doc.Aperture.Type)
			}
		}
	}

	// Wavelengths (convert the stated unit to mm).
	for i, w := range doc.Wavelengths.Wavelengths {
		val := float64(w.Value)
		if val <= 0 {
			continue
		}
		switch strings.ToLower(w.Unit) {
		case "nm":
			val *= 1e-6
		case "mm":
			// already the internal unit
		case "um", "µm", "micron", "":
			val *= 1e-3
		default:
			warn("wavelength unit %q is not supported; interpreted as um", w.Unit)
			val *= 1e-3
		}
		weight := float64(w.Weight)
		if weight == 0 {
			weight = 1.0
		}
		item := types.WavelengthItem{
			ID:     i,
			Value:  val,
			Weight: weight,
		}
		if w.IsPrimary {
			result.ReferenceWavelengthIdx = len(result.Wavelengths)
		}
		result.Wavelengths = append(result.Wavelengths, item)
	}
	if pol := strings.TrimSpace(string(doc.Wavelengths.Polarization)); pol != "" && pol != `"ignore"` && pol != "null" {
		warn("wavelengths.polarization is not imported")
	}

	// Object plane: the first ObjectSurface carries the object height/z.
	var objectZ float64
	for i := range doc.SurfaceGroup.Surfaces {
		s := &doc.SurfaceGroup.Surfaces[i]
		if strings.EqualFold(s.Type, "ObjectSurface") {
			objectZ = float64(s.Geometry.CS.Z)
			break
		}
	}

	// Field type and fields.
	fieldType := "AngleField"
	if doc.Fields.FieldDefinition != nil && doc.Fields.FieldDefinition.FieldType != "" {
		fieldType = doc.Fields.FieldDefinition.FieldType
	} else if doc.Fields.FieldType != "" {
		fieldType = doc.Fields.FieldType
	}
	if doc.Fields.Telecentric {
		warn("telecentric object space is not imported")
	}
	for i, f := range doc.Fields.Fields {
		x, y := float64(f.X), float64(f.Y)
		mag := math.Hypot(x, y)
		weight := float64(f.Weight)
		if weight == 0 {
			weight = 1.0
		}
		item := types.FieldItem{
			ID:     i,
			Weight: weight,
		}
		if x != 0 {
			item.Direction = []float64{x, y}
		}
		switch strings.ToLower(fieldType) {
		case "anglefield", "angle":
			item.AngleDeg = mag
		case "objectheightfield", "object_height":
			item.Height = mag
			if math.IsInf(objectZ, 0) || math.IsNaN(objectZ) {
				warn("field %d: object_height requires a finite object surface z; object_z left 0", i)
			} else {
				item.ObjectZ = objectZ
			}
		case "paraxialimageheightfield", "paraxial_image_height":
			item.ImageHeight = mag
			item.ImageHeightKind = "paraxial"
		case "realimageheightfield", "real_image_height":
			item.ImageHeight = mag
			item.ImageHeightKind = "real"
		case "image_height":
			item.ImageHeight = mag
		default:
			warn("field definition %q is not supported; interpreted as angle", fieldType)
			item.AngleDeg = mag
		}
		vx, vy := float64(f.VX), float64(f.VY)
		if vx != 0 || vy != 0 {
			item.Vignetting = &types.VignettingDef{CompressionX: vx, CompressionY: vy}
		}
		result.Fields = append(result.Fields, item)
	}

	// Surfaces: the ObjectSurface is RayWeaver's implicit surface 0, so every
	// other Optiland surface (including the image plane) gets a RayWeaver ID
	// starting at 1.
	stopID := 0
	stopHasAperture := false
	// Maintain the same beam frame RayWeaver's Precompute walks: frameOrigin /
	// frameRot change only at a fold mirror (scope: both), currentZ advances
	// by each surface's thickness. Optiland stores every surface pose as an
	// absolute coordinate system, so each surface's decenter is the pose
	// relative to this nominal frame. That also handles absolute-coordinate
	// files (zero thicknesses, positions in cs.z) and folded systems.
	frameOrigin := 0.0
	frameRot := types.NewIdentity()
	currentZ := 0.0
	for i := range doc.SurfaceGroup.Surfaces {
		src := &doc.SurfaceGroup.Surfaces[i]
		if strings.EqualFold(src.Type, "ObjectSurface") {
			continue
		}
		id := len(result.Surfaces) + 1
		s := types.Surface{
			ID:        id,
			Type:      types.Sphere,
			Thickness: parseThickness(float64(src.Thickness)),
		}
		if math.IsInf(float64(src.Thickness), 0) {
			warn("surface %d: infinite thickness treated as 0", id)
			s.Thickness = 0
		} else if s.Thickness < 0 {
			warn("surface %d: negative thickness %g made positive", id, s.Thickness)
			s.Thickness = -s.Thickness
		}

		geom := &src.Geometry
		radius := float64(geom.Radius)
		conic := float64(geom.Conic)
		if math.IsNaN(radius) {
			radius = 0
		}
		switch geom.Type {
		case "StandardGeometry":
			if !math.IsInf(radius, 0) && radius != 0 {
				s.Curvature = 1.0 / radius
			}
			s.Conic = conic
		case "Plane":
			// curvature stays zero
		case "EvenAsphere":
			if !math.IsInf(radius, 0) && radius != 0 {
				s.Curvature = 1.0 / radius
			}
			s.Conic = conic
			s.Type = types.AspherePolynomial
			coeffs := make([]float64, 0, len(geom.Coefficients))
			for j, c := range geom.Coefficients {
				v := float64(c)
				if j == 0 {
					// Optiland's list starts at C1*r^2; RayWeaver's even
					// polynomial starts at r^4.
					if v != 0 {
						warn("surface %d: even-asphere r^2 term %g is not representable and was dropped", id, v)
					}
					continue
				}
				coeffs = append(coeffs, v)
			}
			s.Coefficients = coeffs
		case "OddAsphere":
			if !math.IsInf(radius, 0) && radius != 0 {
				s.Curvature = 1.0 / radius
			}
			s.Conic = conic
			s.Type = types.RadialPolynomial
			coeffs := make([]float64, 0, len(geom.Coefficients))
			for _, c := range geom.Coefficients {
				coeffs = append(coeffs, float64(c))
			}
			s.Coefficients = coeffs
		default:
			warn("surface %d: geometry type %q is not supported; imported as a sphere", id, geom.Type)
			if !math.IsInf(radius, 0) && radius != 0 {
				s.Curvature = 1.0 / radius
			}
			s.Conic = conic
		}

		reflective := src.IsReflective
		if src.InteractionModel != nil {
			reflective = src.InteractionModel.IsReflective
			if hasJSONValue(src.InteractionModel.Coating) {
				warn("surface %d: coating is not imported", id)
			}
			if hasJSONValue(src.InteractionModel.BSDF) {
				warn("surface %d: BSDF scattering is not imported", id)
			}
			switch src.InteractionModel.Type {
			case "ThinLensInteractionModel":
				if reflective {
					warn("surface %d: reflective thin lens is not supported; imported as transmissive", id)
					reflective = false
				}
				if src.InteractionModel.FocalLength == nil {
					warn("surface %d: ThinLensInteractionModel has no focal_length; imported as its geometry", id)
				} else {
					f := float64(*src.InteractionModel.FocalLength)
					if math.IsNaN(f) || math.IsInf(f, 0) {
						warn("surface %d: non-finite thin-lens focal_length ignored", id)
					} else {
						if geom.Type != "Plane" {
							warn("surface %d: thin lens geometry %q is not a plane; focal length and plane geometry imported", id, geom.Type)
						}
						s.Type = types.ThinLens
						s.FocalLength = f
						s.ThinLensKind = types.ThinLensKindOptiland
						s.Curvature = 0
						s.Conic = 0
						s.Coefficients = nil
						s.NormRadius = 0
					}
				}
			case "PhaseInteractionModel":
				pp := src.InteractionModel.PhaseProfile
				switch {
				case pp == nil:
					warn("surface %d: PhaseInteractionModel has no phase_profile; imported as its geometry", id)
				case pp.PhaseType != "radial":
					warn("surface %d: phase profile %q is not supported; surface imported without its phase", id, pp.PhaseType)
				default:
					if reflective {
						warn("surface %d: reflective phase interaction is not supported; imported as transmissive", id)
						reflective = false
					}
					if geom.Type != "Plane" {
						warn("surface %d: phase interaction geometry %q is not a plane; imported with its geometry", id, geom.Type)
					}
					phase := make([]float64, len(pp.Coefficients))
					for j, c := range pp.Coefficients {
						phase[j] = -float64(c)
					}
					s.Type = types.PhaseFresnel
					s.PhaseCoefficients = phase
					s.NormRadius = 1
					s.DesignWavelength = 0
					s.DiffractionOrder = 1
				}
			case "", "RefractiveReflectiveModel":
			default:
				warn("surface %d: interaction model %q is not supported; imported as refractive/reflective", id, src.InteractionModel.Type)
			}
		} else if hasJSONValue(src.Coating) || hasJSONValue(src.BSDF) {
			warn("surface %d: coating/BSDF is not imported", id)
		}

		// Optiland's coordinate system is an absolute global pose with Euler
		// convention R = Rz*Ry*Rx (angles in radians); reference_cs composes
		// through the chain. Convert the pose relative to the current RayWeaver
		// nominal frame into decenter steps (degrees). A mirror becomes a
		// RayWeaver fold: its physical orientation is encoded first, then the
		// canonical tilt-Y-180 scope-both fold step, and the frame for the
		// following surfaces flips as Precompute's fold walk does.
		desired := optilandCSMatrix(&geom.CS)
		nominal := types.NewTranslation(types.Vec3{Z: frameOrigin}).
			Multiply(frameRot).
			Multiply(types.NewTranslation(types.Vec3{Z: currentZ}))
		local := nominal.Inverse().Multiply(desired)
		if reflective {
			fold := types.NewRotationY(math.Pi)
			// local = physical * fold, so physical = local * fold (fold is
			// its own inverse).
			phys := local.Multiply(fold)
			s.Decenter = append(decenterStepsFromMat(phys), types.DecenterStep{
				Tilt:  types.Vec3{Y: 180},
				Scope: types.ScopeBoth,
			})
			s.Reflect = true
			frameOrigin = desired[2][3] // PhysicalZ = pose translation Z
			frameRot = frameRot.Multiply(fold)
			currentZ = s.Thickness
		} else {
			s.Decenter = decenterStepsFromMat(local)
			currentZ += s.Thickness
		}

		if src.IsStop {
			stopID = id
			if src.Aperture != nil {
				stopHasAperture = true
			}
		}

		if src.Aperture != nil {
			switch src.Aperture.Type {
			case "RadialAperture":
				rmax := float64(src.Aperture.RMax)
				if rmax > 0 && !math.IsInf(rmax, 0) && !math.IsNaN(rmax) {
					s.Diameter = 2 * rmax
				}
				if float64(src.Aperture.RMin) > 0 {
					warn("surface %d: central obscuration (r_min=%g) is not represented; full aperture used", id, float64(src.Aperture.RMin))
				}
			default:
				if src.Aperture.Type != "" {
					warn("surface %d: aperture type %q is not supported; ignored", id, src.Aperture.Type)
				}
			}
		}

		// Material after the surface.
		mat := &src.MaterialPost
		switch mat.Type {
		case "", "IdealMaterial":
			idx := float64(mat.Index)
			if float64(mat.Absorp) != 0 {
				warn("surface %d: absorption is not supported and was dropped", id)
			}
			if idx > 0 && math.Abs(idx-1.0) > 1e-12 {
				s.Material = types.Material{Key: addOptilandIdealGlass(result, idx)}
			}
		case "Material":
			name := strings.TrimSpace(mat.Name)
			if name == "" {
				if mat.Filename != "" {
					name = filenameGlassName(mat.Filename)
				}
			}
			if name == "" {
				warn("surface %d: material has no name", id)
			} else if isAir(name) {
				s.Material = types.Material{}
			} else {
				addGlassEntry(result, name)
				s.Material = types.Material{Key: name}
			}
		case "AbbeMaterial":
			idx, abbe := float64(mat.Index), float64(mat.Abbe)
			if idx > 0 && abbe > 0 {
				s.Material = types.Material{ND: idx, VD: abbe}
			} else {
				warn("surface %d: AbbeMaterial needs positive index and abbe", id)
			}
		case "AbbeMaterialE":
			idx, abbe := float64(mat.Index), float64(mat.Abbe)
			if idx > 0 && abbe > 0 {
				warn("surface %d: AbbeMaterialE (e-line) approximated as d-line AbbeMaterial", id)
				s.Material = types.Material{ND: idx, VD: abbe}
			} else {
				warn("surface %d: AbbeMaterialE needs positive index and abbe", id)
			}
		case "DataMaterial":
			if key := addOptilandDataGlass(result, mat, id, warn); key != "" {
				s.Material = types.Material{Key: key}
			}
		default:
			name := strings.TrimSpace(mat.Name)
			if name == "" && mat.Filename != "" {
				name = filenameGlassName(mat.Filename)
			}
			if name != "" && !isAir(name) {
				warn("surface %d: material type %q not fully supported; imported by name %q", id, mat.Type, name)
				addGlassEntry(result, name)
				s.Material = types.Material{Key: name}
			} else {
				warn("surface %d: material type %q is not supported", id, mat.Type)
			}
		}

		result.Surfaces = append(result.Surfaces, s)
	}

	if hasJSONValue(doc.Apodization) {
		warn("apodization is not imported")
	}
	if nonEmptyJSONArray(doc.Pickups) {
		warn("pickups are not imported; the resolved surface values are used")
	}
	if jsonObjectHasArray(doc.Solves, "solves") {
		warn("solves are not imported; the resolved surface values are used")
	}
	if jsonObjectNonEmpty(doc.Sequences) {
		warn("multi-sequence definitions are not imported")
	}

	result.StopSurface = stopID
	if stopID > 0 && !stopHasAperture && doc.Aperture != nil && doc.Aperture.Type != "float_by_stop_size" {
		switch doc.Aperture.Type {
		case "EPD", "imageFNO", "objectNA":
			result.StopReference = true
		}
	}
	if stopSizeDiameter > 0 {
		if stopID <= 0 {
			warn("float_by_stop_size aperture has no stop surface; diameter %g ignored", stopSizeDiameter)
		} else {
			for i := range result.Surfaces {
				if result.Surfaces[i].ID == stopID {
					if result.Surfaces[i].Diameter == 0 {
						result.Surfaces[i].Diameter = stopSizeDiameter
					}
					break
				}
			}
		}
	}
	if len(result.Surfaces) > 0 {
		result.ImageSurface = result.Surfaces[len(result.Surfaces)-1].ID
	}
	if doc.Version != 0 && math.Abs(float64(doc.Version)-1.0) > 1e-9 {
		warn("Optiland document version %g is newer than the supported 1.0; read best-effort", float64(doc.Version))
	}
	fillDefaults(result)
	return result, nil
}

// optilandCSMatrix builds the homogeneous pose T(x,y,z)*Rz(rx?)*Ry*Rx of an
// Optiland coordinate system, composing reference_cs when present (Optiland
// globalizes into the reference system, so the reference matrix premultiplies).
func optilandCSMatrix(cs *optilandCS) types.Mat4 {
	if cs == nil {
		return types.NewIdentity()
	}
	local := types.NewTranslation(types.Vec3{
		X: float64(cs.X), Y: float64(cs.Y), Z: float64(cs.Z),
	}).Multiply(types.NewRotationZ(float64(cs.RZ))).
		Multiply(types.NewRotationY(float64(cs.RY))).
		Multiply(types.NewRotationX(float64(cs.RX)))
	if cs.ReferenceCS != nil {
		return optilandCSMatrix(cs.ReferenceCS).Multiply(local)
	}
	return local
}

// decenterStepsFromMat decodes a rigid local transform into RayWeaver
// decenter steps (translation + rotations in degrees) using the ZYX Euler
// convention R = Rz*Ry*Rx (shared by Optiland poses and RayOptics DecenterData).
func decenterStepsFromMat(m types.Mat4) []types.DecenterStep {
	rx, ry, rz := raymath.EulerFromMatrix(m)
	return decenterStepsFromParts(m[0][3], m[1][3], m[2][3], rx, ry, rz)
}

// decenterStepsFromParts turns a pose relative to the nominal frame into
// RayWeaver decenter steps. A single rotation axis collapses to one step (the
// common decenter/tilt case). Multiple axes need ordered steps because one
// RayWeaver step composes Rx*Ry*Rz while pose matrices use Rz*Ry*Rx.
func decenterStepsFromParts(dx, dy, dz, rx, ry, rz float64) []types.DecenterStep {
	const eps = 1e-12
	clean := func(v float64) float64 {
		if math.Abs(v) < eps {
			return 0
		}
		return v
	}
	dx, dy, dz = clean(dx), clean(dy), clean(dz)
	rxD, ryD, rzD := clean(rx*180/math.Pi), clean(ry*180/math.Pi), clean(rz*180/math.Pi)
	if dx == 0 && dy == 0 && dz == 0 && rxD == 0 && ryD == 0 && rzD == 0 {
		return nil
	}
	axes := 0
	for _, a := range []float64{rxD, ryD, rzD} {
		if a != 0 {
			axes++
		}
	}
	if axes <= 1 {
		return []types.DecenterStep{{
			Shift: types.Vec3{X: dx, Y: dy, Z: dz},
			Tilt:  types.Vec3{X: rxD, Y: ryD, Z: rzD},
		}}
	}
	var steps []types.DecenterStep
	if dx != 0 || dy != 0 || dz != 0 {
		steps = append(steps, types.DecenterStep{Shift: types.Vec3{X: dx, Y: dy, Z: dz}})
	}
	if rzD != 0 {
		steps = append(steps, types.DecenterStep{Tilt: types.Vec3{Z: rzD}})
	}
	if ryD != 0 {
		steps = append(steps, types.DecenterStep{Tilt: types.Vec3{Y: ryD}})
	}
	if rxD != 0 {
		steps = append(steps, types.DecenterStep{Tilt: types.Vec3{X: rxD}})
	}
	return steps
}

// addOptilandIdealGlass registers a constant-index material for an Optiland
// IdealMaterial whose index differs from air. RayWeaver model glasses require
// an Abbe number, so a catalog entry with the constant dispersion formula
// preserves the exact indices instead.
func addOptilandIdealGlass(result *ParseResult, index float64) string {
	key := fmt.Sprintf("OPTILAND_IDEAL_%g", index)
	for _, g := range result.GlassEntries {
		if strings.EqualFold(g.Label, key) {
			return key
		}
	}
	result.GlassEntries = append(result.GlassEntries, types.Glass{
		Type:              types.GlassTypeCatalog,
		Label:             key,
		Name:              key,
		ND:                index,
		DispersionFormula: types.Constant,
	})
	return key
}

func filenameGlassName(filename string) string {
	base := filename
	if i := strings.LastIndexAny(base, `/\`); i >= 0 {
		base = base[i+1:]
	}
	for _, ext := range []string{".yml", ".yaml", ".json", ".txt"} {
		if strings.HasSuffix(strings.ToLower(base), ext) {
			return base[:len(base)-len(ext)]
		}
	}
	return base
}

func hasJSONValue(raw json.RawMessage) bool {
	s := strings.TrimSpace(string(raw))
	return s != "" && s != "null" && s != "false"
}

func nonEmptyJSONArray(raw json.RawMessage) bool {
	s := strings.TrimSpace(string(raw))
	return strings.HasPrefix(s, "[") && s != "[]"
}

func jsonObjectHasArray(raw json.RawMessage, key string) bool {
	if len(raw) == 0 {
		return false
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return false
	}
	return nonEmptyJSONArray(m[key])
}

func jsonObjectNonEmpty(raw json.RawMessage) bool {
	s := strings.TrimSpace(string(raw))
	return strings.HasPrefix(s, "{") && s != "{}"
}
