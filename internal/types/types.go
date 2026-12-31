package types

import (
	"fmt"
	"math"
	"strings"

	"gopkg.in/yaml.v3"
)

type SurfaceType string

const (
	Sphere            SurfaceType = "sphere"
	AspherePolynomial SurfaceType = "asphere_polynomial"
	// RadialPolynomial is a base conic plus a power series in r starting at
	// r^1 (RayOptics RadialPolynomial): Coefficients[i] multiplies r^(i+1).
	RadialPolynomial SurfaceType = "radial_polynomial"
	AsphereZernike   SurfaceType = "asphere_zernike"
	PhaseFresnel     SurfaceType = "phase_fresnel"
	// ThinLens is an ideal thin lens: a plane carrying focal length FocalLength
	// (mm) and construction wavelength DesignWavelength (mm), with zero
	// thickness/medium change.
	ThinLens SurfaceType = "thin_lens"
)

// ThinLensKind selects the ideal thin-lens real-ray formula. RayOptics models
// a ThinLens as a two-point holographic phase element; Optiland's
// ThinLensInteractionModel uses a focal-length direction cosine formula that
// differs slightly off axis. The empty value is the RayOptics formula.
const (
	ThinLensKindRayOptics = "rayoptics"
	ThinLensKindOptiland  = "optiland"
)

// HolographicElement is a two-point hologram phase element attached to a
// surface: reference and object wave source points in the surface's local
// frame (mm), their virtual flags, with DesignWavelength as the construction
// wavelength (mm).
type HolographicElement struct {
	RefPt      Vec3 `yaml:"ref_pt"`
	RefVirtual bool `yaml:"ref_virtual,omitempty"`
	ObjPt      Vec3 `yaml:"obj_pt"`
	ObjVirtual bool `yaml:"obj_virtual,omitempty"`
}

type GridType string

const (
	GridPolar  GridType = "polar"
	GridSquare GridType = "square"
	GridHex    GridType = "hex"
)

type InteractionType string

const (
	Transmit InteractionType = "TRANSMIT"
	Reflect  InteractionType = "REFLECT"
	// Missed indicates the ray passed through a surface location without
	// intersecting it (used in Lenient mode to record a skipped surface).
	Missed InteractionType = "MISSED"
	// Virtual marks a point where the ray did not meet the surface but was
	// extended to its vertex tangent plane so the trace could continue. The
	// position is a real point on the ray; the surface was not physically hit,
	// so a ray containing a Virtual result is not a physically valid ray.
	Virtual InteractionType = "VIRTUAL"
)

type GlassType string

const (
	GlassTypeCatalog   GlassType = "catalog"
	GlassTypeModel     GlassType = "model"
	GlassTypeTabulated GlassType = "tabulated"
)

type DispersionFormula string

const (
	Schott     DispersionFormula = "schott"
	Sellmeier1 DispersionFormula = "sellmeier_1"
	Extended2  DispersionFormula = "extended_2"
	Extended3  DispersionFormula = "extended_3"
	Constant   DispersionFormula = "constant"
	Laurent    DispersionFormula = "laurent"

	// Cauchy and Hartmann are the CODE V PRV formula types CAU / HAR. Unlike
	// most of the others they yield n directly (not n²).
	Cauchy   DispersionFormula = "cauchy"
	Hartmann DispersionFormula = "hartmann"
)

// DefaultWavelength is the fallback design wavelength (587.56 nm) in mm.
const DefaultWavelength = 0.00058756

type JonesVector struct {
	Ex, Ey complex128
}

func NewCircularJones(rightHanded bool) JonesVector {
	if rightHanded {
		return JonesVector{Ex: complex(1, 0), Ey: complex(0, 1)}
	}
	return JonesVector{Ex: complex(1, 0), Ey: complex(0, -1)}
}

func NewLinearJones(angleDeg float64) JonesVector {
	rad := angleDeg * 3.141592653589793 / 180.0
	c := complex(math.Cos(rad), 0)
	s := complex(math.Sin(rad), 0)
	return JonesVector{Ex: c, Ey: s}
}

// Scope selects the reference frame a DecenterStep is applied to.
type Scope string

const (
	// ScopeSurface is the default (empty) scope: the step applies to the
	// surface itself and the beam frame returns after it (CODE V DAR
	// semantics).
	ScopeFrame Scope = "frame"
	// ScopeBoth applies the step to both the surface and the beam frame (the
	// CODE V BEN semantics, e.g. a fold mirror stepping the frame after it).
	ScopeBoth Scope = "both"
)

// Bends reports whether the step bends the beam frame for following surfaces.
func (s Scope) Bends() bool {
	return s == ScopeFrame || s == ScopeBoth
}

// MovesSurface reports whether the step repositions/tilts the surface itself.
func (s Scope) MovesSurface() bool {
	return s != ScopeFrame
}

type DecenterStep struct {
	Shift Vec3  `yaml:"shift"`
	Tilt  Vec3  `yaml:"tilt"`
	Scope Scope `yaml:"scope,omitempty"`
}

// Material identifies the optical medium after a surface. It is either a
// reference into the glass catalog (Key), a self-contained model glass
// (ND/VD), or empty for AIR. When both Key and ND are present, Key takes
// precedence: the surface resolves through the catalog.
type Material struct {
	Key string  `yaml:"key,omitempty"`
	ND  float64 `yaml:"nd,omitempty"`
	VD  float64 `yaml:"vd,omitempty"`
}

// IsAir reports whether the material is empty air.
func (m Material) IsAir() bool {
	return m.ND == 0 && (m.Key == "" || strings.EqualFold(m.Key, "AIR"))
}

// HasKey reports whether the material is a catalog reference (key takes
// precedence over an inline nd/vd when both are present).
func (m Material) HasKey() bool {
	return m.Key != "" && !strings.EqualFold(m.Key, "AIR")
}

// HasModel reports whether the material carries its own nd/vd model glass
// (no catalog key).
func (m Material) HasModel() bool {
	return m.Key == "" && m.ND > 0
}

// String returns a canonical key for cache keys, lookups and error messages.
func (m Material) String() string {
	if m.HasKey() {
		return m.Key
	}
	if m.HasModel() {
		return fmt.Sprintf("%.5f:%.2f", m.ND, m.VD)
	}
	return "AIR"
}

type Surface struct {
	ID        int         `yaml:"id"`
	Type      SurfaceType `yaml:"type"`
	Curvature float64     `yaml:"curvature,omitempty"`
	Conic     float64     `yaml:"conic"`
	Thickness float64     `yaml:"thickness"`
	Material  Material    `yaml:"material"`
	// Diameter is the fixed clear diameter (mm). A surface with a fixed
	// diameter clips every trace; a surface without one is fit-managed (the
	// solver ignores its computed report but clips at MaxDiameter).
	Diameter     float64   `yaml:"diameter,omitempty"`
	Coefficients []float64 `yaml:"coefficients,omitempty"`
	NormRadius   float64   `yaml:"norm_radius,omitempty"`
	// FocalLength is the focal length (mm) of an ideal thin_lens surface.
	FocalLength float64 `yaml:"focal_length,omitempty"`
	// ThinLensKind selects the thin-lens real-ray model (empty = RayOptics).
	ThinLensKind string `yaml:"thin_lens_kind,omitempty"`
	// Holographic is an optional two-point hologram phase element attached to
	// this surface's profile (HolographicElement).
	Holographic *HolographicElement `yaml:"holographic,omitempty"`
	Decenter    []DecenterStep      `yaml:"decenter,omitempty"`
	Coating     string              `yaml:"coating,omitempty"`
	Role        string              `yaml:"role,omitempty"`
	// ComputedDiameter is the clear diameter a fit pass computed (mm). On a
	// fixed surface it is a report and never exceeds Diameter; on a surface
	// without a fixed diameter it is the realised aperture (capped by
	// MaxDiameter) used by the report traces while the solver ignores it.
	ComputedDiameter float64 `yaml:"computed_diameter,omitempty"`
	// MaxDiameter caps a surface without a fixed diameter (mm). The fit clamps
	// to it and reports when the beam needs more; the solver clips at it.
	// Ignored (and dropped from the output) when Diameter is set.
	MaxDiameter float64 `yaml:"max_diameter,omitempty"`
	Reflect     bool    `yaml:"reflect,omitempty"`
	// LegacyAutoAperture decodes the removed auto_aperture key only to reject
	// it (nil = absent; a pointer distinguishes false from absent).
	LegacyAutoAperture *bool `yaml:"-"`

	PhaseCoefficients []float64 `yaml:"phase_coefficients,omitempty"`
	DesignWavelength  float64   `yaml:"design_wavelength,omitempty"`
	DiffractionOrder  int       `yaml:"diffraction_order,omitempty"`

	LocalToGlobal  Mat4    `yaml:"-"`
	GlobalToLocal  Mat4    `yaml:"-"`
	ParaxialRadius float64 `yaml:"-"`
	PhysicalZ      float64 `yaml:"-"`

	radiusUsed bool `yaml:"-"`
}

// ClipDiameter returns the clear diameter a trace clips at. A fixed diameter
// always wins. Without one, fixedOnly (the solver policy) skips the computed
// diameter and keeps only MaxDiameter; ignoreOpen (the fit measurement) skips
// both computed and max, so a fit surface never clips the beam it is sized
// from. A zero return means no clip.
func (s *Surface) ClipDiameter(fixedOnly, ignoreOpen bool) float64 {
	if s.Diameter > 0 {
		return s.Diameter
	}
	if ignoreOpen {
		return 0
	}
	if !fixedOnly && s.ComputedDiameter > 0 {
		return s.ComputedDiameter
	}
	return s.MaxDiameter
}

// ReportDiameter is the clear diameter a report, plot or export uses: the
// fixed diameter, else the computed one, else the max cap (0 = no clip).
func (s *Surface) ReportDiameter() float64 {
	return s.ClipDiameter(false, false)
}

func (s *Surface) Radius() float64 {
	if s.Curvature == 0 {
		return 0
	}
	return 1.0 / s.Curvature
}

func (s *Surface) SetRadius(r float64) {
	if r == 0 {
		s.Curvature = 0
	} else {
		s.Curvature = 1.0 / r
	}
}

// Reflects reports whether the surface is a mirror (top-level `reflect: true`).
func (s Surface) Reflects() bool {
	return s.Reflect
}

// Bends reports whether any decenter step bends the beam frame for surfaces
// after this one (a scope of frame or both).
func (s Surface) Bends() bool {
	for _, d := range s.Decenter {
		if d.Scope.Bends() {
			return true
		}
	}
	return false
}

// TraceOptions carries opt-in non-physical relaxations for optimisation merit
// search traces. The zero value is the physical trace used by reports,
// clear-aperture fitting, performance evaluations and every ray-survival guard
// (constraints, field-alive/throughput guards, recovery and feasibility
// validation).
type TraceOptions struct {
	// AllowSurfaceCrossing lets a sequential ray intersect the vertex-side cap
	// of a surface whose hit lies behind the previous surface hit (the two
	// surfaces cross at that height, e.g. a negative edge thickness). The ray
	// keeps visiting the surface sequence on the backward extension of its line
	// (as CODE V / ZEMAX draw it) instead of missing the surface or landing on
	// the sphere's far side. Reports and guards leave this off; optimisation
	// enables it by default for smooth merit terms so a temporarily
	// self-intersecting trial lens keeps a continuous merit and the DLS solve
	// does not stall on lost rays.
	AllowSurfaceCrossing bool
	// ExemptApertureSurface is the ID of a surface whose clear aperture
	// (diameter / max_diameter / computed_diameter) is ignored by traces using
	// these options. It exists for the smooth optimisation merit objective: the
	// reference/image surface is where the merit measures the image, so an
	// explicitly declared sensor diameter must not distort the smooth merit.
	// Ray-survival guards, constraints, recovery, validation and reports leave
	// it off and clip normally, so the delivered throughput is one physical
	// definition everywhere. 0 disables the exemption.
	ExemptApertureSurface int
}

type RayState struct {
	Origin    Vec3 `yaml:"origin"`
	Direction Vec3 `yaml:"direction"`
}

type PassThroughTarget struct {
	Surface    int    `yaml:"surface"`
	Coordinate Vec3   `yaml:"coordinate"`
	Variable   string `yaml:"variable,omitempty"` // "direction" (default) or "origin"
}

type Ray struct {
	ID          string             `yaml:"id"`
	Wavelength  float64            `yaml:"wavelength"`
	Initial     RayState           `yaml:"initial"`
	Aim         *Vec3              `yaml:"aim,omitempty"`
	PassThrough *PassThroughTarget `yaml:"pass_through,omitempty"`
	Path        []int              `yaml:"path"`
	Jones       JonesVector        `yaml:"-"`
	// InitialField optionally overrides the 3D input electric field. When nil,
	// the field is initialised from Jones as (Ex, Ey, 0) in global coordinates.
	InitialField *Vec3C `yaml:"-"`
	// IndexByMaterial, when non-nil, is a read-only map from a surface material
	// to its refractive index at Wavelength, shared by every ray of one trace so
	// TraceRay need not hit the catalog's locked index cache per surface per
	// ray. Callers tracing many rays through the same system should fill it once.
	IndexByMaterial map[Material]float64 `yaml:"-"`
	// SurfaceIndices, when non-nil and parallel to surfaces, is each surface's
	// material refractive index at Wavelength. Shared by every ray of one trace,
	// it lets TraceRayInto resolve n1/n2 by surface position instead of hashing
	// Material keys on every surface hit.
	SurfaceIndices []float64 `yaml:"-"`
	// PathRanks, when non-nil and parallel to Path, is each path entry's index
	// in surfaces (-1 when absent), shared by every ray of one trace to avoid
	// rescanning surfaces per ray.
	PathRanks         []int `yaml:"-"`
	SkipApertureCheck bool  `yaml:"-"`
	// SkipComputedApertureCheck makes the trace use only the fixed diameter
	// and the max cap: a fit surface's computed_diameter is ignored. The
	// solver (optimize / escape / pso) sets it so clear apertures do not
	// constrain the search.
	SkipComputedApertureCheck bool `yaml:"-"`
	// IgnoreOpenApertureCaps opens surfaces without a fixed diameter entirely
	// (computed and max), so the fit measures the required clear aperture from
	// the true beam instead of a cap-clipped one. Fixed apertures still clip.
	IgnoreOpenApertureCaps bool `yaml:"-"`
	// Lenient, when true, traces the ray through all surfaces without enforcing
	// aperture checks, and continues past surfaces the ray misses
	// or undergoes TIR at, recording each failure in the per-surface result.
	// Chief rays and marginal rays use Lenient mode so they trace as far as the
	// geometry allows even when partially vignetted.
	Lenient bool `yaml:"lenient,omitempty"`
	// VirtualMiss, when true, extends the ray to the vertex tangent plane of a
	// surface it misses (recording a Virtual result at that point) instead of
	// stopping, so the surfaces beyond the miss still report a beam. It is the
	// geometric-envelope (extents) trace's scaffolding for feasibility
	// continuation; a physical merit trace leaves it false.
	VirtualMiss bool `yaml:"-"`
	// SkipField omits the 3D polarization-field propagation (SurfaceResult.Field
	// stays zero). Grid traces reduce each ray to position/OPL/intensity, so the
	// per-surface Jones basis transport is dead work there; every field-using
	// trace (wavefront, PSF, `list rays`) leaves it false.
	SkipField bool `yaml:"-"`
	// SoftTrace, when true, traces the ray through every surface recording the
	// signed clearance of each failure condition (aperture, TIR, missed
	// surface) instead of stopping: an over-aperture ray still refracts, a TIR
	// ray reflects, and a missed ray is extended to the surface's vertex
	// tangent plane. The recorded margins
	// let the soft_spot_rms merit build a smooth survival weight and progress.
	// It does not change the physical failure semantics of any other trace.
	SoftTrace bool `yaml:"-"`
	// AllowSurfaceCrossing forwards types.TraceOptions.AllowSurfaceCrossing:
	// the intersection root may lie behind the current ray point when the
	// sequential surfaces cross (optimiser merit traces enable it).
	AllowSurfaceCrossing bool `yaml:"-"`
	// ExemptApertureSurface forwards types.TraceOptions.ExemptApertureSurface:
	// the surface whose clear aperture is ignored (0 disables it).
	ExemptApertureSurface int `yaml:"-"`
	// IncludeErrorSurfaces, when true, appends a MISSED SurfaceResult for the
	// surface where a non-lenient trace stops (aperture, TIR, missed,
	// surface-not-found), so the partial result shows where the ray
	// stopped. Only the error code is set; detail fields stay empty.
	IncludeErrorSurfaces bool `yaml:"-"`
}

type SurfaceResult struct {
	SurfaceID   int             `yaml:"surface_id"`
	Position    Vec3            `yaml:"position"`
	Direction   Vec3            `yaml:"direction"`
	Interaction InteractionType `yaml:"interaction"`
	Thickness   float64         `yaml:"thickness"`
	OPL         float64         `yaml:"opl"`
	Jones       JonesVector     `yaml:"jones"`
	// Field is the propagated 3D complex electric field in global coordinates
	// at this surface, produced by the polarized ray tracer.
	Field      Vec3C   `yaml:"-"`
	IntensityS float64 `yaml:"intensity_s"`
	IntensityP float64 `yaml:"intensity_p"`
	ErrorCode  string  `yaml:"error_code,omitempty"`
	// Per-surface detail (populated only when --details is active).
	AngleOfIncidence *float64 `yaml:"angle_of_incidence,omitempty"` // degrees
	N1               *float64 `yaml:"n1,omitempty"`                 // incident refractive index
	N2               *float64 `yaml:"n2,omitempty"`                 // emergent refractive index
	Rs               *float64 `yaml:"rs,omitempty"`                 // s-polarization Fresnel amplitude reflection
	Rp               *float64 `yaml:"rp,omitempty"`                 // p-polarization Fresnel amplitude reflection
	Ts               *float64 `yaml:"ts,omitempty"`                 // s-polarization Fresnel amplitude transmission
	Tp               *float64 `yaml:"tp,omitempty"`                 // p-polarization Fresnel amplitude transmission
	IntensityRs      *float64 `yaml:"intensity_rs,omitempty"`       // s-polarization power reflection (Rs^2)
	IntensityRp      *float64 `yaml:"intensity_rp,omitempty"`       // p-polarization power reflection (Rp^2)
	CoatingRs        *float64 `yaml:"coating_rs,omitempty"`         // coating power reflection s
	CoatingRp        *float64 `yaml:"coating_rp,omitempty"`         // coating power reflection p
	CoatingTs        *float64 `yaml:"coating_ts,omitempty"`         // coating power transmission s
	CoatingTp        *float64 `yaml:"coating_tp,omitempty"`         // coating power transmission p

	// EffectiveDiameter is the clear diameter the trace enforced at this
	// surface: fixed diameter, else computed diameter, else max cap (0 = no
	// aperture). ApertureMargin is the signed radial clearance to that rim in
	// the surface-local frame (EffectiveDiameter/2 - hypot(X, Y)): positive
	// inside, zero on the rim and negative outside (a clip). Both are recorded
	// whenever an aperture was enforced, so a trace result carries the margin
	// `list rays` reports without re-tracing.
	EffectiveDiameter float64 `yaml:"effective_diameter,omitempty"`
	ApertureMargin    float64 `yaml:"aperture_margin,omitempty"`
	HasApertureMargin bool    `yaml:"-"`

	// Signed soft margins recorded by a SoftTrace ray. Aperture/miss margins
	// are in mm and TIR is in rad; a positive value is a pass with that
	// clearance, zero is the boundary and negative is a violation. Aperture
	// margins are always recorded (HasApertureMargin above); TIR and miss
	// margins only exist on a soft trace.
	HasTIRMargin  bool    `yaml:"-"`
	TIRMargin     float64 `yaml:"-"`
	HasMissMargin bool    `yaml:"-"`
	MissMargin    float64 `yaml:"-"`
}

type RayResult struct {
	ID         string          `yaml:"id"`
	Wavelength float64         `yaml:"wavelength"`
	Error      string          `yaml:"error,omitempty"`
	ErrorCode  string          `yaml:"error_code,omitempty"`
	Surfaces   []SurfaceResult `yaml:"surfaces"`
	OPLTotal   float64         `yaml:"opl_total"`
	IntensityS float64         `yaml:"intensity_s"`
	IntensityP float64         `yaml:"intensity_p"`
}

type RefractiveIndexEntry struct {
	Wavelength float64 `yaml:"wavelength"`
	Value      float64 `yaml:"index"`
}

type RefractiveIndexTable []RefractiveIndexEntry

func (t *RefractiveIndexTable) UnmarshalYAML(node *yaml.Node) error {
	switch node.Kind {
	case yaml.SequenceNode:
		var list []RefractiveIndexEntry
		if err := node.Decode(&list); err != nil {
			return err
		}
		*t = list
		return nil
	case yaml.MappingNode:
		var compact struct {
			Index      []float64 `yaml:"index"`
			Wavelength []float64 `yaml:"wavelength"`
		}
		if err := node.Decode(&compact); err != nil {
			return err
		}
		if len(compact.Index) != len(compact.Wavelength) {
			return fmt.Errorf("refractive_indices: index and wavelength arrays must have same length (got %d vs %d)", len(compact.Index), len(compact.Wavelength))
		}
		*t = make(RefractiveIndexTable, len(compact.Index))
		for i := range compact.Index {
			(*t)[i] = RefractiveIndexEntry{
				Wavelength: compact.Wavelength[i],
				Value:      compact.Index[i],
			}
		}
		return nil
	default:
		return fmt.Errorf("refractive_indices must be a list of {wavelength, index} or a map with index and wavelength arrays")
	}
}

func (t RefractiveIndexTable) MarshalYAML() (interface{}, error) {
	index := make([]float64, len(t))
	wavelength := make([]float64, len(t))
	for i, e := range t {
		index[i] = e.Value
		wavelength[i] = e.Wavelength
	}
	return struct {
		Index      []float64 `yaml:"index"`
		Wavelength []float64 `yaml:"wavelength"`
	}{Index: index, Wavelength: wavelength}, nil
}

type Glass struct {
	Type              GlassType            `yaml:"type,omitempty"`
	Key               string               `yaml:"key,omitempty"`
	Name              string               `yaml:"name,omitempty"`
	Label             string               `yaml:"label,omitempty"`
	Manufacturer      string               `yaml:"manufacturer,omitempty"`
	DispersionFormula DispersionFormula    `yaml:"dispersion_formula,omitempty"`
	ND                float64              `yaml:"nd,omitempty"`
	VD                float64              `yaml:"vd,omitempty"`
	Coefficients      []float64            `yaml:"coefficients,omitempty"`
	WavelengthMin     float64              `yaml:"wavelength_range_min,omitempty"`
	WavelengthMax     float64              `yaml:"wavelength_range_max,omitempty"`
	Aliases           []string             `yaml:"aliases,omitempty"`
	RefractiveIndices RefractiveIndexTable `yaml:"refractive_indices,omitempty"`
}

type GlassCatalog struct {
	Directory         string   `yaml:"directory,omitempty"`
	Files             []string `yaml:"files,omitempty"`
	Entries           []Glass  `yaml:"entries,omitempty"`
	ManufacturerOrder []string `yaml:"manufacturer_order,omitempty"`
}

type CoatingLayer struct {
	Material  string  `yaml:"material,omitempty"`
	Thickness float64 `yaml:"thickness"`
	N         float64 `yaml:"n,omitempty"`
}

type CoatingEntry struct {
	Name   string         `yaml:"name"`
	Layers []CoatingLayer `yaml:"layers"`
}

type CoatingCatalog struct {
	Entries []CoatingEntry `yaml:"entries,omitempty"`
}

type System struct {
	Surfaces    []Surface `yaml:"-"`
	StopSurface int       `yaml:"-"`
	// Pupil is the prepared entrance pupil (position and diameter). Nil means
	// the consumer should fall back to the stop / stop-free estimate.
	Pupil *ResolvedPupil `yaml:"-"`
	// Profile selects how a trace of this system measures it. The zero value is
	// the document's own behaviour (every aperture clips, the field's angle is
	// solved from its image height). The seed's evaluation sets the profile that
	// reproduces the device ray kernel, so a CPU run can be configured to
	// measure a layout exactly the way the device does.
	Profile TraceProfile `yaml:"-"`
	// GridWorkers bounds the goroutines one pupil-grid trace may use (0 = the
	// machine's CPU count). A caller that already runs many samples in parallel
	// sets it to 1: an inner pool on top of an outer one oversubscribes the
	// scheduler, and the confirmation of a screen-accepted batch is exactly that
	// case (the wall time there is scheduling, not rays).
	GridWorkers int `yaml:"-"`
	// TraceOptions carries opt-in non-physical relaxations for optimisation
	// traces (chief grid / wavefront / PSF merit paths forward it to the ray
	// tracer). Reports leave it at the zero value (physical trace).
	TraceOptions TraceOptions `yaml:"-"`
}

// TraceProfile is the measurement profile of one trace. Its zero value keeps
// the document's own behaviour; the fields that differ from it exist because the
// device's ray kernel measures a layout more simply (no diameters, one aim step,
// a fixed polar ring layout) and a seed run has to be able to reproduce that on
// the CPU.
type TraceProfile struct {
	// OpenApertures ignores every clear aperture and the stop. The kernel has no
	// diameters, so its survival is purely geometric.
	OpenApertures bool
	// OuterRim puts the polar grid's outermost ring on the pupil rim (the
	// kernel's ring/rings); false stops it inside at (i+1)/(rings+1).
	OuterRim bool
	// VignettingMap maps the pupil grid onto the field's vignetting ellipse
	// instead of dropping the points outside it (the kernel's behaviour).
	VignettingMap bool
	// AimRescale aims an image-height field by rescaling the chief direction
	// (the kernel's iteration) instead of solving the field angle.
	AimRescale bool
}

