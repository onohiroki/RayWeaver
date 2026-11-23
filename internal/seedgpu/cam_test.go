package seedgpu

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/hiroki/rayweaver/internal/surface"
	"github.com/hiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

// loadZoomSystem reads one config of a sample document into the flat form the
// kernels take. The document's materials are inline model glasses, so the index
// at the reference wavelength is the material's nd; air is 1.
func loadZoomSystem(t *testing.T, path string, config int, target float64, camIDs []int) CamSystem {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var in types.Input
	if err := yaml.Unmarshal(raw, &in); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	if config >= len(in.Configs) {
		t.Fatalf("%s has %d configs", path, len(in.Configs))
	}
	surfaces := append([]types.Surface{}, in.Configs[config].Surfaces...)
	surface.Precompute(surfaces)

	out := make([]ParaxialSurface, len(surfaces))
	index := make(map[int]int, len(surfaces))
	for i := range surfaces {
		s := &surfaces[i]
		n := 1.0
		if s.Material.ND > 0 {
			n = s.Material.ND
		}
		out[i] = ParaxialSurface{Radius: s.ParaxialRadius, Thickness: s.Thickness, Index: n}
		index[s.ID] = i
	}
	cam := make([]int, len(camIDs))
	for j, id := range camIDs {
		idx, ok := index[id]
		if !ok {
			t.Fatalf("cam surface %d is not in the config", id)
		}
		cam[j] = idx
	}
	return CamSystem{Surfaces: out, Cam: cam, Target: target}
}

// TestCamKernelSolvesTheRealZoom runs the device cam on the 35-70 document's
// wide position and checks the solution two ways: the kernel's own residuals,
// and an independent paraxial trace of the airspaces it produced.
func TestCamKernelSolvesTheRealZoom(t *testing.T) {
	dev, err := Open(ModeGPU, false)
	if err != nil {
		t.Skipf("no GPU: %v", err)
	}
	defer dev.Close()

	path := filepath.Join("..", "..", "samples", "seed-zoom-35-70-6e.yaml")
	camIDs := []int{4, 6, 7, 9, 11, 13}
	sys := loadZoomSystem(t, path, 0, 35, camIDs)

	got, err := dev.Cam([]CamSystem{sys}, CamOptions{
		MinAirspace: 1, MaxAirspace: 25, Tolerance: 1e-2, MaxIterations: 50,
	})
	if err != nil {
		t.Fatalf("Cam: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d results", len(got))
	}
	t.Logf("wide: efl %.3e focus %.3e iters %d abort %d lam %.3g trace %.3g alpha %.3g airspaces %v",
		got[0].ResidualEFL, got[0].ResidualFocus, got[0].Iterations, got[0].Abort,
		got[0].DbgLam, got[0].DbgTrace, got[0].DbgAlpha, got[0].Airspaces)

	if !got[0].Converged {
		t.Fatalf("cam did not converge: %+v", got[0])
	}
	if math.Abs(got[0].ResidualEFL) > 5e-3 {
		t.Fatalf("EFL residual %.4g mm", got[0].ResidualEFL)
	}
	if math.Abs(got[0].ResidualFocus) > 5e-3 {
		t.Fatalf("focus residual %.4g mm", got[0].ResidualFocus)
	}

	// Independent check: trace the solved prescription with the paraxial kernel.
	solved := append([]ParaxialSurface{}, sys.Surfaces...)
	for j, idx := range sys.Cam {
		solved[idx].Thickness = got[0].Airspaces[j]
	}
	trace, err := dev.Paraxial([]ParaxialSystem{{Surfaces: solved, Stop: -1}})
	if err != nil {
		t.Fatalf("Paraxial: %v", err)
	}
	if efl := math.Abs(trace[0].EFL); math.Abs(efl-35) > 2e-2 {
		t.Fatalf("solved EFL = %.6f, want 35 ± 0.02", efl)
	}
}

