package main

import (
	"errors"
	"fmt"
	"strings"
)

// cmdOverwrite implements `mitt overwrite <branch> with <source>`: replace a
// branch with an exact copy of another branch or commit, history included.
// `mitt overwrite main with origin/main` makes main match GitHub again.
func cmdOverwrite(args []string) error {
	usage := errors.New("usage: mitt overwrite <branch> with <source branch or commit>")
	if len(args) == 2 && args[1] == "with" {
		return fmt.Errorf("name what replaces it after with: mitt overwrite %s with <branch>", args[0])
	}
	if len(args) == 2 {
		return fmt.Errorf("say what replaces it with with: mitt overwrite %s with %s", args[0], args[1])
	}
	if len(args) != 3 || args[1] != "with" {
		return usage
	}
	into, from := args[0], args[2]
	if err := requireRepo(); err != nil {
		return err
	}
	if mergeInProgress() {
		return errors.New("a merge is in progress: finish it (mitt commit) or cancel it (git merge --abort) first")
	}
	if !branchExists(into) {
		return fmt.Errorf("no branch named %s", into)
	}
	if !gitOK(".", "rev-parse", "--verify", "--quiet", from+"^{commit}") {
		return fmt.Errorf("no branch or commit named %s", from)
	}
	if from == into {
		return errors.New("a branch can't be overwritten with itself")
	}
	cur, err := gitOutput(".", "branch", "--show-current")
	if err != nil {
		return err
	}
	return overwrite(from, into, cur)
}

// overwrite makes into an exact copy of from. It lists what into loses, asks
// twice (the second time by typing the branch name), and keeps a backup.
func overwrite(from, into, cur string) error {
	fromRev, err := gitOutput(".", "rev-parse", from+"^{commit}")
	if err != nil {
		return err
	}
	intoRev, err := gitOutput(".", "rev-parse", "refs/heads/"+into)
	if err != nil {
		return err
	}
	if fromRev == intoRev {
		fmt.Printf("%s is already a copy of %s\n", into, from)
		return nil
	}

	fmt.Printf("%sThis makes %s an exact copy of %s.%s\n", yellow, into, from, reset)
	lostAny := false
	lost, _ := gitOutput(".", "log", "--oneline", intoRev, "--not", fromRev, "--exclude="+into, "--branches", "--remotes")
	if lost != "" {
		lostAny = true
		commits := strings.Split(lost, "\n")
		fmt.Printf("Lost from %s, %s not on any other branch:\n", into, plural(len(commits), "commit"))
		for i, c := range commits {
			if i == 10 {
				fmt.Printf("  %s… and %d more%s\n", dim, len(commits)-10, reset)
				break
			}
			fmt.Println("  " + c)
		}
	}
	if into == cur {
		if dirty, _ := gitOutput(".", "status", "--porcelain", "--untracked-files=no"); dirty != "" {
			lostAny = true
			fmt.Printf("Lost: uncommitted changes to %s\n", plural(strings.Count(dirty, "\n")+1, "file"))
		}
	}
	if !lostAny {
		fmt.Printf("%s has nothing of its own that would be lost.\n", into)
	}
	warnIfPushed(into, intoRev)

	if !confirm("Continue?") {
		fmt.Println("cancelled")
		return nil
	}
	fmt.Printf("Type the branch name to confirm (%s): ", into)
	if answer, _ := readLine(); strings.TrimSpace(answer) != into {
		fmt.Println("cancelled, the name didn't match")
		return nil
	}

	if err := git(".", "update-ref", backupRefPrefix+into, intoRev); err != nil {
		return err
	}
	undo := "git branch -f " + into + " " + intoRev[:7]
	if into == cur {
		if err := git(".", "reset", "--hard", "--quiet", fromRev); err != nil {
			return err
		}
		undo = "git reset --hard " + intoRev[:7]
	} else if err := git(".", "update-ref", "refs/heads/"+into, fromRev, intoRev); err != nil {
		return err
	}
	noteRewrite(into)
	fmt.Printf("%s is now a copy of %s %s(undo: %s)%s\n", into, from, dim, undo, reset)
	return nil
}
