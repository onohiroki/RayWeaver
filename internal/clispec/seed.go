package clispec

import "github.com/hiroki/rayweaver/internal/types"

// Seed is the flag surface of `rayweave seed run`.
var Seed = Spec{Command: "seed", Flags: []Flag{
	{Name: "draws", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.draws",
		Help: "variable vectors to draw per stage (default 1000)"},
	{Name: "keep", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.keep",
		Help: "seeds to keep (default 10)"},
	{Name: "sampler", Kind: String, Role: RoleSetting, YAML: "optimization.seed.sampler",
		Help: "sampler: sobol | uniform | lhs (default sobol)"},
	{Name: "box", Kind: String, Role: RoleSetting, YAML: "optimization.seed.box",
		Help: "sampling box: bounds | jitter (default bounds)"},
	{Name: "jitter", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.jitter",
		Help: "jitter half-width as a fraction of the variable range (default 0.3; box jitter only)"},
	{Name: "scramble", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.scramble",
		Help: "Sobol digital-shift seed (not a random seed; 0 = unscrambled; default 1)"},
	{Name: "score", Kind: String, Role: RoleSetting, YAML: "optimization.seed.score.mode",
		Help: "spot score: grid (pupil grid) or fan (chief + upper/lower marginal per field; default grid)"},
	{Name: "grid-rays", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.score.grid_rays",
		Help: "pupil-grid rays for the spot score and the ray gates (default 16)"},

	{Name: "close-curvature", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.repair.close_curvature",
		Help: "surface whose curvature is solved from the drawn config's EFL (0 = last curvature variable)"},
	{Name: "stop-materialize", Kind: BoolString, Role: RoleSetting,
		Apply: seedStopMaterializeBool,
		Help:  "convert the virtual entrance pupil into a real stop at save (default false; true|false)"},
	{Name: "stop-place", Kind: String, Role: RoleSetting, YAML: "optimization.seed.repair.stop.place",
		Help: "stop placement: pupil (solve the plane imaging the virtual pupil) | gap (iris at a fraction of the gap)"},
	{Name: "stop-anchor", Kind: String, Role: RoleSetting, YAML: "optimization.seed.repair.stop.anchor",
		Help: "materialized stop anchoring in the other positions: rear (default) | front"},
	{Name: "stop-surface", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.repair.stop.surface",
		Help: "surface whose following airspace hosts the materialized stop (0 = search every gap)"},
	{Name: "stop-fraction", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.repair.stop.fraction",
		Help: "stop plane position within the host gap for stop-place gap (default 0.5)"},
	{Name: "paraxial-repair", Kind: BoolString, Role: RoleSetting,
		Apply: seedParaxialRepairBool,
		Help:  "solve a single-config lens's EFL/BFD after the draw (true|false; default false)"},
	{Name: "repair-gap", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.repair.paraxial.gap_surface",
		Help: "surface whose thickness is adjusted by the paraxial repair"},
	{Name: "repair-iterations", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.repair.paraxial.iterations",
		Help: "paraxial-repair rounds (default 3)"},
	{Name: "thickness-repair", Kind: Bool, Role: RoleSetting, YAML: "optimization.seed.repair.thickness",
		Help: "grow active element thickness variables to meet the edge floor"},

	{Name: "efl-tolerance", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.gates.efl.tolerance",
		Help: "relative EFL error a sample may have (default 0.01)"},
	{Name: "epd-tolerance", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.gates.epd.tolerance",
		Help: "relative entrance-pupil-diameter error a sample may have (default 0.05)"},
	{Name: "stop-margin", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.gates.epd.stop_margin",
		Help: "multiply the EPD-repaired stop diameter (default 1.0; >1 opens the stop)"},
	{Name: "min-vignetting", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.gates.vignetting.min",
		Help: "warn when the saved lens's prescribed-pupil survival is below this (default 0.5; 0 = report every seed)"},
	{Name: "gate-margin", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.gates.margin",
		Help: "how far outside a limit a gate must sit before it rejects, as a fraction (default 0; the device screen uses 0.1)"},
	{Name: "max-track", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.gates.track.max",
		Help: "reject a candidate whose total track exceeds this many mm (0 = off)"},
	{Name: "min-gap", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.gates.gap.min",
		Help: "smallest airspace a cam solve may leave (default 0.05 mm)"},
	{Name: "max-gap", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.gates.gap.max",
		Help: "largest internal airspace a sample may carry (0 = no ceiling; the back focus is exempt)"},
	{Name: "min-edge", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.gates.edge.min",
		Help: "geometric glass-edge floor of the gate (default 0.1 mm)"},
	{Name: "min-rim", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.gates.rim.min",
		Help: "element-to-element clearance at the shared rim, measured at save on the sized diameters (default 0.2 mm; 0 = no gate)"},
	{Name: "back-focus", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.gates.back_focus.target",
		Help: "gate the paraxial back focal distance to this many mm (0 = no gate)"},
	{Name: "back-focus-tolerance", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.gates.back_focus.tolerance",
		Help: "relative back-focal tolerance (default 0.05)"},
	{Name: "back-focus-kind", Kind: String, Role: RoleSetting, YAML: "optimization.seed.gates.back_focus.kind",
		Help: "back-focus gate: target (default) or min (BFL >= target)"},

	{Name: "confirm", Kind: String, Role: RoleSetting, YAML: "optimization.seed.confirm",
		Help: "keep (default) a device-scored seed whose CPU confirmation misses a gate, or drop it"},
	{Name: "cluster", Kind: BoolString, Role: RoleSetting,
		Apply: seedClusterBool("cluster", 0),
		Help:  "cluster the feasible seeds into families (default true; true|false)"},
	{Name: "min-size", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.cluster.min_size",
		Help: "smallest group that counts as a family (default: max(5, 2% of feasible))"},
	{Name: "min-samples", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.cluster.min_samples",
		Help: "HDBSCAN neighbourhood size (default: min_size)"},
	{Name: "cluster-epsilon", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.cluster.epsilon",
		Help: "HDBSCAN cluster_selection_epsilon: merge a family whose separation is below this (default 0 = no merge)"},
	{Name: "allow-single", Kind: BoolString, Role: RoleSetting,
		Apply: seedClusterBool("allow-single", 1),
		Help:  "return one family when the feasible set is a single dense group (default true; true|false)"},
	{Name: "whitening", Kind: BoolString, Role: RoleSetting,
		Apply: seedClusterBool("whitening", 2),
		Help:  "normalise every power dimension by its spread (default true; true|false)"},
	{Name: "fingerprint", Kind: String, Role: RoleSetting, YAML: "optimization.seed.cluster.fingerprint",
		Help: "clustering vector: \"\" (element powers) or wide_powers+gaps (adds the drawn config's air gaps)"},
	{Name: "max-points", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.cluster.max_points",
		Help: "cap on the feasible set that is clustered and stored (default 20000)"},

	{Name: "device", Kind: String, Role: RoleSetting, YAML: "optimization.seed.device.mode",
		Help: "evaluation device: auto (hardware GPU, else CPU) | gpu | cpu | software (debug)"},
	{Name: "allow-software", Kind: Bool, Role: RoleSetting, YAML: "optimization.seed.device.allow_software",
		Help: "let device auto use the software backend when no hardware adapter exists"},
	{Name: "screen-margin", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.device.screen_margin",
		Help: "how far outside a limit the device screen rejects, as a fraction (default 1.10; 1.0 = the exact boundary)"},
	{Name: "confirm-band", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.device.confirm_band",
		Help: "hand a screen miss within this band (beyond the 10% margin) to the CPU instead of rejecting it (default 0.1; 0 = reject at the margin)"},
	{Name: "gpu-adapter", Kind: String, Role: RoleSetting, YAML: "optimization.seed.device.adapter",
		Help: "pin the adapter by index or by a name/vendor substring (e.g. nvidia)"},
	{Name: "gpu-list", Kind: Bool, Role: RoleAction,
		Help: "list the WebGPU adapters and exit"},
	{Name: "workers", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.workers",
		Help: "evaluation workers (default GOMAXPROCS)"},
	{Name: "save", Kind: String, Role: RoleOutput, YAML: "optimization.seed.output.save",
		Help: "save every kept seed to PREFIX0.yaml, PREFIX1.yaml, ...; a .svg PREFIX embeds the document and rays"},
	{Name: "verbose", Kind: Bool, Role: RoleAction,
		Help: "print a search summary to stderr"},
	{Name: "log", Kind: String, Role: RoleOutput, YAML: "optimization.seed.output.log",
		Help: "write the progress stream to FILE"},
	GlassDirFlag,
	GlassFileFlag,
	{Name: "cpuprofile", Kind: String, Role: RoleOutput, YAML: "optimization.seed.output.cpuprofile",
		Help: "write a CPU profile to FILE (pprof), for the GPU-investment measurement"},
	{Name: "memprofile", Kind: String, Role: RoleOutput, YAML: "optimization.seed.output.memprofile",
		Help: "write a heap profile to FILE (pprof) at exit"},
}}

