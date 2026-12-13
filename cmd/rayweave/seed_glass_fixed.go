package main

import (
	"math"
	"sync"

	"github.com/hiroki/rayweaver/internal/dls"
	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/optimize"
	"github.com/hiroki/rayweaver/internal/psf"
	"github.com/hiroki/rayweaver/internal/pupil"
	"github.com/hiroki/rayweaver/internal/raymath"
	"github.com/hiroki/rayweaver/internal/seedgpu"
	"github.com/hiroki/rayweaver/internal/surface"
	"github.com/hiroki/rayweaver/internal/types"
)

// seedGlassFixedField is one field angle frozen at the base design.
type seedGlassFixedField struct {
	angle float64
	ok    bool
}

// seedGlassFixedFields holds [config][field][wavelength] angles. A field that
// only exists as a finite conjugate (height/object_z) is left unresolved and
// its layouts fall back to the per-combination scorer.
type seedGlassFixedFields struct {
	fields [][][]seedGlassFixedField
}

// buildSeedGlassFixedFields resolves the base design's field angles once. The
// image height is scaled first (--field-scale), so 0.9 freezes 90% fields.
func buildSeedGlassFixedFields(base *seedGlassContext, gc *glass.Catalog, wls []types.WavelengthSample, scale float64) (*seedGlassFixedFields, error) {
	if scale <= 0 {
		scale = 1
	}
	out := &seedGlassFixedFields{fields: make([][][]seedGlassFixedField, len(base.configs))}
	for ci := range base.configs {
		cfg := &base.configs[ci]
		fields := fieldDefsFromItems(cfg.Fields)
		if len(fields) == 0 {
			fields = []types.FieldDef{{}}
		}
		ref := cfg.RefSurface
		if ref <= 0 {
			ref = len(cfg.Surfaces) - 1
		}
		out.fields[ci] = make([][]seedGlassFixedField, len(fields))
		for fi := range fields {
			fd := fields[fi]
			out.fields[ci][fi] = make([]seedGlassFixedField, len(wls))
			if fd.Height != 0 || fd.ObjectZ != 0 {
				continue
			}
			if fd.ImageHeight == 0 {
				for wi := range wls {
					out.fields[ci][fi][wi] = seedGlassFixedField{angle: fd.Angle, ok: true}
				}
				continue
			}
			fd.ImageHeight *= scale
			for wi, w := range wls {
				if w.Value <= 0 {
					continue
				}
				pg, err := psf.ComputeFieldGrid(
					types.System{Surfaces: cfg.Surfaces, StopSurface: cfg.StopSurface},
					gc, fd, ref, 32, w.Value, types.GridPolar, cfg.Pupil, cfg.RayDefinition)
				if err != nil || pg == nil {
					continue
				}
				out.fields[ci][fi][wi] = seedGlassFixedField{angle: seedGlassDirectionAngle(pg.ChiefDir), ok: true}
			}
		}
	}
	return out, nil
}

func seedGlassDirectionAngle(dir types.Vec3) float64 {
	return math.Atan2(math.Hypot(dir.X, dir.Y), dir.Z) * 180 / math.Pi
}

// scoreFixedLayoutsCPU scores prepared layouts against the frozen angles with
// dls.TraceFieldGrid. It uses the same pupil-cell area/intensity weights as the
// GPU kernel, so a CPU fixed run is the parity reference for a GPU one.
func scoreFixedLayoutsCPU(input types.Input, gc *glass.Catalog, lays []seedGlassPrepared, wls []types.WavelengthSample, fixed *seedGlassFixedFields, workers int, verbose bool) []seedGlassScored {
	if workers <= 0 {
		workers = 1
	}
	out := make([]seedGlassScored, 0, len(lays))
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, workers)
	for _, p := range lays {
		sem <- struct{}{}
		wg.Add(1)
		go func(p seedGlassPrepared) {
			defer wg.Done()
			defer func() { <-sem }()
			ev, ok := scoreFixedLayout(p, gc, wls, fixed)
			if !ok {
				// A frozen field was unsupported; keep the candidate with the
				// document's own per-combination field resolution.
				score, maxSpot, reason := scoreGlassLayout(input, p.lay.configs, gc, wls)
				if reason != "" {
					if verbose {
						errOut("glass %d rejected: %s", p.idx, reason)
					}
					return
				}
				ev = seedGlassEval{
					index: p.idx, score: score, maxSpot: maxSpot,
					efl: p.lay.efls[0], eflStart: p.lay.eflBefore, eflErr: p.lay.eflErr,
					change: p.lay.change, axial: p.lay.axial, lateral: p.lay.lateral, color: p.lay.color,
				}
			}
			mu.Lock()
			out = append(out, seedGlassScored{idx: p.idx, ev: ev})
			mu.Unlock()
		}(p)
	}
	wg.Wait()
	return out
}

