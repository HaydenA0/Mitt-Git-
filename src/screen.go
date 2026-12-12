package main

import (
	"os"
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
)

// Text from files and commits is drawn in the full-screen views, and
// anything the terminal treats differently from how mitt measures it breaks
// the layout: control characters move the cursor (a form feed or vertical
// tab starts a new line), escape codes in a file can clear the screen, and
// emoji built from several characters are drawn wider or narrower than mitt
// counts them, pushing the panel borders out of line. So text is made safe
// before it's measured.

// runFullScreen runs a full-screen view on tty with line wrapping off: if a
// line is ever wider than mitt measured, the terminal cuts it at the edge
// instead of wrapping it onto the next line and scrolling the whole screen.
func runFullScreen(tty *os.File, m tea.Model, opts ...tea.ProgramOption) (tea.Model, error) {
	tty.WriteString("\x1b[?7l")
	defer tty.WriteString("\x1b[?7h")
	opts = append([]tea.ProgramOption{tea.WithAltScreen(), tea.WithInput(tty), tea.WithOutput(tty)}, opts...)
	return tea.NewProgram(m, opts...).Run()
}

// plainSafe makes raw text (a line of a file, a commit message) safe to
// draw: tabs become spaces, carriage returns go, other control characters
// show as ^X (as in less), and the joiners and modifiers inside emoji are
// dropped, so each emoji is measured the way terminals draw it.
func plainSafe(s string) string {
	if isPlain(s) {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		writeSafe(&b, r)
	}
	return b.String()
}

// screenSafe is plainSafe for a line that's already styled: the colour
// codes stay, any other escape code (say, one inside a file shown in a diff)
// is dropped.
func screenSafe(s string) string {
	if isPlain(s) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] != 0x1b {
			r, n := utf8.DecodeRuneInString(s[i:])
			writeSafe(&b, r)
			i += n
			continue
		}
		end := escapeEnd(s, i)
		if seq := s[i:end]; len(seq) > 2 && seq[1] == '[' && seq[len(seq)-1] == 'm' && !strings.ContainsAny(seq[2:len(seq)-1], " !\"#$%&'()*+,-./") {
			b.WriteString(seq) // a colour
		}
		i = end
	}
	return b.String()
}

// escapeEnd returns where the escape code starting at s[i] ends.
func escapeEnd(s string, i int) int {
	if i+1 >= len(s) {
		return len(s)
	}
	switch s[i+1] {
	case '[': // CSI: parameters, intermediates, then a final byte
		j := i + 2
		for j < len(s) && s[j] >= 0x20 && s[j] <= 0x3f {
			j++
		}
		if j < len(s) && s[j] >= 0x40 && s[j] <= 0x7e {
			return j + 1
		}
		return j
	case ']', 'P', 'X', '^', '_': // strings, ended by BEL or ESC \
		for j := i + 2; j < len(s); j++ {
			if s[j] == 0x07 {
				return j + 1
			}
			if s[j] == 0x1b {
				if j+1 < len(s) && s[j+1] == '\\' {
					return j + 2
				}
				return j
			}
		}
		return len(s)
	}
	j := i + 1 // others: intermediates, then a final byte (ESC ( B)
	for j < len(s) && s[j] >= 0x20 && s[j] <= 0x2f {
		j++
	}
	if j < len(s) && s[j] >= 0x30 && s[j] <= 0x7e {
		return j + 1
	}
	return j
}

// isPlain reports whether s is printable ASCII, with nothing to change.
func isPlain(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c < 0x20 || c >= 0x7f {
			return false
		}
	}
	return true
}

func writeSafe(b *strings.Builder, r rune) {
	switch {
	case r == '\t':
		b.WriteString("    ")
	case r == '\r':
	case r < 0x20:
		b.WriteByte('^')
		b.WriteByte(byte(r) + 64)
	case r == 0x7f:
		b.WriteString("^?")
	case r >= 0x80 && r <= 0x9f:
		b.WriteRune(utf8.RuneError)
	case r == 0xad, // soft hyphen
		r >= 0x200b && r <= 0x200f,   // zero-width space, joiners, direction marks
		r >= 0x202a && r <= 0x202e,   // direction overrides
		r >= 0x2060 && r <= 0x206f,   // word joiner, invisible operators, isolates
		r >= 0xfe00 && r <= 0xfe0f,   // variation selectors (text or emoji style)
		r == 0xfeff,                  // byte order mark
		r >= 0x1f3fb && r <= 0x1f3ff, // skin tones
		r >= 0xe0000 && r <= 0xe007f: // tags
	case r >= 0x1f1e6 && r <= 0x1f1ff: // flag letters: drawn as 1 or 2 columns, so plain letters
		b.WriteRune('A' + r - 0x1f1e6)
	default:
		b.WriteRune(r)
	}
}
