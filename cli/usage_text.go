package main

// The help of the dispatcher and of each verb.

const dispatcherUsage = `git review workflow — review a pull request branch locally

usage: git review <command> [<args>]
       git review --expect-state <token> <command> [<args>]
       git review (-h | --version)

Commands:
  git review start [<branch>] [<base> | --base <base> | --delta | --from <commit>] [--step | --no-walk | --keys] [--local | --offline]
                     stage a PR diff on a new review/<branch> branch
                     (omit <branch> to review the branch you are on;
                     enters walk mode if the PR carries a walkthrough;
                     --keys restricts walk to entries marked > key)
  git review compare <a> <b> [--step | --no-walk | --keys]
                     stage the diff between two commit-ish, read-only (finish refuses)
  git review walkthrough (init [--base <base>] [--force] | build [--check])
                     author a reading walkthrough for the current branch's PR
  git review comments <command>
                     capture and inspect independent local and shared comments
  git review next    advance a commit-by-commit or walkthrough review one entry
  git review prev    step a commit-by-commit or walkthrough review back one entry
  git review config [<key> [<value>]] [--unset <key>] [--porcelain [<branch>]]
                     read or write the base branch and remote (with or
                     without an active review)
  git review status  show the state of the review on the current branch
  git review list    list every review/* branch in progress
  git review preview [--stat]
                     show your edits so far without committing or switching
  git review finish [--onto-source] [--resume | --abort]
                     extract your edits onto review-fixes/<branch>
                     (--abort undoes it and returns you to editing)
  git review save    pause the current review and return to where you started
  git review continue [<branch>]
                     resume a review paused with git review save
  git review abort   cancel the current review and return to where you started
  git review clean [<branch>]
                     delete review/* and review-fixes/* branches (all if no <branch>)
  git review forget (--delta | --saved) ...
                     discard a review's persistent state (delta markers or a saved review)
  git review ui      hand off to the git-review-ui terminal UI, if installed
  git review doctor  list every git-review on the PATH and say which one runs

Run 'git review <command> -h' for details on each command (git reserves
'git review <command> --help' for man pages, which this workflow does not install).
`

const startUsage = `usage: git review start [<branch>] [<base> | --base <base> | --delta | --from <commit>] [--step | --no-walk | --keys] [--local | --offline]
       git review start --from-draft [--step | --no-walk | --keys] [--local | --offline] [--delta] -- <branch>
       git review start --prepare [--local | --offline] [--base <base> | --delta | --from <commit>] -- <branch>
       git review start --release -- <token>

Stage a pull request diff on a review/<branch> branch.
With no <branch>, review the branch you currently have checked out.

  <branch>          branch to review; omit it to review the current branch
  <base>            commit-ish to diff against — a branch, tag or commit
                    (required for a full review; set a default with:
                    git config reviewworkflow.base <branch>)
  --base <base>     the base to diff against; use it to pass a base while
                    letting <branch> default to the current branch
  --delta           review only the commits added since your last review
  --from <commit>   review only the commits after <commit>
  --from-draft      use the saved range of the walkthrough draft for <branch>
  --step            review one commit at a time; advance with git review next
  --no-walk         ignore any walkthrough on the PR; review the whole diff
  --keys            walk mode restricted to entries marked > key (requires a
                    walkthrough with at least one key in range; not with
                    --step or --no-walk)
  --local           review your local <branch>, not origin's copy; the base
                    is still fetched and resolved against origin
  --offline         like --local, but also skip fetching and resolve the base
                    from your local branches too
  --in-place        stage the review in the current checkout (default)
  --isolated        open the review in a new linked checkout
`

const finishUsageText = `usage: git review finish [--onto-source | --update-source] [--resume | --abort [--force]]
       git review finish --workspace [<directory>] [--resume]
       git review finish --destinations --porcelain

Extract your review edits from the current review/* branch.

  (default)        create review-fixes/<branch> on top of the PR tip and stage your edits
  --onto-source    instead, stage your edits on the PR branch itself, to push them to
                   the PR; it is created if you do not have it locally
  --update-source  fast-forward the local PR branch to the reviewed tip, then stage
  --workspace      close the review and stage code and Shared in a new directory;
                   this checkout stays on the review until git review clean --keep-fixes
  --resume         complete a finish that stopped before closing the review
  --abort          undo the last finish and return to editing the review
  --force          with --abort, discard changes made to the finish branch since
`

