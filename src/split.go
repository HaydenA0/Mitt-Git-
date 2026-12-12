package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// cmdShow implements `mitt show [commit] [-lines] [path...]`: a commit's
// message and changes (default: the last commit). With -lines, each change
// is listed with the range that picks it in a mitt split plan, counting the
// lines of the file as it is in that commit.
func cmdShow(args []string) error {
	if err := requireRepo(); err != nil {
		return err
	}
	lines := false
	var rest []string
	for _, a := range args {
		if a == "-lines" || a == "--lines" {
			lines = true
		} else {
			rest = append(rest, a)
		}
	}
	commit := "HEAD"
	if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") && gitOK(".", "rev-parse", "--verify", "--quiet", rest[0]+"^{commit}") {
		commit, rest = rest[0], rest[1:]
	}
	if !lines {
		return git(".", append([]string{"show", "--stat", "--patch", commit, "--"}, rest...)...)
	}
	for _, p := range rest {
		if strings.HasPrefix(p, "-") {
			return fmt.Errorf("unknown flag %s (mitt show -lines only takes a commit and paths)", p)
		}
	}
	_, changes, err := commitChanges(commit, rest...)
	if err != nil {
		return err
	}
	head, _ := gitOutput(".", "log", "-1", "--format=%h %s", commit)
	fmt.Printf("%s%s%s\n\n", yellow, head, reset)
	printLineList(changes)
	return nil
}

// A split plan: one piece per line, `message: what goes in it`, with files,
// folders and file:10-20,42 lines as for mitt c -only, or * for everything
// the pieces before it left. Blank lines and lines starting with # are
// skipped.
type piece struct {
	line  int // in the plan, for errors
	msg   string
	specs []string
}

func parsePlan(text string) ([]piece, error) {
	var pieces []piece
	for i, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		// Paths with lines (f.go:10) have no space after the ':', so the last
		// ": " ends the message, even one with a ':' in it.
		at := strings.LastIndex(l, ": ")
		if at < 0 {
			return nil, fmt.Errorf("plan line %d: write it as message: files or lines (e.g. Add login: src/auth.go:10-20 docs/)", i+1)
		}
		p := piece{line: i + 1, msg: strings.TrimSpace(l[:at]), specs: strings.Fields(l[at+2:])}
		if p.msg == "" || len(p.specs) == 0 {
			return nil, fmt.Errorf("plan line %d: a piece needs a message and what goes in it", i+1)
		}
		if slices.Contains(p.specs, "*") && len(p.specs) > 1 {
			return nil, fmt.Errorf("plan line %d: * already means everything left, it goes alone", i+1)
		}
		pieces = append(pieces, p)
	}
	for _, p := range pieces[:max(len(pieces)-1, 0)] {
		if p.specs[0] == "*" {
			return nil, fmt.Errorf("plan line %d: * takes everything left, so it can only be the last piece", p.line)
		}
	}
	if len(pieces) < 2 {
		return nil, errors.New("a plan needs at least 2 pieces, one per line: message: files or lines")
	}
	return pieces, nil
}

