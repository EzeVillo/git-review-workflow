# Bash completion for git-review-workflow. `git review __complete` finds what to
# offer; this only passes the command line on.
#
# Requires git's own bash completion to be loaded first. Source this file after it:
#
#     source /path/to/completions/git-review-workflow.bash

# git's completion calls this for `git review ...`, with the line in $words and
# $cword and the word being typed in $cur.
_git_review() {
	local at="${__git_cmd_idx-}" found
	if [ -z "$at" ]; then # git before 2.31
		at=1
		while [ "$at" -lt "$cword" ] && [ "${words[at]}" != review ]; do at=$((at + 1)); done
	fi
	# __git repeats the -C and --git-dir of the line.
	found="$(__git review __complete bash "${words[@]:at+1:cword-at-1}" "$cur")"
	case "$found" in
	:*) ;; # without an answer, bash offers file names
	*) __gitcomp_nl "$found" ;;
	esac
}
