package seedgpu

import (
	"fmt"
	"sync"
	"unsafe"

	"github.com/hiroki/rayweaver/internal/types"
)

// MeritKernelReady reports whether the optimization merit ray-trace kernel is
// available. It is separate from KernelReady (the seed screening kernels) so the
// two capabilities do not conflict when branches merge.
const MeritKernelReady = true

// MeritSurface is one on-axis surface for the merit ray-trace kernel. It is a
// flattened, f32-friendly view of types.Surface. Decentered/tilted surfaces are
// not representable here; CanTraceMerit rejects them.
type MeritSurface struct {
	Curvature float64
	Conic     float64
	Thickness float64
	Index     float64 // refractive index after surface (image-side material)
	// Diameter is the clip diameter the merit uses: a fixed diameter, else the
	// fit computed diameter, else max_diameter (types.Surface.ClipDiameter with
	// fixedOnly=false).
	Diameter float64
	Reflect  bool
	Skip     bool // object surface: no intersection, no transfer
	// ExemptAperture ignores this surface's Diameter during the trace
	// (types.TraceOptions.ExemptApertureSurface, optimisation search only).
	ExemptAperture bool
	// Polynomial asphere coefficients A4, A6, ... (index i -> r^(2*i+4)).
	Coeffs []float64
}

// MeritRay is one launched ray in the pupil grid.
type MeritRay struct {
	PupilX, PupilY float64
	Area           float64
	Origin         [3]float64
	Dir            [3]float64
	OPLDelta       float64
}

// MeritResult is one traced ray's outcome, matching the fields optimize/dls
// need to build an IPoint.
type MeritResult struct {
	X, Y      float64
	OPL       float64
	OK        bool
	Intensity float64
	PupilX    float64
	PupilY    float64
	Area      float64
	// Heights is the radial hit height at each surface in system order (local
	// frame). Only valid for surfaces the ray reached (including aperture-clip
	// hits); others are -1.
	Heights []float64
}

// MeritSystem is one prescription and the rays to trace through it. A batch
// shares the surface count and the coefficient cap, but every system carries
// its own surfaces (the finite-difference Jacobian perturbs them) and its own
// launched rays (one grid per field and wavelength).
type MeritSystem struct {
	Surfaces []MeritSurface
	Rays     []MeritRay
}

// CanTraceMerit reports whether the system can be traced by the GPU merit
// kernel. The initial kernel supports on-axis sphere/plane/conic and polynomial
// aspheres only (no decenter/tilt, no phase Fresnel, no Zernike sag). Callers
// fall back to the CPU path when this returns false.
func CanTraceMerit(surfaces []types.Surface) bool {
	return canTraceMerit(surfaces, true)
}

// CanTraceMeritSweep is CanTraceMerit without the glass-path veto. The caller
// must trace with skipGlassPath and confirm the survivors on the CPU; the glass
// sweep uses it when its surfaces carry min_glass_path but the device is still
// wanted as a prefilter.
func CanTraceMeritSweep(surfaces []types.Surface) bool {
	return canTraceMerit(surfaces, false)
}

func canTraceMerit(surfaces []types.Surface, requireGlassPath bool) bool {
	for i := range surfaces {
		s := &surfaces[i]
		if len(s.Decenter) > 0 {
			return false
		}
		if s.Type == types.AsphereZernike || s.Type == types.PhaseFresnel {
			return false
		}
		switch s.Type {
		case "", types.Sphere, types.AspherePolynomial, "object", "image", "asphere", "plane":
			// supported geometric surfaces
		default:
			return false
		}
		if s.Reflects() {
			return false
		}
		if s.Coating != "" {
			// Coating affects intensity; keep CPU path for correctness.
			return false
		}
		if requireGlassPath && (s.MinGlassPath > 0 || s.MaxGlassPath > 0) {
			// The kernel does not model the glass-path (edge-thickness) gate, so
			// a ray it accepts could be one the CPU rejects.
			return false
		}
	}
	return true
}

