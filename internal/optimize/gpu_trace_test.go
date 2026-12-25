package optimize

import (
	"math"
	"os"
	"sync"
	"testing"

	"github.com/hiroki/rayweaver/internal/dls"
	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/seedgpu"
	"github.com/hiroki/rayweaver/internal/surface"
	"github.com/hiroki/rayweaver/internal/types"
)

// openTestGPU opens the best available WebGPU device, or skips when the host
// has no adapter (CI, headless boxes). The comparison tests are skipped rather
// than failed there: the CPU path is the reference and is always testable.
func openTestGPU(t *testing.T) *seedgpu.Device {
	t.Helper()
	// The comparison tests need a working WebGPU adapter and a healthy platform
	// compiler (Metal's is a separate XPC service that can be unavailable on a
	// headless or restricted host). Keep the default test run free of that
	// dependency; opt in explicitly.
	if os.Getenv("RAYWEAVE_GPU_TESTS") != "1" {
		t.Skip("set RAYWEAVE_GPU_TESTS=1 to run the CPU/GPU comparison tests")
	}
	// RAYWEAVE_GPU_SOFTWARE=1 runs the same comparison on the SPIR-V interpreter,
	// which validates the kernel on a host whose platform compiler is unavailable.
	mode := "auto"
	if os.Getenv("RAYWEAVE_GPU_SOFTWARE") == "1" {
		mode = "software"
	}
	dev, err := seedgpu.OpenWith(seedgpu.Options{Mode: mode, AllowSoftware: true})
	if err != nil {
		t.Skipf("no WebGPU device: %v", err)
	}
	if dev.CPU() {
		t.Skip("no GPU adapter")
	}
	t.Cleanup(func() { dev.Close() })
	return dev
}

// compareGridPoints checks the GPU grid against the CPU reference. The GPU
// runs in float32 for exploration only, so the tolerances are loose: a
// mixture of optical scales (millimetres) and a 32-bit mantissa.
func compareGridPoints(t *testing.T, cpu, gpu []dls.IPoint, tolXY, tolOPL float64) {
	t.Helper()
	if len(cpu) != len(gpu) {
		t.Fatalf("point count cpu=%d gpu=%d", len(cpu), len(gpu))
	}
	var nOK, nBad int
	for i := range cpu {
		c, g := cpu[i], gpu[i]
		if c.OK != g.OK {
			if nBad < 5 {
				t.Logf("ray %d ok mismatch cpu=%v gpu=%v cpu=(%.6g,%.6g) gpu=(%.6g,%.6g)", i, c.OK, g.OK, c.X, c.Y, g.X, g.Y)
			}
			nBad++
			continue
		}
		if !c.OK {
			continue
		}
		nOK++
		if math.Abs(c.X-g.X) > tolXY || math.Abs(c.Y-g.Y) > tolXY {
			t.Fatalf("ray %d xy mismatch cpu=(%.9g,%.9g) gpu=(%.9g,%.9g)", i, c.X, c.Y, g.X, g.Y)
		}
		if math.Abs(c.OPL-g.OPL) > tolOPL {
			t.Fatalf("ray %d opl mismatch cpu=%.9g gpu=%.9g diff=%.3g", i, c.OPL, g.OPL, c.OPL-g.OPL)
		}
	}
	if nBad > 0 {
		t.Fatalf("%d/%d rays disagree on OK", nBad, len(cpu))
	}
	if nOK == 0 {
		t.Fatalf("no successful rays compared")
	}
	t.Logf("compared %d successful rays", nOK)
}

const testWavelength = 0.0005875618

