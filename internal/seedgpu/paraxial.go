package seedgpu

import (
	"fmt"
	"math"
	"unsafe"

	"github.com/gogpu/gputypes"
	"github.com/gogpu/wgpu"
)

// paraxialWGSL traces one marginal ray (y, u) of an infinite conjugate system
// and reports the effective focal length, the back focal distance and the total
// track. It mirrors internal/paraxial.traceForward: the surface power is
// (nAfter − nBefore)/R, a reflecting surface flips the index sign, and the
// thickness advances the ray after the refraction at the vertex.
const paraxialWGSL = `
struct Params {
    n: u32,
    s: u32,
};

@group(0) @binding(0) var<uniform> params: Params;
@group(0) @binding(1) var<storage, read> surf: array<vec4<f32>>;
@group(0) @binding(2) var<storage, read> stop: array<vec4<f32>>;
@group(0) @binding(3) var<storage, read_write> out: array<vec4<f32>>;

// pupilBackward undoes the transfer and refraction of one surface, walking from
// the stop towards the object space: the same recursion internal/paraxial uses
// to place the entrance pupil.
fn pupilBackward(i: u32, kk: u32, S: u32, py: ptr<function, f32>, pu: ptr<function, f32>) {
    let s = surf[i * S + kk];
    *py = *py - s.y * (*pu);
    var nBefore = s.z;
    var nAfter: f32 = 1.0;
    if (kk > 0u) {
        nAfter = surf[i * S + (kk - 1u)].z;
    }
    if (s.w > 0.5) {
        nAfter = -nBefore;
    }
    if (s.x != 0.0) {
        let phi = (nAfter - nBefore) / s.x;
        *pu = (nBefore * (*pu) - (*py) * phi) / nAfter;
    } else if (s.w < 0.5) {
        *pu = nBefore * (*pu) / nAfter;
    }
}

fn finite(v: f32) -> bool {
    // WGSL has no isFinite: NaN fails the self-comparison and infinity fails
    // the magnitude bound.
    return v == v && abs(v) <= 3.402823466e38;
}

@compute @workgroup_size(64)
fn main(@builtin(global_invocation_id) gid: vec3<u32>) {
    let i = gid.x;
    if (i >= params.n) {
        return;
    }
    let S = params.s;
    var y: f32 = 1.0;
    var u: f32 = 0.0;
    var track: f32 = 0.0;
    var nPrev: f32 = 1.0;

    // The last vertex and the last surface that is not a bare image plane.
    var lastY: f32 = 1.0;
    var lastU: f32 = 0.0;
    var lastN: f32 = 1.0;
    var bflY: f32 = 1.0;
    var bflU: f32 = 0.0;
    var haveBFL: bool = false;

    for (var k: u32 = 0u; k < S; k = k + 1u) {
        let s = surf[i * S + k];
        let R = s.x;
        let t = s.y;
        let reflect = s.w;
        var nAfter = s.z;
        if (reflect > 0.5) {
            nAfter = -nPrev;
        }
        if (R != 0.0) {
            let phi = (nAfter - nPrev) / R;
            u = (nPrev * u - y * phi) / nAfter;
        } else if (reflect < 0.5) {
            u = nPrev * u / nAfter;
        }
        lastY = y;
        lastU = u;
        lastN = nAfter;
        // A bare image plane (flat, zero thickness) is not where the back
        // focus is measured from.
        if (R != 0.0 || t != 0.0) {
            bflY = y;
            bflU = u;
            haveBFL = true;
        }
        if (k + 1u < S) {
            y = y + t * u;
            track = track + t;
        }
        nPrev = nAfter;
    }

    // Entrance pupil: the stop is the aperture, so its image through the front
    // group is the entrance pupil. Two backward traces give its position and
    // the radius of the ray that grazes the stop rim.
    var epd: f32 = 0.0;
    var pupilZ: f32 = 0.0;
    let stopIdx = i32(stop[i].x);
    let stopR = stop[i].y;
    if (stopIdx > 0 && stopR > 0.0) {
        var py: f32 = 0.0;
        var pu: f32 = 1.0;
        for (var kk: i32 = stopIdx - 1; kk >= 0; kk = kk - 1) {
            pupilBackward(i, u32(kk), S, &py, &pu);
        }
        if (abs(pu) > 1e-15) {
            pupilZ = -py / pu;
            var qy: f32 = stopR;
            var qu: f32 = 0.0;
            for (var kk: i32 = stopIdx - 1; kk >= 0; kk = kk - 1) {
                pupilBackward(i, u32(kk), S, &qy, &qu);
            }
            epd = 2.0 * abs(qy + qu * pupilZ);
        }
    }

    var efl: f32 = 0.0;
    var bfd: f32 = 0.0;
    var status: f32 = 1.0;
    if (abs(lastU) > 1e-15) {
        efl = -1.0 / (lastN * lastU);
        if (haveBFL && abs(bflU) > 1e-15) {
            bfd = -bflY / bflU;
            if (!finite(efl) || !finite(bfd) || !finite(track)) {
                status = 0.0;
            }
        } else {
            status = 0.0;
        }
    } else {
        status = 0.0;
    }
    out[2u * i] = vec4<f32>(efl, bfd, track, status);
    out[2u * i + 1u] = vec4<f32>(epd, pupilZ, 0.0, 0.0);
}
`

