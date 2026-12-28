package constraint

import (
	"github.com/onohiroki/rayweaver/internal/chief"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/types"
)

// ChiefRayOptions configures the stop-centre chief-ray constraint measures
// (chief_image_height / chief_ray_margin / chief_ray_progress).
type ChiefRayOptions struct {
	FieldDirX    float64
	FieldDirY    float64
	RefSurface   int
	SoftAperture float64
	Pupil        *types.ResolvedPupil
	TraceOptions types.TraceOptions
}

// EvaluateChiefWithOptions evaluates one of the stop-centre chief-ray
// measures. The chief ray is constructed through the stop centre and
// soft-traced, so a blocked ray still reports a continuous virtual image
// height, its soft progress and its worst signed margin.
func EvaluateChiefWithOptions(
	op types.ConstraintOperand,
	surfaces []types.Surface,
	fieldAngle float64,
	gc *glass.Catalog,
	stopSurface int,
	opts ChiefRayOptions,
) float64 {
	if !op.Active {
		return 0
	}
	switch op.Measure {
	case types.MeasureChiefImageHeight, types.MeasureChiefRayMargin, types.MeasureChiefRayProgress:
	default:
		return 0
	}
	if len(surfaces) == 0 {
		return 0
	}
	dx, dy := opts.FieldDirX, opts.FieldDirY
	if dx == 0 && dy == 0 {
		dx, dy = 0, 1
	}
	wl := op.Wavelength
	if wl <= 0 {
		wl = types.DefaultWavelength
	}
	refID := opts.RefSurface
	if refID <= 0 {
		refID = surfaces[len(surfaces)-1].ID
	}
	sys := types.System{Surfaces: surfaces, StopSurface: stopSurface, Pupil: opts.Pupil, TraceOptions: opts.TraceOptions}
	res, ok := chief.TraceStopCentreChiefRay(sys, gc, fieldAngle, dx, dy, wl, refID, opts.SoftAperture, opts.TraceOptions)
	if !ok {
		if op.Measure == types.MeasureChiefRayMargin {
			return -1e6
		}
		return 0
	}
	switch op.Measure {
	case types.MeasureChiefImageHeight:
		return res.ImageHeightMM
	case types.MeasureChiefRayMargin:
		if !res.HasMargin {
			return 1e6
		}
		return res.MinMargin
	case types.MeasureChiefRayProgress:
		return res.Progress
	}
	return 0
}
