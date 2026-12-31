package raymath

import (
	"math"

	"github.com/onohiroki/rayweaver/internal/types"
)

func Reflect(d, n types.Vec3) types.Vec3 {
	dot := d.Dot(n)
	return d.Subtract(n.Scale(2 * dot))
}

// DegToRad converts an angle from degrees to radians.
func DegToRad(deg float64) float64 {
	return deg * math.Pi / 180.0
}

// RadToDeg converts an angle from radians to degrees.
func RadToDeg(rad float64) float64 {
	return rad * 180.0 / math.Pi
}

// DirectionFromAngle returns a normalized direction in the XY plane at the
// given field angle (degrees), pointing toward +Z.
func DirectionFromAngle(angleDeg float64) types.Vec3 {
	return DirectionFromField(angleDeg, nil)
}

// FieldAzimuth returns the normalized in-plane (dx, dy) azimuth for a field
// direction, defaulting to +Y when the direction is absent or degenerate.
func FieldAzimuth(direction []float64) (dx, dy float64) {
	dx, dy = 0.0, 1.0
	if len(direction) >= 2 {
		norm := math.Hypot(direction[0], direction[1])
		if norm > 0 {
			dx = direction[0] / norm
			dy = direction[1] / norm
		}
	}
	return dx, dy
}

// DirectionFromField returns the object-space ray direction for an angle
// field: (sinθ·dx, sinθ·dy, cosθ) normalized. The in-plane azimuth direction
// is resolved by FieldAzimuth.
func DirectionFromField(angleDeg float64, direction []float64) types.Vec3 {
	rad := DegToRad(angleDeg)
	sinT := math.Sin(rad)
	cosT := math.Cos(rad)
	dx, dy := FieldAzimuth(direction)
	return types.Vec3{X: sinT * dx, Y: sinT * dy, Z: cosT}.Normalize()
}

// GridPoint is a pupil sample coordinate plus its pupil-cell area weight (the
// fraction of the entrance-pupil flux the ray represents).
type GridPoint struct {
	X, Y float64
	Area float64
}

// ResolvePolarDims resolves the effective ring and spoke counts for a polar
// grid from the total ray count and optional overrides.  When both numRings
// and numSpokes are zero the legacy sqrt convention applies (n = sqrt(numRays),
// rings = spokes = n).  The centre point (chief ray) is always included, so
// the total number of rays is rings×spokes + 1.
func ResolvePolarDims(numRays, numRings, numSpokes int) (rings, spokes int) {
	if numRings > 0 && numSpokes > 0 {
		return numRings, numSpokes
	}
	if numRings > 0 {
		sp := (numRays - 1) / numRings
		if sp < 2 {
			sp = 2
		}
		return numRings, sp
	}
	if numSpokes > 0 {
		r := (numRays - 1) / numSpokes
		if r < 1 {
			r = 1
		}
		return r, numSpokes
	}
	// Legacy: sqrt convention (numRays includes the centre).
	n := int(math.Sqrt(float64(numRays)))
	if n < 2 {
		n = 2
	}
	return n, n
}

// PupilGrid distributes sample coordinates within the disk of apertureRadius.
// Supported patterns: GridSquare (uniform n×n, rim-trimmed), GridHex (dense
// hex covering the full disk rim, as used by the clear-aperture/beam-envelope
// measurements) and GridPolar (rings×spokes sectors plus a centre point,
// linearly spaced in radius, rotated by rotationOffset).  Square/hex samples
// carry area 1; polar samples carry the rotational weight r/apertureRadius
// so area-weighted sums recover the disk area.  The centre point has area 0.
func PupilGrid(numRays int, apertureRadius float64, gridType types.GridType, rotationOffset float64, rings, spokes int) []GridPoint {
	return PupilGridOuter(numRays, apertureRadius, gridType, rotationOffset, rings, spokes, false)
}

