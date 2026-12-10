package main

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// mitt merge works out the whole merge in memory (git merge-tree), so nothing
// changes until it's finished: quitting halfway, or merging into a branch
// you're not on, touches no files. Conflicts are settled block by block in
// the merge panel (mergeui.go). A merge with every conflict decided becomes a
// real merge commit; one with conflicts left undecided becomes a normal
// commit, so git still sees the branches as not fully merged and the next
// merge offers those conflicts again. Decisions are saved as they're made,
// keyed by the conflicting text, so a merge picks up where it stopped.

// choice is how a conflict block is settled.
type choice string

const (
	undecided  choice = ""
	takeYours  choice = "yours"  // the branch being merged into
	takeTheirs choice = "theirs" // the branch being merged from
	takeBoth   choice = "both"   // yours, then theirs
	takeEdited choice = "edited" // text written in the editor
)

// mergeBlock is one conflict: where the two branches changed the same lines
// differently (or, for whole-file conflicts, the file as a whole).
type mergeBlock struct {
	Ours, Base, Theirs string
	Choice             choice
	Edited             string
	Comment            string
	key                string // identifies the conflict for saved decisions
}

// mergeSegment is a piece of a conflicted text file: either text both sides
// agree on (already merged), or a conflict block.
type mergeSegment struct {
	Text  string
	Block *mergeBlock
}

// mergeFile is a file with conflicts. Text files are split into segments;
// files deleted on one side, or binary, are one whole-file conflict.
type mergeFile struct {
	Path                 string
	Whole                bool
	Why                  string // for whole-file conflicts, e.g. "deleted in main"
	OursOID, TheirsOID   string // "" when missing on that side
	OursMode, TheirsMode string
	Segments             []mergeSegment
	WholeBlock           *mergeBlock
}

// blocks returns the file's conflicts in order.
func (f *mergeFile) blocks() []*mergeBlock {
	if f.Whole {
		return []*mergeBlock{f.WholeBlock}
	}
	var bs []*mergeBlock
	for _, s := range f.Segments {
		if s.Block != nil {
			bs = append(bs, s.Block)
		}
	}
	return bs
}

// mergePlan is a merge worked out in memory, waiting for decisions.
type mergePlan struct {
	From, Into       string // as named by the user
	FromRev, IntoRev string
	Yours, Theirs    string // how the panel names the two sides
	Restore          bool   // putting set-aside work back (restore.go), not a merge
	Tree             string // merge result, with conflict markers in conflicted files
	Files            []*mergeFile
	AutoMerged       int // files merged without conflicts
	stateFile        string
}

func (p *mergePlan) undecided() int {
	n := 0
	for _, f := range p.Files {
		for _, b := range f.blocks() {
			if b.Choice == undecided {
				n++
			}
		}
	}
	return n
}

func (p *mergePlan) conflicts() int {
	n := 0
	for _, f := range p.Files {
		n += len(f.blocks())
	}
	return n
}

