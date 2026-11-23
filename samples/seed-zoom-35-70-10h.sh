#!/bin/sh
# seed-zoom-35-70-10h.sh — spend a wall-clock budget on the 21.633 mm 35-70 zoom.
#
# The image height is the document's own 21.633 mm and is not touched. The run
# applies the campaign's search box (every curvature in +-0.06, thickness at
# most 15 mm) and removes the cascade, so each run is one global Sobol draw of
# RUN_SAMPLES vectors. The device only: no CPU path is run.
#
# Outputs, all under OUT (printed at the start and in summary.txt at the end):
#   campaign.csv      one row per run (samples, feasible, funnel, families, ...)
#   campaign.log      this script's progress lines
#   input.yaml        the derived search document (the shipped field, untouched)
#   runs/<name>.yaml  the run's pipeline document (stdout)
#   runs/<name>.err   the run's stderr log (funnel, families, best score)
#   best/<name>/      seeds saved by a run that improved the global best
#   summary.txt       totals, written when the budget is spent or on SIGTERM
set -eu

SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
BASE=${BASE:-$SCRIPT_DIR/seed-zoom-35-70-6e.yaml}
STAMP=$(date +%Y%m%d-%H%M%S)
OUT=${OUT:-$SCRIPT_DIR/seed-zoom-35-70-campaign/10h-$STAMP}
HOURS=${HOURS:-10}
RUN_SAMPLES=${RUN_SAMPLES:-4000000}
SCRAMBLE_START=${SCRAMBLE_START:-1}
CSV="$OUT/campaign.csv"
LOG="$OUT/campaign.log"
INPUT="$OUT/input.yaml"

usage() {
	echo "usage: $0 [--clean]" >&2
	echo "  --clean  remove \$OUT (set OUT to name the directory) and exit" >&2
	echo "  env: OUT, BASE, HOURS, RUN_SAMPLES, SCRAMBLE_START, RAYWEAVE" >&2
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

mkdir -p "$OUT/runs" "$OUT/best"
printf '%s\n' "$$" >"$OUT/driver.pid"
: >"$CSV"
printf 'run,start_epoch,seconds,samples,scramble,feasible,geometry,paraxial,rays,clusters,best_score,pattern,samples_per_s,adapter\n' >"$CSV"

say() { printf '%s\n' "$*" | tee -a "$LOG"; }

# The derived search document: the campaign's box and thickness cap, the
# cascade removed, the field (21.633 mm) and everything else untouched.
set -- --edit 'del optimization.seed.cascade'
i=0
while [ "$i" -lt 12 ]; do
	set -- "$@" --edit "optimization.shared_variables[$i].min = -0.06" \
		--edit "optimization.shared_variables[$i].max = 0.06"
	i=$((i + 1))
done
i=0
while [ "$i" -lt 6 ]; do
	set -- "$@" --edit "optimization.shared_variables[$((12 + i))].max = 15"
	i=$((i + 1))
done
"$RAYWEAVE" query --yaml "$@" '.' <"$BASE" >"$INPUT"

BUDGET=$(awk -v h="$HOURS" 'BEGIN { printf "%d", h * 3600 }')
START=$(date +%s)
runs=0
total=0
total_feasible=0
gbest=""
est=90

say "seed 35-70 campaign (21.633 mm fixed, device only)"
say "  document : $BASE"
say "  derived  : $INPUT"
say "  output   : $OUT"
say "  csv      : $CSV"
say "  log      : $LOG"
say "  budget   : $HOURS h ($BUDGET s), $RUN_SAMPLES samples/run, scrambles from $SCRAMBLE_START"
say "  stop     : kill -TERM \$(cat $OUT/driver.pid)  (the trap writes summary.txt)"

summary() {
	now=$(date +%s)
	{
		echo "seed 35-70 campaign (21.633 mm fixed, device only) — finished"
		echo "  runs        : $runs"
		echo "  samples     : $total"
		echo "  feasible    : $total_feasible"
		echo "  elapsed     : $(($(date +%s) - START)) s"
		echo "  best score  : ${gbest:-none}"
		echo "  output      : $OUT"
		echo "  csv         : $CSV"
		echo "  runs dir    : $OUT/runs"
		echo "  best seeds  : $OUT/best"
		echo "  driver pid  : $(cat "$OUT/driver.pid" 2>/dev/null || echo "")"
		echo "  this summary: $OUT/summary.txt"
	} >"$OUT/summary.txt"
	cat "$OUT/summary.txt" | tee -a "$LOG"
}
trap 'summary; exit 0' TERM INT

while :; do
	now=$(date +%s)
	elapsed=$((now - START))
	if [ "$runs" -gt 0 ] && [ $((elapsed + est)) -gt "$BUDGET" ]; then
		break
	fi
	runs=$((runs + 1))
	scramble=$((SCRAMBLE_START + runs - 1))
	name=$(printf 'r%04d-s%04d' "$runs" "$scramble")
	mkdir -p "$OUT/best/$name"

	start=$(date +%s)
	"$RAYWEAVE" seed --samples "$RUN_SAMPLES" --scramble "$scramble" --space bounds \
		--thickness-repair --device gpu --verbose \
		--save "$OUT/best/$name/seed" \
		<"$INPUT" >"$OUT/runs/$name.yaml" 2>"$OUT/runs/$name.err" || true
	secs=$(($(date +%s) - start))
	[ "$secs" -le 0 ] && secs=1
	est=$secs

	log="$OUT/runs/$name.err"
	feasible=$(sed -n 's/.*feasible \([0-9]*\) (.*/\1/p' "$log" | tail -1)
	funnel=$(sed -n 's/.*funnel geometry \([0-9]*\) paraxial \([0-9]*\) rays \([0-9]*\).*/\1 \2 \3/p' "$log" | tail -1)
	geom=${funnel%% *}
	rest=${funnel#* }
	para=${rest%% *}
	rays=${rest#* }
	clusters=$(sed -n 's/.*seed: \([0-9]*\) clusters.*/\1/p' "$log" | tail -1)
	best=$(sed -n 's/.*best score \([0-9.eE+-]*\) cluster.*/\1/p' "$log" | tail -1)
	pattern=$(sed -n 's/.*best score .* pattern \([-+]*\)$/\1/p' "$log" | tail -1)
	rate=$(awk -v n="$RUN_SAMPLES" -v t="$secs" 'BEGIN { printf "%d", n / t }')
	adapter=$(sed -n 's/^ *adapter: //p' "$OUT/runs/$name.yaml" | head -1 | sed 's/ (.*//')

	total=$((total + RUN_SAMPLES))
	total_feasible=$((total_feasible + ${feasible:-0}))

	improved=0
	if [ -n "$best" ]; then
		if [ -z "$gbest" ] || awk -v a="$best" -v b="$gbest" 'BEGIN { exit !(a < b) }'; then
			gbest=$best
			improved=1
		fi
	fi
	if [ "$improved" -eq 0 ]; then
		rm -rf "$OUT/best/$name"
	fi

	printf '%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s\n' \
		"$name" "$start" "$secs" "$RUN_SAMPLES" "$scramble" \
		"${feasible:-0}" "${geom:-0}" "${para:-0}" "${rays:-0}" \
		"${clusters:-0}" "${best:-}" "${pattern:-}" "$rate" "${adapter:-}" >>"$CSV"
	say "$name: feasible=${feasible:-0} rays=${rays:-0} paraxial=${para:-0} clusters=${clusters:-0} best=${best:-} ${secs}s (${rate}/s)"
done

summary
