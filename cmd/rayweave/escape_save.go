package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/onohiroki/rayweaver/internal/chief"
	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/escape"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/optimize"
	"github.com/onohiroki/rayweaver/internal/ray"
	"github.com/onohiroki/rayweaver/internal/render"
	"github.com/onohiroki/rayweaver/internal/spectral"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/svgmeta"
	"github.com/onohiroki/rayweaver/internal/types"
	"github.com/onohiroki/rayweaver/internal/vignette"
	"gopkg.in/yaml.v3"
)

// escapeFileSaver writes every recorded local minimum to a versioned YAML
// file. With base "result", the first minimum goes to result0.yaml, the second
// to result1.yaml, and so on (discovery order, matching the 0-based store
// index reported by the JSONL minimum events). When a recorded minimum is
// improved, the current resultN.yaml is first renamed to resultN.<version>.yaml
// so the older (worse) version is kept, then the better point is written to
// resultN.yaml. All writes are atomic (temp file + fsync + rename), so a
// killed process never leaves a partially-written file: every minimum found so
// far survives a SIGKILL.
type escapeFileSaver struct {
	mu             sync.Mutex
	stem           string
	ext            string
	format         string // "yaml" or "svg"
	build          func(escape.Point) types.Input
	gc             *glass.Catalog
	progress       *escape.Progress
	keepInfeasible bool
	err            error
}

// newEscapeFileSaver creates a saver writing to base0.<ext>, base1.<ext>, ...
// The format is inferred from the base extension (.svg => SVG, otherwise YAML).
func newEscapeFileSaver(base string, build func(escape.Point) types.Input, gc *glass.Catalog, progress *escape.Progress, keepInfeasible bool) *escapeFileSaver {
	stem, ext := splitSaveBase(base)
	return &escapeFileSaver{stem: stem, ext: ext, format: saveFormat(ext), build: build, gc: gc, progress: progress, keepInfeasible: keepInfeasible}
}

// splitSaveBase separates a user-supplied base name into its stem and
// extension. A trailing .yaml/.yml/.svg suffix is kept as the extension;
// otherwise ".yaml" is used ("result" -> ("result", ".yaml")).
func splitSaveBase(base string) (string, string) {
	ext := filepath.Ext(base)
	switch strings.ToLower(ext) {
	case ".yaml", ".yml", ".svg":
		return strings.TrimSuffix(base, ext), ext
	default:
		return base, ".yaml"
	}
}

// saveCommandLabel names the command a save warning belongs to. A seed save
// runs inside `seed sweep` as well as `seed run`, so the tag follows the
// active subcommand rather than a fixed word.
func saveCommandLabel() string {
	if currentCmd == "" {
		return "rayweave"
	}
	return currentCmd
}

func saveFormat(ext string) string {
	if strings.EqualFold(ext, ".svg") {
		return "svg"
	}
	return "yaml"
}

// record implements escape.RecordHandler. The store invokes it while holding
// its lock (so invocations from parallel workers are already sequential); this
// saver additionally serialises on its own mutex.
func (s *escapeFileSaver) record(idx int, p escape.Point, isNew bool, version int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return
	}
	if !s.keepInfeasible && p.Status == escape.MinStatusInfeasibleBasin {
		return
	}
	input := s.build(p)
	input.GlobalMinimum = &types.GlobalMinimumInfo{
		Index:         idx,
		Merit:         p.Merit,
		Status:        types.GlobalMinimumStatus(statusString(p.Status)),
		InvalidReason: types.InvalidReason(reasonString(p.InvalidReason)),
	}
	docYAML, err := yaml.Marshal(input)
	if err != nil {
		s.err = fmt.Errorf("escape: marshal minimum %d: %w", idx, err)
		return
	}
	data := docYAML
	if s.format == "svg" {
		data, err = renderMinimumSVG(input, docYAML, s.gc)
		if err != nil {
			// Rendering failure should not lose the minimum: fall back to a
			// plain cross-section SVG with the document still embedded.
			errOut("Warning: escape save minimum %d: SVG render failed (%v); saving cross-section without rays", idx, err)
			data, err = renderMinimumSVGPlain(input, docYAML)
			if err != nil {
				s.err = fmt.Errorf("escape: render minimum %d: %w", idx, err)
				return
			}
		}
	}
	current := fmt.Sprintf("%s%d%s", s.stem, idx, s.ext)
	if !isNew && version > 0 {
		archived := fmt.Sprintf("%s%d.%d%s", s.stem, idx, version, s.ext)
		if err := os.Rename(current, archived); err != nil && !os.IsNotExist(err) {
			s.err = fmt.Errorf("escape: rename %s -> %s: %w", current, archived, err)
			return
		}
	}
	if err := writeFileAtomic(current, data); err != nil {
		s.err = fmt.Errorf("escape: write %s: %w", current, err)
		return
	}
	s.progress.Event("minimum_saved", map[string]any{
		"index":   idx,
		"file":    current,
		"merit":   p.Merit,
		"new":     isNew,
		"version": version,
	})
}

