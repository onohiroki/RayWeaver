package main

import (
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/onohiroki/rayweaver/internal/clispec"
	"github.com/onohiroki/rayweaver/internal/optimize"
	"github.com/onohiroki/rayweaver/internal/psf"
	"github.com/onohiroki/rayweaver/internal/spectral"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
	"github.com/onohiroki/rayweaver/internal/yamlstream"
)

// buildPSFOutput is the reusable PSF core behind `analysis psf`. argv holds
// the psf flags without the analysis/kind tokens; the caller writes or stores
// the returned document.
func buildPSFOutput(data []byte, argv []string) (types.Output, []types.PSFResult) {
	var rows []types.PSFResult
	fs := flag.NewFlagSet("analysis psf", flag.ExitOnError)
	flags := clispec.Bind(clispec.PSF, fs)
	if err := flags.Parse(argv); err != nil {
		errExitf("Error: %v", err)
	}
	configFlag := flags.String("config")
	fieldsFlag := flags.IntsString("fields")
	polFlag := flags.String("polarization")
	spectralFlag := flags.String("spectral")
	mtfSpectral := flags.String("mtf-spectral")
	mtfCombination := flags.String("mtf-combination")
	focusPlane := flags.String("focus-plane")
	yamlOut := flags.String("yaml")
	csvOut := flags.String("csv")
	refSurface := flags.Int("ref-surface")
	gridSize := flags.Int("psf-grid")
	halfWidth := flags.Float("psf-width")
	numRays := flags.Int("num-rays")
	psfWorkers := flags.Int("psf-workers")
	maxFreq := flags.Float("max-freq")
	convergeTol := flags.Float("converge-tol")
	bestFocus := flags.Bool("best-focus")

	input := parseFieldInput(data, "(for fields)")

	gc, _ := openGlass(&input, flags.String("glass-dir"), flags.Strings("glass-file")...)

	// Field definitions: the --config-selected position supplies its own
	// fields, then configs[0], then the top-level chief section — the same
	// resolution order as chief, vignette, asphere and list fields. The
	// back-focus solve below uses this same list.
	fields := resolveConfigFieldDefs(input, &configFlag)
	pupil, surfaces := prepareSelectedSurfaces(&input, configFlag, fields, effectiveReferenceWavelength(input.Chief), gc)
	system := types.System{Surfaces: surfaces, StopSurface: pupil.StopSurface, Pupil: &pupil}

	// Wavelengths: flag > psf.wavelengths > resolved set > spectral default
	// grid > selected config wavelengths > the system reference wavelength.
	// Resolved before the focus-plane solve so a white plane uses exactly the
	// wavelengths the PSF evaluates.
	var wavelengths []float64
	var wavelengthWeights []float64
	wavelengthSet := ""
	if input.PSF != nil {
		wavelengthSet = input.PSF.WavelengthSet
	}
	if flags.Set("wavelength-set") {
		wavelengthSet = flags.String("wavelength-set")
	}
	spectralMode := spectralFlag != "" ||
		(input.PSF != nil && (input.PSF.SpectralCurve != "" || len(input.PSF.SpectralEntries) > 0))
	if spectralMode && wavelengthSet == "design" {
		errExitf("Error: --spectral (SPD weighting) and --wavelength-set design are mutually exclusive")
	}
	switch {
	case len(flags.Floats("wavelengths")) > 0:
		wavelengths = flags.Floats("wavelengths")
		wavelengthSet = ""
	case input.PSF != nil && len(input.PSF.Wavelengths) > 0:
		wavelengths = input.PSF.Wavelengths
	case wavelengthSet == "design":
		samples := configWavelengthSamples(input.Configs, &configFlag)
		if len(samples) == 0 {
			errExitf("Error: psf.wavelength_set: design has no config wavelengths")
		}
		for _, s := range samples {
			wavelengths = append(wavelengths, s.Value)
			wavelengthWeights = append(wavelengthWeights, s.Weight)
		}
	case wavelengthSet == "spectral":
		samples, err := spectral.SpectralSamples(input.Spectrum, 0)
		if err != nil {
			errExitf("Error: %v", err)
		}
		for _, s := range samples {
			wavelengths = append(wavelengths, s.Value)
			wavelengthWeights = append(wavelengthWeights, s.Weight)
		}
	case wavelengthSet == "custom":
		errExitf("Error: psf.wavelength_set: custom needs --wavelengths or psf.wavelengths")
	case spectralMode:
		for wl := 400.0; wl <= 700; wl += 10 {
			wavelengths = append(wavelengths, wl*1e-6)
		}
	case len(configWavelengthValues(input.Configs, &configFlag)) > 0:
		// The PSF itself stays per-wavelength, but the white plane solve
		// uses the design table's weights by default.
		for _, s := range configWavelengthSamples(input.Configs, &configFlag) {
			wavelengths = append(wavelengths, s.Value)
			wavelengthWeights = append(wavelengthWeights, s.Weight)
		}
	default:
		wavelengths = []float64{effectiveReferenceWavelength(input.Chief)}
	}
	if spectralMode && len(wavelengthWeights) == 0 {
		curve := spectralFlag
		var entries []types.SpectralEntry
		if input.PSF != nil {
			if curve == "" {
				curve = input.PSF.SpectralCurve
			}
			entries = input.PSF.SpectralEntries
		}
		if curve == "" && input.Spectrum != nil {
			curve = input.Spectrum.Curve
			if len(entries) == 0 {
				entries = input.Spectrum.Entries
			}
		}
		wavelengthWeights = spdWeights(wavelengths, curve, entries)
	}

	// --focus-plane all: move the image plane to the single all-field
	// best-focus position — the uniform-weighted wavefront best focus, the same
	// solve the escape save applies — so the fixed-plane PSF/MTF is evaluated
	// at the plane the deliverable carries. The applied shift is reported on
	// stderr (stdout stays a clean pipeline document).
	polychromaticEval := wavelengthSet == "design" || spectralMode ||
		(wavelengthSet == "spectral" && input.Spectrum != nil)
	plane := strings.ToLower(strings.TrimSpace(focusPlane))
	if plane == "all" || plane == "white" {
		cfgIdx := 0
		if configFlag != "" {
			i, err := resolveConfig(input.Configs, flags.String("config"))
			if i < 0 {
				errExitf("Error: %s", err)
			}
			cfgIdx = i
		}
		var cfgWLs []types.WavelengthItem
		if len(input.Configs) > 0 {
			cfgWLs = input.Configs[cfgIdx].Wavelengths
		}
		cfgFields := fieldItemsFromDefs(fields)
		before := append([]types.Surface(nil), surfaces...)
		// Sample the back-focus solve with the same pupil grid the PSF/MTF is
		// evaluated at (CLI > YAML > psf.Compute's default); the solve's
		// coherent-peak objective is sampling-sensitive for aberrated fields.
		// Target surface, reference surface and wavelength come from the
		// document's optimization.back_focus_solve so `all` is the plane a
		// saved escape/optimize minimum carries — otherwise the shift reported
		// here is measured against a plane the deliverable never had.
		bfRays := numRays
		if input.PSF != nil {
			bfRays = intOrYAML(numRays, input.PSF.NumRays)
		}
		bfType := "wavefront"
		bf := &types.BackFocusSolveConfig{Enabled: true, Type: "wavefront", WeightType: "uniform",
			NumRays: effectivePSFNumRays(bfRays, polychromaticEval)}
		bf.Spectrum = input.Spectrum
		if src := backFocusSolveOf(&input); src != nil {
			bf.Surface = src.Surface
			bf.ReferenceSurface = src.ReferenceSurface
			bf.Wavelength = src.Wavelength
			bf.WavelengthSet = src.WavelengthSet
			bf.Objective = src.Objective
			bf.Wavelengths = src.Wavelengths
		}
		if plane == "white" {
			bfType = "white"
			// Evaluation always uses the wavefront objective: the document's
			// optimization.back_focus_solve.objective is an optimizer setting
			// (typically spot), not the evaluation plane definition.
			bf.Objective = "wavefront"
			if len(wavelengths) > 0 {
				samples := make([]types.WavelengthSample, len(wavelengths))
				for i, wl := range wavelengths {
					w := 1.0 / float64(len(wavelengths))
					if len(wavelengthWeights) == len(wavelengths) {
						w = wavelengthWeights[i]
					}
					samples[i] = types.WavelengthSample{Value: wl, Weight: w}
				}
				bf.WavelengthSet = "custom"
				bf.Wavelengths = samples
			}
		}
		if bf.Wavelength <= 0 {
			bf.Wavelength = effectiveReferenceWavelength(input.Chief)
		}
		optimize.ApplyBackFocusSolve(surfaces, bf, bfType, pupil.StopSurface,
			bf.Wavelength, cfgFields, cfgWLs, gc, chiefRayDefinition(input),
			&pupil)
		surface.Precompute(surfaces)
		system.Surfaces = surfaces
		fmt.Fprintf(os.Stderr, "focus-plane %s: image plane shifted by %.6f mm to the %s best focus\n",
			plane, maxThicknessDelta(before, surfaces), plane)
	}

	selected := selectedFieldIndices(fields, input.PSF, fieldsFlag)
	fields = applySelectedFields(fields, selected)
	if len(fields) == 0 {
		errExitf("Error: no fields to compute")
	}

	var polLabels []string
	switch {
	case polFlag != "":
		polLabels = parsePolLabels(polFlag)
	case input.PSF != nil && input.PSF.Polarization != "":
		polLabels = parsePolLabels(input.PSF.Polarization)
	default:
		polLabels = []string{string(types.PolRCP)}
	}

	var spectralEntries []types.SpectralEntry
	if input.PSF != nil {
		spectralEntries = input.PSF.SpectralEntries
	}
	var spectralCurve string
	if input.PSF != nil && input.PSF.SpectralCurve != "" {
		spectralCurve = input.PSF.SpectralCurve
	}
	if spectralFlag != "" {
		switch strings.ToUpper(strings.TrimSpace(spectralFlag)) {
		case "D65":
			spectralCurve = "D65"
		case "FLAT":
			spectralCurve = "FLAT"
		default:
			errExitf("Error: invalid --spectral %q (D65 | FLAT)", spectralFlag)
		}
	} else if wavelengthSet == "spectral" && spectralCurve == "" && len(spectralEntries) == 0 && input.Spectrum != nil {
		if len(input.Spectrum.Entries) > 0 {
			spectralEntries = input.Spectrum.Entries
		} else {
			switch strings.ToUpper(strings.TrimSpace(input.Spectrum.Curve)) {
			case "", "D65":
				spectralCurve = "D65"
			case "FLAT":
				spectralCurve = "FLAT"
			default:
				errExitf("Error: unsupported spectrum curve %q (D65 | FLAT | custom entries)", input.Spectrum.Curve)
			}
		}
	}

	opts := psf.Options{
		ReferenceSurface: refSurface,
		NumRays:          numRays,
		GridSize:         gridSize,
		HalfWidth:        halfWidth,
		Polarizations:    polLabels,
		Workers:          psfWorkers,
		SpectralCurve:    spectralCurve,
		SpectralEntries:  spectralEntries,
		Pupil:            &pupil,
		RayDefinition:    chiefRayDefinition(input),
	}
	if wavelengthSet == "design" {
		opts.WavelengthWeights = wavelengthWeights
	}
	if input.PSF != nil {
		opts.ReferenceSurface = intOrYAML(refSurface, input.PSF.ReferenceSurface)
		opts.GridSize = intOrYAML(gridSize, input.PSF.GridSize)
		opts.HalfWidth = floatOrYAML(halfWidth, input.PSF.HalfWidth)
		opts.NumRays = intOrYAML(numRays, input.PSF.NumRays)
		if opts.Workers <= 0 {
			opts.Workers = input.PSF.Workers
		}
		if opts.GridType == "" {
			opts.GridType = input.PSF.GridType
		}
		if !flags.Set("best-focus") {
			opts.BestFocus = input.PSF.BestFocus
		}
		opts.MTFCfg = input.PSF.MTFCfg
		if opts.ConvergeTol <= 0 {
			opts.ConvergeTol = input.PSF.ConvergeTol
		}
	}
	if bestFocus {
		opts.BestFocus = true
	}
	// Sampling-convergence labelling. The command default is ON; an explicit
	// --converge-check false disables it (CLI wins). `psf.converge_check: false`
	// in the input YAML also disables it; a YAML-absence keeps the default ON.
	cc, ccSet, err := flags.BoolString("converge-check")
	if err != nil {
		errExitf("Error: %s", err)
	}
	opts.ConvergeCheck = true
	if input.PSF != nil && !ccSet && input.PSF.ConvergeCheck != nil {
		opts.ConvergeCheck = *input.PSF.ConvergeCheck
	}
	if ccSet {
		opts.ConvergeCheck = cc
	}
	if convergeTol > 0 {
		opts.ConvergeTol = convergeTol
	}
	if maxFreq > 0 {
		if opts.MTFCfg == nil {
			opts.MTFCfg = &types.PSFMTFConfig{}
		}
		opts.MTFCfg.MaxFrequency = maxFreq
	}
	// MTF spectral configuration (CLI overrides YAML)
	if mtfSpectral != "" {
		if opts.MTFCfg == nil {
			opts.MTFCfg = &types.PSFMTFConfig{}
		}
		switch strings.ToUpper(strings.TrimSpace(mtfSpectral)) {
		case "D65":
			opts.MTFCfg.SpectralCurve = "D65"
		case "FLAT":
			opts.MTFCfg.SpectralCurve = "FLAT"
		default:
			errExitf("Error: invalid --mtf-spectral %q (D65 | FLAT)", mtfSpectral)
		}
	}
	if mtfCombination != "" {
		if opts.MTFCfg == nil {
			opts.MTFCfg = &types.PSFMTFConfig{}
		}
		opts.MTFCfg.CombinationMethod = strings.ToLower(strings.TrimSpace(mtfCombination))
	}

	// The summary output and CSV only read the intensity grid; the full
	// complex field planes are needed only for --yaml.
	opts.IntensityOnly = yamlOut == ""
	results, err := psf.Compute(system, gc, fields, wavelengths, opts)
	if err != nil {
		errExitf("Error: %v", err)
	}
	if len(results) == 0 {
		errExitf("Error: no PSF results computed (check fields/wavelengths/reference surface)")
	}
	if opts.MTFCfg != nil && len(opts.MTFCfg.Frequencies) > 0 {
		seen := map[string]bool{}
		for i := range results {
			warnMTFFrequencyOutOfRange("psf", results[i].MTF, opts.MTFCfg.Frequencies, seen)
		}
	}

	// Write the effective options back into the output's psf: section so the
	// pipeline reflects what was actually computed (flags override YAML).
	writeBackPSF(&input, wavelengths, selected, opts, flags.Set("best-focus"), wavelengthSet)

	output := types.Output{Input: input}
	withOutputMetadata(&output.Input, "psf", subcmdArgs())
	for i := range results {
		r := results[i]
		outFile := ""
		if yamlOut != "" {
			file := suffixFile(yamlOut, i)
			if err := writePSFYAML(file, &r); err != nil {
				errExitf("Error writing %s: %v", file, err)
			}
			outFile = file
		}
		if csvOut != "" {
			file := suffixFile(csvOut, i)
			if err := writePSFCSV(file, &r); err != nil {
				errExitf("Error writing %s: %v", file, err)
			}
		}
		wl := r.Wavelength
		if r.SpectralCurve != "" {
			wl = 0
		}
		rows = append(rows, types.PSFResult{
			FieldIndex:        r.FieldIndex,
			FieldAngle:        r.FieldAngle,
			Wavelength:        wl,
			Polarization:      r.Polarization,
			StrehlRatio:       r.Strehl,
			FWHMX:             r.FWHMX,
			FWHMY:             r.FWHMY,
			CentroidX:         r.CentroidX,
			CentroidY:         r.CentroidY,
			PeakValue:         r.PeakValue,
			PeakX:             r.PeakX,
			PeakY:             r.PeakY,
			EncircledEnergy50: r.Encircled50,
			AiryRadius:        r.AiryRadius,
			GridSize:          r.Grid.Spec.NX,
			Resolution:        r.Grid.Spec.DX,
			TotalRays:         r.Stats.Total,
			ValidRays:         r.Stats.Valid,
			Vignetted:         r.Stats.Missed,
			OutputFile:        outFile,
			SpectralCurve:     r.SpectralCurve,
			BestFocusShift:    r.BestFocusShift,
			Converged:         convergenceFlag(opts.ConvergeCheck, r.Converged),
			StrehlRelChange:   r.StrehlRelChange,
			CheckRays:         r.CheckRays,
			MTF:               psfMTFSummary(r.MTF),
		})
	}
	return output, rows
}

