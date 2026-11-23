package main

import (
	"fmt"

	"github.com/hiroki/rayweaver/internal/optimize"
	"github.com/hiroki/rayweaver/internal/seedgpu"
	"github.com/hiroki/rayweaver/internal/types"
)

// gpuScreen is the device-side pre-screen of a batch. It applies the variables,
// solves the cam and checks the first-order and geometry gates on the GPU, and
// rejects only the samples that are *clearly* outside them (see margin). Every
// sample it lets through is then evaluated by the CPU as usual, so the CPU
// remains the authority and a run's feasible set cannot gain a sample the CPU
// would reject.
type gpuScreen struct {
	dev    *seedgpu.Device
	cfgs   []gpuScreenCfg
	cam    seedgpu.CamOptions
	geo    seedgpu.GeometryOptions
	margin float64
	// gate is the context the screen judges with. Two gates are switched off:
	// the back-focus gate, because the cam's minimum-motion solution puts the
	// focus somewhere the CPU's Newton would not (the BFD then differs), and the
	// edge gate, because the CPU sizes auto apertures from the beam after the
	// cam while the screen sees the document's diameters. Both stay with the
	// CPU; the screen only rejects what it can judge identically.
	gate *seedContext
}

// gpuScreenCfg is one config's screen setup: where its cam surfaces are, its
// first-order targets, and which surfaces carry an edge gate.
type gpuScreenCfg struct {
	id      string
	cam     []int
	target  float64
	stop    int
	stopR   float64
	pupilR  float64
	edges   []int
	virtual bool
}

// screenMargin is how far outside a limit the GPU must be before it rejects. A
// sample between the boundary and the margin goes to the CPU: f32 and a
// least-norm cam step can differ from the CPU at the edge, and a false
// rejection would silently shrink the feasible set.
const screenMargin = 1.10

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
		margin: screenMargin,
	}
	gateCopy := *ctx
	gateCopy.backFocus = 0
	gateCopy.edgeSurfaces = nil
	s.gate = &gateCopy
	for ci := range configs {
		cfg := &configs[ci]
		index := make(map[int]int, len(cfg.Surfaces))
		for i := range cfg.Surfaces {
			index[cfg.Surfaces[i].ID] = i
		}
		cam := make([]int, 0, len(input.Cam.Surfaces))
		ok := true
		for _, id := range input.Cam.Surfaces {
			at, found := index[id]
			if !found {
				ok = false
				break
			}
			cam = append(cam, at)
		}
		if !ok || len(cam) == 0 {
			continue
		}
		sc := gpuScreenCfg{id: cfg.ID, cam: cam, target: ctx.eflTargets[cfg.ID], stop: -1}
		if pm := ctx.pupilModel; pm != nil && pm.Mode == "virtual_entrance_pupil" {
			per := pm.For(cfg.ID)
			if per != nil && per.Diameter > 0 {
				sc.virtual = true
				sc.pupilR = per.Diameter / 2
			}
		}
		if stopper := cfg.StopSurface; stopper > 0 {
			if at, found := index[stopper]; found {
				sc.stop = at
				sc.stopR = cfg.Surfaces[at].Diameter / 2
			}
		}
		for _, sid := range ctx.edgeSurfaces {
			if at, found := index[sid]; found {
				sc.edges = append(sc.edges, at)
			}
		}
		if sc.target <= 0 {
			continue
		}
		s.cfgs = append(s.cfgs, sc)
	}
	if len(s.cfgs) == 0 {
		return nil
	}
	return s
}

// screenBatch runs the device screen over a batch of full variable vectors and
// returns one rejection reason per sample ("" = hand it to the CPU).
type solvedCam struct {
	cam   map[string][]int
	thick map[string][]float64
}

// screenVerdict is one sample's screen outcome: Reason is empty when the sample
// goes to the CPU, and Stage is the funnel stage the rejection belongs to (0
// geometry, 1 first order).
type screenVerdict struct {
	Reason string
	Stage  int
}

// preparedSample is one sample flattened for the device: the surfaces of each
// config as the kernels take them, plus the surface ids the reasons quote. It
// holds no types.Surface, so a 20k batch stays small.
type preparedSample struct {
	cfg map[string]preparedCfg
}

type preparedCfg struct {
	para []seedgpu.ParaxialSurface
	geom []seedgpu.GeometrySurface
	ids  []int
}

