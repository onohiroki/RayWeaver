package importer

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/onohiroki/rayweaver/internal/types"
)

// RayOptics .roa files are json_tricks dumps: objects carry
// {"__instance_type__": ["module", "Class"], "attributes": {...}} and numpy
// arrays are wrapped as {"__ndarray__": [...], "dtype": ..., "shape": [...]}.
// Like Optiland's JSON, json_tricks writes bare Infinity/NaN tokens (for
// example in the specsheet), so the same token-quoting pass and optiFloat
// decoder are used before unmarshalling.
//
// Only the prescription and optical-specification fields are read:
// optical_model.attributes.{seq_model, optical_spec, system_spec,
// profile_dict}. Derived sections (parax_model, ele_model, spec_tree, ...)
// are ignored.

// roTyped is a json_tricks-encoded object with an instance type and
// attributes.
type roTyped struct {
	Type       []string        `json:"__instance_type__"`
	Attributes json.RawMessage `json:"attributes"`
}

// Class returns the class name (the last element of __instance_type__).
func (t *roTyped) Class() string {
	if t == nil || len(t.Type) == 0 {
		return ""
	}
	return t.Type[len(t.Type)-1]
}

// roID accepts a profile id written either as a JSON string or a bare number.
type roID string

func (id *roID) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" {
		*id = ""
		return nil
	}
	if s[0] == '"' {
		var q string
		if err := json.Unmarshal(b, &q); err != nil {
			return err
		}
		*id = roID(q)
		return nil
	}
	*id = roID(s)
	return nil
}

// roList decodes either a plain JSON array or a json_tricks __ndarray__ wrapper
// into a list of floats.
type roList []optiFloat

func (l *roList) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" {
		*l = nil
		return nil
	}
	if s[0] == '{' {
		var obj struct {
			Data json.RawMessage `json:"__ndarray__"`
		}
		if err := json.Unmarshal(b, &obj); err != nil {
			return err
		}
		if len(obj.Data) == 0 {
			return fmt.Errorf("expected a JSON array or __ndarray__ wrapper")
		}
		return json.Unmarshal(obj.Data, (*[]optiFloat)(l))
	}
	return json.Unmarshal(b, (*[]optiFloat)(l))
}

type rayOpticsDoc struct {
	OpticalModel *roTyped `json:"optical_model"`
}

type rayOpticsModelAttrs struct {
	RoVersion   string             `json:"ro_version"`
	SeqModel    *roTyped           `json:"seq_model"`
	OpticalSpec *roTyped           `json:"optical_spec"`
	SystemSpec  *roTyped           `json:"system_spec"`
	ProfileDict map[string]roTyped `json:"profile_dict"`
}

type rayOpticsSeqAttrs struct {
	Ifcs        []roTyped   `json:"ifcs"`
	Gaps        []roTyped   `json:"gaps"`
	StopSurface *int        `json:"stop_surface"`
	ZDir        []optiFloat `json:"z_dir"`
	DoApertures *bool       `json:"do_apertures"`
}

type rayOpticsOpticalSpecAttrs struct {
	SpectralRegion *roTyped `json:"spectral_region"`
	Pupil          *roTyped `json:"pupil"`
	FieldOfView    *roTyped `json:"field_of_view"`
}

type rayOpticsSpectralAttrs struct {
	Wavelengths  roList     `json:"wavelengths"`
	SpectralWts  roList     `json:"spectral_wts"`
	ReferenceWvl *int       `json:"reference_wvl"`
	CoatingWvl   *optiFloat `json:"coating_wvl"`
}

type rayOpticsPupilAttrs struct {
	KeyLegacy   []string   `json:"key"`
	KeyNew      []string   `json:"_key"`
	ValueLegacy *optiFloat `json:"value"`
	ValueNew    *optiFloat `json:"_value"`
}

type rayOpticsFovAttrs struct {
	KeyLegacy   []string   `json:"key"`
	KeyNew      []string   `json:"_key"`
	ValueLegacy *optiFloat `json:"value"`
	ValueNew    *optiFloat `json:"_value"`
	Fields      []roTyped  `json:"fields"`
	IsRelative  bool       `json:"is_relative"`
	IsWideAngle bool       `json:"is_wide_angle"`
}

type rayOpticsFieldAttrs struct {
	XLegacy *optiFloat `json:"x"`
	XNew    *optiFloat `json:"_x"`
	YLegacy *optiFloat `json:"y"`
	YNew    *optiFloat `json:"_y"`
	Wt      *optiFloat `json:"wt"`
	Vux     *optiFloat `json:"vux"`
	Vuy     *optiFloat `json:"vuy"`
	Vlx     *optiFloat `json:"vlx"`
	Vly     *optiFloat `json:"vly"`
	// Legacy ZEMAX-derived vignetting attributes carried by older RayOptics
	// files (or alongside the canonical vux/vuy/vlx/vly factors): decenter
	// x/y, compression x/y, and the tangent tilt factor.
	Vdx *optiFloat `json:"vdx"`
	Vdy *optiFloat `json:"vdy"`
	Vcx *optiFloat `json:"vcx"`
	Vcy *optiFloat `json:"vcy"`
	Van *optiFloat `json:"van"`
}

type rayOpticsIfcAttrs struct {
	InteractMode   string          `json:"interact_mode"`
	Decenter       json.RawMessage `json:"decenter"`
	MaxAperture    *optiFloat      `json:"max_aperture"`
	Label          string          `json:"label"`
	ProfileID      roID            `json:"profile_id"`
	ClearApertures []roTyped       `json:"clear_apertures"`
	EdgeApertures  []roTyped       `json:"edge_apertures"`
	PowerNew       *optiFloat      `json:"_power"`
	PowerLegacy    *optiFloat      `json:"power"`
	PhaseElement   *roTyped        `json:"phase_element"`
}