// writeFileAtomic writes data to path via a temp file in the same directory,
// an fsync, and a rename, so a crash never leaves a partial file at path.
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

// materializeSingleInput builds a clean, pipeline-compatible Input for the
// single-config system with the variable vector x applied to the surfaces.
// The original input is not mutated; the glass catalog is only read (never
// written), so the saver is safe to run while DLS workers share the catalog.
//
// The back-focus solve runs after the variable application; the declared
// diameters are the beam the optimizer evaluated (the solver never writes a
// clear aperture).
func materializeSingleInput(input types.Input, surfaces []types.Surface, variables []optimize.Variable, x []float64, gc *glass.Catalog) types.Input {
	out := cloneChiefForOutput(input)
	out.Configs = append([]types.Config{}, input.Configs...)
	if len(out.Configs) == 0 {
		out.Configs = []types.Config{{
			ID:     "config1",
			Name:   "Config1",
			Weight: 1.0,
			Active: true,
		}}
	}
	surf, newGlasses := applyEscapeX(surfaces, variables, x, gc)
	// The solve focuses this minimum's own entrance pupil, not the declared one:
	// axial_position/diameter are optimisation variables, and a plane solved at
	// the declared z lands up to 0.8 mm from the minimum's best focus (v50:
	// restoring the declared 15 mm made the saved plane its fixed point to
	// 1e-8 mm while the document's own 19.71 mm asked for 0.30 mm of travel).
	applySavedBackFocusSolve(out, &out.Configs[0], surf, gc, pupilModelForX(&out, variables, x))
	out.Configs[0].Surfaces = surf
	applyPupilVariables(&out, variables, x)
	if len(newGlasses) > 0 && out.GlassCatalog != nil {
		gcCopy := *out.GlassCatalog
		gcCopy.Entries = append(append([]types.Glass{}, out.GlassCatalog.Entries...), newGlasses...)
		out.GlassCatalog = &gcCopy
	}
	finalizeSavedApertures(&out, catalogView(gc, newGlasses), saveCommandLabel())
	return out
}

// materializeMultiInput builds a clean, pipeline-compatible Input for the
// multi-config system with the variable vector x applied to every config.
func materializeMultiInput(input types.Input, opt *types.OptimizationConfig, x []float64, gc *glass.Catalog) types.Input {
	out := cloneChiefForOutput(input)
	out.Configs = append([]types.Config{}, input.Configs...)
	configSurfaces := applyEscapeMulti(input.Configs, opt, x)
	// This minimum's own entrance pupil (see materializeSingleInput).
	pupil := pupilModelForXMulti(&out, opt, x)
	for i := range out.Configs {
		if s, ok := configSurfaces[out.Configs[i].ID]; ok {
			applySavedBackFocusSolve(input, &out.Configs[i], s, gc, pupil)
			out.Configs[i].Surfaces = s
		}
	}
	applyPupilVariablesMulti(&out, opt, x)
	finalizeSavedApertures(&out, gc, saveCommandLabel())
	return out
}

// applySavedBackFocusSolve re-applies the configured back-focus hard solve to a
// materialized minimum so the saved file carries the same image plane the
// optimizer evaluated (the escape's variable-only materialization would
// otherwise keep the template thickness). It mirrors the optimizer's solve type
// selection using the merit schedule's terminal phase (weight_to == 1), so the
// saved minima land on the wavefront/spot best focus the run ends on.
//
// pupilModel is the minimum's own entrance pupil — input's declared
// model with that minimum's pupil-model variables applied (pupilModelForX /
// pupilModelForInput). It is a parameter, not read from input, precisely
// because the declared model is only the seed: taking it from input focused
// every minimum's plane at the declared z while the document it ships carries
// the optimised one (the v50 vp_z sweep, 15 declared against 7.7..28.8 saved).
func applySavedBackFocusSolve(input types.Input, cfg *types.Config, surfaces []types.Surface, gc *glass.Catalog, pupilModel *types.ResolvedPupil) {
	if input.Optimization == nil || input.Optimization.BackFocusSolve == nil || !input.Optimization.BackFocusSolve.Enabled {
		return
	}
	if cfg == nil || gc == nil {
		return
	}
	stopSurface, refWavelength := 0, 0.0
	if input.Chief != nil {
		stopSurface = preparedStopSurface(&input)
		refWavelength = input.Chief.ReferenceWavelength
	}
	bfType := savedBackFocusType(input.Optimization)
	before := append([]types.Surface(nil), surfaces...)
	bfs := input.Optimization.BackFocusSolve
	solved := optimize.ApplyBackFocusSolve(surfaces, bfs, bfType,
		stopSurface, refWavelength, cfg.Fields, cfg.Wavelengths, gc, chiefRayDefinition(input), pupilModel)
	if !solved && realRayFocusType(bfType) {
		// A recorded minimum must never ship the plane it was recorded with:
		// `escape extract` copies these surfaces verbatim, so a wavefront/spot
		// failure would leave an image plane tens of mm out of focus in the
		// deliverable. The paraxial focus is cheap and always evaluable, so it
		// is the fallback (the failure itself was already reported by
		// ApplyBackFocusSolve).
		if optimize.ApplyBackFocusSolve(surfaces, bfs, "paraxial",
			stopSurface, refWavelength, cfg.Fields, cfg.Wavelengths, gc, chiefRayDefinition(input), pupilModel) {
			optimize.Warnf("warning: back-focus solve used the paraxial focus for a recorded minimum")
		}
		return
	}
	if !solved {
		return
	}

	// The probe compares first applications, so take the configured-rays shift
	// before the fixed-point iteration below re-runs the solve.
	firstShift := maxThicknessDelta(before, surfaces)
	if realRayFocusType(bfType) {
		settled := true
		if math.Abs(firstShift) > backFocusFixedPointToleranceMM {
			settled = iterateBackFocusToFixedPoint(input, cfg, surfaces, bfs, bfType, stopSurface, refWavelength, gc, pupilModel)
		}
		_, severe := warnIfBackFocusSamplingUnstable(input, cfg, before, firstShift, bfs, bfType, stopSurface, refWavelength, gc, pupilModel)
		if !settled || severe {
			// A plane that is not its own fixed point, or whose solve changes
			// branch with sampling, must not be shipped: the saved file would
			// disagree with a re-solve (the 199 mm vs 26 mm minimum) and the
			// delivered image plane would be far out of focus. Fall back to
			// the closed-form spot solve, then to paraxial focus.
			fallbackSavedBackFocus(input, cfg, surfaces, before, bfType, !settled, severe, stopSurface, refWavelength, gc, pupilModel)
		}
	}
}