// seedClusterBool writes a two-valued cluster flag into
// optimization.seed.cluster. which selects the field: 0 enabled, 1
// allow_single, 2 whitening.
func seedClusterBool(name string, which int) func(*types.Input, *Options) {
	return func(input *types.Input, o *Options) {
		v, given, err := o.BoolString(name)
		if err != nil || !given {
			return
		}
		sc := seedConfig(input)
		if sc.Cluster == nil {
			sc.Cluster = &types.SeedClusterConfig{}
		}
		switch which {
		case 0:
			sc.Cluster.Enabled = &v
		case 1:
			sc.Cluster.AllowSingle = &v
		case 2:
			sc.Cluster.Whitening = &v
		}
	}
}

// seedStopMaterializeBool writes --stop-materialize into
// optimization.seed.repair.stop.materialize.
func seedStopMaterializeBool(input *types.Input, o *Options) {
	v, given, err := o.BoolString("stop-materialize")
	if err != nil || !given {
		return
	}
	sc := seedConfig(input)
	if sc.Repair == nil {
		sc.Repair = &types.SeedRepairConfig{}
	}
	if sc.Repair.Stop == nil {
		sc.Repair.Stop = &types.SeedStopConfig{}
	}
	sc.Repair.Stop.Materialize = &v
}