type rayOpticsPhaseElementAttrs struct {
	Label          string     `json:"label"`
	RefWl          *optiFloat `json:"ref_wl"`
	Coefficients   roList     `json:"coefficients"`
	Order          *optiFloat `json:"order"`
	PhaseFctModule string     `json:"phase_fct_module"`
	PhaseFctName   string     `json:"phase_fct_name"`
	RefPt          roList     `json:"ref_pt"`
	RefVirtual     bool       `json:"ref_virtual"`
	ObjPt          roList     `json:"obj_pt"`
	ObjVirtual     bool       `json:"obj_virtual"`
}

type rayOpticsGapAttrs struct {
	Thi    *optiFloat `json:"thi"`
	Medium *roTyped   `json:"medium"`
}

type rayOpticsProfileAttrs struct {
	CV      *optiFloat `json:"cv"`
	CLegacy *optiFloat `json:"c"`
	CC      *optiFloat `json:"cc"`
	EC      *optiFloat `json:"ec"`
	Coefs   roList     `json:"coefs"`
	Coef1   *optiFloat `json:"coef1"`
	Coef2   *optiFloat `json:"coef2"`
	Coef3   *optiFloat `json:"coef3"`
	Coef4   *optiFloat `json:"coef4"`
	Coef5   *optiFloat `json:"coef5"`
	Coef6   *optiFloat `json:"coef6"`
	Coef7   *optiFloat `json:"coef7"`
	Coef8   *optiFloat `json:"coef8"`
	Coef9   *optiFloat `json:"coef9"`
	Coef10  *optiFloat `json:"coef10"`
	Coef12  *optiFloat `json:"coef12"`
	Coef14  *optiFloat `json:"coef14"`
	Coef16  *optiFloat `json:"coef16"`
	Coef18  *optiFloat `json:"coef18"`
	Coef20  *optiFloat `json:"coef20"`
}

type rayOpticsApertureAttrs struct {
	Radius        *optiFloat `json:"radius"`
	XOffset       *optiFloat `json:"x_offset"`
	YOffset       *optiFloat `json:"y_offset"`
	Rotation      *optiFloat `json:"rotation"`
	IsObscuration bool       `json:"is_obscuration"`
}

type rayOpticsSystemSpecAttrs struct {
	Title            string `json:"title"`
	Dimensions       string `json:"_dimensions"`
	DimensionsLegacy string `json:"dimensions"`
}

