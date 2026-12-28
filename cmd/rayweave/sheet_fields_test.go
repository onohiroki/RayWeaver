package main

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/graph"
	"github.com/onohiroki/rayweaver/internal/types"
)

func TestSheetSpotSelectionRequiresComputeWhenMissing(t *testing.T) {
	sel := &sheetFieldSelection{
		targets: []sheetFieldTarget{{angle: 0, existing: 0}},
		fields:  []graph.Field{{Index: 0}},
	}
	if _, err := selectSheetSpotResult(nil, 0, nil, nil, sel, false); err == nil {
		t.Fatal("missing spot_result accepted without --compute")
	}
}

func TestSheetFieldTargets(t *testing.T) {
	mk := func(angles ...float64) []graph.Field {
		fields := make([]graph.Field, len(angles))
		for i, a := range angles {
			fields[i] = graph.Field{Index: i, Chief: types.ChiefRayResult{FieldAngle: a}}
		}
		return fields
	}
	cases := []struct {
		name       string
		angles     []float64
		wantAngles []float64
		wantExists []int
	}{
		{"single", []float64{24}, []float64{24}, []int{0}},
		{"existing outside midpoint", []float64{0, 16, 24}, []float64{0, 16, 24}, []int{0, 1, 2}},
		{"exact midpoint", []float64{0, 12, 24}, []float64{0, 12, 24}, []int{0, 1, 2}},
		{"nearest interior outside", []float64{0, 10, 20, 30}, []float64{0, 20, 30}, []int{0, 2, 3}},
		{"computed midpoint (two fields)", []float64{0, 24}, []float64{0, 12, 24}, []int{0, -1, 1}},
		{"computed midpoint (no outer interior)", []float64{0, 5, 10, 30}, []float64{0, 15, 30}, []int{0, -1, 3}},
		{"negative angles", []float64{-24, -16, 0}, []float64{-24, -16, 0}, []int{0, 1, 2}},
		{"single non-axial", []float64{16}, []float64{16}, []int{0}},
	}
	for _, tc := range cases {
		got := sheetFieldTargets(mk(tc.angles...))
		if len(got) != len(tc.wantAngles) {
			t.Errorf("%s: got %d targets, want %d", tc.name, len(got), len(tc.wantAngles))
			continue
		}
		for i := range got {
			if math.Abs(got[i].angle-tc.wantAngles[i]) > 1e-9 || got[i].existing != tc.wantExists[i] {
				t.Errorf("%s: target %d = %+v, want angle %v existing %d", tc.name, i, got[i], tc.wantAngles[i], tc.wantExists[i])
			}
		}
	}
}