// fallbackSavedBackFocus replaces a non-converged or sampling-unstable
// real-ray back-focus result with a stable solver applied from the pre-solve
// surfaces: spot first (closed form; retried at higher ray counts while the
// sampling probe disagrees), then paraxial. All fallbacks are reported.
func fallbackSavedBackFocus(input types.Input, cfg *types.Config, surfaces, before []types.Surface, bfType string, unsettled, unstable bool, stopSurface int, refWavelength float64, gc *glass.Catalog, pupilModel *types.ResolvedPupil) {
	reason := "did not settle"
	if unstable && !unsettled {
		reason = "was sampling-unstable"
	} else if unstable {
		reason = "did not settle and was sampling-unstable"
	}
	baseRays := input.Optimization.BackFocusSolve.NumRays
	if baseRays <= 0 {
		baseRays = 200
	}
	spotCfg := *input.Optimization.BackFocusSolve
	spotCfg.Type = "spot"
	for attempt := 0; attempt < 3; attempt++ {
		rays := baseRays << attempt
		if rays > 2000 {
			break
		}
		spotCfg.NumRays = rays
		cand := append([]types.Surface(nil), before...)
		if !optimize.ApplyBackFocusSolve(cand, &spotCfg, "spot", stopSurface, refWavelength,
			cfg.Fields, cfg.Wavelengths, gc, chiefRayDefinition(input), pupilModel) {
			continue
		}
		firstShift := maxThicknessDelta(before, cand)
		settled := true
		if math.Abs(firstShift) > backFocusFixedPointToleranceMM {
			settled = iterateBackFocusToFixedPoint(input, cfg, cand, &spotCfg, "spot", stopSurface, refWavelength, gc, pupilModel)
		}
		stillSevere := false
		if settled {
			stillSevere = warnIfBackFocusSamplingUnstableQuiet(input, cfg, before, firstShift, &spotCfg, "spot", stopSurface, refWavelength, gc, pupilModel)
		}
		if settled && !stillSevere {
			copy(surfaces, cand)
			optimize.Warnf("warning: back-focus %s solve %s; used the spot focus at num_rays %d for the recorded minimum",
				bfType, reason, rays)
			return
		}
	}
	// Paraxial focus is analytic and sampling-independent: the safe last
	// resort, and the same fallback the save path uses when the first solve
	// cannot run at all.
	paraxialCfg := *input.Optimization.BackFocusSolve
	paraxialCfg.Type = "paraxial"
	cand := append([]types.Surface(nil), before...)
	if optimize.ApplyBackFocusSolve(cand, &paraxialCfg, "paraxial", stopSurface, refWavelength,
		cfg.Fields, cfg.Wavelengths, gc, chiefRayDefinition(input), pupilModel) {
		copy(surfaces, cand)
		optimize.Warnf("warning: back-focus %s solve %s; used the paraxial focus for the recorded minimum", bfType, reason)
		return
	}
	copy(surfaces, before)
	optimize.Warnf("warning: back-focus %s solve %s and no stable fallback ran; the recorded minimum keeps its pre-solve image plane", bfType, reason)
}

// realRayFocusType reports whether bfType is one of the two real-ray
// back-focus solves. Both derive their plane from a pupil-grid trace, so both
// are fixed-point maps worth iterating to convergence on the save path and both
// are worth the sampling-stability probe; the paraxial solve is neither (it is
// analytic and exact at any sampling).
func realRayFocusType(bfType string) bool {
	return bfType == "wavefront" || bfType == "spot"
}

