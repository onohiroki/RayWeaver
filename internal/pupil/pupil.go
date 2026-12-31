package pupil

import (
	"math"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/onohiroki/rayweaver/internal/ray"
	"github.com/onohiroki/rayweaver/internal/raymath"
	"github.com/onohiroki/rayweaver/internal/types"
)

// OPLMode selects how the launch-geometry OPL tilt of a parallel angle-field
// bundle is removed. Both modes are mathematically equivalent (the projected
// origin makes the per-ray dot exactly zero); they differ only in how the ray
// positions are kept: moving the origin along the ray leaves the ray line
// unchanged but perturbs the traced OPLTotal by ~1e-15 floating-point noise,
// so the scalar form is preferred where the ray positions feed a merit grid.
type OPLMode int

const (
	// OPLLaunch moves each sample origin onto the wavefront plane through the
	// grid centre along RayDir; the recorded OPLTotal then carries no launch
	// tilt and no OPL delta is applied.
	OPLLaunch OPLMode = iota
	// OPLScalar keeps each sample origin on the zStart plane and subtracts
	// (wavefrontC - origin)·RayDir from OPLTotal, keeping the traced ray
	// positions bit-identical to a plain launch.
	OPLScalar
)

// LaunchSpec is everything needed to distribute and launch one parallel bundle
// of pupil rays: the grid pattern, its radius, the ray direction, the grid
// centre on the launch plane, an optional vignetting clip, the OPL
// normalization mode and the skip flags forwarded to the tracer. The grid type
// and ray direction are supplied by the caller exactly as the analogous
// chief/DLS/wavefront/asphere paths already build them, so a bundle stays
// consistent across every consumer of this package.
type LaunchSpec struct {
	NumRings       int // 0 = derive from NumRays via ResolvePolarDims
	NumSpokes      int // 0 = derive from NumRays or NumRings
	NumRays        int
	GridType       types.GridType
	RotationOffset float64
	// FanRays, when positive, replaces the grid with a meridional fan of that
	// many rays through the pupil centre along (FanDirX, FanDirY) (zero
	// direction defaults to +Y). FanInset is the outer-ray radius as a
	// fraction of ApertureRadius (0 defaults to 1).
	FanRays  int
	FanDirX  float64
	FanDirY  float64
	FanInset float64
	// GridRings and GridSpokes, when both positive, replace the legacy
	// NumRays-derived polar grid with raymath.PolarGridMid(rings, spokes)
	// (mid-ring samples with no centre ray).
	GridRings  int
	GridSpokes int
	// OuterRim puts the polar grid's outermost ring on the pupil rim (the device
	// kernel's ring/rings) instead of inside it ((i+1)/(rings+1)).
	OuterRim          bool
	ApertureRadius    float64
	RayDir            types.Vec3
	CentreX           float64 // grid centre on the zStart plane (pupil offset)
	CentreY           float64
	ZStart            float64
	Vig               *types.VignettingDef // nil = no vignetting clip
	OPLMode           OPLMode
	SkipApertureCheck bool
	// SkipComputedApertureCheck ignores a fit surface's computed_diameter (the
	// solver policy: only fixed diameters and max caps clip). IgnoreOpenApertureCaps
	// opens surfaces without a fixed diameter entirely, so a fit measurement is
	// not clipped by the cap it is about to size; fixed apertures and the stop
	// keep bounding the beam either way.
	SkipComputedApertureCheck bool
	IgnoreOpenApertureCaps    bool
	// VirtualMiss forwards types.Ray.VirtualMiss: a missed surface is extended
	// to its vertex tangent plane instead of ending the ray.
	VirtualMiss bool
	// SoftTrace forwards types.Ray.SoftTrace: every surface failure is recorded
	// as a signed margin instead of ending the trace.
	SoftTrace bool
	// SkipField forwards types.Ray.SkipField: skip the 3D field transport for
	// grid traces that only consume position/OPL/intensity.
	SkipField bool
	// TraceOptions carries non-physical relaxations for optimisation traces
	// (forwarded to types.Ray).
	TraceOptions types.TraceOptions
	// HeightOrigin, when non-nil, launches a finite-conjugate bundle from the
	// object point: every sample origin is HeightOrigin and its direction
	// points from there through the grid sample. No OPL delta is applied.
	HeightOrigin *types.Vec3
	// Remap, when non-nil, moves every grid point into the ellipse it
	// describes — centre (DecenterX/Y·ApertureRadius), semi-axes
	// (1−CompressionX/Y)·ApertureRadius, rotated by atan(Tangent) — before the
	// launch, so one full grid re-lays over that (measured) effective pupil
	// instead of a concentric disc of reduced radius. Each cell's Area is
	// scaled by the map's determinant ((1−CompressionX)·(1−CompressionY)),
	// keeping the flux weight of the remapped cell. Nil keeps the plain grid;
	// the vignetting clip below is still applied afterwards.
	Remap *types.VignettingDef
	// StopGrid, when non-nil, defines the grid on the clear aperture of the
	// physical stop instead of the entrance-pupil plane. The grid radius is the
	// stop's Diameter/2; every grid point is a target on the stop surface
	// (surface-local X/Y) and the launch state is solved so the traced ray
	// passes through that point exactly. ApertureRadius is still the entrance-
	// pupil-scale radius used to report Sample.PupilX/PupilY (the launch itself
	// is not restricted to it).
	StopGrid *StopGridSpec
}

