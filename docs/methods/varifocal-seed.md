# Varifocal seeding — a two-position zoom from one prescription

A **varifocal seed campaign** searches for a single prescription that reaches
two focal lengths by moving only its airspaces: the short position is drawn and
repaired, and the long position shares every curvature and element thickness
while the cam solves its group separations. `seed` produces *starts* for
`optimize`/`escape`; it never runs a merit DLS, and the positions' aberrations,
mechanical clearances and field reach are the next stage's work.

The reference example is a 35–70 mm, f/4-at-35 mm, full-frame eight-element
search on BK7 (one wavelength, F8 at 70 mm, one 8.75 mm entrance pupil). Its
campaign numbers are quoted below; they are measurements from that search, not
constants of the method.

## The document

```yaml
configs:
  - id: wide                 # drawn, repaired to EFL 35, gated and scored
    fields: [0, 15 mm, 21.633 mm]      # sensor-referenced image heights
  - id: tele                 # derived: same curvatures and element thicknesses
    fields: [0, 15 mm, 21.633 mm]
optimization:
  shared_variables:          # one value for both positions
    - curvatures r1..r16
    - element thicknesses t1..t15
    - air gaps a2..a14 (0.2–20 mm)   # both positions start from the same gaps
  local_variables:
    - wide back focus (1–100 mm)
  seed:
    pass: { first: wide, stop: { materialize: false } }
    efl_tolerance: 0.01
    efl_tolerance_by_config: { tele: 0.05 }
    back_focus_by_config: { tele: { min: 5, max: 100 } }
    max_track: 300
    min_gap: 0.2
    max_gap: 100
    cluster: { fingerprint: wide_powers+gaps, whitening: true }
cam:
  surfaces: [2, 4, 6, 8, 10, 12, 14, 16]   # every internal gap and the back focus
  targets: [{ config: tele, efl: 70 }]
  hold_image_plane: false
  min_airspace: 0.2
  max_airspace: 100
```

Two details matter more than they look:

- **The fields are sensor-referenced, not angle-referenced.** Both positions
  declare the same image heights, so the long position solves a smaller field
  angle (a 2× zoom covers a narrower field on the same sensor). Defining the
  fields by angle would make the two positions image different sensors.
- **The cam's airspaces are per position, the rest is shared.** The gaps are
  drawn once and both positions start from them; the cam then writes the tele's
  own values. `pass.first: wide` gates the drawn position alone and only its
  survivors pay for the cam and the tele gates.

## What one sample goes through

1. Draw the variable vector (Sobol; `space: bounds` for a global search,
   `jitter` to refine a known layout).
2. Repair the wide first order: a global curvature scale for the EFL, a
   damped least squares when the scale folds, then the image-plane airspace is
   set to the paraxial back focus.
3. Gate the wide: geometry, first order, glass edge at the beam, the real-ray
   grid (`min_throughput`), the field's image height, the intermediate-image
   sign, and the air gap at the beam.
4. Cam the tele on that layout: the listed airspaces solve the EFL and the
   defocus. With `hold_image_plane: false` the detector is not pinned to the
   wide's Z, but the defocus residual still lands it on the long position's
   paraxial focus.
5. Gate and score the tele: EFL within `efl_tolerance_by_config`, its BFD window
   (`back_focus_by_config`), the field heights, the rays, the track.
6. Fingerprint and cluster the survivors.

The measured funnel of one 200 k-sample chunk of the reference campaign:

| stage | samples | share |
|---|---|---|
| drawn | 200,000 | — |
| geometry | 194,090 | 97 % |
| first order | 113,820 | 57 % |
| wide gates (rays, height, edge, air) | 76 | 0.04 % |
| tele cam and gates | 14 | 0.007 % |

The wide's own gates reject almost everything, and the cam then rejects a
further ~5×. A campaign therefore budgets millions of samples per useful seed:
the reference run used 705.5 M samples over six hours (32.6 k samples/s) and
saved 10,124 seeds.

## How far the airspace-only zoom reaches

An airspace-only zoom is a strong constraint: the glass and the curvatures are
fixed, so the achievable EFL is bounded by how much the group separations can
change the power distribution. For a 35 mm-native shape the reach is small:

- The best wide seed of the 35 mm campaign (EFL 35, eight BK7 elements) reached
  **28.6–42.1 mm** over 300 random gap vectors inside the 0.2–20 mm box.
- With the cam allowed up to 100 mm, **7 of 20** best-per-pattern wide seeds
  reached 70 mm; the rest stalled at 36–65 mm.
- A rim-clear variant of one seed (its gaps constrained to keep the mechanical
  clearance) reached 74.2 mm, so the geometry can be zoomable, but it is a
  property of the *shape*, not of the search.

The practical consequence: a 35–70 mm airspace-only search needs the cam's
ceiling above the wide design's own airspace box (`max_airspace: 100` in the
example) and accepts that only a small fraction of wide-feasible shapes are
zoomable. Raising the wide box's own airspaces instead would change the short
position's design, not the zoom's.

## The cam, the device and the fallback

The cam solves the long position's airspaces with a regularised Gauss-Newton
(see [cam.md](cam.md)). The device kernel is written for a handful of
airspaces: it solves **up to six** reliably, and a position that moves more is
cammed on the CPU in the prep batch, after which the device gates judge that
solved layout. An eight-element lens has seven internal gaps plus the back
focus, so the reference campaign ran the CPU cam on the surviving samples.

## What the saved seed contains

- The wide prescription, and the tele prescription with the cam's airspaces.
- **One clear aperture per element**, the largest beam any position needs
  (`sharedBeam`): a zoom shares one piece of glass, so a per-position diameter
  would describe a lens that cannot be built. The sized surfaces get a fixed
  `diameter`, so the handover is ordinary hardware; the seed's own grid ignores
  a diameter it did not size.
- The sampled entrance pupil, materialized as the physical stop
  (`chief.pupil`, mode `aperture_stop`). The stop's fixed diameter is the
  brightness; `chief.aperture` is dropped, because an aperture spec would
  re-solve the hole per position and give one iris two diameters. The drawn
  position's EPD survives as its optimization constraint.
- The sampled variable values and the seed's score, as a campaign record
  (`seed_candidates[]` in the streamed document, the same line in `campaign.jsonl`).

## Families

The campaign clusters **per invocation**, so its family rows are per chunk: the
same family recurs in many chunks. The fingerprint is the wide config's
normalised element powers, and `cluster.fingerprint: wide_powers+gaps` appends
the wide config's internal air gaps. A varifocal shares its curvatures between
positions, so the element powers are identical at both ends and the powers
alone cannot separate one zoom from another; the airspaces can.

The reference campaign produced 27,946 family rows over 1,411 chunks. A global
re-clustering of its 10,124 saved seeds by power pattern (113 patterns) was used
to pick 300 starts across 78 patterns, score-capped at 5,000; all 300 pass
`chief --all-configs`. A global HDBSCAN over the saved seeds is a separate pass,
not something the per-chunk run produces.

## The mechanical rim — a handover constraint

The wide position sizes the diameters; the cam then moves the long position's
gaps. The vertex gap can stay positive while the **rims** of two adjacent
elements pass through each other, because the surfaces are strongly curved and
the rim is much wider than the beam. In the reference campaign **96 %** of the
saved seeds had a tele rim clearance below 0.2 mm (median worst case −5.8 mm).
Shrinking the diameter to clear the rim is not a fix: the radius that leaves
0.2 mm is a median 44 % of the beam radius, which would vignette the short
position.

The seed stage therefore **does not reject on the rim**. The constraint is
applied on the handover document instead:

```yaml
constraints:
  - {kind: inequality_lower, measure: rim_gap, surface: 2, lower: 0.2, weight: 10}
  # … every internal air gap of both positions
```

