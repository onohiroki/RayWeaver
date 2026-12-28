package main

import (
	"flag"
	"fmt"
	"math"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/onohiroki/rayweaver/internal/chief"
	"github.com/onohiroki/rayweaver/internal/coating"
	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/optimize"
	"github.com/onohiroki/rayweaver/internal/spectral"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
	"github.com/onohiroki/rayweaver/internal/yamlstream"
	"gopkg.in/yaml.v3"
)

// flagWasSet reports whether name was explicitly given on the command line.
// It distinguishes "flag not given" from a flag's default value, which the
// CLI/YAML precedence rule needs so an unset flag never overrides YAML.
func flagWasSet(fs *flag.FlagSet, name string) bool {
	set := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			set = true
		}
	})
	return set
}

// anyFlagSet reports whether at least one of the named flags was explicitly
// given on the command line. It collapses the multi-flag write-back guards
// ("only flags actually set are echoed into the output").
func anyFlagSet(fs *flag.FlagSet, names ...string) bool {
	for _, n := range names {
		if flagWasSet(fs, n) {
			return true
		}
	}
	return false
}

// boolFlag parses a value-taking boolean flag introduced as a string flag.
// A Go bool flag cannot consume a following "true"/"false" argument (a bare
// `--name false` silently ignores "false"), so settings that need to be
// forced off from the CLI are declared as strings and resolved here. Valid
// values follow strconv.ParseBool ("true"/"false"/"1"/"0"/"t"/"f", any case).
// set reports whether the flag was explicitly given; err is non-nil for an
// explicitly given value that is not a boolean.
func boolFlag(fs *flag.FlagSet, name string) (v bool, set bool, err error) {
	if !flagWasSet(fs, name) {
		return false, false, nil
	}
	s := fs.Lookup(name).Value.String()
	v, perr := strconv.ParseBool(s)
	if perr != nil {
		return false, true, fmt.Errorf("--%s expects a boolean (true/false), got %q", name, s)
	}
	return v, true, nil
}

// intOrYAML resolves an int setting under the CLI/YAML precedence rule: the
// CLI value when non-zero (per the convention that every flag default is the
// zero value, "unset"), else the YAML value. An unset flag therefore never
// overrides YAML; an explicit zero flag is treated as unset, matching the
// `x > 0`/`x <= 0` guards every zero-default subcommand uses. Settings whose
// flag carries a meaningful non-zero default (e.g. vignette's 0.5 mm glass
// path) and sentinel-default flags (e.g. asphere --sensitivity-samples=-1)
// keep their flagWasSet-based handling.
func intOrYAML(cliVal, yamlVal int) int {
	if cliVal != 0 {
		return cliVal
	}
	return yamlVal
}

// floatOrYAML is intOrYAML for float64 settings.
func floatOrYAML(cliVal, yamlVal float64) float64 {
	if cliVal != 0 {
		return cliVal
	}
	return yamlVal
}

// wavefrontSetting returns the field the input's wavefront: section carries
// for the given key, or 0 when the section is absent or the value is
// non-positive. Non-positive YAML settings are treated as unset, matching the
// `c.X > 0` guards of the flag-or-YAML resolution blocks it replaces.
func wavefrontSetting(input types.Input, get func(*types.WavefrontConfig) int) int {
	if input.Wavefront == nil {
		return 0
	}
	v := get(input.Wavefront)
	if v > 0 {
		return v
	}
	return 0
}

// writeBackGlassDir records the --glass-dir CLI value into the output YAML's
// glass_catalog.directory (principle 3 of the CLI/YAML rule). It is a no-op
// when the flag was not given, so an unset flag leaves the YAML untouched.
func writeBackGlassDir(input *types.Input, dir string) {
	if dir == "" {
		return
	}
	if input.GlassCatalog == nil {
		input.GlassCatalog = &types.GlassCatalog{}
	}
	input.GlassCatalog.Directory = dir
}

// writeBackGlassFiles records the --glass-file values into the output YAML's
// glass_catalog.files (principle 3). The flag adds files to the document's
// list: an unset flag leaves it untouched, and files already listed are not
// duplicated.
func writeBackGlassFiles(input *types.Input, files []string) {
	if len(files) == 0 {
		return
	}
	if input.GlassCatalog == nil {
		input.GlassCatalog = &types.GlassCatalog{}
	}
	for _, f := range files {
		if f == "" {
			continue
		}
		seen := false
		for _, have := range input.GlassCatalog.Files {
			if have == f {
				seen = true
				break
			}
		}
		if !seen {
			input.GlassCatalog.Files = append(input.GlassCatalog.Files, f)
		}
	}
}

// openGlass loads the AGF catalogs and records the effective --glass-dir and
// --glass-file values in the document (CLI wins, principle 3). Every
// document-consuming command needs both, in this order; keeping them together
// means the write-back cannot be forgotten when a command is added.
func openGlass(input *types.Input, glassDir string, glassFiles ...string) (*glass.Catalog, *coating.Catalog) {
	writeBackGlassDir(input, glassDir)
	writeBackGlassFiles(input, glassFiles)
	gc, cc := loadCatalogs(input, glassDir)
	return gc, cc
}

// surfacesFor returns the surfaces of the --config-selected configuration with
// their derived geometry precomputed. A selected configuration with no
// surfaces is fatal: there is nothing for the analysis to trace.
func surfacesFor(configs []types.Config, configFlag *string) []types.Surface {
	surfaces := configSurfaces(configs, configFlag)
	if len(surfaces) == 0 {
		errExitf("Error: no surfaces to process")
	}
	surface.Precompute(surfaces)
	return surfaces
}

// parseFieldInput parses the pipeline document, stamps the effective reference
// wavelength and requires a chief section: every field-based analysis (psf,
// wavefront, focus, asphere) needs both. what names the missing pieces in the
// error text ("(for fields)", "(for fields and stop surface)").
func parseFieldInput(data []byte, what string) types.Input {
	input := parseYAML[types.Input](data)
	setReferenceWavelength(input.Chief)
	if input.Chief == nil {
		errExitf("Error: 'chief' section is required %s", what)
	}
	return input
}

// constraintInfos converts the solver's constraint states into the JSONL
// record shape shared by the optimize logger and the escape progress events.
func constraintInfos(states []dls.ConstraintState) []constraintInfo {
	if len(states) == 0 {
		return nil
	}
	out := make([]constraintInfo, len(states))
	for i, cs := range states {
		out[i] = constraintInfo{Residual: cs.Residual}
	}
	return out
}

// Version is the human-readable RayWeaver version. Override it at link time
// with `-ldflags "-X main.Version=..."`; the default is the current release
// line for ad-hoc builds.
var Version = "0.1.0"

// Commit optionally overrides the git revision reported by the build. A plain
// `go build` embeds the VCS revision automatically, so this is normally empty;
// set it explicitly when building without VCS metadata.
var Commit = ""

