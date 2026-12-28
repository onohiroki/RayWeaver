package main

import (
	"fmt"
	"math"
	"os"

	"gopkg.in/yaml.v3"

	"github.com/onohiroki/rayweaver/internal/graph"
	"github.com/onohiroki/rayweaver/internal/types"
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
func existingPSFFiles(rows []types.PSFResult) ([]string, bool) {
	seen := map[string]bool{}
	var paths []string
	for _, r := range rows {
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
func loadPSFFields(rows []types.PSFResult, paths []string) ([]graph.PSFField, error) {
	if len(paths) == 0 {
		for _, r := range rows {
			if r.OutputFile != "" {
				paths = append(paths, r.OutputFile)
			}
		}
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no PSF grid files: run analysis psf --yaml FILE first (the canonical psf result names the files) or pass --compute")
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
