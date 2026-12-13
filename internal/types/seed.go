package types

// SeedConfig configures `rayweave seed`, the Sobol + element-power clustering
// initial-solution search (the optimization.seed YAML section). Every field is
// optional; CLI flags override the YAML value and the effective value is
// written back into this section.
//
// The groups mirror the task: how the box is drawn (Draws, Sampler, Box,
// Score), how a draw is made usable (Repair), what it must satisfy (Gates),
// how the search narrows (Cascade) and groups (Cluster), and where the output
// goes. There is no staged-evaluation selector: config 0 is the drawn config
// and every other active config is a cam target, always (see
// docs/seed-redesign.md).
type SeedConfig struct {
	// Draws is the number of variable vectors to draw per stage.
	Draws int `yaml:"draws,omitempty"`
	// Keep is the number of diverse seeds to keep.
	Keep int `yaml:"keep,omitempty"`
	// Sampler selects the sequence: "sobol" (default), "uniform" or "lhs".
	Sampler string `yaml:"sampler,omitempty"`
	// Box is the sampling box: "bounds" (default) or "jitter".
	Box string `yaml:"box,omitempty"`
	// Jitter is the half-width as a fraction of the variable range when Box is
	// "jitter" (default 0.3).
	Jitter float64 `yaml:"jitter,omitempty"`
	// Scramble selects the Sobol digital shift. It is not a random-number
	// seed: the same value reproduces the same points, and 0 leaves the
	// sequence unscrambled (the first point is the box corner).
	Scramble *int64 `yaml:"scramble,omitempty"`
	// Score ranks the feasible candidates on a real-ray spot.
	Score *SeedScoreConfig `yaml:"score,omitempty"`
	// Repair turns a draw into a usable first-order layout.
	Repair *SeedRepairConfig `yaml:"repair,omitempty"`
	// Gates are the conditions a candidate must meet.
	Gates *SeedGatesConfig `yaml:"gates,omitempty"`
	// Cascade turns the search into a sequence of draws: each stage keeps the
	// closest samples by gate violation and resamples around them, so a wide
	// box that is empty under the full gates can still find the pocket where
	// they are met. Nil is a single global draw.
	Cascade *SeedCascadeConfig `yaml:"cascade,omitempty"`
	// Cluster configures the family detection.
	Cluster *SeedClusterConfig `yaml:"cluster,omitempty"`
	// Confirm is "keep" (default) or "drop": what to do when the CPU
	// confirmation misses a gate on a device-scored candidate.
	Confirm string `yaml:"confirm,omitempty"`
	// Device selects where a sample is evaluated.
	Device *SeedDeviceConfig `yaml:"device,omitempty"`
	// Workers is the evaluation worker count (0 = GOMAXPROCS).
	Workers int `yaml:"workers,omitempty"`
	// Sweep configures `seed sweep` (ignored by `seed run`).
	Sweep *SeedSweepConfig `yaml:"sweep,omitempty"`
	// Select configures `seed select`.
	Select *SeedSelectConfig `yaml:"select,omitempty"`
	// Glass configures `seed glass rank` and `seed glass sweep`.
	Glass *SeedGlassConfig `yaml:"glass,omitempty"`
	// Output names the files a run writes.
	Output *SeedOutputConfig `yaml:"output,omitempty"`
}

// SeedScoreConfig selects the spot score of a feasible candidate.
type SeedScoreConfig struct {
	// Mode is "grid" (default: trace the pupil grid) or "fan" (the chief ray
	// plus the upper/lower marginal ray per field, scaled by
	// fields[].pupil_fraction).
	Mode string `yaml:"mode,omitempty"`
	// GridRays is the pupil-grid ray count for the score in grid mode (default 16).
	GridRays int `yaml:"grid_rays,omitempty"`
	// GridOuter is "interior" (default: the outermost polar ring sits inside the
	// pupil, (i+1)/(rings+1)) or "rim" (on the rim, the device kernel's layout).
	GridOuter string `yaml:"grid_outer,omitempty"`
	// Vignetting is "drop" (default: grid points outside a field's vignetting
	// ellipse are skipped) or "remap" (the grid is mapped onto the ellipse, the
	// device kernel's behaviour).
	Vignetting string `yaml:"vignetting,omitempty"`
	// FieldAim is "solve" (default: an image-height field's angle is solved) or
	// "rescale" (the chief direction is rescaled to the declared height, the
	// device kernel's aim).
	FieldAim string `yaml:"field_aim,omitempty"`
}

// SeedRepairConfig is what happens to a draw before it is gated.
type SeedRepairConfig struct {
	// CloseCurvature is the surface ID whose curvature is solved from the drawn
	// config's paraxial EFL, so every sample reaches its target focal length
	// instead of being rejected for a random one. 0 selects the last surface
	// that carries an active curvature variable.
	CloseCurvature int `yaml:"close_curvature,omitempty"`
	// Stop materializes a virtual entrance pupil as a real plane stop (nil =
	// on when the drawn config declares one).
	Stop *SeedStopConfig `yaml:"stop,omitempty"`
	// Paraxial solves a single-config lens's first-order targets after the
	// draw: a group curvature solve for the EFL and one airspace for the back
	// focal distance. It is the prime-lens counterpart of the cam.
	Paraxial *SeedParaxialRepairConfig `yaml:"paraxial,omitempty"`
	// Thickness grows active element thickness variables until every edge meets
	// the gate's floor. It needs the thickness variables of the element front
	// surfaces.
	Thickness bool `yaml:"thickness,omitempty"`
}

