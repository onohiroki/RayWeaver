package schema

import (
	"reflect"
	"strings"

	"github.com/hiroki/rayweaver/internal/types"
)

var (
	vec3Type            = reflect.TypeOf(types.Vec3{})
	jonesVectorType     = reflect.TypeOf(types.JonesVector{})
	materialType        = reflect.TypeOf(types.Material{})
	surfaceType         = reflect.TypeOf(types.Surface{})
	refractiveIndexType = reflect.TypeOf(types.RefractiveIndexTable{})
	inputType           = reflect.TypeOf(types.Input{})
	outputType          = reflect.TypeOf(types.Output{})
	typesPkgPath        = reflect.TypeOf(types.Input{}).PkgPath()
)

// Builder turns Go types into JSON Schema definitions. One Builder serves one
// emitted schema, so its $defs contain only the types that schema reaches.
type Builder struct {
	defs   map[string]*Schema
	fields map[string]reflect.Type // top-level document sections by yaml key
}

// NewBuilder returns a Builder over the pipeline document types.
func NewBuilder() *Builder {
	b := &Builder{defs: map[string]*Schema{}}
	b.fields = map[string]reflect.Type{}
	b.indexDocumentType(inputType)
	b.indexDocumentType(outputType)
	return b
}

// indexDocumentType records the yaml keys of a document struct (Input or
// Output). Output embeds Input inline; the combined map has every top-level
// section of a pipeline document.
func (b *Builder) indexDocumentType(t reflect.Type) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.PkgPath != "" || strings.HasPrefix(f.Name, "Legacy") {
			continue
		}
		tag := f.Tag.Get("yaml")
		if tag == "-" {
			continue
		}
		name, opts := parseYAMLOpts(tag)
		if opts.inline {
			ft := derefType(f.Type)
			if ft.Kind() == reflect.Struct {
				b.indexDocumentType(ft)
			}
			continue
		}
		if name == "" {
			name = strings.ToLower(f.Name)
		}
		if _, exists := b.fields[name]; !exists {
			b.fields[name] = f.Type
		}
	}
}

// SectionType returns the Go type of a top-level document section by yaml key.
func (b *Builder) SectionType(name string) (reflect.Type, bool) {
	t, ok := b.fields[name]
	return t, ok
}

// DocumentSchema returns the schema of one top-level section (its value).
func (b *Builder) SectionSchema(name string) (*Schema, bool) {
	t, ok := b.fields[name]
	if !ok {
		return nil, false
	}
	return b.fieldSchemaFor(t), true
}

// Defs returns the collected definitions.
func (b *Builder) Defs() map[string]*Schema { return b.defs }

type yamlOpts struct {
	inline   bool
	omitzero bool
}

func parseYAMLOpts(tag string) (string, yamlOpts) {
	var o yamlOpts
	parts := strings.Split(tag, ",")
	name := parts[0]
	for _, p := range parts[1:] {
		switch p {
		case "inline":
			o.inline = true
		case "omitempty":
			o.omitzero = true
		}
	}
	return name, o
}

func derefType(t reflect.Type) reflect.Type {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t
}

// defName is the $defs key for a named type. Types of internal/types use
// their bare name (they are unique in that package); any other package is
// prefixed with its base name.
func defName(t reflect.Type) string {
	if t.PkgPath() == typesPkgPath {
		return t.Name()
	}
	p := t.PkgPath()
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		p = p[i+1:]
	}
	if p == "" {
		return t.Name()
	}
	return p + "." + t.Name()
}

