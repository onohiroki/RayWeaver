package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"hash/fnv"
	"io"
	"math"
	"math/rand"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/onohiroki/rayweaver/internal/cam"
	"github.com/onohiroki/rayweaver/internal/chief"
	"github.com/onohiroki/rayweaver/internal/clispec"
	"github.com/onohiroki/rayweaver/internal/cluster"
	"github.com/onohiroki/rayweaver/internal/constraint"
	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/optimize"
	"github.com/onohiroki/rayweaver/internal/paraxial"
	"github.com/onohiroki/rayweaver/internal/ray"
	"github.com/onohiroki/rayweaver/internal/raymath"
	"github.com/onohiroki/rayweaver/internal/seed"
	"github.com/onohiroki/rayweaver/internal/seedgpu"
	"github.com/onohiroki/rayweaver/internal/stop"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

// seedSpotScale is the spot RMS (mm) that scores 1. The ranking is
// Σ configWeight · fieldWeight · (spot/scale)², so a candidate's score is
// directly comparable across runs and its square root reads as a weighted spot
// in units of 10 µm.
const seedSpotScale = 0.01

// seedSaveBackfill is how many times the per-chunk quota the save walk is
// willing to consider. The confirmation and the save filter each drop seeds
// (the CPU's grid disagrees, or the written geometry collides), and the pool
// behind the quota holds far more than the quota: walking on down the family
// order instead of stopping at the first drop is what keeps a chunk from
// handing over half the diversity it selected. Four times the quota costs a
// geometry build per extra candidate (~0.14 s) and fills 50 %-reject chunks.
const seedSaveBackfill = 4

// seedFanInset keeps the fan's marginal rays just inside the prescribed pupil:
// a ray exactly on the stop edge is lost to numerical pupil distortion and to
// the auto-aperture envelope, which would reject most samples (5 % inset).
const seedFanInset = 0.95

// seedFanRays is the pupil-grid size used to place a fan's chief ray. One ray
// cannot resolve an image-height field (the centroid of a single point never
// moves off the target), so the solve reported every such field as
// unreachable; a small grid gives the centroid enough points to converge.
const seedFanRays = 8

// seedBatch bounds the vectors and results held at once. The sampler itself is
// a stream, so a million-sample run never holds more than one batch (plus the
// feasible pool).
const seedBatch = 20000

type seedStopVar struct {
	idx      int
	min, max float64
}

// seedEdgeVar ties an edge surface to the active thickness variable that
// controls its element.
type seedEdgeVar struct {
	surface  int
	idx      int
	min, max float64
}

// seedContext is the immutable per-run state the sample evaluator reads. It
// carries no optimizer: each worker owns its own, because the evaluator mutates
// glass roles and apertures.
type seedContext struct {
	configs      []optimize.ConfigInput
	eflTargets   map[string]float64
	epdTargets   map[string]float64
	stopVars     map[string]seedStopVar
	edgeSurfaces []int
	wideConfig   string

	wavelength    float64
	gc            *glass.Catalog
	pol           types.JonesVector
	gridType      types.GridType
	numRings      int
	numSpokes     int
	rayDefinition string
	refSurface    int
	objectHeight  float64
	pupils        seedPupils

	maxTrack      float64
	minGap        float64
	maxGap        float64
	minEdge       float64
	minRim        float64
	minVignetting float64
	// margin is how far outside a limit a gate may sit before it rejects (0 =
	// the exact boundary). It exists so a CPU run can judge the way the device
	// screen does (screenMargin).
	margin float64
	// confirmBand widens the device screen's rejection threshold by this much, so
	// a miss it measures only just outside a limit goes to the CPU instead of
	// being rejected (device.confirm_band; 0 = reject at the margin).
	confirmBand float64
	// screenRings/screenSpokes are the device screen's pupil grid (default 3x8).
	screenRings  int
	screenSpokes int
	// confirmField hands the screen's field verdict to the CPU instead of
	// rejecting on it (device.confirm_field, default on).
	confirmField bool
	// screenMargin is how far outside a limit the screen rejects (default 1.10).
	screenMargin float64
	// profile is the measurement profile the evaluation traces with. Its zero
	// value is the document's own behaviour; score.grid_outer / vignetting /
	// field_aim switch it to the device kernel's conventions.
	profile        types.TraceProfile
	eflTol         float64
	eflTolByConfig map[string]float64
	// bfdByConfig gates a config's back focal distance to a window (mm): a
	// zoom with a free image plane solves only the EFL, so this is what keeps
	// every position a real camera layout.
	bfdByConfig map[string][2]float64
	// fingerprintGaps appends the wide config's internal air gaps to the
	// clustering vector.
	fingerprintGaps bool
	epdTol          float64
	stopMargin      float64
	coarseRays      int
	rays            string
	backFocus       float64
	backFocusTol    float64
	backFocusMin    bool
	fieldWeights    [][]float64
	// initial and active are the full starting vector and the active-subset
	// indices, so a cascade stage can scatter a subset vector the same way the
	// sampler does.
	initial []float64
	active  []int

	// pupilVar is the sampled virtual-entrance-pupil variable, pupilParam its
	// parameter (axial_position in mm, or vergence as 1/z), and rayGate lists
	// the configs whose fields are traced (the others are gated on their first
	// order only, so a zoom's difficult end does not veto a sample the cam can
	// still solve).
	pupilVar   int
	pupilParam string
	rayGate    map[string]bool

	thicknessRepair  bool
	edgeVars         []seedEdgeVar
	paraxialRepair   bool
	repairCurv       []int
	repairCurvMin    []float64
	repairCurvMax    []float64
	repairGap        int
	repairGapSurface int
	repairGapMin     float64
	repairGapMax     float64
	repairIters      int
	repairEFL        float64
	repairBFL        float64
	configID         string
	repairBFDMin     bool

	// The staged evaluation (optimization.seed.pass). passFirst is the index of
	// the first-pass config in configs (-1 = no pass), passRest the remaining
	// ones in document order. closeCurv is the variable index of the closing
	// curvature (-1 = none); throughputGate makes minThroughput a gate instead
	// of a reported measurement.
	passFirst int
	passRest  []int
	closeCurv int
	closeMin  float64
	closeMax  float64

	// camOpts/camTargets are the explicit cam solve the second pass runs on the
	// materialized stop, and camConfigs names the configs the cam owns (so the
	// first pass's sampled airspaces are never solved over).
	camOpts     cam.Options
	camTargets  map[string]float64
	camConfigs  map[string]bool
	stopEnabled bool
	stopAnchor  stop.Anchor
	stopHost    int
	// stopGap places the iris at a fraction of the host gap instead of solving
	// the plane that images the virtual pupil: the entrance pupil is then
	// whatever that plane delivers (inside the lens is normal for a camera).
	stopGap      bool
	stopFraction float64
	confirmKeep  bool
	// newOpt builds a fresh evaluator (used by the diagnostics that compare a
	// just-evaluated lens with the one a clean evaluator derives).
	newOpt func() *optimize.Optimizer
	// eflSign is the sign the paraxial EFL must carry per config: positive for a
	// refracting system, negative after an odd number of reflections.
	eflSign map[string]float64
	// materialVars reports whether an active variable can change a surface's
	// refractive index (a glass variable); only then do the paraxial indices
	// differ between draws.
	materialVars bool
	// focusVar is the variable of the first pass's image-plane airspace and
	// focusSurface the surface it follows. The wide focus is solved (the plane
	// is put on the paraxial back focus), not drawn.
	focusVar     int
	focusSurface int
	focusMin     float64
	focusMax     float64
	// closeExplicit says the document named a closing surface (a one-surface
	// solve) rather than asking for the default first-order DLS.
	closeExplicit bool
	// repairVars are the curvature variables the first-order DLS adjusts, and
	// repairSurface their surface ids (the probe needs the position in the
	// layout); bfdTarget is the back focal distance the two-residual solve aims
	// for (the document's detector distance, clamped to a sane range).
	repairVars    []int
	repairSurface []int
	repairLo      []float64
	repairHi      []float64
	bfdTarget     float64
	// prepStats counts which first-order branch each repaired sample took,
	// for the timing diagnostic (scale solve, DLS, focus failures).
	prepStats seedPrepStats
}

// seedPrepStats counts the first-order repair's branches. It is written from
// the prep workers, so the fields are atomic.
type seedPrepStats struct {
	scale, dls, dlsTried, eflFail, focusFail, focusShort int64
	// cmp counts the per-sample comparison of the device repair against the
	// CPU repair on the same draw (a diagnostic).
	cmpMatch, cmpMismatch, cmpEflSum, cmpBfdSum int64
}

type seedSampleResult struct {
	cand   seed.Candidate
	stage  int
	reason string
	// violation is how far outside the gates the sample sits: 0 is feasible,
	// 1 is on the boundary. It ranks near-misses for the cascade, so the
	// search can move to the pocket around the closest failures.
	violation float64
	// rankViolation is the same distance measured only by the gates both paths
	// can compute for every sample before the rays (geometry and first order).
	// The cascade ranks on it, so its centre list does not depend on which ray
	// verdict a path happened to reach; 0 means "use violation".
	rankViolation float64
}

// seedKeyTree is the optimization.seed schema this command owns. A key that is
// not in it is an error rather than a silent no-op: the section was regrouped
// (docs/seed.md), and a document written for the old flat layout must
// say so instead of running with half of its settings dropped.
var seedKeyTree = map[string]any{
	"draws": nil, "keep": nil, "sampler": nil, "box": nil, "jitter": nil,
	"scramble": nil, "confirm": nil, "workers": nil,
	"score": map[string]any{"mode": nil, "grid_rays": nil, "grid_outer": nil, "vignetting": nil, "field_aim": nil},
	"repair": map[string]any{
		"close_curvature": nil,
		"stop": map[string]any{
			"materialize": nil, "place": nil, "anchor": nil, "surface": nil,
			"fraction": nil,
		},
		"paraxial":  map[string]any{"enabled": nil, "gap_surface": nil, "iterations": nil},
		"thickness": nil,
	},
	"gates": map[string]any{
		"efl":                  map[string]any{"tolerance": nil, "by_config": nil},
		"epd":                  map[string]any{"tolerance": nil, "stop_margin": nil},
		"vignetting":           map[string]any{"min": nil},
		"margin":               nil,
		"track":                map[string]any{"max": nil},
		"gap":                  map[string]any{"min": nil, "max": nil},
		"edge":                 map[string]any{"min": nil},
		"rim":                  map[string]any{"min": nil},
		"back_focus":           map[string]any{"target": nil, "tolerance": nil, "kind": nil},
		"back_focus_by_config": nil,
		"ray_configs":          nil,
	},
	"cascade": map[string]any{
		"stages": nil, "keep": nil, "shrink": nil,
		"polish": map[string]any{"top": nil, "iters": nil, "step": nil},
	},
	"cluster": map[string]any{
		"enabled": nil, "min_size": nil, "min_samples": nil, "epsilon": nil,
		"allow_single": nil, "whitening": nil, "fingerprint": nil, "max_points": nil,
	},
	"device": map[string]any{"mode": nil, "allow_software": nil, "adapter": nil, "confirm_band": nil, "screen_rings": nil, "screen_spokes": nil, "confirm_field": nil, "screen_margin": nil},
	"select": map[string]any{"n": nil, "max_score": nil, "confirm": nil},
	"sweep":  map[string]any{"chunks": nil, "hours": nil, "out": nil, "save": nil, "resume": nil, "chunk_start": nil},
	"output": map[string]any{"save": nil, "log": nil, "cpuprofile": nil, "memprofile": nil},
}

// glassKeyTree is the allowed shape of optimization.glass.
var glassKeyTree = map[string]any{
	"manufacturer":  nil,
	"count":         nil,
	"include_model": nil,
	"metric":        nil,
	"wavelengths":   nil,
	"candidates":    nil,
	"sweep": map[string]any{"chunks": nil, "hours": nil, "draws": nil, "keep": nil, "workers": nil,
		"out": nil, "save": nil, "resume": nil,
		"chunk_start": nil, "adjust_efl": nil, "refocus": nil, "prefilter": nil,
		"freeze_fields": nil, "field_scale": nil},
}

// seedLegacyKeys names the keys of the previous flat schema, with the tail of
// the message that replaces them, so a document that still uses one is told
// what to write instead of "unknown key".
var seedLegacyKeys = map[string]string{
	"samples":                 "use optimization.seed.draws",
	"top_n":                   "use optimization.seed.keep",
	"mode":                    "use optimization.seed.sampler",
	"space":                   "use optimization.seed.box",
	"coarse_rays":             "use optimization.seed.score.grid_rays",
	"rays":                    "use optimization.seed.score.mode",
	"back_focus":              "use optimization.seed.gates.back_focus",
	"paraxial_repair":         "use optimization.seed.repair.paraxial",
	"min_throughput":          "removed: the seed no longer gates the prescribed-pupil survival (the evaluation does not clip apertures; the saved lens is measured and reported in min_vignetting)",
	"confirm_keep":            "use optimization.seed.confirm (keep|drop)",
	"pass":                    "nothing: config 0 is the drawn config and every other position is a cam target",
	"efl_tolerance":           "use optimization.seed.gates.efl.tolerance",
	"efl_tolerance_by_config": "use optimization.seed.gates.efl.by_config",
	"epd_tolerance":           "use optimization.seed.gates.epd.tolerance",
	"stop_margin":             "use optimization.seed.gates.epd.stop_margin",
	"max_track":               "use optimization.seed.gates.track.max",
	"min_gap":                 "use optimization.seed.gates.gap.min",
	"max_gap":                 "use optimization.seed.gates.gap.max",
	"min_edge":                "use optimization.seed.gates.edge.min",
	"thickness_repair":        "use optimization.seed.repair.thickness",
	"ray_gate_configs":        "use optimization.seed.gates.ray_configs",
	"device":                  "use optimization.seed.device.mode",
	"allow_software":          "use optimization.seed.device.allow_software",
	"gpu_adapter":             "use optimization.seed.device.adapter",
	"max_points":              "use optimization.seed.cluster.max_points",
	"glass":                   "use optimization.glass (the glass family is top-level)",
}

// glassLegacyKeys names the replaced keys of optimization.glass.
var glassLegacyKeys = map[string]string{}

// glassLegacyNestedKeys is the same table for the keys inside a glass group.
var glassLegacyNestedKeys = map[string]map[string]string{
	"glass": {
		"include_current": "use optimization.glass.include_model",
	},
}

// seedLegacyNestedKeys is the same table for the keys inside a group.
var seedLegacyNestedKeys = map[string]map[string]string{
	"cluster": {
		"min_cluster_size":     "use optimization.seed.cluster.min_size",
		"allow_single_cluster": "use optimization.seed.cluster.allow_single",
		"config":               "nothing: config 0 is the drawn config",
	},
	"cascade": {
		"polish_top":   "use optimization.seed.cascade.polish.top",
		"polish_iters": "use optimization.seed.cascade.polish.iters",
		"polish_step":  "use optimization.seed.cascade.polish.step",
	},
	"gates": {
		"throughput": "removed: the seed no longer gates the prescribed-pupil survival (the save measures it and reports min_vignetting)",
	},
}

// validateOptimizationKeys rejects an optimization.seed or optimization.glass section
// that this command does not own. Other commands keep parsing the document
// (their sections are unchanged), so this is a local check, not a global
// KnownFields. The old optimization.seed.glass location is reported with its
// replacement.
func validateOptimizationKeys(data []byte) error {
	if len(data) == 0 {
		return nil
	}
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil // the real parser reports the syntax error with a better message
	}
	opt, _ := doc["optimization"].(map[string]any)
	if seed, ok := opt["seed"].(map[string]any); ok {
		if err := walkSchemaKeys("optimization.seed", seed, seedKeyTree, seedLegacyKeys, seedLegacyNestedKeys); err != nil {
			return err
		}
	}
	if glass, ok := opt["glass"].(map[string]any); ok {
		return walkSchemaKeys("optimization.glass", glass, glassKeyTree, glassLegacyKeys, glassLegacyNestedKeys)
	}
	return nil
}

func walkSchemaKeys(prefix string, m map[string]any, tree map[string]any, legacy map[string]string, nested map[string]map[string]string) error {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v, allowed := tree[k]
		path := prefix + "." + k
		if !allowed {
			if repl, gone := legacy[k]; gone {
				return fmt.Errorf("%s is gone: %s", path, repl)
			}
			if parent := lastDot(prefix); parent != "" {
				if repl, gone := nested[parent][k]; gone {
					return fmt.Errorf("%s is gone: %s", path, repl)
				}
			}
			return fmt.Errorf("%s is not a recognized setting", path)
		}
		sub, isTree := v.(map[string]any)
		child, isMap := m[k].(map[string]any)
		if isTree && !isMap && m[k] != nil {
			// A scalar where a group now lives is the old flat spelling.
			if repl, gone := legacy[k]; gone {
				return fmt.Errorf("%s is gone: %s", path, repl)
			}
			return fmt.Errorf("%s must be a mapping", path)
		}
		if isTree && isMap {
			if err := walkSchemaKeys(path, child, sub, legacy, nested); err != nil {
				return err
			}
		}
	}
	return nil
}

func lastDot(s string) string {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == '.' {
			return s[i+1:]
		}
	}
	return ""
}

// runSeedCommand dispatches the seed sub-commands. A bare `rayweave seed` is a
// usage error: the command's option surface is large enough that the task (one
// draw, a chunk campaign, or a selection) has to be named.
func runSeedCommand(data []byte) {
	args := os.Args[2:]
	if len(args) == 0 {
		seedUsage()
		os.Exit(2)
	}
	stderrJSONL = true
	switch args[0] {
	case "run":
		runSeed(data, args[1:])
	case "sweep":
		runSeedSweep(data, args[1:])
	case "select":
		runSeedSelect(data, args[1:])
	case "merge":
		runSeedMerge(data, args[1:])
	default:
		stderrJSONL = false
		seedUsage()
		os.Exit(2)
	}
}

func seedUsage() {
	fmt.Fprint(os.Stderr, `usage: rayweave seed run|sweep|merge|select [options] < system.yaml

  run     draw once, repair and gate the samples, and write the augmented
          document to stdout
  sweep   draw a sequence of chunks and write cN-sM.yaml (or cN-sM.svg with
          --save ...svg) and campaign.jsonl under --out
  merge   join several campaign documents into one (--in FILE, repeatable)
  select  cluster a sweep's seeds globally and write the handover document

Run 'rayweave help seed run|sweep|merge|select' for the detailed options.
`)
}

// seedDeviceInfo is the effective execution device of a seed run: what was
// requested, what was used, and why. It is recorded in the document and in the
// start log so a GPU-capable machine can show whether the GPU was actually used.
type seedDeviceInfo struct {
	Requested string
	Kind      string
	Adapter   string
	Reason    string
	Hardware  bool
}

func seedDeviceInfoFrom(dev *seedgpu.Device, requested string) seedDeviceInfo {
	if requested == "" {
		requested = seedgpu.ModeAuto
	}
	if dev == nil {
		return seedDeviceInfo{Requested: requested, Kind: seedgpu.ModeCPU, Reason: "no device"}
	}
	return seedDeviceInfo{
		Requested: requested,
		Kind:      dev.Kind,
		Adapter:   dev.Adapter,
		Reason:    dev.Reason,
		Hardware:  dev.Hardware(),
	}
}

// seedDeviceRequest reads the device the document (plus its flags, already
// written back) asks for. It is used by sweep to report the campaign's device
// once instead of letting every chunk log its own.
func seedDeviceRequest(input types.Input) (mode string, allowSoftware bool, adapter string) {
	mode = seedgpu.ModeAuto
	if input.Optimization == nil || input.Optimization.Seed == nil {
		return mode, false, ""
	}
	if d := input.Optimization.Seed.Device; d != nil {
		if d.Mode != "" {
			mode = d.Mode
		}
		allowSoftware, adapter = d.AllowSoftware, d.Adapter
	}
	return mode, allowSoftware, adapter
}

// seedStopGapRequested reports whether the document asks for the stop.place gap
// layout. Every chunk of such a run evaluates on the CPU (the device grid
// cannot start its rays inside the lens), so sweep reports that in its start
// event instead of claiming the GPU it probed.
func seedStopGapRequested(input types.Input) bool {
	if input.Optimization == nil || input.Optimization.Seed == nil || input.Optimization.Seed.Repair == nil {
		return false
	}
	stop := input.Optimization.Seed.Repair.Stop
	return stop != nil && stop.Place == "gap"
}

// emitSeedDeviceEvent writes the start-of-run compute-resource record. It is
// always emitted (not only under --verbose), so the campaign log answers "was
// the GPU used?" without a separate diagnostic run.
func emitSeedDeviceEvent(event string, info seedDeviceInfo, extra map[string]any) {
	ev := map[string]any{
		"event":            event,
		"requested_device": info.Requested,
		"device":           info.Kind,
		"adapter":          info.Adapter,
		"reason":           info.Reason,
		"hardware_gpu":     info.Hardware,
		"gomaxprocs":       runtime.GOMAXPROCS(0),
	}
	for k, v := range extra {
		ev[k] = v
	}
	emitLogEvent(ev)
}

func seedGPUAdapters(adapters []seedgpu.AdapterSummary) []types.GPUAdapterInfo {
	out := make([]types.GPUAdapterInfo, 0, len(adapters))
	for _, a := range adapters {
		out = append(out, types.GPUAdapterInfo{
			Index:    a.Index,
			Name:     a.Name,
			Vendor:   a.Vendor,
			Type:     a.Type,
			Backend:  a.Backend,
			Software: a.Software,
		})
	}
	return out
}

// runSeedGPUList writes the WebGPU adapters as a YAML `gpu_adapters` section.
// With a piped document it preserves that document and appends the section; a
// bare `seed --gpu-list` writes the section (plus metadata) alone.
func runSeedGPUList() {
	adapters, err := seedgpu.List()
	if err != nil {
		errExitf("Error: %v", err)
	}

	var output types.Output
	if data, rerr := readStdin(); rerr == nil && len(data) > 0 {
		output = parseYAML[types.Output](data)
	} else if rerr != nil && rerr.Error() != "no input data (pipe YAML into stdin)" {
		errExitf("Error reading stdin: %v", rerr)
	}
	output.GPUAdapters = seedGPUAdapters(adapters)
	withOutputMetadata(&output.Input, "seed", subcmdArgs())
	writeYAML(&output)
}

func runSeed(data []byte, args []string) {
	runSeedWith(data, args, true)
}

