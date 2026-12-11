package main

import (
	"strings"
	"testing"
)

func TestOverwriteWithRemoteBranch(t *testing.T) {
	forceRepo(t)
	write(t, "E", "E")
	gitT(t, "add", "-A")
	gitT(t, "commit", "-qm", "E")
	write(t, "A", "edited")
	before := gitT(t, "rev-parse", "main")

	answer("y", "wrong")
	if err := cmdOverwrite([]string{"main", "with", "origin/main"}); err != nil {
		t.Fatal(err)
	}
	if got := gitT(t, "rev-parse", "main"); got != before {
		t.Fatal("a mistyped branch name should cancel")
	}

	answer("y", "main")
	if err := cmdOverwrite([]string{"main", "with", "origin/main"}); err != nil {
		t.Fatal(err)
	}
	if got := gitT(t, "log", "--format=%s"); got != "D\nC\nB\nA" {
		t.Errorf("main should match origin/main, log is:\n%s", got)
	}
	if got := gitT(t, "status", "--porcelain"); got != "" {
		t.Errorf("the checked-out files should match too, status:\n%s", got)
	}
	if got := gitT(t, "rev-parse", backupRefPrefix+"main"); got != before {
		t.Errorf("the backup should hold the old main %s, got %s", before, got)
	}
}

func TestOverwriteBranchNotCheckedOut(t *testing.T) {
	conflictRepo(t)
	feature := gitT(t, "rev-parse", "feature")
	answer("y", "feature")
	if err := cmdOverwrite([]string{"feature", "with", "main"}); err != nil {
		t.Fatal(err)
	}
	if gitT(t, "rev-parse", "feature") != gitT(t, "rev-parse", "main") {
		t.Error("feature should now be a copy of main")
	}
	if gitT(t, "branch", "--show-current") != "main" {
		t.Error("overwriting another branch shouldn't switch to it")
	}
	if gitT(t, "rev-parse", backupRefPrefix+"feature") != feature {
		t.Error("the old feature should be backed up")
	}
}

func TestOverwriteUsage(t *testing.T) {
	conflictRepo(t)
	for _, args := range [][]string{{"main"}, {"main", "feature"}, {"main", "with"}, {"main", "to", "feature"}, {"main", "with", "main"}, {"nope", "with", "main"}} {
		if err := cmdOverwrite(args); err == nil {
			t.Errorf("mitt overwrite %s should fail", strings.Join(args, " "))
		}
	}
	if err := cmdMerge([]string{"feature", "-forcecopy"}); err == nil || !strings.Contains(err.Error(), "mitt overwrite") {
		t.Errorf("merge -forcecopy should point to mitt overwrite, got %v", err)
	}
}
