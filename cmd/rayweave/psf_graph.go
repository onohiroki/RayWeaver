package main

import (
	"fmt"
	"math"
	"os"
	"sort"

	"gopkg.in/yaml.v3"

	"github.com/hiroki/rayweaver/internal/clispec"
	"github.com/hiroki/rayweaver/internal/graph"
	"github.com/hiroki/rayweaver/internal/psf"
	"github.com/hiroki/rayweaver/internal/spectral"
	"github.com/hiroki/rayweaver/internal/types"
)

// psfGraphYAMLFile is the subset of a `psf --yaml` file the PSF graph needs.
type psfGraphYAMLFile struct {
	FieldIndex    int         `yaml:"field_index"`
	FieldAngle    float64     `yaml:"field_angle"`
	Wavelength    float64     `yaml:"wavelength"`
	Polarization  string      `yaml:"polarization"`
	SpectralCurve string      `yaml:"spectral_curve"`
	StrehlRatio   float64     `yaml:"strehl_ratio"`
	FWHM          [2]float64  `yaml:"fwhm"`
	AiryRadius    float64     `yaml:"airy_radius"`
	Peak          [3]float64  `yaml:"peak"`
	Grid          psfYAMLGrid `yaml:"grid"`
	Intensity     []float64   `yaml:"intensity"`
}

// existingPSFFiles returns the psf --yaml files named by the document when
// every recorded file exists; a moved path means the grid is recomputed.
func existingPSFFiles(output types.Output) ([]string, bool) {
	seen := map[string]bool{}
	var paths []string
	for _, r := range output.PsfResults {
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

// loadPSFFields reads the full intensity grids from psf --yaml files.
func loadPSFFields(output types.Output, paths []string) ([]graph.PSFField, error) {
	if len(paths) == 0 {
		for _, r := range output.PsfResults {
			if r.OutputFile != "" {
				paths = append(paths, r.OutputFile)
			}
		}
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no PSF grid files: run psf --yaml FILE first (psf_results[].output_file then names the files) or pass --psf-file FILE")
	}
	out := make([]graph.PSFField, 0, len(paths))
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", path, err)
		}
		var f psfGraphYAMLFile
		if err := yaml.Unmarshal(data, &f); err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
		if f.Grid.NX <= 0 || f.Grid.NY <= 0 {
			return nil, fmt.Errorf("%s: PSF grid has no dimensions (is it a psf --yaml file?)", path)
		}
		if len(f.Intensity) != f.Grid.NX*f.Grid.NY {
			return nil, fmt.Errorf("%s: intensity has %d values, want %d×%d", path, len(f.Intensity), f.Grid.NX, f.Grid.NY)
		}
		out = append(out, graph.PSFField{
			Index:         f.FieldIndex,
			Angle:         f.FieldAngle,
			WavelengthMM:  f.Wavelength,
			SpectralCurve: f.SpectralCurve,
			Polarization:  f.Polarization,
			Strehl:        f.StrehlRatio,
			FWHMX:         f.FWHM[0],
			FWHMY:         f.FWHM[1],
			AiryRadius:    f.AiryRadius,
			PeakValue:     f.Peak[0],
			Grid: graph.PSFGrid{
				NX: f.Grid.NX, NY: f.Grid.NY,
				X0: f.Grid.X0, Y0: f.Grid.Y0,
				DX: f.Grid.DX, DY: f.Grid.DY,
				Intensity: f.Intensity,
			},
		})
	}
	return out, nil
}

