package paraxial

import (
	"math"

	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

type rayState struct {
	Z float64
	Y float64
	U float64
}

// MarginalRayState is the paraxial marginal ray at one surface vertex. Height
// is y (the beam-radius scale factor for a unit-height input), Angle is the
// paraxial angle u in radians.
type MarginalRayState struct {
	Height float64
	Angle  float64
}

func surfacePower(s types.Surface, nBefore, nAfter, R float64) float64 {
	if s.Reflects() {
		return -2.0 * nBefore / R
	}
	return (nAfter - nBefore) / R
}

// paraxialThinLens applies an ideal thin lens's power (1/focal_length) to the
// paraxial slope. A backward trace solves the forward relation for the slope
// before the surface, which reverses the sign of the power term.
func paraxialThinLens(s types.Surface, nBefore, nAfter, y, u float64, reverse bool) float64 {
	if s.FocalLength == 0 {
		return nBefore * u / nAfter
	}
	power := 1.0 / s.FocalLength
	if reverse {
		power = -power
	}
	return (nBefore*u - y*power) / nAfter
}

// traceForward walks the paraxial marginal ray in the unfolded local frame.
// Surfaces are separated by their local path length (thickness), which is
// positive in the fold model; reflections flip the index sign and the power
// formula uses the local (beam-frame) radius. Physical Z is only used for the
// reported vertex positions.
func traceForward(surfaces []types.Surface, nIndex []float64, y0, u0 float64) ([]rayState, rayState) {
	if len(surfaces) == 0 {
		// A downstream command fed an empty document must get a zero result,
		// not an index panic (the pipeline may have lost its input upstream).
		return nil, rayState{Y: y0, U: u0}
	}
	physZ := surface.PhysicalZ(surfaces)
	vertices := make([]rayState, 0, len(surfaces))
	return traceForwardInto(surfaces, nIndex, physZ, vertices, y0, u0)
}

// traceForwardInto is traceForward with the physical-Z column and the vertex
// buffer supplied by the caller: the seed's repair re-traces one layout
// thousands of times, and neither may allocate per trial. dst is reset to zero
// length and grown as needed.
func traceForwardInto(surfaces []types.Surface, nIndex, physZ []float64, dst []rayState, y0, u0 float64) ([]rayState, rayState) {
	if len(surfaces) == 0 {
		return nil, rayState{Y: y0, U: u0}
	}
	vertices := dst[:0]
	y, u := y0, u0
	for i := 0; i < len(surfaces); i++ {
		nBefore := 1.0
		if i > 0 {
			nBefore = nIndex[i-1]
		}
		nAfter := nIndex[i]
		if surfaces[i].Reflects() {
			nAfter = -nBefore
		}
		R := surfaces[i].ParaxialRadius

		if surfaces[i].Type == types.ThinLens {
			u = paraxialThinLens(surfaces[i], nBefore, nAfter, y, u, false)
		} else if R != 0 {
			phi := surfacePower(surfaces[i], nBefore, nAfter, R)
			u = (nBefore*u - y*phi) / nAfter
		} else if !surfaces[i].Reflects() {
			u = nBefore * u / nAfter
		}

		vertices = append(vertices, rayState{Z: physZ[i], Y: y, U: u})

		y += surfaces[i].Thickness * u
	}
	final := rayState{Z: surfaces[len(surfaces)-1].PhysicalZ, Y: y, U: u}
	return vertices, final
}

func traceReversed(surfaces []types.Surface, nIndex []float64, y0, u0 float64) ([]rayState, rayState) {
	if len(surfaces) == 0 {
		return nil, rayState{}
	}
	physZ := surface.PhysicalZ(surfaces)
	vertices := make([]rayState, 0, len(surfaces))
	z := physZ[len(physZ)-1]
	y, u := y0, u0
	for i := len(surfaces) - 1; i >= 0; i-- {
		t := -surfaces[i].Thickness
		y += t * u
		z += t

		nBefore := nIndex[i]
		nAfter := 1.0
		if i > 0 {
			nAfter = nIndex[i-1]
		}
		if surfaces[i].Reflects() {
			nAfter = -nBefore
		}

		R := surfaces[i].ParaxialRadius
		if surfaces[i].Type == types.ThinLens {
			u = paraxialThinLens(surfaces[i], nBefore, nAfter, y, u, true)
		} else if R != 0 {
			phi := surfacePower(surfaces[i], nBefore, nAfter, R)
			u = (nBefore*u - y*phi) / nAfter
		} else if !surfaces[i].Reflects() {
			u = nBefore * u / nAfter
		}

		vertices = append(vertices, rayState{Z: z, Y: y, U: u})
	}
	final := rayState{Z: z, Y: y, U: u}
	return vertices, final
}

func tracePupilForward(surfaces []types.Surface, nIndex []float64, startIdx int, y0, u0 float64) rayState {
	y, u := y0, u0
	for i := startIdx; i < len(surfaces); i++ {
		nBefore := 1.0
		if i > 0 {
			nBefore = nIndex[i-1]
		}
		nAfter := nIndex[i]
		if surfaces[i].Reflects() {
			nAfter = -nBefore
		}
		R := surfaces[i].ParaxialRadius

		if surfaces[i].Type == types.ThinLens {
			u = paraxialThinLens(surfaces[i], nBefore, nAfter, y, u, false)
		} else if R != 0 {
			phi := surfacePower(surfaces[i], nBefore, nAfter, R)
			u = (nBefore*u - y*phi) / nAfter
		} else if !surfaces[i].Reflects() {
			u = nBefore * u / nAfter
		}

		y += surfaces[i].Thickness * u
	}
	return rayState{Y: y, U: u}
}

func tracePupilBackward(surfaces []types.Surface, nIndex []float64, startIdx int, y0, u0 float64) rayState {
	// startIdx is the index of the stop surface.
	// We start AT the stop vertex and go backward through surfaces[startIdx-1]..[0].
	y, u := y0, u0
	for i := startIdx - 1; i >= 0; i-- {
		// Undo the transfer from surface[i] to surface[i+1] (which brought us to the stop)
		y = y - surfaces[i].Thickness*u

		// Now undo the refraction at surface[i]
		// The material BEFORE surface[i] (in forward) is nIndex[i-1] or 1.0
		// The material AFTER surface[i] (in forward) is nIndex[i]
		nBefore := nIndex[i] // forward's n_after
		nAfter := 1.0
		if i > 0 {
			nAfter = nIndex[i-1] // forward's n_before
		}
		if surfaces[i].Reflects() {
			nAfter = -nBefore
		}

		R := surfaces[i].ParaxialRadius
		if surfaces[i].Type == types.ThinLens {
			u = paraxialThinLens(surfaces[i], nBefore, nAfter, y, u, true)
		} else if R != 0 {
			phi := surfacePower(surfaces[i], nBefore, nAfter, R)
			u = (nBefore*u - y*phi) / nAfter
		} else if !surfaces[i].Reflects() {
			u = nBefore * u / nAfter
		}
	}
	return rayState{Y: y, U: u}
}

func stopSurfaceID(surfaces []types.Surface, explicitID int) int {
	if explicitID > 0 {
		for _, s := range surfaces {
			if s.ID == explicitID {
				return explicitID
			}
		}
	}
	return 0
}

func stopSurfaceIndex(surfaces []types.Surface, explicitID int) int {
	stopID := stopSurfaceID(surfaces, explicitID)
	for i, s := range surfaces {
		if s.ID == stopID {
			return i
		}
	}
	return -1
}

// totalTrack is the physical distance from the first surface vertex to the
// image plane. The image lies at the last surface vertex advanced along its
// local Z by the last thickness; after an odd number of reflections the local
// Z points toward global -Z.
func totalTrack(surfaces []types.Surface) float64 {
	z := surface.PhysicalZ(surfaces)
	if len(z) == 0 {
		return 0
	}
	sign := 1.0
	reflectCount := 0
	for _, s := range surfaces {
		if s.Reflects() {
			reflectCount++
		}
	}
	if reflectCount%2 == 1 {
		sign = -1.0
	}
	imgZ := z[len(z)-1] + surfaces[len(surfaces)-1].Thickness*sign
	return imgZ - z[0]
}

// MarginalRayStates returns the paraxial marginal ray at every surface vertex
// for a unit-height, infinite-conjugate input ray. It is the total first-order
// surrogate of the beam envelope: unlike a real ray trace it depends on no
// aperture, vignetting or ray-surface intersection, so it stays defined wherever
// the geometry is (a non-empty surface list with finite refractive indices).
// Height is the beam-radius scale factor of that surface relative to the input
// (multiply by the entrance-pupil radius for the actual marginal-ray height);
// Angle is the paraxial angle u.
//
// Layer P of the feasibility-continuation design uses this as the initializer
// for the nested ray solve and as the fallback merit when a real-ray evaluation
// fails (see docs/methods/feasibility-continuation.md).
func MarginalRayStates(surfaces []types.Surface, wavelength float64, gc *glass.Catalog) []MarginalRayState {
	if len(surfaces) == 0 {
		return nil
	}
	nIndex := resolveIndices(surfaces, wavelength, gc)
	vertices, _ := traceForward(surfaces, nIndex, 1.0, 0.0)
	states := make([]MarginalRayState, len(vertices))
	for i, v := range vertices {
		states[i] = MarginalRayState{Height: v.Y, Angle: v.U}
	}
	return states
}

// MarginalRayHeights returns the paraxial marginal-ray height at each
// surface's vertex for a unit-height, infinite-conjugate input ray. The trace
// runs in the unfolded local frame (reflections flip the index sign, not the
// direction of travel), so each value is the beam-radius scale factor of that
// surface relative to the unit-height input.
func MarginalRayHeights(surfaces []types.Surface, wavelength float64, gc *glass.Catalog) []float64 {
	states := MarginalRayStates(surfaces, wavelength, gc)
	if len(states) == 0 {
		return nil
	}
	y := make([]float64, len(states))
	for i, s := range states {
		y[i] = s.Height
	}
	return y
}

// ChiefImageHeight returns the paraxial chief-ray height at the image plane for
// a field whose slope is tan(angle), at one wavelength. The chief ray starts at
// the object plane with that slope and passes through the stop centre
// paraxially; its height on the last surface is the image height. ok is false
// for an empty system.
func ChiefImageHeight(surfaces []types.Surface, wavelength float64, gc *glass.Catalog, fieldSlope float64) (float64, bool) {
	if len(surfaces) == 0 {
		return 0, false
	}
	nIndex := resolveIndices(surfaces, wavelength, gc)
	verts := traceChiefForward(surfaces, nIndex, fieldSlope)
	if len(verts) != len(surfaces) {
		return 0, false
	}
	return verts[len(verts)-1].Y, true
}

func resolveIndices(surfaces []types.Surface, wavelength float64, gc *glass.Catalog) []float64 {
	n := make([]float64, len(surfaces))
	// Materials repeat: an element has one glass and a lens a handful, so resolve
	// each distinct material once instead of once per surface. The catalog's
	// index cache is behind an RWMutex, and a repair loop calls this thousands of
	// times per sample — the lock and the map hash are what shows up here, not
	// the dispersion formula.
	type resolved struct {
		mat   types.Material
		index float64
	}
	seen := make([]resolved, 0, 4)
	for i, s := range surfaces {
		v := 1.0
		found := false
		for k := range seen {
			if seen[k].mat == s.Material {
				v, found = seen[k].index, true
				break
			}
		}
		if !found {
			v = 1.0
			if got, err := gc.RefractiveIndex(s.Material, wavelength); err == nil && got != 0 {
				v = got
			}
			seen = append(seen, resolved{mat: s.Material, index: v})
		}
		n[i] = v
	}
	for i := range surfaces {
		if !surfaces[i].Reflects() {
			continue
		}
		j := i - 1
		for j >= 0 && surfaces[j].Reflects() {
			j--
		}
		if j < 0 {
			n[i] = 1.0
		} else {
			n[i] = n[j]
		}
	}
	return n
}

// Indices resolves the refractive index of every surface at one wavelength.
// Callers that re-evaluate the same layout many times (the seed's first-order
// repair) resolve once and reuse the vector through FirstOrderWithIndices.
func Indices(surfaces []types.Surface, wavelength float64, gc *glass.Catalog) []float64 {
	return resolveIndices(surfaces, wavelength, gc)
}

// FirstOrder is the first-order answer the seed's repair needs: the EFL and the
// back focal distance. Entry 0 of the returned pair is the signed focal length,
// entry 1 the back focal distance from the last lens vertex. ok is false when
// the layout has no image-space angle (an afocal or degenerate system).
type FirstOrder struct {
	FocalLength       float64
	BackFocalDistance float64
	OK                bool
}

// FirstOrderWithIndices is Compute restricted to the EFL and the back focal
// distance, using a pre-resolved index vector. It skips the glass-role
// classification, the reverse trace, the cardinal points and the entrance
// pupil — most of Compute's cost and none of the repair's information. The
// optics are the same trace Compute uses (same vertices, same sign
// conventions), so a repaired layout still satisfies Compute's EFL.
func FirstOrderWithIndices(surfaces []types.Surface, nIndex []float64) FirstOrder {
	var s FirstOrderScratch
	return s.FirstOrder(surfaces, nIndex)
}

// FirstOrderScratch holds the working slices of FirstOrder. A repair loop
// evaluates thousands of trials of one layout, so the trace must not allocate:
// the buffers are sized once and reused across trials.
type FirstOrderScratch struct {
	physicalZ []float64
	vertices  []rayState
	gradEFL   []float64
	gradBFD   []float64
	gradY     []float64
	gradU     []float64
}

// FirstOrder is FirstOrderWithIndices with reused buffers.
func (s *FirstOrderScratch) FirstOrder(surfaces []types.Surface, nIndex []float64) FirstOrder {
	var out FirstOrder
	if len(surfaces) == 0 || len(nIndex) != len(surfaces) {
		return out
	}
	if cap(s.physicalZ) < len(surfaces) {
		s.physicalZ = make([]float64, len(surfaces))
	}
	s.physicalZ = s.physicalZ[:len(surfaces)]
	surface.PhysicalZInto(surfaces, s.physicalZ)
	fwdVerts, _ := traceForwardInto(surfaces, nIndex, s.physicalZ, s.vertices, 1.0, 0.0)
	s.vertices = fwdVerts
	if len(fwdVerts) == 0 {
		return out
	}
	last := fwdVerts[len(fwdVerts)-1]
	if math.Abs(last.U) <= 1e-15 {
		return out
	}
	nImg := nIndex[len(nIndex)-1]
	efl := -1.0 / (nImg * last.U)
	bflIdx := len(fwdVerts) - 1
	for bflIdx > 0 && surfaces[bflIdx].Radius() == 0 && surfaces[bflIdx].Thickness == 0 {
		bflIdx--
	}
	bflVert := fwdVerts[bflIdx]
	if math.Abs(bflVert.U) <= 1e-15 {
		return out
	}
	out.FocalLength = efl
	out.BackFocalDistance = -bflVert.Y / bflVert.U
	out.OK = true
	return out
}

// allSpheres reports whether every surface is a plain sphere, the only shape
// whose paraxial power is exactly (nAfter-nBefore)/radius. An asphere's
// paraxial radius is a nonlinear function of the curvature, so the analytic
// curvature derivative would be wrong there.
func allSpheres(surfaces []types.Surface) bool {
	for i := range surfaces {
		s := &surfaces[i]
		if s.Type != "" && s.Type != types.Sphere {
			return false
		}
		if s.Conic != 0 || len(s.Coefficients) > 0 || len(s.PhaseCoefficients) > 0 {
			return false
		}
		if s.Reflects() {
			return false
		}
	}
	return true
}

// Jacobian returns the derivatives of the EFL and of the back focal distance
// with respect to every surface's curvature, in surface order. One forward
// trace and two adjoint sweeps replace the finite-difference columns a damped
// least squares would otherwise need — one full trace per variable per
// iteration. The slices are owned by the scratch (valid until the next call).
//
// The adjoint: with the forward heights y_i and angles u_i, F is linear in
// (y_i, u_{i-1}) for any fixed curvature set, so write F = a_i*y_i + b_i*u_{i-1}
// and sweep back from the target surface:
//
//	dF/dphi_i = -b_i*y_i/n_{i-1}
//	a_{i-1}   = a_i - (a_i*t_{i-1} + b_i)*phi_{i-1}/n_{i-1}
//	b_{i-1}   = (a_i*t_{i-1} + b_i)*n_{i-2}/n_{i-1}
//
// where phi_i is the surface power and n the index before/after it. ok is false
// for an empty or non-spherical system, or one whose forward trace has no image
// space angle; the caller then falls back to finite differences.
func (s *FirstOrderScratch) Jacobian(surfaces []types.Surface, nIndex []float64) (dEFL, dBFD []float64, ok bool) {
	n := len(surfaces)
	if n == 0 || len(nIndex) != n || !allSpheres(surfaces) {
		return nil, nil, false
	}
	fo := s.FirstOrder(surfaces, nIndex)
	if !fo.OK {
		return nil, nil, false
	}
	if cap(s.gradEFL) < n {
		s.gradEFL = make([]float64, n)
		s.gradBFD = make([]float64, n)
	}
	dE, dB := s.gradEFL[:n], s.gradBFD[:n]
	for i := 0; i < n; i++ {
		dE[i], dB[i] = 0, 0
	}
	nBefore := func(i int) float64 {
		if i == 0 {
			return 1
		}
		return nIndex[i-1]
	}
	phiAt := func(i int) float64 {
		r := surfaces[i].ParaxialRadius
		if r == 0 {
			return 0
		}
		return surfacePower(surfaces[i], nBefore(i), nIndex[i], r)
	}
	nImg := nIndex[n-1]
	efl := fo.FocalLength
	// The back focal distance is measured from the last lens vertex, skipping
	// the image plane (same rule as Compute and FirstOrder).
	bflIdx := n - 1
	for bflIdx > 0 && surfaces[bflIdx].Radius() == 0 && surfaces[bflIdx].Thickness == 0 {
		bflIdx--
	}
	yB := s.vertices[bflIdx].Y
	uB := s.vertices[bflIdx].U
	// sweep accumulates dF/dc for the target surface k with the adjoint seeded
	// as (a, b) at that surface.
	sweep := func(k int, a, b float64, out []float64) {
		for i := k; i >= 0; i-- {
			// phi_i = k_i*c_i for every sphere (k = nAfter-nBefore), so
			// dF/dc_i = dF/dphi_i * k_i.
			out[i] = -b * s.vertices[i].Y / nBefore(i) * (nIndex[i] - nBefore(i))
			if i > 0 {
				j := i - 1
				ab := a*surfaces[j].Thickness + b
				phiJ := phiAt(j)
				a = a - ab*phiJ/nIndex[j]
				b = ab * nBefore(j) / nIndex[j]
			}
		}
	}
	// EFL = -1/(nImg*u_last): dEFL/du_last = EFL^2*nImg.
	sweep(n-1, -phiAt(n-1)/nIndex[n-1], nBefore(n-1)/nIndex[n-1], dE)
	for i := 0; i < n; i++ {
		dE[i] *= efl * efl * nImg
	}
	// BFD = -y_b/u_b: dBFD/dc = (-u_b*dy_b + y_b*du_b)/u_b^2.
	if cap(s.gradY) < n {
		s.gradY = make([]float64, n)
		s.gradU = make([]float64, n)
	}
	yGrad, uGrad := s.gradY[:n], s.gradU[:n]
	sweep(bflIdx, 1, 0, yGrad)
	sweep(bflIdx, -phiAt(bflIdx)/nIndex[bflIdx], nBefore(bflIdx)/nIndex[bflIdx], uGrad)
	if math.Abs(uB) > 1e-15 {
		u2 := uB * uB
		for i := 0; i < n; i++ {
			dB[i] = (-uB*yGrad[i] + yB*uGrad[i]) / u2
		}
	}
	return dE, dB, true
}

func Compute(
	system types.System,
	wavelength float64,
	gc *glass.Catalog,
	objectHeight float64,
	chiefRays []types.ChiefRayResult,
) types.ParaxialResult {
	surfaces := system.Surfaces
	if len(surfaces) == 0 {
		// A document without surfaces has no first order; return the zero
		// result rather than indexing an empty trace.
		return types.ParaxialResult{}
	}
	var r types.ParaxialResult
	nIndex := resolveIndices(surfaces, wavelength, gc)

	nObj := 1.0
	nImg := 1.0
	if len(surfaces) > 0 {
		nImg = nIndex[len(surfaces)-1]
	}

	tt := totalTrack(surfaces)
	stopIdx := stopSurfaceIndex(surfaces, system.StopSurface)

	r.TotalTrack = tt
	r.ObjectSpaceIndex = nObj
	r.ImageSpaceIndex = nImg

	// Glass-role classification of every lens element (paraxial.GlassRoles).
	// Computed here, before the early returns of the marginal-ray trace, so the
	// element_roles output is always populated.
	for _, er := range GlassRoles(surfaces, gc) {
		r.ElementRoles = append(r.ElementRoles, types.ElementRole{
			SurfaceIDs: er.SurfaceIDs,
			Phi:        er.Phi,
			Y:          er.Y,
			W:          er.W,
			Role:       er.Role,
			NDTarget:   er.NDTarget,
			VTarget:    er.VTarget,
			NDActual:   er.NDActual,
			VActual:    er.VActual,
		})
	}

	// --- Forward marginal ray trace (infinite conjugate) ---
	fwdVerts, _ := traceForward(surfaces, nIndex, 1.0, 0.0)
	if len(fwdVerts) == 0 {
		return r
	}
	r.MarginalHeights = make([]float64, len(fwdVerts))
	for i := range fwdVerts {
		r.MarginalHeights[i] = fwdVerts[i].Y
	}

	// EFL uses the last vertex's angle (image space)
	lastVert := fwdVerts[len(fwdVerts)-1]
	uLast := lastVert.U

	if math.Abs(uLast) > 1e-15 {
		efl := -1.0 / (nImg * uLast)
		r.FocalLength = efl
		r.SecondFocalLength = efl

		// BFL from last LENS surface vertex (skip image plane at end)
		bflIdx := len(fwdVerts) - 1
		for bflIdx > 0 && surfaces[bflIdx].Radius() == 0 && surfaces[bflIdx].Thickness == 0 {
			bflIdx--
		}
		bflVert := fwdVerts[bflIdx]
		bfl := -bflVert.Y / bflVert.U
		r.SecondPrincipalFocus = bfl

		r.SecondPrincipalPoint = bfl - efl
		r.SecondNodalPoint = r.SecondPrincipalPoint
	} else {
		return r
	}

	// --- Reverse marginal ray trace (for front cardinal points) ---
	revVerts, _ := traceReversed(surfaces, nIndex, 1.0, 0.0)
	if len(revVerts) > 0 {
		// Front side: use the first real surface (from the front).
		// revVerts[N-1] corresponds to surfaces[0] (first surface).
		frontIdx := len(revVerts) - 1
		frontVert := revVerts[frontIdx]
		yR, uR := frontVert.Y, frontVert.U

		if math.Abs(uR) > 1e-15 {
			ffl := -1.0 / (nObj * uR)
			fflMag := math.Abs(ffl)
			r.FirstFocalLength = fflMag

			frontFocus := -yR / uR
			r.FirstPrincipalFocus = frontFocus

			r.FirstPrincipalPoint = frontFocus + fflMag
			r.FirstNodalPoint = r.FirstPrincipalPoint
		}
	}

	// --- Entrance pupil ---
	// A prepared pupil (chief.pupil + chief.aperture) is authoritative: it is
	// the plane chief traces and the diameter every consumer must report, so
	// paraxial never re-derives a second one. Without it, an explicit stop
	// supplies its paraxial image; a stop-free document prefers the chief-ray
	// entrance pupil and falls back to the fixed-aperture estimate.
	if system.Pupil != nil && system.Pupil.Diameter > 0 {
		r.EntrancePupilLocation = system.Pupil.AxialPosition
		r.EntrancePupilDiameter = system.Pupil.Diameter
	} else {
		var chiefPupil *types.Pupil
		for _, cr := range chiefRays {
			if cr.EntrancePupil != nil && cr.EntrancePupil.Radius > 0 {
				r.EntrancePupilLocation = cr.EntrancePupil.Center.Z
				chiefPupil = cr.EntrancePupil
				break
			}
		}

		if stopIdx >= 0 {
			stopR := surfaces[stopIdx].Diameter / 2.0
			if stopR > 0 {
				pupilRay := tracePupilBackward(surfaces, nIndex, stopIdx, 0, 1.0)
				if math.Abs(pupilRay.U) > 1e-15 {
					if chiefPupil == nil {
						r.EntrancePupilLocation = -pupilRay.Y / pupilRay.U
					}
					eRay := tracePupilBackward(surfaces, nIndex, stopIdx, stopR, 0)
					epRad := math.Abs(eRay.Y + eRay.U*(r.EntrancePupilLocation))
					r.EntrancePupilDiameter = 2 * epRad
				}
			}
		} else if chiefPupil != nil {
			r.EntrancePupilDiameter = 2 * chiefPupil.Radius
		} else {
			// Stop-free, no chief pupil: infer from the beam-aware fixed-aperture
			// projection or first-glass/mirror surface estimate.
			if epRad := EntrancePupilRadiusStopFree(surfaces, wavelength, gc); epRad > 0 {
				r.EntrancePupilDiameter = 2 * epRad
				// Use the Z of the tightest fixed aperture as the entrance-pupil location.
				if z := surface.FixedMinApertureRadiusZ(surfaces); z != 0 {
					r.EntrancePupilLocation = z
				}
			}
		}
	}

	if r.EntrancePupilDiameter > 0 && math.Abs(r.FocalLength) > 1e-15 {
		r.InfConjImageSpaceFNumber = r.FocalLength / r.EntrancePupilDiameter
		if r.InfConjImageSpaceFNumber > 0 {
			r.InfConjImageSpaceNA = 1.0 / (2.0 * r.InfConjImageSpaceFNumber)
		}
		r.ImageSpaceFNumber = r.InfConjImageSpaceFNumber
		r.ImageSpaceNA = r.InfConjImageSpaceNA
	}

	// --- Exit pupil ---
	if stopIdx >= 0 {
		stopR := surfaces[stopIdx].Diameter / 2.0
		if stopR > 0 {
			pRay := tracePupilForward(surfaces, nIndex, stopIdx, 0, 1.0)
			if math.Abs(pRay.U) > 1e-15 {
				epLoc := -pRay.Y / pRay.U
				r.ExitPupilLocation = epLoc

				eRay := tracePupilForward(surfaces, nIndex, stopIdx, stopR, 0)
				epRad := math.Abs(eRay.Y + eRay.U*epLoc)
				r.ExitPupilDiameter = 2 * epRad
			}
		}
	}

	// --- Half-angle of view ---
	maxAngle := 0.0
	for _, cr := range chiefRays {
		if cr.FieldAngle > maxAngle {
			maxAngle = cr.FieldAngle
		}
	}
	if maxAngle > 0 {
		r.HalfAngleOfView = maxAngle
	}

	// --- Magnification (finite conjugate) ---
	if objectHeight > 0 {
		magVerts, _ := traceForward(surfaces, nIndex, objectHeight, 0.0)
		if len(magVerts) > 0 {
			yImg := magVerts[len(magVerts)-1].Y
			r.Magnification = yImg / objectHeight
			if math.Abs(r.Magnification) > 1e-15 {
				r.Minification = 1.0 / math.Abs(r.Magnification)
			}
		}
	}

	return r
}

// stopEntrancePupil back-traces the paraxial ray from the explicit aperture
// stop and returns the entrance-pupil axial location (the object-space axis
// crossing, measured from surface 0's vertex) together with the entrance-pupil
// radius. ok is false when the system has no explicit stop, the stop has no
// clear aperture, or the crossing is ill-conditioned (a ray leaving parallel).
func stopEntrancePupil(surfaces []types.Surface, stopSurface int, wavelength float64, gc *glass.Catalog) (loc, radius float64, ok bool) {
	stopIdx := stopSurfaceIndex(surfaces, stopSurface)
	if stopIdx < 0 {
		return 0, 0, false
	}
	stopR := surfaces[stopIdx].Diameter / 2.0
	if stopR <= 0 {
		return 0, 0, false
	}
	nIndex := resolveIndices(surfaces, wavelength, gc)
	pupilRay := tracePupilBackward(surfaces, nIndex, stopIdx, 0, 1.0)
	if math.Abs(pupilRay.U) <= 1e-15 {
		return 0, 0, false
	}
	loc = -pupilRay.Y / pupilRay.U
	eRay := tracePupilBackward(surfaces, nIndex, stopIdx, stopR, 0)
	return loc, math.Abs(eRay.Y + eRay.U*loc), true
}

// EntrancePupil returns the paraxial entrance pupil of an explicit stop: the
// object-space axis crossing of the ray back-traced from the stop centre
// (location, measured from surface 0's vertex) and the entrance-pupil radius
// (stop radius imaged through the preceding surfaces). The entrance pupil is
// the stop's *image*, so the location is generally not the stop's own Z. ok is
// false when the system has no explicit stop, the stop has no clear aperture,
// or the crossing is ill-conditioned.
func EntrancePupil(surfaces []types.Surface, stopSurface int, wavelength float64, gc *glass.Catalog) (location, radius float64, ok bool) {
	return stopEntrancePupil(surfaces, stopSurface, wavelength, gc)
}

// EntrancePupilAtPlane returns the object-space image of a plane at zPlane
// with the given clear radius: the entrance-pupil location and radius of a
// physical stop placed there. The preceding surfaces are used unchanged; a
// zero-power plane is inserted into a copy of the list, so the back-trace is
// the same one EntrancePupil performs for a physical stop. A plane at an
// existing surface vertex reuses that surface with the supplied radius.
//
// ok is false for a plane outside the surface track, a front group crossing a
// fold (where the unfolded Z is a different axis), a non-positive radius, or
// an ill-conditioned back-trace.
func EntrancePupilAtPlane(surfaces []types.Surface, zPlane, radius, wavelength float64, gc *glass.Catalog) (location, epRadius float64, ok bool) {
	if radius <= 0 || len(surfaces) == 0 {
		return 0, 0, false
	}
	// A plane in front of the first surface is already in object space: it is
	// its own entrance pupil.
	if zPlane < surfaces[0].PhysicalZ-1e-9 {
		return zPlane, radius, true
	}
	// Reuse an existing vertex when the plane coincides with it.
	for i := range surfaces {
		if math.Abs(surfaces[i].PhysicalZ-zPlane) <= 1e-9 {
			work := append([]types.Surface{}, surfaces...)
			work[i].Diameter = 2 * radius
			surface.Precompute(work)
			return stopEntrancePupil(work, work[i].ID, wavelength, gc)
		}
	}
	next := -1
	for i := range surfaces {
		if surfaces[i].PhysicalZ > zPlane+1e-9 {
			next = i
			break
		}
	}
	if next <= 0 || next >= len(surfaces) {
		return 0, 0, false
	}
	for i := 0; i < next; i++ {
		if surfaces[i].Bends() {
			return 0, 0, false
		}
	}
	front := surfaces[next-1]
	d1 := zPlane - front.PhysicalZ
	d2 := surfaces[next].PhysicalZ - zPlane
	if d1 <= 0 || d2 <= 0 {
		return 0, 0, false
	}
	maxID := 0
	for _, s := range surfaces {
		if s.ID > maxID {
			maxID = s.ID
		}
	}
	work := make([]types.Surface, 0, len(surfaces)+1)
	work = append(work, surfaces[:next]...)
	work[next-1].Thickness = d1
	dummy := types.Surface{
		ID:        maxID + 1,
		Type:      types.Sphere,
		Curvature: 0,
		Thickness: d2,
		Material:  front.Material,
		Diameter:  2 * radius,
	}
	work = append(work, dummy)
	work = append(work, surfaces[next:]...)
	surface.Precompute(work)
	return stopEntrancePupil(work, dummy.ID, wavelength, gc)
}

// EntrancePupilLocation returns the paraxial entrance-pupil Z for a system with
// an explicit stop: the object-space axis crossing of the ray back-traced from
// the stop centre, i.e. the same quantity Compute reports as
// entrance_pupil_location. The entrance pupil is the stop's *image*, so this is
// generally not the stop's own Z. The location is measured from surface 0's
// vertex; 0 means it could not be determined (no stop / degenerate crossing).
func EntrancePupilLocation(surfaces []types.Surface, stopSurface int, wavelength float64, gc *glass.Catalog) float64 {
	loc, _, ok := stopEntrancePupil(surfaces, stopSurface, wavelength, gc)
	if !ok {
		return 0
	}
	return loc
}

// EntrancePupilRadius returns the paraxial entrance-pupil radius for a system,
// replicating Compute's entrance-pupil section without the glass-role
// classification, EFL/BFL, exit-pupil, or magnification passes. This makes it
// suitable for aperture-radius queries in the DLS hot path where only the EPD
// is needed. The returned radius is at margin 1.0 (no extra safety margin).
func EntrancePupilRadius(surfaces []types.Surface, stopSurface int, wavelength float64, gc *glass.Catalog) float64 {
	// Explicit stop: back-trace the chief and marginal rays from the stop.
	if _, radius, ok := stopEntrancePupil(surfaces, stopSurface, wavelength, gc); ok {
		return radius
	}

	// Stop-free: beam-aware fixed-aperture cap or first-surface estimate.
	return EntrancePupilRadiusStopFree(surfaces, wavelength, gc)
}

// --- Stop-free entrance-pupil estimation ---

const (
	// EstimatedEPDMargin is the safety margin applied to the first-surface
	// EPD estimate when no stop or fixed aperture is present.
	EstimatedEPDMargin = 0.85
	// MaxEstimatedEPDMultiplier caps the first-surface estimate at this
	// multiple to prevent a wildly wrong aperture.
	MaxEstimatedEPDMultiplier = 3.0
)

// EntrancePupilRadiusStopFree returns the beam-aware entrance-pupil radius for
// a system without an explicit stop surface. It replicates the logic used by
// the chief ray and dls grid traces: (1) project every fixed-surface aperture
// back to the reference marginal-ray height (the tightest fixed surface) and
// take the minimum, or (2) fall back to an estimate from the first
// glass/mirror surface radius. The returned radius is at margin 1.0 (no extra
// safety margin), suitable for both EPD reporting and grid sizing.
func EntrancePupilRadiusStopFree(surfaces []types.Surface, wavelength float64, gc *glass.Catalog) float64 {
	rFixed := fixedApertureAtPupil(surfaces, wavelength, gc)
	if rFixed > 0 {
		return rFixed
	}
	rEst := EstimateEntrancePupilRadiusFromFirstSurface(surfaces)
	if rEst > 0 {
		r := rEst * EstimatedEPDMargin
		maxR := rEst * MaxEstimatedEPDMultiplier
		if r > maxR {
			r = maxR
		}
		return r
	}
	return 0
}

// fixedApertureAtPupil returns the grid-radius cap imposed by the surfaces
// with a declared diameter, with each surface's aperture projected back
// to the aperture position along the paraxial marginal ray. The reference
// marginal height is the tightest fixed surface's (the dynamic-pupil aperture
// position); a surface at marginal height y_s caps the grid at r_s * yRef / y_s.
func fixedApertureAtPupil(surfaces []types.Surface, wavelength float64, gc *glass.Catalog) float64 {
	ys := MarginalRayHeights(surfaces, wavelength, gc)
	if len(ys) != len(surfaces) {
		return surface.FixedMinApertureRadius(surfaces)
	}

	refIdx := -1
	refR := math.MaxFloat64
	for i, s := range surfaces {
		if s.Diameter <= 0 {
			continue
		}
		if s.Diameter/2 < refR {
			refR = s.Diameter / 2
			refIdx = i
		}
	}
	if refIdx < 0 || math.Abs(ys[refIdx]) < 1e-12 {
		return surface.FixedMinApertureRadius(surfaces)
	}
	yRef := math.Abs(ys[refIdx])

	best := math.MaxFloat64
	for i, s := range surfaces {
		if s.Diameter <= 0 {
			continue
		}
		if i >= len(ys) || math.Abs(ys[i]) < 1e-12 {
			continue
		}
		cap := (s.Diameter / 2) * yRef / math.Abs(ys[i])
		if cap < best {
			best = cap
		}
	}
	if best == math.MaxFloat64 {
		return surface.FixedMinApertureRadius(surfaces)
	}
	return best
}

// EstimateEntrancePupilDiameterFromFirstSurface returns an estimated
// entrance-pupil diameter as 2*|R| where R is the radius of the first
// surface that carries glass (material != AIR) or is a mirror
// (reflect:true). Plane surfaces (curvature==0) are skipped. When no such
// surface exists the estimate is 0.
func EstimateEntrancePupilDiameterFromFirstSurface(surfaces []types.Surface) float64 {
	for _, s := range surfaces {
		if s.Curvature == 0 {
			continue
		}
		isGlass := !s.Material.IsAir()
		if !isGlass && !s.Reflects() {
			continue
		}
		r := s.Radius()
		if r == 0 {
			continue
		}
		return 2 * math.Abs(r)
	}
	return 0
}

// EstimateEntrancePupilRadiusFromFirstSurface returns the radius form of the
// first-surface EPD estimate.
func EstimateEntrancePupilRadiusFromFirstSurface(surfaces []types.Surface) float64 {
	d := EstimateEntrancePupilDiameterFromFirstSurface(surfaces)
	if d <= 0 {
		return 0
	}
	return d / 2
}

// ChiefImageHeightSlope returns the paraxial image-plane height per unit
// object-space field slope (tan θ) of the chief ray that passes through the
// centre of stopSurface. Distortion referenced to this height stays zero for a
// defocused but distortion-free system; an EFL·tanθ reference would carry the
// image-plane defocus as a constant offset.
func ChiefImageHeightSlope(surfaces []types.Surface, stopSurface int, wavelength float64, gc *glass.Catalog) (float64, bool) {
	if len(surfaces) == 0 {
		return 0, false
	}
	stopIdx := stopSurfaceIndex(surfaces, stopSurface)
	if stopIdx < 0 || stopIdx >= len(surfaces) {
		return 0, false
	}
	nIndex := resolveIndices(surfaces, wavelength, gc)
	// The first-order trace is linear in (initial height y0, initial slope u0).
	// Solve for the y0 that puts the ray through height 0 at the stop surface
	// with unit object-space slope, then read its image-plane height.
	vertsA, _ := traceForward(surfaces, nIndex, 1, 0)
	vertsB, _ := traceForward(surfaces, nIndex, 0, 1)
	if len(vertsA) <= stopIdx || len(vertsB) <= stopIdx {
		return 0, false
	}
	a := vertsA[stopIdx].Y
	b := vertsB[stopIdx].Y
	if math.Abs(a) < 1e-15 {
		return 0, false
	}
	vertsImage, _ := traceForward(surfaces, nIndex, -b/a, 1)
	if len(vertsImage) == 0 {
		return 0, false
	}
	return vertsImage[len(vertsImage)-1].Y, true
}
