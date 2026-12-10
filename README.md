# sg: Simple Git

**sg** is a small command-line tool that makes everyday git simple. It has a short, fixed set of commands, full-screen views for history, merging and blame, and protections against the classic ways of losing work. Underneath it's 100% standard git: every repo sg touches stays a normal git repo, and `sg end` removes sg completely.

```
$ sg
On main
Tracking everything

Branches
* main      ↑1 origin/main
  feature   local only

Recent commits
  fd523bb Show renames in sg status (2 minutes ago, you)
  7e5ce56 Put set-aside work back through the merge engine (1 hour ago, you)

Changes (sg commit will include all of these)
  modified  src/status.go
  renamed   notes.txt → docs/notes.txt
  new       docs/intro.md
```

## Why sg

- **No staging area.** `sg c "message"` commits everything you track, in one step.
- **Unfinished work stays with its branch.** Switch branches with uncommitted changes and sg sets them aside, then puts them back when you return.
- **Merging you can see.** Conflicts open a full-screen panel with both versions side by side. Nothing changes until you finish, and quitting changes nothing.
- **Hard to lose work by accident.** Anything that deletes or rewrites asks first, lists what's affected, and keeps a backup with an undo command.
- **No lock-in.** sg's state lives in `.git/.sg/`. Plain git works alongside sg at any time.

## Install

You need **Go 1.27+** and **git 2.40+**. [fzf](https://github.com/junegunn/fzf) is optional: it powers the Tab pickers.

```sh
git clone https://github.com/HaydenA0/SimpleGit-SG-.git
cd SimpleGit-SG-
./install.sh
```

`install.sh` checks the requirements, builds sg, and links it into `~/.local/bin`. Pass a folder to put it somewhere else (`./install.sh /usr/local/bin`). It tells you if that folder isn't on your PATH, and how to set up Tab completion. Because sg is linked rather than copied, updating is `git pull && ./install.sh`, and `./install.sh --uninstall` removes it.

**Tab completion (zsh).** Add this at the end of your `.zshrc`, after any other plugins that use Tab (fzf, fzf-tab):

```sh
command -v sg >/dev/null && source <(sg completion zsh)
```

Then Tab after a command opens a picker: files for `track`, `untrack`, `diff` and `blame`; branches for `sb`, `db`, `push`, `update` and `merge`; the history view for `head`. Everywhere else, Tab does what it did before.

## Quick start

```sh
sg init                       # new repo: main branch, first commit, tracking nothing yet
sg track src README.md        # choose what sg cares about
sg c "first real commit"      # commit everything tracked
sg nb feature                 # new branch, switch to it
# ...work...
sg c "add the feature"
sg merge to main              # merge the current branch into main
sg connect git@github.com:you/project.git
sg push
```

Already have a git repo? Run `sg init` inside it. sg sets itself up and changes nothing in your history.

## Commands at a glance

| Command | What it does |
|---|---|
| `sg` | Status: branch, all branches (↑ ahead / ↓ behind), recent commits, what the next commit includes |
| `sg init` · `sg clone <link>` · `sg end` | Start a repo, adopt an existing one, clone one, or remove sg cleanly |
| `sg commit "msg"` · `sg c msg` | Commit everything tracked in one step (quotes optional) |
| `sg diff [path...]` | Exactly what `sg commit` would commit (`--stat` and other git diff options work) |
| `sg track` · `sg t [path...]` | Start tracking paths; with no path, show what's tracked |
| `sg untrack` · `sg ut <path...>` | Stop tracking paths (files stay on disk) |
| `sg nb <name>` | New branch from here, and switch to it |
| `sg sb <branch> [-carry]` | Switch branch |
| `sg db <branch>` | Delete a branch |
| `sg head` · `sg go` · `sg to [commit/branch]` | Full-screen history graph; go to a commit or branch |
| `sg dp` | Drop the commits after the one you moved to |
| `sg cc [n]` | Combine commits next to each other into one |
| `sg blame <file>` | Every change to a file, who made it, and who wrote each line |
| `sg merge <from> [to <into>]` | Merge branches, with a conflict panel when they clash |
| `sg connect [link]` | Connect to GitHub or another remote, or show the connection |
| `sg push [branch...] [-force]` | Push branches (`-force` replaces history you rewrote) |
| `sg update [branch... \| all]` | Pull in new commits from the remote |

There are no other commands. For anything rare, plain git works alongside sg.

## Everyday work

### `sg`: status

Run `sg` with nothing after it. It shows:

- the current branch, or the old commit you're on (`On old commit 1a2b3c4 "fix login" (3 commits behind main)`);
- what's tracked;
- every branch, how far it is ahead (↑) or behind (↓) its copy on the remote, and notes such as `(unfinished work set aside)`;
- the last 5 commits;
- every change the next `sg commit` will include, the same way `sg diff` and the commit see it. Moves show as `renamed old → new`, and a new folder with more than 10 files shows as one line, e.g. `new  node_modules/ (2341 files)`.

### `sg commit`

```sh
sg c fix the login redirect
```

Stages everything tracked (new, changed and deleted files) and commits it. There's no `add` step. While a conflict is being fixed, it refuses until the conflicted files no longer have conflict markers (`<<<<<<<`).

### `sg diff`

```sh
sg diff               # everything the next commit includes
sg diff src/login.c   # just these paths
sg diff --stat        # git diff options pass through
```

New files are included, and renames are detected. It never changes your git state.

## Tracking

sg only commits what it tracks.

- A repo made with `sg init` starts **tracking nothing**: `sg track src README.md` picks what matters, and `sg track .` takes everything.
- A cloned or adopted repo starts **tracking everything** git already tracks. Narrow it with `sg untrack`.
- `sg untrack <path>` takes the path out of the repo on the next commit. The files stay on disk. Untracking everything (`sg ut .`) asks first.
- The latest command wins, so `sg t src` then `sg ut src/tmp` tracks `src` except `src/tmp`.

Your track list is personal. It's stored in `.git/info/exclude` (git's local, never-committed ignore file), so it doesn't affect anyone else.

