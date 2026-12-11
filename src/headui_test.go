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

// testRepo builds a repo with forks, a merge and several branches, and
// changes into it for the duration of the test.
func testRepo(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = dir
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@x",
			"GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@x")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	commit := func(name string) {
		t.Helper()
		if err := os.WriteFile(dir+"/"+name, []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
		run("add", name)
		run("commit", "-qm", name)
	}
	run("init", "-q", "-b", "main")
	commit("A")
	commit("B")
	run("switch", "-qc", "feature")
	commit("F1")
	commit("F2")
	run("switch", "-q", "main")
	commit("C")
	run("merge", "-q", "--no-edit", "feature")
	commit("D")
	run("switch", "-qc", "fix")
	commit("X1")
	run("switch", "-q", "main")
	commit("E")

	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(wd) })
}

func screen(m historyModel) string {
	return ansi.Strip(m.View())
}

func press(m historyModel, keys ...string) historyModel {
	for _, k := range keys {
		var msg tea.KeyMsg
		switch k {
		case "down":
			msg = tea.KeyMsg{Type: tea.KeyDown}
		case "up":
			msg = tea.KeyMsg{Type: tea.KeyUp}
		case "tab":
			msg = tea.KeyMsg{Type: tea.KeyTab}
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		next, _ := m.Update(msg)
		m = next.(historyModel)
	}
	return m
}

func TestHistoryView(t *testing.T) {
	testRepo(t)
	rows, err := loadGraph()
	if err != nil {
		t.Fatal(err)
	}
	m := newHistoryModel(rows, lipgloss.NewRenderer(io.Discard), "On main")
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 16})
	m = next.(historyModel)

	s := screen(m)
	t.Log("\n" + s)
	if got := strings.Count(s, "\n") + 1; got != 16 {
		t.Errorf("screen is %d lines, want 16", got)
	}
	for _, line := range strings.Split(s, "\n") {
		if w := ansi.StringWidth(line); w > 100 {
			t.Errorf("line is %d wide, want at most 100: %q", w, line)
		}
	}
	if m.current().Subject != "E" {
		t.Errorf("starts on %q, want the HEAD commit E", m.current().Subject)
	}

	m = press(m, "down", "down")
	if got := m.current().Subject; got != "Merge branch 'feature'" {
		t.Errorf("after 2 downs on %q, want the merge", got)
	}
	m = press(m, "tab")
	if got := m.current().Subject; got != "F2" {
		t.Errorf("tab went to %q, want the next branch tip F2", got)
	}
	m = press(m, "/", "f", "1", "enter")
	if got := m.current().Subject; got != "F1" {
		t.Errorf("search f1 went to %q, want F1", got)
	}
	t.Log("\n" + screen(m))
	m = press(m, "enter")
	if m.chosen == nil || m.chosen.Subject != "F1" {
		t.Errorf("enter chose %v, want F1", m.chosen)
	}
}

// TestBranchColors checks that each branch's lane, commit dots, label and
// "started here" note all share one colour, with main first.
func TestBranchColors(t *testing.T) {
	testRepo(t)
	rows, err := loadGraph()
	if err != nil {
		t.Fatal(err)
	}
	colorOf := map[string]int{}
	note := func(b string, c int, where string) {
		t.Helper()
		if prev, ok := colorOf[b]; ok && prev != c {
			t.Errorf("%s: %s has colour %d, elsewhere %d", where, b, c, prev)
		}
		colorOf[b] = c
	}
	owner := map[string]string{"E": "main", "D": "main", "C": "main", "X1": "fix", "F2": "feature", "F1": "feature"}
	for _, r := range rows {
		for i, b := range r.Starts {
			note(b, r.StartColors[i], "start note")
		}
		if r.Commit == nil {
			continue
		}
		for i, b := range r.Commit.Branches {
			note(b, r.Commit.BranchColors[i], "label")
		}
		for _, cell := range r.Cells {
			if cell.Ch == '●' || cell.Ch == '◉' {
				if b, ok := owner[r.Commit.Subject]; ok {
					note(b, cell.Color, "dot of "+r.Commit.Subject)
				}
			}
		}
	}
	if colorOf["main"] != 0 {
		t.Errorf("main has colour %d, want 0", colorOf["main"])
	}
	if colorOf["fix"] == colorOf["feature"] || colorOf["fix"] == colorOf["main"] {
		t.Errorf("branches share colours: %v", colorOf)
	}
	t.Logf("colours: %v", colorOf)
}

