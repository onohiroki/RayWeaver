package seedgpu

import (
	"math"
	"math/rand"
	"testing"
)

// referenceParaxial mirrors internal/paraxial in float64: the marginal trace
// for EFL, back focus and track, and the backward pupil trace for the entrance
// pupil. It is the yardstick for the kernel.
func referenceParaxial(sys ParaxialSystem) ParaxialOutput {
	var out ParaxialOutput
	surfaces := sys.Surfaces
	y, u := 1.0, 0.0
	nPrev := 1.0
	lastU, lastN := 0.0, 1.0
	bflY, bflU := 1.0, 0.0
	haveBFL := false
	for k := range surfaces {
		s := surfaces[k]
		nAfter := s.Index
		if s.Reflect {
			nAfter = -nPrev
		}
		if s.Radius != 0 {
			phi := (nAfter - nPrev) / s.Radius
			u = (nPrev*u - y*phi) / nAfter
		} else if !s.Reflect {
			u = nPrev * u / nAfter
		}
		lastU, lastN = u, nAfter
		if s.Radius != 0 || s.Thickness != 0 {
			bflY, bflU = y, u
			haveBFL = true
		}
		if k+1 < len(surfaces) {
			y += s.Thickness * u
			out.Track += s.Thickness
		}
		nPrev = nAfter
	}
	backward := func(stop int, y0, u0 float64) (float64, float64) {
		py, pu := y0, u0
		for k := stop - 1; k >= 0; k-- {
			s := surfaces[k]
			py -= s.Thickness * pu
			nBefore := s.Index
			nAfter := 1.0
			if k > 0 {
				nAfter = surfaces[k-1].Index
			}
			if s.Reflect {
				nAfter = -nBefore
			}
			if s.Radius != 0 {
				pu = (nBefore*pu - py*((nAfter-nBefore)/s.Radius)) / nAfter
			} else if !s.Reflect {
				pu = nBefore * pu / nAfter
			}
		}
		return py, pu
	}
	if sys.Stop > 0 && sys.StopRadius > 0 {
		py, pu := backward(sys.Stop, 0, 1)
		if math.Abs(pu) > 1e-15 {
			out.PupilZ = -py / pu
			qy, qu := backward(sys.Stop, sys.StopRadius, 0)
			out.EPD = 2 * math.Abs(qy+qu*out.PupilZ)
		}
	}
	if math.Abs(lastU) <= 1e-15 {
		return out
	}
	out.EFL = -1 / (lastN * lastU)
	if !haveBFL || math.Abs(bflU) <= 1e-15 {
		return out
	}
	out.BFD = -bflY / bflU
	out.Valid = !math.IsNaN(out.EFL) && !math.IsInf(out.EFL, 0) && !math.IsNaN(out.BFD) && !math.IsInf(out.BFD, 0)
	return out
}

func randomSystem(rng *rand.Rand, n int) ParaxialSystem {
	surfaces := make([]ParaxialSurface, n)
	for k := range surfaces {
		var R float64
		switch rng.Intn(4) {
		case 0:
			R = 0
		default:
			R = 20 + rng.Float64()*280
			if rng.Intn(2) == 0 {
				R = -R
			}
		}
		var idx float64
		switch {
		case k == n-1:
			idx = 1 // image space
		case k%2 == 0:
			idx = 1.45 + rng.Float64()*0.5
		default:
			idx = 1
		}
		t := 0.5 + rng.Float64()*7
		if k == n-1 {
			t = 0
		}
		surfaces[k] = ParaxialSurface{Radius: R, Thickness: t, Index: idx}
	}
	stop := 1 + rng.Intn(n-3)
	return ParaxialSystem{Surfaces: surfaces, Stop: stop, StopRadius: 1 + rng.Float64()*8}
}

// TestParaxialKernelMatchesCPU pins the kernel's arithmetic against the float64
// reference. It skips when no hardware adapter exists.
func TestParaxialKernelMatchesCPU(t *testing.T) {
	dev, err := Open(ModeGPU, false)
	if err != nil {
		t.Skipf("no GPU: %v", err)
	}
	defer dev.Close()

	rng := rand.New(rand.NewSource(7))
	const batches, n = 32, 14
	systems := make([]ParaxialSystem, batches)
	refs := make([]ParaxialOutput, batches)
	for i := range systems {
		systems[i] = randomSystem(rng, n)
		refs[i] = referenceParaxial(systems[i])
	}

	got, err := dev.Paraxial(systems)
	if err != nil {
		t.Fatalf("Paraxial: %v", err)
	}
	if len(got) != len(systems) {
		t.Fatalf("got %d results, want %d", len(got), len(systems))
	}

	var worstEFL, worstBFD, worstTrack, worstEPD float64
	for i := range got {
		if got[i].Valid != refs[i].Valid {
			t.Fatalf("system %d: valid = %v, want %v (efl gpu %g cpu %g)", i, got[i].Valid, refs[i].Valid, got[i].EFL, refs[i].EFL)
		}
		rel := func(a, b float64) float64 {
			return math.Abs(a-b) / math.Max(math.Abs(b), 1e-9)
		}
		worstEFL = math.Max(worstEFL, rel(got[i].EFL, refs[i].EFL))
		worstBFD = math.Max(worstBFD, rel(got[i].BFD, refs[i].BFD))
		worstTrack = math.Max(worstTrack, rel(got[i].Track, refs[i].Track))
		worstEPD = math.Max(worstEPD, rel(got[i].EPD, refs[i].EPD))
	}
	t.Logf("f32 vs f64 worst relative error: EFL %.2e  BFD %.2e  Track %.2e  EPD %.2e", worstEFL, worstBFD, worstTrack, worstEPD)
	if worstEFL > 1e-4 || worstBFD > 1e-4 || worstTrack > 1e-4 || worstEPD > 1e-4 {
		t.Fatalf("kernel error too large: EFL %.2e BFD %.2e Track %.2e EPD %.2e", worstEFL, worstBFD, worstTrack, worstEPD)
	}
}

// BenchmarkParaxialBatch measures one batch end to end: buffers, pipeline,
// dispatch and readback.
func BenchmarkParaxialBatch(b *testing.B) {
	dev, err := Open(ModeGPU, false)
	if err != nil {
		b.Skipf("no GPU: %v", err)
	}
	defer dev.Close()

	rng := rand.New(rand.NewSource(11))
	const count, surfaces = 65536, 14
	systems := make([]ParaxialSystem, count)
	for i := range systems {
		systems[i] = randomSystem(rng, surfaces)
	}
	// Warm up: the first calls compile the shader and bring the GPU to its
	// sustained clock, which would otherwise be charged to a random iteration
	// of a 10x run.
	for i := 0; i < 3; i++ {
		if _, err := dev.Paraxial(systems); err != nil {
			b.Fatalf("warm-up: %v", err)
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := dev.Paraxial(systems); err != nil {
			b.Fatalf("Paraxial: %v", err)
		}
	}
}
