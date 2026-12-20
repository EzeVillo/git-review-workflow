# shellcheck shell=bash
#
# Sourced by the scripts that run in the test container. Sets $image and defines
# build_test_image, which builds it when it is missing or stale.

# shellcheck disable=SC2034 # read by the script that sources this file
image="git-review-tests"

# Don't let MSYS rewrite the container-side paths.
export MSYS_NO_PATHCONV=1

# Rebuild when the Dockerfile changes. A missing image and a stale one (the Go
# toolchain was added after the first build) would otherwise keep running the
# old layers. The label is the Dockerfile's own sha256.
build_test_image() {
	local context dockerfile docker_hash image_hash
	context="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
	dockerfile="$context/Dockerfile"
	if command -v sha256sum >/dev/null 2>&1; then
		docker_hash="$(sha256sum "$dockerfile" | awk '{print $1}')"
	else
		docker_hash="$(shasum -a 256 "$dockerfile" | awk '{print $1}')"
	fi
	image_hash="$(docker image inspect -f '{{index .Config.Labels "dockerfile-sha256"}}' "$image" 2>/dev/null || true)"
	if [ "$image_hash" = "$docker_hash" ]; then return; fi
	echo "Building $image image..." >&2
	# Git Bash hands docker a /c/... path. docker build does not accept that as
	# the context; cygpath -m is the Windows path with forward slashes. The
	# mounts stay container paths, which is why MSYS_NO_PATHCONV is set.
	if command -v cygpath >/dev/null 2>&1; then
		dockerfile="$(cygpath -m "$dockerfile")"
		context="$(cygpath -m "$context")"
	fi
	docker build --label "dockerfile-sha256=$docker_hash" -t "$image" -f "$dockerfile" "$context" >&2
}