// StopGridSpec names the physical stop whose clear aperture defines a launch
// grid. The surfaces must be precomputed (GlobalToLocal/PhysicalZ) and the
// engine carries the glass catalog used to solve the launch rays.
type StopGridSpec struct {
	SurfaceID  int
	Surfaces   []types.Surface
	Engine     *ray.Engine
	Wavelength float64
}

// Sample is one pupil ray: the absolute launch offset, the launch state, the
// OPL delta applied for the wavefront-plane normalization and — once traced —
// the per-surface results plus OPL/intensity aggregates.
type Sample struct {
	PupilX, PupilY float64 // relative grid offsets (unit aperture cell coords × radius; centre applied to Origin)
	Area           float64 // pupil-cell area weight
	Origin         types.Vec3
	Dir            types.Vec3
	OPLDelta       float64 // subtracted from OPLTotal to null the launch tilt
	// Skip flags forwarded to the tracer.
	SkipApertureCheck         bool
	SkipComputedApertureCheck bool
	IgnoreOpenApertureCaps    bool
	// VirtualMiss extends the ray through a missed surface's vertex tangent
	// plane (types.Ray.VirtualMiss).
	VirtualMiss bool
	// SoftTrace traces through every failure recording signed margins
	// (types.Ray.SoftTrace).
	SoftTrace bool
	// SkipField skips the 3D field transport (types.Ray.SkipField).
	SkipField bool
	// TraceOptions forwards non-physical optimisation relaxations to the ray.
	TraceOptions types.TraceOptions
	// Filled by Trace.
	OK        bool
	Err       string
	ErrorCode string  // trace error code (empty when OK)
	OPL       float64 // OPLTotal - OPLDelta
	Intensity float64 // (IntensityS + IntensityP) / 2 at the last surface
	Surfaces  []types.SurfaceResult
	// Slab, when non-nil, is the shared backing array from which Surfaces was
	// sliced (set by Trace when the slab allocator is active). The GC collects
	// the slab once all samples and any downstream references are freed.
	Slab []types.SurfaceResult
}

// surfaceResultSlabs reuses the backing arrays for the per-ray surface results
// produced by Trace. Merit evaluation traces many grids and immediately
// reduces the detailed per-surface results to scalar IPoints; allocating a
// fresh nRays×nSurfaces slab for every field/wavelength/Jacobian point caused
// the dominant allocation churn in escape profiles. Call Release after the
// caller has copied the values it needs out of Samples.
var surfaceResultSlabs struct {
	sync.Mutex
	free [][]types.SurfaceResult
}

