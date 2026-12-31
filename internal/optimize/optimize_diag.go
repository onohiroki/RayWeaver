package optimize

import (
	"math"
	"strings"

	"github.com/onohiroki/rayweaver/internal/constraint"
	"github.com/onohiroki/rayweaver/internal/diag"
	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/types"
)

// Normalized diagnostic levels.
const (
	DiagnosticsOff     = "off"
	DiagnosticsSummary = "summary"
	DiagnosticsFull    = "full"
)

// normalizeDiagnosticsLevel validates and lower-cases a --diagnostics value.
// An empty string is treated as off.
func normalizeDiagnosticsLevel(level string) string {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "", "off", "false", "0":
		return DiagnosticsOff
	case "summary":
		return DiagnosticsSummary
	case "full":
		return DiagnosticsFull
	default:
		return DiagnosticsOff
	}
}

// SetDiagnosticsLevel enables cycle-level diagnostic collection ("summary" or
// "full"). It does not, by itself, make the DLS solver collect per-iteration
// diagnostics; call EnableIterationDiagnostics for that (the optimize command
// does; escape/pso keep their DLS sub-solves fast and report per outer cycle).
func (o *Optimizer) SetDiagnosticsLevel(level string) {
	o.diagLevel = normalizeDiagnosticsLevel(level)
}

// EnableIterationDiagnostics requests per-iteration base-evaluation details
// from the DLS solver (Options.Diagnostics).
func (o *Optimizer) EnableIterationDiagnostics(on bool) {
	o.diagIter = on
}

func (o *Optimizer) diagEnabled() bool {
	return o.diagLevel == DiagnosticsSummary || o.diagLevel == DiagnosticsFull
}

func (o *Optimizer) diagFull() bool { return o.diagLevel == DiagnosticsFull }