// backFocusFixedPointToleranceMM is the per-pass image-plane move below which
// the wavefront back-focus solve counts as settled.
const backFocusFixedPointToleranceMM = 0.01

// backFocusMaxPasses bounds the *additional* applications so a map that does
// not converge cannot wander (the initial application in the caller counts as
// pass 0).
const backFocusMaxPasses = 3

// iterateBackFocusToFixedPoint re-applies the wavefront / spot back-focus solve
// until it stops moving the image plane.
//
// The solve is a fixed-point map, not a one-shot correction: it derives the
// dynamic pupil and the best-focus search from the surfaces it is handed, so
// applying it to the materialised (pre-solve) surfaces lands short of its own
// optimum. Observed on a v50 smoke minimum: one application left the plane
// 0.149 mm from the point where re-solving from it returns 2.5e-7 mm. The
// document would be delivered out of focus under its own `all`-plane
// convention even though the solve ran.
//
// The save path re-derives what the DLS could not know (the back-focus hard
// solve, the pupil), so delivering the solve's fixed point rather than its
// first shot is the same kind of correction: the recorded merit is a search
// statistic, the document is the deliverable.
func iterateBackFocusToFixedPoint(input types.Input, cfg *types.Config, surfaces []types.Surface, bfs *types.BackFocusSolveConfig, bfType string, stopSurface int, refWavelength float64, gc *glass.Catalog, pupilModel *types.ResolvedPupil) bool {
	shift := 0.0
	settled := false
	for pass := 1; pass <= backFocusMaxPasses; pass++ {
		snap := append([]types.Surface(nil), surfaces...)
		if !optimize.ApplyBackFocusSolve(surfaces, bfs, bfType,
			stopSurface, refWavelength, cfg.Fields, cfg.Wavelengths, gc, chiefRayDefinition(input), pupilModel) {
			return false
		}
		shift = maxThicknessDelta(snap, surfaces)
		if math.Abs(shift) <= backFocusFixedPointToleranceMM {
			settled = true
			break
		}
	}
	if !settled {
		optimize.Warnf("warning: back-focus solve did not settle after %d passes (%.4f mm still moving); the recorded minimum's image plane is not at its own fixed point",
			backFocusMaxPasses, shift)
	}
	return settled
}

// back-focus sampling-stability probe.
const (
	// backFocusSamplingToleranceMM is the image-plane shift difference between
	// the configured ray count and twice it above which the wavefront
	// back-focus solve counts as sampling-unstable.
	backFocusSamplingToleranceMM = 0.05
	// backFocusSamplingRelTolerance is that tolerance as a fraction of the
	// larger of the two shifts. A solve that already moves the plane by
	// several mm can afford a proportionally larger disagreement - the peak
	// search's own resolution scales with it - while a solve whose shift is
	// near zero is judged on the absolute value alone, which is exactly the
	// failure being caught: 0.03 mm at 128 rays against 0.30 mm at 400 on a
	// v49 minimum (a different extremum), as opposed to -5.885 against
	// -5.951 mm (1.1%, the same extremum).
	backFocusSamplingRelTolerance = 0.02
)

// backFocusSamplingUnstable reports whether the plane solved at the configured
// ray count and the plane solved at twice it disagree beyond tolerance.
func backFocusSamplingUnstable(applied, probe float64) bool {
	tol := backFocusSamplingToleranceMM
	if rel := backFocusSamplingRelTolerance * math.Max(math.Abs(applied), math.Abs(probe)); rel > tol {
		tol = rel
	}
	return math.Abs(probe-applied) > tol
}

// backFocusSamplingWarned dedupes the warning: a minimum is materialised twice
// per record (the standalone --save file and the aggregated document), so
// without this the identical message is emitted twice within the same
// millisecond.
var backFocusSamplingWarned sync.Map

// warnIfBackFocusSamplingUnstable re-runs the wavefront / spot back-focus
// solve at twice the configured ray count from the same starting plane. The
// wavefront solve maximises the coherent PSF peak, which is sampling-sensitive
// for aberrated field sets: at back_focus_solve.num_rays 128 the search can
// settle on a different extremum than at 200+, quietly shipping a minimum
// ~0.3 mm out of focus while every other gate still passes (the delivered MTF
// collapses). The spot solve is a closed-form quadratic of the traced rays and
// is far more stable, but it reads the same sampling, so it is probed the same
// way. This runs once per recorded minimum, so the extra solve is free.
func warnIfBackFocusSamplingUnstable(input types.Input, cfg *types.Config, before []types.Surface, appliedShift float64, src *types.BackFocusSolveConfig, bfType string, stopSurface int, refWavelength float64, gc *glass.Catalog, pupilModel *types.ResolvedPupil) (unstable, severe bool) {
	unstable, severe, msg := probeBackFocusSampling(input, cfg, before, appliedShift, src, bfType, stopSurface, refWavelength, gc, pupilModel)
	if !unstable {
		return false, false
	}
	if _, loaded := backFocusSamplingWarned.LoadOrStore(msg, struct{}{}); !loaded {
		optimize.Warnf("%s", msg)
	}
	return unstable, severe
}

