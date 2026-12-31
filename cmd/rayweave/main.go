package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"runtime/debug"
	"runtime/pprof"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/onohiroki/rayweaver/internal/clispec"
	"github.com/onohiroki/rayweaver/internal/graph"
	"github.com/onohiroki/rayweaver/internal/svgmeta"
	"github.com/onohiroki/rayweaver/internal/types"
)

// currentCmd holds the active subcommand so stderr output can be attributed
// to the right pipeline stage (e.g. "rayweave[chief]:").
var currentCmd string

// warnSinksRouted marks that the Warnf sinks of the optimize and glass
// packages currently point at a progress stream rather than at the tagged
// stderr writer (escape/pso with --verbose or --log, see newEscapeProgress).
// loadCatalogs installs the default sink and has to leave a routed one alone —
// it runs after the reporter is created, so overwriting there would both drop
// the warnings raised during the catalog load out of the stream and un-route
// every later warning.
var warnSinksRouted bool

// errLogWriter, when set, receives a copy of every errOut line (--log).
var errLogWriter io.Writer

// stderrJSONL makes errOut/errExitf emit JSONL records instead of tagged text.
// Seed sets it so both stderr and --log are machine-readable.
var stderrJSONL bool

var logMu sync.Mutex

func logNow() string { return time.Now().UTC().Format(time.RFC3339Nano) }

// emitLogEvent writes one JSONL event to stderr and, if --log is open, to the
// log file. It is the structured form seed uses for chunk/run/sweep records.
func emitLogEvent(ev map[string]any) {
	writeLogEvent(os.Stderr, ev)
	if errLogWriter != nil {
		writeLogEvent(errLogWriter, ev)
	}
}

// writeLogEvent writes one JSONL event to w, stamping ts and cmd on the map.
// The stamp lives on the event, so writing the same event to stderr and a log
// file produces identical records.
func writeLogEvent(w io.Writer, ev map[string]any) {
	if _, ok := ev["ts"]; !ok {
		ev["ts"] = logNow()
	}
	if _, ok := ev["cmd"]; !ok && currentCmd != "" {
		ev["cmd"] = currentCmd
	}
	b, err := json.Marshal(ev)
	if err != nil {
		return
	}
	b = append(b, '\n')
	logMu.Lock()
	defer logMu.Unlock()
	w.Write(b)
}

// errOut writes a tagged line to stderr. The tag identifies the subcommand
// that produced the message, which is essential when commands are piped
// (e.g. "rayweave chief | rayweave trace | rayweave plot").
func errOut(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if stderrJSONL {
		ev := map[string]any{"level": "info", "msg": msg}
		if currentCmd != "" {
			ev["cmd"] = currentCmd
		}
		emitLogEvent(ev)
		return
	}
	prefix := "rayweave"
	if currentCmd != "" {
		prefix = "rayweave[" + currentCmd + "]"
	}
	line := prefix + ": " + msg + "\n"
	logMu.Lock()
	defer logMu.Unlock()
	fmt.Fprint(os.Stderr, line)
	// A command that keeps a log ($--log) gets the same stream there, so the
	// file does not depend on how the caller captured stderr.
	if errLogWriter != nil {
		fmt.Fprint(errLogWriter, line)
	}
}

// errExitf reports a fatal error and exits with status 1.
func errExitf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if stderrJSONL {
		emitLogEvent(map[string]any{"level": "error", "msg": msg})
		os.Exit(1)
	}
	errOut("%s", msg)
	os.Exit(1)
}

// helpSubcommands lists the commands whose second word is a real sub-command
// with its own help topic (seed sweep, escape extract, ...).
var helpSubcommands = map[string]map[string]bool{
	"seed":     {"run": true, "sweep": true, "merge": true, "select": true},
	"glass":    {"rank": true, "sweep": true, "select": true, "assign": true, "merge": true},
	"trace":    {"single": true},
	"optimize": {"snap": true},
	"escape":   {"extract": true},
	"pso":      {"extract": true},
	"analysis": {
		"distortion": true, "color": true, "field-curvature": true,
		"relative-illumination": true, "encircled-energy": true, "seidel": true,
		"spot": true, "ray-fan": true, "wavefront": true, "psf": true,
		"footprint": true, "pupil-aberration": true, "angle-vs-height": true,
	},
	"stop":  {"insert": true, "remove": true},
	"cam":   {"prune": true},
	"graph": graphHelpSubcommands(),
}