// runSeedWith is runSeed with control over the start-of-run device event. A
// sweep logs that event once for the campaign, so its chunks stay quiet.
func runSeedWith(data []byte, args []string, logDevice bool) {
	fs := flag.NewFlagSet("seed run", flag.ExitOnError)
	opts := clispec.Bind(clispec.Seed, fs)
	if err := opts.Parse(args); err != nil {
		errExitf("Error: %v", err)
	}

	// The search allocates a variable vector per sample and a batch of surfaces
	// per repair trial, but its live set is small (one batch plus the feasible
	// pool). The default heap goal of twice the live set then runs the collector
	// about a thousand times a second: on 200 k samples GOGC=400 measured 25 %
	// less CPU and 35 % less wall than the default. An explicit GOGC in the
	// environment still wins.
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(400)
	}

	if err := validateOptimizationKeys(data); err != nil {
		errExitf("Error: %v", err)
	}
	input := parseYAML[types.Input](data)
	if input.Optimization == nil {
		errExitf("Error: 'optimization' is required (declare shared_variables or variables)")
	}
	if input.Chief == nil {
		input.Chief = &types.ChiefInput{}
	}
	sc := resolveSeedConfig(&input, opts)
	if err := validateSeedConfig(sc); err != nil {
		errExitf("Error: %v", err)
	}
	// The output paths are document settings as well
	// (optimization.seed.output); a flag that was given wins over the document,
	// as everywhere else. They are not written back: they name files of this
	// run, not an optimisation setting.
	outPaths := types.SeedOutputConfig{}
	if sc.Output != nil {
		outPaths = *sc.Output
	}
	pick := func(flag, doc string) string {
		if flag != "" {
			return flag
		}
		return doc
	}
	cpuProfile := pick(opts.String("cpuprofile"), outPaths.CPUProfile)
	memProfile := pick(opts.String("memprofile"), outPaths.MemProfile)
	// Profiles are opt-in measurement tools: they cover the sampling loop and
	// the clustering, which is what a GPU decision needs.
	stopCPU := startCPUProfile(cpuProfile)
	defer writeMemGorProfiles(memProfile, "")
	defer stopCPU()
	// --log keeps a copy of the progress stream beside the stderr one, so a
	// campaign chunk's log does not depend on how its stderr was captured.
	if logPath := pick(opts.String("log"), outPaths.Log); logPath != "" {
		lf, err := os.Create(logPath)
		if err != nil {
			errExitf("Error: %v", err)
		}
		defer lf.Close()
		errLogWriter = lf
		defer func() { errLogWriter = nil }()
	}
	// Resolve the execution device once, before the draw. A named device that
	// cannot be honoured is an error; `auto` reports what it found. The
	// effective device, adapter and reason are recorded in the document and in
	// the start log, so a GPU-capable machine can show whether it used the GPU.
	requestedDevice := sc.Device.Mode
	dev, err := seedgpu.OpenWith(seedgpu.Options{Mode: sc.Device.Mode, AllowSoftware: sc.Device.AllowSoftware, Adapter: sc.Device.Adapter})
	if err != nil {
		errExitf("Error: %v", err)
	}
	defer dev.Close()
	deviceInfo := seedDeviceInfoFrom(dev, requestedDevice)
	opts.WriteBack(&input)

	gc, _ := openGlass(&input, opts.String("glass-dir"), opts.Strings("glass-file")...)
	configs := seedConfigInputs(input, gc)
	if len(configs) == 0 {
		errExitf("Error: no active config found")
	}
	sharedVars, localVars := seedVariables(input, configs)

	tuning := resolveDLSTuning(input.Optimization, false)
	jacobianWorkers := input.Optimization.JacobianWorkers
	if jacobianWorkers <= 0 {
		jacobianWorkers = 2
	}
	var hull *glass.ConvexHull
	hullMargin, hullWeight := resolveGlassHull(input.Optimization.GlassHull, &hull, gc)

	newOptimizer := func(withCam bool) *optimize.Optimizer {
		configsCopy := make([]optimize.ConfigInput, len(configs))
		copy(configsCopy, configs)
		opt := optimize.NewMultiOptimizer(configsCopy, sharedVars, localVars, input.Optimization.VariableLinks, gc,
			tuning.maxIter, tuning.mu, tuning.tol, tuning.epsilon, tuning.gridMargin, sc.Score.GridRays,
			input.Optimization.MuConMax, jacobianWorkers, nil, hull, hullMargin, hullWeight,
			input.Optimization.CentralDiff, input.Optimization.BFGS, input.Optimization.AdaptiveDamping,
			input.Optimization.RegionActive)
		applyDegenerate(opt, input.Optimization.Degenerate)
		applySurfaceCrossing(opt, input.Optimization)
		applySurfaceGap(opt, input.Optimization)
		applyMaxFieldRecovery(opt, input.Optimization)
		if input.Optimization.BackFocusSolve != nil && input.Optimization.BackFocusSolve.Enabled {
			opt.SetBackFocusSolve(input.Optimization.BackFocusSolve)
		}
		opt.SetDiffractionMTF(input.Optimization.DiffractionMTF)
		if input.Optimization.MeritSchedule != nil {
			opt.SetMeritSchedule(input.Optimization.MeritSchedule)
		}
		if input.Optimization.GlassAttraction != nil {
			opt.SetGlassAttraction(input.Optimization.GlassAttraction, gc)
		}
		if withCam {
			setUpCamCoupling(opt, input, gc)
		}
		return opt
	}
	factory := func() *optimize.Optimizer { return newOptimizer(true) }
	// The device screen applies the variables without the cam coupling: the cam
	// is solved on the device.
	factoryNoCam := func() *optimize.Optimizer { return newOptimizer(false) }

	// One optimizer validates the setup; each worker builds its own because the
	// evaluator updates glass roles and sizes apertures.
	probe := factory()
	vars := probe.Variables()
	if len(vars) == 0 {
		errExitf("Error: no active optimization variables (declare shared_variables/local_variables)")
	}
	initial := probe.InitialState()
	if os.Getenv("RAYWEAVE_SEED_DEBUG") != "" {
		errOut("seed-debug: vars=%d initial=%d", len(vars), len(initial))
	}

	var active []int
	var bounds []seed.Bounds
	for i := range vars {
		if vars[i].Max > vars[i].Min {
			active = append(active, i)
			bounds = append(bounds, seed.Bounds{Min: vars[i].Min, Max: vars[i].Max})
		}
	}
	if len(active) == 0 {
		errExitf("Error: every optimization variable is pinned (Min == Max)")
	}
	if sc.Sampler == "sobol" && len(bounds) > seed.SobolMaxDim {
		errExitf("Error: Sobol supports %d dimensions; the document has %d active variables (use --sampler uniform)", seed.SobolMaxDim, len(bounds))
	}

	// Gate targets: EFL from the cam targets (or an efl constraint), EPD from
	// each config's entrance_pupil_diameter constraint, track from max_track.
	eflTargets := make(map[string]float64)
	if input.Cam != nil {
		for _, t := range input.Cam.Targets {
			if t.EFL > 0 {
				eflTargets[t.Config] = t.EFL
			}
		}
	}
	eflConstraints := make(map[string]float64)
	epdTargets := make(map[string]float64)
	for i := range input.Configs {
		id := input.Configs[i].ID
		constraints := input.Optimization.Constraints
		if len(input.Configs[i].Constraints) > 0 {
			constraints = input.Configs[i].Constraints
		}
		for _, c := range constraints {
			switch string(c.Measure) {
			case "efl":
				if c.Target > 0 {
					eflConstraints[id] = c.Target
					if _, ok := eflTargets[id]; !ok {
						eflTargets[id] = c.Target
					}
				}
			case "entrance_pupil_diameter":
				if c.Target > 0 {
					epdTargets[id] = c.Target
				}
			}
		}
	}

	stopSurface := 0
	if input.Chief != nil {
		stopSurface = declaredStopSurface(&input)
	}
	soleConfig := ""
	if len(configs) == 1 {
		soleConfig = configs[0].ID
	}
	stopVars := seedStopVariableIndices(input.Optimization, vars, stopSurface, soleConfig)

	// Prime-lens paraxial repair: solve one surface's curvature for the EFL
	// target and set that same surface's airspace thickness to the paraxial
	// back focal distance so the image plane lands on the paraxial focus. The
	// two unknowns are the curvature and thickness of repair.paraxial.gap_surface.
	var repairCurv []int
	var repairCurvMin, repairCurvMax []float64
	repairGap, repairGapSurfaceID, repairIters := -1, 0, 0
	repairGapMin, repairGapMax := 0.0, 0.0
	repairEFL, repairBFL := 0.0, 0.0
	if sc.Repair.Paraxial != nil && sc.Repair.Paraxial.Enabled {
		if len(configs) != 1 {
			errExitf("Error: optimization.seed.repair.paraxial needs a single active config (got %d)", len(configs))
		}
		repairGapSurfaceID = sc.Repair.Paraxial.GapSurface
		for _, i := range active {
			if vars[i].Param == "thickness" && vars[i].SurfaceID == repairGapSurfaceID {
				repairGap = i
				repairGapMin, repairGapMax = vars[i].Min, vars[i].Max
				break
			}
		}
		if repairGap < 0 {
			errExitf("Error: optimization.seed.repair.paraxial.gap_surface %d has no active thickness variable", repairGapSurfaceID)
		}
		pickCurv := func(i int) {
			repairCurv = []int{i}
			repairCurvMin = []float64{vars[i].Min}
			repairCurvMax = []float64{vars[i].Max}
		}
		for _, i := range active {
			if vars[i].Param == "curvature" && vars[i].SurfaceID == repairGapSurfaceID {
				pickCurv(i)
				break
			}
		}
		if len(repairCurv) == 0 {
			for j := len(active) - 1; j >= 0; j-- {
				i := active[j]
				if vars[i].Param == "curvature" {
					pickCurv(i)
					break
				}
			}
		}
		if len(repairCurv) == 0 {
			errExitf("Error: optimization.seed.repair.paraxial needs active curvature variables")
		}
		repairEFL = eflTargets[configs[0].ID]
		if repairEFL <= 0 {
			errExitf("Error: optimization.seed.repair.paraxial needs an EFL target")
		}
		if sc.Gates.BackFocus != nil {
			repairBFL = sc.Gates.BackFocus.Target
		}
		if repairBFL <= 0 {
			errExitf("Error: optimization.seed.repair.paraxial needs optimization.seed.gates.back_focus.target")
		}
		repairIters = sc.Repair.Paraxial.Iterations
		if repairIters <= 0 {
			repairIters = 3
		}
	}

	var edgeSurfaces []int
	seenEdge := make(map[int]bool)
	for i := range input.Configs {
		constraints := input.Optimization.Constraints
		if len(input.Configs[i].Constraints) > 0 {
			constraints = input.Configs[i].Constraints
		}
		for _, c := range constraints {
			if c.Measure == types.MeasureEdgeThickness && !seenEdge[c.Surface] {
				seenEdge[c.Surface] = true
				edgeSurfaces = append(edgeSurfaces, c.Surface)
			}
		}
	}

	wideConfig, err := seedDrawConfig(&input, configs, eflTargets, eflConstraints, seedCamTargetEFLs(&input))
	if err != nil {
		errExitf("Error: %v", err)
	}
	for _, id := range sc.Gates.RayConfigs {
		found := false
		for ci := range configs {
			if configs[ci].ID == id {
				found = true
				break
			}
		}
		if !found {
			errExitf("Error: optimization.seed.gates.ray_configs names %q, which is not an active config", id)
		}
	}

	objectHeight := 0.0
	if input.Paraxial != nil {
		objectHeight = input.Paraxial.ObjectHeight
	}
	backFocus, backFocusTol, backFocusMin := 0.0, 0.0, false
	if sc.Gates.BackFocus != nil {
		backFocus = sc.Gates.BackFocus.Target
		backFocusTol = sc.Gates.BackFocus.Tolerance
		backFocusMin = sc.Gates.BackFocus.Kind == "min"
	}
	fieldWeights := make([][]float64, len(configs))
	for ci := range configs {
		for fi := range configs[ci].Fields {
			fieldWeights[ci] = append(fieldWeights[ci], configs[ci].Fields[fi].Weight)
		}
	}
	ctx := &seedContext{
		configs:          configs,
		eflTargets:       eflTargets,
		epdTargets:       epdTargets,
		stopVars:         stopVars,
		edgeSurfaces:     edgeSurfaces,
		wideConfig:       wideConfig,
		wavelength:       effectiveReferenceWavelength(input.Chief),
		gc:               gc,
		pol:              polarization(input),
		gridType:         input.Chief.GridType,
		numRings:         input.Chief.NumRings,
		numSpokes:        input.Chief.NumSpokes,
		rayDefinition:    chiefRayDefinition(input),
		refSurface:       chiefRefSurface(input),
		objectHeight:     objectHeight,
		pupils:           seedPupilsFor(&input, configs, gc),
		maxTrack:         sc.Gates.Track.Max,
		minGap:           sc.Gates.Gap.Min,
		maxGap:           sc.Gates.Gap.Max,
		minEdge:          sc.Gates.Edge.Min,
		minRim:           sc.Gates.Rim.Min,
		thicknessRepair:  sc.Repair.Thickness,
		edgeVars:         seedEdgeVars(input.Optimization, vars, edgeSurfaces, sc.Repair.Thickness),
		minVignetting:    sc.Gates.Vignetting.Min,
		margin:           sc.Gates.Margin,
		confirmBand:      seedConfirmBand(sc.Device),
		screenRings:      sc.Device.ScreenRings,
		screenSpokes:     sc.Device.ScreenSpokes,
		confirmField:     seedConfirmField(sc.Device),
		screenMargin:     seedScreenMargin(sc.Device),
		profile:          seedTraceProfile(sc),
		eflTol:           sc.Gates.EFL.Tolerance,
		eflTolByConfig:   sc.Gates.EFL.ByConfig,
		bfdByConfig:      seedBFDRanges(sc.Gates.BackFocusByConfig),
		fingerprintGaps:  sc.Cluster != nil && sc.Cluster.Fingerprint == "wide_powers+gaps",
		epdTol:           sc.Gates.EPD.Tolerance,
		stopMargin:       sc.Gates.EPD.StopMargin,
		coarseRays:       sc.Score.GridRays,
		rays:             sc.Score.Mode,
		backFocus:        backFocus,
		backFocusTol:     backFocusTol,
		backFocusMin:     backFocusMin,
		fieldWeights:     fieldWeights,
		initial:          initial,
		active:           active,
		pupilVar:         seedPupilVarIndex(input.Optimization, vars),
		rayGate:          seedRayGate(sc.Gates.RayConfigs, configs),
		paraxialRepair:   repairGap >= 0,
		repairCurv:       repairCurv,
		repairCurvMin:    repairCurvMin,
		repairCurvMax:    repairCurvMax,
		repairGap:        repairGap,
		repairGapSurface: repairGapSurfaceID,
		repairGapMin:     repairGapMin,
		repairGapMax:     repairGapMax,
		repairIters:      repairIters,
		repairEFL:        repairEFL,
		repairBFL:        repairBFL,
		configID:         configs[0].ID,
		repairBFDMin:     backFocusMin,
	}
	// The sampled pupil variable's parameter: the model and the document take
	// mm, so a vergence sample (1/z) is converted at every write.
	if ctx.pupilVar >= 0 && ctx.pupilVar < len(vars) {
		ctx.pupilParam = vars[ctx.pupilVar].Param
	}
	if err := resolveSeedPass(sc, &input, configs, vars, gc, ctx); err != nil {
		errExitf("Error: %v", err)
	}
	ctx.newOpt = factoryNoCam
	// A stop placed in a gap has its entrance pupil inside the lens, where the
	// device grid cannot start its rays; the CPU path traces it correctly.
	if ctx.stopGap && !dev.CPU() {
		dev.Close()
		dev, err = seedgpu.OpenWith(seedgpu.Options{Mode: seedgpu.ModeCPU})
		if err != nil {
			errExitf("Error: %v", err)
		}
		deviceInfo = seedDeviceInfoFrom(dev, requestedDevice)
		deviceInfo.Reason = "stop.place gap evaluates on the CPU path (the device grid cannot start inside the lens)"
	}
	// The paraxial EFL's branch is part of the lens: a refracting system must
	// converge (positive EFL), and only an odd reflection count flips it. The
	// closing-curvature solve and the EFL gate both check the sign, or a
	// diverging layout with the right magnitude passes as a camera lens.
	ctx.eflSign = make(map[string]float64, len(configs))
	for ci := range configs {
		sign := 1.0
		reflections := 0
		for si := range configs[ci].Surfaces {
			if configs[ci].Surfaces[si].Reflects() {
				reflections++
			}
		}
		if reflections%2 == 1 {
			sign = -1
		}
		ctx.eflSign[configs[ci].ID] = sign
	}
	// Only a material variable can change a surface's refractive index between
	// draws; when there is none the paraxial index vector is a property of the
	// document and the device prep computes it once per batch.
	for i := range vars {
		if vars[i].Param == "nd" || vars[i].Param == "vd" {
			ctx.materialVars = true
			break
		}
	}
	// The closing curvature is solved from the first pass's EFL, not drawn:
	// dropping it from the sampling set removes one dimension and makes the EFL
	// gate exact for every sample. The image-plane airspace is solved the same
	// way, onto the paraxial focus.
	for _, solvedIndex := range []int{ctx.closeCurv, ctx.focusVar} {
		if solvedIndex < 0 {
			continue
		}
		for i := range active {
			if active[i] == solvedIndex {
				active = append(active[:i], active[i+1:]...)
				bounds = append(bounds[:i], bounds[i+1:]...)
				break
			}
		}
	}
	// The context must see the filtered set too: it was built with the original
	// header, and the scatter would index past the draw.
	ctx.active = active

	workers := sc.Workers
	if workers <= 0 {
		workers = runtime.GOMAXPROCS(0)
	}
	if workers < 1 {
		workers = 1
	}
	if logDevice {
		emitSeedDeviceEvent("seed_start", deviceInfo, map[string]any{"workers": workers})
	}

	var sobolSampler *seed.SobolSampler
	if sc.Sampler == "sobol" {
		sobolSampler, err = seed.NewSobolSampler(bounds, seedSubset(initial, active), sc.Box, sc.Jitter, uint64(*sc.Scramble))
		if err != nil {
			errExitf("Error: %v", err)
		}
	}
	rng := rand.New(rand.NewSource(*sc.Scramble))

	pool := seed.NewPool(sc.Cluster.MaxPoints)
	rejected := make(map[string]int)
	funnel := types.SeedFunnel{}
	evaluated, feasible := 0, 0
	firstFeasible := -1

	cs := seedCascadeFrom(sc)
	keep := seedKeepList{keep: cs.keep}
	sampleIndex := 0
	// camOf keeps the device's cam solution for every feasible sample, keyed by
	// sample index. The cam problem is underdetermined, so re-solving it on the
	// CPU lands on a different (often far worse) layout; the confirmation and
	// the saved document must use the lens that was actually scored.
	camOf := make(map[int]*solvedCam)

	// The device screen needs the context (gate limits, edge surfaces, pupil
	// model), so it is built here; nil means the CPU evaluates every sample as
	// before.
	screen := newGPUScreen(dev, input, configs, ctx)

	// evaluate mirrors one draw into the result: it refreshes the funnel, the
	// pool and the near-miss list, and returns the results for the caller.
	//
	// With optimization.seed.pass the batch runs in two passes: every sample is
	// drawn and gated on the first config alone, and only its survivors pay for
	// the remaining configs (the stop conversion and the cam solve they need).
	staged := ctx.passFirst >= 0
	pass1Cfg := make([]int, 0, len(configs))
	if staged {
		pass1Cfg = append(pass1Cfg, ctx.passFirst)
	} else {
		for i := range configs {
			pass1Cfg = append(pass1Cfg, i)
		}
	}

	// cpuPass evaluates one pass over a subset of the batch. dev[i], when set,
	// is the device's ray measurement for that sample in this pass, so the CPU
	// skips the grid but still judges the gates on the same geometry.
	cpuPass := func(idxs []int, xs [][]float64, solved []*solvedCam, dev []*seedPassDevice, devH []float64, stage2 bool, base int) []seedSampleResult {
		out := make([]seedSampleResult, len(idxs))
		w := workers
		if w > len(idxs) {
			w = len(idxs)
		}
		var wg sync.WaitGroup
		next := make(chan int)
		for k := 0; k < w; k++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				opt := factory()
				if screen != nil || staged {
					// The cam comes from the device or the explicit pass-2
					// solve; this optimizer must not solve it again.
					opt = factoryNoCam()
				}
				for j := range next {
					i := idxs[j]
					var cam *solvedCam
					if solved != nil {
						cam = solved[i]
					}
					var d *seedPassDevice
					if dev != nil {
						d = dev[i]
					}
					cfgs := pass1Cfg
					if stage2 {
						cfgs = make([]int, 0, len(ctx.passRest)+1)
						cfgs = append(cfgs, ctx.passFirst)
						cfgs = append(cfgs, ctx.passRest...)
					}
					r := evaluateSeedPass(opt, xs[i], ctx, cam, d != nil, cfgs, stage2, d, screen != nil, base+i)
					if devH != nil && r.stage >= 4 && devH[i] > 0 && os.Getenv("RAYWEAVE_SEED_DEBUG") != "" {
						errOut("seed-debug: deferred seed idx=%d device-aim=%.4f", base+i, devH[i])
					}
					r.cand.Index = base + i
					// The cascade's ranking number is the shared one (geometry and first
					// order). The evaluator repairs x in place, so the geometry here is
					// the one the gates just judged, and the screen's own number covers
					// the samples it drops.
					if screen == nil {
						if geo, _ := opt.FinalConfigs(xs[i]); geo != nil {
							r.rankViolation = ctx.rankViolation(geo, cfgs, ctx.pupilsAt(xs[i]).declared(ctx.configs[0].ID))
						}
					}
					if !stage2 {
						dumpSeedLayout(ctx, opt, xs[i], cam, base+i)
					}
					out[j] = r
				}
			}()
		}
		for j := range idxs {
			next <- j
		}
		close(next)
		wg.Wait()
		return out
	}

	prepBatch := func(xs [][]float64, idxs []int, stage2 bool) ([]*preparedSample, []string) {
		// The first pass's repair runs on the device when the document is in the
		// kernel's shape: it is the batch's largest CPU cost and the kernel is a
		// port of the same search. A document outside it, or a kernel failure,
		// falls through to the per-sample CPU repair below.
		if screen != nil && !stage2 && seedPrepDevice(ctx) {
			if p, w, ok := screen.prepBatchDevice(factoryNoCam, xs, idxs, ctx, workers); ok {
				for j := range idxs {
					dumpPreparedLayout(ctx, p[j], w[j], sampleIndex+idxs[j])
				}
				return p, w
			}
		}
		preps := make([]*preparedSample, len(idxs))
		whys := make([]string, len(idxs))
		w := workers
		if w > len(idxs) {
			w = len(idxs)
		}
		var wg sync.WaitGroup
		next := make(chan int)
		for k := 0; k < w; k++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				opt := factoryNoCam()
				for j := range next {
					if stage2 {
						preps[j], whys[j] = prepareSamplePass2(opt, xs[idxs[j]], ctx, screen)
						dumpPreparedLayout(ctx, preps[j], whys[j], sampleIndex+idxs[j])
					} else {
						preps[j], whys[j] = prepareSample(opt, xs[idxs[j]], ctx, screen)
						dumpPreparedLayout(ctx, preps[j], whys[j], sampleIndex+idxs[j])
					}
					if preps[j] == nil {
						// The prep failed (focus, stop); the caller quotes whys
						// and rejects the sample. The screen must not see a nil.
						preps[j] = &preparedSample{cfg: map[string]preparedCfg{}}
					}
				}
			}()
		}
		for j := range idxs {
			next <- j
		}
		close(next)
		wg.Wait()
		return preps, whys
	}

	// xsArena is the per-sample input vector reused across batches (see the
	// scatter below); its length grows to the batch size and stays.
	var xsArena [][]float64
	evaluate := func(samples [][]float64) []seedSampleResult {
		n := len(samples)
		results := make([]seedSampleResult, n)

		// The batch's input vectors are reused across batches: only a feasible
		// sample's vector outlives the batch (the evaluator copies it into the
		// candidate), so one full-length vector per batch slot is enough.
		if cap(xsArena) < n {
			xsArena = make([][]float64, n)
		}
		xs := xsArena[:n]
		for i := range samples {
			if cap(xs[i]) < len(initial) {
				xs[i] = make([]float64, len(initial))
			}
			xs[i] = seedScatterInto(xs[i], initial, active, samples[i])
		}
		idx := make([]int, n)
		for i := range idx {
			idx[i] = i
		}

		// ---- first pass
		// timing is its own switch: the debug dumps log per sample, which is
		// far more expensive than the phases it would measure.
		debugTiming := os.Getenv("RAYWEAVE_SEED_DEBUG") != "" || os.Getenv("RAYWEAVE_SEED_TIMING") != ""
		tPrep, tScreen, tCPU := time.Duration(0), time.Duration(0), time.Duration(0)
		tPrep2, tScreen2, tCPU2 := time.Duration(0), time.Duration(0), time.Duration(0)
		cpu1N, cpu2N, surv2N := 0, 0, 0
		defer func() {
			if debugTiming {
				errOut("seed-debug: timing n=%d prep=%v screen=%v cpu=%v/%d | prep2=%v screen2=%v cpu2=%v/%d surv2=%d",
					n, tPrep.Round(time.Millisecond), tScreen.Round(time.Millisecond), tCPU.Round(time.Millisecond), cpu1N,
					tPrep2.Round(time.Millisecond), tScreen2.Round(time.Millisecond), tCPU2.Round(time.Millisecond), cpu2N, surv2N)
				ps := &ctx.prepStats
				errOut("seed-debug: prep-branch scale=%d dls=%d/%d eflFail=%d focusFail=%d focusShort=%d",
					atomic.LoadInt64(&ps.scale), atomic.LoadInt64(&ps.dls), atomic.LoadInt64(&ps.dlsTried),
					atomic.LoadInt64(&ps.eflFail), atomic.LoadInt64(&ps.focusFail), atomic.LoadInt64(&ps.focusShort))
				if m := atomic.LoadInt64(&ps.cmpMatch) + atomic.LoadInt64(&ps.cmpMismatch); m > 0 {
					errOut("seed-debug: prep-compare match=%d mismatch=%d meanEfl=%.3gmm meanBfd=%.3gmm",
						atomic.LoadInt64(&ps.cmpMatch), atomic.LoadInt64(&ps.cmpMismatch),
						float64(atomic.LoadInt64(&ps.cmpEflSum))/1e6/float64(atomic.LoadInt64(&ps.cmpMatch)),
						float64(atomic.LoadInt64(&ps.cmpBfdSum))/1e6/float64(atomic.LoadInt64(&ps.cmpMatch)))
				}
			}
		}()
		rejected1 := make([]bool, n)
		var dev1 []*seedPassDevice
		var devH1 []float64
		var defer1 []screenVerdict
		var solved1 []*solvedCam
		// devRejected is every sample the screen rejected itself, with the shared
		// pre-ray rank and the screen's reason. RAYWEAVE_SEED_RESCUE_MEASURE
		// re-evaluates them on the CPU to measure what a bounded rescue of the
		// best-ranked rejections would recover (docs/seed-gpu-parity.md, B3).
		type rescueRec struct {
			i    int
			rank float64
			why  string
		}
		var devRejected []rescueRec
		if screen != nil {
			t0 := time.Now()
			preps, whys := prepBatch(xs, idx, false)
			tPrep += time.Since(t0)
			solved1 = make([]*solvedCam, n)
			devH1 = make([]float64, n)
			defer1 = make([]screenVerdict, n)
			t0 = time.Now()
			verdicts := screen.screenBatch(preps, idx, screen.first, solved1, sampleIndex)
			tScreen += time.Since(t0)
			dev1 = make([]*seedPassDevice, n)
			for k := range verdicts {
				i := idx[k]
				if whys[k] != "" {
					rejected1[i] = true
					results[i] = seedSampleResult{stage: 1, reason: whys[k], violation: 5, rankViolation: 10}
					continue
				}
				if verdicts[k].Reason != "" {
					rejected1[i] = true
					v := verdicts[k].Violation
					if v <= 0 {
						v = 2
					}
					results[i] = seedSampleResult{stage: verdicts[k].Stage, reason: verdicts[k].Reason, violation: v, rankViolation: verdicts[k].Rank}
					devRejected = append(devRejected, rescueRec{i: i, rank: verdicts[k].Rank, why: verdicts[k].Reason})
					continue
				}
				if verdicts[k].Scored {
					dev1[i] = &seedPassDevice{score: verdicts[k].Score, maxSpot: verdicts[k].MaxSpot}
				}
				if verdicts[k].ImageH != 0 {
					devH1[i] = verdicts[k].ImageH
				}
				if verdicts[k].Defer != "" {
					defer1[i] = verdicts[k]
				}
			}
		}
		cpu1 := make([]int, 0, n)
		for i := 0; i < n; i++ {
			if !rejected1[i] {
				cpu1 = append(cpu1, i)
			}
		}
		cpu1N = len(cpu1)
		if len(cpu1) > 0 {
			t0 := time.Now()
			pass1 := cpuPass(cpu1, xs, solved1, dev1, devH1, false, sampleIndex)
			tCPU += time.Since(t0)
			for j, i := range cpu1 {
				results[i] = pass1[j]
			}
		}
		if os.Getenv("RAYWEAVE_SEED_RESCUE_MEASURE") != "" && len(devRejected) > 0 {
			// What would the CPU have said about the samples the screen rejected?
			// This is a measurement, not a decision: the results are not pooled.
			// Each sample is judged on a copy of its vector, because the evaluator
			// may commit a stop repair into it.
			xsCopy := make([][]float64, n)
			idxs := make([]int, len(devRejected))
			for j, rec := range devRejected {
				idxs[j] = rec.i
				xsCopy[rec.i] = append([]float64(nil), xs[rec.i]...)
			}
			t0 := time.Now()
			res := cpuPass(idxs, xsCopy, solved1, nil, nil, false, sampleIndex)
			tCPU += time.Since(t0)
			for j, rec := range devRejected {
				r := res[j]
				kind := "reject"
				if r.stage >= 4 {
					kind = "accept"
				}
				errOut("seed-rescue idx=%d rank=%.4f dev=%s cpu=%s stage=%d reason=%s",
					sampleIndex+rec.i, rec.rank, rec.why, kind, r.stage, r.reason)
			}
		}
		if os.Getenv("RAYWEAVE_SEED_GRID_DUMP") != "" {
			for i, d := range defer1 {
				if d.Defer == "" {
					continue
				}
				r := results[i]
				kind := "reject"
				if r.stage >= 4 {
					kind = "accept"
				}
				errOut("seed-defer idx=%d what=%s viol=%.3f cpu=%s stage=%d reason=%s", sampleIndex+i, d.Defer, d.DeferViol, kind, r.stage, r.reason)
			}
		}

		// ---- second pass (staged only)
		if os.Getenv("RAYWEAVE_SEED_DEBUG") != "" {
			scored := 0
			for i := range dev1 {
				if dev1[i] != nil {
					scored++
				}
			}
			ok := 0
			for i := range results {
				if results[i].stage >= 4 {
					ok++
				}
			}
			errOut("seed-debug: n=%d screen-scored=%d pass1ok=%d", n, scored, ok)
		}

		sol2BySample := make([]*solvedCam, n)
		dev2BySample := make([]*seedPassDevice, n)
		if staged && len(ctx.passRest) > 0 {
			surv := make([]int, 0, n)
			for i := 0; i < n; i++ {
				if results[i].stage >= 4 {
					surv = append(surv, i)
					funnel.FirstPass++
				}
			}
			surv2N = len(surv)
			if len(surv) > 0 {
				rejected2 := make([]bool, len(surv))
				// dev2 is the screen's own stage-2 verdict per survivor (""
				// when it passed). RAYWEAVE_SEED_STAGE2_MEASURE compares it with
				// the CPU's full evaluation of the same sample.
				var dev2 []string
				if screen != nil {
					dev2 = make([]string, len(surv))
					t0 := time.Now()
					preps, whys := prepBatch(xs, surv, true)
					tPrep2 += time.Since(t0)
					t0 = time.Now()
					verdicts := screen.screenBatch(preps, surv, screen.rest, sol2BySample, sampleIndex)
					tScreen2 += time.Since(t0)
					for k := range verdicts {
						if whys[k] != "" {
							rejected2[k] = true
							dev2[k] = whys[k]
							results[surv[k]] = mergeSeedPasses(results[surv[k]], seedSampleResult{stage: 2, reason: whys[k], violation: 5, rankViolation: 10})
							continue
						}
						if verdicts[k].Reason != "" {
							rejected2[k] = true
							dev2[k] = verdicts[k].Reason
							v := verdicts[k].Violation
							if v <= 0 {
								v = 2
							}
							results[surv[k]] = mergeSeedPasses(results[surv[k]], seedSampleResult{stage: verdicts[k].Stage, reason: verdicts[k].Reason, violation: v, rankViolation: verdicts[k].Rank})
							continue
						}
						if verdicts[k].Scored {
							dev2BySample[surv[k]] = &seedPassDevice{score: verdicts[k].Score, maxSpot: verdicts[k].MaxSpot}
						}
					}
				}
				if os.Getenv("RAYWEAVE_SEED_STAGE2_TALLY") != "" && screen != nil {
					cnt := make(map[string]int)
					passed := 0
					for _, r := range dev2 {
						if r == "" {
							passed++
							continue
						}
						key := r
						if i := strings.IndexByte(key, ':'); i > 0 {
							key = key[:i]
						}
						cnt[key]++
					}
					errOut("seed-debug: stage2 tally sound=%d passed=%d rejected=%v", len(dev2), passed, cnt)
				}
				cpu2 := make([]int, 0, len(surv))
				for k := range surv {
					if !rejected2[k] {
						cpu2 = append(cpu2, k)
					}
				}
				cpu2N = len(cpu2)
				if len(cpu2) > 0 {
					sub := make([]int, len(cpu2))
					for j, k := range cpu2 {
						sub[j] = surv[k]
					}
					t0 := time.Now()
					pass2 := cpuPass(sub, xs, sol2BySample, dev2BySample, nil, true, sampleIndex)
					tCPU2 += time.Since(t0)
					for j, k := range cpu2 {
						results[surv[k]] = mergeSeedPasses(results[surv[k]], pass2[j])
					}
				}
				if os.Getenv("RAYWEAVE_SEED_STAGE2_MEASURE") != "" && screen != nil {
					// The CPU's own two-pass evaluation of every sample the screen
					// rejected in stage 2: what it would have said about them.
					for k := range dev2 {
						if dev2[k] == "" {
							continue
						}
						i := surv[k]
						cpy := append([]float64(nil), xs[i]...)
						r := evaluateFullSeed(factory, cpy, ctx, nil, false, true)
						kind := "reject"
						if r.stage >= 4 {
							kind = "accept"
						}
						errOut("seed-stage2 idx=%d dev=%s cpu=%s stage=%d reason=%s",
							sampleIndex+i, dev2[k], kind, r.stage, r.reason)
					}
				}
			}
		}
		dumpSeedVerdicts(sampleIndex, results, dev1)
		sampleIndex += n

		for i := range results {
			r := results[i]
			evaluated++
			if r.stage >= 1 {
				funnel.Geometry++
			}
			if r.stage >= 2 {
				funnel.Paraxial++
			}
			if r.stage >= 3 {
				funnel.Rays++
			}
			if r.stage >= 4 {
				funnel.Feasible++
				feasible++
				if firstFeasible < 0 {
					firstFeasible = r.cand.Index
				}
				if staged {
					var sol1 *solvedCam
					if solved1 != nil {
						sol1 = solved1[i]
					}
					if sol := mergeSolved(sol1, sol2BySample[i]); sol != nil {
						camOf[r.cand.Index] = sol
					}
				} else if solved1 != nil && solved1[i] != nil {
					camOf[r.cand.Index] = solved1[i]
				}
				pool.Add(r.cand)
				continue
			}
			rejected[seedGateName(r.reason)]++
			// A feasible sample is better than any near-miss, and a sample
			// that reached the rays is better than one the paraxial gates
			// stopped: the cascade ranks on the numeric violation, so the
			// ray-level penalty keeps the order meaningful.
			// Both paths rank the near-misses with the number they computed before
			// the rays (rankViolation), so a sample's place in the cascade does not
			// depend on which ray verdict the path happened to reach. The screen
			// reports that number for every sample it screened; the CPU confirms it
			// for the samples it evaluates.
			v := r.rankViolation
			if v == 0 {
				v = r.violation
			}
			keep.add(seedNearMiss{x: samples[i], violation: v, index: sampleIndex + i})
		}
		return results
	}

	// Stage 1 is the global draw; each later stage redraws the box around the
	// kept near-misses, so the search follows the samples toward the pocket
	// where the gates are met instead of sampling the whole box again.
	stageSamples := sc.Draws
	if cs.stages > 1 {
		stageSamples = sc.Draws / cs.stages
		if stageSamples < 1 {
			stageSamples = 1
		}
	}
	// evaluateBatched draws `count` samples and evaluates them one batch at a
	// time. The sampler is a stream, so a 100-million-sample run holds one batch
	// (plus the feasible pool); concatenating the whole stage first would need
	// tens of gigabytes and is what a detached long run cannot afford.
	evaluateBatched := func(count int, draw func(n int) [][]float64) {
		for count > 0 {
			n := count
			if n > seedBatch {
				n = seedBatch
			}
			evaluate(draw(n))
			count -= n
		}
	}
	// evaluateSamples evaluates an already drawn set in full batches. The
	// cascade's redraw is drawn per centre but evaluated together: a per-centre
	// batch is only a few hundred samples, and each one pays the device's fixed
	// call cost for three kernel submissions.
	evaluateSamples := func(samples [][]float64) {
		for len(samples) > 0 {
			n := len(samples)
			if n > seedBatch {
				n = seedBatch
			}
			evaluate(samples[:n])
			samples = samples[n:]
		}
	}
	drawGlobal := func(n int) [][]float64 {
		batch := make([][]float64, n)
		if sc.Sampler == "sobol" {
			for i := range batch {
				batch[i] = sobolSampler.Next()
			}
		} else {
			batch = seed.Sample(rng, bounds, seedSubset(initial, active), n, sc.Sampler, sc.Box, sc.Jitter)
		}
		return batch
	}
	evaluateBatched(stageSamples, drawGlobal)
	for stage := 2; stage <= cs.stages; stage++ {
		centres := append([]seedNearMiss(nil), keep.list...)
		if len(centres) == 0 {
			break
		}
		if os.Getenv("RAYWEAVE_SEED_DEBUG") != "" {
			// The centres are what stage 2 is: two runs whose keep lists differ draw
			// a different box, so the list itself is the thing to compare.
			idx := make([]int, 0, len(centres))
			for _, c := range centres {
				idx = append(idx, c.index)
			}
			errOut("seed-debug: centres stage=%d count=%d list=%v", stage, len(idx), idx)
		}
		per := stageSamples / len(centres)
		if per < 1 {
			per = 1
		}
		// The resample half-width is a fraction of the *stage-1* box, not of the
		// whole range: the first draw already narrowed the box (jitter), so a
		// factor of the full range would be wider than the draw it refines.
		base := sc.Jitter
		if sc.Box != "jitter" {
			base = 0.5
		}
		half := base * math.Pow(cs.shrink, float64(stage-1))
		// Draw centre by centre (the sampler's stream order is part of the
		// result) and evaluate the whole stage in full batches.
		drawn := make([][]float64, 0, per*len(centres))
		for _, c := range centres {
			// Each centre draws from its own stream, derived from the centre's
			// sampler index and the stage. A centre that one path keeps and the other
			// does not must not shift every later draw: with one shared stream a
			// single differing centre rewrites the whole stage, which is why two
			// nearly identical cascades diverged completely. The result stays
			// deterministic — the same centre always draws the same block.
			crng := rand.New(rand.NewSource(seedCentreSource(c.index, stage)))
			drawn = append(drawn, seed.Sample(crng, bounds, c.x, per, "sobol", "jitter", half)...)
		}
		evaluateSamples(drawn)
	}

	// Polish the closest near-misses: a short descent on the gate violation
	// turns "almost feasible" into a starting point without paying for a full
	// merit optimisation on every sample.
	if cs.polishTop > 0 && len(keep.list) > 0 {
		m := cs.polishTop
		if m > len(keep.list) {
			m = len(keep.list)
		}
		// The descents are independent, and each one is hundreds of gate
		// evaluations (the cam solve runs again every time), so they are the
		// expensive tail of the run: fan them out and fold the results in
		// index order, which keeps the outcome independent of the worker count.
		polished := make([]seedNearMiss, m)
		polishWorkers := workers
		if polishWorkers > m {
			polishWorkers = m
		}
		var pw sync.WaitGroup
		work := make(chan int)
		for w := 0; w < polishWorkers; w++ {
			pw.Add(1)
			go func() {
				defer pw.Done()
				opt := factory()
				if screen != nil || ctx.passFirst >= 0 {
					// The staged pass solves the cam itself, and a device run
					// already has its answer: this optimizer must not solve it.
					opt = factoryNoCam()
				}
				for i := range work {
					x, v := seedPolish(opt, ctx, keep.list[i].x, bounds, cs.polishStep, cs.polishIters)
					polished[i] = seedNearMiss{x: x, violation: v}
				}
			}()
		}
		for i := 0; i < m; i++ {
			work <- i
		}
		close(work)
		pw.Wait()

		for i := range polished {
			if polished[i].violation > 0 {
				continue
			}
			r := evaluateFullSeed(factory, seedScatter(initial, active, polished[i].x), ctx, nil, false, false)
			r.cand.Index = sampleIndex
			sampleIndex++
			evaluated++
			if r.stage >= 4 {
				funnel.Feasible++
				feasible++
				if firstFeasible < 0 {
					firstFeasible = r.cand.Index
				}
				pool.Add(r.cand)
				continue
			}
			rejected[seedGateName(r.reason)]++
		}
	}

	// Cluster the feasible set. The pool is best-first; cluster ids therefore
	// refer to that deterministic order.
	items := pool.Sorted()
	descriptors := make([][]float64, len(items))
	for i := range items {
		descriptors[i] = items[i].Descriptor
	}
	scales := []float64(nil)
	if sc.Cluster.Whitening != nil && *sc.Cluster.Whitening {
		scales = seed.Scales(descriptors)
	}
	clusterCfg := cluster.Config{
		MinClusterSize:     sc.Cluster.MinSize,
		MinSamples:         sc.Cluster.MinSamples,
		Epsilon:            sc.Cluster.Epsilon,
		AllowSingleCluster: sc.Cluster.AllowSingle != nil && *sc.Cluster.AllowSingle,
	}
	if clusterCfg.MinClusterSize <= 0 {
		clusterCfg.MinClusterSize = int(math.Ceil(0.02 * float64(len(items))))
		if clusterCfg.MinClusterSize < 5 {
			clusterCfg.MinClusterSize = 5
		}
	}
	if clusterCfg.MinClusterSize > len(items) {
		clusterCfg.MinClusterSize = len(items)
	}
	if clusterCfg.MinSamples <= 0 {
		clusterCfg.MinSamples = clusterCfg.MinClusterSize
	}
	// Report the resolved sizes, not the "0 = auto" request.
	sc.Cluster.MinSize = clusterCfg.MinClusterSize
	sc.Cluster.MinSamples = clusterCfg.MinSamples

	labels := make([]int, len(items))
	for i := range labels {
		labels[i] = -1
	}
	var clusterResult cluster.Result
	clusterEnabled := sc.Cluster.Enabled == nil || *sc.Cluster.Enabled
	if clusterEnabled && len(items) > 0 && clusterCfg.MinClusterSize >= len(items) {
		// A pool this small cannot form a family: the smallest cluster the
		// configuration allows is already the whole pool, so HDBSCAN labels most
		// of it noise - and SelectByCluster never takes a noise point. A run that
		// found a handful of feasible samples would hand over one of them
		// (measured: 4 feasible, 3 noise, 1 saved). Keep them by score instead.
		if os.Getenv("RAYWEAVE_SEED_DEBUG") != "" {
			errOut("seed-debug: pool %d <= min cluster size %d, keeping by score", len(items), clusterCfg.MinClusterSize)
		}
		clusterEnabled = false
	}
	if clusterEnabled && len(items) > 0 {
		// Pre-divide by the whitening scale once: the MST evaluates O(n^2)
		// distances, so a per-call division and Descriptor allocation would
		// dominate a large feasible set.
		scaled := make([][]float64, len(items))
		for i := range items {
			row := make([]float64, len(items[i].Descriptor))
			for j, v := range items[i].Descriptor {
				s := 1.0
				if j < len(scales) && scales[j] > 0 {
					s = scales[j]
				}
				row[j] = v / s
			}
			scaled[i] = row
		}
		clusterResult = clusterByPattern(items, clusterCfg, scaled)
		copy(labels, clusterResult.Labels)
	}

	var kept []seed.Candidate
	if clusterEnabled && len(clusterResult.Sizes) > 0 {
		kept = seed.SelectByCluster(items, labels, sc.Keep)
	} else {
		kept = seed.SelectByScore(items, sc.Keep)
	}
	// How many the family selection hands over; the campaign summary reports it.
	selectedCount := len(kept)

	// The selection is an *order*, not just a set. The CPU confirmation and the
	// save filter can each drop a seed, and the pool behind the quota holds many
	// more than the quota: a run that hands over 8 of 20 because the other 12
	// collided (measured on the 35-70 mm campaign) throws away the interleaving
	// the family rule just built. So the walk continues down the same order -
	// the next member of a family first - until the quota is filled.
	order := kept
	if want := sc.Keep; want > 0 {
		extended := want * seedSaveBackfill
		if extended > len(items) {
			extended = len(items)
		}
		if extended > len(order) {
			if clusterEnabled && len(clusterResult.Sizes) > 0 {
				order = seed.SelectByCluster(items, labels, extended)
			} else {
				order = seed.SelectByScore(items, extended)
			}
		}
	}

	position := make(map[int]int, len(items))
	for i := range items {
		position[items[i].Index] = i
	}
	labelOf := func(cand seed.Candidate) int {
		if i, ok := position[cand.Index]; ok {
			return labels[i]
		}
		return -1
	}

	// One walk: confirm on the CPU's own grid (the only CPU ray work a device
	// run pays for), then judge the geometry the save would actually write.
	// The pool was ranked on the device's score; a kept seed is what the run
	// hands over, so the CPU re-measures it and a seed the CPU rejects is
	// dropped, and the candidate whose saved geometry collides is dropped too.
	cpuReject := make(map[int]string)
	savedReject := make(map[int]string)
	saveRejected := make(map[string]int)
	kept = make([]seed.Candidate, 0, sc.Keep)
	// The lens the verdict judged is the lens the save writes, so the save
	// reuses it instead of building it again: one savedGeometry per kept seed.
	lenses := make(map[int]savedLens, sc.Keep)
	for _, cand := range order {
		if len(kept) >= sc.Keep {
			break
		}
		x := append([]float64(nil), cand.X...)
		// The device's cam, but not its score: the CPU still traces its own
		// grid, so the number reported for the handover is the CPU's.
		var cam *solvedCam
		judge := factory
		if src := camOf[cand.Index]; src != nil {
			cam = &solvedCam{cam: src.cam, thick: src.thick, ids: src.ids}
		}
		if cam != nil || ctx.passFirst >= 0 {
			// The staged pass solves the cam itself, on the materialized stop.
			judge = factoryNoCam
		}
		prepared := cand
		if screen != nil && screen.score {
			r := evaluateFullSeed(judge, x, ctx, cam, true, true)
			if r.stage < 4 {
				if os.Getenv("RAYWEAVE_SEED_DEBUG") != "" {
					fmt.Fprintf(os.Stderr, "confirm: dropped stage %d %s\n", r.stage, r.reason)
				}
				cpuReject[cand.Index] = r.reason
				if !ctx.confirmKeep || !seedConfirmKeepable(r.reason) {
					continue
				}
			} else {
				r.cand.Index = cand.Index
				prepared = r.cand
			}
		}
		reason, lens := savedSeedReject(ctx, judge(), append([]float64(nil), prepared.X...), cam)
		if reason != "" {
			if os.Getenv("RAYWEAVE_SEED_DEBUG") != "" {
				fmt.Fprintf(os.Stderr, "saved: dropped %s (sample %d)\n", reason, cand.Index)
			}
			if os.Getenv("RAYWEAVE_SEED_SAVE_DUMP") != "" {
				// The measured numbers behind the verdict: a rim miss is a geometry
				// question (clear diameters, a physical stop's air), and the reason
				// key alone does not say how far out it is.
				var b strings.Builder
				fmt.Fprintf(&b, "seed-save-detail idx=%d reason=%s edge=%.4gmm edgeAt=%s/%d vig=%.3g",
					cand.Index, reason, lens.edge, lens.edgeConfig, lens.edgeSurface, lens.vignetting)
				for _, cfg := range ctx.configs {
					if s := lens.geo[cfg.ID]; len(s) > 0 {
						if gap, at := constraint.MinRimGap(s, ctx.gc); at > 0 {
							fmt.Fprintf(&b, " rim:%s=%.4gmm@%d", cfg.ID, gap, at)
						}
					}
				}
				errOut("%s", b.String())
			}
			savedReject[cand.Index] = reason
			saveRejected[seedRejectKey(reason)]++
			if _, exists := cpuReject[cand.Index]; !exists {
				cpuReject[cand.Index] = reason
			}
			continue
		}
		kept = append(kept, prepared)
		lenses[prepared.Index] = lens
	}
	sort.SliceStable(kept, func(i, j int) bool { return kept[i].Score < kept[j].Score })

	if os.Getenv("RAYWEAVE_SEED_SAVE_DUMP") != "" {
		// The handover chain per feasible sample: inside the family quota,
		// accepted into the handover, and why not. A comparison of this dump
		// against the CPU path's is the save-path measurement.
		quota := make(map[int]bool, len(order))
		for i, cand := range order {
			if i >= selectedCount {
				break
			}
			quota[cand.Index] = true
		}
		saved := make(map[int]bool, len(kept))
		for _, cand := range kept {
			saved[cand.Index] = true
		}
		for _, cand := range items {
			why := ""
			if s, ok := savedReject[cand.Index]; ok {
				why = s
			}
			if s, ok := cpuReject[cand.Index]; ok {
				why = s
			}
			yes := "no"
			if saved[cand.Index] && why == "" {
				yes = "yes"
			}
			errOut("seed-save idx=%d score=%.4f selected=%v saved=%s why=%s", cand.Index, cand.Score, quota[cand.Index], yes, why)
		}
	}

	// Report the families before the candidates so a reader can see which
	// family each kept seed belongs to.
	var outClusters []types.SeedCluster
	if clusterEnabled && len(clusterResult.Sizes) > 0 {
		members := make([][]int, len(clusterResult.Sizes))
		for i, l := range labels {
			if l >= 0 {
				members[l] = append(members[l], i)
			}
		}
		for id := range members {
			rows := make([][]float64, 0, len(members[id]))
			for _, i := range members[id] {
				rows = append(rows, items[i].Descriptor)
			}
			centre := seed.Centre(rows)
			spread := 0.0
			for _, row := range rows {
				spread += seed.Distance(seed.Descriptor{Powers: row}, seed.Descriptor{Powers: centre}, scales)
			}
			if len(rows) > 0 {
				spread /= float64(len(rows))
			}
			best := items[members[id][0]]
			sc := types.SeedCluster{
				ID:        id,
				Size:      len(members[id]),
				BestIndex: best.Index,
				BestScore: best.Score,
				Pattern:   best.Pattern,
				Centre:    centre,
				Spread:    spread,
				Stability: clusterResult.Stability[id],
			}
			for _, cand := range kept {
				if labelOf(cand) == id {
					sc.Candidates = append(sc.Candidates, cand.Index)
				}
			}
			outClusters = append(outClusters, sc)
		}
	}

	// Save every kept seed (the best is also written into the document below).
	saveStem, saveExt := "", ""
	if stem := pick(opts.String("save"), outPaths.Save); stem != "" {
		saveExt = path.Ext(stem)
		if saveExt == "" {
			saveExt = ".yaml"
		}
		saveStem = strings.TrimSuffix(stem, saveExt)
	}

	outCandidates := make([]types.SeedCandidate, 0, len(kept))
	outRecords := make([]types.SeedRecord, 0, len(kept))
	for i, cand := range kept {
		label := labelOf(cand)
		membership, outlier := 0.0, 0.0
		if p, ok := position[cand.Index]; ok && label >= 0 {
			if p < len(clusterResult.Probability) {
				membership = clusterResult.Probability[p]
			}
			if p < len(clusterResult.Outlier) {
				outlier = clusterResult.Outlier[p]
			}
		}
		lens := lenses[cand.Index]
		m := buildSeedCandidate(input, vars, ctx, cand, i, label, membership, outlier, lens)
		// Only a usable seed is written: a seed the next stage cannot start
		// from does not belong in the campaign's file set or its record stream,
		// and the summary keeps the reason instead.
		if m.Usable && saveStem != "" {
			m.File = fmt.Sprintf("%s%d%s", saveStem, i, saveExt)
			// The writer warns: one warning per saved file, never two for the
			// same lens.
			saveSeedCandidate(input, cand.X, m.File, lens, ctx)
		}
		if reason, ok := cpuReject[cand.Index]; ok {
			m.CPUReject = reason
		}
		outCandidates = append(outCandidates, m)
		if m.Usable {
			outRecords = append(outRecords, seedRecordOf(cand, m, lens, ctx))
		}
	}

	bestIndex := -1
	if len(kept) > 0 {
		// best_index is the position in candidates[] (0 = the best seed); the
		// sampler position is candidates[0].sample_index.
		bestIndex = 0
		applySeedCandidate(&input, kept[0].X, lenses[kept[0].Index], ctx)
	}

	noise := 0
	if clusterEnabled {
		for _, l := range labels {
			if l < 0 {
				noise++
			}
		}
	}

	res := types.SeedResult{
		Sampled:            sc.Draws,
		Evaluated:          evaluated,
		Feasible:           feasible,
		Selected:           selectedCount,
		Kept:               len(kept),
		BestIndex:          bestIndex,
		FirstFeasibleIndex: firstFeasible,
		CandidateCount:     len(items),
		Funnel:             funnel,
		Rejected:           rejected,
		SaveRejected:       saveRejected,
		Params:             seedParams(sc, wideConfig, workers, ctx.passFirst >= 0),
		Clusters:           outClusters,
		Noise:              noise,
		Candidates:         outCandidates,
	}

	res.Params.Device = deviceInfo.Kind
	res.Params.DeviceRequested = deviceInfo.Requested
	res.Params.DeviceReason = deviceInfo.Reason
	res.Params.HardwareGPU = deviceInfo.Hardware
	res.Params.Adapter = deviceInfo.Adapter
	if opts.Bool("verbose") {
		reportSeed(res)
	}

	output := types.Output{Input: input, SeedResult: &res, SeedCandidates: outRecords}
	withOutputMetadata(&output.Input, "seed", subcmdArgs())
	writeYAML(&output)
}