// warnIfBackFocusSamplingUnstableQuiet is the probe used while selecting a
// fallback: it returns only whether the instability is severe, without
// printing the primary warning, so the save path reports the fallback it
// actually adopted.
func warnIfBackFocusSamplingUnstableQuiet(input types.Input, cfg *types.Config, before []types.Surface, appliedShift float64, src *types.BackFocusSolveConfig, bfType string, stopSurface int, refWavelength float64, gc *glass.Catalog, pupilModel *types.ResolvedPupil) bool {
	_, severe, _ := probeBackFocusSampling(input, cfg, before, appliedShift, src, bfType, stopSurface, refWavelength, gc, pupilModel)
	return severe
}

// backFocusSamplingSevere reports whether the probe disagreement means the
// solve picked a different extremum rather than merely resolving a large
// defocus shift slightly differently: opposite signs, or more than 10% of the
// larger shift. The 2% warning threshold stays sensitive, while the save-path
// fallback fires only for a genuine branch change.
func backFocusSamplingSevere(applied, probe float64) bool {
	if applied*probe < 0 && math.Abs(probe-applied) > backFocusSamplingToleranceMM {
		return true
	}
	mx := math.Max(math.Abs(applied), math.Abs(probe))
	return math.Abs(probe-applied) > math.Max(backFocusSamplingToleranceMM, 0.10*mx)
}

func probeBackFocusSampling(input types.Input, cfg *types.Config, before []types.Surface, appliedShift float64, src *types.BackFocusSolveConfig, bfType string, stopSurface int, refWavelength float64, gc *glass.Catalog, pupilModel *types.ResolvedPupil) (bool, bool, string) {
	if src == nil {
		return false, false, ""
	}
	// Above this the doubling is too expensive to be worth probing, and a
	// system that is unstable at 4000 rays has a different problem.
	if src.NumRays > 2000 {
		return false, false, ""
	}
	probe := *src
	if probe.NumRays > 0 {
		probe.NumRays *= 2
	} else {
		probe.NumRays = 400 // twice the 200-ray default of the real-ray solves
	}
	retry := append([]types.Surface(nil), before...)
	if !optimize.ApplyBackFocusSolve(retry, &probe, bfType, stopSurface, refWavelength,
		cfg.Fields, cfg.Wavelengths, gc, chiefRayDefinition(input), pupilModel) {
		return false, false, ""
	}
	altShift := maxThicknessDelta(before, retry)
	if !backFocusSamplingUnstable(appliedShift, altShift) {
		return false, false, ""
	}
	effRays := src.NumRays
	if effRays <= 0 {
		effRays = 200 // the real-ray solves' default
	}
	msg := fmt.Sprintf(
		"warning: back-focus solve is sampling-unstable: the image plane moves %.4f mm at num_rays %d but %.4f mm at %d rays (tolerance %.2f mm or 2%% of the larger shift); raise optimization.back_focus_solve.num_rays so the recorded minimum is not shipped out of focus",
		appliedShift, effRays, altShift, probe.NumRays,
		math.Max(backFocusSamplingToleranceMM, backFocusSamplingRelTolerance*math.Max(math.Abs(appliedShift), math.Abs(altShift))))
	return true, backFocusSamplingSevere(appliedShift, altShift), msg
}

// savedBackFocusType resolves the focus type to use for a saved minimum: the
// merit schedule's terminal phase type (the mode whose weight_to == 1) when one
// is declared, else the fixed back-focus type (default paraxial).
func savedBackFocusType(opt *types.OptimizationConfig) string {
	if opt != nil && opt.MeritSchedule != nil {
		best, bestW := "", 0.0
		for _, m := range opt.MeritSchedule.Modes {
			if m.BackFocusType != "" && m.WeightTo >= bestW {
				best, bestW = m.BackFocusType, m.WeightTo
			}
		}
		if best != "" {
			return best
		}
	}
	if opt != nil && opt.BackFocusSolve != nil && opt.BackFocusSolve.Type != "" {
		return opt.BackFocusSolve.Type
	}
	return "paraxial"
}

// renderMinimumSVG renders a materialized minimum as an SVG with marginal rays.
// The embedded document is docYAML (the same YAML that --save would write).
// If chief/trace fails for a config, that config is drawn without rays and a
// warning is emitted; the save itself still succeeds.
func renderMinimumSVG(input types.Input, docYAML []byte, gc *glass.Catalog) ([]byte, error) {
	return renderMinimumSVGWithFallback(input, nil, docYAML, gc)
}

// renderMinimumSVGWithFallback is like renderMinimumSVG but, when a config's ray
// solve fails on input, retries with rayFallback (e.g. the entrance-pupil form
// of a materialized-stop document) so the diagram still shows rays.
func renderMinimumSVGWithFallback(input types.Input, rayFallback *types.Input, docYAML []byte, gc *glass.Catalog) ([]byte, error) {
	panels, err := buildMinimumPanels(input, rayFallback, gc, true)
	if err != nil {
		return nil, err
	}
	return encodeMinimumSVG(panels, docYAML)
}