// graphHelpSubcommands derives the graph help words from the canonical
// graph registry.
func graphHelpSubcommands() map[string]bool {
	out := make(map[string]bool, len(graph.Kinds))
	for _, k := range graph.Kinds {
		out[string(k.Name)] = true
	}
	return out
}

// helpTopic resolves the words after `help` (or before --help) to a help key.
// It stops at the first flag, so "seed run --draws 10 --help" still resolves to
// "seed run", and joins a known sub-command to its parent.
func helpTopic(words []string) string {
	var clean []string
	for _, w := range words {
		if strings.HasPrefix(w, "-") {
			break
		}
		clean = append(clean, w)
	}
	if len(clean) == 0 {
		return ""
	}
	topic := clean[0]
	if len(clean) > 1 && helpSubcommands[topic][clean[1]] {
		topic += " " + clean[1]
	}
	return topic
}

func printVersion() {
	fmt.Printf("rayweave %s\n", versionText())
}

func main() {
	args := os.Args[1:]

	// Help handling — no stdin required. The words before --help name the
	// topic, so "seed sweep --help" and "stop insert --help" reach the
	// sub-command's own manual through helpTopic.
	if len(args) == 0 {
		printHelp("")
		return
	}
	if args[0] == "--help" || args[0] == "-h" {
		printHelp(helpTopic(args[1:]))
		return
	}
	if args[0] == "help" {
		printHelp(helpTopic(args[1:]))
		return
	}

	// Macro has its own option/ARGV boundary: dispatch before the global
	// subcommand help scan so `rayweave macro script.rb --help` reaches the
	// script's ARGV.
	if args[0] == "macro" {
		if code := runMacro(args[1:]); code != 0 {
			os.Exit(code)
		}
		return
	}
	// Shebang/shorthand: `rayweave script.rb [ARGV...]` (extension-only) runs
	// as macro so `#!/usr/bin/env rayweave` works without -S.
	if isMacroScriptArg(args[0]) {
		if code := runMacro(args); code != 0 {
			os.Exit(code)
		}
		return
	}

	// Subcommand help (no stdin required) — check before any flag parsing.
	// The words before --help name the topic, so "seed sweep --help" reaches
	// the sweep help rather than the parent seed help.
	for i, a := range args[1:] {
		if a == "--help" || a == "-h" {
			printHelp(helpTopic(args[:i+1]))
			return
		}
	}

	// Version is a no-stdin command. It accepts both `rayweave version` and
	// `rayweave --version` (the latter before any subcommand parsing).
	if args[0] == "version" {
		if len(args) > 1 {
			errExitf("Error: version takes no arguments")
		}
		printVersion()
		return
	}
	if len(args) == 1 && (args[0] == "--version" || args[0] == "-version") {
		printVersion()
		return
	}

	// schema needs no stdin: it prints the JSON Schema of a subcommand's
	// pipeline YAML sections. Handle it before any stdin reading.
	if args[0] == "schema" {
		runSchema(args[1:])
		return
	}

	// Parse optimize-specific flags before stdin reading
	optVerbose := false
	optLogFile := ""
	optGlassDir := ""
	var optGlassFiles []string
	optExcludeParams := ""
	optPowerSolve := false
	optPowerSolveSurfaces := ""
	optGlassVariables := false
	optOptimizeCPUProfile := ""
	optOptimizeMemProfile := ""
	optOptimizeGorProfile := ""
	optOptimizeGOGC := 0
	subcommand := args[0]
	currentCmd = subcommand

	// --gpu-list is a diagnostic: it needs no document. It still reads a piped
	// document so the adapter list can be appended to it as YAML.
	if subcommand == "seed" {
		for _, a := range args[1:] {
			if a == "--gpu-list" {
				runSeedGPUList()
				return
			}
		}
	}

	// stop has required sub-subcommands. Validate before stdin is read so a
	// bare "rayweave stop" fails immediately instead of blocking on a terminal.
	stopCmd := stopAction("")
	var stopArgv []string
	if subcommand == "stop" {
		if len(args) < 2 {
			errExitf("Error: stop needs an action: insert | remove. Run 'rayweave help stop'.")
		}
		switch args[1] {
		case string(stopInsert):
			stopCmd = stopInsert
		case string(stopRemove):
			stopCmd = stopRemove
		default:
			errExitf("Error: unknown stop action %q (want insert | remove). Run 'rayweave help stop'.", args[1])
		}
		stopArgv = args[2:]
	}
	// cam has a sub-subcommand: prune reduces the cam surface set.
	camPruneMode := false
	if subcommand == "cam" {
		if len(args) >= 2 && args[1] == "prune" {
			camPruneMode = true
			currentCmd = "cam prune"
		}
	}

	// graph has a required sub-subcommand: the kind of graph to draw. Resolve
	// it before stdin so a bare "rayweave graph" fails immediately.
	graphKind := ""
	if subcommand == "graph" {
		if len(args) < 2 {
			errExitf("Error: graph needs a kind: spot | transverse | longitudinal | mtf | psf | opd | opd-map | element-powers. Run 'rayweave help graph'.")
		}
		kind, err := graph.ParseKind(args[1])
		if err != nil {
			errExitf("Error: %v", err)
		}
		graphKind = string(kind)
		currentCmd = "graph " + graphKind
	}

	optSnapMode := false
	if subcommand == "optimize" {
		if len(args) >= 2 && args[1] == "snap" {
			optSnapMode = true
			fs := flag.NewFlagSet("optimize snap", flag.ContinueOnError)
			o := clispec.Bind(clispec.OptimizeSnap, fs)
			_ = o.Parse(args[2:])
			optGlassDir = o.String("glass-dir")
			optGlassFiles = o.Strings("glass-file")
			args = append([]string{"optimize"}, fs.Args()...)
		} else {
			fs := flag.NewFlagSet("optimize", flag.ContinueOnError)
			o := clispec.Bind(clispec.Optimize, fs)
			_ = o.Parse(args[1:])
			optVerbose = o.Bool("verbose")
			optLogFile = o.String("log")
			optOptimizeDiagnostics = o.String("diagnostics")
			optGlassDir = o.String("glass-dir")
			optExcludeParams = o.String("exclude-param")
			optPowerSolve = o.Bool("power-solve")
			optPowerSolveSurfaces = o.String("power-solve-surfaces")
			optGlassVariables = o.Bool("glass-variables")
			optOptimizeMeritAutoWeighting = o.String("merit-auto-weighting")
			optOptimizeMeritAutoWeightingSet = o.Set("merit-auto-weighting")
			optOptimizeCPUProfile = o.String("cpuprofile")
			optOptimizeMemProfile = o.String("memprofile")
			optOptimizeGorProfile = o.String("gorprofile")
			optOptimizeGOGC = o.Int("gogc")
			optOptimizeDeviceCmd = o.String("device")
			optOptimizeDeviceSet = o.Set("device")
			optOptimizeGPUAdapter = o.String("gpu-adapter")
			optOptimizeGPUAdapterSet = o.Set("gpu-adapter")
			optOptimizeAllowSoftware = o.Bool("allow-software")
			optOptimizeAllowSoftwareSet = o.Set("allow-software")
			optOptimizeGPUList = o.Bool("gpu-list")
			args = append([]string{"optimize"}, fs.Args()...)
		}
	}

	// Escape has two sub-subcommands: run (default) and extract.
	escapeExtractMode := false
	escapeExtractIndex := 0
	optEscapeGlassDir := ""
	var optEscapeGlassFiles []string
	optEscapeVerbose := false
	optEscapeLogFile := ""
	optEscapeSaveFile := ""
	optEscapePowerSolve := false
	optEscapePowerSolveSurfaces := ""
	optEscapeGlassVariables := false
	optEscapeKeepInfeasible := false
	optEscapeDebug := false
	optEscapeCPUProfile := ""
	optEscapeMemProfile := ""
	optEscapeGorProfile := ""
	optEscapeGOGC := 0
	optEscapeSeedLimit := 0
	optEscapeNoSeeds := false
	if subcommand == "escape" {
		if len(args) >= 2 && args[1] == "extract" {
			escapeExtractMode = true
			escapeExtractIndex = parseEscapeExtractFlags(args[2:])
		} else {
			fs := flag.NewFlagSet("escape", flag.ContinueOnError)
			o := clispec.Bind(clispec.Escape, fs)
			_ = o.Parse(args[1:])
			optEscapeVerbose = o.Bool("verbose")
			optEscapeDiagnostics = o.String("diagnostics")
			optEscapeGlassDir = o.String("glass-dir")
			optEscapeGlassFiles = o.Strings("glass-file")
			optEscapeLogFile = o.String("log")
			optEscapeSaveFile = o.String("save")
			optEscapePowerSolve = o.Bool("power-solve")
			optEscapePowerSolveSurfaces = o.String("power-solve-surfaces")
			optEscapeGlassVariables = o.Bool("glass-variables")
			optEscapeMeritAutoWeighting = o.String("merit-auto-weighting")
			optEscapeMeritAutoWeightingSet = o.Set("merit-auto-weighting")
			optEscapeKeepInfeasible = o.Bool("keep-infeasible")
			optEscapeDebug = o.Bool("debug")
			optEscapeStream = o.String("stream")
			optEscapeStreamSet = o.Set("stream")
			optEscapeCPUProfile = o.String("cpuprofile")
			optEscapeMemProfile = o.String("memprofile")
			optEscapeGorProfile = o.String("gorprofile")
			optEscapeGOGC = o.Int("gogc")
			optEscapeMemLimit = o.String("mem-limit")
			optEscapePhases.cleanDLS = o.String("clean-dls")
			optEscapePhases.cleanDLSSet = o.Set("clean-dls")
			optEscapeSeedLimit = o.Int("seeds")
			optEscapeNoSeeds = o.Bool("no-seeds")
			optEscapeDevice = o.String("device")
			optEscapeDeviceSet = o.Set("device")
			optEscapeGPUAdapter = o.String("gpu-adapter")
			optEscapeGPUAdapterSet = o.Set("gpu-adapter")
			optEscapeAllowSoftware = o.Bool("allow-software")
			optEscapeAllowSoftwareSet = o.Set("allow-software")
			optEscapeGPUList = o.Bool("gpu-list")
			args = append([]string{"escape"}, fs.Args()...)
		}
	}

	// PSO has two sub-subcommands: run (default) and extract.
	psoExtractMode := false
	psoExtractIndex := 0
	optPSOGlassDir := ""
	var optPSOGlassFiles []string
	optPSOVerbose := false
	optPSOLogFile := ""
	optPSOSaveFile := ""
	optPSOPowerSolve := false
	optPSOPowerSolveSurfaces := ""
	optPSOGlassVariables := false
	optPSOKeepInfeasible := false
	optPSOSwarmSize := 0
	optPSOIterations := 0
	optPSOConstraintPenalty := 0.0
	optPSOGbest := ""
	optPSOCPUProfile := ""
	optPSOMemProfile := ""
	optPSOGorProfile := ""
	optPSOGOGC := 0
	optPSOSeedLimit := 0
	optPSONoSeeds := false
	if subcommand == "pso" {
		if len(args) >= 2 && args[1] == "extract" {
			psoExtractMode = true
			psoExtractIndex = parseEscapeExtractFlags(args[2:])
		} else {
			fs := flag.NewFlagSet("pso", flag.ContinueOnError)
			o := clispec.Bind(clispec.PSO, fs)
			_ = o.Parse(args[1:])
			optPSOVerbose = o.Bool("verbose")
			optPSODiagnostics = o.String("diagnostics")
			optPSOGlassDir = o.String("glass-dir")
			optPSOGlassFiles = o.Strings("glass-file")
			optPSOLogFile = o.String("log")
			optPSOSaveFile = o.String("save")
			optPSOPowerSolve = o.Bool("power-solve")
			optPSOPowerSolveSurfaces = o.String("power-solve-surfaces")
			optPSOGlassVariables = o.Bool("glass-variables")
			optPSOMeritAutoWeighting = o.String("merit-auto-weighting")
			optPSOMeritAutoWeightingSet = o.Set("merit-auto-weighting")
			optPSOKeepInfeasible = o.Bool("keep-infeasible")
			optPSOStream = o.String("stream")
			optPSOStreamSet = o.Set("stream")
			optPSOSwarmSize = o.Int("swarm-size")
			optPSOIterations = o.Int("pso-iterations")
			optPSOConstraintPenalty = o.Float("constraint-penalty")
			optPSOGbest = o.String("gbest")
			optPSOCPUProfile = o.String("cpuprofile")
			optPSOMemProfile = o.String("memprofile")
			optPSOGorProfile = o.String("gorprofile")
			optPSOGOGC = o.Int("gogc")
			optPSOMemLimit = o.String("mem-limit")
			optPSOPhases.cleanDLS = o.String("clean-dls")
			optPSOPhases.cleanDLSSet = o.Set("clean-dls")
			optPSOSeedLimit = o.Int("seeds")
			optPSONoSeeds = o.Bool("no-seeds")
			optPSODevice = o.String("device")
			optPSODeviceSet = o.Set("device")
			optPSOGPUAdapter = o.String("gpu-adapter")
			optPSOGPUAdapterSet = o.Set("gpu-adapter")
			optPSOAllowSoftware = o.Bool("allow-software")
			optPSOAllowSoftwareSet = o.Set("allow-software")
			optPSOGPUList = o.Bool("gpu-list")
			args = append([]string{"pso"}, fs.Args()...)
		}
	}

	// Trace has a sub-subcommand: single (CLI one-ray trace).
	traceSingleMode := false
	if subcommand == "trace" {
		if len(args) >= 2 && args[1] == "single" {
			traceSingleMode = true
		}
	}

	// The commands that do not consume a pipeline document from stdin.
	noStdin := subcommand == "query" ||
		(subcommand == "seed" && len(os.Args) == 2)
	data, err := readStdin()
	if err != nil {
		// `query` can evaluate literal expressions / bindings without any
		// document. `seed select` reads a piped sweep/campaign YAML when
		// present, but also works from --dir with no stdin.
		if subcommand == "seed" && len(os.Args) > 2 && os.Args[2] == "merge" && err.Error() == "no input data (pipe YAML into stdin)" {
			// merge also takes every source through --in.
			data = nil
		} else if subcommand == "seed" && len(os.Args) > 2 && os.Args[2] == "select" && err.Error() == "no input data (pipe YAML into stdin)" {
			data = nil
		} else if subcommand == "glass" && len(os.Args) > 2 &&
			(os.Args[2] == "merge" || os.Args[2] == "select") &&
			err.Error() == "no input data (pipe YAML into stdin)" {
			// glass merge/select also take every source through --in.
			data = nil
		} else if !noStdin {
			errExitf("Error reading stdin: %v", err)
		} else {
			data = nil
		}
	}

	var svgComments []string
	if len(data) > 0 && subcommand != "import" && svgmeta.LooksLikeXML(data) {
		doc, err := svgmeta.Extract(data)
		if err != nil {
			errExitf("Error: %v", err)
		}
		if w := doc.HashWarning(); w != "" {
			errOut("Warning: %s", w)
		}
		data = doc.YAML
		svgComments = doc.Comments
	}

	switch subcommand {
	case "chief":
		runChief(data)
	case "trace":
		runTrace(data, traceSingleMode)
	case "paraxial":
		runParaxial(data)
	case "analysis":
		runAnalysis(data)
	case "zoom":
		runZoom(data)
	case "seed":
		runSeedCommand(data)
	case "glass":
		runGlassCommand(data)
	case "tmm":
		runTMM(data)
	case "plot":
		runPlot(data, svgComments)
	case "graph":
		runGraph(data, graphKind, svgComments)
	case "vignette":
		runVignette(data)
	case "optimize":
		if optSnapMode {
			runOptimizeSnap(data, optGlassDir, optGlassFiles)
		} else {
			applyGCPercent(optOptimizeGOGC)
			stop := startCPUProfile(optOptimizeCPUProfile)
			runOptimize(data, optVerbose, optLogFile, optGlassDir, optGlassFiles, optExcludeParams, optPowerSolve, optPowerSolveSurfaces, optGlassVariables)
			stop()
			writeMemGorProfiles(optOptimizeMemProfile, optOptimizeGorProfile)
		}
	case "escape":
		if escapeExtractMode {
			runEscapeExtract(data, escapeExtractIndex, "escape extract")
		} else {
			applyGCPercent(optEscapeGOGC)
			stop := startCPUProfile(optEscapeCPUProfile)
			runEscape(data, optEscapeGlassDir, optEscapeGlassFiles, optEscapeVerbose, optEscapeLogFile, optEscapeSaveFile, optEscapePowerSolve, optEscapePowerSolveSurfaces, optEscapeGlassVariables, optEscapeKeepInfeasible, optEscapeDebug, optEscapeSeedLimit, optEscapeNoSeeds, nil)
			stop()
			writeMemGorProfiles(optEscapeMemProfile, optEscapeGorProfile)
		}
	case "pso":
		if psoExtractMode {
			runEscapeExtract(data, psoExtractIndex, "pso extract")
		} else {
			applyGCPercent(optPSOGOGC)
			stop := startCPUProfile(optPSOCPUProfile)
			runPSO(data, optPSOGlassDir, optPSOGlassFiles, optPSOVerbose, optPSOLogFile, optPSOSaveFile, optPSOPowerSolve, optPSOPowerSolveSurfaces, optPSOGlassVariables, optPSOKeepInfeasible, optPSOSwarmSize, optPSOIterations, optPSOConstraintPenalty, optPSOGbest, optPSOSeedLimit, optPSONoSeeds)
			stop()
			writeMemGorProfiles(optPSOMemProfile, optPSOGorProfile)
		}
	case "import":
		runImport(data)
	case "export":
		runExport(data)
	case "scale":
		runScale(data)
	case "stop":
		runStop(data, stopCmd, stopArgv)
	case "cam":
		if camPruneMode {
			runCamPrune(data)
		} else {
			runCam(data)
		}
	case "asphere":
		runAsphere(data)
	case "focus":
		runFocus(data)
	case "query":
		runQuery(data)
	case "clean":
		runClean(data)
	case "list":
		runList(data)
	default:
		errOut("Error: unknown subcommand %q", subcommand)
		errExitf("Run 'rayweave --help' for usage.")
	}
}

