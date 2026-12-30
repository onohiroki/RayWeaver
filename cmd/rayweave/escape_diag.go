package main

import (
	"math"

	"github.com/onohiroki/rayweaver/internal/chief"
	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/escape"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/optimize"
	"github.com/onohiroki/rayweaver/internal/types"
)

// feasibilityConstraintDetailReporter is the richer constraint feasibility hook
// (Optimizer implements it); the legacy reporter remains for stubs.
type feasibilityConstraintDetailReporter interface {
	FeasibilityConstraintDetails([]float64) []optimize.FeasibilityConstraintViolation
}

// checkThroughputDetailed is checkThroughput plus the full per-field
// throughput table. All fields are measured even after the first failure so
// the diagnostics show every weak field.
func checkThroughputDetailed(inner any, x []float64, validationNumRays int, threshold float64, fallback func() ([]escape.ThroughputDetail, escape.MinStatus, escape.InvalidReason)) (escape.MinStatus, escape.InvalidReason, []escape.ThroughputDetail) {
	reporter, ok := inner.(fieldThroughputReporter)
	if !ok {
		details, st, reason := fallback()
		return st, reason, details
	}
	fts := reporter.FieldThroughputs(x, validationNumRays)
	details := make([]escape.ThroughputDetail, 0, len(fts))
	status := escape.MinStatusFeasibleLocalMinimum
	reason := escape.ReasonNone
	for _, ft := range fts {
		total := ft.Total
		if total == 0 {
			total = ft.Points
		}
		valid := ft.Valid
		if valid == 0 && total > 0 && ft.Ratio > 0 {
			valid = int(math.Round(ft.Ratio * float64(total)))
		}
		ratio := ft.Ratio
		if total == 0 {
			ratio = 0
		}
		pass := total > 0 && ratio >= threshold
		details = append(details, escape.ThroughputDetail{
			Config:    ft.Config,
			Field:     ft.Field,
			Valid:     valid,
			Total:     total,
			Ratio:     ratio,
			Threshold: threshold,
			Pass:      pass,
		})
		if total == 0 {
			if status == escape.MinStatusFeasibleLocalMinimum {
				status, reason = escape.MinStatusInfeasibleBasin, escape.ReasonFieldUnreachable
			}
			continue
		}
		if ratio < threshold && status == escape.MinStatusFeasibleLocalMinimum {
			status, reason = escape.MinStatusInfeasibleBasin, escape.ReasonInsufficientFieldThroughput
		}
	}
	return status, reason, details
}