// ImageHeightMode selects how an image-height field's angle is resolved:
// real (default) inverts the traced real-chief-ray height at the start geometry
// and freezes the angle; paraxial computes atan(H/|EFL|) from the current
// paraxial EFL for every evaluation, so the field is always defined even when
// the real chief ray is blocked.
const (
	ImageHeightModeReal     = "real"
	ImageHeightModeParaxial = "paraxial"
)

type FieldDef struct {
	Angle           float64   `yaml:"angle"`
	ImageHeight     float64   `yaml:"image_height,omitempty"`
	ImageHeightMode string    `yaml:"image_height_mode,omitempty"`
	Height          float64   `yaml:"height,omitempty"`
	ObjectZ         float64   `yaml:"object_z,omitempty"`
	Direction       []float64 `yaml:"direction,omitempty"`
	Path            []int     `yaml:"path,omitempty"`
	// PupilFraction scales the fan's marginal-ray radius (1 = full pupil);
	// `seed --rays fan` uses it, the grid modes ignore it.
	PupilFraction float64 `yaml:"pupil_fraction,omitempty"`
	// Vignetting clips the field's entrance-pupil grid to the ZEMAX-style
	// vignetted pupil ellipse (see VignettingDef). Nil = no clipping.
	Vignetting *VignettingDef `yaml:"vignetting,omitempty"`
}

type ChiefInput struct {
	FieldAngles      []float64  `yaml:"field_angles,omitempty"`
	Fields           []FieldDef `yaml:"fields,omitempty"`
	ReferenceSurface int        `yaml:"reference_surface"`
	// Pupil is where the entrance pupil is (aperture_stop or
	// entrance_pupil_position). Absent = derive it from the estimated
	// aperture plane, unless Aperture supplies a diameter.
	Pupil *PupilConfig `yaml:"pupil,omitempty"`
	// Aperture is the brightness specification (entrance-pupil diameter,
	// F-number or numerical aperture).
	Aperture *ApertureConfig `yaml:"aperture,omitempty"`
	// LegacyStopSurface and LegacyPupilModel decode removed keys only to
	// reject them with the migration target; they are never written back.
	LegacyStopSurface int                   `yaml:"stop_surface,omitempty"`
	LegacyPupilModel  *LegacyPupilModelSpec `yaml:"pupil_model,omitempty"`
	NumRays           int                   `yaml:"num_rays"`
	NumRings          int                   `yaml:"num_rings,omitempty"`
	NumSpokes         int                   `yaml:"num_spokes,omitempty"`
	GridType          GridType              `yaml:"grid_type,omitempty"`
	DumpMap           bool                  `yaml:"dump_map,omitempty"`
	PassThrough       *PassThroughTarget    `yaml:"pass_through,omitempty"`
	// ChiefRayDefinition selects how each field's chief ray is constructed:
	// entrance_pupil_centre | centroid | vignetting_centre ("" = the
	// per-system default: vignetting_centre when the pupil position is
	// prescribed by chief.pupil, centroid otherwise). The
	// entrance_pupil_centre and vignetting_centre definitions need a
	// prescribed pupil; a pass_through target takes precedence over them.
	ChiefRayDefinition string `yaml:"chief_ray_definition,omitempty"`
	// ReferenceWavelength is the system reference wavelength (mm) used for
	// chief-ray and paraxial calculations. The effective value is written back
	// by commands that resolve it.
	ReferenceWavelength float64 `yaml:"reference_wavelength"`
	// WavelengthSet selects the per-wavelength stats set: "design" (config
	// table, default when it has wavelengths), "spectral" (document spectrum)
	// or "custom" (Wavelengths).
	WavelengthSet string `yaml:"wavelength_set,omitempty"`
	// Wavelengths is the explicit set for WavelengthSet: custom.
	Wavelengths []WavelengthSample `yaml:"wavelengths,omitempty"`
}

type RayInput struct {
	Polarization JonesVector `yaml:"polarization,omitempty"`
	Rays         []Ray       `yaml:"rays"`
	// Lenient relaxes ray tracing: skip aperture checks and continue past
	// missed surfaces and TIR (the trace --lenient flag). The
	// effective value (flag wins over YAML) is written back on output.
	Lenient bool `yaml:"lenient,omitempty"`
}

// RayTraceConfig configures a single-ray trace via `trace single`.
// All fields are optional; CLI flags override YAML values.
type RayTraceConfig struct {
	Origin      []float64 `yaml:"origin,omitempty"`
	Direction   []float64 `yaml:"direction,omitempty"`
	Aim         []float64 `yaml:"aim,omitempty"`
	AngleYZ     *float64  `yaml:"angle_yz,omitempty"`
	PassThrough []float64 `yaml:"pass_through,omitempty"` // [surface, Y, X]
	Path        []int     `yaml:"path,omitempty"`
	Wavelength  float64   `yaml:"wavelength,omitempty"`
	ID          string    `yaml:"id,omitempty"`
	Lenient     bool      `yaml:"lenient,omitempty"`
	Details     bool      `yaml:"details,omitempty"`
}

type FieldItem struct {
	ID          int     `yaml:"id"`
	AngleDeg    float64 `yaml:"angle_deg"`
	ImageHeight float64 `yaml:"image_height,omitempty"`
	// ImageHeightMode selects how the optimizer resolves this image-height
	// field's angle: "real" (default) inverts the traced height at the start
	// geometry and freezes it; "paraxial" computes atan(H/|EFL|) from the
	// current paraxial EFL on every evaluation. See ImageHeightMode*.
	ImageHeightMode string `yaml:"image_height_mode,omitempty"`
	// ImageHeightKind preserves the external tool's image-height definition:
	// "paraxial" or "real". Empty means the tool-neutral default (paraxial
	// when exporting to Optiland).
	ImageHeightKind string    `yaml:"image_height_kind,omitempty"`
	Height          float64   `yaml:"height,omitempty"`
	ObjectZ         float64   `yaml:"object_z,omitempty"`
	Direction       []float64 `yaml:"direction,omitempty"`
	Weight          float64   `yaml:"weight"`
	// PupilFraction scales the fan's marginal-ray radius (1 = the full
	// prescribed pupil). `seed --rays fan` reads it per field; the grid modes
	// ignore it.
	PupilFraction float64 `yaml:"pupil_fraction,omitempty"`
	// Vignetting clips the field's entrance-pupil grid to the ZEMAX-style
	// vignetted pupil ellipse (see VignettingDef). Nil = no clipping.
	Vignetting *VignettingDef `yaml:"vignetting,omitempty"`
}

// VignettingDef is a per-field entrance-pupil ellipse clip in the ZEMAX
// vignetting-factor convention (VDX/VDY/VCX/VCY/VANN). Relative to the nominal
// entrance pupil of radius R centred on the pupil centre, the vignetted pupil
// is an ellipse centred at (DecenterX·R, DecenterY·R) with semi-axes
// (1−CompressionX)·R and (1−CompressionY)·R, rotated by atan(Tangent).
// All-zero factors describe no vignetting.
type VignettingDef struct {
	DecenterX    float64 `yaml:"decenter_x"`
	DecenterY    float64 `yaml:"decenter_y"`
	CompressionX float64 `yaml:"compression_x"`
	CompressionY float64 `yaml:"compression_y"`
	Tangent      float64 `yaml:"tangent,omitempty"`
}

// IsZero reports whether no vignetting clip is active.
func (v *VignettingDef) IsZero() bool {
	return v == nil || (v.DecenterX == 0 && v.DecenterY == 0 &&
		v.CompressionX == 0 && v.CompressionY == 0 && v.Tangent == 0)
}

// Contains reports whether the point (x, y) at the entrance-pupil plane (both
// relative to the nominal pupil centre) survives the vignetted-pupil clip for
// the nominal entrance-pupil radius R. An absent/zero vignetting passes every
// point inside the unit circle.
func (v *VignettingDef) Contains(x, y, radius float64) bool {
	if v == nil {
		return true
	}
	theta := math.Atan(v.Tangent)
	ct := math.Cos(theta)
	st := math.Sin(theta)
	dx := x - v.DecenterX*radius
	dy := y - v.DecenterY*radius
	sx := (1 - v.CompressionX) * radius
	sy := (1 - v.CompressionY) * radius
	if sx <= 0 || sy <= 0 {
		return false
	}
	// Rotate into the ellipse frame: u along the major axis (at angle -theta).
	u := dx*ct + dy*st
	vr := -dx*st + dy*ct
	norm := (u*u)/(sx*sx) + (vr*vr)/(sy*sy)
	return norm <= 1
}

type WavelengthItem struct {
	ID     int     `yaml:"id"`
	Value  float64 `yaml:"value"`
	Label  string  `yaml:"label,omitempty"`
	Weight float64 `yaml:"weight"`
}

type RayPath struct {
	ID            string `yaml:"id"`
	ObjectSurface int    `yaml:"object_surface"`
	ImageSurface  int    `yaml:"image_surface"`
	StopSurface   int    `yaml:"stop_surface"`
}

type MeritTerm struct {
	Kind                 string  `yaml:"kind"`
	Field                int     `yaml:"field"`
	Wavelength           float64 `yaml:"wavelength"`
	ComparisonWavelength float64 `yaml:"comparison_wavelength,omitempty"`
	// WavelengthSet expands a term over a resolved wavelength set:
	// "design" (configs[].wavelengths), "spectral" (the document spectrum) or
	// "custom" (the term's own Wavelengths list). Empty keeps the single
	// Wavelength behaviour.
	WavelengthSet string `yaml:"wavelength_set,omitempty"`
	// Wavelengths is the explicit set for WavelengthSet: custom.
	Wavelengths []WavelengthSample `yaml:"wavelengths,omitempty"`
	// WavelengthWeight is filled by a wavelength_set expansion: the term's
	// resolved per-wavelength weight (0 = look it up by Wavelength, or 1).
	WavelengthWeight float64 `yaml:"-"`
	// ResolvedWavelengths carries the normalised set to an aggregate
	// (polychromatic_*) kind; expansion leaves it nil for expanded terms.
	ResolvedWavelengths []WavelengthSample `yaml:"-"`
	Target              float64            `yaml:"target,omitempty"`
	// Frequency is the spatial frequency in lp/mm for geometric MTF kinds
	// (geometric_mtf_sag/tan and their smooth cumulant_mtf_sag/tan surrogate).
	Frequency float64 `yaml:"frequency,omitempty"`
	// Fraction is the encircled-energy fraction for the spot_ee_radius kind
	// (0..1, default 0.8 = EE80). Ignored by other kinds.
	Fraction float64 `yaml:"fraction,omitempty"`
	// SoftAperture is the C¹ transition width of soft_spot_rms: the signed
	// margin (mm for aperture/miss, rad for TIR) over which the condition's
	// through-factor transitions. Aperture uses a failure-side ramp (passing
	// rays keep full weight; a violation fades from
	// 1 at the boundary to 0 at −SoftAperture); TIR/miss use a threshold ramp
	// (0 at the boundary, 1 at +SoftAperture). nil uses the built-in default
	// (0.05); a non-positive value is rejected and falls back to the default.
	SoftAperture *float64 `yaml:"soft_aperture,omitempty"`
	// ProgressWeight is the soft_spot_rms penalty per unit progress loss, in mm
	// (value = equal-weight soft spot RMS + ProgressWeight·(1 − mean progress)).
	// Passing rays have progress 1 so the term vanishes when the pupil clears.
	// nil uses the built-in default (0.05); explicit 0 reduces the term to the
	// soft spot RMS alone.
	ProgressWeight *float64 `yaml:"progress_weight,omitempty"`
	SurfaceSet     []int    `yaml:"surface_set"`
	Weight         float64  `yaml:"weight"`
	// Scale is an explicit normalization denominator for this term: the
	// residual becomes (value - target) / Scale before weighting. 0 = use the
	// automatic per-kind scale when optimization.merit_normalization is
	// enabled, else 1 (no normalization). Use it to make the weight
	// independent of the term's physical units (e.g. Scale = lambda for a
	// wavefront RMS, the Airy radius for a spot RMS).
	Scale float64 `yaml:"scale,omitempty"`
	// AutoWeight excludes this term from optimization.merit_auto_weighting
	// when explicitly false: its auto factor stays 1. Nil / true lets the
	// automatic weighting balance it when that section is active.
	AutoWeight *bool `yaml:"auto_weight,omitempty"`
}

// MeritNormalizationConfig enables automatic per-term scale normalization so
// the merit weights are comparable across term kinds: each term's residual is
// divided by a characteristic scale before weighting, so weight 1 means "a
// residual of one characteristic unit". Length-valued aberration kinds
// (spot_*, wavefront_* in mm, opd_rms, longitudinal/lateral_color) use the
// term's wavelength (mm) as the scale, i.e. the residual is measured in waves;
// kinds with no natural length scale (MTF, focal_length in mm, field_alive,
// ...) keep scale 1. Per-kind overrides and per-term scale= fields take
// precedence. Disabled by default (weights keep their raw units).
type MeritNormalizationConfig struct {
	Enabled bool `yaml:"enabled,omitempty"`
	// Scales overrides the automatic per-kind scale by merit kind
	// (e.g. spot_rms: 0.003, wavefront_rms_residual: 0.0005876).
	Scales map[string]float64 `yaml:"scales,omitempty"`
}

type MeritFunction struct {
	Type  string      `yaml:"type"`
	Terms []MeritTerm `yaml:"terms"`
}

// MeritAutoWeightingConfig configures automatic per-term merit-weight
// balancing (optimization.merit_auto_weighting). The designer's term weights
// remain the relative priority; a per-term auto factor a_i is adjusted so the
// active terms' contributions follow their target shares. Disabled by default
// (empty Mode is off).
type MeritAutoWeightingConfig struct {
	// Mode selects the policy: off (default), initial (measure at the
	// document's initial state and freeze), or adaptive (initialise as
	// initial, then update each update_interval-th DLS iteration; accepted by
	// optimize only).
	Mode string `yaml:"mode,omitempty"`
	// Share selects target contributions: weight (default, proportional to
	// the full base weight) or equal (same contribution per pool term).
	Share string `yaml:"share,omitempty"`
	// Smoothing is the adaptive log-update rate (0 freezes, 1 jumps); nil or
	// omitted defaults to 0.5. A pointer preserves an explicit zero.
	Smoothing *float64 `yaml:"smoothing,omitempty"`
	// MinFactor / MaxFactor clamp the auto factor a_i (defaults 1e-6 / 1e6).
	MinFactor float64 `yaml:"min_factor,omitempty"`
	MaxFactor float64 `yaml:"max_factor,omitempty"`
	// MinResidual is the relative contribution floor (fraction of the pool
	// total, default 1e-12) below which a term is left untouched.
	MinResidual float64 `yaml:"min_residual,omitempty"`
	// UpdateInterval is the adaptive update cadence in DLS iterations
	// (default/0/1 = every iteration).
	UpdateInterval int `yaml:"update_interval,omitempty"`
	// FixedKinds lists merit kinds whose terms always keep a_i = 1.
	FixedKinds []string `yaml:"fixed_kinds,omitempty"`
}

// MeritMode is one named term list of a conditional merit schedule. When a
// config declares merit_modes, the active `optimization.merit_schedule` mode's
// terms replace the config's fixed `merit`.
type MeritMode struct {
	Name    string      `yaml:"name"`
	NumRays int         `yaml:"num_rays,omitempty"`
	Terms   []MeritTerm `yaml:"terms"`
}

// MeritScheduleMode assigns one mode a weight that interpolates between
// WeightFrom (at metric == anchor_from) and WeightTo (at metric == anchor_to).
type MeritScheduleMode struct {
	Name       string  `yaml:"name"`
	WeightFrom float64 `yaml:"weight_from"`
	WeightTo   float64 `yaml:"weight_to"`
	// BackFocusType selects the back-focus solve type when this mode is
	// dominant (weight >= dominant_threshold). Valid values: "paraxial",
	// "spot", "wavefront", or "" (use the fixed type from back_focus_solve).
	BackFocusType string `yaml:"back_focus_type,omitempty"`
}

// MeritScheduleConfig configures the smooth merit blend
// (`optimization.merit_schedule`). The total merit becomes
// Σ_configs w_cfg · Σ_modes w_k(s(x)) · M_{cfg,k}(x) where s is a scalar state
// metric and each mode weight w_k is a monotone curve between the anchors.
type MeritScheduleConfig struct {
	// Metric is the state signal driving the blend: merit_ratio (default),
	// iteration, glass_role (the glass-role residual magnitude summed
	// over GlassSurfaces across all configs), spot_diffraction (the
	// per-field weighted-average geometric spot RMS / Airy radius, normalised
	// by the initial value so the metric always starts at 1.0 and drops as the
	// geometric spot shrinks toward the diffraction limit), or ray_validity
	// (the minimum relaxed beam clearance over every config and field, measured
	// against each surface's beam_clearance target when declared (else 0.5 mm),
	// clamped to [0,1]; 0 while a clear aperture clips, 1 when every measured
	// aperture meets its target — the metric for a paraxial-to-real homotopy).
	Metric string `yaml:"metric"`
	// Curve is the interpolation shape between the anchors: linear (default),
	// sigmoid, or step (a hard mode switch at the midpoint).
	Curve string `yaml:"curve"`
	// AnchorFrom/AnchorTo bound the metric range over which the weights ramp
	// (t = clamp((s − anchor_from)/(anchor_to − anchor_from), 0, 1)).
	AnchorFrom float64 `yaml:"anchor_from"`
	AnchorTo   float64 `yaml:"anchor_to"`
	// GlassSurfaces are the glass surface IDs evaluated for the glass_role
	// metric (required when Metric is glass_role).
	GlassSurfaces []int `yaml:"glass_surfaces,omitempty"`
	// MetricAggregation combines the per-field spot/Airy ratios into one
	// scalar for the spot_diffraction metric: mean (config×field weighted
	// average, default) or max (worst field).
	MetricAggregation string              `yaml:"metric_aggregation,omitempty"`
	Modes             []MeritScheduleMode `yaml:"modes"`
}

type Config struct {
	ID          string           `yaml:"id"`
	Name        string           `yaml:"name"`
	Weight      float64          `yaml:"weight"`
	Active      bool             `yaml:"active"`
	Fields      []FieldItem      `yaml:"fields"`
	Wavelengths []WavelengthItem `yaml:"wavelengths"`
	RayPaths    []RayPath        `yaml:"ray_paths"`
	Surfaces    []Surface        `yaml:"surfaces"`
	// Pupil overrides chief.pupil for this config: a zoom position may image a
	// different stop (its own stop_surface) or state its own pupil plane.
	Pupil *PupilConfig `yaml:"pupil,omitempty"`
	// Aperture overrides chief.aperture for this config (a zoom position may
	// state its own F-number).
	Aperture *ApertureConfig `yaml:"aperture,omitempty"`
	// PreparedPupil is the runtime pupil this config resolves to (set by the
	// preparation pass; never serialised).
	PreparedPupil *ResolvedPupil `yaml:"-"`
	// LegacyPupilModel decodes the removed per-config pupil_model key only to
	// reject it with the migration target.
	LegacyPupilModel *LegacyPupilModelSpec `yaml:"pupil_model,omitempty"`
	Merit            *MeritFunction        `yaml:"merit,omitempty"`
	MeritModes       []MeritMode           `yaml:"merit_modes,omitempty"`
	Constraints      []ConstraintOperand   `yaml:"constraints,omitempty"`
	// Per-config ray pipeline. chief --all-configs writes each position's
	// chief_rays/rays here, and trace writes the results of every config that
	// carries per-config rays, so a multi-config plot draws each config's own
	// rays and no command mistakes one position's rays for another's. The
	// top-level chief_rays/results sections keep their single-config meaning
	// (the selected config, or the first one).
	ChiefRays []ChiefRayResult `yaml:"chief_rays,omitempty"`
	Rays      *RayInput        `yaml:"rays,omitempty"`
	Results   []RayResult      `yaml:"results,omitempty"`
}

type VariableTarget struct {
	Type   string `yaml:"type"`
	Config string `yaml:"config,omitempty"`
	ID     int    `yaml:"id"`
	Param  string `yaml:"param"`
}

type OptimizationVariable struct {
	Name   string         `yaml:"name"`
	Target VariableTarget `yaml:"target"`
	Min    float64        `yaml:"min"`
	Max    float64        `yaml:"max"`
	Step   float64        `yaml:"step,omitempty"`
	Active bool           `yaml:"active"`
}

type SharedVariableBinding struct {
	Config string  `yaml:"config"`
	ID     int     `yaml:"id"`
	Param  string  `yaml:"param"`
	Scale  float64 `yaml:"scale,omitempty"`
	Offset float64 `yaml:"offset,omitempty"`
}

type SharedVariable struct {
	Name     string                  `yaml:"name"`
	Min      float64                 `yaml:"min"`
	Max      float64                 `yaml:"max"`
	Active   bool                    `yaml:"active"`
	Bindings []SharedVariableBinding `yaml:"bindings"`
}

type LocalVariableDef struct {
	Name   string         `yaml:"name"`
	Config string         `yaml:"config"`
	Target VariableTarget `yaml:"target"`
	Min    float64        `yaml:"min"`
	Max    float64        `yaml:"max"`
	Active bool           `yaml:"active"`
}

// VariableLinkRelation defines how a linked variable is derived from its
// source: value = scale * source + offset. Defaults: scale=1, offset=0.
type VariableLinkRelation struct {
	Scale  float64 `yaml:"scale,omitempty"`
	Offset float64 `yaml:"offset,omitempty"`
}

// VariableLink defines a dependent variable whose value is computed from
// another variable (shared, local, or another link). The link does not
// contribute to the optimisation vector; its value is derived during
// applyVariables.
type VariableLink struct {
	Name     string               `yaml:"name"`
	Target   VariableTarget       `yaml:"target"`
	Source   string               `yaml:"source"`
	Relation VariableLinkRelation `yaml:"relation,omitempty"`
	Active   bool                 `yaml:"active"`
}

type ConstraintKind string

const (
	ConstraintEquality        ConstraintKind = "equality"
	ConstraintInequalityUpper ConstraintKind = "inequality_upper"
	ConstraintInequalityLower ConstraintKind = "inequality_lower"
	ConstraintBand            ConstraintKind = "band"
	ConstraintFuzzy           ConstraintKind = "fuzzy"
)

type ConstraintMeasure string

const (
	MeasureImageHeight   ConstraintMeasure = "image_height"
	MeasureIncidentAngle ConstraintMeasure = "incident_angle"
	MeasureThickness     ConstraintMeasure = "thickness"
	MeasureEFL           ConstraintMeasure = "efl"
	MeasureFocalLength   ConstraintMeasure = "focal_length"
	// MeasureBackFocalLength is the paraxial back focal distance: the last
	// surface vertex to the paraxial focus (paraxial.SecondPrincipalFocus).
	MeasureBackFocalLength       ConstraintMeasure = "back_focal_length"
	MeasureSystemLength          ConstraintMeasure = "system_length"
	MeasureSurfaceRange          ConstraintMeasure = "surface_range"
	MeasureEntrancePupilDiameter ConstraintMeasure = "entrance_pupil_diameter"
	MeasureEdgeThickness         ConstraintMeasure = "edge_thickness"
	MeasureDiameter              ConstraintMeasure = "diameter"
	MeasureFNumber               ConstraintMeasure = "f_number"
	MeasureBeamClearance         ConstraintMeasure = "beam_clearance"
	MeasureVignettingFactor      ConstraintMeasure = "vignetting_factor"
	MeasureBeamDiameter          ConstraintMeasure = "beam_diameter"
	// MeasureRimGap is the axial air clearance between two adjacent surfaces at
	// the shared clear-aperture rim (min of the two diameters), so a zoom whose
	// positions share one element cannot put two rims through each other.
	MeasureRimGap ConstraintMeasure = "rim_gap"
	// MeasureChiefImageHeight is the radial image height (mm) at the image
	// plane of the chief ray passing through the stop centre, traced with soft
	// continuation so a clipped ray still reports a continuous virtual height.
	// Use it with equality target H to drive an image-height field's real
	// height to H, together with chief_ray_margin to keep the ray passing.
	MeasureChiefImageHeight ConstraintMeasure = "chief_image_height"
	// MeasureChiefRayMargin is the worst signed soft margin of the stop-centre
	// chief ray (mm for aperture/miss, rad for TIR; positive passes). It is
	// linear outside the soft transition width, so a constraint keeps a
	// recovery gradient even when the ray is far outside an aperture.
	MeasureChiefRayMargin ConstraintMeasure = "chief_ray_margin"
	// MeasureChiefRayProgress is the soft cumulative progress of the
	// stop-centre chief ray (0..1; 1 when every surface condition passes).
	MeasureChiefRayProgress ConstraintMeasure = "chief_ray_progress"
)

type ConstraintOperand struct {
	ID      string            `yaml:"id"`
	Kind    ConstraintKind    `yaml:"kind"`
	Measure ConstraintMeasure `yaml:"measure"`
	Field   int               `yaml:"field,omitempty"`
	// FieldPos is the 1-based position in configs[].fields for internally
	// generated per-field constraints (0 = use Field as the declared field ID,
	// the normal user-facing behaviour). It distinguishes fields whose
	// declared IDs repeat, and is never serialised.
	FieldPos    int     `yaml:"-" json:"-"`
	Wavelength  float64 `yaml:"wavelength,omitempty"`
	Surface     int     `yaml:"surface,omitempty"`
	BackSurface int     `yaml:"back_surface,omitempty"`
	Target      float64 `yaml:"target,omitempty"`
	Lower       float64 `yaml:"lower,omitempty"`
	Upper       float64 `yaml:"upper,omitempty"`
	BandWidth   float64 `yaml:"band_width,omitempty"`
	Softness    float64 `yaml:"softness,omitempty"`
	Weight      float64 `yaml:"weight"`
	Active      bool    `yaml:"active"`
}

