# RayWeaver calculation methods

These documents explain the **numerical methods** behind RayWeaver's analyses
and optimizations — what is computed and how. For command-line usage, flag
reference, and YAML structure, see the [subcommand manuals](../README.md)
instead.

| Document | Method |
|---|---|
| [ray-tracing.md](ray-tracing.md) | sequential ray tracing: surface intersection, Snell's law, Fresnel coefficients, aspheres, folds, ghost rays |
| [pupil-grids.md](pupil-grids.md) | entrance-pupil grid generation and grid-ray tracing: Launch/Trace, wavefront-plane launch, OPL normalization, vignetting clip |
| [chief-rays-and-spot.md](chief-rays-and-spot.md) | pupil grids, centroid chief ray, spot statistics, ray fans, clear aperture |
| [paraxial.md](paraxial.md) | first-order ray trace, cardinal points, entrance/exit pupils, f/# |
| [cam.md](cam.md) | first-order cam solve: per-position EFL/defocus/image-plane residuals, regularised Gauss-Newton, trust region, thickness-floor active set |
| [merit-functions.md](merit-functions.md) | merit terms (spot RMS, distortion, colour, Seidel, OPD RMS), weights |
| [../merit-and-constraints.md](../merit-and-constraints.md) | consolidated catalog of every merit term and constraint (setting, effect, computation) |
| [contrast-mtf.md](contrast-mtf.md) | contrast/MTF merit kinds: geometric MTF, second-cumulant (cMTF) surrogate, wavefront shift, wavefront pair phase, diffraction MTF |
| [dls-optimization.md](dls-optimization.md) | damped least squares: normalised variables, finite-difference Jacobian, augmented-Lagrangian constraints, damping control |
| [optimization-diagnostics.md](optimization-diagnostics.md) | per-cycle run-stream diagnostics for tuning `optimize` / `escape` / `pso` (`--diagnostics`): ray survival, terms, constraints, solver state, validation reasons |
| [region-active.md](region-active.md) | Okudaira Region Active Method: Lagrange-multiplier-based dynamic active-set with hysteresis for inequality constraints |
| [escape-function.md](escape-function.md) | escape-function global optimization |
| [pso.md](pso.md) | particle-swarm exploration phase of the `pso` global cycle: swarm in normalised variable space, constraint penalty |
| [feasibility-continuation.md](feasibility-continuation.md) | total, differentiable merit: signed-distance residuals, paraxial initialization, nested ray solve, paraxial-to-real continuation |
| [glass-dispersion.md](glass-dispersion.md) | Sellmeier / Schott / Cauchy / nd-vd dispersion models, glass hull |
| [thin-film-tmm.md](thin-film-tmm.md) | transfer-matrix method for thin-film coatings |
| [asphere-candidates.md](asphere-candidates.md) | asphere candidate ranking, initial sag estimation, measured sensitivity, DLS validation |
| [psf.md](psf.md) | point-spread function: polarized ray tracing, Delaunay-weighted wavefront sampling, vector Huygens integration |
| [polychromatic.md](polychromatic.md) | wavelength sets and weights, white spot, white best focus, axial colour, secondary spectrum |
| [efl-scaling.md](efl-scaling.md) | uniform EFL scaling and why it preserves f/# |
| [varifocal-seed.md](varifocal-seed.md) | two-position zoom seeding: one prescription, airspace-only focal change, cam-derived long position, reachability and handover constraints |

## Units and conventions used throughout

- **Lengths** (thickness, radius, diameter, coordinates) in millimetres.
- **Wavelengths** in millimetres (coating layer thicknesses in nanometres,
  converted internally).
- **Z** is the optical axis, positive to the right. Surface 0 is the implicit
  object plane.
- Surfaces are described by **curvature** `c = 1/R`; a positive radius places
  the centre of curvature to the right of the vertex.
- Refractive indices are real (absorption is not modelled).
