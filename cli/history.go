package main

// history.go: what makes the history this repository sees differ from the one
// its objects record: replacement refs, grafts and a shallow boundary.

import (
	"os"
	"strings"
)

// usesReplacements: Git honors refs/replace here.
func usesReplacements() bool {
	if _, off := os.LookupEnv("GIT_NO_REPLACE_OBJECTS"); off {
		return false
	}
	v, code, err := gitQuietCode("config", "--bool", "--get", "core.useReplaceRefs")
	return err != nil || code != 0 || v != "false"
}

// shallowPath honors GIT_SHALLOW_FILE, which --git-path does not report. Empty
// disables the boundary.
func shallowPath() (string, error) {
	if p, ok := os.LookupEnv("GIT_SHALLOW_FILE"); ok {
		return p, nil // anchorGitEnv already made it absolute
	}
	p, code, err := gitOut("rev-parse", "--git-path", "shallow")
	if err != nil || code != 0 {
		return "", stopMsg("could not read the shallow boundary")
	}
	return p, nil
}

// ancestryID identifies the history a prepared range was resolved against. A
// range is refused when it changed: the same object IDs would then describe a
// different review.
func ancestryID(format string) (string, error) {
	failed := stopMsg("could not read current review ancestry")
	shallow, err := shallowPath()
	if err != nil {
		return "", failed
	}
	grafts, code, err := gitOut("rev-parse", "--git-path", "info/grafts")
	if err != nil || code != 0 {
		return "", failed
	}
	files := ""
	for _, path := range []string{shallow, grafts} {
		digest := "-"
		if isRegular(path) {
			raw, err := os.ReadFile(path)
			if err != nil {
				return "", failed
			}
			digest = blobID(format, raw)
		}
		files += " " + digest
	}
	// The common case costs one process: without any replacement ref it does
	// not matter whether Git would honor them.
	refs, code, err := gitOut("for-each-ref", "--count=1", "--format=%(refname)", replaceBase())
	if err != nil || code != 0 {
		return "", failed
	}
	replacements := ""
	if refs != "" && usesReplacements() {
		list, code, err := gitOut("replace", "--format=medium", "--list")
		if err != nil || code != 0 {
			return "", failed
		}
		replacements = list
	}
	return blobID(format, []byte(files+"\n"+replacements+"\n")), nil
}

func replaceBase() string {
	if base := os.Getenv("GIT_REPLACE_REF_BASE"); base != "" {
		return strings.TrimSuffix(base, "/") + "/"
	}
	return "refs/replace/"
}

// historyMark is the reviewworkspacehistory of a review opened now: its edits
// cannot travel to an independent repository.
func historyMark() (bool, error) {
	refs, code, err := gitOut("for-each-ref", "--count=1", "--format=%(refname)", replaceBase())
	grafts, gcode, gerr := gitOut("rev-parse", "--git-path", "info/grafts")
	if err != nil || code != 0 || gerr != nil || gcode != 0 {
		return false, stopMsg("could not read the repository history")
	}
	return alteredHistory(refs != "", grafts) != "", nil
}
