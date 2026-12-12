package clispec

import (
	"github.com/hiroki/rayweaver/internal/types"
	"github.com/hiroki/rayweaver/internal/vignette"
)

// Vignette is the flag surface of `rayweave vignette`.
var Vignette = Spec{Command: "vignette", Flags: []Flag{
	{Name: "config", Kind: String, Role: RoleSelector,
		Help: "select config by id (multi-config mode)"},
	{Name: "glass-dir", Kind: String, Role: RoleSetting,
		Help: "AGF glass catalog directory or .agf file"},
	{Name: "iterations", Kind: Int, Role: RoleSetting, YAML: "vignette.iterations",
		Help: "number of diameter/pupil passes (default 3, else vignette.iterations)"},
	{Name: "min-glass-path", Kind: Float, Default: vignette.DefaultMinGlassPath, Role: RoleSetting, YAML: "vignette.min_glass_path",
		Help: "minimum glass path (edge thickness) below which a ray fails, applied to every glass element (mm)"},
	{Name: "clearance-mm", Kind: Float, Default: vignette.DefaultClearanceMM, Role: RoleSetting, YAML: "vignette.clearance_mm",
		Help: "clearance added to each side of the fitted clear diameter (mm)"},
	{Name: "freeze", Kind: Bool, Role: RoleAction,
		Help: "turn fit-managed surfaces into fixed ones (computed_diameter -> diameter)"},
	// Resolved with its YAML fallback and written back unconditionally by the
	// command, because it is shared with chief and paraxial.
	{Name: "wl", Kind: Float, Default: types.DefaultWavelength, Role: RoleSetting,
		Help: "reference wavelength in mm for grid ray tracing"},
}}