// cmdSplit implements `mitt split <commit> -plan <file or -> [-dry]
// [-check "command"]`: turn
// one commit into several, as the plan says. The last piece ends with
// exactly the commit's files, so the commits after it keep their exact
// content and are rebuilt on top unchanged (git commit-tree, like mitt cc):
// no conflicts, and the working tree is never touched. Each piece keeps the
// commit's author and date. All or nothing: any problem in the plan, or a
// piece failing -check, and nothing changes.
func cmdSplit(args []string) error {
	const usage = "usage: mitt split <commit> -plan <file, or - to read it from stdin> [-dry] [-check \"test command\"]\n" +
		"(mitt show -lines <commit> lists its changes with the ranges to use)"
	var commit, planFile, check string
	dry := false
	for i := 0; i < len(args); i++ {
		switch a := args[i]; a {
		case "-plan", "--plan":
			if i+1 == len(args) {
				return errors.New(usage)
			}
			planFile, i = args[i+1], i+1
		case "-check", "--check":
			if i+1 == len(args) || strings.TrimSpace(args[i+1]) == "" {
				return errors.New(`name the command to run on each piece: -check "go test ./..."`)
			}
			check, i = args[i+1], i+1
		case "-dry", "--dry":
			dry = true
		default:
			if commit != "" || strings.HasPrefix(a, "-") {
				return errors.New(usage)
			}
			commit = a
		}
	}
	if commit == "" || planFile == "" {
		return errors.New(usage)
	}
	if err := requireRepo(); err != nil {
		return err
	}
	var text []byte
	var err error
	if planFile == "-" {
		text, err = io.ReadAll(os.Stdin)
	} else {
		text, err = os.ReadFile(planFile)
	}
	if err != nil {
		return err
	}
	pieces, err := parsePlan(string(text))
	if err != nil {
		return err
	}

	branch, err := gitOutput(".", "branch", "--show-current")
	if err != nil {
		return err
	}
	if branch == "" {
		return errors.New("you're on an old commit, not a branch: go back to a branch first (mitt sb <branch>)")
	}
	if mergeInProgress() {
		return errors.New("finish the update first: fix the conflicts, then mitt commit")
	}
	target, err := gitOutput(".", "rev-parse", "--verify", "--quiet", commit+"^{commit}")
	if err != nil {
		return fmt.Errorf("no commit named %s", commit)
	}
	out, err := gitOutput(".", "rev-list", "--first-parent", "HEAD")
	if err != nil {
		return err
	}
	history := strings.Split(out, "\n") // newest first
	at := slices.Index(history, target)
	switch {
	case at < 0:
		return fmt.Errorf("%s isn't on %s's own history", commit, branch)
	case gitOK(".", "rev-parse", "--verify", "--quiet", target+"^2"):
		return fmt.Errorf("%s is a merge, which can't be split", commit)
	}
	if merges, _ := gitOutput(".", "rev-list", "--merges", target+"..HEAD"); merges != "" {
		return errors.New("there's a merge after that commit, so mitt can't rewrite the history after it")
	}

	parent, changes, err := commitChanges(target)
	if err != nil {
		return err
	}
	trees, err := buildPieces(target, parent, changes, pieces)
	if err != nil {
		return err
	}
	if check != "" {
		if err := checkPieces(trees, pieces, check); err != nil {
			return err
		}
	}

	// The pieces, then the later commits unchanged on top.
	var parents []string
	if at+1 < len(history) {
		parents = []string{history[at+1]}
	}
	author, err := authorEnv(target)
	if err != nil {
		return err
	}
	var made []string
	prev := parent
	for i, tree := range trees {
		tip, err := commitTree(tree, parents, pieces[i].msg+"\n", author)
		if err != nil {
			return err
		}
		stat, _ := gitOutput(".", "diff", "--shortstat", prev, tree)
		hash := tip[:7]
		if dry {
			hash = "-------" // the real commits get their own hashes
		}
		made = append(made, fmt.Sprintf("  %s %s  %s%s%s", hash, pieces[i].msg, dim, strings.TrimSpace(stat), reset))
		parents, prev = []string{tip}, tree
	}
	tip, err := replayCommits(history[:at], parents[0])
	if err != nil {
		return err
	}

	short := target[:7]
	if dry {
		fmt.Printf("%s would become %s (-dry: nothing changed):\n", short, plural(len(trees), "commit"))
		fmt.Println(strings.Join(made, "\n"))
		untestedNote(check)
		return nil
	}
	warnIfPushed(branch, target)
	old := history[0]
	if err := git(".", "update-ref", backupRefPrefix+branch, old); err != nil {
		return err
	}
	if err := git(".", "update-ref", "-m", "mitt split", "refs/heads/"+branch, tip, old); err != nil {
		return err
	}
	noteRewrite(branch)
	fmt.Printf("split %s into %s:\n", short, plural(len(trees), "commit"))
	fmt.Println(strings.Join(made, "\n"))
	fmt.Printf("%s(undo: git reset --keep %s)%s\n", dim, old[:7], reset)
	untestedNote(check)
	return nil
}

