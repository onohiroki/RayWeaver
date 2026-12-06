package seedgpu

import (
	"sync"
	"unsafe"

	"github.com/gogpu/gputypes"
	"github.com/gogpu/wgpu"
)

// The merit kernel used to rebuild its shader, pipeline layout, bind group and
// seven buffers on every grid trace. For a 64-512-ray grid that fixed cost
// dwarfed the trace itself, so the GPU was slower than the CPU. The resources
// below are cached per device for the life of the process (a CLI run opens one
// device), and buffers are cached per (batch shape) so a run with a stable
// field/wavelength set reuses one buffer set across evaluations.
//
// Buffers hold GPU memory until the process exits; a RayWeaver run is short and
// opens one device, so that is the intended lifetime rather than a leak.

type meritResources struct {
	device *wgpu.Device
	shader *wgpu.ShaderModule
	layout *wgpu.BindGroupLayout
	pl     *wgpu.PipelineLayout
	pipe   *wgpu.ComputePipeline
	bufs   map[meritBufKey]*meritBuffers
}

type meritBufKey struct {
	nSys  int
	nSurf int
	nRays int
}

type meritBuffers struct {
	params  *wgpu.Buffer
	surf    *wgpu.Buffer
	rays    *wgpu.Buffer
	out     *wgpu.Buffer
	heights *wgpu.Buffer
	readOut *wgpu.Buffer
	readH   *wgpu.Buffer
	bg      *wgpu.BindGroup

	paramsSize uint64
	surfSize   uint64
	raySize    uint64
	outSize    uint64
	heightSize uint64
}

var meritResCache sync.Map // *wgpu.Device -> *meritResources

func (d *Device) meritResources() (*meritResources, error) {
	if v, ok := meritResCache.Load(d.device); ok {
		r := v.(*meritResources)
		if r.device == d.device {
			return r, nil
		}
	}
	r, err := newMeritResources(d.device)
	if err != nil {
		return nil, err
	}
	actual, loaded := meritResCache.LoadOrStore(d.device, r)
	if loaded {
		r.release()
		return actual.(*meritResources), nil
	}
	return r, nil
}

func newMeritResources(dev *wgpu.Device) (*meritResources, error) {
	shader, err := dev.CreateShaderModule(&wgpu.ShaderModuleDescriptor{Label: "merit-trace", WGSL: meritWGSL})
	if err != nil {
		return nil, err
	}
	layout, err := dev.CreateBindGroupLayout(&wgpu.BindGroupLayoutDescriptor{Entries: []gputypes.BindGroupLayoutEntry{
		{Binding: 0, Visibility: wgpu.ShaderStageCompute, Buffer: &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeUniform}},
		{Binding: 1, Visibility: wgpu.ShaderStageCompute, Buffer: &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeReadOnlyStorage}},
		{Binding: 2, Visibility: wgpu.ShaderStageCompute, Buffer: &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeReadOnlyStorage}},
		{Binding: 3, Visibility: wgpu.ShaderStageCompute, Buffer: &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeStorage}},
		{Binding: 4, Visibility: wgpu.ShaderStageCompute, Buffer: &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeStorage}},
	}})
	if err != nil {
		shader.Release()
		return nil, err
	}
	pl, err := dev.CreatePipelineLayout(&wgpu.PipelineLayoutDescriptor{BindGroupLayouts: []*wgpu.BindGroupLayout{layout}})
	if err != nil {
		layout.Release()
		shader.Release()
		return nil, err
	}
	pipe, err := dev.CreateComputePipeline(&wgpu.ComputePipelineDescriptor{Label: "merit-trace", Layout: pl, Module: shader, EntryPoint: "main"})
	if err != nil {
		pl.Release()
		layout.Release()
		shader.Release()
		return nil, err
	}
	return &meritResources{
		device: dev,
		shader: shader,
		layout: layout,
		pl:     pl,
		pipe:   pipe,
		bufs:   make(map[meritBufKey]*meritBuffers),
	}, nil
}

func (r *meritResources) release() {
	for _, b := range r.bufs {
		b.release()
	}
	r.bufs = nil
	if r.pipe != nil {
		r.pipe.Release()
	}
	if r.pl != nil {
		r.pl.Release()
	}
	if r.layout != nil {
		r.layout.Release()
	}
	if r.shader != nil {
		r.shader.Release()
	}
}

func (r *meritResources) buffers(key meritBufKey, surfSize, raySize uint64) (*meritBuffers, error) {
	if b, ok := r.bufs[key]; ok {
		return b, nil
	}
	b, err := newMeritBuffers(r.device, r.layout, key, surfSize, raySize)
	if err != nil {
		return nil, err
	}
	r.bufs[key] = b
	return b, nil
}

