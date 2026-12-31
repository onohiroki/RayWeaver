# Chief rays, pupil grids and spot statistics

This document describes how `rayweave chief` samples a beam, finds the chief
ray, and computes the statistics that feed spot diagrams, ray fans, clear
apertures and — via the optimizer — the merit function.

## 1. Aperture and entrance pupil

There is no implicit aperture stop. The pupil is resolved once from
`chief.pupil` and `chief.aperture`:

- **`aperture_stop`** — the reported entrance pupil is the stop's paraxial
  image: its centre sits on the paraxial entrance-pupil plane
  (`paraxial.EntrancePupil`) and `chief.aperture` re-solves the stop's clear
  diameter so the delivered EPD is the stated one. The **sampling grid** is
  defined by the stop's own clear aperture (`pupil.StopGridSpec`): every grid
  point is a target on the stop surface and its launch state is solved back
  through the front group so the ray crosses the stop at that point, including
  the aperture rim. A grid ray therefore passes the stop fully unless another
  surface clips it; pupil aberration cannot push it outside the stop. Sample
  pupil coordinates stay on the entrance-pupil scale (`ApertureRadius`), so
  downstream pupil conventions are unchanged. With `stop_reference: true` the
  stop diameter is cleared and the grid stays on the entrance-pupil plane.
- **`entrance_pupil_position`** — the pupil is the stated plane
  (`axial_position`) and the stated diameter; the grid is sampled on that
  plane exactly as before.
- **no `chief.pupil`** — the document is prepared once (below) into the same
  entrance-pupil-plane grid.

Because the resolver produces the pupil before the grid is launched, the grid
aim, `chief`, `paraxial` and the optimiser all report the same EPD and
location; reporting the stop plane or re-deriving per consumer was the old bug.
The stop-plane grid changes only where the ray bundle is sampled for an
`aperture_stop`, never the reported entrance-pupil position or diameter.

A document with no declared pupil is **prepared once**, not run in
a dynamic mode. The estimator locates the aperture plane (the first fixed
aperture limiter, or the chief-ray crossing / low-angle probe), and the plane is
imaged through the front group (`paraxial.EntrancePupil` or
`EntrancePupilAtPlane`) to an object-space `(axial_position, diameter)`. Every
field then uses that **derived entrance pupil**: a single plane, a single
radius, and the same runtime representation as a declared one. The document is
not rewritten; declare `chief.pupil` when the input itself should carry the
prescription. The exit pupil is the image-side outgoing-segment crossing
(omitted when ill-conditioned).

### Low-angle probe

For a stop-free document the preparation estimator runs a **low-angle
probe**: a ≈1° pupil grid (2×-radius aperture, so the centroid stays unbiased
even when the seed aperture Z is far from the physical one) whose centroid
chief ray is traced and its crossing with the **optical axis** taken as a
stable, field-set-independent estimate of the aperture Z. The probe is used
only inside the estimator, never as a runtime pupil mode:

- **Single field** — the probe supplies the aperture Z, since there is no
  second field to cross against.
- **Multiple fields** — the per-field crossing updates are the primary
  estimate; the probe backs a field whose crossing is ill-conditioned.

The estimator then images the resulting plane through the front group and uses
the derived entrance pupil for the run. The probe is not computed for
finite-conjugate-only field sets or when `pass_through` is set.

### Entrance-pupil specification

`chief.pupil` states the position (`aperture_stop` or
`entrance_pupil_position` + `axial_position`), and `chief.aperture` states the
brightness (`entrance_pupil_diameter`, `f_number` or `numerical_aperture`;
exactly one). With `entrance_pupil_position`, the chief ray of **every** field
is forced through the plane centre `(0, 0, axial_position)`, the grid radius is
`diameter / 2`, and no stop-based sizing is used. This is the primary
beam-specification form for initial exploration and escape optimisation
(`samples/escape-6elements-input.yaml`); the optimizer can vary the position
and diameter as `entrance_pupil` variables. A stop-free document is prepared
into the same representation by the estimator above, so downstream code sees
one pupil form.

