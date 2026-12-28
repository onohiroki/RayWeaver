// Pruning a cam surface set: choose the airspaces that must stay variables
// and fix the rest.
//
// The selection is not a heuristic on how far an airspace moved in the full
// solve. The minimum-norm step of Solve distributes the work in proportion to
// the inverse of each airspace's leverage, so a well-behaved variable often
// moves least. Prune therefore re-solves every candidate subset and scores the
// result: convergence first, then the hardware travel it leaves behind. The
// search is deterministic (a fixed enumeration order and quantised
// comparisons), so two runs on the same document choose the same cam.
package cam

import (
	"errors"
	"fmt"
	"math"
	"sort"

	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/types"
)

// PruneMode selects how many cam airspaces the search drops.
type PruneMode int

const (
	// PruneDropOne drops exactly one airspace (the default).
	PruneDropOne PruneMode = iota
	// PruneCount keeps Count airspaces.
	PruneCount
	// PruneMinCount finds the smallest set that still converges.
	PruneMinCount
)

// String returns the mode name used by the report.
func (m PruneMode) String() string {
	switch m {
	case PruneCount:
		return "count"
	case PruneMinCount:
		return "min-count"
	default:
		return "drop-one"
	}
}

// FixPolicy says where a dropped airspace's fixed thickness comes from.
type FixPolicy int

const (
	// FixReference freezes a dropped airspace at the reference (first solved)
	// position's solved thickness — the same config that defines the held image
	// plane Z.
	FixReference FixPolicy = iota
	// FixSearch samples the span the full solve gave the airspace and keeps the
	// value that scores best.
	FixSearch
	// FixKeep leaves every position's thickness untouched, so the airspace keeps
	// moving between positions. It is a diagnostic, not a fixed spacer.
	FixKeep
)

// PruneOptions configures a prune search. Solve describes the cam solve; its
// Surfaces field is the full cam surface set and Count/Keep/Freeze narrow the
// candidates.
type PruneOptions struct {
	Solve Options
	Mode  PruneMode
	// Count is the number of airspaces to keep when Mode is PruneCount.
	Count int
	// Keep lists airspaces that must stay variables, Freeze airspaces that must
	// be fixed. A surface cannot be in both lists.
	Keep   []int
	Freeze []int
	// MaxTravel is the largest stroke any kept airspace may need across the
	// solved positions (mm). 0 disables the limit.
	MaxTravel float64
	// Fix selects how a dropped airspace's thickness is fixed.
	Fix FixPolicy
	// FixSamples is the number of samples FixSearch evaluates per dropped
	// airspace (default 5).
	FixSamples int
}

// DroppedAirspace is one airspace the prune fixed: its input ID and the
// thickness written into every solved position. Uniform is false when the
// policy left the per-position values alone (FixKeep), so the airspace still
// moves between positions.
type DroppedAirspace struct {
	Surface int
	Fixed   float64
	Uniform bool
}

// PruneRank reports one position's effective conditioning: the numerical rank
// of the residual Jacobian and the airspaces in pivot order (most useful
// first, the trailing ones redundant).
type PruneRank struct {
	Config  string
	Rank    int
	Columns []int
}

// PruneCandidate is one evaluated subset: the airspaces kept, the ones fixed,
// and the solve that scored it.
type PruneCandidate struct {
	Keep        []int
	Drop        []int
	Fixed       []DroppedAirspace
	Result      Result
	Converged   bool
	HitFloor    bool
	MaxResidual float64
	TravelMax   float64
	TravelSum   float64
	// Motion is the total change from the input layout over the solved
	// positions. It breaks a travel tie, and it is the only tie-break with a
	// meaning for a single solved position (where every stroke is zero).
	Motion   float64
	Feasible bool
}

// PruneResult is a whole search. Applied is true only when a feasible subset
// was found; Chosen then carries the solve whose surfaces are written back.
type PruneResult struct {
	Applied        bool
	Mode           PruneMode
	SurfacesBefore []int
	Surfaces       []int
	Dropped        []DroppedAirspace
	Chosen         *PruneCandidate
	Candidates     []*PruneCandidate
	Reason         string
	Ranks          []PruneRank
}