// FlattenMeritSurfaces converts surfaces to the GPU kernel representation. It
// assumes CanTraceMerit returned true. indices is the refractive index after
// each surface at the trace wavelength (n2 in forward direction).
func FlattenMeritSurfaces(surfaces []types.Surface, indices []float64, traceOpts ...types.TraceOptions) ([]MeritSurface, error) {
	if len(indices) != len(surfaces) {
		return nil, fmt.Errorf("merit trace: index count %d != surface count %d", len(indices), len(surfaces))
	}
	opts := types.TraceOptions{}
	if len(traceOpts) > 0 {
		opts = traceOpts[0]
	}
	out := make([]MeritSurface, len(surfaces))
	for i := range surfaces {
		s := &surfaces[i]
		out[i] = MeritSurface{
			Curvature:      s.Curvature,
			Conic:          s.Conic,
			Thickness:      s.Thickness,
			Index:          indices[i],
			Diameter:       s.ClipDiameter(false, false),
			Reflect:        s.Reflects(),
			Skip:           s.ID == 0 || s.Type == "object",
			ExemptAperture: opts.ExemptApertureSurface != 0 && s.ID == opts.ExemptApertureSurface,
			Coeffs:         append([]float64{}, s.Coefficients...),
		}
	}
	return out, nil
}

const meritMaxCoeffs = 8

