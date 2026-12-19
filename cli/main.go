// Command git-review is the git review command line: a linked helper that git
// finds as `git review`. See dispatch.go for the verbs.
package main

import "os"

func main() {
	watchSignals()
	anchorGitEnv()
	dispatch(os.Args[1:])
}