// ParseRayOptics converts a RayOptics .roa file (json_tricks JSON written by
// OpticalModel.save_model) into the shared ParseResult.
//
// The mapping covers the sequential prescription (ifcs/gaps) with Spherical,
// Conic, EvenPolynomial and RadialPolynomial profiles, ThinLens interfaces,
// clear circular apertures, catalog/model/constant/interpolated media,
// wavelengths, fields (angle, object height, paraxial/real image height,
// relative fields, canonical and legacy vignetting factors), the stop surface,
// the system aperture, mirror folds and DecenterData poses (decenter, dec and
// return, bend, reverse). RayWeaver surface IDs are the ifc indices (the object
// interface at index 0 is RayWeaver's implicit surface 0), so the RayOptics
// stop_surface index maps directly to a RayWeaver surface ID.
//
// Non-core profile types, other interface types, wide-angle fields and
// unsupported aperture/material/interaction modes are reported through
// ParseResult.Warnings and fall back to their closest representable
// approximation rather than being silently dropped.
func ParseRayOptics(input string) (*ParseResult, error) {
	raw := quoteOptilandNonFinite([]byte(decodeBOM(input)))
	var doc rayOpticsDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("invalid RayOptics JSON: %w", err)
	}
	if doc.OpticalModel == nil {
		return nil, fmt.Errorf("invalid RayOptics file: missing optical_model")
	}
	var model rayOpticsModelAttrs
	if err := json.Unmarshal(doc.OpticalModel.Attributes, &model); err != nil {
		return nil, fmt.Errorf("invalid RayOptics optical_model: %w", err)
	}
	if model.SeqModel == nil {
		return nil, fmt.Errorf("invalid RayOptics file: missing seq_model")
	}
	var seq rayOpticsSeqAttrs
	if err := json.Unmarshal(model.SeqModel.Attributes, &seq); err != nil {
		return nil, fmt.Errorf("invalid RayOptics seq_model: %w", err)
	}
	if len(seq.Ifcs) < 2 {
		return nil, fmt.Errorf("invalid RayOptics file: no surfaces in seq_model")
	}

	result := &ParseResult{ReferenceWavelengthIdx: -1}
	warn := func(format string, args ...any) {
		result.Warnings = append(result.Warnings, fmt.Sprintf(format, args...))
	}

	// System units: RayOptics stores lengths and curvatures in
	// system_spec._dimensions; RayWeaver's internal unit is mm.
	scale := 1.0
	if model.SystemSpec != nil {
		var spec rayOpticsSystemSpecAttrs
		if err := json.Unmarshal(model.SystemSpec.Attributes, &spec); err == nil {
			result.Title = strings.TrimSpace(spec.Title)
			dim := strings.TrimSpace(spec.Dimensions)
			if dim == "" {
				dim = strings.TrimSpace(spec.DimensionsLegacy)
			}
			if s, ok := rayOpticsUnitScale(dim); ok {
				scale = s
			} else {
				warn("system units %q are not supported; imported as mm", dim)
			}
		}
	}

	// Object distance (gap from the object interface to the first optical
	// interface) is needed for object-height fields.
	objectDistance := 0.0
	if len(seq.Gaps) > 0 {
		var g0 rayOpticsGapAttrs
		if err := json.Unmarshal(seq.Gaps[0].Attributes, &g0); err == nil && g0.Thi != nil {
			objectDistance = float64(*g0.Thi)
		}
	}
	objectDistance *= scale
	infiniteObject := math.IsInf(objectDistance, 0) || math.IsNaN(objectDistance) ||
		math.Abs(objectDistance) > 1e8

	// Parse interfaces, gaps and decenters once. ifcs[0] is the object
	// interface (RayWeaver's implicit surface 0).
	ifcAttrs := make([]rayOpticsIfcAttrs, len(seq.Ifcs))
	for i := range seq.Ifcs {
		if err := json.Unmarshal(seq.Ifcs[i].Attributes, &ifcAttrs[i]); err != nil {
			return nil, fmt.Errorf("RayOptics surface %d: %w", i, err)
		}
	}
	if hasJSONValue(ifcAttrs[0].Decenter) {
		warn("object interface decenter is not supported and was ignored")
	}
	gaps := make([]rayOpticsGapAttrs, len(seq.Gaps))
	for i := range seq.Gaps {
		if err := json.Unmarshal(seq.Gaps[i].Attributes, &gaps[i]); err != nil {
			return nil, fmt.Errorf("RayOptics gap %d: %w", i, err)
		}
	}
	decs := make([]*rayOpticsDecenter, len(seq.Ifcs))
	for i := 1; i < len(seq.Ifcs); i++ {
		if !hasJSONValue(ifcAttrs[i].Decenter) {
			continue
		}
		d, err := parseRayOpticsDecenter(ifcAttrs[i].Decenter, scale, i, warn)
		if err != nil {
			return nil, fmt.Errorf("RayOptics surface %d decenter: %w", i, err)
		}
		decs[i] = d
	}

	// Physical interface poses relative to the incoming optical axis, with
	// the nominal first-surface vertex at Z=0 (RayWeaver's lab origin).
	// poses[1] comes from the first interface's before-surface transform; each
	// subsequent pose follows forward_transform(s1, gap.thi, s2).
	poses := make([]types.Mat4, len(seq.Ifcs))
	for i := 1; i < len(seq.Ifcs); i++ {
		if i == 1 {
			rot, t := decs[i].tformBeforeSurf()
			poses[i] = types.NewTranslation(t).Multiply(rot)
			continue
		}
		zdist := 0.0
		if i-1 < len(gaps) && gaps[i-1].Thi != nil {
			zdist = float64(*gaps[i-1].Thi) * scale
			if math.IsNaN(zdist) || math.IsInf(zdist, 0) {
				warn("gap %d: non-finite thickness treated as 0", i-1)
				zdist = 0
			}
		}
		poses[i] = poses[i-1].Multiply(rayOpticsForwardSegment(decs[i-1], zdist, decs[i]))
	}

	// Surfaces: ifc[0] is the object interface (RayWeaver's implicit surface
	// 0), so ifc[i] becomes RayWeaver surface ID i. The RayWeaver fold model
	// expresses each surface in the folded beam frame: after an odd number of
	// reflections the local frame is rotated 180° about Y and the profile sag
	// (curvature and even asphere coefficients) flips sign. Mirror surfaces
	// carry the canonical fold decenter step; physical tilts/decenters become
	// ordinary RayWeaver decenter steps relative to the nominal frame walk.
	fold := types.NewRotationY(math.Pi)
	foldStep := types.DecenterStep{Tilt: types.Vec3{Y: 180}, Scope: types.ScopeBoth}
	parity := 0
	frameOrigin := 0.0
	frameRot := types.NewIdentity()
	currentZ := 0.0
	for i := 1; i < len(seq.Ifcs); i++ {
		ifc := &seq.Ifcs[i]
		ia := &ifcAttrs[i]
		s := types.Surface{
			ID:   i,
			Type: types.Sphere,
		}
		isMirror := strings.EqualFold(ia.InteractMode, "reflect")
		afterParity := parity
		if isMirror {
			afterParity ^= 1
			s.Reflect = true
		}

		// Gap after this surface: gaps[i].thi for i < len(gaps); the image
		// interface is last and has no following gap. RayOptics stores the
		// opposite propagation sign after an odd number of reflections, so
		// the positive unfolded thickness is (-1)^afterParity * thi.
		hasGap := i < len(gaps)
		var gap *rayOpticsGapAttrs
		if hasGap {
			gap = &gaps[i]
			if gap.Thi != nil {
				t := float64(*gap.Thi) * scale
				switch {
				case math.IsNaN(t) || math.IsInf(t, 0):
					warn("surface %d: non-finite thickness treated as 0", i)
				default:
					if afterParity == 1 {
						t = -t
					}
					if t < 0 {
						warn("surface %d: negative thickness %g made positive", i, t)
						t = -t
					}
					s.Thickness = t
				}
			}
		} else if i != len(seq.Ifcs)-1 {
			warn("surface %d: missing gap; thickness treated as 0", i)
		}

		if !isMirror && ia.InteractMode != "" && !strings.EqualFold(ia.InteractMode, "transmit") &&
			!strings.EqualFold(ia.InteractMode, "dummy") {
			warn("surface %d: interaction mode %q is not supported; imported as transmissive", i, ia.InteractMode)
		}

		// Profile (physical orientation; folded-frame sign is applied below).
		switch ifc.Class() {
		case "Surface", "":
			if ia.ProfileID == "" {
				warn("surface %d has no profile; imported as a plane", i)
			} else if prof, ok := model.ProfileDict[string(ia.ProfileID)]; ok {
				var pa rayOpticsProfileAttrs
				if err := json.Unmarshal(prof.Attributes, &pa); err != nil {
					warn("surface %d: invalid profile %q: %v; imported as a plane", i, prof.Class(), err)
				} else {
					applyRayOpticsProfile(&s, prof.Class(), &pa, scale, i, warn)
				}
			} else {
				warn("surface %d: profile %q was not found in profile_dict; imported as a plane", i, string(ia.ProfileID))
			}
			if ia.PhaseElement != nil {
				applyRayOpticsSurfacePhaseElement(&s, ia.PhaseElement, scale, i, isMirror, warn)
			}
		case "ThinLens":
			// ThinLens is an ideal lens interface: power is the inverse focal
			// length in system units (convert to mm), and its phase_element
			// carries the construction wavelength in nm and the hologram
			// source points.
			s.Type = types.ThinLens
			power := 0.0
			powerOK := false
			if p, ok := firstOptiFloat(ia.PowerNew, ia.PowerLegacy); ok {
				power = p
				powerOK = true
				if math.IsNaN(power) || math.IsInf(power, 0) {
					warn("surface %d: non-finite thin-lens power ignored", i)
					power = 0
					powerOK = false
				} else {
					s.FocalLength = scale / power
				}
			}
			s.DesignWavelength = 0.00055
			if ia.PhaseElement != nil {
				if pe, peOK := parseRayOpticsPhaseElement(ia.PhaseElement, i, warn); peOK {
					if wl := optiFloatValue(pe.RefWl); wl > 0 && !math.IsNaN(wl) && !math.IsInf(wl, 0) {
						s.DesignWavelength = wl * 1e-6
					}
					if ia.PhaseElement.Class() == "HolographicElement" &&
						(len(pe.RefPt) > 0 || len(pe.ObjPt) > 0) {
						canonObjZ := 1e10
						if powerOK && power != 0 {
							canonObjZ = 1.0 / power
						}
						canonObjVirtual := powerOK && power > 0
						refPt := types.Vec3{Z: -1e10}
						if len(pe.RefPt) > 0 {
							refPt = roVec3(pe.RefPt)
						}
						objPt := types.Vec3{Z: canonObjZ}
						if len(pe.ObjPt) > 0 {
							objPt = roVec3(pe.ObjPt)
						}
						refVirtual, objVirtual := pe.RefVirtual, pe.ObjVirtual
						canonical := math.Abs(refPt.X) < 1e-12 && math.Abs(refPt.Y) < 1e-12 &&
							math.Abs(refPt.Z-(-1e10)) <= 1e-3 && !refVirtual &&
							math.Abs(objPt.X) < 1e-12 && math.Abs(objPt.Y) < 1e-12 &&
							math.Abs(objPt.Z-canonObjZ) <= 1e-6*math.Max(1, math.Abs(canonObjZ)) &&
							objVirtual == canonObjVirtual
						if !canonical {
							s.Holographic = &types.HolographicElement{
								RefPt:      scaleVec3(refPt, scale),
								RefVirtual: refVirtual,
								ObjPt:      scaleVec3(objPt, scale),
								ObjVirtual: objVirtual,
							}
						}
					}
				}
			}
		default:
			warn("surface %d: interface type %q is not supported; imported as a plane", i, ifc.Class())
		}
		if afterParity == 1 {
			rayOpticsProfileFlip(&s)
			if s.Holographic != nil {
				s.Holographic = rayOpticsFoldHolographic(s.Holographic)
			}
		}

		// Clear aperture: a single centered circular aperture maps directly;
		// other shapes/offsets are not representable and fall back to the
		// surface's max_aperture semi-diameter.
		if d := rayOpticsSurfaceDiameter(ia, scale, i, warn); d > 0 {
			s.Diameter = d
		}

		// Material after the surface is the medium of the following gap.
		if hasGap && gap.Medium != nil && !isMirror {
			s.Material = rayOpticsMediumMaterial(result, gap.Medium, i, warn)
		} else if isMirror && hasGap && gap.Medium != nil {
			if m := rayOpticsMediumMaterial(result, gap.Medium, i, warn); !m.IsAir() {
				warn("surface %d: mirror material is not imported; ideal fold mirror used", i)
			}
		}

		// Desired RayWeaver global pose in the folded beam frame: the physical
		// pose pre-rotated by 180° about Y when the reflection parity is odd.
		desired := poses[i]
		if afterParity == 1 {
			desired = desired.Multiply(fold)
		}
		nominal := types.NewTranslation(types.Vec3{Z: frameOrigin}).
			Multiply(frameRot).
			Multiply(types.NewTranslation(types.Vec3{Z: currentZ}))
		local := nominal.Inverse().Multiply(desired)
		if isMirror {
			// The canonical fold step is appended last and multiplies the
			// local transform on the right; place the physical pose first so
			// the net local pose equals local.
			phys := local.Multiply(fold)
			s.Decenter = append(decenterStepsFromMat(phys), foldStep)
			frameOrigin = desired[2][3]
			frameRot = frameRot.Multiply(fold)
			currentZ = s.Thickness
		} else {
			s.Decenter = decenterStepsFromMat(local)
			currentZ += s.Thickness
		}
		parity = afterParity
		result.Surfaces = append(result.Surfaces, s)
	}

	// Stop surface: RayOptics indices and RayWeaver IDs coincide because the
	// object interface is index/ID 0 but omitted from the surface list.
	if seq.StopSurface != nil && *seq.StopSurface > 0 {
		if *seq.StopSurface < len(seq.Ifcs) {
			result.StopSurface = *seq.StopSurface
		} else {
			warn("stop surface %d is out of range; ignored", *seq.StopSurface)
		}
	}

	// Optical specification.
	if model.OpticalSpec != nil {
		var os rayOpticsOpticalSpecAttrs
		if err := json.Unmarshal(model.OpticalSpec.Attributes, &os); err != nil {
			warn("invalid optical_spec: %v; fields/wavelengths/aperture not imported", err)
		} else {
			if os.SpectralRegion != nil {
				parseRayOpticsSpectralRegion(result, os.SpectralRegion, warn)
			}
			if os.Pupil != nil {
				parseRayOpticsPupil(result, os.Pupil, warn)
			}
			if os.FieldOfView != nil {
				parseRayOpticsFields(result, os.FieldOfView, scale, objectDistance, infiniteObject, warn)
			}
		}
	}

	if len(result.Surfaces) > 0 {
		result.ImageSurface = result.Surfaces[len(result.Surfaces)-1].ID
	}
	fillDefaults(result)
	return result, nil
}