// cmdMerge implements `mitt merge <from> [to <into>] [-force | -forcecopy]`.
// into defaults to the current branch, and `mitt merge to <into>` merges the
// current branch into another.
func cmdMerge(args []string) error {
	mode := ""
	var names []string
	for _, a := range args {
		switch a {
		case "-force", "--force":
			mode = "force"
		case "-forcecopy", "--forcecopy":
			mode = "forcecopy"
		case "-gentle", "--gentle":
			return errors.New("-gentle was dropped: run mitt merge without a flag and leave the conflicts undecided to take only the clean parts")
		default:
			if strings.HasPrefix(a, "-") {
				return fmt.Errorf("unknown flag %s (use -force or -forcecopy)", a)
			}
			names = append(names, a)
		}
	}
	usage := errors.New("usage: mitt merge <from branch> [to <into branch>] [-force | -forcecopy]")
	if len(names) > 0 && names[0] == "to" {
		names = append([]string{""}, names...) // "mitt merge to main": from the current branch
	}
	switch {
	case len(names) == 2 && names[1] == "to":
		return fmt.Errorf("name the branch after to: %s", strings.Join(strings.Fields("mitt merge "+names[0]+" to <branch>"), " "))
	case len(names) == 2:
		return fmt.Errorf("say where it goes with to: mitt merge %s to %s", names[0], names[1])
	case len(names) == 3 && names[1] != "to", len(names) != 1 && len(names) != 3:
		return usage
	}
	if err := requireRepo(); err != nil {
		return err
	}
	if mergeInProgress() {
		return errors.New("a merge is already in progress: fix the conflicts, then mitt commit (or git merge --abort)")
	}
	cur, err := gitOutput(".", "branch", "--show-current")
	if err != nil {
		return err
	}
	from, into := names[0], cur
	if len(names) == 3 {
		into = names[2]
	}
	if from == "" {
		if cur == "" {
			return errors.New("you're on an old commit, not a branch: name the branch to merge (mitt merge <from> to <into>)")
		}
		from = cur
	}
	if into == "" {
		return errors.New("you're on an old commit, not a branch: name the branch to merge into (mitt merge <from> to <into>)")
	}
	if !branchExists(into) {
		return fmt.Errorf("no branch named %s", into)
	}
	if !gitOK(".", "rev-parse", "--verify", "--quiet", from+"^{commit}") {
		return fmt.Errorf("no branch or commit named %s", from)
	}
	if from == into {
		return errors.New("a branch can't be merged into itself")
	}

	if mode == "forcecopy" {
		return forceCopy(from, into, cur)
	}
	if into == cur {
		if dirty, _ := gitOutput(".", "status", "--porcelain"); dirty != "" {
			return fmt.Errorf("you have uncommitted changes on %s: commit them first (mitt c), then mitt merge", into)
		}
	}
	_, err = mergeInto(from, into, mode == "force", "mitt merge "+from+" to "+into)
	return err
}

// mergeInto merges from into the branch into: a fast-forward if into has no
// commits of its own, a merge commit if nothing conflicts, and otherwise the
// merge panel (or, with force, every conflict settled with from's version).
// resume is the command that carries on a merge left unfinished. It reports
// whether the merge was completed.
func mergeInto(from, into string, force bool, resume string) (bool, error) {
	// Work from the repo root: git reports conflicted paths relative to the
	// current directory, but takes them back relative to the root.
	top, err := gitOutput(".", "rev-parse", "--show-toplevel")
	if err != nil {
		return false, err
	}
	if wd, err := os.Getwd(); err == nil {
		defer os.Chdir(wd)
	}
	if err := os.Chdir(top); err != nil {
		return false, err
	}

	fromRev, err := gitOutput(".", "rev-parse", from+"^{commit}")
	if err != nil {
		return false, err
	}
	intoRev, err := gitOutput(".", "rev-parse", "refs/heads/"+into)
	if err != nil {
		return false, err
	}
	if gitOK(".", "merge-base", "--is-ancestor", fromRev, intoRev) {
		fmt.Printf("%s already has everything from %s\n", into, from)
		return true, nil
	}
	if gitOK(".", "merge-base", "--is-ancestor", intoRev, fromRev) {
		n, _ := gitOutput(".", "rev-list", "--count", intoRev+".."+fromRev)
		count, _ := strconv.Atoi(n)
		if err := moveBranch(into, intoRev, fromRev); err != nil {
			return false, err
		}
		fmt.Printf("%s moved forward to %s %s(%s, nothing to combine)%s\n", into, from, dim, plural(count, "new commit"), reset)
		return true, nil
	}

	plan, err := planMerge(from, into, fromRev, intoRev)
	if err != nil {
		return false, err
	}
	msg := fmt.Sprintf("Merge %s into %s", from, into)
	switch {
	case len(plan.Files) == 0:
		if err := plan.finish(msg, true); err != nil {
			return false, err
		}
		fmt.Printf("merged %s into %s %s(%s, no conflicts)%s\n", from, into, dim, plural(plan.AutoMerged, "file"), reset)
		return true, nil

	case force:
		for _, f := range plan.Files {
			for _, b := range f.blocks() {
				b.Choice = takeTheirs
			}
		}
		n := plan.conflicts()
		if err := plan.finish(msg, true); err != nil {
			return false, err
		}
		fmt.Printf("merged %s into %s %s(%s settled with %s's version)%s\n", from, into, dim, plural(n, "conflict"), from, reset)
		return true, nil
	}

	result, err := mergePanel(plan)
	if err != nil {
		return false, err
	}
	if !result.finished {
		fmt.Printf("nothing merged yet. Your decisions are saved: %s carries on where you stopped.\n", resume)
		return false, nil
	}
	left := plan.undecided()
	if err := plan.finish(result.message, left == 0); err != nil {
		return false, err
	}
	if left == 0 {
		fmt.Printf("merged %s into %s %s(%s decided)%s\n", from, into, dim, plural(plan.conflicts(), "conflict"), reset)
		return true, nil
	}
	fmt.Printf("took part of %s into %s: %s left undecided, kept as %s had them.\n", from, into, plural(left, "conflict"), into)
	fmt.Printf("%s%s offers them again.%s\n", dim, resume, reset)
	return false, nil
}