**`.gitignore` always wins.** Anything that matches the project's `.gitignore` is never in the repo. If you commit `node_modules/` and later add it to `.gitignore`, the next `sg commit` removes it from the repo (keeping it on disk), and `sg` and `sg diff` show this beforehand:

```
  removed   node_modules/ (2341 files)  in .gitignore, stays on disk
```

## Branches

```sh
sg nb feature     # create and switch; uncommitted changes come along
sg sb main        # switch
sg sb main -carry # switch, bringing uncommitted changes along
sg db feature     # delete
```

**Unfinished work stays with its branch.** When you leave a branch with uncommitted changes, sg sets them aside and tells you. When you come back, they're put back.

```
$ sg sb main
On main
! feature had 2 uncommitted changes, set aside until you come back (sg sb feature).
```

If the branch's code changed in the meantime and your work clashes with it, the merge panel opens right away. Your files are written only once every clash is decided. Pressing `q` keeps the work set aside, with your files untouched, and `sg sb <branch>` on the same branch tries again.

`sg db` won't delete the branch you're on. If deleting would lose commits that exist nowhere else, or set-aside work, it lists them and asks first.

## History

### `sg head`: the history view

`sg head` (also `sg go`, `sg to`) takes over the screen with a graph of all your branches. Each branch has its own lane and colour, with a note where it started, and the selected commit's details and full diff sit beside it.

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

`sg go <commit or branch>` goes there directly. Unfinished work is set aside like `sb` does.

**Committing on an old commit** puts the commit on a new branch, so it isn't lost. sg asks for a name and suggests one made from the old commit's message.

### `sg dp`: drop what comes after

On an old commit, `sg dp` cuts its branch back to that commit, dropping the commits after it. It lists them and asks first, keeps a backup (`refs/sg/backup/<branch>`), and prints the undo command.

### `sg cc`: combine commits

```sh
sg cc       # mark the commits in the history view (Space marks, Enter combines)
sg cc 3     # combine the last 3
```

