package psf

import (
	"math"
	"runtime"
	"sync"

	"github.com/onohiroki/rayweaver/internal/types"
)

// ImageGridSpec describes the flat image-plane sampling. The grid is square
// (NX = NY) and centred on the field's chief-ray image point.
type ImageGridSpec struct {
	NX, NY int
	X0, Y0 float64 // corner (lower-left) in global coordinates
	DX, DY float64 // pixel size (mm)
}

// FieldGrid is the computed complex electric field on the flat image plane,
// stored row-major (index = y*NX + x).
type FieldGrid struct {
	Spec      ImageGridSpec
	Ex, Ey    []complex128
	Ez        []complex128
	Intensity []float64
}

// NewFieldGrid allocates a FieldGrid with the given spec.
func NewFieldGrid(spec ImageGridSpec) *FieldGrid {
	n := spec.NX * spec.NY
	return &FieldGrid{
		Spec:      spec,
		Ex:        make([]complex128, n),
		Ey:        make([]complex128, n),
		Ez:        make([]complex128, n),
		Intensity: make([]float64, n),
	}
}

// newIntensityGrid allocates a FieldGrid carrying only the intensity plane.
// Internal accumulation grids that only feed Peak()/energy use this instead of
// NewFieldGrid so they do not allocate three unused complex field planes.
func newIntensityGrid(spec ImageGridSpec) *FieldGrid {
	return &FieldGrid{Spec: spec, Intensity: make([]float64, spec.NX*spec.NY)}
}

// ComputeField evaluates the direct vector Huygens integral of the wavefront
// samples onto the flat image plane:
//
//	E(P) = (1/λ) · Σ_j E_j · exp(ik(OPL_j + n·R_j)) · K_j · ΔA_j / R_j
//
// with R_j = |P - q_j| and the obliquity factor K_j = (1 + s_j·R̂_j)/2.
// When ideal is true the OPL is replaced by a perfect converging sphere to the
// grid centre (n·|q_j - centre|), giving the diffraction-limited reference
// used for the Strehl ratio.
//
// The image-plane rows are evaluated in parallel (runtime.NumCPU() workers,
// or opts.Workers when > 0); each row writes to a disjoint slice of the
// output grid, so no locking is needed.
func ComputeField(samples []WavefrontSample, center types.Vec3, imagePlaneZ float64,
	nImage, wavelength float64, spec ImageGridSpec, ideal bool) *FieldGrid {
	return computeField(samples, center, imagePlaneZ, nImage, wavelength, spec, ideal, 0)
}

// computeField is ComputeField with an explicit worker count (0 = NumCPU).
func computeField(samples []WavefrontSample, center types.Vec3, imagePlaneZ float64,
	nImage, wavelength float64, spec ImageGridSpec, ideal bool, workers int) *FieldGrid {
	grid := NewFieldGrid(spec)
	k := 2 * math.Pi / wavelength

	// Precompute the ideal OPL reference distance for every sample once,
	// instead of recomputing it for each image-plane pixel.
	idealOPL := make([]float64, len(samples))
	if ideal {
		for i, s := range samples {
			idealOPL[i] = -nImage * s.Position.Subtract(center).Length()
		}
	}

	if workers <= 0 {
		workers = runtime.NumCPU()
	}
	if workers < 1 {
		workers = 1
	}
	if workers > spec.NY {
		workers = spec.NY
	}

	var wg sync.WaitGroup
	rowsPerWorker := (spec.NY + workers - 1) / workers
	for w := 0; w < workers; w++ {
		j0 := w * rowsPerWorker
		j1 := j0 + rowsPerWorker
		if j1 > spec.NY {
			j1 = spec.NY
		}
		if j0 >= j1 {
			continue
		}
		wg.Add(1)
		go func(j0, j1 int) {
			defer wg.Done()
			for j := j0; j < j1; j++ {
				for i := 0; i < spec.NX; i++ {
					p := types.Vec3{
						X: spec.X0 + (float64(i)+0.5)*spec.DX,
						Y: spec.Y0 + (float64(j)+0.5)*spec.DY,
						Z: imagePlaneZ,
					}
					idx := j*spec.NX + i
					var ex, ey, ez complex128
					for si := range samples {
						s := &samples[si]
						Rvec := p.Subtract(s.Position)
						R := Rvec.Length()
						if R < 1e-9 {
							continue
						}
						Rhat := Rvec.Scale(1 / R)
						obliquity := 0.5 * (1 + s.Direction.Dot(Rhat))
						if obliquity < 0 {
							obliquity = 0
						}

						opl := s.OPL
						if ideal {
							opl = idealOPL[si]
						}
						phase := k * (opl + nImage*R)
						w := obliquity * s.Area / R
						sinPhase, cosPhase := math.Sincos(phase)
						cf := complex((w*cosPhase)/wavelength, (w*sinPhase)/wavelength)
						ex += cf * s.Field.X
						ey += cf * s.Field.Y
						ez += cf * s.Field.Z
					}
					grid.Ex[idx] = ex
					grid.Ey[idx] = ey
					grid.Ez[idx] = ez
					grid.Intensity[idx] = absSq(ex) + absSq(ey) + absSq(ez)
				}
			}
		}(j0, j1)
	}
	wg.Wait()
	return grid
}

