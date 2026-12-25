# `rayweave analysis spot` — per-field, per-wavelength spot data

Computes the pupil-grid spot diagram of every selected field at every requested
wavelength and appends a canonical `spot` entry to `analysis_results`. It is the data
stage behind [`graph spot`](graph.md); `graph spot` also computes the section
itself when it is missing, but this command is useful when the points must be
stored, queried or reused.

```
rayweave analysis spot [options] < lens.yaml > spot-result.yaml
```

## Options

| Flag | Description |
|---|---|
| `--config ID` | select a config by id |
| `--fields "0,1"` | field indexes to sample (default: all fields; duplicates dropped) |
| `--wavelengths "0.00058756,0.00048613"` | explicit wavelengths in mm (overrides the set; no weights) |
| `--wavelength-set design\|spectral\|custom` | resolved wavelength set (default: `chief.wavelength_set`, else the config design table, else the reference) |
| `--num-rays N` | pupil-grid rays per field (default: `chief.num_rays`, else 512) |
| `--glass-dir DIR` | AGF glass catalog directory |
| `--glass-file FILE` | AGF glass catalog file (repeatable) |
| `--id NAME` | analysis result id (default: `spot`) |
| `--field-samples N` | sample N equally spaced field angles from 0 to the maximum selected angle |
| `--wl MM` | reference wavelength in mm |
| `--chief-ray NAME` | chief-ray definition for the spot grid |

`design` uses `configs[].wavelengths` with their weights; `spectral` uses the
document spectrum; `custom` uses `chief.wavelengths`.

## Output

```yaml
analysis_results:
  - id: spot
    kind: spot
    spot:
      reference_wavelength: 0.00058756
      weights_specified: true
      fields:
        - field_index: 1
          field_angle: 10
          image_height: [0, 8.9, 0]        # chief-ray image point, mm
          paraxial_image: [0, 8.7688, 0]   # Gaussian ideal image point, mm
          stop_chief_image: [0, 8.901, 0]  # stop-centre chief-ray image point, mm
          wavelengths:
            - value: 0.00058756
              label: d
              weight: 0.285714
              spot_stats:
                centroid: [0, 8.9, 0]
                rms_x: 0.001
                # ... full SpotStats
              points:
                - {x: 0.0089, y: 8.9}
                # absolute image-plane coordinates, mm
```

- `weights_specified` records whether the document actually assigned
  wavelength weights. If false, `graph spot` centres on the reference
  wavelength (else the d-line) rather than the weight mean.
- `image_height` is the chief-ray image point at the reference wavelength; the
  spot graph orders its panels by the largest image height first.
- `stop_chief_image` is the reference-wavelength image point of the chief ray
  defined as passing through the centre of the current aperture stop
  (independent of `chief.chief_ray_definition` / vignetting decenter). Stored
  results from before this field existed omit it until `analysis spot` is re-run.
- `paraxial_image` is the Gaussian ideal image point at the reference
  wavelength:
  - angle fields, and image-height fields via the solved field angle:
    `EFL × tan(angle)`;
  - finite object-height fields: `magnification × object_height`;
  - along `fields[].direction` (default `[0, 1]`).
- `points` are absolute image coordinates; the consumer subtracts its chosen
  centroid. Points that failed to reach the reference surface are omitted.

## Centroid rule used by `graph spot`

1. If `weights_specified` is true: weight-mean of the per-wavelength
   `spot_stats.centroid`.
2. Else the reference wavelength's centroid.
3. Else the d-line centroid (587.56 nm or label `d` / `d-line`).
4. Else the first wavelength's centroid.

The chosen centroid is the panel origin. When several wavelengths are drawn,
points are painted short-to-long with the reference wavelength last (front), so
overlapping spots put the short wavelengths in the back, the long wavelengths
in front, and the reference wavelength on top. The Gaussian `paraxial_image` is
marked with light dotted crosshairs, the stop-centre chief ray
(`stop_chief_image`) with thin solid light-grey crosshairs, and the centroid
(origin) with darker solid crosshairs.

## Examples

```sh
# all design wavelengths
rayweave analysis spot --wavelength-set design < lens.yaml > spot-result.yaml
rayweave spot-result.yaml | rayweave graph spot -o spot.svg

# a single field, four wavelengths, stored
rayweave analysis spot --fields 1 --wavelengths 0.00058756,0.00048613,0.00065627,0.00043583 \
  < lens.yaml | rayweave graph spot -o field1.svg

# graph computes the section itself when it is absent
rayweave graph spot -o spot.png < lens.yaml
```

`clean` removes the spot entry with the other computed sections.