// SeedStopConfig configures the virtual-pupil to plane-stop conversion that the
// save path performs (the same solver as `rayweave stop`).
type SeedStopConfig struct {
	// Materialize converts the drawn config's virtual entrance pupil into a
	// real plane stop (default true). The stop is one physical plane, so every
	// position delivers the drawn position's entrance-pupil diameter.
	Materialize *bool `yaml:"materialize,omitempty"`
	// Anchor places the stop in the other positions: "rear" (default) keeps
	// its distance to the surface behind it, "front" the distance to the one
	// in front (the anchoring `rayweave stop` uses).
	Anchor string `yaml:"anchor,omitempty"`
	// Surface is the surface whose following airspace hosts the stop (0 =
	// search every gap). Naming it makes the conversion cheap and the stop
	// position deterministic, which a per-sample conversion needs.
	Surface int `yaml:"surface,omitempty"`
	// Place is "pupil" (default: solve the plane whose paraxial image is the
	// virtual pupil) or "gap" (put the iris at Fraction of the host gap, and
	// take the entrance pupil that plane delivers, which may lie inside the
	// lens). "gap" is the design form: the barrel decides where the iris sits.
	Place string `yaml:"place,omitempty"`
	// Fraction is the stop plane's position within the host gap for Place
	// "gap" (default 0.5, the middle).
	Fraction float64 `yaml:"fraction,omitempty"`
}

// SeedGatesConfig is the set of conditions a sample must meet.
type SeedGatesConfig struct {
	// EFL is the relative focal-length error a candidate may have.
	EFL *SeedEFLGate `yaml:"efl,omitempty"`
	// EPD is the relative entrance-pupil-diameter error, and the margin that
	// opens the repaired stop.
	EPD *SeedEPDGate `yaml:"epd,omitempty"`
	// Track rejects a candidate above this total track (0 = no gate).
	Track *SeedMaxGate `yaml:"track,omitempty"`
	// Gap bounds the internal airspaces (0 max = no ceiling; the back focal
	// distance is exempt from the ceiling).
	Gap *SeedRangeGate `yaml:"gap,omitempty"`
	// Edge is the geometric glass-edge floor.
	Edge *SeedMinGate `yaml:"edge,omitempty"`
	// Vignetting is the threshold the saved lens's prescribed-pupil survival is
	// reported against (0 = report every seed). It is not a gate: the seed warns
	// and saves a start whose written diameters vignette, because the aperture is
	// design freedom for the next stage. The mid-pipeline evaluation does not
	// clip on apertures at all (the device kernel has none), so the save is the
	// only place the number is measured.
	Vignetting *SeedMinGate `yaml:"vignetting,omitempty"`
	// Margin is how far outside a limit a measurement must sit before a gate
	// rejects, as a fraction of the limit (0 = the exact boundary, the CPU path's
	// default). The device screen uses 0.1; setting it makes the CPU judge the
	// same way.
	Margin float64 `yaml:"margin,omitempty"`
	// Rim is the smallest element-to-element clearance at the shared
	// clear-aperture rim, measured at save time on the sized diameters (0 = no
	// gate). It is the same number `zoom` reports as min_rim_gap: the glass edge
	// is inside one element, the rim is the air between two.
	Rim *SeedMinGate `yaml:"rim,omitempty"`
	// BackFocus gates the drawn config's paraxial back focal distance.
	BackFocus *SeedBackFocusConfig `yaml:"back_focus,omitempty"`
	// BackFocusByConfig gates another config's back focal distance to a range
	// in mm. A zoom whose image plane is free (cam.hold_image_plane: false)
	// solves only the EFL, so without a range a position can "focus" inside
	// its last element and still pass; this is the gate that keeps every
	// position a real camera layout.
	BackFocusByConfig map[string]SeedBackFocusRange `yaml:"back_focus_by_config,omitempty"`
	// RayConfigs restricts the real-ray gate (field imaging and throughput) to
	// the named configs; the others are gated on their first order only. Empty
	// gates every config.
	RayConfigs []string `yaml:"ray_configs,omitempty"`
}

// SeedEFLGate is the relative EFL gate, with per-config overrides so a zoom can
// hold the end that sets its field angle strict and let the other end miss.
type SeedEFLGate struct {
	Tolerance float64            `yaml:"tolerance,omitempty"`
	ByConfig  map[string]float64 `yaml:"by_config,omitempty"`
}

// SeedEPDGate is the relative entrance-pupil-diameter gate and the stop margin
// (>1 opens the repaired stop at the cost of a slower f/#).
type SeedEPDGate struct {
	Tolerance  float64 `yaml:"tolerance,omitempty"`
	StopMargin float64 `yaml:"stop_margin,omitempty"`
}

// SeedMinGate is a lower bound.
type SeedMinGate struct {
	Min float64 `yaml:"min,omitempty"`
}

// SeedMaxGate is an upper bound (0 means no gate).
type SeedMaxGate struct {
	Max float64 `yaml:"max,omitempty"`
}

// SeedRangeGate is a lower and an upper bound (0 max means no ceiling).
type SeedRangeGate struct {
	Min float64 `yaml:"min,omitempty"`
	Max float64 `yaml:"max,omitempty"`
}

// SeedCascadeConfig configures the staged search of `rayweave seed`.
type SeedCascadeConfig struct {
	// Stages is the number of draws (default 2). The first is the global box.
	Stages int `yaml:"stages,omitempty"`
	// Keep is how many near-misses each stage resamples around (default 200).
	Keep int `yaml:"keep,omitempty"`
	// Shrink multiplies the box half-width per stage (default 0.5).
	Shrink float64 `yaml:"shrink,omitempty"`
	// Polish turns on the local gate descent around the kept points.
	Polish *SeedPolishConfig `yaml:"polish,omitempty"`
}

