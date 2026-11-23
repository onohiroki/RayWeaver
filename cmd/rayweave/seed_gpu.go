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

func (s *gpuScreen) screenBatch(xs [][]float64, opt *optimize.Optimizer, ctx *seedContext) ([]screenVerdict, []*solvedCam) {
	reasons := make([]screenVerdict, len(xs))
	solved := make([]*solvedCam, len(xs))
	for _, c := range s.cfgs {
		// Gather the samples that have geometry for this config.
		type item struct {
			at       int
			surfaces []types.Surface
		}
		items := make([]item, 0, len(xs))
		for i := range xs {
			geo, _ := opt.FinalConfigs(xs[i])
			surfaces := geo[c.id]
			if len(surfaces) == 0 {
				continue
			}
			items = append(items, item{at: i, surfaces: surfaces})
		}
		if len(items) == 0 {
			continue
		}
		camIn := make([]seedgpu.CamSystem, len(items))
		for j := range items {
			camIn[j] = seedgpu.CamSystem{Surfaces: paraxialSurfaces(items[j].surfaces), Cam: c.cam, Target: c.target}
		}
		camOut, err := s.dev.Cam(camIn, s.cam)
		if err != nil || len(camOut) != len(camIn) {
			// A broken screen must not reject anything.
			return reasons, solved
		}
		// Every position keeps the device's layout: the CPU evaluates the gates
		// on the same airspaces the screen judged, so the two agree and the CPU
		// does not pay for a second cam solve.
		for j := range items {
			if solved[items[j].at] == nil {
				solved[items[j].at] = &solvedCam{cam: map[string][]int{}, thick: map[string][]float64{}}
			}
			solved[items[j].at].cam[c.id] = c.cam
			solved[items[j].at].thick[c.id] = camOut[j].Airspaces
		}
		// Apply the solved airspaces and check the first-order gates.
		parIn := make([]seedgpu.ParaxialSystem, len(items))
		applied := make([][]types.Surface, len(items))
		for j := range items {
			if !camOut[j].Converged {
				continue
			}
			surfaces := append([]types.Surface{}, items[j].surfaces...)
			for k, at := range c.cam {
				surfaces[at].Thickness = camOut[j].Airspaces[k]
			}
			applied[j] = surfaces
			parIn[j] = seedgpu.ParaxialSystem{Surfaces: paraxialSurfaces(surfaces), Stop: c.stop, StopRadius: c.stopR}
		}
		// Only the converged positions can be screened; the rest go to the CPU.
		batchIdx := make([]int, 0, len(items))
		batchIn := make([]seedgpu.ParaxialSystem, 0, len(items))
		for j := range parIn {
			if applied[j] != nil {
				batchIdx = append(batchIdx, j)
				batchIn = append(batchIn, parIn[j])
			}
		}
		if len(batchIn) == 0 {
			continue
		}
		parOut, err := s.dev.Paraxial(batchIn)
		if err != nil || len(parOut) != len(batchIn) {
			return reasons, solved
		}
		for bi, j := range batchIdx {
			if !parOut[bi].Valid {
				continue
			}
			pr := types.ParaxialResult{
				FocalLength:           parOut[bi].EFL,
				SecondPrincipalFocus:  parOut[bi].BFD,
				TotalTrack:            parOut[bi].Track,
				EntrancePupilDiameter: parOut[bi].EPD,
			}
			g := s.gate.gateParaxial(c.id, pr, c.virtual)
			if g.failed() && g.Violation > s.margin {
				reasons[items[j].at] = screenVerdict{Reason: "gpu:" + g.Reason, Stage: g.Stage}
				continue
			}
			gopts := s.geo
			gopts.PupilRadius = c.pupilR
			gr, err := s.dev.Geometry([]seedgpu.GeometrySystem{{
				Surfaces: geometrySurfaces(applied[j]),
			}}, gopts)
			if err != nil || len(gr) != 1 {
				continue
			}
			if gr[0].Violation > s.margin {
				sid := 0
				if gr[0].Surface >= 0 && gr[0].Surface < len(applied[j]) {
					sid = applied[j][gr[0].Surface].ID
				}
				reasons[items[j].at] = screenVerdict{Reason: fmt.Sprintf("gpu:%s:%s/%d", gr[0].Kind, c.id, sid), Stage: 0}
			}
		}
	}
	return reasons, solved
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
