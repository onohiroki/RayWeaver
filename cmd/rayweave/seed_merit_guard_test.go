package main

import (
	"testing"

	"github.com/onohiroki/rayweaver/internal/optimize"
	"github.com/onohiroki/rayweaver/internal/types"
)

// TestSeedHandoverMeritGuard pins the guardrail the handover adds: every
// off-axis field gets a field_alive term (the handover's apertures are the
// seed's, and a spot-only merit would let the DLS grow the beam past them), an
// existing guard is kept as it is, and the on-axis field is left alone.
func TestSeedHandoverMeritGuard(t *testing.T) {
	in := types.Input{Configs: []types.Config{{
		ID: "wide",
		Fields: []types.FieldItem{
			{ID: 0},
			{ID: 1, ImageHeight: 15},
			{ID: 2, ImageHeight: 21.633},
		},
		Merit: &types.MeritFunction{Type: "weighted_sum", Terms: []types.MeritTerm{
			{Kind: "spot_rms", Field: 2, Weight: 1},
			{Kind: optimize.MeritFieldAlive, Field: 1, Target: 0.5, Weight: 7},
		}},
	}}}
	seedHandoverMeritGuard(&in)
	terms := in.Configs[0].Merit.Terms
	alive := map[int]types.MeritTerm{}
	for _, tm := range terms {
		if tm.Kind == optimize.MeritFieldAlive {
			alive[tm.Field] = tm
		}
	}
	if _, ok := alive[0]; ok {
		t.Fatal("the on-axis field got a guard")
	}
	if got, ok := alive[1]; !ok || got.Target != 0.5 || got.Weight != 7 {
		t.Fatalf("field 1 guard = %+v, want the document's own (target 0.5, weight 7)", got)
	}
	if got, ok := alive[2]; !ok || got.Target != 0.3 || got.Weight != 5000 {
		t.Fatalf("field 2 guard = %+v, want target 0.3 weight 5000", got)
	}
	// Idempotent: a second call adds nothing.
	before := len(in.Configs[0].Merit.Terms)
	seedHandoverMeritGuard(&in)
	if len(in.Configs[0].Merit.Terms) != before {
		t.Fatalf("a second call added terms: %d -> %d", before, len(in.Configs[0].Merit.Terms))
	}
}
