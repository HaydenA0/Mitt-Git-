package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// The merge panel: files with conflicts on the left, the selected conflict
// on the right with both branches' versions side by side.

type mergeResult struct {
	finished bool
	message  string
}

type mergeInput int

const (
	inputNone mergeInput = iota
	inputComment
	inputMessage
	inputConfirmPartial
)

type mergeStyles struct {
	header, dim, selected, border, title, file, chosen, faded, open, ok lipgloss.Style
}

type mergeModel struct {
	plan          *mergePlan
	file, block   int // selected file, and conflict within it
	scroll        int // first line shown in the conflict pane
	width, height int
	input         mergeInput
	text          string // what's being typed for a comment or message
	note          string // one-off message in the footer
	result        mergeResult
	editing       *mergeBlock
	editPath      string
	editOriginal  string // what the file held before editing, to spot a cancel
	st            mergeStyles
}

type editorDoneMsg struct{ err error }

// mergePanel is how decisions are asked for (tests swap it out).
var mergePanel = runMergePanel

// runMergePanel opens the merge panel full screen and returns once the user
// finishes or quits.
func runMergePanel(p *mergePlan) (mergeResult, error) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return mergeResult{}, fmt.Errorf("%s conflicts need the merge panel, which needs a terminal", plural(p.conflicts(), "conflict"))
	}
	defer tty.Close()
	r := lipgloss.NewRenderer(tty)
	r.SetHasDarkBackground(true)
	m := newMergeModel(p, r)
	final, err := tea.NewProgram(m, tea.WithAltScreen(), tea.WithInput(tty), tea.WithOutput(tty)).Run()
	if err != nil {
		return mergeResult{}, err
	}
	return final.(mergeModel).result, nil
}

func newMergeModel(p *mergePlan, r *lipgloss.Renderer) mergeModel {
	m := mergeModel{plan: p, width: 100, height: 30}
	m.st = mergeStyles{
		header:   r.NewStyle().Bold(true),
		dim:      r.NewStyle().Faint(true),
		selected: r.NewStyle().Reverse(true),
		border:   r.NewStyle().Foreground(lipgloss.Color("8")),
		title:    r.NewStyle().Bold(true),
		file:     r.NewStyle().Bold(true).Foreground(lipgloss.Color("3")),
		chosen:   r.NewStyle().Foreground(lipgloss.Color("2")),
		faded:    r.NewStyle().Faint(true).Strikethrough(true),
		open:     r.NewStyle().Foreground(lipgloss.Color("3")),
		ok:       r.NewStyle().Foreground(lipgloss.Color("2")).Bold(true),
	}
	m.jumpToUndecided(true)
	return m
}

func (m mergeModel) Init() tea.Cmd { return nil }

func (m *mergeModel) current() (*mergeFile, *mergeBlock) {
	f := m.plan.Files[m.file]
	return f, f.blocks()[m.block]
}

func (m mergeModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case editorDoneMsg:
		m.finishEdit(msg.err)
		return m, nil
	case tea.KeyMsg:
		if m.input != inputNone {
			return m.typing(msg)
		}
		m.note = ""
		f, b := m.current()
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "up", "k":
			m.selectFile(m.file - 1)
		case "down", "j":
			m.selectFile(m.file + 1)
		case "]":
			m.step(1)
		case "[":
			m.step(-1)
		case "n":
			m.jumpToUndecided(false)
		case "left", "h":
			m.decide(b, takeYours)
		case "right", "l":
			m.decide(b, takeTheirs)
		case "b":
			if f.Whole {
				m.note = "both isn't possible here: pick one version of the file"
			} else {
				m.decide(b, takeBoth)
			}
		case "u":
			b.Choice = undecided
			m.save()
		case "e":
			if f.Whole {
				m.note = "this file can't be edited: pick one version (← or →)"
				break
			}
			return m, m.edit(f, b)
		case "c":
			m.input, m.text = inputComment, b.Comment
		case "pgup", "ctrl+u":
			m.scroll = max(0, m.scroll-m.paneHeight()/2)
		case "pgdown", "ctrl+d":
			m.scroll += m.paneHeight() / 2
		case "F":
			switch n := m.plan.undecided(); {
			case m.plan.Restore && n > 0:
				m.note = fmt.Sprintf("decide every clash first (%s left), or q to keep your work set aside, untouched", plural(n, "clash"))
			case m.plan.Restore:
				m.result = mergeResult{finished: true}
				return m, tea.Quit
			case n > 0:
				m.input = inputConfirmPartial
			default:
				m.input, m.text = inputMessage, ""
			}
		}
	}
	return m, nil
}