// maxPruneCandidates bounds the exhaustive search. A cam set is typically four
// to six airspaces; the cap only stops a pathological declaration from
// running for minutes.
const maxPruneCandidates = 20000

// maxMinCountSurfaces bounds --min-count, which enumerates every subset size.
const maxMinCountSurfaces = 12

// Prune searches the subsets of opts.Solve.Surfaces that keep a zoom solvable
// and reports the one with the least travel. It returns an error only for a
// malformed request; "nothing could be dropped" is a result with Applied false
// and a Reason, not an error.
func Prune(configs []Config, gc *glass.Catalog, opts PruneOptions) (PruneResult, error) {
	if len(configs) == 0 {
		return PruneResult{}, errors.New("no config to solve")
	}
	if len(opts.Solve.Surfaces) == 0 {
		return PruneResult{}, errors.New("no cam surfaces declared")
	}
	if opts.Solve.MaxIterations <= 0 {
		opts.Solve.MaxIterations = defaultMaxIterations
	}
	if opts.Solve.Tolerance <= 0 {
		opts.Solve.Tolerance = defaultTolerance
	}
	if opts.Solve.MinAirspace < 0 {
		opts.Solve.MinAirspace = 0
	}
	if opts.FixSamples <= 0 {
		opts.FixSamples = 5
	}
	if opts.FixSamples < 2 {
		opts.FixSamples = 2
	}

	surfaces := append([]int{}, opts.Solve.Surfaces...)
	index := make(map[int]bool, len(surfaces))
	for _, id := range surfaces {
		if index[id] {
			return PruneResult{}, fmt.Errorf("cam surface %d is declared twice", id)
		}
		index[id] = true
	}

	keepForced := make(map[int]bool, len(opts.Keep))
	for _, id := range opts.Keep {
		if !index[id] {
			return PruneResult{}, fmt.Errorf("keep surface %d is not a cam surface", id)
		}
		keepForced[id] = true
	}
	freezeForced := make(map[int]bool, len(opts.Freeze))
	for _, id := range opts.Freeze {
		if !index[id] {
			return PruneResult{}, fmt.Errorf("freeze surface %d is not a cam surface", id)
		}
		if keepForced[id] {
			return PruneResult{}, fmt.Errorf("surface %d is both kept and frozen", id)
		}
		freezeForced[id] = true
	}

	full, err := Solve(configs, gc, opts.Solve)
	if err != nil {
		return PruneResult{}, err
	}

	// The full solve supplies the fixed-value candidates: the reference
	// position's value and the span every position asked of the airspace.
	ref := full.Configs[0]
	refFixed := make(map[int]float64, len(surfaces))
	lo := make(map[int]float64, len(surfaces))
	hi := make(map[int]float64, len(surfaces))
	for _, a := range ref.Airspaces {
		refFixed[a.Surface] = a.To
		lo[a.Surface] = a.To
		hi[a.Surface] = a.To
	}
	for _, cr := range full.Configs {
		for _, a := range cr.Airspaces {
			if a.To < lo[a.Surface] {
				lo[a.Surface] = a.To
			}
			if a.To > hi[a.Surface] {
				hi[a.Surface] = a.To
			}
		}
	}

	pr := &pruner{
		configs:  configs,
		gc:       gc,
		opts:     opts,
		surfaces: surfaces,
		refFixed: refFixed,
		lo:       lo,
		hi:       hi,
	}

	var optional []int
	for _, id := range surfaces {
		if !keepForced[id] && !freezeForced[id] {
			optional = append(optional, id)
		}
	}

	res := PruneResult{
		Mode:           opts.Mode,
		SurfacesBefore: append([]int{}, surfaces...),
		Ranks:          pr.rankAnalysis(),
	}

	keepOf := func(extra []int) []int {
		want := make(map[int]bool, len(keepForced)+len(extra))
		for id := range keepForced {
			want[id] = true
		}
		for _, id := range extra {
			want[id] = true
		}
		keep := make([]int, 0, len(want))
		for _, id := range surfaces {
			if want[id] {
				keep = append(keep, id)
			}
		}
		return keep
	}

	evaluate := func(extra []int) (*PruneCandidate, error) {
		c, err := pr.candidate(keepOf(extra))
		if err != nil {
			return nil, err
		}
		res.Candidates = append(res.Candidates, c)
		return c, nil
	}

	n := len(surfaces)
	var best *PruneCandidate

	switch opts.Mode {
	case PruneCount:
		if opts.Count <= 0 {
			return PruneResult{}, fmt.Errorf("count must be positive (got %d)", opts.Count)
		}
		if opts.Count >= n {
			return PruneResult{}, fmt.Errorf("count %d must be smaller than the cam surface set (%d)", opts.Count, n)
		}
		if opts.Count < len(keepForced) {
			return PruneResult{}, fmt.Errorf("count %d keeps fewer surfaces than the keep list (%d)", opts.Count, len(keepForced))
		}
		if n-opts.Count < len(freezeForced) {
			return PruneResult{}, fmt.Errorf("count %d leaves no room for the %d frozen surfaces", opts.Count, len(freezeForced))
		}
		r := opts.Count - len(keepForced)
		if err := checkCombinations(len(optional), r); err != nil {
			return PruneResult{}, err
		}
		err := forEachCombination(optional, r, func(extra []int) (bool, error) {
			c, err := evaluate(extra)
			if err != nil {
				return false, err
			}
			if betterCandidate(c, best) {
				best = c
			}
			return true, nil
		})
		if err != nil {
			return PruneResult{}, err
		}

	case PruneMinCount:
		if n > maxMinCountSurfaces {
			return PruneResult{}, fmt.Errorf(
				"--min-count is exhaustive and limited to %d cam surfaces (this document declares %d); use --count or --drop-one",
				maxMinCountSurfaces, n)
		}
		for k := 1; k < n; k++ {
			if k < len(keepForced) || n-k < len(freezeForced) {
				continue
			}
			r := k - len(keepForced)
			if r < 0 || r > len(optional) {
				continue
			}
			if err := checkCombinations(len(optional), r); err != nil {
				return PruneResult{}, err
			}
			var bestAtK *PruneCandidate
			err := forEachCombination(optional, r, func(extra []int) (bool, error) {
				c, err := evaluate(extra)
				if err != nil {
					return false, err
				}
				if betterCandidate(c, bestAtK) {
					bestAtK = c
				}
				return true, nil
			})
			if err != nil {
				return PruneResult{}, err
			}
			if bestAtK != nil && bestAtK.Feasible {
				best = bestAtK
				break
			}
			// No feasible set of k airspaces: remember the closest miss for the
			// report and try one fewer variable.
			if betterCandidate(bestAtK, best) {
				best = bestAtK
			}
		}

	default: // PruneDropOne
		if len(freezeForced) > 1 {
			return PruneResult{}, fmt.Errorf(
				"--drop-one drops one airspace but %d are frozen; use --count", len(freezeForced))
		}
		k := n - 1
		if k < len(keepForced) || k < 1 {
			return PruneResult{}, fmt.Errorf("nothing can be dropped: the keep list covers every cam surface")
		}
		r := k - len(keepForced)
		if err := checkCombinations(len(optional), r); err != nil {
			return PruneResult{}, err
		}
		err := forEachCombination(optional, r, func(extra []int) (bool, error) {
			c, err := evaluate(extra)
			if err != nil {
				return false, err
			}
			if betterCandidate(c, best) {
				best = c
			}
			return true, nil
		})
		if err != nil {
			return PruneResult{}, err
		}
	}

	sort.SliceStable(res.Candidates, func(i, j int) bool {
		return betterCandidate(res.Candidates[i], res.Candidates[j])
	})

	res.Chosen = best
	if best != nil && best.Feasible {
		res.Applied = true
		res.Surfaces = append([]int{}, best.Keep...)
		res.Dropped = append([]DroppedAirspace{}, best.Fixed...)
	} else {
		res.Surfaces = append([]int{}, surfaces...)
		res.Reason = pruneReason(best, opts.MaxTravel, opts.Mode)
	}
	return res, nil
}