func traceBoth(t *testing.T, dev *seedgpu.Device, surfs []types.Surface, stop int, angle float64) (cpu, gpu []dls.IPoint, ok bool) {
	t.Helper()
	surface.Precompute(surfs)
	gc := glass.NewCatalog()
	cfg := config{
		id: "test", surfaces: surfs, stopSurface: stop,
		pupilResolved: true, pupilZ: 0,
		pupilZs: map[float64]float64{angle: 0},
		fields:  []types.FieldItem{{AngleDeg: angle}},
	}
	o := &Optimizer{configs: []config{cfg}, gpuDevice: dev, numRays: 64, gridMargin: 1.0}
	pupilZ := o.gridCentring(&cfg, appliedPupil{}, angle)
	cpu, _ = dls.TraceFieldGrid(gc, surfs, stop, pupilZ, angle, []float64{0, 1}, testWavelength, 1.0, 64, 0, 1, 0, nil)
	gpu, _, ok = o.gpuTraceFieldGrid(gc, surfs, &cfg, angle, testWavelength, 1.0, 64, 0, 0, nil, types.GridPolar, appliedPupil{})
	return cpu, gpu, ok
}

func TestGPUTraceFieldGridSphereMatchesCPU(t *testing.T) {
	dev := openTestGPU(t)
	surfs := []types.Surface{
		{ID: 1, Type: "sphere", Curvature: 0.02, Thickness: 5, Material: types.Material{ND: 1.5168, VD: 64.17}, Diameter: 50},
		{ID: 2, Type: "sphere", Curvature: -0.01, Thickness: 100, Material: types.Material{}, Diameter: 50},
		{ID: 3, Type: "image", Diameter: 50},
	}
	cpu, gpu, ok := traceBoth(t, dev, surfs, 1, 0)
	if !ok {
		t.Fatalf("gpu trace not used")
	}
	compareGridPoints(t, cpu, gpu, 5e-4, 5e-3)
}

func TestGPUTraceFieldGridOffAxisMatchesCPU(t *testing.T) {
	dev := openTestGPU(t)
	surfs := []types.Surface{
		{ID: 1, Type: "sphere", Curvature: 0.02, Thickness: 5, Material: types.Material{ND: 1.5168, VD: 64.17}, Diameter: 50},
		{ID: 2, Type: "sphere", Curvature: -0.01, Thickness: 100, Material: types.Material{}, Diameter: 50},
		{ID: 3, Type: "image", Diameter: 50},
	}
	cpu, gpu, ok := traceBoth(t, dev, surfs, 1, 10)
	if !ok {
		t.Fatalf("gpu trace not used")
	}
	compareGridPoints(t, cpu, gpu, 2e-3, 2e-2)
}

func TestGPUTraceFieldGridConicAsphereMatchesCPU(t *testing.T) {
	dev := openTestGPU(t)
	surfs := []types.Surface{
		{ID: 1, Type: "asphere_polynomial", Curvature: 0.02, Conic: -0.5, Coefficients: []float64{1e-6, -2e-9}, Thickness: 5, Material: types.Material{ND: 1.5168, VD: 64.17}, Diameter: 50},
		{ID: 2, Type: "sphere", Curvature: -0.01, Thickness: 100, Material: types.Material{}, Diameter: 50},
		{ID: 3, Type: "image", Diameter: 50},
	}
	cpu, gpu, ok := traceBoth(t, dev, surfs, 1, 10)
	if !ok {
		t.Fatalf("gpu trace not used")
	}
	compareGridPoints(t, cpu, gpu, 3e-3, 3e-2)
}

func TestGPUTraceFieldGridSurfaceCrossingMatchesCPU(t *testing.T) {
	dev := openTestGPU(t)
	gc := glass.NewCatalog()
	surfs := []types.Surface{
		{ID: 1, Type: "sphere", Curvature: 0.05, Thickness: 5, Material: types.Material{ND: 1.5168, VD: 64.17}, Diameter: 40, Role: "stop"},
		{ID: 2, Type: "sphere", Curvature: 0.03, Thickness: 100, Material: types.Material{}, Diameter: 40},
		{ID: 3, Type: "image", Diameter: 200},
	}
	surface.Precompute(surfs)
	cfg := config{id: "test", surfaces: surfs, stopSurface: 1, pupilResolved: true, pupilZ: 0,
		pupilZs: map[float64]float64{0: 0}, fields: []types.FieldItem{{AngleDeg: 0}}}
	o := &Optimizer{configs: []config{cfg}, gpuDevice: dev, numRays: 64, gridMargin: 1.0, workers: 1, allowSurfaceCrossing: true}
	pupilZ := o.gridCentring(&cfg, appliedPupil{}, 0)
	cpu, _ := dls.TraceFieldGridWithTypeOptions(gc, surfs, 1, pupilZ, 0, []float64{0, 1}, testWavelength, 1.0, 64, 0, 1, 0, nil, types.GridPolar, types.TraceOptions{AllowSurfaceCrossing: true})
	gpu, _, ok := o.gpuTraceFieldGrid(gc, surfs, &cfg, 0, testWavelength, 1.0, 64, 0, 0, nil, types.GridPolar, appliedPupil{})
	if !ok {
		t.Fatalf("gpu trace not used")
	}
	compareGridPoints(t, cpu, gpu, 5e-4, 5e-3)
}