The `chief` CLI exposes shorthands: `--epz Z` (switches to
`entrance_pupil_position`), `--epd D` (sets `chief.aperture`) and `--fnum N`
(sets `chief.aperture.f_number` = `|EFL| / N`). `--epd` and `--fnum` replace the
unit the document states; they do not change the position mode. The
`paraxial` command reads the same resolved pupil, so
`entrance_pupil_location`, `entrance_pupil_diameter` and the F-number all
reflect it; `chief` and `paraxial` cannot disagree.

## 2. Field definitions

A field is one of:

- **angle** — infinite conjugate: the ray bundle enters the pupil with
  direction `(sin θ · dx, sin θ · dy, cos θ)`.
- **image_height** — the field angle is solved (bisection on a full grid trace)
  so that the projected image height `dx·cx + dy·cy` on the reference surface
  equals the target.
- **height + object_z** — finite conjugate: the object point is
  `(h·dx, h·dy, z₀)` and the pupil plane is taken halfway between the object
  and the first surface.

## 3. Pupil grids

The pupil is sampled with `num_rays` points in one of three patterns
(`raymath.PupilGrid`, wrapped by the shared `internal/pupil` package):

| Grid | Layout |
|---|---|
| `polar` (default) | √n radial rings × √n azimuthal angles, `rᵢ = (i+0.5)/n · R` |
| `square` | √n × √n cells, kept if `x² + y² ≤ 1` |
| `hex` | hexagonally packed rows inside the aperture |

`pupil.Launch` builds the per-ray launch states (including the field's
vignetting clip) and `pupil.Trace` runs the rays; both are shared by `chief`,
the optimizer (`dls`), `analysis wavefront` and `asphere`. (`GenerateGridPoints` still
generates the pupil for the ray-fan and marginal-ray scans, which are
one-dimensional and trace their own rays.)

For angle fields the grid is centred on the **pupil centre**, the point on the
start plane `z = z_start` whose ray (parallel to the field direction) crosses
the stop. It is computed vectorially (`raymath.WavefrontGridCenter`) from the
entrance-pupil centre `C = (0,0,z_stop)` as
`(px, py) = C − (C.z − z_start)·rayDir.XY / rayDir.Z` — the classic
`−(z_stop − z_start)·tan θ·(dx, dy)` offset expressed with direction-vector
ratios, so it stays finite up to 90° incidence (at grazing angles the grid
falls back to the wavefront plane through the pupil centre). Rays are launched
from the **wavefront plane** perpendicular to the ray direction through the grid
centre (`pupil.OPLLaunch`; the projection itself is
`raymath.ProjectOntoWavefront`), so their OPL is referenced to a common
wavefront and carries no launch-geometry tilt. For finite conjugate fields the
grid is centred on the object-projected pupil and the rays launch from the
object point (`pupil.HeightOrigin`).

For a physical stop (`aperture_stop` with a fixed clear diameter) `LaunchSpec.StopGrid`
replaces the entrance-pupil sampling with a Newton shot through the front
group: the grid pattern (polar/square/hex/fan, vignetting clip and ellipse
remap included) is laid over the stop clear aperture, and each point's launch
intercept (or direction for finite-conjugate `HeightOrigin`) is solved so the
ray crosses the stop at that point. The reported `Sample.PupilX/PupilY` are
scaled to the entrance-pupil radius, matching an entrance-pupil launch. If a
target is unreachable the solver walks it toward the stop centre rather than
reverting to an entrance-pupil launch that could miss the stop.

Each pupil point becomes a ray. Rays are traced in parallel; rays that miss or
are vignetted are recorded with a nil image and `error_code`, so vignetting is
visible in the statistics.

## 4. Chief ray and spot centroid

The **spot centroid** is the intensity-weighted mean of the grid-ray image
positions on the reference surface:

```
cₓ = Σ wᵢ xᵢ / Σ wᵢ ,   wᵢ = (I_s + I_p)/2
```

The chief ray is defined by `chief.chief_ray_definition` (`--chief-ray`), with
`pass_through` taking precedence over it:

- **`centroid`:** the ray from the field that passes through the centroid. Its
  origin is found by a one-dimensional root solve (`searchOriginForTarget`,
  bracketing + bisection on the traced image height) so that the ray hits the
  centroid coordinates on the reference surface. Use it when the bundle
  centre, not the prescribed pupil, is wanted; it is not the default.
