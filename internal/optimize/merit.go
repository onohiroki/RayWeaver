package optimize

import (
	"fmt"
	"math"

	"github.com/hiroki/rayweaver/internal/chief"
	"github.com/hiroki/rayweaver/internal/dls"
	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/paraxial"
	"github.com/hiroki/rayweaver/internal/psf"
	"github.com/hiroki/rayweaver/internal/pupil"
	"github.com/hiroki/rayweaver/internal/ray"
	"github.com/hiroki/rayweaver/internal/raymath"
	"github.com/hiroki/rayweaver/internal/types"
	"github.com/hiroki/rayweaver/internal/wavefront"
)

const (
	MeritSpotRMS         = "spot_rms"
	MeritSpotRMST        = "spot_rms_t"
	MeritSpotRMSS        = "spot_rms_s"
	MeritSpotRMSWorst    = "spot_rms_worst"
	MeritSpotWeightedRMS = "spot_rms_weighted"
	MeritSpotEERadius    = "spot_ee_radius"
	// MeritSoftSpotRMS is the smooth, margin-aware spot RMS: rays are traced
	// through failures with soft survival weights, and the value adds a
	// progress-loss penalty in mm (equal-weight spot RMS +
	// progress_weight·(1−ρ̄)). The penalty is zero and the value reduces to
	// plain spot_rms when every ray passes; differences appear only smoothly
	// around failures.
	MeritSoftSpotRMS = dls.MeritSoftSpotRMS
	// MeritSpotFlatness penalises field curvature straight from the geometric
	// spot: the flux-weighted least-squares fit d(rho) = A*rho of the
	// image-plane displacement against the entrance-pupil coordinate gives the
	// field's equivalent longitudinal focus shift dz = trace(A)/2 * B (mm, the
	// same quantity the gate measures as field curvature, and the spot-side
	// counterpart of wavefront_defocus with wavefront_reference: image_plane).
	// The term's value is that shift minus the field-weighted mean over the
	// config's fields at the term's wavelength, so a common defocus (the part
	// back_focus_solve owns) cancels and only the field-to-field spread is
	// pushed. A config without declared fields has no curvature to measure and
	// the term reads 0.
	MeritSpotFlatness = "spot_flatness"
	// MeritSpotAstigmatism is the traceless symmetric part of the same fit:
	// the deviation of the two astigmatic line foci from the mean focus (mm),
	// i.e. half their separation. It replaces wavefront_astigmatism at the
	// cost of the spot grid already traced for the spot kinds instead of a
	// wavefront trace.
	MeritSpotAstigmatism     = "spot_astigmatism"
	MeritDistortionPct       = "distortion_pct"
	MeritLateralColor        = "lateral_color"
	MeritLongitudinalColor   = "longitudinal_color"
	MeritAxialColor          = "axial_color"
	MeritSecondarySpectrum   = "secondary_spectrum"
	MeritPolychromaticSpot   = "polychromatic_spot_rms"
	MeritPolychromaticEE     = "polychromatic_ee_radius"
	MeritPolychromaticStrehl = "polychromatic_strehl"
	MeritPolychromaticMTFSag = "polychromatic_mtf_sag"
	MeritPolychromaticMTFTan = "polychromatic_mtf_tan"
	MeritGlassRole           = "glass_role"
	MeritSeidelSpherical     = "seidel_spherical"
	MeritSeidelComa          = "seidel_coma"
	MeritSeidelAstigmatism   = "seidel_astigmatism"
	MeritSeidelDistortion    = "seidel_distortion"
	MeritOPDRMS              = "opd_rms"

	// Wavefront paraboloid fit kinds.
	MeritWavefrontDefocus     = "wavefront_defocus"
	MeritWavefrontAstigmatism = "wavefront_astigmatism"
	MeritWavefrontTilt        = "wavefront_tilt"
	MeritWavefrontRMSResidual = "wavefront_rms_residual"
	MeritWavefrontSphereRMS   = "wavefront_sphere_rms"
	MeritWavefrontSpherePV    = "wavefront_sphere_pv"
	MeritWavefrontX2          = "wavefront_x2"
	MeritWavefrontY2          = "wavefront_y2"
	MeritWavefrontXY          = "wavefront_xy"
	MeritWavefrontX           = "wavefront_x"
	MeritWavefrontY           = "wavefront_y"
	MeritWavefrontConstant    = "wavefront_constant"

	// field_alive penalises a field whose pupil grid has too few valid rays.
	MeritFieldAlive = "field_alive"

	// pupil_fill penalises a field's surviving-pupil fraction without bound:
	// the value (1-ratio)/ratio grows without limit as the fraction of valid
	// grid rays shrinks, so partial clipping cannot be traded against a smaller
	// aberration residual (the bounded field_alive deficit and the
	// zero-rays-only degenerate penalty cannot express that trade).
	MeritPupilFill = "pupil_fill"

	// Virtual entrance pupil merit kinds.
	MeritPupilPosition = "pupil_position"
	MeritPupilDiameter = "pupil_diameter"
	MeritVignetting    = "vignetting"
	MeritClearAperture = "clear_aperture"
	MeritEdgeThickness = "edge_thickness"

	// beam_clearance penalises the beam leaving a surface's clear aperture.
	// The value is the clearance radius - beam extent (mm), clamped at target
	// so the generic squared residual is a one-sided hinge
	// max(0, target - clearance)^2. It is the merit-side twin of the
	// beam_clearance constraint: DLS sees the constraint, while escape/PSO —
	// which rank on the merit — need the same slope in the merit itself.
	MeritBeamClearance = "beam_clearance"

	// System-level EFL merit kind (replaces the constraint-based focal_length).
	MeritFocalLength = "focal_length"

	// Geometric MTF merit kinds (Phase 1: direct complex sum).
	// These evaluate the sagittal/tangential MTF at a specified spatial frequency.
	// The residual is hinge-style: max(0, target - MTF), so only under-performance is penalized.
	MeritGeometricMTFSag = "geometric_mtf_sag"
	MeritGeometricMTFTan = "geometric_mtf_tan"

	// Second-cumulant geometric MTF surrogate (Phase 1b). Smooth, monotone
	// approximation of the geometric MTF from the flux-weighted directional
	// variance of the image-plane ray intercepts; target keeps its MTF meaning
	// (0..1) but the residual is evaluated in log-MTF space so it does not
	// saturate at large aberration. residualTarget() returns 1 for these kinds.
	MeritCumulantMTFSag = "cumulant_mtf_sag"
	MeritCumulantMTFTan = "cumulant_mtf_tan"

	// Diffraction MTF merit kinds: the gate's own measurement — the vector
	// Huygens integral on the delivered image plane followed by the FFT/MTF
	// the `psf` / `focus mtf` commands report — evaluated inside the merit at
	// the term's `frequency`. Hinge-style like the geometric kinds: only
	// under-performance against `target` is penalised.
	MeritDiffractionMTFSag = "diffraction_mtf_sag"
	MeritDiffractionMTFTan = "diffraction_mtf_tan"
)

// isDiffractionKind reports whether a merit kind is a diffraction-MTF term
// (one psf trace + Huygens integration + FFT per field/wavelength/frequency).
func isDiffractionKind(kind string) bool {
	return kind == MeritDiffractionMTFSag || kind == MeritDiffractionMTFTan
}