// TestGPUTraceMeritBatchMatchesSingles pins the batching contract: a system
// traced in a batch must produce exactly the same ray results as the same
// system traced alone. The kernel is deterministic per ray, and each ray
// carries its own system index, so batching cannot change arithmetic order.
// TestGPUTraceFieldGridExemptApertureMatchesCPU pins the GPU merit kernel's
// per-surface exempt bit: the reference/image surface aperture is ignored in
// search on both CPU and GPU, while the physical CPU trace still clips there.
func TestGPUTraceFieldGridExemptApertureMatchesCPU(t *testing.T) {
	dev := openTestGPU(t)
	gc := glass.NewCatalog()
	surfs := []types.Surface{
		{ID: 1, Type: "sphere", Curvature: 0.02, Thickness: 5, Material: types.Material{ND: 1.5168, VD: 64.17}, Diameter: 30, Role: "stop"},
		{ID: 2, Type: "sphere", Curvature: -0.02, Thickness: 100, Material: types.Material{}, Diameter: 30},
		{ID: 3, Type: "sphere", Curvature: 0, Thickness: 0, Material: types.Material{}, Diameter: 2},
	}
	surface.Precompute(surfs)
	cfg := config{id: "test", surfaces: surfs, stopSurface: 1, refSurface: 3,
		pupilResolved: true, pupilZ: 0, pupilZs: map[float64]float64{20: 0},
		fields: []types.FieldItem{{AngleDeg: 20}}}
	o := &Optimizer{configs: []config{cfg}, gpuDevice: dev, numRays: 64, gridMargin: 1.0, workers: 1,
		allowSurfaceCrossing: true, exemptReferenceAperture: true}
	opts := o.searchTraceOptionsFor(&cfg, surfs)
	cpu, _ := dls.TraceFieldGridWithTypeOptions(gc, surfs, 1, 0, 20, []float64{0, 1}, testWavelength,
		1.0, 64, 0, 1, 0, nil, types.GridPolar, opts)
	gpu, _, ok := o.gpuTraceFieldGridWithOptions(gc, surfs, &cfg, 20, testWavelength,
		1.0, 64, 0, 0, nil, types.GridPolar, appliedPupil{}, opts)
	if !ok {
		t.Fatalf("gpu trace not used")
	}
	compareGridPoints(t, cpu, gpu, 5e-4, 5e-3)

	physical, _ := dls.TraceFieldGridWithTypeOptions(gc, surfs, 1, 0, 20, []float64{0, 1}, testWavelength,
		1.0, 64, 0, 1, 0, nil, types.GridPolar, types.TraceOptions{})
	if countOK(physical) >= countOK(cpu) {
		t.Fatalf("physical survivors %d are not below exempt search survivors %d; test does not exercise the exemption",
			countOK(physical), countOK(cpu))
	}
}