func absSq(c complex128) float64 {
	return real(c)*real(c) + imag(c)*imag(c)
}

// mulComplexFMA reproduces the generic loop's complex multiply rounding:
// real = FMA(-ai, bi, ar*br), imag = FMA(ar, bi, ai*br).
func mulComplexFMA(cf, field complex128) complex128 {
	ar, ai := real(cf), imag(cf)
	br, bi := real(field), imag(field)
	return complex(math.FMA(-ai, bi, ar*br), math.FMA(ar, bi, ai*br))
}

// absSqImagFirst rounds imag² first and fuses real² + imag².
func absSqImagFirst(c complex128) float64 {
	return math.FMA(real(c), real(c), imag(c)*imag(c))
}

// absSqRealFirst rounds real² first and fuses imag² + real².
func absSqRealFirst(c complex128) float64 {
	return math.FMA(imag(c), imag(c), real(c)*real(c))
}

// dotDirRhatGeneric reproduces the generic loop's direction·Rhat FMA order
// (Y² rounded first, then X² and Z² fused).
func dotDirRhatGeneric(d, r types.Vec3) float64 {
	return math.FMA(d.Z, r.Z, math.FMA(d.X, r.X, d.Y*r.Y))
}

// dotSelfFMA reproduces the loop's Rvec.Length() dot-product FMA order.
func dotSelfFMA(v types.Vec3) float64 {
	return math.FMA(v.Z, v.Z, math.FMA(v.Y, v.Y, v.X*v.X))
}

const (
	sincosPI4A      = 7.85398125648498535156e-1
	sincosPI4B      = 3.77489470793079817668e-8
	sincosPI4C      = 2.69515142907905952645e-15
	sincosThreshold = 1 << 29
)

var sincosSin = [...]float64{
	1.58962301576546568060e-10,
	-2.50507477628578072866e-8,
	2.75573136213857245213e-6,
	-1.98412698295895385996e-4,
	8.33333333332211858878e-3,
	-1.66666666666666307295e-1,
}

var sincosCos = [...]float64{
	-1.13585365213876817300e-11,
	2.08757008419747316778e-9,
	-2.75573141792967388112e-7,
	2.48015872888517045348e-5,
	-1.38888888888730564116e-3,
	4.16666666666665929218e-2,
}

// fieldPair is one sample set's actual + ideal (diffraction-limited reference)
// grids. The pair shares the per-pixel geometry (R, obliquity, area weight)
// across the two variants, so evaluating them in one pass is cheaper than two
// separate ComputeField calls.
type fieldPair struct {
	samples []WavefrontSample
	center  types.Vec3
	actual  *FieldGrid
	ideal   *FieldGrid
}

