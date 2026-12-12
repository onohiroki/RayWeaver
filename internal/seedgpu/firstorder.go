package seedgpu

import (
	"encoding/binary"
	"fmt"
	"math"
	"unsafe"

	"github.com/gogpu/gputypes"
	"github.com/gogpu/wgpu"
)

// firstOrderWGSL repairs a sample's first order on the device: the closing
// curvature is scaled until the signed EFL reaches its target (a bracketing
// search then a bisection), and a sample the scale cannot reach is finished by
// the same reduced least squares internal/rayweaver/cmd uses — the global
// curvature scale plus every repair curvature as directions, two residuals
// (EFL, and the back focus when a target is given), the analytic curvature
// Jacobian, and a backtracking line search. The image-plane airspace is then
// put on the paraxial back focus.
//
// It is a port of cmd/rayweave's solveCurvatureScale/solveFirstOrder/focus
// sequence, kept number-for-number so the two paths repair a sample into the
// same lens. Only plain spheres take it: an asphere's paraxial radius depends
// nonlinearly on the curvature and the analytic Jacobian would be wrong there
// (the caller keeps such documents on the CPU).
const firstOrderWGSL = `
const MAXS: u32 = 24u;
const MAXR: u32 = 16u;

struct Params {
    n: u32,
    s: u32,
    r: u32,
    focusAt: u32,
    target: f32,
    bfdTarget: f32,
    focusLo: f32,
    focusHi: f32,
};

@group(0) @binding(0) var<uniform> P: Params;
@group(0) @binding(1) var<storage, read> surf: array<vec4<f32>>;
@group(0) @binding(2) var<storage, read> curvAt: array<u32>;
@group(0) @binding(3) var<storage, read> bounds: array<vec4<f32>>;
@group(0) @binding(4) var<storage, read_write> out: array<vec4<f32>>;

var<private> L: array<vec4<f32>, 24>;
var<private> BASE: array<f32, 16>;
var<private> C: array<f32, 16>;
var<private> LO: array<f32, 16>;
var<private> HI: array<f32, 16>;
var<private> VY: array<f32, 24>;
var<private> VU: array<f32, 24>;
var<private> DE: array<f32, 24>;
var<private> DB: array<f32, 24>;
var<private> GY: array<f32, 24>;
var<private> GU: array<f32, 24>;
var<private> COL_E: array<f32, 17>;
var<private> COL_B: array<f32, 17>;
var<private> DELTA: array<f32, 17>;
var<private> EFLV: f32 = 0.0;
var<private> BFDV: f32 = 0.0;
var<private> BFLI: u32 = 0u;
var<private> OKV: bool = false;
var<private> SOK: bool = false;
var<private> BEST_S: f32 = 1.0;
var<private> BEST_R: f32 = 3.4e38;

fn finite(v: f32) -> bool {
    return v == v && abs(v) <= 3.402823466e38;
}

fn nBefore(i: u32) -> f32 {
    if (i == 0u) {
        return 1.0;
    }
    return L[i - 1u].z;
}

fn phiAt(i: u32) -> f32 {
    let R = L[i].x;
    if (R == 0.0) {
        return 0.0;
    }
    return (L[i].z - nBefore(i)) / R;
}

// applyC writes the current curvature vector into the radius column.
fn applyC() {
    for (var j: u32 = 0u; j < P.r; j = j + 1u) {
        let i = curvAt[j];
        if (C[j] == 0.0) {
            L[i].x = 0.0;
        } else {
            L[i].x = 1.0 / C[j];
        }
    }
}

// trace is the forward marginal ray, mirroring paraxial.traceForwardInto: the
// vertex array it fills is what the Jacobian's adjoint sweeps need.
fn trace() -> vec2<f32> {
    var y: f32 = 1.0;
    var u: f32 = 0.0;
    var nPrev: f32 = 1.0;
    var lastU: f32 = 0.0;
    var lastN: f32 = 1.0;
    var bflY: f32 = 1.0;
    var bflU: f32 = 0.0;
    var have: bool = false;
    var bflI: u32 = 0u;
    for (var k: u32 = 0u; k < P.s; k = k + 1u) {
        let sn = L[k];
        var nAfter = sn.z;
        if (sn.w > 0.5) {
            nAfter = -nPrev;
        }
        if (sn.x != 0.0) {
            let phi = (nAfter - nPrev) / sn.x;
            u = (nPrev * u - y * phi) / nAfter;
        } else if (sn.w < 0.5) {
            u = nPrev * u / nAfter;
        }
        VY[k] = y;
        VU[k] = u;
        lastU = u;
        lastN = nAfter;
        if (sn.x != 0.0 || sn.y != 0.0) {
            bflY = y;
            bflU = u;
            have = true;
            bflI = k;
        }
        if (k + 1u < P.s) {
            y = y + sn.y * u;
        }
        nPrev = nAfter;
    }
    var ok = abs(lastU) > 1e-15;
    var efl: f32 = 0.0;
    if (ok) {
        efl = -1.0 / (lastN * lastU);
        if (!finite(efl)) {
            ok = false;
        }
    }
    var bfd: f32 = 0.0;
    if (ok) {
        if (have && abs(bflU) > 1e-15) {
            bfd = -bflY / bflU;
            if (!finite(bfd)) {
                ok = false;
            }
        } else {
            ok = false;
        }
    }
    EFLV = efl;
    BFDV = bfd;
    BFLI = bflI;
    OKV = ok;
    return vec2<f32>(efl, bfd);
}

// sampleScale sets every repair curvature to base*sv and traces. It keeps the
// best scale seen so far, exactly as the CPU's sampling closure does.
fn sampleScale(sv: f32) -> f32 {
    for (var j: u32 = 0u; j < P.r; j = j + 1u) {
        C[j] = BASE[j] * sv;
    }
    applyC();
    let ev = trace();
    SOK = OKV;
    if (SOK) {
        let r = abs(ev.x - P.target);
        if (r < BEST_R) {
            BEST_R = r;
            BEST_S = sv;
        }
    }
    return ev.x;
}

// scaleSolve is solveCurvatureScale: a 25-point log bracket of the curvature
// scale, then a bisection to the EFL target. It returns the best residual found
// and leaves the layout at the best scale.
fn scaleSolve() -> f32 {
    BEST_S = 1.0;
    BEST_R = 3.4e38;
    var prevS: f32 = 0.0;
    var prevF: f32 = 0.0;
    var prevOK: bool = false;
    var bLo: f32 = 0.0;
    var bHi: f32 = 0.0;
    for (var k: i32 = 0; k <= 24; k = k + 1) {
        let sv = 0.05 * pow(20.0 / 0.05, f32(k) / 24.0);
        let f = sampleScale(sv);
        if (SOK && prevOK) {
            if (prevF - P.target == 0.0 || f - P.target == 0.0 || ((prevF - P.target < 0.0) != (f - P.target < 0.0))) {
                bLo = prevS;
                bHi = sv;
                break;
            }
        }
        prevS = sv;
        prevF = f;
        prevOK = SOK;
    }
    if (bHi > 0.0) {
        var fLo = sampleScale(bLo);
        var okLo = SOK;
        for (var k: u32 = 0u; k < 30u && okLo; k = k + 1u) {
            let mid = 0.5 * (bLo + bHi);
            let f = sampleScale(mid);
            if (!SOK) {
                break;
            }
            if (abs(f - P.target) <= 1e-7 * abs(P.target)) {
                break;
            }
            if ((f - P.target < 0.0) == (fLo - P.target < 0.0)) {
                bLo = mid;
                fLo = f;
            } else {
                bHi = mid;
            }
        }
    }
    for (var j: u32 = 0u; j < P.r; j = j + 1u) {
        C[j] = BASE[j] * BEST_S;
    }
    applyC();
    return BEST_R;
}

// sweep is one adjoint pass of the analytic curvature Jacobian: it accumulates
// dF/dc for the target surface k with the adjoint seeded as (a0, b0), writing
// the result into one of the arrays the caller asked for (0 = EFL, 1 = BFD's
// y, 2 = BFD's u).
fn sweep(k: u32, a0: f32, b0: f32, which: u32) {
    var a = a0;
    var b = b0;
    var i: i32 = i32(k);
    loop {
        if (i < 0) {
            break;
        }
        let ii = u32(i);
        let v = -b * VY[ii] / nBefore(ii) * (L[ii].z - nBefore(ii));
        if (which == 0u) {
            DE[ii] = v;
        } else if (which == 1u) {
            GY[ii] = v;
        } else {
            GU[ii] = v;
        }
        if (ii > 0u) {
            let j = ii - 1u;
            let ab = a * L[j].y + b;
            let phiJ = phiAt(j);
            let nj = L[j].z;
            a = a - ab * phiJ / nj;
            b = ab * nBefore(j) / nj;
        }
        i = i - 1;
    }
}

// jacobian fills DE and DB with the curvature derivatives of the EFL and the
// back focus at the current layout (paraxial.FirstOrderScratch.Jacobian).
fn jacobian() -> bool {
    if (!OKV) {
        return false;
    }
    let n = P.s;
    let nImg = L[n - 1u].z;
    let efl = EFLV;
    sweep(n - 1u, -phiAt(n - 1u) / nImg, nBefore(n - 1u) / nImg, 0u);
    let scaleE = efl * efl * nImg;
    for (var i: u32 = 0u; i < n; i = i + 1u) {
        DE[i] = DE[i] * scaleE;
    }
    let b = BFLI;
    let nB = L[b].z;
    let yB = VY[b];
    let uB = VU[b];
    if (abs(uB) <= 1e-15) {
        return false;
    }
    sweep(b, 1.0, 0.0, 1u);
    sweep(b, -phiAt(b) / nB, nBefore(b) / nB, 2u);
    let u2 = uB * uB;
    for (var i: u32 = 0u; i < n; i = i + 1u) {
        DB[i] = (-uB * GY[i] + yB * GU[i]) / u2;
    }
    return true;
}

// dirCoef is the reduced direction basis: direction 0 is the curvature scale
// (the current curvatures themselves), direction q >= 1 is curvature variable
// q-1 alone.
fn dirCoef(q: u32, j: u32) -> f32 {
    if (q == 0u) {
        return BASE[j];
    }
    if (j + 1u == q) {
        return 1.0;
    }
    return 0.0;
}

fn clampC(j: u32, v: f32) -> f32 {
    return clamp(v, LO[j], HI[j]);
}

// dlsSolve is solveFirstOrder: the reduced least squares over the scale plus
// every repair curvature. It returns true when a candidate reaches both
// residuals and leaves a real back focus.
fn dlsSolve() -> bool {
    let target = P.target;
    if (target == 0.0) {
        return false;
    }
    let bfdT = P.bfdTarget;
    let absT = abs(target);
    var cand: array<f32, 3>;
    var candN: u32 = 1u;
    cand[0] = 0.0;
    if (bfdT > 0.0) {
        if (0.9 * absT < 0.95 * bfdT) {
            cand[candN] = 0.9 * absT;
            candN = candN + 1u;
        }
        cand[candN] = bfdT;
        candN = candN + 1u;
    }
    for (var ci: u32 = 0u; ci < candN; ci = ci + 1u) {
        let bfdTarget = cand[ci];
        for (var j: u32 = 0u; j < P.r; j = j + 1u) {
            C[j] = BASE[j];
        }
        applyC();
        var lam: f32 = 1e-3;
        var solved = false;
        for (var it: u32 = 0u; it < 10u; it = it + 1u) {
            let cur = trace();
            if (!OKV) {
                break;
            }
            let r0 = cur.x - target;
            var r1: f32 = 0.0;
            if (bfdTarget > 0.0) {
                r1 = cur.y - bfdTarget;
            }
            if (abs(r0) <= 1e-3 * absT && (bfdTarget == 0.0 || abs(r1) <= 0.1)) {
                solved = true;
                break;
            }
            if (!jacobian()) {
                break;
            }
            let dirs = P.r + 1u;
            for (var q: u32 = 0u; q < dirs; q = q + 1u) {
                var e: f32 = 0.0;
                var b: f32 = 0.0;
                for (var j: u32 = 0u; j < P.r; j = j + 1u) {
                    let at = curvAt[j];
                    let coef = dirCoef(q, j);
                    e = e + DE[at] * coef;
                    b = b + DB[at] * coef;
                }
                COL_E[q] = e;
                COL_B[q] = b;
            }
            var a11: f32 = 0.0;
            var a12: f32 = 0.0;
            var a22: f32 = 0.0;
            for (var q: u32 = 0u; q < dirs; q = q + 1u) {
                a11 = a11 + COL_E[q] * COL_E[q];
                a12 = a12 + COL_E[q] * COL_B[q];
                a22 = a22 + COL_B[q] * COL_B[q];
            }
            var y0: f32 = 0.0;
            var y1: f32 = 0.0;
            if (bfdTarget > 0.0) {
                let det = (a11 + lam) * (a22 + lam) - a12 * a12;
                if (abs(det) < 1e-18) {
                    lam = lam * 10.0;
                    continue;
                }
                y0 = (-r0 * (a22 + lam) + r1 * a12) / det;
                y1 = (-r1 * (a11 + lam) + r0 * a12) / det;
            } else {
                if (a11 <= 0.0) {
                    break;
                }
                y0 = -r0 / (a11 + lam);
            }
            for (var q: u32 = 0u; q < dirs; q = q + 1u) {
                DELTA[q] = COL_E[q] * y0 + COL_B[q] * y1;
            }
            var prev: array<f32, 16>;
            for (var j: u32 = 0u; j < P.r; j = j + 1u) {
                prev[j] = C[j];
            }
            var norm = abs(r0) / absT;
            if (bfdTarget > 0.0) {
                norm = norm + abs(r1) / max(bfdTarget, 1.0);
            }
            var alpha: f32 = 1.0;
            var accepted = false;
            for (var trial: u32 = 0u; trial < 5u; trial = trial + 1u) {
                for (var j: u32 = 0u; j < P.r; j = j + 1u) {
                    var v = prev[j];
                    for (var q: u32 = 0u; q < dirs; q = q + 1u) {
                        v = v + alpha * DELTA[q] * dirCoef(q, j);
                    }
                    C[j] = clampC(j, v);
                }
                applyC();
                let p = trace();
                if (OKV) {
                    var pn = abs(p.x - target) / absT;
                    if (bfdTarget > 0.0) {
                        pn = pn + abs(p.y - bfdTarget) / max(bfdTarget, 1.0);
                    }
                    if (pn < norm) {
                        accepted = true;
                        break;
                    }
                }
                alpha = alpha / 2.0;
            }
            if (!accepted) {
                for (var j: u32 = 0u; j < P.r; j = j + 1u) {
                    C[j] = prev[j];
                }
                applyC();
                lam = lam * 10.0;
                if (lam > 1e8) {
                    break;
                }
                continue;
            }
            if (lam > 1e-3) {
                lam = lam / 2.0;
            }
        }
        if (solved) {
            let p = trace();
            if (OKV && p.y > 0.2) {
                return true;
            }
        }
    }
    for (var j: u32 = 0u; j < P.r; j = j + 1u) {
        C[j] = BASE[j];
    }
    applyC();
    return false;
}

@compute @workgroup_size(64)
fn main(@builtin(global_invocation_id) gid: vec3<u32>) {
    let i = gid.x;
    if (i >= P.n) {
        return;
    }
    let S = P.s;
    for (var k: u32 = 0u; k < S; k = k + 1u) {
        L[k] = surf[i * S + k];
    }
    for (var j: u32 = 0u; j < P.r; j = j + 1u) {
        let at = curvAt[j];
        let R = L[at].x;
        if (R == 0.0) {
            BASE[j] = 0.0;
        } else {
            BASE[j] = 1.0 / R;
        }
        C[j] = BASE[j];
        LO[j] = bounds[j].x;
        HI[j] = bounds[j].y;
    }
    // The focus airspace is not drawn by the sampler: it carries the
    // document's value through the EFL search and is set on the back focus
    // afterwards.
    applyC();
    var status: f32 = 0.0;
    var path: f32 = 1.0;
    var rBest = scaleSolve();
    var solved = rBest <= 1e-3 * abs(P.target);
    if (!solved) {
        path = 2.0;
        // solveCurvatureScale leaves the layout at its best scale; the least
        // squares starts from there, exactly as the CPU does.
        for (var j: u32 = 0u; j < P.r; j = j + 1u) {
            BASE[j] = C[j];
        }
        solved = dlsSolve();
    }
    var focus: f32 = 0.0;
    var efl: f32 = 0.0;
    var bfd: f32 = 0.0;
    if (!solved) {
        status = 1.0;
    } else {
        let p = trace();
        efl = p.x;
        bfd = p.y;
        if (P.focusAt != 0xffffffffu) {
            if (!OKV || bfd <= 0.2) {
                status = 2.0;
            } else {
                var v = clamp(bfd, P.focusLo, P.focusHi);
                let tol = max(0.05, 1e-3 * bfd);
                focus = v;
                L[P.focusAt].y = v;
                if (abs(v - bfd) > tol) {
                    status = 2.0;
                }
            }
        }
        if (status == 0.0) {
            // One more trace so the reported EFL/BFD are the delivered layout.
            let q = trace();
            efl = q.x;
            bfd = q.y;
        }
    }
    let stride = MAXR + 2u;
    out[i * stride + MAXR + 1u] = vec4<f32>(BEST_S, BEST_R, P.target, path);
    for (var j: u32 = 0u; j < MAXR; j = j + 1u) {
        var v: f32 = 0.0;
        if (j < P.r) {
            v = C[j];
        }
        out[i * stride + j] = vec4<f32>(v, 0.0, 0.0, 0.0);
    }
    out[i * stride + MAXR] = vec4<f32>(focus, efl, bfd, status);
}
`

