package types

import "fmt"

// EffectivePupil returns the entrance-pupil declaration that applies to this
// config: its own override when it declares one, else the document-wide
// chief.pupil. Nil when neither is declared (the preparation pass derives one).
func (c *Config) EffectivePupil(chief *ChiefInput) *PupilConfig {
	if c != nil && c.Pupil != nil {
		return c.Pupil
	}
	if chief != nil {
		return chief.Pupil
	}
	return nil
}

// EffectiveAperture returns the aperture specification that applies to this
// config: its own override when it declares one, else the document-wide
// chief.aperture. Nil when neither is declared.
func (c *Config) EffectiveAperture(chief *ChiefInput) *ApertureConfig {
	if c != nil && c.Aperture != nil {
		return c.Aperture
	}
	if chief != nil {
		return chief.Aperture
	}
	return nil
}

// IsZero reports whether the aperture specification sets no unit.
func (a *ApertureConfig) IsZero() bool {
	return a == nil || (a.EntrancePupilDiameter == 0 && a.FNumber == 0 && a.NumericalAperture == 0)
}

// Unit returns the one unit the specification states, or an error when it
// states none or more than one.
func (a *ApertureConfig) Unit() (string, error) {
	if a == nil {
		return "", nil
	}
	n := 0
	unit := ""
	if a.EntrancePupilDiameter != 0 {
		n++
		unit = "entrance_pupil_diameter"
	}
	if a.FNumber != 0 {
		n++
		unit = "f_number"
	}
	if a.NumericalAperture != 0 {
		n++
		unit = "numerical_aperture"
	}
	switch n {
	case 0:
		return "", fmt.Errorf("aperture: set exactly one of entrance_pupil_diameter, f_number or numerical_aperture")
	case 1:
		if a.EntrancePupilDiameter < 0 || a.FNumber < 0 || a.NumericalAperture < 0 {
			return "", fmt.Errorf("aperture: %s must be positive", unit)
		}
		return unit, nil
	default:
		return "", fmt.Errorf("aperture: set exactly one of entrance_pupil_diameter, f_number or numerical_aperture (found %d)", n)
	}
}

// PupilVariableParam maps a declared variable target onto the flat
// entrance-pupil param name. It accepts both the type + short-param form
// (entrance_pupil / axial_position) and the fully qualified param.
func PupilVariableParam(t VariableTarget) (string, bool) {
	switch t.Param {
	case "entrance_pupil_axial_position", "entrance_pupil_diameter", "entrance_pupil_vergence":
		return t.Param, true
	}
	if t.Type != "entrance_pupil" {
		return "", false
	}
	switch t.Param {
	case "axial_position":
		return "entrance_pupil_axial_position", true
	case "diameter":
		return "entrance_pupil_diameter", true
	case "vergence":
		return "entrance_pupil_vergence", true
	}
	return "", false
}

// PupilVergenceParam names the reciprocal coordinate of the entrance pupil's
// axial position: v = 1/z, in 1/mm.
const PupilVergenceParam = "entrance_pupil_vergence"

// pupilInfinityMM is the finite position a vergence of zero stands for. The
// document states z in mm and has no way to write infinity; 1 km is beyond every
// conjugate a lens has, so a sample that lands there is judged by the same gates
// as any other unreachable pupil instead of producing a NaN.
const pupilInfinityMM = 1e6

// PupilZFromVariable converts one entrance-pupil variable value to the
// document's axial position in mm. The axial position is a conjugate: sampling
// it linearly in mm makes the infinite conjugate a pole at the edge of the box,
// which is why `vergence` exists. Any other param is already in mm.
func PupilZFromVariable(param string, v float64) float64 {
	if param != PupilVergenceParam {
		return v
	}
	if v == 0 {
		return pupilInfinityMM
	}
	return 1 / v
}

// PupilVariableFromZ is the inverse: the value an entrance-pupil variable
// carries for this axial position.
func PupilVariableFromZ(param string, z float64) float64 {
	if param != PupilVergenceParam || z == 0 {
		return z
	}
	return 1 / z
}

