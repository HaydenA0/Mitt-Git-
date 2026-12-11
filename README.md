# Mitt

*Git with a safety mitt.*

<!-- Hero GIF: the history view (mitt tree) moving through branches, e.g. ![mitt tree](docs/images/history.gif) -->

## A 30-second tour

```sh
mitt init                  # start a repo (or adopt an existing one: history untouched)
mitt track src README.md   # choose what mitt cares about
mitt c first commit        # commit it all, no staging
mitt nb feature            # new branch
mitt c add the feature
mitt tree                  # look around your history
mitt merge to main         # merge this branch into main
mitt push                  # asks where your GitHub repo is, the first time
```

## What it does

### Commit in one step

No staging area: `mitt c fix the login` commits everything you track, and plain `mitt` shows exactly what that will include, renames and all.

<!-- Screenshot: the status screen (mitt), e.g. ![mitt status](docs/images/status.png) -->

### See your whole history

`mitt tree` opens a full-screen graph of every branch, each in its own lane and colour, with each commit's changes beside it. Pick a commit or a branch and go there.

<!-- Screenshot: the history view with a diff open, e.g. ![mitt tree](docs/images/history.png) -->

### Fix merge conflicts side by side

When branches clash, a panel shows both versions next to each other: keep yours, take theirs, keep both, or write it yourself in your editor. Nothing changes until you finish, and you can quit and pick up where you left off.

<!-- Screenshot: the merge panel, e.g. ![mitt merge](docs/images/merge.png) -->

### Switch branches mid-change

Leave a branch with uncommitted work and mitt sets it aside. Come back and it's put back. If the branch changed meanwhile, you decide the clashes before anything is written.

### Hard to lose work by accident

Deleting branches, dropping or combining commits, and force-pushing all ask first, list exactly what's affected, and keep a backup. A force push never overwrites a teammate's commits.

### See who changed what

`mitt blame` shows every change to a file, following renames, and who wrote each line.

<!-- Screenshot: mitt blame, e.g. ![mitt blame](docs/images/blame.png) -->

## Install

**Homebrew** (macOS and Linux):

```sh
brew install HaydenA0/tap/mitt
```

**Prebuilt binary** (macOS and Linux, Intel and ARM):

```sh
curl -fsSL https://raw.githubusercontent.com/HaydenA0/Mitt-Git-/main/install.sh | sh
```

**From source** (needs Go 1.27+):

```sh
git clone https://github.com/HaydenA0/Mitt-Git-.git
cd Mitt-Git-
./install.sh
```

mitt needs git 2.40 or newer ([fzf](https://github.com/junegunn/fzf) is optional). See the [install guide](docs/README.md#install) for other folders, updating, uninstalling and Tab completion.

## Learn more

The **[full guide](docs/README.md)** covers every command, the keys for each full-screen view, how tracking and `.gitignore` work, and how mitt stays plain git underneath.

## License

MIT: see [LICENSE](LICENSE).
