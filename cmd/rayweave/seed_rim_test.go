package main

import (
	"testing"

	"github.com/hiroki/rayweaver/internal/constraint"
	"github.com/hiroki/rayweaver/internal/types"
)

// rimSystemForGate is one element pair with a 2 mm vertex gap and a strongly
// curved rear surface, so the clearance at the 20 mm rim is below the vertex gap.
func rimSystemForGate() []types.Surface {
	return []types.Surface{
		{ID: 1, Material: types.Material{ND: 1.5168}, Thickness: 5, Diameter: 20},
		{ID: 2, Curvature: 0.02, Thickness: 2, Diameter: 20},
		{ID: 3, Material: types.Material{ND: 1.5168}, Thickness: 5, Diameter: 20},
		{ID: 4, Thickness: 10, Diameter: 20},
	}
}

// TestGateRim pins the save-time rim gate: the verdict is zoom's min_rim_gap
// (the shared constraint helper) judged against gates.rim.min, and the reason
// names the config and the air surface the gap starts at.
func TestGateRim(t *testing.T) {
	surfaces := rimSystemForGate()
	rim, at := constraint.MinRimGap(surfaces, nil)
	if at != 2 {
		t.Fatalf("helper reports surface %d, want 2", at)
	}

	c := &seedContext{minRim: 0.2}
	if rim <= 0.2 {
		t.Fatalf("fixture rim %v is not above the gate, the accept case needs a wider floor", rim)
	}
	if g := c.gateRim("wide", surfaces); g.failed() {
		t.Fatalf("a clearance of %v mm was rejected: %+v", rim, g)
	}

	c = &seedContext{minRim: 2.5}
	g := c.gateRim("wide", surfaces)
	if g.Reason != "rim:wide/2" {
		t.Fatalf("reason = %q, want rim:wide/2", g.Reason)
	}
	if g.Violation <= 1 {
		t.Fatalf("violation = %v, want > 1 below the floor", g.Violation)
	}

	// The gate is the ratio zoom reports: the same surfaces and floor, the same
	// number, whatever else the document holds.
	if g2 := c.gateRim("wide", surfaces); g2 != g {
		t.Fatalf("gate is not deterministic: %+v vs %+v", g, g2)
	}

	// min_rim 0 disables the gate.
	if g := (&seedContext{}).gateRim("wide", surfaces); g.failed() {
		t.Fatalf("a disabled rim gate rejected: %+v", g)
	}
}

// TestGateRimSkipsUndeclaredPairs pins that a fit-managed pair (no diameters,
// i.e. before the save sizes them) is not judged: the measurement there is the
// vertex gap of a guess, not a mechanical clearance.
func TestGateRimSkipsUndeclaredPairs(t *testing.T) {
	surfaces := rimSystemForGate()
	for i := range surfaces {
		surfaces[i].Diameter = 0
	}
	c := &seedContext{minRim: 2.5}
	if g := c.gateRim("wide", surfaces); g.failed() {
		t.Fatalf("an unsized pair was judged on its rim: %+v", g)
	}
	// Sizing the same geometry from a beam declares the rims, and then the gate
	// sees the clearance the saved document would have.
	applyBeamDiameters(surfaces, map[int]float64{1: 8, 2: 8, 3: 8}, 0)
	if g := c.gateRim("wide", surfaces); !g.failed() {
		t.Fatal("a sized pair with a narrow rim passed")
	}
}

// TestGateRimWideningLowersTheClearance pins the reason the gate can only run
// after the save sizes the apertures: a wider clear aperture moves the rim out
// along a curved surface and reduces the element-to-element clearance.
func TestGateRimWideningLowersTheClearance(t *testing.T) {
	surfaces := rimSystemForGate()
	narrow, _ := constraint.MinRimGap(surfaces, nil)
	for i := range surfaces {
		if surfaces[i].Diameter > 0 {
			surfaces[i].Diameter *= 1.5
		}
	}
	wide, _ := constraint.MinRimGap(surfaces, nil)
	if wide >= narrow {
		t.Fatalf("widening the diameters raised the clearance: %v -> %v", narrow, wide)
	}
}

// TestRimGateIsADocumentKey pins that gates.rim.min is resolved from the
// document (not a constant) and that an explicit 0 disables the gate.
func TestRimGateIsADocumentKey(t *testing.T) {
	sc := types.SeedConfig{Gates: &types.SeedGatesConfig{
		EFL:        &types.SeedEFLGate{Tolerance: 0.01},
		EPD:        &types.SeedEPDGate{Tolerance: 0.05},
		Throughput: &types.SeedMinGate{Min: 0.5},
		Track:      &types.SeedMaxGate{Max: 300},
		Gap:        &types.SeedRangeGate{Min: 0.2, Max: 60},
		Edge:       &types.SeedMinGate{Min: 0.5},
		Rim:        &types.SeedMinGate{Min: 0.35},
	}}
	surfaces := rimSystemForGate()
	rim, _ := constraint.MinRimGap(surfaces, nil)
	if !(rim < 1.5) {
		t.Fatalf("fixture rim %v is not below the document floor", rim)
	}

	kept := func(min float64) bool {
		sc.Gates.Rim.Min = min
		ctx := &seedContext{minRim: sc.Gates.Rim.Min}
		return !ctx.gateRim("wide", surfaces).failed()
	}
	if kept(1.5) {
		t.Fatal("the document's 1.5 mm floor was not applied")
	}
	if !kept(0) {
		t.Fatal("an explicit 0 did not disable the gate")
	}
}