func diagSafe(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

// EvaluateDetailed implements dls.DetailedEvaluator: the residual vector is
// bit-identical to ComputeResiduals and the returned diag.Evaluation is built
// from the same evaluation cache (terms, penalties, merit-grid survival,
// prescribed-pupil survival and configured in-run solve state).
func (o *Optimizer) EvaluateDetailed(x []float64) ([]float64, diag.Evaluation) {
	return o.evaluateResidualsDetailed(x, false)
}

// BuildCycleDiagnostics returns the point snapshot for an escape/pso cycle
// report: residuals are computed (and discarded) together with terms,
// penalties, fields and constraints in one applyVariables pass. Used only for
// triggered cycle_detail snapshots.
func (o *Optimizer) BuildCycleDiagnostics(x []float64) diag.Evaluation {
	// Reading a point must not perturb the run's bookkeeping: applyVariables
	// runs the back-focus hard solve (which updates its stats/warnings), so
	// restore those counters after the diagnostic evaluation.
	bfSnap := o.backFocusStats.snapshot()
	_, ev := o.evaluateResidualsDetailed(x, true)
	o.backFocusStats.restore(bfSnap)
	return ev
}

// evaluateResidualsDetailed is the shared implementation of ComputeResiduals
// and EvaluateDetailed. When includeConstraints is set it also evaluates the
// named constraint table in the same applyVariables pass.
func (o *Optimizer) evaluateResidualsDetailed(x []float64, includeConstraints bool) ([]float64, diag.Evaluation) {
	collect := o.diagEnabled() || includeConstraints
	configSurfaces, tempGC, pupils, applyBuf := o.applyVariablesPooled(x)
	defer applyBuf.release()
	gc := effectiveGC(o.gc, tempGC)

	var allR []float64
	var ev diag.Evaluation
	cache := newEvalGridCacheWithOptions(o.traceOptions())
	defer cache.release()
	opticalTotal := 0.0
	gapTotal := 0.0
	for ci := range o.configs {
		cfg := &o.configs[ci]
		surfaces := configSurfaces[cfg.id]
		p := pupils[cfg.id]

		o.precomputeGrids(cfg, surfaces, gc, cache, p)

		for _, st := range o.scheduledTerms(cfg) {
			term := st.term
			w := math.Sqrt(cfg.weight*st.autoScale*st.scale*term.weight*term.fieldWeight*term.wavWeight) / term.normDivisor()
			var val float64
			if isGridKind(term.kind) {
				val = o.evaluateGridKind(cfg, term, surfaces, gc, cache, p)
			} else {
				val = o.evaluateKindTerm(cfg, term, surfaces, gc, cache, p)
			}
			target := term.residualTarget()
			r := w * (val - target)
			allR = append(allR, r)
			if collect {
				kind := term.kind
				if kind == "" {
					kind = dls.MeritSpotRMS
				}
				fieldID := term.fieldIndex
				if term.fieldIndex >= 0 && term.fieldIndex < len(cfg.fields) {
					fieldID = cfg.fields[term.fieldIndex].ID
				}
				contrib := r * r
				if math.IsNaN(contrib) || math.IsInf(contrib, 0) {
					contrib = 0
				}
				opticalTotal += contrib
				effW := cfg.weight * st.autoScale * st.scale * term.weight * term.fieldWeight * term.wavWeight
				ev.Terms = append(ev.Terms, diag.Term{
					Config:          cfg.id,
					Source:          st.source,
					Mode:            st.mode,
					Kind:            kind,
					Field:           fieldID,
					Wavelength:      term.wavelength,
					Value:           diagSafe(val),
					Target:          diagSafe(target),
					Weight:          term.weight,
					AutoFactor:      st.autoScale,
					EffectiveWeight: diagSafe(effW),
					Residual:        diagSafe(r),
					Contribution:    contrib,
				})
			}
		}
		if gapR := o.configSurfaceGapResiduals(cfg, surfaces, gc, p.dia); len(gapR) > 0 {
			cw := math.Sqrt(cfg.weight)
			for _, r := range gapR {
				gr := cw * r
				allR = append(allR, gr)
				if collect {
					gapTotal += gr * gr
				}
			}
		}
	}

	if o.hull != nil && !o.skipHull {
		// sqrt of the phase factor so that residual² equals the scaled merit
		// contribution added by EvaluateMerit/MeritBreakdown.
		hf := math.Sqrt(o.hullPhaseFactor())
		pen := 0.0
		for _, pair := range o.hullPairs {
			r := hf * o.hull.Residual(x[pair.ndIndex], x[pair.vdIndex], o.hullMargin, o.hullWeight)
			allR = append(allR, r)
			pen += r * r
		}
		if collect {
			ev.Penalties.GlassHull = diagSafe(pen)
		}
	}
	if o.catalogField != nil && o.catalogField.CatalogFieldCount() > 0 && !o.skipAttraction && o.attractionWeight > 0 {
		pen := 0.0
		for i, pair := range o.hullPairs {
			w := o.attractionWeight
			if i < len(o.attractionScales) {
				w *= o.attractionScales[i]
			}
			r := glass.Residual(o.catalogField, x[pair.ndIndex], x[pair.vdIndex], o.attractionSigmaND, o.attractionSigmaVD, 0, w, o.attractionKernel)
			allR = append(allR, r)
			pen += r * r
		}
		if collect {
			ev.Penalties.GlassAttraction = diagSafe(pen)
		}
	}

	if !collect {
		return allR, ev
	}

	if opticalTotal > 0 {
		for i := range ev.Terms {
			ev.Terms[i].Share = ev.Terms[i].Contribution / opticalTotal
		}
	}
	ev.Penalties.SurfaceGap = diagSafe(gapTotal)
	ev.Fields = o.collectFieldDiagnostics(configSurfaces, gc, pupils, cache)
	ev.Schedule = o.collectScheduleDiagnostics()
	ev.Solves = o.collectSolveDiagnostics()
	if includeConstraints {
		ev.Constraints = o.constraintDiagnostics(configSurfaces, gc, pupils)
	}
	return allR, ev
}

// collectFieldDiagnostics collects per-field merit-grid and prescribed-pupil
// survival. Merit-grid counts come from the grids the base evaluation already
// traced (no extra cost). At summary/full level a missing prescribed grid is
// traced once per config field, using the already-applied surfaces and pupils
// so no second applyVariables (and no back-focus bookkeeping) is run.
func (o *Optimizer) collectFieldDiagnostics(configSurfaces map[string][]types.Surface, gc *glass.Catalog, pupils map[string]appliedPupil, cache *evalGridCache) []diag.Field {
	var out []diag.Field
	index := make(map[string]map[int]int) // config -> fieldIndex -> index in out

	for ci := range o.configs {
		cfg := &o.configs[ci]
		surfaces := configSurfaces[cfg.id]
		perConfig := make(map[int]int, len(cfg.fields))
		wl := cfg.referenceWavelength
		if wl <= 0 {
			wl = types.DefaultWavelength
		}
		for fi := range cfg.fields {
			angle := 0.0
			if len(surfaces) > 0 {
				angle = o.fieldSizingAngle(cfg, fi, surfaces, gc, wl)
			}
			perConfig[fi] = len(out)
			out = append(out, diag.Field{
				Config:   cfg.id,
				Field:    cfg.fields[fi].ID,
				AngleDeg: diagSafe(angle),
			})
		}
		index[cfg.id] = perConfig
	}

	// Extract counts from the cached grids (no extra trace).
	for key, pts := range cache.spots {
		byField := index[key.configID]
		if byField == nil {
			continue
		}
		pos, ok := byField[key.fieldIndex]
		if !ok {
			continue
		}
		if key.soft {
			continue
		}
		valid := 0
		for _, q := range pts {
			if q.OK {
				valid++
			}
		}
		total := len(pts)
		ratio := 0.0
		if total > 0 {
			ratio = float64(valid) / float64(total)
		}
		gs := diag.GridSurvival{
			Wavelength: key.wavelength,
			Valid:      valid,
			Total:      total,
			Ratio:      diagSafe(ratio),
		}
		if key.prescribed {
			gs.Kind = "prescribed"
			if out[pos].Prescribed == nil || gs.Ratio < out[pos].Prescribed.Ratio {
				cp := gs
				out[pos].Prescribed = &cp
			}
			continue
		}
		gs.Kind = "optical"
		out[pos].MeritGrid = append(out[pos].MeritGrid, gs)
	}

	// Trace prescribed-pupil survival when it was not already traced by a
	// guard/constraint term and diagnostics are enabled.
	if !o.diagEnabled() {
		return out
	}
	for ci := range o.configs {
		cfg := &o.configs[ci]
		surfaces := configSurfaces[cfg.id]
		if len(surfaces) == 0 || len(cfg.fields) == 0 {
			continue
		}
		p := pupils[cfg.id]
		wl := cfg.referenceWavelength
		if wl <= 0 {
			wl = types.DefaultWavelength
		}
		byField := index[cfg.id]
		for fi := range cfg.fields {
			pos, ok := byField[fi]
			if !ok {
				continue
			}
			angle := out[pos].AngleDeg
			pupilZ := o.gridCentring(cfg, p, angle)
			if o.diagFull() {
				gd := dls.DiagnoseFieldGrid(gc, surfaces, cfg.stopSurface, pupilZ, angle,
					[]float64{0, 1}, wl, o.numRays, o.gridRotation, o.gridWorkers(), p.dia)
				if out[pos].Prescribed == nil {
					ratio := 0.0
					if gd.Total > 0 {
						ratio = float64(gd.Valid) / float64(gd.Total)
					}
					out[pos].Prescribed = &diag.GridSurvival{
						Wavelength: wl,
						Kind:       "prescribed",
						Valid:      gd.Valid,
						Total:      gd.Total,
						Ratio:      diagSafe(ratio),
					}
				}
				out[pos].FailureReasons = &diag.FailureReasons{
					Aperture: gd.Aperture,
					TIR:      gd.TIR,
					Missed:   gd.Missed,
					Other:    gd.Other,
				}
				if gd.HasMargin {
					out[pos].WorstMargin = &diag.Margin{
						MM:      diagSafe(gd.WorstMargin),
						Quality: gd.MarginKind,
						Surface: gd.MarginSurf,
					}
				}
				continue
			}
			if out[pos].Prescribed != nil {
				continue
			}
			valid, total := dls.PrescribedSurvivalCountsOptions(gc, surfaces, cfg.stopSurface, pupilZ, angle,
				[]float64{0, 1}, wl, o.numRays, o.gridRotation, o.gridWorkers(), p.dia, types.TraceOptions{})
			ratio := 0.0
			if total > 0 {
				ratio = float64(valid) / float64(total)
			}
			out[pos].Prescribed = &diag.GridSurvival{
				Wavelength: wl,
				Kind:       "prescribed",
				Valid:      valid,
				Total:      total,
				Ratio:      diagSafe(ratio),
			}
		}
	}
	return out
}

func (o *Optimizer) collectScheduleDiagnostics() *diag.Schedule {
	if o.meritSchedule == nil && o.meritAuto == nil && !o.glassMeritActive {
		return nil
	}
	s := &diag.Schedule{GlassPhase: o.glassMeritActive}
	if o.meritSchedule != nil {
		s.Mode = dominantMode(o.modeWeights)
		s.Metric = o.meritSchedule.metric
		s.MetricValue = diagSafe(o.lastMetric)
		s.Weights = copyWeights(o.modeWeights)
	}
	if o.meritAuto != nil {
		s.AutoMode = o.meritAuto.mode
		s.AutoShare = o.meritAuto.share
		minF, maxF := 0.0, 0.0
		first := true
		for _, f := range o.meritAuto.factors {
			if first {
				minF, maxF = f, f
				first = false
				continue
			}
			if f < minF {
				minF = f
			}
			if f > maxF {
				maxF = f
			}
		}
		s.AutoFactorMin = diagSafe(minF)
		s.AutoFactorMax = diagSafe(maxF)
	}
	return s
}

func (o *Optimizer) collectSolveDiagnostics() *diag.Solves {
	var s diag.Solves
	any := false
	if o.backFocusSolve != nil && o.backFocusSolve.Enabled {
		if bf := o.BackFocusDiagnostics(); bf != nil {
			s.BackFocus = &diag.BackFocusInfo{
				Method:        bf.Method,
				ShiftMM:       diagSafe(bf.ShiftMM),
				FieldsUsed:    bf.FieldsUsed,
				FieldsDropped: append([]string(nil), bf.FieldsDropped...),
				Failures:      bf.Failures,
			}
			any = true
		}
	}
	if o.maxFieldRecoveryEnabled || o.recoveryAttempts > 0 {
		r := diag.RecoveryInfo{
			Attempts: o.recoveryAttempts,
			Repairs:  o.recoveryRepairs,
			Steps:    o.recoverySteps,
			Failed:   o.recoveryFailed,
		}
		s.MaxFieldRecovery = &r
		any = true
	}
	if len(o.powerSolve) > 0 && o.powerSolveEnabled {
		s.PowerSolve = true
		any = true
	}
	if !any {
		return nil
	}
	return &s
}

// ComputeConstraintsDetailed implements dls.DetailedConstraintEvaluator. It
// returns the same residual vector as ComputeConstraints plus the measured
// value, error and metadata of every declared constraint (inactive declared
// rows carry residual 0 and are not evaluated).
func (o *Optimizer) ComputeConstraintsDetailed(x []float64) ([]float64, []diag.Constraint) {
	configSurfaces, tempGC, pupils, applyBuf := o.applyVariablesPooled(x)
	defer applyBuf.release()
	gc := effectiveGC(o.gc, tempGC)
	res, details := o.constraintResidualsDetailed(configSurfaces, gc, pupils, true)
	return res, details
}

func (o *Optimizer) constraintResidualsDetailed(configSurfaces map[string][]types.Surface, gc *glass.Catalog, pupils map[string]appliedPupil, evaluateAll bool) ([]float64, []diag.Constraint) {
	var allC []float64
	var details []diag.Constraint
	for ci := range o.configs {
		cfg := &o.configs[ci]
		surfaces := configSurfaces[cfg.id]
		p := pupils[cfg.id]
		for i, c := range cfg.constraints {
			d := diag.Constraint{
				Index:          len(allC),
				ID:             c.ID,
				Config:         cfg.id,
				Kind:           string(c.Kind),
				Measure:        string(c.Measure),
				Field:          c.Field,
				Surface:        c.Surface,
				BackSurface:    c.BackSurface,
				Wavelength:     c.Wavelength,
				DeclaredActive: c.Active,
				Weight:         c.Weight,
				Bound:          diagConstraintBound(c),
			}
			// Model-level active/λ defaults: solver fills the true state;
			// cycle diagnostics read the region-active state when present.
			d.RegionActive = c.Active
			if o.regionActive != nil && ci < len(o.regionActive) && o.regionActive[ci] != nil && i < len(o.regionActive[ci].states) {
				st := o.regionActive[ci].states[i]
				d.RegionActive = st.Active
				d.Lambda = st.Lambda
			}
			if !c.Active {
				allC = append(allC, 0)
				if evaluateAll {
					details = append(details, d)
				}
				continue
			}
			angle := o.constraintFieldAngle(cfg, c, surfaces, gc)
			// Constraints are guards: they always measure the physical trace,
			// matching FinalConstraintMeasurements and escape validation.
			value := o.evaluateConstraintValue(cfg, c, surfaces, gc, angle, p, types.TraceOptions{})
			err := constraint.ComputeError(c.Kind, value, c)
			w := c.Weight
			if w <= 0 {
				w = 1.0
			}
			res := math.Sqrt(w) * err
			allC = append(allC, res)
			if evaluateAll {
				scale := constraint.Scale(c)
				if scale <= 0 {
					scale = 1
				}
				rel := err / scale
				d.Value = diagSafe(value)
				d.Error = diagSafe(err)
				d.Residual = diagSafe(res)
				d.RelViolation = diagSafe(rel)
				d.Violated = math.Abs(err)/scale > 0.01
				details = append(details, d)
			}
		}
	}
	return allC, details
}

// constraintDiagnostics returns the named constraint table at the current
// evaluation state without solver-side λ/μ (used for cycle-end snapshots).
func (o *Optimizer) constraintDiagnostics(configSurfaces map[string][]types.Surface, gc *glass.Catalog, pupils map[string]appliedPupil) []diag.Constraint {
	_, details := o.constraintResidualsDetailed(configSurfaces, gc, pupils, true)
	return details
}

func diagConstraintBound(c types.ConstraintOperand) *diag.ConstraintBound {
	b := &diag.ConstraintBound{BandWidth: c.BandWidth, Softness: c.Softness}
	switch c.Kind {
	case types.ConstraintEquality, types.ConstraintFuzzy:
		v := c.Target
		b.Target = &v
	case types.ConstraintInequalityUpper:
		v := c.Upper
		b.Upper = &v
	case types.ConstraintInequalityLower:
		v := c.Lower
		b.Lower = &v
	case types.ConstraintBand:
		l, u := c.Lower, c.Upper
		b.Lower = &l
		b.Upper = &u
	}
	return b
}
