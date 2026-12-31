package main

import (
	"fmt"
	"strings"
)

// printHelpText writes a help string verbatim (wrapping fmt.Print so go vet's
// printf check does not mistake format directives in the text for a Printf).
func printHelpText(s string) {
	fmt.Print(s)
}

// printStopHelp prints the overview or one action's manual. "rayweave help
// stop" is the overview; "rayweave help stop insert|remove" (or "rayweave stop
// <action> --help") is the detail.
func printStopHelp(action string) {
	switch action {
	case "insert":
		printHelpText(stopInsertHelp)
	case "remove":
		printHelpText(stopRemoveHelp)
	case "":
		printHelpText(stopOverviewHelp)
	default:
		errExitf("Error: unknown stop action %q (want insert | remove)", action)
	}
}

const stopOverviewHelp = `Usage: rayweave stop insert [OPTIONS] < lens-with-entrance-pupil.yaml > lens-with-stop.yaml
       rayweave stop remove [OPTIONS] < lens-with-stop.yaml > lens-with-entrance-pupil.yaml

Converts between the two ways a document states where the entrance pupil is.
An action is required.

  insert   Convert the stated entrance-pupil plane (chief.pupil mode
           entrance_pupil_position, or the derived pupil of a document that
           declares none) into a real plane stop: solve the stop plane whose
           paraxial image is the requested pupil, insert it in every config,
           and rewrite chief.pupil to aperture_stop.

  remove   Convert a physical stop back into the stated plane: delete the stop
           surface, splice it out of explicit ray paths, repoint every setting
           that named it, and declare the plane its paraxial image.

Both actions preserve the beam, the F-number and the per-field vignetting
definitions, strip computed results (a surface and the ray paths change) and
report what they did.

Common options:
  --config ID      reference config by id (default: the first config)
  --wl MM          reference wavelength for the paraxial pupil solve (written
                     back only when given)
  --glass-dir DIR  AGF glass catalog directory
  --glass-file FILE  AGF glass catalog file (repeatable)
  --no-verify      skip the chief-ray spot-RMS comparison before/after
  --dry-run        report the planned conversion without modifying the document

insert only:
  --anchor MODE    placement in the other configs: rear (default) | front
  --id N           surface ID to insert (0 = one above the largest ID)

Run 'rayweave help stop insert' or 'rayweave help stop remove' for the YAML
sections, output sections, examples and errors.
`

const stopInsertHelp = `Usage: rayweave stop insert [--config ID] [--anchor rear|front] [--id N]
                           [--wl MM] [--glass-dir DIR] [--no-verify] [--dry-run]
                           < lens-with-entrance-pupil.yaml > lens-with-stop.yaml

Materializes a declared entrance-pupil plane (chief.pupil mode
entrance_pupil_position, or the derived pupil of a document that declares
none) as a real plane stop. The entrance pupil is an object-space plane and
diameter, so the stop is not simply placed at the pupil plane: the surfaces in
front of the stop image it, and a stop at the pupil plane with the pupil
diameter would change the delivered beam. The command solves for the plane
inside an air gap whose paraxial image is the requested entrance pupil and sets
the clear diameter to the pupil diameter divided by the front-group
magnification, so the beam, F-number and per-field vignetting definitions are
unchanged. chief.pupil is then rewritten to aperture_stop and chief.aperture
(the brightness specification) is preserved.

In a multi-config (zoom) document the reference config's stop plane is solved
and the other configs follow the anchor rule, with the diameter computed from
each config's effective aperture. One physical stop cannot hold every
zoom position's pupil position, so each config's resulting entrance pupil is
reported.

Options:
  --config ID      reference config by id (default: the first config)
  --anchor MODE    placement in the other configs: rear (default; keep the
                     distance to the surface behind the stop) | front (keep the
                     distance to the surface in front). front is an error when
                     the reference stop becomes the first surface (the
                     entrance pupil at Z <= 0), because there is no front
                     surface then.
  --id N           surface ID to insert (0 = one above the largest ID)
  --wl MM          reference wavelength for the paraxial pupil solve (written
                     back only when given)
  --glass-dir DIR  AGF glass catalog directory
  --glass-file FILE  AGF glass catalog file (repeatable)
  --no-verify      skip the chief-ray spot-RMS comparison before/after
  --dry-run        report the planned stop without modifying the document

Input YAML — stop_insert section (optional; flags override and the effective
values are written back):
  stop_insert:
    anchor: rear     # rear (default) | front
    id: 0            # 0 = one above the largest existing ID

What is written:
  - the stop surface (plane, air, fixed diameter, role: stop) in every
    config's surface list;
  - chief.pupil rewritten to {mode: aperture_stop, stop_surface: N};
  - optimisation variables that targeted the entrance pupil are removed;
  - computed result sections (chief_rays, results, paraxial_result, ...) are
    stripped like 'clean' (stored rays describe the pre-conversion geometry);
  - stop_insert_result: the entrance pupil, per-config stop plane/diameter,
    magnification, resulting entrance pupil and errors, the verification, and
    warnings.

The inverse is 'rayweave stop remove', which deletes the surface again.

Example:
  rayweave escape extract --index 0 < run.yaml \
    | rayweave clean | rayweave stop insert | rayweave paraxial
`

const stopRemoveHelp = `Usage: rayweave stop remove [--config ID] [--wl MM] [--glass-dir DIR]
                            [--no-verify] [--dry-run]
                            < lens-with-stop.yaml > lens-with-entrance-pupil.yaml

Deletes the physical stop surface and restores a stated entrance-pupil plane.
The declared plane and diameter are the stop's paraxial image measured before
the removal, so the beam, the F-number and the per-field vignetting definitions
are unchanged. Unlike 'chief --epz' (which only rewrites the declaration and
leaves the stop in the beam), this command removes the surface:

  - the air gap the plane occupied is folded back into the surface in front of
    it; when the stop was the first surface, the absolute-Z inputs are shifted
    back by its thickness (fields[].object_z, pass_through.coordinate.z,
    rays[].initial.origin.z, trace_single.origin / aim, cam.image_plane_z);
  - chief.pupil becomes {mode: entrance_pupil_position, axial_position: EP Z};
    chief.aperture is kept (brightness is a separate setting), and a per-config
    pupil / aperture is written where a zoom position differs;
  - every setting that named the removed surface is repaired: explicit ray
    paths lose the ID; pass_through, variables, constraints, power_solve,
    merits' surface_set, glass_surfaces, cam.surfaces, asphere candidates and
    ray_paths stop_surface are dropped or cleared with a warning; a reference
    surface (chief, psf, focus, wavefront, back_focus_solve) or cam.image_plane
    that names the stop is an error;
  - the stop section and the computed results are removed, and
    stop_remove_result records the removed surface, the merged gap, the frame
    shift, the declared pupil, the verification and the warnings.

Options:
  --config ID      reference config by id (default: the first config)
  --wl MM          reference wavelength for the paraxial pupil solve (written
                     back only when given)
  --glass-dir DIR  AGF glass catalog directory
  --glass-file FILE  AGF glass catalog file (repeatable)
  --no-verify      skip the chief-ray spot-RMS comparison before/after
  --dry-run        report the planned removal without modifying the document

Input requirements:
  - chief.pupil (or configs[].pupil) must be an aperture_stop in every config,
    pointing at the same surface;
  - the stop must be a zero-power plane in an air gap: no curvature, no
    coefficients, no decenter, air on both sides, and a fixed diameter;
  - chief.reference_surface must not be the stop.

Examples:
  rayweave stop remove < stopped.yaml | rayweave paraxial
  rayweave stop remove --config wide --dry-run < zoom.yaml
`

const camPruneHelp = `Usage: rayweave cam prune [OPTIONS] < zoom.yaml

Reduces the cam surface set: chooses which airspaces declared in cam.surfaces
must stay variables, fixes the rest, and solves the reduced cam so the zoom
keeps its EFL targets on one fixed image plane with fewer moving barrels.

The choice is not "the airspace that moved least": the minimum-norm cam moves
an effective airspace least, so little motion is a reason to keep it. Every
candidate subset is re-solved and scored:
  1. all positions converge, and
  2. no airspace sits at the thickness floor, then
  3. the smallest stroke the kept airspaces need across the positions.
The enumeration and the comparisons are fixed, so two runs choose the same cam.

Options:
  --drop-one           drop exactly one airspace (the default mode)
  --count N            keep N airspaces (must be smaller than the current set)
  --min-count          find the fewest airspaces that still converge
                       (exhaustive; at most 12 cam surfaces)
  --keep IDS           comma-separated surface IDs that must stay variables
  --freeze IDS         comma-separated surface IDs that must be fixed
  --max-travel MM      reject a candidate whose kept airspaces need a longer
                       stroke than this (default: no limit)
  --variables MODE     repair the thickness variables of a dropped airspace:
                         deactivate  active: false, kept for inspection (default)
                         keep        leave them active and warn
                         remove      delete the variable and its links
                       variable links that source a repaired variable are
                       repaired too (a dangling link is applied as zero)
  --min-airspace MM    lower bound every cam airspace must stay at, in mm
                       (default: cam.min_airspace, else 0 = no bound)
  --infer              infer cam.surfaces / cam.targets from the document's
                       optimization declarations before pruning; the concrete
                       values are written back and the flag is cleared
  --infer-airspaces    use every airspace of the solved positions as the
                       candidate pool (the image plane is excluded), then prune;
                       targets and min_airspace are inferred as with --infer.
                       There is no YAML counterpart: list the IDs in
                       cam.surfaces instead.
  --fix POLICY         fixed value for a dropped airspace:
                         reference  the first solved position's solved value
                                    (the default; one spacer everywhere)
                         search     sample the span the full solve asked of it
                         keep       leave each position's value (diagnostic:
                                    the reduced airspaces still move)
  --config ID          score only this position (a selector, not a setting)
  --wl MM              reference wavelength in mm for the paraxial solve
                       (default: chief.reference_wavelength, else 0.00058756)
  --max-iter N         maximum solver iterations (default: cam.max_iterations,
                       else 50)
  --tolerance T        convergence tolerance on the residuals in mm (default:
                       cam.tolerance, else 1e-9)
  --verbose            print the rank analysis and every candidate to stderr
  --glass-dir DIR      AGF glass catalog directory
  --glass-file FILE    AGF glass catalog file (repeatable)

Output:
  The document with cam.surfaces reduced and each dropped airspace fixed at one
  thickness in every solved position, plus
    cam_prune:   applied, mode, the kept surfaces and the dropped ones with
                 their fixed thickness (absent when the values were kept);
    cam_result:  the reduced solve, the same schema 'cam' writes.
  When no candidate is feasible, cam.surfaces and every thickness are left
  untouched, cam_prune reports applied: false with the reason, no cam_result is
  written, the reason is on stderr, and the exit status is still 0.

  Targets are inferred as: active efl constraint, else a declared cam.targets
  entry, else the current |EFL| (the last resort does not overwrite a declared
  target).

  A chosen airspace upstream of, or directly after, the stop surface is
  reported: moving it changes the pupil and f-number between positions, which
  cam does not model.

  Dropped airspaces are repaired in the optimization section (--variables):
  deactivate (default) sets active: false on the thickness variables, keep
  warns, remove deletes them; variable_links that source a repaired variable are
  repaired too. An airspace that stays a cam variable and is also an active
  thickness variable is reported: cam_solve overrides it, optimize would move it.

  The input file is never modified; the document goes to stdout like every
  other pipeline stage.

Examples:
  rayweave cam prune < zoom.yaml > cam3.yaml
  rayweave cam prune --drop-one --freeze 4 < zoom.yaml | rayweave zoom
  rayweave cam prune --min-count --keep 2,6 < zoom.yaml
  rayweave cam prune --count 3 --fix search < zoom.yaml > cam3.yaml
`