// versionText returns "<version>+<revision>" (or "<version>" when no revision
// is available). The short revision keeps the string readable while the full
// value remains visible in `go version -m`.
func versionText() string {
	commit, dirty := buildCommit()
	return formatVersion(Version, commit, dirty)
}

// formatVersion is the pure form used by versionText and its tests.
func formatVersion(version, commit string, dirty bool) string {
	if version == "" {
		version = "dev"
	}
	if commit == "" {
		return version
	}
	if len(commit) > 12 {
		commit = commit[:12]
	}
	if dirty {
		return version + "+" + commit + ".dirty"
	}
	return version + "+" + commit
}

// buildCommit returns the git revision embedded in the binary by the Go
// toolchain and whether the working tree was dirty at build time. An explicit
// Commit value wins; VCS build info is the automatic fallback, so a normal
// `go build` from a checkout carries the latest commit without extra flags.
func buildCommit() (string, bool) {
	if c := strings.TrimSpace(Commit); c != "" {
		return c, false
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "", false
	}
	commit := ""
	dirty := false
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			commit = strings.TrimSpace(setting.Value)
		case "vcs.modified":
			dirty = setting.Value == "true"
		}
	}
	return commit, dirty
}

// subcmdArgs returns the subcommand's arguments (os.Args minus the binary and
// subcommand names) for recording in metadata.tool.command.
func subcmdArgs() []string {
	if len(os.Args) > 2 {
		return os.Args[2:]
	}
	return nil
}

// newMetadata returns a fresh identity-only Metadata marking the document as
// RayWeaver-managed (tool name, repository URL, current schema version).
func newMetadata() *types.Metadata {
	return &types.Metadata{
		Tool: types.ToolInfo{
			Name:          types.RayweaverTool,
			URL:           types.RayweaverURL,
			SchemaVersion: types.SchemaVersion,
		},
	}
}

// withOutputMetadata stamps a pipeline document with its generation provenance.
// The caller's metadata (notes, created_at, tool) is otherwise preserved.
// generator is the producing subcommand; argv are its arguments (excluding the
// binary name). It returns the document pointer for convenience.
func withOutputMetadata(input *types.Input, generator string, argv []string) *types.Input {
	if input == nil {
		return input
	}
	if input.Metadata == nil {
		input.Metadata = newMetadata()
	} else {
		input.Metadata.Tool.Name = types.RayweaverTool
		input.Metadata.Tool.URL = types.RayweaverURL
		input.Metadata.Tool.SchemaVersion = types.SchemaVersion
	}
	if generator != "" {
		input.Metadata.Tool.Generator = generator
	}
	if len(argv) > 0 {
		input.Metadata.Tool.Command = argv
	}
	if v := versionText(); v != "" {
		input.Metadata.Tool.Version = v
	}
	input.Metadata.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	return input
}

// warnToolMismatch emits a stderr warning when a parsed document is marked as
// managed by a different tool. It is a no-op for RayWeaver-managed or unmarked
// documents.
func warnToolMismatch(in *types.Input) {
	if in == nil || in.Metadata == nil {
		return
	}
	t := strings.TrimSpace(in.Metadata.Tool.Name)
	if t == "" || strings.EqualFold(t, types.RayweaverTool) {
		return
	}
	errOut("input metadata.tool.name = %q is not RayWeaver; continuing", t)
}

// parseYAML unmarshals a document into a value of type T, exiting on error.
func parseYAML[T any](data []byte) T {
	var out T
	if err := yaml.Unmarshal(data, &out); err != nil {
		errExitf("Error parsing YAML: %v", err)
	}
	switch v := any(&out).(type) {
	case *types.Input:
		warnToolMismatch(v)
		validateInput(v)
	case *types.Output:
		warnToolMismatch(&v.Input)
		validateInput(&v.Input)
	}
	return out
}

// validateInput rejects a document whose pupil/aperture declaration is
// malformed or still uses a removed key. Every parser path goes through here,
// so no command can silently reinterpret an old document.
func validateInput(in *types.Input) {
	if err := types.ValidateInput(in); err != nil {
		errExitf("Error: %v", err)
	}
}

// chiefRefSurface returns the chief reference surface ID (0 when the chief
// section is absent), used to seed the dynamic-pupil recomputation during
// optimisation.
func chiefRefSurface(input types.Input) int {
	if input.Chief == nil {
		return 0
	}
	return input.Chief.ReferenceSurface
}

// configPupilFields returns the field definitions the preparation pass uses
// for cfg: its own fields, else the document's single-config field set.
func configPupilFields(input *types.Input, cfg *types.Config) []types.FieldDef {
	if cfg != nil {
		if defs := fieldDefsFromItems(cfg.Fields); len(defs) > 0 {
			return defs
		}
	}
	return resolveConfigFieldDefs(*input, nil)
}

// selectedConfig returns the config a single-config command analyses: the one
// named by --config, else the first. Nil when the document has no configs.
func selectedConfig(input *types.Input, configFlag string) *types.Config {
	if len(input.Configs) == 0 {
		return nil
	}
	if configFlag != "" {
		idx, err := resolveConfig(input.Configs, configFlag)
		if idx < 0 {
			errExitf("Error: %s", err)
		}
		return &input.Configs[idx]
	}
	return &input.Configs[0]
}

// prepareConfigPupil resolves cfg's entrance pupil from chief.pupil and the
// config's effective aperture, writes a solved stop diameter back into
// cfg.Surfaces in place, and records the runtime pupil on the config. Every
// step that traces a pupil grid or reports an EPD reads cfg.PreparedPupil, so chief,
// paraxial, constraints and the PSF cannot disagree.
func prepareConfigPupil(input *types.Input, cfg *types.Config, fields []types.FieldDef, wavelength float64, gc *glass.Catalog) types.ResolvedPupil {
	if input.Chief == nil {
		input.Chief = &types.ChiefInput{}
	}
	pupil, solved, err := chief.PreparePupil(chief.PupilRequest{
		Chief:            input.Chief,
		Pupil:            cfg.EffectivePupil(input.Chief),
		Aperture:         cfg.EffectiveAperture(input.Chief),
		Surfaces:         cfg.Surfaces,
		Fields:           fields,
		ReferenceSurface: input.Chief.ReferenceSurface,
		NumRays:          input.Chief.NumRays,
		Wavelength:       wavelength,
		Glass:            gc,
	})
	if err != nil {
		errExitf("Error: config %q: %v", cfg.ID, err)
	}
	// PreparePupil returns a new slice only when the stop diameter changed;
	// copy the values back so the document (and every slice sharing its
	// backing array) carries the realised iris.
	if len(solved) == len(cfg.Surfaces) && len(solved) > 0 && &solved[0] != &cfg.Surfaces[0] {
		copy(cfg.Surfaces, solved)
	}
	cfg.PreparedPupil = &pupil
	return pupil
}