// surfaceResultSlabPoolSize keeps enough slabs for every concurrently running
// pupil trace (gridTraceSem bounds those to GOMAXPROCS, and nested traces can
// hold a couple per worker). The old cap of 4 was smaller than the common
// concurrency, so every trace past the fourth reallocated its whole
// nRays×nSurfaces slab and fed it to the GC.
var surfaceResultSlabPoolSize = max(16, 4*runtime.GOMAXPROCS(0))

// gridPointsKey captures every LaunchSpec field that determines the pupil
// grid geometry. Aperture radius is included because the point coordinates
// depend on it; keeping the exact computed points (rather than rescaling a
// unit grid) preserves bit-identical launch geometry.
type gridPointsKey struct {
	fanRays        int
	fanInset       float64
	fanDirX        float64
	fanDirY        float64
	gridRings      int
	gridSpokes     int
	numRays        int
	gridType       types.GridType
	rotationOffset float64
	apertureRadius float64
	numRings       int
	numSpokes      int
	outerRim       bool
}

// gridPointsCache memoises the deterministic launch grids. Optimisation traces
// the same field/wavelength grids thousands of times; without the cache each
// trace recomputes rings*spokes sin/cos pairs (the dominant allocation and a
// measurable share of CPU in the demo profile). Entries are bounded so a run
// whose aperture changes every iteration cannot grow the cache without limit.
var gridPointsCache struct {
	sync.Mutex
	entries map[gridPointsKey][]raymath.GridPoint
}

const gridPointsCacheLimit = 32

func cachedGridPoints(spec LaunchSpec) []raymath.GridPoint {
	key := gridPointsKey{
		fanRays:        spec.FanRays,
		fanInset:       spec.FanInset,
		fanDirX:        spec.FanDirX,
		fanDirY:        spec.FanDirY,
		gridRings:      spec.GridRings,
		gridSpokes:     spec.GridSpokes,
		numRays:        spec.NumRays,
		gridType:       spec.GridType,
		rotationOffset: spec.RotationOffset,
		apertureRadius: spec.ApertureRadius,
		numRings:       spec.NumRings,
		numSpokes:      spec.NumSpokes,
		outerRim:       spec.OuterRim,
	}
	gridPointsCache.Lock()
	if pts, ok := gridPointsCache.entries[key]; ok {
		gridPointsCache.Unlock()
		return pts
	}
	gridPointsCache.Unlock()

	var pts []raymath.GridPoint
	switch {
	case spec.FanRays > 0:
		pts = raymath.FanGrid(spec.FanRays, spec.ApertureRadius, spec.FanInset, spec.FanDirX, spec.FanDirY)
	case spec.GridRings > 0 && spec.GridSpokes > 0:
		pts = raymath.PolarGridMid(spec.GridRings, spec.GridSpokes, spec.ApertureRadius, spec.RotationOffset, spec.OuterRim)
	default:
		pts = raymath.PupilGridOuter(spec.NumRays, spec.ApertureRadius, spec.GridType, spec.RotationOffset, spec.NumRings, spec.NumSpokes, spec.OuterRim)
	}

	gridPointsCache.Lock()
	if gridPointsCache.entries == nil {
		gridPointsCache.entries = make(map[gridPointsKey][]raymath.GridPoint)
	}
	if existing, ok := gridPointsCache.entries[key]; ok {
		gridPointsCache.Unlock()
		return existing
	}
	if len(gridPointsCache.entries) >= gridPointsCacheLimit {
		clear(gridPointsCache.entries)
	}
	gridPointsCache.entries[key] = pts
	gridPointsCache.Unlock()
	return pts
}

// tracePrep holds the per-trace lookup tables shared by every ray: the
// material->index map, per-surface indices and per-path surface ranks. They
// are rebuilt for each Trace call (surfaces can change between calls) but the
// backing map and slices are recycled to avoid allocating per grid trace.
type tracePrep struct {
	idxByMat   map[types.Material]float64
	surfaceIdx []float64
	pathRanks  []int
}

