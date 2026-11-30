package types

// SeedConfig configures `rayweave seed`, the Sobol + element-power clustering
// initial-solution search (the optimization.seed YAML section). Every field is
// optional; CLI flags override the YAML value and the effective value is
// written back into this section.
type SeedConfig struct {
	// Samples is the number of variable vectors to draw.
	Samples int `yaml:"samples,omitempty"`
	// TopN is the number of diverse seeds to keep.
	TopN int `yaml:"top_n,omitempty"`
	// Mode selects the sampler: "sobol" (default), "uniform" or "lhs".
	Mode string `yaml:"mode,omitempty"`
	// Space is the sampling box: "bounds" (default) or "jitter".
	Space string `yaml:"space,omitempty"`
	// Jitter is the half-width as a fraction of the variable range when Space
	// is "jitter" (default 0.3).
	Jitter float64 `yaml:"jitter,omitempty"`
	// Scramble selects the Sobol digital shift. It is not a random-number
	// seed: the same value reproduces the same points, and 0 leaves the
	// sequence unscrambled (the first point is the box corner).
	Scramble *int64 `yaml:"scramble,omitempty"`
	// CoarseRays is the pupil-grid ray count used for the throughput gate and
	// the spot score (grid mode).
	CoarseRays int `yaml:"coarse_rays,omitempty"`
	// Rays selects the score: "grid" (default) traces the pupil grid;
	// "fan" traces the chief ray plus the upper/lower marginal ray per field
	// (3 rays per field, scaled by fields[].pupil_fraction).
	Rays string `yaml:"rays,omitempty"`
	// BackFocus gates the paraxial back focal distance (last surface to the
	// paraxial focus). Target is in mm; Tolerance is relative (default 0.05).
	BackFocus *SeedBackFocusConfig `yaml:"back_focus,omitempty"`
	// ParaxialRepair solves the first-order targets of a single-config lens
	// after the draw: a global curvature scale for EFL and one airspace for the
	// back focal distance. It is the prime-lens counterpart of the cam repair.
	ParaxialRepair *SeedParaxialRepairConfig `yaml:"paraxial_repair,omitempty"`
	// MinThroughput rejects a candidate when any field of the first pass keeps
	// less than this fraction of its prescribed pupil (0 disables the gate).
	// With Pass unset the fraction is reported on every candidate instead, so
	// a single-config search is never vetoed by an aperture it could size.
	MinThroughput float64 `yaml:"min_throughput,omitempty"`
	// ConfirmKeep keeps a device-scored candidate even when the CPU
	// confirmation misses one of its gates, recording the missed gate in
	// cpu_reject. The two grids disagree at the pupil edge (the device aims the
	// chief at the declared image height, the CPU solves it), and a campaign
	// whose handover is a set of *starts* should not lose every seed to that
	// difference. The reported metrics are still the CPU's when it passes.
	ConfirmKeep bool `yaml:"confirm_keep,omitempty"`
	// Pass splits the evaluation of a multi-config document into two passes:
	// the named config is drawn, repaired and gated alone, and the remaining
	// configs are solved from its layout only for the samples that pass. Nil
	// evaluates every config for every sample, as before.
	Pass *SeedPassConfig `yaml:"pass,omitempty"`
	// EFLTolerance is the relative EFL error a candidate may have.
	EFLTolerance float64 `yaml:"efl_tolerance,omitempty"`
	// EFLToleranceByConfig overrides EFLTolerance for the named configs, so a
	// zoom can hold the end that sets its field angle strict and let the other
	// end miss. Values are relative, like EFLTolerance.
	EFLToleranceByConfig map[string]float64 `yaml:"efl_tolerance_by_config,omitempty"`
	// BackFocusByConfig gates a config's paraxial back focal distance to a
	// range in mm. A zoom whose image plane is free (cam.hold_image_plane:
	// false) solves only the EFL, so without a range a position can "focus"
	// inside its last element and still pass; this is the gate that keeps every
	// position a real camera layout. The pass-first config keeps its own focus
	// repair and is normally not listed.
	BackFocusByConfig map[string]SeedBackFocusRange `yaml:"back_focus_by_config,omitempty"`
	// EPDTolerance is the relative entrance-pupil-diameter error a candidate
	// may have.
	EPDTolerance float64 `yaml:"epd_tolerance,omitempty"`
	// StopMargin multiplies the EPD-repaired stop diameter (>1 opens the stop
	// at the cost of a slower f/#).
	StopMargin float64 `yaml:"stop_margin,omitempty"`
	// MaxTrack rejects a candidate whose total track exceeds this many mm
	// (0 = no track gate).
	MaxTrack float64 `yaml:"max_track,omitempty"`
	// MinGap rejects a sample whose cam closed an airspace below this value.
	MinGap float64 `yaml:"min_gap,omitempty"`
	// MaxGap rejects a sample with an internal airspace above this value
	// (0 = no ceiling). The back focal distance is exempt: it is where a
	// position focuses. A huge internal gap is a degenerate layout the cam
	// reaches when it has no ceiling, and such a layout cannot form the field.
	MaxGap float64 `yaml:"max_gap,omitempty"`
	// MinEdge is the geometric glass-edge floor of the gate (0 = 0.1 mm).
	MinEdge float64 `yaml:"min_edge,omitempty"`
	// RayGateConfigs restricts the real-ray gate (field imaging and
	// throughput) to the named configs; the others are gated on their first
	// order only. Empty gates every config.
	RayGateConfigs []string `yaml:"ray_gate_configs,omitempty"`
	// ThicknessRepair grows active element thickness variables until every
	// edge meets MinEdge. It needs the thickness variables of the element
	// front surfaces.
	ThicknessRepair bool `yaml:"thickness_repair,omitempty"`
	// Device selects where a sample is evaluated: "auto" (hardware GPU when
	// one exists, else the CPU path), "gpu" (hardware required), "cpu", or
	// "software" (the SPIR-V interpreter, a debug aid).
	Device string `yaml:"device,omitempty"`
	// AllowSoftware lets "auto" land on the software backend when no hardware
	// adapter exists. Off by default: the interpreter is slower than the CPU
	// path and is not the reference implementation.
	AllowSoftware bool `yaml:"allow_software,omitempty"`
	// GPUAdapter pins the adapter by index or by a substring of its name or
	// vendor, so a hybrid machine can be told to use the discrete GPU instead
	// of whichever adapter the driver prefers.
	GPUAdapter string `yaml:"gpu_adapter,omitempty"`
	// Cascade turns the search into a sequence of draws: each stage keeps the
	// closest samples by gate violation and resamples around them, so a wide
	// box that is empty under the full gates can still find the pocket where
	// they are met. Nil is a single global draw.
	Cascade *SeedCascadeConfig `yaml:"cascade,omitempty"`
	// MaxPoints caps the feasible set that is clustered and stored (the best
	// candidates by score are kept).
	MaxPoints int `yaml:"max_points,omitempty"`
	// Cluster configures the family detection (nil = enabled with defaults).
	Cluster *SeedClusterConfig `yaml:"cluster,omitempty"`
	// Workers is the evaluation worker count (0 = GOMAXPROCS).
	Workers int `yaml:"workers,omitempty"`
}

