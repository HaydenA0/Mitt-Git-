package main

import (
	"os"
	"strings"
	"testing"
)

// splitRepo makes a repo whose second-to-last commit "big" changes f.txt
// (the design example), adds new.txt and deletes gone.txt, with a commit
// "later" after it. Returns big's hash.
func splitRepo(t *testing.T) string {
	t.Helper()
	onlyRepo(t)
	gitT(t, "checkout", "-q", "--", ".")
	gitT(t, "clean", "-qfd")
	write(t, "src/f.txt", exampleOld)
	write(t, "src/gone.txt", "bye\n")
	if err := cmdCommit([]string{"start"}); err != nil {
		t.Fatal(err)
	}
	write(t, "src/f.txt", exampleNew)
	write(t, "src/new.txt", "one\ntwo\n")
	os.Remove("src/gone.txt")
	t.Setenv("GIT_AUTHOR_NAME", "Original")
	if err := cmdCommit([]string{"big"}); err != nil {
		t.Fatal(err)
	}
	big := gitT(t, "rev-parse", "HEAD")
	write(t, "a.txt", "later\n")
	if err := cmdCommit([]string{"later"}); err != nil {
		t.Fatal(err)
	}
	return big
}

func planFile(t *testing.T, text string) string {
	t.Helper()
	p := t.TempDir() + "/plan"
	write(t, p, text)
	return p
}

func TestSplit(t *testing.T) {
	big := splitRepo(t)
	tree := gitT(t, "rev-parse", "HEAD^{tree}")
	write(t, "a.txt", "uncommitted\n")

	p := planFile(t, "# comments and blank lines are skipped\n\nAdd the TODO: src/f.txt:5\nLogin, with a colon: src/f.txt:2 src/new.txt\nThe rest: *\n")
	if err := cmdSplit([]string{big[:7], "-plan", p, "-dry"}); err != nil {
		t.Fatal(err)
	}
	if gitT(t, "rev-parse", "HEAD^{tree}") != tree || gitT(t, "log", "-1", "--format=%s", "HEAD~1") != "big" {
		t.Fatal("-dry must not change anything")
	}

	if err := cmdSplit([]string{big[:7], "-plan", p}); err != nil {
		t.Fatal(err)
	}
	if got := gitT(t, "log", "--format=%s", "-5"); got != "later\nThe rest\nLogin, with a colon\nAdd the TODO\nstart" {
		t.Fatalf("history:\n%s", got)
	}
	if gitT(t, "rev-parse", "HEAD^{tree}") != tree {
		t.Error("the branch must end with exactly the same files")
	}
	if got := gitT(t, "show", "HEAD~3:src/f.txt"); !strings.Contains(got, "// TODO") || strings.Contains(got, "checkPassword") {
		t.Errorf("the first piece should only add the TODO:\n%s", got)
	}
	if got := filesIn(t, "HEAD~2"); got != "M\tsrc/f.txt\nA\tsrc/new.txt" {
		t.Errorf("the second piece:\n%s", got)
	}
	if got := filesIn(t, "HEAD~1"); got != "M\tsrc/f.txt\nD\tsrc/gone.txt" {
		t.Errorf("* should take the deletion and the rest of f.txt:\n%s", got)
	}
	if got := gitT(t, "log", "-1", "--format=%an", "HEAD~3"); got != "Original" {
		t.Errorf("the pieces keep the commit's author, got %s", got)
	}
	if data, _ := os.ReadFile("a.txt"); string(data) != "uncommitted\n" {
		t.Error("uncommitted work must be left alone")
	}
	if gitT(t, "rev-parse", backupRefPrefix+"main") == gitT(t, "rev-parse", "HEAD") {
		t.Error("the old branch should be backed up")
	}
}

