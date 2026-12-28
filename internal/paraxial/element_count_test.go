package paraxial

import (
	"testing"

	"github.com/onohiroki/rayweaver/internal/types"
)

// TestElementCountBefore pins the element grouping the seed's stop marker
// relies on: one group per glass medium, air gaps are not elements, and a stop
// inserted in an air gap lies between two elements.
func TestElementCountBefore(t *testing.T) {
	air := types.Material{}
	glass := types.Material{ND: 1.5168, Key: "N-BK7"}
	// Two air-spaced elements: (glass, air, glass, air, air).
	surfaces := []types.Surface{
		{ID: 1, Material: glass, Thickness: 4},
		{ID: 2, Material: air, Thickness: 3},
		{ID: 3, Material: glass, Thickness: 2},
		{ID: 4, Material: air, Thickness: 10},
		{ID: 5, Material: air},
	}
	cases := []struct {
		id   int
		want int
	}{
		{1, 0},  // in front of the first element
		{2, 1},  // the air gap after element 1 (a stop here is between 1 and 2)
		{3, 1},  // element 2's front surface
		{4, 2},  // the air gap after element 2
		{5, 2},  // behind the last element
		{6, -1}, // not in the list
	}
	for _, c := range cases {
		if got := ElementCountBefore(surfaces, c.id); got != c.want {
			t.Errorf("ElementCountBefore(surface %d) = %d, want %d", c.id, got, c.want)
		}
	}
}