// typing handles keys while a comment, commit message or confirmation is
// being entered in the footer.
func (m mergeModel) typing(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.input == inputConfirmPartial {
		switch msg.String() {
		case "y", "Y":
			m.input, m.text = inputMessage, ""
		default:
			m.input = inputNone
		}
		return m, nil
	}
	switch msg.Type {
	case tea.KeyEsc:
		m.input = inputNone
	case tea.KeyEnter:
		if m.input == inputComment {
			_, b := m.current()
			b.Comment = strings.TrimSpace(m.text)
			m.save()
			m.input = inputNone
			return m, nil
		}
		message := strings.TrimSpace(m.text)
		if message == "" {
			message = m.defaultMessage()
		}
		m.result = mergeResult{finished: true, message: message}
		return m, tea.Quit
	case tea.KeyBackspace:
		if r := []rune(m.text); len(r) > 0 {
			m.text = string(r[:len(r)-1])
		}
	case tea.KeySpace:
		m.text += " "
	case tea.KeyRunes:
		m.text += string(msg.Runes)
	}
	return m, nil
}

func (m *mergeModel) defaultMessage() string {
	if n := m.plan.undecided(); n > 0 {
		return fmt.Sprintf("Take part of %s into %s (%s left)", m.plan.From, m.plan.Into, plural(n, "conflict"))
	}
	return fmt.Sprintf("Merge %s into %s", m.plan.From, m.plan.Into)
}

func (m *mergeModel) save() {
	if err := m.plan.save(); err != nil {
		m.note = "couldn't save decisions: " + err.Error()
	}
}

// decide settles the current conflict and moves on to the next undecided one.
func (m *mergeModel) decide(b *mergeBlock, c choice) {
	b.Choice = c
	m.save()
	m.jumpToUndecided(false)
}

func (m *mergeModel) selectFile(i int) {
	if i >= 0 && i < len(m.plan.Files) {
		m.file, m.block, m.scroll = i, 0, 0
	}
}

// positions lists every conflict as (file, block), in order.
func (m *mergeModel) positions() [][2]int {
	var ps [][2]int
	for fi, f := range m.plan.Files {
		for bi := range f.blocks() {
			ps = append(ps, [2]int{fi, bi})
		}
	}
	return ps
}

func (m *mergeModel) here() int {
	for i, p := range m.positions() {
		if p == [2]int{m.file, m.block} {
			return i
		}
	}
	return 0
}

// step moves to the next (1) or previous (-1) conflict, across files.
func (m *mergeModel) step(dir int) {
	ps := m.positions()
	i := m.here() + dir
	if i >= 0 && i < len(ps) {
		m.file, m.block, m.scroll = ps[i][0], ps[i][1], 0
	}
}

// jumpToUndecided moves to the next undecided conflict after the current one
// (or from the current one with includeHere), wrapping around.
func (m *mergeModel) jumpToUndecided(includeHere bool) {
	ps := m.positions()
	start := 1
	if includeHere {
		start = 0
	}
	for step := start; step < len(ps)+start; step++ {
		p := ps[(m.here()+step)%len(ps)]
		if m.plan.Files[p[0]].blocks()[p[1]].Choice == undecided {
			m.file, m.block, m.scroll = p[0], p[1], 0
			return
		}
	}
	if !includeHere {
		m.note = "every conflict is decided · F to finish the merge"
	}
}

