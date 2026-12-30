# git-review-workflow CLI reference

Complete command-line reference for git-review-workflow.

[Back to the README](README.md) · [Español](CLI.es.md)

## Validate a displayed review before an action

During an active review, `status --porcelain` includes an opaque `guard` record.
Automation and clients can pass it back as
`git review --expect-state <token> <command> [<args>]`. A mismatch exits with code
4 without executing the command; read the complete state again before deciding
what to do. Code edits do not invalidate the token. Existing invocations remain
unchanged. See [the state guard contract](contracts/review-state-guard.md).

For walk and step reviews, `next --porcelain` and `prev --porcelain` return the
complete updated `status --porcelain` report, plus `navigation moved|unchanged`
and an optional `notice` record at a boundary. Status advertises support with
`capability navigation-state`; clients must check this capability before using
the flag with an older CLI. Human output without the flag is unchanged.

Walk navigation replies can also include the current entry's explanation:
`why<TAB>present<TAB>N` followed by `why-line<TAB>ordinal<TAB>text`, or
`why<TAB>absent<TAB>0`. Ordinals start at 1; text escapes backslash, tab and CR
as `\\`, `\t` and `\r`. Decode each line and append LF to reproduce
`status --why <path>`. These records are optional and do not appear in ordinary
status. If absent or invalid, query `status --why` as before. See the
[navigation response contract](contracts/review-state-guard.md#respuesta-de-navegación).


With `save --porcelain`, automation can request the final panel state instead
of human output. Active status reports advertise `capability save-state`;
clients must check it before passing the flag to an older CLI. The response
starts with `save-state<TAB>1` and `status<TAB>2`, contains ordinary list and
config records prefixed with `list<TAB>` and `config<TAB>`, and ends with
`save-state<TAB>complete`. Without the flag, output and reporting cost are
unchanged. If saving succeeds but the final report fails, exit remains 0 and
the completion marker is omitted: query state again without repeating Save.
See [the Save response contract](contracts/review-state-guard.md#respuesta-opcional-de-save).

## Commands

> **How to read the syntax:** `<x>` is **required**, `[x]` is **optional**, and
> `a | b` means **pick one, not both**.

Every command is a verb under `git review`. Run `git review -h` for the list, or
`git review <verb> -h` for one verb's details.

`git review-ui` is the shell-friendly synonym for launching `git review ui`.

| Command                                                                                                                                      | What it does                                                                                                                                                                                                                                                                                                                                                       |
|----------------------------------------------------------------------------------------------------------------------------------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `git review [-h \| --version]`                                                                                                               | List all verbs or print the installed version.                                                                                                                                                                                                                                                                                                                     |
| `git review ui`                                                                                                                              | Open the terminal interface for the current repository.                                                                                                                                                                                                                                                                                                           |
| `git review doctor` | List every `git-review` that git can find, in the order it looks for them, with the version and install method of each, and say which one runs. Exits 1 when another copy runs first or sits unused on the `PATH`, and prints the command that removes it. |
| `git review start [<branch>] [<base> \| --base <base> \| --delta \| --from <commit>] [--step \| --no-walk \| --keys] [--local \| --offline]` | Fetch `origin`, then stage the PR diff on a new `review/<branch>` branch (omit `<branch>` to review the current branch; enters walk mode if the PR carries a walkthrough; `--keys` restricts walk to entries marked `> key`; `--local` reviews your local branch but still diffs against origin's base; `--offline` also skips fetching and uses your local base). |
| `git review compare <a> <b> [--step \| --no-walk \| --keys]`                                                                                 | Stage the diff between two commit-ish (tags, commits, branches) read-only, to read or walk it. `git review finish` refuses — there is nothing to write back.                                                                                                                                                                                                       |
| `git review walkthrough (init [--base <base>] [--force] [--stdout] [--porcelain] \| build [--check] [--from <file> \| --from -])`                                 | Author a reading walkthrough for the current branch's PR — a guided order of the changed files with a note on each, committed as `.review/walkthrough.md`. Run `init` again after the PR moves on and it **updates** what is there: entries whose file is still in range keep their number, their why and their `> key`, files that entered the range arrive as placeholders, and entries whose file left it are dropped and named (`--force` discards the lot and writes a blank skeleton instead). `build` stamps a `> at:` anchor under each entry, so a later `build` can name the whys written against a version of their file that no longer exists — a note, never a failure. `--stdout` prints the skeleton instead of writing it and `--from` installs a filled-in one from a file or standard input, so an agent can write the reading order without touching your working tree. |
| `git review walkthrough draft [--local \| --offline] [--delta] [--force] [--stdout] [--porcelain] [--] [<branch>]`<br>`git review walkthrough draft --build [--from <file> \| --from -] [--local \| --offline] [--delta] [--force] [--] [<branch>]`                                               | Write your own reading order for someone else's PR, kept out of the working tree — nothing is staged, committed or undone, and running it again updates what is there instead of refusing. `git review start` then reads it instead of the PR's walkthrough. `--build` validates and renumbers it. `--stdout` prints the skeleton instead of writing it (nothing is created anywhere), `--porcelain` replaces the summary line with a `merged` record of what was kept, added and dropped so a caller can write its own sentence, and `--build --from` installs a filled-in one from a file or standard input, so an agent can write the reading order without touching your gitdir.                                                                                                                                 |
| `git review walkthrough guide [--team] [--delete]`                                                            | Create or remove an authoring guide: prose about **content** — which entries deserve `> key`, how to write a why, what belongs in the heads-up. Bare, it creates **yours** (`<git-common-dir>/review-walkthrough-guide.md`), outside the working tree, so it is never staged, committed or extracted by `finish`. `--team` creates the repository's shared one (`.review/walkthrough-guide.md`, committed with the code) and is refused inside a review. `--delete` removes yours; the shared one is a tracked file, so that is `git rm` plus a commit. Both are created **empty** — the command prints what to write, so nothing left in the file can be mistaken for the conventions. |
| `git review next` / `git review prev`                                                                                                        | Move a `--step` or walkthrough review to the next / previous entry.                                                                                                                                                                                                                                                                                                |
| `git review status [--porcelain \| --why <path>]`                                                                                            | Show the state of the review on the current branch (`--porcelain` for machine-readable output, including a `finish` record when a closure is mid-conflict; `--why <path>` for a walkthrough entry's explanation).                                                                                                                                                  |
| `git review list [--porcelain]`                                                                                                              | List every review in progress and every saved one (current branch marked `*`; `--porcelain` also reports unresolved finishes as `pending` or `conflict`).                                                                                                                                                                                                          |
| `git review save [--porcelain]`                                                                                                                            | Pause the current review as `review-saved/<branch>` and return to where you started.                                                                                                                                                                                                                                                                               |
| `git review continue [--porcelain] [branch]`                                                                                                               | Resume a review saved with `git review save`.                                                                                                                                                                                                                                                                                                                      |
| `git review finish [--onto-source \| --update-source] [--resume \| --abort [--force]]`                                                                          | From a `review/*` branch, extract your edits onto `review-fixes/<branch>` (or the PR branch); `--abort` undoes the last finish.                                                                                                                                                                                                                                    |
| `git review finish --workspace [<directory>] [--resume]` | Close an active review with corrections staged in an independent checkout. |
| `git review preview [--stat]`                                                                                                                | Show the edits you have made so far — the diff `finish` would extract — without committing or switching branch.                                                                                                                                                                                                                                                    |
| `git review abort`                                                                                                                           | Cancel the current review and return to where you started.                                                                                                                                                                                                                                                                                                         |
| `git review clean [--keep-fixes \| --fixes-only] [branch]`                                                                                   | Delete the `review/*` (and by default `review-fixes/*`) branches for `<branch>`, or all of them; `--keep-fixes` leaves `review-fixes/*` alone, `--fixes-only` takes only those.                                                                                                                                                                                    |
| `git review forget --delta ([--] <branch> \| --all \| --stale [--dry-run])`                                                                  | Discard the `--delta` marker for one branch, all of them, or only stale ones.                                                                                                                                                                                                                                                                                      |
| `git review forget --saved ([--] <branch> \| --all) [--dry-run]`                                                                             | Discard a review saved with `git review save`.                                                                                                                                                                                                                                                                                                                     |
| `git review forget --draft ([--] <branch> \| --all \| --reviewed) [--dry-run]`                                                                             | Delete a walkthrough you drafted for someone else's PR.                                                                                                                                                                                                                                                                                                            |
| `git review config [<key> [<value>]] [--unset <key>] [--porcelain [<branch>]]`                                                               | Read or write the product's config (`base`, `remote`); `--porcelain` also lists candidate branches to review.                                                                                                                                                                                                                                                      |

## Isolated review workspaces

`git review start` and `git review compare` stage the selected diff in the
current checkout by default. Use `--isolated` to open a linked checkout for
one review, or set `git config reviewworkflow.checkout isolated` for the
repository, including reviews opened from a client. `--in-place` overrides
that setting for a single invocation.

With isolation enabled, you can start from a checkout with local changes.
Continue the review from the printed path. The `review-checkout` output
record from Start, Compare or Continue carries its absolute path. In an
isolated review, `save` and `abort` leave the review files and index on disk, and
`continue` restores the saved review in a fresh linked checkout. Linked
checkouts honor the sparse patterns inherited from Git and keep the full
reviewed tree in the index. Start and Compare preserve changes made by
successful checkout hooks. Isolated Start resolves the base and remote in the
checkout that opened the review, including configuration conditional on that
branch or Git directory.

A plain `git review finish` from a linked review stages the result in a new folder.
`finish --onto-source` from a linked review checks out the PR branch in a
fresh linked directory.
`--update-source` additionally fast-forwards the local branch after staging
the corrections. Both refuse if the PR branch is already checked out elsewhere.
Finish transfers the exact staged tree to the PR checkout. It writes the
Shared delivery there even when the sparse patterns omit its path. Undo
checks the branch, its checkout, and the comment preparations before releasing
the branch. For either destination, it detaches the output at the reviewed tip
and preserves its files and index. Undo restores the previous tip after a
fast-forward and keeps a branch created by Finish at the reviewed tip.

From a subdirectory, Preview, Save and Finish still include changes across
the checkout. An explicit relative `finish --workspace` destination is
resolved from the directory where you run the command.

`next` and `prev` move the reading cursor without checking out a commit in
either mode.
A commit-by-commit review opened with git-review 0.10 or earlier (a numeric
`reviewstep`) cannot be finished, saved, or navigated with this CLI. Finish
that session with git-review 0.11, or discard an active one with
`git review abort` and a saved one with `git review forget --saved`.
`list` still shows it. Start a new review to navigate commits.

To close the session as well, use `git review finish --workspace` from the
active review. The command chooses a new folder, or uses the directory you
provide. It stages corrections and prepared Shared in the new
checkout, retains Local privately and marks the original session closed. The
original checkout and index stay intact. The output starts at the reviewed tip,
so your corrections apply without conflicts, and it is removed if it cannot be
completed. If Finish stops after completing it, run `git review finish --resume`
from the original review. Accept the output with `git review clean --keep-fixes <branch>`.
Clean verifies the output before removing Undo. If the output cannot be
verified, the review and its recovery state stay in place. For a review
opened in the current checkout, acceptance also checks for new work and
returns to the starting branch or detached commit with a clean index.
For older sessions, Git's reflogs can identify a detached starting commit.
If that evidence is unavailable, Undo preserves your edits so you can finish
in the current checkout.
The independent output retains the exact delivered tree at
`refs/review-workspace/finish-tree`, including after
acceptance. For a linked review, acceptance leaves the review directory and its
contents on disk.
Run `git review finish --abort` from the original review to reopen it
and keep the output folder and its edits. Undo restores the Shared preparation
from the blob originally staged by Finish.

Transfers through an independent repository require the original Git objects
and the repository's own shallow boundary. With effective replacement refs,
grafted history or a custom shallow file, the CLI refuses the transfer and
preserves the active review and any existing output. A review opened or saved
with those overrides keeps that restriction after they are removed. Use the
current-checkout workflow to finish a review that needs local history overrides.

The effective fetch and push URLs of the source remote, if configured, are
preserved under `origin` in independent repositories, including when resuming
Finish. For a managed linked review, relative URLs are resolved from the
checkout that opened it. All repository objects needed for the pinned range
are copied locally. Workspaces do not mark the source branch as reviewed for
a subsequent `--delta`.

## Review comments

Comparisons accept **Local** comments only. Their saved Markdown is retained automatically when the comparison is closed with `abort` or removed with `clean`; code edits are discarded. No Save comments action is needed. In reviews, choose Local or Shared on each capture. Clients obtain the permitted destinations from `comments status --porcelain`; a sole destination is sent automatically without a selector.

During a review, keep independent Markdown documents for **Local**
observations and **Shared** comments intended for the PR. Both preparations live
under the review's gitdir: writing a comment does not stage or save code.
Choose the document on every capture; there is no remembered destination.

Local and Shared coexist: choosing a destination only decides where the new
comment goes. Local is private; Shared is intended to be shared with the PR.
Shared's private preparation during a review is still Shared, not a Local document.
The separate question **Continue a previous review?** decides whether to restore
previous Local notes or keep them separate. Shared comes from the current branch
in either case; that choice does not replace one document with the other.

```sh
git review comments add --document local --text 'Why retry this operation?'
git review comments add --document shared --path src/api.ts --side head \
  --start-line 12 --end-line 16 --stdin < questions.md
git review comments status
git review comments status --all --porcelain
git review comments renumber --document shared
```

Without `--text` or `--stdin`, `add` opens the configured Git editor
(`git var GIT_EDITOR`). Empty or whitespace-only text without images cancels. Shell quotes,
backticks and `$()` inside text are data. To create a document before writing,
use `init --document local` or `init --document shared`; repeating it does not
truncate an existing file. Open the absolute path reported by `status` in your
usual Markdown editor to edit, move or delete entries.

### Images in comments

`add` takes one image per `--attach <file>`, as many as needed, with or
without text: PNG, JPEG, GIF or WebP up to 5 MiB each, recognized by their
bytes, not their extension (SVG is refused because it can carry scripts). Each
image is stored next to the document as `assets/<sha256>.<ext>` and shown after
the text as `![name](assets/<sha256>.<ext>)`, so the Markdown preview of any
editor finds it. An invalid image refuses the whole comment before anything is
written.

```sh
git review comments add --document shared --text 'The button overlaps the title.' \
  --attach before.png --attach after.png
```

The images travel with their document: a finished comparison keeps them in its
result, `finish` stages the ones that Shared shows in `.review/assets/` next to
`.review/comments.md` (and `finish --abort` takes them back), and a review of a
branch that carries them brings them back to its Shared. Clients discover the
option through `comments-add-attach 1` in `comments status --porcelain`; the IDE
clients accept pasted, dropped and picked images, and the terminal client takes
a path.

`comments add --porcelain` optionally returns a `comments-add-result` version 1
envelope with the review guards before and after the write and the current
Comments report. Clients discover it through `comments-add-reply 1` in
`comments status --porcelain`. When a successful write yields no complete
envelope, refresh the displayed state without repeating the write. Without the
flag, `add` prints the absolute document path.

To append to the current document, pass the form's `--expect-context` and
omit `--expect-document`. The CLI captures the document revision under its
lock and rechecks it immediately before publishing. Pass both guards when
the operation depends on a specific document revision.

| Command after `git review comments` | Purpose |
|-------------------------------------|---------|
| `paths --porcelain` | Report the active session’s owned editor paths without loading comment bodies or history. Requires a displayed review guard check; see [the paths contract](contracts/comments-paths.md). |
| `status [--porcelain] [--context <id>]` | Inspect identity, both documents, counts, diagnostics and delivery state. Outside a session, enumerate retained results and saved preparations. |
| `init --document <local\|shared> [context-options] [guards]` | Create only the chosen document, if absent. |
| `add --document <local\|shared> [context-options] [location-options] [--text <text>\|--stdin] [guards]` | Append one entry; repeated locations remain separate entries. |
| `delete --document <local\|shared> [--entry <ordinal>] [--context <id>] [guards]` | Delete one entry or the chosen prepared/retained document; keep delivered copies. |
| `renumber --document <local\|shared> [--context <id>] [guards]` | Number real `## N. Title` entries in physical order, preserving bodies, metadata and line endings. |
| `entries --document <local\|shared> [--context <id>] --porcelain` | List entries by physical ordinal and document revision, including scope and complete bodies as escaped lines. |
| `diff --document <local\|shared> --entry <ordinal> [--context <id>] [--porcelain] [guards]` | Show the code captured by that entry's original object IDs; porcelain returns trees, blobs and coordinates. |
| `save [--expect-context <token>] [--expect-local <revision>] [--expect-shared <revision>]` | Save an optional local checkpoint and continue comparing. Preserves any legacy Shared preparation. |
| `prepare --context <id> [--check [--porcelain]] [guards]` | Inspect or retry a pending Shared delivery after code extraction. |

`context-options` are `--context <id>`, `--new-context` or `--use-context <id>`;
choose only one. A new context can be declared before making new unsaved edits.
When identity is ambiguous, explicitly create or choose a context. Multiple
retained contexts require selection; the CLI never chooses the newest one.
Copying a known portable context to a different branch with incompatible history
also requires this choice; renaming a branch with compatible history does not.
Choosing a new context at that prompt keeps incoming Shared prose and entry
references, changes its document identity and starts Local separately. Continuing
explicitly restores the previous Local while still taking Shared from the branch.
A fresh clone without private context history can read imported Shared normally.

`comments status --porcelain` supplies distinct review descriptions with creation
dates when available, document counts and the last reviewed commit subject.
Clients display those details while keeping context tokens internal.

Comment identity uses the full merge-base selected by Start and keeps it for
the session. Remote reviews use the fetched base even if your local base branch
is behind. A new branch after a merge starts fresh instead of adopting an
inherited `.review/comments.md` context. Shared is prepared from the reviewed
branch, never from an older private Shared result. Author replies and removed
entries therefore take effect on the next review.

Outside a review, `comments status`, `entries` and `diff` read Shared directly
from the current worktree's `.review/comments.md`, including after cloning or
checking out a branch with no private review history. The panel places Comments
between Walkthrough and Compare. Adding comments requires an active review or
compare; repository Shared is read-only through comment controls outside reviews.
When repository Shared and a saved preparation coexist, the main panel shows
repository Shared. Local still comes from the saved session, even when both
documents have the same context or an older Local result exists. The context
keeps its saved custody and permissions; `--all` also exposes the private Shared
preparation. Continue resumes the saved preparation, including deletions.

An unresolved Git merge of `.review/comments.md` reports an unreadable revision
and a diagnostic instead of an entry count. Resolve and stage the merge before
reading its entries or historical diffs through the CLI.

`add` uses the highest existing entry number in the chosen document plus one,
or 1 if it has no entries. Gaps, duplicates and physical order do not change this
rule; existing entries keep their numbers. Headings inside code fences, quotes
or HTML comments do not count.

`location-options` are `--path <path>`, `--side base|head`,
`--start-line <n> --end-line <n>`, `--start-column <n> --end-column <n>`,
`--base <OID> --head <OID>`,
`--base-path <path> --head-path <path>` and `--unversioned`. Paths are relative
to the repository root. Lines require a path and side; line endpoints and
explicit object IDs must be supplied in pairs. OIDs must be full commit/tree
IDs. A file or selection on the editable side without explicit OIDs uses the
range that opened the checkout. This includes the full PR in a new commit-by-commit
review. Pass `--base` and `--head` to capture a particular historical diff.
General comments and the `base` side without explicit OIDs use the current
reading range. The CLI marks modified working content as unversioned and keeps
only the comment, its location and its revision references.

Columns are optional, 1-based UTF-16 code units (a tab counts as one unit).
With columns, both positions are endpoints and the end is exclusive: selecting
characters 3 through 5 on line 12 uses `--start-line 12 --end-line 12
--start-column 3 --end-column 6`. Without columns, lines remain inclusive.
Both columns must be supplied together; empty or reversed selections are rejected.

`guards` are `--expect-context <token>` and `--expect-document <revision>`, from
`status --porcelain` or `entries --porcelain`. They protect the original session,
cursor and document bytes/presence, including `absent`. An unreadable document
reports `unreadable` and a diagnostic; resolve the read error before writing.
With `comments diff --expect-document`, the ordinal is read from those exact
document bytes. A replacement during the read returns exit 4 without a diff.
All commands support `-h`/`--help` and `--`; option values are separate arguments
and may start with a dash. The terminal user may omit guards to use current state.

`save`/`continue` preserve both preparations while pausing a review. Session
`abort` discards new preparation and keeps previous retained results; comparison
notes are retained automatically when closing or cleaning a compare. `comments save` remains available as an optional CLI checkpoint. A successful `finish` retains
Local privately and leaves changed Shared prose at
`.review/comments.md` on the output branch, staged together with code edits,
without committing or pushing it. Only the delivered file is staged; retries
preserve other index entries and refuse to overwrite concurrently staged comments.
Delivery stages the exact prepared blob and records the same revision for recovery.
When Git enables text conversion for the path, LF/CRLF checkout differences alone
do not block delivery. Prose, spaces and final-newline changes still conflict;
the comparison runs no content filters and delivery stages the prepared bytes.
Concurrent changes to the preparation, destination or index preserve the preparation
and leave the delivery recoverable instead of discarding unshared prose.
After delivery and recovery metadata are published, the editable private Shared
preparation is removed. Failed delivery preserves it for retry. Completed-review
cleanup keeps Local results and repository Shared accessible. Private Local
results remain editable; repository Shared offers reading and historical diffs.
Save/Continue keeps both preparations, including deleted entries. Finish/Undo
preserves the current preparation; Cancel discards this pass, including its
deletions, without changing comments already committed on the source branch.

If Shared delivery conflicts after code extraction, `finish` returns `1` and
records the code output. Inspect `prepare --context <id> --check`, then edit
prepared and destination prose to the same desired content. Retry with
`prepare --context <id>` or `finish --resume`; code extraction is not repeated.
There is no forced overwrite of concurrent prose. `finish --abort` restores the
review's code, removes its staged Shared delivery, and returns both current comment
documents to the review preparation. It also restores the previously retained
result (or its absence), so cancelling the review afterward discards this pass's
comments and preserves only what existed before it.

Comments commands return `0` on success/cancellation, `1` for usage, I/O or a
prose conflict, `2` without a compatible session, `4` for stale guards, and `5`
when required historical code is missing. Historical queries never substitute
current code or fetch missing objects. A missing working file does not prevent
opening available history. Diagnostics do not block code navigation.


### Deleting a comment document

Use `git review comments delete --document local` (or `shared`) during an active
review or compare, or add `--context <id>` to choose a retained result after
Finish. After delivery, only retained Local or pending Shared preparation can
be deleted through these commands. This deletes the chosen private copy; an already delivered
`.review/comments.md` is preserved. Deleting retained Shared also dismisses its
pending delivery. The command accepts `--expect-context` and `--expect-document`
guards. Local and Shared remain independent.

Add `--entry <ordinal>` to delete just one comment, identified by its physical
position in `entries --porcelain`. The other comments retain their numbers,
text, metadata and order; no renumbering is performed. This keeps the document
present even when its last entry is removed, and preserves any pending delivery.
Clients offer this deletion in the comment browser and keep it open afterward.
General comments do not offer Open diff.

`entries --porcelain` includes the complete comment as `comment-body` records
(one escaped line per record), and `comment-scope` distinguishes General, file
and selected lines with the original side. These queries do not require the
Markdown document to be open in an editor. IDE and terminal viewers show excerpts
in the list and the full comment before opening its original changes; selected
lines are identified on the recorded version.

## Terminal UI

Run the visual terminal interface from inside a repository:

```sh
git review ui
```

On network mounts whose file notifications are unreliable, set a minimum
refresh interval. Every normal refresh resets that floor, so this does not add
polling while notifications are arriving:

```sh
git config reviewui.pollseconds 45
```

## Tab completion

Homebrew configures completion automatically. For a manual installation, tell
your shell to load the matching file on start. Replace
`/path/to/git-review-workflow` with where you downloaded the project.

```sh
# bash — in ~/.bashrc
source /path/to/git-review-workflow/completions/git-review-workflow.bash

# zsh — in ~/.zshrc
source /path/to/git-review-workflow/completions/git-review-workflow.zsh

# fish — copy it as git-review.fish, the name that fish looks for (no config line)
cp /path/to/git-review-workflow/completions/git-review-workflow.fish \
    ~/.config/fish/completions/git-review.fish
```

Then open a new terminal. Typing `git review ` and pressing **Tab** offers the
verbs; `git review start ` offers your branch names. The suggestions come from the
installed `git review`, so they follow its version without touching these files.

<details>
<summary id="git-review-start"><code>git review start</code></summary>

Has two independent axes — **range** (where the review starts) and **layout**
(`--step` or not), which compose freely.

- `<branch>` — the branch to review. **Omit it to review the branch you currently
  have checked out** — git's own default (like `push`, `status`, `log`). It only
  resolves the name; the mode is still chosen by flags, so pair the omitted branch
  with `--local` to review your local work. Without `--local` it reviews
  `origin/<branch>` — if that differs from your checked-out branch you get a note,
  since you would be reviewing a different snapshot than you have. With no branch,
  fails on a detached HEAD or while on a `review/*` branch.
- Start runs the remote's configured fetch in a temporary Git view. Git uses
  that view to resolve selectors such as `origin/main~1`, `@{upstream}`,
  `origin/checkpoint@{0}`, and `main-worktree/HEAD`, including refs outside
  `refs/remotes/` and the private refs of linked worktrees.
  The view preserves the effective order of conditional global includes,
  worktree configuration and options supplied with `git -c` or
  `GIT_CONFIG_COUNT` for each repository, including recursive submodule
  fetches. Worktree and command options retain their Git scopes.
  The selected branch and named base can also be fetched outside a
  single-branch refspec. The real repository keeps its branches, tags,
  reflogs, and `FETCH_HEAD`. If the fetch would change the shallow boundary or
  the replacement refs Git uses, Start asks you to fetch manually before
  preparing the review. A base branch name has priority over an identical Git
  abbreviation such as `tags/release`. Preparation pins the tip, base and any
  `--from` commit before offering reading layouts. If the repository's shallow
  boundary, grafts or effective replacement refs change after preparation, run
  the preparation again to see the new range.
- Start honors Git's submodule fetch configuration. It can fetch missing
  submodule commits during preparation while leaving their checkouts in place.
  This includes initialized nested submodules and repositories retained after
  deinitialization. Opening the review follows `submodule.recurse`.
  `--offline` keeps all fetches disabled.
- If switching to the review or staging its diff fails, Start tries to restore
  the original checkout and remove the temporary branch and range ref. If
  restoring it could overwrite new work, such as changes written by a checkout
  hook, Start keeps the branch and reports the incomplete opening. Downloaded
  Git objects may remain available for a retry.
- `base` — commit-ish to diff against: a branch, a **tag**, or a commit. Taken
  from `reviewworkflow.base` (see below); a positional argument overrides it.
  **Required for a full review** — there is no built-in default, so a full review
  with no base set fails and asks you to configure one. `--delta` and `--from`
  set their own starting point. When the configured base is available, it helps
  exclude changes already merged into the branch. An explicit base cannot be
  combined with `--delta` or `--from`.
- `--base <base>` — the base to diff against, as a flag. Use it to pass a base
  while letting `<branch>` default to the current branch — e.g.
  `git review start --base develop` reviews the branch you are on against
  `develop` (the lone positional is always taken as `<branch>`, so the flag is how
  you reach the base without naming the branch). Cannot be combined with a
  positional base.
- `--delta` — review only the commits added **since your last review** of this
  branch, instead of the whole PR. Perfect for re-reviewing an updated PR. A
  **completed** review keeps its recorded tip through `git review clean`; an
  **abandoned** start (cleaned or aborted without finishing) rolls the marker
  back so `--delta` never skips commits you never reviewed. Discard the marker
  explicitly with `git review forget --delta`.
- `--from <commit>` — review only the commits **after `<commit>`**. Handy when
  there is no recorded review to delta from, or to pick an exact starting point.
  Mutually exclusive with `--delta`.
- `--step` — review the range **one commit at a time** (combine with `--delta`
  or `--from` to read just those commits). The entire selected diff is staged.
  `git review next` and `prev` move the reading cursor. Edit and test the full
  PR in this checkout. Finish collects your corrections from this same folder.
- **Walk mode (automatic).** If the PR carries a walkthrough
  (`.review/walkthrough.md`, written by the author with
  [`git review walkthrough`](#git-review-walkthrough)), `git review start` enters
  **walk mode**: the very same staged, editable whole-PR review, plus a guided
  reading cursor over it. It prints the author's heads-up — what is delicate in
  this PR, read once before the first file — then the first entry: a file and the
  author's note on why it matters, labelled `(key)` when it is one of the few the
  author flagged as essential. You move through the reading order
  with `git review next` / `git review prev`. The cursor is *only* a reading
  position: it never stages, resets or hides anything, so you edit and
  `git review finish` exactly as in a whole review. The entries are filtered to
  the review's actual range, so a walkthrough that no longer matches (e.g. an old
  one under `--delta`) simply degrades — a broken or stale walkthrough **never**
  fails a review; at worst it falls back to a plain whole review with a note. A
  file that changes in the range but has no entry of its own — a stale
  walkthrough is the common case — is not left out either: it is appended to the
  end of the reading order, marked `(uncovered)` instead of `(key)`, so a review
  never reaches `git review finish` with PR files you never saw — including the
  committed walkthrough itself, which joins that same uncovered tail: a
  walkthrough can never annotate itself, but it is content the PR adds like any
  other file, so it is never the one file no review shows you.

  A walkthrough leads only the range it was written for. One that is the same
  where the PR starts (its merge-base with the base) came with that history —
  typically the merge of the PR that wrote it, now in the base — and its whys
  describe changes that already shipped: `start` reviews without it, says so
  in a note, and offers a draft of your own instead. A walkthrough that
  annotates fewer than four in five of the files it could (everything outside
  `.review/`) still opens walk mode, with a note that counts how few it covers
  and the `walkthrough draft` command to write your own.
- `--no-walk` — ignore any walkthrough and review the whole diff plainly. `--step`
  also takes precedence over walk (they are two spellings of the same layout
  axis), so `--step` wins with no error — it just prints a note that the PR's
  walkthrough is being ignored (silenced by also passing `--no-walk`).
- `--keys` — walk mode restricted to entries marked `> key`. The reading
  cursor, `next`/`prev`, and status list those essential files (in
  walkthrough order), then every file outside `.review/` that the walkthrough
  has no entry for, marked `(uncovered)`: an entry without `> key` was judged
  not essential, a file with no entry was never judged, and a keys reading
  that hid it would claim more than the walkthrough says. With a walkthrough
  that covers the PR, that tail is empty. Requires a walkthrough with at least
  one key in range;
  cannot be combined with `--step` or `--no-walk`. The full PR is still staged —
  only the guided path is shorter. A focused first pass, not a claim that the
  rest of the PR does not matter.
- `--local` — review your **local** `<branch>`, including unpushed commits,
  instead of `origin`'s copy. The base is a different concern — it's the shared
  merge target — so it is still fetched and diffed from `origin`'s copy even
  under `--local`; only your local branch changes. Lets you review your own
  work before pushing. It keeps its own `--delta` marker, separate from the
  remote one, so local and remote reviews of the same branch name never
  overwrite each other's progress.
- `--offline` — like `--local`, but also skips fetching entirely and resolves
  the base from your local branches too, for the rare case where you have no
  network access at all. Implies `--local`.
- Always updates from `origin` first and **fails** if it cannot (unless
  `--offline`). Without `--local`/`--offline` the review is built from
  `origin/<branch>`, never a stale local copy. If a local branch of the same
  name points somewhere else, it prints a note: the review reflects the remote,
  not your checkout, and a later `git review finish --onto-source` would refuse
  until your local branch matches.
- Refuses to run if you have local changes (tracked **or** untracked, non-ignored
  files in the parent working tree)
  — start from a clean branch.
- **Merges of the base branch are excluded.** If the author merged the base
  (e.g. `develop`) into the PR, that merged-in content is left out of the review
  in every mode, so you only see the author's own changes.
- `--` ends option parsing, the usual git convention: everything after it is
  treated as a positional argument, so a branch whose name starts with `-` can
  still be reviewed (e.g. `git review start -- --weird develop`).

</details>

<details>
<summary><code>git review compare</code></summary>

Stage the diff between two commit-ish — two tags, two commits, two branches — as
one read-only review, so you can read it inline or walk it commit by commit with
the same UX as a real review, without `git diff | less`.

```sh
git review compare v1.0 v2.0          # stage the diff between two releases
git review compare v1.0 v2.0 --step   # ...and walk it commit by commit
```

- It diffs `<a>..<b>`: `<a>` is the lower bound (where the review starts), `<b>`
  the tip whose content fills the working tree. Both are resolved to commits, so
  tags and raw SHAs work, not only branch names.
- It is **read-only by design**. The whole edit→finish half of the workflow needs
  a writable branch to write back to, and a tag or a commit is not one — so
  `git review finish` on a compare refuses explicitly ("this review is read-only,
  there is nothing to write back"). Use `git review abort` to end it.
- `--step` reads commits reachable from `<b>` but not `<a>`, following the first-parent history and skipping merges and their side branches. Each step compares a commit with its parent. For diverged revisions, this can differ from the whole diff between their contents. Navigate with `git review next` / `git review prev`.
- Whole diff and walkthrough compare the exact contents of `<a>` and `<b>`, without substituting their merge-base. `git review compare <a> <b>` uses locally available refs without fetching or using `reviewworkflow.base`.
- If `<b>`'s tree carries a walkthrough, `compare` enters walk mode too, just like
  `git review start`, and stays read-only. `--no-walk` opts out.

Compare keeps both original revision names and their resolved commit IDs in `status`, in every reading mode and after saving/resuming. Moving a branch later does not change the comparison already opened.

In the interactive flow, **What do you want to review?** asks for `<b>` first. **Compare against what?** asks for `<a>`. Each branch name appears once. For each branch, you can choose the local version, a remote-tracking copy from the last fetch, or fetch the current version from that remote. The refresh uses the fetch refspec to find the branch behind a renamed tracking ref. Tags are listed after the branches, newest version first, and are used as they are in the local repository, without asking for a version. You can also enter a commit or an exact ref. Compare fetches only the branches selected for refresh and uses the same two pinned commits to offer reading layouts and open the diff. Compare's fetch leaves local branches and refs like `origin/feature` in place.

Remote preparation preserves the parent repository's `FETCH_HEAD` and honors
Git's submodule fetch configuration. If the shallow boundary, grafts or
effective replacement refs change after preparation,
prepare the comparison again before opening it or creating its reading draft.

Only usable walkthroughs and keys appear, alongside creating, resuming or updating your own reading order when needed. These drafts are independent of Start drafts and work with branches, tags and commits, without a configured base.

```sh
git review walkthrough draft --compare -- v1.0 v2.0
# Fill the reported draft; <draft-id> is its comparison identity.
git review walkthrough draft --build --compare -- <draft-id>
git review compare --draft -- <draft-id>
```

The draft stores both resolved commits as full object IDs in the repository's format (SHA-1 or SHA-256). **Validate and start** uses those pinned endpoints, even if the named refs have moved. Reopen Compare with the original selectors to update the draft for their current endpoints; annotations for files still in range are preserved. Swapping the endpoints creates a separate reading order. `config --porcelain --compare -- <draft-id>` reports the stored range's offers.

</details>

<details>
<summary id="git-review-walkthrough"><code>git review walkthrough</code></summary>

The one thing neither git nor GitHub offers: an **author-written reading order**
over a PR. As the author (often an AI coding agent), you set the order in which
the changed files should be read and annotate each with *why* it matters; a
reviewer who runs `git review start` on the PR is then dropped into
[walk mode](#git-review-start) and reads it in that order.

The walkthrough is a committed sidecar, `.review/walkthrough.md` — plain Markdown,
readable on GitHub, that merges with the PR. There are two subcommands:

```sh
git review walkthrough init     # write a skeleton listing every changed file
# ...fill in the order and the whys...
git review walkthrough build    # validate, order by your numbers, renumber 1..N
```

- `init` writes a deterministic skeleton with **every file** changed vs the base
  (the same range a reviewer will see), each as `## ?. <path>` plus a
  `<!-- why: -->` placeholder, headed by a `## Heads-up` section with its own
  placeholder. `--base <base>` overrides `reviewworkflow.base`.
- **A walkthrough that arrived with a merge is not reconciled, it is replaced.**
  Your PR merges, the sidecar travels into the base with it, you branch again and
  touch one of the same files: that entry still carries a why about a change that
  already shipped. `init` asks git whether the tip that wrote it is already in the
  base, and when it is, writes a fresh skeleton and says so — no `--force` needed,
  because the file is tracked and the old one is one `git checkout --` away. The
  panel calls that state *from a merged PR* rather than *may be out of date*:
  nothing fell behind, it belongs to a range that closed.
- **Run `init` again whenever the PR moves on.** A walkthrough is written when the
  PR is finished, and then the PR keeps changing — review comments come back and
  three more files change. `init` over an existing walkthrough **updates** it:
  every entry whose file is still in range keeps its number, its why and its
  `> key`, files that entered the range arrive as `## ?.` placeholders to fill in,
  and entries whose file left it are dropped and named on stderr (they are in git;
  `git checkout -- .review/walkthrough.md` brings them back). `--force` is the
  other direction: discard everything and write a blank skeleton.
- You (the author) do only the non-mechanical part: replace each `?` with an order
  number and each placeholder with a short note.
- **`## Heads-up`** is the one thing a reviewer reads before opening a file: the
  invariants this PR can break, the subtle or risky parts, what to be suspicious
  of. `git review start` prints it on entry. Delete the whole section if nothing
  in the PR is delicate — an empty section is worse than none.
- **`> key`** marks the essential entries. Write it on a line of its own as the
  first line of the why on the few files that carry the change — the ones a
  reviewer must not skim — and leave every other entry unmarked; generated files,
  lockfiles and mechanical renames are exactly what stays unmarked. It takes no
  value: the why says the rest. Walk mode labels those entries `(key)` and counts
  them on entry. Reviewers can start with `git review start --keys` to walk only
  those entries (and, after them, any file the walkthrough has no entry for).
  The marker only works while it stays selective, so `build` notes
  it when every entry is marked (or when a long walkthrough marks none).
- **`> at:`** is written by `build`, not by you: an anchor recording the version
  of each file its why was written against. On the next `build` (or
  `build --check`), any entry whose file has changed since is named — the whys
  worth rereading. The drift check compares the *set* of paths, so without this a
  PR that keeps changing the files it already annotates passes in green with prose
  describing the first draft of each one. It is a **note, never a failure**:
  touching a file without rewriting its why is often right, and a check that goes
  red over it is one people learn to switch off. Reviewers never see the marker.
- **Authoring guides (optional):** conventions for **content only** — which files
  to mark `> key`, how to write whys and the Heads-up, local habits. They do
  **not** change the walkthrough format, and `build` does not validate them: the
  CLI detects them and names them, and the agent filling the walkthrough in is
  what reads them. There are two, and they answer different questions:

  |         | Whose                              | Where                                              |
  |---------|------------------------------------|----------------------------------------------------|
  | shared  | how **this project** wants its PRs annotated | `.review/walkthrough-guide.md`, committed with the code |
  | yours   | how **you** annotate               | `<git-common-dir>/review-walkthrough-guide.md`, outside the working tree |

  Yours is in the gitdir for the same three reasons the reviewer's draft is: it
  never shows up in `git status`, it is never staged or committed, and `finish`
  cannot carry it into `review-fixes/` — which it would, since extraction is
  `git add -A`. Create either with
  [`git review walkthrough guide`](#git-review-walkthrough).

  **Both apply when both have content, and yours wins where they disagree** — the
  same precedence a draft has over the author's walkthrough. `init` and `draft`
  name the ones in force in the skeleton itself and report them on stderr — and so
  does `build`, which is the verb that enforces the rule a guide most often carries
  ("mark few entries key"). The skeleton names them two ways: written to a file it
  gives the **paths**, and under `--stdout` it **inlines the content**, because that
  skeleton travels down a pipe and the absolute path of a gitdir is not something the
  agent on the other end can necessarily open. A guide
  that is empty or holds only whitespace is not a guide: it is reported as empty
  and nothing is applied. Both are resolved from the repository you are standing
  in, `draft` included — the conventions of whoever is annotating, not a guide
  from the PR tip. `clean` never touches either.
- `build` validates the file, orders the entries by your numbers, renumbers them
  `1..N` and rewrites it, preserving the heads-up. `--check` validates **without
  writing** and exits non-zero on any problem — meant for CI. It fails if any
  `?.`, `<!-- why` or `<!-- heads-up` placeholder is left, if `> key` was given a
  value, if a path appears twice, if an entry heading is not in the exact
  `## <N>. <path>` form, or on **drift**: the set of paths must match the PR's
  changed files exactly (excluding `.review/`).

Filling in the order and the whys is a great fit for an AI coding agent — point
one at the diff and let it write the placeholders. That works on either side:
the PR's author can have an agent draft the walkthrough alongside the change,
and it may be **even more useful on the reviewer's side** — a human reviewer
would need to already understand the PR to hand-write a reading order for it,
which defeats the purpose, whereas an agent that reads the whole diff can write
that order *before* you've read a single file (see the solo-review case in
[Typical workflow](#typical-workflow)).

### Drafting one for someone else's PR

Most PRs carry no walkthrough, and you can't commit one to a branch that isn't
yours. `git review walkthrough draft` writes the same skeleton for a branch you
name, **outside the working tree** — under `$GIT_DIR`, where `git status` never
sees it, `git review start` never trips over it, and `git review finish` can
never carry it into your extracted edits. There is nothing to stage, and nothing
to undo:

```sh
git review walkthrough draft feature/checkout          # skeleton for someone else's PR
# ...fill in the order and the whys (by hand, or hand it to an agent)...
git review walkthrough draft --build feature/checkout  # validate, order, renumber
git review start feature/checkout                      # enters walk mode on your order
```

- Takes the branch as an argument, like `git review start` — you're standing on
  the base, not on the PR — and defaults to the branch you are on, or, run from
  inside a review, to the branch that review is reading. Drafting for that
  branch and source uses the review's pinned tip, base and any `--from`
  cutoff, even when you pass
  the branch explicitly. `--local`, `--offline` and `--delta` select the
  source or range as they do in `start`. Never fetches.
- Inside the matching review, `draft --build` validates and saves the range
  of that review. From another branch, it validates the draft's saved range.
  `start --from-draft` reopens that saved range, including an explicit base
  that differs from `reviewworkflow.base`. Pass the same source and delta
  flags as the draft.
- `--build` applies the same validation `build` does for the author's sidecar:
  placeholders, drift, duplicate paths, `> key` with a value. It's a quality
  gate, not a gate — an unvalidated draft is already readable.
- **Run it again whenever the PR moves on.** A draft cannot fall out of step
  *during* a review — `start` freezes the tip — but it outlives that review, and
  the next one is over a range that moved. Running `draft` over an existing one
  **updates** it on the same terms as `init`: every entry whose file is still in
  range keeps its number, its why and its `> key`, the files the PR changed since
  arrive as `## ?.` placeholders, and entries whose file **the PR no longer
  changes** are dropped and named. `--delta` narrows what a review *reads*,
  never what your order is allowed to hold: entries for files the PR changes in
  commits you have already read are kept, so pointing it at an order you wrote
  for the whole PR costs you none of it. `--force` is the way back to a blank
  skeleton — and unlike the author's sidecar this file is not in git, so that
  one has no way back.
- Your draft **takes precedence** over the PR's own walkthrough for as long as it
  has something in it, and `git review status` marks the review `walk (draft)` so
  a reading order you wrote is never mistaken for the author's. An empty draft is
  not a reading order: the review falls back to the PR's walkthrough, and says
  which of the two it did. Drafting over a PR that already has one says so; delete
  the draft to go back to theirs.
- **Edit it mid-review.** It's a file, not a frozen sidecar, so you can rewrite
  your order (or unmark a `> key`) while the review is open. If that leaves the
  cursor past the last entry, `git review` re-seats it on the last one and tells
  you — it never mistakes your editing for a stray `git commit`.
- It's yours and it's local, so nothing throws it away behind your back: it
  outlives `abort`, `finish` and `git review clean` (start the branch again and
  your reading order is still there), `git review save` files it with the paused
  review, and the two commands that discard it are the ones you point at it —
  `git review forget --draft <branch>` (or `--all`), and `git review forget
  --saved`, which takes the copy that review filed with the review and says so —
  a draft belongs to a branch, so two paused reviews of one branch share the
  name, and only the one that wrote it takes it, back or away. If
  you write a new draft for a branch while its review is paused, `git review
  continue` refuses rather than overwrite one of the two — drop whichever you
  don't want and resume. `git review save` refuses the mirror case — when you
  have a draft to file and another paused review already has one filed under that
  name — and says so when the one it replaces is an archived draft no review can
  reclaim.

#### Handing the draft to an agent

`--stdout` and `--build --from` are the two ends of one circuit: they let
something other than you fill the reading order in **without ever writing into
your gitdir**.

```sh
git review walkthrough draft --stdout feature/checkout > order.md   # creates nothing
# ...an agent fills order.md in, wherever it likes...
git review walkthrough draft --build --from order.md feature/checkout
# or read it from standard input:
git review walkthrough draft --build --from - feature/checkout < order.md
```

- **`--stdout`** prints exactly what the file would have held and creates
  nothing — no draft, no directory, not even a temp file; `git status` is
  identical before and after. Every note goes to stderr, so redirecting stdout
  gives you a valid file with nothing else in it. It prints over an existing
  draft too, and leaves that draft untouched: printing cannot destroy anything.
  The one passage that differs from the written form is the closing line, which
  under `--stdout` names `--build --from` — the command that installs *what you
  were just handed*, rather than one that would quietly rebuild some other file.
- **`--build --from <file>`** (or `-` for standard input) validates that content
  with the **same eight rules** as any other draft, against the same range
  resolved by the same `--local` / `--offline` / `--delta` flags, and installs it
  in the canonical place. From there it is a draft like any other: `status` says
  `walk (draft)`, `save` files it with a paused review, `forget --draft`
  discards it. CRLF endings and a UTF-8 BOM — what an agent writing from
  PowerShell produces — are normalised, not treated as drift.
- **Nothing is written unless everything passed.** Whether a stored draft exists
  is settled *before* the source is read, so a refusal never costs you the input
  you piped in; and an unreadable file, empty input or any validation rule
  leaves the draft you already had byte for byte as it was.
- `--force` is what lets `--build --from` replace a draft you already wrote.
  The combinations that cannot mean anything (`--stdout` with `--build` or
  `--force`, `--from` without `--build`, `--from` twice) are refused up front,
  before anything is touched.

The author has the same circuit on their side, and it exists for the same reason:
the skeleton's own instructions say whoever fills a walkthrough in is usually an
agent.

```sh
git review walkthrough init --stdout > order.md   # creates nothing
# ...an agent fills order.md in...
git review walkthrough build --from order.md      # or --from - to read stdin
```

`init --stdout` prints the skeleton — the update, if a walkthrough is already
there — and touches nothing; `build --from` validates it by the same rules as
any other build and installs it. Unlike the draft side it takes no `--force`:
`build` already rewrites `.review/walkthrough.md` on every ordinary run, so
asking consent here would make the flag reflex typing, and the sidecar is a
tracked file — `git checkout --` is the way back.

**git review never writes the walkthrough for you and never talks to any
service.** It gives you the skeleton with the brief already written into it, and
validates what comes back. Who fills it in — you, an agent, whatever you like —
is entirely your call.

The walkthrough is built from **committed history** (`base..HEAD`), not your
working tree: commit the PR changes before authoring it. `init` and `build` never
see uncommitted work — they refuse with a hint when nothing is committed, and warn
when you have uncommitted changes on the side.

The file format `build` produces and `start` reads:

```markdown
# Walkthrough

## Heads-up

Sessions now expire; anything that cached a token is suspect.

## 1. src/auth/session.c

> key
Read this first: it defines the token shape everything else depends on.

## 2. src/auth/login.c

Then the login flow that consumes it — note the new error path.
```

Each entry is a `## <N>. <path>` line (the path exactly as git reports it, written
plainly — a name with non-ASCII characters goes in as-is, never C-escaped)
followed by its free-text *why*, up to the next entry, optionally led by the
reserved `> key` marker. Everything above the first entry is the preamble
(the `## Heads-up` section); the parser ignores it and `build` preserves it
verbatim, minus HTML comments. Granularity is per file in v1.

**The instruction block.** Both skeletons — the author's and the reviewer's —
open with an HTML comment whose first line starts `<!-- git-review-range:`. It
names the range in **resolved objects** (the tip's SHA, the lower bound's OID and
its type, `commit` or `tree`), records the origin and range flags the skeleton
was generated with, says which working tree it was generated from, and lists the
four `git` commands that show, for any file in the list, what the PR does to it
and what it looks like on either side.

It is there because whoever fills a skeleton in — often an agent — is standing in
a working tree that holds the wrong bytes for the job: from the base branch the
listed files are still at their pre-PR content, so reading them there produces
confident prose about the old code, with nothing failing to say so.

- It is **regenerated** by every `build` / `draft --build`, from the range that
  run just validated, so it never describes a range that has moved on.
- It is **never shown to the reviewer**: `git review start` and
  `git review status --why` do not print it, and it does not render on the PR —
  it is an HTML comment.
- It is **neutral for validation**: none of the rules above look at it, and
  deleting it by hand leaves a perfectly valid walkthrough (you just lose the
  range record next time you re-annotate).
- **Nothing in it is run for you.** Those are commands for whoever is annotating
  to run; git review does not execute them, before or after, and does not talk
  to any service.

</details>

<details>
<summary><code>git review next</code> / <code>git review prev</code></summary>

Move the reading cursor of a `--step` or walkthrough review. The branch HEAD,
index and files stay in place. For an existing session with per-commit
checkouts, run `preview`, `save` or `finish` from its original folder to include
edits made in registered checkouts.

</details>

<details>
<summary id="git-review-status"><code>git review status</code></summary>

Shows the current review: source PR, mode, and — in `--step` mode — which commit
you are reading (`[k/N]`). Legacy sessions also report their banked edits. In walk mode it shows the
reading cursor: `walk  [k/N] on <path>`. In whole mode (no walkthrough — the
default) it lists the files the range touches, numbered, with no cursor; an
empty range says so explicitly instead of printing nothing.

- `--porcelain` — machine-readable output for scripts and editor integrations:
  stable, tab-separated lines (see below). Read-only, exactly like the human
  output — it never mutates config, refs or the working tree.
- `--why <path>` — print *only* the walkthrough's explanatory text for `<path>`,
  nothing else on the stream: no label, no other data. Walk mode only.

**Exit codes** — not just under `--porcelain`: the same codes come from every
verb that detects the situation (`status`, `list`, `abort`, `finish`, `preview`,
`save`, and `next`/`prev` for `3`), so a script never has to special-case which
command it ran:

| Code | Meaning                                                                                                           |
|------|-------------------------------------------------------------------------------------------------------------------|
| `0`  | success                                                                                                           |
| `1`  | error — missing or corrupt review metadata, invalid usage, not a git repository                                   |
| `2`  | HEAD is not on a review branch (the common, unremarkable case)                                                    |
| `3`  | the walkthrough cursor is out of range because HEAD moved off the review's base — recover with `git reset --soft` |

**`--porcelain` format** — one line per record, fields separated by a tab, the
record's type first and a path or id (when it has one) immediately after that —
never last, so new fields are always appended at the end of the line. A consumer
should ignore any trailing field it does not recognize on a line type it knows,
and any line whose type it does not recognize: the format only ever grows.

```
state	<branch>	<source>	<tip>	<mode>	<walkthrough>[	<position>	<total>	<recorded>	<current>[	<essential>]]
finish	conflict	<onto>
draft	<path>
entry	<position>	<id>[	<essential>	<annotated>|<banked>]
subject	<position>	<subject>
author	<position>	<author>
base	<base>
```

- `state` — exactly one line, always first. `mode` is `whole` \| `step` \| `walk`.
  `walkthrough` is `none` \| `applied` \| `degraded` (always `none` in step mode,
  since the field is positional there). `position`/`total`/`recorded`/`current`
  appear only with a cursor (`step`/`walk` mode); `current` is a short commit SHA
  in step mode, a path in walk mode. `total` is the live count, derived right now;
  `recorded` is what was recorded when the review started — they differ once the
  base has drifted, even while the cursor is still in range. `essential` (`1`/`0`)
  appears only in walk mode.
- `finish` — only while a `git review finish` is **not complete** on this
  review branch: its output is in another checkout and `finish --resume` closes the session (`state` is always `conflict` here; a completed finish already
  moved `HEAD` off `review/*`, so `status` never sees it — use `list` for that).
  `onto` is `1` if the finish used `--onto-source`, `0` otherwise. The whole
  record is omitted when no closure is in progress. Consumers must not offer
  sequence navigation while this record is present.
- `draft` — zero or one: present exactly when this review is reading **your own**
  walkthrough draft rather than the PR author's, which is the same condition the
  human-readable `walk (draft)` marks. `<path>` is the absolute path of that
  draft, already resolved — a client opens it and never builds one. Loose drafts
  with no review of their own are not reported here; that is
  [`config --porcelain`](#git-review-config).
- `entry` — zero or more. In `step`/`walk`, one per position in the reading
  order (walk paths or step commits, the same order `next`/`prev` move
  through), including a walk entry the walkthrough does not annotate —
  appended to the end of the order rather than omitted. In whole mode, one per
  file the range touches — a listing, not a sequence: `state` still carries no
  `position`/`total`/`recorded`/`current` in whole. In walk mode the trailing
  fields are `essential` (`1`/`0`) and `annotated` (`1`/`0`, `0` for a file the
  walkthrough has no entry for — the committed walkthrough itself is always in
  this group, since it can never annotate itself); in step mode it is just
  `banked` (`1`/`0`, has a banked edit under `refs/review-edits/`); in whole
  mode neither group is present, so the record ends at the path. An empty
  range produces zero `entry` records and still exits `0`.
- `subject` and `author` — step mode only, one of each per position, carrying
  the commit's subject line and its author as `Name <email>`. Pair them with
  `entry` by `position`, never by order of appearance. A subject can be empty (a
  commit whose message has no first line); the record is still emitted, with an
  empty field, so "no subject" stays distinguishable from "this git-review does
  not report subjects".
- `file` — step mode only: zero or more lines for the **current** commit (the
  one under the cursor / `state.current`), not every commit in the range. Each
  line is `file<TAB>position<TAB>path` with a 1-based position *within that
  commit* and a path under the same byte rules as other path fields. Clients use
  this list to draw the file inventory for the step; opening a single-file diff
  stays on the host (git / the editor), not in porcelain. A commit that touches
  no files emits zero `file` lines. Walk and whole emit none (`entry` already
  lists paths in whole). `state.total` still counts only `entry` lines
  (commits).
- `base` — whole mode only, and only when the review has a base recorded: the
  ref its range was built against. A single record with no position — the base
  belongs to the review, not to an entry. With no base recorded the line is
  omitted entirely, never emitted blank.

**Free-text fields.** `subject`, `author` and `base` carry text a *person* wrote,
not text git produced, and unlike a path it **can contain a literal tab**. So the
rule for these records — and for any future record with free text — is: the free
text is always the **last field** of its record, and there is at most one per
record. It is emitted byte for byte, unescaped and unquoted. Read it as
*"everything after the Nth tab, to end of line"*, not as *"the Nth field"* — a
`split` on tab would silently truncate a subject that contains one. These records
accept no new trailing fields for that same reason; anything new goes in a record
of its own. A newline can never appear in them.

A path is always emitted exactly as `git diff --name-only` (with
`core.quotePath=false`) renders it: literal, unescaped bytes for spaces and
non-ASCII characters; git's own quoting, left untouched, for the rare path
holding a `"` or a `\`. Field boundaries are always the tab, never whitespace —
a git path never contains a literal tab.

</details>

<details>
<summary><code>git review list</code></summary>

Shows *every* `review/*` branch in progress at once (with its source PR, mode and
`[k/N]` position for `--step` and walk reviews). Reviews paused with
`git review save` are listed too, under `saved`. The branch you are currently on
is marked with a `*`.

The `review-fixes/*` branches a `finish` left behind are listed last, under
`fixes`, with what git can say about each: `nothing committed on it` (it still
points where `finish` created it, so it holds none of your work — `finish`
*stages* your edits, it does not commit them), `already in the base`, or `has
commits the base does not have`. Drop one with
`git review clean --fixes-only <branch>`.

- `--porcelain` — machine-readable inventory, the same tab-separated format as
  [`status --porcelain`](#git-review-status):

  ```
  branch	<name>	<saved>	<current>	<orphan>[	<mode>[	<position>	<total>]]
  branch-draft	<name>
  finish	<branch>	pending|conflict	<onto>
  fixes	<name>	<current>	<session>	empty|merged|unmerged|unknown
  ```

  `branch-draft` follows its own `branch` row, zero or one per row, whenever that
  review carries a walkthrough draft — the same condition as the `(draft)` suffix
  in the readable listing, in **every** mode and not only walk, and about custody
  (the file exists) rather than about what is being read. It is a record of its
  own rather than a field because `branch` ends in two optional fields that are
  omitted together, so a sixth field could not be told apart from `position`.

  `saved`, `current` and `orphan` are `1`/`0` (`orphan` means the branch has no
  review metadata — hand-made, or left by a command that died early). When
  `orphan` is `1` there is no `mode`/`position`/`total` to report. `position` and
  `total` are the values recorded when the review started, not re-derived — for
  the live, derived numbers of one particular review, run `status --porcelain`
  from it. Either field is omitted, never filled with the `?` the human output
  uses, if its config key happens to be missing. Exit `0` even on an empty
  inventory (no reviews is not an error); `1` only if run outside a git
  repository.

  A `fixes` line is emitted for each `review-fixes/<x>` branch that exists, after
  every `branch` record. `current` is `1` if it is the branch you are on (the one
  branch `clean` will never delete). `session` is `1` if `review/<x>` still
  exists, which is what makes the difference between `clean <x>` being enough and
  needing `--fixes-only` to spare the session. The last field answers how much of
  your work dropping it would cost:

  | state      | meaning                                                                    |
  |------------|----------------------------------------------------------------------------|
  | `empty`    | the tip still equals its source branch — you never committed anything on it |
  | `merged`   | contained in `reviewworkflow.base`                                          |
  | `unmerged` | it has commits the base does not have                                       |
  | `unknown`  | no usable `reviewworkflow.base`, so there is nothing to compare against     |

  `empty` is answered first and independently of the base: an untouched fixes
  branch sits at the PR tip, which the base normally does *not* contain, so the
  merged test alone would report it as work you are about to lose when there is
  none.
  A `finish` line is emitted for each `review/<x>` with an unresolved closure:
  `pending` after a completed finish still waiting for confirm/abort (edits on
  `review-fixes/<x>` or the PR branch; `HEAD` may already have left `review/*`),
  and `conflict` when a finish stopped before closing the session. `onto` is `1` if that finish
  used `--onto-source`, `0` otherwise. Pair it with the matching `branch` row by
  name. Reviews with no open closure emit no `finish` record.

</details>

<details>
<summary><code>git review save</code> / <code>git review continue</code></summary>

`git review save` lets you put a review aside and pick it up later. It turns the
current `review/<branch>` into `review-saved/<branch>` and returns you to the
starting branch or detached commit, carrying everything needed to resume where
you left off:

- In whole-PR mode, the staged PR diff and your uncommitted edits.
- In walk mode, the same, plus the reading cursor — `git review continue` drops
  you back on the exact entry you were on.
- In `--step` mode, the staged PR diff, your edits and the reading position.
  For older sessions with separate step checkouts, Save also archives their
  corrections in `refs/review-saved-edits/`.

Continue restores ordinary corrections in the working tree. It restores
submodule pointer changes and transitions between submodules and ordinary
paths in the index, without moving the child checkouts. A staged pointer that
differs from the reviewed commit takes precedence when capturing edits.

If the return branch is checked out in another worktree, Save leaves the review
as it is. Switch that worktree to a different branch, then retry.

Save and Continue reserve the destination before copying the edit refs or draft.
A branch named `review-saved` or `review` can block the corresponding destination.
The collision leaves the original checkout, index and review data available.
Continue also restores the original checkout after a failed switch or patch
application when it can do so safely. A later interruption can leave both the
original and the destination visible. The original edit refs and draft are
released after the destination has taken over.

`git review continue` turns `review-saved/<branch>` back into the active
`review/<branch>` and restores that exact state — in `--step` mode it drops you
back on the same commit, with `git review next` / `git review prev` working as
before. With no argument it resumes the only saved review, or lists them if there
is more than one; name a branch to pick a specific one.

Without `--porcelain`, Continue keeps its human-readable output. With the option,
it returns the resulting complete status between `continue-state 1` and
`continue-state complete` records. An isolated resume includes `review-checkout`
inside that envelope. A final report failure keeps the successful resume and
the checkout path and omits the completion marker. Clients refresh without
repeating it.
`list --porcelain` advertises `capability continue-state` and an opaque
`continue-guard` when saved reviews exist. Pass that token as
`git review --expect-state <token> continue --porcelain <branch>` to validate the
displayed inventory and current checkout inside the operation. A mismatch exits
4 before effects; comments custody and working-tree guards still apply.

Both operations recheck and transfer comments custody before creating a branch
or changing the index or checkout. If the transfer fails, the original session
and any prepared recovery candidate remain available. You can retry once the
cause of the transfer failure is resolved.

If the code is already staged and Shared comment delivery fails, Finish keeps the code
and the pending comments so delivery can be retried separately.

Starting a fresh `git review start` on a branch that already has a saved review
is refused, so you do not silently lose the paused one — resume it or discard it
with `git review forget --saved` first.

</details>

<details>
<summary id="git-review-config"><code>git review config</code></summary>

Read or write git-review-workflow's own configuration — the base a full review
compares against, and the remote a review is fetched from. Mirrors `git config`
on purpose: a key alone reads, a key plus a value writes. Valid in any git
repository, with or without an active review (there is no exit `2`).

```
git review config                         # effective config, human-readable
git review config <key>                   # one key (base | remote)
git review config <key> <value>           # set <key>
git review config --unset <key>           # remove <key>
git review config --porcelain [<branch>]  # machine-readable + candidate branches
```

- `base` — the commit-ish a full review diffs against. No product default: a full
  review without it fails and asks you to set one. Same value as
  `git config reviewworkflow.base` (the raw key stays an implementation detail).
- `remote` — where reviews are fetched from (default `origin`).
- `--porcelain` — tab-separated records for scripts and the editor panel:

  ```
  config	<key>	<value>
  candidate	<name>	remote|local	<current>
  draft	<src>	<path>	<annotated>	<total>	<source>	<range>
  delta	<branch>	<tip>	remote|local
  offer	<layout>	recommended|available[	<covered>	<total>]
  ```

  With a `<branch>`, `offer` lists the ways to read it, the same records
  `start --prepare` prints: `walk`, `keys`, `draft`, `draft-resume`,
  `draft-update`, `step` and `whole`. `walk` is `recommended` only when its
  walkthrough annotates at least four in five of the files it could, and
  carries the count: `<covered>` files with an entry out of `<total>` outside
  `.review/`. Below that it is `available`, and `draft` is offered next to it.
  A walkthrough that is the same where the PR starts is not this PR's, and
  gives no `walk` or `keys` offer at all.

  A key with no effective value omits its `config` line entirely (so `base` is
  absent until set; `remote` always appears). `candidate` lists every branch
  eligible to start a review; `current` is `1`/`0`. Pass an optional `<branch>`
  to also emit `delta` rows when that branch has a prior `--delta` marker —
  zero, one or two: remote and local reviews keep separate markers, so each
  present axis gets its own row (`origin` is `remote` or `local`).
  `draft` lists every walkthrough draft you have started and not paused, one
  record each, **with or without a `<branch>` argument** — a draft is a fact
  about the working tree, not about the branch you asked after. `<path>` is
  absolute and already resolved, so a client opens it and never builds it;
  `<annotated>`/`<total>` are the progress counted over the file: one unit per
  entry heading plus the `## Heads-up` section whenever it holds anything at
  all, so a fresh skeleton over N files is `0/N+1`. Deleting the whole heads-up
  section is legal, and there the total drops rather than staying out of reach.
  `<annotated> == <total>` says every placeholder `--build` refuses is gone —
  it is still not a promise that `--build` will pass, since the range can have
  drifted underneath. `<source>` (`remote` \| `local` \| `offline`) and
  `<range>` (`full` \| `delta`) are the flags the draft was generated with, read
  back out of its instruction block, and are both `unknown` when that block was
  deleted by hand. A draft that travelled with a paused review is not listed —
  not by a rule, but because `git review save` moved its file to the archived
  namespace.
- `--` ends option parsing, so a value that starts with `-` (a legal branch name)
  is not taken as a flag: `git review config base -- -foo`.

</details>

<details>
<summary><code>git review finish</code></summary>

- Default — create `review-fixes/<branch>` on top of the PR tip with your edits
  staged, so you can review and commit them yourself. If you made no edits, the
  branch is still created (at the tip, nothing staged) so the session closes the
  same way — `git review finish --abort` undoes it, or `git review clean` drops
  the leftover.
- `--onto-source` stages edits on the local PR branch. It creates a missing branch at the reviewed commit. An existing branch must already point to that commit. A branch it creates tracks the remote one when a remote-tracking ref for it exists.
- `--update-source` fast-forwards the local PR branch to the reviewed commit and stages your edits there. Undo restores the previous tip if the branch and edits are still where Finish left them.
- `--destinations --porcelain` reports the available destinations before touching your edits. Choose the separate branch if the PR branch is ahead, has diverged, or is checked out in another worktree.
- If the remote branch has commits that the review did not cover, a finish in this
  checkout says how many, as of your last fetch. Commit your edits before you
  bring them in.
- Commit your edits before you switch branches: Git takes uncommitted ones along.
- After `--workspace`, this checkout stays on the review with the whole PR staged.
  Switching branches here would take those changes along. Leave with
  `git review clean --keep-fixes <branch>`, or reopen the review with `--abort`.
- Either way the result stays local — review it and push it yourself when ready.
- `--resume` — complete a finish that already staged your code and stopped before
  it delivered Shared or closed the session. The code is not extracted again.
- `--abort` — undo the last finish and drop you back on `review/<branch>` exactly
  where you were editing, the same way `git merge --abort` backs out a merge. It
  refuses if you have changed the finish branch since, so you do not lose work;
  add `--force` to discard those changes and abort anyway. If another worktree
  holds the review branch, release it and retry. Undo keeps the staged Shared
  delivery and published notes when Git refuses that checkout.
- Opening a review, Finish, Undo (including `--force`), Save, Cancel, and step
  navigation stop if the destination would overwrite an ignored working tree
  file or discard local work in a nested Git checkout. This includes submodules
  left on disk by an earlier commit. On Windows, the check covers case variants
  of non-ASCII characters and short names generated by the filesystem. Move
  the obstructing file or checkout aside, or preserve your changes in the
  nested repository, and retry. During an update of the PR branch, a checkout
  hook can create a collision after Finish has started. In that case, Undo
  remains available.
- When an earlier submodule becomes an ordinary directory, paths already
  tracked as files by the parent can be reviewed and edited like any other
  parent file. The retained checkouts still keep their staged changes and
  protect local files outside those paths. When the parent stops tracking a
  file, the nearest retained checkout restores it from its own index if Git
  has not already restored it and the path is still free. This also works
  when neither commit has the gitlink and when Git removes empty directories.
  If an open child file changes while Git takes over the path, the command
  prints the location of the recovery copy in an ignored directory beside it.
- Review snapshots capture changes to paths the parent already tracks and new
  files owned by the parent. To include a new submodule, stage its gitlink
  explicitly with Git. Isolated Finish preserves staged gitlinks regardless of
  the configured submodule diff format.
- Refuses on a read-only `git review compare` — there is no writable branch to
  write your edits back to.

</details>

<details>
<summary><code>git review preview</code></summary>

Shows the edits you have made so far — the same diff `git review finish` would
extract, your review edits on top of the PR tip — but it **never commits, never
switches branch and never touches your working tree or index**, so you go straight
back to editing where you left off. Think of it as "what would `finish` give me
right now?".

- `--stat` — show a diffstat summary instead of the full diff.

</details>

<details>
<summary><code>git review abort</code></summary>

Cancels the current review in one step by returning to the starting branch or
detached commit and deleting `review/<branch>` and its banked edits. Because the
review was cancelled (not completed), it rolls the `--delta` marker back to your
last actual review, so a later `--delta` does not skip commits you never
reviewed.

</details>

<details>
<summary><code>git review clean</code></summary>

- With no `<branch>`, deletes every matching leftover (`review/*` and, by
  default, `review-fixes/*`).
- `--keep-fixes` — delete only `review/*` (the finish undo / active session
  leftover) and leave `review-fixes/*` alone. Useful after a successful
  `finish` when you want to drop the undo point but keep your staged edits.
- `--fixes-only` — its mirror: delete only `review-fixes/*` and leave the review
  session standing, down to the banked edit refs, the finish undo point and the
  `--delta` markers. For when you are done with the edits a `finish` extracted —
  committed and pushed, or not worth keeping — but still want to be able to
  `git review finish --abort`. Passing both flags is an error.
- Skips the current branch unless a named `--keep-fixes <branch>` accepts a
  completed workspace finish. If the output checkout is unavailable, restore
  it before accepting. For an independent output, `git review finish --abort`
  can reopen the review so you can deliver it again.
- Also drops any banked commit-by-commit edit refs and finish undo records
  (including the `reviewresume` flag of an older version), even when no review branches
  remain.
- Rolls back the `--delta` marker when deleting an **incomplete** `review/*`
  (same as `git review abort`). A finish that completed keeps the marker. Clear
  markers explicitly with `git review forget --delta`.
- Leaves saved reviews (`review-saved/*`) untouched — discard one with
  `git review forget --saved`.
- Leaves your walkthrough drafts untouched too, for the same reason: they are
  hand-written and outlive the review they were written for. Discard one with
  `git review forget --draft`.

</details>

<details>
<summary><code>git review forget --delta</code></summary>

Discards the recorded last-reviewed tip that `--delta` relies on. Completed
reviews keep that marker through `git review clean`; use this when you want to
forget it yourself.

- `<branch>` — forget the marker(s) for one source branch, both the remote one
  and the `--local` one if present.
- `--all` — forget every recorded marker (leaves `reviewworkflow.base` alone).
- `--stale` — forget markers whose source ref no longer exists. Checks remote
  markers against the configured remote's refs, using the same fetch refspec
  mapping as Start. Checks `--local` markers against local branches. Leaves
  tracking refs as they are. If the remote query fails, no markers are removed.
- `--dry-run` — with `--stale`, list what would be forgotten without doing it.
  Rejected with the other modes, where the target is already explicit.

</details>

<details>
<summary><code>git review forget --saved</code></summary>

Discards a review put aside with `git review save`: deletes
`review-saved/<branch>`, its banked edits and its metadata. Because a saved review
was paused (not completed), it also rolls the `--delta` marker back to your last
actual review, the same way `git review abort` does.

- `<branch>` — discard the saved review for one source branch.
- `--all` — discard every saved review.
- `--dry-run` — list what would be discarded without discarding it.

</details>

<details>
<summary><code>git review forget --draft</code></summary>

Deletes a walkthrough you wrote for someone else's PR with
[`git review walkthrough draft`](#git-review-walkthrough). `git review clean`
never touches those — they are prose you wrote by hand, and a re-review of the
branch reads them again — so this is how you throw one away.

- `<branch>` — delete the draft written for one branch.
- `--all` — delete every draft, plus any left in the archive by a paused review
  that no longer exists (one whose `review-saved/<branch>` you deleted by hand):
  nothing else can reach those.
- `--reviewed` — delete only the ones whose review is over: the drafts written
  against a tip your last completed review of that branch already covered. It
  is the sweep for the ones you cannot name — a draft is spelled by its branch,
  and after a handful of reviews nobody remembers which branches still hold
  prose. A draft a live review is reading is skipped and named, rather than
  deleted: that is a fine thing to ask for by name and a bad thing to have
  happen inside a sweep you did not enumerate.
- `--dry-run` — list what would be deleted without deleting it.
- Deleting the draft of a review that is still live is allowed (going back to
  the author's order is a legitimate thing to want) and names the review that was
  reading it — including a `git review compare` review, which reads a draft filed
  under a different name than its own.
- Takes a branch name, and refuses anything that is not one.
- A draft that travelled with a paused review is that review's, and goes with it
  under `git review forget --saved`.

</details>

## Configuring the base branch

The base branch is where PRs are integrated (`develop`, `main`, `master`, …) and
varies per team, so there is no default — set it once per repository, as shown
in [Quick start](#quick-start):

```sh
git config reviewworkflow.base develop
```

<details>
<summary>Resolution order, and configuring the remote</summary>

Resolution order: positional `base` argument (or `--base <base>`) →
`reviewworkflow.base`. If neither is set, a full review fails and asks you to
configure one. The base is any commit-ish — a branch, a tag (`v1.0`) or a
commit — not only a branch name.

### Configure the remote

By default the commands fetch and push against `origin`. If you review a
repository you do not own (an `upstream`, with your `origin` as a fork, say),
point the workflow at that remote:

```sh
git config reviewworkflow.remote upstream
```

It affects `git review start` and `git review forget --delta --stale`. An
`--offline` review ignores the remote entirely; `--local` still uses it to
resolve the base.

### Quieting the notes that offer a command

Several notes end by naming the command that does the next thing — `use --local
to review what you have checked out`, `then run git review walkthrough
draft --build`, `no authoring guide. Create one with: …`. In a terminal that
name *is* the answer. Anywhere that already has a button for it, it is noise
about a control on the screen:

```sh
git config reviewworkflow.advice false
```

That leaves every note that says what *happened* — an entry the PR no longer
changes, a branch that differs from the one you have checked out, a cursor that
moved — and drops the ones a caller with its own interface does not need: the
offers of a command, and the state that already travels as a porcelain record
(which authoring guide is in force, that your draft shadows the author's
walkthrough).

`GIT_REVIEW_ADVICE=0` in the environment does the same for one invocation and
wins over the config, the way git's own knobs work. Unset means on, so a
terminal keeps every note it has always had. The editor extensions set the
variable themselves — they have the buttons — so there is nothing to configure
there.

### Per-repository by design

Both `reviewworkflow.base` and `reviewworkflow.remote` are plain `git config`
keys, so they are stored **per repository** (in each repo's `.git/config`). You
don't manage profiles or a shared config file — every repository you work in
keeps its own base and remote independently, and they never leak into one
another:

```sh
# repo A: PRs land on main, fetched from origin (the default)
cd ~/project-a && git config reviewworkflow.base main

# repo B: PRs land on develop, reviewed from an upstream you don't own
cd ~/project-b
git config reviewworkflow.base develop
git config reviewworkflow.remote upstream
```

The same applies to the `--delta` markers — they live in each repo's config too.
If you want a fallback that applies to *all* your repos, set it globally
(`git config --global reviewworkflow.base main`); a per-repo value overrides it,
and a positional `base` argument overrides both.

</details>

## Typical workflow

```sh
git config reviewworkflow.base develop      # once per repo

# Author side: ship a reading walkthrough with the PR (typically written by
# an AI agent as the author), setting the order the files should be read in
# and a why for each:
git review walkthrough init                  # skeleton of every changed file
# ...fill in the order, a why for each, the heads-up and the > key markers...
git review walkthrough build                 # order, renumber and validate
git add .review/walkthrough.md && git commit # ships with the PR

# Reviewer side: nothing special to run — a PR that carries a walkthrough is
# picked up automatically:
git review start feature/login              # heads-up + entry 1; walk mode kicks in
# ...read the first entry and its why, edit inline if you want, run tests...
git review next                              # move to the next entry
git review next                              # ...through the rest of the order...
git review finish                            # extract your edits to review-fixes/feature/login
git diff --cached && git commit -m "address review comments"
git review clean feature/login              # tidy up

# Re-review after the author pushes more commits:
git review start feature/login --delta       # only the new commits
git review start feature/login --delta --step  # ...and walk them one by one

# Or walk the PR commit by commit from the start:
git review start feature/login --step        # start on the first commit
git review next                              # read the next commit
git review next                              # ...until "no more commits"
git review finish                            # collect your edits to the full PR

# Pick an explicit starting commit:
git review start feature/login --from a1b2c3d

# Review the branch you are already on (omit the name):
git switch feature/login && git review start         # vs the configured base
git review start --base develop                       # ...or against an explicit base

# Compare against a tag instead of a branch:
git review start feature/login v1.0

# Compare two releases read-only:
git review compare v1.0 v2.0

# Review your own local branch before pushing, still against origin's base:
git review start feature/login --local

# Same, but with no network access at all:
git review start feature/login --offline
```

<details>
<summary>No walkthrough on the PR? Generate your own, just for this review</summary>

This is a good place to hand the "fill in the order and the whys" step to an AI
coding agent rather than doing it by hand: you have not read the PR yet, so
manually writing a reading order for it is circular — an agent that reads the
whole diff can write that order for you before you look at a single file.

```sh
# No team buy-in needed: write your own reading order for any PR you're
# reviewing. It lives outside the working tree — nothing to stage, commit or
# undo — and start reads it instead of the PR's walkthrough (if any):
git review walkthrough draft feature/login
# ...fill in the order and a why for each (or point an agent at the diff)...
git review walkthrough draft --build feature/login
git review start feature/login               # walks your order; status says walk (draft)
# ...read, edit, finish or abort as usual...
# The draft outlives clean/abort — drop it only when you want:
# git review forget --draft feature/login
```

See [`git review walkthrough`](#git-review-walkthrough) → *Drafting one for
someone else's PR* for precedence, mid-review edits, and how `save`/`continue`
carry the draft with a paused review.

</details>


For client buffer custody, `comments status --all --porcelain` also reports retained
contexts while a review is active. It is mutually exclusive with `--context`.
The `comments-owner` record names its context, source and custodian branch (or an
empty field when no session claims it); labels and paths are not ownership keys.
The `comments-context` label names the source branch, including retained results
after Finish or a saved comparison, even if that branch no longer exists.
