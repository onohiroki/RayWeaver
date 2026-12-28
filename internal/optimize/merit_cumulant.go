package optimize

import (
	"math"

	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/types"
)

// cumulantMTFResidualCap bounds the dimensionless residual of the cumulant MTF
// kinds. The variance-ratio residual grows linearly with σ², so without a cap
// a completely dead grid (which has no variance) would have to return an
// arbitrarily large penalty just to stay worse than every live state. Capping
// the live residual at 1e4 corresponds to σ = 100·σ_req (far beyond any spot a
// solver should be exploring), and the degenerate penalty sits one unit above
// the cap so dropping all rays can never be preferred to a live aberrated state.
const (
	cumulantMTFResidualCap        = 1e4
	cumulantMTFDegenerateResidual = cumulantMTFResidualCap + 1
)

// cumulantMTFValue maps the cumulant log-loss L into the merit value whose
// generic residual (value − residualTarget) with residualTarget = 1 is the
// dimensionless hinge residual
//
//	max(0, L / (−ln target) − 1) = max(0, σ² / σ_req² − 1).
//
// Evaluating the residual in log-MTF space avoids the exponential gradient
// decay of the linear-MTF hinge: at large aberration the residual still grows
// with σ² instead of saturating at the target. Downstream of the target the
// value is clamped to 1 so an already good design is not pushed further.
//
// target <= 0 leaves the term inactive (matching the legacy geometric MTF
// hinge, where a zero target is never exceeded).
func cumulantMTFValue(loss, target float64) float64 {
	if target <= 0 {
		return 1
	}
	if target >= 1 {
		// target = 1 asks for zero variance: L_req = −ln(1) = 0, so the
		// dimensionless residual is L itself.
		if !(loss > 0) {
			return 1
		}
		if loss > cumulantMTFResidualCap {
			loss = cumulantMTFResidualCap
		}
		return 1 + loss
	}
	need := -math.Log(target)
	ratio := loss / need
	if ratio <= 1 {
		return 1
	}
	// Residual = ratio − 1; cap the residual, not the ratio, so the live
	// maximum is exactly cumulantMTFResidualCap.
	if ratio > 1+cumulantMTFResidualCap {
		ratio = 1 + cumulantMTFResidualCap
	}
	return ratio
}

// evaluateCumulantMTFTerm evaluates the smooth second-cumulant geometric-MTF
// surrogate for one term. The returned value is 1 + hinge residual (see
// cumulantMTFValue); residualTarget reports 1 for these kinds.
func (o *Optimizer) evaluateCumulantMTFTerm(cfg *config, term *meritTerm, surfaces []types.Surface, gc *glass.Catalog, cache *evalGridCache, p appliedPupil) float64 {
	if term.target <= 0 {
		return 1
	}
	degenerate := 1 + cumulantMTFDegenerateResidual
	if !(term.frequency > 0) || math.IsInf(term.frequency, 0) {
		return degenerate
	}
	points := o.gridForTerm(cache, gc, surfaces, cfg, term, p)
	sagLoss, tanLoss, ok := dls.ComputeCumulantMTF(points, term.frequency)
	if !ok {
		return degenerate
	}
	loss := sagLoss
	if term.kind == MeritCumulantMTFTan {
		loss = tanLoss
	}
	if math.IsNaN(loss) || math.IsInf(loss, 0) {
		return degenerate
	}
	return cumulantMTFValue(loss, term.target)
}
