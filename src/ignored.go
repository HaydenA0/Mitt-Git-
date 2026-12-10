package main

import (
	"fmt"
	"sort"
	"strings"
)

// In mitt, a file that matches .gitignore is never in the repo. Plain git keeps
// tracking files that were committed before being ignored (the classic
// node_modules trap); mitt commit removes them from the repo instead, leaving
// them on disk. Status and diff show this before it happens.

// stageAll stages exactly what mitt commit commits: every change mitt tracks,
// minus tracked files that match .gitignore. It returns those removed files.
func stageAll() ([]string, error) {
	if err := git(".", "add", "-A"); err != nil {
		return nil, err
	}
	ignored, err := ignoredTracked()
	if err != nil {
		return nil, err
	}
	return ignored, unstage(ignored, false)
}

// ignoredTracked lists tracked files that match a .gitignore, as paths
// relative to the repo root. Pathspecs (relative to the current directory)
// narrow the search; with none, the whole repo is searched.
func ignoredTracked(pathspecs ...string) ([]string, error) {
	if len(pathspecs) == 0 {
		pathspecs = []string{":/"}
	}
	// Only the project's .gitignore files count, not mitt's track rules or a
	// personal global ignore file.
	args := append([]string{"ls-files", "-z", "--cached", "--ignored",
		"--exclude-per-directory=.gitignore", "--full-name", "--"}, pathspecs...)
	out, err := gitRaw(".", args...)
	if err != nil {
		return nil, err
	}
	var files []string
	seen := map[string]bool{}
	for _, f := range strings.Split(strings.TrimSuffix(out, "\x00"), "\x00") {
		if f != "" && !seen[f] { // conflicted files are listed once per stage
			seen[f] = true
			files = append(files, f)
		}
	}
	return files, nil
}

// unstage takes repo-root-relative paths out of the next commit: removed from
// the index, or with keepHead, reset to their committed version so they show
// no changes at all.
func unstage(paths []string, keepHead bool) error {
	if len(paths) == 0 {
		return nil
	}
	top, err := gitOutput(".", "rev-parse", "--show-toplevel")
	if err != nil {
		return err
	}
	args := []string{"rm", "--cached", "--quiet", "--ignore-unmatch"}
	if keepHead && gitOK(".", "rev-parse", "--verify", "--quiet", "HEAD") {
		args = []string{"reset", "--quiet", "HEAD"}
	}
	args = append(args, "--pathspec-from-file=-", "--pathspec-file-nul")
	return gitInput(top, strings.Join(paths, "\x00"), []string{"GIT_LITERAL_PATHSPECS=1"}, args...)
}

// summarizePaths groups repo-relative paths by top-level folder, e.g.
// ["node_modules/ (2341 files)", "secret.env"].
func summarizePaths(paths []string) []string {
	groups := map[string][]string{}
	for _, p := range paths {
		key := p
		if dir, _, nested := strings.Cut(p, "/"); nested {
			key = dir + "/"
		}
		groups[key] = append(groups[key], p)
	}
	var out []string
	for key, files := range groups {
		if len(files) == 1 {
			out = append(out, files[0])
		} else {
			out = append(out, fmt.Sprintf("%s (%s)", key, plural(len(files), "file")))
		}
	}
	sort.Strings(out)
	return out
}
