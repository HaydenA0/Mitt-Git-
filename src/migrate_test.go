package main

import (
	"os"
	"strings"
	"testing"
)

// TestMigrateFromSg sets a repo up the way sg left it, then checks mitt
// moves everything over: state folder, tracking rules, backups, and set-aside
// work.
func TestMigrateFromSg(t *testing.T) {
	conflictRepo(t)
	gitDir := gitT(t, "rev-parse", "--absolute-git-dir")
	os.MkdirAll(gitDir+"/.sg", 0o755)
	write(t, gitDir+"/.sg/track", "+f.txt\n")
	write(t, gitDir+"/info/exclude", "# my own rule\n*.secret\n\n"+legacyExcludeBegin+"\n/*\n!/f.txt\n"+legacyExcludeEnd+"\n")
	gitT(t, "update-ref", "refs/sg/backup/main", "main~1")
	write(t, "f.txt", "unfinished\n")
	gitT(t, "stash", "push", "-q", "-m", "sg-autosave: main")

	migrateFromSg()

	if _, err := os.Stat(gitDir + "/.sg"); err == nil {
		t.Error(".git/.sg should have moved")
	}
	if st, err := loadTrack(); err != nil || !st["f.txt"] || st["."] {
		t.Errorf("the track list didn't survive: %v %v", st, err)
	}
	exclude, _ := os.ReadFile(gitDir + "/info/exclude")
	if s := string(exclude); strings.Contains(s, legacyExcludeBegin) || !strings.Contains(s, excludeBegin) ||
		!strings.Contains(s, "!/f.txt") || !strings.Contains(s, "*.secret") {
		t.Errorf("exclude file after migrating:\n%s", s)
	}
	if gitOK(".", "rev-parse", "--verify", "--quiet", "refs/sg/backup/main") ||
		!gitOK(".", "rev-parse", "--verify", "--quiet", "refs/mitt/backup/main") {
		t.Error("the backup should move from refs/sg/ to refs/mitt/")
	}
	if _, ok := findAutosave("main"); !ok {
		t.Error("work sg set aside should still be found")
	}
	migrateFromSg() // running again changes nothing
	if st, _ := loadTrack(); !st["f.txt"] {
		t.Error("a second run broke the track list")
	}
}