// seedParaxialRepairBool writes --paraxial-repair into
// optimization.seed.repair.paraxial.enabled.
func seedParaxialRepairBool(input *types.Input, o *Options) {
	v, given, err := o.BoolString("paraxial-repair")
	if err != nil || !given {
		return
	}
	sc := seedConfig(input)
	if sc.Repair == nil {
		sc.Repair = &types.SeedRepairConfig{}
	}
	if sc.Repair.Paraxial == nil {
		sc.Repair.Paraxial = &types.SeedParaxialRepairConfig{}
	}
	sc.Repair.Paraxial.Enabled = v
}

// seedConfig returns the optimization.seed section, allocating the input,
// optimization and section as needed.
func seedConfig(input *types.Input) *types.SeedConfig {
	if input.Optimization == nil {
		input.Optimization = &types.OptimizationConfig{}
	}
	if input.Optimization.Seed == nil {
		input.Optimization.Seed = &types.SeedConfig{}
	}
	return input.Optimization.Seed
}

// SeedSweep is the flag surface of `rayweave seed sweep`, the chunk campaign.
// It runs `seed run` once per chunk with its own digital shift; the settings it
// does not name come from the document, exactly as in `run`.
var SeedSweep = Spec{Command: "seed-sweep", Flags: []Flag{
	{Name: "chunks", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.sweep.chunks",
		Help: "chunks to run (0 = until --hours)"},
	{Name: "hours", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.sweep.hours",
		Help: "wall-clock budget in hours (0 = no deadline)"},
	{Name: "out", Kind: String, Role: RoleSetting, YAML: "optimization.seed.sweep.out",
		Help: "directory for result-cN.yaml, cN-sM.yaml and campaign.log"},
	{Name: "resume", Kind: BoolString, Role: RoleSetting,
		Apply: seedResumeBool,
		Help:  "skip a chunk whose result file is non-empty (default true; true|false)"},
	{Name: "chunk-start", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.sweep.chunk_start",
		Help: "first global chunk number (default 1; for appending or sharding a campaign)"},
	{Name: "append", Kind: Int, Role: RoleAction,
		Help: "run N additional chunks after the last completed chunk in --out"},
	{Name: "node-index", Kind: Int, Role: RoleAction,
		Help: "shard index (0-based) when splitting a campaign across nodes"},
	{Name: "node-count", Kind: Int, Role: RoleAction,
		Help: "number of shards; with --chunks N a node starts at node-index*N+1"},
	// The overrides: a campaign normally changes only the chunk count and the
	// digital shift, but a short test run wants a smaller draw, and the device
	// and worker count are per-machine.
	{Name: "draws", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.draws",
		Help: "variable vectors to draw per chunk (default: the document's)"},
	{Name: "keep", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.keep",
		Help: "seeds to keep per chunk (default: the document's)"},
	{Name: "scramble", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.scramble",
		Help: "first chunk's digital shift; chunk i uses scramble + i - 1 (default 1)"},
	{Name: "device", Kind: String, Role: RoleSetting, YAML: "optimization.seed.device.mode",
		Help: "evaluation device: auto | gpu | cpu | software"},
	{Name: "workers", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.workers",
		Help: "evaluation workers (default GOMAXPROCS)"},
	{Name: "save", Kind: String, Role: RoleSetting, YAML: "optimization.seed.sweep.save",
		Help: "per-chunk seed prefix template (default c%d-s); %d is the chunk number, a .svg suffix embeds the document and rays"},
	{Name: "stop-materialize", Kind: BoolString, Role: RoleSetting,
		Apply: seedStopMaterializeBool,
		Help:  "convert the virtual entrance pupil into a real stop when saving chunks (default false; true|false)"},
	{Name: "verbose", Kind: Bool, Role: RoleAction,
		Help: "per-chunk summaries on stderr"},
	{Name: "log", Kind: String, Role: RoleOutput,
		Help: "campaign log file (default OUT/campaign.log)"},
	GlassDirFlag,
	GlassFileFlag,
}}