- **`vignetting_centre` (the default):** the ray through the centre of the
  field's vignetting ellipse, which equals the entrance-pupil centre when the
  field declares no vignetting. A stop-free document gets a derived entrance
  pupil in preparation, so this definition is available there too.
- **`entrance_pupil_centre` (with a declared pupil):** the ray through
  the entrance-pupil centre `(0, 0, z_EP)` — the object-space chief ray of a
  prescribed pupil, taken analytically (no search and no dependence on the
  trace).
- **`vignetting_centre` (the default when the pupil is prescribed):** the ray
  through the centre of the field's vignetting ellipse
  (`fields[].vignetting` decenter·R, scaled by the stop radius for a physical
  stop). For a physical stop it is solved to that point on the stop surface;
  without a vignetting specification the decenter is zero, so this coincides
  with `entrance_pupil_centre` and the default only differs for a field the
  document
  marks as vignetted.
- **`pass_through`:** the ray that passes through a given coordinate on a given
  surface (`--pass-through N` or YAML `pass_through`). The origin (angle case)
  or direction (height case) is solved the same way; it overrides the definition
  for that run.

`""` (no flag, no YAML) resolves to the per-system default above, so the
selection is a single definition for the whole run either way
(`resolveRayDefinition`), and `--chief-ray` is written back into the output
pipeline document when given.

The chief ray is then traced once more for its exact image height. The centroid
target it is compared against (`cx`, `cy`) is the centroid of the **statistics
grid**, so for a heavily vignetted field it follows the effective-vignetting
remap below rather than the nominal full-aperture grid.

## 5. Spot statistics

For each field, `computeSpotStats` accumulates, relative to the centroid:

```
RMS_X² = Σ(xᵢ − cₓ)² / N ,  RMS_Y² = Σ(yᵢ − c_y)² / N
RMS_R² = RMS_X² + RMS_Y²     (RMS radial spot size)
```

plus min/max extents, `traced_rays` (successful) and `missed_rays`. When a
config defines multiple wavelengths, the same grid origins/directions are
re-traced at each wavelength and per-wavelength stats are produced (this is how
the optimizer evaluates polychromatic spot RMS).

### Heavily clipped beams: the effective vignetting ellipse

The full-aperture grid is always the emitted `grid_points` (BeamEnvelope
re-traces those launch origins to fit the clear diameters), but the
statistics and the centroid target above come from it only while at least
`gridSurviveFraction` (25%) of its rays reach the reference surface. Below that
the beam that passes is an off-centre, non-circular effective pupil, and `chief`
estimates it instead of shrinking the grid radius concentrically:

1. **Fit** — the min-area ellipse containing every surviving ray of the full
   grid, about the surviving bundle's centroid. The orientation is scanned over
   the convex hull's edge directions, the principal axis and a uniform sweep;
   for each candidate the exact smallest axis ratio is found by a ternary search
   on the convex objective `a²·t = maxᵢ(t·uᵢ² + vᵢ²/t)`. The axes are inflated by
   0.1% (`effectiveVignettingSafety`) so every measured survivor still passes
   `VignettingDef.Contains` after the round trip through the compressed-axis +
   `tangent` convention; the reported angle is folded into ±45° (swapping the
   axes when needed) so `tangent` stays within ±1 instead of running away at the
   ±90° fold.
2. **Report** — `chief_rays[].effective_vignetting`, a `VignettingDef` in the
   same convention as `fields[].vignetting` (decenter/compression relative to
   `entrance_pupil.radius`, rotated by `atan(tangent)`), so it can be reused as
   a vignetting specification. It is present only for a clipped field.
3. **Re-lay** — the statistics/centroid grid is mapped affinely into the
   ellipse (`pupil.LaunchSpec.Remap`: the full grid, not a thinned one), each
   cell's `Area` scaled by the map's determinant
   `(1−compressionₓ)(1−compression_y)`, so all `num_rays` samples measure the
   beam that actually passes. The declared `fields[].vignetting` clip still
   applies on top of the remap.

The estimate is only accepted when the re-laid grid itself survives as well as
the legacy probe guarantees (≥ `gridSurviveFraction` of `num_rays`, and ≥ 8
survivors for the fit); otherwise the adaptive concentric radius probe
(`probeGridRadius`, shrinking by 0.8 per step until 25% survive) takes over and
nothing is reported. A physical-stop grid already samples the stop clear
aperture, so it skips the concentric probe: if the ellipse fit cannot be
honoured, the full grid is kept without `effective_vignetting`. A field that is
not clipped that heavily never reports an `effective_vignetting`.

