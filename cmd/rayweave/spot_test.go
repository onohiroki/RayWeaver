package main

import (
	"bytes"
	"flag"
	"io"
	"math"
	"os"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/onohiroki/rayweaver/internal/clispec"
	"github.com/onohiroki/rayweaver/internal/types"
)

func testSpotOpts(args []string) *clispec.Options {
	fs := flag.NewFlagSet("spot", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	opts := clispec.Bind(clispec.Analysis, fs)
	_ = opts.Parse(args)
	return opts
}

func TestGaussianImagePoint(t *testing.T) {
	pr := types.ParaxialResult{FocalLength: 100, Magnification: 2}
	// Angle field: EFL × tanθ.
	got := gaussianImagePoint(types.FieldDef{Angle: 10}, 10, pr)
	if math.Abs(got.Y-100*math.Tan(10*math.Pi/180)) > 1e-9 {
		t.Errorf("angle field paraxial = %+v", got)
	}
	// Image-height field uses the solved angle, not the declared angle.
	got = gaussianImagePoint(types.FieldDef{ImageHeight: 20}, 5, pr)
	if math.Abs(got.Y-100*math.Tan(5*math.Pi/180)) > 1e-9 {
		t.Errorf("image-height field paraxial = %+v", got)
	}
	// Finite object height uses magnification × height and the field direction.
	got = gaussianImagePoint(types.FieldDef{Height: 5, Direction: []float64{2, 0}}, 10, pr)
	if math.Abs(got.X-10) > 1e-9 || math.Abs(got.Y) > 1e-9 {
		t.Errorf("object-height paraxial = %+v, want (10,0)", got)
	}
}

func TestSelectSpotFields(t *testing.T) {
	fields := []types.FieldDef{{Angle: 0}, {Angle: 10}, {Angle: 20}}
	sel, idx, err := selectSpotFields(fields, []int{2, 0, 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(sel) != 2 || idx[0] != 2 || idx[1] != 0 {
		t.Errorf("select = %v indexes=%v, want [2 0]", sel, idx)
	}
	if _, _, err := selectSpotFields(fields, []int{3}); err == nil {
		t.Error("out-of-range field accepted")
	}
}

func TestSpotWavelengthSamples(t *testing.T) {
	input := types.Input{
		Configs: []types.Config{{Wavelengths: []types.WavelengthItem{
			{Value: 0.00058756, Label: "d", Weight: 1},
			{Value: 0.00048613, Label: "F", Weight: 1},
			{Value: 0.00065627, Label: "C", Weight: 1},
			{Value: 0.00043583, Label: "g", Weight: 0.5},
		}}},
		Chief: &types.ChiefInput{ReferenceWavelength: 0.00058756},
	}
	samples, weights, err := spotWavelengthSamples(input, 0, testSpotOpts(nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) != 4 || !weights {
		t.Fatalf("samples=%d weights=%v, want 4 and true", len(samples), weights)
	}
	if samples[0].Label != "d" || samples[3].Weight <= 0 {
		t.Errorf("samples = %+v", samples)
	}

	// No positive weights: reference only, unweighted.
	input.Configs[0].Wavelengths = []types.WavelengthItem{{Value: 0.00058756, Label: "d"}}
	samples, weights, err = spotWavelengthSamples(input, 0, testSpotOpts(nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) != 1 || weights {
		t.Errorf("unweighted samples=%d weights=%v", len(samples), weights)
	}
}

func TestRunSpot(t *testing.T) {
	data, err := os.ReadFile("../../samples/polychromatic-4wl-input.yaml")
	if err != nil {
		t.Fatal(err)
	}
	oldArgs := os.Args
	os.Args = []string{"rayweave", "analysis", "spot", "--num-rays", "32", "--fields", "0"}
	defer func() { os.Args = oldArgs }()

	out := captureStdout(t, func() { runAnalysis(data) })
	var doc types.Output
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("output YAML: %v", err)
	}
	var spot *types.SpotResult
	for i := range doc.AnalysisResults {
		if doc.AnalysisResults[i].Kind == "spot" {
			spot = doc.AnalysisResults[i].Spot
		}
	}
	if spot == nil || len(spot.Fields) != 1 {
		t.Fatalf("analysis_results spot = %+v", doc.AnalysisResults)
	}
	f := spot.Fields[0]
	if len(f.Wavelengths) != 4 {
		t.Errorf("wavelengths = %d, want 4", len(f.Wavelengths))
	}
	if len(f.Wavelengths[0].Points) == 0 {
		t.Error("spot points are empty")
	}
	if !spot.WeightsSpecified {
		t.Error("design weights were not reported")
	}
	if f.StopChiefImage == nil {
		t.Error("stop_chief_image was not stored")
	}
	if !bytes.Contains(out, []byte("analysis_results:")) || !bytes.Contains(out, []byte("kind: spot")) {
		t.Error("stdout has no canonical spot result")
	}
}
