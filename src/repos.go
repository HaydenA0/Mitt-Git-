package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// mitt remembers every repo it's used in (its top folder, when it was last
// used, and its first commit and remote, to recognise it after a move), in
// ~/.local/state/mitt/repos. `mitt repos`, and `mitt` outside a repo, list
// them with what needs attention. Only paths and dates are kept, never
// anything from inside the repos.

type knownRepo struct {
	path   string
	used   int64  // unix seconds
	first  string // the first commit, the same wherever the folder moves
	remote string // origin's address, so two checkouts of a project differ
}

func reposFile() string {
	dir := os.Getenv("XDG_STATE_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(dir, "mitt", "repos")
}

// loadRepos reads the list, newest first. A missing or unreadable file is
// an empty list: it's only a convenience.
func loadRepos() []knownRepo {
	data, err := os.ReadFile(reposFile())
	if err != nil {
		return nil
	}
	var repos []knownRepo
	for _, l := range strings.Split(string(data), "\n") {
		f := strings.Split(l, "\t")
		if len(f) != 4 || !filepath.IsAbs(f[1]) {
			continue
		}
		used, _ := strconv.ParseInt(f[0], 10, 64)
		repos = append(repos, knownRepo{path: f[1], used: used, first: f[2], remote: f[3]})
	}
	slices.SortStableFunc(repos, func(a, b knownRepo) int { return int(b.used - a.used) })
	return repos
}

func saveRepos(repos []knownRepo) error {
	file := reposFile()
	if file == "" {
		return errors.New("no home folder to keep the list in")
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	var b strings.Builder
	for _, r := range repos {
		fmt.Fprintf(&b, "%d\t%s\t%s\t%s\n", r.used, r.path, r.first, r.remote)
	}
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, []byte(b.String()), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

// rememberRepo adds the repo dir is in to the list, or marks it used now.
// It never fails a command: any problem just leaves the list as it was.
func rememberRepo(dir string) {
	if !gitOK(dir, "rev-parse", "--show-toplevel") { // not in one (quietly)
		return
	}
	top, err := gitOutput(dir, "rev-parse", "--show-toplevel")
	if err != nil || top == "" {
		return
	}
	now := time.Now().Unix()
	repos := loadRepos()
	if i := slices.IndexFunc(repos, func(r knownRepo) bool { return r.path == top }); i >= 0 {
		if now-repos[i].used < 60 {
			return // used just now: no need to write the file again
		}
		repos[i].used = now
		if repos[i].first == "" {
			repos[i].first = firstCommit(top)
		}
		saveRepos(repos)
		return
	}
	r := knownRepo{path: top, used: now, first: firstCommit(top)}
	r.remote, _ = gitOutput(top, "config", "remote.origin.url")
	// The same repo at a path that's gone: it was moved here.
	if r.first != "" {
		repos = slices.DeleteFunc(repos, func(o knownRepo) bool {
			return o.first == r.first && o.remote == r.remote && !isRepo(o.path)
		})
	}
	saveRepos(append([]knownRepo{r}, repos...))
}

func firstCommit(top string) string {
	out, _ := gitOutput(top, "rev-list", "--max-parents=0", "HEAD")
	roots := strings.Fields(out)
	if len(roots) == 0 {
		return ""
	}
	slices.Sort(roots) // a repo can have several first commits; pick one the same way each time
	return roots[0]
}

// isRepo reports whether path is still the top of a repo.
func isRepo(path string) bool {
	if _, err := os.Stat(filepath.Join(path, ".git")); err != nil {
		return false
	}
	top, err := gitOutput(path, "rev-parse", "--show-toplevel")
	return err == nil && top == path
}

// liveRepos is the list without the repos that were deleted or moved (it
// saves the cleaned list).
func liveRepos() []knownRepo {
	repos := loadRepos()
	live := slices.DeleteFunc(slices.Clone(repos), func(r knownRepo) bool { return !isRepo(r.path) })
	if len(live) != len(repos) {
		saveRepos(live)
	}
	return live
}

// repoState is one line of the list: the branch and what needs attention.
type repoState struct {
	branch string
	notes  []string
}

func readRepoState(path string) repoState {
	var s repoState
	s.branch, _ = gitOutput(path, "branch", "--show-current")
	if s.branch == "" {
		if gitOK(path, "rev-parse", "--verify", "--quiet", "HEAD") {
			s.branch = "(old commit)"
		} else {
			s.branch = "(no commits)"
		}
	}
	if merge, err := gitOutput(path, "rev-parse", "--git-path", "MERGE_HEAD"); err == nil {
		if !filepath.IsAbs(merge) {
			merge = filepath.Join(path, merge)
		}
		if _, err := os.Stat(merge); err == nil {
			s.notes = append(s.notes, red+"unfinished update"+reset)
		}
	}
	// git's own view, with mitt's track rules in .git/info/exclude: what
	// mitt commit would commit, plus deletions.
	if out, err := gitOutput(path, "status", "--porcelain"); err == nil && out != "" {
		s.notes = append(s.notes, yellow+plural(strings.Count(out, "\n")+1, "uncommitted change")+reset)
	}
	upstream, _ := gitOutput(path, "for-each-ref", "--format=%(upstream)", "refs/heads/"+s.branch)
	if upstream == "" || !gitOK(path, "rev-parse", "--verify", "--quiet", upstream) {
		return s // never pushed
	}
	if counts, err := gitOutput(path, "rev-list", "--left-right", "--count", upstream+"...HEAD"); err == nil {
		if f := strings.Fields(counts); len(f) == 2 {
			if f[1] != "0" {
				s.notes = append(s.notes, cyan+f[1]+" not pushed"+reset)
			}
			if f[0] != "0" {
				s.notes = append(s.notes, f[0]+" behind")
			}
		}
	}
	return s
}

// repoLabels names each repo by its folder, adding just enough of the path
// above it to tell apart repos with the same name: api (work), api (home).
func repoLabels(paths []string) []string {
	labels := make([]string, len(paths))
	for i, p := range paths {
		labels[i] = filepath.Base(p)
	}
	for i := range paths {
		var same []int
		for j := range paths {
			if labels[j] == labels[i] {
				same = append(same, j)
			}
		}
		if len(same) < 2 {
			continue
		}
		for up := 1; up <= 64; up++ { // the first number of folders that tells them apart
			seen := map[string]bool{}
			for _, j := range same {
				seen[above(paths[j], up)] = true
			}
			if len(seen) == len(same) || up == 64 {
				for _, j := range same {
					labels[j] = filepath.Base(paths[j]) + " (" + above(paths[j], up) + ")"
				}
				break
			}
		}
	}
	return labels
}

// above is the last n folders above path, e.g. above("/a/b/c/api", 2) = "b/c".
func above(path string, n int) string {
	parts := strings.Split(filepath.ToSlash(filepath.Dir(path)), "/")
	parts = slices.DeleteFunc(parts, func(s string) bool { return s == "" })
	return strings.Join(parts[max(0, len(parts)-n):], "/")
}

// homePath shortens a path in your home folder to ~/...
func homePath(p string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if rel, err := filepath.Rel(home, p); err == nil && !strings.HasPrefix(rel, "..") {
			if rel == "." {
				return "~"
			}
			return "~/" + filepath.ToSlash(rel)
		}
	}
	return p
}

// cmdOutsideRepo is `mitt` run outside a repo: the repos it knows.
func cmdOutsideRepo() error {
	if len(loadRepos()) == 0 {
		return requireRepo()
	}
	fmt.Println("Not in a repo. Your repos, most recently used first:")
	printRepos(false, 20)
	fmt.Printf("%smitt repos -paths shows where they are%s\n", dim, reset)
	return nil
}

// cmdRepos implements `mitt repos [-paths] [-pick] [-forget <repo>]`.
func cmdRepos(args []string) error {
	paths := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-paths", "--paths":
			paths = true
		case "-pick", "--pick":
			return pickRepo()
		case "-forget", "--forget":
			if i+1 >= len(args) {
				return errors.New("usage: mitt repos -forget <name or path>")
			}
			return forgetRepo(args[i+1])
		default:
			return errors.New("usage: mitt repos [-paths] [-pick] [-forget <name or path>]")
		}
	}
	printRepos(paths, 0)
	return nil
}

