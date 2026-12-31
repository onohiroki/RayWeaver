package chief

import (
	"errors"
	"fmt"
	"math"
	"runtime"
	"sort"
	"sync"

	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/paraxial"
	"github.com/onohiroki/rayweaver/internal/pupil"
	"github.com/onohiroki/rayweaver/internal/ray"
	"github.com/onohiroki/rayweaver/internal/raymath"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

// FieldSolution is the outcome of resolving a field to a field angle. A field
// declared by `angle`, or by a finite-conjugate `height`, is resolved by
// definition (Resolved true); a field declared by `image_height` is resolved by
// inverting the traced height, and that inversion can fail — the requested
// height may lie beyond the field's traceable range, or fall in a step of the
// traced height that no angle lands on.
type FieldSolution struct {
	// AngleDeg is the field angle in degrees: the solved angle when Resolved,
	// else the closest reachable field. It is never a silent 0, which would
	// fold the field onto the axis and hand what comes after a different field
	// than the document declares.
	AngleDeg float64
	// Requested is the declared image height (mm, magnitude) of an image_height
	// field; 0 for a field declared by angle or finite-conjugate height.
	Requested float64
	// Reached is the image height (mm, magnitude) the returned angle actually
	// delivers under the field's own pupil, vignetting and chief-ray
	// definition. For a resolved field it equals Requested to the search
	// tolerance.
	Reached float64
	// Resolved reports whether the solved field is the one the document
	// declares. Always true for a field declared by angle or height.
	Resolved bool
}

type Result struct {
	FieldAngle  float64
	FieldHeight float64
	FieldDir    types.Vec3
	ChiefRay    types.Ray
	// ChiefRayReached reports whether the chief ray itself reached the
	// reference surface. A grid can keep some marginal rays while the chief is
	// blocked; a field whose chief does not arrive is not the declared field.
	ChiefRayReached bool
	ImageHeight     types.Vec3
	EntrancePupil   *types.Pupil
	ExitPupil       *types.Pupil
	GridPoints      []types.GridPoint
	SpotStats       *types.SpotStats
	// PrescribedTotal/PrescribedTraced count the full-aperture (prescribed)
	// pupil grid: every launched ray and those that reached the reference
	// surface. SpotStats may be measured on a reduced effective-pupil grid
	// when the beam is heavily clipped, so it cannot answer "how much of the
	// prescribed pupil does this design deliver?" — these counts can, and they
	// are what `zoom` reports as the field's vignetting.
	PrescribedTotal  int
	PrescribedTraced int
	RayFan           *types.RayFan
	// BeamHeights is the beam extent the traced grid reached at each surface,
	// in the system's surface order: the largest surface-local radius. It is the
	// same number chief.BeamEnvelope measures and the device ray kernel reports
	// (hmax), and it is what the glass edge is judged at, because an aperture is
	// sized to the beam rather than to the document's nominal diameter.
	BeamHeights []float64
	Wavelengths []types.WavelengthStats
	// EffectiveVignetting is the estimated effective (vignetted) pupil of this
	// field: the min-area ellipse over the rays that reached the reference
	// surface, fitted when the beam is clipped below gridSurviveFraction and
	// applied to the spot-statistics/centroid grid. Nil when the field was not
	// clipped that heavily or the estimate could not be trusted.
	EffectiveVignetting *types.VignettingDef
	// FieldSolution is how this field's angle was determined. For a field
	// declared by image_height its Resolved flag reports whether the requested
	// height was reached; a command that measures the field must turn
	// Resolved==false into an error rather than measure the closest reachable
	// one (see CheckFieldResolution, FieldResolutionWarnings).
	FieldSolution FieldSolution
}

// FieldResolutionMessage formats one field the pass could not resolve, in the
// form CheckFieldResolution and FieldResolutionWarnings use. name labels the
// field set and may be empty; index is the field's position in the list being
// reported, which a caller holding a *filtered* slice must supply itself rather
// than let the slice position stand in for it.
func FieldResolutionMessage(name string, index int, sol FieldSolution) string {
	label := ""
	if name != "" {
		label = name + ": "
	}
	return fmt.Sprintf("%sfield %d declares image_height %g mm, which this system cannot form (the closest reachable field delivers %g mm at %g deg) — the traced field is not the one the document declares",
		label, index, sol.Requested, sol.Reached, sol.AngleDeg)
}

// CheckFieldResolution returns a user-facing error naming the first field a
// chief pass could not resolve, or nil. name labels the field set being
// reported on (a config id, or the command's own name) and may be empty.
//
// The chief pass itself never aborts on an unreachable field: it solves the
// closest reachable angle and reports it, so a caller that must keep going
// mid-search — the optimiser, which freezes the angles at the start geometry —
// can continue. A command that measures the field must fail here instead,
// because the field it would otherwise report is not the one the document
// declares.
func CheckFieldResolution(name string, results []Result) error {
	for i := range results {
		if sol := results[i].FieldSolution; !sol.Resolved {
			return errors.New(FieldResolutionMessage(name, i, sol))
		}
	}
	return nil
}

// FieldResolutionWarnings returns one message per field a chief pass could not
// resolve, for callers that report the field set and must keep going: `list
// fields` displays the input/computed mismatch, and the paraxial pupil
// derivation only needs the first field. An empty slice means every field
// resolved.
func FieldResolutionWarnings(name string, results []Result) []string {
	var out []string
	for i := range results {
		if sol := results[i].FieldSolution; !sol.Resolved {
			out = append(out, FieldResolutionMessage(name, i, sol))
		}
	}
	return out
}

// FieldSolutions extracts each result's field resolution, one entry per result
// and in the same order — preserving the position a caller needs to report a
// field by (see FieldResolutionMessage) even when it holds a filtered field
// list of its own.
func FieldSolutions(results []Result) []FieldSolution {
	out := make([]FieldSolution, len(results))
	for i := range results {
		out[i] = results[i].FieldSolution
	}
	return out
}

// Chief-ray definition modes (`chief.chief_ray_definition`, `--chief-ray`):
// how the object-space chief ray of each field is constructed.
const (
	// RayDefinitionEntrancePupilCentre launches the chief ray through the
	// entrance-pupil centre (0, 0, zEP). The object-space chief ray of a
	// prescribed pupil passes through that point by definition, so this is
	// the textbook construction.
	RayDefinitionEntrancePupilCentre = "entrance_pupil_centre"
	// RayDefinitionParaxialEntrancePupil launches the chief ray through the
	// paraxial entrance-pupil centre (0, 0, zEP) without redirecting it to the
	// physical stop. This matches Optiland's Px=Py=0 chief-ray convention.
	RayDefinitionParaxialEntrancePupil = "paraxial_entrance_pupil"
	// RayDefinitionCentroid aims the chief ray at the intensity-weighted
	// centroid of the surviving pupil grid at the reference surface. It is an
	// explicit choice; the default is the prescribed-pupil definition.
	RayDefinitionCentroid = "centroid"
	// RayDefinitionVignettingCentre launches the chief ray through the
	// centre of the field's vignetting ellipse (fields[].vignetting
	// decenter, in the pupil plane). Without a vignetting specification it
	// coincides with RayDefinitionEntrancePupilCentre.
	RayDefinitionVignettingCentre = "vignetting_centre"
)

// PrescribedPupil reports whether the document prescribes the pupil position:
// an explicit stop makes the entrance pupil the stop's image, and a resolved
// entrance pupil fixes the pupil plane outright. Without either the
// preparation pass derives a single entrance pupil for the run.
func PrescribedPupil(stopSurface int, pupil *types.ResolvedPupil) bool {
	return stopSurface > 0 || (pupil != nil && pupil.Diameter > 0)
}

// ValidateRayDefinition returns a user-facing error when the requested
// chief-ray definition is unknown. An empty request selects the per-system
// default. A document without a prescribed pupil is prepared by the
// DeriveEntrancePupil pass, so the prescribed-pupil definitions are accepted
// there too; they refer to the derived entrance pupil.
func ValidateRayDefinition(stopSurface int, pupilModel *types.ResolvedPupil, requested string) error {
	switch requested {
	case "", RayDefinitionCentroid, RayDefinitionEntrancePupilCentre, RayDefinitionParaxialEntrancePupil, RayDefinitionVignettingCentre:
		return nil
	default:
		return fmt.Errorf("unknown chief-ray definition %q (want %s | %s | %s | %s)",
			requested, RayDefinitionEntrancePupilCentre, RayDefinitionParaxialEntrancePupil, RayDefinitionCentroid, RayDefinitionVignettingCentre)
	}
}

// resolveRayDefinition maps a requested chief-ray definition onto the one the
// system can honour. An empty request picks the prescribed-pupil default (the
// vignetting centre); a stop-free document is prepared as an entrance pupil, so
// the same default applies. An unknown request also falls back to that default;
// callers that show the request to the user reject it first with
// ValidateRayDefinition.
func resolveRayDefinition(stopSurface int, pupilModel *types.ResolvedPupil, requested string) string {
	switch requested {
	case RayDefinitionEntrancePupilCentre, RayDefinitionParaxialEntrancePupil, RayDefinitionCentroid, RayDefinitionVignettingCentre:
		return requested
	}
	return RayDefinitionVignettingCentre
}

// physicalStopChiefTarget returns the pass-through target that makes a field's
// chief ray pass through the physical stop itself: the stop's vertex on the
// axis, moved to the field's vignetting-ellipse centre under the
// vignetting_centre definition. A stop inside the lens has a paraxial image
// (the entrance pupil) that pupil aberration displaces from the stop's own
// plane, so aiming at the paraxial pupil point sends the chief ray off the real
// aperture as the field grows — a 32° wide field missed the stop centre by tens
// of millimetres on the 35–70 mm zoom. The stop is the definition, so the chief
// ray is solved to it. The vignetting decenter is a fraction of the stop's own
// clear radius (the pupil-plane fraction maps through the same magnification
// that maps the radius).
func physicalStopChiefTarget(system types.System, apertureRadius float64, vig *types.VignettingDef, rayDefinition string) *types.PassThroughTarget {
	if system.StopSurface <= 0 {
		return nil
	}
	stopRadius := 0.0
	for i := range system.Surfaces {
		if system.Surfaces[i].ID == system.StopSurface {
			stopRadius = system.Surfaces[i].Diameter / 2
			break
		}
	}
	if stopRadius <= 0 {
		// No clear aperture on the stop surface: the paraxial entrance-pupil
		// radius is the only scale available, and it is exact for the
		// vignetting fraction when the stop carries no diameter.
		stopRadius = apertureRadius
	}
	pt := &types.PassThroughTarget{Surface: system.StopSurface}
	if rayDefinition == RayDefinitionVignettingCentre && vig != nil && !vig.IsZero() {
		pt.Coordinate = types.Vec3{X: vig.DecenterX * stopRadius, Y: vig.DecenterY * stopRadius}
	}
	return pt
}

func DetermineChiefRaysGrid(
	system types.System,
	fields []types.FieldDef,
	refSurfaceID int,
	numRays int,
	gc *glass.Catalog,
	pol types.JonesVector,
	wavelength float64,
	dumpMap bool,
	gridType types.GridType,
	passThrough *types.PassThroughTarget,
	fanCfg *types.RayFanConfig,
	wavelengths []float64,
	pupilModel *types.ResolvedPupil,
	numRings, numSpokes int,
) []Result {
	return DetermineChiefRaysGridMode(system, fields, refSurfaceID, numRays, gc, pol, wavelength,
		dumpMap, gridType, passThrough, fanCfg, wavelengths, pupilModel, numRings, numSpokes, "")
}

// DetermineChiefRaysGridMode is DetermineChiefRaysGrid with an explicit
// chief-ray definition (RayDefinitionEntrancePupilCentre, RayDefinitionCentroid
// or RayDefinitionVignettingCentre; "" selects the per-system default, see
// resolveRayDefinition). A pass_through target takes precedence over the
// definition: it constrains the chief ray directly, so the field constructors
// for pass-through runs ignore it.
func DetermineChiefRaysGridMode(
	system types.System,
	fields []types.FieldDef,
	refSurfaceID int,
	numRays int,
	gc *glass.Catalog,
	pol types.JonesVector,
	wavelength float64,
	dumpMap bool,
	gridType types.GridType,
	passThrough *types.PassThroughTarget,
	fanCfg *types.RayFanConfig,
	wavelengths []float64,
	pupilModel *types.ResolvedPupil,
	numRings, numSpokes int,
	rayDefinition string,
) []Result {
	if gridType == "" {
		gridType = types.GridPolar
	}
	return determineChiefRays(system, fields, refSurfaceID, numRays, gc, pol, wavelength, dumpMap, gridType, passThrough, fanCfg, wavelengths, pupilModel, numRings, numSpokes, rayDefinition)
}

// maxPupilIterations bounds the dynamic-pupil fixed-point loop. The grid is
// re-centred on the recomputed entrance pupil each pass; the chief rays (and
// with them the pupil) settle after a few passes.
const maxPupilIterations = 3

// pupilTolMM is the convergence threshold for the dynamic pupil Z.
const pupilTolMM = 0.05

// probeAngleDeg is the low-angle probe field angle used to estimate the
// aperture position for stop-free (dynamic-pupil) systems. At ≈1° the
// aberrations are negligible, so the probe's centroid chief ray is a stable,
// field-set-independent proxy for the physical chief ray.
const probeAngleDeg = 1.0

// probeRadiusFactor scales the probe grid radius relative to the grid
// aperture radius. The probe launches a 2×-radius grid so its centroid stays
// unbiased even when the seed pupil Z is far from the physical aperture.
const probeRadiusFactor = 2.0

func determineChiefRays(
	system types.System,
	fields []types.FieldDef,
	refSurfaceID int,
	numRays int,
	gc *glass.Catalog,
	pol types.JonesVector,
	wavelength float64,
	dumpMap bool,
	gridType types.GridType,
	passThrough *types.PassThroughTarget,
	fanCfg *types.RayFanConfig,
	wavelengths []float64,
	pupilModel *types.ResolvedPupil,
	numRings, numSpokes int,
	rayDefinition string,
) []Result {
	engine := ray.NewEngine(gc, nil)
	// A measurement profile that opens the apertures must apply to every trace of
	// this call (grid, chief, the angle search), or the field's height would be
	// solved against a clipped bundle and judged against an open one.
	engine.SkipApertures = system.Profile.OpenApertures

	// The entrance pupil is resolved once, before the grid is launched. A
	// caller that prepared it (chief.pupil + chief.aperture) passes it in, so
	// chief, paraxial and the optimiser centre the same bundle. Without one,
	// the stop's paraxial image (or the preparation pass for a stop-free
	// document) supplies it.
	pupil, ok := resolveRuntimePupil(system, fields, refSurfaceID, numRays, gc, wavelength, pupilModel)
	if !ok || pupil.Diameter <= 0 {
		return nil
	}

	// The definition the system can honour (the requested one when the pupil
	// is prescribed, else the centroid).
	rayDefinition = resolveRayDefinition(system.StopSurface, pupilModel, rayDefinition)

	apertureRadius := pupil.Diameter / 2.0
	pupilZs := make([]float64, len(fields))
	for i := range pupilZs {
		pupilZs[i] = pupil.AxialPosition
	}

	// The aim-rescale profile starts each image-height field at the paraxial angle
	// the device kernel uses (atan(h/|EFL|)); the normal profile solves the angle
	// instead and ignores this.
	var aimAngles []float64
	if system.Profile.AimRescale {
		aimAngles = make([]float64, len(fields))
		pr := paraxial.Compute(system, wavelength, gc, 0, nil)
		efl := math.Abs(pr.FocalLength)
		for i := range fields {
			if h := fields[i].ImageHeight; h > 0 && efl > 1e-9 {
				aimAngles[i] = raymath.RadToDeg(math.Atan(h / efl))
			}
		}
	}
	results := traceFields(system, engine, fields, refSurfaceID, numRays, apertureRadius,
		pol, wavelength, dumpMap, gridType, passThrough, fanCfg, pupilZs, numRings, numSpokes, rayDefinition, aimAngles)

	setPupils(results, engine, system.Surfaces, pupilZs, apertureRadius)

	// Multi-wavelength spot stats
	if len(wavelengths) > 0 {
		for i := range results {
			results[i].Wavelengths = computeWavelengthStats(
				engine, system, results[i].ChiefRay, refSurfaceID, pol,
				results[i].GridPoints, wavelengths,
			)
		}
	}

	if fanCfg != nil && len(fanCfg.Angles) > 0 {
		fanWavelengths := uniqueFanWavelengths(wavelengths)
		for i := range results {
			base := computeRayFan(
				engine, system, results[i].ChiefRay.Path,
				results[i].ChiefRay.Initial.Origin,
				results[i].ChiefRay.Initial.Direction,
				refSurfaceID, pol, wavelength,
				apertureRadius, pupilZs[i], fanCfg.Angles, fanCfg.NumRays,
			)
			results[i].RayFan = base
			if base == nil || len(fanWavelengths) < 2 {
				continue
			}
			series := make([]types.RayFanWavelength, 0, len(fanWavelengths))
			for _, wl := range fanWavelengths {
				var fan *types.RayFan
				if math.Abs(wl-wavelength) <= 1e-12 {
					fan = base
				} else {
					fan = computeRayFan(
						engine, system, results[i].ChiefRay.Path,
						results[i].ChiefRay.Initial.Origin,
						results[i].ChiefRay.Initial.Direction,
						refSurfaceID, pol, wl,
						apertureRadius, pupilZs[i], fanCfg.Angles, fanCfg.NumRays,
					)
				}
				if fan == nil {
					continue
				}
				series = append(series, types.RayFanWavelength{
					Value: wl, Meridional: fan.Meridional, Sagittal: fan.Sagittal, Rotated: fan.Rotated,
				})
			}
			if len(series) > 1 {
				results[i].RayFan.Wavelengths = series
			}
		}
	}

	return results
}

// seedPupilZs returns the initial per-field entrance pupil Z: for an explicit
// stop the paraxial entrance pupil (the stop's image, where the object-space
// chief ray crosses the axis — not the stop's own plane), else the
// fixed-minimum-aperture surface Z (the tightest fixed-aperture surface —
// where the beam is physically limited), else the first surface Z.
func seedPupilZs(system types.System, fields []types.FieldDef, wavelength float64, gc *glass.Catalog) []float64 {
	seed := 0.0
	if system.StopSurface > 0 {
		if z, ok := stopEntrancePupilZ(system, wavelength, gc); ok {
			seed = z
		} else {
			seed = physicalStopZ(system)
		}
	} else {
		seed = surface.FixedMinApertureRadiusZ(system.Surfaces)
		if seed == 0 && len(system.Surfaces) > 0 {
			seed = system.Surfaces[0].PhysicalZ
		}
	}
	zs := make([]float64, len(fields))
	for i := range zs {
		zs[i] = seed
	}
	return zs
}

// physicalStopZ returns the explicit stop surface's global vertex Z.
func physicalStopZ(system types.System) float64 {
	for _, s := range system.Surfaces {
		if s.ID == system.StopSurface {
			return s.PhysicalZ
		}
	}
	return 0
}

// stopEntrancePupilZ returns the global Z of the entrance pupil for an explicit
// stop: the paraxial location, measured from surface 0 along the unfolded axis.
// Chief aims its pupil grid (and reports the entrance-pupil centre) at that
// global Z, so the location is only usable while the object-side frame is still
// the global frame — a fold bending the beam before the pupil makes the
// unfolded coordinate a different axis. Such a pupil returns ok=false and the
// caller keeps its stop-surface seed instead of aiming along the wrong frame.
func stopEntrancePupilZ(system types.System, wavelength float64, gc *glass.Catalog) (float64, bool) {
	return StopEntrancePupilZ(system.Surfaces, system.StopSurface, wavelength, gc)
}

// StopEntrancePupilZ is the exported, frame-guarded entrance-pupil Z for an
// explicit stop: the paraxial location measured from surface 0 along the
// unfolded axis, ok=false while a fold makes that coordinate a different axis.
// Callers that seed a pupil grid (the optimiser's computePupilZ) use it so the
// grid they centre matches the one chief reports for the same document.
func StopEntrancePupilZ(surfaces []types.Surface, stopSurface int, wavelength float64, gc *glass.Catalog) (float64, bool) {
	loc := paraxial.EntrancePupilLocation(surfaces, stopSurface, wavelength, gc)
	if loc == 0 {
		return 0, false
	}
	along := 0.0
	for i := range surfaces {
		if surfaces[i].Bends() {
			// The folding vertex plane and everything before it stays in the
			// global frame; a pupil at or before that plane is global Z.
			return loc, loc <= along
		}
		along += surfaces[i].Thickness
	}
	return loc, true
}

// hasInfiniteConjugateField reports whether any field uses an angle (or image
// height, which chief solves via an angle) definition. Only infinite-conjugate
// systems have a well-defined low-angle probe; a field set that is entirely
// finite-conjugate (height + object_z) leaves it off. On-axis fields are angle
// based, so an angle field of 0° still counts.
func hasInfiniteConjugateField(fields []types.FieldDef) bool {
	for _, f := range fields {
		if math.Abs(f.Height) > 1e-12 {
			continue
		}
		return true
	}
	return false
}

// axisCrossingZ returns the Z where the ray polyline crosses the optical axis
// (the X=Y=0 line) within the given Z window, via the closest point of each
// segment to the axis. The crossing is accepted only when a segment comes
// within 2 mm of the axis (an aberrated or displaced chief ray that never nears
// the axis has no well-defined aperture crossing). Returns the cleanest
// (closest) crossing, or ok=false when none qualifies.
func axisCrossingZ(pts []types.Vec3, zLo, zHi float64) (float64, bool) {
	axisP0 := types.Vec3{Z: zLo}
	axisDir := types.Vec3{Z: zHi - zLo}
	bestZ := 0.0
	bestDist := math.Inf(1)
	for a := 0; a+1 < len(pts); a++ {
		z, ok := lineCrossingZ(pts[a], pts[a+1].Subtract(pts[a]), axisP0, axisDir)
		if !ok {
			continue
		}
		if z < zLo-1 || z > zHi+1 {
			continue
		}
		// Distance between the closest points on the segment and the axis.
		wa := pts[a].Subtract(axisP0)
		da := pts[a+1].Subtract(pts[a])
		db := axisDir
		aa := da.Dot(da)
		bb := da.Dot(db)
		cc := db.Dot(db)
		ee := da.Dot(wa)
		ff := db.Dot(wa)
		den := aa*cc - bb*bb
		if math.Abs(den) < 1e-18 {
			continue
		}
		s := (bb*ff - cc*ee) / den
		t := (aa*ff - bb*ee) / den
		pa := pts[a].Add(da.Scale(s))
		pb := axisP0.Add(db.Scale(t))
		dist := pa.Subtract(pb).Length()
		if dist < bestDist {
			bestDist = dist
			bestZ = z
		}
	}
	if math.IsInf(bestDist, 1) || bestDist > 2.0 {
		return 0, false
	}
	return bestZ, true
}

// probePupilZ traces a low-angle (≈1°) pupil grid centred on the seed pupil Z
// and returns the Z where the probe's centroid chief ray crosses the optical
// axis — a stable, field-set-independent estimate of the aperture position for
// stop-free systems. The grid uses a 2×-radius aperture so the centroid stays
// unbiased even when the seed Z is far from the physical aperture. Returns
// ok=false when the probe grid has no survivors or the crossing is not reliable.
// chiefTraceOptions returns the first explicit trace option, or the zero
// (physical) options. The helpers accept it variadically so existing physical
// call sites keep their signature.
func chiefTraceOptions(opts []types.TraceOptions) types.TraceOptions {
	if len(opts) > 0 {
		return opts[0]
	}
	return types.TraceOptions{}
}

func probePupilZ(
	system types.System,
	engine *ray.Engine,
	refSurfaceID int,
	numRays int,
	apertureRadius float64,
	pol types.JonesVector,
	wavelength float64,
	gridType types.GridType,
	seedZ float64,
	numRings, numSpokes int,
) (float64, bool) {
	thetaRad := raymath.DegToRad(probeAngleDeg)
	sinT := math.Sin(thetaRad)
	cosT := math.Cos(thetaRad)
	rayDir := types.Vec3{X: 0, Y: sinT, Z: cosT}.Normalize()
	zStart := -100.0

	// Grid centre: the point on the launch plane whose ray (direction rayDir)
	// passes through the seed aperture centre (0,0,seedZ). The 1° ray in the
	// meridional plane needs no X offset (rayDir.X = 0).
	gc := raymath.WavefrontGridCenter(types.Vec3{Z: seedZ}, rayDir, zStart)
	probeR := probeRadiusFactor * apertureRadius

	path := dls.BuildPath(system.Surfaces)
	_, cy, grid := tracePupilGrid(system, engine, path, numRays, probeR,
		gc.X, gc.Y, zStart, rayDir, types.Vec3{},
		refSurfaceID, pol, wavelength, false, gridType, nil, nil, numRings, numSpokes)
	survivors := 0
	for _, gp := range grid {
		if gp.ImageX != nil {
			survivors++
		}
	}
	if survivors == 0 {
		return 0, false
	}

	// The centroid chief ray: the ray from the launch plane that passes through
	// the spot centroid on the reference surface (same construction as the
	// normal chief ray, but for the probe field).
	originY := searchOriginForTarget(rayDir.Y, rayDir, types.Vec3{Z: zStart}, zStart, refSurfaceID, cy,
		path, wavelength, pol, engine, system.Surfaces, seedZ, false,
		func(sr types.SurfaceResult) float64 { return sr.Position.Y }, system.TraceOptions)
	origin := types.Vec3{X: 0, Y: originY, Z: zStart}
	chiefRay := types.Ray{
		Wavelength:            wavelength,
		Initial:               types.RayState{Origin: origin, Direction: rayDir},
		Path:                  path,
		Jones:                 pol,
		Lenient:               true,
		AllowSurfaceCrossing:  system.TraceOptions.AllowSurfaceCrossing,
		ExemptApertureSurface: system.TraceOptions.ExemptApertureSurface,
	}
	pts := fullChiefPath(engine, chiefRay, system.Surfaces)
	if len(pts) == 0 {
		return 0, false
	}
	zLo, zHi, _ := surfaceZRange(system.Surfaces)
	z, ok := axisCrossingZ(pts, zLo, zHi)
	return z, ok
}

// paraxialImageHeightAngle returns atan(|H| / |EFL_paraxial|) in degrees for an
// infinite-conjugate image-height field, signed like H. ok is false when the
// paraxial EFL is unavailable.
func paraxialImageHeightAngle(system types.System, gc *glass.Catalog, imageHeight, wavelength float64) (float64, bool) {
	pr := paraxial.Compute(types.System{Surfaces: system.Surfaces, StopSurface: system.StopSurface}, wavelength, gc, 0, nil)
	efl := math.Abs(pr.FocalLength)
	if efl <= 0 {
		return 0, false
	}
	sgn := 1.0
	if imageHeight < 0 {
		sgn = -1.0
	}
	return sgn * raymath.RadToDeg(math.Atan(math.Abs(imageHeight)/efl)), true
}

// traceFields traces one grid per field, each centred on its own entrance pupil
// Z, and returns the centroid chief rays.
func traceFields(
	system types.System,
	engine *ray.Engine,
	fields []types.FieldDef,
	refSurfaceID int,
	numRays int,
	apertureRadius float64,
	pol types.JonesVector,
	wavelength float64,
	dumpMap bool,
	gridType types.GridType,
	passThrough *types.PassThroughTarget,
	fanCfg *types.RayFanConfig,
	pupilZs []float64,
	numRings, numSpokes int,
	rayDefinition string,
	aimAngles []float64,
) []Result {
	var results []Result

	for fi, fd := range fields {
		dx, dy := raymath.FieldAzimuth(fd.Direction)

		path := dls.BuildPath(system.Surfaces)
		if len(fd.Path) > 0 {
			path = append([]int{}, fd.Path...)
			if path[0] != 0 {
				path = append([]int{0}, path...)
			}
		}

		pupilZ := 0.0
		if fi < len(pupilZs) {
			pupilZ = pupilZs[fi]
		}

		// A physical stop prescribes the pupil, so the field's chief ray is the
		// one through the stop itself (moved to the vignetting ellipse centre),
		// not the ray through the paraxial entrance-pupil point. The two differ
		// by pupil aberration: an in-lens stop's paraxial image is displaced
		// from the stop, so aiming at it walks the bundle off the real aperture
		// and reports the wide fields as far less reachable than they are. An
		// explicit pass_through still wins, and the centroid definition keeps
		// its centroid aim.
		fieldPassThrough := passThrough
		derivedStopTarget := false
		if fieldPassThrough == nil && system.StopSurface > 0 && rayDefinition != RayDefinitionCentroid &&
			rayDefinition != RayDefinitionParaxialEntrancePupil {
			fieldPassThrough = physicalStopChiefTarget(system, apertureRadius, fd.Vignetting, rayDefinition)
			derivedStopTarget = true
		}
		// vignetting_centre already moved the chief ray to the ellipse centre,
		// so the clip is re-referenced to that centre: applying the decenter a
		// second time would offset the ellipse from the ray it belongs to.
		fieldVig := fd.Vignetting
		if derivedStopTarget && rayDefinition == RayDefinitionVignettingCentre &&
			fieldVig != nil && !fieldVig.IsZero() {
			v := *fieldVig
			v.DecenterX, v.DecenterY = 0, 0
			fieldVig = &v
		}

		paraxialAngle, paraxialOK := 0.0, false
		if math.Abs(fd.ImageHeight) > 1e-12 && fd.ImageHeightMode == types.ImageHeightModeParaxial {
			paraxialAngle, paraxialOK = paraxialImageHeightAngle(system, engine.Glass, fd.ImageHeight, wavelength)
		}

		var result Result
		switch {
		case paraxialOK:
			// A paraxial image-height field takes its angle from the current
			// paraxial EFL rather than inverting the traced height; the traced
			// chief ray still reports the delivered image height for resolution.
			thetaRad := raymath.DegToRad(paraxialAngle)
			if fieldPassThrough != nil && fieldPassThrough.Surface > 0 {
				result = computeChiefRayAngleGridWithPassThrough(system, engine, path, thetaRad, dx, dy,
					refSurfaceID, numRays, apertureRadius, pol, wavelength, dumpMap, gridType, fieldPassThrough, pupilZ, fieldVig, numRings, numSpokes)
			} else {
				result = computeChiefRayAngleGrid(system, engine, path, thetaRad, dx, dy,
					refSurfaceID, numRays, apertureRadius, pol, wavelength, dumpMap, gridType, pupilZ, fieldVig, rayDefinition, numRings, numSpokes)
			}
			result.FieldAngle = paraxialAngle
			requested := math.Abs(fd.ImageHeight)
			reached := math.Hypot(result.ImageHeight.X, result.ImageHeight.Y)
			result.FieldSolution = FieldSolution{
				AngleDeg:  paraxialAngle,
				Requested: requested,
				Reached:   reached,
				Resolved:  result.ChiefRayReached && math.Abs(reached-requested) <= ImageHeightTol(requested),
			}
		case math.Abs(fd.ImageHeight) > 1e-12 && system.Profile.AimRescale && (fieldPassThrough == nil || fieldPassThrough.Surface <= 0):
			// The device's aim: start at the paraxial angle, trace the chief, and
			// rescale the direction until the chief lands on the declared height
			// (four steps, 0.2 %). The grid is then traced at the aimed angle, so
			// the reported field is the one the prescription can reach after the
			// same correction the kernel makes. A negative height is left to the
			// normal path: the kernel only aims a positive target.
			angle := 0.0
			if fi < len(aimAngles) {
				angle = aimAngles[fi]
			}
			solution := aimFieldAngle(system, engine, fd.ImageHeight, angle, dx, dy, refSurfaceID,
				numRays, apertureRadius, pol, wavelength, gridType, fieldVig, pupilZ, rayDefinition,
				numRings, numSpokes)
			theta := raymath.DegToRad(solution.AngleDeg)
			result = computeChiefRayAngleGrid(system, engine, path, theta, dx, dy,
				refSurfaceID, numRays, apertureRadius, pol, wavelength, dumpMap, gridType, pupilZ, fieldVig, rayDefinition, numRings, numSpokes)
			result.FieldAngle = solution.AngleDeg
			result.FieldSolution = solution
		case math.Abs(fd.ImageHeight) > 1e-12:
			solution := searchAngleForImageHeight(system, engine, fd.ImageHeight,
				dx, dy, refSurfaceID, numRays, apertureRadius, pol, wavelength, gridType, fieldPassThrough,
				fieldVig, pupilZ, rayDefinition, numRings, numSpokes)
			angle := solution.AngleDeg
			thetaRad := raymath.DegToRad(angle)
			if fieldPassThrough != nil && fieldPassThrough.Surface > 0 {
				result = computeChiefRayAngleGridWithPassThrough(system, engine, path, thetaRad, dx, dy,
					refSurfaceID, numRays, apertureRadius, pol, wavelength, dumpMap, gridType, fieldPassThrough, pupilZ, fieldVig, numRings, numSpokes)
			} else {
				result = computeChiefRayAngleGrid(system, engine, path, thetaRad, dx, dy,
					refSurfaceID, numRays, apertureRadius, pol, wavelength, dumpMap, gridType, pupilZ, fieldVig, rayDefinition, numRings, numSpokes)
			}
			result.FieldAngle = angle
			result.FieldSolution = solution

		case math.Abs(fd.Height) > 1e-12:
			objectZ := fd.ObjectZ
			if objectZ == 0 {
				objectZ = -1000.0
			}
			if fieldPassThrough != nil && fieldPassThrough.Surface > 0 {
				result = computeChiefRayHeightGridWithPassThrough(system, engine, path, fd.Height, dx, dy,
					objectZ, refSurfaceID, numRays, apertureRadius, pol, wavelength, dumpMap, gridType, fieldPassThrough, fieldVig, numRings, numSpokes)
			} else {
				result = computeChiefRayHeightGrid(system, engine, path, fd.Height, dx, dy,
					objectZ, refSurfaceID, numRays, apertureRadius, pol, wavelength, dumpMap, gridType, pupilZ, fieldVig, rayDefinition, numRings, numSpokes)
			}
			result.FieldHeight = fd.Height
			// A finite-conjugate height needs no angle inversion, so the field
			// is resolved by definition.
			result.FieldSolution.Resolved = true

		default:
			thetaRad := raymath.DegToRad(fd.Angle)
			if fieldPassThrough != nil && fieldPassThrough.Surface > 0 {
				result = computeChiefRayAngleGridWithPassThrough(system, engine, path, thetaRad, dx, dy,
					refSurfaceID, numRays, apertureRadius, pol, wavelength, dumpMap, gridType, fieldPassThrough, pupilZ, fieldVig, numRings, numSpokes)
			} else {
				result = computeChiefRayAngleGrid(system, engine, path, thetaRad, dx, dy,
					refSurfaceID, numRays, apertureRadius, pol, wavelength, dumpMap, gridType, pupilZ, fieldVig, rayDefinition, numRings, numSpokes)
			}
			result.FieldAngle = fd.Angle
			result.FieldSolution = FieldSolution{AngleDeg: fd.Angle, Resolved: true}
		}
		result.FieldDir = types.Vec3{X: dx, Y: dy}

		results = append(results, result)
	}

	return results
}

// outgoingLine returns the image-space segment of a traced chief ray: the line
// through the last two surface hits.
func outgoingLine(engine *ray.Engine, r types.Ray, surfaces []types.Surface) (types.Vec3, types.Vec3, bool) {
	tr := engine.TraceRay(r, surfaces, false)
	if tr.Error != "" || len(tr.Surfaces) < 2 {
		return types.Vec3{}, types.Vec3{}, false
	}
	n := len(tr.Surfaces)
	p1 := tr.Surfaces[n-2].Position
	p2 := tr.Surfaces[n-1].Position
	d := p2.Subtract(p1)
	if d.LengthSq() < 1e-18 {
		return types.Vec3{}, types.Vec3{}, false
	}
	return p1, d.Normalize(), true
}

// lineCrossingZ returns the Z of the midpoint of the closest approach of two
// lines. For chief rays in a common field plane this is the crossing point.
func lineCrossingZ(p0, d0, p1, d1 types.Vec3) (float64, bool) {
	w0 := p0.Subtract(p1)
	a := d0.Dot(d0)
	b := d0.Dot(d1)
	c := d1.Dot(d1)
	e := d0.Dot(w0)
	f := d1.Dot(w0)
	denom := a*c - b*b
	if math.Abs(denom) < 1e-18 {
		return 0, false
	}
	s := (b*f - c*e) / denom
	t := (a*f - b*e) / denom
	mid := p0.Add(d0.Scale(s)).Add(p1.Add(d1.Scale(t))).Scale(0.5)
	return mid.Z, true
}

// fullChiefPath returns the traced polyline (per-surface positions) of a ray.
func fullChiefPath(engine *ray.Engine, r types.Ray, surfaces []types.Surface) []types.Vec3 {
	tr := engine.TraceRay(r, surfaces, false)
	if tr.Error != "" {
		return nil
	}
	out := make([]types.Vec3, len(tr.Surfaces))
	for i, sr := range tr.Surfaces {
		out[i] = sr.Position
	}
	return out
}

// inLensCrossingZ finds where two traced chief-ray polylines cross inside the
// given Z window (the aperture region where the on-axis and off-axis chief rays
// intersect). Returns the Z of the cleanest crossing.
func inLensCrossingZ(p0, p1 []types.Vec3, zLo, zHi float64) (float64, bool) {
	bestZ := 0.0
	bestDist := math.Inf(1)
	for a := 0; a+1 < len(p0); a++ {
		for b := 0; b+1 < len(p1); b++ {
			z, ok := lineCrossingZ(p0[a], p0[a+1].Subtract(p0[a]), p1[b], p1[b+1].Subtract(p1[b]))
			if !ok {
				continue
			}
			if z < zLo-1 || z > zHi+1 {
				continue
			}
			// distance between the two closest points
			wa := p0[a].Subtract(p1[b])
			da := p0[a+1].Subtract(p0[a])
			db := p1[b+1].Subtract(p1[b])
			aa := da.Dot(da)
			bb := da.Dot(db)
			cc := db.Dot(db)
			ee := da.Dot(wa)
			ff := db.Dot(wa)
			den := aa*cc - bb*bb
			if math.Abs(den) < 1e-18 {
				continue
			}
			s := (bb*ff - cc*ee) / den
			t := (aa*ff - bb*ee) / den
			pa := p0[a].Add(da.Scale(s))
			pb := p1[b].Add(db.Scale(t))
			dist := pa.Subtract(pb).Length()
			if dist < bestDist {
				bestDist = dist
				bestZ = z
			}
		}
	}
	if math.IsInf(bestDist, 1) || bestDist > 2.0 {
		return 0, false
	}
	return bestZ, true
}

// recomputeEntrancePupils updates each off-axis field's pupil Z from the
// in-lens crossing of its chief-ray polyline with field 0's — the physical
// aperture position where the chief rays intersect. The on-axis field's pupil
// (field 0) stays as the reference seed. When a crossing is ill-conditioned
// (no clean in-lens intersection) the low-angle probe's aperture Z supplies the
// fallback, so the pupil never stays pinned to a stale seed.
func recomputeEntrancePupils(results []Result, cur []float64, engine *ray.Engine, surfaces []types.Surface, probeZ float64, probeOK bool) []float64 {
	next := make([]float64, len(cur))
	copy(next, cur)
	if len(results) < 2 {
		return next
	}
	zLo, zHi, _ := surfaceZRange(surfaces)
	path0 := fullChiefPath(engine, results[0].ChiefRay, surfaces)
	for i := 1; i < len(results); i++ {
		pathI := fullChiefPath(engine, results[i].ChiefRay, surfaces)
		if z, ok := inLensCrossingZ(path0, pathI, zLo, zHi); ok {
			next[i] = z
		} else if probeOK {
			next[i] = probeZ
		}
	}
	return next
}

// derivedPupilZ collapses the per-field dynamic estimate to a single pupil
// plane. The low-angle probe is preferred when available because it is
// field-set independent; otherwise the mean of the converged per-field Zs is
// used. This is the estimator behind the "derive then prescribe a entrance pupil"
// rule (docs/aperture-redesign.md): dynamic pupil is not a runtime mode.
func derivedPupilZ(pupilZs []float64, probeZ float64, probeOK bool) float64 {
	if probeOK {
		return probeZ
	}
	sum, n := 0.0, 0
	for _, z := range pupilZs {
		if math.IsNaN(z) || math.IsInf(z, 0) {
			continue
		}
		sum += z
		n++
	}
	if n == 0 {
		return 0
	}
	return sum / float64(n)
}

// IdentifyStopSurface returns the surface ID of the fixed aperture limiter,
// when one exists. The smallest surface with a declared diameter that is not
// a fit report is the physical stop candidate; on a tie the first such
// surface is chosen, because the first aperture the beam reaches is the one
// that limits it. Preparation prefers this surface over synthesizing a virtual
// pupil (docs/aperture-redesign.md).
func IdentifyStopSurface(surfaces []types.Surface) (int, bool) {
	id := 0
	minR := math.MaxFloat64
	for _, s := range surfaces {
		if s.Diameter <= 0 {
			continue
		}
		r := s.Diameter / 2
		if r < minR-1e-9 {
			minR = r
			id = s.ID
		}
	}
	if id > 0 {
		return id, true
	}
	return 0, false
}

// resolveRuntimePupil returns the entrance pupil a grid trace must use. The
// caller-provided resolved pupil wins (so every consumer reads the same one);
// otherwise an explicit stop supplies its paraxial image, and a stop-free
// document is prepared by imaging the estimated aperture plane.
func resolveRuntimePupil(
	system types.System,
	fields []types.FieldDef,
	refSurfaceID, numRays int,
	gc *glass.Catalog,
	wavelength float64,
	prepared *types.ResolvedPupil,
) (types.ResolvedPupil, bool) {
	if prepared != nil && prepared.Diameter > 0 {
		return *prepared, true
	}
	if system.Pupil != nil && system.Pupil.Diameter > 0 {
		return *system.Pupil, true
	}
	if system.StopSurface > 0 {
		if loc, radius, ok := paraxial.EntrancePupil(system.Surfaces, system.StopSurface, wavelength, gc); ok && radius > 0 {
			return types.ResolvedPupil{
				Mode:          types.PupilModeApertureStop,
				StopSurface:   system.StopSurface,
				AxialPosition: loc,
				Diameter:      2 * radius,
			}, true
		}
	}
	derived, ok := DeriveEntrancePupil(system, fields, refSurfaceID, numRays, gc, wavelength)
	if !ok {
		return types.ResolvedPupil{}, false
	}
	return derived, true
}

// entrancePupilAt builds the derived entrance-pupil record at an object-space
// image of the aperture plane.
func entrancePupilAt(axialPosition, radius float64) types.ResolvedPupil {
	return types.ResolvedPupil{
		Mode:          types.PupilModeDerived,
		AxialPosition: axialPosition,
		Diameter:      2 * radius,
	}
}

// DeriveEntrancePupil estimates a entrance pupil for a document that has
// no stop and no pupil model. The dynamic estimator finds the aperture plane,
// but a entrance pupil is an object-space specification: the stop plane must be
// imaged through the front group, exactly as the stop command solves the
// inverse. An unambiguous fixed limiter surface is used directly; otherwise the
// estimated plane is imaged with EntrancePupilAtPlane.
//
// ok is false when no beam-limiting aperture exists, in which case the caller
// must ask for an explicit EPD or F-number.
func DeriveEntrancePupil(system types.System, fields []types.FieldDef, refSurfaceID, numRays int, gc *glass.Catalog, wavelength float64) (model types.ResolvedPupil, ok bool) {
	if len(system.Surfaces) == 0 {
		return types.ResolvedPupil{}, false
	}
	if wavelength <= 0 {
		wavelength = types.DefaultWavelength
	}
	// An explicit stop is authoritative.
	if system.StopSurface > 0 {
		if loc, radius, ok := paraxial.EntrancePupil(system.Surfaces, system.StopSurface, wavelength, gc); ok {
			return entrancePupilAt(loc, radius), true
		}
		return types.ResolvedPupil{}, false
	}
	// A unique fixed limiter is the physical stop candidate: image its clear
	// aperture, not the stop plane itself.
	if id, ok := IdentifyStopSurface(system.Surfaces); ok {
		if loc, radius, ok := paraxial.EntrancePupil(system.Surfaces, id, wavelength, gc); ok {
			return entrancePupilAt(loc, radius), true
		}
	}
	// No physical stop candidate: estimate the effective aperture plane, then
	// image that plane through the front group.
	apertureRadius := dls.ApertureRadiusForGrid(system.Surfaces, 0, wavelength, gc, 1.0, 0, system.TraceOptions)
	if apertureRadius <= 0 {
		return types.ResolvedPupil{}, false
	}
	if refSurfaceID <= 0 {
		refSurfaceID = system.Surfaces[len(system.Surfaces)-1].ID
	}
	pupilZs := seedPupilZs(system, fields, wavelength, gc)
	probeZ, probeOK := 0.0, false
	if hasInfiniteConjugateField(fields) {
		engine := ray.NewEngine(gc, nil)
		probeZ, probeOK = probePupilZ(system, engine, refSurfaceID, numRays, apertureRadius,
			types.NewCircularJones(true), wavelength, types.GridPolar, pupilZs[0], 0, 0)
	}
	if len(fields) > 0 {
		engine := ray.NewEngine(gc, nil)
		pol := types.NewCircularJones(true)
		for iter := 0; iter < maxPupilIterations; iter++ {
			results := traceFields(system, engine, fields, refSurfaceID, numRays, apertureRadius,
				pol, wavelength, false, types.GridPolar, nil, nil, pupilZs, 0, 0, RayDefinitionCentroid, nil)
			next := recomputeEntrancePupils(results, pupilZs, engine, system.Surfaces, probeZ, probeOK)
			changed := false
			for i := range pupilZs {
				if math.Abs(next[i]-pupilZs[i]) > pupilTolMM {
					changed = true
				}
			}
			pupilZs = next
			if !changed {
				break
			}
		}
	}
	z := derivedPupilZ(pupilZs, probeZ, probeOK)
	loc, radius, ok := paraxial.EntrancePupilAtPlane(system.Surfaces, z, apertureRadius, wavelength, gc)
	if !ok {
		return types.ResolvedPupil{}, false
	}
	return entrancePupilAt(loc, radius), true
}

// setPupils records the per-field entrance and exit pupils. The entrance pupil
// is the in-lens chief-ray crossing (the aperture position where each field's
// chief ray crosses field 0's); field 0's is the mean of the off-axis fields,
// or — for a lone field, which has no mean — its own seed pupil Z (the
// paraxial entrance pupil of an explicit stop, the derived entrance pupil, or
// the axial position of an explicit entrance pupil).
// The exit pupil is the image-space crossing of the outgoing segments, accepted
// only within a plausible window (the outgoing rays are nearly parallel on the
// image side, so the crossing is ill-conditioned for strongly aberrated designs
// and is then omitted).
func setPupils(results []Result, engine *ray.Engine, surfaces []types.Surface, pupilZs []float64, apertureRadius float64) {
	n := len(results)
	if n == 0 {
		return
	}

	// Entrance pupil: centre = chief-ray position at the pupil plane (full
	// x/y/z, not only z) and radius = entrance-pupil radius. The full centre is
	// required so stop-edge marginal rays and off-axis pupils are placed at the
	// correct transverse position.
	entMean, entCnt := 0.0, 0
	for i := 1; i < n; i++ {
		if results[i].EntrancePupil == nil {
			continue
		}
		z := pupilZs[i]
		results[i].EntrancePupil.Center = chiefAtZ(results[i].ChiefRay, z)
		results[i].EntrancePupil.Radius = apertureRadius
		entMean += z
		entCnt++
	}
	if entCnt > 0 && results[0].EntrancePupil != nil {
		z := entMean / float64(entCnt)
		results[0].EntrancePupil.Center = chiefAtZ(results[0].ChiefRay, z)
		results[0].EntrancePupil.Radius = apertureRadius
	} else if n == 1 && results[0].EntrancePupil != nil {
		// A lone field has no off-axis mean to fall back on, and a stop
		// (or entrance pupil) system never runs the low-angle probe: its
		// own seed is the pupil position — the paraxial entrance pupil
		// for an explicit stop, the probe/crossing Z for the dynamic
		// pupil, the fixed axial position for the entrance pupil. Leaving
		// it unset reported the centre at the origin instead.
		results[0].EntrancePupil.Center = chiefAtZ(results[0].ChiefRay, pupilZs[0])
		results[0].EntrancePupil.Radius = apertureRadius
	}

	if n < 2 {
		return
	}
	zLo, zHi, track := surfaceZRange(surfaces)
	if track <= 0 {
		track = 100
	}
	e0, ed0, ok0 := outgoingLine(engine, results[0].ChiefRay, surfaces)
	if !ok0 {
		return
	}
	extMean, extCnt := 0.0, 0
	for i := 1; i < n; i++ {
		e1, ed1, ok := outgoingLine(engine, results[i].ChiefRay, surfaces)
		if !ok {
			continue
		}
		if z, ok := lineCrossingZ(e0, ed0, e1, ed1); ok && z >= zLo-2*track && z <= zHi+2*track {
			results[i].ExitPupil = &types.Pupil{Center: types.Vec3{Z: z}}
			extMean += z
			extCnt++
		}
	}
	if extCnt > 0 {
		results[0].ExitPupil = &types.Pupil{Center: types.Vec3{Z: extMean / float64(extCnt)}}
	}
}

// chiefAtZ returns the point where the chief ray crosses the plane Z = z. If the
// chief ray is degenerate (grazing, |dz|~0) the Z-only centre is returned.
func chiefAtZ(chiefRay types.Ray, z float64) types.Vec3 {
	o := chiefRay.Initial.Origin
	d := chiefRay.Initial.Direction
	if math.Abs(d.Z) < 1e-12 {
		return types.Vec3{Z: z}
	}
	t := (z - o.Z) / d.Z
	return types.Vec3{X: o.X + t*d.X, Y: o.Y + t*d.Y, Z: z}
}

// surfaceZRange returns the min/max physical Z over the surfaces and the total
// track (first-to-last thickness distance).
func surfaceZRange(surfaces []types.Surface) (lo, hi, track float64) {
	lo, hi = math.Inf(1), math.Inf(-1)
	for _, s := range surfaces {
		if s.PhysicalZ < lo {
			lo = s.PhysicalZ
		}
		if s.PhysicalZ > hi {
			hi = s.PhysicalZ
		}
	}
	if lo == math.Inf(1) {
		return 0, 0, 0
	}
	track = hi - lo
	return lo, hi, track
}

// gridSurviveFraction is the minimum fraction of full-aperture grid rays that
// must reach the reference surface for the grid to define the chief ray's
// centroid target directly. Below it the beam is too heavily clipped for the
// full-grid centroid to be meaningful and the adaptive radius probe looks for
// a reduced, mostly-surviving grid instead.
const gridSurviveFraction = 0.25

// centroidGrid traces the field's pupil grid, keeping the chief-ray centroid
// target, the spot statistics and the beam-envelope measurement mutually
// consistent. The FULL-aperture grid is always emitted (grid): BeamEnvelope
// re-traces its launch origins to fit the clear diameters, so the emitted
// grid must span the whole pupil even when most rays are vignetted. The spot
// statistics (statsGrid) and the chief-ray centroid target (cx, cy) come from
// that same full grid whenever it survives well enough (>= gridSurviveFraction)
// to define a usable centroid — keeping image height, centroid and RMS about
// one point. Only a heavily clipped beam (< gridSurviveFraction surviving)
// needs a reduced probe grid for those two, and the reduced grid is the better
// of:
//
//   - the effective-vignetting ellipse: the min-area ellipse containing every
//     surviving ray, re-laid over the whole grid (best — it follows an
//     off-centre, non-circular transmitted beam), reported by the caller as
//     effective_vignetting; or
//   - the legacy concentric radius probe, which keeps shrinking the grid
//     radius until enough rays survive. It stays as the fallback when the
//     ellipse cannot be fitted or its own grid does not survive as well.
//
// The emitted grid stays full-aperture either way for the envelope
// measurement.
// stopGridActive reports whether the system's pupil grid is defined on a
// physical stop aperture (a stop surface with a clear diameter).
func stopGridActive(system types.System) bool {
	return physicalStopGridID(system) > 0
}

// physicalStopGridID returns the surface ID whose clear aperture defines the
// pupil grid, or 0 when the grid stays on the entrance-pupil plane. Only the
// physical-stop model (chief.pupil.mode aperture_stop) samples the stop; an
// entrance_pupil_position (or derived) pupil keeps its stated plane even if the
// surface list carries other fixed apertures.
func physicalStopGridID(system types.System) int {
	if system.StopSurface <= 0 {
		return 0
	}
	if system.Pupil != nil && system.Pupil.Mode == types.PupilModeEntrancePupilPosition {
		return 0
	}
	for i := range system.Surfaces {
		if system.Surfaces[i].ID == system.StopSurface && system.Surfaces[i].Diameter > 0 {
			return system.StopSurface
		}
	}
	return 0
}

func centroidGrid(
	system types.System,
	engine *ray.Engine,
	path []int,
	thetaRad float64,
	numRays int,
	apertureRadius float64,
	pupilCenterX, pupilCenterY, zStart float64,
	rayDir types.Vec3,
	refSurfaceID int,
	pol types.JonesVector,
	wavelength float64,
	dumpMap bool,
	gridType types.GridType,
	vig *types.VignettingDef,
	numRings, numSpokes int,
) (cx, cy float64, grid, statsGrid []types.GridPoint, effectiveVignetting *types.VignettingDef, heights []float64) {
	cx, cy, grid, heights = tracePupilGridHeights(system, engine, path, numRays, apertureRadius,
		pupilCenterX, pupilCenterY, zStart, rayDir, types.Vec3{},
		refSurfaceID, pol, wavelength, dumpMap, gridType, vig, nil, numRings, numSpokes)
	if math.Abs(thetaRad) <= 0.0873 { // ≤ ~5°: no vignetting expected
		return cx, cy, grid, grid, nil, heights
	}
	if float64(tracedRays(grid)) >= float64(numRays)*gridSurviveFraction {
		return cx, cy, grid, grid, nil, heights
	}
	// Heavily clipped: what passes is an off-centre, non-circular effective
	// pupil, so fit it from the surviving rays and re-lay the stats/centroid
	// grid over that ellipse. The fit contains every survivor by construction;
	// it is only accepted when the re-laid grid still survives as well as the
	// radius probe guarantees, otherwise the probe takes over and no effective
	// vignetting is reported (never advertise an ellipse the sampling cannot
	// honour).
	if eff := fitEffectiveVignetting(grid, pupilCenterX, pupilCenterY, apertureRadius); eff != nil {
		scx, scy, stats := tracePupilGrid(system, engine, path, numRays, apertureRadius,
			pupilCenterX, pupilCenterY, zStart, rayDir, types.Vec3{},
			refSurfaceID, pol, wavelength, dumpMap, gridType, vig, eff, numRings, numSpokes)
		traced := tracedRays(stats)
		if traced >= minEffectiveVignettingRays &&
			float64(traced) >= float64(numRays)*gridSurviveFraction {
			return scx, scy, grid, stats, eff, heights
		}
	}
	if stopGridActive(system) {
		// The physical stop grid is already the prescribed aperture; it cannot
		// be shrunk concentrically (the launch samples the stop disc itself).
		return cx, cy, grid, grid, nil, heights
	}
	radius := probeGridRadius(system, engine, path,
		pupilCenterX, pupilCenterY, zStart, rayDir,
		refSurfaceID, numRays, apertureRadius,
		pol, wavelength, dumpMap, gridType, vig, numRings, numSpokes)
	scx, scy, stats := tracePupilGrid(system, engine, path, numRays, radius,
		pupilCenterX, pupilCenterY, zStart, rayDir, types.Vec3{},
		refSurfaceID, pol, wavelength, dumpMap, gridType, vig, nil, numRings, numSpokes)
	// A fallback may not deliver less than the full grid. The probe shrinks the
	// grid toward the pupil centre, so on a beam whose surviving crescent lies
	// at the rim it can return a grid with no rays at all — measured 0/31 where
	// the full grid delivered 7/31 — which would erase a spot statistic that
	// the design does support.
	if tracedRays(stats) < tracedRays(grid) {
		return cx, cy, grid, grid, nil, heights
	}
	return scx, scy, grid, stats, nil, heights
}

// tracedRays counts the grid points that reached the reference surface.
func tracedRays(grid []types.GridPoint) int {
	n := 0
	for i := range grid {
		if grid[i].ImageX != nil {
			n++
		}
	}
	return n
}

// probeGridRadius adaptively reduces the grid radius for off-axis fields
// until a minimum fraction of rays survive to the reference surface.
// This handles vignetting where the full paraxial entrance pupil overfills
// the off-axis beam footprint at the stop.
func probeGridRadius(
	system types.System,
	engine *ray.Engine,
	path []int,
	pupilCenterX, pupilCenterY, zStart float64,
	rayDir types.Vec3,
	refSurfaceID int,
	numRays int,
	initialRadius float64,
	pol types.JonesVector,
	wavelength float64,
	dumpMap bool,
	gridType types.GridType,
	vig *types.VignettingDef,
	numRings, numSpokes int,
) float64 {
	const (
		shrinkFactor  = 0.8
		minRadiusFrac = 0.15
	)
	minRadius := initialRadius * minRadiusFrac
	radius := initialRadius
	for radius >= minRadius {
		_, _, grid := tracePupilGrid(system, engine, path, numRays, radius,
			pupilCenterX, pupilCenterY, zStart, rayDir, types.Vec3{},
			refSurfaceID, pol, wavelength, dumpMap, gridType, vig, nil, numRings, numSpokes)
		surviving := 0
		for i := range grid {
			if grid[i].ImageX != nil {
				surviving++
			}
		}
		if float64(surviving) >= float64(numRays)*gridSurviveFraction {
			return radius
		}
		radius *= shrinkFactor
	}
	return radius
}

// --- angle-based (infinite conjugate) ---

// chiefRayAim returns the pupil-plane point the chief ray must pass through
// under a prescribed-pupil definition: the entrance-pupil centre, moved to the
// centre of the field's vignetting ellipse under vignetting_centre (whose
// decenter is zero for a field without a vignetting specification, so the two
// coincide there).
func chiefRayAim(rayDefinition string, pupilZ, apertureRadius float64, vig *types.VignettingDef) types.Vec3 {
	aim := types.Vec3{Z: pupilZ}
	if rayDefinition == RayDefinitionVignettingCentre && vig != nil && !vig.IsZero() {
		aim.X = vig.DecenterX * apertureRadius
		aim.Y = vig.DecenterY * apertureRadius
	}
	return aim
}

func computeChiefRayAngleGrid(
	system types.System,
	engine *ray.Engine,
	path []int,
	thetaRad, dx, dy float64,
	refSurfaceID int,
	numRays int,
	apertureRadius float64,
	pol types.JonesVector,
	wavelength float64,
	dumpMap bool,
	gridType types.GridType,
	pupilZ float64,
	vig *types.VignettingDef,
	rayDefinition string,
	numRings, numSpokes int,
) Result {
	zStart := -100.0

	sinT := math.Sin(thetaRad)
	cosT := math.Cos(thetaRad)
	rayDir := types.Vec3{
		X: sinT * dx,
		Y: sinT * dy,
		Z: cosT,
	}.Normalize()

	// Grid centre: the point on the launch plane whose ray (direction rayDir)
	// passes through the entrance-pupil centre (0,0,pupilZ). Vector-based, so it
	// degrades to the wavefront plane through the pupil at grazing incidence
	// instead of diverging via tanθ.
	gc := raymath.WavefrontGridCenter(types.Vec3{Z: pupilZ}, rayDir, zStart)
	pupilCenterX, pupilCenterY := gc.X, gc.Y

	// One grid serves the spot statistics and the output grid_points. The
	// chief-ray origin follows the definition: the centroid search lands the
	// ray on the measured intensity centroid of that grid, while a
	// prescribed-pupil definition takes the analytic wavefront-plane point
	// whose ray passes through the aim — the object-space chief ray of the
	// prescribed pupil, with no search and no dependence on the trace.
	cx, cy, grid, statsGrid, effectiveVignetting, heights := centroidGrid(system, engine, path, thetaRad, numRays, apertureRadius,
		pupilCenterX, pupilCenterY, zStart, rayDir, refSurfaceID,
		pol, wavelength, dumpMap, gridType, vig, numRings, numSpokes)

	var origin types.Vec3
	switch rayDefinition {
	case RayDefinitionEntrancePupilCentre, RayDefinitionParaxialEntrancePupil, RayDefinitionVignettingCentre:
		origin = raymath.WavefrontGridCenter(chiefRayAim(rayDefinition, pupilZ, apertureRadius, vig), rayDir, zStart)
	default:
		originY := searchOriginForTarget(rayDir.Y, rayDir, types.Vec3{Z: zStart}, zStart, refSurfaceID, cy,
			path, wavelength, pol, engine, system.Surfaces, pupilZ, false,
			func(sr types.SurfaceResult) float64 { return sr.Position.Y }, system.TraceOptions)
		originX := 0.0
		if math.Abs(rayDir.X) > 1e-12 {
			originX = searchOriginForTarget(rayDir.X, rayDir, types.Vec3{Z: zStart}, zStart, refSurfaceID, cx,
				path, wavelength, pol, engine, system.Surfaces, pupilZ, true,
				func(sr types.SurfaceResult) float64 { return sr.Position.X }, system.TraceOptions)
		}
		origin = types.Vec3{X: originX, Y: originY, Z: zStart}
	}
	res := buildResult(engine, system, path, origin, rayDir, refSurfaceID, pol, wavelength, cx, cy, apertureRadius, grid, statsGrid, heights, dumpMap)
	res.EffectiveVignetting = effectiveVignetting
	return res
}

// --- pass-through constrained chief ray (angle-based) ---

// backwardChiefOrigin constructs the through-stop chief ray by tracing backward
// from the stop centre through the front optics and matching the emergent
// object-space angle to the field angle. This is more robust than the forward
// origin search (which can overshoot the narrow valid origin window of a small
// lens). Returns the origin at zStart and the forward direction, or ok=false
// when the construction is not applicable (no front optics, a folded front, or
// no matching direction such as a fisheye field).
func backwardChiefOrigin(
	engine *ray.Engine,
	surfaces []types.Surface,
	path []int,
	stopID int,
	ptCoord types.Vec3,
	thetaRad, dx, dy float64,
	zStart, wavelength float64,
	traceOpts ...types.TraceOptions,
) (types.Vec3, types.Vec3, bool) {
	return backwardChiefOriginMode(engine, surfaces, path, stopID, ptCoord, thetaRad, dx, dy, zStart, wavelength, true, traceOpts...)
}

// backwardChiefOriginMode is backwardChiefOrigin with an optional soft
// validation probe: a soft probe continues through clear-aperture clipping
// while still requiring the geometric stop-centre crossing, so a chief ray
// clipped by an aperture can still be constructed for recovery analysis.
func backwardChiefOriginMode(
	engine *ray.Engine,
	surfaces []types.Surface,
	path []int,
	stopID int,
	ptCoord types.Vec3,
	thetaRad, dx, dy float64,
	zStart, wavelength float64,
	soft bool,
	traceOpts ...types.TraceOptions,
) (types.Vec3, types.Vec3, bool) {
	opts := chiefTraceOptions(traceOpts)
	stopCenter, frontSeq, ok := backwardFrontSetup(surfaces, stopID, ptCoord)
	if !ok {
		return types.Vec3{}, types.Vec3{}, false
	}

	uY, ok := searchBackwardTangent(engine, surfaces, frontSeq, stopCenter,
		math.Atan(math.Tan(thetaRad)*dy), false, wavelength)
	if !ok {
		return types.Vec3{}, types.Vec3{}, false
	}
	uX := 0.0
	if math.Abs(dx) > 1e-9 {
		var okX bool
		if uX, okX = searchBackwardTangent(engine, surfaces, frontSeq, stopCenter,
			math.Atan(math.Tan(thetaRad)*dx), true, wavelength); !okX {
			return types.Vec3{}, types.Vec3{}, false
		}
	}

	bwd := types.Vec3{X: uX, Y: uY, Z: -1}.Normalize()
	emPos, emDir, ok := engine.TraceBackward(surfaces, frontSeq, stopCenter, bwd, wavelength)
	if !ok {
		return types.Vec3{}, types.Vec3{}, false
	}
	fwdObj := emDir.Scale(-1)
	if fwdObj.Z <= 1e-12 {
		return types.Vec3{}, types.Vec3{}, false
	}
	origin := emPos.Add(fwdObj.Scale((zStart - emPos.Z) / fwdObj.Z))

	// Validate the forward chief ray actually passes through the stop centre
	// (within a micron). A failure after the stop is acceptable only at the
	// image surface (an off-axis image landing outside the detector aperture);
	// a mid-lens failure means the construction is unreliable, so fall back to
	// the forward search.
	probe := types.Ray{
		Wavelength:            wavelength,
		Initial:               types.RayState{Origin: origin, Direction: fwdObj},
		Path:                  path,
		Jones:                 types.NewCircularJones(true),
		SoftTrace:             soft,
		AllowSurfaceCrossing:  opts.AllowSurfaceCrossing,
		ExemptApertureSurface: opts.ExemptApertureSurface,
	}
	pres := engine.TraceRay(probe, surfaces, false)
	reachedStop := false
	for i := range pres.Surfaces {
		if pres.Surfaces[i].SurfaceID == stopID {
			hit := pres.Surfaces[i].Position
			if math.Hypot(hit.X-stopCenter.X, hit.Y-stopCenter.Y) > 1e-3 {
				return types.Vec3{}, types.Vec3{}, false
			}
			reachedStop = true
			break
		}
	}
	if !reachedStop {
		return types.Vec3{}, types.Vec3{}, false
	}
	if pres.Error != "" && len(path) >= 2 {
		lastReached := -1
		if len(pres.Surfaces) > 0 {
			lastReached = pres.Surfaces[len(pres.Surfaces)-1].SurfaceID
		}
		if lastReached != path[len(path)-2] {
			return types.Vec3{}, types.Vec3{}, false
		}
	}
	return origin, fwdObj, true
}

// backwardFrontSetup resolves the stop surface centre (global) and the front
// optics sequence for a backward trace from the stop, applying the applicability
// guards shared by the angle and object-point constructions: the stop must exist
// with front optics before it, the front must be un-folded, and the front
// surfaces' physical Z must be strictly decreasing (positive thicknesses).
func backwardFrontSetup(surfaces []types.Surface, stopID int, ptCoord types.Vec3) (types.Vec3, []int, bool) {
	var stopSurf *types.Surface
	for i := range surfaces {
		if surfaces[i].ID == stopID {
			stopSurf = &surfaces[i]
			break
		}
	}
	if stopSurf == nil {
		return types.Vec3{}, nil, false
	}

	frontSeq := ray.FrontPath(surfaces, stopID)
	if len(frontSeq) == 0 {
		// The stop is the first surface: no front optics to trace through, so
		// the geometric estimate applies.
		return types.Vec3{}, nil, false
	}
	for _, idx := range frontSeq {
		if surfaces[idx].Reflects() {
			return types.Vec3{}, nil, false
		}
	}
	// The backward ray visits the front surfaces in decreasing index order, so
	// their physical Z must be strictly decreasing (positive thicknesses).
	if stopSurf.PhysicalZ <= surfaces[frontSeq[0]].PhysicalZ {
		return types.Vec3{}, nil, false
	}
	for i := 1; i < len(frontSeq); i++ {
		if surfaces[frontSeq[i-1]].PhysicalZ <= surfaces[frontSeq[i]].PhysicalZ {
			return types.Vec3{}, nil, false
		}
	}

	return stopSurf.LocalToGlobal.MultiplyPoint(ptCoord), frontSeq, true
}

// backwardChiefObjectPoint constructs the through-stop chief ray for a finite
// conjugate (object-height) field by tracing backward from the stop centre and
// matching the emergent object-space line to the object point. Returns the
// object point (chief-ray origin) and the forward direction, or ok=false when
// not applicable.
func backwardChiefObjectPoint(
	engine *ray.Engine,
	surfaces []types.Surface,
	path []int,
	stopID int,
	ptCoord types.Vec3,
	height, dx, dy, objectZ, wavelength float64,
	traceOpts ...types.TraceOptions,
) (types.Vec3, types.Vec3, bool) {
	opts := chiefTraceOptions(traceOpts)
	stopCenter, frontSeq, ok := backwardFrontSetup(surfaces, stopID, ptCoord)
	if !ok {
		return types.Vec3{}, types.Vec3{}, false
	}

	objectPoint := types.Vec3{X: height * dx, Y: height * dy, Z: objectZ}

	uY, ok := searchBackwardPosition(engine, surfaces, frontSeq, stopCenter,
		objectPoint.Y, objectZ, false, wavelength)
	if !ok {
		return types.Vec3{}, types.Vec3{}, false
	}
	uX := 0.0
	if math.Abs(objectPoint.X) > 1e-9 {
		var okX bool
		if uX, okX = searchBackwardPosition(engine, surfaces, frontSeq, stopCenter,
			objectPoint.X, objectZ, true, wavelength); !okX {
			return types.Vec3{}, types.Vec3{}, false
		}
	}

	bwd := types.Vec3{X: uX, Y: uY, Z: -1}.Normalize()
	_, emDir, ok := engine.TraceBackward(surfaces, frontSeq, stopCenter, bwd, wavelength)
	if !ok {
		return types.Vec3{}, types.Vec3{}, false
	}
	fwdDir := emDir.Scale(-1)
	if fwdDir.Z <= 1e-12 {
		return types.Vec3{}, types.Vec3{}, false
	}

	// Validate the forward chief ray from the object point passes through the
	// stop centre (within a micron). A failure after the stop is acceptable only
	// at the image surface; a mid-lens failure means the construction is
	// unreliable, so fall back.
	probe := types.Ray{
		Wavelength:            wavelength,
		Initial:               types.RayState{Origin: objectPoint, Direction: fwdDir},
		Path:                  path,
		Jones:                 types.NewCircularJones(true),
		AllowSurfaceCrossing:  opts.AllowSurfaceCrossing,
		ExemptApertureSurface: opts.ExemptApertureSurface,
	}
	pres := engine.TraceRay(probe, surfaces, false)
	reachedStop := false
	for i := range pres.Surfaces {
		if pres.Surfaces[i].SurfaceID == stopID {
			hit := pres.Surfaces[i].Position
			if math.Hypot(hit.X-stopCenter.X, hit.Y-stopCenter.Y) > 1e-3 {
				return types.Vec3{}, types.Vec3{}, false
			}
			reachedStop = true
			break
		}
	}
	if !reachedStop {
		return types.Vec3{}, types.Vec3{}, false
	}
	if pres.Error != "" && len(path) >= 2 {
		lastReached := -1
		if len(pres.Surfaces) > 0 {
			lastReached = pres.Surfaces[len(pres.Surfaces)-1].SurfaceID
		}
		if lastReached != path[len(path)-2] {
			return types.Vec3{}, types.Vec3{}, false
		}
	}
	return objectPoint, fwdDir, true
}

// searchBackwardPosition finds the tangent u of the backward ray at the stop
// (direction (0,u,-1) or (u,0,-1)) such that the emergent object-space line
// passes through the target position (height) at the object plane objectZ.
// Returns (u, ok); ok=false when no such direction exists.
func searchBackwardPosition(
	engine *ray.Engine,
	surfaces []types.Surface,
	frontSeq []int,
	stopCenter types.Vec3,
	targetVal, objectZ float64,
	isX bool,
	wavelength float64,
) (float64, bool) {
	posFn := func(u float64) (float64, bool) {
		dir := types.Vec3{X: 0, Y: 0, Z: -1}
		if isX {
			dir.X = u
		} else {
			dir.Y = u
		}
		emPos, emDir, ok := engine.TraceBackward(surfaces, frontSeq, stopCenter, dir, wavelength)
		if !ok || math.Abs(emDir.Z) < 1e-12 {
			return 0, false
		}
		if isX {
			return emPos.X + (objectZ-emPos.Z)/emDir.Z*emDir.X, true
		}
		return emPos.Y + (objectZ-emPos.Z)/emDir.Z*emDir.Y, true
	}

	if math.Abs(targetVal) < 1e-12 {
		return 0, true
	}

	// u = 0 is the on-axis backward ray, which must emerge on the axis.
	v0, ok := posFn(0)
	if !ok {
		return 0, false
	}
	if math.Abs(v0-targetVal) < 1e-9 {
		return 0, true
	}

	// Positive u gives positive position for an on-axis lens; search in the
	// sign direction of the target.
	sign := 1.0
	if targetVal < 0 {
		sign = -1.0
	}

	lo, loVal := 0.0, v0
	step := 0.002
	for mag := step; mag <= 10.0; {
		u := sign * mag
		v, ok := posFn(u)
		if ok {
			if (v-targetVal)*(loVal-targetVal) <= 0 {
				hi := u
				for iter := 0; iter < 60; iter++ {
					mid := (lo + hi) / 2
					mv, mok := posFn(mid)
					if !mok {
						hi = mid
						continue
					}
					if math.Abs(mv-targetVal) < 1e-9 {
						return mid, true
					}
					if (mv-targetVal)*(loVal-targetVal) >= 0 {
						lo, loVal = mid, mv
					} else {
						hi = mid
					}
				}
				return (lo + hi) / 2, true
			}
			lo, loVal = u, v
		}
		mag += step
		step *= 1.5
	}
	return 0, false
}

// searchBackwardTangent finds the tangent u of the backward ray at the stop
// (direction (0,u,-1) or (u,0,-1)) such that the emergent object-space angle in
// that plane equals targetAngle. Returns (u, ok); ok=false when no such
// direction exists (the field angle is beyond the reachable range).
func searchBackwardTangent(
	engine *ray.Engine,
	surfaces []types.Surface,
	frontSeq []int,
	stopCenter types.Vec3,
	targetAngle float64,
	isX bool,
	wavelength float64,
) (float64, bool) {
	angleFn := func(u float64) (float64, bool) {
		dir := types.Vec3{X: 0, Y: 0, Z: -1}
		if isX {
			dir.X = u
		} else {
			dir.Y = u
		}
		_, emDir, ok := engine.TraceBackward(surfaces, frontSeq, stopCenter, dir, wavelength)
		if !ok {
			return 0, false
		}
		if isX {
			return math.Atan2(math.Abs(emDir.X), math.Abs(emDir.Z)), true
		}
		return math.Atan2(math.Abs(emDir.Y), math.Abs(emDir.Z)), true
	}

	mag := math.Abs(targetAngle)
	if mag < 1e-12 {
		return 0, true
	}

	// angleFn returns the magnitude of the emergent angle, but the chief ray's
	// forward field angle carries the opposite sign: the forward ray is -emDir
	// and the front optics are reflection-free (backwardFrontSetup), so u > 0
	// makes the backward ray emerge with emDir.Y > 0 and the forward ray with a
	// negative field angle. Search u on the side whose forward field angle has
	// the target's sign.
	searchDir := -1.0
	if targetAngle < 0 {
		searchDir = 1.0
	}

	// u = 0 is the on-axis backward ray, which must emerge on-axis.
	if a, ok := angleFn(0); !ok || a >= mag {
		return 0, ok
	}

	// Sweep w = |u| outward (angleFn is monotonic in |u| for the centered,
	// reflection-free front) and bisect once the angle reaches the target.
	lo := 0.0
	step := 0.002
	for w := step; w <= 10.0; {
		ang, ok := angleFn(searchDir * w)
		if ok {
			if ang >= mag {
				hi := w
				for iter := 0; iter < 60; iter++ {
					mid := (lo + hi) / 2
					mang, mok := angleFn(searchDir * mid)
					if !mok {
						hi = mid
						continue
					}
					if math.Abs(mang-mag) < 1e-9 {
						return searchDir * mid, true
					}
					if mang < mag {
						lo = mid
					} else {
						hi = mid
					}
				}
				return searchDir * (lo + hi) / 2, true
			}
			lo = w
		}
		w += step
		step *= 1.5
	}
	return 0, false
}

func computeChiefRayAngleGridWithPassThrough(
	system types.System,
	engine *ray.Engine,
	path []int,
	thetaRad, dx, dy float64,
	refSurfaceID int,
	numRays int,
	apertureRadius float64,
	pol types.JonesVector,
	wavelength float64,
	dumpMap bool,
	gridType types.GridType,
	pt *types.PassThroughTarget,
	pupilZ float64,
	vig *types.VignettingDef,
	numRings, numSpokes int,
) Result {
	zStart := -100.0

	ptCoord := pt.Coordinate

	// Preferred: construct the chief ray by backward tracing from the stop,
	// matching the object-space field angle. This avoids the forward origin
	// search, which can overshoot the narrow valid origin window of a small
	// lens. Fall back to the origin search when not applicable.
	var origin types.Vec3
	var rayDir types.Vec3
	if o, d, ok := backwardChiefOrigin(engine, system.Surfaces, path, pt.Surface,
		ptCoord, thetaRad, dx, dy, zStart, wavelength, system.TraceOptions); ok {
		origin = o
		rayDir = d
	} else {
		sinT := math.Sin(thetaRad)
		cosT := math.Cos(thetaRad)
		rayDir = types.Vec3{
			X: sinT * dx,
			Y: sinT * dy,
			Z: cosT,
		}.Normalize()

		origin = solveOriginForTarget(rayDir, zStart, pt.Surface, ptCoord.X, ptCoord.Y,
			path, wavelength, pol, engine, system.Surfaces, pupilZ, system.TraceOptions)
	}

	t := (pupilZ - origin.Z) / rayDir.Z
	pupilCenter := types.Vec3{X: origin.X + t*rayDir.X, Y: origin.Y + t*rayDir.Y, Z: pupilZ}

	// Grid centre on the launch plane: the point whose ray (direction rayDir)
	// passes through the entrance-pupil centre pupilCenter. For this path the
	// chief-ray origin at zStart already has that property.
	gc := raymath.WavefrontGridCenter(pupilCenter, rayDir, zStart)
	pupilCenterX, pupilCenterY := gc.X, gc.Y

	// One grid serves the centroid target, the spot statistics and the output
	// grid_points, so the reported image point stays on the measured centroid.
	cx, cy, grid, statsGrid, effectiveVignetting, heights := centroidGrid(system, engine, path, thetaRad, numRays, apertureRadius,
		pupilCenterX, pupilCenterY, zStart, rayDir, refSurfaceID,
		pol, wavelength, dumpMap, gridType, vig, numRings, numSpokes)

	res := buildResult(engine, system, path, origin, rayDir, refSurfaceID,
		pol, wavelength, cx, cy, apertureRadius, grid, statsGrid, heights, dumpMap)
	res.EffectiveVignetting = effectiveVignetting
	return res
}

// --- pass-through constrained chief ray (height-based) ---

func computeChiefRayHeightGridWithPassThrough(
	system types.System,
	engine *ray.Engine,
	path []int,
	height, dx, dy, objectZ float64,
	refSurfaceID int,
	numRays int,
	apertureRadius float64,
	pol types.JonesVector,
	wavelength float64,
	dumpMap bool,
	gridType types.GridType,
	pt *types.PassThroughTarget,
	vig *types.VignettingDef,
	numRings, numSpokes int,
) Result {
	objectPoint := types.Vec3{X: height * dx, Y: height * dy, Z: objectZ}
	zStart := objectZ + (0.0-objectZ)*0.5
	ptCoord := pt.Coordinate

	// Preferred: construct the chief ray by backward tracing from the stop,
	// matching the emergent object-space line to the object point. Fall back to
	// the forward direction search when not applicable.
	refinedDir := types.Vec3{}
	if op, dir, ok := backwardChiefObjectPoint(engine, system.Surfaces, path,
		pt.Surface, ptCoord, height, dx, dy, objectZ, wavelength, system.TraceOptions); ok {
		objectPoint = op
		refinedDir = dir
	} else {
		targetZ := computeTargetZ(system.Surfaces, pt.Surface)
		baseDir := types.Vec3{
			X: ptCoord.X - objectPoint.X,
			Y: ptCoord.Y - objectPoint.Y,
			Z: targetZ - objectPoint.Z,
		}.Normalize()

		refinedDir = searchDirectionForTarget(objectPoint, pt.Surface, ptCoord.Y, baseDir,
			path, wavelength, pol, engine, system.Surfaces,
			func(sr types.SurfaceResult) float64 { return sr.Position.Y }, system.TraceOptions)

		if math.Abs(ptCoord.X) > 1e-12 {
			refinedDir = searchDirectionForTarget(objectPoint, pt.Surface, ptCoord.X, refinedDir,
				path, wavelength, pol, engine, system.Surfaces,
				func(sr types.SurfaceResult) float64 { return sr.Position.X }, system.TraceOptions)
		}
	}

	cx, cy, grid, heights := tracePupilGridHeights(system, engine, path, numRays, apertureRadius,
		0, 0, zStart, refinedDir, objectPoint,
		refSurfaceID, pol, wavelength, dumpMap, gridType, vig, nil, numRings, numSpokes)

	return buildResult(engine, system, path, objectPoint, refinedDir, refSurfaceID,
		pol, wavelength, cx, cy, apertureRadius, grid, nil, heights, dumpMap)
}

// --- height-based (finite conjugate) ---

func computeChiefRayHeightGrid(
	system types.System,
	engine *ray.Engine,
	path []int,
	height, dx, dy, objectZ float64,
	refSurfaceID int,
	numRays int,
	apertureRadius float64,
	pol types.JonesVector,
	wavelength float64,
	dumpMap bool,
	gridType types.GridType,
	pupilZ float64,
	vig *types.VignettingDef,
	rayDefinition string,
	numRings, numSpokes int,
) Result {
	objectPoint := types.Vec3{X: height * dx, Y: height * dy, Z: objectZ}

	// Estimate pupil plane between object and first surface.
	zStart := objectZ + (0.0-objectZ)*0.5

	// Initial direction estimate: from object toward the optical axis at the pupil plane.
	baseDir := types.Vec3{
		X: -objectPoint.X,
		Y: -objectPoint.Y,
		Z: zStart - objectPoint.Z,
	}.Normalize()

	// Sample grid and get centroid.
	cx, cy, grid, heights := tracePupilGridHeights(system, engine, path, numRays, apertureRadius,
		0, 0, zStart, baseDir, objectPoint,
		refSurfaceID, pol, wavelength, dumpMap, gridType, vig, nil, numRings, numSpokes)

	// Refine the direction so the chief ray passes through the centroid at the
	// reference surface (centroid definition), or take the line through the
	// prescribed pupil point (entrance-pupil centre / vignetting-ellipse
	// centre): for a finite-conjugate field the object-space chief ray is the
	// line from the object point through that pupil-plane point, so no search
	// is involved.
	var refinedDir types.Vec3
	switch rayDefinition {
	case RayDefinitionEntrancePupilCentre, RayDefinitionParaxialEntrancePupil, RayDefinitionVignettingCentre:
		aim := chiefRayAim(rayDefinition, pupilZ, apertureRadius, vig)
		refinedDir = types.Vec3{
			X: aim.X - objectPoint.X,
			Y: aim.Y - objectPoint.Y,
			Z: aim.Z - objectPoint.Z,
		}.Normalize()
	default:
		refinedDir = searchDirectionForTarget(objectPoint, refSurfaceID, cy, baseDir,
			path, wavelength, pol, engine, system.Surfaces,
			func(sr types.SurfaceResult) float64 { return sr.Position.Y }, system.TraceOptions)
	}

	return buildResult(engine, system, path, objectPoint, refinedDir, refSurfaceID,
		pol, wavelength, cx, cy, apertureRadius, grid, nil, heights, dumpMap)
}

// --- binary search helpers ---

// searchOriginForTarget finds the initial origin component (X or Y) on the
// zStart plane such that the ray passes through targetVal at the target
// surface after refraction. base carries the origin's other components: a
// rotationally symmetric system couples the two axes through the surface sag,
// so solving X and Y independently (each with the other at zero) leaves the
// ray off a two-dimensional target.
func searchOriginForTarget(
	dirComp float64,
	rayDir types.Vec3,
	base types.Vec3,
	zStart float64, targetID int, targetVal float64, path []int,
	wavelength float64, pol types.JonesVector,
	engine *ray.Engine, surfaces []types.Surface,
	pupilZ float64,
	isX bool, getPos func(types.SurfaceResult) float64,
	traceOpts ...types.TraceOptions,
) float64 {
	opts := chiefTraceOptions(traceOpts)
	if math.Abs(dirComp) < 1e-12 {
		// The ray does not move along this component, so its value at every
		// downstream plane is its launch value: to land on the target, launch
		// on it. (Returning 0 here silently ignored a pass-through target with
		// a transverse offset on a meridional ray.)
		return targetVal
	}

	// Geometric estimate of the origin component on the zStart plane whose ray
	// passes through the entrance-pupil centre (0,0,pupilZ): vector-based
	// (no tanθ), degrading to the wavefront plane through the pupil at grazing
	// incidence instead of diverging.
	gc := raymath.WavefrontGridCenter(types.Vec3{Z: pupilZ}, rayDir, zStart)
	geoEst := gc.X
	if !isX {
		geoEst = gc.Y
	}

	makeRay := func(originComp float64) types.Ray {
		orig := base
		orig.Z = zStart
		if isX {
			orig.X = originComp
		} else {
			orig.Y = originComp
		}
		return types.Ray{
			Wavelength:            wavelength,
			Initial:               types.RayState{Origin: orig, Direction: rayDir},
			Path:                  path,
			Jones:                 pol,
			AllowSurfaceCrossing:  opts.AllowSurfaceCrossing,
			ExemptApertureSurface: opts.ExemptApertureSurface,
		}
	}

	trace := func(originComp float64) (float64, bool, bool) {
		r := makeRay(originComp)
		res := engine.TraceRay(r, surfaces, false)
		for _, sr := range res.Surfaces {
			if sr.SurfaceID == targetID {
				return getPos(sr), true, false
			}
		}
		if res.Error != "" {
			return math.Inf(1), true, true
		}
		return 0, false, false
	}

	vEst, okEst, clipEst := trace(geoEst)
	if okEst && !clipEst && math.Abs(vEst-targetVal) < 1e-12 {
		return geoEst
	}

	// Find a safe anchor: any origin value where trace succeeds.
	// Try geoEst first; if that clips, walk outward in both directions.
	anchor := geoEst
	var vAnc float64
	found := false

	if okEst && !clipEst {
		vAnc = vEst
		found = true
	} else {
		step := math.Max(math.Abs(geoEst)*0.05, 0.5)
		for s := step; s < 200; s += step {
			if v, ok, clipped := trace(geoEst + s); ok && !clipped {
				anchor = geoEst + s
				vAnc = v
				found = true
				break
			}
			if v, ok, clipped := trace(geoEst - s); ok && !clipped {
				anchor = geoEst - s
				vAnc = v
				found = true
				break
			}
		}
	}

	if !found {
		return geoEst
	}

	if math.Abs(vAnc-targetVal) < 1e-12 {
		return anchor
	}

	sign := 1.0
	if targetVal < vAnc {
		sign = -1.0
	}

	maxV := math.Max(math.Abs(anchor)*2, 20.0)
	if maxV < 5 {
		maxV = 5
	}
	step := maxV / 200
	if step < 0.01 {
		step = 0.01
	}

	// Track the closest reachable valid origin: the landing map is not
	// guaranteed to cover the target (a heavily vignetted field's meridian
	// chief-ray family can land away from the bundle centroid), so the walk
	// keeps the best valid sample as a fallback instead of returning an
	// unvalidated clip-boundary point.
	bestV, bestDist := anchor, math.Abs(vAnc-targetVal)

	v := anchor
	currentVal := vAnc

	for iter := 0; iter < 400; iter++ {
		prevV := v
		prevVal := currentVal

		v += sign * step
		if math.Abs(v) > maxV {
			break
		}

		val, ok, clipped := trace(v)
		if !ok {
			break
		}
		if !clipped {
			if d := math.Abs(val - targetVal); d < bestDist {
				bestV, bestDist = v, d
			}
		}
		currentVal = val

		if clipped || (currentVal-targetVal)*(prevVal-targetVal) <= 0 {
			cand := binarySearchOrigin(math.Min(prevV, v), math.Max(prevV, v),
				targetVal, prevVal, currentVal, trace)
			// Accept the bisection result only when it traces cleanly AND
			// actually converged to the target: against a discontinuous
			// (vignetting-edge) landing map the bisection can exhaust its
			// iterations on the clip boundary and return a point whose ray
			// never reaches the target surface.
			cv, ok2, clip2 := trace(cand)
			if ok2 && !clip2 && math.Abs(cv-targetVal) < 1e-6 {
				return cand
			}
			break
		}
	}

	return bestV
}

// solveOriginForTarget finds the launch-plane origin whose ray passes through
// (targetX, targetY) at the target surface. The axes are solved alternately
// against the full current origin: a rotationally symmetric surface couples
// them through the sag, so solving each with the other at zero leaves the ray
// short of a two-dimensional target (measured 0.2 mm on a 50 mm pupil).
func solveOriginForTarget(
	rayDir types.Vec3, zStart float64, targetID int, targetX, targetY float64,
	path []int, wavelength float64, pol types.JonesVector,
	engine *ray.Engine, surfaces []types.Surface, pupilZ float64,
	traceOpts ...types.TraceOptions,
) types.Vec3 {
	solveX := math.Abs(rayDir.X) > 1e-12 || math.Abs(targetX) > 1e-12
	origin := types.Vec3{Z: zStart}
	origin.Y = searchOriginForTarget(rayDir.Y, rayDir, origin, zStart, targetID, targetY,
		path, wavelength, pol, engine, surfaces, pupilZ, false,
		func(sr types.SurfaceResult) float64 { return sr.Position.Y }, traceOpts...)
	if solveX {
		origin.X = searchOriginForTarget(rayDir.X, rayDir, origin, zStart, targetID, targetX,
			path, wavelength, pol, engine, surfaces, pupilZ, true,
			func(sr types.SurfaceResult) float64 { return sr.Position.X }, traceOpts...)
	}
	for iter := 0; iter < 3; iter++ {
		prevY := origin.Y
		origin.Y = searchOriginForTarget(rayDir.Y, rayDir, origin, zStart, targetID, targetY,
			path, wavelength, pol, engine, surfaces, pupilZ, false,
			func(sr types.SurfaceResult) float64 { return sr.Position.Y }, traceOpts...)
		if solveX {
			origin.X = searchOriginForTarget(rayDir.X, rayDir, origin, zStart, targetID, targetX,
				path, wavelength, pol, engine, surfaces, pupilZ, true,
				func(sr types.SurfaceResult) float64 { return sr.Position.X }, traceOpts...)
		}
		if math.Abs(origin.Y-prevY) < 1e-9 {
			break
		}
	}
	return origin
}

func binarySearchOrigin(lo, hi, targetVal, valLo, valHi float64, trace func(float64) (float64, bool, bool)) float64 {
	for iter := 0; iter < 60; iter++ {
		mid := (lo + hi) / 2
		midVal, ok, _ := trace(mid)
		if !ok {
			return mid
		}
		if math.IsInf(midVal, 1) {
			if math.IsInf(valLo, 1) {
				lo = mid
			} else {
				hi = mid
			}
			continue
		}
		if math.Abs(midVal-targetVal) < 1e-12 {
			return mid
		}
		if (midVal-targetVal)*(valLo-targetVal) >= 0 {
			lo = mid
			valLo = midVal
		} else {
			hi = mid
		}
	}
	return (lo + hi) / 2
}

// searchDirectionForTarget varies the tangent component of the ray direction
// so that the ray passes through targetVal at the target surface.
func searchDirectionForTarget(
	objectPoint types.Vec3, targetID int, targetVal float64,
	baseDir types.Vec3, path []int,
	wavelength float64, pol types.JonesVector,
	engine *ray.Engine, surfaces []types.Surface,
	getPos func(types.SurfaceResult) float64,
	traceOpts ...types.TraceOptions,
) types.Vec3 {
	opts := chiefTraceOptions(traceOpts)
	tanComp := baseDir.Y / baseDir.Z
	useX := math.Abs(baseDir.X) > math.Abs(baseDir.Y)
	if useX {
		tanComp = baseDir.X / baseDir.Z
	} else if math.Abs(baseDir.Y) < 1e-12 {
		return baseDir
	}

	trace := func(tan float64) (float64, bool, bool) {
		dz := 1.0 / math.Sqrt(1+tan*tan)
		dx, dy := 0.0, 0.0
		if useX {
			dx = tan * dz
		} else {
			dy = tan * dz
		}
		dir := types.Vec3{X: dx, Y: dy, Z: dz}.Normalize()
		r := types.Ray{
			Wavelength:            wavelength,
			Initial:               types.RayState{Origin: objectPoint, Direction: dir},
			Path:                  path,
			Jones:                 pol,
			AllowSurfaceCrossing:  opts.AllowSurfaceCrossing,
			ExemptApertureSurface: opts.ExemptApertureSurface,
		}
		res := engine.TraceRay(r, surfaces, false)
		for _, sr := range res.Surfaces {
			if sr.SurfaceID == targetID {
				return getPos(sr), true, false
			}
		}
		if res.Error != "" {
			return math.Inf(1), true, true
		}
		return 0, false, false
	}

	v0, ok0, clip0 := trace(tanComp)
	if ok0 && !clip0 && math.Abs(v0-targetVal) < 1e-12 {
		return baseDir
	}

	// Anchor: trace with tan=0 (direction parallel to axis).
	anchor := 0.0
	vAnc, okAnc, clipAnc := trace(anchor)
	if !okAnc || clipAnc {
		return baseDir
	}
	if math.Abs(vAnc-targetVal) < 1e-12 {
		dz := 1.0
		dir := types.Vec3{X: 0, Y: 0, Z: dz}.Normalize()
		return dir
	}

	sign := 1.0
	if targetVal < vAnc {
		sign = -1.0
	}

	maxV := math.Max(math.Abs(tanComp)*2, 0.5)
	if maxV < 0.5 {
		maxV = 0.5
	}
	step := maxV / 200
	if step < 0.0001 {
		step = 0.0001
	}

	v := anchor
	currentVal := vAnc

	for iter := 0; iter < 400; iter++ {
		prevV := v
		prevVal := currentVal

		v += sign * step
		if math.Abs(v) > maxV {
			break
		}

		val, ok, clipped := trace(v)
		if !ok {
			break
		}
		currentVal = val

		if clipped || (currentVal-targetVal)*(prevVal-targetVal) <= 0 {
			lo, hi := math.Min(prevV, v), math.Max(prevV, v)
			bestTan := binarySearchOrigin(lo, hi, targetVal, prevVal, currentVal, trace)

			dz := 1.0 / math.Sqrt(1+bestTan*bestTan)
			dxBest, dyBest := 0.0, 0.0
			if useX {
				dxBest = bestTan * dz
			} else {
				dyBest = bestTan * dz
			}
			return types.Vec3{X: dxBest, Y: dyBest, Z: dz}.Normalize()
		}
	}

	return baseDir
}

// --- shared helpers ---

// generateGridPoints returns a list of pupil (px, py) sample coordinates
// for the given grid type and aperture radius.
func GenerateGridPoints(numRays int, apertureRadius float64, gridType types.GridType, rings, spokes int) []struct{ X, Y float64 } {
	pts := raymath.PupilGrid(numRays, apertureRadius, gridType, 0, rings, spokes)
	out := make([]struct{ X, Y float64 }, len(pts))
	for i, p := range pts {
		out[i] = struct{ X, Y float64 }{X: p.X, Y: p.Y}
	}
	return out
}

// tracePupilGrid distributes numRays samples in the given grid pattern
// centred on (pupilCenterX, pupilCenterY) at plane zStart. A non-nil vig clips
// the grid to the field's vignetted entrance-pupil ellipse: samples whose
// pupil offset falls outside the ellipse are dropped, so the grid (and with it
// the chief-ray centroid, spot stats and any downstream Huygens/wavefront
// sampling) reflects the vignetted pupil.
func tracePupilGrid(
	system types.System,
	engine *ray.Engine,
	path []int,
	numRays int,
	apertureRadius float64,
	pupilCenterX, pupilCenterY, zStart float64,
	rayDir, rayOrigin types.Vec3,
	refSurfaceID int,
	pol types.JonesVector,
	wavelength float64,
	dumpMap bool,
	gridType types.GridType,
	vig *types.VignettingDef,
	remap *types.VignettingDef,
	numRings, numSpokes int,
) (cx, cy float64, grid []types.GridPoint) {
	cx, cy, grid, _ = tracePupilGridHeights(system, engine, path, numRays, apertureRadius,
		pupilCenterX, pupilCenterY, zStart, rayDir, rayOrigin,
		refSurfaceID, pol, wavelength, dumpMap, gridType, vig, remap, numRings, numSpokes)
	return cx, cy, grid
}

// tracePupilGridHeights is tracePupilGrid with the beam extent it measured as a
// by-product: heights[k] is the largest surface-local radius any grid ray
// reached on system.Surfaces[k], in that slice's order. It is the number
// chief.BeamEnvelope reports (the envelope an aperture is sized to) and the
// number the device's ray kernel reports as hmax, collected here because the
// crossings were already traced — measuring it again would double the ray work.
//
// The surfaces must be precomputed (GlobalToLocal), like every other chief
// measurement that clips on an aperture.
func tracePupilGridHeights(
	system types.System,
	engine *ray.Engine,
	path []int,
	numRays int,
	apertureRadius float64,
	pupilCenterX, pupilCenterY, zStart float64,
	rayDir, rayOrigin types.Vec3,
	refSurfaceID int,
	pol types.JonesVector,
	wavelength float64,
	dumpMap bool,
	gridType types.GridType,
	vig *types.VignettingDef,
	remap *types.VignettingDef,
	numRings, numSpokes int,
) (cx, cy float64, grid []types.GridPoint, heights []float64) {
	var totalWeight float64
	var weightedX, weightedY float64

	isHeightBased := rayOrigin.Z != 0 || rayOrigin.X != 0 || rayOrigin.Y != 0

	// The pupil package's Launch builds the ray launch states and applies the
	// vignetting clip. The OPLLaunch mode projects each parallel angle-field
	// origin onto the wavefront plane through the grid centre: the projection
	// is along rayDir so the ray line (and every surface intersection) is
	// unchanged, while the launch-geometry OPL tilt is removed. Height-based
	// (finite-conjugate) fields launch from the object point instead.
	// The measurement profile can ask for the ellipse to be mapped instead of
	// clipped: the device kernel re-lays its grid over the vignetted ellipse and
	// never drops a point, so a CPU run that reproduces it must do the same.
	if system.Profile.VignettingMap && vig != nil && remap == nil && !vig.IsZero() {
		remap = vig
		vig = nil
	}
	var samples []pupil.Sample
	if isHeightBased {
		samples = pupil.Launch(pupil.LaunchSpec{
			NumRings:       numRings,
			NumSpokes:      numSpokes,
			NumRays:        numRays,
			GridType:       gridType,
			RotationOffset: 0,
			OuterRim:       system.Profile.OuterRim,
			ApertureRadius: apertureRadius,
			RayDir:         rayDir,
			CentreX:        pupilCenterX,
			CentreY:        pupilCenterY,
			ZStart:         zStart,
			OPLMode:        pupil.OPLLaunch,
			Vig:            vig,
			Remap:          remap,
			HeightOrigin:   &rayOrigin,
			TraceOptions:   system.TraceOptions,
			StopGrid:       pupil.StopGridFor(system.Surfaces, physicalStopGridID(system), engine, wavelength),
		})
	} else {
		samples = pupil.Launch(pupil.LaunchSpec{
			NumRings:       numRings,
			NumSpokes:      numSpokes,
			NumRays:        numRays,
			GridType:       gridType,
			RotationOffset: 0,
			OuterRim:       system.Profile.OuterRim,
			ApertureRadius: apertureRadius,
			RayDir:         rayDir,
			CentreX:        pupilCenterX,
			CentreY:        pupilCenterY,
			ZStart:         zStart,
			OPLMode:        pupil.OPLLaunch,
			Vig:            vig,
			Remap:          remap,
			TraceOptions:   system.TraceOptions,
			StopGrid:       pupil.StopGridFor(system.Surfaces, physicalStopGridID(system), engine, wavelength),
		})
	}
	pupil.Trace(engine, path, system.Surfaces, samples, wavelength, pol, system.GridWorkers)

	heights = make([]float64, len(system.Surfaces))
	surfaceIndex := make(map[int]int, len(system.Surfaces))
	for k := range system.Surfaces {
		surfaceIndex[system.Surfaces[k].ID] = k
	}
	surfacePrecomputed := len(system.Surfaces) > 0 &&
		system.Surfaces[0].GlobalToLocal != (types.Mat4{})

	// One backing slice for every image point keeps the GridPoint's *float64
	// fields from allocating two tiny objects per ray; the pointers stay valid
	// because this slice is never resized.
	grid = make([]types.GridPoint, 0, len(samples))
	coords := make([]float64, 2*len(samples))
	coordNext := 0

	for _, s := range samples {
		px := pupilCenterX + s.PupilX
		py := pupilCenterY + s.PupilY

		if s.OK {
			for _, sr := range s.Surfaces {
				k, known := surfaceIndex[sr.SurfaceID]
				if !known {
					continue
				}
				x, y := sr.Position.X, sr.Position.Y
				if surfacePrecomputed {
					p := system.Surfaces[k].GlobalToLocal.MultiplyPoint(sr.Position)
					x, y = p.X, p.Y
				}
				if e := math.Hypot(x, y); e > heights[k] {
					heights[k] = e
				}
			}
		}
		if !s.OK {
			failed := 0
			if n := len(s.Surfaces); n > 0 {
				failed = s.Surfaces[n-1].SurfaceID
			}
			grid = append(grid, types.GridPoint{
				PupilX: px, PupilY: py,
				ImageX: nil, ImageY: nil, Intensity: 0,
				ErrorCode: s.ErrorCode, ErrorSurface: failed,
				Origin: s.Origin, Direction: s.Dir,
			})
			continue
		}
		for _, sr := range s.Surfaces {
			if sr.SurfaceID == refSurfaceID {
				weight := (sr.IntensityS + sr.IntensityP) / 2.0

				totalWeight += weight
				weightedX += sr.Position.X * weight
				weightedY += sr.Position.Y * weight
				var imageX, imageY *float64
				if coordNext+2 <= len(coords) {
					coords[coordNext] = sr.Position.X
					coords[coordNext+1] = sr.Position.Y
					imageX = &coords[coordNext]
					imageY = &coords[coordNext+1]
					coordNext += 2
				} else {
					fx, fy := sr.Position.X, sr.Position.Y
					imageX, imageY = &fx, &fy
				}
				grid = append(grid, types.GridPoint{
					PupilX: px, PupilY: py,
					ImageX: imageX, ImageY: imageY, Intensity: weight,
					OPL:    s.OPL,
					Origin: s.Origin, Direction: s.Dir,
				})
			}
		}
	}

	if totalWeight > 0 {
		cx = weightedX / totalWeight
		cy = weightedY / totalWeight
	}
	pupil.Release(samples)
	return
}

func computeSpotStats(grid []types.GridPoint) *types.SpotStats {
	s := &types.SpotStats{
		MinX: 1e18,
		MinY: 1e18,
		MaxX: -1e18,
		MaxY: -1e18,
	}

	// Measure the RMS about the grid's own equal-weight centroid — the same
	// reference the DLS merit's spot_rms uses — so chief-reported spot
	// statistics and optimizer-internal spot values stay comparable even for
	// vignetted off-axis fields where the meridian chief ray lands away from
	// the bundle centroid. Two passes over the grid avoid allocating a
	// temporary coordinate slice per field/wavelength.
	type missKey struct {
		code    string
		surface int
	}
	misses := make(map[missKey]int)
	var sumX, sumY float64
	for i := range grid {
		gp := &grid[i]
		s.TotalRays++
		if gp.ImageX == nil || gp.ImageY == nil {
			s.MissedRays++
			misses[missKey{code: gp.ErrorCode, surface: gp.ErrorSurface}]++
			continue
		}
		s.TracedRays++
		x, y := *gp.ImageX, *gp.ImageY
		sumX += x
		sumY += y
		if x < s.MinX {
			s.MinX = x
		}
		if x > s.MaxX {
			s.MaxX = x
		}
		if y < s.MinY {
			s.MinY = y
		}
		if y > s.MaxY {
			s.MaxY = y
		}
	}
	if len(misses) > 0 {
		s.MissedDetails = make([]types.SpotMissCause, 0, len(misses))
		for k, n := range misses {
			s.MissedDetails = append(s.MissedDetails, types.SpotMissCause{
				ErrorCode: k.code, Surface: k.surface, Count: n,
			})
		}
		sort.Slice(s.MissedDetails, func(i, j int) bool {
			if s.MissedDetails[i].Count != s.MissedDetails[j].Count {
				return s.MissedDetails[i].Count > s.MissedDetails[j].Count
			}
			if s.MissedDetails[i].ErrorCode != s.MissedDetails[j].ErrorCode {
				return s.MissedDetails[i].ErrorCode < s.MissedDetails[j].ErrorCode
			}
			return s.MissedDetails[i].Surface < s.MissedDetails[j].Surface
		})
	}
	if s.TracedRays == 0 {
		return s
	}
	n := float64(s.TracedRays)
	cx := sumX / n
	cy := sumY / n
	s.Centroid = types.Vec3{X: cx, Y: cy}

	var sumSqX, sumSqY float64
	for i := range grid {
		gp := &grid[i]
		if gp.ImageX == nil || gp.ImageY == nil {
			continue
		}
		dx := *gp.ImageX - cx
		dy := *gp.ImageY - cy
		sumSqX += dx * dx
		sumSqY += dy * dy
	}
	s.RMS_X = math.Sqrt(sumSqX / n)
	s.RMS_Y = math.Sqrt(sumSqY / n)
	s.RMS_R = math.Sqrt((sumSqX + sumSqY) / n)
	return s
}

func computeWavelengthStats(
	engine *ray.Engine,
	system types.System,
	chief types.Ray,
	refSurfaceID int,
	pol types.JonesVector,
	grid []types.GridPoint,
	wavelengths []float64,
) []types.WavelengthStats {
	type wlResult struct {
		index  int
		stats  types.SpotStats
		height float64
	}
	ch := make(chan wlResult, len(wavelengths))
	var wg sync.WaitGroup

	for i, wl := range wavelengths {
		wg.Add(1)
		go func(i int, wl float64) {
			defer wg.Done()
			traced := make([]types.GridPoint, 0, len(grid))
			coords := make([]float64, 2*len(grid))
			coordNext := 0
			idx := pupil.IndexByMaterial(engine, system.Surfaces, wl)
			// Reuse one surface slab for every grid ray of this wavelength: the
			// grid is the hot path of a spot-statistics run, and a fresh slice
			// per ray dominated the heap profile (55 GB over 10 000 samples).
			buf := make([]types.SurfaceResult, 0, len(chief.Path))

			for _, gp := range grid {
				r := types.Ray{
					Wavelength:            wl,
					Initial:               types.RayState{Origin: gp.Origin, Direction: gp.Direction},
					Path:                  chief.Path,
					Jones:                 pol,
					IndexByMaterial:       idx,
					AllowSurfaceCrossing:  system.TraceOptions.AllowSurfaceCrossing,
					ExemptApertureSurface: system.TraceOptions.ExemptApertureSurface,
				}
				surfaces, errCode := engine.TraceRayInto(r, system.Surfaces, false, buf)
				buf = surfaces[:0]
				if errCode != "" {
					traced = append(traced, types.GridPoint{
						PupilX: gp.PupilX, PupilY: gp.PupilY,
						ImageX: nil, ImageY: nil, Intensity: 0,
					})
					continue
				}
				for _, sr := range surfaces {
					if sr.SurfaceID == refSurfaceID {
						weight := (sr.IntensityS + sr.IntensityP) / 2.0
						var imageX, imageY *float64
						if coordNext+2 <= len(coords) {
							coords[coordNext] = sr.Position.X
							coords[coordNext+1] = sr.Position.Y
							imageX = &coords[coordNext]
							imageY = &coords[coordNext+1]
							coordNext += 2
						} else {
							fx, fy := sr.Position.X, sr.Position.Y
							imageX, imageY = &fx, &fy
						}
						traced = append(traced, types.GridPoint{
							PupilX: gp.PupilX, PupilY: gp.PupilY,
							ImageX: imageX, ImageY: imageY, Intensity: weight,
						})
						break
					}
				}
			}
			ss := computeSpotStats(traced)
			// Chief-ray height at this wavelength: the same launch geometry,
			// traced through the same path. It is the lateral-colour reference
			// the grid centroid approximates, and avoids inventing a re-aim.
			height := ss.Centroid.Y
			cr := chief
			cr.Wavelength = wl
			cr.Jones = pol
			// The chief ray may carry the reference trace's shared index map;
			// keeping it would trace every wavelength with the reference
			// indices and erase lateral colour.
			cr.IndexByMaterial = nil
			if tr := engine.TraceRay(cr, system.Surfaces, false); tr.Error == "" {
				for _, sr := range tr.Surfaces {
					if sr.SurfaceID == refSurfaceID {
						height = sr.Position.Y
						break
					}
				}
			}
			ch <- wlResult{i, *ss, height}
		}(i, wl)
	}
	wg.Wait()
	close(ch)

	stats := make([]types.WavelengthStats, len(wavelengths))
	for r := range ch {
		stats[r.index] = types.WavelengthStats{Value: wavelengths[r.index], SpotStats: r.stats, ChiefHeight: r.height}
	}
	return stats
}

func buildResult(
	engine *ray.Engine, system types.System,
	path []int,
	origin, rayDir types.Vec3,
	refSurfaceID int,
	pol types.JonesVector,
	wavelength float64,
	cx, cy, apertureRadius float64,
	grid, statsGrid []types.GridPoint,
	heights []float64,
	dumpMap bool,
) Result {
	chiefRay := types.Ray{
		Wavelength:            wavelength,
		Initial:               types.RayState{Origin: origin, Direction: rayDir},
		Path:                  path,
		Jones:                 pol,
		Lenient:               true,
		AllowSurfaceCrossing:  system.TraceOptions.AllowSurfaceCrossing,
		ExemptApertureSurface: system.TraceOptions.ExemptApertureSurface,
	}

	// Trace chief ray for actual image height. The engine reuses its result
	// buffer here: the hit is read below and the layout is not retained.
	chiefReached := false
	if tr := engine.TraceRayReuse(chiefRay, system.Surfaces); tr.Error == "" {
		for _, sr := range tr.Surfaces {
			if sr.SurfaceID == refSurfaceID {
				cx = sr.Position.X
				cy = sr.Position.Y
				chiefReached = true
			}
		}
	}

	sg := statsGrid
	if sg == nil {
		sg = grid
	}
	res := Result{
		ChiefRayReached: chiefReached,
		ImageHeight:     types.Vec3{X: cx, Y: cy},
		EntrancePupil:   &types.Pupil{Radius: apertureRadius},
		ChiefRay:        chiefRay,
		GridPoints:      grid,
		BeamHeights:     heights,
	}
	// The prescribed-pupil survival: the full grid, never the reduced one the
	// spot statistics may use. Counted here so every caller reports the same
	// number for the same grid (computeSpotStats uses the same predicate).
	for i := range grid {
		res.PrescribedTotal++
		if grid[i].ImageX != nil && grid[i].ImageY != nil {
			res.PrescribedTraced++
		}
	}
	if len(sg) > 0 {
		res.SpotStats = computeSpotStats(sg)
	}
	return res
}

// uniqueFanWavelengths returns the positive, deduplicated and sorted
// wavelengths for a multi-wavelength ray fan.
func uniqueFanWavelengths(wavelengths []float64) []float64 {
	var out []float64
	for _, wl := range wavelengths {
		if wl <= 0 {
			continue
		}
		dup := false
		for _, have := range out {
			if math.Abs(have-wl) <= 1e-12 {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, wl)
		}
	}
	sort.Float64s(out)
	return out
}

func computeRayFan(
	engine *ray.Engine, system types.System,
	path []int,
	origin, rayDir types.Vec3,
	refSurfaceID int,
	pol types.JonesVector,
	wavelength float64,
	apertureRadius float64,
	pupilZ float64,
	angles []float64,
	numFan int,
) *types.RayFan {
	if numFan <= 0 {
		numFan = 256
	}

	zStart := origin.Z

	// Fan rays sample the entrance pupil: scan positions are offset from the
	// pupil center, which is the point at zStart where a ray parallel to the
	// chief ray crosses the stop. Without this offset, off-axis fields would
	// start fan rays near the axis and miss the lens aperture entirely.
	rayDirN := rayDir.Normalize()
	pupilCenter := raymath.WavefrontGridCenter(types.Vec3{Z: pupilZ}, rayDirN, zStart)
	pupilCenterX, pupilCenterY := pupilCenter.X, pupilCenter.Y

	// Chief ray image point
	chiefRay := types.Ray{
		Wavelength:            wavelength,
		Initial:               types.RayState{Origin: origin, Direction: rayDir},
		Path:                  path,
		Jones:                 pol,
		Lenient:               true,
		AllowSurfaceCrossing:  system.TraceOptions.AllowSurfaceCrossing,
		ExemptApertureSurface: system.TraceOptions.ExemptApertureSurface,
	}
	var chiefX, chiefY float64
	if tr := engine.TraceRay(chiefRay, system.Surfaces, false); tr.Error == "" {
		for _, sr := range tr.Surfaces {
			if sr.SurfaceID == refSurfaceID {
				chiefX = sr.Position.X
				chiefY = sr.Position.Y
			}
		}
	}

	traceOne := func(px, py, cosA, sinA float64) (types.FanPoint, bool) {
		rDir := rayDir
		rOrg := raymath.ProjectOntoWavefront(
			types.Vec3{X: pupilCenterX + px, Y: pupilCenterY + py, Z: zStart},
			types.Vec3{X: pupilCenterX, Y: pupilCenterY, Z: zStart}, rayDir)
		r := types.Ray{
			Wavelength:            wavelength,
			Initial:               types.RayState{Origin: rOrg, Direction: rDir},
			Path:                  path,
			Jones:                 pol,
			Lenient:               true,
			AllowSurfaceCrossing:  system.TraceOptions.AllowSurfaceCrossing,
			ExemptApertureSurface: system.TraceOptions.ExemptApertureSurface,
		}
		tr := engine.TraceRay(r, system.Surfaces, false)
		if tr.Error != "" {
			return types.FanPoint{}, false
		}
		for _, sr := range tr.Surfaces {
			switch sr.ErrorCode {
			case string(ray.ErrApertureStop), string(ray.ErrMissedSurface), string(ray.ErrTIR):
				return types.FanPoint{}, false
			}
		}
		fp := types.FanPoint{
			PupilX: px,
			PupilY: py,
		}
		for _, sr := range tr.Surfaces {
			if sr.SurfaceID == refSurfaceID {
				fp.EX = sr.Position.X - chiefX
				fp.EY = sr.Position.Y - chiefY
				fp.Long = longitudinalAberration(sr, cosA, sinA)
			}
		}
		fp.Path = tr.Surfaces
		return fp, true
	}

	fan := &types.RayFan{}

	type fanResult struct {
		points       []types.FanPoint
		isMeridional bool
		isSagittal   bool
	}
	results := make([]fanResult, len(angles))
	var wg sync.WaitGroup
	workers := runtime.NumCPU()
	if workers > len(angles) {
		workers = len(angles)
	}
	if workers < 1 {
		workers = 1
	}
	jobCh := make(chan int)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ai := range jobCh {
				angleDeg := angles[ai]
				rad := raymath.DegToRad(angleDeg)
				cosA := math.Cos(rad)
				sinA := math.Sin(rad)

				points := make([]types.FanPoint, 0, numFan)
				for k := 0; k < numFan; k++ {
					t := -apertureRadius + (float64(k)+0.5)*2.0*apertureRadius/float64(numFan)
					px := t * cosA
					py := t * sinA
					fp, ok := traceOne(px, py, cosA, sinA)
					if !ok {
						continue
					}
					points = append(points, fp)
				}
				results[ai] = fanResult{
					points:       points,
					isMeridional: math.Abs(angleDeg-90) < 1e-9,
					isSagittal:   math.Abs(angleDeg) < 1e-9,
				}
			}
		}()
	}
	for i := range angles {
		jobCh <- i
	}
	close(jobCh)
	wg.Wait()

	for i, res := range results {
		switch {
		case res.isMeridional:
			fan.Meridional = res.points
		case res.isSagittal:
			fan.Sagittal = res.points
		default:
			fan.Rotated = append(fan.Rotated, types.RotatedFan{
				AngleDeg: angles[i],
				Points:   res.points,
			})
		}
	}

	if len(fan.Meridional) == 0 && len(fan.Sagittal) == 0 && len(fan.Rotated) == 0 {
		return nil
	}
	return fan
}

