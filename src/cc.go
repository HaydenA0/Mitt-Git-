package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// cmdCompressCommits implements `mitt cc [n]`: combine commits that are next to
// each other on the current branch into one, with a new message. With no
// argument they're marked in the history view; `mitt cc 3` combines the last 3.
//
// Combining commits doesn't change the end result, so mitt rebuilds the history
// directly (git commit-tree) instead of rebasing: commits after the combined
// ones keep their exact content, and the working tree is never touched.
func cmdCompressCommits(args []string) error {
	if len(args) > 1 {
		return errors.New("usage: mitt cc [number of latest commits]")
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

	// The branch's commits, newest first (following its own line of history).
	out, err := gitOutput(".", "rev-list", "--first-parent", "HEAD")
	if err != nil {
		return err
	}
	history := strings.Split(out, "\n")

	var picked []string
	if len(args) == 1 {
		n, err := strconv.Atoi(args[0])
		if err != nil || n < 2 {
			return errors.New("usage: mitt cc [number of latest commits, at least 2]")
		}
		if n > len(history) {
			return fmt.Errorf("%s only has %s", branch, plural(len(history), "commit"))
		}
		picked = history[:n]
	} else {
		chosen, err := pickCommitsFromHistory(branch, history)
		if err != nil || len(chosen) == 0 {
			return err
		}
		picked = chosen
	}

	newest, oldest, err := contiguousRange(history, picked)
	if err != nil {
		return err
	}
	// history[newest..oldest] are combined; history[:newest] get replayed.
	rangeArgs := append([]string{"rev-list", "--no-walk", "--merges"}, history[newest:oldest+1]...)
	if merges, _ := gitOutput(".", rangeArgs...); merges != "" {
		return errors.New("these commits include a merge, which can't be combined")
	}
	if newest > 0 {
		if merges, _ := gitOutput(".", "rev-list", "--merges", history[newest]+"..HEAD"); merges != "" {
			return errors.New("there's a merge after these commits, so mitt can't rewrite the history after them")
		}
	}

	// Show what gets combined and ask for the message.
	count := oldest - newest + 1
	subjects := make([]string, 0, count)
	fmt.Printf("Combining %s on %s:\n", plural(count, "commit"), branch)
	for i := oldest; i >= newest; i-- {
		s, err := gitOutput(".", "log", "-1", "--format=%s", history[i])
		if err != nil {
			return err
		}
		subjects = append(subjects, s)
		fmt.Printf("  %s\n", s)
	}
	warnIfPushed(branch, history[oldest])
	fmt.Printf("Message for the combined commit, Ctrl-C to cancel [%s]: ", subjects[0])
	msg, _ := readLine()
	if msg = strings.TrimSpace(msg); msg == "" {
		msg = subjects[0]
	}
	msg += "\n\nCombined from:\n- " + strings.Join(subjects, "\n- ") + "\n"

	// Build the combined commit on top of the oldest commit's parent, with the
	// newest commit's content and the oldest commit's author.
	old := history[0]
	var parents []string
	if oldest+1 < len(history) {
		parents = []string{history[oldest+1]}
	}
	author, err := authorEnv(history[oldest])
	if err != nil {
		return err
	}
	tip, err := commitTree(history[newest]+"^{tree}", parents, msg, author)
	if err != nil {
		return err
	}
	combined := tip

	// Replay the commits after the combined ones, unchanged, on top of it.
	if tip, err = replayCommits(history[:newest], tip); err != nil {
		return err
	}

	if err := git(".", "update-ref", backupRefPrefix+branch, old); err != nil {
		return err
	}
	if err := git(".", "update-ref", "-m", "mitt cc", "refs/heads/"+branch, tip, old); err != nil {
		return err
	}
	noteRewrite(branch)
	short, _ := gitOutput(".", "rev-parse", "--short", combined)
	fmt.Printf("combined %s into %s %q %s(undo: git reset --keep %s)%s\n",
		plural(count, "commit"), short, strings.SplitN(msg, "\n", 2)[0], dim, old[:7], reset)
	return nil
}

// replayCommits rebuilds commits (newest first) on top of tip, oldest
// first, each with its exact content, message and author. It returns the
// new tip.
func replayCommits(commits []string, tip string) (string, error) {
	for i := len(commits) - 1; i >= 0; i-- {
		message, err := gitOutput(".", "log", "-1", "--format=%B", commits[i])
		if err != nil {
			return "", err
		}
		env, err := authorEnv(commits[i])
		if err != nil {
			return "", err
		}
		if tip, err = commitTree(commits[i]+"^{tree}", []string{tip}, message+"\n", env); err != nil {
			return "", err
		}
	}
	return tip, nil
}

// contiguousRange checks that the picked commits sit next to each other in
// history (newest first) and returns their first and last index.
func contiguousRange(history, picked []string) (newest, oldest int, err error) {
	if len(picked) < 2 {
		return 0, 0, errors.New("pick at least 2 commits to combine (Tab selects several)")
	}
	index := map[string]int{}
	for i, h := range history {
		index[h] = i
	}
	newest, oldest = len(history), -1
	for _, p := range picked {
		i, ok := index[p]
		if !ok {
			return 0, 0, errors.New("that commit isn't on this branch's own history")
		}
		newest, oldest = min(newest, i), max(oldest, i)
	}
	if oldest-newest+1 != len(picked) {
		return 0, 0, errors.New("pick commits that are next to each other, with nothing in between")
	}
	return newest, oldest, nil
}

// warnIfPushed warns when commits from oldest up to the branch tip are
// already on the branch's remote copy.
func warnIfPushed(branch, oldest string) {
	upstream, _ := gitOutput(".", "for-each-ref", "--format=%(upstream:short)", "refs/heads/"+branch)
	if upstream == "" || !gitOK(".", "rev-parse", "--verify", "--quiet", upstream) {
		return
	}
	if gitOK(".", "merge-base", "--is-ancestor", oldest, upstream) {
		fmt.Printf("%s! Some of these are already on %s. Afterwards, mitt push -force replaces them there; anyone who already pulled them keeps them.%s\n",
			red, upstream, reset)
	}
}

// authorEnv returns the environment that makes a new commit keep commit's
// original author and date.
func authorEnv(commit string) ([]string, error) {
	out, err := gitOutput(".", "log", "-1", "--format=%an%x00%ae%x00%ad", "--date=raw", commit)
	if err != nil {
		return nil, err
	}
	f := strings.SplitN(out, "\x00", 3)
	if len(f) != 3 {
		return nil, fmt.Errorf("can't read the author of %s", commit)
	}
	return []string{"GIT_AUTHOR_NAME=" + f[0], "GIT_AUTHOR_EMAIL=" + f[1], "GIT_AUTHOR_DATE=" + f[2]}, nil
}

// commitTree creates a commit object without touching the working tree or
// index, returning its hash.
func commitTree(tree string, parents []string, msg string, env []string) (string, error) {
	args := []string{"commit-tree", tree}
	for _, p := range parents {
		args = append(args, "-p", p)
	}
	args = append(args, "-F", "-")
	c := exec.Command("git", args...)
	c.Env = append(os.Environ(), env...)
	c.Stdin = strings.NewReader(msg)
	c.Stderr = os.Stderr
	out, err := c.Output()
	if err != nil {
		return "", errors.New("git commit-tree failed")
	}
	return strings.TrimSpace(string(out)), nil
}
