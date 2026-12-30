# Fish completion for git-review-workflow. `git review __complete` finds what to
# offer; this only passes the command line on.
#
# Fish looks for it by the name of the command, so copy it as git-review.fish:
#
#     cp /path/to/completions/git-review-workflow.fish \
#         ~/.config/fish/completions/git-review.fish

# To complete `git review ...`, the git completion of fish completes git-review.
function __git_review_complete
    set -l words (commandline -opc)
    set -l found (git review __complete fish $words[2..-1] (commandline -ct) 2>/dev/null)
    switch "$found[1]"
        case :files
            __fish_complete_path (commandline -ct)
        case :dirs
            __fish_complete_directories (commandline -ct)
        case '*'
            printf '%s\n' $found
    end
end

complete -c git-review -f -a '(__git_review_complete)'