// rayOpticsFoldHolographic converts a HolographicElement's source points from
// the physical interface frame to RayWeaver's folded beam frame (or back):
// an odd reflection parity rotates local points 180 degrees about Y.
func rayOpticsFoldHolographic(h *types.HolographicElement) *types.HolographicElement {
	cp := *h
	cp.RefPt.X, cp.RefPt.Z = -cp.RefPt.X, -cp.RefPt.Z
	cp.ObjPt.X, cp.ObjPt.Z = -cp.ObjPt.X, -cp.ObjPt.Z
	return &cp
}

// parseRayOpticsPhaseElement decodes a RayOptics phase_element wrapper.
func parseRayOpticsPhaseElement(pe *roTyped, id int, warn func(string, ...any)) (*rayOpticsPhaseElementAttrs, bool) {
	var attrs rayOpticsPhaseElementAttrs
	if err := json.Unmarshal(pe.Attributes, &attrs); err != nil {
		warn("surface %d: invalid phase element %q: %v; ignored", id, pe.Class(), err)
		return nil, false
	}
	return &attrs, true
}

// rayOpticsHologramPoints returns the source points and virtual flags of a
// HolographicElement in the file's system units.
func rayOpticsHologramPoints(pe *rayOpticsPhaseElementAttrs) (refPt, objPt types.Vec3, refVirtual, objVirtual bool) {
	refPt = types.Vec3{Z: -1e10}
	objPt = types.Vec3{Z: -1e10}
	if len(pe.RefPt) > 0 {
		refPt = roVec3(pe.RefPt)
	}
	if len(pe.ObjPt) > 0 {
		objPt = roVec3(pe.ObjPt)
	}
	return refPt, objPt, pe.RefVirtual, pe.ObjVirtual
}