// computePairs evaluates several field pairs (actual + ideal) through a single
// shared row-parallel worker pool. Geometry is computed once per (pixel,
// sample) and shared between the actual and ideal phases of each pair. All
// pairs are processed by the same pool, so the CPU is fully utilised across
// them without oversubscription. workers 0 = runtime.NumCPU().
//
// A pair with a nil ideal grid (the diffraction-MTF path, which needs no
// diffraction-limited reference) skips the ideal phase entirely, saving the
// second complex accumulation of the inner loop.
func computePairs(pairs []fieldPair, imagePlaneZ, nImage, wavelength float64,
	spec ImageGridSpec, workers int) {
	if len(pairs) == 0 || spec.NX == 0 || spec.NY == 0 {
		return
	}
	k := 2 * math.Pi / wavelength

	// Precompute each pair's ideal OPL reference once.
	idealOPL := make([][]float64, len(pairs))
	for pi := range pairs {
		if pairs[pi].ideal == nil {
			continue
		}
		idealOPL[pi] = make([]float64, len(pairs[pi].samples))
		for si, s := range pairs[pi].samples {
			idealOPL[pi][si] = -nImage * s.Position.Subtract(pairs[pi].center).Length()
		}
	}

	if workers <= 0 {
		workers = runtime.NumCPU()
	}
	if workers < 1 {
		workers = 1
	}
	if workers > spec.NY {
		workers = spec.NY
	}

	if len(pairs) > 1 && pairsShareGeometry(pairs, idealOPL) {
		workersSharedGeometry(pairs, idealOPL, imagePlaneZ, nImage, k, wavelength, spec, workers)
		return
	}

	var wg sync.WaitGroup
	rowsPerWorker := (spec.NY + workers - 1) / workers
	for w := 0; w < workers; w++ {
		j0 := w * rowsPerWorker
		j1 := j0 + rowsPerWorker
		if j1 > spec.NY {
			j1 = spec.NY
		}
		if j0 >= j1 {
			continue
		}
		wg.Add(1)
		go func(j0, j1 int) {
			defer wg.Done()
			for j := j0; j < j1; j++ {
				for i := 0; i < spec.NX; i++ {
					p := types.Vec3{
						X: spec.X0 + (float64(i)+0.5)*spec.DX,
						Y: spec.Y0 + (float64(j)+0.5)*spec.DY,
						Z: imagePlaneZ,
					}
					idx := j*spec.NX + i
					for pi := range pairs {
						pr := &pairs[pi]
						withIdeal := pr.ideal != nil
						var ax, ay, az, ix, iy, iz complex128
						for si := range pr.samples {
							s := &pr.samples[si]
							Rvec := p.Subtract(s.Position)
							R := math.Sqrt(dotSelfFMA(Rvec))
							if R < 1e-9 {
								continue
							}
							Rhat := Rvec.Scale(1 / R)
							obliquity := 0.5 * (1 + dotDirRhatGeneric(s.Direction, Rhat))
							if obliquity < 0 {
								obliquity = 0
							}
							w := obliquity * s.Area / R

							// actual phase
							phaseA := k * (s.OPL + nImage*R)
							var sinA, cosA float64
							if phaseA == 0 || !(phaseA > -sincosThreshold && phaseA < sincosThreshold) {
								sinA, cosA = math.Sincos(phaseA)
							} else {
								x := math.Abs(phaseA)
								sinNeg := math.Float64bits(phaseA) >> 63
								j := uint64(x * (4 / math.Pi))
								y := float64(j)
								odd := j & 1
								j += odd
								y += float64(odd)
								j &= 7
								z := ((x - y*sincosPI4A) - y*sincosPI4B) - y*sincosPI4C
								zz := z * z
								cosA = 1.0 - 0.5*zz + zz*zz*((((((sincosCos[0]*zz)+sincosCos[1])*zz+sincosCos[2])*zz+sincosCos[3])*zz+sincosCos[4])*zz+sincosCos[5])
								sinA = z + z*zz*((((((sincosSin[0]*zz)+sincosSin[1])*zz+sincosSin[2])*zz+sincosSin[3])*zz+sincosSin[4])*zz+sincosSin[5])
								bit2 := (j >> 2) & 1
								low2 := j & 3
								swapMask := uint64(0) - ((low2 ^ (low2 >> 1)) & 1)
								sb, cb := math.Float64bits(sinA), math.Float64bits(cosA)
								sb, cb = (sb&^swapMask)|(cb&swapMask), (cb&^swapMask)|(sb&swapMask)
								sb ^= (sinNeg ^ bit2) << 63
								cb ^= (bit2 ^ (low2 >> 1)) << 63
								sinA, cosA = math.Float64frombits(sb), math.Float64frombits(cb)
							}
							cfA := complex((w*cosA)/wavelength, (w*sinA)/wavelength)
							ax += mulComplexFMA(cfA, s.Field.X)
							ay += mulComplexFMA(cfA, s.Field.Y)
							az += mulComplexFMA(cfA, s.Field.Z)

							if !withIdeal {
								continue
							}
							// ideal phase (shared geometry)
							phaseI := k * (idealOPL[pi][si] + nImage*R)
							var sinI, cosI float64
							if phaseI == 0 || !(phaseI > -sincosThreshold && phaseI < sincosThreshold) {
								sinI, cosI = math.Sincos(phaseI)
							} else {
								x := math.Abs(phaseI)
								sinNeg := math.Float64bits(phaseI) >> 63
								j := uint64(x * (4 / math.Pi))
								y := float64(j)
								odd := j & 1
								j += odd
								y += float64(odd)
								j &= 7
								z := ((x - y*sincosPI4A) - y*sincosPI4B) - y*sincosPI4C
								zz := z * z
								cosI = 1.0 - 0.5*zz + zz*zz*((((((sincosCos[0]*zz)+sincosCos[1])*zz+sincosCos[2])*zz+sincosCos[3])*zz+sincosCos[4])*zz+sincosCos[5])
								sinI = z + z*zz*((((((sincosSin[0]*zz)+sincosSin[1])*zz+sincosSin[2])*zz+sincosSin[3])*zz+sincosSin[4])*zz+sincosSin[5])
								bit2 := (j >> 2) & 1
								low2 := j & 3
								swapMask := uint64(0) - ((low2 ^ (low2 >> 1)) & 1)
								sb, cb := math.Float64bits(sinI), math.Float64bits(cosI)
								sb, cb = (sb&^swapMask)|(cb&swapMask), (cb&^swapMask)|(sb&swapMask)
								sb ^= (sinNeg ^ bit2) << 63
								cb ^= (bit2 ^ (low2 >> 1)) << 63
								sinI, cosI = math.Float64frombits(sb), math.Float64frombits(cb)
							}
							cfI := complex((w*cosI)/wavelength, (w*sinI)/wavelength)
							ix += mulComplexFMA(cfI, s.Field.X)
							iy += mulComplexFMA(cfI, s.Field.Y)
							iz += mulComplexFMA(cfI, s.Field.Z)
						}
						if pr.actual.Ex != nil {
							pr.actual.Ex[idx] = ax
							pr.actual.Ey[idx] = ay
							pr.actual.Ez[idx] = az
						}
						pr.actual.Intensity[idx] = absSqImagFirst(ax) + absSqImagFirst(ay) + absSqImagFirst(az)
						if !withIdeal {
							continue
						}
						if pr.ideal.Ex != nil {
							pr.ideal.Ex[idx] = ix
							pr.ideal.Ey[idx] = iy
							pr.ideal.Ez[idx] = iz
						}
						pr.ideal.Intensity[idx] = absSqRealFirst(ix) + absSqRealFirst(iy) + absSqRealFirst(iz)
					}
				}
			}
		}(j0, j1)
	}
	wg.Wait()
}