// dumpSeedLayout writes one JSONL line per sample when RAYWEAVE_SEED_PREP is set:
// the first order and a checksum of the geometry the path actually judged, per
// config. It answers the question the rejection tallies cannot — whether the two
// paths are looking at the same lens at all — because `cam` is the device's
// solved cam on the device path and nil on the CPU path (where `repairFirstPass`
// rewrote `x` in place instead).
//
// The checksum covers curvature and thickness at 1e-4, i.e. the part of the
// prescription the repair moves; the EFL/BFD are separate because two different
// layouts can still have the same first order, and that distinction is the point.
func dumpSeedLayout(ctx *seedContext, opt *optimize.Optimizer, x []float64, cam *solvedCam, index int) {
	if os.Getenv("RAYWEAVE_SEED_PREP") == "" {
		return
	}
	geo, _ := opt.FinalConfigs(x)
	rows := make([]map[string]any, 0, len(ctx.configs))
	for ci := range ctx.configs {
		cfg := &ctx.configs[ci]
		surfaces := geo[cfg.ID]
		if len(surfaces) == 0 {
			continue
		}
		if cam != nil {
			cam.apply(cfg.ID, surfaces)
		}
		surface.Precompute(surfaces)
		pr := paraxial.Compute(types.System{Surfaces: surfaces}, ctx.wavelength, ctx.gc, ctx.objectHeight, nil)
		sum := fnv.New64a()
		for i := range surfaces {
			fmt.Fprintf(sum, "%.4f|%.4f|", surfaces[i].Curvature, surfaces[i].Thickness)
		}
		row := map[string]any{
			"id":     cfg.ID,
			"efl":    pr.FocalLength,
			"bfd":    pr.SecondPrincipalFocus,
			"track":  pr.TotalTrack,
			"layout": fmt.Sprintf("%016x", sum.Sum64()),
		}
		if cam != nil {
			if thick, ok := cam.thick[cfg.ID]; ok {
				row["cam"] = thick
			}
		}
		rows = append(rows, row)
	}
	emitLogEvent(map[string]any{"event": "layout", "index": index, "configs": rows})
}

