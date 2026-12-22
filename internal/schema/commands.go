package schema

import (
	"fmt"
	"io"
	"reflect"
	"strings"

	"github.com/hiroki/rayweaver/internal/types"
)

// Kind selects the input or the output schema of a subcommand.
type Kind string

const (
	Input  Kind = "input"
	Output Kind = "output"
)

// Valid reports whether k is input or output.
func (k Kind) Valid() bool { return k == Input || k == Output }

// SchemaSpec describes one emitted schema of a command. Exactly one of
// Sections, Type or Absent is used. Sections names the top-level document
// sections the schema lists (each is resolved from the pipeline document Go
// types); Type makes the root directly that Go type (tmm is not a pipeline
// document); Absent explains why the command has no schema of this kind.
type SchemaSpec struct {
	Sections []string
	Type     reflect.Type
	Absent   string
}

// Command is one schema-capable subcommand (topic plus optional subtopic).
type Command struct {
	Topic    string
	Subtopic string
	Summary  string
	Input    SchemaSpec
	Output   SchemaSpec
}

// Name is the command spelling ("chief", "seed sweep", "stop insert").
func (c *Command) Name() string {
	if c.Subtopic == "" {
		return c.Topic
	}
	return c.Topic + " " + c.Subtopic
}

// ResourcePath is the MCP resource path of a command's schema, e.g.
// "chief/input" or "seed/sweep/input".
func (c *Command) ResourcePath(kind Kind) string {
	if c.Subtopic == "" {
		return c.Topic + "/" + string(kind)
	}
	return c.Topic + "/" + c.Subtopic + "/" + string(kind)
}

// ResourceURI is the MCP resource URI of a command's schema.
func (c *Command) ResourceURI(kind Kind) string {
	return "rayweave://schema/" + c.ResourcePath(kind)
}

// Topic describes a schema topic and its subtopics.
type Topic struct {
	Name             string
	Summary          string
	Subtopics        []string
	SubtopicRequired bool
	SubtopicAliases  map[string]string
}

// AbsentError reports that a command has no schema of the requested kind.
type AbsentError struct {
	Command string
	Kind    Kind
	Reason  string
}

func (e *AbsentError) Error() string {
	return fmt.Sprintf("%s %s has no YAML schema: %s", e.Command, e.Kind, e.Reason)
}

func in(names ...string) SchemaSpec  { return SchemaSpec{Sections: names} }
func out(names ...string) SchemaSpec { return SchemaSpec{Sections: names} }
func noOutput(reason string) SchemaSpec {
	return SchemaSpec{Absent: reason}
}

var graphAliases = map[string]string{
	"spot-diagram":         "spot",
	"ray-fan":              "transverse",
	"fan":                  "transverse",
	"long":                 "longitudinal",
	"mtf-curve":            "mtf",
	"psf-map":              "psf",
	"psf-diagram":          "psf",
	"opd-line":             "opd",
	"wavefront-line":       "opd",
	"opd-heatmap":          "opd-map",
	"wavefront-map":        "opd-map",
	"powers":               "element-powers",
	"element-powers-chart": "element-powers",
	"all":                  "sheet",
	"overview":             "sheet",
	"a4":                   "sheet",
}

