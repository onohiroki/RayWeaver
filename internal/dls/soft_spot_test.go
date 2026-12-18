package dls

import (
	"math"
	"reflect"
	"testing"

	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/surface"
	"github.com/hiroki/rayweaver/internal/types"
)

func TestSmoothStepMargin(t *testing.T) {
	const w = 0.05
	if got := SmoothStepMargin(-0.01, w); got != 0 {
		t.Errorf("negative margin = %v, want 0", got)
	}
	if got := SmoothStepMargin(0, w); got != 0 {
		t.Errorf("zero margin = %v, want 0", got)
	}
	if got := SmoothStepMargin(w, w); got != 1 {
		t.Errorf("width margin = %v, want 1", got)
	}
	if got := SmoothStepMargin(2*w, w); got != 1 {
		t.Errorf("beyond width = %v, want 1", got)
	}
	if got := SmoothStepMargin(w/2, w); math.Abs(got-0.5) > 1e-12 {
		t.Errorf("midpoint = %v, want 0.5", got)
	}
	// Symmetry and monotonicity.
	prev := -1.0
	for i := 0; i <= 20; i++ {
		m := float64(i) / 20 * w
		s := SmoothStepMargin(m, w)
		if s < prev {
			t.Fatalf("not monotone at i=%d: %v < %v", i, s, prev)
		}
		prev = s
		comp := SmoothStepMargin(w-m, w)
		if math.Abs(s+comp-1) > 1e-12 {
			t.Errorf("symmetry at u=%v: s=%v, complement=%v", m/w, s, comp)
		}
	}
	// One-sided C¹: the derivative vanishes at both endpoints (the right
	// derivative at 0 is 3·h/w², which is O(h) → 0).
	h := 1e-8
	if d := SmoothStepMargin(h, w) / h; math.Abs(d) > 1e-4 {
		t.Errorf("right derivative at 0 = %v, want ~0", d)
	}
	if d := (1 - SmoothStepMargin(w-h, w)) / h; math.Abs(d) > 1e-4 {
		t.Errorf("left derivative at width = %v, want ~0", d)
	}
}

func TestSoftSurvivalAndProgress(t *testing.T) {
	const w = 0.05
	clear := types.SurfaceResult{SurfaceID: 1, HasApertureMargin: true, ApertureMargin: 1.0}
	half := types.SurfaceResult{SurfaceID: 1, HasApertureMargin: true, ApertureMargin: w / 2}
	clear2 := types.SurfaceResult{SurfaceID: 2, HasApertureMargin: true, ApertureMargin: 1.0}
	half2 := types.SurfaceResult{SurfaceID: 2, HasApertureMargin: true, ApertureMargin: w / 2}
	fail1 := types.SurfaceResult{SurfaceID: 1, HasApertureMargin: true, ApertureMargin: -w}
	fail2 := types.SurfaceResult{SurfaceID: 2, HasApertureMargin: true, ApertureMargin: -w}
	object := types.SurfaceResult{SurfaceID: 0}

	cases := []struct {
		name         string
		results      []types.SurfaceResult
		wantSurvival float64
		wantProgress float64
	}{
		{"no surfaces", nil, 1, 1},
		{"object only", []types.SurfaceResult{object}, 1, 1},
		{"all clear", []types.SurfaceResult{object, clear, clear2}, 1, 1},
		{"second half", []types.SurfaceResult{object, clear, half2}, 0.5, (1 + 0.5) / 2},
		{"first fail then clear", []types.SurfaceResult{object, fail1, clear2}, 0, 0},
		{"first clear then fail", []types.SurfaceResult{object, clear, fail2}, 0, 0.5},
		{"two halfs", []types.SurfaceResult{object, half, half2}, 0.25, (0.5 + 0.25) / 2},
		{"combined margins", []types.SurfaceResult{object, {
			SurfaceID:         1,
			HasApertureMargin: true, ApertureMargin: w / 2,
			HasTIRMargin: true, TIRMargin: w / 2,
		}}, 0.25, 0.25},
	}
	for _, tc := range cases {
		gotS, gotP := SoftSurvivalAndProgress(tc.results, w)
		if math.Abs(gotS-tc.wantSurvival) > 1e-12 || math.Abs(gotP-tc.wantProgress) > 1e-12 {
			t.Errorf("%s: got (S=%v, ρ=%v), want (%v, %v)", tc.name, gotS, gotP, tc.wantSurvival, tc.wantProgress)
		}
	}
}