// HasPupilVariable reports whether the document optimises the named entrance-
// pupil param ("entrance_pupil_axial_position" / "entrance_pupil_diameter").
func HasPupilVariable(opt *OptimizationConfig, param string) bool {
	if opt == nil {
		return false
	}
	// A vergence variable and an axial-position variable drive the same
	// conjugate: a document that samples the reciprocal has a pupil-position
	// variable as far as every rule about the pupil is concerned.
	if param == "entrance_pupil_axial_position" && hasPupilParam(opt, PupilVergenceParam) {
		return true
	}
	return hasPupilParam(opt, param)
}

func hasPupilParam(opt *OptimizationConfig, param string) bool {
	for i := range opt.Variables {
		if p, ok := PupilVariableParam(opt.Variables[i].Target); ok && p == param {
			return true
		}
	}
	for i := range opt.LocalVariables {
		if p, ok := PupilVariableParam(opt.LocalVariables[i].Target); ok && p == param {
			return true
		}
	}
	for i := range opt.SharedVariables {
		for j := range opt.SharedVariables[i].Bindings {
			if opt.SharedVariables[i].Bindings[j].Param == param {
				return true
			}
		}
	}
	for i := range opt.VariableLinks {
		if p, ok := PupilVariableParam(opt.VariableLinks[i].Target); ok && p == param {
			return true
		}
	}
	return false
}

// validatePupilVariables rejects the removed pupil_model variable targets.
// They would otherwise be silently ignored (or applied to a surface).
func validatePupilVariables(opt *OptimizationConfig) error {
	if opt == nil {
		return nil
	}
	bad := func(t VariableTarget, where string) error {
		if t.Type == "pupil_model" || t.Param == "pupil_model_axial_position" || t.Param == "pupil_model_diameter" {
			return fmt.Errorf("%s targets the removed pupil_model: use type: entrance_pupil with param: axial_position | diameter", where)
		}
		return nil
	}
	for i := range opt.Variables {
		if err := bad(opt.Variables[i].Target, fmt.Sprintf("optimization.variables[%d]", i)); err != nil {
			return err
		}
	}
	for i := range opt.LocalVariables {
		if err := bad(opt.LocalVariables[i].Target, fmt.Sprintf("optimization.local_variables[%d]", i)); err != nil {
			return err
		}
	}
	for i := range opt.SharedVariables {
		for j := range opt.SharedVariables[i].Bindings {
			b := opt.SharedVariables[i].Bindings[j]
			if b.Param == "pupil_model_axial_position" || b.Param == "pupil_model_diameter" {
				return fmt.Errorf("optimization.shared_variables[%d].bindings[%d] targets the removed pupil_model: use entrance_pupil_axial_position | entrance_pupil_diameter", i, j)
			}
		}
	}
	for i := range opt.VariableLinks {
		if err := bad(opt.VariableLinks[i].Target, fmt.Sprintf("optimization.variable_links[%d]", i)); err != nil {
			return err
		}
	}
	return nil
}