// pruneReason explains an unapplied search with the closest candidate.
func pruneReason(best *PruneCandidate, maxTravel float64, mode PruneMode) string {
	if best == nil {
		return "no candidate subset satisfies the keep/freeze constraints"
	}
	switch {
	case !best.Converged:
		if mode == PruneMinCount {
			return fmt.Sprintf("cannot be reduced: no smaller set converges (best: keep %v, max residual %.3g mm)",
				best.Keep, best.MaxResidual)
		}
		return fmt.Sprintf("no candidate converges (best: keep %v, max residual %.3g mm)",
			best.Keep, best.MaxResidual)
	case best.HitFloor:
		return fmt.Sprintf("every candidate hits the thickness floor (best: keep %v)", best.Keep)
	case maxTravel > 0:
		return fmt.Sprintf("every candidate exceeds the travel limit %.3g mm (best: keep %v, %.3g mm)",
			maxTravel, best.Keep, best.TravelMax)
	default:
		return fmt.Sprintf("no candidate subset was feasible (best: keep %v)", best.Keep)
	}
}

// pruner holds the fixed data of one search.
type pruner struct {
	configs  []Config
	gc       *glass.Catalog
	opts     PruneOptions
	surfaces []int
	refFixed map[int]float64
	lo       map[int]float64
	hi       map[int]float64
}

