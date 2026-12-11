package main

import (
	"fmt"
	"os"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// The history view: a full-screen commit graph of every local branch with
// the selected commit's details beside it, used by mitt tree to pick where to go.

// laneColors are the ANSI colours graph lanes cycle through.
var laneColors = []string{"4", "2", "5", "3", "6", "1"}

type historyStyles struct {
	header, footer, dim, selected, border, focused, title, file, mark lipgloss.Style
	lanes                                                             []lipgloss.Style // one per branch colour
}

type historyModel struct {
	rows          []graphRow
	commits       []int // indices into rows of the commit lines
	sel           int   // selected commit, as an index into commits
	offset        int   // first row shown
	width, height int
	views         map[string]*commitView // loaded commit details by hash
	inDiff        bool                   // focus is on the commit panel
	diffTop       int                    // first line shown in the commit panel
	searching     bool
	query, last   string // search being typed, last search run
	note          string // one-off message in the footer
	where         string // "On main" or "On old commit …"
	chosen        *graphCommit
	pick          *commitPick // set when marking commits for mitt cc
	st            historyStyles
}

// commitPick is the history view's mode for marking commits next to each
// other on one branch's own line (mitt cc).
type commitPick struct {
	branch string
	line   map[string]int // the branch's own commits by position, newest 0
	marked map[string]bool
	done   []string // the marked commits, newest first, once confirmed
}

// pickFromHistory opens the history view on the terminal (even when stdout
// is captured, as with Tab completion) and returns the commit chosen with
// Enter, or nil if the user quit.
func pickFromHistory() (*graphCommit, error) {
	m, err := runHistory(nil)
	return m.chosen, err
}

// pickCommitsFromHistory opens the history view for marking commits next to
// each other on branch's own line (line: its commits, newest first) and
// returns the marked ones, newest first, or nothing if the user quit.
func pickCommitsFromHistory(branch string, line []string) ([]string, error) {
	pick := &commitPick{branch: branch, line: map[string]int{}, marked: map[string]bool{}}
	for i, h := range line {
		pick.line[h] = i
	}
	m, err := runHistory(pick)
	return m.pick.done, err
}

// runHistory runs the history view full screen until the user leaves it.
func runHistory(pick *commitPick) (historyModel, error) {
	rows, err := loadGraph()
	if err != nil {
		return historyModel{}, err
	}
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return historyModel{}, fmt.Errorf("the history view needs a terminal: %w", err)
	}
	defer tty.Close()

	where := "On old commit " + describeHead()
	if cur, _ := gitOutput(".", "branch", "--show-current"); cur != "" {
		where = "On " + cur
	}
	r := lipgloss.NewRenderer(tty)
	// mitt's colours don't depend on the background, so skip asking the
	// terminal for it (which stalls in terminals that don't answer).
	r.SetHasDarkBackground(true)
	m := newHistoryModel(rows, r, where)
	m.pick = pick
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion(),
		tea.WithInput(tty), tea.WithOutput(tty))
	final, err := p.Run()
	if err != nil {
		return historyModel{}, err
	}
	return final.(historyModel), nil
}

func newHistoryModel(rows []graphRow, r *lipgloss.Renderer, where string) historyModel {
	m := historyModel{rows: rows, views: map[string]*commitView{}, where: where, width: 80, height: 24}
	for i, row := range rows {
		if row.Commit != nil {
			if row.Commit.IsHead {
				m.sel = len(m.commits)
			}
			m.commits = append(m.commits, i)
		}
	}
	m.st = historyStyles{
		header:   r.NewStyle().Bold(true),
		footer:   r.NewStyle().Faint(true),
		dim:      r.NewStyle().Faint(true),
		selected: r.NewStyle().Reverse(true),
		border:   r.NewStyle().Foreground(lipgloss.Color("8")),
		focused:  r.NewStyle().Foreground(lipgloss.Color("6")),
		title:    r.NewStyle().Bold(true),
		file:     r.NewStyle().Bold(true).Foreground(lipgloss.Color("3")),
		mark:     r.NewStyle().Bold(true).Foreground(lipgloss.Color("2")),
	}
	for _, c := range laneColors {
		m.st.lanes = append(m.st.lanes, r.NewStyle().Foreground(lipgloss.Color(c)))
	}
	return m
}