// pairsShareGeometry reports whether every pair samples the same reference
// wavefront geometry (position, direction, OPL and area) and uses the same
// ideal reference. RCP and LCP wavefronts of one field are traced through the
// same surfaces and differ only in their Field vectors, so the geometry, phase
// and trigonometric factors can be evaluated once for both pairs.
func pairsShareGeometry(pairs []fieldPair, idealOPL [][]float64) bool {
	base := &pairs[0]
	baseHasIdeal := base.ideal != nil
	for pi := 1; pi < len(pairs); pi++ {
		pr := &pairs[pi]
		if len(pr.samples) != len(base.samples) || (pr.ideal != nil) != baseHasIdeal {
			return false
		}
		if baseHasIdeal && len(idealOPL[pi]) != len(idealOPL[0]) {
			return false
		}
		for si := range base.samples {
			a, b := &base.samples[si], &pr.samples[si]
			if a.Position != b.Position || a.Direction != b.Direction ||
				a.OPL != b.OPL || a.Area != b.Area {
				return false
			}
			if baseHasIdeal && idealOPL[pi][si] != idealOPL[0][si] {
				return false
			}
		}
	}
	return true
}

// workersSharedGeometry evaluates several pairs whose samples share one
// wavefront geometry. The distance, obliquity, phase and complex wave factors
// are computed once per (pixel, sample); each pair only accumulates its own
// Field vector, exactly in the order the per-pair loop used.
func workersSharedGeometry(pairs []fieldPair, idealOPL [][]float64, imagePlaneZ, nImage, k, wavelength float64,
	spec ImageGridSpec, workers int) {
	samples := pairs[0].samples
	ideal := idealOPL[0]
	withIdeal := pairs[0].ideal != nil
	var wg sync.WaitGroup
	rowsPerWorker := (spec.NY + workers - 1) / workers
	for w := 0; w < workers; w++ {
		j0 := w * rowsPerWorker
		j1 := j0 + rowsPerWorker
		if j1 > spec.NY {
			j1 = spec.NY
		}
		if j0 >= j1 {
			continue
		}
		wg.Add(1)
		go func(j0, j1 int) {
			defer wg.Done()
			accA := make([]complex128, 3*len(pairs))
			accI := make([]complex128, 3*len(pairs))
			for j := j0; j < j1; j++ {
				y := spec.Y0 + (float64(j)+0.5)*spec.DY
				for i := 0; i < spec.NX; i++ {
					p := types.Vec3{
						X: spec.X0 + (float64(i)+0.5)*spec.DX,
						Y: y,
						Z: imagePlaneZ,
					}
					idx := j*spec.NX + i
					clear(accA)
					if withIdeal {
						clear(accI)
					}
					for si := range samples {
						s := &samples[si]
						Rvec := p.Subtract(s.Position)
						R := Rvec.Length()
						if R < 1e-9 {
							continue
						}
						Rhat := Rvec.Scale(1 / R)
						obliquity := 0.5 * (1 + s.Direction.Dot(Rhat))
						if obliquity < 0 {
							obliquity = 0
						}
						w := obliquity * s.Area / R
						phaseA := k * (s.OPL + nImage*R)
						var sinA, cosA float64
						if phaseA == 0 || !(phaseA > -sincosThreshold && phaseA < sincosThreshold) {
							sinA, cosA = math.Sincos(phaseA)
						} else {
							x := math.Abs(phaseA)
							sinNeg := math.Float64bits(phaseA) >> 63
							j := uint64(x * (4 / math.Pi))
							y := float64(j)
							odd := j & 1
							j += odd
							y += float64(odd)
							j &= 7
							z := ((x - y*sincosPI4A) - y*sincosPI4B) - y*sincosPI4C
							zz := z * z
							cosA = 1.0 - 0.5*zz + zz*zz*((((((sincosCos[0]*zz)+sincosCos[1])*zz+sincosCos[2])*zz+sincosCos[3])*zz+sincosCos[4])*zz+sincosCos[5])
							sinA = z + z*zz*((((((sincosSin[0]*zz)+sincosSin[1])*zz+sincosSin[2])*zz+sincosSin[3])*zz+sincosSin[4])*zz+sincosSin[5])
							bit2 := (j >> 2) & 1
							low2 := j & 3
							swapMask := uint64(0) - ((low2 ^ (low2 >> 1)) & 1)
							sb, cb := math.Float64bits(sinA), math.Float64bits(cosA)
							sb, cb = (sb&^swapMask)|(cb&swapMask), (cb&^swapMask)|(sb&swapMask)
							sb ^= (sinNeg ^ bit2) << 63
							cb ^= (bit2 ^ (low2 >> 1)) << 63
							sinA, cosA = math.Float64frombits(sb), math.Float64frombits(cb)
						}
						cfA := complex((w*cosA)/wavelength, (w*sinA)/wavelength)
						var cfI complex128
						if withIdeal {
							phaseI := k * (ideal[si] + nImage*R)
							var sinI, cosI float64
							if phaseI == 0 || !(phaseI > -sincosThreshold && phaseI < sincosThreshold) {
								sinI, cosI = math.Sincos(phaseI)
							} else {
								x := math.Abs(phaseI)
								sinNeg := math.Float64bits(phaseI) >> 63
								j := uint64(x * (4 / math.Pi))
								y := float64(j)
								odd := j & 1
								j += odd
								y += float64(odd)
								j &= 7
								z := ((x - y*sincosPI4A) - y*sincosPI4B) - y*sincosPI4C
								zz := z * z
								cosI = 1.0 - 0.5*zz + zz*zz*((((((sincosCos[0]*zz)+sincosCos[1])*zz+sincosCos[2])*zz+sincosCos[3])*zz+sincosCos[4])*zz+sincosCos[5])
								sinI = z + z*zz*((((((sincosSin[0]*zz)+sincosSin[1])*zz+sincosSin[2])*zz+sincosSin[3])*zz+sincosSin[4])*zz+sincosSin[5])
								bit2 := (j >> 2) & 1
								low2 := j & 3
								swapMask := uint64(0) - ((low2 ^ (low2 >> 1)) & 1)
								sb, cb := math.Float64bits(sinI), math.Float64bits(cosI)
								sb, cb = (sb&^swapMask)|(cb&swapMask), (cb&^swapMask)|(sb&swapMask)
								sb ^= (sinNeg ^ bit2) << 63
								cb ^= (bit2 ^ (low2 >> 1)) << 63
								sinI, cosI = math.Float64frombits(sb), math.Float64frombits(cb)
							}
							cfI = complex((w*cosI)/wavelength, (w*sinI)/wavelength)
						}
						for pi := range pairs {
							f := &pairs[pi].samples[si].Field
							off := pi * 3
							accA[off] += mulComplexFMA(cfA, f.X)
							accA[off+1] += mulComplexFMA(cfA, f.Y)
							accA[off+2] += mulComplexFMA(cfA, f.Z)
							if withIdeal {
								accI[off] += mulComplexFMA(cfI, f.X)
								accI[off+1] += mulComplexFMA(cfI, f.Y)
								accI[off+2] += mulComplexFMA(cfI, f.Z)
							}
						}
					}
					for pi := range pairs {
						pr := &pairs[pi]
						off := pi * 3
						ax, ay, az := accA[off], accA[off+1], accA[off+2]
						if pr.actual.Ex != nil {
							pr.actual.Ex[idx] = ax
							pr.actual.Ey[idx] = ay
							pr.actual.Ez[idx] = az
						}
						pr.actual.Intensity[idx] = absSqImagFirst(ax) + absSqImagFirst(ay) + absSqImagFirst(az)
						if withIdeal {
							ix, iy, iz := accI[off], accI[off+1], accI[off+2]
							if pr.ideal.Ex != nil {
								pr.ideal.Ex[idx] = ix
								pr.ideal.Ey[idx] = iy
								pr.ideal.Ez[idx] = iz
							}
							pr.ideal.Intensity[idx] = absSqImagFirst(ix) + absSqImagFirst(iy) + absSqImagFirst(iz)
						}
					}
				}
			}
		}(j0, j1)
	}
	wg.Wait()
}