// seedSurfacesFromParaxial rebuilds the surface list the kernels were given, so
// a measurement can be repeated on the CPU with the identical geometry (the
// material is the index the kernel refracted with, which is the reference
// wavelength's).
func seedSurfacesFromParaxial(para []seedgpu.ParaxialSurface) []types.Surface {
	surfaces := make([]types.Surface, len(para))
	for i := range para {
		var curv float64
		if para[i].Radius != 0 {
			curv = 1 / para[i].Radius
		}
		surfaces[i] = types.Surface{
			ID: i + 1, Type: types.Sphere, Curvature: curv,
			Thickness: para[i].Thickness, Material: types.Material{ND: para[i].Index},
		}
	}
	return surfaces
}

// dumpPreparedLayout is dumpSeedLayout for the device path: it reports the layout
// the sample was prepared into (before the cam), reconstructed from the kernels'
// paraxial surfaces. It covers every drawn sample, not only the ones that reach
// the CPU, which is what makes the two paths comparable at all.
func dumpPreparedLayout(ctx *seedContext, prep *preparedSample, why string, index int) {
	if os.Getenv("RAYWEAVE_SEED_PREP") == "" {
		return
	}
	ev := map[string]any{"event": "layout", "index": index, "path": "device"}
	if why != "" {
		ev["why"] = why
	}
	rows := make([]map[string]any, 0, len(ctx.configs))
	for ci := range ctx.configs {
		cfg := &ctx.configs[ci]
		if prep == nil {
			continue
		}
		pc, ok := prep.cfg[cfg.ID]
		if !ok || len(pc.para) == 0 {
			continue
		}
		surfaces := seedSurfacesFromParaxial(pc.para)
		sum := fnv.New64a()
		for i := range surfaces {
			fmt.Fprintf(sum, "%.4f|%.4f|", surfaces[i].Curvature, surfaces[i].Thickness)
		}
		surface.Precompute(surfaces)
		pr := paraxial.Compute(types.System{Surfaces: surfaces}, ctx.wavelength, ctx.gc, ctx.objectHeight, nil)
		rows = append(rows, map[string]any{
			"id":     cfg.ID,
			"efl":    pr.FocalLength,
			"bfd":    pr.SecondPrincipalFocus,
			"track":  pr.TotalTrack,
			"layout": fmt.Sprintf("%016x", sum.Sum64()),
		})
	}
	ev["configs"] = rows
	emitLogEvent(ev)
}

// dumpSeedVerdicts writes one JSONL line per sample when RAYWEAVE_SEED_VERDICTS
// is set: its path-independent index, the stage and key the evaluator reached,
// and (on the device path) the screen's own score. Two runs over one draw stream
// then join on index, which is the only way to see which *samples* one path
// rejects and the other accepts — the rejection tallies count different
// populations because the paths gate in a different order.
//
// It is a diagnostic for bounded draw counts (one line per sample, so a 100 M
// sample campaign would write hundreds of millions of lines); the seed_start and
// sweep_start events stay the loudest thing a normal run emits.
func dumpSeedVerdicts(base int, results []seedSampleResult, dev []*seedPassDevice) {
	if os.Getenv("RAYWEAVE_SEED_VERDICTS") == "" {
		return
	}
	for i := range results {
		r := results[i]
		ev := map[string]any{
			"event":     "verdict",
			"index":     base + i,
			"stage":     r.stage,
			"violation": r.violation,
		}
		if r.reason != "" {
			ev["key"] = seedGateName(r.reason)
			ev["reason"] = r.reason
		}
		if r.stage >= 4 {
			ev["score"] = r.cand.Score
		}
		if dev != nil && i < len(dev) && dev[i] != nil {
			ev["device_score"] = dev[i].score
		}
		emitLogEvent(ev)
	}
}

// savedSeedReject rebuilds the geometry the save writes and judges its
// outermost field with the same chief-ray gate the pass uses. The geometry is
// ctx.savedGeometry, i.e. the exact surfaces (sized apertures, opened rims) the
// save writes, so the verdict and the document cannot disagree.
func savedSeedReject(ctx *seedContext, opt *optimize.Optimizer, x []float64, cam *solvedCam) (string, savedLens) {
	// The solver never sizes a clear aperture; the saved document's diameters
	// come from the beam measured on the saved geometry, so the scored lens and
	// the written lens describe the same bundle. savedGeometry also sizes them
	// and repairs the rims, and returns the failing key when it cannot.
	lens := ctx.savedGeometry(opt, x, cam)
	if lens.why != "" {
		return lens.why, lens
	}
	geo, stopID := lens.geo, lens.stopID
	pm := ctx.pupilsAt(x)
	for ci := range ctx.configs {
		cfg := &ctx.configs[ci]
		surfaces := geo[cfg.ID]
		if len(surfaces) == 0 {
			return "no_geometry:" + cfg.ID, lens
		}
		// The rim is the element-to-element clearance at the shared clear
		// aperture, and it depends on the diameters just written: a wider clear
		// aperture moves the rim outward along a curved surface and lowers the
		// clearance, so it can only be judged here. This is `zoom`'s
		// min_rim_gap, measured through the same helper.
		if g := ctx.gateRim(cfg.ID, surfaces); g.failed() {
			return g.Reason, lens
		}
		fields := fieldDefsFromItems(cfg.Fields)
		outer := seedOutermostField(fields)
		if outer < 0 {
			continue
		}
		stop := cfg.StopSurface
		var pupil *types.ResolvedPupil
		if stopID > 0 {
			stop = stopID
		} else {
			pupil = pm.For(cfg.ID)
		}
		surface.Precompute(surfaces)
		results := chief.DetermineChiefRaysGridMode(
			types.System{Surfaces: surfaces, StopSurface: stop}, []types.FieldDef{fields[outer]},
			ctx.refSurface, beamRays, ctx.gc, ctx.pol, ctx.wavelength, false,
			ctx.gridType, nil, nil, nil, pupil, ctx.numRings, ctx.numSpokes, ctx.rayDefinition,
		)
		if len(results) == 0 {
			return fmt.Sprintf("chief:%s/%d", cfg.ID, outer), lens
		}
		r := results[0]
		if g := ctx.gateOutermostChief(cfg.ID, outer, fields[outer], r.ImageHeight, r.ChiefRayReached, r.FieldSolution.Resolved); g.failed() {
			return g.Reason, lens
		}
		h := math.Hypot(r.ImageHeight.X, r.ImageHeight.Y)
		if g := ctx.gateFieldImageHeight(cfg.ID, outer, fields[outer].ImageHeight, h, seedHeightTolerance); g.failed() {
			return g.Reason, lens
		}
		if r.SpotStats == nil {
			return fmt.Sprintf("field_lost:%s/%d", cfg.ID, outer), lens
		}
	}
	return "", lens
}

// applySavedApertures writes one config's saved clear diameters from the beam
// envelope measured on the saved geometry. A materialized stop with no
// measurable beam is a failed handover: the document cannot describe the
// bundle it would save. A document without a stop keeps its declared diameters
// when no beam could be measured.
func applySavedApertures(surfaces []types.Surface, heights map[int]float64, stopID int) bool {
	if len(heights) > 0 {
		applyBeamDiameters(surfaces, heights, stopID)
		return true
	}
	return stopID <= 0
}

// seedEdgeVars finds the active thickness variable that controls each edge
// surface. The edge surface is the element's front surface; its thickness
// variable is the element centre thickness.
func seedEdgeVars(oc *types.OptimizationConfig, vars []dls.VariableInfo, edgeSurfaces []int, enabled bool) []seedEdgeVar {
	if !enabled || oc == nil {
		return nil
	}
	// A shared thickness variable carries its surfaces in bindings, not in
	// VariableInfo.SurfaceID, so map every thickness binding to its name.
	nameOf := make(map[int]string)
	for i := range oc.SharedVariables {
		sv := &oc.SharedVariables[i]
		for _, b := range sv.Bindings {
			if b.Param == "thickness" {
				nameOf[b.ID] = sv.Name
			}
		}
	}
	for i := range oc.LocalVariables {
		lv := &oc.LocalVariables[i]
		if lv.Target.Param == "thickness" {
			nameOf[lv.Target.ID] = lv.Name
		}
	}
	var out []seedEdgeVar
	for _, sid := range edgeSurfaces {
		name := nameOf[sid]
		if name == "" {
			continue
		}
		for vi := range vars {
			if vars[vi].Name == name && vars[vi].Param == "thickness" && vars[vi].Max > vars[vi].Min {
				out = append(out, seedEdgeVar{surface: sid, idx: vi, min: vars[vi].Min, max: vars[vi].Max})
				break
			}
		}
	}
	return out
}

// repairThickness grows each edge-controlled element until its worst config
// edge meets the floor. The edge scales 1:1 with the centre thickness at a
// fixed clear aperture, so one pass is exact up to the variable bound; the cam
// and the other gates then see the grown geometry.
func (c *seedContext) repairThickness(opt *optimize.Optimizer, x []float64) {
	if len(c.edgeVars) == 0 {
		return
	}
	geo, _ := opt.FinalConfigs(x)
	for _, ev := range c.edgeVars {
		deficit := 0.0
		for ci := range c.configs {
			surfaces := geo[c.configs[ci].ID]
			if len(surfaces) == 0 {
				continue
			}
			op := types.ConstraintOperand{
				Kind: types.ConstraintInequalityLower, Measure: types.MeasureEdgeThickness,
				Surface: ev.surface, Lower: 0.1, Active: true,
			}
			edge := constraint.Evaluate(op, surfaces, 0, c.gc, 0, 1, c.configs[ci].StopSurface, 0, 0)
			if d := c.minEdge - edge; d > deficit {
				deficit = d
			}
		}
		if deficit <= 0 {
			continue
		}
		v := x[ev.idx] + deficit + 0.02
		if v > ev.max {
			v = ev.max
		}
		if v > x[ev.idx] {
			x[ev.idx] = v
		}
	}
}

// seedPupils is every config's entrance pupil as the seed traces it: the
// document's prepared pupil, with the sampled entrance-pupil position applied.
type seedPupils map[string]types.ResolvedPupil

// For returns the config's pupil (nil when the config has none).
func (p seedPupils) For(configID string) *types.ResolvedPupil {
	if rp, ok := p[configID]; ok {
		cp := rp
		return &cp
	}
	return nil
}

// declared reports whether the config's pupil is fixed by the document (a
// declared stop or entrance-pupil plane) rather than derived from the geometry.
func (p seedPupils) declared(configID string) bool {
	rp, ok := p[configID]
	return ok && rp.Mode != types.PupilModeDerived && rp.Diameter > 0
}

// seedPupilsFor resolves the entrance pupil of every config the seed scores.
// The optimizer's config inputs already carry the prepared pupil; a config
// without one is prepared here, so a caller that built its configs by hand
// still traces the same pupil the command would report.
func seedPupilsFor(input *types.Input, configs []optimize.ConfigInput, gc *glass.Catalog) seedPupils {
	out := make(seedPupils, len(configs))
	wl := effectiveReferenceWavelength(input.Chief)
	for i := range configs {
		if configs[i].Pupil != nil {
			out[configs[i].ID] = *configs[i].Pupil
			continue
		}
		for j := range input.Configs {
			if input.Configs[j].ID != configs[i].ID {
				continue
			}
			if rp, ok := preparePupilFor(input, &input.Configs[j], fieldDefsFromItems(configs[i].Fields), wl, gc); ok {
				out[configs[i].ID] = rp
			}
			break
		}
	}
	return out
}

// pupilsAt returns the per-config pupils with the sampled axial position on
// top. A sample without a pupil variable keeps the document's pupils.
func (c *seedContext) pupilsAt(x []float64) seedPupils {
	if c.pupilVar < 0 || c.pupilVar >= len(x) {
		return c.pupils
	}
	position := types.PupilZFromVariable(c.pupilParam, x[c.pupilVar])
	out := make(seedPupils, len(c.pupils))
	for id, rp := range c.pupils {
		rp.AxialPosition = position
		if rp.Mode == types.PupilModeDerived {
			rp.Mode = types.PupilModeEntrancePupilPosition
		}
		out[id] = rp
	}
	return out
}

