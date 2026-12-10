package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// cmdDiff implements `mitt diff [path...]`: shows exactly what mitt commit would
// commit, new files included, without touching the real index. Arguments
// starting with "-" (e.g. --stat) are passed through to git diff.
func cmdDiff(args []string) error {
	if err := requireRepo(); err != nil {
		return err
	}
	var opts, paths []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			opts = append(opts, a)
		} else {
			paths = append(paths, a)
		}
	}

	cleanup, err := useCommitIndex()
	if err != nil {
		return err
	}
	defer cleanup()

	// Files mitt commit will drop because they match .gitignore are listed
	// rather than diffed, since their whole content would show as deleted.
	removed, err := ignoredTracked(paths...)
	if err != nil {
		return err
	}
	if len(removed) > 0 {
		fmt.Printf("%sRemoved from the repo by mitt commit%s %s(in .gitignore, files stay on disk):%s\n", red, reset, dim, reset)
		for _, p := range summarizePaths(removed) {
			fmt.Println("  " + p)
		}
	}

	diff := func(extra ...string) []string {
		a := append([]string{"diff", "--cached"}, extra...)
		return append(append(append(a, opts...), "--"), paths...)
	}
	if gitOK(".", diff("--quiet")...) {
		if len(removed) == 0 {
			fmt.Println("no changes")
		} else {
			fmt.Println("no other changes")
		}
		return nil
	}
	return git(".", diff()...)
}

// changedFiles lists the files mitt commit would commit, relative to the
// current directory.
func changedFiles() ([]string, error) {
	cleanup, err := useCommitIndex()
	if err != nil {
		return nil, err
	}
	defer cleanup()

	out, err := gitRaw(".", "diff", "--cached", "--name-only", "--no-renames", "-z")
	if err != nil {
		return nil, err
	}
	cwd, err := repoCwd()
	if err != nil {
		return nil, err
	}
	var files []string
	for _, f := range strings.Split(strings.TrimSuffix(out, "\x00"), "\x00") {
		if f == "" {
			continue
		}
		if rel, err := filepath.Rel(cwd, f); err == nil {
			files = append(files, rel)
		}
	}
	return files, nil
}

// useCommitIndex points git (via GIT_INDEX_FILE) at a scratch copy of the
// index with every tracked change staged, i.e. what mitt commit would commit.
// Files matching .gitignore are left at their committed version so they show
// no changes; callers list them separately. The cleanup restores the real index.
func useCommitIndex() (func(), error) {
	gitDir, err := gitOutput(".", "rev-parse", "--absolute-git-dir")
	if err != nil {
		return nil, err
	}
	tmp := filepath.Join(gitDir, ".mitt", "commit-index")
	if err := os.MkdirAll(filepath.Dir(tmp), 0o755); err != nil {
		return nil, err
	}
	os.Remove(tmp)

	data, err := os.ReadFile(filepath.Join(gitDir, "index"))
	switch {
	case err == nil:
		if err := os.WriteFile(tmp, data, 0o644); err != nil {
			return nil, err
		}
	case !errors.Is(err, os.ErrNotExist):
		return nil, err
	}

	os.Setenv("GIT_INDEX_FILE", tmp)
	cleanup := func() {
		os.Unsetenv("GIT_INDEX_FILE")
		os.Remove(tmp)
	}
	if err := git(".", "add", "-A"); err != nil {
		cleanup()
		return nil, err
	}
	ignored, err := ignoredTracked()
	if err == nil {
		err = unstage(ignored, true)
	}
	if err != nil {
		cleanup()
		return nil, err
	}
	return cleanup, nil
}