func scoreFixedLayout(p seedGlassPrepared, gc *glass.Catalog, wls []types.WavelengthSample, fixed *seedGlassFixedFields) (seedGlassEval, bool) {
	score, maxSpot := 0.0, 0.0
	for ci := range p.lay.configs {
		cfg := &p.lay.configs[ci]
		surface.Precompute(cfg.Surfaces)
		fields := fieldDefsFromItems(cfg.Fields)
		if len(fields) == 0 {
			fields = []types.FieldDef{{}}
		}
		if ci >= len(fixed.fields) {
			return seedGlassEval{}, false
		}
		configWeight := cfg.Weight
		if configWeight <= 0 {
			configWeight = 1
		}
		for fi := range fields {
			fd := fields[fi]
			fieldWeight := 1.0
			if fi < len(cfg.Fields) && cfg.Fields[fi].Weight > 0 {
				fieldWeight = cfg.Fields[fi].Weight
			}
			for wi, w := range wls {
				if w.Value <= 0 || ci >= len(fixed.fields) || fi >= len(fixed.fields[ci]) || wi >= len(fixed.fields[ci][fi]) {
					continue
				}
				ff := fixed.fields[ci][fi][wi]
				if !ff.ok {
					return seedGlassEval{}, false
				}
				points, _ := dls.TraceFieldGrid(gc, cfg.Surfaces, cfg.StopSurface, cfg.PupilZ, ff.angle,
					fd.Direction, w.Value, 1.0, 32, 0, 1, 0, fd.Vignetting)
				nOK := 0
				for i := range points {
					if points[i].OK {
						nOK++
					}
				}
				if nOK < 3 {
					return seedGlassEval{}, false
				}
				rms := dls.ComputeSpotWeightedRMS(points)
				if math.IsNaN(rms) || math.IsInf(rms, 0) || rms >= 1e6 {
					return seedGlassEval{}, false
				}
				wlWeight := w.Weight
				if wlWeight <= 0 {
					wlWeight = 1
				}
				score += configWeight * fieldWeight * wlWeight * rms * rms
				if rms > maxSpot {
					maxSpot = rms
				}
			}
		}
	}
	return seedGlassEval{
		index: p.idx, score: score, maxSpot: maxSpot,
		efl: p.lay.efls[0], eflStart: p.lay.eflBefore, eflErr: p.lay.eflErr,
		change: p.lay.change, axial: p.lay.axial, lateral: p.lay.lateral, color: p.lay.color,
	}, true
}

// seedGlassFixedTask is one frozen-angle device system.
type seedGlassFixedTask struct {
	layout int
	weight float64
	sys    seedgpu.MeritSystem
}

