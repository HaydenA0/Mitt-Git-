package main

import (
	"bufio"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// forceRepo makes a remote (hub.git), our clone "me" with main pushed
// (commits A B C D), and a teammate's clone "them". It leaves us in "me" and
// returns a function running git in the teammate's clone.
func forceRepo(t *testing.T) (them func(args ...string)) {
	t.Helper()
	dir := t.TempDir()
	wd, _ := os.Getwd()
	t.Cleanup(func() { os.Chdir(wd) })
	env := append(os.Environ(), "GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@x",
		"GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@x")
	in := func(where string, args ...string) {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir, c.Env = where, env
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	in(dir, "init", "-q", "--bare", "-b", "main", "hub.git")
	in(dir, "init", "-q", "-b", "main", "me")
	me := dir + "/me"
	for _, name := range []string{"A", "B", "C", "D"} {
		os.WriteFile(me+"/"+name, []byte(name), 0o644)
		in(me, "add", "-A")
		in(me, "commit", "-qm", name)
	}
	in(me, "remote", "add", "origin", dir+"/hub.git")
	in(me, "push", "-q", "-u", "origin", "main")
	in(dir, "clone", "-q", "-b", "main", dir+"/hub.git", "them")
	if err := os.Chdir(me); err != nil {
		t.Fatal(err)
	}
	return func(args ...string) { t.Helper(); in(dir+"/them", args...) }
}

// answer makes the next prompts read these lines.
func answer(lines ...string) {
	stdin = bufio.NewReader(strings.NewReader(strings.Join(lines, "\n") + "\n"))
}

func remoteLog(t *testing.T) string {
	t.Helper()
	gitT(t, "fetch", "-q")
	return gitT(t, "log", "--format=%s", "origin/main")
}

// combineLast2 rewrites main like mitt cc 2: C and D become one commit "CD".
func combineLast2(t *testing.T) {
	gitT(t, "reset", "-q", "--soft", "HEAD~2")
	gitT(t, "commit", "-qm", "CD")
	noteRewrite("main")
}

func TestForcePushReplacesRewrittenHistory(t *testing.T) {
	forceRepo(t)
	combineLast2(t)
	if _, ok := rewriteLease("main"); !ok {
		t.Fatal("rewriting pushed commits should be noted")
	}
	if !rewrittenUpdate("main", "origin/main") {
		t.Error("mitt update should refuse to pull the old commits back into a rewritten branch")
	}
	if got := othersWork("main", gitT(t, "rev-parse", "origin/main")); len(got) != 0 {
		t.Errorf("C and D were ours, yet counted as someone else's: %v", got)
	}

	answer("n")
	if err := pushForce("origin", "main"); err != nil {
		t.Fatal(err)
	}
	if got := remoteLog(t); got != "D\nC\nB\nA" {
		t.Errorf("answering n should push nothing, remote is now:\n%s", got)
	}

	answer("y")
	if err := pushForce("origin", "main"); err != nil {
		t.Fatal(err)
	}
	if got := remoteLog(t); got != "CD\nB\nA" {
		t.Errorf("remote after push -force:\n%s", got)
	}
	if _, ok := rewriteLease("main"); ok {
		t.Error("the rewrite note should be cleared once the remote is replaced")
	}
}

func TestForcePushNeverRemovesOthersWork(t *testing.T) {
	them := forceRepo(t)
	// Sam pushes; we never pull, then rewrite our own unpushed work.
	them("commit", "-q", "--allow-empty", "-m", "Sam's work")
	them("push", "-q")
	os.WriteFile("F", []byte("F"), 0o644)
	gitT(t, "add", "-A")
	gitT(t, "commit", "-qm", "F")
	gitT(t, "commit", "-q", "--allow-empty", "-m", "G")
	gitT(t, "reset", "-q", "--soft", "HEAD~2")
	gitT(t, "commit", "-qm", "FG")

	answer("y")
	err := pushForce("origin", "main")
	if err == nil || !strings.Contains(err.Error(), "nothing replaced") {
		t.Errorf("push -force over a teammate's commit should be refused, got %v", err)
	}
	if got := remoteLog(t); !strings.HasPrefix(got, "Sam's work") {
		t.Errorf("Sam's work was removed from the remote:\n%s", got)
	}

	// Fetched (as above) but never merged: still theirs.
	if got := othersWork("main", gitT(t, "rev-parse", "origin/main")); len(got) != 1 || !strings.Contains(got[0], "Sam's work") {
		t.Errorf("after a fetch, Sam's commit should still count as someone else's: %v", got)
	}

	// Once we have its changes, forcing is allowed and keeps them.
	gitT(t, "cherry-pick", "--allow-empty", "--keep-redundant-commits", "origin/main")
	answer("y")
	if err := pushForce("origin", "main"); err != nil {
		t.Fatalf("after bringing Sam's commit in, push -force should work: %v", err)
	}
	if got := remoteLog(t); !strings.Contains(got, "Sam's work") || !strings.HasPrefix(got, "Sam's work\nFG") {
		t.Errorf("remote should have FG then Sam's work on top:\n%s", got)
	}
}
