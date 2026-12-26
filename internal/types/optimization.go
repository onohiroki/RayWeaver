package types

import "fmt"

// validateOptimizationThroughput checks the explicit minimum-throughput
// constraint settings on an optimisation document. A ratio of 0 disables the
// generated constraint; a positive ratio must be within (0, 1] because it is a
// fraction of the prescribed pupil.
func validateOptimizationThroughput(opt *OptimizationConfig) error {
	if opt == nil {
		return nil
	}
	if opt.MinThroughputRatio < 0 || opt.MinThroughputRatio > 1 {
		return fmt.Errorf("optimization.min_throughput_ratio %g must be within [0, 1]", opt.MinThroughputRatio)
	}
	if opt.MinThroughputWeight < 0 {
		return fmt.Errorf("optimization.min_throughput_weight %g must be non-negative", opt.MinThroughputWeight)
	}
	if opt.SurfaceGapMargin != nil && *opt.SurfaceGapMargin < 0 {
		return fmt.Errorf("optimization.surface_gap_margin %g must be non-negative (0 disables it)", *opt.SurfaceGapMargin)
	}
	if opt.SurfaceGapWeight < 0 {
		return fmt.Errorf("optimization.surface_gap_weight %g must be non-negative", opt.SurfaceGapWeight)
	}
	return nil
}
