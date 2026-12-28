package main

import (
	"fmt"
	"math"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/onohiroki/rayweaver/internal/chief"
	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/optimize"
	"github.com/onohiroki/rayweaver/internal/paraxial"
	"github.com/onohiroki/rayweaver/internal/ray"
	"github.com/onohiroki/rayweaver/internal/seedgpu"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

// gpuScreen is the device-side pre-screen of a batch. It applies the variables,
// solves the cam, checks the first-order and geometry gates, traces the real-ray
// grid and measures the spot score. A sample that survives leaves with the cam
// solution, the score and the beam footprint, so the CPU need not trace the
// chief grid again; the seed still re-measures every kept seed on the CPU before
// it is reported, and a run whose configs the device cannot trace falls back to
// the CPU for the whole sample.
type gpuScreen struct {
	dev    *seedgpu.Device
	cfgs   []gpuScreenCfg
	cam    seedgpu.CamOptions
	geo    seedgpu.GeometryOptions
	margin float64
	// rings/spokes are the screen's pupil grid: 3x8 (25 rays) by default, the
	// cheapest filter that still correlates with the CPU's grid. A denser grid
	// rejects more of what the CPU would reject, leaving less CPU confirmation.
	rings  int
	spokes int
	// band widens the rejection threshold: a miss inside margin..margin+band is
	// handed to the CPU instead of being rejected, so a screen measurement that
	// is slightly pessimistic (its cam runs in f32) cannot throw away a sample
	// the CPU would accept. 0 rejects at the margin (docs/seed.md).
	band float64
	// gate is the context the screen judges with. The back-focus gate is
	// switched off, because the cam's minimum-motion solution puts the focus
	// somewhere the CPU's Newton would not (the BFD then differs); that gate
	// stays with the CPU.
	gate *seedContext
	// score reports whether every ray-gated config is traceable on the device,
	// so a kept seed still needs its CPU re-measurement.
	score bool
	// deferClasses is the set of miss classes the screen hands to the CPU
	// (screenDeferClassList, or RAYWEAVE_SEED_DEFER_CLASSES). A class it does
	// not keep is rejected on the device with the screen's own measurement.
	deferClasses map[string]bool
	// first/rest split the staged evaluation: the first pass screens `first`
	// alone, and only its survivors are handed to `rest`.
	first []gpuScreenCfg
	rest  []gpuScreenCfg
}

// gpuScreenCfg is one config's screen setup: where its cam surfaces are, its
// first-order targets, and the fields whose grid the device traces.
type gpuScreenCfg struct {
	id string
	// camIDs are the cam surfaces as IDs, resolved against the prepared
	// (materialized) surface list of each sample: inserting a stop shifts every
	// index, so an index cannot be resolved once per run.
	camIDs []int
	// solveCam is false for the staged first pass: its airspaces are sampled,
	// not solved, and its EFL comes from the closing curvature.
	solveCam bool
	// target is the config's EFL magnitude; camTarget carries the sign its
	// reflections imply (negative after an odd number of mirrors), which the cam
	// kernel needs to stay on the branch the document describes.
	target    float64
	camTarget float64
	stop      int
	stopR     float64
	pupilR    float64
	virtual   bool
	weight    float64
	rayGate   bool
	// scorable is true when this config's fields can be traced on the device:
	// a virtual entrance pupil (a fixed pupil, no dynamic iteration), on-axis
	// spheres or flats, and a grid score (the fan stays on the CPU).
	scorable bool
	fields   []gpuScreenField
	// outermost is the field that defines the widest angle, or -1 when every
	// field is on axis.
	outermost int
}

// gpuScreenField is one field as the device traces it.
type gpuScreenField struct {
	field  types.FieldDef
	weight float64
}

// screenMargin is how far outside a limit the GPU must be before it rejects. A
// sample between the boundary and the margin goes to the CPU: f32 and a
// least-norm cam step can differ from the CPU at the edge, and a false
// rejection would silently shrink the feasible set.
const screenMargin = 1.10

// The screen's default pupil grid: 3 rings and 8 spokes, 25 rays including the
// chief.
const (
	defaultScreenRings  = 3
	defaultScreenSpokes = 8
)

func screenMarginOf(ctx *seedContext) float64 {
	if ctx.screenMargin >= 1 {
		return ctx.screenMargin
	}
	return screenMargin
}

func screenRingsOf(ctx *seedContext) int {
	if ctx.screenRings > 0 {
		return ctx.screenRings
	}
	return defaultScreenRings
}

func screenSpokesOf(ctx *seedContext) int {
	if ctx.screenSpokes > 0 {
		return ctx.screenSpokes
	}
	return defaultScreenSpokes
}

// screenDeferRatio bounds the field verdicts the device hands to the CPU: a
// height or chief miss this many times outside its tolerance is a field the
// prescription cannot form, not a kernel approximation, and the CPU would
// reject it too. Deferring only the near misses keeps the CPU confirmation for
// the boundary samples that decide a seed (docs/seed.md).
const screenDeferRatio = 10.0

// screenDeferClassList is the measured set of field/beam misses the screen
// hands to the CPU. It is a measurement, not an assumption: the confirmation is
// the device path's dominant cost, and a class the CPU rejects almost every
// time is a class the screen can judge itself. The deferred set on the aligned
// profile (500 k draws) and the CPU's acceptance per class:
//
//	chief:wide      23 972 deferred,   18 accepted (0.08 %)
//	comatic:height   4 186 deferred,  501 accepted (12 %)
//	height_flip      2 276 deferred,    8 accepted (0.35 %)
//	edge               200 deferred,    7 accepted (3.5 %)
//	height              44 deferred,    0 accepted
//
// The chief class is therefore *not* deferred: it is 78 % of the confirmation
// and its CPU-accepted samples did not change the saved set on either campaign
// shape (13 saved / 11 usable with and without it, 2.5 M draws). The other three
// are kept - the comatic class is where the seeds live (501 of 4 186 accepted),
// and the height and edge classes are small.
//
// The air-gap-at-beam class (gateAirAtBeam, the same beam envelope the edge gate
// reads) was added later, from the B3 measurement: of 270 such rejections the
// CPU accepted 86 (32 %), the largest error of any class. Deferring it recovers
// 11 feasible and 3 saved per 2.5 M draws for about a second. The height-flip
// class is the next largest error (0.35 %) but costs ~2 s for two feasible, so
// it stays device-final.
//
// RAYWEAVE_SEED_DEFER_CLASSES overrides it (a comma list) for a measurement.
var screenDeferClassList = []string{"comatic", "height", "edge", "air"}

// keepDeferral reports whether a miss of one class is handed to the CPU: the
// class must be one the screen keeps deferring, the miss must be close enough
// to its tolerance to be a boundary case, and field confirmation must be on.
// A miss this far outside is a prescription that cannot form the field, and the
// CPU rejects those too.
func (s *gpuScreen) keepDeferral(class string, violation float64) bool {
	return s.gate.confirmField && violation <= screenDeferRatio && s.deferClasses[class]
}

// seedDeferClassSet is the deferral class set for one screen:
// screenDeferClassList, or the comma list in RAYWEAVE_SEED_DEFER_CLASSES.
func seedDeferClassSet() map[string]bool {
	classes := screenDeferClassList
	if v := os.Getenv("RAYWEAVE_SEED_DEFER_CLASSES"); v != "" {
		classes = strings.Split(v, ",")
	}
	out := make(map[string]bool, len(classes))
	for _, c := range classes {
		out[strings.TrimSpace(c)] = true
	}
	return out
}

// dumpScreenGrid writes one deferred field's device grid numbers when
// RAYWEAVE_SEED_GRID_DUMP is set, keyed by the sample index so the CPU's dump
// of the same sample lines up with it.
func dumpScreenGrid(cfgID string, index, field int, want, violation float64, r seedgpu.TraceResult) {
	if os.Getenv("RAYWEAVE_SEED_GRID_DUMP") == "" {
		return
	}
	errOut("seed-grid-dev idx=%d cfg=%s field=%d want=%.5f cent=%.6f n=%d sumX=%.6f sumY=%.6f angle=%.6f aimed=%v aim=%.6f viol=%.3f",
		index, cfgID, field, want, r.ImageHeight, r.Surviving, r.SumX, r.SumY, r.AngleDeg, r.Aimed, r.Aim, violation)
}

// rejects reports whether a violation is far enough outside its limit to be
// rejected on the device. A miss inside the confirmation band is not a verdict:
// the sample goes to the CPU, which judges it with its own gates (and its own
// gates.margin). The band is how the device path avoids throwing away samples its
// f32 cam and paraxial kernels merely measure pessimistically.
func (s *gpuScreen) rejects(violation float64) bool {
	return violation > s.margin+s.band
}

// newGPUScreen prepares the screen from a resolved document. It returns nil when
// the device is the CPU path or the document has no cam to solve, in which case
// the seed behaves exactly as before.
func newGPUScreen(dev *seedgpu.Device, input types.Input, configs []optimize.ConfigInput, ctx *seedContext) *gpuScreen {
	if dev == nil || dev.CPU() || input.Cam == nil || len(input.Cam.Surfaces) == 0 {
		return nil
	}
	s := &gpuScreen{
		dev: dev,
		cam: seedgpu.CamOptions{
			MaxIterations: input.Cam.MaxIterations,
			MinAirspace:   input.Cam.MinAirspace,
			MaxAirspace:   input.Cam.MaxAirspace,
			MotionWeight:  input.Cam.MotionWeight,
		},
		geo: seedgpu.GeometryOptions{
			MinGap:  ctx.minGap,
			MaxGap:  ctx.maxGap,
			MinEdge: ctx.minEdge,
		},
		margin: screenMarginOf(ctx),
		band:   ctx.confirmBand,
		rings:  screenRingsOf(ctx),
		spokes: screenSpokesOf(ctx),
	}
	s.deferClasses = seedDeferClassSet()
	// The screen judges the same first-order gates the CPU does, including the
	// drawn position's back-focus floor. Leaving it to the CPU made the screen
	// accept a third of the stage-1 draws the CPU rejects with `bfd` (a 10 mm
	// short back focus is not a boundary case), which put the two paths'
	// near-miss lists — and with them the cascade's centres — on different
	// samples. The screen's 10 % margin keeps a boundary sample on the CPU, and
	// the confirmation band widens that by a further margin for the samples the
	// screen's own f32 measurement only just fails.
	gateCopy := *ctx
	s.gate = &gateCopy
	for ci := range configs {
		cfg := &configs[ci]
		fields := fieldDefsFromItems(cfg.Fields)
		rayGated := ctx.rayGate[cfg.ID] && len(fields) > 0
		index := make(map[int]int, len(cfg.Surfaces))
		for i := range cfg.Surfaces {
			index[cfg.Surfaces[i].ID] = i
		}
		ok := true
		for _, id := range input.Cam.Surfaces {
			if _, found := index[id]; !found {
				ok = false
				break
			}
		}
		if !ok || len(input.Cam.Surfaces) == 0 {
			continue
		}
		solveCam := ctx.camConfigs[cfg.ID]
		sc := gpuScreenCfg{
			id: cfg.ID, camIDs: input.Cam.Surfaces, solveCam: solveCam,
			target: ctx.eflTargets[cfg.ID], camTarget: ctx.eflTargets[cfg.ID],
			stop: -1, weight: cfg.Weight,
		}
		reflections := 0
		for i := range cfg.Surfaces {
			if cfg.Surfaces[i].Reflects() {
				reflections++
			}
		}
		if reflections%2 == 1 {
			sc.camTarget = -sc.camTarget
		}
		if per := ctx.pupils.For(cfg.ID); per != nil && per.Mode != types.PupilModeDerived && per.Diameter > 0 {
			sc.virtual = true
			sc.pupilR = per.Diameter / 2
		}
		if stopper := cfg.StopSurface; stopper > 0 {
			if at, found := index[stopper]; found {
				sc.stop = at
				sc.stopR = cfg.Surfaces[at].Diameter / 2
			}
		}
		sc.rayGate = rayGated
		sc.scorable = sc.rayGate && sc.virtual && sc.pupilR > 0 && seedTraceable(cfg.Surfaces)
		sc.outermost = seedOutermostField(fields)
		for fi, f := range fields {
			if v := f.Vignetting; v != nil && (1-v.CompressionX <= 0 || 1-v.CompressionY <= 0) {
				// An empty vignetting ellipse has no pupil to trace; the CPU
				// decides what that field means.
				sc.scorable = false
			}
			w := 1.0
			if fi < len(ctx.fieldWeights[ci]) && ctx.fieldWeights[ci][fi] > 0 {
				w = ctx.fieldWeights[ci][fi]
			}
			sc.fields = append(sc.fields, gpuScreenField{field: f, weight: w})
		}
		s.cfgs = append(s.cfgs, sc)
	}
	if len(s.cfgs) == 0 {
		return nil
	}
	s.score = true
	for _, c := range s.cfgs {
		if c.rayGate && !c.scorable {
			s.score = false
		}
	}
	if os.Getenv("RAYWEAVE_SEED_DEBUG") != "" {
		for _, c := range s.cfgs {
			errOut("seed-debug: screen cfg %s rayGate=%v virtual=%v pupilR=%.3f scorable=%v", c.id, c.rayGate, c.virtual, c.pupilR, c.scorable)
		}
		errOut("seed-debug: screen score=%v first=%d rest=%d", s.score, len(s.first), len(s.rest))
	}
	if ctx.passFirst >= 0 {
		for _, c := range s.cfgs {
			if c.id == ctx.configs[ctx.passFirst].ID {
				s.first = append(s.first, c)
			} else {
				s.rest = append(s.rest, c)
			}
		}
	} else {
		s.first = s.cfgs
	}
	return s
}

// seedTraceable reports whether every surface is an on-axis sphere (or a flat,
// curvature 0), the only shape the device grid traces. A conic, asphere,
// decentre or mirror keeps the config on the CPU.
func seedTraceable(surfaces []types.Surface) bool {
	for i := range surfaces {
		s := &surfaces[i]
		if s.Type != "" && s.Type != types.Sphere {
			return false
		}
		if s.Conic != 0 || len(s.Coefficients) > 0 || len(s.PhaseCoefficients) > 0 {
			return false
		}
		if len(s.Decenter) > 0 || s.Reflects() {
			return false
		}
	}
	return true
}

// solvedCam is the device's answer for one sample: the zoom linkage it solved,
// and, when the sample reached the ray stage, the score and beam footprint it
// measured.
type solvedCam struct {
	cam   map[string][]int
	thick map[string][]float64
	// ids names the surface each cam entry belongs to. cam's indices are valid
	// only for the layout the screen prepared; a later rebuild (the CPU pass 2,
	// the save) materialises the stop where that geometry puts it, so the array
	// positions shift and an index would land on the wrong surface. The solution
	// is resolved by ID when ids is present, and by index otherwise (a caller
	// that built its geometry with exactly the screen's order).
	ids map[string][]int
}

// screenVerdict is one sample's screen outcome for one pass: Reason is empty
// when the sample goes to the CPU, and Stage is the funnel stage the rejection
// belongs to (0 geometry, 1 first order, 2 rays). Scored means the device
// traced this pass's rays, so Score/MaxSpot are this pass's
// contribution and the CPU must not trace them again.
type screenVerdict struct {
	Reason    string
	Stage     int
	Violation float64
	Score     float64
	MaxSpot   float64
	Scored    bool
	// Rank is the cascade's shared near-miss number: the worst distance outside
	// the geometry and first-order gates, the two every path can measure for
	// every draw. The CPU computes the same number for the samples it evaluates,
	// so both paths rank the cascade's centres the same way.
	Rank float64
	// ImageH is the height the kernel's aim achieved when its field verdict was
	// deferred, and which field it was (a diagnostic: an accepted seed's device
	// aim says how far the two field models differ).
	ImageH float64
	Field  int
	// Defer names the gate whose miss was handed to the CPU, and DeferViol how
	// far outside it the screen measured. They are the class label a deferral
	// reduction is measured by (RA YWEAVE_SEED_GRID_DUMP).
	Defer     string
	DeferViol float64
}

// seedPassDevice is the device's ray measurement for one pass, handed to the
// CPU evaluator so it can skip the grid it already saw.
type seedPassDevice struct {
	score   float64
	maxSpot float64
}

// preparedSample is one sample flattened for the device: the surfaces of each
// config as the kernels take them, plus the surface ids the reasons quote. It
// holds no types.Surface, so a 20k batch stays small.
type preparedSample struct {
	cfg map[string]preparedCfg
	// stopID is the materialized plane stop (0 when the document has none).
	stopID int
}

type preparedCfg struct {
	para []seedgpu.ParaxialSurface
	geom []seedgpu.GeometrySurface
	ids  []int
	// pupilR/pupilZ are this config's beam pupil: the virtual model's plane for
	// a sampled position, or the materialized stop's paraxial entrance pupil
	// for a derived one.
	pupilR float64
	pupilZ float64
}

// prepareSample applies the variables and the seed repairs and flattens the
// result for the first pass. It is the expensive CPU part of the screen and is
// called from the worker pool.
func prepareSample(opt *optimize.Optimizer, x []float64, ctx *seedContext, s *gpuScreen) (*preparedSample, string) {
	if ctx.paraxialRepair {
		ctx.repairParaxial(opt, x)
	}
	if ctx.thicknessRepair {
		ctx.repairThickness(opt, x)
	}
	if ok, why := ctx.repairFirstPass(opt, x); !ok {
		return nil, why
	}
	geo, _ := opt.FinalConfigsScratch(x)
	return flattenPrepared(geo, s, ctx.pupilsAt(x), ctx, 0, s.first), ""
}

// prepareSamplePass2 flattens the second pass's geometry: the materialized stop
// and the cam solved on it. A sample whose stop cannot be materialized returns
// the rejection reason instead.
func prepareSamplePass2(opt *optimize.Optimizer, x []float64, ctx *seedContext, s *gpuScreen) (*preparedSample, string) {
	// The prep solves the cam on the CPU and the screen's kernel re-solves it
	// from that answer, which leaves it where the CPU put it (measured: 0
	// iterations, 3e-7 mm). Leaving the solve to the kernel alone was measured
	// too: from the raw layout the two solvers land 1.65 mm apart on average
	// (worst 4.9 mm), because the cam is underdetermined and the CPU's point is
	// a damping-path artifact. One solver, the CPU's, is what the document gets.
	geo, stopID, why := ctx.pass2Surfaces(opt, x, nil)
	if why != "" {
		return nil, why
	}
	return flattenPrepared(geo, s, nil, ctx, stopID, s.rest), ""
}

// flattenPrepared turns the config surfaces into the kernels' layout, for the
// configs this pass's screen reads: the first pass reads s.first and the second
// s.rest. Flattening a config the screen never looks at was half of the prep's
// build phase. A materialized stop replaces the virtual pupil: the beam is then
// the stop's paraxial entrance pupil in each config.
func flattenPrepared(geo map[string][]types.Surface, s *gpuScreen, pm seedPupils, ctx *seedContext, stopID int, cfgs []gpuScreenCfg) *preparedSample {
	out := &preparedSample{cfg: make(map[string]preparedCfg, len(cfgs)), stopID: stopID}
	for _, c := range cfgs {
		surfaces := geo[c.id]
		if len(surfaces) == 0 {
			continue
		}
		ids := make([]int, len(surfaces))
		for i := range surfaces {
			ids[i] = surfaces[i].ID
		}
		pupilZ := 0.0
		if per := pm.For(c.id); per != nil {
			pupilZ = per.AxialPosition
		}
		pc := preparedCfg{
			para:   paraxialSurfaces(surfaces),
			geom:   geometrySurfaces(surfaces),
			ids:    ids,
			pupilR: c.pupilR,
			pupilZ: pupilZ,
		}
		if stopID > 0 {
			if loc, radius, ok := paraxial.EntrancePupil(surfaces, stopID, ctx.wavelength, ctx.gc); ok && radius > 0 {
				pc.pupilR = radius
				pc.pupilZ = loc
			}
		}
		out.cfg[c.id] = pc
	}
	return out
}

// screenBatch runs the screen over a subset of prepared samples and configs.
// preps[k] is the sample at at[k] in the batch; solved is indexed by the batch
// index and accumulates the cam solutions across passes. The verdicts are
// indexed like preps.
// screenBatch runs the screen over a subset of prepared samples. base is the
// global sample index of at[0]'s batch, so a rejection can be quoted with the
// same index the verdict dump uses (a diagnostic: it makes one lost sample
// traceable across the two paths).
func (s *gpuScreen) screenBatch(preps []*preparedSample, at []int, cfgs []gpuScreenCfg, solved []*solvedCam, base int) []screenVerdict {
	n := len(preps)
	verdicts := make([]screenVerdict, n)
	score := make([]float64, n)
	maxSpot := make([]float64, n)
	// deferCPU marks a sample whose field verdict the kernel could not settle: its
	// aim is a four-step direction rescale and its grid is 25 rays, so a lost
	// outermost chief or an aim that missed the declared height is an
	// approximation, not a verdict. Such a sample is not rejected; it goes to the
	// CPU with no screen measurement (Scored false) and the CPU judges it with its
	// own grid — the same rule as every other screen verdict, applied where the
	// screen's model is weakest.
	deferCPU := make([]bool, n)
	rank := make([]float64, n)
	reject := func(i, stage int, violation float64, reason string) {
		verdicts[i] = screenVerdict{Reason: reason, Stage: stage, Violation: violation}
	}
	// The device's score can stand in for the CPU's only when every ray-gated
	// config of this pass is traceable.
	allScorable := true
	for _, c := range cfgs {
		if c.rayGate && !c.scorable {
			allScorable = false
		}
	}

	for _, c := range cfgs {
		in := make([]int, 0, n)
		for i := range preps {
			if _, ok := preps[i].cfg[c.id]; !ok {
				continue
			}
			if verdicts[i].Reason != "" {
				continue
			}
			in = append(in, i)
		}
		if len(in) == 0 {
			continue
		}
		para := make([][]seedgpu.ParaxialSurface, len(in))
		geom := make([][]seedgpu.GeometrySurface, len(in))
		for k, i := range in {
			pc := preps[i].cfg[c.id]
			para[k] = append([]seedgpu.ParaxialSurface{}, pc.para...)
			geom[k] = append([]seedgpu.GeometrySurface{}, pc.geom...)
		}
		// The cam is solved on the sample's own surfaces: inserting a stop
		// shifts every index, so the cam surfaces are resolved by ID here.
		//
		// The device kernel keeps a fixed direction set (its active-set Newton
		// is written for a handful of airspaces), so a position that moves more
		// than camKernelAirspaces is left to the CPU: prepareSamplePass2 has
		// already solved it for the prep batch, and the gates below judge that
		// layout.
		if c.solveCam && c.target > 0 && len(c.camIDs) <= camKernelAirspaces {
			withCam := make([]int, 0, len(in))
			camIn := make([]seedgpu.CamSystem, 0, len(in))
			camIdx := make([][]int, 0, len(in))
			camIDs := make([][]int, 0, len(in))
			camCPU := make([][]float64, 0, len(in))
			for k, i := range in {
				pc := preps[i].cfg[c.id]
				cam := make([]int, 0, len(c.camIDs))
				camID := make([]int, 0, len(c.camIDs))
				cpu := make([]float64, 0, len(c.camIDs))
				ok := true
				for _, id := range c.camIDs {
					found := -1
					for q := range pc.ids {
						if pc.ids[q] == id {
							found = q
							break
						}
					}
					if found < 0 {
						ok = false
						break
					}
					cam = append(cam, found)
					camID = append(camID, pc.ids[found])
					cpu = append(cpu, pc.para[found].Thickness)
				}
				if !ok {
					continue
				}
				withCam = append(withCam, k)
				camIdx = append(camIdx, cam)
				camIDs = append(camIDs, camID)
				camCPU = append(camCPU, cpu)
				camIn = append(camIn, seedgpu.CamSystem{Surfaces: pc.para, Cam: cam, Target: c.camTarget})
			}
			if len(camIn) > 0 {
				camOut, err := s.dev.Cam(camIn, s.cam)
				if err != nil || len(camOut) != len(camIn) {
					if os.Getenv("RAYWEAVE_SEED_DEBUG") != "" {
						errOut("seed-debug: cam kernel failed for %s: %v (%d/%d)", c.id, err, len(camOut), len(camIn))
					}
					return verdicts
				}
				if os.Getenv("RAYWEAVE_SEED_CAM_CHECK") != "" {
					camCompareLog(c.id, camCPU, camOut)
				}
				if os.Getenv("RAYWEAVE_SEED_CAM_VERBOSE") != "" {
					// Converge at iteration 0 so the kernel reports the residual at
					// the layout the CPU already solved: a large value there is a
					// model difference between the two, not a step difference.
					probe := s.cam
					probe.Tolerance = 1e6
					probe.MaxIterations = 1
					if pr, err := s.dev.Cam(camIn, probe); err == nil && len(pr) > 0 {
						errOut("seed-debug: cam-start efl=%.4g focus=%.4g", pr[0].ResidualEFL, pr[0].ResidualFocus)
					}
				}
				for q, k := range withCam {
					i := in[k]
					if at[i] < len(solved) {
						if solved[at[i]] == nil {
							solved[at[i]] = &solvedCam{cam: map[string][]int{}, thick: map[string][]float64{}, ids: map[string][]int{}}
						}
						solved[at[i]].cam[c.id] = camIdx[q]
						solved[at[i]].ids[c.id] = camIDs[q]
						solved[at[i]].thick[c.id] = camOut[q].Airspaces
					}
					for m, camAt := range camIdx[q] {
						if m < len(camOut[q].Airspaces) && camAt < len(para[k]) {
							para[k][camAt].Thickness = camOut[q].Airspaces[m]
							geom[k][camAt].Thickness = camOut[q].Airspaces[m]
						}
					}
				}
			}
		}
		parIn := make([]seedgpu.ParaxialSystem, len(in))
		geoms := make([]seedgpu.GeometrySystem, len(in))
		for k := range in {
			parIn[k] = seedgpu.ParaxialSystem{Surfaces: para[k], Stop: c.stop, StopRadius: c.stopR}
			geoms[k] = seedgpu.GeometrySystem{Surfaces: geom[k]}
		}
		parOut, err := s.dev.Paraxial(parIn)
		if err != nil || len(parOut) != len(parIn) {
			if os.Getenv("RAYWEAVE_SEED_DEBUG") != "" {
				errOut("seed-debug: paraxial kernel failed for %s: %v", c.id, err)
			}
			return verdicts
		}
		if os.Getenv("RAYWEAVE_SEED_DEBUG") != "" {
			for k := 0; k < len(in) && k < 3; k++ {
				errOut("seed-debug: par %s k=%d valid=%v efl=%.4f", c.id, k, parOut[k].Valid, parOut[k].EFL)
			}
		}
		gopts := s.geo
		gopts.PupilRadius = c.pupilR
		geoOut, err := s.dev.Geometry(geoms, gopts)
		if err != nil || len(geoOut) != len(geoms) {
			if os.Getenv("RAYWEAVE_SEED_DEBUG") != "" {
				errOut("seed-debug: geometry kernel failed for %s: %v", c.id, err)
			}
			return verdicts
		}
		if os.Getenv("RAYWEAVE_SEED_DEBUG") != "" {
			// The kernel's paraxial answer against the CPU's on the identical
			// flattened surfaces: the device's first-order gates are only as good
			// as this agreement, and a sample one path loses can be traced here.
			for k, i := range in {
				cpu := seedSurfacesFromParaxial(para[k])
				surface.Precompute(cpu)
				pr := paraxial.Compute(types.System{Surfaces: cpu, StopSurface: c.stop}, s.gate.wavelength, s.gate.gc, 0, nil)
				errOut("seed-debug: kpar %s idx=%d valid=%v kernel efl=%.5f bfd=%.5f epd=%.5f | cpu efl=%.5f bfd=%.5f epd=%.5f",
					c.id, base+at[i], parOut[k].Valid, parOut[k].EFL, parOut[k].BFD, parOut[k].EPD,
					pr.FocalLength, pr.SecondPrincipalFocus, pr.EntrancePupilDiameter)
			}
		}
		// The shared near-miss number for every sample of this config, before any
		// gate rejects it: the cascade ranks on this, and the CPU computes the
		// same two gates for the samples it evaluates.
		for k, i := range in {
			if !parOut[k].Valid {
				if rank[i] < 10 {
					rank[i] = 10
				}
				continue
			}
			pr := types.ParaxialResult{
				FocalLength:           parOut[k].EFL,
				SecondPrincipalFocus:  parOut[k].BFD,
				TotalTrack:            parOut[k].Track,
				EntrancePupilDiameter: parOut[k].EPD,
			}
			if g := s.gate.gateParaxial(c.id, pr, c.virtual || s.gate.stopEnabled); g.Violation > rank[i] {
				rank[i] = g.Violation
			}
			if geoOut[k].Violation > rank[i] {
				rank[i] = geoOut[k].Violation
			}
		}
		alive := make([]bool, len(in))
		for k, i := range in {
			if !parOut[k].Valid {
				continue
			}
			pr := types.ParaxialResult{
				FocalLength:           parOut[k].EFL,
				SecondPrincipalFocus:  parOut[k].BFD,
				TotalTrack:            parOut[k].Track,
				EntrancePupilDiameter: parOut[k].EPD,
			}
			if g := s.gate.gateParaxial(c.id, pr, c.virtual || s.gate.stopEnabled); g.failed() && s.rejects(g.Violation) {
				if os.Getenv("RAYWEAVE_SEED_PARAXIAL_DUMP") != "" {
					cpu := seedSurfacesFromParaxial(para[k])
					surface.Precompute(cpu)
					cpr := paraxial.Compute(types.System{Surfaces: cpu, StopSurface: c.stop}, s.gate.wavelength, s.gate.gc, 0, nil)
					errOut("seed-paraxial idx=%d cfg=%s reason=%s viol=%.3f | kernel efl=%.6f bfd=%.6f epd=%.6f | cpu efl=%.6f bfd=%.6f epd=%.6f",
						base+at[i], c.id, g.Reason, g.Violation, pr.FocalLength, pr.SecondPrincipalFocus, pr.EntrancePupilDiameter,
						cpr.FocalLength, cpr.SecondPrincipalFocus, cpr.EntrancePupilDiameter)
				}
				reject(i, g.Stage, g.Violation, "gpu:"+g.Reason)
				continue
			}
			if s.rejects(geoOut[k].Violation) {
				sid := 0
				if geoOut[k].Surface >= 0 && geoOut[k].Surface < len(preps[i].cfg[c.id].ids) {
					sid = preps[i].cfg[c.id].ids[geoOut[k].Surface]
				}
				reject(i, 0, geoOut[k].Violation, fmt.Sprintf("gpu:%s:%s/%d", geoOut[k].Kind, c.id, sid))
				continue
			}
			alive[k] = true
		}
		if !c.scorable {
			continue
		}

		heights := make([][]float64, len(in))
		// Ray failures are ranked, not just flagged: a sample that keeps most of
		// a field's pupil is a better near-miss than one that keeps none, and the
		// cascade descends on that distance.
		badField := make([]int, len(in))
		badRatio := make([]float64, len(in))
		for k := range badField {
			badField[k] = -1
			badRatio[k] = 1
		}
		for fi := range c.fields {
			field := &c.fields[fi]
			pass := make([]int, 0, len(in))
			pos := make([]int, 0, len(in))
			for k, i := range in {
				if alive[k] && verdicts[i].Reason == "" {
					pass = append(pass, i)
					pos = append(pos, k)
				}
			}
			if len(pass) == 0 {
				break
			}
			batch := make([]seedgpu.TraceSystem, len(pass))
			for m, i := range pass {
				pc := preps[i].cfg[c.id]
				geomS := geom[pos[m]]
				dir := seedFieldDirection(field.field, parOut[pos[m]].EFL)
				ts := make([]seedgpu.TraceSurface, len(geomS))
				for q := range geomS {
					var radius float64
					if geomS[q].Curvature != 0 {
						radius = 1 / geomS[q].Curvature
					}
					ts[q] = seedgpu.TraceSurface{
						Radius:    radius,
						Thickness: geomS[q].Thickness,
						Index:     para[pos[m]][q].Index,
					}
				}
				batch[m] = seedgpu.TraceSystem{Surfaces: ts, Dir: dir, PupilZ: pc.pupilZ}
			}
			opts := seedgpu.TraceOptions{
				Pupil:        tracePupil(field.field, preps[pass[0]].cfg[c.id].pupilR),
				Rings:        s.rings,
				Spokes:       s.spokes,
				TargetHeight: field.field.ImageHeight,
			}
			tr, err := s.dev.Trace(batch, opts)
			if err != nil || len(tr) != len(batch) {
				if os.Getenv("RAYWEAVE_SEED_DEBUG") != "" {
					errOut("seed-debug: trace failed for %s: %v (%d/%d)", c.id, err, len(tr), len(batch))
				}
				continue
			}
			for m, i := range pass {
				r := tr[m]
				if seedIndexListed(os.Getenv("RAYWEAVE_SEED_GRID_RAYS"), base+at[i]) {
					var hv []string
					for q := range r.Heights {
						if q >= 11 {
							hv = append(hv, fmt.Sprintf("%d:%.4f", q, r.Heights[q]))
						}
					}
					errOut("seed-grid-dev idx=%d cfg=%s field=%d want=%.5f cent=%.6f n=%d angle=%.6f aimed=%v h=%s",
						base+at[i], c.id, fi, field.field.ImageHeight, r.ImageHeight, r.Surviving, r.AngleDeg, r.Aimed, strings.Join(hv, ","))
				}
				ratio := 0.0
				if r.Total > 0 {
					ratio = float64(r.Surviving) / float64(r.Total)
				}
				k := pos[m]
				if ratio < badRatio[k] {
					badRatio[k] = ratio
					badField[k] = fi
				}
				// A comatic field is one the kernel's 25-ray model cannot settle:
				// its chief may land on the declared height while the bundle's
				// centroid sits percent away, which is exactly where the device's
				// field verdict and the CPU's part company. The centroid is not the
				// CPU's gate value (that is the lenient chief's hit, below), so it
				// is used only to decide that the sample belongs to the CPU: a
				// near miss is deferred, a hopeless one is rejected.
				if field.field.ImageHeight > 0 && r.Surviving > 0 {
					cy := r.SumY / float64(r.Surviving)
					if g := s.gate.gateFieldImageHeight(c.id, fi, field.field.ImageHeight, cy, seedHeightTolerance); g.failed() {
						if s.keepDeferral("comatic", g.Violation) {
							deferCPU[i] = true
							verdicts[i].Defer, verdicts[i].DeferViol = "comatic:"+g.Reason, g.Violation
							continue
						}
						reject(i, g.Stage, g.Violation, "gpu:"+g.Reason)
						continue
					}
				}
				// The kernel aims the chief onto the declared height by
				// construction, so the achieved height is the residual of that
				// aim, not a property of the prescription: a sample whose aim
				// could not converge is the one that cannot form the field,
				// exactly as on the CPU, whose chief solver aims the same way.
				// The size of a *successful* correction says nothing (the CPU
				// accepts large ones, and so must the screen); it is reported as
				// TraceResult.Aim for calibration only.
				if g := s.gate.gateFieldImageHeight(c.id, fi, field.field.ImageHeight, r.ImageHeight, seedHeightTolerance); g.failed() && s.rejects(g.Violation) {
					if os.Getenv("RAYWEAVE_SEED_DEBUG") != "" {
						errOut("seed-debug: height %s/%d idx=%d want %.3f got %.3f (deferred to the CPU)", c.id, fi, base+at[i], field.field.ImageHeight, r.ImageHeight)
					}
					if s.keepDeferral("height", g.Violation) {
						deferCPU[i] = true
						verdicts[i].ImageH = r.ImageHeight
						verdicts[i].Field = fi
						verdicts[i].Defer, verdicts[i].DeferViol = g.Reason, g.Violation
						dumpScreenGrid(c.id, base+at[i], fi, field.field.ImageHeight, g.Violation, r)
						continue
					}
					reject(i, g.Stage, g.Violation, "gpu:"+g.Reason)
					continue
				}
				if fi == c.outermost {
					// The kernel reports the chief ray's signed height (-1 when no
					// grid ray reached the plane). Judge the same outermost field
					// the CPU will judge, so the device never hands a reversed or
					// chief-less field to the save path.
					image := types.Vec3{Y: r.ImageHeight}
					if g := s.gate.gateOutermostChief(c.id, fi, field.field, image, r.ChiefReached, r.Aimed); g.failed() && s.rejects(g.Violation) {
						if os.Getenv("RAYWEAVE_SEED_DEBUG") != "" {
							errOut("seed-debug: outermost %s/%d idx=%d image=%.3f surviving=%d/%d (deferred to the CPU)", c.id, fi, base+at[i], r.ImageHeight, r.Surviving, r.Total)
						}
						class := "chief"
						if strings.HasPrefix(g.Reason, "height_flip:") {
							class = "flip"
						}
						if s.keepDeferral(class, g.Violation) {
							deferCPU[i] = true
							verdicts[i].ImageH = r.ImageHeight
							verdicts[i].Field = fi
							verdicts[i].Defer, verdicts[i].DeferViol = g.Reason, g.Violation
							dumpScreenGrid(c.id, base+at[i], fi, field.field.ImageHeight, g.Violation, r)
							continue
						}
						reject(i, g.Stage, g.Violation, "gpu:"+g.Reason)
						continue
					}
				}
				if r.Surviving == 0 {
					// No image point: the field is lost. Keep tracing the other
					// fields so the near-miss carries the worst survival.
					continue
				}
				loss := float64(r.Total) / float64(r.Surviving)
				score[i] += c.weight * field.weight * (r.RMS / seedSpotScale) * (r.RMS / seedSpotScale) * loss
				if r.RMS > maxSpot[i] {
					maxSpot[i] = r.RMS
				}
				if heights[pos[m]] == nil {
					heights[pos[m]] = make([]float64, len(r.Heights))
				}
				for q := range r.Heights {
					if r.Heights[q] > heights[pos[m]][q] {
						heights[pos[m]][q] = r.Heights[q]
					}
				}
			}
		}
		// The ray verdict: a lost field is rejected, and the first pass's floor
		// is the one place a seed rejects a sample for its pupil (the beam is
		// fixed by the document there and a lost ray is a path failure). The
		// 10 % margin keeps an f32 boundary sample on the CPU.
		for k, i := range in {
			if !alive[k] || verdicts[i].Reason != "" || deferCPU[i] {
				continue
			}
			if badRatio[k] == 0 {
				reject(i, 2, 1, fmt.Sprintf("gpu:rays:%s/%d", c.id, badField[k]))
				continue
			}
		}

		for k, i := range in {
			if !alive[k] || verdicts[i].Reason != "" || deferCPU[i] || heights[k] == nil {
				continue
			}
			pc := preps[i].cfg[c.id]
			edge := make([]seedEdgeSurface, len(geoms[k].Surfaces))
			for q := range edge {
				edge[q] = seedEdgeSurface{
					ID:        pc.ids[q],
					Curvature: geoms[k].Surfaces[q].Curvature,
					Thickness: geoms[k].Surfaces[q].Thickness,
				}
			}
			if g := s.gate.gateEdgeAtBeam(c.id, edge, heights[k]); g.failed() && s.rejects(g.Violation) {
				if s.keepDeferral("edge", g.Violation) {
					deferCPU[i] = true
					verdicts[i].Defer, verdicts[i].DeferViol = "edge:"+g.Reason, g.Violation
					continue
				}
				reject(i, g.Stage, g.Violation, "gpu:"+g.Reason)
				continue
			}
			air := make([]bool, len(geoms[k].Surfaces))
			for q := range air {
				air[q] = para[k][q].Index <= 1.0
			}
			if g := s.gate.gateAirAtBeam(c.id, edge, heights[k], air); g.failed() && s.rejects(g.Violation) {
				if s.keepDeferral("air", g.Violation) {
					deferCPU[i] = true
					verdicts[i].Defer, verdicts[i].DeferViol = "air:"+g.Reason, g.Violation
					continue
				}
				reject(i, g.Stage, g.Violation, "gpu:"+g.Reason)
			}
		}
	}
	for i := range verdicts {
		verdicts[i].Rank = rank[i]
		if seedIndexListed(os.Getenv("RAYWEAVE_SEED_GRID_RAYS"), base+at[i]) {
			errOut("seed-verdict-dev idx=%d reason=%q stage=%d viol=%.3f scored=%v", base+at[i], verdicts[i].Reason, verdicts[i].Stage, verdicts[i].Violation, verdicts[i].Scored)
		}
	}
	if allScorable {
		for i := range preps {
			if verdicts[i].Reason != "" || preps[i].cfg == nil || deferCPU[i] {
				continue
			}
			verdicts[i].Score = score[i]
			verdicts[i].MaxSpot = maxSpot[i]
			verdicts[i].Scored = true
		}
	}
	return verdicts
}

// tracePupil builds the kernel's pupil ellipse from a field's vignetting.
func tracePupil(field types.FieldDef, radius float64) seedgpu.TracePupil {
	p := seedgpu.TracePupil{Radius: radius}
	if v := field.Vignetting; v != nil {
		p.ScaleX = 1 - v.CompressionX
		p.ScaleY = 1 - v.CompressionY
		p.OffsetX = v.DecenterX * radius
		p.OffsetY = v.DecenterY * radius
		p.Tangent = v.Tangent
	}
	return p
}

// seedFieldDirection is the chief direction of one field. A grid field defined
// by its image height carries the paraxial field angle y' = f·tanθ, which does
// not depend on where the entrance pupil sits; a field defined by an angle uses
// it directly. The ray starts at the pupil centre either way.
func seedFieldDirection(field types.FieldDef, efl float64) [3]float64 {
	angle := field.Angle * math.Pi / 180
	if field.ImageHeight > 0 && math.Abs(efl) > 1e-9 {
		angle = math.Atan(field.ImageHeight / math.Abs(efl))
	}
	return [3]float64{0, math.Sin(angle), math.Cos(angle)}
}

// beamRays is the pupil-grid density used to measure the saved beam envelope.
// It is denser than the screen's coarse grid so the envelope bounds the grid a
// later `chief` run traces on the saved document; a sparse rim sample leaves
// the grid's edge rays outside the sized diameters, and `chief` then clips the
// field the seed accepted (the seed itself never clips on a diameter).
const beamRays = 256

// camKernelAirspaces is how many airspaces the device cam kernel may solve. It
// is deliberately below the kernel's own limit (CAMN is 8): the cam problem is
// underdetermined — two residuals against n airspaces — and the device's f32
// Newton lands on a different member of that family than the CPU's
// minimum-motion solve. Measured on the 35-70 mm campaign (RAYWEAVE_SEED_CAM_CHECK):
// with the cap raised to 8 every sample diverged, gaps moved by 5 mm on average
// and up to 56 mm, and the screen judged a lens the CPU never would (45 -> 12
// feasible per 2M draws). A document that moves more airspaces is therefore
// cammed on the CPU in the prep batch, where the seed's own branch lives.
const camKernelAirspaces = 6

// camCompareLog reports how far the device cam's answer sits from the CPU's on
// the same samples (RAYWEAVE_SEED_CAM_CHECK). The prep has already solved the
// cam on the CPU, so camCPU is the reference: the gaps are the answer the
// document would have carried, and the residual is the kernel's own. It is the
// measurement the airspace cap is set against — a cap above the count where
// these agree would change verdicts, not just speed.
func camCompareLog(cfg string, camCPU [][]float64, out []seedgpu.CamResult) {
	if len(out) == 0 || len(camCPU) != len(out) {
		return
	}
	notConverged, floor, compared, diverged := 0, 0, 0, 0
	maxGap, sumGap, maxEfl, maxFocus := 0.0, 0.0, 0.0, 0.0
	firstDiverged := -1
	for i := range out {
		if !out[i].Converged {
			notConverged++
		}
		if out[i].HitFloor {
			floor++
		}
		if v := math.Abs(out[i].ResidualEFL); v > maxEfl {
			maxEfl = v
		}
		if v := math.Abs(out[i].ResidualFocus); v > maxFocus {
			maxFocus = v
		}
		if len(out[i].Airspaces) != len(camCPU[i]) || len(camCPU[i]) == 0 {
			continue
		}
		sample := 0.0
		for j := range out[i].Airspaces {
			d := math.Abs(out[i].Airspaces[j] - camCPU[i][j])
			sumGap += d
			compared++
			if d > sample {
				sample = d
			}
		}
		if sample > maxGap {
			maxGap = sample
		}
		if sample > 0.01 {
			diverged++
			if firstDiverged < 0 {
				firstDiverged = i
			}
		}
	}
	mean := 0.0
	if compared > 0 {
		mean = sumGap / float64(compared)
	}
	errOut("seed-debug: cam-compare %s n=%d conv=%d floor=%d diverged=%d maxGap=%.3gmm meanGap=%.3gmm resEflMax=%.3gmm resFocusMax=%.3gmm",
		cfg, len(out), len(out)-notConverged, floor, diverged, maxGap, mean, maxEfl, maxFocus)
	if os.Getenv("RAYWEAVE_SEED_CAM_VERBOSE") != "" && firstDiverged >= 0 {
		i := firstDiverged
		errOut("seed-debug: cam-diverged cpu=%v kernel=%v efl=%.4g focus=%.4g iters=%d floor=%v",
			camCPU[i], out[i].Airspaces, out[i].ResidualEFL, out[i].ResidualFocus, out[i].Iterations, out[i].HitFloor)
	}
}

// beamDiametersAt measures the beam envelope on a finished layout: the chief
// grid of every field is solved through the saved surfaces and traced without
// an aperture check, and the largest height at every surface is kept. The clear
// diameters of a seed are sized from this, so a drawing (or a later grid) sees
// the light the shape carries — and the envelope comes from the *saved* lens,
// whose stop and pupil model can differ from the screened one.
//
// pm is the pupil model the saved document declares (nil when a physical stop
// was materialized). It must be the same one the screen used: measuring with
// the dynamic pupil instead shifts the beam inside the lens, and the diameters
// written from it then clip the virtual-pupil bundle.
//
// rays is the grid resolution.
func (c *seedContext) beamDiametersAt(geo map[string][]types.Surface, stopID int, pm seedPupils, rays int) map[string]map[int]float64 {
	out := make(map[string]map[int]float64, len(c.configs))
	engine := ray.NewEngine(c.gc, nil)
	wavelengths := []float64{c.wavelength}
	for ci := range c.configs {
		cfg := &c.configs[ci]
		surfaces := geo[cfg.ID]
		if len(surfaces) == 0 {
			continue
		}
		// The saved geometry is a fresh build: materializeStop inserted a
		// surface and moved the frame, so the cached transforms must be
		// rebuilt before the envelope traces (a stale GlobalToLocal would
		// measure the beam at the wrong place and size the wrong aperture).
		surface.Precompute(surfaces)
		stop := cfg.StopSurface
		if stopID > 0 {
			stop = stopID
		}
		sys := types.System{Surfaces: surfaces, StopSurface: stop}
		fields := fieldDefsFromItems(cfg.Fields)
		var results []chief.Result
		for fi := range fields {
			res := chief.DetermineChiefRaysGridMode(
				sys, []types.FieldDef{fields[fi]}, c.refSurface, rays, c.gc, c.pol, c.wavelength,
				false, c.gridType, nil, nil, nil, pm.For(cfg.ID), c.numRings, c.numSpokes, c.rayDefinition,
			)
			results = append(results, res...)
		}
		if len(results) == 0 {
			continue
		}
		path := dls.BuildPath(surfaces)
		out[cfg.ID] = chief.BeamEnvelopeMax(results, engine, surfaces, path, wavelengths, c.pol)
	}
	return out
}

// savedApertureHeights measures the clear diameters every saved config is sized
// from: the drawn (wide) position's beam envelope. A zoom shares one piece of
// glass per element, so one diameter per surface has to cover every position;
// the wide end is the position that sets it.
//
// It returns the shared height map (nil when no envelope could be measured), so
// the callers apply the same diameters the document will carry.
func (c *seedContext) savedApertureHeights(geo map[string][]types.Surface, stopID int, x []float64) map[int]float64 {
	rays := c.coarseRays
	if rays < beamRays {
		rays = beamRays
	}
	beam := c.beamDiametersAt(geo, stopID, saveBeamPupil(c, x, stopID), rays)
	shared := beam[c.wideConfig]
	if len(shared) == 0 {
		shared = sharedBeam(beam)
	}
	return shared
}

// applyBeamDiameters freezes every fit-managed surface's clear diameter from
// the measured beam plus a clearance. A declared diameter is hardware and is
// left to the designer, and the stop's diameter is the iris. The air surfaces
// are sized too: an element is drawn between its two surfaces, and a surface
// left at zero makes the renderer fall back to the largest semi-diameter in
// the system. The clearance is larger than the 0.2 mm a
// `chief --clear-aperture` pass adds: the envelope is sampled on a finite grid,
// and the saved document's own grid must not clip it.
//
// The diameter is assigned, not only grown: the neutral template starts wide,
// far wider than the beam, and a grow-only rule left that placeholder in the
// saved document. A MaxDiameter cap still applies.
func applyBeamDiameters(surfaces []types.Surface, heights map[int]float64, stopID int) {
	for i := range surfaces {
		if surfaces[i].Diameter > 0 || surfaces[i].ID == stopID {
			continue
		}
		h, ok := heights[surfaces[i].ID]
		if !ok || h <= 0 {
			continue
		}
		d := 2 * (1.2*h + 1.0)
		if surfaces[i].MaxDiameter > 0 && d > surfaces[i].MaxDiameter {
			d = surfaces[i].MaxDiameter
		}
		surfaces[i].Diameter = d
		surfaces[i].ComputedDiameter = 0
	}
}

// apply writes the device's airspaces into the config's surfaces. The surface
// IDs are authoritative: a rebuild can place the materialized stop at a
// different array position than the prepared layout the indices came from, and
// an index-based write would then reshape the wrong airspaces (measured: the
// tele EFL gate then rejects most samples, 45 -> 12 feasible per 2M draws).
func (sc *solvedCam) apply(configID string, surfaces []types.Surface) {
	thick, ok := sc.thick[configID]
	if !ok {
		return
	}
	if ids := sc.ids[configID]; len(ids) > 0 {
		for k, id := range ids {
			if k >= len(thick) {
				break
			}
			for i := range surfaces {
				if surfaces[i].ID == id {
					surfaces[i].Thickness = thick[k]
					break
				}
			}
		}
		return
	}
	idx, ok := sc.cam[configID]
	if !ok {
		return
	}
	for k, at := range idx {
		if k < len(thick) && at >= 0 && at < len(surfaces) {
			surfaces[at].Thickness = thick[k]
		}
	}
}

// paraxialSurfaces and geometrySurfaces flatten a prescription for the kernels.
func paraxialSurfaces(surfaces []types.Surface) []seedgpu.ParaxialSurface {
	out := make([]seedgpu.ParaxialSurface, len(surfaces))
	for i := range surfaces {
		n := 1.0
		if surfaces[i].Material.ND > 0 {
			n = surfaces[i].Material.ND
		}
		out[i] = seedgpu.ParaxialSurface{
			Radius:    surfaces[i].ParaxialRadius,
			Thickness: surfaces[i].Thickness,
			Index:     n,
			Reflect:   surfaces[i].Reflects(),
		}
	}
	return out
}

func geometrySurfaces(surfaces []types.Surface) []seedgpu.GeometrySurface {
	out := make([]seedgpu.GeometrySurface, len(surfaces))
	for i := range surfaces {
		out[i] = seedgpu.GeometrySurface{
			Curvature: surfaces[i].Curvature,
			Thickness: surfaces[i].Thickness,
			Diameter:  surfaces[i].Diameter,
		}
	}
	return out
}

// seedPool runs fn(opt, i) for i in 0..n-1 on workers goroutines, each with
// its own optimizer: building one is per-worker work, and sharing one across
// the pool would serialise the materialisation. A nil mk passes a nil opt.
func seedPool(n, workers int, mk func() *optimize.Optimizer, fn func(opt *optimize.Optimizer, i int)) {
	if n <= 0 {
		return
	}
	w := workers
	if w > n {
		w = n
	}
	if w < 1 {
		w = 1
	}
	var wg sync.WaitGroup
	next := make(chan int)
	for k := 0; k < w; k++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var opt *optimize.Optimizer
			if mk != nil {
				opt = mk()
			}
			for i := range next {
				fn(opt, i)
			}
		}()
	}
	for i := 0; i < n; i++ {
		next <- i
	}
	close(next)
	wg.Wait()
}