// FirstOrderSystem is one sample's first-order repair problem: the first pass's
// surfaces, the curvature surfaces the repair scales, the image-plane airspace,
// and the EFL / back-focus targets.
type FirstOrderSystem struct {
	Surfaces []ParaxialSurface
	// Curvature lists the surfaces whose curvature the repair drives (the
	// document's active curvature variables of the first config).
	Curvature []int
	Bounds    [][2]float64
	// Focus is the image-plane airspace's surface index (-1 = none).
	Focus           int
	FocusLo         float64
	FocusHi         float64
	Target          float64
	BackFocusTarget float64
}

// FirstOrderOutput is one repaired layout. Status is 0 when the repair met its
// targets, 1 when no EFL branch reached the target, and 2 when the layout has
// no usable back focus.
type FirstOrderOutput struct {
	Curvatures []float64
	Focus      float64
	EFL        float64
	BFD        float64
	Status     int
	// Dbg carries focusAt, focusLo, focusHi and the trace's validity, for the
	// kernel tests.
	Dbg [4]float64
}

// firstOrderMaxSurfaces is the kernel's surface cap (a fixed-size local array).
const firstOrderMaxSurfaces = 24

// FirstOrderMaxCurvatures is the kernel's repair-variable cap. A zoom's
// document binds one shared curvature variable per element, and a six-element
// lens uses sixteen across its two configs.
const FirstOrderMaxCurvatures = 16

