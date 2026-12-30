# Changelog

Notable changes to the **git review** CLI. The four clients that drive it — the
[VS Code extension](vscode-extension/CHANGELOG.md), the
[JetBrains plugin](jetbrains-plugin/CHANGELOG.md), the
[Visual Studio extension](visualstudio-extension/CHANGELOG.md) and the
[terminal UI](tui/CHANGELOG.md) — version separately and keep their own.

This project follows [semantic versioning](https://semver.org/spec/v2.0.0.html)
and the [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) format.

This file starts at 0.2.1. Earlier versions are only in the
[GitHub Releases](https://github.com/EzeVillo/git-review-workflow/releases).

## [0.14.3] — 2026-12-30

### Changed

- Tab completion comes from the installed `git review`, so it offers every option
  in the help and only the ones that still fit the line.

### Fixed

- When Git fails in the middle of a command (a lock left by another process, a
  full disk), the review can still be aborted, cleaned, finished or resumed.
  `start` and `compare` could leave one that no command accepted, and `save` could
  lose a comment. `continue` goes back to your branch, with the saved review
  intact, instead of leaving one half open.
- `git review finish` says how to go back also when it is interrupted while it
  records the undo point.
- Undoing a finish whose branch is checked out in another worktree says to release
  it, instead of naming a choice that only the panels have.
- Tab completion in zsh and fish works when Homebrew installs it. For fish without
  Homebrew, copy the file again as `git-review.fish`, the name that fish looks for.

## [0.14.2] — 2026-12-29

### Fixed

- On Windows, saving a comment no longer fails when an antivirus or an editor
  panel has the comments file open at that moment. It could also leave the review
  locked, with `comments context is locked`, so that not even `git review abort`
  worked.

## [0.14.1] — 2026-12-29

### Fixed

- `git review walkthrough build` and `git review walkthrough draft --build` keep
  your order when there are ten or more entries. Since 0.12.0 they compared the
  numbers as text, which put 10 before 2, and then renumbered the result. Check
  the order of long walkthroughs built with those versions: building them again
  does not restore it.

## [0.14.0] — 2026-12-28

### Added

- `git review finish` says how many commits the remote PR branch has that your
  review did not cover, as of your last fetch.
- `git review finish` reminds you to commit your edits before you switch branches.
  After `--workspace`, it warns that the original checkout still has the whole PR
  as uncommitted changes, and prints the command that closes it.

### Changed

- The install and uninstall commands that `git review ui`, `git review doctor` and
  the installers print use the scripts of the latest release instead of those on
  `main`.

### Fixed

- A PR branch created by `git review finish --onto-source` tracks the remote one.
  Without that, `git status` could not tell that someone had pushed during your
  review, and `git pull` failed.

## [0.13.0] — 2026-12-21

### Added

- **Images in comments.** `git review comments add --attach <file>` adds PNG,
  JPEG, GIF or WebP images of up to 5 MiB each, with or without text. Repeat it
  for several images. They are stored next to the comments, so any Markdown
  preview shows them. `finish` stages the ones used by Shared comments along
  with the document.
- `git review doctor` lists every `git-review` on your `PATH` with its version
  and install method, says which one runs, and prints how to remove the others.
  The web installers run it and show the result only when there is a problem.
- `git review compare --sources` lists tags after the branches, newest version
  first.
- The web install and uninstall scripts are attached to each GitHub Release.

### Changed

- A walkthrough that came with an earlier PR no longer guides the next one.
  Start and Compare say so and suggest drafting a reading order.
- A walkthrough is recommended only when it covers at least four in five of the
  files. Below that it is still available, with its coverage, and you can draft
  your own order instead.
- `--keys` reads the entries marked key and then every file the walkthrough does
  not cover. A short walkthrough can no longer hide most of a PR.

### Fixed

- `web-install.ps1` adds `git-review` to the user `PATH` when that `PATH` was
  empty.

## [0.12.0] — 2026-12-20

`git review` is now one native binary. It replaces the shell scripts, keeps the
same commands and output, and runs from any terminal, including PowerShell and
`cmd`. Installing it with npm, Homebrew or the web installers no longer needs
anything but Git. On Windows, that is Git for Windows.

### Added

- Binaries for macOS, Linux (amd64, arm64 and armv6) and Windows (amd64 and
  arm64), each with a SHA-256 and a build attestation in the GitHub Release.
  The web installers check the hash before they install anything.

### Changed

- Every command starts far fewer processes, which is most of the waiting on
  Windows.
- Ctrl+C in the middle of a command undoes what it had started, or completes it
  when there is no way back. A review is not left half open, nor its comments
  locked.
- `git review finish --workspace` builds its output in one step, with your code
  and Shared comments on the reviewed tip. It can no longer stop at a conflict,
  and an output that cannot be completed is removed.
- `./install.sh` in a clone compiles the CLI and needs Go. Run it again after
  you update the clone.

### Removed

- `git review workspace`, and the `--workspace` option of `start` and `compare`.
  Use `--isolated` to open a review in a checkout of its own, and
  `git review finish --workspace` to take your corrections to another directory.
- Commit-by-commit reviews opened with 0.10 or earlier cannot be continued or
  finished. Finish them with 0.11 before you update, or discard them with
  `git review abort` or `git review forget --saved`.

## [0.11.0] — 2026-11-16

### Added

- Start and Compare can open a linked checkout with `--isolated` or
  `reviewworkflow.checkout=isolated`. They stage the diff in the current
  checkout by default.
- Open an isolated terminal review with `--workspace`. Browse pinned commits
  while editing and testing the full PR in one checkout. Finish stages the
  corrections in a new directory and keeps the original available.
- Export code corrections from an active review to a new directory with
  `git review workspace finish`, keeping the review and its checkouts open.
- Close an active review with `git review finish --workspace`, staging code
  and Shared comments in a new checkout. Undo reopens the review and preserves
  the output checkout.
- Advance a behind local PR branch to the reviewed tip with
  `git review finish --update-source`, then stage your corrections on it.
  Undo restores the previous local tip along with the review.
- Compare can prepare an exact pair of revisions and fetch the current
  version of a branch selected for either side.

### Changed

- Next and Previous move the reading cursor in commit-by-commit reviews.
  The full PR stays available for editing and testing in one checkout.
  Reviews opened with an older version in commit-by-commit mode can be
  finished to recover their edits. Start a new review to navigate commits.
- Start runs the configured fetch in a temporary Git view and leaves the
  repository's refs, reflogs and `FETCH_HEAD` in place. Git resolves bases and
  lower bounds in that view, including symbolic refs, tags, upstreams, private
  refs in linked worktrees and ancestry expressions such as `origin/main~1`.
  The reading options, draft and review use the same pinned tip, base and
  `--from` cutoff. If the effective ancestry changes after preparation, Start
  asks you to prepare again. Incremental ranges work when the configured base
  is absent.
- Start, Compare and `git review forget --delta --stale` resolve renamed
  tracking branches using the same fetch refspec mapping, including PR refs.
- Drafting for an active review uses its pinned revisions. Delta drafts use
  the last review point from before that session.
- Drafts keep their explicit base when validated and reopened from another
  branch. Drafts for names like `topic` and `topic/next` can coexist.
- Validating a draft inside an active review updates its saved range to that
  review. Start honors Git replacement refs and custom graft files and asks
  for a manual fetch when the fetch would change its active replacement refs.
- `git review forget --delta --stale` checks the remote's refs, including
  branches outside a single-branch clone's fetch refspec.

### Fixed

- Isolated Start keeps the initiating checkout's effective base and remote,
  including configuration conditional on its branch or Git directory.
- Workspace commit diffs work at roots and shallow boundaries while keeping
  Git's rename preferences for ordinary commits.
- Independent commit-by-commit reviews opened with `--from` or `--delta`
  omit already-merged base changes from the staged diff when Git can fold
  them into the lower bound.
- Isolated Finish follows Git's rename detection and resumes conflicts such
  as a correction to a deleted file, preserving later queued corrections.
- Independent checkouts keep the source remote's effective fetch and push
  URLs, including distinct push destinations and relative paths.
- Accepting an independent finish returns an in-place review to its starting
  branch or detached commit with a clean index. The output keeps the exact
  delivered tree after acceptance. The review stays open if its checkout
  changed after export or the starting point is unavailable.
- Clean verifies every isolated finish destination before removing Undo,
  including worktrees that hold the PR branch. An unavailable or unverifiable
  output leaves the review and its recovery state intact.
- Saving or canceling an in-place comparison restores the branch or detached
  commit where Compare started.
- Resuming an isolated finish rejects conflict markers in the staged
  resolution and keeps the pending output available for retry.
- Independent workspaces check that imported commits and the checkout index
  match the selected trees. Finish preserves the active review when local
  history overrides prevent an exact transfer.
- Independent checkouts created from a linked review resolve relative remotes
  from the checkout that opened the review.
- Linked review checkouts honor inherited sparse patterns. Start and Compare
  report the checkout after successful hooks that edit tracked files. Finish
  onto the PR branch writes the Shared delivery even outside the sparse cone.
- Continue restores saved submodule pointers in the index without changing
  the child checkouts. Save and Finish keep an explicitly staged pointer
  when the child is checked out at a different commit.
- Isolated Finish delivers updates to existing Shared comments when run
  from a subdirectory.
- Preview, Save and Finish include edits across the checkout when invoked from
  a subdirectory.
- Undo releases the PR branch after an isolated Finish onto the source, while
  preserving the output checkout and its staged changes.
- Isolated Finish transfers the exact staged corrections to the PR checkout.
  Undo checks the comment preparations before restoring the previous PR tip.
- Isolated Finish preserves staged submodule changes with any submodule diff
  display format.
- Opening a saved step restores the exact banked tree, including staged
  submodule pointers. An in-place Undo that Git refuses because another
  worktree holds the review branch keeps the Shared delivery and can be retried.
- Start and remote Compare preserve the full effective order of conditional
  global configuration on older Git, including interleaved and repeated values.
  The temporary view preserves worktree configuration at worktree scope.
- Preparing a remote comparison preserves the parent repository's
  `FETCH_HEAD` on Git versions without `--no-write-fetch-head`.
- Start preserves conditional includes supplied at command scope through
  `git -c` or `GIT_CONFIG_COUNT`. The temporary view keeps their effective
  order and scope without duplicating cumulative values or applying the
  superproject's options to recursive submodule fetches.
- Start and remote Compare fetch submodule commits according to Git's
  configuration before opening a recursive checkout. Start preserves each
  submodule's conditional global configuration and can fetch repositories
  retained after deinitialization.
- Prepared comparisons reject changes to effective replacement refs, grafts or
  shallow boundaries before opening a review or creating a reading draft.
- Start and Compare can open `topic/next` while a review of `topic` is
  saved. Ref collisions fail before changing the checkout. Save and Continue
  also reject collisions with `review-saved` or `review` before changing the
  checkout. Original edit refs and drafts survive an interrupted transfer.
- A failed checkout hook in Start, Compare or Continue can leave Git on the
  requested branch. These commands restore the original checkout when safe
  and keep any new work the hook left behind.
- Cleaning a branch by name preserves the edit bank and undo refs of branches
  nested under that name. Drafts for `topic` and `topic.md/next` can coexist.
- Finish, Undo, Save, Cancel, and step navigation protect ignored local files
  when the destination tracks the same path or has a file/directory conflict.
  This also covers opening a review that updates or replaces a submodule.
- On Windows, checkout protection and submodule file transfers also recognize
  non-ASCII case aliases under the C locale and Windows-generated short names.
- Step navigation and Finish protect local work in submodules even after the
  gitlink disappears from the index. Preview and saved reviews no longer
  capture an embedded checkout as a new submodule.
- Reviews can navigate, finish, undo, save and continue when a submodule
  becomes an ordinary directory. The parent can change the files it tracks,
  and each retained checkout keeps its own files and staged changes.
  When the parent stops tracking a file, the child can recover it even if
  Git removed its directories or neither commit contains the gitlink. Writes
  made during the handoff remain recoverable when temporary files live on
  a different filesystem.

## [0.10.0] — 2026-11-10

### Added

- **Review comments.** `git review comments` records observations in separate
  Local and Shared Markdown documents. Capture a general note or attach it to
  a file, side, line range or exact column selection. Browse the full prose and
  its historical diff, edit the Markdown directly, or delete and renumber
  entries while preserving the rest of the document.
- **Comment delivery and recovery.** Save and Continue keep both preparations.
  Finish keeps Local private and stages changed Shared at `.review/comments.md`
  alongside any code fixes, including when Shared is the only change. A
  conflicting delivery keeps the preparation available for inspection and retry
  through `comments prepare`. Undo restores the current preparations.
- **Guarded automation.** Use `--expect-state` to validate the displayed review
  inside an operation. Opt in to updated state from Next, Previous, Save and
  Continue with `--porcelain`. Comment clients can request owned paths with
  `comments paths --porcelain` and read the updated report from
  `comments add --porcelain`.

### Changed

- **Compare** resolves local branches, remote-tracking branches and tags
  explicitly. Whole and walkthrough modes compare the exact selected endpoints.
  Commit by commit follows the destination's first-parent history for commits
  exclusive to it. Compare reading drafts have their own identity and pin both
  endpoints. Closing a comparison retains Local notes automatically.
- Reduce Git process creation for status, navigation and comments, especially on
  Windows. Reuse metadata within operations and keep Save and Continue
  responsive by transferring comment ownership without rebuilding the full
  report. Keep the fresh checks before publishing changes.
- Read delivered Shared directly from the checked-out branch, even in a fresh
  clone. Prepare Shared from branch prose and keep it independent of the
  decision to restore Local notes from a previous review.

### Fixed

- Save leaves the review untouched when the return branch is checked out in
  another worktree, so you can free that branch and retry.
- When resuming Finish, reject unresolved conflicts introduced by the replay.
  Confirm an unmerged path with Git if keeping the version the replay left in
  the working tree.
- Preserve comment prose and line endings on Windows, accept Git's configured
  LF/CRLF checkout conversion for an unchanged delivery baseline, and support
  the macOS Bash 3.2 shell.
- Report Shared with unresolved index entries as unreadable. Stage the exact
  prepared Shared bytes and preserve concurrent edits or index changes for
  recovery.

## [0.9.0] — 2026-09-01

### Added

- **`git review ui` opens the terminal interface.** The TUI is a separate static
  binary with its own release; this verb hands the terminal off to it, resolved
  from `$GIT_REVIEW_UI` (a direct path to the program, the same idiom as
  `GIT_EDITOR`/`GIT_PAGER`) or `git-review-ui` on your `PATH`. It `exec`s rather
  than spawning a subshell, so signals and the exit code reach your shell with
  nothing in between. With neither found it refuses, printing the install path
  that fits the platform it is running on — it never installs or prompts on your
  behalf, and it does not need the network to explain why. `git review-ui` is the
  shell-friendly synonym.

## [0.8.0] — 2026-08-30

### Added

- **`reviewworkflow.advice` turns off the notes you already have.** Several
  commands end by naming a command or a flag that does the next thing, or by
  describing something that also travels as a porcelain record. In a terminal
  that is the answer; to a program driving the CLI it is prose about a button it
  already draws. Setting `git config reviewworkflow.advice false` (or exporting
  `GIT_REVIEW_ADVICE=0` for one invocation) drops exactly those. It is **on by
  default**, so a terminal loses nothing, and a note that both offers a command
  and reports state keeps the state and loses the offer. The four clients export
  the variable on every invocation.

- **`walkthrough draft --porcelain` and `walkthrough init --porcelain`** replace
  the human summary line with a `merged` record —
  `merged<TAB>kept<TAB>added<TAB>dropped` — so a caller gets the three numbers
  without parsing a sentence.

## [0.7.0] — 2026-08-27

### Added

- **`git review walkthrough guide [--team] [--delete]`, and there are now two
  authoring guides.** There used to be one, `.review/walkthrough-guide.md`,
  mentioned only inside the skeleton and in one stderr note. There are now two:
  that one (shared, committed) and your own,
  `<git-common-dir>/review-walkthrough-guide.md`, outside the versioned tree.
  **Both apply when both have content, and yours wins a contradiction.** The
  skeleton's bullet no longer hardcodes a path — it names whichever guides are in
  force, and says nothing when there are none.

  The command creates the file **empty** on purpose: there is no `build` that
  rejects a half-filled skeleton, so instructions left behind inside one would be
  read by the next agent as if they were your conventions. `--delete` only ever
  removes your own; the shared one is a tracked file (`git rm` and commit), and
  creating the shared one **inside a review** is refused — `finish` extracts with
  `git add -A`, so the file would leave in someone else's `review-fixes/`. That
  hole is the reason the whole feature exists.

- **`walkthrough init` updates instead of refusing.** A walkthrough gets written
  when the PR is finished, and then the PR keeps moving. Entries whose file is
  still in range keep their number, their *why* and their `> key`; files that
  entered arrive as `## ?.`; entries whose file left are dropped and named on
  stderr. `--force` still means "discard everything and write a blank skeleton".
  Only `init` — the reviewer's draft is written against a tip that `start`
  freezes, and that side has a whole mesh of messages built on "the file is
  there, I refuse".

- **A `> at: <blob>` anchor under each entry, stamped by `build`.** On the next
  `build`, entries whose file changed since then get named. It is the only thing
  that can detect a stale *why*: drift compares the **set of paths**, so a PR that
  keeps touching the files it already annotates passes green. It is a **note,
  never a failure**.

- **`init --stdout` and `build --from <file>|-`** — the author-side agent circuit,
  which only existed on the reviewer's side, the opposite of what the skeleton
  itself says. `build --from` takes no `--force`: build already rewrites the
  sidecar on every run, and the file is tracked.

- **A `walkthrough` record in `config --porcelain`**:
  `walkthrough<TAB><state><TAB><path><TAB><annotated><TAB><total>`, with state
  `in-sync|stale|unknown|absent`. The traffic light is **cheap and approximate**
  on purpose, and it excludes `.review/`, which is what keeps committing the
  walkthrough itself from marking it stale.

- **A draft knows when its review is over.** The `draft` record of
  `config --porcelain` gains an eighth field, `<state>` = `fresh` | `reviewed`.
  `reviewed` means a **completed** review of that branch covered the same tip the
  draft was generated against. It is additive: an older CLI does not emit it and
  every client reads the absence as `fresh`. **Nothing is deleted on its own** —
  neither `clean` nor `finish` touches the file; the state only changes where it
  is drawn.

- **`git review forget --draft --reviewed [--dry-run]`** is the broom for drafts
  whose review is over — the ones you cannot name, because a draft is spelled by
  its branch. It **skips** (and names) one a walk review is currently reading.

- **`git review list` enumerates the `review-fixes/*` branches**, under `fixes`,
  with what git can say about each (`nothing committed on it`, `already in the
  base`, `has commits the base does not have`, `no base set, cannot tell`), and no
  longer stops early with "no reviews in progress" when they are all that is left.
  They were the most frequent leftover — one per PR reviewed, forever — and the
  only state of the repository no surface named. `list --porcelain` gains a
  `fixes<TAB>name<TAB>current<TAB>session<TAB>state` record at a **constant**
  process cost.

- **`git review clean --fixes-only [branch]`** is the symmetry `--keep-fixes` was
  missing: it deletes only `review-fixes/*` and leaves the whole session standing
  — edit refs, the finish undo point, `--delta` markers. Passing both flags is an
  error.

### Fixed

- Restrict compare comment capture to Local and expose allowed destinations
  per operation through `comments status --porcelain`. Preserve comparison
  notes automatically when closing or cleaning the session.
- **`walkthrough draft --delta` no longer destroys prose.** Over an existing
  draft it discarded entries whose file fell outside the delta range **even when
  the PR was still changing that file**, and that prose does not come back — a
  draft lives outside git. The note also claimed something false ("the PR no
  longer changes these files"). Two questions are now separate: the range in force
  says which entries have to be there, the PR's range says which ones may be.

- **`walkthrough draft` updates instead of refusing**, with the same code `init`
  uses.

- **A reading order that is not written all the way through is never `reviewed`**,
  wherever the marker sits. Without that, starting over on a quiet branch landed
  on the same tip as the marker, and the blank skeleton you had just asked for was
  filed away as finished.

## [0.6.0] — 2026-08-11

### Added

- **`git review walkthrough draft` — a reading order for a PR that came without
  one.** The reviewer writes their own in the gitdir, outside the versioned tree,
  and the review reads it as if it were the author's. Three things matter: it
  **never touches your working tree** (`git status` does not change at any point,
  so `finish` cannot carry it into `review-fixes/`), the product does **not** fill
  the draft in or talk to any service, and a draft takes **precedence** over the
  author's walkthrough while it exists.

- **`git review forget --draft (<branch> | --all) [--dry-run]`**, and with it
  `forget` grows to three modes. `clean` used to prune every draft with no live
  `review/<src>` — including the one written in the first step of the documented
  flow (`draft` → fill it in → `--build` → `start`), where there is no review yet.
  `clean` now touches drafts in no namespace at all, and `forget` is what discards
  them: the same division that already governed `--delta` markers and saved
  reviews.

- **An optional authoring guide** that `init` and `draft` point at when it exists.

### Fixed

- Restrict compare comment capture to Local and expose allowed destinations
  per operation through `comments status --porcelain`. Preserve comparison
  notes automatically when closing or cleaning the session.
- **An empty draft no longer covers the author's walkthrough in silence.** "In
  force" and "the file exists" are two different questions, and there is now one
  function for each.
- **`git review continue` refuses** rather than overwriting a draft written while
  the review was paused.
- **Editing your own draft with the review open re-seats the cursor with a note**,
  instead of accusing `HEAD` of having moved.
- **`forget --draft` validates that its argument is a branch name.** Before this,
  `../../x` deleted any `.md` on disk.
- `list` marks `(draft)` on `step` and `whole` rows too, and `forget --saved` says
  it took the draft with it.

## [0.4.0] — 2026-08-07

### Fixed

- Restrict compare comment capture to Local and expose allowed destinations
  per operation through `comments status --porcelain`. Preserve comparison
  notes automatically when closing or cleaning the session.
- **Walk stopped costing a process per entry.** Four functions spawned an `awk`
  plus one or two `grep` for **every entry** of the reading order; each is now a
  single `awk`. The symptom that exposed it was not "the CLI is slow" — it was the
  VS Code panel timing out on every refresh, because `status --porcelain` is what
  it re-invokes and it was going past its 15 s ceiling. On Windows, where `fork()`
  is emulated, a 200-entry reading order went from **28.4 s to 2.4 s** end to end;
  `walkthrough build` went from 16.9 s to 2.2 s. Large PRs and the editor panels
  are what this is for.

## [0.2.1] — 2026-08-02

### Fixed

- Restrict compare comment capture to Local and expose allowed destinations
  per operation through `comments status --porcelain`. Preserve comparison
  notes automatically when closing or cleaning the session.
Four ways a path written in `.review/walkthrough.md` could stop being byte-equal
to the path git reports. Each failed **invisibly**: the entry simply vanished from
the reading order, or `build` reported the same file as both missing and extra. In
every case, `git review walkthrough build` heals an affected sidecar in place.

- **CRLF line endings.** A walkthrough committed with CRLF broke walk mode
  entirely for reviewers on Linux and macOS — `start` degraded to a whole review
  ("none of its entries apply to this review range"). It is invisible from
  Windows, where the bundled `gawk` reads in text mode and eats the CR, so a
  Windows author would ship a broken walkthrough without ever seeing it and every
  Linux/macOS reviewer silently lost the feature. If you hit this and blamed your
  walkthrough, it was the tool.
- **Non-ASCII paths.** git's default `core.quotePath` reported `src/café.js` as
  `"src/caf\303\251.js"`, so `init` wrote that escaped form into the skeleton and a
  literal path drifted against it. This one hides from anyone whose repository is
  ASCII-only, so it hit every Spanish, French and CJK codebase and nobody else.
- **A UTF-8 BOM**, which hid the `# Walkthrough` heading from the preamble reader
  — baking a duplicate heading into the file permanently — or hid the first entry
  outright.
- **Trailing whitespace** after a path in `## N. <path>`: one invisible space
  dropped the entry. `build` now also refuses an entry heading that is not in the
  exact `## N. <path>` form, instead of blaming the PR for drift.

Every surface that *prints* a path now does so unquoted as well — the `--step`
diffstat and both `git review preview` outputs were still showing
`"src/caf\303\251.js"`.

### Changed

- **`walkthrough build` preserves everything above the first entry.** It used to
  discard it; `start` and `compare` now print it as the heads-up. This applies to
  walkthroughs already committed, with no rebuild, because `start` reads the raw
  file from the tip — so free-form prose an author left above the first entry was
  invisible in the tool and becomes the first thing the reviewer sees.
