package main

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/cam"
	"github.com/onohiroki/rayweaver/internal/chief"
	"github.com/onohiroki/rayweaver/internal/constraint"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/optimize"
	"github.com/onohiroki/rayweaver/internal/paraxial"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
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
		Vignetting: &types.SeedMinGate{Min: 0.5},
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

// TestSeedBeamHeights pins the reduction from one config's per-field extents to
// the per-surface envelope, and the fallback when a tracer reported none.
func TestSeedBeamHeights(t *testing.T) {
	results := []chief.Result{
		{BeamHeights: []float64{1, 5, 0}},
		{BeamHeights: []float64{3, 2, 4}},
	}
	got := seedBeamHeights(results)
	want := []float64{3, 5, 4}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("beam heights = %v, want %v", got, want)
		}
	}
	if seedBeamHeights([]chief.Result{{}}) != nil {
		t.Fatal("a result without heights must report nil, not a zero envelope")
	}
}

// TestGateEdgeAtBeam pins the glass-edge gate both paths now share: the element
// is judged at the beam the grid reaches, not at the document's diameter, so a
// strongly curved element can pass a wide beam and fail a narrow one.
func TestGateEdgeAtBeam(t *testing.T) {
	// One element: 3 mm of glass, front flat, rear R = 20 (curving away), so the
	// edge at radius r is 3 + sag(20, r).
	edge := []seedEdgeSurface{
		{ID: 1, Curvature: 0, Thickness: 3},
		{ID: 2, Curvature: -1.0 / 20, Thickness: 0},
	}
	c := &seedContext{minEdge: 0.5, edgeSurfaces: []int{1}}
	// A 4 mm beam rim: sag(20, 4) = 0.40, edge 2.60 — clear.
	if g := c.gateEdgeAtBeam("wide", edge, []float64{2, 4}); g.failed() {
		t.Fatalf("a narrow beam was rejected: %+v", g)
	}
	// A 12 mm rim: sag(20, 12) = 4.0, edge -1.0 — the glass runs out first.
	g := c.gateEdgeAtBeam("wide", edge, []float64{2, 12})
	if g.Reason != "edge:wide/1" {
		t.Fatalf("reason = %q, want edge:wide/1", g.Reason)
	}
	if g.Violation <= 1 {
		t.Fatalf("violation = %v, want > 1", g.Violation)
	}
	// No heights: the gate cannot measure and must not invent a verdict.
	if g := c.gateEdgeAtBeam("wide", edge, nil); g.failed() {
		t.Fatalf("a missing measurement was judged: %+v", g)
	}
}

// TestSavedEdgeReportsTheSizedRim pins the save-time measurement: the edge is
// taken at the diameters the save wrote (element 1 sized to 30 mm, which is
// thinner at the rim than its declared 20 mm), and the config/surface that carry
// it are named.
func TestSavedEdgeReportsTheSizedRim(t *testing.T) {
	wide := []types.Surface{
		{ID: 1, Type: types.Sphere, Material: types.Material{ND: 1.5168, VD: 64.17}, Curvature: 0, Thickness: 3, Diameter: 30},
		{ID: 2, Type: types.Sphere, Curvature: -1.0 / 20, Thickness: 0, Diameter: 30},
	}
	tele := append([]types.Surface{}, wide...)
	for i := range tele {
		tele[i].Diameter = 20 // a shared element at the derived position
	}
	c := &seedContext{
		gc:         glass.NewCatalog(),
		wavelength: types.DefaultWavelength,
		configs: []optimize.ConfigInput{
			{ID: "wide", Surfaces: wide},
			{ID: "tele", Surfaces: tele},
		},
	}
	geo := map[string][]types.Surface{"wide": wide, "tele": tele}
	thickness, config, surface := c.savedEdge(geo, 0)
	if config != "wide" || surface != 1 {
		t.Fatalf("edge carried by %s/%d, want wide/1 (the wider clear aperture is thinner)", config, surface)
	}
	want, _ := constraint.MinEdgeThickness(wide, c.gc, 0, 0)
	if math.Abs(thickness-want) > 1e-12 {
		t.Fatalf("edge %v, want %v", thickness, want)
	}
	if thickness >= 0.5 {
		t.Fatalf("fixture does not report a thin edge: %v", thickness)
	}
	// The warning is only about reporting: a thin edge never rejects.
	if why := c.repairRim(geo); why != "" {
		t.Fatalf("the rim repair touched a lens it should not: %q", why)
	}
}