// renderMinimumSVGPlain renders a materialized minimum as a cross-section SVG
// with no rays. It is the fallback when ray generation fails.
func renderMinimumSVGPlain(input types.Input, docYAML []byte) ([]byte, error) {
	panels, err := buildMinimumPanels(input, nil, nil, false)
	if err != nil {
		return nil, err
	}
	return encodeMinimumSVG(panels, docYAML)
}

func encodeMinimumSVG(panels []render.Panel, docYAML []byte) ([]byte, error) {
	if len(panels) == 0 {
		return nil, fmt.Errorf("no configs to render")
	}
	meta := svgmeta.PlotMeta{
		SchemaVersion:   1,
		RayweaveVersion: versionText(),
		Attrs: map[string]string{
			"lens-width":   "1.5",
			"ray-width":    "1.5",
			"scale":        "0",
			"right-margin": "20",
			"fan-rays":     "11",
			"invalid-rays": "hide",
		},
	}
	var svg string
	if len(panels) == 1 {
		svg = render.LensSVG(panels[0].Config, docYAML, nil, meta, true)
	} else {
		svg = render.MultiLensSVG(panels, docYAML, nil, meta, true)
	}
	return []byte(svg), nil
}

func buildMinimumPanels(input types.Input, rayFallback *types.Input, gc *glass.Catalog, withRays bool) ([]render.Panel, error) {
	if len(input.Configs) == 0 {
		return nil, fmt.Errorf("no configs")
	}
	pol := types.NewCircularJones(true)
	if input.Rays != nil {
		pol = input.Rays.Polarization
	}
	// Work on config copies with the runtime pupil cleared: a cloned document
	// (the seed save) can carry the optimiser's prepared pupil, which describes
	// the surfaces that evaluation used, not the ones drawn here.
	configs := make([]types.Config, len(input.Configs))
	copy(configs, input.Configs)
	for i := range configs {
		configs[i].PreparedPupil = nil
	}
	input.Configs = configs
	stopSurfaceID := preparedStopSurface(&input)
	refSurface := chiefRefSurface(input)

	panels := make([]render.Panel, 0, len(input.Configs))
	for i := range input.Configs {
		cfg := input.Configs[i]
		surfaces := append([]types.Surface(nil), cfg.Surfaces...)
		surface.Precompute(surfaces)

		var chiefRays []types.ChiefRayResult
		var rays *types.RayInput
		if withRays && gc != nil && input.Chief != nil {
			label := configLabel(input.Configs, i)
			// Resolve the config the way `vignette` does: fit the clear
			// apertures and the per-field vignetting, so the drawn bundle is the
			// one the document's own rims pass. The saved diagram then matches
			// `vignette | trace | plot` instead of an
			// unvignetted fan of marginal rays.
			drawn, err := vignetteRaysForSave(input, cfg, surfaces, gc, pol, label)
			if err == nil {
				surfaces = drawn.Surfaces
				surface.Precompute(surfaces)
				chiefRays, rays = drawn.ChiefRays, drawn.Rays
				stopSurfaceID = drawn.Stop
			} else {
				// The vignette fit can refuse a geometry the plain chief solve
				// still traces; keep drawing that rather than losing the rays.
				chiefRays, rays, err = solveChiefMarginalForSave(input, cfg, surfaces, gc, pol)
				if err != nil && rayFallback != nil && rayFallback.Chief != nil {
					fbCfg := cfg
					if i < len(rayFallback.Configs) {
						fbCfg = rayFallback.Configs[i]
					}
					// A materialized stop can break chief/marginal resolution
					// while the entrance-pupil form still traces; draw rays from
					// the fallback.
					if chiefRays2, rays2, err2 := solveChiefMarginalForSave(*rayFallback, fbCfg, surfaces, gc, pol); err2 == nil {
						errOut("Warning: %s save: config %q: ray solve failed with materialized stop (%v); drew rays with entrance pupil", saveCommandLabel(), label, err)
						chiefRays, rays, err = chiefRays2, rays2, nil
					}
				}
				if err != nil {
					errOut("Warning: %s save: config %q: chief/marginal rays unavailable (%v); drawing cross-section without rays", saveCommandLabel(), label, err)
				}
			}
		}

		renderCfg := render.Config{
			Surfaces:       surfaces,
			GlassMap:       buildMinimumGlassMap(input, surfaces),
			LensWidth:      1.5,
			RayWidth:       1.5,
			ScaleOverride:  0,
			RightMarginPct: 20,
			MaxFanRays:     11,
			InvalidRays:    render.InvalidRayHide,
			StopSurfaceID:  stopSurfaceID,
			ChiefRays:      chiefRays,
		}
		if len(chiefRays) > 0 {
			rayList := gatherTraceRays(rays, chiefRays, pol)
			if len(rayList) > 0 {
				engine := ray.NewEngine(gc, nil)
				renderCfg.Results = traceRayList(rayList, surfaces, engine, false, false, false, pol, configLabel(input.Configs, i))
			}
		}

		panels = append(panels, render.Panel{
			Config:      renderCfg,
			ImagePlaneZ: referenceSurfaceZ(surfaces, refSurface),
		})
	}
	return panels, nil
}

