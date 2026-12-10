package main

import (
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// gitT runs git in the current directory, failing the test on error.
func gitT(t *testing.T, args ...string) string {
	t.Helper()
	c := exec.Command("git", args...)
	c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@x",
		"GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@x")
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// conflictRepo makes main and feature conflict in every way: a changed
// line, a file both added, a file one side deleted, a binary file, plus a
// file that merges cleanly. It leaves main checked out.
func conflictRepo(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(wd) })
	gitT(t, "init", "-q", "-b", "main")
	write(t, "f.txt", "one\ntwo\nthree\nfour\nfive\nsix\nseven\n")
	write(t, "gone.txt", "keep me\n")
	write(t, "bin.dat", "a\x00b")
	write(t, "clean.txt", "start\n")
	gitT(t, "add", "-A")
	gitT(t, "commit", "-qm", "base")

	gitT(t, "switch", "-qc", "feature")
	write(t, "f.txt", "one\nTWO-THEIRS\nthree\nfour\nfive\nSIX-THEIRS\nseven\n")
	write(t, "gone.txt", "changed by feature\n")
	write(t, "bin.dat", "x\x00feature")
	write(t, "both.txt", "feature's\n")
	write(t, "clean.txt", "start\nfeature line\n")
	gitT(t, "add", "-A")
	gitT(t, "commit", "-qm", "feature work")

	gitT(t, "switch", "-q", "main")
	write(t, "f.txt", "one\nTWO-MINE\nthree\nfour\nfive\nSIX-MINE\nseven\n")
	gitT(t, "rm", "-q", "gone.txt")
	write(t, "bin.dat", "y\x00main")
	write(t, "both.txt", "main's\n")
	gitT(t, "add", "-A")
	gitT(t, "commit", "-qm", "main work")
}

