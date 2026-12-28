package clispec

import "github.com/onohiroki/rayweaver/internal/types"

// GlassRank ranks catalog glasses for model-glass nd/vd slots.
var GlassRank = Spec{Command: "glass rank", Flags: []Flag{
	{Name: "manufacturer", Kind: StringList, Role: RoleSetting, Repeat: true,
		Help: "limit catalog to these manufacturers (repeatable)"},
	{Name: "count", Kind: Int, Role: RoleSetting, YAML: "optimization.glass.count",
		Help: "candidates to keep per slot (default 8)"},
	{Name: "include-model", Kind: BoolString, Role: RoleSetting,
		Apply: glassIncludeModelBool,
		Help:  "include the slot's model glass as a candidate (default false; true|false)"},
	{Name: "metric", Kind: String, Role: RoleSetting, YAML: "optimization.glass.metric",
		Help: "distance metric: ndvd (default) | sensitivity"},
	{Name: "merit-cost", Kind: Bool, Role: RoleAction,
		Help: "report the optical-merit cost of snapping the current glasses to the nearest catalog glass"},
	GlassDirFlag,
	GlassFileFlag,
	{Name: "verbose", Kind: Bool, Role: RoleAction,
		Help: "print the per-slot ranking to stderr"},
	{Name: "verbose-format", Kind: String, Role: RoleAction,
		Help: "stderr format: jsonl (default) | text"},
	{Name: "log", Kind: String, Role: RoleOutput,
		Help: "write the per-slot ranking to FILE as JSONL (independent of --verbose-format)"},
}}

// glassConfig returns optimization.glass, creating the section when a flag
// writes a setting into it.
func glassConfig(input *types.Input) *types.GlassConfig {
	if input.Optimization == nil {
		input.Optimization = &types.OptimizationConfig{}
	}
	if input.Optimization.Glass == nil {
		input.Optimization.Glass = &types.GlassConfig{}
	}
	return input.Optimization.Glass
}

func glassIncludeModelBool(input *types.Input, o *Options) {
	v, given, err := o.BoolString("include-model")
	if err != nil || !given {
		return
	}
	glassConfig(input).IncludeModel = &v
}

// GlassMerge unions the kept combinations of several glass-sweep
// documents (shards or resumed campaigns) into one result.
var GlassMerge = Spec{Command: "glass merge", Flags: []Flag{
	{Name: "in", Kind: StringList, Role: RoleSelector, Repeat: true,
		Help: "glass sweep result document to merge (repeatable; a file, not a directory)"},
	{Name: "verbose", Kind: Bool, Role: RoleAction,
		Help: "print the candidate counts per input to stderr"},
}}

