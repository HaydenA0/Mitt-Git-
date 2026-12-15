package main

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// Tracking is stored as a list of repo-relative paths in .git/.mitt/track and
// turned into ignore rules in .git/info/exclude, so it never touches the
// project's own .gitignore and isn't shared with collaborators.
//
// No track file at all means "track everything" (clones, plain git repos);
// mitt init writes an empty one, so new repos start tracking nothing.

const (
	trackFile    = "track"
	excludeBegin = "# >>> mitt track (generated, change with mitt track/untrack) >>>"
	excludeEnd   = "# <<< mitt track <<<"
)

// trackState maps a repo-relative path to whether it's tracked. "." is the
// repo root. Each entry overrides its nearest ancestor entry; paths with no
// ancestor entry are untracked.
type trackState map[string]bool

// cmdTrack implements `mitt track [path...]`; with no paths it lists
// tracking, and `mitt track -new` tracks everything new (see trackNew).
func cmdTrack(args []string) error {
	if err := requireRepo(); err != nil {
		return err
	}
	if slices.Contains(args, "-new") || slices.Contains(args, "--new") {
		if len(args) != 1 {
			return errors.New("mitt track -new takes no paths: it offers everything new")
		}
		return trackNew()
	}
	if len(args) == 0 {
		st, err := loadTrack()
		if err != nil {
			return err
		}
		fmt.Println(st.describe())
		return nil
	}
	return changeTracking(args, true)
}

// cmdUntrack implements `mitt untrack <path...>`.
func cmdUntrack(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: mitt untrack <path...>")
	}
	if err := requireRepo(); err != nil {
		return err
	}
	return changeTracking(args, false)
}

func changeTracking(args []string, track bool) error {
	top, err := gitOutput(".", "rev-parse", "--show-toplevel")
	if err != nil {
		return err
	}
	paths, err := repoPaths(top, args)
	if err != nil {
		return err
	}
	if !track && slices.Contains(paths, ".") && !confirmUntrackAll(top) {
		fmt.Println("cancelled")
		return nil
	}
	return applyTracking(top, paths, track)
}

// applyTracking starts or stops tracking paths (relative to the repo root).
func applyTracking(top string, paths []string, track bool) error {
	st, err := loadTrack()
	if err != nil {
		return err
	}

	for _, p := range paths {
		st.set(p, track)
	}
	if err := saveTrack(st); err != nil {
		return err
	}

	for _, p := range paths {
		spec := ":(literal)" + p
		if _, err := os.Stat(filepath.Join(top, p)); err != nil {
			fmt.Printf("%snote: %s doesn't exist yet%s\n", dim, p, reset)
		}
		if track {
			added, err := gitOutput(top, "ls-files", "--others", "--exclude-standard", "--", spec)
			if err != nil {
				return err
			}
			fmt.Printf("tracking %s%s\n", p, countNote(added, "new file", "added", ""))
			continue
		}
		removed, err := gitOutput(top, "ls-files", "--", spec)
		if err != nil {
			return err
		}
		if err := git(top, "rm", "-r", "--cached", "--quiet", "--ignore-unmatch", "--", spec); err != nil {
			return err
		}
		fmt.Printf("untracked %s%s\n", p, countNote(removed, "file", "removed from the repo", "; they stay on disk"))
	}
	return nil
}

// confirmUntrackAll asks before `mitt untrack .`, which empties the repo.
func confirmUntrackAll(top string) bool {
	files, err := gitOutput(top, "ls-files")
	if err == nil && files == "" {
		return true // nothing in the repo to lose
	}
	n := strings.Count(files, "\n") + 1
	fmt.Printf("%sThis untracks everything: all %d files will be removed from the repo on your next commit (they stay on disk).%s\n", yellow, n, reset)
	return confirm("Continue?")
}

// countNote describes a newline-separated file list, e.g.
// " (3 new files will be added on your next commit)".
func countNote(files, noun, verb, extra string) string {
	if files == "" {
		return ""
	}
	n := strings.Count(files, "\n") + 1
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf(" %s(%d %s will be %s on your next commit%s)%s", dim, n, noun, verb, extra, reset)
}

// repoPaths converts command-line paths (relative to the current directory)
// into clean, slash-separated paths relative to the repo root.
func repoPaths(top string, args []string) ([]string, error) {
	prefix, err := gitOutput(".", "rev-parse", "--show-prefix")
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, a := range args {
		if a == "" {
			return nil, errors.New("empty path")
		}
		p := path.Join(prefix, filepath.ToSlash(a))
		if filepath.IsAbs(a) {
			rel, err := filepath.Rel(top, a)
			if err != nil {
				return nil, err
			}
			p = path.Clean(filepath.ToSlash(rel))
		}
		switch {
		case p == ".." || strings.HasPrefix(p, "../"):
			return nil, fmt.Errorf("%s is outside the repository", a)
		case p == ".git" || strings.HasPrefix(p, ".git/"):
			return nil, fmt.Errorf("%s is inside .git", a)
		}
		paths = append(paths, p)
	}
	return paths, nil
}

// set makes p and everything under it tracked (or untracked), dropping any
// entries below p. Tracking skips the entry if p already inherits it;
// untracking always keeps it, as the record that you chose to leave p out
// (mitt track -new never offers it).
func (st trackState) set(p string, track bool) {
	for e := range st {
		if p == "." || e == p || strings.HasPrefix(e, p+"/") {
			delete(st, e)
		}
	}
	if st.inherited(p) != track || !track && p != "." {
		st[p] = track
	}
}