// Normalize scales the intensity grid so its sum over the sampled window
// equals 1 (Σ I·Δx·Δy = 1).
func (g *FieldGrid) Normalize() {
	sum := 0.0
	for _, v := range g.Intensity {
		sum += v
	}
	if sum <= 0 || math.IsNaN(sum) {
		return
	}
	for i := range g.Intensity {
		g.Intensity[i] /= sum
	}
}

// Peak returns the peak intensity and its (x, y) coordinates in global units.
func (g *FieldGrid) Peak() (value, x, y float64) {
	best := -1.0
	bi, bj := 0, 0
	for j := 0; j < g.Spec.NY; j++ {
		for i := 0; i < g.Spec.NX; i++ {
			v := g.Intensity[j*g.Spec.NX+i]
			if v > best {
				best = v
				bi, bj = i, j
			}
		}
	}
	x = g.Spec.X0 + (float64(bi)+0.5)*g.Spec.DX
	y = g.Spec.Y0 + (float64(bj)+0.5)*g.Spec.DY
	return best, x, y
}

// Centroid returns the intensity-weighted centroid of the grid.
func (g *FieldGrid) Centroid() (x, y float64) {
	var sw, wx, wy float64
	for j := 0; j < g.Spec.NY; j++ {
		for i := 0; i < g.Spec.NX; i++ {
			w := g.Intensity[j*g.Spec.NX+i]
			if w <= 0 {
				continue
			}
			sw += w
			wx += w * (g.Spec.X0 + (float64(i)+0.5)*g.Spec.DX)
			wy += w * (g.Spec.Y0 + (float64(j)+0.5)*g.Spec.DY)
		}
	}
	if sw > 0 {
		return wx / sw, wy / sw
	}
	return 0, 0
}

