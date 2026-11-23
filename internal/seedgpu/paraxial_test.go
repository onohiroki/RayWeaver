package seedgpu

import (
	"math"
	"math/rand"
	"testing"
)

// referenceParaxial mirrors internal/paraxial.traceForward in float64: the
// kernel is only useful if its f32 arithmetic stays inside the gate tolerance,
// and this is the yardstick.
func referenceParaxial(surfaces []ParaxialSurface) (efl, bfd, track float64, ok bool) {
	y, u := 1.0, 0.0
	nPrev := 1.0
	lastU, lastN := 0.0, 1.0
	bflY, bflU := 1.0, 0.0
	have := false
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
			have = true
		}
		if k+1 < len(surfaces) {
			y += s.Thickness * u
			track += s.Thickness
		}
		nPrev = nAfter
	}
	if math.Abs(lastU) <= 1e-15 {
		return 0, 0, track, false
	}
	efl = -1 / (lastN * lastU)
	if !have || math.Abs(bflU) <= 1e-15 {
		return efl, 0, track, false
	}
	bfd = -bflY / bflU
	if math.IsNaN(efl) || math.IsInf(efl, 0) || math.IsNaN(bfd) || math.IsInf(bfd, 0) {
		return 0, 0, track, false
	}
	return efl, bfd, track, true
}

func randomSystem(rng *rand.Rand, n int) []ParaxialSurface {
	out := make([]ParaxialSurface, n)
	for k := range out {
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
		out[k] = ParaxialSurface{Radius: R, Thickness: t, Index: idx}
	}
	return out
}

// TestParaxialKernelMatchesCPU pins the kernel's arithmetic against the float64
// reference. It skips when no hardware adapter exists (the CPU path has no
// kernel to test).
func TestParaxialKernelMatchesCPU(t *testing.T) {
	dev, err := Open(ModeGPU, false)
	if err != nil {
		t.Skipf("no GPU: %v", err)
	}
	defer dev.Close()

	rng := rand.New(rand.NewSource(7))
	const batches, n = 32, 14
	systems := make([][]ParaxialSurface, batches)
	refs := make([]ParaxialOutput, batches)
	for i := range systems {
		systems[i] = randomSystem(rng, n)
		efl, bfd, track, ok := referenceParaxial(systems[i])
		refs[i] = ParaxialOutput{EFL: efl, BFD: bfd, Track: track, Valid: ok}
	}

	got, err := dev.Paraxial(systems)
	if err != nil {
		t.Fatalf("Paraxial: %v", err)
	}
	if len(got) != len(systems) {
		t.Fatalf("got %d results, want %d", len(got), len(systems))
	}

	var worstEFL, worstBFD, worstTrack float64
	for i := range got {
		if got[i].Valid != refs[i].Valid {
			t.Fatalf("system %d: valid = %v, want %v (efl gpu %g cpu %g)", i, got[i].Valid, refs[i].Valid, got[i].EFL, refs[i].EFL)
		}
		if !refs[i].Valid {
			continue
		}
		if rel := math.Abs(got[i].EFL-refs[i].EFL) / math.Max(math.Abs(refs[i].EFL), 1e-9); rel > worstEFL {
			worstEFL = rel
		}
		if rel := math.Abs(got[i].BFD-refs[i].BFD) / math.Max(math.Abs(refs[i].BFD), 1e-9); rel > worstBFD {
			worstBFD = rel
		}
		if rel := math.Abs(got[i].Track-refs[i].Track) / math.Max(math.Abs(refs[i].Track), 1e-9); rel > worstTrack {
			worstTrack = rel
		}
	}
	t.Logf("f32 vs f64 worst relative error: EFL %.2e  BFD %.2e  Track %.2e", worstEFL, worstBFD, worstTrack)
	// The gates read EFL to 5% and the edge to 0.1 mm; 1e-4 keeps the kernel a
	// screening stage rather than a decision.
	if worstEFL > 1e-4 || worstBFD > 1e-4 || worstTrack > 1e-4 {
		t.Fatalf("kernel error too large: EFL %.2e BFD %.2e Track %.2e", worstEFL, worstBFD, worstTrack)
	}
}

// BenchmarkParaxialBatch measures one batch end to end: buffers, pipeline,
// dispatch and readback. The seed reuses a plan across batches, so this is an
// upper bound on the per-batch cost, not the steady-state throughput.
func BenchmarkParaxialBatch(b *testing.B) {
	dev, err := Open(ModeGPU, false)
	if err != nil {
		b.Skipf("no GPU: %v", err)
	}
	defer dev.Close()

	rng := rand.New(rand.NewSource(11))
	const count, surfaces = 65536, 14
	systems := make([][]ParaxialSurface, count)
	for i := range systems {
		systems[i] = randomSystem(rng, surfaces)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := dev.Paraxial(systems); err != nil {
			b.Fatalf("Paraxial: %v", err)
		}
	}
}
