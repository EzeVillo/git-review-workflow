#!/bin/sh
set -eu

# Runs the Bats files: several at once, because a runner has more than one core.
# Finish the other files even when one reports a failure.

# xargs starts this same script once per file.
if [ "${1:-}" = --file ]; then
	scratch=$2
	file=$3
	log=$scratch/$(basename "$file")
	printf 'start   %s\n' "$file"
	started=$(date +%s)
	status=passed
	{
		printf 'CI file: %s\n' "$file"
		# Tests get EOF, never a stream that this script is still reading.
		bats --formatter tap --timing --print-output-on-failure "$file" </dev/null
	} >"$log.out" 2>&1 || status=failed
	elapsed=$(($(date +%s) - started))
	printf 'CI file seconds: %s\n' "$elapsed" >>"$log.out"
	if [ "$status" = passed ]; then result='ok     '; else result='FAILED '; fi
	printf '%s %s in %ss\n' "$result" "$file" "$elapsed"
	printf '%s\n' "$status" >"$log.status"
	exit 0
fi

scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
trap 'exit 130' HUP INT TERM
jobs=${TEST_JOBS:-$(getconf _NPROCESSORS_ONLN 2>/dev/null || echo "${NUMBER_OF_PROCESSORS:-2}")}
printf 'Running the Bats files, %s at a time\n' "$jobs"
failed=0
printf '%s\n' tests/*.bats | xargs -P "$jobs" -n 1 sh "$0" --file "$scratch" || failed=1

# The complete logs, one file after the other and the failed ones last, where a
# reader starts. One that left no result did not finish.
for wanted in passed failed; do
	for file in tests/*.bats; do
		log=$scratch/$(basename "$file")
		status=failed
		if [ -f "$log.status" ]; then status=$(cat "$log.status"); fi
		if [ "$status" != "$wanted" ]; then continue; fi
		printf '\n'
		if [ -f "$log.out" ]; then cat "$log.out"; fi
		if [ ! -f "$log.status" ]; then printf 'error: %s did not finish\n' "$file"; fi
		if [ "$status" = failed ]; then failed=1; fi
	done
done
exit "$failed"
