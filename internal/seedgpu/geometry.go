package seedgpu

import (
	"fmt"
	"math"
	"unsafe"

	"github.com/gogpu/gputypes"
	"github.com/gogpu/wgpu"
)

// geometryWGSL checks the geometry gates of one config on the device: no
// negative thickness, every airspace inside [minGap, maxGap] (the back focal
// distance is exempt from the ceiling), and every listed glass edge at least
// minEdge. It mirrors seed_gates.go and internal/constraint.sagitta, so the
// screen and the CPU verdict measure the same geometry.
const geometryWGSL = `
struct Params {
    n: u32,
    s: u32,
    edgeN: u32,
    pad0: u32,
    minGap: f32,
    maxGap: f32,
    minEdge: f32,
    pupilR: f32,
    pad1: f32,
    pad2: f32,
    pad3: f32,
    pad4: f32,
};

@group(0) @binding(0) var<uniform> P: Params;
@group(0) @binding(1) var<storage, read> surf: array<vec4<f32>>;
@group(0) @binding(2) var<storage, read> edgeIdx: array<u32>;
@group(0) @binding(3) var<storage, read_write> out: array<vec4<f32>>;

const KIND_NONE: f32 = 0.0;
const KIND_NEGATIVE: f32 = 1.0;
const KIND_GAP: f32 = 2.0;
const KIND_GAPMAX: f32 = 3.0;
const KIND_EDGE: f32 = 4.0;

// sagitta is the surface sag at a semi-diameter: R − copysign(sqrt(R² − h²), R),
// and zero where the surface is flat or the height is outside the sphere.
fn sagitta(c: f32, h: f32) -> f32 {
    if (c == 0.0 || h <= 0.0) {
        return 0.0;
    }
    let R = 1.0 / c;
    let absR = abs(R);
    if (h >= absR) {
        return 0.0;
    }
    let s = sqrt(absR * absR - h * h);
    var signed = s;
    if (R < 0.0) {
        signed = -s;
    }
    return R - signed;
}

@compute @workgroup_size(64)
fn main(@builtin(global_invocation_id) gid: vec3<u32>) {
    let i = gid.x;
    if (i >= P.n) {
        return;
    }
    var violation: f32 = 0.0;
    var kind: f32 = KIND_NONE;
    var where: f32 = 0.0;
    var edgeValue: f32 = 0.0;

    for (var k: u32 = 0u; k < P.s; k = k + 1u) {
        let t = surf[i * P.s + k].y;
        if (t < -1e-9) {
            let v = 1.0 + (-t) / max(P.minGap, 1e-3);
            if (v > violation) {
                violation = v;
                kind = KIND_NEGATIVE;
                where = f32(k);
            }
        }
        if (k + 1u < P.s && t < P.minGap) {
            let v = 1.0 + (P.minGap - t) / max(P.minGap, 1e-3);
            if (v > violation) {
                violation = v;
                kind = KIND_GAP;
                where = f32(k);
            }
        }
        // The airspace before the image plane is the back focal distance and has
        // no ceiling.
        if (P.maxGap > 0.0 && k + 2u < P.s && t > P.maxGap) {
            let v = 1.0 + (t - P.maxGap) / P.maxGap;
            if (v > violation) {
                violation = v;
                kind = KIND_GAPMAX;
                where = f32(k);
            }
        }
    }

    for (var e: u32 = 0u; e < P.edgeN; e = e + 1u) {
        let k = edgeIdx[e];
        if (k + 1u >= P.s) {
            continue;
        }
        let front = surf[i * P.s + k];
        let back = surf[i * P.s + k + 1u];
        var h = min(front.z, back.z) / 2.0;
        if (P.pupilR > h) {
            h = P.pupilR;
        }
        let edge = front.y + sagitta(back.x, h) - sagitta(front.x, h);
        if (e == 0u || edge < edgeValue) {
            edgeValue = edge;
        }
        if (edge < P.minEdge) {
            let v = 1.0 + (P.minEdge - edge) / max(P.minEdge, 1e-3);
            if (v > violation) {
                violation = v;
                kind = KIND_EDGE;
                where = f32(k);
            }
        }
    }

    out[i] = vec4<f32>(violation, kind, where, edgeValue);
}
`

// GeometrySystem is one config's geometry: the surfaces (as curvature,
// thickness and clear diameter) and the surface indices whose glass edge is
// gated (the document's edge_thickness constraints).
type GeometrySystem struct {
	Surfaces []GeometrySurface
	Edges    []int
}

// GeometrySurface is a surface as the geometry gates see it.
type GeometrySurface struct {
	Curvature float64
	Thickness float64
	Diameter  float64
}

// GeometryOptions are the gate limits.
type GeometryOptions struct {
	MinGap      float64
	MaxGap      float64
	MinEdge     float64
	PupilRadius float64
}

// GeometryResult is one config's geometry verdict. Kind is "none", "negative",
// "gap", "gapmax" or "edge"; Surface is the array index that owns the worst
// miss, and EdgeValue is the thinnest gated edge seen.
type GeometryResult struct {
	Violation float64
	Kind      string
	Surface   int
	EdgeValue float64
}

var geometryKinds = []string{"none", "negative", "gap", "gapmax", "edge"}

