# `rayweave analysis` — numeric optical analyses

```
rayweave analysis <kind> [options] < system.yaml
```

The command computes one analysis and appends an entry to
`analysis_results:`. Each entry has an `id` (default: the kind name), `kind`,
`config`, system fingerprint and effective settings. Rerunning the same kind
and config replaces that id, so a pipeline can combine several analyses.
`graph` selects the latest matching kind/config or an explicit `--result ID`.
It does not modify the optical system. `graph` renders that same result
(`graph distortion`, `graph field-curvature`, `graph color`,
`graph relative-illumination`, `graph encircled-energy`, `graph seidel`); it
does not recompute the optical quantity.

| Kind | Output |
|---|---|
| `distortion` | real chief image height vs the paraxial ideal, optical distortion per field/wavelength, SMIA and traditional TV distortion on a rectangular field |
| `color` | axial colour (paraxial focus shift) and lateral colour (chief image-height shift) relative to the reference wavelength |
| `field-curvature` | tangential/sagittal focus offsets, astigmatism, and RMS-spot best focus per field/wavelength |
| `relative-illumination` | Rimmer direction-cosine-area irradiance, normalized to the maximum field, with an axis-relative value and reliability flag |
| `encircled-energy` | area-weighted geometric EE50/EE80/EE90/EE95 radii around the energy centroid |
| `seidel` | signed per-surface third-order Seidel contributions and their algebraic sum |
| `spot` | per-field, per-wavelength geometric spot grids; see [spot.md](spot.md) |
| `ray-fan` | chief rays and transverse ray fans per field, stored under the result's `chief_rays`  |
| `wavefront` | wavefront/OPD summary and per-field map artefact references; accepts the `analysis wavefront` flags (`--yaml`, `--ref-surface`, `--best-focus`, etc.); see [wavefront.md](wavefront.md) |
| `psf` | PSF/MTF summary rows and per-field grid artefact references; accepts the `analysis psf` flags (`--yaml`, `--psf-grid`, `--num-rays`, etc.); see [psf.md](psf.md) |
| `footprint` | local ray footprint on a selected surface (`--surface ID`), with clipped points and aperture radius |
| `pupil-aberration` | real-vs-paraxial stop-surface intersection error vs normalized pupil coordinate |
| `angle-vs-height` | ray height vs incident and outgoing angle on a selected surface; supports `--mode field\|pupil`, `--axis x\|y`, and records DOE diffraction order |

`graph spot`, `graph transverse`, `graph longitudinal` and `graph sheet` read
the latest canonical `spot` / `ray-fan` result (or `--result ID`); the legacy `spot_result` / `chief_rays` sections are no longer written or read by these graphs. `chief --ray-fan` now also
appends a canonical `ray-fan` entry, and `--compute` stores computed spot and
ray-fan results under `analysis_results` as well. `graph sheet` does not trace
hidden midpoint fields without `--compute`.

## Common options

```text
--id NAME                   result id (default: the kind name)
--config ID
--fields "0,1"
--field-samples N           N equally spaced angles from 0 to the maximum selected angle (angle fields only)
--wavelengths W1,...        (mm)
--wavelength-set design|spectral|custom
--wl MM                     reference wavelength
--num-rays N                spot sampling
--rings N --spokes N        polar pupil grid for RI and EE
--ee-reference NAME         encircled-energy origin: centroid (default) | chief
--chief-ray NAME            chief-ray definition (empty = chief.chief_ray_definition)
--pass-through N           constrain the chief ray to pass through the centre of surface N
                              (document chief.pass_through is honoured by default)
--surface ID                target surface for footprint / angle-vs-height
--mode field|pupil          angle-vs-height scan mode
--axis x|y                  angle-vs-height coordinate
--glass-dir DIR --glass-file FILE
```

## Distortion and TV distortion

Optical distortion is

`100 * (real chief height - ideal height) / ideal height`

with the ideal height from the paraxial chief-height slope at the current
image plane. `--projection f-tan` is the default; `--projection f-theta` uses
the scanning-lens reference. If no field can be evaluated (for example every
chief ray misses the reference surface), the command exits with an error and a
diagnostic instead of returning an empty `fields: []` table; `color` likewise
errors when no lateral-colour chief ray is available.

TV distortion is a scalar obtained from the rectangular field boundary, not
from an interior grid. The default frame is 35mm film, 36 x 24 mm, aspect
`3:2`; override it with `--aspect 16:9`, `--aspect 1:1`, etc. The horizontal
and vertical half-extents are set so the diagonal is the maximum analysed
field. The result stores both SMIA-TV, `100*(A-B)/B` where A is the mean side
height and B is the centre height, and traditional TV, half the SMIA value.
The definition and aspect are written into the result.

Add `--grid` to trace and store a rectangular distortion grid (`--grid-n N`
divisions per axis, default 11). Each point stores the ideal projection and
the real chief-ray landing point in image-plane millimetres. `graph distortion`
draws the grid as dashed ideal and solid real lines beneath the distortion
curve. TV distortion still comes from the six boundary points, not from the
interior grid.

## Field curvature and astigmatism

Tangential and sagittal focus come from symmetric fan pairs about the chief
ray, using the same direction-based focus extraction as the longitudinal
sheet. `best_focus_mm` is the offset of the image plane that minimizes the
area-weighted RMS spot radius for that field; the minimum radius is stored
alongside it. Focus offsets are relative to the file image plane.

## Relative illumination

The analysis follows M. Rimmer, *Relative illumination calculations* (1986):
the image irradiance is the projected solid angle of the exit pupil in
direction-cosine space, weighted by traced ray intensity. A polar cell mesh
is mapped through the pupil to `(L, M)`; cells with a blocked corner get zero
intensity. A sign change in the mapped cell areas marks a caustic and sets
`reliable: false` for that field. Values are normalized to the maximum field
(`relative_illumination`); `relative_to_axis` is also reported.

The polar grid includes the pupil rim, so the direction-cosine area covers the
full pupil disk. Transmission losses and geometric throughput are kept
separately: `transmitted_fraction` is the fraction of the full pupil grid that
reached the image surface with positive intensity, and `mean_transmission` is
the mean intensity of those rays.

## Encircled energy

Rays are sampled on a polar pupil grid with annulus-area weights (including
the rim). Blocked rays contribute no energy. The centroid and quantile radii
are weighted by area and intensity. EE levels are read from the sorted weighted
radial distribution, not from histogram bins, so no bin-width choice enters
EE50/80. `--ee-reference centroid` (default) centres on the energy centroid;
`--ee-reference chief` centres on the chief-ray image point for Optiland-style
comparison.

## Seidel coefficients

`seidel` uses the paraxial marginal ray and the paraxial chief ray through
the entrance pupil at the requested field angle and wavelength. Coefficients
keep their signs per surface so cancellations are visible; `sum` is their
algebraic sum. The optimizer-facing normalised Seidel terms are unchanged.
Aspheric departures are not included: the analysis is the third-order
paraxial result at the vertex curvature. Use `--field-angle` to select the
evaluation field; the default is the largest declared angle.
