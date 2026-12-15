package clispec

// Scale is the flag surface of `rayweave scale`.
var Scale = Spec{Command: "scale", Flags: []Flag{
	{Name: "config", Kind: String, Role: RoleSelector,
		Help: "select config by id (multi-config mode); its EFL sets the scale for all configs"},
	GlassDirFlag,
	GlassFileFlag,
	{Name: "efl", Kind: Float, Role: RoleSetting, YAML: "scale.efl",
		Help: "target effective focal length in mm"},
}}
