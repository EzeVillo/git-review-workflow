#!/bin/sh
set -eu

# Runs one shard of the Bats suite: several files at once, because a runner has
# more than one core and the number of runners is what is scarce. Keep argv
# short on Windows, preserve each selected file's hooks, and never eval test
# names. Finish the other files even when one reports a failure.

# xargs starts this same script once per manifest row.
if [ "${1:-}" = --row ]; then
	scratch=$2
	row=$3
	tab=$(printf '\t')
	sed -n "${row}p" "$scratch/manifest" >"$scratch/$row.row"
	IFS="$tab" read -r file filter expected <"$scratch/$row.row"
	printf 'start   %s (%s)\n' "$file" "$row"
	started=$(date +%s)
	failed=0
	{
		printf 'CI file: %s; filter: %s\n' "$file" "$filter"
		# Tests get EOF, never a stream that this script is still reading.
		bats --formatter tap --timing --print-output-on-failure --filter "$filter" "$file" </dev/null
	} >"$scratch/$row.out" 2>&1 || failed=1
	# Check this run's TAP plan instead of invoking --count: preprocessing each
	# excluded case again is expensive on Windows.
	if [ "$expected" != - ]; then
		count=$(awk '/^1\.\./ { sub(/\r$/, ""); if ($0 ~ /^1\.\.[0-9]+$/) { sub(/^1\.\./, ""); print } }' "$scratch/$row.out")
		if [ "$count" != "$expected" ]; then
			printf 'error: %s selected %s cases; expected %s\n' "$file" "$count" "$expected" >>"$scratch/$row.out"
			failed=1
		fi
	fi
	elapsed=$(($(date +%s) - started))
	printf 'CI file seconds: %s\n' "$elapsed" >>"$scratch/$row.out"
	if [ "$failed" = 0 ]; then result='ok     '; else result='FAILED '; fi
	printf '%s %s (%s) in %ss\n' "$result" "$file" "$row" "$elapsed"
	printf '%s\n' "$failed" >"$scratch/$row.status"
	exit 0
fi

scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
trap 'exit 130' HUP INT TERM
node scripts/ci-shards.cjs bats "${TEST_SHARD:?}" "${TEST_SHARDS:?}" "${RUNNER_OS:?}" >"$scratch/manifest"
jobs=${TEST_JOBS:-$(node -p 'require("node:os").cpus().length')}
rows=$(awk 'END { print NR }' "$scratch/manifest")
printf 'Running %s selections, %s at a time\n' "$rows" "$jobs"

# The rows come longest first, so a long file does not start last and run alone.
failed=0
awk '{ print NR }' "$scratch/manifest" | xargs -P "$jobs" -n 1 sh "$0" --row "$scratch" || failed=1

# The complete logs, one file after the other and the failed ones last, where a
# reader starts.
for wanted in 0 1; do
	row=0
	while [ "$row" -lt "$rows" ]; do
		row=$((row + 1))
		status=missing
		if [ -f "$scratch/$row.status" ]; then status=$(cat "$scratch/$row.status"); fi
		if [ "$status" = 0 ]; then
			[ "$wanted" = 0 ] || continue
			printf '\n'
			cat "$scratch/$row.out"
		else
			[ "$wanted" = 1 ] || continue
			failed=1
			printf '\n'
			if [ -f "$scratch/$row.out" ]; then cat "$scratch/$row.out"; fi
			if [ "$status" = missing ]; then
				printf 'error: selection %s did not finish: %s\n' "$row" "$(sed -n "${row}p" "$scratch/manifest")"
			fi
		fi
	done
done
exit "$failed"
