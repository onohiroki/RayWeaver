package main

import (
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/gogpu/gg"
	"gopkg.in/yaml.v3"

	"github.com/hiroki/rayweaver/internal/chief"
	"github.com/hiroki/rayweaver/internal/clispec"
	"github.com/hiroki/rayweaver/internal/graph"
	"github.com/hiroki/rayweaver/internal/graph/ggrender"
	"github.com/hiroki/rayweaver/internal/paraxial"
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
	computeAllowed := opts.Bool("compute")
	if w := opts.Float("width"); w != 0 && w < 480 {
		errExitf("Error: --width must be at least 480 pixels (got %g)", w)
	}
	if kind != graph.KindPSF && opts.Set("psf-profile") {
		errOut("Warning: --psf-profile is only used by 'graph psf'; ignored")
	}
	if kind != graph.KindElementPowers && opts.Set("powers-limit") {
		errOut("Warning: --powers-limit is only used by 'graph element-powers'; ignored")
	}
	if kind != graph.KindLongitudinal && kind != graph.KindSheet && opts.Set("field-samples") {
		errOut("Warning: --field-samples is only used by 'graph longitudinal' and 'graph sheet'; ignored")
	}
	if (kind == graph.KindLongitudinal || kind == graph.KindSheet) && opts.Set("field-samples") && opts.Int("field-samples") < 2 {
		errExitf("Error: --field-samples must be at least 2")
	}

	mtfXAxis := graph.MTFXFrequency
	switch strings.ToLower(strings.TrimSpace(opts.String("mtf-x-axis"))) {
	case "", "frequency", "freq":
	case "field", "field-angle", "angle":
		mtfXAxis = graph.MTFXField
	default:
		errExitf("Error: --mtf-x-axis must be frequency or field-angle (got %q)", opts.String("mtf-x-axis"))
	}
	mtfFieldAxis := graph.MTFFieldAxisFieldAngle
	switch strings.ToLower(strings.TrimSpace(opts.String("mtf-field-axis"))) {
	case "", "auto", "field-angle", "angle":
		mtfFieldAxis = graph.MTFFieldAxisFieldAngle
	case "image-height", "height":
		mtfFieldAxis = graph.MTFFieldAxisImageHeight
	default:
		errExitf("Error: --mtf-field-axis must be auto, image-height or field-angle (got %q)", opts.String("mtf-field-axis"))
	}
	mtfFreqs := opts.Floats("frequencies")
	mtfMaxFreq := opts.Float("mtf-max-freq")
	if !opts.Set("mtf-max-freq") {
		mtfMaxFreq = 100
	}
	if mtfMaxFreq <= 0 {
		errExitf("Error: --mtf-max-freq must be positive")
	}
	if kind != graph.KindMTF {
		for _, name := range []string{"mtf-x-axis", "mtf-field-axis", "frequencies", "mtf-max-freq"} {
			if opts.Set(name) {
				errOut("Warning: --%s is only used by 'graph mtf'; ignored", name)
			}
		}
	} else {
		if mtfXAxis == graph.MTFXFrequency && opts.Set("frequencies") {
			errOut("Warning: --frequencies is only used with --mtf-x-axis field-angle")
		}
		if mtfXAxis == graph.MTFXFrequency && opts.Set("mtf-field-axis") {
			errOut("Warning: --mtf-field-axis is only used with --mtf-x-axis field-angle")
		}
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
	if kind != graph.KindLongitudinal && kind != graph.KindSheet && opts.Set("y-axis") {
		errOut("Warning: --y-axis is only used by 'graph longitudinal' and 'graph sheet'; ignored")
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
	var canonRayFan []types.ChiefRayResult
	var canonSpot *types.SpotResult
	if kind == graph.KindTransverse || kind == graph.KindLongitudinal || kind == graph.KindSheet {
		id := opts.String("result")
		if kind == graph.KindSheet {
			id = ""
		}
		if r := findAnalysisResult(&output, idx, "ray-fan", id); r != nil {
			canonRayFan = r.ChiefRays
		}
	}
	if kind == graph.KindSpot || kind == graph.KindSheet {
		id := opts.String("result")
		if kind == graph.KindSheet {
			id = ""
		}
		if r := findAnalysisResult(&output, idx, "spot", id); r != nil {
			canonSpot = r.Spot
		}
	}
	useCanonRay := len(canonRayFan) > 0
	if (kind == graph.KindTransverse || kind == graph.KindLongitudinal || kind == graph.KindSheet) && !useCanonRay {
		if !computeAllowed {
			errExitf("Error: graph %s needs a ray-fan analysis; run 'rayweave analysis ray-fan' first or pass --compute", string(kind))
		}
		cfgFlag := opts.String("config")
		allFields := resolveConfigFieldDefs(output.Input, &cfgFlag)
		rays, err := computeChiefRays(&output, idx, opts, allFields, true, false)
		if err != nil {
			errExitf("Error: automatic ray-fan: %v", err)
		}
		putAnalysisResult(&output, rayFanAnalysisResult(&output, idx, rays, "ray-fan"))
		canonRayFan = rays
		useCanonRay = true
		autoComputed = true
	}
	_ = wanted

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
	if kind == graph.KindLongitudinal || kind == graph.KindSheet {
		gopts.ParaxialChiefHeight = graphDistortionScale(&output, idx, opts)
		if r := findAnalysisResult(&output, idx, "distortion", ""); r != nil {
			gopts.Distortion = r.Distortion
		}
		if r := findAnalysisResult(&output, idx, "field-curvature", ""); r != nil {
			gopts.FieldCurvature = r.FieldCurvature
		}
	}

	var g *graph.Graph
	var sheet *graph.Sheet
	switch kind {
	case graph.KindSpot:
		spotResult := canonSpot
		if spotResult == nil {
			if !computeAllowed {
				errExitf("Error: graph spot needs a spot analysis; run 'rayweave analysis spot' (or 'spot') first or pass --compute")
			}
			errOut("Warning: spot analysis missing; computing per-wavelength spot grids")
			spotResult, err = computeSpotResult(&output, idx, opts)
			if err != nil {
				errExitf("Error: automatic spot: %v", err)
			}
			putAnalysisResult(&output, spotAnalysisResult(&output, idx, spotResult, "spot"))
			autoComputed = true
		}
		if opts.Set("fields") {
			spotResult, err = filterSpotResult(spotResult, opts.Ints("fields"))
			if err != nil {
				errExitf("Error: %v", err)
			}
		}
		spotResult = attachSpotImageHeights(spotResult, output, idx)
		g, err = graph.SpotFromResult(spotResult, gopts)
		if err != nil {
			errExitf("Error: %v", err)
		}
	case graph.KindTransverse, graph.KindLongitudinal:
		fields, err := graph.SelectFields(canonRayFan, opts.Ints("fields"))
		if err != nil {
			errExitf("Error: %v", err)
		}
		if kind == graph.KindLongitudinal {
			fields, err = longitudinalFieldsForGraph(fields, output, idx, opts, &gopts, computeAllowed)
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
	case graph.KindSheet:
		existingSpot := canonSpot
		if !computeAllowed && existingSpot == nil {
			errExitf("Error: graph sheet needs spot and ray-fan analyses; run 'rayweave analysis spot' and 'rayweave analysis ray-fan' first, or pass --compute")
		}
		baseFields, err := graph.SelectFields(canonRayFan, opts.Ints("fields"))
		if err != nil {
			errExitf("Error: %v", err)
		}
		// The sheet draws three field angles (min, middle, max), or the single
		// field unchanged; missing angles such as the midpoint are computed.
		sel, err := selectSheetFields(&output, idx, opts, baseFields, computeAllowed)
		if err != nil {
			errExitf("Error: sheet fields: %v", err)
		}
		if computeAllowed {
			rays := make([]types.ChiefRayResult, len(sel.fields))
			for i := range sel.fields {
				rays[i] = sel.fields[i].Chief
			}
			putAnalysisResult(&output, rayFanAnalysisResult(&output, idx, rays, "ray-fan"))
			canonRayFan = rays
		}
		fields := sel.fields
		if existingSpot == nil {
			errOut("Warning: spot analysis missing; computing per-wavelength spot grids for the sheet")
		}
		spotResult, err := selectSheetSpotResult(&output, idx, opts, existingSpot, sel, computeAllowed)
		if err != nil {
			errExitf("Error: automatic spot: %v", err)
		}
		if computeAllowed {
			putAnalysisResult(&output, spotAnalysisResult(&output, idx, spotResult, "spot"))
			autoComputed = true
		}
		longFields, err := longitudinalFieldsForGraph(fields, output, idx, opts, &gopts, computeAllowed)
		if err != nil {
			errExitf("Error: %v", err)
		}
		spotG, err := graph.SpotFromResult(spotResult, gopts)
		if err != nil {
			errExitf("Error: %v", err)
		}
		transG, err := graph.Transverse(fields, gopts)
		if err != nil {
			errExitf("Error: %v", err)
		}
		// Unify spot/transverse um scale so the sheet's shared box height also
		// means the same um-per-pixel (B: data range unified).
		commonLimit := 0.0
		if len(spotG.Panels) > 0 {
			commonLimit = math.Max(commonLimit, spotG.Panels[0].XAxis.Max)
		}
		if len(transG.Panels) > 0 {
			commonLimit = math.Max(commonLimit, transG.Panels[0].YAxis.Max)
		}
		if commonLimit > 0 {
			gopts.AberrationYLimitUM = commonLimit
			spotG, err = graph.SpotFromResult(spotResult, gopts)
			if err != nil {
				errExitf("Error: %v", err)
			}
			transG, err = graph.Transverse(fields, gopts)
			if err != nil {
				errExitf("Error: %v", err)
			}
		}
		longG, err := graph.Longitudinal(longFields, output.ParaxialResult, gopts)
		if err != nil {
			errExitf("Error: %v", err)
		}
		w := 1400
		if opts.Set("width") {
			w = int(opts.Float("width"))
		}
		h := int(math.Round(float64(w) / math.Sqrt2))
		sheet = graph.NewSheet("Aberration sheet", w, h, spotG, transG, longG)
		if len(sheet.Sections) == 3 {
			sheet.Layout = graph.SheetSplit
		}
		if len(sheet.Sections) == 0 {
			errExitf("Error: no sections to draw")
		}
	case graph.KindMTF:
		var psfRows []types.PSFResult
		if r := findAnalysisResult(&output, idx, "psf", opts.String("result")); r != nil {
			psfRows = r.PSFResults
		}
		var mtf []graph.MTFField
		if paths, ok := existingMTFFiles(psfRows); ok {
			mtf, err = loadMTFFields(psfRows, paths)
		} else {
			if !computeAllowed {
				errExitf("Error: graph mtf needs a psf analysis with readable MTF map files; run 'rayweave analysis psf --yaml FILE' first or pass --compute")
			}
			errOut("Warning: no MTF files; computing canonical PSF/MTF artefacts in %s", opts.String("artifacts"))
			if err := computeCanonicalPSFArtifacts(&output, idx, opts); err != nil {
				errExitf("Error: automatic psf: %v", err)
			}
			psfRows = nil
			if r := findAnalysisResult(&output, idx, "psf", opts.String("result")); r != nil {
				psfRows = r.PSFResults
			}
			if paths, ok := existingMTFFiles(psfRows); ok {
				mtf, err = loadMTFFields(psfRows, paths)
			} else {
				err = fmt.Errorf("computed PSF left no readable MTF artefacts")
			}
		}
		if err != nil {
			errExitf("Error: %v", err)
		}
		mtf, err = filterMTFFields(mtf, opts.Ints("fields"))
		if err != nil {
			errExitf("Error: %v", err)
		}
		mtf = attachMTFImageHeights(mtf, output, idx)
		if mtfXAxis == graph.MTFXField && mtfFieldAxis == graph.MTFFieldAxisImageHeight && !mtfHasImageHeight(mtf) {
			errOut("Warning: chief image heights missing; computing them for the MTF field axis")
			if err := ensureChiefImageHeights(&output, idx, opts); err != nil {
				errExitf("Error: %v", err)
			}
			autoComputed = true
			mtf = attachMTFImageHeights(mtf, output, idx)
		}
		g, err = graph.MTF(mtf, gopts, graph.MTFOptions{
			XAxis:        mtfXAxis,
			FieldAxis:    mtfFieldAxis,
			Frequencies:  mtfFreqs,
			MaxFrequency: mtfMaxFreq,
		})
		if err != nil {
			errExitf("Error: %v", err)
		}
	case graph.KindPSF:
		var psfRows []types.PSFResult
		if r := findAnalysisResult(&output, idx, "psf", opts.String("result")); r != nil {
			psfRows = r.PSFResults
		}
		var psfFields []graph.PSFField
		if paths, ok := existingPSFFiles(psfRows); ok {
			psfFields, err = loadPSFFields(psfRows, paths)
		} else {
			if !computeAllowed {
				errExitf("Error: graph psf needs a psf analysis with readable grid files; run 'rayweave analysis psf --yaml FILE' first or pass --compute")
			}
			errOut("Warning: no PSF grid files; computing canonical PSF artefacts in %s", opts.String("artifacts"))
			if err := computeCanonicalPSFArtifacts(&output, idx, opts); err != nil {
				errExitf("Error: automatic psf: %v", err)
			}
			psfRows = nil
			if r := findAnalysisResult(&output, idx, "psf", opts.String("result")); r != nil {
				psfRows = r.PSFResults
			}
			if paths, ok := existingPSFFiles(psfRows); ok {
				psfFields, err = loadPSFFields(psfRows, paths)
			} else {
				err = fmt.Errorf("computed PSF left no readable grid artefacts")
			}
		}
		if err != nil {
			errExitf("Error: %v", err)
		}
		psfFields = attachPSFImageHeights(psfFields, output, idx)
		psfFields, err = filterPSFFields(psfFields, opts.Ints("fields"))
		if err != nil {
			errExitf("Error: %v", err)
		}
		if opts.Bool("psf-profile") {
			g, err = graph.PSFProfiles(psfFields, gopts)
		} else {
			g, err = graph.PSF(psfFields, gopts)
		}
		if err != nil {
			errExitf("Error: %v", err)
		}
	case graph.KindOPD, graph.KindOPDMap:
		var wfResult *types.WavefrontResult
		if r := findAnalysisResult(&output, idx, "wavefront", opts.String("result")); r != nil {
			wfResult = r.Wavefront
		}
		var wf []graph.WavefrontField
		if paths, ok := existingWavefrontFiles(wfResult); ok {
			wf, err = loadWavefrontFields(wfResult, paths)
		} else {
			if !computeAllowed {
				errExitf("Error: graph %s needs a wavefront analysis with readable map files; run 'rayweave analysis wavefront --yaml FILE' first or pass --compute", string(kind))
			}
			errOut("Warning: no wavefront map files; computing canonical wavefront artefacts in %s", opts.String("artifacts"))
			if err := computeCanonicalWavefrontArtifacts(&output, idx, opts); err != nil {
				errExitf("Error: automatic wavefront: %v", err)
			}
			wfResult = nil
			if r := findAnalysisResult(&output, idx, "wavefront", opts.String("result")); r != nil {
				wfResult = r.Wavefront
			}
			if paths, ok := existingWavefrontFiles(wfResult); ok {
				wf, err = loadWavefrontFields(wfResult, paths)
			} else {
				err = fmt.Errorf("computed wavefront left no readable map artefacts")
			}
		}
		if err != nil {
			errExitf("Error: %v", err)
		}
		wf = attachWavefrontImageHeights(wf, output, idx)
		wf, err = filterWavefrontFields(wf, opts.Ints("fields"))
		if err != nil {
			errExitf("Error: %v", err)
		}
		if kind == graph.KindOPD {
			g, err = graph.OPD(wf, gopts)
		} else {
			g, err = graph.OPDMap(wf, gopts)
		}
		if err != nil {
			errExitf("Error: %v", err)
		}
	case graph.KindElementPowers:
		limit := opts.Int("powers-limit")
		if limit < 0 {
			errExitf("Error: --powers-limit must be >= 0")
		}
		configID := ""
		if opts.String("config") != "" && idx >= 0 && idx < len(output.Configs) {
			configID = output.Configs[idx].ID
		}
		series, source, err := extractElementPowerSeries(output, configID, limit)
		if err != nil {
			errExitf("Error: %v", err)
		}
		g, err = graph.ElementPowers(series, gopts, source)
		if err != nil {
			errExitf("Error: %v", err)
		}
	case graph.KindDistortion, graph.KindFieldCurvature, graph.KindColor,
		graph.KindRelativeIllumination, graph.KindEncircledEnergy, graph.KindSeidel:
		if output.AnalysisResults == nil {
			errExitf("Error: analysis_results is missing; run 'rayweave analysis %s' first", string(kind))
		}
		res := findAnalysisResult(&output, idx, string(kind), opts.String("result"))
		if res == nil {
			if id := opts.String("result"); id != "" {
				errExitf("Error: no current analysis_results entry id %q of kind %s; rerun 'rayweave analysis %s --id %s'", id, string(kind), string(kind), id)
			}
			errExitf("Error: no current analysis_results entry of kind %s; run 'rayweave analysis %s' first", string(kind), string(kind))
		}
		g, err = graph.AnalysisFromResult(res, int(gopts.Width))
		if err != nil {
			errExitf("Error: %v", err)
		}
	}

	applyGraphDocumentTitle(g, sheet, output.Metadata)

	attrs := map[string]string{}
	if g != nil {
		for k, v := range g.Meta {
			attrs[k] = v
		}
	}
	if sheet != nil {
		attrs["graph"] = string(graph.KindSheet)
		attrs["width"] = fmt.Sprint(sheet.Width)
		attrs["height"] = fmt.Sprint(sheet.Height)
	}
	if opts.Set("fields") {
		attrs["fields"] = opts.IntsString("fields")
	}
	if opts.String("config") != "" {
		attrs["config"] = opts.String("config")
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
			RayweaveVersion: versionText(),
			Attrs:           map[string]string{},
		}
		for k, v := range attrs {
			meta.Attrs[k] = v
		}
	}

	if isPNG {
		var pngData []byte
		if sheet != nil {
			pngData, err = ggrender.SheetPNG(sheet, opts.Float("scale"))
		} else {
			pngData, err = ggrender.PNG(g, opts.Float("scale"))
		}
		if err != nil {
			errExitf("Error rendering PNG: %v", err)
		}
		if err := os.WriteFile(outPath, pngData, 0644); err != nil {
			errExitf("Error writing PNG: %v", err)
		}
		os.Stdout.Write(outYAML)
	} else {
		var svg string
		if sheet != nil {
			svg, err = ggrender.SheetSVG(ggrender.SheetInput{
				Sheet: sheet, Source: source, Comments: svgComments, Meta: meta, Embed: embed,
			})
		} else {
			svg, err = ggrender.SVG(ggrender.Input{
				Graph: g, Source: source, Comments: svgComments, Meta: meta, Embed: embed,
			})
		}
		if err != nil {
			errExitf("Error rendering SVG: %v", err)
		}
		if outPath != "" {
			if err := os.WriteFile(outPath, []byte(svg), 0644); err != nil {
				errExitf("Error writing SVG: %v", err)
			}
			os.Stdout.Write(outYAML)
		} else {
			os.Stdout.Write([]byte(svg))
		}
	}

	if opts.Bool("window") {
		if sheet != nil {
			width, height := ggrender.SheetSize(sheet)
			showDrawingWindow("RayWeaver graph "+string(kind), width, height, func(dc *gg.Context) error {
				return ggrender.DrawSheetContext(dc, sheet)
			})
		} else {
			width, height := ggrender.GraphSize(g)
			showDrawingWindow("RayWeaver graph "+string(kind), width, height, func(dc *gg.Context) error {
				return ggrender.DrawContext(dc, g)
			})
		}
	}
}

// graphDistortionScale returns the paraxial image-plane height per unit tanθ of
// the chief ray through the current stop centre. It is the distortion
// reference for the longitudinal sheet, keeping the curve zero near the axis
// even when the image plane is not exactly at paraxial focus. Returns 0 when
// the document has no stop or surfaces (the longitudinal builder then falls
// back to paraxial_result's EFL or the largest-field reference).
func graphDistortionScale(output *types.Output, idx int, opts *clispec.Options) float64 {
	input := &output.Input
	if input.Chief == nil || len(output.Configs) == 0 {
		return 0
	}
	configFlag := opts.String("config")
	fields := resolveConfigFieldDefs(*input, &configFlag)
	wavelength := effectiveReferenceWavelength(input.Chief)
	gc, _ := openGlass(input, "")
	pupil, surfaces := prepareSelectedSurfaces(input, configFlag, fields, wavelength, gc)
	if len(surfaces) == 0 || pupil.StopSurface <= 0 {
		return 0
	}
	surface.Precompute(surfaces)
	scale, ok := paraxial.ChiefImageHeightSlope(surfaces, pupil.StopSurface, wavelength, gc)
	if !ok || math.Abs(scale) < 1e-12 {
		return 0
	}
	return math.Abs(scale)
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
func loadMTFFields(rows []types.PSFResult, paths []string) ([]graph.MTFField, error) {
	if len(paths) == 0 {
		seen := map[string]bool{}
		for _, r := range rows {
			if r.OutputFile == "" || seen[r.OutputFile] {
				continue
			}
			seen[r.OutputFile] = true
			paths = append(paths, r.OutputFile)
		}
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no MTF curve files: run analysis psf --yaml FILE first (the canonical psf result names them) or pass --compute")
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

// attachSpotImageHeights fills the chief image height on stored spot results
// that predate the image_height field, without rewriting the document.
func attachSpotImageHeights(result *types.SpotResult, output types.Output, idx int) *types.SpotResult {
	if result == nil {
		return nil
	}
	_, rays := plotPanelRays(output, idx, false, hasPerConfigRays(output.Configs))
	if len(rays) == 0 {
		return result
	}
	cp := *result
	cp.Fields = append([]types.SpotFieldResult(nil), result.Fields...)
	for i := range cp.Fields {
		f := &cp.Fields[i]
		if math.Hypot(f.ImageHeight.X, f.ImageHeight.Y) > 0 {
			continue
		}
		if f.FieldIndex >= 0 && f.FieldIndex < len(rays) {
			f.ImageHeight = rays[f.FieldIndex].ImageHeight
			continue
		}
		for _, r := range rays {
			if math.Abs(r.FieldAngle-f.FieldAngle) < 1e-9 {
				f.ImageHeight = r.ImageHeight
				break
			}
		}
	}
	return &cp
}

// attachMTFImageHeights fills the actual chief image height for every MTF
// result. The file's field_index is matched first; a moved/local index falls
// back to the field angle.
func attachMTFImageHeights(fields []graph.MTFField, output types.Output, idx int) []graph.MTFField {
	_, rays := plotPanelRays(output, idx, false, hasPerConfigRays(output.Configs))
	if len(rays) == 0 {
		return fields
	}
	byIndex := make(map[int]float64, len(rays))
	for i, r := range rays {
		byIndex[i] = math.Hypot(r.ImageHeight.X, r.ImageHeight.Y)
	}
	for i := range fields {
		if h, ok := byIndex[fields[i].Index]; ok {
			fields[i].ImageHeightMM = h
			fields[i].HasImageHeight = true
			continue
		}
		for _, r := range rays {
			if math.Abs(r.FieldAngle-fields[i].Angle) < 1e-9 {
				fields[i].ImageHeightMM = math.Hypot(r.ImageHeight.X, r.ImageHeight.Y)
				fields[i].HasImageHeight = true
				break
			}
		}
	}
	return fields
}

func mtfHasImageHeight(fields []graph.MTFField) bool {
	for _, f := range fields {
		if !f.HasImageHeight {
			return false
		}
	}
	return len(fields) > 0
}

// ensureChiefImageHeights traces the chief rays without a fan or grid, only to
// provide the actual image heights the MTF field axis needs.
func ensureChiefImageHeights(output *types.Output, idx int, opts *clispec.Options) error {
	configFlag := opts.String("config")
	fields := resolveConfigFieldDefs(output.Input, &configFlag)
	if len(fields) == 0 {
		return fmt.Errorf("no fields resolved from the document")
	}
	rays, err := computeChiefRays(output, idx, opts, fields, false, false)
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
// centre-only (nothing to draw), fewer than 11 fields are resampled to 11
// angles (0..max including the centre), 11 or more are used as supplied, and
// an explicit --field-samples forces that count (at least 11).
func fieldSamplingPlan(n int, explicit bool, requested int) (sample bool, count int) {
	if explicit {
		if requested < 2 {
			return false, 0
		}
		return true, requested
	}
	if n >= 2 && n < 11 {
		return true, 11
	}
	return false, 0
}

// longitudinalFieldsForGraph applies the longitudinal field sampling rule on
// both axes: one field is centre-only, fewer than 11 fields are resampled to
// 11 equally spaced angles including 0 and the maximum, 11 or more are drawn
// as supplied, and an explicit --field-samples N forces N samples (N >= 11).
// With the image-height axis the sampled angles' chief image heights become
// the vertical coordinates.
func longitudinalFieldsForGraph(fields []graph.Field, output types.Output, idx int, opts *clispec.Options, gopts *graph.Options, allowCompute bool) ([]graph.Field, error) {
	switch gopts.FieldAxis {
	case graph.FieldAxisImageHeight:
		if !graph.HasImageHeight(fields) {
			errOut("Warning: --y-axis image-height but the fields have no image height")
		}
	case graph.FieldAxisAuto:
		if !graph.HasImageHeight(fields) {
			gopts.FieldAxis = graph.FieldAxisFieldAngle
		}
	case graph.FieldAxisFieldAngle:
	}
	return fields, nil
}

func existingMTFFiles(rows []types.PSFResult) ([]string, bool) {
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

// applyGraphDocumentTitle shows metadata.title in graph and sheet headings.
func applyGraphDocumentTitle(g *graph.Graph, sheet *graph.Sheet, meta *types.Metadata) {
	if meta == nil {
		return
	}
	title := strings.TrimSpace(meta.Title)
	if title == "" {
		return
	}
	if g != nil {
		if strings.TrimSpace(g.Subtitle) == "" {
			g.Subtitle = title
		} else {
			g.Subtitle = title + " | " + g.Subtitle
		}
	}
	if sheet != nil {
		if strings.TrimSpace(sheet.Title) == "" {
			sheet.Title = title
		} else {
			sheet.Title = title + " | " + sheet.Title
		}
	}
}

// computeCanonicalPSFArtifacts runs the canonical PSF/MTF analysis and writes
// the grid/MTF artefacts under --artifacts, storing the result in the document.
func computeCanonicalPSFArtifacts(output *types.Output, idx int, opts *clispec.Options) error {
	dir := opts.String("artifacts")
	if dir == "" {
		dir = ".rayweave/artifacts"
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	cfg := &output.Configs[idx]
	prefix := filepath.Join(dir, "psf_"+analysisSystemFingerprint(&output.Input, cfg)+".yaml")
	data, err := yaml.Marshal(output)
	if err != nil {
		return err
	}
	args := []string{"--yaml", prefix}
	if cfg.ID != "" {
		args = append([]string{"--config", cfg.ID}, args...)
	}
	built, rows := buildPSFOutput(data, args)
	*output = built
	putPSFResult(output, rows, args)
	return nil
}

// computeCanonicalWavefrontArtifacts is the wavefront counterpart.
func computeCanonicalWavefrontArtifacts(output *types.Output, idx int, opts *clispec.Options) error {
	dir := opts.String("artifacts")
	if dir == "" {
		dir = ".rayweave/artifacts"
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	cfg := &output.Configs[idx]
	prefix := filepath.Join(dir, "wavefront_"+analysisSystemFingerprint(&output.Input, cfg)+".yaml")
	data, err := yaml.Marshal(output)
	if err != nil {
		return err
	}
	args := []string{"--yaml", prefix}
	if cfg.ID != "" {
		args = append([]string{"--config", cfg.ID}, args...)
	}
	built, wr := buildWavefrontOutput(data, args)
	*output = built
	putWavefrontResult(output, wr, args)
	return nil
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
