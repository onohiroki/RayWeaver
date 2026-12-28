package main

import (
	"fmt"

	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

// seedHandoverContext is the part of the seed context the handover rewrite
// needs, rebuilt from a campaign document: the configs, the airspace bounds and
// the back-focus windows. It carries no optimizer and no sampler state, so a
// reader can rebuild a saved seed without running the search again.
func seedHandoverContext(input *types.Input, sc *types.SeedConfig, gc *glass.Catalog) *seedContext {
	ctx := &seedContext{
		gc:         gc,
		wavelength: effectiveReferenceWavelength(input.Chief),
		configs:    seedConfigInputs(*input, gc),
	}
	if sc != nil && sc.Gates != nil {
		if sc.Gates.Gap != nil {
			ctx.minGap = sc.Gates.Gap.Min
			ctx.maxGap = sc.Gates.Gap.Max
		}
		ctx.bfdByConfig = seedBFDRanges(sc.Gates.BackFocusByConfig)
	}
	if sc != nil && sc.Repair != nil && sc.Repair.Stop != nil && sc.Repair.Stop.Materialize != nil {
		ctx.stopEnabled = *sc.Repair.Stop.Materialize
	}
	return ctx
}

// seedDocFromRecord rebuilds the document the sweep saved for one record: the
// campaign document with the record's geometry, its glasses, its pupil and the
// handover rewrite (cam folded into variables, the stop rigid). The surfaces
// are the sized, cam-solved ones the save wrote, so the rebuilt lens is the
// saved lens without re-running the sampler, the cam or the aperture sizing.
func seedDocFromRecord(input types.Input, sc *types.SeedConfig, gc *glass.Catalog, rec types.SeedRecord) (*types.Input, error) {
	if len(rec.Lenses) == 0 {
		return nil, fmt.Errorf("record %d/%d carries no lens geometry", rec.Chunk, rec.SampleIndex)
	}
	doc := cloneSeedDocument(&input)
	geo := make(map[string][]types.Surface, len(rec.Lenses))
	for _, lens := range rec.Lenses {
		surfaces := make([]types.Surface, 0, len(lens.Surfaces))
		for _, s := range lens.Surfaces {
			// A record from before the type field carries none; the seed only
			// draws spheres, so that is what the saved lens was.
			typ := s.Type
			if typ == "" {
				typ = types.Sphere
			}
			surfaces = append(surfaces, types.Surface{
				ID:               s.ID,
				Type:             typ,
				Curvature:        s.Curvature,
				Thickness:        s.Thickness,
				Diameter:         s.Diameter,
				Conic:            s.Conic,
				Material:         types.Material{Key: s.Key, ND: s.ND, VD: s.VD},
				DiffractionOrder: 1,
				Role:             seedSurfaceRole(s.Stop),
			})
		}
		geo[lens.Config] = surfaces
	}
	for i := range doc.Configs {
		if surfaces, ok := geo[doc.Configs[i].ID]; ok {
			doc.Configs[i].Surfaces = surfaces
		}
	}
	if len(rec.Glasses) > 0 {
		if doc.GlassCatalog == nil {
			doc.GlassCatalog = &types.GlassCatalog{}
		}
		doc.GlassCatalog.Entries = append(doc.GlassCatalog.Entries, rec.Glasses...)
	}
	if rec.Pupil != 0 {
		setEntrancePupilPosition(doc, rec.Pupil)
	}
	// Same order as the save: the iris becomes the pupil, then the handover
	// folds the cam away and adds the stop diameter (it needs the stop to be
	// declared).
	applySeedStop(doc, rec.StopSurface)
	seedHandover(doc, seedHandoverContext(doc, sc, gc), geo)
	return doc, nil
}

// writeSeedDocument writes a rebuilt seed document as YAML.
func writeSeedDocument(doc *types.Input, path string) error {
	data, err := yaml.Marshal(doc)
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data)
}

func seedSurfaceRole(stop bool) string {
	if stop {
		return "stop"
	}
	return ""
}
