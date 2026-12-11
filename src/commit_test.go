package main

import (
	"os"
	"strings"
	"testing"
)

// onlyRepo makes a mitt repo tracking a.txt, src/ and gone.txt, all
// committed, then changes all of them and adds an untracked notes.txt.
func onlyRepo(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(wd) })
	for _, kv := range [][2]string{{"GIT_AUTHOR_NAME", "T"}, {"GIT_AUTHOR_EMAIL", "t@x"}, {"GIT_COMMITTER_NAME", "T"}, {"GIT_COMMITTER_EMAIL", "t@x"}} {
		t.Setenv(kv[0], kv[1])
	}
	gitT(t, "init", "-q", "-b", "main")
	if err := freshStart(); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll("src", 0o755)
	write(t, "a.txt", "a\n")
	write(t, "gone.txt", "bye\n")
	write(t, "src/b.txt", "b\n")
	write(t, "src/secret.env", "x\n")
	if err := changeTracking([]string{"a.txt", "gone.txt", "src"}, true); err != nil {
		t.Fatal(err)
	}
	if err := cmdCommit([]string{"start"}); err != nil {
		t.Fatal(err)
	}

	write(t, "a.txt", "a changed\n")
	os.Remove("gone.txt")
	write(t, "src/b.txt", "b changed\n")
	write(t, "src/c.txt", "new\n")
	write(t, "src/.gitignore", "secret.env\n")
	write(t, "notes.txt", "not tracked\n")
}

func filesIn(t *testing.T, rev string) string {
	t.Helper()
	return gitT(t, "show", "--name-status", "--format=", rev)
}

func TestCommitOnlyFolder(t *testing.T) {
	onlyRepo(t)
	if err := cmdCommit([]string{"just", "src", "-only", "src"}); err != nil {
		t.Fatal(err)
	}
	if got := gitT(t, "log", "-1", "--format=%s"); got != "just src" {
		t.Errorf("message = %q", got)
	}
	got := filesIn(t, "HEAD")
	for _, want := range []string{"A\tsrc/.gitignore", "M\tsrc/b.txt", "A\tsrc/c.txt", "D\tsrc/secret.env"} {
		if !strings.Contains(got, want) {
			t.Errorf("commit should have %q, has:\n%s", want, got)
		}
	}
	if strings.Contains(got, "a.txt") || strings.Contains(got, "gone.txt") || strings.Contains(got, "notes") {
		t.Errorf("only src/ should be committed, got:\n%s", got)
	}
	if staged := gitT(t, "diff", "--cached", "--name-only"); staged != "" {
		t.Errorf("nothing should be left staged for plain git, got:\n%s", staged)
	}
	if left, _ := changedFiles(); strings.Join(left, " ") != "a.txt gone.txt" {
		t.Errorf("a.txt and gone.txt should still be uncommitted, got %v", left)
	}
	if data, _ := os.ReadFile("a.txt"); string(data) != "a changed\n" {
		t.Error("uncommitted files must be left alone")
	}
	if _, err := os.Stat("src/secret.env"); err != nil {
		t.Error("a file removed from the repo for .gitignore stays on disk")
	}
}

func TestCommitOnlyFilesFromSubfolder(t *testing.T) {
	onlyRepo(t)
	os.Chdir("src")
	if err := cmdCommit([]string{"b", "-only", "b.txt", "../gone.txt"}); err != nil {
		t.Fatal(err)
	}
	os.Chdir("..")
	if got := filesIn(t, "HEAD"); got != "D\tgone.txt\nM\tsrc/b.txt" {
		t.Errorf("commit should be the deletion and b.txt, got:\n%s", got)
	}
}

func TestCommitOnlyRefusals(t *testing.T) {
	onlyRepo(t)
	head := gitT(t, "rev-parse", "HEAD")
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"x", "-only"}, "name what to commit"},
		{[]string{"-only", "a.txt"}, "usage"},
		{[]string{"x", "-only", "nope.txt"}, "no file or folder named nope.txt"},
		{[]string{"x", "-only", "notes.txt"}, "mitt track notes.txt"},
	} {
		err := cmdCommit(c.args)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("mitt c %v: want an error with %q, got %v", c.args, c.want, err)
		}
	}
	if gitT(t, "rev-parse", "HEAD") != head {
		t.Fatal("a refused commit must not commit anything")
	}
	if err := cmdCommit([]string{"everything"}); err != nil {
		t.Fatal(err)
	}
	head = gitT(t, "rev-parse", "HEAD")
	if err := cmdCommit([]string{"x", "-only", "src"}); err != nil {
		t.Fatal(err)
	}
	if gitT(t, "rev-parse", "HEAD") != head {
		t.Error("with nothing changed in src, no commit should be made")
	}
}