func printHelp(cmd string) {
	if strings.HasPrefix(cmd, "analysis ") &&
		cmd != "analysis spot" && cmd != "analysis psf" && cmd != "analysis wavefront" {
		cmd = "analysis"
	}
	switch cmd {
	case "macro":
		printHelpText(macroHelpText)
	case "chief":
		fmt.Print(`Usage: rayweave chief [--config ID] [--pass-through N] < system.yaml

Determines chief rays for each field.

Options:
  --config ID          select config by id (multi-config mode)
  --all-configs        compute every active config (document order, every
                         config when none is active) and write each config's
                         chief_rays / marginal rays into configs[]
  --configs "id1,..."  configs to compute, by id or 0-based index
                         (comma-separated; implies --all-configs)
  --pass-through N     constrain chief ray to pass through (0,0) centre of
                         surface N (overrides YAML pass_through.surface)
  --chief-ray NAME     chief-ray definition: paraxial_entrance_pupil |
                         entrance_pupil_centre | centroid | vignetting_centre
                         (empty = chief.chief_ray_definition)
  --clear-aperture     trace grid rays (all fields) through every surface and
                         write computed_diameter = 2x max radial extent +
                         2x --clearance-mm on every surface except the stop
                         (a fixed surface's report is capped at its diameter)
  --clearance-mm 0.2   clearance added to each side of the fitted clear
                         diameter (mm, default 0.2)
  --freeze             with --clear-aperture, turn fit-managed surfaces into
                         fixed ones (computed_diameter -> diameter)
  --clear-aperture-rays N  ray count for --clear-aperture beam tracing
                         (default: chief.num_rays); use a dense grid for
                         accurate footprints
  --preserve-rays      with --clear-aperture, keep the existing 'rays' section
                         instead of replacing it with chief rays, and omit
                         chief_rays from the output
  --marginal-rays      extract marginal (max/min) rays and append them to
                         rays[] (and traced results[]). Default: on, except
                         when --ray-fan/--fan-plane/--fan-rotation is given
                         without an explicit --marginal-rays. Use
                         --marginal-rays=false for chief-ray-only output
  --ray-fan            compute ray fan (transverse aberration) for each field
                         (YZ + XZ planes, all fields)
  --fan-plane yz|xz    compute only the YZ (meridional) or XZ (sagittal) fan
                         (implies --ray-fan)
  --fan-rotation DEG   compute fan(s) in planes rotated by DEG around Z
                         (0 = XZ, 90 = YZ; implies --ray-fan; repeatable or
                         space-separated: --fan-rotation 0 45 90)
  --epd D              entrance-pupil diameter (mm): sets chief.aperture. An
                         aperture_stop's clear diameter is solved from it; the
                         pupil mode is unchanged
  --fnum N             F-number N; sets chief.aperture.f_number, i.e. EPD =
                         |paraxial EFL| / N
  --epz Z              entrance-pupil axial position Z (mm); switches
                         chief.pupil to mode entrance_pupil_position
  --wl 0.00058756      reference wavelength (mm; overrides chief.reference_wavelength)
  --wavelengths W1,... explicit per-wavelength stats list (custom set)
  --wavelength-set S   per-wavelength stats set: design | spectral | custom

Input YAML — chief section:
  fields:
    - angle: 10.0              # field angle (degrees)
      direction: [0, 1]        # [dx, dy] field vector (default [0, 1])
    - image_height: 17.666     # or specify by image height (mm)
    - height: 10.0             # or object height (mm, finite conjugate)
      object_z: -500           #   object plane Z (default -1000)

  reference_surface: 8         # surface ID for centroid/image height
  wavelength_set: design       # per-wavelength stats: design | spectral | custom
  num_rays: 512                # pupil samples (≈ √n × √n)
  grid_type: polar             # pupil grid: polar | square | hex
  dump_map: false              # output per-ray spot data (grid_points)
  wavelength: 0.00058756       # reference wavelength (mm); overridden by --wl

  pass_through:                # optional: constrain chief ray to pass
    surface: 3                 #   through a specific surface coordinate
    coordinate: [0, 0, 0]      #   (default [0, 0, 0] = surface centre)

  pupil:                       # optional: where the entrance pupil is
    mode: aperture_stop        #   aperture_stop | entrance_pupil_position
    stop_surface: 5            #   aperture_stop: the stop's paraxial image
  # OR
  pupil:
    mode: entrance_pupil_position
    axial_position: 12.5       #   pupil Z (mm); every field's chief ray passes
                               #   through (0,0,axial_position)
  aperture:                    # optional: the brightness specification
    entrance_pupil_diameter: 12.5   # exactly one of
    # f_number: 4.0                 #   EPD | F-number | numerical aperture
    # numerical_aperture: 0.25

Output: augmented YAML with chief_rays[] section.
  Pipe into "rayweave trace" to trace each chief ray through the system.

With --all-configs (or --configs), each selected config's fields and design
  wavelengths drive its own chief pass, and the results are stored per config
  (configs[].chief_rays, configs[].rays for --marginal-rays, and traced
  configs[].results). The top-level chief_rays[]/results[] keep their
  single-config meaning and describe the first selected config, so chief | plot
  and chief | trace | plot pipelines still work. --fnum is rejected here (one
  EFL per document); use --epd instead.

Without pass_through, the chief ray passes through the spot centroid on
  the reference surface.  This definition is robust during optimisation
  where the stop may be ill-defined.

With pass_through, the chief ray is defined as the ray from the field
  that passes through the given coordinate on the given surface
  (traditional "stop-centre" definition).

With chief.pupil, the entrance pupil is resolved once: aperture_stop images
  the stop through the front group, entrance_pupil_position uses the given
  plane, and every field's chief ray passes through that pupil centre. chief
  and paraxial report the same pupil. Without chief.pupil, the preparation
  pass derives one from the beam-limiting aperture (an explicit diameter in
  chief.aperture only overrides its size). chief.aperture with an
  aperture_stop re-solves the stop's clear diameter so the delivered EPD
  matches the stated F-number or diameter.

See also: samples/us2645157-input.yaml
`)
	case "trace":
		fmt.Print(`Usage: rayweave trace [FLAGS] < system.yaml
       rayweave trace single [FLAGS] < system.yaml

Traces rays through the system.

Without 'single':
  Traces the rays the document carries: the input 'rays' section plus
  chief_rays. A document with per-config rays (chief --all-configs) is
  traced config by config without a flag, and each config's results are
  written to configs[].results; the top-level results[] holds the first
  traced config.

With 'single':
  Traces a single ray specified via CLI flags.
  Results overwrite any existing results.

Single-ray options:
  --origin X,Y,Z        ray origin (mm)
  --direction DX,DY,DZ  ray direction vector
  --aim X,Y,Z           aim target (auto-computes direction)
  --angle-yz DEG        incidence angle in YZ plane (degrees)
  --pass-through S:Y:X  pass through Y,X on surface S
  --path 0,1,2,...      surface path (comma-separated; default: sequential)
  --wavelength MM       wavelength (mm)
  --id NAME             ray ID (default: "trace_single")
  --details             add per-surface detail to output YAML
  --verbose             print per-surface info to stderr

Common options:
  --config ID           select config by id (default: all configs, union diameters)
  --configs "id1,..."   trace only these configs, by id or 0-based index
                          (comma-separated). Without a selector, every config
                          that carries its own rays (chief --all-configs) is
                          traced and written to configs[].results
  --glass-dir DIR       AGF glass catalog directory
  --glass-file FILE     AGF glass catalog file (repeatable)
  --lenient             skip aperture checks
  --details             add per-surface detail (AOI, n1/n2, Fresnel) to output YAML

Input YAML — rays section:
  polarization: [1, 0, 0, 1]    # Jones vector [ReEx, ImEx, ReEy, ImEy]
  rays:
    - id: "my_ray"
      wavelength: 0.00058756    # mm
      initial:
        origin: [0, 0, -100]    # [x, y, z] start point (mm)
        direction: [0, 0.1, 1]  # [dx, dy, dz] direction vector
      path: [0, 1, 2, ..., N]   # surface IDs to trace (0 = object)

Input YAML — trace_single section (trace single only; CLI flags win and
  the effective values are written back on output):
  trace_single:
    origin: [0, 5, -100]        # ray origin (mm)
    direction: [0, 0, 1]        # or aim / angle_yz / pass_through
    aim: [0, 2.5, 25]           #   aim target (auto-computes direction)
    angle_yz: 5                 #   incidence angle in YZ plane (degrees)
    pass_through: [5, 2.5, 0]   #   [surface, Y, X] pass-through target
    path: [0, 1, 2, ..., N]     # surface IDs (default: sequential)
    wavelength: 0.00058756      # mm
    id: "my_ray"                # default: trace_single
    lenient: false              # skip aperture checks
    details: false              # add per-surface detail to output YAML

Output: pipeline-compatible YAML (results[] section).
  Pipe into 'rayweave plot' for rendering.

Examples:
  rayweave trace single --origin 0,5,-100 --direction 0,0,1 < lens.yaml
  rayweave trace single --origin 0,5,-100 --angle-yz 5 --details < lens.yaml | rayweave plot
  rayweave trace single --origin 0,5,-100 --aim 0,2.5,25 --path 0,1,2,3,4 < lens.yaml
  rayweave chief < lens.yaml | rayweave trace --details | rayweave list rays
`)
	case "analysis":
		fmt.Print(`Usage: rayweave analysis <kind> [options] < system.yaml

Computes one numeric analysis and appends an analysis_results entry to the document.
Kinds: distortion | color | field-curvature | relative-illumination |
       encircled-energy | seidel | spot | ray-fan | wavefront | psf |
       footprint | pupil-aberration | angle-vs-height
       (analysis wavefront and analysis psf accept their own flags, e.g. --yaml FILE;
        run 'rayweave help analysis psf' or 'rayweave help analysis wavefront')

Options:
  --config ID        select config by id
  --fields "0,1"     field indices to analyse (default: all)
  --field-samples N  sample N equally spaced field angles from 0 to the maximum
  --id NAME          analysis result id (default: the kind name)
  --wavelengths W1,... explicit wavelengths in mm
  --wavelength-set S design | spectral | custom
  --wl MM            reference wavelength in mm
  --num-rays N       pupil rays for spot-based sampling
  --rings N          polar pupil rings (relative illumination / EE)
  --spokes N         polar pupil spokes (relative illumination / EE)
  --ee-reference NAME encircled-energy origin: centroid (default) | chief
  --chief-ray NAME   chief-ray definition: paraxial_entrance_pupil |
                     entrance_pupil_centre | centroid | vignetting_centre
  --aspect W:H       TV distortion field aspect (default 3:2, 35mm film 36x24)
  --projection P     distortion reference: f-tan (default) | f-theta
  --grid             include the rectangular distortion grid in distortion
  --grid-n N         distortion grid divisions per axis (default 11)
  --field-angle DEG  Seidel evaluation field (default: maximum declared field)
  --surface ID       target surface for footprint / angle-vs-height (default last)
  --mode MODE        angle-vs-height scan: field (default) | pupil
  --axis AXIS        angle-vs-height coordinate: y (default) | x
  --glass-dir DIR    AGF glass catalog directory
  --glass-file FILE  AGF glass catalog file (repeatable)

Output: augmented YAML with analysis_results section.
`)
	case "paraxial":
		fmt.Print(`Usage: rayweave paraxial [--wl MM] [--wavelengths W1,...] [--wavelength-set S] [--config ID] [--glass-dir DIR] < system.yaml

Performs paraxial (first-order) ray trace and cardinal analysis.

Options:
  --wl MM              reference wavelength in mm (default: the document's
                       chief.reference_wavelength, else 0.00058756); written
                       back into chief.reference_wavelength
  --config ID          select config by id (multi-config mode)
  --glass-dir DIR      AGF glass catalog directory
  --glass-file FILE    AGF glass catalog file (repeatable)
  --wavelengths W1,... colour sweep: wavelengths in mm (default: reference only)
  --wavelength-set S   colour sweep set: design | spectral | custom

Input: standard system YAML (glass_catalog + surfaces)
Optional input:
  paraxial:
    object_height: 10.0        # object height in mm (0 = infinite conjugate)
    wavelengths: [...]         # explicit colour sweep (mm)
    wavelength_set: design     # or spectral | custom

When piped after "rayweave chief", uses chief_rays[].entrance_pupil
  for entrance pupil data and chief_rays[].field_angle for FoV.

Output: augmented YAML with paraxial_result: section:

  object_space_index: 1        # refractive index in object space
  image_space_index: 1         # refractive index in image space
  entrance_pupil_diameter: ... # mm
  entrance_pupil_location: ... # mm from first surface
  inf_conj_image_space_f/#: ...# f-number (infinite conjugate)
  image_space_f/#: ...         # working f-number
  focal_length: ...            # effective focal length (mm)
  magnification: ...           # lateral mag (finite conjugate)
  minification: ...            # 1/|mag|
  exit_pupil_location: ...     # mm from last surface
  exit_pupil_diameter: ...     # mm
  half_angle_of_view: ...      # degrees
  total_track: ...             # mm (first to last surface)
  first_focal_length: ...      # mm
  first_principal_focus: ...   # mm from first surface
  first_principal_point: ...   # mm from first surface
  second_focal_length: ...     # mm
  second_principal_focus: ...  # BFL in mm from last surface
  second_principal_point: ...  # mm from last surface

See: samples/us2645157-input.yaml (reference values)
`)
	case "plot":
		fmt.Print(`Usage: rayweave plot [-o file.svg|.png] [flags] < input.yaml

Generates a cross-section drawing (SVG or PNG) of the lens
system with ray paths overlaid.

Options:
  -o, --output file.svg|.png   output file (default: stdout = SVG)
  --config ID                  select a config by id (single-config mode)
  --multi-config               draw several configs stacked vertically
  --configs "id1,id2,..."      configs to draw, by id or 0-based index
                               (comma-separated; implies --multi-config)
  --lens-width 1.5             lens body stroke width in pixels
  --ray-width 1.5              ray path stroke width in pixels
  --scale 0                    SVG/PNG scale factor (0 = auto; shared by every
                               config in multi-config mode)
  --right-margin 20            right-side margin beyond image plane (% of lens length)
  --fan-rays 11                max fan rays drawn per field (0 = hide fan rays)
  --show-invalid-rays          draw rays with error codes in full (boolean)
  --clip-invalid-rays          draw error-coded rays up to first error (boolean)
  --embed-document             embed input document in SVG metadata (default: on for stdout SVG, off for -o)
  --window                     open a native window showing the drawing (stdout sends EOF first)
  --glass-dir DIR              AGF glass catalog directory
  --glass-file FILE            AGF glass catalog file (repeatable)
  --element-color "1=#ff0000"  element fill colors by 1-based index (repeatable;
	1 = first glass element; ignored if index out of range)
  --asphere-color "#ff0000"    aspheric surface edge colors: single or per-surface-ID
	 map (repeatable; the sag curve line, not the fill;
	 surface IDs are 1-based; ignored if surface is not aspheric;
	 --asphere-color with no surface IDs sets a global color;
	 if given without aspheric surfaces warns and is ignored)

Color formats: #rrggbb, #rgb, rgb(r,g,b), rgba(r,g,b,a), CSS named colors

Invalid rays: a ray whose path records an error code on any surface
  (aperture_stop, missed_surface, total_internal_reflection) is hidden by default, whether it is a traced result ray or a
  fan ray. --show-invalid-rays keeps the full path; --clip-invalid-rays stops
  it at the first erroring surface. The two flags are mutually exclusive, are
  enabled by giving them alone (--flag) or disabled with --flag=false. The old
  spellings --show-invalid-ray-fan / --clip-invalid-ray-fan remain aliases.

Input: YAML with system surfaces + optional results[] and chief_rays[].
Pipe after "rayweave chief" for ray paths (chief emits traced results; trace is
still available as a separate step when needed):
  cat system.yaml | rayweave chief | rayweave plot -o lens.svg
  cat system.yaml | rayweave chief | rayweave plot -o lens.png

In single-config mode, use --config to select which config to draw:
  cat result.yaml | rayweave plot --config wide -o wide.svg
  cat result.yaml | rayweave plot --config tele -o tele.png

In multi-config mode, --multi-config draws the first 5 active configs
(document order, falling back to every config when none is active) as
stacked cross-sections, and --configs selects them explicitly:
  cat result.yaml | rayweave plot --multi-config -o zoom.svg
  cat result.yaml | rayweave plot --configs wide,mid,tele -o zoom.png

  Every config shares one scale, the image planes are aligned on one
  vertical line (chief.reference_surface, else the last surface), and the
  panels are stacked so they never overlap. Each panel draws its own rays
  from configs[].results / configs[].chief_rays; produce them with
  "chief --all-configs ... | trace". Without per-config rays
  the panels are cross-sections and a warning says so.

Glass types are colour-coded using the nd/vd values from the
glass_catalog section.  Ray colours follow the field angle
(low = blue, high = red).

Note: PNG output uses golang.org/x/image/vector for rasterization
  with anti-aliasing.  No external tools required.

Warnings (stderr, exit 0, rendering continues):
  multi-config rays: a panel draws configs[].results / configs[].chief_rays
    when they exist. A document that only carries the top-level arrays
    (from a plain chief | trace) is drawn as cross-sections, with a
    warning; use chief --all-configs for ray-overlaid panels.
  --element-color out-of-range: index outside 1..N where N is the number
    of lens elements detected. The warning identifies the invalid index.
  --asphere-color non-asphere: surface ID specified does not correspond to
    an aspheric surface in the current config. The warning identifies the
    surface ID.
  --asphere-color no-asphere: --asphere-color was given but this config
    has no aspheric surfaces at all. The global color value is ignored.
`)
	case "analysis spot":
		printSpotHelp()
	case "graph":
		printGraphHelp("")
	case "graph spot":
		printGraphHelp("spot")
	case "graph transverse":
		printGraphHelp("transverse")
	case "graph longitudinal":
		printGraphHelp("longitudinal")
	case "graph mtf":
		printGraphHelp("mtf")
	case "graph psf":
		printGraphHelp("psf")
	case "graph opd":
		printGraphHelp("opd")
	case "graph opd-map":
		printGraphHelp("opd-map")
	case "graph element-powers":
		printGraphHelp("element-powers")
	case "graph sheet":
		printGraphHelp("sheet")
	case "vignette":
		fmt.Print(`Usage: rayweave vignette [--iterations 3] [--clearance-mm 0.2] [--freeze] < system.yaml

Iteratively settles the fitted clear diameter and per-field vignetting using
the prepared entrance pupil.

Options:
  --iterations 3        number of diameter/pupil passes (default 3)
  --clearance-mm 0.2    clearance added to each side of the fitted clear
                          diameter (mm)
  --freeze              turn fit-managed surfaces into fixed ones
                          (computed_diameter -> diameter)
  --wl 0.00058756       reference wavelength (mm)
  --config ID           select config by id (default: every config, union diameters)
  --glass-dir DIR       AGF glass catalog directory
  --glass-file FILE     AGF glass catalog file (repeatable)

Input: standard system YAML. The chief section supplies fields / grid. A
surface without a fixed diameter is fitted (computed_diameter); a surface with
a diameter is hardware and is never resized (its computed_diameter is a report
capped at the diameter). Rays are vignetted by fixed-surface apertures and
field 0's marginal-ray envelope at each
field's entrance-pupil plane, re-centred on that field's own chief ray so pupil
aberration (a beam shift) is not counted as a cut.

Optional input YAML — vignette section (flags override, effective values are
written back into the output):
  vignette:
    iterations: 3        # diameter/pupil passes
    clearance_mm: 0.2    # clearance per side of the fitted clear diameter (mm)
    wavelength: 0.00058756 # reference wavelength (mm)

Output: YAML with updated configs[].surfaces[].computed_diameter, chief_rays[]
with per-field entrance_pupil / exit_pupil, rays[] = marginal rays, and a
vignetting_result: report (per-config/per-field vignetting, entrance/exit pupil Z,
bound lower/upper envelope, marginal heights, fitted diameters
before/after). Without --config every config is analysed and each config
carries its own rays / chief_rays, so one plot can draw them all. Pipe into
trace then plot:

  rayweave vignette < lens.yaml | rayweave trace | rayweave plot -o out.png
  rayweave vignette < lens.yaml | rayweave trace | rayweave plot --multi-config -o zoom.svg
`)
	case "optimize":
		fmt.Print(`Usage: rayweave optimize [--verbose] [--log FILE] [--diagnostics LEVEL]
                      [--merit-auto-weighting MODE] < input.yaml
       rayweave optimize snap [--glass-dir DIR] < optimized.yaml

DLS (Damped Least Squares) optimization of lens surfaces.

Sub-subcommand:
  snap             replace every declared nd/vd glass variable with the nearest
                   real catalog glass (no DLS) and report the optical-merit cost.
                   Intended for an already-optimized document (e.g. the output
                   of 'optimize' or 'escape extract').

Options:
  --verbose        print per-iteration progress to stderr (JSONL)
  --log FILE       write per-iteration progress to FILE (JSONL)
  --diagnostics LEVEL  per-cycle tuning diagnostics: off (default), summary or full.
                   summary adds a diagnostics object to each iter record (merit
                   terms, field survival, named constraint states, step/Jacobian);
                   full also traces failure reasons and worst soft margins
  --glass-dir DIR  AGF glass catalog directory
  --glass-file FILE  AGF glass catalog file (repeatable)
  --exclude-param LIST  comma-separated target param names to drop from the
                   optimization variables (e.g. conic,a4,a6)
  --merit-auto-weighting MODE  automatic per-term merit-weight balancing:
                   off | initial | adaptive (overrides
                   optimization.merit_auto_weighting.mode; adaptive is
                   optimize-only)
  --device MODE    merit ray-trace device: auto | gpu | cpu | software
                   (default: cpu)
  --gpu-adapter S  GPU adapter index or name/vendor substring
  --allow-software let --device auto use the software backend
  --gpu-list       list WebGPU adapters and exit
  --cpuprofile FILE  write a CPU profile (pprof) to FILE
  --memprofile FILE  write a heap profile (pprof) to FILE at exit
  --gorprofile FILE  write a goroutine profile to FILE at exit
  --gogc N           GC target percentage (0 = 400 for compute commands)

Input YAML — optimization section:

Single-config mode:
  optimization:
    method: dls
    jacobian_workers: 8       # parallel Jacobian goroutines (default GOMAXPROCS)
    min_throughput_ratio: 0.9 # explicit minimum field throughput (vignetting_factor floor; 0 = off)
    min_throughput_weight: 1e7 # generated constraint weight (0 = built-in default)
    surface_gap_margin: 0.01 # implicit edge/rim floor in mm (0 = off)
    surface_gap_weight: 1e4 # barrier weight (0 = built-in default)
    variables:
      - name: s2_curvature
        target:
          type: surface
          id: 2
          param: curvature
        min: -0.2
        max: 0.2
        active: true

Multi-config mode (shared/local variables):
  optimization:
    method: dls
    shared_variables:
      - name: group2_shift
        min: -5.0
        max: 5.0
        active: true
        bindings:
          - config: wide
            id: 3
            param: thickness
            scale: 1.0
            offset: 0.0
    local_variables:
      - name: wide_extra_space
        config: wide
        target:
          type: surface
          id: 4
          param: thickness
        min: 0.1
        max: 50.0
        active: true

Configs each have their own surfaces/fields/wavelengths/merit:
  configs:
    - id: wide
      name: Wide
      weight: 1.0
      active: true
      fields: [...]
      wavelengths: [...]
      surfaces: [...]
      merit:
        type: spot_rms
        terms: [...]
    - id: tele
      name: Tele
      weight: 1.0
      active: true
      fields: [...]
      wavelengths: [...]
      surfaces: [...]
      merit:
        type: spot_rms
        terms: [...]

Zoom linkage (optional):
  optimization:
    cam_solve: true           # re-solve the document's cam: airspaces before
                              # every merit evaluation, so a DLS step cannot
                              # trade an airspace against the zoom linkage.
                              # The cam surfaces must not also be variables.
                              # See docs/cam.md.

Merit terms are evaluated per-config and summed weighted by config weight.
A CONF operand selects which config's merit terms are active for each rule.

Output: optimized YAML with updated surface parameters in each config.

A SIGINT/SIGTERM stops the solve in two stages: the first signal interrupts
the running DLS within one iteration, preserving its best point found so far
(written to stdout with interrupted: true, exit 0); the second force-quits
immediately (exit 1). A detached launcher may request the same stages through
the file named by $RAYWEAVE_STOP_FILE (one stage number per line); rwrun and
the MCP server use that on Windows, where SIGTERM does not exist.
`)
	case "escape":
		fmt.Print(`Usage: rayweave escape [--verbose] [--log FILE] [--diagnostics LEVEL] [--save FILE]
                     [--keep-infeasible] [--stream BOOL] [--power-solve]
                     [--power-solve-surfaces SURFACES]
                     [--glass-variables] [--glass-dir DIR]
                     [--clean-dls BOOL] [--merit-auto-weighting MODE]
                     < input.yaml
       rayweave escape extract --index N < escape-output.yaml

Escape-function global optimisation (Ishiki-Ono style). DLS repeatedly
converges to local minima; after each convergence a smooth bump is added to
the merit function around that minimum, pushing the next DLS run out of the
valley to discover other local minima.

Options:
  --verbose        print escape progress to stderr as compact JSONL (abbreviated
                   values: fixed key order, floats as 6-digit exponent, wall
                   clock as HH:MM:SS, elapsed as HH:MM,
                   status/signal/timed_out/interrupted/reason omitted; the
                   minimum classification, file names and infeasible basins are
                   kept, so "list global" reads a --verbose capture)
  --log FILE       write the full JSONL progress stream to FILE (same fields,
                   keys ordered as the compact form)
  --diagnostics LEVEL  per-cycle tuning diagnostics: off (default), summary or full.
                   summary emits one compact cycle_report per cycle (scalar root
                   fields in --verbose; --log adds phase summaries and the
                   escape/PSO object) plus a triggered cycle_detail snapshot in
                   --log only (validation failures, terms, fields, constraints) on
                   new/improved minima, changed failure signatures, a heartbeat and
                   the last cycle; full adds failure reasons and worst soft margins
  --debug          emit all DLS-internal JSONL events (iter, final,
                   adaptive_damping, mode_change) plus enriched cycle diagnostics
                   (iterations, before/after merit, escape count, nearest distance,
                   failures). Combines with --verbose/--log for full visibility.
  --save FILE      save each discovered local minimum to FILE0.yaml, FILE1.yaml, ...
                   (discovery order). If FILE ends with .svg, save FILE0.svg, ...
                   as SVG with the embedded document (marginal rays traced;
                   falls back to a cross-section with a warning if rays cannot
                   be traced). When a minimum is improved, the current file is
                   renamed to FILE N.<version>.<ext> and the better point is
                   written as FILE N.<ext>. Writes are atomic, so a killed process
                   never loses already-found minima.
  --keep-infeasible include infeasible basins in stdout YAML and --save files
                   (default: feasible minima only)
  --device MODE    merit ray-trace device for the exploration phase only:
                   auto | gpu | cpu | software (default: cpu). Glass and
                   clean phases always use the CPU float64 path.
  --gpu-adapter S  GPU adapter index or name/vendor substring
  --allow-software let --device auto use the software backend
  --gpu-list       list WebGPU adapters and exit
  --mem-limit VALUE  cap the Go heap: 2GiB, 2048MiB, 2048 (MB) or -1
                   (unlimited); default optimization.mem_limit_mb
  --stream BOOL     stream the pipeline document to stdout as the run progresses
                   (default on): the settled top-level part is written first,
                   then one global_result.minima entry per discovered solution,
                   so a run killed mid-way still leaves a readable document.
                   --stream=false (or optimization.escape.stream: false)
                   restores the one-shot write performed after the run.
  --clean-dls BOOL  run the clean DLS that closes each cycle (default true).
                   --clean-dls false records the exploration result as-is (or
                   the glass-phase output when power_solve ran) and skips the
                   post-glass retry and the glass-hull rescue re-solve with it.
  --power-solve    insert the power-preserving glass phase between each escape
                   and clean DLS (holds element powers fixed while the glasses
                   are rebalanced)
  --power-solve-surfaces SURFACES
                   comma-separated surface IDs whose curvature is recomputed
                   to hold the element thin-lens power (with --power-solve;
                   also enables the glass phase)
  --glass-variables auto-generate nd/vd optimization variables for every
                   refractive lens element (the merit is left unchanged)
  --merit-auto-weighting MODE  automatic per-term merit-weight balancing:
                   off | initial (adaptive is optimize-only; overrides
                   optimization.merit_auto_weighting.mode)
  --glass-dir DIR    AGF glass catalog directory
  --glass-file FILE  AGF glass catalog file (repeatable)
  --cpuprofile FILE  write a CPU profile (pprof) to FILE
  --memprofile FILE  write a heap profile (pprof) to FILE at exit
  --gorprofile FILE  write a goroutine profile to FILE at exit
  --gogc N           GC target percentage (0 = 400 for compute commands)
  --seeds N          start the workers from the first N seed_selection_result
                     starts of a ` + "`seed select`" + ` handover (0 = all)
  --no-seeds         ignore seed_selection_result and start from the document's
                     single vector

A SIGINT/SIGTERM stops the search in three stages: the first signal waits for
the current DLS run to finish (everything saved, interrupted: true, exit 0); the
second interrupts the running DLS within one iteration, preserving its best
point so far (interrupted: true, exit 0); the third force-quits immediately
(exit 1). A detached launcher may request the same stages through the file
named by $RAYWEAVE_STOP_FILE (one stage number per line); rwrun and the MCP
server use that on Windows, where SIGTERM does not exist.

Sub-commands:
  escape (default)       run the global optimisation loop
  escape extract --index N   extract local minimum N as a clean lens YAML

Input YAML — optimization.escape section:
   optimization:
     method: dls
     variables: [...]          # same variable definitions as 'optimize'
     escape:
       max_cycles: 10          # DLS cycles per worker
       global_workers: 4       # top-level parallel goroutines (default 4)
       max_seconds: 0          # soft shared wall-clock budget in seconds (0 = unlimited)
       distance_threshold: 0.1 # normalised distance to call a point "new"
       variable_weights:       # optional per-param weight (default 1.0)
         curvature: 1000
         thickness: 1
         nd: 10
         vd: 1
       # Optional execution tuning (defaults shown):
       escape_iter_frac: 0.333 # escape-phase MaxIter as a fraction of full budget
       w_span: 2.0             # per-worker W scaling span: W*(1 + i/(N-1)*(w_span-1))
       stall_window_frac: 0.2  # stalled-early-stop window as a fraction of MaxIter
       stall_rel_tol: 0.0001   # stalled-early-stop relative merit threshold
       stall_early_stop: true  # stalled-early-stop in the escape phase (clean phase never stalls)
       initial_perturb: 0.05   # normalised spread of parallel-worker start points
       clean_dls: true         # clean DLS closing each cycle (false = record the
                               # exploration result as-is; also skips the clean
                               # retry and the hull-rescue re-solve)

The DLS solve inside each worker parallelises the Jacobian across jacobian_workers
(optimization.jacobian_workers). Under the escape command, an unset
jacobian_workers defaults to 2 instead of GOMAXPROCS; with global_workers > 1 the
total goroutines are global_workers * jacobian_workers, so set jacobian_workers: 1
with many global workers to avoid oversubscription.

Escape parameters act in the normalised variable space: each variable is
scaled by its min..max range. Variables with min == max are excluded from the
escape distance. distance_threshold is a fraction of the normalised range
(default 0.1).

The stalled-early-stop shortens an escape-phase DLS: once the best merit has
not improved by at least stall_rel_tol (relative) over a stall_window_frac
window of iterations, the solver returns converged_stalled with the best point
found. The clean re-optimisation phase always runs the full budget so a slow
late-stage improvement is not cut off. Set stall_early_stop: false to disable
this entirely.

Output: best solution in configs[].surfaces (pipeline-compatible with
"rayweave plot"/"rayweave trace"), plus an global_result section listing
every discovered local minimum with its full surfaces.

  rayweave escape < input.yaml | rayweave chief | rayweave plot -o best.svg
  rayweave escape extract --index 1 < escape-output.yaml | rayweave chief | rayweave plot -o min1.svg
`)
	case "pso":
		fmt.Print(`Usage: rayweave pso [--verbose] [--log FILE] [--diagnostics LEVEL] [--save FILE]
                     [--keep-infeasible] [--stream BOOL] [--power-solve]
                     [--power-solve-surfaces SURFACES]
                     [--glass-variables] [--glass-dir DIR]
                     [--swarm-size N] [--pso-iterations N]
                     [--constraint-penalty W] [--gbest SCALE]
                     [--clean-dls BOOL] [--merit-auto-weighting MODE]
                     < input.yaml
       rayweave pso extract --index N < pso-output.yaml

Particle-swarm global optimisation: a plain multi-start search with no
escape-function bumps. Identical three-phase cycle to "escape"
(exploration -> glass -> clean DLS), but the first phase runs a swarm
instead of DLS, in normalized variable space with a static penalty for
constraint violations. escape and pso are the two global-optimisation
methods: they share the cycle budget, the worker pool, the deduplication
and the validation (global_workers, max_cycles, distance_threshold, ...)
and each keeps its own YAML section.

The swarm ranks its personal best on the penalised fitness
(merit + constraint_penalty * sum(c^2)); its global best is ranked on the
plain merit (--gbest merit, the default) or on the same penalised fitness
(--gbest penalised). With "merit" the swarm explores the merit landscape
and the cycle's DLS repairs the constraints; with "penalised" an infeasible
particle can never become gbest on a lower raw merit.

Options:
  --verbose        print PSO progress to stderr as compact JSONL
  --log FILE       write the full JSONL progress stream to FILE
  --diagnostics LEVEL  per-cycle tuning diagnostics: off (default), summary or full.
                   Same cycle_report / triggered cycle_detail policy as escape;
                   the cycle report carries the PSO swarm summary (gbest penalised
                   and true, swarm spread, restarts, feasible particles)
  --save FILE      save each discovered local minimum to FILE0.yaml, FILE1.yaml, ...
                   (use .svg extension for SVG with embedded document + marginal rays)
  --device MODE    merit ray-trace device for the swarm exploration phase only:
                   auto | gpu | cpu | software (default: auto). Glass and
                   clean phases always use the CPU float64 path.
  --gpu-adapter S  GPU adapter index or name/vendor substring
  --allow-software let --device auto use the software backend
  --gpu-list       list WebGPU adapters and exit
  --keep-infeasible include infeasible basins in stdout YAML (default: discard)
  --mem-limit VALUE  cap the Go heap: 2GiB, 2048MiB, 2048 (MB) or -1
                   (unlimited); default optimization.mem_limit_mb
  --stream BOOL     stream the pipeline document to stdout as the run progresses (default on); --stream=false restores the one-shot write after the run
  --clean-dls BOOL  run the clean DLS that closes each cycle (default true).
                   --clean-dls false records the PSO result as-is (or the
                   glass-phase output when power_solve ran) and skips the
                   post-glass retry and the glass-hull rescue re-solve with it.
  --power-solve    insert the power-preserving glass phase between each PSO and clean DLS
  --power-solve-surfaces SURFACES
                   comma-separated surface IDs for the power-preserving solve
  --glass-variables auto-generate nd/vd optimization variables for every
                   refractive lens element
  --merit-auto-weighting MODE  automatic per-term merit-weight balancing:
                   off | initial (adaptive is optimize-only; overrides
                   optimization.merit_auto_weighting.mode)
  --glass-dir DIR    AGF glass catalog directory
  --glass-file FILE  AGF glass catalog file (repeatable)
  --swarm-size N     number of particles per worker (overrides optimization.pso.swarm_size)
  --pso-iterations N PSO iterations per cycle (overrides optimization.pso.pso_iterations)
  --constraint-penalty W constraint penalty weight (overrides optimization.pso.constraint_penalty)
  --gbest SCALE     scale the global best is ranked on: merit (default, plain
                   merit; constraints are repaired by the cycle's DLS) or
                   penalised (merit + constraint penalty)
                   (overrides optimization.pso.gbest)
  --cpuprofile FILE  write a CPU profile (pprof) to FILE
  --memprofile FILE  write a heap profile (pprof) to FILE at exit
  --gorprofile FILE  write a goroutine profile to FILE at exit
  --gogc N           GC target percentage (0 = 400 for compute commands)
  --seeds N          start each swarm around the first N seed_selection_result
                     starts of a ` + "`seed select`" + ` handover (0 = all)
  --no-seeds         ignore seed_selection_result and start from the document's
                     single vector

Sub-commands:
  pso (default)       run the PSO global optimisation loop
  pso extract --index N   extract local minimum N as a clean lens YAML

Input YAML — optimization.pso section:
   optimization:
     method: dls
     variables: [...]          # same variable definitions as 'optimize'
     pso:
       max_cycles: 10          # cycles per worker
       global_workers: 4       # top-level parallel goroutines (default 4)
       max_seconds: 0          # soft shared wall-clock budget in seconds (0 = unlimited)
       distance_threshold: 0.1
       variable_weights:
         curvature: 1000
         thickness: 1
       initial_perturb: 0.05
       swarm_size: 30          # particles per worker
       pso_iterations: 40      # PSO iterations per cycle
       inertia: 0.9            # starting velocity inertia (linear decay inertia->0.4; 0 = 0.9)
       cognitive: 1.494        # personal-best coefficient (c1)
       social: 1.494           # global-best coefficient (c2)
       velocity_clamp: 0.2     # max velocity as fraction of range
       init_spread: 0.1        # initial swarm spread as fraction of range
       constraint_penalty: 1000
       clean_dls: true          # clean DLS closing each cycle (false = record the
                                # PSO result as-is; also skips the clean retry and
                                # the hull-rescue re-solve)

Output: best solution in configs[].surfaces (pipeline-compatible with
"rayweave plot"/"rayweave trace"), plus an global_result section listing
every discovered local minimum with its full surfaces.

  rayweave pso < input.yaml | rayweave chief | rayweave plot -o best.svg
  rayweave pso extract --index 1 < pso-output.yaml | rayweave chief | rayweave plot -o min1.svg
`)
	case "import":
		fmt.Print(`Usage: rayweave import --format zemax < lens.zmx > system.yaml

Imports a lens file from another optical design tool and converts it
to RayWeave YAML (multi-config format).

If the lens data includes field angles, chief rays and marginal rays
are automatically computed so the output can be piped directly into
"rayweave trace" and "rayweave plot".

Options:
  --format FMT       input format (required: zemax | oslo | codev | optiland | rayoptics)
  --config-id name   config id (default: "config1")
  --config-name name config display name (default: "Config1")
  --no-chief         skip automatic chief ray computation
  --glass-dir dir    load AGF glass catalog from a directory
  --glass-file FILE  an extra AGF catalog file (repeatable)

Supported surface types:
  ZEMAX: STANDARD → sphere, EVENASPH → asphere_polynomial
  OSLO:  SRF (RD/TH/GL/AP/CV) → sphere, NXT format
  CODE V: RDY/THI/GLA/K/CIR/STO → sphere, ASP/A..J → asphere_polynomial
  OPTILAND: JSON StandardGeometry/Plane/EvenAsphere/OddAsphere,
            ThinLensInteractionModel (thin_lens_kind: optiland) and
            PhaseInteractionModel/RadialPhaseProfile (phase_fresnel),
            decenters/tilts, reflective fold mirrors, inline DataMaterial
            dispersion and MultiConfiguration zoom positions. Unsupported
            features are reported on stderr. .json (like .opt) is read only
            with --format optiland; the format is never inferred.
  RAYOPTICS: .roa json_tricks JSON Spherical/Conic/EvenPolynomial and
            RadialPolynomial profiles, ThinLens interfaces, DiffractiveElement
            (radial_phase_fct -> phase_fresnel) and HolographicElement
            (surface holographic phase) phase elements, catalog/model/
            constant/interpolated media, fields, wavelengths, aperture,
            legacy/canonical vignetting, mirror fold/decenter/bend/reverse
            poses and non-core profile warnings; .roa is read only with
            --format rayoptics.

Examples:
  rayweave import --format zemax < lens.zmx > system.yaml
  rayweave import --format oslo < lens.len | rayweave trace
  rayweave import --format zemax < lens.zmx | rayweave plot -o lens.svg
  rayweave import --format optiland < lens.opt > system.yaml
  rayweave import --format rayoptics < lens.roa > system.yaml
`)
	case "export":
		fmt.Print(`Usage: rayweave export --format zemax|codev|oslo|optiland|rayoptics|ruby [--config ID] < system.yaml > out.zmx|.seq|.len|.opt|.roa|.rb

Exports a RayWeaver system back out as a native lens file for another optical
design tool. This is the inverse of "rayweave import". The output is plain
text written to stdout (foreign format). With -o/--output FILE the foreign
format is written to FILE instead and the input YAML passes through to stdout,
so the pipeline keeps flowing (like "rayweave plot -o"). --format ruby writes
a Ruby macro script that rebuilds the document and emits its YAML when run with
"rayweave macro".

Options:
  --format zemax|codev|oslo|optiland|rayoptics|ruby
                        output format; when -o/--output is given and --format
                        is omitted, the format is inferred from the file
                        extension (.zmx / .seq / .len / .opt / .roa / .rb; .json is
                        NOT inferred, so Optiland JSON needs --format optiland)
  -o, --output FILE   write the foreign format to FILE and pass the input YAML
                        through to stdout; without it the foreign format goes
                        to stdout
  --config ID         export a single config; otherwise ZEMAX, CODE V,
                        Optiland and Ruby export every config (as ZEMAX
                        multi-config MNUM/CONFIG/THIC/SDIA, CODE V zoom
                        positions ZOOM n + ZOO rows, Optiland
                        MultiConfiguration, or Ruby config blocks), while OSLO
                        and RayOptics are single-model formats and export
                        config 0 (warned when other configs are dropped)
  --nd-vd             CODE V: write every glass as its inline nd:vd model form
                        instead of the NAME_MANUFACTURER catalog name
  --glass-dir DIR     AGF glass catalog directory (for resolving glass
                        names / OSLO model-glass indices)
  --glass-file FILE   an extra AGF catalog file (repeatable)

Config / format mapping:
  ZEMAX  all configs -> multi-config (base geometry + THIC/SDIA thickness &
         diameter overrides; per-config curvature differences are warned)
  CODE V all configs -> zoom positions (ZOOM n + ZOO RDY/THI/K/CIR/A..J rows;
         per-config vignetting as ZOO VUY/VLY/VUX/VLX F<n> rows)
  OSLO   single config only (NXT format)
  OPTILAND all configs -> MultiConfiguration JSON (or one selected Optic)
  RAYOPTICS single config only (json_tricks .roa OpticalModel)
  RUBY   all configs -> Ruby macro script rebuilding the whole document
         (run with "rayweave macro out.rb"); --config selects one config

Surface features:
  sphere / conic / even or radial polynomial asphere / thin lens /
  phase_fresnel (radial diffractive phase; ZEMAX/CODE V/Optiland/RayOptics) /
  holographic two-point phase element (RayOptics), catalog + model glasses,
  fields, wavelengths, aperture stop, diameters, per-surface decenters
  (ZEMAX COORDBRK, CODE V DAR, RayOptics DecenterData), ZEMAX/CODE V
  vignetting and RayOptics fold mirrors.

CODE V glass names follow the NAME_MANUFACTURER convention (uppercase, no
  hyphens/underscores in the glass name; the manufacturer comes from the glass
  catalog and is omitted when unknown). --nd-vd writes "nd:vd" model glasses
  instead.

Limitations (reported on stderr):
  ZEMAX/CODE V/OSLO export folded mirrors as transmit surfaces (no unfolding)
  Zernike aspheres export as sphere + conic; ZEMAX/CODE V/OSLO write thin
    lenses and radial/phase surfaces as plane/sphere or omit their phase
  OSLO cannot represent conics/aspheres/decenters (exported as spheres)
  Optiland JSON writes decenters/mirrors into geometry.cs/is_reflective and
    DataMaterial/AbbeMaterial, drops coatings, writes non-finite radii /
    object planes as Infinity tokens (Python json convention), drops a phase
    surface's even-asphere base and design wavelength/efficiency, and omits
    holographic elements (all warned)
  RayOptics .roa is single-config (other configs are dropped with a warning);
    a phase element replaces interface refraction in RayOptics, so non-air
    immersed phase surfaces are warned; catalog glasses with dispersion
    formulas without a matching RayOptics vendor class are sampled as
    InterpolatedMedium tables (warned)
  multi-config per-config curvature differences cannot be expressed in ZEMAX
    THIC/SDIA (warned)

Examples:
  rayweave export --format zemax < system.yaml > out.zmx
  rayweave export -o out.zmx < system.yaml | rayweave plot -o lens.svg
  rayweave export --format codev < system.yaml | rayweave import --format codev
  rayweave export --format oslo --config config1 < system.yaml > out.len
  rayweave export --format rayoptics < system.yaml > out.roa
  rayweave export -o out.opt < system.yaml > /dev/null
  rayweave export --format ruby < system.yaml > out.rb && rayweave macro out.rb
`)
	case "scale":
		fmt.Print(`Usage: rayweave scale --efl TARGET [--config ID] < system.yaml > scaled.yaml

Scales a system so its effective focal length equals TARGET (mm). A uniform
scale of every length (radii, thicknesses, diameters, polynomial asphere
coefficients, normalization radii, field image heights and virtual-pupil
positions) by s = TARGET / current_EFL scales the EFL exactly by s, preserving
the f-number and the normalized aberration balance.

Useful for building a starting point at a target focal length before
optimizing (e.g. a 25 mm patent lens scaled to a 50 mm standard).

Options:
  --efl TARGET     target effective focal length (mm, required unless
                   scale.efl is set in the input YAML)
  --config ID      select config by id (multi-config mode); its EFL sets the
                     scale factor applied to every config

Input YAML — scale section (optional; --efl overrides, the effective value is
written back into the output):
  scale:
    efl: 50.0        # target effective focal length (mm)

Example:
  rayweave scale --efl 50 < ref25.yaml | rayweave optimize > optimized.yaml
`)
	case "stop":
		printStopHelp("")
	case "stop insert":
		printStopHelp("insert")
	case "stop remove":
		printStopHelp("remove")
	case "cam prune":
		printHelpText(camPruneHelp)
	case "cam":
		printHelpText(`Usage: rayweave cam [--config ID] [--wl MM] [--max-iter N] [--tolerance T] < system.yaml

First-order cam solve of a multi-config (zoom) system. For every position the
airspaces declared in cam.surfaces are solved on the paraxial trace alone so
that
  1. the position reaches its target EFL,
  2. the paraxial focus lands on the image plane, and
  3. the image plane stays at one fixed Z (unless hold_image_plane: false).
No ray tracing and no merit: the solve is deterministic and takes milliseconds,
so it lays the zoom out before optimize gives it its aberrations. The extra
freedom left when there are more airspaces than conditions is spent on the
smallest layout change from the input (minimum-motion cam).

Solved thicknesses are written back into configs[].surfaces[].thickness, the
same way 'rayweave scale' writes back its scaled surfaces, and reported in a
cam_result section.

Options:
  --config ID          solve only this config (a selector, not a setting)
  --wl MM              reference wavelength in mm for the paraxial solve
                       (default: chief.reference_wavelength, else 0.00058756);
                       written back into chief.reference_wavelength
  --max-iter N         maximum solver iterations (default: cam.max_iterations,
                       else 50); written back into cam.max_iterations
  --tolerance T        convergence tolerance on the residuals in mm (default:
                       cam.tolerance, else 1e-9); written back into cam.tolerance
  --min-airspace MM    lower bound every cam airspace must stay at, in mm
                       (default: cam.min_airspace, else 0 = no bound); a
                       position blocked by it is reported not converged
  --infer              infer cam.surfaces / cam.targets from the document's
                       optimization declarations (thickness variables and efl
                       constraints), write the concrete values back and clear
                       the flag. An inferred field wins over a declared one with
                       a warning.
  --verbose            print one line per accepted iteration to stderr
  --glass-dir DIR      AGF glass catalog directory
  --glass-file FILE    AGF glass catalog file (repeatable)

Inference (--infer / cam.infer):
  cam.surfaces  <- active thickness variables on airspaces (variables,
                   shared_variables, local_variables); the airspace after the
                   surface must be air in every solved position;
  cam.targets   <- each position's active efl constraint, else its declared
                   target, else its current |EFL| (the last resort, with a
                   warning);
  cam.min_airspace <- the variables' shared positive minimum (a mixed
                   declaration is reported, not guessed).
  An inferred field replaces a declared one with a warning; the concrete values
  are written back and infer is cleared.

Input YAML — cam section:
  cam:
    surfaces: [3, 5, 8, 12]      # the *following* airspace of each ID is solved
    image_plane: 17              # default: chief.reference_surface, else last surface
    image_plane_z: 110.0         # default: the first solved config's image-plane Z
    hold_image_plane: true       # default true
    targets:
      - {config: config0, efl: 28.0}
      - {config: config1, efl: 44.0}
      - {config: config2, efl: 70.0}
    max_iterations: 50           # optional
    tolerance: 1.0e-9            # optional
    motion_weight: 0             # optional; >0 trades residual for less motion
    min_airspace: 0.2            # optional; global floor on every cam airspace
    infer: false                 # optional; fill surfaces/targets from the document

The image plane must be the last surface of every solved config. A position
that cannot be solved (too few cam airspaces for the conditions, or a geometry
that would need a negative airspace) is reported as not converged with its
residuals instead of being silently accepted.

Subcommand:
  cam prune            reduce the cam surface set: choose which airspaces must
                       stay variables and fix the rest; see
                       'rayweave help cam prune'

Example:
  rayweave cam < zoom.yaml | rayweave zoom | rayweave query --each
      'zoom_summary.configs[]:id,focal_length,image_plane_z'
`)
	case "asphere":
		fmt.Print(`Usage: rayweave asphere [--t-bins 8] [--pupil-samples 21] [--top-k 3] [--sag-scale 0.2] < system.yaml

Ranks the candidate surfaces for asphere introduction and estimates safe initial
even-order asphere coefficients (conic + A4..A12) from the per-field OPD
residuals. The score rewards surfaces where a rotationally-symmetric asphere can
simultaneously correct the shared (common) OPD across fields while penalising
inter-field conflict, manufacturing difficulty and optimisation instability.

Options:
  --rings N               polar cell radial rings (default 8)
  --angles N              polar cell angular sectors (default 16)
  --t-bins N              beam-frame tangential bins (default 8)
  --pupil-samples N       pupil grid radial samples (default 21)
  --sensitivity-samples N sensitivity trace radial samples (default 9; 0 = analytic proxy)
  --top-k N               number of top-ranked surfaces to fit (default 3)
  --sag-scale α           initial sag scale (default 0.2; try 0.05..0.5)
  --calibrate-scale BOOL  derive each candidate's embedded scale from the measured
                          ray-trace response (on by default; --calibrate-scale false
                          falls back to the fixed sag_scale)
  --scale-probes LIST     verify these scales instead of the quadratic estimate
                          (e.g. "0.1,0.25,0.5,1.0")
  --validate              run a short DLS per fitted surface to verify the asphere improves the merit
  --apply                 insert the top-ranked DLS-validated asphere onto its surface and
                          output the modified system (implies --validate). Pipeline friendly:
                          asphere --validate --apply < lens.yaml | chief | plot
  --dls-iter N            DLS iterations per validated surface (default 20, with --validate)
  --num-rays N            pupil grid rays for validation DLS (default 64)
  --diagnostics LIST      extra diagnostics: opd (OPD map), focus (T/S focus channel)
                          (empty = none; see diagnostics: in asphere_candidate)
  --focus-samples N       rays per T/S fan for the focus channel (default 17)
  --focus-fans LIST       focus channel fans: tangential,sagittal (default both)
  --config ID             select config by id (multi-config mode)
  --glass-dir DIR         AGF glass catalog directory
  --glass-file FILE       AGF glass catalog file (repeatable)

Input: standard system YAML with a chief section (fields + optional
stop_surface). Candidate surfaces default to every non-mirror surface; restrict
with the asphere_candidate: section:

  asphere_candidate:
    candidate_surfaces: [2, 4, 6, 8]
    max_even_order: 10          # 8 -> A4..A8, 10 -> A4..A10, 12 -> A4..A12
    include_conic: true
    preserve_vertex_curvature: true
    sag_scale: 0.2              # safe starting scale (try 0.05..0.5)
    calibrate_scale: true       # per-surface scale from the measured response
    scale_probes: []            # explicit scales to verify ([] = quadratic)
    t_bins: 8
    pupil_samples_radial: 21
    sensitivity_samples: 9      # 0 = analytic proxy only
    remove_tilt: true
    remove_defocus: false
    top_k: 3
    min_rays_per_cell: 3
    validate: false             # run the short-DLS validation (--validate)
    apply: false                # insert the top validated asphere (--apply)
    validation_dls_iter: 20     # --dls-iter
    validation_num_rays: 64     # --num-rays
    diagnostics: []             # opd | focus (extra output channels)
    focus_samples: 17           # rays per T/S fan (focus channel)
    focus_fans: []              # empty = tangential + sagittal
    cell_rings: 8               # polar cell rings (--rings)
    cell_angles: 16             # polar cell sectors (--angles)
     score_weights: {common: 0.30, unique: 0.10, fit: 0.20, sensitivity: 0.15,
                     conflict: 0.10, asym: 0.10, manufacturing: 0.05}

Flags override the asphere_candidate: values; the effective (flag-won) values
are written back into the output's asphere_candidate: section (CLI/YAML rule).

Piston is always removed (per-field OPD referenced to the field mean), so
there is no piston knob. The former remove_piston / max_sag / max_slope_deg /
max_curvature_variation keys were removed from the document schema and are
ignored.

Output: YAML with an asphere_candidate_result: section (rankings with
coefficients, scaled_coefficients, calibrated_coefficients, sensitivity with
the calibrated_scale/merit/improvement, and, with --validate, a
validation block per fitted surface reporting the before/after short-DLS
merit and the DLS-solved coefficients, plus opd_profiles: each candidate
surface's per-field mean OPD across the footprint radius for the
OPD-overlap comparison). Pipe into optimize to apply:
  rayweave asphere < lens.yaml | rayweave optimize > optimized.yaml
  rayweave asphere --validate < lens.yaml | rayweave optimize > optimized.yaml
  rayweave asphere --validate --apply < lens.yaml | rayweave chief | rayweave plot

See docs/asphere.md and docs/methods/asphere-candidates.md for details.
`)
	case "analysis psf":
		fmt.Print(`Usage: rayweave analysis psf [--ref-surface N] [--psf-grid 64] [--psf-width W] [--num-rays N] < input.yaml

Computes the point-spread function on the flat image plane for each field and
wavelength via direct vector Huygens integration:
  per-field polarized ray tracing → non-uniform wavefront samples (Delaunay-
  triangulated reference surface) → vector Huygens integral → PSF(x,y).
No FFT; works for fisheye and other strongly non-paraxial systems. The default
input polarization is right-handed circular (RCP); RCP+LCP gives the
polarization-averaged (unpolarised) PSF.

Options:
  --ref-surface N     reference surface ID for wavefront sampling
                         (default: the last optical surface)
  --psf-grid N        image-plane pixels per side (default 64)
  --psf-width W       evaluation half-width in mm (default: auto from Airy
                         disk and geometric spot)
  --num-rays N        pupil grid rays (default 400 monochromatic,
                         1600 polychromatic ≈ 40×40 polar)
  --fields I1,I2,...  field indices to compute (default: all)
  --wavelengths W1,...  wavelengths in mm (default: chief wavelengths,
                         else 587.56 nm)
  --wavelength-set S  wavelength set: design (config wavelengths with
                         weights) | spectral (document spectrum) | custom
  --polarization S    RCP (default) | LCP | X | Y | RCP+LCP
  --spectral S        polychromatic ("white") PSF: D65 (default) | FLAT
  --psf-workers N     parallel workers for the Huygens integral and wavefront
                         tracing (default: GOMAXPROCS)
  --max-freq N        MTF frequency cap in cycles/mm (default:
                         psf.mtf_config.max_frequency, else the Nyquist)
  --mtf-spectral S    MTF polychromatic weighting: D65 (default) | FLAT
                         (independent of PSF spectral)
  --mtf-combination S MTF combination method: intensity (default) | otf
  --best-focus        evaluate each field at its best-focus image plane
                         (the shift maximizing the coherent PSF peak, seeded by
                         the geometric spot-RMS focus), so a field-curved
                         system's defocus-dominated fixed-plane Strehl is
                         replaced by the wavefront-quality number
  --focus-plane ''|all|white  evaluate at a common image plane instead of the
                         input one: 'all' moves it to the single all-field best
                         focus (reference wavelength); 'white' uses the
                         wavelength-weighted white best focus; both report the
                         applied shift on stderr
  --converge-check BOOL  label sampling convergence by re-evaluating each result
                         at a higher ray count (on by default; --converge-check
                         false skips the 1.5x re-evaluation)
  --converge-tol T     relative Strehl change threshold for --converge-check
                         (default 0.10)
  --yaml FILE         write full structured data (intensity, Ex/Ey/Ez,
                         encircled energy, wavefront OPD) to FILE, one
                         index-suffixed file per result
  --csv FILE          write a gnuplot x,y,intensity map to FILE, one
                         index-suffixed file per result
  --config ID         select config by id (multi-config mode)
  --glass-dir DIR     AGF glass catalog directory
  --glass-file FILE   AGF glass catalog file (repeatable)

Input YAML — psf section (optional; flags override):
  psf:
    reference_surface: 7
    grid_size: 64
    half_width: 0.01
    num_rays: 400
    huygens_workers: 8
    fields: [0, 1]
    wavelengths: [0.00058756, 0.00048613]
    polarization: "RCP+LCP"
    spectral_curve: D65
    best_focus: false
    mtf_config:
      max_frequency: 200
      spectral_curve: D65
      combination_method: otf

Output: augmented YAML with an analysis_results psf entry carrying a
lightweight psf_results[] summary (Strehl, FWHM, centroid, encircled energy,
Airy radius, sampling counts). Full grids are written to --yaml/--csv files
referenced by output_file.

Notes:
  - The default reference surface is the last optical surface (the surface
    before the image plane). The wavefront is sampled there and propagated to
    the fixed flat image plane; field curvature and defocus therefore appear
    naturally in the PSF.
  - --best-focus (or psf.best_focus) evaluates each field at its best-focus
    image plane instead: the plane shift that minimizes the geometric spot RMS
    is applied per field before the Huygens integral, removing field-curvature
    defocus. Use it when the fixed-plane Strehl is dominated by focus, e.g. to
    compare against the analysis wavefront command's best-focus rms/strehl. The applied
    shift is reported per result as best_focus_shift_mm.
  - The image grid is auto-enlarged when the requested grid would leave the
    Airy core smaller than a pixel (fast or aberrated systems, where the
    geometric spot dominates the window): the peak-ratio Strehl is only
    meaningful when the diffraction-limited reference core is resolved, so the
    grid is raised until the pixel pitch is <= Airy radius/2. The effective
    grid size is reported in analysis_results[].psf_results[].grid_size.
  - For strongly aberrated fields the PSF is a coherent speckle pattern whose
    peak (and hence Strehl) is sensitive to the pupil sampling. Increase
    --num-rays (e.g. 900..1600) for reliable off-axis metrics.
  - The reported wavefront rms_opd/pv_opd are referenced to the best-fit
    sphere (piston + tilt + defocus removed), the standard wavefront
    aberration definition.
`)
	case "focus":
		fmt.Print(`Usage: rayweave focus <mtf|psf|spot> [flags] < input.yaml

Image-plane comparison: evaluate the same system at up to three focus
conventions and report the requested metric for each, so it is clear which
image plane the design actually delivers.

Planes (--planes file,all,best,white; default: the first three):
  file   the image plane as written in the input (no solve)
  all    the single all-field best focus (uniform-weighted wavefront solve),
         the plane a saved escape/optimize minimum carries
  best   each field's own best focus (removes field-curvature defocus)
  white  the wavelength-weighted white best focus (evaluation objective:
         wavefront; the set comes from --wavelength-set or the input table)

Through-focus (--through-focus FROM,STEP,COUNT): replaces the plane comparison
with a scan of COUNT planes at FROM + i*STEP (mm). --planes then selects the
base plane(s) the scan is measured from: file (default) | all | on_axis (the
on-axis best focus); the per-field best base is rejected. One scan is produced
per base; focus_mm is relative to that base.

Sub-subcommands:
  focus mtf   MTF (with Strehl) at the requested spatial frequencies,
              tabulated per (field, wavelength) x plane.
  focus psf   PSF metrics (Strehl, FWHM, encircled energy, centroid) per
              (field, wavelength) x plane.
  focus spot  geometric (ray) spot RMS and its tangential/sagittal (rms_t,
              rms_s) and x/y (rms_x, rms_y) decompositions per plane. Needs no
              Huygens integral, so it is much cheaper than focus psf.

The base analysis psf command remains the single-plane imaging measurement; focus
is the plane-comparison layer on top of the same engine.

Options (all sub-subcommands):
  --wavelengths W1,...  wavelengths in mm (default: config wavelengths,
                          else the chief reference wavelength)
  --wavelength-set S    wavelength set: design (config wavelengths with
                          weights) | spectral (document spectrum) | custom
  --fields I1,I2,...    field indices to compare (default: all)
  --planes LIST         file,all,best,white (default: the first three); with
                          --through-focus: base planes file,all,on_axis
                          (default: file)
  --through-focus F,S,N through-focus scan FROM,STEP,COUNT (mm, number of
                          planes); scans around each base plane in --planes
  --num-rays N          pupil grid rays (default 400)
  --psf-grid N          image-plane pixels per side (mtf/psf; default 64)
  --ref-surface N       reference surface ID for wavefront sampling
                          (default: the last optical surface)
  --polarization S      RCP (default) | LCP | X | Y | RCP+LCP
  --converge-check BOOL label sampling convergence (mtf/psf; default: off)
  --config ID           select config by id (multi-config mode)
  --glass-dir DIR       AGF glass catalog directory
  --glass-file FILE     AGF glass catalog file (repeatable)
  focus mtf only:
  --frequencies F1,...  spatial frequencies in cycles/mm (default: 50)

Input YAML — focus section (optional; flags override):
  focus:
    mtf:
      wavelengths: [0.0004861, 0.0005876, 0.0006563]
      wavelength_set: design   # or spectral | custom
      frequencies: [30, 50, 80]
      planes: [file, all, best]
    psf:
      planes: [all, best]
      through_focus: {from: 0.0, step: 0.01, count: 10}
    spot:
      planes: [file, all, best]

Output: augmented YAML with a focus_comparison section holding the mtf, psf or
spot table (rows = field x wavelength, each with the file / focus_plane_all /
best_focus plane blocks), or a through_focus scan when --through-focus is
given. No table is printed to stderr; pipe the output into "rayweave list
focus" for a human-readable comparison.
`)
	case "analysis wavefront":
		fmt.Print(`Usage: rayweave analysis wavefront [flags] < pipeline.yaml

Wavefront analysis on the reference surface (default: the last optical
surface): per-field polarized ray tracing → always-computed paraboloid fit
(ax² + by² + cxy + dx + ey + f) → best-focus sphere (geometric spot RMS along
the image-plane normal) → stabilized Fringe-Zernike decomposition of the
low-order-removed residual → weighted best-image-plane shift.

The pipeline YAML carries a lightweight analysis_results wavefront entry
(coefficients and RMS/PV/Strehl only). Full wavefront data (scattered samples
+ interpolated residual-OPD map) go to --yaml/--csv files referenced by
output_file.

Options:
  --ref-surface N      reference surface ID for wavefront sampling
                         (default: the last optical surface)
  --num-rays N         pupil grid rays (default 400)
  --fields I1,I2,...   field indices to compute (default: all)
  --wavelengths W1,...   wavelengths in mm (default: chief wavelengths,
                         else 587.56 nm)
  --wavelength-set S   wavelength set: design (config wavelengths with
                         weights) | spectral (document spectrum) | custom
  --polarization S     RCP (default) | LCP | X | Y | RCP+LCP
  --zernike-order N    highest Fringe Zernike index to fit (default 15)
  --wavefront-workers N  per-field task parallelism (default: GOMAXPROCS)
  --map-grid N         wavefront map resolution per side for --csv (default 64)
  --best-focus         compute the weighted best image-plane shift and apply it
                         to the output configs' image-plane decenter
  --focus-weight T     best-focus weighting: uniform (default) | custom
  --focus-weights W1,...  per-field weights when --focus-weight custom
  --output-shifted-lens FILE  write the shifted lens document to FILE
  --yaml FILE          write full structured data (scattered samples + map) to
                         FILE, one index-suffixed file per result
  --csv FILE           write a gnuplot x,y,opd wavefront map to FILE, one
                         index-suffixed file per result
  --config ID          select config by id (multi-config mode)
  --glass-dir DIR      AGF glass catalog directory
  --glass-file FILE    AGF glass catalog file (repeatable)

Input YAML — wavefront section (optional; flags override):
  wavefront:
    reference_surface: 7
    num_rays: 400
    fields: [0, 1]
    wavelengths: [0.00058756]
    wavelength_set: design    # or spectral | custom
    polarization: "RCP"
    zernike_max_order: 15
    workers: 8
    map_grid: 64
    best_focus:
      enabled: true
      weight_type: "uniform"   # uniform | custom
      custom_weights: []
      output_shifted_lens: "shifted.yaml"

Output: augmented YAML with an analysis_results wavefront entry (per-field
paraboloid, best-fit-sphere, stabilized Fringe-Zernike, statistics; plus
best_focus when enabled). With --best-focus the image plane of each output config is moved to
the weighted best-fit-sphere focus by adjusting its decenter Z shift, so the
output can be piped straight into analysis psf (or trace/plot) for a best-focus
PSF.

Notes:
  - statistics.rms/pv/strehl are referenced to the best-fit sphere (piston +
    tilt + defocus removed, astigmatism retained) and match analysis psf --best-focus's
    rms_opd/pv_opd and Strehl. Strehl is the exact peak-ratio
    |<e^{i(2pi/lambda)W}>|^2 (pupil-area-weighted coherent average of the
    residual wavefront W), which stays meaningful for residual RMS beyond the
    Marechal limit (~0.2 lambda) where exp(-(2π·σ/λ)²) collapses towards 0.
`)
	case "tmm":
		fmt.Print(`Usage: rayweave tmm < input.yaml

Thin-film coating analysis via transfer-matrix method.

Input YAML:
  n_air: 1.0                    # incident medium refractive index
  n_sub: 1.5                    # substrate refractive index
  theta_deg: 0                  # angle of incidence (degrees)
  lambda: 0.00055               # wavelength (mm)
  layers:
    - thickness: 100            # layer thickness (nm)
      n: 1.38                   # layer refractive index
    - thickness: 150
      n: 1.65

Output: Rs, Ts, Rp, Tp (s- and p-polarisation reflectance/transmittance)
`)
	case "query":
		printHelpText(`Usage: rayweave query [flags] [SELECTOR] < input.yaml

YAML/JSONL selector with in-memory edits: prints one plain-text value per
invocation (the value the demo scripts used to fetch with python3 + PyYAML).
Works on any YAML on stdin, including output of the other subcommands.

SELECTOR is an expression; paths are a subset of it:
  paraxial_result.focal_length
  chief_rays[0].spot_stats.rms_r
  chief_rays[field_angle=0].spot_stats.rms_r     (filter by equality)
  configs[id=config1].surfaces[id=2].thickness
  results[].surfaces[interaction=REFLECT].intensity_s
  .                    the whole document (like jq .)
  .ray                 shorthand for ray (leading dot is stripped)

Expressions also support arithmetic (+ - * / %), comparisons, &&/||/!,
{...}/[...] literals, and the functions abs sqrt pow min max sin cos tan
asin acos atan atan2 radians degrees exp log floor ceil round len has.

Output modes:
  default   scalar -> raw text line; a single-element array unwraps; a
            larger array prints as [a b c]
  --yaml    serialize the result as YAML (subtree dump, records, lists)
  --json    serialize the result as JSON
  --csv     PATH:col1,col2,... -> CSV rows, skipping rows with missing
            columns (add --csv-header for a header; --csv-keep-all to keep all rows)
  --gate    evaluate EXPR, print the value and exit 0/1 by truthiness

Iteration and aggregates:
  --each 'PATH:col1,col2,...'   one row per element (format with --printf)
  --count PATH   non-null element count   --len PATH   array length
  --sum PATH     sum of numeric values    --product PATH  product
  --stdev PATH   population standard deviation of numeric values

Bindings (evaluated in order; later ones can reference earlier ones):
  --set VAR=EXPR   a PATH, a number, or an arithmetic expression
  --yaml --set a=... --set b=...        emit a {a:.., b:..} record

Mutations (in-memory deep copy; repeatable, later edits see earlier ones):
  --edit 'PATH = VALUE'        set (auto-creates intermediate maps)
  --edit 'PATH |= EXPR'        update with . bound to current value
  --edit 'ARR += VALUE'        append to array (also ARR[] += VALUE)
  --edit 'ARR -= INDEX'        remove array element at INDEX
  --edit 'del PATH'            delete map key or array element
  PATH is dot/index chain (a.b[0].c); VALUE/EXPR is any expression.
  Example: rayweave query --yaml --edit 'surfaces[0].thickness = 5.5' '.' < lens.yaml
  See docs/query.md §10 for details.

Input:
  YAML on stdin (default). With --jsonl read one JSON object per line
  (e.g. "optimize --log" or "escape --log" output); --where EXPR keeps
  matching lines, --first uses the first match instead of the last, and
  --count '[]' counts the matching lines.

Options:
  --default STR    value printed when a scalar is missing/null (default -1)
  --default-num STR numeric default for missing/null --each columns (e.g. NaN, 0)
  --printf FMT     Go fmt format string (e.g. '%.4f') for the output value
  --printf-nan-empty with --printf, replace NaN values with width-matched spaces
  -r, --raw        raw text output (the default for scalars)
  --expr EXPR      same as the positional SELECTOR
  --edit EXPR      mutation expression (repeatable; see Mutations above)
  --set VAR=EXPR   bind variable (repeatable)

Examples:
  rayweave paraxial < lens.yaml | rayweave query -r paraxial_result.focal_length
  rayweave chief < lens.yaml \
    | rayweave query --expr '100*(ih-efl*tan(radians(a)))/(efl*tan(radians(a)))' \
        --set ih=chief_rays[1].image_height[1] --set a=chief_rays[1].field_angle \
        --set efl=50.0
  rayweave optimize --log opt.jsonl < lens.yaml > out.yaml
  rayweave query --jsonl --where 'has("status")' -r status < opt.jsonl
  rayweave query --jsonl --where 'event=="breakdown"' \
    --each 'terms:key,value' --printf '  %s: %.6e' < opt.jsonl
  rayweave query --count 'chief_rays[0].grid_points[].image_x' < chief.yaml
  rayweave query --len 'chief_rays[0].grid_points' < chief.yaml
  rayweave query --gate 'abs(efl-50.0)<=0.01' --set efl=paraxial_result.focal_length
  echo 'a: {b: 1}' | rayweave query --yaml --edit 'a.b |= . + 1' '.'
  rayweave query --each 'surfaces[]:id,radius,thickness' \
    --default-num NaN --printf-nan-empty --printf '%d,%8.4f,%8.4f' < lens.yaml

See docs/query.md for the full manual.
`)
	case "zoom":
		printHelpText(`Usage: rayweave zoom [--wl MM] [--num-rays N] [--config ID] < system.yaml

Summarises every active configuration of a multi-config (zoom) system in one
zoom_summary section: the first order of that position, each field's image
height, its spot RMS and the surviving fraction of its prescribed pupil grid.
Read-only — nothing is sized and no merit is evaluated — so it answers "where
are the zoom positions?" without looping paraxial and chief by hand.

Options:
  --wl MM              reference wavelength in mm for the first-order trace and
                       the grids (default: chief.reference_wavelength, else
                       0.00058756); written back into chief.reference_wavelength
  --num-rays N         pupil-grid rays per field (default: chief.num_rays, else
                       64); written back into chief.num_rays when given
  --config ID          summarise only this config (a selector, not a setting)
  --glass-dir DIR      AGF glass catalog directory
  --glass-file FILE    AGF glass catalog file (repeatable)

Output: augmented YAML with a zoom_summary: section:

  zoom_summary:
    reference_wavelength: 0.00058756
    num_rays: 64
    configs:
      - id: config0            # one row per config (zoom position)
        active: true
        focal_length: ...      # paraxial, same value paraxial_result reports
        entrance_pupil_diameter: ...
        image_space_f_number: ...       # working f-number
        inf_conj_image_space_f_number: ...  # design f-number
        total_track: ...       # first surface to image plane (mm)
        image_plane_z: ...     # reference surface vertex Z (document frame)
        fields:
          - field_index: 0
            angle_deg: 0
            image_height: 0
            spot_rms: ...      # mm, chief_rays[].spot_stats.rms_r
            vignetting: 1      # surviving / launched grid rays
            grid_total: 64
            grid_surviving: 64

Examples:
  rayweave zoom < zoom.yaml
  rayweave zoom --config config2 --num-rays 128 < zoom.yaml
  rayweave zoom < zoom.yaml | rayweave query --each 'zoom_summary.configs[]:id,focal_length,image_plane_z'
`)
	case "list":
		fmt.Print(`Usage: rayweave list [--format table|yaml|json|csv] [--config ID]
                   [--glass-dir DIR] [--curvature] [--computed-aperture] [--all-glasses]
                   [--roles] [--summary] [--definitions] [TARGET...] < input.yaml

Read-only listing of an optical system's definition data. Unlike the pipeline
subcommands, list never traces rays and prints formatted tables by default,
not pipeline YAML.

Targets (space-separated, flags may appear before or after them;
default: surfaces, glass, paraxial and fields — the keyword "default"
expands to this set in place, e.g. "list default merit" shows the default
targets followed by merit; the keyword "all" expands to all targets
and implies --computed-aperture, --all-glasses, and --roles):
  surfaces   surface table of the selected config (object plane 0 excluded)
              With --computed-aperture, also shows the per-surface
              computed_diameter (the last fit result; empty = never fitted)
  gaps       adjacent-surface clearance table of the selected config: glass
             edge thickness and element-to-element rim gap, with vertex gap,
             minimum gap, radius at the minimum, maximum measured radius,
             first crossing radius and OK/CROSSED status. Negative gap marks
             two surfaces that cross.
  glass      refractive-index table of the glasses used by the selected
             config's surfaces (first-use order) plus unresolved keys.
             With --all-glasses, also includes the remaining glass_catalog entries.
             When the document carries optimization.glass.candidates, a
             candidates table follows; glass_sweep_result, glass_rank_result,
             glass_assign_result and glass_selection_result are rendered too
  paraxial   first-order paraxial properties (EFL, F/#, NA, EPD, BFL, etc.)
             With --roles, also includes the per-element glass-role table
  fields     field-of-view definitions from chief.fields[] (or configs[].fields[]
             as fallback). Shows each field's type (angle, image_height, height)
             with input values from the YAML and computed values (actual angle,
             image height) from the real-ray chief trace. When input and computed
             values match, only one is shown; when they differ (e.g. image_height
             mode where the angle is solved iteratively), both are shown.
  wavelengths design wavelength table of the selected config: value (nm), label,
             declared and normalised weight, whether weight <= 0 excludes it,
             plus chief.reference_wavelength and the document spectrum.
  rays       ray trace results from results[] section (requires trace output).
             Shows a summary table (ID, λ, OPL, Is/Ip, final cumulative
             transmittance Tcum s/p, surface/transmit/miss counts) plus
             per-surface detail (position, direction, interaction, OPL,
             per-surface intensity Is/Ip, Jones vector, cumulative transmittance
             from entrance (Tcum s/p), and with --details data: reflection
             intensity Irs/Irp, angle of incidence, n1/n2, Fresnel coefficients)
             when the data contains surface results. Use --summary to show only
             the summary table; --definitions also lists the declared ray
             definitions (rays[] and chief_rays[], origin/direction/path,
             traced flag). Detail rows include Seg[mm], the distance from the
             previous surface hit, and the output always carries Chief Grids
             when chief_rays[] holds full-grid survival/miss counts.
  merit      merit function definition from configs[].merit, configs[].merit_modes
             and configs[].constraints. Shows merit terms (kind, field, wavelength,
             weight, target), merit modes with term counts, and constraints.
             When piped from optimize/escape, also shows the optimization result
             (status, iterations, merit).
  optimization optimization configuration from optimization[]: solver settings
             (method, max_iter, tol, mu, ...), variables (per-config,
             shared with bindings, local), the merit_schedule section, and the
             sub-configs (escape, pso, glass_hull, degenerate, power_solve,
             region_active, adaptive_damping). Constraints are not shown here —
             the effective constraint display lives in the merit target (per-
             config constraints, else inherited from optimization.constraints).
              When piped from optimize, also shows the optimization result
              (status, iterations, active mode, metric value).
  seed       seed result sections: seed_result (funnel, families, kept
             candidates), seed_sweep_result (campaign totals and per-chunk
             counts from seed_candidates) and seed_selection_result (the
             selected starts). A document with none prints an empty section.
  global     global optimisation results for either global method (escape or
             pso). Reads either the global_result section of a pipeline
             document or, when the input is detected to be an escape/pso JSONL
             run log (a --log file or a captured --verbose stream), the
             equivalent information reconstructed from the log: the run
             parameters (escape-only ones listed for an escape run), the run
             aggregate (workers, cycles, explorations, minima, run elapsed),
             the local minima (merit-sorted rank and classification), and a
             worker table with each worker's completion state (completed /
             timeout / interrupted / retired), cycles reached, exploration and
             recording counts, best merit,
             elapsed time and retirement reason. It also lists the run-level
             log events (Log Events): the signals the process received with the
             stage they stopped at (interrupt / interrupt_dls / force_quit), the
             resource-guard actions and samples, and errors. Infeasible basins
             are a separate list (a document shows them only with
             --keep-infeasible; a run log always has them) and never count as
             the best solution. From a pipeline document the per-minimum file
             names and element powers are shown as well (file directory when all
             minima share the same path); a run log recovers the file names
             from the log itself — both the --log file and a captured --verbose
             stream — and the minimum classification with it.
  focus      image-plane comparison results from focus_comparison (requires
             focus mtf / focus psf / focus spot output). Auto-detects the mtf,
             psf, spot or through_focus sub-section and renders the per-(field,
             wavelength) x plane table (file / focus_plane_all / best_focus), the
             through-focus scan (base x focus_mm), plus the MTF/PSF/spot metrics.
  cam        first-order cam report: the declaration from cam (surfaces,
             targets, image plane, solver controls, airspace floor / ceiling),
             the solve from cam_result (image plane Z, wavelength, convergence,
             one row per position with its EFL, focus, residuals and iterations,
             the solved airspaces and the stroke table across the positions), and
             the cam prune report from cam_prune (kept surfaces, dropped
             airspaces with their fixed thickness, or the reason no reduction
             was possible). Requires cam / cam prune output. It is not part of
             the default set nor of the "all" keyword — the report belongs to an
             earlier pipeline stage, so name it explicitly.
  summary    compact, JSON-safe view of the document (yaml/json only): configs
             become ids and surface counts, rays/grid_points become counts,
             results[] keeps its scalars and drops the per-surface path, and
             chief_rays[] keeps the per-field spot_stats. This is also what the
             MCP server returns as its tool summary.

Options:
  --format table|yaml|json|csv   output format (default table)
  --config ID                    select config by id (multi-config mode)
  --glass-dir DIR                AGF glass catalog directory
  --glass-file FILE              AGF glass catalog file (repeatable)
  --curvature                    show curvature instead of radius
  --computed-aperture            for surfaces: show the computed_diameter
                                 column (the last fit result)
  --all-glasses                 for glass: show all glasses, including
                                 glass_catalog entries not used by any surface
  --roles                        for paraxial: also show element roles table
  --summary                      for rays: show only summary (no per-surface detail)
  --definitions                  for rays: also list the declared ray definitions
                                 (rays[] and chief_rays[])

surfaces columns: ID, Type, Radius[mm] (or Curvature[1/mm] with --curvature),
Thickness[mm], Material, Diameter[mm], and with --computed-aperture a
Computed[mm] column (the last fit result). A flat surface has no finite
radius: it is shown as "inf" in tables and null/empty in yaml/json/csv.

gaps columns: Front, Back, Kind (edge | rim), Vertex[mm], MinGap[mm],
AtR[mm] (radius where the minimum occurs), HMax[mm] (measured rim/beam
radius), CrossR[mm] (first radius where the surfaces meet, "-" if none) and
Status (OK | CROSSED). Structured output carries the same fields under gaps[].

When the config contains aspheric surfaces (asphere_polynomial /
asphere_zernike), an "Asphere Coefficients:" section follows the Surfaces:
section with one row per asphere: ID, Type, Conic, and the even-order
coefficients A4..A12 present on that surface. With no aspheres the section
is omitted entirely; structured output carries it under
asphere_coefficients only when non-empty.

Without --config and with multiple configs whose common surface IDs carry
different thickness across configs, a final "Thickness Differences:"
section compares them: one row per config (Config index + Name), one column
per differing surface headed Surface <ID>. The section is skipped when
--config is given or no differences exist; structured output carries it
under thickness_differences only when non-empty.

Material column: AIR, resolved catalog glass name (+ manufacturer when known),
inline model glass as nd:vd, or the raw key when it does not resolve in the
catalog.

glass columns: Name, Mfr (only when a glass carries a manufacturer), Type,
nd and vd (the d-line index and Abbe number: stored values when present,
computed from the dispersion data otherwise; vd is "-" for constant-index
glasses), and one n column per collected wavelength (longest first).
Wavelengths come
from chief.reference_wavelength and every config's wavelengths, deduplicated;
the d line is used when the input carries none. Type labels: the dispersion
formula name for catalog glasses, "constant" for a fixed index, "model" for
nd/vd-based glasses, "tabulated" for index tables, "-" for keys that do not
resolve in the catalog (their nd/vd/n cells are empty; a warning is printed).

paraxial shows first-order optical properties: EFL, BFL, F/#, NA, entrance/exit
pupil diameter and location, half-angle of view, total track, and magnification
(for finite conjugates). With --roles, a per-element glass-role table is
appended showing surface IDs, thin-lens power, chromatic weight, role
(dominant/compensating/neutral), and target vd/nd.

Examples:
  rayweave list < lens.yaml
  rayweave list --config wide < lens.yaml
  rayweave list --curvature --format csv < lens.yaml
  rayweave list surfaces glass < lens.yaml
  rayweave list paraxial < lens.yaml
  rayweave list paraxial --roles < lens.yaml
  rayweave escape --log run.jsonl < lens.yaml > out.yaml
  rayweave list global < run.jsonl
  rayweave trace single --origin 0,5,-100 --angle-yz 5 < lens.yaml | rayweave list rays
  rayweave chief | rayweave trace | rayweave list rays --summary
  rayweave focus psf --planes all,best < lens.yaml | rayweave list focus
  rayweave focus mtf --frequencies 30,50,80 < lens.yaml | rayweave list focus --format csv
  rayweave cam < zoom.yaml | rayweave list cam
  rayweave cam prune < zoom.yaml | rayweave list cam --format csv
`)
	case "seed":
		fmt.Print(`Usage: rayweave seed <run|sweep|merge|select> [options] < input.yaml

Samples the optimization variable box of the drawn config (config 0, the wide
end), repairs each draw into a usable first-order layout, gates it on the
first-order targets and track, scores the survivors on a real-ray spot, and
groups them into solution families. The kept seeds are starts for ` + "`escape`" + ` / ` + "`pso`" + `.

Sub-commands:
  run      one draw; writes the augmented document to stdout
  sweep    repeat run over a chunk campaign (--chunks/--hours, --out DIR)
  merge    join several campaign documents into one (--in FILE, repeatable)
  select   cluster a campaign's seeds and write the handover document

Run 'rayweave help seed run|sweep|merge|select' for the options of each task.
Glass selection is its own family: 'rayweave help glass rank|sweep|select|assign|merge'.

Common settings live in optimization.seed; CLI flags override them, and only
the flags actually given are written back. Old flat keys are an error that
names their replacement.
`)
	case "seed run":
		fmt.Print(`Usage: rayweave seed run [options] < zoom.yaml

Samples the optimization variable box of config 0 — the wide end — with a Sobol
low-discrepancy sequence, repairs each draw into a usable first-order layout
(cam airspaces, stop, optionally thicknesses), gates it on the first-order
targets and total track, scores the survivors on a real-ray grid spot, and groups
them into solution families (element powers, with the stop's gap, plus optionally
the drawn config's air gaps). The kept seeds are diverse starts for ` + "`escape`" + ` / ` + "`pso`" + `;
the best one is also written into configs[].surfaces.

Document rules (enforced, not options):
  configs[0] must be active and have the smallest |EFL| target — it is what the
  samples draw;
  every other active config must be a cam target, and the cam's efl must match
  that config's efl constraint.

CLI options are overrides of optimization.seed (a flag wins, and only the flags
actually given are written back). Old flat keys are an error that names their
replacement.

Options:
  --draws N              variable vectors to draw per stage (default 1000)
  --keep N               seeds to keep (default 10)
  --sampler sobol|uniform|lhs   sampler (default sobol)
  --box bounds|jitter    sampling box (default bounds)
  --jitter F             jitter half-width as a fraction of the range
                         (default 0.3; box jitter only)
  --scramble N           Sobol digital-shift seed, not a random seed
                         (0 = unscrambled; default 1)
  --score grid|fan       score mode: grid (pupil grid) or fan (chief + upper/
                         lower marginal per field, scaled by fields[].pupil_fraction)
  --grid-rays N          pupil-grid rays for the gates and the score (default 16)
  --close-curvature N    surface whose curvature is solved from the drawn
                         config's EFL (0 = the last active curvature variable)
  --stop-materialize true|false
                         convert the virtual entrance pupil into a real plane
                         stop when the seed is saved (default false)
  --stop-place MODE      pupil (solve the plane imaging the virtual pupil) |
                         gap (put the iris at a fraction of the host gap)
  --stop-anchor SIDE     where the stop sits in the other positions: rear
                         (default) | front
  --stop-surface N       surface whose following airspace hosts the stop
                         (0 = search every gap)
  --stop-fraction F      iris position within the host gap for --stop-place gap
                         (default 0.5)
  --paraxial-repair true|false
                         solve a single-config lens's EFL/BFD after the draw
                         (default false; a group curvature solve + one airspace)
  --repair-gap N         surface whose thickness the paraxial repair adjusts
  --repair-iterations N  paraxial-repair rounds (default 3)
  --thickness-repair     grow active element thickness variables to meet the
                         edge floor
  --efl-tolerance R      relative EFL error a sample may have (default 0.01)
  --epd-tolerance R      relative EPD error a sample may have (default 0.05)
  --stop-margin F        multiply the EPD-repaired stop diameter (default 1.0)
  --min-vignetting R     warn when the saved lens's prescribed-pupil survival
                         is below this (default 0.5; 0 = report every seed)
  --gate-margin R        how far outside a limit a gate must sit before it
                         rejects (default 0; the device screen uses 0.1)
  --max-track MM         reject a candidate above this total track (0 = off)
  --min-gap MM           smallest airspace a cam solve may leave (default 0.05)
  --max-gap MM           largest internal airspace a sample may carry (0 = no
                         ceiling; the back focus is exempt)
  --min-edge MM          geometric glass-edge floor of the gate (default 0.1)
  --min-rim MM           element-to-element clearance at the shared rim,
                         measured at save on the sized diameters (default 0.2;
                         0 = no gate)
  --back-focus MM        gate the paraxial back focal distance (last surface ->
                         focus) to MM (0 = no gate)
  --back-focus-tolerance R   relative back-focal tolerance (default 0.05)
  --back-focus-kind K        target (default) or min (BFL >= target)
  --confirm keep|drop    keep (default) a device-scored seed whose CPU
                         confirmation misses a gate, or drop it
  --cluster true|false   group the seeds into families (default true)
  --min-size N           smallest family (default: max(5, 2% of feasible))
  --min-samples N        HDBSCAN neighbourhood size (default: min-size)
  --cluster-epsilon F    HDBSCAN cluster_selection_epsilon: merge a family whose
                         separation is below F (default 0 = no merge)
  --allow-single true|false   one family when the set is a single dense group
                         (default true)
  --whitening true|false normalise each power dimension by its spread
                         (default true)
  --fingerprint NAME     clustering vector: "" (element powers) or
                         wide_powers+gaps (adds the drawn config's air gaps)
  --max-points N         feasible candidates that are clustered/stored
                         (default 20000; the best by score are kept)
  --device MODE          evaluation device: auto (hardware GPU, else CPU) |
                         gpu | cpu | software (SPIR-V interpreter, debug)
  --allow-software       let --device auto use the interpreter when no
                         hardware adapter exists (off by default)
  --gpu-adapter NAME     pin the adapter by index or by a name/vendor substring
  --screen-margin R      how far outside a limit the device screen rejects, as
                         a fraction (default 1.10; 1.0 = the exact boundary)
  --confirm-band R       hand a screen miss within this band (beyond the 10%
                         margin) to the CPU instead of rejecting it (default
                         0.1; 0 = reject at the margin)
  --gpu-list             list the WebGPU adapters and exit
  --workers N            evaluation workers (default GOMAXPROCS)
  --save PREFIX          save every usable kept seed (PREFIX0.yaml, PREFIX1.yaml,
                         ...); a .svg PREFIX embeds the document and the rays
  --verbose              print a search summary to stderr
  --log FILE             write the progress stream to FILE
  --glass-dir DIR        AGF glass catalog directory
  --glass-file FILE      AGF glass catalog file (repeatable)
  --cpuprofile FILE      write a CPU profile (pprof) for the sampling loop
                         and the clustering
  --memprofile FILE      write a heap profile (pprof)

Examples:
  rayweave seed run --draws 10000 --keep 10 --verbose < zoom.yaml > seed.yaml
  rayweave seed run --draws 10000 --save seed < zoom.yaml > seed.yaml
`)
	case "seed sweep":
		fmt.Print(`Usage: rayweave seed sweep --chunks N --out DIR [options] < zoom.yaml

Repeats ` + "`seed run`" + ` over a chunk sequence, each chunk with its own digital shift
(chunk i uses scramble + i - 1), and writes cN-sM.yaml (or cN-sM.svg with
--save ...svg) and campaign.jsonl under DIR.
Stdout is the campaign document, written as the run goes: the input document,
then seed_candidates (one flow-style line per usable seed, carrying the lens
the save wrote and its variable vector), then seed_sweep_result (including
out_dir). A resumed or
appended run streams the records the log already holds and then the new
chunks, so its stdout is the campaign, not only this run: the JSONL log is
the store, and there is no second aggregate file.
SIGTERM stops after the chunk in
flight; --resume (default true) skips chunks already recorded in campaign.jsonl (legacy result-cN.yaml is also recognised).
--append N, --chunk-start N and --node-index/--node-count extend or shard a
campaign: the global chunk number fixes the shift, so disjoint ranges never
sample the same point twice.

  --chunks N             chunks to run (0 = until --hours)
  --hours H              wall-clock budget in hours (0 = no deadline)
  --out DIR              directory for the result, seed and log files (required)
  --resume true|false    skip a chunk already recorded (default true)
  --chunk-start N        first global chunk number (default 1) and the digital
                         shift it implies; for appending or sharding
  --append N             run N additional chunks after the last completed chunk
                         recorded in --out (no --chunks needed)
  --node-index N         shard index (0-based) when splitting a campaign
  --node-count N         number of shards; with --chunks M a node runs chunks
                         node-index*M+1 .. (node-index+1)*M
  --draws N              draws per chunk (default: the document's)
  --keep N               seeds per chunk (default: the document's)
  --scramble N           first chunk's digital shift (default 1)
  --save PREFIX          per-chunk seed prefix template (default cN-s, N = the
                         chunk number) and a .svg suffix writes embedded SVG
                         documents with rays instead of YAML
  --device MODE --workers N --verbose --log FILE --glass-dir DIR
`)
	case "glass":
		fmt.Print(`Usage: rayweave glass rank|sweep|select|assign|merge [options] < lens.yaml

Selects catalog glasses, and explicit model glasses from the document catalog,
for the elements whose nd and vd are free. rank proposes candidates per element,
sweep evaluates the combinations, select applies a sweep result, assign applies
explicit choices, and merge unions sweep results. The settings live in
optimization.glass.

Sub-commands:
  rank     rank catalog glasses for each model-glass slot
  sweep    evaluate glass combinations as a campaign
  select   apply one selected sweep combination
  assign   apply explicit SLOT=GLASS assignments
  merge    union the candidates of several sweep result documents

Run 'rayweave help glass rank|sweep|select|assign|merge' for the options of each
task. The catalog listing is 'rayweave list glass'.
`)
	case "glass rank":
		fmt.Print(`Usage: rayweave glass rank [options] < lens.yaml

Ranks catalog glasses, and explicit model glasses from glass_catalog.entries,
for each model-glass nd/vd variable slot and writes the candidate list into
optimization.glass.candidates. The chosen candidate definitions are embedded in
glass_catalog.entries, so sweep/select/assign run without the AGF source. Edit
the glasses list by hand, then run 'rayweave glass sweep'.

Options:
  --manufacturer NAME    limit catalog to this manufacturer (repeatable)
  --count N              candidates to keep per slot (default 8)
  --include-model B      add the slot's model glass as a candidate too
                         (default false; true|false)
  --metric ndvd|sensitivity
                         distance metric (default ndvd)
  --merit-cost           report the optical-merit cost of snapping the current
                         glasses to the nearest catalog glass
  --glass-dir DIR        AGF glass catalog directory
  --glass-file FILE      AGF glass catalog file (repeatable)
  --verbose              print the per-slot ranking to stderr
  --verbose-format FMT   stderr format: jsonl (default) or text; text prints a
                         compact table, jsonl keeps the structured log stream
  --log FILE             write the per-slot ranking to FILE as JSONL (also
                         when --verbose-format text changes stderr)
`)
	case "glass sweep":
		fmt.Print(`Usage: rayweave glass sweep [options] < lens.yaml

Evaluates glass combinations from optimization.glass.candidates and
writes the ranked result as glass_sweep_result. Non-glass variables stay at
their input values.

Options:
  --draws N              combinations per chunk (needed when nothing bounds the run)
  --keep N               combinations to keep (default 10)
  --chunks N             chunks to run (default 1 with --draws)
  --hours H              wall-clock budget in hours (0 = no deadline)
  --out DIR              campaign output directory
  --resume B             skip a completed chunk (default true; true|false)
  --chunk-start N        first global chunk number (default 1)
  --append N             run N additional chunks after the last completed one
  --node-index I         shard index (0-based)
  --node-count N         number of shards
  --device MODE          evaluation device: auto | gpu | cpu | software
  --workers N            evaluation workers (default GOMAXPROCS)
  --save PREFIX          save kept combinations to PREFIX files
  --adjust-efl B         restore the design EFL after the glass swap
                         (default true; true|false)
  --refocus B            put the image plane on the paraxial focus
                         (default false; the design image plane is kept)
  --prefilter N          keep the N best paraxial-colour combinations per
                         chunk before the real-ray spot (0 = off)
  --freeze-fields B      fix image-height field angles at the base design for
                         every combination (default false; true|false)
  --field-scale F        scale the declared image heights when freezing fields
                         (default 1.0; 0.9 evaluates 90% of the field)
  --fan-rays N           use an N-ray meridional fan instead of the polar spot
                         grid (odd N >= 3; 0 = grid; needs --freeze-fields true)
  --grid-rings R         polar-grid rings for an explicit mid-ring grid
                         (needs --grid-spokes and --freeze-fields true)
  --grid-spokes S        polar-grid spokes for an explicit mid-ring grid
                         (needs --grid-rings and --freeze-fields true)
  --verbose              print a summary to stderr
  --verbose-format FMT   stderr format: jsonl (default) or text; text prints
                         one compact line per chunk and a final table
  --log FILE             campaign log file (always JSONL, whatever stderr shows)
  --glass-dir DIR        AGF glass catalog directory
  --glass-file FILE      AGF glass catalog file (repeatable)
`)
	case "glass select":
		fmt.Print(`Usage: rayweave glass sweep ... | rayweave glass select [options]

Reads one or more sweep result documents (stdin and/or --in) and applies one
selected combination to stdout: the catalog glass replaces the model material,
the sweep's EFL repair and refocus policy are replayed, and the nd/vd variables
of the replaced elements are removed. glass_sweep_result and
glass_selection_result stay in the document. --save is optional and writes
the same lens to PREFIX<index>.yaml.

Options:
  --in FILE              sweep result document to merge in memory (repeatable;
                         stdin is also read when present)
  --rank N               ranking to apply to stdout (1 = best; default 1)
  --index N              combination index to apply to stdout (mutually
                         exclusive with --rank; 0 is a valid index)
  --save-top N           also save the top N combinations (requires --save)
  --save PREFIX          write each selected lens to PREFIX<index>.yaml (a
                         format directive in PREFIX is expanded with the index)
  --verbose              print the merged candidate counts to stderr
  --glass-dir DIR        AGF glass catalog directory (when the document has none)
  --glass-file FILE      AGF glass catalog file (repeatable)

The primary (the combination applied to stdout) is always part of the saved
set; --rank 12 --save-top 10 saves ranks 1..10 and 12.
`)
	case "glass assign":
		fmt.Print(`Usage: rayweave glass rank ... | rayweave glass assign --set SLOT=GLASS [...] [options]

Replaces the named model-glass slots with the glasses given by --set and
leaves every other slot as model glass (with its nd/vd variables intact). The
design EFL is repaired by moving the declared curvature/thickness variables, and
the nd/vd variables of the replaced slots are removed. The slots come from
optimization.glass.candidates when present, otherwise from the nd/vd
variables. GLASS must be a catalog key, not an inline nd:vd.

Options:
  --set SLOT=GLASS       assign GLASS to SLOT (repeatable; e.g. --set s1=E-FK5)
  --save FILE            also write the assigned lens to FILE (.yaml is added)
  --adjust-efl B         restore the design EFL after the glass swap
                         (default true; true|false)
  --refocus B            put the image plane on the paraxial focus
                         (default false; the design image plane is kept)
  --glass-dir DIR        AGF glass catalog directory
  --glass-file FILE      AGF glass catalog file (repeatable)

The result is written as glass_assign_result.applied (slot, surface,
bindings, glass) plus the slots left as model_slots.
`)
	case "glass merge":
		fmt.Print(`Usage: rayweave glass merge --in FILE [--in FILE ...] [options]

Unions the kept combinations of several glass-sweep result documents (shards or
resumed campaigns) and writes one result document. Candidates are re-ranked by
score; duplicate combination indices keep the better score. The documents must
share the prescription, rank slots, wavelengths and adjust_efl/refocus policy.

Options:
  --in FILE              sweep result document to merge (repeatable)
  --verbose              print the candidate counts per input to stderr
`)
	case "seed select":
		fmt.Print(`Usage: rayweave seed sweep ... | rayweave seed select [options]
       rayweave seed merge ... | rayweave seed select [options]

Reads a campaign document on stdin (a sweep streamed stdout, or the merge of
several of them) and clusters every usable seed globally (the power pattern first,
HDBSCAN inside each group), and writes the starts the next stage consumes: the
selected seed files and selection.csv under --out, and a handover document on
stdout (the rank-1 prescription with a rigid physical stop, wide EPD = 8.75
constraint, rim_gap >= 0.2 constraints, no cam, and a seed_selection_result.seeds[]
list that escape/pso read for multi-start). A record carries its variable
vector, so a start is rebuilt from the document; a saved file is used when the
record names one. Select settings default from the document's
optimization.seed (select/cluster) when present; CLI options override (and are
written back when given).

  --out DIR              selected seeds and selection.csv (default ./selected)
  --n N                  starts to select (default 300)
  --max-score F          drop seeds above this score before the family
                         round-robin (0 = no cap)
  --fingerprint NAME     clustering vector: "" (element powers) or
                         wide_powers+gaps (needs the campaign's wide_gaps)
  --confirm keep|drop    run chief --all-configs on each start and keep the
                         failures (default) or drop them and fill the quota;
                         skipped when the handover does not materialize the stop
  --stop-materialize true|false
                         convert the virtual entrance pupil into a real plane
                         stop in the handover (default false); not written back
  --min-cluster N        smallest family (default: max(5, 2% of candidates))
  --verbose              print the family and selection summary to stderr
  --glass-dir DIR        AGF glass catalog directory
  --glass-file FILE      AGF glass catalog file (repeatable)
`)
	case "seed merge":
		fmt.Print(`Usage: rayweave seed merge --in FILE [--in FILE ...] > campaign.yaml

Unions the usable-seed records of several campaign documents into one. It is a
data operation, not a selection: no clustering, no thresholds, no geometry. A
sharded campaign runs one sweep per node and each node keeps its own document;
merge is how the shards become the single document seed select reads. Records
are ordered by (chunk, sample_index) and a duplicate of the same pair resolves
to the later input, so a resumed or appended run that repeats a chunk still has
one record per seed. The inputs must describe the same system and variable set
(run settings such as a shard first chunk may differ).

  --in FILE              campaign document to merge; repeat for several (a file,
                         not a directory)
  --verbose              print the record counts per input to stderr
`)
	case "trace single":
		fmt.Print(`Usage: rayweave trace single [FLAGS] < system.yaml

Traces one ray specified by CLI flags and overwrites any existing results.

Options:
  --origin X,Y,Z        ray origin (mm)
  --direction DX,DY,DZ  ray direction vector
  --aim X,Y,Z           aim target (auto-computes direction)
  --angle-yz DEG        incidence angle in YZ plane (degrees)
  --pass-through S:Y:X  pass through Y,X on surface S
  --path 0,1,2,...      surface path (comma-separated; default: sequential)
  --wavelength MM       wavelength (mm)
  --id NAME             ray ID (default: "trace_single")
  --details             add per-surface detail to output YAML
  --verbose             print per-surface info to stderr
  --config ID           select config by id (multi-config mode)
  --glass-dir DIR       AGF glass catalog directory
  --glass-file FILE     AGF glass catalog file (repeatable)
  --lenient             skip aperture checks

Input YAML — trace_single section (CLI flags win, effective values are
written back):
  trace_single:
    origin: [0, 5, -100]
    direction: [0, 0, 1]      # or aim / angle_yz / pass_through
    path: [0, 1, 2, ...]
    wavelength: 0.00058756

Example:
  rayweave trace single --origin 0,5,-100 --angle-yz 5 < lens.yaml
`)
	case "optimize snap":
		fmt.Print(`Usage: rayweave optimize snap [--glass-dir DIR] < optimized.yaml

Replaces every declared nd/vd glass variable with the nearest real catalog
glass (no DLS) and reports the optical-merit cost. Intended for an already
optimized document.

Options:
  --glass-dir DIR  AGF glass catalog directory
  --glass-file FILE  AGF glass catalog file (repeatable)
`)
	case "escape extract":
		fmt.Print(`Usage: rayweave escape extract --index N < escape-output.yaml

Extracts local minimum N from an escape result document as a clean lens YAML.

Options:
  --index N  minimum index (0-based) to extract
`)
	case "pso extract":
		fmt.Print(`Usage: rayweave pso extract --index N < pso-output.yaml

Extracts local minimum N from a PSO result document as a clean lens YAML.

Options:
  --index N  minimum index (0-based) to extract
`)
	case "version":
		fmt.Print(`Usage: rayweave version
       rayweave --version

Prints the RayWeaver version and the git revision embedded at build time, for
example:

  rayweave 0.1.0+ed0c5a7d2a1c

A plain ` + "`go build`" + ` records the VCS revision automatically; a dirty working
tree is marked with .dirty. Override the version or revision with
-ldflags "-X main.Version=... -X main.Commit=...".
`)
	case "schema":
		fmt.Print(`Usage: rayweave schema [<topic> [<subtopic>] [input|output]]

Prints the JSON Schema (draft 2020-12) for the pipeline YAML sections a
subcommand reads (input, the default) or writes (output).

The schemas are partial: the sections listed for the command are strict
inside, while other top-level sections are allowed. Semantic rules
(reference integrity, units, mutually exclusive settings) are enforced by
the parser and the subcommand, not by the schema. Schema version 1 describes
the pipeline document format at metadata.tool.schema_version: 1.

With no arguments, lists the available topics and kinds.

  rayweave schema                         list the topics
  rayweave schema chief                   input schema of chief
  rayweave schema chief output            output schema of chief
  rayweave schema seed sweep input        input schema of seed sweep
  rayweave schema stop insert output      output schema of stop insert
  rayweave schema graph spot              input schema of graph spot
  rayweave schema focus mtf               input schema of focus (shared by mtf|psf|spot)

Subtopics follow the CLI spelling: trace single, optimize snap, escape
extract, pso extract, cam prune, focus mtf|psf|spot (shared), seed
run|sweep|select|merge, glass rank|sweep|select|assign|merge, stop
insert|remove, and the graph kinds (spot, transverse, longitudinal, mtf,
psf, opd, opd-map, element-powers, sheet; graph's schema is shared by every
kind).

A command that does not produce a pipeline document (plot and graph write
SVG/PNG, export writes a foreign lens format, list and query write views)
has no output schema; import has no input schema and tmm is not a pipeline
document. Asking for an absent schema is an error naming the reason.

The same schemas are available over MCP as resources under
rayweave://schema/<path>, e.g. rayweave://schema/chief/input and
rayweave://schema/seed/sweep/input (see docs/schema.md and docs/mcp.md).
`)
	case "clean":
		fmt.Print(`Usage: rayweave clean [--verbose] < pipeline.yaml
Strips calculation results from a pipeline document, keeping only
configuration settings. The metadata.tool section is overwritten with
this tool's own identity.

Removed fields: chief_rays, results, configs[].chief_rays,
configs[].results, paraxial_result, analysis_results, opt_results,
global_result, global_minimum, vignetting_result, asphere_candidate_result,
focus_comparison, stop_insert_result, stop_remove_result, seed_result,
seed_sweep_result, seed_candidates, seed_selection_result,
glass_sweep_result, glass_rank_result, glass_assign_result,
glass_selection_result, optimization.glass.candidates,
optimization.field_resolution.

The "stop" section is preserved (it may be hand-entered as input).

Options:
  --verbose   print removed fields as JSONL to stderr

Examples:
  rayweave chief < lens.yaml | rayweave clean > clean.yaml
  rayweave optimize < lens.yaml | rayweave clean --verbose > clean.yaml
`)
	default:
		fmt.Print(`Usage: rayweave <subcommand> [< input.yaml]

RayWeave — geometric ray tracing and optical design toolkit.
`)
		fmt.Printf("Version: %s\n", versionText())
		fmt.Print(`
Subcommands:
  chief      Determine chief rays (spot centroid) for each field
  trace      Trace ray(s) through the system
  paraxial   Paraxial (first-order) ray trace
  analysis   Numeric analyses (distortion, color, spot, psf, wavefront, ...)
  zoom       Per-config summary of a multi-config system (first order, spot,
             vignetting)
  tmm        Thin-film coating analysis (transfer-matrix method)
  vignette   Iteratively settle vignetting and fit the clear diameters
  plot       Generate SVG cross-section drawing
  graph      Draw spot / ray-fan / longitudinal / MTF graphs (SVG or PNG)
  optimize   DLS optimization of lens surfaces
  escape     Escape-function global optimization (multiple local minima)
  pso        PSO global optimization (particle swarm, no escape bumps)
  seed       Sobol-sampled initial solutions clustered by element power
  glass      Rank and apply catalog/model glasses for model-glass nd/vd slots
  scale      Scale a system so its EFL equals --efl TARGET
  stop       Convert an entrance-pupil plane to a real plane stop, or remove one
  cam        First-order cam solve of a zoom (airspaces, fixed image plane)
  cam prune  Reduce the cam surface set (choose which airspaces must move)
  asphere    Rank surfaces for asphere introduction, estimate initial coefficients
  focus      Image-plane comparison of MTF/PSF across focus conventions
  import     Import system from ZEMAX ZMX / CODE V SEQ / OSLO LEN / Optiland JSON / RayOptics ROA
  export     Export system to ZEMAX ZMX / CODE V SEQ / OSLO LEN / Optiland JSON / RayOptics ROA
  query      YAML/JSONL selector with in-memory edits
  clean      Strip calculation results, keeping only configuration
  list       Read-only listing of system data (surfaces, glass, rays)
  schema     Print the JSON Schema of a subcommand's YAML input or output
  version    Print the build version and embedded commit hash

Use "rayweave help <subcommand>" or "rayweave <subcommand> --help"
  for detailed options and YAML structure.

Companion binaries (same module):
  rwrun         Start a long run detached and stop it with SIGTERM twice
  rayweave-mcp  Serve these subcommands to AI agents over MCP (stdio)

Manual: docs/rwrun.md, docs/mcp.md.
`)
	}
}

