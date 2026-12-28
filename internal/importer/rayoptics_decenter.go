package importer

import (
	"encoding/json"
	"math"
	"strings"

	"github.com/onohiroki/rayweaver/internal/types"
)

// roMat3 decodes a 3x3 rotation matrix written as a json_tricks __ndarray__
// wrapper (nested rows) or a plain nested array. A null/absent matrix leaves
// Valid false so the caller can fall back to the euler angles.
type roMat3 struct {
	M     types.Mat4
	Valid bool
}

func (m *roMat3) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if len(s) == 0 || s == "null" {
		return nil
	}
	data := b
	var wrapper struct {
		Data json.RawMessage `json:"__ndarray__"`
	}
	if s[0] == '{' {
		if err := json.Unmarshal(b, &wrapper); err != nil {
			return err
		}
		if len(wrapper.Data) == 0 {
			return nil
		}
		data = wrapper.Data
	}
	var rows [][]optiFloat
	if err := json.Unmarshal(data, &rows); err == nil && len(rows) >= 3 {
		for i := 0; i < 3; i++ {
			if len(rows[i]) < 3 {
				return nil
			}
			for j := 0; j < 3; j++ {
				m.M[i][j] = float64(rows[i][j])
			}
		}
		m.M[3][3] = 1
		m.Valid = true
		return nil
	}
	var flat []optiFloat
	if err := json.Unmarshal(data, &flat); err == nil && len(flat) >= 9 {
		for i := 0; i < 3; i++ {
			for j := 0; j < 3; j++ {
				m.M[i][j] = float64(flat[i*3+j])
			}
		}
		m.M[3][3] = 1
		m.Valid = true
	}
	return nil
}

// rayOpticsDecenter is the parsed DecenterData attached to a RayOptics
// interface. Translations are already converted to mm; euler angles are kept
// in degrees as RayOptics stores them (euler2rot3d converts to radians).
type rayOpticsDecenter struct {
	dtype string
	dec   types.Vec3
	euler types.Vec3
	rot   types.Mat4
}

type rayOpticsDecenterAttrs struct {
	DType       string `json:"_dtype"`
	DTypeLegacy string `json:"dtype"`
	Dec         roList `json:"dec"`
	Euler       roList `json:"euler"`
	RotPt       roList `json:"rot_pt"`
	RotMat      roMat3 `json:"rot_mat"`
}

func roVec3(l roList) types.Vec3 {
	v := types.Vec3{}
	if len(l) > 0 {
		v.X = float64(l[0])
	}
	if len(l) > 1 {
		v.Y = float64(l[1])
	}
	if len(l) > 2 {
		v.Z = float64(l[2])
	}
	return v
}

// parseRayOpticsDecenter decodes a decenter json_tricks object. RayOptics
// stores DecenterData with dtype 'decenter', 'reverse', 'dec and return' or
// 'bend'; the before/after transform rules below mirror
// rayoptics.elem.surface.DecenterData.
func parseRayOpticsDecenter(raw json.RawMessage, scale float64, id int, warn func(string, ...any)) (*rayOpticsDecenter, error) {
	if !hasJSONValue(raw) {
		return nil, nil
	}
	var obj roTyped
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, err
	}
	var a rayOpticsDecenterAttrs
	if err := json.Unmarshal(obj.Attributes, &a); err != nil {
		return nil, err
	}
	dtype := a.DType
	if dtype == "" {
		dtype = a.DTypeLegacy
	}
	if dtype == "" {
		dtype = "decenter"
	}
	switch dtype {
	case "decenter", "reverse", "dec and return", "bend":
	default:
		warn("surface %d: decenter type %q is not supported; treated as decenter", id, dtype)
		dtype = "decenter"
	}
	dec := roVec3(a.Dec)
	dec = dec.Scale(scale)
	if math.IsNaN(dec.X) || math.IsNaN(dec.Y) || math.IsNaN(dec.Z) ||
		math.IsInf(dec.X, 0) || math.IsInf(dec.Y, 0) || math.IsInf(dec.Z, 0) {
		warn("surface %d: non-finite decenter translation treated as 0", id)
		dec = types.Vec3{}
	}
	euler := roVec3(a.Euler)
	var rot types.Mat4
	if a.RotMat.Valid {
		rot = a.RotMat.M
	} else if euler.X != 0 || euler.Y != 0 || euler.Z != 0 ||
		math.IsNaN(euler.X) || math.IsNaN(euler.Y) || math.IsNaN(euler.Z) {
		if math.IsNaN(euler.X) || math.IsNaN(euler.Y) || math.IsNaN(euler.Z) ||
			math.IsInf(euler.X, 0) || math.IsInf(euler.Y, 0) || math.IsInf(euler.Z, 0) {
			warn("surface %d: non-finite decenter rotation treated as 0", id)
			rot = types.NewIdentity()
		} else {
			rot = rayOpticsEulerMatrix(euler)
		}
	} else {
		rot = types.NewIdentity()
	}
	return &rayOpticsDecenter{dtype: dtype, dec: dec, euler: euler, rot: rot}, nil
}

