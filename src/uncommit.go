package main

import (
	"errors"
	"fmt"
)

// cmdUncommit implements `mitt uncommit` (uc): take back the last commit,
// leaving its changes in your files, uncommitted, to commit again
// differently (e.g. in pieces with mitt c -only). Files are never touched.
// The old commit is kept under refs/mitt/backup/<branch>.
func cmdUncommit(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: mitt uncommit")
	}
	if err := requireRepo(); err != nil {
		return err
	}
	branch, err := gitOutput(".", "branch", "--show-current")
	if err != nil {
		return err
	}
	if branch == "" {
		return errors.New("you're on an old commit, not a branch: go back to a branch first (mitt sb <branch>)")
	}
	if mergeInProgress() {
		return errors.New("finish the update first: fix the conflicts, then mitt commit")
	}
	old, err := gitOutput(".", "rev-parse", "--verify", "--quiet", "HEAD")
	if err != nil {
		return errors.New("there's no commit yet, nothing to uncommit")
	}
	if !gitOK(".", "rev-parse", "--verify", "--quiet", "HEAD^1") {
		return errors.New("this is the first commit, there's nothing before it to go back to")
	}
	if gitOK(".", "rev-parse", "--verify", "--quiet", "HEAD^2") {
		return errors.New("the last commit is a merge, which can't be uncommitted (mitt dp drops it instead)")
	}
	dirty, _ := changedFiles()
	warnIfPushed(branch, old)

	// A mixed reset: the branch and git's index go back one commit, the files
	// stay as they are, so the commit's changes show up as uncommitted.
	if err := git(".", "reset", "--quiet", "HEAD^1"); err != nil {
		return err
	}
	if err := git(".", "update-ref", backupRefPrefix+branch, old); err != nil {
		return err
	}
	noteRewrite(branch)
	subject, _ := gitOutput(".", "log", "-1", "--format=%s", old)
	fmt.Printf("uncommitted %s %q: its changes are back in your files %s(undo: git reset %s)%s\n",
		old[:7], subject, dim, old[:7], reset)
	if len(dirty) > 0 {
		fmt.Printf("%sthey're mixed with the %s you had before%s\n", dim, plural(len(dirty), "uncommitted change"), reset)
	}
	return nil
}
