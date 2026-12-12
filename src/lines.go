package main

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
)

// Committing some lines of a file: `mitt c msg -only file:10-20,42`.
//
// Line numbers are the file's lines as it is now, so they stay the same
// across several partial commits (the file itself never changes). What a
// range picks follows the changes, the way `git diff -U0` splits them:
//   - added lines: exactly the lines named;
//   - a rewrite (old lines replaced by new ones): all of it, as soon as the
//     range touches one of its new lines, since half a rewrite is never
//     what anyone means;
//   - a pure deletion, which has no line of its own: when the range covers
//     the lines on both sides of where it was (line 1 for the top of the
//     file, the last line for the end).
// `mitt diff -lines` lists every change with the range that picks it.

// lineRange is an inclusive range of line numbers, counting from 1.
type lineRange struct{ lo, hi int }

// lineSpec is a -only argument naming lines: file:10-20,42.
type lineSpec struct {
	arg    string // as typed
	path   string // relative to the current directory
	ranges []lineRange
}

// parseLineSpec reads file:ranges. ok is false when arg is a plain path (a
// file or folder, including one whose name contains ':').
func parseLineSpec(arg string) (spec lineSpec, ok bool, err error) {
	if _, err := os.Stat(arg); err == nil {
		return spec, false, nil
	}
	i := strings.LastIndex(arg, ":")
	if i <= 0 {
		return spec, false, nil
	}
	spec = lineSpec{arg: arg, path: arg[:i]}
	if spec.ranges, ok = parseRanges(arg[i+1:]); !ok {
		if _, statErr := os.Stat(spec.path); statErr != nil {
			return spec, false, nil // not lines after all: report the path as missing
		}
		return spec, false, fmt.Errorf("can't read the lines in %s: use file:10-20,42 (from-to, or one line, separated by commas)", arg)
	}
	return spec, true, nil
}

// parseRanges reads 10-20,42.
func parseRanges(s string) ([]lineRange, bool) {
	var ranges []lineRange
	for _, part := range strings.Split(s, ",") {
		lo, hi, isRange := strings.Cut(part, "-")
		var r lineRange
		var err error
		r.lo, err = strconv.Atoi(lo)
		r.hi = r.lo
		if err == nil && isRange {
			r.hi, err = strconv.Atoi(hi)
		}
		if err != nil || r.lo < 1 || r.hi < r.lo {
			return nil, false
		}
		ranges = append(ranges, r)
	}
	return ranges, true
}

// hunk is one change, as git diff -U0 reports it: oldLen lines from oldStart
// replaced by newLen lines from newStart. For a pure addition (oldLen 0) the
// lines go after old line oldStart; for a pure deletion (newLen 0) they were
// after new line newStart.
type hunk struct{ oldStart, oldLen, newStart, newLen int }

func (h hunk) kind() string {
	switch {
	case h.oldLen == 0:
		return "added"
	case h.newLen == 0:
		return "deleted"
	}
	return "rewrite"
}

// fileChange is one file's changes: what mitt commit would commit
// (fileChanges), or what a commit changed (commitChanges).
type fileChange struct {
	path     string // relative to the repo root
	status   string // "modified", "new", "deleted", "binary", "removed" (.gitignore)
	mode     string
	blob     string   // the new version, for a commit's changes
	old, new []string // lines, with their line endings
	hunks    []hunk
	lister   string // the command that lists the changes, for errors
}

// fileChanges lists the changes mitt commit would make, file by file, for
// the given paths (relative to the current directory; none: everything).
func fileChanges(pathspecs ...string) ([]fileChange, error) {
	top, err := gitOutput(".", "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, err
	}
	removed, err := ignoredTracked(pathspecs...)
	if err != nil {
		return nil, err
	}
	cleanup, err := useCommitIndex()
	if err != nil {
		return nil, err
	}
	defer cleanup()

	args := append([]string{"diff", "--cached", "--name-status", "--no-renames", "-z", "HEAD", "--"}, pathspecs...)
	out, err := gitRaw(".", args...)
	if err != nil {
		return nil, err
	}
	var changes []fileChange
	fields := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		fc := fileChange{path: fields[i+1], status: changeStatus(fields[i]), lister: "mitt diff -lines"}
		if fc.status == "modified" || fc.status == "new" {
			if staged, _ := gitOutput(top, "ls-files", "-s", "--", fc.path); staged != "" {
				fc.mode = strings.Fields(staged)[0]
			}
			if err := fc.load(top, "HEAD", ""); err != nil {
				return nil, err
			}
		}
		changes = append(changes, fc)
	}
	for _, p := range removed {
		changes = append(changes, fileChange{path: p, status: "removed"})
	}
	return changes, nil
}