func TestGPUTraceMeritBatchMatchesSingles(t *testing.T) {
	dev := openTestGPU(t)
	gc := glass.NewCatalog()

	build := func(curv float64) []types.Surface {
		s := []types.Surface{
			{ID: 1, Type: "sphere", Curvature: curv, Thickness: 5, Material: types.Material{ND: 1.5168, VD: 64.17}, Diameter: 50},
			{ID: 2, Type: "sphere", Curvature: -0.01, Thickness: 100, Material: types.Material{}, Diameter: 50},
			{ID: 3, Type: "image", Diameter: 50},
		}
		surface.Precompute(s)
		return s
	}
	surfsA := build(0.02)
	surfsB := build(0.021)

	mk := func(surfs []types.Surface, angle float64) seedgpu.MeritSystem {
		cfg := config{id: "t", surfaces: surfs, stopSurface: 1, pupilResolved: true, pupilZ: 0,
			pupilZs: map[float64]float64{angle: 0}, fields: []types.FieldItem{{AngleDeg: angle}}}
		o := &Optimizer{configs: []config{cfg}, gpuDevice: dev, numRays: 64, gridMargin: 1.0}
		sys, ok := o.gpuFieldGridInput(gc, surfs, &cfg, angle, testWavelength, 1.0, 64, 0, 0, nil, types.GridPolar, appliedPupil{})
		if !ok {
			t.Fatalf("prepare system at angle %v failed", angle)
		}
		return sys
	}
	sysA := mk(surfsA, 0)
	sysB := mk(surfsB, 10)

	soloA, err := dev.TraceMerit(sysA.Surfaces, sysA.Rays, false, true)
	if err != nil {
		t.Fatalf("solo A: %v", err)
	}
	soloB, err := dev.TraceMerit(sysB.Surfaces, sysB.Rays, false, true)
	if err != nil {
		t.Fatalf("solo B: %v", err)
	}
	batch, err := dev.TraceMeritBatch([]seedgpu.MeritSystem{sysA, sysB}, false, false)
	if err != nil {
		t.Fatalf("batch: %v", err)
	}
	if len(batch) != 2 || len(batch[0]) != len(soloA) || len(batch[1]) != len(soloB) {
		t.Fatalf("batch shape = %d systems", len(batch))
	}
	checkSame := func(label string, want, got []seedgpu.MeritResult) {
		for i := range want {
			if want[i].OK != got[i].OK || want[i].X != got[i].X || want[i].Y != got[i].Y || want[i].OPL != got[i].OPL {
				t.Fatalf("%s ray %d differs: solo=(%v,%v,%v,%v) batch=(%v,%v,%v,%v)", label, i,
					want[i].OK, want[i].X, want[i].Y, want[i].OPL,
					got[i].OK, got[i].X, got[i].Y, got[i].OPL)
			}
		}
	}
	checkSame("A", soloA, batch[0])
	checkSame("B", soloB, batch[1])

	// The glass-sweep fast path skips heights: verdicts/positions must match
	// the full trace, while Heights stays nil.
	if len(soloA) == 0 || len(soloA[0].Heights) == 0 {
		t.Fatal("full trace did not return heights")
	}
	noHeights, err := dev.TraceMeritBatchNoHeights([]seedgpu.MeritSystem{sysA, sysB}, false, false)
	if err != nil {
		t.Fatalf("no-heights batch: %v", err)
	}
	if len(noHeights) != 2 || len(noHeights[0]) != len(soloA) || len(noHeights[1]) != len(soloB) {
		t.Fatalf("no-heights batch shape = %d systems", len(noHeights))
	}
	checkSame("A/no-heights", soloA, noHeights[0])
	checkSame("B/no-heights", soloB, noHeights[1])
	for _, sys := range noHeights {
		for i, r := range sys {
			if r.Heights != nil {
				t.Fatalf("no-heights ray %d returned %d heights", i, len(r.Heights))
			}
		}
	}
}