var tracePrepPool struct {
	sync.Mutex
	free []*tracePrep
}

var tracePrepPoolSize = max(16, 4*runtime.GOMAXPROCS(0))

func acquireTracePrep() *tracePrep {
	tracePrepPool.Lock()
	defer tracePrepPool.Unlock()
	if n := len(tracePrepPool.free); n > 0 {
		p := tracePrepPool.free[n-1]
		tracePrepPool.free[n-1] = nil
		tracePrepPool.free = tracePrepPool.free[:n-1]
		return p
	}
	return new(tracePrep)
}

func releaseTracePrep(p *tracePrep) {
	if p == nil {
		return
	}
	if p.idxByMat != nil {
		clear(p.idxByMat)
	}
	p.surfaceIdx = p.surfaceIdx[:0]
	p.pathRanks = p.pathRanks[:0]
	tracePrepPool.Lock()
	if len(tracePrepPool.free) < tracePrepPoolSize {
		tracePrepPool.free = append(tracePrepPool.free, p)
	}
	tracePrepPool.Unlock()
}

// prepare fills p for one trace, matching IndexByMaterial and surfaceIndices
// semantics exactly.
func (p *tracePrep) prepare(engine *ray.Engine, path []int, surfaces []types.Surface, wavelength float64) (map[types.Material]float64, []float64, []int) {
	var idxByMat map[types.Material]float64
	if engine != nil && engine.Glass != nil && len(surfaces) > 0 {
		if p.idxByMat == nil {
			p.idxByMat = make(map[types.Material]float64, len(surfaces))
		} else {
			clear(p.idxByMat)
		}
		idxByMat = p.idxByMat
		for i := range surfaces {
			mat := surfaces[i].Material
			if _, ok := idxByMat[mat]; ok {
				continue
			}
			n, err := engine.Glass.RefractiveIndex(mat, wavelength)
			if err != nil {
				continue
			}
			idxByMat[mat] = n
		}
	} else {
		idxByMat = nil
	}

	var surfaceIdx []float64
	if len(surfaces) > 0 {
		if cap(p.surfaceIdx) < len(surfaces) {
			p.surfaceIdx = make([]float64, len(surfaces))
		} else {
			p.surfaceIdx = p.surfaceIdx[:len(surfaces)]
		}
		surfaceIdx = p.surfaceIdx
		for i := range surfaces {
			mat := surfaces[i].Material
			if n, ok := idxByMat[mat]; ok {
				surfaceIdx[i] = n
				continue
			}
			if engine == nil || engine.Glass == nil {
				surfaceIdx[i] = 1.0
				continue
			}
			n, _ := engine.Glass.RefractiveIndex(mat, wavelength)
			surfaceIdx[i] = n
		}
	}

	if cap(p.pathRanks) < len(path) {
		p.pathRanks = make([]int, len(path))
	} else {
		p.pathRanks = p.pathRanks[:len(path)]
	}
	pathRanks := p.pathRanks
	for i, id := range path {
		pathRanks[i] = -1
		for k := range surfaces {
			if surfaces[k].ID == id {
				pathRanks[i] = k
				break
			}
		}
	}
	return idxByMat, surfaceIdx, pathRanks
}

// GridCentre returns the grid centre on the zStart plane whose ray in the
// given direction passes through the entrance-pupil centre (0, 0, pupilZ).
// Vector-based (no tanθ), degrading to the wavefront plane through the pupil
// at grazing incidence instead of diverging.
func GridCentre(rayDir types.Vec3, pupilZ, zStart float64) (x, y float64) {
	gc := raymath.WavefrontGridCenter(types.Vec3{Z: pupilZ}, rayDir, zStart)
	return gc.X, gc.Y
}

// Launch distributes the pupil grid and builds the per-ray launch states,
// applying the vignetting clip and the OPL normalization selection. It does
// not trace anything. The returned samples are in a deterministic order.
func Launch(spec LaunchSpec) []Sample {
	return LaunchInto(spec, nil)
}