// seedResumeBool writes --resume into optimization.seed.sweep.resume.
func seedResumeBool(input *types.Input, o *Options) {
	v, given, err := o.BoolString("resume")
	if err != nil || !given {
		return
	}
	sc := seedConfig(input)
	if sc.Sweep == nil {
		sc.Sweep = &types.SeedSweepConfig{}
	}
	sc.Sweep.Resume = &v
}

// SeedSelect is the flag surface of `rayweave seed select`, which reads a
// campaign document on stdin (a sweep or a merge) and writes the handover.
var SeedSelect = Spec{Command: "seed-select", Flags: []Flag{
	{Name: "out", Kind: String, Role: RoleOutput,
		Help: "directory for the selected seeds and selection.csv (default ./selected)"},
	{Name: "n", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.select.n",
		Help: "starts to select (default 300)"},
	{Name: "max-score", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.select.max_score",
		Help: "drop seeds above this score before the family round-robin (0 = no cap)"},
	{Name: "fingerprint", Kind: String, Role: RoleSetting, YAML: "optimization.seed.cluster.fingerprint",
		Help: "clustering vector: \"\" (element powers) or wide_powers+gaps (needs the campaign's wide_gaps)"},
	{Name: "confirm", Kind: String, Role: RoleSetting, YAML: "optimization.seed.select.confirm",
		Help: "run chief --all-configs on each start: keep (default, verified) or drop the failures"},
	{Name: "stop-materialize", Kind: BoolString, Role: RoleSetting,
		Help: "convert entrance-pupil starts to a physical stop in the handover (default false; true|false)"},
	{Name: "min-cluster", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.cluster.min_size",
		Help: "smallest family (default: max(5, 2% of the candidates))"},
	{Name: "verbose", Kind: Bool, Role: RoleAction,
		Help: "print the family and selection summary to stderr"},
	GlassDirFlag,
	GlassFileFlag,
}}

// SeedMerge is the flag surface of `rayweave seed merge`, which unions the
// usable-seed records of several campaign documents into one.
var SeedMerge = Spec{Command: "seed-merge", Flags: []Flag{
	{Name: "in", Kind: StringList, Role: RoleSelector, Repeat: true,
		Help: "campaign document to merge (repeatable; a file, not a directory)"},
	{Name: "verbose", Kind: Bool, Role: RoleAction,
		Help: "print the record counts per input to stderr"},
}}