The commits must be next to each other on the current branch: other branches' commits are dimmed, and Enter explains if the marks don't fit. You type a new message (Enter keeps the oldest one's), and the original messages are listed in the new commit's description. Later commits keep their exact content and authors, and your files aren't touched. It keeps a backup and prints the undo command.

### `sg blame`

```sh
sg blame src/login.c
```

A full-screen view of every change to the file, following renames, with a summary like `7 changes by 2 people: Ann (5), Sam (2)`. The right side shows what each change did to this file. Press `L` to see who wrote each line, and Enter on a line opens the change that wrote it. When piped (`sg blame f.c | less`) it prints the list as text.

## Merging

```sh
sg merge feature to main    # merge feature into main (you don't need to be on main)
sg merge feature            # merge feature into the current branch
sg merge to main            # merge the current branch into main
```

The merge is worked out in memory, so nothing changes until it's finished. If nothing clashes, it just merges (or moves the branch forward when it has no commits of its own).

### The merge panel

When the branches clash, a full-screen panel lists the files with conflicts and shows each conflict with both versions side by side.

```
 sg merge · feature → main · 2 conflicts left of 5 · 1 file merged on their own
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

Decisions are saved as you make them: quit, run the same `sg merge` again, and it carries on where you stopped.

**Partial merges.** Finishing with conflicts still undecided makes a partial merge. Undecided conflicts keep your version for now, and the commit isn't recorded as a merge, so the next `sg merge` offers them again. Nothing is ever silently skipped. Only a merge with every conflict decided is recorded as a merge.

### Flags

- **`-force`**: a normal merge, except that wherever the two branches clash, the "from" branch's version wins. Everything that doesn't clash, including your own edits elsewhere in the same file, is kept.
- **`-forcecopy`**: makes the "into" branch an exact copy of the "from" branch, history included. It lists what would be lost, asks twice (the second time you type the branch name), and keeps a backup.

`sg update` uses the same panel when pulled commits clash with yours.

## Working with GitHub

```sh
sg connect git@github.com:you/project.git   # checks the link works before saving it
sg connect                                  # shows where you're connected
sg push                                     # current branch (or: sg push feature main)
sg update                                   # current branch (or: sg update all)
```

- **The first `sg push`** in a repo with no remote asks for the link and connects for you.
- **`sg update`** fetches, then moves your branch forward, keeping your uncommitted changes. When both sides have new commits it merges them, which needs your changes committed first.
- **If the remote has commits you don't,** `sg push` tells you to `sg update` first.

### `sg push -force`

After rewriting history that's already pushed (`sg dp`, `sg cc`, `sg merge -forcecopy`), a normal push is refused. `sg push -force` replaces the old commits on the remote:

```
This replaces main on origin: 2 commits there will be replaced by your 1 commit.
Leaving the remote:
  ce9c474 D
  d45def9 C
Anyone who already pulled them keeps the old commits.
Replace it? [y/N]
```

It only ever removes commits your branch once contained. If someone else pushed in the meantime, it refuses, shows their commits, and tells you how to bring them in first. Until you push, `sg update` won't pull the old commits back into your rewritten branch.

## Starting, adopting and leaving

- **`sg init`** in an empty folder creates a repo on `main` with a first commit, tracking nothing. In an existing git repo it sets sg up there with your history untouched, tracking everything git tracks.
- **`sg clone <link>`** clones a repo, tracking everything.
- **`sg end`** removes sg from a repo: its ignore rules, `.git/.sg/` and its backups. History, branches, remotes and stashes stay exactly as they are, and any work sg set aside is listed with the git command that restores it. `git status` then behaves as if sg had never been used. Running `sg` again later just starts using it again.

## How sg stays plain git

- **sg's own state** lives in `.git/.sg/`:
  - your track list;
  - where you came from when you moved to an old commit;
  - saved merge decisions;
  - notes about rewritten branches.
- **Tracking rules** live in a marked block in `.git/info/exclude`. Your own lines there are left alone.
- **Unfinished work** set aside by sg is a normal git stash labelled `sg-autosave: <branch>`, so `git stash list` shows it.
- **Backups** from `dp`, `cc` and `-forcecopy` are refs under `refs/sg/backup/`.
- **Merges, partial merges and combined commits** are ordinary commits.

## Development

The code is in `src/` (Go, module `sg`):

```sh
cd src
go build         # builds ./sg
go test .        # tests for the history view, merge engine, restore, blame and push -force
```

The full-screen views use [Bubble Tea](https://github.com/charmbracelet/bubbletea) and [Lip Gloss](https://github.com/charmbracelet/lipgloss). Everything else runs the `git` command.