// LaunchInto is Launch writing into a caller-owned sample buffer. When dst has
// enough capacity the backing array is reused, so a caller that traces grids
// repeatedly can avoid allocating a new []Sample for every field/wavelength.
func LaunchInto(spec LaunchSpec, dst []Sample) []Sample {
	if spec.StopGrid != nil {
		if samples := launchStopGrid(spec); samples != nil {
			return samples
		}
	}
	pts := cachedGridPoints(spec)
	wavefrontC := types.Vec3{X: spec.CentreX, Y: spec.CentreY, Z: spec.ZStart}

	// Ellipse remap (LaunchSpec.Remap): a grid point p on the nominal pupil
	// disc (|p| <= ApertureRadius) is moved to the ellipse point
	// c + R(theta)·((1−Cx)·R·px/R, (1−Cy)·R·py/R), and its cell area is scaled
	// by the map's determinant (1−Cx)·(1−Cy). A degenerate ellipse (non-positive
	// semi-axis) launches nothing instead of silently keeping the nominal grid.
	var (
		remap                       bool
		rx, ry, ra, rb, ct, st, det = 0.0, 0.0, 0.0, 0.0, 1.0, 0.0, 1.0
	)
	if spec.Remap != nil && !spec.Remap.IsZero() && spec.ApertureRadius > 0 {
		ra = (1 - spec.Remap.CompressionX) * spec.ApertureRadius
		rb = (1 - spec.Remap.CompressionY) * spec.ApertureRadius
		if !(ra > 0) || !(rb > 0) {
			return nil
		}
		theta := math.Atan(spec.Remap.Tangent)
		remap = true
		rx = spec.Remap.DecenterX * spec.ApertureRadius
		ry = spec.Remap.DecenterY * spec.ApertureRadius
		ct, st = math.Cos(theta), math.Sin(theta)
		det = (ra / spec.ApertureRadius) * (rb / spec.ApertureRadius)
	}

	out := dst[:0]
	if cap(out) < len(pts) {
		out = make([]Sample, 0, len(pts))
	}
	for _, p := range pts {
		x, y, area := p.X, p.Y, p.Area
		if remap {
			su := p.X / spec.ApertureRadius * ra
			sv := p.Y / spec.ApertureRadius * rb
			x = rx + su*ct - sv*st
			y = ry + su*st + sv*ct
			area = p.Area * det
		}
		if spec.Vig != nil && !spec.Vig.Contains(x, y, spec.ApertureRadius) {
			continue
		}
		px := spec.CentreX + x
		py := spec.CentreY + y

		s := Sample{
			PupilX:                    x,
			PupilY:                    y,
			Area:                      area,
			SkipApertureCheck:         spec.SkipApertureCheck,
			SkipComputedApertureCheck: spec.SkipComputedApertureCheck,
			IgnoreOpenApertureCaps:    spec.IgnoreOpenApertureCaps,
			VirtualMiss:               spec.VirtualMiss,
			SoftTrace:                 spec.SoftTrace,
			SkipField:                 spec.SkipField,
			TraceOptions:              spec.TraceOptions,
		}
		if spec.HeightOrigin != nil {
			s.Origin = *spec.HeightOrigin
			s.Dir = types.Vec3{
				X: px - spec.HeightOrigin.X,
				Y: py - spec.HeightOrigin.Y,
				Z: spec.ZStart - spec.HeightOrigin.Z,
			}.Normalize()
		} else {
			switch spec.OPLMode {
			case OPLScalar:
				origin := types.Vec3{X: px, Y: py, Z: spec.ZStart}
				s.Origin = origin
				s.Dir = spec.RayDir
				s.OPLDelta = wavefrontC.Subtract(origin).Dot(spec.RayDir)
			default: // OPLLaunch
				s.Origin = raymath.ProjectOntoWavefront(
					types.Vec3{X: px, Y: py, Z: spec.ZStart}, wavefrontC, spec.RayDir)
				s.Dir = spec.RayDir
			}
		}
		out = append(out, s)
	}
	return out
}