func scaleVec3(v types.Vec3, scale float64) types.Vec3 {
	return types.Vec3{X: v.X * scale, Y: v.Y * scale, Z: v.Z * scale}
}

func finiteOrZero(v float64, id int, what string, warn func(string, ...any)) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		warn("surface %d: non-finite %s treated as 0", id, what)
		return 0
	}
	return v
}

// applyRayOpticsSurfacePhaseElement maps a phase_element attached to a
// regular Surface: DiffractiveElement (radial phase function) to phase_fresnel
// and HolographicElement to the surface's Holographic phase element.
func applyRayOpticsSurfacePhaseElement(s *types.Surface, pe *roTyped, scale float64, id int, isMirror bool, warn func(string, ...any)) {
	attrs, ok := parseRayOpticsPhaseElement(pe, id, warn)
	if !ok {
		return
	}
	switch pe.Class() {
	case "HolographicElement":
		if isMirror {
			warn("surface %d: HolographicElement on a mirror is not supported; mirror phase ignored", id)
			return
		}
		refPt, objPt, refVirt, objVirt := rayOpticsHologramPoints(attrs)
		refPt = scaleVec3(refPt, scale)
		objPt = scaleVec3(objPt, scale)
		if math.IsNaN(refPt.Length()) || math.IsNaN(objPt.Length()) {
			warn("surface %d: HolographicElement has non-finite source points; ignored", id)
			return
		}
		s.Holographic = &types.HolographicElement{
			RefPt:      refPt,
			RefVirtual: refVirt,
			ObjPt:      objPt,
			ObjVirtual: objVirt,
		}
		if wl := optiFloatValue(attrs.RefWl); wl > 0 && !math.IsNaN(wl) && !math.IsInf(wl, 0) {
			s.DesignWavelength = wl * 1e-6
		} else if s.DesignWavelength <= 0 {
			s.DesignWavelength = 0.00055
		}
	case "DiffractiveElement":
		if isMirror {
			warn("surface %d: DiffractiveElement on a mirror is not supported; mirror phase ignored", id)
			return
		}
		if attrs.PhaseFctName != "" && attrs.PhaseFctName != "radial_phase_fct" {
			warn("surface %d: DiffractiveElement phase function %q is not supported; phase ignored", id, attrs.PhaseFctName)
			return
		}
		refWlMM := 0.00055
		if wl := optiFloatValue(attrs.RefWl); wl > 0 && !math.IsNaN(wl) && !math.IsInf(wl, 0) {
			refWlMM = wl * 1e-6
		}
		order := 1
		if attrs.Order != nil {
			if v := float64(*attrs.Order); !math.IsNaN(v) && !math.IsInf(v, 0) && int(v) != 0 {
				order = int(v)
			}
		}
		// A DiffractiveElement's radial phase function evaluates in lengths of
		// the file's current unit system; scale coefficients to mm coordinates.
		coefs := rayOpticsRawCoefs(attrs.Coefficients)
		phase := make([]float64, len(coefs))
		factor := -2 * math.Pi / refWlMM
		for k, c := range coefs {
			c = finiteOrZero(c, id, "diffractive coefficient", warn)
			// The phase polynomial c_k r^(2k+2) is an OPD in system units;
			// converting a length to mm multiplies the coefficient by
			// scale^(1-(2k+2)) = scale^(-(2k+1)).
			phase[k] = c * math.Pow(scale, -float64(2*k+1)) * factor
		}
		switch s.Type {
		case types.Sphere, types.AspherePolynomial:
			// Plane/Sphere/Conic/EvenPolynomial base geometry is preserved.
		case types.RadialPolynomial:
			warn("surface %d: DiffractiveElement on a RadialPolynomial base drops the radial polynomial terms", id)
			s.Coefficients = nil
		case types.AsphereZernike:
			warn("surface %d: DiffractiveElement on a Zernike base drops the Zernike terms", id)
			s.Coefficients = nil
		}
		s.Type = types.PhaseFresnel
		s.PhaseCoefficients = phase
		s.DesignWavelength = refWlMM
		s.DiffractionOrder = order
		s.NormRadius = 1
	default:
		warn("surface %d: phase element type %q is not supported; ignored", id, pe.Class())
	}
}

