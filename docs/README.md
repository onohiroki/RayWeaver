# RayWeaver documentation

RayWeaver is a CLI ray tracing engine for optical systems, written in Go. It
reads YAML from stdin, writes YAML to stdout, and pipes between subcommands:

```
system → ray bundle → quantities
```

## Subcommand manuals

| Manual | Subcommand | Purpose |
|---|---|---|
| [format.md](format.md) | _document format_ | top-level `metadata` block and pipeline document shape |
| [schema.md](schema.md) | `rayweave schema` | JSON Schema (input/output) for each subcommand's pipeline YAML sections, on the CLI and over MCP |
| [glass-catalog.md](glass-catalog.md) | _material reference_ | glass (material) forms on surfaces, AGF + inline catalogue loading, precedence, manufacturer priority |
| [import.md](import.md) | `rayweave import` | convert ZEMAX / OSLO / CODE V / Optiland JSON / RayOptics `.roa` files to RayWeaver YAML |
| [export.md](export.md) | `rayweave export` | write RayWeaver YAML back out as ZEMAX / CODE V / OSLO / Optiland JSON / RayOptics `.roa` files |
| [list.md](list.md) | `rayweave list` | read-only listing of system data (surfaces, glass catalog/candidates/results, asphere coefficients, thickness differences, paraxial properties, ray trace results) |
| [trace.md](trace.md) | `rayweave trace` | trace individual rays and report per-surface data; `trace single` for a single ray from CLI flags |
| [chief.md](chief.md) | `rayweave chief` | chief rays, pupil grids, spot statistics, ray fans, clear aperture |
| [paraxial.md](paraxial.md) | `rayweave paraxial` | first-order (paraxial) analysis: EFL, pupils, cardinal points |
| [zoom.md](zoom.md) | `rayweave zoom` | per-config summary of a multi-config (zoom) system: first order, spot RMS, vignetting |
| [cam.md](cam.md) | `rayweave cam`, `rayweave cam prune` | first-order cam solve: the group airspaces per zoom position so every position hits its EFL with the focus on one fixed image plane; `--infer` reads the declaration from the optimization section, `cam prune --infer-airspaces` makes every airspace a candidate, and the prune reduces the set by re-solving subsets and repairs the matching variables |
| [tmm.md](tmm.md) | `rayweave tmm` | thin-film coating analysis (transfer-matrix method) |
| [vignette.md](vignette.md) | `rayweave vignette` | settle per-field vignetting and fit the clear diameter of surfaces without a fixed one, with the prescribed (or prepared virtual) pupil |
| [plot.md](plot.md) | `rayweave plot` | SVG / PNG cross-section diagrams |
| [graph.md](graph.md) | `rayweave graph spot\|transverse\|longitudinal\|mtf\|psf\|opd\|opd-map\|element-powers\|sheet` | spot, ray-fan, longitudinal, MTF, PSF, OPD, element-powers and A4 sheet graphs on the gogpu/gg pipeline |
| [spot.md](spot.md) | `rayweave spot` | per-field, per-wavelength spot grids (`analysis_results` kind `spot`) for graph spot |
| [scale.md](scale.md) | `rayweave scale` | scale a system so its EFL matches a target |
| [stop.md](stop.md) | `rayweave stop insert\|remove` | convert between the stated entrance-pupil plane and a real plane stop |
| [optimize.md](optimize.md) | `rayweave optimize` | DLS (damped least squares) local optimization |
| [webgpu.md](webgpu.md) | _compute reference_ | WebGPU merit tracing: `optimization.device`, `--device`, exploration-only float32 policy, supported surfaces |
| [merit-and-constraints.md](merit-and-constraints.md) | _optimization reference_ | consolidated catalog of configurable merit terms and constraints (setting, effect, computation) |
| [contrast.md](contrast.md) | _optimization reference_ | contrast optimization: geometric MTF, cumulant MTF surrogate, wavefront-shift and diffraction (Huygens) MTF merit kinds |
| [escape.md](escape.md) | `rayweave escape` | escape-function global optimization |
| [pso.md](pso.md) | `rayweave pso` | particle-swarm global optimization (same cycle and output as `escape`, no bumps) |
| [seed.md](seed.md) | `rayweave seed run\|sweep\|merge\|select` | Sampled initial solutions of the wide config, gated and clustered into solution families by element power; chunked campaigns with resume, a streamed usable-seed record set, and the global selection |
| [glass.md](glass.md) | `rayweave glass rank\|sweep\|select\|assign\|merge` | Replacing model glasses with real catalog glasses: candidate ranking, combination sweeps, EFL repair, selection/assignment, and the glass results |
| [asphere.md](asphere.md) | `rayweave asphere` | rank candidate surfaces for asphere introduction and estimate initial coefficients |
| [psf.md](psf.md) | `rayweave psf` | point-spread function on the flat image plane via direct vector Huygens integration |
| [focus.md](focus.md) | `rayweave focus` | image-plane comparison of MTF/PSF across focus conventions |
| [wavefront.md](wavefront.md) | `rayweave wavefront` | wavefront analysis: paraboloid, best-focus sphere, Fringe-Zernike, best image plane |
| [query.md](query.md) | `rayweave query` | read-only YAML/JSONL selector for pipelines |
| [clean.md](clean.md) | `rayweave clean` | strip calculation results from a pipeline document, back to a loadable input |
| [macro.md](macro.md) | `rayweave macro` | embedded Ruby macro language: document/property DSL, command wrappers, default libraries, host runtime and errors |
| [rwrun.md](rwrun.md) | _companion binary_ `cmd/rwrun` | start a long run detached, so an AI agent's shell teardown cannot kill it |
| [mcp.md](mcp.md) | _companion binary_ `cmd/rayweave-mcp` | serve the subcommands to AI agents over the Model Context Protocol (stdio) |
| [importsweep.md](importsweep.md) | _companion binary_ `cmd/importsweep` | sweep a lens directory through import → chief → trace → paraxial and write CSV reports |