// evaluateKindTerm evaluates a non-spot merit term for the given config,
// returning 0 for unknown kinds. The per-evaluation grid cache is shared with
// the grid merit kinds so opd_rms and the spot kinds reuse one pupil trace per
// (field, wavelength); a nil cache disables caching. p carries the per-call
// virtual-entrance-pupil values (see applyVariables).
func (o *Optimizer) evaluateKindTerm(cfg *config, term *meritTerm, surfaces []types.Surface, gc *glass.Catalog, cache *evalGridCache, p appliedPupil) float64 {
	// The non-grid kinds read term.fieldAngle directly, but a field declared by
	// image_height has no declared angle: the optimizer freezes one from the
	// starting geometry. Resolve it here, so distortion_pct, lateral_color and
	// the Seidel kinds measure the same off-axis field the grid kinds trace
	// instead of silently evaluating the on-axis field (angle 0).
	if term.useImageHeight {
		resolved := *term
		resolved.fieldAngle = o.termFieldAngle(cfg, term, surfaces, gc)
		term = &resolved
	}
	switch term.kind {
	case MeritOPDRMS:
		points := o.gridForTerm(cache, gc, surfaces, cfg, term, p)
		if len(points) == 0 {
			return o.opdDegenerate
		}
		val := ComputeOPDRMS(points)
		if val >= 1e6 {
			return o.opdDegenerate
		}
		return val
	case MeritFieldAlive:
		return o.evaluateFieldAliveTerm(cfg, term, surfaces, gc, cache, p)
	case MeritPupilFill:
		return o.evaluatePupilFillTerm(cfg, term, surfaces, gc, cache, p)
	case MeritGeometricMTFSag:
		points := o.gridForTerm(cache, gc, surfaces, cfg, term, p)
		if len(points) == 0 {
			return 0
		}
		sag, _ := dls.ComputeGeometricMTF(points, term.frequency)
		// Clamp metric to target so (val-target)^2 = max(0, target-MTF)^2:
		// a one-sided floor that only penalises under-performance.
		if sag >= term.target {
			return term.target
		}
		return sag
	case MeritGeometricMTFTan:
		points := o.gridForTerm(cache, gc, surfaces, cfg, term, p)
		if len(points) == 0 {
			return 0
		}
		_, tan := dls.ComputeGeometricMTF(points, term.frequency)
		if tan >= term.target {
			return term.target
		}
		return tan
	case MeritCumulantMTFSag, MeritCumulantMTFTan:
		return o.evaluateCumulantMTFTerm(cfg, term, surfaces, gc, cache, p)
	case MeritSoftSpotRMS:
		return o.evaluateSoftSpotRMSTerm(cfg, term, surfaces, gc, cache, p)
	case MeritDiffractionMTFSag, MeritDiffractionMTFTan:
		sag, tan := o.diffractionMTFValues(cfg, term, surfaces, gc, cache, p)
		val := sag
		if term.kind == MeritDiffractionMTFTan {
			val = tan
		}
		// Same hinge as the geometric kinds: clamping at the target makes
		// (val-target)^2 = max(0, target-MTF)^2, so a design already at the
		// gate is never pushed to buy MTF it does not need. An unevaluable
		// term yields 0, i.e. the full target deficit.
		if val >= term.target {
			return term.target
		}
		return val
	case dls.MeritWavefrontShiftSag:
		points := o.gridForTerm(cache, gc, surfaces, cfg, term, p)
		if len(points) == 0 {
			return 0
		}
		scale := o.wavefrontShearScale(cfg, surfaces, gc, term.wavelength)
		return dls.ComputeWavefrontShift(points, term.frequency, term.wavelength, scale, "sag")
	case dls.MeritWavefrontShiftTan:
		points := o.gridForTerm(cache, gc, surfaces, cfg, term, p)
		if len(points) == 0 {
			return 0
		}
		scale := o.wavefrontShearScale(cfg, surfaces, gc, term.wavelength)
		return dls.ComputeWavefrontShift(points, term.frequency, term.wavelength, scale, "tan")
	case dls.MeritWavefrontPairPhase:
		points := o.gridForTerm(cache, gc, surfaces, cfg, term, p)
		if len(points) == 0 {
			return 0
		}
		apR := dls.ApertureRadiusForGrid(surfaces, cfg.stopSurface, term.wavelength, gc, o.gridMargin, p.dia, o.evalTraceOptionsFor(cache, cfg, surfaces))
		return dls.ComputeWavefrontPairPhase(points, apR, term.wavelength)
	case MeritPolychromaticStrehl, MeritPolychromaticMTFSag, MeritPolychromaticMTFTan:
		return o.evaluateWhiteDiffraction(cfg, term, surfaces, gc, cache, p)
	case MeritBeamClearance:
		return o.evaluateBeamClearanceTerm(cfg, term, surfaces, gc, p, o.evalTraceOptionsFor(cache, cfg, surfaces))
	default:
		if isGridKind(term.kind) {
			return o.evaluateGridKind(cfg, term, surfaces, gc, cache, p)
		}
		if isWavefrontKind(term.kind) {
			return o.evaluateWavefrontTerm(cfg, term, surfaces, gc, cache, p)
		}
		// glass_role reads the per-iteration frozen role targets (computed in
		// UpdatePupils) when available so the DLS base-point and Jacobian
		// residuals share one role assignment; a nil frozen map falls back to
		// a fresh classification of the current surfaces.
		return evaluateKindValue(term.kind, term, surfaces, gc, o.roleTargets[cfg.id], cfg, o.evalTraceOptionsFor(cache, cfg, surfaces))
	}
}

// isWavefrontKind reports whether the merit kind is evaluated via a wavefront
// fit on the reference surface (paraboloid coefficients, or the reference-sphere
// residual RMS/PV that drives the psf Strehl).
func isWavefrontKind(kind string) bool {
	switch kind {
	case MeritWavefrontDefocus, MeritWavefrontAstigmatism, MeritWavefrontTilt,
		MeritWavefrontRMSResidual, MeritWavefrontSphereRMS, MeritWavefrontSpherePV,
		MeritWavefrontX2, MeritWavefrontY2, MeritWavefrontXY, MeritWavefrontX,
		MeritWavefrontY, MeritWavefrontConstant:
		return true
	}
	return false
}