// meritWGSL traces pre-launched rays through a batch of on-axis
// spherical/conic/polynomial-asphere systems. It is the geometric hot path for
// optimization exploration (FP32). The CPU remains the reference for
// clean/final results.
const meritWGSL = `
struct Params {
    nRays: u32,          // total rays across the batch
    nSurfs: u32,         // surfaces per system (shared by the batch)
    nSystems: u32,
    skipAperture: u32,
    skipGlassPath: u32,
    maxCoeffs: u32,
    writeHeights: u32,
    allowCrossing: u32,
};

// Surface layout (8 vec4 = 128 bytes, 32 f32), per system, consecutive:
// v0: curvature, conic, thickness, n2
// v1: clipDiameter, flags(reflect=2,skip=4,exemptAperture=8), coeffCount, pad
// v2-v3: coeffs 0-7 (8 f32)
@group(0) @binding(0) var<uniform> P: Params;
@group(0) @binding(1) var<storage, read> surf: array<vec4<f32>>; // nSystems*nSurfs*8
@group(0) @binding(2) var<storage, read> rays: array<vec4<f32>>; // 4 vec4 per ray
@group(0) @binding(3) var<storage, read_write> out: array<vec4<f32>>; // 2 vec4 per ray
@group(0) @binding(4) var<storage, read_write> heights: array<f32>; // nRays*nSurfs

fn surfV(sys: u32, si: u32, row: u32) -> vec4<f32> {
    return surf[(sys * P.nSurfs + si) * 8u + row];
}

fn coeff(sys: u32, si: u32, idx: u32) -> f32 {
    if (idx < 4u) {
        return surfV(sys, si, 2u)[idx];
    }
    return surfV(sys, si, 3u)[idx - 4u];
}

fn sagEval(sys: u32, si: u32, c: f32, conic: f32, coeffCount: u32, h: f32) -> f32 {
    let h2 = h * h;
    var base: f32 = 0.0;
    if (c != 0.0) {
        let disc = 1.0 - (1.0 + conic) * c * c * h2;
        if (disc < 0.0) {
            return bitcast<f32>(0x7FC00000u); // NaN
        }
        base = c * h2 / (1.0 + sqrt(disc));
    }
    var asph: f32 = 0.0;
    // Horner-like accumulation by powers of h2: sum A_{2i+4} * h^(2i+4)
    var pwr: f32 = h2 * h2; // h^4
    for (var i: u32 = 0u; i < coeffCount && i < 8u; i = i + 1u) {
        asph = asph + coeff(sys, si, i) * pwr;
        pwr = pwr * h2;
    }
    return base + asph;
}

fn intersectAsphere(sys: u32, si: u32, origin: vec3<f32>, dir: vec3<f32>, c: f32, conic: f32, coeffCount: u32) -> f32 {
    // Seed from base sphere if available, else t=0.
    var t: f32 = 0.0;
    if (c != 0.0) {
        let R = 1.0 / c;
        let oc = vec3<f32>(origin.x, origin.y, origin.z - R);
        let b = dot(oc, dir);
        let cc = dot(oc, oc) - R * R;
        let disc = b * b - cc;
        if (disc >= 0.0) {
            let sq = sqrt(disc);
            let t1 = -b - sq;
            let t2 = -b + sq;
            // Choose root closest to vertex plane (same rule as CPU). With the
            // optimisation crossing relaxation the vertex-side root is allowed
            // behind the ray (t < 0), matching raymath.IntersectSphereMode.
            var best: f32 = -1e30;
            var bestZ: f32 = 1e30;
            var found = false;
            let z1 = abs(origin.z + t1 * dir.z);
            let z2 = abs(origin.z + t2 * dir.z);
            if (P.allowCrossing != 0u) {
                if (!found || z1 < bestZ) { best = t1; bestZ = z1; found = true; }
                if (!found || z2 < bestZ) { best = t2; bestZ = z2; found = true; }
            } else {
                if (t1 >= -1e-6) { best = t1; bestZ = z1; found = true; }
                if (t2 >= -1e-6 && (!found || z2 < bestZ)) { best = t2; bestZ = z2; found = true; }
            }
            if (found) { t = best; }
        }
    } else {
        if (abs(dir.z) < 1e-12) { return bitcast<f32>(0x7FC00000u); }
        t = -origin.z / dir.z;
        if (coeffCount == 0u) { return t; }
    }

    // Newton iteration in f32.
    for (var it: u32 = 0u; it < 32u; it = it + 1u) {
        let px = origin.x + dir.x * t;
        let py = origin.y + dir.y * t;
        let pz = origin.z + dir.z * t;
        let h = sqrt(px * px + py * py);
        let sag = sagEval(sys, si, c, conic, coeffCount, h);
        if (sag != sag) { return bitcast<f32>(0x7FC00000u); } // NaN
        let f = pz - sag;
        // Derivative df/dt = dir.z - (dsag/dh)*(px*dir.x+py*dir.y)/h
        var dsag: f32 = 0.0;
        if (h > 1e-12) {
            if (c != 0.0) {
                let disc = 1.0 - (1.0 + conic) * c * c * h * h;
                if (disc <= 0.0) { return bitcast<f32>(0x7FC00000u); }
                dsag = c * h / sqrt(disc);
            }
            var pwr: f32 = h * h * h; // h^3
            // d/dh A_i * h^(2i+4) = A_i * (2i+4) * h^(2i+3)
            for (var i: u32 = 0u; i < coeffCount && i < 8u; i = i + 1u) {
                let power = f32(2u * i + 4u);
                dsag = dsag + coeff(sys, si, i) * power * pwr;
                pwr = pwr * h * h;
            }
        }
        let df = dir.z - dsag * (px * dir.x + py * dir.y) / max(h, 1e-12);
        if (abs(df) < 1e-20) { break; }
        let dt = f / df;
        t = t - dt;
        if (abs(dt) < 1e-7) {
            return t;
        }
    }
    // Accept if close enough.
    let px = origin.x + dir.x * t;
    let py = origin.y + dir.y * t;
    let pz = origin.z + dir.z * t;
    let h = sqrt(px * px + py * py);
    let sag = sagEval(sys, si, c, conic, coeffCount, h);
    if (sag == sag && abs(pz - sag) < 1e-5) {
        return t;
    }
    return bitcast<f32>(0x7FC00000u);
}

fn normalAt(sys: u32, si: u32, c: f32, conic: f32, coeffCount: u32, hit: vec3<f32>) -> vec3<f32> {
    let h = sqrt(hit.x * hit.x + hit.y * hit.y);
    if (h < 1e-12) {
        return vec3<f32>(0.0, 0.0, 1.0);
    }
    var dsag: f32 = 0.0;
    if (c != 0.0) {
        let disc = 1.0 - (1.0 + conic) * c * c * h * h;
        if (disc > 0.0) {
            dsag = c * h / sqrt(disc);
        }
    }
    var pwr: f32 = h * h * h;
    for (var i: u32 = 0u; i < coeffCount && i < 8u; i = i + 1u) {
        let power = f32(2u * i + 4u);
        dsag = dsag + coeff(sys, si, i) * power * pwr;
        pwr = pwr * h * h;
    }
    let n = vec3<f32>(-dsag * hit.x / h, -dsag * hit.y / h, 1.0);
    return normalize(n);
}

fn refractDir(d: vec3<f32>, n: vec3<f32>, n1: f32, n2: f32) -> vec4<f32> {
    let cosi = -dot(d, n);
    let eta = n1 / n2;
    let k = 1.0 - eta * eta * (1.0 - cosi * cosi);
    if (k < 0.0) {
        return vec4<f32>(0.0, 0.0, 0.0, -1.0); // TIR
    }
    let t = eta * d + (eta * cosi - sqrt(k)) * n;
    return vec4<f32>(normalize(t), 1.0);
}

@compute @workgroup_size(64)
fn main(@builtin(global_invocation_id) gid: vec3<u32>) {
    let ri = gid.x;
    if (ri >= P.nRays) { return; }
    let r0 = rays[ri * 4u + 0u];
    let r1 = rays[ri * 4u + 1u];
    let r2 = rays[ri * 4u + 2u];
    let r3 = rays[ri * 4u + 3u];
    let sys = u32(r3.x);
    var o = r0.xyz;
    var d = normalize(r1.xyz);
    let pupilX = r2.x;
    let pupilY = r2.y;
    let area = r2.z;
    let oplDelta = r2.w;

    var opl: f32 = 0.0;
    var n1: f32 = 1.0;
    var ok: bool = true;
    var zVertex: f32 = 0.0;
    if (P.writeHeights != 0u) {
        for (var k: u32 = 0u; k < P.nSurfs; k = k + 1u) { heights[ri * P.nSurfs + k] = -1.0; }
    }

    for (var si: u32 = 0u; si < P.nSurfs; si = si + 1u) {
        let sv0 = surfV(sys, si, 0u);
        let sv1 = surfV(sys, si, 1u);
        let c = sv0.x;
        let conic = sv0.y;
        let thick = sv0.z;
        let n2mat = sv0.w;
        let diam = sv1.x;
        let flags = u32(sv1.y);
        let coeffCount = u32(sv1.z);
        let isReflect = (flags & 2u) != 0u;
        let isSkip = (flags & 4u) != 0u;
        // The object surface (ID 0) carries the object distance, not a physical
        // optical surface: CPU tracing records it and moves on without
        // intersecting or transferring. Its thickness can be huge (1e9), which
        // would also destroy the f32 vertex accumulation.
        if (isSkip) {
            zVertex = zVertex + thick;
            continue;
        }

        // Transform to local frame (on-axis: translate by -zVertex).
        var lo = vec3<f32>(o.x, o.y, o.z - zVertex);
        var ld = d;

        var t: f32;
        if (coeffCount == 0u && conic == 0.0) {
            // Sphere/plane fast path.
            if (c == 0.0) {
                if (abs(ld.z) < 1e-12) { ok = false; break; }
                t = -lo.z / ld.z;
            } else {
                let R = 1.0 / c;
                let oc = vec3<f32>(lo.x, lo.y, lo.z - R);
                let bq = dot(oc, ld);
                let cq = dot(oc, oc) - R * R;
                let disc = bq * bq - cq;
                if (disc < 0.0) { ok = false; break; }
                let sq = sqrt(disc);
                let t1 = -bq - sq;
                let t2 = -bq + sq;
                var best: f32 = -1e30;
                var bestZ: f32 = 1e30;
                var found = false;
                let z1 = abs(lo.z + t1 * ld.z);
                let z2 = abs(lo.z + t2 * ld.z);
                if (P.allowCrossing != 0u) {
                    if (z1 < bestZ) { best = t1; bestZ = z1; found = true; }
                    if (z2 < bestZ) { best = t2; bestZ = z2; found = true; }
                } else {
                    if (t1 >= -1e-6) { best = t1; bestZ = z1; found = true; }
                    if (t2 >= -1e-6 && (!found || z2 < bestZ)) { best = t2; bestZ = z2; found = true; }
                }
                if (!found) { ok = false; break; }
                t = best;
            }
        } else {
            t = intersectAsphere(sys, si, lo, ld, c, conic, coeffCount);
            if (t != t) { ok = false; break; }
            if (P.allowCrossing == 0u && t < -1e-6) { ok = false; break; }
        }
        if (P.allowCrossing == 0u && t < -1e-6) { ok = false; break; }

        let hit = lo + ld * t;
        let hh = sqrt(hit.x * hit.x + hit.y * hit.y);
        if (P.writeHeights != 0u) {
            heights[ri * P.nSurfs + si] = hh;
        }

        // Aperture check. Per-surface exemptAperture ignores the diameter
        // (optimisation search's reference/image surface).
        let skipAp = P.skipAperture != 0u || ((flags & 8u) != 0u);
        if (diam > 0.0 && !skipAp) {
            if (hh > diam * 0.5) { ok = false; break; }
        }

        // Normal.
        var nrm = normalAt(sys, si, c, conic, coeffCount, hit);
        var cosi = -dot(ld, nrm);
        if (cosi < 0.0) { nrm = -nrm; cosi = -cosi; }

        if (isReflect) {
            let rd = ld - 2.0 * dot(ld, nrm) * nrm;
            d = normalize(rd);
            opl = opl + n1 * abs(t);
            n1 = -n1;
        } else {
            let rr = refractDir(ld, nrm, n1, n2mat);
            if (rr.w < 0.0) { ok = false; break; }
            opl = opl + n1 * abs(t);
            d = rr.xyz;
            n1 = n2mat;
        }
        // Update global origin (hit point in global frame).
        o = vec3<f32>(hit.x, hit.y, hit.z + zVertex);

        // Advance to next surface vertex frame (on-axis: next vertex is at
        // zVertex + thickness). The ray origin stays at the hit point; only
        // the local frame shifts.
        if (si + 1u < P.nSurfs) {
            zVertex = zVertex + thick;
        }
    }

    // Final OPL adjustment.
    let finalOPL = opl - oplDelta;

    // Write output: 2 vec4 per ray.
    // out0: x, y, opl, ok(1/0)
    // out1: intensity, pupilX, pupilY, area
    var out0 = vec4<f32>(o.x, o.y, finalOPL, 0.0);
    if (ok) { out0.w = 1.0; }
    out[ri * 2u + 0u] = out0;
    out[ri * 2u + 1u] = vec4<f32>(1.0, pupilX, pupilY, area);
}
`