// escapeValidatorDetailed is the diagnostics-enabled counterpart of
// escapeValidator. It preserves the primary status/reason priority order of the
// legacy validator while collecting every failed gate plus the throughput and
// constraint detail tables.
func escapeValidatorDetailed(input types.Input, settings globalSettings, gc *glass.Catalog, configID string,
	fallback func(x []float64) ([]types.Surface, *glass.Catalog)) func(x []float64, merit float64, inner dls.Model) escape.ValidationReport {

	fieldDefs := validatorFieldDefs(input, configID)
	passThrough := input.Chief.PassThrough
	refSurf := chiefRefSurface(input)
	numRays := input.Optimization.NumRays
	if numRays <= 0 {
		numRays = 64
	}
	validationNumRays := numRays
	if settings.config.ValidationNumRays > 0 {
		validationNumRays = settings.config.ValidationNumRays
	}
	wl := effectiveReferenceWavelength(input.Chief)
	pupilModel := ensurePreparedPupil(&input, &input.Configs[0], gc)
	stopSurface := preparedStopSurface(&input)
	rayDefinition := chiefRayDefinition(input)
	throughputThreshold := 0.3
	if settings.config.MinThroughputRatio > 0 {
		throughputThreshold = settings.config.MinThroughputRatio
	}
	if input.Optimization != nil && input.Optimization.MinThroughputRatio > 0 {
		throughputThreshold = input.Optimization.MinThroughputRatio
	}

	return func(x []float64, merit float64, inner dls.Model) escape.ValidationReport {
		report := escape.ValidationReport{Status: escape.MinStatusFeasibleLocalMinimum, Reason: escape.ReasonNone}
		first := true
		addFailure := func(status escape.MinStatus, reason escape.InvalidReason, f escape.ValidationFailure) {
			if first {
				report.Status, report.Reason = status, reason
				first = false
			}
			report.Failures = append(report.Failures, f)
		}

		gcForTrace := gc
		surf := validationSurfaces(inner, x, configID, func() []types.Surface {
			s, view := fallback(x)
			gcForTrace = view
			return s
		})
		if math.IsNaN(merit) || math.IsInf(merit, 0) {
			addFailure(escape.MinStatusEvaluationFailure, escape.ReasonNumericalFailure, escape.ValidationFailure{
				Kind: "numerical_failure", Config: configID, Message: "merit is NaN or Inf",
			})
			return report
		}

		for i := range surf {
			if i > 0 && surf[i].Thickness < -1e-9 {
				addFailure(escape.MinStatusInfeasibleBasin, escape.ReasonGeometryViolation, escape.ValidationFailure{
					Kind: "geometry_violation", Config: configID, Surface: surf[i].ID,
					Message: "negative thickness",
				})
			}
		}

		if reporter, ok := inner.(surfaceGapReporter); ok {
			for _, v := range reporter.SurfaceGapViolations(x) {
				addFailure(escape.MinStatusInfeasibleBasin, escape.ReasonGeometryViolation, escape.ValidationFailure{
					Kind: "geometry_violation", Config: v.Config, Surface: v.Surface, BackSurface: v.BackSurface,
					Message: "surface gap below margin",
				})
			}
		}

		{
			sys := types.System{Surfaces: surf, StopSurface: stopSurface}
			pm := effectivePupilModel(inner, x, configID, pupilModel)
			results := chief.DetermineChiefRaysGridMode(
				sys, fieldDefs, refSurf, fieldResolutionRays, gcForTrace,
				types.NewCircularJones(true), wl,
				false, types.GridPolar, passThrough, nil, nil, pm, 0, 0,
				rayDefinition,
			)
			for i := range results {
				if !results[i].FieldSolution.Resolved {
					addFailure(escape.MinStatusInfeasibleBasin, escape.ReasonFieldHeightMismatch, escape.ValidationFailure{
						Kind: "field_height_mismatch", Config: configID, Field: i,
						Message: "declared image_height field cannot be formed",
					})
				}
			}
		}

		tStatus, tReason, throughput := checkThroughputDetailed(inner, x, validationNumRays, throughputThreshold,
			func() ([]escape.ThroughputDetail, escape.MinStatus, escape.InvalidReason) {
				sys := types.System{Surfaces: surf, StopSurface: stopSurface}
				pm := effectivePupilModel(inner, x, configID, pupilModel)
				results := chief.DetermineChiefRaysGridMode(
					sys, fieldDefs, refSurf, validationNumRays, gcForTrace,
					types.NewCircularJones(true), wl,
					false, types.GridPolar, passThrough, nil, nil, pm, 0, 0,
					rayDefinition,
				)
				var details []escape.ThroughputDetail
				st := escape.MinStatusFeasibleLocalMinimum
				rs := escape.ReasonNone
				for i, r := range results {
					total := len(r.GridPoints)
					nValid := 0
					for _, gp := range r.GridPoints {
						if gp.ImageX != nil && gp.ImageY != nil && gp.ErrorCode == "" {
							nValid++
						}
					}
					ratio := 0.0
					if total > 0 {
						ratio = float64(nValid) / float64(total)
					}
					pass := total > 0 && ratio >= throughputThreshold
					details = append(details, escape.ThroughputDetail{
						Config: configID, Field: i, Valid: nValid, Total: total,
						Ratio: ratio, Threshold: throughputThreshold, Pass: pass,
					})
					if total == 0 && st == escape.MinStatusFeasibleLocalMinimum {
						st, rs = escape.MinStatusInfeasibleBasin, escape.ReasonFieldUnreachable
					} else if total > 0 && ratio < throughputThreshold && st == escape.MinStatusFeasibleLocalMinimum {
						st, rs = escape.MinStatusInfeasibleBasin, escape.ReasonInsufficientFieldThroughput
					}
				}
				return details, st, rs
			})
		report.Throughput = throughput
		if tStatus != escape.MinStatusFeasibleLocalMinimum {
			for _, t := range throughput {
				if t.Pass {
					continue
				}
				reason := escape.ReasonInsufficientFieldThroughput
				if t.Total == 0 {
					reason = escape.ReasonFieldUnreachable
				}
				addFailure(tStatus, tReason, escape.ValidationFailure{
					Kind: reasonString(reason), Config: t.Config, Field: t.Field,
					Valid: t.Valid, Total: t.Total, Ratio: t.Ratio, Threshold: t.Threshold,
				})
			}
		}

		if hv, ok := inner.(interface {
			GlassHullViolations([]float64) []int
		}); ok {
			if ids := hv.GlassHullViolations(x); len(ids) > 0 {
				for _, id := range ids {
					addFailure(escape.MinStatusInfeasibleBasin, escape.ReasonGlassHullViolation, escape.ValidationFailure{
						Kind: "glass_hull_violation", Config: configID, Surface: id,
						Message: "nd/vd outside the real-glass convex hull",
					})
				}
			}
		}

		if reporter, ok := inner.(feasibilityConstraintDetailReporter); ok {
			details := reporter.FeasibilityConstraintDetails(x)
			for _, v := range details {
				report.ConstraintViolations = append(report.ConstraintViolations, escape.ConstraintViolationDetail{
					ID: v.ID, Config: v.Config, Kind: v.Kind, Measure: v.Measure,
					Value: v.Value, Error: v.Error, RelViolation: v.RelViolation,
				})
				addFailure(escape.MinStatusInfeasibleBasin, escape.ReasonConstraintViolation, escape.ValidationFailure{
					Kind: "constraint_violation", Config: v.Config, ID: v.ID, Measure: v.Measure,
					Value: v.Value, Error: v.Error, RelViolation: v.RelViolation,
				})
			}
		} else if reporter, ok := inner.(constraintFeasibilityReporter); ok {
			for _, v := range reporter.FeasibilityConstraintViolations(x) {
				report.ConstraintViolations = append(report.ConstraintViolations, escape.ConstraintViolationDetail{
					ID: v.ID, Config: v.Config, Kind: v.Kind, Measure: v.Measure,
					Error: v.Residual, RelViolation: v.Residual,
				})
				addFailure(escape.MinStatusInfeasibleBasin, escape.ReasonConstraintViolation, escape.ValidationFailure{
					Kind: "constraint_violation", Config: v.Config, ID: v.ID, Measure: v.Measure,
					Error: v.Residual, RelViolation: v.Residual,
				})
			}
		}
		return report
	}
}
