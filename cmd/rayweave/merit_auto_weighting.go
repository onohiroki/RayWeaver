package main

import (
	"strings"

	"github.com/onohiroki/rayweaver/internal/types"
)

// writeBackMeritAutoWeighting records the effective --merit-auto-weighting
// value in optimization.merit_auto_weighting.mode. Like the other CLI/YAML
// settings, it is a no-op when the flag was not given, so an unset flag never
// overrides the input document.
func writeBackMeritAutoWeighting(input *types.Input, mode string, set bool) {
	if input == nil || !set {
		return
	}
	if input.Optimization == nil {
		input.Optimization = &types.OptimizationConfig{}
	}
	if input.Optimization.MeritAutoWeighting == nil {
		input.Optimization.MeritAutoWeighting = &types.MeritAutoWeightingConfig{}
	}
	input.Optimization.MeritAutoWeighting.Mode = strings.ToLower(strings.TrimSpace(mode))
}
