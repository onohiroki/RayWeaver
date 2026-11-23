package seedgpu

import (
	"fmt"
	"math"
	"unsafe"

	"github.com/gogpu/gputypes"
	"github.com/gogpu/wgpu"
)

// traceWGSL traces a polar grid of real rays through a spherical system and
// reports the spot RMS at the image plane. It is the ray-gate counterpart of the
// paraxial kernel: the seed's throughput/score stage traced on the device, with
// the pupil fixed (a virtual entrance pupil needs no dynamic-pupil iteration).
//
// Conventions follow internal/ray: a sphere's centre sits at the vertex advanced
// by its radius along Z, the normal runs from that centre to the hit, and the
// ray is refracted with the vector form of Snell's law. Surfaces are on-axis
// spheres or flats — a system with decentres, conics or aspheres must stay on
// the CPU, and the caller checks that before dispatching.
const traceWGSL = `
struct Params {
    n: u32,
    s: u32,
    rings: u32,
    spokes: u32,
    pupilZ: f32,
    pupilR: f32,
    dx: f32,
    dy: f32,
    dz: f32,
    pad0: f32,
    pad1: f32,
    pad2: f32,
};

@group(0) @binding(0) var<uniform> P: Params;
@group(0) @binding(1) var<storage, read> surf: array<vec4<f32>>;
@group(0) @binding(2) var<storage, read_write> out: array<vec4<f32>>;

var<private> hits: array<vec2<f32>, 65>;

// intersectSphere returns the ray parameter of the first crossing of the sphere
// whose vertex is at z with radius R (0 = plane), or -1 on a miss.
fn intersectSphere(o: vec3<f32>, d: vec3<f32>, z: f32, R: f32) -> f32 {
    if (R == 0.0) {
        if (d.z == 0.0) {
            return -1.0;
        }
        return (z - o.z) / d.z;
    }
    let c = vec3<f32>(0.0, 0.0, z + R);
    let oc = o - c;
    let b = dot(oc, d);
    let cc = dot(oc, oc) - R * R;
    let disc = b * b - cc;
    if (disc < 0.0) {
        return -1.0;
    }
    let sq = sqrt(disc);
    let t1 = -b - sq;
    if (t1 > 1e-9) {
        return t1;
    }
    if (abs(t1) <= 1e-9) {
        return t1;
    }
    let t2 = -b + sq;
    if (t2 > 1e-9) {
        return t2;
    }
    // A coincident surface: the ray is already on the next sphere at its
    // vertex, where the near root is t≈0 (convex) or the far one is (concave).
    if (abs(t2) <= 1e-9) {
        return t2;
    }
    return -1.0;
}

// refract applies Snell's law in vector form; a total internal reflection returns
// the zero vector, which the caller treats as a blocked ray.

// Hit is one ray's outcome: its height at the image plane, or ok = false when a
// clear aperture blocked it or the trace broke down.
struct Hit {
    p: vec2<f32>,
    ok: bool,
};

// traceOne follows one ray through the surfaces of the sample at base.
fn traceOne(o0: vec3<f32>, d0: vec3<f32>, base: u32, s: u32) -> Hit {
    var o = o0;
    var d = d0;
    var z: f32 = 0.0;
    var n1: f32 = 1.0;
    var res: Hit;
    res.ok = true;
    res.p = vec2<f32>(0.0, 0.0);
    for (var k: u32 = 0u; k < s; k = k + 1u) {
        let sp = surf[base + k];
        let R = sp.x;
        let t = sp.y;
        let n2 = sp.z;
        let diam = sp.w;
        let tHit = intersectSphere(o, d, z, R);
        if (tHit < 0.0) {
            res.ok = false;
            res.p = vec2<f32>(f32(k) + 1.0, 0.0);
            return res;
        }
        o = o + d * tHit;
        if (diam > 0.0 && length(vec2<f32>(o.x, o.y)) > diam / 2.0) {
            res.ok = false;
            res.p = vec2<f32>(-(f32(k) + 1.0), 0.0); // debug: aperture block
            return res;
        }
        if (k + 1u == s) {
            break;
        }
        var nrm = vec3<f32>(0.0, 0.0, 1.0);
        if (R != 0.0) {
            nrm = normalize(o - vec3<f32>(0.0, 0.0, z + R));
        }
        // Refraction inline: an axial ray must stay axial, and a helper call
        // here once returned the mirrored direction, so the arithmetic lives in
        // the loop and is checked by the tracer test.
        var nn = nrm;
        var cosi = dot(d, nn);
        if (cosi > 0.0) {
            nn = -nn;
            cosi = -cosi;
        }
        let eta = n1 / n2;
        let kk = 1.0 - eta * eta * (1.0 - cosi * cosi);
        if (kk < 0.0) {
            res.ok = false;
            return res;
        }
        let next = normalize(eta * d + (eta * cosi - sqrt(kk)) * nn);

        if (length(next) == 0.0) {
            res.ok = false;
            return res;
        }
        d = next;
        z = z + t;
        n1 = n2;
    }
    res.p = vec2<f32>(o.x, o.y);
    return res;
}

@compute @workgroup_size(32)
fn main(@builtin(global_invocation_id) gid: vec3<u32>) {
    let i = gid.x;
    if (i >= P.n) {
        return;
    }
    let base = i * P.s;
    var count: u32 = 0u;
    var sumX: f32 = 0.0;
    var sumY: f32 = 0.0;
    var failAt: f32 = 0.0;
    let total: u32 = 1u + P.rings * P.spokes;
    for (var g: u32 = 0u; g < total; g = g + 1u) {
        var px: f32 = 0.0;
        var py: f32 = 0.0;
        if (g > 0u) {
            let ring = (g - 1u) / P.spokes + 1u;
            let spoke = (g - 1u) % P.spokes;
            let r = P.pupilR * f32(ring) / f32(P.rings);
            let th = 6.28318530718 * f32(spoke) / f32(P.spokes);
            px = r * cos(th);
            py = r * sin(th);
        }
        let o = vec3<f32>(px, py, P.pupilZ);
        let d = vec3<f32>(P.dx, P.dy, P.dz);
        let hit = traceOne(o, d, base, P.s);
        if (!hit.ok && count == 0u && failAt == 0.0) {
            failAt = hit.p.x;
        }
        if (hit.ok) {
            hits[count] = hit.p;
            sumX = sumX + hit.p.x;
            sumY = sumY + hit.p.y;
            count = count + 1u;
        }
    }
    var rms: f32 = 0.0;
    if (count > 0u) {
        let cx = sumX / f32(count);
        let cy = sumY / f32(count);
        var sum: f32 = 0.0;
        for (var k: u32 = 0u; k < count; k = k + 1u) {
            let dx = hits[k].x - cx;
            let dy = hits[k].y - cy;
            sum = sum + dx * dx + dy * dy;
        }
        rms = sqrt(sum / f32(count));
    }
    out[i] = vec4<f32>(rms, f32(count), failAt, 0.0);
}
`

