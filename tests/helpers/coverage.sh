#!/usr/bin/env bash
#
# The container side of `tests/run-docker.sh --coverage`. It compiles the CLI
# with coverage counters, runs the given Bats files in parallel plus the Go unit
# tests (and the Go suite, with the whole of tests/), and writes to /coverage:
#
#   summary.txt    covered statements per file, worst first
#   functions.txt  the same per function
#   index.html     the source, with what no test runs in red
#
# A covered line was run, not checked: read it to find what no test reaches, not
# as a grade. This is Linux with a current Git, so the branches for Windows,
# macOS and older versions of Git always show as uncovered.
set -euo pipefail

files=()
suite=0
for arg in "$@"; do
	if [ -d "$arg" ]; then
		files+=("${arg%/}"/*.bats)
		suite=1
	else
		files+=("$arg")
	fi
done

counters=$(mktemp -d)
logs=$(mktemp -d)
export GOCOVERDIR="$counters" logs

cd cli
CGO_ENABLED=0 go build -buildvcs=false -cover -covermode=set -tags testhooks -o ../bin/git-review .
CGO_ENABLED=0 go test -count=1 -cover -covermode=set -tags testhooks . -args -test.gocoverdir="$counters"
cd ..

# shellcheck disable=SC2317,SC2329 # xargs calls it, below
run_file() {
	local log
	log="$logs/$(basename "$1").tap"
	if bats "$1" >"$log" 2>&1; then
		echo "ok      $1"
	else
		echo "FAILED  $1"
		grep -A 12 '^not ok' "$log" || cat "$log"
		return 1
	fi
}
export -f run_file
failed=0
# shellcheck disable=SC2016 # $1 belongs to the shell that xargs starts
printf '%s\0' "${files[@]}" | xargs -0 -P "$(nproc)" -I{} bash -c 'run_file "$1"' _ {} || failed=1

if [ "$suite" = 1 ]; then
	(cd tests/suite && CGO_ENABLED=0 GIT_REVIEW_BIN=../../bin go test -count=1 .) || failed=1
fi

# The fault injection is part of the tests, not of the product.
cd cli
# Each test of the Go suite has a directory of its own in there.
go tool covdata textfmt -i="$(find "$counters" -type d | paste -sd,)" -o "$logs/all"
grep -v '/inject[a-z_]*\.go:' "$logs/all" >"$logs/profile"
go tool cover -func="$logs/profile" >/coverage/functions.txt
go tool cover -html="$logs/profile" -o /coverage/index.html
awk '
	NR == 1 { next }
	{
		block = $1
		if (!(block in size)) size[block] = $2
		if ($3 > 0) hit[block] = 1
	}
	END {
		for (block in size) {
			file = block
			sub(/:[^:]*$/, "", file)
			sub(/.*\//, "", file)
			total[file] += size[block]
			all += size[block]
			if (block in hit) { run[file] += size[block]; covered += size[block] }
		}
		printf "%5.1f%%  %5d of %5d uncovered  total\n", 100 * covered / all, all - covered, all
		for (file in total)
			printf "%5.1f%%  %5d of %5d uncovered  %s\n", 100 * run[file] / total[file], total[file] - run[file], total[file], file | "sort -k2,2nr"
	}
' "$logs/profile" >/coverage/summary.txt
echo
head -n 16 /coverage/summary.txt
echo "..."
echo "full report in coverage/: summary.txt, functions.txt, index.html"
exit "$failed"
