package ray

import (
	"math"

	"github.com/hiroki/rayweaver/internal/coating"
	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/polarization"
	"github.com/hiroki/rayweaver/internal/raymath"
	"github.com/hiroki/rayweaver/internal/surface"
	"github.com/hiroki/rayweaver/internal/types"
)

type RayError string

const (
	ErrSurfaceNotFound RayError = "surface_not_found"
	ErrMissedSurface   RayError = "missed_surface"
	ErrApertureStop    RayError = "aperture_stop"
	ErrTIR             RayError = "total_internal_reflection"
	ErrGlassPathShort  RayError = "glass_path_too_short"
	ErrGlassPathLong   RayError = "glass_path_too_long"
)

type Engine struct {
	Glass   *glass.Catalog
	Coating *coating.Catalog
	// SkipApertures makes every ray this engine traces ignore the clear
	// apertures and the stop, as if no surface declared a diameter. The seed's
	// evaluation sets it to measure a layout the way the device's ray kernel
	// does (the kernel has no diameters, so its survival is geometric); a
	// measurement that judges buildability (the saved lens) leaves it off.
	SkipApertures bool
	// chiefScratch is the result buffer behind TraceRayReuse.
	chiefScratch []types.SurfaceResult
}

func NewEngine(gc *glass.Catalog, cc *coating.Catalog) *Engine {
	return &Engine{
		Glass:   gc,
		Coating: cc,
	}
}

// TraceRayInto is like TraceRay but appends per-surface results into dst and
// returns the extended slice. When dst is nil a new slice is allocated (same as
// TraceRay). Callers that trace many rays through the same system can pre-
// allocate a shared slab and hand out sub-slices, eliminating the per-ray
// allocation that previously dominated the heap profile.
func (e *Engine) TraceRay(ray types.Ray, surfaces []types.Surface, detail bool) types.RayResult {
	surfs, errCode := e.TraceRayInto(ray, surfaces, detail, nil)
	return e.rayResult(ray, surfs, errCode)
}

// TraceRayReuse is TraceRay writing into the engine's own result buffer: the
// result is valid until the next TraceRayReuse call on the same engine. The
// field aim and the image-height measurement trace one chief ray after another
// on the same engine, and a fresh per-surface slice per trace was the seed
// confirmation's largest allocation after the stop search. The result's
// Surfaces slice is shared, so a caller that keeps it must use TraceRay.
func (e *Engine) TraceRayReuse(ray types.Ray, surfaces []types.Surface) types.RayResult {
	surfs, errCode := e.TraceRayInto(ray, surfaces, false, e.chiefScratch[:0])
	e.chiefScratch = surfs
	return e.rayResult(ray, surfs, errCode)
}

// rayResult assembles the public result, including the error surface trimming
// and the error text.
func (e *Engine) rayResult(ray types.Ray, surfs []types.SurfaceResult, errCode string) types.RayResult {
	result := types.RayResult{
		ID:         ray.ID,
		Wavelength: ray.Wavelength,
		Surfaces:   surfs,
	}

	if errCode != "" {
		result.ErrorCode = errCode
		// When the caller did not ask for error surfaces, remove the one
		// that TraceRayInto appended into the slab.
		if !ray.IncludeErrorSurfaces && len(surfs) > 0 {
			surfs = surfs[:len(surfs)-1]
			result.Surfaces = surfs
		}
		switch errCode {
		case string(ErrMissedSurface):
			result.Error = "ray missed surface"
		case string(ErrApertureStop):
			result.Error = "ray missed surface (aperture stop)"
		case string(ErrTIR):
			result.Error = "total internal reflection"
		case string(ErrGlassPathShort):
			result.Error = "ray missed surface (glass path too short)"
		case string(ErrGlassPathLong):
			result.Error = "ray missed surface (glass path too long)"
		default:
			result.Error = errCode
		}
		return result
	}

	last := surfs[len(surfs)-1]
	result.OPLTotal = last.OPL
	result.IntensityS = last.IntensityS
	result.IntensityP = last.IntensityP
	return result
}