// seedPupilVarIndex finds the sampled variable that drives the virtual
// entrance pupil position. A shared variable carries it in its bindings (there
// is no surface to target); a local one in its target.
func seedPupilVarIndex(oc *types.OptimizationConfig, vars []dls.VariableInfo) int {
	if oc == nil {
		return -1
	}
	// The document spells the target as `type: entrance_pupil, param:
	// axial_position`; the optimizer's VariableInfo normalises it to
	// `entrance_pupil_axial_position`. Both spellings have to match here, or
	// the variable is sampled but never applied (the pupil stays at the
	// document's value and the sampled dimension is inert).
	isPupil := func(typ, param string) bool {
		return param == "entrance_pupil_axial_position" || param == types.PupilVergenceParam ||
			(typ == "entrance_pupil" && (param == "axial_position" || param == "vergence"))
	}
	names := make(map[string]bool)
	for i := range oc.SharedVariables {
		sv := &oc.SharedVariables[i]
		for _, b := range sv.Bindings {
			// A shared binding has no type; "axial_position" is a pupil-model
			// parameter (no surface parameter has that name).
			if isPupil("", b.Param) || b.Param == "axial_position" {
				names[sv.Name] = true
			}
		}
	}
	for i := range oc.LocalVariables {
		lv := &oc.LocalVariables[i]
		if isPupil(lv.Target.Type, lv.Target.Param) {
			names[lv.Name] = true
		}
	}
	// A single-config document declares its variables in `variables`, not in
	// `local_variables`; the evaluator samples them the same way, so the pupil
	// variable must be found here too or the write-back leaves the sampled plane
	// out of the saved document.
	for i := range oc.Variables {
		v := &oc.Variables[i]
		if isPupil(v.Target.Type, v.Target.Param) {
			names[v.Name] = true
		}
	}
	for i := range vars {
		if names[vars[i].Name] && isPupil("", vars[i].Param) {
			return i
		}
	}
	return -1
}

// seedRayGate resolves which configs get the real-ray (field/throughput) gate.
// An empty list gates every config; a listed id restricts the gate to those
// configs, so a zoom can hold one end strict and leave the other to the cam.
func seedRayGate(ids []string, configs []optimize.ConfigInput) map[string]bool {
	out := make(map[string]bool, len(configs))
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	for ci := range configs {
		out[configs[ci].ID] = len(ids) == 0 || want[configs[ci].ID]
	}
	return out
}

// eflToleranceFor returns the relative EFL tolerance a config's gate applies.// A per-config override lets a zoom hold the end that sets its field strict
// and accept a wider miss at the other end; the base value covers the rest.
func (c *seedContext) eflToleranceFor(configID string) float64 {
	if v, ok := c.eflTolByConfig[configID]; ok {
		return v
	}
	return c.eflTol
}

// seedBFDRanges flattens the per-config back-focus windows for the gate.
func seedBFDRanges(m map[string]types.SeedBackFocusRange) map[string][2]float64 {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string][2]float64, len(m))
	for id, r := range m {
		if r.Max > r.Min {
			out[id] = [2]float64{r.Min, r.Max}
		}
	}
	return out
}

// fingerprintVector is the descriptor the clustering sees: the wide element
// powers, plus the wide config's internal air gaps when the fingerprint asks
// for them. A zoom shares its curvatures between positions, so the powers alone
// cannot separate one zoom from another; the airspace layout the cam solves can.
func (c *seedContext) fingerprintVector(powers []float64, geo map[string][]types.Surface) []float64 {
	if !c.fingerprintGaps || len(powers) == 0 || geo == nil {
		return powers
	}
	s := geo[c.wideConfig]
	if len(s) < 2 {
		return powers
	}
	out := make([]float64, 0, len(powers)+8)
	out = append(out, powers...)
	out = append(out, internalAirGaps(s)...)
	return out
}

// internalAirGaps lists the airspaces between elements: the object-side air and
// the back focus are not part of a zoom's airspace signature.
func internalAirGaps(surfaces []types.Surface) []float64 {
	var out []float64
	for i := 0; i+1 < len(surfaces); i++ {
		if !surfaces[i].Material.IsAir() || surfaces[i+1].Material.IsAir() {
			continue
		}
		out = append(out, surfaces[i].Thickness)
	}
	return out
}

func (c *seedContext) stopSurfaceOf(configID string) int {
	for i := range c.configs {
		if c.configs[i].ID == configID {
			return c.configs[i].StopSurface
		}
	}
	return 0
}

// repairParaxial solves the single config's EFL and places the image plane on
// the paraxial focus. It adjusts the curvature variable on repair.paraxial's
// gap_surface to hit the EFL target, then sets that same surface's thickness to
// the paraxial back focal distance (SecondPrincipalFocus) so the image plane
// coincides with the paraxial focus. For an image-plane airspace, BFD is
// independent of that thickness, so the two steps are decoupled; a few outer
// iterations cover the general case.
func (c *seedContext) repairParaxial(opt *optimize.Optimizer, x []float64) {
	if len(c.repairCurv) == 0 || c.repairGap < 0 {
		return
	}
	curvIdx := c.repairCurv[0]
	curv0 := x[curvIdx]
	curvMin, curvMax := -math.MaxFloat64, math.MaxFloat64
	if len(c.repairCurvMin) > 0 {
		curvMin, curvMax = c.repairCurvMin[0], c.repairCurvMax[0]
	}
	clampCurv := func(v float64) float64 {
		if v < curvMin {
			return curvMin
		}
		if v > curvMax {
			return curvMax
		}
		return v
	}
	curv := clampCurv(curv0)
	g := x[c.repairGap]

	evaluate := func() (efl, bfl float64, ok bool) {
		geo, _ := opt.FinalConfigs(x)
		surfaces := geo[c.configID]
		if len(surfaces) == 0 {
			return 0, 0, false
		}
		pr := paraxial.Compute(types.System{Surfaces: surfaces, StopSurface: c.stopSurfaceOf(c.configID)},
			c.wavelength, c.gc, c.objectHeight, nil)
		if math.IsNaN(pr.FocalLength) || math.IsInf(pr.FocalLength, 0) ||
			math.IsNaN(pr.SecondPrincipalFocus) || math.IsInf(pr.SecondPrincipalFocus, 0) {
			return 0, 0, false
		}
		return pr.FocalLength, pr.SecondPrincipalFocus, true
	}

	secant := func(f func(float64) (float64, bool), v0, step, target, tol float64) float64 {
		v1 := v0 + step
		f0, ok0 := f(v0)
		f1, ok1 := f(v1)
		if !ok0 || !ok1 {
			return v0
		}
		r0, r1 := f0-target, f1-target
		for k := 0; k < 6; k++ {
			if math.Abs(r1) < tol {
				break
			}
			den := r1 - r0
			if math.Abs(den) < 1e-12 {
				break
			}
			v2 := v1 - r1*(v1-v0)/den
			if math.Abs(v2-v1) < 1e-9*math.Max(1, math.Abs(v1)) {
				v1 = v2
				break
			}
			v0, v1 = v1, v2
			r0 = r1
			fv, ok := f(v1)
			if !ok {
				return v1
			}
			r1 = fv - target
		}
		return v1
	}

	for outer := 0; outer < c.repairIters; outer++ {
		x[curvIdx] = curv
		x[c.repairGap] = g
		efl0, bfl0, ok := evaluate()
		if !ok {
			break
		}
		if c.repairEFL != 0 && math.Abs((efl0-c.repairEFL)/c.repairEFL) > 1e-4 {
			step := curv * 1e-3
			if math.Abs(step) < 1e-6 {
				step = 1e-4
			}
			curv = clampCurv(secant(func(v float64) (float64, bool) {
				x[curvIdx] = clampCurv(v)
				efl, _, ok := evaluate()
				return efl, ok
			}, curv, step, c.repairEFL, 1e-4*math.Abs(c.repairEFL)))
			x[curvIdx] = curv
			_, bfl0, ok = evaluate()
			if !ok {
				break
			}
		}
		// Place the image plane on the paraxial focus.
		g = bfl0
		if g < c.repairGapMin {
			g = c.repairGapMin
		}
		if g > c.repairGapMax {
			g = c.repairGapMax
		}
		x[c.repairGap] = g

		efl1, bfl1, ok := evaluate()
		if !ok {
			break
		}
		eflOK := c.repairEFL == 0 || math.Abs((efl1-c.repairEFL)/c.repairEFL) < 1e-4
		bfdOK := math.Abs(bfl1-g) < 1e-3
		if eflOK && bfdOK {
			break
		}
	}
	x[curvIdx] = curv
	x[c.repairGap] = g
}

// stopDiameter returns the diameter of the surface with the given ID.
func stopDiameter(surfaces []types.Surface, id int) float64 {
	for i := range surfaces {
		if surfaces[i].ID == id {
			return surfaces[i].Diameter
		}
	}
	return 0
}

// seedFanField traces one field's chief ray and its upper/lower marginal ray
// and returns the spot RMS about the centroid of the three image points. The
// marginal radius is field.PupilFraction of the prescribed pupil (1 = the full
// pupil, 0.5 = the half-diameter field). ok is false when any of the three rays
// fails to reach the reference surface: a fan needs all three points, and a
// clipped marginal is a rejected sample rather than a two-point "spot".
func seedFanField(engine *ray.Engine, sys types.System, field types.FieldDef, configID string, pupil *types.ResolvedPupil, ctx *seedContext, idx map[types.Material]float64, outermost bool) (float64, types.ChiefRayResult, string, bool) {
	results := chief.DetermineChiefRaysGridMode(
		sys, []types.FieldDef{field}, ctx.refSurface, seedFanRays, ctx.gc, ctx.pol, ctx.wavelength,
		false, ctx.gridType, nil, nil, nil, pupil, ctx.numRings, ctx.numSpokes, ctx.rayDefinition,
	)
	if len(results) == 0 {
		return 0, types.ChiefRayResult{}, "unresolved", false
	}
	r := results[0]
	cr := types.ChiefRayResult{FieldAngle: r.FieldAngle, EntrancePupil: r.EntrancePupil, ImageHeight: r.ImageHeight}
	// An image-height field the system cannot form is returned as the closest
	// reachable field. Scoring that would silently measure a different field,
	// so the sample is rejected instead. At a fixed field angle the image
	// height scales with the EFL, so the allowance follows the config's EFL
	// tolerance: checking a fixed 0.5% here would silently re-impose a 0.5%
	// EFL gate on a config whose EFL tolerance is wider.
	if field.ImageHeight > 0 {
		h := math.Hypot(r.ImageHeight.X, r.ImageHeight.Y)
		tol := ctx.eflToleranceFor(configID)
		if tol <= 0 {
			tol = 0.005
		}
		if math.Abs(h-field.ImageHeight) > tol*field.ImageHeight {
			if os.Getenv("RAYWEAVE_SEED_DEBUG") != "" {
				fmt.Fprintf(os.Stderr, "fan: field h want %.3f got %.3f angle %.3f\n", field.ImageHeight, h, r.FieldAngle)
			}
			return 0, cr, "height", false
		}
		if outermost {
			if !r.ChiefRayReached || !r.FieldSolution.Resolved {
				return 0, cr, "chief", false
			}
			dx, dy := raymath.FieldAzimuth(field.Direction)
			if r.ImageHeight.X*dx+r.ImageHeight.Y*dy <= 0 {
				return 0, cr, "height_flip", false
			}
		}
	}
	if r.EntrancePupil == nil || len(r.ChiefRay.Path) == 0 {
		return 0, cr, "pupil", false
	}
	fraction := field.PupilFraction
	if fraction <= 0 {
		fraction = 1
	}
	radius := r.EntrancePupil.Radius * fraction * seedFanInset
	base := r.ChiefRay.Initial.Origin
	dir := r.ChiefRay.Initial.Direction

	var pts [3][2]float64
	for k, off := range [3]float64{0, radius, -radius} {
		rayIn := types.Ray{
			Wavelength: ctx.wavelength,
			Initial: types.RayState{
				Origin:    types.Vec3{X: base.X, Y: base.Y + off, Z: base.Z},
				Direction: dir,
			},
			Path:            r.ChiefRay.Path,
			Jones:           ctx.pol,
			IndexByMaterial: idx,
			// Record the surface that stopped a clipped ray, so the rejection
			// names it instead of reporting a bare "fan" failure.
			IncludeErrorSurfaces: true,
		}
		tr := engine.TraceRay(rayIn, sys.Surfaces, false)
		if tr.Error != "" {
			return 0, cr, fanClipReason(tr), false
		}
		x, y, found := 0.0, 0.0, false
		for _, sr := range tr.Surfaces {
			if sr.SurfaceID == ctx.refSurface {
				x, y, found = sr.Position.X, sr.Position.Y, true
			}
		}
		if !found && len(tr.Surfaces) > 0 {
			last := tr.Surfaces[len(tr.Surfaces)-1]
			x, y, found = last.Position.X, last.Position.Y, true
		}
		if !found {
			return 0, cr, "noref", false
		}
		pts[k] = [2]float64{x, y}
	}
	cx := (pts[0][0] + pts[1][0] + pts[2][0]) / 3
	cy := (pts[0][1] + pts[1][1] + pts[2][1]) / 3
	sum := 0.0
	for _, p := range pts {
		dx, dy := p[0]-cx, p[1]-cy
		sum += dx*dx + dy*dy
	}
	return math.Sqrt(sum / 3), cr, "", true
}

func seedSubset(x []float64, idx []int) []float64 {
	out := make([]float64, len(idx))
	for i, j := range idx {
		out[i] = x[j]
	}
	return out
}

func seedScatter(x0 []float64, idx []int, values []float64) []float64 {
	return seedScatterInto(make([]float64, len(x0)), x0, idx, values)
}

// seedScatterInto is seedScatter writing into a caller-owned vector, so a batch
// can reuse one full-length vector per sample instead of allocating tens of
// thousands per batch.
func seedScatterInto(out, x0 []float64, idx []int, values []float64) []float64 {
	out = out[:len(x0)]
	copy(out, x0)
	for i, j := range idx {
		out[j] = values[i]
	}
	return out
}

// seedConfigInputs is buildConfigInputs with optimize's single-config fallback:
// a document without active configs is one synthetic config.
func seedConfigInputs(input types.Input, gc *glass.Catalog) []optimize.ConfigInput {
	configs := buildConfigInputs(input, gc)
	if len(configs) > 0 {
		seedDefaultConfigWeights(configs)
		return configs
	}
	surfaces := firstConfigSurfaces(input)
	if len(surfaces) == 0 {
		return nil
	}
	stop := declaredStopSurface(&input)
	ratio, weight := minThroughputSettings(input, "")
	return []optimize.ConfigInput{{
		ID:                  "config1",
		Weight:              1.0,
		StopSurface:         stop,
		RefSurface:          chiefRefSurface(input),
		MinThroughputRatio:  ratio,
		MinThroughputWeight: weight,
		PupilZ:              computePupilZ(input, surfaces, gc),
		ReferenceWavelength: effectiveReferenceWavelength(input.Chief),
		Surfaces:            surfaces,
		Fields:              loadFields(input),
		Spectrum:            input.Spectrum,
		Constraints:         input.Optimization.Constraints,
		Pupil:               pupilModelForConfig(input),
		RayDefinition:       chiefRayDefinition(input),
		WavefrontReference:  input.Optimization.WavefrontReference,
	}}
}

// seedDefaultConfigWeights fills in the optimizer's implicit config weight.
// A document that leaves configs[].weight unset means 1 (the DLS normalises a
// zero weight to 1 when it averages the config merits), but the raw field is 0
// and the seed scores each config as weight x field weight x spot^2. Without
// this the score of every sample is 0, so a campaign cannot rank its seeds and
// best_score / --max-score are meaningless.
func seedDefaultConfigWeights(configs []optimize.ConfigInput) {
	for i := range configs {
		if configs[i].Weight <= 0 {
			configs[i].Weight = 1
		}
	}
}

// seedVariables converts single-config optimization.variables into local
// variables of the first config, exactly as optimize does.
func seedVariables(input types.Input, configs []optimize.ConfigInput) ([]types.SharedVariable, []types.LocalVariableDef) {
	if len(configs) == 1 && len(input.Optimization.SharedVariables) == 0 && len(input.Optimization.LocalVariables) == 0 {
		var local []types.LocalVariableDef
		for _, v := range input.Optimization.Variables {
			if !v.Active {
				continue
			}
			switch v.Target.Type {
			case "surface", "entrance_pupil":
				local = append(local, types.LocalVariableDef{
					Name: v.Name, Config: configs[0].ID, Target: v.Target,
					Min: v.Min, Max: v.Max, Active: true,
				})
			}
		}
		return nil, local
	}
	return input.Optimization.SharedVariables, input.Optimization.LocalVariables
}

// seedStopVariableIndices finds the per-config diameter variable that controls
// the stop, matched by name so the order of Variables() is not assumed.
//
// A document that already carries a physical stop declares the diameter the way
// the seed's own handover does: one shared variable bound across the positions
// (one iris). Both forms are read here, or the EPD repair silently never runs
// and the stop keeps whatever width the draw gave it.
func seedStopVariableIndices(oc *types.OptimizationConfig, vars []dls.VariableInfo, stopSurface int, soleConfig string) map[string]seedStopVar {
	out := make(map[string]seedStopVar)
	if oc == nil || stopSurface <= 0 {
		return out
	}
	for i := range oc.SharedVariables {
		sv := &oc.SharedVariables[i]
		if !sv.Active {
			continue
		}
		for _, b := range sv.Bindings {
			if b.Param != "diameter" || b.ID != stopSurface {
				continue
			}
			for vi := range vars {
				if vars[vi].Name == sv.Name {
					out[b.Config] = seedStopVar{idx: vi, min: sv.Min, max: sv.Max}
				}
			}
		}
	}
	for i := range oc.LocalVariables {
		lv := &oc.LocalVariables[i]
		if !lv.Active || lv.Target.Type != "surface" || lv.Target.Param != "diameter" || lv.Target.ID != stopSurface {
			continue
		}
		for vi := range vars {
			if vars[vi].Name == lv.Name {
				out[lv.Config] = seedStopVar{idx: vi, min: lv.Min, max: lv.Max}
			}
		}
	}
	// A single-config document declares optimization.variables, which the
	// command converts to local variables internally; scan those too or the
	// stop-diameter repair silently never runs on a prime lens.
	if soleConfig != "" {
		for i := range oc.Variables {
			v := &oc.Variables[i]
			if !v.Active || v.Target.Type != "surface" || v.Target.Param != "diameter" || v.Target.ID != stopSurface {
				continue
			}
			for vi := range vars {
				if vars[vi].Name == v.Name {
					out[soleConfig] = seedStopVar{idx: vi, min: v.Min, max: v.Max}
				}
			}
		}
	}
	return out
}

// seedDrawConfig enforces the document rules of a seed run and returns the
// drawn config: config 0, the wide end. There is no "which config is drawn"
// option — sampling is only meaningful on the short position, because every
// other position is derived from it by the cam.
//
//  1. config 0 is active and has the smallest |EFL| target among the active
//     configs (a tie is allowed);
//  2. with two or more active configs, every other config is a cam target
//     whose EFL agrees with its own efl constraint, and config 0 is not a cam
//     target (its airspaces are sampled, not solved).
func seedDrawConfig(input *types.Input, configs []optimize.ConfigInput, eflTargets, eflConstraints, camTargets map[string]float64) (string, error) {
	if len(configs) == 0 {
		return "", fmt.Errorf("no active config found")
	}
	draw := configs[0].ID
	if len(input.Configs) > 0 {
		c0 := input.Configs[0]
		if !c0.Active {
			return "", fmt.Errorf("configs[0] (%q) must be active: seed draws config 0 and derives every other position with the cam", c0.ID)
		}
		if c0.ID != draw {
			return "", fmt.Errorf("configs[0] (%q) is not the first active config %q", c0.ID, draw)
		}
	}
	if len(configs) < 2 {
		return draw, nil
	}
	drawEFL := eflTargets[draw]
	if drawEFL <= 0 {
		return "", fmt.Errorf("configs[0] (%q) needs an EFL target (an efl constraint) so the closing curvature has a focal length to reach", draw)
	}
	for i := 1; i < len(configs); i++ {
		if t := eflTargets[configs[i].ID]; t > 0 && math.Abs(t) < math.Abs(drawEFL) {
			return "", fmt.Errorf("configs[0] (%q, |EFL| %.4g mm) must be the wide end: %q has a shorter |EFL| (%.4g mm)",
				draw, math.Abs(drawEFL), configs[i].ID, math.Abs(t))
		}
	}
	if _, ok := camTargets[draw]; ok {
		return "", fmt.Errorf("cam.targets must not name the drawn config %q: its airspaces are sampled, not solved", draw)
	}
	for i := 1; i < len(configs); i++ {
		id := configs[i].ID
		cam := camTargets[id]
		if cam <= 0 {
			return "", fmt.Errorf("config %q is not the drawn config, so it must be a cam target (cam.targets with an efl)", id)
		}
		if t := eflConstraints[id]; t > 0 && math.Abs(t-cam) > 1e-6*math.Abs(t) {
			return "", fmt.Errorf("config %q: cam.targets efl %.6g mm disagrees with its efl constraint %.6g mm", id, cam, t)
		}
	}
	return draw, nil
}

// seedCamTargetEFLs reads the cam targeting from the document without the full
// cam setup, so the document rules can be checked before any solve.
func seedCamTargetEFLs(input *types.Input) map[string]float64 {
	out := make(map[string]float64)
	if input.Cam == nil {
		return out
	}
	for _, t := range input.Cam.Targets {
		if t.EFL > 0 {
			out[t.Config] = t.EFL
		}
	}
	return out
}

