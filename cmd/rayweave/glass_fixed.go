package main

import (
	"math"
	"sync"

	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/optimize"
	"github.com/onohiroki/rayweaver/internal/psf"
	"github.com/onohiroki/rayweaver/internal/pupil"
	"github.com/onohiroki/rayweaver/internal/raymath"
	"github.com/onohiroki/rayweaver/internal/seedgpu"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

// glassFixedGridRays is the legacy polar-grid launch parameter: ResolvePolarDims
// maps it to 5×5 = 25 mid-ring rays.
const glassFixedGridRays = 32

// glassSampling selects the fixed-angle spot sampler: the legacy 32-ray polar
// grid (all zero), a meridional fan, or an explicit mid-ring polar grid.
type glassSampling struct {
	FanRays    int
	GridRings  int
	GridSpokes int
}

func (s glassSampling) custom() bool {
	return s.FanRays > 0 || (s.GridRings > 0 && s.GridSpokes > 0)
}

// glassFixedField is one field angle frozen at the base design.
type glassFixedField struct {
	angle float64
	ok    bool
}

// glassFixedFields holds [config][field][wavelength] angles. A field that
// only exists as a finite conjugate (height/object_z) is left unresolved and
// its layouts fall back to the per-combination scorer.
type glassFixedFields struct {
	fields [][][]glassFixedField
}

// buildGlassFixedFields resolves the base design's field angles once. The
// image height is scaled first (--field-scale), so 0.9 freezes 90% fields.
func buildGlassFixedFields(base *glassContext, gc *glass.Catalog, wls []types.WavelengthSample, scale float64) (*glassFixedFields, error) {
	if scale <= 0 {
		scale = 1
	}
	out := &glassFixedFields{fields: make([][][]glassFixedField, len(base.configs))}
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
		out.fields[ci] = make([][]glassFixedField, len(fields))
		for fi := range fields {
			fd := fields[fi]
			out.fields[ci][fi] = make([]glassFixedField, len(wls))
			if fd.Height != 0 || fd.ObjectZ != 0 {
				continue
			}
			if fd.ImageHeight == 0 {
				for wi := range wls {
					out.fields[ci][fi][wi] = glassFixedField{angle: fd.Angle, ok: true}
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
				out.fields[ci][fi][wi] = glassFixedField{angle: glassDirectionAngle(pg.ChiefDir), ok: true}
			}
		}
	}
	return out, nil
}

func glassDirectionAngle(dir types.Vec3) float64 {
	return math.Atan2(math.Hypot(dir.X, dir.Y), dir.Z) * 180 / math.Pi
}

// scoreFixedLayoutsCPU scores prepared layouts against the frozen angles with
// dls.TraceFieldGrid. It uses the same pupil-cell area/intensity weights as the
// GPU kernel, so a CPU fixed run is the parity reference for a GPU one.
func scoreFixedLayoutsCPU(input types.Input, gc *glass.Catalog, lays []glassPrepared, wls []types.WavelengthSample, fixed *glassFixedFields, workers int, sampling glassSampling, verbose bool) []glassScored {
	if workers <= 0 {
		workers = 1
	}
	out := make([]glassScored, 0, len(lays))
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, workers)
	for _, p := range lays {
		sem <- struct{}{}
		wg.Add(1)
		go func(p glassPrepared) {
			defer wg.Done()
			defer func() { <-sem }()
			ev, ok := scoreFixedLayout(p, gc, wls, fixed, sampling)
			if !ok {
				if sampling.custom() {
					if verbose {
						errOut("glass %d rejected: fixed sampler score unavailable", p.idx)
					}
					return
				}
				// A frozen field was unsupported; keep the candidate with the
				// document's own per-combination field resolution.
				score, maxSpot, reason := scoreGlassLayout(input, p.lay.configs, gc, wls)
				if reason != "" {
					if verbose {
						errOut("glass %d rejected: %s", p.idx, reason)
					}
					return
				}
				ev = glassEval{
					index: p.idx, score: score, maxSpot: maxSpot,
					efl: p.lay.efls[0], eflStart: p.lay.eflBefore, eflErr: p.lay.eflErr,
					change: p.lay.change, axial: p.lay.axial, lateral: p.lay.lateral, color: p.lay.color,
				}
			}
			mu.Lock()
			out = append(out, glassScored{idx: p.idx, ev: ev})
			mu.Unlock()
		}(p)
	}
	wg.Wait()
	return out
}

