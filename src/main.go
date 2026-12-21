package main

import (
	"fmt"
	"os"
)

const usage = `usage: mitt <command> [args]

commands:
  (no command)              show branch, branches, recent commits and changes
  clone <repo.link> [dir]   clone a repository
  repos [-paths]            the repos you've used mitt in, and what needs attention
                            (mitt outside a repo shows them too; -paths: where they are)
        -pick               pick one with fzf and print its path (mittcd in zsh)
        -forget <repo>      take a repo off the list
  init                      create a repo with a main branch and an initial commit
                            (in an existing git repo: set mitt up, history untouched)
  leave, uninstall          remove mitt from this repo, leaving plain git as it was
  commit, c "message"       commit everything tracked
        -only <path...>     commit only the changes in these files or folders,
                            or lines: file:10-20,42 (see mitt diff -lines)
  uncommit, uc              take back the last commit, leaving its changes in your files
  track, t [path...]        start tracking paths (no path: show what's tracked)
        -new                track everything new that nothing tracks yet (lists it, asks first)
  untrack, ut <path...>     stop tracking paths (files stay on disk)
  newbranch, nb <name>      new branch: create it and switch to it (changes come along)
  <branch> [-carry]         switch to a branch: the same as mitt sb <branch>
                            (a branch named like a command needs sb)
  switchbranch, sb <branch> [-carry]
                            switch branch (unfinished work stays with its branch,
                            -carry brings it along instead)
  deletebranch, db <branch> delete a branch
  connect [repo link]       connect to GitHub or another remote (no link: show it)
  push [branch...] [-force] push branches to the remote (default: current branch);
                            -force replaces history you rewrote (dp, cc, uc, split, overwrite)
  update [branch... | all]  pull in new commits from the remote (default: current branch)
  tree                      full-screen history of every branch: look around, pick
                            a commit or branch and go there
  log [n]                   the same history as plain text (for less, grep, ...);
                            n: only the newest n commits
  go, to <commit|branch>    move to an earlier commit or a branch
  drop, dp                  drop the commits after the one you moved to
  combine, cc [n]           combine commits next to each other into one
                            (no n: mark them in the history view, n: the last n commits)
  split <commit> -plan <file|->
                            turn a commit into several, one per plan line:
                            message: files, folders or file:10-20 (* = the rest);
                            commits after it are kept as they are
        -dry                show the commits it would make, change nothing
        -check "command"    run a test command on each piece first, refuse if one fails
  show [commit] [path...]   a commit's message and changes (default: the last one)
        -lines              list each change with the range a split plan uses
  merge <from> [to <into>]  merge a branch into another (default: into the current one;
                            mitt merge to main merges the current branch into main);
                            conflicts open the merge panel
        -force              settle every conflict with <from>'s version
  overwrite <branch> with <source>
                            make a branch an exact copy of another, history included
                            (lists what's lost, asks twice; with origin/main: match GitHub)
  blame <file> [-text]      every change to a file, who made it and what changed
                            (L in the view: who wrote each line; -text: plain text)
  diff [path...]            show what mitt commit would commit (--stat etc. passed to git);
                            file:10-20 shows what -only would commit
        -lines              list each change with the line range that picks it
  completion zsh            print the zsh Tab setup (fzf pickers)
  version                   print mitt's version
`

// version is set when building a release (-ldflags "-X main.version=v1.2.3").
var version = "dev"

func main() {
	cmd, args := "", []string{}
	if len(os.Args) > 1 {
		cmd, args = os.Args[1], os.Args[2:]
	}
	switch cmd {
	case "help", "-h", "--help", "completion", "version", "--version":
	default:
		if err := requireGit(); err != nil {
			fmt.Fprintln(os.Stderr, "mitt:", err)
			os.Exit(1)
		}
		migrateFromSg()
	}

	var err error
	switch cmd {
	case "":
		if !gitOK(".", "rev-parse", "--git-dir") {
			err = cmdOutsideRepo()
		} else {
			err = cmdStatus()
		}
	case "clone":
		err = cmdClone(args)
	case "init":
		err = cmdInit(args)
	case "leave", "uninstall", "end": // end: the old name
		err = cmdLeave(args)
	case "commit", "c":
		err = cmdCommit(args)
	case "track", "t":
		err = cmdTrack(args)
	case "untrack", "ut":
		err = cmdUntrack(args)
	case "newbranch", "nb":
		err = cmdNewBranch(args)
	case "switchbranch", "sb":
		err = cmdSwitchBranch(args)
	case "deletebranch", "db":
		err = cmdDeleteBranch(args)
	case "connect":
		err = cmdConnect(args)
	case "push":
		err = cmdPush(args)
	case "update":
		err = cmdUpdate(args)
	case "tree", "go", "to", "head": // head: the old name
		err = cmdHead(args)
	case "repos":
		err = cmdRepos(args)
	case "uncommit", "uc":
		err = cmdUncommit(args)
	case "split":
		err = cmdSplit(args)
	case "show":
		err = cmdShow(args)
	case "drop", "dp":
		err = cmdDeletePostHead(args)
	case "combine", "cc":
		err = cmdCompressCommits(args)
	case "merge":
		err = cmdMerge(args)
	case "overwrite":
		err = cmdOverwrite(args)
	case "blame":
		err = cmdBlame(args)
	case "diff":
		err = cmdDiff(args)
	case "completion":
		err = cmdCompletion(args)
	case "__pick":
		err = cmdPick(args)
	case "log":
		err = cmdLog(args)
	case "help", "-h", "--help":
		fmt.Print(usage)
	case "version", "--version":
		fmt.Println("mitt " + version)
	default:
		err = cmdBranchOrUnknown(cmd, args)
	}

	switch cmd {
	case "help", "-h", "--help", "completion", "version", "--version", "__pick", "repos":
	default:
		rememberRepo(".") // after the command, as mitt init makes the repo
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "mitt:", err)
		os.Exit(1)
	}
}
