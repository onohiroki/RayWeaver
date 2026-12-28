package seedgpu

import (
	"math"
	"math/rand"
	"os"
	"testing"

	"github.com/onohiroki/rayweaver/internal/constraint"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

// zoomFixture is the 35-70 mm six-element zoom every kernel is compared on.
// It is a test fixture in its own right — the only tracked 35-70 mm sample is a
// different, eight-element prescription — kept here so the kernel tests do not
// depend on the sample directory.
const zoomFixture = "testdata/seed-zoom-35-70-6e.yaml"

// loadGeometrySystem reads one config into the flat geometry form, plus the
// matching types.Surface slice for the CPU reference.
func loadGeometrySystem(t testing.TB, path string, config int, edgeIDs []int) (GeometrySystem, []types.Surface) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var in types.Input
	if err := yaml.Unmarshal(raw, &in); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	surfaces := append([]types.Surface{}, in.Configs[config].Surfaces...)
	surface.Precompute(surfaces)

	sys := GeometrySystem{Surfaces: make([]GeometrySurface, len(surfaces))}
	index := make(map[int]int, len(surfaces))
	for i := range surfaces {
		sys.Surfaces[i] = GeometrySurface{
			Curvature: surfaces[i].Curvature,
			Thickness: surfaces[i].Thickness,
			Diameter:  surfaces[i].Diameter,
		}
		index[surfaces[i].ID] = i
	}
	sys.Edges = make([]int, len(edgeIDs))
	for j, id := range edgeIDs {
		sys.Edges[j] = index[id]
	}
	return sys, surfaces
}

// cpuGeometry mirrors the kernel through the real constraint package, so the
// test compares two independent implementations of the same gates.
func cpuGeometry(surfaces []types.Surface, edges []int, opts GeometryOptions) (violation float64, kind string, edgeValue float64) {
	edgeValue = math.Inf(1)
	for _, e := range edges {
		op := types.ConstraintOperand{
			Kind: types.ConstraintInequalityLower, Measure: types.MeasureEdgeThickness,
			Surface: surfaces[e].ID, Lower: 0.1, Active: true,
		}
		// epd 0 with a nil catalogue leaves the rim as the measurement height,
		// which is what the kernel does when pupilR is 0.
		ev := constraint.Evaluate(op, surfaces, 0, nil, 0, 1, 0, 0, opts.PupilRadius*2)
		if ev < edgeValue {
			edgeValue = ev
		}
		if ev < opts.MinEdge {
			v := 1 + (opts.MinEdge-ev)/math.Max(opts.MinEdge, 1e-3)
			if v > violation {
				violation, kind = v, "edge"
			}
		}
	}
	for i := range surfaces {
		t := surfaces[i].Thickness
		if t < -1e-9 {
			if v := 1 + (-t)/math.Max(opts.MinGap, 1e-3); v > violation {
				violation, kind = v, "negative"
			}
		}
		if i+1 < len(surfaces) && t < opts.MinGap {
			if v := 1 + (opts.MinGap-t)/math.Max(opts.MinGap, 1e-3); v > violation {
				violation, kind = v, "gap"
			}
		}
		if opts.MaxGap > 0 && i+2 < len(surfaces) && t > opts.MaxGap {
			if v := 1 + (t-opts.MaxGap)/opts.MaxGap; v > violation {
				violation, kind = v, "gapmax"
			}
		}
	}
	return violation, kind, edgeValue
}

// TestGeometryKernelMatchesConstraint perturbs the 35-70 wide geometry and
// compares the kernel's verdict and edge thickness with the constraint package.
func TestGeometryKernelMatchesConstraint(t *testing.T) {
	dev, err := Open(ModeGPU, false)
	if err != nil {
		t.Skipf("no GPU: %v", err)
	}
	defer dev.Close()

	path := zoomFixture
	base, cpuSurfaces := loadGeometrySystem(t, path, 0, []int{1, 3, 5, 8, 10, 12})
	opts := GeometryOptions{MinGap: 0.2, MaxGap: 25, MinEdge: 0.3}

	rng := rand.New(rand.NewSource(3))
	const count = 48
	systems := make([]GeometrySystem, count)
	cpu := make([][]types.Surface, count)
	for i := range systems {
		surfaces := append([]GeometrySurface{}, base.Surfaces...)
		typesSurfaces := append([]types.Surface{}, cpuSurfaces...)
		scale := 0.15 + rng.Float64()*1.6 // thickness scale, some below the edge floor
		for k := range surfaces {
			if rng.Intn(3) == 0 { // perturb the glass thickness only
				surfaces[k].Thickness *= scale
				typesSurfaces[k].Thickness = surfaces[k].Thickness
			}
			if rng.Intn(5) == 0 { // and sometimes the clear diameter
				f := 0.6 + rng.Float64()*0.8
				surfaces[k].Diameter *= f
				typesSurfaces[k].Diameter = surfaces[k].Diameter
			}
		}
		surface.Precompute(typesSurfaces)
		systems[i] = GeometrySystem{Surfaces: surfaces, Edges: base.Edges}
		cpu[i] = typesSurfaces
	}

	got, err := dev.Geometry(systems, opts)
	if err != nil {
		t.Fatalf("Geometry: %v", err)
	}
	worstEdge := 0.0
	for i := range got {
		wantV, wantKind, wantEdge := cpuGeometry(cpu[i], base.Edges, opts)
		if wantKind != got[i].Kind {
			t.Fatalf("system %d kind = %q, want %q (gpu %.4g cpu %.4g)", i, got[i].Kind, wantKind, got[i].Violation, wantV)
		}
		if math.Abs(got[i].EdgeValue-wantEdge) > 5e-4 {
			t.Fatalf("system %d edge = %.6f, want %.6f", i, got[i].EdgeValue, wantEdge)
		}
		if math.Abs(got[i].Violation-wantV) > 1e-3*math.Max(1, math.Abs(wantV)) {
			t.Fatalf("system %d violation = %.6f, want %.6f", i, got[i].Violation, wantV)
		}
		worstEdge = math.Max(worstEdge, math.Abs(got[i].EdgeValue-wantEdge))
	}
	t.Logf("worst edge difference: %.2e mm over %d systems", worstEdge, count)
}

// BenchmarkGeometryBatch measures the geometry screen on a large batch.
func BenchmarkGeometryBatch(b *testing.B) {
	dev, err := Open(ModeGPU, false)
	if err != nil {
		b.Skipf("no GPU: %v", err)
	}
	defer dev.Close()

	path := zoomFixture
	base, _ := loadGeometrySystem(b, path, 0, []int{1, 3, 5, 8, 10, 12})
	const count = 65536
	systems := make([]GeometrySystem, count)
	for i := range systems {
		systems[i] = base
	}
	opts := GeometryOptions{MinGap: 0.2, MaxGap: 25, MinEdge: 0.3}
	// Warm up: the first calls compile the shader and bring the GPU to its
	// sustained clock, which would otherwise be charged to a random iteration
	// of a 10x run.
	for i := 0; i < 3; i++ {
		if _, err := dev.Geometry(systems, opts); err != nil {
			b.Fatalf("warm-up: %v", err)
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := dev.Geometry(systems, opts); err != nil {
			b.Fatalf("Geometry: %v", err)
		}
	}
}
