package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// blameRepo makes a file changed by two people, then renamed into a folder,
// plus an unrelated commit that blame must leave out.
func blameRepo(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(wd) })
	as := func(who string, args ...string) {
		t.Helper()
		c := exec.Command("git", args...)
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME="+who, "GIT_AUTHOR_EMAIL="+who+"@x",
			"GIT_COMMITTER_NAME="+who, "GIT_COMMITTER_EMAIL="+who+"@x")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	as("Ann", "init", "-q", "-b", "main")
	write(t, "main.c", "int main() {\n  return 0;\n}\n")
	as("Ann", "add", "-A")
	as("Ann", "commit", "-qm", "Start main")
	write(t, "main.c", "int main() {\n  hello();\n  return 0;\n}\n")
	as("Bob", "commit", "-qam", "Say hello")
	write(t, "other.txt", "x\n")
	as("Bob", "add", "-A")
	as("Bob", "commit", "-qm", "Unrelated")
	os.MkdirAll("src", 0o755)
	as("Ann", "mv", "main.c", "src/main.c")
	as("Ann", "commit", "-qm", "Move into src")
	write(t, "src/main.c", "int main() {\n  hello();\n  bye();\n  return 0;\n}\n")
	as("Ann", "commit", "-qam", "Say bye")
}

func TestBlameHistory(t *testing.T) {
	blameRepo(t)
	if err := os.Chdir("src"); err != nil {
		t.Fatal(err)
	}
	file, err := rootPath("main.c") // typed from inside src/
	if err != nil || file != "src/main.c" {
		t.Fatalf("rootPath = %q, %v", file, err)
	}
	os.Chdir("..")

	changes, err := fileHistory(file)
	if err != nil {
		t.Fatal(err)
	}
	var subjects []string
	for _, c := range changes {
		subjects = append(subjects, c.Subject)
	}
	if got := strings.Join(subjects, ", "); got != "Say bye, Move into src, Say hello, Start main" {
		t.Errorf("history = %s (should follow the rename and skip Unrelated)", got)
	}
	if changes[2].Path != "main.c" {
		t.Errorf("before the move the file was main.c, got %q", changes[2].Path)
	}
	if got := blameSummary(changes); got != "4 changes by 2 people: Ann (3), Bob (1)" {
		t.Errorf("summary = %q", got)
	}

	m := newBlameModel(file, changes, lipgloss.NewRenderer(io.Discard))
	next, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 24})
	m = next.(blameModel)
	key := func(k string) {
		var msg tea.KeyMsg
		switch k {
		case "down":
			msg = tea.KeyMsg{Type: tea.KeyDown}
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		next, _ := m.Update(msg)
		m = next.(blameModel)
	}

	s := ansi.Strip(m.View())
	for _, want := range []string{"mitt blame src/main.c", "Say bye", "Ann · ", "+  bye();"} {
		if !strings.Contains(s, want) {
			t.Errorf("view is missing %q", want)
		}
	}
	key("down") // the move
	s = ansi.Strip(m.View())
	if !strings.Contains(s, "renamed from main.c") || strings.Contains(s, "new file") {
		t.Errorf("the move should show as a rename, not a new file:\n%s", s)
	}
	key("down") // Bob's change, made when the file was main.c
	s = ansi.Strip(m.View())
	if !strings.Contains(s, "(the file was called main.c then)") || !strings.Contains(s, "+  hello();") {
		t.Errorf("Bob's change should show its diff under the old name:\n%s", s)
	}

	key("L")
	if !m.lineMode {
		t.Fatal("L didn't open the line view")
	}
	s = ansi.Strip(m.View())
	t.Log("\n" + s)
	if !strings.Contains(s, "Bob") || !strings.Contains(s, "Say hello") || !strings.Contains(s, "hello();") {
		t.Errorf("line view should credit Bob for hello():\n%s", s)
	}
	key("down") // line 2: hello(), written by Bob
	key("enter")
	if m.lineMode || m.changes[m.sel].Subject != "Say hello" {
		t.Errorf("Enter on hello() should open Bob's change, got %q (line mode %v)", m.changes[m.sel].Subject, m.lineMode)
	}
}

func TestBlameRedrawDoesNotShift(t *testing.T) {
	blameRepo(t)
	changes, err := fileHistory("src/main.c")
	if err != nil {
		t.Fatal(err)
	}
	m := newBlameModel("src/main.c", changes, lipgloss.NewRenderer(io.Discard))
	next, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 24})
	m = next.(blameModel)
	first := ansi.Strip(m.View())
	for _, k := range []string{"j", "k", "j", "k"} {
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
		m = next.(blameModel)
		m.View()
	}
	if got := ansi.Strip(m.View()); got != first {
		t.Errorf("moving away and back changed the view:\nbefore:\n%s\nafter:\n%s", first, got)
	}
}

