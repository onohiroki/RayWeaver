package main

import (
	"fmt"
	"math"
	"os"

	"gopkg.in/yaml.v3"

	"github.com/hiroki/rayweaver/internal/clispec"
	"github.com/hiroki/rayweaver/internal/graph"
	"github.com/hiroki/rayweaver/internal/spectral"
	"github.com/hiroki/rayweaver/internal/types"
	"github.com/hiroki/rayweaver/internal/wavefront"
)

// wavefrontGraphYAMLFile is the subset of a `wavefront --yaml` file the OPD
// graphs need.
type wavefrontGraphYAMLFile struct {
	FieldIndex   int                       `yaml:"field_index"`
	FieldAngle   float64                   `yaml:"field_angle"`
	Wavelength   float64                   `yaml:"wavelength"`
	Polarization string                    `yaml:"polarization"`
	Statistics   types.WavefrontStatistics `yaml:"statistics"`
	Map          wavefrontYAMLMap          `yaml:"map"`
}

// existingWavefrontFiles returns the wavefront --yaml files named by the
// document when every recorded file exists.
func existingWavefrontFiles(output types.Output) ([]string, bool) {
	if output.WavefrontResults == nil {
		return nil, false
	}
	seen := map[string]bool{}
	var paths []string
	for _, r := range output.WavefrontResults.Fields {
		if r.OutputFile == "" || seen[r.OutputFile] {
			continue
		}
		seen[r.OutputFile] = true
		paths = append(paths, r.OutputFile)
	}
	if len(paths) == 0 {
		return nil, false
	}
	for _, p := range paths {
		if _, err := os.Stat(p); err != nil {
			return paths, false
		}
	}
	return paths, true
}

func loadWavefrontFields(output types.Output, paths []string) ([]graph.WavefrontField, error) {
	if len(paths) == 0 {
		if output.WavefrontResults != nil {
			for _, r := range output.WavefrontResults.Fields {
				if r.OutputFile != "" {
					paths = append(paths, r.OutputFile)
				}
			}
		}
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no wavefront map files: run wavefront --yaml FILE first (wavefront_result.fields[].output_file then names the files) or pass --wavefront-file FILE")
	}
	out := make([]graph.WavefrontField, 0, len(paths))
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", path, err)
		}
		var f wavefrontGraphYAMLFile
		if err := yaml.Unmarshal(data, &f); err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
		g := f.Map.Grid
		if g.NX <= 0 || g.NY <= 0 {
			return nil, fmt.Errorf("%s: wavefront map has no dimensions (is it a wavefront --yaml file?)", path)
		}
		if len(f.Map.OPD) != g.NX*g.NY {
			return nil, fmt.Errorf("%s: OPD map has %d values, want %d×%d", path, len(f.Map.OPD), g.NX, g.NY)
		}
		out = append(out, graph.WavefrontField{
			Index:        f.FieldIndex,
			Angle:        f.FieldAngle,
			WavelengthMM: f.Wavelength,
			Polarization: f.Polarization,
			RMSMM:        f.Statistics.RMS,
			PVMM:         f.Statistics.PV,
			Strehl:       f.Statistics.Strehl,
			Grid: graph.WavefrontGrid{
				NX: g.NX, NY: g.NY,
				X0: g.X0, Y0: g.Y0,
				DX: g.DX, DY: g.DY,
				OPD: f.Map.OPD,
			},
		})
	}
	return out, nil
}

// attachWavefrontImageHeights matches wavefront results to the document's
// chief rays by field angle (the wavefront --yaml field_index is the local
// selected-result index), filling the original index and chief image height.
func attachWavefrontImageHeights(fields []graph.WavefrontField, output types.Output, idx int) []graph.WavefrontField {
	_, rays := plotPanelRays(output, idx, false, hasPerConfigRays(output.Configs))
	if len(rays) == 0 {
		return fields
	}
	out := append([]graph.WavefrontField(nil), fields...)
	for i := range out {
		matched := -1
		for ri, r := range rays {
			if math.Abs(r.FieldAngle-out[i].Angle) <= 1e-3 {
				matched = ri
				break
			}
		}
		if matched < 0 && out[i].Index >= 0 && out[i].Index < len(rays) {
			matched = out[i].Index
		}
		if matched < 0 {
			continue
		}
		out[i].Index = matched
		out[i].ImageHeightMM = math.Hypot(rays[matched].ImageHeight.X, rays[matched].ImageHeight.Y)
		out[i].HasImageHeight = true
	}
	return out
}

