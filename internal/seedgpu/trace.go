package seedgpu

import (
	"fmt"
	"math"
	"unsafe"

	"github.com/gogpu/gputypes"
	"github.com/gogpu/wgpu"
)

// traceWGSL traces a polar grid of real rays through a spherical system and
// reports the spot RMS at the image plane plus the beam height at every surface.
// It is the ray-gate counterpart of the paraxial kernel: the seed's score stage
// traced on the device, with the pupil fixed (a virtual entrance pupil needs no
// dynamic-pupil iteration).
//
// It never clips on a clear aperture. The seed does not gate on diameters — an
// aperture should open to whatever the beam needs — so the heights it reports are
// the envelope an auto aperture is sized to, and the edge gate is evaluated at
// that footprint rather than at the document's nominal diameter.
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
    pad0: f32,
    ax: f32,
    ay: f32,
    cx: f32,
    cy: f32,
    ct: f32,
    st: f32,
    targetH: f32,
};

@group(0) @binding(0) var<uniform> P: Params;
@group(0) @binding(1) var<storage, read> surf: array<vec4<f32>>;
@group(0) @binding(2) var<storage, read_write> heights: array<f32>;
@group(0) @binding(3) var<storage, read_write> out: array<vec4<f32>>;
@group(0) @binding(4) var<storage, read> dirs: array<vec4<f32>>;
@group(0) @binding(5) var<storage, read_write> aims: array<f32>;

var<private> hits: array<vec2<f32>, 65>;
var<private> hmax: array<f32, 24>;

// START_Z is the launch plane of every grid ray: far enough in front that even
// a deeply concave first surface (its cap can bulge tens of millimetres toward
// the object) is still ahead of it. The pupil plane may lie *inside* the lens
// (a camera stop's entrance pupil does), and a ray must enter through the front
// group, so each grid ray starts on the line through its pupil point.
const START_Z: f32 = -100.0;

fn startPoint(p: vec3<f32>, pupilZ: f32, d: vec3<f32>) -> vec3<f32> {
    let t = (pupilZ - START_Z) / max(d.z, 0.05);
    return vec3<f32>(p.x - t * d.x, p.y - t * d.y, START_Z);
}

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
    let t2 = -b + sq;
    // The optical surface is the sphere's cap around the vertex, so the root is
    // the one whose hit lies closest to the vertex plane — the smaller t for a
    // convex surface, the larger one for a concave surface. The smallest
    // positive t lands on the far side of a concave sphere, 2|R| away.
    var best: f32 = -1.0;
    var bestZ: f32 = 1e30;
    if (t1 >= -1e-9) {
        best = t1;
        bestZ = abs(o.z + t1 * d.z - z);
    }
    if (t2 >= -1e-9) {
        let z2 = abs(o.z + t2 * d.z - z);
        if (best < 0.0 || z2 < bestZ) {
            best = t2;
        }
    }
    return best;
}

// Hit is one ray's outcome: its height at the image plane, or ok = false when the
// trace broke down (a miss, a did-not-converge sphere or total internal
// reflection).
struct Hit {
    p: vec2<f32>,
    ok: bool,
};