`rim_gap` is the axial clearance at `r = min(diameter)/2`
([merit-and-constraints.md](../merit-and-constraints.md#72-constraint-measures)),
and `zoom` reports the tightest pair per position (`min_rim_gap`,
`min_rim_gap_surface`). The handover makes the long position's airspaces
variables (0.2–100 mm) so the DLS can open the spacing the rim needs.

## One iris, one diameter

`rayweave stop` solves a stop plane for one position's entrance pupil, and with
several configs it sizes each one's hole to deliver the requested EPD in that
position. That is the right answer to "where does the iris go", but not to "how
big is the iris": a real zoom has one blade ring, so the diameter is one number.
The seed saves what the solver computed, and the handover then makes the stop
physical: it writes the drawn (wide) position's diameter onto every config,
keeps only the drawn position's `entrance_pupil_diameter` target, and drives the
single diameter through one shared variable.

The consequence is deliberate: the wide end holds its aperture (f/4 in the
reference shape), and the long end's F-number is whatever its pupil
magnification gives — around f/5–6.4 for the 35–70 mm eight-element search. A
brighter or darker long end is not an error to fix by re-sizing the iris, because
one stop cannot satisfy two EPD targets at once. A saved seed may still carry the
long position's inherited EPD target; `seed select` drops it, so the handover
document and the DLS agree.

## Field reach at the long end

Both positions declare the full sensor height, so the long position must deliver
the 21.633 mm corner at a 17.2° field angle. The seed's device screen accepts
some layouts whose corner chief ray the CPU `chief` solver cannot reach: about
**4 %** of the saved seeds fail `chief --all-configs` on that field. They are
starts, and a handover confirms with `chief` before optimisation; tightening the
seed's field gate would trade seeds for that agreement.

## A campaign recipe

```sh
rayweave seed sweep --chunks 200 --draws 500000 --scramble 1 \
    --device gpu --keep 20 --out campaign < zoom-35-70.yaml
```

- One chunk per scramble; a chunk is a **re-draw over the whole box**, not a
  partition of it, and it is the unit of resume, save and clustering.
- The campaign that produced the numbers here predates `seed sweep` and used a
  shell loop with the old flat flags (`--samples`, `--top-n`, `--confirm-keep`);
  the equivalent is the command above.
- `cascade.stages: 2` spends half the samples globally and half around the best
  near-misses.
- `confirm: keep` keeps a device-scored seed whose CPU confirmation misses a
  gate (the two grids disagree at the pupil edge); the miss is recorded in
  `candidates[].cpu_reject`.
- `gates.efl.by_config` holds the short end strict and lets the long end miss;
  `gates.back_focus_by_config` keeps the free-plane long position a real camera
  layout; `gates.gap.max`/`cam.max_airspace` set how far the groups may
  separate.

## Open issues

The `seed` revision is specified in [../seed-redesign.md](../seed-redesign.md):
the sub-command split, the enforced wide-first rule and the grouped schema are
implemented; the save path (physical stop, long-position gaps as variables) and
the `select` handover document are not.

- **Handover and DLS.** The conversion from a seed to an optimisation document
  (long-position gaps as variables, `rim_gap ≥ 0.2` on both positions, EFL
  constraints) is the next stage; without it the seeds are optical starts with
  unbuildable long positions.
- **Global families.** The per-chunk clustering overcounts; a global pass over
  the saved fingerprints would give the true family count and the top families.
- **Device cam for more than six airspaces.** The kernel is generalised to
  eight, but raising its cap was measured and rejected. It keeps a converged
  answer untouched (0 iterations, 3e-7 mm), yet from the raw layout it and the
  CPU solver reach different members of the cam's solution family (1.65 mm apart
  on average, worst 4.9 mm), and the campaign's verdicts move with the branch
  (feasible 45 → 12 per 2 M draws). A motion weight large enough to pin the
  family stops the CPU converging at 1e-9, so the CPU's point is a damping-path
  artifact. Raising the cap needs a *determined* cam (extra conditions) or one
  solver on both sides, not a wider array. **Decision: the cam stays on the
  CPU.** The two solvers' points are equally valid members of the family (the
  device's passed the second pass slightly more often, 5.8 % against 4.4 %), so
  a 1–3 % share of the wall time is not worth changing the campaign's results.
- **Long-position quality.** The saved long positions carry the short
  position's shape, so their spots are poor (0.2–0.5 mm in the reference run).
  A seed score that also rewards rim and focus margins would rank the seeds
  that the DLS can actually finish.
- **Corner field reach.** The ~4 % `chief` disagreement at the long end's corner
  is a screen-versus-solver difference, not a design property.
