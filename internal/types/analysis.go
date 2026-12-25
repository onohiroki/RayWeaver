package types

// AnalysisResult is the canonical, numeric result of one `analysis` run. The
// command appends it to the pipeline document; graphs and reports are expected
// to consume this section rather than recomputing the optical quantity.
type AnalysisResult struct {
	ID                  string  `yaml:"id"`
	Kind                string  `yaml:"kind"`
	Config              string  `yaml:"config,omitempty"`
	ReferenceWavelength float64 `yaml:"reference_wavelength,omitempty"`
	// SystemFingerprint identifies the selected config, surfaces, fields and
	// wavelengths that produced this result. A graph refuses to draw a result
	// whose fingerprint no longer matches the document.
	SystemFingerprint    string                        `yaml:"system_fingerprint,omitempty"`
	Distortion           *DistortionAnalysis           `yaml:"distortion,omitempty"`
	Color                *ColorAnalysis                `yaml:"color,omitempty"`
	FieldCurvature       *FieldCurvatureAnalysis       `yaml:"field_curvature,omitempty"`
	RelativeIllumination *RelativeIlluminationAnalysis `yaml:"relative_illumination,omitempty"`
	EncircledEnergy      *EncircledEnergyAnalysis      `yaml:"encircled_energy,omitempty"`
	Seidel               *SeidelAnalysis               `yaml:"seidel,omitempty"`
	// Spot and ChiefRays are the canonical spot/ray-fan analyses. They mirror
	// the legacy spot_result / chief_rays payloads while living in the shared
	// result store so graphs and sheets can select them by id.
	Spot      *SpotResult      `yaml:"spot,omitempty"`
	ChiefRays []ChiefRayResult `yaml:"chief_rays,omitempty"`
	// Wavefront is the canonical OPD/wavefront result; its field entries name
	// the optional map artefacts, so graphs never need a separate file flag.
	Wavefront *WavefrontResult `yaml:"wavefront,omitempty"`
	// PSFResults is the canonical PSF/MTF summary list; each row names its
	// optional grid artefact.
	PSFResults      []PSFResult              `yaml:"psf_results,omitempty"`
	Footprint       *FootprintAnalysis       `yaml:"footprint,omitempty"`
	PupilAberration *PupilAberrationAnalysis `yaml:"pupil_aberration,omitempty"`
	AngleVsHeight   *AngleVsHeightAnalysis   `yaml:"angle_vs_height,omitempty"`
}

type FootprintAnalysis struct {
	SurfaceID        int              `yaml:"surface_id"`
	ApertureRadiusMM float64          `yaml:"aperture_radius_mm,omitempty"`
	MaxRadiusMM      float64          `yaml:"max_radius_mm"`
	Fields           []FootprintField `yaml:"fields"`
}

type FootprintField struct {
	FieldAngle float64          `yaml:"field_angle"`
	Wavelength float64          `yaml:"wavelength"`
	Points     []FootprintPoint `yaml:"points"`
}

type FootprintPoint struct {
	X         float64 `yaml:"x"`
	Y         float64 `yaml:"y"`
	Intensity float64 `yaml:"intensity,omitempty"`
	Clipped   bool    `yaml:"clipped,omitempty"`
}

type PupilAberrationAnalysis struct {
	StopSurfaceID int                    `yaml:"stop_surface_id"`
	StopRadiusMM  float64                `yaml:"stop_radius_mm"`
	Fields        []PupilAberrationField `yaml:"fields"`
}

type PupilAberrationField struct {
	FieldAngle float64                `yaml:"field_angle"`
	Wavelength float64                `yaml:"wavelength"`
	X          []PupilAberrationPoint `yaml:"x"`
	Y          []PupilAberrationPoint `yaml:"y"`
}

type PupilAberrationPoint struct {
	PupilCoordinate   float64 `yaml:"pupil_coordinate"`
	AberrationPercent float64 `yaml:"aberration_percent"`
}

type AngleVsHeightAnalysis struct {
	SurfaceID        int                  `yaml:"surface_id"`
	Mode             string               `yaml:"mode"`
	Axis             string               `yaml:"axis"`
	Diffractive      bool                 `yaml:"diffractive,omitempty"`
	DiffractionOrder int                  `yaml:"diffraction_order,omitempty"`
	Points           []AngleVsHeightPoint `yaml:"points"`
}

type AngleVsHeightPoint struct {
	FieldAngle       float64 `yaml:"field_angle"`
	Wavelength       float64 `yaml:"wavelength"`
	PupilX           float64 `yaml:"pupil_x,omitempty"`
	PupilY           float64 `yaml:"pupil_y,omitempty"`
	HeightMM         float64 `yaml:"height_mm"`
	IncidentAngleDeg float64 `yaml:"incident_angle_deg"`
	OutgoingAngleDeg float64 `yaml:"outgoing_angle_deg,omitempty"`
}

type DistortionAnalysis struct {
	Projection    string                `yaml:"projection"`
	Aspect        string                `yaml:"aspect,omitempty"`
	Fields        []DistortionSample    `yaml:"fields"`
	MaxPercent    float64               `yaml:"max_percent"`
	MaxFieldAngle float64               `yaml:"max_field_angle,omitempty"`
	TV            *TVDistortion         `yaml:"tv,omitempty"`
	Grid          []DistortionGridPoint `yaml:"grid,omitempty"`
}