var topics = []Topic{
	{Name: "chief", Summary: "Chief rays and pupil-grid spot stats for each field"},
	{Name: "trace", Summary: "Trace rays through the document's configs", Subtopics: []string{"single"}},
	{Name: "paraxial", Summary: "Paraxial (first-order) analysis"},
	{Name: "zoom", Summary: "Per-config first-order and spot summary of a multi-config system"},
	{Name: "tmm", Summary: "Thin-film analysis by the transfer-matrix method"},
	{Name: "vignette", Summary: "Fit clear diameters and vignetting"},
	{Name: "plot", Summary: "Draw an SVG/PNG cross-section (no YAML output)"},
	{Name: "graph", Summary: "Draw spot/ray-fan/longitudinal/MTF/PSF/OPD graphs (no YAML output)",
		Subtopics:       []string{"spot", "transverse", "longitudinal", "mtf", "psf", "opd", "opd-map", "element-powers", "sheet"},
		SubtopicAliases: graphAliases},
	{Name: "spot", Summary: "Spot grids per field and wavelength"},
	{Name: "scale", Summary: "Scale every length so the EFL equals the target"},
	{Name: "optimize", Summary: "DLS optimisation of lens surfaces", Subtopics: []string{"snap"}},
	{Name: "escape", Summary: "Escape-function global optimisation", Subtopics: []string{"extract"}},
	{Name: "pso", Summary: "Particle-swarm global optimisation", Subtopics: []string{"extract"}},
	{Name: "seed", Summary: "Sobol + element-power initial-solution search",
		Subtopics: []string{"run", "sweep", "merge", "select"}, SubtopicRequired: true},
	{Name: "glass", Summary: "Rank, sweep, select, assign or merge catalog glasses",
		Subtopics: []string{"rank", "sweep", "select", "assign", "merge"}, SubtopicRequired: true},
	{Name: "stop", Summary: "Convert between a stated entrance pupil and a real plane stop",
		Subtopics: []string{"insert", "remove"}, SubtopicRequired: true},
	{Name: "cam", Summary: "First-order cam solve of a zoom", Subtopics: []string{"prune"}},
	{Name: "asphere", Summary: "Rank surfaces for asphere introduction and fit coefficients"},
	{Name: "psf", Summary: "Point-spread function analysis"},
	{Name: "focus", Summary: "Compare MTF/PSF/spot across focus conventions", Subtopics: []string{"mtf", "psf", "spot"}, SubtopicAliases: map[string]string{"mtf": "", "psf": "", "spot": ""}},
	{Name: "wavefront", Summary: "Wavefront analysis (paraboloid, sphere, Zernike)"},
	{Name: "import", Summary: "Import a lens from a foreign lens format (no YAML input)"},
	{Name: "export", Summary: "Export a document to a foreign lens format (no YAML output)"},
	{Name: "query", Summary: "Select values from a document or log (no fixed output)"},
	{Name: "clean", Summary: "Strip calculation results, keeping only configuration"},
	{Name: "list", Summary: "List document data (read-only view, no pipeline output)"},
}

var commands []*Command