// candidate evaluates one kept set, resolving the fixed values of the dropped
// airspaces according to the policy.
func (p *pruner) candidate(keep []int) (*PruneCandidate, error) {
	drop := p.dropped(keep)
	switch p.opts.Fix {
	case FixKeep:
		return p.solveWith(keep, drop, nil)
	case FixSearch:
		base := p.referenceFixed(drop)
		best, err := p.solveWith(keep, drop, base)
		if err != nil || len(drop) == 0 {
			return best, err
		}
		fixed := copyFixed(base)
		for pass := 0; pass < 2; pass++ {
			changed := false
			for _, id := range drop {
				span := p.hi[id] - p.lo[id]
				if span <= 0 {
					continue
				}
				samples := p.opts.FixSamples
				for s := 0; s < samples; s++ {
					v := p.lo[id] + span*float64(s)/float64(samples-1)
					trial := copyFixed(fixed)
					trial[id] = v
					c, err := p.solveWith(keep, drop, trial)
					if err != nil {
						return nil, err
					}
					if betterCandidate(c, best) {
						best = c
						fixed = trial
						changed = true
					}
				}
			}
			if !changed {
				break
			}
		}
		return best, nil
	default: // FixReference
		return p.solveWith(keep, drop, p.referenceFixed(drop))
	}
}

// dropped returns the surfaces not in keep, in surface order.
func (p *pruner) dropped(keep []int) []int {
	kept := make(map[int]bool, len(keep))
	for _, id := range keep {
		kept[id] = true
	}
	var drop []int
	for _, id := range p.surfaces {
		if !kept[id] {
			drop = append(drop, id)
		}
	}
	return drop
}

// referenceFixed returns the reference position's solved thickness for each
// dropped surface.
func (p *pruner) referenceFixed(drop []int) map[int]float64 {
	fixed := make(map[int]float64, len(drop))
	for _, id := range drop {
		fixed[id] = p.refFixed[id]
	}
	return fixed
}

