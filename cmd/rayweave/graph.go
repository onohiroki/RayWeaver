package main

import (
	"flag"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/hiroki/rayweaver/internal/chief"
	"github.com/hiroki/rayweaver/internal/clispec"
	"github.com/hiroki/rayweaver/internal/graph"
	"github.com/hiroki/rayweaver/internal/graph/ggrender"
	"github.com/hiroki/rayweaver/internal/psf"
	"github.com/hiroki/rayweaver/internal/spectral"
	"github.com/hiroki/rayweaver/internal/surface"
	"github.com/hiroki/rayweaver/internal/svgmeta"
	"github.com/hiroki/rayweaver/internal/types"
)

// runGraph draws one graph sheet. The kind comes from the sub-sub-command
// (`graph spot`, `graph mtf`, ...); the flags are the shared graph table.
func runGraph(data []byte, kindArg string, svgComments []string) {
	output := parseYAML[types.Output](data)

	fs := flag.NewFlagSet("graph "+kindArg, flag.ExitOnError)
	opts := clispec.Bind(clispec.Graph, fs)
	if err := opts.Parse(os.Args[3:]); err != nil {
		errExitf("Error: %v", err)
	}

	kind, err := graph.ParseKind(kindArg)
	if err != nil {
		errExitf("Error: %v", err)
	}
	if w := opts.Float("width"); w != 0 && w < 480 {
		errExitf("Error: --width must be at least 480 pixels (got %g)", w)
	}
	if kind != graph.KindMTF && opts.Set("mtf-file") {
		errOut("Warning: --mtf-file is only used by 'graph mtf'; ignored")
	}
	if kind != graph.KindLongitudinal && opts.Set("field-samples") {
		errOut("Warning: --field-samples is only used by 'graph longitudinal'; ignored")
	}
	if kind == graph.KindLongitudinal && opts.Set("field-samples") && opts.Int("field-samples") < 2 {
		errExitf("Error: --field-samples must be at least 2")
	}
	yAxis := strings.ToLower(strings.TrimSpace(opts.String("y-axis")))
	fieldAxis := graph.FieldAxisAuto
	switch yAxis {
	case "", "auto":
	case "image-height":
		fieldAxis = graph.FieldAxisImageHeight
	case "field-angle":
		fieldAxis = graph.FieldAxisFieldAngle
	default:
		errExitf("Error: --y-axis must be auto, image-height or field-angle (got %q)", opts.String("y-axis"))
	}
	if kind != graph.KindLongitudinal && opts.Set("y-axis") {
		errOut("Warning: --y-axis is only used by 'graph longitudinal'; ignored")
	}

	// --config selects the document config whose chief_rays / surfaces are
	// used. Graphs are single-config: one sheet describes one optical system.
	indices, _, warnings, err := configTargets(output.Configs, opts.String("config"), false, nil, 0, "--config")
	if err != nil {
		errExitf("Error: %v", err)
	}
	for _, w := range warnings {
		errOut("Warning: %s", w)
	}
	idx := indices[0]

	// The graph command is a pipeline stage: it draws the data already in the
	// document, and only when that data is missing does it run the analysis
	// that produces it. The computed document is what stdout (with -o) and the
	// embedded SVG then carry.
	wanted := opts.Ints("fields")
	autoComputed := false
	needsChief := kind != graph.KindMTF && kind != graph.KindSpot && !hasChiefGraphData(output, idx, kind, wanted)
	if needsChief {
		errOut("Warning: %s data missing; computing it with chief from the document", kind)
		if err := autoComputeChief(&output, kind, idx, opts); err != nil {
			errExitf("Error: automatic chief: %v", err)
		}
		autoComputed = true
	}

	gopts := graph.Options{
		Width:     int(opts.Float("width")),
		FieldAxis: fieldAxis,
	}
	if output.Chief != nil {
		gopts.WavelengthMM = output.Chief.ReferenceWavelength
		if gopts.WavelengthMM == 0 && len(output.Chief.Wavelengths) > 0 {
			gopts.WavelengthMM = output.Chief.Wavelengths[0].Value
		}
		if output.Chief.Aperture != nil {
			gopts.FNumber = output.Chief.Aperture.FNumber
		}
	}
	if output.ParaxialResult != nil && output.ParaxialResult.ImageSpaceFNumber > 0 {
		gopts.FNumber = output.ParaxialResult.ImageSpaceFNumber
	}

	var g *graph.Graph
	switch kind {
	case graph.KindSpot:
		if output.SpotResult == nil {
			errOut("Warning: spot_result missing; computing per-wavelength spot grids with spot")
			output.SpotResult, err = computeSpotResult(&output, idx, opts)
			if err != nil {
				errExitf("Error: automatic spot: %v", err)
			}
			autoComputed = true
		}
		spotResult := output.SpotResult
		if opts.Set("fields") {
			spotResult, err = filterSpotResult(spotResult, opts.Ints("fields"))
			if err != nil {
				errExitf("Error: %v", err)
			}
		}
		g, err = graph.SpotFromResult(spotResult, gopts)
		if err != nil {
			errExitf("Error: %v", err)
		}
	case graph.KindTransverse, graph.KindLongitudinal:
		fields, err := graphFieldsForConfig(output, idx, opts.Ints("fields"), opts.String("config") != "", autoComputed)
		if err != nil {
			errExitf("Error: %v", err)
		}
		if kind == graph.KindLongitudinal {
			fields, err = longitudinalFieldsForGraph(fields, output, idx, opts, &gopts)
			if err != nil {
				errExitf("Error: %v", err)
			}
			g, err = graph.Longitudinal(fields, output.ParaxialResult, gopts)
		} else {
			g, err = graph.Transverse(fields, gopts)
		}
		if err != nil {
			errExitf("Error: %v", err)
		}
	case graph.KindMTF:
		explicit := opts.Strings("mtf-file")
		var mtf []graph.MTFField
		if len(explicit) > 0 {
			mtf, err = loadMTFFields(output, explicit)
		} else if paths, ok := existingMTFFiles(output); ok {
			mtf, err = loadMTFFields(output, paths)
		} else {
			errOut("Warning: no MTF files; computing MTF from the document with psf (curves stay in memory)")
			mtf, err = autoComputeMTF(output, opts)
		}
		if err != nil {
			errExitf("Error: %v", err)
		}
		mtf, err = filterMTFFields(mtf, opts.Ints("fields"))
		if err != nil {
			errExitf("Error: %v", err)
		}
		g, err = graph.MTF(mtf, gopts)
		if err != nil {
			errExitf("Error: %v", err)
		}
	}

	if g.Meta == nil {
		g.Meta = map[string]string{}
	}
	if opts.Set("fields") {
		g.Meta["fields"] = opts.IntsString("fields")
	}
	if opts.String("config") != "" {
		g.Meta["config"] = opts.String("config")
	}

	if autoComputed {
		withOutputMetadata(&output.Input, "graph "+string(kind), subcmdArgs())
	}
	outYAML, err := yamlMarshal(output)
	if err != nil {
		errExitf("Error marshaling output YAML: %v", err)
	}
	source := data
	if autoComputed {
		source = outYAML
	}

	outPath := opts.String("output")
	isPNG := outPath != "" && strings.HasSuffix(strings.ToLower(outPath), ".png")
	isStdoutSVG := outPath == ""

	embed := isStdoutSVG
	if !isStdoutSVG && !isPNG {
		embed = opts.Bool("embed-document")
	}
	if isPNG && opts.Given("embed-document") && opts.Bool("embed-document") {
		errOut("Warning: --embed-document ignored: PNG cannot carry the embedded document")
	}

	meta := svgmeta.PlotMeta{}
	if embed && !isPNG {
		createdAt := ""
		if output.Metadata != nil {
			createdAt = output.Metadata.CreatedAt
		}
		meta = svgmeta.PlotMeta{
			SchemaVersion:   1,
			CreatedAt:       createdAt,
			RayweaveVersion: Version,
			Attrs:           map[string]string{},
		}
		if Version == "" {
			meta.RayweaveVersion = "dev"
		}
		for k, v := range g.Meta {
			meta.Attrs[k] = v
		}
	}

	if isPNG {
		pngData, err := ggrender.PNG(g, opts.Float("scale"))
		if err != nil {
			errExitf("Error rendering PNG: %v", err)
		}
		if err := os.WriteFile(outPath, pngData, 0644); err != nil {
			errExitf("Error writing PNG: %v", err)
		}
		os.Stdout.Write(outYAML)
		return
	}

	svg, err := ggrender.SVG(ggrender.Input{
		Graph: g, Source: source, Comments: svgComments, Meta: meta, Embed: embed,
	})
	if err != nil {
		errExitf("Error rendering SVG: %v", err)
	}
	if outPath != "" {
		if err := os.WriteFile(outPath, []byte(svg), 0644); err != nil {
			errExitf("Error writing SVG: %v", err)
		}
		os.Stdout.Write(outYAML)
		return
	}
	os.Stdout.Write([]byte(svg))
}

