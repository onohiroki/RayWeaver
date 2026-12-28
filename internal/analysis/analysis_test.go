package analysis

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/types"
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

// TestDistortionAndColorRejectEmptyFieldSets pins the silent-empty-result
// fix: before this, a document whose fields the chief solver could not
// resolve produced `fields: []` / an empty lateral table with no error.
func TestDistortionAndColorRejectEmptyFieldSets(t *testing.T) {
	c := Context{
		ReferenceWavelength: 0.00055,
		Wavelengths:         []types.WavelengthSample{{Value: 0.00055}},
	}
	if _, err := Distortion(c, DistortionOptions{}); err == nil {
		t.Error("Distortion with no fields returned nil error")
	}
	if _, err := Color(c); err == nil {
		t.Error("Color with no fields returned nil error")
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
	for i := 1; i <= R; i++ {
		r := float64(i) / float64(R)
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
