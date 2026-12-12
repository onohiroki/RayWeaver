package seedgpu

import (
	"encoding/binary"
	"fmt"
	"math"
	"unsafe"

	"github.com/gogpu/gputypes"
	"github.com/gogpu/wgpu"
)

// camWGSL solves the zoom linkage on the device: Newton with a finite-difference
// Jacobian over the cam airspaces, the same residual vector and regularisation
// internal/cam uses — residual 0 is the signed EFL − target, residual 1 is the
// defocus (back focus − distance to the image plane) — with the motion pull
// toward the starting airspaces and a line search on the augmented objective.
//
// The EFL residual is signed, unlike internal/cam's magnitude: the cam problem
// has a solution branch on each side of zero EFL, and a seed sample that lands
// on the negative one is a diverging layout with the right |EFL| but the wrong
// lens. The caller passes the target with the sign the system's reflections
// imply (positive for a dioptric system, negative after an odd number of
// mirrors).
//
// The tolerances are the CPU defaults (1e-4 mm, 50 iterations), and the
// interface is deliberately one config per sample: the caller runs it once per
// position, exactly as the CPU does.
const camWGSL = `
const MAXS: u32 = 16u;
// CAMN caps the cam airspaces one position may move (an eight-element lens
// has seven internal gaps and the back focus).
const CAMN: u32 = 8u;

struct Params {
    n: u32,
    s: u32,
    maxIter: u32,
    camN: u32,
    target: f32,
    tol: f32,
    minAir: f32,
    maxAir: f32,
    lambda: f32,
    h: f32,
    pad0: f32,
    pad1: f32,
};

@group(0) @binding(0) var<uniform> P: Params;
@group(0) @binding(1) var<storage, read> surf: array<vec4<f32>>;
@group(0) @binding(2) var<storage, read> camIdx: array<u32>;
@group(0) @binding(3) var<storage, read_write> out: array<vec4<f32>>;

var<private> L: array<vec4<f32>, 24>;
var<private> CAM: array<u32, 8>;
var<private> T: array<f32, 8>;
var<private> T0: array<f32, 8>;
var<private> dbgLam: f32 = 0.0;
var<private> dbgTrace: f32 = 0.0;
var<private> dbgAlpha: f32 = 0.0;
var<private> dbgDmax: f32 = 0.0;

fn thick(k: u32) -> f32 {
    for (var j: u32 = 0u; j < P.camN; j = j + 1u) {
        if (CAM[j] == k) {
            return T[j];
        }
    }
    return L[k].y;
}

fn capOf(j: u32) -> f32 {
    // The back focal distance (the cam airspace just before the image plane) is
    // exempt from the ceiling, as in the CPU solver.
    if (P.maxAir <= 0.0) {
        return 0.0;
    }
    if (CAM[j] + 1u == P.s - 1u) {
        return 0.0;
    }
    return P.maxAir;
}

// residuals returns (EFL - target, defocus) for the current T.
fn residuals() -> vec2<f32> {
    var y: f32 = 1.0;
    var u: f32 = 0.0;
    var nPrev: f32 = 1.0;
    var lastU: f32 = 0.0;
    var lastN: f32 = 1.0;
    var bflY: f32 = 1.0;
    var bflU: f32 = 0.0;
    var haveBFL: bool = false;
    var bLast: u32 = 0u;

    for (var k: u32 = 0u; k < P.s; k = k + 1u) {
        let s = L[k];
        var nAfter = s.z;
        if (s.w > 0.5) {
            nAfter = -nPrev;
        }
        if (s.x != 0.0) {
            let phi = (nAfter - nPrev) / s.x;
            u = (nPrev * u - y * phi) / nAfter;
        } else if (s.w < 0.5) {
            u = nPrev * u / nAfter;
        }
        lastU = u;
        lastN = nAfter;
        let t = thick(k);
        if (s.x != 0.0 || t != 0.0) {
            bflY = y;
            bflU = u;
            haveBFL = true;
            bLast = k;
        }
        if (k + 1u < P.s) {
            y = y + t * u;
        }
        nPrev = nAfter;
    }

    var efl: f32 = 1e30;
    if (abs(lastU) > 1e-15) {
        efl = -1.0 / (lastN * lastU);
    }
    var bfd: f32 = 0.0;
    if (haveBFL && abs(bflU) > 1e-15) {
        bfd = -bflY / bflU;
    }
    // Distance from the last optical surface to the image plane.
    var dist: f32 = 0.0;
    for (var k: u32 = bLast; k + 1u < P.s; k = k + 1u) {
        dist = dist + thick(k);
    }
    return vec2<f32>(efl - P.target, bfd - dist);
}

// objective is the augmented residual the iteration minimises.
fn objective(r: vec2<f32>) -> f32 {
    var sum = r.x * r.x + r.y * r.y;
    if (P.lambda != 0.0) {
        for (var j: u32 = 0u; j < P.camN; j = j + 1u) {
            let d = T[j] - T0[j];
            sum = sum + P.lambda * P.lambda * d * d;
        }
    }
    return sum;
}

// solveN is Gaussian elimination with partial pivoting on A d = b, for the
// position's airspace count n = P.camN <= CAMN (row stride CAMN+1 in the
// augmented matrix).
fn solveN(A: ptr<function, array<f32, 64>>, b: ptr<function, array<f32, 8>>, d: ptr<function, array<f32, 8>>) -> bool {
    let n = P.camN;
    var M: array<f32, 81>;
    for (var a: u32 = 0u; a < n; a = a + 1u) {
        for (var c: u32 = 0u; c < n; c = c + 1u) {
            M[a * 9u + c] = (*A)[a * 8u + c];
        }
        M[a * 9u + n] = (*b)[a];
    }
    for (var col: u32 = 0u; col < n; col = col + 1u) {
        var piv = col;
        var best = abs(M[col * 9u + col]);
        for (var r: u32 = col + 1u; r < n; r = r + 1u) {
            let v = abs(M[r * 9u + col]);
            if (v > best) {
                best = v;
                piv = r;
            }
        }
        if (best < 1e-30) {
            return false;
        }
        if (piv != col) {
            for (var c: u32 = 0u; c <= n; c = c + 1u) {
                let tmp = M[col * 9u + c];
                M[col * 9u + c] = M[piv * 9u + c];
                M[piv * 9u + c] = tmp;
            }
        }
        let diag = M[col * 9u + col];
        for (var r: u32 = col + 1u; r < n; r = r + 1u) {
            let f = M[r * 9u + col] / diag;
            if (f == 0.0) {
                continue;
            }
            for (var c: u32 = col; c <= n; c = c + 1u) {
                M[r * 9u + c] = M[r * 9u + c] - f * M[col * 9u + c];
            }
        }
    }
    for (var i: i32 = i32(n) - 1; i >= 0; i = i - 1) {
        var sum = M[u32(i) * 9u + n];
        for (var c: u32 = u32(i) + 1u; c < n; c = c + 1u) {
            sum = sum - M[u32(i) * 9u + c] * (*d)[c];
        }
        (*d)[u32(i)] = sum / M[u32(i) * 9u + u32(i)];
    }
    return true;
}

@compute @workgroup_size(32)
fn main(@builtin(global_invocation_id) gid: vec3<u32>) {
    let i = gid.x;
    if (i >= P.n) {
        return;
    }
    for (var k: u32 = 0u; k < P.s; k = k + 1u) {
        L[k] = surf[i * P.s + k];
    }
    for (var j: u32 = 0u; j < P.camN; j = j + 1u) {
        CAM[j] = camIdx[j];
        var t = L[CAM[j]].y;
        // The kernel never reports an airspace outside the bounds, so the
        // starting point is clamped too; the first step then re-solves.
        t = max(t, P.minAir);
        let cp0 = capOf(j);
        if (cp0 > 0.0) {
            t = min(t, cp0);
        }
        T[j] = t;
        T0[j] = t;
    }

    var r = residuals();
    var converged: f32 = 0.0;
    var iters: f32 = 0.0;
    var abort: f32 = 0.0; // 0 none, 1 solve failed, 2 line search failed
    var retries: u32 = 0u;
    var mu: f32 = 1e-6;
    if (max(abs(r.x), abs(r.y)) <= P.tol) {
        converged = 1.0;
    }

    for (var it: u32 = 0u; it < P.maxIter; it = it + 1u) {
        if (converged > 0.5) {
            break;
        }
        iters = f32(it + 1u);

        // Finite-difference Jacobian: 2 rows, P.camN columns.
        var J: array<f32, 16>;
        for (var j: u32 = 0u; j < P.camN; j = j + 1u) {
            var h = P.h;
            var oneSided = false;
            if (P.minAir > 0.0 && T[j] - h < P.minAir) {
                h = (T[j] - P.minAir) / 2.0;
                if (h <= 0.0) {
                    h = P.h;
                }
                oneSided = true;
            }
            let saved = T[j];
            T[j] = saved + h;
            let rp = residuals();
            var rm = r;
            if (!oneSided) {
                T[j] = saved - h;
                rm = residuals();
            }
            T[j] = saved;
            let den = select(2.0 * h, h, oneSided);
            J[j] = (rp.x - rm.x) / den;
            J[8u + j] = (rp.y - rm.y) / den;
        }

        // Normal equations (J^T J + lambda^2 I) d = -(J^T r + lambda^2 (t - t0)),
        // with the Levenberg-Marquardt factor multiplying the diagonal.
        // The CPU solver's normal equations: A = J^T J with the
        // Levenberg-Marquardt factor on the diagonal, b = -J^T r, solved as a
        // dense 6x6 with partial pivoting. The matrix is rank two (two residuals
        // against six airspaces) and f32 pivoting on the bare matrix gives a
        // different step than the CPU's f64, so a trace-scaled diagonal term
        // (1e-6) keeps the solve well posed without biasing the residual — with
        // it the kernel converges on every layout the CPU solver does.
        var A: array<f32, 64>;
        var b: array<f32, 8>;
        var trace: f32 = 0.0;
        for (var a: u32 = 0u; a < P.camN; a = a + 1u) {
            for (var c: u32 = 0u; c < P.camN; c = c + 1u) {
                A[a * 8u + c] = J[a] * J[c] + J[8u + a] * J[8u + c];
            }
            trace = trace + A[a * 8u + a];
            // The motion pull is a condition on the airspaces, not only a line
            // search term: without it in the normal equations the two residuals
            // leave an (n - 2)-dimensional family and the step lands wherever
            // the numerics put it. Same term as the CPU's leastSquares.
            let lam2 = P.lambda * P.lambda;
            A[a * 8u + a] = (A[a * 8u + a] + lam2) * (1.0 + mu) + 1e-6 * trace / f32(P.camN);
            b[a] = -(J[a] * r.x + J[8u + a] * r.y) + lam2 * (T0[a] - T[a]);
        }
        // Active set: an airspace on a bound cannot move outward; hold it (its
        // row and column become the identity) and re-solve for the rest.
        var fixed: array<bool, 8>;
        var solved = false;
        var d: array<f32, 8>;
        for (var pass: u32 = 0u; pass < 12u; pass = pass + 1u) {
            var Atry: array<f32, 64>;
            var btry: array<f32, 8>;
            for (var a: u32 = 0u; a < P.camN; a = a + 1u) {
                for (var c: u32 = 0u; c < P.camN; c = c + 1u) {
                    Atry[a * 8u + c] = A[a * 8u + c];
                }
                btry[a] = b[a];
            }
            for (var a: u32 = 0u; a < P.camN; a = a + 1u) {
                if (fixed[a]) {
                    for (var c: u32 = 0u; c < P.camN; c = c + 1u) {
                        Atry[a * 8u + c] = 0.0;
                        Atry[c * 8u + a] = 0.0;
                    }
                    Atry[a * 8u + a] = 1.0;
                    btry[a] = 0.0;
                }
            }
            if (!solveN(&Atry, &btry, &d)) {
                break;
            }
            var newly = false;
            for (var j: u32 = 0u; j < P.camN; j = j + 1u) {
                if (fixed[j]) {
                    continue;
                }
                let cp = capOf(j);
                if ((T[j] <= P.minAir + 1e-9 && d[j] < 0.0) || (cp > 0.0 && T[j] >= cp - 1e-9 && d[j] > 0.0)) {
                    fixed[j] = true;
                    newly = true;
                }
            }
            if (!newly) {
                solved = true;
                break;
            }
        }
        dbgLam = mu;
        dbgTrace = 0.0;
        if (!solved) {
            mu = mu * 10.0 + 1e-9;
            retries = retries + 1u;
            if (retries >= 5u) {
                abort = 1.0;
                break;
            }
            continue;
        }

        // Line search: cap the step by a per-variable trust region and the
        // bounds, then halve until the objective drops.
        var alpha: f32 = 1.0;
        var dmax: f32 = 0.0;
        for (var j: u32 = 0u; j < P.camN; j = j + 1u) {
            dmax = max(dmax, abs(d[j]));
        }
        dbgDmax = dmax;
        for (var j: u32 = 0u; j < P.camN; j = j + 1u) {
            if (d[j] == 0.0) {
                continue;
            }
            let trust = max(0.5 * abs(T[j]), 1.0);
            alpha = min(alpha, trust / abs(d[j]));
            if (d[j] < 0.0) {
                alpha = min(alpha, (T[j] - P.minAir) / (-d[j]));
            }
            let cp = capOf(j);
            if (cp > 0.0 && d[j] > 0.0) {
                alpha = min(alpha, (cp - T[j]) / d[j]);
            }
        }
        dbgAlpha = alpha;
        if (alpha <= 0.0) {
            abort = 3.0;
            break;
        }
        let obj = objective(r);
        var accepted = false;
        var base: array<f32, 8>;
        for (var j: u32 = 0u; j < P.camN; j = j + 1u) {
            base[j] = T[j];
        }
        for (var try: u32 = 0u; try < 30u; try = try + 1u) {
            var nt: array<f32, 8>;
            for (var j: u32 = 0u; j < P.camN; j = j + 1u) {
                var v = base[j] + alpha * d[j];
                v = max(v, P.minAir);
                let cp = capOf(j);
                if (cp > 0.0) {
                    v = min(v, cp);
                }
                nt[j] = v;
            }
            for (var j: u32 = 0u; j < P.camN; j = j + 1u) {
                T[j] = nt[j];
            }
            let rn = residuals();
            if (objective(rn) < obj) {
                r = rn;
                mu = max(mu / 3.0, 1e-12);
                accepted = true;
                break;
            }
            for (var j: u32 = 0u; j < P.camN; j = j + 1u) {
                T[j] = base[j];
            }
            alpha = alpha / 2.0;
            if (alpha <= 1e-9) {
                break;
            }
        }
        if (!accepted) {
            // A rejected step usually means the linearisation asked for too much:
            // damp harder and try again from the same point before giving up
            // (the CPU solver breaks here, which is why it converges on fewer
            // airspace layouts than the numbers above suggest).
            mu = mu * 10.0 + 1e-9;
            retries = retries + 1u;
            if (retries >= 5u) {
                abort = 2.0;
                break;
            }
            continue;
        }
        if (max(abs(r.x), abs(r.y)) <= P.tol) {
            converged = 1.0;
        }
    }

    var hitFloor: f32 = 0.0;
    var hitCeiling: f32 = 0.0;
    for (var j: u32 = 0u; j < P.camN; j = j + 1u) {
        if (T[j] <= P.minAir + 1e-9) {
            hitFloor = 1.0;
        }
        let cp = capOf(j);
        if (cp > 0.0 && T[j] >= cp - 1e-9) {
            hitCeiling = 1.0;
        }
    }
    out[5u * i] = vec4<f32>(r.x, r.y, converged, iters);
    out[5u * i + 1u] = vec4<f32>(T[0], T[1], T[2], T[3]);
    out[5u * i + 2u] = vec4<f32>(T[4], T[5], T[6], T[7]);
    out[5u * i + 3u] = vec4<f32>(hitFloor, hitCeiling, abort, dbgLam);
    out[5u * i + 4u] = vec4<f32>(dbgTrace, dbgAlpha, 0.0, 0.0);
}
`