// selectedFieldIndices filters the chief fields by --fields (flag wins) or
// psf.fields, returning the kept global indices.
func selectedFieldIndices(fields []types.FieldDef, pc *types.PSFConfig, flagVal string) []int {
	spec := flagVal
	if spec == "" && pc != nil && len(pc.Fields) > 0 {
		spec = intsToCSV(pc.Fields)
	}
	var kept []int
	if spec == "" {
		for i := range fields {
			kept = append(kept, i)
		}
		return kept
	}
	keptSet := make(map[int]bool)
	for _, tok := range strings.Split(spec, ",") {
		idx, err := strconv.Atoi(strings.TrimSpace(tok))
		if err != nil || idx < 0 || idx >= len(fields) {
			errExitf("Error: invalid field index %q", tok)
		}
		if !keptSet[idx] {
			kept = append(kept, idx)
			keptSet[idx] = true
		}
	}
	return kept
}

// applySelectedFields narrows fields to the kept global indices.
func applySelectedFields(fields []types.FieldDef, kept []int) []types.FieldDef {
	out := make([]types.FieldDef, 0, len(kept))
	for _, idx := range kept {
		out = append(out, fields[idx])
	}
	return out
}

// convergenceFlag returns a *bool reporting the convergence verdict, or nil
// when the check was disabled (so `converged` stays absent from the output).
func convergenceFlag(checked, converged bool) *bool {
	if !checked {
		return nil
	}
	return &converged
}