// evaluateWavefrontTerm fits the wavefront on the reference surface for the
// term's (field, wavelength) and returns the requested quantity: one paraboloid
// coefficient (wavefront_defocus/astigmatism/tilt/rms_residual/x2/y2/xy/x/y/
// constant), or the reference-sphere residual RMS/PV
// (wavefront_sphere_rms/pv — piston+tilt+defocus removed, astigmatism
// retained, the exact quantity psf reports as rms_opd and the direct Strehl
// determinant). The entrance-pupil grid is centred on the per-call virtual
// pupil position when active (it follows the axial_position variable exactly,
// so the derivative is consistent) or the config's frozen per-iteration pupil
// (dls.pupilZ) so the DLS base point and its Jacobian perturbations share one
// pupil otherwise. A degenerate fit (no grid, too few valid rays) returns the
// bounded degenerate penalty so the solver is pushed away rather than misled.
func (o *Optimizer) evaluateWavefrontTerm(cfg *config, term *meritTerm, surfaces []types.Surface, gc *glass.Catalog, cache *evalGridCache, p appliedPupil) float64 {
	refSurface := wavefrontRefSurface(cfg, surfaces)
	angle := o.termFieldAngle(cfg, term, surfaces, gc)
	fd := meritFieldDef(cfg, term, angle)
	sys := types.System{Surfaces: surfaces, StopSurface: cfg.stopSurface, TraceOptions: o.evalTraceOptionsFor(cache, cfg, surfaces)}

	// Pupil Z for the term's own field: the per-call entrance-pupil position
	// when active, else the frozen per-field entrance pupil. Stop-free
	// (dynamic-pupil) systems keep a PER-FIELD entrance pupil, so the
	// config-level pupilZ (field 0's aperture) is wrong for off-axis terms: a
	// grid frozen at field 0's pupil plane misses the term field's beam and
	// the sphere fit inflates the OPD with mis-centred crescent sampling
	// (observed 40x on a 23deg corner). Mirror evaluateGridKind's per-field
	// lookup, falling back to the config-level pupilZ when the field has no
	// entry (static stop path) or the angle is not an exact map key.
	frozenZ := o.gridCentring(cfg, p, angle)

	// lookup returns the cached wavefront entry for the given pupil mode,
	// computing and caching it on miss. The frozen→dynamic fallback is
	// handled by the caller: a frozen failure is cached so the same frozen
	// key is not retried within the same eval.
	lookup := func(frozen bool, frozenPupilZ *float64) wavefront.Entry {
		opts := o.wavefrontOptions(cfg, p)
		if cache == nil {
			// No cache: compute directly.
			entry, _ := wavefront.AnalyzeField(sys, gc, fd, refSurface, o.numRays, term.wavelength, o.gridMargin, frozenPupilZ, cfg.pupilModel, cfg.rayDefinition, opts)
			return entry
		}
		fz := 0.0
		if frozenPupilZ != nil {
			fz = *frozenPupilZ
		}
		key := wfKey{
			configID:   cfg.id,
			angle:      angle,
			wavelength: term.wavelength,
			refSurface: refSurface,
			frozen:     frozen,
			frozenZ:    fz,
		}
		if e, ok := cache.wavefront[key]; ok {
			return *e
		}
		entry, _ := wavefront.AnalyzeField(sys, gc, fd, refSurface, o.numRays, term.wavelength, o.gridMargin, frozenPupilZ, cfg.pupilModel, cfg.rayDefinition, opts)
		cache.wavefront[key] = &entry
		return entry
	}

	// Try frozen pupil first, fall back to dynamic pupil on failure.
	entry := lookup(true, &frozenZ)
	if entry.Failed {
		entry = lookup(false, nil)
		if entry.Failed {
			// A wavefront fit that fails even with the dynamic pupil (e.g. a
			// strongly off-axis field whose beam is fully clipped) returns the
			// bounded degenerate penalty instead of the legacy 1e6 sentinel,
			// so the DLS line search is not stalled by a weight·1e12 merit
			// contribution.
			return o.wavefrontDegenerate
		}
	}

	// Derive the term value from the cached entry.
	switch term.kind {
	case MeritWavefrontSphereRMS:
		return entry.Statistics.RMS
	case MeritWavefrontSpherePV:
		return entry.Statistics.PV
	case MeritWavefrontDefocus:
		// With the image plane as the OPD reference the defocus coefficient is
		// the field's image-plane focus error (field curvature plus the system
		// defocus); report it as the equivalent longitudinal focus shift in mm
		// so it is weightable like the chromatic focus terms. With the default
		// best-focus reference the coefficient is the zonal focus spread inside
		// the field, in mm/mm².
		if entry.DefocusMM != 0 {
			return entry.DefocusMM
		}
		return entry.Paraboloid.Defocus
	default:
		return wavefrontCoeff(term.kind, entry.Paraboloid)
	}
}

// defaultDiffractionPolarizations is the diffraction-MTF default polarization:
// RCP+LCP, the same incoherent average `focus mtf --polarization RCP+LCP`
// reports. On an all-refractive system the two circular states give identical
// intensity maps, so optimization.diffraction_mtf.polarizations: [RCP] halves
// the cost without changing the value — but only after that equivalence has
// been checked for the system at hand.
var defaultDiffractionPolarizations = []string{string(types.PolRCPLCP)}

// diffractionSettings is the resolved sampling of the diffraction MTF merit
// kinds (optimization.diffraction_mtf; zero values mean built-in defaults).
type diffractionSettings struct {
	numRays       int
	gridSize      int
	maxGrid       int
	polarizations []string
}

// diffractionSampling resolves the configured sampling for the current run.
//
// num_rays is the target number of EFFECTIVE (surviving) wavefront samples, not
// the nominal grid size: computeDiffractionMTF compensates for the field's
// vignetting ellipse so every field is sampled alike (see
// vignettedNumRays). 400 rather than the gate's 1600: the merit needs the same
// kind of pupil sampling, not the same photon budget. Measured on a
// diffraction-limited triplet at 10 c/mm (gate = 1600 rays), the sagittal /
// tangential read was
//
//	64 → 0.693/0.685    200 → 0.772/0.776    400 → 0.902/0.904
//	128 → 0.703/0.703   256 → 0.838/0.840   1600 → 0.907/0.907
//
// so 128 rays - the previous default - reads ~0.20 BELOW the gate near the
// hinge: the hinge at target 0.50 would have been satisfied at a true MTF of
// ~0.30. 400 is within 0.005-0.02 of the 1600-ray value, which is the accuracy
// the gate tolerance needs; 300 still reads 0.04-0.06 low.
func (o *Optimizer) diffractionSampling() diffractionSettings {
	out := diffractionSettings{
		numRays:       400,
		gridSize:      64, // psf's own default
		maxGrid:       psf.DefaultDiffractionMaxGrid,
		polarizations: defaultDiffractionPolarizations,
	}
	s := o.diffractionCfg
	if s == nil {
		return out
	}
	if s.NumRays > 0 {
		out.numRays = s.NumRays
	}
	if s.GridSize > 0 {
		out.gridSize = s.GridSize
	}
	if s.MaxGrid != 0 {
		out.maxGrid = s.MaxGrid
	}
	if len(s.Polarizations) > 0 {
		out.polarizations = s.Polarizations
	}
	return out
}

// meritFieldDef builds the FieldDef a wavefront / diffraction trace uses for a
// merit term: the term's resolved angle, the field's declared vignetting and
// the field's image-plane direction. Without the vignetting a heavily
// vignetted off-axis corner samples the full pupil and the analysis collapses;
// a term without a field index (or an index outside the field list) keeps the
// legacy full-pupil, +Y behaviour.
func meritFieldDef(cfg *config, term *meritTerm, angle float64) types.FieldDef {
	fd := types.FieldDef{Angle: angle, Direction: []float64{0, 1}}
	if term.fieldIndex >= 0 && cfg != nil && term.fieldIndex < len(cfg.fields) {
		f := &cfg.fields[term.fieldIndex]
		fd.Vignetting = f.Vignetting
		if dx, dy, ok := fieldDir(f.Direction); ok {
			fd.Direction = []float64{dx, dy}
		}
	}
	return fd
}

// wavefrontRefSurface resolves the surface the wavefront / diffraction traces
// sample: the config's reference surface when it lies before the image plane,
// else the last optical surface (a chief reference surface set to the
// conventional image plane is not a valid sampling surface) — the same rule
// the standalone `wavefront` and `psf` commands apply.
func wavefrontRefSurface(cfg *config, surfaces []types.Surface) int {
	refSurface := 0
	if cfg != nil {
		refSurface = cfg.refSurface
	}
	if refSurface <= 0 || refSurface >= surfaces[len(surfaces)-1].ID {
		return psf.DefaultReferenceSurface(surfaces)
	}
	return refSurface
}