// ValidateInput rejects the removed pupil keys and checks the shape of the
// declared pupil and aperture. It runs before any command resolves a pupil, so
// a document never silently means something other than what it says. Checks
// that need the surfaces (does stop_surface exist in every config?) are the
// resolver's job.
func ValidateInput(in *Input) error {
	if in == nil {
		return nil
	}
	if in.LegacyPupilModel != nil {
		return fmt.Errorf("top-level 'pupil_model' was removed: the entrance-pupil position is 'chief.pupil' (mode + stop_surface/axial_position) and the diameter is 'chief.aperture'")
	}
	for i := range in.Configs {
		if in.Configs[i].LegacyPupilModel != nil {
			return fmt.Errorf("configs[%d].pupil_model was removed: declare the position in 'configs[%d].pupil' (or 'chief.pupil') and the brightness in 'configs[].aperture'", i, i)
		}
		if _, err := in.Configs[i].Aperture.Unit(); err != nil {
			return fmt.Errorf("configs[%d]: %v", i, err)
		}
		if err := validatePupilConfig(in.Configs[i].Pupil, fmt.Sprintf("configs[%d].pupil", i)); err != nil {
			return err
		}
	}
	if err := validatePupilVariables(in.Optimization); err != nil {
		return err
	}
	if err := validateOptimizationMargins(in.Optimization); err != nil {
		return err
	}
	if err := validateOptimizationThroughput(in.Optimization); err != nil {
		return err
	}
	if err := ValidateApertures(in); err != nil {
		return err
	}
	if in.Vignette != nil && in.Vignette.LegacyMarginMM != 0 {
		return fmt.Errorf("vignette.margin_mm was renamed: use vignette.clearance_mm (or --clearance-mm)")
	}
	ch := in.Chief
	if ch != nil {
		if ch.LegacyStopSurface > 0 {
			return fmt.Errorf("chief.stop_surface was removed: write chief.pupil: {mode: aperture_stop, stop_surface: %d}", ch.LegacyStopSurface)
		}
		if ch.LegacyPupilModel != nil {
			return fmt.Errorf("chief.pupil_model was removed: write the position in chief.pupil (mode: entrance_pupil_position, axial_position: ...) and the diameter in chief.aperture")
		}
		if _, err := ch.Aperture.Unit(); err != nil {
			return fmt.Errorf("chief: %v", err)
		}
		if err := validatePupilConfig(ch.Pupil, "chief.pupil"); err != nil {
			return err
		}
	}
	// A position variable only has meaning where the document states the
	// position: with an aperture_stop the pupil is the stop's image.
	if HasPupilVariable(in.Optimization, "entrance_pupil_axial_position") {
		stated := false
		for i := range in.Configs {
			if p := in.Configs[i].EffectivePupil(ch); p != nil && p.Mode == PupilModeEntrancePupilPosition {
				stated = true
				break
			}
		}
		if !stated {
			return fmt.Errorf("an entrance_pupil axial_position variable needs chief.pupil or configs[].pupil with mode entrance_pupil_position (an aperture_stop's pupil position is its paraxial image)")
		}
	}
	return nil
}

// validatePupilConfig checks one declared pupil. where names the section in the
// error (chief.pupil or configs[i].pupil).
func validatePupilConfig(p *PupilConfig, where string) error {
	if p == nil {
		return nil
	}
	switch p.Mode {
	case "":
		return fmt.Errorf("%s.mode is required: aperture_stop (with stop_surface) or entrance_pupil_position (with axial_position)", where)
	case PupilModeApertureStop:
		if p.StopSurface <= 0 {
			return fmt.Errorf("%s.mode is aperture_stop but stop_surface is missing", where)
		}
		if p.AxialPosition != nil {
			return fmt.Errorf("%s.mode is aperture_stop: axial_position is only for entrance_pupil_position", where)
		}
	case PupilModeEntrancePupilPosition:
		if p.AxialPosition == nil {
			return fmt.Errorf("%s.mode is entrance_pupil_position but axial_position is missing", where)
		}
		if p.StopSurface > 0 {
			return fmt.Errorf("%s.mode is entrance_pupil_position: stop_surface is only for aperture_stop", where)
		}
		if p.StopReference {
			return fmt.Errorf("%s.stop_reference is only for aperture_stop", where)
		}
	case "virtual_entrance_pupil":
		return fmt.Errorf("%s.mode virtual_entrance_pupil was renamed: use entrance_pupil_position with axial_position", where)
	case "dynamic":
		return fmt.Errorf("%s.mode dynamic was removed: omit the declaration to derive the entrance pupil, or give entrance_pupil_position", where)
	default:
		return fmt.Errorf("%s.mode %q is unknown: want aperture_stop or entrance_pupil_position", where, p.Mode)
	}
	return nil
}