// GlassHullConfig selects the (nd, vd) region the glass variables are
// constrained to. Source chooses the geometry: "union" (default) unions the
// built-in full real-glass hull with every loaded catalogue glass (inline
// entries and AGF from --glass-dir); "builtin" uses the built-in hull only;
// "catalog" uses the loaded catalogue only; "explicit" uses the Glasses list
// only (>= 3 points required; falls back to "builtin" otherwise). The hull
// applies only when Enabled is true (a nil section is treated as enabled).
type GlassHullConfig struct {
	Enabled bool              `yaml:"enabled,omitempty"`
	Margin  float64           `yaml:"margin,omitempty"`
	Weight  float64           `yaml:"weight,omitempty"`
	Source  string            `yaml:"source,omitempty"`  // union (default) | builtin | catalog | explicit
	Glasses []GlassHullVertex `yaml:"glasses,omitempty"` // explicit mode: >= 3 required
	// GuardBand shrinks the hull used by the penalty by this fraction of the
	// hull radius, so the penalty's balance point sits that far inside the
	// true hull while feasibility is still judged against the true hull.
	// nil (absent) = default 0.01 (on); an explicit 0 disables it.
	GuardBand *float64 `yaml:"guard_band,omitempty"`
	// ExplorationWeightFactor scales the whole hull-penalty term during the
	// escape exploration phase (0 = escape, 0.5 = glass, 1 = clean), so the
	// search may cross the hull barrier between basins while the glass/clean
	// phases keep full wall strength. nil or 0 = default 0.1; 1 disables the
	// phase scaling.
	ExplorationWeightFactor *float64 `yaml:"exploration_weight_factor,omitempty"`
}

// GlassHullVertex is an explicit (nd, vd) point for the hull.
type GlassHullVertex struct {
	ND float64 `yaml:"nd"`
	VD float64 `yaml:"vd"`
}

// GlassAttractionConfig configures the soft-min potential field that pulls
// nd/vd glass variables toward the nearest real catalog glass during
// optimisation. The attraction supplements the glass convex hull: the hull
// prevents unphysical glass, the attraction actively pulls toward real glass.
type GlassAttractionConfig struct {
	Enabled bool   `yaml:"enabled,omitempty"`
	Catalog string `yaml:"catalog,omitempty"` // catalog key; "" = default catalog

	// Kernel selects the distance potential: "distance" (φ=r², default) or
	// "gaussian" (φ=1−exp(−r²/2σ²)).
	Kernel string `yaml:"kernel,omitempty"`

	// Sigma controls the gaussian kernel width. Ignored for distance kernel.
	SigmaND float64 `yaml:"sigma_nd,omitempty"`
	SigmaVD float64 `yaml:"sigma_vd,omitempty"`

	// Run-level weight schedule (same as merit_schedule anchors).
	WeightFrom float64 `yaml:"weight_from,omitempty"`
	WeightTo   float64 `yaml:"weight_to,omitempty"`

	// Metric drives the run-level weight ramp. "merit_ratio" (default for
	// escape), "iteration" (plain optimize), "run_iteration" (accumulates
	// across escape sub-solves).
	Metric string `yaml:"metric,omitempty"`

	// Anchor interpolation (same semantics as merit_schedule).
	AnchorFrom float64 `yaml:"anchor_from,omitempty"`
	AnchorTo   float64 `yaml:"anchor_to,omitempty"`
	Curve      string  `yaml:"curve,omitempty"` // linear (default) | sigmoid | step

	// Sensitivity-weighted per-glass vd scaling.
	SensitivityWeighted bool    `yaml:"sensitivity_weighted,omitempty"`
	SensitivityMetric   string  `yaml:"sensitivity_metric,omitempty"` // elasticity (default) | gradient
	SensitivityEMA      float64 `yaml:"sensitivity_ema,omitempty"`
	SensitivityPower    float64 `yaml:"sensitivity_power,omitempty"`
	SensitivityRef      string  `yaml:"sensitivity_ref,omitempty"` // mean (default) | max
	SensitivityScaleMin float64 `yaml:"sensitivity_scale_min,omitempty"`
	SensitivityScaleMax float64 `yaml:"sensitivity_scale_max,omitempty"`

	// Post-escape top-K refinement (integration B).
	PostRefine    bool `yaml:"post_refine,omitempty"`
	PostRefineTop int  `yaml:"post_refine_top_k,omitempty"`
}

// RegionActiveConfig configures the Okudaira Region Active Method: Lagrange
// multipliers with hysteresis for dynamic active-set management of inequality
// constraints. Equality constraints are always treated as active regardless
// of this setting.
type RegionActiveConfig struct {
	// Enabled turns on the region active method. Enabled by default when
	// present (nil or absent = disabled; explicit Enabled: true or just
	// presence enables it — resolved in the optimizer constructor).
	Enabled bool `yaml:"enabled,omitempty"`
	// EpsActivate is the threshold above which an inactive constraint becomes
	// active (violation > eps_activate). Default: 1e-3 (mm).
	EpsActivate float64 `yaml:"eps_activate,omitempty"`
	// EpsDeactivate is the threshold below which an active constraint becomes
	// inactive (violation < eps_deactivate AND lambda small). Default: 1e-4 (mm).
	// Must satisfy eps_activate > eps_deactivate for hysteresis.
	EpsDeactivate float64 `yaml:"eps_deactivate,omitempty"`
	// LambdaStep is the Lagrange multiplier update step size (alpha in
	// mu_k <- max(0, mu_k + alpha * g_k)). Default: 1.0.
	LambdaStep float64 `yaml:"lambda_step,omitempty"`
	// MaxLambda caps the Lagrange multiplier magnitude. Default: 1e6.
	MaxLambda float64 `yaml:"max_lambda,omitempty"`
}

type OptimizationConfig struct {
	Method    string  `yaml:"method"`
	Aggregate string  `yaml:"aggregate,omitempty"`
	Mu        float64 `yaml:"mu,omitempty"`
	MaxIter   int     `yaml:"max_iter,omitempty"`
	Tol       float64 `yaml:"tol,omitempty"`
	Epsilon   float64 `yaml:"epsilon,omitempty"`
	NumRays   int     `yaml:"num_rays,omitempty"`
	MuConMax  float64 `yaml:"mu_con_max,omitempty"`
	// MemLimitMB caps the Go heap (runtime/debug.SetMemoryLimit) so the GC
	// keeps the process under it. -1 disables the limit; 0 leaves it unset (the
	// GOMEMLIMIT environment variable / Go default applies). The --mem-limit
	// CLI flag overrides it (accepting 2GiB / 2048MiB / 2048 / -1).
	MemLimitMB float64 `yaml:"mem_limit_mb,omitempty"`
	// GridMargin inflates the launch-grid aperture (clamped to >= 1.0). Its
	// former name, aperture_margin, is a migration error.
	GridMargin      float64 `yaml:"grid_margin,omitempty"`
	JacobianWorkers int     `yaml:"jacobian_workers,omitempty"`
	// MinThroughputRatio enables an explicit minimum field throughput during
	// optimisation search: every config field receives a generated
	// vignetting_factor >= ratio constraint on the physical full prescribed-
	// pupil survival (the same number FieldThroughputs, zoom, chief and escape
	// validation use; the reference/image aperture clips it). 0 / absent leaves
	// the search unconstrained, preserving existing documents. The generated
	// constraint is search-only and is not written back into the document;
	// post-solve reports, snap/rank cost, clear-aperture fitting and
	// performance commands keep the physical trace.
	MinThroughputRatio float64 `yaml:"min_throughput_ratio,omitempty"`
	// MinThroughputWeight is the weight of the generated min-throughput
	// constraints (the DLS augmented Lagrangian / PSO penalty weight; <=0 uses
	// the built-in default). It only applies when MinThroughputRatio > 0.
	MinThroughputWeight float64 `yaml:"min_throughput_weight,omitempty"`
	// SurfaceGapMargin is the minimum axial separation (mm) the optimisation
	// search keeps at every glass edge and element-to-element air gap over the
	// sampled rim/beam profile. nil = default 0.01 mm; 0 disables the implicit
	// barrier; negative values are rejected by validation. This is a
	// geometry-only search guard: constraints, reports and diagnostics keep the
	// physical geometry and the final separation audit gates the returned point.
	SurfaceGapMargin *float64 `yaml:"surface_gap_margin,omitempty"`
	// SurfaceGapWeight is the merit weight of the implicit surface-gap barrier
	// (<=0 uses the built-in default). It only applies while SurfaceGapMargin > 0.
	SurfaceGapWeight float64 `yaml:"surface_gap_weight,omitempty"`
	// LegacyApertureMargin / LegacyApertureMarginMM decode the removed margin
	// keys only to reject them with the rename target.
	LegacyApertureMargin   float64 `yaml:"aperture_margin,omitempty"`
	LegacyApertureMarginMM float64 `yaml:"aperture_margin_mm,omitempty"`
	CentralDiff            bool    `yaml:"central_diff,omitempty"`
	BFGS                   bool    `yaml:"bfgs,omitempty"`
	// AllowSurfaceCrossing lets optimisation search evaluations intersect a
	// surface that lies behind the previous surface hit when the two surfaces
	// cross at that height (e.g. a negative edge thickness), keeping the ray in
	// the sequence instead of losing it or hitting the far side of the sphere.
	// This is a merit-smoothness relaxation only: constraints, ray-survival
	// guards, recovery, field resolution, feasibility validation and post-solve
	// reports always keep the physical rule. nil = enabled by default for the
	// smooth merit objective; set false to restore the physical merit trace.
	AllowSurfaceCrossing *bool `yaml:"allow_surface_crossing,omitempty"`
	// MaxFieldRecovery controls the opt-in optimisation search recovery that,
	// when the outermost field's rays stop passing, raises the worst signed
	// soft-ray margin locally within the variable bounds until the rays pass
	// again, then resumes normal optimisation. Absent or enabled: false leaves
	// it off; a present block enables it unless enabled is false.
	MaxFieldRecovery *MaxFieldRecoveryConfig `yaml:"max_field_recovery,omitempty"`
	Variables        []OptimizationVariable  `yaml:"variables,omitempty"`
	SharedVariables  []SharedVariable        `yaml:"shared_variables,omitempty"`
	LocalVariables   []LocalVariableDef      `yaml:"local_variables,omitempty"`
	VariableLinks    []VariableLink          `yaml:"variable_links,omitempty"`
	Constraints      []ConstraintOperand     `yaml:"constraints,omitempty"`
	GlassHull        *GlassHullConfig        `yaml:"glass_hull,omitempty"`
	GlassAttraction  *GlassAttractionConfig  `yaml:"glass_attraction,omitempty"`
	Escape           *EscapeConfig           `yaml:"escape,omitempty"`
	PSO              *PSOConfig              `yaml:"pso,omitempty"`
	Seed             *SeedConfig             `yaml:"seed,omitempty"`
	// Glass configures the top-level `rayweave glass` family: the ranked
	// candidate slots, the sweep campaign and the wavelengths it evaluates.
	Glass              *GlassConfig              `yaml:"glass,omitempty"`
	MeritSchedule      *MeritScheduleConfig      `yaml:"merit_schedule,omitempty"`
	MeritNormalization *MeritNormalizationConfig `yaml:"merit_normalization,omitempty"`
	MeritAutoWeighting *MeritAutoWeightingConfig `yaml:"merit_auto_weighting,omitempty"`
	// WavelengthNormalization selects how a wavelength_set expansion weights
	// its terms: "sum" (default) normalises the set to Σw = 1 so the expanded
	// term keeps its balance against the other terms; "none" keeps the raw
	// weights (ZEMAX WWGT semantics).
	WavelengthNormalization string                `yaml:"wavelength_normalization,omitempty"`
	Degenerate              *DegenerateConfig     `yaml:"degenerate,omitempty"`
	PowerSolve              *PowerSolveConfig     `yaml:"power_solve,omitempty"`
	BackFocusSolve          *BackFocusSolveConfig `yaml:"back_focus_solve,omitempty"`
	// CamSolve makes every merit evaluation re-solve the document's `cam:`
	// airspaces first: the zoom linkage (one detector, one EFL target per
	// position) is part of the geometry, not a variable, so a DLS step must not
	// be able to trade a cam airspace against the other positions. Requires a
	// `cam:` section; the cam surfaces must not also be optimization variables.
	CamSolve bool `yaml:"cam_solve,omitempty"`
	// DiffractionMTF configures the diffraction_mtf_sag / diffraction_mtf_tan
	// merit kinds (nil = built-in defaults).
	DiffractionMTF  *DiffractionMTFConfig  `yaml:"diffraction_mtf,omitempty"`
	RegionActive    *RegionActiveConfig    `yaml:"region_active,omitempty"`
	AdaptiveDamping *AdaptiveDampingConfig `yaml:"adaptive_damping,omitempty"`
	// WavefrontReference selects the reference point the wavefront merit
	// terms' paraboloid fit is measured against:
	//
	//	best_focus   (default) the per-field best focus — the defocus
	//	             coefficient then measures only the zonal focus spread
	//	             inside the field and is blind to field curvature
	//	image_plane  the delivered image plane — the defocus coefficient
	//	             then carries the image-plane focus error (field
	//	             curvature plus the system defocus), and the
	//	             wavefront_defocus term reports it as the equivalent
	//	             longitudinal focus shift in mm
	WavefrontReference string `yaml:"wavefront_reference,omitempty"`
	// Device selects the execution device for the heavy merit-evaluation path
	// (ray tracing). auto uses a hardware GPU when available, else CPU. cpu
	// keeps the reference float64 CPU path. gpu/software request a specific
	// device. When unset, optimize defaults to cpu and escape/pso default the
	// exploration phase to auto (clean/glass stay on CPU).
	Device *OptimizationDeviceConfig `yaml:"device,omitempty"`
	// FieldResolution is written back by optimize/escape/pso: for every config
	// field declared by image_height, the field angle the run resolved at its
	// start geometry (and froze for the whole run), the height that angle
	// delivers, and whether it delivers the declared one. It answers "which
	// fields did this run actually measure?" — a field it could not resolve was
	// optimised at the closest reachable angle instead, and this is the record
	// that says so. Fields declared by angle need no resolution and are omitted.
	FieldResolution []FieldResolution `yaml:"field_resolution,omitempty"`
}

// FieldResolution records how one config field declared by image_height was
// resolved at an optimisation's start geometry (see OptimizationConfig
// .FieldResolution).
type FieldResolution struct {
	// Config is the config the field belongs to ("" for a single-config run
	// whose config carries no id).
	Config string `yaml:"config,omitempty"`
	// FieldIndex is the position in configs[].fields, FieldID its declared id.
	FieldIndex int `yaml:"field_index"`
	FieldID    int `yaml:"field_id,omitempty"`
	// Requested is the declared image height (mm).
	Requested float64 `yaml:"requested_image_height"`
	// Reached is the image height (mm) the frozen angle delivers.
	Reached float64 `yaml:"delivered_image_height"`
	// AngleDeg is the frozen field angle (degrees).
	AngleDeg float64 `yaml:"angle_deg"`
	// Resolved reports whether the frozen angle delivers the requested height
	// (within the same tolerance `chief` accepts). A false entry means the run
	// optimised the closest reachable field, not the declared one.
	Resolved bool `yaml:"resolved"`
	// Mode is the field's image-height resolution mode ("real" or "paraxial";
	// empty = real).
	Mode string `yaml:"image_height_mode,omitempty"`
}

// ImageHeightTargetResult reports the stop-centre chief-ray evaluation of one
// image-height field at the final geometry: the paraxial (or frozen) field
// angle, the delivered real/virtual image height, the soft margin/progress,
// and whether the declared target height is satisfied by a passing ray.
type ImageHeightTargetResult struct {
	Config        string  `yaml:"config,omitempty"`
	FieldIndex    int     `yaml:"field_index"`
	FieldID       int     `yaml:"field_id,omitempty"`
	Mode          string  `yaml:"image_height_mode,omitempty"`
	TargetMM      float64 `yaml:"target_image_height"`
	AngleDeg      float64 `yaml:"angle_deg"`
	ImageHeightMM float64 `yaml:"image_height"`
	Reached       bool    `yaml:"reached"`
	MinMargin     float64 `yaml:"min_margin,omitempty"`
	Progress      float64 `yaml:"progress"`
	Satisfied     bool    `yaml:"satisfied"`
}

// MaxFieldRecoveryConfig configures the optimisation search recovery for a
// lost outermost field: when its rays stop passing, a local soft-margin search
// raises the worst signed ray margin within the declared variable bounds until
// the normal physical hard trace passes, then normal optimisation resumes. It
// is a search-only mechanism (post-solve reports and aperture/performance
// commands keep the physical trace) and is opt-in: omitting the block (or
// enabled: false) leaves it off.
type MaxFieldRecoveryConfig struct {
	// Enabled turns the recovery on (nil = on when the block is present,
	// explicit false = off).
	Enabled *bool `yaml:"enabled,omitempty"`
	// Step is the initial trust-region step in normalised variable coordinates
	// per recovery iteration (default 0.1, clamped to (0,1]).
	Step float64 `yaml:"step,omitempty"`
	// MaxSteps bounds the local recovery iterations tried per failure
	// (default 10).
	MaxSteps int `yaml:"max_steps,omitempty"`
	// MinSurvival is the outermost-field surviving-grid fraction that counts
	// as passing in addition to the chief ray (default 0.0 = only the chief
	// ray is checked; 1.0 = the full grid must pass).
	MinSurvival *float64 `yaml:"min_survival,omitempty"`
}

// MaxFieldRecoveryResult reports what the optimisation search recovery did
// during a solve (present only when it was attempted).
type MaxFieldRecoveryResult struct {
	Attempts int `yaml:"attempts,omitempty"`
	Repairs  int `yaml:"repairs,omitempty"`
	Steps    int `yaml:"steps,omitempty"`
	Failed   int `yaml:"failed,omitempty"`
}

// AdaptiveDampingConfig configures per-variable adaptive damping for the DLS
// solver. The solver uses μD where D is a diagonal matrix derived from
// Jacobian sensitivity, variable class, and accept/reject history. An empty
// config uses built-in class defaults (curvature 1.5×, thickness 0.5×,
// asphere 3.0×, etc.). YAML fields override individual parameters.
type AdaptiveDampingConfig struct {
	// SensitivityEMA is the exponential moving average coefficient for
	// smoothing the per-variable sensitivity across iterations (0 = no
	// smoothing, 0.7 = typical). Higher values reduce oscillation.
	SensitivityEMA float64 `yaml:"sensitivity_ema,omitempty"`
	// SensitivityFloor is the minimum value for the Hessian diagonal H_jj,
	// preventing division by zero for variables with zero Jacobian columns.
	SensitivityFloor float64 `yaml:"sensitivity_floor,omitempty"`
	// RatioMin/RatioMax clamp the per-variable sensitivity ratio q_j =
	// h_j / h_ref, preventing extreme damping values.
	RatioMin float64 `yaml:"ratio_min,omitempty"`
	RatioMax float64 `yaml:"ratio_max,omitempty"`
	// DampingMin/DampingMax clamp the final per-variable damping diagonal
	// d_j, ensuring numerical stability.
	DampingMin float64 `yaml:"damping_min,omitempty"`
	DampingMax float64 `yaml:"damping_max,omitempty"`
	// RejectBoost multiplies localFactor[j] for variables that contributed
	// significantly to a rejected step (default 2.0).
	RejectBoost float64 `yaml:"reject_boost,omitempty"`
	// AcceptRelax multiplies localFactor[j] toward 1.0 for variables that
	// contributed to an accepted step (default 0.85).
	AcceptRelax float64 `yaml:"accept_relax,omitempty"`
	// ContributionThreshold is the minimum normalised contribution |g_j δ_j|
	// / Σ|g δ| for a variable to be considered responsible for a rejected step
	// (default 0.10).
	ContributionThreshold float64 `yaml:"contribution_threshold,omitempty"`
	// Classes maps variable class names (curvature, thickness, diameter, nd,
	// vd, conic, asphere, shared) to per-class damping parameters. Unset
	// classes use built-in defaults.
	Classes map[string]DampingClassConfig `yaml:"classes,omitempty"`
	// Variables maps individual variable names to damping overrides that take
	// precedence over class settings.
	Variables map[string]DampingVarConfig `yaml:"variables,omitempty"`
}

// DampingClassConfig holds per-class damping parameters for a variable class
// (curvature, thickness, asphere, etc.).
type DampingClassConfig struct {
	// SensitivityPower is the exponent α applied to the sensitivity ratio:
	// q_j^α. Values > 1 amplify the difference between high and low
	// sensitivity variables; values < 1 compress it.
	SensitivityPower *float64 `yaml:"sensitivity_power,omitempty"`
	// Multiplier is the base class coefficient c applied to the damping
	// diagonal: d_j = q_j^α × c × localFactor. Higher values mean stronger
	// damping for the entire class.
	Multiplier *float64 `yaml:"multiplier,omitempty"`
}

// DampingVarConfig holds per-variable damping overrides. When a variable name
// matches an entry in AdaptiveDampingConfig.Variables, these values take
// precedence over the class-level settings.
type DampingVarConfig struct {
	SensitivityPower *float64 `yaml:"sensitivity_power,omitempty"`
	Multiplier       *float64 `yaml:"multiplier,omitempty"`
	// Min/Max override the global DampingMin/DampingMax for this variable.
	Min *float64 `yaml:"min,omitempty"`
	Max *float64 `yaml:"max,omitempty"`
}

// PupilMode selects how the entrance-pupil position is determined.
type PupilMode string

const (
	// PupilModeApertureStop: the entrance pupil is the paraxial image of
	// chief.pupil.stop_surface through the front group.
	PupilModeApertureStop PupilMode = "aperture_stop"
	// PupilModeEntrancePupilPosition: the entrance-pupil plane is given
	// outright by chief.pupil.axial_position.
	PupilModeEntrancePupilPosition PupilMode = "entrance_pupil_position"
	// PupilModeDerived: the document declares no pupil; the preparation pass
	// derives one from the estimated aperture plane.
	PupilModeDerived PupilMode = "derived"
)

// PupilConfig is the chief.pupil section: where the entrance pupil is. The
// mode is required and selects exactly one of stop_surface (aperture_stop) and
// axial_position (entrance_pupil_position).
type PupilConfig struct {
	Mode        PupilMode `yaml:"mode"`
	StopSurface int       `yaml:"stop_surface,omitempty"`
	// AxialPosition is a pointer so an entrance pupil at Z = 0 is
	// distinguishable from an omitted position.
	AxialPosition *float64 `yaml:"axial_position,omitempty"`
	// StopReference marks an aperture_stop whose surface is an aiming /
	// aberration reference rather than a clipping iris: the entrance-pupil
	// aperture defines the bundle and the stop surface is not used to clip it.
	StopReference bool `yaml:"stop_reference,omitempty"`
}

// ApertureConfig is the brightness specification: how much light the system
// takes in. Exactly one of the three units is set. The entrance-pupil diameter
// is the canonical quantity; the F-number (|EFL|/EPD) and the numerical
// aperture (1/(2·F/#)) are equivalent ways to state it.
type ApertureConfig struct {
	EntrancePupilDiameter float64 `yaml:"entrance_pupil_diameter,omitempty"`
	FNumber               float64 `yaml:"f_number,omitempty"`
	NumericalAperture     float64 `yaml:"numerical_aperture,omitempty"`
}

// ResolvedPupil is the runtime entrance pupil every consumer reads: the plane
// (axial position in the unfolded frame) and the diameter. It is produced by
// the resolver from the declared pupil and aperture, so chief, paraxial,
// constraints, PSF and the optimiser all see the same pupil.
type ResolvedPupil struct {
	Mode          PupilMode `yaml:"-"`
	StopSurface   int       `yaml:"-"`
	AxialPosition float64   `yaml:"-"`
	Diameter      float64   `yaml:"-"`
}

// LegacyPupilModelSpec decodes the removed pupil_model keys only so the
// parser can reject them with a migration message.
type LegacyPupilModelSpec struct {
	Mode             string  `yaml:"mode"`
	ReferenceSurface int     `yaml:"reference_surface,omitempty"`
	AxialPosition    float64 `yaml:"axial_position,omitempty"`
	Diameter         float64 `yaml:"diameter,omitempty"`
}

// PowerSolveConfig configures the power-preserving hard solve: the curvatures
// of the listed surfaces become dependent variables whose values are
// recomputed after every variable application so the thin-lens power of the
// element containing each surface stays equal to the initial (snapshot) power.
// This isolates glass-swap chromatic optimisation (LCA/TCA) from layout/power
// drift: the paraxial element powers — and therefore the nominal focal lengths
// — are held constant while only the dispersions (nd/vd) are free.
type PowerSolveConfig struct {
	// Enabled turns the power-preserving solve on. Surfaces default to empty
	// (no solve); even when Enabled the solve only touches listed surfaces, so
	// a user can enable it and enumerate exactly which elements to pin.
	Enabled bool `yaml:"enabled,omitempty"`
	// Surfaces are the surface IDs whose curvature is recomputed to preserve
	// the containing element's thin-lens power. Each must be a surface of a
	// refractive lens element (an air-separated singlet / the outer surface of
	// a cemented group); mirrors are skipped.
	Surfaces []int `yaml:"surfaces,omitempty"`
	// ColorScale multiplies the config's chromatic merit terms during the
	// glass phase, so the colour objective dominates while the cheap geometric
	// terms (Seidel / focal_length / glass_role) stay in the merit as a guardrail
	// against layout collapse. Zero or negative uses the built-in default.
	ColorScale float64 `yaml:"color_scale,omitempty"`
}