// TestPrecomputeGridsGPUBatchMatchesCPU drives the real batching glue: every
// scheduled grid of one evaluation is prepared, traced in one dispatch, and
// stored in the cache. Each cached grid must match the CPU trace for its key.
func TestPrecomputeGridsGPUBatchMatchesCPU(t *testing.T) {
	dev := openTestGPU(t)
	gc := glass.NewCatalog()
	surfs := benchSurfaces()
	wl := testWavelength

	mkTerm := func(idx int, angle float64) meritTerm {
		return meritTerm{kind: dls.MeritSpotRMS, fieldIndex: idx, fieldAngle: angle, wavelength: wl, weight: 1}
	}
	cfg := &config{
		id: "t", surfaces: surfs, stopSurface: 3,
		pupilResolved: true, pupilZ: 0,
		pupilZs: map[float64]float64{0: 0, 10: 0},
		fields:  []types.FieldItem{{AngleDeg: 0}, {AngleDeg: 10}},
		meritTerms: []meritTerm{
			mkTerm(0, 0), mkTerm(1, 10),
		},
	}
	o := &Optimizer{configs: []config{*cfg}, gpuDevice: dev, numRays: 64, gridMargin: 1.0, workers: 1}
	cache := newEvalGridCache()
	o.precomputeGrids(cfg, surfs, gc, cache, appliedPupil{})
	if len(cache.spots) != 2 {
		t.Fatalf("cached %d grids, want 2", len(cache.spots))
	}
	for key, gpuPts := range cache.spots {
		pupilZ := o.gridCentring(cfg, appliedPupil{}, key.fieldAngle)
		cpuPts, _ := dls.TraceFieldGrid(gc, surfs, cfg.stopSurface, pupilZ, key.fieldAngle, []float64{0, 1}, key.wavelength, o.gridMargin, o.numRays, o.gridRotation, 1, 0, nil)
		if len(cpuPts) != len(gpuPts) {
			t.Fatalf("field %v: %d points, want %d", key.fieldAngle, len(gpuPts), len(cpuPts))
		}
		for i := range cpuPts {
			if cpuPts[i].OK != gpuPts[i].OK {
				t.Fatalf("field %v ray %d OK %v != %v", key.fieldAngle, i, gpuPts[i].OK, cpuPts[i].OK)
			}
			if cpuPts[i].OK && (math.Abs(cpuPts[i].X-gpuPts[i].X) > 5e-4 || math.Abs(cpuPts[i].Y-gpuPts[i].Y) > 5e-4) {
				t.Fatalf("field %v ray %d xy cpu=(%v,%v) gpu=(%v,%v)", key.fieldAngle, i, cpuPts[i].X, cpuPts[i].Y, gpuPts[i].X, gpuPts[i].Y)
			}
		}
	}
}

// TestGPUTraceMeritCoalescedMatchesSingles submits several requests at once, as
// a Jacobian sweep does, and checks that the scheduler splits the coalesced
// result back per request exactly as each request traces on its own.
func TestGPUTraceMeritCoalescedMatchesSingles(t *testing.T) {
	dev := openTestGPU(t)
	gc := glass.NewCatalog()

	buildSurfs := func(curv float64) []types.Surface {
		s := []types.Surface{
			{ID: 1, Type: "sphere", Curvature: curv, Thickness: 5, Material: types.Material{ND: 1.5168, VD: 64.17}, Diameter: 50},
			{ID: 2, Type: "sphere", Curvature: -0.01, Thickness: 100, Material: types.Material{}, Diameter: 50},
			{ID: 3, Type: "image", Diameter: 50},
		}
		surface.Precompute(s)
		return s
	}
	mk := func(surfs []types.Surface, angle float64) seedgpu.MeritSystem {
		cfg := config{id: "t", surfaces: surfs, stopSurface: 1, pupilResolved: true, pupilZ: 0,
			pupilZs: map[float64]float64{angle: 0}, fields: []types.FieldItem{{AngleDeg: angle}}}
		o := &Optimizer{configs: []config{cfg}, gpuDevice: dev, numRays: 64, gridMargin: 1.0}
		sys, ok := o.gpuFieldGridInput(gc, surfs, &cfg, angle, testWavelength, 1.0, 64, 0, 0, nil, types.GridPolar, appliedPupil{})
		if !ok {
			t.Fatalf("prepare failed")
		}
		return sys
	}

	const nReq = 6
	reqs := make([][]seedgpu.MeritSystem, nReq)
	for k := range reqs {
		surfs := buildSurfs(0.02 + float64(k)*0.0001)
		reqs[k] = []seedgpu.MeritSystem{mk(surfs, 0), mk(surfs, 10)}
	}

	solo := make([][][]seedgpu.MeritResult, nReq)
	for k := range reqs {
		got, err := dev.TraceMeritBatch(reqs[k], false, false)
		if err != nil {
			t.Fatalf("solo %d: %v", k, err)
		}
		solo[k] = got
	}

	conc := make([][][]seedgpu.MeritResult, nReq)
	errs := make([]error, nReq)
	var wg sync.WaitGroup
	for k := 0; k < nReq; k++ {
		wg.Add(1)
		go func(k int) {
			defer wg.Done()
			conc[k], errs[k] = dev.TraceMeritBatch(reqs[k], false, false)
		}(k)
	}
	wg.Wait()

	for k := 0; k < nReq; k++ {
		if errs[k] != nil {
			t.Fatalf("concurrent %d: %v", k, errs[k])
		}
		if len(conc[k]) != len(solo[k]) {
			t.Fatalf("request %d: %d systems, want %d", k, len(conc[k]), len(solo[k]))
		}
		for s := range solo[k] {
			if len(conc[k][s]) != len(solo[k][s]) {
				t.Fatalf("request %d system %d: %d results, want %d", k, s, len(conc[k][s]), len(solo[k][s]))
			}
			for i := range solo[k][s] {
				a, b := solo[k][s][i], conc[k][s][i]
				if a.OK != b.OK || a.X != b.X || a.Y != b.Y || a.OPL != b.OPL {
					t.Fatalf("request %d system %d ray %d: solo=(%v,%v,%v,%v) coalesced=(%v,%v,%v,%v)", k, s, i, a.OK, a.X, a.Y, a.OPL, b.OK, b.X, b.Y, b.OPL)
				}
			}
		}
	}
}