// CamSystem is one config's cam solve: its surfaces, which surfaces are the cam
// airspaces, and the signed EFL target (negative for a system with an odd number
// of reflections).
type CamSystem struct {
	Surfaces []ParaxialSurface
	Cam      []int
	Target   float64
}

// CamOptions are the solver settings, mirroring internal/cam.
//
// Tolerance is the screening threshold, not the CPU's 1e-4 mm verdict: the f32
// kernel cannot resolve a defocus that is a difference of two ~26 mm numbers
// below about 1e-4 mm, so it stops at 1e-2 mm by default. The CPU remains the
// reference and confirms every candidate the screen accepts.
type CamOptions struct {
	MaxIterations int
	Tolerance     float64
	// Step is the finite-difference step for the Jacobian; it defaults to
	// 1e-2 mm because f32 cannot resolve the CPU's 1e-6 mm.
	Step         float64
	MinAirspace  float64
	MaxAirspace  float64
	MotionWeight float64
}

// CamResult is one solved position.
type CamResult struct {
	Airspaces     []float64
	ResidualEFL   float64
	ResidualFocus float64
	Converged     bool
	Iterations    int
	HitFloor      bool
	HitCeiling    bool
	// Abort is why the iteration stopped early: 0 none, 1 the linear solve
	// failed, 2 the line search found no descent, 3 the step hit a bound.
	Abort int
	// Debug scalars from the last iteration: the damping, the matrix trace and
	// the accepted step length.
	DbgLam, DbgTrace, DbgAlpha float64
}