// preparePupilFor returns the prepared pupil of the selected config without
// touching the document (a solver handed a surface copy uses it).
func preparePupilFor(input *types.Input, cfg *types.Config, fields []types.FieldDef, wavelength float64, gc *glass.Catalog) (types.ResolvedPupil, bool) {
	if cfg == nil {
		return types.ResolvedPupil{}, false
	}
	if input.Chief == nil {
		input.Chief = &types.ChiefInput{}
	}
	pupil, _, err := chief.PreparePupil(chief.PupilRequest{
		Chief:            input.Chief,
		Pupil:            cfg.EffectivePupil(input.Chief),
		Aperture:         cfg.EffectiveAperture(input.Chief),
		Surfaces:         cfg.Surfaces,
		Fields:           fields,
		ReferenceSurface: input.Chief.ReferenceSurface,
		NumRays:          input.Chief.NumRays,
		Wavelength:       wavelength,
		Glass:            gc,
	})
	if err != nil {
		return types.ResolvedPupil{}, false
	}
	return pupil, true
}

// freezeComputedApertures turns every fit-managed surface into fixed
// hardware: diameter = computed_diameter, and the fit-only fields are dropped.
// A fixed surface keeps its computed report (it is a margin, not the clip).
// capComputedApertures keeps a fixed surface's report no larger than its
// diameter. A diameter variable can shrink the hardware below a report from an
// earlier fit; writing both unchanged would make the document fail
// ValidateApertures on the next read.
func capComputedApertures(surfaces []types.Surface) {
	for i := range surfaces {
		if surfaces[i].Diameter > 0 && surfaces[i].ComputedDiameter > surfaces[i].Diameter {
			surfaces[i].ComputedDiameter = surfaces[i].Diameter
		}
	}
}

func freezeComputedApertures(surfaces []types.Surface) {
	for i := range surfaces {
		s := &surfaces[i]
		if s.Diameter > 0 || s.ComputedDiameter <= 0 {
			continue
		}
		s.Diameter = s.ComputedDiameter
		s.ComputedDiameter = 0
		s.MaxDiameter = 0
	}
}

// clearConfigPupils removes the per-config entrance-pupil overrides. A
// document-wide setting (a CLI flag, or stop materializing one physical stop)
// must not be silently overridden by a config's own declaration.
func clearConfigPupils(input *types.Input) {
	if input == nil {
		return
	}
	for i := range input.Configs {
		input.Configs[i].Pupil = nil
	}
}

// clearConfigApertures removes the per-config brightness overrides, so a
// document-wide aperture flag applies to every position.
func clearConfigApertures(input *types.Input) {
	if input == nil {
		return
	}
	for i := range input.Configs {
		input.Configs[i].Aperture = nil
	}
}

// ensurePreparedPupil returns cfg's prepared pupil, preparing it first when
// the command has not done so (the optimiser and the global-search validation
// need the same pupil the CLI reports, not a second derivation).
func ensurePreparedPupil(input *types.Input, cfg *types.Config, gc *glass.Catalog) *types.ResolvedPupil {
	if cfg == nil {
		return nil
	}
	if cfg.PreparedPupil != nil {
		return cfg.PreparedPupil
	}
	p := prepareConfigPupil(input, cfg, configPupilFields(input, cfg), effectiveReferenceWavelength(input.Chief), gc)
	return &p
}

// vignetteSizingWavelengths is the wavelength set the clear-diameter fit must
// envelope: the reference wavelength plus every declared spectrum and config
// sample. `vignette` and the saved-diagram ray solve share it, so a drawn clear
// aperture fits the same beams the command reports.
func vignetteSizingWavelengths(input *types.Input, cfg *types.Config, ref float64) ([]float64, error) {
	out := []float64{ref}
	seen := map[float64]bool{ref: true}
	add := func(wl float64) {
		if wl > 0 && !seen[wl] {
			seen[wl] = true
			out = append(out, wl)
		}
	}
	if cfg != nil {
		for _, w := range cfg.Wavelengths {
			add(w.Value)
		}
	}
	if input != nil && input.Spectrum != nil {
		samples, err := spectral.SpectralSamples(input.Spectrum, 10)
		if err != nil {
			return nil, err
		}
		for _, s := range samples {
			add(s.Value)
		}
	}
	return out, nil
}

// prepareSelectedSurfaces resolves the selected config's pupil and returns it
// with the config's surfaces (the solved stop diameter is copied into the
// document's own slice).
func prepareSelectedSurfaces(input *types.Input, configFlag string, fields []types.FieldDef, wavelength float64, gc *glass.Catalog) (types.ResolvedPupil, []types.Surface) {
	cfg := selectedConfig(input, configFlag)
	if cfg == nil {
		return types.ResolvedPupil{}, nil
	}
	pupil := prepareConfigPupil(input, cfg, fields, wavelength, gc)
	return pupil, cfg.Surfaces
}

// pupilModelForConfig returns the selected config's prepared entrance pupil
// (nil when it has none), used by commands that hand a pupil to a solver.
func pupilModelForConfig(input types.Input) *types.ResolvedPupil {
	if input.Chief == nil {
		return nil
	}
	if len(input.Configs) > 0 && input.Configs[0].PreparedPupil != nil {
		return input.Configs[0].PreparedPupil
	}
	return nil
}

// cloneChiefForOutput deep-copies the chief section (and its pupil/aperture)
// so write-backs on a materialised pipeline document never mutate the caller's
// input.
func cloneChiefForOutput(input types.Input) types.Input {
	if input.Chief == nil {
		return input
	}
	ch := *input.Chief
	if input.Chief.Pupil != nil {
		pm := *input.Chief.Pupil
		if pm.AxialPosition != nil {
			pos := *pm.AxialPosition
			pm.AxialPosition = &pos
		}
		ch.Pupil = &pm
	}
	if input.Chief.Aperture != nil {
		a := *input.Chief.Aperture
		ch.Aperture = &a
	}
	input.Chief = &ch
	return input
}

// pupilModelForInput returns the document's prepared entrance pupil for the
// first config, or nil when the caller did not prepare one.
func pupilModelForInput(input *types.Input) *types.ResolvedPupil {
	if input == nil || len(input.Configs) == 0 {
		return nil
	}
	return input.Configs[0].PreparedPupil
}

// resolvedPupilModel copies base with the entrance-pupil variables of x
// applied (axial position / diameter). base is never mutated. The returned
// model is nil only when neither the document nor x mentions a pupil.
func resolvedPupilModel(base *types.ResolvedPupil, variables []optimize.Variable, x []float64) *types.ResolvedPupil {
	var out *types.ResolvedPupil
	if base != nil {
		cp := *base
		out = &cp
	}
	for i, v := range variables {
		if i >= len(x) {
			return out
		}
		var pos bool
		switch v.Param {
		case "entrance_pupil_axial_position":
			pos = true
		case "entrance_pupil_diameter":
		default:
			continue
		}
		if out == nil {
			out = &types.ResolvedPupil{Mode: types.PupilModeEntrancePupilPosition}
		}
		if pos {
			out.AxialPosition = x[i]
		} else {
			out.Diameter = x[i]
		}
	}
	return out
}

