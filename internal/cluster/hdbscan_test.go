package cluster

import (
	"math"
	"testing"
)

func euclidean(points [][]float64) Distance {
	return func(i, j int) float64 {
		sum := 0.0
		for k := range points[i] {
			d := points[i][k] - points[j][k]
			sum += d * d
		}
		return math.Sqrt(sum)
	}
}

// blobs builds three well-separated 2-D groups and returns the points with the
// expected group of each.
func blobs() ([][]float64, []int) {
	centres := [][2]float64{{0, 0}, {10, 0}, {0, 10}}
	var pts [][]float64
	var want []int
	for g, c := range centres {
		for i := 0; i < 20; i++ {
			a := float64(i) * 0.7
			pts = append(pts, []float64{c[0] + 0.1*math.Cos(a), c[1] + 0.1*math.Sin(a)})
			want = append(want, g)
		}
	}
	return pts, want
}

func TestThreeBlobs(t *testing.T) {
	pts, want := blobs()
	res := Run(len(pts), euclidean(pts), Config{MinClusterSize: 5, MinSamples: 5})
	if len(res.Sizes) != 3 {
		t.Fatalf("got %d clusters (%v), want 3", len(res.Sizes), res.Sizes)
	}
	if res.Noise != 0 {
		t.Fatalf("got %d noise points, want 0", res.Noise)
	}
	// The labels are an arbitrary permutation; check that the partition is
	// exactly the three blobs.
	seen := map[int]int{}
	for i, l := range res.Labels {
		if l < 0 {
			t.Fatalf("point %d is noise", i)
		}
		if prev, ok := seen[want[i]]; ok && prev != l {
			t.Fatalf("blob %d split across labels %d and %d", want[i], prev, l)
		}
		seen[want[i]] = l
	}
}

func TestOutliersBecomeNoise(t *testing.T) {
	pts, _ := blobs()
	pts = append(pts, []float64{100, 100}, []float64{-100, 50})
	res := Run(len(pts), euclidean(pts), Config{MinClusterSize: 5, MinSamples: 5})
	if len(res.Sizes) != 3 {
		t.Fatalf("got %d clusters (%v), want 3", len(res.Sizes), res.Sizes)
	}
	if res.Labels[60] != -1 || res.Labels[61] != -1 {
		t.Fatalf("outliers got labels %d, %d; want -1", res.Labels[60], res.Labels[61])
	}
	if res.Noise != 2 {
		t.Fatalf("noise = %d, want 2", res.Noise)
	}
	if res.Outlier[60] < 0.9 || res.Outlier[61] < 0.9 {
		t.Fatalf("outlier scores = %.3f, %.3f; want close to 1", res.Outlier[60], res.Outlier[61])
	}
}

func TestDeterministic(t *testing.T) {
	pts, _ := blobs()
	cfg := Config{MinClusterSize: 5, MinSamples: 5}
	a := Run(len(pts), euclidean(pts), cfg)
	b := Run(len(pts), euclidean(pts), cfg)
	for i := range a.Labels {
		if a.Labels[i] != b.Labels[i] {
			t.Fatalf("label %d differs: %d vs %d", i, a.Labels[i], b.Labels[i])
		}
		if a.Probability[i] != b.Probability[i] || a.Outlier[i] != b.Outlier[i] {
			t.Fatalf("scores at %d differ", i)
		}
	}
}

func TestSingleClusterNeedsPermission(t *testing.T) {
	var pts [][]float64
	for i := 0; i < 20; i++ {
		pts = append(pts, []float64{0.01 * float64(i), 0})
	}
	if res := Run(len(pts), euclidean(pts), Config{MinClusterSize: 5, MinSamples: 5}); len(res.Sizes) != 0 {
		t.Fatalf("got %d clusters without allow_single_cluster, want 0", len(res.Sizes))
	}
	res := Run(len(pts), euclidean(pts), Config{MinClusterSize: 5, MinSamples: 5, AllowSingleCluster: true})
	if len(res.Sizes) != 1 {
		t.Fatalf("got %d clusters with allow_single_cluster, want 1", len(res.Sizes))
	}
	if res.Sizes[0] < 5 || res.Sizes[0] > 20 {
		t.Fatalf("single cluster holds %d points, want a dense subset of 20", res.Sizes[0])
	}
}

func TestTooFewPoints(t *testing.T) {
	pts := [][]float64{{0, 0}, {1, 1}, {2, 2}}
	res := Run(len(pts), euclidean(pts), Config{MinClusterSize: 5, MinSamples: 5})
	if len(res.Sizes) != 0 || res.Noise != 3 {
		t.Fatalf("got %d clusters / %d noise, want 0 / 3", len(res.Sizes), res.Noise)
	}
	one := Run(1, euclidean([][]float64{{0, 0}}), Config{MinClusterSize: 1, MinSamples: 1})
	if len(one.Sizes) != 0 || one.Noise != 1 {
		t.Fatalf("one point: %d clusters / %d noise, want 0 / 1", len(one.Sizes), one.Noise)
	}
}

func TestIdenticalPoints(t *testing.T) {
	pts := make([][]float64, 20)
	for i := range pts {
		pts[i] = []float64{1, 2}
	}
	res := Run(len(pts), euclidean(pts), Config{MinClusterSize: 5, MinSamples: 5, AllowSingleCluster: true})
	count := res.Noise
	for _, l := range res.Labels {
		if l < 0 {
			continue
		}
		if l >= len(res.Sizes) {
			t.Fatalf("label %d outside %d clusters", l, len(res.Sizes))
		}
		count++
	}
	if count != len(pts) {
		t.Fatalf("labels cover %d of %d points", count, len(pts))
	}
	for _, p := range res.Probability {
		if math.IsNaN(p) {
			t.Fatal("NaN probability for identical points")
		}
	}
}

func TestProbabilityRange(t *testing.T) {
	pts, _ := blobs()
	res := Run(len(pts), euclidean(pts), Config{MinClusterSize: 5, MinSamples: 5})
	for i, p := range res.Probability {
		if p < 0 || p > 1 || math.IsNaN(p) {
			t.Fatalf("probability[%d] = %v", i, p)
		}
	}
}

func TestEpsilonMergesNeighbours(t *testing.T) {
	// Two dense groups 1.0 apart: separate at epsilon 0, one cluster when the
	// selection epsilon bridges them.
	var pts [][]float64
	for i := 0; i < 20; i++ {
		pts = append(pts, []float64{0.001 * float64(i%5), 0.001 * float64(i/5)})
		pts = append(pts, []float64{1 + 0.001*float64(i%5), 0.001 * float64(i/5)})
	}
	base := Config{MinClusterSize: 10, MinSamples: 5}
	if res := Run(len(pts), euclidean(pts), base); len(res.Sizes) != 2 {
		t.Fatalf("got %d clusters without epsilon, want 2", len(res.Sizes))
	}
	merged := base
	merged.Epsilon = 2.0
	merged.AllowSingleCluster = true
	if res := Run(len(pts), euclidean(pts), merged); len(res.Sizes) != 1 {
		t.Fatalf("got %d clusters with epsilon, want 1", len(res.Sizes))
	}
}