// validateMeritSystems checks the shape a batch must share before it is queued
// for coalescing: every request inside one group must have the same surface
// count, and no surface may exceed the kernel's coefficient cap. A malformed
// request fails on its own instead of taking its coalesced neighbours down.
func validateMeritSystems(systems []MeritSystem) (int, error) {
	if len(systems) == 0 {
		return 0, nil
	}
	nS := len(systems[0].Surfaces)
	if nS == 0 {
		return 0, fmt.Errorf("merit trace: no surfaces")
	}
	for i := range systems {
		if len(systems[i].Surfaces) != nS {
			return 0, fmt.Errorf("merit trace: system %d has %d surfaces, want %d", i, len(systems[i].Surfaces), nS)
		}
		for j := range systems[i].Surfaces {
			if len(systems[i].Surfaces[j].Coeffs) > meritMaxCoeffs {
				return 0, fmt.Errorf("merit trace: system %d surface %d has %d coefficients (max %d)", i, j, len(systems[i].Surfaces[j].Coeffs), meritMaxCoeffs)
			}
		}
	}
	return nS, nil
}

// TraceMeritBatch traces a batch of systems. Concurrent calls are coalesced by
// the device scheduler into one dispatch, which is what amortises the Metal
// submission/read-back cost when the DLS evaluates its Jacobian columns and the
// escape workers run side by side.
func (d *Device) TraceMeritBatch(systems []MeritSystem, skipAperture, skipGlassPath bool) ([][]MeritResult, error) {
	return d.traceMeritBatch(systems, skipAperture, skipGlassPath, true, false)
}

