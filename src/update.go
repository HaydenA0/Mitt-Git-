package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// cmdUpdate implements `mitt update [branch... | all]`: fetch, then bring each
// branch up to date with its remote copy (default: the current branch).
// Branches that only fell behind move forward; branches where both sides have
// new commits get merged. Conflicts are left marked in the files for the user
// to fix and finish with mitt commit.
func cmdUpdate(args []string) error {
	if err := requireRepo(); err != nil {
		return err
	}
	if out, err := gitOutput(".", "remote"); err != nil {
		return err
	} else if out == "" {
		return errors.New("not connected to a remote yet (mitt connect <repo link>)")
	}
	if mergeInProgress() {
		return errors.New("an update is already in progress: fix the conflicts, then mitt commit (mitt shows which files)")
	}
	cur, err := gitOutput(".", "branch", "--show-current")
	if err != nil {
		return err
	}

	all := false
	var branches []string
	for _, a := range args {
		switch {
		case a == "all" || a == "*":
			all = true
		case !branchExists(a):
			return fmt.Errorf("no branch named %s", a)
		default:
			branches = append(branches, a)
		}
	}
	if len(args) == 0 {
		if cur == "" {
			return errors.New("you're on an old commit, not a branch: name the branch to update (mitt update <branch>)")
		}
		branches = []string{cur}
	}

	fmt.Printf("%sfetching…%s\n", dim, reset)
	if err := git(".", "fetch", "--all", "--prune", "--quiet"); err != nil {
		return err
	}
	if all {
		out, err := gitOutput(".", "for-each-ref", "--format=%(if)%(upstream)%(then)%(refname:short)%(end)", "refs/heads")
		if err != nil {
			return err
		}
		branches = strings.Fields(out)
	}

	// The current branch goes last: if it ends in conflicts, the others are done.
	conflicted := false
	for _, b := range branches {
		if b != cur {
			if err := updateBranch(b); err != nil {
				return err
			}
		}
	}
	for _, b := range branches {
		if b == cur {
			ok, err := updateCurrent(b)
			if err != nil {
				return err
			}
			conflicted = !ok
		}
	}
	if conflicted {
		return errors.New("update not finished")
	}
	return nil
}

// updateBranch updates a branch that isn't checked out, without touching the
// working tree: a fast-forward, or a merge if it has no conflicts.
func updateBranch(b string) error {
	upstream, ahead, behind, ok := compareUpstream(b)
	if !ok || behind == 0 || rewrittenUpdate(b, upstream) {
		return nil
	}
	old, err := gitOutput(".", "rev-parse", "refs/heads/"+b)
	if err != nil {
		return err
	}
	if ahead == 0 {
		if err := git(".", "update-ref", "refs/heads/"+b, upstream, old); err != nil {
			return err
		}
		fmt.Printf("%s: pulled %s\n", b, plural(behind, "new commit"))
		return nil
	}

	// Both sides have new commits: merge them (the merge panel opens if they
	// conflict).
	_, err = mergeInto(upstream, b, false, "mitt update "+b)
	return err
}

// updateCurrent updates the checked-out branch. It reports false if a merge
// with conflicts was left unfinished in the merge panel.
func updateCurrent(b string) (bool, error) {
	upstream, ahead, behind, ok := compareUpstream(b)
	if !ok || behind == 0 || rewrittenUpdate(b, upstream) {
		return true, nil
	}
	dirty, err := gitOutput(".", "status", "--porcelain")
	if err != nil {
		return false, err
	}

	if ahead == 0 {
		// Fast-forward, keeping uncommitted changes on top. They're set aside
		// as this branch's unfinished work, so if putting them back is put
		// off, mitt sb <branch> tries again.
		if dirty != "" {
			if err := git(".", "stash", "push", "--quiet", "--include-untracked", "-m", autosavePrefix+b); err != nil {
				return false, err
			}
		}
		if err := git(".", "merge", "--ff-only", "--quiet", upstream); err != nil {
			if dirty != "" {
				git(".", "stash", "pop", "--quiet") // same commit as before: can't clash
			}
			return false, err
		}
		fmt.Printf("%s: pulled %s\n", b, plural(behind, "new commit"))
		if dirty != "" {
			done, err := restoreWork("stash@{0}", b)
			if err != nil {
				return false, err
			}
			if !done {
				fmt.Printf("%sYour uncommitted changes clash with the new commits, so they're set aside, untouched. Run mitt sb %s when you're ready to decide.%s\n", yellow, b, reset)
			}
		}
		return true, nil
	}

	if dirty != "" {
		fmt.Printf("%s%s: %s on %s to merge, but you have uncommitted changes: commit them (mitt c), then mitt update%s\n",
			yellow, b, plural(behind, "new commit"), upstream, reset)
		return true, nil
	}
	return mergeInto(upstream, b, false, "mitt update")
}

// compareUpstream reports how far branch b and its upstream have diverged.
// ok is false (after printing why) when there's nothing to compare against.
func compareUpstream(b string) (upstream string, ahead, behind int, ok bool) {
	upstream, _ = gitOutput(".", "for-each-ref", "--format=%(upstream:short)", "refs/heads/"+b)
	if upstream == "" {
		fmt.Printf("%s: not on the remote yet (mitt push %s)\n", b, b)
		return "", 0, 0, false
	}
	full, _ := gitOutput(".", "for-each-ref", "--format=%(upstream)", "refs/heads/"+b)
	if !gitOK(".", "rev-parse", "--verify", "--quiet", full) {
		fmt.Printf("%s%s: %s was deleted on the remote%s\n", yellow, b, upstream, reset)
		return "", 0, 0, false
	}
	counts, err := gitOutput(".", "rev-list", "--left-right", "--count", b+"..."+upstream)
	if err != nil {
		return "", 0, 0, false
	}
	left, right, _ := strings.Cut(counts, "\t")
	ahead, _ = strconv.Atoi(left)
	behind, _ = strconv.Atoi(right)
	if behind == 0 {
		msg := b + ": up to date"
		if ahead > 0 {
			msg += fmt.Sprintf(" %s(%s to push: mitt push %s)%s", dim, plural(ahead, "commit"), b, reset)
		}
		fmt.Println(msg)
	}
	return upstream, ahead, behind, true
}

// mergeInProgress reports whether a merge is waiting to be finished.
func mergeInProgress() bool {
	return gitOK(".", "rev-parse", "--verify", "--quiet", "MERGE_HEAD")
}
