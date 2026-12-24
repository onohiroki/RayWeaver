# Sequential ray tracing

This document describes how `rayweave trace` (and every higher-level command
that traces rays) propagates a ray through the optical system.

A ray is a start point, a direction and a **path** — the ordered list of
surface IDs to visit. Surface 0 is the implicit object plane: the trace records
it but performs no intersection or refraction. Each subsequent surface in the
path is handled as follows.

## 1. Frame transformation

Every surface carries a precomputed local coordinate frame
(`GlobalToLocal` / `LocalToGlobal` 4×4 matrices) built from its `decenter`
steps (translation plus X/Y/Z rotations). The incoming origin and direction are
transformed into the surface's local frame, where the surface vertex is at the
origin and the surface is symmetric about the local Z axis.

## 2. Intersection

The ray parameter `t` (distance along the direction, in local coordinates) at
which the ray meets the surface is found.

**Sphere** (`type: sphere`): a quadratic solved in closed form,
`IntersectSphere`. For radius 0 (a plane) the intersection is the plane at the
vertex. The root is the sphere's **cap around the vertex**: of the two roots
(the cap and the far side), the hit closest to the vertex plane is chosen — the
smaller one for a convex surface, the larger one for a concave surface.
Choosing the smallest positive root instead would meet a concave surface at the
sphere's far side, 2|R| in front of the vertex, where there is no glass. A ray
already on the surface at its vertex is accepted (t ≈ 0), so a zero-thickness
surface does not immediately "miss".

**Asphere** (`type: asphere_polynomial`, `radial_polynomial`,
`asphere_zernike`): the sag is `z = sag(h)`, and the intersection is solved
with Newton iteration (`IntersectAsphere`, max 50 iterations, tolerance 1e-12).
The sag functions are

```
sag(h) = c h² / (1 + √(1 − (1+κ) c² h²)) + Σ aᵢ h^(2i+4)      (polynomial)

sag(h) = c h² / (1 + √(1 − (1+κ) c² h²)) + Σ aᵢ h^(i+1)       (radial_polynomial)

sag(h) = base + c₁ + c₂ ρ² + c₃ (2ρ⁴ − ρ²),  ρ = h / r_norm      (zernike)
```

where `c` is curvature, `κ` the conic constant, `h² = x² + y²`, `aᵢ` the even
polynomial coefficients (or the odd/even radial polynomial coefficients), and
`r_norm` the normalization radius. If the intersection point exceeds the
surface `diameter`, the ray is rejected with `aperture_stop` (unless aperture
checks are skipped).

### Surface-crossing relaxation (optimisation only)

The physical trace selects the vertex-side cap only among forward roots
(`t >= 0`). During optimisation, a trial lens can have `Z1 > Z2` at the rim
because surface 1 is more strongly curved than surface 2; the next surface then
lies behind the previous hit. `types.TraceOptions.AllowSurfaceCrossing`
(enabled by default for optimiser merit and constraint traces, disabled for
reports and delivered-design measurements) selects the vertex-side cap by its
distance from the vertex plane among both roots, even when `t < 0`, for spheres
(`IntersectSphereMode`) and aspheres (`IntersectAsphereMode`). The ray keeps
visiting the surface sequence on the backward extension of its line — the
segment from surface 1 to surface 2 goes backward in Z, matching the
backward-drawn path CODE V/ZEMAX display during optimisation — refracts with
the path-order media, records the signed `t`, and continues to the next surface
using `|t|` as the segment length (OPL). The same rule is implemented in the
GPU merit kernel (`allowCrossing` uniform) so CPU and GPU traces agree.

