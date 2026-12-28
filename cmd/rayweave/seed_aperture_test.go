package main

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/types"
)

func TestApplyBeamDiametersSizesToBeam(t *testing.T) {
	// A surface with no declared diameter is fit-managed; a declared diameter
	// is hardware and the handover leaves it alone.
	surfaces := []types.Surface{
		{ID: 1},
		{ID: 2, Diameter: 100},
		{ID: 3, Diameter: 5},
		{ID: 4, MaxDiameter: 12},
		{ID: 5},
		{ID: 6},
	}
	heights := map[int]float64{1: 10, 2: 20, 3: 1, 4: 30, 6: 2}
	applyBeamDiameters(surfaces, heights, 6)

	want := map[int]float64{1: 26, 2: 100, 3: 5, 4: 12, 5: 0}
	for id, d := range want {
		if math.Abs(surfaces[id-1].Diameter-d) > 1e-9 {
			t.Errorf("surface %d diameter = %g, want %g", id, surfaces[id-1].Diameter, d)
		}
	}
	if surfaces[5].Diameter != 0 {
		t.Errorf("the stop was resized to %g", surfaces[5].Diameter)
	}
}

func TestApplySavedAperturesWithoutStopKeepsDeclared(t *testing.T) {
	surfaces := []types.Surface{
		{ID: 1},
		{ID: 2, Diameter: 100},
	}
	if !applySavedApertures(surfaces, nil, 0) {
		t.Fatal("a document without a stop and no measurable beam should keep its declared diameters")
	}
	if surfaces[0].Diameter != 0 {
		t.Fatalf("fit-managed diameter changed to %g", surfaces[0].Diameter)
	}
	if surfaces[1].Diameter != 100 {
		t.Fatalf("fixed aperture = %g, want 100", surfaces[1].Diameter)
	}
}

func TestApplySavedAperturesRejectsMissingBeamAtStop(t *testing.T) {
	surfaces := []types.Surface{{ID: 1, Diameter: 100}}
	if applySavedApertures(surfaces, nil, 7) {
		t.Fatal("a materialized stop with no measured beam was accepted")
	}
	if surfaces[0].Diameter != 100 {
		t.Fatalf("the missing-beam case changed the diameter to %g", surfaces[0].Diameter)
	}
}

func TestApplyBeamDiametersClearsStaleComputedReport(t *testing.T) {
	surfaces := []types.Surface{{ID: 1, ComputedDiameter: 50}}
	applyBeamDiameters(surfaces, map[int]float64{1: 10}, 0)
	if math.Abs(surfaces[0].Diameter-26) > 1e-9 {
		t.Fatalf("diameter = %g, want 26", surfaces[0].Diameter)
	}
	if surfaces[0].ComputedDiameter != 0 {
		t.Errorf("stale computed_diameter %g survived the fixed diameter write", surfaces[0].ComputedDiameter)
	}
}