// rayOpticsEulerMatrix reproduces misc_math.euler2rot3d: the angles are
// degrees, alpha and beta enter with RayOptics' optical sign convention, and
// the rotation is Rx(-alpha) * Ry(-beta) * Rz(gamma).
func rayOpticsEulerMatrix(e types.Vec3) types.Mat4 {
	const deg = math.Pi / 180
	return types.NewRotationX(-e.X * deg).
		Multiply(types.NewRotationY(-e.Y * deg)).
		Multiply(types.NewRotationZ(e.Z * deg))
}

func transposeRotation(m types.Mat4) types.Mat4 {
	out := types.NewIdentity()
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			out[i][j] = m[j][i]
		}
	}
	return out
}

// tformBeforeSurf returns the transform applied before the surface (to the
// segment arriving at it). 'reverse' leaves this side unchanged.
func (d *rayOpticsDecenter) tformBeforeSurf() (types.Mat4, types.Vec3) {
	if d == nil || d.dtype == "reverse" {
		return types.NewIdentity(), types.Vec3{}
	}
	return d.rot, d.dec
}

// tformAfterSurf returns the transform applied after the surface (to the
// segment leaving it). Mirrors DecenterData.tform_after_surf.
func (d *rayOpticsDecenter) tformAfterSurf() (types.Mat4, types.Vec3) {
	if d == nil {
		return types.NewIdentity(), types.Vec3{}
	}
	switch d.dtype {
	case "reverse", "dec and return":
		return transposeRotation(d.rot), d.dec.Negate()
	case "bend":
		return d.rot, types.Vec3{}
	default:
		return types.NewIdentity(), types.Vec3{}
	}
}

// rayOpticsForwardSegment returns the homogeneous pose of interface s2
// relative to s1, reproducing rayoptics.elem.transform.forward_transform.
func rayOpticsForwardSegment(s1 *rayOpticsDecenter, zdist float64, s2 *rayOpticsDecenter) types.Mat4 {
	rAfter, tAfter := s1.tformAfterSurf()
	rBefore, tBefore := s2.tformBeforeSurf()
	t := types.Vec3{Z: zdist}.Add(tAfter).Add(tBefore)
	r := rAfter.Multiply(rBefore)
	t = rAfter.MultiplyVector(t)
	return types.NewTranslation(t).Multiply(r)
}

// rayOpticsProfileFlip negates the sag of an EvenPolynomial when the surface
// is expressed in the folded beam frame (odd reflection parity): the local
// frame is rotated 180° about Y relative to the physical profile frame, so the
// curvature and all even asphere coefficients flip sign while the conic
// constant is unchanged.
func rayOpticsProfileFlip(s *types.Surface) {
	s.Curvature = -s.Curvature
	for i := range s.Coefficients {
		s.Coefficients[i] = -s.Coefficients[i]
	}
}
