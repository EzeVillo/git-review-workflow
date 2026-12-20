#!/usr/bin/env bash
#
# Run the bats test suite inside a Linux container.
#
# Why: under Git Bash/MSYS on Windows the suite takes minutes because each test
# spawns many git processes and emulated fork() is slow. The same tests run in
# seconds on a native Linux kernel. The CI still exercises the real Windows
# runner, so this is purely a local convenience and bypasses nothing there.
#
# Usage:
#   tests/run-docker.sh                 # run the whole suite
#   tests/run-docker.sh review.bats     # run a single file
#   tests/run-docker.sh tests/review.bats extras.bats   # any bats args/paths
#
# PowerShell-only tests skip automatically (no pwsh in the container).
set -eu

# Repo root = parent of this script's directory, regardless of where it's run.
script_dir="$(cd "$(dirname "$0")" && pwd)"
repo_root="$(cd "$script_dir/.." && pwd)"

image="git-review-tests"

# Don't let MSYS rewrite the /repo path or the container-side paths.
export MSYS_NO_PATHCONV=1

# Rebuild when the Dockerfile changes. A missing image and a stale one (the Go
# toolchain was added after the first build) would otherwise keep running the
# old layers. The label is the Dockerfile's own sha256.
dockerfile="$script_dir/Dockerfile"
if command -v sha256sum >/dev/null 2>&1; then
	docker_hash="$(sha256sum "$dockerfile" | awk '{print $1}')"
else
	docker_hash="$(shasum -a 256 "$dockerfile" | awk '{print $1}')"
fi
image_hash="$(docker image inspect -f '{{index .Config.Labels "dockerfile-sha256"}}' "$image" 2>/dev/null || true)"
if [ "$image_hash" != "$docker_hash" ]; then
	echo "Building $image image..." >&2
	# Git Bash hands docker a /c/... path. docker build does not accept that as
	# the context; cygpath -m is the Windows path with forward slashes. The
	# /repo mount below stays a container path, which is why MSYS_NO_PATHCONV
	# is set.
	build_dockerfile="$dockerfile"
	build_context="$script_dir"
	if command -v cygpath >/dev/null 2>&1; then
		build_dockerfile="$(cygpath -m "$dockerfile")"
		build_context="$(cygpath -m "$script_dir")"
	fi
	docker build --label "dockerfile-sha256=$docker_hash" -t "$image" -f "$build_dockerfile" "$build_context" >&2
fi

# Default to the whole suite; otherwise pass through the caller's arguments.
if [ "$#" -eq 0 ]; then
	set -- tests/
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
# shellcheck disable=SC2016 # $@ belongs to the shell of the container
docker run --rm \
	-v "$repo_root:/repo:ro" ${git_mounts[@]+"${git_mounts[@]}"} \
	--tmpfs /repo/bin:exec \
	-v grw-go-build:/root/.cache/go-build \
	-w /repo \
	--entrypoint bash \
	"$image" -c 'cd cli && CGO_ENABLED=0 go build -buildvcs=false -tags testhooks -o ../bin/git-review . && cd .. && exec bats "$@"' \
	bats "$@"