// longitudinalAberration returns the axial distance from the reference
// surface (sr.Position.Z) to where the ray's lateral offset along the fan
// scan axis (cosA, sinA) becomes zero. For a meridional fan (cosA=0, sinA=1)
// this is the Z-axis crossing in Y; for a sagittal fan (cosA=1, sinA=0) the
// crossing in X. A positive value means the ray focuses beyond the reference
// surface.
func longitudinalAberration(sr types.SurfaceResult, cosA, sinA float64) float64 {
	u := sr.Position.X*cosA + sr.Position.Y*sinA
	du := sr.Direction.X*cosA + sr.Direction.Y*sinA
	if math.Abs(du) < 1e-12 {
		return 0
	}
	t := -u / du
	return (sr.Position.Z + t*sr.Direction.Z) - sr.Position.Z
}

func computeStopZ(surfaces []types.Surface, stopID int) float64 {
	return surface.ComputeStopZ(surfaces, stopID)
}

func computeTargetZ(surfaces []types.Surface, targetID int) float64 {
	for _, s := range surfaces {
		if s.ID == targetID {
			return s.PhysicalZ
		}
	}
	return 0
}

// imageHeightForAngle returns the projected centroid (dx*cx + dy*cy) at the
// reference surface for a given field angle (degrees).  Uses a full grid trace
// with the given numRays.
func imageHeightForAngle(
	system types.System,
	engine *ray.Engine,
	angleDeg, dx, dy float64,
	refSurfaceID int,
	numRays int,
	apertureRadius float64,
	pol types.JonesVector,
	wavelength float64,
	gridType types.GridType,
	vig *types.VignettingDef,
	pupilZ float64,
	rayDefinition string,
	numRings, numSpokes int,
) (float64, bool) {
	thetaRad := raymath.DegToRad(angleDeg)
	sinT := math.Sin(thetaRad)
	cosT := math.Cos(thetaRad)
	zStart := -100.0
	rayDir := types.Vec3{X: sinT * dx, Y: sinT * dy, Z: cosT}.Normalize()

	// A field's image height is the height of its chief ray at the reference
	// surface under the active definition: the projected centroid (a centroid
	// chief ray is solved onto exactly that point), or the prescribed-pupil
	// chief ray's own hit.
	//
	// The prescribed branch answers both the height and the reach from that one
	// ray. It used to trace the whole pupil grid first, only to ask whether any
	// ray reached, but the height is the chief's hit and its reach is the reach
	// the branch answers with anyway: the grid cannot make this branch return a
	// value the chief does not, so the trace was four grids per aim - the seed
	// confirmation's dominant cost (docs/seed-gpu-parity.md). A field whose
	// bundle dies entirely is still rejected, by the grid's own ray verdict after
	// the aim instead of by its absence here.
	switch rayDefinition {
	case RayDefinitionEntrancePupilCentre, RayDefinitionParaxialEntrancePupil, RayDefinitionVignettingCentre:
		origin := raymath.WavefrontGridCenter(chiefRayAim(rayDefinition, pupilZ, apertureRadius, vig), rayDir, zStart)
		tr := engine.TraceRayReuse(types.Ray{
			Wavelength:            wavelength,
			Initial:               types.RayState{Origin: origin, Direction: rayDir},
			Path:                  dls.BuildPath(system.Surfaces),
			Jones:                 pol,
			Lenient:               true,
			AllowSurfaceCrossing:  system.TraceOptions.AllowSurfaceCrossing,
			ExemptApertureSurface: system.TraceOptions.ExemptApertureSurface,
		}, system.Surfaces)
		if tr.Error != "" {
			return 0, false
		}
		for _, sr := range tr.Surfaces {
			if sr.SurfaceID == refSurfaceID {
				return sr.Position.X*dx + sr.Position.Y*dy, true
			}
		}
		return 0, false
	}

	gc := raymath.WavefrontGridCenter(types.Vec3{Z: pupilZ}, rayDir, zStart)
	pupilCenterX, pupilCenterY := gc.X, gc.Y
	cx, cy, grid := tracePupilGrid(system, engine, dls.BuildPath(system.Surfaces), numRays, apertureRadius,
		pupilCenterX, pupilCenterY, zStart, rayDir, types.Vec3{},
		refSurfaceID, pol, wavelength, false, gridType, vig, nil, numRings, numSpokes)
	for _, gp := range grid {
		if gp.ImageX != nil {
			return cx*dx + cy*dy, true
		}
	}
	return 0, false
}

