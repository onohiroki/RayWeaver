package optimize

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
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

// TestGuardTermsUsePhysicalReferenceAperture checks the ray-survival merit
// guards (soft_spot_rms, field_alive, pupil_fill): unlike the smooth spot
// merit, they must see the physical reference-surface clip. Their values match
// the fully physical optimizer and differ from the uncapped image surface.
func TestGuardTermsUsePhysicalReferenceAperture(t *testing.T) {
	terms := []MeritTerm{
		{Kind: MeritSoftSpotRMS, FieldAngle: 20, FieldIndex: 1, FieldWeight: 1, Wavelength: 0.00058756, WavWeight: 1, Weight: 1},
		{Kind: MeritFieldAlive, FieldAngle: 20, FieldIndex: 1, FieldWeight: 1, Wavelength: 0.00058756, WavWeight: 1, Weight: 1, Target: 1},
		{Kind: MeritPupilFill, FieldAngle: 20, FieldIndex: 1, FieldWeight: 1, Wavelength: 0.00058756, WavWeight: 1, Weight: 1},
	}
	clipped := NewOptimizer(apertureExemptionConfig(apertureExemptionSurfaces(5, 0), 3, terms, nil))
	open := NewOptimizer(apertureExemptionConfig(apertureExemptionSurfaces(0, 0), 3, terms, nil))
	physical := NewOptimizer(apertureExemptionConfig(apertureExemptionSurfaces(5, 0), 3, terms, nil))
	physical.SetAllowSurfaceCrossing(false)
	physical.SetExemptReferenceAperture(false)
	x := clipped.InitialState()
	got := clipped.EvaluateMerit(x)
	wantPhysical := physical.EvaluateMerit(x)
	if math.Abs(got-wantPhysical) > 1e-12*math.Max(1, math.Abs(wantPhysical)) {
		t.Errorf("guard merit with image aperture = %v, want physical %v", got, wantPhysical)
	}
	openMerit := open.EvaluateMerit(x)
	if math.Abs(got-openMerit) < 1e-9*math.Max(1, openMerit) {
		t.Errorf("guard merit %v matches the uncapped image surface; the physical clip was not seen", got)
	}
	// The post-solve report agrees with the search guard.
	bd := clipped.MeritBreakdown(x)
	if got := bd["objective_total"]; math.Abs(got-wantPhysical) > 1e-12*math.Max(1, wantPhysical) {
		t.Errorf("guard merit breakdown = %v, want physical %v", got, wantPhysical)
	}
}

// TestSearchConstraintsUsePhysicalReferenceAperture pins the constraint
// contract: search constraints, final reports and escape feasibility all use
// the physical trace, so a reference-surface clip cannot look satisfied during
// search and fail validation later.
func TestSearchConstraintsUsePhysicalReferenceAperture(t *testing.T) {
	cons := []types.ConstraintOperand{
		{ID: "vig", Kind: types.ConstraintEquality, Measure: types.MeasureVignettingFactor, Field: 1, Target: 1.0, Weight: 1, Active: true},
		{ID: "chief", Kind: types.ConstraintInequalityLower, Measure: types.MeasureChiefRayMargin, Field: 1, Lower: 0, Weight: 1, Active: true},
	}
	clipped := NewOptimizer(apertureExemptionConfig(apertureExemptionSurfaces(5, 0), 3, nil, cons))
	open := NewOptimizer(apertureExemptionConfig(apertureExemptionSurfaces(0, 0), 3, nil, cons))
	x := clipped.InitialState()
	searchC := clipped.ComputeConstraints(x)
	openC := open.ComputeConstraints(x)
	if len(searchC) != len(cons) || len(openC) != len(cons) {
		t.Fatalf("constraint lengths = %d/%d, want %d", len(searchC), len(openC), len(cons))
	}
	physical := clipped.FinalConstraintMeasurements(x)
	openPhysical := open.FinalConstraintMeasurements(x)
	if len(physical) != len(cons) || len(openPhysical) != len(cons) {
		t.Fatalf("measurement lengths = %d/%d, want %d", len(physical), len(openPhysical), len(cons))
	}
	for i := range cons {
		if math.Abs(searchC[i]-physical[i].Residual) > 1e-9*math.Max(1, math.Abs(physical[i].Residual)) {
			t.Errorf("search constraint %d residual = %v, want physical %v", i, searchC[i], physical[i].Residual)
		}
		if math.Abs(searchC[i]-openC[i]) < 1e-9*math.Max(1, math.Abs(openC[i])) {
			t.Errorf("search constraint %d residual %v matches the uncapped image surface", i, searchC[i])
		}
	}
	if !(physical[0].Value < openPhysical[0].Value) {
		t.Errorf("physical vignetting_factor = %v, want below unclipped %v", physical[0].Value, openPhysical[0].Value)
	}
	if !(physical[1].Value < openPhysical[1].Value) {
		t.Errorf("physical chief_ray_margin = %v, want below unclipped %v", physical[1].Value, openPhysical[1].Value)
	}
	if vs := clipped.FeasibilityConstraintViolations(x); len(vs) != len(cons) {
		t.Errorf("FeasibilityConstraintViolations = %+v, want %d entries", vs, len(cons))
	}
	// The constraint-facing throughput is the same number FieldThroughputs
	// reports for the field.
	ft := clipped.FieldThroughputs(x, 0)
	if len(ft) != 2 || math.Abs(physical[0].Value-ft[1].Ratio) > 1e-9 {
		t.Errorf("vignetting_factor = %v, FieldThroughputs = %+v", physical[0].Value, ft)
	}
}

