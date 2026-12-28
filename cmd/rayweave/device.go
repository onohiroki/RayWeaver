package main

import (
	"fmt"

	"github.com/onohiroki/rayweaver/internal/seedgpu"
	"github.com/onohiroki/rayweaver/internal/types"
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

// writeBackOptimizationDevice records the effective CLI device policy in
// optimization.device. Only flags the caller actually set are written, so a
// document that never mentions the section stays silent about it and built-in
// defaults are never injected.
func writeBackOptimizationDevice(input *types.Input, mode, adapter string, allowSoftware, modeSet, adapterSet, allowSoftwareSet bool) {
	if input == nil || (!modeSet && !adapterSet && !allowSoftwareSet) {
		return
	}
	if input.Optimization == nil {
		input.Optimization = &types.OptimizationConfig{}
	}
	if input.Optimization.Device == nil {
		input.Optimization.Device = &types.OptimizationDeviceConfig{}
	}
	d := input.Optimization.Device
	if modeSet {
		d.Mode = mode
	}
	if adapterSet {
		d.Adapter = adapter
	}
	if allowSoftwareSet {
		d.AllowSoftware = allowSoftware
	}
}

var currentExploreGPU *seedgpu.Device
