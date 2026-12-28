package main

import (
	"math"
	"os"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/onohiroki/rayweaver/internal/types"
)

func runAnalysisFixture(t *testing.T, sample string, args ...string) types.Output {
	t.Helper()
	data, err := os.ReadFile("../../samples/" + sample)
	if err != nil {
		t.Fatal(err)
	}
	oldArgs := os.Args
	os.Args = append([]string{"rayweave", "analysis"}, args...)
	defer func() { os.Args = oldArgs }()
	out := captureStdout(t, func() { runAnalysis(data) })
	var doc types.Output
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("unmarshal analysis output: %v", err)
	}
	return doc
}

func TestAnalysisDistortionAndEnergySample(t *testing.T) {
	doc := runAnalysisFixture(t, "us2645157-input.yaml", "distortion", "--field-samples", "5")
	if len(doc.AnalysisResults) != 1 || doc.AnalysisResults[0].Distortion == nil {
		t.Fatalf("results = %+v", doc.AnalysisResults)
	}
	d := doc.AnalysisResults[0].Distortion
	if len(d.Fields) != 5 {
		t.Fatalf("distortion fields = %d, want 5", len(d.Fields))
	}
	if d.TV == nil || d.TV.Aspect != "3:2" {
		t.Fatalf("TV = %+v, want aspect 3:2", d.TV)
	}
	if math.Abs(d.TV.Traditional-d.TV.SMIA/2) > 1e-12 {
		t.Errorf("traditional TV %g != SMIA/2 %g", d.TV.Traditional, d.TV.SMIA/2)
	}

	eeDoc := runAnalysisFixture(t, "us2645157-input.yaml", "encircled-energy", "--fields", "0", "--rings", "4", "--spokes", "12")
	ee := eeDoc.AnalysisResults[0].EncircledEnergy
	if ee == nil || len(ee.Fields) != 1 || !ee.Fields[0].Available {
		t.Fatalf("EE = %+v", ee)
	}
	f := ee.Fields[0]
	if !(0 <= f.EE50 && f.EE50 <= f.EE80 && f.EE80 <= f.EE90 && f.EE90 <= f.EE95) {
		t.Errorf("EE quantiles not ordered: %+v", f)
	}
	if f.CapturedFraction <= 0 || f.CapturedFraction > 1.0001 {
		t.Errorf("captured fraction = %g", f.CapturedFraction)
	}
	if ee.Reference != "centroid" {
		t.Errorf("default EE reference = %q, want centroid", ee.Reference)
	}
	eeChiefDoc := runAnalysisFixture(t, "us2645157-input.yaml", "encircled-energy", "--fields", "0", "--rings", "4", "--spokes", "12", "--ee-reference", "chief")
	eeChief := eeChiefDoc.AnalysisResults[0].EncircledEnergy
	if eeChief == nil || eeChief.Reference != "chief" || len(eeChief.Fields) != 1 {
		t.Fatalf("chief-referenced EE = %+v", eeChief)
	}
}

func TestAnalysisSpotHonorsFieldSamples(t *testing.T) {
	doc := runAnalysisFixture(t, "us2645157-input.yaml", "spot", "--num-rays", "16", "--field-samples", "3")
	if len(doc.AnalysisResults) != 1 || doc.AnalysisResults[0].Spot == nil {
		t.Fatalf("results = %+v", doc.AnalysisResults)
	}
	spot := doc.AnalysisResults[0].Spot
	if len(spot.Fields) != 3 {
		t.Fatalf("spot fields = %d, want 3 sampled fields", len(spot.Fields))
	}
	if got, want := doc.AnalysisResults[0].SystemFingerprint, analysisSystemFingerprint(&doc.Input, &doc.Configs[0]); got != want {
		t.Fatalf("fingerprint = %q, current document = %q", got, want)
	}
}

