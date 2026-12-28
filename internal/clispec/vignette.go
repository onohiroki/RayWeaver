package clispec

import (
	"github.com/onohiroki/rayweaver/internal/types"
	"github.com/onohiroki/rayweaver/internal/vignette"
)

// Vignette is the flag surface of `rayweave vignette`.
var Vignette = Spec{Command: "vignette", Flags: []Flag{
	{Name: "config", Kind: String, Role: RoleSelector,
		Help: "select config by id (multi-config mode)"},
	GlassDirFlag,
	GlassFileFlag,
	{Name: "iterations", Kind: Int, Role: RoleSetting, YAML: "vignette.iterations",
		Help: "number of diameter/pupil passes (default 3, else vignette.iterations)"},
	{Name: "clearance-mm", Kind: Float, Default: vignette.DefaultClearanceMM, Role: RoleSetting, YAML: "vignette.clearance_mm",
		Help: "clearance added to each side of the fitted clear diameter (mm)"},
	{Name: "freeze", Kind: Bool, Role: RoleAction,
		Help: "turn fit-managed surfaces into fixed ones (computed_diameter -> diameter)"},
	// Resolved with its YAML fallback and written back unconditionally by the
	// command, because it is shared with chief and paraxial.
	{Name: "wl", Kind: Float, Default: types.DefaultWavelength, Role: RoleSetting,
		Help: "reference wavelength in mm for grid ray tracing"},
}}