// traceOne follows one ray through the surfaces of the sample at base. It never
// clips: the seed does not gate on clear apertures, so the beam height it records
// is what an auto aperture would have to open to.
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
        let tHit = intersectSphere(o, d, z, R);
        if (tHit < 0.0) {
            res.ok = false;
            res.p = vec2<f32>(f32(k) + 1.0, 0.0);
            return res;
        }
        o = o + d * tHit;
        // The beam envelope: the largest radial height the grid reaches at this
        // surface. The aperture is derived from it later, never gated here.
        let h = length(vec2<f32>(o.x, o.y));
        if (h > hmax[k]) {
            hmax[k] = h;
        }
        if (k + 1u == s) {
            break;
        }
        var nrm = vec3<f32>(0.0, 0.0, 1.0);
        if (R != 0.0) {
            nrm = normalize(o - vec3<f32>(0.0, 0.0, z + R));
        }
        // Refraction inline, in the vector form of Snell's law. cosi is
        // −d·n with n oriented against the incident ray, so it is positive;
        // taking d·n itself inverts the sign of the normal term and roughly
        // doubles the bending.
        var nn = nrm;
        var cosi = -dot(d, nn);
        if (cosi < 0.0) {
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

// traceChief is the lenient chief trace the CPU measures a field with: a missed
// surface is skipped (the ray continues to the next one without refracting),
// exactly as internal/ray does for a Lenient ray. The grid stays strict — the
// CPU's pupil grid ends a ray at a miss — but the field's *height* and its aim
// are read from this ray, so a kernel that failed the chief where the CPU skips
// the surface reported a height the CPU never sees.
fn traceChief(o0: vec3<f32>, d0: vec3<f32>, base: u32, s: u32) -> Hit {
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
        let tHit = intersectSphere(o, d, z, R);
        if (tHit < 0.0) {
            // The lenient skip: no hit, no refraction, no transfer — the ray
            // carries on to the next surface from where it is.
            z = z + t;
            continue;
        }
        o = o + d * tHit;
        if (k + 1u == s) {
            break;
        }
        var nrm = vec3<f32>(0.0, 0.0, 1.0);
        if (R != 0.0) {
            nrm = normalize(o - vec3<f32>(0.0, 0.0, z + R));
        }
        var nn = nrm;
        var cosi = -dot(d, nn);
        if (cosi < 0.0) {
            nn = -nn;
            cosi = -cosi;
        }
        let eta = n1 / n2;
        let kk = 1.0 - eta * eta * (1.0 - cosi * cosi);
        if (kk < 0.0) {
            // Total internal reflection: the lenient engine reflects 100 %; a
            // chief that must reflect here is not a camera chief, so report the
            // failure rather than invent one.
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

// gridAt traces the whole pupil grid at one field direction, resetting the beam
// envelope. It returns (sumX, sumY, count) of the rays that reached the image
// plane, and leaves the surviving hits in hits[] for the caller's RMS.
fn gridAt(d: vec3<f32>, pupilZ: f32, base: u32) -> vec3<f32> {
    for (var k: u32 = 0u; k < P.s; k = k + 1u) {
        hmax[k] = 0.0;
    }
    var count: u32 = 0u;
    var sumX: f32 = 0.0;
    var sumY: f32 = 0.0;
    let total: u32 = 1u + P.rings * P.spokes;
    for (var g: u32 = 0u; g < total; g = g + 1u) {
        var px: f32 = 0.0;
        var py: f32 = 0.0;
        if (g > 0u) {
            let ring = (g - 1u) / P.spokes + 1u;
            let spoke = (g - 1u) % P.spokes;
            let f = f32(ring) / f32(P.rings);
            let th = 6.28318530718 * f32(spoke) / f32(P.spokes);
            // The vignetted-pupil ellipse: semi-axes ax/ay, rotated by ct/st,
            // centred on (cx, cy). The axial field of a document with no
            // vignetting samples a full circle.
            let ex = P.ax * f * cos(th);
            let ey = P.ay * f * sin(th);
            px = P.cx + ex * P.ct - ey * P.st;
            py = P.cy + ex * P.st + ey * P.ct;
        }
        let hit = traceOne(startPoint(vec3<f32>(px, py, pupilZ), pupilZ, d), d, base, P.s);
        if (hit.ok) {
            hits[count] = hit.p;
            sumX = sumX + hit.p.x;
            sumY = sumY + hit.p.y;
            count = count + 1u;
        }
    }
    return vec3<f32>(sumX, sumY, f32(count));
}

@compute @workgroup_size(32)
fn main(@builtin(global_invocation_id) gid: vec3<u32>) {
    let i = gid.x;
    if (i >= P.n) {
        return;
    }
    let base = i * P.s;
    var dv = dirs[i];
    var d = normalize(vec3<f32>(dv.x, dv.y, dv.z));
    // The caller's field direction, kept so the aim correction can be reported:
    // how much the direction had to move to land the field on the declared
    // height is the honest measure of whether this prescription forms it.
    let dAsked = d;
    // The pupil plane is per sample: the virtual entrance pupil's axial position
    // is a sampled variable, so two samples do not share a pupil plane.
    let pupilZ = dv.w;
    // aims[i] is the linear aim scale the kernel applied (1 = the caller's
    // direction). It is the ratio of the y components of the asked and the aimed
    // direction, which is the same factor for an on-axis sphere system.
    aims[i] = 1.0;
    var converged: f32 = 0.0;
    if (P.targetH > 0.0) {
        // The aim drives the *chief* ray onto the declared height — the CPU's
        // aimFieldAngle does the same — while the height the caller gates on is
        // the grid *centroid* (the CPU's Result.ImageHeight). A comatic field
        // puts its chief several percent away from its centroid, so mixing the
        // two measures made the two paths disagree on the field; they are kept
        // apart here: aim the chief, report the centroid.
        for (var it: u32 = 0u; it < 8u; it = it + 1u) {
            let c = traceChief(startPoint(vec3<f32>(0.0, 0.0, pupilZ), pupilZ, d), d, base, P.s);
            if (!c.ok || abs(c.p.y) < 1e-4) {
                break;
            }
            if (abs(c.p.y - P.targetH) <= 0.001 * P.targetH) {
                converged = 1.0;
                break;
            }
            let scale = P.targetH / c.p.y;
            if (abs(scale) < 0.02 || abs(scale) > 50.0) {
                break;
            }
            let aimed = normalize(vec3<f32>(d.x, d.y * scale, d.z));
            // Take the step when the chief still reaches the image plane there,
            // exactly as chief.aimFieldAngle does: the CPU's aim probes the
            // chief alone, and a rim probe here stopped the step on the wide
            // fields the seed exists to find (the aim stayed at the paraxial
            // angle, the field missed its height, and the sample was deferred for
            // no reason the CPU recognised). Whether the bundle survives is the
            // grid trace's verdict at the final angle, not the aim's.
            if (!traceChief(startPoint(vec3<f32>(0.0, 0.0, pupilZ), pupilZ, aimed), aimed, base, P.s).ok) {
                break;
            }
            d = aimed;
        }
        // A blocked chief or an absurd angle change leaves the caller's
        // direction; the achieved centroid is reported for the caller to judge.
    }
    // The aim probes ran at other angles; their footprint is not the field's,
    // so the measurement starts here.
    let g = gridAt(d, pupilZ, base);
    let cnt = u32(g.z);
    // The field's height is the lenient chief's hit, as the CPU's
    // Result.ImageHeight is; the grid below is the score/envelope measurement.
    let chief = traceChief(startPoint(vec3<f32>(0.0, 0.0, pupilZ), pupilZ, d), d, base, P.s);
    let chiefH = select(-1.0, chief.p.y, chief.ok);
    if (P.targetH > 0.0 && abs(d.y) > 1e-6) {
        aims[i] = dAsked.y / d.y;
    }
    var rms: f32 = 0.0;
    var imageH: f32 = -1.0;
    if (cnt > 0u) {
        let cx = g.x / g.z;
        let cy = g.y / g.z;
        var sum: f32 = 0.0;
        for (var k: u32 = 0u; k < cnt; k = k + 1u) {
            let dx = hits[k].x - cx;
            let dy = hits[k].y - cy;
            sum = sum + dx * dx + dy * dy;
        }
        rms = sqrt(sum / g.z);
        // The CPU's Result.ImageHeight is the chief ray's hit at the reference
        // surface (buildResult overwrites the grid centroid with it) and falls
        // back to the centroid when the chief did not reach it; its height gate
        // reads that number, so the kernel reports the same one.
        imageH = select(cy, chiefH, chiefH != -1.0);
    }
    for (var k: u32 = 0u; k < P.s; k = k + 1u) {
        heights[i * P.s + k] = hmax[k];
    }
    // w is the grid centroid's height at the image plane (-1 when no ray
    // reached it), which the caller checks against the declared image height.
    out[2u * i] = vec4<f32>(rms, f32(cnt), converged, imageH);
    // The sums and the aimed angle are the parity diagnostic: the CPU's own grid
    // exposes the same numbers, so two grids that disagree can be told apart
    // from two grids that are merely weighted differently.
    let angle = atan2(d.y, d.z) * 57.29577951308232;
    out[2u * i + 1u] = vec4<f32>(g.x, g.y, angle, select(0.0, 1.0, chiefH != -1.0));
}
`

// TraceSystem is one prescription for the real-ray grid: on-axis spheres or
// flats in system order, the field's chief direction, and the pupil plane.
// The plane is per system because the virtual entrance pupil's axial position
// is one of the sampled variables.
type TraceSystem struct {
	Surfaces []TraceSurface
	Dir      [3]float64
	PupilZ   float64
}

// TraceSurface is a surface as the ray tracer sees it: radius (0 = flat),
// thickness after it, and refractive index after it. There is deliberately no
// diameter: the grid never clips, so an aperture cannot reject a sample.
type TraceSurface struct {
	Radius    float64
	Thickness float64
	Index     float64
}

// TracePupil is the fixed pupil the grid starts from. It is an ellipse because a
// field's `vignetting` samples one: ScaleX/ScaleY are 1 − compression, OffsetX/
// OffsetY put the ellipse centre off the nominal pupil centre, and Tangent
// rotates it. A zero Scale means the full radius (no compression), which is the
// axial-field case.
type TracePupil struct {
	Radius  float64
	ScaleX  float64
	ScaleY  float64
	OffsetX float64
	OffsetY float64
	Tangent float64
}

// TraceOptions describe the fixed pupil grid: the pupil and the grid size. The
// field direction is per system, because each sample focuses at its own image
// distance and the chief ray follows it.
type TraceOptions struct {
	Pupil  TracePupil
	Rings  int
	Spokes int
	// TargetHeight aims the field: the chief ray is traced once at the caller's
	// direction and the angle is rescaled so the chief lands at this image
	// height (mm). 0 leaves the direction alone (the axial field).
	TargetHeight float64
}

// TraceResult is one sample's ray verdict: the spot RMS at the image plane, how
// many grid rays survived, and the beam height at every surface.
type TraceResult struct {
	RMS       float64
	Surviving int
	Total     int
	// Heights is the largest radial height the grid reaches at each surface: the
	// beam envelope an auto aperture is sized to. It is taken from every ray that
	// reached the surface, including rays that fail further on.
	Heights []float64
	// ImageHeight is the grid centroid's height at the image plane, after aiming
	// the field at TargetHeight when that was possible: the CPU's image-height
	// gate reads the centroid of its pupil grid, which a comatic field puts
	// several percent away from its chief ray. -1 when no grid ray reached the
	// image plane.
	ImageHeight float64
	// Aimed reports whether the field aim converged on TargetHeight. The CPU's
	// own solution carries the same flag (chief.FieldSolution.Resolved), and the
	// outermost-field gate reads it.
	Aimed bool
	// Aim is the scale the kernel applied to the field direction to land the
	// centroid on TargetHeight (1 = the caller's direction was kept). It is a
	// diagnostic: the *size* of a successful correction says nothing about
	// whether the prescription forms the field (the CPU's aim accepts large
	// ones), while a correction that failed to converge shows up as ImageHeight
	// missing TargetHeight.
	Aim float64
	// ChiefReached reports the centre ray's survival: the CPU's
	// Result.ChiefRayReached, which the outermost-field gate reads.
	ChiefReached bool
	// SumX, SumY and AngleDeg are the parity diagnostic against the CPU's own
	// grid: the raw image-position sums and the aimed field angle (degrees).
	SumX, SumY float64
	AngleDeg   float64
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
			// surf.w is free now that the kernel does not clip on diameters.
			surfData[o+3] = 0
		}
	}

	dev := d.device
	surfBytes := uint64(len(surfData) * 4)
	heightBytes := uint64(n * s * 4)
	outBytes := uint64(n * 32)
	surfBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "trace-surf", Size: surfBytes, Usage: wgpu.BufferUsageStorage | wgpu.BufferUsageCopyDst})
	if err != nil {
		return nil, err
	}
	defer surfBuf.Release()
	heightBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "trace-heights", Size: heightBytes, Usage: wgpu.BufferUsageStorage | wgpu.BufferUsageCopySrc})
	if err != nil {
		return nil, err
	}
	defer heightBuf.Release()
	outBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "trace-out", Size: outBytes, Usage: wgpu.BufferUsageStorage | wgpu.BufferUsageCopySrc})
	if err != nil {
		return nil, err
	}
	defer outBuf.Release()
	aimBytes := uint64(n * 4)
	aimBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "trace-aims", Size: aimBytes, Usage: wgpu.BufferUsageStorage | wgpu.BufferUsageCopySrc})
	if err != nil {
		return nil, err
	}
	defer aimBuf.Release()
	// One read-back buffer holds the heights, then the per-sample verdict, then
	// the aim corrections, so a single map covers the whole batch.
	readBytes := heightBytes + outBytes + aimBytes
	readBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "trace-read", Size: readBytes, Usage: wgpu.BufferUsageMapRead | wgpu.BufferUsageCopyDst})
	if err != nil {
		return nil, err
	}
	defer readBuf.Release()
	dirData := make([]float32, n*4)
	for i := range systems {
		dirData[i*4] = float32(systems[i].Dir[0])
		dirData[i*4+1] = float32(systems[i].Dir[1])
		dirData[i*4+2] = float32(systems[i].Dir[2])
		dirData[i*4+3] = float32(systems[i].PupilZ)
	}
	dirBytes := uint64(len(dirData) * 4)
	dirBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "trace-dirs", Size: dirBytes, Usage: wgpu.BufferUsageStorage | wgpu.BufferUsageCopyDst})
	if err != nil {
		return nil, err
	}
	defer dirBuf.Release()
	paramsBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "trace-params", Size: 48, Usage: wgpu.BufferUsageUniform | wgpu.BufferUsageCopyDst})
	if err != nil {
		return nil, err
	}
	defer paramsBuf.Release()

	if err := dev.Queue().WriteBuffer(surfBuf, 0, floatsToBytes(surfData)); err != nil {
		return nil, err
	}
	if err := dev.Queue().WriteBuffer(dirBuf, 0, floatsToBytes(dirData)); err != nil {
		return nil, err
	}
	p := opts.Pupil
	ax, ay := p.Radius, p.Radius
	if p.ScaleX > 0 {
		ax *= p.ScaleX
	}
	if p.ScaleY > 0 {
		ay *= p.ScaleY
	}
	theta := math.Atan(p.Tangent)
	params := make([]byte, 48)
	binaryPutU32(params[0:], uint32(n))
	binaryPutU32(params[4:], uint32(s))
	binaryPutU32(params[8:], uint32(opts.Rings))
	binaryPutU32(params[12:], uint32(opts.Spokes))
	binaryPutF32(params[16:], 0) // pad0: the pupil plane is per system (dirs.w)
	binaryPutF32(params[20:], float32(ax))
	binaryPutF32(params[24:], float32(ay))
	binaryPutF32(params[28:], float32(p.OffsetX))
	binaryPutF32(params[32:], float32(p.OffsetY))
	binaryPutF32(params[36:], float32(math.Cos(theta)))
	binaryPutF32(params[40:], float32(math.Sin(theta)))
	binaryPutF32(params[44:], float32(opts.TargetHeight))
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
		{Binding: 3, Visibility: wgpu.ShaderStageCompute, Buffer: &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeStorage}},
		{Binding: 4, Visibility: wgpu.ShaderStageCompute, Buffer: &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeReadOnlyStorage}},
		{Binding: 5, Visibility: wgpu.ShaderStageCompute, Buffer: &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeStorage}},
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
		{Binding: 2, Buffer: heightBuf, Size: heightBytes},
		{Binding: 3, Buffer: outBuf, Size: outBytes},
		{Binding: 4, Buffer: dirBuf, Size: dirBytes},
		{Binding: 5, Buffer: aimBuf, Size: aimBytes},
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
	enc.CopyBufferToBuffer(heightBuf, 0, readBuf, 0, heightBytes)
	enc.CopyBufferToBuffer(outBuf, 0, readBuf, heightBytes, outBytes)
	enc.CopyBufferToBuffer(aimBuf, 0, readBuf, heightBytes+outBytes, aimBytes)
	cmdBuf, err := enc.Finish()
	if err != nil {
		return nil, err
	}
	if _, err := dev.Queue().Submit(cmdBuf); err != nil {
		return nil, err
	}
	ctx, cancel := d.mapContext()
	defer cancel()
	if err := readBuf.Map(ctx, wgpu.MapModeRead, 0, readBytes); err != nil {
		return nil, err
	}
	defer readBuf.Unmap()
	rng, err := readBuf.MappedRange(0, readBytes)
	if err != nil {
		return nil, err
	}
	flat := unsafe.Slice((*float32)(unsafe.Pointer(&rng.Bytes()[0])), int(readBytes/4))
	heights := flat[:n*s]
	raw := flat[n*s : n*s+n*8]
	aims := flat[n*s+n*8:]
	res := make([]TraceResult, n)
	for i := range res {
		res[i] = TraceResult{
			RMS:          float64(raw[i*8]),
			Surviving:    int(raw[i*8+1]),
			Total:        1 + opts.Rings*opts.Spokes,
			Heights:      make([]float64, s),
			Aimed:        raw[i*8+2] > 0.5,
			ImageHeight:  float64(raw[i*8+3]),
			SumX:         float64(raw[i*8+4]),
			SumY:         float64(raw[i*8+5]),
			AngleDeg:     float64(raw[i*8+6]),
			ChiefReached: raw[i*8+7] > 0.5,
			Aim:          float64(aims[i]),
		}
		for k := 0; k < s; k++ {
			res[i].Heights[k] = float64(heights[i*s+k])
		}
	}
	return res, nil
}

// gridRayOffsets is the polar grid the kernel traces, in the same order, so a
// test can reproduce it.
func gridRayOffsets(rings, spokes int, p TracePupil) [][2]float64 {
	ax, ay := p.Radius, p.Radius
	if p.ScaleX > 0 {
		ax *= p.ScaleX
	}
	if p.ScaleY > 0 {
		ay *= p.ScaleY
	}
	theta := math.Atan(p.Tangent)
	ct, st := math.Cos(theta), math.Sin(theta)
	out := [][2]float64{{0, 0}}
	for ring := 1; ring <= rings; ring++ {
		f := float64(ring) / float64(rings)
		for spoke := 0; spoke < spokes; spoke++ {
			th := 2 * math.Pi * float64(spoke) / float64(spokes)
			ex := ax * f * math.Cos(th)
			ey := ay * f * math.Sin(th)
			out = append(out, [2]float64{
				p.OffsetX + ex*ct - ey*st,
				p.OffsetY + ex*st + ey*ct,
			})
		}
	}
	return out
}
