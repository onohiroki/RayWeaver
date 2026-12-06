# WebGPU merit tracing — execution device

`optimize`, `escape` and `pso` can evaluate the merit function's ray tracing
on a GPU through WebGPU, in addition to the reference CPU path. The device is a
**compute accelerator for exploration**, never a replacement for the reference
result: clean and final solves stay on the CPU in float64.

## Why exploration only

The GPU kernel works in float32. That is enough to rank candidates and follow a
merit landscape, and it is much faster on a wide Jacobian or a large swarm, but
it is not accurate enough to be the result:

- an asphere intersection solved by Newton iteration on the CPU targets a
  `1e-12` residual; float32 cannot represent that, so a GPU-traced ray can
  differ in the last digits;
- a Huygens/PSF or wavefront-phased merit accumulates phases that a 32-bit
  mantissa cannot carry through thousands of samples.

So the policy is split by phase. In `escape` and `pso` the classic cycle has
three phases — **exploration**, **glass**, **clean** — and only the exploration
phase may use the GPU. The glass phase (float64 colour merit, power-preserving
curvatures) and the clean DLS always run on the CPU, so the minimum that is
recorded, saved and written to the document is a CPU float64 result. In
`optimize` the whole DLS is a single solve, so the GPU is opt-in and off by
default.

## Selecting the device

Input YAML:

```yaml
optimization:
  device:
    mode: auto            # auto | gpu | cpu | software
    allow_software: false # let auto fall back to a software adapter
    adapter: ""           # adapter index, or a name/vendor substring
```

CLI (wins over YAML, and only flags actually given are written back):

| Flag | Meaning |
|---|---|
| `--device MODE` | `auto`, `gpu`, `cpu`, `software` |
| `--gpu-adapter S` | adapter index or name/vendor substring |
| `--allow-software` | allow `auto` to use a software backend |
| `--gpu-list` | print the WebGPU adapters and exit |

Defaults:

| Command | Default | GPU scope |
|---|---|---|
| `optimize` | `cpu` | whole solve when `--device` asks for it |
| `escape` | `auto` | exploration phase only |
| `pso` | `auto` | swarm exploration phase only |

`auto` picks a hardware adapter when one exists and falls back to the CPU when
there is none, so a document that never mentions `device` keeps working on a
machine without a GPU. `--device gpu` never silently uses the CPU result: if no
usable adapter exists the run stops with an error, so an intended acceleration
cannot be mistaken for a slow solve. `gpu-list` is the way to see what `auto`
would pick.

## What the GPU kernel supports

The GPU ray-trace kernel is a sequential on-axis tracer. It supports:

- spherical and flat surfaces (`sphere`, a zero curvature, `image`);
- conic surfaces and polynomial aspheres (`asphere_polynomial` with A4, A6, …),
  including the conic constant;
- refraction and the usual aperture / auto-aperture checks.

It deliberately leaves these on the CPU (the evaluator checks the prescription
first and falls back automatically):

- any decentre or tilt (`decenter`), which needs a full local frame;
- mirrors (`reflect`), Zernike aspheres and phase-Fresnel surfaces;
- coated surfaces (the coating changes the intensity model);
- surface types beyond the list above.

A fallback is per trace, not per run: a prescription the kernel cannot represent
is traced on the CPU for that evaluation while the rest of the run is unchanged.
Because the exploration phase never produces the final answer, a fallback only
costs speed, not correctness.

## How a batch runs

The exploration merit is not traced one grid at a time. One merit evaluation
schedules a handful of grids (every field and wavelength of the active terms),
and the evaluator prepares all of them and traces them in **one compute
dispatch**: the surfaces of each grid and its launched rays are packed as one
batch, a per-ray system index selects the right prescription, and a single
read-back returns every ray's image point and per-surface height.

The shader, pipeline layout and compute pipeline are created once per device,
and the buffers are reused per batch shape. That matters: building a shader and
a full buffer set per grid costs more than the CPU trace of a 128-ray grid, so a
per-grid dispatch would be *slower* than the CPU. Batching and caching are what
make the device worth using at all; they do not change the arithmetic, because
each ray is still traced independently and written to its own slot.

## Determinism

Determinism is still a contract. The kernel has no atomics and no accumulation
order that depends on the workgroup size: every ray is traced independently and
written to its own output slot. For a given adapter, driver and input the GPU
result is reproducible; a different adapter may differ in the last float32
digits, which is why the GPU is confined to exploration and never to the
recorded minimum.

## See also

- [optimize.md](optimize.md) — DLS options and the `optimization` section
- [escape.md](escape.md) — the exploration → glass → clean cycle
- [pso.md](pso.md) — the swarm exploration phase
- [methods/ray-tracing.md](methods/ray-tracing.md) — the CPU reference tracer the kernel mirrors