// SeedPolishConfig is the local gate descent of the cascade.
type SeedPolishConfig struct {
	// Top is how many kept points are polished (0 disables it).
	Top int `yaml:"top,omitempty"`
	// Iters is the number of descent rounds (default 8).
	Iters int `yaml:"iters,omitempty"`
	// Step is the trial step as a fraction of each variable's range (default
	// 0.03).
	Step float64 `yaml:"step,omitempty"`
}

// SeedParaxialRepairConfig solves a single-config lens's first-order targets
// after the draw, so a prime lens is not rejected by random EFL/BFD misses.
// It adjusts one curvature variable to hit the EFL target and sets the
// gap_surface airspace thickness to the paraxial back focal distance so the
// paraxial focus coincides with the image plane. Samples whose paraxial focus
// would form in front of the image plane, or cannot be placed on the image
// plane within the gap bounds, are rejected.
type SeedParaxialRepairConfig struct {
	// Enabled turns the repair on.
	Enabled bool `yaml:"enabled,omitempty"`
	// GapSurface is the image-plane airspace whose thickness is set to the
	// paraxial back focal distance. Its curvature variable, when present, is
	// adjusted for the EFL target; otherwise the last active curvature
	// variable is used. Required.
	GapSurface int `yaml:"gap_surface,omitempty"`
	// Iterations is the secant/Newton budget (default 3).
	Iterations int `yaml:"iterations,omitempty"`
}

// SeedBackFocusConfig gates the paraxial back focal distance.
type SeedBackFocusConfig struct {
	// Target is the back focal distance in mm (last surface to the paraxial
	// focus, i.e. paraxial.SecondPrincipalFocus).
	Target float64 `yaml:"target"`
	// Tolerance is the relative error a sample may have (default 0.05).
	// It is ignored when Kind is "min".
	Tolerance float64 `yaml:"tolerance,omitempty"`
	// Kind is "target" (default: |BFL-Target| <= Tolerance*Target) or "min"
	// (BFL >= Target, the mirrorless flange clearance).
	Kind string `yaml:"kind,omitempty"`
}

// SeedBackFocusRange is one config's paraxial back-focal-distance window (mm).
type SeedBackFocusRange struct {
	Min float64 `yaml:"min"`
	Max float64 `yaml:"max"`
}

// SeedClusterConfig configures HDBSCAN over the drawn config's descriptor.
type SeedClusterConfig struct {
	// Enabled turns clustering on (default true). With clustering off the
	// candidates are ranked by score only.
	Enabled *bool `yaml:"enabled,omitempty"`
	// MinSize is the smallest group that counts as a family (default:
	// max(5, 2% of the feasible set)).
	MinSize int `yaml:"min_size,omitempty"`
	// MinSamples is the neighbourhood size for the core distance (default:
	// MinSize).
	MinSamples int `yaml:"min_samples,omitempty"`
	// Epsilon follows HDBSCAN's cluster_selection_epsilon: a family whose
	// separation from its parent level is below epsilon is merged upward
	// (0 = no merge).
	Epsilon float64 `yaml:"epsilon,omitempty"`
	// AllowSingle returns one family when the feasible set is a single dense
	// group (default true).
	AllowSingle *bool `yaml:"allow_single,omitempty"`
	// Whitening normalises every power dimension by its spread across the
	// feasible set (default true).
	Whitening *bool `yaml:"whitening,omitempty"`
	// Fingerprint selects the clustering vector: "" is the config's normalized
	// element powers; "wide_powers+gaps" appends the drawn config's internal
	// air gaps. A zoom shares its curvatures between positions, so the element
	// powers alone cannot separate one zoom from another — the airspaces the
	// cam solves can.
	Fingerprint string `yaml:"fingerprint,omitempty"`
	// MaxPoints caps the feasible set that is clustered and stored (the best
	// candidates by score are kept, default 20000).
	MaxPoints int `yaml:"max_points,omitempty"`
}

// SeedDeviceConfig selects where a sample is evaluated.
type SeedDeviceConfig struct {
	// Mode is "auto" (hardware GPU when one exists, else the CPU path),
	// "gpu" (hardware required), "cpu", or "software" (the SPIR-V
	// interpreter, a debug aid).
	Mode string `yaml:"mode,omitempty"`
	// AllowSoftware lets "auto" land on the software backend when no hardware
	// adapter exists. Off by default: the interpreter is slower than the CPU
	// path and is not the reference implementation.
	AllowSoftware bool `yaml:"allow_software,omitempty"`
	// Adapter pins the adapter by index or by a substring of its name or
	// vendor, so a hybrid machine can be told to use the discrete GPU instead
	// of whichever adapter the driver prefers.
	Adapter string `yaml:"adapter,omitempty"`
	// ConfirmBand widens the screen's rejection threshold: a gate miss within
	// the screen's margin plus this band is handed to the CPU instead of being
	// rejected, so a device measurement that is slightly pessimistic cannot throw
	// away a sample the CPU would accept. Zero disables it (reject at the margin,
	// the fastest and least forgiving setting); the default is 0.1.
	ConfirmBand *float64 `yaml:"confirm_band,omitempty"`
	// ScreenRings and ScreenSpokes are the device screen's pupil grid. The
	// default 3x8 (25 rays) is the cheapest filter that still correlates with the
	// CPU's grid; a denser screen rejects more of what the CPU would reject, at
	// more device time and less CPU confirmation. 0 keeps the default.
	ScreenRings  int `yaml:"screen_rings,omitempty"`
	ScreenSpokes int `yaml:"screen_spokes,omitempty"`
	// ConfirmField hands the screen's *field* verdict (a lost outermost chief, an
	// aim that missed the height) to the CPU instead of rejecting on it. It is
	// the honest setting - the kernel's 25-ray grid and rescale aim are
	// approximations - but every deferred sample costs a CPU grid, and the
	// deferred class is a few percent of the draws. nil keeps it on.
	ConfirmField *bool `yaml:"confirm_field,omitempty"`
	// ScreenMargin is how far outside a limit the screen lets a miss through
	// before it rejects, as a fraction (default 1.10, 1.0 = the exact boundary).
	// The margin is the device's speed knob: every miss it lets through costs a
	// CPU grid confirmation, and a boundary sample it rejects costs a seed. The
	// confirmation band catches what a tighter margin would wrongly reject.
	ScreenMargin *float64 `yaml:"screen_margin,omitempty"`
}