func (m historyModel) Init() tea.Cmd { return nil }

func (m historyModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height

	case tea.MouseMsg:
		if msg.Action != tea.MouseActionPress {
			break
		}
		overDiff := msg.X >= m.leftWidth()
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			if overDiff {
				m.scrollDiff(-3)
			} else {
				m.move(-3)
			}
		case tea.MouseButtonWheelDown:
			if overDiff {
				m.scrollDiff(3)
			} else {
				m.move(3)
			}
		case tea.MouseButtonLeft:
			// Rows start below the header line and the pane's top border.
			if msg.X < m.leftWidth() {
				m.selectRow(m.offset + msg.Y - 2)
			}
		}

	case tea.KeyMsg:
		m.note = ""
		if m.searching {
			switch msg.Type {
			case tea.KeyEnter:
				m.searching, m.last = false, m.query
				m.find(1, true)
			case tea.KeyEsc:
				m.searching = false
			case tea.KeyBackspace:
				if r := []rune(m.query); len(r) > 0 {
					m.query = string(r[:len(r)-1])
				}
			case tea.KeySpace:
				m.query += " "
			case tea.KeyRunes:
				m.query += string(msg.Runes)
			}
			return m, nil
		}
		if m.inDiff {
			switch msg.String() {
			case "q", "ctrl+c":
				return m, tea.Quit
			case "left", "h", "esc":
				m.inDiff = false
			case "up", "k":
				m.scrollDiff(-1)
			case "down", "j":
				m.scrollDiff(1)
			case "pgup", "ctrl+u":
				m.scrollDiff(-m.listHeight())
			case "pgdown", "ctrl+d", " ":
				m.scrollDiff(m.listHeight())
			case "home", "g":
				m.diffTop = 0
			case "end", "G":
				m.scrollDiff(1 << 30)
			case "]":
				m.jumpToFile(1)
			case "[":
				m.jumpToFile(-1)
			case "enter":
				return m.enter()
			}
			return m, nil
		}
		before := m.sel
		switch msg.String() {
		case "q", "esc", "ctrl+c":
			return m, tea.Quit
		case "right", "l":
			m.inDiff = true
		case "enter":
			return m.enter()
		case " ":
			m.toggleMark()
		case "up", "k":
			m.move(-1)
		case "down", "j":
			m.move(1)
		case "pgup", "ctrl+u":
			m.move(-m.listHeight())
		case "pgdown", "ctrl+d":
			m.move(m.listHeight())
		case "home", "g":
			m.sel = 0
		case "end", "G":
			m.sel = len(m.commits) - 1
		case "tab":
			m.jumpToBranch(1)
		case "shift+tab":
			m.jumpToBranch(-1)
		case "/":
			m.searching, m.query = true, ""
		case "n":
			m.find(1, false)
		case "N":
			m.find(-1, false)
		}
		if m.sel != before {
			m.diffTop = 0
		}
	}
	m.scrollToSelection()
	return m, nil
}

// scrollDiff scrolls the commit panel, keeping it within its content. It
// can scroll as far as putting the last file's header at the top.
func (m *historyModel) scrollDiff(by int) {
	lines, files := m.view(m.current()).lines(m.diffWidth())
	bottom := len(lines) - m.listHeight()
	if len(files) > 0 {
		bottom = max(bottom, files[len(files)-1])
	}
	m.diffTop = max(0, min(m.diffTop+by, bottom))
}

// jumpToFile scrolls the commit panel to the next (1) or previous (-1) file.
func (m *historyModel) jumpToFile(dir int) {
	_, files := m.view(m.current()).lines(m.diffWidth())
	if dir > 0 {
		for _, f := range files {
			if f > m.diffTop {
				m.scrollDiff(f - m.diffTop)
				return
			}
		}
		return
	}
	for i := len(files) - 1; i >= 0; i-- {
		if files[i] < m.diffTop {
			m.diffTop = files[i]
			return
		}
	}
	m.diffTop = 0
}

func (m *historyModel) current() *graphCommit { return m.rows[m.commits[m.sel]].Commit }