// edit opens the conflict in the user's editor, prefilled with both
// versions (or the earlier edit); what they save becomes the result.
func (m *mergeModel) edit(f *mergeFile, b *mergeBlock) tea.Cmd {
	tmp, err := os.CreateTemp("", "mitt-merge-*"+filepath.Ext(f.Path))
	if err != nil {
		m.note = "couldn't open the editor: " + err.Error()
		return nil
	}
	text := b.Edited
	if b.Choice != takeEdited {
		text = fmt.Sprintf("<<<<<<< %s (yours)\n%s=======\n%s>>>>>>> %s (theirs)\n",
			m.plan.Into, ensureNewline(b.Ours), ensureNewline(b.Theirs), m.plan.From)
	}
	text = editHelp + text
	tmp.WriteString(text)
	tmp.Close()
	m.editing, m.editPath, m.editOriginal = b, tmp.Name(), text

	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		editor = "vi"
	}
	cmd := exec.Command("sh", "-c", editor+` "$1"`, "sh", tmp.Name())
	return tea.ExecProcess(cmd, func(err error) tea.Msg { return editorDoneMsg{err} })
}

// editHelp heads the file opened by e. Lines starting with "# mitt:" are
// removed when the edit is read back, whatever language the file is in.
const editHelp = `# mitt: Turn this into the version you want, then save and quit (:wq in vim).
# mitt:  - Delete the marker lines: <<<<<<<, ======= and >>>>>>>
# mitt:  - Keep, change or delete the lines between them; what's left is used.
# mitt:  - To keep both versions, just delete the three marker lines.
# mitt: To cancel, quit without saving (:q! in vim). These "# mitt:" lines are removed for you.
`

func (m *mergeModel) finishEdit(err error) {
	defer os.Remove(m.editPath)
	b := m.editing
	m.editing = nil
	data, readErr := os.ReadFile(m.editPath)
	text := stripEditHelp(string(data))
	switch {
	case err != nil:
		m.note = "the editor failed: " + err.Error()
	case readErr != nil:
		m.note = "couldn't read the edit: " + readErr.Error()
	case string(data) == m.editOriginal:
		m.note = "edit cancelled, nothing changed"
	case hasConflictMarkers(text):
		m.note = "the edit still has <<<<<<<, ======= or >>>>>>> lines, so it wasn't used: press e and delete them"
	default:
		b.Choice, b.Edited = takeEdited, text
		m.save()
		m.jumpToUndecided(false)
		if m.note == "" {
			m.note = "edit saved"
		}
	}
}

// stripEditHelp removes the "# mitt:" instruction lines.
func stripEditHelp(s string) string {
	var keep []string
	for _, l := range strings.SplitAfter(s, "\n") {
		if !strings.HasPrefix(l, "# mitt:") {
			keep = append(keep, l)
		}
	}
	return strings.Join(keep, "")
}

func hasConflictMarkers(s string) bool {
	for _, l := range strings.Split(s, "\n") {
		if strings.HasPrefix(l, "<<<<<<< ") || strings.HasPrefix(l, ">>>>>>> ") || l == "=======" {
			return true
		}
	}
	return false
}

func ensureNewline(s string) string {
	if s != "" && !strings.HasSuffix(s, "\n") {
		return s + "\n"
	}
	return s
}

func (m *mergeModel) paneHeight() int { return max(1, m.height-4) }
func (m *mergeModel) filesWidth() int { return min(40, max(24, m.width/4)) }

func (m mergeModel) View() string {
	p := m.plan
	left := p.undecided()
	header := m.st.header.Render(" mitt merge") + m.st.dim.Render(fmt.Sprintf(" · %s → %s · ", p.From, p.Into))
	if p.Restore {
		header = m.st.header.Render(" mitt restore") + m.st.dim.Render(fmt.Sprintf(" · your unfinished work on %s · ", p.Into))
	}
	if left > 0 {
		header += m.st.open.Render(fmt.Sprintf("%s left", plural(left, "conflict"))) + m.st.dim.Render(fmt.Sprintf(" of %d", p.conflicts()))
	} else {
		header += m.st.ok.Render("all decided")
	}
	header += m.st.dim.Render(fmt.Sprintf(" · %s merged on their own", plural(p.AutoMerged, "file")))

	fw := m.filesWidth()
	h := m.paneHeight()
	var files []string
	for i, f := range p.Files {
		files = append(files, m.fileRow(i, f, fw-2))
	}
	f, _ := m.current()
	title := fmt.Sprintf("%s · conflict %d of %d", f.Path, m.block+1, len(f.blocks()))
	lines := m.conflictLines(m.width - fw - 4)
	scroll := min(m.scroll, max(0, len(lines)-h))
	lines = lines[scroll:]

	body := lipgloss.JoinHorizontal(lipgloss.Top,
		box(m.st.border, m.st.title, "Files", files, fw, h+2),
		box(m.st.border, m.st.title, title, lines, m.width-fw, h+2))
	return header + "\n" + body + "\n" + m.footer()
}