// DiffractionMTFConfig configures the diffraction_mtf_sag / diffraction_mtf_tan
// merit kinds: the in-optimization counterpart of the `focus mtf` gate
// measurement. Each term traces its field into the reference surface, runs the
// vector Huygens integral on the delivered image plane and reads the MTF at the
// term's `frequency` off that PSF — the same window, image-grid auto-enlargement
// and FFT the `psf` command reports, so a term value equals the reported value
// for the same state. Zero values select the built-in defaults.
type DiffractionMTFConfig struct {
	// NumRays is the target number of EFFECTIVE wavefront samples per field
	// (0 = 400, vs the gate's 1600: the merit needs the same kind of pupil
	// sampling, not the same photon budget). It is the count of samples that
	// SURVIVE the pupil, not the nominal grid size: a field with a prescribed
	// vignetting ellipse keeps only a fraction of the nominal pupil, so the
	// optimizer launches proportionally more to hit this target (saturating at
	// four times it). Measured on a diffraction-limited triplet at 10 c/mm,
	// 128 effective samples read ~0.20 below the 1600-ray gate value while 400
	// read within 0.005-0.02.
	NumRays int `yaml:"num_rays,omitempty"`
	// GridSize is the image-grid pixel count before auto-enlargement
	// (0 = the psf default of 64).
	GridSize int `yaml:"grid_size,omitempty"`
	// MaxGrid caps the auto-enlarged image grid (0 = the psf default, a
	// negative value disables the cap). Only the pixel count is capped — the
	// window is kept, since truncating the PSF would apply a box window whose
	// sinc first zero falsely zeroes the low-frequency MTF.
	MaxGrid int `yaml:"max_grid,omitempty"`
	// Polarizations lists the input polarization labels whose intensities are
	// averaged incoherently (0 = [RCP+LCP], matching a gate run that asks for
	// both circular states; [RCP] halves the cost once that equivalence has
	// been verified for the system at hand).
	Polarizations []string `yaml:"polarizations,omitempty"`
}

// BackFocusSolveConfig configures the back-focus solve: the thickness of a
// target surface is adjusted after every variable application so the image
// plane stays at the desired focus position. Three modes are available:
// paraxial (fast, paraxial trace), spot (real rays, geometric spot-RMS
// minimum) and wavefront (most accurate, best-focus shift from the coherent
// peak search). This is analogous to PowerSolveConfig but for the image-plane
// distance instead of element power.
type BackFocusSolveConfig struct {
	Enabled bool `yaml:"enabled,omitempty"`
	// Surface is the ID of the surface whose thickness will be adjusted.
	// 0 (default) means auto-detect: the last lens surface before the image
	// plane (skipping air-gap / filter surfaces).
	Surface int `yaml:"surface,omitempty"`
	// Type selects the focus computation method: "paraxial" (default),
	// "spot" (geometric spot-RMS minimum), "wavefront" (coherent best
	// focus) or "white" (the wavelength-weighted polychromatic focus).
	Type string `yaml:"type,omitempty"`
	// Objective selects the metric a "white" solve optimises: "spot"
	// (default, closed form) or "wavefront" (weighted per-field best-focus
	// distances).
	Objective string `yaml:"objective,omitempty"`
	// WavelengthSet selects the wavelengths a "white" solve combines:
	// "design" (configs[].wavelengths, default), "spectral" (the document
	// spectrum) or "custom" (Wavelengths).
	WavelengthSet string `yaml:"wavelength_set,omitempty"`
	// Wavelengths is the explicit set for WavelengthSet: custom.
	Wavelengths []WavelengthSample `yaml:"wavelengths,omitempty"`
	// Spectrum is the document spectrum, filled by the command layer before
	// the solve; it is not parsed from this section.
	Spectrum *SpectralConfig `yaml:"-"`
	// ReferenceSurface for the wavefront and spot types (default: last
	// optical surface).
	ReferenceSurface int `yaml:"reference_surface,omitempty"`
	// NumRays for the wavefront and spot types (default: 200): the
	// pupil-grid rays traced per field and wavelength.
	NumRays int `yaml:"num_rays,omitempty"`
	// Wavelength for the wavefront and spot types (default: d-line).
	Wavelength float64 `yaml:"wavelength,omitempty"`
	// WeightType for the wavefront and spot types: "on_axis_only" (default,
	// fast), "uniform" (all fields equal), or "custom" (CustomWeights).
	WeightType string `yaml:"weight_type,omitempty"`
	// CustomWeights are the per-field weights when WeightType == "custom".
	CustomWeights []float64 `yaml:"custom_weights,omitempty"`
	// Schedule controls dynamic switching between the "paraxial", "spot" and
	// "wavefront" types based on the merit schedule's dominant mode. nil
	// disables dynamic switching (the static Type is used).
	Schedule *BackFocusScheduleConfig `yaml:"schedule,omitempty"`
}

// BackFocusScheduleConfig configures dynamic back-focus type switching.
// When the merit schedule is active and a mode's back_focus_type is set,
// the back-focus solve switches to that type when the mode's weight exceeds
// DominantThreshold.
type BackFocusScheduleConfig struct {
	// DominantThreshold is the minimum mode weight required to switch the
	// back-focus type to that mode's BackFocusType. Default: 0.5.
	DominantThreshold float64 `yaml:"dominant_threshold,omitempty"`
}

// DegenerateConfig configures the bounded penalty applied when a merit term
// cannot be evaluated (a pupil grid with no valid rays, or a wavefront fit
// that fails). Without it the legacy 1e6 sentinel feeds weight·1e12 into the
// merit and stalls the DLS line search. Values are in the metric's units (mm);
// each is clamped to the given default when unset.
type DegenerateConfig struct {
	SpotValue      float64 `yaml:"spot_value,omitempty"`
	OPDValue       float64 `yaml:"opd_value,omitempty"`
	WavefrontValue float64 `yaml:"wavefront_value,omitempty"`
}

// GlobalConfig is the configuration shared by every global optimisation
// method: the cycle budget, the worker pool, how a discovered point is
// deduplicated against the store, the stall policy and the feasibility
// validation. The `escape` and `pso` sections both embed it inline, so a knob
// written under one of them behaves identically under the other; each method
// adds its own section below (see EscapeConfig, PSOConfig). Nothing in it
// refers to a particular search strategy.
type GlobalConfig struct {
	MaxCycles         int     `yaml:"max_cycles,omitempty"`
	GlobalWorkers     int     `yaml:"global_workers,omitempty"`
	MaxSeconds        float64 `yaml:"max_seconds,omitempty"`
	DistanceThreshold float64 `yaml:"distance_threshold,omitempty"`
	// FingerprintDistanceThreshold is the design-fingerprint (element-power)
	// distance below which two candidates close in variable space are still the
	// same local minimum. A candidate is a repeat only when it is close in
	// variable space AND close in fingerprint space, so numerically-close but
	// structurally-different solutions are recorded as distinct minima. 0
	// disables the fingerprint criterion (variable distance only).
	FingerprintDistanceThreshold float64            `yaml:"fingerprint_distance_threshold,omitempty"`
	VariableWeights              map[string]float64 `yaml:"variable_weights,omitempty"`
	StallWindowFrac              float64            `yaml:"stall_window_frac,omitempty"`
	StallRelTol                  float64            `yaml:"stall_rel_tol,omitempty"`
	StallEarlyStop               *bool              `yaml:"stall_early_stop,omitempty"`
	InitialPerturb               float64            `yaml:"initial_perturb,omitempty"`
	// MinThroughputRatio overrides the default minimum fraction of valid rays
	// required for a converged point to be classified as feasible. Points with
	// fewer valid rays are marked infeasible. 0 uses the built-in default (0.3)
	// for validation. When positive it is also used to generate the explicit
	// per-field minimum-throughput search constraint (unless the general
	// optimization.min_throughput_ratio is set, which takes precedence).
	MinThroughputRatio float64 `yaml:"min_throughput_ratio,omitempty"`
	// ValidationNumRays overrides the pupil-grid ray count used by the
	// post-DLS feasibility validation. When unset (0), the validation uses
	// optimization.num_rays (the same resolution as the DLS merit grid).
	// A higher value (e.g. 64) checks throughput at finer sampling, preventing
	// valid low-ray-count solutions from being rejected as infeasible.
	ValidationNumRays int `yaml:"validation_num_rays,omitempty"`
	// ResourceGuard enables the resource self-monitor of a global run: it
	// samples the process and OS memory state and retires the least-productive
	// worker, one at a time with a cooldown, when pressure builds up. Disabled
	// unless the section is present with enabled: true.
	ResourceGuard *ResourceGuardConfig `yaml:"resource_guard,omitempty"`
	// Stream selects append-only streaming of the pipeline document to stdout
	// (the default). The settled parts are written when the run starts and one
	// global_result.minima entry is appended per discovered solution, so a run
	// killed mid-way still leaves a readable document behind; false restores
	// the legacy one-shot write performed after every cycle has finished. See
	// docs/escape.md.
	Stream *bool `yaml:"stream,omitempty"`
	// HullRescue enables the glass-hull rescue: a converged point classified
	// as a hull violation is projected back onto the hull (nearest facet,
	// nudged inside) and re-solved with a short clean DLS; a result that
	// passes validation is recorded as a feasible minimum instead of an
	// infeasible basin. nil = default on; false disables it.
	HullRescue *bool `yaml:"hull_rescue,omitempty"`
	// HullRescueIterFrac is the rescue DLS MaxIter as a fraction of the full
	// budget (default 0.25). 0 = default.
	HullRescueIterFrac float64 `yaml:"hull_rescue_iter_frac,omitempty"`
	// CleanDLS turns off the clean re-optimisation phase that closes each
	// cycle: the point the cycle records is the exploration result as-is (or
	// the glass-phase output when one ran), never gradient-refined. The clean
	// retry and the glass-hull rescue re-solve belong to the same phase and
	// are skipped with it. nil = default on; false disables the clean DLS.
	CleanDLS *bool `yaml:"clean_dls,omitempty"`
}

// OptimizationDeviceConfig selects the WebGPU/CPU device for merit evaluation.
// It mirrors the seed device config shape so the CLI flags (--device,
// --gpu-adapter, --allow-software) mean the same thing.
type OptimizationDeviceConfig struct {
	Mode          string `yaml:"mode,omitempty"`           // auto, gpu, cpu, software
	AllowSoftware bool   `yaml:"allow_software,omitempty"` // let auto use the software backend
	Adapter       string `yaml:"adapter,omitempty"`        // adapter index or name/vendor substring
}

// EscapeConfig configures the escape-function global optimisation loop
// (Ishiki-Ono style local-minimum escape for DLS). The shared cycle machinery
// lives in the embedded GlobalConfig; only the bump geometry and the
// escape-phase budget are specific to this method.
type EscapeConfig struct {
	GlobalConfig `yaml:",inline"`

	HInitial float64 `yaml:"h_initial,omitempty"`
	WInitial float64 `yaml:"w_initial,omitempty"`
	HMult    float64 `yaml:"h_mult,omitempty"`
	WMult    float64 `yaml:"w_mult,omitempty"`
	// EscapeIterFrac is the escape-phase DLS budget as a fraction of the full
	// cycle MaxIter (default 1/3).
	EscapeIterFrac float64 `yaml:"escape_iter_frac,omitempty"`
	// WSpan spreads the per-worker bump width as a fraction of WInitial, so
	// the workers escape on different length scales (default 2.0).
	WSpan float64 `yaml:"w_span,omitempty"`
}

// ResourceGuardConfig configures the escape resource self-monitor. Every field
// is optional; the defaults are noted per field.
type ResourceGuardConfig struct {
	Enabled *bool `yaml:"enabled,omitempty"`
	// CheckSeconds is the internal sampling interval (default 60).
	CheckSeconds float64 `yaml:"check_seconds,omitempty"`
	// ReportSeconds is the regular `resource` event cadence (default 600, ten
	// minutes). A material trend change emits an extra event immediately.
	ReportSeconds float64 `yaml:"report_seconds,omitempty"`
	// HeapCeilingMB triggers when the process HeapSys exceeds it. 0 = automatic
	// (30 % of the physical RAM, falling back to 4096 MB when the RAM is
	// unknown). It is the backstop behind the OS memory-pressure signal, so it
	// sits high enough not to retire workers while the system is healthy.
	HeapCeilingMB float64 `yaml:"heap_ceiling_mb,omitempty"`
	// PressureLevel triggers when the OS memory-pressure level reaches it
	// (macOS kern.memorystatus_vm_pressure_level: 1 normal, 2 warning,
	// 4 critical; Linux derives an equivalent level from PSI; default 2).
	// 0 disables the pressure condition. This is the primary signal.
	PressureLevel uint32 `yaml:"pressure_level,omitempty"`
	// PressureConsecutive is how many consecutive breaching checks the pressure
	// condition requires (default 2). The primary signal reacts faster than the
	// heap backstop, which uses Consecutive.
	PressureConsecutive int `yaml:"pressure_consecutive,omitempty"`
	// CompressionRate triggers when the compaction/swap activity rate (per
	// second, OS-specific counter) exceeds it. 0 disables the condition.
	CompressionRate float64 `yaml:"compression_rate,omitempty"`
	// Consecutive is how many consecutive breaching checks the heap-ceiling and
	// compaction backstops require (default 3).
	Consecutive int `yaml:"consecutive,omitempty"`
	// MinWorkers is the floor: the guard never retires below it. 0 = half the
	// configured global_workers.
	MinWorkers int `yaml:"min_workers,omitempty"`
	// RetireCooldownSeconds is the observation window after a retirement
	// (default 600): at most one worker is retired per window.
	RetireCooldownSeconds float64 `yaml:"retire_cooldown_seconds,omitempty"`
	// MidDLSStop also aborts the running DLS solve of a retired worker instead
	// of only stopping at the next cycle boundary (default false).
	MidDLSStop bool `yaml:"mid_dls_stop,omitempty"`
}

// PSOConfig configures the particle-swarm global optimiser, a plain
// multi-start search with no escape-function bumps. The shared cycle
// machinery lives in the embedded GlobalConfig; only the swarm behaviour is
// specific to this method.
type PSOConfig struct {
	GlobalConfig `yaml:",inline"`

	// SwarmSize is the number of particles per worker (default 30).
	SwarmSize int `yaml:"swarm_size,omitempty"`
	// PsoIterations is the number of PSO iterations per cycle (default 40).
	PsoIterations int `yaml:"pso_iterations,omitempty"`
	// Inertia is the starting velocity inertia weight. Linearly decays from
	// Inertia down to 0.4 over the iteration budget. 0 uses the built-in
	// starting value 0.9.
	Inertia float64 `yaml:"inertia,omitempty"`
	// Cognitive is the personal-best attraction coefficient c1 (default 1.494).
	Cognitive float64 `yaml:"cognitive,omitempty"`
	// Social is the global-best attraction coefficient c2 (default 1.494).
	Social float64 `yaml:"social,omitempty"`
	// VelocityClamp is the max velocity as a fraction of variable range (default 0.2).
	VelocityClamp float64 `yaml:"velocity_clamp,omitempty"`
	// InitSpread is the initial swarm spread as a fraction of variable range (default 0.1).
	InitSpread float64 `yaml:"init_spread,omitempty"`
	// ConstraintPenalty is the penalty weight for constraint violations (default 1000).
	ConstraintPenalty float64 `yaml:"constraint_penalty,omitempty"`
	// Gbest selects the scale the swarm's global best is ranked on:
	// "merit" (default) ranks gbest on the plain merit and leaves the
	// constraint repair to the cycle's DLS, "penalised" ranks it on
	// merit + constraint_penalty * sum(c^2) so an infeasible particle can
	// never become gbest on a lower raw merit. Personal best is always
	// ranked on the penalised fitness.
	Gbest string `yaml:"gbest,omitempty"`
}

// GlassAttractionPairResult reports the final glass-attraction state for one
// nd/vd glass variable pair.
type GlassAttractionPairResult struct {
	Name       string  `yaml:"name,omitempty"`
	ND         float64 `yaml:"nd"`
	VD         float64 `yaml:"vd"`
	NearestKey string  `yaml:"nearest_key,omitempty"`
	NearestND  float64 `yaml:"nearest_nd"`
	NearestVD  float64 `yaml:"nearest_vd"`
	Distance   float64 `yaml:"distance"` // normalised-space distance to nearest
	Scale      float64 `yaml:"scale"`    // sensitivity weight scale
}

// GlassAttractionResult reports the final glass-attraction state.
type GlassAttractionResult struct {
	Weight float64                     `yaml:"weight"`
	Pairs  []GlassAttractionPairResult `yaml:"pairs,omitempty"`
}

// SnapPairResult reports one nd/vd glass variable snapped to the nearest real
// catalog glass by `optimize snap`.
type SnapPairResult struct {
	SurfaceID int     `yaml:"surface_id"`
	Name      string  `yaml:"name,omitempty"` // catalog glass name
	FromND    float64 `yaml:"from_nd"`
	FromVD    float64 `yaml:"from_vd"`
	ToND      float64 `yaml:"to_nd"`
	ToVD      float64 `yaml:"to_vd"`
	Distance  float64 `yaml:"distance"` // normalised distance before snapping
}

// SnapResult reports the outcome of `optimize snap`: each declared nd/vd glass
// variable replaced by its nearest real catalog glass, and the resulting change
// in the (attraction/hull-excluded) optical merit.
type SnapResult struct {
	BeforeMerit float64          `yaml:"before_merit"`
	AfterMerit  float64          `yaml:"after_merit"`
	Cost        float64          `yaml:"cost"`     // after - before
	CostPct     float64          `yaml:"cost_pct"` // 100*(after-before)/before
	Pairs       []SnapPairResult `yaml:"pairs,omitempty"`
}

type OptimizationResult struct {
	Status      string                  `yaml:"status"`
	Iterations  int                     `yaml:"iterations"`
	Reason      string                  `yaml:"reason,omitempty"`
	Interrupted bool                    `yaml:"interrupted,omitempty"`
	Constraints []ConstraintMeasurement `yaml:"constraints,omitempty"`
	// Merit-schedule state: the mode with the largest final weight and the
	// final per-mode weights (present only with optimization.merit_schedule).
	ActiveMode  string             `yaml:"active_mode,omitempty"`
	ModeWeights map[string]float64 `yaml:"mode_weights,omitempty"`
	ModeChanges int                `yaml:"mode_changes,omitempty"`
	// MetricValue is the last evaluated merit-schedule metric (e.g. the
	// spot/Airy ratio for spot_diffraction). Present only with a schedule.
	MetricValue float64 `yaml:"metric_value,omitempty"`
	// EffectiveNumRays is the final num_rays resolved from the merit-mode
	// schedule (max across configs). Present only with a schedule that
	// declares per-mode num_rays.
	EffectiveNumRays int `yaml:"effective_num_rays,omitempty"`
	// GlassAttraction reports per-pair nearest real-glass diagnostics
	// (present only when glass_attraction is enabled).
	GlassAttraction *GlassAttractionResult `yaml:"glass_attraction,omitempty"`
	// Snap reports the discrete nd/vd-to-catalog result (present only for
	// the `optimize snap` subcommand).
	Snap *SnapResult `yaml:"snap,omitempty"`
	// BackFocus reports what the in-run back-focus hard solve did (present
	// only when optimization.back_focus_solve is enabled). It is the
	// run-level answer to "did the image plane actually follow the design?":
	// method is the solve that produced the last adjustment (paraxial also
	// marks a wavefront fallback), fields_dropped lists the fields a partial
	// wavefront solve could not analyse, failures counts the total failures
	// over the run.
	BackFocus *BackFocusDiagnostics `yaml:"back_focus,omitempty"`
	// SpotFlatness reports the per-field spot-slope decomposition at the final
	// point (present only when the merit carries a spot_flatness or
	// spot_astigmatism term): each field's equivalent focus deviation from the
	// delivered image plane, the mean-subtracted flatness the term penalises,
	// and the astigmatic line-foci deviation — the spot-side read of the field
	// curvature a gate measures with a through-focus sweep.
	SpotFlatness []SpotFlatnessRow `yaml:"spot_flatness,omitempty"`
	// WavelengthSummary reports the optical merit contribution attributed to
	// each resolved wavelength (present only for a multi-wavelength merit).
	// Aggregate polychromatic terms are split by their normalised wavelength
	// weights, so the rows sum to the optical merit (hull and glass-attraction
	// penalties excluded).
	WavelengthSummary []WavelengthSummaryRow `yaml:"wavelength_summary,omitempty"`
	// MeritAutoWeighting reports the final automatic merit-weight state
	// (present only when optimization.merit_auto_weighting is active).
	MeritAutoWeighting *MeritAutoWeightingResult `yaml:"merit_auto_weighting,omitempty"`
	// MaxFieldRecovery reports the outermost-field feasibility recovery counts
	// (present only when recovery was attempted during the solve).
	MaxFieldRecovery *MaxFieldRecoveryResult `yaml:"max_field_recovery,omitempty"`
	// SurfaceSeparation reports the final physical edge/rim separation audit
	// and any repair the optimizer applied before returning the design.
	SurfaceSeparation *SurfaceSeparationResult `yaml:"surface_separation,omitempty"`
	// ImageHeightTargets reports the stop-centre chief-ray image-height
	// evaluation of every image-height field at the final geometry.
	ImageHeightTargets []ImageHeightTargetResult `yaml:"image_height_targets,omitempty"`
}

// SurfaceGapViolation is one adjacent-surface pair whose axial separation is
// below the required floor. Kind is "edge" (glass element) or "rim" (air gap
// across a materialized stop, if any); Gap/Required are in mm.
type SurfaceGapViolation struct {
	Config      string  `yaml:"config,omitempty"`
	Surface     int     `yaml:"surface"`
	BackSurface int     `yaml:"back_surface"`
	Kind        string  `yaml:"kind,omitempty"`
	Gap         float64 `yaml:"gap"`
	Required    float64 `yaml:"required"`
}

// SurfaceSeparationResult is the physical geometry audit of every adjacent
// surface pair at the returned point. MinGap is the tightest measured
// separation (mm) and Margin the required floor; Violations stays empty when
// the design is separated. Repaired reports that the end-of-run repair moved
// variables to clear a crossing.
type SurfaceSeparationResult struct {
	Margin      float64               `yaml:"margin"`
	MinGap      float64               `yaml:"min_gap"`
	Repaired    bool                  `yaml:"repaired,omitempty"`
	RepairSteps int                   `yaml:"repair_steps,omitempty"`
	Violations  []SurfaceGapViolation `yaml:"violations,omitempty"`
}

// MeritAutoWeightingResult is the final automatic merit-weight report: the
// effective mode/share and one row per active merit term.
type MeritAutoWeightingResult struct {
	Mode  string                      `json:"mode,omitempty" yaml:"mode,omitempty"`
	Share string                      `json:"share,omitempty" yaml:"share,omitempty"`
	Terms []MeritAutoWeightTermResult `json:"terms,omitempty" yaml:"terms,omitempty"`
}

// MeritAutoWeightTermResult is one active merit term's final automatic-weight
// state. BaseWeight is W_i (config × mode × term × field × wavelength);
// EffectiveWeight = auto_factor × W_i; Contribution = EffectiveWeight × r_i².
type MeritAutoWeightTermResult struct {
	Config          string  `json:"config,omitempty" yaml:"config,omitempty"`
	Source          string  `json:"source,omitempty" yaml:"source,omitempty"`
	TermIndex       int     `json:"term" yaml:"term"`
	Kind            string  `json:"kind" yaml:"kind"`
	Field           int     `json:"field" yaml:"field"`
	Wavelength      float64 `json:"wavelength" yaml:"wavelength"`
	BaseWeight      float64 `json:"base_weight" yaml:"base_weight"`
	AutoFactor      float64 `json:"auto_factor" yaml:"auto_factor"`
	EffectiveWeight float64 `json:"effective_weight" yaml:"effective_weight"`
	Contribution    float64 `json:"contribution" yaml:"contribution"`
	Fixed           bool    `json:"fixed,omitempty" yaml:"fixed,omitempty"`
	SkipReason      string  `json:"skip_reason,omitempty" yaml:"skip_reason,omitempty"`
}

// WavelengthSummaryRow is one config's contribution at one wavelength.
type WavelengthSummaryRow struct {
	Config       string  `yaml:"config,omitempty"`
	Wavelength   float64 `yaml:"wavelength"`
	Label        string  `yaml:"label,omitempty"`
	Weight       float64 `yaml:"weight,omitempty"`
	Contribution float64 `yaml:"contribution"`
}

// BackFocusDiagnostics is the run-level report of the back-focus hard solve.
type BackFocusDiagnostics struct {
	// Method is the solve type of the last adjustment: "paraxial", "spot",
	// "wavefront" or "white" ("paraxial" also marks a failed real-ray solve
	// that fell back).
	Method string `yaml:"method,omitempty"`
	// ShiftMM is the last applied image-plane shift (mm).
	ShiftMM float64 `yaml:"shift_mm,omitempty"`
	// FieldsUsed is the number of fields the last wavefront solve combined
	// (0 for a paraxial solve).
	FieldsUsed int `yaml:"fields_used,omitempty"`
	// FieldsDropped lists the fields the last wavefront solve had to skip
	// (degenerate pupil grid, failed fit), in analysis order.
	FieldsDropped []string `yaml:"fields_dropped,omitempty"`
	// Failures counts the wavefront solves that failed entirely and fell
	// back to the paraxial focus over the run.
	Failures int `yaml:"failures,omitempty"`
}

// SpotFlatnessRow reports one (config, field, wavelength) row of the spot-slope
// decomposition at the final point of an optimisation run: the flux-weighted
// least-squares fit d(rho) = A*rho of the image-plane displacement against the
// entrance-pupil coordinate, converted to equivalent longitudinal focus shifts
// with the paraxial focus scale B = R_marginal/NA' (mm).
type SpotFlatnessRow struct {
	Config string `yaml:"config,omitempty"`
	Field  int    `yaml:"field"`
	// AngleDeg is the field angle the row was traced at (resolved for
	// image-height fields).
	AngleDeg   float64 `yaml:"angle_deg"`
	Wavelength float64 `yaml:"wavelength"`
	// DefocusMM is the equivalent longitudinal shift of this field's own best
	// focus relative to the delivered image plane: positive means the focus
	// lies further from the lens, i.e. the plane must move +z to reach it.
	DefocusMM float64 `yaml:"defocus_mm"`
	// FlatnessMM is DefocusMM minus the field-weighted mean over the config's
	// fields at this wavelength — exactly what the spot_flatness term
	// penalises, and the spot-side counterpart of a through-focus
	// field-curvature measurement (0 for a single-field config).
	FlatnessMM float64 `yaml:"flatness_mm"`
	// AstigMM is the per-focus astigmatic deviation: the two line foci sit at
	// +/- AstigMM about the mean focus, i.e. 2*AstigMM apart.
	AstigMM float64 `yaml:"astig_mm"`
	// ResidualMM is the flux-weighted RMS displacement the linear fit does not
	// explain (the field's higher-order spot content), in mm.
	ResidualMM float64 `yaml:"residual_mm"`
	// Rays is the number of surviving grid rays the fit used; OK is false when
	// the grid could not be fitted (degenerate pupil), all values then zero.
	Rays int  `yaml:"rays"`
	OK   bool `yaml:"ok"`
}

