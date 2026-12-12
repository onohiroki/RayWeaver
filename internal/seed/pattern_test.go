package seed

import "testing"

// TestPatternWithStop pins the family key: the element-power signs with an S at
// the stop's gap, which is what separates two otherwise identical prescriptions
// whose iris sits in a different place.
func TestPatternWithStop(t *testing.T) {
	powers := []float64{0.02, -0.01, 0.03}
	cases := []struct {
		stopGap int
		want    string
	}{
		{-1, "+-+"}, // no physical stop: no marker
		{0, "S+-+"}, // in front of the first element
		{1, "+S-+"}, // between elements 1 and 2
		{2, "+-S+"}, // between elements 2 and 3
		{3, "+-+S"}, // behind the last element
		{9, "+-+"},  // out of range: nothing to mark
	}
	for _, c := range cases {
		if got := PatternWithStop(powers, c.stopGap); got != c.want {
			t.Errorf("PatternWithStop(stopGap %d) = %q, want %q", c.stopGap, got, c.want)
		}
	}
	if got := Pattern(powers); got != "+-+" {
		t.Errorf("Pattern = %q, want the unmarked pattern", got)
	}
}

// TestPatternWithStopZeroPower keeps the '0' element in place around the marker.
func TestPatternWithStopZeroPower(t *testing.T) {
	if got := PatternWithStop([]float64{0, 1}, 1); got != "0S+" {
		t.Errorf("PatternWithStop = %q, want 0S+", got)
	}
}