// printRepos lists the repos mitt knows, newest first; limit > 0 shows
// only that many.
func printRepos(paths bool, limit int) {
	repos := liveRepos()
	if len(repos) == 0 {
		fmt.Println("mitt doesn't know any repos yet: it remembers each one you use it in")
		return
	}
	shown := repos
	if limit > 0 && len(shown) > limit {
		shown = shown[:limit]
	}
	var where []string
	for _, r := range shown {
		where = append(where, r.path)
	}
	labels := repoLabels(where)

	states := make([]repoState, len(shown))
	var wg sync.WaitGroup
	for i, r := range shown {
		wg.Add(1)
		go func() {
			defer wg.Done()
			states[i] = readRepoState(r.path)
		}()
	}
	wg.Wait()

	nameW, branchW := 0, 0
	for i := range shown {
		nameW = max(nameW, len([]rune(plainSafe(labels[i]))))
		branchW = max(branchW, len([]rune(plainSafe(states[i].branch))))
	}
	var notes []string
	notesW := 0
	for _, s := range states {
		n := dim + "clean" + reset
		if len(s.notes) > 0 {
			n = strings.Join(s.notes, dim+" · "+reset)
		}
		notes = append(notes, n)
		notesW = max(notesW, visibleWidth(n))
	}
	for i := range shown {
		line := fmt.Sprintf("  %s  %s  %s", padRight(bold+plainSafe(labels[i])+reset, nameW),
			padRight(plainSafe(states[i].branch), branchW), notes[i])
		if paths {
			line = padRight(line, 2+nameW+2+branchW+2+notesW) + "  " + dim + homePath(shown[i].path) + reset
		}
		fmt.Println(strings.TrimRight(line, " "))
	}
	if len(repos) > len(shown) {
		fmt.Printf("  %s… and %d more (mitt repos lists them all)%s\n", dim, len(repos)-len(shown), reset)
	}
}

