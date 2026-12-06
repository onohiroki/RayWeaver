package optimize

import (
	"github.com/hiroki/rayweaver/internal/chief"
	"github.com/hiroki/rayweaver/internal/surface"
	"github.com/hiroki/rayweaver/internal/types"
)

// resolvePupilZ returns the pupil Z used to centre grid traces for a config:
// the explicit stop surface Z when one is set, otherwise the caller-provided
// pupil Z. The stop surface is never inferred.
func resolvePupilZ(surfaces []types.Surface, stopSurface int, pupilZ float64) float64 {
	if stopSurface > 0 {
		sc := append([]types.Surface{}, surfaces...)
		surface.Precompute(sc)
		for _, s := range sc {
			if s.ID == stopSurface {
				return s.PhysicalZ
			}
		}
	}
	return pupilZ
}

// seedPupilResolved seeds config.pupilResolved at construction, before the
// first UpdatePupils. A prepared pupil, an explicit stop and a non-zero seed Z
// are all structural guarantees; the flag matters because 0 mm is a legal
// entrance-pupil position.
func seedPupilResolved(stopSurface int, pupilZ float64, pupilModel *types.ResolvedPupil) bool {
	if pupilModel != nil {
		return true
	}
	return stopSurface > 0 || pupilZ != 0
}

// UpdatePupils re-resolves each config's entrance pupil at the current variable
// state x and stores it as the grid centring for the rest of the DLS iteration
// (the solver calls it once per iteration). The pupil therefore follows the
// lens during optimisation while staying frozen within one iteration, so the
// base-point and Jacobian residual evaluations share the same grid centring.
//
// A stop whose brightness is stated as an F-number or a numerical aperture
// gets its clear diameter re-solved here: the spec is authoritative and the
// iris is the dependent quantity.
func (o *Optimizer) UpdatePupils(x []float64) {
	configSurfaces, tempGC, pupils := o.applyVariables(x)
	gc := effectiveGC(o.gc, tempGC)
	o.updateGlassRoles(configSurfaces, gc)

	for ci := range o.configs {
		cfg := &o.configs[ci]
		surfaces := configSurfaces[cfg.id]
		applied := pupils[cfg.id]
		wl := effectiveReferenceWavelength(cfg.referenceWavelength)

		// Build the declaration the resolver needs. A per-call entrance-pupil
		// variable overrides the frozen position; an explicit stop fallback
		// keeps working for callers that never prepared a pupil.
		var spec *types.PupilConfig
		switch {
		case cfg.pupilModel != nil && cfg.pupilModel.Mode == types.PupilModeApertureStop:
			spec = &types.PupilConfig{Mode: types.PupilModeApertureStop, StopSurface: cfg.pupilModel.StopSurface}
		case cfg.pupilModel != nil && cfg.pupilModel.Mode == types.PupilModeEntrancePupilPosition:
			pos := cfg.pupilModel.AxialPosition
			if applied.zSet {
				pos = applied.z
			}
			spec = &types.PupilConfig{Mode: types.PupilModeEntrancePupilPosition, AxialPosition: &pos}
		case cfg.pupilModel != nil:
			// Derived: re-derive from the estimated aperture plane, unless an
			// entrance-pupil position variable pins the plane.
			if applied.zSet {
				pos := applied.z
				spec = &types.PupilConfig{Mode: types.PupilModeEntrancePupilPosition, AxialPosition: &pos}
			}
		case cfg.stopSurface > 0:
			spec = &types.PupilConfig{Mode: types.PupilModeApertureStop, StopSurface: cfg.stopSurface}
		}
		if spec == nil && applied.zSet {
			// A pupil that exists only in the optimisation vector (a document
			// with no declared pupil model): honour the variable.
			pos := applied.z
			spec = &types.PupilConfig{Mode: types.PupilModeEntrancePupilPosition, AxialPosition: &pos}
		}
		if spec == nil && (cfg.refSurface <= 0 || len(cfg.fieldDefs) == 0) {
			// Nothing declared and no field to derive from: keep the seed.
			continue
		}

		aperture := cfg.aperture
		if applied.diaSet && applied.dia > 0 {
			aperture = &types.ApertureConfig{EntrancePupilDiameter: applied.dia}
		}

		resolved, solved, err := chief.PreparePupil(chief.PupilRequest{
			Chief:            &types.ChiefInput{Pupil: spec},
			Aperture:         aperture,
			Surfaces:         surfaces,
			Fields:           cfg.fieldDefs,
			ReferenceSurface: cfg.refSurface,
			NumRays:          o.numRays,
			Wavelength:       wl,
			Glass:            gc,
		})
		if err != nil || resolved.Diameter <= 0 {
			// Keep the seeded pupil: a solve that cannot resolve this iteration
			// must not silently centre every field on the axis.
			continue
		}
		// The stop's clear diameter is a dependent quantity: write it into the
		// config's base surfaces so every later applyVariables call in this
		// iteration copies the same iris, and the saved document carries it.
		if resolved.StopSurface > 0 {
			copyStopDiameter(cfg.surfaces, solved, resolved.StopSurface)
		}
		rp := resolved
		cfg.pupilModel = &rp
		if cfg.pupilZs == nil {
			cfg.pupilZs = make(map[float64]float64)
		}
		for _, fd := range cfg.fieldDefs {
			cfg.pupilZs[fd.Angle] = rp.AxialPosition
		}
		cfg.pupilZ = rp.AxialPosition
		cfg.pupilResolved = true
	}
}

