package analysis

import (
	"math"
	"testing"
)

func TestKindRegistry(t *testing.T) {
	names := KindNames()
	if len(names) != len(Kinds) || len(names) == 0 {
		t.Fatalf("kind names = %v", names)
	}
	for _, k := range Kinds {
		if !IsKind(k.Name) {
			t.Errorf("IsKind(%q) = false", k.Name)
		}
	}
	if IsKind("bogus") {
		t.Error("IsKind accepted an unknown kind")
	}
}

func TestParseAspect(t *testing.T) {
	cases := []struct {
		s    string
		w, h float64
		ok   bool
	}{
		{"", 3, 2, true},
		{"3:2", 3, 2, true},
		{"16:9", 16, 9, true},
		{"1/1", 1, 1, true},
		{"bad", 0, 0, false},
		{"0:2", 0, 0, false},
	}
	for _, c := range cases {
		w, h, ok := parseAspect(c.s)
		if ok != c.ok || (ok && (w != c.w || h != c.h)) {
			t.Errorf("parseAspect(%q) = %v,%v,%v; want %v,%v,%v", c.s, w, h, ok, c.w, c.h, c.ok)
		}
	}
}

func TestEEAreaWeightsSumToTotal(t *testing.T) {
	const R, S = 8, 32
	total := eeTotalWeight(R, S)
	sum := eeAreaWeight(0, R, S)
	for i := 0; i < R; i++ {
		r := float64(i+1) / float64(R+1)
		sum += float64(S) * eeAreaWeight(r, R, S)
	}
	if math.Abs(sum-total) > 1e-9 {
		t.Fatalf("weights sum %g, want %g", sum, total)
	}
	if math.Abs(total-math.Pi) > 1e-9 {
		t.Fatalf("total pupil area %g, want pi", total)
	}
}

func TestEEQuantileUniformDisk(t *testing.T) {
	// A uniform disk sampled at radii r has EE(r) = r^2. Check that the
	// weighted quantile of a dense radial sample lands on the analytic radius.
	var pts []eeSample
	const n = 1000
	for i := 0; i < n; i++ {
		r := (float64(i) + 0.5) / float64(n)
		pts = append(pts, eeSample{x: r, r: r, w: 2 * r})
	}
	for _, q := range []float64{0.5, 0.8, 0.9} {
		got := eeQuantile(pts, func() []float64 {
			ws := make([]float64, n)
			for i := range ws {
				ws[i] = pts[i].w
			}
			return ws
		}(), q)
		want := math.Sqrt(q)
		if math.Abs(got-want) > 2e-3 {
			t.Errorf("EE%.0f radius = %g, want %g", q*100, got, want)
		}
	}
}
