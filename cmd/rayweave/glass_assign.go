package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/onohiroki/rayweaver/internal/clispec"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/types"
)

// runGlassAssign applies explicit slot=glass assignments to a lens. Unlike
// `optimize snap` it never picks a nearest glass, and unlike `glass
// select` it does not need a sweep result: the caller names the slots to
// replace, and every slot left unnamed keeps its model glass and its nd/vd
// variables.
func runGlassAssign(data []byte, args []string) {
	fs := flag.NewFlagSet("glass assign", flag.ExitOnError)
	opts := clispec.Bind(clispec.GlassAssign, fs)
	if err := opts.Parse(args); err != nil {
		errExitf("Error: %v", err)
	}
	if err := validateOptimizationKeys(data); err != nil {
		errExitf("Error: %v", err)
	}
	sets := opts.Strings("set")
	if len(sets) == 0 {
		errExitf("Error: at least one --set SLOT=GLASS is required (list the slots with 'rayweave glass rank' or 'list glass')")
	}

	doc := parseYAML[types.Output](data)
	input := doc.Input
	if input.Optimization == nil {
		errExitf("Error: 'optimization' is required")
	}
	if input.Chief == nil {
		input.Chief = &types.ChiefInput{}
	}
	opts.WriteBack(&input)

	gc, _ := openGlass(&input, opts.String("glass-dir"), opts.Strings("glass-file")...)
	if gc == nil {
		gc = glass.NewCatalog()
	}
	if err := validateGlassCatalogData(input, gc); err != nil {
		errExitf("Error: %v", err)
	}

	slots, err := glassAssignSlots(input, gc)
	if err != nil {
		errExitf("Error: %v", err)
	}
	if len(slots) == 0 {
		errExitf("Error: no nd/vd glass variable slots found (declare nd and vd variables for model glasses)")
	}
	assigned, err := parseGlassAssignments(sets, slots, gc)
	if err != nil {
		errExitf("Error: %v", err)
	}
	for _, sl := range slots {
		name, ok := assigned[sl.Slot]
		if !ok {
			continue
		}
		if g, found := gc.Lookup(name); found && g.Type == types.GlassTypeModel {
			errOut("note: glass assign: %s=%s is a model glass from glass_catalog.entries (nd/vd approximation)", sl.Slot, name)
		}
	}

	// A full combo keeps the unnamed slots at their model (nd, vd): the EFL
	// repair must evaluate the lens that is actually being built, not one with
	// those elements frozen at their catalog values.
	full := make([]string, len(slots))
	var applied []types.GlassSlot
	var modelSlots []string
	for i, sl := range slots {
		if name, ok := assigned[sl.Slot]; ok {
			full[i] = name
			applied = append(applied, sl)
			continue
		}
		value, err := glassSlotModelValue(input, sl, gc)
		if err != nil {
			errExitf("Error: %v", err)
		}
		full[i] = value
		modelSlots = append(modelSlots, sl.Slot)
	}

	wls := glassWavelengths(input, input.Optimization.Glass)
	base, err := buildGlassContext(input, gc)
	if err != nil {
		errExitf("Error: %v", err)
	}
	adj := glassAssignPolicy(input, doc.GlassSweepResult)
	lens, err := buildGlassLensStrip(input, base, gc, slots, full, wls, adj, applied)
	if err != nil {
		errExitf("Error: %v", err)
	}

	res := &types.GlassAssignResult{ModelSlots: modelSlots}
	for _, sl := range applied {
		bindings := sl.Bindings
		if len(bindings) == 0 {
			bindings = []types.GlassBinding{{Config: sl.Config, Surface: sl.Surface}}
		}
		res.Applied = append(res.Applied, types.GlassAssignment{
			Slot:     sl.Slot,
			Surface:  sl.Surface,
			Config:   sl.Config,
			Bindings: bindings,
			Glass:    assigned[sl.Slot],
		})
	}
	if res.Applied == nil {
		res.Applied = []types.GlassAssignment{}
	}

	doc.Input = lens
	doc.GlassAssign = res
	b, err := yaml.Marshal(doc)
	if err != nil {
		errExitf("Error: marshal: %v", err)
	}
	if save := opts.String("save"); save != "" {
		path, err := saveGlassAssign(save, b)
		if err != nil {
			errExitf("Error: %v", err)
		}
		errOut("glass assign: wrote %s", path)
	}
	errOut("glass assign: %d slots applied, %d model slots remain", len(res.Applied), len(res.ModelSlots))
	fmt.Print(string(b))
}

