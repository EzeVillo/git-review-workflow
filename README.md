# git-review-workflow

> Review AI-written pull requests with a **guided reading order**: which file
> to read first, why it changed, and where to look closely. The author or a coding
> agent can commit a walkthrough alongside the change; you can also prepare your
> own for a PR that has none.
>
> Follow the whole change in your usual editor. The PR lands as one **staged,
> editable diff** you can run and test. When you finish, your corrections are
> extracted onto a separate branch. Re-review only what changed after an update.

[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Release](https://img.shields.io/github/v/tag/EzeVillo/git-review-workflow?label=release&sort=semver)](https://github.com/EzeVillo/git-review-workflow/releases)

**English** · [Español](README.es.md) · [Website](https://git-review.ezevillo.com/)

Interfaces: [VS Code extension](vscode-extension/README.md) · [JetBrains IDE plugin](jetbrains-plugin/README.md) · [Visual Studio extension](visualstudio-extension/README.md) · [terminal UI](tui/README.md)

Start from its VS Code, JetBrains, or Visual Studio panel, or use the terminal UI.
They guide the workflow while the [CLI](CLI.md) remains available for scripting
and advanced use.

![In VS Code, the panel leads to the file that matters and says why. The reviewer fixes the bug and the tests pass.](docs/media/vscode-overview.gif)

**[Watch the 40-second IDE demo on the website](https://git-review.ezevillo.com/#demo-vscode)** — a 14-file pull request: follow the reading order,
fix the bug, run the tests, leave a comment, and take your changes to a separate branch.

[Read the guide: review a pull request locally](https://git-review.ezevillo.com/guides/review-pull-requests-locally/) — from the first staged diff to your own corrections.

---

A PR can touch many files without telling you where to start. A walkthrough
provides a reading order, a reason for each entry, and a heads-up on what needs
attention. Follow it in your editor, inspect the code beyond the diff, and leave
observations. You can use the author's walkthrough or prepare your own for the
review.

The entire PR stays available as **staged, uncommitted changes**. Run the tests
or edit the code when you need to check something. When you finish, any edits you
made are extracted onto a separate branch. A review can also finish without
code corrections. After an update, you can re-review only what changed.

## Reviewing what an agent wrote

You asked an agent for a feature. It came back with fourteen changed files and a
diff sorted alphabetically — the one order guaranteed to say nothing about the
change. Reviewing that means reconstructing, file by file, reasoning you never
saw in the first place.

As part of the same task, the agent can document its intended change in a
walkthrough: an order for the changed files, why each one matters, and what needs
attention. That explanation travels with the PR for you to check against the
implementation.

Then you open the review in one of the visual clients. It finds the walkthrough
automatically, shows the agent's heads-up on what is delicate, and takes you to
the first file with its explanation. Essential entries are marked as key and the
panel moves through the rest of the order. The whole PR stays staged and editable
throughout, so you can fix what you find inline and finish with your corrections
on a separate branch.

To make it automatic, put this instruction where your agent will read it — its
`AGENTS.md`, `CLAUDE.md`, or your prompt template:

> After making and committing the change, add a reading walkthrough to the PR.
> Order the changed files, write a one-line *why* for each one, include a heads-up
> with what is delicate, mark the few entries a reviewer must not skim, validate
> the walkthrough, and commit it alongside the code.

The result is a plain committed Markdown file, so it also just reads on GitHub
for anyone who never installs this. And you get the same benefit **without the
author on board**: on a PR that carries no walkthrough, the panel can help you
ask your own agent to generate one just for your review.

The reading order helps you navigate the change whether your review ends in
observations, a question for the author, or a correction. When you need to check
behavior, run the code in the same working tree and make an edit if useful.

## Why not just use my IDE's PR view?

git-review-workflow combines a **guided reading order and context** with a
complete, editable PR in your working tree. Follow the explanation, inspect the
implementation, and leave observations. If you make corrections, it separates
them from the author's work when you finish.

|                                 |    View the PR    | Guided order + why, per file  | Edit & run as working tree | Auto-extract your fixes | Incremental re-review | Editor-agnostic |
|---------------------------------|:-----------------:|:-----------------------------:|:--------------------------:|:-----------------------:|:---------------------------------:|:---------------:|
| **git-review-workflow**         |         ✅         |               ✅               |             ✅              |            ✅            |                 ✅                 |        ✅        |
| `gh pr checkout` / `glab`       | ⚠️ plain checkout |               ❌               |             ✅              |            ❌            |                 ❌                 |        ✅        |
| JetBrains *Review Pull Request* |         ✅         |               ❌               |       ⚠️ in-IDE only       |            ❌            |                 ❌                 |        ❌        |
| VS Code *GitHub PR* extension   |         ✅         |               ❌               |       ⚠️ in-IDE only       |            ❌            |                 ❌                 |        ❌        |
| GitHub / GitLab web UI          |         ✅         |               ❌               |             ❌              |            ❌            |            ⚠️ partial             |        ✅        |

The **reading walkthrough** adds an order and a reason for each entry to the
diff. The author (often an AI coding agent) can write it and commit it alongside
the PR. The reviewer panel detects it automatically and presents the files in
that order. You do not need the author or your team to adopt it first: the panel
can help you prepare your own reading order for a single review.

Because the PR is staged changes, tools that read a Git diff can inspect all of
it. You can also ask a coding agent to review that staged diff or help check a
specific observation in place.

When you decide to correct a typo, a name, or a behavior, edit it in your usual
tools. Automatic extraction keeps those corrections separate. You can also leave
an observation and let the author make the change. The guided review is useful
without editing code.

## Quick start

Every interface drives the same CLI, so install it first:

```sh
npm install -g git-review-workflow
```

Then choose the interface you want to work from:

| Interface | Start here |
|-----------|------------|
| **VS Code** | [Install the extension and open the git review panel](https://marketplace.visualstudio.com/items?itemName=EzeVillo.git-review-workflow) |
| **JetBrains IDEs** | [Install the plugin and open the git review tool window](https://plugins.jetbrains.com/plugin/33490-git-review-workflow) |
| **Visual Studio** | [Install the extension and open the Git Review panel](https://marketplace.visualstudio.com/items?itemName=EzeVillo.gitreviewworkflow) |
| **Terminal UI** | [Install and open the terminal interface](tui/README.md#getting-started) |

In a panel or the terminal UI, set the base branch once, then choose **Start a
review**. The interface asks which branch to review and stages the selected
diff in the current checkout. Edit and test there, then choose
**Finish** and **A new checkout** to stage your corrections in another folder.
To open reviews in a separate folder from the start, see
[Isolated review workspaces](CLI.md#isolated-review-workspaces).

Prefer Homebrew, a native Windows (PowerShell) installer, or an install that
does not need Node? See [Installation](#installation). If you prefer scripting
or working directly from a shell, the [CLI reference](CLI.md) documents that
separate interface.

Comparisons offer Local comments only and retain them automatically when closed. Comment forms skip the destination selector when the CLI permits a single option.

In **Compare revisions**, choose each branch by name, then choose the version to use. Fetching a version for Compare leaves local and remote-tracking branches in place.

**Start a review** uses the remote's configured fetch and leaves local and remote-tracking branches in place. If your local PR branch is behind, Finish offers an explicit fast-forward before applying review changes.

Local notes stay private; Shared comments are prepared for the PR. Both documents
coexist, and the destination only applies to the new comment. If asked whether to
continue a previous review, choose whether to restore its Local notes or keep them
separate. Shared comes from the current branch in either case.

From the CLI, `git review comments add --document local` opens your Git editor
for a private observation; choose `--document shared` for prose intended for
the PR. Both documents remain editable Markdown outside the working tree while
reviewing. `finish` leaves changed Shared comments as `.review/comments.md` on
the output branch, staged together with your code edits and ready to commit.
The private Shared preparation is then removed. Save/Continue keeps it until
Finish, including deleted comments. Undo returns it to the review; Cancel
discards that pass and preserves the branch's original comments. Outside a
review, Comments sits between Walkthrough and Compare and reads Shared from
the current branch, including on a fresh clone. Comments inherited from a merged
PR are not copied into a new review. Adding comments requires an active session.
Local comments stay private. **Copy path** copies the absolute path of an existing Local
document from its panel row, including retained results. See [review comments](CLI.md#review-comments) for renumbering,
historical diffs and keeping comparison comments locally.

IDE comment forms offer the exact selected code fragment, the current file, and General, defaulting to the most specific available scope. You can change scope before saving. Existing Local and Shared preparations appear separately and can be deleted during the review. Local results remain editable after Finish.

The comment form labels the text field explicitly. The Diff browser shows a
compact location and a one-line preview, with `…` when the comment is shortened.
The complete comment scrolls below; original revision IDs are folded under
Details, while warnings about unsaved captures stay visible. Diffs open inside
the IDE, with the comment still accessible. In the terminal, `d` toggles Details
and Tab returns to the complete comment. Selected lines are marked on the
recorded version. Local results and pending Shared preparations can also be
deleted after Finish; delivered Shared is read from `.review/comments.md`.

The comment browser also lets you delete an individual comment without changing
the others or their numbers. General comments do not offer a diff.

## Installation

The visual clients share a small command-line foundation. The
[Quick start](#quick-start) above already covers the npm install; expand below
for Homebrew, the native Windows installer, or a no-Node option.

<details>
<summary>Installation methods (npm, Homebrew, Windows, one-line, PATH)</summary>

Pick whichever method matches your setup. The package-manager options are the
easiest and **set up your `PATH` for you**.

### npm (recommended)

If you have [Node.js](https://nodejs.org), this is the one-command install. It
puts `git review` on your `PATH` for you and works on Linux, macOS and Windows.
The package ships the binary for each of those platforms. One small shell
launcher picks the right file and runs it, including from Git Bash, PowerShell
and `cmd` on Windows:

```sh
npm install -g git-review-workflow
```

Update with `npm install -g git-review-workflow@latest`; uninstall with
`npm uninstall -g git-review-workflow`. Tab completion is set up the same way as
the other non-Homebrew installs — see the note below.

### Homebrew (macOS / Linux)

```sh
brew tap EzeVillo/git-review-workflow https://github.com/EzeVillo/git-review-workflow
brew install EzeVillo/git-review-workflow/git-review-workflow
```

That installs the published binary and sets up tab completion.
`brew install --HEAD EzeVillo/git-review-workflow/git-review-workflow` compiles
the CLI from this repository instead, and needs Go. To update a stable install:
`brew upgrade git-review-workflow`.

### Windows (PowerShell)

You still need [Git for Windows](https://gitforwindows.org): `git review` drives
`git`. The command itself is `git-review.exe`. Open PowerShell and run:

```powershell
irm https://github.com/EzeVillo/git-review-workflow/releases/latest/download/web-install.ps1 | iex
```

This downloads `git-review.exe` for your architecture, checks its SHA-256
against the release's `SHA256SUMS`, and installs that file into `~\.local\bin`.
It adds that folder to your user `PATH`. An older install that left an
extensionless `git-review` next to it is removed, because that name would win
over the `.exe`. Open a new terminal after it finishes. Re-run to update; to
uninstall:

```powershell
irm https://github.com/EzeVillo/git-review-workflow/releases/latest/download/web-uninstall.ps1 | iex
```

(If you have Node, `npm install -g git-review-workflow` works on Windows too.
Both install the same `.exe`.)

Pick one install method. Two of them leave two copies in different folders,
and only the first one on your `PATH` runs, so updating through the other one
changes nothing. `git review doctor` lists every copy, says which one runs and
how to remove the rest. The web installers run it when they finish and show
its warnings. If `git review doctor` is not a command, an older copy is the one
running.

### One-line install (Linux, macOS, WSL, Git Bash)

No package manager? This downloads the release binary, checks its SHA-256, and
installs that one file into `~/.local/bin`. With no `REF` it installs
`releases/latest` when that tag is a CLI release `vX.Y.Z`. A tag `vX.Y.Z` at
v0.11.0 or earlier downloads and runs that tag's own installer, with `REF` set
to the tag and the same `PREFIX`. A branch in `REF` is an error: clone it and
run `./install.sh` (Go is required). You don't need to clone the project for
the current release:

```sh
curl -fsSL https://github.com/EzeVillo/git-review-workflow/releases/latest/download/web-install.sh | sh
```

Re-run to update (always installs the latest release). To uninstall (pass the
same `PREFIX` if you overrode it):

```sh
curl -fsSL https://github.com/EzeVillo/git-review-workflow/releases/latest/download/web-uninstall.sh | sh
```

<details>
<summary>From a downloaded copy</summary>

If you cloned or downloaded the project, open its folder in a terminal and run:

```sh
./install.sh
```

This compiles the Go CLI in `cli/` and installs that binary into `~/.local/bin`
(change the location with `PREFIX=/usr/local/bin ./install.sh`). It needs Go.
Undo it any time with `./uninstall.sh`. To update, `git pull` and run
`./install.sh` again.
</details>

<details>
<summary>"command not found" — adding <code>~/.local/bin</code> to your PATH</summary>

Your `PATH` is the list of folders your terminal searches when you type a
command. Homebrew, npm and the PowerShell installer add their folder for you. The
one-line and manual installs use `~/.local/bin`, which is already on the `PATH`
on most systems. If it isn't, the installer prints a note — add it **once** by
pasting one line into your shell's config file:

| If your terminal uses…            | Add this line to the file…       | The line to add                        |
|-----------------------------------|----------------------------------|----------------------------------------|
| **bash**                          | `~/.bashrc`                      | `export PATH="$HOME/.local/bin:$PATH"` |
| **zsh** (default on recent macOS) | `~/.zshrc`                       | `export PATH="$HOME/.local/bin:$PATH"` |
| **fish**                          | *(no file — just run this once)* | `fish_add_path ~/.local/bin`           |

Not sure which one you use? Run `echo $0`. After editing the file, **open a new
terminal** (or `source` the file). Your visual client can then find the CLI.
</details>

<details>
<summary>Windows blocks <code>git-review.exe</code></summary>

`git-review.exe` is not code-signed. Smart App Control in Windows 11, or your
company's policy, can block it even when you install it with npm. The message
may say that "an Application Control policy has blocked this file". You can:

- Install and run `git review` inside WSL, which uses the Linux binary.
- Install 0.11.0, the last version made of shell scripts. If you used the
  PowerShell installer, uninstall that copy first.

  ```sh
  npm install -g git-review-workflow@0.11.0
  ```

On a work computer, you can also ask your administrator to allow the file.
</details>

<details>
<summary>Git Bash on Windows — SSL error during install?</summary>

If you see `schannel: next InitializeSecurityContext failed` or a
`revocation check` message, your Git for Windows is using the Windows SSL
backend. Fix it once, then re-run the installer:

```sh
git config --global http.sslBackend openssl
```

</details>

</details>

## Commit-by-commit reviews

Next and Previous move the reading cursor without changing your files. Edit and
run tests against the full PR in the review checkout.

Add `--isolated` to `git review start` or `git review compare` to open the
review in its own linked checkout and leave your current files alone.
[See isolated reviews](CLI.md#isolated-review-workspaces).

## CLI reference

The panels and terminal UI cover the normal workflow. For every command, flag,
recovery path and advanced flow, see the [complete CLI reference](CLI.md).

## Requirements

- Git 2.23+. Git 2.38+ is recommended for the most accurate comparison when a
  PR merges content from its base branch.
- A configured Git remote.
- `sh`. On Linux and macOS it is the default shell. The published command is a
  native binary, so `git review` also starts from PowerShell and `cmd` on
  Windows, but the binary calls `sh` and the npm launcher is a shell script.
  [Git for Windows](https://gitforwindows.org) provides that `sh`.

## Contributing

Bug reports, fixes and ideas are welcome. See [CONTRIBUTING.md](CONTRIBUTING.md)
for how to run the tests and the release process.

## License

[MIT](LICENSE) © EzeVillo