func newMeritBuffers(dev *wgpu.Device, layout *wgpu.BindGroupLayout, key meritBufKey, surfSize, raySize uint64) (*meritBuffers, error) {
	b := &meritBuffers{
		paramsSize: 32,
		surfSize:   surfSize,
		raySize:    raySize,
		outSize:    uint64(key.nRays) * 2 * 4 * 4,
		heightSize: uint64(key.nRays) * uint64(key.nSurf) * 4,
	}
	var err error
	mk := func(label string, size uint64, usage gputypes.BufferUsage) *wgpu.Buffer {
		if err != nil {
			return nil
		}
		var buf *wgpu.Buffer
		buf, err = dev.CreateBuffer(&wgpu.BufferDescriptor{Label: label, Size: size, Usage: usage})
		return buf
	}
	b.params = mk("merit-params", b.paramsSize, gputypes.BufferUsageUniform|gputypes.BufferUsageCopyDst)
	b.surf = mk("merit-surfaces", b.surfSize, gputypes.BufferUsageStorage|gputypes.BufferUsageCopyDst)
	b.rays = mk("merit-rays", b.raySize, gputypes.BufferUsageStorage|gputypes.BufferUsageCopyDst)
	b.out = mk("merit-out", b.outSize, gputypes.BufferUsageStorage|gputypes.BufferUsageCopySrc)
	b.heights = mk("merit-heights", b.heightSize, gputypes.BufferUsageStorage|gputypes.BufferUsageCopySrc)
	b.readOut = mk("merit-read-out", b.outSize, gputypes.BufferUsageMapRead|gputypes.BufferUsageCopyDst)
	b.readH = mk("merit-read-h", b.heightSize, gputypes.BufferUsageMapRead|gputypes.BufferUsageCopyDst)
	if err != nil {
		b.release()
		return nil, err
	}
	bg, err := dev.CreateBindGroup(&wgpu.BindGroupDescriptor{Layout: layout, Entries: []wgpu.BindGroupEntry{
		{Binding: 0, Buffer: b.params, Size: b.paramsSize},
		{Binding: 1, Buffer: b.surf, Size: b.surfSize},
		{Binding: 2, Buffer: b.rays, Size: b.raySize},
		{Binding: 3, Buffer: b.out, Size: b.outSize},
		{Binding: 4, Buffer: b.heights, Size: b.heightSize},
	}})
	if err != nil {
		b.release()
		return nil, err
	}
	b.bg = bg
	return b, nil
}

func (b *meritBuffers) release() {
	for _, buf := range []*wgpu.Buffer{b.params, b.surf, b.rays, b.out, b.heights, b.readOut, b.readH} {
		if buf != nil {
			buf.Release()
		}
	}
	if b.bg != nil {
		b.bg.Release()
	}
}

// runMeritKernel uploads the packed batch, dispatches once, and reads the flat
// results back. The caller holds meritMu.
func (d *Device) runMeritKernel(surfData, rayData []float32, nSys, nS, nRays int, skipAperture, skipAutoAperture, skipGlassPath bool) ([]MeritResult, error) {
	r, err := d.meritResources()
	if err != nil {
		return nil, err
	}
	key := meritBufKey{nSys: nSys, nSurf: nS, nRays: nRays}
	b, err := r.buffers(key, uint64(len(surfData)*4), uint64(len(rayData)*4))
	if err != nil {
		return nil, err
	}

	params := make([]byte, 32)
	putU32(params[0:], uint32(nRays))
	putU32(params[4:], uint32(nS))
	putU32(params[8:], uint32(nSys))
	if skipAperture {
		putU32(params[12:], 1)
	}
	if skipAutoAperture {
		putU32(params[16:], 1)
	}
	if skipGlassPath {
		putU32(params[20:], 1)
	}
	putU32(params[24:], meritMaxCoeffs)

	dev := d.device
	if err := dev.Queue().WriteBuffer(b.params, 0, params); err != nil {
		return nil, err
	}
	if err := dev.Queue().WriteBuffer(b.surf, 0, floats32ToBytes(surfData)); err != nil {
		return nil, err
	}
	if err := dev.Queue().WriteBuffer(b.rays, 0, floats32ToBytes(rayData)); err != nil {
		return nil, err
	}

	enc, err := dev.CreateCommandEncoder(&wgpu.CommandEncoderDescriptor{Label: "merit-trace"})
	if err != nil {
		return nil, err
	}
	pass, err := enc.BeginComputePass(&wgpu.ComputePassDescriptor{Label: "merit-trace"})
	if err != nil {
		return nil, err
	}
	pass.SetPipeline(r.pipe)
	pass.SetBindGroup(0, b.bg, nil)
	pass.Dispatch(uint32((nRays+63)/64), 1, 1)
	pass.End()
	enc.CopyBufferToBuffer(b.out, 0, b.readOut, 0, b.outSize)
	enc.CopyBufferToBuffer(b.heights, 0, b.readH, 0, b.heightSize)
	cmdBuf, err := enc.Finish()
	if err != nil {
		return nil, err
	}
	if _, err := dev.Queue().Submit(cmdBuf); err != nil {
		return nil, err
	}

	ctx, cancel := d.mapContext()
	defer cancel()
	if err := b.readOut.Map(ctx, wgpu.MapModeRead, 0, b.outSize); err != nil {
		return nil, err
	}
	defer b.readOut.Unmap()
	if err := b.readH.Map(ctx, wgpu.MapModeRead, 0, b.heightSize); err != nil {
		return nil, err
	}
	defer b.readH.Unmap()
	rngO, err := b.readOut.MappedRange(0, b.outSize)
	if err != nil {
		return nil, err
	}
	rngH, err := b.readH.MappedRange(0, b.heightSize)
	if err != nil {
		return nil, err
	}
	outCount := nRays * 8
	rawO := unsafe.Slice((*float32)(unsafe.Pointer(&rngO.Bytes()[0])), outCount)
	rawH := unsafe.Slice((*float32)(unsafe.Pointer(&rngH.Bytes()[0])), nRays*nS)

	res := make([]MeritResult, nRays)
	for i := 0; i < nRays; i++ {
		base := i * 8
		res[i] = MeritResult{
			X:         float64(rawO[base+0]),
			Y:         float64(rawO[base+1]),
			OPL:       float64(rawO[base+2]),
			OK:        rawO[base+3] > 0.5,
			Intensity: float64(rawO[base+4]),
			PupilX:    float64(rawO[base+5]),
			PupilY:    float64(rawO[base+6]),
			Area:      float64(rawO[base+7]),
			Heights:   make([]float64, nS),
		}
		for j := 0; j < nS; j++ {
			res[i].Heights[j] = float64(rawH[i*nS+j])
		}
	}
	return res, nil
}