// writeBackPSF stores the effective options into the output psf: section.
// maxThicknessDelta returns the largest signed thickness change between two
// surface lists (the back-focus solve changes exactly one surface's thickness).
func maxThicknessDelta(before, after []types.Surface) float64 {
	d := 0.0
	for i := range before {
		if i >= len(after) {
			break
		}
		delta := after[i].Thickness - before[i].Thickness
		if math.Abs(delta) > math.Abs(d) {
			d = delta
		}
	}
	return d
}

// effectivePSFNumRays resolves the effective pupil-grid ray count a psf
// computation uses (psf.Compute's monochromatic or polychromatic default when
// unset), so a back-focus solve run just before the evaluation samples the
// same grid.
func effectivePSFNumRays(n int, polychromatic bool) int {
	if n > 0 {
		return n
	}
	if polychromatic {
		return psf.DefaultPolychromaticNumRays
	}
	return psf.DefaultNumRays
}

// spdWeights samples an SPD on the given wavelength list (mm), weights each
// point by the trapezoidal Δλ and normalises. It is the white-focus weighting
// for the `--spectral` mode, independent of the PSF's Huygens evaluation.
func spdWeights(wavelengths []float64, curve string, entries []types.SpectralEntry) []float64 {
	if len(wavelengths) == 0 {
		return nil
	}
	var c *spectral.Curve
	if len(entries) > 0 {
		nm := make([]float64, len(entries))
		rel := make([]float64, len(entries))
		for i, e := range entries {
			nm[i] = e.Wavelength
			rel[i] = e.Relative
		}
		c = spectral.NewCurve(nm, rel)
	} else if strings.EqualFold(strings.TrimSpace(curve), "FLAT") {
		c = spectral.Flat(wavelengths[0]*1e6, wavelengths[len(wavelengths)-1]*1e6)
	} else {
		c = spectral.D65()
	}
	weights := make([]float64, len(wavelengths))
	var sum float64
	for i, wl := range wavelengths {
		d := 0.0
		switch {
		case len(wavelengths) == 1:
			d = 1
		case i == 0:
			d = (wavelengths[1] - wavelengths[0]) / 2
		case i == len(wavelengths)-1:
			d = (wavelengths[i] - wavelengths[i-1]) / 2
		default:
			d = (wavelengths[i+1] - wavelengths[i-1]) / 2
		}
		weights[i] = c.Weight(wl) * d
		sum += weights[i]
	}
	if sum <= 0 {
		return nil
	}
	for i := range weights {
		weights[i] /= sum
	}
	return weights
}