// Tabs and Windows line endings are one character but not one column: every
// line of every panel must still be exactly the screen's width.
func TestBlameTabsStayInTheirPanel(t *testing.T) {
	blameRepo(t)
	long := strings.Repeat("\tif x { y(); }", 12)
	write(t, "tabs.sh", "a\r\n\tb\r\n"+long+"\r\n")
	gitT(t, "add", "-A")
	gitT(t, "commit", "-qm", "Tabs")
	changes, err := fileHistory("tabs.sh")
	if err != nil {
		t.Fatal(err)
	}
	m := newBlameModel("tabs.sh", changes, lipgloss.NewRenderer(io.Discard))
	next, _ := m.Update(tea.WindowSizeMsg{Width: 90, Height: 20})
	m = next.(blameModel)
	check := func(when string) {
		t.Helper()
		for i, line := range strings.Split(m.View(), "\n") {
			if strings.ContainsAny(line, "\t\r") {
				t.Errorf("%s: line %d still has a tab or \\r: %q", when, i, line)
			}
			if w := ansi.StringWidth(line); w > 90 {
				t.Errorf("%s: line %d is %d wide, the screen is 90:\n%s", when, i, w, ansi.Strip(line))
			}
		}
	}
	check("changes")
	for _, k := range []string{"l", "j", "j", "L"} {
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
		m = next.(blameModel)
		check("after " + k)
	}

	rows, err := loadGraph()
	if err != nil {
		t.Fatal(err)
	}
	h := newHistoryModel(rows, lipgloss.NewRenderer(io.Discard), "On main")
	nh, _ := h.Update(tea.WindowSizeMsg{Width: 90, Height: 20})
	h = nh.(historyModel)
	nh, _ = h.Update(tea.KeyMsg{Type: tea.KeyRight})
	h = nh.(historyModel)
	for i, line := range strings.Split(h.View(), "\n") {
		if strings.ContainsAny(line, "\t\r") || ansi.StringWidth(line) > 90 {
			t.Errorf("history view line %d spills or has a tab: %q", i, ansi.Strip(line))
		}
	}
}

// Every frame must fill the screen exactly, with nothing wider than it and
// nothing that moves the cursor: one bad line makes the terminal scroll the
// whole view (the top rows vanish and the rest repeats until a redraw).
func TestBlameScreenStaysWhole(t *testing.T) {
	blameRepo(t)
	nasty := "esc \x1b[2J clear\nff\fx vt\vy bs\bz nul\x00 del\x7f c1\u0085\n" +
		"warn ⚠️ family 👨‍👩‍👧 thumbs 👍🏽 flag 🇫🇷 check ✔︎ bom\ufeff rtl‮evil‬ cjk 中文字\n"
	for i := range 6 {
		write(t, "nasty.txt", strings.Repeat(nasty, i+1))
		gitT(t, "add", "-A")
		gitT(t, "commit", "-qm", fmt.Sprintf("change %d ⚠️ \x1b[31mred\x1b[0m\ttab", i))
	}
	changes, err := fileHistory("nasty.txt")
	if err != nil {
		t.Fatal(err)
	}
	m := newBlameModel("nasty.txt", changes, lipgloss.NewRenderer(io.Discard))
	size := func(w, h int) {
		next, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
		m = next.(blameModel)
	}
	check := func(when string) {
		t.Helper()
		lines := strings.Split(m.View(), "\n")
		if len(lines) != m.height {
			t.Errorf("%s: %d lines on a %d-line screen", when, len(lines), m.height)
		}
		for i, line := range lines {
			if w := ansi.StringWidth(line); w > m.width {
				t.Errorf("%s: line %d is %d wide, the screen is %d: %q", when, i, w, m.width, line)
			}
			for _, r := range line {
				if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) || r == 0x200d || r == 0xfe0f || r == 0x202e || r == 0xfeff {
					t.Errorf("%s: line %d has %U: %q", when, i, r, line)
				}
			}
		}
	}
	size(90, 20)
	for _, k := range []string{"", "j", "j", "j", "G", "k", "k", "g", "l", "j", "j", "j", " ", "h", "L", "j", "G", "k", "L"} {
		if k != "" {
			next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
			m = next.(blameModel)
		}
		check("90x20 after " + k)
	}
	size(40, 8)
	check("shrunk to 40x8")
	if m.sel < m.listTop || m.sel >= m.listTop+m.paneHeight() {
		t.Errorf("after shrinking, the selected change (%d) is off screen (rows %d-%d)", m.sel, m.listTop, m.listTop+m.paneHeight()-1)
	}
	for _, k := range []string{"G", "k", "L", "G"} {
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
		m = next.(blameModel)
		check("40x8 after " + k)
	}
}

func TestScreenSafe(t *testing.T) {
	for in, want := range map[string]string{
		"plain":                                "plain",
		"a\tb\r":                               "a    b",
		"ff\fx\x00\x7f":                        "ff^Lx^@^?",
		"\x1b[31mred\x1b[0m \x1b[2Jgone":       "\x1b[31mred\x1b[0m gone",
		"title \x1b]0;pwned\x07 ok \x1b(B end": "title  ok  end",
		"⚠️ 👨‍👩‍👧 👍🏽 🇫🇷 中": "⚠ 👨👩👧 👍 FR 中",
		"cut \x1b[3": "cut ",
	} {
		if got := screenSafe(in); got != want {
			t.Errorf("screenSafe(%q) = %q, want %q", in, got, want)
		}
	}
	if got := plainSafe("esc \x1b[2J"); got != "esc ^[[2J" {
		t.Errorf("plainSafe shows a file's escape codes, got %q", got)
	}
}
