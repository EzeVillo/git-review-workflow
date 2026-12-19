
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
			# $0 es la ruta con la que el shell imprimiría el script (/tmp
			# cuando ese es el montaje). Sin pasarla, Go sólo ve el ejecutable
			# ya expandido y el fatal sale como /c/Users/….
			if [ -x "$_go_dir/git-review-go" ]; then GIT_REVIEW_GO_DISPATCHER=$0 exec "$_go_dir/git-review-go" "$@"; fi
			;;
		esac
	fi
fi
