package main

import (
	"fmt"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// The blame view: a file's changes on the left with what each one changed
// on the right, and (L) the file line by line with who last changed each.

type blameStyles struct {
	header, dim, selected, border, focused, title, file lipgloss.Style
	authors                                             []lipgloss.Style
}

type blameModel struct {
	file          string
	summary       string
	changes       []blameChange
	sel, listTop  int
	inDiff        bool // focus is on the change panel
	diffTop       int
	diffs         map[string][]string // change panel lines by commit
	lineMode      bool                // showing who wrote each line
	lines         []blameLine
	lineSel       int
	lineTop       int
	authorColor   map[string]int
	width, height int
	note          string
	st            blameStyles
}

func runBlameView(file string, changes []blameChange) error {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer tty.Close()
	r := lipgloss.NewRenderer(tty)
	r.SetHasDarkBackground(true)
	_, err = runFullScreen(tty, newBlameModel(file, changes, r), tea.WithMouseCellMotion())
	return err
}

func newBlameModel(file string, changes []blameChange, r *lipgloss.Renderer) blameModel {
	m := blameModel{file: file, changes: changes, summary: blameSummary(changes),
		diffs: map[string][]string{}, authorColor: map[string]int{}, width: 100, height: 30}
	m.st = blameStyles{
		header:   r.NewStyle().Bold(true),
		dim:      r.NewStyle().Faint(true),
		selected: r.NewStyle().Reverse(true),
		border:   r.NewStyle().Foreground(lipgloss.Color("8")),
		focused:  r.NewStyle().Foreground(lipgloss.Color("6")),
		title:    r.NewStyle().Bold(true),
		file:     r.NewStyle().Bold(true).Foreground(lipgloss.Color("3")),
	}
	for _, c := range laneColors {
		m.st.authors = append(m.st.authors, r.NewStyle().Foreground(lipgloss.Color(c)))
	}
	return m
}

func (m blameModel) Init() tea.Cmd { return nil }

func (m *blameModel) paneHeight() int { return max(1, m.height-4) }

func (m *blameModel) leftWidth() int {
	if m.inDiff {
		return max(20, m.width*35/100)
	}
	return max(20, m.width*45/100)
}

func (m blameModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		// Keep the selection and the change panel on screen at the new size.
		m.width, m.height = msg.Width, msg.Height
		diffTop := m.diffTop
		m.moveChange(0)
		m.diffTop = diffTop
		m.scrollDiff(0)
		m.moveLine(0)
	case tea.MouseMsg:
		if msg.Action != tea.MouseActionPress {
			break
		}
		step := map[tea.MouseButton]int{tea.MouseButtonWheelUp: -3, tea.MouseButtonWheelDown: 3}[msg.Button]
		switch {
		case step == 0:
		case m.lineMode:
			m.moveLine(step)
		case msg.X >= m.leftWidth():
			m.scrollDiff(step)
		default:
			m.moveChange(step)
		}
	case tea.KeyMsg:
		m.note = ""
		if m.lineMode {
			return m.lineKeys(msg)
		}
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "esc":
			if !m.inDiff {
				return m, tea.Quit
			}
			m.inDiff = false
		case "L":
			m.openLines()
		case "right", "l":
			m.inDiff = true
		case "left", "h":
			m.inDiff = false
		case "up", "k":
			if m.inDiff {
				m.scrollDiff(-1)
			} else {
				m.moveChange(-1)
			}
		case "down", "j":
			if m.inDiff {
				m.scrollDiff(1)
			} else {
				m.moveChange(1)
			}
		case "pgup", "ctrl+u":
			if m.inDiff {
				m.scrollDiff(-m.paneHeight())
			} else {
				m.moveChange(-m.paneHeight())
			}
		case "pgdown", "ctrl+d", " ":
			if m.inDiff {
				m.scrollDiff(m.paneHeight())
			} else {
				m.moveChange(m.paneHeight())
			}
		case "home", "g":
			m.moveChange(-len(m.changes))
		case "end", "G":
			m.moveChange(len(m.changes))
		}
	}
	return m, nil
}

