package main

import (
	"testing"

	"github.com/onohiroki/rayweaver/internal/optimize"
	"github.com/onohiroki/rayweaver/internal/types"
)

// TestSeedBackFocusByConfigGate pins the per-config BFD window: a zoom whose
// image plane is free solves only the EFL, so this gate is what keeps a
// position from focusing inside its last element.
func TestSeedBackFocusByConfigGate(t *testing.T) {
	c := &seedContext{bfdByConfig: map[string][2]float64{"tele": {5, 100}}}
	inside := types.ParaxialResult{FocalLength: 70, SecondPrincipalFocus: 40}
	if g := c.gateParaxial("tele", inside, true); g.failed() {
		t.Fatalf("inside window rejected: %+v", g)
	}
	short := types.ParaxialResult{FocalLength: 70, SecondPrincipalFocus: 2}
	g := c.gateParaxial("tele", short, true)
	if g.Reason != "focus:tele" {
		t.Fatalf("short focus: reason %q, want focus:tele", g.Reason)
	}
	long := types.ParaxialResult{FocalLength: 70, SecondPrincipalFocus: 140}
	if g := c.gateParaxial("tele", long, true); g.Reason != "focus:tele" {
		t.Fatalf("long focus: reason %q, want focus:tele", g.Reason)
	}
	// A config without a window keeps its old behaviour (no BFD gate).
	if g := c.gateParaxial("wide", short, true); g.failed() {
		t.Fatalf("wide rejected by tele's window: %+v", g)
	}
}

// TestSeedFingerprintVectorAddsWideGaps checks the zoom fingerprint: the wide
// element powers plus the internal air gaps (the object-side air and the back
// focus are not part of it).
func TestSeedFingerprintVectorAddsWideGaps(t *testing.T) {
	geo := map[string][]types.Surface{
		"wide": {
			{ID: 1, Material: types.Material{ND: 1.5168}, Thickness: 4},
			{ID: 2, Thickness: 7.5},
			{ID: 3, Material: types.Material{ND: 1.5168}, Thickness: 3},
			{ID: 4, Thickness: 20},
			{ID: 5, Thickness: 0},
		},
	}
	c := &seedContext{wideConfig: "wide", fingerprintGaps: true}
	fp := c.fingerprintVector([]float64{0.3, -0.7}, geo)
	if len(fp) != 3 {
		t.Fatalf("fingerprint length %d, want 2 powers + 1 gap", len(fp))
	}
	if fp[2] != 7.5 {
		t.Fatalf("gap %v, want 7.5", fp[2])
	}
	c.fingerprintGaps = false
	if fp := c.fingerprintVector([]float64{0.3, -0.7}, geo); len(fp) != 2 {
		t.Fatalf("powers-only fingerprint length %d, want 2", len(fp))
	}
}

// TestSeedSharedBeam checks that a zoom's shared element gets the largest beam
// any position needs, not one aperture per position.
func TestSeedSharedBeam(t *testing.T) {
	beam := map[string]map[int]float64{
		"wide": {1: 10, 2: 5},
		"tele": {1: 4, 2: 9},
	}
	got := sharedBeam(beam)
	if got[1] != 10 || got[2] != 9 {
		t.Fatalf("shared beam %v, want {1:10, 2:9}", got)
	}
}

// TestSeedDefaultsConfigWeights pins the score weight a document gets when it
// leaves configs[].weight unset: the DLS averages merits with an implicit
// weight of 1, so the seed score must use the same 1 or every score is 0.
func TestSeedDefaultsConfigWeights(t *testing.T) {
	configs := []optimize.ConfigInput{{ID: "wide"}, {ID: "tele", Weight: 2}}
	seedDefaultConfigWeights(configs)
	if configs[0].Weight != 1 {
		t.Fatalf("unset config weight = %v, want 1", configs[0].Weight)
	}
	if configs[1].Weight != 2 {
		t.Fatalf("declared config weight = %v, want 2", configs[1].Weight)
	}
}