// PupilGridOuter is PupilGrid with the polar grid's outermost ring placed either
// inside the pupil (outerRim false, (i+1)/(rings+1)) or on the rim itself
// (true, (i+1)/rings). The device's ray kernel samples the rim, so a CPU run
// that reproduces it sets outerRim.
func PupilGridOuter(numRays int, apertureRadius float64, gridType types.GridType, rotationOffset float64, rings, spokes int, outerRim bool) []GridPoint {
	return PupilGridOuterInto(nil, numRays, apertureRadius, gridType, rotationOffset, rings, spokes, outerRim)
}

// PupilGridOuterInto is PupilGridOuter writing into dst when it has enough
// capacity, so repeated traces can reuse the grid-point buffer.
func PupilGridOuterInto(dst []GridPoint, numRays int, apertureRadius float64, gridType types.GridType, rotationOffset float64, rings, spokes int, outerRim bool) []GridPoint {
	switch gridType {
	case types.GridSquare:
		n := int(math.Sqrt(float64(numRays)))
		if n < 2 {
			n = 2
		}
		out := dst[:0]
		if cap(out) < n*n {
			out = make([]GridPoint, 0, n*n)
		}
		for i := 0; i < n; i++ {
			for j := 0; j < n; j++ {
				x := (float64(i)+0.5)/float64(n)*2 - 1
				y := (float64(j)+0.5)/float64(n)*2 - 1
				if x*x+y*y <= 1 {
					out = append(out, GridPoint{X: x * apertureRadius, Y: y * apertureRadius, Area: 1})
				}
			}
		}
		return out

	case types.GridHex:
		n := int(math.Sqrt(float64(numRays))) + 1
		dy := apertureRadius * 2 / float64(n)
		dx := dy * math.Sqrt(3) / 2
		// A hex lattice has dx = dy·√3/2 < dy, so one row needs more than
		// 2R/dy points to cross the pupil. The span is (nx-1)·dx, so
		// ceil(2R/dx)+1 columns cover the full diameter; the old
		// floor(2R/dx) columns, laid out from -R, stopped at ~0.87·2R and
		// left the +x rim unsampled (measured on a 3.448 mm pupil at 32 rays:
		// x ∈ [-2.95, +2.52]).
		nx := int(math.Ceil(2*apertureRadius/dx)) + 1
		out := dst[:0]
		if cap(out) < numRays {
			out = make([]GridPoint, 0, numRays)
		}
		for i := 0; i < n; i++ {
			y := -apertureRadius + (float64(i)+0.5)*dy
			// Stagger alternate rows by ±dx/4 about the axis: the half-cell
			// offset of a hex lattice, applied symmetrically so the pattern as
			// a set stays centred (a one-sided offset biases the centroid and
			// the sampled pupil toward one edge).
			xOff := -dx / 4
			if i%2 == 1 {
				xOff = dx / 4
			}
			for j := 0; j < nx; j++ {
				x := (float64(j)-(float64(nx)-1)/2)*dx + xOff
				if x*x+y*y <= apertureRadius*apertureRadius {
					out = append(out, GridPoint{X: x, Y: y, Area: 1})
				}
			}
		}
		return out

	default: // GridPolar
		explicitRings := rings > 0 || spokes > 0
		if rings <= 0 || spokes <= 0 {
			rings, spokes = ResolvePolarDims(numRays, rings, spokes)
		}
		if explicitRings {
			capHint := 1 + rings*spokes
			out := dst[:0]
			if cap(out) < capHint {
				out = make([]GridPoint, 0, capHint)
			}
			out = append(out, GridPoint{X: 0, Y: 0, Area: 0}) // centre (chief ray)
			for i := 0; i < rings; i++ {
				r := (float64(i) + 1) / float64(rings+1) * apertureRadius
				if outerRim {
					// The kernel's ring/rings reaches the pupil rim; a rim ray is
					// the first to be clipped in a real lens, which is exactly what
					// the device screen judges.
					r = (float64(i) + 1) / float64(rings) * apertureRadius
				}
				area := r / apertureRadius
				for j := 0; j < spokes; j++ {
					theta := 2*math.Pi*float64(j)/float64(spokes) + rotationOffset
					out = append(out, GridPoint{X: r * math.Cos(theta), Y: r * math.Sin(theta), Area: area})
				}
			}
			return out
		}
		return PolarGridMidInto(dst, rings, spokes, apertureRadius, rotationOffset, outerRim)
	}
}

