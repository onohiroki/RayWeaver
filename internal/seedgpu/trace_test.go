package seedgpu

import (
	"math"
	"testing"
)

// twinTrace is the float64 twin of the kernel: the same intersection, the same
// inlined Snell step, and the same beam-height bookkeeping. It never clips on a
// diameter, because neither does the kernel. It validates the shader port; the
// optical conventions themselves are checked against internal/ray by the
// paraxial kernel's tests.
func twinTrace(sys TraceSystem, pupil TracePupil, dx, dy, dz, targetH float64, rings, spokes int) (rms float64, surviving int, heights []float64, imageH, aim float64) {
	if len(sys.Surfaces) == 0 {
		return 0, 0, nil, -1, 1
	}
	heights = make([]float64, len(sys.Surfaces))
	// twinRay traces one ray and returns its image point plus the heights it
	// reached (so the grid can fold them into the beam envelope).
	twinRay := func(o, d [3]float64, lenient bool) ([2]float64, []float64, bool) {
		hs := make([]float64, len(sys.Surfaces))
		d = normalize3(d)
		z := 0.0
		n1 := 1.0
		for k := range sys.Surfaces {
			s := sys.Surfaces[k]
			var t float64
			if s.Radius == 0 {
				t = (z - o[2]) / d[2]
			} else {
				c := [3]float64{0, 0, z + s.Radius}
				oc := [3]float64{o[0] - c[0], o[1] - c[1], o[2] - c[2]}
				b := oc[0]*d[0] + oc[1]*d[1] + oc[2]*d[2]
				cc := oc[0]*oc[0] + oc[1]*oc[1] + oc[2]*oc[2] - s.Radius*s.Radius
				disc := b*b - cc
				if disc < 0 {
					if lenient && k+1 < len(sys.Surfaces) {
						z += s.Thickness
						continue
					}
					return [2]float64{}, hs, false
				}
				sq := math.Sqrt(disc)
				t1, t2 := -b-sq, -b+sq
				// The cap around the vertex: the root closest to the vertex
				// plane (see raymath.IntersectSphere).
				best, bestZ, found := 0.0, 0.0, false
				if t1 >= -1e-9 {
					best, bestZ, found = t1, math.Abs(o[2]+t1*d[2]-z), true
				}
				if t2 >= -1e-9 {
					if z2 := math.Abs(o[2] + t2*d[2] - z); !found || z2 < bestZ {
						best, found = t2, true
					}
				}
				if !found {
					if lenient && k+1 < len(sys.Surfaces) {
						z += s.Thickness
						continue
					}
					return [2]float64{}, hs, false
				}
				t = best
			}
			if t < 0 {
				if lenient && k+1 < len(sys.Surfaces) {
					z += s.Thickness
					continue
				}
				return [2]float64{}, hs, false
			}
			o = [3]float64{o[0] + d[0]*t, o[1] + d[1]*t, o[2] + d[2]*t}
			hs[k] = math.Hypot(o[0], o[1])
			if k+1 == len(sys.Surfaces) {
				break
			}
			nrm := [3]float64{0, 0, 1}
			if s.Radius != 0 {
				c := [3]float64{0, 0, z + s.Radius}
				v := [3]float64{o[0] - c[0], o[1] - c[1], o[2] - c[2]}
				l := math.Sqrt(v[0]*v[0] + v[1]*v[1] + v[2]*v[2])
				nrm = [3]float64{v[0] / l, v[1] / l, v[2] / l}
			}
			cosi := -(d[0]*nrm[0] + d[1]*nrm[1] + d[2]*nrm[2])
			if cosi < 0 {
				nrm = [3]float64{-nrm[0], -nrm[1], -nrm[2]}
				cosi = -cosi
			}
			eta := n1 / s.Index
			kk := 1 - eta*eta*(1-cosi*cosi)
			if kk < 0 {
				return [2]float64{}, hs, false
			}
			coef := eta*cosi - math.Sqrt(kk)
			nd := [3]float64{eta*d[0] + coef*nrm[0], eta*d[1] + coef*nrm[1], eta*d[2] + coef*nrm[2]}
			d = normalize3(nd)
			z += s.Thickness
			n1 = s.Index
		}
		return [2]float64{o[0], o[1]}, hs, true
	}

	d := normalize3([3]float64{dx, dy, dz})
	dAsked := d
	imageH = -1
	if targetH > 0 {
		for it := 0; it < 8; it++ {
			c, _, ok := twinRay(twinStart([3]float64{0, 0, sys.PupilZ}, sys.PupilZ, d), d, true)
			if !ok || math.Abs(c[1]) < 1e-4 {
				break
			}
			if math.Abs(c[1]-targetH) <= 0.001*targetH {
				break
			}
			scale := targetH / c[1]
			if math.Abs(scale) < 0.02 || math.Abs(scale) > 50 {
				break
			}
			aimed := normalize3([3]float64{d[0], d[1] * scale, d[2]})
			if _, _, ok := twinRay(twinStart([3]float64{0, 0, sys.PupilZ}, sys.PupilZ, aimed), aimed, true); !ok {
				break
			}
			d = aimed
		}
	}

	offsets := gridRayOffsets(rings, spokes, pupil)
	var pts [][2]float64
	for gi, off := range offsets {
		o := twinStart([3]float64{off[0], off[1], sys.PupilZ}, sys.PupilZ, d)
		p, hs, ok := twinRay(o, d, false)
		if !ok {
			continue
		}
		_ = gi
		for k := range hs {
			if hs[k] > heights[k] {
				heights[k] = hs[k]
			}
		}
		pts = append(pts, p)
	}
	aim = 1.0
	if targetH > 0 && math.Abs(d[1]) > 1e-6 {
		aim = dAsked[1] / d[1]
	}
	if len(pts) == 0 {
		return 0, 0, heights, -1, aim
	}
	var sx, sy float64
	for _, p := range pts {
		sx += p[0]
		sy += p[1]
	}
	cx, cy := sx/float64(len(pts)), sy/float64(len(pts))
	if ch, _, ok := twinRay(twinStart([3]float64{0, 0, sys.PupilZ}, sys.PupilZ, d), d, true); ok {
		imageH = ch[1]
	} else {
		imageH = cy
	}
	var sum float64
	for _, p := range pts {
		sum += (p[0]-cx)*(p[0]-cx) + (p[1]-cy)*(p[1]-cy)
	}
	return math.Sqrt(sum / float64(len(pts))), len(pts), heights, imageH, aim
}