func (m mergeModel) footer() string {
	var s string
	switch m.input {
	case inputComment:
		s = " Comment: " + m.text + "█   " + m.st.dim.Render("Enter save · Esc cancel")
	case inputMessage:
		s = " Commit message: " + m.text + "█   " + m.st.dim.Render("Enter merge (empty: "+m.defaultMessage()+") · Esc back")
	case inputConfirmPartial:
		s = m.st.open.Render(fmt.Sprintf(" %s still undecided: finish as a partial merge? They keep %s's version for now and come back next time. y/n",
			plural(m.plan.undecided(), "conflict"), m.plan.Into))
	default:
		if m.note != "" {
			s = " " + m.note
		} else {
			s = m.st.dim.Render(" ← yours · → theirs · b both · e edit · c comment · u undecided · ] [ conflicts · ↑↓ files · F finish · q quit")
		}
	}
	return ansi.Truncate(s, m.width, "…")
}

// fileRow shows a file with its progress: ✓ all decided, ◐ some, ○ none.
func (m mergeModel) fileRow(i int, f *mergeFile, w int) string {
	blocks := f.blocks()
	done := 0
	for _, b := range blocks {
		if b.Choice != undecided {
			done++
		}
	}
	icon, style := "○", m.st.open
	switch {
	case done == len(blocks):
		icon, style = "✓", m.st.chosen
	case done > 0:
		icon = "◐"
	}
	count := fmt.Sprintf("%d/%d", done, len(blocks))
	name := ansi.Truncate(f.Path, w-len(count)-5, "…")
	pad := strings.Repeat(" ", max(0, w-ansi.StringWidth(name)-len(count)-4))
	if i == m.file {
		return m.st.selected.Render(" " + icon + " " + name + pad + count + " ")
	}
	return " " + style.Render(icon) + " " + name + pad + m.st.dim.Render(count)
}

// conflictLines draws the selected conflict: a little agreed text around
// it, both versions side by side (the chosen one green, the other struck
// through), the decision and any comment.
func (m mergeModel) conflictLines(w int) []string {
	f, b := m.current()
	var out []string
	hint := "  (← yours · → theirs · b both · e edit)"
	if f.Whole {
		hint = "  (← yours · → theirs)"
	}
	decision := map[choice]string{
		undecided:  m.st.open.Render("undecided") + m.st.dim.Render(hint),
		takeYours:  m.st.chosen.Render("keep " + m.plan.Yours),
		takeTheirs: m.st.chosen.Render("take " + m.plan.Theirs),
		takeBoth:   m.st.chosen.Render("keep both: yours, then theirs"),
		takeEdited: m.st.chosen.Render("your own edit"),
	}[b.Choice]

	if f.Whole {
		out = append(out, m.st.file.Render(f.Why), "")
		describe := func(oid, mode string) string {
			if oid == "" {
				return "deleted"
			}
			if f.Why == "binary file" {
				return "binary file"
			}
			return "kept, with changes"
		}
		out = append(out,
			m.side(b, takeYours, "← "+m.plan.Yours+": "+describe(f.OursOID, f.OursMode)),
			m.side(b, takeTheirs, "→ "+m.plan.Theirs+": "+describe(f.TheirsOID, f.TheirsMode)))
	} else {
		before, after := m.context(f, b)
		for _, l := range before {
			out = append(out, m.st.dim.Render("  "+l))
		}
		col := max(10, (w-3)/2)
		ours, theirs := splitLines(b.Ours), splitLines(b.Theirs)
		out = append(out, m.st.title.Render(pad(m.plan.Yours, col))+" │ "+m.st.title.Render(m.plan.Theirs))
		for i := 0; i < max(len(ours), len(theirs), 1); i++ {
			l, r := "", ""
			if i < len(ours) {
				l = "┃ " + ours[i]
			}
			if i < len(theirs) {
				r = "┃ " + theirs[i]
			}
			l = pad(ansi.Truncate(l, col, "…"), col)
			r = ansi.Truncate(r, col, "…")
			out = append(out, m.sideText(b, takeYours, l)+m.st.dim.Render(" │ ")+m.sideText(b, takeTheirs, r))
		}
		if b.Choice == takeEdited {
			out = append(out, "", m.st.chosen.Render("Your edit:"))
			for _, l := range splitLines(b.Edited) {
				out = append(out, m.st.chosen.Render("┃ "+l))
			}
		}
		for _, l := range after {
			out = append(out, m.st.dim.Render("  "+l))
		}
	}
	out = append(out, "", "Decision: "+decision)
	if b.Comment != "" {
		out = append(out, "Comment: "+b.Comment)
	}
	return out
}