// searchAngleForImageHeight resolves an image_height field: it finds the field
// angle (degrees) whose chief ray's image height (dx*cx + dy*cy of the centroid,
// or of the prescribed-pupil chief ray) at the reference surface equals targetY.
//
// The inversion can fail. The requested height may lie beyond the field's
// traceable range (the beam clips at the stop or a surface aperture as the angle
// grows), and the height function is not necessarily monotone or even
// continuous: the traced chief ray can switch branch, leaving a step where no
// angle delivers the request. The returned FieldSolution reports that, and the
// angle it then carries is the closest reachable field — the probed angle whose
// delivered height comes nearest the request — never 0, which would silently
// substitute the on-axis field for the declared one (see CheckFieldResolution
// for the reporting side and the optimiser's freeze for the search side).
// aimFieldAngle reproduces the device ray kernel's field aim on the CPU: start
// at the paraxial angle and rescale the direction until the chief lands on the
// declared image height (four steps, 0.2 % convergence, giving up when the chief
// stops reaching the reference surface). The returned FieldSolution reports the
// angle it settled on and the height that angle delivers; Resolved reports
// whether the aim converged, which is the CPU's analogue of the kernel's aim
// failing (the kernel then leaves the field at the asked direction).
func aimFieldAngle(
	system types.System,
	engine *ray.Engine,
	targetH, startAngleDeg, dx, dy float64,
	refSurfaceID int,
	numRays int,
	apertureRadius float64,
	pol types.JonesVector,
	wavelength float64,
	gridType types.GridType,
	vig *types.VignettingDef,
	pupilZ float64,
	rayDefinition string,
	numRings, numSpokes int,
) FieldSolution {
	angle := startAngleDeg
	heightAt := func(deg float64) (float64, bool) {
		return imageHeightForAngle(system, engine, deg, dx, dy, refSurfaceID, numRays, apertureRadius,
			pol, wavelength, gridType, vig, pupilZ, rayDefinition, numRings, numSpokes)
	}
	converged := false
	for it := 0; it < 4; it++ {
		y, ok := heightAt(angle)
		if !ok || math.Abs(y) < 1e-4 {
			break
		}
		if e := math.Abs(math.Abs(y) - targetH); e <= 0.002*targetH {
			converged = true
			break
		}
		// The kernel scales the direction's transverse component by target/chief
		// height, which is a scaling of tan(angle).
		tan := math.Tan(raymath.DegToRad(angle)) * (targetH / y)
		if math.IsNaN(tan) || math.IsInf(tan, 0) {
			break
		}
		next := raymath.RadToDeg(math.Atan(tan))
		if !(math.Abs(next) >= 0.02 && math.Abs(next) <= 50) {
			break
		}
		if _, ok := heightAt(next); !ok {
			break
		}
		angle = next
	}
	reached, _ := heightAt(angle)
	return FieldSolution{
		AngleDeg:  angle,
		Requested: targetH,
		Reached:   math.Abs(reached),
		Resolved:  converged,
	}
}