// startCPUProfile begins a pprof CPU profile writing to path and returns a stop
// function that flushes and closes it. A no-op is returned when path is empty.
// Used to wrap the long-running subcommands (escape/optimize/pso).
func startCPUProfile(path string) func() {
	if path == "" {
		return func() {}
	}
	f, err := os.Create(path)
	if err != nil {
		errExitf("Error: --cpuprofile: %v", err)
	}
	if err := pprof.StartCPUProfile(f); err != nil {
		errExitf("Error: --cpuprofile: %v", err)
	}
	return func() {
		pprof.StopCPUProfile()
		f.Close()
	}
}

// applyGCPercent sets the GC target for the compute-heavy commands
// (escape/optimize/pso). An explicit --gogc wins; otherwise a higher target
// (400) trades a little memory for a large reduction in GC, scavenger (madvise)
// and allocator overhead. The GOGC environment variable, when set, is respected.
func applyGCPercent(gogc int) {
	if gogc > 0 {
		debug.SetGCPercent(gogc)
		return
	}
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(400)
	}
}

// Memory-limit CLI options (--mem-limit). They are read by the escape and PSO
// commands after the input has been parsed, so they live at package scope; an
// empty value falls back to optimization.mem_limit_mb.

var (
	optEscapeMemLimit           string
	optEscapeDevice             string
	optEscapeDeviceSet          bool
	optEscapeGPUAdapter         string
	optEscapeGPUAdapterSet      bool
	optEscapeAllowSoftware      bool
	optEscapeAllowSoftwareSet   bool
	optEscapeGPUList            bool
	optPSODevice                string
	optPSODeviceSet             bool
	optPSOGPUAdapter            string
	optPSOGPUAdapterSet         bool
	optPSOAllowSoftware         bool
	optPSOAllowSoftwareSet      bool
	optPSOGPUList               bool
	optOptimizeDeviceCmd        string
	optOptimizeDeviceSet        bool
	optOptimizeGPUAdapter       string
	optOptimizeGPUAdapterSet    bool
	optOptimizeAllowSoftware    bool
	optOptimizeAllowSoftwareSet bool
	optOptimizeGPUList          bool
	optPSOMemLimit              string
)

