package main

import (
	"io"
	"os"
	"strings"
	"testing"
)

// lineRepo commits old as f.txt in a fresh mitt repo, then writes new to it.
func lineRepo(t *testing.T, old, new string) fileChange {
	t.Helper()
	onlyRepo(t)
	gitT(t, "checkout", "-q", "--", ".")
	gitT(t, "clean", "-qfd")
	write(t, "src/f.txt", old)
	if err := cmdCommit([]string{"old", "-only", "src"}); err != nil {
		t.Fatal(err)
	}
	write(t, "src/f.txt", new)
	changes, err := fileChanges("src/f.txt")
	if err != nil || len(changes) != 1 {
		t.Fatalf("fileChanges = %v, %v", changes, err)
	}
	return changes[0]
}

func ranges(rs ...int) []lineRange {
	var out []lineRange
	for i := 0; i+1 < len(rs); i += 2 {
		out = append(out, lineRange{rs[i], rs[i+1]})
	}
	return out
}

// The example from the design: a rewrite (old 2-4 into new 2), an added line
// (5) and a pure deletion (b(), between new lines 8 and 9).
const (
	exampleOld = "func login() {\n  check(user)\n  log(\"hi\")\n  debug(user)\n  return ok\n}\n\nfunc other() {\n  a()\n  b()\n  c()\n}\n"
	exampleNew = "func login() {\n  checkPassword(user, pass)\n  return ok\n}\n// TODO: rate limit\n\nfunc other() {\n  a()\n  c()\n}\n"
)

func TestPickFollowsTheChanges(t *testing.T) {
	fc := lineRepo(t, exampleOld, exampleNew)
	var got []string
	for _, h := range fc.hunks {
		got = append(got, fc.rangeFor(h).String()+" "+h.kind())
	}
	if strings.Join(got, ", ") != "2 rewrite, 5 added, 8-9 deleted" {
		t.Fatalf("changes = %v", got)
	}

	for _, c := range []struct {
		name   string
		ranges []lineRange
		want   string
	}{
		{"the added line alone", ranges(5, 5),
			"func login() {\n  check(user)\n  log(\"hi\")\n  debug(user)\n  return ok\n}\n// TODO: rate limit\n\nfunc other() {\n  a()\n  b()\n  c()\n}\n"},
		{"touching the rewrite brings all of it", ranges(2, 2),
			"func login() {\n  checkPassword(user, pass)\n  return ok\n}\n\nfunc other() {\n  a()\n  b()\n  c()\n}\n"},
		{"a range covering the deletion", ranges(8, 9),
			"func login() {\n  check(user)\n  log(\"hi\")\n  debug(user)\n  return ok\n}\n\nfunc other() {\n  a()\n  c()\n}\n"},
		{"everything", ranges(1, 10), exampleNew},
	} {
		content, err := fc.pick(c.ranges)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
		} else if content != c.want {
			t.Errorf("%s:\n%s\nwant:\n%s", c.name, content, c.want)
		}
	}

	// Line 9 only touches the deletion's spot: that's not enough.
	for _, rs := range [][]lineRange{ranges(9, 9), ranges(3, 4), ranges(5, 5, 7, 7)} {
		if _, err := fc.pick(rs); err == nil || !strings.Contains(err.Error(), "no changes (its changes are at 2, 5, 8-9") {
			t.Errorf("pick(%v) should say which ranges have changes, got %v", rs, err)
		}
	}
	if _, err := fc.pick(ranges(11, 11)); err == nil || !strings.Contains(err.Error(), "no line 11") {
		t.Errorf("a line past the end should be refused, got %v", err)
	}
}

func TestPickSomeAddedLines(t *testing.T) {
	fc := lineRepo(t, "a\nz\n", "a\n1\n2\n3\n4\nz\n")
	content, err := fc.pick(ranges(3, 3, 5, 5)) // only 2 and 4 of the added lines
	if err != nil || content != "a\n2\n4\nz\n" {
		t.Errorf("pick = %q, %v", content, err)
	}

	// Losing the final newline changes z, which git counts as part of the
	// same change as the lines added before it: one rewrite, picked whole.
	fc = lineRepo(t, "a\nz\n", "a\n1\n2\nz")
	if len(fc.hunks) != 1 || fc.hunks[0].kind() != "rewrite" {
		t.Fatalf("hunks = %+v", fc.hunks)
	}
	if content, err := fc.pick(ranges(2, 2)); err != nil || content != "a\n1\n2\nz" {
		t.Errorf("pick = %q, %v", content, err)
	}
}

func TestPickDeletionsAtTheEdges(t *testing.T) {
	fc := lineRepo(t, "top\na\nb\nend\n", "a\nb\n")
	if got := fc.rangeFor(fc.hunks[0]).String() + " " + fc.rangeFor(fc.hunks[1]).String(); got != "1 2" {
		t.Fatalf("a deletion at the top is picked by line 1, at the end by the last line; got %s", got)
	}
	if content, err := fc.pick(ranges(1, 1)); err != nil || content != "a\nb\nend\n" {
		t.Errorf("pick(1) = %q, %v", content, err)
	}
	if content, err := fc.pick(ranges(2, 2)); err != nil || content != "top\na\nb\n" {
		t.Errorf("pick(2) = %q, %v", content, err)
	}
}

