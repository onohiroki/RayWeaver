package main

import (
	"math"
	"testing"

	"github.com/hiroki/rayweaver/internal/types"
)

func TestApplyBeamDiametersSizesToBeam(t *testing.T) {
	surfaces := []types.Surface{
		{ID: 1, Diameter: 100, AutoAperture: true},
		{ID: 2, Diameter: 100, AutoAperture: false},
		{ID: 3, Diameter: 5, AutoAperture: true},
		{ID: 4, Diameter: 100, AutoAperture: true, MaxDiameter: 12},
		{ID: 5, Diameter: 100, AutoAperture: true},
		{ID: 6, Diameter: 100, AutoAperture: true},
	}
	heights := map[int]float64{1: 10, 2: 20, 3: 1, 4: 30, 6: 2}
	applyBeamDiameters(surfaces, heights, 6)

	want := map[int]float64{1: 26, 2: 100, 3: 4.4, 4: 12, 5: 100}
	for id, d := range want {
		if math.Abs(surfaces[id-1].Diameter-d) > 1e-9 {
			t.Errorf("surface %d diameter = %g, want %g", id, surfaces[id-1].Diameter, d)
		}
	}
	if surfaces[1].AutoAperture {
		t.Error("a fixed aperture was marked auto_aperture")
	}
	if surfaces[5].Diameter != 100 {
		t.Errorf("the stop was resized to %g", surfaces[5].Diameter)
	}
}

func TestApplySavedAperturesWithoutStopUsesOptimizerSizing(t *testing.T) {
	surfaces := []types.Surface{
		{ID: 1, Diameter: 100, AutoAperture: true},
		{ID: 2, Diameter: 100, AutoAperture: false},
	}
	if !applySavedApertures(surfaces, nil, map[int]float64{1: 18}, 0) {
		t.Fatal("a virtual-pupil document should still be sized")
	}
	if surfaces[0].Diameter != 18 {
		t.Fatalf("auto aperture = %g, want 18", surfaces[0].Diameter)
	}
	if surfaces[1].Diameter != 100 {
		t.Fatalf("fixed aperture = %g, want 100", surfaces[1].Diameter)
	}
}

func TestApplySavedAperturesRejectsMissingBeamAtStop(t *testing.T) {
	surfaces := []types.Surface{{ID: 1, Diameter: 100, AutoAperture: true}}
	if applySavedApertures(surfaces, nil, map[int]float64{1: 18}, 7) {
		t.Fatal("a materialized stop with no measured beam was accepted")
	}
	if surfaces[0].Diameter != 100 {
		t.Fatalf("the missing-beam case changed the diameter to %g", surfaces[0].Diameter)
	}
}