// --stream (escape/pso) takes an explicit true/false value — the flag package's
// built-in bool flags only accept the `--stream=false` spelling, and the
// documented form is `--stream false` — so the raw string travels here with
// its "was it given?" state: an unset flag must not override the input YAML
// (see escapeStreamEnabled). escape and pso parse their own flag sets; only
// one of the pairs is ever set per run.

var (
	optEscapeStream    string
	optEscapeStreamSet bool
	optPSOStream       string
	optPSOStreamSet    bool
)

// --merit-auto-weighting (optimize/escape/pso): an unset flag leaves
// optimization.merit_auto_weighting untouched; each command parses its own
// flag set, so only one of the three pairs is ever set per run.
var (
	optOptimizeMeritAutoWeighting    string
	optOptimizeMeritAutoWeightingSet bool
	optEscapeMeritAutoWeighting      string
	optEscapeMeritAutoWeightingSet   bool
	optPSOMeritAutoWeighting         string
	optPSOMeritAutoWeightingSet      bool
)

// --diagnostics (optimize/escape/pso): per-cycle tuning diagnostics level.
// Empty/off keeps the existing output; each command parses its own flag set.
var (
	optOptimizeDiagnostics = ""
	optEscapeDiagnostics   = ""
	optPSODiagnostics      = ""
)