// ConstraintMeasurement records the final measured value and residual of one
// active constraint at the optimisation result. Value is the raw constraint
// measure (e.g. the vignetting factor for MeasureVignettingFactor), residual is
// the weighted error (0 when the constraint is satisfied).
type ConstraintMeasurement struct {
	ID       string  `yaml:"id"`
	Config   string  `yaml:"config,omitempty"`
	Kind     string  `yaml:"kind"`
	Measure  string  `yaml:"measure"`
	Field    int     `yaml:"field,omitempty"`
	Value    float64 `yaml:"value"`
	Residual float64 `yaml:"residual"`
}

// GlobalResult is the escape-function global optimisation report. The best
// solution's surfaces live in the top-level system/configs (pipeline-compatible);
// every discovered local minimum is listed here with its full surface data.
type GlobalResult struct {
	BestIndex        int              `yaml:"best_index"`
	BestMerit        float64          `yaml:"best_merit"`
	Params           GlobalParamsInfo `yaml:"params"`
	TimedOut         bool             `yaml:"timed_out,omitempty"`
	Interrupted      bool             `yaml:"interrupted,omitempty"`
	Minima           []GlobalMinimum  `yaml:"minima"`
	InfeasibleBasins []GlobalMinimum  `yaml:"infeasible_basins,omitempty"`
	// MinimaImprovements carries the final version of every minimum whose point
	// was replaced in the store during the run (Store.Replace). Each entry's
	// Index is the position in Minima it supersedes, so a reader takes
	// minima[i] unless an improvement names i. It is written at completion,
	// before the top-level configs, because the streamed minima list is
	// append-only and keeps its first-discovery values; `list global` already
	// merges it (see docs/escape.md).
	MinimaImprovements []GlobalMinimum `yaml:"minima_improvements,omitempty"`
}

// GlobalParamsInfo records the parameter values a global run actually used.
// The shared cycle knobs are always reported; the escape bump geometry
// (h_initial .. w_span) is escape-only and is omitted entirely by a run that
// carries no bumps (PSO), so its params block never mentions it.
type GlobalParamsInfo struct {
	HInitial          float64 `yaml:"h_initial,omitempty"`
	WInitial          float64 `yaml:"w_initial,omitempty"`
	HMult             float64 `yaml:"h_mult,omitempty"`
	WMult             float64 `yaml:"w_mult,omitempty"`
	DistanceThreshold float64 `yaml:"distance_threshold"`
	// FingerprintDistanceThreshold is the design-fingerprint distance used for
	// the distinct-minimum criterion (0 = fingerprint criterion disabled).
	FingerprintDistanceThreshold float64            `yaml:"fingerprint_distance_threshold,omitempty"`
	MaxCycles                    int                `yaml:"max_cycles"`
	GlobalWorkers                int                `yaml:"global_workers,omitempty"`
	MaxSeconds                   float64            `yaml:"max_seconds,omitempty"`
	VariableWeights              map[string]float64 `yaml:"variable_weights,omitempty"`
	EscapeIterFrac               float64            `yaml:"escape_iter_frac,omitempty"`
	WSpan                        float64            `yaml:"w_span,omitempty"`
	StallWindowFrac              float64            `yaml:"stall_window_frac,omitempty"`
	StallRelTol                  float64            `yaml:"stall_rel_tol,omitempty"`
	StallEarlyStop               *bool              `yaml:"stall_early_stop,omitempty"`
	InitialPerturb               float64            `yaml:"initial_perturb,omitempty"`
	// CleanDLS reports the closing cycle phase as disabled. It is
	// default-on, so it is written only when off (a nil pointer omits the
	// key) and a default run's params block stays unchanged; an explicitly
	// disabled value is therefore distinguishable from the default.
	CleanDLS *bool `yaml:"clean_dls,omitempty"`
}

// GlobalMinimumStatus classifies a converged DLS point: feasible (all
// constraints satisfied), infeasible (constraints violated but a valid basin
// for escape bumps), or evaluation failure (numerical / ray-trace error).
type GlobalMinimumStatus string

const (
	// StatusFeasibleLocalMinimum is a valid local minimum that satisfies all
	// constraints. It is listed as a solution in global_result.minima.
	StatusFeasibleLocalMinimum GlobalMinimumStatus = "feasible_local_minimum"
	// StatusInfeasibleBasin is a point where DLS converged but one or more
	// constraints are violated (e.g. insufficient field throughput). It is
	// not listed as a solution, but an escape bump is placed there to prevent
	// re-visiting the basin. When --keep-infeasible is set, it appears in
	// global_result.infeasible_basins.
	StatusInfeasibleBasin GlobalMinimumStatus = "infeasible_basin"
	// StatusEvaluationFailure is a point where merit/residual evaluation
	// failed (NaN, Inf, ray-trace error, degenerate). It is not listed as a
	// solution and does not receive an escape bump.
	StatusEvaluationFailure GlobalMinimumStatus = "evaluation_failure"
	// StatusInterruptedPartial is the best point of a DLS solve aborted
	// mid-iteration by a hard stop. It is not a converged minimum; it may be
	// written to a --save file for inspection but is never listed as a
	// feasible solution.
	StatusInterruptedPartial GlobalMinimumStatus = "interrupted_partial"
)

// InvalidReason describes why an infeasible basin was classified as such.
type InvalidReason string

const (
	// ReasonInsufficientFieldThroughput: one or more fields have too few
	// valid rays (pupil grid survival < threshold, default 0.3).
	ReasonInsufficientFieldThroughput InvalidReason = "insufficient_field_throughput"
	// ReasonFieldUnreachable: chief ray or pupil bundle does not form for a
	// required field.
	ReasonFieldUnreachable InvalidReason = "field_unreachable"
	// ReasonSevereVignetting: vignetting factor exceeds the allowed threshold.
	ReasonSevereVignetting InvalidReason = "severe_vignetting"
	// ReasonApertureClipping: the beam is clipped by a fixed aperture or
	// mechanical diameter.
	ReasonApertureClipping InvalidReason = "aperture_clipping"
	// ReasonPupilInconsistency: the entrance pupil model and the
	// actual trace results disagree on the pupil position.
	ReasonPupilInconsistency InvalidReason = "pupil_inconsistency"
	// ReasonRayTraceFailure: a required ray fails to intersect, refract, or
	// trace through the system.
	ReasonRayTraceFailure InvalidReason = "ray_trace_failure"
	// ReasonGeometryViolation: negative thickness, surface collision, or
	// minimum-edge-thickness violation.
	ReasonGeometryViolation InvalidReason = "geometry_violation"
	// ReasonNumericalFailure: NaN, Inf, or singular matrix in merit or
	// Jacobian computation.
	ReasonNumericalFailure InvalidReason = "numerical_failure"
	// ReasonGlassHullViolation: an nd/vd glass variable lies outside the
	// real-glass convex hull (the hull is a core constraint).
	ReasonGlassHullViolation InvalidReason = "glass_hull_violation"
	// ReasonConstraintViolation: an active hard constraint (EFL, image height,
	// ...) is violated beyond tolerance. The merit already penalises it, but
	// the design is not feasible; recording it as a minimum is what let a
	// 445 mm EFL point ship as `feasible_local_minimum`.
	ReasonConstraintViolation InvalidReason = "constraint_violation"
	// ReasonFieldHeightMismatch: a field the document declares by
	// image_height is not the field the converged lens forms. The merit scores
	// the spot at the angle the run froze at its start geometry, so a lens can
	// shrink a field's image height and still look good; the chief solver (the
	// one `chief` and `zoom` run) cannot reach the declared height at this
	// point, so the next stage would refuse the document.
	ReasonFieldHeightMismatch InvalidReason = "field_height_mismatch"
)

// ConfigFeatures is one config's feature set for a local minimum — a compact
// fingerprint used to compare minima against each other. ElementPowers holds
// the thin-lens power of every lens element in system order.
type ConfigFeatures struct {
	ID            string    `yaml:"id"`
	ElementPowers []float64 `yaml:"element_powers,omitempty"`
}

// GlobalMinimum is one discovered local minimum. Single-config runs populate
// Surfaces; multi-config runs populate Configs. Features lists the fingerprint
// of each config; Merit stays at the minimum level as the objective scalar.
type GlobalMinimum struct {
	Index         int                 `yaml:"index"`
	Merit         float64             `yaml:"merit"`
	Status        GlobalMinimumStatus `yaml:"status,omitempty"`
	InvalidReason InvalidReason       `yaml:"invalid_reason,omitempty"`
	File          string              `yaml:"file,omitempty"`
	Configs       []Config            `yaml:"configs,omitempty"`
	Surfaces      []Surface           `yaml:"surfaces,omitempty"`
	Variables     []GlobalVarState    `yaml:"variables"`
	Features      []ConfigFeatures    `yaml:"features,omitempty"`
}

// GlobalVarState records the variable values at a local minimum. The json tags
// mirror the yaml ones so `list global --format json` renders the same keys as
// `--format yaml` (the pipeline document itself is YAML-only).
type GlobalVarState struct {
	Name   string  `json:"name" yaml:"name"`
	Config string  `json:"config,omitempty" yaml:"config,omitempty"`
	Surf   int     `json:"surf,omitempty" yaml:"surf,omitempty"`
	Param  string  `json:"param" yaml:"param"`
	After  float64 `json:"after" yaml:"after"`
}

// GlobalMinimumInfo records escape-minimum metadata carried in a saved YAML
// file (--save) so each minimum declares its own feasibility status.
type GlobalMinimumInfo struct {
	Index         int                 `yaml:"index"`
	Merit         float64             `yaml:"merit"`
	Status        GlobalMinimumStatus `yaml:"status"`
	InvalidReason InvalidReason       `yaml:"invalid_reason,omitempty"`
}

// RayweaverTool is the canonical marker written in every pipeline document's
// metadata.tool.name field, identifying it as RayWeaver-managed YAML.
const RayweaverTool = "RayWeaver"

// RayweaverURL is the project repository, written in metadata.tool.url.
const RayweaverURL = "https://github.com/onohiroki/RayWeaver"

// SchemaVersion is the current RayWeaver pipeline-YAML schema version. It lives
// in metadata.tool.schema_version and replaces the old top-level `version` field.
const SchemaVersion = 1

// ToolInfo holds the identity and generation metadata nested under
// metadata.tool. Name marks the document as RayWeaver-managed; SchemaVersion is
// the pipeline-YAML schema version (currently 1). Subcommands write back their
// Generator/Command/Version/SchemaVersion on output; the rest are round-tripped
// from the input. Input files hand-written or produced by `import` carry only
// the identity trio (name, url, schema_version).
type ToolInfo struct {
	Name          string   `yaml:"name"`
	URL           string   `yaml:"url"`
	Version       string   `yaml:"version,omitempty"`
	SchemaVersion int      `yaml:"schema_version"`
	Generator     string   `yaml:"generator,omitempty"`
	Command       []string `yaml:"command,omitempty"`
}

// Metadata carries the file-format identity and provenance of a pipeline
// document. Tool holds the identity fields (name, url, version, schema_version,
// generator, command). CreatedAt and Notes are top-level convenience fields.
type Metadata struct {
	Tool ToolInfo `yaml:"tool"`
	// Title is the optional lens/document title. Graph headings show it when
	// present; importers and exporters may populate it separately.
	Title     string `yaml:"title,omitempty"`
	CreatedAt string `yaml:"created_at,omitempty"` // RFC3339, UTC
	Notes     string `yaml:"notes,omitempty"`
}

// AsphereCandidateConfig configures the asphere candidate selection and initial
// sag estimation analysis (the `asphere` subcommand). All fields are optional;
// the command fills defaults for unset values.
type AsphereCandidateConfig struct {
	CandidateSurfaces       []int               `yaml:"candidate_surfaces,omitempty"`
	MaxEvenOrder            int                 `yaml:"max_even_order,omitempty"`
	IncludeConic            *bool               `yaml:"include_conic,omitempty"`
	PreserveVertexCurvature *bool               `yaml:"preserve_vertex_curvature,omitempty"`
	SagScale                float64             `yaml:"sag_scale,omitempty"`
	CellRings               int                 `yaml:"cell_rings,omitempty"`
	CellAngles              int                 `yaml:"cell_angles,omitempty"`
	TBins                   int                 `yaml:"t_bins,omitempty"`
	PupilSamplesRadial      int                 `yaml:"pupil_samples_radial,omitempty"`
	SensitivitySamples      *int                `yaml:"sensitivity_samples,omitempty"`
	RemoveTilt              *bool               `yaml:"remove_tilt,omitempty"`
	RemoveDefocus           *bool               `yaml:"remove_defocus,omitempty"`
	TopK                    int                 `yaml:"top_k,omitempty"`
	MinRaysPerCell          int                 `yaml:"min_rays_per_cell,omitempty"`
	ScoreWeights            AsphereScoreWeights `yaml:"score_weights,omitempty"`
	// Validate runs the Phase-4 short-DLS verification per fitted surface
	// (the --validate flag); Apply inserts the top-ranked validated asphere
	// onto its surface (the --apply flag, implies validate). ValidationDLSIter
	// and ValidationNumRays size that DLS (--dls-iter / --num-rays). Flags
	// win and the effective values are written back on output.
	Validate          *bool `yaml:"validate,omitempty"`
	Apply             *bool `yaml:"apply,omitempty"`
	ValidationDLSIter int   `yaml:"validation_dls_iter,omitempty"`
	ValidationNumRays int   `yaml:"validation_num_rays,omitempty"`
	// CalibrateScale replaces the fixed sag_scale per surface with a scale
	// derived from the measured ray-trace response (base/asphere merit and
	// d_merit_d_coef) when sensitivity_samples > 0 (--calibrate-scale; on by
	// default, disable with --calibrate-scale=false or calibrate_scale: false).
	// ScaleProbes overrides the quadratic estimate with an explicit list of
	// scales to trace and verify (--scale-probes "0.1,0.25,0.5,1.0").
	CalibrateScale *bool     `yaml:"calibrate_scale,omitempty"`
	ScaleProbes    []float64 `yaml:"scale_probes,omitempty"`
	// Diagnostics controls the verbose per-surface footprint data emitted by
	// the focus/OPD analysis. Recognized values are "opd" (OPD map, existing
	// opd_profiles) and "focus" (T/S focus channel). When empty, only the
	// rankings are emitted (backward compatible); with "focus", the result
	// carries the per-field T/S focus and the per-ray footprint maps. The
	// CLI flag is --diagnostics (comma-separated), the YAML field is
	// diagnostics.
	Diagnostics []string `yaml:"diagnostics,omitempty"`
	// FocusSamples is the number of rays per T/S fan for the focus channel
	// (CLI --focus-samples, YAML focus_samples). 0 means the default (17).
	FocusSamples int `yaml:"focus_samples,omitempty"`
	// FocusFans selects which fans to trace for the focus channel. Supported
	// values are "tangential" and "sagittal" (CLI --focus-fans, YAML
	// focus_fans). Empty means both.
	FocusFans []string `yaml:"focus_fans,omitempty"`
}

// AsphereScoreWeights are the weights of the composite surface score
// S_s = w_com*E_common + w_uni*E_unique + w_fit*F + w_sens*H
//   - w_conf*C - w_mfg*M - w_unstable*U.
type AsphereScoreWeights struct {
	Common        float64 `yaml:"common,omitempty"`
	Unique        float64 `yaml:"unique,omitempty"`
	Fit           float64 `yaml:"fit,omitempty"`
	Sensitivity   float64 `yaml:"sensitivity,omitempty"`
	Conflict      float64 `yaml:"conflict,omitempty"`
	Manufacturing float64 `yaml:"manufacturing,omitempty"`
	Unstable      float64 `yaml:"unstable,omitempty"`
	Asym          float64 `yaml:"asym,omitempty"`
}

// AsphereCoeffs holds an even-order polynomial asphere's coefficients.
type AsphereCoeffs struct {
	Conic float64 `yaml:"conic,omitempty"`
	A4    float64 `yaml:"A4,omitempty"`
	A6    float64 `yaml:"A6,omitempty"`
	A8    float64 `yaml:"A8,omitempty"`
	A10   float64 `yaml:"A10,omitempty"`
	A12   float64 `yaml:"A12,omitempty"`
}

// AsphereSensitivityMatrix is the finite-difference sensitivity of the traced
// merit to each even-order coefficient on a candidate surface.
type AsphereSensitivityMatrix struct {
	BaseMerit    float64   `yaml:"base_merit"`               // weighted RMS OPD without an asphere
	AsphereMerit float64   `yaml:"asphere_merit"`            // weighted RMS OPD with the fitted asphere applied
	Improvement  float64   `yaml:"improvement"`              // relative merit reduction (1 - asphere/base)
	DMeritDCoef  []float64 `yaml:"d_merit_d_coef,omitempty"` // per-coefficient ∂Merit/∂c_j
	// CalibratedScale is the embedded scale chosen by the measured-response
	// calibration (asphere.CalibrateScale): a quadratic estimate of the
	// merit-minimizing scale, clamped and verified by one re-trace (or an
	// explicit scale_probes scan). 0 when calibration is disabled or skipped.
	// CalibratedMerit / CalibratedImprovement are the verified merit at that
	// scale and its relative reduction (1 - calibrated/base, floored at 0).
	CalibratedScale       float64 `yaml:"calibrated_scale,omitempty"`
	CalibratedMerit       float64 `yaml:"calibrated_merit,omitempty"`
	CalibratedImprovement float64 `yaml:"calibrated_improvement,omitempty"`
}

// AsphereSurfaceScore is one candidate surface's ranking breakdown and fitted
// coefficients.
type AsphereSurfaceScore struct {
	SurfaceID              int                       `yaml:"surface_id"`
	Score                  float64                   `yaml:"score"`
	Coverage               float64                   `yaml:"coverage"`
	CommonEnergy           float64                   `yaml:"common_energy"`
	Conflict               float64                   `yaml:"conflict"`
	UniqueEnergy           float64                   `yaml:"unique_energy"`
	FitQuality             float64                   `yaml:"fit_quality"`
	ManufacturingPenalty   float64                   `yaml:"manufacturing_penalty"`
	SensitivityPenalty     float64                   `yaml:"sensitivity_penalty"`
	AsymResidual           float64                   `yaml:"asym_residual"`
	FieldConsistency       float64                   `yaml:"field_consistency"`
	AstigY0R2              float64                   `yaml:"astig_y0_r2,omitempty"`
	DefocusY0R2            float64                   `yaml:"defocus_y0_r2,omitempty"`
	Coefficients           AsphereCoeffs             `yaml:"coefficients,omitempty"`
	ScaledCoefficients     AsphereCoeffs             `yaml:"scaled_coefficients,omitempty"`
	CalibratedCoefficients AsphereCoeffs             `yaml:"calibrated_coefficients,omitempty"`
	Sensitivity            *AsphereSensitivityMatrix `yaml:"sensitivity,omitempty"`
	Validation             *AsphereValidation        `yaml:"validation,omitempty"`
	Warnings               []string                  `yaml:"warnings,omitempty"`
	// Focus channel (diagnostic-only in the first version). Populated when the
	// focus diagnostics are enabled; they report how a trial rotationally
	// symmetric asphere on this surface moves the per-field tangential and
	// sagittal best-focus planes.
	FocusMeanFitR2     float64 `yaml:"focus_mean_fit_r2,omitempty"`
	FocusTSFitR2       float64 `yaml:"focus_ts_fit_r2,omitempty"`
	BaseRMSMeanFocus   float64 `yaml:"base_rms_mean_focus_mm,omitempty"`
	TrialRMSMeanFocus  float64 `yaml:"trial_rms_mean_focus_mm,omitempty"`
	BaseRMSTSSplit     float64 `yaml:"base_rms_ts_split_mm,omitempty"`
	TrialRMSTSSplit    float64 `yaml:"trial_rms_ts_split_mm,omitempty"`
	FieldCurvatureGain float64 `yaml:"field_curvature_gain,omitempty"`
	AstigmatismGain    float64 `yaml:"astigmatism_gain,omitempty"`
	TangentialGain     float64 `yaml:"tangential_gain,omitempty"`
	SagittalGain       float64 `yaml:"sagittal_gain,omitempty"`
}

// AsphereOPDField is one field's mean OPD profile across a surface's polar
// rings. Ring i's OPD is the field's weight-mean OPD over the rays in that
// ring, referenced to the field's mean (piston removed, tilt/defocus per the
// asphere_candidate settings). RingRadius is the ring's mean |r| on the
// surface.
type AsphereOPDField struct {
	FieldID    int       `yaml:"field_id"`
	RingRadius []float64 `yaml:"ring_radius,omitempty"` // mean |r| per ring (mm)
	OPD        []float64 `yaml:"opd,omitempty"`         // mean OPD per ring (mm)
	TRadius    []float64 `yaml:"t_radius,omitempty"`    // mean tangential coordinate per bin (mm)
	OPDPlus    []float64 `yaml:"opd_plus,omitempty"`    // +s half-mean OPD per t bin (mm)
	OPDMinus   []float64 `yaml:"opd_minus,omitempty"`   // -s half-mean OPD per t bin (mm)
}

// AsphereFocusEntry is the best-focus position for one meridian (tangential or
// sagittal) of a (field, wavelength) pair.
type AsphereFocusEntry struct {
	BestZ        float64 `yaml:"best_z_mm"`
	RMSLineWidth float64 `yaml:"rms_line_width_mm"`
}

// AsphereTSFocus holds the tangential and sagittal best-focus entries.
type AsphereTSFocus struct {
	Tangential AsphereFocusEntry `yaml:"tangential"`
	Sagittal   AsphereFocusEntry `yaml:"sagittal"`
}

// AsphereDerivedFocus contains the combined tangential/sagittal quantities for
// one (field, wavelength).
type AsphereDerivedFocus struct {
	MeanFocusBase  float64 `yaml:"mean_focus_base_mm"`
	MeanFocusTrial float64 `yaml:"mean_focus_trial_mm"`
	TSSplitBase    float64 `yaml:"ts_split_base_mm"`
	TSSplitTrial   float64 `yaml:"ts_split_trial_mm"`
}

// AsphereFieldFocus is the per-field, per-wavelength T/S focus data.
type AsphereFieldFocus struct {
	FieldID    int                 `yaml:"field_id"`
	Wavelength float64             `yaml:"wavelength_nm"`
	Base       AsphereTSFocus      `yaml:"base"`
	Trial      AsphereTSFocus      `yaml:"trial"`
	Derived    AsphereDerivedFocus `yaml:"derived"`
}

// AsphereFocusSample is one ray's local focus residual on a candidate surface
// for the focus footprint map. HitX and HitY are the local intersection
// coordinates on that candidate surface; RMM remains the pupil radius.
type AsphereFocusSample struct {
	FieldID  int     `yaml:"field_id"`
	Trial    bool    `yaml:"trial,omitempty"`
	PupilX   float64 `yaml:"pupil_x"`
	PupilY   float64 `yaml:"pupil_y"`
	HitX     float64 `yaml:"hit_x_mm"`
	HitY     float64 `yaml:"hit_y_mm"`
	FanKind  string  `yaml:"fan_kind"`
	RMM      float64 `yaml:"r_mm"`
	Residual float64 `yaml:"residual_mm"`
	DeltaZ   float64 `yaml:"delta_z_mm"`
}

// AsphereRadialFit is the radial fit result for one target quantity on a
// candidate surface (wavefront OPD, mean focus, T-S split).
type AsphereRadialFit struct {
	Target       string    `yaml:"target"`
	Basis        []string  `yaml:"basis"`
	Coefficients []float64 `yaml:"coefficients"`
	R2           float64   `yaml:"r2"`
	RMS          float64   `yaml:"rms"`
}

// AsphereSurfaceSummary is the per-surface summary of both channels.
type AsphereSurfaceSummary struct {
	Wavefront AsphereWavefrontSummary `yaml:"wavefront"`
	Focus     AsphereFocusSummary     `yaml:"focus"`
}

// AsphereWavefrontSummary is the OPD channel summary for one surface.
type AsphereWavefrontSummary struct {
	RadialFitR2 float64 `yaml:"radial_fit_r2"`
	Conflict    float64 `yaml:"conflict"`
	Asymmetry   float64 `yaml:"asymmetry"`
}

// AsphereFocusSummary is the focus channel summary for one surface.
type AsphereFocusSummary struct {
	MeanFitR2          float64 `yaml:"mean_fit_r2"`
	TSFitR2            float64 `yaml:"ts_fit_r2"`
	BaseRMSMeanFocus   float64 `yaml:"base_rms_mean_focus_mm"`
	TrialRMSMeanFocus  float64 `yaml:"trial_rms_mean_focus_mm"`
	BaseRMSTSSplit     float64 `yaml:"base_rms_ts_split_mm"`
	TrialRMSTSSplit    float64 `yaml:"trial_rms_ts_split_mm"`
	FieldCurvatureGain float64 `yaml:"field_curvature_gain"`
	AstigmatismGain    float64 `yaml:"astigmatism_gain"`
}