func init() {
	allInput := typeSectionNames(inputType)
	allDoc := documentSectionNames()
	cleanOut := append(append([]string(nil), allInput...), "stop")
	graphIn := in("metadata", "glass_catalog", "coating_catalog", "spectrum", "configs",
		"chief", "rays", "chief_rays", "results", "paraxial_result", "psf_results",
		"spot_result", "wavefront_result", "psf", "focus", "wavefront", "vignette", "plot")
	graphOut := noOutput("graph writes SVG or PNG, not a pipeline document")

	common := []string{"metadata", "glass_catalog", "coating_catalog", "spectrum", "configs"}
	withChief := append(append([]string(nil), common...), "chief")

	commands = []*Command{
		{Topic: "chief", Summary: "Chief rays and pupil-grid spot stats for each field",
			Input:  in(withChief...),
			Output: out("chief_rays", "results", "configs")},
		{Topic: "trace", Summary: "Trace the document's rays through the configs",
			Input:  in(append(append([]string(nil), common...), "rays", "chief_rays")...),
			Output: out("results", "chief_rays", "configs")},
		{Topic: "trace", Subtopic: "single", Summary: "Trace one ray described by trace_single",
			Input:  in(append(append([]string(nil), common...), "rays", "trace_single")...),
			Output: out("results")},
		{Topic: "paraxial", Summary: "Paraxial (first-order) analysis",
			Input:  in(append(append([]string(nil), withChief...), "chief_rays", "paraxial")...),
			Output: out("paraxial_result")},
		{Topic: "zoom", Summary: "Per-config first-order and spot summary of a multi-config system",
			Input:  in(append(append([]string(nil), withChief...), "paraxial")...),
			Output: out("zoom_summary")},
		{Topic: "tmm", Summary: "Thin-film analysis by the transfer-matrix method",
			Input:  SchemaSpec{Type: reflect.TypeOf(types.TMMInput{})},
			Output: SchemaSpec{Type: reflect.TypeOf(types.TMMOutput{})}},
		{Topic: "vignette", Summary: "Fit clear diameters and vignetting",
			Input:  in(append(append([]string(nil), withChief...), "vignette")...),
			Output: out("vignetting_result", "configs")},
		{Topic: "plot", Summary: "Draw an SVG/PNG cross-section (no YAML output)",
			Input:  in(append(append([]string(nil), withChief...), "rays", "chief_rays", "results", "plot")...),
			Output: noOutput("plot writes SVG or PNG, not a pipeline document")},
		{Topic: "spot", Summary: "Spot grids per field and wavelength",
			Input:  in(append(append([]string(nil), withChief...), "paraxial", "rays", "chief_rays")...),
			Output: out("spot_result")},
		{Topic: "scale", Summary: "Scale every length so the EFL equals the target",
			Input:  in("metadata", "glass_catalog", "coating_catalog", "configs", "chief", "scale"),
			Output: out("configs", "chief", "scale")},
		{Topic: "clean", Summary: "Strip calculation results, keeping only configuration",
			Input:  SchemaSpec{Sections: allDoc},
			Output: SchemaSpec{Sections: cleanOut}},
		{Topic: "list", Summary: "List document data (read-only view, no pipeline output)",
			Input:  SchemaSpec{Sections: allDoc},
			Output: noOutput("list writes a read-only view or table, not a pipeline document")},
		{Topic: "query", Summary: "Select values from a document or log (no fixed output)",
			Input:  SchemaSpec{Sections: allDoc},
			Output: noOutput("query output depends on the selector/expression and is not a fixed pipeline document")},
		{Topic: "import", Summary: "Import a lens from a foreign lens format (no YAML input)",
			Input:  SchemaSpec{Absent: "import reads a foreign lens format (ZEMAX ZMX, CODE V SEQ, OSLO LEN, Optiland JSON or RayOptics ROA), not pipeline YAML"},
			Output: out("metadata", "glass_catalog", "coating_catalog", "spectrum", "configs", "chief", "chief_rays", "rays")},
		{Topic: "export", Summary: "Export a document to a foreign lens format (no YAML output)",
			Input:  SchemaSpec{Sections: allDoc},
			Output: noOutput("export writes a foreign lens format (ZMX/SEQ/LEN/optiland/rayoptics/ruby), not a pipeline document")},
		{Topic: "optimize", Summary: "DLS optimisation of lens surfaces",
			Input:  in(append(append([]string(nil), withChief...), "optimization", "vignette", "cam", "paraxial")...),
			Output: out("opt_results", "configs", "optimization", "glass_catalog")},
		{Topic: "optimize", Subtopic: "snap", Summary: "Snap model-glass variables to the nearest catalog glasses",
			Input:  in(append(append([]string(nil), withChief...), "optimization", "cam", "paraxial")...),
			Output: out("opt_results", "configs", "optimization", "glass_catalog")},
		{Topic: "escape", Summary: "Escape-function global optimisation",
			Input:  in(append(append([]string(nil), withChief...), "optimization")...),
			Output: out("global_result", "configs")},
		{Topic: "escape", Subtopic: "extract", Summary: "Extract one local minimum from an escape/pso result",
			Input:  in(append(append([]string(nil), withChief...), "optimization", "global_result")...),
			Output: out("configs", "chief", "optimization")},
		{Topic: "pso", Summary: "Particle-swarm global optimisation",
			Input:  in(append(append([]string(nil), withChief...), "optimization")...),
			Output: out("global_result", "configs")},
		{Topic: "pso", Subtopic: "extract", Summary: "Extract one local minimum from a pso result",
			Input:  in(append(append([]string(nil), withChief...), "optimization", "global_result")...),
			Output: out("configs", "chief", "optimization")},
		{Topic: "seed", Subtopic: "run", Summary: "Sobol-sample, repair, gate and rank starting designs",
			Input:  in(append(append([]string(nil), withChief...), "optimization", "cam", "paraxial")...),
			Output: out("configs", "seed_result", "seed_candidates", "gpu_adapters")},
		{Topic: "seed", Subtopic: "sweep", Summary: "Run a sequence of seed chunks and write a campaign",
			Input:  in(append(append([]string(nil), withChief...), "optimization", "cam", "paraxial")...),
			Output: out("seed_sweep_result", "seed_candidates", "gpu_adapters")},
		{Topic: "seed", Subtopic: "select", Summary: "Select starting points from a seed campaign",
			Input:  in(append(append([]string(nil), withChief...), "optimization", "cam", "paraxial", "rays", "seed_candidates", "seed_sweep_result", "seed_result")...),
			Output: out("seed_selection_result", "configs", "optimization")},
		{Topic: "seed", Subtopic: "merge", Summary: "Merge several seed campaign documents",
			Input:  in(append(append([]string(nil), withChief...), "optimization", "cam", "seed_candidates", "seed_sweep_result")...),
			Output: out("seed_sweep_result", "seed_candidates")},
		{Topic: "glass", Subtopic: "rank", Summary: "Rank catalog glasses for each model-glass slot",
			Input:  in(append(append([]string(nil), withChief...), "optimization", "paraxial")...),
			Output: out("glass_rank_result")},
		{Topic: "glass", Subtopic: "sweep", Summary: "Evaluate candidate glass combinations",
			Input:  in(append(append([]string(nil), withChief...), "optimization", "paraxial", "cam")...),
			Output: out("glass_sweep_result")},
		{Topic: "glass", Subtopic: "select", Summary: "Apply a selected glass combination",
			Input:  in(append(append([]string(nil), common...), "chief", "optimization", "glass_sweep_result", "glass_selection_result")...),
			Output: out("glass_selection_result", "glass_sweep_result", "configs")},
		{Topic: "glass", Subtopic: "assign", Summary: "Assign explicit catalog glasses to slots",
			Input:  in(append(append([]string(nil), common...), "chief", "optimization", "glass_sweep_result")...),
			Output: out("glass_assign_result", "configs")},
		{Topic: "glass", Subtopic: "merge", Summary: "Merge several glass sweep documents",
			Input:  in(append(append([]string(nil), common...), "chief", "optimization", "cam", "glass_sweep_result", "glass_selection_result")...),
			Output: out("glass_sweep_result", "glass_selection_result")},
		{Topic: "stop", Subtopic: "insert", Summary: "Materialize a stated entrance pupil as a real plane stop",
			Input:  in(append(append([]string(nil), withChief...), "optimization", "stop_insert")...),
			Output: out("stop", "stop_insert_result", "configs", "chief", "optimization")},
		{Topic: "stop", Subtopic: "remove", Summary: "Convert a physical stop back into a stated pupil",
			Input:  in(append(append([]string(nil), withChief...), "optimization")...),
			Output: out("stop_remove_result", "configs", "chief", "optimization")},
		{Topic: "cam", Summary: "First-order cam solve of a zoom",
			Input:  in(append(append([]string(nil), withChief...), "cam", "optimization")...),
			Output: out("cam_result", "configs")},
		{Topic: "cam", Subtopic: "prune", Summary: "Reduce the cam surface set",
			Input:  in(append(append([]string(nil), withChief...), "cam", "optimization")...),
			Output: out("cam_prune", "cam_result", "configs", "optimization")},
		{Topic: "asphere", Summary: "Rank surfaces for asphere introduction and fit coefficients",
			Input:  in(append(append([]string(nil), withChief...), "asphere_candidate")...),
			Output: out("asphere_candidate_result")},
		{Topic: "psf", Summary: "Point-spread function analysis",
			Input:  in(append(append([]string(nil), withChief...), "psf")...),
			Output: out("psf_results")},
		{Topic: "focus", Summary: "Compare MTF/PSF/spot across focus conventions",
			Input:  in(append(append([]string(nil), withChief...), "focus", "psf")...),
			Output: out("focus_comparison")},
		{Topic: "wavefront", Summary: "Wavefront analysis (paraboloid, sphere, Zernike)",
			Input:  in(append(append([]string(nil), withChief...), "wavefront")...),
			Output: out("wavefront_result")},
	}

	// The graph kinds share one schema: they all read the same document and
	// draw SVG/PNG. The bare topic resolves to the same shared entry.
	commands = append(commands, &Command{Topic: "graph", Summary: "Draw spot/ray-fan/longitudinal/MTF/PSF/OPD graphs (no YAML output)",
		Input: graphIn, Output: graphOut})
	for _, sub := range []string{"spot", "transverse", "longitudinal", "mtf", "psf", "opd", "opd-map", "element-powers", "sheet"} {
		commands = append(commands, &Command{Topic: "graph", Subtopic: sub,
			Summary: "Draw the " + sub + " graph (no YAML output)", Input: graphIn, Output: graphOut})
	}
}