func (m blameModel) lineKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "esc", "L":
		m.lineMode = false
	case "up", "k":
		m.moveLine(-1)
	case "down", "j":
		m.moveLine(1)
	case "pgup", "ctrl+u":
		m.moveLine(-m.paneHeight())
	case "pgdown", "ctrl+d", " ":
		m.moveLine(m.paneHeight())
	case "home", "g":
		m.moveLine(-len(m.lines))
	case "end", "G":
		m.moveLine(len(m.lines))
	case "enter":
		// Jump to the change that wrote this line.
		hash := m.lines[m.lineSel].Hash
		for i, c := range m.changes {
			if c.Hash == hash {
				m.lineMode, m.inDiff = false, false
				m.moveChange(i - m.sel)
				return m, nil
			}
		}
		m.note = "that line comes from before this file's history starts"
	}
	return m, nil
}

func (m *blameModel) moveChange(by int) {
	m.sel = max(0, min(len(m.changes)-1, m.sel+by))
	m.diffTop = 0
	h := m.paneHeight()
	if m.sel < m.listTop {
		m.listTop = m.sel
	}
	if m.sel >= m.listTop+h {
		m.listTop = m.sel - h + 1
	}
}

func (m *blameModel) moveLine(by int) {
	if len(m.lines) == 0 {
		return
	}
	m.lineSel = max(0, min(len(m.lines)-1, m.lineSel+by))
	h := m.paneHeight()
	if m.lineSel < m.lineTop {
		m.lineTop = m.lineSel
	}
	if m.lineSel >= m.lineTop+h {
		m.lineTop = m.lineSel - h + 1
	}
}

// openLines switches to the line-by-line view, loading it the first time.
func (m *blameModel) openLines() {
	if m.lines == nil {
		lines, err := fileLines(m.file)
		if err != nil || len(lines) == 0 {
			m.note = "can't show who wrote each line: " + m.file + " isn't in the latest commit"
			return
		}
		m.lines = lines
	}
	m.lineMode = true
}

func (m *blameModel) scrollDiff(by int) {
	lines := m.changeLines(m.changes[m.sel])
	m.diffTop = max(0, min(m.diffTop+by, len(lines)-m.paneHeight()))
}

// changeLines is the change panel for a commit: its message and who made
// it, then what it changed in this file.
func (m *blameModel) changeLines(c blameChange) []string {
	if lines, ok := m.diffs[c.Hash]; ok {
		return lines
	}
	lines := []string{m.st.title.Render(plainSafe(c.Subject)), m.st.dim.Render(plainSafe(c.Author) + " · " + c.Age + " · " + c.Short)}
	if c.Path != m.file {
		lines = append(lines, m.st.dim.Render("(the file was called "+plainSafe(c.Path)+" then)"))
	}
	// -M follows a rename made in this very commit.
	patch, _ := gitRaw(".", "show", "--color=always", "-M", "--format=", c.Hash, "--", c.Path, m.previousPath(c))
	body, _ := tidyDiff(strings.Split(strings.TrimRight(patch, "\n"), "\n"), m.st.file, m.st.dim)
	lines = append(lines, body...)
	m.diffs[c.Hash] = lines
	return lines
}

// previousPath is the file's name in the change before c, so a rename shows
// as one change rather than a new file.
func (m *blameModel) previousPath(c blameChange) string {
	for i, x := range m.changes {
		if x.Hash == c.Hash && i+1 < len(m.changes) {
			return m.changes[i+1].Path
		}
	}
	return c.Path
}

