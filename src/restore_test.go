package main

import (
	"os"
	"strings"
	"testing"
)

// restoreRepo puts us on login with work set aside on it (a change to
// login.c and a new file), while login itself moved on: login.c's same
// line changed, plus an unrelated file. It returns to main afterwards.
func restoreRepo(t *testing.T, clash bool) {
	t.Helper()
	conflictRepo(t) // any repo; we build our own branch, login, on it
	gitT(t, "switch", "-qc", "login")
	write(t, "login.c", "start\n  if (old_check(user)) {\nend\n")
	gitT(t, "add", "-A")
	gitT(t, "commit", "-qm", "login")

	write(t, "login.c", "start\n  if (password_ok(user)) {\nend\n")
	write(t, "notes.txt", "my new file\n")
	gitT(t, "stash", "push", "-q", "--include-untracked", "-m", autosavePrefix+"login")

	if clash {
		write(t, "login.c", "start\n  if (check_password(user, pass)) {\nend\n")
	}
	write(t, "other.c", "teammate\n")
	gitT(t, "add", "-A")
	gitT(t, "commit", "-qm", "teammate's change")
}

func decideAll(c choice) func(*mergePlan) (mergeResult, error) {
	return func(p *mergePlan) (mergeResult, error) {
		for _, f := range p.Files {
			for _, b := range f.blocks() {
				b.Choice = c
			}
		}
		return mergeResult{finished: true}, nil
	}
}

func usePanel(t *testing.T, panel func(*mergePlan) (mergeResult, error)) {
	old := mergePanel
	mergePanel = panel
	t.Cleanup(func() { mergePanel = old })
}

func TestRestoreWithoutClash(t *testing.T) {
	restoreRepo(t, false)
	usePanel(t, func(*mergePlan) (mergeResult, error) {
		t.Fatal("no clash, so the panel shouldn't open")
		return mergeResult{}, nil
	})
	ref, _ := findAutosave("login")
	done, err := restoreWork(ref, "login")
	if err != nil || !done {
		t.Fatalf("done=%v err=%v", done, err)
	}
	if data, _ := os.ReadFile("login.c"); !strings.Contains(string(data), "password_ok") {
		t.Errorf("login.c didn't get the work back: %q", data)
	}
	if data, _ := os.ReadFile("other.c"); string(data) != "teammate\n" {
		t.Error("the teammate's change was lost")
	}
	// gitT trims output, so the first line's leading space is gone.
	if st := gitT(t, "status", "--porcelain"); !strings.Contains(st, "M login.c") || !strings.Contains(st, "?? notes.txt") ||
		strings.Contains(st, "A ") {
		t.Errorf("the work should be uncommitted changes again (nothing staged), status:\n%s", st)
	}
	if _, ok := findAutosave("login"); ok {
		t.Error("the set-aside copy should be removed once the work is back")
	}
}

func TestRestoreClashDecidedInPanel(t *testing.T) {
	restoreRepo(t, true)
	usePanel(t, decideAll(takeTheirs)) // "theirs" is the set-aside work
	ref, _ := findAutosave("login")
	done, err := restoreWork(ref, "login")
	if err != nil || !done {
		t.Fatalf("done=%v err=%v", done, err)
	}
	data, _ := os.ReadFile("login.c")
	if !strings.Contains(string(data), "password_ok") || strings.Contains(string(data), "<<<<<<<") {
		t.Errorf("login.c = %q, want the work's line and no markers", data)
	}
	if out := gitT(t, "diff", "--name-only", "--diff-filter=U"); out != "" {
		t.Errorf("nothing should be left unmerged: %s", out)
	}
	if _, ok := findAutosave("login"); ok {
		t.Error("the set-aside copy should be removed once the work is back")
	}
}

func TestRestorePutOffLeavesEverythingAlone(t *testing.T) {
	restoreRepo(t, true)
	usePanel(t, func(*mergePlan) (mergeResult, error) { return mergeResult{}, nil }) // q
	ref, _ := findAutosave("login")
	done, err := restoreWork(ref, "login")
	if err != nil || done {
		t.Fatalf("quitting the panel: done=%v err=%v", done, err)
	}
	if st := gitT(t, "status", "--porcelain"); st != "" {
		t.Errorf("files should be untouched after quitting, status:\n%s", st)
	}
	if _, ok := findAutosave("login"); !ok {
		t.Error("the work should still be set aside after quitting")
	}
	// Trying again later works, and the work isn't applied twice.
	usePanel(t, decideAll(takeTheirs))
	ref, _ = findAutosave("login")
	if done, err := restoreWork(ref, "login"); err != nil || !done {
		t.Fatalf("second try: done=%v err=%v", done, err)
	}
	if n := strings.Count(gitT(t, "stash", "list"), "\n"); gitT(t, "stash", "list") != "" {
		t.Errorf("stash list should be empty after restoring, has %d+ entries", n+1)
	}
}

// TestRelabelledWorkIsFound: work relabelled with git stash store (as when
// mitt sb -carry is put off) must still be found as that branch's work.
func TestRelabelledWorkIsFound(t *testing.T) {
	conflictRepo(t)
	write(t, "f.txt", "changed\n")
	gitT(t, "stash", "push", "-q", "-m", "mitt-carry")
	relabelStash(autosavePrefix + "main")
	if _, ok := findAutosave("main"); !ok {
		t.Errorf("relabelled work wasn't found; stash list:\n%s", gitT(t, "stash", "list"))
	}
	for label, want := range map[string]string{
		"On main: mitt-autosave: main": "mitt-autosave: main",
		"mitt-autosave: main":          "mitt-autosave: main",
		"On feat/x: mitt-carry":        "mitt-carry",
	} {
		if got := stashMessage(label); got != want {
			t.Errorf("stashMessage(%q) = %q, want %q", label, got, want)
		}
	}
}
