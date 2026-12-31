package optimize

import (
	"fmt"
	"math"
	"strings"

	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/types"
)

// Public mode/share spellings of optimization.merit_auto_weighting.
const (
	MeritAutoWeightingOff      = "off"
	MeritAutoWeightingInitial  = "initial"
	MeritAutoWeightingAdaptive = "adaptive"

	MeritAutoWeightingShareWeight = "weight"
	MeritAutoWeightingShareEqual  = "equal"
)

const (
	defaultAutoSmoothing    = 0.5
	defaultAutoMinFactor    = 1e-6
	defaultAutoMaxFactor    = 1e6
	defaultAutoMinResidual  = 1e-12
	defaultAutoUpdatePeriod = 1
)

// autoWeightKey identifies one merit term for automatic weighting. source is
// "fixed" for configs[].merit, the mode name for configs[].merit_modes, or
// "glass" for the glass-phase merit; index is the position in that term list.
type autoWeightKey struct {
	config string
	source string
	index  int
}

type meritAutoWeightState struct {
	mode           string
	share          string
	smoothing      float64
	minFactor      float64
	maxFactor      float64
	minResidual    float64
	updateInterval int
	fixedKinds     map[string]bool
	factors        map[autoWeightKey]float64
	initialized    bool
}

type autoWeightMeasured struct {
	key        autoWeightKey
	config     string
	source     string
	index      int
	kind       string
	field      int
	wavelength float64
	baseWeight float64
	residualSq float64
	factor     float64
	fixed      bool
	skipReason string
	degenerate bool
}

// ValidateMeritAutoWeighting resolves and checks
// optimization.merit_auto_weighting. allowAdaptive is false for escape/pso:
// adaptive is an optimize-only mode because global runs compare merits across
// workers and stored states.
func ValidateMeritAutoWeighting(cfg *types.MeritAutoWeightingConfig, allowAdaptive bool) error {
	_, err := resolveMeritAutoWeightingConfig(cfg, allowAdaptive)
	return err
}

func resolveMeritAutoWeightingConfig(cfg *types.MeritAutoWeightingConfig, allowAdaptive bool) (meritAutoWeightState, error) {
	st := meritAutoWeightState{
		mode:           MeritAutoWeightingOff,
		share:          MeritAutoWeightingShareWeight,
		smoothing:      defaultAutoSmoothing,
		minFactor:      defaultAutoMinFactor,
		maxFactor:      defaultAutoMaxFactor,
		minResidual:    defaultAutoMinResidual,
		updateInterval: defaultAutoUpdatePeriod,
		fixedKinds:     make(map[string]bool),
		factors:        make(map[autoWeightKey]float64),
	}
	if cfg == nil {
		return st, nil
	}
	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	if mode == "" {
		mode = MeritAutoWeightingOff
	}
	switch mode {
	case MeritAutoWeightingOff, MeritAutoWeightingInitial, MeritAutoWeightingAdaptive:
	default:
		return st, fmt.Errorf("optimization.merit_auto_weighting.mode must be %q, %q or %q, got %q",
			MeritAutoWeightingOff, MeritAutoWeightingInitial, MeritAutoWeightingAdaptive, cfg.Mode)
	}
	if mode == MeritAutoWeightingAdaptive && !allowAdaptive {
		return st, fmt.Errorf("optimization.merit_auto_weighting.mode %q is only supported by optimize (use initial for global runs)", mode)
	}
	st.mode = mode

	share := strings.ToLower(strings.TrimSpace(cfg.Share))
	if share == "" {
		share = MeritAutoWeightingShareWeight
	}
	switch share {
	case MeritAutoWeightingShareWeight, MeritAutoWeightingShareEqual:
	default:
		return st, fmt.Errorf("optimization.merit_auto_weighting.share must be %q or %q, got %q",
			MeritAutoWeightingShareWeight, MeritAutoWeightingShareEqual, cfg.Share)
	}
	st.share = share

	if cfg.Smoothing != nil {
		v := *cfg.Smoothing
		if !finiteFloat(v) || v < 0 || v > 1 {
			return st, fmt.Errorf("optimization.merit_auto_weighting.smoothing must be in [0, 1], got %v", v)
		}
		st.smoothing = v
	}
	if cfg.MinFactor != 0 {
		if !finiteFloat(cfg.MinFactor) || cfg.MinFactor <= 0 {
			return st, fmt.Errorf("optimization.merit_auto_weighting.min_factor must be > 0, got %v", cfg.MinFactor)
		}
		st.minFactor = cfg.MinFactor
	}
	if cfg.MaxFactor != 0 {
		if !finiteFloat(cfg.MaxFactor) || cfg.MaxFactor <= 0 {
			return st, fmt.Errorf("optimization.merit_auto_weighting.max_factor must be > 0, got %v", cfg.MaxFactor)
		}
		st.maxFactor = cfg.MaxFactor
	}
	if st.maxFactor < st.minFactor {
		return st, fmt.Errorf("optimization.merit_auto_weighting.max_factor (%v) must be >= min_factor (%v)",
			st.maxFactor, st.minFactor)
	}
	if cfg.MinResidual != 0 {
		if !finiteFloat(cfg.MinResidual) || cfg.MinResidual < 0 {
			return st, fmt.Errorf("optimization.merit_auto_weighting.min_residual must be >= 0, got %v", cfg.MinResidual)
		}
		st.minResidual = cfg.MinResidual
	}
	if cfg.UpdateInterval != 0 {
		if cfg.UpdateInterval < 0 {
			return st, fmt.Errorf("optimization.merit_auto_weighting.update_interval must be >= 0, got %d", cfg.UpdateInterval)
		}
		st.updateInterval = cfg.UpdateInterval
	}
	for _, kind := range cfg.FixedKinds {
		kind = strings.ToLower(strings.TrimSpace(kind))
		if kind == "" {
			continue
		}
		st.fixedKinds[normalizeMeritKind(kind)] = true
	}
	return st, nil
}

