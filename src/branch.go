package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Unfinished work is set aside per branch as a regular git stash whose
// message is autosavePrefix + branch, so plain `git stash list` shows it too.
const autosavePrefix = "mitt-autosave: "

// cmdNewBranch implements `mitt nb <name>`: create a branch here and switch to
// it. Uncommitted changes come along, since they usually belong to it.
func cmdNewBranch(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: mitt nb <name>")
	}
	if err := requireRepo(); err != nil {
		return err
	}
	name := args[0]
	if !gitOK(".", "check-ref-format", "--branch", name) {
		return fmt.Errorf("%q isn't a valid branch name", name)
	}
	if branchExists(name) {
		return fmt.Errorf("branch %s already exists (switch to it with mitt sb %s)", name, name)
	}
	if err := git(".", "switch", "--quiet", "-c", name); err != nil {
		return err
	}
	fmt.Printf("On %s%s%s %s(new branch)%s\n", bold+cyan, name, reset, dim, reset)
	if slices.Contains(commandNames, name) {
		fmt.Printf("%s%s is also a mitt command, so mitt %s runs the command: switch to this branch with mitt sb %s%s\n",
			yellow, name, name, name, reset)
	}
	return nil
}

// cmdSwitchBranch implements `mitt sb <name> [-carry]`. By default each branch
// keeps its own unfinished work: it's set aside when you leave and restored
// when you come back. With -carry, uncommitted changes come along instead.
func cmdSwitchBranch(args []string) error {
	var name string
	carry := false
	for _, a := range args {
		switch {
		case a == "-carry" || a == "--carry":
			carry = true
		case name == "":
			name = a
		default:
			return errors.New("usage: mitt sb <branch> [-carry]")
		}
	}
	if name == "" {
		return errors.New("usage: mitt sb <branch> [-carry]")
	}
	if err := requireRepo(); err != nil {
		return err
	}
	if !gitOK(".", "rev-parse", "--verify", "--quiet", "HEAD") {
		return errors.New("no commits yet, make one with mitt commit first")
	}

	cur, err := gitOutput(".", "branch", "--show-current")
	if err != nil {
		return err
	}
	if name == cur {
		// Work set aside here whose restore was put off: try again.
		if ref, ok := restorableAutosave(name); ok {
			return restoreOnArrival(ref, name)
		}
		fmt.Printf("already on %s\n", name)
		return nil
	}
	if !branchExists(name) && remoteBranches()[name] != 1 {
		return fmt.Errorf("no branch named %s (create it with mitt nb %s)", name, name)
	}
	return switchTo(cur, name, false, carry)
}