// FWHM returns the full width at half maximum through the peak along the x
// and y axes (sub-pixel via linear interpolation).
func (g *FieldGrid) FWHM() (fx, fy float64) {
	peak, pi, pj := g.peakIndex()
	half := peak * 0.5
	if peak <= 0 {
		return 0, 0
	}
	fx = fwhmAxisAt(g, half, pi, pj, true)
	fy = fwhmAxisAt(g, half, pi, pj, false)
	return fx, fy
}

func (g *FieldGrid) peakIndex() (value float64, pi, pj int) {
	best := -1.0
	for j := 0; j < g.Spec.NY; j++ {
		row := g.Intensity[j*g.Spec.NX : (j+1)*g.Spec.NX]
		for i, v := range row {
			if v > best {
				best = v
				pi, pj = i, j
			}
		}
	}
	return best, pi, pj
}

func fwhmAxisAt(g *FieldGrid, half float64, pi, pj int, horizontal bool) float64 {
	d := g.Spec.DX
	if !horizontal {
		d = g.Spec.DY
	}
	width := 0.0
	for _, sign := range []int{1, -1} {
		prev := g.Intensity[pj*g.Spec.NX+pi]
		step := 0.0
		for n := 1; ; n++ {
			i, j := pi+sign*n, pj
			if !horizontal {
				i, j = pi, pj+sign*n
			}
			if i < 0 || i >= g.Spec.NX || j < 0 || j >= g.Spec.NY {
				break
			}
			v := g.Intensity[j*g.Spec.NX+i]
			if v >= half {
				prev = v
				continue
			}
			// Crossed the half-maximum between prev and v. Linear interp.
			t := (half - v) / (prev - v)
			step = (float64(n) - t) * d
			break
		}
		width += step
	}
	return width
}

