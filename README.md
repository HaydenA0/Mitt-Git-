# sg: Simple Git

**Git, without the parts that bite.** sg is a small command-line tool with a short set of commands, full-screen views for your history, merges and blame, and guard rails against losing work. Underneath it's plain git: there's no lock-in, and `sg end` removes it from any repo.

<!-- Hero GIF: the history view (sg head) moving through branches, e.g. ![sg head](docs/images/history.gif) -->

## What it does

### Commit in one step

No staging area: `sg c fix the login` commits everything you track, and plain `sg` shows exactly what that will include, renames and all.

<!-- Screenshot: the status screen (sg), e.g. ![sg status](docs/images/status.png) -->

### See your whole history

`sg head` opens a full-screen graph of every branch, each in its own lane and colour, with each commit's changes beside it. Pick a commit or a branch and go there.

<!-- Screenshot: the history view with a diff open, e.g. ![sg head](docs/images/history.png) -->

### Fix merge conflicts side by side

When branches clash, a panel shows both versions next to each other: keep yours, take theirs, keep both, or write it yourself in your editor. Nothing changes until you finish, and you can quit and pick up where you left off.

<!-- Screenshot: the merge panel, e.g. ![sg merge](docs/images/merge.png) -->

### Switch branches mid-change

Leave a branch with uncommitted work and sg sets it aside. Come back and it's put back. If the branch changed meanwhile, you decide the clashes before anything is written.

### Hard to lose work by accident

Deleting branches, dropping or combining commits, and force-pushing all ask first, list exactly what's affected, and keep a backup. A force push never overwrites a teammate's commits.

### See who changed what

`sg blame` shows every change to a file, following renames, and who wrote each line.

<!-- Screenshot: sg blame, e.g. ![sg blame](docs/images/blame.png) -->

## Install

```sh
git clone https://github.com/HaydenA0/SimpleGit-SG-.git
cd SimpleGit-SG-
./install.sh
```

You need Go 1.27+ and git 2.40+ ([fzf](https://github.com/junegunn/fzf) is optional). See the [install guide](docs/README.md#install) for other folders, updating, uninstalling and Tab completion.

## A 30-second tour

```sh
sg init                  # start a repo (or adopt an existing one: history untouched)
sg track src README.md   # choose what sg cares about
sg c first commit        # commit it all, no staging
sg nb feature            # new branch
sg c add the feature
sg head                  # look around your history
sg merge to main         # merge this branch into main
sg push                  # asks where your GitHub repo is, the first time
```

## Learn more

The **[full guide](docs/README.md)** covers every command, the keys for each full-screen view, how tracking and `.gitignore` work, and how sg stays plain git underneath.
