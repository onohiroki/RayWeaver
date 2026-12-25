package optimize

import (
	"math"

	"github.com/hiroki/rayweaver/internal/chief"
	"github.com/hiroki/rayweaver/internal/dls"
	"github.com/hiroki/rayweaver/internal/glass"
	"github.com/hiroki/rayweaver/internal/types"
)

// imageHeightTargetForField returns the requested target height and soft
// width for config field i: an image_height_target term naming the field wins
// (its target overrides the declared height and its soft_aperture sets the
// margin width), else the field's declared image_height is the target.
func imageHeightTargetForField(cfg *config, i int) (target, softWidth float64, ok bool) {
	if cfg == nil || i < 0 || i >= len(cfg.fields) {
		return 0, 0, false
	}
	f := &cfg.fields[i]
	scan := func(terms []meritTerm) {
		for j := range terms {
			t := &terms[j]
			if t.kind != MeritImageHeightTarget || t.fieldIndex != i {
				continue
			}
			if t.target != 0 {
				target = math.Abs(t.target)
			}
			if t.softAperture > 0 {
				softWidth = t.softAperture
			}
		}
	}
	scan(cfg.meritTerms)
	for _, terms := range cfg.meritModes {
		scan(terms)
	}
	if target == 0 && f.ImageHeight != 0 {
		target = math.Abs(f.ImageHeight)
	}
	if target == 0 {
		return 0, 0, false
	}
	if softWidth <= 0 {
		softWidth = dls.DefaultSoftAperture
	}
	return target, softWidth, true
}

// ImageHeightTargetDiagnostics measures every config field carrying an image
// height (declared image_height or an image_height_target term) at x with the
// stop-centre chief ray and reports whether the target is satisfied by a
// passing ray.
func (o *Optimizer) ImageHeightTargetDiagnostics(x []float64) []types.ImageHeightTargetResult {
	if len(o.configs) == 0 {
		return nil
	}
	configSurfaces, tempGC, _ := o.applyVariables(x)
	gc := effectiveGC(o.gc, tempGC)
	var out []types.ImageHeightTargetResult
	for ci := range o.configs {
		cfg := &o.configs[ci]
		surfaces, ok := configSurfaces[cfg.id]
		if !ok || len(surfaces) == 0 {
			continue
		}
		wl := cfg.referenceWavelength
		if wl <= 0 {
			wl = types.DefaultWavelength
		}
		for i := range cfg.fields {
			target, softWidth, ok := imageHeightTargetForField(cfg, i)
			if !ok {
				continue
			}
			angle := o.fieldSizingAngle(cfg, i, surfaces, gc, wl)
			dx, dy := fieldTargetDirection(cfg, i)
			eval, ok := o.evaluateFieldChiefTarget(cfg, surfaces, gc, angle, dx, dy, wl, softWidth, types.TraceOptions{})
			row := types.ImageHeightTargetResult{
				Config:     cfg.id,
				FieldIndex: i,
				FieldID:    cfg.fields[i].ID,
				Mode:       cfg.fields[i].ImageHeightMode,
				TargetMM:   target,
				AngleDeg:   angle,
			}
			if ok {
				row.ImageHeightMM = eval.ImageHeightMM
				row.Reached = eval.Reached
				row.MinMargin = eval.MinMargin
				row.Progress = eval.Progress
				row.Satisfied = eval.Reached && math.Abs(eval.ImageHeightMM-target) <= chief.ImageHeightTol(target)
			}
			out = append(out, row)
		}
	}
	return out
}

// chiefTargetEvaluation is one stop-centre chief-ray evaluation of a field:
// the traced image height (virtual when blocked), its soft survival/progress
// and the worst signed margin.
type chiefTargetEvaluation struct {
	AngleDeg      float64
	ImageHeightMM float64
	Reached       bool
	Survival      float64
	Progress      float64
	MinMargin     float64
	HasMargin     bool
	UsedFallback  bool
}

