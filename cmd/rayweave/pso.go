package main

import (
	"github.com/onohiroki/rayweaver/internal/escape"
	"github.com/onohiroki/rayweaver/internal/pso"
	"github.com/onohiroki/rayweaver/internal/types"
)

// runPSO runs the PSO global optimisation: a plain multi-start swarm search
// with no escape-function bumps. It mirrors runEscape but requires
// optimization.pso and drives the exploration phase with a PSO explorer
// instead of DLS. The three-phase cycle (PSO exploration, glass, clean DLS) is
// identical to escape; only the exploration engine differs, and the run keeps
// its settings in optimization.pso throughout — it never borrows
// optimization.escape.
func runPSO(data []byte, glassDir string, glassFiles []string, verbose bool, logFile string, saveBase string, powerSolve bool, powerSolveSurfaces string, glassVariables bool, keepInfeasible bool, swarmSize int, psoIterations int, constraintPenalty float64, gbest string, seedLimit int, noSeeds bool) {
	input := parseYAML[types.Input](data)
	setReferenceWavelength(input.Chief)
	if input.Optimization == nil {
		errExitf("Error: 'optimization' section is required")
	}
	writeBackWavelengthNormalization(&input)
	warnApertureTargetConflicts(input)

	// Apply the Go soft memory limit (CLI --mem-limit wins over
	// optimization.mem_limit_mb); the effective value is written back.
	applyMemLimit(&input, optPSOMemLimit)

	// Apply CLI overrides to the PSO config (CLI wins per 3 principles).
	if swarmSize > 0 {
		input.Optimization.PSO.SwarmSize = swarmSize
	}
	if psoIterations > 0 {
		input.Optimization.PSO.PsoIterations = psoIterations
	}
	if constraintPenalty > 0 {
		input.Optimization.PSO.ConstraintPenalty = constraintPenalty
	}
	if gbest != "" {
		input.Optimization.PSO.Gbest = gbest
	}
	// The selection scale is a closed vocabulary: reject anything else here
	// so a typo cannot silently fall back to the default criterion.
	switch input.Optimization.PSO.Gbest {
	case "", pso.GbestMerit, pso.GbestPenalised:
	default:
		errExitf("Error: gbest must be %q or %q, got %q", pso.GbestMerit, pso.GbestPenalised, input.Optimization.PSO.Gbest)
	}

	// Resolve the power-preserving glass phase.
	psu := effectivePowerSolve(input, powerSolve, powerSolveSurfaces)
	input.Optimization.PowerSolve = psu

	// Create the reporter (and the warning bridge it installs) before the
	// catalog is loaded: an AGF warning raised during that load has to land in
	// the stream, or it is the one plain-text line in a JSONL capture.
	progress, finishProgress := newEscapeProgress(verbose, logFile)
	defer finishProgress()

	gc, _ := openGlass(&input, glassDir, glassFiles...)
	if glassVariables {
		applyGlassVariables(&input, gc)
	}
	if err := validateSharedGlassVariables(&input, gc); err != nil {
		errExitf("Error: %v", err)
	}

	// Build the PSO explorer factory. Each worker gets its own Explorer
	// instance with a unique seed derived from the worker ID. The factory
	// receives the shared Progress from runEscapeCore so PSO-internal events
	// flow through the same writers.
	ratio, _ := minThroughputSettings(input, "pso")
	psoCfg := buildPSOConfig(input.Optimization.PSO)
	if gbest := psoGbestCriterion(input.Optimization.PSO, ratio > 0); gbest != "" {
		psoCfg.Gbest = gbest
	}
	newExplorer := func(progress *escape.Progress, seed int64) escape.Explorer {
		var psoProgress func(string, map[string]any)
		if progress != nil {
			psoProgress = func(event string, fields map[string]any) {
				progress.Event(event, fields)
			}
		}
		return pso.NewExplorer(psoCfg, seed, psoProgress)
	}

	// Delegate to the shared escape core with the PSO explorer factory. The
	// command name is stamped into the output metadata as "pso".
	runEscapeCore(input, gc, progress, saveBase, keepInfeasible, false, "pso", parseSeedSelection(data), seedLimit, noSeeds, newExplorer)
}

// buildPSOConfig translates the PSOConfig (with CLI overrides already applied)
// into a pso.Config, using YAML values directly.
// psoGbestCriterion resolves the effective global-best ranking. When a minimum
// throughput constraint is active and the document leaves gbest unset, the
// swarm ranks its global best on the penalised fitness so an infeasible
// low-merit particle cannot become gbest. An explicit gbest choice is kept.
func psoGbestCriterion(cfg *types.PSOConfig, minThroughput bool) string {
	if cfg == nil || cfg.Gbest != "" {
		if cfg == nil {
			return ""
		}
		return cfg.Gbest
	}
	if minThroughput {
		return pso.GbestPenalised
	}
	return ""
}

func buildPSOConfig(cfg *types.PSOConfig) pso.Config {
	c := pso.DefaultConfig()
	if cfg.SwarmSize > 0 {
		c.SwarmSize = cfg.SwarmSize
	}
	if cfg.PsoIterations > 0 {
		c.PsoIterations = cfg.PsoIterations
	}
	if cfg.Inertia > 0 {
		c.Inertia = cfg.Inertia
	}
	if cfg.Cognitive > 0 {
		c.Cognitive = cfg.Cognitive
	}
	if cfg.Social > 0 {
		c.Social = cfg.Social
	}
	if cfg.VelocityClamp > 0 {
		c.VelocityClamp = cfg.VelocityClamp
	}
	if cfg.InitSpread > 0 {
		c.InitSpread = cfg.InitSpread
	}
	if cfg.ConstraintPenalty > 0 {
		c.ConstraintPenalty = cfg.ConstraintPenalty
	}
	// The selection scale is a named value, so the unset value (empty) keeps
	// the pso.Config default rather than being replaced by it numerically.
	if cfg.Gbest != "" {
		c.Gbest = cfg.Gbest
	}
	// Stall params come from the embedded EscapeConfig (YAML-specifiable); the
	// pso.Config defaults apply when unset.
	if cfg.StallWindowFrac > 0 {
		c.StallWindowFrac = cfg.StallWindowFrac
	}
	if cfg.StallRelTol > 0 {
		c.StallRelTol = cfg.StallRelTol
	}
	return c
}
