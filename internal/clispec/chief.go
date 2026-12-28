package clispec

import (
	"github.com/onohiroki/rayweaver/internal/types"
)

// Chief is the flag surface of `rayweave chief`.
var Chief = Spec{Command: "chief", Flags: []Flag{
	{Name: "config", Kind: String, Role: RoleSelector,
		Help: "select config by id (multi-config mode)"},
	{Name: "all-configs", Kind: Bool, Role: RoleSelector,
		Help: "compute every active config (document order) and write per-config chief_rays/rays"},
	{Name: "configs", Kind: String, Role: RoleSelector,
		Help: "configs to compute, comma-separated ids or 0-based indexes (implies --all-configs)"},
	{Name: "pass-through", Kind: Int, Role: RoleAction,
		Help: "constrain the chief ray to pass through (0,0) centre of surface N"},
	{Name: "chief-ray", Kind: String, Role: RoleSetting,
		YAML: "chief.chief_ray_definition",
		Help: "chief-ray definition: paraxial_entrance_pupil | entrance_pupil_centre | centroid | vignetting_centre (empty = chief.chief_ray_definition)"},
	{Name: "clear-aperture", Kind: Bool, Role: RoleAction,
		Help: "fit the clear diameters: write computed_diameter on every surface except the stop (a report on fixed surfaces, the realised aperture on fit surfaces)"},
	{Name: "clearance-mm", Kind: Float, Default: 0.2, Role: RoleAction,
		Help: "clearance added to each side of the beam footprint in mm"},
	{Name: "clear-aperture-rays", Kind: Int, Role: RoleAction,
		Help: "ray count for --clear-aperture beam tracing (0 = chief.num_rays)"},
	{Name: "freeze", Kind: Bool, Role: RoleAction,
		Help: "with --clear-aperture, turn fit-managed surfaces into fixed ones (computed_diameter -> diameter)"},
	{Name: "preserve-rays", Kind: Bool, Role: RoleAction,
		Help: "with --clear-aperture, keep the existing rays section instead of replacing it with chief rays"},
	{Name: "marginal-rays", Kind: Bool, Default: true, Role: RoleAction,
		Help: "extract the marginal rays (max/min image Y) for trace/plot (default: on; off when --ray-fan/--fan-plane/--fan-rotation is given unless explicitly set)"},
	{Name: "ray-fan", Kind: Bool, Role: RoleAction,
		Help: "compute the ray fan (transverse aberration) of every field"},
	{Name: "fan-plane", Kind: String, Role: RoleAction,
		Help: "fan plane: yz or xz (implies ray-fan)"},
	{Name: "fan-rotation", Kind: FloatList, Role: RoleAction, Repeat: true,
		Help: "fan planes rotated by DEG around Z (implies ray-fan)"},

	// Brightness and entrance-pupil position are separate settings. --epd and
	// --fnum set the aperture specification and leave the pupil mode alone (an
	// aperture_stop solves its clear diameter from them); --epz selects the
	// entrance_pupil_position mode.
	{Name: "epd", Kind: Float, Role: RoleSetting,
		Help: "entrance-pupil diameter in mm (sets chief.aperture; an aperture_stop's clear diameter is solved from it)"},
	{Name: "fnum", Kind: Float, Role: RoleSetting,
		Help: "F-number N; entrance-pupil diameter = |paraxial EFL| / N"},
	{Name: "epz", Kind: Float, Role: RoleSetting,
		Help: "entrance-pupil axial position Z in mm (switches chief.pupil to entrance_pupil_position)"},

	{Name: "wl", Kind: Float, Default: types.DefaultWavelength, Role: RoleSetting, Always: true,
		Help: "reference wavelength in mm for grid ray tracing"},
	{Name: "wavelengths", Kind: FloatList, Role: RoleSetting, Repeat: true,
		Help: "explicit per-wavelength stats list in mm (custom set)"},
	{Name: "wavelength-set", Kind: String, Role: RoleSetting,
		Help: "per-wavelength stats set: design | spectral | custom"},
	GlassDirFlag,
	GlassFileFlag,
}}
