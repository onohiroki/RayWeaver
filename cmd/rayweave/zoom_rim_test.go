package main

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/constraint"
	"github.com/onohiroki/rayweaver/internal/types"
)

// TestZoomMinRimGap pins the zoom summary's mechanical clearance: the air gap
// between two elements at their shared rim, not the vertex gap. zoom reports
// constraint.MinRimGap, the same helper the seed's rim gate measures, so this
// test also pins the gate's number.
func TestZoomMinRimGap(t *testing.T) {
	surfaces := []types.Surface{
		{ID: 1, Material: types.Material{ND: 1.5168}, Thickness: 5, Diameter: 20},
		// The air-side surface bulges into the gap: at r = 10 its sag is about
		// 1.01 mm, so the 2 mm vertex gap closes to about 0.99 mm at the rim.
		{ID: 2, Curvature: 0.02, Thickness: 2, Diameter: 20},
		{ID: 3, Material: types.Material{ND: 1.5168}, Thickness: 5, Diameter: 20},
		{ID: 4, Thickness: 10, Diameter: 20},
		{ID: 5, Thickness: 0, Diameter: 20},
	}
	got, at := constraint.MinRimGap(surfaces, nil)
	if at != 2 {
		t.Fatalf("min rim gap surface %d, want 2", at)
	}
	if got >= 2 {
		t.Fatalf("rim gap %v, want below the 2 mm vertex gap", got)
	}
	if math.Abs(got-0.9899) > 0.01 {
		t.Fatalf("rim gap %v, want about 0.99", got)
	}
	// The back focus (air before the image plane) is not an element gap.
	if at == 4 {
		t.Fatal("the back focus was measured as an element gap")
	}
}
