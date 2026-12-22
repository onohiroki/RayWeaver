package viewwindow

import (
	"math"
	"testing"
)

func TestFitTransformPreservesAspectAndCenters(t *testing.T) {
	scale, ox, oy := fitTransform(1000, 500, 400, 400)
	if scale != 1.25 {
		t.Errorf("scale = %v, want 1.25", scale)
	}
	if ox != 250 || oy != 0 {
		t.Errorf("offset = (%v,%v), want (250,0)", ox, oy)
	}
	scale, ox, oy = fitTransform(400, 600, 1000, 500)
	if scale != 0.4 {
		t.Errorf("scale = %v, want 0.4", scale)
	}
	if math.Abs(ox) > 1e-9 || math.Abs(oy-200) > 1e-9 {
		t.Errorf("offset = (%v,%v), want (0,200)", ox, oy)
	}
}

func TestInitialSize(t *testing.T) {
	cases := []struct {
		w, h         int
		wantW, wantH int
	}{
		{400, 300, 400, 300},
		{2400, 1200, 1280, 640},
		{800, 2000, 360, 900},
	}
	for _, tc := range cases {
		gotW, gotH := InitialSize(tc.w, tc.h)
		if gotW != tc.wantW || gotH != tc.wantH {
			t.Errorf("InitialSize(%d,%d) = %dx%d, want %dx%d", tc.w, tc.h, gotW, gotH, tc.wantW, tc.wantH)
		}
	}
}