// seedFirstOrderMaxSurfaces mirrors the kernel's surface cap.
const seedFirstOrderMaxSurfaces = 24

// seedPrepDevice reports whether the first pass's repair can run on the device.
// The kernel is a port of the CPU's closing-curvature search and reduced least
// squares, so it takes the same documents those take: a staged multi-config
// seed with shared curvature variables and a solved focus airspace, on plain
// spheres (the analytic curvature Jacobian is only exact there). Everything
// else keeps the CPU repair.
func seedPrepDevice(ctx *seedContext) bool {
	if os.Getenv("RAYWEAVE_SEED_CPU_PREP") != "" {
		return false
	}
	if ctx.passFirst < 0 || ctx.closeExplicit || ctx.paraxialRepair || ctx.thicknessRepair {
		return false
	}
	if len(ctx.repairVars) == 0 || len(ctx.repairVars) != len(ctx.repairSurface) {
		return false
	}
	if len(ctx.repairVars) > seedgpu.FirstOrderMaxCurvatures {
		return false
	}
	cfg := ctx.configs[ctx.passFirst]
	if len(cfg.Surfaces) == 0 || len(cfg.Surfaces) > seedFirstOrderMaxSurfaces {
		return false
	}
	return seedTraceable(cfg.Surfaces)
}

