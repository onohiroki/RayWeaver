package seedgpu

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/hiroki/rayweaver/internal/surface"
	"github.com/hiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

// twinTrace is the float64 twin of the kernel: the same intersection, the same
// inlined Snell step and the same clear-aperture rule. It validates the shader
// port; the optical conventions themselves are checked against internal/ray by
// the paraxial kernel's tests.
func twinTrace(sys TraceSystem, pupilZ, pupilR, dx, dy, dz float64, rings, spokes int) (rms float64, surviving int) {
	offsets := gridRayOffsets(rings, spokes, pupilR)
	var pts [][2]float64
	for _, off := range offsets {
		o := [3]float64{off[0], off[1], pupilZ}
		d := [3]float64{dx, dy, dz}
		z := 0.0
		n1 := 1.0
		ok := true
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
					ok = false
					break
				}
				sq := math.Sqrt(disc)
				t1, t2 := -b-sq, -b+sq
				switch {
				case t1 > 1e-9:
					t = t1
				case math.Abs(t1) <= 1e-9:
					t = t1
				case t2 > 1e-9:
					t = t2
				case math.Abs(t2) <= 1e-9:
					t = t2
				default:
					ok = false
				}
				if !ok {
					break
				}
			}
			if t < 0 {
				ok = false
				break
			}
			o = [3]float64{o[0] + d[0]*t, o[1] + d[1]*t, o[2] + d[2]*t}
			if s.Diameter > 0 && math.Hypot(o[0], o[1]) > s.Diameter/2 {
				ok = false
				break
			}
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
			cosi := d[0]*nrm[0] + d[1]*nrm[1] + d[2]*nrm[2]
			if cosi > 0 {
				nrm = [3]float64{-nrm[0], -nrm[1], -nrm[2]}
				cosi = -cosi
			}
			eta := n1 / s.Index
			kk := 1 - eta*eta*(1-cosi*cosi)
			if kk < 0 {
				ok = false
				break
			}
			coef := eta*cosi - math.Sqrt(kk)
			nd := [3]float64{eta*d[0] + coef*nrm[0], eta*d[1] + coef*nrm[1], eta*d[2] + coef*nrm[2]}
			l := math.Sqrt(nd[0]*nd[0] + nd[1]*nd[1] + nd[2]*nd[2])
			d = [3]float64{nd[0] / l, nd[1] / l, nd[2] / l}
			z += s.Thickness
			n1 = s.Index
		}
		if ok {
			pts = append(pts, [2]float64{o[0], o[1]})
		}
	}
	if len(pts) == 0 {
		return 0, 0
	}
	var sx, sy float64
	for _, p := range pts {
		sx += p[0]
		sy += p[1]
	}
	cx, cy := sx/float64(len(pts)), sy/float64(len(pts))
	var sum float64
	for _, p := range pts {
		sum += (p[0]-cx)*(p[0]-cx) + (p[1]-cy)*(p[1]-cy)
	}
	return math.Sqrt(sum / float64(len(pts))), len(pts)
}

// TestTraceKernelMatchesTheTwin pins the shader against the float64 twin on the
// 35-70 wide prescription: same rays, same apertures, same spot RMS.
func TestTraceKernelMatchesTheTwin(t *testing.T) {
	dev, err := Open(ModeGPU, false)
	if err != nil {
		t.Skipf("no GPU: %v", err)
	}
	defer dev.Close()

	raw, err := os.ReadFile(filepath.Join("..", "..", "samples", "seed-zoom-35-70-6e.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var in types.Input
	if err := yaml.Unmarshal(raw, &in); err != nil {
		t.Fatal(err)
	}
	surfaces := append([]types.Surface{}, in.Configs[0].Surfaces...)
	surface.Precompute(surfaces)
	sys := TraceSystem{Surfaces: make([]TraceSurface, len(surfaces))}
	for i := range surfaces {
		n := 1.0
		if surfaces[i].Material.ND > 0 {
			n = surfaces[i].Material.ND
		}
		sys.Surfaces[i] = TraceSurface{
			Radius:    surfaces[i].Radius(),
			Thickness: surfaces[i].Thickness,
			Index:     n,
			Diameter:  surfaces[i].Diameter,
		}
	}
	// A field direction of 17.16 degrees (the tele-style field) through a fixed
	// pupil, so the grid spans the apertures.
	const deg = math.Pi / 180
	opts := TraceOptions{PupilZ: -10, PupilR: 4.375, DirY: math.Sin(17.162 * deg), DirZ: math.Cos(17.162 * deg), Rings: 2, Spokes: 16}
	got, err := dev.Trace([]TraceSystem{sys}, opts)
	if err != nil {
		t.Fatalf("Trace: %v", err)
	}
	wantRMS, wantSurv := twinTrace(sys, opts.PupilZ, opts.PupilR, opts.DirX, opts.DirY, opts.DirZ, opts.Rings, opts.Spokes)
	t.Logf("gpu: rms %.6f surviving %d/%d   twin: rms %.6f surviving %d", got[0].RMS, got[0].Surviving, got[0].Total, wantRMS, wantSurv)
	if got[0].Surviving != wantSurv {
		t.Fatalf("surviving: gpu %d, twin %d", got[0].Surviving, wantSurv)
	}
	if rel := math.Abs(got[0].RMS-wantRMS) / math.Max(wantRMS, 1e-9); rel > 1e-3 {
		t.Fatalf("spot RMS: gpu %.6f vs twin %.6f (%.2e relative)", got[0].RMS, wantRMS, rel)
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
		{Radius: 42.72, Thickness: 2.47, Index: 1.639, Diameter: 30},
		{Radius: -320.41, Thickness: 0.35, Index: 1, Diameter: 30},
		{Radius: 85.44, Thickness: 0.85, Index: 1.648, Diameter: 30},
		{Radius: 32.04, Thickness: 2.11, Index: 1, Diameter: 30},
		{Radius: 38.45, Thickness: 1.76, Index: 1.639, Diameter: 30},
		{Radius: 128.16, Thickness: 2.11, Index: 1, Diameter: 30},
		{Radius: 0, Thickness: 2.11, Index: 1, Diameter: 30},
		{Radius: -128.16, Thickness: 1.76, Index: 1.639, Diameter: 30},
		{Radius: -38.45, Thickness: 2.11, Index: 1, Diameter: 30},
		{Radius: -32.04, Thickness: 0.85, Index: 1.648, Diameter: 30},
		{Radius: -85.44, Thickness: 0.35, Index: 1, Diameter: 30},
		{Radius: 320.41, Thickness: 2.47, Index: 1.639, Diameter: 30},
		{Radius: -42.72, Thickness: 26.43, Index: 1, Diameter: 30},
		{Radius: 0, Thickness: 0, Index: 1, Diameter: 80},
	}}
	const count = 4096
	systems := make([]TraceSystem, count)
	for i := range systems {
		systems[i] = sys
	}
	opts := TraceOptions{PupilZ: -10, PupilR: 4.375, DirY: 0.295, DirZ: 0.955, Rings: 2, Spokes: 16}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := dev.Trace(systems, opts); err != nil {
			b.Fatalf("Trace: %v", err)
		}
	}
}
