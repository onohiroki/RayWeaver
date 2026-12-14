package clispec

// Graph is the common flag surface of `rayweave graph <kind>`. The kind is a
// positional sub-sub-command (spot, transverse, longitudinal, mtf, psf, opd, opd-map), not a flag.
var Graph = Spec{Command: "graph", Flags: []Flag{
	{Name: "output", Short: "o", Kind: String, Role: RoleOutput, MCPSkip: true,
		Help: "output file (.svg or .png); stdout then carries the pipeline YAML"},
	{Name: "config", Kind: String, Role: RoleSelector,
		Help: "select a config by id"},
	{Name: "fields", Kind: IntList, Role: RoleSelector, Repeat: true,
		Help: "field indexes to draw (default: all)"},
	{Name: "field-samples", Kind: Int, Default: 11, Role: RoleOutput,
		Help: "field angles to sample for graph longitudinal when the vertical axis is field angle (default 11)"},
	{Name: "y-axis", Kind: String, Default: "auto", Role: RoleOutput,
		Help: "longitudinal vertical axis: auto | image-height | field-angle"},
	{Name: "mtf-file", Kind: StringList, Role: RoleSetting, Repeat: true,
		Help: "reuse a psf --yaml file for graph mtf (repeatable; default: psf_results[].output_file)"},
	{Name: "psf-file", Kind: StringList, Role: RoleSetting, Repeat: true,
		Help: "reuse a psf --yaml file for graph psf (repeatable; default: psf_results[].output_file)"},
	{Name: "wavefront-file", Kind: StringList, Role: RoleSetting, Repeat: true,
		Help: "reuse a wavefront --yaml file for graph opd / opd-map (repeatable; default: wavefront_result.fields[].output_file)"},
	{Name: "mtf-x-axis", Kind: String, Default: "frequency", Role: RoleOutput,
		Help: "graph mtf horizontal axis: frequency (default) | field-angle"},
	{Name: "mtf-field-axis", Kind: String, Default: "auto", Role: RoleOutput,
		Help: "field-angle x axis: auto | image-height | field-angle"},
	{Name: "frequencies", Kind: FloatList, Role: RoleSetting, Repeat: true,
		Help: "spatial frequencies (cycles/mm) for graph mtf field-axis mode (default 10)"},
	{Name: "width", Kind: Float, Default: 1100, Role: RoleOutput,
		Help: "canvas width in pixels"},
	{Name: "scale", Kind: Float, Default: 1, Role: RoleOutput,
		Help: "PNG pixel scale (1 = normal, 2 = retina)"},
	{Name: "embed-document", Kind: Bool, Role: RoleOutput,
		Help: "embed the input document in a file SVG (stdout SVG always embeds it)"},
}}