// printGraphHelp prints the overview or one graph kind's manual. The kind is
// the word after `graph` ("" prints the overview).
func printGraphHelp(kind string) {
	switch kind {
	case "spot":
		fmt.Print(`Usage: rayweave graph spot [options] < result.yaml

Draws one spot-diagram panel per field, stacked vertically from the largest
image height on top to the field centre at the bottom, with every wavelength
overlaid in its own colour. Overlapping points are painted short-to-long with
the reference wavelength last (front). The data is the canonical spot analysis_results entry
from "rayweave analysis spot"; if it is missing, graph computes the per-field,
per-wavelength grids itself and keeps the analysis result in the output document.

All wavelengths share one centroid origin:
  - the weight-mean of the per-wavelength centroids when weights are specified
  - else the reference wavelength's centroid
  - else the d-line centroid (587.56 nm or label d/d-line)
  - else the first wavelength
The centroid is shown with solid vertical/horizontal crosshairs; the Gaussian
ideal image point (EFL × tan(solved angle), or magnification × object height)
with light-grey dotted crosshairs; the chief ray through the current
aperture-stop centre (stop_chief_image) with thin solid light-grey crosshairs.
All field panels share one x/y range and scale bar. The background is concentric circles, and
each panel has numeric ticks plus a labelled µm scale bar. The Airy disk is
drawn when a reference wavelength and f-number are available.

` + graphCommonHelp)
	case "transverse":
		fmt.Print(`Usage: rayweave graph transverse [options] < result.yaml

Draws meridional EY and sagittal EX against the normalized pupil for every
chief field, in micrometres. Both orientations share one colour; when
ray_fan.wavelengths[] carries multiple wavelengths, each wavelength is drawn
in its own colour. The pupil coordinate is normalized by the largest traced fan
height, so a vignetted fan still spans -1..1.

If the ray fan is missing, graph runs chief --ray-fan first and keeps the
result in the output document.

` + graphCommonHelp)
	case "longitudinal":
		fmt.Print(`Usage: rayweave graph longitudinal [options] < result.yaml

Draws the classic three-panel longitudinal sheet:
  spherical aberration  y = normalized pupil height (0..1), x = focus (mm)
  astigmatic field      y = image height (or field angle), x = focus (mm)
  distortion            y = image height (or field angle), x = % distortion

The focus of each fan is the median direction-based longitudinal aberration
(where the rays cross the chief ray), not the raw axis-crossing LONG; this is
what makes the field curves meaningful off axis. Tangential is solid and
sagittal dashed. Distortion uses the paraxial stop-centre chief-ray height at
the current image plane (y = C·tanθ, computed from the config surfaces; falls
back to paraxial_result EFL, else the largest field). With ray_fan.wavelengths[]
every wavelength gets its own colour, with tangential solid and sagittal
dashed.

Field sampling: one field (the centre) draws no field curve or distortion.
Fewer than 11 fields are resampled on both axes to 11 equally spaced angles
from 0 to the maximum, including the centre and maximum (in memory); 11 or
more are used as drawn; with the image-height axis the sampled angles' chief
image heights become the vertical coordinates. To sample more fields, run
analysis ray-fan --field-samples N first.
angles (N >= 11) even when the document already has 11 or more. --y-axis
image-height forces the image height axis but does not disable sampling.

Data: missing chief/ray-fan data is computed first.

` + graphCommonHelp)
	case "sheet":
		fmt.Print(`Usage: rayweave graph sheet [options] < input.yaml

Draws one A4-landscape-aspect page with three sections:
  spot diagrams (all wavelengths), transverse ray fans, and the longitudinal
  aberration sheet (spherical, astigmatic field curves, distortion).

The page uses three field angles or one: a single field is kept unchanged;
otherwise the minimum, maximum and a middle angle (existing at the midpoint or
just outside it, else computed) are drawn. Missing spot data is computed
with analysis spot; missing ray-fan data is computed with chief --ray-fan. Longitudinal
panels sample 11 angles (0..max) when fewer than 11 fields are available, on
both axes. The page defaults to 1400 x 990 (A4 landscape aspect);
--width scales it and the height follows 1/sqrt(2). --fields, --y-axis and

` + graphCommonHelp)
	case "mtf":
		fmt.Print(`Usage: rayweave graph mtf [options] < result.yaml

Draws modulation-transfer-function curves: sagittal solid, tangential dashed,
one panel per loaded (field, wavelength) result. The pipeline document stores
only MTF thresholds, so full curves are read from the per-result files written
by "analysis psf --yaml FILE" and named by the canonical psf result's
output_file entries. When no readable file is available, errors unless
--compute is given.

By default the horizontal axis is spatial frequency (cycles/mm), one panel per
loaded result. --mtf-x-axis field-angle instead plots MTF against image height
(or field angle when no image height is available); --frequencies selects the
spatial frequencies for those curves (comma-separated; default 10,30 c/mm).
--mtf-field-axis image-height|field-angle forces the field coordinate.

  rayweave analysis psf --yaml psf.yaml < lens.yaml | rayweave graph mtf -o mtf.svg

` + graphCommonHelp)
	case "psf":
		fmt.Print(`Usage: rayweave graph psf [options] < result.yaml

Draws the point-spread functions as a vertical stack of square pseudo-colour
maps, one panel per PSF result, ordered like spot diagrams from the largest
image height at the top down to the field centre at the bottom (absolute field
angle when no chief image height is available). Each panel is intensity
normalised to its own peak and uses a fixed black/violet-to-yellow colour map
with a colour bar in the header; coordinates are relative to the grid centre
in micrometres and all panels share one spatial axis range.

Full grids are read from files named by the canonical psf result's
output_file entries. When none is readable, errors unless --compute is given.

--psf-profile draws 1D peak-row profiles instead of the 2D maps: for every
result the horizontal grid row through its intensity peak is plotted as
intensity against x relative to the grid centre (µm), all results overlaid
with one legend entry each (field, wavelength/spectral curve, polarization).

  rayweave analysis psf --yaml psf.yaml < lens.yaml | rayweave graph psf -o psf.png
  rayweave analysis psf --yaml psf.yaml < lens.yaml | rayweave graph psf --psf-profile -o psf-profiles.png

` + graphCommonHelp)
	case "opd":
		fmt.Print(`Usage: rayweave graph opd [options] < result.yaml

Draws residual OPD line graphs in the transverse-aberration style: for each
field, one panel for the meridional (vertical Y slice) and one for the sagittal
(horizontal X slice) OPD through the pupil centre, against the normalized
pupil coordinate (-1..1). OPD is shown in waves of the field's wavelength
(residual referenced to the best-fit sphere). Fields are ordered largest field
angle first, two columns (meridional left, sagittal right).

Full maps are read from files named by the canonical wavefront result's
output_file entries. When none is readable, errors unless --compute is given.

  rayweave analysis wavefront --yaml wf.yaml < lens.yaml | rayweave graph opd -o opd.png

` + graphCommonHelp)
	case "opd-map":
		fmt.Print(`Usage: rayweave graph opd-map [options] < result.yaml

Draws the residual OPD maps as a vertical stack of square pseudo-colour panels
(like graph psf), one panel per wavefront result, ordered from the largest
image height (or field angle) at the top to the field centre at the bottom.
The diverging blue-white-red ramp is centred on zero OPD, normalized per panel
to its peak |OPD| (colour bar: OPD / panel max, -1..+1); coordinates are pupil
coordinates in mm relative to the map centre. Each panel note gives the
wavelength, polarization, Strehl, RMS, PV and peak |OPD| in waves.

Full maps are read from files named by the canonical wavefront result's
output_file entries; when none is readable, errors unless --compute is given.

  rayweave analysis wavefront --yaml wf.yaml < lens.yaml | rayweave graph opd-map -o opd.png

` + graphCommonHelp)
	case "element-powers":
		fmt.Print(`Usage: rayweave graph element-powers [--powers-limit N] [options] < result.yaml

Draws element-powers fingerprints from data already in the input document
(no automatic computation; missing data is an error). Sources in order:
  - global_result.minima[].features[].element_powers (escape / PSO minima),
    ranked by merit;
  - seed_result.candidates[].element_powers (rayweave seed), ranked by score;
  - seed_candidates[].powers (seed sweep campaign), ranked by score.

One line is drawn per candidate over element index 1..N; the vertical
coordinate is log10(merit) + 6 × element power (1/mm), with a faint horizontal
rule at each candidate's log10(merit) baseline (higher is better).
--powers-limit N keeps the best N series (default 20; 0 = all).

  rayweave escape < lens.yaml | rayweave graph element-powers -o powers.png
  rayweave pso < lens.yaml | rayweave graph element-powers -o powers.png
  rayweave seed < lens.yaml | rayweave graph element-powers -o seed-powers.png

` + graphCommonHelp)
	default:
		fmt.Print(`Usage: rayweave graph <kind> [options] < input.yaml

Draws a graph sheet as SVG (default) or PNG. The kind is required:

  spot          spot diagrams from chief_rays[].grid_points
  transverse    transverse ray aberration (meridional EY, sagittal EX)
  longitudinal  spherical aberration, astigmatic field curves and distortion
  mtf           MTF curves from psf files (computed when absent)
  psf           vertically stacked pseudo-colour PSF maps
  opd           residual OPD line graphs (meridional / sagittal like transverse)
  opd-map       vertically stacked pseudo-colour OPD maps (like psf)
  element-powers  element-power fingerprints from escape/pso/seed results
  sheet         spot + transverse + longitudinal on one A4-landscape page

  rayweave chief --ray-fan < lens.yaml | rayweave graph transverse -o fan.svg
  rayweave chief < lens.yaml | rayweave graph spot -o spot.png
  rayweave chief --ray-fan < lens.yaml | rayweave graph longitudinal -o long.svg
  rayweave analysis psf --yaml psf.yaml < lens.yaml | rayweave graph mtf -o mtf.svg

` + graphCommonHelp)
	}
}