// attachPSFImageHeights fills each PSF's chief image height (and original
// field index) from the document's chief rays, matching by field angle first
// because psf --yaml records the local selected-result index. Without chief
// rays the graph falls back to ordering by absolute field angle.
func attachPSFImageHeights(fields []graph.PSFField, output types.Output, idx int) []graph.PSFField {
	_, rays := plotPanelRays(output, idx, false, hasPerConfigRays(output.Configs))
	if len(rays) == 0 {
		return fields
	}
	out := append([]graph.PSFField(nil), fields...)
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

func filterPSFFields(fields []graph.PSFField, wanted []int) ([]graph.PSFField, error) {
	if len(wanted) == 0 {
		return fields, nil
	}
	want := make(map[int]bool, len(wanted))
	for _, i := range wanted {
		want[i] = true
	}
	var out []graph.PSFField
	for _, f := range fields {
		if want[f.Index] {
			out = append(out, f)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("--fields selected no PSF results")
	}
	return out, nil
}

// autoComputePSF runs psf for the document's fields and returns the full grids
// in memory (like autoComputeMTF, the document's psf_results are not rewritten).
func autoComputePSF(output types.Output, opts *clispec.Options) ([]graph.PSFField, error) {
	input := output.Input
	if input.Chief == nil {
		return nil, fmt.Errorf("a 'chief' section is required to compute the PSF")
	}
	gc, _ := openGlass(&input, "")
	configFlag := opts.String("config")
	allFields := resolveConfigFieldDefs(input, &configFlag)
	if len(allFields) == 0 {
		return nil, fmt.Errorf("no fields resolved from the document")
	}
	kept := selectedFieldIndices(allFields, input.PSF, opts.IntsString("fields"))
	fields := applySelectedFields(allFields, kept)
	if len(fields) == 0 {
		return nil, fmt.Errorf("no fields selected for the PSF")
	}
	wavelength := effectiveReferenceWavelength(input.Chief)
	pupil, surfaces := prepareSelectedSurfaces(&input, configFlag, allFields, wavelength, gc)
	system := types.System{Surfaces: surfaces, StopSurface: pupil.StopSurface, Pupil: &pupil}

	optsPSF := psf.Options{
		NumRays:       400,
		GridSize:      64,
		Pupil:         &pupil,
		RayDefinition: chiefRayDefinition(input),
	}
	wavelengths := []float64{wavelength}
	var weights []float64
	var pc *types.PSFConfig
	if input.PSF != nil {
		pc = input.PSF
		optsPSF.GridType = pc.GridType
		optsPSF.ReferenceSurface = pc.ReferenceSurface
		optsPSF.Workers = pc.Workers
		optsPSF.BestFocus = pc.BestFocus
		optsPSF.SpectralCurve = pc.SpectralCurve
		optsPSF.SpectralEntries = pc.SpectralEntries
		if pc.Polarization != "" {
			optsPSF.Polarizations = parsePolLabels(pc.Polarization)
		}
		if pc.NumRays > 0 {
			optsPSF.NumRays = pc.NumRays
		}
		if pc.GridSize > 0 {
			optsPSF.GridSize = pc.GridSize
		}
		if pc.HalfWidth > 0 {
			optsPSF.HalfWidth = pc.HalfWidth
		}
		spectralMode := pc.SpectralCurve != "" || len(pc.SpectralEntries) > 0
		wavelengthSet := pc.WavelengthSet
		switch {
		case len(pc.Wavelengths) > 0:
			wavelengths = append([]float64(nil), pc.Wavelengths...)
		case wavelengthSet == "design":
			samples := configWavelengthSamples(input.Configs, &configFlag)
			if len(samples) > 0 {
				wavelengths = wavelengths[:0]
				for _, s := range samples {
					wavelengths = append(wavelengths, s.Value)
					weights = append(weights, s.Weight)
				}
			}
		case wavelengthSet == "spectral":
			if input.Spectrum != nil {
				samples, err := spectral.SpectralSamples(input.Spectrum, 0)
				if err != nil {
					return nil, err
				}
				if len(samples) > 0 {
					wavelengths = wavelengths[:0]
					for _, s := range samples {
						wavelengths = append(wavelengths, s.Value)
					}
				}
			}
		case spectralMode:
			wavelengths = wavelengths[:0]
			for wl := 400.0; wl <= 700; wl += 10 {
				wavelengths = append(wavelengths, wl*1e-6)
			}
		default:
			if vals := configWavelengthValues(input.Configs, &configFlag); len(vals) > 0 {
				wavelengths = append([]float64(nil), vals...)
			}
		}
	}
	if len(weights) > 0 {
		optsPSF.WavelengthWeights = weights
	}

	results, err := psf.Compute(system, gc, fields, wavelengths, optsPSF)
	if err != nil {
		return nil, fmt.Errorf("psf: %w", err)
	}
	out := make([]graph.PSFField, 0, len(results))
	for _, r := range results {
		if r.Grid == nil {
			continue
		}
		index := r.FieldIndex
		if index >= 0 && index < len(kept) {
			index = kept[index]
		}
		g := r.Grid
		out = append(out, graph.PSFField{
			Index:         index,
			Angle:         r.FieldAngle,
			WavelengthMM:  r.Wavelength,
			SpectralCurve: r.SpectralCurve,
			Polarization:  r.Polarization,
			Strehl:        r.Strehl,
			FWHMX:         r.FWHMX,
			FWHMY:         r.FWHMY,
			AiryRadius:    r.AiryRadius,
			PeakValue:     r.PeakValue,
			Grid: graph.PSFGrid{
				NX: g.Spec.NX, NY: g.Spec.NY,
				X0: g.Spec.X0, Y0: g.Spec.Y0,
				DX: g.Spec.DX, DY: g.Spec.DY,
				Intensity: append([]float64(nil), g.Intensity...),
			},
		})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("psf produced no results")
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Index != out[j].Index {
			return out[i].Index < out[j].Index
		}
		if out[i].WavelengthMM != out[j].WavelengthMM {
			return out[i].WavelengthMM < out[j].WavelengthMM
		}
		return out[i].Polarization < out[j].Polarization
	})
	return out, nil
}