// pupilModelForX returns the entrance pupil of the minimum x materialises: the
// document's prepared pupil with x's entrance-pupil variables on top. A solve
// handed this model focuses the bundle the deliverable actually declares — the
// declared pupil alone is only the seed, because axial_position/diameter are
// optimisation variables.
func pupilModelForX(input *types.Input, variables []optimize.Variable, x []float64) *types.ResolvedPupil {
	return resolvedPupilModel(pupilModelForInput(input), variables, x)
}

// setEntrancePupilPosition writes z into chief.pupil.axial_position, selecting
// the entrance_pupil_position mode when the document declared none.
func setEntrancePupilPosition(input *types.Input, z float64) {
	if input.Chief == nil {
		input.Chief = &types.ChiefInput{}
	}
	if input.Chief.Pupil == nil {
		input.Chief.Pupil = &types.PupilConfig{Mode: types.PupilModeEntrancePupilPosition}
	}
	pos := z
	input.Chief.Pupil.AxialPosition = &pos
}

// setEntrancePupilDiameter writes d into chief.aperture, replacing whichever
// unit the document stated (the written document must carry one unit).
func setEntrancePupilDiameter(input *types.Input, d float64) {
	if input.Chief == nil {
		input.Chief = &types.ChiefInput{}
	}
	input.Chief.Aperture = &types.ApertureConfig{EntrancePupilDiameter: d}
}

// applyPupilVariables writes the entrance-pupil variables of x into the
// document (chief.pupil.axial_position / chief.aperture) and into the prepared
// runtime pupil, so pipeline outputs (escape minima files and final results)
// carry the optimised pupil position/diameter. Single-config variables come
// from the flat optimize.Variable list.
func applyPupilVariables(input *types.Input, variables []optimize.Variable, x []float64) {
	m := resolvedPupilModel(pupilModelForInput(input), variables, x)
	if m == nil {
		return
	}
	if hasPupilPositionVariable(variables) {
		setEntrancePupilPosition(input, m.AxialPosition)
	}
	if hasPupilDiameterVariable(variables) && m.Diameter > 0 {
		setEntrancePupilDiameter(input, m.Diameter)
	}
	if len(input.Configs) > 0 {
		cp := *m
		input.Configs[0].PreparedPupil = &cp
	}
}

// resolvedPupilModelMulti is resolvedPupilModel for the multi-config flat
// vector: the index mirrors applyEscapeMulti's active-only ordering (shared
// variables first, then local variables) and the pipeline YAML carries one
// chief.pupil / chief.aperture shared by every config.
func resolvedPupilModelMulti(base *types.ResolvedPupil, opt *types.OptimizationConfig, x []float64) *types.ResolvedPupil {
	var out *types.ResolvedPupil
	if base != nil {
		cp := *base
		out = &cp
	}
	varIdx := 0
	for _, sv := range opt.SharedVariables {
		if !sv.Active {
			continue
		}
		varIdx++
	}
	for _, lv := range opt.LocalVariables {
		if !lv.Active {
			continue
		}
		pos := lv.Target.Type == "entrance_pupil" && lv.Target.Param == "axial_position" ||
			lv.Target.Param == "entrance_pupil_axial_position"
		dia := lv.Target.Type == "entrance_pupil" && lv.Target.Param == "diameter" ||
			lv.Target.Param == "entrance_pupil_diameter"
		if varIdx < len(x) && (pos || dia) {
			if out == nil {
				out = &types.ResolvedPupil{Mode: types.PupilModeEntrancePupilPosition}
			}
			if pos {
				out.AxialPosition = x[varIdx]
			} else {
				out.Diameter = x[varIdx]
			}
		}
		varIdx++
	}
	return out
}

// pupilModelForXMulti is pupilModelForX for a multi-config document.
func pupilModelForXMulti(input *types.Input, opt *types.OptimizationConfig, x []float64) *types.ResolvedPupil {
	return resolvedPupilModelMulti(pupilModelForInput(input), opt, x)
}

// applyPupilVariablesMulti writes the entrance-pupil local variables of the
// flat multi-config vector x into the shared chief.pupil / chief.aperture. The
// index mirrors applyEscapeMulti's active-only ordering (shared variables
// first, then local variables).
func applyPupilVariablesMulti(input *types.Input, opt *types.OptimizationConfig, x []float64) {
	m := resolvedPupilModelMulti(pupilModelForInput(input), opt, x)
	if m == nil {
		return
	}
	if optHasPupilPositionVariable(opt) {
		setEntrancePupilPosition(input, m.AxialPosition)
	}
	if optHasPupilDiameterVariable(opt) && m.Diameter > 0 {
		setEntrancePupilDiameter(input, m.Diameter)
	}
	if len(input.Configs) > 0 {
		cp := *m
		input.Configs[0].PreparedPupil = &cp
	}
}

// hasPupilPositionVariable reports whether the flat vector carries an
// entrance-pupil axial-position variable.
func hasPupilPositionVariable(variables []optimize.Variable) bool {
	for _, v := range variables {
		if v.Param == "entrance_pupil_axial_position" {
			return true
		}
	}
	return false
}

// hasPupilDiameterVariable reports whether the flat vector carries an
// entrance-pupil diameter variable.
func hasPupilDiameterVariable(variables []optimize.Variable) bool {
	for _, v := range variables {
		if v.Param == "entrance_pupil_diameter" {
			return true
		}
	}
	return false
}

// optimizationPupilTarget maps a declared variable/constraint target onto the
// flat entrance-pupil param name. It accepts both the type+short-param form
// (entrance_pupil / axial_position) and the fully qualified param.
// optimizationHasPupilPosition reports whether the document optimises the
// entrance-pupil position.
func optimizationHasPupilPosition(opt *types.OptimizationConfig) bool {
	return types.HasPupilVariable(opt, "entrance_pupil_axial_position")
}

// optimizationHasPupilDiameter reports whether the document optimises the
// entrance-pupil diameter.
func optimizationHasPupilDiameter(opt *types.OptimizationConfig) bool {
	return types.HasPupilVariable(opt, "entrance_pupil_diameter")
}

// optHasPupilPositionVariable reports whether the multi-config document
// declares an entrance-pupil axial-position variable.
func optHasPupilPositionVariable(opt *types.OptimizationConfig) bool {
	return types.HasPupilVariable(opt, "entrance_pupil_axial_position")
}

// optHasPupilDiameterVariable reports whether the multi-config document
// declares an entrance-pupil diameter variable.
func optHasPupilDiameterVariable(opt *types.OptimizationConfig) bool {
	return types.HasPupilVariable(opt, "entrance_pupil_diameter")
}