// virtualHit returns where the ray crosses the surface's vertex tangent plane
// (local z = 0), used to keep a ray alive past a surface it misses. It is a
// geometric extension, not a physical intersection: the point lies on the ray
// and the direction is unchanged, so the surfaces after the miss are measured
// from a defined state. ok is false when the ray is parallel to the plane or
// the plane lies behind the ray (no forward extension).
func virtualHit(localOrigin, localDir types.Vec3) (t float64, hit types.Vec3, ok bool) {
	if math.Abs(localDir.Z) < 1e-12 {
		return 0, types.Vec3{}, false
	}
	t = -localOrigin.Z / localDir.Z
	if t < 0 {
		return 0, types.Vec3{}, false
	}
	return t, types.Vec3{
		X: localOrigin.X + localDir.X*t,
		Y: localOrigin.Y + localDir.Y*t,
		Z: 0,
	}, true
}

// missMargin is the signed clearance (mm) of a ray that does not intersect a
// surface, approximated by its base sphere: |R| − perpendicular distance from
// the sphere centre to the ray line. It is positive when the line cuts the
// sphere and negative when it passes outside, vanishing continuously at the
// tangent ray. A plane only misses when the ray is parallel to it, for which
// the returned margin is negative. It is the "approximate margin" the soft
// trace uses for a missed surface; an asphere's departure from its base sphere
// is ignored.
func missMargin(surf *types.Surface, localOrigin, localDir types.Vec3) (float64, bool) {
	R := surf.Radius()
	if R == 0 {
		return -math.Abs(localDir.Z), true
	}
	r := math.Abs(R)
	// The sphere centre is at local (0, 0, R).
	ox := localOrigin.X
	oy := localOrigin.Y
	oz := localOrigin.Z - R
	b := ox*localDir.X + oy*localDir.Y + oz*localDir.Z
	w2 := ox*ox + oy*oy + oz*oz
	d2 := w2 - b*b
	if d2 < 0 {
		d2 = 0
	}
	return r - math.Sqrt(d2), true
}