// ParaxialSurface is one surface of a paraxial system: the radius the paraxial
// trace uses (0 = flat), the thickness after it, the refractive index before
// the next surface, and whether it reflects.
type ParaxialSurface struct {
	Radius    float64
	Thickness float64
	Index     float64
	Reflect   bool
}

// ParaxialSystem is one prescription: its surfaces and, when the document has a
// physical stop, the stop surface's index and semi-diameter. Stop < 0 (or a
// zero radius) leaves the entrance pupil unmeasured, which is what a virtual
// pupil document expects.
type ParaxialSystem struct {
	Surfaces   []ParaxialSurface
	Stop       int
	StopRadius float64
}

// ParaxialOutput is one system's paraxial state. Valid is false when the trace
// produced no finite focal length (a non-converging or degenerate system).
type ParaxialOutput struct {
	EFL    float64
	BFD    float64
	Track  float64
	EPD    float64
	PupilZ float64
	Valid  bool
}

// Paraxial traces a batch of systems of equal surface count on the device and
// returns one result per system. It is the first kernel of the GPU path and its
// only job is to show that the optical arithmetic survives f32: the caller
// compares it against internal/paraxial before trusting any later stage.
func (d *Device) Paraxial(systems []ParaxialSystem) ([]ParaxialOutput, error) {
	if d == nil || d.device == nil {
		return nil, fmt.Errorf("paraxial: no GPU device (the CPU path has no kernel)")
	}
	n := len(systems)
	if n == 0 {
		return nil, nil
	}
	s := len(systems[0].Surfaces)
	if s == 0 {
		return nil, fmt.Errorf("paraxial: empty system")
	}
	for i := range systems {
		if len(systems[i].Surfaces) != s {
			return nil, fmt.Errorf("paraxial: system %d has %d surfaces, want %d", i, len(systems[i].Surfaces), s)
		}
	}

	surfData := make([]float32, n*s*4)
	stopData := make([]float32, n*4)
	for i := range systems {
		for k := range systems[i].Surfaces {
			o := (i*s + k) * 4
			surfData[o] = float32(systems[i].Surfaces[k].Radius)
			surfData[o+1] = float32(systems[i].Surfaces[k].Thickness)
			surfData[o+2] = float32(systems[i].Surfaces[k].Index)
			if systems[i].Surfaces[k].Reflect {
				surfData[o+3] = 1
			}
		}
		stopData[i*4] = float32(systems[i].Stop)
		stopData[i*4+1] = float32(systems[i].StopRadius)
	}

	dev := d.device
	surfBytes := uint64(len(surfData) * 4)
	stopBytes := uint64(len(stopData) * 4)
	outBytes := uint64(n * 32)

	surfBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "paraxial-surfaces", Size: surfBytes, Usage: wgpu.BufferUsageStorage | wgpu.BufferUsageCopyDst})
	if err != nil {
		return nil, err
	}
	defer surfBuf.Release()
	outBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "paraxial-out", Size: outBytes, Usage: wgpu.BufferUsageStorage | wgpu.BufferUsageCopySrc})
	if err != nil {
		return nil, err
	}
	defer outBuf.Release()
	readBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "paraxial-read", Size: outBytes, Usage: wgpu.BufferUsageMapRead | wgpu.BufferUsageCopyDst})
	if err != nil {
		return nil, err
	}
	defer readBuf.Release()
	paramsBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "paraxial-params", Size: 16, Usage: wgpu.BufferUsageUniform | wgpu.BufferUsageCopyDst})
	if err != nil {
		return nil, err
	}
	defer paramsBuf.Release()
	stopBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "paraxial-stop", Size: stopBytes, Usage: wgpu.BufferUsageStorage | wgpu.BufferUsageCopyDst})
	if err != nil {
		return nil, err
	}
	defer stopBuf.Release()

	upload := func(buf *wgpu.Buffer, v any, size uint64) error {
		return dev.Queue().WriteBuffer(buf, 0, unsafeBytes(v, size))
	}
	if err := upload(surfBuf, surfData, surfBytes); err != nil {
		return nil, err
	}
	if err := upload(stopBuf, stopData, stopBytes); err != nil {
		return nil, err
	}
	params := []uint32{uint32(n), uint32(s), 0, 0}
	if err := upload(paramsBuf, params, 16); err != nil {
		return nil, err
	}

	shader, err := dev.CreateShaderModule(&wgpu.ShaderModuleDescriptor{Label: "paraxial", WGSL: paraxialWGSL})
	if err != nil {
		return nil, err
	}
	defer shader.Release()
	layout, err := dev.CreateBindGroupLayout(&wgpu.BindGroupLayoutDescriptor{Entries: []gputypes.BindGroupLayoutEntry{
		{Binding: 0, Visibility: wgpu.ShaderStageCompute, Buffer: &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeUniform}},
		{Binding: 1, Visibility: wgpu.ShaderStageCompute, Buffer: &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeReadOnlyStorage}},
		{Binding: 2, Visibility: wgpu.ShaderStageCompute, Buffer: &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeReadOnlyStorage}},
		{Binding: 3, Visibility: wgpu.ShaderStageCompute, Buffer: &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeStorage}},
	}})
	if err != nil {
		return nil, err
	}
	defer layout.Release()
	pl, err := dev.CreatePipelineLayout(&wgpu.PipelineLayoutDescriptor{BindGroupLayouts: []*wgpu.BindGroupLayout{layout}})
	if err != nil {
		return nil, err
	}
	defer pl.Release()
	pipe, err := dev.CreateComputePipeline(&wgpu.ComputePipelineDescriptor{Label: "paraxial", Layout: pl, Module: shader, EntryPoint: "main"})
	if err != nil {
		return nil, err
	}
	defer pipe.Release()
	bg, err := dev.CreateBindGroup(&wgpu.BindGroupDescriptor{Layout: layout, Entries: []wgpu.BindGroupEntry{
		{Binding: 0, Buffer: paramsBuf, Size: 16},
		{Binding: 1, Buffer: surfBuf, Size: surfBytes},
		{Binding: 2, Buffer: stopBuf, Size: stopBytes},
		{Binding: 3, Buffer: outBuf, Size: outBytes},
	}})
	if err != nil {
		return nil, err
	}
	defer bg.Release()

	enc, err := dev.CreateCommandEncoder(&wgpu.CommandEncoderDescriptor{Label: "paraxial"})
	if err != nil {
		return nil, err
	}
	pass, err := enc.BeginComputePass(&wgpu.ComputePassDescriptor{Label: "paraxial"})
	if err != nil {
		return nil, err
	}
	pass.SetPipeline(pipe)
	pass.SetBindGroup(0, bg, nil)
	pass.Dispatch(uint32((n+63)/64), 1, 1)
	pass.End()
	enc.CopyBufferToBuffer(outBuf, 0, readBuf, 0, outBytes)
	cmdBuf, err := enc.Finish()
	if err != nil {
		return nil, err
	}
	if _, err := dev.Queue().Submit(cmdBuf); err != nil {
		return nil, err
	}
	ctx, cancel := d.mapContext()
	defer cancel()
	if err := readBuf.Map(ctx, wgpu.MapModeRead, 0, outBytes); err != nil {
		return nil, err
	}
	defer readBuf.Unmap()
	rng, err := readBuf.MappedRange(0, outBytes)
	if err != nil {
		return nil, err
	}
	raw := unsafe.Slice((*float32)(unsafe.Pointer(&rng.Bytes()[0])), n*8)
	res := make([]ParaxialOutput, n)
	for i := range res {
		res[i] = ParaxialOutput{
			EFL:    float64(raw[i*8]),
			BFD:    float64(raw[i*8+1]),
			Track:  float64(raw[i*8+2]),
			EPD:    float64(raw[i*8+4]),
			PupilZ: float64(raw[i*8+5]),
			Valid:  raw[i*8+3] > 0.5 && !math.IsNaN(float64(raw[i*8])),
		}
	}
	return res, nil
}

// unsafeBytes views a typed slice as bytes for Buffer uploads.
func unsafeBytes(v any, size uint64) []byte {
	switch s := v.(type) {
	case []float32:
		return unsafe.Slice((*byte)(unsafe.Pointer(&s[0])), size)
	case []uint32:
		return unsafe.Slice((*byte)(unsafe.Pointer(&s[0])), size)
	default:
		panic("unsafeBytes: unsupported type")
	}
}