func writeBackPSF(input *types.Input, wavelengths []float64, selected []int, opts psf.Options, bestFocusSet bool, wavelengthSet string) {
	if input.PSF == nil {
		input.PSF = &types.PSFConfig{}
	}
	ps := input.PSF
	ps.ReferenceSurface = opts.ReferenceSurface
	ps.GridSize = opts.GridSize
	ps.HalfWidth = opts.HalfWidth
	ps.NumRays = opts.NumRays
	ps.Workers = opts.Workers
	ps.Polarization = strings.Join(opts.Polarizations, ",")
	ps.Wavelengths = wavelengths
	ps.WavelengthSet = wavelengthSet
	ps.Fields = selected
	ps.SpectralCurve = opts.SpectralCurve
	ps.SpectralEntries = opts.SpectralEntries
	// Only echo best_focus when the flag set it or the YAML requested it
	// (never inject the false default into every output).
	if bestFocusSet || opts.BestFocus {
		ps.BestFocus = opts.BestFocus
	}
	ps.GridType = opts.GridType
	// Convergence labelling defaults to ON for this command, so always reflect
	// the effective state (enables turning it off via --converge-check false).
	ps.ConvergeCheck = &opts.ConvergeCheck
	if opts.ConvergeTol > 0 {
		ps.ConvergeTol = opts.ConvergeTol
	}
	ps.MTFCfg = opts.MTFCfg
}