// AsphereSurfaceOutput carries the full diagnostic output for one candidate
// surface, including footprint maps and per-field focus data.
type AsphereSurfaceOutput struct {
	SurfaceID      int                   `yaml:"surface_id"`
	ApertureRadius float64               `yaml:"aperture_radius_mm"`
	Summary        AsphereSurfaceSummary `yaml:"summary"`
	RadialFits     []AsphereRadialFit    `yaml:"radial_fits,omitempty"`
	Samples        []AsphereFocusSample  `yaml:"samples,omitempty"`
	FieldFocus     []AsphereFieldFocus   `yaml:"field_focus,omitempty"`
}

// AsphereOPDProfile is the per-field OPD overlap data for one candidate
// surface: how each field's beam's wavefront error varies across the surface,
// and how much the fields' profiles overlap (the shared, aspherisable part).
type AsphereOPDProfile struct {
	SurfaceID int               `yaml:"surface_id"`
	MaxR      float64           `yaml:"max_r"` // footprint max radius (mm)
	Fields    []AsphereOPDField `yaml:"fields,omitempty"`
}

// AsphereCandidateResult is the `asphere` command's ranking output.
type AsphereCandidateResult struct {
	Rankings []AsphereSurfaceScore  `yaml:"rankings,omitempty"`
	Profiles []AsphereOPDProfile    `yaml:"opd_profiles,omitempty"`
	Surfaces []AsphereSurfaceOutput `yaml:"surfaces,omitempty"`
	Warnings []string               `yaml:"warnings,omitempty"`
}

// AsphereValidation is the Phase-4 short-DLS validation of one inserted
// asphere: the merit before insertion, after the short DLS solve, and the
// relative improvement. An empty DLS run (validation disabled) leaves the
// block nil.
type AsphereValidation struct {
	SurfaceID    int           `yaml:"surface_id"`
	BeforeMerit  float64       `yaml:"before_merit"`
	AfterMerit   float64       `yaml:"after_merit"`
	Improvement  float64       `yaml:"improvement"` // 1 - after/before
	Iterations   int           `yaml:"iterations"`
	Status       string        `yaml:"status,omitempty"`
	Coefficients AsphereCoeffs `yaml:"coefficients,omitempty"` // DLS-solved even-order coefficients
	Warnings     []string      `yaml:"warnings,omitempty"`
}

type Input struct {
	Metadata       *Metadata       `yaml:"metadata,omitempty"`
	GlassCatalog   *GlassCatalog   `yaml:"glass_catalog,omitempty"`
	CoatingCatalog *CoatingCatalog `yaml:"coating_catalog,omitempty"`
	Spectrum       *SpectralConfig `yaml:"spectrum,omitempty"`
	Configs        []Config        `yaml:"configs,omitempty"`
	// LegacyPupilModel decodes the removed top-level pupil_model key only to
	// reject it with the migration target.
	LegacyPupilModel *LegacyPupilModelSpec   `yaml:"pupil_model,omitempty"`
	Vignette         *VignetteConfig         `yaml:"vignette,omitempty"`
	Plot             *PlotConfig             `yaml:"plot,omitempty"`
	System           System                  `yaml:"-"`
	Optimization     *OptimizationConfig     `yaml:"optimization,omitempty"`
	Chief            *ChiefInput             `yaml:"chief,omitempty"`
	Rays             *RayInput               `yaml:"rays,omitempty"`
	TraceSingle      *RayTraceConfig         `yaml:"trace_single,omitempty"`
	Paraxial         *ParaxialInput          `yaml:"paraxial,omitempty"`
	Asphere          *AsphereCandidateConfig `yaml:"asphere_candidate,omitempty"`
	PSF              *PSFConfig              `yaml:"psf,omitempty"`
	Focus            *FocusConfig            `yaml:"focus,omitempty"`
	Wavefront        *WavefrontConfig        `yaml:"wavefront,omitempty"`
	Scale            *ScaleConfig            `yaml:"scale,omitempty"`
	Cam              *CamConfig              `yaml:"cam,omitempty"`
	StopInsert       *StopInsertConfig       `yaml:"stop_insert,omitempty"`
	GlobalMinimum    *GlobalMinimumInfo      `yaml:"global_minimum,omitempty"`
}

type GridPoint struct {
	PupilX    float64  `yaml:"pupil_x"`
	PupilY    float64  `yaml:"pupil_y"`
	ImageX    *float64 `yaml:"image_x"`
	ImageY    *float64 `yaml:"image_y"`
	Intensity float64  `yaml:"intensity"`
	OPL       float64  `yaml:"opl,omitempty"`
	ErrorCode string   `yaml:"error_code,omitempty"`
	// ErrorSurface is the surface whose trace failed (aperture clip, missed
	// intersection or TIR) for a ray that did not reach the
	// reference surface: the failing end of a lenient trace, so a clipped
	// field can be diagnosed surface by surface.
	ErrorSurface int  `yaml:"error_surface,omitempty"`
	Origin       Vec3 `yaml:"-"`
	Direction    Vec3 `yaml:"-"`
}

type SpotStats struct {
	Centroid      Vec3            `yaml:"centroid"`
	RMS_X         float64         `yaml:"rms_x"`
	RMS_Y         float64         `yaml:"rms_y"`
	RMS_R         float64         `yaml:"rms_r"`
	TotalRays     int             `yaml:"total_rays"`
	TracedRays    int             `yaml:"traced_rays"`
	MissedRays    int             `yaml:"missed_rays,omitempty"`
	MissedDetails []SpotMissCause `yaml:"missed_details,omitempty"`
	MinX          float64         `yaml:"min_x"`
	MaxX          float64         `yaml:"max_x"`
	MinY          float64         `yaml:"min_y"`
	MaxY          float64         `yaml:"max_y"`
}

// SpotMissCause groups missed pupil rays by failure reason and surface, so an
// all-missed spot result can say where and why the bundle was blocked instead
// of only reporting a bare MissedRays count.
type SpotMissCause struct {
	ErrorCode string `yaml:"error_code,omitempty"`
	Surface   int    `yaml:"surface,omitempty"`
	Count     int    `yaml:"count"`
}

// SpotPoint is one image-plane sample of a spot diagram, in mm.
type SpotPoint struct {
	X float64 `yaml:"x"`
	Y float64 `yaml:"y"`
}

// SpotWavelengthResult is one wavelength's spot grid for one field. Points are
// absolute image coordinates; the centroid origin is chosen by the consumer
// (weighted mean, reference wavelength or d-line).
type SpotWavelengthResult struct {
	Value     float64     `yaml:"value"` // mm
	Label     string      `yaml:"label,omitempty"`
	Weight    float64     `yaml:"weight,omitempty"`
	SpotStats SpotStats   `yaml:"spot_stats"`
	Points    []SpotPoint `yaml:"points,omitempty"`
}

// SpotFieldResult is one field's per-wavelength spot data. ParaxialImage is
// the Gaussian ideal image point (mm) at the reference wavelength.
type SpotFieldResult struct {
	FieldIndex    int     `yaml:"field_index"`
	FieldAngle    float64 `yaml:"field_angle"`
	ImageHeight   Vec3    `yaml:"image_height,omitempty"`
	ParaxialImage Vec3    `yaml:"paraxial_image,omitempty"`
	// StopChiefImage is the reference-wavelength image point of the chief ray
	// defined as passing through the centre of the current aperture stop
	// (independent of chief.chief_ray_definition / vignetting decenter), mm.
	StopChiefImage *Vec3                  `yaml:"stop_chief_image,omitempty"`
	Wavelengths    []SpotWavelengthResult `yaml:"wavelengths"`
}

// SpotResult is the pipeline section produced by the `spot` subcommand. It
// carries the pupil-grid points at every requested wavelength so a spot
// diagram can be drawn (and each wavelength's centroid weighted) without
// re-tracing.
type SpotResult struct {
	ReferenceWavelength float64           `yaml:"reference_wavelength"`
	WeightsSpecified    bool              `yaml:"weights_specified,omitempty"`
	Fields              []SpotFieldResult `yaml:"fields"`
}

type FanPoint struct {
	PupilX float64         `yaml:"px,omitempty"`
	PupilY float64         `yaml:"py,omitempty"`
	EX     float64         `yaml:"ex,omitempty"`
	EY     float64         `yaml:"ey,omitempty"`
	Long   float64         `yaml:"long,omitempty"`
	Path   []SurfaceResult `yaml:"path,omitempty"`
}

type RotatedFan struct {
	AngleDeg float64    `yaml:"angle_deg"`
	Points   []FanPoint `yaml:"points"`
}

// RayFanWavelength is one wavelength's ray fan inside a multi-wavelength
// chief result. The top-level RayFan fields always carry the reference
// wavelength; Wavelengths holds every traced wavelength when there is more
// than one.
type RayFanWavelength struct {
	Value      float64      `yaml:"value"`
	Label      string       `yaml:"label,omitempty"`
	Meridional []FanPoint   `yaml:"meridional,omitempty"`
	Sagittal   []FanPoint   `yaml:"sagittal,omitempty"`
	Rotated    []RotatedFan `yaml:"rotated,omitempty"`
}

type RayFan struct {
	Meridional  []FanPoint         `yaml:"meridional,omitempty"`
	Sagittal    []FanPoint         `yaml:"sagittal,omitempty"`
	Rotated     []RotatedFan       `yaml:"rotated,omitempty"`
	Wavelengths []RayFanWavelength `yaml:"wavelengths,omitempty"`
}

type RayFanConfig struct {
	Angles  []float64
	NumRays int
}

type WavelengthStats struct {
	Value       float64   `yaml:"value"`
	Label       string    `yaml:"label,omitempty"`
	Weight      float64   `yaml:"weight,omitempty"`
	ChiefHeight float64   `yaml:"chief_height,omitempty"`
	SpotStats   SpotStats `yaml:"spot_stats"`
}

// LateralColorStats summarises a field's chief-ray height spread across the
// config's wavelengths, measured against the reference wavelength.
type LateralColorStats struct {
	Reference float64 `yaml:"reference"`
	MaxMM     float64 `yaml:"max_mm"`
	RMSMM     float64 `yaml:"rms_mm"`
}

type ChiefRayResult struct {
	FieldAngle    float64     `yaml:"field_angle"`
	ChiefRay      Ray         `yaml:"chief_ray"`
	ImageHeight   Vec3        `yaml:"image_height"`
	EntrancePupil *Pupil      `yaml:"entrance_pupil,omitempty"`
	ExitPupil     *Pupil      `yaml:"exit_pupil,omitempty"`
	GridPoints    []GridPoint `yaml:"grid_points,omitempty"`
	// SpotStats is the spot of the DELIVERED pupil: the full-aperture grid when
	// the beam is clear enough, else the reduced effective-pupil grid (see
	// EffectiveVignetting). Its traced fraction is therefore not the
	// prescribed-pupil vignetting; PrescribedTotal/PrescribedTraced are.
	SpotStats   *SpotStats        `yaml:"spot_stats,omitempty"`
	RayFan      *RayFan           `yaml:"ray_fan,omitempty"`
	Wavelengths []WavelengthStats `yaml:"wavelengths,omitempty"`
	// WhiteSpotStats is the flux- and wavelength-weighted spot over every
	// entry in Wavelengths: the common centroid and the combined RMS include
	// the inter-wavelength (lateral colour) spread.
	WhiteSpotStats *SpotStats `yaml:"white_spot_stats,omitempty"`
	// LateralColor is the chief-ray height spread across Wavelengths.
	LateralColor *LateralColorStats `yaml:"lateral_color,omitempty"`
	// EffectiveVignetting is the estimated effective (vignetted) pupil ellipse
	// of the field — the min-area ellipse containing every ray that reached
	// the reference surface — in the same convention as fields[].vignetting
	// (decenter/compression relative to entrance_pupil.radius, rotated by
	// atan(tangent)). Set only for heavily vignetted fields, whose beam was
	// measured rather than taken from the nominal pupil.
	EffectiveVignetting *VignettingDef `yaml:"effective_vignetting,omitempty"`
	// PrescribedTotal / PrescribedTraced are the launched / reached counts of
	// the FULL-aperture pupil grid. SpotStats is measured on the effective
	// (pshrunk) pupil when the field is heavily clipped, so this pair is the
	// honest "fraction of the prescribed pupil the design delivers" — the
	// same ratio `zoom` reports as fields[].vignetting.
	PrescribedTotal  int `yaml:"prescribed_total,omitempty"`
	PrescribedTraced int `yaml:"prescribed_traced,omitempty"`
}

type Pupil struct {
	Center Vec3    `yaml:"center"`
	Radius float64 `yaml:"radius"`
}

// ParaxialWavelength is one entry of a paraxial wavelength sweep.
type ParaxialWavelength struct {
	Value                float64 `yaml:"value"`
	Label                string  `yaml:"label,omitempty"`
	Weight               float64 `yaml:"weight,omitempty"`
	FocalLength          float64 `yaml:"focal_length,omitempty"`
	SecondPrincipalFocus float64 `yaml:"second_principal_focus,omitempty"`
	ImageSpaceFNumber    float64 `yaml:"image_space_f_number,omitempty"`
	ImageSpaceNA         float64 `yaml:"image_space_na,omitempty"`
}

// ParaxialColorShift is one wavelength's axial colour shift (BFL − BFL_ref).
type ParaxialColorShift struct {
	Value   float64 `yaml:"value"`
	Label   string  `yaml:"label,omitempty"`
	ShiftMM float64 `yaml:"shift_mm"`
}

// ParaxialColor summarises the colour behaviour of a paraxial sweep.
type ParaxialColor struct {
	Reference           float64              `yaml:"reference"`
	AxialColor          []ParaxialColorShift `yaml:"axial_color,omitempty"`
	SecondarySpectrumMM float64              `yaml:"secondary_spectrum_mm,omitempty"`
	WhiteFocalLength    float64              `yaml:"white_focal_length,omitempty"`
	WhiteBackFocal      float64              `yaml:"white_back_focal,omitempty"`
}

type ParaxialResult struct {
	ObjectSpaceIndex         float64              `yaml:"object_space_index"`
	ImageSpaceIndex          float64              `yaml:"image_space_index"`
	EntrancePupilDiameter    float64              `yaml:"entrance_pupil_diameter,omitempty"`
	InfConjImageSpaceFNumber float64              `yaml:"inf_conj_image_space_f_number,omitempty"`
	InfConjImageSpaceNA      float64              `yaml:"inf_conj_image_space_na,omitempty"`
	ImageSpaceFNumber        float64              `yaml:"image_space_f_number,omitempty"`
	ImageSpaceNA             float64              `yaml:"image_space_na,omitempty"`
	EntrancePupilLocation    float64              `yaml:"entrance_pupil_location,omitempty"`
	FocalLength              float64              `yaml:"focal_length,omitempty"`
	Magnification            float64              `yaml:"magnification,omitempty"`
	Minification             float64              `yaml:"minification,omitempty"`
	ExitPupilLocation        float64              `yaml:"exit_pupil_location,omitempty"`
	ExitPupilDiameter        float64              `yaml:"exit_pupil_diameter,omitempty"`
	HalfAngleOfView          float64              `yaml:"half_angle_of_view,omitempty"`
	TotalTrack               float64              `yaml:"total_track"`
	FirstFocalLength         float64              `yaml:"first_focal_length,omitempty"`
	FirstNodalPoint          float64              `yaml:"first_nodal_point,omitempty"`
	FirstPrincipalFocus      float64              `yaml:"first_principal_focus,omitempty"`
	FirstPrincipalPoint      float64              `yaml:"first_principal_point,omitempty"`
	SecondFocalLength        float64              `yaml:"second_focal_length,omitempty"`
	SecondNodalPoint         float64              `yaml:"second_nodal_point,omitempty"`
	SecondPrincipalFocus     float64              `yaml:"second_principal_focus,omitempty"`
	SecondPrincipalPoint     float64              `yaml:"second_principal_point,omitempty"`
	Wavelengths              []ParaxialWavelength `yaml:"wavelengths,omitempty"`
	Color                    *ParaxialColor       `yaml:"color,omitempty"`
	ElementRoles             []ElementRole        `yaml:"element_roles,omitempty"`
	// MarginalHeights is the paraxial marginal ray's normalised height at every
	// surface (1.0 at the first). A sign change before the image plane is an
	// intermediate image: a camera lens focuses once, at the detector.
	MarginalHeights []float64 `yaml:"marginal_heights,omitempty"`
}

// ElementRole is the YAML-serializable mirror of the paraxial glass-role
// classification of one lens element (paraxial.GlassRoles). The types package
// cannot import paraxial (import cycle), so paraxial.Compute maps its internal
// role records onto this struct.
type ElementRole struct {
	SurfaceIDs []int   `yaml:"surface_ids,omitempty"`
	Phi        float64 `yaml:"phi"`
	Y          float64 `yaml:"y"`
	W          float64 `yaml:"w"`
	Role       string  `yaml:"role"` // dominant | compensating | neutral
	NDTarget   float64 `yaml:"nd_target"`
	VTarget    float64 `yaml:"vd_target"`
	NDActual   float64 `yaml:"nd_actual,omitempty"`
	VActual    float64 `yaml:"vd_actual,omitempty"`
}

type ParaxialInput struct {
	ObjectHeight float64 `yaml:"object_height,omitempty"`
	// Wavelengths is an explicit sweep (mm); WavelengthSet selects a resolved
	// set instead ("design" | "spectral" | "custom"). Empty keeps the
	// reference-wavelength-only behaviour.
	Wavelengths   []float64 `yaml:"wavelengths,omitempty"`
	WavelengthSet string    `yaml:"wavelength_set,omitempty"`
}

// ScaleConfig configures the `scale` subcommand (the `scale:` YAML section).
// EFL is the target effective focal length, the counterpart of the --efl flag
// (flag wins; the effective value is written back on output).
type ScaleConfig struct {
	EFL float64 `yaml:"efl,omitempty"`
}

// CamTarget is one zoom position's EFL target for the `cam` subcommand.
type CamTarget struct {
	Config string  `yaml:"config"`
	EFL    float64 `yaml:"efl"`
}

// CamConfig configures the `cam` subcommand (the `cam:` YAML section): which
// airspaces are cam variables, the EFL each position must reach, and the fixed
// image plane. Surfaces lists the IDs whose *following* airspace (the surface's
// thickness) is solved. ImagePlane / ImagePlaneZ / HoldImagePlane are resolved
// by the command and written back; max_iterations, tolerance and motion_weight
// are the solver's controls (flags win and are written back only when set).
type CamConfig struct {
	Surfaces       []int       `yaml:"surfaces"`
	ImagePlane     int         `yaml:"image_plane,omitempty"`
	ImagePlaneZ    float64     `yaml:"image_plane_z,omitempty"`
	HoldImagePlane *bool       `yaml:"hold_image_plane,omitempty"`
	Targets        []CamTarget `yaml:"targets"`
	MaxIterations  int         `yaml:"max_iterations,omitempty"`
	Tolerance      float64     `yaml:"tolerance,omitempty"`
	MotionWeight   float64     `yaml:"motion_weight,omitempty"`
	// MinAirspace keeps every cam airspace above this floor (mm); the seed
	// search sets it to its own min_gap so the cam cannot buy a first-order
	// solution by collapsing an airspace.
	MinAirspace float64 `yaml:"min_airspace,omitempty"`
	// MaxAirspace keeps the internal cam airspaces below this ceiling (mm, 0
	// disables it). The back focal distance is exempt. Without it the solve
	// drifts to degenerate layouts (one huge group gap, a collapsed back
	// focus) that meet the paraxial EFL but cannot form the field.
	MaxAirspace float64 `yaml:"max_airspace,omitempty"`
	// Infer asks cam and cam prune to read cam.surfaces / cam.targets out of
	// the document's optimization declarations when they are absent or stale.
	// The inferred values are written back and the flag itself is cleared.
	Infer bool `yaml:"infer,omitempty"`
}

// CamAirspace is one solved cam variable: the airspace following Surface, from
// the input thickness (`from`) to the solved one (`to`).
type CamAirspace struct {
	Surface int     `yaml:"surface"`
	From    float64 `yaml:"from"`
	To      float64 `yaml:"to"`
	Delta   float64 `yaml:"delta"`
}

// CamConfigResult is one position's solved state and its residuals (mm). The
// residuals are what the solve drove to zero: the EFL error, the defocus
// (positive = the paraxial focus falls beyond the image plane) and the
// image-plane position error.
type CamConfigResult struct {
	Config             string        `yaml:"config"`
	EFLTarget          float64       `yaml:"efl_target"`
	EFL                float64       `yaml:"efl"`
	ImagePlaneZ        float64       `yaml:"image_plane_z"`
	FocusZ             float64       `yaml:"focus_z"`
	ResidualEFL        float64       `yaml:"residual_efl_mm"`
	ResidualFocus      float64       `yaml:"residual_focus_mm"`
	ResidualImagePlane float64       `yaml:"residual_image_plane_mm"`
	Iterations         int           `yaml:"iterations"`
	Converged          bool          `yaml:"converged"`
	Airspaces          []CamAirspace `yaml:"airspaces"`
}

// CamStrokeValue is one cam variable's solved thickness at one position.
type CamStrokeValue struct {
	Config    string  `yaml:"config"`
	Thickness float64 `yaml:"thickness"`
}

// CamStroke is one cam variable's values across the solved positions, in
// config order: the cam curve as a table (no fit).
type CamStroke struct {
	Surface int              `yaml:"surface"`
	Values  []CamStrokeValue `yaml:"values"`
}

// CamPruneDrop is one cam airspace the prune stopped solving. FixedThickness
// is the value written into every solved position; it is absent when the
// policy left the per-position values alone, so the airspace still moves.
type CamPruneDrop struct {
	Surface        int     `yaml:"surface"`
	FixedThickness float64 `yaml:"fixed_thickness,omitempty"`
}

// CamPruneResult is the report emitted by `cam prune`. Applied false means no
// feasible reduction was found: the document's cam.surfaces and thicknesses are
// then unchanged and the reason is on stderr as well.
type CamPruneResult struct {
	Applied  bool           `yaml:"applied"`
	Mode     string         `yaml:"mode"`
	Reason   string         `yaml:"reason,omitempty"`
	Surfaces []int          `yaml:"surfaces"`
	Dropped  []CamPruneDrop `yaml:"dropped,omitempty"`
}

// CamResult is the report emitted by the `cam` subcommand. The solved
// thicknesses are also written back into configs[].surfaces[].thickness.
type CamResult struct {
	ImagePlaneZ float64           `yaml:"image_plane_z"`
	Wavelength  float64           `yaml:"wavelength"`
	Converged   bool              `yaml:"converged"`
	Configs     []CamConfigResult `yaml:"configs"`
	Strokes     []CamStroke       `yaml:"strokes,omitempty"`
}

type StopInfo struct {
	SurfaceID int     `yaml:"surface_id"`
	PhysicalZ float64 `yaml:"physical_z"`
	Diameter  float64 `yaml:"diameter"`
}

// StopInsertConfig configures `rayweave stop insert` (the `stop_insert:`
// YAML section): how the stop follows the reference config in a multi-config
// document, and which surface ID to insert. Both fields are optional; the
// command fills the defaults and writes the effective values back when the
// corresponding flag is given.
type StopInsertConfig struct {
	// Anchor places the stop in the non-reference configs: "rear" (default)
	// keeps the distance to the surface behind the stop, "front" the distance
	// to the surface in front of it.
	Anchor string `yaml:"anchor,omitempty"`
	// ID is the surface ID to insert; 0 selects one above the largest ID.
	ID int `yaml:"id,omitempty"`
}

// StopPupil is the entrance pupil a stop conversion consumed or produced:
// the position mode, the axial position (mm, measured from the first surface
// vertex along the unfolded axis) and the diameter.
type StopPupil struct {
	Mode          PupilMode `yaml:"mode"`
	AxialPosition float64   `yaml:"axial_position"`
	Diameter      float64   `yaml:"diameter"`
}

// StopInsertResult is the report emitted by `rayweave stop insert`: the
// entrance pupil it consumed, the stop it inserted per config, and the
// front-group magnification that converts the entrance-pupil diameter into the
// stop's clear diameter.
type StopInsertResult struct {
	EntrancePupil   StopPupil `yaml:"entrance_pupil"`
	Anchor          string    `yaml:"anchor"`
	ReferenceConfig string    `yaml:"reference_config,omitempty"`
	// FrameShiftMM is the rigid translation applied to the document when the
	// stop becomes the new first surface (the entrance pupil lies at or in
	// front of the first surface). Absolute-Z inputs are shifted with it.
	FrameShiftMM float64                  `yaml:"frame_shift_mm,omitempty"`
	DryRun       bool                     `yaml:"dry_run,omitempty"`
	Configs      []StopInsertConfigResult `yaml:"configs"`
	Verification *StopInsertVerification  `yaml:"verification,omitempty"`
	Warnings     []string                 `yaml:"warnings,omitempty"`
}

// StopInsertConfigResult reports one config's materialized stop.
type StopInsertConfigResult struct {
	ConfigID              string  `yaml:"id,omitempty"`
	Reference             bool    `yaml:"reference,omitempty"`
	StopSurface           int     `yaml:"stop_surface"`
	StopZ                 float64 `yaml:"stop_z"`
	StopDiameter          float64 `yaml:"stop_diameter"`
	Magnification         float64 `yaml:"magnification"`
	EntrancePupilZ        float64 `yaml:"entrance_pupil_z"`
	EntrancePupilDiameter float64 `yaml:"entrance_pupil_diameter"`
	EPZErrorMM            float64 `yaml:"ep_z_error_mm"`
	EPDErrorMM            float64 `yaml:"epd_error_mm"`
	PreviousSurface       int     `yaml:"previous_surface,omitempty"`
	NextSurface           int     `yaml:"next_surface,omitempty"`
	GapFrontMM            float64 `yaml:"gap_front_mm"`
	GapRearMM             float64 `yaml:"gap_rear_mm"`
}