// visibleWidth is the width of s on screen, without its colour codes.
func visibleWidth(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b {
			for i < len(s) && s[i] != 'm' {
				i++
			}
			continue
		}
		if s[i]&0xc0 != 0x80 {
			n++
		}
	}
	return n
}

func padRight(s string, w int) string {
	return s + strings.Repeat(" ", max(0, w-visibleWidth(s)))
}

// pickRepo lets you pick a repo with fzf and prints its path, for
// cd "$(mitt repos -pick)" (mittcd in mitt completion zsh).
func pickRepo() error {
	repos := liveRepos()
	if len(repos) == 0 {
		return errors.New("mitt doesn't know any repos yet: it remembers each one you use it in")
	}
	var where []string
	for _, r := range repos {
		where = append(where, r.path)
	}
	labels := repoLabels(where)
	var cands []string
	for i, r := range repos {
		cands = append(cands, plainSafe(labels[i])+"\t"+homePath(r.path))
	}
	picked, err := fzf(cands, "repo", "", false, "--delimiter=\t", "--with-nth=1", "--tiebreak=index")
	if err != nil || len(picked) == 0 {
		return err
	}
	for i, c := range cands {
		if c == picked[0] {
			fmt.Println(repos[i].path)
		}
	}
	return nil
}

// forgetRepo takes a repo off the list, by its name or path.
func forgetRepo(which string) error {
	repos := loadRepos()
	abs, _ := filepath.Abs(which)
	var where []string
	for _, r := range repos {
		where = append(where, r.path)
	}
	labels := repoLabels(where)
	var match []int
	for i, r := range repos {
		if r.path == abs || labels[i] == which || filepath.Base(r.path) == which {
			match = append(match, i)
		}
	}
	switch {
	case len(match) == 0:
		return fmt.Errorf("mitt doesn't know a repo called %s (mitt repos -paths lists them)", which)
	case len(match) > 1:
		return fmt.Errorf("several repos are called %s: name it by its path (mitt repos -paths)", which)
	}
	gone := repos[match[0]]
	if err := saveRepos(slices.Delete(repos, match[0], match[0]+1)); err != nil {
		return err
	}
	fmt.Printf("forgot %s %s(it comes back if you use mitt there again)%s\n", homePath(gone.path), dim, reset)
	return nil
}