## Calculation methods

The numerical methods behind the analyses and optimizations are described
separately from the command usage in [`methods/`](methods/README.md). These
documents explain *how* each quantity is computed, not *how to invoke* it.

- [methods/README.md](methods/README.md) — index and glossary
- [methods/ray-tracing.md](methods/ray-tracing.md) — sequential surface-by-surface tracing, Snell's law, aspheres, Fresnel, folds, TIR
- [methods/pupil-grids.md](methods/pupil-grids.md) — entrance-pupil grid generation and grid-ray tracing: Launch/Trace, wavefront-plane launch, OPL normalisation, determinism
- [methods/chief-rays-and-spot.md](methods/chief-rays-and-spot.md) — pupil grids, centroid chief ray, spot statistics, ray fans, clear aperture
- [methods/paraxial.md](methods/paraxial.md) — first-order ray trace, cardinal points, entrance/exit pupils, f/#
- [methods/cam.md](methods/cam.md) — first-order cam solve: per-position residuals, regularised Gauss-Newton with a trust region and a thickness-floor active set, and the prune's candidate enumeration and scoring
- [methods/varifocal-seed.md](methods/varifocal-seed.md) — two-position zoom seeding from one prescription: airspace-only focal change, cam-derived long position, reachability and handover constraints
- [methods/merit-functions.md](methods/merit-functions.md) — merit terms (spot RMS, distortion, colour, Seidel, OPD RMS) and weighting
- [methods/dls-optimization.md](methods/dls-optimization.md) — damped least squares, Jacobian, augmented-Lagrangian constraints, damping control
- [methods/region-active.md](methods/region-active.md) — Okudaira Region Active Method: dynamic active-set with hysteresis for inequality constraints
- [methods/escape-function.md](methods/escape-function.md) — escape-function global optimization
- [methods/pso.md](methods/pso.md) — particle-swarm exploration phase of the `pso` global cycle
- [methods/feasibility-continuation.md](methods/feasibility-continuation.md) — total, differentiable merit: signed-distance residuals, paraxial initialization, nested ray solve, paraxial-to-real continuation
- [methods/glass-dispersion.md](methods/glass-dispersion.md) — Sellmeier / Schott / Cauchy / nd-vd models, glass hull
- [methods/thin-film-tmm.md](methods/thin-film-tmm.md) — transfer-matrix method for coatings
- [methods/asphere-candidates.md](methods/asphere-candidates.md) — asphere candidate ranking, initial sag estimation, measured sensitivity, DLS validation
- [methods/psf.md](methods/psf.md) — point-spread function: polarized ray tracing, Delaunay-weighted wavefront sampling, vector Huygens integration
- [methods/polychromatic.md](methods/polychromatic.md) — wavelength sets and weights, white spot, white best focus, axial colour, secondary spectrum
- [methods/efl-scaling.md](methods/efl-scaling.md) — uniform EFL scaling

## Design notes

These record the design decisions and the measurements behind a revision. Where
one disagrees with the manuals above or with the code, the manuals and the code
win; they are history, not the behaviour reference.

- [seed-gpu-parity.md](seed-gpu-parity.md) — what the `seed` revision changed and what it was measured on: the saved-seed yield, the rim gate the measurements forced, and the device screen's predicate against the CPU's
- [aperture-redesign.md](aperture-redesign.md) — the entrance-pupil and clear-aperture models that shipped (`chief.pupil` position + `chief.aperture` brightness; a diameter-less surface is fitted into `computed_diameter`), and the survival work still open
- [macro-design.md](macro-design.md) — execution model for the Ruby macro language: why RayWeaver commands run as child processes and the host/runtime split
- [macro-coverage.md](macro-coverage.md) — RayWeaver feature → manual → macro specification matrix, sample layout and implementation progress
- [macro-review-notes.md](macro-review-notes.md) — resolved macro contracts and the background review notes

## Conventions

- All lengths, radii, thicknesses and coordinates are in millimetres; wavelengths
  are in mm for surfaces and ray data, and in nanometres for coating layer
  thicknesses (converted internally).
- The Z axis is the optical axis, positive to the right. Surface 0 is the
  implicit object plane (no intersection or refraction).
- Surfaces use `curvature` as the primary field; `radius` in YAML is converted
  to curvature at parse time.
- Folded (mirror) systems use **positive thicknesses only**. A mirror is folded
  via `decenter: [{tilt: [0, 180, 0], scope: both}]` plus a top-level
  `reflect: true` (tilt in degrees). Negative thicknesses are parse-time errors.
- Each pupil position source has exactly one phrase: **the stop's paraxial
  image** (`aperture_stop`), **the stated plane** (`entrance_pupil_position`)
  or **the derived entrance pupil** (no `chief.pupil`). "Declared pupil" only
  says that `chief.pupil` is present; see
  [chief.md](chief.md#entrance-pupil-position-and-brightness).
- All output documents preserve the input document and add a section; pipelines
  such as `chief → trace → plot` and `chief → paraxial` therefore work.
- Every document carries a top-level `metadata:` block identifying it as
  RayWeaver-managed (`tool.name`, `tool.url`, `tool.schema_version`) and, on output,
  recording its generator command, build version and generation timestamp. See
  [format.md](format.md).

## Platform notes

- [windows.md](windows.md) — building and running RayWeaver on Windows:
  installing Go and PowerShell 7.2+, differences from Windows PowerShell 5.1,
  and how to run the Ruby macro demos.

Linux and macOS need no special handling; the build and every documented
pipeline work as written.