// PolarGridMid returns a mid-ring polar grid of rings×spokes samples without a
// centre ray: every ring i sits at (i+0.5)/rings·radius (or (i+1)/rings·radius
// with outerRim), spokes are rotated by half a sector plus rotationOffset, and
// each sample carries the cell weight r/radius. It is the explicit-dimension
// counterpart of PupilGridOuter's legacy polar branch.
func PolarGridMid(rings, spokes int, apertureRadius, rotationOffset float64, outerRim bool) []GridPoint {
	return PolarGridMidInto(nil, rings, spokes, apertureRadius, rotationOffset, outerRim)
}

// PolarGridMidInto is PolarGridMid writing into dst when it has enough
// capacity.
func PolarGridMidInto(dst []GridPoint, rings, spokes int, apertureRadius, rotationOffset float64, outerRim bool) []GridPoint {
	if rings < 1 || spokes < 1 || apertureRadius <= 0 {
		return nil
	}
	out := dst[:0]
	if cap(out) < rings*spokes {
		out = make([]GridPoint, 0, rings*spokes)
	}
	for i := 0; i < rings; i++ {
		r := (float64(i) + 0.5) / float64(rings) * apertureRadius
		if outerRim {
			// Mid-ring sampling (i+0.5)/rings already stops inside the rim;
			// the rim variant shifts the outer half-ring onto the rim so the
			// grid covers the full pupil diameter the kernel samples.
			r = (float64(i) + 1) / float64(rings) * apertureRadius
		}
		area := r / apertureRadius
		for j := 0; j < spokes; j++ {
			theta := 2*math.Pi*(float64(j)+0.5)/float64(spokes) + rotationOffset
			out = append(out, GridPoint{X: r * math.Cos(theta), Y: r * math.Sin(theta), Area: area})
		}
	}
	return out
}

// FanGrid returns numRays equally spaced samples along a line through the pupil
// centre in the pupil plane. The outer rays sit at ±inset·radius along the
// unit direction (dirX, dirY) (zero direction defaults to +Y). Every sample
// carries uniform weight Area = 1. An odd count includes the centre ray.
func FanGrid(numRays int, radius, inset, dirX, dirY float64) []GridPoint {
	return FanGridInto(nil, numRays, radius, inset, dirX, dirY)
}

// FanGridInto is FanGrid writing into dst when it has enough capacity.
func FanGridInto(dst []GridPoint, numRays int, radius, inset, dirX, dirY float64) []GridPoint {
	if numRays < 1 || radius <= 0 {
		return nil
	}
	if inset <= 0 {
		inset = 1
	}
	if norm := math.Hypot(dirX, dirY); norm > 0 {
		dirX, dirY = dirX/norm, dirY/norm
	} else {
		dirX, dirY = 0, 1
	}
	if numRays == 1 {
		out := dst[:0]
		if cap(out) < 1 {
			out = make([]GridPoint, 0, 1)
		}
		return append(out, GridPoint{Area: 1})
	}
	half := float64(numRays-1) / 2
	out := dst[:0]
	if cap(out) < numRays {
		out = make([]GridPoint, 0, numRays)
	}
	for i := 0; i < numRays; i++ {
		off := (float64(i) - half) / half * inset * radius
		out = append(out, GridPoint{X: dirX * off, Y: dirY * off, Area: 1})
	}
	return out
}

// ProjectOntoWavefront projects the launch point p onto the wavefront plane
// that passes through the reference point c and is perpendicular to the
// propagation direction dir. For a parallel angle-field bundle this moves each
// ray's OPL reference onto the common wavefront, removing the launch-geometry
// tilt (a linear OPL ramp across the pupil from launching off-axis rays from a
// plane perpendicular to the optical axis rather than to the ray direction).
//
// The shift is along dir, so the ray line (and therefore every surface
// intersection and the pupil footprint) is unchanged — only the OPL baseline
// moves, by exactly (c - p)·dir. dir must be unit length. The projection uses
// only the direction vector, so it stays finite at any angle including 90°
// incidence (dir.Z → 0): no tanθ appears.
func ProjectOntoWavefront(p, c, dir types.Vec3) types.Vec3 {
	return p.Add(dir.Scale(c.Subtract(p).Dot(dir)))
}

