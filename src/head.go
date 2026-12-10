package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// When you move to an old commit, sg remembers the branch you came from (the
// "home" branch) in .git/.sg/home, so the commit list, status and sg dp know
// which branch you're looking back through.
const homeFile = "home"

// backupRefPrefix holds the old tip of a branch cut by sg dp, for undoing it.
const backupRefPrefix = "refs/sg/backup/"

// cmdHead implements `sg head [commit]` (also `sg go` and `sg to`): move to an
// earlier commit to look around. With no commit, the full-screen history view
// picks one. A branch name, or the newest commit of a branch, switches to that
// branch instead. Unfinished work is set aside for the branch you leave, as
// with sb.
func cmdHead(args []string) error {
	if len(args) > 1 {
		return errors.New("usage: sg head [commit]")
	}
	if err := requireRepo(); err != nil {
		return err
	}
	if !gitOK(".", "rev-parse", "--verify", "--quiet", "HEAD") {
		return errors.New("no commits yet")
	}

	cur, err := gitOutput(".", "branch", "--show-current")
	if err != nil {
		return err
	}
	home := cur
	if home == "" {
		home = homeBranch()
	}

	target := ""
	if len(args) == 1 {
		target = args[0]
	} else {
		c, err := pickFromHistory()
		if err != nil || c == nil {
			return err
		}
		target = c.Hash
		if b := tipBranch(c, cur, home); b != "" {
			target = b
		}
	}
	if branchExists(target) {
		if target == cur {
			fmt.Printf("already on %s\n", target)
			return nil
		}
		return switchTo(cur, target, false, false)
	}

	sha, err := gitOutput(".", "rev-parse", "--verify", "--quiet", target+"^{commit}")
	if err != nil {
		return fmt.Errorf("no commit %q", target)
	}
	if here, _ := gitOutput(".", "rev-parse", "HEAD"); sha == here {
		fmt.Println("already here")
		return nil
	}

	// Picking the newest commit of the branch you came from means going back.
	if home != "" && cur == "" {
		if tip, _ := gitOutput(".", "rev-parse", "refs/heads/"+home); sha == tip {
			return switchTo("", home, false, false)
		}
	}

	if err := switchTo(cur, sha, true, false); err != nil {
		return err
	}
	if cur != "" {
		if err := saveHome(cur); err != nil {
			return err
		}
	}
	fmt.Printf("On old commit %s\n", describeHead())
	back := ""
	if home := homeBranch(); home != "" {
		back = "sg sb " + home + " to go back · "
	}
	fmt.Printf("%sLook around freely: %ssg c starts a new branch here · sg dp drops the commits after this one%s\n", dim, back, reset)
	return nil
}

// cmdDeletePostHead implements `sg dp`: cut the home branch back to the old
// commit you're on, dropping the commits after it. It asks first, and keeps
// the old tip under refs/sg/backup/<branch> so it can be undone.
func cmdDeletePostHead(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: sg dp")
	}
	if err := requireRepo(); err != nil {
		return err
	}
	cur, err := gitOutput(".", "branch", "--show-current")
	if err != nil {
		return err
	}
	if cur != "" {
		return fmt.Errorf("you're on the newest commit of %s, nothing comes after it: move back first (sg head)", cur)
	}
	home := homeBranch()
	if home == "" {
		return errors.New("this old commit isn't on a branch sg knows about, nothing to cut")
	}
	dropped, err := gitOutput(".", "log", "--oneline", "HEAD.."+home)
	if err != nil {
		return err
	}
	if dropped == "" {
		return switchTo("", home, false, false)
	}
	if dirty, _ := gitOutput(".", "status", "--porcelain"); dirty != "" {
		return errors.New("you have uncommitted changes here: commit them first (sg c makes a branch for them)")
	}

	commits := strings.Split(dropped, "\n")
	fmt.Printf("%sThis drops %s from %s:%s\n", yellow, plural(len(commits), "commit"), home, reset)
	for i, c := range commits {
		if i == 10 {
			fmt.Printf("  %s… and %d more%s\n", dim, len(commits)-10, reset)
			break
		}
		fmt.Println("  " + c)
	}
	upstream, _ := gitOutput(".", "for-each-ref", "--format=%(upstream:short)", "refs/heads/"+home)
	if upstream != "" && gitOK(".", "rev-parse", "--verify", "--quiet", upstream) {
		notPushed, _ := gitOutput(".", "rev-list", "--count", home, "^HEAD", "^"+upstream)
		if n, _ := strconv.Atoi(notPushed); n < len(commits) {
			pushed, verb := len(commits)-n, "are"
			if pushed == 1 {
				verb = "is"
			}
			fmt.Printf("%s! %d of these %s already on %s. Afterwards, sg push -force replaces them there; anyone who already pulled them keeps them.%s\n",
				red, pushed, verb, upstream, reset)
		}
	}
	if ref, ok := findAutosave(home); ok && !gitOK(".", "merge-base", "--is-ancestor", ref+"^1", "HEAD") {
		fmt.Printf("%s! %s's unfinished work was made on these commits, so it won't be put back afterwards (it stays in git stash list).%s\n",
			yellow, home, reset)
	}
	if !confirm("Drop them?") {
		fmt.Println("cancelled")
		return nil
	}

	old, err := gitOutput(".", "rev-parse", "refs/heads/"+home)
	if err != nil {
		return err
	}
	if err := git(".", "update-ref", backupRefPrefix+home, old); err != nil {
		return err
	}
	if err := git(".", "update-ref", "refs/heads/"+home, "HEAD", old); err != nil {
		return err
	}
	noteRewrite(home)
	if err := switchTo("", home, false, false); err != nil {
		return err
	}
	fmt.Printf("dropped %s %s(undo, while on %s: git reset --keep %s)%s\n", plural(len(commits), "commit"), dim, home, old[:7], reset)
	return nil
}