// tracked reports whether p itself is tracked.
func (st trackState) tracked(p string) bool {
	if v, ok := st[p]; ok {
		return v
	}
	return st.inherited(p)
}

// untrackedOnPurpose reports whether p is untracked because of a mitt
// untrack (its nearest entry says so), not just because nothing tracks it.
func (st trackState) untrackedOnPurpose(p string) bool {
	for {
		if v, ok := st[p]; ok {
			return !v
		}
		if p == "." {
			return false
		}
		p = path.Dir(p)
	}
}

// inherited reports the state p gets from its nearest ancestor entry.
func (st trackState) inherited(p string) bool {
	for p != "." {
		p = path.Dir(p)
		if v, ok := st[p]; ok {
			return v
		}
	}
	return false
}

// rules turns the state into anchored ignore patterns. Git can't re-include
// a path whose parent directory is ignored, so tracking a nested path first
// re-opens each untracked directory above it: "!/dir/" then "/dir/*".
func (st trackState) rules() []string {
	var out []string
	seen := map[string]bool{}
	add := func(r string) {
		if !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}

	if !st["."] {
		add("/*")
	}
	for _, e := range st.sortedEntries() {
		if !st[e] {
			add("/" + escapePattern(e))
			continue
		}
		var dirs []string
		for d := path.Dir(e); d != "."; d = path.Dir(d) {
			dirs = append(dirs, d)
			if _, ok := st[d]; ok {
				break
			}
		}
		for i := len(dirs) - 1; i >= 0; i-- {
			add("!/" + escapePattern(dirs[i]) + "/")
			add("/" + escapePattern(dirs[i]) + "/*")
		}
		add("!/" + escapePattern(e))
	}
	return out
}

// sortedEntries returns entries other than the root, parents before children.
func (st trackState) sortedEntries() []string {
	var es []string
	for e := range st {
		if e != "." {
			es = append(es, e)
		}
	}
	sort.Slice(es, func(i, j int) bool {
		di, dj := strings.Count(es[i], "/"), strings.Count(es[j], "/")
		if di != dj {
			return di < dj
		}
		return es[i] < es[j]
	})
	return es
}

// describe summarises tracking in one line, e.g. "Tracking src, main.go (except src/tmp)".
func (st trackState) describe() string {
	var tracked, except []string
	if st["."] {
		tracked = append(tracked, "everything")
	}
	for _, e := range st.sortedEntries() {
		switch {
		case st[e]:
			tracked = append(tracked, e)
		case st.inherited(e): // left out of something tracked
			except = append(except, e)
		}
	}
	if len(tracked) == 0 {
		return "Tracking nothing " + dim + "(mitt track <path> to start, mitt track . for everything)" + reset
	}
	s := "Tracking " + strings.Join(tracked, ", ")
	if len(except) > 0 {
		s += " " + dim + "(except " + strings.Join(except, ", ") + ")" + reset
	}
	return s
}

// escapePattern escapes glob characters so a path matches only itself.
func escapePattern(p string) string {
	var b strings.Builder
	for _, r := range p {
		if strings.ContainsRune(`\*?[`, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	s := b.String()
	if strings.HasSuffix(s, " ") {
		s = s[:len(s)-1] + `\ `
	}
	return s
}

// loadTrack reads .git/.mitt/track. A missing file means "track everything".
func loadTrack() (trackState, error) {
	gitDir, err := gitOutput(".", "rev-parse", "--absolute-git-dir")
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(gitDir, ".mitt", trackFile))
	if errors.Is(err, os.ErrNotExist) {
		return trackState{".": true}, nil
	}
	if err != nil {
		return nil, err
	}
	st := trackState{}
	for _, line := range strings.Split(string(data), "\n") {
		if len(line) > 1 && (line[0] == '+' || line[0] == '-') {
			st[line[1:]] = line[0] == '+'
		}
	}
	return st, nil
}

// saveTrack writes .git/.mitt/track and regenerates the exclude rules.
func saveTrack(st trackState) error {
	gitDir, err := gitOutput(".", "rev-parse", "--absolute-git-dir")
	if err != nil {
		return err
	}

	var lines []string
	if st["."] {
		lines = append(lines, "+.")
	}
	for _, e := range st.sortedEntries() {
		sign := "-"
		if st[e] {
			sign = "+"
		}
		lines = append(lines, sign+e)
	}
	if err := os.MkdirAll(filepath.Join(gitDir, ".mitt"), 0o755); err != nil {
		return err
	}
	data := strings.Join(append(lines, ""), "\n")
	if err := os.WriteFile(filepath.Join(gitDir, ".mitt", trackFile), []byte(data), 0o644); err != nil {
		return err
	}

	return writeExclude(filepath.Join(gitDir, "info", "exclude"), st.rules())
}

// writeExclude replaces mitt's block in the exclude file, keeping other lines.
func writeExclude(file string, rules []string) error {
	data, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	var kept []string
	inBlock := false
	for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		switch {
		case line == excludeBegin || line == legacyExcludeBegin:
			inBlock = true
		case line == excludeEnd || line == legacyExcludeEnd:
			inBlock = false
		case !inBlock:
			kept = append(kept, line)
		}
	}
	out := strings.TrimRight(strings.Join(kept, "\n"), "\n")
	if len(rules) > 0 {
		block := excludeBegin + "\n" + strings.Join(rules, "\n") + "\n" + excludeEnd
		if out != "" {
			out += "\n\n"
		}
		out += block
	}
	if out != "" {
		out += "\n"
	}

	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return os.WriteFile(file, []byte(out), 0o644)
}