// WavefrontGridCenter returns the grid centre for a parallel angle-field
// bundle. The grid must be centred so its rays (direction dir) pass through the
// entrance-pupil centre c. When the rays are not parallel to the launch plane
// (the plane z = zStart, perpendicular to the optical axis) the centre is the
// point on the zStart plane whose ray crosses c — the classic
// -(pupilZ-zStart)·tanθ offset, expressed with direction vectors only (no tanθ,
// so it is well-behaved as θ grows). When the ray is nearly parallel to the
// launch plane (θ → 90°, dir.Z ≈ 0) that crossing is at infinity; the centre
// then falls back to c itself, placing the grid on the wavefront plane through
// the entrance pupil, which is the correct grazing-incidence limit.
func WavefrontGridCenter(c, dir types.Vec3, zStart float64) types.Vec3 {
	if math.Abs(dir.Z) < 1e-9 {
		return c
	}
	t := (c.Z - zStart) / dir.Z
	return c.Subtract(dir.Scale(t))
}

func Refract(d, n types.Vec3, n1, n2 float64) (types.Vec3, bool) {
	cosTheta1 := -d.Dot(n)
	eta := n1 / n2
	sinTheta1Sq := 1.0 - cosTheta1*cosTheta1
	cosTheta2Sq := 1.0 - eta*eta*sinTheta1Sq

	if cosTheta2Sq < 0 {
		return types.Vec3{}, false
	}

	cosTheta2 := math.Sqrt(cosTheta2Sq)
	term1 := d.Scale(eta)
	term2 := n.Scale(eta*cosTheta1 - cosTheta2)
	return term1.Add(term2).Normalize(), true
}

func FresnelAmplitude(n1, n2, cosTheta1, cosTheta2 float64) (rs, rp, ts, tp float64) {
	eta1s := n1 * cosTheta1
	eta1p := n1 / cosTheta1
	eta2s := n2 * cosTheta2
	eta2p := n2 / cosTheta2

	rs = (eta1s - eta2s) / (eta1s + eta2s)
	rp = (eta1p - eta2p) / (eta1p + eta2p)
	ts = 2 * eta1s / (eta1s + eta2s)
	tp = 2 * eta1p / (eta1p + eta2p)
	return
}

func ComputeDecenterTransform(decenter []types.DecenterStep) types.Mat4 {
	m := types.NewIdentity()
	for _, step := range decenter {
		// A scope:frame step bends the beam frame only; it does not move the
		// surface itself, so it is excluded from the surface's local transform.
		if !step.Scope.MovesSurface() {
			continue
		}
		t := types.NewTranslation(step.Shift)
		rx := types.NewRotationX(DegToRad(step.Tilt.X))
		ry := types.NewRotationY(DegToRad(step.Tilt.Y))
		rz := types.NewRotationZ(DegToRad(step.Tilt.Z))
		local := t.Multiply(rx).Multiply(ry).Multiply(rz)
		m = m.Multiply(local)
	}
	return m
}

func IntersectSphere(origin, dir types.Vec3, radius float64) (float64, bool) {
	return IntersectSphereMode(origin, dir, radius, false)
}

