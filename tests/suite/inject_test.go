package suite

import (
	"path/filepath"
	"runtime"
	"strings"
)

// The binary under test fails or waits on request at one file operation: see
// cli/inject.go. That does not depend on permissions, so it also works as root.

// inject makes the first `operation` on a path that matches the pattern "fail",
// or wait at a "barrier" until the test calls resume.
func (r *repo) inject(operation, pattern, action string) {
	r.Helper()
	dir := r.tmp + "/inject"
	r.write(dir+"/"+operation, "")
	r.setenv("COMMENTS_INJECT_PATTERN", pattern)
	r.setenv("COMMENTS_INJECT_ACTION", action)
	r.setenv("COMMENTS_INJECT_ROOT", dir)
	r.limitBarriers()
	if action == "barrier" {
		r.barrier("make", dir)
	}
}

func (r *repo) limitBarriers() {
	// Only a hang reaches the limit: leave room for a busy machine.
	limit := "20"
	if runtime.GOOS == "windows" {
		limit = "60"
	}
	r.setenv("COMMENTS_BARRIER_TIMEOUT", limit)
}

// stopGit puts the barrier in the first git with this argument. As with wrapGit,
// the command has to run directly.
func (r *repo) stopGit(argument string) {
	r.Helper()
	r.limitBarriers()
	r.setenv("STOP_AT", argument)
	r.mkdir(r.tmp + "/inject")
	r.barrier("make", r.tmp+"/inject")
	r.wrapGit(`for argument do
	if [ "$argument" = "$STOP_AT" ] && mkdir "$BARRIER/hit" 2>/dev/null; then
		timeout "$COMMENTS_BARRIER_TIMEOUT" sh -c 'printf "ready\n" >"$BARRIER/ready"; read -r message <"$BARRIER/release" && [ "$message" = release ]' || exit 74
	fi
done
exec "$REAL_GIT" "$@"
`)
}

// injected is the path of the operation that was intercepted.
func (r *repo) injected() string {
	r.Helper()
	return strings.TrimSuffix(r.read(r.tmp+"/inject/hit/argument"), "\n")
}

// arrived waits until the command stops at the barrier.
func (r *repo) arrived() { r.Helper(); r.barrier("arrived", r.tmp+"/inject") }

// resume lets the command go on.
func (r *repo) resume() { r.Helper(); r.barrier("resume", r.tmp+"/inject") }

// Both ends are FIFOs: the test and the command meet, no one measures time.
const barrierScript = `set -eu
case "$1" in
make) mkfifo "$BARRIER/ready" "$BARRIER/release" ;;
arrived) exec timeout "$COMMENTS_BARRIER_TIMEOUT" sh -c 'read -r message <"$BARRIER/ready" && [ "$message" = ready ]' ;;
resume) exec timeout "$COMMENTS_BARRIER_TIMEOUT" sh -c 'printf "release\n" >"$BARRIER/release"' ;;
esac
`

func (r *repo) barrier(step, dir string) {
	r.Helper()
	script := r.tmp + "/barrier.sh"
	r.write(script, barrierScript)
	r.setenv("BARRIER", filepath.ToSlash(dir))
	if res := r.exec("", shell, script, step); res.status != 0 {
		res.report("barrier not reached or not released")
	}
}