func rayOpticsUnitScale(dim string) (float64, bool) {
	switch strings.ToLower(strings.TrimSpace(dim)) {
	case "", "mm":
		return 1, true
	case "m":
		return 1000, true
	case "cm":
		return 10, true
	case "in":
		return 25.4, true
	case "ft":
		return 304.8, true
	default:
		return 1, false
	}
}

func optiFloatValue(p *optiFloat) float64 {
	if p == nil {
		return 0
	}
	return float64(*p)
}

func firstOptiFloat(a, b *optiFloat) (float64, bool) {
	if a != nil {
		return float64(*a), true
	}
	if b != nil {
		return float64(*b), true
	}
	return 0, false
}

// rayOpticsProfileCoefs returns the profile polynomial coefficients, falling
// back to the pre-0.9.5 named attributes (coef2..coef20) when coefs is
// all-zero and those legacy keys are present.
func rayOpticsProfileCoefs(p *rayOpticsProfileAttrs) []float64 {
	coefs := rayOpticsRawCoefs(p.Coefs)
	if !rayOpticsCoefsHaveValue(coefs) && p.Coef2 != nil {
		legacy := []*optiFloat{
			p.Coef2, p.Coef4, p.Coef6, p.Coef8, p.Coef10,
			p.Coef12, p.Coef14, p.Coef16, p.Coef18, p.Coef20,
		}
		coefs = rayOpticsLegacyCoefs(legacy)
	}
	return coefs
}

// rayOpticsRadialProfileCoefs is the pre-0.9.5 RadialPolynomial fallback:
// RayOptics decoded coef1..coef10 into the coefficient list when coefs was
// all-zero and coef2 was present.
func rayOpticsRadialProfileCoefs(p *rayOpticsProfileAttrs) []float64 {
	coefs := rayOpticsRawCoefs(p.Coefs)
	if !rayOpticsCoefsHaveValue(coefs) && (p.Coef1 != nil || p.Coef2 != nil) {
		legacy := []*optiFloat{
			p.Coef1, p.Coef2, p.Coef3, p.Coef4, p.Coef5,
			p.Coef6, p.Coef7, p.Coef8, p.Coef9, p.Coef10,
		}
		coefs = rayOpticsLegacyCoefs(legacy)
	}
	return coefs
}

func rayOpticsRawCoefs(list roList) []float64 {
	coefs := make([]float64, len(list))
	for i, c := range list {
		coefs[i] = float64(c)
	}
	return coefs
}

func rayOpticsCoefsHaveValue(coefs []float64) bool {
	for _, c := range coefs {
		if c != 0 {
			return true
		}
	}
	return false
}

func rayOpticsLegacyCoefs(fields []*optiFloat) []float64 {
	coefs := make([]float64, len(fields))
	for i, c := range fields {
		coefs[i] = optiFloatValue(c)
	}
	return coefs
}