// twinStart is the launch point of a grid ray: on the line through its pupil
// point, at the plane just before the first surface (see the shader's
// startPoint).
func twinStart(p [3]float64, pupilZ float64, d [3]float64) [3]float64 {
	const startZ = -100.0
	dz := d[2]
	if dz < 0.05 {
		dz = 0.05
	}
	t := (pupilZ - startZ) / dz
	return [3]float64{p[0] - t*d[0], p[1] - t*d[1], startZ}
}

func normalize3(v [3]float64) [3]float64 {
	l := math.Sqrt(v[0]*v[0] + v[1]*v[1] + v[2]*v[2])
	if l == 0 {
		return v
	}
	return [3]float64{v[0] / l, v[1] / l, v[2] / l}
}

// TestTraceKernelMatchesTheTwin pins the shader against the float64 twin: same
// rays, same beam heights, same spot RMS, and the same one-step field aim.
func TestTraceKernelMatchesTheTwin(t *testing.T) {
	dev, err := Open(ModeGPU, false)
	if err != nil {
		t.Skipf("no GPU: %v", err)
	}
	defer dev.Close()

	// A plano-convex singlet focused at the image plane, then a field aimed at
	// 5 mm: the aim step must hit it and the twin must agree.
	sys := TraceSystem{Surfaces: []TraceSurface{
		{Radius: 50, Thickness: 5, Index: 1.5},
		{Radius: -100, Thickness: 65, Index: 1},
		{Radius: 0, Thickness: 0, Index: 1},
	}}
	const deg = math.Pi / 180
	sys.Dir = [3]float64{0, math.Sin(7 * deg), math.Cos(7 * deg)}
	sys.PupilZ = -30
	opts := TraceOptions{Pupil: TracePupil{Radius: 10}, Rings: 2, Spokes: 16, TargetHeight: 5}
	got, err := dev.Trace([]TraceSystem{sys}, opts)
	if err != nil {
		t.Fatalf("Trace: %v", err)
	}
	wantRMS, wantSurv, wantH, wantHImg, wantAim := twinTrace(sys, opts.Pupil, sys.Dir[0], sys.Dir[1], sys.Dir[2], opts.TargetHeight, opts.Rings, opts.Spokes)
	t.Logf("gpu: rms %.6f surviving %d/%d h %.4f aim %.4f   twin: rms %.6f surviving %d h %.4f aim %.4f", got[0].RMS, got[0].Surviving, got[0].Total, got[0].ImageHeight, got[0].Aim, wantRMS, wantSurv, wantHImg, wantAim)
	// One linear step: the residual is the lens's distortion over the field, well
	// inside the seed's own image-height allowance.
	if math.Abs(got[0].ImageHeight-5) > 0.05 {
		t.Fatalf("aimed image height %.4f, want 5", got[0].ImageHeight)
	}
	if math.Abs(got[0].ImageHeight-wantHImg) > 1e-3 {
		t.Fatalf("image height: gpu %.4f, twin %.4f", got[0].ImageHeight, wantHImg)
	}
	// The reported aim scale must be the correction the kernel actually used:
	// the caller gates on it, so a kernel that aimed differently from its twin
	// would gate on a number nobody measured.
	if math.Abs(got[0].Aim-wantAim) > 1e-3 {
		t.Fatalf("aim scale: gpu %.6f, twin %.6f", got[0].Aim, wantAim)
	}
	if got[0].Surviving != wantSurv {
		t.Fatalf("surviving: gpu %d, twin %d", got[0].Surviving, wantSurv)
	}
	if rel := math.Abs(got[0].RMS-wantRMS) / math.Max(wantRMS, 1e-9); rel > 1e-3 {
		t.Fatalf("spot RMS: gpu %.6f vs twin %.6f (%.2e relative)", got[0].RMS, wantRMS, rel)
	}
	if len(got[0].Heights) != len(wantH) {
		t.Fatalf("heights: gpu %d entries, twin %d", len(got[0].Heights), len(wantH))
	}
	for k := range wantH {
		// A tenth of a micrometre: the f32 kernel against the float64 twin.
		if math.Abs(got[0].Heights[k]-wantH[k]) > 1e-4 {
			t.Fatalf("beam height at surface %d: gpu %.6f vs twin %.6f", k+1, got[0].Heights[k], wantH[k])
		}
	}
}

