package optimize

import (
	"math"

	"github.com/onohiroki/rayweaver/internal/chief"
	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/paraxial"
	"github.com/onohiroki/rayweaver/internal/raymath"
	"github.com/onohiroki/rayweaver/internal/types"
)

// imageHeightTargetTermSpec returns the explicit target, soft width and
// presence of image_height_target terms naming config field i.
func imageHeightTargetTermSpec(cfg *config, i int) (explicitTarget, softWidth float64, hasTerm bool) {
	if cfg == nil || i < 0 || i >= len(cfg.fields) {
		return 0, 0, false
	}
	scan := func(terms []meritTerm) {
		for j := range terms {
			t := &terms[j]
			if t.kind != MeritImageHeightTarget || t.fieldIndex != i {
				continue
			}
			hasTerm = true
			if t.target != 0 {
				explicitTarget = math.Abs(t.target)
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
	return explicitTarget, softWidth, hasTerm
}

// fieldResolvesParaxial reports whether config field i resolves its angle from
// the paraxial EFL on every evaluation. An image_height field with an
// image_height_target term is paraxial implicitly, so the target workflow does
// not need image_height_mode: paraxial; an image_height field with no target
// term keeps its declared mode (real by default).
func fieldResolvesParaxial(cfg *config, i int) bool {
	if cfg == nil || i < 0 || i >= len(cfg.fields) {
		return false
	}
	f := &cfg.fields[i]
	if f.ImageHeight == 0 {
		return false
	}
	if f.ImageHeightMode == types.ImageHeightModeParaxial {
		return true
	}
	_, _, hasTerm := imageHeightTargetTermSpec(cfg, i)
	return hasTerm
}

// effectiveImageHeightMode returns the resolution mode the run actually uses
// for field i: "paraxial" when implied by a target term or declared, else the
// declared mode.
func effectiveImageHeightMode(cfg *config, i int) string {
	if cfg == nil || i < 0 || i >= len(cfg.fields) {
		return ""
	}
	if fieldResolvesParaxial(cfg, i) {
		return types.ImageHeightModeParaxial
	}
	return cfg.fields[i].ImageHeightMode
}

// paraxialImageHeightForField returns the paraxial chief-ray image height at
// the image plane for field i at the current geometry/wavelength. For an angle
// field it uses the paraxial chief-ray height per unit object slope through the
// stop (which equals |EFL|·tan|angle| at the paraxial focus) and falls back to
// the EFL formula when no stop or slope is available. For a finite-conjugate
// object-height field it uses the paraxial magnification. angle is the
// field's resolved angle in degrees.
func (o *Optimizer) paraxialImageHeightForField(cfg *config, i int, surfaces []types.Surface, gc *glass.Catalog, angle, wavelength float64) (float64, bool) {
	if cfg == nil || i < 0 || i >= len(cfg.fields) || len(surfaces) == 0 {
		return 0, false
	}
	f := &cfg.fields[i]
	wl := wavelength
	if wl <= 0 {
		wl = cfg.referenceWavelength
	}
	if wl <= 0 {
		wl = types.DefaultWavelength
	}
	sys := types.System{Surfaces: surfaces, StopSurface: cfg.stopSurface}
	if f.Height != 0 {
		pr := paraxial.Compute(sys, wl, gc, f.Height, nil)
		h := math.Abs(pr.Magnification * f.Height)
		if h > 0 {
			return h, true
		}
		return 0, false
	}
	if cfg.stopSurface > 0 {
		if slope, ok := paraxial.ChiefImageHeightSlope(surfaces, cfg.stopSurface, wl, gc); ok && slope != 0 {
			return math.Abs(slope * math.Tan(raymath.DegToRad(angle))), true
		}
	}
	pr := paraxial.Compute(sys, wl, gc, 0, nil)
	efl := math.Abs(pr.FocalLength)
	if efl <= 0 {
		return 0, false
	}
	return efl * math.Abs(math.Tan(raymath.DegToRad(angle))), true
}

// ImageHeightTargetDiagnostics measures every config field carrying an image
// height (declared image_height or an image_height_target term) at x with the
// stop-centre chief ray and reports whether the target is satisfied by a
// passing ray. For an angle field whose target is omitted, the reported target
// is the field's paraxial image height at the current geometry.
func (o *Optimizer) ImageHeightTargetDiagnostics(x []float64) []types.ImageHeightTargetResult {
	if len(o.configs) == 0 {
		return nil
	}
	configSurfaces, tempGC, _, applyBuf := o.applyVariablesPooled(x)
	defer applyBuf.release()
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
			explicitTarget, softWidth, hasTerm := imageHeightTargetTermSpec(cfg, i)
			if !hasTerm && cfg.fields[i].ImageHeight == 0 {
				continue
			}
			angle := o.fieldSizingAngle(cfg, i, surfaces, gc, wl)
			target := explicitTarget
			if target == 0 && cfg.fields[i].ImageHeight != 0 {
				target = math.Abs(cfg.fields[i].ImageHeight)
			}
			if target == 0 && hasTerm {
				var ok bool
				target, ok = o.paraxialImageHeightForField(cfg, i, surfaces, gc, angle, wl)
				if !ok {
					target = 0
				}
			}
			if softWidth <= 0 {
				softWidth = dls.DefaultSoftAperture
			}
			dx, dy := fieldTargetDirection(cfg, i)
			eval, ok := o.evaluateFieldChiefTarget(cfg, surfaces, gc, angle, dx, dy, wl, softWidth, types.TraceOptions{})
			row := types.ImageHeightTargetResult{
				Config:     cfg.id,
				FieldIndex: i,
				FieldID:    cfg.fields[i].ID,
				Mode:       effectiveImageHeightMode(cfg, i),
				TargetMM:   target,
				AngleDeg:   angle,
			}
			if ok {
				row.ImageHeightMM = eval.ImageHeightMM
				row.Reached = eval.Reached
				row.MinMargin = eval.MinMargin
				row.Progress = eval.Progress
				row.Satisfied = eval.Reached && target > 0 && math.Abs(eval.ImageHeightMM-target) <= chief.ImageHeightTol(target)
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
// field through the stop centre with the supplied trace options. Callers pass
// the search options for the smooth height target and the physical options for
// the survival margin / diagnostics.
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
	angle := o.termFieldAngle(cfg, term, surfaces, gc)
	wl := term.wavelength
	if wl <= 0 {
		wl = effectiveReferenceWavelength(cfg.referenceWavelength)
	}
	target := math.Abs(term.target)
	if target == 0 && term.fieldIndex >= 0 && term.fieldIndex < len(cfg.fields) {
		if cfg.fields[term.fieldIndex].ImageHeight != 0 {
			target = math.Abs(cfg.fields[term.fieldIndex].ImageHeight)
		} else {
			var ok bool
			target, ok = o.paraxialImageHeightForField(cfg, term.fieldIndex, surfaces, gc, angle, wl)
			if !ok {
				target = 0
			}
		}
	}
	if target == 0 {
		return 0
	}
	width := term.softAperture
	if !(width > 0) {
		width = dls.DefaultSoftAperture
	}
	dx, dy := term.fieldDirX, term.fieldDirY
	if dx == 0 && dy == 0 {
		dx, dy = 0, 1
	}
	// Split the term's two roles: the height residual keeps the merit-search
	// relaxation so a crossed/edge ray still has a continuous target, while the
	// survival margin is measured physically so a reference-surface aperture
	// clip contributes its deficit and agrees with ImageHeightTargetDiagnostics.
	searchEval, ok := o.evaluateFieldChiefTarget(cfg, surfaces, gc, angle, dx, dy, wl, width, o.searchTraceOptionsFor(cfg, surfaces))
	if !ok {
		return o.spotDegenerate
	}
	physicalEval, ok := o.evaluateFieldChiefTarget(cfg, surfaces, gc, angle, dx, dy, wl, width, types.TraceOptions{})
	if !ok {
		return o.spotDegenerate
	}
	heightErr := searchEval.ImageHeightMM - target
	deficit := 0.0
	if physicalEval.HasMargin && physicalEval.MinMargin < 0 {
		deficit = -physicalEval.MinMargin
	}
	value := math.Hypot(heightErr, deficit)
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return o.spotDegenerate
	}
	return value
}