// StopRemoveConfigResult reports one config's dematerialized stop.
type StopRemoveConfigResult struct {
	ConfigID        string  `yaml:"id,omitempty"`
	Reference       bool    `yaml:"reference,omitempty"`
	RemovedSurface  int     `yaml:"removed_surface"`
	RemovedZ        float64 `yaml:"removed_z"`
	RemovedDiameter float64 `yaml:"removed_diameter"`
	PreviousSurface int     `yaml:"previous_surface,omitempty"`
	NextSurface     int     `yaml:"next_surface,omitempty"`
	// MergedThickness is the air gap the removed plane occupied, folded back
	// into the surface in front of it (0 when the stop was the first surface).
	MergedThickness       float64 `yaml:"merged_thickness,omitempty"`
	EntrancePupilZ        float64 `yaml:"entrance_pupil_z"`
	EntrancePupilDiameter float64 `yaml:"entrance_pupil_diameter"`
	Magnification         float64 `yaml:"magnification,omitempty"`
}

// StopRemoveResult is the report emitted by `rayweave stop remove`: the
// entrance pupil now declared, the surface removed per config, the frame shift
// undone, the verification and the reference-repair warnings.
type StopRemoveResult struct {
	EntrancePupil   StopPupil `yaml:"entrance_pupil"`
	ReferenceConfig string    `yaml:"reference_config,omitempty"`
	// FrameShiftMM is the translation this command applied (the negative of the
	// one stop insert recorded) when the removed stop was the first surface.
	FrameShiftMM float64                  `yaml:"frame_shift_mm,omitempty"`
	DryRun       bool                     `yaml:"dry_run,omitempty"`
	Configs      []StopRemoveConfigResult `yaml:"configs"`
	Verification *StopInsertVerification  `yaml:"verification,omitempty"`
	Warnings     []string                 `yaml:"warnings,omitempty"`
}

// StopInsertVerification compares the entrance-pupil system with the
// materialized one: the per-field chief-ray spot RMS before and after.
type StopInsertVerification struct {
	Fields         []StopInsertFieldCheck `yaml:"fields,omitempty"`
	MaxRMSDeltaMM  float64                `yaml:"max_spot_rms_delta_mm"`
	MaxRMSDeltaRel float64                `yaml:"max_spot_rms_delta_rel"`
	Warning        string                 `yaml:"warning,omitempty"`
}

// StopInsertFieldCheck is one field's spot RMS in the verification.
type StopInsertFieldCheck struct {
	Index    int     `yaml:"index"`
	BeforeMM float64 `yaml:"before_spot_rms_mm"`
	AfterMM  float64 `yaml:"after_spot_rms_mm"`
}

// VignetteConfig configures the `vignette` subcommand (the `vignette:` YAML
// section). All fields are optional; flags on the command line override them
// and the effective values are written back into the output section.
type VignetteConfig struct {
	Iterations int `yaml:"iterations,omitempty"`
	// ClearanceMM is the physical clearance added to each side of the fitted
	// clear diameter (mm).
	ClearanceMM float64 `yaml:"clearance_mm,omitempty"`
	// LegacyMarginMM decodes the renamed margin_mm key only to reject it.
	LegacyMarginMM float64 `yaml:"margin_mm,omitempty"`
}

// PlotConfig configures the `plot` subcommand (the `plot:` YAML section).
// All fields are optional; flags on the command line override them
// and the effective values are written back into the output section.
type PlotConfig struct {
	ElementColors   map[int]string `yaml:"element_colors,omitempty"`
	AsphereColors   map[int]string `yaml:"asphere_colors,omitempty"`
	AsphereColorAll string         `yaml:"asphere_color_all,omitempty"`
}

// VignettingField reports the per-field vignetting result for the `vignette`
// subcommand. Vignetting is the surviving fraction of the pupil grid;
// EntrancePupilZ / ExitPupilZ are the per-field dynamic pupils; BoundLower /
// BoundUpper are field 0's marginal-ray envelope at the field's entrance pupil
// plane, re-centred on this field's chief ray; MarginalYLower / MarginalYUpper
// are this field's marginal-ray heights there.
type VignettingField struct {
	Config        string  `yaml:"config,omitempty"`
	FieldIndex    int     `yaml:"field_index"`
	AngleDeg      float64 `yaml:"angle_deg"`
	Vignetting    float64 `yaml:"vignetting"`
	GridTotal     int     `yaml:"grid_total"`
	GridSurviving int     `yaml:"grid_surviving"`
	// PrescribedVignetting is the field's survival on the full prescribed
	// pupil (hex, no declared ellipse) — the number `zoom` / `chief` and the
	// optimizer's vignetting_factor constraint report. Vignetting above is the
	// stricter fixed-aperture/crossing-frame fraction this command reports;
	// both are written so the two definitions can be compared.
	PrescribedVignetting float64 `yaml:"prescribed_vignetting,omitempty"`
	EntrancePupilZ       float64 `yaml:"entrance_pupil_z,omitempty"`
	ExitPupilZ           float64 `yaml:"exit_pupil_z,omitempty"`
	BoundLower           float64 `yaml:"bound_lower,omitempty"`
	BoundUpper           float64 `yaml:"bound_upper,omitempty"`
	MarginalYLower       float64 `yaml:"marginal_y_lower,omitempty"`
	MarginalYUpper       float64 `yaml:"marginal_y_upper,omitempty"`
	// Clipping breaks the lost grid rays (GridTotal - GridSurviving) down by
	// cause, sorted by count descending. It is omitted when no ray was lost.
	Clipping []ClipCause `yaml:"clipping,omitempty"`
}

// ApertureKind values name the surface field a vignette clip enforced.
const (
	ApertureKindStop     = "stop"
	ApertureKindFixed    = "fixed"
	ApertureKindComputed = "computed"
	ApertureKindMax      = "max"
)

// ClipCause values name why vignette grid rays were lost.
const (
	ClipCauseAperture = "aperture"
	ClipCauseFrame    = "frame"
	ClipCauseMiss     = "miss"
	ClipCauseTIR      = "tir"
	ClipCauseOther    = "other"
)

// ClipCause groups vignette grid rays lost for one reason. For an aperture
// clip SurfaceID, ApertureKind and EffectiveDiameter name the limiting
// surface and its enforced diameter, and WorstMargin is the most negative
// signed clearance (mm) among the clipped rays. A miss/TIR names the failure
// surface; a frame cut has no surface. Count is the number of lost rays.
type ClipCause struct {
	Cause             string   `yaml:"cause"`
	SurfaceID         int      `yaml:"surface_id,omitempty"`
	ApertureKind      string   `yaml:"aperture_kind,omitempty"`
	EffectiveDiameter float64  `yaml:"effective_diameter,omitempty"`
	Count             int      `yaml:"count"`
	WorstMargin       *float64 `yaml:"worst_margin,omitempty"`
}

// DiameterState records one fit-managed surface's computed clear diameter
// before and after a `vignette` pass.
type DiameterState struct {
	SurfaceID int     `yaml:"surface_id"`
	Before    float64 `yaml:"before"`
	After     float64 `yaml:"after"`
}

// VignettingResult is the report emitted by the `vignette` subcommand.
type VignettingResult struct {
	Iterations  int               `yaml:"iterations"`
	StopSurface int               `yaml:"stop_surface,omitempty"`
	Diameters   []DiameterState   `yaml:"diameters"`
	Fields      []VignettingField `yaml:"fields"`
}

// ZoomFieldSummary is one field's row in a ZoomConfigSummary: where the chief
// ray lands and how the prescribed pupil grid fares there.
type ZoomFieldSummary struct {
	FieldIndex  int     `yaml:"field_index"`
	AngleDeg    float64 `yaml:"angle_deg"`
	ImageHeight float64 `yaml:"image_height"`
	// SpotRMS is the RMS spot radius at the reference surface (mm), over the
	// grid rays that reached it — the same statistic chief_rays[].spot_stats.rms_r
	// reports for the same field.
	SpotRMS float64 `yaml:"spot_rms,omitempty"`
	// Vignetting is the surviving fraction of the prescribed pupil grid
	// (GridSurviving / GridTotal): rays lost to an aperture clip or crossing.
	Vignetting    float64 `yaml:"vignetting"`
	GridTotal     int     `yaml:"grid_total"`
	GridSurviving int     `yaml:"grid_surviving"`
	// WhiteSpotRMS is the wavelength-weighted spot RMS (mm) over the
	// config's resolved wavelength set.
	WhiteSpotRMS float64 `yaml:"white_spot_rms,omitempty"`
	// LateralColor is the chief-ray height spread over the set.
	LateralColor *LateralColorStats `yaml:"lateral_color,omitempty"`
}

// ZoomConfigSummary is one configuration's row in a ZoomSummary: the first-order
// data of that zoom position (paraxial) plus its per-field behaviour (chief
// grid). The field names match paraxial_result / chief_rays so a value read here
// means the same thing as in those sections.
type ZoomConfigSummary struct {
	ID                       string  `yaml:"id"`
	Active                   bool    `yaml:"active"`
	FocalLength              float64 `yaml:"focal_length,omitempty"`
	EntrancePupilDiameter    float64 `yaml:"entrance_pupil_diameter,omitempty"`
	ImageSpaceFNumber        float64 `yaml:"image_space_f_number,omitempty"`
	InfConjImageSpaceFNumber float64 `yaml:"inf_conj_image_space_f_number,omitempty"`
	TotalTrack               float64 `yaml:"total_track,omitempty"`
	// ImagePlaneZ is the reference surface's vertex Z in the document frame
	// (the same PhysicalZ the psf/focus commands use as the image plane).
	ImagePlaneZ float64 `yaml:"image_plane_z,omitempty"`
	// Color is the config's paraxial colour summary (axial colour, secondary
	// spectrum and weighted white EFL/BFL) when it declares wavelengths.
	Color *ParaxialColor `yaml:"color,omitempty"`
	// MinRimGap is the tightest axial air clearance between adjacent elements at
	// their shared clear-aperture rim (mm), and MinRimGapSurface the pair's front
	// surface. It is the mechanical gap a barrel has to leave; a zoom whose
	// positions share one element needs it to stay positive at every position.
	MinRimGap        float64 `yaml:"min_rim_gap,omitempty"`
	MinRimGapSurface int     `yaml:"min_rim_gap_surface,omitempty"`
	// MinEdgeThickness is the tightest glass edge of the config's elements at
	// their own clear-aperture rim (mm), and MinEdgeThicknessSurface the front
	// surface of the element that carries it. The seed reports it on a saved lens
	// whose glass is thin at the edge (it warns instead of rejecting), so the same
	// number appears here for a saved start.
	MinEdgeThickness        float64            `yaml:"min_edge_thickness,omitempty"`
	MinEdgeThicknessSurface int                `yaml:"min_edge_thickness_surface,omitempty"`
	Fields                  []ZoomFieldSummary `yaml:"fields,omitempty"`
}

// ZoomSummary is the report emitted by the `zoom` subcommand: one row per
// configuration, so a zoom's per-position first order, spot size and vignetting
// can be read without looping `paraxial` and `chief` by hand.
type ZoomSummary struct {
	ReferenceWavelength float64             `yaml:"reference_wavelength"`
	NumRays             int                 `yaml:"num_rays"`
	Configs             []ZoomConfigSummary `yaml:"configs"`
}

// SpectralEntry is one point of a custom spectral power distribution
// (wavelength in nm, relative power). Used by psf.spectral_entries.
type SpectralEntry struct {
	Wavelength float64 `yaml:"wavelength"`
	Relative   float64 `yaml:"relative"`
}

// SpectralConfig describes a continuous light source used by the "spectral"
// wavelength set. The evaluation commands sample it at Step, the optimiser at
// OptimizeStep; both default to 5 nm and 10 nm respectively. Entries, when
// present, replace the range/step grid and become the explicit sample set.
type SpectralConfig struct {
	Curve        string          `yaml:"curve,omitempty"`         // D65 | FLAT | custom
	Range        []float64       `yaml:"range,omitempty"`         // [min, max] nm
	Step         float64         `yaml:"step,omitempty"`          // nm, evaluation
	OptimizeStep float64         `yaml:"optimize_step,omitempty"` // nm, optimisation
	Entries      []SpectralEntry `yaml:"entries,omitempty"`
}

// WavelengthSample is one resolved wavelength of a wavelength set. Value is in
// mm, matching every other wavelength field in the document. Weight is the
// normalised weight (Σ = 1); RawWeight is the weight before normalisation.
type WavelengthSample struct {
	Value     float64 `yaml:"value"`
	Label     string  `yaml:"label,omitempty"`
	Weight    float64 `yaml:"weight,omitempty"`
	RawWeight float64 `yaml:"-"`
}

// PSFMTFConfig configures the OTF/MTF computation derived from each PSF grid
// (the psf.mtf_config YAML section). A nil / empty config uses the defaults.
type PSFMTFConfig struct {
	// Frequencies are user-selected spatial frequencies (cycles/mm) at which
	// the OTF/MTF is reported under `evaluated`.
	Frequencies []float64 `yaml:"frequencies,omitempty"`
	// Thresholds are the MTF levels whose cut-off frequencies are reported
	// (default [0.50, 0.30, 0.10]).
	Thresholds []float64 `yaml:"thresholds,omitempty"`
	// MaxFrequency caps the reported curves in cycles/mm; 0 = the Nyquist
	// frequency of the image-plane grid.
	MaxFrequency float64 `yaml:"max_frequency,omitempty"`
	// FrequencyPoints is the number of samples along the reported curve; 0 =
	// the FFT grid size / 2.
	FrequencyPoints int `yaml:"frequency_points,omitempty"`
	// SpectralCurve selects the SPD for polychromatic MTF weighting:
	// "" (monochromatic), "D65", "FLAT". Independent of psf.spectral_curve.
	SpectralCurve string `yaml:"spectral_curve,omitempty"`
	// SpectralEntries overrides SpectralCurve with custom (nm, relative) points.
	SpectralEntries []SpectralEntry `yaml:"spectral_entries,omitempty"`
	// CombinationMethod selects how to combine wavelengths for MTF:
	// "intensity" (default) = incoherent sum of intensities -> MTF from combined PSF
	// "otf" = weighted average of monochromatic OTFs -> MTF from combined OTF
	CombinationMethod string `yaml:"combination_method,omitempty"`
}

// PSFMTFPoint is one OTF/MTF sample at a spatial frequency.
type PSFMTFPoint struct {
	Frequency float64 `yaml:"frequency"` // cycles/mm
	OTFReal   float64 `yaml:"otf_real"`
	OTFImag   float64 `yaml:"otf_imag"`
	MTF       float64 `yaml:"mtf"`
	PTF       float64 `yaml:"ptf,omitempty"` // phase in radians, about the PSF centroid
}

// PSFMTFCross is an MTF-level crossing: the frequency at which the MTF equals
// the given level.
type PSFMTFCross struct {
	MTF       float64 `yaml:"mtf"`
	Frequency float64 `yaml:"frequency"` // cycles/mm
}

// PSFMTFAxis holds the OTF/MTF data along one image-plane axis
// (sagittal = X, tangential = Y, the image-height direction).
type PSFMTFAxis struct {
	Curve      []PSFMTFPoint `yaml:"curve,omitempty"`
	Thresholds []PSFMTFCross `yaml:"thresholds,omitempty"`
	Evaluated  []PSFMTFPoint `yaml:"evaluated,omitempty"`
	// Nyquist is the highest frequency (cycles/mm) the sampled PSF grid can
	// represent. Requests above it are not reported as silently clamped
	// numbers: they are omitted from Evaluated and reported as out of range.
	Nyquist float64 `yaml:"-" json:"-"`
}

// WavelengthMTF holds per-wavelength MTF threshold crossings and evaluated
// points for polychromatic MTF results. Curve is omitted to keep output compact.
type WavelengthMTF struct {
	Wavelength     float64    `yaml:"wavelength"`      // mm
	SpectralWeight float64    `yaml:"spectral_weight"` // SPD weight × transmittance × Δλ
	Sagittal       PSFMTFAxis `yaml:"sagittal"`        // Thresholds, Evaluated only
	Tangential     PSFMTFAxis `yaml:"tangential"`      // Thresholds, Evaluated only
}

// PSFMTFSummary is the MTF/OTF summary of one PSF result.
type PSFMTFSummary struct {
	Sagittal          PSFMTFAxis      `yaml:"sagittal"`
	Tangential        PSFMTFAxis      `yaml:"tangential"`
	SpectralCurve     string          `yaml:"spectral_curve,omitempty"`
	CombinationMethod string          `yaml:"combination_method,omitempty"`
	WavelengthMTFs    []WavelengthMTF `yaml:"wavelength_mtfs,omitempty"`
}

// PSFConfig configures the `psf` subcommand (the `psf:` YAML section).
// All fields are optional; flags on the command line override them.
type PSFConfig struct {
	ReferenceSurface int       `yaml:"reference_surface,omitempty"`
	GridSize         int       `yaml:"grid_size,omitempty"`
	HalfWidth        float64   `yaml:"half_width,omitempty"`
	NumRays          int       `yaml:"num_rays,omitempty"`
	Fields           []int     `yaml:"fields,omitempty"`
	Wavelengths      []float64 `yaml:"wavelengths,omitempty"`
	// WavelengthSet selects a resolved set instead of the raw Wavelengths
	// list: "design" (configs[].wavelengths, weighted), "spectral" (the
	// document spectrum) or "custom" (Wavelengths, equal weights).
	WavelengthSet string `yaml:"wavelength_set,omitempty"`
	Polarization  string `yaml:"polarization,omitempty"`
	// Workers bounds the Huygens-integration and wavefront-tracing
	// parallelism (0 = runtime.NumCPU()).
	Workers int `yaml:"huygens_workers,omitempty"`
	// SpectralCurve selects a polychromatic ("white") PSF computation:
	// "D65" (CIE standard illuminant, the default) or "FLAT". When set, each
	// field's monochromatic PSFs are combined with the SPD-weighted sum.
	SpectralCurve string `yaml:"spectral_curve,omitempty"`
	// SpectralEntries overrides SpectralCurve with a custom spectral power
	// distribution (wavelength nm, relative power).
	SpectralEntries []SpectralEntry `yaml:"spectral_entries,omitempty"`
	// BestFocus evaluates each field at its best-focus image plane (removes
	// field-curvature defocus before the Huygens integral).
	BestFocus bool `yaml:"best_focus,omitempty"`
	// GridType selects the entrance-pupil grid ("polar" default, "square",
	// "hex"); "" keeps the default.
	GridType GridType `yaml:"grid_type,omitempty"`
	// ConvergeCheck re-evaluates each result at a higher ray count to label
	// sampling convergence (Converged / strehl_rel_change in psf_results[]).
	// A nil pointer means "not specified" — the psf command then defaults to ON;
	// false explicitly disables. Ptr distinguishes "absent" from "set false".
	ConvergeCheck *bool `yaml:"converge_check,omitempty"`
	// ConvergeTol is the relative Strehl change threshold for convergence
	// (default 0.10); ignored when ConvergeCheck is false.
	ConvergeTol float64 `yaml:"converge_tol,omitempty"`
	// MTFCfg configures the OTF/MTF computation (defaults when absent).
	MTFCfg *PSFMTFConfig `yaml:"mtf_config,omitempty"`
}

// FocusConfig configures the `focus` subcommand family (the `focus:` YAML
// section): image-plane comparison tools that evaluate the same system under
// three conventions — the input file plane, the single all-field best focus,
// and each field's own best focus. MTF holds the `focus mtf` options; PSF
// holds the `focus psf` options.
type FocusConfig struct {
	MTF  *FocusMTFConfig  `yaml:"mtf,omitempty"`
	PSF  *FocusPSFConfig  `yaml:"psf,omitempty"`
	Spot *FocusSpotConfig `yaml:"spot,omitempty"`
}

// FocusMTFConfig configures `focus mtf`: the MTF at the requested spatial
// frequencies (with the matching Strehl/FWHM) compared across the plane
// conventions. All fields are optional; flags override them.
type FocusMTFConfig struct {
	// Wavelengths in mm (default: config wavelengths, else the reference).
	Wavelengths []float64 `yaml:"wavelengths,omitempty"`
	// WavelengthSet selects a resolved set (design | spectral | custom).
	WavelengthSet string `yaml:"wavelength_set,omitempty"`
	// Frequencies are the spatial frequencies (cycles/mm) reported per plane
	// (default: [50]).
	Frequencies []float64 `yaml:"frequencies,omitempty"`
	// Fields selects the chief field indices to analyse (default: all).
	Fields []int `yaml:"fields,omitempty"`
	// Planes selects the compared conventions: file, all, best (default: all
	// three). "all" is the single all-field best-focus plane, "best" the
	// per-field best-focus plane.
	Planes []string `yaml:"planes,omitempty"`
	// NumRays is the entrance-pupil grid ray count per field (default 400).
	NumRays int `yaml:"num_rays,omitempty"`
	// GridSize is the image-plane pixels per side (default 64).
	GridSize int `yaml:"grid_size,omitempty"`
	// Polarization is the input state: RCP (default) | LCP | X | Y | RCP+LCP.
	Polarization string `yaml:"polarization,omitempty"`
	// ReferenceSurface is the wavefront sampling surface (0 = the last optical
	// surface).
	ReferenceSurface int `yaml:"reference_surface,omitempty"`
	// ConvergeCheck labels sampling convergence by re-evaluating at 1.5× the
	// ray count. The focus commands default it OFF (the comparison is about the
	// plane, not the sampling); a nil pointer keeps the default.
	ConvergeCheck *bool `yaml:"converge_check,omitempty"`
	// ThroughFocus, when set, replaces the plane comparison with a
	// through-focus scan (From/Step/Count planes, mm) around each base plane
	// listed in Planes. The bases are limited to file / all / on_axis.
	ThroughFocus *FocusThroughFocus `yaml:"through_focus,omitempty"`
}

// FocusPSFConfig configures `focus psf`: the PSF metrics (Strehl, FWHM,
// encircled energy, centroid) compared across the same plane conventions.
type FocusPSFConfig struct {
	Wavelengths      []float64 `yaml:"wavelengths,omitempty"`
	WavelengthSet    string    `yaml:"wavelength_set,omitempty"`
	Fields           []int     `yaml:"fields,omitempty"`
	Planes           []string  `yaml:"planes,omitempty"`
	NumRays          int       `yaml:"num_rays,omitempty"`
	GridSize         int       `yaml:"grid_size,omitempty"`
	Polarization     string    `yaml:"polarization,omitempty"`
	ReferenceSurface int       `yaml:"reference_surface,omitempty"`
	ConvergeCheck    *bool     `yaml:"converge_check,omitempty"`
	// ThroughFocus, when set, replaces the plane comparison with a
	// through-focus scan (From/Step/Count planes, mm) around each base plane
	// listed in Planes. The bases are limited to file / all / on_axis.
	ThroughFocus *FocusThroughFocus `yaml:"through_focus,omitempty"`
}

// FocusThroughFocus defines a through-focus scan: Count image planes at
// From + i*Step (mm, relative to the scan's base plane), i = 0..Count-1.
type FocusThroughFocus struct {
	From  float64 `yaml:"from" json:"from"`
	Step  float64 `yaml:"step" json:"step"`
	Count int     `yaml:"count" json:"count"`
}

// FocusSpotConfig configures `focus spot`: the geometric (ray) spot RMS and its
// x/y and tangential/sagittal decompositions, compared across the same plane
// conventions. It needs no Huygens integral, so it is much cheaper than
// `focus psf`.
type FocusSpotConfig struct {
	Wavelengths      []float64 `yaml:"wavelengths,omitempty"`
	WavelengthSet    string    `yaml:"wavelength_set,omitempty"`
	Fields           []int     `yaml:"fields,omitempty"`
	Planes           []string  `yaml:"planes,omitempty"`
	NumRays          int       `yaml:"num_rays,omitempty"`
	Polarization     string    `yaml:"polarization,omitempty"`
	ReferenceSurface int       `yaml:"reference_surface,omitempty"`
	// ThroughFocus, when set, replaces the plane comparison with a
	// through-focus scan around each base plane in Planes (file/all/on_axis).
	ThroughFocus *FocusThroughFocus `yaml:"through_focus,omitempty"`
}

// WavefrontConfig configures the `wavefront` subcommand (the `wavefront:`
// YAML section). All fields are optional; flags on the command line override
// them (CLI wins, effective values written back).
type WavefrontConfig struct {
	// ReferenceSurface is the surface on which the wavefront is sampled.
	// 0 (default) = the last optical surface.
	ReferenceSurface int `yaml:"reference_surface,omitempty"`
	// NumRays is the entrance-pupil grid ray count per field (default 400).
	NumRays int `yaml:"num_rays,omitempty"`
	// Fields selects which chief field indices to analyse (default: all).
	Fields []int `yaml:"fields,omitempty"`
	// Wavelengths in mm (default: chief wavelengths, else 587.56 nm).
	Wavelengths []float64 `yaml:"wavelengths,omitempty"`
	// WavelengthSet selects a resolved set (design | spectral | custom).
	WavelengthSet string `yaml:"wavelength_set,omitempty"`
	// Polarization input state: RCP (default) | LCP | X | Y | RCP+LCP.
	Polarization string `yaml:"polarization,omitempty"`
	// Workers bounds the per-field task parallelism (0 = runtime.NumCPU()).
	Workers int `yaml:"workers,omitempty"`
	// ZernikeMaxOrder is the highest Fringe index to fit (default 15).
	ZernikeMaxOrder int `yaml:"zernike_max_order,omitempty"`
	// MapGrid is the per-side resolution of the interpolated wavefront map
	// written by --csv (default 64).
	MapGrid int `yaml:"map_grid,omitempty"`
	// BestFocus configures the weighted best-image-plane shift.
	BestFocus *WavefrontBestFocusConfig `yaml:"best_focus,omitempty"`
}