// TypeSchema returns the schema for a Go type. Named struct types are emitted
// once under $defs and referenced; composites are inlined.
func (b *Builder) typeSchema(t reflect.Type) *Schema {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if isSpecial(t) {
		return b.refDef(t.Name(), func() *Schema { return b.specialSchema(t) })
	}
	switch t.Kind() {
	case reflect.Struct:
		return b.refDef(defName(t), func() *Schema { return b.structSchema(t) })
	case reflect.Slice, reflect.Array:
		return &Schema{Type: "array", Items: b.typeSchema(t.Elem())}
	case reflect.Map:
		return &Schema{Type: "object", AdditionalProperties: b.typeSchema(t.Elem())}
	case reflect.String:
		s := &Schema{Type: "string"}
		if vals := enumByType[t]; len(vals) > 0 {
			s.Enum = append([]string(nil), vals...)
		}
		return s
	case reflect.Bool:
		return &Schema{Type: "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return &Schema{Type: "integer"}
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return &Schema{Type: "integer"}
	case reflect.Float32, reflect.Float64:
		return &Schema{Type: "number"}
	case reflect.Interface:
		return &Schema{}
	default:
		return &Schema{}
	}
}

// refDef registers a definition at most once and returns a $ref to it.
func (b *Builder) refDef(name string, build func() *Schema) *Schema {
	if _, ok := b.defs[name]; !ok {
		b.defs[name] = &Schema{} // reserve for self-referential types
		b.defs[name] = build()
	}
	return &Schema{Ref: "#/$defs/" + name}
}

func isSpecial(t reflect.Type) bool {
	switch t {
	case vec3Type, jonesVectorType, materialType, surfaceType, refractiveIndexType:
		return true
	}
	return false
}

func (b *Builder) structSchema(t reflect.Type) *Schema {
	props := map[string]*Schema{}
	b.collectStructFields(t, props)
	if extra := extraProps[t.Name()]; len(extra) > 0 {
		for k, v := range extra {
			if _, exists := props[k]; !exists {
				props[k] = v
			}
		}
	}
	s := &Schema{
		Type:                 "object",
		Properties:           props,
		AdditionalProperties: boolPtr(false),
	}
	if d := typeDescriptions[t.Name()]; d != "" {
		s.Description = d
	}
	if req := requiredFields[t.Name()]; len(req) > 0 {
		s.Required = append([]string(nil), req...)
	}
	return s
}

// fieldSchemaFor is the schema of a struct field. A pointer field accepts
// YAML null (an empty section such as `merit:` decodes to a nil pointer),
// while a non-pointer field keeps its strict type.
func (b *Builder) fieldSchemaFor(ft reflect.Type) *Schema {
	s := b.typeSchema(ft)
	if ft.Kind() == reflect.Pointer {
		return &Schema{AnyOf: []*Schema{s, {Type: "null"}}}
	}
	return s
}

func (b *Builder) collectStructFields(t reflect.Type, props map[string]*Schema) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.PkgPath != "" { // unexported
			continue
		}
		// Legacy fields decode removed keys only so the parser can reject
		// them with a migration message; they are not part of the schema.
		if strings.HasPrefix(f.Name, "Legacy") {
			continue
		}
		tag := f.Tag.Get("yaml")
		if tag == "-" {
			continue
		}
		name, opts := parseYAMLOpts(tag)
		if opts.inline {
			ft := derefType(f.Type)
			if ft.Kind() == reflect.Struct {
				b.collectStructFields(ft, props)
			}
			continue
		}
		if name == "" {
			name = strings.ToLower(f.Name)
		}
		key := t.Name() + "." + name
		fs := b.fieldSchemaFor(f.Type)
		if ov := fieldSchemaOverrides[key]; ov != nil {
			fs = cloneSchema(ov)
		}
		if d := fieldDescriptions[key]; d != "" {
			fs.Description = d
		}
		if vals := fieldEnums[key]; len(vals) > 0 {
			enumTarget(fs).Enum = append([]string(nil), vals...)
		}
		props[name] = fs
	}
}

// enumTarget returns the schema an enum applies to: the referenced/typed
// member when the field is nullable (anyOf [schema, null]), else s itself.
func enumTarget(s *Schema) *Schema {
	if len(s.AnyOf) == 2 && s.AnyOf[0] != nil && s.AnyOf[1].Type == "null" {
		return s.AnyOf[0]
	}
	return s
}

// cloneSchema deep-copies a schema override so one shared literal is not
// mutated by a field's description or enum.
func cloneSchema(s *Schema) *Schema {
	if s == nil {
		return nil
	}
	c := *s
	if s.Properties != nil {
		c.Properties = make(map[string]*Schema, len(s.Properties))
		for k, v := range s.Properties {
			c.Properties[k] = cloneSchema(v)
		}
	}
	if s.Items != nil {
		c.Items = cloneSchema(s.Items)
	}
	if s.AnyOf != nil {
		c.AnyOf = make([]*Schema, len(s.AnyOf))
		for i, v := range s.AnyOf {
			c.AnyOf[i] = cloneSchema(v)
		}
	}
	if s.OneOf != nil {
		c.OneOf = make([]*Schema, len(s.OneOf))
		for i, v := range s.OneOf {
			c.OneOf[i] = cloneSchema(v)
		}
	}
	if s.Required != nil {
		c.Required = append([]string(nil), s.Required...)
	}
	if s.Enum != nil {
		c.Enum = append([]string(nil), s.Enum...)
	}
	return &c
}

// specialSchema builds the schema of a type with custom YAML shape.
func (b *Builder) specialSchema(t reflect.Type) *Schema {
	switch t {
	case vec3Type:
		return &Schema{
			Type:        "array",
			Description: "3-vector [x, y, z] (mm)",
			Items:       &Schema{Type: "number"},
			MinItems:    intPtr(3),
			MaxItems:    intPtr(3),
		}
	case jonesVectorType:
		return &Schema{
			Type:        "array",
			Description: "Jones vector [Re(Ex), Im(Ex), Re(Ey), Im(Ey)]",
			Items:       &Schema{Type: "number"},
			MinItems:    intPtr(4),
			MaxItems:    intPtr(4),
		}
	case materialType:
		return b.materialSchema()
	case surfaceType:
		return b.surfaceSchema()
	case refractiveIndexType:
		return b.refractiveIndexSchema()
	}
	return &Schema{}
}