// diffractionMTFValues returns the sagittal/tangential diffraction MTF of the
// term's (field, wavelength) at the term's frequency. Both axes come from one
// evaluation, so a sag+tan term pair on the same field shares one pupil trace
// and one Huygens integration through the per-evaluation cache.
func (o *Optimizer) diffractionMTFValues(cfg *config, term *meritTerm, surfaces []types.Surface, gc *glass.Catalog, cache *evalGridCache, p appliedPupil) (float64, float64) {
	opts := o.evalTraceOptionsFor(cache, cfg, surfaces)
	if cache == nil {
		return o.computeDiffractionMTF(cfg, term, surfaces, gc, p, opts)
	}
	key := diffractionMTFKey{
		gridKey: gridKey{
			configID:   cfg.id,
			fieldIndex: term.fieldIndex,
			fieldAngle: o.termFieldAngle(cfg, term, surfaces, gc),
			wavelength: term.wavelength,
		},
		frequency: term.frequency,
	}
	if v, ok := cache.diffraction[key]; ok {
		return v.sag, v.tan
	}
	sag, tan := o.computeDiffractionMTF(cfg, term, surfaces, gc, p, opts)
	cache.diffraction[key] = diffractionMTFValue{sag: sag, tan: tan}
	return sag, tan
}

// maxVignettedNumRaysFactor bounds the vignetting compensation of
// vignettedNumRays. A near-dead ellipse (area 1e-3) would otherwise ask for a
// million launch rays to reach the target sample count; past a few times the
// target the extra rays buy nothing anyway (the pupil_fill term is what drives
// a clipped field back to health), so the compensation saturates here.
const maxVignettedNumRaysFactor = 4

// vignettedNumRays returns the nominal entrance-pupil ray count to launch for a
// field whose vignetting ellipse keeps the fraction area of the nominal pupil,
// so that roughly `target` samples survive the clip.
//
// Both pupil-grid builders (psf.FrozenPupilGrid and psf.ComputeFieldGrid) clip
// the full nominal grid against the ellipse rather than re-laying the grid into
// it, so without this a vignetted field is sampled in proportion to its area —
// measured on a 6-element at num_rays 400: 400 valid at the full field against
// 360 at 80% area. The MTF error from an under-sampled pupil is large near the
// hinge (see diffractionSampling), so the sample count - not the grid size - is
// what the prescribed vignetting must not silently eat.
func vignettedNumRays(target int, vig *types.VignettingDef) int {
	if target <= 0 || vig == nil || vig.IsZero() {
		return target
	}
	area := (1 - vig.CompressionX) * (1 - vig.CompressionY)
	if area <= 0 {
		return target
	}
	if area >= 1 {
		return target
	}
	n := int(math.Ceil(float64(target) / area))
	if max := target * maxVignettedNumRaysFactor; n > max {
		return max
	}
	return n
}

// computeDiffractionMTF traces and evaluates one term's field. The frozen
// pupil (per-iteration, so the DLS base point and its Jacobian perturbations
// share one entrance pupil, exactly like the wavefront terms) is tried first,
// the dynamic pupil second. A failure returns 0 for both axes: under the
// hinge that is the full target deficit, so the solver is pushed toward a
// state where a PSF can be formed at all instead of being fed a fabricated
// number.
func (o *Optimizer) computeDiffractionMTF(cfg *config, term *meritTerm, surfaces []types.Surface, gc *glass.Catalog, p appliedPupil, traceOpts types.TraceOptions) (float64, float64) {
	sampling := o.diffractionSampling()
	angle := o.termFieldAngle(cfg, term, surfaces, gc)
	fd := meritFieldDef(cfg, term, angle)
	sys := types.System{Surfaces: surfaces, StopSurface: cfg.stopSurface, TraceOptions: traceOpts}
	frozenZ := o.gridCentring(cfg, p, angle)
	opts := psf.DiffractionMTFOptions{
		Wavelength:       term.wavelength,
		Frequency:        term.frequency,
		ReferenceSurface: wavefrontRefSurface(cfg, surfaces),
		NumRays:          vignettedNumRays(sampling.numRays, fd.Vignetting),
		GridSize:         sampling.gridSize,
		MaxGrid:          sampling.maxGrid,
		Polarizations:    sampling.polarizations,
		ApertureMargin:   o.gridMargin,
		EPDOverride:      p.dia,
		Pupil:            cfg.pupilModel,
		RayDefinition:    cfg.rayDefinition,
		Workers:          o.gridWorkers(),
	}
	res, err := psf.ComputeDiffractionMTF(sys, gc, fd, &frozenZ, opts)
	if err != nil {
		res, err = psf.ComputeDiffractionMTF(sys, gc, fd, nil, opts)
	}
	if err != nil {
		return 0, 0
	}
	return res.Sagittal, res.Tangential
}

// evaluateWhiteDiffraction evaluates the polychromatic Strehl / MTF kinds from
// one white PSF. The Strehl is the result's own peak ratio; the MTF is derived
// from the cached white grid at the term's frequency (a sagittal/tangential
// pair shares the same PSF). A failed PSF yields 0, the worst value for both
// metrics (full Strehl/MTF deficit).
func (o *Optimizer) evaluateWhiteDiffraction(cfg *config, term *meritTerm, surfaces []types.Surface, gc *glass.Catalog, cache *evalGridCache, p appliedPupil) float64 {
	res := o.whitePSFResult(cfg, term, surfaces, gc, cache, p)
	if res == nil || res.Grid == nil {
		return 0
	}
	if term.kind == MeritPolychromaticStrehl {
		return res.Strehl
	}
	mtfCfg := &types.PSFMTFConfig{Frequencies: []float64{term.frequency}}
	mtf := psf.ComputeMTF(res.Grid.Intensity, res.Grid.Spec, mtfCfg)
	if mtf == nil {
		return 0
	}
	axis := mtf.Sagittal
	if term.kind == MeritPolychromaticMTFTan {
		axis = mtf.Tangential
	}
	if len(axis.Evaluated) == 0 {
		return 0
	}
	val := axis.Evaluated[0].MTF
	// Hinge at the target, matching the monochromatic diffraction-MTF kinds:
	// only under-performance is penalised.
	if val >= term.target {
		return term.target
	}
	return val
}

// whitePSFResult computes (or fetches) the polychromatic PSF of a term's field
// over its resolved wavelength set. The cache is per evaluation and keyed by
// (config, field, angle, reference surface, set), so the Strehl and one or more
// MTF frequencies share one Huygens integral.
func (o *Optimizer) whitePSFResult(cfg *config, term *meritTerm, surfaces []types.Surface, gc *glass.Catalog, cache *evalGridCache, p appliedPupil) *psf.Result {
	angle := o.termFieldAngle(cfg, term, surfaces, gc)
	samples := term.wavelengths
	if len(samples) == 0 {
		samples = []types.WavelengthSample{{
			Value: effectiveReferenceWavelength(cfg.referenceWavelength), Weight: 1,
		}}
	}
	refSurf := wavefrontRefSurface(cfg, surfaces)
	key := whitePSFKey{
		configID:   cfg.id,
		fieldIndex: term.fieldIndex,
		angle:      angle,
		refSurface: refSurf,
		setKey:     whiteSetKey(samples),
	}
	if cache != nil {
		if res, ok := cache.whitePSF[key]; ok {
			return res
		}
	}
	vals := make([]float64, len(samples))
	weights := make([]float64, len(samples))
	for i, s := range samples {
		vals[i] = s.Value
		weights[i] = s.Weight
	}
	sampling := o.diffractionSampling()
	fd := meritFieldDef(cfg, term, angle)
	numRays := sampling.numRays
	if fd.Vignetting != nil {
		numRays = vignettedNumRays(numRays, fd.Vignetting)
	}
	pupilModel := cfg.pupilModel
	// Match the frozen entrance pupil the grid terms use: the PSF's dynamic
	// pupil would otherwise sample a different bundle. ApertureRadiusForGrid
	// applies the same grid margin the grid launch uses, so the white PSF
	// sees the same pupil centre and oversampling.
	pupilZ := o.gridCentring(cfg, p, angle)
	radius := dls.ApertureRadiusForGrid(surfaces, cfg.stopSurface,
		effectiveReferenceWavelength(cfg.referenceWavelength), gc, o.gridMargin, p.dia, o.evalTraceOptionsFor(cache, cfg, surfaces))
	if radius > 0 {
		pm := types.ResolvedPupil{}
		if cfg.pupilModel != nil {
			pm = *cfg.pupilModel
		}
		pm.Mode = types.PupilModeEntrancePupilPosition
		pm.AxialPosition = pupilZ
		pm.Diameter = 2 * radius
		pupilModel = &pm
	}
	opts := psf.Options{
		ReferenceSurface:  refSurf,
		NumRays:           numRays,
		GridSize:          sampling.gridSize,
		MaxGrid:           sampling.maxGrid,
		Polarizations:     sampling.polarizations,
		WavelengthWeights: weights,
		Pupil:             pupilModel,
		RayDefinition:     cfg.rayDefinition,
		Workers:           o.gridWorkers(),
		IntensityOnly:     true,
	}
	sys := types.System{Surfaces: surfaces, StopSurface: cfg.stopSurface, TraceOptions: o.evalTraceOptionsFor(cache, cfg, surfaces)}
	res, err := psf.Compute(sys, gc, []types.FieldDef{fd}, vals, opts)
	if err != nil || len(res) == 0 {
		if cache != nil {
			cache.whitePSF[key] = nil
		}
		return nil
	}
	out := &res[0]
	if cache != nil {
		cache.whitePSF[key] = out
	}
	return out
}