// EncircledEnergy returns the fraction of total intensity within radius r of
// the given centre (the grid centroid by convention).
func (g *FieldGrid) EncircledEnergy(cx, cy float64, radius float64) float64 {
	total := 0.0
	inside := 0.0
	for j := 0; j < g.Spec.NY; j++ {
		for i := 0; i < g.Spec.NX; i++ {
			v := g.Intensity[j*g.Spec.NX+i]
			total += v
			x := g.Spec.X0 + (float64(i)+0.5)*g.Spec.DX
			y := g.Spec.Y0 + (float64(j)+0.5)*g.Spec.DY
			dx, dy := x-cx, y-cy
			if dx*dx+dy*dy <= radius*radius {
				inside += v
			}
		}
	}
	if total <= 0 {
		return 0
	}
	return inside / total
}

// pixelRadius is a sorted pixel distance²/weight pair for energy sweeps. The
// distance is stored squared so the build loop and the sort key avoid a sqrt
// per pixel; the caller sqrt's only the returned radius.
type pixelRadius struct {
	r2, w float64
}

// RadiusForEnergy returns the smallest radius (from the centre) enclosing the
// given energy fraction, sweeping out to the grid edge. It uses a weighted
// selection instead of sorting every pixel, so large auto-enlarged PSF grids
// do not pay O(N log N) (and a full slice sort) for a single quantile.
func (g *FieldGrid) RadiusForEnergy(cx, cy, fraction float64) float64 {
	total := 0.0
	for _, v := range g.Intensity {
		total += v
	}
	if total <= 0 {
		return 0
	}
	pts := make([]pixelRadius, 0, g.Spec.NX*g.Spec.NY)
	for j := 0; j < g.Spec.NY; j++ {
		row := g.Intensity[j*g.Spec.NX : (j+1)*g.Spec.NX]
		y := g.Spec.Y0 + (float64(j)+0.5)*g.Spec.DY
		dy := y - cy
		dy2 := dy * dy
		for i, w := range row {
			if w <= 0 {
				continue
			}
			x := g.Spec.X0 + (float64(i)+0.5)*g.Spec.DX
			dx := x - cx
			pts = append(pts, pixelRadius{r2: dx*dx + dy2, w: w})
		}
	}
	if len(pts) == 0 {
		return 0
	}
	if fraction <= 0 {
		minR2 := pts[0].r2
		for _, p := range pts[1:] {
			if p.r2 < minR2 {
				minR2 = p.r2
			}
		}
		return math.Sqrt(minR2)
	}
	if fraction > 1 {
		return 0
	}
	if fraction >= 1 {
		maxR2 := pts[0].r2
		for _, p := range pts[1:] {
			if p.r2 > maxR2 {
				maxR2 = p.r2
			}
		}
		return math.Sqrt(maxR2)
	}
	target := fraction * total
	acc := 0.0
	lo, hi := 0, len(pts)
	for lo < hi {
		// Median-of-three pivot keeps the selection out of quadratic
		// behaviour on ordered or structured distance distributions.
		mid := lo + (hi-lo)/2
		a, b, c := pts[lo].r2, pts[mid].r2, pts[hi-1].r2
		var pivot float64
		switch {
		case a < b:
			if b < c {
				pivot = b
			} else if a < c {
				pivot = c
			} else {
				pivot = a
			}
		default: // b <= a
			if a < c {
				pivot = a
			} else if b < c {
				pivot = c
			} else {
				pivot = b
			}
		}
		// Dutch-national-flag partition around pivot.
		lt, i, gt := lo, lo, hi
		var wLess, wEq float64
		for i < gt {
			switch {
			case pts[i].r2 < pivot:
				pts[lt], pts[i] = pts[i], pts[lt]
				wLess += pts[lt].w
				lt++
				i++
			case pts[i].r2 > pivot:
				gt--
				pts[i], pts[gt] = pts[gt], pts[i]
			default:
				wEq += pts[i].w
				i++
			}
		}
		if acc+wLess >= target {
			hi = lt
			continue
		}
		if acc+wLess+wEq >= target {
			return math.Sqrt(pivot)
		}
		acc += wLess + wEq
		lo = gt
	}
	return 0
}
