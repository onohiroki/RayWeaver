package types

// GlassConfig configures `rayweave glass rank` and `sweep`. It owns the
// candidate list that rank writes and sweep reads.
type GlassConfig struct {
	// Manufacturer filters the catalog to these names (empty = all).
	Manufacturer []string `yaml:"manufacturer,omitempty"`
	// Count is the number of candidates to keep per slot.
	Count int `yaml:"count,omitempty"`
	// IncludeModel keeps the slot's model glass as a candidate.
	IncludeModel *bool `yaml:"include_model,omitempty"`
	// Metric selects the distance: "ndvd" (default) or "sensitivity".
	Metric string `yaml:"metric,omitempty"`
	// Wavelengths overrides the design wavelengths (mm). Empty = the
	// reference config's design wavelengths, max 5.
	Wavelengths []WavelengthSample `yaml:"wavelengths,omitempty"`
	// Candidates is the editable ranked list per glass slot.
	Candidates []GlassSlot `yaml:"candidates,omitempty"`
	// Sweep configures the glass combination campaign.
	Sweep *GlassSweepConfig `yaml:"sweep,omitempty"`
}

// GlassSweepConfig configures `rayweave glass sweep`.
type GlassSweepConfig struct {
	Chunks     int     `yaml:"chunks,omitempty"`
	Hours      float64 `yaml:"hours,omitempty"`
	Out        string  `yaml:"out,omitempty"`
	Save       string  `yaml:"save,omitempty"`
	Resume     *bool   `yaml:"resume,omitempty"`
	ChunkStart int     `yaml:"chunk_start,omitempty"`
	// Draws is the number of combinations evaluated per chunk (0 = all).
	Draws int `yaml:"draws,omitempty"`
	// Keep is the number of combinations kept from the campaign.
	Keep int `yaml:"keep,omitempty"`
	// Workers is the evaluation worker count (0 = GOMAXPROCS).
	Workers int `yaml:"workers,omitempty"`
	// AdjustEFL restores the design's paraxial EFL after the glass swap by
	// moving the declared curvature/thickness variables (default true).
	AdjustEFL *bool `yaml:"adjust_efl,omitempty"`
	// Refocus puts the image plane on the paraxial focus after the repair
	// (default false: the design image plane is part of the design, and the
	// paraxial focus ignores spherical aberration).
	Refocus *bool `yaml:"refocus,omitempty"`
	// Prefilter keeps only the N best combinations of a chunk by the paraxial
	// chromatic metric before the real-ray spot (0 = off).
	Prefilter int `yaml:"prefilter,omitempty"`
	// FreezeFields resolves image-height field angles once at the base design
	// and uses them for every combination (default false: each combination
	// re-solves its own field angle).
	FreezeFields *bool `yaml:"freeze_fields,omitempty"`
	// FieldScale scales the declared image heights before the frozen angle is
	// solved (default 1.0; 0.9 evaluates 90% of the declared field).
	FieldScale float64 `yaml:"field_scale,omitempty"`
	// FanRays replaces the 32-ray polar spot grid with a meridional fan of
	// this many rays (odd N >= 3; 0 = grid, the default). The fan lies in the
	// field azimuth's pupil plane (YZ for the default Y field direction) and
	// requires FreezeFields.
	FanRays int `yaml:"fan_rays,omitempty"`
	// GridRings and GridSpokes replace the legacy 32-ray polar grid (5×5
	// mid-ring samples) with an explicit rings×spokes mid-ring polar grid.
	// Both must be set together and require FreezeFields.
	GridRings  int `yaml:"grid_rings,omitempty"`
	GridSpokes int `yaml:"grid_spokes,omitempty"`
}

// GlassSlot is one replaceable glass element (one nd/vd variable pair).
type GlassSlot struct {
	// Slot names the slot (e.g. s3).
	Slot string `yaml:"slot"`
	// Surface is the representative surface ID.
	Surface int `yaml:"surface"`
	// Config is the config the representative surface belongs to.
	Config string `yaml:"config,omitempty"`
	// Model is the model glass the rank measured the candidates from.
	Model GlassValue `yaml:"model,omitempty"`
	// Glasses is the editable candidate list (catalog keys or inline nd:vd).
	Glasses []string `yaml:"glasses,omitempty"`
	// Bindings locates the slot in every config it occupies: a shared nd/vd
	// variable can bind different surface IDs in different positions, and the
	// sweep must replace exactly those.
	Bindings []GlassBinding `yaml:"bindings,omitempty"`
	// Diagnostics carries per-slot paraxial sensitivity numbers.
	Diagnostics GlassDiagnostics `yaml:"diagnostics,omitempty"`
}

// GlassBinding is one (config, surface) a slot's glass occupies.
type GlassBinding struct {
	Config  string `yaml:"config"`
	Surface int    `yaml:"surface"`
}

// GlassValue is a glass point in (nd, vd) space.
type GlassValue struct {
	ND float64 `yaml:"nd"`
	VD float64 `yaml:"vd"`
}