const nextUsage = `usage: git review next [--porcelain]

Advance a commit-by-commit review or walkthrough without changing the checkout.
`

const prevUsage = `usage: git review prev [--porcelain]

Go back in a commit-by-commit review or walkthrough without changing the checkout.
`

const saveUsageText = `usage: git review save [--porcelain]

Pause the review on the current review/* branch as review-saved/<branch>.
An isolated review keeps its checkout files and index. An in-place review
returns to the starting branch or detached commit. Resume it with git review continue.
  --porcelain  return the resulting panel state instead of human output
`

const continueUsage = `usage: git review continue [--porcelain] [<branch>]

Resume a review saved with git review save. With no argument, resume the only
saved review (or list them if there is more than one).
An isolated review resumes in a new checkout and prints its path.
  --porcelain  return the resulting panel state instead of human output
`

const abortUsage = `usage: git review abort

Cancel the current review and delete its review/<branch> branch and banked edits.
An isolated review keeps its checkout files and index. An in-place review
returns to the starting branch or detached commit.
`

const listUsage = `usage: git review list [--porcelain]

List every review/* branch in progress, with its source PR, mode and — in
commit-by-commit mode — which commit you are on ([k/N]). The branch you are on
is marked with a "*". Reviews paused with git review save are listed too, under
"saved", and the review-fixes/* branches left by a finish under "fixes".

  --porcelain     machine-readable output (see the README for the format)
`

const statusUsage = `usage: git review status [--porcelain | --why <path>]

Show the state of the review on the current review/* branch: source PR, mode,
and (in commit-by-commit mode) which commit you are on and which steps have
banked edits.

  --porcelain     machine-readable output, stable across git-review versions
                  (see the README for the format); exit codes 0/1/2/3
  --why <path>    print only the walkthrough's explanatory text for <path>,
                  nothing else (walk mode only)
`

const configUsageText = `usage: git review config [<key> [<value>]] [--unset <key>] [--porcelain [--local | --offline] [--delta] [<branch>]]
       git review config --porcelain --compare <a> <b>
       git review config --porcelain --compare <comparison-draft>
       git review config --porcelain [--deltas-only | --from-draft] -- <branch>

Read or write git-review-workflow's own configuration: the base branch a full
review compares against, and the remote a review is fetched from.

  <key>                 base | remote
  <key> <value>         set <key> to <value>
  --unset <key>         remove <key>
  --porcelain [<branch>]
                        machine-readable output: the effective config plus
                        every candidate branch to review (see the README for
                        the format); with <branch>, also report whether it
                        has a prior review to diff against (--delta) and the
                        reading layouts viable for that tip/range (offer rows)
  --compare <a> <b>     with --porcelain: offers for the exact comparison;
                        use one comparison draft ID to read its pinned range
  --local               with --porcelain <branch>: offers for the local tip
  --offline             with --porcelain <branch>: offers for local tip + base
  --delta               with --porcelain <branch>: offers for the incremental
                        range since the last review tip of that origin

With no arguments, print the effective config for a person to read (two
columns, one row per key; a key with no value is omitted, never blank).
`