// side styles a whole-file option line by whether it's the chosen one.
func (m mergeModel) side(b *mergeBlock, c choice, text string) string {
	switch {
	case b.Choice == undecided:
		return text
	case b.Choice == c:
		return m.st.chosen.Render(text + "  ✓")
	default:
		return m.st.faded.Render(text)
	}
}

// sideText styles one side of a text conflict by the decision.
func (m mergeModel) sideText(b *mergeBlock, c choice, text string) string {
	switch b.Choice {
	case undecided:
		return text
	case c, takeBoth:
		return m.st.chosen.Render(text)
	default:
		return m.st.faded.Render(text)
	}
}

// context returns up to 3 agreed lines before and after a conflict block.
func (m mergeModel) context(f *mergeFile, b *mergeBlock) (before, after []string) {
	for i, s := range f.Segments {
		if s.Block != b {
			continue
		}
		if i > 0 && f.Segments[i-1].Block == nil {
			ls := splitLines(f.Segments[i-1].Text)
			before = ls[max(0, len(ls)-3):]
		}
		if i+1 < len(f.Segments) && f.Segments[i+1].Block == nil {
			ls := splitLines(f.Segments[i+1].Text)
			after = ls[:min(3, len(ls))]
		}
	}
	return before, after
}

func splitLines(s string) []string {
	s = strings.TrimSuffix(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(strings.ReplaceAll(s, "\t", "    "), "\n")
}

func pad(s string, w int) string {
	return s + strings.Repeat(" ", max(0, w-ansi.StringWidth(s)))
}

// screenSafe expands tabs and drops carriage returns (Windows line endings).
// A tab is one character but several columns on screen, so a line holding
// one was measured too short: it spilled past its panel, and the terminal,
// which only redraws what changed, left old text where the tab jumped over.
func screenSafe(s string) string {
	if !strings.ContainsAny(s, "\t\r") {
		return s
	}
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r", ""), "\t", "    ")
}

// box draws lines inside a rounded border w wide and h tall, with a title.
func box(border, titleStyle lipgloss.Style, title string, lines []string, w, h int) string {
	inner := w - 2
	title = ansi.Truncate(title, max(1, inner-4), "…")
	top := border.Render("╭─ ") + titleStyle.Render(title) +
		border.Render(" "+strings.Repeat("─", max(0, inner-ansi.StringWidth(title)-3))+"╮")
	out := []string{top}
	for i := 0; i < h-2; i++ {
		l := ""
		if i < len(lines) {
			l = ansi.Truncate(screenSafe(lines[i]), inner, "…")
		}
		out = append(out, border.Render("│")+l+strings.Repeat(" ", max(0, inner-ansi.StringWidth(l)))+border.Render("│"))
	}
	out = append(out, border.Render("╰"+strings.Repeat("─", inner)+"╯"))
	return strings.Join(out, "\n")
}
