package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
)

// cmdPush implements `mitt push [branch...] [-force]`, defaulting to the
// current branch. The first push sets each branch's upstream, and a repo
// with no remote asks for a link to connect to first (see mitt connect). With
// -force, history rewritten here replaces the remote's (see rewrite.go).
func cmdPush(args []string) error {
	if err := requireRepo(); err != nil {
		return err
	}
	force := false
	var branches []string
	for _, a := range args {
		if a == "-force" || a == "--force" {
			force = true
		} else {
			branches = append(branches, a)
		}
	}
	if len(branches) == 0 {
		cur, err := gitOutput(".", "branch", "--show-current")
		if err != nil {
			return err
		}
		if cur == "" {
			return errors.New("you're on an old commit, not a branch: name the branch to push (mitt push <branch>)")
		}
		branches = []string{cur}
	}
	for _, b := range branches {
		if !branchExists(b) {
			return fmt.Errorf("no branch named %s", b)
		}
	}

	var fallback string
	for _, b := range branches {
		remote, _ := gitOutput(".", "config", "branch."+b+".remote")
		if remote == "" {
			if fallback == "" {
				r, err := defaultRemote()
				if err != nil {
					return err
				}
				fallback = r
			}
			remote = fallback
		}
		push := pushBranch
		if force {
			push = pushForce
		}
		if err := push(remote, b); err != nil {
			return err
		}
	}
	return nil
}

// defaultRemote picks origin or the only remote, or, when the repo isn't
// connected yet, asks for a link and connects to it.
func defaultRemote() (string, error) {
	out, err := gitOutput(".", "remote")
	if err != nil {
		return "", err
	}
	remotes := strings.Fields(out)
	switch {
	case slices.Contains(remotes, "origin"):
		return "origin", nil
	case len(remotes) == 1:
		return remotes[0], nil
	case len(remotes) > 1:
		return "", fmt.Errorf("several remotes (%s) and none is called origin: use git push for this one", strings.Join(remotes, ", "))
	}

	fmt.Println("This repo isn't connected to GitHub (or any other remote) yet.")
	fmt.Println(dim + "Paste the repo link to connect it now, or press Enter to cancel (mitt connect <link> does the same)." + reset)
	fmt.Print("Repo link, e.g. git@github.com:you/project.git: ")
	url, _ := readLine()
	if strings.TrimSpace(url) == "" {
		return "", errors.New("cancelled, nothing pushed")
	}
	return connect(url)
}

// pushBranch pushes one branch and sets its upstream, replacing git's
// "rejected" hints with a pointer to mitt update.
func pushBranch(remote, branch string) error {
	upstream, _ := gitOutput(".", "for-each-ref", "--format=%(upstream:short)", "refs/heads/"+branch)
	ahead := -1 // unknown: no upstream yet, or it's gone from the remote
	if upstream != "" {
		if n, err := gitOutput(".", "rev-list", "--count", upstream+".."+branch); err == nil {
			ahead, _ = strconv.Atoi(n)
		}
	}
	if ahead == 0 {
		fmt.Printf("%s is already up to date on %s\n", branch, upstream)
		return nil
	}

	var stderr bytes.Buffer
	c := exec.Command("git", "push", "--quiet", "--set-upstream", remote, "refs/heads/"+branch+":refs/heads/"+branch)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, &stderr
	if err := c.Run(); err != nil {
		msg := stderr.String()
		if strings.Contains(msg, "[rejected]") || strings.Contains(msg, "non-fast-forward") {
			if _, rewritten := rewriteLease(branch); rewritten {
				return fmt.Errorf("you rewrote %s's history here, so %s still has the old commits: mitt push -force replaces them", branch, remote)
			}
			return fmt.Errorf("%s on %s has commits you don't have yet: run mitt update first, then push again (or mitt push -force if you rewrote its history on purpose)", branch, remote)
		}
		fmt.Fprint(os.Stderr, msg)
		return fmt.Errorf("pushing %s failed", branch)
	}
	// Keep the remote's own messages, e.g. GitHub's "Create a pull request" link.
	fmt.Fprint(os.Stderr, stderr.String())

	what := "new branch"
	if ahead > 0 {
		what = plural(ahead, "commit")
	}
	fmt.Printf("pushed %s → %s/%s %s(%s)%s\n", branch, remote, branch, dim, what, reset)
	return nil
}