// solveWith fixes the dropped thicknesses (uniformly, unless fixed is nil) and
// solves the kept set.
func (p *pruner) solveWith(keep, drop []int, fixed map[int]float64) (*PruneCandidate, error) {
	cfgs := make([]Config, len(p.configs))
	for i, c := range p.configs {
		cfgs[i] = c
		if len(fixed) == 0 {
			continue
		}
		surfaces := append([]types.Surface{}, c.Surfaces...)
		for _, id := range drop {
			v, ok := fixed[id]
			if !ok {
				continue
			}
			found := false
			for j := range surfaces {
				if surfaces[j].ID == id {
					surfaces[j].Thickness = v
					found = true
					break
				}
			}
			if !found {
				return nil, fmt.Errorf("config %q: cam surface %d is not in the config", c.ID, id)
			}
		}
		cfgs[i].Surfaces = surfaces
	}

	solveOpts := p.opts.Solve
	solveOpts.Surfaces = keep
	solved, err := Solve(cfgs, p.gc, solveOpts)
	if err != nil {
		return nil, err
	}

	cand := &PruneCandidate{
		Keep:   append([]int{}, keep...),
		Drop:   append([]int{}, drop...),
		Result: solved,
	}
	for _, id := range drop {
		v, ok := fixed[id]
		cand.Fixed = append(cand.Fixed, DroppedAirspace{Surface: id, Fixed: v, Uniform: ok})
	}

	cand.Converged = true
	for _, cr := range solved.Configs {
		if !cr.Converged {
			cand.Converged = false
		}
		if cr.HitFloor {
			cand.HitFloor = true
		}
		for _, r := range []float64{cr.ResidualEFL, cr.ResidualFocus, cr.ResidualImagePlane} {
			if a := math.Abs(r); a > cand.MaxResidual {
				cand.MaxResidual = a
			}
		}
	}

	values := make(map[int][]float64, len(keep))
	for _, cr := range solved.Configs {
		for _, a := range cr.Airspaces {
			values[a.Surface] = append(values[a.Surface], a.To)
		}
	}
	for _, id := range keep {
		vs := values[id]
		if len(vs) < 2 {
			continue
		}
		mn, mx := vs[0], vs[0]
		for _, v := range vs[1:] {
			if v < mn {
				mn = v
			}
			if v > mx {
				mx = v
			}
		}
		span := mx - mn
		if span > cand.TravelMax {
			cand.TravelMax = span
		}
		cand.TravelSum += span
	}

	for _, cr := range solved.Configs {
		for _, a := range cr.Airspaces {
			cand.Motion += math.Abs(a.Delta)
		}
	}

	cand.Feasible = cand.Converged && !cand.HitFloor &&
		(p.opts.MaxTravel <= 0 || cand.TravelMax <= p.opts.MaxTravel)
	return cand, nil
}

// Score quantisation. Redundant airspaces give mathematically equal travel
// that differs in the last bits, and a sub-nanometre difference is not a design
// difference; quantising lets the enumeration order (the earlier surface list)
// break the tie deterministically. The stroke step is a micron: a cam slot
// difference below that is not a design difference either.
const (
	pruneResidualStep = 1e-9
	pruneStrokeStep   = 1e-6
)

// betterCandidate is the score order: feasible first, then the residual, then
// the travel the remaining airspaces must carry. A tie keeps the earlier
// candidate (the enumeration order), which is what makes the choice
// deterministic.
func betterCandidate(a, b *PruneCandidate) bool {
	if b == nil {
		return a != nil
	}
	if a == nil {
		return false
	}
	if a.Feasible != b.Feasible {
		return a.Feasible
	}
	if ra, rb := residualScore(a), residualScore(b); ra != rb {
		return ra < rb
	}
	if score(a.TravelMax, pruneStrokeStep) != score(b.TravelMax, pruneStrokeStep) {
		return score(a.TravelMax, pruneStrokeStep) < score(b.TravelMax, pruneStrokeStep)
	}
	if score(a.TravelSum, pruneStrokeStep) != score(b.TravelSum, pruneStrokeStep) {
		return score(a.TravelSum, pruneStrokeStep) < score(b.TravelSum, pruneStrokeStep)
	}
	return score(a.Motion, pruneStrokeStep) < score(b.Motion, pruneStrokeStep)
}

// residualScore is the residual term of the comparison: zero for a converged
// candidate (its residual is below the tolerance and not a design difference),
// the quantised maximum residual otherwise.
func residualScore(c *PruneCandidate) float64 {
	if c.Converged {
		return 0
	}
	return score(c.MaxResidual, pruneResidualStep)
}

// score quantises a millimetre score at step for comparison.
func score(v, step float64) float64 {
	return math.Round(v/step) * step
}

