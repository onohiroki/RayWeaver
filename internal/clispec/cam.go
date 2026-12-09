package clispec

// Cam is the flag surface of `rayweave cam`.
var Cam = Spec{Command: "cam", Flags: []Flag{
	{Name: "config", Kind: String, Role: RoleSelector,
		Help: "solve only this config by id (default: every active config)"},
	{Name: "glass-dir", Kind: String, Role: RoleSetting,
		Help: "AGF glass catalog directory"},
	{Name: "wl", Kind: Float, Role: RoleSetting, YAML: "chief.reference_wavelength",
		Help: "reference wavelength in mm for the paraxial solve"},
	{Name: "max-iter", Kind: Int, Role: RoleSetting, YAML: "cam.max_iterations",
		Help: "maximum solver iterations (default: cam.max_iterations, else 50)"},
	{Name: "tolerance", Kind: Float, Role: RoleSetting, YAML: "cam.tolerance",
		Help: "convergence tolerance on the residuals in mm (default: cam.tolerance, else 1e-9)"},
	{Name: "verbose", Kind: Bool, Role: RoleAction,
		Help: "print one line per accepted solver iteration to stderr"},
}}

// CamPrune is the flag surface of `rayweave cam prune`. It shares the cam
// settings, and the mode flags select how much of the surface set is dropped.
var CamPrune = Spec{Command: "cam prune", Flags: []Flag{
	{Name: "config", Kind: String, Role: RoleSelector,
		Help: "score only this config by id (default: every active config)"},
	{Name: "glass-dir", Kind: String, Role: RoleSetting,
		Help: "AGF glass catalog directory"},
	{Name: "wl", Kind: Float, Role: RoleSetting, YAML: "chief.reference_wavelength",
		Help: "reference wavelength in mm for the paraxial solve"},
	{Name: "max-iter", Kind: Int, Role: RoleSetting, YAML: "cam.max_iterations",
		Help: "maximum solver iterations (default: cam.max_iterations, else 50)"},
	{Name: "tolerance", Kind: Float, Role: RoleSetting, YAML: "cam.tolerance",
		Help: "convergence tolerance on the residuals in mm (default: cam.tolerance, else 1e-9)"},
	{Name: "drop-one", Kind: Bool, Role: RoleAction,
		Help: "drop exactly one airspace; the default mode"},
	{Name: "count", Kind: Int, Role: RoleAction,
		Help: "keep this many airspaces (mutually exclusive with --drop-one/--min-count)"},
	{Name: "min-count", Kind: Bool, Role: RoleAction,
		Help: "find the fewest airspaces that still converge (mutually exclusive with --count/--drop-one)"},
	{Name: "keep", Kind: IntList, Role: RoleAction,
		Help: "surface IDs that must stay cam variables"},
	{Name: "freeze", Kind: IntList, Role: RoleAction,
		Help: "surface IDs that must be fixed"},
	{Name: "max-travel", Kind: Float, Role: RoleAction,
		Help: "largest stroke a kept airspace may need, in mm (0 = no limit)"},
	{Name: "fix", Kind: String, Role: RoleAction,
		Help: "fixed value for a dropped airspace: reference (default) | search | keep"},
	{Name: "verbose", Kind: Bool, Role: RoleAction,
		Help: "print the rank analysis and every candidate to stderr"},
}}