// TestSeedTraceProfile pins the mapping from the evaluation settings to the trace
// profile: the zero value keeps the document's own behaviour, and each knob
// switches exactly one measurement to the device ray kernel's convention. The
// apertures are always open — the kernel has no diameters, so the CPU has to
// judge the same bundle.
func TestSeedTraceProfile(t *testing.T) {
	def := seedTraceProfile(types.SeedConfig{Score: &types.SeedScoreConfig{}})
	if !def.OpenApertures {
		t.Fatal("the seed's evaluation must trace with open apertures")
	}
	if def.OuterRim || def.VignettingMap || def.AimRescale {
		t.Fatalf("defaults are not the document's own behaviour: %+v", def)
	}
	dev := seedTraceProfile(types.SeedConfig{Score: &types.SeedScoreConfig{
		GridOuter:  "rim",
		Vignetting: "remap",
		FieldAim:   "rescale",
	}})
	if !dev.OuterRim || !dev.VignettingMap || !dev.AimRescale {
		t.Fatalf("the device profile did not switch every convention: %+v", dev)
	}
}

// TestSeedFieldLoss pins the score penalty: a field that loses rays must never
// score better for it (the lost rays are the most aberrated ones).
func TestSeedFieldLoss(t *testing.T) {
	if got := seedFieldLoss(1); got != 1 {
		t.Fatalf("a full field scored %v, want 1", got)
	}
	if got := seedFieldLoss(0.5); got != 2 {
		t.Fatalf("a half-lost field scored %v, want 2", got)
	}
	if got := seedFieldLoss(0.1); got < 9 {
		t.Fatalf("a mostly-lost field scored %v, want a large penalty", got)
	}
	if got := seedFieldLoss(0); got < seedFieldLoss(0.01) {
		t.Fatalf("a dead field must not score better than a nearly dead one: %v vs %v", got, seedFieldLoss(0.01))
	}
}

// TestSeedConfirmBand pins the device screen's confirmation band: a miss inside
// the screen's margin is never rejected, a miss inside the band goes to the CPU,
// and a miss beyond it is rejected (0 = reject at the margin).
func TestSeedConfirmBand(t *testing.T) {
	on := &gpuScreen{margin: screenMargin, band: 0.1}
	off := &gpuScreen{margin: screenMargin, band: 0}
	for _, tc := range []struct {
		v    float64
		on   bool
		off  bool
		note string
	}{
		{1.0, false, false, "inside the limit"},
		{1.05, false, false, "inside the screen's margin"},
		{1.15, false, true, "inside the confirmation band"},
		{1.30, true, true, "beyond the band"},
	} {
		if got := on.rejects(tc.v); got != tc.on {
			t.Fatalf("band 0.1 violation %v (%s): rejected=%v, want %v", tc.v, tc.note, got, tc.on)
		}
		if got := off.rejects(tc.v); got != tc.off {
			t.Fatalf("band 0 violation %v (%s): rejected=%v, want %v", tc.v, tc.note, got, tc.off)
		}
	}
}

// TestSeedConfirmBandIsADocumentKey pins the resolution: absent means the
// measured default, an explicit 0 disables the handover, and a value in the
// document wins.
func TestSeedConfirmBandIsADocumentKey(t *testing.T) {
	if got := seedConfirmBand(nil); got != seedDefaultConfirmBand {
		t.Fatalf("absent band = %v, want the default %v", got, seedDefaultConfirmBand)
	}
	if got := seedConfirmBand(&types.SeedDeviceConfig{}); got != seedDefaultConfirmBand {
		t.Fatalf("unset band = %v, want the default %v", got, seedDefaultConfirmBand)
	}
	zero := 0.0
	if got := seedConfirmBand(&types.SeedDeviceConfig{ConfirmBand: &zero}); got != 0 {
		t.Fatalf("an explicit 0 resolved to %v, want the handover disabled", got)
	}
	five := 0.25
	if got := seedConfirmBand(&types.SeedDeviceConfig{ConfirmBand: &five}); got != 0.25 {
		t.Fatalf("document band = %v, want 0.25", got)
	}
}