// IntersectSphereMode is IntersectSphere with an optional surface-crossing
// relaxation. When allowSurfaceCrossing is true the vertex-side cap root is
// selected by its distance from the vertex plane among both roots even when it
// lies behind the ray (t < 0). A sequential ray whose next surface lies behind
// the previous hit (the two surfaces cross at that height, e.g. a negative edge
// thickness) then traces the cap behind it instead of skipping the negative
// root and landing on the far side of the sphere or missing. The default
// (false) keeps the physical forward-only rule used by reports.
func IntersectSphereMode(origin, dir types.Vec3, radius float64, allowSurfaceCrossing bool) (float64, bool) {
	if radius == 0 {
		// A plane: the ray always crosses it (any sign of t), matching the
		// original behaviour before the two-root refactor.
		if dir.Z == 0 {
			return 0, false
		}
		return -origin.Z / dir.Z, true
	}

	t1, t2, ok := IntersectSphereBoth(origin, dir, radius)
	if !ok {
		return 0, false
	}
	// An optical surface is the sphere's cap around the vertex, not the rest of
	// the sphere. The two roots are the cap and the far side; the cap is the
	// smaller t for a convex surface and the larger one for a concave surface,
	// so the root is chosen by its distance from the vertex plane (|z| in the
	// local frame), which is the one rule that holds for both. Taking the
	// smallest positive t instead lands on the far side of a concave surface —
	// 2|R| in front of the vertex — where the trace refracts at a surface that
	// is not there.
	bestT, bestZ, found := 0.0, 0.0, false
	for _, t := range [2]float64{t1, t2} {
		if !allowSurfaceCrossing && t < -1e-9 {
			continue // behind the ray
		}
		z := math.Abs(origin.Z + t*dir.Z)
		if !found || z < bestZ {
			bestT, bestZ, found = t, z, true
		}
	}
	if !found {
		return 0, false
	}
	// A ray arriving at a zero-thickness (coincident) surface is already on the
	// sphere at its vertex: the cap root is t ≈ 0, which the loop above keeps.
	return bestT, true
}

// IntersectSphereBoth returns both intersection parameters of the ray with the
// sphere (t1 <= t2), or ok=false when the ray misses. Unlike IntersectSphere it
// does not discard negative roots, letting a backward ray select the vertex-side
// hit.
func IntersectSphereBoth(origin, dir types.Vec3, radius float64) (t1, t2 float64, ok bool) {
	if radius == 0 {
		if dir.Z == 0 {
			return 0, 0, false
		}
		t := -origin.Z / dir.Z
		return t, t, true
	}

	a := dir.Dot(dir)
	centerToOrigin := types.Vec3{X: origin.X, Y: origin.Y, Z: origin.Z - radius}
	b := 2.0 * dir.Dot(centerToOrigin)
	c := centerToOrigin.Dot(centerToOrigin) - radius*radius
	disc := b*b - 4*a*c

	if disc < 0 {
		return 0, 0, false
	}

	sqrtDisc := math.Sqrt(disc)
	t1 = (-b - sqrtDisc) / (2 * a)
	t2 = (-b + sqrtDisc) / (2 * a)
	if t1 > t2 {
		t1, t2 = t2, t1
	}
	return t1, t2, true
}

func SphereNormal(p types.Vec3, radius float64) types.Vec3 {
	if radius == 0 {
		return types.Vec3{Z: 1}
	}
	center := types.Vec3{X: 0, Y: 0, Z: radius}
	n := p.Subtract(center)
	return n.Normalize()
}

func PolynomialAsphereSag(h, radius, conic float64, coefficients []float64) float64 {
	h2 := h * h
	R2 := radius * radius

	var sag2nd float64
	if radius == 0 {
		sag2nd = 0
	} else {
		disc := 1.0 - (1.0+conic)*h2/R2
		if disc < 0 {
			return math.NaN()
		}
		sag2nd = h2 / (radius * (1.0 + math.Sqrt(disc)))
	}

	sagAsphere := 0.0
	for i, coef := range coefficients {
		power := 2*i + 4
		sagAsphere += coef * math.Pow(h, float64(power))
	}
	return sag2nd + sagAsphere
}

// ZernikeAsphereSag evaluates the sag of an asphere whose departure from the
// base sphere is expressed by the first Zernike coefficients (piston, defocus
// and primary spherical, coefficient slots 0..2). Higher coefficient slots are
// not honoured and must not be set on a surface using this type. A zero or
// negative normRadius makes the Zernike terms ill-defined, so the base sphere
// is returned unchanged.
func ZernikeAsphereSag(h, radius, conic float64, coefficients []float64, normRadius float64) float64 {
	sag2nd := PolynomialAsphereSag(h, radius, conic, nil)

	if normRadius <= 0 {
		return sag2nd
	}

	rho := h / normRadius
	rho2 := rho * rho

	sagZernike := 0.0
	for i, coef := range coefficients {
		switch i {
		case 0:
			sagZernike += coef * 1.0
		case 1:
			sagZernike += coef * rho2
		case 2:
			sagZernike += coef * (2*rho2*rho2 - rho2)
		}
	}
	return sag2nd + sagZernike
}