// SeedGlassRank ranks catalog glasses for model-glass nd/vd slots.
var SeedGlassRank = Spec{Command: "seed-glass-rank", Flags: []Flag{
	{Name: "manufacturer", Kind: StringList, Role: RoleSetting, Repeat: true,
		Help: "limit catalog to these manufacturers (repeatable)"},
	{Name: "count", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.glass.count",
		Help: "candidates to keep per slot (default 8)"},
	{Name: "include-model", Kind: BoolString, Role: RoleSetting,
		Apply: seedGlassIncludeModelBool,
		Help:  "include the slot's model glass as a candidate (default false; true|false)"},
	{Name: "metric", Kind: String, Role: RoleSetting, YAML: "optimization.seed.glass.metric",
		Help: "distance metric: ndvd (default) | sensitivity"},
	{Name: "merit-cost", Kind: Bool, Role: RoleAction,
		Help: "report the optical-merit cost of snapping the current glasses to the nearest catalog glass"},
	GlassDirFlag,
	GlassFileFlag,
	{Name: "verbose", Kind: Bool, Role: RoleAction,
		Help: "print the per-slot ranking to stderr"},
	{Name: "verbose-format", Kind: String, Role: RoleAction,
		Help: "stderr format: jsonl (default) | text"},
	{Name: "log", Kind: String, Role: RoleOutput, YAML: "optimization.seed.output.log",
		Help: "write the per-slot ranking to FILE as JSONL (independent of --verbose-format)"},
}}

func seedGlassIncludeModelBool(input *types.Input, o *Options) {
	v, given, err := o.BoolString("include-model")
	if err != nil || !given {
		return
	}
	sc := seedConfig(input)
	if sc.Glass == nil {
		sc.Glass = &types.SeedGlassConfig{}
	}
	sc.Glass.IncludeModel = &v
}

// SeedGlassMerge unions the kept combinations of several glass-sweep
// documents (shards or resumed campaigns) into one result.
var SeedGlassMerge = Spec{Command: "seed-glass-merge", Flags: []Flag{
	{Name: "in", Kind: StringList, Role: RoleSelector, Repeat: true,
		Help: "glass sweep result document to merge (repeatable; a file, not a directory)"},
	{Name: "verbose", Kind: Bool, Role: RoleAction,
		Help: "print the candidate counts per input to stderr"},
}}

// SeedGlassSelect turns selected glass combinations from a sweep result into
// lens documents with the glass and the repaired geometry applied.
var SeedGlassSelect = Spec{Command: "seed-glass-select", Flags: []Flag{
	{Name: "in", Kind: StringList, Role: RoleSelector, Repeat: true,
		Help: "glass sweep result document to select from (repeatable; merged in memory)"},
	{Name: "rank", Kind: Int, Role: RoleSelector,
		Help: "rank to apply to stdout (1 = best; default 1)"},
	{Name: "index", Kind: Int, Role: RoleSelector,
		Help: "combination index to apply to stdout (0 is a valid index; mutually exclusive with --rank)"},
	{Name: "save-top", Kind: Int, Role: RoleOutput,
		Help: "also save the top N combinations (requires --save)"},
	{Name: "save", Kind: String, Role: RoleOutput,
		Help: "write each selected lens to PREFIX<index>.yaml (the index is appended or replaces a format directive)"},
	{Name: "verbose", Kind: Bool, Role: RoleAction,
		Help: "print the merged candidate counts to stderr"},
	GlassDirFlag,
	GlassFileFlag,
}}

// SeedGlassAssign applies explicit slot->catalog-glass assignments to a lens
// document, leaving any slot the caller does not name as model glass.
var SeedGlassAssign = Spec{Command: "seed-glass-assign", Flags: []Flag{
	{Name: "set", Kind: StringList, Role: RoleAction, Repeat: true,
		Help: "assign SLOT=GLASS (repeatable; GLASS must be a catalog key)"},
	{Name: "save", Kind: String, Role: RoleOutput,
		Help: "also write the assigned lens to FILE"},
	{Name: "adjust-efl", Kind: BoolString, Role: RoleSetting,
		Apply: seedGlassSweepAdjustEFL,
		Help:  "restore the design EFL after the glass swap (default true; true|false)"},
	{Name: "refocus", Kind: BoolString, Role: RoleSetting,
		Apply: seedGlassSweepRefocus,
		Help:  "put the image plane on the paraxial focus (default false; true|false)"},
	GlassDirFlag,
	GlassFileFlag,
}}

