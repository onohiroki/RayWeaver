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

// KernelReady reports whether the seed has a GPU screening path. The kernels
// (paraxial, cam, geometry) run on the device, but only to *reject* samples
// that are clearly outside the gates: every sample the screen lets through is
// evaluated by the CPU, which stays the authority for a run's result.
const KernelReady = true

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

// Options is one device request.
type Options struct {
	// Mode is auto, gpu, cpu or software.
	Mode string
	// AllowSoftware lets auto land on the SPIR-V interpreter when no hardware
	// adapter exists (debug only).
	AllowSoftware bool
	// Adapter picks an adapter among the enumerated ones: an index or a
	// case-insensitive substring of the adapter name or vendor. Empty picks the
	// best hardware adapter (discrete before integrated).
	Adapter string
}

// AdapterSummary is one enumerated adapter, for --gpu-list and the run log.
type AdapterSummary struct {
	Index    int
	Name     string
	Vendor   string
	Type     string
	Backend  string
	Software bool
}

// Device is the resolved execution device. Kind is "cpu" for the CPU path, or
// the backend name in lower case ("metal", "vulkan", "dx12", "gl", "software").
// The handles are nil for the CPU path.
type Device struct {
	Kind   string
	Reason string
	// Adapter is the adapter name the device runs on ("" for the CPU path).
	Adapter string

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
	return OpenWith(Options{Mode: mode, AllowSoftware: allowSoftware})
}

// OpenWith resolves a device for an explicit request, selecting the adapter by
// kind and name so a hybrid Windows machine cannot silently land on the slow
// integrated GPU.
func OpenWith(opts Options) (*Device, error) {
	mode := strings.ToLower(strings.TrimSpace(opts.Mode))
	if mode == "" {
		mode = ModeAuto
	}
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
	var ad *wgpu.Adapter
	if mode == ModeSoftware {
		// The software backend is outside the automatic selection; it is taken
		// only through the fallback adapter.
		ad, err = inst.RequestAdapter(&wgpu.RequestAdapterOptions{
			PowerPreference:      wgpu.PowerPreferenceHighPerformance,
			ForceFallbackAdapter: true,
		})
	} else {
		ad, err = pickAdapter(inst, opts.Adapter)
	}
	if err != nil || ad == nil {
		inst.Release()
		why := "no WebGPU adapter"
		if err != nil {
			why = err.Error()
		}
		return fallbackOrError(mode, why)
	}
	backend := ad.Info().Backend
	isSoftware := backend == gputypes.BackendSoftware
	switch {
	case mode == ModeSoftware && !isSoftware:
		ad.Release()
		inst.Release()
		return nil, fmt.Errorf("device software: the backend did not offer the software adapter (got %s); "+
			"the build may have been made with -tags wgpu_nosoftware", backendName(backend))
	case isSoftware && mode != ModeSoftware && !opts.AllowSoftware:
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
	info := ad.Info()
	d := &Device{
		Kind:     backendName(backend),
		Adapter:  info.Name,
		Reason:   fmt.Sprintf("%s (%s, %s)", info.Name, info.Vendor, deviceTypeName(info.DeviceType)),
		instance: inst,
		adapter:  ad,
		device:   dev,
	}
	return d, nil
}

// List enumerates the adapters the instance knows, without opening a device.
// It is the diagnostic behind --gpu-list: on a hybrid machine it shows both
// GPUs and their kinds, which is what the adapter picker works from.
func List() ([]AdapterSummary, error) {
	inst, err := wgpu.CreateInstance(nil)
	if err != nil {
		return nil, err
	}
	defer inst.Release()
	adapters := inst.EnumerateAdapters()
	out := make([]AdapterSummary, 0, len(adapters))
	for i, ad := range adapters {
		if ad == nil {
			continue
		}
		info := ad.Info()
		out = append(out, AdapterSummary{
			Index:    i,
			Name:     info.Name,
			Vendor:   info.Vendor,
			Type:     deviceTypeName(info.DeviceType),
			Backend:  backendName(info.Backend),
			Software: info.Backend == gputypes.BackendSoftware,
		})
	}
	return out, nil
}

// pickAdapter chooses the adapter to run on. The order is discrete, integrated,
// other; the software backend is skipped here (auto has its own rule). A name
// or index in choice overrides the ranking, so a user can pin the dGPU on a
// hybrid laptop.
func pickAdapter(inst *wgpu.Instance, choice string) (*wgpu.Adapter, error) {
	adapters := inst.EnumerateAdapters()
	if len(adapters) == 0 {
		// Fall back to the driver's own choice when enumeration is empty: some
		// backends only answer RequestAdapter.
		return inst.RequestAdapter(&wgpu.RequestAdapterOptions{PowerPreference: wgpu.PowerPreferenceHighPerformance})
	}
	choice = strings.TrimSpace(strings.ToLower(choice))
	var best *wgpu.Adapter
	bestRank := -1
	for i, ad := range adapters {
		if ad == nil {
			continue
		}
		info := ad.Info()
		if info.Backend == gputypes.BackendSoftware {
			continue
		}
		if choice != "" {
			if !adapterMatches(choice, i, info) {
				continue
			}
			return ad, nil
		}
		rank := adapterRank(info.DeviceType)
		if rank > bestRank {
			best, bestRank = ad, rank
		}
	}
	if best == nil {
		if choice != "" {
			return nil, fmt.Errorf("no adapter matches %q", choice)
		}
		return nil, fmt.Errorf("no hardware adapter")
	}
	return best, nil
}

// adapterMatches accepts "1" (the enumerated index) or a substring of the name
// or vendor.
func adapterMatches(choice string, index int, info gputypes.AdapterInfo) bool {
	if fmt.Sprintf("%d", index) == choice {
		return true
	}
	name := strings.ToLower(info.Name)
	vendor := strings.ToLower(info.Vendor)
	return strings.Contains(name, choice) || strings.Contains(vendor, choice)
}

// adapterRank prefers a discrete GPU over an integrated one; the software
// backend never reaches this ranking.
func adapterRank(t gputypes.DeviceType) int {
	switch t {
	case gputypes.DeviceTypeDiscreteGPU:
		return 3
	case gputypes.DeviceTypeIntegratedGPU:
		return 2
	case gputypes.DeviceTypeCPU:
		return 0
	default:
		return 1
	}
}

// deviceTypeName is the spelling --gpu-list prints.
func deviceTypeName(t gputypes.DeviceType) string {
	switch t {
	case gputypes.DeviceTypeDiscreteGPU:
		return "discrete"
	case gputypes.DeviceTypeIntegratedGPU:
		return "integrated"
	case gputypes.DeviceTypeCPU:
		return "cpu"
	default:
		return "other"
	}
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