func scoreFixedLayout(p glassPrepared, gc *glass.Catalog, wls []types.WavelengthSample, fixed *glassFixedFields, sampling glassSampling) (glassEval, bool) {
	score, maxSpot := 0.0, 0.0
	for ci := range p.lay.configs {
		cfg := &p.lay.configs[ci]
		surface.Precompute(cfg.Surfaces)
		fields := fieldDefsFromItems(cfg.Fields)
		if len(fields) == 0 {
			fields = []types.FieldDef{{}}
		}
		if ci >= len(fixed.fields) {
			return glassEval{}, false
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
					return glassEval{}, false
				}
				var points []dls.IPoint
				switch {
				case sampling.FanRays > 0:
					points, _ = dls.TraceFieldFan(gc, cfg.Surfaces, cfg.StopSurface, cfg.PupilZ, ff.angle,
						fd.Direction, w.Value, 1.0, sampling.FanRays, seedFanInset, 1, 0, fd.Vignetting)
				case sampling.GridRings > 0 && sampling.GridSpokes > 0:
					points, _ = dls.TraceFieldPolarGrid(gc, cfg.Surfaces, cfg.StopSurface, cfg.PupilZ, ff.angle,
						fd.Direction, w.Value, 1.0, sampling.GridRings, sampling.GridSpokes, 1, 0, fd.Vignetting)
				default:
					points, _ = dls.TraceFieldGrid(gc, cfg.Surfaces, cfg.StopSurface, cfg.PupilZ, ff.angle,
						fd.Direction, w.Value, 1.0, glassFixedGridRays, 0, 1, 0, fd.Vignetting)
				}
				nOK := 0
				for i := range points {
					if points[i].OK {
						nOK++
					}
				}
				if nOK < 3 {
					return glassEval{}, false
				}
				rms := dls.ComputeSpotWeightedRMS(points)
				if math.IsNaN(rms) || math.IsInf(rms, 0) || rms >= 1e6 {
					return glassEval{}, false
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
	return glassEval{
		index: p.idx, score: score, maxSpot: maxSpot,
		efl: p.lay.efls[0], eflStart: p.lay.eflBefore, eflErr: p.lay.eflErr,
		change: p.lay.change, axial: p.lay.axial, lateral: p.lay.lateral, color: p.lay.color,
	}, true
}

// glassFixedGroup is one field's slice of rays inside a combined
// config×wavelength GPU system, with its config*field*wavelength weight.
type glassFixedGroup struct {
	offset int
	count  int
	weight float64
}

// glassFixedTask is one config×wavelength GPU system: the surfaces and
// refractive indices are shared by all of that wavelength's fields, and each
// field occupies one group in sys.Rays. Combining fields cuts surface packing
// and dispatch count by the field count (7 on f28).
type glassFixedTask struct {
	layout int
	sys    seedgpu.MeritSystem
	groups []glassFixedGroup
}

// meritSpotWeightedRMS is dls.ComputeSpotWeightedRMS over MeritResults
// without building an intermediate IPoint slice. Weight and centroid rules
// match pointWeight/weightedCentroid exactly.
func meritSpotWeightedRMS(res []seedgpu.MeritResult) (float64, int) {
	total, cx, cy := 0.0, 0.0, 0.0
	nOK := 0
	for i := range res {
		r := &res[i]
		if !r.OK {
			continue
		}
		nOK++
		w := 1.0
		if r.Area > 0 && r.Intensity > 0 {
			w = r.Area * r.Intensity
		} else if r.Area > 0 {
			w = r.Area
		}
		total += w
		cx += r.X * w
		cy += r.Y * w
	}
	if total == 0 {
		return 1e6, nOK
	}
	cx /= total
	cy /= total
	var sum float64
	for i := range res {
		r := &res[i]
		if !r.OK {
			continue
		}
		w := 1.0
		if r.Area > 0 && r.Intensity > 0 {
			w = r.Area * r.Intensity
		} else if r.Area > 0 {
			w = r.Area
		}
		dx, dy := r.X-cx, r.Y-cy
		sum += w * (dx*dx + dy*dy)
	}
	return math.Sqrt(sum / total), nOK
}

// scoreFixedLayoutsGPU traces the frozen-angle grids on the device. Building a
// task no longer calls ComputeFieldGrid: the angle is already in fixed.
func scoreFixedLayoutsGPU(dev *seedgpu.Device, input types.Input, gc *glass.Catalog, lays []glassPrepared, wls []types.WavelengthSample, fixed *glassFixedFields, workers int, sampling glassSampling, verbose bool) ([]glassScored, int, int) {
	if dev == nil || dev.CPU() {
		return scoreFixedLayoutsCPU(input, gc, lays, wls, fixed, workers, sampling, verbose), 0, 0
	}
	if workers <= 0 {
		workers = 1
	}
	tasks := make([][]glassFixedTask, len(lays))
	ok := make([]bool, len(lays))
	var wg sync.WaitGroup
	sem := make(chan struct{}, workers)
	for li := range lays {
		sem <- struct{}{}
		wg.Add(1)
		go func(li int) {
			defer wg.Done()
			defer func() { <-sem }()
			ts, buildOK := buildFixedTasks(lays[li].lay.configs, gc, wls, fixed, sampling)
			if buildOK {
				tasks[li] = ts
				ok[li] = true
			}
		}(li)
	}
	wg.Wait()

	all := make([]glassFixedTask, 0)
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
	// Fields share one config×wavelength system, so a 4096-system batch
	// carries many more rays than the old one-field 256-system batches while
	// paying a fraction of the surface-packing and dispatch overhead.
	const batchSize = 4096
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
			got, err := dev.TraceMeritBatchNoHeights(batch, false)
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
				if len(res) != len(task.sys.Rays) || len(task.groups) == 0 {
					failed[li] = true
					continue
				}
				layoutFailed := false
				for _, g := range task.groups {
					if g.offset < 0 || g.count <= 0 || g.offset+g.count > len(res) {
						layoutFailed = true
						break
					}
					rms, nOK := meritSpotWeightedRMS(res[g.offset : g.offset+g.count])
					if nOK < 3 || math.IsNaN(rms) || math.IsInf(rms, 0) || rms >= 1e6 {
						layoutFailed = true
						break
					}
					score[li] += g.weight * rms * rms
					if rms > maxSpot[li] {
						maxSpot[li] = rms
					}
				}
				if layoutFailed {
					failed[li] = true
				}
			}
		}
	}

	out := make([]glassScored, 0, len(lays))
	fallbacks := 0
	for li, p := range lays {
		if ok[li] && !failed[li] {
			out = append(out, glassScored{idx: p.idx, ev: glassEval{
				index: p.idx, score: score[li], maxSpot: maxSpot[li],
				efl: p.lay.efls[0], eflStart: p.lay.eflBefore, eflErr: p.lay.eflErr,
				change: p.lay.change, axial: p.lay.axial, lateral: p.lay.lateral, color: p.lay.color,
			}})
			continue
		}
		fallbacks++
		ev, fixedOK := scoreFixedLayout(p, gc, wls, fixed, sampling)
		if !fixedOK {
			if sampling.custom() {
				if verbose {
					errOut("glass %d rejected: fixed sampler score unavailable", p.idx)
				}
				continue
			}
			sc, ms, reason := scoreGlassLayout(input, p.lay.configs, gc, wls)
			if reason != "" {
				if verbose {
					errOut("glass %d rejected: %s", p.idx, reason)
				}
				continue
			}
			ev = glassEval{
				index: p.idx, score: sc, maxSpot: ms,
				efl: p.lay.efls[0], eflStart: p.lay.eflBefore, eflErr: p.lay.eflErr,
				change: p.lay.change, axial: p.lay.axial, lateral: p.lay.lateral, color: p.lay.color,
			}
		}
		out = append(out, glassScored{idx: p.idx, ev: ev})
	}
	return out, gpuSystems, fallbacks
}