// SeedPassConfig configures the two-pass evaluation of `rayweave seed`.
//
// Pass 1 draws and gates First alone; pass 2 solves the remaining configs from
// that layout (the cam moves only their airspaces) and gates them. It is the
// hierarchical form a zoom needs: the wide end decides the shape, and the other
// positions are derived, not sampled.
type SeedPassConfig struct {
	// First is the config evaluated and gated alone (required). It must not be
	// a cam target: its airspaces are sampled, not solved.
	First string `yaml:"first,omitempty"`
	// CloseCurvature is the surface ID whose curvature is solved from the
	// paraxial EFL of First, so every sample reaches the target focal length
	// instead of being rejected for a random one. 0 selects the last surface
	// that carries an active curvature variable.
	CloseCurvature int `yaml:"close_curvature,omitempty"`
	// Stop materializes the virtual entrance pupil as a real plane stop before
	// pass 2 solves the remaining configs (nil = on when First declares one).
	Stop *SeedPassStopConfig `yaml:"stop,omitempty"`
}

// SeedPassStopConfig configures the virtual-pupil to plane-stop conversion of
// the second pass.
type SeedPassStopConfig struct {
	// Materialize converts the first pass's virtual entrance pupil into a real
	// plane stop (default true). The stop is one physical plane, so every
	// position delivers the first pass's entrance-pupil diameter.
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

// SeedCascadeConfig configures the staged search of `rayweave seed`.
type SeedCascadeConfig struct {
	// Stages is the number of draws (default 2). The first is the global box.
	Stages int `yaml:"stages,omitempty"`
	// Keep is how many near-misses each stage resamples around (default 200).
	Keep int `yaml:"keep,omitempty"`
	// Shrink multiplies the box half-width per stage (default 0.5).
	Shrink float64 `yaml:"shrink,omitempty"`
	// PolishTop turns on the local gate descent for that many kept points
	// (0 disables it).
	PolishTop int `yaml:"polish_top,omitempty"`
	// PolishIters is the number of descent rounds (default 8).
	PolishIters int `yaml:"polish_iters,omitempty"`
	// PolishStep is the trial step as a fraction of each variable's range
	// (default 0.03).
	PolishStep float64 `yaml:"polish_step,omitempty"`
}

// SeedParaxialRepairConfig solves a single-config lens's first-order targets
// after the draw, so a prime lens is not rejected by random EFL/BFD misses.
type SeedParaxialRepairConfig struct {
	// Enabled turns the repair on.
	Enabled bool `yaml:"enabled,omitempty"`
	// GapSurface is the surface whose thickness variable is adjusted for the
	// back focal distance (required).
	GapSurface int `yaml:"gap_surface,omitempty"`
	// Iterations is the Newton budget (default 6).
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

// SeedClusterConfig configures HDBSCAN over the wide-config element powers.
// SeedBackFocusRange is one config's paraxial back-focal-distance window (mm).
type SeedBackFocusRange struct {
	Min float64 `yaml:"min"`
	Max float64 `yaml:"max"`
}

type SeedClusterConfig struct {
	// Enabled turns clustering on (default true). With clustering off the
	// candidates are ranked by score only.
	Enabled *bool `yaml:"enabled,omitempty"`
	// MinClusterSize is the smallest group that counts as a family (default:
	// max(5, 2% of the feasible set)).
	MinClusterSize int `yaml:"min_cluster_size,omitempty"`
	// MinSamples is the neighbourhood size for the core distance (default:
	// MinClusterSize).
	MinSamples int `yaml:"min_samples,omitempty"`
	// Epsilon follows HDBSCAN's cluster_selection_epsilon: a family whose
	// separation from its parent level is below epsilon is merged upward
	// (0 = no merge).
	Epsilon float64 `yaml:"epsilon,omitempty"`
	// AllowSingleCluster returns one family when the feasible set is a single
	// dense group (default true).
	AllowSingleCluster *bool `yaml:"allow_single_cluster,omitempty"`
	// Whitening normalises every power dimension by its spread across the
	// feasible set (default true).
	Whitening *bool `yaml:"whitening,omitempty"`
	// Config selects the config whose element powers form the fingerprint; the
	// default is the wide end (smallest |EFL| target).
	Config string `yaml:"config,omitempty"`
	// Fingerprint selects the clustering vector: "" is the config's normalized
	// element powers; "wide_powers+gaps" appends the wide config's internal air
	// gaps. A zoom shares its curvatures between positions, so the element
	// powers alone cannot separate one zoom from another — the airspaces the cam
	// solves can.
	Fingerprint string `yaml:"fingerprint,omitempty"`
}

// SeedSweepResult summarises a `rayweave seed sweep`: how many chunks ran or
// were skipped by the resume rule, how many samples and feasible candidates
// they produced, and where the per-chunk files are. The effective scramble base
// is recorded so a later extension of the campaign (more chunks) reproduces the
// chunks that already exist.
type SeedSweepResult struct {
	Chunks       int      `yaml:"chunks"`
	Skipped      int      `yaml:"skipped"`
	Samples      int64    `yaml:"samples"`
	Feasible     int      `yaml:"feasible"`
	Families     int      `yaml:"families"`
	BestScore    float64  `yaml:"best_score,omitempty"`
	ScrambleBase int64    `yaml:"scramble_base"`
	Files        []string `yaml:"files,omitempty"`
}

// SeedResult is the `seed_result` section appended by `rayweave seed`.
type SeedResult struct {
	Sampled            int             `yaml:"sampled"`
	Evaluated          int             `yaml:"evaluated"`
	Feasible           int             `yaml:"feasible"`
	Kept               int             `yaml:"kept"`
	BestIndex          int             `yaml:"best_index"`
	FirstFeasibleIndex int             `yaml:"first_feasible_index"`
	CandidateCount     int             `yaml:"candidate_count"`
	Funnel             SeedFunnel      `yaml:"funnel"`
	Rejected           map[string]int  `yaml:"rejected,omitempty"`
	Params             SeedParams      `yaml:"params"`
	Clusters           []SeedCluster   `yaml:"clusters,omitempty"`
	Noise              int             `yaml:"noise"`
	Candidates         []SeedCandidate `yaml:"candidates"`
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

// SeedParams records the effective settings of a run.
type SeedParams struct {
	Space              string  `yaml:"space"`
	Mode               string  `yaml:"mode"`
	Samples            int     `yaml:"samples"`
	TopN               int     `yaml:"top_n"`
	Scramble           int64   `yaml:"scramble"`
	CoarseRays         int     `yaml:"coarse_rays"`
	Rays               string  `yaml:"rays"`
	BackFocusTarget    float64 `yaml:"back_focus_target,omitempty"`
	BackFocusTolerance float64 `yaml:"back_focus_tolerance,omitempty"`
	BackFocusKind      string  `yaml:"back_focus_kind,omitempty"`
	ParaxialRepair     bool    `yaml:"paraxial_repair"`
	RepairGapSurface   int     `yaml:"repair_gap_surface,omitempty"`
	RepairIterations   int     `yaml:"repair_iterations,omitempty"`
	MinThroughput      float64 `yaml:"min_throughput"`
	// MinThroughputGate reports whether the fraction was a gate (a staged first
	// pass) or only a reported measurement, so a reader can tell the two apart.
	MinThroughputGate bool    `yaml:"min_throughput_gate"`
	ConfirmKeep       bool    `yaml:"confirm_keep,omitempty"`
	PassConfig        string  `yaml:"pass_config,omitempty"`
	CloseCurvature    int     `yaml:"close_curvature,omitempty"`
	StopAnchor        string  `yaml:"stop_anchor,omitempty"`
	EFLTolerance      float64 `yaml:"efl_tolerance"`
	// EFLToleranceByConfig holds the per-config overrides actually used.
	EFLToleranceByConfig map[string]float64 `yaml:"efl_tolerance_by_config,omitempty"`
	EPDTolerance         float64            `yaml:"epd_tolerance"`
	StopMargin           float64            `yaml:"stop_margin"`
	MaxTrack             float64            `yaml:"max_track"`
	MinGap               float64            `yaml:"min_gap"`
	MaxGap               float64            `yaml:"max_gap,omitempty"`
	MinEdge              float64            `yaml:"min_edge"`
	RayGateConfigs       []string           `yaml:"ray_gate_configs,omitempty"`
	Device               string             `yaml:"device,omitempty"`
	Adapter              string             `yaml:"adapter,omitempty"`
	ThicknessRepair      bool               `yaml:"thickness_repair"`
	MaxPoints            int                `yaml:"max_points"`
	Cluster              bool               `yaml:"cluster"`
	MinClusterSize       int                `yaml:"min_cluster_size"`
	MinSamples           int                `yaml:"min_samples"`
	ClusterEpsilon       float64            `yaml:"cluster_epsilon,omitempty"`
	AllowSingleCluster   bool               `yaml:"allow_single_cluster"`
	Whitening            bool               `yaml:"whitening"`
	ClusterConfig        string             `yaml:"cluster_config"`
	Workers              int                `yaml:"workers"`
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
	Index         int            `yaml:"index"`
	SampleIndex   int            `yaml:"sample_index"`
	Score         float64        `yaml:"score"`
	Cluster       int            `yaml:"cluster"`
	Membership    float64        `yaml:"membership,omitempty"`
	Outlier       float64        `yaml:"outlier,omitempty"`
	PowerPattern  string         `yaml:"power_pattern"`
	ElementPowers []float64      `yaml:"element_powers,omitempty"`
	EFL           []SeedMetric   `yaml:"efl,omitempty"`
	EPD           []SeedMetric   `yaml:"epd,omitempty"`
	BFD           []SeedMetric   `yaml:"bfd,omitempty"`
	Track         []SeedMetric   `yaml:"track,omitempty"`
	ThroughputMin float64        `yaml:"throughput_min"`
	MaxSpotRMS    float64        `yaml:"max_spot_rms,omitempty"`
	Variables     []SeedVariable `yaml:"variables,omitempty"`
	// StopSurface is the materialized plane stop's surface ID when the seed
	// converted the first pass's virtual pupil (0 = the document has none).
	StopSurface int `yaml:"stop_surface,omitempty"`
	// CPUReject names the gate the CPU confirmation missed when the candidate
	// was kept anyway (optimization.seed.confirm_keep). Empty means the CPU
	// confirmed it.
	CPUReject string `yaml:"cpu_reject,omitempty"`
	File      string `yaml:"file,omitempty"`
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
