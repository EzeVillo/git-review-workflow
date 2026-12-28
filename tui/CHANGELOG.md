# Changelog

Notable changes to the **git review** terminal UI. The CLI it drives has its own
[changelog](../CHANGELOG.md) and its own
[releases](https://github.com/EzeVillo/git-review-workflow/releases).

This project follows [semantic versioning](https://semver.org/spec/v2.0.0.html)
and the [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) format.

## [0.5.0] — 2026-12-28

Requires `git review` CLI 0.14.0 or newer.

### Added

- **Find a changed file by its path.** Press `/`, type part of the path and press
  Enter to open its diff.
- *Go to entry* is also a control beside previous and next.

### Changed

- Finish says what each destination does with your edits. The PR branch is now one
  option with one name, instead of three that depended on your local branch.
- After you finish in a new checkout, the terminal UI warns that the original folder
  still shows the whole PR as uncommitted changes, and that switching branches
  there would take them along.
- *Go to entry* opens the diff of the entry you pick, and narrows the list as you
  type. It used to open the file in your editor.

### Fixed

- *Diff* and *Open* work when you start the terminal UI from a subfolder. *Diff*
  was empty, and *Open* gave the editor a path that does not exist.
- The diff of a file with brackets in its name, such as `[id].tsx`, no longer
  includes other files that match it as a pattern.

## [0.4.0] — 2026-12-21

Requires `git review` CLI 0.13.0 or newer.

### Added

- **Images in comments.** The Add comment form takes the path of a PNG, JPEG, GIF
  or WebP image of up to 5 MiB, typed or dropped on the terminal. Press Enter
  after each one.
- Compare lists tags after the branches, newest version first, so you can compare
  two releases without typing their names.
- The current entry and *Go to entry* mark which files are key and which ones the
  walkthrough does not cover. A keys-only review says that it is one.

### Changed

- A walkthrough that covers few of the files says so, for example "covers 5 of
  300 files", and you can build your own reading order instead. One that came
  with an earlier PR no longer guides the next.
- Keys only shows the entries marked key and then every file the walkthrough does
  not cover.
- *Go to entry* says that picking an entry does not move the cursor.

### Fixed

- A diff that fits on one screen stays open until you close it. It used to
  disappear at once and show up only after you quit.
- Save in the Add comment form says what is missing and takes you to that field.
  It used to do nothing.

## [0.3.1] — 2026-12-20

Requires `git review` CLI 0.11.0 or newer.

- The key bar named `j` and `k` the wrong way round. It now says that `j` moves
  down and `k` moves up, which is what they always did.

## [0.3.0] — 2026-11-16

Requires `git review` CLI 0.11.0 or newer.

- Compare asks which revision to review first. Choose a local branch, its
  last-fetched copy, or the current remote version for either side.
- Start offers reading layouts for the revisions it will actually open.
- Finish offers to update a behind local PR branch before applying corrections.
- Add comment stays visible below the scrollable review.

## [0.2.0] — 2026-11-10

Requires `git review` CLI 0.10.0 or newer.

### Added

- **Review comments.** Capture private Local notes or Shared comments intended
  for the pull request. Add general notes or attach them to an exact code
  selection. Browse full text and the original diff, delete individual entries
  without renumbering, and copy the path of a Local document.
- Find delivered Shared comments on the branch, including in a fresh clone.
  Save and Continue preserve both preparations. Finish stages changed Shared
  comments with any code fixes, and Local stays private. Comparisons retain Local
  notes automatically when closed.
- Find Sponsor and Contact in Support.

### Changed

- **Compare** distinguishes local branches, remote-tracking branches and tags
  with the same name. The panel shows the Base and Inspect revisions throughout
  the review. Compare offers modes for the selected range and keeps its own
  reading order pinned to that range.
- Show the main review state while Comments loads independently. Reuse the
  state returned by the CLI for Next, Previous, Save, Continue and Add comment
  when available. This cuts repeated reads, especially on Windows.
- Validate review actions against the displayed state inside the CLI. If that
  state changed, refresh the panel so the reviewer can decide how to proceed.
- Show exact comment ranges in historical diffs, including ASCII and
  monochrome views. Press `d` in the comment browser for revision details.

### Fixed

- Keep comment controls reachable with keyboard focus and the mouse wheel
  while preserving the key bar and click targets.
- Detect external saves of repository Shared, including atomic file
  replacement and linked worktrees.

## [0.1.0] — 2026-09-01

First release. Requires `git review` **0.9.0** or newer — the version that
introduces the `ui` verb.

### Added

- **The whole review, in a terminal pane.** `git review ui` (or `git review-ui`)
  opens a panel for the repository you are standing in: start a review, walk it
  with `n`/`p`, open an entry or its diff in your editor, ask why an entry is in
  the reading order, and finish, save or cancel — without leaving the pane. Below
  that sit the same sections the editor clients draw: the reviews in the
  repository, *Walkthrough* with the two authoring guides, the reading orders you
  finished with, the branches of edits a `finish` left behind, *Compare*,
  *Settings* and *Support*.

- **It reads the CLI and nothing else.** Every piece of state comes from
  re-invoking `git review`'s porcelain records; the client never inspects the
  repository on its own. Which means it cannot disagree with the CLI about what
  is going on, and a `git review next` you run in a second terminal shows up here.

- **A key bar that reflects the situation.** `j`/`k` move the focus, `enter`
  activates it, `n`/`p` move the review's cursor and are reserved for that alone,
  `r` refreshes, `:` opens the action list, `g` picks an entry, `m` toggles mouse
  reporting, `q` quits. The bar is drawn from the same table the keys resolve
  from, so a key that exists and is not shown is impossible, and one that no
  longer applies disappears rather than failing quietly.

- **Everything is reachable by keyboard alone, and everything by mouse alone.**
  Mouse reporting starts on and `m` turns it off, which is what gives your
  terminal's own text selection back.

- **It respects the terminal it is in.** `NO_COLOR` (any value) drops colour, and
  a non-UTF-8 locale or console code page switches to an ASCII glyph set — the two
  decided independently, so a terminal that sets `NO_COLOR` does not also lose its
  box glyphs. Both are decided once at startup. Rendering is pinned by golden
  files at 80×24 and 120×40 in both glyph sets.

- **The pane keeps up without polling.** Filesystem events on the gitdir bring a
  refresh forward; there is no timer asking the CLI how things are going. On
  network mounts whose notifications are unreliable, `git config
  reviewui.pollseconds 45` arms a read only when that long has passed with no
  other refresh — every normal refresh resets the floor, so it adds nothing while
  notifications are arriving. `GIT_REVIEW_UI_WATCH=0` turns event acceleration off
  entirely for support, leaving keys, focus, mutations and `r` reading the CLI as
  usual.

- **`-h` and `--version`, and a refusal for anything else.** `git review ui`
  passes every argument through unchanged, so a typo lands on the binary; it says
  so on stderr and exits non-zero rather than coming up as if nothing had been
  asked. All three answer before any terminal state is read, so they work in a
  pipe and with no TTY.

- **A credential prompt cannot hang the pane.** Network invocations run with
  terminal prompts disabled and a timeout; a repository that would ask for
  credentials comes back to the panel with a diagnosis.

- **It says nothing before it has looked.** Until the first situation resolves,
  the panel reads *Reading the review state…* — and reporting a missing CLI takes
  evidence that names it, so a timeout or a spawn failure for some other reason is
  retried rather than published as "not installed".

- **Every wait has a visible, stable surface.** Refreshes and mutations keep the
  last truthful panel in place, disable stale controls immediately, and show
  action-specific progress after a short anti-flicker delay. The Start assistant
  keeps a loading surface between questions; failures and acknowledgements stay
  fixed above the key bar instead of being clipped by a long inventory. Creating
  an authoring guide refreshes the panel and opens its reported path, or names the
  created file when no editor is configured.

- **Confirmation only for what cannot be undone.** Starting a review does not
  confirm; discarding edits, deleting a reading order and the rest do, from
  wherever you reach them — the body, a key or the action list all arrive at the
  same dialog.

### Packaging

Installed with `brew install EzeVillo/git-review-workflow/git-review-ui`, or by
opting into it in either one-line installer (`GIT_REVIEW_WITH_UI=1` on the shell
one, `-WithUi` on the PowerShell one), which verifies the archive's checksum and
leaves the CLI installed if anything about the TUI fails. Seven static binaries
are attached to each `tui-v*` release: macOS and Linux on arm64 and amd64, Linux
armv7, and Windows on amd64 and arm64. There is no package registry.
