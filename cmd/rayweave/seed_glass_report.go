package main

import (
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/types"
)

// seedGlassRanked is one candidate of a slot with its catalog nd/vd and the
// rank metric's distance. The document stores the candidate names only, so a
// display path (`seed glass rank --verbose-format text`, `list glasses`)
// rebuilds the numbers from the catalog at report time.
type seedGlassRanked struct {
	Name   string
	ND     float64
	VD     float64
	OK     bool
	Dist   float64
	DistOK bool
}

// seedGlassRanking lists a slot's candidates in their stored order with the
// distance recomputed from the slot's current glass. An unresolvable name (a
// hand-added key the catalog does not know, or a glass file that was not
// loaded) keeps its name but carries no numbers; so does a slot without a
// recorded current glass, since the distance is measured from it.
func seedGlassRanking(slot types.SeedGlassSlot, gc *glass.Catalog, metric string) []seedGlassRanked {
	out := make([]seedGlassRanked, 0, len(slot.Glasses))
	for _, name := range slot.Glasses {
		r := seedGlassRanked{Name: name}
		if nd, vd, ok := seedGlassCandidateNDVD(gc, name); ok {
			r.ND, r.VD, r.OK = nd, vd, true
			// --include-current writes the model glass as a rounded "nd:vd"
			// label; measuring from the rounded point would report a small
			// non-zero distance for the glass the slot currently has.
			if name == seedGlassModelName(slot.Current.ND, slot.Current.VD) {
				r.ND, r.VD = slot.Current.ND, slot.Current.VD
			}
			if slot.Current.ND > 0 && slot.Current.VD > 0 {
				r.Dist = seedGlassDistance(slot, r.ND, r.VD, metric)
				r.DistOK = true
			}
		}
		out = append(out, r)
	}
	return out
}

// seedGlassModelName is the "nd:vd" label rank writes into a candidate list
// when --include-current adds the slot's current model glass.
func seedGlassModelName(nd, vd float64) string {
	return fmt.Sprintf("%.5f:%.2f", nd, vd)
}

// seedGlassCandidateNDVD resolves a candidate name to (nd, vd). Rank writes
// catalog keys, and `--include-current` (or a hand edit) can add a model glass
// as "nd:vd"; both forms are accepted.
func seedGlassCandidateNDVD(gc *glass.Catalog, name string) (float64, float64, bool) {
	if gc != nil {
		if g, ok := gc.Lookup(name); ok {
			if nd, vd, ok := glass.NDVD(g); ok && nd > 0 && vd > 0 {
				return nd, vd, true
			}
		}
	}
	if ndStr, vdStr, ok := strings.Cut(name, ":"); ok {
		nd, errND := strconv.ParseFloat(strings.TrimSpace(ndStr), 64)
		vd, errVD := strconv.ParseFloat(strings.TrimSpace(vdStr), 64)
		if errND == nil && errVD == nil && nd > 0 && vd > 0 {
			return nd, vd, true
		}
	}
	return 0, 0, false
}

// seedGlassDistance recomputes the rank metric for one candidate. It mirrors
// the loop in runSeedGlassRank: normalized (nd, vd) distance, or the
// sensitivity-weighted distance that also looks at the slot's colour terms.
func seedGlassDistance(slot types.SeedGlassSlot, nd, vd float64, metric string) float64 {
	ndMin, ndMax, vdMin, vdMax := glass.DefaultGlassRange()
	ndSpan := ndMax - ndMin
	vdSpan := vdMax - vdMin
	if metric == "sensitivity" {
		info := seedGlassSlotInfo{nd: slot.Current.ND, vd: slot.Current.VD, diag: slot.Diagnostics}
		return seedGlassSensitivityDistance(info, nd, vd, ndSpan, vdSpan)
	}
	n0 := (slot.Current.ND - ndMin) / ndSpan
	v0 := (slot.Current.VD - vdMin) / vdSpan
	n1 := (nd - ndMin) / ndSpan
	v1 := (vd - vdMin) / vdSpan
	return math.Hypot(n1-n0, v1-v0)
}

