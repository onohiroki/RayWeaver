#!/bin/bash
set -euo pipefail

# =============================================================================
# seed-demo.bash — Sobol sampling + element-power clustering
#
# Purpose: show `rayweave seed` as an initial-solution search. The US2645157
# triplet's four curvatures are sampled with a Sobol sequence, repaired by the
# paraxial back-focus solve, gated on the 25 mm EFL target/throughput, scored on
# the chief grid, and clustered by the element paraxial powers with HDBSCAN.
#
# Steps
#   1. seed --verbose --save : sample, gate, score, cluster, keep the best seed
#                              of every family (saved as seed-demo-seedN.yaml)
#   2. query                 : funnel, family and seed tables
#   3. zoom / optimize       : optional next steps (not run here)
#
# How to read the result
#   - funnel: how many of the 8000 samples pass geometry / first order /
#     throughput. Most are rejected by the EFL gate — that is the box, not the
#     sampler, and the loop to fix is a narrower variable range.
#   - families: two first-order families are found; each candidate lines up with
#     the family it belongs to. The scores are pre-optimization: the kept seeds
#     are starts for optimize/escape, not converged designs.
# =============================================================================

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

CLEAN=false
while [[ $# -gt 0 ]]; do
  case "$1" in
    --clean) CLEAN=true; shift ;;
    *) echo "Unknown option: $1"; exit 1 ;;
  esac
done

INPUT="$SCRIPT_DIR/seed-demo.yaml"
RESULT="$SCRIPT_DIR/seed-demo-result.yaml"
SUMMARY="$SCRIPT_DIR/seed-demo-summary.txt"
SAVE_STEM="$SCRIPT_DIR/seed-demo-seed"

if [ "$CLEAN" = true ]; then
  echo "=== Cleaning up generated files ==="
  rm -f "$RESULT" "$SUMMARY"
  rm -f "$SAVE_STEM"*.yaml
  echo "  Removed: $RESULT, $SUMMARY, $(basename "$SAVE_STEM")*.yaml"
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

echo "=== rayweave seed ==="
echo "input: $INPUT"
echo

"$RAYWEAVE" seed --verbose --save "$SAVE_STEM" < "$INPUT" > "$RESULT"

sampled=$("$RAYWEAVE" query -r seed_result.sampled < "$RESULT")
feasible=$("$RAYWEAVE" query -r seed_result.feasible < "$RESULT")
kept=$("$RAYWEAVE" query -r seed_result.kept < "$RESULT")
best=$("$RAYWEAVE" query -r seed_result.candidates[0].sample_index < "$RESULT")
families=$("$RAYWEAVE" query --len seed_result.clusters < "$RESULT")
noise=$("$RAYWEAVE" query -r seed_result.noise < "$RESULT")

{
  echo "--- search ---"
  echo "sampled $sampled   feasible $feasible   kept $kept   best sample $best"
  echo "families $families   noise $noise"
  echo
  echo "--- gates (samples that passed each stage) ---"
  echo "geometry  $("$RAYWEAVE" query -r seed_result.funnel.geometry < "$RESULT")"
  echo "paraxial  $("$RAYWEAVE" query -r seed_result.funnel.paraxial < "$RESULT")"
  echo "throughput $("$RAYWEAVE" query -r seed_result.funnel.throughput < "$RESULT")"
  echo "feasible  $("$RAYWEAVE" query -r seed_result.funnel.feasible < "$RESULT")"
  echo
  echo "--- families (wide-config element-power fingerprints) ---"
  "$RAYWEAVE" query --each 'seed_result.clusters[]:id,size,best_score,pattern,spread' \
    --printf '  family %d: %4d candidates  best=%.6g  pattern=%s  spread=%.3f' < "$RESULT"
  echo
  echo "--- kept seeds (sorted by score) ---"
  "$RAYWEAVE" query --each 'seed_result.candidates[]:index,sample_index,cluster,score,power_pattern' \
    --printf '  seed %2d: sample %5d  family %2d  score=%.6g  %s' < "$RESULT"
  echo
  echo "--- next steps ---"
  echo "  rayweave optimize < seed-demo-seed0.yaml > opt0.yaml"
  echo "  rayweave zoom     < seed-demo-seed0.yaml"
} | tee "$SUMMARY"

echo
echo "Wrote: $RESULT"
echo "Wrote: $SUMMARY"
echo "Saved: $(basename "$SAVE_STEM")0.yaml .. $(basename "$SAVE_STEM")$((kept - 1)).yaml"