// computePupilZ returns the entrance pupil Z used to centre grid traces for one
// config's initial surfaces: the explicit stop's paraxial entrance pupil (the
// stop's image — where chief aims its own grid), else the dynamic pupil from a
// chief pass over the initial surfaces, else 0. It seeds the optimiser's grid
// centring (the pupil is recomputed during Phase-2 runs).
func computePupilZ(input types.Input, surfaces []types.Surface, gc *glass.Catalog) float64 {
	// A prepared pupil is authoritative: it is the one chief and paraxial
	// report, so the optimiser's grid centring must use it too.
	if len(input.Configs) > 0 && input.Configs[0].PreparedPupil != nil {
		return input.Configs[0].PreparedPupil.AxialPosition
	}
	var p *types.PupilConfig
	if len(input.Configs) > 0 {
		p = input.Configs[0].EffectivePupil(input.Chief)
	} else if input.Chief != nil {
		p = input.Chief.Pupil
	}
	if input.Chief == nil {
		return 0
	}
	if p != nil && p.Mode == types.PupilModeApertureStop {
		stopID := p.StopSurface
		if z, ok := chief.StopEntrancePupilZ(surfaces, stopID, effectiveReferenceWavelength(input.Chief), gc); ok {
			return z
		}
		for _, s := range surfaces {
			if s.ID == stopID {
				return s.PhysicalZ
			}
		}
	}
	pupil, _ := dynamicEntrancePupil(surfaces, chiefFieldDefs(input), input.Chief.ReferenceSurface, input.Chief.NumRays, gc, polarization(input), input.Chief.GridType, input.Chief.PassThrough, nil, chiefRayDefinition(input))
	if pupil != nil {
		return pupil.Center.Z
	}
	return 0
}

// chiefRayDefinition returns the document's chief-ray definition
// (chief.chief_ray_definition, "" when the chief section is absent).
func chiefRayDefinition(input types.Input) string {
	if input.Chief == nil {
		return ""
	}
	return input.Chief.ChiefRayDefinition
}

// polarization returns the ray polarization from the input rays section, or a
// default circular Jones vector.
func polarization(input types.Input) types.JonesVector {
	if input.Rays != nil {
		return input.Rays.Polarization
	}
	return types.NewCircularJones(true)
}

// chiefFieldDefs returns chief field definitions from the top-level chief
// section (explicit fields, else the angle list), or nil when absent.
func chiefFieldDefs(input types.Input) []types.FieldDef {
	if input.Chief == nil {
		return nil
	}
	if len(input.Chief.Fields) > 0 {
		return input.Chief.Fields
	}
	var fields []types.FieldDef
	for _, a := range input.Chief.FieldAngles {
		fields = append(fields, types.FieldDef{Angle: a, Direction: []float64{0, 1}})
	}
	return fields
}

// resolveConfigFieldDefs returns the field definitions a single-system command
// should analyse. Every field-based command applies this order (chief, vignette,
// psf, wavefront, focus and list fields here; asphere in resolveAsphereFields),
// so the fields always belong to the position whose surfaces are analysed.
// Resolution order:
//
//  1. the config named by --config, when it declares fields;
//  2. configs[0], when it declares fields;
//  3. the top-level chief fields (explicit `fields`, else `field_angles`).
//
// In a zoom every config carries its own fields (its own field angles, or the
// constant image heights of that zoom position), and the surfaces come from the
// same config (configSurfaces). Analysing one config with another's field list
// silently answers a different question, so the config's own fields win;
// a document that declares its fields once, in `chief`, keeps working through
// the fallback.
func resolveConfigFieldDefs(input types.Input, configFlag *string) []types.FieldDef {
	if configFlag != nil && *configFlag != "" {
		idx, err := resolveConfig(input.Configs, *configFlag)
		if idx < 0 {
			errExitf("Error: %s", err)
		}
		if defs := fieldDefsFromItems(input.Configs[idx].Fields); len(defs) > 0 {
			return defs
		}
	}
	if len(input.Configs) > 0 {
		if defs := fieldDefsFromItems(input.Configs[0].Fields); len(defs) > 0 {
			return defs
		}
	}
	return chiefFieldDefs(input)
}

// fieldItemsFromDefs converts chief field definitions back into the per-config
// field-item shape (the inverse of fieldDefsFromItems), so a document whose
// fields live only in chief.fields can still drive per-config machinery such as
// the all-field back-focus solve.
func fieldItemsFromDefs(defs []types.FieldDef) []types.FieldItem {
	if len(defs) == 0 {
		return nil
	}
	out := make([]types.FieldItem, 0, len(defs))
	for _, d := range defs {
		dir := d.Direction
		if len(dir) == 0 {
			dir = []float64{0, 1}
		}
		out = append(out, types.FieldItem{
			AngleDeg:        d.Angle,
			ImageHeight:     d.ImageHeight,
			ImageHeightMode: d.ImageHeightMode,
			Height:          d.Height,
			ObjectZ:         d.ObjectZ,
			Direction:       dir,
			Weight:          1,
			Vignetting:      d.Vignetting,
		})
	}
	return out
}

// fieldDefsFromItems converts per-config field items into chief field
// definitions for the dynamic-pupil pass.
func fieldDefsFromItems(items []types.FieldItem) []types.FieldDef {
	if len(items) == 0 {
		return nil
	}
	out := make([]types.FieldDef, len(items))
	for i, f := range items {
		out[i] = types.FieldDef{
			Angle:           f.AngleDeg,
			ImageHeight:     f.ImageHeight,
			ImageHeightMode: f.ImageHeightMode,
			Height:          f.Height,
			ObjectZ:         f.ObjectZ,
			Direction:       f.Direction,
			PupilFraction:   f.PupilFraction,
			Vignetting:      f.Vignetting,
		}
		if len(f.Direction) == 0 {
			out[i].Direction = []float64{0, 1}
		}
	}
	return out
}

// dynamicEntrancePupil runs the dynamic-pupil chief pass over surfaces with the
// given fields and reference surface and returns the first field's entrance
// pupil (nil when none is found). It derives the pupil for stop-free systems,
// which have no aperture stop to trace from. A non-nil pupilModel activates the
// virtual-entrance-pupil path (fixed pupil Z and diameter). rayDefinition is
// the document's chief-ray definition ("" = the per-system default).
//
// The error reports a field declared by image_height that the pass could not
// resolve; the caller decides whether to warn about it (the reporting commands)
// or ignore it (the optimiser's own pupil seeding, an asphere validation).
func dynamicEntrancePupil(surfaces []types.Surface, fields []types.FieldDef, refSurface, numRays int, gc *glass.Catalog, pol types.JonesVector, gridType types.GridType, passThrough *types.PassThroughTarget, pupilModel *types.ResolvedPupil, rayDefinition string) (*types.Pupil, error) {
	if len(fields) == 0 || len(surfaces) == 0 || refSurface <= 0 {
		return nil, nil
	}
	surface.Precompute(surfaces)
	sys := types.System{Surfaces: surfaces}
	if pupilModel != nil {
		sys.Pupil = pupilModel
		sys.StopSurface = pupilModel.StopSurface
	}
	results := chief.DetermineChiefRaysGridMode(
		sys,
		fields, refSurface, numRays, gc, pol,
		types.DefaultWavelength, false, gridType, passThrough, nil, nil, pupilModel, 0, 0,
		rayDefinition,
	)
	if err := chief.CheckFieldResolution("", results); err != nil {
		return nil, err
	}
	for _, r := range results {
		if r.EntrancePupil != nil {
			return r.EntrancePupil, nil
		}
	}
	return nil, nil
}

