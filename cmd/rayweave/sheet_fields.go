package main

import (
	"fmt"
	"math"

	"github.com/onohiroki/rayweaver/internal/clispec"
	"github.com/onohiroki/rayweaver/internal/graph"
	"github.com/onohiroki/rayweaver/internal/types"
)

const sheetFieldAngleEps = 1e-6

// sheetFieldTarget is one field angle selected for the A4 sheet. existing is
// the index into the base graph fields, or -1 when the angle must be computed.
type sheetFieldTarget struct {
	angle    float64
	existing int
}

// sheetFieldTargets reduces the document's fields to the sheet rule: one field
// is kept unchanged; otherwise use three (min, max and a middle angle). The
// middle angle is an existing field exactly at the midpoint when one exists,
// else the nearest existing interior field just outside the midpoint, else the
// computed midpoint itself.
func sheetFieldTargets(fields []graph.Field) []sheetFieldTarget {
	if len(fields) == 0 {
		return nil
	}
	if len(fields) == 1 {
		return []sheetFieldTarget{{angle: fields[0].Chief.FieldAngle, existing: 0}}
	}
	minIdx, maxIdx := 0, 0
	for i := range fields {
		a := fields[i].Chief.FieldAngle
		if a < fields[minIdx].Chief.FieldAngle {
			minIdx = i
		}
		if a > fields[maxIdx].Chief.FieldAngle {
			maxIdx = i
		}
	}
	minA := fields[minIdx].Chief.FieldAngle
	maxA := fields[maxIdx].Chief.FieldAngle
	if maxA-minA <= sheetFieldAngleEps {
		return []sheetFieldTarget{{angle: minA, existing: 0}}
	}
	mid := (minA + maxA) / 2
	midIdx := -1
	for i := range fields {
		if math.Abs(fields[i].Chief.FieldAngle-mid) <= sheetFieldAngleEps {
			midIdx = i
			break
		}
	}
	if midIdx < 0 {
		// One step outside the midpoint: the nearest interior field farther
		// from the optical axis than the midpoint.
		midAbs := math.Abs(mid)
		bestAbs := math.Inf(1)
		for i := range fields {
			if i == minIdx || i == maxIdx {
				continue
			}
			a := math.Abs(fields[i].Chief.FieldAngle)
			if a <= midAbs+sheetFieldAngleEps {
				continue
			}
			if a < bestAbs-sheetFieldAngleEps {
				bestAbs = a
				midIdx = i
			}
		}
	}
	midAngle := mid
	if midIdx >= 0 {
		midAngle = fields[midIdx].Chief.FieldAngle
	}
	return []sheetFieldTarget{
		{angle: minA, existing: minIdx},
		{angle: midAngle, existing: midIdx},
		{angle: maxA, existing: maxIdx},
	}
}

// sheetFieldSelection is the resolved field set for one A4 sheet: graph fields
// (renumbered 0..2 when three are drawn), matching field definitions for
// recomputation, and the selected target angles.
type sheetFieldSelection struct {
	targets []sheetFieldTarget
	fields  []graph.Field
	defs    []types.FieldDef
}

// selectSheetFields normalizes the base fields to the sheet rule and traces
// any missing angles in memory (the document's field list is not rewritten).
func selectSheetFields(output *types.Output, idx int, opts *clispec.Options, base []graph.Field, allowCompute bool) (*sheetFieldSelection, error) {
	if len(base) == 0 {
		return nil, fmt.Errorf("no fields to draw")
	}
	targets := sheetFieldTargets(base)
	configFlag := opts.String("config")
	allDefs := resolveConfigFieldDefs(output.Input, &configFlag)
	defFor := func(t sheetFieldTarget) types.FieldDef {
		if t.existing >= 0 {
			f := base[t.existing]
			if f.Index >= 0 && f.Index < len(allDefs) {
				return allDefs[f.Index]
			}
		}
		return types.FieldDef{Angle: t.angle}
	}
	sel := &sheetFieldSelection{targets: targets}
	if len(targets) == 1 {
		// A single field is drawn as supplied.
		t := targets[0]
		sel.fields = []graph.Field{base[t.existing]}
		sel.defs = []types.FieldDef{defFor(t)}
		return sel, nil
	}
	needCompute := false
	for _, t := range targets {
		if t.existing < 0 {
			needCompute = true
		}
	}
	defs := make([]types.FieldDef, len(targets))
	for i, t := range targets {
		defs[i] = defFor(t)
	}
	sel.defs = defs
	if needCompute {
		if !allowCompute {
			return nil, fmt.Errorf("sheet needs chief data at the midpoint field; run chief for that field or pass --compute")
		}
		rays, err := computeChiefRays(output, idx, opts, defs, true, false)
		if err != nil {
			return nil, err
		}
		if len(rays) != len(targets) {
			return nil, fmt.Errorf("sheet fields: chief returned %d rays for %d fields", len(rays), len(targets))
		}
		sel.fields = make([]graph.Field, len(targets))
		for i := range rays {
			sel.fields[i] = graph.Field{Index: i, Chief: rays[i]}
		}
		return sel, nil
	}
	sel.fields = make([]graph.Field, len(targets))
	for i, t := range targets {
		f := base[t.existing]
		f.Index = i
		sel.fields[i] = f
	}
	return sel, nil
}