// DistortionGridPoint is one point of the rectangular distortion grid, in the
// image surface's local millimetres. Ideal is the distortion-free projection;
// Real is the traced chief-ray landing point for the same field direction.
type DistortionGridPoint struct {
	IdealX float64 `yaml:"ideal_x"`
	IdealY float64 `yaml:"ideal_y"`
	RealX  float64 `yaml:"real_x"`
	RealY  float64 `yaml:"real_y"`
}

type DistortionSample struct {
	FieldAngle        float64 `yaml:"field_angle"`
	Wavelength        float64 `yaml:"wavelength"`
	ImageHeight       float64 `yaml:"image_height"`
	IdealHeight       float64 `yaml:"ideal_height"`
	DistortionPercent float64 `yaml:"distortion_percent"`
}

type TVDistortion struct {
	Aspect      string  `yaml:"aspect"`
	FieldAngle  float64 `yaml:"field_angle"`
	SMIA        float64 `yaml:"smia_tv_percent"`
	Traditional float64 `yaml:"traditional_tv_percent"`
	Definition  string  `yaml:"definition"`
}

type ColorAnalysis struct {
	Reference         float64              `yaml:"reference"`
	Axial             []AxialColorSample   `yaml:"axial"`
	Lateral           []LateralColorSample `yaml:"lateral"`
	MaxAxialShiftMM   float64              `yaml:"max_axial_shift_mm,omitempty"`
	MaxLateralShiftMM float64              `yaml:"max_lateral_shift_mm,omitempty"`
}

type AxialColorSample struct {
	Wavelength float64 `yaml:"wavelength"`
	FocusMM    float64 `yaml:"focus_mm"`
	ShiftMM    float64 `yaml:"shift_mm"`
}

type LateralColorSample struct {
	FieldAngle  float64 `yaml:"field_angle"`
	Wavelength  float64 `yaml:"wavelength"`
	ImageHeight float64 `yaml:"image_height"`
	ShiftMM     float64 `yaml:"shift_mm"`
}

type FieldCurvatureAnalysis struct {
	Fields []FieldCurvatureSample `yaml:"fields"`
}

type FieldCurvatureSample struct {
	FieldAngle      float64 `yaml:"field_angle"`
	ImageHeight     float64 `yaml:"image_height,omitempty"`
	Wavelength      float64 `yaml:"wavelength"`
	TangentialFocus float64 `yaml:"tangential_focus_mm"`
	SagittalFocus   float64 `yaml:"sagittal_focus_mm"`
	Astigmatism     float64 `yaml:"astigmatism_mm"`
	BestFocus       float64 `yaml:"best_focus_mm"`
	BestRMSRadius   float64 `yaml:"best_rms_radius_mm"`
	Available       bool    `yaml:"available"`
}

type RelativeIlluminationAnalysis struct {
	Wavelengths []RelativeIlluminationSeries `yaml:"wavelengths"`
}

type RelativeIlluminationSeries struct {
	Wavelength    float64                      `yaml:"wavelength"`
	Normalization string                       `yaml:"normalization"`
	Fields        []RelativeIlluminationSample `yaml:"fields"`
}

type RelativeIlluminationSample struct {
	FieldAngle          float64 `yaml:"field_angle"`
	Irradiance          float64 `yaml:"irradiance"`
	Relative            float64 `yaml:"relative_illumination"`
	RelativeToAxis      float64 `yaml:"relative_to_axis"`
	Reliable            bool    `yaml:"reliable"`
	TransmittedFraction float64 `yaml:"transmitted_fraction"`
	MeanTransmission    float64 `yaml:"mean_transmission"`
}

type EncircledEnergyAnalysis struct {
	Reference string                  `yaml:"reference,omitempty"`
	Fields    []EncircledEnergySample `yaml:"fields"`
}

type EncircledEnergySample struct {
	FieldIndex       int     `yaml:"field_index"`
	FieldAngle       float64 `yaml:"field_angle"`
	Wavelength       float64 `yaml:"wavelength"`
	CentroidX        float64 `yaml:"centroid_x"`
	CentroidY        float64 `yaml:"centroid_y"`
	ReferenceX       float64 `yaml:"reference_x"`
	ReferenceY       float64 `yaml:"reference_y"`
	EE50             float64 `yaml:"ee50_mm"`
	EE80             float64 `yaml:"ee80_mm"`
	EE90             float64 `yaml:"ee90_mm"`
	EE95             float64 `yaml:"ee95_mm"`
	TotalEnergy      float64 `yaml:"total_energy"`
	CapturedFraction float64 `yaml:"captured_fraction"`
	Available        bool    `yaml:"available"`
}

type SeidelAnalysis struct {
	FieldAngle float64             `yaml:"field_angle"`
	Wavelength float64             `yaml:"wavelength"`
	Surfaces   []SeidelSurfaceTerm `yaml:"surfaces"`
	Sum        SeidelTerm          `yaml:"sum"`
}

type SeidelSurfaceTerm struct {
	SurfaceID   int     `yaml:"surface_id"`
	Spherical   float64 `yaml:"spherical"`
	Coma        float64 `yaml:"coma"`
	Astigmatism float64 `yaml:"astigmatism"`
	Petzval     float64 `yaml:"petzval"`
	Distortion  float64 `yaml:"distortion"`
}

type SeidelTerm struct {
	Spherical   float64 `yaml:"spherical"`
	Coma        float64 `yaml:"coma"`
	Astigmatism float64 `yaml:"astigmatism"`
	Petzval     float64 `yaml:"petzval"`
	Distortion  float64 `yaml:"distortion"`
}