// SeedSweepConfig configures `rayweave seed sweep`.
type SeedSweepConfig struct {
	// Chunks is how many chunks the campaign runs (0 = until Hours).
	Chunks int `yaml:"chunks,omitempty"`
	// Hours is the wall-clock budget in hours (0 = no deadline).
	Hours float64 `yaml:"hours,omitempty"`
	// Out is the directory for result-cN.yaml, cN-sM.yaml and campaign.log.
	Out string `yaml:"out,omitempty"`
	// Save is the per-chunk seed prefix template. "%d" is replaced by the
	// global chunk number (default "c%d-s"); the saved seed files append their
	// own index, and a .svg suffix makes them embedded-document SVGs.
	Save string `yaml:"save,omitempty"`
	// Resume skips a chunk whose result file is non-empty (default true).
	Resume *bool `yaml:"resume,omitempty"`
	// ChunkStart is the first global chunk number this run covers (default
	// 1). A later run appends to a campaign by starting at the last completed
	// chunk plus one, and a node of a sharded campaign starts at
	// node_index*chunks + 1; either way the global number fixes the digital
	// shift, so disjoint ranges never sample the same point twice.
	ChunkStart int `yaml:"chunk_start,omitempty"`
}

// SeedSelectConfig configures `rayweave seed select`.
type SeedSelectConfig struct {
	// N is the number of starts to select (default 300).
	N int `yaml:"n,omitempty"`
	// MaxScore drops the seeds above this score before the family
	// round-robin (0 = no cap).
	MaxScore float64 `yaml:"max_score,omitempty"`
	// Confirm is "keep" (default: run chief --all-configs and record the
	// failures) or "drop" (drop them and fill the quota from the next starts).
	Confirm string `yaml:"confirm,omitempty"`
}

// SeedOutputConfig names the files a run writes.
type SeedOutputConfig struct {
	// Save is the prefix of the kept seeds (PREFIX0.yaml, PREFIX1.yaml, ...).
	Save string `yaml:"save,omitempty"`
	// Log is the verbose JSONL progress file.
	Log string `yaml:"log,omitempty"`
	// CPUProfile and MemProfile are pprof outputs covering the sampling loop
	// and the clustering.
	CPUProfile string `yaml:"cpuprofile,omitempty"`
	MemProfile string `yaml:"memprofile,omitempty"`
}

// SeedGlassConfig configures `rayweave seed glass rank` and `sweep`. It owns the
// candidate list that rank writes and sweep reads.
type SeedGlassConfig struct {
	// Manufacturer filters the catalog to these names (empty = all).
	Manufacturer []string `yaml:"manufacturer,omitempty"`
	// Count is the number of candidates to keep per slot.
	Count int `yaml:"count,omitempty"`
	// IncludeModel keeps the slot's model glass as a candidate.
	IncludeModel *bool `yaml:"include_model,omitempty"`
	// Metric selects the distance: "ndvd" (default) or "sensitivity".
	Metric string `yaml:"metric,omitempty"`
	// Wavelengths overrides the design wavelengths (mm). Empty = drawing
	// config design wavelengths, max 5.
	Wavelengths []WavelengthSample `yaml:"wavelengths,omitempty"`
	// Candidates is the editable ranked list per glass slot.
	Candidates []SeedGlassSlot `yaml:"candidates,omitempty"`
	// Sweep configures the glass combination campaign.
	Sweep *SeedGlassSweepConfig `yaml:"sweep,omitempty"`
}

// SeedGlassSweepConfig configures `rayweave seed glass sweep`.
type SeedGlassSweepConfig struct {
	Chunks     int     `yaml:"chunks,omitempty"`
	Hours      float64 `yaml:"hours,omitempty"`
	Out        string  `yaml:"out,omitempty"`
	Save       string  `yaml:"save,omitempty"`
	Resume     *bool   `yaml:"resume,omitempty"`
	ChunkStart int     `yaml:"chunk_start,omitempty"`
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
}

// SeedGlassSlot is one replaceable glass element (one nd/vd variable pair).
type SeedGlassSlot struct {
	// Slot names the slot (e.g. s3).
	Slot string `yaml:"slot"`
	// Surface is the representative surface ID.
	Surface int `yaml:"surface"`
	// Config is the config the representative surface belongs to.
	Config string `yaml:"config,omitempty"`
	// Model is the model glass the rank measured the candidates from.
	Model SeedGlassValue `yaml:"model,omitempty"`
	// Glasses is the editable candidate list (catalog keys or inline nd:vd).
	Glasses []string `yaml:"glasses,omitempty"`
	// Bindings locates the slot in every config it occupies: a shared nd/vd
	// variable can bind different surface IDs in different positions, and the
	// sweep must replace exactly those.
	Bindings []SeedGlassBinding `yaml:"bindings,omitempty"`
	// Diagnostics carries per-slot paraxial sensitivity numbers.
	Diagnostics SeedGlassDiagnostics `yaml:"diagnostics,omitempty"`
}

// SeedGlassBinding is one (config, surface) a slot's glass occupies.
type SeedGlassBinding struct {
	Config  string `yaml:"config"`
	Surface int    `yaml:"surface"`
}