// selectSheetSpotResult picks the spot fields matching the sheet's field set.
// Stored fields are reused; missing angles are sampled with the spot kernel.
func selectSheetSpotResult(output *types.Output, idx int, opts *clispec.Options, existing *types.SpotResult, sel *sheetFieldSelection, allowCompute bool) (*types.SpotResult, error) {
	if len(sel.targets) == 0 {
		return nil, fmt.Errorf("no spot fields to draw")
	}
	apply := func(dst *types.SpotFieldResult, pos int) {
		dst.FieldAngle = sel.fields[pos].Chief.FieldAngle
		dst.ImageHeight = sel.fields[pos].Chief.ImageHeight
		dst.FieldIndex = sel.fields[pos].Index
	}
	if existing == nil {
		if !allowCompute {
			return nil, fmt.Errorf("sheet needs spot_result; run 'rayweave analysis spot' first or pass --compute")
		}
		indexes := make([]int, len(sel.fields))
		for i := range sel.fields {
			indexes[i] = sel.fields[i].Index
		}
		comp, err := computeSpotResultForFields(output, idx, opts, sel.defs, indexes)
		if err != nil {
			return nil, err
		}
		if len(comp.Fields) != len(sel.fields) {
			return nil, fmt.Errorf("spot returned %d fields for %d sheet fields", len(comp.Fields), len(sel.fields))
		}
		for i := range comp.Fields {
			apply(&comp.Fields[i], i)
		}
		return comp, nil
	}

	out := *existing
	out.Fields = make([]types.SpotFieldResult, len(sel.targets))
	used := make([]bool, len(existing.Fields))
	type missingField struct {
		pos   int
		def   types.FieldDef
		index int
	}
	var missing []missingField
	for ti, t := range sel.targets {
		match := -1
		for fi := range existing.Fields {
			if used[fi] {
				continue
			}
			if math.Abs(existing.Fields[fi].FieldAngle-t.angle) <= sheetFieldAngleEps {
				match = fi
				break
			}
		}
		if match >= 0 {
			out.Fields[ti] = existing.Fields[match]
			used[match] = true
			continue
		}
		missing = append(missing, missingField{pos: ti, def: sel.defs[ti], index: sel.fields[ti].Index})
	}
	if len(missing) > 0 {
		if !allowCompute {
			return nil, fmt.Errorf("sheet needs spot_result at every sheet field; compute the missing fields first or pass --compute")
		}
		defs := make([]types.FieldDef, len(missing))
		indexes := make([]int, len(missing))
		for i, m := range missing {
			defs[i] = m.def
			indexes[i] = m.index
		}
		comp, err := computeSpotResultForFields(output, idx, opts, defs, indexes)
		if err != nil {
			return nil, err
		}
		if len(comp.Fields) != len(missing) {
			return nil, fmt.Errorf("spot returned %d fields for %d missing sheet fields", len(comp.Fields), len(missing))
		}
		for i, m := range missing {
			out.Fields[m.pos] = comp.Fields[i]
		}
	}
	for i := range out.Fields {
		apply(&out.Fields[i], i)
	}
	return &out, nil
}
