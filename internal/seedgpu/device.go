// Package seedgpu selects the execution device of `rayweave seed`.
//
// The seed always has a CPU path — the reference implementation that defines a
// run's result — and may also run on a WebGPU device. This package owns only
// the selection: it opens a hardware adapter when one exists, refuses the
// SPIR-V software backend unless a debug run asks for it, and reports the
// effective device so the run can record it.
//
// The compute kernel that would use the device is not written yet, so
// KernelReady is false and the seed still evaluates every sample on the CPU.
// That keeps the flag honest: `--device gpu` fails loudly instead of running
// the CPU path while claiming a GPU.
package seedgpu

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/gogpu/gputypes"
	"github.com/gogpu/wgpu"
)

// KernelReady reports whether the seed has a GPU implementation of the sample
// evaluation. Until it does, a run that asks for a GPU device is refused and
// `auto` reports what it found but stays on the CPU.
const KernelReady = false

// Device modes accepted by --device and optimization.seed.device.
const (
	// ModeAuto uses a hardware adapter, else the CPU path. It never picks the
	// software backend unless AllowSoftware is set.
	ModeAuto = "auto"
	// ModeGPU requires a hardware adapter.
	ModeGPU = "gpu"
	// ModeCPU never opens a WebGPU device.
	ModeCPU = "cpu"
	// ModeSoftware forces the SPIR-V software backend (a debug aid: it runs the
	// WGSL on the CPU and is not the reference implementation).
	ModeSoftware = "software"
)

// Device is the resolved execution device. Kind is "cpu" for the CPU path, or
// the backend name in lower case ("metal", "vulkan", "dx12", "gl", "software").
// The handles are nil for the CPU path.
type Device struct {
	Kind   string
	Reason string

	instance *wgpu.Instance
	adapter  *wgpu.Adapter
	device   *wgpu.Device
}

// CPU reports whether the CPU path was selected.
func (d *Device) CPU() bool { return d == nil || d.Kind == ModeCPU }

// Hardware reports whether the device is a real GPU adapter (not the software
// backend, not the CPU path).
func (d *Device) Hardware() bool {
	if d == nil {
		return false
	}
	switch d.Kind {
	case ModeCPU, ModeSoftware, "":
		return false
	}
	return true
}

// mapContext bounds a buffer mapping: a device that stops answering must fail
// the batch instead of hanging the run.
func (d *Device) mapContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 30*time.Second)
}

// Close releases the device, adapter and instance. It is safe on a nil Device
// and on the CPU path.
func (d *Device) Close() {
	if d == nil {
		return
	}
	if d.device != nil {
		d.device.Release()
		d.device = nil
	}
	if d.adapter != nil {
		d.adapter.Release()
		d.adapter = nil
	}
	if d.instance != nil {
		d.instance.Release()
		d.instance = nil
	}
}

// Open resolves the device for a mode. allowSoftware only matters for ModeAuto:
// with it a software-only machine runs the interpreter instead of the CPU.
//
// The rules are deliberately asymmetric. A mode that names a device (gpu,
// software) fails when that device is unavailable, because the caller asked for
// it; auto falls back to the CPU, because it did not.
func Open(mode string, allowSoftware bool) (*Device, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		mode = ModeAuto
	}
	switch mode {
	case ModeCPU:
		return &Device{Kind: ModeCPU, Reason: "requested"}, nil
	case ModeAuto, ModeGPU, ModeSoftware:
	default:
		return nil, fmt.Errorf("unknown device %q (want auto, gpu, cpu or software)", mode)
	}

	inst, err := wgpu.CreateInstance(nil)
	if err != nil {
		return fallbackOrError(mode, fmt.Sprintf("no WebGPU instance: %v", err))
	}
	opts := &wgpu.RequestAdapterOptions{PowerPreference: wgpu.PowerPreferenceHighPerformance}
	if mode == ModeSoftware {
		// The software backend is outside the automatic selection; it is taken
		// only when the caller asks for the fallback adapter.
		opts.ForceFallbackAdapter = true
	}
	ad, err := inst.RequestAdapter(opts)
	if err != nil || ad == nil {
		inst.Release()
		return fallbackOrError(mode, "no WebGPU adapter")
	}
	backend := ad.Info().Backend
	isSoftware := backend == gputypes.BackendSoftware
	switch {
	case mode == ModeSoftware && !isSoftware:
		ad.Release()
		inst.Release()
		return nil, fmt.Errorf("device software: the backend did not offer the software adapter (got %s); "+
			"the build may have been made with -tags wgpu_nosoftware", backendName(backend))
	case isSoftware && mode != ModeSoftware && !allowSoftware:
		// Auto and gpu must not silently land on the interpreter: it is slower
		// than the CPU path and is not the reference implementation.
		ad.Release()
		inst.Release()
		return fallbackOrError(mode, "only the software backend is available and allow_software is off")
	}
	dev, err := ad.RequestDevice(nil)
	if err != nil || dev == nil {
		ad.Release()
		inst.Release()
		return fallbackOrError(mode, "the adapter refused a device")
	}
	d := &Device{
		Kind:     backendName(backend),
		Reason:   fmt.Sprintf("%s adapter", ad.Info().Name),
		instance: inst,
		adapter:  ad,
		device:   dev,
	}
	return d, nil
}

// fallbackOrError turns an unavailable device into the CPU path for auto, and
// into an error for a mode that named the device.
func fallbackOrError(mode, why string) (*Device, error) {
	if mode == ModeAuto {
		return &Device{Kind: ModeCPU, Reason: why + "; using the CPU path"}, nil
	}
	return nil, fmt.Errorf("device %s: %s", mode, why)
}

// backendName maps the backend to the lower-case name the document records, so
// the same spelling appears in the log, the output and the docs.
func backendName(b gputypes.Backend) string {
	switch b {
	case gputypes.BackendVulkan:
		return "vulkan"
	case gputypes.BackendMetal:
		return "metal"
	case gputypes.BackendDX12:
		return "dx12"
	case gputypes.BackendGL:
		return "gl"
	case gputypes.BackendSoftware:
		return ModeSoftware
	case gputypes.BackendBrowserWebGPU:
		return "browser"
	default:
		return "unknown"
	}
}