func searchAngleForImageHeight(
	system types.System,
	engine *ray.Engine,
	targetY, dx, dy float64,
	refSurfaceID int,
	numRays int,
	apertureRadius float64,
	pol types.JonesVector,
	wavelength float64,
	gridType types.GridType,
	passThrough *types.PassThroughTarget,
	vig *types.VignettingDef,
	pupilZ float64,
	rayDefinition string,
	numRings, numSpokes int,
) FieldSolution {
	heightFn := func(angleDeg float64) (float64, bool) {
		if passThrough != nil && passThrough.Surface > 0 {
			y, ok := imageHeightForAnglePT(system, engine, angleDeg, dx, dy, refSurfaceID, pol, wavelength, passThrough, pupilZ)
			return y, ok
		}
		return imageHeightForAngle(system, engine, angleDeg, dx, dy, refSurfaceID, numRays, apertureRadius, pol, wavelength, gridType, vig, pupilZ, rayDefinition, numRings, numSpokes)
	}

	// Bracket search: start with 0–15° and expand as needed. The target may be
	// signed (negative image heights are valid fields); the traced image heights
	// carry the field sign (angle θ lands at +height for direction dy>0), so the
	// bracket and bisection compare magnitudes and the sign of targetY is applied
	// to the recovered angle.
	mag := math.Abs
	sgn := 1.0
	if targetY < 0 {
		sgn = -1.0
	}
	targetMag := mag(targetY)

	// bestDeg/bestHeight track the probed angle whose delivered height comes
	// closest to the request: the closest reachable field, reported when the
	// request cannot be met. A probe whose beam no longer reaches the reference
	// surface is not a candidate.
	bestDeg, bestHeight := 0.0, 0.0
	bestErr, bestSet := math.Inf(1), false
	probe := func(angleDeg float64) (float64, bool) {
		y, ok := heightFn(angleDeg)
		if !ok {
			return y, false
		}
		if e := mag(mag(y) - targetMag); !bestSet || e < bestErr {
			bestDeg, bestHeight, bestErr, bestSet = angleDeg, y, e, true
		}
		return y, true
	}
	// closest reports the request as unresolved, carrying the closest reachable
	// field rather than folding onto the axis.
	closest := func() FieldSolution {
		return FieldSolution{
			AngleDeg:  sgn * mag(bestDeg),
			Requested: targetMag,
			Reached:   mag(bestHeight),
		}
	}

	loDeg, hiDeg := 0.0, 15.0
	yLo, okLo := probe(loDeg)
	yHi, okHi := probe(hiDeg)
	aLo, aHi := mag(yLo), mag(yHi)

	for iter := 0; iter < 25; iter++ {
		if okLo && okHi && aLo <= targetMag && targetMag <= aHi {
			break
		}
		if hiDeg > 70 {
			hiDeg = 70
			yHi, okHi = probe(hiDeg)
			aHi = mag(yHi)
		}
		if !okLo || aLo > targetMag {
			loDeg -= 3.0
			if loDeg < -80 {
				return closest()
			}
			yLo, okLo = probe(loDeg)
			aLo = mag(yLo)
		} else if !okHi {
			hiDeg = (loDeg + hiDeg) / 2
			if math.Abs(hiDeg-loDeg) < 1e-12 {
				return closest()
			}
			yHi, okHi = probe(hiDeg)
			aHi = mag(yHi)
		} else if aHi < targetMag {
			hiDeg += 3.0
			if hiDeg > 80 {
				return closest()
			}
			yHi, okHi = probe(hiDeg)
			aHi = mag(yHi)
		} else {
			break
		}
	}

	if !okLo || !okHi || aLo > targetMag || aHi < targetMag {
		return closest()
	}

	solved := FieldSolution{Requested: targetMag, Resolved: true}
	for iter := 0; iter < 40; iter++ {
		midDeg := (loDeg + hiDeg) / 2
		yMid, ok := probe(midDeg)
		if !ok {
			if math.Abs(midDeg-loDeg) > math.Abs(hiDeg-midDeg) {
				loDeg = midDeg
			} else {
				hiDeg = midDeg
			}
			continue
		}
		aMid := mag(yMid)
		if math.Abs(aMid-targetMag) < 1e-12 {
			solved.AngleDeg = sgn * midDeg
			solved.Reached = aMid
			return solved
		}
		if aMid < targetMag {
			loDeg = midDeg
		} else {
			hiDeg = midDeg
		}
		if math.Abs(hiDeg-loDeg) < 1e-12 {
			break
		}
	}

	// Verify the bracket's result against the height it actually delivers. A
	// bracket can also stop on a step of the height function, where the
	// bisection converges but the request is only delivered on the far side of
	// the step; a probe that does deliver it is a solution, and reporting the
	// step itself would hand back a field the document did not declare.
	solved.AngleDeg = sgn * (loDeg + hiDeg) / 2
	y, ok := heightFn(solved.AngleDeg)
	if ok && math.Abs(mag(y)-targetMag) <= ImageHeightTol(targetMag) {
		solved.Reached = mag(y)
		return solved
	}
	if bestSet && bestErr <= ImageHeightTol(targetMag) {
		return FieldSolution{
			AngleDeg:  sgn * mag(bestDeg),
			Requested: targetMag,
			Reached:   mag(bestHeight),
			Resolved:  true,
		}
	}
	return closest()
}