// buildSeedCandidate measures one kept seed on the lens the save writes: its
// metrics, variable values, element powers and whether it is usable. It writes
// nothing; the caller decides which seeds to save, so the file and the record
// set are the same seeds.
func buildSeedCandidate(input types.Input, vars []dls.VariableInfo, ctx *seedContext, cand seed.Candidate, position, label int, membership, outlier float64, lens savedLens) types.SeedCandidate {
	m := types.SeedCandidate{
		Index:        position,
		SampleIndex:  cand.Index,
		Score:        cand.Score,
		Cluster:      label,
		Membership:   membership,
		Outlier:      outlier,
		PowerPattern: cand.Pattern,
		MaxSpotRMS:   cand.MaxSpot,
	}
	for j := range vars {
		if j >= len(cand.X) {
			break
		}
		m.Variables = append(m.Variables, types.SeedVariable{
			Name: vars[j].Name, Param: vars[j].Param, Surface: vars[j].SurfaceID, Value: cand.X[j],
		})
	}
	// The candidate's metrics and its thin-edge warning describe the lens that is
	// written (sized apertures, repaired rims), not the one the pass scored: the
	// numbers a handover carries have to be the saved lens's own.
	geo, stopID := lens.geo, lens.stopID
	m.MinEdgeThickness, m.MinEdgeConfig, m.MinEdgeSurface = lens.edge, lens.edgeConfig, lens.edgeSurface
	m.MinVignetting, m.MinVignettingConfig, m.MinVignettingField = lens.vignetting, lens.vignettingConfig, lens.vignettingField
	// The saved stop can differ from the one the pass gated (a single-config
	// seed materializes it only here), so the reported pattern is recomputed
	// from the geometry that is actually written.
	if len(m.ElementPowers) == 0 {
		if s := geo[ctx.wideConfig]; len(s) > 0 {
			m.ElementPowers = paraxial.ElementPowers(s, ctx.wavelength, ctx.gc)
		}
	}
	if ctx.wideConfig != "" {
		m.PowerPattern = seed.PatternWithStop(m.ElementPowers, ctx.stopPatternGap(geo, stopID))
	}
	for ci := range input.Configs {
		cfg := input.Configs[ci]
		surfaces := geo[cfg.ID]
		if len(surfaces) == 0 {
			continue
		}
		stop := ctx.stopSurfaceOf(cfg.ID)
		if stopID > 0 {
			stop = stopID
		} else {
			if len(cfg.RayPaths) > 0 && cfg.RayPaths[0].StopSurface > 0 {
				stop = cfg.RayPaths[0].StopSurface
			}
		}
		if stopID > 0 {
			m.StopSurface = stopID
		}
		pr := paraxial.Compute(types.System{Surfaces: surfaces, StopSurface: stop}, ctx.wavelength, ctx.gc, 0, nil)
		efl := math.Abs(pr.FocalLength)
		eflTarget := ctx.eflTargets[cfg.ID]
		epdTarget := ctx.epdTargets[cfg.ID]
		eflResidual, epdResidual := 0.0, 0.0
		if eflTarget > 0 {
			eflResidual = efl - eflTarget
		}
		if epdTarget > 0 {
			epdResidual = pr.EntrancePupilDiameter - epdTarget
		}
		m.EFL = append(m.EFL, types.SeedMetric{Config: cfg.ID, Value: efl, Target: eflTarget, Residual: eflResidual})
		m.EPD = append(m.EPD, types.SeedMetric{Config: cfg.ID, Value: pr.EntrancePupilDiameter, Target: epdTarget, Residual: epdResidual})
		if ctx.backFocus > 0 {
			m.BFD = append(m.BFD, types.SeedMetric{
				Config: cfg.ID, Value: pr.SecondPrincipalFocus,
				Target: ctx.backFocus, Residual: pr.SecondPrincipalFocus - ctx.backFocus,
			})
		}
		m.Track = append(m.Track, types.SeedMetric{Config: cfg.ID, Value: pr.TotalTrack})
		if cfg.ID == ctx.wideConfig {
			if len(m.ElementPowers) == 0 {
				m.ElementPowers = paraxial.ElementPowers(surfaces, ctx.wavelength, ctx.gc)
			}
			// The gaps are what a zoom's fingerprint adds to the powers.
			m.WideGaps = internalAirGaps(surfaces)
		}
	}
	if m.StopSurface > 0 {
		for ci := range input.Configs {
			for _, s := range geo[input.Configs[ci].ID] {
				if s.ID == m.StopSurface {
					m.StopDiameter = s.Diameter
					break
				}
			}
		}
	}
	m.Usable, m.Why = ctx.seedUsable(lens)
	return m
}

// seedRecordOf is the compact record of one usable seed: the metrics the save
// measured, the fingerprint a campaign clusters on, and the variable vector a
// reader needs to rebuild the lens. Chunk stays 0 here; a sweep stamps it with
// the chunk's global number.
func seedRecordOf(cand seed.Candidate, m types.SeedCandidate, lens savedLens, ctx *seedContext) types.SeedRecord {
	at := func(config string, id int) string {
		if config == "" {
			return ""
		}
		return fmt.Sprintf("%s/%d", config, id)
	}
	return types.SeedRecord{
		SampleIndex:  m.SampleIndex,
		ChunkIndex:   m.Index,
		Score:        m.Score,
		MaxSpot:      m.MaxSpotRMS,
		Pattern:      m.PowerPattern,
		Edge:         m.MinEdgeThickness,
		EdgeAt:       at(m.MinEdgeConfig, m.MinEdgeSurface),
		Vig:          m.MinVignetting,
		VigAt:        at(m.MinVignettingConfig, m.MinVignettingField),
		Rim:          lens.rim,
		RimAt:        at(lens.rimConfig, lens.rimSurface),
		StopSurface:  m.StopSurface,
		StopDiameter: m.StopDiameter,
		Powers:       append([]float64(nil), m.ElementPowers...),
		Gaps:         append([]float64(nil), m.WideGaps...),
		X:            append([]float64(nil), cand.X...),
		Pupil:        seedRecordPupil(ctx, cand.X),
		SavedSpot:    lens.spot,
		Lenses:       seedRecordLenses(lens),
		Glasses:      append([]types.Glass(nil), lens.glasses...),
		File:         m.File,
	}
}

// seedRecordPupil is the entrance-pupil plane the sample put on the document,
// in mm (0 when the document has no pupil variable: the stop's plane is then
// the iris and the value is irrelevant).
func seedRecordPupil(ctx *seedContext, x []float64) float64 {
	if ctx == nil || ctx.pupilVar < 0 || ctx.pupilVar >= len(x) {
		return 0
	}
	return types.PupilZFromVariable(ctx.pupilParam, x[ctx.pupilVar])
}

// seedRecordLenses is the saved geometry in the record's compact form, configs
// in a stable order. It is what lets a reader rebuild the seed without the
// saved file: the surfaces are the sized, cam-solved ones the save wrote.
func seedRecordLenses(lens savedLens) []types.SeedLens {
	ids := make([]string, 0, len(lens.geo))
	for id := range lens.geo {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]types.SeedLens, 0, len(ids))
	for _, id := range ids {
		surfaces := lens.geo[id]
		ss := make([]types.SeedSurface, 0, len(surfaces))
		for _, s := range surfaces {
			ss = append(ss, types.SeedSurface{
				ID: s.ID, Type: s.Type, Curvature: s.Curvature, Thickness: s.Thickness,
				Diameter: s.Diameter, Conic: s.Conic,
				Key: s.Material.Key, ND: s.Material.ND, VD: s.Material.VD,
				Stop: s.Role == "stop",
			})
		}
		out = append(out, types.SeedLens{Config: id, Surfaces: ss})
	}
	return out
}

// applySeedPupil writes the sampled entrance-pupil plane into the document. It
// is a variable, not part of the surfaces, so it has no other write-back path;
// without it a saved seed would carry the document's plane and describe a
// different lens from the one that was scored.
func applySeedPupil(input *types.Input, ctx *seedContext, x []float64) {
	if ctx == nil || ctx.pupilVar < 0 || ctx.pupilVar >= len(x) {
		return
	}
	setEntrancePupilPosition(input, types.PupilZFromVariable(ctx.pupilParam, x[ctx.pupilVar]))
}

// saveBeamPupil is the pupil the saved document will carry: the sample's
// entrance pupil, or nil once a physical stop was materialized (applySeedStop
// rewrites chief.pupil to aperture_stop, and the grid then uses the stop). The
// beam is measured with exactly this pupil, or the sized diameters describe a
// different bundle from the one the saved document traces.
func saveBeamPupil(ctx *seedContext, x []float64, stopID int) seedPupils {
	if stopID > 0 {
		return nil
	}
	return ctx.pupilsAt(x)
}

// sharedBeam folds the per-config beam envelopes into one keyed by surface,
// taking the largest height any position needs.
func sharedBeam(beam map[string]map[int]float64) map[int]float64 {
	out := make(map[int]float64, len(beam))
	for _, m := range beam {
		for id, h := range m {
			if h > out[id] {
				out[id] = h
			}
		}
	}
	return out
}

// savedGeometry builds the geometry the save writes: the candidate's surfaces
// with the stop materialized and the cam solved, the clear diameters sized from
// the saved beam, and the element gaps opened where the sized rims would touch.
// Both the save's verdict (savedSeedReject) and the document
// (applySeedCandidate, saveSeedCandidate) go through here, so the lens that is
// judged is the lens that is written.
//
// savedLens is the geometry a save writes, plus the measurements the report
// needs: the stop it materialized, the tightest glass edge at the sized
// diameters, and (when the lens cannot be saved) the gate key that says why.
type savedLens struct {
	geo     map[string][]types.Surface
	glasses []types.Glass
	stopID  int
	why     string
	// edge is the tightest glass edge at the clear-aperture rims the save wrote
	// (mm), with the config and element front surface that carry it. The seed
	// does not gate on it: a thin edge is reported and the start is saved,
	// because the next stage may thicken the element (the thickness is design
	// freedom), while the rim gate has no such freedom (an air gap either exists
	// or the elements collide).
	edge        float64
	edgeConfig  string
	edgeSurface int
	// vignetting is the smallest prescribed-pupil survival the written lens
	// delivers, measured with the real stop and the sized diameters (clipping
	// on, as `zoom` reports it). The seed warns below gates.vignetting.min and
	// saves anyway: the aperture is design freedom for the next stage.
	vignetting       float64
	vignettingConfig string
	vignettingField  int
	// rim is the smallest element-to-element clearance at the shared clear
	// aperture, in mm, with the config and front surface that carry it. It is
	// the number zoom reports as min_rim_gap and the one the save gates: a rim
	// cannot be opened by the next stage without moving glass.
	rim        float64
	rimConfig  string
	rimSurface int
	// spot is the worst field RMS of the grid the survival was measured on: the
	// written lens, at the saved stop and the sized apertures. It ranks a
	// campaign better than the coarse pre-save score, at no extra trace.
	spot float64
	// fieldFail names a config/field whose declared image height the written
	// lens cannot form (a zoom position that resolves the widest field but not
	// an intermediate one). The save filter checks only the outermost field, so
	// this is what separates a usable start from one zoom refuses.
	fieldFail string
}

// savedGeometry builds the lens the save writes and measures it. The reason a
// lens cannot be saved is a `beam:`/`rim:` key, the same keys the gates report.
func (c *seedContext) savedGeometry(opt *optimize.Optimizer, x []float64, cam *solvedCam) savedLens {
	geo, glasses, stopID := c.candidateSurfaces(opt, x, cam)
	// The saved lens is rebuilt from the optimised geometry, so any
	// computed_diameter report carried by the template is stale. The seed
	// writes fixed diameters from the saved beam instead (applyBeamDiameters).
	for id := range geo {
		for i := range geo[id] {
			geo[id][i].ComputedDiameter = 0
		}
	}
	// A zoom shares one piece of glass: size every config from the wide
	// position's beam so no surface gets a per-config diameter.
	shared := c.savedApertureHeights(geo, stopID, x)
	for ci := range c.configs {
		id := c.configs[ci].ID
		s, ok := geo[id]
		if !ok {
			continue
		}
		// A materialized stop with no measurable beam is a failed handover: the
		// document cannot describe the bundle it would save.
		if !applySavedApertures(s, shared, stopID) {
			return savedLens{stopID: stopID, why: "beam:" + id}
		}
	}
	lens := savedLens{geo: geo, glasses: glasses, stopID: stopID}
	// The sized diameter is generous by construction (the beam plus 20 % plus
	// 1 mm), and that generosity costs glass at the rim: a strongly curved
	// element loses most of its centre thickness there. Bring the aperture back
	// to what the beam needs, which is also the smallest aperture that still
	// passes the bundle the seed scored.
	c.shrinkAperturesForEdge(geo, shared, stopID)
	if why := c.repairRim(geo); why != "" {
		lens.why = why
		return lens
	}
	lens.edge, lens.edgeConfig, lens.edgeSurface = c.savedEdge(geo, stopID)
	lens.rim, lens.rimConfig, lens.rimSurface = c.savedRim(geo)
	lens.vignetting, lens.vignettingConfig, lens.vignettingField, lens.fieldFail, lens.spot = c.savedVignetting(geo, stopID, x)
	return lens
}

// savedRim is the tightest declared element-to-element clearance at the clear
// apertures the save wrote: the number zoom reports as min_rim_gap and the one
// the document's rim floor gates.
func (c *seedContext) savedRim(geo map[string][]types.Surface) (float64, string, int) {
	best, config, surface := 0.0, "", 0
	for ci := range c.configs {
		id := c.configs[ci].ID
		gap, surf := constraint.MinRimGap(geo[id], c.gc)
		if surf == 0 {
			continue
		}
		if config == "" || gap < best {
			best, config, surface = gap, id, surf
		}
	}
	return best, config, surface
}

// seedUsable decides whether the written lens is a start the next stage can
// use: the document's own floors, measured on the geometry the save writes.
// The mid-pipeline evaluation cannot answer this (it does not clip apertures
// and does not size the diameters), and the save itself only gates the rim: a
// thin edge and a clipped field are design freedom for the next stage, but they
// are not a usable start, so a sweep records them separately.
func (c *seedContext) seedUsable(lens savedLens) (bool, string) {
	if lens.why != "" {
		return false, seedRejectKey(lens.why)
	}
	if lens.fieldFail != "" {
		return false, "field"
	}
	if c.minRim > 0 && lens.rim > 0 && lens.rim < c.minRim {
		return false, "rim"
	}
	// 0 means "not measured" (a document without an element edge).
	if c.minEdge > 0 && lens.edge != 0 && lens.edge < c.minEdge {
		return false, "edge"
	}
	if c.minVignetting > 0 && lens.vignetting < c.minVignetting {
		return false, "vignetting"
	}
	return true, ""
}

// seedRejectKey is the gate family of a save rejection ("rim:wide/2" -> "rim"),
// so a campaign can tally why seeds were dropped without keeping them.
func seedRejectKey(reason string) string {
	if i := strings.IndexByte(reason, ':'); i > 0 {
		return reason[:i]
	}
	return reason
}

// savedVignetting measures the prescribed-pupil survival the written lens
// delivers: the real stop, the sized diameters, the document's own grid — the
// number `zoom` reports per field and the one a later stage would see. The
// mid-pipeline evaluation does not clip apertures (the device kernel has none),
// so this is the only place the loss is measured.
func (c *seedContext) savedVignetting(geo map[string][]types.Surface, stopID int, x []float64) (float64, string, int, string, float64) {
	rays := c.coarseRays
	if rays < 64 {
		rays = 64
	}
	pm := saveBeamPupil(c, x, stopID)
	best, config, field, fieldFail := 1.0, "", 0, ""
	worstSpot := 0.0
	for ci := range c.configs {
		cfg := &c.configs[ci]
		surfaces := geo[cfg.ID]
		if len(surfaces) == 0 {
			continue
		}
		stop := cfg.StopSurface
		if stopID > 0 {
			stop = stopID
		}
		surface.Precompute(surfaces)
		fields := fieldDefsFromItems(cfg.Fields)
		if len(fields) == 0 {
			continue
		}
		var pupil *types.ResolvedPupil
		if pm != nil {
			pupil = pm.For(cfg.ID)
		}
		results := chief.DetermineChiefRaysGridMode(
			types.System{Surfaces: surfaces, StopSurface: stop}, fields, c.refSurface, rays, c.gc, c.pol, c.wavelength,
			false, c.gridType, nil, nil, nil, pupil, c.numRings, c.numSpokes, c.rayDefinition,
		)
		for fi := range results {
			if results[fi].PrescribedTotal <= 0 {
				continue
			}
			ratio := float64(results[fi].PrescribedTraced) / float64(results[fi].PrescribedTotal)
			if ratio < best {
				best, config, field = ratio, cfg.ID, fi
			}
			if st := results[fi].SpotStats; st != nil && st.RMS_R > worstSpot {
				worstSpot = st.RMS_R
			}
			// Every field, not only the outermost one: a zoom position can
			// resolve the widest field and still fail an intermediate one, and
			// zoom refuses the document for it.
			if fieldFail == "" && fi < len(fields) && fields[fi].ImageHeight > 0 {
				h := math.Hypot(results[fi].ImageHeight.X, results[fi].ImageHeight.Y)
				if g := c.gateFieldImageHeight(cfg.ID, fi, fields[fi].ImageHeight, h, seedHeightTolerance); g.failed() {
					fieldFail = g.Reason
				}
			}
		}
	}
	return best, config, field, fieldFail, worstSpot
}

// edgeShrinkMargin is how much more than the measured beam an aperture keeps when
// the glass edge forces it down. The beam is sampled on a finite grid, so the
// saved document's own grid must not clip it; the peak clearance sizing adds is
// not affordable for every element, and this margin is the smallest that keeps
// the grid inside.
const edgeShrinkMargin = 1.02

// shrinkAperturesForEdge lowers an element's clear diameter until its glass edge
// reaches the floor, never below the beam it has to pass. It is the cheap repair
// for the save-time edge measurement: an aperture does not enter the first order
// (no EFL change, no cam re-solve) and a smaller rim has more glass, and it can
// only raise the neighbouring air clearances, so the rim gate is unaffected.
//
// A lens whose edge is still short at the beam keeps its diameters and is
// reported (the save warns); the next stage can thicken the element.
func (c *seedContext) shrinkAperturesForEdge(geo map[string][]types.Surface, beam map[int]float64, stopID int) {
	if c.minEdge <= 0 {
		return
	}
	for ci := range c.configs {
		cfg := &c.configs[ci]
		surfaces := geo[cfg.ID]
		if len(surfaces) < 2 {
			continue
		}
		for i := 0; i+1 < len(surfaces); i++ {
			front, back := &surfaces[i], &surfaces[i+1]
			if front.Material.IsAir() || front.ID == stopID || back.ID == stopID {
				continue
			}
			edgeAt := func(r float64) float64 {
				return front.Thickness + constraint.Sagitta(back.Curvature, r) - constraint.Sagitta(front.Curvature, r)
			}
			// The beam this element has to pass: the larger of its two surfaces'
			// measured extents, with the sizing's finite-grid margin.
			beamR := math.Max(beam[front.ID], beam[back.ID]) * edgeShrinkMargin
			if beamR <= 0 {
				continue
			}
			rNow := math.Min(front.Diameter, back.Diameter) / 2
			if rNow <= 0 || edgeAt(rNow) >= c.minEdge || beamR >= rNow {
				continue // nothing to gain, or the beam already fills the rim
			}
			// Bisect the radius that meets the floor between the beam bound and
			// the current rim. edgeAt falls as r grows for a normal element; if
			// the floor is met at the beam already, take the beam.
			lo, hi := beamR, rNow
			if edgeAt(lo) < c.minEdge {
				continue // the beam itself needs more glass than the element has
			}
			for it := 0; it < 24; it++ {
				mid := (lo + hi) / 2
				if edgeAt(mid) >= c.minEdge {
					lo = mid
				} else {
					hi = mid
				}
			}
			d := 2 * lo
			if d < front.Diameter {
				front.Diameter = d
			}
			if d < back.Diameter {
				back.Diameter = d
			}
		}
	}
}

// savedEdge returns the tightest glass edge of the saved geometry: every
// element is measured at its own sized clear-aperture rim, which is the part a
// grinder gets (the edge a lens has at the diameter the document states).
func (c *seedContext) savedEdge(geo map[string][]types.Surface, stopID int) (float64, string, int) {
	best, config, surface := 0.0, "", 0
	for ci := range c.configs {
		cfg := &c.configs[ci]
		surfaces := geo[cfg.ID]
		if len(surfaces) == 0 {
			continue
		}
		stop := cfg.StopSurface
		if stopID > 0 {
			stop = stopID
		}
		thickness, at := constraint.MinEdgeThickness(surfaces, c.gc, stop, 0)
		if surface == 0 || thickness < best {
			best, config, surface = thickness, cfg.ID, at
		}
	}
	return best, config, surface
}

// warnVignetting reports a saved lens whose field the written apertures clip
// more than gates.vignetting.min allows. The seed saves it: the aperture is
// design freedom for the next stage, and the number travels with the candidate.
func warnVignetting(ctx *seedContext, lens savedLens, artifact string) {
	if ctx.minVignetting <= 0 || lens.why != "" || lens.vignettingConfig == "" || lens.vignetting >= ctx.minVignetting {
		return
	}
	errOut("Warning: seed %s: vignetting %.3f at %s/%d is below gates.vignetting.min %.3f (saved anyway)",
		artifact, lens.vignetting, lens.vignettingConfig, lens.vignettingField, ctx.minVignetting)
}

// warnThinEdge reports a saved lens whose glass edge is below the floor. The
// seed saves it (the thickness is design freedom for the next stage) but the
// number goes into the candidate record and the campaign log, so a handover can
// be selected and validated on it.
func warnThinEdge(ctx *seedContext, lens savedLens, artifact string) {
	if ctx.minEdge <= 0 || lens.why != "" || lens.edgeConfig == "" || lens.edge >= ctx.minEdge {
		return
	}
	errOut("Warning: seed %s: glass edge %.3f mm at %s/%d is below gates.edge.min %.3f mm (saved anyway)",
		artifact, lens.edge, lens.edgeConfig, lens.edgeSurface, ctx.minEdge)
}

// applySeedCandidate writes one candidate's prescription (with the cam solve
// and the sized apertures) into the output document.
func applySeedCandidate(input *types.Input, x []float64, lens savedLens, ctx *seedContext) {
	applySeedPupil(input, ctx, x)
	// The same geometry the verdict judged: sized apertures and opened rims.
	if lens.why != "" {
		// the save walk rejected every seed that cannot be saved, so this is
		// a bug rather than a data condition; refuse to write a document whose
		// surfaces do not match the verdict instead of saving an unjudged lens.
		errExitf("Error: seed save: %s", lens.why)
	}
	warnThinEdge(ctx, lens, "document")
	warnVignetting(ctx, lens, "document")
	geo, glasses, stopID := lens.geo, lens.glasses, lens.stopID
	for i := range input.Configs {
		id := input.Configs[i].ID
		if s, ok := geo[id]; ok {
			input.Configs[i].Surfaces = s
		}
	}
	applySeedStop(input, stopID)
	seedHandover(input, ctx, geo)
	if len(glasses) > 0 && input.GlassCatalog != nil {
		input.GlassCatalog.Entries = append(input.GlassCatalog.Entries, glasses...)
	}
}