func finiteFloat(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func normalizeMeritKind(kind string) string {
	if kind == "" {
		return dls.MeritSpotRMS
	}
	return kind
}

func clampAutoFactor(v, lo, hi float64) float64 {
	if math.IsNaN(v) {
		return 1
	}
	if math.IsInf(v, 1) || v > hi {
		return hi
	}
	if math.IsInf(v, -1) || v < lo {
		return lo
	}
	return v
}

// SetMeritAutoWeighting installs and initialises automatic per-term merit
// weighting. Initial factors are measured at the document's InitialState(), so
// every optimizer built for the same document (including all escape/PSO
// workers) shares identical factors. Invalid configuration returns an error
// and leaves the previous state unchanged.
func (o *Optimizer) SetMeritAutoWeighting(cfg *types.MeritAutoWeightingConfig) error {
	resolved, err := resolveMeritAutoWeightingConfig(cfg, true)
	if err != nil {
		return err
	}
	if resolved.mode == MeritAutoWeightingOff {
		wasActive := o.meritAuto != nil
		o.meritAuto = nil
		if wasActive && o.meritSchedule != nil {
			o.initialMerit = o.EvaluateMerit(o.InitialState())
		}
		return nil
	}
	o.meritAuto = &resolved
	o.initializeMeritAutoWeights()
	return nil
}

func (o *Optimizer) termIsAutoFixed(term *meritTerm) bool {
	if term.fixed {
		return true
	}
	if o.meritAuto != nil && o.meritAuto.fixedKinds[normalizeMeritKind(term.kind)] {
		return true
	}
	return false
}

// autoWeightFactor returns the frozen auto factor for a scheduled term. Fixed
// terms and terms with no stored factor use 1.
func (o *Optimizer) autoWeightFactor(cfgID, source string, index int, term *meritTerm) float64 {
	if o.meritAuto == nil || o.termIsAutoFixed(term) {
		return 1.0
	}
	if f, ok := o.meritAuto.factors[autoWeightKey{config: cfgID, source: source, index: index}]; ok && f > 0 && finiteFloat(f) {
		return f
	}
	return 1.0
}

func (o *Optimizer) evaluateMeritTermValue(cfg *config, term *meritTerm, surfaces []types.Surface, gc *glass.Catalog, cache *evalGridCache, p appliedPupil) float64 {
	if isGridKind(term.kind) {
		return o.evaluateGridKind(cfg, term, surfaces, gc, cache, p)
	}
	return o.evaluateKindTerm(cfg, term, surfaces, gc, cache, p)
}

// isDegenerateTermValue reports whether the evaluator returned its bounded
// degenerate penalty rather than a measurement. The penalty is not used to
// drive an auto-weight update.
func (o *Optimizer) isDegenerateTermValue(term *meritTerm, val float64) bool {
	switch {
	case term.kind == MeritOPDRMS:
		return val == o.opdDegenerate
	case isWavefrontKind(term.kind):
		return val == o.wavefrontDegenerate
	case isGridKind(term.kind):
		return val == o.spotDegenerate
	}
	return false
}

// measureAutoWeightTerms measures every active scheduled term at x. The
// returned rows are in deterministic config/source/term order.
func (o *Optimizer) measureAutoWeightTerms(x []float64, traceOpts types.TraceOptions, search bool) []autoWeightMeasured {
	configSurfaces, tempGC, pupils, applyBuf := o.applyVariablesPooled(x)
	defer applyBuf.release()
	gc := effectiveGC(o.gc, tempGC)
	var cache *evalGridCache
	if search {
		cache = newEvalGridCacheWithOptions(traceOpts)
	} else {
		cache = newEvalGridCache()
		cache.traceOptions = traceOpts
	}
	defer cache.release()
	var out []autoWeightMeasured
	for ci := range o.configs {
		cfg := &o.configs[ci]
		surfaces := configSurfaces[cfg.id]
		p := pupils[cfg.id]
		o.precomputeGrids(cfg, surfaces, gc, cache, p)
		for _, st := range o.scheduledTerms(cfg) {
			term := st.term
			val := o.evaluateMeritTermValue(cfg, term, surfaces, gc, cache, p)
			diff := (val - term.residualTarget()) / term.normDivisor()
			baseW := cfg.weight * st.scale * term.weight * term.fieldWeight * term.wavWeight
			key := autoWeightKey{config: cfg.id, source: st.source, index: st.index}
			fixed := o.termIsAutoFixed(term)
			factor := 1.0
			if !fixed {
				factor = o.autoWeightFactor(cfg.id, st.source, st.index, term)
			}
			skip := ""
			degenerate := false
			switch {
			case fixed:
				// fixed terms keep a_i = 1 and stay outside the pool.
			case !(baseW > 0) || !finiteFloat(baseW):
				skip = "zero_weight"
			case !finiteFloat(val) || !finiteFloat(diff):
				skip = "degenerate"
				degenerate = true
			case o.isDegenerateTermValue(term, val):
				skip = "degenerate"
				degenerate = true
			}
			// Report the field ID, matching the merit term's `field` field
			// (not its position in the config's fields list).
			field := term.fieldIndex
			if term.fieldIndex >= 0 && term.fieldIndex < len(cfg.fields) {
				field = cfg.fields[term.fieldIndex].ID
			}
			out = append(out, autoWeightMeasured{
				key:        key,
				config:     cfg.id,
				source:     st.source,
				index:      st.index,
				kind:       normalizeMeritKind(term.kind),
				field:      field,
				wavelength: term.wavelength,
				baseWeight: baseW,
				residualSq: diff * diff,
				factor:     factor,
				fixed:      fixed,
				skipReason: skip,
				degenerate: degenerate,
			})
		}
	}
	return out
}

// finalizeAutoWeightRows refreshes factors from the state and marks terms below
// the relative contribution floor.
func (o *Optimizer) finalizeAutoWeightRows(rows []autoWeightMeasured) []autoWeightMeasured {
	st := o.meritAuto
	if st == nil {
		return rows
	}
	for i := range rows {
		r := &rows[i]
		if r.fixed {
			r.factor = 1
			continue
		}
		if f, ok := st.factors[r.key]; ok && f > 0 && finiteFloat(f) {
			r.factor = f
		} else {
			r.factor = 1
		}
	}
	poolTotal := 0.0
	for i := range rows {
		r := &rows[i]
		if r.fixed || r.degenerate || r.skipReason != "" || !(r.baseWeight > 0) {
			continue
		}
		c := r.factor * r.baseWeight * r.residualSq
		if finiteFloat(c) && c >= 0 {
			poolTotal += c
		}
	}
	for i := range rows {
		r := &rows[i]
		if r.fixed || r.degenerate || r.skipReason != "" || !(r.baseWeight > 0) {
			continue
		}
		c := r.factor * r.baseWeight * r.residualSq
		if poolTotal > 0 && (!finiteFloat(c) || c < st.minResidual*poolTotal) {
			r.skipReason = "low_contribution"
		}
	}
	return rows
}

// snapshotAutoWeights measures the active terms at x under the frozen factors
// and adds the low-contribution skip marker for reporting.
func (o *Optimizer) snapshotAutoWeights(x []float64, traceOpts types.TraceOptions) []autoWeightMeasured {
	rows := o.measureAutoWeightTerms(x, traceOpts, false)
	return o.finalizeAutoWeightRows(rows)
}

func (o *Optimizer) initializeMeritAutoWeights() {
	st := o.meritAuto
	if st == nil {
		return
	}
	x0 := o.InitialState()
	rows := o.measureAutoWeightTerms(x0, o.traceOptions(), true)
	for i := range rows {
		rows[i].factor = 1
	}
	factors := make(map[autoWeightKey]float64)
	total := 0.0
	for i := range rows {
		r := &rows[i]
		if r.fixed || r.degenerate || r.skipReason != "" || !(r.baseWeight > 0) {
			continue
		}
		q := r.baseWeight * r.residualSq
		if finiteFloat(q) && q > 0 {
			total += q
		}
	}
	if total > 0 {
		var part []int
		for i := range rows {
			r := &rows[i]
			if r.fixed || r.degenerate || r.skipReason != "" || !(r.baseWeight > 0) {
				continue
			}
			q := r.baseWeight * r.residualSq
			if finiteFloat(q) && q > 0 && q >= st.minResidual*total {
				part = append(part, i)
			}
		}
		if len(part) > 0 {
			var poolTotal, sumW float64
			for _, i := range part {
				r := &rows[i]
				poolTotal += r.baseWeight * r.residualSq
				sumW += r.baseWeight
			}
			if poolTotal > 0 && sumW > 0 {
				for _, i := range part {
					r := &rows[i]
					q := r.baseWeight * r.residualSq
					if !(q > 0) || !finiteFloat(q) {
						continue
					}
					pi := 1.0 / float64(len(part))
					if st.share == MeritAutoWeightingShareWeight {
						pi = r.baseWeight / sumW
					}
					a := clampAutoFactor(pi*poolTotal/q, st.minFactor, st.maxFactor)
					if finiteFloat(a) && a > 0 {
						factors[r.key] = a
					}
				}
			}
		}
	}
	st.factors = factors
	st.initialized = true
	if o.meritSchedule != nil {
		o.initialMerit = o.EvaluateMerit(x0)
	}
	rows = o.finalizeAutoWeightRows(rows)
	o.logAutoWeights(0, rows)
}

// updateMeritAutoWeights applies one adaptive step at the top of a DLS
// iteration. Factors stay frozen for the rest of the iteration.
func (o *Optimizer) updateMeritAutoWeights(x []float64, iter int) {
	st := o.meritAuto
	if st == nil {
		return
	}
	if !st.initialized {
		o.initializeMeritAutoWeights()
	}
	if st.mode != MeritAutoWeightingAdaptive {
		return
	}
	interval := st.updateInterval
	if interval <= 0 {
		interval = 1
	}
	if iter < 0 {
		iter = 0
	}
	if iter%interval != 0 {
		return
	}
	rows := o.measureAutoWeightTerms(x, o.traceOptions(), true)
	poolTotal := 0.0
	for i := range rows {
		r := &rows[i]
		if r.fixed || r.degenerate || r.skipReason != "" || !(r.baseWeight > 0) {
			continue
		}
		c := r.factor * r.baseWeight * r.residualSq
		if finiteFloat(c) && c > 0 {
			poolTotal += c
		}
	}
	if !(poolTotal > 0) {
		return
	}
	var part []int
	for i := range rows {
		r := &rows[i]
		if r.fixed || r.degenerate || r.skipReason != "" || !(r.baseWeight > 0) {
			continue
		}
		c := r.factor * r.baseWeight * r.residualSq
		if !finiteFloat(c) || c <= 0 || c < st.minResidual*poolTotal {
			continue
		}
		part = append(part, i)
	}
	if len(part) == 0 {
		return
	}
	var poolContrib, sumW float64
	for _, i := range part {
		r := &rows[i]
		poolContrib += r.factor * r.baseWeight * r.residualSq
		sumW += r.baseWeight
	}
	if !(poolContrib > 0) || !(sumW > 0) {
		return
	}
	changed := false
	for _, i := range part {
		r := &rows[i]
		c := r.factor * r.baseWeight * r.residualSq
		if !finiteFloat(c) || c <= 0 {
			continue
		}
		pi := 1.0 / float64(len(part))
		if st.share == MeritAutoWeightingShareWeight {
			pi = r.baseWeight / sumW
		}
		ratio := pi * poolContrib / c
		if !finiteFloat(ratio) || ratio <= 0 {
			continue
		}
		old := r.factor
		next := old
		switch {
		case st.smoothing == 0:
			next = old
		case st.smoothing == 1:
			next = ratio
		default:
			next = old * math.Pow(ratio, st.smoothing)
		}
		next = clampAutoFactor(next, st.minFactor, st.maxFactor)
		if !finiteFloat(next) || next <= 0 {
			continue
		}
		if math.Abs(next-old) > 1e-15*math.Max(1, math.Abs(old)) {
			st.factors[r.key] = next
			changed = true
		}
	}
	if changed {
		rows = o.finalizeAutoWeightRows(rows)
		o.logAutoWeights(iter, rows)
	}
}

func (o *Optimizer) autoWeightResultFromRows(rows []autoWeightMeasured) *types.MeritAutoWeightingResult {
	st := o.meritAuto
	if st == nil {
		return nil
	}
	res := &types.MeritAutoWeightingResult{Mode: st.mode, Share: st.share}
	for _, r := range rows {
		factor := r.factor
		if r.fixed {
			factor = 1
		}
		eff := factor * r.baseWeight
		contrib := eff * r.residualSq
		if !finiteFloat(eff) {
			eff = 0
		}
		if !finiteFloat(contrib) {
			contrib = 0
		}
		reason := r.skipReason
		if r.fixed && reason == "" {
			reason = "fixed"
		}
		res.Terms = append(res.Terms, types.MeritAutoWeightTermResult{
			Config:          r.config,
			Source:          r.source,
			TermIndex:       r.index,
			Kind:            r.kind,
			Field:           r.field,
			Wavelength:      r.wavelength,
			BaseWeight:      r.baseWeight,
			AutoFactor:      factor,
			EffectiveWeight: eff,
			Contribution:    contrib,
			Fixed:           r.fixed,
			SkipReason:      reason,
		})
	}
	return res
}

// MeritAutoWeightingResult evaluates the active terms at x under the frozen
// automatic factors and returns the per-term report. Nil when disabled.
func (o *Optimizer) MeritAutoWeightingResult(x []float64) *types.MeritAutoWeightingResult {
	if o.meritAuto == nil {
		return nil
	}
	// Post-solve report: measure the delivered design physically, not with the
	// optimisation-only crossing relaxation.
	rows := o.snapshotAutoWeights(x, types.TraceOptions{})
	return o.autoWeightResultFromRows(rows)
}

func (o *Optimizer) logAutoWeights(iter int, rows []autoWeightMeasured) {
	if o.meritAuto == nil || o.logger == nil {
		return
	}
	l, ok := o.logger.(dls.AutoWeightLogger)
	if !ok {
		return
	}
	res := o.autoWeightResultFromRows(rows)
	if res == nil {
		return
	}
	l.LogAutoWeights(iter, res.Mode, res.Terms)
}
