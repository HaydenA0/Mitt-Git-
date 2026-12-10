package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// cmdEnd implements `sg end`: remove everything sg added to the repo so plain
// git behaves as if sg had never been used. History, remotes, upstreams and
// stashes are left alone; stashes sg made are listed with how to restore them.
func cmdEnd(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: sg end")
	}
	if err := requireRepo(); err != nil {
		return err
	}
	gitDir, err := gitOutput(".", "rev-parse", "--absolute-git-dir")
	if err != nil {
		return err
	}

	exclude := filepath.Join(gitDir, "info", "exclude")
	_, sgDirErr := os.Stat(filepath.Join(gitDir, ".sg"))
	excludeData, _ := os.ReadFile(exclude)
	backups, _ := gitOutput(".", "for-each-ref", "--format=%(refname)", "refs/sg/")
	if sgDirErr != nil && !strings.Contains(string(excludeData), excludeBegin) && backups == "" {
		fmt.Println("sg isn't set up in this repo, nothing to remove")
		return nil
	}

	// The track list is the one thing ending sg loses, so ask if it's custom.
	if _, err := os.Stat(filepath.Join(gitDir, ".sg", trackFile)); err == nil {
		st, err := loadTrack()
		if err != nil {
			return err
		}
		if !(len(st) == 1 && st["."]) {
			fmt.Printf("This forgets your track list: %s\n", st.describe())
			if !confirm("End sg here?") {
				fmt.Println("cancelled")
				return nil
			}
		}
	}

	if err := writeExclude(exclude, nil); err != nil {
		return err
	}
	if err := os.RemoveAll(filepath.Join(gitDir, ".sg")); err != nil {
		return err
	}
	// sg dp backups: the commits stay reachable through git's reflog for a while.
	for _, ref := range strings.Fields(backups) {
		if err := git(".", "update-ref", "-d", ref); err != nil {
			return err
		}
	}

	fmt.Println("sg removed from this repo: git works exactly as before.")
	printSgStashes()
	fmt.Printf("%s(running sg here again starts using it again, tracking everything)%s\n", dim, reset)
	return nil
}

// printSgStashes lists the stashes sg created, which are kept as normal git
// stashes, and how to restore them with plain git.
func printSgStashes() {
	out, err := gitOutput(".", "stash", "list", "--format=%gd%x09%s")
	if err != nil || out == "" {
		return
	}
	var lines []string
	for _, line := range strings.Split(out, "\n") {
		ref, subject, _ := strings.Cut(line, "\t")
		_, msg, _ := strings.Cut(subject, ": ") // drop git's "On <branch>: "
		switch {
		case strings.HasPrefix(msg, autosavePrefix):
			b := strings.TrimPrefix(msg, autosavePrefix)
			lines = append(lines, fmt.Sprintf("  %s  unfinished work on %s  %s(git switch %s && git stash pop %s)%s", ref, b, dim, b, ref, reset))
		case strings.HasPrefix(msg, "sg-"):
			lines = append(lines, fmt.Sprintf("  %s  %s  %s(git stash pop %s)%s", ref, msg, dim, ref, reset))
		}
	}
	if len(lines) == 0 {
		return
	}
	fmt.Printf("%sKept %s that sg set aside (normal git stashes):%s\n", yellow, plural(len(lines), "stash"), reset)
	for _, l := range lines {
		fmt.Println(l)
	}
}
