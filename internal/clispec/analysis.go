package clispec

// Analysis is the flag surface shared by `analysis <kind>`. Unused flags are
// harmlessly ignored by kinds that do not need them; the effective analysis
// kind and options are recorded in the result section.
var Analysis = Spec{Command: "analysis", Flags: []Flag{
	{Name: "config", Kind: String, Role: RoleSelector,
		Help: "select config by id (multi-config mode)"},
	GlassDirFlag,
	GlassFileFlag,
	{Name: "fields", Kind: IntList, Role: RoleSelector, Repeat: true,
		Help: "comma-separated field indices to analyse (default: all)"},
	{Name: "field-samples", Kind: Int, Role: RoleSetting,
		Help: "sample N equally spaced field angles from 0 to the maximum selected angle (0 = declared fields)"},
	{Name: "id", Kind: String, Role: RoleSelector,
		Help: "analysis result id (default: the kind name)"},
	{Name: "wavelengths", Kind: FloatList, Role: RoleSetting, Repeat: true,
		Help: "comma-separated wavelengths in mm (custom set)"},
	{Name: "wavelength-set", Kind: String, Role: RoleSetting,
		Help: "wavelength set: design | spectral | custom"},
	{Name: "wl", Kind: Float, Role: RoleSetting,
		Help: "reference wavelength in mm"},
	{Name: "num-rays", Kind: Int, Role: RoleSetting,
		Help: "pupil grid rays for spot-based sampling (default from chief.num_rays or 128)"},
	{Name: "rings", Kind: Int, Role: RoleSetting,
		Help: "polar pupil rings for relative illumination / encircled energy"},
	{Name: "spokes", Kind: Int, Role: RoleSetting,
		Help: "polar pupil spokes for relative illumination / encircled energy"},
	{Name: "aspect", Kind: String, Role: RoleSetting,
		Help: "TV distortion field aspect ratio (default 3:2, 35mm film 36x24)"},
	{Name: "projection", Kind: String, Role: RoleSetting,
		Help: "distortion reference projection: f-tan (default) | f-theta"},
	{Name: "grid", Kind: Bool, Role: RoleSetting,
		Help: "include the rectangular distortion grid in the distortion result"},
	{Name: "grid-n", Kind: Int, Role: RoleSetting,
		Help: "distortion grid divisions per axis (default 11)"},
	{Name: "field-angle", Kind: Float, Role: RoleSetting,
		Help: "field angle in degrees for Seidel evaluation (default: maximum declared field)"},
}}