// declaredStopSurface returns the physical stop surface the document declares
// (0 when the entrance pupil is a given plane or derived).
func declaredStopSurface(input *types.Input) int {
	if input == nil {
		return 0
	}
	var p *types.PupilConfig
	if len(input.Configs) > 0 {
		p = input.Configs[0].EffectivePupil(input.Chief)
	} else if input.Chief != nil {
		p = input.Chief.Pupil
	}
	if p == nil || p.Mode != types.PupilModeApertureStop {
		return 0
	}
	return p.StopSurface
}

// preparedStopSurface returns the stop of the first config's prepared pupil,
// falling back to the declared stop when the command has not prepared one.
func preparedStopSurface(input *types.Input) int {
	if input != nil && len(input.Configs) > 0 && input.Configs[0].PreparedPupil != nil {
		return input.Configs[0].PreparedPupil.StopSurface
	}
	return declaredStopSurface(input)
}

// dynamicPupilForInput returns the entrance pupil for the selected system: the
// prepared pupil when the command prepared one, else a chief pass over the
// selected config's fields. Nil when the chief section or a reference surface
// is absent.
func dynamicPupilForInput(input types.Input, configFlag *string, surfaces []types.Surface, gc *glass.Catalog) (*types.Pupil, error) {
	if input.Chief == nil || input.Chief.ReferenceSurface <= 0 {
		return nil, nil
	}
	fields := chiefFieldDefs(input)
	var prepared *types.ResolvedPupil
	if configFlag != nil && *configFlag != "" {
		if idx, _ := resolveConfig(input.Configs, *configFlag); idx >= 0 {
			if cfgFields := fieldDefsFromItems(input.Configs[idx].Fields); len(cfgFields) > 0 {
				fields = cfgFields
			}
			prepared = input.Configs[idx].PreparedPupil
		}
	} else if len(input.Configs) > 0 {
		prepared = input.Configs[0].PreparedPupil
	}
	if prepared != nil && prepared.Diameter > 0 {
		return &types.Pupil{Center: types.Vec3{Z: prepared.AxialPosition}, Radius: prepared.Diameter / 2}, nil
	}
	return dynamicEntrancePupil(surfaces, fields, input.Chief.ReferenceSurface, input.Chief.NumRays, gc, polarization(input), types.GridPolar, nil, nil, chiefRayDefinition(input))
}

// requireFieldResolution aborts a command that measures fields when a chief pass
// could not resolve a field declared by image_height to the height the document
// asks for. name labels the field set (a config id, or the command's own name).
//
// The chief pass itself keeps the closest reachable angle rather than folding
// the field onto the axis, because a caller that must keep going mid-search (the
// optimiser) cannot abort there. A command that measures the field must abort
// instead: the field it would otherwise report is not the one the document
// declares.
func requireFieldResolution(name string, results []chief.Result) {
	if err := chief.CheckFieldResolution(name, results); err != nil {
		errExitf("Error: %v", err)
	}
}

// warnFieldResolution reports every field a chief pass could not resolve to the
// image height the document declares, without stopping. `list fields` uses it:
// that command's contract is to display the input/computed mismatch, so it must
// keep listing the field rather than refuse to report the document (see
// requireFieldResolution for the commands that measure the field and must stop).
func warnFieldResolution(name string, results []chief.Result) {
	for _, w := range chief.FieldResolutionWarnings(name, results) {
		errOut("Warning: %s", w)
	}
}

// warnFieldSkips is warnFieldResolution for the commands that leave such a
// field out of their result rather than measuring or optimising it (import,
// vignette): those neither report the field nor need it to keep
// going, so the closest reachable field would only misrepresent the document —
// the warning says the field was dropped. The solutions must be passed in field
// order (chief.FieldSolutions), or the message numbers the wrong field.
func warnFieldSkips(name string, sols []chief.FieldSolution) {
	for i, sol := range sols {
		if sol.Resolved {
			continue
		}
		errOut("Warning: %s; the field is skipped", chief.FieldResolutionMessage(name, i, sol))
	}
}

// freezeFieldReport records the field angles the run's model froze at its start
// geometry in the output document (optimization.field_resolution) and warns
// about the image_height fields that geometry cannot form.
//
// A solve cannot stop on such a field, so it optimises the closest reachable
// angle instead — and that has to be said out loud and in the document, or a
// merit looking fine on the wrong field ships as if it were the declared one.
// The model is the run's freshly built one: the freeze happened in its
// constructor, so the report is available before the search starts.
func freezeFieldReport(input *types.Input, model any) {
	fr, ok := model.(dls.FieldResolutionReporter)
	if !ok {
		return
	}
	rows := fr.FieldResolutionDiagnostics()
	if len(rows) == 0 {
		return
	}
	writeFieldResolution(input, rows)
	for _, r := range rows {
		if r.Resolved {
			continue
		}
		// A paraxial image-height field may not be reachable at the start
		// geometry by design: the run keeps the paraxial angle and the merit
		// drives the real ray to the target. The final report says whether it
		// got there; no start warning is emitted for that mode.
		if r.Mode == types.ImageHeightModeParaxial {
			continue
		}
		warnSolvedFieldResolution(r, false)
	}
}

// writeFieldResolution stores the resolution rows in the output document.
func writeFieldResolution(input *types.Input, rows []types.FieldResolution) {
	if input.Optimization != nil {
		input.Optimization.FieldResolution = rows
	}
}

// fieldResolutionKey identifies one config field across the start and end
// reports.
func fieldResolutionKey(r types.FieldResolution) string {
	return fmt.Sprintf("%s|%d", r.Config, r.FieldIndex)
}