// IndexByMaterial precomputes the refractive index of every distinct surface
// material at wavelength. The returned map is read-only during the parallel
// trace, so concurrent readers need no lock. Returns nil when the engine has no
// glass catalog, in which case TraceRay falls back to a per-call lookup.
func IndexByMaterial(engine *ray.Engine, surfaces []types.Surface, wavelength float64) map[types.Material]float64 {
	if engine == nil || engine.Glass == nil || len(surfaces) == 0 {
		return nil
	}
	m := make(map[types.Material]float64, len(surfaces))
	for i := range surfaces {
		mat := surfaces[i].Material
		if _, ok := m[mat]; ok {
			continue
		}
		n, err := engine.Glass.RefractiveIndex(mat, wavelength)
		if err != nil {
			continue
		}
		m[mat] = n
	}
	return m
}

// Trace traces every sample in parallel over `workers` goroutines, writing the
// per-surface results, OPL (with the sample's launch-tilt delta removed) and
// the last-surface intensity back into the slice by index, so the outcome is
// deterministic regardless of worker count.
func Trace(engine *ray.Engine, path []int, surfaces []types.Surface,
	samples []Sample, wavelength float64, pol types.JonesVector, workers int) {
	n := len(samples)
	if n == 0 {
		return
	}
	if workers < 1 {
		workers = runtime.NumCPU()
	}
	if workers > n {
		workers = n
	}

	// Resolve each distinct surface material's refractive index once, then share
	// the read-only map with every ray so TraceRay skips the catalog's locked
	// index cache on the per-surface, per-ray hot path. The lookup tables are
	// recycled across calls.
	prep := acquireTracePrep()
	defer releaseTracePrep(prep)
	idxByMat, surfaceIdx, pathRanks := prep.prepare(engine, path, surfaces, wavelength)

	// Pre-allocate a single slab for all per-surface results and hand out
	// sub-slices, one per ray.  This eliminates the per-ray allocation that
	// previously dominated the heap profile (1.17 TB over a full escape run).
	pathLen := len(path)
	slab := acquireSurfaceResultSlab(n * pathLen)
	for i := range samples {
		samples[i].Surfaces = slab[i*pathLen : i*pathLen : (i+1)*pathLen]
	}
	samples[0].Slab = slab // keep the backing array alive through the samples

	// tb is passed by value to the tracing helpers so no per-trace closure is
	// heap-allocated (the old traceOne closure escaped even on the workers==1
	// path used by optimisation grid traces).
	tb := traceBatch{
		engine:     engine,
		path:       path,
		surfaces:   surfaces,
		samples:    samples,
		wavelength: wavelength,
		pol:        pol,
		idxByMat:   idxByMat,
		surfaceIdx: surfaceIdx,
		pathRanks:  pathRanks,
	}

	if workers <= 1 {
		for i := 0; i < n; i++ {
			tb.traceOne(i)
		}
		return
	}

	// Fixed worker pool: a constant number of goroutines pull ray indices from a
	// shared counter, instead of spawning one goroutine per ray. The per-ray
	// goroutine spawn made the runtime scheduler's work-stealing/spinning a
	// dominant profile cost; the pool keeps the goroutine count constant.
	var next int64
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go traceWorker(&wg, &next, n, tb)
	}
	wg.Wait()
}

type traceBatch struct {
	engine     *ray.Engine
	path       []int
	surfaces   []types.Surface
	samples    []Sample
	wavelength float64
	pol        types.JonesVector
	idxByMat   map[types.Material]float64
	surfaceIdx []float64
	pathRanks  []int
}

func traceWorker(wg *sync.WaitGroup, next *int64, n int, tb traceBatch) {
	defer wg.Done()
	for {
		i := int(atomic.AddInt64(next, 1)) - 1
		if i >= n {
			return
		}
		tb.traceOne(i)
	}
}

