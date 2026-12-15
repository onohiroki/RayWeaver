package paraxial

import (
	"math"
	"testing"
)

func TestChiefImageHeightSlopeStopCenter(t *testing.T) {
	sys, gc := singletSystem()
	surfaces := sys.Surfaces
	nIndex := resolveIndices(surfaces, 0.00058756, gc)

	// Stop at the first surface: the chief ray starts at height 0 there with
	// unit object slope; its image-plane height is the returned slope.
	for _, tc := range []struct {
		stopID  int
		stopIdx int
	}{{1, 0}, {2, 1}} {
		got, ok := ChiefImageHeightSlope(surfaces, tc.stopID, 0.00058756, gc)
		if !ok {
			t.Fatalf("stop %d: not ok", tc.stopID)
		}
		// Independently construct the ray through the stop centre by linearity.
		vA, _ := traceForward(surfaces, nIndex, 1, 0)
		vB, _ := traceForward(surfaces, nIndex, 0, 1)
		a, b := vA[tc.stopIdx].Y, vB[tc.stopIdx].Y
		v, _ := traceForward(surfaces, nIndex, -b/a, 1)
		// Confirm the ray really crosses the stop centre.
		atStop := v[tc.stopIdx].Y
		if math.Abs(atStop) > 1e-12 {
			t.Errorf("stop %d: ray height at stop = %v, want 0", tc.stopID, atStop)
		}
		want := v[len(v)-1].Y
		if math.Abs(got-want) > 1e-12 {
			t.Errorf("stop %d: slope height = %v, want %v", tc.stopID, got, want)
		}
	}
	if _, ok := ChiefImageHeightSlope(surfaces, 99, 0.00058756, gc); ok {
		t.Error("unknown stop surface returned ok")
	}
}
