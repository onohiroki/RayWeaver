package optimize

import (
	"math"
	"testing"

	"github.com/hiroki/rayweaver/internal/dls"
	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/surface"
	"github.com/hiroki/rayweaver/internal/types"
)

// apertureExemptionSurfaces is a stopped 30 mm singlet whose image surface is
// deliberately smaller than the off-axis beam so the physical trace clips at
// the image plane. imageDiameter stays on Diameter; a zero value leaves the
// surface uncapped. When maxCap is non-zero the image surface is fit-managed
// (no Diameter, only MaxDiameter) instead.
func apertureExemptionSurfaces(imageDiameter, maxCap float64) []types.Surface {
	s := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0.02, Thickness: 5.0, Material: types.Material{Key: "N-BK7"}, Diameter: 30.0, Role: "stop"},
		{ID: 2, Type: types.Sphere, Curvature: -0.02, Thickness: 100.0, Material: types.Material{}, Diameter: 30.0},
		{ID: 3, Type: types.Sphere, Curvature: 0, Thickness: 0, Material: types.Material{}, Diameter: imageDiameter, MaxDiameter: maxCap},
	}
	surface.Precompute(s)
	return s
}

func apertureExemptionConfig(surfs []types.Surface, refSurface int, terms []MeritTerm, constraints []types.ConstraintOperand) Config {
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-BK7", ND: 1.5168, VD: 64.17})
	return Config{
		Surfaces:     surfs,
		Variables:    []Variable{},
		Fields:       []types.FieldItem{{ID: 0, AngleDeg: 0, Weight: 1}, {ID: 1, AngleDeg: 20, Weight: 1}},
		MeritTerms:   terms,
		Constraints:  constraints,
		GlassCatalog: gc,
		StopSurface:  1,
		RefSurface:   refSurface,
		NumRays:      64,
		GridMargin:   1.0,
	}
}

func spot20Term() []MeritTerm {
	return []MeritTerm{{
		Kind: MeritSpotRMS, FieldAngle: 20, FieldIndex: 1, FieldWeight: 1,
		Wavelength: 0.00058756, WavWeight: 1, Weight: 1,
	}}
}

// TestSearchIgnoresReferenceAperture pins the search-only aperture exemption:
// an explicit diameter or fit max_diameter on the reference/image surface must
// not clip optimisation merit traces, whether the reference surface is declared
// or falls back to the last/image surface. Post-solve reports stay physical.
func TestSearchIgnoresReferenceAperture(t *testing.T) {
	for _, tc := range []struct {
		name       string
		refSurface int
		diameter   float64
		maxCap     float64
	}{
		{"declared_ref_diameter", 3, 5, 0},
		{"fallback_last_diameter", 0, 5, 0},
		{"declared_ref_max_diameter", 3, 0, 5},
		{"fallback_last_max_diameter", 0, 0, 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clipped := NewOptimizer(apertureExemptionConfig(apertureExemptionSurfaces(tc.diameter, tc.maxCap), tc.refSurface, spot20Term(), nil))
			open := NewOptimizer(apertureExemptionConfig(apertureExemptionSurfaces(0, 0), tc.refSurface, spot20Term(), nil))
			x := clipped.InitialState()
			if got, want := clipped.EvaluateMerit(x), open.EvaluateMerit(x); math.Abs(got-want) > 1e-12*math.Max(1, math.Abs(want)) {
				t.Errorf("search merit with image aperture = %v, want unclipped %v", got, want)
			}

			// Turning the exemption off independently of crossing restores the
			// physical search trace, and the report paths always clip.
			physical := NewOptimizer(apertureExemptionConfig(apertureExemptionSurfaces(tc.diameter, tc.maxCap), tc.refSurface, spot20Term(), nil))
			physical.SetAllowSurfaceCrossing(false)
			physical.SetExemptReferenceAperture(false)
			physicalMerit := physical.EvaluateMerit(x)
			if math.Abs(clipped.EvaluateMerit(x)-physicalMerit) < 1e-9*math.Max(1, physicalMerit) {
				t.Errorf("search and physical merits are both %v; the image aperture was not exempted", physicalMerit)
			}
			bd := clipped.MeritBreakdown(x)
			if got := bd["objective_total"]; math.Abs(got-physicalMerit) > 1e-12*math.Max(1, physicalMerit) {
				t.Errorf("MeritBreakdown objective_total = %v, want physical %v", got, physicalMerit)
			}
			ft := clipped.FieldThroughputs(x, 0)
			if len(ft) != 2 {
				t.Fatalf("FieldThroughputs returned %d rows, want 2", len(ft))
			}
			openFT := open.FieldThroughputs(x, 0)
			if ft[1].Ratio >= openFT[1].Ratio {
				t.Errorf("physical throughput %.3f is not below unclipped %.3f; image surface did not clip", ft[1].Ratio, openFT[1].Ratio)
			}
		})
	}
}