// glassAssignSlots prefers the ranked candidate list (it records the
// bindings of a shared variable across configs) and falls back to discovering
// the nd/vd slots from the variables, so `rank | assign` and a hand-written
// document both work.
func glassAssignSlots(input types.Input, gc *glass.Catalog) ([]types.GlassSlot, error) {
	if input.Optimization != nil && input.Optimization.Glass != nil &&
		len(input.Optimization.Glass.Candidates) > 0 {
		return append([]types.GlassSlot(nil), input.Optimization.Glass.Candidates...), nil
	}
	infos, err := discoverGlassSlots(input, gc)
	if err != nil {
		return nil, err
	}
	slots := make([]types.GlassSlot, 0, len(infos))
	for _, sl := range infos {
		slots = append(slots, types.GlassSlot{
			Slot:     sl.slot,
			Surface:  sl.surface,
			Config:   sl.config,
			Bindings: sl.bindings,
			Model:    types.GlassValue{ND: sl.nd, VD: sl.vd},
		})
	}
	return slots, nil
}

// parseGlassAssignments validates every --set against the document's slots
// and the loaded catalog. A bare nd:vd is rejected: assign exists to put a real
// dispersion on the element, which is exactly what a model glass lacks.
func parseGlassAssignments(sets []string, slots []types.GlassSlot, gc *glass.Catalog) (map[string]string, error) {
	bySlot := make(map[string]types.GlassSlot, len(slots))
	names := make([]string, 0, len(slots))
	for _, sl := range slots {
		bySlot[sl.Slot] = sl
		names = append(names, sl.Slot)
	}
	assigned := make(map[string]string, len(sets))
	for _, raw := range sets {
		slot, name, ok := strings.Cut(raw, "=")
		slot = strings.TrimSpace(slot)
		name = strings.TrimSpace(name)
		if !ok || slot == "" || name == "" {
			return nil, fmt.Errorf("invalid --set %q (want SLOT=GLASS)", raw)
		}
		if _, ok := bySlot[slot]; !ok {
			return nil, fmt.Errorf("unknown slot %q (slots: %s)", slot, strings.Join(names, ", "))
		}
		if _, dup := assigned[slot]; dup {
			return nil, fmt.Errorf("slot %s is assigned twice", slot)
		}
		if strings.Contains(name, ":") {
			return nil, fmt.Errorf("slot %s: %q is an inline model glass; assign a catalog key", slot, name)
		}
		g, ok := gc.Lookup(name)
		if !ok {
			return nil, fmt.Errorf("slot %s: glass %q is not in the loaded catalog", slot, name)
		}
		nd, vd, ok := glass.NDVD(g)
		if !ok || nd <= 0 || vd <= 0 {
			return nil, fmt.Errorf("slot %s: glass %q has no nd/vd in the catalog", slot, name)
		}
		assigned[slot] = name
	}
	return assigned, nil
}

// glassSlotModelValue returns the unnamed slot's current glass as the
// nd:vd form resolveGlassMaterial understands. Rank records it in `model`; a
// hand-edited candidate list may omit it, so the document's surface is read as
// a fallback.
func glassSlotModelValue(input types.Input, sl types.GlassSlot, gc *glass.Catalog) (string, error) {
	nd, vd := sl.Model.ND, sl.Model.VD
	if nd <= 0 || vd <= 0 {
		for _, cfg := range input.Configs {
			if sl.Config != "" && cfg.ID != sl.Config {
				continue
			}
			nd, vd = materialNDVD(cfg.Surfaces, sl.Surface, gc)
			if nd > 0 && vd > 0 {
				break
			}
		}
	}
	if nd <= 0 || vd <= 0 {
		return "", fmt.Errorf("slot %s has no model nd/vd; assign it explicitly with --set %s=GLASS", sl.Slot, sl.Slot)
	}
	return glassModelName(nd, vd), nil
}

// glassAssignPolicy reads the EFL/refocus policy assign replays. An explicit
// `optimization.glass.sweep` value (including a --adjust-efl/--refocus
// write-back) wins; otherwise the policy a sweep result recorded is used, so
// `glass sweep | glass assign` replays the campaign's settings.
func glassAssignPolicy(input types.Input, campaign *types.GlassSweepResult) glassAdjust {
	adj := glassAdjust{adjust: true, refocus: false}
	setAdjust, setRefocus := false, false
	if input.Optimization != nil && input.Optimization.Glass != nil &&
		input.Optimization.Glass.Sweep != nil {
		sweep := input.Optimization.Glass.Sweep
		if sweep.AdjustEFL != nil {
			adj.adjust = *sweep.AdjustEFL
			setAdjust = true
		}
		if sweep.Refocus != nil {
			adj.refocus = *sweep.Refocus
			setRefocus = true
		}
	}
	if campaign != nil {
		if !setAdjust && campaign.AdjustEFL != nil {
			adj.adjust = *campaign.AdjustEFL
		}
		if !setRefocus && campaign.Refocus != nil {
			adj.refocus = *campaign.Refocus
		}
	}
	return adj
}

// saveGlassAssign writes the assigned document to FILE. Unlike select's
// prefix there is one document, so the path is used as given; a missing
// extension becomes .yaml.
func saveGlassAssign(path string, data []byte) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", fmt.Errorf("--save needs a file name")
	}
	if filepath.Ext(path) == "" {
		path += ".yaml"
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", err
	}
	return path, nil
}
