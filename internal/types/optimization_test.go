package types

import "testing"

func TestValidateOptimizationThroughput(t *testing.T) {
	valid := []*OptimizationConfig{
		nil,
		{},
		{MinThroughputRatio: 0.9, MinThroughputWeight: 100},
		{MinThroughputRatio: 1, MinThroughputWeight: 0},
	}
	for i, opt := range valid {
		if err := validateOptimizationThroughput(opt); err != nil {
			t.Errorf("valid case %d rejected: %v", i, err)
		}
	}
	for i, opt := range []*OptimizationConfig{
		{MinThroughputRatio: -0.1},
		{MinThroughputRatio: 1.1},
		{MinThroughputRatio: 0.9, MinThroughputWeight: -1},
	} {
		if err := validateOptimizationThroughput(opt); err == nil {
			t.Errorf("invalid case %d accepted: %+v", i, opt)
		}
	}
}