// whiteSetKey renders a wavelength set into a stable cache key. The values are
// printed at full precision so two sets with a different weight order do not
// collide.
func whiteSetKey(samples []types.WavelengthSample) string {
	var s string
	for _, w := range samples {
		s += fmt.Sprintf("%.12g:%.9g;", w.Value, w.Weight)
	}
	return s
}

// wavefrontOptions builds the per-analysis wavefront options: the applied
// virtual-entrance-pupil diameter (so the frozen grid samples the prescribed
// pupil instead of the paraxial/fixed-aperture radius) and the configured OPD
// reference (the per-field best focus, or the delivered image plane when
// optimization.wavefront_reference selects it).
func (o *Optimizer) wavefrontOptions(cfg *config, p appliedPupil) wavefront.FieldOptions {
	return wavefront.FieldOptions{
		EPDOverride:    p.dia,
		PlaneReference: cfg != nil && cfg.wavefrontPlaneRef,
	}
}

// wavefrontCoeff returns the paraboloid coefficient a wavefront merit kind
// reads from a fitted paraboloid.
func wavefrontCoeff(kind string, pab wavefront.Paraboloid) float64 {
	switch kind {
	case MeritWavefrontDefocus:
		return pab.Defocus
	case MeritWavefrontAstigmatism:
		return pab.Astigmatism
	case MeritWavefrontTilt:
		return pab.Tilt
	case MeritWavefrontRMSResidual:
		return pab.RMSResidual
	case MeritWavefrontX2:
		return pab.X2
	case MeritWavefrontY2:
		return pab.Y2
	case MeritWavefrontXY:
		return pab.XY
	case MeritWavefrontX:
		return pab.X
	case MeritWavefrontY:
		return pab.Y
	case MeritWavefrontConstant:
		return pab.Constant
	}
	return 0
}

func meritTraceOptions(opts []types.TraceOptions) types.TraceOptions {
	if len(opts) > 0 {
		return opts[0]
	}
	return types.TraceOptions{}
}

func evaluateKindValue(kind string, term *meritTerm, surfaces []types.Surface, gc *glass.Catalog, frozen map[int]paraxial.ElementRole, cfg *config, traceOpts ...types.TraceOptions) float64 {
	opts := meritTraceOptions(traceOpts)
	if gc == nil {
		gc = glass.NewCatalog()
	}
	switch kind {
	case MeritDistortionPct:
		return evaluateDistortionPct(term.fieldAngle, term.wavelength, surfaces, gc, resolvedPupilZ(cfg), opts)
	case MeritLateralColor:
		return evaluateLateralColor(term.fieldAngle, term.wavelength, term.comparisonWavelength, surfaces, gc, resolvedPupilZ(cfg), opts)
	case MeritLongitudinalColor:
		return evaluateLongitudinalColor(term.wavelength, term.comparisonWavelength, surfaces, gc)
	case MeritAxialColor:
		return evaluateAxialColor(term.wavelength, term.comparisonWavelength, surfaces, gc)
	case MeritSecondarySpectrum:
		return evaluateSecondarySpectrum(term.wavelength, term.comparisonWavelength, term.wavelengths, surfaces, gc)
	case MeritGlassRole:
		if len(term.surfaceSet) == 0 {
			return 0
		}
		return glassRoleForSurface(surfaces, gc, term.surfaceSet[0], frozen)
	case MeritSeidelSpherical:
		return evaluateSeidel(term.fieldAngle, term.wavelength, surfaces, gc).Spherical
	case MeritSeidelComa:
		return evaluateSeidel(term.fieldAngle, term.wavelength, surfaces, gc).Coma
	case MeritSeidelAstigmatism:
		return evaluateSeidel(term.fieldAngle, term.wavelength, surfaces, gc).Astigmatism
	case MeritSeidelDistortion:
		return evaluateSeidel(term.fieldAngle, term.wavelength, surfaces, gc).Distortion
	case MeritPupilPosition:
		return evaluatePupilPosition(term.fieldAngle, term.wavelength, surfaces, gc, term.surfaceSet, cfg.stopSurface, cfg.rayDefinition, opts)
	case MeritPupilDiameter:
		return evaluatePupilDiameter(term.fieldAngle, term.wavelength, surfaces, gc, cfg.stopSurface, cfg.rayDefinition, opts)
	case MeritVignetting:
		return evaluateVignetting(term.fieldAngle, term.wavelength, surfaces, gc, term.surfaceSet, cfg.stopSurface, cfg.rayDefinition, opts)
	case MeritClearAperture:
		return evaluateClearAperture(term.fieldAngle, term.wavelength, surfaces, gc, term.surfaceSet, cfg.stopSurface, cfg.rayDefinition, opts)
	case MeritEdgeThickness:
		return evaluateEdgeThickness(term.fieldAngle, term.wavelength, surfaces, gc, term.surfaceSet)
	case MeritFocalLength:
		wl := term.wavelength
		if wl <= 0 && cfg != nil {
			wl = effectiveReferenceWavelength(cfg.referenceWavelength)
		}
		return evaluateFocalLength(wl, surfaces, gc)
	default:
		return 0
	}
}

// resolvedPupilZ exposes the config's entrance-pupil Z to callers that must
// launch a ray through the pupil centre (distortion, lateral_color). It
// returns nil when no pupil has been resolved — no chief section / reference
// surface, or the chief pass did not yield one — so the caller keeps the
// historical axis launch instead of inventing a pupil. Presence is carried by
// the pointer, never by the value: Z=0 mm is a valid entrance pupil
// and must be honoured.
func resolvedPupilZ(cfg *config) *float64 {
	if cfg == nil || !cfg.pupilResolved {
		return nil
	}
	z := cfg.pupilZ
	return &z
}

// fieldAliveThreshold resolves the field_alive aliveness threshold: the term's
// target when set, else the default 0.3 (30% of the grid must survive). Both
// the traced and the untraceable-grid paths use it so a field whose grid
// cannot be traced is penalised exactly like a fully dead traced field (it
// previously used a laxer 0.1 default and was rewarded for failing).
func fieldAliveThreshold(target float64) float64 {
	if target > 0 {
		return target
	}
	return 0.3
}

