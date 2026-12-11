package main

import (
	"os"
	"path/filepath"
	"strings"
)

// Mitt used to be called sg. The first time mitt runs in a repo that sg
// used, it moves sg's state to mitt's names: .git/.sg becomes .git/.mitt,
// the tracking rules in .git/info/exclude get mitt's markers, and backups
// move from refs/sg/ to refs/mitt/. Work sg set aside (stashes labelled
// "sg-autosave: <branch>") is still recognised where it is.
const (
	legacyExcludeBegin   = "# >>> sg track (generated, change with sg track/untrack) >>>"
	legacyExcludeEnd     = "# <<< sg track <<<"
	legacyAutosavePrefix = "sg-autosave: "
)

func migrateFromSg() {
	// Checked quietly first: outside a repo (mitt init, mitt clone) git would
	// print "fatal: not a git repository".
	if !gitOK(".", "rev-parse", "--git-dir") {
		return
	}
	gitDir, err := gitOutput(".", "rev-parse", "--absolute-git-dir")
	if err != nil {
		return
	}
	old, state := filepath.Join(gitDir, ".sg"), filepath.Join(gitDir, ".mitt")
	if _, err := os.Stat(old); err == nil {
		if _, err := os.Stat(state); os.IsNotExist(err) {
			os.Rename(old, state)
		}
	}
	if data, err := os.ReadFile(filepath.Join(gitDir, "info", "exclude")); err == nil &&
		strings.Contains(string(data), legacyExcludeBegin) {
		if st, err := loadTrack(); err == nil {
			saveTrack(st) // rewrites the block with mitt's markers
		}
	}
	if refs, _ := gitOutput(".", "for-each-ref", "--format=%(refname) %(objectname)", "refs/sg/"); refs != "" {
		for _, line := range strings.Split(refs, "\n") {
			ref, sha, _ := strings.Cut(line, " ")
			if git(".", "update-ref", "refs/mitt/"+strings.TrimPrefix(ref, "refs/sg/"), sha) == nil {
				git(".", "update-ref", "-d", ref)
			}
		}
	}
}