// FirstOrder repairs a batch of samples on the device. Every system must share
// the surface count, the repair-variable count and the focus bounds; only the
// surfaces and the curvature values differ.
func (d *Device) FirstOrder(systems []FirstOrderSystem) ([]FirstOrderOutput, error) {
	if d == nil || d.device == nil {
		return nil, fmt.Errorf("first-order: no GPU device (the CPU path has no kernel)")
	}
	n := len(systems)
	if n == 0 {
		return nil, nil
	}
	s := len(systems[0].Surfaces)
	if s == 0 || s > firstOrderMaxSurfaces {
		return nil, fmt.Errorf("first-order: %d surfaces, want 1..%d", s, firstOrderMaxSurfaces)
	}
	r := len(systems[0].Curvature)
	if r < 1 || r > FirstOrderMaxCurvatures {
		return nil, fmt.Errorf("first-order: %d repair curvatures, want 1..%d", r, FirstOrderMaxCurvatures)
	}
	if len(systems[0].Bounds) != r {
		return nil, fmt.Errorf("first-order: %d bounds for %d curvatures", len(systems[0].Bounds), r)
	}
	for i := range systems {
		if len(systems[i].Surfaces) != s || len(systems[i].Curvature) != r {
			return nil, fmt.Errorf("first-order: system %d shape differs", i)
		}
	}

	stride := FirstOrderMaxCurvatures + 2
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
	curvIdx := make([]uint32, r)
	for j := range systems[0].Curvature {
		idx := systems[0].Curvature[j]
		if idx < 0 || idx >= s {
			return nil, fmt.Errorf("first-order: curvature index %d out of range", idx)
		}
		curvIdx[j] = uint32(idx)
	}
	boundsData := make([]float32, r*4)
	for j := range systems[0].Bounds {
		boundsData[j*4] = float32(systems[0].Bounds[j][0])
		boundsData[j*4+1] = float32(systems[0].Bounds[j][1])
	}
	focusAt := uint32(0xffffffff)
	if systems[0].Focus >= 0 {
		focusAt = uint32(systems[0].Focus)
	}

	dev := d.device
	surfBytes := uint64(len(surfData) * 4)
	boundsBytes := uint64(len(boundsData) * 4)
	outBytes := uint64(n * stride * 16)

	surfBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "firstorder-surf", Size: surfBytes, Usage: wgpu.BufferUsageStorage | wgpu.BufferUsageCopyDst})
	if err != nil {
		return nil, err
	}
	defer surfBuf.Release()
	outBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "firstorder-out", Size: outBytes, Usage: wgpu.BufferUsageStorage | wgpu.BufferUsageCopySrc})
	if err != nil {
		return nil, err
	}
	defer outBuf.Release()
	readBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "firstorder-read", Size: outBytes, Usage: wgpu.BufferUsageMapRead | wgpu.BufferUsageCopyDst})
	if err != nil {
		return nil, err
	}
	defer readBuf.Release()
	curvBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "firstorder-curv", Size: uint64(r * 4), Usage: wgpu.BufferUsageStorage | wgpu.BufferUsageCopyDst})
	if err != nil {
		return nil, err
	}
	defer curvBuf.Release()
	boundsBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "firstorder-bounds", Size: boundsBytes, Usage: wgpu.BufferUsageStorage | wgpu.BufferUsageCopyDst})
	if err != nil {
		return nil, err
	}
	defer boundsBuf.Release()
	paramsBuf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{Label: "firstorder-params", Size: 32, Usage: wgpu.BufferUsageUniform | wgpu.BufferUsageCopyDst})
	if err != nil {
		return nil, err
	}
	defer paramsBuf.Release()

	params := make([]byte, 32)
	binary.LittleEndian.PutUint32(params[0:], uint32(n))
	binary.LittleEndian.PutUint32(params[4:], uint32(s))
	binary.LittleEndian.PutUint32(params[8:], uint32(r))
	binary.LittleEndian.PutUint32(params[12:], focusAt)
	binary.LittleEndian.PutUint32(params[16:], math.Float32bits(float32(systems[0].Target)))
	binary.LittleEndian.PutUint32(params[20:], math.Float32bits(float32(systems[0].BackFocusTarget)))
	binary.LittleEndian.PutUint32(params[24:], math.Float32bits(float32(systems[0].FocusLo)))
	binary.LittleEndian.PutUint32(params[28:], math.Float32bits(float32(systems[0].FocusHi)))

	if err := dev.Queue().WriteBuffer(surfBuf, 0, floatsToBytes(surfData)); err != nil {
		return nil, err
	}
	if err := dev.Queue().WriteBuffer(curvBuf, 0, uintsToBytes(curvIdx)); err != nil {
		return nil, err
	}
	if err := dev.Queue().WriteBuffer(boundsBuf, 0, floatsToBytes(boundsData)); err != nil {
		return nil, err
	}
	if err := dev.Queue().WriteBuffer(paramsBuf, 0, params); err != nil {
		return nil, err
	}

	shader, err := dev.CreateShaderModule(&wgpu.ShaderModuleDescriptor{Label: "firstorder", WGSL: firstOrderWGSL})
	if err != nil {
		return nil, err
	}
	defer shader.Release()
	layout, err := dev.CreateBindGroupLayout(&wgpu.BindGroupLayoutDescriptor{Entries: []gputypes.BindGroupLayoutEntry{
		{Binding: 0, Visibility: wgpu.ShaderStageCompute, Buffer: &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeUniform}},
		{Binding: 1, Visibility: wgpu.ShaderStageCompute, Buffer: &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeReadOnlyStorage}},
		{Binding: 2, Visibility: wgpu.ShaderStageCompute, Buffer: &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeReadOnlyStorage}},
		{Binding: 3, Visibility: wgpu.ShaderStageCompute, Buffer: &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeReadOnlyStorage}},
		{Binding: 4, Visibility: wgpu.ShaderStageCompute, Buffer: &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeStorage}},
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
	pipe, err := dev.CreateComputePipeline(&wgpu.ComputePipelineDescriptor{Label: "firstorder", Layout: pl, Module: shader, EntryPoint: "main"})
	if err != nil {
		return nil, err
	}
	defer pipe.Release()
	bg, err := dev.CreateBindGroup(&wgpu.BindGroupDescriptor{Layout: layout, Entries: []wgpu.BindGroupEntry{
		{Binding: 0, Buffer: paramsBuf, Size: 32},
		{Binding: 1, Buffer: surfBuf, Size: surfBytes},
		{Binding: 2, Buffer: curvBuf, Size: uint64(r * 4)},
		{Binding: 3, Buffer: boundsBuf, Size: boundsBytes},
		{Binding: 4, Buffer: outBuf, Size: outBytes},
	}})
	if err != nil {
		return nil, err
	}
	defer bg.Release()

	enc, err := dev.CreateCommandEncoder(&wgpu.CommandEncoderDescriptor{Label: "firstorder"})
	if err != nil {
		return nil, err
	}
	pass, err := enc.BeginComputePass(&wgpu.ComputePassDescriptor{Label: "firstorder"})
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
	raw := unsafe.Slice((*float32)(unsafe.Pointer(&rng.Bytes()[0])), n*stride*4)
	res := make([]FirstOrderOutput, n)
	for i := range res {
		base := i * stride * 4
		curvs := make([]float64, r)
		for j := 0; j < r; j++ {
			curvs[j] = float64(raw[base+j*4])
		}
		res[i] = FirstOrderOutput{
			Dbg:        [4]float64{float64(raw[base+(FirstOrderMaxCurvatures+1)*4]), float64(raw[base+(FirstOrderMaxCurvatures+1)*4+1]), float64(raw[base+(FirstOrderMaxCurvatures+1)*4+2]), float64(raw[base+(FirstOrderMaxCurvatures+1)*4+3])},
			Curvatures: curvs,
			Focus:      float64(raw[base+FirstOrderMaxCurvatures*4]),
			EFL:        float64(raw[base+FirstOrderMaxCurvatures*4+1]),
			BFD:        float64(raw[base+FirstOrderMaxCurvatures*4+2]),
			Status:     int(raw[base+FirstOrderMaxCurvatures*4+3]),
		}
	}
	return res, nil
}
