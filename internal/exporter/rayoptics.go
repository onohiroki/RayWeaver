package exporter

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"

	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/raymath"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

// RayOptics .roa files are json_tricks documents: every object is a wrapper
// carrying "__instance_type__" and "attributes", and numpy arrays use an
// "__ndarray__" wrapper. WriteRayOptics writes the prescription sections that
// OpticalModel.save_model writes (seq_model, optical_spec, system_spec,
// profile_dict) in a form that open_roa() loads and rebuilds its derived
// models from (specsheet/paraxial/element tree are regenerated on open).
const rayOpticsVersion = "0.9.12"

const rayOpticsInfiniteObjectDistance = 1e10

type raOutObject struct {
	InstanceType []string `json:"__instance_type__"`
	Attributes   any      `json:"attributes"`
}

func raObject(module, class string, attrs any) raOutObject {
	return raOutObject{
		InstanceType: []string{module, class},
		Attributes:   attrs,
	}
}

func raArray(vals []float64) map[string]any {
	return map[string]any{
		"__ndarray__": vals,
		"dtype":       "float64",
		"shape":       []int{len(vals)},
	}
}

func raMatrix3(m types.Mat4) map[string]any {
	rows := make([][]float64, 3)
	for i := 0; i < 3; i++ {
		rows[i] = []float64{m[i][0], m[i][1], m[i][2]}
	}
	return map[string]any{
		"__ndarray__": rows,
		"dtype":       "float64",
		"shape":       []int{3, 3},
		"Corder":      true,
	}
}

func cleanZero(v float64) float64 {
	if math.Abs(v) < 1e-12 {
		return 0
	}
	return v
}

func cleanVec3(v types.Vec3) types.Vec3 {
	return types.Vec3{X: cleanZero(v.X), Y: cleanZero(v.Y), Z: cleanZero(v.Z)}
}

func rotationOnly(m types.Mat4) types.Mat4 {
	out := types.NewIdentity()
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			out[i][j] = m[i][j]
		}
	}
	return out
}

func transposeRotation3(m types.Mat4) types.Mat4 {
	out := types.NewIdentity()
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			out[i][j] = m[j][i]
		}
	}
	return out
}

func rotationIsIdentity(m types.Mat4) bool {
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			want := 0.0
			if i == j {
				want = 1
			}
			if math.Abs(m[i][j]-want) > 1e-12 {
				return false
			}
		}
	}
	return true
}

// rayOpticsEulerDegrees decomposes a physical rotation R into RayOptics
// DecenterData euler angles (degrees) using
// R = Rx(-alpha) * Ry(-beta) * Rz(gamma).
func rayOpticsEulerDegrees(r types.Mat4) (alpha, beta, gamma float64) {
	// R^T = Rz(-gamma) * Ry(beta) * Rx(alpha); EulerFromMatrix extracts
	// (rx, ry, rz) for Rz(rz) * Ry(ry) * Rx(rx).
	rx, ry, rz := raymath.EulerFromMatrix(transposeRotation3(r))
	const radToDeg = 180 / math.Pi
	return cleanZero(rx * radToDeg), cleanZero(ry * radToDeg), cleanZero(-rz * radToDeg)
}

func rayOpticsEulerMatrix(alphaDeg, betaDeg, gammaDeg float64) types.Mat4 {
	const deg = math.Pi / 180
	return types.NewRotationX(-alphaDeg * deg).
		Multiply(types.NewRotationY(-betaDeg * deg)).
		Multiply(types.NewRotationZ(gammaDeg * deg))
}