// graphFieldsForConfig returns the selected chief fields for one config. A
// document made by `chief --all-configs` uses its per-config copy; a legacy
// single-config document falls back to the top-level chief_rays. configGiven
// only controls the warning: without per-config rays, --config cannot change
// whose rays are drawn.
func graphFieldsForConfig(output types.Output, idx int, wanted []int, configGiven, autoComputed bool) ([]graph.Field, error) {
	perConfig := hasPerConfigRays(output.Configs)
	if configGiven && !autoComputed && !perConfig && len(output.Configs) > 1 {
		// No per-config rays: the top-level copy describes only one position.
		// Say so rather than silently drawing the same fields for every config.
		errOut("Warning: this document carries only top-level chief_rays; --config selects the drawn system but the rays describe one position (run chief --all-configs)")
	}
	_, chiefRays := plotPanelRays(output, idx, false, perConfig)
	if len(chiefRays) == 0 {
		if perConfig {
			return nil, fmt.Errorf("config %q has no chief_rays (run chief --all-configs; add --ray-fan for fan graphs)", configLabel(output.Configs, idx))
		}
		return nil, fmt.Errorf("no chief_rays to draw (run chief; add --ray-fan for fan graphs)")
	}
	return graph.SelectFields(chiefRays, wanted)
}

