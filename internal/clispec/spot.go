package clispec

// Spot is the flag surface of `rayweave spot`: per-field, per-wavelength spot
// data for `graph spot` (and for query/list).
var Spot = Spec{Command: "spot", Flags: []Flag{
	{Name: "config", Kind: String, Role: RoleSelector,
		Help: "select a config by id"},
	{Name: "fields", Kind: IntList, Role: RoleSelector, Repeat: true,
		Help: "field indexes to sample (default: all)"},
	{Name: "wavelengths", Kind: FloatList, Role: RoleSetting, Repeat: true,
		Help: "comma-separated wavelengths in mm (default: config wavelengths, else reference)"},
	{Name: "wavelength-set", Kind: String, Role: RoleSetting,
		Help: "wavelength set: design (config wavelengths with weights) | spectral (document spectrum) | custom"},
	{Name: "num-rays", Kind: Int, Role: RoleSetting,
		Help: "pupil-grid rays per field (default: chief.num_rays, else 512)"},
	{Name: "glass-dir", Kind: String, Role: RoleSetting,
		Help: "AGF glass catalog directory"},
}}