func plan(t *testing.T) *mergePlan {
	t.Helper()
	p, err := planMerge("feature", "main", gitT(t, "rev-parse", "feature"), gitT(t, "rev-parse", "main"))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func fileOf(t *testing.T, p *mergePlan, path string) *mergeFile {
	t.Helper()
	for _, f := range p.Files {
		if f.Path == path {
			return f
		}
	}
	t.Fatalf("no conflict for %s", path)
	return nil
}

func TestPlanFindsEveryKindOfConflict(t *testing.T) {
	conflictRepo(t)
	p := plan(t)
	if got := len(p.Files); got != 4 {
		t.Fatalf("%d conflicted files, want 4 (f.txt, both.txt, gone.txt, bin.dat)", got)
	}
	if n := len(fileOf(t, p, "f.txt").blocks()); n != 2 {
		t.Errorf("f.txt has %d conflict blocks, want 2", n)
	}
	if f := fileOf(t, p, "gone.txt"); !f.Whole || f.OursOID != "" {
		t.Errorf("gone.txt should be a whole-file conflict deleted in main: %+v", f)
	}
	if f := fileOf(t, p, "bin.dat"); !f.Whole || f.Why != "binary file" {
		t.Errorf("bin.dat should be a binary whole-file conflict: %+v", f)
	}
	if b := fileOf(t, p, "f.txt").blocks()[0]; b.Ours != "TWO-MINE\n" || b.Theirs != "TWO-THEIRS\n" {
		t.Errorf("first block is %q vs %q", b.Ours, b.Theirs)
	}
	if p.AutoMerged != 1 {
		t.Errorf("%d files merged on their own, want 1 (clean.txt)", p.AutoMerged)
	}
}

func TestForceTakesTheirsOnlyWhereTheyClash(t *testing.T) {
	conflictRepo(t)
	// main also changes a line feature didn't touch: force must keep it.
	write(t, "f.txt", "one\nTWO-MINE\nthree\nFOUR-MINE-ONLY\nfive\nSIX-MINE\nseven\n")
	gitT(t, "commit", "-qam", "main only change")

	if done, err := mergeInto("feature", "main", true, ""); err != nil || !done {
		t.Fatalf("force merge: done=%v err=%v", done, err)
	}
	want := "one\nTWO-THEIRS\nthree\nFOUR-MINE-ONLY\nfive\nSIX-THEIRS\nseven\n"
	if got := gitT(t, "show", "main:f.txt") + "\n"; got != want {
		t.Errorf("f.txt after -force:\n%s\nwant:\n%s", got, want)
	}
	if got := gitT(t, "show", "main:gone.txt"); got != "changed by feature" {
		t.Errorf("gone.txt should take feature's version, got %q", got)
	}
	if got := gitT(t, "show", "main:clean.txt"); got != "start\nfeature line" {
		t.Errorf("clean.txt should merge normally, got %q", got)
	}
	if parents := strings.Fields(gitT(t, "log", "-1", "--format=%P", "main")); len(parents) != 2 {
		t.Errorf("-force should make a real merge commit, parents: %v", parents)
	}
	if st := gitT(t, "status", "--porcelain"); st != "" {
		t.Errorf("working tree should match the merge, status:\n%s", st)
	}
}

func TestPartialMergeComesBackAndRemembersDecisions(t *testing.T) {
	conflictRepo(t)
	p := plan(t)
	f := fileOf(t, p, "f.txt")
	f.blocks()[0].Choice = takeYours // decided: keep mine
	f.blocks()[1].Choice = takeTheirs
	f.blocks()[1].Comment = "theirs is right here"
	fileOf(t, p, "both.txt").blocks()[0].Choice = takeBoth
	// gone.txt and bin.dat stay undecided.
	if err := p.save(); err != nil {
		t.Fatal(err)
	}
	if err := p.finish("partial", p.undecided() == 0); err != nil {
		t.Fatal(err)
	}

	if parents := strings.Fields(gitT(t, "log", "-1", "--format=%P", "main")); len(parents) != 1 {
		t.Errorf("a partial merge must be a normal commit, parents: %v", parents)
	}
	if got := gitT(t, "show", "main:f.txt"); got != "one\nTWO-MINE\nthree\nfour\nfive\nSIX-THEIRS\nseven" {
		t.Errorf("f.txt after partial merge: %q", got)
	}
	if got := gitT(t, "show", "main:both.txt"); got != "main's\nfeature's" {
		t.Errorf("both.txt should keep both: %q", got)
	}
	if gitOK(".", "cat-file", "-e", "main:gone.txt") {
		t.Error("undecided gone.txt should stay deleted, as main had it")
	}
	if msg := gitT(t, "log", "-1", "--format=%B", "main"); !strings.Contains(msg, "f.txt:6: theirs is right here") {
		t.Errorf("comment missing from the commit message:\n%s", msg)
	}

	// Retrying: the undecided files come back, and "keep mine" stays decided.
	again := plan(t)
	paths := map[string]bool{}
	for _, f := range again.Files {
		paths[f.Path] = true
	}
	if !paths["gone.txt"] || !paths["bin.dat"] {
		t.Errorf("undecided files should come back on retry, got %v", paths)
	}
	// both.txt now holds both versions, which git sees as clashing with
	// theirs again; it must come back already decided.
	if f, ok := findFile(again, "both.txt"); ok && f.blocks()[0].Choice != takeYours {
		t.Errorf("both.txt came back undecided: %+v", f.blocks()[0])
	}
	if f, ok := findFile(again, "f.txt"); ok {
		for _, b := range f.blocks() {
			if b.Choice == undecided {
				t.Errorf("f.txt's kept-mine block came back undecided: %+v", b)
			}
		}
	}
	if again.undecided() != 2 {
		t.Errorf("%d undecided on retry, want 2", again.undecided())
	}

	// Finishing every conflict makes the real merge commit.
	fileOf(t, again, "gone.txt").blocks()[0].Choice = takeTheirs
	fileOf(t, again, "bin.dat").blocks()[0].Choice = takeYours
	if err := again.finish("done", again.undecided() == 0); err != nil {
		t.Fatal(err)
	}
	if parents := strings.Fields(gitT(t, "log", "-1", "--format=%P", "main")); len(parents) != 2 {
		t.Errorf("the completing merge should be a real merge commit, parents: %v", parents)
	}
	if out, _ := gitOutput(".", "rev-list", "main..feature"); out != "" {
		t.Errorf("feature should be fully merged, still missing: %s", out)
	}
}

func findFile(p *mergePlan, path string) (*mergeFile, bool) {
	for _, f := range p.Files {
		if f.Path == path {
			return f, true
		}
	}
	return nil, false
}

func TestMergeIntoBranchNotCheckedOut(t *testing.T) {
	conflictRepo(t)
	gitT(t, "switch", "-qc", "elsewhere")
	write(t, "local.txt", "uncommitted\n")
	p := plan(t)
	for _, f := range p.Files {
		for _, b := range f.blocks() {
			b.Choice = takeTheirs
		}
	}
	if err := p.finish("merge", true); err != nil {
		t.Fatal(err)
	}
	if cur := gitT(t, "branch", "--show-current"); cur != "elsewhere" {
		t.Errorf("merging into main switched branches to %s", cur)
	}
	if got := gitT(t, "show", "main:f.txt"); !strings.Contains(got, "TWO-THEIRS") {
		t.Errorf("main wasn't updated: %q", got)
	}
	if data, _ := os.ReadFile("local.txt"); string(data) != "uncommitted\n" {
		t.Error("the working tree was touched")
	}
}

func TestMergePanelKeys(t *testing.T) {
	conflictRepo(t)
	p := plan(t)
	m := newMergeModel(p, lipgloss.NewRenderer(io.Discard))
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m = next.(mergeModel)
	t.Log("\n" + screen2(m))

	send := func(keys ...string) {
		for _, k := range keys {
			var msg tea.KeyMsg
			switch k {
			case "left":
				msg = tea.KeyMsg{Type: tea.KeyLeft}
			case "right":
				msg = tea.KeyMsg{Type: tea.KeyRight}
			case "enter":
				msg = tea.KeyMsg{Type: tea.KeyEnter}
			default:
				msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
			}
			next, _ := m.Update(msg)
			m = next.(mergeModel)
		}
	}
	first, firstBlock := m.current()
	send("right")
	if firstBlock.Choice != takeTheirs {
		t.Errorf("→ should take theirs, got %q", firstBlock.Choice)
	}
	if f, b := m.current(); b == firstBlock {
		t.Errorf("deciding should move on to the next undecided conflict (still on %s)", f.Path)
	}
	_ = first
	send("u")
	if _, b := m.current(); b.Choice != undecided {
		t.Error("u should make it undecided again")
	}
	send("c", "h", "i", "enter")
	if _, b := m.current(); b.Comment != "hi" {
		t.Errorf("comment = %q, want hi", b.Comment)
	}
	send("F")
	if m.input != inputConfirmPartial {
		t.Fatal("F with undecided conflicts should ask about a partial merge")
	}
	send("y", "enter")
	if !m.result.finished || !strings.HasPrefix(m.result.message, "Take part of feature into main") {
		t.Errorf("result = %+v", m.result)
	}
}

func screen2(m mergeModel) string { return ansiStrip(m.View()) }

func ansiStrip(s string) string { return ansi.Strip(s) }

// TestEditInEditor plays the user in the editor: the file opens with
// instructions, which are removed from the result; cancelling and leaving
// markers behind are both reported, not used.
func TestEditInEditor(t *testing.T) {
	conflictRepo(t)
	m := newMergeModel(plan(t), lipgloss.NewRenderer(io.Discard))
	for m.plan.Files[m.file].Path != "f.txt" {
		m.selectFile(m.file + 1)
	}
	f, b := m.current()
	userEdits := func(change func(string) string) string {
		t.Helper()
		m.edit(f, b)
		data, err := os.ReadFile(m.editPath)
		if err != nil {
			t.Fatal(err)
		}
		if change != nil {
			write(t, m.editPath, change(string(data)))
		}
		next, _ := m.Update(editorDoneMsg{})
		m = next.(mergeModel)
		return string(data)
	}

	opened := userEdits(nil) // quits without saving
	if !strings.HasPrefix(opened, "# mitt: Turn this into the version you want") ||
		!strings.Contains(opened, "<<<<<<< main (yours)\nTWO-MINE\n=======\nTWO-THEIRS\n>>>>>>> feature (theirs)\n") {
		t.Errorf("the editor opened with:\n%s", opened)
	}
	if m.note != "edit cancelled, nothing changed" || b.Choice != undecided {
		t.Errorf("cancel: note %q, choice %q", m.note, b.Choice)
	}

	userEdits(func(s string) string { return strings.Replace(s, "TWO-MINE", "TWO-MIXED", 1) })
	if !strings.Contains(m.note, "still has <<<<<<<") || b.Choice != undecided {
		t.Errorf("markers left: note %q, choice %q", m.note, b.Choice)
	}

	userEdits(func(s string) string {
		var keep []string
		for _, l := range strings.Split(s, "\n") {
			if strings.HasPrefix(l, "# mitt:") || (l != "" && !strings.HasPrefix(l, "<<<<<<<") && !strings.HasPrefix(l, "=======") &&
				!strings.HasPrefix(l, ">>>>>>>") && l != "TWO-THEIRS") {
				keep = append(keep, l)
			}
		}
		return strings.Join(keep, "\n") + "\n"
	})
	if b.Choice != takeEdited || b.Edited != "TWO-MINE\n" {
		t.Errorf("proper edit: choice %q, edited %q (instructions must be stripped)", b.Choice, b.Edited)
	}
}

// TestMergeFromSubfolder merges while inside a subfolder: the result must
// replace the conflicted file where it is, not land at the repo root.
func TestMergeFromSubfolder(t *testing.T) {
	conflictRepo(t)
	if err := os.MkdirAll("src", 0o755); err != nil {
		t.Fatal(err)
	}
	gitT(t, "switch", "-q", "feature")
	write(t, "src/m.c", "a\nTHEIRS\nc\n")
	gitT(t, "add", "-A")
	gitT(t, "commit", "-qm", "feature src")
	gitT(t, "switch", "-q", "main")
	os.MkdirAll("src", 0o755) // switching away from feature removed it
	write(t, "src/m.c", "a\nMINE\nc\n")
	gitT(t, "add", "-A")
	gitT(t, "commit", "-qm", "main src")
	if err := os.Chdir("src"); err != nil {
		t.Fatal(err)
	}

	if _, err := mergeInto("feature", "main", true, ""); err != nil {
		t.Fatal(err)
	}
	files := gitT(t, "ls-tree", "-r", "--name-only", "--full-tree", "main")
	if strings.Contains("\n"+files+"\n", "\nm.c\n") {
		t.Errorf("the merge wrote m.c at the repo root:\n%s", files)
	}
	if got := gitT(t, "show", "main:src/m.c"); got != "a\nTHEIRS\nc" {
		t.Errorf("src/m.c = %q, want feature's version without markers", got)
	}
	if wd, _ := os.Getwd(); !strings.HasSuffix(wd, "/src") {
		t.Errorf("the merge left the process in %s", wd)
	}
}