// TraceMeritBatchOptions is TraceMeritBatch with non-physical optimisation
// trace relaxations: allowSurfaceCrossing forwards
// types.TraceOptions.AllowSurfaceCrossing to the kernel.
func (d *Device) TraceMeritBatchOptions(systems []MeritSystem, skipAperture, skipGlassPath, allowSurfaceCrossing bool) ([][]MeritResult, error) {
	return d.traceMeritBatch(systems, skipAperture, skipGlassPath, true, allowSurfaceCrossing)
}

// TraceMeritBatchNoHeights is TraceMeritBatch without the per-surface height
// read-back: the kernel skips writing heights, the host skips copying and
// allocating them, and each MeritResult.Heights is nil. Glass sweeps only need
// the image-plane ray verdicts, so skipping the nRays×nSurfs array removes most
// of the read-back and per-ray allocation cost.
func (d *Device) TraceMeritBatchNoHeights(systems []MeritSystem, skipAperture, skipGlassPath bool) ([][]MeritResult, error) {
	return d.traceMeritBatch(systems, skipAperture, skipGlassPath, false, false)
}

func (d *Device) traceMeritBatch(systems []MeritSystem, skipAperture, skipGlassPath, wantHeights, allowCrossing bool) ([][]MeritResult, error) {
	if len(systems) == 0 {
		return nil, nil
	}
	if d == nil || d.device == nil {
		return nil, fmt.Errorf("merit trace: no GPU device")
	}
	if _, err := validateMeritSystems(systems); err != nil {
		return nil, err
	}
	req := &meritRequest{
		systems:       systems,
		skipAp:        skipAperture,
		skipGlass:     skipGlassPath,
		wantHeights:   wantHeights,
		allowCrossing: allowCrossing,
	}
	d.meritScheduler().submit(req)
	return req.res, req.err
}

