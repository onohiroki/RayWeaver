package seedgpu

import (
	"sync"
	"unsafe"

	"github.com/gogpu/gputypes"
	"github.com/gogpu/wgpu"
)

// The merit kernel used to rebuild its shader, pipeline layout, bind group and
// seven buffers on every grid trace. For a 64-512-ray grid that fixed cost
// dwarfed the trace itself, so the GPU was slower than the CPU. The pipeline is
// created once per device, and the buffers are kept per surface count and grown
// to the largest batch seen, so a run reuses them even while the coalescing
// scheduler keeps changing the batch shape.
//
// Buffers hold GPU memory until the process exits; a RayWeaver run is short and
// opens one device, so that is the intended lifetime rather than a leak.

type meritResources struct {
	device *wgpu.Device
	shader *wgpu.ShaderModule
	layout *wgpu.BindGroupLayout
	pl     *wgpu.PipelineLayout
	pipe   *wgpu.ComputePipeline
	bufs   map[int]*meritBuffers // keyed by surface count
}

type meritBuffers struct {
	params  *wgpu.Buffer
	surf    *wgpu.Buffer
	rays    *wgpu.Buffer
	out     *wgpu.Buffer
	heights *wgpu.Buffer
	// read is one MapRead buffer holding the per-ray verdicts followed by the
	// per-surface heights. A single blocking map covers the whole batch; two
	// maps doubled the measured fixed cost of a small dispatch.
	read *wgpu.Buffer
	bg   *wgpu.BindGroup

	surfCap   uint64
	rayCap    uint64
	outCap    uint64
	heightCap uint64
	readCap   uint64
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
		bufs:   make(map[int]*meritBuffers),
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

func roundCap(need uint64) uint64 {
	cap := uint64(4096)
	for cap < need {
		cap *= 2
	}
	return cap
}

// buffers returns the reusable buffer set for nS surfaces, growing it to fit
// this batch. All buffer bindings use the capacity, so the cached bind group
// stays valid as long as the buffers do not grow; the shader bounds its work by
// P.nRays and P.nSurfs, never by the binding length.
func (r *meritResources) buffers(nS, nSys, nRays int, wantHeights bool) (*meritBuffers, error) {
	b := r.bufs[nS]
	if b == nil {
		b = &meritBuffers{}
		r.bufs[nS] = b
	}
	needSurf := uint64(nSys*nS*32) * 4
	needRay := uint64(nRays*16) * 4
	needOut := uint64(nRays*8) * 4
	needH := uint64(4096)
	if wantHeights {
		needH = uint64(nRays*nS) * 4
	}

	dev := r.device
	var err error
	dirty := false // a bound buffer changed, so the bind group must be rebuilt
	grow := func(cur *wgpu.Buffer, curCap *uint64, need uint64, label string, usage gputypes.BufferUsage) *wgpu.Buffer {
		if err != nil || *curCap >= need {
			return cur
		}
		if cur != nil {
			cur.Release()
		}
		*curCap = roundCap(need)
		dirty = true
		var buf *wgpu.Buffer
		buf, err = dev.CreateBuffer(&wgpu.BufferDescriptor{Label: label, Size: *curCap, Usage: usage})
		return buf
	}
	if b.params == nil {
		b.params, err = dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "merit-params", Size: 32, Usage: gputypes.BufferUsageUniform | gputypes.BufferUsageCopyDst})
		if err != nil {
			return nil, err
		}
	}
	b.surf = grow(b.surf, &b.surfCap, needSurf, "merit-surfaces", gputypes.BufferUsageStorage|gputypes.BufferUsageCopyDst)
	b.rays = grow(b.rays, &b.rayCap, needRay, "merit-rays", gputypes.BufferUsageStorage|gputypes.BufferUsageCopyDst)
	b.out = grow(b.out, &b.outCap, needOut, "merit-out", gputypes.BufferUsageStorage|gputypes.BufferUsageCopySrc)
	b.heights = grow(b.heights, &b.heightCap, needH, "merit-heights", gputypes.BufferUsageStorage|gputypes.BufferUsageCopySrc)
	needRead := b.outCap
	if wantHeights {
		needRead += b.heightCap
	}
	if b.read == nil || b.readCap < needRead {
		if b.read != nil {
			b.read.Release()
		}
		b.readCap = roundCap(needRead)
		b.read, err = dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "merit-read", Size: b.readCap, Usage: gputypes.BufferUsageMapRead | gputypes.BufferUsageCopyDst})
	}
	if err != nil {
		return nil, err
	}
	if b.bg != nil && dirty {
		b.bg.Release()
		b.bg = nil
	}
	if b.bg == nil {
		b.bg, err = dev.CreateBindGroup(&wgpu.BindGroupDescriptor{Layout: r.layout, Entries: []wgpu.BindGroupEntry{
			{Binding: 0, Buffer: b.params, Size: 32},
			{Binding: 1, Buffer: b.surf, Size: b.surfCap},
			{Binding: 2, Buffer: b.rays, Size: b.rayCap},
			{Binding: 3, Buffer: b.out, Size: b.outCap},
			{Binding: 4, Buffer: b.heights, Size: b.heightCap},
		}})
		if err != nil {
			return nil, err
		}
	}
	return b, nil
}