// switchTo moves from branch cur ("" when on an old commit) to branch name,
// or with detach to commit name without a branch. Uncommitted changes are set
// aside for cur and restored when you come back, or brought along with carry.
func switchTo(cur, name string, detach, carry bool) error {
	if mergeInProgress() {
		return errors.New("finish the update first: fix the conflicts, then mitt commit")
	}
	changes, err := gitOutput(".", "status", "--porcelain", "-uall")
	if err != nil {
		return err
	}
	n := 0
	if changes != "" {
		n = strings.Count(changes, "\n") + 1
	}
	if n > 0 {
		for _, line := range strings.Split(changes, "\n") {
			if xy := line[:2]; strings.Contains(xy, "U") || xy == "AA" || xy == "DD" {
				return errors.New("finish resolving the conflict first (mitt shows which files)")
			}
		}
		if cur == "" && !carry {
			return errors.New("you have uncommitted changes on an old commit, not a branch: commit them (mitt c makes a branch for them) or bring them along with -carry")
		}
		if _, ok := findAutosave(name); carry && ok {
			return fmt.Errorf("%s has its own unfinished work set aside, so -carry would mix the two: commit first, or switch without -carry", name)
		}
	}

	stashed := n > 0
	if stashed {
		msg := autosavePrefix + cur
		if carry {
			msg = "mitt-carry"
		}
		if err := git(".", "stash", "push", "--quiet", "--include-untracked", "-m", msg); err != nil {
			return err
		}
	}
	switchArgs := []string{"switch", "--quiet", name}
	if detach {
		switchArgs = []string{"switch", "--quiet", "--detach", name}
	}
	if err := git(".", switchArgs...); err != nil {
		if stashed {
			git(".", "stash", "pop", "--quiet")
		}
		return err
	}
	if !detach {
		fmt.Printf("On %s%s%s\n", bold+cyan, name, reset)
	}

	switch {
	case stashed && carry:
		done, err := restoreWork("stash@{0}", name)
		if err != nil {
			return err
		}
		if !done {
			// Put off: keep the changes set aside for the branch they came from.
			if cur != "" {
				relabelStash(autosavePrefix + cur)
				fmt.Printf("%sYour changes weren't brought along: they're set aside on %s again (mitt sb %s to get them back).%s\n", yellow, cur, cur, reset)
			} else {
				fmt.Printf("%sYour changes weren't brought along: they're kept in git stash list as mitt-carry.%s\n", yellow, reset)
			}
			return nil
		}
		fmt.Printf("brought %s along\n", plural(n, "uncommitted change"))
	case stashed:
		fmt.Printf("%s! %s had %s, set aside until you come back (mitt sb %s).%s\n",
			yellow, cur, plural(n, "uncommitted change"), cur, reset)
		fmt.Printf("%s  If you forgot to commit, go back and mitt commit. To bring changes along instead, use -carry.%s\n", dim, reset)
	}
	if !detach && !(stashed && carry) {
		if ref, ok := restorableAutosave(name); ok {
			return restoreOnArrival(ref, name)
		}
	}
	return nil
}

// restoreOnArrival puts a branch's set-aside work back, saying what happened.
func restoreOnArrival(ref, branch string) error {
	done, err := restoreWork(ref, branch)
	if err != nil {
		return err
	}
	if done {
		fmt.Printf("restored your unfinished work on %s\n", branch)
	} else {
		fmt.Printf("%sYour unfinished work is still set aside, untouched. Run mitt sb %s again when you're ready to decide.%s\n", yellow, branch, reset)
	}
	return nil
}

// cmdDeleteBranch implements `mitt db <name>`, asking first if that would lose
// commits that exist nowhere else or unfinished work set aside for it.
func cmdDeleteBranch(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: mitt db <branch>")
	}
	if err := requireRepo(); err != nil {
		return err
	}
	name := args[0]
	if !branchExists(name) {
		return fmt.Errorf("no branch named %s", name)
	}
	cur, err := gitOutput(".", "branch", "--show-current")
	if err != nil {
		return err
	}
	if name == cur {
		return fmt.Errorf("you're on %s, switch to another branch first (mitt sb <branch>)", name)
	}

	// Commits only this branch has, i.e. not on any other branch or remote.
	lost, err := gitOutput(".", "log", "--oneline", name, "--not", "--exclude="+name, "--branches", "--remotes")
	if err != nil {
		return err
	}
	saved, hasSaved := findAutosave(name)
	if lost != "" || hasSaved {
		fmt.Printf("%sDeleting %s will lose:%s\n", yellow, name, reset)
		if lost != "" {
			commits := strings.Split(lost, "\n")
			fmt.Printf("  %s not on any other branch:\n", plural(len(commits), "commit"))
			for i, c := range commits {
				if i == 5 {
					fmt.Printf("    %s… and %d more%s\n", dim, len(commits)-5, reset)
					break
				}
				fmt.Println("    " + c)
			}
		}
		if hasSaved {
			fmt.Println("  its unfinished work that was set aside")
		}
		if !confirm("Delete anyway?") {
			fmt.Println("cancelled")
			return nil
		}
	}

	upstream, _ := gitOutput(".", "for-each-ref", "--format=%(upstream:short)", "refs/heads/"+name)
	if err := git(".", "branch", "--quiet", "-D", name); err != nil {
		return err
	}
	clearRewrite(name)
	if hasSaved {
		if err := git(".", "stash", "drop", "--quiet", saved); err != nil {
			return err
		}
	}
	fmt.Printf("deleted %s\n", name)
	if upstream != "" {
		fmt.Printf("%s(the copy on %s is kept)%s\n", dim, upstream, reset)
	}
	return nil
}