// meritMu serialises the device dispatch. The exploration phase runs one worker per
// core and every worker shares the run's device, but a WebGPU queue, its
// mapped read-backs and the wgpu binding's internal state are not a
// concurrency surface we want to rely on. A batch is short, and the GPU is one
// resource anyway, so serialising it costs little and removes a data race from
// the hot path.
var meritMu sync.Mutex

// TraceMerit traces one system's rays. It is the batch of one and exists so a
// caller that already has a single grid does not build a slice.
func (d *Device) TraceMerit(surfaces []MeritSurface, rays []MeritRay, skipAperture, skipGlassPath bool) ([]MeritResult, error) {
	return d.TraceMeritOptions(surfaces, rays, skipAperture, skipGlassPath, false)
}

// TraceMeritOptions is TraceMerit with the crossed-surface trace relaxation.
func (d *Device) TraceMeritOptions(surfaces []MeritSurface, rays []MeritRay, skipAperture, skipGlassPath, allowSurfaceCrossing bool) ([]MeritResult, error) {
	got, err := d.TraceMeritBatchOptions([]MeritSystem{{Surfaces: surfaces, Rays: rays}}, skipAperture, skipGlassPath, allowSurfaceCrossing)
	if err != nil {
		return nil, err
	}
	if len(got) == 0 {
		return nil, nil
	}
	return got[0], nil
}