// GlassDiagnostics reports first-order sensitivity of one slot.
type GlassDiagnostics struct {
	Power      float64 `yaml:"power,omitempty"`
	Nu         float64 `yaml:"nu,omitempty"`
	HMarginal  float64 `yaml:"h_marginal,omitempty"`
	HChief     float64 `yaml:"h_chief,omitempty"`
	AxialColor float64 `yaml:"axial_color,omitempty"`
	Lateral    float64 `yaml:"lateral_color,omitempty"`
}

// GlassSweepResult is the `glass_sweep_result` section.
type GlassSweepResult struct {
	Sampled      int    `yaml:"sampled"`
	Prefiltered  int    `yaml:"prefiltered,omitempty"`
	Evaluated    int    `yaml:"evaluated"`
	Feasible     int    `yaml:"feasible"`
	Kept         int    `yaml:"kept"`
	BestIndex    int    `yaml:"best_index"`
	Combinations int    `yaml:"combinations"`
	Chunks       int    `yaml:"chunks,omitempty"`
	Skipped      int    `yaml:"skipped,omitempty"`
	OutDir       string `yaml:"out_dir,omitempty"`
	// Phase timings and device counters for the benchmark and for comparing a
	// CPU campaign with a GPU one.
	PrepareSeconds float64 `yaml:"prepare_seconds,omitempty"`
	ScoreSeconds   float64 `yaml:"score_seconds,omitempty"`
	ConfirmSeconds float64 `yaml:"confirm_seconds,omitempty"`
	GPUSystems     int     `yaml:"gpu_systems,omitempty"`
	CPUFallbacks   int     `yaml:"cpu_fallbacks,omitempty"`
	// AdjustEFL and Refocus record the evaluation policy the sweep used, so
	// `glass select` can rebuild a selected lens with the same geometry.
	AdjustEFL *bool `yaml:"adjust_efl,omitempty"`
	Refocus   *bool `yaml:"refocus,omitempty"`
	// FanRays records the spot sampler: 0 = polar grid, N = N-ray fan.
	FanRays int `yaml:"fan_rays,omitempty"`
	// GridRings/GridSpokes record an explicit mid-ring polar grid override
	// (both 0 = the legacy 32-ray polar grid).
	GridRings   int                `yaml:"grid_rings,omitempty"`
	GridSpokes  int                `yaml:"grid_spokes,omitempty"`
	Wavelengths []WavelengthSample `yaml:"wavelengths,omitempty"`
	Candidates  []GlassCandidate   `yaml:"candidates,omitempty"`
}

// GlassRankResult is the optional `glass_rank_result` section
// `glass rank --merit-cost` writes: the optical-merit cost of snapping the
// current nd/vd glasses to their nearest catalog glasses.
type GlassRankResult struct {
	MeritCost *SnapResult `yaml:"merit_cost,omitempty"`
}

// GlassAssignResult is the `glass_assign_result` section
// `glass assign` writes: the explicit slot->catalog-glass assignments
// applied to the lens and the slots left as model glass.
type GlassAssignResult struct {
	Applied    []GlassAssignment `yaml:"applied"`
	ModelSlots []string          `yaml:"model_slots,omitempty"`
}

// GlassAssignment is one slot replaced by a chosen catalog glass.
type GlassAssignment struct {
	Slot     string         `yaml:"slot"`
	Surface  int            `yaml:"surface"`
	Config   string         `yaml:"config,omitempty"`
	Bindings []GlassBinding `yaml:"bindings,omitempty"`
	Glass    string         `yaml:"glass"`
}

// GlassSelectionResult is the `glass_selection_result` section
// `glass select` writes: the chosen combinations and the lens files. The
// primary entry is the combination applied to the stdout document.
type GlassSelectionResult struct {
	PrimaryIndex int             `yaml:"primary_index"`
	Selected     []GlassSelected `yaml:"selected"`
}

// GlassSelected is one chosen combination.
type GlassSelected struct {
	Rank    int               `yaml:"rank"`
	Index   int               `yaml:"index"`
	Score   float64           `yaml:"score,omitempty"`
	Primary bool              `yaml:"primary,omitempty"`
	Glasses map[string]string `yaml:"glasses,omitempty"`
	File    string            `yaml:"file,omitempty"`
}

// GlassCandidate is one evaluated glass combination.
type GlassCandidate struct {
	Index      int               `yaml:"index"`
	Score      float64           `yaml:"score"`
	Glasses    map[string]string `yaml:"glasses,omitempty"`
	MaxSpotRMS float64           `yaml:"max_spot_rms,omitempty"`
	// FocalLength is the reference config's EFL after the repair; EFLBefore is the
	// shifted value the glass swap produced, so the absorbed shift is visible.
	FocalLength  float64 `yaml:"focal_length,omitempty"`
	EFLBefore    float64 `yaml:"efl_before,omitempty"`
	EFLError     float64 `yaml:"efl_error,omitempty"`
	LayoutChange float64 `yaml:"layout_change,omitempty"`
	AxialColor   float64 `yaml:"axial_color,omitempty"`
	LateralColor float64 `yaml:"lateral_color,omitempty"`
	ColorMetric  float64 `yaml:"color_metric,omitempty"`
	File         string  `yaml:"file,omitempty"`
}