// planMerge works out the merge of fromRev into intoRev in memory.
func planMerge(from, into, fromRev, intoRev string) (*mergePlan, error) {
	return planMergeOn(from, into, fromRev, intoRev, "")
}

// planMergeOn is planMerge with the common ancestor given (base), instead of
// worked out by git.
func planMergeOn(from, into, fromRev, intoRev, base string) (*mergePlan, error) {
	args := []string{"merge-tree", "--write-tree", "-z"}
	if base != "" {
		args = append(args, "--merge-base="+base)
	}
	out, err := exec.Command("git", append(args, intoRev, fromRev)...).Output()
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1) {
		return nil, errors.New("git merge-tree failed")
	}
	// Output: tree NUL, then "<mode> <oid> <stage>\t<path>" NUL per conflicted
	// stage, an empty entry, then messages.
	parts := strings.Split(string(out), "\x00")
	p := &mergePlan{From: from, Into: into, FromRev: fromRev, IntoRev: intoRev, Tree: parts[0],
		Yours: into + " (yours)", Theirs: from + " (theirs)"}

	type stage struct{ mode, oid string }
	stages := map[string]map[string]stage{}
	var order []string
	for _, e := range parts[1:] {
		if e == "" {
			break
		}
		info, path, ok := strings.Cut(e, "\t")
		f := strings.Fields(info)
		if !ok || len(f) != 3 {
			continue
		}
		if stages[path] == nil {
			stages[path] = map[string]stage{}
			order = append(order, path)
		}
		stages[path][f[2]] = stage{f[0], f[1]}
	}

	changed, _ := gitOutput(".", "diff", "--name-only", "--no-renames", intoRev, p.Tree)
	for _, path := range strings.Fields(changed) {
		if stages[path] == nil {
			p.AutoMerged++
		}
	}

	for _, path := range order {
		s := stages[path]
		f := &mergeFile{Path: path, OursOID: s["2"].oid, TheirsOID: s["3"].oid,
			OursMode: s["2"].mode, TheirsMode: s["3"].mode}
		p.Files = append(p.Files, f)

		var ours, base, theirs string
		switch {
		case f.OursOID == "":
			f.Whole, f.Why = true, "deleted in "+into+", changed in "+from
		case f.TheirsOID == "":
			f.Whole, f.Why = true, "changed in "+into+", deleted in "+from
		default:
			ours, _ = gitRaw(".", "cat-file", "blob", f.OursOID)
			theirs, _ = gitRaw(".", "cat-file", "blob", f.TheirsOID)
			if s["1"].oid != "" {
				base, _ = gitRaw(".", "cat-file", "blob", s["1"].oid)
			}
			if isBinary(ours) || isBinary(theirs) {
				f.Whole, f.Why = true, "binary file"
			}
		}
		if !f.Whole {
			f.Segments, err = diff3Segments(ours, base, theirs)
			if err != nil {
				return nil, err
			}
			if len(f.blocks()) == 0 { // e.g. only the file mode clashed
				f.Whole, f.Why = true, "changed on both sides"
			}
		}
		if f.Whole {
			f.WholeBlock = &mergeBlock{key: conflictKey(path, f.OursOID, f.TheirsOID)}
			continue
		}
		for _, b := range f.blocks() {
			b.key = conflictKey(path, b.Ours, b.Theirs)
		}
	}

	gitDir, err := gitOutput(".", "rev-parse", "--absolute-git-dir")
	if err != nil {
		return nil, err
	}
	p.stateFile = filepath.Join(gitDir, ".mitt", "merge", strings.ReplaceAll(from+".."+into, "/", "%")+".json")
	p.load()
	return p, nil
}