// resolveDiagnosticsLevel normalizes a --diagnostics value, rejecting unknown
// levels early (an unrecognised tuning switch must not silently do nothing).
func resolveDiagnosticsLevel(flagValue string) string {
	v := strings.ToLower(strings.TrimSpace(flagValue))
	switch v {
	case "", "off":
		return "off"
	case "summary", "full":
		return v
	default:
		errExitf("Error: --diagnostics %q: want off, summary or full", flagValue)
		return "off"
	}
}

// applyMemLimit applies the Go soft memory limit (runtime/debug.SetMemoryLimit)
// for a long-running compute command. Precedence: the --mem-limit CLI flag, then
// optimization.mem_limit_mb. An empty flag and an absent/zero YAML value leave
// the limit unset (the GOMEMLIMIT environment variable / Go default applies);
// -1 means unlimited. The effective value is written back into the input.
func applyMemLimit(input *types.Input, flagValue string) {
	mb, set := 0.0, false
	if strings.TrimSpace(flagValue) != "" {
		v, err := parseMemLimitMB(flagValue)
		if err != nil {
			errExitf("Error: --mem-limit %q: %v", flagValue, err)
		}
		mb, set = v, true
	} else if input.Optimization != nil && input.Optimization.MemLimitMB != 0 {
		mb, set = input.Optimization.MemLimitMB, true
	}
	if !set {
		return
	}
	debug.SetMemoryLimit(memLimitBytes(mb))
	if input.Optimization != nil {
		input.Optimization.MemLimitMB = mb
	}
}

