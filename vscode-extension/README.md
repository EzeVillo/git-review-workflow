# git review workflow — VS Code extension

> Review a pull request with a **guided reading order and context**: where to
> start, why each file changed, and what needs attention. Follow a walkthrough
> from the author or a coding agent, or prepare your own for a PR that has none.
> The panel keeps your place while you inspect the change and leave observations.
>
> The whole PR stays available as staged, editable changes in your editor. Run
> tests or make corrections when useful; finishing extracts any corrections onto
> a separate branch. You can also complete a guided review without editing code.

[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](https://github.com/EzeVillo/git-review-workflow/blob/main/LICENSE)
[![Requires git review 0.14.0+](https://img.shields.io/badge/requires-git%20review%200.14.0%2B-blue.svg)](https://github.com/EzeVillo/git-review-workflow#installation)

[Project README](https://github.com/EzeVillo/git-review-workflow#readme) · [Website](https://git-review.ezevillo.com/) · [Changelog](https://github.com/EzeVillo/git-review-workflow/blob/main/vscode-extension/CHANGELOG.md)

**[Watch the 40-second demo](https://git-review.ezevillo.com/#demo)** — follow the reasoning, fix the bug, run the tests, leave a comment, and keep your changes on a separate branch.

<details>
<summary>See the workflow in action</summary>

**Follow the author's reading order.**

![The VS Code panel moves from the policy to the limiter and shows the author's reason for the change.](https://raw.githubusercontent.com/EzeVillo/git-review-workflow/main/docs/media/vscode-reading-order.gif)

**Edit the code and run the tests.**

![The reviewer corrects the limit in VS Code and all the tests pass.](https://raw.githubusercontent.com/EzeVillo/git-review-workflow/main/docs/media/vscode-edit-and-test.gif)

**Take only your changes to a separate branch.**

![Finishing the review stages the fix and the comment on review-fixes/rate-limit.](https://raw.githubusercontent.com/EzeVillo/git-review-workflow/main/docs/media/vscode-finish-review.gif)

</details>

---

This is the editor surface of
[git-review-workflow](https://github.com/EzeVillo/git-review-workflow). It guides
you through a reading order while the complete PR stays available in your
working tree. Inspect the explanation against the code, leave observations,
and run tests or make corrections when needed. The extension drives the CLI
and displays its review state.

> **The CLI is required.** The extension is a panel over `git review`, not a
> standalone reviewer. See [Requirements](#requirements).

## What the panel shows

**A reading order, when the PR has one.** If the author (often an AI coding
agent) committed a walkthrough alongside the change, the review runs in *walk*
mode and the panel shows the current entry: the file, its position in the order
the author chose, whether they marked it `key`, and the *why* they wrote for it.
The full sequence is one click away: the magnifier beside prev/next looks up any
file of it and opens its diff without moving you from the entry you are on.
Commands jump to the file, advance and go back without leaving the editor.

**The files the range touches, when it doesn't.** A review without a walkthrough
runs in *whole* mode, and there the panel is the list of changed files: a row
opens that file's diff, and one control above them opens every change at once.
Type part of a path above the list to narrow it; Esc clears it.
The last row you opened stays marked, so a list you are halfway through still
says where you were after closing the editor.

**Or the reading order you write yourself.** When the PR ships without one, the
start assistant offers *Build a reading order first*: it writes a skeleton
listing every file in the range, and the assistant closes. Nothing waits on you.

The half-written order shows up in the panel, under **Reading orders you
started**, with how far along it is (`3/9`, counted by the CLI) and four
controls on its row — two buttons underneath and two glyphs beside the count:

- **Copy for agent** — puts a one-line instruction naming that file on the
  clipboard, for whatever you want to hand it to. Copying is copying: no
  service is contacted and no assistant is invoked.
- **Validate and start** — validates it (on the CLI, so a rejection tells you
  exactly what to fix, in the CLI's own words) and, when it passes, starts the
  review on your order. It stays switched off, with a tooltip saying why, while
  the order is unfinished or the CLI cannot tell how the draft was generated.
- Beside the count, **open the reading order** — the file, at the path the CLI
  reported — and **discard** it, after a confirmation that names the command.

The count is one unit per entry plus the `## Heads-up` section, which is what
`--build` demands too: it reaches `N/N` exactly when no placeholder is left.
Deleting the whole heads-up section is a legal way to finish it, and the total
drops when you do. The progress follows the file: hand the draft to an agent
and the count moves on its own as it writes, with nobody hitting Refresh.

It survives closing the editor, so a reading order you started on Friday is the
first thing the panel says on Monday. The draft is **yours and local**: it lives
outside the working tree, never gets committed or staged, and `git status` does
not change at any point. Nothing about it is written for you; it is a file you
fill in. Once it is in, the review reads it exactly like an author's
walkthrough, and the panel marks the mode `(draft)` so it is clear whose reading
order you are on.

**Your other reviews, when this branch has none.** With no review on the current
branch the panel lists the ones open elsewhere in the repository — active and
saved, with their mode and position — so a review you put aside doesn't have to
be remembered by name. Saved ones offer *Continue*; an active one is listed
without an action, because going back to it is a branch checkout and the
editor's branch picker already does that.

## Getting started

1. **Install the CLI.** With Node:

   ```sh
   npm install -g git-review-workflow
   ```

   Homebrew, a native Windows (PowerShell) installer and a no-Node one-liner are
   all in the
   [installation guide](https://github.com/EzeVillo/git-review-workflow#installation).

2. **Tell it where PRs are integrated,** once per repository — from the panel
   (*git review: Set the Base Branch*) or on the command line:

   ```sh
   git config reviewworkflow.base develop
   ```

3. **Open the git review panel** in the activity bar and hit *Start a review*.
   It asks for the branch, where to read it from, the range, and how to read it
   — offering only the layouts the CLI reports as viable for that PR. (Or run
   `git review start feature/login` in a terminal; the panel follows.)

## Panel actions

Everything below is a command the panel exposes. Lifecycle actions (Finish,
Save, Cancel, Preview and Refresh) are icon buttons on the view title bar; the
rest are buttons inside the panel or entries in the Command Palette, all under
the **git review** category.

Each one shells out to the matching `git review` verb — the extension never
invents a second way to change review state.

| Action                       | When it appears                                                                              | CLI                                                          |
|------------------------------|----------------------------------------------------------------------------------------------|--------------------------------------------------------------|
| **Start a review**           | Empty state; also the palette after a finished review, if the tree is clean                  | `git review start …`                                         |
| **Next / Previous entry**    | While a walk or step review is open                                                          | `git review next` / `prev`                                   |
| **Go to entry**              | While a review is open — looks up an entry of the sequence and opens its diff                | *(navigation only)*                                          |
| **Open entry / Open changes**| While a review is open — opens the file or its diff                                          | *(opens the editor's diff view)*                             |
| **Finish review**            | Title bar, while an active review is open (hidden on a read-only compare)                    | `git review finish` / `--onto-source`                        |
| **Save for later**           | Title bar, while an active review is open                                                    | `git review save`                                            |
| **Cancel review**            | Title bar, while an active review (or a mid-conflict finish) is open                         | `git review abort`                                           |
| **Preview edits**            | Title bar or palette, while a review is open; optional diffstat                              | `git review preview` / `--stat`                              |
| **Undo finish**              | After a finish, while undo is still available — including one stopped mid-conflict           | `git review finish --abort`                                  |
| **Continue** (finish)        | A finish stopped mid-conflict, once you resolve the markers in the tree                      | `git review finish --resume`                                 |
| **Clean**                    | After a finished review; also the palette for any leftover                                   | `git review clean [--keep-fixes \| --fixes-only] [<branch>]`                 |
| **Continue** (saved review)  | Inventory row for a review paused with *Save for later*                                      | `git review continue <branch>`                               |
| **Discard / Forget**         | Inventory row, or the palette for saved reviews and `--delta` markers                        | `git review forget --saved` / `--delta`, `git review clean`  |
| **Compare revisions**        | Empty state, under *Compare* at the foot of the panel; also the palette. The result is **read-only** — no writeback | `git review compare <a> <b>`                                 |
| **Init / Update / Build** | Empty state, on the walkthrough row under *Walkthrough* (this is the *author* flow); also the palette, where they are spelled *Walkthrough: Init* / *Build*. Reads *Update* once a walkthrough exists, because that is what the verb does then: it keeps every entry whose file is still in range and adds the ones that are new | `git review walkthrough init` / `build` |
| **The walkthrough row** | The first row under *Walkthrough*, named after the branch it annotates: whether the one you wrote still matches what the PR changes (`up to date` / `may be out of date`), how much of it is written, an icon that opens it, the two buttons above, and *Copy for agent* — a one-line instruction naming the file | `git review config --porcelain` reports it; *Build* is what answers it exactly |
| **Create / open / discard a guide** | Empty state, under *Walkthrough*: the conventions a walkthrough is written to — the repository's shared one, and yours | `git review walkthrough guide [--team] [--delete]` |
| **Build a reading order first** | Inside *Start a review*, at the reading-order step, when the PR has none (the *reviewer* flow) | `git review walkthrough draft`                            |
| **Copy for agent / Validate and start / open / discard** | A row of *Reading orders you started*, in the empty state. Once its review is over the row keeps only *open* and *discard*, under *Reading orders you finished with* | `git review walkthrough draft --build`, `git review start`, `git review forget --draft` |
| **Discard extracted edits** | A row of *Edits you extracted*, at the foot of the empty state: one per `review-fixes/` branch a finish left behind, with what git can say about dropping it | `git review clean --fixes-only <branch>` |
| **Discard all** | *Edits you extracted*, above the rows: drops every `review-fixes/*` branch at once | `git review clean --fixes-only` |

**The branches your finishes left behind.** Every `finish` leaves a
`review-fixes/<branch>`, and they pile up one per review. The empty state lists
them under **Edits you extracted**, collapsed at the foot, each with what git can
say about dropping it: `empty` (it still sits where `finish` created it, so it
holds none of your work), `merged`, `unmerged`, or `unknown` with no base
configured. Dropping one runs `clean --fixes-only <branch>`, which
leaves the review session standing — including the undo point of a finish you can
still abort. **Discard all** runs the same command with no branch: by `clean`'s
own scoping that only ever enumerates `review-fixes/*` and never touches a live
`review/*` session, unlike a bare `clean`. It is still behind a confirmation,
because what these rows hold is work you wrote by hand.

Mutations (the lifecycle actions, clean, forget, compare and writing a
walkthrough) ask for a confirmation that names what will happen. Preview is
read-only and does not.

A finished review is **not** the empty state: the panel names where your staged
edits landed — `review-fixes/<branch>`, or the PR branch itself with
`--onto-source` — and offers *Clean* (drop the leftover undo point, keep the
edits) or *Undo finish*. Commit and push those edits from Source Control as
usual. A finish stopped mid-conflict keeps the review readable (mode, branch,
current entry) but locks navigation until you *Continue* or *Undo finish*.

## Requirements

- **VS Code 1.75** or newer.
- **[git-review-workflow](https://github.com/EzeVillo/git-review-workflow) 0.14.0
  or newer**, discoverable as a git subcommand (`git review -h` works), or
  pointed at directly with the `gitReview.path` setting.
- A **single-folder workspace.** Multi-root workspaces are not supported: the
  panel needs exactly one git repository root, the same way the CLI has one cwd.
  Open the repository folder on its own, or pick one root and open that.
- On Windows, `git review` is a native program and also starts from PowerShell
  and `cmd`. It still needs `sh`: the binary calls it, and the npm launcher is
  a shell script. [Git for Windows](https://gitforwindows.org) provides that
  `sh`.

## Settings

| Setting                    | Default    | What it does                                                                                                                                |
|----------------------------|------------|---------------------------------------------------------------------------------------------------------------------------------------------|
| `gitReview.path`           | *(empty)*  | Path to the `git-review` executable, for when `git` does not discover it. Empty means the extension invokes `git review`.                    |
| `gitReview.defaultSource`  | `remote`   | Which origin the start wizard preselects: `remote` (fetch and review the remote tip), `local` (no fetch), `offline` (no network at all).     |

### `gitReview.path` on Windows

On Windows, a bare POSIX path such as `…/bin/git-review` — no `.cmd`, `.bat` or
`.exe` extension — is spawned through `sh`, which only works if Git Bash's `sh`
is on your `PATH`. Prefer one of:

- leave `gitReview.path` empty and install the CLI so that `git review` works as
  a subcommand (npm or the PowerShell installer both set that up), or
- point `gitReview.path` at a **Windows-native** file: `git-review.exe`, or the
  `.cmd` that an npm global install leaves behind.

If spawning fails with `ENOENT` while `gitReview.path` points at an
extensionless file, the cause is the missing `sh`, not a missing CLI.

## Troubleshooting

The panel reports what it found rather than failing silently — a missing CLI, a
version too old, a repository with no base configured — and offers the action
that fixes it. When you need the detail, **git review: Show CLI Log** prints
every invocation the extension made and what came back.

## Learn more

- [Project README](https://github.com/EzeVillo/git-review-workflow#readme) — the
  full command surface, the walkthrough format, and how the workflow fits
  together. Also in
  [Spanish](https://github.com/EzeVillo/git-review-workflow/blob/main/README.es.md).
- [Website](https://git-review.ezevillo.com/)
- [Issues](https://github.com/EzeVillo/git-review-workflow/issues)
- [Contributing to the extension](https://github.com/EzeVillo/git-review-workflow/blob/main/vscode-extension/CONTRIBUTING.md)
  — running it from source, tests, and the panel preview.

## License

[MIT](https://github.com/EzeVillo/git-review-workflow/blob/main/LICENSE) ©
EzeVillo

## Review comments

Use **Add comment** to write a multiline observation and choose **Local** or
**Shared** for that submission. The next comment starts without a destination.
Use **Save** (or Ctrl+Enter) to submit; Enter adds a line and Cancel discards the
form. The selected code is never saved by this action. Unsaved code is marked
as unversioned; a viewer that cannot identify its original side supports a
general comment instead.

The scope starts with selected lines, the current file, or General, choosing the
most specific available context. You can switch scope without losing your text.
The panel previews the target as you select code; opening the form fixes that
context, including the original side of a diff. While saving, the form is disabled;
success closes it and errors preserve your input.

Only existing documents appear in the Comments block. **Delete** removes a chosen
preparation, retained Local result or pending Shared preparation after confirmation.

The Comments block has separate Local and Shared documents. **Copy path**
copies the absolute path of an existing Local document, including retained results. **Open** edits the
Markdown, **Renumber** numbers its current entries and **Diff** selects an entry
and opens its captured code. Historical views require the original Git objects;
missing objects or unversioned contents have an explicit diagnostic.

Local stays private in Git's data directory. Shared starts from the branch's
document during a review. Save/Continue keeps its private preparation,
including deletions. After Finish stages it, that editable preparation is removed.
Outside a review, Comments sits between Walkthrough and Compare and reads Shared
from the current branch, taking precedence over saved preparations. Continue
restores the saved preparation. Finish delivers Shared to
`.review/comments.md` when the review finishes. A pending delivery offers
**Prepare**, with a document comparison and an explicit retry. Finishing does
not open the documents automatically. Comparisons retain Local comments
automatically when closed.
The comment form labels the text field explicitly. The Diff browser shows a
compact location and a one-line preview, with `…` when the comment is shortened.
The complete comment scrolls below; original revision IDs are folded under
Details, while warnings about unsaved captures stay visible. Diffs open inside
the IDE, with the comment still accessible. Selected lines are marked on the
recorded version. Local results and pending Shared preparations can be deleted
after Finish; delivered Shared offers reading and historical diffs.