// TestEvaluateMeritBatchMatchesSingles pins the whole batch path — prepare,
// one device trace, score — against the per-point EvaluateMerit the swarm
// falls back to. Every value must match exactly: the batch changes when the
// grids are traced, not what is computed from them.
func TestEvaluateMeritBatchMatchesSingles(t *testing.T) {
	dev := openTestGPU(t)
	gc := glass.NewCatalog()
	surfs := benchSurfaces()
	cfg := Config{
		Surfaces:     surfs,
		Variables:    []Variable{{SurfaceID: 1, Param: "curvature", Min: 0.005, Max: 0.03}},
		Fields:       []types.FieldItem{{ID: 0, AngleDeg: 0, Weight: 1}, {ID: 1, AngleDeg: 10, Weight: 1}},
		GlassCatalog: gc,
		NumRays:      64,
		StopSurface:  3,
		MeritTerms: []MeritTerm{
			{Kind: dls.MeritSpotRMS, FieldIndex: 0, FieldAngle: 0, Wavelength: testWavelength, Weight: 1, FieldWeight: 1, WavWeight: 1},
			{Kind: dls.MeritSpotRMS, FieldIndex: 1, FieldAngle: 10, Wavelength: testWavelength, Weight: 1, FieldWeight: 1, WavWeight: 1},
		},
	}
	opt := NewOptimizer(cfg)
	opt.SetGPUDevice(dev)
	opt.UpdatePupils(opt.InitialState())

	xs := [][]float64{{0.02}, {0.019}, {0.021}, {0.02}}
	batch, ok := opt.EvaluateMeritBatch(xs)
	if !ok {
		t.Fatalf("EvaluateMeritBatch fell back")
	}
	for i, x := range xs {
		single := opt.EvaluateMerit(x)
		if batch[i] != single {
			t.Fatalf("x=%v: batch merit %.17g != single %.17g", x, batch[i], single)
		}
	}
}

