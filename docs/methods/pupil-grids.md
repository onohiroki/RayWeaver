# Pupil grids and grid-ray tracing

This document describes `internal/pupil`, the shared entrance-pupil grid
generation and ray-trace path used by `chief` (spot statistics, prepared
entrance pupil, clear aperture), the optimizer (`dls`, i.e.
`optimize`/`escape` merit grids),
`analysis wavefront` (frozen pupil grids) and `asphere` (candidate footprints). Before
this package existed, each of those paths carried its own grid-generation,
launch and trace loop; they now all go through the same `Launch`/`Trace` pair,
so the grid layout, launch geometry and OPL normalization stay consistent
across every consumer.

## 1. API

`pupil.Launch(spec)` distributes the grid and builds the per-ray launch states;
it never traces. `pupil.Trace(engine, path, surfaces, samples, wavelength, pol,
workers)` traces the samples in parallel and writes the results back into the
slice. `pupil.GridCentre(rayDir, pupilZ, zStart)` returns the grid centre on the
launch plane whose ray (parallel to `rayDir`) passes through the entrance-pupil
centre `(0, 0, pupilZ)`.

```go
type LaunchSpec struct {
    NumRays           int
    GridType          types.GridType // polar | square | hex
    RotationOffset    float64
    ApertureRadius    float64
    RayDir            types.Vec3
    CentreX, CentreY  float64        // grid centre on the zStart plane
    ZStart            float64
    Vig               *types.VignettingDef // nil = no vignetting clip
    OPLMode           OPLMode        // OPLLaunch | OPLScalar
    SkipApertureCheck bool
    HeightOrigin      *types.Vec3    // finite-conjugate bundle origin
    StopGrid          *StopGridSpec  // physical-stop clear-aperture sampling
}

type StopGridSpec struct {
    SurfaceID  int
    Surfaces   []types.Surface // precomputed
    Engine     *ray.Engine
    Wavelength float64
}
```

`Sample` carries the launch state (`PupilX/PupilY` relative grid offsets,
`Area` pupil-cell weight, `Origin`, `Dir`, `OPLDelta`) and, once traced,
`OK`/`Err`/`ErrorCode`, `OPL`, `Intensity` (mean transmitted s/p intensity at
the last surface) and `Surfaces` (every `types.SurfaceResult` along the path).

When `StopGrid` is non-nil (a physical stop with a positive clear diameter) the
grid pattern is laid over the stop surface's clear aperture instead of the
entrance-pupil plane. Each target is solved by Newton shooting through the
front group — launch intercept for angle fields, direction from `HeightOrigin`
for finite-conjugate fields — so the traced ray crosses the stop exactly at the
target point. The vignetting clip and ellipse remap apply in stop-radius
fractions, and `Sample.PupilX/PupilY` are rescaled to `ApertureRadius` so all
downstream pupil coordinates keep the entrance-pupil convention. A target the
front geometry cannot reach is walked toward the stop centre rather than
falling back to an entrance-pupil launch that might miss the stop.

## 2. Grid generation and centring

The grid points come from `raymath.PupilGrid(numRays, radius, gridType,
rotationOffset)` — `polar` (default, √n rings × √n angles), `square` (cells kept
inside the aperture) or `hex`. Each grid point is offset by the grid centre
(`CentreX`/`CentreY`), which for angle fields is the wavefront-plane point that
crosses the entrance pupil, computed vectorially (`raymath.WavefrontGridCenter`,
no `tanθ`, finite up to 90° incidence). `Sample.PupilX/PupilY` are the **relative**
offsets (consistent with `types.GridPoint` semantics); the absolute launch
offsets are `Centre + PupilX/Y`.

`hex` is a row lattice: `rows = floor(√numRays)+1` rows spanning the diameter
with row spacing `dy = 2R/rows`, column spacing `dx = dy·√3/2` and
`ceil(2R/dx)+1` columns, so one row spans the full diameter. Alternate rows are
staggered by `±dx/4` about the axis — the half-cell offset of a hex lattice,
applied symmetrically so the sampled set stays centred. Both properties matter:
a truncated column count laid out from `-R` covered only ~0.87 of the diameter
and left the `+x` rim unsampled (measured on a 3.448 mm pupil: x ∈ [−2.95,
+2.52]), which biased the grid centroid and changed which rays survived as the
ray count changed (`zoom` vignetting read 0 → 0.91 → 0.99 as the same field was
sampled with 32/64/128 rays).