// diff3Segments merges three versions of a text file and splits the result
// into agreed text and conflict blocks.
func diff3Segments(ours, base, theirs string) ([]mergeSegment, error) {
	dir, err := os.MkdirTemp("", "mitt-merge-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	files := []string{filepath.Join(dir, "ours"), filepath.Join(dir, "base"), filepath.Join(dir, "theirs")}
	for i, text := range []string{ours, base, theirs} {
		if err := os.WriteFile(files[i], []byte(text), 0o644); err != nil {
			return nil, err
		}
	}
	out, err := exec.Command("git", "merge-file", "-p", "--diff3", "-L", "yours", "-L", "base", "-L", "theirs",
		files[0], files[1], files[2]).Output()
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() > 0 && exit.ExitCode() < 128) {
		return nil, errors.New("git merge-file failed")
	}

	var segs []mergeSegment
	var text strings.Builder
	var b *mergeBlock
	part := 0 // inside a block: 0 ours, 1 base, 2 theirs
	for _, line := range strings.SplitAfter(string(out), "\n") {
		marker := strings.TrimRight(line, "\n")
		switch {
		case b == nil && marker == "<<<<<<< yours":
			if text.Len() > 0 {
				segs = append(segs, mergeSegment{Text: text.String()})
				text.Reset()
			}
			b, part = &mergeBlock{}, 0
		case b != nil && marker == "||||||| base":
			part = 1
		case b != nil && marker == "=======":
			part = 2
		case b != nil && marker == ">>>>>>> theirs":
			segs = append(segs, mergeSegment{Block: b})
			b = nil
		case b != nil:
			switch part {
			case 0:
				b.Ours += line
			case 1:
				b.Base += line
			default:
				b.Theirs += line
			}
		default:
			text.WriteString(line)
		}
	}
	if text.Len() > 0 {
		segs = append(segs, mergeSegment{Text: text.String()})
	}
	return segs, nil
}

// result returns a file's merged content as decided so far (undecided
// conflicts keep into's version), whether it ends up deleted, its mode, and
// the comments with the line they're on.
func (p *mergePlan) result(f *mergeFile) (content string, deleted bool, mode string, notes []string) {
	if f.Whole {
		b := f.WholeBlock
		if b.Comment != "" {
			notes = append(notes, fmt.Sprintf("%s: %s", f.Path, b.Comment))
		}
		if b.Choice == takeTheirs {
			if f.TheirsOID == "" {
				return "", true, "", notes
			}
			content, _ = gitRaw(".", "cat-file", "blob", f.TheirsOID)
			return content, false, f.TheirsMode, notes
		}
		if f.OursOID == "" {
			return "", true, "", notes
		}
		content, _ = gitRaw(".", "cat-file", "blob", f.OursOID)
		return content, false, f.OursMode, notes
	}

	var out strings.Builder
	for _, s := range f.Segments {
		if s.Block == nil {
			out.WriteString(s.Text)
			continue
		}
		b := s.Block
		if b.Comment != "" {
			line := strings.Count(out.String(), "\n") + 1
			notes = append(notes, fmt.Sprintf("%s:%d: %s", f.Path, line, b.Comment))
		}
		switch b.Choice {
		case takeTheirs:
			out.WriteString(b.Theirs)
		case takeBoth:
			out.WriteString(b.Ours + b.Theirs)
		case takeEdited:
			out.WriteString(b.Edited)
		default:
			out.WriteString(b.Ours)
		}
	}
	return out.String(), false, f.OursMode, notes
}