// saveRays is one config's drawn bundle: the chief rays, the marginal rays of
// every field the system could form, and the settled surfaces they were traced
// on.
type saveRays struct {
	ChiefRays []types.ChiefRayResult
	Rays      *types.RayInput
	Surfaces  []types.Surface
	Stop      int
}

// vignetteRaysForSave resolves one config the way the `vignette` command does:
// it fits the clear diameters and the per-field vignetting on a render copy of
// the surfaces, then reports the chief rays and the extreme surviving marginal
// rays of every field. A field the system cannot form is dropped with the same
// warning the command prints, so the diagram never draws a field the document
// does not declare.
func vignetteRaysForSave(input types.Input, cfg types.Config, surfaces []types.Surface, gc *glass.Catalog, pol types.JonesVector, label string) (saveRays, error) {
	out := saveRays{Surfaces: surfaces}
	if input.Chief == nil {
		return out, fmt.Errorf("no chief section")
	}
	fields := configPupilFields(&input, &cfg)
	if len(fields) == 0 {
		return out, fmt.Errorf("no fields")
	}
	wavelength := input.Chief.ReferenceWavelength
	if wavelength <= 0 {
		wavelength = types.DefaultWavelength
	}
	// These are the saved surfaces, not the optimiser's evaluation system: a
	// cached pupil from that evaluation would size the grid for other surfaces
	// (and can silently drop every off-axis field).
	cfg.PreparedPupil = nil
	cfg.Surfaces = surfaces
	pupil, ok := preparePupilFor(&input, &cfg, fields, wavelength, gc)
	if !ok {
		return out, fmt.Errorf("cannot prepare the entrance pupil")
	}
	sizing, err := vignetteSizingWavelengths(&input, &cfg, wavelength)
	if err != nil {
		return out, err
	}
	iterations, clearanceMM := documentVignetteSettings(input.Vignette)
	res := vignette.Run(surfaces, vignette.Options{
		Fields:        fields,
		RefSurface:    input.Chief.ReferenceSurface,
		StopSurface:   pupil.StopSurface,
		Pupil:         &pupil,
		NumRays:       input.Chief.NumRays,
		GridType:      input.Chief.GridType,
		Wavelength:    wavelength,
		Wavelengths:   sizing,
		ClearanceMM:   clearanceMM,
		Iterations:    iterations,
		RayDefinition: chiefRayDefinition(input),
	}, gc)
	if len(res.ChiefRays) == 0 {
		return out, fmt.Errorf("no field resolved")
	}
	warnFieldSkips(label, res.FieldSolutions)

	out.ChiefRays = make([]types.ChiefRayResult, 0, len(res.ChiefRays))
	for _, r := range res.ChiefRays {
		cr := types.ChiefRayResult{
			FieldAngle:          r.FieldAngle,
			ChiefRay:            r.ChiefRay,
			ImageHeight:         r.ImageHeight,
			EntrancePupil:       r.EntrancePupil,
			ExitPupil:           r.ExitPupil,
			SpotStats:           r.SpotStats,
			EffectiveVignetting: r.EffectiveVignetting,
		}
		if input.Chief.DumpMap && len(r.GridPoints) > 0 {
			cr.GridPoints = r.GridPoints
		}
		out.ChiefRays = append(out.ChiefRays, cr)
	}
	rays := make([]types.Ray, 0, 2*len(res.Fields))
	for _, f := range res.Fields {
		if f.MarginalUpper != nil {
			rays = append(rays, *f.MarginalUpper)
		}
		if f.MarginalLower != nil {
			rays = append(rays, *f.MarginalLower)
		}
	}
	out.Rays = &types.RayInput{Polarization: pol, Rays: rays}
	out.Surfaces = res.Surfaces
	out.Stop = res.StopSurface
	return out, nil
}

// documentVignetteSettings is the `vignette` command's effective setting for a
// document that carries no flags: a value in the `vignette:` section wins,
// else the command's built-in default.
func documentVignetteSettings(v *types.VignetteConfig) (iterations int, clearanceMM float64) {
	iterations, clearanceMM = vignette.DefaultIterations, vignette.DefaultClearanceMM
	if v == nil {
		return
	}
	if v.Iterations > 0 {
		iterations = v.Iterations
	}
	if v.ClearanceMM > 0 {
		clearanceMM = v.ClearanceMM
	}
	return
}
func buildMinimumGlassMap(input types.Input, surfaces []types.Surface) map[string]render.GlassInfo {
	out := types.Output{Input: input}
	if out.GlassCatalog == nil && input.GlassCatalog != nil {
		out.GlassCatalog = input.GlassCatalog
	}
	return buildGlassMap(out, surfaces)
}