The `pupilZ` supplied to `GridCentre` is the resolved entrance-pupil Z: the
stop's paraxial image, `chief.pupil.axial_position`, or the derived pupil
prepared for a stop-free document (with `ApertureRadius = diameter / 2`).
The estimator inside `chief.DetermineChiefRaysGrid` runs only during
preparation; `chief`, `paraxial`, `analysis psf` and `analysis wavefront` all see the same fixed
plane. For an explicit `aperture_stop` the plane still supplies the reported
entrance pupil and its radius, while `StopGrid` samples the stop's physical
clear aperture; an `entrance_pupil_position` document has no `StopGrid` and
keeps the plane grid unchanged.

## 3. Launch modes

Two ways to launch a parallel angle-field bundle, selected by `OPLMode`; both
remove the launch-geometry OPL tilt (the linear `Δpx·sinθ` ramp that would
otherwise pollute off-axis OPD), differing only in how the ray positions are
kept:

- **`OPLLaunch`** (chief, wavefront, asphere): each origin is projected along
  `rayDir` onto the wavefront plane through the grid centre
  (`raymath.ProjectOntoWavefront`), so the recorded OPLTotal already carries no
  tilt and `OPLDelta` is 0. Moving the origin along the ray leaves the ray line
  (and every surface intersection) unchanged.
- **`OPLScalar`** (dls): each origin stays on the `zStart` plane and
  `OPLDelta = (wavefrontC − origin)·RayDir` is subtracted from OPLTotal. The
  traced ray positions are then bit-identical to a plain launch, which keeps the
  DLS merit and Jacobian free of ~1e-15 floating-point noise from a moved
  origin, while the OPD-based merit terms still see the corrected OPL.
- **`HeightOrigin`** (finite-conjugate `height`+`object_z` fields): every
  sample origin is the object point and the direction points from there through
  the (centred) grid sample; no OPL delta is applied.

The vignetting clip (`Vig`, a ZEMAX-style `types.VignettingDef`) is applied
during `Launch`: samples outside the entrance-pupil ellipse are dropped before
tracing.

## 4. OPL normalization

After tracing, `Sample.OPL = OPLTotal − OPLDelta`. Under `OPLLaunch` and
`HeightOrigin` the delta is 0, so `OPL` is the raw OPLTotal; under `OPLScalar`
it is the launch-tilt-corrected value. Consumers that need the raw total (e.g.
asphere's OPD analysis, which removes piston anyway) use the projected-launch
modes; consumers whose merit depends on the exact ray positions (spot RMS,
aperture extents) use `OPLScalar`.

## 5. Trace and determinism

`pupil.Trace` runs the samples over a semaphore-limited worker pool (default
`runtime.NumCPU()`) but writes each result back into its grid-ordered slot by
index, so the returned order — and any downstream accumulation, sorting or
triangulation — is **deterministic for any worker count** and independent of
trace completion order. (This replaces the previous chief implementation, which
appended grid points under a mutex in completion order; the mutex guarded the
accumulation but floating-point summation order was still nondeterministic.)

## 6. Callers

| Entry point | OPLMode | Vignetting clip | Skip flags |
|---|---|---|---|
| `chief.tracePupilGrid` | `OPLLaunch` / `HeightOrigin` | field `Vignetting` | — |
| `dls.traceGridRays` | `OPLScalar` | — | aperture from the DLS flags |
| `wavefront.frozenPupilGrid` | `OPLLaunch` | field `Vignetting` | — |
| `asphere.GenerateFootprints` | `OPLLaunch` | — | — |

`chief.computeRayFan`/`marginalsAtStop` are one-dimensional scans and are not
part of this package: they still build their pupil samples and call
`raymath.ProjectOntoWavefront` directly.