// fixedRaysPerField is the nominal launch count for a sampler before
// vignetting clipping; it is used only to size the combined rays slice.
func fixedRaysPerField(sampling glassSampling) int {
	if sampling.FanRays > 0 {
		return sampling.FanRays
	}
	if sampling.GridRings > 0 && sampling.GridSpokes > 0 {
		return sampling.GridRings * sampling.GridSpokes
	}
	rings, spokes := raymath.ResolvePolarDims(glassFixedGridRays, 0, 0)
	return rings * spokes
}

// appendFixedMeritRays builds the GPU launch rays directly from the pupil
// sampler, matching pupil.Launch's OPLScalar origins, OPLDelta and vignette
// clip without allocating an intermediate []pupil.Sample per field.
func appendFixedMeritRays(dst []seedgpu.MeritRay, sampling glassSampling, aperture float64, dir types.Vec3, cx, cy float64, vig *types.VignettingDef, fanFieldDir []float64) ([]seedgpu.MeritRay, bool) {
	var pts []raymath.GridPoint
	switch {
	case sampling.FanRays > 0:
		fx, fy := raymath.FieldAzimuth(fanFieldDir)
		pts = raymath.FanGrid(sampling.FanRays, aperture, seedFanInset, fx, fy)
	case sampling.GridRings > 0 && sampling.GridSpokes > 0:
		pts = raymath.PolarGridMid(sampling.GridRings, sampling.GridSpokes, aperture, 0, false)
	default:
		pts = raymath.PupilGridOuter(glassFixedGridRays, aperture, types.GridPolar, 0, 0, 0, false)
	}
	n := 0
	for _, p := range pts {
		if vig != nil && !vig.Contains(p.X, p.Y, aperture) {
			continue
		}
		dst = append(dst, seedgpu.MeritRay{
			PupilX: p.X, PupilY: p.Y, Area: p.Area,
			Origin:   [3]float64{cx + p.X, cy + p.Y, -100},
			Dir:      [3]float64{dir.X, dir.Y, dir.Z},
			OPLDelta: -(p.X*dir.X + p.Y*dir.Y),
		})
		n++
	}
	if n < 3 {
		return dst, false
	}
	return dst, true
}