// meshCamMaxSurfaces is the kernel's surface cap (a fixed-size local array).
const camMaxSurfaces = 24

// camMaxAirspaces is the kernel's cap on the airspaces one position may move
// (seven internal gaps plus the back focus on an eight-element lens).
const camMaxAirspaces = 8

// Cam solves a batch of positions on the device. Every system must carry the
// same cam airspaces (at most camMaxAirspaces) and at most camMaxSurfaces surfaces.
func (d *Device) Cam(systems []CamSystem, opts CamOptions) ([]CamResult, error) {
	if d == nil || d.device == nil {
		return nil, fmt.Errorf("cam: no GPU device (the CPU path has no kernel)")
	}
	if len(systems) == 0 {
		return nil, nil
	}
	if opts.MaxIterations <= 0 {
		opts.MaxIterations = 50
	}
	if opts.Tolerance <= 0 {
		opts.Tolerance = 1e-2
	}
	if opts.Step <= 0 {
		// The CPU's 1e-6 mm difference is below f32 resolution here: the
		// residuals carry an error of about 1e-4 mm, so a smaller step would
		// only finite-difference the rounding noise. 1e-2 mm keeps the
		// truncation error (h²) far under the screening tolerance.
		opts.Step = 1e-2
	}
	n := len(systems)
	s := len(systems[0].Surfaces)
	if s == 0 || s > camMaxSurfaces {
		return nil, fmt.Errorf("cam: %d surfaces, want 1..%d", s, camMaxSurfaces)
	}
	camCount := len(systems[0].Cam)
	if camCount < 1 || camCount > camMaxAirspaces {
		return nil, fmt.Errorf("cam: %d cam airspaces, want 1..%d", camCount, camMaxAirspaces)
	}
	for i := range systems {
		if len(systems[i].Surfaces) != s || len(systems[i].Cam) != camCount {
			return nil, fmt.Errorf("cam: system %d shape differs", i)
		}
	}

	surfData := make([]float32, n*s*4)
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
	}
	camIdx := make([]uint32, camCount)
	for j, idx := range systems[0].Cam {
		if idx < 0 || idx >= s {
			return nil, fmt.Errorf("cam: cam index %d out of range", idx)
		}
		camIdx[j] = uint32(idx)
	}
	// A single target per batch keeps the uniform small; a zoom's positions have
	// different targets, so the caller runs one batch per position.
	target := float32(systems[0].Target)
	for i := range systems {
		if math.Abs(systems[i].Target-systems[0].Target) > 1e-9 {
			return nil, fmt.Errorf("cam: one target per batch (position %d differs)", i)
		}
	}

	dev := d.device
	surfBytes := uint64(len(surfData) * 4)
	// Five vec4 per position: the residuals and iteration count, the CAMN=8
	// airspaces in two vectors, the bound flags, and the debug scalars. The
	// airspaces outgrew one vec4 when the cap rose to a whole eight-element cam.
	outBytes := uint64(n * 80)
	surfBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "cam-surf", Size: surfBytes, Usage: wgpu.BufferUsageStorage | wgpu.BufferUsageCopyDst})
	if err != nil {
		return nil, err
	}
	defer surfBuf.Release()
	outBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "cam-out", Size: outBytes, Usage: wgpu.BufferUsageStorage | wgpu.BufferUsageCopySrc})
	if err != nil {
		return nil, err
	}
	defer outBuf.Release()
	readBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "cam-read", Size: outBytes, Usage: wgpu.BufferUsageMapRead | wgpu.BufferUsageCopyDst})
	if err != nil {
		return nil, err
	}
	defer readBuf.Release()
	camBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "cam-idx", Size: uint64(camCount * 4), Usage: wgpu.BufferUsageStorage | wgpu.BufferUsageCopyDst})
	if err != nil {
		return nil, err
	}
	defer camBuf.Release()
	paramsBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "cam-params", Size: 48, Usage: wgpu.BufferUsageUniform | wgpu.BufferUsageCopyDst})
	if err != nil {
		return nil, err
	}
	defer paramsBuf.Release()

	params := make([]byte, 48)
	binary.LittleEndian.PutUint32(params[0:], uint32(n))
	binary.LittleEndian.PutUint32(params[4:], uint32(s))
	binary.LittleEndian.PutUint32(params[8:], uint32(opts.MaxIterations))
	binary.LittleEndian.PutUint32(params[12:], uint32(camCount))
	binary.LittleEndian.PutUint32(params[16:], math.Float32bits(target))
	binary.LittleEndian.PutUint32(params[20:], math.Float32bits(float32(opts.Tolerance)))
	binary.LittleEndian.PutUint32(params[24:], math.Float32bits(float32(opts.MinAirspace)))
	binary.LittleEndian.PutUint32(params[28:], math.Float32bits(float32(opts.MaxAirspace)))
	binary.LittleEndian.PutUint32(params[32:], math.Float32bits(float32(opts.MotionWeight)))
	binary.LittleEndian.PutUint32(params[36:], math.Float32bits(float32(opts.Step)))

	if err := dev.Queue().WriteBuffer(surfBuf, 0, floatsToBytes(surfData)); err != nil {
		return nil, err
	}
	if err := dev.Queue().WriteBuffer(camBuf, 0, uintsToBytes(camIdx)); err != nil {
		return nil, err
	}
	if err := dev.Queue().WriteBuffer(paramsBuf, 0, params); err != nil {
		return nil, err
	}

	shader, err := dev.CreateShaderModule(&wgpu.ShaderModuleDescriptor{Label: "cam", WGSL: camWGSL})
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
	pipe, err := dev.CreateComputePipeline(&wgpu.ComputePipelineDescriptor{Label: "cam", Layout: pl, Module: shader, EntryPoint: "main"})
	if err != nil {
		return nil, err
	}
	defer pipe.Release()
	bg, err := dev.CreateBindGroup(&wgpu.BindGroupDescriptor{Layout: layout, Entries: []wgpu.BindGroupEntry{
		{Binding: 0, Buffer: paramsBuf, Size: 48},
		{Binding: 1, Buffer: surfBuf, Size: surfBytes},
		{Binding: 2, Buffer: camBuf, Size: uint64(camCount * 4)},
		{Binding: 3, Buffer: outBuf, Size: outBytes},
	}})
	if err != nil {
		return nil, err
	}
	defer bg.Release()

	enc, err := dev.CreateCommandEncoder(&wgpu.CommandEncoderDescriptor{Label: "cam"})
	if err != nil {
		return nil, err
	}
	pass, err := enc.BeginComputePass(&wgpu.ComputePassDescriptor{Label: "cam"})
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
	raw := unsafe.Slice((*float32)(unsafe.Pointer(&rng.Bytes()[0])), n*20)
	res := make([]CamResult, n)
	for i := range res {
		air := make([]float64, camCount)
		for j := range air {
			air[j] = float64(raw[i*20+4+j])
		}
		res[i] = CamResult{
			Airspaces:     air,
			ResidualEFL:   float64(raw[i*20]),
			ResidualFocus: float64(raw[i*20+1]),
			Converged:     raw[i*20+2] > 0.5,
			Iterations:    int(raw[i*20+3]),
			HitFloor:      raw[i*20+12] > 0.5,
			HitCeiling:    raw[i*20+13] > 0.5,
			Abort:         int(raw[i*20+14]),
			DbgLam:        float64(raw[i*20+15]),
			DbgTrace:      float64(raw[i*20+16]),
			DbgAlpha:      float64(raw[i*20+17]),
		}
	}
	return res, nil
}

// floatsToBytes and uintsToBytes view slices for Buffer uploads.
func floatsToBytes(v []float32) []byte {
	return unsafe.Slice((*byte)(unsafe.Pointer(&v[0])), len(v)*4)
}

func uintsToBytes(v []uint32) []byte {
	return unsafe.Slice((*byte)(unsafe.Pointer(&v[0])), len(v)*4)
}
