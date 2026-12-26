package types

import "testing"

func TestValidateOptimizationThroughput(t *testing.T) {
	gap := 0.05
	zero := 0.0
	valid := []*OptimizationConfig{
		nil,
		{},
		{MinThroughputRatio: 0.9, MinThroughputWeight: 100},
		{MinThroughputRatio: 1, MinThroughputWeight: 0},
		{SurfaceGapMargin: &gap, SurfaceGapWeight: 10},
		{SurfaceGapMargin: &zero},
	}
	for i, opt := range valid {
		if err := validateOptimizationThroughput(opt); err != nil {
			t.Errorf("valid case %d rejected: %v", i, err)
		}
	}
	badGap := -0.01
	for i, opt := range []*OptimizationConfig{
		{MinThroughputRatio: -0.1},
		{MinThroughputRatio: 1.1},
		{MinThroughputRatio: 0.9, MinThroughputWeight: -1},
		{SurfaceGapMargin: &badGap},
		{SurfaceGapWeight: -1},
	} {
		if err := validateOptimizationThroughput(opt); err == nil {
			t.Errorf("invalid case %d accepted: %+v", i, opt)
		}
	}
}