// evaluateFieldChiefTarget constructs and soft-traces the chief ray of one
// field through the stop centre using the optimizer's search trace options.
func (o *Optimizer) evaluateFieldChiefTarget(cfg *config, surfaces []types.Surface, gc *glass.Catalog, angleDeg, dx, dy, wavelength, softWidth float64, opts types.TraceOptions) (chiefTargetEvaluation, bool) {
	if len(surfaces) == 0 {
		return chiefTargetEvaluation{}, false
	}
	refID := surfaces[len(surfaces)-1].ID
	sys := types.System{Surfaces: surfaces, StopSurface: cfg.stopSurface, Pupil: cfg.pupilModel, TraceOptions: opts}
	res, ok := chief.TraceStopCentreChiefRay(sys, gc, angleDeg, dx, dy, wavelength, refID, softWidth, opts)
	if !ok {
		return chiefTargetEvaluation{}, false
	}
	return chiefTargetEvaluation{
		AngleDeg:      angleDeg,
		ImageHeightMM: res.ImageHeightMM,
		Reached:       res.Reached,
		Survival:      res.Survival,
		Progress:      res.Progress,
		MinMargin:     res.MinMargin,
		HasMargin:     res.HasMargin,
		UsedFallback:  res.UsedFallback,
	}, true
}

// fieldTargetDirection returns the normalized image-plane azimuth of config
// field position i (the same default +Y the merit terms use).
func fieldTargetDirection(cfg *config, i int) (dx, dy float64) {
	dx, dy = 0, 1
	if cfg != nil && i >= 0 && i < len(cfg.fields) {
		if ok := len(cfg.fields[i].Direction) >= 2; ok {
			dx, dy = normalizeDir(cfg.fields[i].Direction)
		}
	}
	return dx, dy
}

// evaluateImageHeightTargetTerm evaluates the image_height_target merit kind.
//
// The term's `target` is the requested real image height H (0 = the field's
// declared image_height). The field angle is resolved by the field's mode: a
// paraxial image-height field uses atan(H/|EFL|) from the current paraxial
// EFL. The stop-centre chief ray is soft-traced; the returned scalar is the
// combined nonnegative penalty
//
//	hypot(h_virtual − H, max(0, −m_min))
//
// where h_virtual is the image height on the soft-continued path and m_min
// the worst signed soft margin. When the ray is clear this is |h − H|. An
// aperture clip does not bend the continued path, so h_virtual stays the
// passing height and clipping cannot be used to erase the height error; the
// margin deficit adds a linear recovery gradient outside the smoothstep width.
// residualTarget() returns 0 for this kind, so the generic squared residual is
// the square of this combined penalty.
func (o *Optimizer) evaluateImageHeightTargetTerm(cfg *config, term *meritTerm, surfaces []types.Surface, gc *glass.Catalog) float64 {
	target := term.target
	if target == 0 && term.fieldIndex >= 0 && term.fieldIndex < len(cfg.fields) {
		target = math.Abs(cfg.fields[term.fieldIndex].ImageHeight)
	}
	if target == 0 {
		return 0
	}
	angle := o.termFieldAngle(cfg, term, surfaces, gc)
	wl := term.wavelength
	if wl <= 0 {
		wl = effectiveReferenceWavelength(cfg.referenceWavelength)
	}
	width := term.softAperture
	if !(width > 0) {
		width = dls.DefaultSoftAperture
	}
	dx, dy := term.fieldDirX, term.fieldDirY
	if dx == 0 && dy == 0 {
		dx, dy = 0, 1
	}
	eval, ok := o.evaluateFieldChiefTarget(cfg, surfaces, gc, angle, dx, dy, wl, width, o.searchTraceOptionsFor(cfg, surfaces))
	if !ok {
		return o.spotDegenerate
	}
	heightErr := eval.ImageHeightMM - target
	deficit := 0.0
	if eval.HasMargin && eval.MinMargin < 0 {
		deficit = -eval.MinMargin
	}
	value := math.Hypot(heightErr, deficit)
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return o.spotDegenerate
	}
	return value
}
