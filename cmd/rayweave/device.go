package main

import (
	"fmt"

	"github.com/hiroki/rayweaver/internal/seedgpu"
	"github.com/hiroki/rayweaver/internal/types"
)

func resolveOptimizationDevice(mode, adapter string, allowSoftware bool, defaultMode string) (*seedgpu.Device, error) {
	if mode == "" {
		mode = defaultMode
	}
	return seedgpu.OpenWith(seedgpu.Options{Mode: mode, Adapter: adapter, AllowSoftware: allowSoftware})
}

func maybeListGPUs(list bool) bool {
	if !list {
		return false
	}
	adapters, err := seedgpu.List()
	if err != nil {
		errExitf("Error: %v", err)
	}
	fmt.Printf("adapters:\n")
	for _, a := range adapters {
		fmt.Printf("- index: %d\n  name: %s\n  vendor: %s\n  type: %s\n  backend: %s\n  software: %v\n", a.Index, a.Name, a.Vendor, a.Type, a.Backend, a.Software)
	}
	return true
}

func deviceConfigFromYAML(input *types.Input) (string, string, bool) {
	if input == nil || input.Optimization == nil || input.Optimization.Device == nil {
		return "", "", false
	}
	d := input.Optimization.Device
	return d.Mode, d.Adapter, d.AllowSoftware
}

var currentExploreGPU *seedgpu.Device
