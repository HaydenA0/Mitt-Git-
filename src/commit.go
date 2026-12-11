package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// cmdCommit implements `mitt commit "msg" [-only path...]`: stage everything
// tracked, then commit. Words are joined, so quotes are optional:
// `mitt c fix login bug`. With -only, just the changes in those files and
// folders are committed (see commitOnly).
func cmdCommit(args []string) error {
	var words, only []string
	onlyAt := slices.IndexFunc(args, func(a string) bool { return a == "-only" || a == "--only" })
	if onlyAt >= 0 {
		words, only = args[:onlyAt], args[onlyAt+1:]
	} else {
		words = args
	}
	msg := strings.TrimSpace(strings.Join(words, " "))
	if msg == "" {
		return errors.New(`usage: mitt commit "message" [-only <file or folder>...]`)
	}
	if onlyAt >= 0 && len(only) == 0 {
		return errors.New(`name what to commit after -only: mitt commit "message" -only <file or folder>...`)
	}

	if err := checkConflictMarkers(); err != nil {
		return err
	}
	// On an old commit (mitt go), the commit needs a branch to live on.
	if cur, _ := gitOutput(".", "branch", "--show-current"); cur == "" &&
		gitOK(".", "rev-parse", "--verify", "--quiet", "HEAD") && !mergeInProgress() {
		if err := branchForOldCommit(); err != nil {
			return err
		}
	}
	if onlyAt >= 0 {
		return commitOnly(msg, only)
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

// commitOnly commits just the changes in paths (files or folders, relative to
// the current directory). Nothing is staged for later: the commit is built on
// a scratch index starting from the last commit, and every other change stays
// in your files, uncommitted, exactly as before. The same rules as a full
// commit apply inside paths: only tracked files count, and files matching
// .gitignore are removed from the repo.
func commitOnly(msg string, paths []string) error {
	if mergeInProgress() {
		return errors.New("a merge is in progress: it has to be committed whole (mitt commit without -only)")
	}
	if !gitOK(".", "rev-parse", "--verify", "--quiet", "HEAD") {
		return errors.New("the first commit can't use -only: commit without it")
	}
	for _, p := range paths {
		_, statErr := os.Stat(p)
		known, _ := gitOutput(".", "ls-files", "--", p)
		switch {
		case statErr != nil && known == "":
			return fmt.Errorf("no file or folder named %s", p)
		case known == "" && gitOK(".", "check-ignore", "--quiet", "--", p):
			return fmt.Errorf("%s isn't tracked: mitt track %s first", p, p)
		}
	}

	gitDir, err := gitOutput(".", "rev-parse", "--absolute-git-dir")
	if err != nil {
		return err
	}
	tmp := filepath.Join(gitDir, ".mitt", "only-index")
	if err := os.MkdirAll(filepath.Dir(tmp), 0o755); err != nil {
		return err
	}
	os.Remove(tmp)
	os.Setenv("GIT_INDEX_FILE", tmp)
	defer func() {
		os.Unsetenv("GIT_INDEX_FILE")
		os.Remove(tmp)
	}()
	if err := git(".", "read-tree", "HEAD"); err != nil {
		return err
	}
	if err := git(".", append([]string{"add", "-A", "--"}, paths...)...); err != nil {
		return err
	}
	removed, err := ignoredTracked(paths...)
	if err != nil {
		return err
	}
	if err := unstage(removed, false); err != nil {
		return err
	}
	out, err := gitRaw(".", "diff", "--cached", "--name-only", "--no-renames", "-z", "HEAD")
	if err != nil {
		return err
	}
	committed := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	if out == "" {
		fmt.Println("nothing to commit in " + strings.Join(paths, ", "))
		return nil
	}
	if err := git(".", "commit", "--quiet", "-m", msg); err != nil {
		return err
	}

	// Bring the real index up to the new commit for the committed files, so
	// plain git sees them as committed too.
	os.Unsetenv("GIT_INDEX_FILE")
	if err := unstage(committed, true); err != nil {
		return err
	}
	if err := git(".", "log", "--oneline", "-1", "--shortstat"); err != nil {
		return err
	}
	for _, p := range summarizePaths(removed) {
		fmt.Printf("%sremoved %s from the repo (in .gitignore, still on disk)%s\n", dim, p, reset)
	}
	if left, err := changedFiles(); err == nil && len(left) > 0 {
		fmt.Printf("%s%s still uncommitted (mitt to see them)%s\n", dim, plural(len(left), "other change"), reset)
	}
	return nil
}