**Thin lens** (`type: thin_lens`): an ideal phase element on a plane. Its
`focal_length` (mm) and `design_wavelength` (mm) give the angular deflection
at the hit height; the construction wavelength makes the power scale with
`wavelength / design_wavelength`. The default (`thin_lens_kind` empty or
`rayoptics`) uses RayOptics' two-point hologram relation; `thin_lens_kind:
optiland` uses Optiland's `ThinLensInteractionModel` direction-cosine formula
(which differs slightly off axis), so an imported Optiland thin lens traces
like Optiland. The plane has no Snell bend and no Fresnel loss (the following
gap's material is still used by later surfaces). A backward trace uses the
same relation with the reversed direction, so the lens is reciprocal.

**Holographic element** (`holographic` on any surface): an optional two-point
hologram phase element attached to the surface profile. `ref_pt` and `obj_pt`
are the reference and object wave source points in the surface's local frame
(mm), `ref_virtual` / `obj_virtual` select diverging or converging waves, and
`design_wavelength` (mm) is the construction wavelength. The outgoing
direction is computed from the two wavefronts and the local surface normal,
scaled by `wavelength / design_wavelength`; it is an ideal phase element with
no Fresnel loss and is reciprocal under backward tracing.

**Phase Fresnel** (`type: phase_fresnel`): a diffractive surface whose geometry
is the conic base plus the optional even polynomial `coefficients`
(`aᵢ h^(2i+4)`, same as `asphere_polynomial`), with a rotationally symmetric
radial phase profile

```
φ(r) = Σ phase_coefficients[i] · (r / norm_radius)^(2i+2)     [rad]
```

where `norm_radius` is `norm_radius` when positive, else the surface's
semi-diameter (`diameter/2` or reported diameter/2), else 1. The incoming ray
is refracted by the surface profile first; the phase then deflects it with the
generalized grating equation along the local radial direction at the hit point
(`-λ·order·dφ/dr / 2π` plus the normal-component correction that keeps the
direction normalized; a zero gradient at the vertex leaves the ray unchanged).
`diffraction_order` defaults to 1 and `design_wavelength` feeds the scalar
efficiency `sinc²(order·(1 − λ₀/λ))` (1 when no design wavelength is set).

## 2a. Paraxial thin lens

The paraxial trace applies an ideal `thin_lens` surface as `φ = 1/focal_length`
(power in mm⁻¹) with no curvature: `u' = (n u − y φ) / n` in air, and the
reverse trace solves the forward relation for the incident slope (flipping the
sign of the power term). All other first-order quantities (EFL, BFL, cardinal
points, pupils, magnification) follow from the same paraxial trace. A
`phase_fresnel` surface's paraxial power comes from its base curvature/conic
and even-polynomial sag; the phase profile itself is a ray-level deflection.

## 3. Normal

The outward surface normal at the hit point is computed analytically for a
sphere, and from the numerical slope of the sag function for aspheres
(`AsphereNormal`). The normal is oriented so that the ray direction has a
positive dot product with it (`cos θ₁ > 0`).

## 4. Interaction type

The interaction is `TRANSMIT` unless the surface is a fold mirror (top-level
`reflect: true`). Path-encoded reflections are detected by
`DetermineInteraction` and treated as `REFLECT` — see §5.

## 5. Surface-sequence encoding of ghost paths

Every ray carries a `path` — an ordered list of surface IDs to visit. This is
the fundamental design that lets rayweaver trace both normal sequential rays and
ghost paths in a single framework, without a separate non-sequential mode.

The interaction at each surface is determined by the direction of the *surface
sequence* around it — the position of each path entry in the document's surface
list, not its numeric ID. Surface IDs are labels: a command may insert a
surface with any unused ID (for example `rayweave stop insert` inserts the stop with
one above the largest ID, in the middle of the list), and the list order is what
the fold walk and the trace follow.

| Sequence pattern | Meaning | Example (list positions) |
|---|---|---|
| continuous ascent or descent | refraction (TRANSMIT) | `[1, 2, 3]` |
| direction reversal | reflection (REFLECT) at the turning point | `[3, 4, 3]` |

`DetermineInteraction(prev, current, next)` implements this: if
`(current − prev)` and `(next − current)` have opposite signs, the ray
reflects at `current`; otherwise it transmits. The trace passes the three
surfaces' list positions, so the rule is independent of ID numbering.

This differs from other tools:

- **CODE V / ZEMAX** — rays visit surfaces strictly in ascending surface-number
  order (1, 2, 3, …, N). Ghost analysis requires a separate non-sequential
  tool or a dedicated ghost-trace mode.
- **LightTools** — fully non-sequential; rays visit surfaces based on spatial
  proximity with no predefined path.
- **Rayweaver** — the path is user-specified and can visit surfaces in **any
  order**. The trace follows the path deterministically, so ghost paths,
  double-bounce reflections, and arbitrary surface visitation sequences are all
  expressible in the same framework as normal sequential tracing.

### Media for backward-travelling rays

A path-encoded reflection reverses the ray's physical direction. After the
reflection the ray travels backward (negative local Z), so the incident and
emergent media must be swapped relative to the surface-order convention: the
incident medium is the current surface's material and the emergent medium is the
preceding surface's material. The trace engine detects backward travel via
`localDir.Z < 0` and swaps `n₁`/`n₂` accordingly (see `materialBefore` in
`internal/ray/trace.go`).

