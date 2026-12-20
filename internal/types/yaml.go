package types

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

func (v *Vec3) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.SequenceNode {
		return errors.New("Vec3 must be a YAML sequence")
	}
	if len(node.Content) != 3 {
		return errors.New("Vec3 requires exactly 3 elements")
	}
	if err := node.Content[0].Decode(&v.X); err != nil {
		return fmt.Errorf("Vec3.X: %w", err)
	}
	if err := node.Content[1].Decode(&v.Y); err != nil {
		return fmt.Errorf("Vec3.Y: %w", err)
	}
	if err := node.Content[2].Decode(&v.Z); err != nil {
		return fmt.Errorf("Vec3.Z: %w", err)
	}
	return nil
}

func (v Vec3) MarshalYAML() (interface{}, error) {
	return []float64{v.X, v.Y, v.Z}, nil
}

func (j *JonesVector) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.SequenceNode {
		return errors.New("JonesVector must be a YAML sequence of 4 floats: [Re(Ex), Im(Ex), Re(Ey), Im(Ey)]")
	}
	if len(node.Content) != 4 {
		return errors.New("JonesVector requires exactly 4 elements")
	}
	var reEx, imEx, reEy, imEy float64
	if err := node.Content[0].Decode(&reEx); err != nil {
		return fmt.Errorf("JonesVector Re(Ex): %w", err)
	}
	if err := node.Content[1].Decode(&imEx); err != nil {
		return fmt.Errorf("JonesVector Im(Ex): %w", err)
	}
	if err := node.Content[2].Decode(&reEy); err != nil {
		return fmt.Errorf("JonesVector Re(Ey): %w", err)
	}
	if err := node.Content[3].Decode(&imEy); err != nil {
		return fmt.Errorf("JonesVector Im(Ey): %w", err)
	}
	j.Ex = complex(reEx, imEx)
	j.Ey = complex(reEy, imEy)
	return nil
}

func (j JonesVector) MarshalYAML() (interface{}, error) {
	return []float64{real(j.Ex), imag(j.Ex), real(j.Ey), imag(j.Ey)}, nil
}

// UnmarshalYAML accepts both the structured form ({key, nd, vd}) and the
// legacy flat string form ("BK7", "AIR", "1.76499:15.00").
func (m *Material) UnmarshalYAML(node *yaml.Node) error {
	switch node.Kind {
	case yaml.ScalarNode:
		var s string
		if err := node.Decode(&s); err != nil {
			return err
		}
		*m = ParseMaterial(s)
		return nil
	case yaml.MappingNode:
		var raw struct {
			Key string  `yaml:"key"`
			ND  float64 `yaml:"nd"`
			VD  float64 `yaml:"vd"`
		}
		if err := node.Decode(&raw); err != nil {
			return err
		}
		raw.Key = strings.TrimSpace(raw.Key)
		if raw.Key == "" || strings.EqualFold(raw.Key, "AIR") {
			if raw.ND > 0 {
				*m = Material{ND: raw.ND, VD: raw.VD}
				return nil
			}
			*m = Material{}
			return nil
		}
		*m = Material{Key: raw.Key, ND: raw.ND, VD: raw.VD}
		return nil
	default:
		return fmt.Errorf("material must be a mapping or a string")
	}
}

// ParseMaterial maps a legacy flat-string material onto a Material.
func ParseMaterial(s string) Material {
	s = strings.TrimSpace(s)
	if s == "" || strings.EqualFold(s, "AIR") {
		return Material{}
	}
	if nd, vd, ok := parseNDVDMaterial(s); ok {
		return Material{ND: nd, VD: vd}
	}
	return Material{Key: s}
}

// MarshalYAML emits the structured form: {key} for catalog references, {nd, vd}
// for model glasses, and the flat "AIR" for air.
func (m Material) MarshalYAML() (interface{}, error) {
	switch {
	case m.IsAir():
		return "AIR", nil
	case m.HasKey():
		return map[string]string{"key": m.Key}, nil
	default:
		return map[string]float64{"nd": m.ND, "vd": m.VD}, nil
	}
}

