package main

import (
	"fmt"
	"math"
	"strings"

	"github.com/onohiroki/rayweaver/internal/chief"
	"github.com/onohiroki/rayweaver/internal/clispec"
	"github.com/onohiroki/rayweaver/internal/paraxial"
	"github.com/onohiroki/rayweaver/internal/spectral"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

// computeSpotResult traces the pupil grid at every requested wavelength for
// the selected config. The returned points are absolute image coordinates; the
// consumer chooses the centroid origin.
func computeSpotResult(output *types.Output, idx int, opts *clispec.Options) (*types.SpotResult, error) {
	input := &output.Input
	if input.Chief == nil {
		return nil, fmt.Errorf("a 'chief' section is required")
	}
	if len(output.Configs) == 0 {
		return nil, fmt.Errorf("no configs to sample")
	}
	configFlag := opts.String("config")
	allFields := resolveConfigFieldDefs(*input, &configFlag)
	if len(allFields) == 0 {
		return nil, fmt.Errorf("no fields resolved from the document")
	}
	fields, fieldIndexes, err := selectSpotFields(allFields, opts.Ints("fields"))
	if err != nil {
		return nil, err
	}
	return computeSpotResultForFields(output, idx, opts, fields, fieldIndexes)
}

// computeSpotResultForFields is the core of computeSpotResult for an explicit
// list of field definitions. The graph sheet uses it to sample computed field
// angles (for example the midpoint between the document's min and max fields)
// without changing the document's field list.
func computeSpotResultForFields(output *types.Output, idx int, opts *clispec.Options, fields []types.FieldDef, fieldIndexes []int) (*types.SpotResult, error) {
	input := &output.Input
	if input.Chief == nil {
		return nil, fmt.Errorf("a 'chief' section is required")
	}
	if len(output.Configs) == 0 {
		return nil, fmt.Errorf("no configs to sample")
	}
	if len(fields) == 0 {
		return nil, fmt.Errorf("no fields to sample")
	}

	samples, weightsSpecified, err := spotWavelengthSamples(*input, idx, opts)
	if err != nil {
		return nil, err
	}
	if len(samples) == 0 {
		return nil, fmt.Errorf("no wavelengths to sample")
	}

	gc, _ := openGlass(input, opts.String("glass-dir"))
	wavelength := effectiveReferenceWavelength(input.Chief)
	input.Chief.ReferenceWavelength = wavelength

	cfg := &output.Configs[idx]
	configFlag := opts.String("config")
	allFields := resolveConfigFieldDefs(*input, &configFlag)
	if len(allFields) == 0 {
		allFields = fields
	}
	pupil := prepareConfigPupil(input, cfg, allFields, wavelength, gc)
	surface.Precompute(cfg.Surfaces)
	system := types.System{Surfaces: cfg.Surfaces, StopSurface: pupil.StopSurface, Pupil: &pupil}

	pol := types.NewCircularJones(true)
	if input.Rays != nil {
		pol = input.Rays.Polarization
	}

	numRays := opts.Int("num-rays")
	if numRays <= 0 {
		numRays = input.Chief.NumRays
	}
	if numRays <= 0 {
		numRays = 512
	}

	objectHeight := 0.0
	if input.Paraxial != nil {
		objectHeight = input.Paraxial.ObjectHeight
	}
	pr := paraxial.Compute(system, wavelength, gc, objectHeight, nil)

	result := &types.SpotResult{
		ReferenceWavelength: wavelength,
		WeightsSpecified:    weightsSpecified,
		Fields:              make([]types.SpotFieldResult, len(fields)),
	}
	for i := range fields {
		result.Fields[i] = types.SpotFieldResult{
			FieldIndex:  fieldIndexes[i],
			Wavelengths: make([]types.SpotWavelengthResult, 0, len(samples)),
		}
	}
	refAngles := make([]float64, len(fields))
	haveRefAngle := make([]bool, len(fields))

	for _, sample := range samples {
		results := chief.DetermineChiefRaysGridMode(
			system, fields, input.Chief.ReferenceSurface, numRays,
			gc, pol, sample.Value, true, input.Chief.GridType,
			input.Chief.PassThrough, nil, nil, &pupil,
			input.Chief.NumRings, input.Chief.NumSpokes,
			input.Chief.ChiefRayDefinition,
		)
		if len(results) != len(fields) {
			return nil, fmt.Errorf("chief returned %d fields for wavelength %g, want %d", len(results), sample.Value, len(fields))
		}
		if err := chief.CheckFieldResolution("", results); err != nil {
			return nil, err
		}
		for i, res := range results {
			fieldResult := &result.Fields[i]
			if len(fieldResult.Wavelengths) == 0 {
				fieldResult.FieldAngle = res.FieldAngle
				fieldResult.ImageHeight = res.ImageHeight
			}
			if math.Abs(sample.Value-wavelength) < 1e-12 {
				refAngles[i] = res.FieldAngle
				haveRefAngle[i] = true
				fieldResult.ImageHeight = res.ImageHeight
			}
			points := make([]types.SpotPoint, 0, len(res.GridPoints))
			for _, gp := range res.GridPoints {
				if gp.ImageX == nil || gp.ImageY == nil {
					continue
				}
				points = append(points, types.SpotPoint{X: *gp.ImageX, Y: *gp.ImageY})
			}
			stats := types.SpotStats{}
			if res.SpotStats != nil {
				stats = *res.SpotStats
			}
			fieldResult.Wavelengths = append(fieldResult.Wavelengths, types.SpotWavelengthResult{
				Value:     sample.Value,
				Label:     sample.Label,
				Weight:    sample.Weight,
				SpotStats: stats,
				Points:    points,
			})
		}
	}
	for i := range result.Fields {
		angle := result.Fields[i].FieldAngle
		if haveRefAngle[i] {
			angle = refAngles[i]
			result.Fields[i].FieldAngle = angle
		}
		result.Fields[i].ParaxialImage = gaussianImagePoint(fields[i], angle, pr)
	}
	// The chief ray defined as passing through the centre of the current
	// aperture stop. This is independent of chief_ray_definition (centroid /
	// entrance pupil / vignetting centre) and is drawn as a thin solid
	// crosshair in the spot diagram.
	if pupil.StopSurface > 0 {
		stopTarget := &types.PassThroughTarget{Surface: pupil.StopSurface}
		// Only the stop-centre chief ray's image point is read below; the
		// full pupil grid this helper can build is not. A single sample keeps
		// the grid trace tiny instead of re-tracing every field's full grid.
		stopResults := chief.DetermineChiefRaysGridMode(
			system, fields, input.Chief.ReferenceSurface, 1,
			gc, pol, wavelength, false, input.Chief.GridType,
			stopTarget, nil, nil, &pupil,
			0, 0, "",
		)
		if len(stopResults) == len(result.Fields) {
			for i := range result.Fields {
				if !stopResults[i].ChiefRayReached {
					continue
				}
				pos := stopResults[i].ImageHeight
				result.Fields[i].StopChiefImage = &pos
			}
		}
	}
	input.Chief.NumRays = numRays
	totalRays, missedRays := 0, 0
	var firstCause *types.SpotMissCause
	for i := range result.Fields {
		for j := range result.Fields[i].Wavelengths {
			st := &result.Fields[i].Wavelengths[j].SpotStats
			totalRays += st.TotalRays
			missedRays += st.MissedRays
			if firstCause == nil && len(st.MissedDetails) > 0 {
				c := st.MissedDetails[0]
				firstCause = &c
			}
		}
	}
	if totalRays > 0 && missedRays == totalRays {
		detail := "no error code recorded"
		if firstCause != nil {
			detail = fmt.Sprintf("%d rays at %s (surface %d)", firstCause.Count, firstCause.ErrorCode, firstCause.Surface)
			if firstCause.ErrorCode == "" {
				detail = fmt.Sprintf("%d rays (no error code, surface %d)", firstCause.Count, firstCause.Surface)
			}
		}
		errOut("Warning: spot: every ray missed (%d/%d); first cause: %s. Check the clear apertures / computed diameters, stop diameter and chief.pass_through against a single trace", missedRays, totalRays, detail)
	}
	return result, nil
}

// selectSpotFields applies --fields to the resolved field definitions and
// keeps the original indexes for the result rows.
func selectSpotFields(fields []types.FieldDef, wanted []int) ([]types.FieldDef, []int, error) {
	if len(wanted) == 0 {
		out := make([]types.FieldDef, len(fields))
		copy(out, fields)
		indexes := make([]int, len(fields))
		for i := range indexes {
			indexes[i] = i
		}
		return out, indexes, nil
	}
	seen := make(map[int]bool, len(wanted))
	var out []types.FieldDef
	var indexes []int
	for _, i := range wanted {
		if i < 0 || i >= len(fields) {
			return nil, nil, fmt.Errorf("--fields index %d is out of range (%d fields, 0..%d)", i, len(fields), len(fields)-1)
		}
		if seen[i] {
			continue
		}
		seen[i] = true
		out = append(out, fields[i])
		indexes = append(indexes, i)
	}
	return out, indexes, nil
}

// spotWavelengthSamples resolves the wavelength set and reports whether the
// document actually assigns weights. The flag wins over the chief section.
func spotWavelengthSamples(input types.Input, idx int, opts *clispec.Options) ([]types.WavelengthSample, bool, error) {
	if explicit := opts.Floats("wavelengths"); len(explicit) > 0 {
		var out []types.WavelengthSample
		for _, wl := range explicit {
			if wl > 0 {
				out = append(out, types.WavelengthSample{Value: wl, Weight: 1})
			}
		}
		return out, false, nil
	}
	set := opts.String("wavelength-set")
	if set == "" && input.Chief != nil {
		set = input.Chief.WavelengthSet
	}
	set = strings.ToLower(strings.TrimSpace(set))
	cfgWLs := input.Configs[idx].Wavelengths
	hasWeights := func(items []types.WavelengthItem) bool {
		for _, w := range items {
			if w.Weight != 0 {
				return true
			}
		}
		return false
	}
	hasSampleWeights := func(items []types.WavelengthSample) bool {
		for _, w := range items {
			if w.Weight != 0 || w.RawWeight != 0 {
				return true
			}
		}
		return false
	}

	switch set {
	case "", spectral.ModeDesign:
		if len(cfgWLs) > 0 {
			return spectral.DesignSamples(cfgWLs), hasWeights(cfgWLs), nil
		}
	case spectral.ModeSpectral:
		list, err := spectral.SpectralSamples(input.Spectrum, 0)
		if err != nil {
			return nil, false, err
		}
		return list, len(list) > 0, nil
	case spectral.ModeCustom:
		list, err := spectral.CustomSamples(input.Chief.Wavelengths)
		if err != nil {
			return nil, hasSampleWeights(input.Chief.Wavelengths), err
		}
		return list, hasSampleWeights(input.Chief.Wavelengths), nil
	default:
		return nil, false, fmt.Errorf("unknown wavelength set %q (design | spectral | custom)", set)
	}

	if input.Chief != nil && len(input.Chief.Wavelengths) > 0 {
		list, err := spectral.CustomSamples(input.Chief.Wavelengths)
		if err != nil {
			return nil, hasSampleWeights(input.Chief.Wavelengths), err
		}
		return list, hasSampleWeights(input.Chief.Wavelengths), nil
	}
	ref := effectiveReferenceWavelength(input.Chief)
	return []types.WavelengthSample{{Value: ref, Weight: 1}}, false, nil
}

// gaussianImagePoint is the Gaussian (paraxial) image height of one field at
// the reference wavelength. An object-height field uses magnification × height;
// angle and image-height fields use the solved angle and EFL × tanθ.
func gaussianImagePoint(fd types.FieldDef, solvedAngle float64, pr types.ParaxialResult) types.Vec3 {
	h := 0.0
	if math.Abs(fd.Height) > 0 && math.Abs(pr.Magnification) > 0 {
		h = pr.Magnification * fd.Height
	} else if math.Abs(pr.FocalLength) > 0 {
		h = pr.FocalLength * math.Tan(solvedAngle*math.Pi/180)
	}
	dx, dy := 0.0, 1.0
	if len(fd.Direction) >= 2 {
		dx, dy = fd.Direction[0], fd.Direction[1]
	}
	norm := math.Hypot(dx, dy)
	if norm > 0 {
		dx /= norm
		dy /= norm
	} else {
		dx, dy = 0, 1
	}
	return types.Vec3{X: h * dx, Y: h * dy}
}

// filterSpotResult selects spot fields by their document field index. The
// result's Fields slice is not mutated: graph --fields must not alter a
// previously computed section.
func filterSpotResult(result *types.SpotResult, wanted []int) (*types.SpotResult, error) {
	if result == nil || len(wanted) == 0 {
		return result, nil
	}
	byIndex := make(map[int]types.SpotFieldResult, len(result.Fields))
	for _, f := range result.Fields {
		byIndex[f.FieldIndex] = f
	}
	seen := make(map[int]bool, len(wanted))
	out := &types.SpotResult{
		ReferenceWavelength: result.ReferenceWavelength,
		WeightsSpecified:    result.WeightsSpecified,
	}
	for _, i := range wanted {
		f, ok := byIndex[i]
		if !ok {
			return nil, fmt.Errorf("--fields index %d is not in spot_result (available: %s)", i, spotFieldIndexes(result))
		}
		if seen[i] {
			continue
		}
		seen[i] = true
		out.Fields = append(out.Fields, f)
	}
	if len(out.Fields) == 0 {
		return nil, fmt.Errorf("--fields selected no spot fields")
	}
	return out, nil
}

func spotFieldIndexes(result *types.SpotResult) string {
	var idx []int
	for _, f := range result.Fields {
		idx = append(idx, f.FieldIndex)
	}
	return fmt.Sprint(idx)
}