// enter chooses the selected commit, or when marking commits, checks the
// marks and finishes.
func (m historyModel) enter() (tea.Model, tea.Cmd) {
	if m.pick == nil {
		m.chosen = m.current()
		return m, tea.Quit
	}
	var at []int
	for h := range m.pick.marked {
		at = append(at, m.pick.line[h])
	}
	sort.Ints(at)
	switch {
	case len(at) < 2:
		m.note = "mark at least 2 commits to combine (Space marks the selected one)"
	case at[len(at)-1]-at[0]+1 != len(at):
		m.note = "the marked commits must be next to each other, with nothing in between"
	default:
		line := make([]string, len(m.pick.line))
		for h, i := range m.pick.line {
			line[i] = h
		}
		m.pick.done = line[at[0] : at[len(at)-1]+1]
		return m, tea.Quit
	}
	return m, nil
}

// toggleMark marks or unmarks the selected commit when marking commits.
func (m *historyModel) toggleMark() {
	if m.pick == nil {
		return
	}
	h := m.current().Hash
	switch {
	case m.pick.marked[h]:
		delete(m.pick.marked, h)
	case !m.onLine(h):
		m.note = "only commits on " + m.pick.branch + "'s own line can be combined"
	default:
		m.pick.marked[h] = true
	}
}

func (m *historyModel) onLine(hash string) bool {
	_, ok := m.pick.line[hash]
	return ok
}

func (m *historyModel) move(by int) {
	m.sel = max(0, min(len(m.commits)-1, m.sel+by))
}

// selectRow selects the commit on a clicked row (or the next one below a
// connector line).
func (m *historyModel) selectRow(row int) {
	for i, r := range m.commits {
		if r >= row {
			m.sel = i
			return
		}
	}
}

// jumpToBranch moves to the next (dir 1) or previous (-1) branch tip.
func (m *historyModel) jumpToBranch(dir int) {
	for step := 1; step < len(m.commits); step++ {
		i := (m.sel + dir*step + len(m.commits)) % len(m.commits)
		if len(m.rows[m.commits[i]].Commit.Branches) > 0 {
			m.sel = i
			return
		}
	}
}

// find moves to the next commit whose message or branch matches the last
// search, wrapping around.
func (m *historyModel) find(dir int, includeCurrent bool) {
	if m.last == "" {
		return
	}
	q := strings.ToLower(m.last)
	start := 1
	if includeCurrent {
		start = 0
	}
	for step := start; step <= len(m.commits); step++ {
		i := ((m.sel+dir*step)%len(m.commits) + len(m.commits)) % len(m.commits)
		c := m.rows[m.commits[i]].Commit
		if strings.Contains(strings.ToLower(c.Subject+" "+strings.Join(c.Branches, " ")), q) {
			m.sel = i
			return
		}
	}
	m.note = fmt.Sprintf("no commit matches %q", m.last)
}

func (m *historyModel) listHeight() int { return max(1, m.height-4) }

// leftWidth is the commit list's width; the commit panel widens while focused.
func (m *historyModel) leftWidth() int {
	if m.inDiff {
		return max(20, m.width*35/100)
	}
	return max(20, m.width*55/100)
}

// diffWidth is the usable width inside the commit panel.
func (m *historyModel) diffWidth() int { return max(10, m.width-m.leftWidth()-4) }

func (m *historyModel) scrollToSelection() {
	row := m.commits[m.sel]
	if row < m.offset {
		m.offset = row
	}
	if h := m.listHeight(); row >= m.offset+h {
		m.offset = row - h + 1
	}
}