func changeStatus(letter string) string {
	switch letter {
	case "A":
		return "new"
	case "D":
		return "deleted"
	case "T":
		return "binary" // e.g. a file became a link: only whole
	}
	return "modified"
}

// commitChanges lists the changes commit made, file by file, against its
// first parent (the empty tree for a first commit), which it also returns.
func commitChanges(commit string, pathspecs ...string) (parent string, changes []fileChange, err error) {
	top, err := gitOutput(".", "rev-parse", "--show-toplevel")
	if err != nil {
		return "", nil, err
	}
	if parent, err = gitOutput(".", "rev-parse", "--verify", "--quiet", commit+"^1"); err != nil {
		if parent, err = gitEnv(nil, "", "mktree"); err != nil { // the empty tree
			return "", nil, err
		}
	}
	short, _ := gitOutput(".", "rev-parse", "--short", commit)
	args := append([]string{"diff-tree", "-r", "--raw", "--no-renames", "-z", parent, commit, "--"}, pathspecs...)
	out, err := gitRaw(".", args...)
	if err != nil {
		return "", nil, err
	}
	// :oldmode newmode oldblob newblob status NUL path NUL
	fields := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		f := strings.Fields(fields[i])
		if len(f) != 5 {
			continue
		}
		fc := fileChange{path: fields[i+1], status: changeStatus(f[4]), mode: f[1], blob: f[3],
			lister: "mitt show -lines " + short}
		if fc.status == "modified" || fc.status == "new" {
			if err := fc.load(top, parent, commit); err != nil {
				return "", nil, err
			}
		}
		changes = append(changes, fc)
	}
	return parent, changes, nil
}

// load reads both versions of the file and the changes between them: from
// the commit from to the commit to, or to the index git is using if to is "".
func (fc *fileChange) load(top, from, to string) error {
	var oldText string
	if fc.status == "modified" {
		var err error
		if oldText, err = gitRaw(top, "cat-file", "blob", from+":"+fc.path); err != nil {
			return err
		}
	}
	newText, err := gitRaw(top, "cat-file", "blob", to+":"+fc.path)
	if err != nil {
		return err
	}
	if isBinary(oldText) || isBinary(newText) {
		fc.status = "binary"
		return nil
	}
	fc.old, fc.new = splitKeepEnds(oldText), splitKeepEnds(newText)
	args := []string{"diff", "--cached", "-U0", "--no-color", "--no-ext-diff", "--no-renames", from}
	if to != "" {
		args = []string{"diff", "-U0", "--no-color", "--no-ext-diff", "--no-renames", from, to}
	}
	diff, err := gitRaw(top, append(args, "--", fc.path)...)
	if err != nil {
		return err
	}
	for _, l := range strings.Split(diff, "\n") {
		if !strings.HasPrefix(l, "@@ ") {
			continue
		}
		// @@ -oldStart[,oldLen] +newStart[,newLen] @@
		f := strings.Fields(l)
		if len(f) < 3 {
			continue
		}
		var h hunk
		h.oldStart, h.oldLen = hunkSide(f[1])
		h.newStart, h.newLen = hunkSide(f[2])
		fc.hunks = append(fc.hunks, h)
	}
	return nil
}

func hunkSide(s string) (start, n int) {
	a, b, hasLen := strings.Cut(s[1:], ",")
	start, _ = strconv.Atoi(a)
	n = 1
	if hasLen {
		n, _ = strconv.Atoi(b)
	}
	return start, n
}

