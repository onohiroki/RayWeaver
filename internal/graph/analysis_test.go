package graph

import (
	"testing"

	"github.com/onohiroki/rayweaver/internal/types"
)

func TestDistortionGraphGroupsWavelengths(t *testing.T) {
	res := &types.AnalysisResult{
		Kind: "distortion",
		Distortion: &types.DistortionAnalysis{
			Projection: "f-tan", Aspect: "3:2",
			Fields: []types.DistortionSample{
				{FieldAngle: 20, Wavelength: 0.00048, DistortionPercent: 0.3},
				{FieldAngle: 0, Wavelength: 0.00048, DistortionPercent: 0},
				{FieldAngle: 20, Wavelength: 0.00065, DistortionPercent: -0.1},
				{FieldAngle: 0, Wavelength: 0.00065, DistortionPercent: 0},
			},
		},
	}
	g, err := AnalysisFromResult(res, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Panels) != 1 || len(g.Panels[0].Series) != 2 {
		t.Fatalf("panels/series = %d/%d, want 1/2", len(g.Panels), len(g.Panels[0].Series))
	}
	for i, s := range g.Panels[0].Series {
		if len(s.Points) != 2 || s.Points[0].Y != 0 || s.Points[1].Y != 20 {
			t.Errorf("series %d not ordered by field angle: %+v", i, s.Points)
		}
	}
	if g.Panels[0].Series[0].Points[1].X == g.Panels[0].Series[1].Points[1].X {
		t.Error("wavelengths were merged into one curve")
	}
}