func buildFixedTasks(configs []optimize.ConfigInput, gc *glass.Catalog, wls []types.WavelengthSample, fixed *glassFixedFields, sampling glassSampling) ([]glassFixedTask, bool) {
	if len(configs) == 0 || len(wls) == 0 {
		return nil, false
	}
	if sampling.FanRays > 0 && sampling.FanRays < 3 {
		return nil, false
	}
	if sampling.GridRings > 0 && (sampling.GridRings < 1 || sampling.GridSpokes < 2) {
		return nil, false
	}
	var out []glassFixedTask
	for ci := range configs {
		cfg := &configs[ci]
		surface.Precompute(cfg.Surfaces)
		if !seedgpu.CanTraceMerit(cfg.Surfaces) {
			return nil, false
		}
		fields := fieldDefsFromItems(cfg.Fields)
		if len(fields) == 0 {
			fields = []types.FieldDef{{}}
		}
		configWeight := cfg.Weight
		if configWeight <= 0 {
			configWeight = 1
		}
		for wi, w := range wls {
			if w.Value <= 0 {
				continue
			}
			indices := make([]float64, len(cfg.Surfaces))
			for i := range cfg.Surfaces {
				n, err := gc.RefractiveIndex(cfg.Surfaces[i].Material, w.Value)
				if err != nil {
					return nil, false
				}
				indices[i] = n
			}
			ms, err := seedgpu.FlattenMeritSurfaces(cfg.Surfaces, indices)
			if err != nil {
				return nil, false
			}
			aperture := dls.ApertureRadiusForGrid(cfg.Surfaces, cfg.StopSurface, w.Value, gc, 1.0, 0)
			if aperture <= 0 {
				return nil, false
			}
			perField := fixedRaysPerField(sampling)
			rays := make([]seedgpu.MeritRay, 0, len(fields)*perField)
			groups := make([]glassFixedGroup, 0, len(fields))
			for fi := range fields {
				if ci >= len(fixed.fields) || fi >= len(fixed.fields[ci]) || wi >= len(fixed.fields[ci][fi]) {
					return nil, false
				}
				fd := fields[fi]
				ff := fixed.fields[ci][fi][wi]
				if !ff.ok {
					return nil, false
				}
				fieldWeight := 1.0
				if fi < len(cfg.Fields) && cfg.Fields[fi].Weight > 0 {
					fieldWeight = cfg.Fields[fi].Weight
				}
				wlWeight := w.Weight
				if wlWeight <= 0 {
					wlWeight = 1
				}
				dir := raymath.DirectionFromField(ff.angle, fd.Direction)
				cx, cy := pupil.GridCentre(dir, cfg.PupilZ, -100)
				offset := len(rays)
				var ok bool
				rays, ok = appendFixedMeritRays(rays, sampling, aperture, dir, cx, cy, fd.Vignetting, fd.Direction)
				if !ok {
					return nil, false
				}
				groups = append(groups, glassFixedGroup{
					offset: offset, count: len(rays) - offset,
					weight: configWeight * fieldWeight * wlWeight,
				})
			}
			if len(groups) > 0 {
				out = append(out, glassFixedTask{
					sys:    seedgpu.MeritSystem{Surfaces: ms, Rays: rays},
					groups: groups,
				})
			}
		}
	}
	return out, len(out) > 0
}
