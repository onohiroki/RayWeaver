package exporter

import (
	"github.com/onohiroki/rayweaver/internal/chief"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/stop"
	"github.com/onohiroki/rayweaver/internal/types"
)

// withMaterializedStop returns a copy of input with a physical stop inserted
// when the document's entrance pupil is a stated plane (or derived) and the
// config being exported has no physical stop. ZEMAX, CODE V and OSLO encode a
// stop on a surface, so a plane in object space must be materialized first;
// the same solver the stop subcommand uses guarantees the exported stop
// delivers the document's EPD. A document that already has an aperture stop is
// returned unchanged, and a solve that the geometry cannot host is reported
// through warn and exported without a stop (best effort).
func withMaterializedStop(input *types.Input, configs []int, gc *glass.Catalog, warn Warn) *types.Input {
	if input == nil || input.Chief == nil || len(input.Configs) == 0 || len(configs) == 0 {
		return input
	}
	if gc == nil {
		gc = glass.NewCatalog()
	}
	ref := configs[0]
	if ref < 0 || ref >= len(input.Configs) {
		return input
	}
	// The exported stop is taken from the first config (see WriteZemax); a
	// per-config declaration that already names a stop there needs no
	// synthesis.
	if resolveStop(&input.Configs[ref], input.Chief) >= 0 {
		return input
	}
	wl := input.Chief.ReferenceWavelength
	if wl <= 0 {
		wl = types.DefaultWavelength
	}

	// Resolve the reference pupil (prepared by the command when available).
	refPupil := types.ResolvedPupil{}
	if p := input.Configs[ref].PreparedPupil; p != nil {
		refPupil = *p
	} else {
		p, _, err := chief.PreparePupil(chief.PupilRequest{
			Chief:            input.Chief,
			Pupil:            input.Configs[ref].EffectivePupil(input.Chief),
			Aperture:         input.Configs[ref].EffectiveAperture(input.Chief),
			Surfaces:         input.Configs[ref].Surfaces,
			Fields:           input.Chief.Fields,
			ReferenceSurface: input.Chief.ReferenceSurface,
			NumRays:          input.Chief.NumRays,
			Wavelength:       wl,
			Glass:            gc,
		})
		if err != nil || p.Diameter <= 0 {
			warnf(warn, "no physical stop to export: %v", err)
			return input
		}
		refPupil = p
	}

	ids := make([]string, len(input.Configs))
	surfaces := make([][]types.Surface, len(input.Configs))
	epds := make([]float64, len(input.Configs))
	for i := range input.Configs {
		ids[i] = input.Configs[i].ID
		surfaces[i] = input.Configs[i].Surfaces
		epds[i] = refPupil.Diameter
		if a := input.Configs[i].EffectiveAperture(input.Chief); a != nil {
			if epd, err := chief.ApertureDiameter(a, input.Configs[i].Surfaces, wl, gc); err == nil && epd > 0 {
				epds[i] = epd
			}
		}
	}

	out, report, err := stop.Materialize(stop.Request{
		ConfigIDs:  ids,
		Surfaces:   surfaces,
		Reference:  ref,
		EPZ:        refPupil.AxialPosition,
		EPD:        refPupil.Diameter,
		EPDs:       epds,
		Anchor:     stop.Rear,
		Wavelength: wl,
		Glass:      gc,
	})
	if err != nil {
		warnf(warn, "no physical stop to export: %v", err)
		return input
	}

	cp := *input
	cp.Configs = append([]types.Config(nil), input.Configs...)
	for i := range cp.Configs {
		cp.Configs[i].Surfaces = out[i]
	}
	ch := *input.Chief
	ch.Pupil = &types.PupilConfig{Mode: types.PupilModeApertureStop, StopSurface: report.StopID}
	cp.Chief = &ch
	warnf(warn, "the entrance pupil is a stated plane; inserted a physical stop (surface %d) for export", report.StopID)
	return &cp
}
