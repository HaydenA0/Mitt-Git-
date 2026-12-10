package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// cmdInit implements `mitt init`. In a new folder it creates a repo on main
// with an initial commit, tracking nothing. In an existing git repo it adopts
// it as is, tracking everything git already tracks.
func cmdInit(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: mitt init")
	}
	if gitOK(".", "rev-parse", "--git-dir") {
		return adoptRepo()
	}

	if err := git(".", "init", "--quiet", "-b", "main"); err != nil {
		return err
	}
	return freshStart()
}

// freshStart gives a repo with no commits mitt's starting point: main, an empty
// initial commit, and nothing tracked yet.
func freshStart() error {
	if err := git(".", "symbolic-ref", "HEAD", "refs/heads/main"); err != nil {
		return err
	}
	if err := git(".", "commit", "--quiet", "--allow-empty", "-m", "Initial commit"); err != nil {
		return err
	}
	if err := ensureMittDir("."); err != nil {
		return err
	}
	// New repos start out tracking nothing; see track.go.
	if err := saveTrack(trackState{}); err != nil {
		return err
	}
	return git(".", "log", "--oneline", "-1")
}

// adoptRepo sets mitt up in an existing git repo without changing its history.
func adoptRepo() error {
	prefix, err := gitOutput(".", "rev-parse", "--show-prefix")
	if err != nil {
		return err
	}
	if prefix != "" {
		top, err := gitOutput(".", "rev-parse", "--show-toplevel")
		if err != nil {
			return err
		}
		return fmt.Errorf("this folder is inside the git repo at %s: run mitt init there", top)
	}

	gitDir, err := gitOutput(".", "rev-parse", "--absolute-git-dir")
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(gitDir, ".mitt", trackFile)); err == nil {
		st, err := loadTrack()
		if err != nil {
			return err
		}
		fmt.Println("mitt is already set up here")
		fmt.Println(st.describe())
		return nil
	}

	// `git init` with nothing committed or staged yet: no history to keep.
	staged, err := gitOutput(".", "ls-files")
	if err != nil {
		return err
	}
	if !gitOK(".", "rev-parse", "--verify", "--quiet", "HEAD") && staged == "" {
		return freshStart()
	}

	// Track everything: tracking less would delete files from the repo on
	// the next commit.
	if err := saveTrack(trackState{".": true}); err != nil {
		return err
	}
	fmt.Println("Already a git repo, mitt is now set up here (nothing in your history changed).")
	fmt.Printf("Tracking everything git already tracks %s(narrow it with mitt untrack <path>)%s\n", dim, reset)
	return nil
}