// raDecenter builds a RayOptics DecenterData wrapper from a relative physical
// pose and the signed gap thickness. Since the exporter uses dtype "decenter"
// on every surface, the previous surface's after-transform is the identity and
// the surface's before-transform supplies both rotation and translation:
// M = T([0,0,gapThi] + dec) * R.
func raDecenter(M types.Mat4, gapThi float64) any {
	rot := rotationOnly(M)
	hasRot := !rotationIsIdentity(rot)
	dec := cleanVec3(types.Vec3{
		X: M[0][3],
		Y: M[1][3],
		Z: M[2][3] - gapThi,
	})
	hasDec := dec.X != 0 || dec.Y != 0 || dec.Z != 0
	if !hasRot && !hasDec {
		return nil
	}
	euler := [3]float64{0, 0, 0}
	var rotMat any
	if hasRot {
		euler[0], euler[1], euler[2] = rayOpticsEulerDegrees(rot)
		rotMat = raMatrix3(rot)
	}
	return raObject("rayoptics.elem.surface", "DecenterData", map[string]any{
		"_dtype":  "decenter",
		"dec":     raArray([]float64{dec.X, dec.Y, dec.Z}),
		"euler":   raArray([]float64{euler[0], euler[1], euler[2]}),
		"rot_pt":  raArray([]float64{0, 0, 0}),
		"rot_mat": rotMat,
	})
}