// TraceMeritBatch traces a batch of systems in one dispatch. Every system must
// have the same surface count; its own rays, surfaces and hence refractive
// indices are carried per system, which is what lets the exploration phase
// trace a whole Jacobian column set and every merit field in one submission.
func (d *Device) traceMeritBatchDirect(systems []MeritSystem, skipAperture, skipGlassPath, wantHeights, allowCrossing bool) ([][]MeritResult, error) {
	meritMu.Lock()
	defer meritMu.Unlock()
	if d == nil || d.device == nil {
		return nil, fmt.Errorf("merit trace: no GPU device")
	}
	if len(systems) == 0 {
		return nil, nil
	}
	nS := len(systems[0].Surfaces)
	if nS == 0 {
		return nil, fmt.Errorf("merit trace: no surfaces")
	}
	totalRays := 0
	for i := range systems {
		sys := &systems[i]
		if len(sys.Surfaces) != nS {
			return nil, fmt.Errorf("merit trace: system %d has %d surfaces, want %d", i, len(sys.Surfaces), nS)
		}
		for j := range sys.Surfaces {
			if len(sys.Surfaces[j].Coeffs) > meritMaxCoeffs {
				return nil, fmt.Errorf("merit trace: system %d surface %d has %d coefficients (max %d)", i, j, len(sys.Surfaces[j].Coeffs), meritMaxCoeffs)
			}
		}
		totalRays += len(sys.Rays)
	}
	if totalRays == 0 {
		// Every system launched no rays: hand back one empty result slice per
		// system so callers can index them without a nil check.
		return make([][]MeritResult, len(systems)), nil
	}

	nSys := len(systems)

	// Pack surfaces: nSystems * nSurfs * 8 vec4.
	surfData := make([]float32, nSys*nS*8*4)
	for i := range systems {
		for j := range systems[i].Surfaces {
			s := &systems[i].Surfaces[j]
			base := (i*nS + j) * 32
			surfData[base+0] = float32(s.Curvature)
			surfData[base+1] = float32(s.Conic)
			surfData[base+2] = float32(s.Thickness)
			surfData[base+3] = float32(s.Index)
			surfData[base+4] = float32(s.Diameter)
			flags := 0
			if s.Reflect {
				flags |= 2
			}
			if s.Skip {
				flags |= 4
			}
			if s.ExemptAperture {
				flags |= 8
			}
			surfData[base+5] = float32(flags)
			surfData[base+6] = float32(len(s.Coeffs))
			surfData[base+7] = 0
			for k := 0; k < len(s.Coeffs) && k < meritMaxCoeffs; k++ {
				surfData[base+8+k] = float32(s.Coeffs[k])
			}
		}
	}

	// Pack rays: 4 vec4 per ray; r3.x carries the system index.
	rayData := make([]float32, totalRays*4*4)
	ri := 0
	for i := range systems {
		for j := range systems[i].Rays {
			r := &systems[i].Rays[j]
			base := ri * 16
			rayData[base+0] = float32(r.Origin[0])
			rayData[base+1] = float32(r.Origin[1])
			rayData[base+2] = float32(r.Origin[2])
			rayData[base+3] = 0
			rayData[base+4] = float32(r.Dir[0])
			rayData[base+5] = float32(r.Dir[1])
			rayData[base+6] = float32(r.Dir[2])
			rayData[base+7] = 0
			rayData[base+8] = float32(r.PupilX)
			rayData[base+9] = float32(r.PupilY)
			rayData[base+10] = float32(r.Area)
			rayData[base+11] = float32(r.OPLDelta)
			rayData[base+12] = float32(i)
			rayData[base+13] = 0
			rayData[base+14] = 0
			rayData[base+15] = 0
			ri++
		}
	}

	res, err := d.runMeritKernel(surfData, rayData, nSys, nS, totalRays, skipAperture, skipGlassPath, wantHeights, allowCrossing)
	if err != nil {
		return nil, err
	}

	// Split the flat results back into per-system slices.
	out := make([][]MeritResult, nSys)
	flat := 0
	for i := range systems {
		n := len(systems[i].Rays)
		out[i] = res[flat : flat+n]
		flat += n
	}
	return out, nil
}

func putU32(b []byte, v uint32) {
	b[0] = byte(v)
	b[1] = byte(v >> 8)
	b[2] = byte(v >> 16)
	b[3] = byte(v >> 24)
}

func floats32ToBytes(v []float32) []byte {
	return unsafe.Slice((*byte)(unsafe.Pointer(&v[0])), len(v)*4)
}
