package chief

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/types"
)

func TestTraceStopCentreChiefRayClear(t *testing.T) {
	sys, gc := passThroughTripletSystem()
	sys.StopSurface = 2
	res, ok := TraceStopCentreChiefRay(sys, gc, 10, 0, 1, 0.00058756, 3, 0, types.TraceOptions{})
	if !ok {
		t.Fatal("TraceStopCentreChiefRay failed")
	}
	if !res.Reached {
		t.Errorf("Reached = false, min margin = %v, survival = %v", res.MinMargin, res.Survival)
	}
	if res.Survival < 1-1e-9 || res.Progress < 1-1e-9 {
		t.Errorf("survival = %v progress = %v, want 1", res.Survival, res.Progress)
	}
	if res.ImageHeightMM <= 0 {
		t.Errorf("ImageHeightMM = %v, want > 0 for a 10 deg field", res.ImageHeightMM)
	}
	if res.UsedFallback {
		t.Error("UsedFallback = true, want the stop-centre construction")
	}
}

func TestTraceStopCentreChiefRaySoftClipped(t *testing.T) {
	sys, gc := passThroughTripletSystem()
	sys.StopSurface = 2
	// Shrink the front aperture so the 10 deg chief ray is clipped: the soft
	// trace must still return a finite virtual height and a negative margin.
	sys.Surfaces[0].Diameter = 1.0
	res, ok := TraceStopCentreChiefRay(sys, gc, 10, 0, 1, 0.00058756, 3, 0.05, types.TraceOptions{})
	if !ok {
		t.Fatal("TraceStopCentreChiefRay failed on a clipped ray")
	}
	if res.Reached {
		t.Error("Reached = true for a clipped ray")
	}
	if !res.HasMargin || res.MinMargin >= 0 {
		t.Errorf("MinMargin = %v (has=%v), want negative", res.MinMargin, res.HasMargin)
	}
	if math.IsNaN(res.ImageHeightMM) || math.IsInf(res.ImageHeightMM, 0) {
		t.Errorf("ImageHeightMM = %v, want finite virtual height", res.ImageHeightMM)
	}
	if res.Survival >= 1 {
		t.Errorf("Survival = %v, want < 1", res.Survival)
	}
}
