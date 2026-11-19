package cluster

import (
	"fmt"
	"math"
	"testing"
)

// benchPoints makes n points in 16 dense groups over 8 dimensions, the shape a
// feasible seed set has (a few families spread over the element-power space).
func benchPoints(n int) [][]float64 {
	pts := make([][]float64, n)
	for i := range pts {
		group := i % 16
		p := make([]float64, 8)
		for d := range p {
			p[d] = float64(group)*10 + 0.1*math.Sin(float64(i)*float64(d+1))
		}
		pts[i] = p
	}
	return pts
}

func BenchmarkRun(b *testing.B) {
	for _, n := range []int{1000, 2000, 5000} {
		pts := benchPoints(n)
		dist := euclidean(pts)
		cfg := Config{MinClusterSize: 20, MinSamples: 20}
		b.Run(fmt.Sprintf("n=%d", n), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				Run(n, dist, cfg)
			}
		})
	}
}