// residualTarget returns the target the merit residual (value−target)² uses.
// For field_alive the term's `target` is the aliveness *threshold* (documented
// in docs/merit-and-constraints.md: "default threshold is 0.3; override with
// target on the merit term"), not a value to drive toward: the residual must be
// the plain deficit,
// so a nonzero target must not be subtracted or the term would reward a field
// that is closer to dead (a target of 0.9 would minimise at ratio 0). All other
// kinds use their target directly.
func (t *meritTerm) residualTarget() float64 {
	if t.kind == MeritFieldAlive {
		return 0
	}
	// the cumulant MTF kinds return 1 + the dimensionless log-space hinge
	// residual, so their residual is measured against 1 rather than the YAML
	// target (which stays the desired MTF and is converted inside the
	// evaluator).
	if t.kind == MeritCumulantMTFSag || t.kind == MeritCumulantMTFTan {
		return 1
	}
	// A white Strehl term drives toward a perfect image; target 0 would
	// reward a worse Strehl, so the default is 1. An explicit target overrides.
	if t.kind == MeritPolychromaticStrehl && t.target == 0 {
		return 1
	}
	return t.target
}

// survivingFraction returns the fraction of a traced pupil grid whose rays
// reached the image plane (OK). An empty grid — the trace could not be built at
// all — counts as fully dead (0), so every caller treats "no grid" and "no
// survivors" alike.
func survivingFraction(points []dls.IPoint) float64 {
	if len(points) == 0 {
		return 0
	}
	n := 0
	for _, q := range points {
		if q.OK {
			n++
		}
	}
	return float64(n) / float64(len(points))
}

// evaluateFieldAliveTerm traces the pupil grid for the term's field and returns
// the "aliveness deficit": max(0, threshold − nValid/totalRays). A fully dead
// field (nValid=0) returns threshold; a fully alive field returns 0. The
// threshold defaults to 0.3 (30% of the grid must survive) when target is 0.
func (o *Optimizer) evaluateFieldAliveTerm(cfg *config, term *meritTerm, surfaces []types.Surface, gc *glass.Catalog, cache *evalGridCache, p appliedPupil) float64 {
	points := o.prescribedGridForTerm(cache, gc, surfaces, cfg, term, p)
	threshold := fieldAliveThreshold(term.target)
	// A grid that could not be traced at all (no points) is fully dead, which
	// survivingFraction reports as 0 — the same deficit as a traced-but-empty
	// grid, and the previous explicit totalRays==0 branch.
	deficit := threshold - survivingFraction(points)
	if deficit <= 0 {
		return 0
	}
	return deficit
}

// pupilFillCap bounds the pupil_fill merit value for a grid that is empty or
// effectively dead (surviving fraction below 1e-3), so the squared residual
// stays finite for the DLS line search while still dwarfing any live-field
// aberration term.
const pupilFillCap = 999.0

// evaluatePupilFillTerm returns the unbounded pupil-fill deficit
// (1−ratio)/ratio for the term's field, where ratio is the fraction of the
// pupil-grid rays that survived (OK). It is 0 when every ray survives and grows
// without bound as the surviving fraction shrinks: 0.5 → 1, 0.1 → 9, 0.03 →
// ~32.3. Unlike field_alive — whose max(0, threshold−ratio) deficit is bounded
// by `threshold` — this cannot be traded against the (survivor-only) spot/OPD
// residuals, which shrink as the pupil is clipped. It reuses the same cached
// grid trace as the other grid kinds, so it costs no extra tracing.
func (o *Optimizer) evaluatePupilFillTerm(cfg *config, term *meritTerm, surfaces []types.Surface, gc *glass.Catalog, cache *evalGridCache, p appliedPupil) float64 {
	return pupilFillFromPoints(o.prescribedGridForTerm(cache, gc, surfaces, cfg, term, p))
}

// pupilFillFromPoints returns the pupil_fill value of a traced pupil grid: the
// fraction of OK points mapped through pupilFillValue. An empty grid (the trace
// could not be built at all) is treated as fully dead, i.e. survivingFraction 0
// maps to the cap.
func pupilFillFromPoints(points []dls.IPoint) float64 {
	return pupilFillValue(survivingFraction(points))
}

// pupilFillValue maps a surviving-ray fraction to the unbounded pupil_fill
// merit value: 0 when every ray survives, (1−ratio)/ratio otherwise, capped at
// pupilFillCap for an effectively dead pupil (ratio < 1e-3).
func pupilFillValue(ratio float64) float64 {
	if ratio >= 1 {
		return 0
	}
	if ratio < 1e-3 {
		return pupilFillCap
	}
	return (1 - ratio) / ratio
}

// evaluateBeamClearanceTerm returns the clearance at the term's surface,
// clamped at target so the generic squared residual is the one-sided hinge
// max(0, target - clearance)^2. target is the required clearance (0 = only
// actual clipping is penalised). A surface no traced ray reached reports
// dls.UnreachedClearance: a definite violation, not a vanishing term exactly
// where the design is broken.
//
// The measurement uses the extents machinery shared with the beam_clearance
// constraint and the end-of-solve clipping warning (aperture checks disabled,
// the field's prescribed pupil), but in its *relaxed* form: a ray that misses a
// surface is extended to that surface's vertex tangent plane and the surfaces
// beyond it are measured too. Sizing, the warning and the constraint keep the
// physical envelope; this term wants a slope where the physical trace has no
// beam. The merit kind resolves the pupil through the config's stop, which the
// constraint operand does not carry. The extents are accumulated over partial
// ray paths, so a point that already fails later in the system still
// contributes the surfaces it reached — the gradient this term provides in the
// infeasible region.
func (o *Optimizer) evaluateBeamClearanceTerm(cfg *config, term *meritTerm, surfaces []types.Surface, gc *glass.Catalog, p appliedPupil, traceOpts types.TraceOptions) float64 {
	if len(term.surfaceSet) == 0 {
		return term.target
	}
	wl := term.wavelength
	if wl <= 0 {
		wl = effectiveReferenceWavelength(cfg.referenceWavelength)
	}
	pupilZ := o.gridCentring(cfg, p, term.fieldAngle)
	extents := dls.TraceFieldGridExtentsRelaxedOptions(
		gc, surfaces, cfg.stopSurface, pupilZ, term.fieldAngle, []float64{0, 1},
		wl, o.gridMargin, o.numRays, o.gridRotation, o.gridWorkers(), p.dia,
		o.fieldVignetting(cfg, term), traceOpts,
	)
	clearance, reached := dls.BeamClearance(extents, surfaces, term.surfaceSet[0])
	if !reached {
		clearance = dls.UnreachedClearance
	}
	if clearance >= term.target {
		return term.target
	}
	return clearance
}

// evaluateDistortionPct returns the distortion percentage for the term's field.
func evaluateDistortionPct(fieldAngle, wavelength float64, surfaces []types.Surface, gc *glass.Catalog, pupilZ *float64, traceOpts ...types.TraceOptions) float64 {
	if wavelength == 0 {
		wavelength = types.DefaultWavelength
	}

	yChief := traceChiefImageHeight(surfaces, fieldAngle, wavelength, gc, pupilZ, traceOpts...)
	if yChief == 0 {
		return 0
	}

	sys := types.System{Surfaces: surfaces}
	pr := paraxial.Compute(sys, wavelength, gc, 0, nil)
	yParax := pr.FocalLength * math.Tan(raymath.DegToRad(fieldAngle))

	if math.Abs(yParax) < 1e-15 {
		return 0
	}
	return 100.0 * (yChief - yParax) / yParax
}