// TestMinThroughputConstraintUsesPhysicalReferenceAperture checks the
// generated min_throughput constraint against the physical FieldThroughputs
// definition and the escape feasibility gate.
func TestMinThroughputConstraintUsesPhysicalReferenceAperture(t *testing.T) {
	cfg := apertureExemptionConfig(apertureExemptionSurfaces(5, 0), 3, nil, nil)
	cfg.MinThroughputRatio = 0.9
	cfg.MinThroughputWeight = 100
	opt := NewOptimizer(cfg)
	x := opt.InitialState()
	vals := opt.ComputeConstraints(x)
	ft := opt.FieldThroughputs(x, 0)
	if len(vals) != 2 || len(ft) != 2 {
		t.Fatalf("constraints/throughputs lengths = %d/%d, want 2", len(vals), len(ft))
	}
	for i := range vals {
		want := math.Sqrt(100) * math.Max(0, 0.9-ft[i].Ratio)
		if math.Abs(vals[i]-want) > 1e-9 {
			t.Errorf("min_throughput constraint %d = %v, want %v (throughput %v)", i, vals[i], want, ft[i].Ratio)
		}
	}
	meas := opt.FinalConstraintMeasurements(x)
	for _, m := range meas {
		if m.ID == "min_throughput:config1:1" && math.Abs(m.Value-ft[1].Ratio) > 1e-9 {
			t.Errorf("reported min_throughput field 1 = %v, want throughput %v", m.Value, ft[1].Ratio)
		}
	}
	if vs := opt.FeasibilityConstraintViolations(x); len(vs) == 0 {
		t.Fatal("reference aperture clip was accepted by FeasibilityConstraintViolations")
	}
}

// TestImageHeightTargetMarginUsesPhysicalReferenceAperture checks the split
// between the smooth height residual (search options) and the survival margin
// (physical options): the term's margin agrees with ImageHeightTargetDiagnostics.
func TestImageHeightTargetMarginUsesPhysicalReferenceAperture(t *testing.T) {
	terms := []MeritTerm{{
		Kind: MeritImageHeightTarget, FieldAngle: 20, FieldIndex: 1, FieldWeight: 1,
		Wavelength: 0.00058756, WavWeight: 1, Weight: 1,
	}}
	opt := NewOptimizer(apertureExemptionConfig(apertureExemptionSurfaces(5, 0), 3, terms, nil))
	x := opt.InitialState()
	rows := opt.ImageHeightTargetDiagnostics(x)
	if len(rows) != 1 {
		t.Fatalf("ImageHeightTargetDiagnostics = %+v, want one row", rows)
	}
	row := rows[0]
	if row.Reached || row.MinMargin >= 0 {
		t.Fatalf("clipped image target reported reached=%v margin=%v, want physical clip", row.Reached, row.MinMargin)
	}
	ccfg := opt.primaryConfig()
	got := opt.evaluateKindTerm(ccfg, &ccfg.meritTerms[0], opt.configs[0].surfaces, opt.gc, nil, appliedPupil{})
	want := math.Hypot(row.ImageHeightMM-row.TargetMM, math.Max(0, -row.MinMargin))
	if math.Abs(got-want) > 1e-6*math.Max(1, want) {
		t.Errorf("image_height_target value = %v, want physical margin-adjusted %v", got, want)
	}
}

// TestRecoverySeesReferenceApertureClip checks the outermost-field recovery
// uses the physical trace: a reference-surface clip is a lost field, not a
// passed one.
func TestRecoverySeesReferenceApertureClip(t *testing.T) {
	opt := NewOptimizer(apertureExemptionConfig(apertureExemptionSurfaces(5, 0), 3, spot20Term(), nil))
	opt.SetMaxFieldRecovery(&types.MaxFieldRecoveryConfig{})
	x := opt.InitialState()
	if opt.maxFieldPasses(x) {
		t.Fatal("recovery considered a physically clipped reference surface as passing")
	}
	if _, feasible, valid := opt.softMarginScore(x); !valid || feasible {
		t.Errorf("softMarginScore feasible=%v valid=%v, want a visible physical clip", feasible, valid)
	}
	opt.RepairFeasibility(x)
	if opt.recoveryAttempts == 0 {
		t.Error("RepairFeasibility did not attempt recovery for the clipped reference surface")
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
