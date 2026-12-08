package main

import (
	"math"
	"testing"

	"github.com/hiroki/rayweaver/internal/cam"
	"github.com/hiroki/rayweaver/internal/constraint"
	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/optimize"
	"github.com/hiroki/rayweaver/internal/paraxial"
	"github.com/hiroki/rayweaver/internal/surface"
	"github.com/hiroki/rayweaver/internal/types"
)

// rimPairSystem is one element pair with a 2 mm vertex gap and a strongly
// curved rear surface, so the clearance at the 20 mm rim is below the vertex gap.
func rimPairSystem() []types.Surface {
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
	surfaces := rimPairSystem()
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
	surfaces := rimPairSystem()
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
	surfaces := rimPairSystem()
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
	surfaces := rimPairSystem()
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

// camPairSystem is a cam-solvable layout with three elements: the airspace after
// surface 2 has a rim below the floor, and two more airspaces give the cam the
// freedom a real zoom position has (one variable cannot hold both the EFL and the
// image plane). Surface 7 is the image plane.
func camPairSystem(t *testing.T) ([]types.Surface, float64) {
	t.Helper()
	surfaces := []types.Surface{
		{ID: 1, Type: types.Sphere, Material: types.Material{ND: 1.5168, VD: 64.17}, Curvature: 1.0 / 20, Thickness: 4, Diameter: 20},
		{ID: 2, Type: types.Sphere, Curvature: 1.0 / 25, Thickness: 1, Diameter: 20},
		{ID: 3, Type: types.Sphere, Material: types.Material{ND: 1.5168, VD: 64.17}, Curvature: 1.0 / 45, Thickness: 4, Diameter: 20},
		{ID: 4, Type: types.Sphere, Curvature: 0, Thickness: 2, Diameter: 20},
		{ID: 5, Type: types.Sphere, Material: types.Material{ND: 1.5168, VD: 64.17}, Curvature: 1.0 / 60, Thickness: 4, Diameter: 20},
		{ID: 6, Type: types.Sphere, Curvature: 0, Thickness: 10, Diameter: 20},
		{ID: 7, Type: types.Sphere, Curvature: 0, Thickness: 0, Diameter: 20},
	}
	// Put the detector on the paraxial focus, so the cam's focus residual starts
	// at zero and only the EFL has to be held when a gap is opened.
	surface.Precompute(surfaces)
	pr := paraxial.Compute(types.System{Surfaces: surfaces}, types.DefaultWavelength, glass.NewCatalog(), 0, nil)
	if pr.FocalLength == 0 || pr.SecondPrincipalFocus <= 0 {
		t.Fatalf("the fixture has no usable first order (efl %v bfl %v)", pr.FocalLength, pr.SecondPrincipalFocus)
	}
	surfaces[5].Thickness = pr.SecondPrincipalFocus
	surface.Precompute(surfaces)
	pr = paraxial.Compute(types.System{Surfaces: surfaces}, types.DefaultWavelength, glass.NewCatalog(), 0, nil)
	return surfaces, pr.FocalLength
}

// repairContext builds the part of the seed context the repair reads: one drawn
// config and one cam target.
func repairContext(surfaces []types.Surface, target float64) *seedContext {
	planeZ := surfaces[len(surfaces)-1].PhysicalZ
	return &seedContext{
		minRim:     0.2,
		wavelength: types.DefaultWavelength,
		gc:         glass.NewCatalog(),
		configs: []optimize.ConfigInput{
			{ID: "wide",
				Fields:   []types.FieldItem{{AngleDeg: 0, Weight: 1}},
				Surfaces: surfaces,
			},
			{ID: "tele",
				Fields:   []types.FieldItem{{AngleDeg: 0, Weight: 1}},
				Surfaces: surfaces,
			},
		},
		wideConfig:  "wide",
		passFirst:   0,
		camTargets:  map[string]float64{"tele": target},
		camOpts:     cam.Options{Surfaces: []int{2, 4, 6}, ImagePlane: 7, ImagePlaneZ: planeZ, MinAirspace: 0.2, MaxAirspace: 100},
		eflTargets:  map[string]float64{"wide": target, "tele": target},
		eflSign:     map[string]float64{"wide": 1, "tele": 1},
		eflTol:      0.01,
		epdTargets:  map[string]float64{},
		bfdByConfig: map[string][2]float64{},
	}
}

// TestRepairRimLeavesTheDrawnConfigAlone pins the repair's boundary: the drawn
// position's gaps are the sampled design, so its rim failure is reported (and the
// gate rejects the seed) instead of being opened.
func TestRepairRimLeavesTheDrawnConfigAlone(t *testing.T) {
	surfaces, target := camPairSystem(t)
	c := repairContext(surfaces, target)
	geo := map[string][]types.Surface{
		"wide": append([]types.Surface{}, surfaces...),
		"tele": append([]types.Surface{}, surfaces...),
	}
	before := geo["wide"][1].Thickness
	reason := c.repairRim(geo)
	if reason != "rim:wide/2" && reason != "rim:tele/2" {
		t.Fatalf("reason = %q, want a rim key", reason)
	}
	if geo["wide"][1].Thickness != before {
		t.Fatalf("the drawn config's gap moved: %v -> %v", before, geo["wide"][1].Thickness)
	}
}

// TestRepairRimOpensACamGap pins the repair: the derived position's gap is opened
// until the rim clears the floor, and the position still meets its EFL target.
func TestRepairRimOpensACamGap(t *testing.T) {
	surfaces, target := camPairSystem(t)
	c := repairContext(surfaces, target)
	// Both configs need to clear for the repair to report success, and the drawn
	// one is not repaired; give the drawn config clearance by widening its
	// diameters down (a wider rim lowers the clearance, so narrow it).
	wide := append([]types.Surface{}, surfaces...)
	for i := range wide {
		wide[i].Diameter = 10
	}
	geo := map[string][]types.Surface{"wide": wide, "tele": append([]types.Surface{}, surfaces...)}
	before := geo["tele"][1].Thickness
	if reason := c.repairRim(geo); reason != "" {
		t.Fatalf("repair reported %q", reason)
	}
	if geo["tele"][1].Thickness <= before {
		t.Fatalf("the cam gap was not opened: %v -> %v", before, geo["tele"][1].Thickness)
	}
	rim, at := constraint.MinRimGap(geo["tele"], nil)
	if rim < c.minRim {
		t.Fatalf("tele rim %v at %d is below the %v floor", rim, at, c.minRim)
	}
	pr := paraxial.Compute(types.System{Surfaces: geo["tele"]}, types.DefaultWavelength, glass.NewCatalog(), 0, nil)
	if math.Abs(pr.FocalLength-target) > 1e-3*math.Abs(target) {
		t.Fatalf("tele EFL %v moved off the %v target", pr.FocalLength, target)
	}
}

// TestRepairRimKeepsGeometryWhenTheSolveFails pins that an unreachable EFL target
// leaves the geometry byte-identical: a half-applied repair would save a lens
// whose focal length was never re-solved.
func TestRepairRimKeepsGeometryWhenTheSolveFails(t *testing.T) {
	surfaces, _ := camPairSystem(t)
	c := repairContext(surfaces, 1e6) // unreachable inside the airspace bounds
	wide := append([]types.Surface{}, surfaces...)
	for i := range wide {
		wide[i].Diameter = 10
	}
	geo := map[string][]types.Surface{"wide": wide, "tele": append([]types.Surface{}, surfaces...)}
	c.repairRim(geo)
	for i := range surfaces {
		if geo["tele"][i].Thickness != surfaces[i].Thickness {
			t.Fatalf("tele surface %d thickness %v, want the unchanged %v",
				surfaces[i].ID, geo["tele"][i].Thickness, surfaces[i].Thickness)
		}
	}
}
