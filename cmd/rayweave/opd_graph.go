package main

import (
	"fmt"
	"math"
	"os"

	"gopkg.in/yaml.v3"

	"github.com/onohiroki/rayweaver/internal/graph"
	"github.com/onohiroki/rayweaver/internal/types"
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
func existingWavefrontFiles(wr *types.WavefrontResult) ([]string, bool) {
	if wr == nil {
		return nil, false
	}
	seen := map[string]bool{}
	var paths []string
	for _, r := range wr.Fields {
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

func loadWavefrontFields(wr *types.WavefrontResult, paths []string) ([]graph.WavefrontField, error) {
	if len(paths) == 0 {
		if wr != nil {
			for _, r := range wr.Fields {
				if r.OutputFile != "" {
					paths = append(paths, r.OutputFile)
				}
			}
		}
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no wavefront map files: run analysis wavefront --yaml FILE first (the canonical wavefront result names the files) or pass --compute")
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
