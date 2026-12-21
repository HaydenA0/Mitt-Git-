# Mitt guide

Everything mitt does, in detail. New here? Start with the [overview](../README.md).

## Contents

- [Install](#install)
- [Quick start](#quick-start)
- [Commands at a glance](#commands-at-a-glance)
- [Everyday work](#everyday-work): status, commit, diff
- [Tracking](#tracking)
- [Branches](#branches)
- [History](#history): the history view, `log`, `dp`, `cc`, `uncommit`, `split`, `show`, `blame`
- [Merging](#merging): the merge panel, partial merges, `-force`
- [Overwriting a branch](#overwriting-a-branch): `overwrite`, matching GitHub again
- [Working with GitHub](#working-with-github): connect, push, update, `push -force`
- [Starting, adopting and leaving](#starting-adopting-and-leaving)
- [How mitt stays plain git](#how-mitt-stays-plain-git)
- [Development](#development)

## Install

mitt needs **git 2.40 or newer**. [fzf](https://github.com/junegunn/fzf) is optional: it powers the Tab pickers.

**Homebrew** (macOS and Linux) installs mitt and a recent git:

```sh
brew install HaydenA0/tap/mitt
brew upgrade mitt     # later, to update
```

**Prebuilt binary**, for macOS and Linux on Intel or ARM, without cloning anything:

```sh
curl -fsSL https://raw.githubusercontent.com/HaydenA0/Mitt-Git-/main/install.sh | sh
```

The script downloads the latest release for your system, checks it against the release's checksums, and installs it into `~/.local/bin`. To install somewhere else, pass the folder: `… | sh -s -- /usr/local/bin`. Run it again to update.

**From source** (needs Go 1.27+):

```sh
git clone https://github.com/HaydenA0/Mitt-Git-.git
cd Mitt-Git-
./install.sh
```

In a checkout with Go installed, `install.sh` builds mitt and links it into `~/.local/bin`, so updating is `git pull && ./install.sh`. Without Go, it installs a prebuilt release instead (or use `./install.sh --download`). It tells you if the folder isn't on your PATH and how to set up Tab completion, and `./install.sh --uninstall` removes mitt. `mitt version` shows which version you have.

**On macOS:**

- The git that comes with Apple's developer tools is older than 2.40. Homebrew's mitt brings a newer git along. Otherwise, run `brew install git` and open a new terminal. mitt tells you if your git is too old.
- If you download a release with a browser instead of the commands above, macOS may block it as "from an unidentified developer". Run `xattr -d com.apple.quarantine mitt` on the file to allow it.

**Coming from sg?** Mitt used to be called sg. `./install.sh` replaces the old `sg` command, and the first time you run mitt in a repo sg used, it moves sg's state over (track list, set-aside work, backups). Replace the `sg completion zsh` line in your `.zshrc` with the one below.

**Tab completion (zsh).** Add this at the end of your `.zshrc`, after any other plugins that use Tab (fzf, fzf-tab):

```sh
command -v mitt >/dev/null && source <(mitt completion zsh)
```

Then Tab after a command opens a picker: files for `track`, `untrack`, `diff` and `blame`; branches for `sb`, `db`, `push`, `update`, `merge` and `overwrite`; the history view for `go`; changed files after `mitt c ... -only`; and right after `mitt `, branches to switch to. Everywhere else, Tab does what it did before. It also adds `mittcd`, which picks one of [your repos](#mitt-repos-all-your-repos) and takes you there.

## Quick start

```sh
mitt init                       # new repo: main branch, first commit, tracking nothing yet
mitt track src README.md        # choose what mitt cares about
mitt c "first real commit"      # commit everything tracked
mitt nb feature                 # new branch, switch to it
# ...work...
mitt c "add the feature"
mitt merge to main              # merge the current branch into main
mitt connect git@github.com:you/project.git
mitt push
```

Already have a git repo? Run `mitt init` inside it. mitt sets itself up and changes nothing in your history.

## Commands at a glance

| Command | What it does |
|---|---|
| `mitt` | Status: branch, all branches (↑ ahead / ↓ behind), recent commits, what the next commit includes |
| `mitt repos [-paths]` | The repos you've used mitt in and what needs attention (also `mitt` outside a repo) |
| `mitt init` · `mitt clone <link>` · `mitt leave` (or `mitt uninstall`) | Start a repo, adopt an existing one, clone one, or remove mitt cleanly |
| `mitt commit "msg"` · `mitt c msg` | Commit everything tracked in one step (quotes optional) |
| `mitt c msg -only <path...>` | Commit only the changes in some files or folders, or some lines (`file:10-20,42`) |
| `mitt diff [path...]` | Exactly what `mitt commit` would commit (`--stat` and other git diff options work) |
| `mitt track` · `mitt t [path...]` | Start tracking paths; with no path, show what's tracked |
| `mitt track -new` | Track everything new that nothing tracks yet, after showing it |
| `mitt untrack` · `mitt ut <path...>` | Stop tracking paths (files stay on disk) |
| `mitt newbranch` · `mitt nb <name>` | New branch from here, and switch to it |
| `mitt switchbranch` · `mitt sb <branch> [-carry]` | Switch branch |
| `mitt <branch> [-carry]` | Switch branch, shorter (Tab after `mitt ` picks one) |
| `mitt deletebranch` · `mitt db <branch>` | Delete a branch |
| `mitt tree` | Full-screen history graph: look around, pick a commit or branch and go there |
| `mitt log [n]` | The same history as plain text, for `less`, `grep` and scripts |
| `mitt go` · `mitt to <commit/branch>` | Go to a commit or branch directly |
| `mitt drop` · `mitt dp` | Drop the commits after the one you moved to |
| `mitt combine` · `mitt cc [n]` | Combine commits next to each other into one |
| `mitt uncommit` · `mitt uc` | Take back the last commit, leaving its changes in your files |
| `mitt split <commit> -plan <file>` | Turn one commit into several, as a plan says |
| `mitt show [commit] [-lines]` | A commit's message and changes; `-lines` lists them with the ranges a split plan uses |
| `mitt blame <file> [-text]` | Every change to a file, who made it, and who wrote each line |
| `mitt merge <from> [to <into>]` | Merge branches, with a conflict panel when they clash |
| `mitt overwrite <branch> with <source>` | Make a branch an exact copy of another (or of GitHub's version) |
| `mitt connect [link]` | Connect to GitHub or another remote, or show the connection |
| `mitt push [branch...] [-force]` | Push branches (`-force` replaces history you rewrote) |
| `mitt update [branch... \| all]` | Pull in new commits from the remote |

There are no other commands. For anything rare, plain git works alongside mitt.

## Everyday work

### `mitt`: status

Run `mitt` with nothing after it. It shows:

- the current branch, or the old commit you're on (`On old commit 1a2b3c4 "fix login" (3 commits behind main)`);
- what's tracked;
- every branch, how far it is ahead (↑) or behind (↓) its copy on the remote, and notes such as `(unfinished work set aside)`;
- the last 5 commits;
- every change the next `mitt commit` will include, the same way `mitt diff` and the commit see it. Moves show as `renamed old → new`, and a new folder with more than 10 files shows as one line, e.g. `new  node_modules/ (2341 files)`.

### `mitt repos`: all your repos

mitt remembers each repo you use it in. Run `mitt` outside a repo (or `mitt repos` anywhere) to see them, most recently used first, each with its branch and anything left to do:

```
Not in a repo. Your repos, most recently used first:
  simpleget             main  3 uncommitted changes · 2 not pushed
  firefoxCustomization  main  clean
  api (work)            dev   1 behind
  api (home)            main  clean
```

- `mitt repos -paths` adds where each one is. Two repos with the same name get just enough of their folder to tell them apart.
- **Not pushed** and **behind** compare with what mitt last saw of the remote: it never goes online for this (`mitt update` refreshes it).
- `mitt repos -pick` picks one with fzf and prints its path. The zsh setup adds `mittcd`, which uses it to take you there.
- A repo you delete drops off the list, and one you move shows up at its new place the next time you use mitt there. `mitt repos -forget <name or path>` takes one off by hand.

The list is kept in `~/.local/state/mitt/repos` (or `$XDG_STATE_HOME/mitt/repos`): only paths and dates, nothing from inside the repos.

### `mitt commit`

```sh
mitt c fix the login redirect
```

Stages everything tracked (new, changed and deleted files) and commits it. There's no `add` step. While a conflict is being fixed, it refuses until the conflicted files no longer have conflict markers (`<<<<<<<`).

**Committing only part of your changes.** Put `-only` after the message, then the files or folders to commit:

```sh
mitt c fix the login redirect -only src/auth
mitt c fix a typo -only README.md docs/
```

Only the changes in those paths go into the commit. Everything else stays in your files, uncommitted, exactly as it was: nothing is "staged" or remembered for later, so plain `mitt` still shows it. `mitt diff src/auth` shows beforehand exactly what such a commit will contain, and Tab after `-only` picks from the changed files.

The usual rules apply inside those paths: only tracked files count (naming an untracked file asks you to `mitt track` it first), and files matching `.gitignore` are removed from the repo. A merge has to be committed whole, so `-only` isn't allowed while one is being finished. If you moved a file, name both the old and the new path, or the commit will only have one half of the move.

**Committing some lines of a file.** Add the line numbers after the file name, as `file:from-to`, one line, or several separated by commas:

```sh
mitt diff -lines auth.go                      # every change, with the lines that pick it
mitt diff auth.go:2,5                          # what that commit would contain
mitt c add the rate limit todo -only auth.go:5
mitt c rewrite login -only auth.go:2 README.md # lines and whole files can be mixed
```

The numbers are the file's lines as it is now, the same numbers your editor shows. Your file never changes, so the numbers stay the same across several commits: read once, then commit piece by piece.

What a range picks follows the changes:

- **Added lines**: exactly the lines you name.
- **A rewrite** (old lines replaced by new ones): all of it, as soon as your range touches one of its new lines. Half a rewrite is never what you mean. If your range only covered part of it, mitt says so: `auth.go:3 is part of the change at 2-4 (rewrote 2 lines into 3): took all of it`.
- **A deletion** has no line of its own, so it's picked when your range covers the lines on both sides of where it was (line 1 for the top of the file, the last line for the end).

`mitt diff -lines` shows each change with the exact range to use:

```
auth.go
  2        ~ rewrote 3 lines into 1: checkPassword(user, pass) …
  5        + // TODO: rate limit
  8-9      - deleted: b()
```

A range that picks nothing is refused with the ranges that would, e.g. `auth.go:3 has no changes (its changes are at 2, 5, 8-9)`. Deleted files, binary files and files matching `.gitignore` can only be committed whole. A file losing its final newline changes its last line, which counts as part of any change right before it.

This is meant for scripts and AI agents. A full-screen picker for doing it by hand (`mitt c -p`) is planned.

The split commits hold code you never ran on its own, since your files still have everything: if it matters, check that each part builds. After a line commit, mitt reminds you when the committed version of a file never existed on disk.

To split a commit that's already made, see [`mitt split`](#mitt-split-turn-one-commit-into-several), which can test each piece for you (`-check`).

### `mitt diff`

```sh
mitt diff               # everything the next commit includes
mitt diff src/login.c   # just these paths
mitt diff --stat        # git diff options pass through
mitt diff -lines        # each change with its line numbers, for -only file:10-20
mitt diff f.go:10-20    # what mitt c msg -only f.go:10-20 would commit
```

New files are included, and renames are detected. It never changes your git state.

## Tracking

mitt only commits what it tracks.

- A repo made with `mitt init` starts **tracking nothing**: `mitt track src README.md` picks what matters, and `mitt track .` takes everything.
- A cloned or adopted repo starts **tracking everything** git already tracks. Narrow it with `mitt untrack`.
- `mitt untrack <path>` takes the path out of the repo on the next commit. The files stay on disk. Untracking everything (`mitt ut .`) asks first.
- The latest command wins, so `mitt t src` then `mitt ut src/tmp` tracks `src` except `src/tmp`.
- New files inside a tracked folder are tracked already. For new things elsewhere, `mitt track -new` lists them all and asks before tracking them:

```
This starts tracking:
  TODO.md
  notes/  (3 files)
  .env  .env looks like a secret
To stop one being offered: mitt untrack it, or put it in .gitignore.
Track them? [y/N]
```

  Each folder is listed once with how many files it holds, so a surprise `node_modules/ (41203 files)` stands out, and names that usually hold keys or passwords (`.env`, `*.pem`, `id_rsa`, ...) are flagged. It never offers what `.gitignore` (or your personal git ignore file) keeps out, or what you `mitt untrack`ed. Nothing is committed: it only starts tracking.

Your track list is personal. It's stored in `.git/info/exclude` (git's local, never-committed ignore file), so it doesn't affect anyone else.

**`.gitignore` always wins.** Anything that matches the project's `.gitignore` is never in the repo. If you commit `node_modules/` and later add it to `.gitignore`, the next `mitt commit` removes it from the repo (keeping it on disk), and `mitt` and `mitt diff` show this beforehand:

```
  removed   node_modules/ (2341 files)  in .gitignore, stays on disk
```

## Branches

```sh
mitt nb feature     # create and switch; uncommitted changes come along
mitt sb main        # switch
mitt main           # the same, shorter (Tab after "mitt " picks a branch)
mitt sb main -carry # switch, bringing uncommitted changes along
mitt db feature     # delete
```

**Unfinished work stays with its branch.** When you leave a branch with uncommitted changes, mitt sets them aside and tells you. When you come back, they're put back.

```
$ mitt sb main
On main
! feature had 2 uncommitted changes, set aside until you come back (mitt sb feature).
```

If the branch's code changed in the meantime and your work clashes with it, the merge panel opens right away. Your files are written only once every clash is decided. Pressing `q` keeps the work set aside, with your files untouched, and `mitt sb <branch>` on the same branch tries again.

**`mitt <branch>`** is `mitt sb <branch>` with less typing, `-carry` included. Commands always win, so a branch named like one (`log`, `update`, ...) needs `mitt sb log`: `mitt nb` warns when you create one. A word that's neither a command nor a branch is an error that suggests the closest one, e.g. `no command or branch named comit (did you mean commit?)`.

`mitt db` won't delete the branch you're on. If deleting would lose commits that exist nowhere else, or set-aside work, it lists them and asks first.

## History

### `mitt tree`: the history view

`mitt tree` takes over the screen with a graph of all your branches. Each branch has its own lane and colour, with a note where it started, and the selected commit's details and full diff sit beside it.

```
╭─ History ─────────────────────────────────╮╭─ Commit ──────────────────────────╮
│   ◉  [newFeature] other thing added       ││ Fix login redirect loop           │
│   ●  Object adding                        ││                                   │
│ ╭─╯  newFeature started here              ││ Users were bounced between ...    │
│ ●  [main] Init                            ││                                   │
│ ●  Initial commit                         ││ ▍ login.c                         │
╰───────────────────────────────────────────╯╰───────────────────────────────────╯
```

| Key | Action |
|---|---|
| ↑ ↓ / j k, PgUp PgDn, g G, mouse wheel, click | Move through commits |
| Tab / Shift-Tab | Next / previous branch |
| `/` then `n` `N` | Search messages and branch names |
| → or `l` | Read the commit's changes (↑↓ scroll, `]` `[` next / previous file, ← back) |
| Enter | Go there: a branch's newest commit switches to that branch; any other commit moves you to it |
| `q` / Esc | Quit, changing nothing |

`mitt go <commit or branch>` (or `mitt to`) goes there directly; with nothing after it, it opens the view too. Unfinished work is set aside like `sb` does.

**Committing on an old commit** puts the commit on a new branch, so it isn't lost. mitt asks for a name and suggests one made from the old commit's message.

### `mitt log`: history as text

`mitt log` prints the same graph as plain text, one commit per line, and exits, so it works with other tools:

```sh
mitt log                 # every commit on every branch
mitt log 20              # only the newest 20
mitt log | grep login    # find a commit, then: mitt go <its hash>
mitt log | less
```

```
  ●  52ac886 [fix] Fix the typo (1 hour ago, Sam)
◉ │  e60c834 [main] Add the login page (2 hours ago, Sam)
├─╯  fix started here
●  a86e21b Start the project (1 day ago, Sam)
```

In a terminal it's in colour. Piped into another command it's plain text.

### `mitt drop` (`dp`): drop what comes after

On an old commit, `mitt drop` (or `mitt dp`) cuts its branch back to that commit, dropping the commits after it. It lists them and asks first, keeps a backup (`refs/mitt/backup/<branch>`), and prints the undo command.

### `mitt combine` (`cc`): combine commits

```sh
mitt cc       # mark the commits in the history view (Space marks, Enter combines)
mitt cc 3     # combine the last 3
```

The commits must be next to each other on the current branch: other branches' commits are dimmed, and Enter explains if the marks don't fit. You type a new message (Enter keeps the oldest one's), and the original messages are listed in the new commit's description. Later commits keep their exact content and authors, and your files aren't touched. It keeps a backup and prints the undo command.

### `mitt uncommit` (`uc`): take back the last commit

`mitt uncommit` (or `mitt uc`) undoes the last commit and leaves its changes in your files, uncommitted, as they were just before you committed. Your files aren't touched. Commit again, all at once or in pieces with `mitt c -only`. If you already had uncommitted changes, they're mixed with the commit's, and mitt says so. It keeps a backup and prints the undo command, and if the commit was already pushed, `mitt push -force` replaces it afterwards.

### `mitt split`: turn one commit into several

For a commit that's too big, even an older one. Write a plan, one line per new commit, `message: what goes in it`, using files, folders and `file:10-20,42` lines like `mitt c -only`, or `*` for everything the pieces before it left:

```sh
mitt show -lines 859978f          # its changes, with the ranges to use
mitt split 859978f -plan - <<'EOF'
# blank lines and lines starting with # are skipped
Add the line-picking engine: src/lines.go
Wire lines into mitt c -only: src/commit.go src/main.go:17-18
Add mitt diff -lines and the preview: src/diff.go src/main.go:47-49
Tests and docs: *
EOF
```

- **Line numbers** are the file as it is in that commit (what `mitt show -lines` shows), so they're the same in every line of the plan. Ranges pick changes the same way as [for `mitt c -only`](#mitt-commit).
- **Nothing is lost**: the pieces together must be exactly the commit. If something isn't in any piece, mitt refuses and names it, e.g. `no piece takes these changes from 859978f: src/f.txt:8-9 docs/README.md`.
- **All or nothing**: any problem in the plan and nothing changes. Errors name the plan line.
- **No conflicts**: the commits after it keep their exact content and are rebuilt on top, and your files, including uncommitted work, are never touched.
- `-dry` lists the commits it would make, with their stats, and changes nothing.
- **`-check "command"`** tests each piece before splitting: mitt puts the piece's files in a temporary folder and runs the command there, from the folder you're in (e.g. `-check "go test ./..."`). If a piece fails, nothing is split: mitt names the plan line and shows the end of the output (all of it is in `.git/.mitt/check.log`). The last piece is the commit itself, so it isn't run again. Only committed files are there, so a command that needs something untracked (installed packages, a `.env`) has to set it up itself. Without `-check`, mitt reminds you the pieces were never built or tested on their own: each one is a version of the code that never existed on disk.

Each piece keeps the original author and date. It keeps a backup and prints the undo command, and if the commit was already pushed, `mitt push -force` replaces it afterwards. Merge commits, and commits with a merge after them, can't be split.

`mitt show [commit] [path...]` without `-lines` shows a commit's message, stat and diff (default: the last commit).

### `mitt blame`

```sh
mitt blame src/login.c
```

A full-screen view of every change to the file, following renames, with a summary like `7 changes by 2 people: Ann (5), Sam (2)`. The right side shows what each change did to this file. Press `L` to see who wrote each line, and Enter on a line opens the change that wrote it. `mitt blame f.c -text` prints the list as plain text instead, one change per line (hash, author, age, message), for `less` and `grep`. It does that automatically when piped (`mitt blame f.c | less`).

## Merging

```sh
mitt merge feature to main    # merge feature into main (you don't need to be on main)
mitt merge feature            # merge feature into the current branch
mitt merge to main            # merge the current branch into main
```

The merge is worked out in memory, so nothing changes until it's finished. If nothing clashes, it just merges (or moves the branch forward when it has no commits of its own).

### The merge panel

When the branches clash, a full-screen panel lists the files with conflicts and shows each conflict with both versions side by side.

```
 mitt merge · feature → main · 2 conflicts left of 5 · 1 file merged on their own
╭─ Files ─────────────╮╭─ login.c · conflict 1 of 2 ───────────────────────────╮
│ ◐ login.c       1/2 ││ main (yours)              │ feature (theirs)          │
│ ✓ session.c     1/1 ││ ┃ if (password_ok(user))  │ ┃ if (check(user, pass))  │
╰─────────────────────╯╰───────────────────────────────────────────────────────╯
```

| Key | Action |
|---|---|
| ← / `h` | Keep yours (the branch being merged into) |
| → / `l` | Take theirs (the branch being merged from) |
| `b` | Keep both: yours, then theirs |
| `e` | Write it yourself in your editor (`$VISUAL` / `$EDITOR`), which opens with both versions and instructions at the top |
| `c` | Add a comment, saved in the merge commit's message as `file:line: comment` |
| `u` | Make it undecided again |
| `]` `[` · ↑ ↓ · `n` | Next / previous conflict · file · next undecided |
| `F` | Finish: asks for a commit message (Enter for `Merge feature into main`) |
| `q` | Quit, changing nothing |

Decisions are saved as you make them: quit, run the same `mitt merge` again, and it carries on where you stopped.

**Partial merges.** Finishing with conflicts still undecided makes a partial merge. Undecided conflicts keep your version for now, and the commit isn't recorded as a merge, so the next `mitt merge` offers them again. Nothing is ever silently skipped. Only a merge with every conflict decided is recorded as a merge.

### `-force`

`mitt merge feature -force` is a normal merge, except that wherever the two branches clash, the "from" branch's version wins. Everything that doesn't clash, including your own edits elsewhere in the same file, is kept.

`mitt update` uses the same panel when pulled commits clash with yours.

## Overwriting a branch

Sometimes you don't want to combine two branches, you want one to replace the other:

```sh
mitt overwrite main with feature       # the experiment won: main becomes exactly feature
mitt overwrite main with origin/main   # main is a mess: make it match GitHub again
```

The branch after `overwrite` becomes an exact copy of the one after `with`, history included; the source can be any branch, a remote's branch or a commit. Before anything changes, mitt lists what would be lost (commits that exist on no other branch, and uncommitted changes if it's the branch you're on), asks, then asks you to type the branch name. It keeps a backup and prints the undo command. If the old commits were already pushed, `mitt push -force` replaces them on the remote.

(`mitt merge -forcecopy` was the old way to do this.)

## Working with GitHub

```sh
mitt connect git@github.com:you/project.git   # checks the link works before saving it
mitt connect                                  # shows where you're connected
mitt push                                     # current branch (or: mitt push feature main)
mitt update                                   # current branch (or: mitt update all)
```

- **The first `mitt push`** in a repo with no remote asks for the link and connects for you.
- **`mitt update`** fetches, then moves your branch forward, keeping your uncommitted changes. When both sides have new commits it merges them, which needs your changes committed first.
- **If the remote has commits you don't,** `mitt push` tells you to `mitt update` first.

### `mitt push -force`

After rewriting history that's already pushed (`mitt dp`, `mitt cc`, `mitt uc`, `mitt split`, `mitt overwrite`), a normal push is refused. `mitt push -force` replaces the old commits on the remote:

```
This replaces main on origin: 2 commits there will be replaced by your 1 commit.
Leaving the remote:
  ce9c474 D
  d45def9 C
Anyone who already pulled them keeps the old commits.
Replace it? [y/N]
```

It only ever removes commits your branch once contained. If someone else pushed in the meantime, it refuses, shows their commits, and tells you how to bring them in first. Until you push, `mitt update` won't pull the old commits back into your rewritten branch.

## Starting, adopting and leaving

- **`mitt init`** in an empty folder creates a repo on `main` with a first commit, tracking nothing. In an existing git repo it sets mitt up there with your history untouched, tracking everything git tracks.
- **`mitt clone <link>`** clones a repo, tracking everything.
- **`mitt leave`** (or `mitt uninstall`) removes mitt from a repo: its ignore rules, `.git/.mitt/` and its backups. History, branches, remotes and stashes stay exactly as they are, and any work mitt set aside is listed with the git command that restores it. `git status` then behaves as if mitt had never been used. Running `mitt` again later just starts using it again.

## How mitt stays plain git

- **mitt's own state** lives in `.git/.mitt/`:
  - your track list;
  - where you came from when you moved to an old commit;
  - saved merge decisions;
  - notes about rewritten branches.
- **Tracking rules** live in a marked block in `.git/info/exclude`. Your own lines there are left alone.
- **Unfinished work** set aside by mitt is a normal git stash labelled `mitt-autosave: <branch>`, so `git stash list` shows it.
- **Backups** from `dp`, `cc` and `overwrite` are refs under `refs/mitt/backup/`.
- **Merges, partial merges and combined commits** are ordinary commits.

## Development

The code is in `src/` (Go, module `mitt`):

```sh
cd src
go build         # builds ./mitt
go test .        # tests for the history view, merge engine, restore, blame and push -force
```

### Releasing

Pushing a version tag publishes a release:

```sh
git tag v0.1.0
git push origin v0.1.0
```

The [release workflow](../.github/workflows/release.yml) runs the tests, builds mitt for Linux and macOS (Intel and ARM), and publishes a GitHub Release with the builds and a `checksums.txt`. `install.sh` downloads from the latest release.

It also updates the Homebrew formula in [HaydenA0/homebrew-tap](https://github.com/HaydenA0/homebrew-tap), generated by `.github/scripts/formula.sh`, if the repo has a `HOMEBREW_TAP_TOKEN` secret: a token allowed to push to that tap repo. Without it, the release still works and the Homebrew step is skipped.

The full-screen views use [Bubble Tea](https://github.com/charmbracelet/bubbletea) and [Lip Gloss](https://github.com/charmbracelet/lipgloss). Everything else runs the `git` command.

## License

mitt is released under the [MIT License](../LICENSE).