func (b *meritBuffers) release() {
	for _, buf := range []*wgpu.Buffer{b.params, b.surf, b.rays, b.out, b.heights, b.read} {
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
func (d *Device) runMeritKernel(surfData, rayData []float32, nSys, nS, nRays int, skipAperture, skipGlassPath, wantHeights, allowCrossing bool) ([]MeritResult, error) {
	r, err := d.meritResources()
	if err != nil {
		return nil, err
	}
	b, err := r.buffers(nS, nSys, nRays, wantHeights)
	if err != nil {
		return nil, err
	}
	outSize := uint64(nRays*8) * 4
	heightSize := uint64(nRays*nS) * 4
	readSize := outSize
	if wantHeights {
		readSize += heightSize
	}

	params := make([]byte, 32)
	putU32(params[0:], uint32(nRays))
	putU32(params[4:], uint32(nS))
	putU32(params[8:], uint32(nSys))
	if skipAperture {
		putU32(params[12:], 1)
	}
	if skipGlassPath {
		putU32(params[16:], 1)
	}
	putU32(params[20:], meritMaxCoeffs)
	if wantHeights {
		putU32(params[24:], 1)
	}
	if allowCrossing {
		putU32(params[28:], 1)
	}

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
	enc.CopyBufferToBuffer(b.out, 0, b.read, 0, outSize)
	if wantHeights {
		enc.CopyBufferToBuffer(b.heights, 0, b.read, outSize, heightSize)
	}
	cmdBuf, err := enc.Finish()
	if err != nil {
		return nil, err
	}
	if _, err := dev.Queue().Submit(cmdBuf); err != nil {
		return nil, err
	}

	ctx, cancel := d.mapContext()
	defer cancel()
	if err := b.read.Map(ctx, wgpu.MapModeRead, 0, readSize); err != nil {
		return nil, err
	}
	defer b.read.Unmap()
	rng, err := b.read.MappedRange(0, readSize)
	if err != nil {
		return nil, err
	}
	bytes := rng.Bytes()
	outCount := nRays * 8
	rawO := unsafe.Slice((*float32)(unsafe.Pointer(&bytes[0])), outCount)
	var rawH []float32
	if wantHeights {
		rawH = unsafe.Slice((*float32)(unsafe.Pointer(&bytes[outSize])), nRays*nS)
	}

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
		}
		if wantHeights {
			res[i].Heights = make([]float64, nS)
			for j := 0; j < nS; j++ {
				res[i].Heights[j] = float64(rawH[i*nS+j])
			}
		}
	}
	return res, nil
}