// parseNDVDMaterial parses the legacy "nd:vd" flat-string form.
func parseNDVDMaterial(s string) (nd, vd float64, ok bool) {
	i := strings.IndexByte(s, ':')
	if i <= 0 || i == len(s)-1 {
		return 0, 0, false
	}
	nd, err1 := strconv.ParseFloat(s[:i], 64)
	vd, err2 := strconv.ParseFloat(s[i+1:], 64)
	if err1 != nil || err2 != nil || nd <= 0 {
		return 0, 0, false
	}
	return nd, vd, true
}

type surfaceYAML struct {
	ID               int                 `yaml:"id"`
	Type             SurfaceType         `yaml:"type"`
	Radius           float64             `yaml:"radius,omitempty"`
	Curvature        float64             `yaml:"curvature,omitempty"`
	Conic            float64             `yaml:"conic"`
	Thickness        float64             `yaml:"thickness"`
	Material         Material            `yaml:"material"`
	Diameter         float64             `yaml:"diameter,omitempty"`
	Coefficients     []float64           `yaml:"coefficients,omitempty"`
	NormRadius       float64             `yaml:"norm_radius,omitempty"`
	FocalLength      float64             `yaml:"focal_length,omitempty"`
	ThinLensKind     string              `yaml:"thin_lens_kind,omitempty"`
	Holographic      *HolographicElement `yaml:"holographic,omitempty"`
	Decenter         []DecenterStep      `yaml:"decenter,omitempty"`
	Coating          string              `yaml:"coating,omitempty"`
	Role             string              `yaml:"role,omitempty"`
	AutoAperture     *bool               `yaml:"auto_aperture,omitempty"`
	ComputedDiameter float64             `yaml:"computed_diameter,omitempty"`
	MaxDiameter      float64             `yaml:"max_diameter,omitempty"`
	MinGlassPath     float64             `yaml:"min_glass_path,omitempty"`
	MaxGlassPath     float64             `yaml:"max_glass_path,omitempty"`
	Reflect          bool                `yaml:"reflect,omitempty"`

	PhaseCoefficients []float64 `yaml:"phase_coefficients,omitempty"`
	DesignWavelength  float64   `yaml:"design_wavelength,omitempty"`
	DiffractionOrder  int       `yaml:"diffraction_order,omitempty"`
}

func (s *Surface) UnmarshalYAML(node *yaml.Node) error {
	var raw surfaceYAML
	if err := node.Decode(&raw); err != nil {
		return err
	}
	if raw.Thickness < 0 {
		return fmt.Errorf("surface %d: negative thickness %.6g is not allowed", raw.ID, raw.Thickness)
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == "reflect" {
			raw.Reflect = node.Content[i+1].Value == "true"
		}
	}
	s.ID = raw.ID
	s.Type = raw.Type
	s.Conic = raw.Conic
	s.Thickness = raw.Thickness
	s.Material = raw.Material
	s.Diameter = raw.Diameter
	s.Coefficients = raw.Coefficients
	s.NormRadius = raw.NormRadius
	s.FocalLength = raw.FocalLength
	s.ThinLensKind = raw.ThinLensKind
	s.Holographic = raw.Holographic
	s.Decenter = raw.Decenter
	s.Coating = raw.Coating
	s.Role = raw.Role
	s.LegacyAutoAperture = raw.AutoAperture
	s.ComputedDiameter = raw.ComputedDiameter
	s.MaxDiameter = raw.MaxDiameter
	s.MinGlassPath = raw.MinGlassPath
	s.MaxGlassPath = raw.MaxGlassPath
	s.Reflect = raw.Reflect
	s.PhaseCoefficients = raw.PhaseCoefficients
	s.DesignWavelength = raw.DesignWavelength
	s.DiffractionOrder = raw.DiffractionOrder
	if s.DiffractionOrder == 0 {
		s.DiffractionOrder = 1
	}

	if raw.Curvature != 0 {
		s.Curvature = raw.Curvature
		s.radiusUsed = false
	} else {
		s.SetRadius(raw.Radius)
		s.radiusUsed = true
	}
	return nil
}

