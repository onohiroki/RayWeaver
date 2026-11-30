package clispec

import "github.com/hiroki/rayweaver/internal/types"

// Seed is the flag surface of `rayweave seed`.
var Seed = Spec{Command: "seed", Flags: []Flag{
	{Name: "samples", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.samples",
		Help: "variable vectors to draw (default 1000)"},
	{Name: "top-n", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.top_n",
		Help: "seeds to keep (default 10)"},
	{Name: "mode", Kind: String, Role: RoleSetting, YAML: "optimization.seed.mode",
		Help: "sampler: sobol | uniform | lhs (default sobol)"},
	{Name: "space", Kind: String, Role: RoleSetting, YAML: "optimization.seed.space",
		Help: "sampling box: bounds | jitter (default bounds)"},
	{Name: "jitter", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.jitter",
		Help: "jitter half-width as a fraction of the variable range (default 0.3; space jitter only)"},
	{Name: "scramble", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.scramble",
		Help: "Sobol digital-shift seed (not a random seed; 0 = unscrambled; default 1)"},
	{Name: "coarse-rays", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.coarse_rays",
		Help: "pupil-grid rays for the throughput gate and the spot score (default 16)"},
	{Name: "rays", Kind: String, Role: RoleSetting, YAML: "optimization.seed.rays",
		Help: "spot score: grid (pupil grid) or fan (chief + upper/lower marginal per field; default grid)"},
	{Name: "back-focus", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.back_focus.target",
		Help: "gate the paraxial back focal distance to this many mm (0 = no gate)"},
	{Name: "back-focus-tolerance", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.back_focus.tolerance",
		Help: "relative back-focal tolerance (default 0.05)"},
	{Name: "back-focus-kind", Kind: String, Role: RoleSetting, YAML: "optimization.seed.back_focus.kind",
		Help: "back-focus gate: target (default) or min (BFL >= target)"},
	{Name: "paraxial-repair", Kind: BoolString, Role: RoleSetting, Apply: seedParaxialRepairBool,
		Help: "solve a single-config lens's EFL/BFD after the draw (true|false; default false)"},
	{Name: "repair-gap", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.paraxial_repair.gap_surface",
		Help: "surface whose thickness is adjusted by the paraxial repair"},
	{Name: "repair-iterations", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.paraxial_repair.iterations",
		Help: "paraxial-repair rounds (default 3)"},
	{Name: "min-throughput", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.min_throughput",
		Help: "surviving pupil fraction every field of the first pass must keep (default 0.9; 0 = no gate)"},
	{Name: "confirm-keep", Kind: Bool, Role: RoleSetting, YAML: "optimization.seed.confirm_keep",
		Help: "keep a device-scored seed whose CPU confirmation misses a gate (recorded as cpu_reject)"},
	{Name: "pass-config", Kind: String, Role: RoleSetting, YAML: "optimization.seed.pass.first",
		Help: "evaluate and gate this config alone; the others are solved only for its survivors"},
	{Name: "close-curvature", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.pass.close_curvature",
		Help: "surface whose curvature is solved from the first pass's EFL (0 = last curvature variable)"},
	{Name: "stop-anchor", Kind: String, Role: RoleSetting, YAML: "optimization.seed.pass.stop.anchor",
		Help: "materialized stop anchoring in the other positions: rear (default) | front"},
	{Name: "stop-surface", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.pass.stop.surface",
		Help: "surface whose following airspace hosts the materialized stop (0 = search every gap)"},
	{Name: "stop-place", Kind: String, Role: RoleSetting, YAML: "optimization.seed.pass.stop.place",
		Help: "stop placement: pupil (solve the plane imaging the virtual pupil) | gap (iris at a fraction of the gap)"},
	{Name: "stop-fraction", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.pass.stop.fraction",
		Help: "stop plane position within the host gap for stop-place gap (default 0.5)"},
	{Name: "efl-tolerance", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.efl_tolerance",
		Help: "relative EFL error a sample may have (default 0.01)"},
	{Name: "epd-tolerance", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.epd_tolerance",
		Help: "relative entrance-pupil-diameter error a sample may have (default 0.05)"},
	{Name: "stop-margin", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.stop_margin",
		Help: "multiply the EPD-repaired stop diameter (default 1.0; >1 opens the stop)"},
	{Name: "max-track", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.max_track",
		Help: "reject a candidate whose total track exceeds this many mm (0 = off)"},
	{Name: "min-gap", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.min_gap",
		Help: "smallest airspace a cam solve may leave (default 0.05 mm)"},
	{Name: "device", Kind: String, Role: RoleSetting, YAML: "optimization.seed.device",
		Help: "evaluation device: auto (hardware GPU, else CPU) | gpu | cpu | software (debug)"},
	{Name: "allow-software", Kind: Bool, Role: RoleSetting, YAML: "optimization.seed.allow_software",
		Help: "let device auto use the software backend when no hardware adapter exists"},
	{Name: "gpu-adapter", Kind: String, Role: RoleSetting, YAML: "optimization.seed.gpu_adapter",
		Help: "pin the adapter by index or by a name/vendor substring (e.g. nvidia)"},
	{Name: "gpu-list", Kind: Bool, Role: RoleAction,
		Help: "list the WebGPU adapters and exit"},
	{Name: "max-gap", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.max_gap",
		Help: "largest internal airspace a sample may carry (0 = no ceiling; the back focus is exempt)"},
	{Name: "min-edge", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.min_edge",
		Help: "geometric glass-edge floor of the gate (default 0.1 mm)"},
	{Name: "thickness-repair", Kind: Bool, Role: RoleSetting, YAML: "optimization.seed.thickness_repair",
		Help: "grow active element thickness variables to meet the edge floor"},
	{Name: "max-points", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.max_points",
		Help: "cap on the feasible set that is clustered and stored (default 20000)"},
	{Name: "cluster", Kind: BoolString, Role: RoleSetting,
		Apply: seedClusterBool("cluster", 0),
		Help:  "cluster the feasible seeds into families (default true; true|false)"},
	{Name: "min-cluster-size", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.cluster.min_cluster_size",
		Help: "smallest group that counts as a family (default: max(5, 2% of feasible))"},
	{Name: "min-samples", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.cluster.min_samples",
		Help: "HDBSCAN neighbourhood size (default: min_cluster_size)"},
	{Name: "cluster-epsilon", Kind: Float, Role: RoleSetting, YAML: "optimization.seed.cluster.epsilon",
		Help: "HDBSCAN cluster_selection_epsilon: merge a family whose separation is below this (default 0 = no merge)"},
	{Name: "allow-single-cluster", Kind: BoolString, Role: RoleSetting,
		Apply: seedClusterBool("allow-single-cluster", 1),
		Help:  "return one family when the feasible set is a single dense group (default true; true|false)"},
	{Name: "whitening", Kind: BoolString, Role: RoleSetting,
		Apply: seedClusterBool("whitening", 2),
		Help:  "normalise every power dimension by its spread (default true; true|false)"},
	{Name: "cluster-config", Kind: String, Role: RoleSetting, YAML: "optimization.seed.cluster.config",
		Help: "config whose element powers form the fingerprint (default: the wide end)"},
	{Name: "workers", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.workers",
		Help: "evaluation workers (default GOMAXPROCS)"},
	{Name: "save", Kind: String, Role: RoleOutput,
		Help: "save every kept seed to FILE0.yaml, FILE1.yaml, ..."},
	{Name: "verbose", Kind: Bool, Role: RoleAction,
		Help: "print a search summary to stderr"},
	{Name: "glass-dir", Kind: String, Role: RoleSetting,
		Help: "AGF glass catalog directory"},
	{Name: "cpuprofile", Kind: String, Role: RoleOutput,
		Help: "write a CPU profile to FILE (pprof), for the GPU-investment measurement"},
	{Name: "memprofile", Kind: String, Role: RoleOutput,
		Help: "write a heap profile to FILE (pprof)"},
}}