// psfMTFSummary returns a pipeline-light MTF summary (thresholds +
// user-evaluated frequencies only; the full curves go to --yaml files).
func psfMTFSummary(m *types.PSFMTFSummary) *types.PSFMTFSummary {
	if m == nil {
		return nil
	}
	s := &types.PSFMTFSummary{}
	s.Sagittal.Thresholds = m.Sagittal.Thresholds
	s.Sagittal.Evaluated = m.Sagittal.Evaluated
	s.Sagittal.Nyquist = m.Sagittal.Nyquist
	s.Tangential.Thresholds = m.Tangential.Thresholds
	s.Tangential.Evaluated = m.Tangential.Evaluated
	s.Tangential.Nyquist = m.Tangential.Nyquist
	s.SpectralCurve = m.SpectralCurve
	s.CombinationMethod = m.CombinationMethod
	s.WavelengthMTFs = m.WavelengthMTFs
	return s
}

// warnMTFFrequencyOutOfRange reports requested spatial frequencies the PSF
// grid cannot represent. Such a request is omitted from Evaluated (and reads
// as NaN downstream) instead of being silently clamped to a near-cutoff value.
func warnMTFFrequencyOutOfRange(cmd string, m *types.PSFMTFSummary, freqs []float64, seen map[string]bool) {
	if m == nil {
		return
	}
	nyq := math.Max(m.Sagittal.Nyquist, m.Tangential.Nyquist)
	if nyq <= 0 {
		return
	}
	for _, f := range freqs {
		if f <= nyq {
			continue
		}
		key := cmd + ":" + strconv.FormatFloat(f, 'g', 12, 64)
		if seen[key] {
			continue
		}
		seen[key] = true
		errOut("Warning: %s: requested spatial frequency %g cycles/mm exceeds the PSF grid's %.1f cycles/mm limit; it is reported as out of range (NaN). Raise --psf-grid / --num-rays or lower the requested frequency", cmd, f, nyq)
	}
}