func (s Surface) MarshalYAML() (interface{}, error) {
	raw := surfaceYAML{
		ID:               s.ID,
		Type:             s.Type,
		Conic:            s.Conic,
		Thickness:        s.Thickness,
		Material:         s.Material,
		Diameter:         s.Diameter,
		Coefficients:     s.Coefficients,
		NormRadius:       s.NormRadius,
		FocalLength:      s.FocalLength,
		ThinLensKind:     s.ThinLensKind,
		Holographic:      s.Holographic,
		Decenter:         s.Decenter,
		Coating:          s.Coating,
		Role:             s.Role,
		ComputedDiameter: s.ComputedDiameter,
		MaxDiameter:      s.MaxDiameter,
		MinGlassPath:     s.MinGlassPath,
		MaxGlassPath:     s.MaxGlassPath,
		Reflect:          s.Reflect,

		PhaseCoefficients: s.PhaseCoefficients,
		DesignWavelength:  s.DesignWavelength,
		DiffractionOrder:  s.DiffractionOrder,
	}
	if s.radiusUsed {
		raw.Radius = s.Radius()
	} else {
		raw.Curvature = s.Curvature
	}
	return raw, nil
}

type glassYAML struct {
	Type              GlassType            `yaml:"type,omitempty"`
	Key               string               `yaml:"key,omitempty"`
	Name              string               `yaml:"name,omitempty"`
	Label             string               `yaml:"label,omitempty"`
	Manufacturer      string               `yaml:"manufacturer,omitempty"`
	DispersionFormula DispersionFormula    `yaml:"dispersion_formula,omitempty"`
	ND                float64              `yaml:"nd,omitempty"`
	VD                float64              `yaml:"vd,omitempty"`
	Coefficients      []float64            `yaml:"coefficients,omitempty"`
	WavelengthMin     float64              `yaml:"wavelength_range_min,omitempty"`
	WavelengthMax     float64              `yaml:"wavelength_range_max,omitempty"`
	Aliases           []string             `yaml:"aliases,omitempty"`
	RefractiveIndices RefractiveIndexTable `yaml:"refractive_indices,omitempty"`
}

func ResolveGlassKey(g Glass) string {
	if g.Key != "" {
		return g.Key
	}
	switch g.Type {
	case GlassTypeCatalog:
		return g.Name
	case GlassTypeTabulated:
		return g.Label
	case GlassTypeModel:
		if g.Label != "" {
			return g.Label
		}
		return fmt.Sprintf("%.5f:%.2f", g.ND, g.VD)
	default:
		return g.Name
	}
}

func (g *Glass) UnmarshalYAML(node *yaml.Node) error {
	var raw glassYAML
	if err := node.Decode(&raw); err != nil {
		return err
	}

	g.Type = raw.Type
	g.Key = raw.Key
	g.Name = raw.Name
	g.Label = raw.Label
	g.Manufacturer = raw.Manufacturer
	g.DispersionFormula = raw.DispersionFormula
	g.ND = raw.ND
	g.VD = raw.VD
	g.Coefficients = raw.Coefficients
	g.WavelengthMin = raw.WavelengthMin
	g.WavelengthMax = raw.WavelengthMax
	g.Aliases = raw.Aliases
	g.RefractiveIndices = raw.RefractiveIndices

	if g.Type == "" {
		switch {
		case g.DispersionFormula != "":
			g.Type = GlassTypeCatalog
		case len(g.RefractiveIndices) > 0:
			g.Type = GlassTypeTabulated
		default:
			g.Type = GlassTypeModel
		}
	}

	if g.Type == GlassTypeTabulated && g.Label == "" {
		return fmt.Errorf("tabulated glass requires a label")
	}

	return nil
}

func (g Glass) MarshalYAML() (interface{}, error) {
	key := g.Key
	if key == "" {
		key = ResolveGlassKey(g)
	}
	raw := glassYAML{
		Type:              g.Type,
		Key:               key,
		Name:              g.Name,
		Label:             g.Label,
		Manufacturer:      g.Manufacturer,
		DispersionFormula: g.DispersionFormula,
		ND:                g.ND,
		VD:                g.VD,
		Coefficients:      g.Coefficients,
		WavelengthMin:     g.WavelengthMin,
		WavelengthMax:     g.WavelengthMax,
		Aliases:           g.Aliases,
		RefractiveIndices: g.RefractiveIndices,
	}
	return raw, nil
}
