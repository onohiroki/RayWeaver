package main

import (
	"strings"
	"testing"

	"github.com/onohiroki/rayweaver/internal/types"
)

// TestFormatClipCauses pins the stderr rendering of vignetting_result
// clipping[] entries: aperture clips name the surface, aperture class,
// effective diameter and worst margin; frame/miss/TIR causes are labelled.
func TestFormatClipCauses(t *testing.T) {
	worst := -0.18160828898
	causes := []types.ClipCause{
		{Cause: types.ClipCauseAperture, SurfaceID: 7, ApertureKind: types.ApertureKindStop, EffectiveDiameter: 17.5027805, Count: 11, WorstMargin: &worst},
		{Cause: types.ClipCauseFrame, Count: 3},
		{Cause: types.ClipCauseMiss, SurfaceID: 3, Count: 4},
		{Cause: types.ClipCauseTIR, SurfaceID: 5, Count: 1},
	}
	got := formatClipCauses(causes)
	for _, want := range []string{
		"surface 7 (stop, Ø17.5 mm) ×11, worst margin -0.1816 mm",
		"envelope ×3",
		"miss at surface 3 ×4",
		"TIR at surface 5 ×1",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("formatClipCauses missing %q:\n%s", want, got)
		}
	}
}