// TraceSystem is one prescription for the real-ray grid: on-axis spheres or
// flats, each with its clear diameter.
type TraceSystem struct {
	Surfaces []TraceSurface
}

// TraceSurface is a surface as the ray tracer sees it: radius (0 = flat),
// thickness after it, refractive index after it, and the clear diameter.
type TraceSurface struct {
	Radius    float64
	Thickness float64
	Index     float64
	Diameter  float64
}

// TraceOptions describe the fixed pupil grid: where the pupil plane sits, its
// radius, the field direction, and the grid size.
type TraceOptions struct {
	PupilZ float64
	PupilR float64
	DirX   float64
	DirY   float64
	DirZ   float64
	Rings  int
	Spokes int
}

// TraceResult is one sample's ray verdict: the spot RMS at the image plane, how
// many grid rays survived, and the grid size.
type TraceResult struct {
	RMS       float64
	Surviving int
	Total     int
	// FailAt is a diagnostic: the surface (positive) or the clear aperture
	// (negative) where the first ray failed when no ray survived. Zero when the
	// grid is alive.
	FailAt float64
}

// Trace runs the grid trace on a batch of prescriptions of equal shape.
func (d *Device) Trace(systems []TraceSystem, opts TraceOptions) ([]TraceResult, error) {
	if d == nil || d.device == nil {
		return nil, fmt.Errorf("trace: no GPU device (the CPU path has no kernel)")
	}
	n := len(systems)
	if n == 0 {
		return nil, nil
	}
	s := len(systems[0].Surfaces)
	if s == 0 || s > camMaxSurfaces {
		return nil, fmt.Errorf("trace: %d surfaces, want 1..%d", s, camMaxSurfaces)
	}
	if opts.Rings <= 0 {
		opts.Rings = 2
	}
	if opts.Spokes <= 0 {
		opts.Spokes = 16
	}
	if total := 1 + opts.Rings*opts.Spokes; total > 65 {
		return nil, fmt.Errorf("trace: %d grid rays, want at most 65", total)
	}
	for i := range systems {
		if len(systems[i].Surfaces) != s {
			return nil, fmt.Errorf("trace: system %d shape differs", i)
		}
	}

	surfData := make([]float32, n*s*4)
	for i := range systems {
		for k := range systems[i].Surfaces {
			o := (i*s + k) * 4
			surfData[o] = float32(systems[i].Surfaces[k].Radius)
			surfData[o+1] = float32(systems[i].Surfaces[k].Thickness)
			surfData[o+2] = float32(systems[i].Surfaces[k].Index)
			surfData[o+3] = float32(systems[i].Surfaces[k].Diameter)
		}
	}

	dev := d.device
	surfBytes := uint64(len(surfData) * 4)
	outBytes := uint64(n * 16)
	surfBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "trace-surf", Size: surfBytes, Usage: wgpu.BufferUsageStorage | wgpu.BufferUsageCopyDst})
	if err != nil {
		return nil, err
	}
	defer surfBuf.Release()
	outBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "trace-out", Size: outBytes, Usage: wgpu.BufferUsageStorage | wgpu.BufferUsageCopySrc})
	if err != nil {
		return nil, err
	}
	defer outBuf.Release()
	readBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "trace-read", Size: outBytes, Usage: wgpu.BufferUsageMapRead | wgpu.BufferUsageCopyDst})
	if err != nil {
		return nil, err
	}
	defer readBuf.Release()
	paramsBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "trace-params", Size: 48, Usage: wgpu.BufferUsageUniform | wgpu.BufferUsageCopyDst})
	if err != nil {
		return nil, err
	}
	defer paramsBuf.Release()

	if err := dev.Queue().WriteBuffer(surfBuf, 0, floatsToBytes(surfData)); err != nil {
		return nil, err
	}
	params := make([]byte, 48)
	binaryPutU32(params[0:], uint32(n))
	binaryPutU32(params[4:], uint32(s))
	binaryPutU32(params[8:], uint32(opts.Rings))
	binaryPutU32(params[12:], uint32(opts.Spokes))
	binaryPutF32(params[16:], float32(opts.PupilZ))
	binaryPutF32(params[20:], float32(opts.PupilR))
	binaryPutF32(params[24:], float32(opts.DirX))
	binaryPutF32(params[28:], float32(opts.DirY))
	binaryPutF32(params[32:], float32(opts.DirZ))
	if err := dev.Queue().WriteBuffer(paramsBuf, 0, params); err != nil {
		return nil, err
	}

	shader, err := dev.CreateShaderModule(&wgpu.ShaderModuleDescriptor{Label: "trace", WGSL: traceWGSL})
	if err != nil {
		return nil, err
	}
	defer shader.Release()
	layout, err := dev.CreateBindGroupLayout(&wgpu.BindGroupLayoutDescriptor{Entries: []gputypes.BindGroupLayoutEntry{
		{Binding: 0, Visibility: wgpu.ShaderStageCompute, Buffer: &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeUniform}},
		{Binding: 1, Visibility: wgpu.ShaderStageCompute, Buffer: &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeReadOnlyStorage}},
		{Binding: 2, Visibility: wgpu.ShaderStageCompute, Buffer: &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeStorage}},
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
	pipe, err := dev.CreateComputePipeline(&wgpu.ComputePipelineDescriptor{Label: "trace", Layout: pl, Module: shader, EntryPoint: "main"})
	if err != nil {
		return nil, err
	}
	defer pipe.Release()
	bg, err := dev.CreateBindGroup(&wgpu.BindGroupDescriptor{Layout: layout, Entries: []wgpu.BindGroupEntry{
		{Binding: 0, Buffer: paramsBuf, Size: 48},
		{Binding: 1, Buffer: surfBuf, Size: surfBytes},
		{Binding: 2, Buffer: outBuf, Size: outBytes},
	}})
	if err != nil {
		return nil, err
	}
	defer bg.Release()

	enc, err := dev.CreateCommandEncoder(&wgpu.CommandEncoderDescriptor{Label: "trace"})
	if err != nil {
		return nil, err
	}
	pass, err := enc.BeginComputePass(&wgpu.ComputePassDescriptor{Label: "trace"})
	if err != nil {
		return nil, err
	}
	pass.SetPipeline(pipe)
	pass.SetBindGroup(0, bg, nil)
	pass.Dispatch(uint32((n+31)/32), 1, 1)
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
	res := make([]TraceResult, n)
	for i := range res {
		res[i] = TraceResult{
			RMS:       float64(raw[i*4]),
			Surviving: int(raw[i*4+1]),
			Total:     1 + opts.Rings*opts.Spokes,
			FailAt:    float64(raw[i*4+2]),
		}
	}
	return res, nil
}

// gridRayOffsets is the polar grid the kernel traces, in the same order, so a
// test can reproduce it.
func gridRayOffsets(rings, spokes int, pupilR float64) [][2]float64 {
	out := [][2]float64{{0, 0}}
	for ring := 1; ring <= rings; ring++ {
		r := pupilR * float64(ring) / float64(rings)
		for spoke := 0; spoke < spokes; spoke++ {
			th := 2 * math.Pi * float64(spoke) / float64(spokes)
			out = append(out, [2]float64{r * math.Cos(th), r * math.Sin(th)})
		}
	}
	return out
}