func copyFixed(m map[int]float64) map[int]float64 {
	out := make(map[int]float64, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// checkCombinations refuses an enumeration that would evaluate too many
// subsets.
func checkCombinations(n, r int) error {
	if r < 0 || r > n {
		return nil
	}
	if binomial(n, r) > maxPruneCandidates {
		return fmt.Errorf("the search would evaluate %.0f subsets; narrow it with --keep/--freeze or use --drop-one", binomial(n, r))
	}
	return nil
}

// binomial is the number of r-subsets of n, in floating point (the value is
// only used for a magnitude check).
func binomial(n, r int) float64 {
	if r < 0 || r > n {
		return 0
	}
	if r > n-r {
		r = n - r
	}
	res := 1.0
	for i := 1; i <= r; i++ {
		res = res * float64(n-r+i) / float64(i)
	}
	return res
}

// forEachCombination visits every r-subset of ids in lexicographic index order.
// Returning false from fn stops the walk. The empty set is visited once when
// r is zero.
func forEachCombination(ids []int, r int, fn func([]int) (bool, error)) error {
	if r < 0 || r > len(ids) {
		return nil
	}
	if r == 0 {
		_, err := fn(nil)
		return err
	}
	idx := make([]int, r)
	for i := range idx {
		idx[i] = i
	}
	for {
		chosen := make([]int, r)
		for i, k := range idx {
			chosen[i] = ids[k]
		}
		keepGoing, err := fn(chosen)
		if err != nil {
			return err
		}
		if !keepGoing {
			return nil
		}
		// Advance to the next combination.
		i := r - 1
		for i >= 0 && idx[i] == len(ids)-r+i {
			i--
		}
		if i < 0 {
			return nil
		}
		idx[i]++
		for j := i + 1; j < r; j++ {
			idx[j] = idx[j-1] + 1
		}
	}
}

// rankAnalysis reports each position's effective rank and pivot order at the
// full solution. It is diagnostic only: the selection itself uses re-solves.
func (p *pruner) rankAnalysis() []PruneRank {
	out := make([]PruneRank, 0, len(p.configs))
	for _, c := range p.configs {
		s := &solver{cfg: c, opts: p.opts.Solve, gc: p.gc}
		if err := s.prepare(); err != nil {
			continue
		}
		t := append([]float64{}, s.t0...)
		r, _ := s.evaluate(t)
		J := s.jacobian(t, r)
		order, rank := pivotedRank(J)
		columns := make([]int, 0, len(order))
		for _, k := range order {
			columns = append(columns, s.cfg.Surfaces[s.idx[k]].ID)
		}
		out = append(out, PruneRank{Config: c.ID, Rank: rank, Columns: columns})
	}
	return out
}

// pivotedRank runs modified Gram-Schmidt with column pivoting on J and returns
// the pivot order (every column, the redundant ones last) and the numerical
// rank.
func pivotedRank(J [][]float64) ([]int, int) {
	n := 0
	if len(J) > 0 {
		n = len(J[0])
	}
	if n == 0 {
		return nil, 0
	}
	cols := make([][]float64, n)
	norms := make([]float64, n)
	maxNorm := 0.0
	for j := 0; j < n; j++ {
		cols[j] = make([]float64, len(J))
		for i := range J {
			cols[j][i] = J[i][j]
		}
		norms[j] = vectorNorm(cols[j])
		if norms[j] > maxNorm {
			maxNorm = norms[j]
		}
	}
	used := make([]bool, n)
	order := make([]int, 0, n)
	rank := 0
	tol := 1e-9 * math.Max(maxNorm, 1)
	for rank < n {
		pivot := -1
		for j := 0; j < n; j++ {
			if used[j] {
				continue
			}
			if pivot < 0 || norms[j] > norms[pivot] {
				pivot = j
			}
		}
		if pivot < 0 || norms[pivot] <= tol {
			break
		}
		used[pivot] = true
		order = append(order, pivot)
		rank++
		nb := vectorNorm(cols[pivot])
		if nb == 0 {
			break
		}
		for j := 0; j < n; j++ {
			if used[j] {
				continue
			}
			// Two passes: the second re-orthogonalises, which keeps
			// near-collinear columns from hiding behind round-off.
			for pass := 0; pass < 2; pass++ {
				d := vectorDot(cols[j], cols[pivot]) / (nb * nb)
				if d == 0 {
					break
				}
				for i := range cols[j] {
					cols[j][i] -= d * cols[pivot][i]
				}
			}
			norms[j] = vectorNorm(cols[j])
		}
	}
	for j := 0; j < n; j++ {
		if !used[j] {
			order = append(order, j)
		}
	}
	return order, rank
}

func vectorNorm(v []float64) float64 {
	sum := 0.0
	for _, x := range v {
		sum += x * x
	}
	return math.Sqrt(sum)
}

func vectorDot(a, b []float64) float64 {
	sum := 0.0
	for i := range a {
		sum += a[i] * b[i]
	}
	return sum
}