// saveSeedCandidate writes one candidate as a pipeline-compatible input file:
// YAML, or an SVG that embeds the same document when path ends in .svg.
func saveSeedCandidate(input types.Input, x []float64, path string, lens savedLens, ctx *seedContext) {
	clone := input
	clone.Configs = make([]types.Config, len(input.Configs))
	copy(clone.Configs, input.Configs)
	// The chief block is shared by the shallow copy; the pupil write-back must
	// not leak into the caller's document.
	if clone.Chief != nil {
		chief := *clone.Chief
		if chief.Pupil != nil {
			p := *chief.Pupil
			if p.AxialPosition != nil {
				z := *p.AxialPosition
				p.AxialPosition = &z
			}
			chief.Pupil = &p
		}
		clone.Chief = &chief
	}
	applySeedPupil(&clone, ctx, x)
	if lens.why != "" {
		errExitf("Error: seed save %s: %s", path, lens.why)
	}
	warnThinEdge(ctx, lens, path)
	warnVignetting(ctx, lens, path)
	geo, glasses, stopID := lens.geo, lens.glasses, lens.stopID
	if ctx.stopEnabled && stopID <= 0 {
		errOut("Warning: seed save %s: could not materialize a physical stop; saving with entrance pupil (no stop marker in SVG)", path)
	}
	for i := range clone.Configs {
		id := clone.Configs[i].ID
		if s, ok := geo[id]; ok {
			clone.Configs[i].Surfaces = s
		}
	}
	// Keep the entrance-pupil form for ray rendering: a materialized stop can
	// make chief/marginal resolution fail while the sampled pupil still traces.
	var rayFallback *types.Input
	if stopID > 0 && clone.Chief != nil && clone.Chief.Pupil != nil && clone.Chief.Pupil.Mode == types.PupilModeEntrancePupilPosition {
		fb := clone
		c := *fb.Chief
		p := *c.Pupil
		if p.AxialPosition != nil {
			z := *p.AxialPosition
			p.AxialPosition = &z
		}
		c.Pupil = &p
		fb.Chief = &c
		rayFallback = &fb
	}
	applySeedStop(&clone, stopID)
	// The handover rewrites the variable set; it must not touch the caller's
	// document (the stdout candidate is built from it).
	if clone.Optimization != nil {
		o := *clone.Optimization
		o.SharedVariables = append([]types.SharedVariable{}, clone.Optimization.SharedVariables...)
		o.LocalVariables = append([]types.LocalVariableDef{}, clone.Optimization.LocalVariables...)
		clone.Optimization = &o
	}
	seedHandover(&clone, ctx, geo)
	if len(glasses) > 0 && clone.GlassCatalog != nil {
		clone.GlassCatalog.Entries = append(clone.GlassCatalog.Entries, glasses...)
	}
	withOutputMetadata(&clone, "seed", subcmdArgs())
	data, err := yaml.Marshal(clone)
	if err != nil {
		errExitf("Error marshaling seed candidate %s: %v", path, err)
	}
	if strings.EqualFold(filepath.Ext(path), ".svg") {
		gcForSVG := ctx.gc
		if gcForSVG != nil {
			gcForSVG = catalogView(gcForSVG, glasses)
		}
		data, err = seedSVG(data, &clone, rayFallback, gcForSVG, path)
		if err != nil {
			errExitf("Error rendering seed candidate %s: %v", path, err)
		}
	}
	if err := writeFileAtomic(path, data); err != nil {
		errExitf("Error writing seed candidate %s: %v", path, err)
	}
}

// seedSVG wraps a saved seed in an SVG with marginal rays, matching the
// escape --save .svg files. A build failure is not a reason to lose the seed:
// the cross-section fallback still embeds the document.
func seedSVG(docYAML []byte, input *types.Input, rayFallback *types.Input, gc *glass.Catalog, path string) ([]byte, error) {
	if gc == nil {
		return renderMinimumSVGPlain(*input, docYAML)
	}
	data, err := renderMinimumSVGWithFallback(*input, rayFallback, docYAML, gc)
	if err == nil {
		return data, nil
	}
	errOut("Warning: seed save %s: SVG render failed (%v); saving cross-section without rays", path, err)
	return renderMinimumSVGPlain(*input, docYAML)
}

// resolveSeedConfig applies the CLI overrides (CLI wins) and returns the
// effective settings. Every group is filled, so the search reads the settings
// without nil checks; built-in defaults stay out of the document, because only
// the flags actually given are written back by opts.WriteBack.
func resolveSeedConfig(input *types.Input, o *clispec.Options) types.SeedConfig {
	sc := types.SeedConfig{}
	if input.Optimization != nil && input.Optimization.Seed != nil {
		sc = *input.Optimization.Seed
	}

	score := types.SeedScoreConfig{}
	if sc.Score != nil {
		score = *sc.Score
	}
	score.Mode = seedString(o, "score", score.Mode, "grid")
	score.GridRays = seedInt(o, "grid-rays", score.GridRays, 16)
	sc.Score = &score

	repair := types.SeedRepairConfig{}
	if sc.Repair != nil {
		repair = *sc.Repair
	}
	repair.CloseCurvature = seedInt(o, "close-curvature", repair.CloseCurvature, 0)
	stopCfg := types.SeedStopConfig{}
	if repair.Stop != nil {
		stopCfg = *repair.Stop
	}
	if o.Set("stop-materialize") {
		v, _, err := o.BoolString("stop-materialize")
		if err != nil {
			errExitf("Error: %v", err)
		}
		stopCfg.Materialize = &v
	}
	stopCfg.Place = seedString(o, "stop-place", stopCfg.Place, "pupil")
	stopCfg.Anchor = seedString(o, "stop-anchor", stopCfg.Anchor, "rear")
	stopCfg.Surface = seedInt(o, "stop-surface", stopCfg.Surface, 0)
	stopCfg.Fraction = seedFloat(o, "stop-fraction", stopCfg.Fraction, 0.5)
	repair.Stop = &stopCfg
	pr := types.SeedParaxialRepairConfig{}
	if repair.Paraxial != nil {
		pr = *repair.Paraxial
	}
	if o.Set("paraxial-repair") {
		v, _, err := o.BoolString("paraxial-repair")
		if err != nil {
			errExitf("Error: %v", err)
		}
		pr.Enabled = v
	}
	pr.GapSurface = seedInt(o, "repair-gap", pr.GapSurface, 0)
	pr.Iterations = seedInt(o, "repair-iterations", pr.Iterations, 3)
	repair.Paraxial = &pr
	if o.Set("thickness-repair") {
		repair.Thickness = o.Bool("thickness-repair")
	}
	sc.Repair = &repair

	gates := types.SeedGatesConfig{}
	if sc.Gates != nil {
		gates = *sc.Gates
	}
	efl := types.SeedEFLGate{}
	if gates.EFL != nil {
		efl = *gates.EFL
	}
	efl.Tolerance = seedFloat(o, "efl-tolerance", efl.Tolerance, 0.01)
	gates.EFL = &efl
	epd := types.SeedEPDGate{}
	if gates.EPD != nil {
		epd = *gates.EPD
	}
	epd.Tolerance = seedFloat(o, "epd-tolerance", epd.Tolerance, 0.05)
	epd.StopMargin = seedFloat(o, "stop-margin", epd.StopMargin, 1.0)
	gates.EPD = &epd
	vignetting := types.SeedMinGate{Min: 0.5}
	if gates.Vignetting != nil {
		vignetting = *gates.Vignetting
	}
	if o.Set("min-vignetting") {
		vignetting.Min = o.Float("min-vignetting")
	}
	gates.Vignetting = &vignetting
	if o.Set("gate-margin") {
		gates.Margin = o.Float("gate-margin")
	}
	if o.Set("confirm-band") {
		v := o.Float("confirm-band")
		sc.Device.ConfirmBand = &v
	}
	if o.Set("confirm-field") {
		v, _, err := o.BoolString("confirm-field")
		if err != nil {
			errExitf("Error: %v", err)
		}
		sc.Device.ConfirmField = &v
	}
	if o.Set("screen-margin") {
		v := o.Float("screen-margin")
		sc.Device.ScreenMargin = &v
	}
	track := types.SeedMaxGate{}
	if gates.Track != nil {
		track = *gates.Track
	}
	track.Max = seedFloat(o, "max-track", track.Max, 0)
	gates.Track = &track
	gap := types.SeedRangeGate{}
	if gates.Gap != nil {
		gap = *gates.Gap
	}
	gap.Min = seedFloat(o, "min-gap", gap.Min, 0.05)
	gap.Max = seedFloat(o, "max-gap", gap.Max, 0)
	gates.Gap = &gap
	// The floor is off when the group is present with min: 0, and defaults to
	// 0.1 when the group is absent -- the same distinction gates.rim makes.
	// seedFloat cannot express it: it reads an explicit 0 as "unset".
	edge := types.SeedMinGate{Min: 0.1}
	haveEdge := gates.Edge != nil
	if haveEdge {
		edge = *gates.Edge
	}
	if o.Set("min-edge") {
		edge.Min = o.Float("min-edge")
	}
	gates.Edge = &edge
	rim := types.SeedMinGate{Min: 0.2}
	if gates.Rim != nil {
		rim = *gates.Rim
	}
	if o.Set("min-rim") {
		rim.Min = o.Float("min-rim")
	}
	gates.Rim = &rim
	bfTarget, bfTol, bfKind := 0.0, 0.0, ""
	if gates.BackFocus != nil {
		bfTarget, bfTol, bfKind = gates.BackFocus.Target, gates.BackFocus.Tolerance, gates.BackFocus.Kind
	}
	if o.Set("back-focus") {
		bfTarget = o.Float("back-focus")
	}
	if o.Set("back-focus-tolerance") {
		bfTol = o.Float("back-focus-tolerance")
	}
	if o.Set("back-focus-kind") {
		bfKind = o.String("back-focus-kind")
	}
	if bfKind == "" {
		bfKind = "target"
	}
	if bfTarget > 0 {
		if bfTol <= 0 {
			bfTol = 0.05
		}
		gates.BackFocus = &types.SeedBackFocusConfig{Target: bfTarget, Tolerance: bfTol, Kind: bfKind}
	} else {
		gates.BackFocus = nil
	}
	sc.Gates = &gates

	sc.Draws = seedInt(o, "draws", sc.Draws, 1000)
	sc.Keep = seedInt(o, "keep", sc.Keep, 10)
	sc.Sampler = seedString(o, "sampler", sc.Sampler, "sobol")
	sc.Box = seedString(o, "box", sc.Box, "bounds")
	sc.Jitter = seedFloat(o, "jitter", sc.Jitter, 0.3)
	if o.Set("scramble") {
		v := int64(o.Int("scramble"))
		sc.Scramble = &v
	}
	if sc.Scramble == nil {
		v := int64(1)
		sc.Scramble = &v
	}
	sc.Confirm = seedString(o, "confirm", sc.Confirm, "keep")

	cc := types.SeedClusterConfig{}
	if sc.Cluster != nil {
		cc = *sc.Cluster
	}
	if cc.Enabled == nil {
		v := true
		cc.Enabled = &v
	}
	if o.Set("cluster") {
		v, _, err := o.BoolString("cluster")
		if err != nil {
			errExitf("Error: %v", err)
		}
		cc.Enabled = &v
	}
	if cc.AllowSingle == nil {
		v := true
		cc.AllowSingle = &v
	}
	if o.Set("allow-single") {
		v, _, err := o.BoolString("allow-single")
		if err != nil {
			errExitf("Error: %v", err)
		}
		cc.AllowSingle = &v
	}
	if cc.Whitening == nil {
		v := true
		cc.Whitening = &v
	}
	if o.Set("whitening") {
		v, _, err := o.BoolString("whitening")
		if err != nil {
			errExitf("Error: %v", err)
		}
		cc.Whitening = &v
	}
	cc.MinSize = seedInt(o, "min-size", cc.MinSize, 0)
	cc.MinSamples = seedInt(o, "min-samples", cc.MinSamples, 0)
	cc.Epsilon = seedFloat(o, "cluster-epsilon", cc.Epsilon, 0)
	cc.Fingerprint = seedString(o, "fingerprint", cc.Fingerprint, "")
	cc.MaxPoints = seedInt(o, "max-points", cc.MaxPoints, 20000)
	sc.Cluster = &cc

	dev := types.SeedDeviceConfig{}
	if sc.Device != nil {
		dev = *sc.Device
	}
	dev.Mode = seedString(o, "device", dev.Mode, "")
	dev.Adapter = seedString(o, "gpu-adapter", dev.Adapter, "")
	if o.Set("allow-software") {
		dev.AllowSoftware = o.Bool("allow-software")
	}
	sc.Device = &dev

	sw := types.SeedSweepConfig{}
	if sc.Sweep != nil {
		sw = *sc.Sweep
	}
	if sw.Resume == nil {
		v := true
		sw.Resume = &v
	}
	sc.Sweep = &sw

	out := types.SeedOutputConfig{}
	if sc.Output != nil {
		out = *sc.Output
	}
	out.Save = seedString(o, "save", out.Save, "")
	out.Log = seedString(o, "log", out.Log, "")
	out.CPUProfile = seedString(o, "cpuprofile", out.CPUProfile, "")
	out.MemProfile = seedString(o, "memprofile", out.MemProfile, "")
	sc.Output = &out

	sc.Workers = seedInt(o, "workers", sc.Workers, 0)
	return sc
}

func seedInt(o *clispec.Options, name string, value, def int) int {
	if o.Set(name) {
		return o.Int(name)
	}
	if value == 0 {
		return def
	}
	return value
}

func seedFloat(o *clispec.Options, name string, value, def float64) float64 {
	if o.Set(name) {
		return o.Float(name)
	}
	if value == 0 {
		return def
	}
	return value
}

func seedString(o *clispec.Options, name, value, def string) string {
	if o.Set(name) {
		return o.String(name)
	}
	if value == "" {
		return def
	}
	return value
}

func validateSeedConfig(sc types.SeedConfig) error {
	if sc.Draws <= 0 {
		return fmt.Errorf("optimization.seed.draws must be positive (got %d)", sc.Draws)
	}
	if sc.Keep <= 0 {
		return fmt.Errorf("optimization.seed.keep must be positive (got %d)", sc.Keep)
	}
	switch sc.Sampler {
	case "sobol", "uniform", "lhs":
	default:
		return fmt.Errorf("optimization.seed.sampler must be sobol, uniform or lhs (got %q)", sc.Sampler)
	}
	switch sc.Box {
	case "bounds", "jitter":
	default:
		return fmt.Errorf("optimization.seed.box must be bounds or jitter (got %q)", sc.Box)
	}
	if sc.Jitter < 0 {
		return fmt.Errorf("optimization.seed.jitter must not be negative (got %v)", sc.Jitter)
	}
	switch sc.Confirm {
	case "keep", "drop":
	default:
		return fmt.Errorf("optimization.seed.confirm must be keep or drop (got %q)", sc.Confirm)
	}
	if sc.Score.GridRays <= 0 {
		return fmt.Errorf("optimization.seed.score.grid_rays must be positive (got %d)", sc.Score.GridRays)
	}
	switch sc.Score.Mode {
	case "grid", "fan":
	default:
		return fmt.Errorf("optimization.seed.score.mode must be grid or fan (got %q)", sc.Score.Mode)
	}
	if pr := sc.Repair.Paraxial; pr != nil && pr.Enabled {
		if pr.GapSurface <= 0 {
			return fmt.Errorf("optimization.seed.repair.paraxial.gap_surface must name a surface (got %d)", pr.GapSurface)
		}
		if pr.Iterations < 0 {
			return fmt.Errorf("optimization.seed.repair.paraxial.iterations must not be negative (got %d)", pr.Iterations)
		}
	}
	if sc.Repair.CloseCurvature < 0 {
		return fmt.Errorf("optimization.seed.repair.close_curvature must not be negative (got %d)", sc.Repair.CloseCurvature)
	}
	if stopCfg := sc.Repair.Stop; stopCfg != nil {
		if stopCfg.Surface < 0 {
			return fmt.Errorf("optimization.seed.repair.stop.surface must not be negative (got %d)", stopCfg.Surface)
		}
		switch stopCfg.Anchor {
		case "rear", "front":
		default:
			return fmt.Errorf("optimization.seed.repair.stop.anchor must be rear or front (got %q)", stopCfg.Anchor)
		}
		switch stopCfg.Place {
		case "pupil", "gap":
		default:
			return fmt.Errorf("optimization.seed.repair.stop.place must be pupil or gap (got %q)", stopCfg.Place)
		}
		if stopCfg.Place == "gap" && stopCfg.Surface <= 0 {
			return fmt.Errorf("optimization.seed.repair.stop.place gap needs repair.stop.surface (the host air gap)")
		}
	}
	g := sc.Gates
	if g == nil || g.EFL == nil || g.EPD == nil || g.Vignetting == nil || g.Track == nil || g.Gap == nil || g.Edge == nil || g.Rim == nil {
		return fmt.Errorf("optimization.seed.gates is incomplete (this is a bug: resolve the config first)")
	}
	if g.EFL.Tolerance < 0 || g.EPD.Tolerance < 0 {
		return fmt.Errorf("optimization.seed.gates efl/epd tolerance must not be negative")
	}
	for id, tol := range g.EFL.ByConfig {
		if tol < 0 {
			return fmt.Errorf("optimization.seed.gates.efl.by_config %q must not be negative (got %v)", id, tol)
		}
	}
	if g.EPD.StopMargin <= 0 {
		return fmt.Errorf("optimization.seed.gates.epd.stop_margin must be positive (got %v)", g.EPD.StopMargin)
	}
	if g.Vignetting.Min < 0 || g.Vignetting.Min > 1 {
		return fmt.Errorf("optimization.seed.gates.vignetting.min must be in [0,1] (got %v)", g.Vignetting.Min)
	}
	if g.Margin < 0 || g.Margin > 1 {
		return fmt.Errorf("optimization.seed.gates.margin must be in [0,1] (got %v)", g.Margin)
	}
	if b := sc.Device.ConfirmBand; b != nil && (*b < 0 || *b > 1) {
		return fmt.Errorf("optimization.seed.device.confirm_band must be in [0,1] (got %v)", *b)
	}
	if m := sc.Device.ScreenMargin; m != nil && *m < 1 {
		return fmt.Errorf("optimization.seed.device.screen_margin must be at least 1 (got %v)", *m)
	}
	if sc.Device.ScreenRings < 0 || sc.Device.ScreenSpokes < 0 {
		return fmt.Errorf("optimization.seed.device.screen_rings/screen_spokes must not be negative")
	}
	if r, sp := sc.Device.ScreenRings, sc.Device.ScreenSpokes; r > 0 && sp > 0 && 1+r*sp > 65 {
		return fmt.Errorf("optimization.seed.device.screen_rings x screen_spokes (%d x %d = %d rays) exceeds the kernel's 65-ray limit", r, sp, 1+r*sp)
	}
	if g.Track.Max < 0 {
		return fmt.Errorf("optimization.seed.gates.track.max must not be negative (got %v)", g.Track.Max)
	}
	if g.Gap.Min < 0 || g.Edge.Min < 0 || g.Gap.Max < 0 || g.Rim.Min < 0 {
		return fmt.Errorf("optimization.seed.gates gap/edge/rim bounds must not be negative")
	}
	if g.Gap.Max > 0 && g.Gap.Max < g.Gap.Min {
		return fmt.Errorf("optimization.seed.gates.gap.max (%v) is below gap.min (%v)", g.Gap.Max, g.Gap.Min)
	}
	for id, r := range g.BackFocusByConfig {
		if r.Min < 0 || r.Max < r.Min {
			return fmt.Errorf("optimization.seed.gates.back_focus_by_config %q: need 0 <= min <= max (got %v..%v)", id, r.Min, r.Max)
		}
	}
	if bf := g.BackFocus; bf != nil {
		if bf.Target <= 0 {
			return fmt.Errorf("optimization.seed.gates.back_focus.target must be positive (got %v)", bf.Target)
		}
		if bf.Tolerance < 0 {
			return fmt.Errorf("optimization.seed.gates.back_focus.tolerance must not be negative (got %v)", bf.Tolerance)
		}
		switch bf.Kind {
		case "target", "min":
		default:
			return fmt.Errorf("optimization.seed.gates.back_focus.kind must be target or min (got %q)", bf.Kind)
		}
	}
	cc := sc.Cluster
	if cc == nil || cc.Enabled == nil || cc.AllowSingle == nil || cc.Whitening == nil {
		return fmt.Errorf("optimization.seed.cluster is incomplete (this is a bug: resolve the config first)")
	}
	if cc.MinSize < 0 || cc.MinSamples < 0 {
		return fmt.Errorf("optimization.seed.cluster min_size/min_samples must not be negative")
	}
	if cc.Epsilon < 0 {
		return fmt.Errorf("optimization.seed.cluster.epsilon must not be negative (got %v)", cc.Epsilon)
	}
	if cc.MaxPoints <= 0 {
		return fmt.Errorf("optimization.seed.cluster.max_points must be positive (got %d)", cc.MaxPoints)
	}
	switch cc.Fingerprint {
	case "", "wide_powers+gaps":
	default:
		return fmt.Errorf("optimization.seed.cluster.fingerprint must be \"\" or wide_powers+gaps (got %q)", cc.Fingerprint)
	}
	if sc.Device == nil {
		return fmt.Errorf("optimization.seed.device is incomplete (this is a bug: resolve the config first)")
	}
	if sc.Sweep != nil {
		if sc.Sweep.Hours < 0 {
			return fmt.Errorf("optimization.seed.sweep.hours must not be negative (got %v)", sc.Sweep.Hours)
		}
		if sc.Sweep.Chunks < 0 {
			return fmt.Errorf("optimization.seed.sweep.chunks must not be negative (got %d)", sc.Sweep.Chunks)
		}
		if sc.Sweep.ChunkStart < 0 {
			return fmt.Errorf("optimization.seed.sweep.chunk_start must not be negative (got %d)", sc.Sweep.ChunkStart)
		}
	}
	if sc.Workers < 0 {
		return fmt.Errorf("optimization.seed.workers must not be negative (got %d)", sc.Workers)
	}
	return nil
}

// seedCentreSource is the per-centre sampling seed of stage 2+: a stable mix of
// the centre's sampler index and the cascade stage, so a centre's neighbourhood
// depends only on which centre it is (not on its position in the keep list, nor
// on the draws the other centres consume).
func seedCentreSource(index, stage int) int64 {
	h := uint64(index+1)*0x9E3779B97F4A7C15 ^ uint64(stage)*0xBF58476D1CE4E5B9
	return int64(h & 0x7FFFFFFFFFFFFFFF)
}

// seedTraceProfile turns the evaluation settings into the trace profile. The
// zero value keeps the document's own behaviour; "rim"/"remap"/"rescale"
// switch one measurement to the device ray kernel's convention (no diameters,
// the pupil rim sampled, the vignetting ellipse mapped, the chief aimed with a
// direction rescale). The apertures are always open in the seed's evaluation:
// the kernel cannot clip them, so a CPU run that gated on the survival would be
// judging a different bundle.
func seedTraceProfile(sc types.SeedConfig) types.TraceProfile {
	p := types.TraceProfile{OpenApertures: true}
	if sc.Score == nil {
		return p
	}
	p.OuterRim = sc.Score.GridOuter == "rim"
	p.VignettingMap = sc.Score.Vignetting == "remap"
	p.AimRescale = sc.Score.FieldAim == "rescale"
	return p
}

// seedConfirmBand is the device screen's confirmation band: a miss inside the
// screen's margin plus this band is handed to the CPU instead of being rejected.
// 0 disables the handover (the screen rejects at its margin); the built-in
// default keeps the band the measurements justified.
// seedConfirmField reports whether the screen's field verdict is handed to the
// CPU (default on): the kernel's field model is an approximation, and a sample
// it loses is often one the CPU finds.
func seedConfirmField(dev *types.SeedDeviceConfig) bool {
	if dev != nil && dev.ConfirmField != nil {
		return *dev.ConfirmField
	}
	return true
}