// scoreFixedLayoutsGPU traces the frozen-angle grids on the device. Building a
// task no longer calls ComputeFieldGrid: the angle is already in fixed.
func scoreFixedLayoutsGPU(dev *seedgpu.Device, input types.Input, gc *glass.Catalog, lays []seedGlassPrepared, wls []types.WavelengthSample, fixed *seedGlassFixedFields, workers int, verbose bool) ([]seedGlassScored, int, int) {
	if dev == nil || dev.CPU() {
		return scoreFixedLayoutsCPU(input, gc, lays, wls, fixed, workers, verbose), 0, 0
	}
	if workers <= 0 {
		workers = 1
	}
	tasks := make([][]seedGlassFixedTask, len(lays))
	ok := make([]bool, len(lays))
	var wg sync.WaitGroup
	sem := make(chan struct{}, workers)
	for li := range lays {
		sem <- struct{}{}
		wg.Add(1)
		go func(li int) {
			defer wg.Done()
			defer func() { <-sem }()
			ts, buildOK := buildFixedTasks(lays[li].lay.configs, gc, wls, fixed)
			if buildOK {
				tasks[li] = ts
				ok[li] = true
			}
		}(li)
	}
	wg.Wait()

	all := make([]seedGlassFixedTask, 0)
	for li := range tasks {
		for _, t := range tasks[li] {
			t.layout = li
			all = append(all, t)
		}
	}
	gpuSystems := len(all)
	score := make([]float64, len(lays))
	maxSpot := make([]float64, len(lays))
	failed := make([]bool, len(lays))
	groups := map[int][]int{}
	for i := range all {
		n := len(all[i].sys.Surfaces)
		groups[n] = append(groups[n], i)
	}
	const batchSize = 256
	for _, idxs := range groups {
		for start := 0; start < len(idxs); start += batchSize {
			end := start + batchSize
			if end > len(idxs) {
				end = len(idxs)
			}
			batch := make([]seedgpu.MeritSystem, 0, end-start)
			for _, ti := range idxs[start:end] {
				batch = append(batch, all[ti].sys)
			}
			got, err := dev.TraceMeritBatch(batch, false, true)
			if err != nil || len(got) != len(batch) {
				for _, ti := range idxs[start:end] {
					failed[all[ti].layout] = true
				}
				continue
			}
			for k, ti := range idxs[start:end] {
				task := &all[ti]
				li := task.layout
				if failed[li] {
					continue
				}
				res := got[k]
				if len(res) != len(task.sys.Rays) {
					failed[li] = true
					continue
				}
				points := make([]dls.IPoint, len(res))
				nOK := 0
				for j := range res {
					r := res[j]
					points[j] = dls.IPoint{X: r.X, Y: r.Y, OPL: r.OPL, OK: r.OK,
						Area: r.Area, Intensity: r.Intensity, PupilX: r.PupilX, PupilY: r.PupilY}
					if r.OK {
						nOK++
					}
				}
				if nOK < 3 {
					failed[li] = true
					continue
				}
				rms := dls.ComputeSpotWeightedRMS(points)
				if math.IsNaN(rms) || math.IsInf(rms, 0) || rms >= 1e6 {
					failed[li] = true
					continue
				}
				score[li] += task.weight * rms * rms
				if rms > maxSpot[li] {
					maxSpot[li] = rms
				}
			}
		}
	}

	out := make([]seedGlassScored, 0, len(lays))
	fallbacks := 0
	for li, p := range lays {
		if ok[li] && !failed[li] {
			out = append(out, seedGlassScored{idx: p.idx, ev: seedGlassEval{
				index: p.idx, score: score[li], maxSpot: maxSpot[li],
				efl: p.lay.efls[0], eflStart: p.lay.eflBefore, eflErr: p.lay.eflErr,
				change: p.lay.change, axial: p.lay.axial, lateral: p.lay.lateral, color: p.lay.color,
			}})
			continue
		}
		fallbacks++
		ev, fixedOK := scoreFixedLayout(p, gc, wls, fixed)
		if !fixedOK {
			sc, ms, reason := scoreGlassLayout(input, p.lay.configs, gc, wls)
			if reason != "" {
				if verbose {
					errOut("glass %d rejected: %s", p.idx, reason)
				}
				continue
			}
			ev = seedGlassEval{
				index: p.idx, score: sc, maxSpot: ms,
				efl: p.lay.efls[0], eflStart: p.lay.eflBefore, eflErr: p.lay.eflErr,
				change: p.lay.change, axial: p.lay.axial, lateral: p.lay.lateral, color: p.lay.color,
			}
		}
		out = append(out, seedGlassScored{idx: p.idx, ev: ev})
	}
	return out, gpuSystems, fallbacks
}