// Commands returns every registered command in display order.
func Commands() []*Command {
	out := make([]*Command, len(commands))
	copy(out, commands)
	return out
}

// Topics returns every registered topic in display order.
func Topics() []Topic {
	out := make([]Topic, len(topics))
	copy(out, topics)
	return out
}

// typeSectionNames returns the top-level yaml keys of a document struct,
// skipping legacy decoders and inline embedded structs.
func typeSectionNames(t reflect.Type) []string {
	var names []string
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.PkgPath != "" || strings.HasPrefix(f.Name, "Legacy") {
			continue
		}
		tag := f.Tag.Get("yaml")
		if tag == "-" {
			continue
		}
		name, opts := parseYAMLOpts(tag)
		if opts.inline {
			continue
		}
		if name == "" {
			name = strings.ToLower(f.Name)
		}
		names = append(names, name)
	}
	return names
}

// documentSectionNames returns every section of a pipeline document: Input's
// sections followed by Output's own sections.
func documentSectionNames() []string {
	names := typeSectionNames(inputType)
	names = append(names, typeSectionNames(outputType)...)
	return names
}

func findTopic(name string) *Topic {
	for i := range topics {
		if topics[i].Name == name {
			return &topics[i]
		}
	}
	return nil
}

func findCommand(topic, subtopic string) *Command {
	for _, c := range commands {
		if c.Topic == topic && c.Subtopic == subtopic {
			return c
		}
	}
	return nil
}