func (m historyModel) View() string {
	lw := m.leftWidth()
	rw := m.width - lw
	h := m.listHeight()

	header := m.st.header.Render(" mitt history") + m.st.dim.Render(" · "+m.where)
	if m.pick != nil {
		header = m.st.header.Render(" mitt cc") + m.st.dim.Render(" · combine commits on "+m.pick.branch+" · ") +
			m.st.mark.Render(fmt.Sprintf("%d marked", len(m.pick.marked)))
	}

	var list []string
	for i := m.offset; i < min(len(m.rows), m.offset+h); i++ {
		list = append(list, m.renderRow(i, lw-2))
	}
	left := m.box("History", list, lw, h+2, !m.inDiff)
	lines, _ := m.view(m.current()).lines(m.diffWidth())
	lines = lines[min(m.diffTop, len(lines)):]
	for i := range lines {
		lines[i] = " " + lines[i]
	}
	right := m.box("Commit", lines, rw, h+2, m.inDiff)

	footer := " ↑↓ move · → see changes · Tab next branch · / search · n next · Enter go there · q quit"
	if m.inDiff {
		footer = " ↑↓ scroll · ] [ next/previous file · ← back to commits · Enter go there · q quit"
	}
	if m.pick != nil {
		footer = " Space mark · ↑↓ move · → see changes · / search · Enter combine the marked commits · q cancel"
	}
	if m.searching {
		footer = " /" + m.query + "█"
	} else if m.note != "" {
		footer = " " + m.note
	}
	return header + "\n" + lipgloss.JoinHorizontal(lipgloss.Top, left, right) + "\n" +
		m.st.footer.Render(ansi.Truncate(footer, m.width, "…"))
}

// renderRow draws one graph line w columns wide: lanes, branch labels, the
// message, and the age on the right.
func (m historyModel) renderRow(i, w int) string {
	row := m.rows[i]
	selected := row.Commit != nil && i == m.commits[m.sel]

	var graph, plainGraph strings.Builder
	for _, c := range row.Cells {
		plainGraph.WriteRune(c.Ch)
		graph.WriteString(m.branchStyle(c.Color).Render(string(c.Ch)))
	}
	if row.Commit == nil {
		line := " " + graph.String()
		if len(row.Starts) > 0 {
			// Where branches started: their names in their own colours.
			var names []string
			for i, b := range row.Starts {
				names = append(names, m.branchStyle(row.StartColors[i]).Render(b))
			}
			line += "  " + strings.Join(names, m.st.dim.Render(", ")) + m.st.dim.Render(" started here")
		}
		return ansi.Truncate(line, w, "…")
	}

	c := row.Commit
	var labels, plainLabels string
	if m.pick != nil && m.pick.marked[c.Hash] {
		labels, plainLabels = m.st.mark.Render("✓ "), "✓ "
	}
	for i, b := range c.Branches {
		labels += m.branchStyle(c.BranchColors[i]).Bold(true).Render("["+b+"]") + " "
		plainLabels += "[" + b + "] "
	}
	subject := c.Subject
	if m.pick != nil && !m.onLine(c.Hash) {
		subject = m.st.dim.Render(subject) // can't be combined: not on the branch's line
	}
	age := c.Age
	if selected {
		text := " " + plainGraph.String() + " " + plainLabels + c.Subject
		text = ansi.Truncate(text, w-len(age)-2, "…")
		pad := strings.Repeat(" ", max(0, w-ansi.StringWidth(text)-len(age)-1))
		return m.st.selected.Render(text + pad + age + " ")
	}
	text := " " + graph.String() + " " + labels + subject
	text = ansi.Truncate(text, w-len(age)-2, "…")
	pad := strings.Repeat(" ", max(0, w-ansi.StringWidth(text)-len(age)-1))
	return text + pad + m.st.dim.Render(age)
}

// branchStyle is the style for a branch colour (-1: no branch, drawn dim).
func (m historyModel) branchStyle(color int) lipgloss.Style {
	if color < 0 {
		return m.st.dim
	}
	return m.st.lanes[color%len(m.st.lanes)]
}

// commitView is a commit's details for the commit panel: its message, then
// the changed files and their diffs.
type commitView struct {
	message string   // subject, body, author and date (wrapped when shown)
	body    []string // file summary and diff lines (cut, not wrapped)
	files   []int    // where each file's diff starts in body
}

// view loads (once) the details of commit c.
func (m historyModel) view(c *graphCommit) *commitView {
	if v, ok := m.views[c.Hash]; ok {
		return v
	}
	v := &commitView{}
	v.message, _ = gitOutput(".", "show", "-s", "--color=always", "--date=format:%d %b %Y, %H:%M",
		"--format=%C(bold)%s%C(reset)%n%+b%n%C(dim)%an · %ar%n%ad · %h%C(reset)", c.Hash)
	// Raw output: the file summary's lines start with a space.
	patch, _ := gitRaw(".", "show", "--color=always", "--stat", "--patch", "--format=", c.Hash)
	v.body, v.files = tidyDiff(strings.Split(strings.TrimRight(patch, "\n"), "\n"), m.st.file, m.st.dim)
	m.views[c.Hash] = v
	return v
}