// RadialPolynomialSag evaluates the RayOptics RadialPolynomial profile: a
// conic base plus coefficients multiplying consecutive radial powers starting
// at r^1 (coefficients[i] * h^(i+1)).
func RadialPolynomialSag(h, radius, conic float64, coefficients []float64) float64 {
	sag := PolynomialAsphereSag(h, radius, conic, nil)
	power := h
	for _, c := range coefficients {
		sag += c * power
		power *= h
	}
	return sag
}

// HolographicPhaseDeflect applies RayOptics' two-point HolographicElement
// phase relation to an incoming local ray direction at a hit point on a
// surface with the given local normal. refPt/objPt are the reference and
// object wave source points in the same local frame, their virtual flags
// select diverging or converging waves, and designWavelength/wavelength are in
// the same length unit. The relation is reciprocal under ray reversal, so a
// backward trace deflects with the same rule.
func HolographicPhaseDeflect(inDir, hit, normal, refPt, objPt types.Vec3, refVirtual, objVirtual bool, designWavelength, wavelength float64) types.Vec3 {
	inDir = inDir.Normalize()
	if n := normal.Length(); n > 0 && !math.IsNaN(n) && !math.IsInf(n, 0) {
		normal = normal.Scale(1 / n)
	} else {
		normal = types.Vec3{Z: 1}
	}

	refDir := hit.Subtract(refPt)
	if rl := refDir.Length(); rl > 0 && !math.IsNaN(rl) && !math.IsInf(rl, 0) {
		refDir = refDir.Scale(1 / rl)
	} else {
		return inDir
	}
	if refVirtual {
		refDir = refDir.Negate()
	}
	objDir := hit.Subtract(objPt)
	if ol := objDir.Length(); ol > 0 && !math.IsNaN(ol) && !math.IsInf(ol, 0) {
		objDir = objDir.Scale(1 / ol)
	} else {
		return inDir
	}
	if objVirtual {
		objDir = objDir.Negate()
	}

	inCosI := inDir.Dot(normal)
	mu := 1.0
	if designWavelength > 0 && wavelength > 0 {
		mu = wavelength / designWavelength
	}
	b := inCosI + mu*(objDir.Dot(normal)-refDir.Dot(normal))
	refpCosI := refDir.Dot(inDir)
	objpCosI := objDir.Dot(inDir)
	roCosI := refDir.Dot(objDir)
	c := mu * (mu*(1-roCosI) + (objpCosI - refpCosI))
	disc := b*b - 2*c
	if disc < 0 || math.IsNaN(disc) {
		return inDir
	}
	zDir := 1.0
	if inDir.Z < 0 {
		zDir = -1.0
	}
	q := -b + zDir*math.Sqrt(disc)
	out := types.Vec3{
		X: inDir.X + mu*(objDir.X-refDir.X) + q*normal.X,
		Y: inDir.Y + mu*(objDir.Y-refDir.Y) + q*normal.Y,
		Z: inDir.Z + mu*(objDir.Z-refDir.Z) + q*normal.Z,
	}
	if n := out.Length(); n > 0 && !math.IsNaN(n) {
		return out.Scale(1 / n)
	}
	return inDir
}

// ThinLensDeflect returns the outgoing direction of a ray after an ideal
// RayOptics ThinLens interface: a HolographicElement whose object point sits
// at focalLength along the local axis and whose reference wave is a plane
// wave from -Z.
func ThinLensDeflect(inDir, hit types.Vec3, focalLength, designWavelength, wavelength float64) types.Vec3 {
	if focalLength == 0 || math.IsNaN(focalLength) || math.IsInf(focalLength, 0) {
		return inDir.Normalize()
	}
	power := 1.0 / focalLength
	refPt := types.Vec3{Z: -1e10}
	objPt := types.Vec3{Z: 1.0 / power}
	return HolographicPhaseDeflect(inDir, hit, types.Vec3{Z: 1}, refPt, objPt, false, power > 0, designWavelength, wavelength)
}