// tipBranch picks which branch to switch to when the chosen commit is the
// newest commit of one or more branches: the current or home branch if it's
// among them, otherwise the first. It returns "" if no branch ends there.
func tipBranch(c *graphCommit, cur, home string) string {
	for _, b := range c.Branches {
		if b == cur || b == home {
			return b
		}
	}
	if len(c.Branches) > 0 {
		return c.Branches[0]
	}
	return ""
}

// pickCommits opens fzf on the commits of from (newest first), showing only
// their messages with the full commit in a preview panel, and returns the
// short hashes picked. Extra fzf options are passed through.
func pickCommits(from, prompt, query string, multi bool, extra ...string) ([]string, error) {
	here, _ := gitOutput(".", "rev-parse", "--short", "HEAD")
	// Each line is "<hash>\t<message>  (<age>)"; fzf hides the hash but
	// hands it back with the pick and to the preview.
	out, err := gitOutput(".", "log", "--first-parent", "--format=%h%x09%s  "+dim+"(%cr)"+reset, from)
	if err != nil || out == "" {
		return nil, err
	}
	lines := strings.Split(out, "\n")
	for i, l := range lines {
		if strings.HasPrefix(l, here+"\t") {
			lines[i] = l + "  " + yellow + "← you are here" + reset
		}
	}
	opts := append([]string{"--ansi", "--delimiter=\t", "--with-nth=2..", "--height=80%",
		"--preview", commitPreview, "--preview-window=right,55%,wrap"}, extra...)
	picked, err := fzf(lines, prompt, query, multi, opts...)
	if err != nil {
		return nil, err
	}
	for i, p := range picked {
		picked[i], _, _ = strings.Cut(p, "\t")
	}
	return picked, nil
}

// commitPreview is fzf's preview command for a commit line ({1} is its
// hash): the full message, who made it and when, and the files it changed.
const commitPreview = `git show --color=always --stat --date=format:'%d %b %Y, %H:%M' ` +
	`--format='%C(bold)%s%C(reset)%n%+b%n%C(dim)%an · %ar (%ad) · %h%C(reset)' {1}`

// describeHead describes the old commit HEAD is on, e.g.
// `1a2b3c4 "fix login" (3 commits behind main)`.
func describeHead() string {
	s, _ := gitOutput(".", "log", "-1", "--format=%h \"%s\"")
	if home := homeBranch(); home != "" {
		if n, err := gitOutput(".", "rev-list", "--count", "HEAD.."+home); err == nil {
			count, _ := strconv.Atoi(n)
			s += fmt.Sprintf(" (%s behind %s)", plural(count, "commit"), home)
		}
	}
	return s
}

// homeBranch returns the branch you came from when HEAD is on an old commit:
// the one sg remembered if it still contains HEAD, else any branch that does.
func homeBranch() string {
	gitDir, err := gitOutput(".", "rev-parse", "--absolute-git-dir")
	if err != nil {
		return ""
	}
	if data, err := os.ReadFile(filepath.Join(gitDir, ".sg", homeFile)); err == nil {
		home := strings.TrimSpace(string(data))
		if branchExists(home) && gitOK(".", "merge-base", "--is-ancestor", "HEAD", "refs/heads/"+home) {
			return home
		}
	}
	out, _ := gitOutput(".", "branch", "--contains", "HEAD", "--format=%(refname:short)")
	for _, b := range strings.Split(out, "\n") {
		if b != "" && !strings.HasPrefix(b, "(") {
			return b
		}
	}
	return ""
}

func saveHome(branch string) error {
	gitDir, err := gitOutput(".", "rev-parse", "--absolute-git-dir")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(gitDir, ".sg"), 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(gitDir, ".sg", homeFile), []byte(branch+"\n"), 0o644)
}

// branchForOldCommit is called when committing on an old commit: it asks for
// a branch name (defaulting to one made from that commit's message), creates
// the branch there and switches to it, so the commit isn't lost.
func branchForOldCommit() error {
	subject, err := gitOutput(".", "log", "-1", "--format=%s")
	if err != nil {
		return err
	}
	def := defaultBranchName(subject)

	fmt.Println("You're on an old commit, so this commit goes on a new branch.")
	fmt.Printf("Branch name [%s]: ", def)
	answer, _ := readLine()
	name := strings.TrimSpace(answer)
	if name == "" {
		name = def
	}
	if !gitOK(".", "check-ref-format", "--branch", name) {
		return fmt.Errorf("%q isn't a valid branch name, nothing committed", name)
	}
	if branchExists(name) {
		return fmt.Errorf("branch %s already exists, nothing committed", name)
	}
	if err := git(".", "switch", "--quiet", "-c", name); err != nil {
		return err
	}
	fmt.Printf("On %s%s%s %s(new branch)%s\n", bold+cyan, name, reset, dim, reset)
	return nil
}

var notBranchChars = regexp.MustCompile(`[^a-z0-9]+`)

// defaultBranchName turns a commit message into a free branch name, e.g.
// "Fix login bug!" gives "fix-login-bug" (or "fix-login-bug-2" if taken).
func defaultBranchName(subject string) string {
	base := strings.Trim(notBranchChars.ReplaceAllString(strings.ToLower(subject), "-"), "-")
	if len(base) > 40 {
		base = strings.TrimRight(base[:40], "-")
	}
	if base == "" {
		base = "from-old-commit"
	}
	name := base
	for i := 2; branchExists(name); i++ {
		name = fmt.Sprintf("%s-%d", base, i)
	}
	return name
}