func (b *Builder) materialSchema() *Schema {
	obj := &Schema{
		Type: "object",
		Properties: map[string]*Schema{
			"type": {Type: "string", Description: "optional glass kind hint (catalog, model, tabulated); an object with nd/vd is a model glass"},
			"key":  {Type: "string", Description: "catalog glass name (e.g. N-BK7); empty or AIR means air"},
			"nd":   {Type: "number", Description: "refractive index of a model glass"},
			"vd":   {Type: "number", Description: "Abbe number of a model glass"},
		},
		AdditionalProperties: boolPtr(false),
	}
	return &Schema{
		Description: "Optical medium after the surface: a catalog reference {key}, a model glass {nd, vd}, an empty object or the string \"AIR\" for air. In output, air is written as the string AIR.",
		OneOf: []*Schema{
			{Type: "string", Description: "catalog glass name, \"AIR\", or legacy nd:vd model glass"},
			obj,
		},
	}
}

func (b *Builder) refractiveIndexSchema() *Schema {
	entry := &Schema{
		Type: "object",
		Properties: map[string]*Schema{
			"wavelength": {Type: "number", Description: "wavelength (mm)"},
			"index":      {Type: "number", Description: "refractive index at wavelength"},
		},
		Required:             []string{"wavelength", "index"},
		AdditionalProperties: boolPtr(false),
	}
	compact := &Schema{
		Type: "object",
		Properties: map[string]*Schema{
			"index":      {Type: "array", Items: &Schema{Type: "number"}},
			"wavelength": {Type: "array", Items: &Schema{Type: "number"}, Description: "wavelengths (mm), parallel to index"},
		},
		Required:             []string{"index", "wavelength"},
		AdditionalProperties: boolPtr(false),
	}
	return &Schema{
		Description: "Refractive-index table: either a list of {wavelength, index} entries or a map of parallel index and wavelength arrays (mm).",
		OneOf: []*Schema{
			{Type: "array", Items: entry},
			compact,
		},
	}
}

// surfaceSchema is written by hand because Surface has a custom YAML shape
// (radius or curvature, the legacy auto_aperture key excluded, and the
// material accepting a string, an object or the output's AIR scalar).
func (b *Builder) surfaceSchema() *Schema {
	surfaceTypes := enumByType[reflect.TypeOf(types.Sphere)]
	props := map[string]*Schema{
		"id":                 {Type: "integer", Description: "surface ID (unique within the config; referenced by fields, paths, variables and constraints)"},
		"type":               {Type: "string", Description: "surface profile: sphere (default), asphere_polynomial, radial_polynomial, asphere_zernike, phase_fresnel, thin_lens", Enum: surfaceTypes},
		"radius":             {Type: "number", Description: "radius of curvature (mm); alternative to curvature"},
		"curvature":          {Type: "number", Description: "curvature 1/mm; alternative to radius"},
		"conic":              {Type: "number", Description: "conic constant k (0 = sphere, -1 = paraboloid)"},
		"thickness":          {Type: "number", Minimum: floatPtr(0), Description: "axial distance to the next surface (mm); must not be negative"},
		"material":           b.typeSchema(materialType),
		"diameter":           {Type: "number", Description: "fixed clear diameter (mm); clips rays and is never fitted"},
		"coefficients":       {Type: "array", Items: &Schema{Type: "number"}, Description: "asphere coefficients: A4, A6, ... (even-order polynomial) or radial polynomial coefficients"},
		"norm_radius":        {Type: "number", Description: "normalization radius (mm) for Zernike/asphere coefficients"},
		"focal_length":       {Type: "number", Description: "focal length of a thin_lens surface (mm)"},
		"thin_lens_kind":     {Type: "string", Description: "thin-lens real-ray model: rayoptics (default) or optiland", Enum: []string{"rayoptics", "optiland"}},
		"holographic":        b.typeSchema(reflect.TypeOf(types.HolographicElement{})),
		"decenter":           b.typeSchema(reflect.TypeOf([]types.DecenterStep{})),
		"coating":            {Type: "string", Description: "coating name from coating_catalog.entries"},
		"role":               {Type: "string", Description: "free-form optical role label (e.g. stop, mirror)"},
		"computed_diameter":  {Type: "number", Description: "output: clear diameter fitted by a sizing pass (mm); not halved"},
		"max_diameter":       {Type: "number", Description: "mechanical cap for a fit-managed surface (mm)"},
		"min_glass_path":     {Type: "number", Description: "minimum glass path (edge thickness) through this surface's element (mm)"},
		"max_glass_path":     {Type: "number", Description: "maximum glass path (mm)"},
		"reflect":            {Type: "boolean", Description: "force reflection at this surface (mirror)"},
		"phase_coefficients": {Type: "array", Items: &Schema{Type: "number"}, Description: "phase profile coefficients for phase_fresnel surfaces"},
		"design_wavelength":  {Type: "number", Description: "construction wavelength of a phase/holographic surface (mm)"},
		"diffraction_order":  {Type: "integer", Description: "diffraction order of a phase surface (default 1)"},
	}
	return &Schema{
		Type:                 "object",
		Description:          "One surface of a config: profile, curvature/radius, thickness, medium, aperture and optional phase/decenter fields.",
		Properties:           props,
		AdditionalProperties: boolPtr(false),
	}
}