// solveChiefMarginalForSave computes chief rays and marginal rays for one
// config of a materialized minimum. It does not resize apertures.
func solveChiefMarginalForSave(input types.Input, cfg types.Config, surfaces []types.Surface, gc *glass.Catalog, pol types.JonesVector) ([]types.ChiefRayResult, *types.RayInput, error) {
	if input.Chief == nil {
		return nil, nil, fmt.Errorf("no chief section")
	}
	// Trace and pupil preparation must see the same surfaces: the caller passes
	// a prepared copy (cam/stop applied) that may differ from cfg.Surfaces.
	cfg.Surfaces = surfaces
	chiefIn := *input.Chief
	wavelength := chiefIn.ReferenceWavelength
	if wavelength <= 0 {
		wavelength = types.DefaultWavelength
	}

	fields := fieldDefsFromItems(cfg.Fields)
	if len(fields) == 0 {
		fields = resolveConfigFieldDefs(input, nil)
	}
	if len(fields) == 0 {
		return nil, nil, fmt.Errorf("no fields")
	}

	samples := spectral.DesignSamples(cfg.Wavelengths)
	if !strings.EqualFold(chiefIn.WavelengthSet, spectral.ModeDesign) {
		switch {
		case strings.EqualFold(chiefIn.WavelengthSet, spectral.ModeSpectral):
			list, err := spectral.SpectralSamples(input.Spectrum, 0)
			if err == nil {
				samples = list
			}
		case strings.EqualFold(chiefIn.WavelengthSet, spectral.ModeCustom):
			list, err := spectral.CustomSamples(chiefIn.Wavelengths)
			if err == nil {
				samples = list
			}
		default:
			if len(samples) == 0 {
				samples = spectral.DesignSamples(cfg.Wavelengths)
			}
		}
	}
	if len(samples) == 0 {
		samples = []types.WavelengthSample{{Value: wavelength, Weight: 1, RawWeight: 1}}
	}

	configWavelengths := make([]float64, len(samples))
	for i, s := range samples {
		configWavelengths[i] = s.Value
	}

	// Prepare the pupil for these surfaces: a cached cfg.PreparedPupil may
	// describe the optimiser's evaluation system, not the saved one, and a
	// stale pupil silently drops off-axis fields.
	cfg.PreparedPupil = nil
	var pupilModel *types.ResolvedPupil
	if p, ok := preparePupilFor(&input, &cfg, fields, wavelength, gc); ok {
		pupilModel = &p
	}
	stop := preparedStopSurface(&input)
	if pupilModel != nil {
		stop = pupilModel.StopSurface
	}
	sys := input.System
	sys.Surfaces = surfaces
	sys.StopSurface = stop

	results := chief.DetermineChiefRaysGridMode(
		sys,
		fields,
		chiefIn.ReferenceSurface,
		chiefIn.NumRays,
		gc,
		pol,
		wavelength,
		false,
		chiefIn.GridType,
		chiefIn.PassThrough,
		nil,
		configWavelengths,
		pupilModel,
		chiefIn.NumRings, chiefIn.NumSpokes,
		chiefIn.ChiefRayDefinition,
	)
	// Draw what resolved: a partly-resolved config should still show the rays
	// that did trace, rather than dropping the whole diagram.
	usable := make([]chief.Result, 0, len(results))
	skipped := 0
	for i := range results {
		if results[i].FieldSolution.Resolved {
			usable = append(usable, results[i])
		} else {
			skipped++
		}
	}
	if skipped > 0 {
		errOut("Warning: %s save: %d field(s) unresolved; drawing rays for resolved fields only", saveCommandLabel(), skipped)
	}
	if len(usable) == 0 {
		if err := chiefResolutionError(results); err != nil {
			return nil, nil, err
		}
		return nil, nil, fmt.Errorf("no usable chief rays")
	}

	chiefRays := make([]types.ChiefRayResult, len(usable))
	for i, res := range usable {
		white, lateral := chief.SummarizeWavelengths(res.Wavelengths, samples, wavelength)
		chiefRays[i] = types.ChiefRayResult{
			WhiteSpotStats:      white,
			LateralColor:        lateral,
			FieldAngle:          res.FieldAngle,
			ChiefRay:            res.ChiefRay,
			ImageHeight:         res.ImageHeight,
			EntrancePupil:       res.EntrancePupil,
			SpotStats:           res.SpotStats,
			PrescribedTotal:     res.PrescribedTotal,
			PrescribedTraced:    res.PrescribedTraced,
			RayFan:              res.RayFan,
			Wavelengths:         res.Wavelengths,
			EffectiveVignetting: res.EffectiveVignetting,
		}
	}

	engine := ray.NewEngine(gc, nil)
	marginal := make([]types.Ray, 0)
	for fi, r := range usable {
		path := dls.BuildPath(surfaces)
		marginal = append(marginal, chief.MarginalRays(fi, r, stop, surfaces, engine, wavelength, path, pol)...)
	}
	if len(marginal) == 0 {
		return chiefRays, &types.RayInput{Polarization: pol}, nil
	}
	return chiefRays, &types.RayInput{Polarization: pol, Rays: marginal}, nil
}

func chiefResolutionError(results []chief.Result) error {
	msgs := chief.FieldResolutionWarnings("", results)
	if len(msgs) == 0 {
		return nil
	}
	return fmt.Errorf("%s", msgs[0])
}