// warnFieldResolution prints the warning for an image_height field the traced
// geometry at this point cannot form. final selects the end-of-run wording: the
// start report explains which field the run will evaluate, the final one
// reports that the solved design no longer delivers the frozen field.
func warnSolvedFieldResolution(r types.FieldResolution, final bool) {
	label := ""
	if r.Config != "" {
		label = fmt.Sprintf("config %q: ", r.Config)
	}
	if final {
		if r.Mode == types.ImageHeightModeParaxial {
			errOut("Warning: %sfield %d declares image_height %g mm, but at the solved geometry the paraxial %g deg delivers %g mm",
				label, r.FieldIndex, r.Requested, r.AngleDeg, r.Reached)
			return
		}
		errOut("Warning: %sfield %d declares image_height %g mm, but at the solved geometry the frozen %g deg delivers %g mm — the merit measured a field the delivered document does not form",
			label, r.FieldIndex, r.Requested, r.AngleDeg, r.Reached)
		return
	}
	errOut("Warning: %sfield %d declares image_height %g mm, which this system cannot form — the closest reachable field is %g mm at %g deg, and that angle is what this run evaluates for it",
		label, r.FieldIndex, r.Requested, r.Reached, r.AngleDeg)
}

// verifyFieldReport re-measures the image-height fields at the solved state
// and rewrites optimization.field_resolution with the delivered values. The
// frozen angle is kept (the run measured it), but the delivered height and the
// resolved flag must describe the design being written: a field can stop
// delivering its height as the variables move, and the start-geometry row then
// claims a field the document no longer forms. Fields already reported as
// unresolvable at the start are not repeated.
func verifyFieldReport(input *types.Input, model any, x []float64, startRows []types.FieldResolution) {
	if v, ok := model.(dls.FieldVerifier); ok {
		v.VerifyFieldResolutions(x)
	}
	fr, ok := model.(dls.FieldResolutionReporter)
	if !ok {
		return
	}
	rows := fr.FieldResolutionDiagnostics()
	if len(rows) == 0 {
		return
	}
	writeFieldResolution(input, rows)
	seen := make(map[string]bool, len(startRows))
	for _, r := range startRows {
		if !r.Resolved {
			seen[fieldResolutionKey(r)] = true
		}
	}
	for _, r := range rows {
		if r.Resolved || r.Requested == 0 || seen[fieldResolutionKey(r)] {
			continue
		}
		warnSolvedFieldResolution(r, true)
	}
}

// writeYAML writes a value as YAML to stdout, exiting on error.
func writeYAML(v any) {
	if err := yamlstream.Encode(os.Stdout, v); err != nil {
		errExitf("Error marshaling output: %v", err)
	}
}

// buildOptimizeVariables converts single-config `optimization.variables` into
// the unified Optimizer variable list (surface targets only).
func buildOptimizeVariables(opt *types.OptimizationConfig, gc *glass.Catalog) []optimize.Variable {
	var variables []optimize.Variable
	for _, v := range opt.Variables {
		if !v.Active {
			continue
		}

		switch v.Target.Type {
		case "surface":
			var min, max float64 = v.Min, v.Max
			if min == 0 && max == 0 {
				switch v.Target.Param {
				case "curvature":
					min, max = -0.5, 0.5
				case "conic":
					min, max = -1.0, 1.0
				case "a4", "coefficient_0":
					min, max = -1e-2, 1e-2
				case "a6", "coefficient_1":
					min, max = -1e-3, 1e-3
				case "a8", "coefficient_2":
					min, max = -1e-4, 1e-4
				case "a10", "coefficient_3", "a12", "coefficient_4":
					min, max = -1e-5, 1e-5
				case "thickness":
					min, max = 0.1, 50.0
				case "nd":
					min, max = 1.4, 1.9
				case "vd":
					min, max = 20.0, 80.0
				}
			}
			variables = append(variables, optimize.Variable{
				Name:      v.Name,
				SurfaceID: v.Target.ID,
				Param:     v.Target.Param,
				Min:       min,
				Max:       max,
			})
		case "entrance_pupil":
			var param string
			switch v.Target.Param {
			case "axial_position", "entrance_pupil_axial_position":
				param = "entrance_pupil_axial_position"
			case "vergence", "entrance_pupil_vergence":
				param = types.PupilVergenceParam
			case "diameter", "entrance_pupil_diameter":
				param = "entrance_pupil_diameter"
			default:
				continue
			}
			var min, max float64 = v.Min, v.Max
			if min == 0 && max == 0 {
				switch param {
				case "entrance_pupil_axial_position":
					min, max = -200.0, 50.0
				case types.PupilVergenceParam:
					// Vergence is 1/z: 0.01..0.1 is 100..10 mm, and the infinite
					// conjugate is the 0 the box approaches.
					min, max = 0.01, 0.1
				case "entrance_pupil_diameter":
					min, max = 5.0, 50.0
				}
			}
			variables = append(variables, optimize.Variable{
				Name:  v.Name,
				Param: param,
				Min:   min,
				Max:   max,
			})
		default:
			continue
		}
	}
	return variables
}

// warnWavelengthCoverage reports the two silent footguns of a design set: the
// reference wavelength is not in the table, or a non-positive weight excludes
// a declared line from the white combination.
func warnWavelengthCoverage(configID string, items []types.WavelengthItem, terms []types.MeritTerm, reference float64) {
	if !spectral.HasDesignSet(terms) {
		return
	}
	if reference > 0 {
		if set := spectral.DesignSamples(items); !spectral.SetContains(set, reference) {
			errOut("Warning: config %q: reference wavelength %.3f nm is not in wavelength_set: design; white metrics exclude it",
				configID, reference*1e6)
		}
	}
	if excluded := spectral.ExcludedDesignValues(items); len(excluded) > 0 {
		errOut("Warning: config %q: weight <= 0 excludes %.3f nm from wavelength_set: design",
			configID, excluded[0]*1e6)
	}
}

// writeBackWavelengthNormalization records the effective wavelength_set
// weight rule. The "sum" default is injected only when the document actually
// uses wavelength_set, so an ordinary single-wavelength run keeps its input
// unchanged.
func writeBackWavelengthNormalization(input *types.Input) {
	if input.Optimization == nil || input.Optimization.WavelengthNormalization != "" {
		return
	}
	used := false
	for _, cfg := range input.Configs {
		if cfg.Merit != nil {
			for _, t := range cfg.Merit.Terms {
				if t.WavelengthSet != "" {
					used = true
					break
				}
			}
		}
		for _, m := range cfg.MeritModes {
			for _, t := range m.Terms {
				if t.WavelengthSet != "" {
					used = true
					break
				}
			}
		}
		if used {
			break
		}
	}
	if used {
		input.Optimization.WavelengthNormalization = "sum"
	}
}

