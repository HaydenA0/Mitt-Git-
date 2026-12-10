package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// cmdCommit implements `mitt commit "msg"`: stage everything tracked, then commit.
// Words are joined, so quotes are optional: `mitt c fix login bug`.
func cmdCommit(args []string) error {
	msg := strings.TrimSpace(strings.Join(args, " "))
	if msg == "" {
		return errors.New(`usage: mitt commit "message"`)
	}

	if err := checkConflictMarkers(); err != nil {
		return err
	}
	// On an old commit (mitt head), the commit needs a branch to live on.
	if cur, _ := gitOutput(".", "branch", "--show-current"); cur == "" &&
		gitOK(".", "rev-parse", "--verify", "--quiet", "HEAD") && !mergeInProgress() {
		if err := branchForOldCommit(); err != nil {
			return err
		}
	}
	removed, err := stageAll()
	if err != nil {
		return err
	}
	staged, err := gitOutput(".", "diff", "--cached", "--name-only")
	if err != nil {
		return err
	}
	// Finishing an update always commits: the commit records the merge even
	// if the fixed files ended up matching your side exactly.
	if staged == "" && !mergeInProgress() {
		fmt.Println("nothing to commit")
		return nil
	}

	if err := git(".", "commit", "--quiet", "-m", msg); err != nil {
		return err
	}
	if err := git(".", "log", "--oneline", "-1", "--shortstat"); err != nil {
		return err
	}
	for _, p := range summarizePaths(removed) {
		fmt.Printf("%sremoved %s from the repo (in .gitignore, still on disk)%s\n", dim, p, reset)
	}
	return nil
}

// checkConflictMarkers refuses to commit conflicted files that still contain
// conflict markers, so a half-fixed merge can't be committed by accident.
func checkConflictMarkers() error {
	top, err := gitOutput(".", "rev-parse", "--show-toplevel")
	if err != nil {
		return err
	}
	files, err := gitOutput(top, "diff", "--name-only", "--diff-filter=U")
	if err != nil || files == "" {
		return err
	}
	var marked []string
	for _, f := range strings.Split(files, "\n") {
		data, err := os.ReadFile(filepath.Join(top, f))
		if err != nil {
			continue // deleted: nothing to check
		}
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, "<<<<<<< ") || strings.HasPrefix(line, ">>>>>>> ") || line == "=======" {
				marked = append(marked, f)
				break
			}
		}
	}
	if len(marked) > 0 {
		return fmt.Errorf("still has conflict markers: %s (fix the parts between <<<<<<< and >>>>>>>, then mitt commit)", strings.Join(marked, ", "))
	}
	return nil
}