// copyStopDiameter copies the solved stop diameter into the config's base
// surface list, so a later applyVariables pass sees the realised iris.
func copyStopDiameter(base, solved []types.Surface, stopID int) {
	for i := range solved {
		if solved[i].ID != stopID {
			continue
		}
		for j := range base {
			if base[j].ID == stopID {
				base[j].Diameter = solved[i].Diameter
				return
			}
		}
		return
	}
}

// appliedPupil carries the per-evaluation entrance-pupil values. Pupil
// variables are applied to a per-call copy (applyVariables stays pure, so
// parallel Jacobian columns never race on shared state); the grid traces read
// these values instead of the frozen Optimizer state so the pupil follows the
// variables with consistent derivatives.
type appliedPupil struct {
	// active reports whether an entrance-pupil position was resolved for this
	// evaluation. It is derived from presence, never from z: 0 mm is a
	// perfectly valid pupil position.
	active bool
	z      float64 // entrance-pupil Z; valid only when active
	dia    float64 // entrance-pupil diameter; 0 = use the config's stop
	// zSet / diaSet report that a variable supplied the value this evaluation,
	// so a resolver can tell a declaration from an optimisation override.
	zSet   bool
	diaSet bool
}

// pupilFromModel extracts the per-call pupil values from a resolved pupil.
func pupilFromModel(m *types.ResolvedPupil) appliedPupil {
	var p appliedPupil
	if m != nil {
		p.active = true
		p.z = m.AxialPosition
		if m.Diameter > 0 {
			p.dia = m.Diameter
		}
	}
	return p
}

// gridCentring resolves the entrance-pupil Z for one grid trace: the per-call
// position when active (it follows the axial_position variable exactly), else
// the frozen per-iteration pupil (per-field override when resolved).
func (o *Optimizer) gridCentring(cfg *config, p appliedPupil, angle float64) float64 {
	if p.active {
		return p.z
	}
	z := cfg.pupilZ
	if cfg.pupilZs != nil {
		if v, ok := cfg.pupilZs[angle]; ok {
			z = v
		}
	}
	return z
}

// FinalPupilModels returns the per-config entrance pupil after applying x: a
// copy of each config's resolved pupil with the entrance-pupil variables'
// values applied. Entries exist only for configs that carry a pupil, so
// callers can write the optimised pupil back into the pipeline output.
func (o *Optimizer) FinalPupilModels(x []float64) map[string]types.ResolvedPupil {
	_, _, pupils := o.applyVariables(x)
	out := make(map[string]types.ResolvedPupil, len(pupils))
	for id, p := range pupils {
		cfg := o.findConfig(id)
		if cfg == nil || cfg.pupilModel == nil {
			continue
		}
		m := *cfg.pupilModel
		if p.active {
			m.AxialPosition = p.z
		}
		if p.dia > 0 {
			m.Diameter = p.dia
		}
		out[id] = m
	}
	return out
}