// TestFitManagedApertureClippingPolicy pins the optimization aperture model:
// a fixed diameter clips, a fit-managed surface (no fixed diameter) clips only
// at its computed diameter or max_diameter, and a fit-managed surface with
// neither never clips.
func TestFitManagedApertureClippingPolicy(t *testing.T) {
	gc := glass.NewCatalog()
	mk := func(fixed, computed, max float64) []types.Surface {
		s := []types.Surface{
			{ID: 1, Type: "sphere", Curvature: 0, Thickness: 5, Material: types.Material{ND: 1.5168, VD: 64.17}, Diameter: fixed, ComputedDiameter: computed, MaxDiameter: max},
			{ID: 2, Type: "sphere", Curvature: 0, Thickness: 100, Material: types.Material{}, Diameter: 200},
			{ID: 3, Type: "image", Diameter: 200},
		}
		surface.Precompute(s)
		return s
	}
	for _, tc := range []struct {
		name             string
		fixed, comp, max float64
		wantOK           bool
	}{
		{"fixed aperture clips", 0.1, 0, 0, false},
		{"fit-managed computed diameter clips", 0, 0.1, 0, false},
		{"fit-managed max diameter clips", 0, 0, 0.1, false},
		{"fit-managed without a diameter never clips", 0, 0, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			surfs := mk(tc.fixed, tc.comp, tc.max)
			pts, _ := dls.TraceFieldGrid(gc, surfs, 2, 0, 0, []float64{0, 1}, testWavelength, 1.0, 32, 0, 1, 0, nil)
			ok := 0
			for _, p := range pts {
				if p.OK {
					ok++
				}
			}
			if tc.wantOK && ok != len(pts) {
				t.Fatalf("%d/%d rays survived, want all", ok, len(pts))
			}
			if !tc.wantOK && ok == len(pts) {
				t.Fatalf("all %d rays survived, want the aperture to clip", len(pts))
			}
		})
	}
}

// TestGPUFitManagedClipMatchesCPU pins the kernel's clip diameter against the
// CPU for fit-managed surfaces: the packed value is ClipDiameter(false, false),
// so a computed diameter and a max_diameter clip exactly where the CPU does,
// and a surface with neither stays open.
func TestGPUFitManagedClipMatchesCPU(t *testing.T) {
	dev := openTestGPU(t)
	gc := glass.NewCatalog()
	mk := func(fixed, computed, max float64) []types.Surface {
		s := []types.Surface{
			{ID: 1, Type: "sphere", Curvature: 0, Thickness: 5, Material: types.Material{ND: 1.5168, VD: 64.17}, Diameter: fixed, ComputedDiameter: computed, MaxDiameter: max},
			{ID: 2, Type: "sphere", Curvature: 0, Thickness: 100, Material: types.Material{}, Diameter: 200},
			{ID: 3, Type: "image", Diameter: 200},
		}
		surface.Precompute(s)
		return s
	}
	for _, tc := range []struct {
		name             string
		fixed, comp, max float64
	}{
		{"fit-managed computed diameter", 0, 0.1, 0},
		{"fit-managed max diameter", 0, 0, 0.1},
		{"fit-managed open", 0, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			surfs := mk(tc.fixed, tc.comp, tc.max)
			cfg := config{id: "t", surfaces: surfs, stopSurface: 2, pupilResolved: true, pupilZ: 0,
				pupilZs: map[float64]float64{0: 0}, fields: []types.FieldItem{{AngleDeg: 0}}}
			o := &Optimizer{configs: []config{cfg}, gpuDevice: dev, numRays: 32, gridMargin: 1.0, workers: 1}
			pupilZ := o.gridCentring(&cfg, appliedPupil{}, 0)
			cpu, _ := dls.TraceFieldGrid(gc, surfs, 2, pupilZ, 0, []float64{0, 1}, testWavelength, 1.0, 32, 0, 1, 0, nil)
			gpu, _, ok := o.gpuTraceFieldGrid(gc, surfs, &cfg, 0, testWavelength, 1.0, 32, 0, 0, nil, types.GridPolar, appliedPupil{})
			if !ok {
				t.Fatalf("gpu trace not used")
			}
			if len(cpu) != len(gpu) {
				t.Fatalf("%d points, want %d", len(gpu), len(cpu))
			}
			for i := range cpu {
				if cpu[i].OK != gpu[i].OK {
					t.Fatalf("ray %d OK cpu=%v gpu=%v", i, cpu[i].OK, gpu[i].OK)
				}
				if cpu[i].OK && (math.Abs(cpu[i].X-gpu[i].X) > 5e-4 || math.Abs(cpu[i].Y-gpu[i].Y) > 5e-4) {
					t.Fatalf("ray %d xy cpu=(%v,%v) gpu=(%v,%v)", i, cpu[i].X, cpu[i].Y, gpu[i].X, gpu[i].Y)
				}
			}
		})
	}
}

func countOK(pts []dls.IPoint) int {
	n := 0
	for i := range pts {
		if pts[i].OK {
			n++
		}
	}
	return n
}