// mtfYAML is the subset of the `psf --yaml` file the MTF graph needs.
type mtfYAML struct {
	FieldIndex    int                  `yaml:"field_index"`
	FieldAngle    float64              `yaml:"field_angle"`
	Wavelength    float64              `yaml:"wavelength"`
	SpectralCurve string               `yaml:"spectral_curve"`
	Polarization  string               `yaml:"polarization"`
	MTF           *types.PSFMTFSummary `yaml:"mtf"`
}

// loadMTFFields resolves the full MTF curves. The pipeline document only
// carries thresholds, so the curves come from the per-result files written by
// `psf --yaml`; psf_results[].output_file names them unless --mtf-file is
// given explicitly.
func loadMTFFields(output types.Output, paths []string) ([]graph.MTFField, error) {
	if len(paths) == 0 {
		seen := map[string]bool{}
		for _, r := range output.PsfResults {
			if r.OutputFile == "" || seen[r.OutputFile] {
				continue
			}
			seen[r.OutputFile] = true
			paths = append(paths, r.OutputFile)
		}
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no MTF curve files: run psf --yaml FILE first (psf_results[].output_file then names them) or pass --mtf-file FILE")
	}

	var out []graph.MTFField
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", path, err)
		}
		var m mtfYAML
		if err := yaml.Unmarshal(data, &m); err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
		if m.MTF == nil {
			return nil, fmt.Errorf("%s has no mtf section (is it a psf --yaml file?)", path)
		}
		out = append(out, graph.MTFField{
			Index:         m.FieldIndex,
			Angle:         m.FieldAngle,
			WavelengthMM:  m.Wavelength,
			SpectralCurve: m.SpectralCurve,
			Polarization:  m.Polarization,
			Summary:       *m.MTF,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Index != out[j].Index {
			return out[i].Index < out[j].Index
		}
		return out[i].WavelengthMM < out[j].WavelengthMM
	})
	return out, nil
}