// TestSearchSoftAndPrescribedTermsIgnoreReferenceAperture checks the other
// CPU grid paths that consume TraceOptions: the soft continuation grid and the
// prescribed-pupil field_alive / pupil_fill terms.
func TestSearchSoftAndPrescribedTermsIgnoreReferenceAperture(t *testing.T) {
	terms := []MeritTerm{
		{Kind: MeritSoftSpotRMS, FieldAngle: 20, FieldIndex: 1, FieldWeight: 1, Wavelength: 0.00058756, WavWeight: 1, Weight: 1},
		{Kind: MeritFieldAlive, FieldAngle: 20, FieldIndex: 1, FieldWeight: 1, Wavelength: 0.00058756, WavWeight: 1, Weight: 1, Target: 1},
		{Kind: MeritPupilFill, FieldAngle: 20, FieldIndex: 1, FieldWeight: 1, Wavelength: 0.00058756, WavWeight: 1, Weight: 1},
	}
	clipped := NewOptimizer(apertureExemptionConfig(apertureExemptionSurfaces(5, 0), 3, terms, nil))
	open := NewOptimizer(apertureExemptionConfig(apertureExemptionSurfaces(0, 0), 3, terms, nil))
	x := clipped.InitialState()
	if got, want := clipped.EvaluateMerit(x), open.EvaluateMerit(x); math.Abs(got-want) > 1e-12*math.Max(1, math.Abs(want)) {
		t.Errorf("search soft/prescribed merit with image aperture = %v, want unclipped %v", got, want)
	}
	// The physical report must still see the image aperture clip.
	physical := NewOptimizer(apertureExemptionConfig(apertureExemptionSurfaces(5, 0), 3, terms, nil))
	physical.SetAllowSurfaceCrossing(false)
	physical.SetExemptReferenceAperture(false)
	physicalMerit := physical.EvaluateMerit(x)
	bd := clipped.MeritBreakdown(x)
	if got := bd["objective_total"]; math.Abs(got-physicalMerit) > 1e-12*math.Max(1, physicalMerit) {
		t.Errorf("soft/prescribed merit breakdown = %v, want physical %v", got, physicalMerit)
	}
	if math.Abs(clipped.EvaluateMerit(x)-physicalMerit) < 1e-9*math.Max(1, physicalMerit) {
		t.Errorf("search and physical merits are both %v; image aperture not exempted", physicalMerit)
	}
}

// TestSearchConstraintsIgnoreReferenceAperture checks the search constraint
// path: a vignetting_factor constraint measures the search-trace survival, while
// the post-solve FinalConstraintMeasurements rows remain physical.
func TestSearchConstraintsIgnoreReferenceAperture(t *testing.T) {
	cons := []types.ConstraintOperand{{
		ID: "vig", Kind: types.ConstraintEquality, Measure: types.MeasureVignettingFactor,
		Field: 1, Target: 1.0, Weight: 1, Active: true,
	}}
	clipped := NewOptimizer(apertureExemptionConfig(apertureExemptionSurfaces(5, 0), 3, nil, cons))
	open := NewOptimizer(apertureExemptionConfig(apertureExemptionSurfaces(0, 0), 3, nil, cons))
	x := clipped.InitialState()
	searchC := clipped.ComputeConstraints(x)
	openC := open.ComputeConstraints(x)
	if len(searchC) != 1 || len(openC) != 1 {
		t.Fatalf("constraint lengths = %d/%d, want 1/1", len(searchC), len(openC))
	}
	if math.Abs(searchC[0]-openC[0]) > 1e-12 {
		t.Errorf("search constraint residual with image aperture = %v, want unclipped %v", searchC[0], openC[0])
	}
	physical := clipped.FinalConstraintMeasurements(x)
	openPhysical := open.FinalConstraintMeasurements(x)
	if len(physical) != 1 || len(openPhysical) != 1 {
		t.Fatalf("measurement lengths = %d/%d, want 1/1", len(physical), len(openPhysical))
	}
	if !(physical[0].Value < openPhysical[0].Value) {
		t.Errorf("physical vignetting_factor = %v, want below unclipped %v", physical[0].Value, openPhysical[0].Value)
	}
	if math.Abs(searchC[0]) > 1e-6 && math.Abs(searchC[0]-physical[0].Residual) <= 1e-6 {
		t.Errorf("search constraint residual %v matches physical %v; exemption was not applied", searchC[0], physical[0].Residual)
	}
}

// TestSearchLaunchRadiusIgnoresReferenceAperture checks the stop-free grid
// launch radius: a tiny image-surface diameter must not shrink the search
// launch radius, while the physical calculation still sees it.
func TestSearchLaunchRadiusIgnoresReferenceAperture(t *testing.T) {
	clipped := apertureExemptionSurfaces(5, 0)
	open := apertureExemptionSurfaces(0, 0)
	cfgClipped := apertureExemptionConfig(clipped, 0, nil, nil)
	cfgClipped.StopSurface = 0
	cfgOpen := apertureExemptionConfig(open, 0, nil, nil)
	cfgOpen.StopSurface = 0
	o := NewOptimizer(cfgClipped)
	o2 := NewOptimizer(cfgOpen)
	searchClipped := o.searchTraceOptionsFor(&o.configs[0], clipped)
	searchOpen := o2.searchTraceOptionsFor(&o2.configs[0], open)
	rc := dls.ApertureRadiusForGrid(clipped, 0, testWavelength, o.gc, 1.0, 0, searchClipped)
	ro := dls.ApertureRadiusForGrid(open, 0, testWavelength, o2.gc, 1.0, 0, searchOpen)
	if math.Abs(rc-ro) > 1e-12 {
		t.Errorf("search launch radius with image aperture = %v, want unclipped %v", rc, ro)
	}
	rpClipped := dls.ApertureRadiusForGrid(clipped, 0, testWavelength, o.gc, 1.0, 0)
	rpOpen := dls.ApertureRadiusForGrid(open, 0, testWavelength, o2.gc, 1.0, 0)
	if !(rpClipped < rpOpen) {
		t.Errorf("physical launch radius with image aperture = %v, want below unclipped %v", rpClipped, rpOpen)
	}
}