func evaluateLateralColor(fieldAngle, wl1, wl2 float64, surfaces []types.Surface, gc *glass.Catalog, pupilZ *float64, traceOpts ...types.TraceOptions) float64 {
	if wl1 == 0 {
		wl1 = types.DefaultWavelength
	}
	if wl2 == 0 {
		return 0
	}

	y1 := traceChiefImageHeight(surfaces, fieldAngle, wl1, gc, pupilZ, traceOpts...)
	y2 := traceChiefImageHeight(surfaces, fieldAngle, wl2, gc, pupilZ, traceOpts...)
	return y2 - y1
}

func evaluateLongitudinalColor(wl1, wl2 float64, surfaces []types.Surface, gc *glass.Catalog) float64 {
	if wl1 == 0 {
		wl1 = types.DefaultWavelength
	}
	if wl2 == 0 {
		return 0
	}

	sys := types.System{Surfaces: surfaces}
	pr1 := paraxial.Compute(sys, wl1, gc, 0, nil)
	pr2 := paraxial.Compute(sys, wl2, gc, 0, nil)
	return pr2.FocalLength - pr1.FocalLength
}

// evaluateAxialColor is the back-focal (second principal focus) difference
// between two wavelengths: the conventional axial colour, as opposed to
// longitudinal_color's EFL difference.
func evaluateAxialColor(wl1, wl2 float64, surfaces []types.Surface, gc *glass.Catalog) float64 {
	if wl1 == 0 {
		wl1 = types.DefaultWavelength
	}
	if wl2 == 0 {
		return 0
	}
	sys := types.System{Surfaces: surfaces}
	pr1 := paraxial.Compute(sys, wl1, gc, 0, nil)
	pr2 := paraxial.Compute(sys, wl2, gc, 0, nil)
	return pr2.SecondPrincipalFocus - pr1.SecondPrincipalFocus
}

// evaluateSecondarySpectrum measures the largest departure of a wavelength
// set's back focal distance from the straight line through the two correction
// wavelengths (wavelength and comparison_wavelength, conventionally F and C).
// That residual is the secondary spectrum left after achromatising the pair.
func evaluateSecondarySpectrum(wlF, wlC float64, set []types.WavelengthSample, surfaces []types.Surface, gc *glass.Catalog) float64 {
	if wlF <= 0 {
		wlF = types.DefaultWavelength
	}
	if wlC <= 0 || len(set) == 0 || math.Abs(wlC-wlF) < 1e-15 {
		return 0
	}
	sys := types.System{Surfaces: surfaces}
	bfl := func(wl float64) float64 {
		return paraxial.Compute(sys, wl, gc, 0, nil).SecondPrincipalFocus
	}
	fF, fC := bfl(wlF), bfl(wlC)
	if !finite(fF) || !finite(fC) {
		return 0
	}
	slope := (fC - fF) / (wlC - wlF)
	worst := 0.0
	for _, s := range set {
		if s.Value <= 0 {
			continue
		}
		line := fF + slope*(s.Value-wlF)
		if d := math.Abs(bfl(s.Value) - line); d > worst {
			worst = d
		}
	}
	return worst
}

func finite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// evaluateFocalLength returns the effective focal length of the system.
// Used as a merit term with a target value (e.g. 50.0) so the optimizer
// penalises (EFL − target)².  The sign is preserved so that a system with
// flipped EFL (negative focal length) receives a large penalty.
func evaluateFocalLength(wavelength float64, surfaces []types.Surface, gc *glass.Catalog) float64 {
	if wavelength <= 0 {
		wavelength = types.DefaultWavelength
	}
	sys := types.System{Surfaces: surfaces}
	pr := paraxial.Compute(sys, wavelength, gc, 0, nil)
	return pr.FocalLength
}

// glass_role tuning constants: the combined vd/nd residual maps an Abbe-number
// error and a refractive-index error into one value. glassRoleNDResidualScale
// converts an nd error (span ~0.6) into Abbe-number-like units (span ~60).
const glassRoleNDResidualScale = 60.0

// glassRoleForSurface returns the glass-role residual for the element
// containing the surface with the given ID: 0 when the surface is not part of
// a lens element (air gap, object, image plane). The residual is the combined
// signed magnitude of the vd and nd deviations from the role-derived targets,
// sign = sign(vd_actual − vd_target + K·(nd_actual − nd_target)), so
// residual² = (vd_actual − vd_target)² + K²·(nd_actual − nd_target)² — a valid
// least-squares term that keeps the Σresidual² == merit identity. The target
// comes from the frozen per-iteration role classification when provided,
// else from a fresh classification of the current surfaces.
func glassRoleForSurface(surfaces []types.Surface, gc *glass.Catalog, id int, frozen map[int]paraxial.ElementRole) float64 {
	var role paraxial.ElementRole
	ok := false
	if frozen != nil {
		role, ok = frozen[id]
	}
	if !ok {
		role, ok = paraxial.ElementRoleForSurface(surfaces, gc, id)
	}
	if !ok {
		return 0
	}
	vdActual := glassVDForSurface(surfaces, gc, id)
	ndActual := glassNDForSurface(surfaces, gc, id)
	dv := vdActual - role.VTarget
	dn := (ndActual - role.NDTarget) * glassRoleNDResidualScale
	mag := math.Sqrt(dv*dv + dn*dn)
	if mag == 0 || dv+dn >= 0 {
		return mag
	}
	return -mag
}

func evaluateSeidel(fieldAngle, wavelength float64, surfaces []types.Surface, gc *glass.Catalog) paraxial.SeidelCoefficients {
	return paraxial.ComputeSeidel(surfaces, fieldAngle, wavelength, gc)
}

// traceChiefImageHeight returns the image height of the field's chief ray at
// wavelength.
//
// pupilZ, when non-nil, is the config's entrance-pupil Z and the ray is
// launched through the pupil centre (the wavefront-plane launch the merit grid
// uses). It is a pointer, not a float, because 0 mm is a legitimate pupil
// position: a entrance pupil at Z=0 must still aim the chief ray
// through the pupil centre, and only the nil case (no pupil resolved) may fall
// back to the historical axis launch. Without the centre launch the ray starts
// on the optical axis at zStart, which for any non-zero field angle arrives at
// the lens at 100*tan(theta) — far outside every aperture — so the trace failed
// and the caller got 0. That made lateral_color silently evaluate to exactly 0
// for every angle field.
func traceChiefImageHeight(surfaces []types.Surface, fieldAngleDeg float64, wavelength float64, gc *glass.Catalog, pupilZ *float64, traceOpts ...types.TraceOptions) float64 {
	opts := meritTraceOptions(traceOpts)
	engine := ray.NewEngine(gc, nil)
	path := dls.BuildPath(surfaces)

	dir := raymath.DirectionFromAngle(fieldAngleDeg)

	zStart := -100.0
	origin := types.Vec3{X: 0, Y: 0, Z: zStart}
	if pupilZ != nil {
		origin.X, origin.Y = pupil.GridCentre(dir, *pupilZ, zStart)
	}

	r := types.Ray{
		Wavelength:            wavelength,
		Initial:               types.RayState{Origin: origin, Direction: dir},
		Path:                  path,
		Jones:                 types.NewCircularJones(true),
		AllowSurfaceCrossing:  opts.AllowSurfaceCrossing,
		ExemptApertureSurface: opts.ExemptApertureSurface,
	}

	result := engine.TraceRay(r, surfaces, false)
	if result.Error != "" || len(result.Surfaces) == 0 {
		return 0
	}
	last := result.Surfaces[len(result.Surfaces)-1]
	return last.Position.Y
}