### Ghost reflection intensity

Fold mirrors (`reflect: true`) reflect ideally (intensity 1.0). A path-encoded
reflection at a refracting surface uses the Fresnel coefficients instead, so a
ghost ray loses energy at each partial reflection — typically a few percent per
bounce, making double-reflection ghosts ~100–1000× fainter than the primary
image.

### Example

The ghost path `[0, 1, 2, 3, 4, 3, 2, 3, 4, 5, …, 14]` in a double-Gauss lens:

```
forward to surface 4 → reflect (3,4,3) → backward through surface 3
→ reflect at surface 2 (3,2,3) → forward again to the image (surface 14)
```

The two REFLECT events (at surfaces 4 and 2) are the ghost reflections; every
other surface is a Fresnel transmission. The full sample is in
`samples/doublegauss-ghost-input.yaml`.

### Reference

The surface-sequence encoding follows the method described in:

> H. Ono, S. Matsumura and Z. Ushiyama, "Exploring ghost ray tracing in a
> massively parallel fast ray tracing within a cloud computing environment,"
> *Opt. Rev.* **32**, 402–411 (2025).
> DOI: [10.1007/s10043-025-00969-w](https://doi.org/10.1007/s10043-025-00969-w)

## 6. Media and refraction

The incident medium `n₁` is the material of the surface that precedes the
current one in the sequence (skipping fold mirrors, which do not separate
media), and the emergent medium `n₂` is the current surface's material. For
backward-travelling ghost rays (after a path-encoded reflection) the two are
swapped (see §5). Indices are looked up in the glass catalog at the ray's
wavelength.

**Refraction** uses the vector form of Snell's law:

```
η = n₁/n₂
cos θ₂ = √(1 − η² (1 − cos² θ₁))
d' = η d + (η cos θ₁ − cos θ₂) n
```

If `1 − η²(1 − cos² θ₁) < 0` the ray is totally internally reflected
(`total_internal_reflection` error).

**Reflection** uses `d' = d − 2 (d·n) n`. Fold mirrors reflect ideally
(intensity 1); path-encoded ghost reflections use the Fresnel coefficients
(see §5).

## 7. Fresnel coefficients and intensity

The amplitude coefficients (s- and p-polarisation) are

```
r_s = (η₁ₛ − η₂ₛ) / (η₁ₛ + η₂ₛ),   ηₛ = n cos θ
r_p = (η₁ₚ − η₂ₚ) / (η₁ₚ + η₂ₚ),   ηₚ = n / cos θ
t = 2 η / (η₁ + η₂)
```

Intensity (power) is the square of the amplitude, with the transmittance scaled
by the projection ratio `(n₂ cos θ₂)/(n₁ cos θ₁)` so that `R + T = 1` for an
uncoated interface. If the surface carries a coating, the per-interface Fresnel
intensities are multiplied by the coating's TMM transmittance (or replaced by
its reflectance for reflections) — see [thin-film-tmm.md](thin-film-tmm.md).

## 8. Optical path length

Each segment contributes `OPL = |t| · n₁`; the cumulative OPL is accumulated
per surface and stored on the result. The total OPL of a ray is used for
wavefront (OPD RMS) analysis.

## 9. Glass-path constraints

Optional `min_glass_path` / `max_glass_path` on the entry surface of a glass
element bound the path length travelled inside the glass. A violation reports
`glass_path_too_short` / `glass_path_too_long`. The entry position is tracked
between the first non-air material surface and the next reflection.

## Error handling

| Code | Cause |
|---|---|
| `surface_not_found` | path references an unknown surface ID |
| `missed_surface` | no intersection found |
| `aperture_stop` | intersection lies outside the surface diameter |
| `total_internal_reflection` | Snell's law has no real solution |
| `glass_path_too_short` / `glass_path_too_long` | glass-path constraint violated |

## Parallelism

`trace` processes rays concurrently (one goroutine pool sized to
`GOMAXPROCS`). The engine is read-only after catalog loading, so concurrent
traces are race-free.

## Fold model

Folded (mirror) systems use **positive thicknesses** only. A mirror is created
by `decenter: [{tilt: [0, 180, 0], scope: both}]` plus a top-level
`reflect: true` on the surface. The fold walk
(`internal/surface/precompute.go`) keeps rays travelling +Z locally after a
fold; the beam-frame radius after an odd number of reflections is the negation
of the physical radius. `materialBefore` skips fold mirrors when resolving
media, because a mirror does not separate two different media.
