package graph

import (
	"math"
	"strings"
	"testing"
)

func TestElementPowersGraph(t *testing.T) {
	series := []PowerSeries{
		{Label: "min 1", Merit: 100, Powers: []float64{0.02, -0.01, 0.04}},
		{Label: "min 0", Merit: 10, Powers: []float64{0.01, -0.02, 0.03}},
	}
	g, err := ElementPowers(series, Options{Width: 1100}, "escape / PSO minima by merit")
	if err != nil {
		t.Fatalf("ElementPowers: %v", err)
	}
	if g.Kind != KindElementPowers || !g.Wide || len(g.Panels) != 1 {
		t.Fatalf("graph = %+v", g)
	}
	if len(g.Legend) != 2 || g.Legend[0].Label != "min 0" || g.Legend[1].Label != "min 1" {
		t.Errorf("legend = %+v, want merit-sorted min 0, min 1", g.Legend)
	}
	p := g.Panels[0]
	// 2 faint baselines + 2 power curves.
	if len(p.Series) != 4 {
		t.Fatalf("panel series = %d, want 2 baselines + 2 curves", len(p.Series))
	}
	if p.XAxis.Ticks[0] != 1 || p.XAxis.Ticks[2] != 3 {
		t.Errorf("element ticks = %v, want 1..3", p.XAxis.Ticks)
	}
	// First baseline is log10(10) = 1; first curve point = 1 + 6*0.01.
	base := p.Series[0].Points[0].Y
	if math.Abs(base-1) > 1e-9 {
		t.Errorf("baseline = %v, want 1", base)
	}
	first := p.Series[2].Points[0]
	if first.X != 1 || math.Abs(first.Y-(1+6*0.01)) > 1e-9 {
		t.Errorf("curve point = %+v, want (1, 1.06)", first)
	}
	if !strings.Contains(g.Subtitle, "escape / PSO minima by merit") {
		t.Errorf("subtitle = %q", g.Subtitle)
	}
}

func TestElementPowersRejectsMissingData(t *testing.T) {
	if _, err := ElementPowers(nil, Options{}, "x"); err == nil {
		t.Fatal("empty series was accepted")
	}
	if _, err := ElementPowers([]PowerSeries{{Label: "min 0", Merit: 1}}, Options{}, "x"); err == nil {
		t.Fatal("series without powers was accepted")
	}
}
