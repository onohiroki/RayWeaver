package optimize

import (
	"math"

	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/types"
)

// evaluateSoftSpotRMSTerm evaluates soft_spot_rms for one (field, wavelength):
// the soft-continuation pupil grid yields each ray's smooth survival weight
// and cumulative progress, and dls.ComputeSoftSpotRMS combines the equal-weight
// spot RMS with the progress-loss penalty (value = r_s + progress_weight·(1−ρ̄)).
// The generic residual (value − target)² / scale² is applied by the caller,
// exactly like the hard spot kinds. An untraceable/empty grid returns the
// bounded spot degenerate penalty; a traced grid whose rays all fail still has
// a finite progress penalty, so "clip the pupil to shrink the spot" cannot win
// over a live design. When all rays pass, S=1 and ρ=1 so the value equals plain
// spot_rms and the surrogate shares its optimum.
func (o *Optimizer) evaluateSoftSpotRMSTerm(cfg *config, term *meritTerm, surfaces []types.Surface, gc *glass.Catalog, cache *evalGridCache, p appliedPupil) float64 {
	points := o.softGridForTerm(cache, gc, surfaces, cfg, term, p)
	if len(points) == 0 {
		return o.spotDegenerate
	}
	val := dls.ComputeSoftSpotRMS(points, term.progressWeight)
	if math.IsNaN(val) || math.IsInf(val, 0) || val >= 1e6 {
		return o.spotDegenerate
	}
	return val
}