// Geometry runs the geometry gates on a batch of configs of equal shape.
func (d *Device) Geometry(systems []GeometrySystem, opts GeometryOptions) ([]GeometryResult, error) {
	if d == nil || d.device == nil {
		return nil, fmt.Errorf("geometry: no GPU device (the CPU path has no kernel)")
	}
	n := len(systems)
	if n == 0 {
		return nil, nil
	}
	s := len(systems[0].Surfaces)
	if s == 0 || s > camMaxSurfaces {
		return nil, fmt.Errorf("geometry: %d surfaces, want 1..%d", s, camMaxSurfaces)
	}
	for i := range systems {
		if len(systems[i].Surfaces) != s {
			return nil, fmt.Errorf("geometry: system %d shape differs", i)
		}
	}

	surfData := make([]float32, n*s*4)
	for i := range systems {
		for k := range systems[i].Surfaces {
			o := (i*s + k) * 4
			surfData[o] = float32(systems[i].Surfaces[k].Curvature)
			surfData[o+1] = float32(systems[i].Surfaces[k].Thickness)
			surfData[o+2] = float32(systems[i].Surfaces[k].Diameter)
		}
	}
	edges := systems[0].Edges
	edgeData := make([]uint32, len(edges))
	for i, e := range edges {
		if e < 0 || e >= s {
			return nil, fmt.Errorf("geometry: edge index %d out of range", e)
		}
		edgeData[i] = uint32(e)
	}

	dev := d.device
	surfBytes := uint64(len(surfData) * 4)
	outBytes := uint64(n * 16)
	edgeBytes := uint64(len(edgeData) * 4)
	if edgeBytes == 0 {
		edgeBytes = 4
	}

	surfBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "geom-surf", Size: surfBytes, Usage: wgpu.BufferUsageStorage | wgpu.BufferUsageCopyDst})
	if err != nil {
		return nil, err
	}
	defer surfBuf.Release()
	edgeBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "geom-edges", Size: edgeBytes, Usage: wgpu.BufferUsageStorage | wgpu.BufferUsageCopyDst})
	if err != nil {
		return nil, err
	}
	defer edgeBuf.Release()
	outBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "geom-out", Size: outBytes, Usage: wgpu.BufferUsageStorage | wgpu.BufferUsageCopySrc})
	if err != nil {
		return nil, err
	}
	defer outBuf.Release()
	readBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "geom-read", Size: outBytes, Usage: wgpu.BufferUsageMapRead | wgpu.BufferUsageCopyDst})
	if err != nil {
		return nil, err
	}
	defer readBuf.Release()
	paramsBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "geom-params", Size: 48, Usage: wgpu.BufferUsageUniform | wgpu.BufferUsageCopyDst})
	if err != nil {
		return nil, err
	}
	defer paramsBuf.Release()

	if err := dev.Queue().WriteBuffer(surfBuf, 0, floatsToBytes(surfData)); err != nil {
		return nil, err
	}
	if len(edgeData) > 0 {
		if err := dev.Queue().WriteBuffer(edgeBuf, 0, uintsToBytes(edgeData)); err != nil {
			return nil, err
		}
	}
	params := make([]byte, 48)
	binaryPutU32(params[0:], uint32(n))
	binaryPutU32(params[4:], uint32(s))
	binaryPutU32(params[8:], uint32(len(edgeData)))
	binaryPutF32(params[16:], float32(opts.MinGap))
	binaryPutF32(params[20:], float32(opts.MaxGap))
	binaryPutF32(params[24:], float32(opts.MinEdge))
	binaryPutF32(params[28:], float32(opts.PupilRadius))
	if err := dev.Queue().WriteBuffer(paramsBuf, 0, params); err != nil {
		return nil, err
	}

	shader, err := dev.CreateShaderModule(&wgpu.ShaderModuleDescriptor{Label: "geometry", WGSL: geometryWGSL})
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
	pipe, err := dev.CreateComputePipeline(&wgpu.ComputePipelineDescriptor{Label: "geometry", Layout: pl, Module: shader, EntryPoint: "main"})
	if err != nil {
		return nil, err
	}
	defer pipe.Release()
	bg, err := dev.CreateBindGroup(&wgpu.BindGroupDescriptor{Layout: layout, Entries: []wgpu.BindGroupEntry{
		{Binding: 0, Buffer: paramsBuf, Size: 48},
		{Binding: 1, Buffer: surfBuf, Size: surfBytes},
		{Binding: 2, Buffer: edgeBuf, Size: edgeBytes},
		{Binding: 3, Buffer: outBuf, Size: outBytes},
	}})
	if err != nil {
		return nil, err
	}
	defer bg.Release()

	enc, err := dev.CreateCommandEncoder(&wgpu.CommandEncoderDescriptor{Label: "geometry"})
	if err != nil {
		return nil, err
	}
	pass, err := enc.BeginComputePass(&wgpu.ComputePassDescriptor{Label: "geometry"})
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
	raw := unsafe.Slice((*float32)(unsafe.Pointer(&rng.Bytes()[0])), n*4)
	res := make([]GeometryResult, n)
	for i := range res {
		kind := int(raw[i*4+1])
		if kind < 0 || kind >= len(geometryKinds) {
			kind = 0
		}
		res[i] = GeometryResult{
			Violation: float64(raw[i*4]),
			Kind:      geometryKinds[kind],
			Surface:   int(raw[i*4+2]),
			EdgeValue: float64(raw[i*4+3]),
		}
	}
	return res, nil
}

// The binary helpers keep the params buffer construction explicit: the first
// four fields are u32 and the rest are f32, so a typed slice would need an
// unsafe union.
func binaryPutU32(b []byte, v uint32)  { *(*uint32)(unsafe.Pointer(&b[0])) = v }
func binaryPutF32(b []byte, v float32) { *(*float32)(unsafe.Pointer(&b[0])) = v }

// edgeSagitta is the float64 twin of the WGSL helper, used by the tests.
func edgeSagitta(curvature, semiDiam float64) float64 {
	if curvature == 0 || semiDiam <= 0 {
		return 0
	}
	R := 1 / curvature
	absR := math.Abs(R)
	if semiDiam >= absR {
		return 0
	}
	return R - math.Copysign(math.Sqrt(absR*absR-semiDiam*semiDiam), R)
}