// TestTraceDoesNotClipOnDiameters guards the seed's contract: an aperture may
// never reject a sample, so a system with a beam far wider than any plausible
// rim still traces, and the height reports the beam.
func TestTraceDoesNotClipOnDiameters(t *testing.T) {
	dev, err := Open(ModeGPU, false)
	if err != nil {
		t.Skipf("no GPU: %v", err)
	}
	defer dev.Close()
	sys := TraceSystem{Surfaces: []TraceSurface{
		{Radius: 200, Thickness: 5, Index: 1.5},
		{Radius: 0, Thickness: 0, Index: 1},
	}}
	sys.Dir = [3]float64{0, 0, 1}
	sys.PupilZ = -20
	got, err := dev.Trace([]TraceSystem{sys}, TraceOptions{Pupil: TracePupil{Radius: 40}, Rings: 1, Spokes: 4})
	if err != nil {
		t.Fatalf("Trace: %v", err)
	}
	if got[0].Surviving != got[0].Total {
		t.Fatalf("a 40 mm pupil lost %d of %d rays", got[0].Total-got[0].Surviving, got[0].Total)
	}
	if got[0].Heights[1] < 30 {
		t.Fatalf("image-plane beam height %.2f, want the 40 mm beam", got[0].Heights[1])
	}
}