func applyRayOpticsProfile(s *types.Surface, class string, p *rayOpticsProfileAttrs, scale float64, id int, warn func(string, ...any)) {
	cv, ok := firstOptiFloat(p.CV, p.CLegacy)
	if !ok {
		cv = 0
	}
	if math.IsNaN(cv) || math.IsInf(cv, 0) {
		warn("surface %d: non-finite curvature treated as 0", id)
		cv = 0
	}
	cc := optiFloatValue(p.CC)
	if math.IsNaN(cc) || math.IsInf(cc, 0) {
		warn("surface %d: non-finite conic constant treated as 0", id)
		cc = 0
	}

	switch class {
	case "Spherical":
		s.Type = types.Sphere
		s.Curvature = cv / scale
	case "Conic":
		s.Type = types.Sphere
		s.Curvature = cv / scale
		s.Conic = cc
	case "EvenPolynomial":
		s.Type = types.AspherePolynomial
		s.Curvature = cv / scale
		s.Conic = cc
		coefs := rayOpticsProfileCoefs(p)
		if len(coefs) > 0 {
			if coefs[0] != 0 {
				warn("surface %d: even-asphere r^2 term %g is not representable and was dropped", id, coefs[0])
			}
			out := make([]float64, 0, len(coefs)-1)
			for j := 1; j < len(coefs); j++ {
				v := coefs[j]
				if math.IsNaN(v) || math.IsInf(v, 0) {
					warn("surface %d: non-finite asphere coefficient treated as 0", id)
					v = 0
				}
				// RayOptics coefs[j] multiplies r^(2*(j+1)); scale sag
				// and radius from system units to mm.
				exponent := 2 * (j + 1)
				v *= math.Pow(scale, float64(1-exponent))
				out = append(out, v)
			}
			s.Coefficients = out
		}
	case "RadialPolynomial":
		// RadialPolynomial uses ec = cc + 1 and coefficients starting at the
		// r^1 term (coefficients[i] * r^(i+1)).
		baseCC := cc
		if p.EC != nil {
			baseCC = float64(*p.EC) - 1
		}
		s.Type = types.RadialPolynomial
		s.Curvature = cv / scale
		s.Conic = baseCC
		coefs := rayOpticsRadialProfileCoefs(p)
		out := make([]float64, 0, len(coefs))
		for i, c := range coefs {
			if math.IsNaN(c) || math.IsInf(c, 0) {
				warn("surface %d: non-finite radial coefficient treated as 0", id)
				c = 0
			}
			// System-unit to mm: a_i' = a_i * scale^(-i).
			c *= math.Pow(scale, -float64(i))
			out = append(out, c)
		}
		s.Coefficients = out
	default:
		name := class
		if name == "" {
			name = "unknown"
		}
		warn("surface %d: profile %q is not supported; imported as a sphere using curvature/conic", id, name)
		s.Type = types.Sphere
		s.Curvature = cv / scale
		s.Conic = cc
	}
}

// rayOpticsSurfaceDiameter resolves the clear diameter from explicit apertures
// or the surface's max_aperture semi-diameter (converted to mm).
func rayOpticsSurfaceDiameter(ia *rayOpticsIfcAttrs, scale float64, id int, warn func(string, ...any)) float64 {
	fromClear := 0.0
	if len(ia.ClearApertures) > 0 {
		if len(ia.ClearApertures) == 1 && ia.ClearApertures[0].Class() == "Circular" {
			var ca rayOpticsApertureAttrs
			if err := json.Unmarshal(ia.ClearApertures[0].Attributes, &ca); err == nil &&
				!ca.IsObscuration &&
				optiFloatValue(ca.XOffset) == 0 && optiFloatValue(ca.YOffset) == 0 &&
				optiFloatValue(ca.Rotation) == 0 {
				if r := optiFloatValue(ca.Radius); r > 0 && !math.IsNaN(r) && !math.IsInf(r, 0) {
					fromClear = 2 * r * scale
				} else {
					warn("surface %d: circular clear aperture has an invalid radius; using max aperture", id)
				}
			} else {
				warn("surface %d: offset or obscured circular clear aperture is not supported; using max aperture", id)
			}
		} else {
			kind := "multiple"
			if len(ia.ClearApertures) == 1 {
				kind = ia.ClearApertures[0].Class()
				if kind == "" {
					kind = "unknown"
				}
			}
			warn("surface %d: clear aperture (%s) is not supported; using max aperture", id, kind)
		}
	}

	hasEdge := len(ia.EdgeApertures) > 0
	if hasEdge {
		warn("surface %d: edge apertures are not supported; using max aperture", id)
	}

	if fromClear > 0 && !hasEdge {
		return fromClear
	}
	if ia.MaxAperture != nil {
		ma := float64(*ia.MaxAperture)
		if !math.IsNaN(ma) && !math.IsInf(ma, 0) && ma > 0 {
			return 2 * ma * scale
		}
	}
	return 0
}

func parseRayOpticsSpectralRegion(result *ParseResult, spec *roTyped, warn func(string, ...any)) {
	var sa rayOpticsSpectralAttrs
	if err := json.Unmarshal(spec.Attributes, &sa); err != nil {
		warn("invalid spectral_region: %v; wavelengths not imported", err)
		return
	}
	for i, w := range sa.Wavelengths {
		nm := float64(w)
		if math.IsNaN(nm) || math.IsInf(nm, 0) || nm <= 0 {
			warn("wavelength %d is invalid and was skipped", i)
			continue
		}
		weight := 1.0
		if i < len(sa.SpectralWts) {
			weight = float64(sa.SpectralWts[i])
			if weight == 0 {
				weight = 1.0
			}
		}
		result.Wavelengths = append(result.Wavelengths, types.WavelengthItem{
			ID:     len(result.Wavelengths),
			Value:  nm * 1e-6, // nm -> mm
			Weight: weight,
		})
	}
	if len(result.Wavelengths) > 0 {
		ref := 0
		if sa.ReferenceWvl != nil {
			ref = *sa.ReferenceWvl
		}
		if ref >= 0 && ref < len(result.Wavelengths) {
			result.ReferenceWavelengthIdx = ref
		} else {
			warn("reference wavelength index %d is out of range; using the first wavelength", ref)
			result.ReferenceWavelengthIdx = 0
		}
	}
}