// SeedGlassValue is a glass point in (nd, vd) space.
type SeedGlassValue struct {
	ND float64 `yaml:"nd"`
	VD float64 `yaml:"vd"`
}

// SeedGlassDiagnostics reports first-order sensitivity of one slot.
type SeedGlassDiagnostics struct {
	Power      float64 `yaml:"power,omitempty"`
	Nu         float64 `yaml:"nu,omitempty"`
	HMarginal  float64 `yaml:"h_marginal,omitempty"`
	HChief     float64 `yaml:"h_chief,omitempty"`
	AxialColor float64 `yaml:"axial_color,omitempty"`
	Lateral    float64 `yaml:"lateral_color,omitempty"`
}

// SeedGlassResult is the `seed_glass_result` section.
type SeedGlassResult struct {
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
	// `seed glass select` can rebuild a selected lens with the same geometry.
	AdjustEFL   *bool                `yaml:"adjust_efl,omitempty"`
	Refocus     *bool                `yaml:"refocus,omitempty"`
	Wavelengths []WavelengthSample   `yaml:"wavelengths,omitempty"`
	Candidates  []SeedGlassCandidate `yaml:"candidates,omitempty"`
}

// SeedGlassRankResult is the optional `seed_glass_rank_result` section
// `seed glass rank --merit-cost` writes: the optical-merit cost of snapping the
// current nd/vd glasses to their nearest catalog glasses.
type SeedGlassRankResult struct {
	MeritCost *SnapResult `yaml:"merit_cost,omitempty"`
}

// SeedGlassAssignResult is the `seed_glass_assign_result` section
// `seed glass assign` writes: the explicit slot->catalog-glass assignments
// applied to the lens and the slots left as model glass.
type SeedGlassAssignResult struct {
	Applied    []SeedGlassAssignment `yaml:"applied"`
	ModelSlots []string              `yaml:"model_slots,omitempty"`
}

// SeedGlassAssignment is one slot replaced by a chosen catalog glass.
type SeedGlassAssignment struct {
	Slot     string             `yaml:"slot"`
	Surface  int                `yaml:"surface"`
	Config   string             `yaml:"config,omitempty"`
	Bindings []SeedGlassBinding `yaml:"bindings,omitempty"`
	Glass    string             `yaml:"glass"`
}

// SeedGlassSelectionResult is the `seed_glass_selection_result` section
// `seed glass select` writes: the chosen combinations and the lens files. The
// primary entry is the combination applied to the stdout document.
type SeedGlassSelectionResult struct {
	PrimaryIndex int                 `yaml:"primary_index"`
	Selected     []SeedGlassSelected `yaml:"selected"`
}

// SeedGlassSelected is one chosen combination.
type SeedGlassSelected struct {
	Rank    int               `yaml:"rank"`
	Index   int               `yaml:"index"`
	Score   float64           `yaml:"score,omitempty"`
	Primary bool              `yaml:"primary,omitempty"`
	Glasses map[string]string `yaml:"glasses,omitempty"`
	File    string            `yaml:"file,omitempty"`
}