// buildMeritTerms converts the first config's merit terms into the unified
// Optimizer term list (single-config escape / evaluate paths).
func buildMeritTerms(input types.Input) []optimize.MeritTerm {
	var terms []optimize.MeritTerm

	if len(input.Configs) > 0 {
		cfg := input.Configs[0]
		if cfg.Merit != nil {
			ref := effectiveReferenceWavelength(input.Chief)
			warnWavelengthCoverage(cfg.ID, cfg.Wavelengths, cfg.Merit.Terms, ref)
			resolver := spectral.NewResolver(cfg.Wavelengths, input.Spectrum, ref)
			norm := ""
			if input.Optimization != nil {
				norm = input.Optimization.WavelengthNormalization
			}
			expanded, err := spectral.ExpandTerms(cfg.Merit.Terms, resolver, norm)
			if err != nil {
				errExitf("Error: %v", err)
			}
			if len(expanded) > 20 && spectral.HasSpectralSet(cfg.Merit.Terms) {
				errOut("Warning: wavelength_set: spectral expanded %d merit terms; prefer an aggregate polychromatic kind or a coarser spectrum.optimize_step", len(expanded))
			}
			for _, mt := range expanded {
				kind := mt.Kind
				if kind == "" {
					kind = "spot_rms"
				}
				if (kind == "axial_color" || kind == "secondary_spectrum") && mt.ComparisonWavelength <= 0 {
					errOut("Warning: merit kind %q needs comparison_wavelength; it evaluates to 0", kind)
				}

				fieldIndex := mt.Field
				var fieldAngle, fieldWeight float64
				var fieldDir = []float64{0, 1}
				for i, f := range cfg.Fields {
					if f.ID == mt.Field {
						fieldIndex = i
						fieldAngle = f.AngleDeg
						fieldWeight = f.Weight
						if len(f.Direction) >= 2 {
							fieldDir = f.Direction
						}
						break
					}
				}
				if fieldWeight == 0 {
					fieldWeight = 1.0
				}

				wavWeight := mt.WavelengthWeight
				if wavWeight <= 0 {
					for _, w := range cfg.Wavelengths {
						if math.Abs(w.Value-mt.Wavelength) < 1e-12 {
							wavWeight = w.Weight
							break
						}
					}
				}
				if wavWeight == 0 {
					wavWeight = 1.0
				}

				terms = append(terms, optimize.MeritTerm{
					Kind:                 kind,
					FieldAngle:           fieldAngle,
					FieldDir:             fieldDir,
					FieldIndex:           fieldIndex,
					FieldWeight:          fieldWeight,
					Wavelength:           mt.Wavelength,
					ComparisonWavelength: mt.ComparisonWavelength,
					WavWeight:            wavWeight,
					Wavelengths:          mt.ResolvedWavelengths,
					Weight:               mt.Weight,
					Target:               mt.Target,
					Fraction:             mt.Fraction,
					Frequency:            mt.Frequency,
					SurfaceSet:           mt.SurfaceSet,
					SoftAperture:         mt.SoftAperture,
					ProgressWeight:       mt.ProgressWeight,
					Scale:                mt.Scale,
					AutoWeight:           mt.AutoWeight,
				})
			}
		}
	}

	return terms
}

// quoteCSV escapes one CSV row: cells containing comma, quote or newline are
// double-quoted with embedded quotes doubled (RFC 4180). Shared by the query
// and list subcommands' --csv output.
func quoteCSV(cells []string) []string {
	out := make([]string, len(cells))
	for i, c := range cells {
		if strings.ContainsAny(c, ",\"\n") {
			out[i] = "\"" + strings.ReplaceAll(c, "\"", "\"\"") + "\""
		} else {
			out[i] = c
		}
	}
	return out
}

// applyDegenerate copies the optimization.degenerate penalties (spot/opd/
// wavefront) onto an optimizer. Non-positive values keep the built-in defaults
// (spot 0.1, opd 0.01, wavefront 0.001 mm).
func applyDegenerate(opt *optimize.Optimizer, dg *types.DegenerateConfig) {
	if dg == nil {
		return
	}
	opt.SetDegenerate(dg.SpotValue, dg.OPDValue, dg.WavefrontValue)
}

// applySurfaceCrossing copies optimization.allow_surface_crossing onto the
// optimiser. An absent key keeps the optimiser's built-in default (enabled for
// optimisation traces); an explicit false restores the physical forward-only
// intersection rule during optimisation.
func applySurfaceCrossing(opt *optimize.Optimizer, oc *types.OptimizationConfig) {
	if opt == nil || oc == nil || oc.AllowSurfaceCrossing == nil {
		return
	}
	opt.SetAllowSurfaceCrossing(*oc.AllowSurfaceCrossing)
}

// applySurfaceGap copies optimization.surface_gap_margin/weight onto the
// optimiser. An absent margin keeps the optimiser's built-in small positive
// floor; an explicit 0 disables the implicit barrier (the final audit still
// reports crossing).
func applySurfaceGap(opt *optimize.Optimizer, oc *types.OptimizationConfig) {
	if opt == nil || oc == nil {
		return
	}
	if oc.SurfaceGapMargin == nil && oc.SurfaceGapWeight == 0 {
		return
	}
	margin := optimize.DefaultSurfaceGapMargin
	if oc.SurfaceGapMargin != nil {
		margin = *oc.SurfaceGapMargin
	}
	opt.SetSurfaceGapOptions(margin, oc.SurfaceGapWeight)
}

// applyMaxFieldRecovery copies optimization.max_field_recovery onto the
// optimiser. Absent keeps the default (opt-in: off).
func applyMaxFieldRecovery(opt *optimize.Optimizer, oc *types.OptimizationConfig) {
	if opt == nil || oc == nil || oc.MaxFieldRecovery == nil {
		return
	}
	opt.SetMaxFieldRecovery(oc.MaxFieldRecovery)
}

// minThroughputSettings resolves the threshold and weight of the generated
// min-throughput search constraint. optimization.min_throughput_ratio is the
// general knob for every optimiser command; for escape / pso a legacy
// optimization.escape.min_throughput_ratio or optimization.pso.min_throughput_ratio
// still supplies the threshold when the top-level key is absent. command
// selects which embedded section is consulted when both exist ("" checks both,
// escape first).
func minThroughputSettings(input types.Input, command string) (ratio, weight float64) {
	if input.Optimization == nil {
		return 0, 0
	}
	weight = input.Optimization.MinThroughputWeight
	if input.Optimization.MinThroughputRatio > 0 {
		return input.Optimization.MinThroughputRatio, weight
	}
	take := func(sec *types.GlobalConfig) bool {
		if sec != nil && sec.MinThroughputRatio > 0 {
			ratio = sec.MinThroughputRatio
			return true
		}
		return false
	}
	switch command {
	case "escape":
		if input.Optimization.Escape != nil {
			take(&input.Optimization.Escape.GlobalConfig)
		}
	case "pso":
		if input.Optimization.PSO != nil {
			take(&input.Optimization.PSO.GlobalConfig)
		}
	default:
		if input.Optimization.Escape != nil && take(&input.Optimization.Escape.GlobalConfig) {
			return ratio, weight
		}
		if input.Optimization.PSO != nil {
			take(&input.Optimization.PSO.GlobalConfig)
		}
	}
	return ratio, weight
}
