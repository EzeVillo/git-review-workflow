
# EXPERIMENT (experiments/go-dispatcher): the Go dispatcher takes the call when
# it sits beside this file, or at the path make-overlay.sh bakes in below; there
# it also needs to know which dispatcher it stands for. Git for Windows passes $0
# with backslashes.
if [ -z "${GIT_REVIEW_GO_INNER:-}" ]; then
	_go_bin=''
	if [ -n "$_go_bin" ]; then
		if [ -x "$_go_bin" ]; then GIT_REVIEW_GO_DISPATCHER=$0 exec "$_go_bin" "$@"; fi
	else
		case "$0" in
		*/* | *\\*)
			_go_dir=${0%[/\\]*}
			if [ -x "$_go_dir/git-review-go" ]; then exec "$_go_dir/git-review-go" "$@"; fi
			;;
		esac
	fi
fi