// untestedNote says that, without -check, nothing ran the pieces: each one
// is a version of the code that never existed on disk.
func untestedNote(check string) {
	if check == "" {
		fmt.Printf("%sthese pieces were never built or tested on their own: add -check \"<your test command>\" to run it on each one first%s\n", yellow, reset)
	}
}

// checkPieces runs command on a copy of each piece but the last (which is
// the commit itself), in the folder you're in, and fails on the first piece
// it fails on.
func checkPieces(trees []string, pieces []piece, command string) error {
	cwd, err := repoCwd()
	if err != nil {
		return err
	}
	for i, tree := range trees[:len(trees)-1] {
		fmt.Printf("checking piece %d of %d: %s… ", i+1, len(trees)-1, pieces[i].msg)
		out, err := runOnTree(tree, cwd, command)
		if err == nil {
			fmt.Printf("%sok%s\n", green, reset)
			continue
		}
		fmt.Printf("%sfailed%s\n", red, reset)
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		if len(lines) > 20 {
			log := filepath.Join(".git", ".mitt", "check.log")
			if gitDir, err := gitOutput(".", "rev-parse", "--absolute-git-dir"); err == nil &&
				os.WriteFile(filepath.Join(gitDir, ".mitt", "check.log"), []byte(out), 0o644) == nil {
				fmt.Printf("%s… the last 20 lines (all of it: %s)%s\n", dim, log, reset)
			}
			lines = lines[len(lines)-20:]
		}
		fmt.Println(strings.Join(lines, "\n"))
		return fmt.Errorf("plan line %d: this piece fails %s (%v), so nothing was split: move what it needs into it, or what needs more into a later piece",
			pieces[i].line, command, err)
	}
	fmt.Printf("%sthe last piece is the commit itself, so it's not checked again%s\n", dim, reset)
	return nil
}