func intsToCSV(v []int) string {
	parts := make([]string, len(v))
	for i, n := range v {
		parts[i] = strconv.Itoa(n)
	}
	return strings.Join(parts, ",")
}

func parseFloatList(s, what string) []float64 {
	var out []float64
	for _, tok := range strings.Split(s, ",") {
		v, err := strconv.ParseFloat(strings.TrimSpace(tok), 64)
		if err != nil {
			errExitf("Error: invalid %s %q", what, tok)
		}
		out = append(out, v)
	}
	return out
}

// parsePolLabels converts a --polarization flag value into label(s).
func parsePolLabels(s string) []string {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "LCP":
		return []string{string(types.PolLCP)}
	case "X":
		return []string{string(types.PolX)}
	case "Y":
		return []string{string(types.PolY)}
	case "RCP+LCP":
		return []string{string(types.PolRCPLCP)}
	default:
		return []string{string(types.PolRCP)}
	}
}

// suffixFile returns path with "_N" inserted before the extension.
func suffixFile(path string, idx int) string {
	ext := filepath.Ext(path)
	if ext == "" {
		return fmt.Sprintf("%s_%d", path, idx)
	}
	base := strings.TrimSuffix(path, ext)
	return fmt.Sprintf("%s_%d%s", base, idx, ext)
}