// traceOne writes only its own slot, so the result is independent of the
// worker schedule (deterministic for any worker count).
func (tb *traceBatch) traceOne(i int) {
	s := &tb.samples[i]
	r := types.Ray{
		Wavelength:                tb.wavelength,
		Initial:                   types.RayState{Origin: s.Origin, Direction: s.Dir},
		Path:                      tb.path,
		Jones:                     tb.pol,
		IndexByMaterial:           tb.idxByMat,
		SurfaceIndices:            tb.surfaceIdx,
		PathRanks:                 tb.pathRanks,
		SkipApertureCheck:         s.SkipApertureCheck,
		SkipComputedApertureCheck: s.SkipComputedApertureCheck,
		IgnoreOpenApertureCaps:    s.IgnoreOpenApertureCaps,
		VirtualMiss:               s.VirtualMiss,
		SoftTrace:                 s.SoftTrace,
		SkipField:                 s.SkipField,
		AllowSurfaceCrossing:      s.TraceOptions.AllowSurfaceCrossing,
		ExemptApertureSurface:     s.TraceOptions.ExemptApertureSurface,
	}
	s.Surfaces, s.ErrorCode = tb.engine.TraceRayInto(r, tb.surfaces, false, s.Surfaces)

	if s.ErrorCode != "" {
		switch s.ErrorCode {
		case string(ray.ErrMissedSurface):
			s.Err = "ray missed surface"
		case string(ray.ErrApertureStop):
			s.Err = "ray missed surface (aperture stop)"
		case string(ray.ErrTIR):
			s.Err = "total internal reflection"
		default:
			s.Err = s.ErrorCode
		}
		return
	}
	last := s.Surfaces[len(s.Surfaces)-1]
	s.OK = true
	// A virtual hit is a point on the extended ray, not a physical
	// intersection: the ray must not count as a survivor even though it
	// reached the end of the path.
	for _, sr := range s.Surfaces {
		if sr.Interaction == types.Virtual {
			s.OK = false
			break
		}
	}
	s.Intensity = (last.IntensityS + last.IntensityP) / 2
	s.OPL = last.OPL - s.OPLDelta
}

// Release returns Trace's shared per-surface result slab to the pool and drops
// the Samples' references to it. It must only be called after all reads of
// Sample.Surfaces/Slab are complete. Scalar values (OK, OPL, Intensity, etc.)
// remain untouched. Samples that had to grow an individual slice for an error
// result are detached as well and become collectible normally.
func Release(samples []Sample) {
	if len(samples) == 0 {
		return
	}
	slab := samples[0].Slab
	for i := range samples {
		samples[i].Surfaces = nil
		samples[i].Slab = nil
		samples[i].Err = ""
		samples[i].ErrorCode = ""
	}
	if len(slab) == 0 {
		return
	}
	// The pupil tracer always traces with detail=false, so SurfaceResult's
	// optional pointer fields are always nil in a pooled slab. Keep the
	// backing arrays across GC cycles instead of relying on sync.Pool (which
	// is drained at every collection) so repeated grids reuse one slab.
	surfaceResultSlabs.Lock()
	if len(surfaceResultSlabs.free) < surfaceResultSlabPoolSize {
		surfaceResultSlabs.free = append(surfaceResultSlabs.free, slab[:0])
	}
	surfaceResultSlabs.Unlock()
}

func acquireSurfaceResultSlab(n int) []types.SurfaceResult {
	if n <= 0 {
		return nil
	}
	surfaceResultSlabs.Lock()
	defer surfaceResultSlabs.Unlock()
	free := surfaceResultSlabs.free
	best := -1
	for i, slab := range free {
		if cap(slab) >= n && (best < 0 || cap(slab) < cap(free[best])) {
			best = i
		}
	}
	if best >= 0 {
		slab := free[best][:n]
		free[best] = free[len(free)-1]
		surfaceResultSlabs.free = free[:len(free)-1]
		return slab
	}
	return make([]types.SurfaceResult, n)
}