// ImageHeightTol is the image-height resolution tolerance: a solved angle is
// accepted when the height it delivers comes within this fraction of the
// request. The bisection converges to 1e-12 deg, so a smooth crossing passes
// with orders of magnitude to spare, and the fraction is loose enough to absorb
// the resolution-limited plateaus the traced height shows near a branch switch
// (0.013% measured on samples/multi-config-zoom-input.yaml) while still rejecting the
// switch itself, where the delivered height is off by tens of percent.
//
// It is exported because the optimiser resolves image-height fields with its
// own probe (through the entrance pupil, internal/optimize) and must accept
// exactly the fields this package accepts: `chief` telling a document its field
// is unreachable while a solve quietly works it anyway is the disagreement the
// resolution report exists to prevent.
func ImageHeightTol(targetMag float64) float64 {
	return math.Max(1e-6, 0.01*targetMag)
}

// imageHeightForAnglePT returns the image height (projected onto the field
// direction) at the reference surface for a ray at the given field angle, using
// pass_through to ensure the ray passes through the stop center. This is more
// accurate than the paraxial pupil approximation used by imageHeightForAngle
// when the entrance pupil differs from the physical stop.
func imageHeightForAnglePT(
	system types.System,
	engine *ray.Engine,
	angleDeg, dx, dy float64,
	refSurfaceID int,
	pol types.JonesVector,
	wavelength float64,
	pt *types.PassThroughTarget,
	pupilZ float64,
) (float64, bool) {
	thetaRad := raymath.DegToRad(angleDeg)
	zStart := -100.0
	path := dls.BuildPath(system.Surfaces)

	// Prefer the same robust backward-from-stop construction as the actual chief
	// ray; fall back to the forward origin search. This keeps the image-height
	// probe consistent with the chief -- the forward search can fail on steep or
	// folded fields where the backward trace succeeds.
	var origin, rayDir types.Vec3
	if o, d, ok := backwardChiefOrigin(engine, system.Surfaces, path, pt.Surface,
		pt.Coordinate, thetaRad, dx, dy, zStart, wavelength, system.TraceOptions); ok {
		origin, rayDir = o, d
	} else {
		rayDir = types.Vec3{X: math.Sin(thetaRad) * dx, Y: math.Sin(thetaRad) * dy, Z: math.Cos(thetaRad)}.Normalize()

		origin = solveOriginForTarget(rayDir, zStart, pt.Surface, pt.Coordinate.X, pt.Coordinate.Y,
			path, wavelength, pol, engine, system.Surfaces, pupilZ, system.TraceOptions)
	}

	// Trace Lenient like the actual chief ray: a steep field may graze a surface
	// aperture near the edge of the image circle (the chief tolerates that and
	// still reaches the image), so do not fail the probe on a minor clip.
	ray := types.Ray{
		Wavelength:            wavelength,
		Initial:               types.RayState{Origin: origin, Direction: rayDir},
		Path:                  path,
		Jones:                 pol,
		Lenient:               true,
		AllowSurfaceCrossing:  system.TraceOptions.AllowSurfaceCrossing,
		ExemptApertureSurface: system.TraceOptions.ExemptApertureSurface,
	}

	traceResult := engine.TraceRay(ray, system.Surfaces, false)

	for _, sr := range traceResult.Surfaces {
		if sr.SurfaceID == refSurfaceID {
			if math.IsNaN(sr.Position.Y) || math.IsInf(sr.Position.Y, 0) {
				return 0, false
			}
			if math.IsNaN(sr.Position.X) || math.IsInf(sr.Position.X, 0) {
				return 0, false
			}
			return sr.Position.X*dx + sr.Position.Y*dy, true
		}
	}
	return 0, false
}