// splitKeepEnds splits text into lines, keeping each line's ending.
func splitKeepEnds(s string) []string {
	if s == "" {
		return nil
	}
	lines := strings.SplitAfter(s, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// wholeOnly says why a file can only be committed whole ("" if lines work).
func (fc fileChange) wholeOnly() string {
	switch fc.status {
	case "deleted":
		return "it's deleted"
	case "binary":
		return "it's a binary file"
	case "removed":
		return "it matches .gitignore, so mitt commit removes it from the repo"
	}
	if len(fc.new) == 0 {
		return "it's empty now"
	}
	if len(fc.hunks) == 0 {
		return "only its mode changed"
	}
	return ""
}

// rangeFor is the range that picks h, as mitt diff -lines shows it.
func (fc fileChange) rangeFor(h hunk) lineRange {
	if h.newLen > 0 {
		return lineRange{h.newStart, h.newStart + h.newLen - 1}
	}
	switch {
	case h.newStart == 0:
		return lineRange{1, 1}
	case h.newStart >= len(fc.new):
		return lineRange{len(fc.new), len(fc.new)}
	}
	return lineRange{h.newStart, h.newStart + 1}
}

func (r lineRange) String() string {
	if r.lo == r.hi {
		return strconv.Itoa(r.lo)
	}
	return fmt.Sprintf("%d-%d", r.lo, r.hi)
}

func (r lineRange) has(n int) bool { return r.lo <= n && n <= r.hi }

// pick builds the file's content with only the changes the ranges pick, on
// top of the last commit's version. Every range has to pick something.
func (fc fileChange) pick(ranges []lineRange) (string, error) {
	if why := fc.wholeOnly(); why != "" {
		return "", fmt.Errorf("%s can't be committed by lines, %s: commit it whole (-only %s)", fc.path, why, fc.path)
	}
	used := make([]bool, len(ranges))
	for _, r := range ranges {
		if r.hi > len(fc.new) {
			return "", fmt.Errorf("%s has %s, so there's no line %d", fc.path, plural(len(fc.new), "line"), r.hi)
		}
	}
	covers := func(want lineRange) bool { // some range covers all of want
		hit := false
		for i, r := range ranges {
			if r.lo <= want.lo && want.hi <= r.hi {
				used[i], hit = true, true
			}
		}
		return hit
	}
	touches := func(want lineRange) bool { // some range overlaps want
		hit := false
		for i, r := range ranges {
			if r.lo <= want.hi && want.lo <= r.hi {
				used[i], hit = true, true
			}
		}
		return hit
	}

	var out []string
	next := 0 // next old line (0-based) still to copy
	for _, h := range fc.hunks {
		upTo := h.oldStart - 1 // old lines before the hunk
		if h.oldLen == 0 {
			upTo = h.oldStart
		}
		out = append(out, fc.old[next:upTo]...)
		next = upTo + h.oldLen
		oldPart := fc.old[upTo:next]
		var newPart []string // a deletion at the top has newStart 0
		if h.newLen > 0 {
			newPart = fc.new[h.newStart-1 : h.newStart-1+h.newLen]
		}
		switch h.kind() {
		case "added":
			for i, line := range newPart {
				if touches(lineRange{h.newStart + i, h.newStart + i}) {
					out = append(out, line)
				}
			}
		case "deleted":
			if !covers(fc.rangeFor(h)) {
				out = append(out, oldPart...)
			}
		default:
			if touches(fc.rangeFor(h)) {
				out = append(out, newPart...)
			} else {
				out = append(out, oldPart...)
			}
		}
	}
	out = append(out, fc.old[next:]...)

	var unused []string
	for i, u := range used {
		if !u {
			unused = append(unused, ranges[i].String())
		}
	}
	if len(unused) > 0 {
		var at []string
		for _, h := range fc.hunks {
			at = append(at, fc.rangeFor(h).String())
		}
		return "", fmt.Errorf("%s:%s %s no changes (its changes are at %s; see %s %s)",
			fc.path, strings.Join(unused, ","), map[bool]string{true: "has", false: "have"}[len(unused) == 1],
			strings.Join(at, ", "), fc.lister, fc.path)
	}

	// A line without an ending can only stay last.
	for i := range len(out) - 1 {
		if !strings.HasSuffix(out[i], "\n") {
			out[i] += "\n"
		}
	}
	return strings.Join(out, ""), nil
}

// widened says where the ranges asked for part of a rewrite: those lines
// can't be told apart from the rest of it, so pick takes all of it.
func (fc fileChange) widened(ranges []lineRange) []string {
	var notes []string
	for _, h := range fc.hunks {
		if h.kind() != "rewrite" {
			continue
		}
		at := fc.rangeFor(h)
		var asked []string
		for _, r := range ranges {
			if r.lo <= at.hi && at.lo <= r.hi {
				asked = append(asked, lineRange{max(r.lo, at.lo), min(r.hi, at.hi)}.String())
			}
		}
		covered := true
		for n := at.lo; n <= at.hi; n++ {
			covered = covered && slices.ContainsFunc(ranges, func(r lineRange) bool { return r.has(n) })
		}
		if len(asked) > 0 && !covered {
			notes = append(notes, fmt.Sprintf("%s:%s is part of the change at %s (rewrote %s into %d): took all of it",
				fc.path, strings.Join(asked, ","), at, plural(h.oldLen, "line"), h.newLen))
		}
	}
	return notes
}

// stageLines puts fc, with only the picked lines changed, into the index git
// is using (the scratch one while committing).
func stageLines(fc fileChange, ranges []lineRange) error {
	content, err := fc.pick(ranges)
	if err != nil {
		return err
	}
	for _, note := range fc.widened(ranges) {
		fmt.Fprintf(os.Stderr, "%s%s%s\n", yellow, note, reset)
	}
	sha, err := gitEnv(nil, content, "hash-object", "-w", "--stdin")
	if err != nil {
		return err
	}
	top, err := gitOutput(".", "rev-parse", "--show-toplevel")
	if err != nil {
		return err
	}
	mode := fc.mode
	if mode == "" {
		mode = "100644"
	}
	return git(top, "update-index", "--add", "--cacheinfo", mode+","+sha+","+fc.path)
}

// printLineChanges implements mitt diff -lines: every change, file by file,
// with the range that picks it for mitt c msg -only file:range.
func printLineChanges(pathspecs []string) error {
	changes, err := fileChanges(pathspecs...)
	if err != nil {
		return err
	}
	printLineList(changes)
	return nil
}

// printLineList lists every change, file by file, with the range that picks it.
func printLineList(changes []fileChange) {
	if len(changes) == 0 {
		fmt.Println("no changes")
		return
	}
	for i, fc := range changes {
		if i > 0 {
			fmt.Println()
		}
		label := fc.path
		if fc.status == "new" {
			label += dim + " (new file)" + reset
		}
		if why := fc.wholeOnly(); why != "" {
			how := " (-only " + fc.path + ")"
			if fc.blob != "" { // a commit's change: put it whole in one piece
				how = ""
			}
			fmt.Printf("%s%s%s  %s%s: only whole%s%s\n", bold, fc.path, reset, dim, why, how, reset)
			continue
		}
		fmt.Printf("%s%s%s\n", bold, label, reset)
		for _, h := range fc.hunks {
			fmt.Printf("  %-8s %s\n", fc.rangeFor(h), fc.describe(h))
		}
	}
}

// describe says what a change does, in one line.
func (fc fileChange) describe(h hunk) string {
	var oldPart, newPart []string // an insertion at the top has oldStart 0
	if h.oldLen > 0 {
		oldPart = fc.old[h.oldStart-1 : h.oldStart-1+h.oldLen]
	}
	if h.newLen > 0 {
		newPart = fc.new[h.newStart-1 : h.newStart-1+h.newLen]
	}
	switch h.kind() {
	case "added":
		if h.newLen == 1 {
			return green + "+ " + reset + snippet(newPart[0], 70)
		}
		return green + "+ " + plural(h.newLen, "line") + " added: " + reset + snippet(firstText(newPart), 50) + dim + " …" + reset
	case "deleted":
		if h.oldLen == 1 {
			return red + "- deleted: " + reset + snippet(oldPart[0], 60)
		}
		return red + "- " + plural(h.oldLen, "line") + " deleted: " + reset + snippet(firstText(oldPart), 50) + dim + " …" + reset
	}
	if h.oldLen == 1 && h.newLen == 1 {
		return yellow + "~ " + reset + snippet(newPart[0], 45) + dim + "  (was: " + snippet(oldPart[0], 30) + ")" + reset
	}
	return yellow + "~ rewrote " + plural(h.oldLen, "line") + " into " + strconv.Itoa(h.newLen) + ": " + reset + snippet(firstText(newPart), 45) + dim + " …" + reset
}

// firstText is the first line that isn't blank (or the first line).
func firstText(lines []string) string {
	for _, l := range lines {
		if strings.TrimSpace(l) != "" {
			return l
		}
	}
	return lines[0]
}

// snippet is a line trimmed for a one-line summary.
func snippet(line string, n int) string {
	s := strings.TrimSpace(strings.ReplaceAll(line, "\t", " "))
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}