func TestSplitRefusals(t *testing.T) {
	big := splitRepo(t)
	head := gitT(t, "rev-parse", "HEAD")
	for _, c := range []struct{ plan, want string }{
		{"A: src/f.txt:5\n", "at least 2 pieces"},
		{"just a message\nB: *\n", "plan line 1: write it as message: files or lines"},
		{"A: *\nB: src/f.txt\n", "plan line 1: * takes everything left"},
		{"A: src/f.txt:5\nB: src/new.txt\n", "no piece takes these changes from " + big[:7] + ": src/f.txt:2,8-9 src/gone.txt"},
		{"A: src/f.txt:9\nB: *\n", "plan line 1: src/f.txt:9 has no changes (its changes are at 2, 5, 8-9; see mitt show -lines " + big[:7]},
		{"A: src/f.txt\nB: src/f.txt:2\nC: *\n", "plan line 2: src/f.txt:2: earlier pieces already took all of it"},
		{"A: src/f.txt:2\nB: src/f.txt:2-3\nC: *\n", "plan line 2: src/f.txt:2-3: earlier pieces already took those lines"},
		{"A: src/gone.txt:1\nB: *\n", "can't be split by lines, it's deleted"},
		{"A: a.txt\nB: *\n", "plan line 1: a.txt has no changes in " + big[:7]},
	} {
		err := cmdSplit([]string{big, "-plan", planFile(t, c.plan)})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("plan %q: want %q, got %v", c.plan, c.want, err)
		}
	}
	if err := cmdSplit([]string{"nope", "-plan", planFile(t, "A: x\nB: *\n")}); err == nil || !strings.Contains(err.Error(), "no commit named nope") {
		t.Errorf("want no commit named nope, got %v", err)
	}
	if gitT(t, "rev-parse", "HEAD") != head {
		t.Fatal("a refused plan must not change anything")
	}
}

func TestShowLines(t *testing.T) {
	big := splitRepo(t)
	out, _ := output(t, func() error { return cmdShow([]string{big, "-lines"}) })
	for _, want := range []string{"big", "src/f.txt", "2        ~", "5        + // TODO", "8-9      - deleted: b()",
		"src/gone.txt  it's deleted: only whole\n", "src/new.txt (new file)"} {
		if !strings.Contains(out, want) {
			t.Errorf("mitt show -lines is missing %q:\n%s", want, out)
		}
	}
}

func TestUncommit(t *testing.T) {
	splitRepo(t)
	later := gitT(t, "rev-parse", "HEAD")
	write(t, "src/b.txt", "mine\n")
	if err := cmdUncommit(nil); err != nil {
		t.Fatal(err)
	}
	if got := gitT(t, "log", "-1", "--format=%s"); got != "big" {
		t.Errorf("HEAD should be big, is %s", got)
	}
	if left, _ := changedFiles(); strings.Join(left, " ") != "a.txt src/b.txt" {
		t.Errorf("the commit's changes and mine should be uncommitted, got %v", left)
	}
	if staged := gitT(t, "diff", "--cached", "--name-only"); staged != "" {
		t.Errorf("nothing should be staged for plain git:\n%s", staged)
	}
	if data, _ := os.ReadFile("a.txt"); string(data) != "later\n" {
		t.Error("files must not change")
	}
	if gitT(t, "rev-parse", backupRefPrefix+"main") != later {
		t.Error("the old commit should be backed up")
	}
}

func TestSplitCheck(t *testing.T) {
	big := splitRepo(t)
	head := gitT(t, "rev-parse", "HEAD")
	p := planFile(t, "Add the TODO: src/f.txt:5\nLogin: src/f.txt:2 src/new.txt\nThe rest: *\n")

	// The first piece has no new.txt yet: refused, nothing changes.
	out, _ := output(t, func() error {
		err := cmdSplit([]string{big, "-plan", p, "-check", "test -f src/new.txt"})
		if err == nil || !strings.Contains(err.Error(), "plan line 1: this piece fails test -f src/new.txt") {
			t.Errorf("want plan line 1 to fail the check, got %v", err)
		}
		return nil
	})
	if !strings.Contains(out, "checking piece 1 of 2: Add the TODO… failed") {
		t.Errorf("output:\n%s", out)
	}
	if gitT(t, "rev-parse", "HEAD") != head {
		t.Fatal("a failed check must not split anything")
	}

	out, _ = output(t, func() error { return cmdSplit([]string{big, "-plan", p, "-check", "grep -q TODO src/f.txt"}) })
	for _, want := range []string{"piece 1 of 2: Add the TODO… ok", "piece 2 of 2: Login… ok", "split " + big[:7] + " into 3 commits"} {
		if !strings.Contains(out, want) {
			t.Errorf("output is missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "never built or tested") {
		t.Error("with -check, there's nothing to warn about")
	}
	if gitT(t, "log", "-1", "--format=%s", "HEAD~3") != "Add the TODO" {
		t.Error("the split should have happened")
	}
}

func TestSplitSaysPiecesAreUntested(t *testing.T) {
	big := splitRepo(t)
	out, _ := output(t, func() error {
		return cmdSplit([]string{big, "-plan", planFile(t, "A: src/f.txt\nB: *\n"), "-dry"})
	})
	if !strings.Contains(out, `never built or tested on their own: add -check "<your test command>"`) {
		t.Errorf("without -check, the split should say so:\n%s", out)
	}
}