// Resolve resolves a topic plus optional subtopic (aliases accepted for graph
// kinds) to its command. A topic that needs a subtopic returns an error naming
// the valid subtopics.
func Resolve(words ...string) (*Command, error) {
	if len(words) == 0 || words[0] == "" {
		return nil, fmt.Errorf("schema topic is required (run 'rayweave schema' to list topics)")
	}
	t := findTopic(words[0])
	if t == nil {
		return nil, fmt.Errorf("unknown schema topic %q (run 'rayweave schema' to list topics)", words[0])
	}
	switch len(words) {
	case 1:
		if t.SubtopicRequired {
			return nil, fmt.Errorf("%q needs a subtopic: %s", t.Name, strings.Join(t.Subtopics, " | "))
		}
		c := findCommand(t.Name, "")
		if c == nil {
			return nil, fmt.Errorf("%q has no default schema; use one of: %s", t.Name, strings.Join(t.Subtopics, " | "))
		}
		return c, nil
	case 2:
		sub := words[1]
		if t.SubtopicAliases != nil {
			if canon, ok := t.SubtopicAliases[sub]; ok {
				sub = canon
			}
		}
		c := findCommand(t.Name, sub)
		if c == nil {
			return nil, fmt.Errorf("unknown subtopic %q for %q (want %s)", words[1], t.Name, strings.Join(t.Subtopics, " | "))
		}
		return c, nil
	default:
		return nil, fmt.Errorf("schema takes a topic and an optional subtopic (got %q)", strings.Join(words, " "))
	}
}

// Spec returns the command's schema specification for kind or an AbsentError.
func (c *Command) Spec(kind Kind) (SchemaSpec, error) {
	var spec SchemaSpec
	switch kind {
	case Input:
		spec = c.Input
	case Output:
		spec = c.Output
	default:
		return SchemaSpec{}, fmt.Errorf("unknown schema kind %q (want input or output)", kind)
	}
	if spec.Absent != "" {
		return spec, &AbsentError{Command: c.Name(), Kind: kind, Reason: spec.Absent}
	}
	if spec.Type == nil && len(spec.Sections) == 0 {
		return spec, fmt.Errorf("internal: %s %s has no sections or type", c.Name(), kind)
	}
	return spec, nil
}

// Build creates the command's schema for kind.
func (c *Command) Build(kind Kind) (*Schema, error) {
	spec, err := c.Spec(kind)
	if err != nil {
		return nil, err
	}
	if spec.Type != nil {
		// A command whose whole document is one Go type (tmm).
		b := NewBuilder()
		root := b.inlineTypeSchema(spec.Type)
		root.Schema = Dialect
		root.ID = c.SchemaID(kind)
		root.Title = fmt.Sprintf("RayWeaver %s %s schema", c.Name(), kind)
		root.Defs = b.Defs()
		root.XSchemaVersion = SchemaVersion
		root.XCommand = c.Name()
		root.XKind = string(kind)
		if root.Description == "" {
			root.Description = c.Summary
		}
		return root, nil
	}

	b := NewBuilder()
	props := make(map[string]*Schema, len(spec.Sections))
	for _, name := range spec.Sections {
		sec, ok := b.SectionSchema(name)
		if !ok {
			return nil, fmt.Errorf("internal: %s: section %q has no Go type", c.Name(), name)
		}
		if sec.Description == "" {
			if d := sectionDescriptions[name]; d != "" {
				sec.Description = d
			}
		}
		props[name] = sec
	}
	verb := "read"
	if kind == Output {
		verb = "write"
	}
	root := &Schema{
		Schema:      Dialect,
		ID:          c.SchemaID(kind),
		Title:       fmt.Sprintf("RayWeaver %s %s schema", c.Name(), kind),
		Description: fmt.Sprintf("Partial schema for the pipeline YAML sections %s by %q. The sections listed here are strict inside; other top-level sections are allowed. Semantic rules (reference integrity, units, mutually exclusive settings) remain enforced by the parser and the subcommand.", verb, c.Name()),
		Type:        "object",
		Properties:  props,
		// Partial schema: unrelated top-level sections pass through unvalidated.
		AdditionalProperties: boolPtr(true),
		Defs:                 b.Defs(),
		XSchemaVersion:       SchemaVersion,
		XCommand:             c.Name(),
		XKind:                string(kind),
	}
	return root, nil
}

