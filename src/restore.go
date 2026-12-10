package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Putting set-aside work back (returning to a branch, mitt sb -carry, or
// mitt update keeping uncommitted changes) is a merge: the branch as it is now,
// plus the changes that were set aside, relative to the commit they were
// made on. It's worked out in memory with the merge engine, so a clash never
// leaves files half-restored: the merge panel opens, and the files are only
// written once every clash is decided. Quitting leaves the work set aside
// and the files clean. The set-aside copy is removed only after the work is
// really back.

// restoreWork puts the stash entry ref back onto the current branch (named
// branch, for the panel) and reports whether it did. The working tree must
// be clean, as it is right after switching branches.
func restoreWork(ref, branch string) (bool, error) {
	if dirty, _ := gitOutput(".", "status", "--porcelain"); dirty != "" {
		return false, errors.New("your files have uncommitted changes, so the set-aside work can't be put back yet")
	}
	top, err := gitOutput(".", "rev-parse", "--show-toplevel")
	if err != nil {
		return false, err
	}
	if wd, err := os.Getwd(); err == nil {
		defer os.Chdir(wd)
	}
	if err := os.Chdir(top); err != nil {
		return false, err
	}

	stash, err := gitOutput(".", "rev-parse", ref)
	if err != nil {
		return false, err
	}
	base, err := gitOutput(".", "rev-parse", ref+"^1")
	if err != nil {
		return false, err
	}
	head, err := gitOutput(".", "rev-parse", "HEAD")
	if err != nil {
		return false, err
	}
	work, err := setAsideCommit(stash, base)
	if err != nil {
		return false, err
	}

	p, err := planMergeOn("your unfinished work", branch, work, head, base)
	if err != nil {
		return false, err
	}
	p.Restore = true
	p.Yours, p.Theirs = branch+" now", "your unfinished work"
	gitDir, _ := gitOutput(".", "rev-parse", "--absolute-git-dir")
	p.stateFile = filepath.Join(gitDir, ".mitt", "merge", "restore-"+strings.ReplaceAll(branch, "/", "%")+".json")

	if len(p.Files) > 0 {
		fmt.Printf("%sYour unfinished work clashes with %s's code now: deciding now.%s\n", yellow, branch, reset)
		result, err := mergePanel(p)
		if err != nil {
			return false, err
		}
		if !result.finished {
			return false, nil
		}
	}

	tree, _, err := p.resultTree()
	if err != nil {
		return false, err
	}
	// Bring the files to the result, then reset the index so the work shows
	// as uncommitted changes again, as it was before being set aside.
	if err := git(".", "read-tree", "-m", "-u", "HEAD", tree); err != nil {
		return false, err
	}
	if err := git(".", "reset", "--quiet"); err != nil {
		return false, err
	}
	dropStash(stash)
	os.Remove(p.stateFile)
	return true, nil
}

// setAsideCommit makes a commit holding everything a stash set aside: its
// changes to tracked files plus the new files stashed with
// --include-untracked (kept in the stash's third parent), on top of base.
func setAsideCommit(stash, base string) (string, error) {
	tree := stash + "^{tree}"
	if gitOK(".", "rev-parse", "--verify", "--quiet", stash+"^3") {
		gitDir, err := gitOutput(".", "rev-parse", "--absolute-git-dir")
		if err != nil {
			return "", err
		}
		index := filepath.Join(gitDir, ".mitt", "restore-index")
		os.MkdirAll(filepath.Dir(index), 0o755)
		os.Remove(index)
		defer os.Remove(index)
		env := []string{"GIT_INDEX_FILE=" + index}
		if _, err := gitEnv(env, "", "read-tree", stash+"^{tree}"); err != nil {
			return "", err
		}
		files, err := gitRaw(".", "ls-tree", "-r", "-z", stash+"^3")
		if err != nil {
			return "", err
		}
		for _, entry := range strings.Split(strings.TrimSuffix(files, "\x00"), "\x00") {
			info, path, ok := strings.Cut(entry, "\t")
			f := strings.Fields(info)
			if !ok || len(f) != 3 {
				continue
			}
			if _, err := gitEnv(env, "", "update-index", "--add", "--cacheinfo", f[0]+","+f[2]+","+path); err != nil {
				return "", err
			}
		}
		if tree, err = gitEnv(env, "", "write-tree"); err != nil {
			return "", err
		}
	}
	return commitTree(tree, []string{base}, "mitt: unfinished work\n", nil)
}

// dropStash removes the stash entry with this commit, wherever it now is in
// the list.
func dropStash(sha string) {
	out, _ := gitOutput(".", "stash", "list", "--format=%gd %H")
	for _, l := range strings.Split(out, "\n") {
		if ref, h, ok := strings.Cut(l, " "); ok && h == sha {
			git(".", "stash", "drop", "--quiet", ref)
			return
		}
	}
}

// relabelStash renames the newest stash entry, e.g. to keep work set aside
// for a branch after a restore was put off.
func relabelStash(message string) {
	sha, err := gitOutput(".", "rev-parse", "stash@{0}")
	if err != nil {
		return
	}
	if git(".", "stash", "drop", "--quiet", "stash@{0}") == nil {
		git(".", "stash", "store", "-m", message, sha)
	}
}