// TestTraceVignettedPupil checks that the grid samples the vignetting ellipse
// (compression, decentre and rotation), not a circle: the beam on a flat pair of
// surfaces is the pupil pattern itself.
func TestTraceVignettedPupil(t *testing.T) {
	dev, err := Open(ModeGPU, false)
	if err != nil {
		t.Skipf("no GPU: %v", err)
	}
	defer dev.Close()
	sys := TraceSystem{Surfaces: []TraceSurface{
		{Radius: 0, Thickness: 10, Index: 1},
		{Radius: 0, Thickness: 0, Index: 1},
	}}
	pupil := TracePupil{Radius: 20, ScaleX: 0.5, ScaleY: 0.25, OffsetX: 5, Tangent: 0}
	sys.Dir = [3]float64{0, 0, 1}
	sys.PupilZ = -20
	opts := TraceOptions{Pupil: pupil, Rings: 1, Spokes: 8}
	got, err := dev.Trace([]TraceSystem{sys}, opts)
	if err != nil {
		t.Fatalf("Trace: %v", err)
	}
	wantRMS, wantSurv, wantH, _, _ := twinTrace(sys, pupil, 0, 0, 1, opts.TargetHeight, opts.Rings, opts.Spokes)
	if got[0].Surviving != wantSurv {
		t.Fatalf("surviving: gpu %d, twin %d", got[0].Surviving, wantSurv)
	}
	if rel := math.Abs(got[0].RMS-wantRMS) / math.Max(wantRMS, 1e-9); rel > 1e-3 {
		t.Fatalf("spot RMS: gpu %.6f vs twin %.6f", got[0].RMS, wantRMS)
	}
	for k := range wantH {
		if math.Abs(got[0].Heights[k]-wantH[k]) > 1e-4 {
			t.Fatalf("height at surface %d: gpu %.6f vs twin %.6f", k+1, got[0].Heights[k], wantH[k])
		}
	}
	// |x| ≤ 5 + 20·0.5 = 15 and |y| ≤ 20·0.25 = 5, so the corner ray is at
	// sqrt(15²+5²); a circle of radius 20 would reach 20.
	if h := got[0].Heights[0]; h > 15.9 {
		t.Fatalf("elliptical pupil reached %.2f, want the compressed ellipse (< 15.9)", h)
	}
}

// BenchmarkTraceBatch measures the grid trace end to end.
func BenchmarkTraceBatch(b *testing.B) {
	dev, err := Open(ModeGPU, false)
	if err != nil {
		b.Skipf("no GPU: %v", err)
	}
	defer dev.Close()
	sys := TraceSystem{Surfaces: []TraceSurface{
		{Radius: 42.72, Thickness: 2.47, Index: 1.639},
		{Radius: -320.41, Thickness: 0.35, Index: 1},
		{Radius: 85.44, Thickness: 0.85, Index: 1.648},
		{Radius: 32.04, Thickness: 2.11, Index: 1},
		{Radius: 38.45, Thickness: 1.76, Index: 1.639},
		{Radius: 128.16, Thickness: 2.11, Index: 1},
		{Radius: 0, Thickness: 2.11, Index: 1},
		{Radius: -128.16, Thickness: 1.76, Index: 1.639},
		{Radius: -38.45, Thickness: 2.11, Index: 1},
		{Radius: -32.04, Thickness: 0.85, Index: 1.648},
		{Radius: -85.44, Thickness: 0.35, Index: 1},
		{Radius: 320.41, Thickness: 2.47, Index: 1.639},
		{Radius: -42.72, Thickness: 26.43, Index: 1},
		{Radius: 0, Thickness: 0, Index: 1},
	}}
	// The direction is per system, so it has to be set before the copies: a
	// zero direction normalises to NaN and measures the failure path.
	sys.Dir = [3]float64{0, 0.295, 0.955}
	sys.PupilZ = -10
	const count = 4096
	systems := make([]TraceSystem, count)
	for i := range systems {
		systems[i] = sys
	}
	opts := TraceOptions{Pupil: TracePupil{Radius: 4.375}, Rings: 2, Spokes: 16}
	// Warm up: the first calls compile the shader and bring the GPU to its
	// sustained clock, which would otherwise be charged to a random iteration
	// of a 10x run.
	for i := 0; i < 3; i++ {
		if _, err := dev.Trace(systems, opts); err != nil {
			b.Fatalf("warm-up: %v", err)
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := dev.Trace(systems, opts); err != nil {
			b.Fatalf("Trace: %v", err)
		}
	}
}
