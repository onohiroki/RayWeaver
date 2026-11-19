package seed

import (
	"math"
	"testing"
)

// reference is the first eight points of the unscrambled Sobol sequence in
// four dimensions, produced by the reference implementation (sobol.cc with
// new-joe-kuo-6.21201).
var reference = [][4]float64{
	{0, 0, 0, 0},
	{0.5, 0.5, 0.5, 0.5},
	{0.75, 0.25, 0.25, 0.25},
	{0.25, 0.75, 0.75, 0.75},
	{0.375, 0.375, 0.625, 0.875},
	{0.875, 0.875, 0.125, 0.375},
	{0.625, 0.125, 0.875, 0.625},
	{0.125, 0.625, 0.375, 0.125},
}

func TestSobolMatchesReference(t *testing.T) {
	gen, err := NewSobol(4, 0)
	if err != nil {
		t.Fatal(err)
	}
	for n, want := range reference {
		got := gen.Next()
		for j := range want {
			if math.Abs(got[j]-want[j]) > 1e-12 {
				t.Fatalf("point %d dim %d = %v, want %v", n, j, got[j], want[j])
			}
		}
	}
}

func TestSobolDimensionLimit(t *testing.T) {
	if _, err := NewSobol(SobolMaxDim, 1); err != nil {
		t.Fatalf("dimension %d must be supported: %v", SobolMaxDim, err)
	}
	if _, err := NewSobol(SobolMaxDim+1, 1); err == nil {
		t.Fatalf("dimension %d must be rejected", SobolMaxDim+1)
	}
	if _, err := NewSobol(0, 1); err == nil {
		t.Fatal("dimension 0 must be rejected")
	}
}

func TestSobolDeterministic(t *testing.T) {
	a, _ := NewSobol(8, 42)
	b, _ := NewSobol(8, 42)
	c, _ := NewSobol(8, 43)
	same := true
	for i := 0; i < 100; i++ {
		pa, pb, pc := a.Next(), b.Next(), c.Next()
		for j := range pa {
			if pa[j] != pb[j] {
				t.Fatalf("point %d dim %d differs for the same scramble", i, j)
			}
			if pa[j] != pc[j] {
				same = false
			}
		}
	}
	if same {
		t.Fatal("different scrambles produced the same sequence")
	}
}

func TestSobolUnitBox(t *testing.T) {
	gen, _ := NewSobol(5, 7)
	for i := 0; i < 1024; i++ {
		p := gen.Next()
		for j, v := range p {
			if v < 0 || v >= 1 {
				t.Fatalf("point %d dim %d = %v outside [0,1)", i, j, v)
			}
		}
	}
}

func TestSobolUniformInOneDimension(t *testing.T) {
	gen, _ := NewSobol(1, 0)
	half, below := 0, 0
	for i := 0; i < 1024; i++ {
		v := gen.Next()[0]
		if v < 0.5 {
			below++
		}
		if v < 0.25 {
			half++
		}
	}
	if below != 512 {
		t.Fatalf("points below 0.5 = %d, want exactly 512", below)
	}
	if half != 256 {
		t.Fatalf("points below 0.25 = %d, want exactly 256", half)
	}
}

func TestSampleSobolBounds(t *testing.T) {
	bounds := []Bounds{{Min: -2, Max: 3}, {Min: 10, Max: 10.5}}
	samples, err := SampleSobol(bounds, []float64{0, 10.2}, 256, "bounds", 0.3, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) != 256 {
		t.Fatalf("got %d samples", len(samples))
	}
	for i, s := range samples {
		for j, b := range bounds {
			if s[j] < b.Min || s[j] > b.Max {
				t.Fatalf("sample %d dim %d = %v outside [%v,%v]", i, j, s[j], b.Min, b.Max)
			}
		}
	}
}

func TestSampleSobolJitterStaysInsideBounds(t *testing.T) {
	bounds := []Bounds{{Min: 0, Max: 10}}
	x0 := []float64{5}
	samples, err := SampleSobol(bounds, x0, 128, "jitter", 0.1, 1)
	if err != nil {
		t.Fatal(err)
	}
	for i, s := range samples {
		if s[0] < 4 || s[0] > 6 {
			t.Fatalf("sample %d = %v outside the jitter box", i, s[0])
		}
	}
}

func TestSampleSobolIsPrefixStable(t *testing.T) {
	bounds := []Bounds{{Min: 0, Max: 1}, {Min: 0, Max: 1}, {Min: 0, Max: 1}}
	short, _ := SampleSobol(bounds, nil, 32, "bounds", 0, 9)
	long, _ := SampleSobol(bounds, nil, 64, "bounds", 0, 9)
	for i := range short {
		for j := range short[i] {
			if short[i][j] != long[i][j] {
				t.Fatalf("the first 32 points changed when sampling 64")
			}
		}
	}
}

func TestNormalizedPowers(t *testing.T) {
	got := NormalizedPowers([]float64{1, -3, 0})
	want := []float64{0.25, -0.75, 0}
	for i := range want {
		if math.Abs(got[i]-want[i]) > 1e-12 {
			t.Fatalf("normalized[%d] = %v, want %v", i, got[i], want[i])
		}
	}
	if got := NormalizedPowers([]float64{0, 0}); got[0] != 0 || got[1] != 0 {
		t.Fatalf("zero vector changed: %v", got)
	}
}

func TestPattern(t *testing.T) {
	if got := Pattern([]float64{0.1, -0.2, 0}); got != "+-0" {
		t.Fatalf("pattern = %q, want %q", got, "+-0")
	}
}