// WriteRayOptics renders one config as a RayOptics .roa json_tricks document.
// RayOptics stores a single optical model (no multi-configuration document),
// so only the selected config is written; the CLI selects config 0 unless
// --config names another. Physical surface poses are exported as RayOptics
// DecenterData('decenter') transforms relative to the unfolded sequence, and
// fold mirrors become reflect interfaces with negative gaps after odd
// reflections, matching open_roa's model.
func WriteRayOptics(input *types.Input, configIdx int, gc *glass.Catalog, warn Warn) ([]byte, error) {
	if configIdx < 0 || configIdx >= len(input.Configs) {
		return nil, fmt.Errorf("config index %d out of range", configIdx)
	}
	cfg := &input.Configs[configIdx]
	if len(cfg.Surfaces) == 0 {
		return nil, fmt.Errorf("config %q has no surfaces", cfg.ID)
	}
	ns := len(cfg.Surfaces)

	// Recompute each surface's physical pose. The fold model stores a surface
	// in the folded beam frame (180° about Y per odd reflection parity); undo
	// that rotation to get the RayOptics physical frame, and negate the stored
	// profile sag back to the physical orientation on odd parity.
	posed := append([]types.Surface(nil), cfg.Surfaces...)
	surface.Precompute(posed)
	fold := types.NewRotationY(math.Pi)
	parities := make([]int, ns)
	physPoses := make([]types.Mat4, ns)
	parity := 0
	for i := 0; i < ns; i++ {
		if posed[i].Reflect {
			parity ^= 1
		}
		parities[i] = parity
		p := posed[i].LocalToGlobal
		if parity == 1 {
			p = p.Multiply(fold)
		}
		physPoses[i] = p
	}

	fields := cfg.Fields
	ftyp := dominantFieldClass(fields, warn)
	objectDistance := rayOpticsInfiniteObjectDistance
	if ftyp == fieldObjectHeight {
		if oz := firstObjectZ(fields); oz != 0 && !math.IsInf(oz, 0) && !math.IsNaN(oz) {
			objectDistance = -oz
		} else {
			warnf(warn, "object-height fields without a finite object_z; object distance left at infinity")
		}
	}

	profileDict := map[string]raOutObject{}
	profileSeq := 0
	addProfile := func(class string, attrs map[string]any) string {
		profileSeq++
		id := strconv.Itoa(profileSeq)
		profileDict[id] = raObject("rayoptics.elem.profiles", class, attrs)
		return id
	}

	// Object interface profile: plane.
	objProfileID := addProfile("Spherical", map[string]any{"cv": 0.0})

	ifcs := make([]raOutObject, 0, ns+1)
	// Object interface (index 0).
	ifcs = append(ifcs, raObject("rayoptics.elem.surface", "Surface", map[string]any{
		"interact_mode":   "dummy",
		"delta_n":         0.0,
		"decenter":        nil,
		"max_aperture":    1e8,
		"label":           "Obj",
		"clear_apertures": []any{},
		"edge_apertures":  []any{},
		"profile_id":      objProfileID,
	}))

	// Gaps: gap[0] is the object distance; gap[j] (j>=1) is the signed
	// thickness and medium after surface j-1 (RayWeaver 0-based).
	gaps := make([]raOutObject, 0, ns)
	gaps = append(gaps, raObject("rayoptics.seq.gap", "Gap", map[string]any{
		"thi":    objectDistance,
		"medium": rayOpticsAirOut(),
	}))
	for j := 1; j < ns; j++ {
		prev := &cfg.Surfaces[j-1]
		thi := prev.Thickness
		if parities[j-1] == 1 {
			thi = -thi
		}
		gaps = append(gaps, raObject("rayoptics.seq.gap", "Gap", map[string]any{
			"thi":    thi,
			"medium": rayOpticsMediumOut(prev.Material, gc, warn, prev.ID),
		}))
	}
	if ns > 0 && cfg.Surfaces[ns-1].Thickness != 0 {
		warnf(warn, "surface %d: image interface has no following gap; trailing thickness %g is not exported", cfg.Surfaces[ns-1].ID, cfg.Surfaces[ns-1].Thickness)
	}

	for i := 0; i < ns; i++ {
		s := &cfg.Surfaces[i]
		// Physical profile (undo folded-beam sign on odd reflection parity).
		cv := s.Curvature
		conic := s.Conic
		coeffs := append([]float64(nil), s.Coefficients...)
		if parities[i] == 1 {
			cv = -cv
			for k := range coeffs {
				coeffs[k] = -coeffs[k]
			}
		}

		isThinLens := s.Type == types.ThinLens
		evenProfile := func() string {
			allCoefs := make([]float64, 0, len(coeffs)+1)
			// RayOptics EvenPolynomial coefficients start at r^2.
			allCoefs = append(allCoefs, 0.0)
			allCoefs = append(allCoefs, coeffs...)
			maxNonzero := 0
			for k, c := range allCoefs {
				if c != 0 {
					maxNonzero = k + 1
				}
			}
			return addProfile("EvenPolynomial", map[string]any{
				"cv":               cv,
				"cc":               conic,
				"coefs":            allCoefs,
				"max_nonzero_coef": maxNonzero,
			})
		}
		conicProfile := func() string {
			if conic != 0 {
				return addProfile("Conic", map[string]any{"cv": cv, "cc": conic})
			}
			return addProfile("Spherical", map[string]any{"cv": cv})
		}
		var profileID string
		if !isThinLens {
			switch s.Type {
			case types.AspherePolynomial:
				profileID = evenProfile()
			case types.PhaseFresnel:
				if len(coeffs) > 0 {
					profileID = evenProfile()
				} else {
					profileID = conicProfile()
				}
			case types.RadialPolynomial:
				maxNonzero := 0
				for k, c := range coeffs {
					if c != 0 {
						maxNonzero = k + 1
					}
				}
				profileID = addProfile("RadialPolynomial", map[string]any{
					"cv":               cv,
					"ec":               conic + 1.0,
					"coefs":            coeffs,
					"max_nonzero_coef": maxNonzero,
				})
			case types.AsphereZernike:
				warnf(warn, "surface %d: %s is not representable in RayOptics; exported as sphere + conic", s.ID, s.Type)
				profileID = conicProfile()
			default:
				profileID = conicProfile()
			}
		}

		// RayOptics interface mode: the final interface is the dummy image
		// surface; earlier courtesy surfaces use transmit/reflect.
		mode := "transmit"
		if s.Reflect {
			mode = "reflect"
		}
		if i == ns-1 {
			mode = "dummy"
			if s.Reflect {
				warnf(warn, "surface %d: reflect flag on the final image interface is ignored in RayOptics", s.ID)
			}
		}

		// DecenterData: physical pose relative to the previous interface,
		// with the previous gap thickness separated out.
		var dec any
		if i == 0 {
			// Relative to the incoming object beam: physical pose P0 is
			// T(dec)*R (the object gap subtracts out of the lab origin).
			dec = raDecenter(physPoses[0], 0)
		} else {
			rel := physPoses[i-1].Inverse().Multiply(physPoses[i])
			thi := cfg.Surfaces[i-1].Thickness
			if parities[i-1] == 1 {
				thi = -thi
			}
			dec = raDecenter(rel, thi)
		}

		if isThinLens {
			power := 0.0
			if s.FocalLength != 0 {
				power = 1 / s.FocalLength
			}
			refWl := 550.0
			if s.DesignWavelength > 0 {
				refWl = s.DesignWavelength * 1e6
			}
			var phaseElement any
			if s.Holographic != nil {
				phaseElement = rayOpticsHolographicOut(s.Holographic, s.DesignWavelength, parities[i])
			} else {
				objZ, objVirtual := 1e10, false
				if power != 0 {
					objZ = 1 / power
					objVirtual = power > 0
				}
				refZ := -1e10
				if parities[i] == 1 {
					refZ = -refZ
					objZ = -objZ
				}
				phaseElement = raObject("rayoptics.oprops.doe", "HolographicElement", map[string]any{
					"label":       "",
					"ref_pt":      raArray([]float64{0, 0, refZ}),
					"ref_virtual": false,
					"obj_pt":      raArray([]float64{0, 0, objZ}),
					"obj_virtual": objVirtual,
					"ref_wl":      refWl,
				})
			}
			if s.ThinLensKind == types.ThinLensKindOptiland {
				warnf(warn, "surface %d: Optiland thin lens exported as RayOptics ThinLens (off-axis formula differs slightly)", s.ID)
			}
			attrs := map[string]any{
				"interact_mode": mode,
				"delta_n":       0.0,
				"decenter":      dec,
				"label":         "",
				"phase_element": phaseElement,
				"_power":        power,
				"ref_index":     1.5,
				"bending":       0.0,
			}
			if d := s.ReportDiameter(); d > 0 {
				attrs["max_aperture"] = d / 2
			}
			ifcs = append(ifcs, raObject("rayoptics.oprops.thinlens", "ThinLens", attrs))
			continue
		}

		var phaseElement any
		if s.Type == types.PhaseFresnel {
			if s.Holographic != nil {
				warnf(warn, "surface %d: both phase_fresnel and holographic are set; only phase_fresnel is exported", s.ID)
			}
			// RayOptics' phase element replaces the interface refraction.
			// On a curved or immersed surface that differs from RayWeaver's
			// refraction-plus-phase trace, so report it.
			prevAir := i == 0 || cfg.Surfaces[i-1].Material.IsAir()
			if (!prevAir || !s.Material.IsAir()) && len(s.PhaseCoefficients) > 0 {
				warnf(warn, "surface %d: RayOptics phase elements bypass interface refraction; exported phase element may trace differently from RayWeaver's refractive phase surface", s.ID)
			}
			phaseElement = rayOpticsDiffractiveOut(s)
		} else if s.Holographic != nil {
			phaseElement = rayOpticsHolographicOut(s.Holographic, s.DesignWavelength, parities[i])
		}
		attrs := map[string]any{
			"interact_mode":   mode,
			"delta_n":         0.0,
			"decenter":        dec,
			"label":           "",
			"clear_apertures": []any{},
			"edge_apertures":  []any{},
			"profile_id":      profileID,
		}
		if phaseElement != nil {
			attrs["phase_element"] = phaseElement
		}
		if d := s.ReportDiameter(); d > 0 {
			attrs["max_aperture"] = d / 2
		}
		ifcs = append(ifcs, raObject("rayoptics.elem.surface", "Surface", attrs))
	}

	// Stop surface: RayOptics index 1 is the first non-object interface.
	var stopSurface any
	if stopIdx := resolveStop(cfg, input.Chief); stopIdx >= 0 && stopIdx < ns {
		stopSurface = stopIdx + 1
	}
	curSurface := len(ifcs) - 2
	if curSurface < 0 {
		curSurface = 0
	}
	seqAttrs := map[string]any{
		"ifcs":         ifcs,
		"gaps":         gaps,
		"do_apertures": true,
		"stop_surface": stopSurface,
		"cur_surface":  curSurface,
		"_use_cache":   true,
	}
	if len(ifcs) != len(gaps)+1 {
		return nil, fmt.Errorf("internal RayOptics export error: %d interfaces, %d gaps", len(ifcs), len(gaps))
	}

	// Optical specification.
	wavelengths, primary, err := exportWavelengths(input, cfg)
	if err != nil {
		return nil, err
	}
	waveNm := make([]float64, 0, len(wavelengths))
	waveWts := make([]float64, 0, len(wavelengths))
	for i, w := range wavelengths {
		val := w.Value * 1e6
		if i+1 == primary && !(val > 0) {
			return nil, fmt.Errorf("reference wavelength %.12g is invalid", w.Value)
		}
		waveNm = append(waveNm, val)
		waveWts = append(waveWts, w.Weight)
	}
	refWvlNm := 550.0
	if primary >= 1 && primary <= len(waveNm) {
		refWvlNm = waveNm[primary-1]
	}
	renderColors := make([]string, len(waveNm))
	for i := range renderColors {
		renderColors[i] = "#268bd2"
	}
	spectralRegion := raObject("rayoptics.raytr.opticalspec", "WvlSpec", map[string]any{
		"wavelengths":   waveNm,
		"spectral_wts":  waveWts,
		"render_colors": renderColors,
		"reference_wvl": primary - 1,
		"coating_wvl":   refWvlNm,
	})

	// Pupil / brightness specification.
	ap := cfg.EffectiveAperture(input.Chief)
	pupilKey := []string{"aperture", "object", "epd"}
	pupilValue := 1.0
	switch {
	case ap != nil && ap.EntrancePupilDiameter > 0:
		pupilKey = []string{"aperture", "object", "epd"}
		pupilValue = ap.EntrancePupilDiameter
	case ap != nil && ap.FNumber > 0:
		pupilKey = []string{"aperture", "image", "f/#"}
		pupilValue = ap.FNumber
	case ap != nil && ap.NumericalAperture > 0:
		pupilKey = []string{"aperture", "object", "NA"}
		pupilValue = ap.NumericalAperture
	default:
		// No explicit brightness: use the stop clear diameter as the
		// entrance-pupil diameter (like the Optiland float_by_stop_size
		// mapping), or leave RayOptics' 1 mm default with a warning.
		if stopIdx := resolveStop(cfg, input.Chief); stopIdx >= 0 && stopIdx < ns {
			if d := cfg.Surfaces[stopIdx].ReportDiameter(); d > 0 {
				pupilValue = d
			} else {
				warnf(warn, "no chief.aperture and no stop diameter; exported entrance pupil diameter 1 mm")
			}
		} else {
			warnf(warn, "no chief.aperture and no stop surface; exported entrance pupil diameter 1 mm")
		}
	}
	pupilRays := [][]float64{{0, 0}, {1, 0}, {-1, 0}, {0, 1}, {0, -1}}
	pupilRayLabels := []string{"00", "+X", "-X", "+Y", "-Y"}
	pupil := raObject("rayoptics.raytr.opticalspec", "PupilSpec", map[string]any{
		"_key":       pupilKey,
		"value":      pupilValue,
		"pupil_rays": pupilRays,
		"ray_labels": pupilRayLabels,
	})

	// Field of view.
	fovKey := []string{"field", "object", "angle"}
	switch ftyp {
	case fieldObjectHeight:
		fovKey = []string{"field", "object", "height"}
	case fieldImageHeight:
		realCount, paraxialCount := 0, 0
		for i := range fields {
			switch fields[i].ImageHeightKind {
			case "real":
				realCount++
			case "paraxial":
				paraxialCount++
			}
		}
		if realCount > 0 && paraxialCount > 0 {
			warnf(warn, "mixed paraxial/real image-height fields; exported as %s", map[bool]string{true: "real height", false: "height"}[realCount > paraxialCount])
		}
		if realCount > paraxialCount {
			fovKey = []string{"field", "image", "real height"}
		} else {
			fovKey = []string{"field", "image", "height"}
		}
	}
	outFields := make([]raOutObject, 0, len(fields))
	maxField := 0.0
	for i := range fields {
		f := &fields[i]
		x, y := rayOpticsFieldXY(f, ftyp)
		if m := math.Hypot(x, y); m > maxField {
			maxField = m
		}
		weight := f.Weight
		if weight == 0 {
			weight = 1
		}
		vig := codeVVignette(f.Vignetting)
		if f.Vignetting != nil && f.Vignetting.Tangent != 0 {
			warnf(warn, "field %d: vignetting tangent is not representable in RayOptics; dropped", i)
		}
		outFields = append(outFields, raObject("rayoptics.raytr.opticalspec", "Field", map[string]any{
			"_x":       x,
			"_y":       y,
			"vux":      vig.vux,
			"vuy":      vig.vuy,
			"vlx":      vig.vlx,
			"vly":      vig.vly,
			"wt":       weight,
			"aim_info": nil,
		}))
	}
	fieldOfView := raObject("rayoptics.raytr.opticalspec", "FieldSpec", map[string]any{
		"_key":             fovKey,
		"_value":           maxField,
		"is_relative":      false,
		"index_labels":     []string{},
		"index_label_type": "auto",
		"is_wide_angle":    false,
		"fields":           outFields,
	})
	defocus := raObject("rayoptics.raytr.opticalspec", "FocusRange", map[string]any{
		"focus_shift":   0.0,
		"defocus_range": 0.0,
	})
	opticalSpec := raObject("rayoptics.raytr.opticalspec", "OpticalSpecs", map[string]any{
		"spectral_region": spectralRegion,
		"pupil":           pupil,
		"field_of_view":   fieldOfView,
		"defocus":         defocus,
	})

	title := configName(input, cfg)
	systemSpec := raObject("rayoptics.optical.opticalmodel", "SystemSpec", map[string]any{
		"title":       title,
		"initials":    "",
		"_dimensions": "mm",
		"temperature": 20.0,
		"pressure":    760.0,
	})
	modelAttrs := map[string]any{
		"ro_version":   rayOpticsVersion,
		"radius_mode":  false,
		"system_spec":  systemSpec,
		"seq_model":    raObject("rayoptics.seq.sequential", "SequentialModel", seqAttrs),
		"optical_spec": opticalSpec,
		"profile_dict": profileDict,
	}
	doc := map[string]any{
		"optical_model": raObject("rayoptics.optical.opticalmodel", "OpticalModel", modelAttrs),
	}
	out, err := json.MarshalIndent(doc, "", " ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

// rayOpticsHolographicOut renders a HolographicElement phase element. On odd
// reflection parity the folded beam-frame source points are rotated 180
// degrees about Y back into RayOptics' physical interface frame.
func rayOpticsHolographicOut(h *types.HolographicElement, designWavelength float64, parity int) raOutObject {
	refWl := 550.0
	if designWavelength > 0 {
		refWl = designWavelength * 1e6
	}
	ref, obj := h.RefPt, h.ObjPt
	if parity == 1 {
		ref.X, ref.Z = -ref.X, -ref.Z
		obj.X, obj.Z = -obj.X, -obj.Z
	}
	return raObject("rayoptics.oprops.doe", "HolographicElement", map[string]any{
		"label":       "",
		"ref_pt":      raArray([]float64{ref.X, ref.Y, ref.Z}),
		"ref_virtual": h.RefVirtual,
		"obj_pt":      raArray([]float64{obj.X, obj.Y, obj.Z}),
		"obj_virtual": h.ObjVirtual,
		"ref_wl":      refWl,
	})
}

// rayOpticsDiffractiveOut renders a radial phase_fresnel surface as a
// RayOptics DiffractiveElement. RayOptics evaluates the phase at ref_wl and
// scales the deflection by wavelength/ref_wl; RayWeaver's phase coefficient
// is in radians over the effective normalised radius, so the conversion
// divides by that radius power and negates to match the grating sign.
func rayOpticsDiffractiveOut(s *types.Surface) raOutObject {
	refWlMM := s.DesignWavelength
	if refWlMM <= 0 {
		refWlMM = 0.00055
	}
	order := s.DiffractionOrder
	if order == 0 {
		order = 1
	}
	normR := surface.EffectivePhaseNormRadius(*s)
	coeffs := make([]float64, len(s.PhaseCoefficients))
	for i, phi := range s.PhaseCoefficients {
		coeffs[i] = -phi * refWlMM / (2 * math.Pi * math.Pow(normR, float64(2*i+2)))
	}
	return raObject("rayoptics.oprops.doe", "DiffractiveElement", map[string]any{
		"label":            "",
		"coefficients":     coeffs,
		"ref_wl":           refWlMM * 1e6,
		"order":            order,
		"phase_fct_module": "rayoptics.oprops.doe",
		"phase_fct_name":   "radial_phase_fct",
	})
}

func rayOpticsFieldXY(f *types.FieldItem, ftyp fieldClass) (x, y float64) {
	switch ftyp {
	case fieldImageHeight:
		return 0, f.ImageHeight
	case fieldObjectHeight:
		return 0, f.Height
	default:
		if len(f.Direction) >= 2 {
			dx, dy := f.Direction[0], f.Direction[1]
			if dx != 0 || dy != 0 {
				n := math.Hypot(dx, dy)
				return dx / n * f.AngleDeg, dy / n * f.AngleDeg
			}
		}
		return 0, f.AngleDeg
	}
}

// rayOpticsAirOut is the json_tricks Air medium object.
func rayOpticsAirOut() raOutObject {
	return raOutObject{
		InstanceType: []string{"opticalglass.opticalmedium", "Air"},
		Attributes:   map[string]any{},
	}
}

func rayOpticsModelGlassOut(label string, nd, vd float64) raOutObject {
	return raObject("opticalglass.modelglass", "ModelGlass", map[string]any{
		"label":         label,
		"_catalog_name": "",
		"n":             nd,
		"v":             vd,
	})
}

func rayOpticsConstantIndexOut(label string, n float64) raOutObject {
	if label == "" {
		label = fmt.Sprintf("%g", n)
	}
	return raObject("opticalglass.opticalmedium", "ConstantIndex", map[string]any{
		"label":         label,
		"_catalog_name": "",
		"n":             n,
	})
}

func rayOpticsVendorGlassOut(module, class, gname string, coefs []float64) raOutObject {
	return raObject(module, class, map[string]any{
		"gname": gname,
		"coefs": raArray(coefs),
	})
}

// rayOpticsMediumOut maps a RayWeaver material to the closest RayOptics
// opticalglass medium. Self-contained model/constant/tabulated glasses map
// exactly; catalog dispersion formulas with a matching RayOptics vendor class
// keep their coefficients, and other catalog formulas fall back to ModelGlass
// with a warning.
func rayOpticsMediumOut(m types.Material, gc *glass.Catalog, warn Warn, id int) raOutObject {
	if m.IsAir() {
		return rayOpticsAirOut()
	}
	if m.HasModel() {
		if m.ND > 0 && m.VD > 0 {
			return rayOpticsModelGlassOut("", m.ND, m.VD)
		}
		if m.ND > 0 {
			warnf(warn, "surface %d: model glass without an Abbe number; exported as ConstantIndex", id)
			return rayOpticsConstantIndexOut("", m.ND)
		}
		warnf(warn, "surface %d: invalid model glass; exported as air", id)
		return rayOpticsAirOut()
	}
	if !m.HasKey() {
		return rayOpticsAirOut()
	}
	var g *types.Glass
	if gc != nil {
		if looked, ok := gc.Lookup(m.Key); ok {
			g = looked
		}
	}
	if g == nil {
		warnf(warn, "surface %d: glass %q not found in glass catalog; exported as air", id, m.Key)
		return rayOpticsAirOut()
	}
	if g.Type == types.GlassTypeTabulated || len(g.RefractiveIndices) > 0 {
		if len(g.RefractiveIndices) == 0 {
			warnf(warn, "surface %d: tabulated glass %q has no index table; exported as air", id, m.Key)
			return rayOpticsAirOut()
		}
		wvls := make([]float64, 0, len(g.RefractiveIndices))
		rndx := make([]float64, 0, len(g.RefractiveIndices))
		table := append([]types.RefractiveIndexEntry(nil), g.RefractiveIndices...)
		sort.Slice(table, func(i, j int) bool { return table[i].Wavelength < table[j].Wavelength })
		for _, e := range table {
			wvls = append(wvls, e.Wavelength*1e6) // mm -> nm
			rndx = append(rndx, e.Value)
		}
		return raObject("opticalglass.opticalmedium", "InterpolatedMedium", map[string]any{
			"label":      m.Key,
			"_catalog":   "",
			"wvls":       wvls,
			"rndx":       rndx,
			"kvals_wvls": nil,
			"kvals":      nil,
		})
	}
	if g.DispersionFormula == types.Constant && g.ND > 0 {
		return rayOpticsConstantIndexOut(m.Key, g.ND)
	}
	coefs := append([]float64(nil), g.Coefficients...)
	switch g.DispersionFormula {
	case types.Sellmeier1:
		if len(coefs) >= 6 {
			// RayWeaver pairs [B1,C1,B2,C2,B3,C3]; RayOptics SchottGlass
			// stores [B1,B2,B3,C1,C2,C3].
			reordered := []float64{coefs[0], coefs[2], coefs[4], coefs[1], coefs[3], coefs[5]}
			return rayOpticsVendorGlassOut("opticalglass.schott", "SchottGlass", m.Key, reordered)
		}
	case types.Schott, types.Laurent:
		if len(coefs) >= 6 {
			// HoyaGlass uses the Schott polynomial ordering directly.
			return rayOpticsVendorGlassOut("opticalglass.hoya", "HoyaGlass", m.Key, coefs[:6])
		}
	case types.Extended3:
		if len(coefs) >= 9 {
			return rayOpticsVendorGlassOut("opticalglass.hikari", "HikariGlass", m.Key, coefs[:9])
		}
	}
	if nd, vd, ok := glass.NDVD(g); ok && nd > 0 && vd > 0 {
		if medium, ok := rayOpticsSampledMediumOut(m.Key, g); ok {
			warnf(warn, "surface %d: glass %q dispersion formula %q is not representable exactly in RayOptics; sampled as InterpolatedMedium", id, m.Key, g.DispersionFormula)
			return medium
		}
		warnf(warn, "surface %d: glass %q dispersion formula %q cannot be sampled; exported as ModelGlass (nd/vd approximation)", id, m.Key, g.DispersionFormula)
		return rayOpticsModelGlassOut(m.Key, nd, vd)
	}
	if medium, ok := rayOpticsSampledMediumOut(m.Key, g); ok {
		warnf(warn, "surface %d: glass %q dispersion formula %q is not representable exactly in RayOptics; sampled as InterpolatedMedium", id, m.Key, g.DispersionFormula)
		return medium
	}
	warnf(warn, "surface %d: glass %q has no usable dispersion data; exported as air", id, m.Key)
	return rayOpticsAirOut()
}

// rayOpticsSampledMediumOut evaluates RayWeaver's dispersion model on a dense
// wavelength grid and returns it as a RayOptics InterpolatedMedium. It lets
// formulas RayOptics has no vendor class for (Extended2, Cauchy, Hartmann,
// Laurent/Schott with unusual coefficients) keep their full dispersion instead
// of collapsing to an nd/vd ModelGlass. The grid covers the glass's declared
// wavelength range, or 200–2000 nm when none is stated.
func rayOpticsSampledMediumOut(key string, g *types.Glass) (raOutObject, bool) {
	lo, hi := 0.0002, 0.002
	if g.WavelengthMin > 0 && g.WavelengthMax > g.WavelengthMin {
		lo, hi = g.WavelengthMin, g.WavelengthMax
	}
	const samples = 241
	wvls := make([]float64, 0, samples)
	rndx := make([]float64, 0, samples)
	for i := 0; i < samples; i++ {
		w := lo + (hi-lo)*float64(i)/float64(samples-1)
		v, err := glass.CalcRefractiveIndex(g, w)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
			return raOutObject{}, false
		}
		wvls = append(wvls, w*1e6) // mm -> nm
		rndx = append(rndx, v)
	}
	return raObject("opticalglass.opticalmedium", "InterpolatedMedium", map[string]any{
		"label":      key,
		"_catalog":   "",
		"wvls":       wvls,
		"rndx":       rndx,
		"kvals_wvls": nil,
		"kvals":      nil,
	}), true
}
