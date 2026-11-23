#!/bin/sh
# seed-zoom-35-70-campaign.sh — bounded-budget campaign for the 35-70 six-element zoom.
#
# The seed evaluates on the device by default (`device: auto`), so a phase takes
# seconds rather than minutes; set optimization.seed.device in the document (or
# run with --device cpu) to reproduce the CPU-path numbers.
#
# The calibration showed that a sign-free curvature box sampled over the whole
# box (space bounds) finds the ballpark 7x more often than the sign-fixed box,
# and that the family it finds is a different structure (++--++ instead of the
# base design's +-++-+). This campaign measures that setting at scale:
#
#   phase 1  100k draws x 12 scrambles      yield stability and family census
#   phase 2  100k draws x 4 box variants    curvature half-width / thickness cap
#   phase 3  1M draws x 2 scrambles         deep census with the base setting
#
# Each run writes its pipeline document and its stderr log, and appends one CSV
# row so a finished campaign reads as a table. Nothing is written outside
# $OUT (samples/seed-zoom-35-70-campaign by default, removed by --clean).
set -eu

SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
# The bench fixture carries the campaign's sign-free box, the 12 mm off-axis
# field and no cascade; the shipped 35-70 document's 21.633 mm field is beyond
# the sampled element radii and would yield nothing.
BASE="$SCRIPT_DIR/seed-zoom-35-70-6e-bench.yaml"
OUT=${OUT:-$SCRIPT_DIR/seed-zoom-35-70-campaign}
CSV="$OUT/campaign.csv"

PHASES=${PHASES:-"1 2 3"}
P1_RUNS=${P1_RUNS:-16}
P1_SAMPLES=${P1_SAMPLES:-100000}
P2_SAMPLES=${P2_SAMPLES:-100000}
P3_SAMPLES=${P3_SAMPLES:-1000000}

usage() {
	echo "usage: $0 [--clean]" >&2
	echo "  --clean  remove $OUT and exit" >&2
	echo "  env: PHASES=\"1 2 3\", P1_RUNS, P1_SAMPLES, P2_SAMPLES, P3_SAMPLES, OUT" >&2
}

CLEAN=0
while [ $# -gt 0 ]; do
	case "$1" in
	--clean) CLEAN=1; shift ;;
	-h | --help) usage; exit 0 ;;
	*) usage; exit 2 ;;
	esac
done

if [ "$CLEAN" = 1 ]; then
	rm -rf "$OUT"
	echo "removed $OUT"
	exit 0
fi

RAYWEAVE=${RAYWEAVE:-}
if [ -z "$RAYWEAVE" ]; then
	for cand in "$SCRIPT_DIR/rayweave" "$SCRIPT_DIR/../rayweave"; do
		if [ -x "$cand" ]; then RAYWEAVE=$cand; break; fi
	done
fi
RAYWEAVE=${RAYWEAVE:-rayweave}
if ! command -v "$RAYWEAVE" >/dev/null 2>&1 && [ ! -x "$RAYWEAVE" ]; then
	echo "no rayweave binary (set RAYWEAVE)" >&2
	exit 1
fi

mkdir -p "$OUT"
echo "run,samples,scramble,space,feasible,geometry,paraxial,rays,clusters,best_score,pattern,seconds" >"$CSV"

# make_input writes the campaign document: every curvature takes both signs,
# the search is a single global draw (no cascade), and the thickness ceiling is
# a parameter because it fences the element power.
make_input() ( # $1 out, $2 curvature half-width, $3 thickness max
	out=$1 half=$2 tmax=$3
	set --
	i=0
	while [ $i -lt 12 ]; do
		set -- "$@" --edit "optimization.shared_variables[$i].min = -$half" \
			--edit "optimization.shared_variables[$i].max = $half"
		i=$((i + 1))
	done
	i=0
	while [ $i -lt 6 ]; do
		set -- "$@" --edit "optimization.shared_variables[$((12 + i))].max = $tmax"
		i=$((i + 1))
	done
	# The campaign measures the plain draw: the cascade and the gate descent
	# are off, so a run's yield is the box's own yield and its cost is the
	# sampler's cost (the calibration showed the descent adds little at this
	# hit rate and costs minutes per run).
	set -- "$@" --edit "del optimization.seed.cascade"
	"$RAYWEAVE" query --yaml "$@" '.' <"$BASE" >"$out"
)

# run_seed draws one run and appends its summary to the CSV.
run_seed() { # $1 name, $2 input, $3 samples, $4 scramble
	name=$1 input=$2 samples=$3 scramble=$4
	start=$(date +%s)
	"$RAYWEAVE" seed --samples "$samples" --scramble "$scramble" --space bounds \
		--thickness-repair --verbose <"$input" >"$OUT/$name.yaml" 2>"$OUT/$name.err" || true
	secs=$(($(date +%s) - start))
	# The device path finishes a 100k run in ~2 s and a small smoke run in well
	# under one; an integer 0 would read as "unmeasured".
	[ "$secs" -eq 0 ] && secs="<1"

	log="$OUT/$name.err"
	feasible=$(sed -n 's/.*feasible \([0-9]*\) (.*/\1/p' "$log" | tail -1)
	funnel=$(sed -n 's/.*funnel geometry \([0-9]*\) paraxial \([0-9]*\) rays \([0-9]*\).*/\1 \2 \3/p' "$log" | tail -1)
	geom=$(echo "$funnel" | cut -d' ' -f1)
	para=$(echo "$funnel" | cut -d' ' -f2)
	rays=$(echo "$funnel" | cut -d' ' -f3)
	clusters=$(sed -n 's/.*seed: \([0-9]*\) clusters.*/\1/p' "$log" | tail -1)
	best=$(sed -n 's/.*best score \([0-9.eE+-]*\) cluster.*/\1/p' "$log" | tail -1)
	pattern=$(sed -n 's/.*best score .* pattern \([-+]*\)$/\1/p' "$log" | tail -1)
	echo "$name,$samples,$scramble,bounds,${feasible:-0},${geom:-0},${para:-0},${rays:-0},${clusters:-0},${best:-},${pattern:-},$secs" >>"$CSV"

	echo "$name: feasible=${feasible:-0} paraxial=${para:-0} clusters=${clusters:-0} best=${best:-} ${secs}s" >&2
}

base_input="$OUT/base-signfree.yaml"
make_input "$base_input" 0.06 15

case " $PHASES " in
*" 1 "*)
	echo "phase 1: $P1_RUNS x $P1_SAMPLES" >&2
	i=1
	while [ "$i" -le "$P1_RUNS" ]; do
		run_seed "p1-s$i" "$base_input" "$P1_SAMPLES" "$i"
		i=$((i + 1))
	done
	;;
esac

case " $PHASES " in
*" 2 "*)
	echo "phase 2: box variants x $P2_SAMPLES" >&2
	for spec in "0.04 15" "0.08 15" "0.06 10" "0.06 20"; do
		half=$(echo "$spec" | cut -d' ' -f1)
		tmax=$(echo "$spec" | cut -d' ' -f2)
		input="$OUT/box-${half}-t${tmax}.yaml"
		make_input "$input" "$half" "$tmax"
		run_seed "p2-c${half}-t${tmax}" "$input" "$P2_SAMPLES" 1
	done
	;;
esac

case " $PHASES " in
*" 3 "*)
	echo "phase 3: 2 x $P3_SAMPLES" >&2
	for scramble in 21 22; do
		run_seed "p3-s$scramble" "$base_input" "$P3_SAMPLES" "$scramble"
	done
	;;
esac

echo "campaign done: $CSV" >&2