const graphCommonHelp = `Options:
  -o, --output file.svg|.png   output file; stdout then carries the pipeline YAML
  --config ID                  select a config by id
  --fields "0,1"               field indexes to draw (default: all fields)
  --result NAME                analysis_results id to draw (default: latest
                               matching kind and config)
  --compute                    compute missing legacy chief/spot/PSF/wavefront
                               data when the graph needs it (default: error)
  --artifacts DIR              directory for PSF/wavefront map artefacts written
                               by --compute (default .rayweave/artifacts)
  --y-axis MODE                longitudinal vertical axis: auto (default),
                               image-height or field-angle
  --psf-profile                 graph psf: 1D peak-row profiles instead of maps
  --powers-limit N             element-powers series limit (default 20; 0 = all)
  --mtf-x-axis MODE            graph mtf horizontal axis: frequency (default)
                               or field-angle
  --mtf-field-axis MODE        field-angle x axis: field-angle (default) | image-height
  --frequencies LIST           cycles/mm for field-angle mode (default 10,30)
  --mtf-max-freq F             maximum frequency on the MTF frequency axis
                               (default 100 cycles/mm)
  --width 1100                 canvas width in pixels
  --scale 1                    PNG pixel scale (2 = retina; SVG ignores it)
  --embed-document             embed the input document in a file SVG
                               (stdout SVG always embeds it)
  --window                     open a native window showing the drawing
                               (stdout sends EOF first)

Output: without -o, stdout is an SVG with the input document in its <metadata>
block, so it can be fed back into the pipeline like a plot SVG. With -o, the
file receives the drawing and stdout receives the pipeline YAML.

Missing result data is an error unless --compute is given. With --compute the
graph runs the canonical analysis for the missing step and keeps the computed
results in the output document; the computed document is what stdout carries
with -o and what the stdout SVG embeds. graph element-powers never computes
data: the input must already carry element_powers (escape/pso global_result,
seed_result or seed_candidates), and a document without it is an error. Graphs
are single-config: use --config.
`

