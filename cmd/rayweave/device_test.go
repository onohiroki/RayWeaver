package main

import (
	"testing"

	"github.com/onohiroki/rayweaver/internal/types"
)

func TestWriteBackOptimizationDevice(t *testing.T) {
	var in types.Input
	writeBackOptimizationDevice(&in, "gpu", "0", true, true, true, true)
	if in.Optimization == nil || in.Optimization.Device == nil {
		t.Fatal("flags set but no optimization.device section was written")
	}
	d := in.Optimization.Device
	if d.Mode != "gpu" || d.Adapter != "0" || !d.AllowSoftware {
		t.Fatalf("write-back = %+v, want mode=gpu adapter=0 allow_software=true", *d)
	}

	var none types.Input
	writeBackOptimizationDevice(&none, "gpu", "0", true, false, false, false)
	if none.Optimization != nil {
		t.Fatalf("no flag was set, but a section was written: %+v", none.Optimization)
	}

	// A flag that was set writes only its own field; an existing value the
	// caller did not touch is preserved.
	keep := types.Input{Optimization: &types.OptimizationConfig{Device: &types.OptimizationDeviceConfig{Mode: "cpu", Adapter: "keep"}}}
	writeBackOptimizationDevice(&keep, "gpu", "", false, true, false, false)
	if got := keep.Optimization.Device.Adapter; got != "keep" {
		t.Fatalf("adapter = %q, want the existing value kept", got)
	}
	if got := keep.Optimization.Device.Mode; got != "gpu" {
		t.Fatalf("mode = %q, want gpu", got)
	}
}