// runOnTree puts tree's files in a temporary folder and runs command there,
// in the subfolder cwd, returning what it printed.
func runOnTree(tree, cwd, command string) (string, error) {
	dir, err := os.MkdirTemp("", "mitt-check-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	index := filepath.Join(dir, ".index")
	env := []string{"GIT_INDEX_FILE=" + index}
	if _, err := gitEnv(env, "", "read-tree", tree); err != nil {
		return "", err
	}
	files := filepath.Join(dir, "files")
	if _, err := gitEnv(env, "", "checkout-index", "-a", "-f", "--prefix="+files+string(filepath.Separator)); err != nil {
		return "", err
	}
	c := exec.Command("sh", "-c", command)
	if runtime.GOOS == "windows" {
		c = exec.Command("cmd", "/C", command)
	}
	c.Dir = filepath.Join(files, filepath.FromSlash(cwd))
	if err := os.MkdirAll(c.Dir, 0o755); err != nil {
		return "", err
	}
	out, err := c.CombinedOutput()
	return string(out), err
}

// fromHere reminds that plan paths start from the folder you're in, when
// that's not the top of the repo.
func fromHere() string {
	if cwd, _ := repoCwd(); cwd != "" && cwd != "." {
		return "; paths start from the folder you're in, " + cwd + "/"
	}
	return ""
}

// buildPieces builds each piece's tree on a scratch index, starting from the
// commit's parent, and checks that the last one is exactly the commit.
func buildPieces(target, parent string, changes []fileChange, pieces []piece) ([]string, error) {
	top, err := gitOutput(".", "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, err
	}
	gitDir, err := gitOutput(".", "rev-parse", "--absolute-git-dir")
	if err != nil {
		return nil, err
	}
	tmp := filepath.Join(gitDir, ".mitt", "split-index")
	if err := os.MkdirAll(filepath.Dir(tmp), 0o755); err != nil {
		return nil, err
	}
	os.Remove(tmp)
	os.Setenv("GIT_INDEX_FILE", tmp)
	defer func() {
		os.Unsetenv("GIT_INDEX_FILE")
		os.Remove(tmp)
	}()
	if err := git(top, "read-tree", parent); err != nil {
		return nil, err
	}

	short := target[:7]
	// What the pieces so far took from each file: all of it, or some lines.
	done := map[string]bool{}
	taken := map[string][]lineRange{}
	content := map[string]string{}
	whole := func(fc fileChange) error {
		done[fc.path] = true
		if fc.status == "deleted" {
			return git(top, "update-index", "--force-remove", "--", fc.path)
		}
		return git(top, "update-index", "--add", "--cacheinfo", fc.mode+","+fc.blob+","+fc.path)
	}

	var trees []string
	prevTree := parent
	for _, p := range pieces {
		fail := func(format string, a ...any) ([]string, error) {
			return nil, fmt.Errorf("plan line %d: "+format, append([]any{p.line}, a...)...)
		}
		for _, spec := range p.specs {
			if spec == "*" {
				for _, fc := range changes {
					if !done[fc.path] {
						if err := whole(fc); err != nil {
							return nil, err
						}
					}
				}
				continue
			}
			// Lines of a file the commit changed, or a whole file or folder.
			if i := strings.LastIndex(spec, ":"); i > 0 {
				if ranges, ok := parseRanges(spec[i+1:]); ok {
					path, err := rootPath(spec[:i])
					if err != nil {
						return nil, err
					}
					at := slices.IndexFunc(changes, func(fc fileChange) bool { return fc.path == path })
					if at < 0 {
						return fail("%s has no changes in %s%s", spec[:i], short, fromHere())
					}
					fc := changes[at]
					if why := fc.wholeOnly(); why != "" {
						return fail("%s can't be split by lines, %s: put it whole in one piece", spec[:i], why)
					}
					if done[path] {
						return fail("%s: earlier pieces already took all of it", spec)
					}
					if _, err := fc.pick(ranges); err != nil {
						return fail("%v", err)
					}
					all := append(slices.Clone(taken[path]), ranges...)
					text, err := fc.pick(all)
					if err != nil {
						return fail("%v", err)
					}
					if prev, ok := content[path]; ok && prev == text {
						return fail("%s: earlier pieces already took those lines", spec)
					}
					for _, note := range fc.widened(ranges) {
						fmt.Fprintf(os.Stderr, "%splan line %d: %s%s\n", yellow, p.line, note, reset)
					}
					sha, err := gitEnv(nil, text, "hash-object", "-w", "--stdin")
					if err != nil {
						return nil, err
					}
					if err := git(top, "update-index", "--add", "--cacheinfo", fc.mode+","+sha+","+path); err != nil {
						return nil, err
					}
					taken[path], content[path] = all, text
					if text == strings.Join(fc.new, "") {
						done[path] = true
					}
					continue
				}
			}
			path, err := rootPath(spec)
			if err != nil {
				return nil, err
			}
			matched, left := false, false
			for _, fc := range changes {
				if path == "." || fc.path == path || strings.HasPrefix(fc.path, path+"/") {
					matched = true
					if !done[fc.path] {
						left = true
						if err := whole(fc); err != nil {
							return nil, err
						}
					}
				}
			}
			switch {
			case !matched:
				return fail("%s has no changes in %s (see mitt show -lines %s)%s", spec, short, short, fromHere())
			case !left:
				return fail("%s: earlier pieces already took all of it", spec)
			}
		}
		tree, err := gitOutput(top, "write-tree")
		if err != nil {
			return nil, err
		}
		if tree == prevTree {
			return fail("this piece changes nothing")
		}
		trees = append(trees, tree)
		prevTree = tree
	}

	want, err := gitOutput(".", "rev-parse", target+"^{tree}")
	if err != nil {
		return nil, err
	}
	if prevTree != want {
		var left []string
		for _, fc := range changes {
			if done[fc.path] {
				continue
			}
			if _, some := taken[fc.path]; !some {
				left = append(left, fc.path)
				continue
			}
			var at []string // the changes no piece picked
			for _, h := range fc.hunks {
				if text, _ := fc.pick(append(slices.Clone(taken[fc.path]), fc.rangeFor(h))); text != content[fc.path] {
					at = append(at, fc.rangeFor(h).String())
				}
			}
			left = append(left, fc.path+":"+strings.Join(at, ","))
		}
		return nil, fmt.Errorf("no piece takes these changes from %s: %s\nadd them to a piece, or end the plan with a piece taking * (everything left)",
			short, strings.Join(left, " "))
	}
	return trees, nil
}