// seedClusterBool writes a two-valued cluster flag into
// optimization.seed.cluster. which selects the field: 0 enabled, 1
// allow_single_cluster, 2 whitening.
func seedClusterBool(name string, which int) func(*types.Input, *Options) {
	return func(input *types.Input, o *Options) {
		v, given, err := o.BoolString(name)
		if err != nil || !given {
			return
		}
		if input.Optimization == nil {
			input.Optimization = &types.OptimizationConfig{}
		}
		if input.Optimization.Seed == nil {
			input.Optimization.Seed = &types.SeedConfig{}
		}
		if input.Optimization.Seed.Cluster == nil {
			input.Optimization.Seed.Cluster = &types.SeedClusterConfig{}
		}
		c := input.Optimization.Seed.Cluster
		switch which {
		case 0:
			c.Enabled = &v
		case 1:
			c.AllowSingleCluster = &v
		case 2:
			c.Whitening = &v
		}
	}
}

// seedParaxialRepairBool writes --paraxial-repair into
// optimization.seed.paraxial_repair.enabled.
func seedParaxialRepairBool(input *types.Input, o *Options) {
	v, given, err := o.BoolString("paraxial-repair")
	if err != nil || !given {
		return
	}
	if input.Optimization == nil {
		input.Optimization = &types.OptimizationConfig{}
	}
	if input.Optimization.Seed == nil {
		input.Optimization.Seed = &types.SeedConfig{}
	}
	if input.Optimization.Seed.ParaxialRepair == nil {
		input.Optimization.Seed.ParaxialRepair = &types.SeedParaxialRepairConfig{}
	}
	input.Optimization.Seed.ParaxialRepair.Enabled = v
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
	{Name: "resume", Kind: Bool, Role: RoleSetting, YAML: "optimization.seed.sweep.resume",
		Help: "skip a chunk whose result file is non-empty (default true)"},
	// The overrides: a campaign normally changes only the chunk count and the
	// digital shift, but a short test run wants a smaller draw, and the device
	// and worker count are per-machine.
	{Name: "samples", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.samples",
		Help: "variable vectors to draw per chunk (default: the document's)"},
	{Name: "top-n", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.top_n",
		Help: "seeds to keep per chunk (default: the document's)"},
	{Name: "scramble", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.scramble",
		Help: "first chunk's digital shift; chunk i uses scramble + i - 1 (default 1)"},
	{Name: "device", Kind: String, Role: RoleSetting, YAML: "optimization.seed.device",
		Help: "evaluation device: auto | gpu | cpu | software"},
	{Name: "workers", Kind: Int, Role: RoleSetting, YAML: "optimization.seed.workers",
		Help: "evaluation workers (default GOMAXPROCS)"},
	{Name: "verbose", Kind: Bool, Role: RoleAction,
		Help: "per-chunk summaries on stderr"},
	{Name: "log", Kind: String, Role: RoleOutput,
		Help: "campaign log file (default OUT/campaign.log)"},
	{Name: "glass-dir", Kind: String, Role: RoleSetting, YAML: "glass_catalog.directory",
		Help: "AGF glass catalog directory"},
}}
