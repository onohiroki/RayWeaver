package types

import "fmt"

// ValidateApertures rejects the removed auto_aperture key, normalizes the
// ignored max_diameter of a fixed surface, and checks the fixed / computed /
// max invariants. A surface with a fixed diameter clips everywhere; one
// without is fit-managed (the solver ignores its computed report but clips at
// max_diameter).
func ValidateApertures(in *Input) error {
	if in == nil {
		return nil
	}
	for ci := range in.Configs {
		for si := range in.Configs[ci].Surfaces {
			s := &in.Configs[ci].Surfaces[si]
			where := fmt.Sprintf("config %q surface %d", in.Configs[ci].ID, s.ID)
			if s.LegacyAutoAperture != nil {
				return fmt.Errorf("%s: auto_aperture was removed: omit diameter (optionally set max_diameter) for a fit-managed surface, or give diameter for a fixed clear aperture", where)
			}
			if s.Diameter < 0 || s.ComputedDiameter < 0 || s.MaxDiameter < 0 {
				return fmt.Errorf("%s: diameters must be non-negative (diameter %g, computed_diameter %g, max_diameter %g)", where, s.Diameter, s.ComputedDiameter, s.MaxDiameter)
			}
			if s.Diameter > 0 {
				// max_diameter is the fit-surface cap; a fixed diameter wins and
				// the ignored cap is dropped from the output.
				s.MaxDiameter = 0
				if s.ComputedDiameter > s.Diameter {
					return fmt.Errorf("%s: computed_diameter %g exceeds the fixed diameter %g", where, s.ComputedDiameter, s.Diameter)
				}
				continue
			}
			if s.MaxDiameter > 0 && s.ComputedDiameter > s.MaxDiameter {
				return fmt.Errorf("%s: computed_diameter %g exceeds max_diameter %g", where, s.ComputedDiameter, s.MaxDiameter)
			}
		}
	}
	return nil
}

// validateOptimizationMargins rejects the removed margin keys. grid_margin is
// the launch-grid inflation; the physical clearance belongs to the fit
// commands (chief --clearance-mm / vignette.clearance_mm).
func validateOptimizationMargins(opt *OptimizationConfig) error {
	if opt == nil {
		return nil
	}
	if opt.LegacyApertureMargin != 0 {
		return fmt.Errorf("optimization.aperture_margin was renamed: use optimization.grid_margin")
	}
	if opt.LegacyApertureMarginMM != 0 {
		return fmt.Errorf("optimization.aperture_margin_mm was removed: the fit clearance is --clearance-mm (chief --clear-aperture) or vignette.clearance_mm")
	}
	return nil
}