// TraceRayInto is like TraceRay but appends per-surface results into dst and
// returns the extended slice plus an error code (empty on success). When dst
// is nil a new slice is allocated (same as TraceRay). Callers that trace many
// rays through the same system can pre-allocate a shared slab and hand out
// sub-slices, eliminating the per-ray allocation that previously dominated the
// heap profile.
//
// On error (surface not found, TIR, aperture stop, etc.) TraceRayInto appends
// an error surface into the slab and returns the error code. Callers that do
// not want the error surface (e.g. TraceRay with IncludeErrorSurfaces=false)
// truncate the last element.
func (e *Engine) TraceRayInto(ray types.Ray, surfaces []types.Surface, detail bool, dst []types.SurfaceResult) ([]types.SurfaceResult, string) {
	surfs := dst

	// errAppend appends an error surface into the slab for the given surface
	// ID and returns the extended slab. Used by error return paths so the
	// caller always gets at least one entry for extent calculations.
	errAppend := func(errCode string, surfID int) []types.SurfaceResult {
		sr := types.SurfaceResult{
			SurfaceID:   surfID,
			Interaction: types.Missed,
			OPL:         0,
			ErrorCode:   errCode,
		}
		if n := len(surfs); n > 0 {
			last := &surfs[n-1]
			sr.OPL = last.OPL
			sr.Position = last.Position
			sr.Direction = last.Direction
			sr.Thickness = last.Thickness
		}
		return append(surfs, sr)
	}

	// Fast path: use the previous surface's OPL as the base for cumulative OPL.
	prevOPL := func() float64 {
		if n := len(surfs); n > 0 {
			return surfs[n-1].OPL
		}
		return 0
	}

	// record is a shorthand that appends a SurfaceResult.
	record := func(sr types.SurfaceResult) {
		surfs = append(surfs, sr)
	}

	state := ray.Initial
	jones := ray.Jones

	// field is the propagated 3D complex electric field in global coordinates.
	// It starts from the ray's Jones vector (global XY convention) unless the
	// caller supplied an explicit 3D field (e.g. a transverse-to-chief-ray
	// frame for an off-axis field).
	field := types.Vec3C{X: ray.Jones.Ex, Y: ray.Jones.Ey}
	if ray.InitialField != nil {
		field = *ray.InitialField
	}

	var glassEntryPos types.Vec3
	var glassEntrySurfaceID int

	// In Lenient mode, aperture and glass-path checks still run but each failure
	// is recorded per-surface (rather than aborting the trace). The explicit skip
	// flags (SkipApertureCheck etc.) still bypass the checks entirely.
	skipAperture := ray.SkipApertureCheck || e.SkipApertures
	skipGlassPath := ray.SkipGlassPathCheck
	skipComputed := ray.SkipComputedApertureCheck || e.SkipApertures
	ignoreOpenCaps := ray.IgnoreOpenApertureCaps || e.SkipApertures
	soft := ray.SoftTrace

	// ranks maps every path entry to its surface's position in the list. The
	// interaction (refraction vs path-encoded reflection) is decided by the
	// direction of the *surface sequence*, not by the numeric IDs: an inserted
	// surface may carry any unused ID (e.g. 14 between 6 and 7) and the IDs are
	// labels, while the list order is the physical order the fold walk builds.
	// Most optical paths are shorter than 16 entries; keeping the rank map on
	// the stack avoids a per-ray heap allocation on the hot pupil-trace path.
	var rankBuf [16]int
	var ranks []int
	if len(ray.Path) <= len(rankBuf) {
		ranks = rankBuf[:len(ray.Path)]
	} else {
		ranks = make([]int, len(ray.Path))
	}
	for i, id := range ray.Path {
		ranks[i] = indexOfSurface(surfaces, id)
	}

	for i := 0; i < len(ray.Path); i++ {
		currentID := ray.Path[i]

		if currentID == 0 {
			sr := types.SurfaceResult{
				SurfaceID:   0,
				Position:    state.Origin,
				Direction:   state.Direction.Normalize(),
				Interaction: types.Transmit,
				Thickness:   0,
				OPL:         prevOPL(),
				Jones:       jones,
				Field:       field,
				IntensityS:  1.0,
				IntensityP:  1.0,
			}
			record(sr)
			continue
		}

		currentSurf := findSurface(surfaces, currentID)
		if currentSurf == nil {
			return errAppend(string(ErrSurfaceNotFound), currentID), string(ErrSurfaceNotFound)
		}

		localOrigin := currentSurf.GlobalToLocal.MultiplyPoint(state.Origin)
		localDir := currentSurf.GlobalToLocal.MultiplyVector(state.Direction).Normalize()

		// The incoming global direction at this surface, used for the
		// polarization s/p frame.
		incidentGlobal := state.Direction

		t, ok := intersect(currentSurf, localOrigin, localDir, ray.AllowSurfaceCrossing)
		if !ok {
			margin, hasMargin := 0.0, false
			if soft {
				margin, hasMargin = missMargin(currentSurf, localOrigin, localDir)
			}
			if soft || ray.VirtualMiss {
				if vt, vhit, vok := virtualHit(localOrigin, localDir); vok {
					globalPos := currentSurf.LocalToGlobal.MultiplyPoint(vhit)
					sr := types.SurfaceResult{
						SurfaceID:   currentID,
						Position:    globalPos,
						Direction:   state.Direction,
						Interaction: types.Virtual,
						Thickness:   vt,
						OPL:         prevOPL(),
						Jones:       jones,
						ErrorCode:   string(ErrMissedSurface),
					}
					if soft && hasMargin {
						sr.HasMissMargin = true
						sr.MissMargin = margin
					}
					record(sr)
					state.Origin = globalPos
					continue
				}
			}
			if soft || ray.Lenient {
				sr := types.SurfaceResult{
					SurfaceID:   currentID,
					Position:    state.Origin,
					Direction:   state.Direction,
					Interaction: types.Missed,
					Thickness:   0,
					OPL:         prevOPL(),
					Jones:       jones,
					ErrorCode:   string(ErrMissedSurface),
				}
				if soft && hasMargin {
					sr.HasMissMargin = true
					sr.MissMargin = margin
				}
				record(sr)
				continue
			}
			return errAppend(string(ErrMissedSurface), currentID), string(ErrMissedSurface)
		}
		if i == 0 && t < 1e-12 {
			if soft || ray.Lenient {
				sr := types.SurfaceResult{
					SurfaceID:   currentID,
					Position:    state.Origin,
					Direction:   state.Direction,
					Interaction: types.Missed,
					Thickness:   t,
					OPL:         prevOPL(),
					Jones:       jones,
					ErrorCode:   string(ErrMissedSurface),
				}
				if soft {
					if margin, ok := missMargin(currentSurf, localOrigin, localDir); ok {
						sr.HasMissMargin = true
						sr.MissMargin = margin
					}
				}
				record(sr)
				continue
			}
			return errAppend(string(ErrMissedSurface), currentID), string(ErrMissedSurface)
		}

		hitPoint := types.Vec3{
			X: localOrigin.X + localDir.X*t,
			Y: localOrigin.Y + localDir.Y*t,
			Z: localOrigin.Z + localDir.Z*t,
		}

		// Only the explicit skip flags relax this test. skipGlassPath gates the
		// min_glass_path test below (dls.TraceFieldGrid raises it for the
		// on-axis field, which has no off-axis edge to protect); it must not
		// exempt a clear aperture here too, or a merit grid could not see an
		// aperture clipping the on-axis bundle.
		//
		// A fixed diameter clips every trace. A surface without one is
		// fit-managed: the solver (skipComputed) clips at max_diameter only,
		// the fit measurement (ignoreOpenCaps) opens it entirely, and the
		// report clips at computed_diameter / max_diameter.
		var apertureMargin float64
		hasApertureMargin := false
		if !skipAperture && currentID != ray.ExemptApertureSurface {
			clip := currentSurf.ClipDiameter(skipComputed, ignoreOpenCaps)
			if clip > 0 {
				rHit := math.Sqrt(hitPoint.X*hitPoint.X + hitPoint.Y*hitPoint.Y)
				if soft {
					// Record the signed radial clearance and keep refracting as
					// if the aperture were open: the soft survival weight,
					// not the trace, decides how much the ray contributes.
					hasApertureMargin = true
					apertureMargin = clip/2 - rHit
				} else if rHit > clip/2 {
					if ray.Lenient {
						sr := types.SurfaceResult{
							SurfaceID:   currentID,
							Position:    currentSurf.LocalToGlobal.MultiplyPoint(hitPoint),
							Direction:   state.Direction,
							Interaction: types.Missed,
							Thickness:   t,
							OPL:         prevOPL(),
							Jones:       jones,
							ErrorCode:   string(ErrApertureStop),
						}
						record(sr)
						continue
					}
					// Record the hit before failing: the ray did reach this
					// surface, so its height is a real measurement of the beam
					// the aperture has to cover. Extent/envelope callers read
					// it; returning the previous surface's position instead
					// made a clipped fixed aperture look like a surface the
					// beam never reached.
					record(types.SurfaceResult{
						SurfaceID:   currentID,
						Position:    currentSurf.LocalToGlobal.MultiplyPoint(hitPoint),
						Direction:   state.Direction,
						Interaction: types.Missed,
						Thickness:   t,
						OPL:         prevOPL(),
						Jones:       jones,
						ErrorCode:   string(ErrApertureStop),
					})
					return surfs, string(ErrApertureStop)
				}
			}
		}

		normal := computeNormal(currentSurf, hitPoint)

		cosTheta1 := -localDir.Dot(normal)
		if cosTheta1 < 0 {
			cosTheta1 = -cosTheta1
			normal = normal.Negate()
		}

		interaction := types.Transmit
		if currentSurf.Reflects() {
			interaction = types.Reflect
		} else if i+1 < len(ray.Path) {
			// The object entry has no predecessor in the list; use its own rank
			// so the direction test sees a zero first step (a refraction).
			prevRank := ranks[i]
			if i > 0 {
				prevRank = ranks[i-1]
			}
			interaction = raymath.DetermineInteraction(prevRank, ranks[i], ranks[i+1])
		}

		// Incident and emergent media depend on the physical travel direction.
		// A forward ray approaches surface i from the object side (medium
		// M[i-1]) and leaves into M[i]; after a path-encoded reflection it
		// travels backward, approaching from the image side (medium M[i]) and
		// leaving into M[i-1]. Fold-mirror surfaces rotate the beam frame so
		// the ray keeps travelling +Z locally; localDir.Z < 0 therefore
		// identifies ghost backward travel.
		n1mat := materialBefore(surfaces, currentID)
		n2mat := currentSurf.Material
		if localDir.Z < 0 {
			n1mat, n2mat = n2mat, n1mat
		}
		n1 := e.indexOf(ray, n1mat)
		n2 := e.indexOf(ray, n2mat)

		holographic := currentSurf.Holographic != nil && interaction == types.Transmit
		thinLens := currentSurf.Type == types.ThinLens && interaction == types.Transmit && !holographic
		optilandThinLens := thinLens && currentSurf.ThinLensKind == types.ThinLensKindOptiland
		idealElement := holographic || thinLens
		tir := false
		var tirMargin float64
		hasTIRMargin := false
		if interaction == types.Transmit && !idealElement && n1 > n2 && n2 > 0 {
			// TIR is possible only from a denser to a rarer medium; the signed
			// angular clearance is critical − incidence (rad).
			crit := math.Asin(n2 / n1)
			cosI := math.Max(-1, math.Min(1, cosTheta1))
			tirMargin = crit - math.Acos(cosI)
			hasTIRMargin = true
		}
		if holographic {
			phaseNormal := surface.Normal(*currentSurf, hitPoint)
			h := currentSurf.Holographic
			state.Direction = raymath.HolographicPhaseDeflect(localDir, hitPoint, phaseNormal,
				h.RefPt, h.ObjPt, h.RefVirtual, h.ObjVirtual, currentSurf.DesignWavelength, ray.Wavelength)
		} else if optilandThinLens {
			state.Direction = raymath.OptilandThinLensDeflect(localDir, hitPoint, currentSurf.FocalLength, n1, n2)
		} else if thinLens {
			state.Direction = raymath.ThinLensDeflect(localDir, hitPoint, currentSurf.FocalLength, currentSurf.DesignWavelength, ray.Wavelength)
		} else if interaction == types.Reflect {
			state.Direction = raymath.Reflect(localDir, normal)
		} else {
			newDir, ok := raymath.Refract(localDir, normal, n1, n2)
			if !ok {
				if soft || ray.Lenient {
					tir = true
					interaction = types.Reflect
					state.Direction = raymath.Reflect(localDir, normal)
				} else {
					return errAppend(string(ErrTIR), currentID), string(ErrTIR)
				}
			} else {
				state.Direction = newDir
			}
		}

		var phaseOPL float64
		var phaseEfficiency float64 = 1.0

		// --- Phase Fresnel diffraction (applied to transmitted rays) ---
		if currentSurf.Type == types.PhaseFresnel && interaction == types.Transmit {
			rLocal := math.Hypot(hitPoint.X, hitPoint.Y)
			normR := surface.EffectivePhaseNormRadius(*currentSurf)
			dPhiDr := surface.RadialPhaseGradient(rLocal, currentSurf.PhaseCoefficients, normR)
			lambda0 := currentSurf.DesignWavelength
			if lambda0 <= 0 {
				lambda0 = ray.Wavelength
			}
			order := currentSurf.DiffractionOrder
			if order == 0 {
				order = 1
			}
			thetaInc := math.Acos(math.Abs(cosTheta1))
			efficiency := surface.DiffractionEfficiency(ray.Wavelength, lambda0, thetaInc, dPhiDr, order)
			phaseNormal := surface.Normal(*currentSurf, hitPoint)
			state.Direction = surface.PhaseDeflectionAtNormal(state.Direction, hitPoint, phaseNormal, dPhiDr, ray.Wavelength, order)
			phaseOPL = surface.PhaseOPL(rLocal, currentSurf.PhaseCoefficients, normR, order)
			phaseEfficiency = efficiency
		}

		globalDir := currentSurf.LocalToGlobal.MultiplyVector(state.Direction).Normalize()
		state.Direction = globalDir

		var intensityS, intensityP float64
		var cosTheta2 float64
		// ampS/ampP are the complex amplitude coefficients (Fresnel ts/tp,
		// rs/rp, or 1 for an ideal mirror) applied to the s/p components of
		// the propagated electric field.
		var ampS, ampP complex128 = 1, 1
		coatingApplied := false
		var rs, rp, ts, tp, coatingRs, coatingRp, coatingTs, coatingTp float64

		if idealElement {
			// Ideal phase element (thin lens / hologram): no Fresnel loss.
			intensityS = 1.0
			intensityP = 1.0
			cosTheta2 = cosTheta1
			ts, tp = 1, 1
			ampS, ampP = 1, 1
		} else if tir {
			// TIR in Lenient mode: 100 % reflection.
			intensityS = 1.0
			intensityP = 1.0
			cosTheta2 = cosTheta1
			ampS, ampP = 1, 1
		} else if interaction == types.Reflect {
			cosTheta2 = math.Sqrt(math.Max(0, 1-(n1/n2)*(n1/n2)*(1-cosTheta1*cosTheta1)))
			rs, rp, _, _ = raymath.FresnelAmplitude(n1, n2, cosTheta1, cosTheta2)
			if currentSurf.Reflects() {
				// Fold mirror: ideal reflection.
				intensityS = 1.0
				intensityP = 1.0
				ampS, ampP = 1, 1
			} else {
				// Path-encoded ghost reflection at a lens surface: Fresnel.
				intensityS = rs * rs
				intensityP = rp * rp
				ampS, ampP = complex(rs, 0), complex(rp, 0)
			}
		} else {
			cosTheta2 = math.Sqrt(math.Max(0, 1-(n1/n2)*(n1/n2)*(1-cosTheta1*cosTheta1)))
			_, _, ts, tp = raymath.FresnelAmplitude(n1, n2, cosTheta1, cosTheta2)
			intensityS = ts * ts * (n2 * cosTheta2) / (n1 * cosTheta1)
			intensityP = tp * tp * (n2 * cosTheta2) / (n1 * cosTheta1)
			ampS, ampP = complex(ts, 0), complex(tp, 0)
		}

		if currentSurf.Coating != "" && e.Coating != nil {
			if entry, ok := e.Coating.Lookup(currentSurf.Coating); ok {
				tmmResult := coating.ComputeTMM(n1, n2, entry.Layers, ray.Wavelength, math.Acos(cosTheta1))
				coatingRs = tmmResult.Rs
				coatingRp = tmmResult.Rp
				coatingTs = tmmResult.Ts
				coatingTp = tmmResult.Tp
				if interaction == types.Reflect {
					intensityS = tmmResult.Rs
					intensityP = tmmResult.Rp
				} else {
					intensityS *= tmmResult.Ts
					intensityP *= tmmResult.Tp
				}
				// The TMM gives intensity (power) coefficients; the field
				// amplitudes scale by their square roots.
				if interaction == types.Reflect {
					ampS *= complex(math.Sqrt(tmmResult.Rs), 0)
					ampP *= complex(math.Sqrt(tmmResult.Rp), 0)
				} else {
					ampS *= complex(math.Sqrt(tmmResult.Ts), 0)
					ampP *= complex(math.Sqrt(tmmResult.Tp), 0)
				}
				coatingApplied = true
			}
		}

		// --- Phase diffraction efficiency applied to intensity ---
		if phaseEfficiency < 1.0 {
			intensityS *= phaseEfficiency
			intensityP *= phaseEfficiency
			ampS *= complex(math.Sqrt(phaseEfficiency), 0)
			ampP *= complex(math.Sqrt(phaseEfficiency), 0)
		}

		// --- Polarization propagation ---
		// The surface normal in global coordinates, oriented against the
		// incident ray. The s vector (d×n) is invariant across the surface;
		// the p direction rotates with the outgoing ray.
		nGlobal := currentSurf.LocalToGlobal.MultiplyVector(normal).Normalize()
		dOut := state.Direction
		if interaction == types.Reflect && currentSurf.Reflects() {
			// Ideal fold mirror: reflect the field vector across the surface
			// normal (|E| preserved, correct transverse orientation).
			field = polarization.MirrorReflect(field, nGlobal)
			if coatingApplied {
				b := polarization.ComputeSPBasis(incidentGlobal, nGlobal)
				es, ep := b.Project(field)
				field = polarization.FromSP(b.S, b.OutgoingP(dOut), ampS*es, ampP*ep)
			}
		} else {
			b := polarization.ComputeSPBasis(incidentGlobal, nGlobal)
			es, ep := b.Project(field)
			field = polarization.FromSP(b.S, b.OutgoingP(dOut), ampS*es, ampP*ep)
		}

		globalPos := currentSurf.LocalToGlobal.MultiplyPoint(hitPoint)
		globalDir = state.Direction

		var glassMargin float64
		hasGlassMargin := false
		if !skipGlassPath && glassEntrySurfaceID > 0 {
			path := globalPos.Subtract(glassEntryPos).Length()
			entrySurf := findSurface(surfaces, glassEntrySurfaceID)
			if entrySurf != nil {
				if entrySurf.MinGlassPath > 0 {
					m := path - entrySurf.MinGlassPath
					if soft {
						hasGlassMargin = true
						glassMargin = m
					}
					if m < 0 && !soft {
						if ray.Lenient {
							sr := types.SurfaceResult{
								SurfaceID:   currentID,
								Position:    globalPos,
								Direction:   globalDir,
								Interaction: interaction,
								Thickness:   t,
								OPL:         prevOPL(),
								Jones:       jones,
								ErrorCode:   string(ErrGlassPathShort),
							}
							record(sr)
							state.Origin = globalPos
							glassEntrySurfaceID = 0
							continue
						}
						return errAppend(string(ErrGlassPathShort), currentID), string(ErrGlassPathShort)
					}
				}
				if entrySurf.MaxGlassPath > 0 {
					m := entrySurf.MaxGlassPath - path
					if soft {
						if !hasGlassMargin || m < glassMargin {
							glassMargin = m
						}
						hasGlassMargin = true
					}
					if m < 0 && !soft {
						if ray.Lenient {
							sr := types.SurfaceResult{
								SurfaceID:   currentID,
								Position:    globalPos,
								Direction:   globalDir,
								Interaction: interaction,
								Thickness:   t,
								OPL:         prevOPL(),
								Jones:       jones,
								ErrorCode:   string(ErrGlassPathLong),
							}
							record(sr)
							state.Origin = globalPos
							glassEntrySurfaceID = 0
							continue
						}
						return errAppend(string(ErrGlassPathLong), currentID), string(ErrGlassPathLong)
					}
				}
			}
		}
		if interaction == types.Reflect {
			glassEntrySurfaceID = 0
		} else if !currentSurf.Material.IsAir() {
			glassEntryPos = globalPos
			glassEntrySurfaceID = currentID
		} else {
			glassEntrySurfaceID = 0
		}

		segmentOPL := math.Abs(t) * n1
		segmentOPL += phaseOPL

		sr := types.SurfaceResult{
			SurfaceID:   currentID,
			Position:    globalPos,
			Direction:   globalDir,
			Interaction: interaction,
			Thickness:   t,
			OPL:         segmentOPL,
			Jones:       jones,
			Field:       field,
			IntensityS:  intensityS,
			IntensityP:  intensityP,
		}
		if detail {
			aoi := math.Acos(cosTheta1) * 180 / math.Pi
			sr.AngleOfIncidence = &aoi
			sr.N1 = &n1
			sr.N2 = &n2
			rsd, rpd, tsd, tpd := rs, rp, ts, tp
			sr.Rs = &rsd
			sr.Rp = &rpd
			sr.Ts = &tsd
			sr.Tp = &tpd
			irs := rs * rs
			irp := rp * rp
			sr.IntensityRs = &irs
			sr.IntensityRp = &irp
			if coatingApplied {
				crs, crp, cts, ctp := coatingRs, coatingRp, coatingTs, coatingTp
				sr.CoatingRs = &crs
				sr.CoatingRp = &crp
				sr.CoatingTs = &cts
				sr.CoatingTp = &ctp
			}
		}
		if tir {
			sr.ErrorCode = string(ErrTIR)
		}
		if soft {
			if hasApertureMargin {
				sr.HasApertureMargin = true
				sr.ApertureMargin = apertureMargin
			}
			if hasTIRMargin {
				sr.HasTIRMargin = true
				sr.TIRMargin = tirMargin
			}
			if hasGlassMargin {
				sr.HasGlassPathMargin = true
				sr.GlassPathMargin = glassMargin
			}
		}

		if len(surfs) > 0 {
			prev := &surfs[len(surfs)-1]
			sr.OPL = prev.OPL + segmentOPL
		}

		record(sr)
		state.Origin = globalPos
	}

	return surfs, ""
}