func TestComputeSoftSpotRMS_WeightsProgressAndPenalty(t *testing.T) {
	points := []IPoint{
		{X: -1, Y: 0, OK: true, Area: 1, Intensity: 1, Soft: true, SoftSurvival: 1, SoftProgress: 1},
		{X: 3, Y: 0, OK: true, Area: 1, Intensity: 1, Soft: true, SoftSurvival: 1, SoftProgress: 1},
		// Dead ray far away: survival 0 removes it from the RMS, but its
		// progress 0.5 still contributes to the mean progress.
		{X: 1000, Y: 1000, OK: true, Area: 2, Intensity: 1, Soft: true, SoftSurvival: 0, SoftProgress: 0.5},
	}
	// Surviving weights: 1 at -1 and 1 at 3 → centroid 1, variance 4.
	// Nominal weights: 1+1+2=4; progress mean = (1+1+2*0.5)/4 = 0.75.
	got := ComputeSoftSpotRMS(points, 0.2)
	want := 2.0 + 0.2*(1-0.75)
	if math.Abs(got-want) > 1e-8 {
		t.Errorf("soft spot = %v, want %v", got, want)
	}
	// progressWeight=0 reduces to the soft-weighted RMS.
	if got0 := ComputeSoftSpotRMS(points, 0); math.Abs(got0-2.0) > 1e-8 {
		t.Errorf("zero progress weight = %v, want 2", got0)
	}
	// All-dead grid: R=0 but progress penalty keeps it away from 0.
	dead := []IPoint{
		{X: 1, Y: 2, OK: true, Area: 1, Intensity: 1, Soft: true, SoftSurvival: 0, SoftProgress: 0.5},
		{X: 3, Y: 4, OK: true, Area: 1, Intensity: 1, Soft: true, SoftSurvival: 0, SoftProgress: 0.5},
	}
	if got := ComputeSoftSpotRMS(dead, 0.05); math.Abs(got-0.025) > 1e-12 {
		t.Errorf("all-dead soft spot = %v, want 0.025", got)
	}
	if got := ComputeSoftSpotRMS(dead, 0); got < 1e6 {
		t.Errorf("all-dead with zero progress weight = %v, want degenerate sentinel", got)
	}
	// A single surviving point has zero variance but finite progress penalty.
	one := []IPoint{{X: 2, Y: 3, OK: true, Area: 1, Intensity: 1, Soft: true, SoftSurvival: 1, SoftProgress: 0.4}}
	if got := ComputeSoftSpotRMS(one, 0.1); math.Abs(got-0.06) > 1e-12 {
		t.Errorf("single point = %v, want 0.06", got)
	}
	if got := ComputeSoftSpotRMS(nil, 0.05); got != 1e6 {
		t.Errorf("empty grid = %v, want 1e6", got)
	}
	// Translation invariance of the RMS part.
	shifted := make([]IPoint, 3)
	for i, p := range points {
		p.X += 12
		p.Y -= 5
		shifted[i] = p
	}
	if got := ComputeSoftSpotRMS(shifted, 0); math.Abs(got-2.0) > 1e-8 {
		t.Errorf("translated soft spot = %v, want 2", got)
	}
}

func softGridTestSystem(apertureDiameter float64) (*glass.Catalog, []types.Surface) {
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-BK7", ND: 1.5168, VD: 64.17})
	surfaces := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0.02, Thickness: 5.0, Material: types.Material{Key: "N-BK7"}, Diameter: 20.0},
		{ID: 2, Type: types.Sphere, Curvature: -0.02, Thickness: 46.0, Material: types.Material{}, Diameter: apertureDiameter},
		{ID: 3, Type: types.Sphere, Curvature: 0, Thickness: 0, Material: types.Material{}, Diameter: 100.0},
	}
	surface.Precompute(surfaces)
	return gc, surfaces
}

func TestTraceFieldSoftGridDeterminismAndContinuity(t *testing.T) {
	gc, surfaces := softGridTestSystem(17.5)
	const wl = 0.00058756
	pts1, _ := TraceFieldSoftGrid(gc, surfaces, 1, 0, 0, []float64{0, 1}, wl, 1.0, 32, 0, 1, 0, nil, 0.05)
	pts4, _ := TraceFieldSoftGrid(gc, surfaces, 1, 0, 0, []float64{0, 1}, wl, 1.0, 32, 0, 4, 0, nil, 0.05)
	if len(pts1) == 0 || len(pts1) != len(pts4) {
		t.Fatalf("grid lengths differ: %d vs %d", len(pts1), len(pts4))
	}
	if !reflect.DeepEqual(pts1, pts4) {
		t.Errorf("soft grid is not deterministic across worker counts")
	}
	for _, p := range pts1 {
		if !p.Soft {
			t.Fatal("soft grid returned a point not marked Soft")
		}
		if p.SoftSurvival < 0 || p.SoftSurvival > 1 || p.SoftProgress < 0 || p.SoftProgress > 1 {
			t.Fatalf("out-of-range soft weights: S=%v ρ=%v", p.SoftSurvival, p.SoftProgress)
		}
	}

	// Sweep the downstream aperture diameter through the clipping threshold
	// (about 17.578 mm for the outermost ring) in steps much smaller than the
	// smoothstep width: the soft merit must vary continuously, while the hard
	// spot RMS jumps when the ring is clipped.
	softPrev := math.NaN()
	hardPrev := math.NaN()
	maxSoftJump, maxHardJump := 0.0, 0.0
	for i := 0; i <= 2400; i++ {
		d := 17.0 + float64(i)*0.0005
		g, surfs := softGridTestSystem(d)
		softPts, _ := TraceFieldSoftGrid(g, surfs, 1, 0, 0, []float64{0, 1}, wl, 1.0, 32, 0, 1, 0, nil, 0.05)
		hardPts, _ := TraceFieldGrid(g, surfs, 1, 0, 0, []float64{0, 1}, wl, 1.0, 32, 0, 1, 0, nil)
		softVal := ComputeSoftSpotRMS(softPts, 0.05)
		hardVal := ComputeSpotRMS(hardPts)
		if !math.IsNaN(softPrev) {
			if j := math.Abs(softVal - softPrev); j > maxSoftJump {
				maxSoftJump = j
			}
			if j := math.Abs(hardVal - hardPrev); j > maxHardJump {
				maxHardJump = j
			}
		}
		softPrev, hardPrev = softVal, hardVal
	}
	if maxSoftJump >= 0.05*maxHardJump {
		t.Errorf("soft spot jumped %g vs hard %g; soft must smooth the clip discontinuity", maxSoftJump, maxHardJump)
	}
	if maxSoftJump > 1e-3 {
		t.Errorf("soft spot adjacent jump = %g, want small", maxSoftJump)
	}
}