const commentsUsage = `usage: git review comments <command> [options]

Commands:
  paths --porcelain                     report active session editor paths only
  status [--porcelain] [--context <id> | --all] inspect comments without writing
  init --document <local|shared>          create the chosen document
  add --document <local|shared> [--porcelain] compose a comment
  delete --document <local|shared> [--entry <ordinal>]
                                        delete one entry or the whole document
  renumber --document <local|shared>      number entries in physical order
  entries --document <local|shared> --porcelain
  diff --document <local|shared> --entry <ordinal>
  save                                  preserve compare comments locally
  prepare --context <id> [--check]        prepare a pending shared result

Run 'git review comments <command> -h' for command options.

Document/context: --document local|shared, --context <id>,
                 --new-context or --use-context <id> (init/add)
Composition:     --text <text> or --stdin; otherwise use Git's editor
Images (add):    --attach <file>, repeatable: PNG, JPEG, GIF or WebP up to 5 MiB,
                 stored next to the document and shown after the text
Location (add):  --path <path>, --side base|head, --start-line <n> --end-line <n>,
                 --start-column <n> --end-column <n> (1-based UTF-16, end exclusive),
                 --base <OID> --head <OID>, --base-path <path>, --head-path <path>,
                 --unversioned
Guards:          --expect-context <token>, --expect-document <revision>
Save guards:     --expect-context <token>, --expect-local <revision>,
                 --expect-shared <revision>
Queries:         --porcelain (paths/status/entries/diff), --entry <ordinal> (diff/delete),
                 --check [--porcelain] (prepare)

Each subcommand accepts only its applicable options. Empty text without images cancels.
Exit: 0 completed/cancelled; 1 usage/I/O/conflict; 2 incompatible session;
      4 stale context/document; 5 historical revision or content missing.
`

const walkthroughUsage = `usage: git review walkthrough init [--base <base>] [--force] [--stdout] [--porcelain]
       git review walkthrough build [--check] [--from <file> | --from -]
       git review walkthrough draft [--local | --offline] [--delta] [--force] [--stdout]
                   [--porcelain] [--] [<branch>]
       git review walkthrough draft --build [--from <file> | --from -] [--local | --offline]
                   [--delta] [--force] [--] [<branch>]
       git review walkthrough draft [--build] --compare <a> <b>
       git review walkthrough draft [--build] --compare <comparison-draft>
       git review walkthrough guide [--team] [--delete]

Author a reading walkthrough for the current branch's PR, committed as
.review/walkthrough.md.

  init             write a skeleton listing every file changed vs the base, or
                   update the one that is there: entries whose file is still in
                   range keep their number and their why, files that entered
                   the range arrive as placeholders, and entries whose file
                   left it are dropped and named
    --base <base>  diff against <base> instead of reviewworkflow.base
    --force        discard what is there and write a blank skeleton
    --stdout       print it instead of writing; nothing is created anywhere
    --porcelain    replace the summary line with a "merged" record --
                   kept, added and dropped as tab-separated counts -- for a
                   caller that writes its own sentence
  build            validate, order by the numbers you set and renumber 1..N
    --check        validate only; write nothing, exit non-zero on any problem
    --from <file>  read the walkthrough from <file> instead of the one in the
                   work tree, and install it ("-" reads standard input)

Review someone else's PR in a reading order of your own, without committing:

  draft [<branch>]  write the same skeleton for <branch> (default: the branch
                    you are on, or the one a review you are inside is reading)
                    outside the working tree, or update the one that is there
                    on the same terms as init; git review start then
                    reads it instead of the PR's own walkthrough
    --build         validate and renumber the draft, as build does for the PR's
    --from <file>   with --build: read the draft from <file> instead of the
                    stored one, and install it ("-" reads standard input)
    --compare       prepare an independent draft for two exact revisions; a
                    stored comparison draft ID reuses its pinned endpoints
    --local         draft against your local <branch>, not origin's copy
    --offline       like --local, and resolve the base locally too
    --delta         cover only the commits added since your last review
    --force         discard what is there and write a blank skeleton
    --stdout        print the skeleton instead of writing it; nothing is
                    created anywhere
    --porcelain     replace the summary line with a "merged" record -- kept,
                    added and dropped as tab-separated counts -- for a caller
                    that writes its own sentence

Keep the conventions the reading order is written to, as prose:

  guide             create your own guide, outside the work tree, and say
                    where it went; both guides apply when both have content,
                    and yours wins where they disagree
    --team          create the repository's shared guide instead
                    (.review/walkthrough-guide.md, committed with the code)
    --delete        remove your own guide; --team is never deleted here,
                    it is a tracked file and that is git rm plus a commit
`