// OptilandThinLensDeflect applies Optiland's ThinLensInteractionModel
// direction formula. It differs slightly from the RayOptics holographic thin
// lens away from the optical axis, so Optiland-imported thin lenses carry
// ThinLensKind optiland.
func OptilandThinLensDeflect(inDir, hit types.Vec3, focalLength, nBefore, nAfter float64) types.Vec3 {
	inDir = inDir.Normalize()
	if focalLength == 0 || math.IsNaN(focalLength) || math.IsInf(focalLength, 0) || inDir.Z == 0 {
		return inDir
	}
	absN := math.Abs(inDir.Z)
	l := inDir.X / absN
	m := inDir.Y / absN

	f := focalLength
	if inDir.Z < 0 {
		f = -f
	}
	f1 := f * nBefore
	f2 := f * nAfter
	lo := l*f1 - hit.X
	mo := m*f1 - hit.Y
	no := f2
	if inDir.Z < 0 {
		no = -f2
	}
	if focalLength < 0 {
		lo, mo, no = -lo, -mo, -no
	}
	out := types.Vec3{X: lo, Y: mo, Z: no}
	if n := out.Length(); n > 0 && !math.IsNaN(n) {
		return out.Scale(1 / n)
	}
	return inDir
}

// IntersectAsphere finds the ray parameter t at which the ray hits the surface
// whose sag is given by sagFunc. Newton is seeded from the analytic base-sphere
// intersection (radius), so an off-axis ray whose root lies far along the ray
// still converges: the sphere seed is within the asphere's sag perturbation.
// Returns false on a miss (no forward root or NaN sag).
func IntersectAsphere(origin, dir types.Vec3, sagFunc func(float64) float64, radius float64, maxIter int, tol float64) (float64, bool) {
	return IntersectAsphereMode(origin, dir, sagFunc, radius, maxIter, tol, false)
}

// IntersectAsphereMode is IntersectAsphere with the same surface-crossing
// relaxation as IntersectSphereMode: when allowSurfaceCrossing is true the
// analytic sphere seed is the vertex-side root (possibly behind the ray,
// t < 0) and Newton may converge to it without the forward-root guard.
func IntersectAsphereMode(origin, dir types.Vec3, sagFunc func(float64) float64, radius float64, maxIter int, tol float64, allowSurfaceCrossing bool) (float64, bool) {
	f := func(t float64) float64 {
		p := types.Vec3{
			X: origin.X + dir.X*t,
			Y: origin.Y + dir.Y*t,
			Z: origin.Z + dir.Z*t,
		}
		h := math.Sqrt(p.X*p.X + p.Y*p.Y)
		sag := sagFunc(h)
		if math.IsNaN(sag) {
			return math.NaN()
		}
		return p.Z - sag
	}

	// Seed from the base sphere when a radius is known; otherwise from t=0.
	t := 0.0
	if radius != 0 {
		if allowSurfaceCrossing {
			if st, ok := IntersectSphereMode(origin, dir, radius, true); ok {
				t = st
			}
		} else if s1, _, ok := IntersectSphereBoth(origin, dir, radius); ok && s1 > 1e-12 {
			t = s1
		}
	}

	// Walk forward if the seed is before the root (f < 0), guarding NaN sag.
	if fv := f(t); !math.IsNaN(fv) && fv < 0 {
		step := 1.0
		lo := t
		hi := 0.0
		for i := 0; i < 200; i++ {
			cand := t + step
			fc := f(cand)
			if math.IsNaN(fc) {
				step *= 0.5
				if step < 1e-9 {
					return 0, false
				}
				continue
			}
			if fc >= 0 {
				hi = cand
				break
			}
			lo = cand
			step *= 2
		}
		if hi > lo {
			// Bisect [lo, hi] to 1e-9.
			for i := 0; i < 80; i++ {
				mid := (lo + hi) / 2
				fm := f(mid)
				if math.IsNaN(fm) {
					hi = mid
					continue
				}
				if fm >= 0 {
					hi = mid
				} else {
					lo = mid
				}
				if hi-lo < 1e-9 {
					break
				}
			}
			t = (lo + hi) / 2
		}
	}

	// Newton polish.
	for i := 0; i < maxIter; i++ {
		fv := f(t)
		if math.IsNaN(fv) {
			return 0, false
		}
		if math.Abs(fv) < tol {
			return t, true
		}
		dh := 1e-6
		df := (f(t+dh) - f(t-dh)) / (2 * dh)
		if math.IsNaN(df) || df == 0 {
			break
		}
		nt := t - fv/df
		if math.IsNaN(nt) || math.IsInf(nt, 0) || (!allowSurfaceCrossing && nt <= 0) {
			break
		}
		t = nt
	}
	if math.Abs(f(t)) < tol {
		return t, true
	}
	// Fall back to the bisected point when Newton did not fully converge.
	if math.Abs(f(t)) < 1e-6 {
		return t, true
	}
	return 0, false
}