// parseMemLimitMB parses a memory-limit size: a bare number is MB, and the
// KiB/MiB/GiB (binary) and KB/MB/GB (decimal) suffixes are accepted. A value
// <= 0 means unlimited.
func parseMemLimitMB(s string) (float64, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" {
		return 0, fmt.Errorf("empty value")
	}
	mult := 1.0
	for _, suf := range []struct {
		s string
		m float64
	}{
		{"kib", 1.0 / 1024}, {"mib", 1}, {"gib", 1024},
		{"kb", 1.0 / 1000}, {"mb", 1}, {"gb", 1000},
		{"k", 1.0 / 1024}, {"m", 1}, {"g", 1024},
	} {
		if strings.HasSuffix(s, suf.s) {
			mult = suf.m
			s = strings.TrimSuffix(s, suf.s)
			break
		}
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0, fmt.Errorf("invalid number %q", s)
	}
	if v <= 0 {
		return -1, nil // unlimited
	}
	return v * mult, nil
}

// memLimitBytes converts MB to the debug.SetMemoryLimit argument (<= 0 =
// unlimited).
func memLimitBytes(mb float64) int64 {
	if mb <= 0 {
		return -1
	}
	return int64(mb * (1 << 20))
}

// writeMemGorProfiles writes the heap and goroutine profiles to the given paths
// (skipping empty ones). Called after the CPU profile has been stopped.
func writeMemGorProfiles(memPath, gorPath string) {
	if memPath != "" {
		f, err := os.Create(memPath)
		if err != nil {
			errExitf("Error: --memprofile: %v", err)
		}
		runtime.GC()
		pprof.WriteHeapProfile(f)
		f.Close()
	}
	if gorPath != "" {
		f, err := os.Create(gorPath)
		if err != nil {
			errExitf("Error: --gorprofile: %v", err)
		}
		if p := pprof.Lookup("goroutine"); p != nil {
			p.WriteTo(f, 1)
		}
		f.Close()
	}
}

func readStdin() ([]byte, error) {
	stat, err := os.Stdin.Stat()
	if err != nil {
		return nil, err
	}
	if (stat.Mode() & os.ModeCharDevice) != 0 {
		return nil, fmt.Errorf("no input data (pipe YAML into stdin)")
	}
	return io.ReadAll(os.Stdin)
}