// printSpotHelp prints the spot data-command manual.
func printSpotHelp() {
	fmt.Print(`Usage: rayweave analysis spot [options] < lens.yaml

Computes a pupil-grid spot diagram at every requested wavelength and appends
a canonical spot entry to analysis_results. This is the data stage for
"rayweave graph spot"; graph also computes the section itself when it is
missing, so the explicit command is useful when the points must be stored,
queried or reused.

Options:
  --config ID                 select a config by id
  --fields "0,1"              field indexes to sample (default: all fields)
  --wavelengths "0.00058756,0.00048613"
                              comma-separated wavelengths in mm (default:
                              config wavelengths, else the reference)
  --wavelength-set NAME       design (config wavelengths with weights) |
                              spectral (document spectrum) | custom
  --num-rays N                pupil-grid rays per field (default:
                              chief.num_rays, else 512)
  --glass-dir DIR             AGF glass catalog directory

The result stores, per field and wavelength, the image-plane points (mm), the
spot statistics and the wavelength weight. graph spot uses those points to
draw every wavelength, chooses the centroid by the weights (else the reference
wavelength, else d-line), and marks the Gaussian ideal image point.

Examples:
  rayweave analysis spot < lens.yaml > spot-result.yaml
  rayweave analysis spot --wavelength-set design < lens.yaml | rayweave graph spot -o spot.svg
`)
}