// WavefrontBestFocusConfig is the best-focus sub-section of the wavefront:
// section. When enabled, the best-fit-sphere center Z per field is combined
// (weight_type: uniform | custom) into a single image-plane shift that is
// applied to the output configs' image-plane decenter.
type WavefrontBestFocusConfig struct {
	Enabled bool `yaml:"enabled,omitempty"`
	// WeightType is "uniform" (default) or "custom".
	WeightType string `yaml:"weight_type,omitempty"`
	// CustomWeights is used when WeightType == "custom". It must match the
	// number of analysed fields.
	CustomWeights []float64 `yaml:"custom_weights,omitempty"`
	// OutputShiftedLens writes a standalone shifted-lens document to FILE.
	OutputShiftedLens string `yaml:"output_shifted_lens,omitempty"`
}

// PolarizationLabel identifies an input polarization state in PSF output.
type PolarizationLabel string

const (
	PolRCP    PolarizationLabel = "RCP"
	PolLCP    PolarizationLabel = "LCP"
	PolX      PolarizationLabel = "X"
	PolY      PolarizationLabel = "Y"
	PolRCPLCP PolarizationLabel = "RCP+LCP"
)

// PSFResult is the per-field/wavelength/polarization PSF summary carried in
// the pipeline YAML. The full intensity grid is written to --yaml/--csv files
// (see PSFResult.OutputFile) to keep the pipeline stream small.
type PSFResult struct {
	FieldIndex        int     `yaml:"field_index"`
	FieldAngle        float64 `yaml:"field_angle"`
	Wavelength        float64 `yaml:"wavelength,omitempty"`
	Polarization      string  `yaml:"polarization"`
	StrehlRatio       float64 `yaml:"strehl_ratio"`
	FWHMX             float64 `yaml:"fwhm_x"`
	FWHMY             float64 `yaml:"fwhm_y"`
	CentroidX         float64 `yaml:"centroid_x"`
	CentroidY         float64 `yaml:"centroid_y"`
	PeakValue         float64 `yaml:"peak_value"`
	PeakX             float64 `yaml:"peak_x"`
	PeakY             float64 `yaml:"peak_y"`
	EncircledEnergy50 float64 `yaml:"encircled_energy_50"`
	AiryRadius        float64 `yaml:"airy_radius"`
	GridSize          int     `yaml:"grid_size"`
	Resolution        float64 `yaml:"resolution"`
	TotalRays         int     `yaml:"total_rays"`
	ValidRays         int     `yaml:"valid_rays"`
	Vignetted         int     `yaml:"vignetted,omitempty"`
	OutputFile        string  `yaml:"output_file,omitempty"`
	// BestFocusShift is the applied image-plane shift in mm; 0 = fixed plane.
	BestFocusShift float64 `yaml:"best_focus_shift_mm,omitempty"`
	// Sampling-convergence report (present when psf.converge_check is on):
	// Converged is whether the Strehl was stable when re-evaluated at the higher
	// ray count CheckRays; StrehlRelChange is the relative Strehl change. The
	// pointer keeps `converged: false` visible in the output (omitempty would
	// hide it) while remaining absent when the check is disabled.
	Converged       *bool   `yaml:"converged,omitempty"`
	StrehlRelChange float64 `yaml:"strehl_rel_change,omitempty"`
	CheckRays       int     `yaml:"check_rays,omitempty"`
	// SpectralCurve is set for polychromatic results (wavelength is omitted).
	SpectralCurve string `yaml:"spectral_curve,omitempty"`
	// MTF is the OTF/MTF summary (thresholds, and evaluated frequencies when
	// configured). Full curves go to the --yaml file.
	MTF *PSFMTFSummary `yaml:"mtf,omitempty"`
}

// FocusComparison is the pipeline result of a `focus` sub-subcommand: the
// plane-comparison table under either the MTF or the PSF metric set, or a
// through-focus scan. Exactly one of MTF/PSF/ThroughFocus is populated.
type FocusComparison struct {
	MTF          *FocusMTFComparison          `yaml:"mtf,omitempty" json:"mtf,omitempty"`
	PSF          *FocusPSFComparison          `yaml:"psf,omitempty" json:"psf,omitempty"`
	Spot         *FocusSpotComparison         `yaml:"spot,omitempty" json:"spot,omitempty"`
	ThroughFocus *FocusThroughFocusComparison `yaml:"through_focus,omitempty" json:"through_focus,omitempty"`
}

// FocusSpotComparison is the `focus spot` table: per (field, wavelength) the
// geometric spot RMS (and its decompositions) under each plane convention.
type FocusSpotComparison struct {
	Planes                 []string       `yaml:"planes" json:"planes"`
	FocusPlaneAllShiftMM   float64        `yaml:"focus_plane_all_shift_mm,omitempty" json:"focus_plane_all_shift_mm,omitempty"`
	FocusPlaneWhiteShiftMM float64        `yaml:"focus_plane_white_shift_mm,omitempty" json:"focus_plane_white_shift_mm,omitempty"`
	Polarization           string         `yaml:"polarization,omitempty" json:"polarization,omitempty"`
	Rows                   []FocusSpotRow `yaml:"rows" json:"rows"`
}

// FocusSpotRow is one (field, wavelength) spot comparison row.
type FocusSpotRow struct {
	FieldIndex      int             `yaml:"field_index" json:"field_index"`
	FieldAngle      float64         `yaml:"field_angle" json:"field_angle"`
	Wavelength      float64         `yaml:"wavelength" json:"wavelength"`
	File            *FocusSpotPlane `yaml:"file,omitempty" json:"file,omitempty"`
	FocusPlaneAll   *FocusSpotPlane `yaml:"focus_plane_all,omitempty" json:"focus_plane_all,omitempty"`
	FocusPlaneWhite *FocusSpotPlane `yaml:"focus_plane_white,omitempty" json:"focus_plane_white,omitempty"`
	BestFocus       *FocusSpotPlane `yaml:"best_focus,omitempty" json:"best_focus,omitempty"`
}

// FocusSpotPlane is the geometric spot summary at one plane convention. All
// values are mm (radii about the flux-weighted centroid).
type FocusSpotPlane struct {
	SpotRMS   float64 `yaml:"spot_rms" json:"spot_rms"`
	SpotRMSX  float64 `yaml:"spot_rms_x" json:"spot_rms_x"`
	SpotRMSY  float64 `yaml:"spot_rms_y" json:"spot_rms_y"`
	SpotRMST  float64 `yaml:"spot_rms_t" json:"spot_rms_t"`
	SpotRMSS  float64 `yaml:"spot_rms_s" json:"spot_rms_s"`
	CentroidX float64 `yaml:"centroid_x" json:"centroid_x"`
	CentroidY float64 `yaml:"centroid_y" json:"centroid_y"`
	// BestFocusShiftMM is the per-field best-focus shift (mm) applied for the
	// best_focus convention; 0 for the fixed planes.
	BestFocusShiftMM float64 `yaml:"best_focus_shift_mm,omitempty" json:"best_focus_shift_mm,omitempty"`
}

// FocusThroughFocusComparison is the `focus mtf|psf --through-focus` result: a
// scan of Count image planes at From + i*Step (mm, relative to each scan's base
// plane) around every requested base plane.
type FocusThroughFocusComparison struct {
	// Metric is "psf" or "mtf".
	Metric string  `yaml:"metric" json:"metric"`
	From   float64 `yaml:"from" json:"from"`
	Step   float64 `yaml:"step" json:"step"`
	Count  int     `yaml:"count" json:"count"`
	// Frequencies are the reported MTF frequencies (cycles/mm); present for
	// metric == "mtf".
	Frequencies  []float64               `yaml:"frequencies,omitempty" json:"frequencies,omitempty"`
	Polarization string                  `yaml:"polarization,omitempty" json:"polarization,omitempty"`
	Scans        []FocusThroughFocusScan `yaml:"scans" json:"scans"`
}

// FocusThroughFocusScan is the through-focus scan around one base plane.
type FocusThroughFocusScan struct {
	// Base is the base plane selector: file | all | on_axis.
	Base string `yaml:"base" json:"base"`
	// BaseShiftMM is the base plane's image-plane shift from the file plane
	// (mm); 0 for file.
	BaseShiftMM float64                `yaml:"base_shift_mm,omitempty" json:"base_shift_mm,omitempty"`
	Rows        []FocusThroughFocusRow `yaml:"rows" json:"rows"`
}

// FocusThroughFocusRow is one (field, wavelength) scan row: one point per
// scanned plane.
type FocusThroughFocusRow struct {
	FieldIndex int                      `yaml:"field_index" json:"field_index"`
	FieldAngle float64                  `yaml:"field_angle" json:"field_angle"`
	Wavelength float64                  `yaml:"wavelength" json:"wavelength"`
	Points     []FocusThroughFocusPoint `yaml:"points" json:"points"`
}

// FocusThroughFocusPoint is one scanned plane's metrics. FocusMM is the plane
// position relative to the scan's base plane (mm). FWHM/EE/centroid are filled
// for metric == "psf"; the MTF arrays for metric == "mtf".
type FocusThroughFocusPoint struct {
	FocusMM           float64   `yaml:"focus_mm" json:"focus_mm"`
	Strehl            float64   `yaml:"strehl,omitempty" json:"strehl,omitempty"`
	FWHMX             float64   `yaml:"fwhm_x,omitempty" json:"fwhm_x,omitempty"`
	FWHMY             float64   `yaml:"fwhm_y,omitempty" json:"fwhm_y,omitempty"`
	EncircledEnergy50 float64   `yaml:"encircled_energy_50,omitempty" json:"encircled_energy_50,omitempty"`
	CentroidX         float64   `yaml:"centroid_x,omitempty" json:"centroid_x,omitempty"`
	CentroidY         float64   `yaml:"centroid_y,omitempty" json:"centroid_y,omitempty"`
	SpotRMS           float64   `yaml:"spot_rms,omitempty" json:"spot_rms,omitempty"`
	SpotRMSX          float64   `yaml:"spot_rms_x,omitempty" json:"spot_rms_x,omitempty"`
	SpotRMSY          float64   `yaml:"spot_rms_y,omitempty" json:"spot_rms_y,omitempty"`
	SpotRMST          float64   `yaml:"spot_rms_t,omitempty" json:"spot_rms_t,omitempty"`
	SpotRMSS          float64   `yaml:"spot_rms_s,omitempty" json:"spot_rms_s,omitempty"`
	Sagittal          []float64 `yaml:"mtf_sagittal,omitempty" json:"mtf_sagittal,omitempty"`
	Tangential        []float64 `yaml:"mtf_tangential,omitempty" json:"mtf_tangential,omitempty"`
}

// FocusMTFComparison is the `focus mtf` table: per (field, wavelength) the MTF
// at each requested frequency (plus Strehl/FWHM) under each plane convention.
type FocusMTFComparison struct {
	// Planes are the compared conventions in canonical order (file,
	// focus_plane_all, best_focus).
	Planes []string `yaml:"planes" json:"planes"`
	// Frequencies are the reported spatial frequencies (cycles/mm); each
	// plane's sagittal/tangential arrays are aligned to this list.
	Frequencies []float64 `yaml:"frequencies" json:"frequencies"`
	// FocusPlaneAllShiftMM is the image-plane shift the `all` convention
	// applied (mm); 0 when the `all` plane was not requested.
	FocusPlaneAllShiftMM   float64       `yaml:"focus_plane_all_shift_mm,omitempty" json:"focus_plane_all_shift_mm,omitempty"`
	FocusPlaneWhiteShiftMM float64       `yaml:"focus_plane_white_shift_mm,omitempty" json:"focus_plane_white_shift_mm,omitempty"`
	Polarization           string        `yaml:"polarization,omitempty" json:"polarization,omitempty"`
	Rows                   []FocusMTFRow `yaml:"rows" json:"rows"`
}

// FocusMTFRow is one (field, wavelength) comparison row. The plane blocks are
// present only for the conventions that were requested.
type FocusMTFRow struct {
	FieldIndex      int            `yaml:"field_index" json:"field_index"`
	FieldAngle      float64        `yaml:"field_angle" json:"field_angle"`
	Wavelength      float64        `yaml:"wavelength" json:"wavelength"`
	File            *FocusMTFPlane `yaml:"file,omitempty" json:"file,omitempty"`
	FocusPlaneAll   *FocusMTFPlane `yaml:"focus_plane_all,omitempty" json:"focus_plane_all,omitempty"`
	FocusPlaneWhite *FocusMTFPlane `yaml:"focus_plane_white,omitempty" json:"focus_plane_white,omitempty"`
	BestFocus       *FocusMTFPlane `yaml:"best_focus,omitempty" json:"best_focus,omitempty"`
}

// FocusMTFPlane is the MTF summary at one plane convention. FWHM is a
// PSF-domain metric and is reported by `focus psf` (FocusPSFPlane), not here.
type FocusMTFPlane struct {
	Strehl float64 `yaml:"strehl" json:"strehl"`
	// BestFocusShiftMM is the per-field best-focus shift (mm) applied for the
	// best_focus convention; 0 for the fixed planes.
	BestFocusShiftMM float64 `yaml:"best_focus_shift_mm,omitempty" json:"best_focus_shift_mm,omitempty"`
	// Sagittal/Tangential are the MTF values at the comparison frequencies, in
	// the same order as FocusMTFComparison.Frequencies.
	Sagittal   []float64 `yaml:"mtf_sagittal,omitempty" json:"mtf_sagittal,omitempty"`
	Tangential []float64 `yaml:"mtf_tangential,omitempty" json:"mtf_tangential,omitempty"`
}

// FocusPSFComparison is the `focus psf` table: per (field, wavelength) the PSF
// metrics under each plane convention.
type FocusPSFComparison struct {
	Planes                 []string      `yaml:"planes" json:"planes"`
	FocusPlaneAllShiftMM   float64       `yaml:"focus_plane_all_shift_mm,omitempty" json:"focus_plane_all_shift_mm,omitempty"`
	FocusPlaneWhiteShiftMM float64       `yaml:"focus_plane_white_shift_mm,omitempty" json:"focus_plane_white_shift_mm,omitempty"`
	Polarization           string        `yaml:"polarization,omitempty" json:"polarization,omitempty"`
	Rows                   []FocusPSFRow `yaml:"rows" json:"rows"`
}

// FocusPSFRow is one (field, wavelength) PSF comparison row.
type FocusPSFRow struct {
	FieldIndex      int            `yaml:"field_index" json:"field_index"`
	FieldAngle      float64        `yaml:"field_angle" json:"field_angle"`
	Wavelength      float64        `yaml:"wavelength" json:"wavelength"`
	File            *FocusPSFPlane `yaml:"file,omitempty" json:"file,omitempty"`
	FocusPlaneAll   *FocusPSFPlane `yaml:"focus_plane_all,omitempty" json:"focus_plane_all,omitempty"`
	FocusPlaneWhite *FocusPSFPlane `yaml:"focus_plane_white,omitempty" json:"focus_plane_white,omitempty"`
	BestFocus       *FocusPSFPlane `yaml:"best_focus,omitempty" json:"best_focus,omitempty"`
}

// FocusPSFPlane is the PSF metric summary at one plane convention.
type FocusPSFPlane struct {
	Strehl            float64 `yaml:"strehl" json:"strehl"`
	FWHMX             float64 `yaml:"fwhm_x" json:"fwhm_x"`
	FWHMY             float64 `yaml:"fwhm_y" json:"fwhm_y"`
	EncircledEnergy50 float64 `yaml:"encircled_energy_50" json:"encircled_energy_50"`
	CentroidX         float64 `yaml:"centroid_x" json:"centroid_x"`
	CentroidY         float64 `yaml:"centroid_y" json:"centroid_y"`
	BestFocusShiftMM  float64 `yaml:"best_focus_shift_mm,omitempty" json:"best_focus_shift_mm,omitempty"`
}

// WavefrontResult is the per-run wavefront analysis carried in the pipeline
// YAML. It holds per-field paraboloid / best-fit-sphere / stabilized Zernike
// summaries (coefficients only — wavefront maps go to --yaml/--csv files) and,
// when best focus is enabled, the weighted image-plane shift.
type WavefrontResult struct {
	// Fields is one entry per analysed (field, wavelength, polarization).
	Fields []WavefrontFieldResult `yaml:"fields"`
	// BestFocus is present when the best-focus shift was computed.
	BestFocus *WavefrontBestFocus `yaml:"best_focus,omitempty"`
	// White is the wavelength-weighted wavefront summary (present for a
	// multi-wavelength analysis).
	White *WavefrontWhiteSummary `yaml:"white,omitempty"`
}

// WavefrontWhiteSummary aggregates the per-wavelength wavefront statistics by
// the resolved wavelength weights. RMS is sqrt(Σw·RMS²); Strehl is Σw·Strehl.
type WavefrontWhiteSummary struct {
	Wavelengths []WavelengthSample    `yaml:"wavelengths,omitempty"`
	Fields      []WavefrontWhiteField `yaml:"fields,omitempty"`
}

// WavefrontWhiteField is one field's weighted white wavefront summary.
type WavefrontWhiteField struct {
	FieldIndex int     `yaml:"field_index"`
	FieldAngle float64 `yaml:"field_angle"`
	RMS        float64 `yaml:"rms"`
	Strehl     float64 `yaml:"strehl"`
	Samples    int     `yaml:"samples,omitempty"`
}

// WavefrontFieldResult is the wavefront analysis of one (field, wavelength,
// polarization): the always-computed paraboloid, the best-fit sphere seeded
// from it, the stabilized Zernike decomposition of the residual, and summary
// statistics. All OPD/RMS values are in mm.
type WavefrontFieldResult struct {
	FieldIndex   int     `yaml:"field_index"`
	FieldAngle   float64 `yaml:"field_angle"`
	Wavelength   float64 `yaml:"wavelength"`
	Polarization string  `yaml:"polarization"`
	// Paraboloid is the least-squares quadratic fit
	// ax² + by² + cxy + dx + ey + f to the sampled OPD.
	Paraboloid WavefrontParaboloid `yaml:"paraboloid"`
	// Sphere is the best-fit sphere (radius + center), seeded analytically
	// from the paraboloid.
	Sphere WavefrontSphere `yaml:"best_fit_sphere"`
	// Zernike is the Fringe decomposition of the residual after removing the
	// paraboloid + best-fit-sphere low-order terms.
	Zernike    WavefrontZernike    `yaml:"zernike"`
	Statistics WavefrontStatistics `yaml:"statistics"`
	Samples    WavefrontSamples    `yaml:"samples"`
	// OutputFile references the full structured data written by --yaml.
	OutputFile string `yaml:"output_file,omitempty"`
}

// WavefrontParaboloid holds the paraboloid fit coefficients (in mm per mm² /
// mm / mm as appropriate) and the derived low-order aberration magnitudes.
type WavefrontParaboloid struct {
	X2          float64 `yaml:"x2"`
	Y2          float64 `yaml:"y2"`
	XY          float64 `yaml:"xy"`
	X           float64 `yaml:"x"`
	Y           float64 `yaml:"y"`
	Constant    float64 `yaml:"constant"`
	Defocus     float64 `yaml:"defocus"`
	Astigmatism float64 `yaml:"astigmatism"`
	Tilt        float64 `yaml:"tilt"`
	// RMSResidual is the RMS of OPD minus the paraboloid, in mm.
	RMSResidual float64 `yaml:"rms_residual"`
}

// WavefrontSphere is the best-fit sphere to the sampled OPD, in the reference
// surface's local frame (vertex at the origin).
type WavefrontSphere struct {
	Radius float64 `yaml:"radius"`
	Center Vec3    `yaml:"center"`
	// RMSResidual is the RMS of OPD minus the sphere, in mm.
	RMSResidual float64 `yaml:"rms_residual"`
}

// WavefrontZernike is a Fringe-Zernike decomposition of the wavefront
// residual (low-order paraboloid/sphere terms removed).
type WavefrontZernike struct {
	Basis        string                 `yaml:"basis"`
	MaxOrder     int                    `yaml:"max_order"`
	RemovedTerms []int                  `yaml:"removed_terms"`
	Terms        []WavefrontZernikeTerm `yaml:"terms"`
	// RMSResidual is the RMS of the fitted residual, in mm.
	RMSResidual float64 `yaml:"rms_residual"`
}

// WavefrontZernikeTerm is one Fringe Zernike term. The coefficient is in the
// Zemax convention (peak value on the unit circle = coefficient).
type WavefrontZernikeTerm struct {
	Index       int     `yaml:"index"`
	Name        string  `yaml:"name"`
	Coefficient float64 `yaml:"coefficient"`
}

// WavefrontStatistics summarizes the wavefront residual after best-fit-sphere
// removal.
type WavefrontStatistics struct {
	// RMS is the residual RMS OPD in mm.
	RMS float64 `yaml:"rms"`
	// PV is the residual peak-to-valley OPD in mm.
	PV float64 `yaml:"pv"`
	// Strehl is the exact peak-ratio Strehl |⟨e^{i(2π/λ)W}⟩|² of the residual
	// wavefront W: the pupil-area-weighted coherent average over the samples.
	// Unlike the Marechal approximation exp(-(2πσ/λ)²) — valid only for
	// σ ≲ 0.2λ, beyond which it collapses towards 0 — the exact average stays
	// meaningful for highly aberrated fields and matches psf's peak-ratio
	// Strehl at best focus.
	Strehl float64 `yaml:"strehl"`
}

// WavefrontSamples counts the pupil grid rays by outcome.
type WavefrontSamples struct {
	Total  int `yaml:"total"`
	Valid  int `yaml:"valid"`
	Missed int `yaml:"missed"`
}

// WavefrontBestFocus is the weighted best-image-plane shift computed from the
// per-field best-fit-sphere centers, plus the shift applied to the output
// configs' image plane.
type WavefrontBestFocus struct {
	WeightType      string                   `yaml:"weight_type"`
	PerField        []WavefrontFocusPerField `yaml:"per_field"`
	WeightedAverage WavefrontFocusAverage    `yaml:"weighted_average"`
	ShiftedLens     WavefrontShiftedLens     `yaml:"shifted_lens"`
}

// WavefrontFocusPerField is one field's contribution to the best-focus shift.
type WavefrontFocusPerField struct {
	FieldIndex       int     `yaml:"field_index"`
	ShiftWavelengths float64 `yaml:"shift_wavelengths"`
	ShiftMM          float64 `yaml:"shift_mm"`
	Weight           float64 `yaml:"weight"`
}

// WavefrontFocusAverage is the weighted average of the per-field shifts.
type WavefrontFocusAverage struct {
	ShiftWavelengths float64 `yaml:"shift_wavelengths"`
	ShiftMM          float64 `yaml:"shift_mm"`
}

// WavefrontShiftedLens records the image-plane shift and the (optional)
// shifted-lens file written by --output-shifted-lens.
type WavefrontShiftedLens struct {
	ShiftMM    float64 `yaml:"shift_mm"`
	OutputFile string  `yaml:"output_file,omitempty"`
}

type Output struct {
	Input            `yaml:",inline"`
	ChiefRays        []ChiefRayResult      `yaml:"chief_rays,omitempty"`
	Results          []RayResult           `yaml:"results,omitempty"`
	ParaxialResult   *ParaxialResult       `yaml:"paraxial_result,omitempty"`
	OptResults       *OptimizationResult   `yaml:"opt_results,omitempty"`
	GlobalResult     *GlobalResult         `yaml:"global_result,omitempty"`
	Vignetting       *VignettingResult     `yaml:"vignetting_result,omitempty"`
	ZoomSummary      *ZoomSummary          `yaml:"zoom_summary,omitempty"`
	CamPruneResult   *CamPruneResult       `yaml:"cam_prune,omitempty"`
	SeedResult       *SeedResult           `yaml:"seed_result,omitempty"`
	SeedSweepResult  *SeedSweepResult      `yaml:"seed_sweep_result,omitempty"`
	GlassSweepResult *GlassSweepResult     `yaml:"glass_sweep_result,omitempty"`
	GlassRankResult  *GlassRankResult      `yaml:"glass_rank_result,omitempty"`
	GlassAssign      *GlassAssignResult    `yaml:"glass_assign_result,omitempty"`
	GlassSelection   *GlassSelectionResult `yaml:"glass_selection_result,omitempty"`
	// SeedCandidates is the campaign's usable seeds in the compact streamed
	// form: one record per seed, carrying its variable vector so the next stage
	// can rebuild it from this document alone. A sweep appends to it as the
	// chunks complete; `seed select` and `seed merge` read it.
	SeedCandidates   []SeedRecord            `yaml:"seed_candidates,omitempty"`
	SeedSelection    *SeedSelectionResult    `yaml:"seed_selection_result,omitempty"`
	GPUAdapters      []GPUAdapterInfo        `yaml:"gpu_adapters,omitempty"`
	CamResult        *CamResult              `yaml:"cam_result,omitempty"`
	AsphereResult    *AsphereCandidateResult `yaml:"asphere_candidate_result,omitempty"`
	FocusComparison  *FocusComparison        `yaml:"focus_comparison,omitempty"`
	Stop             *StopInfo               `yaml:"stop,omitempty"`
	StopInsertResult *StopInsertResult       `yaml:"stop_insert_result,omitempty"`
	StopRemoveResult *StopRemoveResult       `yaml:"stop_remove_result,omitempty"`
	// AnalysisResults is the document's canonical numeric analysis store. Each
	// result carries its kind, config, system fingerprint and effective
	// settings; graphs select a matching entry and never recompute the physics
	// behind a stored result.
	AnalysisResults []AnalysisResult `yaml:"analysis_results,omitempty"`
}

type TMMInput struct {
	GlassCatalog *GlassCatalog  `yaml:"glass_catalog,omitempty"`
	NAir         float64        `yaml:"n_air"`
	NSub         float64        `yaml:"n_substrate"`
	Layers       []CoatingLayer `yaml:"layers"`
	Lambda       float64        `yaml:"lambda"`
	ThetaDeg     float64        `yaml:"theta_deg"`
}

type TMMOutput struct {
	Input TMMInput `yaml:"input"`
	Rs    float64  `yaml:"rs"`
	Ts    float64  `yaml:"ts"`
	Rp    float64  `yaml:"rp"`
	Tp    float64  `yaml:"tp"`
}
