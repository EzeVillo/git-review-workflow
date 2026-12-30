#compdef git-review
#
# Zsh completion for git-review-workflow. `git review __complete` finds what to
# offer; this only passes the command line on.
#
# Source this file after compinit:
#
#     source /path/to/completions/git-review-workflow.zsh
#
# or copy it into a directory of your $fpath with the name _git-review. For that
# it has to have this function and nothing else.
_git-review() {
	local -a found
	found=("${(@f)$(git review __complete zsh "${(@Q)words[2,CURRENT-1]}" "${(Q)PREFIX}" 2>/dev/null)}")
	case "$found[1]" in
	'') return 1 ;;
	:files) _files ;;
	:dirs) _files -/ ;;
	*) _describe 'git review' found ;;
	esac
}