// prepareSample applies the variables and the seed repairs and flattens the
// result. It is the expensive CPU part of the screen and is called from the
// worker pool.
func prepareSample(opt *optimize.Optimizer, x []float64, ctx *seedContext, s *gpuScreen) *preparedSample {
	if ctx.paraxialRepair {
		ctx.repairParaxial(opt, x)
	}
	if ctx.thicknessRepair {
		ctx.repairThickness(opt, x)
	}
	geo, _ := opt.FinalConfigs(x)
	out := &preparedSample{cfg: make(map[string]preparedCfg, len(s.cfgs))}
	for _, c := range s.cfgs {
		surfaces := geo[c.id]
		if len(surfaces) == 0 {
			continue
		}
		ids := make([]int, len(surfaces))
		for i := range surfaces {
			ids[i] = surfaces[i].ID
		}
		out.cfg[c.id] = preparedCfg{
			para: paraxialSurfaces(surfaces),
			geom: geometrySurfaces(surfaces),
			ids:  ids,
		}
	}
	return out
}

func (s *gpuScreen) screenBatch(preps []*preparedSample, ctx *seedContext) ([]screenVerdict, []*solvedCam) {
	verdicts := make([]screenVerdict, len(preps))
	solved := make([]*solvedCam, len(preps))
	for _, c := range s.cfgs {
		at := make([]int, 0, len(preps))
		for i := range preps {
			if _, ok := preps[i].cfg[c.id]; ok {
				at = append(at, i)
			}
		}
		if len(at) == 0 {
			continue
		}
		camIn := make([]seedgpu.CamSystem, len(at))
		for j, i := range at {
			camIn[j] = seedgpu.CamSystem{Surfaces: preps[i].cfg[c.id].para, Cam: c.cam, Target: c.target}
		}
		camOut, err := s.dev.Cam(camIn, s.cam)
		if err != nil || len(camOut) != len(camIn) {
			// A broken screen must not reject anything.
			return verdicts, solved
		}
		parIn := make([]seedgpu.ParaxialSystem, 0, len(at))
		geoms := make([]seedgpu.GeometrySystem, 0, len(at))
		kept := make([]int, 0, len(at))
		for j, i := range at {
			pc := preps[i].cfg[c.id]
			if solved[i] == nil {
				solved[i] = &solvedCam{cam: map[string][]int{}, thick: map[string][]float64{}}
			}
			solved[i].cam[c.id] = c.cam
			solved[i].thick[c.id] = camOut[j].Airspaces

			para := append([]seedgpu.ParaxialSurface{}, pc.para...)
			geom := append([]seedgpu.GeometrySurface{}, pc.geom...)
			for k, camAt := range c.cam {
				if k < len(camOut[j].Airspaces) && camAt < len(para) {
					para[camAt].Thickness = camOut[j].Airspaces[k]
					geom[camAt].Thickness = camOut[j].Airspaces[k]
				}
			}
			parIn = append(parIn, seedgpu.ParaxialSystem{Surfaces: para, Stop: c.stop, StopRadius: c.stopR})
			geoms = append(geoms, seedgpu.GeometrySystem{Surfaces: geom})
			kept = append(kept, i)
		}
		parOut, err := s.dev.Paraxial(parIn)
		if err != nil || len(parOut) != len(parIn) {
			return verdicts, solved
		}
		gopts := s.geo
		gopts.PupilRadius = c.pupilR
		geoOut, err := s.dev.Geometry(geoms, gopts)
		if err != nil || len(geoOut) != len(geoms) {
			return verdicts, solved
		}
		for j, i := range kept {
			if parOut[j].Valid {
				pr := types.ParaxialResult{
					FocalLength:           parOut[j].EFL,
					SecondPrincipalFocus:  parOut[j].BFD,
					TotalTrack:            parOut[j].Track,
					EntrancePupilDiameter: parOut[j].EPD,
				}
				if g := s.gate.gateParaxial(c.id, pr, c.virtual); g.failed() && g.Violation > s.margin {
					verdicts[i] = screenVerdict{Reason: "gpu:" + g.Reason, Stage: g.Stage}
					continue
				}
			}
			if geoOut[j].Violation > s.margin {
				sid := 0
				if geoOut[j].Surface >= 0 && geoOut[j].Surface < len(preps[i].cfg[c.id].ids) {
					sid = preps[i].cfg[c.id].ids[geoOut[j].Surface]
				}
				verdicts[i] = screenVerdict{Reason: fmt.Sprintf("gpu:%s:%s/%d", geoOut[j].Kind, c.id, sid), Stage: 0}
			}
		}
	}
	return verdicts, solved
}

// apply writes the device's airspaces into the config's surfaces.
func (sc *solvedCam) apply(configID string, surfaces []types.Surface) {
	idx, ok := sc.cam[configID]
	if !ok {
		return
	}
	for k, at := range idx {
		if k < len(sc.thick[configID]) && at >= 0 && at < len(surfaces) {
			surfaces[at].Thickness = sc.thick[configID][k]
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