func parseRayOpticsPupil(result *ParseResult, pupil *roTyped, warn func(string, ...any)) {
	var pa rayOpticsPupilAttrs
	if err := json.Unmarshal(pupil.Attributes, &pa); err != nil {
		warn("invalid pupil specification: %v; aperture not imported", err)
		return
	}
	key := pa.KeyNew
	if len(key) == 0 {
		key = pa.KeyLegacy
	}
	val, ok := firstOptiFloat(pa.ValueLegacy, pa.ValueNew)
	if !ok || val <= 0 || math.IsNaN(val) || math.IsInf(val, 0) {
		return
	}
	if len(key) >= 3 && strings.EqualFold(key[0], "aperture") {
		space := strings.ToLower(key[1])
		kind := strings.ToLower(key[2])
		if kind == "pupil" {
			kind = "epd"
		}
		switch space + " " + kind {
		case "object epd":
			result.EntrancePupilDiameter = val
			return
		case "image f/#":
			result.FNO = val
			return
		case "object na":
			result.NumericalAperture = val
			return
		}
		warn("pupil type (%s, %s) is not supported; aperture ignored", key[1], key[2])
		return
	}
	warn("pupil key %v is not supported; aperture ignored", key)
}

func parseRayOpticsFields(result *ParseResult, fov *roTyped, scale, objectDistance float64, infiniteObject bool, warn func(string, ...any)) {
	var fa rayOpticsFovAttrs
	if err := json.Unmarshal(fov.Attributes, &fa); err != nil {
		warn("invalid field_of_view: %v; fields not imported", err)
		return
	}
	key := fa.KeyNew
	if len(key) == 0 {
		key = fa.KeyLegacy
	}
	space, kind := "", ""
	if len(key) >= 3 {
		space = strings.ToLower(key[1])
		kind = strings.ToLower(key[2])
	}
	maxField, _ := firstOptiFloat(fa.ValueLegacy, fa.ValueNew)
	if fa.IsRelative && maxField == 0 {
		warn("field_of_view is relative but its maximum field is 0; relative scaling ignored")
	}
	if fa.IsWideAngle {
		warn("wide-angle field aiming is not represented; fields imported in the paraxial convention")
	}

	for i := range fa.Fields {
		var fld rayOpticsFieldAttrs
		if err := json.Unmarshal(fa.Fields[i].Attributes, &fld); err != nil {
			warn("field %d is invalid and was skipped: %v", i, err)
			continue
		}
		x, xok := firstOptiFloat(fld.XLegacy, fld.XNew)
		y, yok := firstOptiFloat(fld.YLegacy, fld.YNew)
		if !xok {
			x = 0
		}
		if !yok {
			y = 0
		}
		if fa.IsRelative && maxField != 0 {
			x *= maxField
			y *= maxField
		}
		mag := math.Hypot(x, y)
		var dir []float64
		if x != 0 || y < 0 {
			dir = []float64{x, y}
		}
		weight := optiFloatValue(fld.Wt)
		if weight == 0 {
			weight = 1.0
		}
		vux, vuy := optiFloatValue(fld.Vux), optiFloatValue(fld.Vuy)
		vlx, vly := optiFloatValue(fld.Vlx), optiFloatValue(fld.Vly)
		vdx, vdy := optiFloatValue(fld.Vdx), optiFloatValue(fld.Vdy)
		vcx, vcy := optiFloatValue(fld.Vcx), optiFloatValue(fld.Vcy)
		van := optiFloatValue(fld.Van)
		var vig *types.VignettingDef
		if vux != 0 || vuy != 0 || vlx != 0 || vly != 0 {
			vig = &types.VignettingDef{
				DecenterX:    (vlx - vux) / 2,
				CompressionX: (vux + vlx) / 2,
				DecenterY:    (vly - vuy) / 2,
				CompressionY: (vuy + vly) / 2,
				Tangent:      van,
			}
		} else if vdx != 0 || vdy != 0 || vcx != 0 || vcy != 0 || van != 0 {
			// Old RayOptics field records store ZEMAX's decenter/compression
			// factors directly; vux/vlx are derived from vcx±vdx.
			vig = &types.VignettingDef{
				DecenterX:    vdx,
				CompressionX: vcx,
				DecenterY:    vdy,
				CompressionY: vcy,
				Tangent:      van,
			}
		}
		if vig != nil && vig.IsZero() {
			vig = nil
		}
		item := types.FieldItem{
			ID:         len(result.Fields),
			Weight:     weight,
			Direction:  dir,
			Vignetting: vig,
		}

		switch {
		case space == "object" && kind == "angle":
			item.AngleDeg = mag
		case space == "object" && kind == "height":
			item.Height = mag * scale
			if infiniteObject {
				warn("field %d: object-height field requires a finite object distance; object_z left 0", i)
			} else {
				item.ObjectZ = -objectDistance
			}
		case space == "image" && kind == "height":
			item.ImageHeight = mag * scale
			item.ImageHeightKind = "paraxial"
		case space == "image" && kind == "real height":
			item.ImageHeight = mag * scale
			item.ImageHeightKind = "real"
		default:
			if len(key) == 0 {
				warn("field %d: field_of_view key is missing; interpreted as an object angle", i)
			} else {
				warn("field %d: field type (%s, %s) is not supported; interpreted as an object angle", i, space, kind)
			}
			item.AngleDeg = mag
		}
		result.Fields = append(result.Fields, item)
	}
}