// psfYAMLFile is the full structured per-result output written by --yaml.
type psfYAMLFile struct {
	FieldIndex        int                   `yaml:"field_index"`
	FieldAngle        float64               `yaml:"field_angle"`
	Wavelength        float64               `yaml:"wavelength,omitempty"`
	Polarization      string                `yaml:"polarization"`
	SpectralCurve     string                `yaml:"spectral_curve,omitempty"`
	StrehlRatio       float64               `yaml:"strehl_ratio"`
	FWHM              [2]float64            `yaml:"fwhm"`
	Centroid          [2]float64            `yaml:"centroid"`
	Peak              [3]float64            `yaml:"peak"`
	EncircledEnergy50 float64               `yaml:"encircled_energy_50"`
	AiryRadius        float64               `yaml:"airy_radius"`
	ImageNA           float64               `yaml:"image_na"`
	SpotRMS           float64               `yaml:"spot_rms"`
	BestFocusShift    float64               `yaml:"best_focus_shift_mm,omitempty"`
	Transmittance     float64               `yaml:"transmittance,omitempty"`
	RawEnergy         float64               `yaml:"raw_energy,omitempty"`
	Grid              psfYAMLGrid           `yaml:"grid"`
	Intensity         []float64             `yaml:"intensity"`
	ExReal            []float64             `yaml:"ex_real,omitempty"`
	ExImag            []float64             `yaml:"ex_imag,omitempty"`
	EyReal            []float64             `yaml:"ey_real,omitempty"`
	EyImag            []float64             `yaml:"ey_imag,omitempty"`
	EzReal            []float64             `yaml:"ez_real,omitempty"`
	EzImag            []float64             `yaml:"ez_imag,omitempty"`
	EncircledEnergy   psfYAMLEnclosure      `yaml:"encircled_energy"`
	Wavefront         psfYAMLWavefront      `yaml:"wavefront"`
	Samples           psfYAMLSamples        `yaml:"samples"`
	MTF               *types.PSFMTFSummary  `yaml:"mtf,omitempty"`
	Contributions     []psfYAMLContribution `yaml:"wavelength_contributions,omitempty"`
}

type psfYAMLGrid struct {
	NX int     `yaml:"nx"`
	NY int     `yaml:"ny"`
	X0 float64 `yaml:"x0"`
	Y0 float64 `yaml:"y0"`
	DX float64 `yaml:"dx"`
	DY float64 `yaml:"dy"`
}

type psfYAMLEnclosure struct {
	Radius   []float64 `yaml:"radius"`
	Fraction []float64 `yaml:"fraction"`
}

type psfYAMLWavefront struct {
	RMSOPD float64 `yaml:"rms_opd"`
	PVOPD  float64 `yaml:"pv_opd"`
}

type psfYAMLSamples struct {
	Total  int `yaml:"total"`
	Valid  int `yaml:"valid"`
	Missed int `yaml:"missed"`
}

type psfYAMLContribution struct {
	Wavelength     float64              `yaml:"wavelength"`
	SpectralWeight float64              `yaml:"spectral_weight"`
	Transmittance  float64              `yaml:"transmittance,omitempty"`
	PSFEnergy      float64              `yaml:"psf_energy"`
	Centroid       [2]float64           `yaml:"centroid"`
	Grid           psfYAMLGrid          `yaml:"grid"`
	Intensity      []float64            `yaml:"intensity"`
	MTF            *types.PSFMTFSummary `yaml:"mtf,omitempty"`
}

