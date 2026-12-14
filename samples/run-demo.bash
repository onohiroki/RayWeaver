#!/bin/bash
set -euo pipefail

# =============================================================================
# run-demo.bash — end-to-end ray-tracing demo (US2645157 patent triplet)
#
# Purpose: walk through the standard pipeline `chief -> trace -> plot` plus
# spot diagrams, aberration graphs, paraxial analysis and thin-film (TMM)
# coating evaluation, all on a single input file.
#
# Pipeline steps
#   1. chief --ray-fan      : chief ray + hexagonal pupil grid per field
#                             (0/16/24 deg) -> us2645157-chief-result.yaml
#   2. graph spot           : PNG spot diagram per field (no gnuplot)
#   3. graph transverse /   : transverse (meridional/sagittal) and
#      graph longitudinal     longitudinal (focus shift) aberration graphs
#   4. trace                : ray-path tables (surface-by-surface coordinates)
#   5. paraxial             : EFL, f/#, pupils (with and without chief data)
#   6. plot                 : SVG/PNG raytrace diagram
#   7. tmm                  : AR-coating (MgF2) and dielectric-mirror
#                             reflectance via the transfer-matrix method
#
# How to read the output
#   - Spot PNGs: the tighter the point cloud, the better the imaging.
#   - Aberration PNGs: flat lines through zero = perfect correction.
#   - Trace tables: y/z of the ray at every surface.
#   - Paraxial block: check the EFL (~25 mm) and the entrance/exit pupils.
#   - TMM: AR coating rs/rp ~ 0 at 550 nm; mirror rs/rp ~ 1.
# =============================================================================

# Resolve the script's own directory so the demo runs from any CWD
# (repo root, `cd samples`, or a copied location). All data files are read
# from and all outputs are written to this directory.
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

# CLI options
CLEAN=false
while [[ $# -gt 0 ]]; do
  case "$1" in
    --clean) CLEAN=true; shift ;;
    *) echo "Unknown option: $1"; exit 1 ;;
  esac
done

YAML="$SCRIPT_DIR/us2645157.yaml"
OUTDIR="$SCRIPT_DIR"
CHIEF_RESULT="$OUTDIR/us2645157-chief-result.yaml"

# Clean-only mode: remove generated files and exit
if [ "$CLEAN" = true ]; then
  echo "=== Cleaning up generated files ==="
  rm -f "$CHIEF_RESULT"
  rm -f "$OUTDIR"/us2645157-trace-result.yaml
  rm -f "$OUTDIR"/us2645157.svg "$OUTDIR"/us2645157.png
  rm -f "$OUTDIR"/spot-*.txt "$OUTDIR"/spot-*.png
  rm -f "$OUTDIR"/aberr-*.txt "$OUTDIR"/aberr-*.png
  echo "  Removed generated files"
  exit 0
fi

# Locate the rayweave binary: an explicit RAYWEAVE env value wins, then a
# binary next to the script or one directory up (samples/ -> repo root),
# then any rayweave on PATH.
if [[ -z "${RAYWEAVE:-}" ]]; then
  for cand in "$SCRIPT_DIR/rayweave" "$SCRIPT_DIR/../rayweave"; do
    if [[ -x "$cand" ]]; then RAYWEAVE="$cand"; break; fi
  done
  RAYWEAVE="${RAYWEAVE:-$(command -v rayweave || true)}"
  if [[ -z "${RAYWEAVE:-}" ]]; then
    echo "error: rayweave binary not found; set RAYWEAVE or put rayweave on PATH" >&2
    exit 1
  fi
fi

run_trace() {
  local input=$1 idx=$2
  echo "=== Trace: ray paths through surfaces ==="
  echo
  echo "| s | x (mm) | y (mm) | z (mm) |"
  echo "|---|--------|--------|--------|"
  $RAYWEAVE trace < "$input" \
    | $RAYWEAVE query --each "results[$idx].surfaces[]:surface_id,position[0],position[1],position[2]" \
        --printf '| %d | %.4f | %.4f | %.4f |'
  echo
}

# 1. Chief ray computation and grid data extraction
echo "=== Chief ray computation (with ray fan) ==="
$RAYWEAVE chief --ray-fan < "$YAML" > "$CHIEF_RESULT"

# 2. Spot diagrams (rayweave graph spot; no gnuplot required)
for entry in "0:00" "1:f16" "2:f24"; do
  idx="${entry%%:*}"
  label="${entry#*:}"
  $RAYWEAVE graph spot --fields "$idx" -o "$OUTDIR/spot-${label}.png" \
    < "$CHIEF_RESULT" > /dev/null
  echo "Written: $OUTDIR/spot-${label}.png"
done

echo

# 2b. Aberration graphs: transverse (横収差) + longitudinal (縦収差)
#     The graph commands draw all fields (sorted largest field first) and
#     read the ray fan already present in the chief result.
$RAYWEAVE graph transverse -o "$OUTDIR/aberr-transverse.png" \
  < "$CHIEF_RESULT" > /dev/null
echo "Written: $OUTDIR/aberr-transverse.png"
$RAYWEAVE graph longitudinal -o "$OUTDIR/aberr-longitudinal.png" \
  < "$CHIEF_RESULT" > /dev/null
echo "Written: $OUTDIR/aberr-longitudinal.png"

echo

# 3. Trace chief ray paths
echo "=== Trace (post-chief) ==="
run_trace "$CHIEF_RESULT" 0
run_trace "$CHIEF_RESULT" 1
run_trace "$CHIEF_RESULT" 2

echo "=== Paraxial analysis ==="
echo 'without chief data:'
$RAYWEAVE paraxial < "$YAML" | $RAYWEAVE query --yaml paraxial_result
echo 'with chief data:'
$RAYWEAVE paraxial < "$CHIEF_RESULT" | $RAYWEAVE query --yaml paraxial_result

echo
echo "=== Raytrace diagram (SVG + PNG) ==="
$RAYWEAVE chief --clear-aperture --ray-fan < "$YAML" \
  | $RAYWEAVE plot -o "$OUTDIR/us2645157.png" \
  | $RAYWEAVE plot -o "$OUTDIR/us2645157.svg" \
  | $RAYWEAVE chief --marginal-rays --ray-fan \
  | $RAYWEAVE trace > "$OUTDIR/us2645157-trace-result.yaml"
echo "Written: $OUTDIR/us2645157.svg and $OUTDIR/us2645157.png"

echo
echo "=== TMM: single-layer AR coating (MgF2 on N-SK16, lambda=550nm) ==="
AR=$($RAYWEAVE tmm < "$OUTDIR/ar-coating.yaml")
echo "rs=$($RAYWEAVE query -r rs <<< "$AR")  rp=$($RAYWEAVE query -r rp <<< "$AR")"

echo
echo "=== TMM: 9-layer dielectric mirror (SiO2/TiO2 on glass) ==="
MIRROR=$($RAYWEAVE tmm < "$OUTDIR/dielectric-mirror.yaml")
echo "rs=$($RAYWEAVE query -r rs <<< "$MIRROR")  rp=$($RAYWEAVE query -r rp <<< "$MIRROR")"
