package dls

import (
	"math"
	"testing"
)

func cumulantPoints() []IPoint {
	return []IPoint{
		{X: -0.10, Y: -0.02, OK: true, Area: 1, Intensity: 1},
		{X: 0.10, Y: 0.02, OK: true, Area: 1, Intensity: 2},
		{X: 0.30, Y: -0.05, OK: true, Area: 2, Intensity: 1},
	}
}

func TestComputeCumulantMTF_Invalid(t *testing.T) {
	for _, tc := range []struct {
		name   string
		points []IPoint
		freq   float64
	}{
		{"nil", nil, 50},
		{"empty", []IPoint{}, 50},
		{"all failed", []IPoint{{X: 1, Y: 1, OK: false, Area: 1, Intensity: 1}}, 50},
		{"zero weights", []IPoint{{X: 1, Y: 1, OK: true, Area: 0, Intensity: 0}}, 50},
		{"no area", []IPoint{{X: 1, Y: 1, OK: true, Area: 0, Intensity: 1}}, 50},
		{"no intensity", []IPoint{{X: 1, Y: 1, OK: true, Area: 1, Intensity: 0}}, 50},
		{"zero frequency", []IPoint{{X: 1, Y: 1, OK: true, Area: 1, Intensity: 1}}, 0},
		{"negative frequency", []IPoint{{X: 1, Y: 1, OK: true, Area: 1, Intensity: 1}}, -1},
	} {
		if _, _, ok := ComputeCumulantMTF(tc.points, tc.freq); ok {
			t.Errorf("%s: ok = true, want false", tc.name)
		}
	}
}

func TestComputeCumulantMTF_SinglePointIsPerfect(t *testing.T) {
	pts := []IPoint{{X: 0.12, Y: -0.34, OK: true, Area: 2, Intensity: 0.5}}
	sag, tan, ok := ComputeCumulantMTF(pts, 50)
	if !ok || sag != 0 || tan != 0 {
		t.Errorf("single point: got (%v, %v, %v), want (0, 0, true)", sag, tan, ok)
	}
}

func TestComputeCumulantMTF_DirectionalVarianceAndWeights(t *testing.T) {
	const freq = 20.0
	pts := cumulantPoints()

	var total, sumX, sumY float64
	for _, p := range pts {
		w := p.Area * p.Intensity
		total += w
		sumX += w * p.X
		sumY += w * p.Y
	}
	mx, my := sumX/total, sumY/total
	var vx, vy float64
	for _, p := range pts {
		w := p.Area * p.Intensity
		vx += w * (p.X - mx) * (p.X - mx)
		vy += w * (p.Y - my) * (p.Y - my)
	}
	vx /= total
	vy /= total
	a := 2 * math.Pi * math.Pi * freq * freq
	wantSag, wantTan := a*vx, a*vy

	sag, tan, ok := ComputeCumulantMTF(pts, freq)
	if !ok {
		t.Fatal("ok = false")
	}
	if math.Abs(sag-wantSag) > 1e-12 || math.Abs(tan-wantTan) > 1e-12 {
		t.Errorf("got (%v, %v), want weighted (%v, %v)", sag, tan, wantSag, wantTan)
	}
	if math.Abs(sag-tan) < 1e-12 {
		t.Error("non-circular spot must give different sagittal and tangential losses")
	}

	// Translation must not change the directional variances (centroid removed).
	shifted := make([]IPoint, len(pts))
	for i, p := range pts {
		p.X += 3.5
		p.Y -= 1.25
		shifted[i] = p
	}
	sag2, tan2, ok := ComputeCumulantMTF(shifted, freq)
	if !ok || math.Abs(sag2-sag) > 1e-12 || math.Abs(tan2-tan) > 1e-12 {
		t.Errorf("translation changed losses: (%v, %v) vs (%v, %v)", sag2, tan2, sag, tan)
	}
}

func TestComputeCumulantMTF_DropsFailedAndZeroWeightRays(t *testing.T) {
	pts := cumulantPoints()
	baseSag, baseTan, ok := ComputeCumulantMTF(pts, 30)
	if !ok {
		t.Fatal("base ok = false")
	}
	withBad := append([]IPoint(nil), pts...)
	withBad = append(withBad,
		IPoint{X: 100, Y: -100, OK: false, Area: 1, Intensity: 1},
		IPoint{X: -100, Y: 100, OK: true, Area: 0, Intensity: 1},
		IPoint{X: 100, Y: 100, OK: true, Area: 1, Intensity: 0},
	)
	sag, tan, ok := ComputeCumulantMTF(withBad, 30)
	if !ok || sag != baseSag || tan != baseTan {
		t.Errorf("failed/zero-weight rays leaked into result: (%v, %v) vs (%v, %v)", sag, tan, baseSag, baseTan)
	}
}

// TestComputeCumulantMTF_SmallPhaseMatchesExactMTF pins the approximation to
// the direct complex sum: as ν→0, (1 − MTF)/(2π²ν²σ²) → 1.
func TestComputeCumulantMTF_SmallPhaseMatchesExactMTF(t *testing.T) {
	pts := cumulantPoints()
	for _, freq := range []float64{0.1, 0.01, 0.001} {
		sagLoss, _, ok := ComputeCumulantMTF(pts, freq)
		if !ok || sagLoss <= 0 {
			t.Fatalf("freq %v: ok=%v loss=%v", freq, ok, sagLoss)
		}
		exact, _ := ComputeGeometricMTF(pts, freq)
		if exact >= 1 || exact <= 0 {
			t.Fatalf("freq %v: exact MTF = %v, want in (0,1)", freq, exact)
		}
		surrogate := math.Exp(-sagLoss)
		if math.Abs(surrogate-exact) > 2*sagLoss*sagLoss {
			// Both have the same quadratic expansion; the gap starts at O(ν⁴).
			t.Errorf("freq %v: surrogate %v vs exact %v (loss %v)", freq, surrogate, exact, sagLoss)
		}
		ratio := (1 - exact) / sagLoss
		if math.Abs(ratio-1) > 0.01 {
			t.Errorf("freq %v: (1-exact)/L = %v, want ~1", freq, ratio)
		}
	}
}

// TestComputeCumulantMTF_LargeAberrationGrows ensures the smooth loss does not
// saturate or underflow as aberrations grow: scaling the spot by k scales L by k².
func TestComputeCumulantMTF_LargeAberrationGrows(t *testing.T) {
	base := cumulantPoints()
	baseSag, _, ok := ComputeCumulantMTF(base, 50)
	if !ok || baseSag <= 0 {
		t.Fatalf("base loss = %v ok=%v", baseSag, ok)
	}
	for _, k := range []float64{10, 30, 100} {
		scaled := make([]IPoint, len(base))
		for i, p := range base {
			p.X *= k
			p.Y *= k
			scaled[i] = p
		}
		sag, _, ok := ComputeCumulantMTF(scaled, 50)
		if !ok || math.IsNaN(sag) || math.IsInf(sag, 0) {
			t.Fatalf("scale %v: invalid loss %v (ok=%v)", k, sag, ok)
		}
		want := baseSag * k * k
		if math.Abs(sag-want)/want > 1e-12 {
			t.Errorf("scale %v: loss = %v, want %v (must grow quadratically, not saturate)", k, sag, want)
		}
	}
}