// seedScreenMargin is the screen's rejection margin (1.0 = the exact boundary).
// The default 1.10 is the f32 boundary allowance; a tighter margin rejects more
// of what the CPU would reject, at the cost of CPU confirmation for the rest.
func seedScreenMargin(dev *types.SeedDeviceConfig) float64 {
	if dev != nil && dev.ScreenMargin != nil {
		return *dev.ScreenMargin
	}
	return screenMargin
}

func seedConfirmBand(dev *types.SeedDeviceConfig) float64 {
	if dev != nil && dev.ConfirmBand != nil {
		return *dev.ConfirmBand
	}
	return seedDefaultConfirmBand
}

// seedDefaultConfirmBand is the band the r6 measurements found: 0.1 of a
// tolerance catches the misses the screen's f32 cam produces (0.9 % of stage-1
// draws) at about a tenth of the GPU wall time, while 0 gives the fastest, least
// forgiving screen.
const seedDefaultConfirmBand = 0.1

func seedParams(sc types.SeedConfig, drawConfig string, workers int, cam bool) types.SeedParams {
	p := types.SeedParams{
		Sampler:              sc.Sampler,
		Box:                  sc.Box,
		Draws:                sc.Draws,
		Keep:                 sc.Keep,
		ScoreMode:            sc.Score.Mode,
		GridRays:             sc.Score.GridRays,
		MinVignetting:        sc.Gates.Vignetting.Min,
		GateMargin:           sc.Gates.Margin,
		DeviceConfirmBand:    seedConfirmBand(sc.Device),
		ScreenRings:          sc.Device.ScreenRings,
		ScreenSpokes:         sc.Device.ScreenSpokes,
		GridOuter:            sc.Score.GridOuter,
		VignettingMode:       sc.Score.Vignetting,
		FieldAim:             sc.Score.FieldAim,
		Confirm:              sc.Confirm,
		DrawConfig:           drawConfig,
		EFLTolerance:         sc.Gates.EFL.Tolerance,
		EFLToleranceByConfig: sc.Gates.EFL.ByConfig,
		EPDTolerance:         sc.Gates.EPD.Tolerance,
		StopMargin:           sc.Gates.EPD.StopMargin,
		MaxTrack:             sc.Gates.Track.Max,
		MinGap:               sc.Gates.Gap.Min,
		MaxGap:               sc.Gates.Gap.Max,
		MinEdge:              sc.Gates.Edge.Min,
		MinRim:               sc.Gates.Rim.Min,
		RayGateConfigs:       sc.Gates.RayConfigs,
		Device:               sc.Device.Mode,
		Adapter:              sc.Device.Adapter,
		ThicknessRepair:      sc.Repair.Thickness,
		MaxPoints:            sc.Cluster.MaxPoints,
		Workers:              workers,
	}
	if sc.Gates.BackFocus != nil {
		p.BackFocusTarget = sc.Gates.BackFocus.Target
		p.BackFocusTolerance = sc.Gates.BackFocus.Tolerance
		p.BackFocusKind = sc.Gates.BackFocus.Kind
	}
	if pr := sc.Repair.Paraxial; pr != nil && pr.Enabled {
		p.ParaxialRepair = true
		p.RepairGapSurface = pr.GapSurface
		p.RepairIterations = pr.Iterations
	}
	if sc.Scramble != nil {
		p.Scramble = *sc.Scramble
	}
	if cam {
		p.CloseCurvature = sc.Repair.CloseCurvature
		if sc.Repair.Stop != nil {
			p.StopPlace = sc.Repair.Stop.Place
			p.StopAnchor = sc.Repair.Stop.Anchor
			p.StopSurface = sc.Repair.Stop.Surface
			p.StopMaterialized = sc.Repair.Stop.Materialize == nil || *sc.Repair.Stop.Materialize
		}
	}
	if sc.Cluster != nil {
		p.Cluster = sc.Cluster.Enabled == nil || *sc.Cluster.Enabled
		p.ClusterFingerprint = sc.Cluster.Fingerprint
		p.MinClusterSize = sc.Cluster.MinSize
		p.MinSamples = sc.Cluster.MinSamples
		p.ClusterEpsilon = sc.Cluster.Epsilon
		p.AllowSingleCluster = sc.Cluster.AllowSingle != nil && *sc.Cluster.AllowSingle
		p.Whitening = sc.Cluster.Whitening != nil && *sc.Cluster.Whitening
	}
	return p
}

// seedGateName collapses a detailed rejection reason to its gate name. The
// result keeps only this coarse bucket (15 or so keys); per-config/surface
// detail belongs in verbose stderr, not in the 3 MB result document.
func seedGateName(reason string) string {
	if reason == "" {
		return "unknown"
	}
	// gpu:<kind>:<config>/<surface>... -> gpu:<kind>
	if strings.HasPrefix(reason, "gpu:") {
		parts := strings.SplitN(reason, ":", 4)
		if len(parts) >= 2 {
			return parts[0] + ":" + parts[1]
		}
		return "gpu"
	}
	if i := strings.IndexByte(reason, ':'); i >= 0 {
		return reason[:i]
	}
	return reason
}

func reportSeed(res types.SeedResult) {
	rate := 0.0
	if res.Evaluated > 0 {
		rate = 100 * float64(res.Feasible) / float64(res.Evaluated)
	}
	errOut("seed: sampled %d evaluated %d feasible %d (%.1f%%) kept %d",
		res.Sampled, res.Evaluated, res.Feasible, rate, res.Kept)
	errOut("seed: funnel geometry %d paraxial %d rays %d",
		res.Funnel.Geometry, res.Funnel.Paraxial, res.Funnel.Rays)
	errOut("seed: %d clusters, %d noise (of %d clustered candidates)",
		len(res.Clusters), res.Noise, res.CandidateCount)
	if len(res.Candidates) > 0 {
		best := res.Candidates[0]
		errOut("seed: best score %.6g cluster %d pattern %s", best.Score, best.Cluster, best.PowerPattern)
	}
	if len(res.Rejected) > 0 {
		type pair struct {
			key string
			n   int
		}
		var pairs []pair
		for k, v := range res.Rejected {
			pairs = append(pairs, pair{k, v})
		}
		sort.Slice(pairs, func(i, j int) bool {
			if pairs[i].n != pairs[j].n {
				return pairs[i].n > pairs[j].n
			}
			return pairs[i].key < pairs[j].key
		})
		var parts []string
		for i, p := range pairs {
			if i == 6 {
				break
			}
			parts = append(parts, fmt.Sprintf("%s=%d", p.key, p.n))
		}
		errOut("seed: top rejections %s", strings.Join(parts, " "))
	}
}

// seedConfirmKeepable reports whether a CPU confirmation miss is one the
// confirm_keep option may tolerate: the two grids disagree at the pupil edge
// (survival and a lost field), but a field the CPU cannot form, a lens with the
// wrong first order or a defocused layout is not a disagreement, it is a
// rejection.
func seedConfirmKeepable(reason string) bool {
	return strings.HasPrefix(reason, "rays:")
}

// sweepSavePrefix resolves the per-chunk seed prefix from --save. The template
// may name the chunk with %d (the default is "c%d-s"); without it the global
// chunk number is appended, so two chunks never write the same file. A
// relative name lives in the campaign directory.
func sweepSavePrefix(out, tmpl string, global int) string {
	if tmpl == "" {
		tmpl = "c%d-s"
	}
	var name string
	if strings.Contains(tmpl, "%d") {
		name = fmt.Sprintf(tmpl, global)
	} else {
		name = tmpl + strconv.Itoa(global)
	}
	if !filepath.IsAbs(name) {
		name = filepath.Join(out, name)
	}
	return name
}

func runSeedSweep(data []byte, args []string) {
	fs := flag.NewFlagSet("seed sweep", flag.ExitOnError)
	opts := clispec.Bind(clispec.SeedSweep, fs)
	if err := opts.Parse(args); err != nil {
		errExitf("Error: %v", err)
	}
	resume := true
	if opts.Set("resume") {
		v, _, err := opts.BoolString("resume")
		if err != nil {
			errExitf("Error: %v", err)
		}
		resume = v
	}
	draws := opts.Int("draws")
	keep := opts.Int("keep")
	device := opts.String("device")
	workers := opts.Int("workers")
	verbose := opts.Bool("verbose")
	appendN := opts.Int("append")
	nodeIndex := opts.Int("node-index")
	nodeCount := opts.Int("node-count")

	// The settings the flags do not name come from the document, exactly as in
	// `run`: a campaign document may carry chunks, hours, out and chunk_start.
	input := parseYAML[types.Input](data)
	opts.WriteBack(&input)
	out := opts.String("out")
	chunks := opts.Int("chunks")
	hours := opts.Float("hours")
	chunkStart := opts.Int("chunk-start")
	saveTemplate := opts.String("save")
	if !opts.Set("save") && input.Optimization != nil && input.Optimization.Seed != nil &&
		input.Optimization.Seed.Sweep != nil && input.Optimization.Seed.Sweep.Save != "" {
		saveTemplate = input.Optimization.Seed.Sweep.Save
	}
	if input.Optimization != nil && input.Optimization.Seed != nil && input.Optimization.Seed.Sweep != nil {
		sweep := input.Optimization.Seed.Sweep
		if !opts.Set("out") {
			out = sweep.Out
		}
		if !opts.Set("chunks") {
			chunks = sweep.Chunks
		}
		if !opts.Set("hours") {
			hours = sweep.Hours
		}
		if !opts.Set("chunk-start") {
			chunkStart = sweep.ChunkStart
		}
		if !opts.Set("resume") && sweep.Resume != nil {
			resume = *sweep.Resume
		}
	}
	if appendN < 0 {
		errExitf("Error: --append must not be negative (got %d)", appendN)
	}
	if nodeIndex < 0 || nodeCount < 0 {
		errExitf("Error: --node-index and --node-count must not be negative (got %d/%d)", nodeIndex, nodeCount)
	}
	if nodeIndex > 0 && nodeCount == 0 {
		errExitf("Error: --node-index needs --node-count (the number of shards)")
	}
	if nodeCount > 0 && nodeIndex >= nodeCount {
		errExitf("Error: --node-index %d is outside --node-count %d", nodeIndex, nodeCount)
	}
	if nodeCount > 1 && !opts.Set("chunk-start") && chunks <= 0 {
		errExitf("Error: --node-count needs --chunks N (the shard size) or --chunk-start N")
	}
	if out == "" {
		errExitf("Error: seed sweep needs --out DIR")
	}
	// --log, then the document's optimization.seed.output.log, then the
	// campaign's own file. The sweep's own save prefix lives in
	// optimization.seed.sweep.save, not in the output group.
	logPath := opts.String("log")
	if logPath == "" && input.Optimization != nil && input.Optimization.Seed != nil && input.Optimization.Seed.Output != nil {
		logPath = input.Optimization.Seed.Output.Log
	}
	if logPath == "" {
		logPath = filepath.Join(out, "campaign.jsonl")
	}
	// The global chunk number is the campaign's identity of a chunk: it fixes
	// the digital shift, the saved seed prefix and the log event, so two runs
	// that cover disjoint ranges never sample the same point twice.
	switch {
	case appendN > 0:
		// Appending continues the campaign --out already holds: the first new
		// chunk follows the highest completed one, and the existing chunks are
		// left untouched.
		done := readSweepDoneJSONL(logPath)
		if len(done) == 0 {
			done = readSweepDoneLegacy(out)
		}
		last := 0
		for n := range done {
			if n > last {
				last = n
			}
		}
		chunkStart = last + 1
		chunks = appendN
	case nodeCount > 1 && !opts.Set("chunk-start") && chunks > 0:
		// A shard owns a contiguous range of the campaign; the ranges are
		// disjoint by construction, so no node repeats another's samples.
		chunkStart = nodeIndex*chunks + 1
	}
	if chunkStart <= 0 {
		chunkStart = 1
	}
	if chunks <= 0 && hours <= 0 {
		errExitf("Error: seed sweep needs --chunks N, --hours H or --append N")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		errExitf("Error: %v", err)
	}
	absOut, err := filepath.Abs(out)
	if err != nil {
		absOut = filepath.Clean(out)
	}
	scramble := int64(1)
	if input.Optimization != nil && input.Optimization.Seed != nil && input.Optimization.Seed.Scramble != nil {
		scramble = *input.Optimization.Seed.Scramble
	}
	if opts.Set("scramble") {
		scramble = int64(opts.Int("scramble"))
	}

	var stopped atomic.Bool
	stopSignals := relaySignals(func(int, os.Signal) { stopped.Store(true) })
	defer stopSignals()
	deadline := time.Time{}
	if hours > 0 {
		deadline = time.Now().Add(time.Duration(hours * float64(time.Hour)))
	}

	lf, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		errExitf("Error: %v", err)
	}
	defer lf.Close()
	oldLog := errLogWriter
	errLogWriter = lf
	defer func() { errLogWriter = oldLog }()

	// Report the campaign's compute resources once. The chunks resolve the
	// same device themselves; their per-run start event is suppressed through
	// runSeedWith(..., false).
	mode, allow, adapter := seedDeviceRequest(input)
	probeMode := mode
	if seedStopGapRequested(input) {
		probeMode, allow, adapter = seedgpu.ModeCPU, false, ""
	}
	probe, perr := seedgpu.OpenWith(seedgpu.Options{Mode: probeMode, AllowSoftware: allow, Adapter: adapter})
	if perr != nil {
		errExitf("Error: %v", perr)
	}
	sweepDevice := seedDeviceInfoFrom(probe, mode)
	probe.Close()
	if probeMode != mode {
		sweepDevice.Reason = "stop.place gap evaluates on the CPU path (the device grid cannot start inside the lens)"
	}
	effectiveWorkers := workers
	if effectiveWorkers <= 0 && input.Optimization != nil && input.Optimization.Seed != nil {
		effectiveWorkers = input.Optimization.Seed.Workers
	}
	if effectiveWorkers <= 0 {
		effectiveWorkers = runtime.GOMAXPROCS(0)
	}
	emitSeedDeviceEvent("sweep_start", sweepDevice, map[string]any{
		"workers":       effectiveWorkers,
		"draws":         draws,
		"keep":          keep,
		"chunks":        chunks,
		"hours":         hours,
		"out":           absOut,
		"scramble_base": scramble,
	})

	sum := types.SeedSweepResult{ScrambleBase: scramble, OutDir: absOut, Rejected: map[string]int{}}
	best := math.Inf(1)
	doneChunks := map[int]bool{}
	if resume {
		doneChunks = readSweepDoneJSONL(logPath)
		// Fallback: old campaigns recorded completion as result-cN.yaml.
		if len(doneChunks) == 0 {
			doneChunks = readSweepDoneLegacy(out)
		}
	}
	// A resumed or appended run's stdout is the whole campaign: the chunks it
	// skips are not in this process's memory, so their records are reloaded from
	// the log and streamed again. The log is the store (stdout is a view of it),
	// which is also why --resume needs nothing else.
	stream := newSeedStream(os.Stdout)
	withOutputMetadata(&input, "seed", subcmdArgs())
	stream.header(input)
	for _, r := range readSweepRecords(logPath) {
		stream.record(r)
	}

	for i := 1; chunks <= 0 || i <= chunks; i++ {
		// global is the chunk's number in the whole campaign, which is what
		// fixes its digital shift and its saved filenames.
		global := chunkStart + i - 1
		if stopped.Load() {
			prev := global - 1
			emitLogEvent(map[string]any{"event": "sweep", "level": "info", "msg": fmt.Sprintf("stopping after chunk %d (signal)", prev), "stopped_at_chunk": prev})
			break
		}
		if !deadline.IsZero() && time.Now().After(deadline) {
			break
		}
		if doneChunks[global] {
			sum.Skipped++
			if st, ok := readSweepChunkStatsFromJSONL(logPath, global); ok {
				addSweepStats(&sum, st, &best)
			}
			continue
		}
		savePrefix := sweepSavePrefix(out, saveTemplate, global)
		if dir := filepath.Dir(savePrefix); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				errExitf("Error: chunk %d: create %s: %v", global, dir, err)
			}
		}
		chunkArgs := []string{
			"--scramble", strconv.FormatInt(scramble+int64(global-1), 10),
			"--save", savePrefix,
		}
		if draws > 0 {
			chunkArgs = append(chunkArgs, "--draws", strconv.Itoa(draws))
		}
		if keep > 0 {
			chunkArgs = append(chunkArgs, "--keep", strconv.Itoa(keep))
		}
		if device != "" {
			chunkArgs = append(chunkArgs, "--device", device)
		}
		if workers > 0 {
			chunkArgs = append(chunkArgs, "--workers", strconv.Itoa(workers))
		}
		if opts.Set("stop-materialize") {
			v, _, err := opts.BoolString("stop-materialize")
			if err == nil {
				if v {
					chunkArgs = append(chunkArgs, "--stop-materialize", "true")
				} else {
					chunkArgs = append(chunkArgs, "--stop-materialize", "false")
				}
			}
		}
		if verbose {
			chunkArgs = append(chunkArgs, "--verbose")
		}
		doc, err := seedChunkCapture(data, chunkArgs)
		if err != nil {
			emitLogEvent(map[string]any{"event": "chunk", "level": "error", "chunk": global, "msg": err.Error()})
			errExitf("Error: chunk %d: %v", global, err)
		}
		sum.Chunks++
		st := sweepChunkStats{rejected: make(map[string]int)}
		if doc.SeedResult != nil {
			r := doc.SeedResult
			st.sampled, st.feasible, st.families = r.Sampled, r.Feasible, len(r.Clusters)
			for _, c := range r.Clusters {
				if c.BestScore > 0 && (st.best == 0 || c.BestScore < st.best) {
					st.best = c.BestScore
				}
			}
			// The save filter drops a seed before it is built and the usability
			// check drops it after: together they are the campaign's answer to
			// "why is this family missing", now that unusable seeds are not
			// recorded.
			for key, n := range r.SaveRejected {
				st.rejected[key] += n
			}
			for _, c := range r.Candidates {
				if !c.Usable && c.Why != "" {
					st.rejected[c.Why]++
				}
			}
			st.selected = r.Selected
			st.usable = len(doc.SeedCandidates)
			// The chunk's records are the campaign's only per-seed output: the
			// stream carries them, the log stores them for --resume. They are
			// ordered by sampler position, the order a resumed run reads them
			// back in, so a live and a resumed document agree line for line.
			recs := doc.SeedCandidates
			sort.Slice(recs, func(i, j int) bool { return recs[i].SampleIndex < recs[j].SampleIndex })
			for _, rec := range recs {
				rec.Chunk = global
				emitLogEvent(seedRecordEvent(rec))
				stream.record(rec)
			}
			emitLogEvent(map[string]any{
				"event": "chunk", "chunk": global, "scramble": scramble + int64(global-1),
				"draws": st.sampled, "feasible": st.feasible, "clusters": st.families,
				"selected": st.selected, "usable": st.usable, "rejected": st.rejected, "best_score": st.best,
			})
		}
		addSweepStats(&sum, st, &best)
	}
	if !math.IsInf(best, 1) {
		sum.BestScore = best
	}
	emitLogEvent(map[string]any{"event": "sweep", "chunks": sum.Chunks, "skipped": sum.Skipped, "samples": sum.Samples,
		"feasible": sum.Feasible, "families": sum.Families, "selected": sum.Selected, "usable": sum.Usable,
		"rejected": sum.Rejected, "best_score": sum.BestScore})
	stream.complete(sum)
	if stream.err != nil {
		errExitf("Error: writing the sweep document: %v", stream.err)
	}
}

// seedChunkCapture runs one chunk and captures its stdout YAML document.
func seedChunkCapture(data []byte, args []string) (types.Output, error) {
	oldOut := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		return types.Output{}, err
	}
	os.Stdout = w

	var buf bytes.Buffer
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = io.Copy(&buf, r)
	}()

	runErr := func() (e error) {
		defer func() {
			if r := recover(); r != nil {
				e = fmt.Errorf("panic: %v", r)
			}
		}()
		runSeedWith(data, args, false)
		return nil
	}()

	w.Close()
	os.Stdout = oldOut
	<-done
	r.Close()
	if runErr != nil {
		return types.Output{}, runErr
	}
	var doc types.Output
	if err := yaml.Unmarshal(buf.Bytes(), &doc); err != nil {
		return types.Output{}, err
	}
	return doc, nil
}

// seedResultChunk matches a legacy campaign's per-chunk result file, the name
// form that predates the JSONL log.
var seedResultChunk = regexp.MustCompile(`^result-c(\d+)\.(?:yaml|yml|svg)$`)

func readSweepDoneJSONL(path string) map[int]bool {
	f, err := os.Open(path)
	if err != nil {
		return map[int]bool{}
	}
	defer f.Close()
	done := map[int]bool{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		var ev struct {
			Event string `json:"event"`
			Chunk int    `json:"chunk"`
		}
		if json.Unmarshal(sc.Bytes(), &ev) == nil && ev.Event == "chunk" && ev.Chunk > 0 {
			done[ev.Chunk] = true
		}
	}
	return done
}

func readSweepChunkStatsFromJSONL(path string, chunk int) (sweepChunkStats, bool) {
	f, err := os.Open(path)
	if err != nil {
		return sweepChunkStats{}, false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	var st sweepChunkStats
	found := false
	for sc.Scan() {
		var ev struct {
			Event    string         `json:"event"`
			Chunk    int            `json:"chunk"`
			Draws    int            `json:"draws"`
			Feasible int            `json:"feasible"`
			Clusters int            `json:"clusters"`
			Selected int            `json:"selected"`
			Usable   int            `json:"usable"`
			Rejected map[string]int `json:"rejected"`
			Best     float64        `json:"best_score"`
		}
		if json.Unmarshal(sc.Bytes(), &ev) == nil && ev.Event == "chunk" && ev.Chunk == chunk {
			st = sweepChunkStats{sampled: ev.Draws, feasible: ev.Feasible, families: ev.Clusters,
				selected: ev.Selected, usable: ev.Usable, rejected: ev.Rejected, best: ev.Best}
			found = true
		}
	}
	return st, found
}

func readSweepDoneLegacy(out string) map[int]bool {
	done := map[int]bool{}
	entries, err := os.ReadDir(out)
	if err != nil {
		return done
	}
	for _, e := range entries {
		m := seedResultChunk.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		if fi, err := e.Info(); err == nil && fi.Size() > 0 {
			done[n] = true
		}
	}
	return done
}

// sweepChunkStats is one chunk's tally for the campaign summary.
type sweepChunkStats struct {
	sampled, feasible, families, selected, usable int
	rejected                                      map[string]int
	best                                          float64
}

func addSweepStats(sum *types.SeedSweepResult, st sweepChunkStats, best *float64) {
	sum.Samples += int64(st.sampled)
	sum.Feasible += st.feasible
	sum.Families += st.families
	sum.Selected += st.selected
	sum.Usable += st.usable
	if sum.Rejected == nil {
		sum.Rejected = make(map[string]int, len(st.rejected))
	}
	for key, n := range st.rejected {
		sum.Rejected[key] += n
	}
	if st.best > 0 && st.best < *best {
		*best = st.best
	}
}