Neither fallback may deliver less than the full grid: if the probe's shrunken
grid reaches fewer rays than the full-aperture grid, the full grid is kept as
the statistics grid (and no ellipse is reported). The probe shrinks toward the
pupil centre, so on a beam whose surviving crescent sits at the rim it returned
**no rays at all** (measured 0/31 where the full grid delivered 7/31) and erased
a spot statistic the design supports.

The delivered-pupil statistics are not the vignetting. Their traced fraction
measures the *shrunken* grid, which survives near 100% by construction, so a
field delivering a sixth of its prescribed pupil reported 0.99. The honest
number is the full-aperture grid's own survival, reported as
`prescribed_traced` / `prescribed_total` and used by `zoom` for
`fields[].vignetting`.

This matters in practice: for a strongly off-axis field whose transmitted rays
hug the pupil rim, the survivors lie far from the pupil centre, so a concentric
probe shrinks away from all of them — measured `traced_rays: 0` with a zeroed
`rms_*` and `min`/`max` of ±1e18 before the full-grid fallback above existed. The
ellipse remap is what makes such a field *measurable* rather than merely
non-empty: the 23° field of `samples/escape-6elements-input.yaml` goes from
`traced_rays: 0` to `traced_rays: 254`, and those are delivered-spot rays, not a
shrunk-grid artefact.

## 6. Marginal rays

`--marginal-rays` inspects each field's grid points and returns the rays with
the maximum and minimum image Y (and X for fields with an X-direction
component). These are appended to the output `rays` section so ray-fan-like
rays appear in diagrams.

## 7. Ray fans

A ray fan scans the pupil along a line through the pupil centre at a given
rotation angle (0° = XZ sagittal, 90° = YZ meridional), typically 256 samples
from −R to +R. For each sample the **transverse aberration** relative to the
chief-ray image is computed:

```
EX = x − x_chief ,  EY = y − y_chief
```

and a **longitudinal aberration** is derived from the local ray slope: the Z
distance from the reference surface to where the lateral offset along the scan
axis crosses zero. The full per-surface path of every fan ray is retained, so
the fan output can be re-traced or drawn.

**Vignetted fan rays are dropped.** Fan rays are traced leniently (aperture
clipping / missed surfaces / total internal reflection are recorded as per-surface
`error_code` values rather than a trace-level error), so a fan point whose path
carries `aperture_stop`, `missed_surface`, or `total_internal_reflection` is
excluded from the fan — a vignetted ray has no meaningful transverse aberration.
The fan thus reflects the true clear-aperture pupil; off-axis fields with
vignetting report fewer points than the requested `num_rays`.

## 8. Clear aperture (beam footprint)

`--clear-aperture` re-traces the grid rays (a denser grid with
`--clear-aperture-rays`) through every surface and records each surface's
maximum **surface-local radial height** `hypot(x, y)` — the quantity the tracer
clips on — with the computed aperture and cap opened on fit surfaces, so a
stale report never truncates the footprint. A ray that fails later in the
system still contributes the surfaces it did reach (dropping the whole ray let
one undersized aperture downstream starve the envelope of every surface before
it). Every surface except the stop then gets a **written**
`computed_diameter = 2 × max extent + 2 × --clearance-mm` (default 0.2 mm):
the realised aperture on a fit-managed surface (capped at `max_diameter`), a
bounded report on a fixed one. It is a plain assignment, so the values both
**grow and shrink** to the beam; the command re-traces and re-fits until they
settle (≤ 4 passes, 0.01 mm), because the grid centring follows the surviving
bundle and a nearly dead field re-centres once its own beam passes. The stop
surface is skipped (it defines the beam); the reference/image surface gets a
footprint report.

`--preserve-rays` keeps the user's existing `rays` section (aperture adjustment
only, chief rays omitted from the output).

## Parallelism

Grid rays are traced concurrently by `pupil.Trace`'s semaphore-limited worker
pool, writing each result back into its grid-ordered sample slot. The spot
centroid is then accumulated sequentially over the returned samples, so the
results are deterministic for any worker count and independent of trace
completion order.