func findSurface(surfaces []types.Surface, id int) *types.Surface {
	for i := range surfaces {
		if surfaces[i].ID == id {
			return &surfaces[i]
		}
	}
	return nil
}

// materialBefore returns the medium on the object side of the surface: the
// material of the surface that precedes `id` in the sequence, skipping any
// intervening fold mirrors (which do not separate media). It is the region a
// forward-travelling ray is in just before hitting the surface, and the region
// a backward-travelling (ghost) ray leaves when crossing the surface.
// indexOf resolves a material's refractive index, preferring the ray's
// precomputed per-trace map (read-only, so concurrent traces need no lock) over
// the catalog's locked index cache. Errors fall back to 1.0, matching the
// previous best-effort behaviour.
func (e *Engine) indexOf(ray types.Ray, mat types.Material) float64 {
	if ray.IndexByMaterial != nil {
		if n, ok := ray.IndexByMaterial[mat]; ok {
			return n
		}
	}
	if e.Glass == nil {
		return 1.0
	}
	n, _ := e.Glass.RefractiveIndex(mat, ray.Wavelength)
	return n
}

func materialBefore(surfaces []types.Surface, id int) types.Material {
	idx := indexOfSurface(surfaces, id)
	if idx <= 0 {
		return types.Material{}
	}
	for idx > 0 {
		s := &surfaces[idx-1]
		if !s.Reflects() {
			return s.Material
		}
		idx--
	}
	return types.Material{}
}

func indexOfSurface(surfaces []types.Surface, id int) int {
	for i := range surfaces {
		if surfaces[i].ID == id {
			return i
		}
	}
	return -1
}

func intersect(surf *types.Surface, origin, dir types.Vec3, allowSurfaceCrossing bool) (float64, bool) {
	return surface.IntersectWithMode(*surf, origin, dir, allowSurfaceCrossing)
}

func computeNormal(surf *types.Surface, p types.Vec3) types.Vec3 {
	return surface.Normal(*surf, p)
}