// writeSeedGlassSlots prints one indented block per slot: the current glass,
// the paraxial diagnostics, the bindings and the ranked candidates with their
// distance. Both the rank text report and `list glasses` use it, so the two
// views cannot drift apart.
func writeSeedGlassSlots(w io.Writer, slots []types.SeedGlassSlot, gc *glass.Catalog, metric string) {
	for _, slot := range slots {
		head := fmt.Sprintf("  %s  surface %d", slot.Slot, slot.Surface)
		if slot.Config != "" {
			head += " (" + slot.Config + ")"
		}
		head += fmt.Sprintf("  current nd %s vd %s",
			seedGlassNumber(slot.Current.ND), seedGlassNumber(slot.Current.VD))
		fmt.Fprintln(w, head)

		d := slot.Diagnostics
		fmt.Fprintf(w, "      power %s  nu %s  h %s  h_chief %s  axial %s  lateral %s\n",
			seedGlassNumber(d.Power), seedGlassNumber(d.Nu), seedGlassNumber(d.HMarginal),
			seedGlassNumber(d.HChief), seedGlassNumber(d.AxialColor), seedGlassNumber(d.Lateral))

		if b := seedGlassBindingsText(slot.Bindings); b != "" {
			fmt.Fprintf(w, "      bindings %s\n", b)
		}
		if len(slot.Glasses) > 0 {
			fmt.Fprintln(w, "      glasses:")
			for _, r := range seedGlassRanking(slot, gc, metric) {
				switch {
				case !r.OK:
					fmt.Fprintf(w, "        %s  (not in the loaded catalog)\n", r.Name)
				case !r.DistOK:
					fmt.Fprintf(w, "        %s  nd %s  vd %s  distance -\n",
						r.Name, seedGlassNumber(r.ND), seedGlassNumber(r.VD))
				default:
					fmt.Fprintf(w, "        %s  nd %s  vd %s  distance %s\n",
						r.Name, seedGlassNumber(r.ND), seedGlassNumber(r.VD), seedGlassNumber(r.Dist))
				}
			}
		}
	}
}

// seedGlassBindingsText renders a slot's (config, surface) bindings as
// "wide/1, tele/1".
func seedGlassBindingsText(bindings []types.SeedGlassBinding) string {
	parts := make([]string, 0, len(bindings))
	for _, b := range bindings {
		if b.Config == "" {
			parts = append(parts, strconv.Itoa(b.Surface))
			continue
		}
		parts = append(parts, fmt.Sprintf("%s/%d", b.Config, b.Surface))
	}
	return strings.Join(parts, ", ")
}

// seedGlassNumber formats a report value with six significant digits, keeping
// exact zeros readable instead of 0.00000e+00.
func seedGlassNumber(v float64) string {
	if math.Abs(v) < 1e-12 {
		return "0"
	}
	return strconv.FormatFloat(v, 'g', 6, 64)
}

// writeSeedGlassTable renders the candidates as one table: the first row of a
// slot carries the slot, its representative surface and every binding, and the
// rows below it are the slot's glasses (the current model glass first, then
// the ranked candidates). Column widths span the whole section. The document
// stores the candidate names only, so nd/vd and the metric distance are
// recomputed from the catalog; an unresolvable name keeps "-" there.
func writeSeedGlassTable(w io.Writer, slots []types.SeedGlassSlot, gc *glass.Catalog, metric string) {
	if len(slots) == 0 {
		return
	}
	cols := []tableColumn{
		{header: "slot"},
		{header: "surface", right: true},
		{header: "bindings"},
		{header: "glass"},
		{header: "nd", right: true},
		{header: "vd", right: true},
		{header: "distance", right: true},
	}
	add := func(cells [7]string) {
		for i, cell := range cells {
			cols[i].cells = append(cols[i].cells, cell)
		}
	}
	for _, slot := range slots {
		add([7]string{
			slot.Slot,
			strconv.Itoa(slot.Surface),
			seedGlassBindingsText(slot.Bindings),
			"current",
			seedGlassNumber(slot.Current.ND),
			seedGlassNumber(slot.Current.VD),
			"-",
		})
		for _, r := range seedGlassRanking(slot, gc, metric) {
			nd, vd, distance := "-", "-", "-"
			if r.OK {
				nd, vd = seedGlassNumber(r.ND), seedGlassNumber(r.VD)
			}
			if r.DistOK {
				distance = seedGlassNumber(r.Dist)
			}
			add([7]string{"", "", "", r.Name, nd, vd, distance})
		}
	}
	fmt.Fprint(w, renderTable(cols))
}
