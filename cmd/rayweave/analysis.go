package main

import (
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"math"
	"os"
	"strings"

	"github.com/onohiroki/rayweaver/internal/analysis"
	"github.com/onohiroki/rayweaver/internal/chief"
	"github.com/onohiroki/rayweaver/internal/clispec"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

// runAnalysis implements `analysis <kind>`: it computes the numeric result
// once and appends it as analysis_results; graph consumes that section.
func runAnalysis(data []byte) {
	if len(os.Args) < 3 {
		errExitf("Error: analysis requires a kind: %s", strings.Join(analysis.KindNames(), " | "))
	}
	kind := strings.ToLower(os.Args[2])
	if !analysis.IsKind(kind) {
		errExitf("Error: unknown analysis kind %q (want %s)", os.Args[2], strings.Join(analysis.KindNames(), " | "))
	}
	if kind == "wavefront" {
		runAnalysisWavefront(data)
		return
	}
	if kind == "psf" {
		runAnalysisPSF(data)
		return
	}

	fs := flag.NewFlagSet("analysis", flag.ExitOnError)
	opts := clispec.Bind(clispec.Analysis, fs)
	if err := opts.Parse(os.Args[3:]); err != nil {
		errExitf("Error: %v", err)
	}

	output := parseYAML[types.Output](data)
	input := &output.Input
	if input.Chief == nil {
		errExitf("Error: a 'chief' section is required")
	}
	indices, _, warnings, err := configTargets(output.Configs, opts.String("config"), false, nil, 0, "--config")
	if err != nil {
		errExitf("Error: %v", err)
	}
	for _, w := range warnings {
		errOut("Warning: %s", w)
	}
	idx := indices[0]
	cfg := &output.Configs[idx]

	configFlag := opts.String("config")
	allFields := resolveConfigFieldDefs(*input, &configFlag)
	if len(allFields) == 0 {
		errExitf("Error: no fields resolved from the document")
	}
	fields, fieldIndexes, err := selectSpotFields(allFields, opts.Ints("fields"))
	if err != nil {
		errExitf("Error: %v", err)
	}

	if n := opts.Int("field-samples"); n > 1 {
		if sampled := sampleFieldAngles(fields, n); len(sampled) != len(fields) {
			fields = sampled
			fieldIndexes = make([]int, len(fields))
			for i := range fieldIndexes {
				fieldIndexes[i] = i
			}
		}
	}

	if opts.Set("chief-ray") {
		def := opts.String("chief-ray")
		if err := chief.ValidateRayDefinition(0, nil, def); err != nil {
			errExitf("Error: %v", err)
		}
		input.Chief.ChiefRayDefinition = def
	}
	if opts.Int("pass-through") > 0 {
		if input.Chief.PassThrough == nil {
			input.Chief.PassThrough = &types.PassThroughTarget{Surface: opts.Int("pass-through"), Coordinate: types.Vec3{}}
		} else {
			input.Chief.PassThrough.Surface = opts.Int("pass-through")
		}
	}
	ref := effectiveReferenceWavelength(input.Chief)
	if opts.Set("wl") && opts.Float("wl") > 0 {
		ref = opts.Float("wl")
	}
	input.Chief.ReferenceWavelength = ref

	samples, _, err := spotWavelengthSamples(*input, idx, opts)
	if err != nil {
		errExitf("Error: %v", err)
	}
	if len(samples) == 0 {
		samples = []types.WavelengthSample{{Value: ref, Weight: 1}}
	}

	gc, _ := openGlass(input, opts.String("glass-dir"), opts.Strings("glass-file")...)
	pupil := prepareConfigPupil(input, cfg, allFields, ref, gc)
	surface.Precompute(cfg.Surfaces)
	system := types.System{Surfaces: cfg.Surfaces, StopSurface: pupil.StopSurface, Pupil: &pupil}

	pol := types.NewCircularJones(true)
	if input.Rays != nil {
		pol = input.Rays.Polarization
	}
	ctx := analysis.Context{
		System: system, Fields: fields, Wavelengths: samples,
		ReferenceWavelength: ref, Glass: gc, Polarization: pol,
		NumRays: opts.Int("num-rays"), ReferenceSurface: input.Chief.ReferenceSurface,
		ChiefDefinition: input.Chief.ChiefRayDefinition,
		PassThrough:     input.Chief.PassThrough,
	}
	if ctx.NumRays <= 0 {
		ctx.NumRays = input.Chief.NumRays
	}
	if input.Paraxial != nil {
		ctx.ObjectHeight = input.Paraxial.ObjectHeight
	}

	res := &types.AnalysisResult{Kind: kind, Config: cfg.ID, ReferenceWavelength: ref,
		SystemFingerprint: analysisSystemFingerprint(input, cfg)}
	res.ID = opts.String("id")
	if res.ID == "" {
		res.ID = kind
	}
	riOpts := analysis.RIOptions{Rings: opts.Int("rings"), Spokes: opts.Int("spokes"), Reference: opts.String("ee-reference")}
	switch kind {
	case "distortion":
		r, err := analysis.Distortion(ctx, analysis.DistortionOptions{
			Projection: opts.String("projection"), Aspect: opts.String("aspect"),
			Grid: opts.Bool("grid"), GridN: opts.Int("grid-n"),
		})
		if err != nil {
			errExitf("Error: %v", err)
		}
		res.Distortion = r
	case "color":
		r, err := analysis.Color(ctx)
		if err != nil {
			errExitf("Error: %v", err)
		}
		res.Color = r
	case "field-curvature":
		r, err := analysis.FieldCurvature(ctx)
		if err != nil {
			errExitf("Error: %v", err)
		}
		res.FieldCurvature = r
	case "relative-illumination":
		r, err := analysis.RelativeIllumination(ctx, riOpts)
		if err != nil {
			errExitf("Error: %v", err)
		}
		res.RelativeIllumination = r
	case "encircled-energy":
		r, err := analysis.EncircledEnergy(ctx, riOpts)
		if err != nil {
			errExitf("Error: %v", err)
		}
		res.EncircledEnergy = r
	case "seidel":
		fieldAngle := analysis.MaxFieldAngle(allFields)
		if opts.Set("field-angle") {
			fieldAngle = opts.Float("field-angle")
		}
		wl := ref
		if opts.Set("wl") {
			wl = opts.Float("wl")
		}
		r, err := analysis.Seidel(ctx, fieldAngle, wl)
		if err != nil {
			errExitf("Error: %v", err)
		}
		res.Seidel = r
	case "spot":
		r, err := computeSpotResultForFields(&output, idx, opts, fields, fieldIndexes)
		if err != nil {
			errExitf("Error: %v", err)
		}
		res.Spot = r
	case "ray-fan":
		rays, err := computeChiefRays(&output, idx, opts, fields, true, false)
		if err != nil {
			errExitf("Error: %v", err)
		}
		res.ChiefRays = rays
	case "footprint":
		r, err := analysis.Footprint(ctx, analysis.FootprintOptions{
			SurfaceID: opts.Int("surface"), NumRays: opts.Int("num-rays"),
		})
		if err != nil {
			errExitf("Error: %v", err)
		}
		res.Footprint = r
	case "pupil-aberration":
		r, err := analysis.PupilAberration(ctx, analysis.PupilAberrationOptions{NumFanRays: opts.Int("num-rays")})
		if err != nil {
			errExitf("Error: %v", err)
		}
		res.PupilAberration = r
	case "angle-vs-height":
		r, err := analysis.AngleVsHeight(ctx, analysis.AngleVsHeightOptions{
			SurfaceID: opts.Int("surface"), Mode: opts.String("mode"), Axis: opts.String("axis"),
			NumRays: opts.Int("num-rays"), Rings: opts.Int("rings"), Spokes: opts.Int("spokes"),
		})
		if err != nil {
			errExitf("Error: %v", err)
		}
		res.AngleVsHeight = r
	}
	// Some analyses re-prepare the pupil/stop while computing; stamp the
	// fingerprint after that work so it matches the document actually written.
	res.SystemFingerprint = analysisSystemFingerprint(&output.Input, cfg)
	putAnalysisResult(&output, *res)
	withOutputMetadata(&output.Input, "analysis "+kind, subcmdArgs())
	writeYAML(&output)
}

// runAnalysisPSF wraps the PSF/MTF computation and stores its summary under
// analysis_results (kind psf). Grids and MTF curves stay in the artefacts the
// result rows name.
func runAnalysisPSF(data []byte) {
	out, rows := buildPSFOutput(data, os.Args[3:])
	putPSFResult(&out, rows, os.Args[3:])
	writeYAML(&out)
}

// putPSFResult stores computed PSF/MTF summary rows as the canonical
// analysis_results entry for the selected config.
func putPSFResult(out *types.Output, rows []types.PSFResult, args []string) {
	cfgIdx := 0
	if id := flagValue(args, "--config"); id != "" {
		for i := range out.Configs {
			if out.Configs[i].ID == id {
				cfgIdx = i
				break
			}
		}
	}
	cfg := &out.Configs[cfgIdx]
	ref := types.DefaultWavelength
	if out.Chief != nil {
		ref = effectiveReferenceWavelength(out.Chief)
	}
	putAnalysisResult(out, types.AnalysisResult{
		ID: "psf", Kind: "psf", Config: cfg.ID, ReferenceWavelength: ref,
		SystemFingerprint: analysisSystemFingerprint(&out.Input, cfg), PSFResults: rows,
	})
}

// runAnalysisWavefront wraps the existing wavefront computation and stores its
// result under analysis_results (kind wavefront). Large maps remain artefacts
// named by the result's field entries, not graph-specific flags.
func runAnalysisWavefront(data []byte) {
	out, wr := buildWavefrontOutput(data, os.Args[3:])
	putWavefrontResult(&out, wr, os.Args[3:])
	writeYAML(&out)
}

// putWavefrontResult stores a computed wavefront payload as the canonical
// analysis_results entry for the selected config.
func putWavefrontResult(out *types.Output, wr *types.WavefrontResult, args []string) {
	cfgIdx := 0
	if id := flagValue(args, "--config"); id != "" {
		for i := range out.Configs {
			if out.Configs[i].ID == id {
				cfgIdx = i
				break
			}
		}
	}
	cfg := &out.Configs[cfgIdx]
	ref := types.DefaultWavelength
	if out.Chief != nil {
		ref = effectiveReferenceWavelength(out.Chief)
	}
	putAnalysisResult(out, types.AnalysisResult{
		ID: "wavefront", Kind: "wavefront", Config: cfg.ID, ReferenceWavelength: ref,
		SystemFingerprint: analysisSystemFingerprint(&out.Input, cfg), Wavefront: wr,
	})
}

func flagValue(args []string, name string) string {
	for i := 0; i < len(args); i++ {
		if args[i] == name && i+1 < len(args) {
			return args[i+1]
		}
		if strings.HasPrefix(args[i], name+"=") {
			return strings.TrimPrefix(args[i], name+"=")
		}
	}
	return ""
}

// sampleFieldAngles produces n equally spaced angles from 0 to the largest
// selected angle, preserving that field's azimuth. It is only applied when the
// caller explicitly asks for --field-samples; image-height fields must be
// resolved to angle fields first and are not silently replaced here.
func sampleFieldAngles(fields []types.FieldDef, n int) []types.FieldDef {
	maxIdx := -1
	maxAngle := 0.0
	for i := range fields {
		if fields[i].ImageHeight != 0 {
			return fields
		}
	}
	for i, f := range fields {
		if math.Abs(f.Angle) > maxAngle {
			maxAngle = math.Abs(f.Angle)
			maxIdx = i
		}
	}
	if maxIdx < 0 || maxAngle <= 0 {
		return fields
	}
	dir := fields[maxIdx].Direction
	if len(dir) < 2 {
		dir = []float64{0, 1}
	}
	out := make([]types.FieldDef, n)
	for i := 0; i < n; i++ {
		out[i] = types.FieldDef{Angle: maxAngle * float64(i) / float64(n-1), Direction: dir}
	}
	return out
}

// putAnalysisResult replaces the entry with the same id and config, or
// appends a new one.
func putAnalysisResult(output *types.Output, res types.AnalysisResult) {
	for i := range output.AnalysisResults {
		if output.AnalysisResults[i].ID == res.ID && output.AnalysisResults[i].Config == res.Config {
			output.AnalysisResults[i] = res
			return
		}
	}
	output.AnalysisResults = append(output.AnalysisResults, res)
}

// spotAnalysisResult wraps a computed spot payload in the canonical result
// envelope for the selected config.
func spotAnalysisResult(output *types.Output, idx int, result *types.SpotResult, id string) types.AnalysisResult {
	cfg := &output.Configs[idx]
	if id == "" {
		id = "spot"
	}
	ref := result.ReferenceWavelength
	if ref == 0 {
		ref = effectiveReferenceWavelength(output.Chief)
	}
	return types.AnalysisResult{
		ID: id, Kind: "spot", Config: cfg.ID, ReferenceWavelength: ref,
		SystemFingerprint: analysisSystemFingerprint(&output.Input, cfg), Spot: result,
	}
}

// rayFanAnalysisResult wraps chief rays (with ray fans) in the canonical
// analysis envelope for one config.
func rayFanAnalysisResult(output *types.Output, idx int, rays []types.ChiefRayResult, id string) types.AnalysisResult {
	cfg := &output.Configs[idx]
	if id == "" {
		id = "ray-fan"
	}
	ref := types.DefaultWavelength
	if output.Chief != nil {
		ref = effectiveReferenceWavelength(output.Chief)
	}
	return types.AnalysisResult{
		ID: id, Kind: "ray-fan", Config: cfg.ID, ReferenceWavelength: ref,
		SystemFingerprint: analysisSystemFingerprint(&output.Input, cfg), ChiefRays: rays,
	}
}

// findAnalysisResult returns the latest stored result of kind (and optional
// id) whose config and system fingerprint match the selected system.
func findAnalysisResult(output *types.Output, idx int, kind, id string) *types.AnalysisResult {
	if output == nil {
		return nil
	}
	cfgID := ""
	if idx >= 0 && idx < len(output.Configs) {
		cfgID = output.Configs[idx].ID
	}
	for i := len(output.AnalysisResults) - 1; i >= 0; i-- {
		r := &output.AnalysisResults[i]
		if r.Kind != kind || (id != "" && r.ID != id) || (r.Config != "" && cfgID != "" && r.Config != cfgID) {
			continue
		}
		if fp := r.SystemFingerprint; fp != "" && idx >= 0 && idx < len(output.Configs) &&
			fp != analysisSystemFingerprint(&output.Input, &output.Configs[idx]) {
			continue
		}
		return r
	}
	return nil
}

// analysisSystemFingerprint hashes the selected system definition (surfaces,
// fields and wavelengths). A graph compares it with the current document so a
// result computed before a lens or field edit is never silently plotted.
func analysisSystemFingerprint(input *types.Input, cfg *types.Config) string {
	payload := struct {
		Surfaces     []types.Surface        `yaml:"surfaces"`
		ChiefFields  []types.FieldDef       `yaml:"chief_fields,omitempty"`
		ConfigFields []types.FieldItem      `yaml:"config_fields,omitempty"`
		Wavelengths  []types.WavelengthItem `yaml:"wavelengths,omitempty"`
	}{
		Surfaces: cfg.Surfaces, ConfigFields: cfg.Fields, Wavelengths: cfg.Wavelengths,
	}
	if input != nil && input.Chief != nil {
		payload.ChiefFields = input.Chief.Fields
	}
	b, _ := yaml.Marshal(payload)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}
