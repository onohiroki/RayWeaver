# WebGPU merit tracing — execution device

`optimize`, `escape` and `pso` can evaluate the merit function's ray tracing
on a GPU through WebGPU, in addition to the reference CPU path. The device is a
**compute accelerator for exploration**, never a replacement for the reference
result: clean and final solves stay on the CPU in float64.

## Why exploration only

The GPU kernel works in float32. That is enough to rank candidates and follow a
merit landscape, but it is not accurate enough to be the result:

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
default as well (measured performance, not principle, decides it — see below).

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
| `escape` | `cpu` | exploration phase when `--device` = `auto` or `gpu` asks for it |
| `pso` | `auto` | swarm exploration phase (measured faster than the CPU at the default swarm) |

`pso` defaults to `auto` because its swarm evaluates many independent particles
per generation, so the coalesced batch is large even at the default swarm size
and ray count. `escape` and `optimize` stay on `cpu` by default: a DLS only has
`jacobian_workers` columns in flight, so the fixed dispatch cost is not
amortised at the default 128-256 rays. The device is **opt-in** where the
measured end-to-end result on this class of machine does not justify it (see [Measured performance](#measured-performance)).
`--device auto` picks a hardware adapter when one exists and falls back to the
CPU when there is none, so a document that never mentions `device` keeps
working on a machine without a GPU. `--device gpu` never silently uses the CPU result: if no
usable adapter exists the run stops with an error, so an intended acceleration
cannot be mistaken for a slow solve. `gpu-list` is the way to see what `auto`
would pick.

## What the GPU kernel supports

The GPU ray-trace kernel is a sequential on-axis tracer. It supports:

- spherical and flat surfaces (`sphere`, a zero curvature, `image`);
- conic surfaces and polynomial aspheres (`asphere_polynomial` with A4, A6, …),
  including the conic constant;
- refraction and the usual aperture / auto-aperture checks;
- the eight-ray beam-footprint set that sizes an `auto_aperture` surface.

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

That batch is then **coalesced across callers**. The DLS evaluates its Jacobian
columns concurrently and `escape` runs one optimizer per worker, so at any
instant several evaluations want a grid batch. A per-device scheduler collects
the requests that are in flight, traces them as one dispatch, and splits the
result back per caller. Requests that arrive while a dispatch is running queue
for the next one; a 50 µs grace window lets the first burst of a sweep gather.
This is what turns a sweep's several small batches into one large dispatch:

| Submission (10 requests × 4 grids, 128 rays) | Wall |
|---|---|
| one request at a time | 5.3 ms |
| all requests concurrently (coalesced) | **1.1 ms** |

PSO goes one step further: its swarm evaluates the whole generation as **one
explicit batch**. The model's `EvaluateMeritBatch` applies every particle's
variables, collects all of their grid work, traces it in one submission and
scores it, so the batch does not depend on the scheduler's grace window at all.
A generation that is larger than the per-dispatch ray budget (200k rays) is
split into a few submissions; the requests still travel together.

The shader and compute pipeline are created once per device, and the buffers are
kept per surface count and grown to the largest batch seen, so a run does not
rebuild them as the coalesced batch size changes. None of this changes the
arithmetic: each ray is still traced independently and written to its own slot.

## Measured performance

Numbers from an Apple M4 (10-core CPU, integrated 10-core GPU, Metal 4), a real
`escape` run with 4 fields and 6 variables.

Rays decide the fixed-cost share (4 cycles, 8 workers):

| Rays | CPU | `--device auto` (coalesced) |
|---|---|---|
| 256 | ≈8–10 s | ≈10–11 s |
| 512 | 27–34 s | **15–16 s** |

Workers decide how much of the device the CPU can bring to bear (2 cycles,
256 rays; absolute times are from a busier host than the table above, so read
the ratios, not the seconds):

| Workers | CPU | `--device auto` | GPU advantage |
|---|---|---|---|
| 8 | 14.6–15.9 s | 14.0–15.1 s | ≈1.05× |
| 16 | 32.5–36.0 s | 28.0–28.4 s | ≈1.2× |
| 32 | 65.5–71.3 s | 46.3–48.2 s | ≈1.45× |

PSO is the exception. Its generation evaluates `swarm_size` particles in
parallel per worker, so the coalesced batch is large even at 128 rays. Measured
on the same M4 (4 cycles, 20 iterations, 30 particles):

| Workers | Rays | CPU | `--device auto` | GPU advantage |
|---|---|---|---|---|
| 4 | 128 | 4.6 s | 3.3 s | ≈1.4× |
| 8 | 128 | 8.0 s | 5.4 s | ≈1.5× |
| 8 | 256 | 20.1 s | 14.9 s | ≈1.35× |
| 8 | 512 | 36.7 s | 26.7 s | ≈1.4× |
| 8 (auto aperture) | 256 | 25.6 s | 13.4 s | ≈1.9× |

The crossover is the point. A GPU dispatch pays a fixed cost of roughly
250–300 µs (command submission plus the blocking read-back); a 128-ray CPU grid
is about 220–330 µs. At 256 rays with few workers the coalesced batch still
spends enough of its time in that fixed cost, and the CPU — which already
parallelises grid traces across cores with `gridWorkers` and bounds them with
`gridTraceSem` — wins or ties.

More workers change that balance in the GPU's favour. Every extra worker adds
another evaluation stream, so the coalesced batch grows while the CPU has to
share the same cores, semaphore and heap; the GPU offloads the traces and
degrades more slowly. Past the core count both get slower, so raising workers
is not free — but if a run does raise them, the GPU is the one that scales.
At 512 rays the per-ray throughput dominates and the device is roughly 1.5–2×
faster even with 8 workers.

Systems with `auto_aperture` surfaces get an extra win. Sizing one needs the
beam's per-surface footprint, which the CPU measures with eight extra rays per
field and wavelength. The GPU kernel already returns each ray's radial height at
every surface, so during exploration those eight-ray sets are traced as a batch
— coalesced across workers like the merit grids — instead of the CPU extent
trace. The CPU still sizes apertures in the glass and clean phases, where the
reference float64 path runs. Measured at 256 rays with five auto-aperture
surfaces: CPU 15–22 s, GPU 8–13 s; at 512 rays: CPU 24 s, GPU 14 s.

So the device is **opt-in**: the default is `cpu` for every command, and
`--device auto` / `--device gpu` selects it when the ray count is high (or the
CPU is weaker, the GPU discrete, and the submission cost lower). The measured
numbers, not a principle, set the default.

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