// SeedGlassSweep evaluates real-glass combinations as a campaign.
var SeedGlassSweep = Spec{Command: "seed-glass-sweep", Flags: []Flag{
	{Name: "draws", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.draws",
		Help: "combinations to evaluate per chunk (default: all combinations)"},
	{Name: "keep", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.keep",
		Help: "combinations to keep (default 10)"},
	{Name: "chunks", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.glass.sweep.chunks",
		Help: "chunks to run (default 1; 0 = until --hours)"},
	{Name: "hours", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.glass.sweep.hours",
		Help: "wall-clock budget in hours (0 = no deadline)"},
	{Name: "out", Kind: String, Role: RoleSetting, YAML: "optimization.seed.glass.sweep.out",
		Help: "directory for campaign files"},
	{Name: "resume", Kind: BoolString, Role: RoleSetting,
		Apply: seedGlassResumeBool,
		Help:  "skip a completed chunk (default true; true|false)"},
	{Name: "chunk-start", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.glass.sweep.chunk_start",
		Help: "first global chunk number (default 1)"},
	{Name: "append", Kind: Int, Role: RoleAction,
		Help: "run N additional chunks after the last completed chunk in --out"},
	{Name: "node-index", Kind: Int, Role: RoleAction,
		Help: "shard index (0-based)"},
	{Name: "node-count", Kind: Int, Role: RoleAction,
		Help: "number of shards"},
	{Name: "device", Kind: String, Role: RoleSetting, YAML: "optimization.seed.device.mode",
		Help: "evaluation device: auto | gpu | cpu | software"},
	{Name: "workers", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.workers",
		Help: "evaluation workers (default GOMAXPROCS)"},
	{Name: "save", Kind: String, Role: RoleSetting, YAML: "optimization.seed.glass.sweep.save",
		Help: "save kept combinations to PREFIX files"},
	{Name: "adjust-efl", Kind: BoolString, Role: RoleSetting,
		Apply: seedGlassSweepAdjustEFL,
		Help:  "restore the design EFL after the glass swap (default true; true|false)"},
	{Name: "refocus", Kind: BoolString, Role: RoleSetting,
		Apply: seedGlassSweepRefocus,
		Help:  "put the image plane on the paraxial focus (default false; true|false)"},
	{Name: "prefilter", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.glass.sweep.prefilter",
		Help: "keep the N best paraxial-colour combinations per chunk (0 = off)"},
	{Name: "freeze-fields", Kind: BoolString, Role: RoleSetting,
		Apply: seedGlassSweepFreezeFields,
		Help:  "fix image-height field angles at the base design for every combination (default false)"},
	{Name: "field-scale", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.glass.sweep.field_scale",
		Help: "scale the declared image heights when freezing fields (default 1.0; 0.9 = 90%)"},
	{Name: "verbose", Kind: Bool, Role: RoleAction,
		Help: "print a summary to stderr"},
	{Name: "verbose-format", Kind: String, Role: RoleAction,
		Help: "stderr format: jsonl (default) | text"},
	{Name: "log", Kind: String, Role: RoleOutput,
		Help: "campaign log file (default OUT/campaign.jsonl)"},
	GlassDirFlag,
	GlassFileFlag,
}}

// seedGlassSweepConfig returns the document's glass sweep section, creating it
// when a flag writes a setting into it.
func seedGlassSweepConfig(input *types.Input) *types.SeedGlassSweepConfig {
	sc := seedConfig(input)
	if sc.Glass == nil {
		sc.Glass = &types.SeedGlassConfig{}
	}
	if sc.Glass.Sweep == nil {
		sc.Glass.Sweep = &types.SeedGlassSweepConfig{}
	}
	return sc.Glass.Sweep
}

func seedGlassSweepAdjustEFL(input *types.Input, o *Options) {
	v, given, err := o.BoolString("adjust-efl")
	if err != nil || !given {
		return
	}
	seedGlassSweepConfig(input).AdjustEFL = &v
}

func seedGlassSweepRefocus(input *types.Input, o *Options) {
	v, given, err := o.BoolString("refocus")
	if err != nil || !given {
		return
	}
	seedGlassSweepConfig(input).Refocus = &v
}

func seedGlassSweepFreezeFields(input *types.Input, o *Options) {
	v, given, err := o.BoolString("freeze-fields")
	if err != nil || !given {
		return
	}
	seedGlassSweepConfig(input).FreezeFields = &v
}

func seedGlassResumeBool(input *types.Input, o *Options) {
	v, given, err := o.BoolString("resume")
	if err != nil || !given {
		return
	}
	sc := seedConfig(input)
	if sc.Glass == nil {
		sc.Glass = &types.SeedGlassConfig{}
	}
	if sc.Glass.Sweep == nil {
		sc.Glass.Sweep = &types.SeedGlassSweepConfig{}
	}
	sc.Glass.Sweep.Resume = &v
}