// TestDiffPanel checks the commit panel shows the real changes with tidy
// file headers, and can be focused, scrolled and jumped file to file.
func TestDiffPanel(t *testing.T) {
	testRepo(t)
	for name, body := range map[string]string{"one.go": "package one\n\nfunc One() int { return 1 }\n", "two.go": "package two\n"} {
		if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-qm", "Add one and two", "-m", "A longer description."}} {
		c := exec.Command("git", args...)
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@x", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@x")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	rows, err := loadGraph()
	if err != nil {
		t.Fatal(err)
	}
	m := newHistoryModel(rows, lipgloss.NewRenderer(io.Discard), "On main")
	next, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
	m = next.(historyModel)

	s := screen(m)
	if !strings.Contains(s, "│  one.go | 3 +++") {
		t.Error("the file summary's first line lost its indent")
	}
	for _, want := range []string{"A longer description.", "▍ one.go", "new file", "+func One() int { return 1 }", "▍ two.go"} {
		if !strings.Contains(s, want) {
			t.Errorf("commit panel is missing %q", want)
		}
	}
	for _, noise := range []string{"diff --git", "index ", "+++ b/"} {
		if strings.Contains(s, noise) {
			t.Errorf("commit panel still shows git's header line %q", noise)
		}
	}

	// A shorter screen, so the diff doesn't fit and can scroll.
	next, _ = m.Update(tea.WindowSizeMsg{Width: 110, Height: 14})
	m = next.(historyModel)
	m = press(m, "l")
	if !m.inDiff {
		t.Fatal("l didn't focus the commit panel")
	}
	m = press(m, "]")
	first := m.diffTop
	m = press(m, "]")
	if m.diffTop <= first {
		t.Errorf("] didn't move to the next file (top %d then %d)", first, m.diffTop)
	}
	if line := strings.Split(screen(m), "\n")[2]; !strings.Contains(line, "▍ two.go") {
		t.Errorf("after ] ] the panel should start at two.go, got %q", line)
	}
	m = press(m, "[")
	if m.diffTop != first {
		t.Errorf("[ went to %d, want back to one.go at %d", m.diffTop, first)
	}
	t.Log("\n" + screen(m))
	m = press(m, "h")
	if m.inDiff {
		t.Error("h didn't go back to the commit list")
	}
	m = press(m, "down")
	if m.diffTop != 0 {
		t.Error("moving to another commit should show its details from the top")
	}
}

// TestHistoryPickMode marks commits for mitt cc: only main's own line can be
// marked, and Enter only finishes with 2+ commits next to each other.
func TestHistoryPickMode(t *testing.T) {
	testRepo(t)
	rows, err := loadGraph()
	if err != nil {
		t.Fatal(err)
	}
	line := strings.Fields(gitT(t, "rev-list", "--first-parent", "main"))
	m := newHistoryModel(rows, lipgloss.NewRenderer(io.Discard), "On main")
	m.pick = &commitPick{branch: "main", line: map[string]int{}, marked: map[string]bool{}}
	for i, h := range line {
		m.pick.line[h] = i
	}
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	m = next.(historyModel)
	subject := func() string { return m.current().Subject }

	m = press(m, "up", " ") // X1 is on fix, not main's line
	if subject() != "X1" || len(m.pick.marked) != 0 || !strings.Contains(m.note, "main's own line") {
		t.Errorf("marking X1: on %q, marked %d, note %q", subject(), len(m.pick.marked), m.note)
	}
	m = press(m, "down", " ", "enter") // just E
	if m.pick.done != nil || !strings.Contains(m.note, "at least 2") {
		t.Errorf("one mark: done %v, note %q", m.pick.done, m.note)
	}
	// List order: X1, E, D, merge, F2, F1 (feature's), C, ... Mark C too:
	// D and the merge sit between E and C on main's line.
	m = press(m, "down", "down", "down", "down", "down", " ", "enter")
	if m.pick.done != nil || !strings.Contains(m.note, "next to each other") {
		t.Errorf("gap: done %v, note %q", m.pick.done, m.note)
	}
	if s := screen(m); !strings.Contains(s, "✓") || !strings.Contains(s, "2 marked") {
		t.Errorf("marks should show:\n%s", s)
	}
	if subject() != "C" {
		t.Fatalf("expected to be on C, on %q", subject())
	}
	m = press(m, " ")                                       // unmark C
	m = press(m, "up", "up", "up", " ", "up", " ", "enter") // mark the merge and D: E, D, merge
	want := []string{line[0], line[1], line[2]}
	if strings.Join(m.pick.done, ",") != strings.Join(want, ",") {
		t.Errorf("picked %v, want E, D and the merge (newest first) %v", m.pick.done, want)
	}
}

func TestLogText(t *testing.T) {
	testRepo(t)
	rows, err := loadGraphN(0)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, r := range rows {
		lines = append(lines, ansi.Strip(logLine(r)))
	}
	text := strings.Join(lines, "\n")
	t.Log("\n" + text)
	for _, want := range []string{"[main] E (", "[fix] X1 (", "[feature] F2 (", "feature started here", ", T)"} {
		if !strings.Contains(text, want) {
			t.Errorf("mitt log is missing %q", want)
		}
	}
	for _, l := range lines {
		if strings.HasSuffix(l, " ") {
			t.Errorf("trailing space: %q", l)
		}
	}
	if n := countCommits(rows); n != 9 {
		t.Errorf("mitt log shows %d commits, want all 9", n)
	}
	if rows, _ := loadGraphN(3); countCommits(rows) != 3 {
		t.Errorf("mitt log 3 should show 3 commits, got %d", countCommits(rows))
	}
}

func countCommits(rows []graphRow) int {
	n := 0
	for _, r := range rows {
		if r.Commit != nil {
			n++
		}
	}
	return n
}