// filterMTFFields applies --fields to the loaded MTF results. Unlike the chief
// arrays these are keyed by field_index, which psf --yaml records.
func filterMTFFields(fields []graph.MTFField, wanted []int) ([]graph.MTFField, error) {
	if len(wanted) == 0 {
		return fields, nil
	}
	want := make(map[int]bool, len(wanted))
	for _, i := range wanted {
		want[i] = true
	}
	out := make([]graph.MTFField, 0, len(fields))
	for _, f := range fields {
		if want[f.Index] {
			out = append(out, f)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("--fields selected no MTF results (loaded field indexes %s)", mtfIndexes(fields))
	}
	return out, nil
}

func mtfIndexes(fields []graph.MTFField) string {
	seen := map[int]bool{}
	var idx []int
	for _, f := range fields {
		if !seen[f.Index] {
			seen[f.Index] = true
			idx = append(idx, f.Index)
		}
	}
	return fmt.Sprint(idx)
}

// hasChiefGraphData reports whether the selected config already carries the
// data the graph kind needs. An invalid --fields index is left for the later
// selection to report; it must not trigger a needless chief run.
func hasChiefGraphData(output types.Output, idx int, kind graph.Kind, wanted []int) bool {
	_, rays := plotPanelRays(output, idx, false, hasPerConfigRays(output.Configs))
	if len(rays) == 0 {
		return false
	}
	for _, i := range wanted {
		if i < 0 || i >= len(rays) {
			return true
		}
	}
	fields, err := graph.SelectFields(rays, wanted)
	if err != nil || len(fields) == 0 {
		return true
	}
	for _, f := range fields {
		switch kind {
		case graph.KindSpot:
			if !hasImagePoints(f.Chief.GridPoints) {
				return false
			}
		case graph.KindTransverse:
			if !hasFanData(f.Chief.RayFan, false) {
				return false
			}
		case graph.KindLongitudinal:
			if !hasFanData(f.Chief.RayFan, true) {
				return false
			}
		}
	}
	return true
}

func hasImagePoints(points []types.GridPoint) bool {
	for _, p := range points {
		if p.ImageX != nil && p.ImageY != nil {
			return true
		}
	}
	return false
}

func hasFanData(fan *types.RayFan, both bool) bool {
	if fan == nil {
		return false
	}
	if both {
		return len(fan.Meridional) > 0 && len(fan.Sagittal) > 0
	}
	return len(fan.Meridional) > 0 || len(fan.Sagittal) > 0 || len(fan.Rotated) > 0
}

// autoComputeChief runs the same chief core the chief command uses, for the
// selected config, and stores the result in the document. The fan (and the
// pupil grid) are kept so a later graph of another kind can reuse them.
func autoComputeChief(output *types.Output, kind graph.Kind, idx int, opts *clispec.Options) error {
	configFlag := opts.String("config")
	fields := resolveConfigFieldDefs(output.Input, &configFlag)
	if len(fields) == 0 {
		return fmt.Errorf("no fields resolved from the document")
	}
	rays, err := computeChiefRays(output, idx, opts, fields, kind != graph.KindSpot, true)
	if err != nil {
		return err
	}
	perConfig := hasPerConfigRays(output.Configs)
	if perConfig {
		output.Configs[idx].ChiefRays = rays
	}
	if idx == 0 || !perConfig {
		output.ChiefRays = rays
	}
	output.Chief.DumpMap = true
	return nil
}

// computeChiefRays is the graph-side chief core: it prepares the selected
// config's pupil and surfaces, runs the same grid/fan kernel as `chief`, and
// converts the results to pipeline ChiefRayResults. It is used both to fill
// missing document data and to trace temporary field-angle samples (which are
// kept in memory and do not rewrite the document's fields).
func computeChiefRays(output *types.Output, idx int, opts *clispec.Options, fields []types.FieldDef, withFan, dumpMap bool) ([]types.ChiefRayResult, error) {
	input := &output.Input
	if input.Chief == nil {
		return nil, fmt.Errorf("a 'chief' section is required to compute the missing data")
	}
	if len(output.Configs) == 0 {
		return nil, fmt.Errorf("no configs to compute")
	}
	gc, _ := openGlass(input, "")
	wavelength := effectiveReferenceWavelength(input.Chief)
	input.Chief.ReferenceWavelength = wavelength

	cfg := &output.Configs[idx]
	pupil := prepareConfigPupil(input, cfg, fields, wavelength, gc)
	surface.Precompute(cfg.Surfaces)
	system := types.System{Surfaces: cfg.Surfaces, StopSurface: pupil.StopSurface, Pupil: &pupil}

	pol := types.NewCircularJones(true)
	if input.Rays != nil {
		pol = input.Rays.Polarization
	}
	samples := spectral.DesignSamples(cfg.Wavelengths)
	switch strings.ToLower(strings.TrimSpace(input.Chief.WavelengthSet)) {
	case "", spectral.ModeDesign:
		// design samples, already built.
	case spectral.ModeSpectral:
		list, err := spectral.SpectralSamples(input.Spectrum, 0)
		if err != nil {
			return nil, err
		}
		samples = list
	case spectral.ModeCustom:
		list, err := spectral.CustomSamples(input.Chief.Wavelengths)
		if err != nil {
			return nil, err
		}
		samples = list
	default:
		return nil, fmt.Errorf("unknown chief.wavelength_set %q", input.Chief.WavelengthSet)
	}
	wavelengths := make([]float64, len(samples))
	for i, s := range samples {
		wavelengths[i] = s.Value
	}

	numRays := input.Chief.NumRays
	if numRays <= 0 {
		numRays = 512
	}
	var fanCfg *types.RayFanConfig
	if withFan {
		fanCfg = resolveRayFanConfig(true, "", nil)
	}

	results := chief.DetermineChiefRaysGridMode(
		system, fields, input.Chief.ReferenceSurface, numRays,
		gc, pol, wavelength, dumpMap, input.Chief.GridType,
		input.Chief.PassThrough, fanCfg, wavelengths, &pupil,
		input.Chief.NumRings, input.Chief.NumSpokes,
		input.Chief.ChiefRayDefinition,
	)
	if len(results) == 0 {
		return nil, fmt.Errorf("chief produced no fields (check chief.pupil / chief.aperture)")
	}
	if err := chief.CheckFieldResolution("", results); err != nil {
		return nil, err
	}
	for _, w := range chief.FieldResolutionWarnings("", results) {
		errOut("Warning: %s", w)
	}

	rays := make([]types.ChiefRayResult, len(results))
	for i, res := range results {
		white, lateral := chief.SummarizeWavelengths(res.Wavelengths, samples, wavelength)
		cr := types.ChiefRayResult{
			WhiteSpotStats:      white,
			LateralColor:        lateral,
			FieldAngle:          res.FieldAngle,
			ChiefRay:            res.ChiefRay,
			ImageHeight:         res.ImageHeight,
			EntrancePupil:       res.EntrancePupil,
			ExitPupil:           res.ExitPupil,
			SpotStats:           res.SpotStats,
			PrescribedTotal:     res.PrescribedTotal,
			PrescribedTraced:    res.PrescribedTraced,
			RayFan:              res.RayFan,
			Wavelengths:         res.Wavelengths,
			PupilProbe:          res.ProbeOK,
			PupilProbeZ:         res.ProbeZ,
			EffectiveVignetting: res.EffectiveVignetting,
		}
		if len(res.GridPoints) > 0 {
			cr.GridPoints = res.GridPoints
		}
		rays[i] = cr
	}
	input.Chief.NumRays = numRays
	return rays, nil
}

// fieldSamplingPlan is the field-angle sampling rule: a single field is
// centre-only (nothing to draw), two to four fields are resampled to 11 angles
// (0..max), five or more are used as supplied, and an explicit --field-samples
// forces that count.
func fieldSamplingPlan(n int, explicit bool, requested int) (sample bool, count int) {
	if explicit {
		if requested < 2 {
			return false, 0
		}
		return true, requested
	}
	if n >= 2 && n < 5 {
		return true, 11
	}
	return false, 0
}

// longitudinalFieldsForGraph applies the field-angle sampling rule to the
// longitudinal sheet when its vertical axis is the field angle (the fields
// have no image height). One field is centre-only, so the field panels stay
// empty. Two to four fields are resampled to 11 equally spaced angles including
// 0 and the maximum; five or more are drawn as supplied. An explicit
// --field-samples N forces N samples (including max) even with five or more.
func longitudinalFieldsForGraph(fields []graph.Field, output types.Output, idx int, opts *clispec.Options, gopts *graph.Options) ([]graph.Field, error) {
	switch gopts.FieldAxis {
	case graph.FieldAxisImageHeight:
		if opts.Set("field-samples") {
			errOut("Warning: --field-samples ignored: the vertical axis is image height")
		}
		if !graph.HasImageHeight(fields) {
			errOut("Warning: --y-axis image-height but the fields have no image height")
		}
		return fields, nil
	case graph.FieldAxisAuto:
		if graph.HasImageHeight(fields) {
			if opts.Set("field-samples") {
				errOut("Warning: --field-samples ignored: the vertical axis is image height")
			}
			return fields, nil
		}
		gopts.FieldAxis = graph.FieldAxisFieldAngle
	case graph.FieldAxisFieldAngle:
		// Forced field-angle axis; sampling may apply below.
	}

	n := len(fields)
	explicit := opts.Set("field-samples")
	if explicit && opts.Int("field-samples") < 2 {
		return nil, fmt.Errorf("--field-samples must be at least 2")
	}
	sample, count := fieldSamplingPlan(n, explicit, opts.Int("field-samples"))
	if !sample {
		return fields, nil
	}

	maxAngle := 0.0
	for _, f := range fields {
		maxAngle = math.Max(maxAngle, math.Abs(f.Chief.FieldAngle))
	}
	if maxAngle <= 0 {
		return fields, nil
	}

	defs := make([]types.FieldDef, count)
	for i := range defs {
		defs[i] = types.FieldDef{Angle: maxAngle * float64(i) / float64(count-1)}
	}
	errOut("Warning: sampling %d field angles from 0 to %.3g deg for the field-angle axis (in memory)", count, maxAngle)
	rays, err := computeChiefRays(&output, idx, opts, defs, true, false)
	if err != nil {
		return nil, fmt.Errorf("sample %d field angles: %w", count, err)
	}
	sampled := make([]graph.Field, len(rays))
	for i := range rays {
		sampled[i] = graph.Field{Index: i, Chief: rays[i]}
	}
	return sampled, nil
}

// existingMTFFiles returns the psf --yaml files named by the document when all
// of them exist. A recorded path that has been moved is treated as missing data
// and the MTF is recomputed rather than failing the graph.
func existingMTFFiles(output types.Output) ([]string, bool) {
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

// autoComputeMTF runs psf for the selected fields and returns its MTF curves.
// The curves stay in memory: unlike psf --yaml, graph mtf does not write
// per-result files, so the pipeline document keeps its original sections.
func autoComputeMTF(output types.Output, opts *clispec.Options) ([]graph.MTFField, error) {
	input := output.Input
	if input.Chief == nil {
		return nil, fmt.Errorf("a 'chief' section is required to compute MTF")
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
		return nil, fmt.Errorf("no fields selected for MTF")
	}
	wavelength := effectiveReferenceWavelength(input.Chief)
	pupil, surfaces := prepareSelectedSurfaces(&input, configFlag, allFields, wavelength, gc)
	system := types.System{Surfaces: surfaces, StopSurface: pupil.StopSurface, Pupil: &pupil}

	wavelengths := []float64{wavelength}
	optsPSF := psf.Options{
		NumRays:       400,
		GridSize:      64,
		Pupil:         &pupil,
		RayDefinition: chiefRayDefinition(input),
	}
	if input.PSF != nil {
		if input.PSF.MTFCfg != nil {
			cfg := *input.PSF.MTFCfg
			optsPSF.MTFCfg = &cfg
		}
		optsPSF.GridType = input.PSF.GridType
		optsPSF.ReferenceSurface = input.PSF.ReferenceSurface
		optsPSF.Workers = input.PSF.Workers
		if input.PSF.Polarization != "" {
			optsPSF.Polarizations = parsePolLabels(input.PSF.Polarization)
		}
		if input.PSF.NumRays > 0 {
			optsPSF.NumRays = input.PSF.NumRays
		}
		if input.PSF.GridSize > 0 {
			optsPSF.GridSize = input.PSF.GridSize
		}
		if input.PSF.HalfWidth > 0 {
			optsPSF.HalfWidth = input.PSF.HalfWidth
		}
		if len(input.PSF.Wavelengths) > 0 {
			wavelengths = append([]float64(nil), input.PSF.Wavelengths...)
		} else if input.PSF.WavelengthSet == "design" {
			if vals := configWavelengthValues(input.Configs, &configFlag); len(vals) > 0 {
				wavelengths = vals
			}
		}
	}
	// The PSF grid's Nyquist frequency can be thousands of cycles/mm and make
	// the sheet unreadable. 200 c/mm is the demo/report default; a document's
	// psf.mtf_config.max_frequency still wins.
	if optsPSF.MTFCfg == nil {
		optsPSF.MTFCfg = &types.PSFMTFConfig{}
	}
	if optsPSF.MTFCfg.MaxFrequency <= 0 {
		optsPSF.MTFCfg.MaxFrequency = 200
	}

	results, err := psf.Compute(system, gc, fields, wavelengths, optsPSF)
	if err != nil {
		return nil, fmt.Errorf("psf: %w", err)
	}
	out := make([]graph.MTFField, 0, len(results))
	for _, r := range results {
		if r.MTF == nil {
			continue
		}
		index := r.FieldIndex
		if index >= 0 && index < len(kept) {
			index = kept[index]
		}
		out = append(out, graph.MTFField{
			Index:         index,
			Angle:         r.FieldAngle,
			WavelengthMM:  r.Wavelength,
			SpectralCurve: r.SpectralCurve,
			Polarization:  r.Polarization,
			Summary:       *r.MTF,
		})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("psf produced no MTF curves")
	}
	return out, nil
}