func AsphereNormal(p types.Vec3, sagFunc func(float64) float64) types.Vec3 {
	h := math.Sqrt(p.X*p.X + p.Y*p.Y)
	eps := 1e-6

	dzdh := (sagFunc(h+eps) - sagFunc(h-eps)) / (2 * eps)

	if h == 0 {
		return types.Vec3{Z: 1}
	}

	return types.Vec3{
		X: -p.X / h * dzdh,
		Y: -p.Y / h * dzdh,
		Z: 1,
	}.Normalize()
}

// DetermineInteraction decides how a ray interacts with the current surface of
// a path. The arguments are the *positions* of the previous, current and next
// path surfaces in the surface list (not their numeric IDs, which are labels):
// a path that reverses direction through the list is a path-encoded reflection,
// and a monotonic path refracts. Using list positions keeps surface IDs pure
// labels, so a surface inserted anywhere in the list (with any unused ID) does
// not read as a fold.
func DetermineInteraction(prev, current, next int) types.InteractionType {
	d1 := current - prev
	d2 := next - current
	if (d1 > 0 && d2 < 0) || (d1 < 0 && d2 > 0) {
		return types.Reflect
	}
	return types.Transmit
}

func ComputeParaxialCurvature(sagFunc func(float64) float64) float64 {
	h := 1e-6
	zMinus := sagFunc(-h)
	zZero := sagFunc(0)
	zPlus := sagFunc(h)
	return (zPlus - 2*zZero + zMinus) / (h * h)
}

func SphereParaxialRadius(radius float64, coefficients []float64) float64 {
	if len(coefficients) >= 1 {
		Rinv := 1.0/radius + 2*coefficients[0]
		if Rinv == 0 {
			return 0
		}
		return 1.0 / Rinv
	}
	return radius
}

// EulerFromMatrix returns the X/Y/Z rotation angles (radians) whose
// Rz*Ry*Rx equals the rotation part of m. That is Optiland's coordinate-system
// convention (and scipy's intrinsic "xyz" Euler angles); RayWeaver's
// DecenterStep applies Rx*Ry*Rz per step, so the two must not be conflated.
func EulerFromMatrix(m types.Mat4) (rx, ry, rz float64) {
	// m = Rz(rz) * Ry(ry) * Rx(rx):
	//   row2 = [-sin(ry), cos(ry)*sin(rx), cos(ry)*cos(rx)]
	//   row0 = [cos(rz)*cos(ry), ...]
	//   row1 = [sin(rz)*cos(ry), ...]
	sy := -m[2][0]
	if sy > 1 {
		sy = 1
	} else if sy < -1 {
		sy = -1
	}
	ry = math.Asin(sy)
	cy := math.Cos(ry)
	if math.Abs(cy) > 1e-9 {
		rx = math.Atan2(m[2][1], m[2][2])
		rz = math.Atan2(m[1][0], m[0][0])
		return rx, ry, rz
	}
	// Gimbal lock: ry = +-pi/2 and only rx-rz (or rx+rz) is determined.
	// Choose rz = 0 and read rx from the remaining row.
	if sy > 0 {
		rx = math.Atan2(m[0][1], m[0][2])
	} else {
		rx = math.Atan2(-m[1][2], m[1][1])
	}
	return rx, ry, 0
}