// lines returns the panel's lines for width w, and where each file starts.
func (v *commitView) lines(w int) ([]string, []int) {
	var out []string
	for _, l := range strings.Split(v.message, "\n") {
		out = append(out, strings.Split(ansi.Wrap(l, w, ""), "\n")...)
	}
	out = append(out, "")
	files := make([]int, len(v.files))
	for i, f := range v.files {
		files[i] = len(out) + f
	}
	return append(out, v.body...), files
}

// maxDiffLines caps how much of a huge commit's diff is shown.
const maxDiffLines = 5000

// tidyDiff replaces git's four-line file headers ("diff --git", "index",
// "---", "+++") with one line naming the file, and returns where each file
// starts.
func tidyDiff(lines []string, fileStyle, dim lipgloss.Style) ([]string, []int) {
	var out []string
	var files []int
	header := -1 // index in out of the current file's header line, while in it
	name, note := "", ""
	setHeader := func() {
		if header >= 0 {
			out[header] = fileStyle.Render("▍ "+name) + dim.Render(note)
		}
	}
	for _, line := range lines {
		plain := ansi.Strip(line)
		switch {
		case strings.HasPrefix(plain, "diff --git ") || strings.HasPrefix(plain, "diff --cc "):
			if len(out) >= maxDiffLines {
				out = append(out, dim.Render("… diff cut here, it's too long to show"))
				return out, files
			}
			name, note = diffName(plain), ""
			out = append(out, "")
			header = len(out)
			files = append(files, header)
			out = append(out, "")
			setHeader()
		case header >= 0 && strings.HasPrefix(plain, "new file"):
			note = "  new file"
			setHeader()
		case header >= 0 && strings.HasPrefix(plain, "deleted file"):
			note = "  deleted"
			setHeader()
		case header >= 0 && strings.HasPrefix(plain, "rename from "):
			note = "  renamed from " + strings.TrimPrefix(plain, "rename from ")
			setHeader()
		case header >= 0 && strings.HasPrefix(plain, "Binary files"):
			note = "  binary file"
			setHeader()
		case header >= 0 && (strings.HasPrefix(plain, "index ") || strings.HasPrefix(plain, "--- ") ||
			strings.HasPrefix(plain, "+++ ") || strings.HasPrefix(plain, "similarity ") ||
			strings.HasPrefix(plain, "rename to ") || strings.HasPrefix(plain, "old mode") ||
			strings.HasPrefix(plain, "new mode")):
			// part of git's file header, summarised in the header line
		default:
			if strings.HasPrefix(plain, "@@") {
				header = -1
			}
			out = append(out, line)
		}
	}
	return out, files
}

// diffName gets the file name from a "diff --git a/x b/y" or "diff --cc x" line.
func diffName(line string) string {
	if name, ok := strings.CutPrefix(line, "diff --cc "); ok {
		return name
	}
	if i := strings.Index(line, " b/"); i >= 0 {
		return line[i+3:]
	}
	return strings.TrimPrefix(line, "diff --git ")
}

// box draws lines inside a rounded border w wide and h tall, with a title.
// The focused pane gets a coloured border.
func (m historyModel) box(title string, lines []string, w, h int, focused bool) string {
	inner := w - 2
	b := m.st.border
	if focused {
		b = m.st.focused
	}
	top := b.Render("╭─ ") + m.st.title.Render(title) + b.Render(" "+strings.Repeat("─", max(0, inner-len(title)-3))+"╮")
	out := []string{top}
	for i := 0; i < h-2; i++ {
		l := ""
		if i < len(lines) {
			l = ansi.Truncate(lines[i], inner, "…")
		}
		out = append(out, b.Render("│")+l+strings.Repeat(" ", max(0, inner-ansi.StringWidth(l)))+b.Render("│"))
	}
	out = append(out, b.Render("╰"+strings.Repeat("─", inner)+"╯"))
	return strings.Join(out, "\n")
}
