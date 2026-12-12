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
	cleanup, removed, err := onlyIndex(paths)
	if err != nil {
		return err
	}
	defer cleanup()
	out, err := gitRaw(".", "diff", "--cached", "--name-only", "--no-renames", "-z", "HEAD")
	if err != nil {
		return err
	}
	committed := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	if out == "" { // only possible for whole paths: line ranges must pick a change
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
	// Some lines of a file make a version of it that was never on disk.
	var partly []string
	for _, p := range paths {
		if spec, isLines, _ := parseLineSpec(p); isLines && !slices.Contains(partly, spec.path) &&
			!gitOK(".", "diff", "--quiet", "HEAD", "--", spec.path) {
			partly = append(partly, spec.path)
		}
	}
	if len(partly) > 0 {
		fmt.Printf("%sthis commit has only some lines of %s: that version was never on disk, so it was never built or tested%s\n",
			yellow, strings.Join(partly, ", "), reset)
	}
	return nil
}

// onlyIndex points git (via GIT_INDEX_FILE) at a scratch index holding the
// last commit plus only the changes in paths: whole files and folders, or
// lines (file:10-20,42, see lines.go). removed lists files in those paths
// that the commit removes from the repo for matching .gitignore.
func onlyIndex(paths []string) (cleanup func(), removed []string, err error) {
	if mergeInProgress() {
		return nil, nil, errors.New("a merge is in progress: it has to be committed whole (mitt commit without -only)")
	}
	if !gitOK(".", "rev-parse", "--verify", "--quiet", "HEAD") {
		return nil, nil, errors.New("the first commit can't use -only: commit without it")
	}
	var whole []string
	var specs []lineSpec
	for _, p := range paths {
		spec, isLines, err := parseLineSpec(p)
		if err != nil {
			return nil, nil, err
		}
		if isLines {
			specs = append(specs, spec)
			p = spec.path
		} else {
			whole = append(whole, p)
		}
		_, statErr := os.Stat(p)
		known, _ := gitOutput(".", "ls-files", "--", p)
		switch {
		case statErr != nil && known == "":
			return nil, nil, fmt.Errorf("no file or folder named %s", p)
		case known == "" && gitOK(".", "check-ignore", "--quiet", "--", p):
			return nil, nil, fmt.Errorf("%s isn't tracked: mitt track %s first", p, p)
		}
	}

	// Lines are worked out against what a full commit would commit.
	picks := map[string]fileChange{}
	if len(specs) > 0 {
		var specPaths []string
		for _, sp := range specs {
			specPaths = append(specPaths, sp.path)
		}
		changes, err := fileChanges(specPaths...)
		if err != nil {
			return nil, nil, err
		}
		for _, fc := range changes {
			picks[fc.path] = fc
		}
	}

	gitDir, err := gitOutput(".", "rev-parse", "--absolute-git-dir")
	if err != nil {
		return nil, nil, err
	}
	tmp := filepath.Join(gitDir, ".mitt", "only-index")
	if err := os.MkdirAll(filepath.Dir(tmp), 0o755); err != nil {
		return nil, nil, err
	}
	os.Remove(tmp)
	os.Setenv("GIT_INDEX_FILE", tmp)
	cleanup = func() {
		os.Unsetenv("GIT_INDEX_FILE")
		os.Remove(tmp)
	}
	fail := func(err error) (func(), []string, error) {
		cleanup()
		return nil, nil, err
	}
	if err := git(".", "read-tree", "HEAD"); err != nil {
		return fail(err)
	}
	if len(whole) > 0 {
		if err := git(".", append([]string{"add", "-A", "--"}, whole...)...); err != nil {
			return fail(err)
		}
		if removed, err = ignoredTracked(whole...); err != nil {
			return fail(err)
		}
		if err := unstage(removed, false); err != nil {
			return fail(err)
		}
	}
	for _, sp := range specs {
		root, err := rootPath(sp.path)
		if err != nil {
			return fail(err)
		}
		fc, ok := picks[root]
		if !ok {
			return fail(fmt.Errorf("%s has no changes", sp.path))
		}
		if err := stageLines(fc, sp.ranges); err != nil {
			return fail(err)
		}
	}
	return cleanup, removed, nil
}
