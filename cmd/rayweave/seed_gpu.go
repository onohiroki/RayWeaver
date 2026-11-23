package main

import (
	"fmt"
	"math"

	"github.com/hiroki/rayweaver/internal/optimize"
	"github.com/hiroki/rayweaver/internal/seedgpu"
	"github.com/hiroki/rayweaver/internal/types"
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
	// score is true when every ray-gated config can be traced on the device, so
	// the screen supplies the score. Otherwise the ray stage is the CPU's and
	// the screen only rejects what it can judge identically.
	score bool
	// gate is the context the screen judges with. The back-focus gate is
	// switched off, because the cam's minimum-motion solution puts the focus
	// somewhere the CPU's Newton would not (the BFD then differs); that gate
	// stays with the CPU.
	gate *seedContext
}

// gpuScreenCfg is one config's screen setup: where its cam surfaces are, its
// first-order targets, and the fields whose grid the device traces.
type gpuScreenCfg struct {
	id  string
	cam []int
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
}

// gpuScreenField is one field as the device traces it.
type gpuScreenField struct {
	field  types.FieldDef
	weight float64
	pupil  seedgpu.TracePupil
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
	s.gate = &gateCopy
	// Every ray-gated config has to be traceable before the device's score can
	// stand in for the CPU's: a partial score would rank samples against a
	// different measurement.
	s.score = ctx.rays == "grid" && len(ctx.rayGate) > 0
	for ci := range configs {
		cfg := &configs[ci]
		fields := fieldDefsFromItems(cfg.Fields)
		rayGated := ctx.rayGate[cfg.ID] && len(fields) > 0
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
		if !ok || len(cam) == 0 || ctx.eflTargets[cfg.ID] <= 0 {
			// The screen cannot judge this config, so its score cannot stand in
			// for the CPU's partial one.
			if rayGated {
				s.score = false
			}
			continue
		}
		sc := gpuScreenCfg{id: cfg.ID, cam: cam, target: ctx.eflTargets[cfg.ID], camTarget: ctx.eflTargets[cfg.ID], stop: -1, weight: cfg.Weight}
		reflections := 0
		for i := range cfg.Surfaces {
			if cfg.Surfaces[i].Reflects() {
				reflections++
			}
		}
		if reflections%2 == 1 {
			sc.camTarget = -sc.camTarget
		}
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
		sc.rayGate = rayGated
		sc.scorable = sc.rayGate && sc.virtual && sc.pupilR > 0 && seedTraceable(cfg.Surfaces)
		for fi, f := range fields {
			p := seedgpu.TracePupil{Radius: sc.pupilR}
			if v := f.Vignetting; v != nil {
				p.ScaleX = 1 - v.CompressionX
				p.ScaleY = 1 - v.CompressionY
				p.OffsetX = v.DecenterX * sc.pupilR
				p.OffsetY = v.DecenterY * sc.pupilR
				p.Tangent = v.Tangent
				if p.ScaleX <= 0 || p.ScaleY <= 0 {
					// An empty vignetting ellipse has no pupil to trace; the
					// CPU decides what that field means.
					sc.scorable = false
				}
			}
			w := 1.0
			if fi < len(ctx.fieldWeights[ci]) && ctx.fieldWeights[ci][fi] > 0 {
				w = ctx.fieldWeights[ci][fi]
			}
			sc.fields = append(sc.fields, gpuScreenField{field: f, weight: w, pupil: p})
		}
		if sc.rayGate && !sc.scorable {
			s.score = false
		}
		s.cfgs = append(s.cfgs, sc)
	}
	if !s.score {
		for i := range s.cfgs {
			s.cfgs[i].scorable = false
		}
	}
	if len(s.cfgs) == 0 {
		return nil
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
	// score, maxSpot, throughput and scored are the device's measurement over
	// every ray-gated config and field.
	score      float64
	maxSpot    float64
	throughput float64
	scored     bool
}

// screenVerdict is one sample's screen outcome: Reason is empty when the sample
// goes to the CPU, and Stage is the funnel stage the rejection belongs to (0
// geometry, 1 first order, 2 rays).
type screenVerdict struct {
	Reason    string
	Stage     int
	Violation float64
}

// preparedSample is one sample flattened for the device: the surfaces of each
// config as the kernels take them, plus the surface ids the reasons quote. It
// holds no types.Surface, so a 20k batch stays small.
type preparedSample struct {
	cfg map[string]preparedCfg
	// pupilZ is the sample's virtual entrance-pupil plane: the axial position is
	// a sampled variable, so the trace cannot use the document's value.
	pupilZ float64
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
	if pm := ctx.pupilModelAt(x); pm != nil {
		out.pupilZ = pm.AxialPosition
	}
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

// screenBatch runs the device screen over a batch of full variable vectors and
// returns one verdict per sample ("" = hand it to the CPU) plus the device's
// answer for the samples it scored.
func (s *gpuScreen) screenBatch(preps []*preparedSample) ([]screenVerdict, []*solvedCam) {
	n := len(preps)
	verdicts := make([]screenVerdict, n)
	solved := make([]*solvedCam, n)
	// The score, the worst spot and the worst survival accumulate over configs
	// and fields; cpuOnly marks a sample the device cannot judge, which then
	// goes to the CPU with no verdict.
	score := make([]float64, n)
	maxSpot := make([]float64, n)
	throughput := make([]float64, n)
	for i := range throughput {
		throughput[i] = 1
	}
	cpuOnly := make([]bool, n)
	reject := func(i, stage int, violation float64, reason string) {
		verdicts[i] = screenVerdict{Reason: reason, Stage: stage, Violation: violation}
	}

	for _, c := range s.cfgs {
		at := make([]int, 0, n)
		for i := range preps {
			if _, ok := preps[i].cfg[c.id]; ok {
				at = append(at, i)
			} else {
				// The CPU rejects a missing config as no_geometry; the screen
				// must not score a sample it never saw.
				cpuOnly[i] = true
			}
		}
		if len(at) == 0 {
			continue
		}
		camIn := make([]seedgpu.CamSystem, len(at))
		for j, i := range at {
			camIn[j] = seedgpu.CamSystem{Surfaces: preps[i].cfg[c.id].para, Cam: c.cam, Target: c.camTarget}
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
		alive := make([]bool, len(kept))
		for j, i := range kept {
			if !parOut[j].Valid {
				// A first order the device could not compute is not a clear
				// miss; leave the sample to the CPU.
				cpuOnly[i] = true
				continue
			}
			pr := types.ParaxialResult{
				FocalLength:           parOut[j].EFL,
				SecondPrincipalFocus:  parOut[j].BFD,
				TotalTrack:            parOut[j].Track,
				EntrancePupilDiameter: parOut[j].EPD,
			}
			if g := s.gate.gateParaxial(c.id, pr, c.virtual); g.failed() && g.Violation > s.margin {
				reject(i, g.Stage, g.Violation, "gpu:"+g.Reason)
				continue
			}
			if geoOut[j].Violation > s.margin {
				sid := 0
				if geoOut[j].Surface >= 0 && geoOut[j].Surface < len(preps[i].cfg[c.id].ids) {
					sid = preps[i].cfg[c.id].ids[geoOut[j].Surface]
				}
				reject(i, 0, geoOut[j].Violation, fmt.Sprintf("gpu:%s:%s/%d", geoOut[j].Kind, c.id, sid))
				continue
			}
			alive[j] = true
		}
		if !c.scorable {
			continue
		}

		// The ray stage: the device traces each field's grid with no clear
		// aperture, so the beam reaches its natural footprint and a diameter
		// can never reject a sample. What the trace measures is the spot, the
		// survival and the beam height at every surface.
		heights := make([][]float64, n)
		for fi := range c.fields {
			field := &c.fields[fi]
			pass := make([]int, 0, len(kept))
			pos := make([]int, 0, len(kept))
			for j, i := range kept {
				if alive[j] && verdicts[i].Reason == "" {
					pass = append(pass, i)
					pos = append(pos, j)
				}
			}
			if len(pass) == 0 {
				break
			}
			batch := make([]seedgpu.TraceSystem, len(pass))
			for k, i := range pass {
				pc := preps[i].cfg[c.id]
				geom := geoms[pos[k]].Surfaces
				dir := seedFieldDirection(field.field, parOut[pos[k]].EFL)
				ts := make([]seedgpu.TraceSurface, len(geom))
				for q := range geom {
					var radius float64
					if geom[q].Curvature != 0 {
						radius = 1 / geom[q].Curvature
					}
					ts[q] = seedgpu.TraceSurface{
						Radius:    radius,
						Thickness: geom[q].Thickness,
						Index:     pc.para[q].Index,
					}
				}
				batch[k] = seedgpu.TraceSystem{Surfaces: ts, Dir: dir, PupilZ: preps[i].pupilZ}
			}
			tr, err := s.dev.Trace(batch, seedgpu.TraceOptions{
				Pupil: field.pupil, Rings: 2, Spokes: 16,
				TargetHeight: field.field.ImageHeight,
			})
			if err != nil || len(tr) != len(batch) {
				for _, i := range pass {
					cpuOnly[i] = true
				}
				continue
			}
			for k, i := range pass {
				r := tr[k]
				ratio := 0.0
				if r.Total > 0 {
					ratio = float64(r.Surviving) / float64(r.Total)
				}
				if ratio < throughput[i] {
					throughput[i] = ratio
				}
				if r.Surviving == 0 {
					// No ray of the field reaches the image plane: the sample
					// cannot image it at all. (Any surviving ray is scored, even
					// if the rest were lost — the seed does not reject a start
					// for a beam it could not carry yet.)
					reject(i, 2, 5, fmt.Sprintf("gpu:rays:%s/%d", c.id, fi))
					continue
				}
				// The score is the spot over the rays that got through, scaled by
				// the fraction that did not: a field that loses three quarters of
				// its beam is worse than one that loses none, without being
				// rejected before an optimiser has had a chance to open it up.
				loss := float64(r.Total) / float64(r.Surviving)
				score[i] += c.weight * field.weight * (r.RMS / seedSpotScale) * (r.RMS / seedSpotScale) * loss
				if r.RMS > maxSpot[i] {
					maxSpot[i] = r.RMS
				}
				if heights[i] == nil {
					heights[i] = make([]float64, len(r.Heights))
				}
				for q := range r.Heights {
					if r.Heights[q] > heights[i][q] {
						heights[i][q] = r.Heights[q]
					}
				}
			}
		}

		// The glass edge at the beam footprint: the widest beam over every
		// field, at the element's wider surface.
		for j, i := range kept {
			if !alive[j] || verdicts[i].Reason != "" || heights[i] == nil {
				continue
			}
			pc := preps[i].cfg[c.id]
			edge := make([]seedEdgeSurface, len(geoms[j].Surfaces))
			for q := range edge {
				edge[q] = seedEdgeSurface{
					ID:        pc.ids[q],
					Curvature: geoms[j].Surfaces[q].Curvature,
					Thickness: geoms[j].Surfaces[q].Thickness,
				}
			}
			if g := s.gate.gateEdgeAtBeam(c.id, edge, heights[i]); g.failed() && g.Violation > s.margin {
				reject(i, g.Stage, g.Violation, "gpu:"+g.Reason)
			}
		}
	}
	if s.score {
		for i := range preps {
			if verdicts[i].Reason != "" || cpuOnly[i] || solved[i] == nil {
				continue
			}
			solved[i].score = score[i]
			solved[i].maxSpot = maxSpot[i]
			solved[i].throughput = throughput[i]
			solved[i].scored = true
		}
	}
	return verdicts, solved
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