// finish writes the merge as a commit on into, without touching the working
// tree beyond moving the branch: a real merge commit when complete, otherwise
// a normal commit so the remaining conflicts come back next time.
func (p *mergePlan) finish(msg string, complete bool) error {
	tree, notes, err := p.resultTree()
	if err != nil {
		return err
	}
	if len(notes) > 0 {
		msg += "\n\nNotes from the merge:\n- " + strings.Join(notes, "\n- ")
	}
	parents := []string{p.IntoRev}
	if complete {
		parents = append(parents, p.FromRev)
	}
	commit, err := commitTree(tree, parents, msg+"\n", nil)
	if err != nil {
		return err
	}
	if err := moveBranch(p.Into, p.IntoRev, commit); err != nil {
		return err
	}
	return p.settle(complete)
}

// resultTree writes the merge result as decided so far as a tree, returning
// it and the comments made.
func (p *mergePlan) resultTree() (string, []string, error) {
	gitDir, err := gitOutput(".", "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", nil, err
	}
	index := filepath.Join(gitDir, ".mitt", "merge-index")
	os.MkdirAll(filepath.Dir(index), 0o755)
	os.Remove(index)
	defer os.Remove(index)
	env := []string{"GIT_INDEX_FILE=" + index}

	if _, err := gitEnv(env, "", "read-tree", p.Tree); err != nil {
		return "", nil, err
	}
	var notes []string
	for _, f := range p.Files {
		content, deleted, mode, fileNotes := p.result(f)
		notes = append(notes, fileNotes...)
		if deleted {
			if _, err := gitEnv(env, "", "update-index", "--force-remove", "--", f.Path); err != nil {
				return "", nil, err
			}
			continue
		}
		oid, err := gitEnv(env, content, "hash-object", "-w", "--stdin")
		if err != nil {
			return "", nil, err
		}
		if _, err := gitEnv(env, "", "update-index", "--add", "--cacheinfo", mode+","+oid+","+f.Path); err != nil {
			return "", nil, err
		}
	}
	tree, err := gitEnv(env, "", "write-tree")
	return tree, notes, err
}

// settle tidies up after a merge is written: a complete one forgets its
// saved decisions; a partial one remembers settled text (see below).
func (p *mergePlan) settle(complete bool) error {
	if complete {
		os.Remove(p.stateFile)
		return nil
	}
	// A partial merge changed into's text where conflicts were settled with
	// both versions or an edit, so next time that text clashes with theirs
	// afresh. Remember it as already decided (keep it as it now is).
	settled := map[string]savedDecision{}
	for _, f := range p.Files {
		for _, b := range f.blocks() {
			switch b.Choice {
			case takeBoth:
				settled[conflictKey(f.Path, b.Ours+b.Theirs, b.Theirs)] = savedDecision{Choice: takeYours}
			case takeEdited:
				settled[conflictKey(f.Path, b.Edited, b.Theirs)] = savedDecision{Choice: takeYours}
			}
		}
	}
	return p.save(settled)
}

// moveBranch moves branch from old to new: through the working tree if it's
// checked out (its new commit always builds on the old one), else directly.
func moveBranch(branch, old, new string) error {
	if cur, _ := gitOutput(".", "branch", "--show-current"); cur == branch {
		return git(".", "merge", "--ff-only", "--quiet", new)
	}
	return git(".", "update-ref", "refs/heads/"+branch, new, old)
}

// savedDecision is how a conflict was settled, saved between runs.
type savedDecision struct {
	Choice  choice `json:"choice"`
	Edited  string `json:"edited,omitempty"`
	Comment string `json:"comment,omitempty"`
}

// load applies decisions saved by an earlier run of the same merge.
func (p *mergePlan) load() {
	data, err := os.ReadFile(p.stateFile)
	if err != nil {
		return
	}
	saved := map[string]savedDecision{}
	if json.Unmarshal(data, &saved) != nil {
		return
	}
	for _, f := range p.Files {
		for _, b := range f.blocks() {
			if d, ok := saved[b.key]; ok {
				b.Choice, b.Edited, b.Comment = d.Choice, d.Edited, d.Comment
			}
		}
	}
}