// seedSurfaceAt returns the position of a surface ID in a layout, or -1.
func seedSurfaceAt(surfaces []types.Surface, id int) int {
	for k := range surfaces {
		if surfaces[k].ID == id {
			return k
		}
	}
	return -1
}

// prepBatchDevice repairs the first pass of every sample on the device and
// flattens the result for the screen. ok is false when a sample cannot be laid
// out or the kernel failed, in which case the caller repairs on the CPU: the
// device is a speed path, never a correctness path.
func (s *gpuScreen) prepBatchDevice(factory func() *optimize.Optimizer, xs [][]float64, idx []int, ctx *seedContext, workers int) (preps []*preparedSample, whys []string, ok bool) {
	id := ctx.configs[ctx.passFirst].ID
	n := len(idx)
	if n == 0 {
		return nil, nil, false
	}
	bounds := make([][2]float64, len(ctx.repairVars))
	for j := range bounds {
		bounds[j] = [2]float64{ctx.repairLo[j], ctx.repairHi[j]}
	}
	target := ctx.eflTargets[id] * ctx.eflSign[id]
	// The repair positions and the paraxial indices are properties of the
	// document, not of the draw: the wide config's surface IDs and its materials
	// do not move between samples (a material variable would move the indices,
	// and then they are computed per sample). One FinalConfigs pays for both.
	baseOpt := factory()
	baseGeo, _ := baseOpt.FinalConfigsScratch(xs[idx[0]])
	base := baseGeo[id]
	if len(base) == 0 {
		return nil, nil, false
	}
	at := make([]int, len(ctx.repairSurface))
	for j, sid := range ctx.repairSurface {
		at[j] = seedSurfaceAt(base, sid)
		if at[j] < 0 {
			return nil, nil, false
		}
	}
	focusAt := -1
	if ctx.focusSurface > 0 {
		focusAt = seedSurfaceAt(base, ctx.focusSurface)
		if focusAt < 0 {
			return nil, nil, false
		}
	}
	indices := paraxial.Indices(base, ctx.wavelength, ctx.gc)

	systems := make([]seedgpu.FirstOrderSystem, n)
	built := make([]bool, n)
	check := os.Getenv("RAYWEAVE_SEED_PREP_CHECK") != ""
	orig := make([][]float64, n)
	preps = make([]*preparedSample, n)
	whys = make([]string, n)
	// Phase 1: apply the variables, lay the base prescription out in the
	// kernel's form, and flatten it for the screen. The commit below then
	// patches the solved curvatures in place: the first pass reads one config,
	// so rebuilding the whole document for it was a second FinalConfigs per draw
	// for surfaces nothing reads (docs/seed-gpu-parity.md).
	tBuild := time.Now()
	seedPool(n, workers, factory, func(opt *optimize.Optimizer, i int) {
		if check {
			orig[i] = append([]float64(nil), xs[idx[i]]...)
		}
		geo, _ := opt.FinalConfigsScratch(xs[idx[i]])
		surfaces := geo[id]
		if len(surfaces) == 0 {
			return
		}
		ind := indices
		if ctx.materialVars {
			ind = paraxial.Indices(surfaces, ctx.wavelength, ctx.gc)
		}
		para := make([]seedgpu.ParaxialSurface, len(surfaces))
		for k := range surfaces {
			para[k] = seedgpu.ParaxialSurface{
				Radius:    surfaces[k].ParaxialRadius,
				Thickness: surfaces[k].Thickness,
				Index:     ind[k],
				Reflect:   surfaces[k].Reflects(),
			}
		}
		systems[i] = seedgpu.FirstOrderSystem{
			Surfaces:        para,
			Curvature:       at,
			Bounds:          bounds,
			Focus:           focusAt,
			FocusLo:         ctx.focusMin,
			FocusHi:         ctx.focusMax,
			Target:          target,
			BackFocusTarget: ctx.bfdTarget,
		}
		preps[i] = flattenPrepared(geo, s, ctx.pupilsAt(xs[idx[i]]), ctx, 0, s.first)
		built[i] = true
	})
	sel := make([]int, 0, n)
	for i := range built {
		if built[i] {
			sel = append(sel, i)
		}
	}
	if len(sel) == 0 {
		return nil, nil, false
	}
	in := make([]seedgpu.FirstOrderSystem, len(sel))
	for k, i := range sel {
		in[k] = systems[i]
	}
	tBuildD := time.Since(tBuild)
	tKernel := time.Now()
	out, err := s.dev.FirstOrder(in)
	tKernelD := time.Since(tKernel)
	if err != nil || len(out) != len(in) {
		if os.Getenv("RAYWEAVE_SEED_DEBUG") != "" {
			errOut("seed-debug: first-order kernel failed: %v", err)
		}
		return nil, nil, false
	}
	if os.Getenv("RAYWEAVE_SEED_DEBUG") != "" {
		fail := 0
		for k := range out {
			if out[k].Status != 0 {
				fail++
			}
		}
		errOut("seed-debug: first-order kernel repaired %d/%d", len(out)-fail, len(out))
	}
	solved := make([]seedgpu.FirstOrderOutput, n)
	for k, i := range sel {
		solved[i] = out[k]
		switch out[k].Status {
		case 1:
			whys[i] = "efl:" + id
		case 2:
			whys[i] = "focus:" + id
		}
	}
	// Phase 2: commit the solved curvatures and focus to x, and patch the
	// flattened layout the screen already holds. The document's curvature
	// variables are shared between the zoom positions, so x carries the solve
	// into every config; the screen's first pass reads only this one, and the
	// CPU confirmation rebuilds from x itself.
	tCommit := time.Now()
	seedPool(n, workers, nil, func(_ *optimize.Optimizer, i int) {
		// The screen dereferences every entry: a sample the prep rejected is
		// an empty layout, not a nil one.
		if !built[i] {
			whys[i] = "no_geometry:" + id
			preps[i] = &preparedSample{cfg: map[string]preparedCfg{}}
			return
		}
		if whys[i] != "" {
			preps[i] = &preparedSample{cfg: map[string]preparedCfg{}}
			return
		}
		o := solved[i]
		for j, vi := range ctx.repairVars {
			xs[idx[i]][vi] = o.Curvatures[j]
		}
		if ctx.focusVar >= 0 {
			xs[idx[i]][ctx.focusVar] = o.Focus
		}
		if pc, found := preps[i].cfg[id]; found {
			for j, k := range at {
				c := o.Curvatures[j]
				pc.para[k].Radius = 0
				if c != 0 {
					pc.para[k].Radius = 1 / c
				}
				pc.geom[k].Curvature = c
			}
			if focusAt >= 0 {
				pc.para[focusAt].Thickness = o.Focus
				pc.geom[focusAt].Thickness = o.Focus
			}
		}
		if !check {
			return
		}
		cpy := append([]float64(nil), orig[i]...)
		optCPU := factory()
		okCPU, whyCPU := ctx.repairFirstPass(optCPU, cpy)
		okDev := whys[i] == ""
		if okCPU != okDev || (!okCPU && whyCPU != whys[i]) {
			atomic.AddInt64(&ctx.prepStats.cmpMismatch, 1)
			return
		}
		atomic.AddInt64(&ctx.prepStats.cmpMatch, 1)
		if !okDev {
			return
		}
		gCPU, _ := optCPU.FinalConfigs(cpy)
		pr := paraxial.Compute(types.System{Surfaces: gCPU[id]}, ctx.wavelength, ctx.gc, ctx.objectHeight, nil)
		atomic.AddInt64(&ctx.prepStats.cmpEflSum, int64(math.Abs(pr.FocalLength-o.EFL)*1e6))
		atomic.AddInt64(&ctx.prepStats.cmpBfdSum, int64(math.Abs(pr.SecondPrincipalFocus-o.BFD)*1e6))
	})
	if os.Getenv("RAYWEAVE_SEED_TIMING") != "" {
		errOut("seed-debug: prep-device n=%d build=%v kernel=%v commit=%v", n, tBuildD.Round(time.Millisecond), tKernelD.Round(time.Millisecond), time.Since(tCommit).Round(time.Millisecond))
	}
	return preps, whys, true
}
