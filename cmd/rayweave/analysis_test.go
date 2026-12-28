package main

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/types"
)

func TestRemoveComputedResultsStripsAnalysisResults(t *testing.T) {
	out := types.Output{AnalysisResults: []types.AnalysisResult{{ID: "distortion", Kind: "distortion"}}}
	removed := removeComputedResults(&out)
	if len(out.AnalysisResults) != 0 {
		t.Fatalf("analysis_results survived clean: %+v", out.AnalysisResults)
	}
	found := false
	for _, r := range removed {
		if r.Field == "analysis_results" && r.Count == 1 {
			found = true
		}
	}
	if !found {
		t.Errorf("removed report = %+v, want analysis_results", removed)
	}
}

func TestPutAnalysisResultReplacesSameIDAndConfig(t *testing.T) {
	out := types.Output{Input: types.Input{Configs: []types.Config{{ID: "c0"}}}}
	putAnalysisResult(&out, types.AnalysisResult{ID: "distortion", Kind: "distortion", Config: "c0", Distortion: &types.DistortionAnalysis{MaxPercent: 1}})
	putAnalysisResult(&out, types.AnalysisResult{ID: "distortion", Kind: "distortion", Config: "c0", Distortion: &types.DistortionAnalysis{MaxPercent: 2}})
	if len(out.AnalysisResults) != 1 {
		t.Fatalf("results = %d, want 1", len(out.AnalysisResults))
	}
	if out.AnalysisResults[0].Distortion == nil {
		t.Fatal("replacement lost payload")
	}
	if out.AnalysisResults[0].Distortion.MaxPercent != 2 {
		t.Fatalf("replacement did not replace payload: %+v", out.AnalysisResults[0].Distortion)
	}
	// A second config keeps a separate row.
	putAnalysisResult(&out, types.AnalysisResult{ID: "distortion", Kind: "distortion", Config: "c1"})
	if len(out.AnalysisResults) != 2 {
		t.Fatalf("results = %d, want 2", len(out.AnalysisResults))
	}
}

func TestFindAnalysisResultRejectsStaleFingerprint(t *testing.T) {
	out := types.Output{
		Input: types.Input{Configs: []types.Config{{ID: "c0", Surfaces: []types.Surface{{ID: 1, Thickness: 10}}}}},
		AnalysisResults: []types.AnalysisResult{{
			ID: "distortion", Kind: "distortion", Config: "c0", SystemFingerprint: "stale",
			Distortion: &types.DistortionAnalysis{},
		}},
	}
	if got := findAnalysisResult(&out, 0, "distortion", ""); got != nil {
		t.Fatalf("stale result accepted: %+v", got)
	}
	fp := analysisSystemFingerprint(&out.Input, &out.Configs[0])
	out.AnalysisResults[0].SystemFingerprint = fp
	if got := findAnalysisResult(&out, 0, "distortion", ""); got == nil {
		t.Fatal("current result not found")
	}
	// Editing the system makes it stale again.
	out.Configs[0].Surfaces[0].Thickness = 11
	if got := findAnalysisResult(&out, 0, "distortion", ""); got != nil {
		t.Fatalf("result after surface edit accepted: %+v", got)
	}
}

func TestSampleFieldAngles(t *testing.T) {
	fields := []types.FieldDef{{Angle: 0}, {Angle: 16}, {Angle: 24, Direction: []float64{1, 0}}}
	got := sampleFieldAngles(fields, 4)
	if len(got) != 4 {
		t.Fatalf("len = %d, want 4", len(got))
	}
	for i, want := range []float64{0, 8, 16, 24} {
		if math.Abs(got[i].Angle-want) > 1e-12 {
			t.Errorf("field %d = %g, want %g", i, got[i].Angle, want)
		}
	}
	if got[0].Direction[0] != 1 || got[0].Direction[1] != 0 {
		t.Errorf("direction not preserved: %v", got[0].Direction)
	}
	// Image-height fields must not be replaced by synthetic angle fields.
	ih := []types.FieldDef{{ImageHeight: 5}, {Angle: 10}}
	again := sampleFieldAngles(ih, 5)
	if len(again) != len(ih) || again[0].ImageHeight != 5 {
		t.Errorf("image-height fields changed: %+v", again)
	}
}
