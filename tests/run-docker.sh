#!/usr/bin/env bash
#
# Run the test suites of the CLI, Bats and Go, inside a Linux container.
#
# Why: under Git Bash/MSYS on Windows the suite takes minutes because each test
# spawns many git processes and emulated fork() is slow. The same tests run in
# seconds on a native Linux kernel. The CI still exercises the real Windows
# runner, so this is purely a local convenience and bypasses nothing there.
#
# Usage:
#   tests/run-docker.sh                 # run everything
#   tests/run-docker.sh install.bats    # run a single file
#   tests/run-docker.sh tests/install.bats packaging.bats   # any bats args/paths
#   tests/run-docker.sh TestCommentsStatus     # Go tests, as in go test -run
#   tests/run-docker.sh --update [TestPattern]
#       accept what the Go tests do now: rewrites tests/suite/testdata
#   tests/run-docker.sh --coverage [file.bats...]
#       measure which statements of cli/ the suite runs; the report goes to
#       coverage/ in the repo
#
# PowerShell-only tests skip automatically (no pwsh in the container).
set -eu

# Repo root = parent of this script's directory, regardless of where it's run.
script_dir="$(cd "$(dirname "$0")" && pwd)"
repo_root="$(cd "$script_dir/.." && pwd)"

# shellcheck source=tests/helpers/docker-image.sh
. "$script_dir/helpers/docker-image.sh"
build_test_image

coverage=0
if [ "${1:-}" = --coverage ]; then
	coverage=1
	shift
fi

# The only run that writes in the checkout.
update=""
update_mount=()
if [ "${1:-}" = --update ]; then
	update=-update
	shift
	if [ "$#" -eq 0 ]; then set -- Test; fi
	mkdir -p "$script_dir/suite/testdata"
	update_mount=(-v "$script_dir/suite/testdata:/repo/tests/suite/testdata")
fi

# The name of a Go test, or a pattern for several, selects the suite of tests/suite.
suite=""
case "${1:-}" in
"") suite=. ;;
Test*)
	if [ "$coverage" -eq 1 ] || [ "$#" -gt 1 ]; then
		echo "usage: $0 <TestPattern>" >&2
		exit 1
	fi
	suite=$1
	;;
esac

# Default to the whole suite; otherwise pass through the caller's arguments.
if [ "$#" -eq 0 ]; then
	set -- tests/
elif [ -n "$suite" ]; then
	shift
else
	# A bare name is a file of tests/.
	for arg in "$@"; do
		shift
		if [ ! -e "$repo_root/$arg" ] && [ -f "$script_dir/$arg" ]; then arg="tests/$arg"; fi
		set -- "$@" "$arg"
	done
fi

# In a linked worktree .git is a file with a path of this machine, and Git fails
# inside the container before it runs anything. Point it at the same repository.
git_mounts=()
gitfile=""
if [ -f "$repo_root/.git" ]; then
	gitfile="$(mktemp)"
	trap 'rm -f "$gitfile"' EXIT
	worktree="$(cd "$repo_root" && git rev-parse --absolute-git-dir)"
	common="${worktree%/worktrees/*}"
	printf 'gitdir: /repo-git/worktrees/%s\n' "${worktree##*/}" >"$gitfile"
	mount_file="$gitfile"
	if command -v cygpath >/dev/null 2>&1; then mount_file="$(cygpath -m "$gitfile")"; fi
	git_mounts=(-v "$common:/repo-git:ro" -v "$mount_file:/repo/.git:ro")
fi

# The container compiles its own binary over an empty /repo/bin: the one in this
# checkout, if any, is for this machine. The read-only mount needs the directory
# to exist.
mkdir -p "$repo_root/bin"
if [ "$coverage" -eq 1 ]; then
	mkdir -p "$repo_root/coverage"
	docker run --rm \
		-v "$repo_root:/repo:ro" ${git_mounts[@]+"${git_mounts[@]}"} \
		--tmpfs /repo/bin:exec \
		-v "$repo_root/coverage:/coverage" \
		-v grw-go-build:/root/.cache/go-build \
		-w /repo \
		--entrypoint bash \
		"$image" tests/helpers/coverage.sh "$@"
	exit
fi
# shellcheck disable=SC2016 # $@ belongs to the shell of the container
docker run --rm \
	-v "$repo_root:/repo:ro" ${git_mounts[@]+"${git_mounts[@]}"} \
	${update_mount[@]+"${update_mount[@]}"} \
	--tmpfs /repo/bin:exec \
	-v grw-go-build:/root/.cache/go-build \
	-w /repo \
	--entrypoint bash \
	"$image" -c '
		suite=$1 update=$2
		shift 2
		(cd cli && CGO_ENABLED=0 go build -buildvcs=false -tags testhooks -o ../bin/git-review .) || exit
		failed=0
		if [ "$#" -gt 0 ]; then bats "$@" || failed=1; fi
		if [ -n "$suite" ]; then
			(cd tests/suite && CGO_ENABLED=0 GIT_REVIEW_BIN=../../bin go test -count=1 -run "$suite" . $update) || failed=1
		fi
		exit "$failed"
	' run-tests "$suite" "$update" "$@"
