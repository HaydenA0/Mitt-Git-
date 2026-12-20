package main

import (
	"errors"
	"path"
	"strings"
)

// cmdClone implements `mitt clone <repo.link> [dir]`.
func cmdClone(args []string) error {
	if len(args) < 1 || len(args) > 2 {
		return errors.New("usage: mitt clone <repo.link> [dir]")
	}
	url := args[0]
	dir := repoDirName(url)
	if len(args) == 2 {
		dir = args[1]
	}

	if err := git(".", "clone", url, dir); err != nil {
		return err
	}
	if err := ensureMittDir(dir); err != nil {
		return err
	}
	rememberRepo(dir)
	return nil
}

// repoDirName mirrors git's default directory name for a clone URL,
// e.g. "https://github.com/a/b.git" and "git@github.com:a/b" both give "b".
func repoDirName(url string) string {
	url = strings.TrimRight(url, "/")
	url = strings.TrimSuffix(url, ".git")
	if i := strings.LastIndex(url, ":"); i > strings.LastIndex(url, "/") {
		url = url[i+1:]
	}
	return path.Base(url)
}