// ComputeOPDRMS returns the RMS of the optical path difference across a pupil
// grid, referenced to the mean OPL of the accepted rays.
func ComputeOPDRMS(points []dls.IPoint) float64 {
	var chiefOPL float64
	var chiefCount int
	for _, p := range points {
		if p.OK {
			chiefOPL += p.OPL
			chiefCount++
		}
	}
	if chiefCount == 0 {
		return 1e6
	}
	refOPL := chiefOPL / float64(chiefCount)

	var sumSq float64
	var count int
	for _, p := range points {
		if !p.OK {
			continue
		}
		opd := p.OPL - refOPL
		sumSq += opd * opd
		count++
	}
	if count == 0 {
		return 1e6
	}
	mean := sumSq / float64(count)
	return math.Sqrt(mean)
}

// evaluatePupilPosition returns the Z coordinate of the entrance pupil center
// for the given field. Returns 0 when the chief ray cannot be traced. The chief
// pass mirrors the document's own pupil definition (stop surface and chief-ray
// definition) so the term measures what `chief` reports for the same system.
func evaluatePupilPosition(fieldAngle, wavelength float64, surfaces []types.Surface, gc *glass.Catalog, surfaceSet []int, stopSurface int, rayDefinition string, traceOpts ...types.TraceOptions) float64 {
	opts := meritTraceOptions(traceOpts)
	if wavelength == 0 {
		wavelength = types.DefaultWavelength
	}
	fd := types.FieldDef{Angle: fieldAngle, Direction: []float64{0, 1}}
	results := chief.DetermineChiefRaysGridMode(
		types.System{Surfaces: surfaces, StopSurface: stopSurface, TraceOptions: opts},
		[]types.FieldDef{fd}, lastSurfaceID(surfaces), 16, gc,
		types.NewCircularJones(true), wavelength, false, types.GridPolar,
		nil, nil, nil, nil, 0, 0, rayDefinition,
	)
	if len(results) == 0 || results[0].EntrancePupil == nil {
		return 0
	}
	return results[0].EntrancePupil.Center.Z
}

// evaluatePupilDiameter returns the entrance pupil diameter for the given field.
func evaluatePupilDiameter(fieldAngle, wavelength float64, surfaces []types.Surface, gc *glass.Catalog, stopSurface int, rayDefinition string, traceOpts ...types.TraceOptions) float64 {
	opts := meritTraceOptions(traceOpts)
	if wavelength == 0 {
		wavelength = types.DefaultWavelength
	}
	fd := types.FieldDef{Angle: fieldAngle, Direction: []float64{0, 1}}
	results := chief.DetermineChiefRaysGridMode(
		types.System{Surfaces: surfaces, StopSurface: stopSurface, TraceOptions: opts},
		[]types.FieldDef{fd}, lastSurfaceID(surfaces), 16, gc,
		types.NewCircularJones(true), wavelength, false, types.GridPolar,
		nil, nil, nil, nil, 0, 0, rayDefinition,
	)
	if len(results) == 0 || results[0].EntrancePupil == nil {
		return 0
	}
	return results[0].EntrancePupil.Radius * 2.0
}

// evaluateVignetting returns the vignetting ratio for the given field and
// surface. surfaceSet[0] is the surface ID. Returns 0 when not computable.
func evaluateVignetting(fieldAngle, wavelength float64, surfaces []types.Surface, gc *glass.Catalog, surfaceSet []int, stopSurface int, rayDefinition string, traceOpts ...types.TraceOptions) float64 {
	opts := meritTraceOptions(traceOpts)
	if len(surfaceSet) == 0 {
		return 0
	}
	sid := surfaceSet[0]
	// Find the surface index and its diameter.
	var surfIdx = -1
	var surfDiam float64
	for i, s := range surfaces {
		if s.ID == sid {
			surfIdx = i
			surfDiam = s.Diameter
			break
		}
	}
	if surfIdx < 0 || surfDiam <= 0 {
		return 0
	}
	if wavelength == 0 {
		wavelength = types.DefaultWavelength
	}
	fd := types.FieldDef{Angle: fieldAngle, Direction: []float64{0, 1}}
	results := chief.DetermineChiefRaysGridMode(
		types.System{Surfaces: surfaces, StopSurface: stopSurface, TraceOptions: opts},
		[]types.FieldDef{fd}, lastSurfaceID(surfaces), 64, gc,
		types.NewCircularJones(true), wavelength, false, types.GridPolar,
		nil, nil, nil, nil, 0, 0, rayDefinition,
	)
	if len(results) == 0 {
		return 0
	}
	r := results[0]
	// Count rays that were vignetted (ImageX/ImageY nil means the ray missed
	// this surface or was clipped by an aperture).
	nTotal := 0
	nVignetted := 0
	for _, gp := range r.GridPoints {
		if gp.ImageX == nil {
			nTotal++
			nVignetted++
			continue
		}
		nTotal++
	}
	if nTotal == 0 {
		return 0
	}
	return float64(nVignetted) / float64(nTotal)
}

// evaluateClearAperture returns the clear aperture diameter at the given surface
// for the field's beam envelope. Returns 0 when not computable.
func evaluateClearAperture(fieldAngle, wavelength float64, surfaces []types.Surface, gc *glass.Catalog, surfaceSet []int, stopSurface int, rayDefinition string, traceOpts ...types.TraceOptions) float64 {
	opts := meritTraceOptions(traceOpts)
	if len(surfaceSet) == 0 {
		return 0
	}
	sid := surfaceSet[0]
	if wavelength == 0 {
		wavelength = types.DefaultWavelength
	}
	fd := types.FieldDef{Angle: fieldAngle, Direction: []float64{0, 1}}
	results := chief.DetermineChiefRaysGridMode(
		types.System{Surfaces: surfaces, StopSurface: stopSurface, TraceOptions: opts},
		[]types.FieldDef{fd}, lastSurfaceID(surfaces), 64, gc,
		types.NewCircularJones(true), wavelength, false, types.GridPolar,
		nil, nil, nil, nil, 0, 0, rayDefinition,
	)
	if len(results) == 0 {
		return 0
	}
	engine := ray.NewEngine(gc, nil)
	path := dls.BuildPath(surfaces)
	envelope := chief.BeamEnvelope(results, engine, surfaces, path, wavelength, types.NewCircularJones(true), opts)
	return envelope[sid]
}

// evaluateEdgeThickness returns the edge thickness for the element containing
// the given surface. surfaceSet[0] is the surface ID. Returns 0 when not
// computable.
func evaluateEdgeThickness(fieldAngle, wavelength float64, surfaces []types.Surface, gc *glass.Catalog, surfaceSet []int) float64 {
	if len(surfaceSet) == 0 {
		return 0
	}
	sid := surfaceSet[0]
	// Find the element containing this surface and compute edge thickness.
	for i := range surfaces {
		if surfaces[i].ID != sid {
			continue
		}
		// For a simple approximation, use the min_glass_path/max_glass_path
		// fields if available.
		if surfaces[i].MinGlassPath > 0 && surfaces[i].MaxGlassPath > 0 {
			return surfaces[i].MaxGlassPath - surfaces[i].MinGlassPath
		}
		break
	}
	return 0
}

// lastSurfaceID returns the ID of the last surface in the system.
func lastSurfaceID(surfaces []types.Surface) int {
	if len(surfaces) == 0 {
		return 0
	}
	return surfaces[len(surfaces)-1].ID
}