// SeedGlassCandidate is one evaluated glass combination.
type SeedGlassCandidate struct {
	Index      int               `yaml:"index"`
	Score      float64           `yaml:"score"`
	Glasses    map[string]string `yaml:"glasses,omitempty"`
	MaxSpotRMS float64           `yaml:"max_spot_rms,omitempty"`
	// FocalLength is the drawn config's EFL after the repair; EFLBefore is the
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

// SeedSweepResult summarises a `rayweave seed sweep`: how many chunks ran or
// were skipped by the resume rule, how many samples and feasible candidates
// they produced, and where the per-chunk files are. The effective scramble base
// is recorded so a later extension of the campaign (more chunks) reproduces the
// chunks that already exist.
type SeedSweepResult struct {
	Chunks   int   `yaml:"chunks"`
	Skipped  int   `yaml:"skipped"`
	Samples  int64 `yaml:"samples"`
	Feasible int   `yaml:"feasible"`
	Families int   `yaml:"families"`
	// Selected is how many kept seeds reached the save: the family selection
	// (keep per chunk) minus the ones the saved geometry cannot carry (rim,
	// chief, image height).
	Selected int `yaml:"selected,omitempty"`
	// Usable is how many of those meet the document's own gates on the written
	// lens (edge, prescribed-pupil survival, every field forms); those are the
	// records `seed_candidates` carries.
	Usable int `yaml:"usable,omitempty"`
	// Rejected counts the seeds a stage dropped, keyed by the gate that failed
	// (rim, chief, height, edge, vignetting, field). It is the campaign's
	// answer to "why is this family missing" now that unusable seeds are not
	// recorded.
	Rejected     map[string]int `yaml:"rejected,omitempty"`
	BestScore    float64        `yaml:"best_score,omitempty"`
	ScrambleBase int64          `yaml:"scramble_base"`
	OutDir       string         `yaml:"out_dir,omitempty"`
}

// GPUAdapterInfo is one WebGPU adapter reported by `rayweave seed --gpu-list`.
// It is machine information, not a lens or optimisation setting, so the list
// lives in its own top-level `gpu_adapters` section.
type GPUAdapterInfo struct {
	Index    int    `yaml:"index"`
	Name     string `yaml:"name"`
	Vendor   string `yaml:"vendor,omitempty"`
	Type     string `yaml:"type,omitempty"`
	Backend  string `yaml:"backend,omitempty"`
	Software bool   `yaml:"software"`
}

// SeedResult is the `seed_result` section appended by `rayweave seed`.
type SeedResult struct {
	Sampled   int `yaml:"sampled"`
	Evaluated int `yaml:"evaluated"`
	Feasible  int `yaml:"feasible"`
	// Selected is how many seeds the family selection kept for the save; Kept
	// is how many survived the save filter and were built.
	Selected           int            `yaml:"selected,omitempty"`
	Kept               int            `yaml:"kept"`
	BestIndex          int            `yaml:"best_index"`
	FirstFeasibleIndex int            `yaml:"first_feasible_index"`
	CandidateCount     int            `yaml:"candidate_count"`
	Funnel             SeedFunnel     `yaml:"funnel"`
	Rejected           map[string]int `yaml:"rejected,omitempty"`
	// SaveRejected counts the kept seeds the save dropped, keyed by the gate
	// that failed (rim, chief, height, beam). A dropped seed is not built, so
	// its reason only survives in this tally.
	SaveRejected map[string]int  `yaml:"save_rejected,omitempty"`
	Params       SeedParams      `yaml:"params"`
	Clusters     []SeedCluster   `yaml:"clusters,omitempty"`
	Noise        int             `yaml:"noise"`
	Candidates   []SeedCandidate `yaml:"candidates"`
}

// SeedFunnel counts how many samples reached each gate stage.
type SeedFunnel struct {
	Geometry int `yaml:"geometry"`
	Paraxial int `yaml:"paraxial"`
	// Rays counts the samples that passed the real-ray stage. It used to be
	// called throughput, when a minimum survival fraction was a gate; the seed
	// no longer rejects a sample for a small aperture, so the stage is the ray
	// trace itself.
	Rays     int `yaml:"rays"`
	Feasible int `yaml:"feasible"`
	// FirstPass counts the samples that passed a staged first pass (0 when no
	// pass is declared). Only these are handed to the remaining configs.
	FirstPass int `yaml:"first_pass,omitempty"`
}

// SeedParams records the effective settings of a run, in the vocabulary of the
// input schema, so a reader can compare the document with what was used.
type SeedParams struct {
	Sampler            string  `yaml:"sampler"`
	Box                string  `yaml:"box"`
	Draws              int     `yaml:"draws"`
	Keep               int     `yaml:"keep"`
	Scramble           int64   `yaml:"scramble"`
	ScoreMode          string  `yaml:"score_mode"`
	GridRays           int     `yaml:"grid_rays"`
	BackFocusTarget    float64 `yaml:"back_focus_target,omitempty"`
	BackFocusTolerance float64 `yaml:"back_focus_tolerance,omitempty"`
	BackFocusKind      string  `yaml:"back_focus_kind,omitempty"`
	ParaxialRepair     bool    `yaml:"paraxial_repair"`
	RepairGapSurface   int     `yaml:"repair_gap_surface,omitempty"`
	RepairIterations   int     `yaml:"repair_iterations,omitempty"`
	GateMargin         float64 `yaml:"gate_margin,omitempty"`
	DeviceConfirmBand  float64 `yaml:"device_confirm_band,omitempty"`
	ScreenRings        int     `yaml:"screen_rings,omitempty"`
	ScreenSpokes       int     `yaml:"screen_spokes,omitempty"`
	MinVignetting      float64 `yaml:"min_vignetting,omitempty"`
	// GridOuter/VignettingMode/FieldAim record the evaluation profile actually
	// used; "interior"/"drop"/"solve" are the document's own behaviour and the
	// other values reproduce the device ray kernel.
	GridOuter      string `yaml:"grid_outer,omitempty"`
	VignettingMode string `yaml:"vignetting_mode,omitempty"`
	FieldAim       string `yaml:"field_aim,omitempty"`
	Confirm        string `yaml:"confirm"`
	// DrawConfig is the config the samples are drawn for (config 0, the wide
	// end); every other active config is a cam target.
	DrawConfig       string  `yaml:"draw_config"`
	CloseCurvature   int     `yaml:"close_curvature,omitempty"`
	StopMaterialized bool    `yaml:"stop_materialized"`
	StopPlace        string  `yaml:"stop_place,omitempty"`
	StopAnchor       string  `yaml:"stop_anchor,omitempty"`
	StopSurface      int     `yaml:"stop_surface,omitempty"`
	EFLTolerance     float64 `yaml:"efl_tolerance"`
	// EFLToleranceByConfig holds the per-config overrides actually used.
	EFLToleranceByConfig map[string]float64 `yaml:"efl_tolerance_by_config,omitempty"`
	EPDTolerance         float64            `yaml:"epd_tolerance"`
	StopMargin           float64            `yaml:"stop_margin"`
	MaxTrack             float64            `yaml:"max_track,omitempty"`
	MinGap               float64            `yaml:"min_gap"`
	MaxGap               float64            `yaml:"max_gap,omitempty"`
	MinEdge              float64            `yaml:"min_edge"`
	MinRim               float64            `yaml:"min_rim"`
	RayGateConfigs       []string           `yaml:"ray_gate_configs,omitempty"`
	// Device is the effective execution device (cpu or a backend name).
	Device          string `yaml:"device,omitempty"`
	DeviceRequested string `yaml:"device_requested,omitempty"`
	DeviceReason    string `yaml:"device_reason,omitempty"`
	// HardwareGPU distinguishes a real adapter from the CPU path and the
	// SPIR-V software interpreter.
	HardwareGPU        bool    `yaml:"hardware_gpu"`
	Adapter            string  `yaml:"adapter,omitempty"`
	ThicknessRepair    bool    `yaml:"thickness_repair"`
	MaxPoints          int     `yaml:"max_points"`
	Cluster            bool    `yaml:"cluster"`
	ClusterFingerprint string  `yaml:"cluster_fingerprint,omitempty"`
	MinClusterSize     int     `yaml:"min_cluster_size"`
	MinSamples         int     `yaml:"min_samples"`
	ClusterEpsilon     float64 `yaml:"cluster_epsilon,omitempty"`
	AllowSingleCluster bool    `yaml:"allow_single_cluster"`
	Whitening          bool    `yaml:"whitening"`
	Workers            int     `yaml:"workers"`
}

// SeedSelectionResult is the `seed_selection_result` section `seed select`
// emits: the starts the next stage consumes, in selection order (rank 1 first).
// Each start's variables have the shape of global_result.minima[].variables, so
// escape / pso read the same structure whatever produced it.
type SeedSelectionResult struct {
	Count       int         `yaml:"count"`
	Fingerprint string      `yaml:"fingerprint,omitempty"`
	MaxScore    float64     `yaml:"max_score,omitempty"`
	Seeds       []SeedStart `yaml:"seeds"`
}

// SeedStart is one selected seed: the file that carries its prescription, the
// score it was ranked on, its family and pattern, and the variable values the
// next stage starts from.
type SeedStart struct {
	File    string  `yaml:"file"`
	Score   float64 `yaml:"score"`
	Family  int     `yaml:"family"`
	Pattern string  `yaml:"pattern"`
	// MaxSpot, Edge, Vig and Rim are the saved lens's own measurements from the
	// sweep: the coarse grid's worst field, the tightest glass edge at the
	// written apertures, the smallest prescribed-pupil survival over every
	// field, and the tightest rim. They describe the seed the sweep saved (the
	// handover re-states the floors, it does not re-measure the lens), and a
	// reader can rank or filter the starts on them.
	MaxSpot   float64          `yaml:"max_spot,omitempty"`
	Edge      float64          `yaml:"edge,omitempty"`
	Vig       float64          `yaml:"vig,omitempty"`
	Rim       float64          `yaml:"rim,omitempty"`
	Variables []GlobalVarState `yaml:"variables"`
}

// SeedCluster is one detected family of solutions.
type SeedCluster struct {
	ID         int       `yaml:"id"`
	Size       int       `yaml:"size"`
	BestIndex  int       `yaml:"best_index"`
	BestScore  float64   `yaml:"best_score"`
	Pattern    string    `yaml:"pattern"`
	Centre     []float64 `yaml:"centre"`
	Spread     float64   `yaml:"spread"`
	Stability  float64   `yaml:"stability,omitempty"`
	Candidates []int     `yaml:"candidates"`
}

// SeedCandidate is one kept seed.
type SeedCandidate struct {
	Index         int          `yaml:"index"`
	SampleIndex   int          `yaml:"sample_index"`
	Score         float64      `yaml:"score"`
	Cluster       int          `yaml:"cluster"`
	Membership    float64      `yaml:"membership,omitempty"`
	Outlier       float64      `yaml:"outlier,omitempty"`
	PowerPattern  string       `yaml:"power_pattern"`
	ElementPowers []float64    `yaml:"element_powers,omitempty"`
	EFL           []SeedMetric `yaml:"efl,omitempty"`
	EPD           []SeedMetric `yaml:"epd,omitempty"`
	BFD           []SeedMetric `yaml:"bfd,omitempty"`
	Track         []SeedMetric `yaml:"track,omitempty"`
	MaxSpotRMS    float64      `yaml:"max_spot_rms,omitempty"`
	// MinEdgeThickness is the tightest glass edge of the saved lens at its sized
	// clear-aperture rims (mm), with MinEdgeConfig/MinEdgeSurface naming where it
	// is. The seed warns and saves a start below gates.edge.min instead of
	// rejecting it (the element thickness is design freedom for the next stage),
	// so this is where a thin edge is visible to `seed select` and to a
	// campaign reader.
	MinEdgeThickness float64 `yaml:"min_edge_thickness,omitempty"`
	MinEdgeConfig    string  `yaml:"min_edge_config,omitempty"`
	MinEdgeSurface   int     `yaml:"min_edge_surface,omitempty"`
	// MinVignetting is the smallest prescribed-pupil survival of the saved lens,
	// measured at save time on the written diameters with the real stop (the
	// number zoom reports per field). The seed warns below gates.vignetting.min
	// instead of rejecting, so a start that vignettes is visible here.
	MinVignetting       float64        `yaml:"min_vignetting,omitempty"`
	MinVignettingConfig string         `yaml:"min_vignetting_config,omitempty"`
	MinVignettingField  int            `yaml:"min_vignetting_field,omitempty"`
	Variables           []SeedVariable `yaml:"variables,omitempty"`
	// StopSurface is the materialized plane stop's surface ID when the seed
	// converted the first pass's virtual pupil (0 = the document has none);
	// StopDiameter is the hole the saved geometry writes there.
	StopSurface  int     `yaml:"stop_surface,omitempty"`
	StopDiameter float64 `yaml:"stop_diameter,omitempty"`
	// WideGaps is the drawn config's internal air gaps, in system order. The
	// campaign's fingerprint uses them (`wide_powers+gaps`); recording them on
	// the candidate lets `select` cluster globally without re-reading every
	// saved file.
	WideGaps []float64 `yaml:"wide_gaps,omitempty"`
	// CPUReject names the gate the CPU confirmation missed when the candidate
	// was kept anyway (optimization.seed.confirm_keep). Empty means the CPU
	// confirmed it.
	CPUReject string `yaml:"cpu_reject,omitempty"`
	// Usable marks a candidate that also meets the document's gates on the
	// written lens (edge, prescribed-pupil survival, every field forms); Why
	// names the gate that failed and is empty when the seed is usable. Only
	// usable seeds become SeedRecords.
	Usable bool   `yaml:"usable,omitempty"`
	Why    string `yaml:"why,omitempty"`
	File   string `yaml:"file,omitempty"`
}

// SeedRecord is one usable seed of a campaign, in the compact form the sweep
// streams on stdout and appends to campaign.jsonl. A record carries the
// variable vector, so a reader can rebuild the lens from the document it was
// drawn from without opening a saved file: x is the value of every
// optimization variable in declaration order (shared_variables, then
// local_variables), applied to that input document.
//
// Only a seed that survives the save and then meets the document's own gates on
// the written lens is recorded: the mid-pipeline evaluation does not clip
// apertures, so the edge and the survival of the prescribed pupil can only be
// judged after the apertures are sized and the stop materialized.
type SeedRecord struct {
	Chunk       int `yaml:"chunk,omitempty" json:"chunk,omitempty"`
	SampleIndex int `yaml:"sample_index" json:"sample_index"`
	ChunkIndex  int `yaml:"chunk_index,omitempty" json:"chunk_index,omitempty"`

	// Score and MaxSpot are the pre-save ranking: the coarse grid's spot RMS
	// with the survival penalty applied and the worst field it saw.
	Score   float64 `yaml:"score" json:"score"`
	MaxSpot float64 `yaml:"max_spot,omitempty" json:"max_spot,omitempty"`
	Pattern string  `yaml:"pattern,omitempty" json:"pattern,omitempty"`

	// Edge/Vig/Rim are the saved lens's own measurements: the tightest glass
	// edge at the written clear apertures (mm), the smallest prescribed-pupil
	// survival over every field of every config, and the smallest
	// element-to-element clearance at the shared rim.
	Edge   float64 `yaml:"edge" json:"edge"`
	EdgeAt string  `yaml:"edge_at,omitempty" json:"edge_at,omitempty"`
	// SavedSpot is the worst field RMS of the saved lens, measured on the grid
	// the survival came from (the written stop and diameters). It ranks a
	// campaign better than Score, which is the coarse pre-save grid.
	SavedSpot float64 `yaml:"saved_spot,omitempty" json:"saved_spot,omitempty"`
	Vig       float64 `yaml:"vig" json:"vig"`
	VigAt     string  `yaml:"vig_at,omitempty" json:"vig_at,omitempty"`
	Rim       float64 `yaml:"rim" json:"rim"`
	RimAt     string  `yaml:"rim_at,omitempty" json:"rim_at,omitempty"`

	// StopSurface/StopDiameter name the materialized iris and the hole it
	// delivers; they are the save's own answer and the check a replay of x is
	// compared against.
	StopSurface  int     `yaml:"stop_surface,omitempty" json:"stop_surface,omitempty"`
	StopDiameter float64 `yaml:"stop_diameter,omitempty" json:"stop_diameter,omitempty"`
	// Pupil is the sampled entrance-pupil plane (mm), the one a document
	// without a physical stop carries. A materialized stop overrides it.
	Pupil float64 `yaml:"pupil,omitempty" json:"pupil,omitempty"`

	// Powers/Gaps are the drawn config's fingerprint: element powers and its
	// internal air gaps, the vector the campaign clusters on.
	Powers []float64 `yaml:"powers,omitempty" json:"powers,omitempty"`
	Gaps   []float64 `yaml:"gaps,omitempty" json:"gaps,omitempty"`
	// X is the seed's variable vector, in the document's declaration order.
	X []float64 `yaml:"x,omitempty" json:"x,omitempty"`

	// Lenses is the geometry the save wrote, per config: the sized apertures,
	// the repaired rims and the solved cam, exactly as the saved document
	// carries them. A reader rebuilds the seed's document from the campaign
	// document and this list, so the record set is self-contained and the saved
	// file is only an artefact. Glasses carries the catalog entries the solve
	// resolved, for a document that names its materials.
	Lenses  []SeedLens `yaml:"lenses,omitempty" json:"lenses,omitempty"`
	Glasses []Glass    `yaml:"glasses,omitempty" json:"glasses,omitempty"`

	// File is the saved document, when the sweep wrote one. A reader that can
	// rebuild the lens from Lenses may ignore it.
	File string `yaml:"file,omitempty" json:"file,omitempty"`
}

// SeedLens is one config of a saved seed's geometry.
type SeedLens struct {
	Config   string        `yaml:"config" json:"config"`
	Surfaces []SeedSurface `yaml:"surfaces" json:"surfaces"`
}

// SeedSurface is one surface of a saved seed, in the compact form a record
// carries: zero curvature is a plane, zero nd is air, and Stop marks the
// materialized iris.
type SeedSurface struct {
	ID        int         `yaml:"id" json:"id"`
	Type      SurfaceType `yaml:"type,omitempty" json:"type,omitempty"`
	Curvature float64     `yaml:"c,omitempty" json:"c,omitempty"`
	Thickness float64     `yaml:"t" json:"t"`
	Diameter  float64     `yaml:"d,omitempty" json:"d,omitempty"`
	Conic     float64     `yaml:"k,omitempty" json:"k,omitempty"`
	Key       string      `yaml:"key,omitempty" json:"key,omitempty"`
	ND        float64     `yaml:"nd,omitempty" json:"nd,omitempty"`
	VD        float64     `yaml:"vd,omitempty" json:"vd,omitempty"`
	Stop      bool        `yaml:"stop,omitempty" json:"stop,omitempty"`
}

// SeedMetric is one candidate's value for one config, with the document's
// target and the signed residual.
type SeedMetric struct {
	Config   string  `yaml:"config"`
	Value    float64 `yaml:"value"`
	Target   float64 `yaml:"target,omitempty"`
	Residual float64 `yaml:"residual,omitempty"`
}

// SeedVariable is the post-sample value of one optimisation variable.
type SeedVariable struct {
	Name    string  `yaml:"name"`
	Param   string  `yaml:"param"`
	Surface int     `yaml:"surf,omitempty"`
	Value   float64 `yaml:"value"`
}
