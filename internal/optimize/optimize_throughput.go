package optimize

import (
	"fmt"

	"github.com/onohiroki/rayweaver/internal/types"
)

// DefaultMinThroughputWeight is the default weight of the constraints
// generated from optimization.min_throughput_ratio. It is deliberately strong
// so the spot/OPD merit cannot buy a smaller survivor-only residual by clipping
// a field's periphery away before the solver's constraint multipliers ramp up.
const DefaultMinThroughputWeight = 1e7

// withMinThroughputConstraints expands a positive min throughput ratio into an
// explicit vignetting_factor >= ratio inequality for every field of a config.
// The generated constraints are search-only (never serialised) and measure the
// physical prescribed-pupil survival, the same definition as the existing
// vignetting_factor constraint, FieldThroughputs, zoom and escape validation. An existing stricter explicit
// vignetting_factor lower bound for the same field is respected instead of
// duplicating the constraint.
func withMinThroughputConstraints(configID string, fields []types.FieldItem, constraints []types.ConstraintOperand, ratio, weight, wavelength float64) []types.ConstraintOperand {
	if !(ratio > 0) || len(fields) == 0 {
		return constraints
	}
	if ratio > 1 {
		ratio = 1
	}
	if weight <= 0 {
		weight = DefaultMinThroughputWeight
	}
	out := append([]types.ConstraintOperand(nil), constraints...)

	idCounts := make(map[int]int, len(fields))
	for i := range fields {
		idCounts[fields[i].ID]++
	}
	hasStronger := func(fieldID int) bool {
		for i := range constraints {
			c := &constraints[i]
			if !c.Active || c.Measure != types.MeasureVignettingFactor || c.Field != fieldID {
				continue
			}
			if c.Kind == types.ConstraintInequalityLower && c.Lower >= ratio {
				return true
			}
		}
		return false
	}
	if !(wavelength > 0) {
		wavelength = types.DefaultWavelength
	}
	for i := range fields {
		fid := fields[i].ID
		if idCounts[fid] == 1 && hasStronger(fid) {
			continue
		}
		out = append(out, types.ConstraintOperand{
			ID:         fmt.Sprintf("min_throughput:%s:%d", configID, i),
			Kind:       types.ConstraintInequalityLower,
			Measure:    types.MeasureVignettingFactor,
			Field:      fid,
			FieldPos:   i + 1,
			Wavelength: wavelength,
			Lower:      ratio,
			Weight:     weight,
			Active:     true,
		})
	}
	return out
}
