
# EXPERIMENT (experiments/go-dispatcher): when the Go dispatcher sits beside
# this file, it takes the call. Git for Windows passes $0 with backslashes.
if [ -z "${GIT_REVIEW_GO_INNER:-}" ]; then
	case "$0" in
	*/* | *\\*)
		_go_dir=${0%[/\\]*}
		if [ -x "$_go_dir/git-review-go" ]; then exec "$_go_dir/git-review-go" "$@"; fi
		;;
	esac
fi