// orphanedPrefix marks set-aside work that can't be put back on its branch.
const orphanedPrefix = "mitt-orphaned: "

// restorableAutosave returns the set-aside work for branch if it can be put
// back. Work made on commits the branch no longer has (dropped by mitt dp, or
// replaced by mitt overwrite) would clash with unrelated code, so instead it's
// renamed: it stays in git stash list but isn't restored, and the user is told.
func restorableAutosave(branch string) (string, bool) {
	ref, ok := findAutosave(branch)
	if !ok {
		return "", false
	}
	if gitOK(".", "merge-base", "--is-ancestor", ref+"^1", "refs/heads/"+branch) {
		return ref, true
	}
	sha, err := gitOutput(".", "rev-parse", ref)
	if err == nil && git(".", "stash", "drop", "--quiet", ref) == nil {
		git(".", "stash", "store", "-m", orphanedPrefix+branch+" (made on commits the branch no longer has)", sha)
	}
	fmt.Printf("%s! %s's unfinished work was made on commits it no longer has, so it wasn't put back.%s\n", yellow, branch, reset)
	fmt.Printf("%s  It's kept in git stash list as \"%s%s\" if you still need it.%s\n", dim, orphanedPrefix, branch, reset)
	return "", false
}

// findAutosave returns the stash ref (e.g. "stash@{2}") holding the newest
// unfinished work set aside for branch.
func findAutosave(branch string) (string, bool) {
	ref, ok := autosaves()[branch]
	return ref, ok
}

// autosaves maps each branch with work set aside to its newest stash ref.
func autosaves() map[string]string {
	refs := map[string]string{}
	out, err := gitOutput(".", "stash", "list", "--format=%gd%x09%gs")
	if err != nil || out == "" {
		return refs
	}
	for _, line := range strings.Split(out, "\n") {
		ref, label, _ := strings.Cut(line, "\t")
		msg := stashMessage(label)
		branch, ok := strings.CutPrefix(msg, autosavePrefix)
		if !ok {
			branch, ok = strings.CutPrefix(msg, legacyAutosavePrefix)
		}
		if ok {
			if _, seen := refs[branch]; !seen {
				refs[branch] = ref
			}
		}
	}
	return refs
}

// stashMessage gets the message from a stash's label in git stash list,
// which is "On <branch>: <message>" for a stash push but just the message
// for an entry mitt stored under a new label.
func stashMessage(label string) string {
	if strings.HasPrefix(label, "mitt-") || strings.HasPrefix(label, "sg-") {
		return label
	}
	if _, msg, ok := strings.Cut(label, ": "); ok {
		return msg
	}
	return label
}

func branchExists(name string) bool {
	return gitOK(".", "rev-parse", "--verify", "--quiet", "refs/heads/"+name)
}

// remoteBranches counts how many remotes have each branch name, e.g.
// origin/feature and upstream/feature give {"feature": 2}.
func remoteBranches() map[string]int {
	counts := map[string]int{}
	out, err := gitOutput(".", "for-each-ref", "--format=%(refname)", "refs/remotes")
	if err != nil || out == "" {
		return counts
	}
	for _, ref := range strings.Split(out, "\n") {
		parts := strings.SplitN(strings.TrimPrefix(ref, "refs/remotes/"), "/", 2)
		if len(parts) == 2 && parts[1] != "HEAD" {
			counts[parts[1]]++
		}
	}
	return counts
}

// plural formats a count with a noun, e.g. "1 commit" or "3 commits".
func plural(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}