// GlassSelect turns selected glass combinations from a sweep result into
// lens documents with the glass and the repaired geometry applied.
var GlassSelect = Spec{Command: "glass select", Flags: []Flag{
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

// GlassAssign applies explicit slot->catalog-glass assignments to a lens
// document, leaving any slot the caller does not name as model glass.
var GlassAssign = Spec{Command: "glass assign", Flags: []Flag{
	{Name: "set", Kind: StringList, Role: RoleAction, Repeat: true,
		Help: "assign SLOT=GLASS (repeatable; GLASS must be a catalog key)"},
	{Name: "save", Kind: String, Role: RoleOutput,
		Help: "also write the assigned lens to FILE"},
	{Name: "adjust-efl", Kind: BoolString, Role: RoleSetting,
		Apply: glassSweepAdjustEFL,
		Help:  "restore the design EFL after the glass swap (default true; true|false)"},
	{Name: "refocus", Kind: BoolString, Role: RoleSetting,
		Apply: glassSweepRefocus,
		Help:  "put the image plane on the paraxial focus (default false; true|false)"},
	GlassDirFlag,
	GlassFileFlag,
}}

// GlassSweep evaluates real-glass combinations as a campaign.
var GlassSweep = Spec{Command: "glass sweep", Flags: []Flag{
	{Name: "draws", Kind: Int, Role: RoleSetting, YAML: "optimization.glass.sweep.draws",
		Help: "combinations to evaluate per chunk (default: all combinations)"},
	{Name: "keep", Kind: Int, Role: RoleSetting, YAML: "optimization.glass.sweep.keep",
		Help: "combinations to keep (default 10)"},
	{Name: "chunks", Kind: Int, Role: RoleSetting, YAML: "optimization.glass.sweep.chunks",
		Help: "chunks to run (default 1; 0 = until --hours)"},
	{Name: "hours", Kind: Float, Role: RoleSetting, YAML: "optimization.glass.sweep.hours",
		Help: "wall-clock budget in hours (0 = no deadline)"},
	{Name: "out", Kind: String, Role: RoleSetting, YAML: "optimization.glass.sweep.out",
		Help: "directory for campaign files"},
	{Name: "resume", Kind: BoolString, Role: RoleSetting,
		Apply: glassResumeBool,
		Help:  "skip a completed chunk (default true; true|false)"},
	{Name: "chunk-start", Kind: Int, Role: RoleSetting, YAML: "optimization.glass.sweep.chunk_start",
		Help: "first global chunk number (default 1)"},
	{Name: "append", Kind: Int, Role: RoleAction,
		Help: "run N additional chunks after the last completed chunk in --out"},
	{Name: "node-index", Kind: Int, Role: RoleAction,
		Help: "shard index (0-based)"},
	{Name: "node-count", Kind: Int, Role: RoleAction,
		Help: "number of shards"},
	{Name: "device", Kind: String, Role: RoleSetting, YAML: "optimization.device.mode",
		Help: "evaluation device: auto | gpu | cpu | software"},
	{Name: "workers", Kind: Int, Role: RoleSetting, YAML: "optimization.glass.sweep.workers",
		Help: "evaluation workers (default GOMAXPROCS)"},
	{Name: "save", Kind: String, Role: RoleSetting, YAML: "optimization.glass.sweep.save",
		Help: "save kept combinations to PREFIX files"},
	{Name: "adjust-efl", Kind: BoolString, Role: RoleSetting,
		Apply: glassSweepAdjustEFL,
		Help:  "restore the design EFL after the glass swap (default true; true|false)"},
	{Name: "refocus", Kind: BoolString, Role: RoleSetting,
		Apply: glassSweepRefocus,
		Help:  "put the image plane on the paraxial focus (default false; true|false)"},
	{Name: "prefilter", Kind: Int, Role: RoleSetting, YAML: "optimization.glass.sweep.prefilter",
		Help: "keep the N best paraxial-colour combinations per chunk (0 = off)"},
	{Name: "freeze-fields", Kind: BoolString, Role: RoleSetting,
		Apply: glassSweepFreezeFields,
		Help:  "fix image-height field angles at the base design for every combination (default false)"},
	{Name: "field-scale", Kind: Float, Role: RoleSetting, YAML: "optimization.glass.sweep.field_scale",
		Help: "scale the declared image heights when freezing fields (default 1.0; 0.9 = 90%)"},
	{Name: "fan-rays", Kind: Int, Role: RoleSetting, YAML: "optimization.glass.sweep.fan_rays",
		Help: "use an N-ray meridional fan instead of the polar spot grid (odd N >= 3; 0 = grid; requires --freeze-fields true)"},
	{Name: "grid-rings", Kind: Int, Role: RoleSetting, YAML: "optimization.glass.sweep.grid_rings",
		Help: "polar grid ring count for an explicit mid-ring grid (set with --grid-spokes; requires --freeze-fields true)"},
	{Name: "grid-spokes", Kind: Int, Role: RoleSetting, YAML: "optimization.glass.sweep.grid_spokes",
		Help: "polar grid spoke count for an explicit mid-ring grid (set with --grid-rings; requires --freeze-fields true)"},
	{Name: "verbose", Kind: Bool, Role: RoleAction,
		Help: "print a summary to stderr"},
	{Name: "verbose-format", Kind: String, Role: RoleAction,
		Help: "stderr format: jsonl (default) | text"},
	{Name: "log", Kind: String, Role: RoleOutput,
		Help: "campaign log file (default OUT/campaign.jsonl)"},
	GlassDirFlag,
	GlassFileFlag,
}}

// glassSweepConfig returns the document's glass sweep section, creating it
// when a flag writes a setting into it.
func glassSweepConfig(input *types.Input) *types.GlassSweepConfig {
	gc := glassConfig(input)
	if gc.Sweep == nil {
		gc.Sweep = &types.GlassSweepConfig{}
	}
	return gc.Sweep
}

func glassSweepAdjustEFL(input *types.Input, o *Options) {
	v, given, err := o.BoolString("adjust-efl")
	if err != nil || !given {
		return
	}
	glassSweepConfig(input).AdjustEFL = &v
}

func glassSweepRefocus(input *types.Input, o *Options) {
	v, given, err := o.BoolString("refocus")
	if err != nil || !given {
		return
	}
	glassSweepConfig(input).Refocus = &v
}

func glassSweepFreezeFields(input *types.Input, o *Options) {
	v, given, err := o.BoolString("freeze-fields")
	if err != nil || !given {
		return
	}
	glassSweepConfig(input).FreezeFields = &v
}

func glassResumeBool(input *types.Input, o *Options) {
	v, given, err := o.BoolString("resume")
	if err != nil || !given {
		return
	}
	glassSweepConfig(input).Resume = &v
}