// TestCamKernelRespectsBounds feeds a system whose target is far outside what
// the airspaces can reach and checks the solver reports failure instead of
// returning an out-of-bounds layout.
func TestCamKernelRespectsBounds(t *testing.T) {
	dev, err := Open(ModeGPU, false)
	if err != nil {
		t.Skipf("no GPU: %v", err)
	}
	defer dev.Close()

	path := filepath.Join("..", "..", "samples", "seed-zoom-35-70-6e.yaml")
	sys := loadZoomSystem(t, path, 0, 1, []int{4, 6, 7, 9, 11, 13}) // 1 mm EFL is unreachable

	got, err := dev.Cam([]CamSystem{sys}, CamOptions{
		MinAirspace: 1, MaxAirspace: 25, Tolerance: 1e-2, MaxIterations: 50,
	})
	if err != nil {
		t.Fatalf("Cam: %v", err)
	}
	if got[0].Converged {
		t.Fatalf("an unreachable target reported convergence: %+v", got[0])
	}
	for j, v := range got[0].Airspaces {
		if v < 1-1e-6 {
			t.Fatalf("airspace %d = %v is below the floor", j, v)
		}
		// The back focal distance (the last cam airspace) is exempt.
		if j < len(got[0].Airspaces)-1 && v > 25+1e-6 {
			t.Fatalf("airspace %d = %v is above the ceiling", j, v)
		}
	}
}

// BenchmarkCamBatch measures the cam solve end to end on a batch of positions
// whose starting airspaces are spread around the document's layout.
func BenchmarkCamBatch(b *testing.B) {
	dev, err := Open(ModeGPU, false)
	if err != nil {
		b.Skipf("no GPU: %v", err)
	}
	defer dev.Close()

	path := filepath.Join("..", "..", "samples", "seed-zoom-35-70-6e.yaml")
	base := loadZoomSystem(&testing.T{}, path, 0, 35, []int{4, 6, 7, 9, 11, 13})

	const count = 4096
	systems := make([]CamSystem, count)
	for i := range systems {
		surfaces := append([]ParaxialSurface{}, base.Surfaces...)
		// Spread the layout so every position has work to do.
		scale := 0.6 + 0.08*float64(i%11)
		for _, idx := range base.Cam {
			surfaces[idx].Thickness *= scale
		}
		systems[i] = CamSystem{Surfaces: surfaces, Cam: base.Cam, Target: base.Target}
	}
	opts := CamOptions{MinAirspace: 1, MaxAirspace: 25, Tolerance: 1e-2, MaxIterations: 50}
	// Warm up: the first calls compile the shader and bring the GPU to its
	// sustained clock, which would otherwise be charged to a random iteration
	// of a 10x run.
	for i := 0; i < 3; i++ {
		if _, err := dev.Cam(systems, opts); err != nil {
			b.Fatalf("warm-up: %v", err)
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := dev.Cam(systems, opts); err != nil {
			b.Fatalf("Cam: %v", err)
		}
	}
}

// TestCamKernelBatchAndDeterminism runs a spread of layouts and pins two
// contracts: every solved position stays inside the airspace bounds, and the
// same batch solved twice returns identical results (the kernel's determinism).
func TestCamKernelBatchAndDeterminism(t *testing.T) {
	dev, err := Open(ModeGPU, false)
	if err != nil {
		t.Skipf("no GPU: %v", err)
	}
	defer dev.Close()

	path := filepath.Join("..", "..", "samples", "seed-zoom-35-70-6e.yaml")
	base := loadZoomSystem(t, path, 0, 35, []int{4, 6, 7, 9, 11, 13})

	const count = 128
	systems := make([]CamSystem, count)
	for i := range systems {
		surfaces := append([]ParaxialSurface{}, base.Surfaces...)
		scale := 0.5 + 0.1*float64(i%9)
		for _, idx := range base.Cam {
			surfaces[idx].Thickness *= scale
		}
		systems[i] = CamSystem{Surfaces: surfaces, Cam: base.Cam, Target: base.Target}
	}
	opts := CamOptions{MinAirspace: 1, MaxAirspace: 25, Tolerance: 1e-2, MaxIterations: 50}
	first, err := dev.Cam(systems, opts)
	if err != nil {
		t.Fatalf("Cam: %v", err)
	}
	second, err := dev.Cam(systems, opts)
	if err != nil {
		t.Fatalf("Cam (repeat): %v", err)
	}
	converged := 0
	for i := range first {
		if !reflect.DeepEqual(first[i], second[i]) {
			t.Fatalf("system %d is not deterministic: %+v vs %+v", i, first[i], second[i])
		}
		if first[i].Converged {
			converged++
		}
		for j, v := range first[i].Airspaces {
			if v < 1-1e-5 || (j < len(first[i].Airspaces)-1 && v > 25+1e-5) {
				t.Fatalf("system %d airspace %d = %v is outside [1, 25]", i, j, v)
			}
		}
	}
	t.Logf("%d/%d layouts converged", converged, count)
	if converged == 0 {
		t.Fatal("no layout converged")
	}
}
