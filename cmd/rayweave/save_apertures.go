package main

import (
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/optimize"
	"github.com/onohiroki/rayweaver/internal/types"
	"github.com/onohiroki/rayweaver/internal/vignette"
)

// finalizeSavedApertures makes the clear apertures in a document that is about
// to be written self-consistent:
//
//   - every stale computed_diameter report is dropped first (the geometry has
//     changed since the template's last fit pass, so keeping it would draw an
//     old aperture);
//   - if any surviving surface is fit-managed (no fixed diameter), the same
//     iterative vignette fit the `vignette` command runs is applied across the
//     document's configs, and the union diameter (one clear aperture per
//     surface ID, covering every position) is written back as computed_diameter.
//
// Fixed diameters are hardware and never changed; their report is capped at
// the diameter. A document that cannot be fitted (no chief/fields, a geometry
// the tracer rejects) keeps the cleared reports and is still saved; plot then
// falls back to the traced ray heights for its drawing.
func finalizeSavedApertures(input *types.Input, gc *glass.Catalog, command string) {
	if input == nil || len(input.Configs) == 0 {
		return
	}
	targets := make([]int, 0, len(input.Configs))
	needFit := false
	for ci := range input.Configs {
		cfg := &input.Configs[ci]
		if len(cfg.Surfaces) == 0 {
			continue
		}
		surfaces := append([]types.Surface(nil), cfg.Surfaces...)
		for i := range surfaces {
			surfaces[i].ComputedDiameter = 0
		}
		cfg.Surfaces = surfaces
		targets = append(targets, ci)
		for i := range surfaces {
			if surfaces[i].Diameter <= 0 {
				needFit = true
			}
		}
	}
	if !needFit || input.Chief == nil || gc == nil {
		return
	}

	wavelength := effectiveReferenceWavelength(input.Chief)
	iterations, clearanceMM := documentVignetteSettings(input.Vignette)
	unionDiam := make(map[int]float64)
	fitted := false

	for _, ci := range targets {
		cfg := &input.Configs[ci]
		fields := configPupilFields(input, cfg)
		if len(fields) == 0 {
			continue
		}
		label := configLabel(input.Configs, ci)
		sizing, err := vignetteSizingWavelengths(input, cfg, wavelength)
		if err != nil {
			sizeErr := err
			errOut("Warning: %s save: config %q: sizing wavelengths: %v; using the reference wavelength", command, label, sizeErr)
			sizing = []float64{wavelength}
		}
		prevPupil := cfg.PreparedPupil
		cfg.PreparedPupil = nil
		pupil, ok := preparePupilFor(input, cfg, fields, wavelength, gc)
		if !ok {
			errOut("Warning: %s save: config %q: cannot prepare the entrance pupil; clear apertures left unfitted", command, label)
			cfg.PreparedPupil = prevPupil
			continue
		}
		res := vignette.Run(cfg.Surfaces, vignette.Options{
			Fields:        fields,
			RefSurface:    input.Chief.ReferenceSurface,
			StopSurface:   pupil.StopSurface,
			Pupil:         &pupil,
			NumRays:       input.Chief.NumRays,
			GridType:      input.Chief.GridType,
			Wavelength:    wavelength,
			Wavelengths:   sizing,
			ClearanceMM:   clearanceMM,
			Iterations:    iterations,
			RayDefinition: chiefRayDefinition(*input),
		}, gc)
		for _, w := range res.Warnings {
			errOut("Warning: %s save: config %q: %s", command, label, w)
		}
		warnFieldSkips(label, res.FieldSolutions)
		for _, s := range res.Surfaces {
			if s.ComputedDiameter > unionDiam[s.ID] {
				unionDiam[s.ID] = s.ComputedDiameter
			}
		}
		fitted = true
		cfg.PreparedPupil = prevPupil
	}
	if !fitted {
		return
	}

	for _, ci := range targets {
		cfg := &input.Configs[ci]
		for i := range cfg.Surfaces {
			s := &cfg.Surfaces[i]
			d, ok := unionDiam[s.ID]
			if !ok || d <= 0 {
				continue
			}
			if s.Diameter > 0 && d > s.Diameter {
				d = s.Diameter
			}
			s.ComputedDiameter = d
		}
	}
}

// fitSavedMinimumSingle fits the clear apertures of one materialised
// global-result minimum on a copy of the document with that minimum's own
// pupil applied. The caller keeps the fitted surface slice in the record so
// `escape extract` and the streamed --save file carry the same apertures.
func fitSavedMinimumSingle(input types.Input, variables []optimize.Variable, x []float64, cfg *types.Config, surfaces []types.Surface, gc *glass.Catalog, command string) []types.Surface {
	tmp := cloneChiefForOutput(input)
	if cfg != nil {
		c := *cfg
		c.Surfaces = surfaces
		tmp.Configs = []types.Config{c}
	} else {
		tmp.Configs = []types.Config{{Surfaces: surfaces}}
	}
	applyPupilVariables(&tmp, variables, x)
	finalizeSavedApertures(&tmp, gc, command)
	return tmp.Configs[0].Surfaces
}

func fitSavedMinimumMulti(input types.Input, opt *types.OptimizationConfig, x []float64, cfgs []types.Config, gc *glass.Catalog, command string) []types.Config {
	tmp := cloneChiefForOutput(input)
	tmp.Configs = append([]types.Config(nil), cfgs...)
	applyPupilVariablesMulti(&tmp, opt, x)
	finalizeSavedApertures(&tmp, gc, command)
	return tmp.Configs
}