func TestCommitLines(t *testing.T) {
	lineRepo(t, exampleOld, exampleNew)
	os.Chdir("src")
	// Several commits from one reading of the file: the numbers don't move.
	for _, c := range []struct{ msg, spec string }{
		{"todo", "f.txt:5"},
		{"login", "f.txt:2"},
	} {
		if err := cmdCommit([]string{c.msg, "-only", c.spec}); err != nil {
			t.Fatalf("mitt c %s -only %s: %v", c.msg, c.spec, err)
		}
	}
	os.Chdir("..")
	if got := gitT(t, "show", "HEAD~1:src/f.txt"); !strings.Contains(got, "// TODO") || strings.Contains(got, "checkPassword") {
		t.Errorf("the first commit should only add the TODO:\n%s", got)
	}
	if got := gitT(t, "diff", "--cached"); got != "" {
		t.Errorf("nothing should be left staged for plain git:\n%s", got)
	}
	data, _ := os.ReadFile("src/f.txt")
	if string(data) != exampleNew {
		t.Error("the file on disk must never change")
	}
	left, _ := fileChanges("src/f.txt")
	if len(left) != 1 || len(left[0].hunks) != 1 || left[0].hunks[0].kind() != "deleted" {
		t.Errorf("only the deletion should be left: %+v", left)
	}
	if err := cmdCommit([]string{"x", "-only", "src/f.txt:9"}); err == nil {
		t.Error("line 9 alone doesn't cover the deletion")
	}
}

func TestCommitLinesRefusals(t *testing.T) {
	onlyRepo(t) // gone.txt deleted; src/secret.env now matches .gitignore
	write(t, "src/pic.bin", "a\x00b")
	for _, c := range []struct{ spec, want string }{
		{"gone.txt:1", "it's deleted: commit it whole (-only gone.txt)"},
		{"nope.txt:1", "no file or folder named nope.txt"},
		{"src/pic.bin:1", "binary file: commit it whole"},
		{"src/secret.env:1", "removes it from the repo: commit it whole"},
		{"a.txt:1-x", "can't read the lines"},
		{"a.txt:0", "can't read the lines"},
		{"notes.txt:1", "mitt track notes.txt"},
	} {
		err := cmdCommit([]string{"x", "-only", c.spec})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("-only %s: want %q, got %v", c.spec, c.want, err)
		}
	}
	// A file with no changes.
	if err := cmdCommit([]string{"rest"}); err != nil {
		t.Fatal(err)
	}
	if err := cmdCommit([]string{"x", "-only", "a.txt:1"}); err == nil || !strings.Contains(err.Error(), "a.txt has no changes") {
		t.Errorf("want a.txt has no changes, got %v", err)
	}
}

// output runs f and returns what it printed to stdout and stderr.
func output(t *testing.T, f func() error) (stdout, stderr string) {
	t.Helper()
	read := func(file **os.File) func() string {
		r, w, _ := os.Pipe()
		old := *file
		*file = w
		done := make(chan string)
		go func() { b, _ := io.ReadAll(r); done <- string(b) }()
		return func() string { w.Close(); *file = old; return <-done }
	}
	out, errs := read(&os.Stdout), read(&os.Stderr)
	err := f()
	stdout, stderr = out(), errs()
	if err != nil {
		t.Fatal(err)
	}
	return stdout, stderr
}

// Changes with no old lines at the top of a file (git's -0,0) used to crash
// mitt diff -lines.
func TestListChangesAtTheTop(t *testing.T) {
	lineRepo(t, "a\nb\n", "new top\na\nb\n")
	write(t, "src/n.txt", "one\ntwo\n")
	out, _ := output(t, func() error { return printLineChanges(nil) })
	for _, want := range []string{"src/f.txt", "1        + new top", "src/n.txt (new file)", "1-2      + 2 lines added: one"} {
		if !strings.Contains(out, want) {
			t.Errorf("mitt diff -lines is missing %q:\n%s", want, out)
		}
	}
	if err := cmdCommit([]string{"n", "-only", "src/n.txt:2"}); err != nil {
		t.Fatal(err)
	}
	if got := gitT(t, "show", "HEAD:src/n.txt"); got != "two" {
		t.Errorf("committed n.txt = %q", got)
	}
}

func TestPartOfARewriteSaysSo(t *testing.T) {
	fc := lineRepo(t, "a\nold 1\nold 2\nz\n", "a\nnew 1\nnew 2\nnew 3\nnew 4\nz\n")
	if got := fc.widened(ranges(4, 4)); len(got) != 1 || got[0] != "src/f.txt:4 is part of the change at 2-5 (rewrote 2 lines into 4): took all of it" {
		t.Errorf("widened(4) = %q", got)
	}
	for _, rs := range [][]lineRange{ranges(2, 5), ranges(1, 6), ranges(2, 3, 4, 5)} {
		if got := fc.widened(rs); got != nil {
			t.Errorf("widened(%v) = %q, want nothing: all of it was asked for", rs, got)
		}
	}
	_, warn := output(t, func() error { return cmdCommit([]string{"x", "-only", "src/f.txt:4"}) })
	if !strings.Contains(warn, "took all of it") {
		t.Errorf("the commit should warn, stderr: %q", warn)
	}
	if got := gitT(t, "show", "HEAD:src/f.txt"); !strings.Contains(got, "new 1") {
		t.Errorf("the whole rewrite should be committed:\n%s", got)
	}
}

func TestCommitLinesSaysUntested(t *testing.T) {
	lineRepo(t, exampleOld, exampleNew)
	out, _ := output(t, func() error { return cmdCommit([]string{"todo", "-only", "src/f.txt:5"}) })
	if !strings.Contains(out, "only some lines of src/f.txt: that version was never on disk") {
		t.Errorf("a line commit should say it was never tested:\n%s", out)
	}
	// Taking the rest leaves the file as it is on disk: nothing to say.
	out, _ = output(t, func() error { return cmdCommit([]string{"rest", "-only", "src/f.txt:1-10"}) })
	if strings.Contains(out, "never on disk") {
		t.Errorf("the commit matches the file on disk:\n%s", out)
	}
}