func filterWavefrontFields(fields []graph.WavefrontField, wanted []int) ([]graph.WavefrontField, error) {
	if len(wanted) == 0 {
		return fields, nil
	}
	want := make(map[int]bool, len(wanted))
	for _, i := range wanted {
		want[i] = true
	}
	var out []graph.WavefrontField
	for _, f := range fields {
		if want[f.Index] {
			out = append(out, f)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("--fields selected no wavefront results")
	}
	return out, nil
}

// autoComputeWavefront runs the wavefront analysis in memory and returns the
// interpolated residual-OPD maps for the OPD graphs (the document's
// wavefront_result is not rewritten).
func autoComputeWavefront(output types.Output, opts *clispec.Options) ([]graph.WavefrontField, error) {
	input := output.Input
	if input.Chief == nil {
		return nil, fmt.Errorf("a 'chief' section is required to compute the wavefront")
	}
	gc, _ := openGlass(&input, "")
	configFlag := opts.String("config")
	allFields := resolveConfigFieldDefs(input, &configFlag)
	if len(allFields) == 0 {
		return nil, fmt.Errorf("no fields resolved from the document")
	}
	fieldFlag := opts.IntsString("fields")
	kept := selectedFieldIndices(allFields, nil, fieldFlag)
	if fieldFlag == "" && input.Wavefront != nil && len(input.Wavefront.Fields) > 0 {
		kept = input.Wavefront.Fields
	}
	for _, idx := range kept {
		if idx < 0 || idx >= len(allFields) {
			return nil, fmt.Errorf("invalid field index %d", idx)
		}
	}
	fields := applySelectedFields(allFields, kept)
	if len(fields) == 0 {
		return nil, fmt.Errorf("no fields selected for the wavefront")
	}

	var wavelengths []float64
	var weights []float64
	wavelengthSet := ""
	if input.Wavefront != nil {
		wavelengthSet = input.Wavefront.WavelengthSet
	}
	switch {
	case input.Wavefront != nil && len(input.Wavefront.Wavelengths) > 0:
		wavelengths = append([]float64(nil), input.Wavefront.Wavelengths...)
	case wavelengthSet == "design":
		for _, s := range configWavelengthSamples(input.Configs, &configFlag) {
			wavelengths = append(wavelengths, s.Value)
			weights = append(weights, s.Weight)
		}
		if len(wavelengths) == 0 {
			return nil, fmt.Errorf("wavefront.wavelength_set: design has no config wavelengths")
		}
	case wavelengthSet == "spectral":
		samples, err := spectral.SpectralSamples(input.Spectrum, 0)
		if err != nil {
			return nil, err
		}
		for _, s := range samples {
			wavelengths = append(wavelengths, s.Value)
			weights = append(weights, s.Weight)
		}
	case wavelengthSet == "custom":
		return nil, fmt.Errorf("wavefront.wavelength_set: custom needs wavefront.wavelengths")
	case len(configWavelengthValues(input.Configs, &configFlag)) > 0:
		for _, s := range configWavelengthSamples(input.Configs, &configFlag) {
			wavelengths = append(wavelengths, s.Value)
		}
	default:
		wavelengths = []float64{effectiveReferenceWavelength(input.Chief)}
	}
	polLabels := []string{string(types.PolRCP)}
	if input.Wavefront != nil && input.Wavefront.Polarization != "" {
		polLabels = parsePolLabels(input.Wavefront.Polarization)
	}
	pupil, surfaces := prepareSelectedSurfaces(&input, configFlag, fields, effectiveReferenceWavelength(input.Chief), gc)
	system := types.System{Surfaces: surfaces, StopSurface: pupil.StopSurface, Pupil: &pupil}

	wfOpts := wavefront.Options{
		WavelengthWeights: weights,
		Polarizations:     polLabels,
		Pupil:             &pupil,
		RayDefinition:     chiefRayDefinition(input),
	}
	mapGrid := 64
	if input.Wavefront != nil {
		wfOpts.ReferenceSurface = input.Wavefront.ReferenceSurface
		wfOpts.NumRays = input.Wavefront.NumRays
		wfOpts.Workers = input.Wavefront.Workers
		wfOpts.ZernikeMaxOrder = input.Wavefront.ZernikeMaxOrder
		if input.Wavefront.MapGrid > 0 {
			mapGrid = input.Wavefront.MapGrid
		}
	}
	result, err := wavefront.Compute(system, gc, fields, wavelengths, wfOpts)
	if err != nil {
		return nil, fmt.Errorf("wavefront: %w", err)
	}
	out := make([]graph.WavefrontField, 0, len(result.Fields))
	for i := range result.Fields {
		r := result.Fields[i]
		g, opd := wavefront.InterpolateResidual(r.Data, mapGrid)
		index := r.FieldIndex
		if index >= 0 && index < len(kept) {
			index = kept[index]
		}
		out = append(out, graph.WavefrontField{
			Index:        index,
			Angle:        r.FieldAngle,
			WavelengthMM: r.Wavelength,
			Polarization: r.Polarization,
			RMSMM:        r.Statistics.RMS,
			PVMM:         r.Statistics.PV,
			Strehl:       r.Statistics.Strehl,
			Grid: graph.WavefrontGrid{
				NX: g.NX, NY: g.NY,
				X0: g.X0, Y0: g.Y0,
				DX: g.DX, DY: g.DY,
				OPD: opd,
			},
		})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("wavefront produced no results")
	}
	return out, nil
}