func TestAnalysisFootprintPupilAberrationAndAngleVsHeight(t *testing.T) {
	fp := runAnalysisFixture(t, "us2645157-input.yaml", "footprint", "--surface", "3", "--num-rays", "16")
	if fp.AnalysisResults[0].Footprint == nil || len(fp.AnalysisResults[0].Footprint.Fields) == 0 {
		t.Fatalf("footprint = %+v", fp.AnalysisResults[0].Footprint)
	}
	if fp.AnalysisResults[0].Footprint.MaxRadiusMM <= 0 {
		t.Error("footprint max radius is zero")
	}

	pa := runAnalysisFixture(t, "us2645157-input.yaml", "pupil-aberration", "--num-rays", "16")
	if pa.AnalysisResults[0].PupilAberration == nil || len(pa.AnalysisResults[0].PupilAberration.Fields) == 0 {
		t.Fatalf("pupil aberration = %+v", pa.AnalysisResults[0].PupilAberration)
	}

	avh := runAnalysisFixture(t, "us2645157-input.yaml", "angle-vs-height", "--surface", "3", "--mode", "field")
	avhRes := avh.AnalysisResults[0].AngleVsHeight
	if avhRes == nil || len(avhRes.Points) == 0 {
		t.Fatalf("angle vs height = %+v", avhRes)
	}
	if avhRes.Diffractive || avhRes.DiffractionOrder != 0 {
		t.Errorf("non-DOE surface reported diffractive=%v order=%d", avhRes.Diffractive, avhRes.DiffractionOrder)
	}
	sawAngle := false
	for _, pt := range avhRes.Points {
		if pt.FieldAngle != 0 {
			sawAngle = true
			if pt.IncidentAngleDeg <= 0 || pt.OutgoingAngleDeg <= 0 {
				t.Errorf("angle-vs-height point missing incident/outgoing angle: %+v", pt)
			}
			break
		}
	}
	if !sawAngle {
		t.Error("angle-vs-height result had no off-axis point")
	}
}

func TestAnalysisColorSeidelAndRI(t *testing.T) {
	doc := runAnalysisFixture(t, "polychromatic-4wl-input.yaml", "color")
	c := doc.AnalysisResults[0].Color
	if c == nil || len(c.Axial) < 2 || len(c.Lateral) == 0 {
		t.Fatalf("color = %+v", c)
	}

	sdoc := runAnalysisFixture(t, "us2645157-input.yaml", "seidel", "--field-angle", "24")
	s := sdoc.AnalysisResults[0].Seidel
	if s == nil || len(s.Surfaces) == 0 {
		t.Fatalf("seidel = %+v", s)
	}
	var sum types.SeidelTerm
	for _, term := range s.Surfaces {
		sum.Spherical += term.Spherical
		sum.Coma += term.Coma
		sum.Astigmatism += term.Astigmatism
		sum.Petzval += term.Petzval
		sum.Distortion += term.Distortion
	}
	if seidelDiff(sum, s.Sum) > 1e-9 {
		t.Errorf("per-surface sum %+v != total %+v", sum, s.Sum)
	}

	rdoc := runAnalysisFixture(t, "us2645157-input.yaml", "relative-illumination", "--rings", "4", "--spokes", "12")
	ri := rdoc.AnalysisResults[0].RelativeIllumination
	if ri == nil || len(ri.Wavelengths) == 0 || len(ri.Wavelengths[0].Fields) == 0 {
		t.Fatalf("RI = %+v", ri)
	}
	for _, f := range ri.Wavelengths[0].Fields {
		if f.Relative < -1e-9 || f.Relative > 1+1e-9 {
			t.Errorf("relative illumination out of [0,1]: %+v", f)
		}
		if math.IsNaN(f.Irradiance) || math.IsInf(f.Irradiance, 0) {
			t.Errorf("non-finite irradiance: %+v", f)
		}
		if f.TransmittedFraction < 0 || f.TransmittedFraction > 1 {
			t.Errorf("transmitted fraction out of range: %+v", f)
		}
	}
}

func seidelDiff(s, o types.SeidelTerm) float64 {
	d := math.Abs(s.Spherical - o.Spherical)
	for _, v := range []float64{s.Coma - o.Coma, s.Astigmatism - o.Astigmatism, s.Petzval - o.Petzval, s.Distortion - o.Distortion} {
		if math.Abs(v) > d {
			d = math.Abs(v)
		}
	}
	return d
}