func buildFixedTasks(configs []optimize.ConfigInput, gc *glass.Catalog, wls []types.WavelengthSample, fixed *seedGlassFixedFields) ([]seedGlassFixedTask, bool) {
	if len(configs) == 0 || len(wls) == 0 {
		return nil, false
	}
	var out []seedGlassFixedTask
	for ci := range configs {
		cfg := &configs[ci]
		surface.Precompute(cfg.Surfaces)
		fields := fieldDefsFromItems(cfg.Fields)
		if len(fields) == 0 {
			fields = []types.FieldDef{{}}
		}
		configWeight := cfg.Weight
		if configWeight <= 0 {
			configWeight = 1
		}
		for fi := range fields {
			fd := fields[fi]
			fieldWeight := 1.0
			if fi < len(cfg.Fields) && cfg.Fields[fi].Weight > 0 {
				fieldWeight = cfg.Fields[fi].Weight
			}
			for wi, w := range wls {
				if w.Value <= 0 || ci >= len(fixed.fields) || fi >= len(fixed.fields[ci]) || wi >= len(fixed.fields[ci][fi]) {
					continue
				}
				ff := fixed.fields[ci][fi][wi]
				if !ff.ok {
					return nil, false
				}
				dir := raymath.DirectionFromField(ff.angle, fd.Direction)
				ms, ok := buildFixedMeritSystem(cfg, gc, dir, w.Value, 32, fd.Vignetting)
				if !ok {
					return nil, false
				}
				wlWeight := w.Weight
				if wlWeight <= 0 {
					wlWeight = 1
				}
				out = append(out, seedGlassFixedTask{weight: configWeight * fieldWeight * wlWeight, sys: ms})
			}
		}
	}
	return out, len(out) > 0
}

func buildFixedMeritSystem(cfg *optimize.ConfigInput, gc *glass.Catalog, dir types.Vec3, wavelength float64, numRays int, vig *types.VignettingDef) (seedgpu.MeritSystem, bool) {
	if cfg == nil || numRays < 3 || !seedgpu.CanTraceMeritSweep(cfg.Surfaces) {
		return seedgpu.MeritSystem{}, false
	}
	aperture := dls.ApertureRadiusForGrid(cfg.Surfaces, cfg.StopSurface, wavelength, gc, 1.0, 0)
	if aperture <= 0 {
		return seedgpu.MeritSystem{}, false
	}
	cx, cy := pupil.GridCentre(dir, cfg.PupilZ, -100)
	samples := pupil.Launch(pupil.LaunchSpec{
		NumRays: numRays, GridType: types.GridPolar, ApertureRadius: aperture,
		RayDir: dir, CentreX: cx, CentreY: cy, ZStart: -100,
		OPLMode: pupil.OPLScalar, SkipGlassPath: math.Hypot(dir.X, dir.Y) < 1e-9, Vig: vig,
	})
	if len(samples) < 3 {
		return seedgpu.MeritSystem{}, false
	}
	indices := make([]float64, len(cfg.Surfaces))
	for i := range cfg.Surfaces {
		n, err := gc.RefractiveIndex(cfg.Surfaces[i].Material, wavelength)
		if err != nil {
			return seedgpu.MeritSystem{}, false
		}
		indices[i] = n
	}
	ms, err := seedgpu.FlattenMeritSurfaces(cfg.Surfaces, indices)
	if err != nil {
		return seedgpu.MeritSystem{}, false
	}
	rays := make([]seedgpu.MeritRay, len(samples))
	for i, s := range samples {
		rays[i] = seedgpu.MeritRay{
			PupilX: s.PupilX, PupilY: s.PupilY, Area: s.Area,
			Origin:   [3]float64{s.Origin.X, s.Origin.Y, s.Origin.Z},
			Dir:      [3]float64{s.Dir.X, s.Dir.Y, s.Dir.Z},
			OPLDelta: s.OPLDelta,
		}
	}
	return seedgpu.MeritSystem{Surfaces: ms, Rays: rays}, true
}