func (m blameModel) View() string {
	header := ansi.Truncate(m.st.header.Render(" mitt blame "+plainSafe(m.file))+m.st.dim.Render(" · "+plainSafe(m.summary)), m.width, "…")
	h := m.paneHeight()
	var body, footer string
	if m.lineMode {
		body = box(m.st.focused, m.st.title, "Who wrote each line", m.lineRows(m.width-2), m.width, h+2)
		footer = " ↑↓ move · Enter see that change · L or Esc back to the changes · q quit"
	} else {
		lw := m.leftWidth()
		var list []string
		for i := m.listTop; i < min(len(m.changes), m.listTop+h); i++ {
			list = append(list, m.changeRow(i, lw-2))
		}
		// A new slice: changeLines is cached, and indenting it in place
		// shifted the text one more column on every redraw.
		var lines []string
		all := m.changeLines(m.changes[m.sel])
		for _, l := range all[min(m.diffTop, len(all)):] {
			lines = append(lines, " "+l)
		}
		lb, rb := m.st.focused, m.st.border
		if m.inDiff {
			lb, rb = rb, lb
		}
		body = lipgloss.JoinHorizontal(lipgloss.Top,
			box(lb, m.st.title, "Changes", list, lw, h+2),
			box(rb, m.st.title, "What changed", lines, m.width-lw, h+2))
		footer = " ↑↓ changes · → read the change · L who wrote each line · q quit"
		if m.inDiff {
			footer = " ↑↓ scroll · ← back to the changes · L who wrote each line · q quit"
		}
	}
	if m.note != "" {
		footer = " " + m.note
	}
	return header + "\n" + body + "\n" + m.st.dim.Render(ansi.Truncate(footer, m.width, "…"))
}

// changeRow shows a change: its message, and who made it when on the right.
// When the panel is narrow, the message keeps at least half of it: the
// author goes first, then the age gets short (3h).
func (m blameModel) changeRow(i, w int) string {
	c := m.changes[i]
	author, sep, age := plainSafe(c.Author), " · ", c.Age
	if ansi.StringWidth(author+sep+age) > w/2 {
		author, sep = "", ""
	}
	if ansi.StringWidth(age) > w/2 && c.ShortAge != "" {
		age = c.ShortAge
	}
	right := author + sep + age
	text := ansi.Truncate(" "+plainSafe(c.Subject), max(1, w-ansi.StringWidth(right)-2), "…")
	gap := strings.Repeat(" ", max(1, w-ansi.StringWidth(text)-ansi.StringWidth(right)-1))
	if i == m.sel {
		return m.st.selected.Render(text + gap + right + " ")
	}
	return text + gap + m.authorStyle(c.Author).Render(author) + m.st.dim.Render(sep+age)
}

// lineRows draws the file line by line. Who wrote a line is shown on the
// first line of each run from the same commit.
func (m *blameModel) lineRows(w int) []string {
	h := m.paneHeight()
	var rows []string
	num := len(fmt.Sprint(len(m.lines)))
	for i := m.lineTop; i < min(len(m.lines), m.lineTop+h); i++ {
		l := m.lines[i]
		author, rest := pad("", 15), pad("", 31)
		if i == m.lineTop || m.lines[i-1].Hash != l.Hash {
			author = pad(ansi.Truncate(plainSafe(l.Author), 14, "…"), 15)
			rest = pad(ansi.Truncate(fmt.Sprintf("%4s  %s", l.Age, ansi.Truncate(plainSafe(l.Subject), 24, "…")), 30, ""), 31)
		}
		code := fmt.Sprintf("%*d  %s", num, i+1, plainSafe(l.Text))
		if i == m.lineSel {
			text := ansi.Truncate(" "+author+rest+"│ "+code, w, "…")
			rows = append(rows, m.st.selected.Render(pad(text, w)))
			continue
		}
		styled := " " + m.authorStyle(l.Author).Render(author) + m.st.dim.Render(rest+"│ ") + code
		rows = append(rows, ansi.Truncate(styled, w, "…"))
	}
	return rows
}

// authorStyle gives each person their own colour.
func (m *blameModel) authorStyle(author string) lipgloss.Style {
	c, ok := m.authorColor[author]
	if !ok {
		c = len(m.authorColor)
		m.authorColor[author] = c
	}
	return m.st.authors[c%len(m.st.authors)]
}