// save keeps the decisions made so far, adding to ones saved earlier (which
// may belong to conflicts already settled by a partial merge) and any extra
// ones given.
func (p *mergePlan) save(extra ...map[string]savedDecision) error {
	saved := map[string]savedDecision{}
	if data, err := os.ReadFile(p.stateFile); err == nil {
		json.Unmarshal(data, &saved)
	}
	for _, e := range extra {
		for k, d := range e {
			saved[k] = d
		}
	}
	for _, f := range p.Files {
		for _, b := range f.blocks() {
			if b.Choice == undecided && b.Comment == "" {
				delete(saved, b.key)
			} else {
				saved[b.key] = savedDecision{b.Choice, b.Edited, b.Comment}
			}
		}
	}
	data, err := json.MarshalIndent(saved, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p.stateFile), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p.stateFile, data, 0o644)
}

func conflictKey(parts ...string) string {
	h := sha1.Sum([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(h[:])
}

// isBinary uses git's rule of thumb: a NUL byte near the start.
func isBinary(s string) bool {
	return strings.Contains(s[:min(len(s), 8000)], "\x00")
}

// forceCopy implements -forcecopy: make into an exact copy of from. It lists
// what into loses, asks twice (the second time by typing the branch name),
// and keeps a backup.
func forceCopy(from, into, cur string) error {
	fromRev, err := gitOutput(".", "rev-parse", from+"^{commit}")
	if err != nil {
		return err
	}
	intoRev, err := gitOutput(".", "rev-parse", "refs/heads/"+into)
	if err != nil {
		return err
	}
	if fromRev == intoRev {
		fmt.Printf("%s is already a copy of %s\n", into, from)
		return nil
	}

	fmt.Printf("%sThis makes %s an exact copy of %s.%s\n", yellow, into, from, reset)
	lostAny := false
	lost, _ := gitOutput(".", "log", "--oneline", intoRev, "--not", fromRev, "--exclude="+into, "--branches", "--remotes")
	if lost != "" {
		lostAny = true
		commits := strings.Split(lost, "\n")
		fmt.Printf("Lost from %s, %s not on any other branch:\n", into, plural(len(commits), "commit"))
		for i, c := range commits {
			if i == 10 {
				fmt.Printf("  %s… and %d more%s\n", dim, len(commits)-10, reset)
				break
			}
			fmt.Println("  " + c)
		}
	}
	if into == cur {
		if dirty, _ := gitOutput(".", "status", "--porcelain", "--untracked-files=no"); dirty != "" {
			lostAny = true
			fmt.Printf("Lost: uncommitted changes to %s\n", plural(strings.Count(dirty, "\n")+1, "file"))
		}
	}
	if !lostAny {
		fmt.Printf("%s has nothing of its own that would be lost.\n", into)
	}
	warnIfPushed(into, intoRev)

	if !confirm("Continue?") {
		fmt.Println("cancelled")
		return nil
	}
	fmt.Printf("Type the branch name to confirm (%s): ", into)
	if answer, _ := readLine(); strings.TrimSpace(answer) != into {
		fmt.Println("cancelled, the name didn't match")
		return nil
	}

	if err := git(".", "update-ref", backupRefPrefix+into, intoRev); err != nil {
		return err
	}
	undo := "git branch -f " + into + " " + intoRev[:7]
	if into == cur {
		if err := git(".", "reset", "--hard", "--quiet", fromRev); err != nil {
			return err
		}
		undo = "git reset --hard " + intoRev[:7]
	} else if err := git(".", "update-ref", "refs/heads/"+into, fromRev, intoRev); err != nil {
		return err
	}
	noteRewrite(into)
	fmt.Printf("%s is now a copy of %s %s(undo: %s)%s\n", into, from, dim, undo, reset)
	return nil
}

// gitEnv runs a git command with extra environment variables and stdin,
// returning its trimmed output.
func gitEnv(env []string, input string, args ...string) (string, error) {
	c := exec.Command("git", args...)
	c.Env = append(os.Environ(), env...)
	c.Stdin = strings.NewReader(input)
	c.Stderr = os.Stderr
	out, err := c.Output()
	if err != nil {
		return "", fmt.Errorf("git %s failed", args[0])
	}
	return strings.TrimSpace(string(out)), nil
}
