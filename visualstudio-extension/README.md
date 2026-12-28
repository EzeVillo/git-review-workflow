# git review workflow — Visual Studio extension

<p align="center">
  <img src="https://raw.githubusercontent.com/EzeVillo/git-review-workflow/main/visualstudio-extension/media/icon.png" width="128" height="128" alt="git review workflow icon" />
</p>

> Review a pull request with a **guided reading order and context**: where to
> start, why each file changed, and what needs attention. Follow a walkthrough
> from the author or a coding agent, or prepare your own for a PR that has none.
> The tool window keeps your place while you inspect the change and leave observations.
>
> The whole PR stays available as staged, editable changes in Visual Studio. Run
> tests or make corrections when useful; finishing extracts any corrections onto
> a separate branch. You can also complete a guided review without editing code.

[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](./LICENSE)
[![Requires git review 0.13.0+](https://img.shields.io/badge/requires-git%20review%200.13.0%2B-blue.svg)](https://github.com/EzeVillo/git-review-workflow#installation)

[Project README](https://github.com/EzeVillo/git-review-workflow#readme) · [Website](https://git-review.ezevillo.com/) · [Changelog](./CHANGELOG.md)

**[Watch the 40-second Visual Studio demo](https://git-review.ezevillo.com/#demo-visualstudio)** (in English, with music) — follow the reading order, fix the boundary, run the tests, and extract your correction onto its own branch. Captured in Visual Studio.

<details>
<summary>See the workflow in action</summary>

**Follow the author's reading order.**

![The Visual Studio tool window moves from the policy to the limiter and shows the author's reason for the change.](https://git-review.ezevillo.com/media/visualstudio-reading-order.gif)

**See the correction and the passing tests.**

![The reviewer corrects the boundary in Visual Studio and views the successful results of all three tests.](https://git-review.ezevillo.com/media/visualstudio-edit-and-test.gif)

**Take only your fix to a separate branch.**

![Finishing the review stages the correction on review-fixes/rate-limit.](https://git-review.ezevillo.com/media/visualstudio-finish-review.gif)

</details>

---

This is the Visual Studio surface of
[git-review-workflow](https://github.com/EzeVillo/git-review-workflow). It guides
you through a reading order while the complete PR stays available in your
working tree. Inspect the explanation against the code, leave observations,
and run tests or make corrections when needed. The extension drives the CLI
and displays its review state.

> **The CLI is required.** This is a panel over `git review`, not a standalone
> reviewer. See [Requirements](#requirements).

## What the panel shows

**A reading order, when the PR has one.** If the author (often an AI coding
agent) committed a walkthrough alongside the change, the review runs in *walk*
mode and the panel shows the current entry: the file, its position in the order
the author chose, whether they marked it `key`, and the *why* they wrote for it.
Commands open the file or its diff and move with prev/next without leaving
Visual Studio, and the magnifier beside them looks up any file of the sequence and
opens its diff without moving you from the entry you are on.

**The files the range touches, when it doesn't.** A review without a walkthrough
runs in *whole* mode, and there the panel is the list of changed files: a row
opens that file's diff. The last row you opened stays marked. Type part of a path
above the list to narrow it; Esc clears it.

**Or the reading order you write yourself.** When the PR ships without one,
*Start a review* offers to draft one: it writes a skeleton listing every file in
the range, the panel lists it under **Reading orders you started** with how far
along it is (`3/9`, counted by the CLI), and *Validate and start* runs the review
on your order once it is complete. The draft is **yours and local** — it lives
outside the working tree, is never committed or staged, and `git status` does not
change at any point. The panel marks the mode `(draft)` so it is clear whose
order you are on. Once its review is over the draft stays on disk but moves to
**Reading orders you finished with**, collapsed at the bottom, where it can still
be opened or thrown away.

**Your other reviews, when this branch has none.** With no review on the current
branch the panel lists the ones open elsewhere in the repository — active and
saved, with their mode and position. Saved ones offer *Continue*; an active one
is listed without an action, because going back to it is a branch checkout.

**The branches your finishes left behind.** Every `finish` leaves a
`review-fixes/<branch>`, and they pile up one per review. The empty state lists
them under **Edits you extracted**, collapsed at the foot, each with what git can
say about dropping it: `empty` (it still sits where `finish` created it, so it
holds none of your work), `merged`, `unmerged`, or `unknown` with no base
configured. Dropping one leaves the review session
standing, including the undo point of a finish you can still abort. **Discard
all** runs the same `clean --fixes-only` with no branch: by `clean`'s own
scoping that only ever enumerates `review-fixes/*` and never touches a live
`review/*` session, unlike a bare `clean`. It is still behind a confirmation,
because what these rows hold is work you wrote by hand.

## Getting started

1. **Install the CLI:**

   ```powershell
   npm install -g git-review-workflow
   ```

   Homebrew, a native Windows (PowerShell) installer and a no-Node one-liner are
   all in the [installation guide](https://github.com/EzeVillo/git-review-workflow#installation).

2. **Tell it where PRs are integrated,** once per repository — from the panel
   (**Set the base branch**) or on the command line:

   ```powershell
   git config reviewworkflow.base develop
   ```

3. **Open the `git review` tool window** (View → Other Windows, or Tools → git
   review) and hit **Start a review**. It asks for the branch, where to read it
   from, the range, and how to read it — offering only the layouts the CLI
   reports as viable for that PR.

## Commands

**Tools → git review** holds the full action set: the review lifecycle (Start,
Continue, Finish, Save, Cancel, Undo/Resume Finish), reading it (Next/Previous
Entry, Go to Entry, Open Entry, Open Changes, Show Why) and everything around it
(Set the Base Branch, Set the Remote, Clean, Forget, Discard, Preview Edits and
*(stat)*, Compare Revisions, Walkthrough Init/Build, How to Install the CLI, Show
CLI Log). Three of them — Forget, Preview Edits (stat), Show CLI Log —
are menu-only; the rest also appear on the panel where they apply.

A menu entry and the panel button of the same name run the same code, so they ask
the same questions. Anything that needs a decision asks for it in a picker: which
branch, which origin, which reading order, where the finish should land, which
saved review to continue. Cancelling a picker cancels the action — nothing is
chosen on your behalf.

Each action shells out to the matching `git review` verb — the extension never
invents a second way to change review state. Mutations ask for a confirmation
that names what will happen; preview is read-only and does not.

## What the panel offers, situation by situation

| Situation | Controls |
|-----------|----------|
| cli-missing | install title, npm command + **Copy**, **Other install options** |
| no-review setup | **Set the base branch** (primary) |
| no-review ready | inventory, **Start a review**, Walkthrough (the row for the walkthrough you wrote — named after the branch, with Init or Update, Build and Copy for agent — and the two authoring guides) / Compare / Settings / Support |
| finish-pending | **Clean** / **Undo finish** |
| review walk | **File** / **Diff**, prev/next, **open in editor** — no footer sections |
| review whole | file rows, one **Diff** each |
| finish-conflict | **Undo** / **Continue** (no nav) |

The tool window toolbar carries **Refresh**, **Finish**, **Save**, **Cancel** and
**Preview edits**; each appears only in the situations it applies to.

## Requirements

- **Windows** (Visual Studio is Windows-only)
- Visual Studio **2022** (17.x) or later
- `git` on `PATH`
- **[git-review-workflow](https://github.com/EzeVillo/git-review-workflow) 0.13.0
  or newer**
- A **single-folder repository.** Multi-root solutions are not supported: the
  panel needs exactly one git repository root, the same way the CLI has one cwd

## Settings

**Tools → Options → git review**:

| Setting | Default | What it does |
|---------|---------|--------------|
| **Path to git-review** | *(empty)* | Path to the `git-review` executable, for when `git` does not discover it. Empty means the extension invokes `git review`. |
| **Default source** | `remote` | Which origin the start wizard preselects: `remote` (fetch and review the remote tip), `local` (no fetch), `offline` (no network at all). |

## Troubleshooting

The panel reports what it found rather than failing silently — a missing CLI, a
version too old, a repository with no base configured — and offers the action
that fixes it. When you need the detail, **Tools → git review → Show CLI Log**
prints every invocation the extension made and what came back.

Reading review state is several `git` processes, and process creation is far more
expensive on Windows than elsewhere — around a second for a full refresh on a
large repository. The panel draws a skeleton while it waits rather than blocking,
so a slow refresh looks like a refresh, not a hang.

## Privacy

No telemetry. No network calls except the ones you trigger through the CLI
(`start` may fetch; `forget --delta --stale` may fetch). Support links open
GitHub in your browser or your email application.

## Learn more

- [Project README](https://github.com/EzeVillo/git-review-workflow#readme) — the full command surface, the walkthrough
  format, and how the workflow fits together. Also in
  [Spanish](https://github.com/EzeVillo/git-review-workflow/blob/main/README.es.md).
- [Website](https://git-review.ezevillo.com/)
- [Report a bug](https://github.com/EzeVillo/git-review-workflow/issues/new?template=bug_report.yml)
- [Contributing to the extension](https://github.com/EzeVillo/git-review-workflow/blob/main/visualstudio-extension/CONTRIBUTING.md) — building it, running it in
  Visual Studio, the tests and the VSIX.

## License

[MIT](./LICENSE) © EzeVillo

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