func writePSFYAML(path string, r *psf.Result) error {
	g := r.Grid
	n := len(g.Intensity)
	exR := make([]float64, n)
	exI := make([]float64, n)
	eyR := make([]float64, n)
	eyI := make([]float64, n)
	ezR := make([]float64, n)
	ezI := make([]float64, n)
	for i := range g.Intensity {
		exR[i], exI[i] = real(g.Ex[i]), imag(g.Ex[i])
		eyR[i], eyI[i] = real(g.Ey[i]), imag(g.Ey[i])
		ezR[i], ezI[i] = real(g.Ez[i]), imag(g.Ez[i])
	}

	const eePoints = 64
	half := math.Max(math.Abs(g.Spec.X0), math.Abs(g.Spec.Y0))
	if half <= 0 {
		half = 1
	}
	eeR := make([]float64, eePoints)
	eeF := make([]float64, eePoints)
	cx, cy := g.Centroid()
	for k := 0; k < eePoints; k++ {
		rad := half * float64(k+1) / float64(eePoints)
		eeR[k] = rad
		eeF[k] = g.EncircledEnergy(cx, cy, rad)
	}

	wl := r.Wavelength
	if r.SpectralCurve != "" {
		wl = 0
	}
	out := psfYAMLFile{
		FieldIndex:        r.FieldIndex,
		FieldAngle:        r.FieldAngle,
		Wavelength:        wl,
		Polarization:      r.Polarization,
		SpectralCurve:     r.SpectralCurve,
		StrehlRatio:       r.Strehl,
		FWHM:              [2]float64{r.FWHMX, r.FWHMY},
		Centroid:          [2]float64{r.CentroidX, r.CentroidY},
		Peak:              [3]float64{r.PeakValue, r.PeakX, r.PeakY},
		EncircledEnergy50: r.Encircled50,
		AiryRadius:        r.AiryRadius,
		ImageNA:           r.ImageNA,
		SpotRMS:           r.SpotRMS,
		BestFocusShift:    r.BestFocusShift,
		Transmittance:     r.Transmittance,
		RawEnergy:         r.RawIntensitySum,
		Grid: psfYAMLGrid{
			NX: g.Spec.NX, NY: g.Spec.NY,
			X0: g.Spec.X0, Y0: g.Spec.Y0,
			DX: g.Spec.DX, DY: g.Spec.DY,
		},
		Intensity: g.Intensity,
		ExReal:    exR, ExImag: exI,
		EyReal: eyR, EyImag: eyI,
		EzReal: ezR, EzImag: ezI,
		EncircledEnergy: psfYAMLEnclosure{Radius: eeR, Fraction: eeF},
		Wavefront: psfYAMLWavefront{
			RMSOPD: r.RMSOPD,
			PVOPD:  r.PVOPD,
		},
		Samples: psfYAMLSamples{
			Total:  r.Stats.Total,
			Valid:  r.Stats.Valid,
			Missed: r.Stats.Missed,
		},
		MTF:           r.MTF,
		Contributions: contributionsToYAML(r.Contributions),
	}
	data, err := yamlstream.MarshalWithOptions(&out, yamlstream.Options{StreamFloatSlices: true})
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func contributionsToYAML(cs []psf.WavelengthContribution) []psfYAMLContribution {
	if len(cs) == 0 {
		return nil
	}
	out := make([]psfYAMLContribution, len(cs))
	for i, c := range cs {
		out[i] = psfYAMLContribution{
			Wavelength:     c.Wavelength,
			SpectralWeight: c.SpectralWeight,
			Transmittance:  c.Transmittance,
			PSFEnergy:      c.PSFEnergy,
			Centroid:       [2]float64{c.CentroidX, c.CentroidY},
			Grid: psfYAMLGrid{
				NX: c.Grid.Spec.NX, NY: c.Grid.Spec.NY,
				X0: c.Grid.Spec.X0, Y0: c.Grid.Spec.Y0,
				DX: c.Grid.Spec.DX, DY: c.Grid.Spec.DY,
			},
			Intensity: c.Grid.Intensity,
			MTF:       c.MTF,
		}
	}
	return out
}

func writePSFCSV(path string, r *psf.Result) error {
	g := r.Grid
	var b strings.Builder
	b.WriteString("x,y,intensity\n")
	// A blank line between rows marks each scan line for gnuplot pm3d.
	for j := 0; j < g.Spec.NY; j++ {
		for i := 0; i < g.Spec.NX; i++ {
			x := g.Spec.X0 + (float64(i)+0.5)*g.Spec.DX
			y := g.Spec.Y0 + (float64(j)+0.5)*g.Spec.DY
			fmt.Fprintf(&b, "%.9g,%.9g,%.9g\n", x, y, g.Intensity[j*g.Spec.NX+i])
		}
		b.WriteString("\n")
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}