// inlineTypeSchema returns an inline object schema for a root struct type
// without placing the root type itself in $defs.
func (b *Builder) inlineTypeSchema(t reflect.Type) *Schema {
	t = derefType(t)
	if isSpecial(t) {
		return b.typeSchema(t)
	}
	if t.Kind() == reflect.Struct {
		return b.structSchema(t)
	}
	return b.typeSchema(t)
}

// MarshalCommand renders the schema of cmd/kind as indented JSON.
func MarshalCommand(c *Command, kind Kind) ([]byte, error) {
	s, err := c.Build(kind)
	if err != nil {
		return nil, err
	}
	return Marshal(s)
}

// LookupPath resolves an MCP resource path such as "chief/input",
// "seed/sweep/input" or "stop/insert/output". The last segment must be
// input or output; the preceding segments name the topic and subtopic.
func LookupPath(path string) (*Command, Kind, error) {
	path = strings.Trim(path, "/")
	if path == "" {
		return nil, "", fmt.Errorf("empty schema path")
	}
	parts := strings.Split(path, "/")
	last := parts[len(parts)-1]
	kind := Kind(last)
	if !kind.Valid() {
		return nil, "", fmt.Errorf("schema path %q must end in input or output", path)
	}
	c, err := Resolve(parts[:len(parts)-1]...)
	if err != nil {
		return nil, "", err
	}
	return c, kind, nil
}

// WriteIndex prints the topic index used by `rayweave schema` with no
// arguments.
func WriteIndex(w io.Writer) {
	fmt.Fprintln(w, "Usage: rayweave schema [<topic> [<subtopic>] [input|output]]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Prints the JSON Schema (draft 2020-12) for the pipeline YAML sections a")
	fmt.Fprintln(w, "subcommand reads (input, the default) or writes (output).")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "The schemas are partial: the sections listed for the command are strict")
	fmt.Fprintln(w, "inside, while other top-level sections are allowed. Semantic rules")
	fmt.Fprintln(w, "(reference integrity, units, mutually exclusive settings) are enforced by")
	fmt.Fprintln(w, "the parser and the subcommand, not by the schema.")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "  rayweave schema                       list the topics")
	fmt.Fprintln(w, "  rayweave schema chief                 input schema of chief")
	fmt.Fprintln(w, "  rayweave schema chief output          output schema of chief")
	fmt.Fprintln(w, "  rayweave schema seed sweep input      input schema of seed sweep")
	fmt.Fprintln(w, "  rayweave schema stop insert output    output schema of stop insert")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Topics:")
	row := func(indent, name string, c *Command) {
		inKind, outKind := "input", "output"
		if c.Input.Absent != "" {
			inKind = "-"
		}
		if c.Output.Absent != "" {
			outKind = "-"
		}
		fmt.Fprintf(w, "%s%-22s %-6s %-6s %s\n", indent, name, inKind, outKind, c.Summary)
	}
	for _, t := range topics {
		parent := findCommand(t.Name, "")
		if parent != nil {
			row("  ", t.Name, parent)
		}
		if len(t.Subtopics) == 0 {
			continue
		}
		if parent == nil {
			fmt.Fprintf(w, "  %s\n", t.Name)
			fmt.Fprintf(w, "    subtopics: %s\n", strings.Join(t.Subtopics, " | "))
		}
		for _, sub := range t.Subtopics {
			c := findCommand(t.Name, sub)
			if c == nil {
				continue
			}
			row("    ", sub, c)
		}
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Run 'rayweave help schema' or see docs/schema.md for details.")
}
